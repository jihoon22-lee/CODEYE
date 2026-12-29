package stages

import (
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// Size the crew by independently executable units, distinct paths through the
// product, and transitions that need tracing. A large generated file by itself
// should never cause another conversation.
type reviewPlan struct {
	structure, discovery, pairs, judges int
}

func planReview(before *guide.Result) reviewPlan {
	units := map[string]bool{}
	for _, item := range before.List("environment.components") {
		if item.Str("kind") != "documents" {
			units[item.Str("id")] = true
		}
	}
	flows := len(before.List("structure.flows"))
	entries := len(before.List("environment.entry_points"))
	state := 0
	for _, x := range before.List("structure.risks") {
		switch x.Str("kind") {
		case "shared_state", "data_storage":
			state++
		}
	}
	p := reviewPlan{structure: 1, discovery: 2, pairs: 2, judges: 1}
	if len(units) > 1 || entries > 6 {
		p.structure = 2
	}
	if len(units) > 3 || len(units) > 1 && entries >= 12 {
		p.structure = 3
	}
	if p.structure >= 2 || flows >= 8 && state >= 2 {
		p.discovery, p.pairs, p.judges = 3, 3, 2
		if flows >= 8 || len(units) > 2 {
			p.pairs = 4
		}
	}
	if p.structure == 3 || len(units) > 1 && state >= 4 && flows >= 12 {
		p.discovery, p.pairs, p.judges = 4, 5, 3
	}
	return p
}

func roles(names []string, n int) []reader {
	var jobs []reader
	for _, s := range names[:min(n, len(names))] {
		jobs = append(jobs, reader{role: s})
	}
	return jobs
}

// Scoped results change only the list used to measure completion. Nobody
// mutates shared entries. Each pair receives exactly the same primary input.
func forReview(before *guide.Result, subject string, items []guide.Entry) *guide.Result {
	id, list, _ := strings.Cut(subject, ".")
	copy := *before
	copy.Stages = maps.Clone(before.Stages)
	stage := *before.Stages[id]
	stage.Lists = maps.Clone(stage.Lists)
	stage.Lists[list] = items
	copy.Stages[id] = &stage
	return &copy
}

// Prefer nearby operations in one conversation. The form's order is kept
// for publication and the same subject never belongs to two different pairs.
func pairedReaders(before *guide.Result, subject string, lanes, limit int) []reader {
	items := slices.Clone(before.List(subject))
	if len(items) == 0 {
		return nil
	}
	slices.SortStableFunc(items, func(a, b guide.Entry) int {
		return strings.Compare(pathOf(a.Str("location")), pathOf(b.Str("location")))
	})
	lanes = min(len(items), max(1, lanes))
	var jobs []reader
	for i := range lanes {
		group := items[i*len(items)/lanes : (i+1)*len(items)/lanes]
		var shares []guide.Share
		for part := range slices.Chunk(group, max(1, limit)) {
			shares = append(shares, guide.Share{subject: part})
		}
		for _, role := range []string{"trace", "counterexample"} {
			jobs = append(jobs, reader{role: role, shares: shares, scope: forReview(before, subject, group)})
		}
	}
	return jobs
}

// Assigning a judge a subset must not turn another judge's assignment into
// an apparent gap or let an unrelated case influence the decision.
func judgingScope(before *guide.Result, problems []guide.Entry) *guide.Result {
	ids := map[string]bool{}
	for _, p := range problems {
		ids[p.Str("id")] = true
	}
	copy := *before
	copy.Stages = maps.Clone(before.Stages)
	for id, stage := range before.Stages {
		if stage == nil || len(stage.Lists[listProblems]) == 0 {
			continue
		}
		s := *stage
		s.Lists = maps.Clone(stage.Lists)
		s.Lists[listProblems] = slices.DeleteFunc(slices.Clone(s.Lists[listProblems]), func(e guide.Entry) bool { return !ids[e.Str("id")] })
		copy.Stages[id] = &s
	}
	copy.Earlier.Problems = slices.DeleteFunc(slices.Clone(before.Earlier.Problems), func(p guide.Carried) bool { return !ids[p.Entry.Str("id")] })
	return &copy
}

func judgingReaders(st *guide.Stage, before *guide.Result, shares []guide.Share, n, limit int) []reader {
	var items []guide.Entry
	for _, chunk := range shares {
		items = append(items, chunk[st.Each[0]]...)
	}
	batches := judgmentBatches(items, max(1, limit))
	n = min(n, len(batches))
	out := make([]reader, n)
	for i := range n {
		var group []guide.Entry
		for k := i; k < len(batches); k += n {
			group = append(group, batches[k]...)
			out[i].shares = append(out[i].shares, guide.Share{st.Each[0]: batches[k]})
		}
		out[i].role, out[i].scope = "verdict", judgingScope(before, group)
	}
	return out
}

// Intersecting source ranges are only a hint for assigning input to a
// conversation. The reviewer must still establish each claim independently.
func nearby(a, b guide.Entry) bool {
	for _, left := range a.Strs("locations") {
		at, ok := guide.ParsePlace(left)
		if !ok {
			continue
		}
		for _, right := range b.Strs("locations") {
			other, ok := guide.ParsePlace(right)
			if ok && at.Path == other.Path && at.Start <= other.End && other.Start <= at.End {
				return true
			}
		}
	}
	return false
}

// Keep the highest priority seed first and leave room for its companions.
// A group that fits in a fresh batch is never split to fill an earlier one.
func judgmentBatches(items []guide.Entry, limit int) [][]guide.Entry {
	var batches [][]guide.Entry
	used := make([]bool, len(items))
	for i, item := range items {
		if used[i] {
			continue
		}
		group := []guide.Entry{item}
		for j := i + 1; j < len(items) && len(group) < limit; j++ {
			if !used[j] && nearby(item, items[j]) {
				group = append(group, items[j])
				used[j] = true
			}
		}
		k := len(batches) - 1
		if k < 0 || len(batches[k])+len(group) > limit {
			batches = append(batches, group)
		} else {
			batches[k] = append(batches[k], group...)
		}
	}
	return batches
}

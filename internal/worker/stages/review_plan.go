package stages

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Size the crew by independently executable units, distinct paths through the
// product, and transitions that need tracing. A large generated file by itself
// should never cause another conversation.
type reviewPlan struct {
	structure, discovery, pairs, judges int
}

const largeReviewUnits = 4

// A manifest alone does not establish a separate implementation. Count a
// directory once, only for source it owns in this review. A nested module
// also blocks its parent when the nested module itself is out of scope.
func (w *toolWork) implementationRoots(modules []envdoc.Module) int {
	type key struct{ dir, ecosystem string }
	owners := make(map[key]bool, len(modules))
	for _, m := range modules {
		for _, dir := range m.ExcludedPaths {
			owners[key{dir, m.Ecosystem}] = false
		}
	}
	for _, m := range modules {
		owners[key{m.Path, m.Ecosystem}] = m.InScope
	}
	seen := map[string]bool{}
	for _, e := range w.job.Snapshot.Manifest.Entries {
		if e.Kind != "file" || e.ExcludedReason != "" || e.Size != nil && *e.Size == 0 || !w.change.touches(e.Path) {
			continue
		}
		eco := record.SourceEcosystem(e.Path)
		if eco == "" {
			continue
		}
		for dir := path.Dir(e.Path); ; dir = path.Dir(dir) {
			if active, ok := owners[key{dir, eco}]; ok {
				// Most files belong to an already counted directory. Only
				// classify paths that can still change the assignment.
				if active && !seen[dir] && !pack.UnderDataDir(e.Path) && !record.IsTestPath(e.Path) &&
					pack.PathInScope(e.Path, w.job.Scope) && !w.job.RepositorySettings.Excludes(e.Path) {
					seen[dir] = true
					if len(seen) == largeReviewUnits {
						return len(seen)
					}
				}
				break
			}
			if dir == "." || dir == "/" {
				break
			}
		}
	}
	return len(seen)
}

func (a *attempt) planReview() reviewPlan {
	before := a.before
	units := map[string]bool{}
	for _, item := range before.List("environment.components") {
		if item.Str("kind") != "documents" {
			units[item.Str("id")] = true
		}
	}
	// The project and the environment reader can describe the same unit.
	// Take the larger count, never add the two.
	n := max(len(units), a.reviewRoots)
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
	if n > 1 || entries > 6 {
		p.structure = 2
	}
	if n >= largeReviewUnits || n > 1 && entries >= 12 {
		p.structure = 3
	}
	if p.structure >= 2 || flows >= 8 && state >= 2 {
		p.discovery, p.pairs, p.judges = 3, 3, 2
		if flows >= 8 || n > 2 {
			p.pairs = 4
		}
	}
	if p.structure == 3 || n > 1 && state >= 4 && flows >= 12 {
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

type reviewTarget struct {
	at   guide.Place
	item guide.Entry
}

// The two balanced sizes differ by at most one. Prefer to cut between
// files, then between distinct ranges. A shared citation is only a hint
// about which records to read together, never a reason to drop a claim.
func nextReviewBatch(positions []reviewTarget, remaining int) int {
	n, extra := len(positions)/remaining, len(positions)%remaining
	if extra == 0 {
		return n
	}
	split := func(at int) int {
		a, b := positions[at-1].at, positions[at].at
		switch {
		case a.Path == "" || a.Path != b.Path:
			return 0
		case a == b:
			return 2
		default:
			return 1
		}
	}
	small, large := split(n), split(n+1)
	if large < small || large == small && 2*extra > remaining {
		return n + 1
	}
	return n
}

// Partition the full list before assigning pairs. Splitting each lane
// separately can leave one extra conversation per reader. Keep the form
// order intact and give the partners identical, non-overlapping batches.
func pairedReaders(before *guide.Result, subject string, lanes, limit int) []reader {
	source := before.List(subject)
	if len(source) == 0 {
		return nil
	}
	order := make([]reviewTarget, len(source))
	for i, item := range source {
		at, _ := guide.ParsePlace(item.Str("location"))
		order[i] = reviewTarget{at, item}
	}
	slices.SortStableFunc(order, func(a, b reviewTarget) int {
		return cmp.Or(strings.Compare(a.at.Path, b.at.Path), cmp.Compare(a.at.Start, b.at.Start), cmp.Compare(a.at.End, b.at.End))
	})
	items := make([]guide.Entry, len(order))
	for i, v := range order {
		items[i] = v.item
	}

	lanes = min(len(items), max(1, lanes))
	groups := max(lanes, 1+(len(items)-1)/max(1, limit))
	cuts := make([]int, groups+1)
	for i := range groups {
		cuts[i+1] = cuts[i] + nextReviewBatch(order[cuts[i]:], groups-i)
	}
	jobs := make([]reader, 0, 2*lanes)
	for i := range lanes {
		first, end := i*groups/lanes, (i+1)*groups/lanes
		group := items[cuts[first]:cuts[end]:cuts[end]]
		shares := make([]guide.Share, 0, end-first)
		for j := first; j < end; j++ {
			shares = append(shares, guide.Share{subject: items[cuts[j]:cuts[j+1]:cuts[j+1]]})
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

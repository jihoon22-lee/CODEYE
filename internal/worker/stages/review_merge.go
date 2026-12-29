package stages

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// A location is not a cause. Preserve a different triggering input,
// effect or proposed remedy even when two authors chose the same id.
func sameRecord(list string, e guide.Entry) string {
	copy := maps.Clone(e)
	delete(copy, "id")
	if list == listProblems {
		for _, field := range []string{"title", "condition", "impact", "fix"} {
			copy[field] = wording(e.Str(field))
		}
		loc := e.Strs("locations")
		slices.Sort(loc)
		copy["locations"] = loc
		delete(copy, "evidence")
	}
	return inputHash(list, copy)
}

func stringsAsValues(items []string) []any {
	out := make([]any, len(items))
	for i, v := range items {
		out[i] = v
	}
	return out
}
func unionFields(dst, src guide.Entry, fields ...string) {
	for _, field := range fields {
		values := dst.Strs(field)
		for _, v := range src.Strs(field) {
			if !slices.Contains(values, v) {
				values = append(values, v)
			}
		}
		if len(values) > 0 {
			dst[field] = stringsAsValues(values)
		}
	}
}

// Keep the original order while rotating among readers. A late arrival
// therefore cannot displace the other reader's work on a bounded list.
func eachSubmission(answers []submission, list string, accept func(int, guide.Entry)) {
	for row := 0; ; row++ {
		found := false
		for i, r := range answers {
			if entries := r.lists[list]; row < len(entries) {
				found = true
				accept(i, entries[row])
			}
		}
		if !found {
			return
		}
	}
}

type reviewMerge struct {
	book    *guide.Book
	answers []submission
	remap   []map[string]string
	omitted int
}

func (a *attempt) newMerge(st *guide.Stage, f facts, results []submission) *reviewMerge {
	m := &reviewMerge{book: a.guide.NewBook(st, a.before, a.world(f)), answers: results}
	for range results {
		m.remap = append(m.remap, map[string]string{})
	}
	return m
}
func (m *reviewMerge) put(list string, entry guide.Entry) bool {
	if err := m.book.Put(list, entry); err != nil {
		m.omitted++
		return false
	}
	return true
}

// A comparison or a check may use an earlier problem (keep its id)
// or one just submitted by the same reader. An omitted submission
// must never end up pointing to another reader's unrelated record.
func (m *reviewMerge) references(i int, entry guide.Entry) (guide.Entry, bool) {
	ids := entry.Strs("problem_ids")
	if len(ids) == 0 {
		return entry, true
	}
	for j, id := range ids {
		if alias, local := m.remap[i][id]; local {
			if alias == "" {
				m.omitted++
				return nil, false
			}
			ids[j] = alias
		}
	}
	out := maps.Clone(entry)
	out["problem_ids"] = stringsAsValues(uniqueStrings(ids))
	return out, true
}

func (m *reviewMerge) identified(list string, used map[string]bool) {
	seen := map[string]guide.Entry{}
	eachSubmission(m.answers, list, func(i int, e guide.Entry) {
		old := e.Str("id")
		if list == listProblems {
			m.remap[i][old] = ""
		} else {
			var ok bool
			if e, ok = m.references(i, e); !ok {
				return
			}
		}
		key := sameRecord(list, e)
		merged := seen[key]
		if merged == nil {
			merged = maps.Clone(e)
			id := uniqueRecordID(used, old)
			merged["id"] = id
			if !m.put(list, merged) {
				return
			}
			used[id] = true
			seen[key] = merged
		} else if list == listProblems {
			unionFields(merged, e, "evidence")
			m.put(list, merged)
		}
		if list == listProblems {
			m.remap[i][old] = merged.Str("id")
		}
	})
}

func (a *attempt) reservedProblems() map[string]bool {
	used := map[string]bool{}
	for _, e := range a.guide.Problems(a.before) {
		used[e.Str("id")] = true
	}
	for _, p := range a.before.Earlier.Problems {
		used[p.Entry.Str("id")] = true
	}
	return used
}

func (a *attempt) structureReview(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	jobs := roles([]string{"architecture", "flow", "recovery"}, planReview(a.before).structure)
	replies := a.readers(ctx, st, f, runner, jobs)
	m := a.newMerge(st, f, replies)
	m.identified(listProblems, a.reservedProblems())
	for _, list := range st.Lists {
		if list != listProblems {
			m.identified(list, map[string]bool{})
		}
	}
	return a.joinReaders(st, f, replies, m.book.Lists(), m.omitted)
}

func (a *attempt) discover(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	jobs := roles([]string{"contract_scan", "behavior_scan", "state_scan", "boundary_scan"}, planReview(a.before).discovery)
	replies := a.readers(ctx, st, f, runner, jobs)
	return a.combineChecklist(st, f, replies)
}

func (a *attempt) combineChecklist(st *guide.Stage, f facts, replies []submission) outcome {
	m := a.newMerge(st, f, replies)
	saved := map[string]guide.Entry{}
	protected := map[string]bool{}
	excluded := map[string]bool{}
	var ids []string
	if k := a.kept; k != nil {
		for _, id := range k.ids {
			protected[id] = true
			ids = append(ids, id)
		}
		for _, item := range k.start.Entries {
			saved[item.Str("id")] = item
		}
		for id := range k.start.Refuse {
			protected[id] = true
		}
		if k.saved != nil {
			for _, r := range k.saved.Removed {
				if r.RemovedBy == checklist.ByUser {
					excluded[inputHash(r.Kind, wording(r.Name), r.Location)] = true
				}
			}
		}
	}
	seen := map[string]bool{}
	limit := checklist.MaxItems
	if k := a.kept; k != nil && k.start.Most > 0 {
		limit = min(limit, k.start.Most)
	}
	count := 0
	put := func(e guide.Entry) {
		if count >= limit {
			m.omitted++
			return
		}
		if m.put(listItems, e) {
			seen[sameRecord(listItems, e)] = true
			protected[e.Str("id")] = true
			count++
		}
	}
	// A stored identity always wins over a newly proposed name. Retire
	// it only if all readers explicitly found it gone. The book has
	// already restored all fields edited by the user.
	for _, id := range ids {
		var removed []guide.Entry
		var candidate guide.Entry
		for _, r := range replies {
			for _, e := range r.lists["removed"] {
				if e.Str("id") == id {
					removed = append(removed, e)
					break
				}
			}
			for _, e := range r.lists[listItems] {
				if e.Str("id") == id && (candidate == nil || sameRecord(listItems, candidate) == sameRecord(listItems, saved[id])) {
					candidate = e
				}
			}
		}
		switch {
		case candidate != nil:
			put(candidate)
		case len(removed) == len(replies) && len(removed) > 0:
			m.put("removed", removed[0])
		case saved[id] != nil:
			put(saved[id])
		}
	}
	eachSubmission(replies, listItems, func(i int, e guide.Entry) {
		id := e.Str("id")
		if a.kept != nil && (slices.Contains(a.kept.ids, id) || a.kept.start.Refuse[id] != "") {
			return
		}
		if seen[sameRecord(listItems, e)] || excluded[inputHash(e.Str("kind"), wording(e.Str("name")), e.Str("location"))] {
			return
		}
		next := maps.Clone(e)
		next["id"] = uniqueRecordID(protected, id)
		put(next)
	})
	return a.joinReaders(st, f, replies, m.book.Lists(), m.omitted)
}

func (a *attempt) inspect(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	before := a.change.before(st.ID, a.before)
	jobs := pairedReaders(before, st.Each[0], planReview(a.before).pairs, a.limits.Batch)
	if len(jobs) == 0 {
		return a.nothing(st, f)
	}
	replies := a.readers(ctx, st, f, runner, jobs)
	return a.combineChecks(st, f, replies)
}

func reviewRank(result string) int {
	switch result {
	case "problem", "different", "missing":
		return 3
	case "partial":
		return 2
	case "met", "clear":
		return 1
	}
	return 0
}

// An objection is retained for adjudication even if only one reviewer
// raised it. The record preserves both reasons, without a vote count.
func (a *attempt) combineChecks(st *guide.Stage, f facts, replies []submission) outcome {
	m := a.newMerge(st, f, replies)
	m.identified(listProblems, a.reservedProblems())
	code := st.ID == string(domain.StageCodeReview)
	field := "promise_id"
	if code {
		field = "checklist_id"
	}
	var order []string
	checks := map[string]guide.Entry{}
	var opinions []stagedoc.Review
	eachSubmission(replies, "checks", func(i int, original guide.Entry) {
		if code && original.Str("focus") != "errors" {
			return
		}
		e, ok := m.references(i, maps.Clone(original))
		if !ok {
			return
		}
		key := e.Str(field)
		opinions = append(opinions, stagedoc.Review{Subject: key, Role: replies[i].role, Result: e.Str("result"), Note: e.Str("note"), Problems: e.Strs("problem_ids"), Files: e.Strs("files"), Locations: e.Strs("locations")})
		prev := checks[key]
		if prev == nil {
			order = append(order, key)
			checks[key] = e
			return
		}
		if reviewRank(e.Str("result")) > reviewRank(prev.Str("result")) {
			prev, e = e, prev
		}
		unionFields(prev, e, "files", "problem_ids", "locations", "evidence")
		checks[key] = prev
	})
	for _, k := range order {
		m.put("checks", checks[k])
	}
	result := a.joinReaders(st, f, replies, m.book.Lists(), m.omitted)
	result.reviews = opinions
	a.rememberDisagreements(opinions)
	return result
}

func uniqueStrings(ids []string) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (a *attempt) rememberDisagreements(reviews []stagedoc.Review) {
	if a.disputes == nil {
		a.disputes = map[string][]string{}
	}
	bySubject := map[string][]stagedoc.Review{}
	for _, r := range reviews {
		bySubject[r.Subject] = append(bySubject[r.Subject], r)
	}
	for _, group := range bySubject {
		var ids, notes []string
		for _, r := range group {
			ids = append(ids, r.Problems...)
			notes = append(notes, r.Result+" · "+r.Note)
		}
		if len(group) < 2 || !slices.ContainsFunc(group, func(x stagedoc.Review) bool { return x.Result != group[0].Result }) {
			continue
		}
		for _, id := range uniqueStrings(ids) {
			a.disputes[id] = append(a.disputes[id], strings.Join(notes, " / "))
		}
	}
}

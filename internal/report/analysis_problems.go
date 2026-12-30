package report

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// A fingerprint can cover two unrelated problems in one declaration. Require
// the same recorded cause, trigger, impact, remedy and snapshot ranges as
// well. Never collapse a carried identity or a disputed verdict.
type problemKey struct {
	fingerprint, places, title, condition, impact, fix   string
	item, category, checklist, promise, severity, occurs string
	recordedItem, recordedSeverity, broken, harm         string
	outside                                              bool
}

func sameProblemKey(p *foundProblem) (problemKey, bool) {
	f, x := p.f, p.f.Problem
	if p.left != nil || !standingOf(f).Confirmed() || len(f.Locations) == 0 || f.Fingerprint == "" {
		return problemKey{}, false
	}
	key := problemKey{
		fingerprint: f.Fingerprint, places: strings.Join(sortedUnique(p.e.strs("locations")), "\n"),
		title: strings.TrimSpace(p.e.str("title")), condition: strings.TrimSpace(p.e.str("condition")),
		impact: strings.TrimSpace(f.Impact), fix: strings.TrimSpace(f.Recommendation.Summary),
		item: x.ResultItem, category: f.Category, checklist: x.ChecklistID, promise: x.PromiseID,
		severity: f.Severity, occurs: x.Occurs, recordedItem: x.RecordedItem, recordedSeverity: x.RecordedSeverity,
		broken: x.BrokenPromise, harm: x.UserHarm, outside: p.outside,
	}
	return key, key.title != "" && key.condition != "" && key.impact != "" && key.fix != ""
}

// A shared line alone never identifies a defect. Only an explicit
// match of cause, trigger and effect in a versioned judgment may group
// different wording. Never coalesce a disputed or carried identity.
func (s *stagesRead) adjudicatedCauses() map[string]stagedoc.Cause {
	record := s.records["recheck"]
	if record == nil || record.doc.Revision == nil {
		return nil
	}
	byID := stagedoc.AcceptedCauses(record.doc.Conversations)
	for id, c := range byID {
		p := s.byID[id]
		if p == nil || !c.Within(p.e.strs("locations")) || !c.Within(p.verdict.strs("locations")) {
			delete(byID, id)
		}
	}
	return byID
}

// Match only the exact intersection of two independent cross-batch
// reviews. Recompute eligibility using the published, post-QA evidence.
// A newer contrary verdict or human disposition must be respected.
func (s *stagesRead) matchedProblems(causes map[string]stagedoc.Cause) map[string]string {
	record := s.records["recheck"]
	if record == nil || record.doc.Revision == nil || !slices.ContainsFunc(record.doc.Conversations, func(c stagedoc.Conversation) bool { return c.Equivalence != nil }) {
		return nil
	}
	claims := map[string]stagedoc.ReviewedClaim{}
	for _, p := range s.problems {
		if _, ok := sameProblemKey(p); !ok || p.outside {
			continue
		}
		claims[p.e.str("id")] = stagedoc.ReviewedClaim{
			BrokenPromise: p.f.Problem.BrokenPromise, UserHarm: p.f.Problem.UserHarm,
			Standing: standingOf(p.f), Lines: stagedoc.ImplementationLines(p.e.strs("locations"), p.verdict.strs("locations")),
			FromQA: p.stage == "test" || p.stage == "app" || p.stage == "load",
		}
	}
	source := s.states[stagedoc.JudgmentTask]
	if source == nil || source.rejected || source.stage == nil || source.stage.doc.Revision == nil {
		return nil
	}
	first := stagedoc.CodeRepresentatives(source.stage.doc.Conversations, claims, causes)
	final := s.states[stagedoc.TaskPrefix+"recheck"]
	if final == nil || final.rejected || final.stage == nil {
		return first
	}
	return stagedoc.TrialRepresentatives(first, source.stage.doc.Conversations, final.stage.doc.Conversations, claims,
		source.stage.part.Lists["verdicts"], final.stage.part.Lists["verdicts"])
}

// Keep one finding and all the records that led to it, in stage order.
// byID still resolves every original ID for judgements and checklist links.
// The stored stage artifacts and their JSON pointers stay untouched.
func (s *stagesRead) combineProblems() {
	type group struct {
		first  *foundProblem
		stages map[string]bool
	}
	groups := map[problemKey]*group{}
	causes := s.adjudicatedCauses()
	matched := s.matchedProblems(causes)
	if len(matched) > 0 {
		// Materialize the chosen representative at the first occurrence. Do
		// not reorder unrelated findings or mutate their public identifiers.
		positions := map[string]int{}
		for i, p := range s.problems {
			positions[p.f.Problem.ID] = i
		}
		for i, p := range s.problems {
			if head, ok := matched[p.f.Problem.ID]; ok && positions[head] > i {
				j := positions[head]
				s.problems[i], s.problems[j] = s.problems[j], p
				positions[head], positions[p.f.Problem.ID] = i, j
			}
		}
	}
	out := s.problems[:0]
	for _, p := range s.problems {
		key, ok := sameProblemKey(p)
		if !ok {
			out = append(out, p)
			continue
		}
		cause := causes[p.e.str("id")]
		headID, compared := matched[p.f.Problem.ID]
		if compared {
			if key.item == ItemImprovement && headID != p.f.Problem.ID {
				// Only a verified suggestion and its exact matching error can
				// cross result categories. Keep the error as the public finding.
				head := s.byID[headID].f
				key.item, key.category = head.Problem.ResultItem, head.Category
			}
			key = problemKey{fingerprint: "agreed:" + headID, item: key.item, category: key.category, outside: key.outside}
		} else if cause.Signature != "" {
			key = problemKey{fingerprint: "judged:" + cause.Signature, places: cause.Location, item: key.item, category: key.category, severity: key.severity, outside: key.outside, occurs: key.occurs}
		}
		g := groups[key]
		if g == nil {
			groups[key] = &group{p, map[string]bool{p.stage: true}}
			out = append(out, p)
			continue
		}
		if g.stages[p.stage] && cause.Signature == "" && !compared {
			out = append(out, p)
			continue
		}
		g.stages[p.stage] = true
		head := g.first
		s.byID[p.f.Problem.ID] = head
		head.links = append(head.links, p.links...)
		f := &head.f
		ids := s.evidence(f, p.e)
		ids = append(ids, s.recordEvidence(f, p))
		ids = append(ids, s.evidence(f, p.verdict)...)
		for _, id := range ids {
			if !slices.Contains(f.Claims[0].EvidenceIDs, id) {
				f.Claims[0].EvidenceIDs = append(f.Claims[0].EvidenceIDs, id)
			}
			if !slices.Contains(f.Conditions[0].EvidenceIDs, id) {
				f.Conditions[0].EvidenceIDs = append(f.Conditions[0].EvidenceIDs, id)
			}
		}
		// finding already checked that the reproduction cites an actual
		// command in this report. Keep that proof even if it was found later.
		if f.Validation != ValidationReproduced && p.f.Validation == ValidationReproduced {
			f.Validation, f.Claims[0].Kind = p.f.Validation, p.f.Claims[0].Kind
			f.Problem.Verdict, f.Problem.VerdictReason = p.f.Problem.Verdict, p.f.Problem.VerdictReason
		}
	}
	s.problems = out
}

// References in a displayed check must lead to the surviving card. A check
// can name both originals, so count the new ID once.
func (s *stagesRead) relatedProblems(e entry) entry {
	resolve := func(id string) string {
		if p := s.byID[id]; p != nil {
			return p.f.Problem.ID
		}
		return id
	}
	if id := e.str("problem_id"); resolve(id) != id {
		e = maps.Clone(e)
		e["problem_id"] = resolve(id)
	}
	if ids := e.strs("problem_ids"); slices.ContainsFunc(ids, func(id string) bool { return resolve(id) != id }) {
		e = maps.Clone(e)
		seen := map[string]bool{}
		list := []any{}
		for _, old := range ids {
			id := resolve(old)
			if !seen[id] {
				list = append(list, id)
				seen[id] = true
			}
		}
		e["problem_ids"] = list
	}
	return e
}

const (
	maxPriorities  = 7 // the summary stage can explain up to seven choices
	maxPriorityIDs = 5 // the public summary carries the first five actionable IDs
)

// Every projection of the priority list starts from the summary's ordered
// choices. If the summary could not choose, use the same ordering as the
// result items for the first open problems.
func (s *stagesRead) priorities(a *Analysis) []AnalysisPriority {
	shown := map[string]bool{}
	for _, item := range ProblemItems {
		for _, id := range a.Results.Of(item).FindingIDs {
			shown[id] = true
		}
	}
	var fallback []Finding
	hasOpen, hasConfirmed := false, false
	for _, p := range s.problems {
		if shown[p.f.ID] && !standingOf(p.f).Folded() {
			hasOpen = true
			hasConfirmed = hasConfirmed || standingOf(p.f).Confirmed()
			if !improvement(p.f) {
				fallback = append(fallback, p.f)
			}
		}
	}
	first := s.records["summary"].list("priorities")
	if a.Assessment != nil {
		first = nil
	}
	slices.SortStableFunc(first, func(x, y entry) int { return cmp.Compare(number(x["order"]), number(y["order"])) })
	out := []AnalysisPriority{}
	for _, e := range first {
		p := s.byID[e.str("problem_id")]
		if p == nil || e.reason() == "" {
			continue
		}
		at := standingOf(p.f)
		if !shown[p.f.ID] || hasOpen && at.Folded() || hasConfirmed && !at.Confirmed() {
			continue
		}
		out = append(out, AnalysisPriority{FindingID: p.f.ID, Reason: e.reason()})
		delete(shown, p.f.ID)
		if len(out) == maxPriorities {
			break
		}
	}
	if len(out) == 0 {
		slices.SortStableFunc(fallback, func(x, y Finding) int {
			return cmp.Or(standingOf(x).Compare(standingOf(y)), cmp.Compare(x.ID, y.ID))
		})
		for _, f := range fallback[:min(len(fallback), maxPriorities)] {
			if standingOf(f).Confirmed() != standingOf(fallback[0]).Confirmed() {
				break
			}
			reason := textPriorityOrder
			if a.Assessment != nil {
				reason = cmp.Or(f.Problem.UserHarm, f.Impact, f.Title)
			}
			out = append(out, AnalysisPriority{FindingID: f.ID, Reason: reason})
		}
	}
	return out
}

// Action lists exclude unconfirmed, folded and improvement items even when
// the summary had nothing else to discuss.
func (r Report) priorityIDs() []string {
	byID := map[string]*Finding{}
	for i := range r.Findings {
		f := &r.Findings[i]
		if f.Problem != nil {
			byID[f.ID] = f
		}
	}
	ids := []string{}
	for _, p := range r.Analysis.Priorities {
		f, ok := byID[p.FindingID]
		if ok && !improvement(*f) && standingOf(*f).Confirmed() && !standingOf(*f).Folded() &&
			!hiddenDisposition[f.Disposition] && f.Reference == "" && f.Severity != "info" {
			ids = append(ids, f.ID)
			if len(ids) == maxPriorityIDs {
				break
			}
		}
	}
	return ids
}

// SharedPriorities reports whether the stored analysis uses a single priority list.
func (r Report) SharedPriorities() bool {
	return r.Analysis != nil && builderAtLeast(r.Builder.Version, SharedPrioritiesSince)
}

func (r Report) withPriorities(summary Summary) Summary {
	if r.SharedPriorities() {
		summary.Priorities = r.priorityIDs()
	}
	return summary
}

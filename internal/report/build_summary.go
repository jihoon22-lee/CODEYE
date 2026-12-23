package report

import (
	"slices"
	"sort"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// decideStatus maps structured facts to the report status. final is the run's
// terminal status for a report-only publication (failed/cancelled).
func decideStatus(final string, readable, incomplete bool, ai string) string {
	switch {
	case final == StatusCancelled:
		return StatusCancelled
	case final == StatusFailed, !readable:
		return StatusFailed
	case incomplete || ai != AIReviewPerformed && ai != AIReviewNotRequested:
		return StatusPartial
	}
	return StatusCompleted
}

// DecideVerdict: the first matching rule wins. A clean verdict needs a
// completed report, an AI review that was performed or not requested
// (builder AIReviewOptionalSince), and no pending candidate. A run without a
// requested AI review has no model candidates: its pending findings are the
// tool results no model reviewed, and the items to check first already come
// from them (reportVerdict), so they do not withhold the verdict.
func DecideVerdict(status string, s Summary, ai string) string {
	notRequested := ai == AIReviewNotRequested
	switch {
	case s.ActionableFindings > 0:
		return VerdictAttention
	case status != StatusCompleted, ai != AIReviewPerformed && !notRequested, s.PendingCandidates > 0 && !notRequested, s.UnresolvedObservations > 0:
		return VerdictInconclusive
	}
	return VerdictNoActionable
}

// contractDifferences counts scoped comparisons with evidence of divergence.
func contractDifferences(d *DocumentsSection) int {
	count := 0
	if d != nil {
		for _, c := range d.Comparisons {
			if c.Status == "mismatch" || c.Status == "partial" {
				count++
			}
		}
	}
	return count
}

func reportVerdict(r Report) string {
	if contractDifferences(r.Documents) > 0 {
		return VerdictAttention
	}
	ai := r.Coverage.AIReview.Status
	if ai == AIReviewNotRequested && !reviewNotRequestedRule(r) {
		ai = AIReviewNotPerformed // no earlier builder set it
	}
	// A completed run without a requested AI review: no model reviews the
	// tool results, so the items to check first decide the conclusion ahead
	// of the rules that withhold it (A181).
	if ai == AIReviewNotRequested && r.Status == StatusCompleted && r.Overview != nil && r.Overview.Opening != nil && len(r.Overview.Opening.Actions) > 0 {
		return VerdictAttention
	}
	verdict := DecideVerdict(r.Status, r.Summary, ai)
	// A model candidate or hypothesis left out after the format repair
	// (its location could not be fixed) is not an absence of findings.
	if verdict == VerdictNoActionable && slices.ContainsFunc(r.Limitations, func(l string) bool {
		return l == record.LimCandidateOmitted || l == record.LimInterpretItemsOmitted
	}) {
		return VerdictInconclusive
	}
	if verdict == VerdictNoActionable && r.Documents != nil {
		for _, c := range r.Documents.Comparisons {
			if c.Status == "unknown" {
				return VerdictInconclusive
			}
		}
	}
	// From builder ResultGradeSince the items to check first hold the
	// default list's most severe results of every area: a list with items
	// is never "nothing to check". A withheld conclusion stays withheld.
	if verdict == VerdictNoActionable && builderAtLeast(r.Builder.Version, ResultGradeSince) && r.Overview != nil && r.Overview.Opening != nil && len(r.Overview.Opening.Actions) > 0 {
		return VerdictAttention
	}
	return verdict
}

var hiddenDisposition = map[string]bool{"false_positive": true, "suppressed": true, "accepted_risk": true, "fixed_by_user": true}

var severityRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

// ValidationClass orders findings for every list that ranks or cuts them
// (docs/REPORT.md#검증-상태): reproduced 0, supported 1, a diagnostic triage
// problem not yet confirmed 2, any other unconfirmed finding (a tool finding,
// a model candidate) 3, refuted 4. Severity orders within a class only, so an
// unconfirmed high never pushes a confirmed medium out of a short list.
func ValidationClass(f Finding) int {
	switch f.Validation {
	case ValidationReproduced:
		return 0
	case ValidationSupported:
		return 1
	case ValidationUnreviewed, ValidationInconclusive:
		if triageFindingID.MatchString(f.ID) {
			return 2
		}
		return 3
	}
	return 4
}

// summaryClass is ValidationClass with reproduced and supported as one
// class: ValidateBuilt recomputes the stored summary, and the summaries of
// earlier builders ranked the two together by severity. The other classes
// keep the order those summaries had (a triage problem exists only from
// builder 22).
func summaryClass(f Finding) int {
	return max(1, ValidationClass(f))
}

// ReferenceNotActionableSince is the first builder whose summary keeps a
// supported or reproduced finding in the reference group (findings[].reference)
// out of the actionable count and the items to check first, as it already
// kept the pending ones out of them. Earlier builders counted it.
const ReferenceNotActionableSince = DirectReviewSince

// ComputeSummary is the single source of every count a format shows, by the
// rules of this builder.
func ComputeSummary(findings []Finding, obs []Observation) Summary {
	return ComputeSummaryAt(BuilderVersion, findings, obs)
}

// ComputeSummaryAt is ComputeSummary by the rules of builder version: a
// revision's counts recomputed under another disposition view follow the
// rules its builder applied.
func ComputeSummaryAt(version string, findings []Finding, obs []Observation) Summary {
	referenceOut := builderAtLeast(version, ReferenceNotActionableSince)
	staticRecheck := builderAtLeast(version, StaticRecheckSince)
	unrecheckedListed := builderAtLeast(version, UnrecheckedListedSince)
	s := Summary{TotalFindings: len(findings), RawObservations: len(obs), Priorities: []string{}}
	settled := map[string]bool{}
	for _, o := range obs {
		settled[o.ID] = judgementSettles(o)
		if o.EvidenceState != EvidenceVerified {
			s.UnresolvedObservations++
		}
		if o.Metric != nil {
			s.MetricObservations++
		}
	}
	type cand struct {
		f    Finding
		rank int
	}
	var cands []cand
	for _, f := range findings {
		if hiddenDisposition[f.Disposition] {
			s.HiddenFindings++
		}
		if improvement(f) && f.Validation != ValidationRefuted {
			// An improvement is neither to fix nor to confirm: the analysis
			// lists it in its own result item. One the recheck found wrong
			// is counted with the other wrong problems.
			continue
		}
		// A static analysis row with an answered recheck counts as a
		// candidate with that recheck does (StaticRecheckSince): supported
		// is actionable, refuted neither actionable nor pending,
		// inconclusive pending.
		if x := f.Recheck; staticRecheck && x != nil && record.RecheckAnswered(x.Outcome) {
			f.Validation = x.Outcome
		}
		switch f.Validation {
		case "supported", "reproduced":
			if FindingHypothesisNotShipped(f) || (referenceOut && f.Reference != "") {
				// Listed with its verified state, not an action item: a
				// hypothesis about diagnostics outside shipped code, or a
				// reference result (test or example code, a rule the
				// repository turned off).
				continue
			}
			if !hiddenDisposition[f.Disposition] {
				s.ActionableFindings++
				if f.Problem != nil && standingOf(f).Folded() {
					// Counted, never one to check first: it is rare or does
					// not happen now.
					continue
				}
				cands = append(cands, cand{f, summaryClass(f)})
			}
		case "unreviewed", "inconclusive":
			if findingHeldBack(f) {
				// Listed, not pending: it was not verified by design, or it
				// is about diagnostics outside shipped code.
				continue
			}
			if len(f.ObservationIDs) > 0 && !slices.ContainsFunc(f.ObservationIDs, func(id string) bool { return !settled[id] }) {
				// The static analysis stage read it: it is no problem, or a
				// problem of the analysis stands for it.
				continue
			}
			s.PendingCandidates++
			// A reference result (builder ResultGradeSince) is not one to
			// check first, nor a direct review finding the recheck did not
			// answer (UnrecheckedListedSince): it stays on the default list
			// as "다시 확인 못 함", never as an item to check first.
			if unrecheckedListed && UnrecheckedListed(f) || f.Problem != nil {
				continue
			}
			if !hiddenDisposition[f.Disposition] && f.Reference == "" {
				cands = append(cands, cand{f, summaryClass(f)})
			}
		case "refuted":
			s.RefutedFindings++
		}
	}
	sort.SliceStable(cands, func(a, b int) bool {
		x, y := cands[a], cands[b]
		if x.rank != y.rank {
			return x.rank < y.rank
		}
		if severityRank[x.f.Severity] != severityRank[y.f.Severity] {
			return severityRank[x.f.Severity] < severityRank[y.f.Severity]
		}
		return findingKey(x.f) < findingKey(y.f)
	})
	for i := 0; i < len(cands) && i < 5; i++ {
		s.Priorities = append(s.Priorities, cands[i].f.ID)
	}
	return s
}

package report

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// LimEarlierProblemsLeftOut counts the problems the last analysis left that
// this one did not go on with: there was no room for them, or no report could
// show them.
const LimEarlierProblemsLeftOut = "earlier_problems_left_out"

var earlierStates = []string{EarlierKept, EarlierConfirmed, EarlierFixed, EarlierNotChecked}

// problemStages are the stages that record problems.
var problemStages = []domain.Stage{domain.StageBuild, domain.StageStaticAnalysis, domain.StageStructure, domain.StageTest, domain.StageCodeReview, domain.StageConformance, domain.StageApp, domain.StageLoad}

// refutedVerdict reports a problem that is none of this source: it was found
// wrong, or it is fixed.
func refutedVerdict(verdict string) bool { return verdict == VerdictWrong || verdict == VerdictFixed }

// seenVerdict reports a problem the recheck saw to be there.
func seenVerdict(verdict string) bool {
	return verdict == VerdictReproduced || verdict == VerdictByCode
}

// earlier is what the last analysis left as the environment stage recorded it
// for all of them; nil for an analysis that went on from none.
func (s *stagesRead) earlier() *stagedoc.Earlier {
	if rec := s.records[string(domain.StageEnvironment)]; rec != nil {
		return rec.doc.Earlier
	}
	return nil
}

// carry adds the problems the last analysis left to those of this one, each
// with the verdict this recheck came to. One the report could not show does not
// go on; it is counted with those there was no room for.
func (s *stagesRead) carry() {
	left := s.earlier()
	if left == nil {
		return
	}
	s.leftOut = left.MoreProblems
	for i := range left.Problems {
		x := &left.Problems[i]
		p := &foundProblem{stage: x.Stage, e: x.Entry, verdict: s.verdicts[entry(x.Entry).str("id")], left: x, index: i}
		if s.byID[p.e.str("id")] != nil || !s.shows(p) {
			s.leftOut++
			continue
		}
		s.byID[p.e.str("id")] = p
		s.problems = append(s.problems, p)
	}
}

// shows reports a carried problem every reader of the report could show, with
// its places in this source. It is of a report that passed the same checks, so
// one that does not is one this record spoiled.
func (s *stagesRead) shows(p *foundProblem) bool {
	v := entry(p.left.Verdict)
	if !slices.Contains(problemStages, domain.Stage(p.stage)) || itemCategory[p.e.str("result_item")] == "" || !severities[p.e.str("severity")] || !validInstant(p.left.FoundAt) {
		return false
	}
	for _, field := range []string{"id", "checklist_id", "promise_id"} {
		if id := p.e.str(field); id != "" && !recordID.MatchString(id) {
			return false
		}
	}
	for _, e := range []entry{p.e, v} {
		if o := e.str("occurs"); o != "" && !slices.Contains(problemOccurs, o) {
			return false
		}
		if slices.ContainsFunc(e.strs("locations"), func(text string) bool {
			at, ok := placeOf(text)
			return !ok || s.index[at.Path] == ""
		}) {
			return false
		}
	}
	if slices.ContainsFunc(p.left.Gone, func(text string) bool { _, ok := placeOf(text); return !ok }) ||
		json.Unmarshal(p.left.FingerprintBasis, &p.basis) != nil {
		return false
	}
	f := Finding{Fingerprint: p.left.Fingerprint, FingerprintBasis: &p.basis, Disposition: "open", Problem: &FindingProblem{Earlier: &ProblemEarlier{}}}
	for _, l := range p.e.places("locations") {
		f.Locations = append(f.Locations, s.location(l))
	}
	return validBasis(f)
}

// carried is where a problem of an earlier analysis comes from, with what this
// one made of it: verdict is the one it has now.
func (p *foundProblem) carried(verdict string) *ProblemEarlier {
	left := p.left
	out := &ProblemEarlier{State: EarlierKept, FoundRunID: left.FoundRunID, FoundAt: left.FoundAt, EvidenceRunID: left.EvidenceRunID, Commands: append([]string{}, left.Commands...),
		Changed: left.State != stagedoc.ProblemSame, Gone: slices.Clone(left.Gone)}
	switch {
	case p.verdict == nil && left.Again():
		out.State = EarlierNotChecked
	case p.verdict == nil:
	case verdict == VerdictFixed:
		out.State = EarlierFixed
	default:
		out.State = EarlierConfirmed
	}
	if out.State == EarlierConfirmed && seenVerdict(verdict) {
		out.Changed, out.Gone = false, nil // as the source is now
	}
	return out
}

// moved is the problem where the recheck found it: the places it names stand
// for those the last analysis knew, unless it named none or the problem is not
// known by any place.
func (p *foundProblem) moved(verdict string) entry {
	if p.left == nil || refutedVerdict(verdict) || len(p.verdict.places("locations")) == 0 || len(p.basis.Paths) == 0 {
		return p.e
	}
	e := maps.Clone(p.e)
	e["locations"] = p.verdict["locations"]
	return e
}

// hidden are the findings of the problems a person had put aside when the
// analysis started.
func (s *stagesRead) hidden() map[string]bool {
	out := map[string]bool{}
	if s != nil {
		for _, p := range s.problems {
			if p.left != nil && p.left.Hidden {
				out[p.f.ID] = true
			}
		}
	}
	return out
}

// earlierOf is what an analysis says of the one it went on from, nil when it
// went on from none.
func (s *stagesRead) earlierOf(a *Analysis) *AnalysisEarlier {
	left := s.earlier()
	if left == nil {
		return nil
	}
	findings := make(map[string]Finding, len(s.problems))
	for _, p := range s.problems {
		findings[p.f.ID] = p.f
	}
	out := a.countEarlier(findings)
	out.RunID, out.FinishedAt = left.RunID, left.FinishedAt
	return &out
}

// countEarlier counts the listed problems by where they come from.
func (a *Analysis) countEarlier(findings map[string]Finding) AnalysisEarlier {
	var out AnalysisEarlier
	for _, item := range ProblemItems {
		x := a.Results.Of(item)
		out.Fixed += len(x.FixedFindingIDs)
		for _, id := range x.FindingIDs {
			switch e := findings[id].Problem.Earlier; {
			case e == nil:
				out.New++
			case e.State == EarlierKept:
				out.Kept++
			case e.State == EarlierConfirmed:
				out.Confirmed++
			case e.State == EarlierNotChecked:
				out.NotChecked++
			}
		}
	}
	return out
}

// CarriedCount is how many of a report's action items an earlier analysis
// found (Summary.ActionableFindings counts them all).
func CarriedCount(r Report) int {
	carried := slices.DeleteFunc(slices.Clone(r.Findings), func(f Finding) bool { return f.Problem == nil || f.Problem.Earlier == nil })
	return ComputeSummaryAt(r.Builder.Version, carried, nil).ActionableFindings
}

// shownEarlier reports a problem that keeps the verdict of an earlier analysis,
// whose commands this report does not have.
func shownEarlier(f Finding) bool {
	return f.Problem != nil && f.Problem.Earlier != nil && (f.Problem.Earlier.State == EarlierKept || f.Problem.Earlier.State == EarlierNotChecked)
}

// validEarlier checks what a problem says of where it comes from: whole, of
// another analysis than run, and agreeing with its verdict and its commands.
func validEarlier(x *FindingProblem, run string) bool {
	e := x.Earlier
	if e == nil {
		return x.Verdict != VerdictFixed
	}
	argued := e.State == EarlierConfirmed || e.State == EarlierFixed
	switch {
	case !slices.Contains(earlierStates, e.State) || !validInstant(e.FoundAt) || slices.Contains([]string{"", run}, e.FoundRunID) || slices.Contains([]string{"", run}, e.EvidenceRunID):
		return false
	case e.Commands == nil || slices.ContainsFunc(e.Commands, func(id string) bool { return !commandID.MatchString(id) }) || slices.ContainsFunc(e.Gone, func(at string) bool { _, ok := placeOf(at); return !ok }):
		return false
	case (e.State == EarlierFixed) != (x.Verdict == VerdictFixed) || x.Verdict == VerdictWrong && !argued:
		return false
	case !argued && len(x.Commands) > 0 || !argued && x.Verdict == VerdictReproduced && len(e.Commands) == 0:
		return false
	}
	return e.State != EarlierConfirmed || !seenVerdict(x.Verdict) || !e.Changed && len(e.Gone) == 0
}

func validInstant(at string) bool {
	_, err := time.Parse(time.RFC3339Nano, at)
	return err == nil
}

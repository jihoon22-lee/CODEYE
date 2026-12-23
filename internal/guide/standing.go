package guide

import (
	"cmp"
	"slices"
)

// How often a problem happens, the values of occurs.
const (
	OccursUsual     = "usual"
	OccursSometimes = "sometimes"
	OccursRare      = "rare"
	OccursNone      = "none"
)

// occurrences orders them. A record from before the field says nothing: its
// problem comes after the ones that are known to happen.
var occurrences = []string{OccursUsual, OccursSometimes, "", OccursRare, OccursNone}

// Standing is where a problem stands once it was argued again. The report
// places the problems by it, and the summary chooses the ones to see first
// from the order it gives.
type Standing struct {
	// Item, Severity and Occurs are the recheck's, and the finding stage's
	// where the recheck says nothing.
	Item, Severity, Occurs string
	// Verdict is unconfirmed where the recheck came to no other.
	Verdict string
	// Promise: the recheck names a promise the problem breaks.
	Promise bool
}

// Stand is where problem stands with the verdict of the recheck, nil for one
// it did not come to. A real problem that breaks no promise and harms nobody
// is an improvement (A202).
func Stand(problem, verdict Entry) Standing {
	s := Standing{Item: problem.Str("result_item"), Severity: problem.Str("severity"), Occurs: problem.Str("occurs"),
		Verdict: VerdictUnconfirmed, Promise: verdict.Str("broken_promise") != ""}
	if v := verdict.Str("verdict"); v == VerdictReproduced || v == VerdictByCode || v == VerdictWrong || v == VerdictFixed {
		s.Verdict = v
	}
	if v := verdict.Str("severity"); slices.Contains(severities, v) {
		s.Severity = v
	}
	s.Occurs = cmp.Or(verdict.Str("occurs"), s.Occurs)
	if s.Confirmed() && !s.Promise && verdict.Str("user_harm") == "" {
		s.Item = ItemImprovement
	}
	return s
}

// Confirmed reports a problem the recheck found to be real.
func (s Standing) Confirmed() bool {
	return s.Verdict == VerdictReproduced || s.Verdict == VerdictByCode
}

// Folded reports a problem that is rare or does not happen now and is not
// severe: the report folds it below the others. What makes a weakness rare is
// what an attacker does on purpose, so one is folded only when it does not
// happen.
func (s Standing) Folded() bool {
	if s.Severity == severities[0] || s.Severity == severities[1] {
		return false
	}
	return s.Occurs == OccursNone || s.Occurs == OccursRare && s.Item != itemVulnerability
}

// part is the part of a list the problem stands in: confirmed, not confirmed,
// folded.
func (s Standing) part() int {
	switch {
	case s.Folded():
		return 2
	case !s.Confirmed():
		return 1
	}
	return 0
}

// Compare orders problems as they are read: by the part they stand in, and in
// each the severe ones first, then the ones that break a promise, then the
// ones that happen often.
func (s Standing) Compare(o Standing) int {
	kept := func(x Standing) int {
		if x.Promise {
			return 0
		}
		return 1
	}
	return cmp.Or(cmp.Compare(s.part(), o.part()),
		cmp.Compare(slices.Index(severities, s.Severity), slices.Index(severities, o.Severity)),
		cmp.Compare(kept(s), kept(o)),
		cmp.Compare(slices.Index(occurrences, s.Occurs), slices.Index(occurrences, o.Occurs)))
}

// Candidate is a problem to choose from, with where it stands.
type Candidate struct {
	Problem Entry
	Standing
}

// Candidates are the problems of r, found by it or left by an earlier
// analysis, the summary chooses the ones to see first from, in the order to
// see them: the confirmed ones that are not folded, without any the ones that
// are not confirmed, and without those the folded ones. One the recheck found
// wrong or fixed is never among them, nor one a person put aside, nor one
// outside reports, the problems beside the change of a pull request.
func (p *Pack) Candidates(r *Result, outside func(Entry) bool) []Candidate {
	verdicts := map[string]Entry{}
	for _, v := range r.List("recheck.verdicts") {
		verdicts[v.Str("problem_id")] = v
	}
	var out []Candidate
	add := func(e, last Entry) {
		v := verdicts[e.Str("id")]
		if v == nil {
			v = last
		}
		if s := Stand(e, v); s.Verdict != VerdictWrong && s.Verdict != VerdictFixed && (outside == nil || !outside(e)) {
			out = append(out, Candidate{e, s})
		}
	}
	for _, e := range p.Problems(r) {
		add(e, nil)
	}
	for _, c := range r.Earlier.Problems {
		if !c.Hidden {
			add(c.Entry, c.Verdict)
		}
	}
	slices.SortStableFunc(out, func(a, b Candidate) int {
		return cmp.Or(a.Compare(b.Standing), cmp.Compare(a.Problem.Str("id"), b.Problem.Str("id")))
	})
	for i, c := range out {
		if c.part() != out[0].part() {
			return out[:i]
		}
	}
	return out
}

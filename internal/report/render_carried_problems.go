package report

import (
	"slices"
	"strings"
	"time"
)

// What the exports say of the problems an earlier analysis found
// (docs/REPORT.md#carried-problems). A report that went on from none says
// nothing of them, so none of this is drawn there.

// The words of the lists for what became of a problem, beside the states: one
// this analysis found, one a person had put aside, which nobody argues again
// though its code changed, and one that was argued again and is still not
// settled.
const (
	earlierNew       = "new"
	earlierAside     = "aside"
	earlierUnsettled = "unsettled"
)

func earlierWord(f Finding) string {
	x := f.Problem
	switch {
	case x == nil || x.Earlier == nil:
		return earlierNew
	case x.Earlier.State == EarlierKept && x.Earlier.Changed:
		return earlierAside
	case x.Earlier.State == EarlierConfirmed && x.Verdict == VerdictUnconfirmed:
		return earlierUnsettled
	}
	return x.Earlier.State
}

// earlierText is what became of a problem of an earlier analysis in a sentence.
func earlierText(l Locale, f Finding) string {
	word := earlierWord(f)
	switch {
	case word == EarlierConfirmed && f.Problem.Verdict == VerdictWrong:
		word = VerdictWrong
	case word == EarlierNotChecked && f.Problem.Earlier.Changed:
		word = "changed"
	}
	return l.Label("analysis.earlier_said." + word)
}

// earlierCell is the word for a list, with when the problem was found first.
func earlierCell(l Locale, f Finding) secCell {
	c := txt(l.Label("analysis.earlier." + earlierWord(f)))
	if f.Problem != nil && f.Problem.Earlier != nil {
		c.Note = tf(l, "analysis.found_first", minuteOf(f.Problem.Earlier.FoundAt))
	}
	return c
}

// minuteOf is an instant of the report to the minute.
func minuteOf(at string) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return at
	}
	return t.UTC().Format("2006-01-02 15:04 MST")
}

// earlierFacts are the numbers at the top of the report: how many of its
// problems are new, went on and are fixed.
func earlierFacts(l Locale, a *Analysis) []exportSeverityCount {
	if a.Earlier == nil {
		return nil
	}
	var out []exportSeverityCount
	for _, x := range []struct {
		code string
		n    int
	}{{earlierNew, a.Earlier.New}, {"carried", a.Earlier.Carried()}, {EarlierFixed, a.Earlier.Fixed}} {
		out = append(out, exportSeverityCount{Code: x.code, Label: l.Label("analysis.earlier." + x.code), Count: x.n})
	}
	return out
}

// earlierLead says which analysis this one went on from and what became of the
// problems that went on.
func (p analysisPage) earlierLead() string {
	e := p.a.Earlier
	out := tf(p.l, "analysis.earlier_lead", minuteOf(e.FinishedAt), e.Carried())
	for _, x := range []struct {
		state string
		n     int
	}{{EarlierKept, e.Kept}, {EarlierConfirmed, e.Confirmed}, {EarlierNotChecked, e.NotChecked}} {
		if x.n > 0 {
			out += " · " + p.l.Label("analysis.earlier."+x.state) + " " + itoa(x.n)
		}
	}
	return out
}

// fixedTable lists the problems that are no longer there, with what showed it.
func (p analysisPage) fixedTable(ids []string) *secTable {
	l := p.l
	t := &secTable{NoteBelow: true, Head: []string{l.Label("col.finding"), l.Label("col.severity"), l.Label("analysis.col.fixed_by"), l.Label("analysis.problem.found_at")}}
	for _, id := range ids {
		f := p.findings[id]
		why := textCell(f.Problem.VerdictReason)
		if len(f.Problem.Commands) > 0 {
			why.Note = l.Label("analysis.field.evidence") + " " + strings.Join(f.Problem.Commands, ", ")
		}
		t.Rows = append(t.Rows, []secCell{{Text: f.Title, Anchor: id}, txt(lab(l, "severity", f.Severity)), why, txt(minuteOf(f.Problem.Earlier.FoundAt))})
	}
	return t
}

// earlierNotes are the lines of a problem an earlier analysis found: which one
// and when, what became of it, and the analysis its verdict is of where this
// one did not argue it again.
func earlierNotes(l Locale, f Finding, includeUnsettled bool) []secItem {
	e := f.Problem.Earlier
	if e == nil {
		return nil
	}
	run := l.Label("analysis.run")
	out := []secItem{
		{Label: l.Label("analysis.problem.found_at"), Text: minuteOf(e.FoundAt) + " · " + run, Codes: []string{e.FoundRunID}},
		{Label: l.Label("analysis.earlier"), Text: earlierText(l, f)},
	}
	if shownEarlier(f) || includeUnsettled && f.Problem.Verdict == VerdictUnconfirmed {
		if len(e.Commands) > 0 {
			run = l.Label("analysis.field.command_id") + " " + strings.Join(e.Commands, ", ") + " · " + run
		}
		out = append(out, secItem{Label: l.Label("analysis.problem.earlier_basis"), Text: run, Codes: []string{e.EvidenceRunID}})
	}
	if len(e.Gone) > 0 {
		out = append(out, secItem{Label: l.Label("analysis.problem.gone"), Codes: e.Gone})
	}
	return out
}

// countFixedToo names the count of the wrong problems for the fixed ones it
// holds too, where there are any.
func countFixedToo(l Locale, r Report, rows []countRow) []countRow {
	if a := r.Analysis; a != nil && a.Earlier != nil && a.Earlier.Fixed > 0 {
		for i, x := range rows {
			if x.Name == "refuted_findings" || x.Name == SectionCodeReview+".refuted" {
				rows[i].Label = l.Label("count.refuted_or_fixed")
			}
		}
	}
	return rows
}

func problemFixed(f Finding) bool { return f.Problem != nil && f.Problem.Verdict == VerdictFixed }

// counterKey is the label of the evidence against a finding: of a fixed problem
// it is what showed that it is fixed.
func counterKey(f Finding) string {
	if problemFixed(f) {
		return "opening.fixed_evidence"
	}
	return "opening.counterevidence"
}

// carriedRecord reports the evidence that is the record of an earlier
// analysis's problem.
func carriedRecord(f Finding, e Evidence) bool {
	return f.Problem != nil && f.Problem.Earlier != nil && e.Kind == "tool"
}

// evidenceText names the part a finding's evidence plays and its kind.
func evidenceText(l Locale, f Finding, e Evidence) string {
	key, kind := "finding.evidence", e.Kind
	if slices.Contains(f.CounterevidenceIDs, e.ID) {
		key = counterKey(f)
	}
	if carriedRecord(f, e) {
		kind = "record"
	}
	return l.Label(key) + " · " + lab(l, "evidence_kind", kind)
}

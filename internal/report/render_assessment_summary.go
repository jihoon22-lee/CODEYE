package report

func (r Report) hasReadingSummary() bool {
	return r.Analysis != nil && r.Analysis.Assessment != nil && builderAtLeast(r.Builder.Version, AssessmentSummarySince)
}

// The stored unconfirmed count is scoped to the initially open group.
// A disclosure state does not change the verdict of a displayed question.
func (p analysisPage) pendingCount(group AnalysisProblems) int {
	if !p.v.R.hasReadingSummary() {
		return group.Unconfirmed
	}
	return pendingVerdicts(p.findings, group)
}

func pendingVerdicts(findings map[string]Finding, group AnalysisProblems) int {
	n := 0
	for _, id := range group.FindingIDs {
		if unconfirmedProblem(findings[id]) {
			n++
		}
	}
	return n
}

// Build the two reading levels from the same assessment. The summary
// carries the first decisions, their evidence and a compact index of the
// remaining cases. Do not materialize the command or artifact tables.
func (p analysisPage) readingSummary() []secBlock {
	l, x := p.l, p.a.Assessment
	lead := p.opening()
	lead.Title = l.Label("assessment.summary")
	var verified []string
	for _, item := range p.a.Checklist {
		if item.Level == LevelWorks {
			verified = append(verified, p.items[item.ID])
		}
	}
	if len(verified) > 0 {
		lead.Parts = append(lead.Parts, secPart{Heading: l.Label("assessment.verified"), Paras: []string{shortList(l, verified)}})
	}

	sections := []secBlock{lead}
	details := secBlock{ID: SectionResults, Title: l.Label("assessment.evidence")}
	shown := make(map[string]bool, len(x.Cases))
	for _, g := range []struct {
		label string
		ids   []string
	}{
		{"actions", x.Actions}, {"investigate", x.Investigate},
	} {
		if len(g.ids) == 0 {
			continue
		}
		group := secPart{Heading: lab(l, "assessment", g.label)}
		for _, id := range g.ids {
			shown[id] = true
			group.Cards = append(group.Cards, p.decisionCard(p.findings[id]))
		}
		details.Parts = append(details.Parts, group)
	}
	var other []string
	for _, c := range x.Cases {
		if !shown[c.FindingID] {
			other = append(other, c.FindingID)
		}
	}
	if len(other) > 0 {
		table := p.problemTable(other)
		table.NoteBelow = true
		table.RowIDs = other
		for i, id := range other {
			f := p.findings[id]
			cell := &table.Rows[i][0]
			cell.Anchor = "" // this row is the target
			if related := p.v.cases[id].RelatedFindingID; related != "" {
				cell.Anchor = related
				cell.Text = l.Label("assessment.relatedQuestion") + " · " + cell.Text
			}
			if unconfirmedProblem(f) {
				cell.Note = lab(l, "assessment.follow", followUpKey(p.v.cases[id], p.v.R.Export.IncludeCode))
			} else if n := p.v.cases[id].Text; n != nil {
				cell.Text, cell.Note = n.Heading, n.Action
			} else {
				cell.Note = said(f.Recommendation.Summary)
			}
		}
		details.Parts = append(details.Parts, secPart{Heading: l.Label("assessment.others"), Table: table})
	}
	// Some tool findings have no stage problem. Preserve independent
	// priorities without repeating tools already represented by a case.
	if o := p.v.R.opening(); o != nil {
		tools := secPart{Heading: l.Label("assessment.tools")}
		for _, id := range o.Actions {
			if f := p.findings[id]; f.Problem == nil {
				tools.Cards = append(tools.Cards, p.v.findingCard(f))
			}
		}
		if len(tools.Cards) > 0 {
			details.Parts = append(details.Parts, tools)
		}
	}
	if len(details.Parts) > 0 {
		sections = append(sections, details)
	}
	return sections
}

func (p analysisPage) decisionCard(f Finding) secCard {
	l, d := p.l, p.v.cases[f.ID]
	place := p.assessmentPlace(f).Text
	c := secCard{ID: f.ID, Title: f.Title, State: findingState(l, f), Severity: lab(l, "severity", f.Severity),
		Location: place, ShortLocation: place, Tone: "attention"}
	if standingOf(f).Confirmed() {
		c.Tone = "ready"
	}
	c.Lines = []secItem{{Label: l.Label("analysis.col.place"), Text: place}}
	if p.a.Earlier != nil {
		c.Lines = append(c.Lines, secItem{Label: l.Label("analysis.earlier"), Text: earlierText(l, f)})
	}
	if n := d.Text; n != nil {
		c.Title = n.Heading
		c.Lines = append(c.Lines, secItem{Label: l.Label("assessment.cause"), Text: n.Cause},
			secItem{Label: l.Label("assessment.verify"), Text: n.Verify})
	} else if reason := said(f.Problem.VerdictReason); reason != "" {
		c.Lines = append(c.Lines, secItem{Label: l.Label("analysis.field.reason"), Text: reason})
	}
	// Compare the two observations together, including dissent. Never
	// treat a plan or an unmatched control as proof of reproduction.
	for _, t := range d.Trials {
		if !t.supportsReproduction(f, p.v.R.Export.IncludeCode) {
			continue
		}
		if !p.v.R.Export.IncludeCode {
			c.Lines = append(c.Lines, secItem{Label: l.Label("assessment.trial_refs"), Codes: []string{t.Experiment, t.Normal}})
			continue
		}
		for _, o := range []struct{ label, condition, expected, actual, command string }{
			{"actual", t.Condition, t.Expected, t.Actual, t.Experiment},
			{"control_actual", t.Control, t.ControlExpected, t.ControlActual, t.Normal},
		} {
			row := secItem{Label: lab(l, "assessment", o.label), Text: tf(l, "assessment.compare", said(o.condition), said(o.expected), said(o.actual))}
			row.Codes = []string{o.command}
			c.Lines = append(c.Lines, row)
		}
	}
	seen := make(map[string]bool, len(d.Dissent))
	for _, op := range d.Dissent {
		row := secItem{Label: l.Label("assessment.dissent"), Text: lab(l, "analysis.value", op.Result) + " · " + op.Note}
		if !seen[row.Text] {
			seen[row.Text] = true
			c.Context = append(c.Context, row)
		}
	}
	return c
}

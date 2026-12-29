package report

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// FollowUpSince puts an observation-based next check in the summary.
// Earlier exports keep their original, full verdict explanation.
const FollowUpSince = 47

// AssessmentSummarySince keeps detailed logs in the full report and
// counts unresolved cases regardless of the initial disclosure state.
const AssessmentSummarySince = 48

// A failed control cannot overrule a usable retry. No comparison can
// be inferred from a pair whose output values were withheld.
func followUpKey(d AssessmentCase, withCode bool) string {
	if !withCode {
		return "record"
	}
	measured, matched := false, false
	for _, t := range d.Trials {
		if t.Normal == "" || t.Experiment == "" {
			continue
		}
		measured = true
		if t.ControlActual == t.ControlExpected {
			if t.Actual != t.Expected {
				return "difference"
			}
			matched = true
		}
	}
	switch {
	case matched:
		return "match"
	case measured:
		return "control"
	case len(d.Trials) > 0:
		return "trial"
	case len(d.Dissent) > 0:
		return "dispute"
	default:
		return "usage"
	}
}

func phaseName(l Locale, stage string) string {
	for _, phase := range domain.AnalysisPhases {
		if slices.Contains(phase.Stages, domain.Stage(stage)) {
			return lab(l, "assessment.phase", string(phase.Key))
		}
	}
	return stage
}

// Quote the same source in the action list and in the decision it opens.
func (p analysisPage) assessmentPlace(f Finding) secCell {
	if n := p.v.cases[f.ID].Text; n != nil {
		for _, e := range f.Evidence {
			if e.ID != n.EvidenceID {
				continue
			}
			if loc := e.Location; loc != nil {
				return code(displayLocation(sourceRange(loc.Path, loc.StartLine, loc.EndLine)))
			}
			if e.CommandID != "" {
				return code(e.CommandID)
			}
			break
		}
	}
	return p.place(f)
}

// Both layouts use the same order and links. The number of urgent
// decisions, open questions and limits determines the summary's length.
func (p analysisPage) assessment(lead secPart, counts *secTable) secBlock {
	l, x := p.l, p.a.Assessment
	lead.Heading = cmp.Or(x.Heading, l.Label("assessment.lead"))
	folded, pending := 0, 0
	for _, item := range ProblemItems {
		q := p.a.Results.Of(item)
		folded += q.Folded
		pending += p.pendingCount(*q)
	}
	lead.Paras = append(lead.Paras, tf(l, "assessment.total", len(x.Cases), len(x.Cases)-folded, folded, pending))
	if r := p.v.R; r.hasReadingSummary() && r.Summary.Areas != nil && r.Summary.Areas.Gaps > 0 {
		lead.Paras = append(lead.Paras, tf(l, "assessment.gap_count", r.Summary.Areas.Gaps))
	}
	if x.Editing != "complete" {
		lead.Paras = append(lead.Paras, l.Label("assessment.no_editor"))
	}
	parts := []secPart{lead}
	for _, group := range []struct {
		name string
		ids  []string
	}{{"actions", x.Actions}, {"investigate", x.Investigate}} {
		if len(group.ids) == 0 {
			if group.name == "actions" {
				parts = append(parts, secPart{Paras: []string{l.Label("assessment.no_action")}})
			}
			continue
		}
		section := secPart{Heading: lab(l, "assessment", group.name)}
		follow := group.name == "investigate" && builderAtLeast(p.v.R.Builder.Version, FollowUpSince)
		impactTitle, actionTitle := "assessment.impact", "assessment.action"
		if follow {
			impactTitle, actionTitle = "assessment.possible", "assessment.next"
		}
		t := &secTable{NoteBelow: true, Head: []string{l.Label("col.finding"), l.Label(impactTitle), l.Label("analysis.col.place"), l.Label(actionTitle)}}
		for _, id := range group.ids {
			f := p.findings[id]
			title, impact, action := f.Title, said(f.Impact), said(f.Recommendation.Summary)
			place := p.assessmentPlace(f)
			if n := p.v.cases[id].Text; n != nil {
				title, impact, action = n.Heading, n.Impact, n.Action
			}
			label := secCell{Anchor: id, Text: title, Note: lab(l, "severity", f.Severity) + " · " + findingState(l, f)}
			what := textCell(impact)
			if len(f.Conditions) > 0 {
				what.Note = said(f.Conditions[0].Statement)
			}
			if follow {
				action = lab(l, "assessment.follow", followUpKey(p.v.cases[id], p.v.R.Export.IncludeCode))
			} else if group.name == "investigate" && f.Problem != nil {
				place.Note = said(f.Problem.VerdictReason)
			}
			t.Rows = append(t.Rows, []secCell{label, what, place, textCell(action)})
		}
		section.Table = t
		parts = append(parts, section)
	}
	phases := &secTable{Head: []string{l.Label("analysis.field.stage"), l.Label("col.status")}}
	for _, phase := range x.Phases {
		phases.Rows = append(phases.Rows, []secCell{txt(lab(l, "assessment.phase", string(phase.ID))), txt(lab(l, "analysis.value", phase.Status))})
	}
	heading := l.Label("assessment.scope")
	if p.v.R.hasReadingSummary() {
		heading = l.Label("assessment.phase_status")
	}
	parts = append(parts, secPart{Heading: heading, Table: phases}, secPart{Table: counts})
	limits := secPart{Heading: l.Label("assessment.limits")}
	seen := map[string]bool{}
	for _, u := range p.a.Results.NotDone.Parts {
		name := cmp.Or(said(u.Title), p.stages[u.Stage], u.Stage)
		text := strings.Join(slices.DeleteFunc([]string{said(u.Reason), said(u.Unblock)}, func(s string) bool { return s == "" }), " · ")
		if key := name + "\x00" + text; !seen[key] {
			seen[key] = true
			limits.List = append(limits.List, secItem{Label: name, Text: cmp.Or(text, l.Label("assessment.check"))})
		}
	}
	if len(limits.List) > 0 {
		parts = append(parts, limits)
	}
	return p.block(SectionAnalysis, parts...)
}

// Keep the source record beside the prose, including alternative
// observations and the two separate commands of a controlled trial.
func (v secView) readingNotes(f Finding) []secItem {
	original := problemNotes(v.L, v.R, f)
	d, ok := v.cases[f.ID]
	if !ok {
		return original
	}
	var out []secItem
	add := func(key, text, cmd string) {
		if text = said(text); text != "" {
			line := secItem{Label: lab(v.L, "assessment", key), Text: text}
			if cmd != "" {
				line.Codes = []string{cmd}
			}
			out = append(out, line)
		}
	}
	if id := v.counterpart[f.ID]; id != "" {
		key := "relatedQuestion"
		if d.RelatedFindingID != "" {
			key = "relatedObservation"
		}
		out = append(out, secItem{Label: lab(v.L, "assessment", key), Text: v.findings[id].Title, Link: id})
	}
	if n := d.Text; n != nil {
		out = append(out, secItem{Label: n.Topic, Text: n.Heading})
		add("impact", n.Impact, "")
		add("cause", n.Cause, "")
		add("action", n.Action, "")
		add("verify", n.Verify, "")
	}
	for _, t := range d.Trials {
		add("condition", t.Condition, "")
		add("expected", t.Expected, "")
		add("actual", cmp.Or(t.Actual, v.L.Label("assessment.check")), t.Experiment)
		add("control", t.Control, "")
		add("control_expected", t.ControlExpected, "")
		add("control_actual", cmp.Or(t.ControlActual, v.L.Label("assessment.check")), t.Normal)
	}
	for _, op := range d.Dissent {
		add("dissent", lab(v.L, "analysis.value", op.Result)+" · "+op.Note, "")
	}
	return append(out, original...)
}

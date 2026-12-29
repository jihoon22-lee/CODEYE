package report

import (
	"reflect"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func validateAssessment(r Report, findings map[string]Finding, commands map[string]bool) error {
	a := r.Analysis
	x := a.Assessment
	paired := slices.ContainsFunc(r.Tasks, func(t Task) bool { return t.Key == stagedoc.JudgmentTask })
	if x == nil {
		if paired && builderAtLeast(r.Builder.Version, AssessmentSince) {
			return invalidf("missing assessment for peer review")
		}
		return nil
	}
	if !builderAtLeast(r.Builder.Version, AssessmentSince) || x.Revision != domain.NewAnalysisRevision(x.Revision.GuideSHA256) || !hex64.MatchString(x.Revision.GuideSHA256) {
		return invalidf("invalid assessment revision")
	}
	if x.Cases == nil || x.Sources == nil || x.Actions == nil || x.Investigate == nil ||
		!slices.Contains([]string{"complete", "partial", "fallback"}, x.Editing) || !slices.Equal(x.Phases, phaseResults(a.Stages)) {
		return invalidf("inconsistent assessment sections")
	}
	if slices.ContainsFunc(x.Phases, func(p AssessmentPhase) bool { return !slices.Contains(stageStatuses, p.Status) }) {
		return invalidf("invalid assessment phase status")
	}
	if len(x.Sources) > 0 && (x.Editing == "fallback" || r.Export.IncludeCode && x.Heading == "") {
		return invalidf("subjects without a lead")
	}
	for _, stage := range a.Stages {
		if stage.Recorded && stage.GuideSHA256 != x.Revision.GuideSHA256 {
			return invalidf("assessment guide differs from stage %s", stage.ID)
		}
	}
	actions, investigate, order := a.assessmentOrder(findings)
	if !slices.Equal(x.Actions, actions) || !slices.Equal(x.Investigate, investigate) || len(order) != len(x.Cases) {
		return invalidf("assessment order differs from the findings")
	}
	if !r.Export.IncludeCode && !reflect.DeepEqual(x, redactAssessment(x)) {
		return invalidf("unredacted assessment")
	}
	if r.Export.IncludeCode {
		if (x.Heading == "") != (a.Overview == "") || x.Editing == "complete" && x.Heading == "" || x.Editing == "fallback" && x.Heading != "" {
			return invalidf("incomplete assessment lead")
		}
		if x.Heading != "" && (!stagedoc.EditorialText(x.Heading, 100) || !stagedoc.EditorialText(a.Overview, 1400) || len(x.Actions) > 0 && len(x.Sources) == 0) {
			return invalidf("invalid assessment lead")
		}
	}
	visible := map[string]bool{}
	byID := map[string]AnalysisCommand{}
	for _, c := range a.Commands {
		byID[c.ID] = c
	}
	issues := map[string]bool{}
	for _, c := range a.Checklist {
		issues["code_review."+c.ID] = true
	}
	for _, p := range a.Promises {
		issues["conformance."+p.ID] = true
	}
	for i, d := range x.Cases {
		f := findings[d.FindingID]
		if order[i] != d.FindingID || f.Problem == nil || visible[d.FindingID] {
			return invalidf("unlinked assessment detail")
		}
		visible[f.ID] = true
		if t := d.Text; t != nil {
			if !standingOf(f).Confirmed() || x.Editing == "fallback" || !slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.ID == t.EvidenceID }) ||
				!stagedoc.EditorialText(t.Topic, 40) || !stagedoc.EditorialText(t.Heading, 130) || !stagedoc.EditorialText(t.Impact, 600) ||
				!stagedoc.EditorialText(t.Cause, 900) || !stagedoc.EditorialText(t.Action, 600) || !stagedoc.EditorialText(t.Verify, 600) {
				return invalidf("unverified editorial detail %s", f.ID)
			}
		} else if r.Export.IncludeCode && x.Editing == "complete" && standingOf(f).Confirmed() {
			return invalidf("missing editorial detail %s", f.ID)
		}
		if len(d.Dissent) > 0 {
			groups := map[string]string{}
			for _, op := range d.Dissent {
				key := op.Stage + "." + op.Subject
				legal := []string{"problem", "clear", "not_tried"}
				if op.Stage == "conformance" {
					legal = []string{"met", "different", "partial", "missing", "not_tried"}
				}
				if !issues[key] || op.Note == "" || !slices.Contains(legal, op.Result) {
					return invalidf("unbound dissent %s", d.FindingID)
				}
				if old, ok := groups[key]; !ok {
					groups[key] = op.Result
				} else if old != op.Result {
					groups[key] = ""
				}
			}
			for _, same := range groups {
				if same != "" {
					return invalidf("missing competing observation for %s", d.FindingID)
				}
			}
		}
		mustProve := paired && f.Problem.Verdict == VerdictReproduced && !shownEarlier(f)
		for _, t := range d.Trials {
			if t.Condition == "" || t.Expected == "" || t.Control == "" || t.ControlExpected == "" {
				return invalidf("missing trial plan")
			}
			if t.Experiment == "" && t.Normal == "" && t.Actual == "" && t.ControlActual == "" {
				continue
			}
			probe, normal := byID[t.Experiment], byID[t.Normal]
			if !commands[t.Experiment] || !commands[t.Normal] || probe.Stage != normal.Stage || !slices.Contains([]string{"test", "app", "load"}, probe.Stage) || t.Experiment == t.Normal ||
				probe.ExitCode == nil || normal.ExitCode == nil || *probe.ExitCode != 0 || *normal.ExitCode != 0 || probe.Output == nil || normal.Output == nil || probe.Output.ArtifactID == "" || normal.Output.ArtifactID == "" || t.Actual == "" || t.ControlActual == "" {
				return invalidf("unobserved trial commands for %s", f.ID)
			}
			if t.supportsReproduction(f, r.Export.IncludeCode) {
				mustProve = false
			}
		}
		if mustProve {
			return invalidf("no controlled reproduction for %s", f.ID)
		}
	}
	linked := map[string]bool{}
	for _, c := range x.Cases {
		if id := c.RelatedFindingID; id != "" {
			if !builderAtLeast(r.Builder.Version, RelatedAssessmentSince) || !visible[id] || linked[id] || !relatedAssessment(findings[c.FindingID], findings[id]) {
				return invalidf("invalid related assessment %s", c.FindingID)
			}
			linked[id] = true
		}
	}
	cited := map[string]bool{}
	for _, id := range x.Sources {
		if !visible[id] || cited[id] || !standingOf(findings[id]).Confirmed() {
			return invalidf("invalid assessment subject %s", id)
		}
		cited[id] = true
	}
	return nil
}

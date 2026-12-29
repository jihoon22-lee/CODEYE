package report

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

const AssessmentSince = 46
const RelatedAssessmentSince = 49

// Assessment is a reading order over the existing public findings, not
// a second list of decisions. Links always name the published identity.
type Assessment struct {
	Revision    domain.AnalysisRevision `json:"revision"`
	Editing     string                  `json:"editing"`
	Heading     string                  `json:"heading,omitempty"`
	Sources     []string                `json:"sources"`
	Actions     []string                `json:"actions"`
	Investigate []string                `json:"investigate"`
	Phases      []AssessmentPhase       `json:"phases"`
	Cases       []AssessmentCase        `json:"cases"`
}

type AssessmentPhase struct {
	ID     domain.Phase `json:"id"`
	Status string       `json:"status"`
}

type AssessmentCase struct {
	FindingID string `json:"finding_id"`
	// An open question can refer to a confirmed observation. Each keeps
	// its own scope, judgment and evidence.
	RelatedFindingID string `json:"related_finding_id,omitempty"`
	// Text and the statement it explains are separable: an incomplete
	// draft cannot hide a fact and a code-free export drops the prose.
	Text    *CaseText     `json:"text,omitempty"`
	Trials  []CaseTrial   `json:"trials,omitempty"`
	Dissent []CaseOpinion `json:"dissent,omitempty"`
}

type CaseText struct {
	EvidenceID string `json:"evidence_id"`
	Topic      string `json:"topic"`
	Heading    string `json:"heading"`
	Impact     string `json:"impact"`
	Cause      string `json:"cause"`
	Action     string `json:"action"`
	Verify     string `json:"verify"`
}

type CaseTrial struct {
	Condition       string `json:"condition"`
	Expected        string `json:"expected"`
	Actual          string `json:"actual,omitempty"`
	Experiment      string `json:"experiment,omitempty"`
	Control         string `json:"control"`
	ControlExpected string `json:"control_expected"`
	ControlActual   string `json:"control_actual,omitempty"`
	Normal          string `json:"normal,omitempty"`
}

// The full record also contains plans, control failures and retries.
// Only cite an observation that the reproduced verdict itself uses.
// A code-free projection keeps command references but withholds values.
func (t CaseTrial) supportsReproduction(f Finding, withCode bool) bool {
	return f.Problem != nil && f.Problem.Verdict == VerdictReproduced &&
		t.Normal != "" && t.Experiment != "" && t.Normal != t.Experiment &&
		slices.Contains(f.Problem.Commands, t.Normal) && slices.Contains(f.Problem.Commands, t.Experiment) &&
		(!withCode || t.Actual != "" && t.ControlActual != "" && t.Expected != t.Actual && t.ControlExpected == t.ControlActual)
}

type CaseOpinion struct {
	Stage   string `json:"stage"`
	Subject string `json:"subject"`
	Result  string `json:"result"`
	Note    string `json:"note"`
}

func phaseResults(stages []AnalysisStage) []AssessmentPhase {
	byID := make(map[string]string, len(stages))
	for _, s := range stages {
		byID[s.ID] = s.Status
	}
	out := make([]AssessmentPhase, 0, len(domain.AnalysisPhases))
	for _, phase := range domain.AnalysisPhases {
		var statuses []string
		for _, id := range phase.Stages {
			statuses = append(statuses, byID[string(id)])
		}
		out = append(out, AssessmentPhase{ID: phase.Key, Status: domain.PhaseResult(statuses)})
	}
	return out
}

// The summary starts with the public priority list. It may be longer
// to keep every severe confirmed issue and every urgent uncertainty.
func (a *Analysis) assessmentOrder(findings map[string]Finding) (actions, investigate, ordered []string) {
	seen := map[string]bool{}
	actions, investigate, ordered = []string{}, []string{}, []string{}
	for _, p := range a.Priorities {
		f := findings[p.FindingID]
		if f.Problem != nil && !improvement(f) && !seen[f.ID] {
			if standingOf(f).Confirmed() {
				actions = append(actions, f.ID)
			} else {
				investigate = append(investigate, f.ID)
			}
			seen[f.ID] = true
		}
	}
	var others []string
	for _, item := range ProblemItems {
		for _, id := range a.Results.Of(item).FindingIDs {
			if !seen[id] && findings[id].Problem != nil {
				others = append(others, id)
				seen[id] = true
			}
		}
	}
	slices.SortStableFunc(others, func(left, right string) int {
		return cmp.Or(standingOf(findings[left]).Compare(standingOf(findings[right])), strings.Compare(left, right))
	})
	for _, id := range others {
		f := findings[id]
		if !improvement(f) && (f.Severity == "critical" || f.Severity == "high") {
			if standingOf(f).Confirmed() {
				actions = append(actions, id)
			} else {
				investigate = append(investigate, id)
			}
		} else {
			ordered = append(ordered, id)
		}
	}
	return actions, investigate, slices.Concat(actions, investigate, ordered)
}

// The anchor must be part of the same finding after grouping and human
// disposition. A similar file or a coincident line elsewhere is not enough.
func editorialEvidence(f Finding, source string) string {
	point, placed := guide.ParsePlace(source)
	for _, e := range f.Evidence {
		loc := e.Location
		if placed && loc != nil && loc.Path == point.Path && loc.StartLine == point.Start && loc.EndLine == point.End ||
			source != "" && e.CommandID == source {
			return e.ID
		}
	}
	return ""
}

func (s *stagesRead) composeAssessment(a *Analysis) {
	x := a.Assessment
	x.Editing, x.Sources, x.Phases, x.Cases = "fallback", []string{}, phaseResults(a.Stages), []AssessmentCase{}
	// The legacy field is populated only from the accepted lead. If a
	// cited subject was put aside, use the structured overview instead.
	a.Overview = ""
	byID := make(map[string]Finding, len(s.problems))
	for _, p := range s.problems {
		byID[p.f.ID] = p.f
	}
	var order []string
	x.Actions, x.Investigate, order = a.assessmentOrder(byID)
	index := make(map[string]int, len(order))
	for _, id := range order {
		index[id] = len(x.Cases)
		x.Cases = append(x.Cases, AssessmentCase{FindingID: id})
	}
	card := func(id string) *AssessmentCase {
		if p := s.byID[id]; p != nil {
			if i, ok := index[p.f.ID]; ok {
				return &x.Cases[i]
			}
		}
		return nil
	}
	s.relateQuestions(x, index)
	s.caseEvidence(card)
	record := s.records["summary"]
	if record == nil {
		return
	}
	var lead *stagedoc.Lead
	for _, c := range record.doc.Conversations {
		if c.Editorial == nil || c.Discarded || c.Finish == nil {
			continue
		}
		if c.Role == "editor" && c.Editorial.Lead != nil {
			lead = c.Editorial.Lead
		}
		for _, n := range c.Editorial.Notes {
			d := card(n.ProblemID)
			if d == nil || d.Text != nil || !standingOf(byID[d.FindingID]).Confirmed() {
				continue
			}
			source := editorialEvidence(byID[d.FindingID], n.Source)
			if source == "" {
				continue
			}
			d.Text = &CaseText{EvidenceID: source, Topic: n.Topic, Heading: n.Heading, Impact: n.Impact, Cause: n.Cause, Action: n.Action, Verify: n.Verify}
		}
	}
	if lead != nil {
		var subjects []string
		accepted := true
		for _, id := range lead.Subjects {
			d := card(id)
			if d == nil || !standingOf(byID[d.FindingID]).Confirmed() {
				accepted = false
				break
			}
			if !slices.Contains(subjects, d.FindingID) {
				subjects = append(subjects, d.FindingID)
			}
		}
		if accepted && (len(x.Actions) == 0 || len(subjects) > 0) {
			x.Sources = append(x.Sources, subjects...)
			x.Heading, a.Overview = lead.Heading, lead.Body
		}
	}
	used := 0
	for _, d := range x.Cases {
		if d.Text != nil {
			used++
		}
	}
	if x.Heading != "" || used > 0 {
		x.Editing = "partial"
	}
	if x.Heading != "" && record.part.Status == StageDone && !slices.ContainsFunc(x.Cases, func(d AssessmentCase) bool { return standingOf(byID[d.FindingID]).Confirmed() && d.Text == nil }) {
		x.Editing = "complete"
	}
}

func (s *stagesRead) caseEvidence(card func(string) *AssessmentCase) {
	for _, stage := range []string{"test", "app", "load"} {
		rec := s.records[stage]
		if rec == nil {
			continue
		}
		for _, c := range rec.doc.Conversations {
			for _, t := range c.Trials {
				if d := card(t.ProblemID); d != nil {
					q := CaseTrial{Condition: t.Condition, Expected: t.Expected, Control: t.Control, ControlExpected: t.ControlExpected}
					if t.Observed() && s.observationSaved(stage, c.Number, t.Experiment) && s.observationSaved(stage, c.Number, t.Normal) {
						q.Normal, q.Experiment, q.Actual, q.ControlActual = t.Normal, t.Experiment, t.Actual, t.ControlActual
					}
					d.Trials = append(d.Trials, q)
				}
			}
		}
	}
	for _, stage := range []string{"code_review", "conformance"} {
		rec := s.records[stage]
		if rec == nil {
			continue
		}
		groups := map[string][]stagedoc.Review{}
		for _, r := range rec.doc.Reviews {
			groups[r.Subject] = append(groups[r.Subject], r)
		}
		for _, subject := range slices.Sorted(maps.Keys(groups)) {
			group := groups[subject]
			if !slices.ContainsFunc(group, func(r stagedoc.Review) bool { return r.Result != group[0].Result }) {
				continue
			}
			seen := map[string]bool{}
			for _, op := range group {
				for _, id := range op.Problems {
					d := card(id)
					if d == nil || seen[d.FindingID] {
						continue
					}
					seen[d.FindingID] = true
					for _, r := range group {
						d.Dissent = append(d.Dissent, CaseOpinion{Stage: stage, Subject: subject, Result: r.Result, Note: r.Note})
					}
				}
			}
		}
	}
}

func redactAssessment(x *Assessment) *Assessment {
	if x == nil {
		return nil
	}
	out := *x
	out.Heading = ""
	out.Cases = slices.Clone(x.Cases)
	for i := range out.Cases {
		d := &out.Cases[i]
		d.Text, d.Dissent = nil, nil
		d.Trials = slices.Clone(d.Trials)
		for j, v := range d.Trials {
			d.Trials[j] = CaseTrial{Condition: omitted(v.Condition), Expected: omitted(v.Expected), ControlExpected: omitted(v.ControlExpected), Control: omitted(v.Control), Experiment: v.Experiment, Normal: v.Normal, Actual: omitted(v.Actual), ControlActual: omitted(v.ControlActual)}
		}
	}
	return &out
}

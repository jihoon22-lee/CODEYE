package history

import (
	"os"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// stagesSide is examples/report-stages.json as one side of a comparison.
func stagesSide(t *testing.T, run string) Side {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report-stages.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := report.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	r.RunID = run
	return Side{RunID: run, Revision: 1, Profile: domain.ProfileStages, Scope: domain.Scope{Kind: "full"}, Source: localSource, Report: r}
}

func (s *Side) drop(id string) {
	s.Report.Findings = slices.DeleteFunc(slices.Clone(s.Report.Findings), func(f report.Finding) bool { return f.ID == id })
}

func (s *Side) status(stage, status string) {
	s.Report.Analysis.Stages[slices.IndexFunc(s.Report.Analysis.Stages, func(x report.AnalysisStage) bool { return x.ID == stage })].Status = status
}

func entryOf(t *testing.T, c Comparison, id string) Entry {
	t.Helper()
	for _, e := range c.Entries {
		if slices.ContainsFunc(slices.Concat(e.Current, e.Baseline), func(o Occurrence) bool { return o.FindingID == id }) {
			return e
		}
	}
	t.Fatalf("no entry of %s", id)
	return Entry{}
}

// TC-1673, code problems: a problem both analyses found persists, one only
// the current one found is new, one only the baseline found is absent but
// never resolved, and the two analyses' stages stand side by side. Whether a
// stage that would have found it ran on the other side is what the entry
// says, not whether the whole analysis was complete.
func TestProblemsOfTwoAnalyses(t *testing.T) {
	const both, fresh, gone = "problem_review-import-books-partial-save", "problem_static-book-sort-query-injection", "problem_review-delete-book-any-member"
	cur, base := stagesSide(t, "cur"), stagesSide(t, "base")
	base.drop(fresh)
	cur.drop(gone)
	base.status("app", report.StageNotDone)
	c := Compare(cur, base)
	if !c.Comparable || c.Compared != ComparedAll {
		t.Fatalf("comparison %v %s", c.Comparable, c.Compared)
	}
	if e := entryOf(t, c, both); e.State != StatePersisting || e.Reason != nil {
		t.Errorf("found twice: %+v", e)
	}
	if e := entryOf(t, c, fresh); e.State != StateNew || e.Reason != nil {
		t.Errorf("found now: %+v", e)
	}
	if e := entryOf(t, c, gone); e.State != StateAbsentUnverified || e.Reason == nil || *e.Reason != ReasonModelAbsence {
		t.Errorf("found before: %+v", e)
	}
	if len(c.Stages) != len(domain.TaskStages) {
		t.Fatalf("%d stages side by side", len(c.Stages))
	}
	for i, s := range c.Stages {
		if s.ID != string(domain.TaskStages[i]) || s.Title == "" || s.Current == nil || s.Baseline == nil {
			t.Fatalf("stage %d %+v", i, s)
		}
		if s.ID == "app" && (*s.Current != report.StagePartial && *s.Current != report.StageDone || *s.Baseline != report.StageNotDone) {
			t.Errorf("app %s %s", *s.Current, *s.Baseline)
		}
	}

	// The stage that found it did not end done on the other side.
	for status, reason := range map[string]string{report.StageNotDone: ReasonModelNotPerformed, report.StagePartial: ReasonModelPartial} {
		base.status("static_analysis", status)
		if e := entryOf(t, Compare(cur, base), fresh); e.State != StateNew || e.Reason == nil || *e.Reason != reason {
			t.Errorf("the baseline's stage %s: %+v", status, e)
		}
	}
	base.status("static_analysis", report.StageDone)

	// Another model or another guide.
	i := slices.IndexFunc(base.Report.Analysis.Stages, func(x report.AnalysisStage) bool { return x.ID == "static_analysis" })
	base.Report.Analysis.Stages[i].Models = []report.AnalysisModel{{Model: "example/other"}}
	c = Compare(cur, base)
	if e := entryOf(t, c, fresh); e.Reason == nil || *e.Reason != ReasonRulesChanged {
		t.Errorf("another model: %+v", e)
	}
	if !slices.ContainsFunc(c.Differences, func(d Difference) bool { return d.Key == "analysis_model" }) {
		t.Errorf("differences %+v", c.Differences)
	}
}

// TC-1673: against a report of the earlier form only the tool results are
// compared, and the comparison says so: neither side's review findings count
// as new or gone.
func TestAnalysisAgainstTheEarlierForm(t *testing.T) {
	cur, base := stagesSide(t, "cur"), stagesSide(t, "base")
	base.Profile, base.Report.Inputs.Profile, base.Report.Analysis = domain.ProfileDeepReview, domain.ProfileDeepReview, nil
	base.Report.Findings = slices.DeleteFunc(slices.Clone(base.Report.Findings), func(f report.Finding) bool { return f.Problem != nil })
	tools := len(base.Report.Findings)
	base.Report.Findings = append(base.Report.Findings, modelFinding("review_investigate_1", "app/books.py"))
	for name, sides := range map[string][2]Side{"the new form now": {cur, base}, "the new form before": {base, cur}} {
		c := Compare(sides[0], sides[1])
		if !c.Comparable || c.Compared != ComparedTools || len(c.Stages) != 0 {
			t.Fatalf("%s: %v %s, %d stages", name, c.Comparable, c.Compared, len(c.Stages))
		}
		if len(c.Entries) != tools || c.Counts[StatePersisting] != tools {
			t.Errorf("%s: %d entries %v, %d tool results", name, len(c.Entries), c.Counts, tools)
		}
		o := ApplyReviews(&c, sides[0], nil, sides[0].CreatedAt)
		for _, f := range o.Findings {
			tool := !slices.ContainsFunc(sides[0].Report.Findings, func(x report.Finding) bool {
				return x.ID == f.FindingID && x.FingerprintBasis.Producer == report.ProducerModel
			})
			if (f.State != nil) != tool {
				t.Errorf("%s: finding %s state %v", name, f.FindingID, f.State)
			}
		}
	}
	if c := Compare(base, base); c.Compared != ComparedAll {
		t.Errorf("two reports of the earlier form: %s", c.Compared)
	}
}

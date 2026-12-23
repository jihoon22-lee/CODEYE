package history

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// stagesSide is examples/report-stages.json as one side of a comparison,
// continuedSide the analysis that went on from it.
func stagesSide(t *testing.T, run string) Side { return exampleSide(t, "report-stages", run) }

func continuedSide(t *testing.T, run string) Side {
	return exampleSide(t, "report-stages-continued", run)
}

func exampleSide(t *testing.T, name, run string) Side {
	t.Helper()
	raw, err := os.ReadFile("../../examples/" + name + ".json")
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

// give puts a problem of another side among the findings of this one.
func (s *Side) give(other Side, id string) {
	i := slices.IndexFunc(other.Report.Findings, func(f report.Finding) bool { return f.ID == id })
	s.Report.Findings = append(slices.Clone(s.Report.Findings), other.Report.Findings[i])
}

// next is the analysis after s that changed nothing: it kept what stood.
func (s Side) next(run string) Side {
	last := s.RunID
	s.RunID, s.Report.RunID, s.Report.Findings = run, run, slices.Clone(s.Report.Findings)
	s.Report.Findings = slices.DeleteFunc(s.Report.Findings, func(f report.Finding) bool {
		return f.Problem != nil && (f.Problem.Verdict == report.VerdictWrong || f.Problem.Verdict == report.VerdictFixed)
	})
	for i, f := range s.Report.Findings {
		if f.Problem != nil {
			x := *f.Problem
			x.Earlier = &report.ProblemEarlier{State: report.EarlierKept, FoundRunID: last, EvidenceRunID: last, Commands: []string{"C1"}}
			s.Report.Findings[i].Problem = &x
		}
	}
	return s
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

// TC-1737: a problem without a place in the code, known by an item of the
// saved checklist, counts as persisting when both analyses found it and as
// fixed when the check that had failed passed in the current one, whether or
// not the stage got through everything else. Without that observation, with
// an item of no saved list or with another model it is only absent.
func TestProblemsOfTheSavedChecklist(t *testing.T) {
	const id, item = "problem_app-list-books-narrow-title-hidden", "list-books"
	side := func(run, rule string, saved bool) Side {
		s := stagesSide(t, run)
		fs := s.Report.Findings
		i := slices.IndexFunc(fs, func(f report.Finding) bool { return f.ID == id })
		if i < 0 || fs[i].Problem.ChecklistID != item {
			t.Fatalf("the example has another problem: %d", i)
		}
		b := *fs[i].FingerprintBasis
		b.Rule, b.Paths, b.Symbols, b.MoveKey = rule, []string{}, []string{item}, ""
		if saved {
			b.MoveKey = "fp2:" + strings.Repeat("a", 64)
		}
		fs[i].Locations, fs[i].FingerprintBasis, fs[i].Fingerprint = []report.Location{}, &b, "fp2:"+domain.Digest([]byte(rule))
		c := s.Report.Analysis.Checklist
		c[slices.IndexFunc(c, func(x report.AnalysisChecked) bool { return x.ID == item })].Saved = saved
		return s
	}
	// passes makes the current side the one in which the item's check of a
	// stage ended as given and the problem was not found.
	passes := func(s Side, stage, result string) Side {
		s.drop(id)
		c := s.Report.Analysis.Checklist
		x := &c[slices.IndexFunc(c, func(x report.AnalysisChecked) bool { return x.ID == item })]
		switch stage {
		case "test":
			x.Test.Result = result
		case "app":
			x.App.Result = result
		case "load":
			i := slices.IndexFunc(s.Report.Analysis.Stages, func(x report.AnalysisStage) bool { return x.ID == stage })
			s.Report.Analysis.Stages[i].Records = map[string][]map[string]any{"concurrent_checks": {{"id": "x", "checklist_id": "other", "result": "broken"}, {"id": "y", "checklist_id": item, "result": result}}}
		}
		s.status(stage, report.StagePartial)
		return s
	}
	if e := entryOf(t, Compare(side("cur", "check:app.fail", true), side("base", "check:app.fail", true)), id); e.State != StatePersisting {
		t.Errorf("found twice: %+v", e)
	}
	for stage, words := range map[string][3]string{"test": {"fail", "pass", "no_test"}, "app": {"fail", "pass", "not_tried"}, "load": {"broken", "correct", "not_tried"}} {
		rule := "check:" + stage + "." + words[0]
		base := side("base", rule, true)
		if e := entryOf(t, Compare(passes(side("cur", rule, true), stage, words[1]), base), id); e.State != StateResolvedObserved || e.Reason != nil {
			t.Errorf("%s passed: %+v", stage, e)
		}
		if e := entryOf(t, Compare(passes(side("cur", rule, true), stage, words[2]), base), id); e.State != StateAbsentUnverified {
			t.Errorf("%s not checked again: %+v", stage, e)
		}
		if e := entryOf(t, Compare(passes(side("cur", rule, false), stage, words[1]), base), id); e.State != StateAbsentUnverified {
			t.Errorf("%s of an item of no saved list: %+v", stage, e)
		}
		if e := entryOf(t, Compare(passes(side("cur", rule, true), stage, words[1]), side("base", rule, false)), id); e.State != StateAbsentUnverified {
			t.Errorf("%s, found before the list was saved: %+v", stage, e)
		}
		other := passes(side("cur", rule, true), stage, words[1])
		i := slices.IndexFunc(other.Report.Analysis.Stages, func(x report.AnalysisStage) bool { return x.ID == stage })
		other.Report.Analysis.Stages[i].Models = []report.AnalysisModel{{Model: "example/other"}}
		if e := entryOf(t, Compare(other, base), id); e.State != StateAbsentUnverified {
			t.Errorf("%s with another model: %+v", stage, e)
		}
	}
}

// TC-1930: the analysis after goes on with the problems of the one before it.
// One that is still there persists, or changes when the recheck came to
// another verdict; one the recheck found fixed is resolved, whatever else
// differs between the two; one the last analysis itself found wrong is none
// this one lost.
func TestProblemsThatWentOn(t *testing.T) {
	const kept, moved, argued, unseen = "problem_review-delete-book-any-member", "problem_review-create-loan-double-lend", "problem_review-import-books-partial-save", "problem_test-create-loan-limit"
	const fixed, fresh, wrong = "problem_static-return-loan-undefined-name", "problem_review-return-loan-fee-one-day-short", "problem_static-book-sort-query-injection"
	cur, base := continuedSide(t, "cur"), stagesSide(t, "base")
	c := Compare(cur, base)
	for id, want := range map[string]struct {
		state   string
		changes []string
	}{kept: {StatePersisting, []string{}}, unseen: {StatePersisting, []string{}}, moved: {StatePersisting, []string{"lines"}}, argued: {StateChanged, []string{"validation"}},
		fixed: {StateResolvedObserved, []string{}}, fresh: {StateNew, []string{}}} {
		if e := entryOf(t, c, id); e.State != want.state || e.Reason != nil || !slices.Equal(e.Changes, want.changes) {
			t.Errorf("%s: %+v, want %s %v", id, e, want.state, want.changes)
		}
	}
	if e := entryOf(t, c, fixed); len(e.Current) != 0 || len(e.Baseline) != 1 {
		t.Errorf("a fixed problem is still one of this source: %+v", e)
	}
	entries := func(c Comparison, id string) (n int) {
		for _, e := range c.Entries {
			if slices.ContainsFunc(slices.Concat(e.Current, e.Baseline), func(o Occurrence) bool { return o.FindingID == id }) {
				n++
			}
		}
		return n
	}
	if n := entries(c, wrong); n != 0 || c.Counts[StateNew] != 1 || c.Counts[StateResolvedObserved] != 1 {
		t.Errorf("%d entries of the wrong problem, counts %v", n, c.Counts)
	}
	for _, e := range c.Entries {
		if e.State == StateAbsentUnverified && e.Producer == report.ProducerModel {
			t.Errorf("a problem is gone without a word: %+v", e)
		}
	}
	o := ApplyReviews(&c, cur, nil, cur.CreatedAt)
	for id, want := range map[string]string{fixed: StateResolvedObserved, fresh: StateNew, kept: StatePersisting, argued: StateChanged} {
		i := slices.IndexFunc(o.Findings, func(f FindingView) bool { return f.FindingID == id })
		if s := o.Findings[i].State; s == nil || *s != want {
			t.Errorf("the finding of %s says %v, want %s", id, s, want)
		}
	}

	// Another branch, model or guide does not undo what the recheck saw.
	other := continuedSide(t, "cur")
	other.Source = []byte(`{"kind":"git","branch":"other"}`)
	if e := entryOf(t, Compare(other, base), fixed); e.State != StateResolvedObserved || e.Reason != nil {
		t.Errorf("fixed on another branch: %+v", e)
	}
	// The analysis after that knows nothing of the fixed one, and finds it anew when it is back.
	after := cur.next("after")
	if c := Compare(after, cur); entries(c, fixed) != 0 || entries(c, argued) != 0 || c.Counts[StatePersisting] != len(c.Entries) {
		t.Errorf("nothing changed: %v", c.Counts)
	}
	after.give(base, fixed)
	if e := entryOf(t, Compare(after, cur), fixed); e.State != StateNew || e.Reason != nil {
		t.Errorf("back again: %+v", e)
	}
	// Beside an analysis that did not have it, a fixed problem is none that is gone.
	early := stagesSide(t, "base")
	early.drop(fixed)
	c = Compare(cur, early)
	o = ApplyReviews(&c, cur, nil, cur.CreatedAt)
	i := slices.IndexFunc(o.Findings, func(f FindingView) bool { return f.FindingID == fixed })
	if n := entries(c, fixed); n != 0 || o.Findings[i].State != nil {
		t.Errorf("found and fixed after the baseline: %d entries, the finding says %v", n, o.Findings[i].State)
	}
	// Another problem of the same identity that nobody found fixed is only absent.
	early.give(base, fixed)
	early.Report.Findings[len(early.Report.Findings)-1].ID = "problem_another-name"
	if e := entryOf(t, Compare(cur, early), "problem_another-name"); e.State != StateChanged && e.State != StateAbsentUnverified {
		t.Errorf("another problem of the function: %+v", e)
	}
	// Found wrong before and found again: it is new, as the report says of it.
	again := continuedSide(t, "cur")
	again.give(base, wrong)
	again.Report.Findings[len(again.Report.Findings)-1].Validation = report.ValidationReproduced
	if e := entryOf(t, Compare(again, base), wrong); e.State != StateNew || e.Reason != nil {
		t.Errorf("found wrong, then seen: %+v", e)
	}
	// An analysis that went on from none does not have it, without a word.
	alone := stagesSide(t, "cur")
	alone.drop(wrong)
	if e := entryOf(t, Compare(alone, base), wrong); e.State != StateAbsentUnverified {
		t.Errorf("an analysis that went on from none: %+v", e)
	}
	// Against a report of the earlier form no problem is compared, a fixed one neither.
	base.Profile, base.Report.Inputs.Profile, base.Report.Analysis = domain.ProfileDeepReview, domain.ProfileDeepReview, nil
	if n := entries(Compare(cur, base), fixed); n != 0 {
		t.Errorf("%d entries of a problem beside a report of the earlier form", n)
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

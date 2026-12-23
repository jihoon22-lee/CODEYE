package history

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// TC-470: which runs the trend compares, and why the others carry a reason instead of numbers.
// A partial run or baseline is compared (its unobserved entries are left out by ChangeOf).
func TestTC470TrendReasonOrder(t *testing.T) {
	done := &Revision{Status: "completed", AIReview: report.AIReviewPerformed, BuilderVersion: report.BuilderVersion}
	rev := func(status, ai, builder string) *Revision {
		return &Revision{Status: status, AIReview: ai, BuilderVersion: builder}
	}
	for _, tc := range []struct {
		name      string
		cur, base *Revision
		want      string
	}{
		{"no report", nil, done, TrendNoReport},
		{"failed run, even with a baseline", rev("failed", report.AIReviewPerformed, "28"), done, TrendReportFailed},
		{"cancelled run", rev("cancelled", report.AIReviewNotPerformed, "28"), nil, TrendReportCancelled},
		{"completed, no baseline", done, nil, TrendNoBaseline},
		{"partial, no baseline", rev("partial", report.AIReviewNotPerformed, "28"), nil, TrendNoBaseline},
		{"baseline before fp2", done, rev("completed", report.AIReviewPerformed, "2"), TrendSchemeDiffers},
		{"current before fp2", rev("partial", report.AIReviewPerformed, "2"), done, TrendSchemeDiffers},
		{"two completed fp2 revisions", done, done, ""},
		{"partial without AI review against a completed baseline", rev("partial", report.AIReviewNotPerformed, "28"), done, ""},
		{"completed against a partial baseline", done, rev("partial", report.AIReviewPartial, "28"), ""},
	} {
		if got := TrendReason(tc.cur, tc.base); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// The rows decide five reasons; the handler adds the three that come from reading a body.
	if len(TrendReasons) != 8 || !slices.Contains(TrendReasons, TrendReportUnreadable) || !slices.Contains(TrendReasons, TrendBaselineUnreadable) || !slices.Contains(TrendReasons, TrendNotComputed) {
		t.Fatalf("reasons %v", TrendReasons)
	}
}

// TC-471: a compared trend point carries exactly the comparison's counts, counts as new only the
// entries the baseline could have seen, and leaves the others out (another go vet version, a
// baseline whose check failed).
func TestTC471TrendChangeIsTheComparison(t *testing.T) {
	gone := vetFinding("f1", "a.go", 5, msg)
	kept := vetFinding("f2", "b.go", 7, "other message")
	base := vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go", "c.go"}, gone, kept)
	cur := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go", "c.go"}, kept, vetFinding("f3", "c.go", 1, msg))
	ch, ok := ChangeOf(cur, base)
	c := Compare(cur, base)
	if !ok || !maps.Equal(ch.Counts, c.Counts) || ch.Counts[StateNew] != 1 || ch.Counts[StateResolvedObserved] != 1 || ch.Counts[StatePersisting] != 1 || ch.New != 1 || ch.NewLeftOut != 0 {
		t.Fatalf("change %+v comparison %v", ch, c.Counts)
	}
	upgraded := vetRun("cur", "succeeded", "go1.28.0", []string{"a.go", "b.go", "c.go"}, kept, vetFinding("f3", "c.go", 1, msg))
	ch, ok = ChangeOf(upgraded, base)
	if !ok || ch.Counts[StateNew] != 1 || ch.New != 0 || ch.NewLeftOut != 1 || ch.Counts[StateResolvedObserved] != 0 || ch.Counts[StateAbsentUnverified] != 1 {
		t.Fatalf("tool upgrade %+v", ch)
	}
	// A baseline whose go vet failed (a partial run): the finding it could not see is left out of
	// the new ones, and nothing it lost is counted as resolved.
	broken := vetRun("base", "failed", "go1.27.4", nil)
	ch, ok = ChangeOf(cur, broken)
	if !ok || ch.Counts[StateNew] != 2 || ch.New != 0 || ch.NewLeftOut != 2 || ch.Counts[StateResolvedObserved] != 0 {
		t.Fatalf("partial baseline %+v", ch)
	}
	old := base
	old.Report.Builder.Version = "2"
	if _, ok := ChangeOf(cur, old); ok {
		t.Fatal("a pre-fp2 baseline was compared")
	}
	// The trend's counts are the revision's at publication: hidden findings stay out of the
	// action items.
	hidden := kept
	hidden.Validation, hidden.Disposition = "supported", "false_positive"
	shown := gone
	shown.Validation = "supported"
	found := []report.Finding{hidden, shown}
	r := RevisionOf(report.Report{Status: "completed", Builder: report.Builder{Version: "28"}, Findings: found, Summary: report.ComputeSummaryAt("28", found, nil),
		Coverage: report.Coverage{AIReview: report.AIReview{Status: report.AIReviewPerformed}}})
	if r.Summary.Actionable != 1 || r.Summary.Hidden != 1 || r.Summary.Total != 2 || r.Status != "completed" || r.AIReview != report.AIReviewPerformed {
		t.Fatalf("revision %+v", r)
	}
}

// TC-1834: the counts at publication are the ones the report itself holds. The trend and the
// comparison read them and do not count the findings again, so a later change of the counting
// rules leaves what a published report says alone. Only the counts under today's judgements are
// counted when they are read.
func TestCountsAtPublicationAreTheStoredOnes(t *testing.T) {
	cur := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go"}, vetFinding("f1", "a.go", 5, msg))
	cur.Report.Summary = report.Summary{TotalFindings: 9, ActionableFindings: 7, PendingCandidates: 3, RefutedFindings: 2, HiddenFindings: 1}
	want := Counts{Total: 9, Actionable: 7, Pending: 3, Refuted: 2, Hidden: 1}
	if got := RevisionOf(cur.Report).Summary; got != want {
		t.Errorf("trend %+v, the report holds %+v", got, want)
	}
	c := Compare(cur, vetRun("base", "succeeded", "go1.27.4", []string{"a.go"}))
	o := ApplyReviews(&c, cur, nil, time.Now())
	if o.Summary.AtPublication != want || o.Summary.Current.Total != 1 {
		t.Errorf("comparison %+v, the report holds %+v", o.Summary, want)
	}
	// In the reports builders wrote, the stored counts are the ones their findings give.
	files, err := filepath.Glob("../../examples/report*.json")
	if err != nil || len(files) < 9 {
		t.Fatalf("%v %v", files, err)
	}
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var r report.Report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, counted := RevisionOf(r).Summary, countsOf(r.Builder.Version, r.Findings, r.Observations); got != counted {
			t.Errorf("%s: stored %+v, counted %+v", name, got, counted)
		}
	}
}

// TC-1931: a revision tells how many of its action items an earlier analysis
// found, by the rules that count them all: one put aside by a person, one to
// improve, one nobody could confirm and one that is fixed or wrong are none.
// An analysis that went on from none, and any report before that, tells none.
func TestTrendCountsTheProblemsThatWentOn(t *testing.T) {
	went := continuedSide(t, "cur").Report
	want := 0
	for _, f := range went.Findings {
		if x := f.Problem; x != nil && x.Earlier != nil && x.ResultItem != report.ItemImprovement && f.Disposition == "open" && (f.Validation == report.ValidationReproduced || f.Validation == report.ValidationSupported) {
			want++
		}
	}
	if got := RevisionOf(went); got.CarriedFindings != want || want == 0 || got.Summary.Actionable <= want {
		t.Errorf("%d of %d action items went on, want %d", got.CarriedFindings, got.Summary.Actionable, want)
	}
	first := RevisionOf(stagesSide(t, "base").Report)
	if first.CarriedFindings != 0 {
		t.Errorf("a first analysis: %+v", first)
	}
	if b, err := json.Marshal(first); err != nil || strings.Contains(string(b), "Carried") {
		t.Errorf("%s %v", b, err)
	}
}

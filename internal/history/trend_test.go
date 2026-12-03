package history

import (
	"maps"
	"slices"
	"testing"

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
	r := RevisionOf(report.Report{Status: "completed", Builder: report.Builder{Version: "28"}, Findings: []report.Finding{hidden, shown},
		Coverage: report.Coverage{AIReview: report.AIReview{Status: report.AIReviewPerformed}}})
	if r.Summary.Actionable != 1 || r.Summary.Hidden != 1 || r.Summary.Total != 2 || r.Status != "completed" || r.AIReview != report.AIReviewPerformed {
		t.Fatalf("revision %+v", r)
	}
}

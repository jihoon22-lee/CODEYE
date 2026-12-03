package history

import (
	"maps"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// TC-470: which runs the trend compares, and why the others carry a reason instead of numbers.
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
		{"partial without AI review", rev("partial", report.AIReviewNotPerformed, "28"), done, TrendAIReviewIncomplete},
		{"partial with part of the AI review", rev("partial", report.AIReviewPartial, "28"), done, TrendAIReviewIncomplete},
		{"partial for another reason", rev("partial", report.AIReviewPerformed, "28"), done, TrendReportPartial},
		{"completed, no baseline", done, nil, TrendNoBaseline},
		{"baseline without AI review", done, rev("partial", report.AIReviewNotPerformed, "28"), TrendBaselineAIReviewIncomplete},
		{"baseline partial otherwise", done, rev("partial", report.AIReviewPerformed, "28"), TrendBaselinePartial},
		{"baseline before fp2", done, rev("completed", report.AIReviewPerformed, "2"), TrendSchemeDiffers},
		{"current before fp2", rev("completed", report.AIReviewPerformed, "2"), done, TrendSchemeDiffers},
		{"two completed fp2 revisions", done, done, ""},
	} {
		if got := TrendReason(tc.cur, tc.base); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if len(TrendReasons) != 9 {
		t.Fatalf("reasons %v", TrendReasons)
	}
}

// TC-471: a compared trend point carries exactly the comparison's counts, and counts the new
// entries the baseline could not have seen (here: another go vet version).
func TestTC471TrendChangeIsTheComparison(t *testing.T) {
	gone := vetFinding("f1", "a.go", 5, msg)
	kept := vetFinding("f2", "b.go", 7, "other message")
	base := vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go", "c.go"}, gone, kept)
	cur := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go", "c.go"}, kept, vetFinding("f3", "c.go", 1, msg))
	ch, ok := ChangeOf(cur, base)
	c := Compare(cur, base)
	if !ok || !maps.Equal(ch.Counts, c.Counts) || ch.Counts[StateNew] != 1 || ch.Counts[StateResolvedObserved] != 1 || ch.Counts[StatePersisting] != 1 || ch.NewWithReason != 0 {
		t.Fatalf("change %+v comparison %v", ch, c.Counts)
	}
	upgraded := vetRun("cur", "succeeded", "go1.28.0", []string{"a.go", "b.go", "c.go"}, kept, vetFinding("f3", "c.go", 1, msg))
	ch, ok = ChangeOf(upgraded, base)
	if !ok || ch.Counts[StateNew] != 1 || ch.NewWithReason != 1 || ch.Counts[StateResolvedObserved] != 0 || ch.Counts[StateAbsentUnverified] != 1 {
		t.Fatalf("tool upgrade %+v", ch)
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

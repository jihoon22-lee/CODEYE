package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The action items of the line comments are the report's own: as many as
// the summary counts, the same rule for a hypothesis about code that is not
// shipped, a hidden disposition and an unconfirmed finding.
func TestActionItemsFollowTheSummary(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	items := ActionItems(r)
	if len(items) != r.Summary.ActionableFindings || len(items) != 1 || items[0].ID != "review_interpret_1" {
		t.Fatalf("%d items, summary %d", len(items), r.Summary.ActionableFindings)
	}
	held := r.Findings[1]
	held.ID, held.Limitations = "review_interpret_9", []string{record.LimHypothesisNotShipped}
	hidden := r.Findings[1]
	hidden.ID, hidden.Disposition = "review_interpret_8", "false_positive"
	r.Findings = append(r.Findings, held, hidden)
	if got := ActionItems(r); len(got) != 1 || got[0].ID != "review_interpret_1" {
		t.Fatalf("%+v", got)
	}
}

// A line comment carries the finding's fields under fixed labels, no
// evidence or excerpt, CODEYE's own link and the marker.
func TestReviewCommentHasNoEvidence(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	body, err := BuildReviewComment(ReviewCommentInput{Report: r, FindingID: "review_interpret_1", Link: "https://codeye.example/#/x", Marker: "<!-- m -->"}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"재시도 반복에서 앞선 시도의 오류를 덮어씀", "영향: ", "발생 조건(가정): ", "개선 방향: ", "(https://codeye.example/#/x)", "<!-- m -->", "AI 코드 검토"} {
		if !strings.Contains(body, want) {
			t.Fatalf("lacks %q:\n%s", want, body)
		}
	}
	for _, bad := range []string{"```", "발췌", "ev_", "fp2:"} {
		if strings.Contains(body, bad) {
			t.Fatalf("carries %q:\n%s", bad, body)
		}
	}
	if _, err := BuildReviewComment(ReviewCommentInput{Report: r, FindingID: "nope"}, Korean); err != ErrFindingNotInReport {
		t.Fatal(err)
	}
}

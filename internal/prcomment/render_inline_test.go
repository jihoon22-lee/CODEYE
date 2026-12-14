package prcomment

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// What the result comment says of the line comments, from the recorded
// outcome only; nothing before an attempt reached them (a preview).
func TestResultCommentStatesLineComments(t *testing.T) {
	for _, c := range []struct {
		o    *postgres.InlineOutcome
		want []string
		not  []string
	}{
		{nil, nil, []string{"변경 줄 댓글"}},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomeOff}, nil, []string{"변경 줄"}},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomePosted, Limit: 10, Posted: 2, Already: 1, Outside: 3, OverLimit: 4},
			[]string{"먼저 확인할 항목 3건에 변경 줄 댓글이 있습니다(이번 분석 2건, 이전 분석 1건)", "줄이 옮겨져도 다시 달지 않으므로", "변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 3건", "상한 10건을 넘은 4건"}, nil},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomePartial, Limit: 10, Posted: 1, NotPosted: 2, Reason: InlineReasonReviewRejected},
			[]string{"이번 분석 1건", "먼저 확인할 항목 2건은 변경 줄 댓글을 남기지 못했습니다(GitHub가 그 줄의 댓글을 받지 않음)"}, nil},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomeFailed, Limit: 10, NotPosted: 1, Reason: "classic_scope_missing"},
			[]string{"플랫폼 토큰에 저장소 쓰기 scope가 없음"}, []string{"댓글이 있습니다"}},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomeSkipped, Limit: 10, NotPosted: 1, Reason: InlineReasonHeadMoved},
			[]string{"변경 줄 댓글을 남기지 않았습니다(분석 뒤 pull request의 head가 바뀌어"}, nil},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomeFailed, Limit: 10, NotPosted: 1, Reason: "some_new_reason"},
			[]string{"`some_new_reason`"}, nil},
		{&postgres.InlineOutcome{State: postgres.InlineOutcomeNothing, Limit: 10, Outside: 2}, []string{"변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 2건"}, nil},
	} {
		body := Render(Input{ProjectID: project, RunID: runA, Version: 1, Pin: pin(headA, true), Report: &report.Report{Status: "completed", QualityVerdict: "attention_required"}, Inline: c.o})
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%+v: lacks %q:\n%s", c.o, w, body)
			}
		}
		for _, n := range c.not {
			if strings.Contains(body, n) {
				t.Errorf("%+v: carries %q:\n%s", c.o, n, body)
			}
		}
	}
}

// Each finding the result comment lists links to it in the report, only on
// the service's own address; none without one.
func TestResultCommentLinksFindings(t *testing.T) {
	m := newMem()
	src := m.preview(t, runA, headA, 100)
	body, _, err := Preview(t.Context(), nil, src, "https://codeye.example")
	link := "](https://codeye.example/#/projects/" + project + "/runs/" + runA + "/findings/"
	if err != nil || !strings.Contains(body, msg("finding_link")+link) || strings.Contains(body, "변경 줄 댓글") {
		t.Fatalf("%v\n%s", err, body)
	}
	body, _, _ = Preview(t.Context(), nil, src, "")
	if strings.Contains(body, "](") || strings.Contains(body, msg("finding_link")) {
		t.Fatalf("link without an address:\n%s", body)
	}
}

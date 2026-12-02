package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

func proseFinding(id, title, impact string, evidence ...Evidence) Finding {
	return Finding{ID: id, Title: title, Impact: impact, SeverityReason: impact,
		Conditions:     []Condition{{Statement: impact}},
		Claims:         []Claim{{Assertion: impact}},
		Recommendation: Recommendation{Summary: impact, Tradeoffs: []string{impact}},
		Verification:   []string{impact}, Limitations: []string{impact, "candidate_not_shipped"},
		Evidence: evidence}
}

// TC-454: a model finding's prose shows no platform ID of its review. A
// candidate ID of the same review becomes the quoted title of its finding
// (within the slice it was written in), an evidence ID its file and lines.
// Identifiers that are no ID of this report stay as written.
func TestRewriteProseReferencesNamesWhatAnIDRefersTo(t *testing.T) {
	ev := omittedEvidence("ev_0123456789abcdef01234567", "ledger/post.go", 12, 15)
	r := Report{Findings: []Finding{
		proseFinding("review_investigate_3", "잔액 합계가 첫 항목을 빼고 계산됨", "x"),
		proseFinding("review_investigate_2", "환불 항목이 두 번 반영됨 (investigate_3 참고)",
			"합계 오류(investigate_3)와 겹친다. ev_0123456789abcdef01234567 참고. investigate_30·my_investigate_3·triage_1은 그대로.", ev),
		proseFinding("review_s002_investigate_1", "슬라이스 후보", "investigate_2과 같은 원인 (ev_fedcba9876543210fedcba98)"),
		proseFinding("review_s002_investigate_2", "슬라이스의 둘째 후보", "investigate_3은 이 묶음의 후보가 아님"),
		proseFinding("fnd_tool", "도구 진단 investigate_3", "investigate_3"),
	}}
	rewriteProseReferences(&r, []*record.Record{{Evidence: []record.Excerpt{{ID: "ev_fedcba9876543210fedcba98", Path: "ledger/read.go", Start: 3, End: 3}}}})
	got := r.Findings[1]
	quoted := "‘잔액 합계가 첫 항목을 빼고 계산됨’"
	want := "합계 오류(" + quoted + ")와 겹친다. ledger/post.go:12-15 참고. investigate_30·my_investigate_3·triage_1은 그대로."
	for name, text := range map[string]string{"impact": got.Impact, "severity reason": got.SeverityReason, "condition": got.Conditions[0].Statement,
		"claim": got.Claims[0].Assertion, "recommendation": got.Recommendation.Summary, "tradeoff": got.Recommendation.Tradeoffs[0],
		"verification": got.Verification[0], "limitation": got.Limitations[0]} {
		if text != want {
			t.Errorf("%s = %q, want %q", name, text, want)
		}
	}
	if got.Limitations[1] != "candidate_not_shipped" {
		t.Errorf("platform limitation code changed: %q", got.Limitations[1])
	}
	if got.Title != "환불 항목이 두 번 반영됨 ("+ProseOtherCandidate+" 참고)" {
		t.Errorf("title %q quotes another title or keeps the ID", got.Title)
	}
	if s := r.Findings[2].Impact; s != "‘슬라이스의 둘째 후보’과 같은 원인 (ledger/read.go:3)" {
		t.Errorf("slice reference resolved outside its slice: %q", s)
	}
	// A slice candidate's investigate_3 is no candidate of that slice: the
	// whole-run investigate_3 is another review's, so it stays as written.
	if s := r.Findings[3].Impact; s != "investigate_3은 이 묶음의 후보가 아님" {
		t.Errorf("a reference resolved outside its own review scope: %q", s)
	}
	if tool := r.Findings[4]; tool.Title != "도구 진단 investigate_3" || tool.Impact != "investigate_3" {
		t.Errorf("a tool finding's text changed: %q / %q", tool.Title, tool.Impact)
	}
	for _, f := range r.Findings[:4] {
		for _, s := range []string{f.Title, f.Impact} {
			if strings.Contains(s, "ev_") {
				t.Errorf("%s keeps an evidence ID: %q", f.ID, s)
			}
		}
	}
}

// An ID inside quoted code stays verbatim; the claim that is the candidate's
// title and the title before a follow-up refined it read like the title.
func TestRewriteProseReferencesKeepsCodeAndTitlesConsistent(t *testing.T) {
	r := Report{Findings: []Finding{
		proseFinding("review_investigate_1", "합계가 음수가 됨", "x"),
		proseFinding("review_investigate_2", "investigate_1 뒤의 환불 누락",
			"`investigate_1` 변수는 그대로, investigate_1은 바뀜.\n```go\nx := investigate_1\n```\n끝 investigate_1"),
	}}
	f := &r.Findings[1]
	f.Claims = []Claim{{Assertion: "investigate_1 뒤의 환불 누락"}, {Assertion: "원인은 investigate_1"}}
	f.LeadRefinement = &LeadRefinement{OriginalTitle: "investigate_1과 같은 환불 누락"}
	rewriteProseReferences(&r, nil)
	quoted := "‘합계가 음수가 됨’"
	if want := "`investigate_1` 변수는 그대로, " + quoted + "은 바뀜.\n```go\nx := investigate_1\n```\n끝 " + quoted; f.Impact != want {
		t.Errorf("impact %q, want %q", f.Impact, want)
	}
	if want := ProseOtherCandidate + " 뒤의 환불 누락"; f.Title != want || f.Claims[0].Assertion != want {
		t.Errorf("title %q and its claim %q differ from %q", f.Title, f.Claims[0].Assertion, want)
	}
	if f.Claims[1].Assertion != "원인은 "+quoted {
		t.Errorf("other claim %q", f.Claims[1].Assertion)
	}
	if want := ProseOtherCandidate + "과 같은 환불 누락"; f.LeadRefinement.OriginalTitle != want {
		t.Errorf("original title %q, want %q", f.LeadRefinement.OriginalTitle, want)
	}
	if got := outsideCode("a ``b`` `c", func(s string) string { return "[" + s + "]" }); got != "[a ]``b``[ `c]" {
		t.Errorf("outsideCode = %q", got)
	}
}

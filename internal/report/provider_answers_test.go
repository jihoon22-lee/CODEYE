package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// What the model provider answered review calls that ended because of it
// reaches the call list, the AI review section's explanation in Markdown and
// HTML, and the validator takes it only on such calls (A136). A report
// without such calls renders as before.
func TestReviewCallsCarryTheProviderAnswer(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	if bytes.Contains(must(json.Marshal(r)), []byte(`"provider_`)) || len(r.ProviderAnswers()) != 0 {
		t.Fatal("the stored report already has provider detail")
	}
	before := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
	if bytes.Contains(before, []byte("모델 공급자 응답")) {
		t.Fatal("a report without provider detail names a provider answer")
	}
	if len(r.Coverage.ReviewCalls) < 2 {
		t.Fatal("too few calls in the example")
	}
	first, second := &r.Coverage.ReviewCalls[0], &r.Coverage.ReviewCalls[1]
	first.ProviderStatus, first.ProviderError = 530, "provider.internal"
	if err := ValidateBuilt(r); err == nil || !strings.Contains(err.Error(), "provider") {
		t.Fatalf("provider detail on an accepted call validated: %v", err)
	}
	first.Outcome = "model_unavailable"
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	second.Outcome, second.ProviderStatus, second.ProviderError, second.ProviderEarlier = "model_unavailable", 530, "provider.internal", true
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("a call not sent with a request digest validated")
	}
	second.RequestDigest, second.Version = "", ""
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	first.ProviderError = "has space"
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("a malformed error type validated")
	}
	first.ProviderError = "provider.internal"
	if got := r.ProviderAnswers(); len(got) != 1 || got[0] != (ProviderAnswer{Status: 530, Error: "provider.internal", Ended: 1, NotSent: 1}) {
		t.Fatalf("answers %+v", got)
	}
	md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
	html, err := RenderHTML(r, "sha256:"+strings.Repeat("0", 64), Korean)
	for _, want := range []string{"모델 공급자 응답: HTTP `530` `provider.internal` · 이 응답으로 끝난 호출 1개 · 그 때문에 보내지 않은 호출 1개", "공급자 HTTP `530`", "앞선 호출의 공급자 실패로 보내지 않음"} {
		if !bytes.Contains(md, []byte(want)) {
			t.Fatalf("markdown lacks %q", want)
		}
	}
	for _, want := range []string{"모델 공급자 응답: HTTP <code>530</code> <code>provider.internal</code> · 이 응답으로 끝난 호출 1개 · 그 때문에 보내지 않은 호출 1개", "공급자 HTTP <code>530</code>"} {
		if err != nil || !bytes.Contains(html, []byte(want)) {
			t.Fatalf("html lacks %q: %v", want, err)
		}
	}
	states, base := exampleStages(t)
	call := &states["review.investigate"].reviewResult.Record.Calls[0]
	call.Outcome, call.ProviderStatus, call.ProviderError = "model_unavailable", 530, "provider.internal"
	composed, _, _ := compose(states, base)
	raw := must(json.Marshal(composed.Coverage.ReviewCalls))
	if bytes.Count(raw, []byte(`"provider_status":530`)) != 1 || bytes.Count(raw, []byte(`"provider_error":"provider.internal"`)) != 1 {
		t.Fatalf("provider detail: %s", raw)
	}
}

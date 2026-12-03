package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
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

// Bidirectional controls and zero-width characters of stored text never
// reach GitHub, in a line comment or in an issue (title and body): the only
// invisible characters left are the word joiners CODEYE adds as breakers.
func TestGitHubTextDropsInvisibleControls(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	hostile := "a\u202Eb\u2066c\u2069d\u200Be\u200Df\uFEFFg\u2060h\u200Fi\u061Cj"
	for i := range r.Findings {
		if r.Findings[i].ID == "review_interpret_1" {
			r.Findings[i].Title = "제목 " + hostile
			r.Findings[i].Impact = "영향 " + hostile + " @alice"
			r.Findings[i].Recommendation.Summary = "고칠 방향 " + hostile
		}
	}
	comment, err := BuildReviewComment(ReviewCommentInput{Report: r, FindingID: "review_interpret_1"}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	issue, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: "review_interpret_1", Target: FixRequestGitHubIssue}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"line comment": comment, "issue title": issue.Title, "issue body": issue.Body} {
		for _, c := range text {
			if c != '\u2060' && invisibleControl(c) {
				t.Fatalf("%s keeps U+%04X:\n%q", name, c, text)
			}
		}
		if !strings.Contains(text, "abcdefghij") {
			t.Fatalf("%s lost the visible text:\n%q", name, text)
		}
	}
	// The breakers are still added: the mention stays broken.
	if !strings.Contains(comment, "@\u2060alice") {
		t.Fatalf("mention not broken:\n%q", comment)
	}
}

// A finding about a secret never carries stored text into a line comment.
// The report holds no secret value (the secrets adapter prints only the rule,
// file, lines and entropy, gitleaks/security_test.go; the model never reads a
// file with a detection, review/screen_test.go), and on top of that a finding
// of a secrets analyzer, or located in a file with a detection, gets a fixed
// title and no prose at all. Here a secret is planted in every field anyway.
func TestReviewCommentOfASecretFinding(t *testing.T) {
	const secret = "AKIAPLANTEDSECRET0123456789"
	msg := "generic-api-key: " + secret
	planted := func(id string, obs []string, path string) Finding {
		return Finding{SchemaVersion: "0.1", ID: id, Title: "자격 증명 " + secret, Category: "security",
			Severity: "high", Validation: ValidationSupported, Disposition: "open", ObservationIDs: obs,
			Locations:  []Location{{Path: path, StartLine: 3, EndLine: 3}},
			Claims:     []Claim{{Assertion: "the key " + secret + " is committed", Kind: "observation"}},
			Conditions: []Condition{{Statement: "값 " + secret + "이 유효하다", Status: "assumed"}},
			Evidence: []Evidence{{ID: "ev_1", Kind: "code", Description: "line with " + secret,
				Excerpt: &sourceexcerpt.Excerpt{StartLine: 3, EndLine: 3, Text: "KEY=" + secret}}},
			Impact:         "누구나 " + secret + "을 쓸 수 있다.",
			Recommendation: Recommendation{Summary: "값 " + secret + "을 폐기한다."}}
	}
	detected := "config/app.env"
	r := Report{
		Observations: []Observation{{ID: "obs_1", TaskKey: "gitleaks", Tool: "gitleaks", RuleID: "generic-api-key", RawMessage: &msg}},
		Findings:     []Finding{planted("tool_gitleaks_1", []string{"obs_1"}, "other/file.go"), planted("review_model_1", nil, detected), planted("review_model_2", nil, "svc/plain.go")},
		Secrets:      &SecretsSection{Detections: []SecretDetection{{ObservationID: "obs_1", TaskKey: "gitleaks", RuleID: "generic-api-key", Path: &detected, StartLine: 3, EndLine: 3}}},
	}
	for _, id := range []string{"tool_gitleaks_1", "review_model_1"} {
		body, err := BuildReviewComment(ReviewCommentInput{Report: r, FindingID: id, Link: "https://codeye.example/#/x"}, Korean)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body, secret) || strings.Contains(body, "AKIA") || strings.Contains(body, "KEY=") || strings.Contains(body, "폐기") {
			t.Fatalf("%s: stored text reached the comment:\n%s", id, body)
		}
		if !strings.Contains(body, Korean.Label("review_comment.secret_title")) || !strings.Contains(body, Korean.Label("review_comment.secret")) || !strings.Contains(body, "codeye.example") {
			t.Fatalf("%s: fixed text or link missing:\n%s", id, body)
		}
	}
	// A finding elsewhere keeps its prose (the planted value shows that the
	// guard, not the field choice, kept the two above clean).
	if body, _ := BuildReviewComment(ReviewCommentInput{Report: r, FindingID: "review_model_2"}, Korean); !strings.Contains(body, "폐기") {
		t.Fatalf("an unrelated finding lost its prose:\n%s", body)
	}
}

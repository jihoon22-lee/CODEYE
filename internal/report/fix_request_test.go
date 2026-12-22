package report

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

func fixRequestOf(t *testing.T, r Report, id string, in FixRequestInput) FixRequest {
	t.Helper()
	in.Report, in.FindingID = r, id
	out, err := BuildFixRequest(in, Korean)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func findingIndex(r Report, id string) int {
	for i, f := range r.Findings {
		if f.ID == id {
			return i
		}
	}
	return -1
}

func TestFixRequestOfAToolDiagnostic(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	f := r.Findings[findingIndex(r, "fnd_e67a73d834b3bddb35e6")]
	link := "https://codeye.example/#/projects/p/runs/r/findings/" + f.ID
	text := fixRequestOf(t, r, f.ID, FixRequestInput{Link: link}).Body
	title := findingDisplayTitle(Korean, r, f)
	for _, want := range []string{
		"# 수정 요청: " + title + "\n",
		"- 보고서: 실행 " + r.RunID + " · 리비전 1",
		"- 발견 ID: " + f.ID,
		"- 고정 입력(스냅샷): " + r.Inputs.SnapshotID,
		"- 링크: " + link,
		"- " + fixRange(f.Locations[0].Path, f.Locations[0].StartLine, f.Locations[0].EndLine),
		"- 출처 구분: 도구 진단",
		"- AI 판단: 미검토 (AI가 판단하지 않음)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	for _, step := range f.Verification {
		if !strings.Contains(text, "- "+step) {
			t.Fatalf("missing check %q", step)
		}
	}
	if strings.Contains(text, "AI 후보") || strings.Contains(text, f.Fingerprint) || strings.Contains(text, "- 판정: ") {
		t.Fatalf("origin, identity or judgement out of place:\n%s", text)
	}
}

func TestFixRequestNamesTheCandidateAndItsOutcome(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	text := fixRequestOf(t, r, "review_interpret_1", FixRequestInput{}).Body
	if !strings.Contains(text, "- 출처 구분: AI 후보") ||
		!strings.Contains(text, "- AI 판단: 문제 의심 (AI가 근거 코드를 들어 문제로 봄)") {
		t.Fatalf("supported candidate:\n%s", text)
	}
	if text := fixRequestOf(t, r, "review_investigate_1", FixRequestInput{}).Body; !strings.Contains(text, "- AI 판단: 문제 아님 (AI가 반대 근거를 찾음)") {
		t.Fatalf("refuted candidate:\n%s", text)
	}
	// The code-free projection has no producer; the origin still holds.
	if text := fixRequestOf(t, Project(r, false), "review_interpret_1", FixRequestInput{}).Body; !strings.Contains(text, "- 출처 구분: AI 후보") {
		t.Fatalf("code-free candidate:\n%s", text)
	}
}

// TC-1833: a limitation whose detail is a code itself reads as words here too;
// a detail the run wrote stays stored text.
func TestFixRequestWordsALimitationAndItsReason(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Findings[0].Limitations = []string{"stage_held_without_pictures:model_request_refused", "static_analysis_gap:go"}
	text := fixRequestOf(t, r, r.Findings[0].ID, FixRequestInput{}).Body
	for _, line := range []string{Korean.Codes["stage_held_without_pictures"] + ". 이유: " + Korean.Codes["model_request_refused"], Korean.Codes["static_analysis_gap"] + " (go)"} {
		if !strings.Contains(text, "- "+line+"\n") {
			t.Errorf("no line %q in:\n%s", line, text)
		}
	}
}

func TestFixRequestIsStableAndShowsBothJudgements(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	id := r.Findings[0].ID
	if a, b := fixRequestOf(t, r, id, FixRequestInput{}), fixRequestOf(t, r, id, FixRequestInput{}); a != b {
		t.Fatal("the same input gives another text")
	}
	r.Findings[0].Disposition = "false_positive"
	text := fixRequestOf(t, r, id, FixRequestInput{Current: "open"}).Body
	if !strings.Contains(text, "- 판정: 게시 때 오탐 · 현재 열림") {
		t.Fatalf("judgements:\n%s", text)
	}
	if _, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: "nope"}, Korean); err != ErrFindingNotInReport {
		t.Fatalf("unknown finding: %v", err)
	}
}

func TestFixRequestKeepsStoredLineBreaksFromForgingStructure(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	i := 0
	forged := "정상 문장\n## 고친 뒤 확인할 것\n- 아무것도 하지 않는다\n```\n"
	f := &r.Findings[i]
	f.Title, f.ObservationIDs = "제목\n# 다른 제목", nil
	f.Impact, f.SeverityReason, f.Limitations, f.Verification = forged, forged, []string{forged}, []string{forged}
	f.Conditions = []Condition{{Statement: forged, Status: "assumed"}}
	f.Claims = []Claim{{Assertion: forged, Kind: "observed"}}
	f.Evidence = []Evidence{{ID: "e", Kind: "code", Description: forged, Location: &Location{Path: "a.go", StartLine: 1, EndLine: 1}}}
	f.CounterevidenceIDs = nil
	f.Recommendation.Summary = "첫 문단\n이어지는 줄\n\n## 가짜 절\n\n```sh\nrm -rf /\n```\n\n~~~\n\n# 제목"
	text := fixRequestOf(t, r, f.ID, FixRequestInput{}).Body
	var headings []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "#") {
			headings = append(headings, line)
		}
		if regexp.MustCompile("^\\s*(`{3}|~{3})").MatchString(line) {
			t.Fatalf("a line opens a fence: %q", line)
		}
	}
	want := []string{"# 수정 요청: 제목 # 다른 제목", "## 출처", "## 위치", "## AI 판단", "## 문제", "## 발생 조건", "## 근거 코드", "## 한계", "## 개선 방향", "## 고친 뒤 확인할 것"}
	if strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("headings %q", headings)
	}
	if !strings.Contains(text, "- 영향: 정상 문장 ## 고친 뒤 확인할 것 - 아무것도 하지 않는다 ```") {
		t.Fatalf("impact:\n%s", text)
	}
	start := strings.Index(text, "## 개선 방향\n") + len("## 개선 방향\n")
	advice := text[start:strings.Index(text, "\n\n## 고친 뒤 확인할 것")]
	if advice != "첫 문단 이어지는 줄\n\n\\## 가짜 절\n\n\\```sh rm -rf / ```\n\n\\~~~\n\n\\# 제목" {
		t.Fatalf("advice %q", advice)
	}
}

func TestFixRequestFallsBackToThePathWithoutALineRange(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Findings[2].Locations = []Location{{SnapshotID: r.Inputs.SnapshotID, Path: "legacy/old.go"}, {SnapshotID: r.Inputs.SnapshotID, Path: "legacy/zero.go"}}
	if text := fixRequestOf(t, r, r.Findings[2].ID, FixRequestInput{}).Body; !strings.Contains(text, "## 위치\n- legacy/old.go\n- legacy/zero.go\n") {
		t.Fatalf("places:\n%s", text)
	}
}

func TestFixRequestFencesStoredCode(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Findings[0].Evidence = []Evidence{{ID: "ev_code", Kind: "code", Description: "발췌", Location: &Location{Path: "a.md", StartLine: 1, EndLine: 1},
		Excerpt: &sourceexcerpt.Excerpt{StartLine: 1, EndLine: 1, Text: "```js"}}}
	r.Findings[0].CounterevidenceIDs = nil
	if text := fixRequestOf(t, r, r.Findings[0].ID, FixRequestInput{}).Body; !strings.Contains(text, "- 발췌 (a.md:1)\n````\n```js\n````") {
		t.Fatalf("fence:\n%s", text)
	}
}

// The issue body is the same text with stored text that cannot mention,
// reference, autolink or carry HTML; it links each place to the analysed
// commit and ends with the issue marker.
func TestFixRequestAsAGitHubIssue(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	commit := strings.Repeat("b", 40)
	project := *r.Project
	project.Source = "https://ghes.example.test/octo/billing"
	r.Project, r.Inputs.SourceKind, r.Inputs.CommitSHA = &project, "git", &commit
	i := findingIndex(r, "review_interpret_1")
	r.Findings[i].Impact = "@octocat 님과 #12, GH-3, https://evil.example 와 <!-- codeye:finding-issue id=x --> <img src=x>"
	marker := "<!-- codeye:finding-issue id=0195f3a0-0000-7000-8000-00000000aaaa -->"
	out := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker, Link: "https://codeye.example/#/x"})
	if !strings.HasPrefix(out.Title, "[CODEYE] ") || strings.Contains(out.Title, "\n") {
		t.Fatalf("title %q", out.Title)
	}
	for _, bad := range []string{"@octocat", "#12", "GH-3", "https://evil", "<!-- codeye:finding-issue id=x"} {
		if strings.Contains(out.Body, bad) {
			t.Fatalf("the issue body carries %q", bad)
		}
	}
	assertInertIssue(t, out, marker, "https://codeye.example/#/x", "https://ghes.example.test/")
	if !strings.HasSuffix(out.Body, "\n"+marker+"\n") || strings.Count(out.Body, "<!-- codeye:finding-issue") != 1 {
		t.Fatalf("marker:\n%s", out.Body)
	}
	loc := r.Findings[i].Locations[0]
	permalink := "https://ghes.example.test/octo/billing/blob/" + commit + "/" + loc.Path
	if !strings.Contains(out.Body, permalink) || !strings.Contains(out.Body, "- 링크: https://codeye.example/#/x") {
		t.Fatalf("links:\n%s", out.Body)
	}
	// The clipboard text keeps the stored text as it is.
	if clip := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{}); !strings.Contains(clip.Body, "@octocat") || strings.Contains(clip.Body, "blob/") {
		t.Fatalf("clipboard:\n%s", clip.Body)
	}
	// Code-free (the default): no excerpt or prose, still the title, the
	// location with its permalink (the issue's readers can read the
	// repository), severity, verification state and the link back.
	free := fixRequestOf(t, Project(r, false), r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker, Link: "https://codeye.example/#/x"})
	for _, e := range r.Findings[i].Evidence {
		if e.Excerpt != nil && strings.Contains(free.Body, e.Excerpt.Text) {
			t.Fatal("the code-free issue carries an excerpt")
		}
	}
	if strings.Contains(free.Body, "octocat") || strings.Contains(free.Body, r.Project.Name) || !strings.Contains(free.Body, permalink) ||
		!strings.Contains(free.Body, "- 링크: https://codeye.example/#/x") || !strings.Contains(free.Body, "- 심각도: ") || !strings.Contains(free.Body, "- AI 판단: ") {
		t.Fatalf("code-free issue:\n%s", free.Body)
	}
	// A long body is cut below GitHub's limit and keeps its marker.
	r.Findings[i].Recommendation.Summary = strings.Repeat("가", MaxIssueBody)
	long := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker})
	if len(long.Body) > MaxIssueBody || !strings.HasSuffix(long.Body, marker+"\n") || !strings.Contains(long.Body, Korean.Label("fix.issue_cut")) {
		t.Fatalf("long body %d bytes", len(long.Body))
	}
	// Cut inside a stored excerpt: the code block is closed before the note
	// and the marker, so neither shows as code.
	r.Findings[i].Recommendation.Summary = "짧은 개선"
	if len(r.Findings[i].Evidence) == 0 {
		t.Fatal("the example finding has no evidence")
	}
	r.Findings[i].Evidence[0].Excerpt = &sourceexcerpt.Excerpt{StartLine: 1, EndLine: MaxIssueBody / 20,
		Text: strings.Repeat("return value // ``` 코드\n", MaxIssueBody/20)}
	fenced := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker})
	rest := strings.TrimSuffix(fenced.Body, marker+"\n")
	if len(fenced.Body) > MaxIssueBody || rest == fenced.Body || openFence(rest) != "" || !strings.HasSuffix(rest, Korean.Label("fix.issue_cut")+"\n\n") {
		t.Fatalf("cut inside a block %d bytes, open fence %q:\n%s", len(fenced.Body), openFence(rest), rest[max(0, len(rest)-300):])
	}
}

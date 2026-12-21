package prcomment

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Text from a finding cannot notify anyone or link anything: character
// references (&#64;, &commat;, &#35;) stay text because "&" is escaped
// first, and plain mentions, issue references, GH- references and URLs
// are broken.
func TestRenderedTextHasNoLiveMentionOrReference(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	r.Findings[0].Title = "printf 오류 &#64;someone &commat;someone @someone #12 &#35;13 GH-14 https://github.com/acme/widget/issues/15 www.example.com"
	r.Findings[0].Impact = "출력이 깨진다 &#x40;other &#X23;16"
	body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	t.Logf("%s", body)
	// The text after the two hidden marker lines is what GitHub renders.
	shown := body[strings.Index(body, "###"):]
	for _, live := range []*regexp.Regexp{
		regexp.MustCompile(`@[A-Za-z0-9]`),        // a mention
		regexp.MustCompile(`#[0-9]`),              // an issue reference
		regexp.MustCompile(`(?i)\bGH-[0-9]`),      // a GH- reference
		regexp.MustCompile(`&#|&commat;`),         // a character reference GitHub would decode
		regexp.MustCompile(`(?i)https?://|www\.`), // an autolink
	} {
		if m := live.FindString(shown); m != "" {
			t.Errorf("live %q in the rendered comment", m)
		}
	}
	for _, want := range []string{"&amp;#\u206064;someone", "&amp;commat;someone", "@⁠someone", "#⁠12", "&amp;#\u206035;13", "&amp;#x40;other"} {
		if !strings.Contains(shown, want) {
			t.Errorf("rendered text lacks %q", want)
		}
	}
}

// Nothing in the changes: the comment says so (not "결함 없음") and gives the
// counts of the existing code alone, without a "그 밖에" for listed items.
func TestRenderedCommentWithNothingInTheChanges(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	s := r.PullRequest
	s.Findings.ChangedFileOtherLines += s.Findings.ChangedLines + s.Findings.ChangedFile
	s.Observations.Elsewhere += s.Observations.ChangedLines + s.Observations.ChangedFile
	s.Findings.ChangedLines, s.Findings.ChangedFile, s.Observations.ChangedLines, s.Observations.ChangedFile = 0, 0, 0, 0
	s.Items = []report.PullRequestItem{}
	body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	if !strings.Contains(body, msg("none_in_changes")) || strings.Contains(body, "그 밖에 변경 부분") || strings.Contains(body, "#### "+msg("findings")) {
		t.Fatalf("comment:\n%s", body)
	}
	if want := "변경 밖(기존 코드)에는 발견 "; !strings.Contains(body, want) {
		t.Fatalf("comment lacks %q:\n%s", want, body)
	}
}

func TestReportLinkRequiresConfiguredOrigin(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	r.PullRequest.Items = nil
	in := Input{ProjectID: project, RunID: runA, Report: &r}
	if body := Render(in); strings.Contains(body, "](http") || strings.Contains(body, "댓글에서 생략한 발견") {
		t.Error("footer without origin")
	}
	in.PublicOrigin = "https://codeye.example"
	if body := Render(in); !strings.Contains(body, "[CODEYE 보고서](https://codeye.example/#project="+project+"&run="+runA+")") {
		t.Error("missing report deep link")
	}
}

func TestCommentListsEveryFinding(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	body := Render(Input{ProjectID: project, RunID: runA, Pin: pin(headA, true), Report: &r, PublicOrigin: "https://codeye.example"})
	if !strings.Contains(body, oneLine(r.Findings[0].Title)) || strings.Contains(body, fmt.Sprintf(msg("omitted"), 0)) || !strings.Contains(body, "[CODEYE 보고서](") {
		t.Fatal("expected the finding and report link without a zero-omission sentence")
	}
}

func TestOmissionCountsOnlyEligibleChangesAboveCap(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	base := r.Findings[0]
	add := func(id, validation, disposition string, inChanges bool, limits ...string) {
		f := base
		f.ID = id
		f.Title = id
		f.Validation = validation
		f.Disposition = disposition
		f.Limitations = limits
		r.Findings = append(r.Findings, f)
		if inChanges {
			r.PullRequest.Items = append(r.PullRequest.Items, report.PullRequestItem{Kind: "finding", ID: id, Scope: report.ScopeChangedLines, Path: "example.go", Line: 5})
			r.PullRequest.Findings.ChangedLines++
		} else {
			r.PullRequest.Findings.Elsewhere++
		}
	}
	for i := 0; i < maxFindings; i++ {
		add(fmt.Sprintf("eligible-%d", i), "supported", "open", true)
	}
	add("refuted-example", "refuted", "open", true)
	add("dismissed", "supported", "false_positive", true)
	add("held", "unreviewed", "open", true, "candidate_not_shipped")
	add("elsewhere", "supported", "open", false)
	body := Render(Input{ProjectID: project, RunID: runA, Report: &r})
	if !strings.Contains(body, fmt.Sprintf(msg("omitted"), 1)) || strings.Contains(body, "refuted-example") {
		t.Fatal(body)
	}
}

func TestFinishKeepsFooterAndWholeCharacters(t *testing.T) {
	ending := fmt.Sprintf(msg("report_link"), "https://codeye.example/#project="+project+"&run="+runA)
	suffix := "\n\n" + msg("cut") + "\n<sub>" + msg("footer") + "</sub>\n\n" + ending + "\n"
	// Vary the offset so the byte limit falls both on and inside a Korean character.
	for offset := 0; offset < len("한"); offset++ {
		var b strings.Builder
		b.WriteString(strings.Repeat("a", offset))
		b.WriteString(strings.Repeat("한", MaxBody/len("한")+1))
		out := finish(&b, ending)
		if len(out) > MaxBody || len(out) < MaxBody-2 || !utf8.ValidString(out) || !strings.HasSuffix(out, suffix) {
			t.Fatalf("truncated comment at offset %d lost text or its footer", offset)
		}
	}
}

// TC-1249: a graded report's comment shows the report's own area counts
// (summary.areas) and lists no reference result in the changes; an earlier
// revision's comment has no area line.
func TestCommentShowsTheStoredAreaCounts(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	r.Summary.Areas = &report.AreaCounts{StaticAnalysis: 3, Structure: 1, Secrets: 2, CodeReview: 1, Reference: 9, ByReason: map[string]int{report.RefTestCode: 9}}
	// An AI review that did not run shows a dash, not 0 (TC-1258).
	r.Coverage.AIReview.Status = report.AIReviewNotPerformed
	body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	a := r.Summary.Areas
	want := fmt.Sprintf("- 정적 분석 %d · 구조 %d · 중복 %d · 비밀정보 %d · AI 코드 검토 — · 참고 %d\n",
		a.StaticAnalysis, a.Structure, a.Duplication, a.Secrets, a.Reference)
	if !strings.Contains(body, want) {
		t.Errorf("comment lacks %q:\n%s", want, body)
	}
	r.Coverage.AIReview.Status = report.AIReviewPerformed
	body = Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	want = fmt.Sprintf("- 정적 분석 %d · 구조 %d · 중복 %d · 비밀정보 %d · AI 코드 검토 %d · 참고 %d\n",
		a.StaticAnalysis, a.Structure, a.Duplication, a.Secrets, a.CodeReview, a.Reference)
	if !strings.Contains(body, want) {
		t.Errorf("comment lacks %q:\n%s", want, body)
	}
	if !strings.Contains(body, "#### "+msg("findings")) {
		t.Fatalf("the example lists no finding in the changes:\n%s", body)
	}
	for i := range r.Findings {
		r.Findings[i].Reference = report.RefTestCode
	}
	for i := range r.Observations {
		r.Observations[i].Reference = report.RefTestCode
	}
	body = Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	if strings.Contains(body, "#### "+msg("findings")) || strings.Contains(body, "#### "+msg("diagnostics")) {
		t.Errorf("reference results are listed:\n%s", body)
	}
	// The gap list leaves out the gaps that only say the AI review did not
	// run, as the report's one gap count does (TC-1258); an earlier
	// revision lists every gap.
	r.Coverage.AIReview.Status = report.AIReviewNotPerformed
	r.Gaps = []report.Gap{{Section: report.SectionCodeReview, Code: "model_not_performed"}, {Section: "environment", Code: "dependency_unavailable"}}
	body = Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	aiGap := report.Korean.Label("section."+report.SectionCodeReview) + ": "
	if strings.Contains(body, aiGap) || !strings.Contains(body, report.Korean.Label("section.environment")+": ") {
		t.Errorf("graded gap list is not the counted gaps:\n%s", body)
	}
	r.Summary.Areas = nil
	body = Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	if strings.Contains(body, "AI 코드 검토 ") {
		t.Errorf("an earlier revision has an area line:\n%s", body)
	}
	if !strings.Contains(body, aiGap) {
		t.Errorf("an earlier revision's gap list lacks the AI review gap:\n%s", body)
	}
}

// Nothing in the changes is said only of what the run analyzed: as is when
// every analysis task completed, of the analyzed part when some did, and the
// analysis state when none did (TC-1398).
func TestNothingInTheChangesFollowsTheAnalysis(t *testing.T) {
	for _, c := range []struct {
		name, status, ai, run, want string
	}{
		{"every analysis task completed", "succeeded", report.AIReviewPerformed, report.StatusCompleted, msg("none_in_changes")},
		{"some completed", "succeeded", report.AIReviewPartial, report.StatusPartial, msg("none_in_changes_partial")},
		{"none completed", "failed", report.AIReviewNotRequested, report.StatusFailed, "검사하지 못했습니다."},
	} {
		r, err := report.Unmarshal(prReport(t, headA))
		if err != nil {
			t.Fatal(err)
		}
		s := r.PullRequest
		s.Findings.ChangedFileOtherLines += s.Findings.ChangedLines + s.Findings.ChangedFile
		s.Observations.Elsewhere += s.Observations.ChangedLines + s.Observations.ChangedFile
		s.Findings.ChangedLines, s.Findings.ChangedFile, s.Observations.ChangedLines, s.Observations.ChangedFile = 0, 0, 0, 0
		s.Items = []report.PullRequestItem{}
		// A report without analyzer sections reads it from the run status.
		r.Status = c.run
		for i := range sectionLanguages(r) {
			for j := range r.StaticAnalysis.Languages[i].Tools {
				r.StaticAnalysis.Languages[i].Tools[j].TaskStatus = c.status
				r.StaticAnalysis.Languages[i].Tools[j].Result = report.DiscoveryAccepted
			}
		}
		r.Coverage.AIReview.Status = c.ai
		body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
		if !strings.Contains(body, c.want) {
			t.Errorf("%s: comment lacks %q:\n%s", c.name, c.want, body)
		}
		if c.want != msg("none_in_changes") && strings.Contains(strings.ReplaceAll(body, msg("none_in_changes_partial"), ""), msg("none_in_changes")) {
			t.Errorf("%s: comment says nothing was found in the changes:\n%s", c.name, body)
		}
	}
}

func sectionLanguages(r report.Report) []report.StaticLanguage {
	if r.StaticAnalysis == nil {
		return nil
	}
	return r.StaticAnalysis.Languages
}

// TC-1576: the comment on a run of the AI review that read the repository
// says what it found by recheck result and gives the recheck of each
// listed finding; a reference result is counted, never listed.
func TestCommentShowsTheDirectReview(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	r.CodeReview = &report.CodeReviewSection{Recheck: &report.RecheckCounts{Candidates: 4, Supported: 1, Refuted: 1, Inconclusive: 1, NotRun: 1}}
	r.Findings[0].Recheck = &report.FindingRecheck{Outcome: report.RecheckOutcomeSupported, RunsDone: 2, RunsPlanned: 2, Sessions: []string{"d01"}}
	r.CodeReview.Sessions = &report.SessionCounts{Planned: 2, Accepted: 2, Completed: 2}
	body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	for _, want := range []string{
		"- AI 코드 검토가 찾은 문제 4건: 문제 의심 1 · 참고(다시 확인: 문제 아님 1 · 판단 보류 1 · 다시 확인 못 함 1)\n",
		"   다시 확인: 문제 의심 (확인 2번 중 2번 답함)\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("comment lacks %q:\n%s", want, body)
		}
	}
	// TC-1571: the static analysis rows the recheck examined, one line.
	r.CodeReview.StaticRecheck = &report.StaticRecheckCounts{Rows: 4, Planned: 4, Answered: 3, Supported: 1, Refuted: 1, Inconclusive: 1, NotRechecked: 1}
	if body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r}); !strings.Contains(body,
		"- 먼저 보일 정적 분석 결과 4건을 다시 확인함: 문제 의심 1 · 참고(다시 확인: 문제 아님 1 · 판단 보류 1) · 다시 확인 못 함 1\n") {
		t.Errorf("comment lacks the static recheck line:\n%s", body)
	}
	r.CodeReview.StaticRecheck = nil
	// No review ended with a result: no count line beside the area dash.
	r.CodeReview.Sessions = &report.SessionCounts{Planned: 2, Failed: 2}
	if body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r}); strings.Contains(body, "AI 코드 검토가 찾은 문제") {
		t.Errorf("a run without an accepted review shows found problems:\n%s", body)
	}
	r.CodeReview = nil
	r.Findings[0].Recheck = nil
	if body := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r}); strings.Contains(body, "다시 확인") {
		t.Errorf("a run without the direct review shows a recheck:\n%s", body)
	}
}

// TC-1650: from generator 42 the comment counts the findings the recheck did
// not answer beside "문제 의심", outside the reference group, and lists one
// in the changes as "다시 확인 못 함" with the runs that answered, or the
// name alone when its slot never started; a generator-41 revision keeps its
// line, which counted them in the reference group.
func TestCommentShowsUnrecheckedFindings(t *testing.T) {
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil {
		t.Fatal(err)
	}
	r.CodeReview = &report.CodeReviewSection{Recheck: &report.RecheckCounts{Candidates: 3, Supported: 1, NotRechecked: 1, NotRun: 1},
		Sessions: &report.SessionCounts{Planned: 1, Accepted: 1, Completed: 1}}
	r.Findings[0].Recheck = &report.FindingRecheck{Outcome: report.RecheckOutcomeNotRechecked, RunsDone: 1, RunsPlanned: 2, Sessions: []string{"d01"}}
	r.Findings[0].Reference = ""
	r.Builder.Version = strconv.Itoa(report.UnrecheckedListedSince)
	render := func() string {
		return Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r})
	}
	for _, want := range []string{
		"- AI 코드 검토가 찾은 문제 3건: 문제 의심 1 · 다시 확인 못 함 2 · 참고(다시 확인: 문제 아님 0 · 판단 보류 0)\n",
		"   다시 확인 못 함 (실행 2개 중 1개 답함)\n",
	} {
		if body := render(); !strings.Contains(body, want) {
			t.Errorf("comment lacks %q:\n%s", want, body)
		}
	}
	r.Findings[0].Recheck = &report.FindingRecheck{Outcome: report.RecheckOutcomeNotRun, Sessions: []string{"d01"}}
	if body := render(); !strings.Contains(body, "   다시 확인 못 함\n") || strings.Contains(body, "0번 답함") || strings.Contains(body, "0개 답함") {
		t.Errorf("a finding whose slot never started shows runs:\n%s", body)
	}
	r.Builder.Version = strconv.Itoa(report.UnrecheckedListedSince - 1)
	if body := render(); !strings.Contains(body, "- AI 코드 검토가 찾은 문제 3건: 문제 의심 1 · 참고(다시 확인: 문제 아님 0 · 판단 보류 0 · 다시 확인 못 함 2)\n") {
		t.Errorf("a generator-41 comment changed its line:\n%s", body)
	}
}

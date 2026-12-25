package prcomment

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// stagedReport is examples/report-stages-pull-request.json: a pull request
// that changes app/loans.py 36-42 and README.md 23, analyzed by stages.
func stagedReport(t *testing.T) report.Report {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report-stages-pull-request.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func stage(t *testing.T, r report.Report, id string) *report.AnalysisStage {
	t.Helper()
	i := slices.IndexFunc(r.Analysis.Stages, func(s report.AnalysisStage) bool { return s.ID == id })
	return &r.Analysis.Stages[i]
}

// TC-1768: the result comment of an analysis by stages has a row for every
// result item, the problems to see first with their places and links, how
// many lie outside the change, the stages that were not done with why and
// what to do, and the report's address. It speaks of no other review.
func TestResultCommentOfAStagedAnalysis(t *testing.T) {
	r := stagedReport(t)
	for _, id := range []string{"build", "test", "app", "load"} {
		s := stage(t, r, id)
		s.Status, s.Reason, s.Unblock = report.StageNotDone, "포크에서 온 pull request의 코드는 실행하지 않는다.", "저장소 브랜치로 옮겨 @octocat 에게 `make test`를 맡긴다."
	}
	structure, documents := stage(t, r, "structure"), stage(t, r, "documents")
	structure.Status, documents.Status, documents.Reason = report.StageNotApplicable, report.StagePartial, "긴 문서 하나를 읽지 못했다"
	r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == "problem_test-create-loan-limit" })].Title = "한도 @octocat #12 <b>x</b> `code()`"
	in := Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r, PublicOrigin: "https://codeye.example", OnLines: map[string]bool{"problem_review-create-loan-double-lend": true},
		Inline: &postgres.InlineOutcome{State: postgres.InlineOutcomePosted, Limit: 10, Posted: 1, Outside: 1}}
	body := Render(in)
	t.Logf("%s", body)
	for _, want := range []string{
		ProjectMarker(project), "- 상태: 부분 결과\n", "- 분석한 head: `aaaaaaa` (base `1111111`)", "- 바뀐 파일 3개(추가 8줄, 삭제 41줄)와 관련된 것만 분석했습니다.",
		"- 기준 커밋 `1111111`의 저장소 설정 파일(.codeye.yml)을 적용했습니다. 변경 파일 0개를 분석에서 뺐고, 도구 진단 0건을 보고서에서 뺐습니다.\n",
		"| 에러 | 3건 |", "| 취약점 | 0건 |", "| 구현 수준 | 동작함 2 · 동작하지 않음 5 · 확인 못 함 0 |", "| 문서와 구현 차이 | 1건 |", "| 보강할 부분 | 0건 |", "| 못 한 것 | 4건 |",
		"#### 먼저 볼 문제", "1. **[높음] 같은 책이 두 회원에게 동시에 대여된다** — `app/loans.py:31` · 변경 줄에 댓글 · [보고서에서 보기](https://codeye.example/#/projects/" + project + "/runs/" + runA + "/findings/problem_review-create-loan-double-lend)",
		"2. **[보통] 한도 @\u2060octocat #\u206012 &lt;b&gt;x&lt;/b&gt; …** — `app/loans.py:39`", "이 PR의 변경 밖에서 찾은 문제 6건은 보고서에 따로 있습니다.",
		"변경 줄 댓글: 확인된 문제 1건에 변경 줄 댓글이 있습니다(이번 분석 1건, 이전 분석 0건). 변경 줄에 위치가 없는 확인된 문제 1건은(는) 이 댓글과 보고서에서 확인합니다.",
		"#### 못 한 단계", "- 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트(못 함): 포크에서 온 pull request의 코드는 실행하지 않는다. 할 일: 저장소 브랜치로 옮겨 @\u2060octocat 에게 …를 맡긴다\n",
		"- 문서 읽기(일부): 긴 문서 하나를 읽지 못했다\n", "- 이 변경에서 볼 것이 없던 단계: 구조 분석\n", "[CODEYE 보고서](https://codeye.example/#project=" + project + "&run=" + runA + ")",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the comment lacks %q", want)
		}
	}
	for _, no := range []string{"결론:", "AI에 보냈습니다", "AI 검토를 하지 않아", "정적 분석만", "변경 부분의 도구 진단", "도구 진단도 나오지", "분석 공백", "먼저 검토했습니다", "make test", "먼저 확인할 항목"} {
		if strings.Contains(body, no) {
			t.Errorf("the comment says %q", no)
		}
	}

	// The summary chose nothing: the confirmed problems stand first, a problem
	// nobody could confirm says so.
	r = stagedReport(t)
	r.Analysis.Priorities = nil
	in.Report, in.Inline, in.OnLines, in.CurrentHead = &r, nil, nil, headB
	body = Render(in)
	if !strings.Contains(body, "1. **[높음] ") || !strings.Contains(body, "4. **[") || strings.Contains(body, "5. **[") || !strings.Contains(body, "`bbbbbbb`(으)로 바뀌었습니다") {
		t.Errorf("without a summary:\n%s", body)
	}
	// The change could not be computed, or no stage left a record.
	r.PullRequest.Change = &report.PullRequestChange{State: report.ChangeUnavailable, Unavailable: "merge_base_not_found"}
	if body = Render(in); !strings.Contains(body, "바뀐 줄을 계산하지 못해 바뀐 파일 2개 전체를 변경으로 보았습니다.") {
		t.Errorf("without a diff:\n%s", body)
	}
	r.PullRequest.Change.State = report.ChangeNotRecorded
	if body = Render(in); !strings.Contains(body, "단계가 남긴 기록이 없습니다.") {
		t.Errorf("without a record:\n%s", body)
	}
}

// TC-1911: the problems of the change that are rare or do not happen now are
// in the counts of the result comment, which says how many they are. They are
// not among the ones to see first unless the summary found no other, and no
// line comment is left for them.
func TestCommentsLeaveSeldomProblemsToTheReport(t *testing.T) {
	const limit = "problem_test-create-loan-limit"
	r := stagedReport(t)
	r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == limit })].Problem.Occurs = "rare"
	x := &r.Analysis.Results.Error
	if x.FindingIDs[len(x.FindingIDs)-1] != limit || x.Folded != 0 {
		t.Fatalf("the example lists %+v", x)
	}
	if got := ids(report.LineCommentItems(r)); !slices.Contains(got, limit) || len(got) != 4 {
		t.Fatalf("commented on before: %v", got)
	}
	x.Folded, r.Analysis.Priorities = 1, nil
	if got := ids(report.LineCommentItems(r)); slices.Contains(got, limit) || len(got) != 3 {
		t.Errorf("commented on %v", got)
	}
	in := Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r, PublicOrigin: "https://codeye.example"}
	body := Render(in)
	if !strings.Contains(body, "| 에러 | 3건(그중 1개는 드물거나 지금은 생기지 않는다) · 펼쳐 둔 문제 2개 |") || !strings.Contains(body, "| 문서와 구현 차이 | 1건 |") || strings.Contains(body, limit) || !strings.Contains(body, "3. **[") || strings.Contains(body, "4. **[") {
		t.Errorf("the comment of a folded problem:\n%s", body)
	}

	// One that nobody could confirm is counted beside the folded one.
	x.Unconfirmed = 1
	r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == x.FindingIDs[1] })].Problem.Verdict = report.VerdictUnconfirmed
	if body = Render(in); !strings.Contains(body, "| 에러 | 3건(그중 1개는 드물거나 지금은 생기지 않는다) · 펼쳐 둔 문제 2개 · 확인 못 함 1건 |") {
		t.Errorf("with an unconfirmed one:\n%s", body)
	}

	// The summary had nothing else to choose from.
	r.Analysis.Priorities = []report.AnalysisPriority{{FindingID: limit, Reason: "이것뿐이다"}}
	if body = Render(in); !strings.Contains(body, "1. **[보통] 책을 여섯 권까지 빌릴 수 있다**") || strings.Contains(body, "2. **[") {
		t.Errorf("the summary's choice:\n%s", body)
	}
}

// TC-1794: without a model nobody reads what the tools found on the changed
// files. The comment says how many there are, so that the zeros of its table
// are not taken for a clean change.
func TestResultCommentSaysTheToolResultsNobodyRead(t *testing.T) {
	r := stagedReport(t)
	in := Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r, PublicOrigin: "https://codeye.example"}
	const said = "모델이 읽지 못해"
	if body := Render(in); strings.Contains(body, said) {
		t.Errorf("a judged analysis:\n%s", body)
	}
	stage(t, r, "static_analysis").Status = report.StageNotDone
	looked := r.Analysis.Results.Error.LookedAt
	i := slices.IndexFunc(looked, func(x report.AnalysisLookedAt) bool { return x.Unit == "tool_results" })
	looked[i].Done, looked[i].Total = 0, 3
	if body := Render(in); !strings.Contains(body, "정적 분석 도구가 찾은 것 3건은 "+said+" 위의 수에 없습니다. 보고서에서 봅니다.\n") {
		t.Errorf("without a model:\n%s", body)
	}
	looked[i].Total = 0
	if body := Render(in); strings.Contains(body, said) {
		t.Errorf("without tool results:\n%s", body)
	}
}

// TC-1769: the result comment of a run of another profile is, byte for byte,
// what it was before runs of pull requests went through the stages: the
// golden texts were written by the code of that time.
func TestResultCommentOfOtherProfilesIsUnchanged(t *testing.T) {
	inline := &postgres.InlineOutcome{State: postgres.InlineOutcomePartial, Reason: InlineReasonReviewRejected, Limit: 2, Posted: 1, Already: 1, Outside: 1, OverLimit: 3, NotPosted: 1}
	for name, raw := range map[string][]byte{"go-vet": prReport(t, headA), "direct": readExampleReport(t, "report-direct.json"), "pull-request": readExampleReport(t, "report-pull-request.json")} {
		r, err := report.Unmarshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		on := map[string]bool{}
		if len(r.Findings) > 0 {
			on[r.Findings[0].ID] = true
		}
		got := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: pin(headA, true), Report: &r, PublicOrigin: "https://codeye.example", CurrentHead: headB, Inline: inline, OnLines: on})
		want, err := os.ReadFile("testdata/result-comment-" + name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s differs:\n%s", name, got)
		}
	}
}

func readExampleReport(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../examples/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(raw)
}

// TC-1770: the line comments of an analysis by stages are the errors,
// vulnerabilities and document gaps of the change the recheck confirmed, on
// the first of their places that lies on a changed line, and once per pull
// request over runs.
func TestLineCommentsOfAStagedAnalysis(t *testing.T) {
	files := []githubtest.File{
		{Filename: "app/loans.py", Status: "modified", Patch: patchOf("@@ -36,3 +36,7 @@", " a", "+b", "+c", "+d", "+e", " f", " g")},
		{Filename: "README.md", Status: "modified", Patch: patchOf("@@ -23,1 +23,1 @@", "-old", "+new")}}
	commentable := map[string][][2]int{"app/loans.py": {{36, 42}}, "README.md": {{23, 23}}}
	at := func(fake *githubtest.Server) []string {
		var out []string
		for _, rv := range fake.Reviews("acme/widget", 7) {
			for _, c := range rv.Comments {
				out = append(out, fmt.Sprintf("%s:%d-%d", c.Path, max(c.StartLine, 0), c.Line))
			}
		}
		return out
	}
	problem := func(r report.Report, id string) *report.Finding {
		return &r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == "problem_"+id })]
	}

	r := stagedReport(t)
	fake, m := inlineFake(t, headA, files, commentable), newMem()
	p := inlinePoster(fake, m)
	send := func(run string, r report.Report) *inlineResult {
		return p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(run, headA, 1), source(run, 10), &r, headA, false)
	}
	res := send(runA, r)
	// The double lending (31-46, clamped to the added lines), the limit (39)
	// and the missing mail (README.md 23); the narrow title has no place.
	if res.outcome.State != postgres.InlineOutcomePosted || res.outcome.Posted != 3 || res.outcome.Outside != 1 || !slices.Equal(at(fake), []string{"app/loans.py:37-40", "app/loans.py:0-39", "README.md:0-23"}) {
		t.Fatalf("%+v at %v", res.outcome, at(fake))
	}
	rv := fake.Reviews("acme/widget", 7)[0]
	if body := rv.Comments[0].Body; !strings.Contains(body, "심각도: 높음 · 재확인: 재현함 · 찾은 단계: 코드 검토") || strings.Contains(body, "AI 후보") || strings.Contains(body, "AI 코드 검토") {
		t.Errorf("the comment speaks of another review:\n%s", body)
	}
	if !strings.Contains(rv.Body, "CODEYE가 다시 확인한 문제 3건") || !strings.Contains(rv.Comments[0].Body, "같은 책이 두 회원에게 동시에 대여된다") || !res.onLines["problem_test-create-loan-limit"] {
		t.Errorf("%s\n%s", rv.Body, rv.Comments[0].Body)
	}

	// The next run finds the same problems, one of them moved: nothing is said twice.
	again := stagedReport(t)
	problem(again, "test-create-loan-limit").Locations[0].StartLine, problem(again, "test-create-loan-limit").Locations[0].EndLine = 41, 41
	if res := send(runB, again); res.outcome.Posted != 0 || res.outcome.Already != 3 || len(fake.Reviews("acme/widget", 7)) != 1 {
		t.Errorf("a second run: %+v", res.outcome)
	}

	// Not confirmed, judged away, an improvement, outside the change: none is commented.
	r = stagedReport(t)
	problem(r, "test-create-loan-limit").Problem.Verdict = report.VerdictUnconfirmed
	limit := "problem_test-create-loan-limit"
	if got := ids(report.LineCommentItems(r)); slices.Contains(got, limit) || slices.Contains(got, "problem_static-return-loan-undefined-name") || slices.Contains(got, "problem_load-list-books-slow") || len(got) != 3 {
		t.Errorf("commented on %v", got)
	}
	e := &r.Analysis.Results.Error
	e.FindingIDs = slices.DeleteFunc(e.FindingIDs, func(id string) bool { return id == "problem_review-create-loan-double-lend" })
	if got := ids(report.LineCommentItems(r)); len(got) != 2 {
		t.Errorf("a hidden problem is commented on: %v", got)
	}

	// A line the change only shows around its own is not a changed one.
	r = stagedReport(t)
	problem(r, "test-create-loan-limit").Locations[0].StartLine, problem(r, "test-create-loan-limit").Locations[0].EndLine = 41, 42
	fake, m = inlineFake(t, headA, files, commentable), newMem()
	p = inlinePoster(fake, m)
	if res := send(runA, r); res.outcome.Posted != 2 || res.outcome.Outside != 2 {
		t.Errorf("a line around the change: %+v at %v", res.outcome, at(fake))
	}

	// A document gap names the document first and the code after it: the
	// comment stands on the code when only that changed.
	r = stagedReport(t)
	gap := problem(r, "doc-overdue-mail-missing")
	gap.Locations = append(gap.Locations, report.Location{Path: "app/loans.py", StartLine: 40, EndLine: 40})
	fake, m = inlineFake(t, headA, files[:1], commentable), newMem()
	p = inlinePoster(fake, m)
	if send(runA, r); !slices.Contains(at(fake), "app/loans.py:0-40") {
		t.Errorf("commented at %v", at(fake))
	}
	if again := send(runB, r); again.outcome.Already != 3 {
		t.Errorf("a second run: %+v", again.outcome)
	}
}

func ids(l []report.Finding) []string {
	var out []string
	for _, f := range l {
		out = append(out, f.ID)
	}
	return out
}

package report

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

var analysisSectionIDs = []string{SectionAnalysis, SectionResults, SectionChecklist, SectionStages, SectionRecipes}

// TC-1718: both exports of a stages report open with the analysis: the six
// items and their counts, the problems to see first, the checklist, the
// thirteen stages in their order and how the project was run. Every in-page
// link has its target.
func TestStagesExports(t *testing.T) {
	r := newStagesRun(t).build(t)
	for _, detail := range []string{DetailSummary, DetailFull} {
		page, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		root := parsePage(t, string(page))
		sections := root.all(func(n *pageNode) bool { return n.attrs["data-section"] != "" })
		var ids []string
		for _, s := range sections {
			ids = append(ids, s.attrs["data-section"])
		}
		if len(ids) < 8 || !slices.Equal(ids[:5], analysisSectionIDs) || ids[5] != "overview" {
			t.Fatalf("%s: sections %v", detail, ids)
		}
		fact := func(name string) string {
			for _, n := range root.all(func(n *pageNode) bool { return n.attrs["data-keyfact"] == name }) {
				return n.textContent()
			}
			return ""
		}
		x := r.Analysis.Results
		for name, want := range map[string]int{"area.error": x.Error.Count, "area.vulnerability": x.Vulnerability.Count, "area.broken": x.Implementation.Broken, "area.doc_gap": x.DocGap.Count,
			"area.improvement": x.Improvement.Count, "gaps": x.NotDone.Count} {
			if got := fact(name); got != strconv.Itoa(want) {
				t.Errorf("%s: %s is %q, not %d", detail, name, got, want)
			}
		}
		for _, a := range root.all(func(n *pageNode) bool { return n.tag == "a" && strings.HasPrefix(n.attrs["href"], "#") }) {
			if id := a.attrs["href"][1:]; root.byID(id) == nil {
				t.Errorf("%s: a link to %q, which is not on the page once", detail, id)
			}
		}
		for _, f := range r.Findings {
			if f.Problem != nil && f.Problem.Verdict != VerdictWrong && root.byID(f.ID) == nil {
				t.Errorf("%s: %s is not on the page", detail, f.ID)
			}
		}

		md := string(RenderMarkdownAt(r, "0", Korean, detail))
		at := -1
		for _, s := range r.Analysis.Stages {
			i := strings.Index(md, "| "+strconv.Itoa(s.Order)+"\\. "+mdText(s.Title)+" | "+lab(Korean, "analysis.value", s.Status)+" |")
			if i <= at {
				t.Errorf("%s: stage %s is at %d, after %d", detail, s.ID, i, at)
			}
			at = i
		}
		for _, x := range r.Analysis.Priorities {
			if !strings.Contains(md, "](#"+x.FindingID+") | "+mdText(x.Reason)) || !strings.Contains(md, `<a id="`+x.FindingID+`"></a>`) {
				t.Errorf("%s: %s is not among the problems to see first", detail, x.FindingID)
			}
		}
		for _, m := range regexp.MustCompile(`\]\(#([^)]+)\)`).FindAllStringSubmatch(md, -1) {
			if !strings.Contains(md, `<a id="`+m[1]+`"></a>`) {
				t.Errorf("%s: Markdown links to %q, which has no anchor", detail, m[1])
			}
		}
		// TC-1777: the module the settings left out is told in both formats.
		if !strings.Contains(md, "제외 설정으로 분석하지 않은 모듈") || !strings.Contains(md, "| Python | `legacy` |") || !strings.Contains(string(page), "제외 설정으로 분석하지 않은 모듈") {
			t.Errorf("%s: the excluded module is not told", detail)
		}
		// The words of the earlier reviews and bare codes of the form.
		for _, no := range []string{"AI 후보", "모델 호출", "문서 대조와 판단 근거", "AI에 보낸 파일", ">not\\_tried<", "| not\\_tried", "masked\\_in\\_records", "confirmed\\_by\\_code |", "%!"} {
			if strings.Contains(md, no) {
				t.Errorf("%s: Markdown holds %q", detail, no)
			}
		}
		// The checks a summary shows, and every record in the full one.
		if !strings.Contains(md, "회원 스무 명이 같은 책을 함께 빌림") || !strings.Contains(md, "p95가 첫 단의 10배를 넘어") {
			t.Errorf("%s: the load checks are not shown", detail)
		}
		if got := strings.Contains(md, "`pytest --collect-only -q`"); got != (detail == DetailFull) {
			t.Errorf("%s: the commands are shown: %v", detail, got)
		}
	}
	full := string(RenderMarkdownAt(r, "0", Korean, DetailFull))
	// A tool result the static analysis stage judged says so beside it.
	if !strings.Contains(full, "두어도 되는 것 — 명령의 맨 바깥과 연결을 닫는 곳이다") {
		t.Error("the stage's reason for leaving a tool result is not beside it")
	}
	// A problem shows what the stages said of it next to its evidence.
	for _, want := range []string{"**재확인** 새로 만든 일반 회원으로 책을 지웠다", "**근거 명령 C51** 종료 코드 0", "def delete\\_book", "**결과 항목** 에러에서 옮김"} {
		if !strings.Contains(full, want) && !strings.Contains(full, strings.ReplaceAll(want, "\\", "")) {
			t.Errorf("the full export does not hold %q", want)
		}
	}
}

// TC-1910: both exports say how often a problem happens, and gather the ones
// that are rare or do not happen now in a closed fold at the end of their
// item, with their number beside the item's. In the section of the evidence
// they come after the problems to fix and the ones to check.
func TestExportsFoldSeldomProblems(t *testing.T) {
	const shown, rare, never = "problem_load-list-books-slow", "problem_review-list-books-page-over-end", "problem_test-import-books-untested"
	r := newStagesRun(t).build(t)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := strings.ReplaceAll(string(RenderMarkdownAt(r, "0", Korean, detail)), "\\", "")
		at := -1
		for _, want := range []string{"| [보강할 부분](#result-improvement) | 3건 · 드물거나 지금은 생기지 않는 문제 2개 |",
			"### 에러 · 5건 · 확인 못 함 1건\n", "| 발견 | 심각도 | 얼마나 자주 | 재확인 | 위치 |", "](#problem_static-return-loan-undefined-name) | 높음 | 흔히 생김 | 재현함 |",
			"### 보강할 부분 · 3건 · 드물거나 지금은 생기지 않는 문제 2개\n", "](#" + shown + ") | 낮음 | 가끔 생김 | 코드로 확인함 |",
			"<summary>드물거나 지금은 생기지 않는 문제 2개</summary>", "](#" + rare + ") | 낮음 | 드물게 생김 | 코드로 확인함 |", "](#" + never + ") | 낮음 | 지금은 생기지 않음 | 코드로 확인함 |", "</details>", "### 못 한 것",
			"## 문제의 근거", `<a id="` + shown + `"></a>`, "- **얼마나 자주** 가끔 생김", "### 추가 확인이 필요한 후보", `<a id="problem_review-import-books-partial-save"></a>`,
			"<summary>드물거나 지금은 생기지 않는 문제</summary>", `<a id="` + rare + `"></a>`, "- **얼마나 자주** 드물게 생김", `<a id="` + never + `"></a>`, "- **얼마나 자주** 지금은 생기지 않음", "</details>", "<summary>문제 아님</summary>"} {
			i := strings.Index(md[at+1:], want)
			if i < 0 {
				t.Fatalf("%s: Markdown does not hold %q after what comes before it", detail, want)
			}
			at += 1 + i
		}

		page, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		root := parsePage(t, string(page))
		folds := root.all(func(n *pageNode) bool {
			return n.tag == "details" && len(n.kids) > 0 && strings.HasPrefix(n.all(func(k *pageNode) bool { return k.tag == "summary" })[0].textContent(), "드물거나 지금은 생기지 않는 문제")
		})
		if len(folds) != 2 {
			t.Fatalf("%s: %d folds", detail, len(folds))
		}
		for _, fold := range folds {
			if _, open := fold.attrs["open"]; open {
				t.Errorf("%s: the fold is open", detail)
			}
		}
		linked := func(n *pageNode, id string) bool {
			return len(n.all(func(k *pageNode) bool { return k.tag == "a" && k.attrs["href"] == "#"+id })) > 0
		}
		if !linked(folds[0], rare) || !linked(folds[0], never) || linked(folds[0], shown) || !strings.Contains(folds[0].textContent(), "드물게 생김") {
			t.Errorf("%s: the item folds %s", detail, folds[0].textContent())
		}
		if folds[1].byID(rare) == nil || folds[1].byID(never) == nil || folds[1].byID(shown) != nil {
			t.Errorf("%s: the evidence folds other problems", detail)
		}
		for _, text := range []string{md, root.textContent()} {
			if !strings.Contains(text, "드물게 생기거나 지금은 생기지 않는 문제는 항목마다 끝에 접어 두었습니다.") {
				t.Errorf("%s: how to read it does not tell of the fold", detail)
			}
		}
	}
	// The index of the findings keeps them below what stands open, whatever
	// their severity.
	var order []string
	for _, row := range newSecView(r, "0", Korean).FindingIndex().Rows {
		if row.Link == rare || row.Link == never {
			order = append(order, row.Link)
		} else if len(order) > 0 {
			t.Errorf("the index has %s below a folded problem", row.Title)
		}
	}
	if !slices.Equal(order, []string{rare, never}) {
		t.Errorf("the index ends with %v", order)
	}
	// Nothing is said of a fold in a report that has none.
	s := newStagesRun(t)
	for _, id := range []string{rare, never} {
		s.entry(t, "recheck", "verdicts", "problem_id", strings.TrimPrefix(id, "problem_"))["occurs"] = "sometimes"
	}
	if md := string(RenderMarkdownAt(s.build(t), "0", Korean, DetailFull)); strings.Contains(md, "지금은 생기지 않는") {
		t.Error("a report without a folded problem tells of one")
	}
}

// TC-1910: the code-free export keeps how often a problem happens and what is
// folded, and SARIF gives a problem the kind its verdict means whatever its
// item is.
func TestSeldomProblemsInTheOtherExports(t *testing.T) {
	r := newStagesRun(t).build(t)
	free := Project(r, false)
	if x := free.Analysis.Results.Improvement; x.Folded != 2 || !slices.Equal(x.FindingIDs, r.Analysis.Results.Improvement.FindingIDs) || free.finding(t, "problem_test-import-books-untested").Problem.Occurs != "none" {
		t.Errorf("%+v", x)
	}
	kinds := func(edit func(*stagesRun)) map[string]string {
		s := newStagesRun(t)
		edit(s)
		raw, err := RenderSARIF(s.build(t), "0", Korean)
		if err != nil {
			t.Fatal(err)
		}
		var doc sarifDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, x := range doc.Runs[0].Results {
			out[x.Properties["findingId"].(string)] = x.Kind + " " + x.Level
		}
		return out
	}
	const id = "load-list-books-slow"
	for verdict, want := range map[string]string{"confirmed_by_code": "fail note", "unconfirmed": "review none", "wrong": "pass none"} {
		got := kinds(func(s *stagesRun) { s.entry(t, "recheck", "verdicts", "problem_id", id)["verdict"] = verdict })
		if got["problem_"+id] != want || got["problem_test-import-books-untested"] != "fail note" {
			t.Errorf("an improvement that is %s is %q, a folded one %q", verdict, got["problem_"+id], got["problem_test-import-books-untested"])
		}
	}
}

// TC-1718: a list or a field of a later form is drawn under its own name.
func TestExportOfUnknownRecords(t *testing.T) {
	s := newStagesRun(t)
	s.parts["structure"] = map[string]any{"status": "done", "comparisons": []any{map[string]any{"id": "limits", "subject": "대여 한도", "locations": []any{"app/loans.py:39", "app/cli.py:21"}, "result": "conflict", "note": "두 곳의 값이 다르다"}},
		"owners": []any{map[string]any{"id": "loans", "team_size": 3.0, "shared": true}}}
	delete(s.noRecord, "structure")
	delete(s.status, "structure")
	delete(s.why, "structure")
	r := s.build(t)
	md := string(RenderMarkdownAt(r, "0", Korean, DetailFull))
	for _, want := range []string{"구조 분석 · 같은 일을 하는 곳 비교 1", "| 대여 한도 | 서로 다름 |", "구조 분석 · owners 1", "shared", "team\\_size", "| 예 | 3 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("the export does not hold %q", want)
		}
	}
	if sum := string(RenderMarkdownAt(r, "0", Korean, DetailSummary)); !strings.Contains(sum, "| 대여 한도 | 서로 다름 |") || strings.Contains(sum, "owners") {
		t.Error("the summary shows the comparisons and leaves the other records to the full export")
	}
}

// TC-1901: the build stage's part names what the last analysis could not get
// past and this one could, and a stage that took what the last one left says
// why it held no conversation.
func TestExportsOfAnAnalysisThatWentOn(t *testing.T) {
	s := newStagesRun(t)
	s.earlier = &stagedoc.Earlier{Compared: true, Earlier: checklist.Earlier{RunID: "0195f3a0-0000-7000-8000-00000000aaaa", FinishedAt: "2026-12-21T03:00:00Z",
		Blockers: []checklist.Blocker{{ID: "mail-server", Title: "메일 서버", Reason: "주소가 없다", Unblock: "주소를 준다"}}}}
	s.set("build", "cleared", []any{map[string]any{"id": "mail-server", "result": "works", "reason": "가짜 메일 서버를 띄웠다", "evidence": []any{"C1"}},
		map[string]any{"id": "old-python", "result": "not_needed", "reason": "3.12로 올렸다"}})
	s.condition = map[string]string{"documents": "stage_documents_unchanged", "checklist": "stage_checklist_unchanged", "recheck": "stage_problems_unchanged"}
	r := s.build(t)
	if l := r.Analysis.Stages[2].Records["cleared"]; len(l) != 2 || l[0]["title"] != "메일 서버" || l[1]["title"] != "old-python" {
		t.Fatalf("%v", l)
	}
	if s.set("build", "cleared", []any{}); len(s.build(t).Analysis.Stages[2].Records["cleared"]) != 0 {
		t.Error("nothing was cleared")
	}
	for _, detail := range []string{DetailSummary, DetailFull} {
		page, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		html, md := string(page), string(RenderMarkdownAt(r, "0", Korean, detail))
		for _, code := range s.condition {
			why, _ := Korean.CodeLabel(code)
			if !strings.Contains(md, "| "+mdText(why)+" |") || !strings.Contains(html, why) || strings.Contains(md+html, code) {
				t.Errorf("%s: %s is not told in words", detail, code)
			}
		}
		if detail == DetailSummary {
			continue
		}
		for _, want := range []string{"빌드·실행 준비 · 지난 분석 뒤 풀린 것 2", "| 메일 서버 | 동작함 |", "| old\\-python | 필요 없어짐 |"} {
			if !strings.Contains(md, want) {
				t.Errorf("the Markdown does not hold %q", want)
			}
		}
		if !strings.Contains(html, "지난 분석 뒤 풀린 것 2") || !strings.Contains(html, "필요 없어짐") {
			t.Error("the page does not show what was cleared")
		}
	}
}

// TC-1718: the code-free exports hold the counts, results and ids and none of
// the stages' texts.
func TestStagesCodeFreeExports(t *testing.T) {
	s := newStagesRun(t)
	r := Project(s.build(t), false)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := string(RenderMarkdownAt(r, "0", Korean, detail))
		page, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range s.commands {
			if len(c.Command) > 6 && (strings.Contains(md, mdCode(c.Command)) || strings.Contains(string(page), "<code>"+c.Command)) {
				t.Errorf("%s: the export holds the command %q", detail, c.Command)
			}
		}
		if !strings.Contains(md, "| create\\-loan | 동작하지 않음 | 실패 |") || strings.Contains(md, "늦은 반납") || strings.Contains(string(page), "늦은 반납") || strings.Contains(md, "count &gt; 5") {
			t.Errorf("%s: the code-free export: %s", detail, md[:min(len(md), 4000)])
		}
	}
}

// TC-1718: the fix request of a problem holds the stage that found it, what
// the recheck said, the promise it breaks and the commands that showed it.
func TestFixRequestOfAProblem(t *testing.T) {
	r := newStagesRun(t).build(t)
	id := "problem_review-create-loan-double-lend"
	x, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: id}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"- 찾은 단계: 코드 검토", "- 재확인: 재현함 — ", "- 어긋난 약속: 회원이 책을 빌리고 돌려준다", "python loans_together.py --same 20", "def create_loan"} {
		if !strings.Contains(x.Body, want) {
			t.Errorf("the fix request does not hold %q", want)
		}
	}
	free, err := BuildFixRequest(FixRequestInput{Report: Project(r, false), FindingID: id}, Korean)
	if err != nil || strings.Contains(free.Body, "loans_together") || strings.Contains(free.Body, "def create_loan") || !strings.Contains(free.Body, "재현함") {
		t.Errorf("%v %s", err, free.Body)
	}
}

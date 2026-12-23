package report

import (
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

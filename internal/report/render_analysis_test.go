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
		for _, want := range []string{"| [보강할 부분](#result-improvement) | 3건 · 펼쳐 둔 문제 1개 · 드물거나 지금은 생기지 않는 문제 2개 |",
			"### 에러 · 5건 · 확인 못 함 1건\n", "| 발견 | 심각도 | 얼마나 자주 | 재확인 | 위치 |", "](#problem_static-return-loan-undefined-name) | 높음 | 흔히 생김 | 재현함 |",
			"### 보강할 부분 · 3건 · 펼쳐 둔 문제 1개 · 드물거나 지금은 생기지 않는 문제 2개\n", "](#" + shown + ") | 낮음 | 가끔 생김 | 코드로 확인함 |",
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

// TC-1932: both exports of an analysis that went on from another open with how
// many problems are new, went on and are fixed. Every list says of a problem
// whether it is new, or when it was found first and what became of it. The
// fixed ones stand in a fold of their own at the end of their item, with what
// showed it, and apart from the wrong ones.
func TestExportsTellTheProblemsThatWentOn(t *testing.T) {
	const found = "처음 찾음 2026-12-22 03:00 UTC"
	first := newStagesRun(t).build(t)
	r := continuedRun(t, first).build(t)
	if first.CreatedAt != "2026-12-22T03:00:00Z" {
		t.Fatalf("the first analysis is of %s", first.CreatedAt)
	}
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := strings.ReplaceAll(string(RenderMarkdownAt(r, "0", Korean, detail)), "\\", "")
		at := -1
		for _, want := range []string{"**지난 분석 뒤** 새로 찾음 1 · 이어짐 8 · 고쳐짐 1\n", "‘지난 분석 뒤’는",
			"## 분석 결과", "지난 분석(2026-12-22 03:00 UTC)에서 이어진 문제 8건 · 그대로 5 · 다시 확인함 2 · 다시 확인 못 함 1\n", "| [에러](#result-error) | 4건 · 고쳐진 문제 1건 |",
			"### 먼저 볼 문제", "| 발견 | 지난 분석 뒤 | 까닭 |", "](#problem_" + keptProblem + ") | 그대로 · " + found + " |", "](#problem_" + newProblem + ") | 새로 찾음 |",
			"### 에러 · 4건 · 고쳐진 문제 1건\n", "| 발견 | 심각도 | 얼마나 자주 | 재확인 | 지난 분석 뒤 | 위치 |", "](#problem_" + confirmedMoved + ") | 높음 | 가끔 생김 | 재현함 | 다시 확인함 · " + found + " |",
			"](#problem_" + newProblem + ") | 보통 | 흔히 생김 | 재현함 | 새로 찾음 |", "](#problem_" + notReached + ") | 보통 | 가끔 생김 | 재현함 | 다시 확인 못 함 · " + found + " |",
			"<summary>고쳐진 문제 1건</summary>", "| 발견 | 심각도 | 고쳐졌다고 본 까닭 | 처음 찾은 때 |",
			"](#problem_" + foundFixed + ") | 높음 | 반납일이 지난 대여를 반납하니 200과 연체료가 나왔다. 하루 연체료를 모듈의 상수로 두고 쓴다 · 근거 명령 C49 | 2026-12-22 03:00 UTC |", "</details>",
			"<summary>다시 확인해 틀린 것으로 정한 문제 1건</summary>", "](#problem_" + foundWrong + ") | 보통 | 지금은 생기지 않음 | 틀린 것으로 정함 | 다시 확인함 · " + found + " |", "</details>",
			"| 문제 아님·고쳐짐 | 2 |", "문제 아님·고쳐짐 2 |",
			"## 문제의 근거", `<a id="problem_` + keptProblem + `"></a>`, "<summary>고쳐진 문제</summary>", `<a id="problem_` + foundFixed + `"></a>`, "</details>", "<summary>문제 아님</summary>", `<a id="problem_` + foundWrong + `"></a>`} {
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
		for name, want := range map[string]string{"earlier.new": "1", "earlier.carried": "8", "earlier.fixed": "1"} {
			x := root.all(func(n *pageNode) bool { return n.attrs["data-keyfact"] == name })
			if len(x) != 1 || x[0].textContent() != want || !x[0].visible() {
				t.Errorf("%s: %s is not told once at the top", detail, name)
			}
		}
		for _, a := range root.all(func(n *pageNode) bool { return n.tag == "a" && strings.HasPrefix(n.attrs["href"], "#") }) {
			if id := a.attrs["href"][1:]; root.byID(id) == nil {
				t.Errorf("%s: a link to %q, which is not on the page once", detail, id)
			}
		}
		for _, text := range []string{md, root.textContent()} {
			for _, no := range []string{"· fixed", "| fixed", "not_checked", "| kept", "%!", "반대 근거(확인한 방어 코드·배제한 가능성) · 코드 · 단계가 적은 위치입니다. `app/loans.py:92"} {
				if strings.Contains(text, no) {
					t.Errorf("%s: the export holds %q", detail, no)
				}
			}
			for _, want := range []string{"처음 찾은 때", "고쳐졌다고 본 까닭", "이어진 문제 8건"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s: the export does not hold %q", detail, want)
				}
			}
		}
		for name, text := range map[string]string{"Markdown": string(RenderMarkdownAt(first, "0", Korean, detail)), "page": func() string { b, _ := RenderHTMLAt(first, "0", Korean, detail); return string(b) }()} {
			for _, no := range []string{"지난 분석", "새로 찾음", "이어짐", "고쳐", "처음 찾"} {
				if strings.Contains(text, no) {
					t.Errorf("%s: the %s of a first analysis holds %q", detail, name, no)
				}
			}
		}
	}
	// Beside its evidence each problem says it in a sentence. One this analysis
	// did not argue names the commands of the analysis that did.
	full := strings.ReplaceAll(string(RenderMarkdownAt(r, "0", Korean, DetailFull)), "\\", "")
	of := func(id string) string {
		_, text, ok := strings.Cut(full, `<a id="problem_`+id+`"></a>`+"\n\n#### ")
		if !ok {
			t.Fatalf("%s has no evidence", id)
		}
		text, _, _ = strings.Cut(text, "\n#### ")
		return text
	}
	for id, want := range map[string][]string{
		keptProblem:      {"- **처음 찾은 때** 2026-12-22 03:00 UTC · 분석 `" + first.RunID + "`", "- **지난 분석 뒤** 문제가 있는 코드가 그대로여서 지난 판정을 두었습니다.", "- **지난 판정의 근거** 명령 C51 · 분석 `" + first.RunID + "`", "- 근거 · 기록 · 지난 분석에서 이어받은 기록입니다."},
		confirmedMoved:   {"- **지난 분석 뒤** 이번에 다시 확인했습니다.", "- **근거 명령 C51** 종료 코드 0"},
		foundWrong:       {"- **지난 분석 뒤** 이번에 다시 확인해 틀린 것으로 정했습니다.", "- 반대 근거(확인한 방어 코드·배제한 가능성) · "},
		foundFixed:       {"- **지난 분석 뒤** 이번에 다시 확인하니 고쳐져 있었습니다.", "- AI 판단 · 고쳐짐 · ", "- 고쳐졌다고 본 근거 · 코드 · 단계가 적은 위치입니다. `app/loans.py:92-92"},
		notReached:       {"- **지난 분석 뒤** 문제가 있는 코드가 바뀌었지만 이번에는 다시 확인하지 못했습니다.", "- **지난 판정의 근거** 명령 C8, C50 · 분석 `" + first.RunID + "`"},
		confirmedNoPlace: {"- **지난 분석 뒤** 이번에 다시 확인했습니다."},
	} {
		for _, w := range want {
			if !strings.Contains(of(id), w) {
				t.Errorf("%s does not say %q:\n%s", id, w, of(id))
			}
		}
	}
	for id, no := range map[string]string{newProblem: "지난 분석", confirmedMoved: "지난 판정의 근거", foundFixed: "반대 근거"} {
		if strings.Contains(of(id), no) {
			t.Errorf("%s says %q", id, no)
		}
	}
}

// TC-1932: a problem the recheck saw again without settling it, one it did not
// come to that nobody had settled before, one a person had put aside whose
// code changed and one of a place that is gone each say so in words of their
// own.
func TestWhatBecameOfAProblem(t *testing.T) {
	first := newStagesRun(t).build(t)
	s := continuedRun(t, first)
	s.entry(t, "recheck", "verdicts", "problem_id", confirmedMoved)["verdict"] = "unconfirmed"
	_, gone := s.carried(t, notReached)
	gone.Gone = []string{"app/limits.py:3"}
	_, hidden := s.carried(t, keptHidden)
	hidden.State = stagedoc.ProblemChanged
	_, unsettled := s.carried(t, "review-list-books-page-over-end")
	unsettled.Verdict["verdict"] = "unconfirmed"
	r := s.build(t)
	md := strings.ReplaceAll(string(RenderMarkdownAt(r, "0", Korean, DetailFull)), "\\", "")
	for _, want := range []string{"| 확인 못 함 | 다시 봤지만 확인 못 함 · 처음 찾음 ", "- **지난 분석 뒤** 이번에 다시 봤지만 확인하지 못했습니다.",
		"- **지금 소스에 없는 위치** `app/limits.py:3`", "| 다시 따지지 않음 · 처음 찾음 ", "- **지난 분석 뒤** 사람이 판정해 숨긴 문제라서 다시 따지지 않았습니다.",
		"- **지난 분석 뒤** 다시 확인할 문제였지만 이번에는 하지 못했습니다."} {
		if !strings.Contains(md, want) {
			t.Errorf("the export does not hold %q", want)
		}
	}
	// Of the parts of what went on only those there are.
	s = newStagesRun(t)
	s.nth, s.earlier = 1, &stagedoc.Earlier{Earlier: checklist.Earlier{RunID: first.RunID, FinishedAt: first.CreatedAt}}
	md = strings.ReplaceAll(string(RenderMarkdownAt(s.build(t), "0", Korean, DetailSummary)), "\\", "")
	if !strings.Contains(md, "**지난 분석 뒤** 새로 찾음 11 · 이어짐 0 · 고쳐짐 0\n") || !strings.Contains(md, "에서 이어진 문제 0건\n") || strings.Contains(md, "고쳐진 문제") || strings.Contains(md, "문제 아님·고쳐짐") {
		t.Errorf("an analysis that went on from one without problems does not say so:\n%s", md)
	}
}

// TC-1932: a fixed problem is none that is there in the other exports either.
// SARIF gives it the kind of a check that passed, the code-free export keeps
// what became of a problem and leaves out why, and the text to have a problem
// fixed says when it is known to be fixed or was not seen again.
func TestProblemsThatWentOnInTheOtherExports(t *testing.T) {
	first := newStagesRun(t).build(t)
	r := continuedRun(t, first).build(t)
	raw, err := RenderSARIF(r, "0", Korean)
	if err != nil {
		t.Fatal(err)
	}
	var doc sarifDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, x := range doc.Runs[0].Results {
		kinds[x.Properties["findingId"].(string)] = x.Kind + " " + x.Level
	}
	for id, want := range map[string]string{foundFixed: "pass none", foundWrong: "pass none", keptProblem: "fail error", confirmedMoved: "fail error", notReached: "fail warning"} {
		if got := kinds["problem_"+id]; got != want {
			t.Errorf("%s is %q in SARIF, want %q", id, got, want)
		}
	}

	free := Project(r, false)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := strings.ReplaceAll(string(RenderMarkdownAt(free, "0", Korean, detail)), "\\", "")
		for _, want := range []string{"**지난 분석 뒤** 새로 찾음 1 · 이어짐 8 · 고쳐짐 1\n", ") | 높음 | - · 근거 명령 C49 | 2026-12-22 03:00 UTC |", "| 재현함 | 다시 확인 못 함 · 처음 찾음 2026-12-22 03:00 UTC |"} {
			if !strings.Contains(md, want) {
				t.Errorf("%s: the code-free export does not hold %q", detail, want)
			}
		}
		if strings.Contains(md, "연체료가 나왔다") {
			t.Errorf("%s: the code-free export holds why a problem is fixed", detail)
		}
	}

	request := func(id string) string {
		x, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: "problem_" + id}, Korean)
		if err != nil {
			t.Fatal(err)
		}
		return x.Body
	}
	for id, want := range map[string][]string{
		foundFixed: {"- 재확인: 고쳐짐 — 반납일이 지난 대여를 반납하니", "- 지난 분석 뒤: 이번에 다시 확인하니 고쳐져 있었습니다.", "- 고쳐졌다고 본 근거: "},
		notReached: {"- 재확인: 재현함 — ", "- 지난 분석 뒤: 문제가 있는 코드가 바뀌었지만 이번에는 다시 확인하지 못했습니다."},
	} {
		body := request(id)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("the request about %s does not hold %q:\n%s", id, w, body)
			}
		}
		if strings.Contains(body, "반대 근거") || strings.Contains(body, "이어받은 기록") {
			t.Errorf("the request about %s: %s", id, body)
		}
	}
	if body := request(newProblem); strings.Contains(body, "지난 분석") {
		t.Errorf("a new problem: %s", body)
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

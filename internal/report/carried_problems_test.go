package report

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// goOn is what the environment stage of the next analysis records of what a
// report leaves: hidden are the problems a person put aside, state where the
// code of a problem is not as it was, both by the problem's id.
func goOn(t *testing.T, r Report, hidden []string, state map[string]string) *stagedoc.Earlier {
	t.Helper()
	left, err := EarlierAnalysis(canonical(t, r), func(f Finding, _ int) bool { return slices.Contains(hidden, f.Problem.ID) })
	if err != nil || left == nil {
		t.Fatalf("%+v, %v", left, err)
	}
	out := &stagedoc.Earlier{Earlier: *left, Compared: true, Problems: []stagedoc.Problem{}}
	for _, p := range left.Problems {
		x := stagedoc.Problem{Problem: p, State: cmp.Or(state[carriedID(p)], stagedoc.ProblemSame), Gone: []string{}}
		if p.Changed { // the worker says it with the state
			x.State, x.Changed = cmp.Or(state[carriedID(p)], stagedoc.ProblemChanged), false
		}
		out.Problems = append(out.Problems, x)
	}
	return out
}

func carriedID(p checklist.Problem) string { return guide.Entry(p.Entry).Str("id") }

// Where the problems of the first analysis stand in the second.
const (
	keptProblem      = "review-delete-book-any-member"
	keptFolded       = "review-list-books-page-over-end"
	keptHidden       = "test-import-books-untested"
	confirmedMoved   = "review-create-loan-double-lend"
	confirmedNoPlace = "app-list-books-narrow-title-hidden"
	foundWrong       = "review-import-books-partial-save"
	foundFixed       = "static-return-loan-undefined-name"
	notReached       = "test-create-loan-limit"
	newProblem       = "review-return-loan-fee-one-day-short"
)

// continuedRun is the analysis after the one whose report is first. In
// between, the late return was repaired in app/loans.py and a person put the
// missing test aside. Its stages meet the problems that were left again and
// name them, the recheck argues the ones whose code changed or that were not
// settled, and runs out of time before the last.
func continuedRun(t *testing.T, first Report) *stagesRun {
	t.Helper()
	s := newStagesRun(t)
	s.nth = 1
	s.earlier = goOn(t, first, []string{keptHidden}, map[string]string{foundFixed: "changed", confirmedMoved: "changed", notReached: "changed", confirmedNoPlace: "changed"})
	s.reviews = []ReviewFact{{Fingerprint: first.finding(t, "problem_"+keptHidden).Fingerprint, Version: 3, Disposition: "accepted_risk", FindingID: "problem_" + keptHidden}}
	for _, item := range s.list("checklist", "items") {
		s.saved = append(s.saved, item.(map[string]any)["id"].(string))
	}
	for stage := range s.parts {
		if s.parts[stage]["problems"] != nil {
			s.set(stage, "problems", []any{})
		}
	}
	change := func(stage, list, field, value string, to map[string]any) {
		e := s.entry(t, stage, list, field, value)
		for k, v := range to {
			if e[k] = v; v == nil {
				delete(e, k)
			}
		}
	}

	// The undefined name is gone, and the sort order is known to be checked.
	s.rows["ruff"] = s.rows["ruff"][1:]
	delete(s.findings, "F1")
	s.set("static_analysis", "judgements", s.list("static_analysis", "judgements")[1:])
	change("static_analysis", "judgements", "id", "book-sort", map[string]any{"verdict": "skip", "reason": "이어 붙이기 전에 허용한 열 이름인지 확인한다", "problem_id": nil})
	change("test", "checks", "checklist_id", "return-loan", map[string]any{"result": "pass", "problem_ids": nil, "note": "기한이 지난 반납도 200으로 끝난다"})
	change("app", "checks", "id", "return-loan-late", map[string]any{"result": "pass", "problem_ids": nil, "actual": "200과 연체료 200원"})
	change("conformance", "checks", "promise_id", "lend-book", map[string]any{"problem_ids": []any{confirmedMoved}, "note": "빌리기와 반납은 있다. 동시에 빌리면 두 회원에게 나간다"})
	for _, e := range s.list("code_review", "checks") {
		switch e := e.(map[string]any); {
		case e["checklist_id"] == "return-loan" && e["focus"] == "errors":
			e["problem_ids"], e["note"] = []any{newProblem}, "기한 안과 기한 뒤의 반납을 따라갔다. 늦은 날을 하루 적게 센다"
		case e["checklist_id"] == "book-sort-query" && e["focus"] == "security":
			e["result"], e["note"] = "clear", "이어 붙이기 전에 허용한 열 이름인지 확인한다"
			delete(e, "problem_ids")
		}
	}
	s.set("code_review", "problems", []any{map[string]any{"id": newProblem, "result_item": "error", "severity": "medium", "title": "연체료를 하루 적게 매긴다",
		"condition": "반납일을 넘겨 책을 돌려줄 때", "impact": "연체료가 늘 하루치 모자란다", "locations": []any{"app/loans.py:92"}, "fix": "반납한 날도 늦은 날로 센다", "occurs": "usual", "checklist_id": "return-loan"}})
	s.symbols["app/loans.py:92"] = "return_loan"
	for _, x := range s.lines { // the function of the loan stands seven lines lower
		if x.Path == "app/loans.py" && x.StartLine == 31 {
			x.Anchor, x.StartLine = 38, 38
			s.lines = append(s.lines, x)
			x.Anchor, x.StartLine, x.Text = 92, 92, "    fee = (days_late - 1) * FEE_PER_DAY"
			s.lines = append(s.lines, x)
		}
	}

	s.parts["recheck"] = map[string]any{"status": "partial", "reason": "시간이 모자라 문제 하나를 다시 따지지 못했다", "unblock": "이 단계의 시간 한도를 늘려 다시 분석한다", "verdicts": []any{
		map[string]any{"problem_id": newProblem, "verdict": "reproduced", "reason": "사흘 늦은 대여를 반납하니 연체료가 이틀 치였다", "evidence": []any{"C50"}, "occurs": "usual",
			"broken_promise": "하루 늦을 때마다 연체료를 매긴다(README.md:22)", "user_harm": "도서관이 연체료를 덜 받는다"},
		map[string]any{"problem_id": foundFixed, "verdict": "fixed", "reason": "반납일이 지난 대여를 반납하니 200과 연체료가 나왔다. 하루 연체료를 모듈의 상수로 두고 쓴다", "evidence": []any{"C49"}, "locations": []any{"app/loans.py:92"}},
		map[string]any{"problem_id": confirmedMoved, "verdict": "reproduced", "reason": "새 책 하나를 스무 명이 함께 빌리니 201이 셋 나왔다", "evidence": []any{"C51"}, "locations": []any{"app/loans.py:38-53"}, "occurs": "sometimes",
			"broken_promise": "회원이 책을 빌리고 돌려준다(README.md:20)", "user_harm": "빌렸다고 안내받은 회원이 책을 받지 못한다"},
		map[string]any{"problem_id": confirmedNoPlace, "verdict": "reproduced", "reason": "너비 360에서 다시 열어 보니 제목이 단추에 가렸다", "evidence": []any{"C52"}, "occurs": "usual",
			"broken_promise": "", "user_harm": "휴대전화로는 책을 골라 빌릴 수 없다", "severity": "high"},
		map[string]any{"problem_id": foundWrong, "verdict": "wrong", "reason": "가운데 줄이 틀린 CSV를 넣으니 한 권도 들어가지 않았다. 넣기 전체가 한 트랜잭션이다", "evidence": []any{"C53"}, "locations": []any{"app/cli.py:34-52"}, "occurs": "none"},
	}}
	s.commands = slices.DeleteFunc(s.commands, func(c fixtureCommand) bool { return c.Stage == "recheck" })
	zero := 0
	for _, c := range []fixtureCommand{
		{ID: "C49", Kind: "shell", Purpose: "반납일이 지난 대여 반납", Command: "curl -si -b member-a.txt -X POST http://127.0.0.1:8000/loans/3/return", ExitCode: &zero, Output: 131},
		{ID: "C50", Kind: "shell", Purpose: "사흘 늦은 반납의 연체료 보기", Command: "curl -si -b member-a.txt -X POST http://127.0.0.1:8000/loans/4/return", ExitCode: &zero, Output: 131},
		{ID: "C51", Kind: "shell", Purpose: "새 책 하나를 함께 빌리기", Command: "python loans_together.py --same 20", ExitCode: &zero, Output: 422},
		{ID: "C52", Kind: "browser", Purpose: "너비 360에서 책 목록 보기", Command: "browser screenshot list-books-360", Output: 199, Screen: "list-books-360"},
		{ID: "C53", Kind: "shell", Purpose: "가운데 줄이 틀린 CSV 넣기", Command: "reading-room import /work/data/broken-line.csv", ExitCode: &zero, Output: 58},
	} {
		c.Stage, c.State = "recheck", "exited"
		s.commands = append(s.commands, c)
	}

	text := func(item, text string) map[string]any { return map[string]any{"item": item, "text": text} }
	s.set("summary", "texts", []any{
		text("overview", "책방의 책과 대여를 관리하는 웹 앱이다. 지난 분석 뒤 늦은 반납이 고쳐졌다. 책 지우기와 동시 대여는 그대로 남았다."),
		text("error", "늦은 반납은 이제 저장된다. 다만 연체료를 하루 적게 매긴다. 두 회원이 동시에 같은 책을 빌릴 수 있고, 휴대전화 너비에서는 책 제목이 보이지 않는다."),
		text("vulnerability", "일반 회원이 책을 지울 수 있다. 지난 분석에서 찾은 그대로다."),
		text("implementation", "로그인, 책 목록, 반납, 관리자의 지우기, UTF-8 CSV 넣기는 써 보니 되었다. 대여 한도, 지우기 권한, CP949 CSV는 되지 않았다."),
		text("doc_gap", "연체 메일이 없고 CP949 CSV를 읽지 못한다. 둘 다 지난 분석에서 찾은 그대로다."),
		text("improvement", "책 목록은 동시 요청이 늘면 느려지고, 없는 쪽 번호에도 빈 목록으로 답한다."),
		text("not_done", "구조 분석은 시간 한도에 걸려 남은 것이 없다. 대여 한도의 문제는 코드가 바뀌었지만 다시 따지지 못했다."),
	})
	s.set("summary", "priorities", []any{
		map[string]any{"order": 1, "problem_id": keptProblem, "reason": "회원이면 누구나 기록을 없앨 수 있고 되돌릴 방법이 없다"},
		map[string]any{"order": 2, "problem_id": confirmedMoved, "reason": "두 회원이 겹쳐 빌리면 빌렸다고 믿은 책을 받지 못한다"},
		map[string]any{"order": 3, "problem_id": newProblem, "reason": "늦은 반납마다 생기고 한 줄만 고치면 된다"},
	})
	return s
}

// carried is a problem the record of the run has from the last analysis, and
// where.
func (s *stagesRun) carried(t *testing.T, id string) (int, *stagedoc.Problem) {
	t.Helper()
	for i := range s.earlier.Problems {
		if carriedID(s.earlier.Problems[i].Problem) == id {
			return i, &s.earlier.Problems[i]
		}
	}
	t.Fatalf("%s did not go on", id)
	return 0, nil
}

// TC-1925: a problem the last analysis left is a finding of this one, with the
// name and the identity it had. It says when it was found and what became of
// it: kept with its verdict because nothing it is about changed, argued again,
// fixed, or not reached by the recheck although its code changed.
func TestProblemsOfTheLastAnalysisAreFindings(t *testing.T) {
	first := newStagesRun(t).build(t)
	s := continuedRun(t, first)
	r := s.build(t)
	if r.RunID == first.RunID || r.CreatedAt == first.CreatedAt {
		t.Fatalf("both analyses are %s of %s", r.RunID, r.CreatedAt)
	}
	for id, want := range map[string]struct {
		state, verdict, validation, reference string
		places                                []string
		// evidence says whose commands they are: the last analysis's or, being
		// argued again, this one's.
		evidence string
		commands []string
	}{
		keptProblem:      {"kept", "reproduced", "reproduced", "", []string{"app/books.py:57-66"}, first.RunID, []string{"C51"}},
		keptFolded:       {"kept", "confirmed_by_code", "supported", "", []string{"app/books.py:18"}, first.RunID, []string{}},
		keptHidden:       {"kept", "confirmed_by_code", "supported", "", []string{"app/cli.py:21"}, first.RunID, []string{}},
		confirmedMoved:   {"confirmed", "reproduced", "reproduced", "", []string{"app/loans.py:38-53"}, r.RunID, []string{"C51"}},
		confirmedNoPlace: {"confirmed", "reproduced", "reproduced", "", nil, r.RunID, []string{"C52"}},
		foundWrong:       {"confirmed", "wrong", "refuted", "recheck_refuted", []string{"app/cli.py:34-52"}, r.RunID, []string{"C53"}},
		foundFixed:       {"fixed", "fixed", "refuted", "recheck_fixed", []string{"app/loans.py:88"}, r.RunID, []string{"C49"}},
		notReached:       {"not_checked", "reproduced", "reproduced", "", []string{"app/loans.py:39"}, first.RunID, []string{"C8", "C50"}},
	} {
		f, before := r.finding(t, "problem_"+id), first.finding(t, "problem_"+id)
		x, last := f.Problem, before.Problem
		if x.Earlier == nil {
			t.Errorf("%s does not say where it comes from", id)
			continue
		}
		if f.Title != before.Title || f.Impact != before.Impact || f.Recommendation.Summary != before.Recommendation.Summary || f.Category != before.Category || x.Stage != last.Stage ||
			x.ChecklistID != last.ChecklistID || x.PromiseID != last.PromiseID || f.Conditions[0].Statement != before.Conditions[0].Statement {
			t.Errorf("%s is not the problem it was:\n%s\n%s", id, indent(t, f), indent(t, before))
		}
		if f.Fingerprint != before.Fingerprint || !reflect.DeepEqual(f.FingerprintBasis, before.FingerprintBasis) {
			t.Errorf("%s is known by %s %+v, before by %s %+v", id, f.Fingerprint, f.FingerprintBasis, before.Fingerprint, before.FingerprintBasis)
		}
		var places []string
		for _, l := range f.Locations {
			places = append(places, AnalysisPlace{l.Path, l.StartLine, l.EndLine}.Ref())
		}
		if x.Earlier.State != want.state || x.Verdict != want.verdict || f.Validation != want.validation || f.Reference != want.reference || !slices.Equal(places, want.places) {
			t.Errorf("%s is %s, %s, %s, in reference for %q at %v", id, x.Earlier.State, x.Verdict, f.Validation, f.Reference, places)
		}
		if x.Earlier.FoundRunID != first.RunID || x.Earlier.FoundAt != first.CreatedAt || x.Earlier.EvidenceRunID != first.RunID || !slices.Equal(x.Earlier.Commands, last.Commands) {
			t.Errorf("%s comes from %+v", id, x.Earlier)
		}
		// Only the commands of this analysis are the finding's own.
		own := []string{}
		if want.evidence == r.RunID {
			own = want.commands
		} else if !slices.Equal(x.Earlier.Commands, want.commands) {
			t.Errorf("%s was shown by %v", id, x.Earlier.Commands)
		}
		if !slices.Equal(x.Commands, own) {
			t.Errorf("%s names the commands %v", id, x.Commands)
		}
	}
	if x := r.finding(t, "problem_"+notReached).Problem; !x.Earlier.Changed || len(x.Earlier.Gone) > 0 {
		t.Errorf("the problem nobody reached: %+v", x.Earlier)
	}
	if x := r.finding(t, "problem_"+newProblem).Problem; x.Earlier != nil {
		t.Errorf("a problem of this analysis comes from %+v", x.Earlier)
	}

	// The record of what was left stands for the commands this report has not.
	i, _ := s.carried(t, keptProblem)
	kept, pointer := r.finding(t, "problem_"+keptProblem), "/earlier/problems/"+itoa(i)
	at := slices.IndexFunc(kept.Evidence, func(e Evidence) bool { return e.JSONPointer != nil && *e.JSONPointer == pointer })
	if at < 0 || kept.Evidence[at].Kind != "tool" || slices.ContainsFunc(kept.Evidence, func(e Evidence) bool { return e.CommandID != "" }) {
		t.Fatalf("%+v", kept.Evidence)
	}
	task := ""
	for _, a := range r.Artifacts {
		if a.ID == kept.Evidence[at].ArtifactID {
			task = deref(a.TaskKey)
		}
	}
	if task != "stage.environment" || !slices.Contains(kept.Claims[0].EvidenceIDs, kept.Evidence[at].ID) {
		t.Errorf("the record is of %q, the claim stands on %v", task, kept.Claims[0].EvidenceIDs)
	}
}

// TC-1925: the analysis says which one it went on from and how many problems
// are new, went on by what became of them, or were fixed. The fixed ones stand
// apart in their item, from the listed ones as from the wrong ones, and no
// count or list of what is to be done has them.
func TestCountsOfTheProblemsThatWentOn(t *testing.T) {
	first := newStagesRun(t).build(t)
	s := continuedRun(t, first)
	r := s.build(t)
	a := r.Analysis
	if want := (AnalysisEarlier{RunID: first.RunID, FinishedAt: first.CreatedAt, New: 1, Kept: 5, Confirmed: 2, Fixed: 1, NotChecked: 1}); a.Earlier == nil || *a.Earlier != want || a.Earlier.Carried() != 8 {
		t.Fatalf("%+v, want %+v", a.Earlier, want)
	}
	listed := 0
	for _, item := range ProblemItems {
		listed += a.Results.Of(item).Count
	}
	if listed != a.Earlier.New+a.Earlier.Carried() {
		t.Errorf("%d problems are listed", listed)
	}
	id := func(l ...string) []string {
		for i := range l {
			l[i] = "problem_" + l[i]
		}
		return l
	}
	for item, want := range map[string][4][]string{ // listed, fixed, wrong, hidden
		ItemError:         {id(confirmedNoPlace, confirmedMoved, newProblem, notReached), id(foundFixed), id(foundWrong)},
		ItemVulnerability: {id(keptProblem)},
		ItemDocGap:        {id("doc-overdue-mail-missing", "doc-import-encoding-cp949")},
		ItemImprovement:   {id("load-list-books-slow", keptFolded), nil, nil, id(keptHidden)},
	} {
		x := a.Results.Of(item)
		got := [4][]string{x.FindingIDs, x.FixedFindingIDs, x.WrongFindingIDs, x.HiddenFindingIDs}
		for i := range got {
			slices.Sort(got[i])
			slices.Sort(want[i])
			if !slices.Equal(got[i], want[i]) {
				t.Errorf("%s: %v, want %v", item, got[i], want[i])
			}
		}
	}
	if x := a.Results.Improvement; x.Folded != 1 || x.FindingIDs[len(x.FindingIDs)-1] != "problem_"+keptFolded {
		t.Errorf("the rare one is not folded: %+v", x)
	}
	// A stage counts what it recorded itself.
	for _, st := range a.Stages {
		if want := map[bool]int{true: 1}[st.ID == "code_review"]; st.Counts.Problems != want {
			t.Errorf("%s recorded %d problems", st.ID, st.Counts.Problems)
		}
	}
	// What was repaired works, and a check that names a problem that is left
	// says so of its item.
	levels := map[string]string{}
	for _, c := range a.Checklist {
		levels[c.ID] = c.Level
	}
	if levels["return-loan"] != LevelWorks || levels["create-loan"] != LevelBroken || levels["delete-book"] != LevelBroken {
		t.Errorf("%v", levels)
	}
	fixed := "problem_" + foundFixed
	if slices.Contains(r.Summary.Priorities, fixed) || slices.Contains(r.Overview.Opening.Actions, fixed) || r.Summary.Areas.ByReason[RefRecheckFixed] != 1 {
		t.Errorf("a fixed problem is one to check: %+v, %v", r.Summary, r.Overview.Opening.Actions)
	}
}

// TC-1925: the report of a first analysis says nothing of an earlier one. One
// that went on from an analysis without problems says so.
func TestAnAnalysisThatWentOnFromNothing(t *testing.T) {
	s := newStagesRun(t)
	r := s.build(t)
	if body := canonical(t, r); r.Analysis.Earlier != nil || bytes.Contains(body, []byte(`"earlier"`)) || bytes.Contains(body, []byte("fixed_finding_ids")) {
		t.Errorf("a first analysis comes from %+v", r.Analysis.Earlier)
	}
	s = newStagesRun(t)
	s.nth, s.earlier = 1, &stagedoc.Earlier{Earlier: checklist.Earlier{RunID: r.RunID, FinishedAt: r.CreatedAt}}
	if got, want := s.build(t).Analysis.Earlier, (AnalysisEarlier{RunID: r.RunID, FinishedAt: r.CreatedAt, New: 11}); got == nil || *got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// TC-1926: what one analysis leaves the next leaves again: when and where a
// problem was found, what it is known by, that a person put it aside, how often
// it happens, its verdict with the places it names and the commands that show
// it are the same after a third analysis, however often it is gone on with.
func TestProblemsGoOnFromReportToReport(t *testing.T) {
	first := newStagesRun(t).build(t)
	s := continuedRun(t, first)
	hidden := []string{keptHidden}
	second := s.build(t)
	given := map[string]checklist.Problem{}
	for _, p := range s.earlier.Problems {
		given[carriedID(p.Problem)] = p.Problem
	}
	left := goOn(t, second, hidden, nil)
	leaves := map[string]checklist.Problem{}
	for _, p := range left.Problems {
		leaves[carriedID(p.Problem)] = p.Problem
	}
	for _, id := range []string{foundFixed, foundWrong} {
		if p, there := leaves[id]; there {
			t.Errorf("%s goes on: %s", id, indent(t, p))
		}
	}
	for id, before := range given {
		p, there := leaves[id]
		if !there {
			continue // the two above
		}
		if p.FoundRunID != first.RunID || p.FoundAt != first.CreatedAt || p.Fingerprint != before.Fingerprint || !bytes.Equal(p.FingerprintBasis, before.FingerprintBasis) || p.Hidden != before.Hidden || p.Stage != before.Stage {
			t.Errorf("%s: %s\nwas %s", id, indent(t, p), indent(t, before))
		}
		if id != confirmedMoved && id != confirmedNoPlace && !reflect.DeepEqual(p, before) {
			t.Errorf("%s was not argued again:\n%s\nwas\n%s", id, indent(t, p), indent(t, before))
		}
	}
	if len(leaves) != 10 || leaves[newProblem].FoundRunID != second.RunID {
		t.Errorf("%d go on, the new one from %s", len(leaves), leaves[newProblem].FoundRunID)
	}
	var moved checklist.Problem
	if err := json.Unmarshal([]byte(`{"stage": "code_review", "commands": ["C51"],
		"entry": {"id": "review-create-loan-double-lend", "result_item": "error", "severity": "high", "title": "같은 책이 두 회원에게 동시에 대여된다",
			"condition": "두 회원이 같은 책을 거의 동시에 빌릴 때", "impact": "한 회원은 빌렸다고 안내받고도 책을 받지 못한다", "locations": ["app/loans.py:38-53"],
			"fix": "빌리는 UPDATE에 대여 중이 아니라는 조건을 넣고 바뀐 줄 수를 확인한다", "occurs": "sometimes", "checklist_id": "create-loan", "promise_id": "lend-book"},
		"verdict": {"verdict": "reproduced", "reason": "새 책 하나를 스무 명이 함께 빌리니 201이 셋 나왔다", "locations": ["app/loans.py:38-53"], "occurs": "sometimes",
			"broken_promise": "회원이 책을 빌리고 돌려준다(README.md:20)", "user_harm": "빌렸다고 안내받은 회원이 책을 받지 못한다"}}`), &moved); err != nil {
		t.Fatal(err)
	}
	moved.EvidenceRunID, moved.FoundRunID, moved.FoundAt = second.RunID, first.RunID, first.CreatedAt
	moved.Fingerprint, moved.FingerprintBasis = given[confirmedMoved].Fingerprint, given[confirmedMoved].FingerprintBasis
	if got := leaves[confirmedMoved]; !reflect.DeepEqual(got, moved) {
		t.Errorf("argued again:\n%s\nwant\n%s", indent(t, got), indent(t, moved))
	}

	// A third and a fourth analysis of the same code argue none of them again.
	for nth, last := 2, second; nth < 4; nth++ {
		s := newStagesRun(t)
		s.nth, s.earlier, s.reviews = nth, goOn(t, last, hidden, nil), continuedRun(t, first).reviews
		for stage := range s.parts {
			if s.parts[stage]["problems"] != nil {
				s.set(stage, "problems", []any{})
			}
		}
		s.set("recheck", "verdicts", []any{})
		s.set("summary", "priorities", []any{})
		r := s.build(t)
		again := goOn(t, r, hidden, nil)
		if !reflect.DeepEqual(again.Problems, left.Problems) {
			t.Fatalf("analysis %d leaves\n%s\nwant\n%s", nth+1, indent(t, again.Problems), indent(t, left.Problems))
		}
		if x := r.finding(t, "problem_"+confirmedMoved).Problem.Earlier; x.State != EarlierKept || x.EvidenceRunID != second.RunID || !slices.Equal(x.Commands, []string{"C51"}) || x.FoundRunID != first.RunID {
			t.Errorf("analysis %d: %+v", nth+1, x)
		}
		if got, want := *r.Analysis.Earlier, (AnalysisEarlier{RunID: last.RunID, FinishedAt: last.CreatedAt, Kept: 8, NotChecked: 1}); got != want {
			t.Errorf("analysis %d: %+v, want %+v", nth+1, got, want)
		}
		last = r
	}
}

// TC-1925: a problem of files that are gone keeps what it is known by and says
// where it was. Argued again it stands where the recheck found it, and the next
// analysis is told no more of the old places.
func TestAProblemWhoseFilesAreGone(t *testing.T) {
	first := newStagesRun(t).build(t)
	run := func(verdicts ...any) (*stagesRun, Report) {
		s := newStagesRun(t)
		s.nth, s.earlier = 1, goOn(t, first, nil, nil)
		_, p := s.carried(t, confirmedMoved)
		delete(p.Entry, "locations")
		delete(p.Verdict, "locations")
		p.State, p.Gone = stagedoc.ProblemGone, []string{"app/loans.py:31-46", "app/db.py:30"}
		s.set("code_review", "problems", []any{})
		s.set("recheck", "verdicts", verdicts)
		return s, s.build(t)
	}
	_, r := run()
	f := r.finding(t, "problem_"+confirmedMoved)
	if x := f.Problem.Earlier; x.State != EarlierNotChecked || !x.Changed || !slices.Equal(x.Gone, []string{"app/loans.py:31-46", "app/db.py:30"}) || len(f.Locations) != 0 || !slices.Equal(f.FingerprintBasis.Paths, []string{"app/loans.py"}) {
		t.Errorf("%+v at %v, known by %+v", x, f.Locations, f.FingerprintBasis)
	}
	if next := goOn(t, r, nil, nil); !slices.Equal(guide.Entry(next.Problems[slices.IndexFunc(next.Problems, func(p stagedoc.Problem) bool { return carriedID(p.Problem) == confirmedMoved })].Entry).Strs("locations"), []string{"app/loans.py:31-46", "app/db.py:30"}) {
		t.Errorf("%s", indent(t, next))
	}

	_, r = run(map[string]any{"problem_id": confirmedMoved, "verdict": "confirmed_by_code", "reason": "빌리는 함수가 app/lending.py로 옮겨 갔고 막는 조건은 그대로 없다", "locations": []any{"app/lending.py:12-27"}, "occurs": "sometimes", "broken_promise": "", "user_harm": "책을 받지 못한다"})
	f = r.finding(t, "problem_"+confirmedMoved)
	if x := f.Problem.Earlier; x.State != EarlierConfirmed || x.Changed || x.Gone != nil || len(f.Locations) != 1 || f.Locations[0].Path != "app/lending.py" || f.Fingerprint != first.finding(t, f.ID).Fingerprint {
		t.Errorf("%+v at %v", x, f.Locations)
	}
}

// TC-1925: a problem whose code changed says so until an analysis sees it is
// there, for the next one to argue it again: a verdict that settles nothing, or
// that it is not of this source, is no such sight.
func TestChangedCodeIsToldUntilTheProblemIsSeen(t *testing.T) {
	first := newStagesRun(t).build(t)
	for verdict, told := range map[string]bool{"": true, VerdictUnconfirmed: true, VerdictWrong: true, VerdictFixed: true, VerdictReproduced: false, VerdictByCode: false} {
		s := newStagesRun(t)
		s.nth, s.earlier = 1, goOn(t, first, nil, map[string]string{confirmedMoved: stagedoc.ProblemChanged})
		_, p := s.carried(t, confirmedMoved)
		p.Gone = []string{"app/db.py:30"}
		s.set("code_review", "problems", []any{})
		verdicts := []any{}
		if verdict != "" {
			verdicts = append(verdicts, map[string]any{"problem_id": confirmedMoved, "verdict": verdict, "reason": "다시 빌려 보았다", "evidence": []any{"C51"}, "locations": []any{"app/loans.py:31-46"}, "occurs": "sometimes", "broken_promise": "", "user_harm": "책을 받지 못한다"})
		}
		s.set("recheck", "verdicts", verdicts)
		x := s.build(t).finding(t, "problem_"+confirmedMoved).Problem
		if x.Earlier.Changed != told || slices.Equal(x.Earlier.Gone, p.Gone) != told || cmp.Or(verdict, VerdictReproduced) != x.Verdict {
			t.Errorf("%q: %s, %+v", verdict, x.Verdict, x.Earlier)
		}
	}
}

// TC-1927: a problem a person put aside stays aside in the report of the next
// analysis, and one they took note of stays noted, also when its identity is
// weak or another problem has the same: it is the problem they judged. A
// judgement taken back, run out or of other folders does not hold.
func TestJudgementsOfProblemsThatWentOn(t *testing.T) {
	first := newStagesRun(t).build(t)
	const weak = confirmedNoPlace
	fp := first.finding(t, "problem_"+weak).Fingerprint
	if !WeakIdentity(first.finding(t, "problem_"+weak).FingerprintBasis) {
		t.Fatal("the identity is not weak")
	}
	past, elsewhere := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "docs"
	for name, tc := range map[string]struct {
		hidden bool
		review ReviewFact
		want   string
	}{
		"put aside":                          {true, ReviewFact{Disposition: "false_positive"}, "false_positive"},
		"put aside on another finding":       {true, ReviewFact{Disposition: "false_positive", FindingID: "problem_other"}, "false_positive"},
		"put aside while the analysis ran":   {false, ReviewFact{Disposition: "suppressed", FindingID: "problem_" + weak}, "suppressed"},
		"noted":                              {false, ReviewFact{Disposition: "acknowledged", FindingID: "problem_" + weak}, "acknowledged"},
		"noted on another finding":           {false, ReviewFact{Disposition: "acknowledged", FindingID: "problem_other"}, "open"},
		"taken back while the analysis ran":  {true, ReviewFact{Disposition: "open", FindingID: "problem_" + weak}, "open"},
		"run out while the analysis ran":     {true, ReviewFact{Disposition: "accepted_risk", FindingID: "problem_" + weak, ExpiresAt: &past}, "open"},
		"of a folder the problem is not in":  {true, ReviewFact{Disposition: "accepted_risk", FindingID: "problem_" + weak, PathPrefix: &elsewhere}, "open"},
		"of a problem with another identity": {false, ReviewFact{Disposition: "accepted_risk", FindingID: "problem_" + weak, Fingerprint: "fp2:" + strings.Repeat("0", 64)}, "open"},
	} {
		s := newStagesRun(t)
		for stage := range s.parts {
			if s.parts[stage]["problems"] != nil {
				s.set(stage, "problems", []any{})
			}
		}
		s.set("recheck", "verdicts", []any{})
		var hidden []string
		if tc.hidden {
			hidden = []string{weak}
		}
		tc.review.Version, tc.review.Fingerprint = 7, cmp.Or(tc.review.Fingerprint, fp)
		s.nth, s.earlier, s.reviews = 1, goOn(t, first, hidden, nil), []ReviewFact{tc.review}
		f := s.build(t).finding(t, "problem_"+weak)
		if f.Disposition != tc.want || (f.DispositionVersion != nil) != (tc.want != "open") {
			t.Errorf("%s: %s %v, want %s", name, f.Disposition, f.DispositionVersion, tc.want)
		}
	}
	// A problem this analysis found itself is judged by its identity alone.
	s := newStagesRun(t)
	s.reviews = []ReviewFact{{Fingerprint: fp, Version: 1, Disposition: "false_positive", FindingID: "problem_" + weak}}
	if f := s.build(t).finding(t, "problem_"+weak); f.Disposition != "open" {
		t.Errorf("a new problem with a weak identity is %s", f.Disposition)
	}
}

// TC-1925: a problem the report could not show does not go on, and is counted
// with those the last analysis had no room for; the others and the stage's own
// record stay.
func TestProblemsThatCannotGoOn(t *testing.T) {
	first := newStagesRun(t).build(t)
	for name, spoil := range map[string]func(p *stagedoc.Problem){
		"an id that is none":               func(p *stagedoc.Problem) { p.Entry["id"] = "Delete Book" },
		"an unknown item":                  func(p *stagedoc.Problem) { p.Entry["result_item"] = "bug" },
		"an unknown severity":              func(p *stagedoc.Problem) { p.Entry["severity"] = "urgent" },
		"an unknown frequency":             func(p *stagedoc.Problem) { p.Entry["occurs"] = "daily" },
		"an unknown checklist item":        func(p *stagedoc.Problem) { p.Entry["checklist_id"] = "책 지우기" },
		"a stage without problems":         func(p *stagedoc.Problem) { p.Stage = "documents" },
		"a file not in the source":         func(p *stagedoc.Problem) { p.Entry["locations"] = []any{"tests/test_guide_books.py:3"} },
		"a verdict's place without a line": func(p *stagedoc.Problem) { p.Verdict["locations"] = []any{"app/books.py"} },
		"no identity of ours":              func(p *stagedoc.Problem) { p.Fingerprint = "fp1:" + strings.Repeat("0", 64) },
		"a basis of nothing":               func(p *stagedoc.Problem) { p.FingerprintBasis = json.RawMessage(`{"scheme":"fp2"}`) },
		"a time that is none":              func(p *stagedoc.Problem) { p.FoundAt = "yesterday" },
		"an id a stage took":               func(p *stagedoc.Problem) { p.Entry["id"] = newProblem },
	} {
		s := continuedRun(t, first)
		s.earlier.MoreProblems = 4
		_, p := s.carried(t, keptProblem)
		p.Entry, p.Verdict = maps.Clone(p.Entry), maps.Clone(p.Verdict)
		spoil(p)
		s.set("summary", "priorities", []any{})
		r := s.build(t)
		if !r.Analysis.Stages[0].Recorded || !slices.Contains(r.Limitations, LimEarlierProblemsLeftOut+":5") {
			t.Errorf("%s: recorded %v, %v", name, r.Analysis.Stages[0].Recorded, r.Limitations)
		}
		if slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.ID == "problem_"+keptProblem }) || r.Analysis.Earlier.Kept != 4 {
			t.Errorf("%s goes on: %+v", name, r.Analysis.Earlier)
		}
	}
	if r := continuedRun(t, first).build(t); slices.ContainsFunc(r.Limitations, func(l string) bool { return strings.HasPrefix(l, LimEarlierProblemsLeftOut) }) {
		t.Errorf("nothing was left out: %v", r.Limitations)
	}
}

// TC-1928: the example of an analysis that went on from the one of
// report-stages.json is what the builder writes. CODEYE_UPDATE_EXAMPLES=1
// rewrites it.
func TestContinuedStagesExample(t *testing.T) {
	got, err := Marshal(continuedRun(t, newStagesRun(t).build(t)).build(t))
	if err != nil {
		t.Fatal(err)
	}
	const name = "../../examples/report-stages-continued.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(name, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what the builder writes; rerun with CODEYE_UPDATE_EXAMPLES=1", name)
	}
	if _, err := Unmarshal(want); err != nil {
		t.Fatal(err)
	}
}

// TC-1928: a report that says two things of a problem that went on is refused.
func TestCarriedProblemsAreChecked(t *testing.T) {
	first := newStagesRun(t).build(t)
	r := continuedRun(t, first).build(t)
	problem := func(r *Report, id string) *FindingProblem {
		for i := range r.Findings {
			if r.Findings[i].ID == "problem_"+id {
				p := *r.Findings[i].Problem
				if p.Earlier != nil {
					e := *p.Earlier
					p.Earlier = &e
				}
				r.Findings[i].Problem = &p
				return &p
			}
		}
		t.Fatalf("no problem %s", id)
		return nil
	}
	for name, spoil := range map[string]func(r *Report){
		"an unknown state":                              func(r *Report) { problem(r, keptFolded).Earlier.State = "same" },
		"kept without the analysis it was found by":     func(r *Report) { problem(r, keptProblem).Earlier.FoundRunID = "" },
		"kept without when it was found":                func(r *Report) { problem(r, keptProblem).Earlier.FoundAt = "" },
		"kept without the analysis its evidence is of":  func(r *Report) { problem(r, keptProblem).Earlier.EvidenceRunID = "" },
		"no list of commands":                           func(r *Report) { problem(r, keptFolded).Earlier.Commands = nil },
		"a command that is none":                        func(r *Report) { problem(r, keptProblem).Earlier.Commands = []string{"51"} },
		"kept with a command of this analysis":          func(r *Report) { problem(r, keptProblem).Commands = []string{"C49"} },
		"kept and reproduced by no command":             func(r *Report) { problem(r, keptProblem).Earlier.Commands = []string{} },
		"argued again and reproduced by an old command": func(r *Report) { r.dropExecutions("problem_" + confirmedMoved) },
		"fixed with another state":                      func(r *Report) { problem(r, foundFixed).Earlier.State = EarlierConfirmed },
		"kept and fixed":                                func(r *Report) { problem(r, keptFolded).Earlier.State = EarlierFixed },
		"fixed and found by this analysis":              func(r *Report) { problem(r, foundFixed).Earlier = nil },
		"a fixed one among the wrong ones": func(r *Report) {
			x := &r.Analysis.Results.Error
			x.WrongFindingIDs, x.FixedFindingIDs = append(x.FixedFindingIDs, x.WrongFindingIDs...), nil
		},
		"a fixed one among the listed ones": func(r *Report) {
			x := &r.Analysis.Results.Error
			x.FindingIDs, x.FixedFindingIDs = append(slices.Clone(x.FixedFindingIDs), x.FindingIDs...), nil
			x.Count++
		},
		"a wrong one among the fixed ones": func(r *Report) {
			x := &r.Analysis.Results.Error
			x.FixedFindingIDs, x.WrongFindingIDs = append(slices.Clone(x.FixedFindingIDs), x.WrongFindingIDs...), []string{}
		},
		"a fixed one on the default list":                func(r *Report) { r.findingAt("problem_" + foundFixed).Reference = "" },
		"a fixed one with the reason of the wrong ones":  func(r *Report) { r.findingAt("problem_" + foundFixed).Reference = RefRecheckRefuted },
		"no analysis it went on from":                    func(r *Report) { r.Analysis.Earlier = nil },
		"an analysis it went on from without a name":     func(r *Report) { r.earlier().RunID = "" },
		"an analysis it went on from without its end":    func(r *Report) { r.earlier().FinishedAt = "" },
		"one more new problem":                           func(r *Report) { r.earlier().New++ },
		"a kept one counted as argued":                   func(r *Report) { e := r.earlier(); e.Kept--; e.Confirmed++ },
		"no fixed one":                                   func(r *Report) { r.earlier().Fixed = 0 },
		"one nobody reached counted as kept":             func(r *Report) { e := r.earlier(); e.NotChecked--; e.Kept++ },
		"the last analysis is this one":                  func(r *Report) { r.earlier().RunID = r.RunID },
		"a builder before the problems went on":          func(r *Report) { r.Builder.Version = "43" },
		"changed code although it was seen to be there":  func(r *Report) { problem(r, confirmedMoved).Earlier.Changed = true },
		"files that are gone although it was seen again": func(r *Report) { problem(r, confirmedMoved).Earlier.Gone = []string{"app/loans.py:31"} },
	} {
		x := r
		x.Findings = slices.Clone(r.Findings)
		a := *r.Analysis
		x.Analysis = &a
		spoil(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
}

func (r *Report) findingAt(id string) *Finding {
	return &r.Findings[slices.IndexFunc(r.Findings, func(f Finding) bool { return f.ID == id })]
}

// earlier is the report's own copy of what it says of the last analysis.
func (r *Report) earlier() *AnalysisEarlier {
	e := *r.Analysis.Earlier
	r.Analysis.Earlier = &e
	return &e
}

// dropExecutions takes the commands out of a finding's evidence.
func (r *Report) dropExecutions(id string) {
	f := r.findingAt(id)
	gone := func(e Evidence) bool { return e.Kind == "execution" }
	c := f.Conditions[0]
	c.EvidenceIDs = slices.DeleteFunc(slices.Clone(c.EvidenceIDs), func(id string) bool {
		return slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.ID == id && gone(e) })
	})
	f.Evidence, f.Conditions = slices.DeleteFunc(slices.Clone(f.Evidence), gone), []Condition{c}
}

// TC-1928: the code-free export keeps where a problem comes from and leaves out
// what a model wrote of it, without touching the report it is made of.
func TestCarriedProblemsWithoutCode(t *testing.T) {
	r := continuedRun(t, newStagesRun(t).build(t)).build(t)
	body := canonical(t, r)
	free := Project(r, false)
	if _, err := MarshalStored(free); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(free.Analysis.Earlier, r.Analysis.Earlier) {
		t.Errorf("%+v", free.Analysis.Earlier)
	}
	for _, id := range []string{keptProblem, foundFixed, confirmedMoved, notReached} {
		a, b := free.finding(t, "problem_"+id), r.finding(t, "problem_"+id)
		if !reflect.DeepEqual(a.Problem.Earlier, b.Problem.Earlier) || a.Problem.VerdictReason == b.Problem.VerdictReason || a.Title == b.Title {
			t.Errorf("%s: %s", id, indent(t, a))
		}
		for _, e := range a.Evidence {
			if e.JSONPointer != nil && e.Description != textEarlierRecord && e.CommandID == "" {
				t.Errorf("%s: %q", id, e.Description)
			}
		}
		a.Problem.Earlier.Commands = append(a.Problem.Earlier.Commands[:0], "C99")
	}
	if !bytes.Equal(body, canonical(t, r)) {
		t.Error("the export changed the report")
	}
}

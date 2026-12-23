package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// TC-1890: what a stored report leaves for the next analysis is what kept its
// build stage from going on, the checks nobody could make with why, and the
// documents with their promises.
func TestWhatAReportLeavesForTheNextAnalysis(t *testing.T) {
	s := newStagesRun(t)
	s.parts["build"]["status"], s.parts["build"]["reason"], s.parts["build"]["unblock"] = "partial", "메일 서버를 띄우지 못했다", "메일 서버의 주소를 준다"
	s.set("build", "blockers", []any{
		map[string]any{"id": "mail-server", "title": "메일 서버", "reason": "받을 수 있는 이미지가 없다", "unblock": "메일 서버의 주소를 준다", "evidence": []any{"C1"}},
		map[string]any{"id": "old-python", "title": "Python 3.8", "reason": "설치된 판이 없다", "unblock": "Python 3.8을 설치한다"},
	})
	s.set("test", "suites", []any{
		map[string]any{"command_id": "C7", "name": "pytest 전체", "result": "could_not_run", "note": "pytest가 없었다"},
		map[string]any{"command_id": "C31", "name": "pytest 전체", "result": "pass", "passed": 14, "failed": 0, "skipped": 1},
		map[string]any{"command_id": "C34", "name": "메일 테스트", "result": "could_not_run", "note": "메일 서버가 없다"},
	})
	security := s.list("code_review", "checks")[1].(map[string]any)
	security["result"], security["note"] = "not_tried", "세션을 만드는 라이브러리의 소스가 없다"
	delete(security, "files")
	mail := s.entry(t, "conformance", "checks", "promise_id", "overdue-mail")
	for k := range mail {
		delete(mail, k)
	}
	mail["promise_id"], mail["result"], mail["note"] = "overdue-mail", "not_tried", "메일 서버가 없다"
	// The items the app was not used for have no record of their own.
	var tried []any
	for _, e := range s.list("app", "checks") {
		if e.(map[string]any)["checklist_id"] != "delete-book" {
			tried = append(tried, e)
		}
	}
	s.set("app", "checks", tried)
	together := s.list("load", "concurrent_checks")[0].(map[string]any)
	for _, k := range []string{"expected", "actual", "evidence"} {
		delete(together, k)
	}
	together["result"], together["note"] = "not_tried", "회원 스무 명을 만들 방법이 없다"
	r := s.build(t)

	want := checklist.Earlier{RunID: r.RunID, FinishedAt: r.CreatedAt,
		Blockers: []checklist.Blocker{{ID: "mail-server", Title: "메일 서버", Reason: "받을 수 있는 이미지가 없다", Unblock: "메일 서버의 주소를 준다"},
			{ID: "old-python", Title: "Python 3.8", Reason: "설치된 판이 없다", Unblock: "Python 3.8을 설치한다"}},
		NotTried: []checklist.NotTried{
			{Stage: "test", Reason: "있던 테스트가 없고, 시간이 모자라 새로 쓰지 못했다", Checks: []checklist.Untried{{ID: "import-books", Name: "reading-room import"}}},
			{Stage: "test", Reason: "메일 서버가 없다", Checks: []checklist.Untried{{Name: "메일 테스트"}}},
			{Stage: "code_review", Reason: "세션을 만드는 라이브러리의 소스가 없다", Checks: []checklist.Untried{{ID: "login", Name: "로그인"}}},
			{Stage: "conformance", Reason: "메일 서버가 없다", Checks: []checklist.Untried{{ID: "overdue-mail", Name: "반납일이 지나면 회원에게 메일을 보낸다"}}},
			{Stage: "app", Reason: "시간이 모자라 빈 CSV 파일을 넣어 보지 못했다", Checks: []checklist.Untried{{ID: "delete-book", Name: "DELETE /books/{id} 책 지우기"}}},
			{Stage: "app", Reason: "시간이 모자라 빈 파일을 넣어 보지 못했다", Checks: []checklist.Untried{{ID: "import-books", Name: "reading-room import"}}},
			{Stage: "load", Reason: "회원 스무 명을 만들 방법이 없다", Checks: []checklist.Untried{{ID: "create-loan", Name: "회원 스무 명이 서로 다른 책을 함께 빌림"}}},
		},
		Documents: &checklist.Documents{Status: "done",
			Files: []checklist.Document{{Path: "README.md", Result: "read", Note: "설치, 실행, 기능, 설정"}, {Path: "notes/PLAN.md", Result: "skipped", Note: "앞으로 만들 기능의 계획이다"}},
			Promises: []checklist.Promise{
				{ID: "install-steps", Kind: "setup", Text: "pip install -e '.[dev]' 뒤 uvicorn app.main:app으로 실행한다", Location: "README.md:12-15"},
				{ID: "lend-book", Kind: "feature", Text: "회원이 책을 빌리고 돌려준다", Location: "README.md:20"},
				{ID: "loan-limit", Kind: "limit", Text: "한 회원은 책을 최대 다섯 권 빌린다", Location: "README.md:21"},
				{ID: "overdue-mail", Kind: "feature", Text: "반납일이 지나면 회원에게 메일을 보낸다", Location: "README.md:23"},
				{ID: "import-encoding", Kind: "interface", Text: "import 명령은 UTF-8과 CP949 CSV를 읽는다", Location: "README.md:31"},
				{ID: "admin-delete", Kind: "limit", Text: "책은 관리자만 지울 수 있다", Location: "README.md:25"},
				{ID: "data-path-setting", Kind: "setting", Text: "READING_ROOM_DB로 DB 파일의 위치를 정한다", Location: "README.md:40"},
			}}}
	// The builder before this one stored the same fields.
	for _, builder := range []string{BuilderVersion, "43"} {
		r.Builder.Version = builder
		got, err := EarlierAnalysis(canonical(t, r), nobodyHid)
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			got.Problems = nil // TestTheProblemsAReportLeaves
		}
		if got == nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("builder %s:\n%s\nwant\n%s", builder, indent(t, got), indent(t, want))
		}
	}
	// The time the run ended is in the report of a run that says so.
	r.Project.FinishedAt = "2026-12-22T02:30:00Z"
	if got, err := EarlierAnalysis(canonical(t, r), nobodyHid); err != nil || got.FinishedAt != r.Project.FinishedAt {
		t.Errorf("%+v, %v", got, err)
	}
}

func nobodyHid(Finding, int) bool { return false }

// left are the problems a report leaves, by id, and their ids in order.
func left(t *testing.T, r Report, hidden func(Finding, int) bool) (map[string]checklist.Problem, []string, *checklist.Earlier) {
	t.Helper()
	got, err := EarlierAnalysis(canonical(t, r), hidden)
	if err != nil || got == nil {
		t.Fatalf("%+v, %v", got, err)
	}
	by, ids := map[string]checklist.Problem{}, []string{}
	for _, p := range got.Problems {
		id := p.Entry["id"].(string)
		by[id], ids = p, append(ids, id)
	}
	return by, ids, got
}

func problemFinding(t *testing.T, r Report, id string) *Finding {
	t.Helper()
	for i := range r.Findings {
		if p := r.Findings[i].Problem; p != nil && p.ID == id {
			return &r.Findings[i]
		}
	}
	t.Fatalf("no problem %s", id)
	return nil
}

// TC-1916: the problems of a stored report that still stand go on as their
// stage and the recheck recorded them, the most severe first: before the
// recheck moved them, with the commands that show them and what they are known
// by. One the recheck found wrong does not. A report of builder 43 says nothing
// of how often they happen and has no verdict on what can be improved.
func TestTheProblemsAReportLeaves(t *testing.T) {
	var before Report
	if err := json.Unmarshal(storedBody(t, filepath.Join("testdata", "builder43", "report-stages.json.gz")), &before); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Report{newStagesRun(t).build(t), before} {
		builder := r.Builder.Version
		by, ids, whole := left(t, r, nobodyHid)
		if want := []string{
			// The recheck made the one of the narrow window a severe one.
			"review-delete-book-any-member", "review-create-loan-double-lend", "static-return-loan-undefined-name", "app-list-books-narrow-title-hidden",
			"doc-overdue-mail-missing", "doc-import-encoding-cp949", "review-import-books-partial-save", "test-create-loan-limit",
			// It moved the one of the page number to what can be improved.
			"review-list-books-page-over-end", "load-list-books-slow", "test-import-books-untested",
		}; !slices.Equal(ids, want) || whole.MoreProblems != 0 {
			t.Fatalf("builder %s: %d more than\n%s\nwant\n%s", builder, whole.MoreProblems, strings.Join(ids, "\n"), strings.Join(want, "\n"))
		}
		for id, want := range map[string]string{
			// The recheck looked at one more place than the stage named.
			"review-create-loan-double-lend": `{"stage": "code_review", "commands": ["C54"],
				"entry": {"id": "review-create-loan-double-lend", "result_item": "error", "severity": "high", "title": "같은 책이 두 회원에게 동시에 대여된다",
					"condition": "두 회원이 같은 책을 거의 동시에 빌릴 때", "impact": "한 회원은 빌렸다고 안내받고도 책을 받지 못한다", "locations": ["app/loans.py:31-46"],
					"fix": "빌리는 UPDATE에 대여 중이 아니라는 조건을 넣고 바뀐 줄 수를 확인한다", "occurs": "sometimes", "checklist_id": "create-loan", "promise_id": "lend-book"},
				"verdict": {"verdict": "reproduced", "reason": "새 책 하나를 스무 명이 함께 빌리니 201이 둘 나왔다. 읽는 곳과 저장하는 곳이 다른 트랜잭션이고 DB에도 막는 제약이 없다",
					"locations": ["app/loans.py:31-46", "app/db.py:30"], "occurs": "sometimes", "broken_promise": "회원이 책을 빌리고 돌려준다(README.md:20)", "user_harm": "빌렸다고 안내받은 회원이 책을 받지 못한다"}}`,
			// The recheck gave it another severity, and it has no place in the code.
			"app-list-books-narrow-title-hidden": `{"stage": "app", "commands": ["C35", "C55"],
				"entry": {"id": "app-list-books-narrow-title-hidden", "result_item": "error", "severity": "medium", "title": "휴대전화 너비에서 책 제목이 보이지 않는다",
					"condition": "너비 390의 창에서 책 목록을 열 때", "impact": "어느 책을 빌리는지 알 수 없다", "fix": "좁은 창에서는 단추를 제목 아래로 내린다", "occurs": "usual", "checklist_id": "list-books"},
				"verdict": {"verdict": "reproduced", "severity": "high", "occurs": "usual", "reason": "너비 390과 360에서 다시 열어 보니 모두 제목이 단추에 가렸다", "broken_promise": "", "user_harm": "휴대전화로는 책을 골라 빌릴 수 없다"}}`,
			// The recheck moved it to what can be improved.
			"review-list-books-page-over-end": `{"stage": "code_review", "commands": [],
				"entry": {"id": "review-list-books-page-over-end", "result_item": "error", "severity": "low", "title": "마지막 쪽을 넘긴 번호에도 빈 목록이 나온다",
					"condition": "목록 주소의 page에 마지막보다 큰 수를 넣을 때", "impact": "없는 쪽인데 오류로 보이지 않는다", "locations": ["app/books.py:18"], "fix": "없는 쪽 번호에는 404로 답한다", "occurs": "rare", "checklist_id": "list-books"},
				"verdict": {"verdict": "confirmed_by_code", "occurs": "rare", "reason": "쪽 번호의 위쪽 한계를 보는 곳이 없다", "broken_promise": "", "user_harm": ""}}`,
			"review-import-books-partial-save": `{"stage": "code_review", "commands": [],
				"entry": {"id": "review-import-books-partial-save", "result_item": "error", "severity": "medium", "title": "CSV의 가운데 줄이 틀리면 앞의 책만 들어간다",
					"condition": "줄 하나의 권수가 숫자가 아닐 때", "impact": "다시 넣으면 앞의 책이 두 번 들어간다", "locations": ["app/cli.py:34-52"], "fix": "파일 전체를 한 트랜잭션으로 넣는다", "occurs": "sometimes", "checklist_id": "import-books"},
				"verdict": {"verdict": "unconfirmed", "occurs": "sometimes", "reason": "트랜잭션을 여는 곳이 두 군데라 코드로 정하지 못했고, 시간이 모자라 실행해 보지 못했다", "broken_promise": "", "user_harm": ""}}`,
			// Builder 43 did not have it argued.
			"load-list-books-slow": `{"stage": "load", "commands": ["C40", "C41", "C42"],
				"verdict": {"verdict": "confirmed_by_code", "occurs": "sometimes", "reason": "목록을 만들 때 책마다 대여 상태를 따로 읽고, 한 번에 읽거나 저장해 두는 곳이 없다",
					"locations": ["app/books.py:20-28"], "broken_promise": "", "user_harm": "여러 사람이 함께 열면 목록을 오래 기다린다"},
				"entry": {"id": "load-list-books-slow", "result_item": "improvement", "severity": "low", "title": "책 목록이 동시 요청에서 느려진다", "condition": "여러 사람이 함께 목록을 열 때",
					"impact": "목록이 열리기까지 오래 기다린다", "locations": ["app/books.py:20-28"], "fix": "책마다 대여 상태를 따로 읽지 말고 한 번에 읽는다", "occurs": "sometimes", "checklist_id": "list-books"}}`,
		} {
			f, p := problemFinding(t, r, id), checklist.Problem{}
			if err := json.Unmarshal([]byte(want), &p); err != nil {
				t.Fatal(err)
			}
			if builder == "43" {
				delete(p.Entry, "occurs")
				if delete(p.Verdict, "occurs"); id == "load-list-books-slow" {
					p.Verdict = nil
				}
			}
			p.EvidenceRunID, p.FoundRunID, p.FoundAt = r.RunID, r.RunID, cmp.Or(r.Project.FinishedAt, r.CreatedAt)
			basis, err := json.Marshal(f.FingerprintBasis)
			if err != nil {
				t.Fatal(err)
			}
			p.Fingerprint, p.FingerprintBasis = f.Fingerprint, basis
			if got := by[id]; !reflect.DeepEqual(got, p) {
				t.Errorf("builder %s:\n%s\nwant\n%s", builder, indent(t, got), indent(t, p))
			}
		}
	}
}

// TC-1916: a problem that was already an earlier analysis's keeps when it was
// found, and the analysis whose commands show it until another argues it again.
// So it does that its code changed, and the places it had in files that are
// gone, until it is seen again. One a person hid goes on marked and behind the
// others; one that is fixed does not go on.
func TestTheProblemsOfAnEarlierAnalysisGoOn(t *testing.T) {
	r := newStagesRun(t).build(t)
	first := func(state string) *ProblemEarlier {
		return &ProblemEarlier{State: state, FoundRunID: "0195f3a0-0000-7000-8000-000000000101", FoundAt: "2026-12-20T03:00:00Z", EvidenceRunID: "0195f3a0-0000-7000-8000-000000000201", Commands: []string{"C7"}}
	}
	for id, state := range map[string]string{"static-return-loan-undefined-name": EarlierKept, "review-create-loan-double-lend": EarlierConfirmed, "app-list-books-narrow-title-hidden": EarlierNotChecked, "test-create-loan-limit": EarlierFixed} {
		problemFinding(t, r, id).Problem.Earlier = first(state)
	}
	problemFinding(t, r, "test-create-loan-limit").Problem.Verdict = VerdictFixed
	// What changed since the problem was last seen, which nobody has argued.
	moved := problemFinding(t, r, "static-return-loan-undefined-name").Problem.Earlier
	moved.Changed, moved.Gone = true, []string{"app/returns.py:3-9", "app/returns.py:40"}
	twin := *problemFinding(t, r, "doc-overdue-mail-missing")
	twin.ID, twin.Problem = "problem_twin", &FindingProblem{ID: "twin", Stage: "conformance", ResultItem: "doc_gap", Occurs: "sometimes", Verdict: "unconfirmed", Commands: []string{}}
	r.Findings = append(r.Findings, twin)
	hid := map[string]int{}
	by, ids, _ := left(t, r, func(f Finding, matches int) bool {
		hid[f.Problem.ID] = matches
		return f.Problem.ID == "review-delete-book-any-member"
	})
	for id, want := range map[string]struct {
		evidence, commands, found string
	}{
		"static-return-loan-undefined-name":  {"0195f3a0-0000-7000-8000-000000000201", "C7", "2026-12-20T03:00:00Z"},
		"app-list-books-narrow-title-hidden": {"0195f3a0-0000-7000-8000-000000000201", "C7", "2026-12-20T03:00:00Z"},
		"review-create-loan-double-lend":     {r.RunID, "C54", "2026-12-20T03:00:00Z"},
		"review-delete-book-any-member":      {r.RunID, "C51", r.CreatedAt},
	} {
		p := by[id]
		if p.EvidenceRunID != want.evidence || strings.Join(p.Commands, " ") != want.commands || p.FoundAt != want.found || (p.FoundRunID == r.RunID) != (want.found == r.CreatedAt) || p.Hidden != (id == "review-delete-book-any-member") {
			t.Errorf("%s: %s", id, indent(t, p))
		}
	}
	if p, kept := by["static-return-loan-undefined-name"], by["app-list-books-narrow-title-hidden"]; !p.Changed || kept.Changed || !slices.Equal(guide.Entry(p.Entry).Strs("locations"), []string{"app/loans.py:88", "app/returns.py:3-9", "app/returns.py:40"}) {
		t.Errorf("%s\n%s", indent(t, p), indent(t, kept))
	}
	if p, there := by["test-create-loan-limit"]; there || ids[len(ids)-1] != "review-delete-book-any-member" {
		t.Errorf("%+v in %v", p, ids)
	}
	// Whether a judgement is of a finding depends on how many share its
	// identity.
	if hid["twin"] != 2 || hid["doc-overdue-mail-missing"] != 2 || hid["review-delete-book-any-member"] != 1 {
		t.Errorf("%v", hid)
	}
	if p := by["twin"]; p.Verdict != nil || p.Entry["occurs"] != "sometimes" {
		t.Errorf("a problem the recheck said nothing of has the verdict %v and happens %v", p.Verdict, p.Entry["occurs"])
	}
}

// TC-1916: one analysis goes on with a hundred problems, the most severe of a
// report; the others are counted.
func TestAReportLeavesAHundredProblems(t *testing.T) {
	r := newStagesRun(t).build(t)
	f := *problemFinding(t, r, "review-create-loan-double-lend")
	r.Findings = nil
	for i := range 130 {
		x, p := f, *f.Problem
		p.ID = fmt.Sprintf("problem-%d", i)
		x.ID, x.Problem, x.Severity = "problem_"+p.ID, &p, []string{"low", "critical", "medium"}[i%3]
		r.Findings = append(r.Findings, x)
	}
	_, ids, whole := left(t, r, nobodyHid)
	if len(ids) != checklist.MaxProblems || whole.MoreProblems != 30 || ids[0] != "problem-1" || ids[43] != "problem-2" || ids[99] != "problem-39" {
		t.Errorf("%d and %d more: %v", len(ids), whole.MoreProblems, ids)
	}
}

func indent(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TC-1890: a report of a part of the project, of a pull request or without
// an analysis leaves nothing, and so does a stage the project has no use for.
// A stage that came to nothing leaves why.
func TestWhatAReportDoesNotLeave(t *testing.T) {
	r := newStagesRun(t).build(t)
	for name, change := range map[string]func(*Report){
		"a part of the project": func(r *Report) { r.Coverage.ScopeMode = "paths" },
		"a pull request":        func(r *Report) { r.PullRequest = &PullRequestSection{} },
		"no analysis":           func(r *Report) { r.Analysis = nil },
	} {
		x := r
		change(&x)
		if got, err := EarlierAnalysis(canonical(t, x), nobodyHid); got != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if got, err := EarlierAnalysis([]byte(`{"analysis":`), nobodyHid); got != nil || err == nil {
		t.Errorf("a broken body: %+v, %v", got, err)
	}

	s := newStagesRun(t)
	stage := func(id, status, reason string) {
		s.parts[id] = map[string]any{"status": status, "reason": reason, "unblock": "준비한다", "checks": []any{}, "problems": []any{}, "measurements": []any{}, "concurrent_checks": []any{}, "restart_checks": []any{}}
	}
	stage("app", "not_applicable", "화면도 API도 없다")
	stage("load", "not_done", "부하를 거는 도구가 없다")
	s.noRecord["documents"] = true
	got, err := EarlierAnalysis(canonical(t, s.build(t)), nobodyHid)
	if err != nil {
		t.Fatal(err)
	}
	if got.Documents != nil || len(got.Blockers) != 0 {
		t.Errorf("%s", indent(t, got))
	}
	var stages []string
	for _, x := range got.NotTried {
		stages = append(stages, fmt.Sprintf("%s %s %d", x.Stage, x.Reason, len(x.Checks)))
	}
	if g := strings.Join(stages, "\n"); g != "test 있던 테스트가 없고, 시간이 모자라 새로 쓰지 못했다 1\nload 부하를 거는 도구가 없다 0" {
		t.Error(g)
	}
}

package report

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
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

	want := checklist.Earlier{RunID: r.RunID, FinishedAt: r.CreatedAt, Problems: []checklist.Problem{},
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
		got, err := EarlierAnalysis(canonical(t, r))
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("builder %s:\n%s\nwant\n%s", builder, indent(t, got), indent(t, want))
		}
	}
	// The time the run ended is in the report of a run that says so.
	r.Project.FinishedAt = "2026-12-22T02:30:00Z"
	if got, err := EarlierAnalysis(canonical(t, r)); err != nil || got.FinishedAt != r.Project.FinishedAt {
		t.Errorf("%+v, %v", got, err)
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
		if got, err := EarlierAnalysis(canonical(t, x)); got != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if got, err := EarlierAnalysis([]byte(`{"analysis":`)); got != nil || err == nil {
		t.Errorf("a broken body: %+v, %v", got, err)
	}

	s := newStagesRun(t)
	stage := func(id, status, reason string) {
		s.parts[id] = map[string]any{"status": status, "reason": reason, "unblock": "준비한다", "checks": []any{}, "problems": []any{}, "measurements": []any{}, "concurrent_checks": []any{}, "restart_checks": []any{}}
	}
	stage("app", "not_applicable", "화면도 API도 없다")
	stage("load", "not_done", "부하를 거는 도구가 없다")
	s.noRecord["documents"] = true
	got, err := EarlierAnalysis(canonical(t, s.build(t)))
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

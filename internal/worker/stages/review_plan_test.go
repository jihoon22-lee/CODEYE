package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func TestReviewTeamTracksExecutableBoundaries(t *testing.T) {
	for _, tc := range []struct {
		units, flows, state int
		want                reviewPlan
	}{
		{1, 1, 0, reviewPlan{1, 2, 2, 1}},
		{2, 4, 1, reviewPlan{2, 3, 3, 2}},
		{1, 9, 3, reviewPlan{1, 3, 4, 2}},
		{6, 17, 5, reviewPlan{3, 4, 5, 3}},
	} {
		env, architecture := map[string][]guide.Entry{}, map[string][]guide.Entry{}
		for i := range tc.units {
			env["components"] = append(env["components"], guide.Entry{"id": fmt.Sprint(i), "kind": "library"})
		}
		for range tc.flows {
			architecture["flows"] = append(architecture["flows"], guide.Entry{})
		}
		for range tc.state {
			architecture["risks"] = append(architecture["risks"], guide.Entry{"kind": "shared_state"})
		}
		in := &guide.Result{Stages: map[string]*guide.StageResult{"environment": {Lists: env}, "structure": {Lists: architecture}}}
		if got := (&attempt{before: in}).planReview(); got != tc.want {
			t.Errorf("plan %+v want %+v", got, tc.want)
		}
		for _, n := range []int{0, 1, 9, 51, 200} {
			items := make([]guide.Entry, n)
			for i := range items {
				items[i] = guide.Entry{"id": fmt.Sprint(i), "location": fmt.Sprintf("f%d.go:4", i%4)}
			}
			in.Stages["checklist"] = &guide.StageResult{Lists: map[string][]guide.Entry{"items": items}}
			jobs := pairedReaders(in, "checklist.items", tc.want.pairs, 6)
			if len(jobs) != min(tc.want.pairs, n)*2 {
				t.Fatal("unneeded or missing assignment")
			}
			counts := map[string]int{}
			for i, j := range jobs {
				if i%2 == 0 && inputHash(j.shares) != inputHash(jobs[i+1].shares) {
					t.Fatal("did not overlap")
				}
				for _, s := range j.shares {
					chunk := s["checklist.items"]
					if len(chunk) == 0 || len(chunk) > 6 {
						t.Fatal("invalid batch")
					}
					for _, v := range chunk {
						counts[v.Str("id")]++
					}
				}
			}
			for i, v := range items {
				if v.Str("id") != fmt.Sprint(i) || counts[v.Str("id")] != 2 {
					t.Fatal("missed subject or modified input")
				}
			}
		}
	}
}

func TestIndependentReviewsRetainLoneEvidenceAndDisagreement(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		switch c.stage {
		case "checklist":
			if strings.Contains(c.texts[0], "약속에서 기능 찾기") {
				c.record("items", object{"id": "save", "kind": "api", "name": "주문 등록", "how_to_check": "등록한다", "location": "app/main.py:2"})
			} else {
				c.record("items", object{"id": "save", "kind": "api", "name": "주문 취소", "how_to_check": "취소한다", "location": "app/main.py:2"})
			}
		case "code_review":
			if slices.Contains(c.tools(), "run") || strings.Contains(c.texts[0], "상대 검토자 고유 근거") {
				t.Error("shared reasoning or unexpected command tool")
			}
			if len(c.share()) != 1 {
				t.Errorf("scope: %v", c.share())
				return c.finish("not_done", "범위", "범위")
			}
			id := c.share()[0]
			row := object{"checklist_id": id, "focus": "errors", "result": "clear", "files": []string{"app/main.py"}, "note": "정상 경로에서는 문제가 없다"}
			if _, refused := c.try("record", object{"list": "checks", "entry": row}); !refused {
				t.Error("read not required")
			}
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			if strings.Contains(c.texts[0], "반례와 예외 경로") && id == "save" {
				e := problem("single", "error", "high", object{"locations": []string{"app/main.py:5"}, "checklist_id": id})
				if _, refused := c.try("record", object{"list": "problems", "entry": e}); !refused {
					t.Error("unread citation")
				}
				e["locations"] = []string{"app/main.py:4"}
				c.record("problems", e)
				row["result"] = "problem"
				row["note"] = "상대 검토자 고유 근거"
				row["problem_ids"] = []string{"single"}
			}
			c.record("checks", row)
		case "recheck":
			usage := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
			for _, note := range []string{"상대 검토자 고유 근거", "정상 경로에서는 문제가 없다"} {
				if strings.Contains(c.texts[0], note) == usage {
					t.Errorf("unexpected exposure of conflicting observation for use-path reader=%t", usage)
				}
			}
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			v := object{"problem_id": "single", "verdict": "confirmed_by_code", "occurs": "usual", "locations": []string{"app/main.py:4"}, "reason": "음수 처리에서 증가한다", "broken_promise": "수량이 늘어나면 안 된다", "user_harm": "잘못된 수량"}
			if usage {
				v["locations"] = []string{"app/main.py:1", "app/main.py:2", "app/main.py:4"}
				c.use("record", supportedUse(v))
			} else {
				c.record("verdicts", v)
			}
		default:
			return analyse(c)
		}
		return c.finish("done", "", "")
	})
	orderProject(r)
	tasks := r.peer()
	for _, id := range []string{"environment", "structure", "checklist", "code_review", "recheck"} {
		r.run(stageTask(id))
	}
	if i := entryIDs(r.parts["checklist"].Lists["items"]); !slices.Equal(i, []string{"save", "save-2"}) {
		t.Fatal(i)
	}
	if len(r.docs["checklist"].Conversations) != 2 || len(r.docs["code_review"].Reviews) != 4 {
		t.Fatal("missing independent inspection")
	}
	if v := r.parts["code_review"]; v.Status != "done" || len(v.Lists["checks"]) != 2 || len(v.Lists["problems"]) != 1 {
		t.Fatalf("%+v", v)
	}
	if last := tasks.work[len(tasks.work)-1]; last.Role != "usage" {
		t.Fatalf("missing independent usage check: %s", last.Role)
	}
	if len(tasks.ended) != len(tasks.work) {
		t.Fatal("unclosed work")
	}
	if v := r.parts["recheck"].Lists["verdicts"]; len(v) != 1 || v[0]["verdict"] != "confirmed_by_code" {
		t.Fatalf("lost lone issue: %+v", v)
	}
}

func TestPromiseReadersRetainEvidenceFromSeparatePaths(t *testing.T) {
	const promise = "저장한 주문과 배송 일정은 다음에 열어도 남는다."
	const display = "배송 화면에 도착 예정일을 표시한다."
	const gap = "배송 일정만 메모리에 남아 새로 열면 사라진다."
	const unknown = "전송한 날짜는 확인했지만 화면의 표시 코드를 읽지 못했다."
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		switch c.stage {
		case "documents":
			c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 2})
			c.record("files", object{"path": "README.md", "result": "read", "note": "보존 범위와 배송 화면"})
			c.use("record", object{"list": "promises", "quote": promise, "entry": object{
				"id": "retention", "kind": "feature", "location": "README.md:1", "text": promise,
			}})
			c.use("record", object{"list": "promises", "quote": display, "entry": object{
				"id": "display", "kind": "feature", "location": "README.md:2", "text": display,
			}})
		case "conformance":
			if !strings.Contains(c.texts[0], "여러 대상에 걸친 약속") || !strings.Contains(c.texts[0], "최종 결과를 알 수 없다면 not_tried") || len(c.share()) != 1 {
				t.Error("missing scope, observation limit or assigned promise")
			}
			if strings.Contains(c.texts[0], gap) {
				t.Error("another reader's conclusion was visible")
			}
			c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 2})
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			if slices.Contains(c.share(), "display") {
				c.record("checks", object{"promise_id": "display", "result": "not_tried", "note": unknown})
				text, refused := c.try("finish", object{"status": "partial", "reason": unknown})
				if !refused || !strings.Contains(text, "같은 promise_id") || !strings.Contains(text, "not_tried를 유지") || strings.Contains(text, "만들어서 해 본다") {
					t.Errorf("incorrect retry advice for a read-only reviewer: %s", text)
				}
				return c.finish("partial", unknown, "배송 화면이 있는 사본을 사용한다.")
			}
			row := object{"promise_id": "retention", "result": "met", "note": "주문을 다시 읽었다", "locations": []string{"app/main.py:1"}}
			if strings.Contains(c.texts[0], "반례와 예외 경로") {
				c.record("problems", problem("schedule", "doc_gap", "medium", object{
					"promise_id": "retention", "condition": "저장 후 다시 열 때", "impact": gap, "fix": "배송 일정도 저장한다",
					"locations": []string{"README.md:1", "app/main.py:2-3"},
				}))
				row["result"], row["note"], row["locations"] = "partial", gap, []string{"app/main.py:2-3"}
				row["problem_ids"] = []string{"schedule"}
			}
			c.record("checks", row)
		default:
			return analyse(c)
		}
		return c.finish("done", "", "")
	})
	r.project(map[string]string{
		"README.md":   promise + "\n" + display + "\n",
		"app/main.py": "orders = db.load_orders()\nschedule = {}\ndef save(day): schedule[day] = True\ndef send(day): return {'date': day}\n",
	})
	r.peer()
	for _, stage := range []string{"environment", "documents", "conformance"} {
		r.run(stageTask(stage))
	}
	part := r.parts["conformance"]
	checks := part.Lists["checks"]
	if len(checks) != 2 || len(r.docs["conformance"].Reviews) != 4 || part.Status != guide.StatusPartial || len(part.Lists["problems"]) != 1 {
		t.Fatalf("expected two promises reviewed twice with one gap: %+v", part)
	}
	if checks[1]["promise_id"] != "display" || checks[1]["result"] != "not_tried" || checks[1]["note"] != unknown {
		t.Fatalf("lost the unknown outcome: %v", checks)
	}
	got := guide.Entry(checks[0])
	if got.Str("result") != "partial" || got.Str("note") != gap || !slices.Equal(got.Strs("problem_ids"), []string{"schedule"}) ||
		!slices.Contains(got.Strs("locations"), "app/main.py:1") || !slices.Contains(got.Strs("locations"), "app/main.py:2-3") {
		t.Fatalf("lost the separate path or the normal control: %v", got)
	}
}

func TestReviewExpectationsFollowOnlyTheAssignedChecks(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		s.Items[0].Origin = checklist.ByUser
		extra := savedItem("edited", "app/main.py:9")
		extra.Edited = true
		s.Items = append(s.Items, extra)
	})
	r := savedRig(t, saved, analyse)
	r.peer()
	a := r.h.attempt(r.job)
	for _, id := range []string{"code_review", "test", "app"} {
		stage := a.guide.Stage(id)
		share := guide.Share{"checklist.items": {{"id": "item-b"}, {"id": "item-a"}}}
		human := a.checklistContext(stage, share)
		if human == stage || !strings.Contains(human.Text, "점검 방법과 기대 결과의 근거") || !strings.HasSuffix(human.Text, "[item-a]") {
			t.Fatalf("%s: missing user origin or included items not assigned", id)
		}
		resumed := a.checklistContext(stage, guide.Share{"checklist.items": {{"id": "edited"}}})
		if !strings.HasSuffix(resumed.Text, "[edited]") || !strings.HasSuffix(human.Text, "[item-a]") {
			t.Errorf("%s: missing edit after resuming or changed earlier text", id)
		}
		auto := *a
		auto.kept = nil
		inferred := auto.checklistContext(stage, share)
		if !strings.HasSuffix(inferred.Text, "[]") || inputHash(inferred.Text) == inputHash(human.Text) {
			t.Errorf("%s: same input for automatic and user checks", id)
		}
		legacy := *a
		legacy.job.Revision = nil
		if legacy.checklistContext(stage, share) != stage {
			t.Errorf("%s: changed existing procedure", id)
		}
	}
	st := a.guide.Stage("conformance")
	if a.checklistContext(st, guide.Share{"documents.promises": {{"id": "item-a"}}}) != st {
		t.Error("a promise with the same id is not a user check")
	}
}

func TestIndependentQuestionsDoNotRevealProposedAnswers(t *testing.T) {
	r := savedRig(t, savedList(func(saved *checklist.Saved) { saved.Items[0].Edited = true }), analyse)
	r.peer()
	a := r.h.attempt(r.job)
	st := a.guide.Stage("code_review")
	a.role = "trace"
	method := "기간을 바꾸고 조회한다.\n기대 결과 · 이전 수량이 보인다."
	entries := []guide.Entry{
		{"id": "item-a", "how_to_check": method},
		{"id": "item-b", "how_to_check": method},
		{"id": "plain", "how_to_check": "기간 변경 후 남은 수량을 대조한다."},
		{"id": "old", "how_to_check": "조회한다. 기대: 2개"},
		{"id": "incomplete", "how_to_check": "조회한다. 기대: "},
		{"id": "ambiguous", "how_to_check": "조회한다. 기대: 2개. 다시 연다. 기대: 3개"},
		{"id": "mixed", "how_to_check": "조회한다. 기대: 2개. 다시 연다.\n기대 결과 · 3개"},
		{"id": "one-line", "how_to_check": "재고를 조회한다. 기대 결과 · 2개"},
	}
	share := guide.Share{"checklist.items": entries}
	hash := inputHash(share)
	blind := a.reviewQuestions(st, share)
	for i, item := range blind["checklist.items"] {
		want := entries[i].Str("how_to_check")
		switch item.Str("id") {
		case "item-b":
			want = "기간을 바꾸고 조회한다."
		case "old":
			want = "조회한다."
		case "one-line":
			want = "재고를 조회한다."
		}
		if got := item.Str("how_to_check"); got != want {
			t.Errorf("%s: got %q, want %q", item.Str("id"), got, want)
		}
	}
	if inputHash(blind) == hash || inputHash(share) != hash {
		t.Fatal("no independent copy")
	}
	for _, id := range []string{"test", "app", "conformance"} {
		if inputHash(a.reviewQuestions(a.guide.Stage(id), share)) != hash {
			t.Error("changed", id)
		}
	}
	a.role = "counterexample"
	if inputHash(a.reviewQuestions(st, share)) != hash {
		t.Error("second reader lost expected results")
	}
	a.role = "trace"
	a.job.Revision = nil
	if inputHash(a.reviewQuestions(st, share)) != hash {
		t.Error("changed earlier workflow")
	}
}

func TestIndependentDiscoveryKeepsUserWork(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		s.Compared = false
		s.Items[0].Origin = checklist.ByUser
		s.Items[0].Name = "직접 입력"
		s.Items[0].HowToCheck = "수량을 바꾼다. 기대: 사용자가 정한 값"
		s.Items[1].HowToCheck = "주문을 바꾼다. 기대: 자동 추정 값"
		s.Removed = []checklist.Removed{{Item: savedItem("dropped", "app/main.py:9"), RemovedBy: checklist.ByUser}}
	})
	r := savedRig(t, saved, func(c *chat) opencode.Reply {
		if c.stage == "code_review" {
			if len(c.share()) != 1 {
				t.Errorf("unexpected review group %v", c.share())
				return c.finish("not_done", "입력이 없다", "다시 읽는다")
			}
			id := c.share()[0]
			marker := "사람이 작성하거나 편집한 항목의 ID · []"
			if id == "item-a" {
				marker = "사람이 작성하거나 편집한 항목의 ID · [item-a]"
			}
			prompt := c.texts[0]
			if !strings.Contains(prompt, marker) {
				t.Errorf("no origin in message for %s", id)
			}
			if id == "item-a" && !strings.Contains(prompt, "사용자가 정한 값") {
				t.Error("human criterion missing")
			}
			if id == "item-b" && (!strings.Contains(prompt, "주문을 바꾼다.") ||
				strings.Contains(prompt, "자동 추정 값") != strings.Contains(prompt, "반례와 예외 경로")) {
				t.Error("independent reader got proposed result or lost the question")
			}
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
			c.record("checks", object{"checklist_id": id, "focus": "errors", "result": "clear", "files": []string{"app/main.py"}, "note": "저장한 조건과 일치한다"})
			return c.finish("done", "", "")
		}
		if c.stage != "checklist" {
			return analyse(c)
		}
		c.record("items", object{"id": "item-a", "kind": "screen", "name": "바꿀 수 없다", "how_to_check": "읽는다", "location": "app/main.py:4"})
		c.record("items", object{"id": "renamed", "kind": "api", "name": "주문 dropped", "how_to_check": "되살리지 않는다", "location": "app/main.py:9"})
		return c.finish("done", "", "")
	})
	r.peer()
	r.run(stageTask("checklist"))
	out := r.parts["checklist"].Lists["items"]
	if len(out) != 2 || out[0]["name"] != "직접 입력" || out[0]["kind"] != "api" {
		t.Fatalf("lost user edit or resurrected removal %+v", out)
	}
	r.run(stageTask("code_review"))
	if len(r.docs["code_review"].Reviews) != 4 {
		t.Errorf("both readers should receive each item")
	}
}

func TestIndependentDiscoverySharesTheChangeLimit(t *testing.T) {
	r := changeRig(t, func(c *chat) opencode.Reply {
		role := "behavior"
		if strings.Contains(c.texts[0], "약속에서 기능 찾기") {
			role = "contract"
		}
		for i := range maxChangeItems {
			label := fmt.Sprintf("%s-%d", role, i)
			c.record("items", object{"id": label, "kind": "api", "name": label, "how_to_check": "등록한다", "location": "app/store.py:4"})
		}
		return c.finish("done", "", "")
	}, storeChange)
	r.peer()
	r.run(stageTask("checklist"))
	l := r.parts["checklist"]
	ids := entryIDs(l.Lists[listItems])
	if len(ids) != maxChangeItems || !slices.Contains(ids, "behavior-0") || !slices.Contains(ids, "contract-0") || l.Status != guide.StatusPartial {
		t.Fatalf("missed a reader or concealed the shared limit: %v %s", ids, l.Status)
	}
}

func TestStructureComparisonKeepsItsOwnProblem(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	a := r.h.attempt(r.job)
	a.prepare()
	var answers []submission
	for _, trigger := range []string{"마감 뒤 취소", "마감 전 수량 변경"} {
		row := problem("same", "error", "high", object{"condition": trigger, "locations": []any{"app/main.py:2"}})
		comparison := guide.Entry{"id": "linked", "subject": "수량 대조", "locations": []any{"app/main.py:2", "app/main.py:4"}, "result": "conflict", "note": trigger, "problem_ids": []any{"same"}}
		answers = append(answers, submission{outcome: outcome{lists: map[string][]guide.Entry{listProblems: {guide.Entry(row)}, "comparisons": {comparison}}}})
	}
	m := a.newMerge(a.guide.Stage("structure"), facts{}, answers)
	m.identified(listProblems, a.reservedProblems())
	m.identified("comparisons", map[string]bool{})
	l := m.book.Lists()
	if len(l["comparisons"]) != 2 || len(l[listProblems]) != 2 || m.omitted != 0 {
		t.Fatalf("dropped a unique problem: %+v", l)
	}
	for i, e := range l["comparisons"] {
		if !slices.Equal(e.Strs("problem_ids"), []string{l[listProblems][i].Str("id")}) || e.Str("note") != l[listProblems][i].Str("condition") {
			t.Errorf("misattributed reference: %+v", e)
		}
	}
	m.remap[1]["same"] = ""
	if _, ok := m.references(1, answers[1].lists["comparisons"][0]); ok {
		t.Fatal("an omitted issue was linked to another claim")
	}
}

func TestNewAnalysisOrderPreservesOldTaskNames(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	plan, err := r.h.Plan(t.Context(), r.job)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range plan {
		if strings.HasPrefix(s.Key, "stage.") {
			got = append(got, strings.TrimPrefix(s.Key, "stage."))
		}
	}
	want := []string{"environment", "documents", "build", "static_analysis", "structure", "checklist", "code_review", "conformance", "judgment", "test", "app", "load", "recheck", "summary"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if domain.TaskStages[6] != domain.StageTest {
		t.Fatal("mutated legacy order")
	}
}

// TC-1953: ownership is per language and directory. A workspace with
// only manifests or nested implementations cannot claim a child's code.
func TestImplementationRootsUseOnlyTheAssignedSource(t *testing.T) {
	ms := []envdoc.Module{
		{Path: ".", Ecosystem: "python", InScope: true, ExcludedPaths: []string{"service", "generated", "outside", "omitted"}},
		{Path: "service", Ecosystem: "python", InScope: true},
		{Path: "service", Ecosystem: "javascript", InScope: true},
		{Path: "web", Ecosystem: "javascript", InScope: true},
		{Path: "outside", Ecosystem: "python"},
		{Path: "generated", Ecosystem: "python", InScope: true},
		{Path: "tools", Ecosystem: "go", InScope: true},
	}
	var w toolWork
	for _, file := range []string{"service/api/main.py", "service/extra.py", "service/index.ts", "web/src/view.tsx", "web/src/router.ts", "outside/app.py", "generated/store.py", "omitted/app.py", "tools/util_test.go", "tools/testdata/main.go", "tools/.cache/util.go", "tests/test_server.py", "vendor/main.py", "web/node_modules/a/x.js", "pyproject.toml", "Makefile", "notes.md"} {
		w.job.Snapshot.Manifest.Entries = append(w.job.Snapshot.Manifest.Entries, source.Entry{Kind: "file", Path: file})
	}
	var empty int64
	w.job.Snapshot.Manifest.Entries = append(w.job.Snapshot.Manifest.Entries,
		source.Entry{Kind: "file", Path: "empty.py", Size: &empty},
		source.Entry{Kind: "file", Path: "large.py", ExcludedReason: "large"},
		source.Entry{Kind: "symlink", Path: "link.py"})
	w.job.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"generated/"}}, w.job.Scope)
	assertRoots := func(want int) {
		t.Helper()
		if got := w.implementationRoots(ms); got != want {
			t.Fatalf("counted %d implementation directories, want %d", got, want)
		}
	}
	assertRoots(2)
	slices.Reverse(ms)
	slices.Reverse(w.job.Snapshot.Manifest.Entries)
	assertRoots(2)
	w.job.Scope = domain.Scope{Kind: "paths", Paths: []string{"web/src/"}}
	assertRoots(1)
	w.change = &change{now: map[string]source.ChangedFile{"service/api/main.py": {}, "generated/store.py": {}}}
	assertRoots(0)
	w.job.Scope = domain.Scope{Kind: "full"}
	assertRoots(1)
	w.change = nil
	w.job.Snapshot.Manifest.Entries = append(w.job.Snapshot.Manifest.Entries, source.Entry{Kind: "file", Path: "worker.py"})
	assertRoots(3)
}

// Count proposed components and source roots independently. They can
// describe the same application, and the reader may omit a component.
func TestReviewTeamDoesNotDoubleCountModules(t *testing.T) {
	env := &guide.StageResult{Lists: map[string][]guide.Entry{"components": {{"kind": "api_server", "id": "shop"}, {"kind": "worker", "id": "dispatch"}}}}
	a := &attempt{before: &guide.Result{Stages: map[string]*guide.StageResult{"environment": env}}}
	for _, tc := range []struct {
		roots int
		want  reviewPlan
	}{
		{0, reviewPlan{2, 3, 3, 2}}, {2, reviewPlan{2, 3, 3, 2}}, {3, reviewPlan{2, 3, 4, 2}}, {4, reviewPlan{3, 4, 5, 3}},
	} {
		a.reviewRoots = tc.roots
		if got := a.planReview(); got != tc.want {
			t.Errorf("%d roots: got %+v, want %+v", tc.roots, got, tc.want)
		}
	}
}

func TestReviewTeamUsesCompletedDiscovery(t *testing.T) {
	for _, mode := range []string{"modules", "failed", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				return c.finish("not_done", "확인하지 못했다", "다시 확인한다")
			})
			files := map[string]string{}
			var modules []envdoc.Module
			for _, dir := range []string{"api", "worker", "common", "dispatch", "reports"} {
				files[dir+"/main.py"] = "print('hello')\n"
				modules = append(modules, envdoc.Module{Path: dir, Ecosystem: "python", InScope: true})
			}
			r.project(files)
			var assigned *assignments
			if mode != "legacy" {
				assigned = r.peer()
			}
			status := domain.TaskSucceeded
			if mode == "failed" {
				status = domain.TaskFailed
			}
			a := r.h.attempt(r.job)
			putTask(t, a.tools, envdoc.TaskEnvironment, domain.StageEnvironment, status, "", envdoc.MediaType, envdoc.Document{Environment: &envdoc.Environment{}, Modules: modules})
			r.run(stageTask("environment"))
			if mode != "modules" {
				if a.reviewRoots != 0 {
					t.Fatal("used a failed or legacy module report")
				}
				return
			}
			r.run(stageTask("structure"))
			r.run(stageTask("checklist"))
			got := map[string]int{}
			for _, w := range assigned.work {
				got[w.Role]++
			}
			for _, role := range []string{"architecture", "flow", "recovery", "contract_scan", "behavior_scan", "state_scan", "boundary_scan"} {
				if got[role] != 1 {
					t.Errorf("role %s: got %v", role, got)
				}
			}
			if a.planReview() != (reviewPlan{3, 4, 5, 3}) {
				t.Errorf("unexpected team %+v", a.planReview())
			}
		})
	}
}

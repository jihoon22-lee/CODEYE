package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gitleaks"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
)

// fakeBase stands in for the platform's own tasks.
type fakeBase struct {
	specs []analysis.TaskSpec
	run   func(key string) analysis.TaskResult
}

func (b *fakeBase) Info() analysis.HandlerInfo { return analysis.HandlerInfo{Name: "base"} }
func (b *fakeBase) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return b.specs, nil
}
func (b *fakeBase) Run(_ context.Context, _ analysis.Job, s analysis.TaskSpec, _ executor.Runner) analysis.TaskResult {
	if b.run != nil {
		return b.run(s.Key)
	}
	return analysis.TaskResult{Status: domain.TaskSucceeded}
}

var testAnalyzers = []pack.Descriptor{{Name: "ruff"}, {Name: "lizard", Purpose: obsdoc.PurposeMetrics}, {Name: "gitleaks", Purpose: obsdoc.PurposeSecrets}}

func testBase() *fakeBase {
	return &fakeBase{specs: []analysis.TaskSpec{
		{Key: "env.discover", Stage: domain.StageEnvironment, Required: true}, {Key: "docs.discover", Stage: domain.StageDocuments, Required: true},
		{Key: "deps.m01", Stage: domain.StageEnvironment}, {Key: "compile_db", Stage: domain.StageBuild},
		{Key: "ruff.m01", Stage: domain.StageStaticAnalysis, Slots: 1}, {Key: "lizard", Stage: domain.StageStaticAnalysis, Slots: 1}, {Key: "gitleaks", Stage: domain.StageStaticAnalysis, Slots: 2},
		{Key: "test.python", Stage: domain.StageTest, Required: true},
	}}
}

// TC-1710: the tasks stand in the order of the stages, each stage's own
// after its tools. The measurements belong to the structure, the packages to
// the build, and the secrets analysis comes before any conversation.
func TestPlanFollowsTheStages(t *testing.T) {
	h, err := New(Config{Base: testBase(), Analyzers: testAnalyzers})
	if err != nil {
		t.Fatal(err)
	}
	job := packtest.NewFixture(t, t.TempDir(), map[string]string{"a.py": "x\n"}, domain.Scope{Kind: "full"}).Job
	specs, err := h.Plan(t.Context(), job)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range specs {
		got = append(got, string(s.Stage)+"/"+s.Key)
		if strings.HasPrefix(s.Key, stagedoc.TaskPrefix) != (s.Weight == stageWeight) || strings.HasPrefix(s.Key, stagedoc.TaskPrefix) && !s.Required {
			t.Errorf("%+v", s)
		}
	}
	want := []string{"static_analysis/gitleaks", "environment/env.discover", "environment/stage.environment", "documents/docs.discover", "documents/stage.documents",
		"build/deps.m01", "build/compile_db", "build/stage.build", "static_analysis/ruff.m01", "static_analysis/stage.static_analysis", "structure/lizard", "structure/stage.structure",
		"checklist/stage.checklist", "test/test.python", "test/stage.test", "code_review/stage.code_review", "conformance/stage.conformance", "app/stage.app", "load/stage.load",
		"recheck/stage.recheck", "summary/stage.summary"}
	if !slices.Equal(got, want) {
		t.Errorf("planned\n%s", strings.Join(got, "\n"))
	}
	if h.Info().Capability != "analysis:stages" {
		t.Errorf("%+v", h.Info())
	}
}

// rig is one attempt over a small project.
type rig struct {
	t      *testing.T
	h      *Handler
	job    analysis.Job
	model  *fakeModel
	spaces *fakeSpaces
	asked  []SpaceRequest
	docs   map[string]stagedoc.Document
	parts  map[string]stagedoc.Part
	result map[string]analysis.TaskResult
	// told are the conversations each stage said it holds.
	told map[string][]string
}

var testProject = map[string]string{
	"app/main.py":        strings.Repeat("line\n", 40),
	"app/store.py":       strings.Repeat("line\n", 20),
	"tests/test_main.py": strings.Repeat("line\n", 10),
	"README.md":          strings.Repeat("line\n", 12),
}

func newRig(t *testing.T, base *fakeBase, limits Limits, turn func(c *chat) opencode.Reply) *rig {
	t.Helper()
	r := &rig{t: t, model: &fakeModel{t: t, turn: turn}, spaces: newFakeSpaces(t), docs: map[string]stagedoc.Document{}, parts: map[string]stagedoc.Part{}, result: map[string]analysis.TaskResult{}, told: map[string][]string{}}
	r.job = packtest.NewFixture(t, t.TempDir(), testProject, domain.Scope{Kind: "full"}).Job
	r.job.AllowModelReview, r.job.AllowRepositoryCode, r.job.ProjectName = true, true, "shop"
	if limits.Hold == 0 {
		limits.Hold = time.Millisecond
	}
	var err error
	r.h, err = New(Config{Base: base, Analyzers: testAnalyzers, Model: r.model, Limits: limits,
		Spaces: func(_ context.Context, q SpaceRequest) (Spaces, error) {
			r.asked = append(r.asked, q)
			return r.spaces, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// project gives the attempt another project than testProject.
func (r *rig) project(files map[string]string) {
	r.t.Helper()
	change := r.job.Snapshot.Change
	r.job.Snapshot = packtest.NewFixture(r.t, r.t.TempDir(), files, domain.Scope{Kind: "full"}).Job.Snapshot
	r.job.Snapshot.Change = change
}

// all runs every task of the plan and reads the stages' records back.
func (r *rig) all() {
	r.t.Helper()
	specs, err := r.h.Plan(r.t.Context(), r.job)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range specs {
		r.run(s)
	}
}

func (r *rig) run(s analysis.TaskSpec) {
	r.t.Helper()
	id, ok := strings.CutPrefix(s.Key, stagedoc.TaskPrefix)
	job := r.job
	job.Conversation = func(number, total int) { r.told[id] = append(r.told[id], fmt.Sprintf("%d/%d", number, total)) }
	res := r.h.Run(r.t.Context(), job, s, nil)
	if !ok {
		return
	}
	r.result[id] = res
	if len(res.Artifacts) == 0 || res.Artifacts[0].MediaType != stagedoc.MediaType {
		r.t.Fatalf("%s left no record: %+v", id, res)
	}
	b, err := os.ReadFile(res.Artifacts[0].Path)
	if err != nil {
		r.t.Fatal(err)
	}
	d, err := stagedoc.Decode(b, stagedoc.Expect{RunID: r.job.RunID, AttemptID: r.job.AttemptID, Snapshot: r.job.Snapshot.Digest, TaskKey: s.Key})
	if err != nil {
		r.t.Fatalf("%s: %v", id, err)
	}
	if _, err := r.h.attempt(job).guide.DecodeStage(d.Stage, d.Result); err != nil {
		r.t.Errorf("%s does not fit the form: %v", id, err)
	}
	r.docs[id] = d
	r.parts[id], _ = stagedoc.ReadPart(d.Result)
}

// brief is every stage with its status and its task's.
func (r *rig) brief() string {
	var out []string
	for _, s := range r.h.cfg.Guide.Stages {
		line := s.ID + " " + r.parts[s.ID].Status + " " + string(r.result[s.ID].Status)
		if r.result[s.ID].Reason != "" {
			line += " " + r.result[s.ID].Reason
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func problem(id, item, severity string, more object) object {
	e := object{"id": id, "result_item": item, "severity": severity, "occurs": "usual", "title": id, "condition": "수량이 0보다 작을 때", "impact": "재고가 늘어난다", "fix": "거절한다"}
	for k, v := range more {
		e[k] = v
	}
	return e
}

// analyse plays a model that does every stage of the small project well.
func analyse(c *chat) opencode.Reply {
	c.tools()
	last := func(reply string) string { // the number of the command a tool answered with
		id, _, _ := strings.Cut(strings.TrimLeft(reply, "[ "), " ")
		return strings.Trim(id, "]:,.")
	}
	run := func(line string) string {
		return last(c.use("run", object{"command": line, "purpose": "확인한다"}))
	}
	switch c.stage {
	case "environment":
		c.record("languages", object{"name": "Python", "version": "3.12", "location": "app/main.py:1"})
		c.record("components", object{"id": "shop", "kind": "api_server", "path": "app", "role": "주문을 받는다"})
		c.record("entry_points", object{"id": "serve", "component_id": "shop", "location": "app/main.py:3", "note": "서버"})
		for _, s := range []string{"build", "test", "app", "load"} {
			c.record("applicability", object{"stage": s, "applies": true, "reason": "서버가 있다"})
		}
	case "documents":
		c.record("files", object{"path": "README.md", "result": "read", "note": "소개"})
		for i := 1; i <= 3; i++ {
			c.record("promises", object{"id": fmt.Sprintf("promise-%d", i), "kind": "feature", "text": "한다", "location": fmt.Sprintf("README.md:%d", i)})
		}
	case "build":
		a, b := run("pip install"), last(c.use("app_start", object{"command": "serve", "ready_url": "http://127.0.0.1:8000/"}))
		c.record("steps", object{"command_id": a, "purpose": "설치", "result": "pass"})
		c.record("recipes", object{"component_id": "shop", "install": "pip install", "start": "serve", "evidence": []string{a, b}})
	case "static_analysis":
		c.record("tools", object{"name": "ruff", "result": "ran", "note": "앱 전체"})
	case "structure":
		c.record("modules", object{"id": "main", "location": "app/main.py:1", "role": "요청"})
		c.record("comparisons", object{"id": "order-total", "subject": "합계", "result": "consistent", "locations": []string{"app/main.py:2", "app/store.py:2"}, "note": "같다"})
	case "checklist":
		for i := 1; i <= 8; i++ {
			c.record("items", object{"id": fmt.Sprintf("item-%c", 'a'+i-1), "kind": "api", "name": "주문", "how_to_check": "보낸다", "location": fmt.Sprintf("app/main.py:%d", i)})
		}
	case "test":
		if slices.Contains(c.share(), "item-a") {
			a := run("pytest")
			c.record("suites", object{"command_id": a, "name": "pytest", "result": "fail", "passed": 11, "failed": 1, "note": "하나가 실패한다"})
			c.record("problems", problem("test-order-total", "error", "medium", object{"evidence": []string{a}}))
		}
		for _, id := range c.share() {
			c.record("checks", object{"checklist_id": id, "result": "no_test", "note": "없다"})
		}
	case "code_review":
		for _, id := range c.share() {
			c.record("checks", object{"checklist_id": id, "focus": "errors", "result": "clear", "files": []string{"app/main.py"}, "note": "보았다"}, object{"checklist_id": id, "focus": "security", "result": "clear", "files": []string{"app/main.py"}, "note": "보았다"})
		}
		if c.n == len(c.model.chats) && slices.Contains(c.share(), "item-a") {
			c.record("problems", problem("review-order-negative", "error", "high", object{"locations": []string{"app/main.py:4"}, "checklist_id": "item-a"}))
			c.record("problems", problem("review-order-names", "improvement", "low", object{"locations": []string{"app/main.py:9"}}))
		}
	case "conformance":
		for _, id := range c.share() {
			c.record("checks", object{"promise_id": id, "result": "met", "locations": []string{"app/store.py:2"}, "note": "있다"})
		}
	case "app":
		c.use("app_start", object{"command": "serve", "ready_url": "http://127.0.0.1:8000/"})
		a := last(c.use("browser", object{"action": "screenshot", "name": "orders"}))
		for _, id := range c.share() {
			c.record("checks", object{"id": "use-" + id, "checklist_id": id, "result": "pass", "action": "연다", "expected": "보인다", "actual": "보였다", "evidence": []string{a}, "screenshot": "orders"})
		}
	case "load":
		for _, n := range []int{1, 8} {
			c.use("load", object{"url": "http://127.0.0.1:8000/orders", "concurrency": n, "seconds": 5})
		}
	case "recheck":
		c.record("verdicts", object{"problem_id": c.share()[0], "verdict": "confirmed_by_code", "occurs": "usual", "reason": "그대로다", "locations": []string{"app/main.py:4"}, "broken_promise": "", "user_harm": "재고가 틀어진다"})
	case "summary":
		for _, item := range []string{"overview", "error", "vulnerability", "implementation", "doc_gap", "improvement", "not_done"} {
			c.record("texts", object{"item": item, "text": "정리한다"})
		}
		c.record("priorities", object{"order": 1, "problem_id": "review-order-negative", "reason": "돈이 걸린다"})
	}
	if c.stage == "load" {
		// A partial that leaves something open is taken the second time.
		c.try("finish", object{"status": "partial", "reason": "숫자를 읽지 못했다"})
		return c.finish("partial", "숫자를 읽지 못했다", "")
	}
	return c.finish("done", "", "")
}

// stageOf is a spec of one stage's own task.
func stageTask(id string) analysis.TaskSpec {
	return analysis.TaskSpec{Key: stagedoc.TaskPrefix + id, Stage: domain.Stage(id)}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TC-1711: the thirteen stages run to the end, each in conversations of its
// own that are told the guide, the form, the earlier results and their
// tools. Every stage leaves one record with its commands, conversations and
// saved files, and only the build stage opens the package gateway.
func TestAnalysisGoesThroughEveryStage(t *testing.T) {
	var r *rig
	r = newRig(t, testBase(), Limits{}, analyse)
	r.spaces.answers["pytest"] = "11 passed, 1 failed\n"
	r.spaces.code["pytest"] = 1
	r.spaces.answers["pip install"] = "installed\n"
	r.spaces.onRun = func(line string) {
		if line == "pip install" {
			r.spaces.asked = []space.Connection{{Host: "pypi.org", Port: "443", Allowed: true, Count: 2, SentBytes: 700, ReceivedBytes: 9000}, {Host: "example.com", Port: "443", Reason: "host_not_listed", Count: 1}}
		}
		if line == "pytest" {
			// A command that changes the project's own file.
			if err := os.WriteFile(filepath.Join(r.asked[0].Workspace, "app", "store.py"), []byte("changed\n"), 0o600); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(filepath.Join(r.asked[0].Workspace, "report.xml"), []byte("made\n"), 0o600); err != nil {
				t.Error(err)
			}
		}
	}
	r.all()
	want := strings.Join([]string{"environment done succeeded", "documents done succeeded", "build done succeeded", "static_analysis done succeeded", "structure done succeeded", "checklist done succeeded",
		"test done succeeded", "code_review done succeeded", "conformance done succeeded", "app done succeeded", "load not_done succeeded", "recheck done succeeded", "summary done succeeded"}, "\n")
	if got := r.brief(); got != want {
		t.Errorf("ended as\n%s", got)
	}
	// Eight checklist items are two batches; the three problems are argued
	// again, the most severe first and the one for improvement last.
	if n := len(r.model.of("code_review")); n != 2 || len(r.model.of("test")) != 2 || len(r.model.chats) != 17 {
		t.Errorf("%d reviews of %d conversations", n, len(r.model.chats))
	}
	var argued []string
	for _, c := range r.model.of("recheck") {
		argued = append(argued, c.share()...)
	}
	if want := []string{"review-order-negative", "test-order-total", "review-order-names"}; !slices.Equal(argued, want) || !slices.Equal(r.toSeeFirst(), want) {
		t.Errorf("argued again %v, to see first %v", argued, r.toSeeFirst())
	}
	for _, c := range r.model.chats {
		if !c.closed || !strings.Contains(c.texts[0], r.h.cfg.Guide.Common[:200]) || !strings.Contains(c.texts[0], `"name":"shop"`) {
			t.Errorf("%s: closed %v", c.stage, c.closed)
		}
	}
	if text := r.model.of("code_review")[1].texts[0]; !strings.Contains(text, "앞 대화가 남긴 기록") || !strings.Contains(text, "review-order-negative") {
		t.Error("a later conversation is not told of the earlier one's problems")
	}
	if text := r.model.of("test")[1].texts[0]; !strings.Contains(text, `"command_id":"C3"`) || !strings.Contains(text, `"checklist_id":"item-f"`) {
		t.Error("a later conversation is not told of the tests that were run")
	}
	if text := r.model.of("recheck")[1].texts[0]; strings.Contains(text, "# 이 단계의 앞 대화") {
		t.Error("a problem is argued again with the verdict of another")
	}
	for _, s := range r.spaces.opened {
		if s.Packages != (s.ID == "build") || s.KeepDatabase != (s.ID == "app") {
			t.Errorf("%s: packages %v, database kept %v", s.ID, s.Packages, s.KeepDatabase)
		}
	}
	// The stage whose commands asked for an address says what crossed to it.
	if got := r.docs["build"].Connections; !slices.Equal(got, []stagedoc.Connection{{Host: "pypi.org", Port: "443", Opened: true, Requests: 2, SentBytes: 700, ReceivedBytes: 9000}, {Host: "example.com", Port: "443", Reason: "host_not_listed", Requests: 1}}) || len(r.docs["test"].Connections) != 0 {
		t.Errorf("build %+v, test %+v", got, r.docs["test"].Connections)
	}
	if len(r.asked) != 1 || r.spaces.closed != len(r.spaces.opened) {
		t.Errorf("%d attempts, %d spaces opened, %d closed", len(r.asked), len(r.spaces.opened), r.spaces.closed)
	}
	test := r.docs["test"]
	if !slices.Equal(test.ChangedFiles, []string{"app/store.py"}) || len(test.Commands) != 1 || test.Commands[0].Output.SHA256 == "" || *test.Commands[0].ExitCode != 1 || test.Order != 7 {
		t.Errorf("%s", mustJSON(t, test))
	}
	if b, _ := os.ReadFile(filepath.Join(r.asked[0].Workspace, "app", "store.py")); string(b) != testProject["app/store.py"] {
		t.Error("the project's file was not put back")
	}
	if _, err := os.Stat(filepath.Join(r.asked[0].Workspace, "report.xml")); err != nil {
		t.Error("what a stage built is gone")
	}
	if !strings.Contains(r.model.of("app")[0].texts[0], "되돌려 놓았다") {
		t.Error("a later stage is not told what was put back")
	}
	c := test.Conversations[0]
	if !c.Programs.Valid() || !slices.Equal(c.Programs.Found, []string{"python3"}) || !slices.Equal(c.Programs.Missing, []string{"ffmpeg"}) {
		t.Fatalf("the space check was lost: %+v", c.Programs)
	}
	if c.Messages != 1 || c.Records != 8 || c.Finish == nil || c.Tools["record"].Count != 8 || c.Tools["run"].Count != 1 || c.Model != "fake/model" || c.Steps != 1 {
		t.Errorf("%+v", c)
	}
	app := r.docs["app"]
	if len(app.Commands) != 2 || app.Commands[1].Screen == nil || app.Commands[1].Screen.Name != "orders" || len(r.result["app"].Artifacts) != 4 {
		t.Errorf("%s", mustJSON(t, app))
	}
	for i, d := range r.docs["code_review"].Conversations {
		if d.Number != i+1 || len(d.Share) != []int{6, 2}[i] {
			t.Errorf("%+v", d)
		}
	}
	for id, d := range r.docs {
		if d.Project.Name != "shop" || d.GuideSHA256 != r.h.cfg.Guide.SHA256 || d.Condition != "" || strings.Contains(mustJSON(t, d), r.job.Scratch) {
			t.Errorf("%s: %+v", id, d)
		}
	}
	// Only a stage of several conversations says which one it holds, and the
	// task carries what the record says of the stage (TC-1774).
	if want := map[string][]string{"test": {"1/2", "2/2"}, "code_review": {"1/2", "2/2"}, "recheck": {"1/3", "2/3", "3/3"}}; !maps.EqualFunc(r.told, want, slices.Equal) {
		t.Errorf("told %v", r.told)
	}
	for id, res := range r.result {
		if res.RecordStatus != r.parts[id].Status || !nodeproto.ValidRecordStatus(res.RecordStatus) {
			t.Errorf("%s: the task says %q, the record %q", id, res.RecordStatus, r.parts[id].Status)
		}
	}
	// The load tool ran, but nothing was recorded of it.
	if load := r.parts["load"]; r.docs["load"].Why != guide.WhyNoRecords || load.Reason == "" || load.Unblock == "" {
		t.Errorf("%+v", load)
	}
}

// TC-1712: what no conversation can be held for ends at once with the
// condition that would allow it, and all thirteen stages are there. What the
// platform's tools found stays.
func TestStagesWithoutTheirConditions(t *testing.T) {
	for name, c := range map[string]struct {
		change func(r *rig)
		turn   func(c *chat) opencode.Reply
		// want are the stages' statuses in order, d for done, p partial,
		// n not done, - not applicable.
		want   string
		stage  string
		code   string
		task   domain.TaskStatus
		reason string
	}{
		"source not sent": {change: func(r *rig) { r.job.AllowModelReview = false }, want: "nnnnnnnnnnnnn", stage: "environment",
			code: domain.ReasonModelSourceNotApproved, task: domain.TaskSkippedPolicy, reason: "소스를 모델에 보냄"},
		"model not offered": {change: func(r *rig) { r.job.AllowModelReview, r.job.ModelReviewWithheld = false, true }, want: "nnnnnnnnnnnnn", stage: "summary",
			code: domain.ReasonModelReviewNotOffered, task: domain.TaskSkippedPolicy, reason: "관리자"},
		"no model": {change: func(r *rig) { r.model.reason = opencode.ReasonNotConfigured }, want: "nnnnnnnnnnnnn", stage: "code_review",
			code: opencode.ReasonNotConfigured, task: domain.TaskUnsupported, reason: "모델을 연결"},
		"tools not verified": {change: func(r *rig) {
			r.model.reason, r.model.rule = opencode.ReasonToolsNotVerified, "tool calls were not verified"
		}, want: "nnnnnnnnnnnnn", stage: "test",
			code: opencode.ReasonToolsNotVerified, task: domain.TaskUnsupported, reason: "OpenCode 설정 파일"},
		"commands not allowed": {change: func(r *rig) { r.job.AllowRepositoryCode = false }, want: "ddndddnddnndd", stage: "build",
			code: pack.ReasonRepositoryCodeNotAllowed, task: domain.TaskSkippedPolicy, reason: "저장소의 빌드 스크립트 실행"},
		"no spaces": {change: func(r *rig) { r.h.cfg.Spaces = nil }, want: "ddndddnddnndd", stage: "load",
			code: space.ReasonUnsupportedOS, task: domain.TaskUnsupported, reason: "Linux"},
		"the space does not open": {change: func(r *rig) { r.spaces.refuse = &space.Refusal{Code: space.ReasonNamespaceDenied} }, want: "ddndddnddnndd", stage: "build",
			code: space.ReasonNamespaceDenied, task: domain.TaskUnsupported, reason: "이름공간"},
		"the app does not start": {turn: func(c *chat) opencode.Reply {
			if c.stage != "build" {
				return analyse(c)
			}
			c.use("run", object{"command": "pip install", "purpose": "설치"})
			c.record("steps", object{"command_id": "C1", "purpose": "설치", "result": "fail", "note": "libfoo가 없다"})
			return c.finish("partial", "libfoo가 없어 서버가 뜨지 않는다", "libfoo를 설치한다")
		}, want: "ddpddddddnndd", stage: "app", code: ReasonBuildFailed, task: domain.TaskSucceeded, reason: "libfoo를 설치한다"},
		"a stage that does not apply": {turn: func(c *chat) opencode.Reply {
			if c.stage != "environment" {
				return analyse(c)
			}
			c.record("components", object{"id": "shop", "kind": "library", "path": "app", "role": "계산"})
			for _, s := range []string{"build", "test", "app", "load"} {
				c.record("applicability", object{"stage": s, "applies": s != "load", "reason": "서버가 없다"})
			}
			return c.finish("done", "", "")
		}, want: "dddddddddd-dd", stage: "load", code: ReasonNotApplicable, task: domain.TaskSucceeded},
	} {
		t.Run(name, func(t *testing.T) {
			turn := c.turn
			if turn == nil {
				turn = analyse
			}
			r := newRig(t, testBase(), Limits{}, turn)
			r.spaces.answers["pytest"] = "11 passed, 1 failed\n"
			if c.change != nil {
				c.change(r)
			}
			r.model.lenient = true
			r.all()
			got := ""
			for _, s := range r.h.cfg.Guide.Stages {
				got += map[string]string{"done": "d", "partial": "p", "not_done": "n", "not_applicable": "-"}[r.parts[s.ID].Status]
			}
			if got != c.want {
				t.Errorf("%s, want %s\n%s", got, c.want, r.brief())
			}
			d, p := r.docs[c.stage], r.parts[c.stage]
			if d.Condition != c.code || d.Why != c.code || r.result[c.stage].Status != c.task || !strings.Contains(p.Unblock+p.Reason, c.reason) {
				t.Errorf("%s: %s %s %+v %+v", c.stage, d.Condition, d.Why, r.result[c.stage], p)
			}
		})
	}
}

// TC-1759: the node finds the secrets analyzer that scans a pull request's
// merge base inside the handlers of the profiles that wrap an analysis.
func TestTheNodeFindsTheSecretsAnalyzerOfAWrappedAnalysis(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "gitleaks")
	if err := os.WriteFile(exe, []byte("not run\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := gitleaks.New(gitleaks.Settings{Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	composite, err := pack.NewComposite(a)
	if err != nil {
		t.Fatal(err)
	}
	withTests := testexec.New(composite, testexec.Config{})
	staged, err := New(Config{Base: withTests, Analyzers: testAnalyzers, Model: &fakeModel{t: t}, Spaces: func(context.Context, SpaceRequest) (Spaces, error) { return nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []analysis.Handler{withTests, staged} {
		if got := analysis.TreeScannerOf(h); got != analysis.TreeScanner(a) {
			t.Errorf("%T: found %v", h, got)
		}
	}
}

// TC-1774: the states a record can end in are the ones the controller takes.
func TestRecordStatusesOfTheGuide(t *testing.T) {
	for _, s := range []string{guide.StatusDone, guide.StatusPartial, guide.StatusNotDone, guide.StatusNotApplicable} {
		if !nodeproto.ValidRecordStatus(s) {
			t.Errorf("%s is refused", s)
		}
	}
	if nodeproto.ValidRecordStatus("succeeded") || nodeproto.ValidRecordStatus("") {
		t.Error("a task's state is taken for a record's")
	}
}

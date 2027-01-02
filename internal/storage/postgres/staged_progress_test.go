package postgres

import (
	"errors"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/progress"
)

const stagedRun = `{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`

// A staged run is taken only by a node that offers the profile, its tasks
// keep all thirteen stages, and both views show them in order (TC-1692).
func TestStagedRunProgress(t *testing.T) {
	e := newStageEnv(t)
	n := e.enroll("a", e.root.ID)
	e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability(domain.ProfileDeepReview), nodeproto.LocalSourceCapability(e.root.ID)}))
	r := e.enqueue("staged", stagedRun)
	want := []string{"source"}
	for _, s := range domain.TaskStages {
		want = append(want, string(s))
	}
	shown := func(run string) string {
		var keys []string
		for _, s := range e.runStages(run).Stages {
			keys = append(keys, s.Key)
		}
		return strings.Join(keys, ",")
	}
	if got := shown(r.ID); got != strings.Join(want, ",") {
		t.Fatalf("queued stages %s", got)
	}
	e.noClaim(n, n.workers[0], "k1")
	sqlExec(t, e.s, "UPDATE nodes SET capabilities=array_append(capabilities,$2::text) WHERE id=$1", n.id, nodeproto.AnalysisCapability(domain.ProfileStages))
	o, run := e.startRun(n, n.workers[0])
	var decls []taskDecl
	for _, s := range domain.TaskStages {
		decls = append(decls, taskDecl{"stage." + string(s), string(s)})
	}
	tasks := e.plan(n, o, true, decls...)
	e.move(n, o, tasks["stage.environment"], "running", "")
	if got := shown(run); got != strings.Join(want, ",") {
		t.Fatalf("running stages %s", got)
	}
	if s := stageOf(t, e.runStages(run).View, "environment"); s.State != "running" {
		t.Fatalf("environment %+v", s)
	}
	if s := stageOf(t, e.runStages(run).View, "load"); s.State != "waiting" || *s.Planned != 1 {
		t.Fatalf("load %+v", s)
	}
}

func TestReviewProgressWhileQAIsRunning(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 1)
	n := e.reviewNode()
	e.enqueue("review", stagedRun)
	o, run := e.startRun(n, n.workers[0])
	tasks := e.plan(n, o, true, taskDecl{domain.InitialJudgmentTask, "recheck"}, taskDecl{"stage.recheck", "recheck"}, taskDecl{"stage.app", "app"})
	first := tasks[domain.InitialJudgmentTask]
	e.move(n, o, first, "running", "")
	e.move(n, o, first, "succeeded", "")
	check := func(judgment, app progress.State) {
		t.Helper()
		for _, v := range []progress.View{e.runStages(run).View, *e.activity(e.project.ID).Stages} {
			s := stageOf(t, v, "recheck")
			if s.State != judgment || s.RecordStatus != "" || s.Finished != 1 || s.Planned == nil || *s.Planned != 2 ||
				stageOf(t, v, "app").State != app || v.Phases[3].State != judgment || v.Phases[4].State != app {
				t.Fatalf("expected judgment %s and app %s, got %+v, %+v", judgment, app, s, v.Phases)
			}
		}
	}
	e.move(n, o, tasks["stage.app"], "running", "")
	check(progress.Waiting, progress.Running)
	e.move(n, o, tasks["stage.app"], "succeeded", "")
	check(progress.Waiting, progress.Succeeded)
	e.move(n, o, tasks["stage.recheck"], "running", "")
	check(progress.Running, progress.Succeeded)
}

// TC-1972: the published assessment overrules a worker observation that
// did not survive publication. Read both screens through the real query.
func TestPublishedProgressMatchesAssessment(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 1)
	n := e.reviewNode()
	e.enqueue("review", stagedRun)
	o, run := e.startRun(n, n.workers[0])
	tasks := e.plan(n, o, true, taskDecl{domain.InitialJudgmentTask, "recheck"}, taskDecl{"stage.recheck", "recheck"}, taskDecl{"stage.structure", "structure"})
	for _, key := range []string{domain.InitialJudgmentTask, "stage.recheck", "stage.structure"} {
		p := tasks[key]
		e.move(n, o, p, "running", "")
		status := "done"
		if key == "stage.recheck" {
			status = "partial"
		}
		e.mustEvent(n, o, nodeproto.EventTaskStatus, nodeproto.TaskStatusPayload{TaskID: p.id, ExpectedVersion: p.version, Status: "succeeded", RecordStatus: &status})
	}
	before := e.runStages(run).View
	if stageOf(t, before, "recheck").RecordStatus != "partial" || stageOf(t, before, "structure").RecordStatus != "done" {
		t.Fatal(before)
	}
	e.mustEvent(n, o, nodeproto.EventRunAdvance, nodeproto.RunAdvancePayload{Status: "finalizing"})
	e.complete(n, o, "succeeded")
	body := []byte(`{"example":true}`)
	pub := ReportPublication{ReportID: domain.NewID(), RunID: run, AttemptID: o.AttemptID, Epoch: o.Epoch,
		InputDigest: domain.Digest(body), Revision: 1, SchemaVersion: "0.1", BuilderVersion: "1",
		Status: "partial", QualityVerdict: "inconclusive", Body: body, ExpectRunStatus: domain.RunFinalizing,
		ResultManifestID: e.resultManifest(o), RecordedStages: map[string]string{"recheck": "partial"}}
	if _, created, err := e.s.PublishReport(e.ctx, pub); err != nil || !created {
		t.Fatal(created, err)
	}
	pub.RecordedStages["structure"] = "done"
	if _, created, err := e.s.PublishReport(e.ctx, pub); err != nil || created {
		t.Fatal("replay", created, err)
	}
	for _, v := range []progress.View{e.runStages(run).View, *e.activity(e.project.ID).Stages} {
		s, p := stageOf(t, v, "structure"), v.Phases[2]
		if s.RecordStatus != "" || s.State != progress.Succeeded || p.RecordStatus == nil || *p.RecordStatus != "not_done" {
			t.Fatal(s, p)
		}
		if s := stageOf(t, v, "recheck"); s.RecordStatus != "partial" || s.Succeeded != 2 {
			t.Fatal(s)
		}
	}
}

// TC-1774: the run's view reads which conversation a running stage holds and
// what an ended stage's record says, each from the current attempt. Neither
// moves the task or the run.
func TestStagedRunTellsItsRecords(t *testing.T) {
	e := newStageEnv(t)
	n := e.enroll("a", e.root.ID)
	e.idle(n)
	e.enqueue("staged", stagedRun)
	sqlExec(t, e.s, "UPDATE nodes SET capabilities=array_append(capabilities,$2::text) WHERE id=$1", n.id, nodeproto.AnalysisCapability(domain.ProfileStages))
	o, run := e.startRun(n, n.workers[0])
	tasks := e.plan(n, o, true, taskDecl{"stage.code_review", "code_review"}, taskDecl{"stage.app", "app"})
	review, app := tasks["stage.code_review"], tasks["stage.app"]
	talk := func(p *plannedTask, number, total int) (nodeproto.EventResponse, error) {
		return e.event(n, o, nodeproto.EventTaskProgress, nodeproto.TaskProgressPayload{TaskID: p.id, Number: number, Total: total})
	}
	if _, err := talk(review, 1, 3); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a task that does not run: %v", err)
	}
	e.move(n, o, review, "running", "")
	for _, c := range [][2]int{{0, 3}, {4, 3}, {1, nodeproto.MaxConversations + 1}} {
		if _, err := talk(review, c[0], c[1]); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("conversation %d of %d: %v", c[0], c[1], err)
		}
	}
	for i := range 2 {
		if _, err := talk(review, i+1, 3); err != nil {
			t.Fatal(err)
		}
	}
	if s := stageOf(t, e.runStages(run).View, "code_review"); s.Conversation == nil || *s.Conversation != (progress.Conversation{Number: 2, Total: 3}) || s.RecordStatus != "" {
		t.Fatalf("code review %+v", s)
	}
	end := func(p *plannedTask, status, record string) error {
		r, err := e.event(n, o, nodeproto.EventTaskStatus, nodeproto.TaskStatusPayload{TaskID: p.id, ExpectedVersion: p.version, Status: status, RecordStatus: stagePtr(record)})
		if err == nil {
			p.version = *r.Version
		}
		return err
	}
	if err := end(review, "succeeded", "succeeded"); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("a record's status of no meaning: %v", err)
	}
	if err := end(app, "running", "done"); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("the record of a stage that has not ended: %v", err)
	}
	if err := errors.Join(end(review, "succeeded", "partial"), end(app, "running", ""), end(app, "succeeded", "not_done")); err != nil {
		t.Fatal(err)
	}
	v := e.runStages(run).View
	if s := stageOf(t, v, "code_review"); s.State != "succeeded" || s.RecordStatus != "partial" || s.Conversation != nil {
		t.Errorf("code review %+v", s)
	}
	if s := stageOf(t, v, "app"); s.State != "succeeded" || s.RecordStatus != "not_done" {
		t.Errorf("app %+v", s)
	}
}

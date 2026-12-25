package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Skipping a scheduled run whose inputs did not change (A97, TC-490..TC-494)
// over real PostgreSQL. Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.

type skipEnv struct {
	*nodeEnv
	n     testNode
	sc    Schedule
	fires time.Time
}

func newSkipEnv(t *testing.T) *skipEnv {
	e := &skipEnv{nodeEnv: newStageEnv(t)}
	e.n = e.enroll("a", e.root.ID)
	e.idle(e.n)
	e.sc = e.schedule("0 3 * * *", "UTC", "queue", "latest_once")
	e.fires = ts("2030-01-01T03:00:00Z")
	return e
}

var (
	sourceA = domain.Digest([]byte("source a"))
	sourceB = domain.Digest([]byte("source b"))
	envA    = domain.Digest([]byte("environment a"))
	envB    = domain.Digest([]byte("environment b"))
)

// fire materializes the schedule's next daily occurrence and claims its run.
func (e *skipEnv) fire() (Ownership, string) {
	e.t.Helper()
	e.fires = e.fires.Add(24 * time.Hour)
	e.setNext(e.sc.ID, e.fires)
	e.materializeAt(e.fires)
	c := e.claimOK(e.n, e.n.workers[0], domain.NewID())
	return owner(e.n, c), c.Lease.RunID
}

func (e *skipEnv) inputs(o Ownership, source, env string) nodeproto.EventResponse {
	e.t.Helper()
	return e.mustEvent(e.n, o, nodeproto.EventInputsIdentified, nodeproto.InputsIdentifiedPayload{SourceDigest: source, EnvironmentDigest: env})
}

// analyse finishes an analysing attempt: snapshot, one task with the given
// end, completion and a report of the current builder whose body says what
// the builder would: completed, or partial for the review task.
func (e *skipEnv) analyse(o Ownership, run, taskStatus, reason, builder string) {
	e.t.Helper()
	body := `{"run":"` + run + `","status":"completed","limitations":[],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[]}}}`
	if taskStatus != "succeeded" {
		result := "not_succeeded"
		if taskStatus == "skipped_policy" {
			result = "skipped"
		}
		body = `{"run":"` + run + `","status":"partial","limitations":["ai_review_not_performed","required_task_not_succeeded"],"coverage":{"test_status":"not_run",` +
			`"ai_review":{"required_tasks":[{"key":"review.code","task_status":"` + taskStatus + `","result":"` + result + `","reason":"` + reason + `"}]}}}`
	}
	e.publish(o, run, taskStatus, reason, builder, body)
}

// publish finishes an analysing attempt like analyse with the given report
// body; a body with "partial" is a partial report.
func (e *skipEnv) publish(o Ownership, run, taskStatus, reason, builder, reportBody string) {
	e.t.Helper()
	manifest := domain.Digest([]byte("manifest" + run))
	mid := e.artifact(e.n, o, "source_manifest", manifest)
	e.mustEvent(e.n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: mid})
	tasks := e.plan(e.n, o, true, taskDecl{key: "analysis.go"}, taskDecl{key: "review.code"})
	e.move(e.n, o, tasks["analysis.go"], "running", "")
	e.move(e.n, o, tasks["analysis.go"], "succeeded", "")
	e.move(e.n, o, tasks["review.code"], "running", "")
	e.move(e.n, o, tasks["review.code"], taskStatus, reason)
	e.mustEvent(e.n, o, nodeproto.EventRunAdvance, nodeproto.RunAdvancePayload{Status: "finalizing"})
	outcome, status := "succeeded", "completed"
	if taskStatus != "succeeded" {
		outcome = "partial"
	}
	if strings.Contains(reportBody, `"status":"partial"`) {
		status = "partial"
	}
	e.complete(e.n, o, outcome)
	body := []byte(reportBody)
	if _, _, err := e.s.PublishReport(e.ctx, ReportPublication{ReportID: domain.NewID(), RunID: run, AttemptID: o.AttemptID, Epoch: o.Epoch, InputDigest: domain.Digest(body),
		Revision: 1, SchemaVersion: report.SchemaVersion, BuilderVersion: builder, Status: status, QualityVerdict: "inconclusive", Body: body, ExpectRunStatus: domain.RunFinalizing,
		ResultManifestID: e.resultManifest(o)}); err != nil {
		e.t.Fatal(err)
	}
	e.idle(e.n)
}

// skipped completes a skip-decided attempt.
func (e *skipEnv) skipped(o Ownership) Run {
	e.t.Helper()
	reason := nodeproto.ReasonInputsUnchanged
	r, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: nodeproto.OutcomeSkipped, Cleanup: "confirmed", Reason: &reason})
	if err != nil {
		e.t.Fatal(err)
	}
	e.idle(e.n)
	return r
}

// why is the run view's reason the run analysed instead of skipping.
func (e *skipEnv) why(run string) string {
	e.t.Helper()
	v, err := e.s.GetRunView(e.ctx, e.user, run)
	if err != nil {
		e.t.Fatal(err)
	}
	if v.InputsReason == nil {
		return "<none>"
	}
	return *v.InputsReason
}

func decision(r nodeproto.EventResponse) string {
	if r.InputsDecision == nil {
		return "<none>"
	}
	d := *r.InputsDecision
	if r.BasisRunID != nil {
		d += " " + *r.BasisRunID
	}
	return d
}

// TC-490: the second fire with the same source, environment, request and
// settings ends skipped, pointing at the first run; a later fire still
// compares with that analysed run (a skipped run is never a basis); the
// skipped run has no snapshot, task or report, the occurrence stays
// enqueued and the run view and schedule list explain it.
func TestTC490UnchangedScheduledRunIsSkipped(t *testing.T) {
	e := newSkipEnv(t)
	o1, run1 := e.fire()
	if got := decision(e.inputs(o1, sourceA, envA)); got != "analyse" {
		t.Fatalf("first fire: %s", got)
	}
	e.analyse(o1, run1, "succeeded", "", report.BuilderVersion)

	o2, run2 := e.fire()
	if got := decision(e.inputs(o2, sourceA, envA)); got != "skip "+run1 {
		t.Fatalf("second fire: %s", got)
	}
	r := e.skipped(o2)
	if replay, err := e.s.ConfirmCleanupNode(e.ctx, e.n.id, o2); err != nil || replay.Status != domain.RunSkipped || replay.Version != r.Version {
		t.Fatalf("skipped cleanup replay %s %v", replay.Status, err)
	}
	if r.Status != domain.RunSkipped || r.SnapshotID != nil {
		t.Fatalf("skipped run: %+v", r)
	}
	if n := e.count("SELECT count(*) FROM tasks WHERE run_id=$1", run2) + e.count("SELECT count(*) FROM reports WHERE run_id=$1", run2); n != 0 {
		t.Fatalf("a skipped run has no task or report, got %d", n)
	}
	if n := e.count("SELECT count(*) FROM attempts WHERE run_id=$1 AND status='released' AND cleanup_state='confirmed'", run2); n != 1 {
		t.Fatalf("the skipped attempt is released: %d", n)
	}
	if n := e.count("SELECT count(*) FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id WHERE a.run_id=$1 AND c.released_at IS NULL", run2); n != 0 {
		t.Fatalf("the reservation is released: %d", n)
	}
	v, err := e.s.GetRunView(e.ctx, e.user, run2)
	if err != nil {
		t.Fatal(err)
	}
	if v.Skip == nil || v.Skip.BasisRunID != run1 || v.Skip.Reason != "inputs_unchanged" || v.Skip.BasisReportRevision == nil || *v.Skip.BasisReportRevision != 1 || v.LatestReport != nil {
		t.Fatalf("run view: %+v %+v", v.Skip, v.LatestReport)
	}
	items, _, err := e.s.ListSchedules(e.ctx, e.user, e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	last := items[0].LastOccurrence
	if last == nil || last.State != OccurrenceEnqueued || last.RunID == nil || *last.RunID != run2 || last.RunStatus == nil || *last.RunStatus != "skipped" ||
		last.BasisRunID == nil || *last.BasisRunID != run1 || items[0].SkipUnchanged != nil || !items[0].SkipsUnchanged {
		t.Fatalf("schedule list: %+v %+v", items[0], last)
	}

	o3, _ := e.fire()
	if got := decision(e.inputs(o3, sourceA, envA)); got != "skip "+run1 {
		t.Fatalf("third fire compares with the analysed run: %s", got)
	}
	e.skipped(o3)

	// The run history lists the skipped runs with their basis and end; the
	// trend leaves them out (they analysed nothing).
	page, err := e.s.ListProjectRuns(e.ctx, e.user, e.project.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 || page.Items[1].ID != run2 || page.Items[1].Status != domain.RunSkipped || page.Items[1].BasisRunID == nil ||
		*page.Items[1].BasisRunID != run1 || page.Items[1].FinishedAt == nil || page.Items[1].ReportRevision != nil || page.Items[2].BasisRunID != nil {
		t.Fatalf("history: %+v", page.Items)
	}
	w, err := e.s.LoadTrendWindow(e.ctx, e.user, e.project.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Runs) != 1 || w.Runs[0].ID != run1 {
		t.Fatalf("trend: %+v", w.Runs)
	}
	// Retrying a skipped run forces a new run, which is not a scheduled one.
	forced, how, err := e.s.RetryRun(e.ctx, e.user, run2)
	if err != nil || how != RetryNewRun || forced.ID == run2 {
		t.Fatalf("retry: %v %s %v", forced.ID, how, err)
	}
	if n := e.count("SELECT count(*) FROM runs WHERE id=$1 AND schedule_id IS NULL", forced.ID); n != 1 {
		t.Fatal("the forced run is a manual run")
	}
	// The skipped run cannot move again, by the store or by SQL.
	if _, err := e.s.pool.Exec(e.ctx, "UPDATE runs SET status='queued' WHERE id=$1", run2); err == nil {
		t.Fatal("a skipped run is terminal in the database")
	}
}

// TC-491: a changed source, environment, request or project setting
// analyses again, and the changed run becomes the next basis.
func TestTC491ChangedInputsAnalyse(t *testing.T) {
	e := newSkipEnv(t)
	o, run := e.fire()
	e.inputs(o, sourceA, envA)
	if got := e.why(run); got != "basis_missing" {
		t.Fatalf("first fire reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)

	o, run = e.fire()
	if got := decision(e.inputs(o, sourceB, envA)); got != "analyse" {
		t.Fatalf("changed source: %s", got)
	}
	if got := e.why(run); got != "inputs_changed:source" {
		t.Fatalf("changed source reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceB, envB)); got != "analyse" {
		t.Fatalf("changed environment: %s", got)
	}
	if got := e.why(run); got != "inputs_changed:environment" {
		t.Fatalf("changed environment reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	prev := run
	o, _ = e.fire()
	if got := decision(e.inputs(o, sourceB, envB)); got != "skip "+prev {
		t.Fatalf("the changed run is the next basis: %s", got)
	}
	e.skipped(o)

	// A project settings change is a new project revision.
	if _, err := e.s.SetProjectAnalysis(e.ctx, e.user, e.project.ID, domain.AnalysisChoices{RunBuildScripts: true}); err != nil {
		t.Fatal(err)
	}
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceB, envB)); got != "analyse" {
		t.Fatalf("changed settings: %s", got)
	}
	if got := e.why(run); got != "inputs_changed:settings" {
		t.Fatalf("changed settings reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	// The schedule list's last occurrence says the same.
	list, _, err := e.s.ListSchedules(e.ctx, e.user, e.project.ID)
	if err != nil || len(list) != 1 || list[0].LastOccurrence == nil || list[0].LastOccurrence.InputsReason == nil ||
		*list[0].LastOccurrence.InputsReason != "inputs_changed:settings" {
		t.Fatalf("schedule list reason: %+v %v", list, err)
	}
}

// TC-492: never skip on a basis that is not a full, trustworthy result: a
// partial run with a failed or "unavailable" task, a report of another
// builder, a report older than the maximum age; a partial run whose gaps
// the same inputs repeat (a tool not configured) is a basis.
func TestTC492UntrustworthyBasisAnalyses(t *testing.T) {
	e := newSkipEnv(t)
	cases := []struct {
		name, status, reason, builder string
		next                          string
	}{
		{"failed review task", "failed", "model_output_invalid", report.BuilderVersion, "analyse"},
		{"timed-out review task", "timed_out", "model_timeout", report.BuilderVersion, "analyse"},
		{"credential unavailable", "unsupported", "model_credential_unavailable", report.BuilderVersion, "analyse"},
		{"older builder", "succeeded", "", "1", "analyse"},
		{"model reply blocked", "skipped_policy", "policy_blocked", report.BuilderVersion, "analyse"},
		{"registry unreachable", "unsupported", "registry_unreachable", report.BuilderVersion, "analyse"},
		{"call ceiling", "skipped_policy", "leads_slot_not_run", report.BuilderVersion, "analyse"},
		{"unknown reason", "unsupported", "a_reason_nobody_decided", report.BuilderVersion, "analyse"},
		{"tool not configured", "unsupported", "tool_not_configured", report.BuilderVersion, "skip"},
		{"no javac on the node", "unsupported", "javac_unavailable", report.BuilderVersion, "skip"},
	}
	for _, c := range cases {
		o, run := e.fire()
		e.inputs(o, sourceA, envA)
		e.analyse(o, run, c.status, c.reason, c.builder)
		o, run = e.fire()
		got := decision(e.inputs(o, sourceA, envA))
		if c.next == "skip" {
			c.next += " " + e.previousRun(run)
		}
		if got != c.next {
			t.Fatalf("%s: %s, want %s", c.name, got, c.next)
		}
		// The stored reason names the basis's gap (or its other builder).
		want := "basis_task_not_repeatable:" + c.status + ":" + c.reason
		if c.builder != report.BuilderVersion {
			want = "basis_builder_differs"
		}
		if got == "analyse" && e.why(run) != want {
			t.Fatalf("%s reason: %s, want %s", c.name, e.why(run), want)
		}
		if got == "analyse" {
			e.analyse(o, run, "succeeded", "", report.BuilderVersion)
		} else {
			e.skipped(o)
		}
	}
	// A basis report older than the maximum age.
	o, run := e.fire()
	e.inputs(o, sourceA, envA)
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	sqlExec(t, e.s, "ALTER TABLE reports DISABLE TRIGGER reports_immutable")
	sqlExec(t, e.s, "UPDATE reports SET created_at=clock_timestamp()-interval '169 hours' WHERE run_id=$1", run)
	sqlExec(t, e.s, "ALTER TABLE reports ENABLE TRIGGER reports_immutable")
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("basis too old: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	// A basis whose stored body no longer matches its digest (TC-612): the
	// body is not read, and the run analyses.
	sqlExec(t, e.s, "ALTER TABLE reports DROP CONSTRAINT reports_body_digest")
	sqlExec(t, e.s, "ALTER TABLE reports DISABLE TRIGGER reports_immutable")
	sqlExec(t, e.s, `UPDATE reports SET body = body || '\x20'::bytea WHERE run_id=$1`, run)
	sqlExec(t, e.s, "ALTER TABLE reports ENABLE TRIGGER reports_immutable")
	sqlExec(t, e.s, "ALTER TABLE reports ADD CONSTRAINT reports_body_digest CHECK (body_sha256 = encode(sha256(body), 'hex')) NOT VALID")
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" || e.why(run) != "basis_report_not_repeatable:report_unreadable" {
		t.Fatalf("basis with an altered body: %s (%s)", got, e.why(run))
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	// A basis that failed (no report at all) or is still running.
	o, run = e.fire()
	e.inputs(o, sourceA, envA)
	if _, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	e.idle(e.n)
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("failed basis: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
}

func (e *skipEnv) previousRun(run string) string {
	e.t.Helper()
	var prev string
	if err := e.s.pool.QueryRow(e.ctx, `SELECT id::text FROM runs WHERE schedule_id=$1 AND id<>$2 AND status<>'skipped' ORDER BY created_at DESC LIMIT 1`, e.sc.ID, run).Scan(&prev); err != nil {
		e.t.Fatal(err)
	}
	return prev
}

// TC-493: manual runs, retries and schedules with skipping off always
// analyse; a schedule's own choice wins over the service default, and the
// service default applies to a schedule that did not choose.
func TestTC493SkipSwitchesAndManualRuns(t *testing.T) {
	e := newSkipEnv(t)
	o, run := e.fire()
	e.inputs(o, sourceA, envA)
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)

	// A manual run with the same inputs analyses.
	e.enqueue("manual", fullRun)
	c := e.claimOK(e.n, e.n.workers[0], domain.NewID())
	if got := decision(e.inputs(owner(e.n, c), sourceA, envA)); got != "analyse" {
		t.Fatalf("manual run: %s", got)
	}
	if got := e.why(c.Lease.RunID); got != "not_scheduled" {
		t.Fatalf("manual run reason: %s", got)
	}
	e.analyse(owner(e.n, c), c.Lease.RunID, "succeeded", "", report.BuilderVersion)

	admin := Principal{operator: true}
	if _, err := e.s.SetServiceSettings(e.ctx, admin, ServiceSettingsPatch{ScheduleSkipUnchanged: boolp(false)}); err != nil {
		t.Fatal(err)
	}
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("service default off: %s", got)
	}
	if got := e.why(run); got != "switched_off" {
		t.Fatalf("service default off reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	prev := run
	sc, err := e.s.UpdateSchedule(e.ctx, e.user, e.project.ID, e.sc.ID, e.sc.Version, SchedulePatch{SetSkipUnchanged: true, SkipUnchanged: boolp(true)})
	if err != nil {
		t.Fatal(err)
	}
	e.sc = sc
	o, _ = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "skip "+prev {
		t.Fatalf("schedule on over service off: %s", got)
	}
	e.skipped(o)
	if _, err := e.s.SetServiceSettings(e.ctx, admin, ServiceSettingsPatch{ScheduleSkipUnchanged: boolp(true)}); err != nil {
		t.Fatal(err)
	}
	if e.sc, err = e.s.UpdateSchedule(e.ctx, e.user, e.project.ID, e.sc.ID, e.sc.Version, SchedulePatch{SetSkipUnchanged: true, SkipUnchanged: boolp(false)}); err != nil {
		t.Fatal(err)
	}
	if e.sc.SkipsUnchanged || e.sc.SkipUnchanged == nil || *e.sc.SkipUnchanged {
		t.Fatalf("schedule off: %+v", e.sc)
	}
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("schedule off over service on: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
}

// TC-494: the decision is made once per attempt: the same event replays the
// stored answer, another one conflicts, a skipped completion needs a skip
// decision, and a cancel requested after the decision ends the run
// cancelled, not skipped.
func TestTC494SkipDecisionIsRecordedOnce(t *testing.T) {
	e := newSkipEnv(t)
	o, run := e.fire()
	reason := nodeproto.ReasonInputsUnchanged
	if _, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: nodeproto.OutcomeSkipped, Cleanup: "confirmed", Reason: &reason}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("skipped without a decision: %v", err)
	}
	e.inputs(o, sourceA, envA)
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	first := run

	o, run = e.fire()
	raw := []byte(`{"source_digest":"` + sourceA + `","environment_digest":"` + envA + `"}`)
	ev := AttemptEvent{ClientEventID: domain.NewID(), Kind: nodeproto.EventInputsIdentified, Payload: raw}
	a, err := e.s.RecordAttemptEvent(e.ctx, e.n.id, o, ev)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.s.RecordAttemptEvent(e.ctx, e.n.id, o, ev)
	if err != nil || decision(a) != decision(b) || decision(a) != "skip "+first {
		t.Fatalf("replay: %s %s %v", decision(a), decision(b), err)
	}
	if _, err := e.event(e.n, o, nodeproto.EventInputsIdentified, nodeproto.InputsIdentifiedPayload{SourceDigest: sourceB, EnvironmentDigest: envA}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a second report: %v", err)
	}
	if _, err := e.event(e.n, o, nodeproto.EventInputsIdentified, nodeproto.InputsIdentifiedPayload{SourceDigest: "x", EnvironmentDigest: envA}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a malformed digest: %v", err)
	}
	// The stored key and decision cannot be rewritten, not even by SQL.
	if _, err := e.s.pool.Exec(e.ctx, "UPDATE attempts SET inputs_decision='analyse',inputs_basis_run_id=NULL WHERE id=$1", o.AttemptID); err == nil {
		t.Fatal("the decision was rewritten")
	}
	if _, err := e.s.Cancel(e.ctx, e.user, run); err != nil {
		t.Fatal(err)
	}
	r, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: nodeproto.OutcomeSkipped, Cleanup: "confirmed", Reason: &reason})
	if err != nil || r.Status != domain.RunCancelled {
		t.Fatalf("cancel after the decision: %v %v", r.Status, err)
	}
}

// TC-492: a partial report with every task succeeded is partial for a
// reason the tasks do not show; its own limitations and AI review items
// decide, and none of these causes keeps it a basis.
func TestTC492PartialReportWithSucceededTasksAnalyses(t *testing.T) {
	e := newSkipEnv(t)
	partial := func(limitation, review string) string {
		return `{"status":"partial","limitations":["` + limitation + `"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[` + review + `]}}}`
	}
	cases := []struct{ name, body, why string }{
		{"review record refused (lineage)", partial("review_lineage_mismatch", ""), "limitation:review_lineage_mismatch"},
		{"review record rejected", partial("artifact_rejected:review.code", `{"key":"review.code","task_status":"succeeded","result":"result_rejected"}`), "limitation:artifact_rejected"},
		{"required record not decoded", partial("analysis_artifact_missing:analysis.go", ""), "limitation:analysis_artifact_missing"},
		{"AI review result missing", partial("ai_review_partial", `{"key":"review.code","task_status":"succeeded","result":"result_missing"}`), "ai_review:result_missing"},
		{"test result not passed", partial("test_execution_unverified:test.go", ""), "limitation:test_execution_unverified"},
	}
	// The control: the same shape with a repeatable gap is a basis.
	o, run := e.fire()
	e.inputs(o, sourceA, envA)
	e.publish(o, run, "succeeded", "", report.BuilderVersion, partial("static_analysis_gap:rust", ""))
	o, run = e.fire()
	if got, want := decision(e.inputs(o, sourceA, envA)), "skip "+e.previousRun(run); got != want {
		t.Fatalf("repeatable partial report: %s, want %s", got, want)
	}
	e.skipped(o)
	src := sourceB
	for _, c := range cases {
		o, run := e.fire()
		e.inputs(o, src, envA)
		e.publish(o, run, "succeeded", "", report.BuilderVersion, c.body)
		o, run = e.fire()
		if got := decision(e.inputs(o, src, envA)); got != "analyse" {
			t.Fatalf("%s: %s", c.name, got)
		}
		if got, want := e.why(run), "basis_report_not_repeatable:"+c.why; got != want {
			t.Fatalf("%s reason: %s, want %s", c.name, got, want)
		}
		e.analyse(o, run, "succeeded", "", report.BuilderVersion)
		// The next fire compares with that completed run; change the
		// source so the next case starts from a fresh basis.
		src = domain.Digest([]byte(src))
	}
}

// TC-1822, TC-1823, TC-1825: the next scheduled run of the same source analyses again
// after an analysis one of whose stages was cut off, though every task of it
// succeeded and its report names no gap; it is skipped when the stage ended
// as its model said.
func TestScheduleAnalysesAgainAfterACutStage(t *testing.T) {
	e := newSkipEnv(t)
	stages := func(by string) string {
		return `{"status":"partial","builder":{"version":"` + report.BuilderVersion + `"},"limitations":["ai_review_partial"],"coverage":{"test_status":"not_run","ai_review":{"status":"partial","required_tasks":[]}},` +
			`"analysis":{"stages":[{"id":"environment","status":"done","decided_by":"stage_reported"},{"id":"app","status":"partial","decided_by":"` + by + `"}]}}`
	}
	o, run := e.fire()
	e.inputs(o, sourceA, envA)
	e.publish(o, run, "succeeded", "", report.BuilderVersion, stages("stage_cut_short"))
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("after a cut stage: %s", got)
	}
	if got, want := e.why(run), "basis_report_not_repeatable:stage:app:stage_cut_short"; got != want {
		t.Fatalf("reason: %s, want %s", got, want)
	}
	e.publish(o, run, "succeeded", "", report.BuilderVersion, stages("stage_reported"))
	o, run = e.fire()
	if got, want := decision(e.inputs(o, sourceA, envA)), "skip "+e.previousRun(run); got != want {
		t.Fatalf("after a stage the model ended: %s, want %s", got, want)
	}
	e.skipped(o)

	// TC-1825: every stage was done, but screens were looked at without
	// pictures: after a server that was away for a while, and one that takes
	// no more of them.
	unseen := func(why string) string {
		return `{"status":"completed","builder":{"version":"` + report.BuilderVersion + `"},"limitations":["stage_held_without_pictures:` + why + `"],"coverage":{"test_status":"not_run","ai_review":{"status":"completed","required_tasks":[]}}}`
	}
	o, run = e.fire()
	e.inputs(o, sourceB, envA)
	e.publish(o, run, "succeeded", "", report.BuilderVersion, unseen("model_unavailable"))
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceB, envA)); got != "analyse" {
		t.Fatalf("after screens without pictures: %s", got)
	}
	if got, want := e.why(run), "basis_report_not_repeatable:limitation:stage_held_without_pictures"; got != want {
		t.Fatalf("reason: %s, want %s", got, want)
	}
	e.publish(o, run, "succeeded", "", report.BuilderVersion, unseen("model_request_refused"))
	o, run = e.fire()
	if got, want := decision(e.inputs(o, sourceB, envA)), "skip "+e.previousRun(run); got != want {
		t.Fatalf("after pictures the server refused: %s, want %s", got, want)
	}
	e.skipped(o)
}

// TC-494 (never skip): a basis that is still running, a basis analysed
// before inputs were recorded (no key), a basis whose report is gone, a
// rerun on the fixed snapshot, and a webhook run all analyse.
func TestTC494NeverSkipBases(t *testing.T) {
	e := newSkipEnv(t)
	two := 2
	if _, err := e.s.SetSchedulerLimits(e.ctx, nil, &two); err != nil {
		t.Fatal(err)
	}
	// A basis that has a key equal to ours but is still running.
	o1, run1 := e.fire()
	e.inputs(o1, sourceA, envA)
	e.idle(e.n)
	e.fires = e.fires.Add(24 * time.Hour)
	e.setNext(e.sc.ID, e.fires)
	e.materializeAt(e.fires)
	c := e.claimOK(e.n, e.n.workers[1], domain.NewID())
	o2 := owner(e.n, c)
	if got := decision(e.inputs(o2, sourceA, envA)); got != "analyse" {
		t.Fatalf("running basis: %s", got)
	}
	if got := e.why(c.Lease.RunID); got != "basis_not_finished:preparing" {
		t.Fatalf("running basis reason: %s", got)
	}
	e.analyse(o1, run1, "succeeded", "", report.BuilderVersion)
	e.analyse(o2, c.Lease.RunID, "succeeded", "", report.BuilderVersion)

	// A basis analysed before inputs were recorded has no key; it fixed a
	// snapshot without a decision, so its own reason is inputs_unknown.
	o, run := e.fire()
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	if got := e.why(run); got != "inputs_unknown" {
		t.Fatalf("run without inputs reason: %s", got)
	}
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("basis without a key: %s", got)
	}
	if got := e.why(run); got != "basis_key_missing" {
		t.Fatalf("basis without a key reason: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)

	// A basis whose report is gone.
	sqlExec(t, e.s, "ALTER TABLE reports DISABLE TRIGGER reports_immutable")
	sqlExec(t, e.s, "DELETE FROM reports WHERE run_id=$1", run)
	sqlExec(t, e.s, "ALTER TABLE reports ENABLE TRIGGER reports_immutable")
	o, run = e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("basis without a report: %s", got)
	}
	e.analyse(o, run, "succeeded", "", report.BuilderVersion)
	basis := run

	// A rerun of a scheduled run on its fixed snapshot: the first attempt
	// reports other inputs and fails after fixing the snapshot; the retry's
	// attempt reports inputs equal to the basis and still analyses.
	o, run = e.fire()
	e.inputs(o, sourceA, envB)
	manifest := domain.Digest([]byte("manifest" + run))
	mid := e.artifact(e.n, o, "source_manifest", manifest)
	e.mustEvent(e.n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: mid})
	if _, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.GetRun(e.ctx, e.user, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Retry(e.ctx, e.user, run, got.Version); err != nil {
		t.Fatal(err)
	}
	e.idle(e.n)
	c = e.claimOK(e.n, e.n.workers[0], domain.NewID())
	if c.Lease.RunID != run || c.Job.Snapshot == nil {
		t.Fatalf("not the pinned rerun: %+v", c.Lease)
	}
	o = owner(e.n, c)
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" {
		t.Fatalf("pinned rerun against %s: %s", basis, got)
	}
	if _, err := e.s.CompleteAttempt(e.ctx, e.n.id, o, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	e.idle(e.n)

	// A webhook run has no schedule.
	hook, err := transaction(e.ctx, e.s, func(tx pgx.Tx) (Run, error) {
		return enqueueTx(e.ctx, tx, e.user, e.project.ID, "hook", json.RawMessage(fullRun), &RunOrigin{Webhook: true}, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	c = e.claimOK(e.n, e.n.workers[0], domain.NewID())
	if c.Lease.RunID != hook.ID {
		t.Fatalf("claimed %s, want the webhook run", c.Lease.RunID)
	}
	if got := decision(e.inputs(owner(e.n, c), sourceA, envA)); got != "analyse" {
		t.Fatalf("webhook run: %s", got)
	}
}

// A skipped run has no report, so the comparison's default baseline of a
// later run passes over it to the analysed run before it.
func TestComparisonBaselinePassesOverSkippedRuns(t *testing.T) {
	e := newSkipEnv(t)
	o, first := e.fire()
	e.inputs(o, sourceA, envA)
	e.analyse(o, first, "succeeded", "", report.BuilderVersion)
	o, skipped := e.fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "skip "+first {
		t.Fatalf("second fire: %s", got)
	}
	e.skipped(o)
	o, third := e.fire()
	e.inputs(o, sourceB, envA)
	e.analyse(o, third, "succeeded", "", report.BuilderVersion)
	ref, err := e.s.DefaultBaseline(e.ctx, e.user, third)
	if err != nil || ref == nil || ref.RunID != first {
		t.Fatalf("baseline %+v %v; skipped run %s", ref, err, skipped)
	}
}

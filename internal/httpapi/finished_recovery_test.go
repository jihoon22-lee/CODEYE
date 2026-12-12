package httpapi

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/reportsvc"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// A run whose tasks all finished but whose node could not confirm the
// cleanup (A140), over real HTTP and PostgreSQL. Skips (NOT executed)
// without CODEYE_TEST_DATABASE_URL.

func (e *env) openReservations(attempt string) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), "SELECT count(*) FROM capacity_reservations WHERE attempt_id=$1 AND released_at IS NULL", attempt).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) projectRuns(project string) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), "SELECT count(*) FROM runs WHERE project_id=$1", project).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) onConfirm(a attemptRun) string {
	e.t.Helper()
	v := e.do("GET", "/api/v1/runs/"+a.runID, nil, a.f.user.o()).want(e.t, 200, "")
	rec, _ := v.body["recovery"].(map[string]any)
	if rec == nil {
		e.t.Fatalf("no recovery object: %s", v.raw)
	}
	return rec["on_confirm"].(string)
}

func reportLimitations(r resp) []string {
	var out []string
	l, _ := r.body["limitations"].([]any)
	for _, x := range l {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// TC-1182: the report of a finished attempt whose cleanup is uncertain is
// published at once with the cleanup_uncertain limitation and is readable;
// the run stays recovery_required (its version moves), keeps its node
// reservation, and the run view says confirming ends it (on_confirm finish).
func TestFinishedRunWithUncertainCleanupPublishesAndWaits(t *testing.T) {
	e := newEnv(t)
	a := e.drive(nil, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	ctx := context.Background()
	s, before := e.runStatus(a.runID)
	if s != "recovery_required" {
		t.Fatalf("run %s after an uncertain cleanup", s)
	}
	reserved := e.openReservations(a.attemptID)
	if reserved == 0 {
		t.Fatal("the claim left no reservation to hold")
	}
	if ids, err := e.store.PendingReports(ctx, 10); err != nil || !slices.Contains(ids, a.runID) {
		t.Fatalf("pending %v %v", ids, err)
	}
	if got := e.onConfirm(a); got != postgres.RecoveryOnConfirmFinish {
		t.Fatalf("on_confirm %q", got)
	}
	if out, err := e.srv.publisher.PublishRun(ctx, a.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish %s %v", out, err)
	}
	s, after := e.runStatus(a.runID)
	if s != "recovery_required" || after <= before {
		t.Fatalf("run %s version %d->%d after publication", s, before, after)
	}
	if e.openReservations(a.attemptID) != reserved {
		t.Fatal("publication released the reservation")
	}
	r := e.do("GET", "/api/v1/runs/"+a.runID+"/report", nil, a.f.user.o()).want(t, 200, "")
	if r.body["status"] != "partial" || !slices.Contains(reportLimitations(r), "cleanup_uncertain") {
		t.Fatalf("report %s", r.raw)
	}
	v := e.do("GET", "/api/v1/runs/"+a.runID, nil, a.f.user.o()).want(t, 200, "")
	if rep, _ := v.body["report"].(map[string]any); rep == nil || rep["revision"] != float64(1) || v.body["status"] != "recovery_required" {
		t.Fatalf("run view %s", v.raw)
	}
	if n, err := e.srv.publisher.Reconcile(ctx); err != nil || n != 0 {
		t.Fatalf("published again: %d %v", n, err)
	}
	// Nothing keyed on the run status treats it as finished: no retry, no
	// project deletion.
	e.do("POST", "/api/v1/runs/"+a.runID+"/retry", nil, a.f.user.o()).want(t, 409, "RUN_NOT_FINISHED")
	e.do("DELETE", "/api/v1/projects/"+a.f.projectID, nil, a.f.user.o()).want(t, 409, "PROJECT_HAS_ACTIVE_RUNS")
	// The waiting run still holds its project: the next run is not handed
	// to a fresh node.
	next := e.do("POST", "/api/v1/projects/"+a.f.projectID+"/runs", map[string]any{"profile": "deep-review", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}},
		opts{cookie: a.f.user.cookie, csrf: a.f.user.csrf, idem: domain.NewID()}).want(t, 202, "")
	node, worker := e.enrollNode(a.f.root.ID), domain.NewID()
	caps := []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.LocalSourceCapability(a.f.root.ID)}
	e.node("POST", "/api/v1/nodes/"+node.NodeID+"/heartbeat", heartbeatBody([]string{worker}, caps), nreq{secret: node.NodeSecret}).want(t, 200, "")
	e.node("POST", "/api/v1/nodes/"+node.NodeID+"/claims", nodeproto.ClaimRequest{WorkerID: worker}, nreq{secret: node.NodeSecret, header: map[string]string{"Idempotency-Key": domain.NewID()}}).want(t, 204, "")
	if w := e.do("GET", "/api/v1/runs/"+next.body["id"].(string), nil, a.f.user.o()).want(t, 200, ""); !strings.Contains(string(w.raw), `"waiting_reason":"project_limit"`) {
		t.Fatalf("next run %s", w.raw)
	}
}

// TC-1183: confirming the cleanup of a finished attempt ends the run with
// the published report's status, nothing runs again (retry finished), and
// the reservation ends only now; confirming before publication leaves the run
// finalizing until the publisher settles it.
func TestConfirmingFinishedRunEndsWithItsReport(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	confirm := map[string]bool{"cleanup_confirmed": true}

	a := e.drive(nil, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	if out, err := e.srv.publisher.PublishRun(ctx, a.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish %s %v", out, err)
	}
	r := e.do("POST", "/api/v1/runs/"+a.runID+"/recover", confirm, a.f.user.o()).want(t, 200, "")
	if r.body["retry"] != "finished" || r.body["id"] != a.runID || r.body["status"] != "partial" || r.body["attempt_id"] != a.attemptID {
		t.Fatalf("answer %s", r.raw)
	}
	if s, _ := e.runStatus(a.runID); s != "partial" || e.projectRuns(a.f.projectID) != 1 || e.openReservations(a.attemptID) != 0 {
		t.Fatalf("run %s, %d runs, %d open reservations", s, e.projectRuns(a.f.projectID), e.openReservations(a.attemptID))
	}
	var reports int
	_ = e.pool.QueryRow(ctx, "SELECT count(*) FROM reports WHERE run_id=$1", a.runID).Scan(&reports)
	if reports != 1 {
		t.Fatalf("%d reports", reports)
	}
	e.do("POST", "/api/v1/runs/"+a.runID+"/recover", confirm, a.f.user.o()).want(t, 409, "RUN_NOT_RECOVERY_REQUIRED")

	b := e.drive(&a.f, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	r = e.do("POST", "/api/v1/runs/"+b.runID+"/recover", confirm, b.f.user.o()).want(t, 200, "")
	if r.body["retry"] != "finished" || r.body["status"] != "finalizing" {
		t.Fatalf("answer before publication %s", r.raw)
	}
	if out, err := e.srv.publisher.PublishRun(ctx, b.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish after confirmation %s %v", out, err)
	}
	if s, _ := e.runStatus(b.runID); s != "partial" || e.projectRuns(b.f.projectID) != 2 {
		t.Fatalf("run %s", s)
	}
	rep := e.do("GET", "/api/v1/runs/"+b.runID+"/report", nil, b.f.user.o()).want(t, 200, "")
	if !slices.Contains(reportLimitations(rep), "cleanup_uncertain") {
		t.Fatalf("the late report forgot the uncertain cleanup: %s", rep.raw)
	}

	// An archived project's finished run ends the same way.
	c := e.drive(&a.f, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	e.do("PUT", "/api/v1/projects/"+a.f.projectID+"/archived", map[string]bool{"archived": true}, a.f.user.o()).want(t, 200, "")
	if out, err := e.srv.publisher.PublishRun(ctx, c.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish in an archived project %s %v", out, err)
	}
	r = e.do("POST", "/api/v1/runs/"+c.runID+"/recover", confirm, c.f.user.o()).want(t, 200, "")
	if r.body["retry"] != "finished" || r.body["status"] != "partial" || e.projectRuns(a.f.projectID) != 3 {
		t.Fatalf("archived answer %s", r.raw)
	}
}

// TC-1183: the node's own later confirmation of the cleanup ends a finished
// run the same way (finalizing, then the report), not as failed.
func TestNodeConfirmedCleanupEndsFinishedRun(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.drive(nil, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	run, err := e.store.ConfirmCleanupNode(ctx, a.node.NodeID, postgres.Ownership{AttemptID: a.attemptID, NodeID: a.node.NodeID, WorkerID: a.worker, Epoch: 1})
	if err != nil || run.Status != "finalizing" {
		t.Fatalf("node confirmation %s %v", run.Status, err)
	}
	if run, err = e.store.ConfirmCleanupNode(ctx, a.node.NodeID, postgres.Ownership{AttemptID: a.attemptID, NodeID: a.node.NodeID, WorkerID: a.worker, Epoch: 1}); err != nil {
		t.Fatalf("replayed node confirmation: %v", err)
	}
	if out, err := e.srv.publisher.PublishRun(ctx, a.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish %s %v", out, err)
	}
	if s, _ := e.runStatus(a.runID); s != "partial" || e.projectRuns(a.f.projectID) != 1 {
		t.Fatalf("run %s", s)
	}
}

// TC-1190: when only the agent's journal made the cleanup uncertain, the
// worker's result manifest says confirmed and the builder would refuse it
// against the uncertain attempt. The report then waits for the confirmation
// (no report, no rejection, on_confirm stays finish) and is built from the
// full manifest once the run is finalizing.
func TestFinishedRunWhoseManifestClaimsCleanupWaitsToPublish(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.drive(nil, driveOpts{taskStatus: "succeeded", cleanup: "uncertain", manifestCleanup: "confirmed"})
	for range 2 {
		if out, err := e.srv.publisher.PublishRun(ctx, a.runID); err != nil || out != reportsvc.OutcomeSkipped {
			t.Fatalf("publish %s %v", out, err)
		}
	}
	var reports, rejections int
	_ = e.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM reports WHERE run_id=$1),(SELECT count(*) FROM report_rejections WHERE run_id=$1)", a.runID).Scan(&reports, &rejections)
	if reports != 0 || rejections != 0 {
		t.Fatalf("reports %d rejections %d", reports, rejections)
	}
	if got := e.onConfirm(a); got != postgres.RecoveryOnConfirmFinish {
		t.Fatalf("on_confirm %q", got)
	}
	r := e.do("POST", "/api/v1/runs/"+a.runID+"/recover", map[string]bool{"cleanup_confirmed": true}, a.f.user.o()).want(t, 200, "")
	if r.body["retry"] != "finished" || r.body["status"] != "finalizing" {
		t.Fatalf("answer %s", r.raw)
	}
	if out, err := e.srv.publisher.PublishRun(ctx, a.runID); err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publish after confirmation %s %v", out, err)
	}
	rep := e.do("GET", "/api/v1/runs/"+a.runID+"/report?include_code=true", nil, a.f.user.o()).want(t, 200, "")
	if len(rep.body["observations"].([]any)) != 5 || slices.Contains(reportLimitations(rep), "cleanup_uncertain") {
		t.Fatalf("report %s", rep.raw)
	}
	if s, _ := e.runStatus(a.runID); s != "partial" || e.projectRuns(a.f.projectID) != 1 {
		t.Fatalf("run %s", s)
	}
}

// TC-1184: without results there is nothing to end the run with: a failed
// outcome is not published while it waits and its confirmation queues the
// work again (on_confirm retry); a refused report also keeps the retry.
func TestRecoveryWithoutResultsStillRetries(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	confirm := map[string]bool{"cleanup_confirmed": true}

	// Both runs are driven before either is queued again, so each claim
	// takes the run it drives; the waiting run holds its project, so the
	// second is in another project of the same source root.
	a := e.drive(nil, driveOpts{taskStatus: "failed", cleanup: "uncertain"})
	other := e.newUser()
	if err := e.store.GrantSourceRoot(ctx, a.f.root.ID, other.id); err != nil {
		t.Fatal(err)
	}
	p := e.do("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "local", "source_root_id": a.f.root.ID, "relative_path": "."}}, other.o()).want(t, 201, "")
	b := e.drive(&nodeFixture{user: other, root: a.f.root, projectID: p.body["id"].(string)}, driveOpts{taskStatus: "succeeded", cleanup: "uncertain"})
	if s, _ := e.runStatus(a.runID); s != "recovery_required" {
		t.Fatalf("run %s", s)
	}
	if ids, _ := e.store.PendingReports(ctx, 10); slices.Contains(ids, a.runID) {
		t.Fatal("a failed attempt is published while it waits")
	}
	if got := e.onConfirm(a); got != postgres.RecoveryOnConfirmRetry {
		t.Fatalf("on_confirm %q", got)
	}

	path := filepath.Join(e.artifacts, "sha256", b.sourceManifestSHA[:2], b.sourceManifestSHA)
	raw, _ := os.ReadFile(path)
	raw[len(raw)-2] ^= 1
	_ = os.Chmod(path, 0o600)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := e.srv.publisher.PublishRun(ctx, b.runID); err != nil || out != reportsvc.OutcomeRejected {
		t.Fatalf("publish %s %v", out, err)
	}
	if s, _ := e.runStatus(b.runID); s != "recovery_required" {
		t.Fatalf("a refused report moved the waiting run: %s", s)
	}
	if got := e.onConfirm(b); got != postgres.RecoveryOnConfirmRetry {
		t.Fatalf("on_confirm after a refused report %q", got)
	}

	for _, x := range []attemptRun{a, b} {
		r := e.do("POST", "/api/v1/runs/"+x.runID+"/recover", confirm, x.f.user.o()).want(t, 202, "")
		if r.body["retry"] == "finished" || r.body["status"] != "queued" {
			t.Fatalf("answer %s", r.raw)
		}
	}
}

package postgres

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/progress"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Requests as versions before the staged analysis stored them.
const (
	replacedRun      = `{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`
	replacedTestRun  = `{"profile":"with-tests","source_policy":"latest_at_acquire","scope":{"kind":"full","review_coverage":"extended"}}`
	replacedPathsRun = `{"profile":"focused","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src"]}}`
)

// startReplaced leases the queued run r to a worker of n, which a claim no
// longer does for a replaced analysis, and fixes its snapshot.
func (e *nodeEnv) startReplaced(n testNode, worker string, r Run) Ownership {
	e.t.Helper()
	l, err := e.s.BeginAttempt(e.ctx, r.ID, n.id, worker, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	o := Ownership{AttemptID: l.ID, NodeID: l.NodeID, WorkerID: l.WorkerID, Epoch: l.Epoch}
	manifest := domain.Digest([]byte(r.ID))
	e.mustEvent(n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: e.artifact(n, o, "source_manifest", manifest)})
	return o
}

func (e *nodeEnv) endReplacedRuns() int {
	e.t.Helper()
	n, err := e.s.CancelReplacedRuns(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *nodeEnv) request(run string) string {
	e.t.Helper()
	var raw json.RawMessage
	if err := e.s.pool.QueryRow(e.ctx, "SELECT request FROM runs WHERE id=$1", run).Scan(&raw); err != nil {
		e.t.Fatal(err)
	}
	canonical, err := domain.CanonicalJSON(raw)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(canonical)
}

// TC-1787: queued runs of a replaced analysis end cancelled with the reason,
// whether there is no node, an old node that still offers them or a paused
// pool; a run a node works on ends there; the staged runs keep waiting.
func TestReplacedRunsEndInTheQueue(t *testing.T) {
	e := newStageEnv(t)
	first := e.enqueue("first", replacedRun)
	if n := e.endReplacedRuns(); n != 1 {
		t.Fatalf("without a node: %d runs ended", n)
	}

	old := e.enroll("old", e.root.ID)
	e.beat(old, hb(old.workers, "idle", []string{nodeproto.AnalysisCapability(domain.ProfileDeepReview), nodeproto.AnalysisCapability(domain.ProfileWithTests), nodeproto.LocalSourceCapability(e.root.ID)}))
	working := e.enqueue("working", replacedRun)
	o := e.startReplaced(old, old.workers[0], working)
	pinned := e.enqueue("pinned", replacedTestRun)
	op := e.startReplaced(old, old.workers[1], pinned)
	tasks := e.plan(old, op, true, taskDecl{"vet", string(domain.StageStaticAnalysis)}, taskDecl{"review", string(domain.StageCodeReview)})
	e.move(old, op, tasks["vet"], "running", "")
	failed, err := e.s.FinishAttempt(e.ctx, op, "failed", "confirmed")
	if err != nil {
		t.Fatal(err)
	}
	// Queued again on its snapshot, as a retry before the replacement did.
	if _, err := transaction(e.ctx, e.s, func(tx pgx.Tx) (bool, error) { return true, requeuePinned(e.ctx, tx, &failed) }); err != nil {
		t.Fatal(err)
	}
	waiting := e.enqueue("waiting", replacedPathsRun)
	e.beat(old, hb(old.workers, "idle", []string{nodeproto.AnalysisCapability(domain.ProfileDeepReview), nodeproto.AnalysisCapability(domain.ProfileWithTests), nodeproto.AnalysisCapability(domain.ProfileFocused), nodeproto.LocalSourceCapability(e.root.ID)}))
	e.noClaim(old, old.workers[1], "k1")
	staged := e.enqueue("staged", fullRun)
	e.policy(PoolPolicyUpdate{MaxWorkers: intp(0)})
	if n := e.endReplacedRuns(); n != 2 {
		t.Fatalf("%d runs ended", n)
	}
	if n := e.endReplacedRuns(); n != 0 {
		t.Fatalf("a second pass ended %d runs", n)
	}
	for _, r := range []Run{first, pinned, waiting} {
		v, err := e.s.GetRunView(e.ctx, e.user, r.ID)
		if err != nil || v.Status != domain.RunCancelled || v.WaitingReason != nil {
			t.Fatalf("run %+v %v", v.Run, err)
		}
		if s := stageOf(t, v.Stages.View, progress.KeySource); s.State != progress.Cancelled || !slices.Equal(s.Reasons, []string{nodeproto.ReasonProfileReplaced}) {
			t.Fatalf("source stage %+v", s)
		}
	}
	if n := e.count("SELECT count(*) FROM tasks WHERE run_id=$1 AND status='cancelled' AND reason='profile_replaced' AND finished_at IS NOT NULL", pinned.ID); n != 2 {
		t.Fatalf("%d tasks of the pinned run ended", n)
	}
	for id, want := range map[string]domain.RunStatus{working.ID: domain.RunPreparing, staged.ID: domain.RunQueued} {
		if r, err := e.s.GetRun(e.ctx, e.user, id); err != nil || r.Status != want {
			t.Fatalf("run %+v %v, want %s", r, err, want)
		}
	}
	// The run the node held ends there and is not queued again.
	if r, err := e.s.FinishAttempt(e.ctx, o, "failed", "confirmed"); err != nil || r.Status != domain.RunFailed {
		t.Fatal(r, err)
	}
	// A cancellation a person asked for has no such reason.
	if _, _, err := e.s.CancelRun(e.ctx, e.user, staged.ID); err != nil {
		t.Fatal(err)
	}
	if s := stageOf(t, e.runStages(staged.ID).View, progress.KeySource); s.State != progress.Cancelled || len(s.Reasons) != 0 {
		t.Fatalf("source stage %+v", s)
	}
}

// TC-1788: running a run of a replaced analysis again makes a staged run of
// the same scope, even when a node still holds its snapshot; the stored
// request of the old run stays, and a retry made before the replacement does
// not get in the way.
func TestReplacedRunIsRunAgainByStages(t *testing.T) {
	e := newStageEnv(t)
	n := e.enroll("a", e.root.ID)
	e.idle(n)
	r := e.enqueue("held", replacedTestRun)
	o := e.startReplaced(n, n.workers[0], r)
	failed, err := e.s.FinishAttempt(e.ctx, o, "failed", "confirmed")
	if err != nil || failed.SnapshotID == nil {
		t.Fatal(failed, err)
	}
	if _, err := e.s.Retry(e.ctx, e.user, r.ID, failed.Version); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("queued again on its snapshot: %v", err)
	}
	earlier := e.enqueue("retry:"+r.ID+":"+strconv.FormatInt(failed.Version, 10), replacedTestRun)
	if e.endReplacedRuns() != 1 {
		t.Fatal("the earlier retry still waits")
	}
	next, how, err := e.s.RetryRun(e.ctx, e.user, r.ID)
	if err != nil || how != RetryNewRun || next.ID == r.ID || next.ID == earlier.ID || next.Status != domain.RunQueued || next.SnapshotID != nil {
		t.Fatal(next, how, err)
	}
	if got, want := e.request(next.ID), `{"profile":"stages","scope":{"kind":"full","review_coverage":"extended"},"source_policy":"latest_at_acquire"}`; got != want {
		t.Fatalf("request %s, want %s", got, want)
	}
	if again, _, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || again.ID != next.ID {
		t.Fatalf("a repeated retry made %+v %v", again, err)
	}
	if got := e.request(r.ID); got != `{"profile":"with-tests","scope":{"kind":"full","review_coverage":"extended"},"source_policy":"latest_at_acquire"}` {
		t.Fatalf("the old run's request became %s", got)
	}
	if c := e.claimOK(n, n.workers[1], "k"); c.Lease.RunID != next.ID || c.Job.Profile != domain.ProfileStages {
		t.Fatalf("claimed %+v", c.Lease)
	}
	paths := e.enqueue("paths", replacedPathsRun)
	if e.endReplacedRuns() != 1 {
		t.Fatal("the run still waits")
	}
	if next, _, err = e.s.RetryRun(e.ctx, e.user, paths.ID); err != nil || e.request(next.ID) != `{"profile":"stages","scope":{"kind":"paths","paths":["src"]},"source_policy":"latest_at_acquire"}` {
		t.Fatalf("%+v %v", next, err)
	}
}

// TC-1790: the first staged analysis of a project has no earlier one to
// compare with, whatever reports its replaced analyses left; the second
// compares with the first.
func TestFirstStagedAnalysisHasNoBaseline(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	found := func(run string) []byte {
		return reportBody(t, run, report.BuilderVersion, "succeeded", []string{"a.go"}, reportFinding("f-"+run[:8], "a.go", 5))
	}
	e.idle(e.node)
	old := e.enqueue("old", replacedRun)
	o := e.startReplaced(e.node, e.node.workers[0], old)
	e.finishWithReport(o, old.ID, report.BuilderVersion, found(old.ID))
	if got := states(e.runStages(old.ID).View); got != "recorded:source=succeeded,environment=no_tasks,documents=no_tasks,static_analysis=succeeded,code_review=no_tasks,report=succeeded" {
		t.Fatalf("the replaced analysis is shown as %s", got)
	}
	first := e.runWithReport(p, "first", fullRun, report.BuilderVersion, found)
	if ref, err := e.s.DefaultBaseline(e.ctx, e.user, first); err != nil || ref != nil {
		t.Fatalf("compared with %+v %v", ref, err)
	}
	second := e.runWithReport(p, "second", fullRun, report.BuilderVersion, found)
	if ref, err := e.s.DefaultBaseline(e.ctx, e.user, second); err != nil || ref == nil || ref.RunID != first {
		t.Fatalf("compared with %+v %v, want %s", ref, err, first)
	}
}

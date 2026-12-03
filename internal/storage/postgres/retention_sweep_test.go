package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Periodic retention over real PostgreSQL (docs/OPERATIONS.md#보존-정리,
// decision A98, TC-505..TC-508). Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.

// TC-505: report mode counts and changes nothing; apply marks at most the
// batch, queues each content once, writes a system audit row and leaves the
// rest for the next pass; a run still waiting for its report keeps its
// artifacts; a queued file still referenced is kept, the others are removed
// once, and nothing is removed while a backup holds the file lock.
func TestRetentionSweepBoundsAndRespectsReferences(t *testing.T) {
	e := newHistoryEnv(t)
	n := e.node
	// A failed run without a fixed snapshot: its raw output is a candidate.
	e.idle(n)
	e.enqueue("r1", deepReview)
	o := owner(n, e.claimOK(n, n.workers[0], "k1"))
	a1 := domain.Digest([]byte("stdout one"))
	a2 := domain.Digest([]byte("stdout two"))
	a3 := domain.Digest([]byte("stdout three"))
	for _, sha := range []string{a1, a2, a3} {
		e.artifact(n, o, "stdout", sha)
	}
	e.artifact(n, o, "observations", domain.Digest([]byte("observations")))
	if _, err := e.s.CompleteAttempt(e.ctx, n.id, o, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	// A cancelled run on a fixed snapshot whose report the publisher has not
	// written yet: its artifacts stay.
	e.enqueue("r2", deepReview)
	e.idle(n)
	o2, pending := e.startRun(n, n.workers[0])
	waiting := domain.Digest([]byte("waiting for its report"))
	e.artifact(n, o2, "stdout", waiting)
	e.endRun(pending)
	e.idle(n)
	if _, err := e.s.CompleteAttempt(e.ctx, n.id, o2, Completion{Outcome: "cancelled", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	if ids, err := e.s.PendingReports(e.ctx, 10); err != nil || len(ids) != 1 || ids[0] != pending {
		t.Fatalf("fixture: pending %v %v", ids, err)
	}
	backdateArtifacts(t, e.s, 40*24*time.Hour)
	age := 30 * 24 * time.Hour

	b, err := e.s.SweepArtifacts(e.ctx, RetentionReport, age, 100)
	if err != nil || b.Candidates != 3 || b.Marked != 0 || b.More {
		t.Fatalf("report %+v %v", b, err)
	}
	if e.count("SELECT count(*) FROM artifacts WHERE content_removed_at IS NOT NULL") != 0 || e.count("SELECT count(*) FROM retention_files") != 0 {
		t.Fatal("report mode changed something")
	}
	b, err = e.s.SweepArtifacts(e.ctx, RetentionApply, age, 2)
	if err != nil || b.Candidates != 2 || b.Marked != 2 || b.Queued != 2 || !b.More {
		t.Fatalf("first apply %+v %v", b, err)
	}
	if n := e.count("SELECT count(*) FROM audit_events WHERE action='storage.retention_applied' AND actor_kind='system' AND (detail->>'artifacts_removed')::int=2"); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
	b, err = e.s.SweepArtifacts(e.ctx, RetentionApply, age, 2)
	if err != nil || b.Marked != 1 || b.More {
		t.Fatalf("second apply %+v %v", b, err)
	}
	if b, err := e.s.SweepArtifacts(e.ctx, RetentionApply, age, 2); err != nil || b.Candidates != 0 {
		t.Fatalf("nothing left %+v %v", b, err)
	}
	var removedAt *time.Time
	if err := e.s.pool.QueryRow(e.ctx, "SELECT content_removed_at FROM artifacts WHERE sha256=$1", waiting).Scan(&removedAt); err != nil || removedAt != nil {
		t.Fatalf("the run waiting for its report lost its artifact: %v %v", removedAt, err)
	}
	// a2 is uploaded again by a new run before its file goes: kept.
	e.idle(n)
	e.enqueue("r3", deepReview)
	o3 := owner(n, e.claimOK(n, n.workers[0], "k3"))
	e.artifact(n, o3, "stdout", a2)

	files := newFileLog()
	err = e.s.WithBackupPoint(e.ctx, func(BackupPoint) error {
		r, err := e.s.ReclaimRetentionFiles(e.ctx, files.remove, 10)
		if err != nil || !r.Blocked || r.BlockedBy != FilesBusyBackup || r.Removed != 0 {
			return errors.New("not blocked by the backup")
		}
		return nil
	})
	if err != nil || len(files.removed) != 0 {
		t.Fatalf("under a backup: %v %v", err, files.removed)
	}
	files.fail[a3] = true
	r, err := e.s.ReclaimRetentionFiles(e.ctx, files.remove, 10)
	if err != nil || r.Removed != 1 || r.Kept != 1 || r.Failed != 1 || files.removed[a1] != 1 || files.removed[a2] != 0 {
		t.Fatalf("reclaim %+v %v %v", r, err, files.removed)
	}
	// The failed file stays queued and the next pass tries it again.
	delete(files.fail, a3)
	if r, err := e.s.ReclaimRetentionFiles(e.ctx, files.remove, 10); err != nil || r.Removed != 1 || files.removed[a3] != 1 {
		t.Fatalf("second reclaim %+v %v", r, err)
	}
	if e.count("SELECT count(*) FROM retention_files") != 0 {
		t.Fatal("queue not empty")
	}
}

// TC-506: one controller sweep per period across controllers; a sweep that
// stopped at its bound is followed soon; an abandoned one is closed as
// interrupted; the overview shows the latest controller and node sweeps.
func TestControllerSweepIsDueOncePerPeriod(t *testing.T) {
	e := newNodeEnv(t)
	every, age := 24*time.Hour, 30*24*time.Hour
	if _, _, err := e.s.BeginControllerSweep(e.ctx, RetentionOff, age, every); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("off mode: %v", err)
	}
	id, ok, err := e.s.BeginControllerSweep(e.ctx, RetentionApply, age, every)
	if err != nil || !ok {
		t.Fatalf("first %v %v", ok, err)
	}
	second := restartStore(t, e.s)
	if _, ok, err := second.BeginControllerSweep(e.ctx, RetentionReport, age, every); err != nil || ok {
		t.Fatalf("second controller while one is open: %v %v", ok, err)
	}
	if err := e.s.FinishSweep(e.ctx, id, SweepResult{Outcome: SweepSucceeded, Candidates: 3, CandidateBytes: 30, More: true, Detail: map[string]int64{"raw_rows": 3}}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.FinishSweep(e.ctx, id, SweepResult{Outcome: SweepSucceeded}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("finish twice: %v", err)
	}
	if _, ok, _ := second.BeginControllerSweep(e.ctx, RetentionReport, age, every); ok {
		t.Fatal("a stopped sweep was followed at once")
	}
	sqlExec(t, e.s, "UPDATE retention_sweeps SET finished_at=finished_at-interval '2 minutes' WHERE id=$1", id)
	id2, ok, err := second.BeginControllerSweep(e.ctx, RetentionReport, age, every)
	if err != nil || !ok {
		t.Fatalf("follow-up %v %v", ok, err)
	}
	// A report sweep that stopped at its bound waits for the period (it
	// would count the same rows again).
	if err := second.FinishSweep(e.ctx, id2, SweepResult{Outcome: SweepSucceeded, More: true}); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, e.s, "UPDATE retention_sweeps SET finished_at=finished_at-interval '2 minutes' WHERE id=$1", id2)
	if _, ok, _ := e.s.BeginControllerSweep(e.ctx, RetentionReport, age, every); ok {
		t.Fatal("due again within the period")
	}
	// Started long ago and never finished: closed as interrupted, a new one runs.
	sqlExec(t, e.s, "UPDATE retention_sweeps SET started_at=started_at-interval '2 days'")
	id3, ok, err := e.s.BeginControllerSweep(e.ctx, RetentionApply, age, every)
	if err != nil || !ok {
		t.Fatalf("after a day %v %v", ok, err)
	}
	sqlExec(t, e.s, "UPDATE retention_sweeps SET started_at=started_at-interval '2 hours' WHERE id=$1", id3)
	if _, ok, err := e.s.BeginControllerSweep(e.ctx, RetentionApply, age, every); err != nil || ok {
		t.Fatalf("an interrupted sweep made the next one due at once: %v %v", ok, err)
	}
	if n := e.count("SELECT count(*) FROM retention_sweeps WHERE id=$1 AND outcome='interrupted' AND reason='controller_stopped'", id3); n != 1 {
		t.Fatalf("interrupted rows %d", n)
	}
	a := e.enroll("a", e.root.ID)
	now := time.Now().UTC()
	in := NodeSweep{Mode: RetentionApply, OlderThan: age, StartedAt: now.Add(-time.Second), FinishedAt: now,
		Result: SweepResult{Outcome: SweepPartial, Reason: "snapshots_in_use", Candidates: 2, Removed: 1, RemovedBytes: 100, Detail: map[string]int64{"workspace": 1}}}
	if err := e.s.RecordNodeSweep(e.ctx, a.id, in); err != nil {
		t.Fatal(err)
	}
	bad := in
	bad.Result.Detail = map[string]int64{"Bad Key": 1}
	if err := e.s.RecordNodeSweep(e.ctx, a.id, bad); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad detail: %v", err)
	}
	o, err := e.s.RetentionOverview(e.ctx)
	if err != nil || o.Controller == nil || o.Controller.ID != id3 || len(o.Nodes) != 1 || o.Nodes[0].Removed != 1 || o.Nodes[0].NodeName == nil || *o.Nodes[0].NodeName != "a" {
		t.Fatalf("overview %+v %v", o, err)
	}
}

// TC-507: a node may remove a snapshot copy only when no unfinished run
// needs it; a released copy is no longer a place a retry is pinned to, so
// the retry acquires the source anew.
func TestReleaseNodeSnapshots(t *testing.T) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	// A failed run whose snapshot the node holds (it could retry on it).
	r, o := e.expiredOnNode(a, "r1")
	if _, err := e.s.ConfirmCleanupNode(e.ctx, a.id, o); err != nil {
		t.Fatal(err)
	}
	var digest string
	if err := e.s.pool.QueryRow(e.ctx, "SELECT s.manifest_digest FROM runs r JOIN snapshots s ON s.id=r.snapshot_id WHERE r.id=$1", r.ID).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	unknown := domain.Digest([]byte("never seen"))
	// Queued again on its own snapshot: needed.
	e.idle(a)
	if next, how, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || how != RetrySameRun || next.ID != r.ID {
		t.Fatalf("retry %v %v %v", next, how, err)
	}
	got, err := e.s.ReleaseNodeSnapshots(e.ctx, a.id, []string{digest, unknown})
	if err != nil || len(got) != 1 || got[0] != unknown {
		t.Fatalf("release while a retry needs it: %v %v", got, err)
	}
	e.endRun(r.ID)
	got, err = e.s.ReleaseNodeSnapshots(e.ctx, a.id, []string{digest})
	if err != nil || len(got) != 1 || got[0] != digest {
		t.Fatalf("release %v %v", got, err)
	}
	if n := e.count("SELECT count(*) FROM snapshot_locations WHERE node_id=$1", a.id); n != 0 {
		t.Fatalf("locations left %d", n)
	}
	// The next retry runs as a new run (no node holds the snapshot).
	e.idle(a)
	if _, how, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || how != RetryNewRun {
		t.Fatalf("retry after release %v %v", how, err)
	}
	if _, err := e.s.ReleaseNodeSnapshots(e.ctx, a.id, []string{"not-a-digest"}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad digest %v", err)
	}
}

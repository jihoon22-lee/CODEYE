package postgres

import (
	"slices"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// A node's snapshot release against a retry on the same snapshot
// (docs/EXECUTION.md, decision A98, TC-510). Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.

// releaseFixture is a failed run whose snapshot node a holds (a retry could
// run it again on that snapshot).
func releaseFixture(t *testing.T) (*nodeEnv, testNode, Run, string) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	r, o := e.expiredOnNode(a, "r1")
	if _, err := e.s.ConfirmCleanupNode(e.ctx, a.id, o); err != nil {
		t.Fatal(err)
	}
	var digest string
	if err := e.s.pool.QueryRow(e.ctx, "SELECT s.manifest_digest FROM runs r JOIN snapshots s ON s.id=r.snapshot_id WHERE r.id=$1", r.ID).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	e.idle(a)
	return e, a, r, digest
}

// waitBlocked waits until some backend waits on a row lock (the call under
// test reached the locked rows).
func (e *nodeEnv) waitBlocked() {
	e.t.Helper()
	for range 500 {
		if e.count("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'") > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("the call did not wait for the lock")
}

// TC-510: a retry that has read the snapshot locations (FOR KEY SHARE, as
// RetryRun does) and not yet committed: the release waits, then sees the run
// queued and keeps the copy.
func TestReleaseWaitsForARetryInProgress(t *testing.T) {
	e, a, r, digest := releaseFixture(t)
	tx, err := e.s.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	if _, err := tx.Exec(e.ctx, "SELECT 1 FROM runs WHERE id=$1 FOR UPDATE", r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(e.ctx, "SELECT 1 FROM snapshot_locations WHERE node_id=$1 FOR KEY SHARE", a.id); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		released []string
		err      error
	}
	done := make(chan answer, 1)
	go func() {
		got, err := e.s.ReleaseNodeSnapshots(e.ctx, a.id, []string{digest})
		done <- answer{got, err}
	}()
	select {
	case got := <-done:
		t.Fatalf("release did not wait: %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
	e.waitBlocked()
	if _, err := tx.Exec(e.ctx, "UPDATE runs SET status='queued' WHERE id=$1", r.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || len(got.released) != 0 {
		t.Fatalf("release after the retry committed: %v %v", got.released, got.err)
	}
	if n := e.count("SELECT count(*) FROM snapshot_locations WHERE node_id=$1", a.id); n != 1 {
		t.Fatalf("locations %d, want the copy kept", n)
	}
}

// TC-510: a release that has locked the node's locations (as
// ReleaseNodeSnapshots does first) and not yet committed: the real RetryRun
// waits, then finds them gone and queues a new run that acquires the source
// again instead of a run pinned to a copy that is going away.
func TestRetryWaitsForAReleaseInProgress(t *testing.T) {
	e, a, r, _ := releaseFixture(t)
	tx, err := e.s.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	if _, err := tx.Exec(e.ctx, "SELECT 1 FROM snapshot_locations WHERE node_id=$1 FOR UPDATE", a.id); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		run Run
		how string
		err error
	}
	done := make(chan answer, 1)
	go func() {
		next, how, err := e.s.RetryRun(e.ctx, e.user, r.ID)
		done <- answer{next, how, err}
	}()
	e.waitBlocked()
	if _, err := tx.Exec(e.ctx, "DELETE FROM snapshot_locations WHERE node_id=$1", a.id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || got.how != RetryNewRun || got.run.ID == r.ID {
		t.Fatalf("retry after the release: %+v", got)
	}
}

// TC-510: a queued run pinned to a snapshot no registered node holds any
// more fails with snapshot_unavailable instead of waiting forever; a run
// whose node only went silent keeps waiting.
func TestUnheldPinnedRunFails(t *testing.T) {
	e, a, r, _ := releaseFixture(t)
	if next, how, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || how != RetrySameRun || next.ID != r.ID {
		t.Fatalf("retry %v %v %v", next, how, err)
	}
	sqlExec(t, e.s, "UPDATE nodes SET last_heartbeat_at=clock_timestamp()-interval '1 hour' WHERE id=$1", a.id)
	if n, err := e.s.FailUnheldPinnedRuns(e.ctx); err != nil || n != 0 {
		t.Fatalf("silent node: %d %v", n, err)
	}
	if got := e.runStatus(r.ID); got != domain.RunQueued {
		t.Fatalf("run %s while its node is silent", got)
	}
	sqlExec(t, e.s, "DELETE FROM snapshot_locations WHERE node_id=$1", a.id)
	if n, err := e.s.FailUnheldPinnedRuns(e.ctx); err != nil || n != 1 {
		t.Fatalf("unheld: %d %v", n, err)
	}
	if got := e.runStatus(r.ID); got != domain.RunFailed {
		t.Fatalf("run %s, want failed", got)
	}
	if n := e.count("SELECT count(*) FROM events WHERE run_id=$1 AND type='run.failed' AND payload->>'reason'='snapshot_unavailable'", r.ID); n != 1 {
		t.Fatalf("run.failed events %d", n)
	}
	if n := e.count("SELECT count(*) FROM tasks WHERE run_id=$1 AND status IN ('queued','blocked')", r.ID); n != 0 {
		t.Fatalf("open tasks %d", n)
	}
	// The run's view says why: snapshot_unavailable, never an earlier
	// attempt's reason.
	v, err := e.s.GetRunView(e.ctx, e.user, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, s := range v.Stages.Stages {
		reasons = append(reasons, s.Reasons...)
	}
	if !slices.Contains(reasons, nodeproto.ReasonSnapshotUnavailable) || len(slices.Compact(slices.Sorted(slices.Values(reasons)))) != 1 {
		t.Fatalf("stage reasons %v, want only %s", reasons, nodeproto.ReasonSnapshotUnavailable)
	}
	if _, how, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || how != RetryNewRun {
		t.Fatalf("retry of the failed run %v %v", how, err)
	}
}

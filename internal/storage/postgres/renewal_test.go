package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-62: a heartbeat may finish its locking reads while the table is
// unavailable for writes. Hold the write until after the database deadline.
func TestRenewalRejectsExpiryWhileWaitingToWrite(t *testing.T) {
	s := testStore(t)
	ctx, _, _, r := seed(t, s)
	o := claim(t, s, r)
	for _, tc := range []struct {
		name string
		call func(context.Context) error
	}{
		{"node", func(ctx context.Context) error {
			_, err := s.RenewAttempt(ctx, o.NodeID, o)
			return err
		}},
		{"store", func(ctx context.Context) error {
			_, err := s.Heartbeat(ctx, o, time.Minute)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// SHARE conflicts with UPDATE but allows SELECT FOR UPDATE.
			tx, err := s.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			var expires time.Time
			if err := s.pool.QueryRow(ctx, `UPDATE attempts SET expires_at=clock_timestamp()+interval '500 milliseconds'
				WHERE id=$1 RETURNING expires_at`, o.AttemptID).Scan(&expires); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "LOCK TABLE attempts IN SHARE MODE"); err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() { result <- tc.call(ctx) }()
			// Use the server clock even if the test process runs on a different host.
			if _, err := tx.Exec(ctx, `SELECT pg_sleep(greatest(0,extract(epoch FROM $1::timestamptz-clock_timestamp())))`, expires); err != nil {
				t.Fatal(err)
			}
			if err := tx.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-result; !errors.Is(err, domain.ErrStaleAttempt) {
				t.Fatalf("renewal after expiry returned %v", err)
			}
			var unchanged bool
			if err := s.pool.QueryRow(ctx, "SELECT expires_at=$2 FROM attempts WHERE id=$1", o.AttemptID, expires).Scan(&unchanged); err != nil || !unchanged {
				t.Fatalf("old deadline not preserved: unchanged=%v, err=%v", unchanged, err)
			}
		})
	}
}

// A renewal can start before another transaction asks for cancellation.
// It must wait for the project before locking the run, then see the change.
func TestRenewalSeesCancellationAfterProjectWait(t *testing.T) {
	e := newNodeEnv(t)
	r := e.enqueue("renew", fullRun)
	o := claim(t, e.s, r)
	tx, err := e.s.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(e.ctx)
	if err = requireProject(e.ctx, tx, e.user, e.project.ID, true, false); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		reply, err := e.s.RenewAttempt(e.ctx, o.NodeID, o)
		if err == nil && !reply.CancelRequested {
			err = errors.New("renewal missed cancellation")
		}
		result <- err
	}()
	e.waitForBlockedSessions(tx, 1)
	r, err = lockRun(e.ctx, tx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = transitionRun(e.ctx, tx, &r, domain.RunCancelRequested, "run.cancel_requested", map[string]any{"status": domain.RunCancelRequested}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-result; err != nil {
		t.Fatal(err)
	}
}

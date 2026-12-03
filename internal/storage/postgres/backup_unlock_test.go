package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TC-503: when the backup cannot release its shared artifact-file lock, its
// connection is closed instead of going back to the pool holding the lock,
// so file removers are not left waiting as backup_in_progress. Skips (NOT
// executed) without CODEYE_TEST_DATABASE_URL.
func TestBackupUnlockFailureClosesTheConnection(t *testing.T) {
	e := newNodeEnv(t)
	saved := unlockFilesShared
	t.Cleanup(func() { unlockFilesShared = saved })
	unlockFilesShared = func(context.Context, *pgxpool.Conn) error { return errors.New("unlock failed") }
	// Advisory locks belong to the whole database, so other tests (also of
	// other packages) may hold this key at the same time: count only the
	// sessions of this test's store (application_name is its schema).
	held := func() int {
		return e.count(`SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid
			WHERE l.locktype='advisory' AND l.granted AND l.classid=($1::bigint>>32)::oid AND l.objid=($1::bigint&4294967295)::oid
			AND a.application_name=current_schema()`, artifactFilesLock)
	}
	var during int
	if err := e.s.WithBackupPoint(e.ctx, func(BackupPoint) error { during = held(); return nil }); err != nil {
		t.Fatal(err)
	}
	if during != 1 {
		t.Fatalf("fixture: %d holders of the lock during the backup", during)
	}
	// Closing the connection ends its server session asynchronously: the
	// lock must be gone shortly, not necessarily at the first look.
	deadline := time.Now().Add(10 * time.Second)
	for {
		n := held()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d sessions still hold the artifact-file lock 10s after the backup", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

package postgres

import (
	"context"
	"errors"
	"testing"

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
	held := func() int {
		return e.count("SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND granted AND classid=($1::bigint>>32)::oid AND objid=($1::bigint&4294967295)::oid",
			artifactFilesLock)
	}
	var during int
	if err := e.s.WithBackupPoint(e.ctx, func(BackupPoint) error { during = held(); return nil }); err != nil {
		t.Fatal(err)
	}
	if during != 1 {
		t.Fatalf("fixture: %d holders of the lock during the backup", during)
	}
	if n := held(); n != 0 {
		t.Fatalf("%d sessions still hold the artifact-file lock after the backup", n)
	}
}

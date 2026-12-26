package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/migrations"
)

// Backup and restore support (docs/OPERATIONS.md#백업과-복원). The database dump and the
// artifact list come from ONE exported snapshot: WithBackupPoint holds a
// REPEATABLE READ READ ONLY transaction, exports its snapshot for pg_dump
// --snapshot and reads the finalized blobs in the same snapshot.

// Blob is one finalized artifact content in the controller store.
type Blob struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size_bytes"`
}

// BackupPoint is what one exported snapshot shows.
type BackupPoint struct {
	SnapshotID       string
	MigrationVersion int
	ServerVersion    string
	Schema           string
	Blobs            []Blob
	// MetadataOnly counts finalized artifact rows without stored bytes (the
	// metadata path); they have nothing to copy.
	MetadataOnly int64
	Rows         map[string]int64
}

// countedTables are compared between a backup point and the restored
// database (docs/OPERATIONS.md: projects, runs, reports, evidence, ACL, schedules).
var countedTables = []string{"users", "projects", "project_members", "source_roots", "source_root_grants", "runs", "attempts", "tasks", "events",
	"artifacts", "evidence", "reports", "finding_reviews", "schedules", "schedule_occurrences", "nodes", "audit_events"}

// blobsSQL lists the stored contents a backup copies and a restore checks:
// finalized rows with a storage key whose content retention did not remove
// (content_removed_at, migration 13). A schema from before that migration
// (a restored older backup) has no removal column.
func blobsSQL(migration int) string {
	if migration < retentionMigration {
		return `SELECT sha256,min(size_bytes) FROM artifacts WHERE finalized AND storage_key IS NOT NULL GROUP BY sha256 ORDER BY sha256`
	}
	return `SELECT sha256,min(size_bytes) FROM artifacts WHERE finalized AND storage_key IS NOT NULL AND content_removed_at IS NULL GROUP BY sha256 ORDER BY sha256`
}

// retentionMigration added artifacts.content_removed_at.
const retentionMigration = 13

// A backup and a restore must count exactly the same tables and compare
// the actual finalized blobs, even on a database with millions of events.
// Give these scans a maintenance budget only in this read-only transaction.
// The caller's deadline and the session's lock timeout still apply.
func backupInventory(ctx context.Context, tx pgx.Tx, migration int) ([]Blob, map[string]int64, error) {
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '5min'"); err != nil {
		return nil, nil, err
	}
	rows, err := tx.Query(ctx, blobsSQL(migration))
	if err != nil {
		return nil, nil, err
	}
	blobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Blob])
	if err != nil {
		return nil, nil, err
	}
	counts := make(map[string]int64, len(countedTables))
	for _, table := range countedTables {
		var n int64
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
			return nil, nil, err
		}
		counts[table] = n
	}
	return blobs, counts, nil
}

// WithBackupPoint runs fn while one exported snapshot is held open. fn must
// finish pg_dump --snapshot=<SnapshotID> before it returns.
func (s *Store) WithBackupPoint(ctx context.Context, fn func(BackupPoint) error) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return classify(err)
	}
	// Removers of artifact files (background deletions, the retention
	// sweep, codeye cleanup) hold artifactFilesLock exclusively for one short
	// batch: holding it shared from before the snapshot until fn returns
	// keeps every listed content's file in place while it is copied.
	if err := lockFilesShared(ctx, conn); err != nil {
		conn.Release()
		return err
	}
	defer func() {
		unlock, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := unlockFilesShared(unlock, conn); err != nil {
			// The session lock must not go back to the pool with the
			// connection (every removal would then wait as backup_in_progress):
			// closing the connection ends the session and its locks.
			_ = conn.Conn().Close(unlock)
		}
		conn.Release()
	}()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return classify(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var p BackupPoint
	// The snapshot is taken by the first statement of the transaction.
	if err := tx.QueryRow(ctx, "SELECT pg_export_snapshot(),current_setting('server_version'),current_schema()").Scan(&p.SnapshotID, &p.ServerVersion, &p.Schema); err != nil {
		return classify(err)
	}
	if p.MigrationVersion, err = migrations.Inspect(ctx, tx); err != nil {
		return err
	}
	if p.Blobs, p.Rows, err = backupInventory(ctx, tx, p.MigrationVersion); err != nil {
		return classify(err)
	}
	if p.Blobs == nil {
		p.Blobs = []Blob{}
	}
	metadataOnly := "SELECT count(*) FROM artifacts WHERE finalized AND storage_key IS NULL"
	if p.MigrationVersion >= retentionMigration {
		metadataOnly += " OR content_removed_at IS NOT NULL"
	}
	if err := tx.QueryRow(ctx, metadataOnly).Scan(&p.MetadataOnly); err != nil {
		return classify(err)
	}
	return fn(p)
}

// unlockFilesShared releases the backup's shared artifact-file lock; an
// error or a lock that was not held means the session state is unknown.
// A variable so a test can make it fail.
var unlockFilesShared = func(ctx context.Context, conn *pgxpool.Conn) error {
	var files, marker bool
	if err := conn.QueryRow(ctx, "SELECT pg_advisory_unlock_shared($1),pg_advisory_unlock_shared($2)", artifactFilesLock, backupMarkerLock).Scan(&files, &marker); err != nil {
		return err
	}
	if !files || !marker {
		return errors.New("artifact file lock was not held")
	}
	return nil
}

// backupLockWait bounds how long a backup waits for a file removal batch.
const backupLockWait = 2 * time.Minute

// lockFilesShared takes artifactFilesLock shared on conn, waiting while a
// remover's batch holds it (at most backupLockWait).
func lockFilesShared(ctx context.Context, conn *pgxpool.Conn) error {
	deadline := time.Now().Add(backupLockWait)
	for {
		var ok bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock_shared($1)", artifactFilesLock).Scan(&ok); err != nil {
			return classify(err)
		}
		if ok {
			// The marker tells removers that waiting on the file lock is a
			// backup (nobody takes it exclusively, so this never waits).
			if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", backupMarkerLock); err != nil {
				_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock_shared($1)", artifactFilesLock)
				return classify(err)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: artifact files are being removed; try the backup again", domain.ErrUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// SchemaEmpty reports whether the connection's current schema holds no
// relation (restore target check).
func (s *Store) SchemaEmpty(ctx context.Context) (bool, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname=current_schema() AND c.relkind IN ('r','p','v','m','S','f')`).Scan(&n)
	return n == 0, classify(err)
}

// RestoredState is what a restored database shows (verification).
type RestoredState struct {
	MigrationVersion int
	Blobs            []Blob
	Rows             map[string]int64
}

// ReadRestoredState reads the migration version, the finalized blobs and the
// row counts in one read-only snapshot.
func (s *Store) ReadRestoredState(ctx context.Context) (RestoredState, error) {
	var st RestoredState
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return st, classify(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if st.MigrationVersion, err = migrations.Inspect(ctx, tx); err != nil {
		return st, err
	}
	st.Blobs, st.Rows, err = backupInventory(ctx, tx, st.MigrationVersion)
	return st, classify(err)
}

// FenceReport counts what FenceRestored invalidated.
type FenceReport struct {
	NodesRevoked      int64 `json:"nodes_revoked"`
	SessionsRevoked   int64 `json:"sessions_revoked"`
	LaunchTokens      int64 `json:"launch_tokens_invalidated"`
	EnrollmentTokens  int64 `json:"enrollment_tokens_revoked"`
	AttemptsFenced    int64 `json:"attempts_fenced"`
	ReservationsHeld  int64 `json:"reservations_held"`
	RecoveryRequired  int64 `json:"runs_recovery_required"`
	QueuedRunsKept    int64 `json:"queued_runs"`
	ScheduledKept     int64 `json:"schedules"`
	OccurrencesKept   int64 `json:"schedule_occurrences"`
	UnfencedRemaining int64 `json:"leased_remaining"`
}

// FenceRestored makes a freshly restored database safe to serve (docs/OPERATIONS.md
// §5.3). The backup is a past state, so nothing issued before it is trusted:
// every node is revoked (the local agent enrolls again), every session is
// revoked, unused launch and enrollment tokens are ended, and every leased
// attempt is fenced exactly like an expired lease (ExpireAttempt), whatever
// its expires_at.
//
// Reservations of fenced attempts stay held until their cleanup is confirmed.
// Queued runs and schedules are kept. It must run before any controller
// serves the database.
func (s *Store) FenceRestored(ctx context.Context) (FenceReport, error) {
	r, err := transaction(ctx, s, func(tx pgx.Tx) (FenceReport, error) {
		var r FenceReport
		steps := []struct {
			sql string
			n   *int64
		}{
			{"UPDATE workers SET state='stopped',state_since=clock_timestamp() WHERE state NOT IN ('stopped','failed') AND node_id IN (SELECT id FROM nodes WHERE revoked_at IS NULL)", nil},
			{"UPDATE nodes SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL", &r.NodesRevoked},
			{"UPDATE auth_sessions SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL", &r.SessionsRevoked},
			{"UPDATE auth_launch_tokens SET used_at=clock_timestamp() WHERE used_at IS NULL", &r.LaunchTokens},
			{"UPDATE node_enrollment_tokens SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL AND used_at IS NULL", &r.EnrollmentTokens},
			// Lapse every lease now so ExpireAttempt applies regardless of
			// the expiry recorded at backup time.
			{"UPDATE attempts SET expires_at=clock_timestamp() WHERE status='leased' AND expires_at>clock_timestamp()", nil},
		}
		for _, st := range steps {
			tag, err := tx.Exec(ctx, st.sql)
			if err != nil {
				return r, err
			}
			if st.n != nil {
				*st.n = tag.RowsAffected()
			}
		}
		return r, nil
	})
	if err != nil {
		return r, err
	}
	rows, err := s.pool.Query(ctx, "SELECT id::text FROM attempts WHERE status='leased' ORDER BY id")
	if err != nil {
		return r, classify(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return r, classify(err)
	}
	for _, id := range ids {
		if _, err := s.ExpireAttempt(ctx, id); err != nil {
			if !errors.Is(err, domain.ErrConflict) {
				return r, err
			}
			continue
		}
		r.AttemptsFenced++
	}
	err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM attempts WHERE status='leased'),
		(SELECT count(*) FROM capacity_reservations WHERE released_at IS NULL),
		(SELECT count(*) FROM runs WHERE status='recovery_required'),
		(SELECT count(*) FROM runs WHERE status='queued'),
		(SELECT count(*) FROM schedules),(SELECT count(*) FROM schedule_occurrences)`).Scan(&r.UnfencedRemaining, &r.ReservationsHeld, &r.RecoveryRequired, &r.QueuedRunsKept, &r.ScheduledKept, &r.OccurrencesKept)
	if err != nil {
		return r, classify(err)
	}
	if r.UnfencedRemaining > 0 {
		return r, errors.New("restore fence incomplete: leased attempts remain")
	}
	return r, nil
}

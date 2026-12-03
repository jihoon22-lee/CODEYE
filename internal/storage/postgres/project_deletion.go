package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Background project deletion (docs/API.md#프로젝트-관리, decision A98).
//
// A request marks the project (projects.deleted_at: every access check,
// claim, schedule and list already hides such a project), cancels what can
// be cancelled and records a project_deletions row. The controller then
// advances the deletion one bounded unit at a time, each unit one short
// transaction holding the deletion row FOR UPDATE SKIP LOCKED: two
// controllers never run the same unit, a restart resumes from the recorded
// phase and step, and no transaction holds more than one batch of rows.

// Deletion states.
const (
	DeletionRunning   = "running"
	DeletionFailed    = "failed"
	DeletionCompleted = "completed"
)

// Deletion phases, in order.
const (
	DeletionPhaseCancelling = "cancelling_runs"
	DeletionPhaseCollecting = "collecting_files"
	DeletionPhaseRows       = "deleting_rows"
	DeletionPhaseFiles      = "removing_files"
	DeletionPhaseFinishing  = "finishing"
	DeletionPhaseDone       = "done"
)

// Why a running deletion waits (waiting_reason) or why it failed
// (failure_reason).
const (
	DeletionWaitRecovery     = "run_recovery_required"
	DeletionWaitRuns         = "runs_finishing"
	DeletionWaitBackup       = FilesBusyBackup
	DeletionWaitFilesBusy    = FilesBusyOther
	DeletionFailFiles        = "artifact_files_not_removed"
	DeletionFailRowsAppear   = "rows_keep_appearing"
	DeletionFailStorage      = "storage_error"
	DeletionFailNoArtifacts  = "artifact_store_unavailable"
	deletionMaxRestarts      = 10
	deletionMaxUnitErrors    = 5
	deletionFileBatch        = 200
	deletionCancelBatch      = 100
	deletionBlockingRunsShow = 20
)

// deleteBatchSize bounds the rows one DELETE statement (one unit) of a
// deletion removes, so no statement nears the connection's statement
// timeout and no unit holds locks for long. Tests lower it.
var deleteBatchSize = 5000

// ProjectDeletion is one deletion and its progress (all counts structured).
type ProjectDeletion struct {
	ProjectID     string
	ProjectName   string
	OwnerID       string
	RequestedBy   string
	RequestedAt   time.Time
	State         string
	Phase         string
	Step          int
	Steps         int
	RunsTotal     int64
	RowsDeleted   int64
	FilesTotal    int64
	FilesRemoved  int64
	FilesKept     int64
	FilesFailed   int64
	Retries       int
	WaitingReason *string
	FailureReason *string
	// ConflictTable names the table whose new row last sent the deletion
	// back to the first row step (nil: none).
	ConflictTable *string
	UpdatedAt     time.Time
	FinishedAt    *time.Time
	// BlockingRuns are runs that wait for a person's recovery confirmation
	// (WaitingReason run_recovery_required), at most deletionBlockingRunsShow.
	BlockingRuns []string
}

const deletionColumns = `project_id::text,project_name,owner_id::text,requested_by::text,requested_at,state,phase,step,runs_total,rows_deleted,
	files_total,files_removed,files_kept,files_failed,retries,waiting_reason,failure_reason,conflict_table,updated_at,finished_at`

func readDeletion(row pgx.Row) (ProjectDeletion, error) {
	var d ProjectDeletion
	err := row.Scan(&d.ProjectID, &d.ProjectName, &d.OwnerID, &d.RequestedBy, &d.RequestedAt, &d.State, &d.Phase, &d.Step, &d.RunsTotal, &d.RowsDeleted,
		&d.FilesTotal, &d.FilesRemoved, &d.FilesKept, &d.FilesFailed, &d.Retries, &d.WaitingReason, &d.FailureReason, &d.ConflictTable, &d.UpdatedAt, &d.FinishedAt)
	d.Steps = len(deletionSteps)
	d.RequestedAt, d.UpdatedAt = d.RequestedAt.UTC(), d.UpdatedAt.UTC()
	if d.FinishedAt != nil {
		t := d.FinishedAt.UTC()
		d.FinishedAt = &t
	}
	return d, err
}

// deletionStep is one table of the row phase: where names its rows ($1 is
// the project). pair marks the attempts step, which deletes each batch of
// attempts together with the result manifests they name (the two reference
// each other, so they go in one statement).
type deletionStep struct {
	table, where string
	pair         bool
}

const (
	deletionRunsOf     = "(SELECT id FROM runs WHERE project_id=$1)"
	deletionAttemptsOf = "(SELECT a.id FROM attempts a JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1)"
)

// deletionSteps are the project's rows children first (decision A83 5; the
// project row and its revisions are the finishing phase).
var deletionSteps = []deletionStep{
	{table: "finding_reviews", where: "project_id=$1"},
	{table: "finding_issues", where: "project_id=$1"},
	{table: "pull_request_comments", where: "project_id=$1"},
	{table: "github_webhook_deliveries", where: "project_id=$1"},
	{table: "evidence", where: "project_id=$1"},
	{table: "reports", where: "project_id=$1"},
	{table: "report_rejections", where: "run_id IN " + deletionRunsOf},
	{table: "task_executions", where: "run_id IN " + deletionRunsOf},
	{table: "node_commands", where: "attempt_id IN " + deletionAttemptsOf},
	{table: "capacity_reservations", where: "attempt_id IN " + deletionAttemptsOf},
	{table: "node_claims", where: "attempt_id IN " + deletionAttemptsOf},
	{table: "attempt_client_events", where: "attempt_id IN " + deletionAttemptsOf},
	// Every artifact but the result manifests the attempts still name.
	{table: "artifacts", where: "project_id=$1 AND id NOT IN (SELECT result_manifest_id FROM attempts WHERE run_id IN " + deletionRunsOf + " AND result_manifest_id IS NOT NULL)"},
	{table: "attempts", pair: true},
	{table: "tasks", where: "run_id IN " + deletionRunsOf},
	{table: "events", where: "run_id IN " + deletionRunsOf},
	{table: "runs", where: "project_id=$1"},
	{table: "schedule_occurrences", where: "schedule_id IN (SELECT id FROM schedules WHERE project_id=$1)"},
	{table: "schedules", where: "project_id=$1"},
	{table: "snapshot_locations", where: "snapshot_id IN (SELECT id FROM snapshots WHERE project_id=$1)"},
	{table: "snapshots", where: "project_id=$1"},
	{table: "project_dispatch", where: "project_id=$1"},
	{table: "project_members", where: "project_id=$1"},
}

// runStep deletes one batch of step st and reports the rows it removed.
func (st deletionStep) run(ctx context.Context, tx pgx.Tx, project string) (int64, error) {
	if st.pair {
		tag, err := tx.Exec(ctx, `WITH a AS (SELECT id FROM attempts WHERE run_id IN `+deletionRunsOf+` LIMIT $2),
			gone AS (DELETE FROM artifacts WHERE project_id=$1 AND attempt_id IN (SELECT id FROM a))
			DELETE FROM attempts WHERE id IN (SELECT id FROM a)`, project, deleteBatchSize)
		return tag.RowsAffected(), err
	}
	tag, err := tx.Exec(ctx, "DELETE FROM "+st.table+" WHERE ctid = ANY(ARRAY(SELECT ctid FROM "+st.table+" WHERE "+st.where+" LIMIT $2))", project, deleteBatchSize)
	return tag.RowsAffected(), err
}

// RequestProjectDeletion starts the deletion of a project (owner only;
// managers get ErrForbidden, non-members ErrNotFound). The project is hidden
// at once (projects.deleted_at), its queued runs are cancelled and its
// working runs asked to cancel; the rows go in the background
// (AdvanceProjectDeletion). A run awaiting a recovery confirmation refuses
// the request (ErrProjectBusy): confirm it on the run page first. Asking
// again for a project already being deleted returns that deletion (created
// false); the project's owner and the requester may ask.
func (s *Store) RequestProjectDeletion(ctx context.Context, actor, id string) (ProjectDeletion, bool, error) {
	if !validIDs(actor, id) {
		return ProjectDeletion{}, false, domain.ErrInvalid
	}
	type result struct {
		d       ProjectDeletion
		created bool
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		var owner, name string
		var deleted *time.Time
		err := tx.QueryRow(ctx, "SELECT owner_id::text,name,deleted_at FROM projects WHERE id=$1 FOR UPDATE", id).Scan(&owner, &name, &deleted)
		if errors.Is(err, pgx.ErrNoRows) || deleted != nil {
			// Already being deleted (or deleted): the same answer again for
			// the people who could have asked, a 404 for anyone else.
			d, err := readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE project_id=$1", id))
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && d.OwnerID != actor && d.RequestedBy != actor) {
				return result{}, domain.ErrNotFound
			}
			return result{d: d}, err
		}
		if err != nil {
			return result{}, err
		}
		if err := requireProject(ctx, tx, actor, id, true, false); err != nil {
			return result{}, err
		}
		if owner != actor {
			return result{}, domain.ErrForbidden
		}
		var recovery bool
		var runs int64
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE project_id=$1 AND status='recovery_required'),(SELECT count(*) FROM runs WHERE project_id=$1)", id).Scan(&recovery, &runs); err != nil {
			return result{}, err
		}
		if recovery {
			return result{}, ErrProjectBusy
		}
		if _, err := tx.Exec(ctx, "UPDATE projects SET deleted_at=clock_timestamp() WHERE id=$1", id); err != nil {
			return result{}, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO project_deletions(project_id,project_name,owner_id,requested_by,runs_total) VALUES($1,$2,$3,$4,$5)", id, name, owner, actor, runs); err != nil {
			return result{}, err
		}
		if _, err := cancelForDeletion(ctx, tx, id); err != nil {
			return result{}, err
		}
		e := userAudit(ctx, actor, AuditProjectDeletionRequested).target("project", id).in(id).with(map[string]any{"name": truncateAudit(name), "runs": runs})
		if err := writeAudit(ctx, tx, e); err != nil {
			return result{}, err
		}
		d, err := readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE project_id=$1", id))
		return result{d: d, created: true}, err
	})
	return out.d, out.created, err
}

// cancelForDeletion cancels the project's queued runs (nothing holds them)
// and asks its working runs to cancel, as POST /runs/{id}/cancel does,
// at most deletionCancelBatch runs per call. It answers why the deletion
// still waits ("" when every run is finished and every attempt released
// with confirmed cleanup). The caller holds the project row lock.
func cancelForDeletion(ctx context.Context, tx pgx.Tx, project string) (string, error) {
	rows, err := tx.Query(ctx, "SELECT id::text FROM runs WHERE project_id=$1 AND status IN ('queued','preparing','running','finalizing') ORDER BY created_at,id LIMIT $2", project, deletionCancelBatch)
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		r, err := lockRun(ctx, tx, id)
		if err != nil {
			return "", err
		}
		next := domain.RunCancelRequested
		if r.Status == domain.RunQueued {
			var active bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND status!='released')", id).Scan(&active); err != nil {
				return "", err
			}
			if active {
				// Wait for the lease to end (the sweep expires it).
				continue
			}
			next = domain.RunCancelled
		}
		if err := transitionRun(ctx, tx, &r, next, "run.cancel_requested", map[string]any{"status": next, "reason": "project_deleted"}); err != nil && !errors.Is(err, domain.ErrConflict) {
			return "", err
		}
	}
	var recovery, busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE project_id=$1 AND status='recovery_required'),
		EXISTS(SELECT 1 FROM runs WHERE project_id=$1 AND status IN `+nonTerminalRuns+`)
		OR EXISTS(SELECT 1 FROM attempts a JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1 AND (a.status<>'released' OR a.cleanup_state<>'confirmed'))
		OR EXISTS(SELECT 1 FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1 AND c.released_at IS NULL)`, project).Scan(&recovery, &busy); err != nil {
		return "", err
	}
	switch {
	case recovery:
		return DeletionWaitRecovery, nil
	case busy:
		return DeletionWaitRuns, nil
	}
	return "", nil
}

// FileRemover deletes one stored artifact content by SHA-256 (the
// controller's artifact store). os.ErrNotExist counts as removed.
type FileRemover func(sha256 string) error

// DeletionUnit says what one AdvanceProjectDeletion call did.
type DeletionUnit struct {
	// Worked is false when no running deletion was free to advance.
	Worked    bool
	ProjectID string
	Phase     string
	// Finished: the deletion completed (its project.deleted row is written).
	Finished bool
	// Waiting is why the unit could not advance (a run to finish, a backup).
	Waiting string
	Failed  string
}

// AdvanceProjectDeletion runs one bounded unit of the running deletion that
// waited longest, in one transaction that holds its row FOR UPDATE SKIP
// LOCKED (a second controller takes another deletion or none). remove
// deletes stored contents; nil fails a deletion that has files to remove
// (artifact_store_unavailable). An error leaves the deletion where it was;
// after deletionMaxUnitErrors errors in a row it fails as storage_error.
func (s *Store) AdvanceProjectDeletion(ctx context.Context, remove FileRemover) (DeletionUnit, error) {
	var unitErr error
	u, err := transaction(ctx, s, func(tx pgx.Tx) (DeletionUnit, error) {
		d, err := readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE state='running' ORDER BY updated_at,project_id LIMIT 1 FOR UPDATE SKIP LOCKED"))
		if errors.Is(err, pgx.ErrNoRows) {
			return DeletionUnit{}, nil
		}
		if err != nil {
			return DeletionUnit{}, err
		}
		u := DeletionUnit{Worked: true, ProjectID: d.ProjectID, Phase: d.Phase}
		// A savepoint, so a failed unit is rolled back but still counted.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return u, err
		}
		next, uerr := advance(ctx, sp, d, remove)
		if uerr != nil {
			_ = sp.Rollback(ctx)
			unitErr = uerr
			n := 0
			if err := tx.QueryRow(ctx, "UPDATE project_deletions SET unit_errors=unit_errors+1,updated_at=clock_timestamp() WHERE project_id=$1 RETURNING unit_errors", d.ProjectID).Scan(&n); err != nil {
				return u, err
			}
			if n >= deletionMaxUnitErrors {
				u.Failed = DeletionFailStorage
				_, err := tx.Exec(ctx, "UPDATE project_deletions SET state='failed',failure_reason=$2,waiting_reason=NULL WHERE project_id=$1", d.ProjectID, DeletionFailStorage)
				return u, err
			}
			return u, nil
		}
		if err := sp.Commit(ctx); err != nil {
			return u, err
		}
		u.Phase, u.Finished, u.Waiting, u.Failed = next.Phase, next.State == DeletionCompleted, deref(next.WaitingReason), deref(next.FailureReason)
		_, err = tx.Exec(ctx, `UPDATE project_deletions SET state=$2,phase=$3,step=$4,rows_deleted=$5,files_total=$6,files_removed=$7,files_kept=$8,files_failed=$9,
			waiting_reason=$10,failure_reason=$11,finished_at=$12,unit_errors=0,updated_at=clock_timestamp() WHERE project_id=$1`,
			d.ProjectID, next.State, next.Phase, next.Step, next.RowsDeleted, next.FilesTotal, next.FilesRemoved, next.FilesKept, next.FilesFailed,
			next.WaitingReason, next.FailureReason, next.FinishedAt)
		return u, err
	})
	if err != nil {
		return u, err
	}
	return u, classify(unitErr)
}

func reasonp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// advance computes the deletion's next state from one unit of work in tx.
func advance(ctx context.Context, tx pgx.Tx, d ProjectDeletion, remove FileRemover) (ProjectDeletion, error) {
	d.WaitingReason, d.FailureReason = nil, nil
	switch d.Phase {
	case DeletionPhaseCancelling:
		// Lock order as enqueue and claim: the project row, then runs.
		if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE id=$1 FOR UPDATE", d.ProjectID); err != nil {
			return d, err
		}
		wait, err := cancelForDeletion(ctx, tx, d.ProjectID)
		if err != nil {
			return d, err
		}
		if wait != "" {
			d.WaitingReason = &wait
			return d, nil
		}
		d.Phase = DeletionPhaseCollecting
	case DeletionPhaseCollecting:
		// The contents only this project references now; each is checked
		// again before its file goes (another project may upload it later).
		var cursor string
		if err := tx.QueryRow(ctx, "SELECT file_cursor FROM project_deletions WHERE project_id=$1", d.ProjectID).Scan(&cursor); err != nil {
			return d, err
		}
		rows, err := tx.Query(ctx, `INSERT INTO project_deletion_files(project_id,sha256,size_bytes)
			SELECT $1,sha256,min(size_bytes) FROM artifacts WHERE project_id=$1 AND finalized AND storage_key IS NOT NULL AND content_removed_at IS NULL AND sha256>$2
			GROUP BY sha256 ORDER BY sha256 LIMIT $3 ON CONFLICT DO NOTHING RETURNING sha256`, d.ProjectID, cursor, deletionFileBatch)
		if err != nil {
			return d, err
		}
		shas, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return d, err
		}
		d.FilesTotal += int64(len(shas))
		for _, sha := range shas {
			if sha > cursor {
				cursor = sha
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE project_deletions SET file_cursor=$2 WHERE project_id=$1", d.ProjectID, cursor); err != nil {
			return d, err
		}
		if len(shas) < deletionFileBatch {
			d.Phase, d.Step = DeletionPhaseRows, 0
		}
	case DeletionPhaseRows:
		if d.Step >= len(deletionSteps) {
			d.Phase = DeletionPhaseFiles
			return d, nil
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('codeye.purge_project',$1,true)", d.ProjectID); err != nil {
			return d, err
		}
		st := deletionSteps[d.Step]
		sp, err := tx.Begin(ctx)
		if err != nil {
			return d, err
		}
		n, err := st.run(ctx, sp, d.ProjectID)
		if pgerr := foreignKeyViolation(err); pgerr != nil {
			// A row appeared after its table's step: start the steps again.
			_ = sp.Rollback(ctx)
			return restartRows(ctx, tx, d, pgerr)
		}
		if err != nil {
			_ = sp.Rollback(ctx)
			return d, err
		}
		if err := sp.Commit(ctx); err != nil {
			return d, err
		}
		d.RowsDeleted += n
		if n < int64(deleteBatchSize) {
			d.Step++
		}
		if d.Step >= len(deletionSteps) {
			d.Phase = DeletionPhaseFiles
		}
	case DeletionPhaseFiles:
		return removeDeletionFiles(ctx, tx, d, remove)
	case DeletionPhaseFinishing:
		if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE id=$1 FOR UPDATE", d.ProjectID); err != nil {
			return d, err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('codeye.purge_project',$1,true)", d.ProjectID); err != nil {
			return d, err
		}
		// projects.current_revision and project_revisions.project_id
		// reference each other.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return d, err
		}
		tag, err := sp.Exec(ctx, "WITH gone AS (DELETE FROM project_revisions WHERE project_id=$1) DELETE FROM projects WHERE id=$1", d.ProjectID)
		if pgerr := foreignKeyViolation(err); pgerr != nil {
			// A writer added a row after the row phase: go back to it.
			_ = sp.Rollback(ctx)
			return restartRows(ctx, tx, d, pgerr)
		}
		if err != nil {
			_ = sp.Rollback(ctx)
			return d, err
		}
		if err := sp.Commit(ctx); err != nil {
			return d, err
		}
		d.RowsDeleted += tag.RowsAffected()
		if _, err := tx.Exec(ctx, "SELECT set_config('codeye.purge_project','',true)"); err != nil {
			return d, err
		}
		// The final record, by the control plane on the requester's behalf.
		e := userAudit(asSystem(ctx), d.RequestedBy, AuditProjectDeleted).target("project", d.ProjectID).in(d.ProjectID).
			with(map[string]any{"name": truncateAudit(d.ProjectName), "runs": d.RunsTotal})
		if err := writeAudit(ctx, tx, e); err != nil {
			return d, err
		}
		var now time.Time
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return d, err
		}
		d.State, d.Phase, d.FinishedAt = DeletionCompleted, DeletionPhaseDone, &now
	}
	return d, nil
}

// foreignKeyViolation is err when it is a foreign key violation (23503).
func foreignKeyViolation(err error) *pgconn.PgError {
	var pgerr *pgconn.PgError
	if err != nil && errors.As(err, &pgerr) && pgerr.Code == "23503" {
		return pgerr
	}
	return nil
}

// restartRows sends the deletion back to the first row step after a row
// that references the project appeared behind it (a writer that passed its
// check before the mark). It records the referencing table, read from the
// violated constraint (never row contents). Past deletionMaxRestarts the
// deletion fails as rows_keep_appearing and stays retryable.
func restartRows(ctx context.Context, tx pgx.Tx, d ProjectDeletion, pgerr *pgconn.PgError) (ProjectDeletion, error) {
	var table *string
	if pgerr.ConstraintName != "" {
		var name string
		err := tx.QueryRow(ctx, `SELECT c.relname FROM pg_constraint k JOIN pg_class c ON c.oid=k.conrelid
			WHERE k.conname=$1 AND k.connamespace=(SELECT oid FROM pg_namespace WHERE nspname=current_schema()) LIMIT 1`, pgerr.ConstraintName).Scan(&name)
		if err == nil && deletionTableName.MatchString(name) {
			table = &name
		}
	}
	var restarts int
	if err := tx.QueryRow(ctx, "UPDATE project_deletions SET restarts=restarts+1,conflict_table=$2 WHERE project_id=$1 RETURNING restarts", d.ProjectID, table).Scan(&restarts); err != nil {
		return d, err
	}
	d.ConflictTable = table
	if restarts > deletionMaxRestarts {
		d.State, d.FailureReason = DeletionFailed, reasonp(DeletionFailRowsAppear)
		return d, nil
	}
	d.Phase, d.Step = DeletionPhaseRows, 0
	return d, nil
}

var deletionTableName = regexp.MustCompile(`^[a-z][a-z_]{0,62}$`)

// artifactFilesLock is the PostgreSQL advisory lock that keeps "a present
// artifact row always has its file" true while content-addressed files are
// shared between projects:
//   - a remover (project deletion, retention sweep, codeye cleanup) holds it
//     exclusively for one short batch, across checking that no present row
//     references a content and deleting its file;
//   - FinalizeArtifact holds it shared for its transaction, across checking
//     that the uploaded file is still there and inserting the row (so a
//     remover either sees the row or the upload sees the file gone and the
//     node uploads again);
//   - a backup holds it shared from before its snapshot until its copies are
//     done, so it never lists a content whose file is removed before the copy.
const artifactFilesLock int64 = 0x636f6465796501

// filesLockWait bounds how long a remover waits for the exclusive side. An
// upload holds the shared side for milliseconds; still busy after this, it is
// a backup, and the remover leaves the batch for its next unit.
const filesLockWait = 2 * time.Second

// backupMarkerLock is held shared, at session level, by a backup for as
// long as it holds artifactFilesLock, so a remover that cannot take the file
// lock can tell a backup from uploads finalizing (which hold only the file
// lock, each for one transaction).
const backupMarkerLock int64 = 0x636f6465796503

// Why a remover did not remove files: the artifact-file lock stayed held,
// by a backup (FilesBusyBackup) or by something else, normally uploads
// being finalized (FilesBusyOther). Either way the remover tries again on
// its next pass.
const (
	FilesBusyBackup = "backup_in_progress"
	FilesBusyOther  = "artifact_files_busy"
)

// tryFilesLock takes the exclusive artifact-file lock for tx, retrying for
// up to filesLockWait. It answers "" when taken, else why it stays held
// (FilesBusyBackup or FilesBusyOther).
func tryFilesLock(ctx context.Context, tx pgx.Tx) (string, error) {
	end := time.Now().Add(filesLockWait)
	for {
		var ok bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", artifactFilesLock).Scan(&ok); err != nil {
			return "", err
		}
		if ok {
			return "", nil
		}
		if time.Now().After(end) {
			var backup bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND granted
				AND classid=($1::bigint>>32)::oid AND objid=($1::bigint&4294967295)::oid AND objsubid=1)`, backupMarkerLock).Scan(&backup); err != nil {
				return "", err
			}
			if backup {
				return FilesBusyBackup, nil
			}
			return FilesBusyOther, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// RemoveUnreferencedContent removes one content's file (codeye cleanup)
// under the exclusive artifact-file lock, unless a present row references it
// or it is empty. It answers removed or kept; ErrUnavailable when the lock
// stays held (a backup or uploads); a *removeError-wrapped error when the
// file stays.
func (s *Store) RemoveUnreferencedContent(ctx context.Context, sha string, size int64, remove FileRemover) (bool, error) {
	if !hashPattern.MatchString(sha) || size < 0 || remove == nil {
		return false, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		busy, err := tryFilesLock(ctx, tx)
		if err != nil {
			return false, err
		}
		if busy != "" {
			return false, fmt.Errorf("artifact files are busy (%s): %w", busy, domain.ErrUnavailable)
		}
		return removeContent(ctx, tx, sha, size, remove)
	})
}

// contentPresentTx reports whether a present row references the content.
func contentPresentTx(ctx context.Context, tx pgx.Tx, sha string) (bool, error) {
	var present bool
	err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM artifacts WHERE sha256=$1 AND storage_key IS NOT NULL AND content_removed_at IS NULL)", sha).Scan(&present)
	return present, err
}

// removeContent removes one content's file unless a present row references
// it or it is empty (empty contents free nothing and many runs share them).
// It answers removed, kept, or the removal error.
func removeContent(ctx context.Context, tx pgx.Tx, sha string, size int64, remove FileRemover) (removed bool, err error) {
	present, err := contentPresentTx(ctx, tx, sha)
	if err != nil || present || size == 0 {
		return false, err
	}
	if err := remove(sha); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, &removeError{err}
	}
	return true, nil
}

// removeError is a file that could not be removed (not a database error).
type removeError struct{ err error }

func (e *removeError) Error() string { return "artifact file not removed" }
func (e *removeError) Unwrap() error { return e.err }

func removeDeletionFiles(ctx context.Context, tx pgx.Tx, d ProjectDeletion, remove FileRemover) (ProjectDeletion, error) {
	rows, err := tx.Query(ctx, "SELECT sha256,size_bytes FROM project_deletion_files WHERE project_id=$1 AND failed_at IS NULL ORDER BY sha256 LIMIT $2", d.ProjectID, deletionFileBatch)
	if err != nil {
		return d, err
	}
	files, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Blob])
	if err != nil {
		return d, err
	}
	if len(files) > 0 {
		if remove == nil {
			d.State, d.FailureReason = DeletionFailed, reasonp(DeletionFailNoArtifacts)
			return d, nil
		}
		busy, err := tryFilesLock(ctx, tx)
		if err != nil {
			return d, err
		}
		if busy != "" {
			d.WaitingReason = reasonp(busy)
			return d, nil
		}
		for _, f := range files {
			removed, err := removeContent(ctx, tx, f.SHA256, f.Size, remove)
			var re *removeError
			switch {
			case errors.As(err, &re):
				d.FilesFailed++
				if _, err := tx.Exec(ctx, "UPDATE project_deletion_files SET failed_at=clock_timestamp() WHERE project_id=$1 AND sha256=$2", d.ProjectID, f.SHA256); err != nil {
					return d, err
				}
				continue
			case err != nil:
				return d, err
			case removed:
				d.FilesRemoved++
			default:
				d.FilesKept++
			}
			if _, err := tx.Exec(ctx, "DELETE FROM project_deletion_files WHERE project_id=$1 AND sha256=$2", d.ProjectID, f.SHA256); err != nil {
				return d, err
			}
		}
		if len(files) == deletionFileBatch {
			return d, nil
		}
	}
	var failed int64
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM project_deletion_files WHERE project_id=$1", d.ProjectID).Scan(&failed); err != nil {
		return d, err
	}
	if failed > 0 {
		// Never finished while bytes remain: visible and retryable.
		d.State, d.FailureReason = DeletionFailed, reasonp(DeletionFailFiles)
		return d, nil
	}
	d.Phase = DeletionPhaseFinishing
	return d, nil
}

// ProjectDeletions lists the deletions actor may see, newest first: an
// administrator (all true) every deletion, anyone else those of projects
// they own or deletions they asked for. Completed deletions older than 30
// days are left out.
func (s *Store) ProjectDeletions(ctx context.Context, actor string, all bool) ([]ProjectDeletion, error) {
	if !validIDs(actor) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]ProjectDeletion, error) {
		rows, err := tx.Query(ctx, "SELECT "+deletionColumns+` FROM project_deletions
			WHERE ($2 OR owner_id=$1 OR requested_by=$1) AND (state<>'completed' OR finished_at>clock_timestamp()-interval '30 days')
			ORDER BY requested_at DESC,project_id LIMIT 100`, actor, all)
		if err != nil {
			return nil, err
		}
		out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProjectDeletion, error) { return readDeletion(row) })
		if err != nil {
			return nil, err
		}
		for i := range out {
			if err := blockingRuns(ctx, tx, &out[i]); err != nil {
				return nil, err
			}
		}
		if out == nil {
			out = []ProjectDeletion{}
		}
		return out, nil
	})
}

func blockingRuns(ctx context.Context, tx pgx.Tx, d *ProjectDeletion) error {
	d.BlockingRuns = []string{}
	if deref(d.WaitingReason) != DeletionWaitRecovery {
		return nil
	}
	rows, err := tx.Query(ctx, "SELECT id::text FROM runs WHERE project_id=$1 AND status='recovery_required' ORDER BY created_at,id LIMIT $2", d.ProjectID, deletionBlockingRunsShow)
	if err != nil {
		return err
	}
	d.BlockingRuns, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if d.BlockingRuns == nil {
		d.BlockingRuns = []string{}
	}
	return err
}

// ProjectDeletionOf is one deletion for actor (see ProjectDeletions).
func (s *Store) ProjectDeletionOf(ctx context.Context, actor, project string, all bool) (ProjectDeletion, error) {
	if !validIDs(actor, project) {
		return ProjectDeletion{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ProjectDeletion, error) {
		d, err := readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE project_id=$1 AND ($3 OR owner_id=$2 OR requested_by=$2)", project, actor, all))
		if err != nil {
			return d, err
		}
		return d, blockingRuns(ctx, tx, &d)
	})
}

// RetryProjectDeletion runs a failed deletion again from where it stopped
// (the project's owner, the requester or an administrator with all true).
// Files that could not be removed are tried again. Any other state is
// ErrConflict.
func (s *Store) RetryProjectDeletion(ctx context.Context, actor, project string, all bool) (ProjectDeletion, error) {
	if !validIDs(actor, project) {
		return ProjectDeletion{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ProjectDeletion, error) {
		d, err := readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE project_id=$1 AND ($3 OR owner_id=$2 OR requested_by=$2) FOR UPDATE", project, actor, all))
		if err != nil {
			return d, err
		}
		if d.State != DeletionFailed {
			return d, domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, "UPDATE project_deletion_files SET failed_at=NULL WHERE project_id=$1", project); err != nil {
			return d, err
		}
		reason := deref(d.FailureReason)
		if _, err := tx.Exec(ctx, `UPDATE project_deletions SET state='running',failure_reason=NULL,waiting_reason=NULL,unit_errors=0,restarts=0,
			files_failed=0,retries=retries+1,updated_at=clock_timestamp() WHERE project_id=$1`, project); err != nil {
			return d, err
		}
		e := userAudit(ctx, actor, AuditProjectDeletionRetried).target("project", project).in(project).with(map[string]any{"failure": reason})
		if err := writeAudit(ctx, tx, e); err != nil {
			return d, err
		}
		d, err = readDeletion(tx.QueryRow(ctx, "SELECT "+deletionColumns+" FROM project_deletions WHERE project_id=$1", project))
		if err != nil {
			return d, err
		}
		return d, blockingRuns(ctx, tx, &d)
	})
}

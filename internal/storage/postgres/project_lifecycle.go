package postgres

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Project rename, archive and delete (docs/API.md#프로젝트-관리, decision A83).

var (
	// ErrProjectArchived: an archived project takes no new run (manual,
	// retry, schedule, pull request or webhook). Unarchive it first.
	ErrProjectArchived = fmt.Errorf("%w: the project is archived", domain.ErrConflict)
	// ErrProjectBusy: a project with a run that can still change (queued,
	// running, cancelling or awaiting recovery) cannot be deleted.
	ErrProjectBusy = fmt.Errorf("%w: the project has a run that has not finished", domain.ErrConflict)
	// ErrProjectTooLarge: the deletion could not finish within the caller's
	// deadline (or a statement ran out of time) and was rolled back. Asking
	// again fails the same way, so it is not a transient error.
	ErrProjectTooLarge = fmt.Errorf("%w: the project is too large to delete in one request", domain.ErrConflict)
)

// deleteBatchSize bounds the rows one DELETE statement of a project deletion
// removes, so no statement nears the connection's statement timeout however
// many events a project has. Tests lower it; afterDeleteBatch (tests only)
// runs after each batch.
var (
	deleteBatchSize  = 5000
	afterDeleteBatch func()
)

// deleteInBatches removes the rows of table matching where ($1 is the
// project) deleteBatchSize at a time, until none is left.
func deleteInBatches(ctx context.Context, tx pgx.Tx, table, where, project string) error {
	q := "DELETE FROM " + table + " WHERE ctid = ANY(ARRAY(SELECT ctid FROM " + table + " WHERE " + where + " LIMIT $2))"
	for {
		tag, err := tx.Exec(ctx, q, project, deleteBatchSize)
		if err != nil {
			return err
		}
		if afterDeleteBatch != nil {
			afterDeleteBatch()
		}
		if tag.RowsAffected() < int64(deleteBatchSize) {
			return nil
		}
	}
}

// deletionError names a deletion that ran out of time (the caller's
// deadline, or a statement the server cancelled) as ErrProjectTooLarge. A
// caller that went away (cancelled, not timed out) keeps its own error.
func deletionError(ctx context.Context, err error) error {
	var pgerr *pgconn.PgError
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &pgerr) && pgerr.Code == "57014") {
		return ErrProjectTooLarge
	}
	return err
}

// MaxProjectName is the longest project name in characters, the
// registration rule (cleanLabel), so any registered name can be renamed to.
const MaxProjectName = 200

// cleanProjectName trims surrounding space and checks a project name as
// registration does: not blank, at most MaxProjectName characters, valid
// UTF-8 without control characters.
func cleanProjectName(name string) (string, bool) {
	if !utf8.ValidString(name) {
		return "", false
	}
	return cleanLabel(name, MaxProjectName)
}

// requireUnarchived refuses new work in an archived project. The caller
// holds the project row lock (requireProject with run or manage).
func requireUnarchived(ctx context.Context, tx pgx.Tx, project string) error {
	var archived bool
	if err := tx.QueryRow(ctx, "SELECT archived_at IS NOT NULL FROM projects WHERE id=$1", project).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return ErrProjectArchived
	}
	return nil
}

// RenameProject sets the project's name (owner or manager). The new name is
// trimmed; the same name again changes nothing and records nothing.
func (s *Store) RenameProject(ctx context.Context, actor, id, name string) error {
	clean, ok := cleanProjectName(name)
	if !validIDs(actor, id) || !ok {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireProject(ctx, tx, actor, id, true, false); err != nil {
			return false, err
		}
		var previous string
		if err := tx.QueryRow(ctx, "SELECT name FROM projects WHERE id=$1", id).Scan(&previous); err != nil {
			return false, err
		}
		if previous == clean {
			return false, nil
		}
		if _, err := tx.Exec(ctx, "UPDATE projects SET name=$2 WHERE id=$1", id, clean); err != nil {
			return false, err
		}
		e := userAudit(ctx, actor, AuditProjectRenamed).target("project", id).in(id).with(map[string]any{"name": truncateAudit(clean), "previous_name": truncateAudit(previous)})
		return true, writeAudit(ctx, tx, e)
	})
	return err
}

// SetProjectArchived archives (archived true) or unarchives the project
// (owner or manager). Setting the state it already has changes nothing and
// records nothing; changed says whether it moved. Runs already accepted keep
// going: archiving stops new runs, it does not cancel.
func (s *Store) SetProjectArchived(ctx context.Context, actor, id string, archived bool) (bool, error) {
	if !validIDs(actor, id) {
		return false, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireProject(ctx, tx, actor, id, true, false); err != nil {
			return false, err
		}
		tag, err := tx.Exec(ctx, "UPDATE projects SET archived_at=CASE WHEN $2 THEN clock_timestamp() END WHERE id=$1 AND (archived_at IS NOT NULL)<>$2", id, archived)
		if err != nil || tag.RowsAffected() == 0 {
			return false, err
		}
		action := AuditProjectUnarchived
		if archived {
			action = AuditProjectArchived
		}
		return true, writeAudit(ctx, tx, userAudit(ctx, actor, action).target("project", id).in(id))
	})
}

// ProjectDeletion is what DeleteProject removed. FreedBlobs are the artifact
// contents no remaining row references; the caller deletes those files after
// the commit, checking ContentPresent first (as retention does).
type ProjectDeletion struct {
	Name       string
	Runs       int64
	FreedBlobs []Blob
}

// DeleteProject permanently removes a project and everything recorded under
// it (owner only; managers get ErrForbidden, non-members ErrNotFound). A
// project with a run that is not terminal is ErrProjectBusy. The audit log
// keeps every row of the project and gains a project.deleted row.
//
// The rows are deleted children first in one transaction with the
// foreign keys left RESTRICT, each table in bounded batches. A deletion that
// runs out of time is rolled back and reported as ErrProjectTooLarge. The immutable tables let a DELETE through only
// while codeye.purge_project names this project (migration 0017); each
// statement below names its rows by this project's runs, attempts or
// schedules. Two pairs reference each other (attempts and their result
// manifest artifacts; the project and its current revision), so each pair
// goes in one statement.
func (s *Store) DeleteProject(ctx context.Context, actor, id string) (ProjectDeletion, error) {
	if !validIDs(actor, id) {
		return ProjectDeletion{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ProjectDeletion, error) {
		var out ProjectDeletion
		// Lock order as enqueue, claim and the schedule materializer: the
		// project row first, so no run can start while it goes.
		if err := requireProject(ctx, tx, actor, id, true, false); err != nil {
			return out, err
		}
		var owner string
		if err := tx.QueryRow(ctx, "SELECT owner_id::text,name FROM projects WHERE id=$1", id).Scan(&owner, &out.Name); err != nil {
			return out, err
		}
		if owner != actor {
			return out, domain.ErrForbidden
		}
		var busy bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE project_id=$1 AND status IN "+nonTerminalRuns+"), (SELECT count(*) FROM runs WHERE project_id=$1)", id).Scan(&busy, &out.Runs); err != nil {
			return out, err
		}
		if busy {
			return out, ErrProjectBusy
		}
		// A content is freed when no present row of another project references
		// it (the store is content-addressed and shared).
		rows, err := tx.Query(ctx, `SELECT a.sha256,min(a.size_bytes) FROM artifacts a
			WHERE a.project_id=$1 AND a.finalized AND a.storage_key IS NOT NULL AND a.content_removed_at IS NULL
			AND NOT EXISTS(SELECT 1 FROM artifacts b WHERE b.sha256=a.sha256 AND b.project_id<>$1 AND b.storage_key IS NOT NULL AND b.content_removed_at IS NULL)
			GROUP BY a.sha256 ORDER BY a.sha256`, id)
		if err != nil {
			return out, err
		}
		if out.FreedBlobs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Blob]); err != nil {
			return out, err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('codeye.purge_project',$1,true)", id); err != nil {
			return out, err
		}
		const runsOf = "(SELECT id FROM runs WHERE project_id=$1)"
		const attemptsOf = "(SELECT a.id FROM attempts a JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1)"
		type step struct{ table, where string }
		for _, st := range []step{
			{"finding_reviews", "project_id=$1"},
			{"finding_issues", "project_id=$1"},
			{"pull_request_comments", "project_id=$1"},
			{"github_webhook_deliveries", "project_id=$1"},
			{"evidence", "project_id=$1"},
			{"reports", "project_id=$1"},
			{"report_rejections", "run_id IN " + runsOf},
			{"task_executions", "run_id IN " + runsOf},
			{"node_commands", "attempt_id IN " + attemptsOf},
			{"capacity_reservations", "attempt_id IN " + attemptsOf},
			{"node_claims", "attempt_id IN " + attemptsOf},
			{"attempt_client_events", "attempt_id IN " + attemptsOf},
			// Every artifact but the result manifests the attempts still name.
			{"artifacts", "project_id=$1 AND id NOT IN (SELECT result_manifest_id FROM attempts WHERE run_id IN " + runsOf + " AND result_manifest_id IS NOT NULL)"},
		} {
			if err := deleteInBatches(ctx, tx, st.table, st.where, id); err != nil {
				return out, deletionError(ctx, err)
			}
		}
		// attempts.result_manifest_id and artifacts.attempt_id reference each
		// other: the remaining manifests (one per attempt at most) go with them.
		if _, err := tx.Exec(ctx, "WITH gone AS (DELETE FROM artifacts WHERE project_id=$1) DELETE FROM attempts WHERE run_id IN "+runsOf, id); err != nil {
			return out, deletionError(ctx, err)
		}
		for _, st := range []step{
			{"tasks", "run_id IN " + runsOf},
			{"events", "run_id IN " + runsOf},
			{"runs", "project_id=$1"},
			{"schedule_occurrences", "schedule_id IN (SELECT id FROM schedules WHERE project_id=$1)"},
			{"schedules", "project_id=$1"},
			{"snapshot_locations", "snapshot_id IN (SELECT id FROM snapshots WHERE project_id=$1)"},
			{"snapshots", "project_id=$1"},
			{"project_dispatch", "project_id=$1"},
			{"project_members", "project_id=$1"},
		} {
			if err := deleteInBatches(ctx, tx, st.table, st.where, id); err != nil {
				return out, deletionError(ctx, err)
			}
		}
		// projects.current_revision and project_revisions.project_id reference each other.
		if _, err := tx.Exec(ctx, "WITH gone AS (DELETE FROM project_revisions WHERE project_id=$1) DELETE FROM projects WHERE id=$1", id); err != nil {
			return out, deletionError(ctx, err)
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('codeye.purge_project','',true)"); err != nil {
			return out, err
		}
		e := userAudit(ctx, actor, AuditProjectDeleted).target("project", id).in(id).with(map[string]any{"name": truncateAudit(out.Name), "runs": out.Runs})
		return out, writeAudit(ctx, tx, e)
	})
}

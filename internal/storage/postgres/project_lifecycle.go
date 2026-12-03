package postgres

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Project rename, archive and delete (docs/API.md#프로젝트-관리, decision A83).

var (
	// ErrProjectArchived: an archived project takes no new run (manual,
	// retry, schedule, pull request or webhook). Unarchive it first.
	ErrProjectArchived = fmt.Errorf("%w: the project is archived", domain.ErrConflict)
	// ErrProjectBusy: a project with a run that awaits a person's recovery
	// confirmation cannot be deleted: once the deletion starts the project
	// (and that run's page) is no longer reachable from the web.
	ErrProjectBusy = fmt.Errorf("%w: the project has a run that awaits a recovery confirmation", domain.ErrConflict)
)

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

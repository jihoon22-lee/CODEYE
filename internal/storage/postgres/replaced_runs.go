package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// replacedProfileSQL is true for a run whose stored request names one of
// domain.ReplacedProfiles ($2).
const replacedProfileSQL = `request->>'profile'=ANY($2::text[])`

// CancelReplacedRuns ends the queued runs whose stored request asks for an
// analysis the service no longer has (domain.ReplacedProfiles). A stored
// request never changes and no claim takes one of these, so they would wait
// for ever: they are cancelled with profile_replaced, whatever nodes and pools
// there are, and their retry is a new run of the same scope. A run a node
// still works on is left to end there. At most 100 runs per call.
func (s *Store) CancelReplacedRuns(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM runs WHERE status=$1 AND `+replacedProfileSQL+` ORDER BY created_at,id LIMIT 100`,
		string(domain.RunQueued), domain.ReplacedProfiles)
	if err != nil {
		return 0, classify(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, classify(err)
	}
	cancelled := 0
	for _, id := range ids {
		done, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
			project, err := runProject(ctx, tx, id)
			if err != nil {
				return false, err
			}
			// Lock order: project, then run (as every writer).
			if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE id=$1 FOR SHARE", project); err != nil {
				return false, err
			}
			r, err := lockRun(ctx, tx, id)
			if err != nil {
				return false, err
			}
			var unreleased bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND status!='released')", r.ID).Scan(&unreleased); err != nil {
				return false, err
			}
			if r.Status != domain.RunQueued || unreleased {
				return false, nil
			}
			if _, err := tx.Exec(ctx, "UPDATE tasks SET status=$2,version=version+1,reason=$3,finished_at=clock_timestamp() WHERE run_id=$1 AND status IN ('queued','blocked')",
				r.ID, string(domain.TaskCancelled), nodeproto.ReasonProfileReplaced); err != nil {
				return false, err
			}
			return true, transitionRun(ctx, tx, &r, domain.RunCancelled, "run.cancel_requested", map[string]any{"status": domain.RunCancelled, "reason": nodeproto.ReasonProfileReplaced})
		})
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			return cancelled, err
		}
		if done {
			cancelled++
		}
	}
	return cancelled, nil
}

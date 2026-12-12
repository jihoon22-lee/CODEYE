package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// RecoveryOperatorConfirmed is the reason of the attempt.cleanup_confirmed
// event when a person, not the owning node, confirmed the cleanup.
const RecoveryOperatorConfirmed = "operator_confirmed"

// Recovery is the outcome of ConfirmRecovery: the run after the
// confirmation, and the run that runs again with how (RetrySameRun or
// RetryNewRun). Finished is set when the attempt had finished with results:
// the run then ends with them (completed, partial or failed by its report,
// or finalizing until the report is published) and nothing is queued
// (A140). Otherwise the confirmed run is failed, and Requeued is nil when
// the work was not queued again (RequeueError says why).
type Recovery struct {
	Confirmed    Run
	AttemptID    string
	Epoch        int64
	Finished     bool
	Requeued     *Run
	How          string
	RequeueError error
}

// recoveryEnd is what confirming the cleanup of a recovery_required attempt
// does to its run.
type recoveryEnd struct {
	// finish: the attempt finished with results and no report of it was
	// refused, so the run ends with those results instead of running again.
	finish bool
	// report is the status of the report already published for the attempt
	// (nil: not yet published; the publisher does it once the run is
	// finalizing).
	report *string
}

// readRecoveryEnd reads recoveryEnd for attempt a, before its cleanup is
// marked confirmed (finishedUnconfirmedSQL looks at the uncertain state).
func readRecoveryEnd(ctx context.Context, tx pgx.Tx, attempt string) (recoveryEnd, error) {
	var e recoveryEnd
	err := tx.QueryRow(ctx, "SELECT "+finishedUnconfirmedSQL("a")+` AND NOT EXISTS(SELECT 1 FROM report_rejections x WHERE x.attempt_id=a.id),
		(SELECT p.status FROM reports p WHERE p.attempt_id=a.id ORDER BY p.revision DESC LIMIT 1)
		FROM attempts a WHERE a.id=$1`, attempt).Scan(&e.finish, &e.report)
	return e, err
}

// finishRecovered ends the run of a finished attempt whose cleanup was just
// confirmed: finalizing (event kind with payload), then the status of the
// report already published for it. The tasks are all terminal already (the
// node reported succeeded or partial, which needs that).
func finishRecovered(ctx context.Context, tx pgx.Tx, r *Run, e recoveryEnd, kind string, payload map[string]any) error {
	payload["ends_with"] = "results"
	if err := transitionRun(ctx, tx, r, domain.RunFinalizing, kind, payload); err != nil {
		return err
	}
	if e.report == nil {
		return nil
	}
	return transitionRun(ctx, tx, r, domain.RunStatus(*e.report), "run.status", map[string]any{"status": *e.report, "reason": "report_published_before_cleanup_confirmed"})
}

// ConfirmRecovery records a person's confirmation that the processes of a
// recovery_required run's attempt are gone. A run whose attempt finished
// with results ends with them (A140); any other run is queued again.
//
// Cleanup the node could not confirm is never treated as clean on its own:
// this call is the evidence, written as a run.recovery_confirmed audit row in
// the same transaction that releases the attempt and its reservation and
// settles the run (event attempt.cleanup_confirmed, reason
// operator_confirmed). by is
// the operator CLI or a user who may run the project (the permission of
// retry). A run that is not recovery_required is ErrConflict.
//
// A finished attempt's run (finishedUnconfirmedSQL, no refused report) goes
// to finalizing and, when its report is already published, on to that
// report's status in the same transaction; nothing is queued and an archived
// project needs nothing either. Any other run is failed with its open tasks
// closed and then queued again through RetryRun. A user retries as themselves;
// the operator CLI retries on behalf of the run's requester (audit actor
// system), whose permission the claim checks again. If that second step
// fails, the confirmation stands and the run is an ordinary failed run
// (Recovery.RequeueError).
func (s *Store) ConfirmRecovery(ctx context.Context, by Principal, runID string) (Recovery, error) {
	if !by.valid() || !validIDs(runID) {
		return Recovery{}, domain.ErrInvalid
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (Recovery, error) {
		var rec Recovery
		var r Run
		var err error
		if by.operator {
			project, err := runProject(ctx, tx, runID)
			if err != nil {
				return rec, err
			}
			if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE id=$1 FOR UPDATE", project); err != nil {
				return rec, err
			}
			r, err = lockRun(ctx, tx, runID)
			if err != nil {
				return rec, err
			}
		} else if r, err = authorizeRun(ctx, tx, by.user, runID, true); err != nil {
			return rec, err
		}
		if r.Status != domain.RunRecoveryRequired {
			return Recovery{Confirmed: r}, domain.ErrConflict
		}
		var a attempt
		a, err = readAttempt(tx.QueryRow(ctx, "SELECT "+attemptColumns+" FROM attempts WHERE run_id=$1 AND status='recovery_required' FOR UPDATE", r.ID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Recovery{Confirmed: r}, domain.ErrConflict
			}
			return rec, err
		}
		end, err := readRecoveryEnd(ctx, tx, a.ID)
		if err != nil {
			return rec, err
		}
		if _, err = tx.Exec(ctx, "UPDATE attempts SET status='released',cleanup_state='confirmed' WHERE id=$1", a.ID); err != nil {
			return rec, err
		}
		if err = releaseReservation(ctx, tx, a.ID); err != nil {
			return rec, err
		}
		// The node that ran the attempt learns the confirmation from its
		// heartbeat answer (operator_recovery.go).
		if err = recordOperatorRecovery(ctx, tx, a); err != nil {
			return rec, err
		}
		payload := map[string]any{"attempt_id": a.ID, "reason": RecoveryOperatorConfirmed}
		if end.finish {
			err = finishRecovered(ctx, tx, &r, end, "attempt.cleanup_confirmed", payload)
		} else {
			if payload["closed_tasks"], err = closeTasks(ctx, tx, r.ID, a.ID, domain.RunFailed); err != nil {
				return rec, err
			}
			err = transitionRun(ctx, tx, &r, domain.RunFailed, "attempt.cleanup_confirmed", payload)
		}
		if err != nil {
			return rec, err
		}
		e := principalAudit(by, AuditRecoveryConfirmed).target("run", r.ID).in(r.ProjectID).with(map[string]any{"epoch": a.Epoch, "status": string(domain.RunRecoveryRequired)})
		if err = writeAudit(ctx, tx, e); err != nil {
			return rec, err
		}
		return Recovery{Confirmed: r, AttemptID: a.ID, Epoch: a.Epoch, Finished: end.finish}, nil
	})
	if err != nil || out.Finished {
		return out, err
	}
	actor, retryCtx := by.user, ctx
	if by.operator {
		actor, retryCtx = out.Confirmed.ActorID, asSystem(ctx)
	}
	next, how, err := s.RetryRun(retryCtx, actor, runID)
	if err != nil {
		out.RequeueError = err
		return out, nil
	}
	out.Requeued, out.How = &next, how
	return out, nil
}

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

type Lease struct {
	ID, RunID, NodeID, WorkerID string
	Number, Epoch               int64
	ExpiresAt                   time.Time
}
type Ownership struct {
	AttemptID, NodeID, WorkerID string
	Epoch                       int64
}
type attempt struct {
	Lease
	Status, Cleanup    string
	Digest, Completion *string
}

const attemptColumns = "id::text,run_id::text,node_id::text,worker_id::text,number,epoch,expires_at,status,cleanup_state,completion_digest,completion_status"

func readAttempt(row pgx.Row) (attempt, error) {
	var a attempt
	err := row.Scan(&a.ID, &a.RunID, &a.NodeID, &a.WorkerID, &a.Number, &a.Epoch, &a.ExpiresAt, &a.Status, &a.Cleanup, &a.Digest, &a.Completion)
	return a, err
}
func validOwner(o Ownership) bool { return validIDs(o.AttemptID, o.NodeID, o.WorkerID) && o.Epoch > 0 }
func lockAttempt(ctx context.Context, tx pgx.Tx, id string) (Run, attempt, error) {
	// The two foreign keys are immutable. Take the project share lock
	// before returning the run ID to the locking read. The run and the
	// attempt must still be locked in that order, including for cleanup
	// after an ACL change.
	r, err := readRun(tx.QueryRow(ctx, `WITH locked_project AS MATERIALIZED (
		SELECT a.run_id FROM attempts a
		JOIN runs r ON r.id=a.run_id JOIN projects p ON p.id=r.project_id
		WHERE a.id=$1 FOR SHARE OF p
	) SELECT `+runColumns+` FROM runs WHERE id=(SELECT run_id FROM locked_project) FOR UPDATE`, id))
	if err != nil {
		return r, attempt{}, err
	}
	a, err := readAttempt(tx.QueryRow(ctx, "SELECT "+attemptColumns+" FROM attempts WHERE id=$1 FOR UPDATE", id))
	return r, a, err
}
func sameOwner(r Run, a attempt, o Ownership) bool {
	return a.NodeID == o.NodeID && a.WorkerID == o.WorkerID && a.Epoch == o.Epoch && r.LeaseEpoch == o.Epoch
}
func ownsAttempt(r Run, a attempt, o Ownership) bool {
	return sameOwner(r, a, o) && a.Status == "leased" && !r.Status.Terminal() &&
		r.Status != domain.RunQueued && r.Status != domain.RunRecoveryRequired
}
func activeLease(ctx context.Context, tx pgx.Tx, r Run, a attempt, o Ownership) error {
	if !ownsAttempt(r, a, o) {
		return domain.ErrStaleAttempt
	}
	var valid bool
	if err := tx.QueryRow(ctx, "SELECT expires_at>clock_timestamp() FROM attempts WHERE id=$1", a.ID).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return domain.ErrStaleAttempt
	}
	return nil
}

// BeginAttempt reserves ownership only. The claim path must also perform resource admission
// atomically before exposing a production claim endpoint.
func (s *Store) BeginAttempt(ctx context.Context, run, node, worker string, ttl time.Duration) (Lease, error) {
	if !validIDs(run, node, worker) || ttl < time.Second || ttl > time.Hour {
		return Lease{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Lease, error) {
		var actor string
		if err := tx.QueryRow(ctx, "SELECT actor_id::text FROM runs WHERE id=$1", run).Scan(&actor); err != nil {
			return Lease{}, err
		}
		r, err := authorizeRun(ctx, tx, actor, run, true)
		if err != nil {
			return Lease{}, err
		}
		if r.Status != domain.RunQueued {
			return Lease{}, domain.ErrConflict
		}
		var active bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE run_id=$1 AND status!='released')", run).Scan(&active); err != nil {
			return Lease{}, err
		}
		if active {
			return Lease{}, domain.ErrConflict
		}
		a, err := readAttempt(tx.QueryRow(ctx, "INSERT INTO attempts(id,run_id,node_id,worker_id,number,epoch,expires_at,status) SELECT $1,$2,$3,$4,coalesce(max(number),0)+1,$5,clock_timestamp()+$6*interval '1 second','leased' FROM attempts WHERE run_id=$2 RETURNING "+attemptColumns, domain.NewID(), run, node, worker, r.LeaseEpoch+1, ttl.Seconds()))
		if err != nil {
			return Lease{}, err
		}
		_, err = tx.Exec(ctx, "UPDATE runs SET lease_epoch=$2,status='preparing' WHERE id=$1", run, a.Epoch)
		if err != nil {
			return Lease{}, err
		}
		r.Status = domain.RunPreparing
		r.LeaseEpoch = a.Epoch
		err = appendEvent(ctx, tx, &r, "attempt.leased", map[string]any{"attempt_id": a.ID, "epoch": a.Epoch}, true)
		return a.Lease, err
	})
}
func (s *Store) Heartbeat(ctx context.Context, o Ownership, ttl time.Duration) (Lease, error) {
	if !validOwner(o) || ttl < time.Second || ttl > time.Hour {
		return Lease{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Lease, error) {
		r, a, err := lockAttempt(ctx, tx, o.AttemptID)
		if err != nil {
			return Lease{}, err
		}
		return renewLease(ctx, tx, r, a, o, ttl)
	})
}

// The caller holds both row locks. A separate expiry check could pass
// and then the write could wait until after the old lease had expired.
func renewLease(ctx context.Context, tx pgx.Tx, r Run, a attempt, o Ownership, ttl time.Duration) (Lease, error) {
	if !ownsAttempt(r, a, o) {
		return Lease{}, domain.ErrStaleAttempt
	}
	err := tx.QueryRow(ctx, `UPDATE attempts
		SET expires_at=clock_timestamp()+$2*interval '1 second'
		WHERE id=$1 AND expires_at>clock_timestamp()
		RETURNING expires_at`, a.ID, ttl.Seconds()).Scan(&a.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lease{}, domain.ErrStaleAttempt
	}
	return a.Lease, err
}
func (s *Store) Advance(ctx context.Context, o Ownership, expected int64, next domain.RunStatus) (Run, error) {
	if !validOwner(o) || expected < 1 {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		r, a, err := lockAttempt(ctx, tx, o.AttemptID)
		if err != nil {
			return r, err
		}
		if err = activeLease(ctx, tx, r, a, o); err != nil {
			return r, err
		}
		err = advanceTx(ctx, tx, &r, &expected, next)
		return r, err
	})
}

// advanceTx moves the locked run to running/finalizing/cancelling. A nil
// expected skips the optimistic version check (node events: the owner is the
// only writer besides cancellation, which the transition table already fences).
func advanceTx(ctx context.Context, tx pgx.Tx, r *Run, expected *int64, next domain.RunStatus) error {
	if expected != nil && r.Version != *expected {
		return domain.ErrConflict
	}
	if next != domain.RunCancelling && (r.Status == domain.RunCancelRequested || r.Status == domain.RunCancelling) {
		return domain.ErrConflict
	}
	if (next != domain.RunRunning && next != domain.RunFinalizing && next != domain.RunCancelling) || !domain.CanTransitionRun(r.Status, next) || (next == domain.RunRunning && r.SnapshotID == nil) {
		return domain.ErrInvalid
	}
	return transitionRun(ctx, tx, r, next, "run.status", map[string]any{"status": next})
}

// receiptCurrent reports whether an accepted completion receipt still describes the
// run. A finalizing receipt stays valid once the report service settles the run:
// published as completed/partial/failed, rejected as failed, or a cancel request
// after completion settled as cancelled. The caller has already matched node,
// worker and epoch against both the attempt and the run, so a requeued run or a
// newer epoch never replays, and replay never mutates anything.
func receiptCurrent(stored string, current domain.RunStatus) bool {
	if string(current) == stored {
		return true
	}
	if stored != string(domain.RunFinalizing) {
		return false
	}
	switch current {
	case domain.RunCompleted, domain.RunPartial, domain.RunFailed, domain.RunCancelRequested, domain.RunCancelling, domain.RunCancelled:
		return true
	}
	return false
}

// FinishAttempt records execution/cleanup only. Successful outcomes remain finalizing
// until a later report service validates and publishes artifacts.
func (s *Store) FinishAttempt(ctx context.Context, o Ownership, outcome, cleanup string) (Run, error) {
	return s.finish(ctx, "", o, Completion{Outcome: outcome, Cleanup: cleanup})
}

// Completion is an attempt's final execution report. ResultManifestID must name
// a finalized result_manifest artifact of the attempt and is required for
// succeeded/partial when submitted by a node (CompleteAttempt).
type Completion struct {
	Outcome, Cleanup string
	ResultManifestID *string
	Reason           *string
	// CleanupNotes say why Cleanup is uncertain. finish keeps only valid
	// ones (nodeproto.NormalizeCleanupNotes) and none for confirmed
	// cleanup: an unknown or extra note is dropped, never a rejection.
	CleanupNotes []nodeproto.CleanupNote
}

// normalized returns c with its cleanup notes in the stored form.
func (c Completion) normalized() Completion {
	c.CleanupNotes = nodeproto.NormalizeCleanupNotes(c.CleanupNotes)
	if c.Cleanup != "uncertain" {
		c.CleanupNotes = nil
	}
	return c
}

func (c Completion) valid() bool {
	if c.Cleanup != "confirmed" && c.Cleanup != "uncertain" {
		return false
	}
	switch c.Outcome {
	case "succeeded", "partial", "failed", "cancelled", "skipped":
	default:
		return false
	}
	if c.ResultManifestID != nil && !validIDs(*c.ResultManifestID) {
		return false
	}
	return c.Reason == nil || reasonPattern.MatchString(*c.Reason)
}

// digest keeps the original form for a bare outcome/cleanup so earlier
// receipts replay; cleanup notes extend it only when there are any, so a
// completion without notes has the digest it always had.
func (c Completion) digest() string {
	base := c.baseDigest()
	if len(c.CleanupNotes) == 0 {
		return base
	}
	notes, _ := json.Marshal(c.CleanupNotes)
	return domain.Digest([]byte(base + "\x00cleanup_notes\x00" + string(notes)))
}

func (c Completion) baseDigest() string {
	if c.ResultManifestID == nil && c.Reason == nil {
		return domain.Digest([]byte(c.Outcome + "\x00" + c.Cleanup))
	}
	deref := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	return domain.Digest([]byte(c.Outcome + "\x00" + c.Cleanup + "\x00" + deref(c.ResultManifestID) + "\x00" + deref(c.Reason)))
}

// CompleteAttempt is FinishAttempt for an authenticated node. The attempt must
// belong to node (else ErrNotFound); succeeded/partial require a finalized
// result_manifest artifact of the attempt.
func (s *Store) CompleteAttempt(ctx context.Context, node string, o Ownership, c Completion) (Run, error) {
	if !validIDs(node) || node != o.NodeID {
		return Run{}, domain.ErrInvalid
	}
	if (c.Outcome == "succeeded" || c.Outcome == "partial") && c.ResultManifestID == nil {
		return Run{}, domain.ErrInvalid
	}
	return s.finish(ctx, node, o, c)
}

func (s *Store) finish(ctx context.Context, node string, o Ownership, c Completion) (Run, error) {
	if !validOwner(o) || !c.valid() {
		return Run{}, domain.ErrInvalid
	}
	c = c.normalized()
	var notes []byte
	if len(c.CleanupNotes) > 0 {
		notes, _ = json.Marshal(c.CleanupNotes)
	}
	digest := c.digest()
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		r, a, err := lockAttempt(ctx, tx, o.AttemptID)
		if err != nil {
			return r, err
		}
		if node != "" && a.NodeID != node {
			return r, domain.ErrNotFound
		}
		if !sameOwner(r, a, o) {
			return r, domain.ErrStaleAttempt
		}
		// Only an identical accepted payload whose receipt is still current is replayed
		// (see receiptCurrent). This path never mutates data or revives an expired lease.
		if a.Digest != nil {
			if *a.Digest == digest && a.Completion != nil && receiptCurrent(*a.Completion, r.Status) {
				return r, nil
			}
			return r, domain.ErrConflict
		}
		if err = activeLease(ctx, tx, r, a, o); err != nil {
			return r, err
		}
		if c.ResultManifestID != nil {
			var ok bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM artifacts WHERE id=$1 AND attempt_id=$2 AND role='result_manifest' AND finalized)", *c.ResultManifestID, a.ID).Scan(&ok); err != nil {
				return r, err
			}
			if !ok {
				return r, domain.ErrInvalid
			}
		}
		next := domain.RunFailed
		if c.Outcome == "succeeded" || c.Outcome == "partial" {
			if r.SnapshotID == nil || r.Status != domain.RunFinalizing {
				return r, domain.ErrInvalid
			}
			var total, pending, bad int
			if err = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE status IN('queued','blocked','running')),count(*) FILTER(WHERE required_for_verdict AND status!='succeeded') FROM tasks WHERE run_id=$1", r.ID).Scan(&total, &pending, &bad); err != nil {
				return r, err
			}
			if total == 0 || pending > 0 || (c.Outcome == "succeeded" && bad > 0) {
				return r, domain.ErrInvalid
			}
			next = domain.RunFinalizing
		}
		var basis *string
		if c.Outcome == "skipped" {
			// Only the attempt the controller told to skip (inputs_identified)
			// may end so, before any snapshot is fixed (A97).
			if c.ResultManifestID != nil || r.SnapshotID != nil {
				return r, domain.ErrInvalid
			}
			var decision *string
			if err = tx.QueryRow(ctx, "SELECT inputs_decision,inputs_basis_run_id::text FROM attempts WHERE id=$1", a.ID).Scan(&decision, &basis); err != nil {
				return r, err
			}
			if decision == nil || *decision != "skip" {
				return r, domain.ErrInvalid
			}
			next = domain.RunSkipped
		}
		if c.Outcome == "cancelled" || r.Status == domain.RunCancelRequested || r.Status == domain.RunCancelling {
			if r.Status != domain.RunCancelRequested && r.Status != domain.RunCancelling {
				return r, domain.ErrInvalid
			}
			next = domain.RunCancelled
		}
		status := "released"
		if c.Cleanup == "uncertain" {
			status = "recovery_required"
			next = domain.RunRecoveryRequired
		}
		// completion_outcome keeps what the node reported, which next no
		// longer says once uncertain cleanup made it recovery_required (A140).
		_, err = tx.Exec(ctx, "UPDATE attempts SET status=$2,cleanup_state=$3,completion_digest=$4,completion_status=$5,result_manifest_id=$6,completion_reason=$7,cleanup_notes=$8,completion_outcome=$9 WHERE id=$1", a.ID, status, c.Cleanup, digest, next, c.ResultManifestID, c.Reason, notes, c.Outcome)
		if err != nil {
			return r, err
		}
		if status == "released" {
			if err = releaseReservation(ctx, tx, a.ID); err != nil {
				return r, err
			}
		}
		// A node that could not load the run's fixed snapshot no longer holds
		// it (its copy was removed or damaged): a retry acquires anew instead
		// of being pinned to that node again.
		if c.Reason != nil && *c.Reason == "snapshot_unavailable" && r.SnapshotID != nil {
			if _, err = tx.Exec(ctx, "DELETE FROM snapshot_locations WHERE snapshot_id=$1 AND node_id=$2", *r.SnapshotID, a.NodeID); err != nil {
				return r, err
			}
		}
		// The Git host refused the owner's personal token this attempt
		// fetched with: its stored state says so until the owner saves or
		// checks it again, or removes it (A128). Only the service's own
		// agent (nodes.service_agent) can change it: another node never
		// held the token, so its report is not believed.
		if c.Reason != nil && *c.Reason == nodeproto.ReasonGitPersonalTokenRejected {
			if _, err = tx.Exec(ctx, `UPDATE user_git_credentials g SET state='rejected',last_check_result='git_rejected',checked_at=clock_timestamp(),updated_at=clock_timestamp()
				FROM attempts a JOIN runs ru ON ru.id=a.run_id JOIN projects p ON p.id=ru.project_id
				WHERE a.id=$1 AND a.source_credential='personal' AND g.user_id=p.owner_id AND g.host=a.source_credential_host
				AND EXISTS (SELECT 1 FROM nodes n WHERE n.id=a.node_id AND n.service_agent AND n.revoked_at IS NULL)`, a.ID); err != nil {
				return r, err
			}
		}
		// Cancellation is receipted as cancel_requested -> cancelling -> cancelled,
		// each with its own event, in this one transaction.
		if next == domain.RunCancelled && r.Status == domain.RunCancelRequested {
			if err = transitionRun(ctx, tx, &r, domain.RunCancelling, "run.status", map[string]any{"status": domain.RunCancelling}); err != nil {
				return r, err
			}
		}
		payload := map[string]any{"attempt_id": a.ID, "status": next, "cleanup_state": c.Cleanup}
		if c.Reason != nil {
			payload["reason"] = *c.Reason
		}
		if c.ResultManifestID != nil {
			payload["result_manifest_id"] = *c.ResultManifestID
		}
		if len(c.CleanupNotes) > 0 {
			payload["cleanup_notes"] = c.CleanupNotes
		}
		if next == domain.RunSkipped && basis != nil {
			payload["basis_run_id"] = *basis
		}
		// Confirmed cleanup of a failed/cancelled run settles its open tasks; uncertain
		// cleanup leaves them untouched until ConfirmCleanup.
		if status == "released" && (next == domain.RunFailed || next == domain.RunCancelled) {
			if payload["closed_tasks"], err = closeTasks(ctx, tx, r.ID, a.ID, next); err != nil {
				return r, err
			}
		}
		err = transitionRun(ctx, tx, &r, next, "attempt.finished", payload)
		return r, err
	})
}

// releaseReservation ends the attempt's capacity reservation, if it has one
// (attempts created by the BeginAttempt test path have none).
func releaseReservation(ctx context.Context, tx pgx.Tx, attempt string) error {
	_, err := tx.Exec(ctx, "UPDATE capacity_reservations SET released_at=clock_timestamp() WHERE attempt_id=$1 AND released_at IS NULL", attempt)
	return err
}

func (s *Store) ExpireAttempt(ctx context.Context, id string) (Run, error) {
	if !validIDs(id) {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		r, a, err := lockAttempt(ctx, tx, id)
		if err != nil {
			return r, err
		}
		var expired bool
		if err = tx.QueryRow(ctx, "SELECT expires_at<=clock_timestamp() FROM attempts WHERE id=$1", id).Scan(&expired); err != nil {
			return r, err
		}
		if a.Status != "leased" || !expired || a.Epoch != r.LeaseEpoch {
			return r, domain.ErrConflict
		}
		_, err = tx.Exec(ctx, "UPDATE attempts SET status='recovery_required',cleanup_state='uncertain' WHERE id=$1", id)
		if err != nil {
			return r, err
		}
		err = transitionRun(ctx, tx, &r, domain.RunRecoveryRequired, "attempt.expired", map[string]any{"attempt_id": id})
		return r, err
	})
}

// ConfirmCleanup is a reconciliation operation for the authenticated owning node.
// The caller must obtain actual process cleanup evidence; the store cannot inspect the OS.
func (s *Store) ConfirmCleanup(ctx context.Context, o Ownership) (Run, error) {
	return s.confirmCleanup(ctx, "", o)
}

// ConfirmCleanupNode is ConfirmCleanup for an authenticated node: the attempt
// must belong to node (else ErrNotFound). It also releases the reservation.
func (s *Store) ConfirmCleanupNode(ctx context.Context, node string, o Ownership) (Run, error) {
	if !validIDs(node) || node != o.NodeID {
		return Run{}, domain.ErrInvalid
	}
	return s.confirmCleanup(ctx, node, o)
}

func (s *Store) confirmCleanup(ctx context.Context, node string, o Ownership) (Run, error) {
	if !validOwner(o) {
		return Run{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Run, error) {
		r, a, err := lockAttempt(ctx, tx, o.AttemptID)
		if err != nil {
			return r, err
		}
		if node != "" && a.NodeID != node {
			return r, domain.ErrNotFound
		}
		if !sameOwner(r, a, o) {
			return r, domain.ErrStaleAttempt
		}
		if a.Status == "released" && a.Cleanup == "confirmed" {
			switch r.Status {
			case domain.RunFailed, domain.RunFinalizing, domain.RunCompleted, domain.RunPartial, domain.RunCancelled, domain.RunSkipped:
				return r, nil // a replay after the run was settled
			}
		}
		if a.Status != "recovery_required" || r.Status != domain.RunRecoveryRequired {
			return r, domain.ErrConflict
		}
		end, err := readRecoveryEnd(ctx, tx, a.ID)
		if err != nil {
			return r, err
		}
		_, err = tx.Exec(ctx, "UPDATE attempts SET status='released',cleanup_state='confirmed' WHERE id=$1", a.ID)
		if err != nil {
			return r, err
		}
		if err = releaseReservation(ctx, tx, a.ID); err != nil {
			return r, err
		}
		payload := map[string]any{"attempt_id": a.ID}
		// The node confirmed the cleanup itself later: a finished attempt's
		// run ends with its results like an operator's confirmation (A140).
		if end.finish {
			return r, finishRecovered(ctx, tx, &r, end, "attempt.cleanup_confirmed", payload)
		}
		if payload["closed_tasks"], err = closeTasks(ctx, tx, r.ID, a.ID, domain.RunFailed); err != nil {
			return r, err
		}
		err = transitionRun(ctx, tx, &r, domain.RunFailed, "attempt.cleanup_confirmed", payload)
		return r, err
	})
}

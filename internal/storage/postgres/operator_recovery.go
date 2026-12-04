package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// What the controller keeps about an operator's recovery confirmation
// (docs/EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길, decision A110): one
// attempt_operator_recoveries row per confirmed attempt, written by
// ConfirmRecovery in the transaction that releases the attempt. The row names
// the node, worker and lease epoch that ran the attempt. The node learns it
// in a heartbeat response and answers in a later heartbeat request; the row
// keeps the answer. Nothing here changes attempts.cleanup_state.

// recoveryRecheck is how long a node's "processes alive" or "unverifiable"
// answer stands before the confirmation is offered again.
const recoveryRecheck = time.Minute

// OperatorRecovery is the controller's record of one confirmation.
type OperatorRecovery struct {
	AttemptID      string
	RunID          string
	NodeID         string
	NodeName       *string
	WorkerID       string
	LeaseEpoch     int64
	ConfirmedAt    time.Time
	NodeState      string
	NodeCode       *string
	Verification   *string
	ProcessesAlive int
	AnsweredAt     *time.Time
}

const operatorRecoveryColumns = `r.attempt_id::text,r.run_id::text,r.node_id::text,n.name,r.worker_id::text,r.lease_epoch,r.confirmed_at,
	r.node_state,r.node_code,r.verification,r.processes_alive,r.answered_at`

const operatorRecoveryFrom = ` FROM attempt_operator_recoveries r LEFT JOIN nodes n ON n.id=r.node_id `

func scanOperatorRecovery(row pgx.CollectableRow) (OperatorRecovery, error) {
	var o OperatorRecovery
	err := row.Scan(&o.AttemptID, &o.RunID, &o.NodeID, &o.NodeName, &o.WorkerID, &o.LeaseEpoch, &o.ConfirmedAt, &o.NodeState, &o.NodeCode, &o.Verification, &o.ProcessesAlive, &o.AnsweredAt)
	o.ConfirmedAt = o.ConfirmedAt.UTC()
	if o.AnsweredAt != nil {
		t := o.AnsweredAt.UTC()
		o.AnsweredAt = &t
	}
	return o, err
}

// recordOperatorRecovery writes the confirmation row for a (inside the
// transaction of ConfirmRecovery).
func recordOperatorRecovery(ctx context.Context, tx pgx.Tx, a attempt) error {
	_, err := tx.Exec(ctx, `INSERT INTO attempt_operator_recoveries(attempt_id,run_id,node_id,worker_id,lease_epoch)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT (attempt_id) DO NOTHING`, a.ID, a.RunID, a.NodeID, a.WorkerID, a.Epoch)
	return err
}

// validRecoveryResult checks an answer in a heartbeat request.
func validRecoveryResult(r nodeproto.OperatorRecoveryResult) bool {
	if !validIDs(r.AttemptID) || r.ProcessesAlive < 0 || r.ProcessesAlive > 1<<20 {
		return false
	}
	if r.Code != "" && !reasonPattern.MatchString(r.Code) || r.Verification != "" && !reasonPattern.MatchString(r.Verification) {
		return false
	}
	switch r.State {
	case nodeproto.RecoveryAcknowledged:
		return r.Verification != "" && r.Code == ""
	case nodeproto.RecoveryProcessesAlive:
		return r.ProcessesAlive > 0
	case nodeproto.RecoveryUnverifiable, nodeproto.RecoveryRejected:
		return r.Code != ""
	}
	return false
}

// applyRecoveryResults records the node's answers inside a heartbeat
// transaction. An answer counts only for a row of this node: it names the
// attempt, and the row names the node, worker and lease epoch that ran it,
// so a node cannot answer for another node's attempt. An acknowledged or
// rejected row never changes again, so a duplicate or late answer is
// harmless.
func applyRecoveryResults(ctx context.Context, tx pgx.Tx, node string, results []nodeproto.OperatorRecoveryResult) error {
	for _, r := range results {
		if _, err := tx.Exec(ctx, `UPDATE attempt_operator_recoveries
			SET node_state=$3,node_code=NULLIF($4,''),verification=NULLIF($5,''),processes_alive=$6,answered_at=clock_timestamp()
			WHERE attempt_id=$1 AND node_id=$2 AND node_state IN ('pending','recovery_processes_alive','unverifiable')`,
			r.AttemptID, node, r.State, r.Code, r.Verification, r.ProcessesAlive); err != nil {
			return err
		}
	}
	return nil
}

// offerRecoveries lists the confirmations to offer the node now: those it has
// not answered, and those it answered "processes alive" or "unverifiable"
// more than recoveryRecheck ago. At most nodeproto.MaxOperatorRecoveries,
// oldest first, so an acknowledged confirmation is never offered again and
// the list cannot grow with the history.
func offerRecoveries(ctx context.Context, tx pgx.Tx, node string) ([]nodeproto.OperatorRecovery, error) {
	rows, err := tx.Query(ctx, `SELECT attempt_id::text,node_id::text,worker_id::text,lease_epoch,confirmed_at
		FROM attempt_operator_recoveries
		WHERE node_id=$1 AND (node_state='pending' OR (node_state IN ('recovery_processes_alive','unverifiable') AND answered_at<clock_timestamp()-$2*interval '1 millisecond'))
		ORDER BY confirmed_at,attempt_id LIMIT $3`, node, recoveryRecheck.Milliseconds(), nodeproto.MaxOperatorRecoveries)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (nodeproto.OperatorRecovery, error) {
		var o nodeproto.OperatorRecovery
		err := row.Scan(&o.AttemptID, &o.NodeID, &o.WorkerID, &o.LeaseEpoch, &o.ConfirmedAt)
		o.ConfirmedAt = o.ConfirmedAt.UTC()
		return o, err
	})
}

// RunOperatorRecoveries returns the confirmations of a run's attempts, oldest
// first (the run view shows whether the node has answered).
func (s *Store) RunOperatorRecoveries(ctx context.Context, runID string) ([]OperatorRecovery, error) {
	if !validIDs(runID) {
		return nil, domain.ErrInvalid
	}
	rows, err := s.pool.Query(ctx, "SELECT "+operatorRecoveryColumns+operatorRecoveryFrom+" WHERE r.run_id=$1 ORDER BY r.confirmed_at,r.attempt_id", runID)
	if err != nil {
		return nil, classify(err)
	}
	out, err := pgx.CollectRows(rows, scanOperatorRecovery)
	return out, classify(err)
}

// OperatorRecoveriesOpen returns the confirmations whose node has not
// acknowledged them (pending, processes alive, unverifiable, rejected), newest
// first and at most limit, with the total.
func (s *Store) OperatorRecoveriesOpen(ctx context.Context, limit int) ([]OperatorRecovery, int64, error) {
	if limit < 1 {
		return nil, 0, domain.ErrInvalid
	}
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM attempt_operator_recoveries WHERE node_state<>'acknowledged'").Scan(&total); err != nil {
		return nil, 0, classify(err)
	}
	rows, err := s.pool.Query(ctx, "SELECT "+operatorRecoveryColumns+operatorRecoveryFrom+" WHERE r.node_state<>'acknowledged' ORDER BY r.confirmed_at DESC,r.attempt_id LIMIT $1", limit)
	if err != nil {
		return nil, 0, classify(err)
	}
	out, err := pgx.CollectRows(rows, scanOperatorRecovery)
	return out, total, classify(err)
}

// ErrNoOperatorRecovery: no operator confirmed the attempt.
var ErrNoOperatorRecovery = errors.New("no operator recovery for the attempt")

// OperatorRecoveryOf returns the confirmation of an attempt, or
// ErrNoOperatorRecovery.
func (s *Store) OperatorRecoveryOf(ctx context.Context, attemptID string) (OperatorRecovery, error) {
	if !validIDs(attemptID) {
		return OperatorRecovery{}, domain.ErrInvalid
	}
	rows, err := s.pool.Query(ctx, "SELECT "+operatorRecoveryColumns+operatorRecoveryFrom+" WHERE r.attempt_id=$1", attemptID)
	if err != nil {
		return OperatorRecovery{}, classify(err)
	}
	out, err := pgx.CollectRows(rows, scanOperatorRecovery)
	if err != nil {
		return OperatorRecovery{}, classify(err)
	}
	if len(out) == 0 {
		return OperatorRecovery{}, ErrNoOperatorRecovery
	}
	return out[0], nil
}

// RecordRecoveryClosedByCleanup records that an operator closed the attempt
// in the node's journal with codeye cleanup (a node that cannot receive the
// message: revoked, replaced or stopped). The row must be the one
// ConfirmRecovery wrote.
func (s *Store) RecordRecoveryClosedByCleanup(ctx context.Context, attemptID string) error {
	if !validIDs(attemptID) {
		return domain.ErrInvalid
	}
	tag, err := s.pool.Exec(ctx, `UPDATE attempt_operator_recoveries
		SET node_state='acknowledged',node_code=NULL,verification=$2,processes_alive=0,answered_at=clock_timestamp()
		WHERE attempt_id=$1 AND node_state<>'acknowledged'`, attemptID, nodeproto.VerifiedClosedByCleanup)
	if err != nil {
		return classify(err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.OperatorRecoveryOf(ctx, attemptID); err != nil {
			return err
		}
	}
	return nil
}

// loadRunRecoveries reads the confirmations of run's attempts inside a view
// transaction.
func loadRunRecoveries(ctx context.Context, tx pgx.Tx, runID string) ([]OperatorRecovery, error) {
	rows, err := tx.Query(ctx, "SELECT "+operatorRecoveryColumns+operatorRecoveryFrom+" WHERE r.run_id=$1 ORDER BY r.confirmed_at,r.attempt_id", runID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanOperatorRecovery)
}

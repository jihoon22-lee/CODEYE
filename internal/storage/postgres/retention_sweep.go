package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// Periodic retention (docs/OPERATIONS.md#보존-정리, decision A98). The
// controller sweeps the raw artifact contents it holds; each agent sweeps
// its snapshot copies and workspaces and reports here. Mode report counts
// what apply would remove and removes nothing; apply removes. Every sweep is
// one retention_sweeps row whose counts are the visible result.

// Retention modes.
const (
	RetentionOff    = "off"
	RetentionReport = "report"
	RetentionApply  = "apply"
)

// Sweep scopes and outcomes.
const (
	SweepController  = "controller"
	SweepNode        = "node"
	SweepSucceeded   = "succeeded"
	SweepPartial     = "partial"
	SweepFailed      = "failed"
	SweepInterrupted = "interrupted"
)

// ValidRetentionMode reports whether m is a retention mode.
func ValidRetentionMode(m string) bool {
	return m == RetentionOff || m == RetentionReport || m == RetentionApply
}

// SweepRecord is one sweep as stored.
type SweepRecord struct {
	ID             string
	Scope          string
	NodeID         *string
	NodeName       *string
	Mode           string
	OlderThan      time.Duration
	StartedAt      time.Time
	FinishedAt     *time.Time
	Outcome        *string
	Reason         *string
	Candidates     int64
	CandidateBytes int64
	Removed        int64
	RemovedBytes   int64
	Failed         int64
	More           bool
	Detail         map[string]int64
}

const sweepColumns = `w.id::text,w.scope,w.node_id::text,n.name,w.mode,w.older_than_seconds,w.started_at,w.finished_at,w.outcome,w.reason,
	w.candidates,w.candidate_bytes,w.removed,w.removed_bytes,w.failed,w.more,w.detail`

const sweepFrom = ` FROM retention_sweeps w LEFT JOIN nodes n ON n.id=w.node_id `

func readSweep(row pgx.Row) (SweepRecord, error) {
	var r SweepRecord
	var secs int64
	var detail []byte
	err := row.Scan(&r.ID, &r.Scope, &r.NodeID, &r.NodeName, &r.Mode, &secs, &r.StartedAt, &r.FinishedAt, &r.Outcome, &r.Reason,
		&r.Candidates, &r.CandidateBytes, &r.Removed, &r.RemovedBytes, &r.Failed, &r.More, &detail)
	if err != nil {
		return r, err
	}
	r.OlderThan = time.Duration(secs) * time.Second
	r.StartedAt = r.StartedAt.UTC()
	if r.FinishedAt != nil {
		t := r.FinishedAt.UTC()
		r.FinishedAt = &t
	}
	r.Detail = map[string]int64{}
	_ = json.Unmarshal(detail, &r.Detail)
	return r, nil
}

// sweepLock serializes the decision that a controller sweep is due between
// controllers (a transaction-scoped advisory lock).
const sweepLock int64 = 0x636f6465796502

// sweepStale is how long an unfinished sweep row may stay open before the
// next sweep closes it as interrupted (a sweep is bounded to minutes).
const sweepStale = time.Hour

// sweepFollowUp is how soon a sweep that stopped at its bound (more) is
// followed by the next one.
const sweepFollowUp = time.Minute

// BeginControllerSweep starts a controller sweep when one is due: none ran
// within every, or the last one stopped at its work bound. ok is false when
// another controller's sweep is open or none is due. A sweep left open for
// sweepStale is closed as interrupted.
func (s *Store) BeginControllerSweep(ctx context.Context, mode string, olderThan, every time.Duration) (string, bool, error) {
	if (mode != RetentionReport && mode != RetentionApply) || olderThan < MinRetentionAge || olderThan > MaxRetentionAge || every <= 0 || every > nodeproto.MaxRetentionEvery {
		return "", false, domain.ErrInvalid
	}
	type result struct {
		id string
		ok bool
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", sweepLock); err != nil {
			return result{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE retention_sweeps SET finished_at=clock_timestamp(),outcome='interrupted',reason='controller_stopped'
			WHERE scope='controller' AND finished_at IS NULL AND started_at<clock_timestamp()-$1*interval '1 millisecond'`, sweepStale.Milliseconds()); err != nil {
			return result{}, err
		}
		var due bool
		err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM retention_sweeps WHERE scope='controller' AND finished_at IS NULL)
			AND COALESCE((SELECT (w.started_at<clock_timestamp()-$1*interval '1 millisecond')
				OR (w.more AND w.mode='apply' AND w.finished_at<clock_timestamp()-$2*interval '1 millisecond')
				FROM retention_sweeps w WHERE w.scope='controller' ORDER BY w.started_at DESC LIMIT 1), true)`,
			every.Milliseconds(), sweepFollowUp.Milliseconds()).Scan(&due)
		if err != nil || !due {
			return result{}, err
		}
		id := domain.NewID()
		_, err = tx.Exec(ctx, "INSERT INTO retention_sweeps(id,scope,mode,older_than_seconds) VALUES($1,'controller',$2,$3)", id, mode, int64(olderThan/time.Second))
		return result{id, true}, err
	})
	return out.id, out.ok, err
}

// SweepBatch is one bounded pass over the raw artifact candidates.
type SweepBatch struct {
	// Candidates and CandidateBytes are the rows (and their sizes) this pass
	// found; Marked rows had their contents marked removed (apply) and
	// Queued distinct contents wait in retention_files for their files.
	Candidates     int64
	CandidateBytes int64
	Marked         int64
	Queued         int64
	// More: the bound was reached and older candidates remain.
	More bool
}

// sweepCandidates are the retention candidates (retentionCandidates: raw
// roles of finished runs older than the cutoff) whose run is not waiting for
// its report: the publisher still reads a failed or cancelled run's
// artifacts until its current attempt has a published or rejected report.
const sweepCandidates = `SELECT c.id,c.size FROM (` + retentionCandidates + `) AS c(id,run_id,role,sha256,storage_key,size,created_at)
	WHERE NOT EXISTS(SELECT 1 FROM runs r JOIN attempts pa ON pa.run_id=r.id AND pa.epoch=r.lease_epoch
		WHERE r.id=c.run_id::uuid AND r.snapshot_id IS NOT NULL AND pa.status='released'
		AND NOT EXISTS(SELECT 1 FROM reports p WHERE p.attempt_id=pa.id)
		AND NOT EXISTS(SELECT 1 FROM report_rejections x WHERE x.attempt_id=pa.id))
	LIMIT $3`

// SweepArtifacts runs one pass of at most limit raw artifact rows older
// than olderThan. Mode report counts them; apply marks their contents
// removed (artifacts.content_removed_at), queues the contents for file
// removal and writes one storage.retention_applied audit row (actor
// system), in one transaction.
func (s *Store) SweepArtifacts(ctx context.Context, mode string, olderThan time.Duration, limit int) (SweepBatch, error) {
	if (mode != RetentionReport && mode != RetentionApply) || olderThan < MinRetentionAge || olderThan > MaxRetentionAge || limit < 1 {
		return SweepBatch{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (SweepBatch, error) {
		var b SweepBatch
		var cutoff time.Time
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()-$1*interval '1 millisecond'", olderThan.Milliseconds()).Scan(&cutoff); err != nil {
			return b, err
		}
		rows, err := tx.Query(ctx, sweepCandidates, RetentionRoles, cutoff, limit+1)
		if err != nil {
			return b, err
		}
		type cand struct {
			ID   string
			Size int64
		}
		cands, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cand])
		if err != nil {
			return b, err
		}
		if len(cands) > limit {
			b.More, cands = true, cands[:limit]
		}
		ids := make([]string, len(cands))
		for i, c := range cands {
			ids[i] = c.ID
			b.Candidates++
			b.CandidateBytes += c.Size
		}
		if mode == RetentionReport || len(ids) == 0 {
			return b, nil
		}
		// The update re-checks each row, so a row marked meanwhile by another
		// sweep or the cleanup command is not counted twice.
		var bytes int64
		err = tx.QueryRow(ctx, `WITH m AS (UPDATE artifacts SET content_removed_at=clock_timestamp() WHERE id=ANY($1::uuid[]) AND content_removed_at IS NULL RETURNING sha256,size_bytes),
			q AS (INSERT INTO retention_files(sha256,size_bytes) SELECT sha256,min(size_bytes) FROM m GROUP BY sha256 ON CONFLICT DO NOTHING RETURNING 1)
			SELECT (SELECT count(*) FROM m),(SELECT COALESCE(sum(size_bytes),0) FROM m),(SELECT count(*) FROM q)`, ids).Scan(&b.Marked, &bytes, &b.Queued)
		if err != nil || b.Marked == 0 {
			return b, err
		}
		e := auditEntry{kind: ActorSystem, action: AuditRetentionApplied}.with(map[string]any{
			"artifacts_removed": b.Marked, "bytes_removed": bytes, "older_than_days": int64(olderThan / (24 * time.Hour))})
		return b, writeAudit(ctx, tx, e)
	})
}

// ReclaimResult is one pass of file removal.
type ReclaimResult struct {
	Removed      int64
	RemovedBytes int64
	// Kept: a present row references the content again, or it is empty.
	Kept   int64
	Failed int64
	// Blocked: the artifact file lock stayed held; nothing was tried.
	// BlockedBy says by what (FilesBusyBackup or FilesBusyOther).
	Blocked   bool
	BlockedBy string
	More      bool
}

// ReclaimRetentionFiles removes at most limit queued contents' files, each
// after checking no present row references it, holding the artifact file
// lock (a running backup or uploads being finalized block it: Blocked). A file that cannot be removed
// stays queued with failed_at; the next pass tries it again.
func (s *Store) ReclaimRetentionFiles(ctx context.Context, remove FileRemover, limit int) (ReclaimResult, error) {
	if remove == nil || limit < 1 {
		return ReclaimResult{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ReclaimResult, error) {
		var r ReclaimResult
		rows, err := tx.Query(ctx, "SELECT sha256,size_bytes FROM retention_files ORDER BY failed_at NULLS FIRST,queued_at,sha256 LIMIT $1 FOR UPDATE SKIP LOCKED", limit+1)
		if err != nil {
			return r, err
		}
		files, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Blob])
		if err != nil || len(files) == 0 {
			return r, err
		}
		if len(files) > limit {
			r.More, files = true, files[:limit]
		}
		busy, err := tryFilesLock(ctx, tx)
		if err != nil {
			return r, err
		}
		if busy != "" {
			r.Blocked, r.BlockedBy = true, busy
			return r, nil
		}
		for _, f := range files {
			removed, err := removeContent(ctx, tx, f.SHA256, f.Size, remove)
			var re *removeError
			switch {
			case errors.As(err, &re):
				r.Failed++
				if _, err := tx.Exec(ctx, "UPDATE retention_files SET failed_at=clock_timestamp() WHERE sha256=$1", f.SHA256); err != nil {
					return r, err
				}
				continue
			case err != nil:
				return r, err
			case removed:
				r.Removed++
				r.RemovedBytes += f.Size
			default:
				r.Kept++
			}
			if _, err := tx.Exec(ctx, "DELETE FROM retention_files WHERE sha256=$1", f.SHA256); err != nil {
				return r, err
			}
		}
		return r, nil
	})
}

// SweepResult closes a sweep.
type SweepResult struct {
	Outcome        string
	Reason         string
	Candidates     int64
	CandidateBytes int64
	Removed        int64
	RemovedBytes   int64
	Failed         int64
	More           bool
	Detail         map[string]int64
}

var sweepReasonForm = regexp.MustCompile(`^[a-z][a-z_]{0,63}$`)
var sweepDetailKey = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)

func (r SweepResult) valid() bool {
	switch r.Outcome {
	case SweepSucceeded, SweepPartial, SweepFailed, SweepInterrupted:
	default:
		return false
	}
	if r.Reason != "" && !sweepReasonForm.MatchString(r.Reason) {
		return false
	}
	if len(r.Detail) > 32 {
		return false
	}
	for k, v := range r.Detail {
		if !sweepDetailKey.MatchString(k) || v < 0 {
			return false
		}
	}
	return r.Candidates >= 0 && r.CandidateBytes >= 0 && r.Removed >= 0 && r.RemovedBytes >= 0 && r.Failed >= 0
}

func sweepDetailJSON(d map[string]int64) string {
	if d == nil {
		d = map[string]int64{}
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// FinishSweep records the outcome of the open controller sweep id.
func (s *Store) FinishSweep(ctx context.Context, id string, r SweepResult) error {
	if !validIDs(id) || !r.valid() {
		return domain.ErrInvalid
	}
	tag, err := s.pool.Exec(ctx, `UPDATE retention_sweeps SET finished_at=clock_timestamp(),outcome=$2,reason=$3,candidates=$4,candidate_bytes=$5,removed=$6,
		removed_bytes=$7,failed=$8,more=$9,detail=$10::text::jsonb WHERE id=$1 AND finished_at IS NULL`,
		id, r.Outcome, reasonp(r.Reason), r.Candidates, r.CandidateBytes, r.Removed, r.RemovedBytes, r.Failed, r.More, sweepDetailJSON(r.Detail))
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return classify(err)
}

// NodeSweep is what an agent reports about one sweep of its node data.
type NodeSweep struct {
	Mode       string
	OlderThan  time.Duration
	StartedAt  time.Time
	FinishedAt time.Time
	Result     SweepResult
}

// RecordNodeSweep stores one finished sweep of the node's data.
func (s *Store) RecordNodeSweep(ctx context.Context, node string, in NodeSweep) error {
	if !validIDs(node) || (in.Mode != RetentionReport && in.Mode != RetentionApply) || in.OlderThan < MinRetentionAge || in.OlderThan > MaxRetentionAge || !in.Result.valid() ||
		in.StartedAt.IsZero() || in.FinishedAt.Before(in.StartedAt) {
		return domain.ErrInvalid
	}
	r := in.Result
	_, err := s.pool.Exec(ctx, `INSERT INTO retention_sweeps(id,scope,node_id,mode,older_than_seconds,started_at,finished_at,outcome,reason,candidates,candidate_bytes,
		removed,removed_bytes,failed,more,detail) VALUES($1,'node',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::text::jsonb)`,
		domain.NewID(), node, in.Mode, int64(in.OlderThan/time.Second), in.StartedAt, in.FinishedAt, r.Outcome, reasonp(r.Reason), r.Candidates, r.CandidateBytes,
		r.Removed, r.RemovedBytes, r.Failed, r.More, sweepDetailJSON(r.Detail))
	return classify(err)
}

// MaxSnapshotRelease bounds one release request.
const MaxSnapshotRelease = 200

// ReleaseNodeSnapshots answers which of the node's snapshot copies (by
// manifest digest) the agent may remove, and forgets that the node holds
// them (snapshot_locations) in the same transaction, so no retry is pinned
// to a copy that is about to go: such a retry acquires the source anew. A
// copy a run that has not finished still needs (a queued retry on its own
// snapshot, a running attempt) is kept. A digest the service does not know
// is released (no run can name it).
func (s *Store) ReleaseNodeSnapshots(ctx context.Context, node string, digests []string) ([]string, error) {
	if !validIDs(node) || len(digests) > MaxSnapshotRelease {
		return nil, domain.ErrInvalid
	}
	for _, d := range digests {
		if !hexDigest.MatchString(d) {
			return nil, domain.ErrInvalid
		}
	}
	if len(digests) == 0 {
		return []string{}, nil
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]string, error) {
		// The node's location rows are locked first: a retry on the same
		// snapshot reads them FOR KEY SHARE, so it either committed its
		// queued run before the check below (the copy is kept) or waits and
		// finds the rows gone (it becomes a new run).
		if _, err := tx.Exec(ctx, `SELECT 1 FROM snapshot_locations WHERE node_id=$1 AND snapshot_id IN (SELECT id FROM snapshots WHERE manifest_digest=ANY($2))
			ORDER BY snapshot_id FOR UPDATE`, node, digests); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT s.manifest_digest FROM snapshots s JOIN runs r ON r.snapshot_id=s.id
			WHERE s.manifest_digest=ANY($1) AND r.status IN `+nonTerminalRuns, digests)
		if err != nil {
			return nil, err
		}
		needed, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		keep := map[string]bool{}
		for _, d := range needed {
			keep[d] = true
		}
		released := []string{}
		for _, d := range digests {
			if !keep[d] {
				released = append(released, d)
			}
		}
		if len(released) == 0 {
			return released, nil
		}
		_, err = tx.Exec(ctx, `DELETE FROM snapshot_locations WHERE node_id=$1 AND snapshot_id IN (SELECT id FROM snapshots WHERE manifest_digest=ANY($2))`, node, released)
		return released, err
	})
}

// FailUnheldPinnedRuns ends queued runs pinned to a snapshot that no
// registered node holds any more (every location was released, reported
// unavailable or belongs to a revoked node): no node could ever claim them,
// so instead of waiting forever they fail with snapshot_unavailable and their
// retry is a new run that acquires the source again. A node that only went
// silent still holds its copy and is waited for. At most 100 runs per call.
func (s *Store) FailUnheldPinnedRuns(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.id::text FROM runs r WHERE r.status='queued' AND r.snapshot_id IS NOT NULL
		AND NOT EXISTS(SELECT 1 FROM snapshot_locations l JOIN nodes n ON n.id=l.node_id WHERE l.snapshot_id=r.snapshot_id AND n.revoked_at IS NULL)
		ORDER BY r.created_at,r.id LIMIT 100`)
	if err != nil {
		return 0, classify(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, classify(err)
	}
	failed := 0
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
			var held bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM snapshot_locations l JOIN nodes n ON n.id=l.node_id WHERE l.snapshot_id=$1 AND n.revoked_at IS NULL)`,
				r.SnapshotID).Scan(&held); err != nil {
				return false, err
			}
			if r.Status != domain.RunQueued || r.SnapshotID == nil || held {
				return false, nil
			}
			if _, err := tx.Exec(ctx, "UPDATE tasks SET status=$2,version=version+1,reason=$3,finished_at=clock_timestamp() WHERE run_id=$1 AND status IN ('queued','blocked')",
				r.ID, string(domain.TaskSkippedPolicy), nodeproto.ReasonSnapshotUnavailable); err != nil {
				return false, err
			}
			return true, transitionRun(ctx, tx, &r, domain.RunFailed, "run.failed", map[string]any{"status": domain.RunFailed, "reason": nodeproto.ReasonSnapshotUnavailable})
		})
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			return failed, err
		}
		if done {
			failed++
		}
	}
	return failed, nil
}

// RetentionOverview is what status, doctor and the admin view show.
type RetentionOverview struct {
	// Controller is the latest controller sweep (nil: none yet).
	Controller *SweepRecord
	// Nodes is the latest sweep of each node that reported one.
	Nodes []SweepRecord
	// FilesQueued and FilesFailed count contents waiting for (or failing)
	// file removal.
	FilesQueued int64
	FilesFailed int64
	// Deletions counts project deletions by state (running, failed).
	DeletionsRunning int64
	DeletionsFailed  int64
	// OperatorRecoveries are the operator confirmations a node has not
	// acknowledged (total, then the newest up to a bound).
	OperatorRecoveriesOpen  int64
	OperatorRecoveriesItems []OperatorRecovery
}

// operatorRecoveriesShown bounds the confirmations the overview lists.
const operatorRecoveriesShown = 20

// RetentionOverview reads the latest sweeps (an administrator or the
// operator CLI: the caller checks).
func (s *Store) RetentionOverview(ctx context.Context) (RetentionOverview, error) {
	return transaction(ctx, s, func(tx pgx.Tx) (RetentionOverview, error) {
		var o RetentionOverview
		c, err := readSweep(tx.QueryRow(ctx, "SELECT "+sweepColumns+sweepFrom+"WHERE w.scope='controller' ORDER BY w.started_at DESC LIMIT 1"))
		switch {
		case err == nil:
			o.Controller = &c
		case !errors.Is(err, pgx.ErrNoRows):
			return o, err
		}
		rows, err := tx.Query(ctx, "SELECT DISTINCT ON (w.node_id) "+sweepColumns+sweepFrom+"WHERE w.scope='node' ORDER BY w.node_id,w.started_at DESC LIMIT 200")
		if err != nil {
			return o, err
		}
		if o.Nodes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (SweepRecord, error) { return readSweep(row) }); err != nil {
			return o, err
		}
		if o.Nodes == nil {
			o.Nodes = []SweepRecord{}
		}
		err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM retention_files WHERE failed_at IS NULL),(SELECT count(*) FROM retention_files WHERE failed_at IS NOT NULL),
			(SELECT count(*) FROM project_deletions WHERE state='running'),(SELECT count(*) FROM project_deletions WHERE state='failed')`).
			Scan(&o.FilesQueued, &o.FilesFailed, &o.DeletionsRunning, &o.DeletionsFailed)
		if err != nil {
			return o, err
		}
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM attempt_operator_recoveries WHERE node_state<>'acknowledged'").Scan(&o.OperatorRecoveriesOpen); err != nil {
			return o, err
		}
		if o.OperatorRecoveriesOpen > 0 {
			rows, err := tx.Query(ctx, "SELECT "+operatorRecoveryColumns+operatorRecoveryFrom+" WHERE r.node_state<>'acknowledged' ORDER BY r.confirmed_at DESC,r.attempt_id LIMIT $1", operatorRecoveriesShown)
			if err != nil {
				return o, err
			}
			o.OperatorRecoveriesItems, err = pgx.CollectRows(rows, scanOperatorRecovery)
		}
		return o, err
	})
}

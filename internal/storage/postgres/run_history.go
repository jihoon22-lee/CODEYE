package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// RunHistoryItem is one run of a project as the run list shows it. Every
// value comes from stored rows: the status from the run, the times from its
// events, the verdict from its newest published report.
type RunHistoryItem struct {
	ID     string
	Status domain.RunStatus
	// Profile is the kind of analysis the run's request asked for; nil when the
	// stored request names none.
	Profile *string
	// Origin is the schedule occurrence or webhook; nil for a manual request.
	Origin *RunOrigin
	// PullRequest is the pinned pull request's number (0 for other runs).
	PullRequest int
	CreatedAt   time.Time
	// StartedAt is when a node took the run's latest attempt (its lease): for
	// a run retried on its own snapshot, the attempt that produced the result,
	// so FinishedAt - StartedAt leaves out earlier attempts and the queue
	// between them. nil before any lease.
	StartedAt *time.Time
	// FinishedAt is the time of the run's last event once it is terminal
	// (completed, partial, failed, cancelled, skipped); nil otherwise.
	FinishedAt *time.Time
	// SourceRevision is the fixed snapshot's digest (a Git commit or the
	// folder manifest's SHA-256); nil until the source is fixed.
	SourceRevision *string
	// ReportRevision and QualityVerdict are the newest published report's;
	// nil without a report.
	ReportRevision *int
	QualityVerdict *string
	// BasisRunID is set for a skipped run: the schedule's previous run whose
	// report still stands for these inputs (A97).
	BasisRunID *string
}

// RunHistoryPage is one keyset page of runs, newest first.
type RunHistoryPage struct {
	Items      []RunHistoryItem
	NextCursor string
}

type runCursor struct {
	CreatedAt time.Time `json:"t"`
	ID        string    `json:"id"`
}

const terminalRuns = `('completed','partial','failed','cancelled','skipped')`

// runHistorySQL reads one page of a project's runs with one statement; each
// lateral is an indexed per-run lookup. Epoch zero means no attempt has
// ever leased this run. A retry waiting in the queue keeps its epoch.
const runHistorySQL = `SELECT r.id::text,r.status,r.request->>'profile',r.created_at,r.schedule_id::text,r.scheduled_for,
	EXISTS(SELECT 1 FROM github_webhook_deliveries w WHERE w.run_id=r.id),
	COALESCE((r.pull_request->>'number')::int,0),
	CASE WHEN r.lease_epoch>0 THEN (SELECT max(e.created_at) FROM events e WHERE e.run_id=r.id AND e.type='attempt.leased') END,
	CASE WHEN r.status IN ` + terminalRuns + ` THEN (SELECT e.created_at FROM events e WHERE e.run_id=r.id AND e.sequence=r.event_sequence) END,
	s.digest,rp.revision,rp.quality_verdict,
	CASE WHEN r.status='skipped' THEN (SELECT a.inputs_basis_run_id::text FROM attempts a WHERE a.run_id=r.id AND a.inputs_decision='skip' ORDER BY a.number DESC LIMIT 1) END
	FROM runs r
	LEFT JOIN snapshots s ON s.id=r.snapshot_id
	LEFT JOIN LATERAL (SELECT revision,quality_verdict FROM reports WHERE r.lease_epoch>0 AND run_id=r.id ORDER BY revision DESC LIMIT 1) rp ON true
	WHERE r.project_id=$1 AND ($2::timestamptz IS NULL OR (r.created_at,r.id) < ($2::timestamptz,$3::uuid))
	ORDER BY r.created_at DESC,r.id DESC LIMIT $4`

// ListProjectRuns returns the project's runs newest first for an actor who
// may read the project (non-members ErrNotFound). cursor is the opaque
// NextCursor of the previous page ("" for the first).
func (s *Store) ListProjectRuns(ctx context.Context, actor, project, cursor string, limit int) (RunHistoryPage, error) {
	if !validIDs(actor, project) || limit < 1 || limit > 100 {
		return RunHistoryPage{}, domain.ErrInvalid
	}
	var afterTime *time.Time
	var afterID *string
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(raw) > 200 {
			return RunHistoryPage{}, domain.ErrInvalid
		}
		var c runCursor
		if domain.DecodeStrict(raw, &c) != nil || !validIDs(c.ID) || c.CreatedAt.IsZero() {
			return RunHistoryPage{}, domain.ErrInvalid
		}
		afterTime, afterID = &c.CreatedAt, &c.ID
	}
	return lockedProjectRead(ctx, s, func(tx pgx.Tx) (RunHistoryPage, error) {
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return RunHistoryPage{}, err
		}
		rows, err := tx.Query(ctx, runHistorySQL, project, afterTime, afterID, limit+1)
		if err != nil {
			return RunHistoryPage{}, err
		}
		defer rows.Close()
		page := RunHistoryPage{Items: []RunHistoryItem{}}
		for rows.Next() {
			var (
				it           RunHistoryItem
				scheduleID   *string
				scheduledFor *time.Time
				webhook      bool
			)
			if err := rows.Scan(&it.ID, &it.Status, &it.Profile, &it.CreatedAt, &scheduleID, &scheduledFor, &webhook, &it.PullRequest,
				&it.StartedAt, &it.FinishedAt, &it.SourceRevision, &it.ReportRevision, &it.QualityVerdict, &it.BasisRunID); err != nil {
				return RunHistoryPage{}, err
			}
			if len(page.Items) == limit {
				last := page.Items[limit-1]
				raw, _ := json.Marshal(runCursor{CreatedAt: last.CreatedAt, ID: last.ID})
				page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
				break
			}
			it.CreatedAt, it.StartedAt, it.FinishedAt = it.CreatedAt.UTC(), utc(it.StartedAt), utc(it.FinishedAt)
			if scheduleID != nil && scheduledFor != nil {
				it.Origin = &RunOrigin{ScheduleID: *scheduleID, ScheduledFor: scheduledFor.UTC()}
			} else if webhook {
				it.Origin = &RunOrigin{Webhook: true}
			}
			page.Items = append(page.Items, it)
		}
		return page, rows.Err()
	})
}

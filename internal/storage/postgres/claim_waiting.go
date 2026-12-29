package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// waitingReason explains, from structured state only, why a queued run has
// not been claimed. nil means a fresh capable node with free capacity exists
// (the run is claimable by its next idle worker).
func waitingReason(ctx context.Context, tx pgx.Tx, runID string) (*string, error) {
	reason := func(s string) (*string, error) { return &s, nil }
	var hasRequest bool
	if err := tx.QueryRow(ctx, "SELECT request IS NOT NULL FROM runs WHERE id=$1", runID).Scan(&hasRequest); err != nil {
		return nil, err
	}
	if !hasRequest {
		return reason(nodeproto.WaitingRequestUnavailable)
	}
	views, err := loadNodeViews(ctx, tx, nil, runID)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return reason(nodeproto.WaitingExecutionUnavailable)
	}
	c, ok, err := scanCandidate(tx.QueryRow(ctx, candidateSQL+"AND r.id=$1", runID))
	if errors.Is(err, pgx.ErrNoRows) {
		return reason(nodeproto.WaitingNoCapableNode)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		var pinned bool
		if err := tx.QueryRow(ctx, "SELECT snapshot_id IS NOT NULL FROM runs WHERE id=$1", runID).Scan(&pinned); err != nil {
			return nil, err
		}
		if pinned {
			return reason(nodeproto.WaitingSnapshotUnavailable)
		}
		return reason(nodeproto.WaitingNoCapableNode)
	}
	if c.snapshotID == nil && c.source.Kind == domain.SourceGit && !freshGitAllowed(ctx, c.gitHost) {
		return reason(nodeproto.WaitingNoCapableNode)
	}
	if c.snapshotID != nil {
		located := false
		for _, v := range views {
			located = located || v.snapshots[*c.snapshotID]
		}
		if !located {
			return reason(nodeproto.WaitingSnapshotUnavailable)
		}
	}
	fresh, capable := false, false
	var capableViews []nodeView
	for _, v := range views {
		if !v.lastBeatOK {
			continue
		}
		fresh = true
		if v.eligible(c) {
			capable = true
			capableViews = append(capableViews, v)
		}
	}
	switch {
	case !fresh:
		return reason(nodeproto.WaitingNodeStale)
	case !capable && c.personal && c.snapshotID == nil:
		// Only the service machine's own agent reads personal tokens.
		return reason(nodeproto.WaitingPersonalTokenNode)
	case !capable:
		return reason(nodeproto.WaitingNoCapableNode)
	}
	// Fetch budgets for the whole set of compatible pools. A pool with
	// several compatible nodes has one policy and one reservation count.
	var ids []string
	for _, v := range capableViews {
		ids = append(ids, v.poolID)
	}
	rows, err := tx.Query(ctx, `SELECT pools.id::text,coalesce(pol.max_workers,$3),
		(SELECT count(*) FROM capacity_reservations c JOIN nodes n ON n.id=c.node_id
			WHERE c.released_at IS NULL AND n.pool_id=pools.id),
		l.global_max_running,l.project_max_running,l.artifact_quota_bytes,
		(SELECT count(*) FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id
			JOIN runs ar ON ar.id=a.run_id WHERE c.released_at IS NULL AND ar.analysis_revision IS NULL),
		(SELECT count(*) FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id
			JOIN runs ar ON ar.id=a.run_id WHERE c.released_at IS NULL AND ar.analysis_revision IS NULL AND ar.project_id=$1)
		FROM scheduler_limits l CROSS JOIN (SELECT DISTINCT unnest($2::uuid[]) AS id) pools
		LEFT JOIN LATERAL (SELECT max_workers FROM pool_policies WHERE pool_id=pools.id ORDER BY revision DESC LIMIT 1) pol ON true
		WHERE l.singleton`, c.projectID, ids, DefaultPoolPolicy.MaxWorkers)
	if err != nil {
		return nil, err
	}
	var limit, projectLimit, active, projectActive int64
	var artifactQuota *int64
	type budget struct{ maxWorkers, active int64 }
	budgets := make(map[string]budget)
	var pool string
	var b budget
	_, err = pgx.ForEachRow(rows, []any{&pool, &b.maxWorkers, &b.active, &limit, &projectLimit, &artifactQuota, &active, &projectActive}, func() error {
		budgets[pool] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(budgets) == 0 {
		return nil, pgx.ErrNoRows
	}
	if c.revision == nil && projectActive >= projectLimit {
		return reason(nodeproto.WaitingProjectLimit)
	}
	// Pool budget: a capable node has room only if its pool is below
	// max_workers; pools with max 0 are paused. A node over a storage quota
	// has no room; quotaOnly records that it would have otherwise.
	paused, room, quotaOnly := true, false, false
	for _, v := range capableViews {
		b := budgets[v.poolID]
		if b.maxWorkers == 0 {
			continue
		}
		paused = false
		free := v.available() > 0 && b.active < b.maxWorkers
		room = room || (free && len(v.quotaExceeded) == 0)
		quotaOnly = quotaOnly || (free && len(v.quotaExceeded) > 0)
	}
	if paused {
		return reason(nodeproto.WaitingPoolPaused)
	}
	if c.revision == nil && active >= limit {
		return reason(nodeproto.WaitingCapacityFull)
	}
	reached, err := artifactQuotaReached(ctx, tx, artifactQuota)
	if err != nil {
		return nil, err
	}
	if reached || (!room && quotaOnly) {
		return reason(nodeproto.WaitingStorageQuotaExceeded)
	}
	if !room {
		return reason(nodeproto.WaitingCapacityFull)
	}
	return nil, nil
}

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Periodic retention on the controller and the node retention routes
// (docs/OPERATIONS.md#보존-정리, decision A98).

// RetentionConfig is the controller's periodic retention: Mode off, report
// (count what apply would remove; the default, nothing is removed) or apply;
// Every is the period between sweeps, OlderThan the age of the raw artifact
// contents a sweep removes, Check how often the loop asks whether a sweep is
// due (negative disables the loop, for tests).
type RetentionConfig struct {
	Mode      string
	Every     time.Duration
	OlderThan time.Duration
	Check     time.Duration
}

// Retention defaults: count once a day what is older than 30 days.
const (
	DefaultRetentionMode      = postgres.RetentionReport
	DefaultRetentionEvery     = 24 * time.Hour
	DefaultRetentionOlderThan = 30 * 24 * time.Hour
	defaultRetentionCheck     = time.Minute
)

func (c RetentionConfig) withDefaults() (RetentionConfig, error) {
	if c.Mode == "" {
		c.Mode = DefaultRetentionMode
	}
	if c.Every == 0 {
		c.Every = DefaultRetentionEvery
	}
	if c.OlderThan == 0 {
		c.OlderThan = DefaultRetentionOlderThan
	}
	if c.Check == 0 {
		c.Check = defaultRetentionCheck
	}
	if !postgres.ValidRetentionMode(c.Mode) || c.Every < time.Hour || c.Every > nodeproto.MaxRetentionEvery ||
		c.OlderThan < postgres.MinRetentionAge || c.OlderThan > nodeproto.MaxRetentionAge {
		return c, fmt.Errorf("retention: mode must be off, report or apply, the period 1h..720h and the age 1h..36500 days")
	}
	return c, nil
}

// Bounds of one controller sweep: apply marks at most sweepBatch rows per
// transaction and sweepPasses batches; report counts up to sweepReportLimit
// rows in one read; file removal takes sweepFileBatch files per transaction.
// A sweep that stops at a bound records more and is followed a minute later.
const (
	sweepBatch       = 1000
	sweepPasses      = 20
	sweepReportLimit = 100000
	sweepFileBatch   = 200
	sweepBudget      = 30 * time.Second
)

// retentionLoop starts a controller sweep whenever one is due (the store
// decides across controllers) until ctx ends.
func (s *Server) retentionLoop(ctx context.Context) {
	t := time.NewTicker(s.retention.Check)
	defer t.Stop()
	for {
		s.controllerSweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// controllerSweep runs one sweep if one is due and records its outcome.
func (s *Server) controllerSweep(ctx context.Context) {
	c := s.retention
	bctx, cancel := context.WithTimeout(ctx, storeTimeout)
	id, ok, err := s.store.BeginControllerSweep(bctx, c.Mode, c.OlderThan, c.Every)
	cancel()
	if err != nil || !ok {
		if err != nil && ctx.Err() == nil {
			s.log.Warn("retention sweep could not start", "error_class", errorClass(err))
		}
		return
	}
	res := s.sweepArtifacts(ctx, c)
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.store.FinishSweep(fctx, id, res); err != nil {
		s.log.Warn("retention sweep result not recorded", "error_class", errorClass(err))
		return
	}
	s.log.Info("retention sweep", "mode", c.Mode, "outcome", res.Outcome, "reason", res.Reason, "candidates", res.Candidates,
		"removed_files", res.Removed, "removed_bytes", res.RemovedBytes, "more", res.More)
}

// sweepArtifacts is the work of one controller sweep: count (report) or
// mark (apply) the old raw artifact contents, then (apply only) remove the
// queued files.
func (s *Server) sweepArtifacts(ctx context.Context, c RetentionConfig) postgres.SweepResult {
	res := postgres.SweepResult{Outcome: postgres.SweepSucceeded, Detail: map[string]int64{}}
	fail := func(reason string, err error) postgres.SweepResult {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			res.Outcome, res.Reason = postgres.SweepInterrupted, "controller_stopped"
			return res
		}
		res.Outcome, res.Reason = postgres.SweepFailed, reason
		return res
	}
	end := time.Now().Add(sweepBudget)
	if c.Mode == postgres.RetentionReport {
		bctx, cancel := context.WithTimeout(ctx, storeTimeout)
		b, err := s.store.SweepArtifacts(bctx, c.Mode, c.OlderThan, sweepReportLimit)
		cancel()
		if err != nil {
			return fail("storage_error", err)
		}
		res.Candidates, res.CandidateBytes, res.More = b.Candidates, b.CandidateBytes, b.More
		res.Detail["raw_rows"] = b.Candidates
	} else {
		for pass := 0; ; pass++ {
			if pass == sweepPasses || time.Now().After(end) {
				res.More = true
				break
			}
			bctx, cancel := context.WithTimeout(ctx, storeTimeout)
			b, err := s.store.SweepArtifacts(bctx, c.Mode, c.OlderThan, sweepBatch)
			cancel()
			if err != nil {
				return fail("storage_error", err)
			}
			res.Candidates += b.Candidates
			res.CandidateBytes += b.CandidateBytes
			res.Detail["raw_rows"] += b.Candidates
			res.Detail["marked_rows"] += b.Marked
			res.Detail["queued_contents"] += b.Queued
			if !b.More {
				break
			}
		}
	}
	// Report removes nothing, also not a queue an earlier apply sweep left:
	// it stays queued (files_queued in the retention view) until an apply
	// sweep runs again or codeye cleanup --apply removes it.
	if c.Mode != postgres.RetentionApply {
		return res
	}
	remove := s.removeArtifact()
	if remove == nil {
		res.Outcome, res.Reason = postgres.SweepPartial, "artifact_store_unavailable"
		return res
	}
	for {
		if time.Now().After(end) {
			res.More = true
			break
		}
		rctx, cancel := context.WithTimeout(ctx, storeTimeout)
		r, err := s.store.ReclaimRetentionFiles(rctx, remove, sweepFileBatch)
		cancel()
		if err != nil {
			return fail("storage_error", err)
		}
		res.Removed += r.Removed
		res.RemovedBytes += r.RemovedBytes
		res.Failed += r.Failed
		res.Detail["files_kept"] += r.Kept
		if r.Blocked {
			res.Outcome, res.Reason, res.More = postgres.SweepPartial, r.BlockedBy, true
			return res
		}
		if !r.More || r.Removed+r.Kept == 0 {
			break
		}
	}
	if res.Failed > 0 {
		res.Outcome, res.Reason = postgres.SweepPartial, "artifact_files_not_removed"
	}
	return res
}

// SweepView is one sweep for status, doctor and the admin view.
type SweepView struct {
	Scope            string           `json:"scope"`
	NodeID           *string          `json:"node_id"`
	NodeName         *string          `json:"node_name"`
	Mode             string           `json:"mode"`
	OlderThanSeconds int64            `json:"older_than_seconds"`
	StartedAt        time.Time        `json:"started_at"`
	FinishedAt       *time.Time       `json:"finished_at"`
	Outcome          *string          `json:"outcome"`
	Reason           *string          `json:"reason"`
	Candidates       int64            `json:"candidates"`
	CandidateBytes   int64            `json:"candidate_bytes"`
	Removed          int64            `json:"removed"`
	RemovedBytes     int64            `json:"removed_bytes"`
	Failed           int64            `json:"failed"`
	More             bool             `json:"more"`
	Detail           map[string]int64 `json:"detail"`
}

// ViewSweep is the JSON form of a sweep (also used by `codeye status`).
func ViewSweep(r postgres.SweepRecord) SweepView {
	d := r.Detail
	if d == nil {
		d = map[string]int64{}
	}
	return SweepView{Scope: r.Scope, NodeID: r.NodeID, NodeName: r.NodeName, Mode: r.Mode, OlderThanSeconds: int64(r.OlderThan / time.Second),
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, Outcome: r.Outcome, Reason: r.Reason, Candidates: r.Candidates, CandidateBytes: r.CandidateBytes,
		Removed: r.Removed, RemovedBytes: r.RemovedBytes, Failed: r.Failed, More: r.More, Detail: d}
}

// RetentionView is GET /admin/retention and the retention part of
// `codeye status --format json`.
type RetentionView struct {
	// Mode, EverySeconds and OlderThanSeconds are this controller's settings
	// (empty from the CLI, which reads them from the configuration).
	Mode             string      `json:"mode,omitempty"`
	EverySeconds     int64       `json:"every_seconds,omitempty"`
	OlderThanSeconds int64       `json:"older_than_seconds,omitempty"`
	Controller       *SweepView  `json:"controller"`
	Nodes            []SweepView `json:"nodes"`
	FilesQueued      int64       `json:"files_queued"`
	FilesFailed      int64       `json:"files_failed"`
	DeletionsRunning int64       `json:"deletions_running"`
	DeletionsFailed  int64       `json:"deletions_failed"`
	// OperatorRecoveriesOpen counts the operator's confirmations of
	// recovery that no node has acknowledged (pending, processes still
	// alive, unverifiable, rejected); OperatorRecoveries lists the newest
	// ones (A110). Absent when there is none.
	OperatorRecoveriesOpen int64                  `json:"operator_recoveries_open,omitempty"`
	OperatorRecoveries     []operatorRecoveryView `json:"operator_recoveries,omitempty"`
}

// ViewRetention is the JSON form of the overview.
func ViewRetention(o postgres.RetentionOverview) RetentionView {
	v := RetentionView{Nodes: []SweepView{}, FilesQueued: o.FilesQueued, FilesFailed: o.FilesFailed, DeletionsRunning: o.DeletionsRunning, DeletionsFailed: o.DeletionsFailed}
	if o.Controller != nil {
		c := ViewSweep(*o.Controller)
		v.Controller = &c
	}
	for _, n := range o.Nodes {
		v.Nodes = append(v.Nodes, ViewSweep(n))
	}
	v.OperatorRecoveriesOpen, v.OperatorRecoveries = o.OperatorRecoveriesOpen, operatorRecoveryViews(o.OperatorRecoveriesItems, true)
	return v
}

// adminRetention is GET /admin/retention: this controller's retention
// settings, the latest controller and node sweeps and the deletion counts.
func (s *Server) adminRetention(q *request) {
	if !onlyQuery(q) {
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	o, err := s.store.RetentionOverview(ctx)
	if err != nil {
		s.storeError(q, err)
		return
	}
	v := ViewRetention(o)
	v.Mode, v.EverySeconds, v.OlderThanSeconds = s.retention.Mode, int64(s.retention.Every/time.Second), int64(s.retention.OlderThan/time.Second)
	writeJSON(q.w, http.StatusOK, v)
}

// releaseSnapshots is POST /nodes/{id}/snapshot-releases.
func (s *Server) releaseSnapshots(q *request) {
	var in nodeproto.SnapshotReleaseRequest
	if !q.decode(&in) {
		return
	}
	if len(in.ManifestDigests) > nodeproto.MaxSnapshotRelease {
		invalid(q, "at most 200 manifest digests")
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	released, err := s.store.ReleaseNodeSnapshots(ctx, q.node.ID, in.ManifestDigests)
	if err != nil {
		if errors.Is(err, domain.ErrInvalid) {
			invalid(q, "manifest digests must be lowercase hex SHA-256")
			return
		}
		s.nodeError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, nodeproto.SnapshotReleaseResponse{Released: released})
}

// recordNodeSweep is POST /nodes/{id}/retention-sweeps.
func (s *Server) recordNodeSweep(q *request) {
	var in nodeproto.RetentionSweepReport
	if !q.decode(&in) {
		return
	}
	// Seconds beyond the largest age would overflow the duration below.
	if in.OlderThanSeconds < 0 || in.OlderThanSeconds > int64(nodeproto.MaxRetentionAge/time.Second) {
		invalid(q, "the sweep report failed validation")
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	err := s.store.RecordNodeSweep(ctx, q.node.ID, postgres.NodeSweep{Mode: in.Mode, OlderThan: time.Duration(in.OlderThanSeconds) * time.Second,
		StartedAt: in.StartedAt, FinishedAt: in.FinishedAt, Result: postgres.SweepResult{Outcome: in.Outcome, Reason: in.Reason, Candidates: in.Candidates,
			CandidateBytes: in.CandidateBytes, Removed: in.Removed, RemovedBytes: in.RemovedBytes, Failed: in.Failed, More: in.More, Detail: in.Detail}})
	if err != nil {
		if errors.Is(err, domain.ErrInvalid) {
			invalid(q, "the sweep report failed validation")
			return
		}
		s.nodeError(q, err)
		return
	}
	writeJSON(q.w, http.StatusAccepted, map[string]bool{"recorded": true})
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// GET /projects/{id}/trend (docs/REPORT.md#프로젝트-추세): per run of the newest window, the
// action items of its newest published revision as published, the analysis time, and its
// new/resolved entries against its default baseline, or why those are withheld.
//
// Cost: the window is one statement over rows (no report bodies). What the trend derives from a
// body (the revision's counts, a pair's comparison counts) is a function of immutable revisions,
// so it is kept in process keyed by run and revision and never invalidated: a new publication is
// a new key and a human disposition does not change publish-time numbers. A cold request reads
// each needed body once, one at a time, and keeps what it derived as it goes, so a project with
// hundreds of runs costs at most 2×limit body reads once and rows only afterwards.
//
// One run's trouble stays that run's point: a body that fails validation or a revision deleted
// or purged since the window was read gives that point (and the points comparing with it) a
// reason, and is not kept, so a repaired body is read again. A request that reaches its deadline
// answers the points it computed, marks the rest not_computed_yet and says partial; what it
// derived is kept, so the next request continues.

const (
	trendDefaultLimit = 20
	// trendCacheEntries bounds each cache; an entry is a few integers.
	trendCacheEntries = 8192
	// trendTimeout bounds one request, cold bodies included. It stays well below the server's
	// WriteTimeout (30s, server.go) so that the partial answer still reaches the client.
	trendTimeout = 20 * time.Second
)

// bounded is a map that forgets its oldest entries beyond max (trendCacheEntries when 0). The
// keys sit in a ring: once full, an insert overwrites the oldest key in place.
type bounded[V any] struct {
	max  int
	m    map[string]V
	ring []string
	next int
}

func (b *bounded[V]) get(k string) (V, bool) {
	v, ok := b.m[k]
	return v, ok
}

func (b *bounded[V]) put(k string, v V) {
	if b.m == nil {
		b.m = map[string]V{}
	}
	if _, ok := b.m[k]; ok {
		return
	}
	max := b.max
	if max <= 0 {
		max = trendCacheEntries
	}
	if len(b.ring) < max {
		b.ring = append(b.ring, k)
	} else {
		delete(b.m, b.ring[b.next])
		b.ring[b.next] = k
		b.next = (b.next + 1) % max
	}
	b.m[k] = v
}

// trendCache holds the per-revision facts and per-pair comparison results of the trend. deadline
// derives one request's context from the request's (nil: trendTimeout); a test sets it to expire
// the request at a point it chooses rather than after some wall-clock time.
type trendCache struct {
	mu        sync.Mutex
	revisions bounded[history.Revision]
	pairs     bounded[history.Change]
	deadline  func(context.Context) (context.Context, context.CancelFunc)
}

func revisionKey(run string, revision int) string { return run + "/" + strconv.Itoa(revision) }

func (c *trendCache) revision(k string) (history.Revision, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revisions.get(k)
}

func (c *trendCache) putRevision(k string, r history.Revision) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revisions.put(k, r)
}

func (c *trendCache) pair(k string) (history.Change, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pairs.get(k)
}

func (c *trendCache) putPair(k string, ch history.Change) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pairs.put(k, ch)
}

type trendReport struct {
	Revision       int       `json:"revision"`
	Status         string    `json:"status"`
	QualityVerdict string    `json:"quality_verdict"`
	PublishedAt    time.Time `json:"published_at"`
	AIReview       string    `json:"ai_review"`
	// Summary is the revision's counts at publication; null for a failed or cancelled report,
	// whose counts would read as "nothing found".
	Summary *history.Counts `json:"summary"`
	// MergedFindings is the number of AI review findings the revision folded
	// into others (builder 32 on): its action items count each such defect
	// once, where an earlier builder listed it once per review scope.
	MergedFindings int `json:"merged_findings"`
	// CarriedFindings is the number of its action items an earlier analysis
	// found: from the first analysis that goes on with the problems of the
	// last one, the action items are those still standing too.
	CarriedFindings int `json:"carried_findings"`
}

type trendBaseline struct {
	RunID    string `json:"run_id"`
	Revision int    `json:"revision"`
	// Status is the baseline report's (completed or partial): a partial baseline is compared,
	// and the point says so.
	Status string `json:"status"`
}

type trendPoint struct {
	RunID               string          `json:"run_id"`
	Status              string          `json:"status"`
	PullRequest         *int            `json:"pull_request"`
	Profile             string          `json:"profile"`
	Scope               string          `json:"scope"`
	CreatedAt           time.Time       `json:"created_at"`
	StartedAt           *time.Time      `json:"started_at"`
	FinishedAt          *time.Time      `json:"finished_at"`
	DurationSeconds     *int64          `json:"duration_seconds"`
	Report              *trendReport    `json:"report"`
	Baseline            *trendBaseline  `json:"baseline"`
	Comparable          bool            `json:"comparable"`
	NotComparableReason *string         `json:"not_comparable_reason"`
	Change              *history.Change `json:"change"`
}

var (
	// errTrendUnreadable is a revision this request cannot read: its body failed validation, or
	// it was deleted or purged since the window was read. It is that point's reason.
	errTrendUnreadable = errors.New("the report revision cannot be read")
	// errTrendLater is a body the request's deadline came before.
	errTrendLater = errors.New("the trend request ran out of time")
)

// trendReader loads the bodies one request needs, each at most once. A parsed body is kept only
// while a pair still to be compared needs it; a revision that could not be read is remembered for
// this request only.
type trendReader struct {
	s              *Server
	ctx            context.Context
	actor, project string
	sides          map[string]history.Side
	uses           map[string]int
	failed         map[string]error
}

func (r *trendReader) side(run string, revision int) (history.Side, error) {
	k := revisionKey(run, revision)
	if s, ok := r.sides[k]; ok {
		return s, nil
	}
	if err, ok := r.failed[k]; ok {
		return history.Side{}, err
	}
	if r.ctx.Err() != nil {
		return history.Side{}, errTrendLater
	}
	c, err := r.s.store.LoadTrendSide(r.ctx, r.actor, r.project, run, revision)
	switch {
	case err == nil:
	case r.ctx.Err() != nil:
		return history.Side{}, errTrendLater
	case errors.Is(err, postgres.ErrTrendSideUnreadable):
		r.s.log.Warn("trend report revision no longer readable", "run_id", run, "revision", revision, "error", err)
		r.failed[k] = errTrendUnreadable
		return history.Side{}, errTrendUnreadable
	default:
		return history.Side{}, err
	}
	rep, err := report.OpenStored(c.Body, c.BodySHA256)
	if err != nil {
		r.s.log.Error("stored report failed validation", "run_id", c.RunID, "revision", c.Revision, "reason", report.OpenStoredReason(err))
		r.failed[k] = errTrendUnreadable
		return history.Side{}, errTrendUnreadable
	}
	s := history.Side{RunID: c.RunID, Revision: c.Revision, CreatedAt: c.CreatedAt, Profile: c.Profile, Scope: c.Scope, Source: c.Source, Report: rep}
	r.s.trend.putRevision(k, history.RevisionOf(rep))
	if r.uses[k] > 0 {
		r.sides[k] = s
	}
	return s, nil
}

// done releases one use of a kept body.
func (r *trendReader) done(k string) {
	if r.uses[k]--; r.uses[k] <= 0 {
		delete(r.sides, k)
	}
}

func (r *trendReader) revision(rev *postgres.TrendRevision) (*history.Revision, error) {
	if rev == nil {
		return nil, nil
	}
	k := revisionKey(rev.RunID, rev.Revision)
	if v, ok := r.s.trend.revision(k); ok {
		return &v, nil
	}
	s, err := r.side(rev.RunID, rev.Revision)
	if err != nil {
		return nil, err
	}
	v := history.RevisionOf(s.Report)
	return &v, nil
}

// GET /projects/{id}/trend?limit=N
func (s *Server) getProjectTrend(q *request) {
	if !onlyQuery(q, "limit") {
		return
	}
	limit := trendDefaultLimit
	if q.r.URL.Query().Has("limit") {
		n, ok := positiveQuery(q, "limit")
		if !ok {
			return
		}
		if n > postgres.MaxTrendRuns {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "limit must be 1.."+strconv.Itoa(postgres.MaxTrendRuns), false)
			return
		}
		limit = n
	}
	project := q.params[0]
	// One deadline for the whole request; what it derived before a timeout stays cached, so the
	// next request continues from there.
	deadline := s.trend.deadline
	if deadline == nil {
		deadline = func(parent context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(parent, trendTimeout)
		}
	}
	ctx, cancel := deadline(q.r.Context())
	defer cancel()
	w, err := s.store.LoadTrendWindow(ctx, q.session.UserID, project, limit)
	if err != nil {
		s.storeError(q, err)
		return
	}
	points, partial, err := s.trendPoints(ctx, q.session.UserID, project, w.Runs)
	if err != nil {
		s.storeError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, map[string]any{"project_id": project, "limit": limit, "points": points, "more": w.More, "partial": partial})
}

// pairWanted reports whether the point of run compares its revision with its baseline, decided
// from the rows alone.
func pairWanted(run postgres.TrendRun) bool {
	return run.Report != nil && run.Baseline != nil && history.TrendReason(rowRevision(run.Report), rowRevision(run.Baseline)) == ""
}

// rowRevision is what the reports row says of a revision (no summary, no AI review status).
func rowRevision(r *postgres.TrendRevision) *history.Revision {
	if r == nil {
		return nil
	}
	return &history.Revision{Status: r.Status, BuilderVersion: r.BuilderVersion}
}

func pairKey(run postgres.TrendRun) string {
	return revisionKey(run.Report.RunID, run.Report.Revision) + "|" + revisionKey(run.Baseline.RunID, run.Baseline.Revision)
}

// trendPoints builds the points of the window, newest first. partial: the deadline came before
// some point was computed (those carry not_computed_yet). An error is the request's, not one run's.
func (s *Server) trendPoints(ctx context.Context, actor, project string, runs []postgres.TrendRun) (points []trendPoint, partial bool, err error) {
	r := &trendReader{s: s, ctx: ctx, actor: actor, project: project, sides: map[string]history.Side{}, uses: map[string]int{}, failed: map[string]error{}}
	// Bodies a pair still to compare needs stay parsed until that pair is done.
	for _, run := range runs {
		if pairWanted(run) {
			if _, ok := s.trend.pair(pairKey(run)); !ok {
				r.uses[revisionKey(run.Report.RunID, run.Report.Revision)]++
				r.uses[revisionKey(run.Baseline.RunID, run.Baseline.Revision)]++
			}
		}
	}
	points = make([]trendPoint, 0, len(runs))
	// A body read's failure as this point's reason, or the request's error.
	reasonOf := func(err error) (string, error) {
		switch {
		case errors.Is(err, errTrendLater):
			partial = true
			return history.TrendNotComputed, nil
		case errors.Is(err, errTrendUnreadable):
			return history.TrendReportUnreadable, nil
		}
		return "", err
	}
	// Oldest first, so that a run's body is still kept when the next run compares with it.
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		p := trendPoint{RunID: run.ID, Status: string(run.Status), Profile: run.Profile, Scope: run.ScopeKind, CreatedAt: run.CreatedAt, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt}
		if run.PullRequest > 0 {
			n := run.PullRequest
			p.PullRequest = &n
		}
		if run.StartedAt != nil && run.FinishedAt != nil && !run.FinishedAt.Before(*run.StartedAt) {
			secs := int64(run.FinishedAt.Sub(*run.StartedAt) / time.Second)
			p.DurationSeconds = &secs
		}
		cur, err := r.revision(run.Report)
		if err != nil {
			reason, err := reasonOf(err)
			if err != nil {
				return nil, false, err
			}
			p.NotComparableReason = &reason
			points = append(points, p)
			continue
		}
		if cur != nil {
			p.Report = &trendReport{Revision: run.Report.Revision, Status: run.Report.Status, QualityVerdict: run.Report.QualityVerdict, PublishedAt: run.Report.CreatedAt, AIReview: cur.AIReview, MergedFindings: cur.MergedFindings, CarriedFindings: cur.CarriedFindings}
			if run.Report.Status == "completed" || run.Report.Status == "partial" {
				counts := cur.Summary
				p.Report.Summary = &counts
			}
		}
		if run.Baseline != nil {
			p.Baseline = &trendBaseline{RunID: run.Baseline.RunID, Revision: run.Baseline.Revision, Status: run.Baseline.Status}
		}
		reason := history.TrendReason(cur, rowRevision(run.Baseline))
		if reason == "" {
			ch, baseSide, err := s.trendChange(r, run)
			switch {
			case err != nil:
				if reason, err = reasonOf(err); err != nil {
					return nil, false, err
				}
				switch {
				case reason == history.TrendReportUnreadable && baseSide:
					reason = history.TrendBaselineUnreadable
				case reason == history.TrendReportUnreadable:
					// The run's own body is gone or invalid now: no report to show.
					p.Report, p.Baseline = nil, nil
				}
			case ch == nil:
				reason = history.TrendSchemeDiffers
			default:
				p.Comparable, p.Change = true, ch
			}
		}
		if reason != "" {
			p.NotComparableReason = &reason
		}
		points = append(points, p)
	}
	// Newest first, like the run history.
	for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
		points[i], points[j] = points[j], points[i]
	}
	return points, partial, nil
}

// trendChange is the comparison of a run's revision with its baseline (nil: Compare found the
// pair not comparable), from the cache or computed once. baseSide: err is the baseline's.
func (s *Server) trendChange(r *trendReader, run postgres.TrendRun) (_ *history.Change, baseSide bool, _ error) {
	k := pairKey(run)
	if ch, ok := s.trend.pair(k); ok {
		if ch.Counts == nil {
			return nil, false, nil
		}
		return &ch, false, nil
	}
	cur, err := r.side(run.Report.RunID, run.Report.Revision)
	if err != nil {
		return nil, false, err
	}
	base, err := r.side(run.Baseline.RunID, run.Baseline.Revision)
	if err != nil {
		return nil, true, err
	}
	ch, ok := history.ChangeOf(cur, base)
	r.done(revisionKey(run.Report.RunID, run.Report.Revision))
	r.done(revisionKey(run.Baseline.RunID, run.Baseline.Revision))
	s.trend.putPair(k, ch)
	if !ok {
		return nil, false, nil
	}
	return &ch, false, nil
}

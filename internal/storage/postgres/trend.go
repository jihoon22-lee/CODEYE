package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Project trend inputs (docs/REPORT.md#프로젝트-추세): the newest runs of a project with their
// newest published revision and default baseline, read from rows only; report bodies are read
// one at a time by LoadTrendSide when the caller has not derived what it needs from them yet.

// MaxTrendRuns bounds one trend window.
const MaxTrendRuns = 50

// ErrTrendSideUnreadable is a revision of the window that can no longer be read as a comparison
// side: deleted or purged since the window was read, or its run's request or project revision
// no longer parses. It concerns that one revision; the caller's membership was checked. It
// wraps ErrNotFound, so a caller that only tests the class still matches.
var ErrTrendSideUnreadable = fmt.Errorf("%w: the report revision can no longer be read", domain.ErrNotFound)

// TrendRevision is a published revision as its reports row says.
type TrendRevision struct {
	RunID          string
	Revision       int
	Status         string
	QualityVerdict string
	BuilderVersion string
	CreatedAt      time.Time
}

// TrendRun is one run of the window: the run-history facts, its newest published revision
// and its default baseline (defaultBaselineSQL; only for a run with a report). Baseline
// carries no verdict or publication time.
type TrendRun struct {
	ID                    string
	Status                domain.RunStatus
	CreatedAt             time.Time
	StartedAt, FinishedAt *time.Time
	PullRequest           int
	Profile, ScopeKind    string
	Report                *TrendRevision
	Baseline              *TrendRevision
}

// TrendWindow is the newest runs of a project, newest first; More tells that older runs exist.
type TrendWindow struct {
	Runs []TrendRun
	More bool
}

// trendSQL reads the window with one statement. The times are the run history's
// (runHistorySQL); each lateral is an indexed per-run lookup.
var trendSQL = `SELECT r.id::text,r.status,r.created_at,COALESCE((r.pull_request->>'number')::int,0),
	COALESCE(r.request->>'profile',''),COALESCE(r.request->'scope'->>'kind',''),
	(SELECT max(e.created_at) FROM events e WHERE e.run_id=r.id AND e.type='attempt.leased'),
	CASE WHEN r.status IN ` + terminalRuns + ` THEN (SELECT e.created_at FROM events e WHERE e.run_id=r.id AND e.sequence=r.event_sequence) END,
	rp.revision,rp.status,rp.quality_verdict,rp.builder_version,rp.created_at,
	bl.run_id,bl.revision,bl.status,bl.builder_version
	FROM runs r
	LEFT JOIN LATERAL (SELECT revision,status,quality_verdict,builder_version,created_at FROM reports WHERE run_id=r.id ORDER BY revision DESC LIMIT 1) rp ON true
	LEFT JOIN LATERAL (` + defaultBaselineSQL("r.id") + `) bl(run_id,revision,status,builder_version) ON rp.revision IS NOT NULL
	WHERE r.project_id=$1 AND r.status<>'skipped'
	ORDER BY r.created_at DESC,r.id DESC LIMIT $2`

// LoadTrendWindow returns the project's newest limit runs (1..MaxTrendRuns) for an actor who
// may read the project (non-members ErrNotFound): the run history's rows without the skipped
// runs, which analysed nothing (A97).
func (s *Store) LoadTrendWindow(ctx context.Context, actor, project string, limit int) (TrendWindow, error) {
	if !validIDs(actor, project) || limit < 1 || limit > MaxTrendRuns {
		return TrendWindow{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (TrendWindow, error) {
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return TrendWindow{}, err
		}
		rows, err := tx.Query(ctx, trendSQL, project, limit+1)
		if err != nil {
			return TrendWindow{}, err
		}
		defer rows.Close()
		w := TrendWindow{Runs: []TrendRun{}}
		for rows.Next() {
			var (
				r                                TrendRun
				revision, baseRevision           *int
				status, verdict, builder         *string
				published                        *time.Time
				baseRun, baseStatus, baseBuilder *string
			)
			if err := rows.Scan(&r.ID, &r.Status, &r.CreatedAt, &r.PullRequest, &r.Profile, &r.ScopeKind, &r.StartedAt, &r.FinishedAt,
				&revision, &status, &verdict, &builder, &published, &baseRun, &baseRevision, &baseStatus, &baseBuilder); err != nil {
				return TrendWindow{}, err
			}
			if len(w.Runs) == limit {
				w.More = true
				break
			}
			r.CreatedAt, r.StartedAt, r.FinishedAt = r.CreatedAt.UTC(), utc(r.StartedAt), utc(r.FinishedAt)
			if revision != nil {
				r.Report = &TrendRevision{RunID: r.ID, Revision: *revision, Status: *status, QualityVerdict: *verdict, BuilderVersion: *builder, CreatedAt: published.UTC()}
			}
			if baseRun != nil {
				r.Baseline = &TrendRevision{RunID: *baseRun, Revision: *baseRevision, Status: *baseStatus, BuilderVersion: *baseBuilder}
			}
			w.Runs = append(w.Runs, r)
		}
		return w, rows.Err()
	})
}

// LoadTrendSide reads one published revision of a run of the project with the run facts a
// comparison needs, for an actor who may read the project (else ErrNotFound, as for the
// window). A run of another project, a revision that does not exist (any more) and a run whose
// request or project revision does not parse are ErrTrendSideUnreadable: one point's problem,
// not the project's.
func (s *Store) LoadTrendSide(ctx context.Context, actor, project, run string, revision int) (ComparisonSide, error) {
	if !validIDs(actor, project, run) || revision < 1 {
		return ComparisonSide{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (ComparisonSide, error) {
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return ComparisonSide{}, err
		}
		var same bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM reports WHERE run_id=$1 AND project_id=$2 AND revision=$3)", run, project, revision).Scan(&same); err != nil {
			return ComparisonSide{}, err
		}
		if !same {
			return ComparisonSide{}, ErrTrendSideUnreadable
		}
		c, err := loadSide(ctx, tx, run, revision)
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, domain.ErrInvalid) {
			return ComparisonSide{}, fmt.Errorf("%w: %w", ErrTrendSideUnreadable, err)
		}
		return c, err
	})
}

package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// trendStore answers the trend's two reads and counts the body reads; every other Store method
// is absent (a call panics).
type trendStore struct {
	Store
	sides int
	body  []byte
}

func (f *trendStore) LoadTrendSide(_ context.Context, _, _, run string, revision int) (postgres.ComparisonSide, error) {
	f.sides++
	return postgres.ComparisonSide{RunID: run, Revision: revision, Body: f.body, BodySHA256: "0"}, nil
}

// TC-472: a compared point of two completed revisions takes the comparison counts kept for that
// pair and reads no report body; a body the trend must read and cannot validate is an error,
// never a point without numbers. The HTTP harness publishes only partial reports, so this is
// the compared path's handler test.
func TestTC472TrendComparedPointComesFromTheKeptComparison(t *testing.T) {
	f := &trendStore{body: []byte(`{"not":"a report"}`)}
	s := &Server{store: f, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	done := func(run string) *postgres.TrendRevision {
		return &postgres.TrendRevision{RunID: run, Revision: 1, Status: "completed", QualityVerdict: "attention_required", BuilderVersion: report.BuilderVersion, CreatedAt: at}
	}
	runs := []postgres.TrendRun{
		{ID: "b", Status: "completed", CreatedAt: at.Add(time.Hour), Profile: "deep-review", ScopeKind: "full", Report: done("b"), Baseline: done("a")},
		{ID: "a", Status: "completed", CreatedAt: at, Profile: "deep-review", ScopeKind: "full", Report: done("a")},
	}
	rev := history.Revision{Status: "completed", AIReview: report.AIReviewPerformed, BuilderVersion: report.BuilderVersion, Summary: history.Counts{Total: 5, Actionable: 2}}
	s.trend.putRevision(revisionKey("a", 1), rev)
	s.trend.putRevision(revisionKey("b", 1), rev)
	kept := history.Change{Counts: map[string]int{"new": 2, "persisting": 3, "changed": 0, "absent_unverified": 1, "resolved_observed": 2}, New: 1, NewLeftOut: 1}
	s.trend.putPair(pairKey(runs[0]), kept)
	points, err := s.trendPoints(context.Background(), "actor", "project", runs)
	if err != nil || len(points) != 2 || f.sides != 0 {
		t.Fatalf("points %+v err %v body reads %d", points, err, f.sides)
	}
	b, a := points[0], points[1]
	if !b.Comparable || b.NotComparableReason != nil || b.Change == nil || !maps.Equal(b.Change.Counts, kept.Counts) || b.Change.New != 1 || b.Change.NewLeftOut != 1 ||
		b.Report.Summary == nil || b.Report.Summary.Actionable != 2 || b.Baseline == nil || b.Baseline.RunID != "a" {
		t.Fatalf("compared point %+v", b)
	}
	if a.Comparable || a.NotComparableReason == nil || *a.NotComparableReason != history.TrendNoBaseline || a.Change != nil {
		t.Fatalf("first point %+v", a)
	}
	// A pair Compare found not comparable is kept as such.
	s2 := &Server{store: f, log: s.log}
	s2.trend.putRevision(revisionKey("a", 1), rev)
	s2.trend.putRevision(revisionKey("b", 1), rev)
	s2.trend.putPair(pairKey(runs[0]), history.Change{})
	if points, err = s2.trendPoints(context.Background(), "actor", "project", runs); err != nil || *points[0].NotComparableReason != history.TrendSchemeDiffers {
		t.Fatalf("kept incomparable pair %+v %v", points, err)
	}
	// Nothing kept: the body is read, and an invalid one fails the request.
	cold := &Server{store: f, log: s.log}
	if _, err := cold.trendPoints(context.Background(), "actor", "project", runs); !errors.Is(err, errTrendBody) || f.sides != 1 {
		t.Fatalf("invalid body: %v after %d reads", err, f.sides)
	}
}

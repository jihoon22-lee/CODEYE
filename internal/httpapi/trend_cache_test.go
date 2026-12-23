package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// trendStore answers the trend's two reads from memory: a window per project for its members,
// and the bodies by run and revision. It records every body read; every other Store method is
// absent (a call panics).
type trendStore struct {
	Store
	mu      sync.Mutex
	members map[string]string // project → its one member
	windows map[string][]postgres.TrendRun
	bodies  map[string][]byte // run/revision → body; missing: deleted since the window
	invalid map[string]bool   // run/revision whose request no longer parses
	block   map[string]bool   // run/revision whose read waits for the request's deadline
	blocked chan string       // receives a blocked run/revision once its read is waiting
	reads   []string          // project:run/revision
}

func (f *trendStore) LoadTrendWindow(_ context.Context, actor, project string, _ int) (postgres.TrendWindow, error) {
	if f.members[project] != actor {
		return postgres.TrendWindow{}, domain.ErrNotFound
	}
	return postgres.TrendWindow{Runs: f.windows[project]}, nil
}

func (f *trendStore) LoadTrendSide(ctx context.Context, actor, project, run string, revision int) (postgres.ComparisonSide, error) {
	f.mu.Lock()
	k := revisionKey(run, revision)
	f.reads = append(f.reads, project+":"+k)
	body, ok := f.bodies[k]
	member, block, invalid := f.members[project] == actor, f.block[k], f.invalid[k]
	f.mu.Unlock()
	switch {
	case !member:
		return postgres.ComparisonSide{}, domain.ErrNotFound
	case block:
		if f.blocked != nil {
			f.blocked <- k
		}
		<-ctx.Done()
		return postgres.ComparisonSide{}, ctx.Err()
	case !ok:
		return postgres.ComparisonSide{}, postgres.ErrTrendSideUnreadable
	case invalid:
		return postgres.ComparisonSide{}, fmt.Errorf("%w: %w", postgres.ErrTrendSideUnreadable, domain.ErrInvalid)
	}
	return postgres.ComparisonSide{RunID: run, Revision: revision, Body: body, BodySHA256: domain.Digest(body),
		Profile: "deep-review", Scope: domain.Scope{Kind: "full"}, Source: json.RawMessage(`{"kind":"local"}`)}, nil
}

func (f *trendStore) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reads)
}

var trendAt = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func trendRevision(run string) *postgres.TrendRevision {
	return &postgres.TrendRevision{RunID: run, Revision: 1, Status: "partial", QualityVerdict: "attention_required", BuilderVersion: report.BuilderVersion, CreatedAt: trendAt}
}

// trendChain is a window of runs, newest first, each published and compared with the one before.
func trendChain(ids ...string) []postgres.TrendRun {
	runs := make([]postgres.TrendRun, len(ids))
	for i, id := range ids {
		runs[len(ids)-1-i] = postgres.TrendRun{ID: id, Status: "partial", CreatedAt: trendAt.Add(time.Duration(i) * time.Hour), Profile: "deep-review", ScopeKind: "full", Report: trendRevision(id)}
		if i > 0 {
			runs[len(ids)-1-i].Baseline = trendRevision(ids[i-1])
		}
	}
	return runs
}

// exampleBody is a valid stored report: the published example (an fp2 builder), which is
// marked demo while a published report is not.
func exampleBody(t *testing.T) []byte { return storedExample(t, "report") }

func storedExample(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../examples/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["demo"] = false
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := report.Unmarshal(body); err != nil {
		t.Fatalf("example report: %v", err)
	}
	return body
}

func newTrendServer(f *trendStore) *Server {
	return &Server{store: f, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func reasonOf(p trendPoint) string {
	if p.NotComparableReason == nil {
		return ""
	}
	return *p.NotComparableReason
}

// getTrend is GET /projects/{project}/trend as actor through the handler.
func getTrend(t *testing.T, s *Server, actor, project string) (int, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.getProjectTrend(&request{w: rec, r: httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project+"/trend", nil), params: []string{project}, session: postgres.Session{UserID: actor}})
	return rec.Code, rec.Body.Bytes()
}

type trendAnswer struct {
	Points  []trendPoint `json:"points"`
	Partial bool         `json:"partial"`
	More    bool         `json:"more"`
}

// TC-472: a compared point of two revisions takes the comparison counts kept for that pair and
// reads no report body; a pair Compare found not comparable is kept as such.
func TestTC472TrendComparedPointComesFromTheKeptComparison(t *testing.T) {
	f := &trendStore{}
	s := newTrendServer(f)
	runs := trendChain("a", "b")
	rev := history.Revision{Status: "partial", AIReview: report.AIReviewPerformed, BuilderVersion: report.BuilderVersion, Summary: history.Counts{Total: 5, Actionable: 2}}
	s.trend.putRevision(revisionKey("a", 1), rev)
	s.trend.putRevision(revisionKey("b", 1), rev)
	kept := history.Change{Counts: map[string]int{"new": 2, "persisting": 3, "changed": 0, "absent_unverified": 1, "resolved_observed": 2}, New: 1, NewLeftOut: 1}
	s.trend.putPair(pairKey(runs[0]), kept)
	points, partial, err := s.trendPoints(context.Background(), "actor", "project", runs)
	if err != nil || partial || len(points) != 2 || f.readCount() != 0 {
		t.Fatalf("points %+v partial %v err %v body reads %v", points, partial, err, f.reads)
	}
	b, a := points[0], points[1]
	if !b.Comparable || b.NotComparableReason != nil || b.Change == nil || !maps.Equal(b.Change.Counts, kept.Counts) || b.Change.New != 1 || b.Change.NewLeftOut != 1 ||
		b.Report.Summary == nil || b.Report.Summary.Actionable != 2 || b.Baseline == nil || b.Baseline.RunID != "a" {
		t.Fatalf("compared point %+v", b)
	}
	if a.Comparable || reasonOf(a) != history.TrendNoBaseline || a.Change != nil {
		t.Fatalf("first point %+v", a)
	}
	s2 := newTrendServer(f)
	s2.trend.putRevision(revisionKey("a", 1), rev)
	s2.trend.putRevision(revisionKey("b", 1), rev)
	s2.trend.putPair(pairKey(runs[0]), history.Change{})
	if points, _, err = s2.trendPoints(context.Background(), "actor", "project", runs); err != nil || reasonOf(points[0]) != history.TrendSchemeDiffers {
		t.Fatalf("kept incomparable pair %+v %v", points, err)
	}
}

// TC-472: a cold request reads each body once and computes every point; the next request takes
// everything from what the first kept and reads no body, answering the same bytes.
func TestTC472TrendColdRequestComputesThenServesFromTheCache(t *testing.T) {
	body := exampleBody(t)
	f := &trendStore{members: map[string]string{"p": "u"}, windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b", "c")},
		bodies: map[string][]byte{"a/1": body, "b/1": body, "c/1": body}}
	s := newTrendServer(f)
	code, cold := getTrend(t, s, "u", "p")
	if code != 200 || f.readCount() != 3 {
		t.Fatalf("cold %d %s, reads %v", code, cold, f.reads)
	}
	var d trendAnswer
	if err := json.Unmarshal(cold, &d); err != nil || d.Partial || len(d.Points) != 3 {
		t.Fatalf("cold %s", cold)
	}
	for _, p := range d.Points[:2] {
		if !p.Comparable || p.Change == nil || p.Change.Counts["persisting"] == 0 || p.Change.New != 0 {
			t.Fatalf("same body twice is all persisting: %+v", p)
		}
	}
	code, warm := getTrend(t, s, "u", "p")
	if code != 200 || f.readCount() != 3 || string(warm) != string(cold) {
		t.Fatalf("warm %d reads %v\n%s\n%s", code, f.reads, warm, cold)
	}
}

// TC-1931: the analysis that went on from the one before tells how many of its action items came
// from it, the first one that it has none, and the point's change is what the analysis did: one
// problem found, one fixed.
func TestTheTrendTellsTheProblemsThatWentOn(t *testing.T) {
	f := &trendStore{members: map[string]string{"p": "u"}, windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b")},
		bodies: map[string][]byte{"a/1": storedExample(t, "report-stages"), "b/1": storedExample(t, "report-stages-continued")}}
	code, raw := getTrend(t, newTrendServer(f), "u", "p")
	var d trendAnswer
	if code != 200 || json.Unmarshal(raw, &d) != nil || len(d.Points) != 2 {
		t.Fatalf("%d %s", code, raw)
	}
	now, first := d.Points[0], d.Points[1]
	if n := now.Report.CarriedFindings; n != 6 || now.Report.Summary.Actionable != 7 || first.Report.CarriedFindings != 0 {
		t.Errorf("%d of %d action items went on, %d of a first analysis", n, now.Report.Summary.Actionable, first.Report.CarriedFindings)
	}
	if now.Change == nil || now.Change.New != 1 || now.Change.NewLeftOut != 0 || now.Change.Counts[history.StateResolvedObserved] != 1 {
		t.Errorf("change %+v", now.Change)
	}
}

// TC-472: one run's trouble is its point's reason, never the whole trend's failure: a body that
// fails validation, a revision deleted since the window was read and a run whose request no
// longer parses each give their point report_unreadable and the point comparing with them
// baseline_unreadable. The failure is read once per request and not kept: the next request
// reads it again, and a repaired body is compared. Losing membership mid-request stays the
// project's 404.
func TestTC472TrendUnreadableReportIsThatPointsReason(t *testing.T) {
	body := exampleBody(t)
	for _, broken := range []string{"invalid body", "deleted", "request no longer parses"} {
		f := &trendStore{members: map[string]string{"p": "u"}, windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b", "c")},
			bodies: map[string][]byte{"a/1": body, "b/1": body, "c/1": body}, invalid: map[string]bool{}}
		switch broken {
		case "invalid body":
			f.bodies["b/1"] = []byte(`{"not":"a report"}`)
		case "deleted":
			delete(f.bodies, "b/1")
		default:
			f.invalid["b/1"] = true
		}
		s := newTrendServer(f)
		code, raw := getTrend(t, s, "u", "p")
		var d trendAnswer
		if code != 200 || json.Unmarshal(raw, &d) != nil || d.Partial || len(d.Points) != 3 {
			t.Fatalf("%s: %d %s", broken, code, raw)
		}
		c, b, a := d.Points[0], d.Points[1], d.Points[2]
		if reasonOf(b) != history.TrendReportUnreadable || b.Report != nil || b.Baseline != nil || b.Change != nil || b.Comparable {
			t.Fatalf("%s: unreadable point %+v", broken, b)
		}
		if reasonOf(c) != history.TrendBaselineUnreadable || c.Report == nil || c.Report.Summary == nil || c.Baseline == nil || c.Baseline.RunID != "b" || c.Change != nil {
			t.Fatalf("%s: point comparing with it %+v", broken, c)
		}
		if reasonOf(a) != history.TrendNoBaseline || a.Report == nil {
			t.Fatalf("%s: first point %+v", broken, a)
		}
		if n := slices.Index(f.reads, "p:b/1"); n < 0 || slices.Index(f.reads[n+1:], "p:b/1") >= 0 {
			t.Fatalf("%s: b read once in the request: %v", broken, f.reads)
		}
		// Repaired: the next request reads it again and compares.
		f.mu.Lock()
		f.bodies["b/1"], f.invalid = body, nil
		f.mu.Unlock()
		if _, raw = getTrend(t, s, "u", "p"); json.Unmarshal(raw, &d) != nil || !d.Points[0].Comparable || !d.Points[1].Comparable {
			t.Fatalf("%s: repaired %s", broken, raw)
		}
	}
	// Membership lost between the window and a body: the project's answer, not a point's.
	f := &trendStore{members: map[string]string{"p": "u"}, windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b")}}
	s := newTrendServer(f)
	f.members = map[string]string{}
	if _, _, err := s.trendPoints(context.Background(), "u", "p", f.windows["p"]); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("membership lost: %v", err)
	}
}

// TC-472: the request's deadline ends the computing, not the answer: the points computed before
// it are answered, the rest say not_computed_yet, and the answer is partial. What was computed is
// kept, so the next request continues from there and completes.
func TestTC472TrendDeadlineAnswersWhatWasComputed(t *testing.T) {
	body := exampleBody(t)
	f := &trendStore{members: map[string]string{"p": "u"}, windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b")},
		bodies: map[string][]byte{"a/1": body, "b/1": body, "c/1": body}, block: map[string]bool{"c/1": true}}
	s := newTrendServer(f)
	// a and b are computed and kept by an earlier request; then c is published. The test, not the
	// clock, decides when the request's deadline passes: once the read of c is waiting, it expires
	// the request's context with the deadline's own error. No step depends on machine speed.
	if code, _ := getTrend(t, s, "u", "p"); code != 200 {
		t.Fatalf("warm %d", code)
	}
	f.windows["p"] = trendChain("a", "b", "c")
	f.blocked = make(chan string)
	expire := make(chan context.CancelCauseFunc, 1)
	s.trend.deadline = func(parent context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancelCause(parent)
		expire <- cancel
		return ctx, func() { cancel(context.Canceled) }
	}
	type answer struct {
		code int
		raw  []byte
	}
	done := make(chan answer, 1)
	go func() {
		code, raw := getTrend(t, s, "u", "p")
		done <- answer{code, raw}
	}()
	if k := <-f.blocked; k != "c/1" {
		t.Fatalf("blocked on %s", k)
	}
	(<-expire)(context.DeadlineExceeded)
	got := <-done
	code, raw := got.code, got.raw
	var d trendAnswer
	if code != 200 || json.Unmarshal(raw, &d) != nil || !d.Partial || len(d.Points) != 3 {
		t.Fatalf("deadline: %d %s", code, raw)
	}
	c, b, a := d.Points[0], d.Points[1], d.Points[2]
	if reasonOf(c) != history.TrendNotComputed || c.Report != nil || c.Change != nil {
		t.Fatalf("not computed %+v", c)
	}
	if !b.Comparable || b.Change == nil || reasonOf(a) != history.TrendNoBaseline {
		t.Fatalf("computed before the deadline %+v %+v", b, a)
	}
	// The next request reads c and, to compare with it, b; not a, nor the pair of a and b.
	// It runs with the handler's own deadline (trendTimeout), not the one the test expired.
	f.mu.Lock()
	f.block, f.reads = nil, nil
	f.mu.Unlock()
	s.trend.deadline = nil
	if code, raw = getTrend(t, s, "u", "p"); code != 200 || json.Unmarshal(raw, &d) != nil || d.Partial || !d.Points[0].Comparable {
		t.Fatalf("continued %d %s", code, raw)
	}
	if !slices.Equal(f.reads, []string{"p:c/1", "p:b/1"}) {
		t.Fatalf("continued reads %v", f.reads)
	}
}

// TC-472: the kept values are keyed by run and revision, and a point is only ever built from the
// requested project's window: a member of another project never receives this project's points,
// cached or not, and asking for this project is the project's 404.
func TestTC472TrendCacheStaysWithinItsProject(t *testing.T) {
	body := exampleBody(t)
	f := &trendStore{members: map[string]string{"p": "u", "q": "v"},
		windows: map[string][]postgres.TrendRun{"p": trendChain("a", "b"), "q": trendChain("x", "y")},
		bodies:  map[string][]byte{"a/1": body, "b/1": body, "x/1": body, "y/1": body}}
	s := newTrendServer(f)
	if code, _ := getTrend(t, s, "u", "p"); code != 200 {
		t.Fatalf("warm p: %d", code)
	}
	if code, _ := getTrend(t, s, "v", "p"); code != http.StatusNotFound {
		t.Fatalf("v asks for p: %d", code)
	}
	f.reads = nil
	code, raw := getTrend(t, s, "v", "q")
	var d trendAnswer
	if code != 200 || json.Unmarshal(raw, &d) != nil || len(d.Points) != 2 || d.Points[0].RunID != "y" || d.Points[1].RunID != "x" {
		t.Fatalf("q: %d %s", code, raw)
	}
	for _, r := range f.reads {
		if r[:2] != "q:" {
			t.Fatalf("q's request read outside q: %v", f.reads)
		}
	}
}

// The kept values are bounded: beyond max the oldest key goes, in insertion order around the
// ring, and putting a kept key again changes nothing.
func TestTrendCacheForgetsItsOldestEntries(t *testing.T) {
	b := bounded[int]{max: 3}
	for i, k := range []string{"a", "b", "c", "a", "d", "e", "f", "g"} {
		b.put(k, i)
	}
	if len(b.m) != 3 || len(b.ring) != 3 {
		t.Fatalf("size %d ring %v", len(b.m), b.ring)
	}
	for _, k := range []string{"a", "b", "c", "d"} {
		if _, ok := b.get(k); ok {
			t.Fatalf("%s kept: %v", k, b.m)
		}
	}
	for k, want := range map[string]int{"e": 5, "f": 6, "g": 7} {
		if v, ok := b.get(k); !ok || v != want {
			t.Fatalf("%s = %d %v", k, v, ok)
		}
	}
	b.put("e", 99)
	if v, _ := b.get("e"); v != 5 {
		t.Fatalf("a kept key changed: %d", v)
	}
}

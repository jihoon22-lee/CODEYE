package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The project trend over real HTTP and PostgreSQL with the real report builder and publisher.
// Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.

type trendDoc struct {
	ProjectID string `json:"project_id"`
	Limit     int    `json:"limit"`
	More      bool   `json:"more"`
	Partial   bool   `json:"partial"`
	Points    []struct {
		RunID           string  `json:"run_id"`
		Status          string  `json:"status"`
		PullRequest     *int    `json:"pull_request"`
		Profile         string  `json:"profile"`
		Scope           string  `json:"scope"`
		DurationSeconds *int64  `json:"duration_seconds"`
		StartedAt       *string `json:"started_at"`
		FinishedAt      *string `json:"finished_at"`
		Report          *struct {
			Revision       int            `json:"revision"`
			Status         string         `json:"status"`
			QualityVerdict string         `json:"quality_verdict"`
			AIReview       string         `json:"ai_review"`
			Summary        map[string]int `json:"summary"`
		} `json:"report"`
		Baseline *struct {
			RunID    string `json:"run_id"`
			Revision int    `json:"revision"`
			Status   string `json:"status"`
		} `json:"baseline"`
		Comparable          bool            `json:"comparable"`
		NotComparableReason *string         `json:"not_comparable_reason"`
		Change              json.RawMessage `json:"change"`
	} `json:"points"`
}

func (e *env) trend(u user, project, query string) (trendDoc, []byte) {
	e.t.Helper()
	r := e.do("GET", "/api/v1/projects/"+project+"/trend"+query, nil, u.o()).want(e.t, 200, "")
	var d trendDoc
	if err := json.Unmarshal(r.raw, &d); err != nil {
		e.t.Fatal(err)
	}
	return d, r.raw
}

// TC-472: the trend lists the runs newest first with the run history's facts, publish-time
// counts, the default comparison's baseline and that comparison's counts (partial runs
// included); failed and unpublished runs carry a reason and never a zero; permissions are the
// run history's.
func TestTC472ProjectTrendOverHTTP(t *testing.T) {
	e := newEnv(t)
	fx := e.nodeFixture()
	owner, viewer, stranger := fx.user, e.newUser(), e.newUser()
	if err := e.store.SetMember(context.Background(), owner.id, fx.projectID, viewer.id, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.trend(viewer, fx.projectID, ""); len(d.Points) != 0 || d.More || d.Limit != 20 || d.ProjectID != fx.projectID {
		t.Fatalf("empty project %+v", d)
	}
	e.do("GET", "/api/v1/projects/"+fx.projectID+"/trend", nil, stranger.o()).want(t, 404, "NOT_FOUND")
	for _, q := range []string{"?limit=0", "?limit=51", "?limit=x", "?cursor=a", "?limit=2&limit=3"} {
		e.do("GET", "/api/v1/projects/"+fx.projectID+"/trend"+q, nil, owner.o()).want(t, 400, "INVALID_REQUEST")
	}

	base := e.drive(&fx, driveOpts{taskStatus: "succeeded"})
	e.publishRun(base)
	fixed := e.drive(&fx, driveOpts{taskStatus: "succeeded", edit: dropObservation("printf", "bad/bad.go", 12)})
	e.publishRun(fixed)
	failed := e.drive(&fx, driveOpts{taskStatus: "failed", edit: toolFailed})
	e.publishRun(failed)
	// The printf diagnostic comes back: new, and the baseline (fixed; a failed report is never a
	// default baseline) inspected that file with the same go vet.
	again := e.drive(&fx, driveOpts{taskStatus: "succeeded"})
	e.publishRun(again)
	queued := e.createRun(owner, fx.projectID)

	d, raw := e.trend(viewer, fx.projectID, "")
	if len(d.Points) != 5 || d.More || d.Partial {
		t.Fatalf("points %s", raw)
	}
	order := []string{queued, again.runID, failed.runID, fixed.runID, base.runID}
	for i, p := range d.Points {
		if p.RunID != order[i] || p.Profile != "deep-review" || p.Scope != "full" || p.PullRequest != nil {
			t.Fatalf("point %d %s", i, raw)
		}
	}
	// The queued run: no report, no numbers, no duration.
	if q := d.Points[0]; q.Report != nil || q.Baseline != nil || *q.NotComparableReason != "no_report" || q.DurationSeconds != nil || q.Status != "queued" || q.Comparable {
		t.Fatalf("queued %s", raw)
	}
	// The failed run: its status, no summary (never zero findings), no comparison.
	if f := d.Points[2]; f.Report == nil || f.Report.Status != "failed" || f.Report.Summary != nil || *f.NotComparableReason != "report_failed" || f.DurationSeconds == nil || f.Comparable {
		t.Fatalf("failed %s", raw)
	}
	// The published partial runs (the harness plans no AI review): the summary at publication,
	// the comparison's default baseline and, against it, the comparison's own counts.
	type change struct {
		Counts     map[string]int `json:"counts"`
		New        int            `json:"new"`
		NewLeftOut int            `json:"new_left_out"`
	}
	changes := map[string]change{}
	for _, p := range []int{1, 3, 4} {
		pt := d.Points[p]
		c := e.comparison(owner, "/api/v1/runs/"+pt.RunID+"/comparison")
		if pt.Report == nil || pt.Report.Status != "partial" || pt.Report.AIReview != "not_performed" {
			t.Fatalf("partial %s", raw)
		}
		if !maps.Equal(pt.Report.Summary, c.Summary.AtPublication) {
			t.Fatalf("summary %v, comparison at publication %v", pt.Report.Summary, c.Summary.AtPublication)
		}
		if (pt.Baseline == nil) != (c.Baseline == nil) || (pt.Baseline != nil && (pt.Baseline.RunID != c.Baseline.RunID || pt.Baseline.Revision != c.Baseline.Revision || pt.Baseline.Status != "partial")) {
			t.Fatalf("baseline of %s: trend %+v comparison %+v", pt.RunID, pt.Baseline, c.Baseline)
		}
		if pt.DurationSeconds == nil || pt.StartedAt == nil || pt.FinishedAt == nil {
			t.Fatalf("duration %s", raw)
		}
		if pt.Baseline == nil {
			if pt.Comparable || *pt.NotComparableReason != "no_baseline" || string(pt.Change) != "null" {
				t.Fatalf("first run %s", raw)
			}
			continue
		}
		var ch change
		if err := json.Unmarshal(pt.Change, &ch); err != nil || !pt.Comparable || pt.NotComparableReason != nil || !maps.Equal(ch.Counts, c.Counts) || ch.New+ch.NewLeftOut != c.Counts["new"] {
			t.Fatalf("change of %s: %s, comparison %v", pt.RunID, pt.Change, c.Counts)
		}
		changes[pt.RunID] = ch
	}
	if d.Points[3].Baseline.RunID != base.runID || d.Points[1].Baseline.RunID != fixed.runID || d.Points[4].Baseline != nil {
		t.Fatalf("baselines %s", raw)
	}
	// Real numbers: fixed resolved the printf diagnostic; again brought it back as new.
	if ch := changes[fixed.runID]; ch.Counts["resolved_observed"] != 1 || ch.Counts["persisting"] != 4 || ch.New != 0 || ch.NewLeftOut != 0 || ch.Counts["absent_unverified"] != 0 {
		t.Fatalf("fixed %+v", ch)
	}
	if ch := changes[again.runID]; ch.New != 1 || ch.NewLeftOut != 0 || ch.Counts["resolved_observed"] != 0 || ch.Counts["persisting"] != 4 {
		t.Fatalf("again %+v", ch)
	}

	// A disposition recorded after publication does not rewrite the trend (publish-time
	// counts), and the answer is the same from the cache.
	full := e.do("GET", "/api/v1/runs/"+fixed.runID+"/report?include_code=true", nil, owner.o()).want(t, 200, "")
	f0 := full.body["findings"].([]any)[0].(map[string]any)
	e.do("POST", "/api/v1/projects/"+fx.projectID+"/finding-reviews", map[string]any{"fingerprint": f0["fingerprint"], "disposition": "false_positive",
		"reason": "추세 시험", "run_id": fixed.runID, "revision": 1, "finding_id": f0["id"]},
		opts{cookie: owner.cookie, csrf: owner.csrf, idem: domain.NewID(), ifNoneMatch: "*"}).want(t, 201, "")
	if _, later := e.trend(viewer, fx.projectID, ""); string(later) != string(raw) {
		t.Fatalf("trend changed after a disposition:\n%s\n%s", raw, later)
	}
	if d, _ := e.trend(owner, fx.projectID, "?limit=2"); len(d.Points) != 2 || !d.More || d.Limit != 2 || d.Points[1].RunID != again.runID {
		t.Fatalf("window %+v", d)
	}
	// A revision that is not there (any more) is that side's problem; a non-member's is the
	// project's (handler: trend_cache_test.go).
	ctx := context.Background()
	if _, err := e.store.LoadTrendSide(ctx, owner.id, fx.projectID, fixed.runID, 2); !errors.Is(err, postgres.ErrTrendSideUnreadable) {
		t.Fatalf("missing revision: %v", err)
	}
	if _, err := e.store.LoadTrendSide(ctx, stranger.id, fx.projectID, fixed.runID, 1); !errors.Is(err, domain.ErrNotFound) || errors.Is(err, postgres.ErrTrendSideUnreadable) {
		t.Fatalf("non-member: %v", err)
	}
	if _, err := e.store.LoadTrendSide(ctx, owner.id, fx.projectID, fixed.runID, 1); err != nil {
		t.Fatalf("readable side: %v", err)
	}
}

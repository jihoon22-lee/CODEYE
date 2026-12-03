package httpapi

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The project trend over real HTTP and PostgreSQL with the real report builder and publisher.
// Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.

type trendDoc struct {
	ProjectID string `json:"project_id"`
	Limit     int    `json:"limit"`
	More      bool   `json:"more"`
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
// counts and the default comparison's baseline; failed, unpublished and partial runs carry a
// reason and never a zero; permissions are the run history's.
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
	queued := e.createRun(owner, fx.projectID)

	d, raw := e.trend(viewer, fx.projectID, "")
	if len(d.Points) != 4 || d.More {
		t.Fatalf("points %s", raw)
	}
	order := []string{queued, failed.runID, fixed.runID, base.runID}
	for i, p := range d.Points {
		if p.RunID != order[i] || p.Profile != "deep-review" || p.Scope != "full" || p.PullRequest != nil {
			t.Fatalf("point %d %s", i, raw)
		}
		if p.Comparable || p.NotComparableReason == nil || string(p.Change) != "null" {
			t.Fatalf("a harness run (no AI review) was compared: %s", raw)
		}
	}
	// The queued run: no report, no numbers, no duration.
	if q := d.Points[0]; q.Report != nil || q.Baseline != nil || *q.NotComparableReason != "no_report" || q.DurationSeconds != nil || q.Status != "queued" {
		t.Fatalf("queued %s", raw)
	}
	// The failed run: its status, no summary (never zero findings).
	if f := d.Points[1]; f.Report == nil || f.Report.Status != "failed" || f.Report.Summary != nil || *f.NotComparableReason != "report_failed" || f.DurationSeconds == nil {
		t.Fatalf("failed %s", raw)
	}
	// The published partial runs: the summary at publication, the comparison's default
	// baseline, and the reason for withholding new/resolved.
	runs := map[string]attemptRun{base.runID: base, fixed.runID: fixed}
	for _, p := range d.Points[2:] {
		c := e.comparison(owner, "/api/v1/runs/"+p.RunID+"/comparison")
		if p.Report == nil || p.Report.Status != "partial" || p.Report.AIReview != "not_performed" || *p.NotComparableReason != "ai_review_incomplete" {
			t.Fatalf("partial %s", raw)
		}
		if !maps.Equal(p.Report.Summary, c.Summary.AtPublication) {
			t.Fatalf("summary %v, comparison at publication %v", p.Report.Summary, c.Summary.AtPublication)
		}
		if (p.Baseline == nil) != (c.Baseline == nil) || (p.Baseline != nil && (p.Baseline.RunID != c.Baseline.RunID || p.Baseline.Revision != c.Baseline.Revision)) {
			t.Fatalf("baseline of %s: trend %+v comparison %+v", runs[p.RunID].runID, p.Baseline, c.Baseline)
		}
		if p.DurationSeconds == nil || p.StartedAt == nil || p.FinishedAt == nil {
			t.Fatalf("duration %s", raw)
		}
	}
	if d.Points[2].Baseline == nil || d.Points[2].Baseline.RunID != base.runID || d.Points[3].Baseline != nil {
		t.Fatalf("baselines %s", raw)
	}

	// A disposition recorded after publication does not rewrite the trend (publish-time
	// counts), and the answer is the same from the cache.
	full := e.do("GET", "/api/v1/runs/"+fixed.runID+"/report?include_code=true", nil, owner.o()).want(t, 200, "")
	f0 := full.body["findings"].([]any)[0].(map[string]any)
	e.do("POST", "/api/v1/projects/"+fx.projectID+"/finding-reviews", map[string]any{"fingerprint": f0["fingerprint"], "disposition": "false_positive",
		"reason": "추세 시험", "run_id": fixed.runID, "revision": 1, "finding_id": f0["id"]},
		opts{cookie: owner.cookie, csrf: owner.csrf, idem: domain.NewID(), ifNoneMatch: "*"}).want(t, 201, "")
	if _, again := e.trend(viewer, fx.projectID, ""); string(again) != string(raw) {
		t.Fatalf("trend changed after a disposition:\n%s\n%s", raw, again)
	}
	if d, _ := e.trend(owner, fx.projectID, "?limit=2"); len(d.Points) != 2 || !d.More || d.Limit != 2 || d.Points[1].RunID != failed.runID {
		t.Fatalf("window %+v", d)
	}
}

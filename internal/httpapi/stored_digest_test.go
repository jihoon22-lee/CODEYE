package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// alterStoredBody changes the stored bytes of a run's report revisions under
// the database's guards (in the test's own schema): the digest constraint is
// dropped and the immutability trigger disabled, and a space is appended, so
// the body still decodes to the same report and only its digest tells.
func alterStoredBody(t *testing.T, pool *pgxpool.Pool, runID string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{"ALTER TABLE reports DROP CONSTRAINT reports_body_digest", "ALTER TABLE reports DISABLE TRIGGER reports_immutable"} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	tag, err := pool.Exec(ctx, `UPDATE reports SET body = body || '\x20'::bytea WHERE run_id=$1`, runID)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("altering the stored body: %v (%d rows)", err, tag.RowsAffected())
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE reports ENABLE TRIGGER reports_immutable"); err != nil {
		t.Fatal(err)
	}
}

// TC-612: every reader of a stored report body checks it against the digest
// stored beside it before using any of it. A body altered underneath (still
// a valid report) is refused the way each reader refuses an unreadable
// report: the report and the fix request answer REPORT_INVALID, the
// comparison too, the trend marks the run's report unreadable, and a finding
// review naming the revision is not recorded. Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.
func TestStoredBodyAlteredUnderneathIsNotRead(t *testing.T) {
	e := newEnv(t)
	a := e.drive(nil, driveOpts{taskStatus: "succeeded"})
	e.publishRun(a)
	owner := a.f.user
	full := e.do("GET", "/api/v1/runs/"+a.runID+"/report?include_code=true", nil, owner.o()).want(t, 200, "")
	var finding map[string]any
	for _, x := range full.body["findings"].([]any) {
		if f := x.(map[string]any); finding == nil && f["fingerprint"] != nil {
			finding = f
		}
	}
	if finding == nil {
		t.Fatalf("no finding with a fingerprint in %s", full.raw)
	}
	fix := "/api/v1/runs/" + a.runID + "/findings/" + finding["id"].(string) + "/fix-request"
	e.do("GET", fix, nil, owner.o()).want(t, 200, "")
	e.do("GET", "/api/v1/runs/"+a.runID+"/comparison", nil, owner.o()).want(t, 200, "")

	alterStoredBody(t, e.pool, a.runID)
	// Each refusal leaves its own digest_mismatch line in the log, except the
	// report export, whose log line carries no reason.
	logged := func(what string, before int) {
		t.Helper()
		if !strings.Contains(e.logs.String()[before:], `"reason":"digest_mismatch"`) {
			t.Fatalf("%s: no digest_mismatch in the log", what)
		}
	}
	for _, path := range []string{"/api/v1/runs/" + a.runID + "/report", "/api/v1/runs/" + a.runID + "/report?format=markdown"} {
		e.do("GET", path, nil, owner.o()).want(t, 500, "REPORT_INVALID")
	}
	for _, path := range []string{fix, "/api/v1/runs/" + a.runID + "/comparison"} {
		before := len(e.logs.String())
		e.do("GET", path, nil, owner.o()).want(t, 500, "REPORT_INVALID")
		logged(path, before)
	}
	before := len(e.logs.String())
	if _, raw := e.trend(owner, a.f.projectID, ""); !strings.Contains(string(raw), `"report_unreadable"`) {
		t.Fatalf("the trend read the altered body: %s", raw)
	}
	logged("trend", before)
	review := map[string]any{"fingerprint": finding["fingerprint"], "disposition": "false_positive", "reason": "테스트 환경 전용 코드다",
		"run_id": a.runID, "revision": 1, "finding_id": finding["id"]}
	before = len(e.logs.String())
	e.do("POST", "/api/v1/projects/"+a.f.projectID+"/finding-reviews", review,
		opts{cookie: owner.cookie, csrf: owner.csrf, idem: "altered", ifNoneMatch: "*"}).want(t, 422, "VALIDATION_FAILED")
	logged("finding review", before)
}

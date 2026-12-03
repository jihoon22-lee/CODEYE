package postgres

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// alterReportBody changes the stored bytes of a run's report under the
// database's guards (in the test's own schema): a space is appended, so the
// body still decodes and only the digest stored beside it tells.
func alterReportBody(t *testing.T, s *Store, run string) {
	t.Helper()
	sqlExec(t, s, "ALTER TABLE reports DROP CONSTRAINT IF EXISTS reports_body_digest")
	sqlExec(t, s, "ALTER TABLE reports DISABLE TRIGGER reports_immutable")
	sqlExec(t, s, `UPDATE reports SET body = body || '\x20'::bytea WHERE run_id=$1`, run)
	sqlExec(t, s, "ALTER TABLE reports ENABLE TRIGGER reports_immutable")
}

// TC-612: the store hands each reader of a stored body the digest stored
// beside it: the finding review and the issue claim pass it to their check
// (which refuses an altered body), and the language list reads nothing of an
// altered body. Skips without CODEYE_TEST_DATABASE_URL.
func TestStoredBodyReadersGetTheStoredDigest(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	f := reportFinding("f1", "a.go", 5)
	withFinding := func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"a.go"}, f) }
	kept := e.runWithReport(p, "r1", deepReview, "3", withFinding)
	altered := e.runWithReport(p, "r2", deepReview, "3", withFinding)
	alterReportBody(t, e.s, altered)
	check := func(body []byte, digest string) error { return report.CheckStoredDigest(body, digest) }

	review := func(run, key string) ReviewRequest {
		return ReviewRequest{Fingerprint: f.Fingerprint, Disposition: "false_positive", Reason: "검토 사유", RunID: run, ReportRevision: 1, FindingID: "f1",
			Key: key, Digest: domain.Digest([]byte(key)), Verify: check}
	}
	if _, _, err := e.s.SetFindingReview(e.ctx, e.user, p, review(altered, "a")); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("review of an altered revision: %v", err)
	}
	if _, _, err := e.s.SetFindingReview(e.ctx, e.user, p, review(kept, "k")); err != nil {
		t.Fatalf("review of a kept revision: %v", err)
	}
	claim := func(run, key string) IssueClaimRequest {
		return IssueClaimRequest{Fingerprint: f.Fingerprint, RunID: run, Revision: 1, FindingID: "f1", Host: "github.com", Repository: "octo/billing",
			Key: key, Lease: time.Minute, Verify: check}
	}
	if _, err := e.s.ClaimFindingIssue(e.ctx, e.user, p, claim(altered, "a")); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("issue claim on an altered revision: %v", err)
	}
	if _, err := e.s.ClaimFindingIssue(e.ctx, e.user, p, claim(kept, "k")); err != nil {
		t.Fatalf("issue claim on a kept revision: %v", err)
	}

	// The language list reads the latest report of the project.
	languages := func(run string) []byte { return []byte(`{"static_analysis":{"languages":[{"ecosystem":"go"}]}}`) }
	last := e.runWithReport(p, "r3", deepReview, "3", languages)
	alterReportBody(t, e.s, last)
	if got, err := e.s.ProjectLanguages(e.ctx, e.user); err != nil || len(got) != 0 {
		t.Fatalf("languages of an altered body: %v %v", got, err)
	}
	e.runWithReport(p, "r4", deepReview, "3", languages)
	if got, err := e.s.ProjectLanguages(e.ctx, e.user); err != nil || !slices.Equal(got, []string{"go"}) {
		t.Fatalf("languages of a kept body: %v %v", got, err)
	}
}

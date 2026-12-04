package postgres

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// The finding issue row over a real database: a claim taken over after it
// lapsed keeps what the earlier attempt sent (its code choice, run, finding,
// actor) until the caller rebinds it; a release after an unknown outcome
// keeps the claim through the settle time; a drop removes the row; and the
// audit row of a finished issue says what the row says. Skips without
// CODEYE_TEST_DATABASE_URL.
func TestFindingIssueClaimKeepsWhatWasSent(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	f := reportFinding("f1", "a.go", 5)
	run := e.runWithReport(p, "r1", deepReview, "3", func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"a.go"}, f) })
	verify := func(body []byte, _ string) error {
		var r report.Report
		if json.Unmarshal(body, &r) != nil {
			return domain.ErrInvalid
		}
		for _, x := range r.Findings {
			if x.ID == "f1" && x.Fingerprint == f.Fingerprint {
				return nil
			}
		}
		return domain.ErrInvalid
	}
	other, _ := e.s.CreateUserNamed(e.ctx, "")
	if err := e.s.SetMember(e.ctx, e.user, p, other, domain.RoleRunner); err != nil {
		t.Fatal(err)
	}
	req := func(includeCode bool, key string) IssueClaimRequest {
		return IssueClaimRequest{Fingerprint: f.Fingerprint, RunID: run, Revision: 1, FindingID: "f1", Host: "github.com", Repository: "octo/billing",
			IncludeCode: includeCode, Key: key, Lease: time.Minute, Verify: verify}
	}
	first, err := e.s.ClaimFindingIssue(e.ctx, e.user, p, req(true, "k1"))
	if err != nil || first.Resumed || first.Done {
		t.Fatalf("first claim: %+v %v", first, err)
	}
	// An unknown outcome: the claim settles; a request meanwhile waits.
	if err := e.s.ReleaseFindingIssue(e.ctx, first.Issue.ID, false, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ClaimFindingIssue(e.ctx, other, p, req(false, "k2")); !errors.Is(err, ErrIssueInProgress) {
		t.Fatalf("during the settle time: %v", err)
	}
	// After it lapses, another user's retry with the other code choice
	// takes the row over as it is.
	if err := e.s.ReleaseFindingIssue(e.ctx, first.Issue.ID, false, 0); err != nil {
		t.Fatal(err)
	}
	resumed, err := e.s.ClaimFindingIssue(e.ctx, other, p, req(false, "k2"))
	if err != nil || !resumed.Resumed || resumed.Issue.ID != first.Issue.ID || !resumed.Issue.IncludeCode || resumed.Issue.ActorID != e.user {
		t.Fatalf("resumed: %+v %v", resumed, err)
	}
	// Adopting the earlier attempt's issue records (and audits) its choice.
	done, err := e.s.FinishFindingIssue(e.ctx, other, resumed.Issue.ID, 7, "https://github.com/octo/billing/issues/7")
	if err != nil || !done.IncludeCode || done.ActorID != e.user {
		t.Fatalf("finish: %+v %v", done, err)
	}
	var detail map[string]any
	if err := e.s.pool.QueryRow(e.ctx, "SELECT detail FROM audit_events WHERE action=$1 AND target_id=$2", AuditFindingIssueCreated, done.ID).Scan(&detail); err != nil || detail["include_code"] != true {
		t.Fatalf("audit %v %v", detail, err)
	}

	// A second finding: the retry finds nothing, rebinds, and the row says
	// what it will send.
	g := reportFinding("f2", "b.go", 9)
	run2 := e.runWithReport(p, "r2", deepReview, "3", func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"b.go"}, g) })
	verify2 := func(body []byte, _ string) error {
		var r report.Report
		if json.Unmarshal(body, &r) != nil || len(r.Findings) != 1 || r.Findings[0].Fingerprint != g.Fingerprint {
			return domain.ErrInvalid
		}
		return nil
	}
	req2 := func(includeCode bool, key string) IssueClaimRequest {
		return IssueClaimRequest{Fingerprint: g.Fingerprint, RunID: run2, Revision: 1, FindingID: "f2", Host: "github.com", Repository: "octo/billing",
			IncludeCode: includeCode, Key: key, Lease: time.Minute, Verify: verify2}
	}
	a, err := e.s.ClaimFindingIssue(e.ctx, e.user, p, req2(true, "k3"))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.ReleaseFindingIssue(e.ctx, a.Issue.ID, false, 0); err != nil {
		t.Fatal(err)
	}
	b, err := e.s.ClaimFindingIssue(e.ctx, other, p, req2(false, "k4"))
	if err != nil || !b.Resumed || !b.Issue.IncludeCode {
		t.Fatalf("resumed: %+v %v", b, err)
	}
	rebound, err := e.s.RebindFindingIssue(e.ctx, other, p, b.Issue.ID, req2(false, "k4"))
	if err != nil || rebound.IncludeCode || rebound.ActorID != other {
		t.Fatalf("rebind: %+v %v", rebound, err)
	}
	// A lapsed claim cannot be rebound.
	if err := e.s.ReleaseFindingIssue(e.ctx, b.Issue.ID, false, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RebindFindingIssue(e.ctx, other, p, b.Issue.ID, req2(true, "k5")); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("rebind of a lapsed claim: %v", err)
	}
	// A drop removes the row.
	if err := e.s.ReleaseFindingIssue(e.ctx, b.Issue.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	var rows int
	_ = e.s.pool.QueryRow(e.ctx, "SELECT count(*) FROM finding_issues WHERE fingerprint=$1", g.Fingerprint).Scan(&rows)
	if rows != 0 {
		t.Fatalf("%d rows after a drop", rows)
	}
}

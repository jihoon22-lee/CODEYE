package httpapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/findingissue"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The fix request and the GitHub issue of a finding over real HTTP and
// PostgreSQL with a fake GitHub API: a local folder project says why no
// issue can be made; the same project moved to a GitHub repository needs the
// platform credential, then creates one issue per finding identity (a second
// request returns it), audits it without its text, and says exactly why
// GitHub refused (issues off, no write permission). Viewers read the issue
// and may not create one. Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.
func TestFindingIssuesOverHTTP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	e := newEnv(t)
	fake := githubtest.New(testGitHubToken, "octo")
	defer fake.Close()
	fake.AddRepository("acme/widget", githubtest.Repository{})
	state := filepath.Join(t.TempDir(), "state")
	e.inst = &Instance{StateDir: state, GitHubAPI: fake.URL}
	e.start(t.TempDir())
	a := e.driveAttempt("succeeded")
	e.publishRun(a)
	u := e.login(a.f.user.id)
	ctx := context.Background()

	full := e.do("GET", "/api/v1/runs/"+a.runID+"/report?include_code=true", nil, u.o()).want(t, 200, "")
	var findings []map[string]any
	seen := map[string]bool{}
	for _, x := range full.body["findings"].([]any) {
		f := x.(map[string]any)
		if fp, _ := f["fingerprint"].(string); fp != "" && !seen[fp] {
			seen[fp] = true
			findings = append(findings, f)
		}
	}
	if len(findings) < 3 {
		t.Fatalf("need three finding identities, have %d", len(findings))
	}
	base := func(f map[string]any) string { return "/api/v1/runs/" + a.runID + "/findings/" + f["id"].(string) }

	// The text to copy, built on the server.
	fr := e.do("GET", base(findings[0])+"/fix-request?current=false_positive", nil, u.o()).want(t, 200, "")
	if body := fr.body["body"].(string); !strings.HasPrefix(body, "# 수정 요청: ") || !strings.Contains(body, "/#/projects/"+a.f.projectID+"/runs/"+a.runID+"/findings/") ||
		!strings.Contains(body, "현재 오탐") || fr.body["format"] != "markdown" {
		t.Fatalf("fix request %s", fr.raw)
	}
	e.do("GET", base(findings[0])+"/fix-request?current=nope", nil, u.o()).want(t, 400, "INVALID_REQUEST")
	e.do("GET", "/api/v1/runs/"+a.runID+"/findings/no_such/fix-request", nil, u.o()).want(t, 404, "FINDING_NOT_FOUND")

	// A local folder project has no repository to open an issue in.
	st := e.do("GET", base(findings[0])+"/issue", nil, u.o()).want(t, 200, "")
	if st.body["can_create"] != false || st.body["unavailable_reason"] != "issue_not_github_repository" || st.body["issue"] != nil {
		t.Fatalf("local %s", st.raw)
	}
	post := func(f map[string]any, status int, code string) resp {
		return e.do("POST", base(f)+"/issue", map[string]any{"revision": 1, "include_code": false}, opts{cookie: u.cookie, csrf: u.csrf, idem: domain.NewID()}).want(t, status, code)
	}
	if r := post(findings[0], 422, "ISSUE_UNAVAILABLE"); r.body["error"].(map[string]any)["details"].(map[string]any)["reason"] != "issue_not_github_repository" {
		t.Fatalf("local post %s", r.raw)
	}

	// The project moves to a GitHub repository.
	prov, _, err := e.store.EnsureProvider(ctx, github.Host)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.store.GetProject(ctx, u.id, a.f.projectID)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	_ = json.Unmarshal(p.Config, &config)
	config["source"] = map[string]any{"kind": "git", "provider_id": prov.ID, "repository_url": "https://github.com/acme/widget"}
	raw, _ := json.Marshal(config)
	if _, err := e.store.ReviseProject(ctx, u.id, a.f.projectID, p.Revision, raw); err != nil {
		t.Fatal(err)
	}
	st = e.do("GET", base(findings[0])+"/issue", nil, u.o()).want(t, 200, "")
	if st.body["unavailable_reason"] != "github_token_missing" {
		t.Fatalf("no credential %s", st.raw)
	}
	writeGitHubCredential(t, state, github.Host, testGitHubToken, "octo")
	st = e.do("GET", base(findings[0])+"/issue", nil, u.o()).want(t, 200, "")
	preview, _ := st.body["preview"].(map[string]any)
	if st.body["can_create"] != true || preview == nil || !strings.HasPrefix(preview["title"].(string), "[CODEYE] ") || preview["repository"] != "acme/widget" {
		t.Fatalf("preview %s", st.raw)
	}
	e.do("POST", base(findings[0])+"/issue", map[string]any{"revision": 1, "include_code": false}, u.o()).want(t, 400, "INVALID_REQUEST") // no Idempotency-Key
	created := post(findings[0], 201, "")
	issue := created.body["issue"].(map[string]any)
	if created.body["created"] != true || issue["number"] != float64(1) || issue["repository"] != "acme/widget" || issue["created_by"] == nil {
		t.Fatalf("created %s", created.raw)
	}
	issues := fake.Issues("acme/widget")
	if len(issues) != 1 || issues[0].Author != "octo" || strings.Contains(issues[0].Body, findings[0]["fingerprint"].(string)) {
		t.Fatalf("issues %+v", issues)
	}
	var detail map[string]any
	if err := e.pool.QueryRow(ctx, "SELECT detail FROM audit_events WHERE request_id=$1 AND action=$2", created.header.Get("X-Request-ID"), postgres.AuditFindingIssueCreated).Scan(&detail); err != nil ||
		detail["issue_number"] != float64(1) || detail["repository"] != "acme/widget" || detail["fingerprint"] != findings[0]["fingerprint"] {
		t.Fatalf("audit %v %v", detail, err)
	}
	// Again (another click, another key): the same issue, nothing posted.
	if again := post(findings[0], 200, ""); again.body["existing"] != true || len(fake.Issues("acme/widget")) != 1 {
		t.Fatalf("again %s", again.raw)
	}
	if st := e.do("GET", base(findings[0])+"/issue", nil, u.o()).want(t, 200, ""); st.body["issue"].(map[string]any)["number"] != float64(1) {
		t.Fatalf("state %s", st.raw)
	}

	// GitHub's refusals, each with its reason; nothing is kept.
	fake.AddRepository("acme/widget", githubtest.Repository{IssuesOff: true})
	if r := post(findings[1], 422, "ISSUE_UNAVAILABLE"); r.body["error"].(map[string]any)["details"].(map[string]any)["reason"] != "issues_disabled" {
		t.Fatalf("issues off %s", r.raw)
	}
	fake.AddRepository("acme/widget", githubtest.Repository{ReadOnly: map[string]bool{"octo": true}})
	if r := post(findings[1], 422, "ISSUE_UNAVAILABLE"); r.body["error"].(map[string]any)["details"].(map[string]any)["reason"] != "issue_write_forbidden" {
		t.Fatalf("read only %s", r.raw)
	}

	// Another request holds the finding (or its unknown outcome is settling):
	// 409, retryable, nothing sent.
	fake.AddRepository("acme/widget", githubtest.Repository{})
	held, err := e.store.ClaimFindingIssue(ctx, u.id, a.f.projectID, postgres.IssueClaimRequest{Fingerprint: findings[2]["fingerprint"].(string), RunID: a.runID, Revision: 1,
		FindingID: findings[2]["id"].(string), Host: "github.com", Repository: "acme/widget", Key: "held", Lease: findingissue.Lease,
		Verify: findingissue.Verify(findings[2]["id"].(string), findings[2]["fingerprint"].(string))})
	if err != nil {
		t.Fatal(err)
	}
	if r := post(findings[2], 409, "ISSUE_IN_PROGRESS"); r.body["error"].(map[string]any)["retryable"] != true || len(fake.Issues("acme/widget")) != 1 {
		t.Fatalf("in progress %s", r.raw)
	}
	// The comparison the report page reads once carries each finding's
	// created issue; a claim still creating one shows none.
	issueOf := func(c resp, id string) map[string]any {
		for _, x := range c.body["findings"].([]any) {
			if f := x.(map[string]any); f["finding_id"] == id {
				issue, _ := f["issue"].(map[string]any)
				return issue
			}
		}
		t.Fatalf("comparison lacks %s", id)
		return nil
	}
	cmp := e.do("GET", "/api/v1/runs/"+a.runID+"/comparison", nil, u.o()).want(t, 200, "")
	if got := issueOf(cmp, findings[0]["id"].(string)); got == nil || got["number"] != float64(1) || !strings.HasPrefix(got["url"].(string), "https://") {
		t.Fatalf("comparison issue %s", cmp.raw)
	}
	if issueOf(cmp, findings[1]["id"].(string)) != nil || issueOf(cmp, findings[2]["id"].(string)) != nil {
		t.Fatalf("comparison shows an issue that was not created %s", cmp.raw)
	}
	_ = e.store.ReleaseFindingIssue(ctx, held.Issue.ID, true, 0)

	// A viewer reads the issue and may not make one.
	viewer := e.newUser()
	if err := e.store.SetMember(ctx, u.id, a.f.projectID, viewer.id, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	viewer = e.login(viewer.id)
	if st := e.do("GET", base(findings[2])+"/issue", nil, viewer.o()).want(t, 200, ""); st.body["unavailable_reason"] != "issue_role_required" || st.body["can_create"] != false {
		t.Fatalf("viewer %s", st.raw)
	}
	e.do("POST", base(findings[2])+"/issue", map[string]any{"revision": 1, "include_code": false}, opts{cookie: viewer.cookie, csrf: viewer.csrf, idem: domain.NewID()}).want(t, 403, "FORBIDDEN")
	// A stranger learns nothing.
	stranger := e.newUser()
	e.do("GET", base(findings[0])+"/issue", nil, stranger.o()).want(t, 404, "NOT_FOUND")
	// The credential never reaches a response or the log.
	if strings.Contains(e.logs.String(), testGitHubToken) {
		t.Fatal("the token is in the log")
	}
	// Deleting the project removes its issue links; the audit row stays.
	e.do("DELETE", "/api/v1/projects/"+a.f.projectID, nil, u.o()).want(t, 202, "")
	e.driveDeletion(t, u, a.f.projectID)
	var links, audits int
	_ = e.pool.QueryRow(ctx, "SELECT count(*) FROM finding_issues").Scan(&links)
	_ = e.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action=$1", postgres.AuditFindingIssueCreated).Scan(&audits)
	if links != 0 || audits != 1 {
		t.Fatalf("after deletion: %d issue links, %d audit rows", links, audits)
	}
}

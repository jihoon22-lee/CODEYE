package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// TC-522: the issue button of a finding says why it cannot be used when
// GitHub reports the permission missing (a classic token without a scope,
// an Issues permission the token lacks, a repository it cannot see) and
// stays when GitHub cannot tell (a fine-grained token) or cannot be
// reached, with the check's state, reason and time. A viewer's fold asks
// GitHub nothing.
func TestFindingIssuePermissionHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	fake := &permGitHub{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	e := newEnv(t)
	state := filepath.Join(t.TempDir(), "state")
	e.inst = &Instance{StateDir: state, GitHubAPI: srv.URL}
	e.start(t.TempDir())
	a := e.driveAttempt("succeeded")
	e.publishRun(a)
	u := e.login(a.f.user.id)
	ctx := context.Background()
	full := e.do("GET", "/api/v1/runs/"+a.runID+"/report?include_code=true", nil, u.o()).want(t, 200, "")
	var finding map[string]any
	for _, x := range full.body["findings"].([]any) {
		if f := x.(map[string]any); f["fingerprint"] != nil && f["fingerprint"] != "" {
			finding = f
			break
		}
	}
	if finding == nil {
		t.Fatal("no finding with an identity")
	}
	path := "/api/v1/runs/" + a.runID + "/findings/" + finding["id"].(string) + "/issue"
	prov, _, err := e.store.EnsureProvider(ctx, github.Host)
	if err != nil {
		t.Fatal(err)
	}
	moveTo := func(repo string) {
		t.Helper()
		p, err := e.store.GetProject(ctx, u.id, a.f.projectID)
		if err != nil {
			t.Fatal(err)
		}
		var config map[string]any
		_ = json.Unmarshal(p.Config, &config)
		config["source"] = map[string]any{"kind": "git", "provider_id": prov.ID, "repository_url": "https://github.com/" + repo}
		raw, _ := json.Marshal(config)
		if _, err := e.store.ReviseProject(ctx, u.id, a.f.projectID, p.Revision, raw); err != nil {
			t.Fatal(err)
		}
	}
	var raws []string
	read := func() (resp, map[string]any) {
		t.Helper()
		r := e.do("GET", path, nil, u.o()).want(t, 200, "")
		raws = append(raws, string(r.raw))
		perm, _ := r.body["github_permission"].(map[string]any)
		return r, perm
	}

	moveTo("o/r")
	writeGitHubCredential(t, state, github.Host, permClassicNone, "octo")
	r, perm := read()
	if r.body["can_create"] != false || r.body["unavailable_reason"] != "issue_write_forbidden" || r.body["preview"] != nil || perm == nil ||
		perm["capability"] != "write_issues" || perm["state"] != "missing" || perm["reason"] != "classic_scope_missing" || perm["token_kind"] != "classic" || perm["checked_at"] == nil {
		t.Fatalf("classic without scopes %s", r.raw)
	}
	writeGitHubCredential(t, state, github.Host, permClassicRepo, "octo")
	if r, perm = read(); r.body["can_create"] != true || perm["state"] != "granted" || perm["reason"] != "classic_scope" {
		t.Fatalf("classic with repo %s", r.raw)
	}
	writeGitHubCredential(t, state, github.Host, permFineGrained, "octo")
	r, perm = read()
	if r.body["can_create"] != true || r.body["preview"] == nil || perm["state"] != "unknown" || perm["reason"] != "token_permissions_not_exposed" {
		t.Fatalf("fine-grained %s", r.raw)
	}
	moveTo("o/noissues")
	if r, perm = read(); r.body["can_create"] != false || r.body["unavailable_reason"] != "issue_write_forbidden" || perm["reason"] != "github_forbidden" {
		t.Fatalf("issues refused %s", r.raw)
	}
	moveTo("o/gone")
	if r, _ = read(); r.body["unavailable_reason"] != "repository_not_found" {
		t.Fatalf("gone %s", r.raw)
	}
	moveTo("o/issuesoff")
	if r, perm = read(); r.body["can_create"] != false || r.body["unavailable_reason"] != "issues_disabled" || perm["reason"] != "issues_disabled" {
		t.Fatalf("issues off %s", r.raw)
	}
	moveTo("o/archived")
	if r, perm = read(); r.body["can_create"] != false || r.body["unavailable_reason"] != "repository_archived" || perm["reason"] != "repository_archived" {
		t.Fatalf("archived %s", r.raw)
	}
	// GitHub cannot be reached: the button stays.
	moveTo("o/closed")
	if r, perm = read(); r.body["can_create"] != true || perm["state"] != "not_checked" || perm["reason"] != "github_unavailable" {
		t.Fatalf("unreachable %s", r.raw)
	}

	// A viewer's fold checks nothing.
	viewer := e.newUser()
	if err := e.store.SetMember(ctx, u.id, a.f.projectID, viewer.id, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	moveTo("o/r")
	before, _ := fake.count()
	v := e.do("GET", path, nil, e.login(viewer.id).o()).want(t, 200, "")
	if after, _ := fake.count(); after != before || v.body["unavailable_reason"] != "issue_role_required" || v.body["github_permission"] != nil {
		t.Fatalf("viewer %d→%d %s", before, after, v.raw)
	}
	if _, writes := fake.count(); writes != 0 {
		t.Fatal("the check wrote to GitHub")
	}
	for _, raw := range append(raws, e.logs.String()) {
		if strings.Contains(raw, "permtoken") {
			t.Fatalf("token in an answer or the log: %s", raw)
		}
	}
}

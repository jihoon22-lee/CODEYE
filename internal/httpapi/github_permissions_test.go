package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// Tokens of the permission fake. Each names how GitHub treats it.
const (
	permClassicRepo  = "ghp_classicrepopermtoken000000000000"
	permClassicNone  = "ghp_classicnonepermtoken000000000000"
	permFineGrained  = "github_pat_finegrainedpermtoken00000"
	permInstallation = "ghs_installationpermtoken00000000000"
	permRefused      = "ghp_refusedpermtoken0000000000000000"
)

// permGitHub is a GitHub API for the permission checks: GET /user answers
// by token (scopes header for classic tokens, 403 for the installation
// token, 401 for the refused one); repositories are o/<name>, where the
// name picks an answer: "limited" rate-limits the pull listing, "closed"
// ends the connection, "slow" answers after a delay, "noissues" refuses
// the issue listing, "gone" is not found, "issuesoff" has Issues turned
// off, "archived" is archived and "empty" has no commits.
type permGitHub struct {
	mu        sync.Mutex
	requests  []string
	writes    int
	selection string
	covered   []string
	// accounts are more accepted tokens and how GitHub answers for them.
	accounts map[string]permAccount
	// private names repositories only one token sees (404 to others).
	private map[string]string
	// tokens are the tokens of the requests, in their order.
	tokens []string
}

type permAccount struct{ login, scopes string }

func (f *permGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.Method != http.MethodGet {
		f.writes++
	}
	selection, covered := f.selection, f.covered
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.tokens = append(f.tokens, token)
	account, known := f.accounts[token]
	private := f.private
	f.mu.Unlock()
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if token == permRefused {
		answer(http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	path := r.URL.Path
	switch {
	case path == "/user" && known:
		if account.scopes != "" {
			w.Header().Set("X-OAuth-Scopes", account.scopes)
		}
		answer(http.StatusOK, map[string]any{"login": account.login, "id": 2})
		return
	case path == "/user":
		switch token {
		case permClassicRepo:
			w.Header().Set("X-OAuth-Scopes", "repo, read:org")
		case permClassicNone:
			w.Header().Set("X-OAuth-Scopes", "read:org")
		case permInstallation:
			answer(http.StatusForbidden, map[string]string{"message": "Resource not accessible by integration"})
			return
		}
		answer(http.StatusOK, map[string]any{"login": "octo", "id": 1})
		return
	case path == "/installation/repositories":
		repos := []map[string]string{}
		for _, c := range covered {
			repos = append(repos, map[string]string{"full_name": c})
		}
		answer(http.StatusOK, map[string]any{"total_count": len(repos), "repository_selection": selection, "repositories": repos})
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 3 || parts[0] != "repos" {
		answer(http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	name := parts[2]
	only, hidden := private[name]
	switch {
	case name == "gone", hidden && only != token:
		answer(http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	case name == "closed":
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
		return
	case name == "slow" && len(parts) > 3:
		time.Sleep(1500 * time.Millisecond)
	case name == "limited" && len(parts) == 4 && parts[3] == "pulls":
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "60")
		answer(http.StatusForbidden, map[string]string{"message": "API rate limit exceeded"})
		return
	case name == "noissues" && len(parts) == 4 && parts[3] == "issues":
		answer(http.StatusForbidden, map[string]string{"message": "Resource not accessible by personal access token"})
		return
	case name == "empty" && len(parts) == 4 && parts[3] == "commits":
		answer(http.StatusConflict, map[string]string{"message": "Git Repository is empty."})
		return
	}
	switch {
	case len(parts) == 3:
		answer(http.StatusOK, map[string]any{"full_name": "o/" + name, "private": true, "archived": name == "archived", "has_issues": name != "issuesoff"})
	case len(parts) == 6 && parts[5] == "permission":
		answer(http.StatusOK, map[string]any{"permission": "write"})
	default:
		answer(http.StatusOK, []any{})
	}
}

func (f *permGitHub) count() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests), f.writes
}

func capabilityStates(t *testing.T, r resp) map[string]string {
	t.Helper()
	out := map[string]string{}
	caps, _ := r.body["capabilities"].([]any)
	if len(caps) != len(github.Capabilities) {
		t.Fatalf("capabilities %s", r.raw)
	}
	for _, c := range caps {
		m := c.(map[string]any)
		out[m["name"].(string)] = m["state"].(string) + "/" + m["reason"].(string)
	}
	return out
}

// TC-520, TC-521: the administrator's live permission check reports each
// capability with a state and reason from GitHub's own answers, with GET
// requests only: classic scopes, a fine-grained token whose write
// permissions GitHub does not expose (unknown, never granted), an
// installation token's coverage, a refused token, a rate limit, a closed
// connection and a timeout. A result is reused for a short time with its
// checked_at. The token is in no answer and no log line.
func TestGitHubPermissionsOverHTTP(t *testing.T) {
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
	ctx := context.Background()
	if _, _, err := e.store.EnsureProvider(ctx, github.Host); err != nil {
		t.Fatal(err)
	}
	admin := e.login(e.newAdminAccount("root"))
	var raws []string
	check := func(query string, status int, code string) resp {
		t.Helper()
		r := e.do("GET", "/api/v1/admin/github-credentials/permissions?"+query, nil, admin.o()).want(t, status, code)
		raws = append(raws, string(r.raw))
		return r
	}
	expect := func(r resp, kind string, want map[string]string) {
		t.Helper()
		if r.body["token_kind"] != kind {
			t.Fatalf("token kind %s", r.raw)
		}
		got := capabilityStates(t, r)
		for name, w := range want {
			if got[name] != w {
				t.Errorf("%s = %s, want %s (%s)", name, got[name], w, r.raw)
			}
		}
		for name, v := range got {
			if strings.HasPrefix(v, "granted/") && kind != github.TokenClassic && !strings.HasPrefix(name, "read_") {
				t.Errorf("a write granted without a classic scope: %s %s", name, v)
			}
		}
	}

	// No stored token: public reads are tried anonymously, writes are missing.
	r := check("host=github.com&repository=o/r", 200, "")
	expect(r, github.TokenNone, map[string]string{"write_issues": "missing/no_credential", "write_pull_request_comments": "missing/no_credential"})
	if r.body["host"] != "github.com" || r.body["repository"] != "o/r" || r.body["checked_at"] == nil || r.body["scopes"] != nil {
		t.Fatalf("view %s", r.raw)
	}

	// A classic token with repo: everything granted, with its scopes.
	writeGitHubCredential(t, state, github.Host, permClassicRepo, "octo")
	r = check("host=GitHub.com&repository=o/r", 200, "")
	expect(r, github.TokenClassic, map[string]string{"read_repository": "granted/read_request_succeeded", "read_contents": "granted/read_request_succeeded",
		"read_pull_requests": "granted/read_request_succeeded", "write_issues": "granted/classic_scope", "write_pull_request_comments": "granted/classic_scope",
		"read_collaborator_permission": "granted/read_request_succeeded"})
	if scopes, _ := r.body["scopes"].([]any); len(scopes) != 2 || scopes[0] != "read:org" || scopes[1] != "repo" || r.body["account"] != "octo" {
		t.Fatalf("scopes %s", r.raw)
	}
	// The same check again within the interval is the kept result.
	before, _ := fake.count()
	again := check("host=github.com&repository=O/R", 200, "")
	if after, _ := fake.count(); after != before || again.body["checked_at"] != r.body["checked_at"] {
		t.Fatalf("not reused: %d→%d %s", before, after, again.raw)
	}
	// Without a repository only the token is checked.
	r = check("host=github.com", 200, "")
	expect(r, github.TokenClassic, map[string]string{"read_repository": "not_checked/repository_not_given", "write_issues": "not_checked/repository_not_given"})
	if r.body["repository"] != nil {
		t.Fatalf("repository %s", r.raw)
	}

	// Repository settings decide writes; an empty repository leaves the code read unknown.
	expect(check("host=github.com&repository=o/issuesoff", 200, ""), github.TokenClassic, map[string]string{"write_issues": "missing/issues_disabled",
		"write_pull_request_comments": "granted/classic_scope"})
	expect(check("host=github.com&repository=o/archived", 200, ""), github.TokenClassic, map[string]string{"write_issues": "missing/repository_archived",
		"write_pull_request_comments": "missing/repository_archived", "read_contents": "granted/read_request_succeeded"})
	expect(check("host=github.com&repository=o/empty", 200, ""), github.TokenClassic, map[string]string{"read_contents": "unknown/repository_empty",
		"write_issues": "granted/classic_scope"})

	// A classic token without a repository scope writes nowhere.
	writeGitHubCredential(t, state, github.Host, permClassicNone, "octo")
	expect(check("host=github.com", 200, ""), github.TokenClassic, map[string]string{"write_issues": "missing/classic_scope_missing"})
	expect(check("host=github.com&repository=o/r", 200, ""), github.TokenClassic, map[string]string{"read_repository": "granted/read_request_succeeded",
		"write_issues": "missing/classic_scope_missing", "write_pull_request_comments": "missing/classic_scope_missing"})

	// A fine-grained token: reads proven, writes unknown; a refused read is missing.
	writeGitHubCredential(t, state, github.Host, permFineGrained, "octo")
	expect(check("host=github.com&repository=o/r", 200, ""), github.TokenOther, map[string]string{"read_contents": "granted/read_request_succeeded",
		"write_issues": "unknown/token_permissions_not_exposed", "write_pull_request_comments": "unknown/token_permissions_not_exposed"})
	expect(check("host=github.com&repository=o/noissues", 200, ""), github.TokenOther, map[string]string{"write_issues": "missing/github_forbidden"})
	expect(check("host=github.com&repository=o/gone", 200, ""), github.TokenOther, map[string]string{"read_repository": "missing/github_not_found"})

	// An installation token: its coverage, a repository outside it, partial permissions.
	writeGitHubCredential(t, state, github.Host, permInstallation, "octo")
	fake.mu.Lock()
	fake.selection, fake.covered = "selected", []string{"o/r", "o/noissues"}
	fake.mu.Unlock()
	r = check("host=github.com&repository=o/r", 200, "")
	expect(r, github.TokenAppInstallation, map[string]string{"read_repository": "granted/read_request_succeeded", "write_issues": "unknown/token_permissions_not_exposed",
		"read_collaborator_permission": "not_checked/account_unknown"})
	inst, _ := r.body["installation"].(map[string]any)
	if inst == nil || inst["repository_selection"] != "selected" || inst["total_count"] != float64(2) || inst["includes_repository"] != true || r.body["account"] != nil {
		t.Fatalf("installation %s", r.raw)
	}
	expect(check("host=github.com&repository=o/noissues", 200, ""), github.TokenAppInstallation, map[string]string{"write_issues": "missing/github_forbidden"})
	r = check("host=github.com&repository=o/other", 200, "")
	expect(r, github.TokenAppInstallation, map[string]string{"read_repository": "granted/read_request_succeeded", "write_issues": "missing/installation_excludes_repository",
		"write_pull_request_comments": "missing/installation_excludes_repository"})
	if inst, _ := r.body["installation"].(map[string]any); inst["includes_repository"] != false {
		t.Fatalf("excluded %s", r.raw)
	}

	// Refused token, rate limit, closed connection, timeout.
	writeGitHubCredential(t, state, github.Host, permRefused, "octo")
	expect(check("host=github.com&repository=o/r", 200, ""), github.TokenUnknown, map[string]string{"read_repository": "missing/token_refused", "write_issues": "missing/token_refused"})
	writeGitHubCredential(t, state, github.Host, permClassicRepo, "octo")
	expect(check("host=github.com&repository=o/limited", 200, ""), github.TokenClassic, map[string]string{"read_contents": "granted/read_request_succeeded",
		"read_pull_requests": "not_checked/github_rate_limited", "write_issues": "not_checked/github_rate_limited"})
	expect(check("host=github.com&repository=o/closed", 200, ""), github.TokenClassic, map[string]string{"read_repository": "not_checked/github_unavailable",
		"write_issues": "not_checked/github_unavailable"})
	// A check cut short is not kept: the next one asks GitHub again.
	before, _ = fake.count()
	check("host=github.com&repository=o/closed", 200, "")
	if after, _ := fake.count(); after == before {
		t.Fatal("a check cut short was reused")
	}
	// Owners of managed users and Enterprise Server may hold '_' and '.'.
	check("host=github.com&repository=team_a.b/r", 200, "")
	saved := permissionTimeout
	permissionTimeout = time.Second
	t.Cleanup(func() { permissionTimeout = saved })
	expect(check("host=github.com&repository=o/slow", 200, ""), github.TokenClassic, map[string]string{"read_repository": "granted/read_request_succeeded",
		"read_contents": "not_checked/github_unavailable", "write_issues": "not_checked/github_unavailable"})
	permissionTimeout = saved

	// Refusals: bad query, unknown host, non-administrator.
	check("host=github.com&repository=not-a-repository", 400, "INVALID_REQUEST")
	check("repository=o/r", 400, "INVALID_REQUEST")
	check("host=github.com&other=1", 400, "INVALID_REQUEST")
	check("host=unknown.example.test", 404, "NOT_FOUND")
	other := e.newUser()
	e.do("GET", "/api/v1/admin/github-credentials/permissions?host=github.com", nil, other.o()).want(t, 403, "FORBIDDEN")

	if _, writes := fake.count(); writes != 0 {
		t.Fatalf("the check wrote to GitHub: %v", fake.requests)
	}
	for _, raw := range append(raws, e.logs.String()) {
		for _, tok := range []string{permClassicRepo, permClassicNone, permFineGrained, permInstallation, permRefused, "permtoken"} {
			if strings.Contains(raw, tok) {
				t.Fatalf("token in an answer or the log: %s", raw)
			}
		}
	}
}

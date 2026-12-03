package httpapi

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

type credentialStates func() ([]instance.GitHubCredentialState, error)

func (f credentialStates) States() ([]instance.GitHubCredentialState, error) { return f() }

// TC-481: the administrator sees each host's credential state, reason and
// last check, and re-checks a stored token with the start's GET /user, at
// most once a minute per host. The token never appears in an answer or the
// log; a non-administrator gets 403.
func TestGitHubCredentialStatesAndRecheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	const secret = "ghp_secretcredentialvalue0123456789"
	const oddToken = "ghp_oddlogintokenvalue00000000000000"
	fake := githubtest.New(secret, "octo")
	fake.Users = map[string]string{oddToken: "octo\u001b[31m"}
	defer fake.Close()
	e := newEnv(t)
	ctx := context.Background()
	state := filepath.Join(t.TempDir(), "state")
	cfg := &instance.Config{StateDir: state, GitHosts: []string{"github.com", "git.example.test"},
		GitHub: instance.GitHub{TokenEnv: map[string]string{"github.com": "CODEYE_TEST_NOT_SET_TOKEN"}, TokenFile: map[string]string{"git.example.test": filepath.Join(state, "missing-token")}}}
	e.inst = &Instance{StateDir: state, GitHubAPI: fake.URL, GitHubCredentials: credentialStates(func() ([]instance.GitHubCredentialState, error) {
		return instance.GitHubCredentialStates(cfg), nil
	})}
	e.start(t.TempDir())
	if _, _, err := e.store.EnsureProvider(ctx, "github.com"); err != nil {
		t.Fatal(err)
	}
	admin := e.login(e.newAdminAccount("root"))
	var raws []string
	call := func(method, path string, body any, o opts, status int, code string) resp {
		t.Helper()
		r := e.do(method, path, body, o).want(t, status, code)
		raws = append(raws, string(r.raw))
		return r
	}
	item := func(r resp, host string) map[string]any {
		t.Helper()
		for _, it := range r.body["items"].([]any) {
			if m := it.(map[string]any); m["host"] == host {
				return m
			}
		}
		t.Fatalf("no %s in %s", host, r.raw)
		return nil
	}

	// Nothing stored yet: both hosts are missing, with the reason.
	r := call("GET", "/api/v1/admin/github-credentials", nil, admin.o(), 200, "")
	if r.body["managed"] != true || r.body["check_interval_seconds"] != float64(60) {
		t.Fatalf("list %s", r.raw)
	}
	if gh := item(r, "github.com"); gh["state"] != "missing" || gh["reason"] != "not_stored_yet" || gh["kind"] != "github" || gh["can_check"] != false || gh["last_check"] != nil {
		t.Fatalf("github.com %v", gh)
	}
	if ghes := item(r, "git.example.test"); ghes["state"] != "missing" || ghes["reason"] != "token_file_missing" || ghes["token_file"] != "token_file_missing" || ghes["kind"] != nil {
		t.Fatalf("ghes %v", ghes)
	}
	call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, admin.o(), 409, "CONFLICT")
	// A valid check left from a token no longer stored is not shown as valid.
	if err := e.store.RecordGitHubCheck(ctx, postgres.OperatorPrincipal(), "github.com", "valid", "octo"); err != nil {
		t.Fatal(err)
	}
	r = call("GET", "/api/v1/admin/github-credentials", nil, admin.o(), 200, "")
	if gh := item(r, "github.com"); gh["state"] != "missing" || gh["account"] != nil || gh["last_check"] != nil {
		t.Fatalf("stale valid check shown %v", gh)
	}

	// The start stored and checked a token.
	writeGitHubCredential(t, state, github.Host, secret, "octo")
	if err := e.store.RecordGitHubCheck(ctx, postgres.OperatorPrincipal(), "github.com", "valid", "octo"); err != nil {
		t.Fatal(err)
	}
	r = call("GET", "/api/v1/admin/github-credentials", nil, admin.o(), 200, "")
	gh := item(r, "github.com")
	check, _ := gh["last_check"].(map[string]any)
	if gh["state"] != "configured" || gh["reason"] != nil || gh["account"] != "octo" || gh["can_check"] != true || check == nil || check["checked_by"] != "start" ||
		check["result"] != "valid" || check["checked_by_user_id"] != nil || gh["check_available_at"] == nil {
		t.Fatalf("after start %v", gh)
	}
	// The start's check counts against the interval.
	limited := call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, admin.o(), 429, "RATE_LIMITED")
	if limited.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	rewind := func() {
		t.Helper()
		if _, err := e.pool.Exec(ctx, "UPDATE github_credential_checks SET attempted_at=attempted_at-interval '2 minutes'"); err != nil {
			t.Fatal(err)
		}
	}
	rewind()
	before := len(fake.Requests())
	r = call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "GitHub.com"}, admin.o(), 200, "")
	check, _ = r.body["last_check"].(map[string]any)
	if r.body["account"] != "octo" || check["checked_by"] != "administrator" || check["checked_by_user_id"] != admin.id || check["checked_by_username"] != "root" || check["result"] != "valid" {
		t.Fatalf("re-check %s", r.raw)
	}
	reqs := fake.Requests()[before:]
	if len(reqs) != 1 || reqs[0].Method != "GET" || reqs[0].Path != "/user" || !reqs[0].Authorized {
		t.Fatalf("GitHub requests %+v", reqs)
	}
	// A token GitHub refuses is reported as refused; the stored file is not touched.
	writeGitHubCredential(t, state, github.Host, "ghp_anotherrevokedtokenvalue0000", "octo")
	rewind()
	r = call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, admin.o(), 200, "")
	if check, _ = r.body["last_check"].(map[string]any); check["result"] != "token_refused" || r.body["account"] != nil || r.body["state"] != "configured" {
		t.Fatalf("refused %s", r.raw)
	}
	if creds, err := github.ReadPlatformCredentials(github.PlatformCredentialFile(state)); err != nil || creds[github.Host].Token != "ghp_anotherrevokedtokenvalue0000" {
		t.Fatalf("credential file changed: %v", err)
	}
	// A login that is not an account login is not stored or shown; the
	// request still answers with a structured result.
	writeGitHubCredential(t, state, github.Host, oddToken, "octo")
	rewind()
	r = call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, admin.o(), 200, "")
	if check, _ = r.body["last_check"].(map[string]any); check["result"] != github.KindInvalid || r.body["account"] != nil {
		t.Fatalf("odd login %s", r.raw)
	}
	// Without the CSRF token nothing is checked and the interval is not used.
	writeGitHubCredential(t, state, github.Host, secret, "octo")
	rewind()
	before = len(fake.Requests())
	call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, opts{cookie: admin.cookie}, 403, "CSRF_REJECTED")
	if len(fake.Requests()) != before {
		t.Fatal("a request without the CSRF token reached GitHub")
	}
	// Two re-checks at once: one is checked, the other is told to wait.
	statuses := make(chan resp, 2)
	for range 2 {
		go func() {
			req, _ := http.NewRequest("POST", e.hs.URL+"/api/v1/admin/github-credentials/check", strings.NewReader(`{"host":"github.com"}`))
			req.Host = e.host
			req.Header.Set("Origin", "http://"+e.host)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(csrfHeader, admin.csrf)
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin.cookie})
			res, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				statuses <- resp{}
				return
			}
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			statuses <- resp{status: res.StatusCode, header: res.Header, raw: raw}
		}()
	}
	got := map[int]resp{}
	for range 2 {
		r := <-statuses
		got[r.status] = r
		raws = append(raws, string(r.raw))
	}
	if _, ok := got[200]; !ok || got[429].header.Get("Retry-After") == "" || !strings.Contains(string(got[429].raw), "RATE_LIMITED") {
		t.Fatalf("simultaneous re-checks %v", got)
	}

	var audits int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='github.credential_checked' AND actor_user_id=$1", admin.id).Scan(&audits); err != nil || audits != 4 {
		t.Fatalf("audit rows %d %v", audits, err)
	}
	var auditText string
	if err := e.pool.QueryRow(ctx, "SELECT coalesce(string_agg(detail::text,' '),'') FROM audit_events").Scan(&auditText); err != nil {
		t.Fatal(err)
	}
	raws = append(raws, auditText)

	// Refusals: unknown host, bad body, non-administrator.
	call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "unknown.example.test"}, admin.o(), 404, "NOT_FOUND")
	call("POST", "/api/v1/admin/github-credentials/check", map[string]any{"host": 7}, admin.o(), 400, "INVALID_REQUEST")
	other := e.newUser()
	call("GET", "/api/v1/admin/github-credentials", nil, other.o(), 403, "FORBIDDEN")
	call("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, other.o(), 403, "FORBIDDEN")

	for _, raw := range append(raws, e.logs.String()) {
		if strings.Contains(raw, "secretcredential") || strings.Contains(raw, "anotherrevoked") || strings.Contains(raw, "oddlogintoken") {
			t.Fatalf("token in an answer or the log: %s", raw)
		}
	}
}

// TC-481: a controller started by hand (no managed installation) says so
// and refuses a re-check.
func TestGitHubCredentialsUnmanaged(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("root"))
	r := e.do("GET", "/api/v1/admin/github-credentials", nil, admin.o()).want(t, 200, "")
	if r.body["managed"] != false || len(r.body["items"].([]any)) != 0 {
		t.Fatalf("unmanaged %s", r.raw)
	}
	e.do("POST", "/api/v1/admin/github-credentials/check", map[string]string{"host": "github.com"}, admin.o()).want(t, 409, "CONFLICT")
}

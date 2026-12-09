package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// TC-1060, TC-1061: an administrator saves a platform token in the web. The
// host must be one of the configured git_hosts; GET /user answers for the
// token before anything is stored (a refused token and an unreachable host
// store nothing); the stored entry is marked as saved by an administrator;
// the removal takes only such an entry; both are audited and limited like the
// re-check; and the token appears in no answer, log line or audit row.
func TestAdministratorSavesAndRemovesGitHubToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	token := "gh" + "p_" + strings.Repeat("a", 36)
	refused := "gh" + "p_" + strings.Repeat("b", 36)
	fake := githubtest.New("gh"+"p_"+strings.Repeat("c", 36), "platform-owner")
	fake.Users = map[string]string{token: "octo"}
	defer fake.Close()
	e := newEnv(t)
	ctx := context.Background()
	state := filepath.Join(t.TempDir(), "state")
	cfg := &instance.Config{StateDir: state, GitHosts: []string{"github.com", "git.example.test"}}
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
	rewind := func() {
		t.Helper()
		if _, err := e.pool.Exec(ctx, "UPDATE github_credential_checks SET attempted_at=attempted_at-interval '2 minutes'"); err != nil {
			t.Fatal(err)
		}
	}
	const put, remove = "/api/v1/admin/github-credentials/token", "/api/v1/admin/github-credentials/token/remove"
	stored := func() github.PlatformCredentials {
		t.Helper()
		creds, err := github.ReadPlatformCredentials(github.PlatformCredentialFile(state))
		if err != nil {
			t.Fatal(err)
		}
		return creds
	}

	// A host that is listed but has no token yet offers the save.
	r := call("GET", "/api/v1/admin/github-credentials", nil, admin.o(), 200, "")
	var gh map[string]any
	for _, it := range r.body["items"].([]any) {
		if m := it.(map[string]any); m["host"] == "github.com" {
			gh = m
		}
	}
	if gh == nil || gh["state"] != "missing" || gh["reason"] != "no_token_source" || gh["can_save"] != true || gh["can_remove"] != false || gh["config_source"] != nil {
		t.Fatalf("before %v", gh)
	}

	// A token GitHub refuses, a host that is not configured, a bad body, a
	// non-administrator and a missing CSRF token store nothing.
	call("PUT", put, map[string]string{"host": "github.com", "token": refused}, admin.o(), 422, "GITHUB_TOKEN_REFUSED")
	if len(stored()) != 0 {
		t.Fatal("a refused token was stored")
	}
	rewind()
	call("PUT", put, map[string]string{"host": "other.example.test", "token": token}, admin.o(), 404, "NOT_FOUND")
	call("PUT", put, map[string]any{"host": "github.com", "token": "short"}, admin.o(), 400, "INVALID_REQUEST")
	call("PUT", put, map[string]any{"host": "github.com", "token": token, "extra": 1}, admin.o(), 400, "INVALID_REQUEST")
	other := e.newUser()
	call("PUT", put, map[string]string{"host": "github.com", "token": token}, other.o(), 403, "FORBIDDEN")
	call("PUT", put, map[string]string{"host": "github.com", "token": token}, opts{cookie: admin.cookie}, 403, "CSRF_REJECTED")
	call("POST", remove, map[string]string{"host": "github.com"}, other.o(), 403, "FORBIDDEN")
	// git.example.test is configured but has no registered provider: the token cannot be checked.
	call("PUT", put, map[string]string{"host": "git.example.test", "token": token}, admin.o(), 502, "GITHUB_UNAVAILABLE")
	if len(stored()) != 0 {
		t.Fatal("an unchecked token was stored")
	}

	// GitHub cannot be reached: nothing is stored.
	fake.FailPrefix, fake.FailStatus, fake.FailBody = "/user", http.StatusServiceUnavailable, "down"
	rewind()
	call("PUT", put, map[string]string{"host": "github.com", "token": token}, admin.o(), 502, "GITHUB_UNAVAILABLE")
	if len(stored()) != 0 {
		t.Fatal("a token that GitHub could not check was stored")
	}
	fake.FailPrefix = ""

	// A valid token is stored, marked as saved by an administrator.
	rewind()
	before := len(fake.Requests())
	r = call("PUT", put, map[string]string{"host": "GitHub.com", "token": " " + token + " "}, admin.o(), 200, "")
	check, _ := r.body["last_check"].(map[string]any)
	if r.body["source"] != "administrator" || r.body["state"] != "configured" || r.body["account"] != "octo" || r.body["can_remove"] != true ||
		r.body["can_check"] != true || check["result"] != "valid" || check["checked_by"] != "administrator" || check["checked_by_user_id"] != admin.id {
		t.Fatalf("saved %s", r.raw)
	}
	reqs := fake.Requests()[before:]
	if len(reqs) != 1 || reqs[0].Method != "GET" || reqs[0].Path != "/user" || !reqs[0].Authorized {
		t.Fatalf("GitHub requests %+v", reqs)
	}
	creds := stored()
	if c := creds["github.com"]; len(creds) != 1 || c.Token != token || c.Source != github.SourceAdministrator || c.Login != "octo" || c.Host != "github.com" {
		t.Fatalf("stored %+v", creds)
	}
	if info, err := os.Stat(github.PlatformCredentialFile(state)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credential file mode %v %v", info, err)
	}
	// The controller reads it for the next call without a restart.
	client, login := (&Instance{StateDir: state, GitHubAPI: fake.URL}).platform().Client("github.com", "")
	if client == nil || client.Token != token || login != "octo" {
		t.Fatalf("the platform client does not use the saved token: %v %q", client, login)
	}

	// The save counts against the interval, as a re-check does.
	limited := call("PUT", put, map[string]string{"host": "github.com", "token": token}, admin.o(), 429, "RATE_LIMITED")
	if limited.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}

	// The list shows where the token came from; a configured source is named as the one that replaces it.
	cfg.GitHub.TokenEnv = map[string]string{"github.com": "CODEYE_TEST_NOT_SET_TOKEN"}
	r = call("GET", "/api/v1/admin/github-credentials", nil, admin.o(), 200, "")
	for _, it := range r.body["items"].([]any) {
		if m := it.(map[string]any); m["host"] == "github.com" && (m["source"] != "administrator" || m["config_source"] != "env CODEYE_TEST_NOT_SET_TOKEN" || m["can_remove"] != true) {
			t.Fatalf("source %v", m)
		}
	}
	cfg.GitHub.TokenEnv = nil

	// A token of the configuration is not removed here.
	writeGitHubCredential(t, state, "github.com", token, "octo")
	call("POST", remove, map[string]string{"host": "github.com"}, admin.o(), 409, "CONFLICT")
	if stored()["github.com"].Token != token {
		t.Fatal("a configured token was removed")
	}
	call("POST", remove, map[string]string{"host": "unknown.example.test"}, admin.o(), 404, "NOT_FOUND")
	call("POST", remove, map[string]any{"host": 7}, admin.o(), 400, "INVALID_REQUEST")

	// The administrator's token is removed.
	rewind()
	call("PUT", put, map[string]string{"host": "github.com", "token": token}, admin.o(), 200, "")
	r = call("POST", remove, map[string]string{"host": "github.com"}, admin.o(), 200, "")
	if r.body["can_remove"] != false || r.body["state"] != "missing" || r.body["account"] != nil || len(stored()) != 0 {
		t.Fatalf("removed %s", r.raw)
	}

	// Audit rows name the host and the account, never the token.
	var sets, removes int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE action='account.github_token_set'), count(*) FILTER (WHERE action='account.github_token_removed') FROM audit_events WHERE actor_user_id=$1", admin.id).Scan(&sets, &removes); err != nil || sets != 2 || removes != 1 {
		t.Fatalf("audit rows set=%d removed=%d %v", sets, removes, err)
	}
	var auditText string
	if err := e.pool.QueryRow(ctx, "SELECT coalesce(string_agg(detail::text||' '||coalesce(target_id,'')||' '||action,' '),'') FROM audit_events").Scan(&auditText); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(auditText, "octo") {
		t.Fatalf("audit detail lacks the account: %s", auditText)
	}
	raws = append(raws, auditText, e.logs.String())
	for _, raw := range raws {
		for _, secret := range []string{token, refused, strings.Repeat("a", 36), strings.Repeat("b", 36)} {
			if strings.Contains(raw, secret) {
				t.Fatalf("token in an answer, the log or an audit row: %.200s", raw)
			}
		}
	}
	// The file is the only place the token was written: nothing else under the state directory holds it.
	err := filepath.WalkDir(state, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if raw, _ := os.ReadFile(path); strings.Contains(string(raw), token) {
			t.Errorf("token in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TC-1060: a controller started by hand (no managed installation) refuses to
// save or remove a token.
func TestGitHubTokenUnmanaged(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("root"))
	token := "gh" + "p_" + strings.Repeat("a", 36)
	e.do("PUT", "/api/v1/admin/github-credentials/token", map[string]string{"host": "github.com", "token": token}, admin.o()).want(t, 409, "CONFLICT")
	e.do("POST", "/api/v1/admin/github-credentials/token/remove", map[string]string{"host": "github.com"}, admin.o()).want(t, 409, "CONFLICT")
}

// TC-1060: a first save whose audit row cannot be written is undone
// completely: no credential file is left behind (not even an empty one),
// and nothing of the token reaches the answer or the log.
func TestAdministratorTokenSaveWithoutAuditRowLeavesNoFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	token := "gh" + "p_" + strings.Repeat("a", 36)
	fake := githubtest.New("gh"+"p_"+strings.Repeat("c", 36), "platform-owner")
	fake.Users = map[string]string{token: "octo"}
	defer fake.Close()
	e := newEnv(t)
	ctx := context.Background()
	state := filepath.Join(t.TempDir(), "state")
	cfg := &instance.Config{StateDir: state, GitHosts: []string{"github.com"}}
	e.inst = &Instance{StateDir: state, GitHubAPI: fake.URL, GitHubCredentials: credentialStates(func() ([]instance.GitHubCredentialState, error) {
		return instance.GitHubCredentialStates(cfg), nil
	})}
	e.start(t.TempDir())
	if _, _, err := e.store.EnsureProvider(ctx, "github.com"); err != nil {
		t.Fatal(err)
	}
	admin := e.login(e.newAdminAccount("root"))
	schema := pgx.Identifier{e.schema}.Sanitize()
	for _, q := range []string{
		"CREATE FUNCTION " + schema + ".refuse_token_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit refused'; END $$",
		"CREATE TRIGGER refuse_token_audit BEFORE INSERT ON " + schema + ".audit_events FOR EACH ROW WHEN (NEW.action = 'account.github_token_set') EXECUTE FUNCTION " + schema + ".refuse_token_audit()",
	} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	r := e.do("PUT", "/api/v1/admin/github-credentials/token", map[string]string{"host": "github.com", "token": token}, admin.o())
	if r.status < 500 {
		t.Fatalf("save without its audit row answered %d %s", r.status, r.raw)
	}
	if _, err := os.Stat(github.PlatformCredentialFile(state)); !os.IsNotExist(err) {
		t.Fatalf("the undone first save left a file: %v", err)
	}
	for _, raw := range []string{string(r.raw), e.logs.String()} {
		if strings.Contains(raw, token) {
			t.Fatal("the token is in the answer or the log")
		}
	}
}

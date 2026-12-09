package httpapi

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Tokens are put together from parts: the repository is public and its
// scanners look for whole token shapes.
func personalTestToken(fill string) string {
	return "gh" + "p_" + strings.Repeat(fill, 36)
}

// personalWorld is a service with github.com in git_hosts, a platform token
// (account platform-bot) and a fake GitHub where acme/widget is private to
// alice, the account of the owner's personal token.
type personalWorld struct {
	e                   *env
	fake                *githubtest.Server
	state               string
	provider            string
	platform, personal  string
	owner, member, root user
	raws                []string
}

func newPersonalWorld(t *testing.T) *personalWorld {
	t.Helper()
	w := &personalWorld{e: newEnv(t), platform: personalTestToken("q"), personal: personalTestToken("u")}
	w.fake = githubtest.New(w.platform, "platform-bot")
	t.Cleanup(w.fake.Close)
	w.fake.Users = map[string]string{w.personal: "alice"}
	w.fake.Private = map[string]string{"acme/widget": "alice"}
	w.fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: strings.Repeat("a", 40),
		HeadRef: "fix", HeadSHA: strings.Repeat("b", 40), HeadRepo: "acme/widget", Files: []githubtest.File{{Filename: "a.go", Status: "modified", Patch: patch("@@ -1 +1 @@\n-a\n+b")}}})
	w.state = filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(filepath.Join(w.state, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.state, "run", InstanceSetupFile), []byte(`{"schema_version":"0.1","model":null,"git":true,"git_hosts":["github.com"],"offline":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeGitHubCredential(t, w.state, github.Host, w.platform, "platform-bot")
	cfg := &instance.Config{StateDir: w.state, GitHosts: []string{"github.com"}, GitHub: instance.GitHub{TokenEnv: map[string]string{"github.com": "CODEYE_TEST_NOT_SET_TOKEN"}}}
	w.e.inst = &Instance{StateDir: w.state, GitHubAPI: w.fake.URL, GitHubCredentials: credentialStates(func() ([]instance.GitHubCredentialState, error) {
		return instance.GitHubCredentialStates(cfg), nil
	})}
	w.e.start(t.TempDir())
	prov, _, err := w.e.store.EnsureProvider(context.Background(), github.Host)
	if err != nil {
		t.Fatal(err)
	}
	w.provider = prov.ID
	w.owner, w.member = w.e.newUser(), w.e.newUser()
	w.root = w.e.login(w.e.newAdminAccount("root"))
	return w
}

func (w *personalWorld) call(method, path string, body any, u user, status int, code string) resp {
	w.e.t.Helper()
	o := u.o()
	if method == "POST" && strings.HasSuffix(path, "/runs") {
		o.idem = domain.NewID()
	}
	r := w.e.do(method, path, body, o).want(w.e.t, status, code)
	w.raws = append(w.raws, string(r.raw))
	return r
}

func (w *personalWorld) item(u user) map[string]any {
	w.e.t.Helper()
	r := w.call("GET", "/api/v1/account/git-credentials", nil, u, 200, "")
	for _, it := range r.body["items"].([]any) {
		if m := it.(map[string]any); m["host"] == github.Host {
			return m
		}
	}
	w.e.t.Fatalf("no github.com in %s", r.raw)
	return nil
}

func (w *personalWorld) project(u user) string {
	w.e.t.Helper()
	return w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": w.provider, "repository_url": "https://github.com/acme/widget"}}, u, 201, "").body["id"].(string)
}

func (w *personalWorld) prRun(u user, project string, status int, code string) resp {
	w.e.t.Helper()
	return w.call("POST", "/api/v1/projects/"+project+"/runs", map[string]any{"profile": "deep-review", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}, "pull_request": map[string]any{"number": 7}}, u, status, code)
}

// logins are the accounts of the fake GitHub's requests since n.
func (w *personalWorld) logins(n int) map[string]int {
	out := map[string]int{}
	for _, r := range w.fake.Requests()[n:] {
		out[r.Login]++
	}
	return out
}

func (w *personalWorld) rewind() {
	w.e.t.Helper()
	if _, err := w.e.pool.Exec(context.Background(), "UPDATE user_git_credential_attempts SET attempted_at=attempted_at-interval '2 minutes'"); err != nil {
		w.e.t.Fatal(err)
	}
}

// TC-1000, TC-1001: a user saves a personal token for a configured
// host only after GET /user answers for an account; a refused token, an
// unreachable API and a host outside git_hosts save nothing. The answer
// shows state, login and kind, never the token; the file is private; a
// re-check is rate limited; removal deletes the file entry and the row.
// Users see only their own entries, an administrator a per-host count, and
// an administrator may remove another account's token without reading it.
// A file left by the removed per-user tokens is replaced, not read.
func TestPersonalGitCredentialsOverHTTP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	w := newPersonalWorld(t)
	e, ctx := w.e, context.Background()
	file := github.UserCredentialFile(github.UserCredentialDir(w.state), w.owner.id)

	if it := w.item(w.owner); it["state"] != "none" || it["can_save"] != true || it["login"] != nil || it["personal_fetch_available"] != false {
		t.Fatalf("nothing saved %v", it)
	}
	// A refused token: nothing stored, nothing written.
	refused := personalTestToken("r")
	w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": refused}, w.owner, 422, "GITHUB_TOKEN_REFUSED")
	// A second save inside the minute is refused before GitHub is asked,
	// though the first left no token row.
	asked := len(w.fake.Requests())
	again := w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": personalTestToken("s")}, w.owner, 429, "RATE_LIMITED")
	if again.header.Get("Retry-After") == "" || len(w.fake.Requests()) != asked {
		t.Fatalf("second save inside the interval reached GitHub or had no Retry-After: %d requests", len(w.fake.Requests())-asked)
	}
	if it := w.item(w.owner); it["state"] != "none" || it["check_available_at"] == nil {
		t.Fatalf("the list does not say when a save is allowed again %v", it)
	}
	w.rewind()
	// The API cannot be reached: nothing stored either.
	w.fake.FailPrefix, w.fake.FailStatus = "/user", 502
	w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": w.personal}, w.owner, 502, "GITHUB_UNAVAILABLE")
	w.fake.FailPrefix = ""
	w.rewind()
	// A host that is not one of git_hosts, and bad bodies.
	w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "git.example.test", "token": w.personal}, w.owner, 404, "NOT_FOUND")
	w.call("PUT", "/api/v1/account/git-credentials", map[string]any{"host": "github.com"}, w.owner, 400, "INVALID_REQUEST")
	w.call("PUT", "/api/v1/account/git-credentials", map[string]any{"host": "github.com", "token": "a\nb"}, w.owner, 400, "INVALID_REQUEST")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("a file after refusals: %v", err)
	}
	var rows int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM user_git_credentials").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("rows after refusals %d %v", rows, err)
	}
	// Without the CSRF token nothing reaches GitHub.
	before := len(w.fake.Requests())
	e.do("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": w.personal}, opts{cookie: w.owner.cookie}).want(t, 403, "CSRF_REJECTED")
	if len(w.fake.Requests()) != before {
		t.Fatal("a request without the CSRF token reached GitHub")
	}

	// A file the removed per-user tokens left is replaced on save.
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy, _ := json.Marshal(github.Credential{SchemaVersion: github.CredentialSchema, Host: github.Host, Token: personalTestToken("l"), Source: "web"})
	if err := os.WriteFile(file, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	r := w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "GitHub.com", "token": " " + w.personal + " "}, w.owner, 200, "")
	if r.body["state"] != "valid" || r.body["login"] != "alice" || r.body["token_kind"] != "classic" || r.body["check_available_at"] == nil ||
		r.body["last_check"].(map[string]any)["result"] != "valid" {
		t.Fatalf("saved %s", r.raw)
	}
	if reqs := w.fake.Requests()[before:]; len(reqs) != 1 || reqs[0].Path != "/user" || reqs[0].Login != "alice" {
		t.Fatalf("save probe %+v", reqs)
	}
	creds, err := github.ReadUserCredentials(file)
	if err != nil || len(creds) != 1 || creds[github.Host].Token != w.personal || creds[github.Host].Source != github.SourcePersonal || creds[github.Host].Login != "alice" {
		t.Fatalf("file %v %v", creds, err)
	}
	for path, mode := range map[string]fs.FileMode{file: 0o600, filepath.Dir(file): 0o700} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != mode {
			t.Fatalf("%s mode %v %v", path, st.Mode(), err)
		}
	}
	// A re-check waits for the interval, then asks GET /user again.
	limited := w.call("POST", "/api/v1/account/git-credentials/check", map[string]string{"host": "github.com"}, w.owner, 429, "RATE_LIMITED")
	if limited.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	w.rewind()
	if r := w.call("POST", "/api/v1/account/git-credentials/check", map[string]string{"host": "github.com"}, w.owner, 200, ""); r.body["state"] != "valid" {
		t.Fatalf("re-check %s", r.raw)
	}
	w.call("POST", "/api/v1/account/git-credentials/check", map[string]string{"host": "github.com"}, w.member, 404, "NOT_FOUND")

	// Only one's own entries; the administrator sees a count.
	if it := w.item(w.member); it["state"] != "none" || it["login"] != nil {
		t.Fatalf("another user's view %v", it)
	}
	w.call("GET", "/api/v1/admin/github-credentials", nil, w.member, 403, "FORBIDDEN")
	adm := w.call("GET", "/api/v1/admin/github-credentials", nil, w.root, 200, "")
	found := false
	for _, it := range adm.body["items"].([]any) {
		if m := it.(map[string]any); m["host"] == github.Host {
			found = m["personal_tokens"] == float64(1)
		}
	}
	if !found || strings.Contains(string(adm.raw), "alice") {
		t.Fatalf("administrator view %s", adm.raw)
	}

	// The token cannot be read back: the file gone, the entry shows unavailable.
	if err := os.Rename(file, file+".away"); err != nil {
		t.Fatal(err)
	}
	if it := w.item(w.owner); it["state"] != "unavailable" {
		t.Fatalf("restored without the file %v", it)
	}
	w.rewind()
	w.call("POST", "/api/v1/account/git-credentials/check", map[string]string{"host": "github.com"}, w.owner, 409, "GIT_PERSONAL_TOKEN_UNAVAILABLE")
	if err := os.Rename(file+".away", file); err != nil {
		t.Fatal(err)
	}

	// Removal by the user: the row and the file entry go.
	if r := w.call("POST", "/api/v1/account/git-credentials/remove", map[string]string{"host": "github.com"}, w.owner, 200, ""); r.body["state"] != "none" {
		t.Fatalf("removed %s", r.raw)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file after removal: %v", err)
	}
	w.call("POST", "/api/v1/account/git-credentials/remove", map[string]string{"host": "github.com"}, w.owner, 404, "NOT_FOUND")

	// Removal by an administrator; a non-administrator is refused.
	w.rewind()
	w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": w.personal}, w.owner, 200, "")
	w.call("POST", "/api/v1/admin/users/"+w.owner.id+"/git-credentials/remove", map[string]string{"host": "github.com"}, w.member, 403, "FORBIDDEN")
	if r := w.call("POST", "/api/v1/admin/users/"+w.owner.id+"/git-credentials/remove", map[string]string{"host": "github.com"}, w.root, 200, ""); r.body["removed"] != true || strings.Contains(string(r.raw), "alice") {
		t.Fatalf("administrator removal %s", r.raw)
	}
	if it := w.item(w.owner); it["state"] != "none" {
		t.Fatalf("after administrator removal %v", it)
	}
	var audits map[string]int = map[string]int{}
	rs, err := e.pool.Query(ctx, "SELECT action, count(*) FROM audit_events WHERE action LIKE 'account.git_credential_%' GROUP BY action")
	if err != nil {
		t.Fatal(err)
	}
	for rs.Next() {
		var a string
		var n int
		if err := rs.Scan(&a, &n); err != nil {
			t.Fatal(err)
		}
		audits[a] = n
	}
	rs.Close()
	if audits["account.git_credential_saved"] != 2 || audits["account.git_credential_checked"] != 1 || audits["account.git_credential_removed"] != 2 {
		t.Fatalf("audit rows %v", audits)
	}
	// Administrators read audit rows: they name the host, never the login.
	var withLogin, withHost int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FILTER (WHERE detail ? 'login'),count(*) FILTER (WHERE detail->>'host'='github.com') FROM audit_events WHERE action LIKE 'account.git_credential_%'").Scan(&withLogin, &withHost); err != nil || withLogin != 0 || withHost != 5 {
		t.Fatalf("audit details: %d with login, %d with host, %v", withLogin, withHost, err)
	}
	if a := w.call("GET", "/api/v1/audit", nil, w.root, 200, ""); strings.Contains(string(a.raw), "alice") || !strings.Contains(string(a.raw), "account.git_credential_saved") {
		t.Fatalf("audit list %s", a.raw)
	}

	// The flag says whether the service's agent can fetch with a personal
	// token: only a marked node with a fresh heartbeat reporting the token
	// directory makes it true.
	node := e.enrollNode()
	caps := []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.ControllerSourcesCapability, nodeproto.UserGitCredentialsCapability}
	e.node("POST", "/api/v1/nodes/"+node.NodeID+"/heartbeat", heartbeatBody([]string{domain.NewID()}, caps), nreq{secret: node.NodeSecret}).want(t, 200, "")
	if v := w.call("GET", "/api/v1/account/git-credentials", nil, w.owner, 200, ""); v.body["personal_fetch_available"] != false {
		t.Fatalf("an unmarked node made personal fetches available %s", v.raw)
	}
	if err := e.store.MarkServiceAgent(ctx, node.NodeID); err != nil {
		t.Fatal(err)
	}
	if v := w.call("GET", "/api/v1/account/git-credentials", nil, w.owner, 200, ""); v.body["personal_fetch_available"] != true {
		t.Fatalf("the marked agent is not reported %s", v.raw)
	}

	// A host taken out of git_hosts while a token is still stored: removal
	// succeeds and answers an entry without a token, not 404.
	w.rewind()
	if r := w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": w.personal}, w.owner, 200, ""); r.body["personal_fetch_available"] != true {
		t.Fatalf("save answer without the flag %s", r.raw)
	}
	if err := os.WriteFile(filepath.Join(w.state, "run", InstanceSetupFile), []byte(`{"schema_version":"0.1","model":null,"git":true,"git_hosts":[],"offline":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if it := w.item(w.owner); it["state"] != "valid" || it["can_save"] != false {
		t.Fatalf("a stored token of a host outside git_hosts %v", it)
	}
	if r := w.call("POST", "/api/v1/account/git-credentials/remove", map[string]string{"host": "github.com"}, w.owner, 200, ""); r.body["state"] != "none" || r.body["host"] != "github.com" || r.body["can_save"] != false {
		t.Fatalf("removal of a host outside git_hosts %s", r.raw)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file after removal: %v", err)
	}
	w.scan(t, w.personal, refused)
}

// TC-1005, TC-1006, TC-1007, TC-1008, TC-1009, TC-1011: a member's pull-request run on the
// owner's project reads GitHub with the owner's personal token (the fake
// sees only the owner's account), and the controller's own agent gets a job
// naming the owner, not the token. A member registering the same URL gets
// a project of their own, which reads with the platform token. A token
// GitHub refuses fails the request with its own code, without asking with
// the platform token, and marks the token rejected; a disabled owner's
// token is not used. Removal is the way back to the platform token.
func TestPersonalGitTokenReadsTheOwnersProjects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	w := newPersonalWorld(t)
	e, ctx := w.e, context.Background()
	p := w.project(w.owner)
	if err := e.store.SetMember(ctx, w.owner.id, p, w.member.id, domain.RoleRunner); err != nil {
		t.Fatal(err)
	}
	// Without a personal token the platform reads, and cannot see the repository.
	n := len(w.fake.Requests())
	w.prRun(w.member, p, 422, "PULL_REQUEST_NOT_FOUND")
	if l := w.logins(n); l["alice"] != 0 || l["platform-bot"] == 0 {
		t.Fatalf("platform pin %v", l)
	}
	if v := w.call("GET", "/api/v1/projects/"+p, nil, w.member, 200, ""); v.body["owner_personal_token"] != false {
		t.Fatalf("project before %s", v.raw)
	}

	w.call("PUT", "/api/v1/account/git-credentials", map[string]string{"host": "github.com", "token": w.personal}, w.owner, 200, "")
	v := w.call("GET", "/api/v1/projects/"+p, nil, w.member, 200, "")
	if v.body["owner_personal_token"] != true || strings.Contains(string(v.raw), "alice") {
		t.Fatalf("project view %s", v.raw)
	}
	n = len(w.fake.Requests())
	run := w.prRun(w.member, p, 202, "")
	if l := w.logins(n); l["alice"] == 0 || len(l) != 1 {
		t.Fatalf("member's pin did not use only the owner's token %v", l)
	}
	runID := run.body["id"].(string)

	// The member's own project for the same URL reads with the platform
	// token; asking to open an existing project opens only one the member
	// owns, never the owner's.
	mine := w.project(w.member)
	if mine == p {
		t.Fatal("a member registered into the owner's project")
	}
	again := w.call("POST", "/api/v1/projects", map[string]any{"open_existing": true,
		"source": map[string]any{"kind": "git", "provider_id": w.provider, "repository_url": "https://github.com/acme/widget"}}, w.member, 200, "")
	if again.body["id"] != mine || again.body["owner_personal_token"] != false {
		t.Fatalf("open_existing %s", again.raw)
	}
	n = len(w.fake.Requests())
	w.prRun(w.member, mine, 422, "PULL_REQUEST_NOT_FOUND")
	if l := w.logins(n); l["alice"] != 0 {
		t.Fatalf("the owner's token read the member's project %v", l)
	}

	// The service's agent claims the run: the job names the owner, never the token.
	node := e.enrollNode()
	worker := domain.NewID()
	caps := []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.ControllerSourcesCapability, nodeproto.UserGitCredentialsCapability}
	e.node("POST", "/api/v1/nodes/"+node.NodeID+"/heartbeat", heartbeatBody([]string{worker}, caps), nreq{secret: node.NodeSecret}).want(t, 200, "")
	// Reporting the capabilities is not enough: until codeye up/start marks
	// it as the service's agent the node is offered nothing.
	if r := e.node("POST", "/api/v1/nodes/"+node.NodeID+"/claims", nodeproto.ClaimRequest{WorkerID: worker}, nreq{secret: node.NodeSecret, header: map[string]string{"Idempotency-Key": "p0"}}); r.status != 204 {
		t.Fatalf("unmarked node claimed %d %s", r.status, r.raw)
	}
	if err := e.store.MarkServiceAgent(ctx, node.NodeID); err != nil {
		t.Fatal(err)
	}
	cl := e.node("POST", "/api/v1/nodes/"+node.NodeID+"/claims", nodeproto.ClaimRequest{WorkerID: worker}, nreq{secret: node.NodeSecret, header: map[string]string{"Idempotency-Key": "p1"}}).want(t, 200, "")
	w.raws = append(w.raws, string(cl.raw))
	var claim nodeproto.ClaimResponse
	if err := json.Unmarshal(cl.raw, &claim); err != nil {
		t.Fatal(err)
	}
	if claim.Lease.RunID != runID || claim.Job.Source.Credential == nil || claim.Job.Source.Credential.Kind != nodeproto.CredentialPersonal || claim.Job.Source.Credential.UserID != w.owner.id {
		t.Fatalf("claim %s", cl.raw)
	}
	rv := w.call("GET", "/api/v1/runs/"+runID, nil, w.member, 200, "")
	sc, _ := rv.body["source_credential"].(map[string]any)
	if sc["kind"] != "personal" || sc["host"] != "github.com" || strings.Contains(string(rv.raw), "alice") {
		t.Fatalf("run view %s", rv.raw)
	}

	// A webhook a member set up reads the repository with the owner's token
	// too. (The fake answers without repository IDs, so the pull request is
	// found ineligible after it was read.)
	hook := w.webhook(p)
	n = len(w.fake.Requests())
	if reason, _ := e.srv.handleWebhookDelivery(ctx, hook); reason != "pull_request_ineligible" {
		t.Fatalf("webhook %q", reason)
	}
	if l := w.logins(n); l["alice"] == 0 || len(l) != 1 {
		t.Fatalf("webhook read %v", l)
	}

	// GitHub refuses the token: no platform call in its place, for the
	// webhook as for a request.
	delete(w.fake.Users, w.personal)
	n = len(w.fake.Requests())
	if reason, retry := e.srv.handleWebhookDelivery(ctx, hook); reason != nodeproto.ReasonGitPersonalTokenRejected || retry {
		t.Fatalf("webhook with a refused token %q %v", reason, retry)
	}
	w.prRun(w.member, p, 422, "GIT_PERSONAL_TOKEN_REJECTED")
	if l := w.logins(n); l["platform-bot"] != 0 || l[""] == 0 {
		t.Fatalf("a refused personal token fell back %v", l)
	}
	if it := w.item(w.owner); it["state"] != "rejected" {
		t.Fatalf("not marked rejected %v", it)
	}
	w.fake.Users[w.personal] = "alice"

	// A disabled owner's token is not used.
	if _, err := e.store.DisableAccount(ctx, postgres.UserPrincipal(w.root.id), w.owner.id); err != nil {
		t.Fatal(err)
	}
	n = len(w.fake.Requests())
	w.prRun(w.member, p, 409, "GIT_PERSONAL_TOKEN_OWNER_DISABLED")
	if len(w.fake.Requests()) != n {
		t.Fatal("GitHub was asked for a disabled owner's project")
	}
	// The administrator removes the token: the platform reads again.
	w.call("POST", "/api/v1/admin/users/"+w.owner.id+"/git-credentials/remove", map[string]string{"host": "github.com"}, w.root, 200, "")
	n = len(w.fake.Requests())
	w.prRun(w.member, p, 422, "PULL_REQUEST_NOT_FOUND")
	if l := w.logins(n); l["alice"] != 0 || l["platform-bot"] == 0 {
		t.Fatalf("after removal %v", l)
	}
	w.scan(t, w.personal)
}

// webhook writes the project's webhook configuration with the member as
// its actor and returns a pull-request delivery for it.
func (w *personalWorld) webhook(project string) postgres.WebhookDelivery {
	w.e.t.Helper()
	dir := filepath.Join(w.state, "secrets", "github-webhooks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.e.t.Fatal(err)
	}
	cfg := webhookConfig{Host: "github.com", Repository: "acme/widget", RepositoryID: 1234, Actor: w.member.id, Secret: "fixture-signing-value-for-the-personal-token-webhook", PullRequests: true}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, project+".json"), raw, 0o600); err != nil {
		w.e.t.Fatal(err)
	}
	return postgres.WebhookDelivery{ProjectID: project, DeliveryID: domain.NewID(), Event: "pull_request", ActorID: w.member.id, RepositoryID: 1234,
		Repository: "acme/widget", Host: "github.com", HeadSHA: strings.Repeat("b", 40), PullNumber: 7}
}

// TC-1016: no personal token in any answer, the log, any table of the
// database or any file of the state directory but the token file.
func (w *personalWorld) scan(t *testing.T, tokens ...string) {
	t.Helper()
	ctx := context.Background()
	texts := append([]string{w.e.logs.String()}, w.raws...)
	tables, err := w.e.pool.Query(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema() AND table_type='BASE TABLE'")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var name string
		if err := tables.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	tables.Close()
	if len(names) < 10 {
		t.Fatalf("tables %v", names)
	}
	for _, name := range names {
		var dump string
		if err := w.e.pool.QueryRow(ctx, `SELECT coalesce(string_agg(t::text, ' '), '') FROM "`+name+`" t`).Scan(&dump); err != nil {
			t.Fatal(err)
		}
		texts = append(texts, dump)
	}
	secrets := github.UserCredentialDir(w.state)
	err = filepath.WalkDir(w.state, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == secrets {
			return err
		}
		b, err := os.ReadFile(path)
		texts = append(texts, string(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range texts {
		for _, tok := range tokens {
			if strings.Contains(text, tok) {
				t.Fatalf("a personal token in text %d: %.200s", i, text)
			}
		}
	}
}

package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// permissionWorld is a personalWorld whose GitHub answers permission
// checks: o/secret is visible to the owner's personal token only.
type permissionWorld struct {
	*personalWorld
	gh      *permGitHub
	manager user
}

func newPermissionWorld(t *testing.T) *permissionWorld {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	w := &permissionWorld{personalWorld: newPersonalWorld(t)}
	w.gh = &permGitHub{private: map[string]string{"secret": w.personal}, accounts: map[string]permAccount{
		w.platform: {login: "platform-bot", scopes: "repo, admin:org"},
		w.personal: {login: "alice", scopes: "repo, gist"},
	}}
	srv := httptest.NewServer(w.gh)
	t.Cleanup(srv.Close)
	w.e.srv.inst.GitHubAPI = srv.URL
	w.manager = w.e.newUser()
	return w
}

// register makes a project of the owner on repository, with the manager,
// a runner (member) and a viewer as members, and returns it with the viewer.
func (w *permissionWorld) register(repository string) (string, user) {
	t := w.e.t
	t.Helper()
	id := w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": w.provider, "repository_url": "https://github.com/" + repository}}, w.owner, 201, "").body["id"].(string)
	viewer := w.e.newUser()
	for user, role := range map[string]domain.Role{w.manager.id: domain.RoleManager, w.member.id: domain.RoleRunner, viewer.id: domain.RoleViewer} {
		if err := w.e.store.SetMember(context.Background(), w.owner.id, id, user, role); err != nil {
			t.Fatal(err)
		}
	}
	return id, viewer
}

func (w *permissionWorld) savePersonal() {
	w.e.t.Helper()
	ctx := context.Background()
	file := github.UserCredentialFile(github.UserCredentialDir(w.state), w.owner.id)
	if err := github.UpdateUserCredentials(file, func(c github.PlatformCredentials) (bool, error) {
		c[github.Host] = github.Credential{SchemaVersion: github.CredentialSchema, Host: github.Host, Token: w.personal, Source: github.SourcePersonal, Login: "alice"}
		return true, nil
	}); err != nil {
		w.e.t.Fatal(err)
	}
	if _, err := w.e.store.SaveGitCredential(ctx, w.owner.id, github.Host, "alice", ""); err != nil {
		w.e.t.Fatal(err)
	}
}

func (w *permissionWorld) check(project string, u user) resp {
	w.e.t.Helper()
	return w.call("GET", "/api/v1/projects/"+project+"/github-permissions", nil, u, 200, "")
}

// expect compares every capability as credential/state/reason.
func (w *permissionWorld) expect(r resp, want map[string]string) {
	w.e.t.Helper()
	states := capabilityStates(w.e.t, r)
	if len(want) != len(states) {
		w.e.t.Fatalf("the case names %d of %d capabilities", len(want), len(states))
	}
	for _, c := range r.body["capabilities"].([]any) {
		m := c.(map[string]any)
		name := m["name"].(string)
		if got := m["credential"].(string) + "/" + states[name]; got != want[name] {
			w.e.t.Errorf("%s = %s, want %s", name, got, want[name])
		}
	}
	if w.e.t.Failed() {
		w.e.t.Fatalf("%s", r.raw)
	}
}

// asked are the tokens of the requests since n, by the token's holder.
func (w *permissionWorld) asked(n int) map[string]int {
	w.gh.mu.Lock()
	defer w.gh.mu.Unlock()
	out := map[string]int{}
	for _, token := range w.gh.tokens[n:] {
		switch token {
		case w.platform:
			out["platform"]++
		case w.personal:
			out["personal"]++
		case "":
			out["anonymous"]++
		default:
			out["other"]++
		}
	}
	return out
}

func (w *permissionWorld) requests() int { n, _ := w.gh.count(); return n }

const readOK = "/granted/read_request_succeeded"

// TC-1839: the owner and a manager may check the project's repository;
// other members get 403 and everyone else, an administrator included, 404,
// without a request to GitHub. The repository is never taken from the
// request.
func TestProjectPermissionsAccess(t *testing.T) {
	w := newPermissionWorld(t)
	project, viewer := w.register("o/r")
	path := "/api/v1/projects/" + project + "/github-permissions"
	for _, u := range []user{viewer, w.member} {
		w.call("GET", path, nil, u, 403, "FORBIDDEN")
	}
	for _, u := range []user{w.root, w.e.newUser()} {
		w.call("GET", path, nil, u, 404, "NOT_FOUND")
	}
	w.e.do("GET", path, nil, opts{}).want(t, 401, "UNAUTHENTICATED")
	for _, query := range []string{"?host=github.com", "?repository=o/gone", "?host=github.com&repository=o/gone"} {
		w.call("GET", path+query, nil, w.owner, 400, "INVALID_REQUEST")
	}
	if n := w.requests(); n != 0 {
		t.Fatalf("%d requests to GitHub for refused callers", n)
	}
	for _, u := range []user{w.owner, w.manager} {
		if r := w.check(project, u); r.body["host"] != "github.com" || r.body["repository"] != "o/r" || r.body["unavailable_reason"] != nil || r.body["checked_at"] == nil {
			t.Fatalf("view %s", r.raw)
		}
	}
}

// TC-1840: each capability is checked with the credential that does the
// work. Without a personal token the platform's does all of it. With one,
// the source, the pull request and the commenter's role are read with the
// owner's token and the comments and issues are written with the
// platform's; the webhook's own request for the role shows the same. No
// answer holds a scope, an account or a token.
func TestProjectPermissionsUseTheCredentialOfTheWork(t *testing.T) {
	w := newPermissionWorld(t)
	secret, _ := w.register("o/secret")
	w.expect(w.check(secret, w.owner), map[string]string{
		github.CapReadRepository: "platform/missing/github_not_found", github.CapReadContents: "platform/missing/github_not_found",
		github.CapReadPullRequests: "platform/missing/github_not_found", github.CapWritePullRequestComments: "platform/missing/github_not_found",
		github.CapWriteIssues: "platform/missing/github_not_found", github.CapReadCollaboratorPermission: "platform/missing/github_not_found"})
	open, _ := w.register("o/r")
	platformOnly := map[string]string{
		github.CapReadRepository: "platform" + readOK, github.CapReadContents: "platform" + readOK, github.CapReadPullRequests: "platform" + readOK,
		github.CapWritePullRequestComments: "platform/granted/classic_scope", github.CapWriteIssues: "platform/granted/classic_scope",
		github.CapReadCollaboratorPermission: "platform" + readOK}
	w.expect(w.check(open, w.owner), platformOnly)
	if a := w.asked(0); a["platform"] == 0 || len(a) != 1 {
		t.Fatalf("asked with %v", a)
	}

	w.savePersonal()
	n := w.requests()
	// The owner's token sees the private repository; the platform account,
	// which writes, does not.
	split := w.check(secret, w.owner)
	w.expect(split, map[string]string{
		github.CapReadRepository: "personal" + readOK, github.CapReadContents: "personal" + readOK, github.CapReadPullRequests: "personal" + readOK,
		github.CapWritePullRequestComments: "platform/missing/github_not_found", github.CapWriteIssues: "platform/missing/github_not_found",
		github.CapReadCollaboratorPermission: "personal" + readOK})
	if a := w.asked(n); a["personal"] == 0 || a["anonymous"] != 0 || a["other"] != 0 {
		t.Fatalf("asked with %v", a)
	}
	w.expect(w.check(open, w.manager), map[string]string{
		github.CapReadRepository: "personal" + readOK, github.CapReadContents: "personal" + readOK, github.CapReadPullRequests: "personal" + readOK,
		github.CapWritePullRequestComments: "platform/granted/classic_scope", github.CapWriteIssues: "platform/granted/classic_scope",
		github.CapReadCollaboratorPermission: "personal" + readOK})

	// The work itself: the commenter's role is read with the owner's token.
	hook := w.webhook(open)
	hook.Event, hook.Repository, hook.HeadSHA, hook.Commenter, hook.CommenterID = "issue_comment", "o/r", "", "someone", 9
	w.mentions(open, "o/r")
	n = w.requests()
	if reason, _ := w.e.srv.handleWebhookDelivery(context.Background(), hook); reason != "comment_author_denied" {
		t.Fatalf("mention %q", reason)
	}
	if a := w.asked(n); a["personal"] != 1 || len(a) != 1 {
		t.Fatalf("a mention's role was read with %v", a)
	}

	// Another user's project on the same repository reads with the platform's.
	mine := w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": w.provider, "repository_url": "https://github.com/o/r"}}, w.manager, 201, "").body["id"].(string)
	w.expect(w.check(mine, w.manager), platformOnly)

	// An administrator who manages the project learns no more than others.
	if err := w.e.store.SetMember(context.Background(), w.owner.id, secret, w.root.id, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	if r := w.check(secret, w.root); string(r.raw) != string(split.raw) {
		t.Fatalf("administrator %s\nowner %s", r.raw, split.raw)
	}
	w.quiet()
}

// quiet: no answer and no log line holds an account, a scope or a token,
// and GitHub got no write.
func (w *permissionWorld) quiet() {
	w.e.t.Helper()
	for _, text := range append(w.raws, w.e.logs.String()) {
		for _, private := range []string{"alice", "platform-bot", "admin:org", "gist", "scopes", w.platform, w.personal} {
			if strings.Contains(text, private) {
				w.e.t.Fatalf("%q in %s", private, text)
			}
		}
	}
	if _, writes := w.gh.count(); writes != 0 {
		w.e.t.Fatalf("the check wrote to GitHub: %v", w.gh.requests)
	}
}

// mentions turns on the project's webhook mentions for repository.
func (w *permissionWorld) mentions(project, repository string) {
	w.e.t.Helper()
	file := filepath.Join(w.state, "secrets", "github-webhooks", project+".json")
	raw, err := os.ReadFile(file)
	if err != nil {
		w.e.t.Fatal(err)
	}
	text := strings.Replace(string(raw), "acme/widget", repository, 1)
	if err := os.WriteFile(file, []byte(strings.Replace(text, `"mentions":false`, `"mentions":true`, 1)), 0o600); err != nil {
		w.e.t.Fatal(err)
	}
}

// TC-1841: a credential that cannot be used is named and never replaced by
// the other one: a refused personal token (its stored state stays), one the
// service cannot read, a disabled owner's; no platform token, which stops
// the comments, the issues and the mentions; an unreadable platform file,
// which leaves the same three not_checked.
func TestProjectPermissionsWithoutAUsableCredential(t *testing.T) {
	w := newPermissionWorld(t)
	ctx := context.Background()
	project, _ := w.register("o/r")
	w.savePersonal()
	reads := func(rest, mention, writes string) map[string]string {
		return map[string]string{github.CapReadRepository: rest, github.CapReadContents: rest, github.CapReadPullRequests: rest,
			github.CapWritePullRequestComments: writes, github.CapWriteIssues: writes, github.CapReadCollaboratorPermission: mention}
	}
	const written = "platform/granted/classic_scope"

	good := w.personal
	w.personal = permRefused
	w.savePersonal()
	w.expect(w.check(project, w.owner), reads("personal/missing/token_refused", "personal/missing/token_refused", written))
	if c, err := w.e.store.GitCredentialOf(ctx, w.owner.id, github.Host); err != nil || c.State != postgres.GitCredentialValid {
		t.Fatalf("the check changed the stored state: %+v %v", c, err)
	}
	w.personal = good
	w.savePersonal()

	// No platform token: nothing is written and no mention is recognised;
	// GitHub is asked with the personal token alone.
	platformFile := github.PlatformCredentialFile(w.state)
	if err := os.Rename(platformFile, platformFile+".away"); err != nil {
		t.Fatal(err)
	}
	n := w.requests()
	w.expect(w.check(project, w.owner), reads("personal"+readOK, "none/missing/no_credential", "none/missing/no_credential"))
	if a := w.asked(n); a["personal"] == 0 || len(a) != 1 {
		t.Fatalf("asked with %v", a)
	}
	// A project without a personal token is then read anonymously.
	other := w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": w.provider, "repository_url": "https://github.com/o/r"}}, w.manager, 201, "").body["id"].(string)
	w.expect(w.check(other, w.manager), reads("none"+readOK, "none/missing/no_credential", "none/missing/no_credential"))
	// The platform file cannot be read: nothing is claimed about it.
	if err := os.WriteFile(platformFile, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	const unread = "platform/not_checked/credential_file_unreadable"
	w.expect(w.check(project, w.owner), reads("personal"+readOK, unread, unread))
	if r := w.check(other, w.manager); r.body["checked_at"] != nil {
		t.Fatalf("a time without a request %s", r.raw)
	} else {
		w.expect(r, reads(unread, unread, unread))
	}
	if err := os.Rename(platformFile+".away", platformFile); err != nil {
		t.Fatal(err)
	}

	personalFile := github.UserCredentialFile(github.UserCredentialDir(w.state), w.owner.id)
	if err := os.Rename(personalFile, personalFile+".away"); err != nil {
		t.Fatal(err)
	}
	n = w.requests()
	unavailable := "personal/missing/" + nodeproto.ReasonGitPersonalTokenUnavailable
	w.expect(w.check(project, w.owner), reads(unavailable, unavailable, written))
	if err := os.Rename(personalFile+".away", personalFile); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.store.DisableAccount(ctx, postgres.UserPrincipal(w.root.id), w.owner.id); err != nil {
		t.Fatal(err)
	}
	disabled := "personal/missing/" + nodeproto.ReasonGitPersonalTokenOwnerDisabled
	w.expect(w.check(project, w.manager), reads(disabled, disabled, written))
	if a := w.asked(n); a["personal"] != 0 || a["anonymous"] != 0 {
		t.Fatalf("asked with %v", a)
	}
	w.quiet()
}

// TC-1842: a project without a GitHub repository answers the reason and no
// capability, and GitHub is not asked: a folder, a host whose API address
// cannot be used, github.com under the offline policy.
func TestProjectPermissionsNotApplicable(t *testing.T) {
	w := newPermissionWorld(t)
	ctx := context.Background()
	none := func(project string, host any) {
		t.Helper()
		r := w.check(project, w.owner)
		if caps, ok := r.body["capabilities"].([]any); !ok || len(caps) != 0 || r.body["unavailable_reason"] != "issue_not_github_repository" || r.body["checked_at"] != nil || r.body["host"] != host {
			t.Fatalf("%s", r.raw)
		}
	}
	dir := t.TempDir()
	root, err := w.e.store.AddSourceRoot(ctx, "folder", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.e.store.GrantSourceRoot(ctx, root.ID, w.owner.id); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	folder := w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "local", "source_root_id": root.ID, "relative_path": "app"}}, w.owner, 201, "")
	none(folder.body["id"].(string), nil)

	// An API address on another host is not one this service sends a token to.
	provider := domain.NewID()
	if _, err := w.e.pool.Exec(ctx, "INSERT INTO providers(id,kind,host,api_url) VALUES($1,'ghes','git.example.test','https://elsewhere.example.test/api')", provider); err != nil {
		t.Fatal(err)
	}
	elsewhere := w.call("POST", "/api/v1/projects", map[string]any{"source": map[string]any{"kind": "git", "provider_id": provider, "repository_url": "https://git.example.test/o/r"}}, w.owner, 201, "")
	none(elsewhere.body["id"].(string), "git.example.test")

	project, _ := w.register("o/r")
	if err := os.WriteFile(filepath.Join(w.state, "run", InstanceSetupFile), []byte(`{"schema_version":"0.1","model":null,"git":true,"git_hosts":["github.com"],"offline":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	none(project, "github.com")
	if n := w.requests(); n != 0 {
		t.Fatalf("%d requests to GitHub", n)
	}
}

// TC-1843: the project's check keeps the administrator check's rules: GET
// requests only, nothing stored or audited, one check for callers at the
// same time and for 30 seconds (with the same checked_at), a check cut
// short leaves the rest not_checked and is not kept, and a run is not held
// back by a missing capability.
func TestProjectPermissionsKeepTheChecksRules(t *testing.T) {
	w := newPermissionWorld(t)
	ctx := context.Background()
	w.savePersonal()
	project, _ := w.register("o/r")
	rows := func() (n int) {
		t.Helper()
		if err := w.e.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM audit_events)+(SELECT count(*) FROM user_git_credential_attempts)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()

	w.check(project, w.owner)
	once := w.requests()
	first := w.check(project, w.owner).body["checked_at"]
	if w.requests() != once {
		t.Fatalf("asked again within the interval: %d→%d", once, w.requests())
	}
	// The administrator's check of the same repository shares the platform part.
	admin := w.call("GET", "/api/v1/admin/github-credentials/permissions?host=github.com&repository=o/r", nil, w.root, 200, "")
	if w.requests() != once || admin.body["checked_at"] == nil || first == nil {
		t.Fatalf("not shared: %d→%d", once, w.requests())
	}
	w.raws = w.raws[:len(w.raws)-1] // the administrator's answer names the platform account

	crowd, _ := w.register("o/crowd")
	before = rows() // the registration has its own audit rows
	n := w.requests()
	var wg sync.WaitGroup
	answers := make([]string, 8)
	for i := range answers {
		wg.Go(func() {
			r := w.e.do("GET", "/api/v1/projects/"+crowd+"/github-permissions", nil, w.owner.o())
			answers[i] = string(r.raw)
		})
	}
	wg.Wait()
	if got := w.requests() - n; got != once {
		t.Fatalf("%d requests for callers at the same time, one check takes %d", got, once)
	}
	for _, a := range answers {
		if a != answers[0] {
			t.Fatalf("answers differ: %s / %s", a, answers[0])
		}
	}
	if after := rows(); after != before {
		t.Fatalf("a check stored something: %d→%d rows", before, after)
	}

	saved := permissionTimeout
	permissionTimeout = time.Second
	t.Cleanup(func() { permissionTimeout = saved })
	slow, _ := w.register("o/slow")
	cut := "/not_checked/github_unavailable"
	want := map[string]string{github.CapReadRepository: "personal" + readOK, github.CapReadContents: "personal" + cut, github.CapReadPullRequests: "personal" + cut,
		github.CapWritePullRequestComments: "platform" + cut, github.CapWriteIssues: "platform" + cut, github.CapReadCollaboratorPermission: "personal" + cut}
	w.expect(w.check(slow, w.owner), want)
	n = w.requests()
	w.expect(w.check(slow, w.owner), want)
	if w.requests() == n {
		t.Fatal("a check cut short was reused")
	}

	archived, _ := w.register("o/archived")
	if s := capabilityStates(t, w.check(archived, w.owner)); s[github.CapWriteIssues] != "missing/repository_archived" {
		t.Fatalf("%v", s)
	}
	w.call("POST", "/api/v1/projects/"+archived+"/runs", map[string]any{"profile": "stages", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}}, w.owner, 202, "")
	w.quiet()
}

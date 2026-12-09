package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// gitEnv is a nodeEnv whose project reads a GitHub repository, with a
// runner member, the service's own node (reads personal tokens) and a
// remote node that serves the host.
type gitEnv struct {
	*nodeEnv
	prov           Provider
	member         string
	local, remote  testNode
	localCaps      []string
	remoteCaps     []string
	projectByOwner string
}

func newGitEnv(t *testing.T) *gitEnv {
	t.Helper()
	s := testStore(t)
	ctx, user, root, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	e := &gitEnv{nodeEnv: &nodeEnv{t: t, s: s, ctx: ctx, user: user, root: root, project: p}, prov: prov}
	e.member = e.nodeEnv.member(domain.RoleRunner)
	e.local, e.remote = e.enroll("service"), e.enroll("remote")
	// codeye up/start marks its own agent's node; nothing a node reports does.
	if err := s.MarkServiceAgent(ctx, e.local.id); err != nil {
		t.Fatal(err)
	}
	e.localCaps = []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.ControllerSourcesCapability, nodeproto.UserGitCredentialsCapability}
	e.remoteCaps = []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.GitSourceCapability("github.com")}
	e.projectLimit(10)
	return e
}

func (e *gitEnv) idleBoth() {
	e.t.Helper()
	e.beat(e.local, hb(e.local.workers, "idle", e.localCaps))
	e.beat(e.remote, hb(e.remote.workers, "idle", e.remoteCaps))
}

func (e *gitEnv) saveToken(user string) {
	e.t.Helper()
	if _, err := e.s.SaveGitCredential(e.ctx, user, "github.com", "octo", "classic"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gitEnv) enqueueAs(actor, key string) Run {
	e.t.Helper()
	r, err := e.s.Enqueue(e.ctx, actor, e.project.ID, key, json.RawMessage(deepReview))
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// release ends a claimed attempt as failed (cleanup confirmed).
func (e *gitEnv) release(n testNode, c *nodeproto.ClaimResponse, reason string) {
	e.t.Helper()
	if _, err := e.s.CompleteAttempt(e.ctx, n.id, owner(n, c), Completion{Outcome: "failed", Cleanup: "confirmed", Reason: &reason}); err != nil {
		e.t.Fatal(err)
	}
}

// fixGitSnapshot reports that c's attempt fetched a Git commit (tag makes
// the manifest distinct).
func (e *gitEnv) fixGitSnapshot(n testNode, c *nodeproto.ClaimResponse, tag string) {
	e.t.Helper()
	o := owner(n, c)
	manifest := domain.Digest([]byte("git manifest " + tag))
	mid := e.artifact(n, o, "source_manifest", manifest)
	sha := strings.Repeat(tag, 40)
	e.mustEvent(n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "git", Consistency: "git_commit", SourceSHA: &sha, ManifestArtifactID: mid})
}

func (e *gitEnv) attemptCredential(attempt string) (string, string) {
	e.t.Helper()
	var kind, host *string
	if err := e.s.pool.QueryRow(e.ctx, "SELECT source_credential,source_credential_host FROM attempts WHERE id=$1", attempt).Scan(&kind, &host); err != nil {
		e.t.Fatal(err)
	}
	if kind == nil || host == nil {
		return "", ""
	}
	return *kind, *host
}

// TC-998: personal token metadata. The save makes a valid row (never the
// token: the table has no column for it) and is audited with host and login;
// the re-check is limited per user and host; a refused check marks it
// rejected and any other result keeps its state; the user lists only their
// own rows; an administrator sees a count per host and may remove another
// account's row, which a non-administrator may not.
func TestGitCredentialRows(t *testing.T) {
	e := newGitEnv(t)
	admin := e.newUser()
	sqlExec(t, e.s, "UPDATE users SET is_admin=true WHERE id=$1", admin)
	if _, err := e.s.SaveGitCredential(e.ctx, e.user, "GitHub.com", "octo", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("a host that is not lower case: %v", err)
	}
	if _, err := e.s.SaveGitCredential(e.ctx, e.user, "github.com", "octo", "pat"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("an unknown token kind: %v", err)
	}
	if err := e.s.ReserveGitCredentialSave(e.ctx, e.user, "github.com", time.Minute); err != nil {
		t.Fatalf("first save: %v", err)
	}
	c, err := e.s.SaveGitCredential(e.ctx, e.user, "github.com", "octo", "fine_grained")
	if err != nil || c.State != GitCredentialValid || c.LastCheckResult != "valid" || c.Login != "octo" || c.TokenKind == nil || *c.TokenKind != "fine_grained" {
		t.Fatalf("saved %+v %v", c, err)
	}
	if e.count("SELECT count(*) FROM information_schema.columns WHERE table_name='user_git_credentials' AND column_name ILIKE '%token' AND column_name<>'token_kind'") != 0 {
		t.Fatal("the metadata table has a token column")
	}
	// The save's reservation counts against the re-check interval.
	var throttled *ThrottledError
	if err := e.s.ReserveGitCredentialCheck(e.ctx, e.user, "github.com", time.Minute); !errors.As(err, &throttled) {
		t.Fatalf("re-check right after the save: %v", err)
	}
	if err := e.s.ReserveGitCredentialCheck(e.ctx, e.user, "git.example.test", time.Minute); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("re-check without a token: %v", err)
	}
	// A first save is limited too: a refused token leaves no token row, so
	// the limit does not depend on one.
	if err := e.s.ReserveGitCredentialSave(e.ctx, e.member, "github.com", time.Minute); err != nil {
		t.Fatalf("first save of another user: %v", err)
	}
	if err := e.s.ReserveGitCredentialSave(e.ctx, e.member, "github.com", time.Minute); !errors.As(err, &throttled) || throttled.RetryAfter <= 0 {
		t.Fatalf("second save inside the interval without a token row: %v", err)
	}
	if err := e.s.ReserveGitCredentialSave(e.ctx, e.member, "git.example.test", time.Minute); err != nil {
		t.Fatalf("another host has its own interval: %v", err)
	}
	if at, err := e.s.GitCredentialAttempts(e.ctx, e.member); err != nil || len(at) != 2 {
		t.Fatalf("attempts %v %v", at, err)
	}
	sqlExec(t, e.s, "UPDATE user_git_credential_attempts SET attempted_at=attempted_at-interval '2 minutes'")
	if err := e.s.ReserveGitCredentialCheck(e.ctx, e.user, "github.com", time.Minute); err != nil {
		t.Fatal(err)
	}
	if c, err := e.s.RecordGitCredentialCheck(e.ctx, e.user, "github.com", "github_unavailable", ""); err != nil || c.State != GitCredentialValid || c.LastCheckResult != "github_unavailable" {
		t.Fatalf("unreachable check %+v %v", c, err)
	}
	if c, err := e.s.RecordGitCredentialCheck(e.ctx, e.user, "github.com", "token_refused", ""); err != nil || c.State != GitCredentialRejected {
		t.Fatalf("refused check %+v %v", c, err)
	}
	if c, err := e.s.RecordGitCredentialCheck(e.ctx, e.user, "github.com", "valid", "octo"); err != nil || c.State != GitCredentialValid {
		t.Fatalf("valid check %+v %v", c, err)
	}
	e.saveToken(e.member)
	mine, err := e.s.GitCredentials(e.ctx, e.member)
	if err != nil || len(mine) != 1 || mine[0].UserID != e.member {
		t.Fatalf("own rows %+v %v", mine, err)
	}
	if _, err := e.s.GitCredentialCounts(e.ctx, UserPrincipal(e.member)); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("counts for a non-administrator: %v", err)
	}
	if n, err := e.s.GitCredentialCounts(e.ctx, UserPrincipal(admin)); err != nil || n["github.com"] != 2 {
		t.Fatalf("counts %v %v", n, err)
	}
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(e.member), e.user, "github.com"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a user removed another's token: %v", err)
	}
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(admin), e.member, "github.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(e.user), e.user, "github.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(e.user), e.user, "github.com"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second removal: %v", err)
	}
	if n := e.count("SELECT count(*) FROM audit_events WHERE action IN ('account.git_credential_saved','account.git_credential_checked','account.git_credential_removed') AND detail->>'host'='github.com' AND NOT detail ? 'login'"); n != 7 {
		t.Fatalf("audit rows %d", n)
	}
}

// TC-1002, TC-1010: the claim decides the credential of a fresh Git fetch
// from the current owner: the owner's personal token whoever started the
// run (a member, a schedule, a webhook pull request), else the platform
// token, else none; a claim by a node other than the service's agent is
// recorded as unknown. Only the service's own node, which reads the token
// files, gets a personal-token job (the job names the owner, never a token);
// a remote node is never offered it, and the run says why it waits.
func TestClaimChoosesTheOwnersCredential(t *testing.T) {
	e := newGitEnv(t)
	e.idleBoth()
	// Without a personal token: the remote node may take it. It reads its own
	// machine's credential file, so the controller records unknown, never
	// platform or none, whatever the service holds.
	r := e.enqueueAs(e.member, "plain")
	c := e.claimOK(e.remote, e.remote.workers[0], "p1")
	if c.Lease.RunID != r.ID || c.Job.Source.Credential != nil {
		t.Fatalf("plain job %+v", c.Job.Source)
	}
	if k, h := e.attemptCredential(c.Lease.AttemptID); k != SourceCredentialUnknown || h != "github.com" {
		t.Fatalf("remote attempt %s %s", k, h)
	}
	e.release(e.remote, c, "source_auth_required")
	e.idleBoth()
	ctx := WithPlatformCredentialHosts(e.ctx, []string{"github.com"})
	e.enqueueAs(e.member, "platform")
	res, err := e.s.ClaimAttempt(ctx, e.remote.id, e.remote.workers[0], "p2")
	if err != nil || res.Response == nil || res.Response.Job.Source.Credential != nil {
		t.Fatalf("remote claim %+v %v", res, err)
	}
	if k, _ := e.attemptCredential(res.Response.Lease.AttemptID); k != SourceCredentialUnknown {
		t.Fatalf("remote attempt with a platform token on the service %s", k)
	}
	e.release(e.remote, res.Response, "source_auth_required")
	e.idleBoth()
	// The service's agent reads the service's platform file: platform when
	// it holds the host, none otherwise.
	e.enqueueAs(e.member, "local-platform")
	res, err = e.s.ClaimAttempt(ctx, e.local.id, e.local.workers[0], "p2l")
	if err != nil || res.Response == nil || res.Response.Job.Source.Credential != nil {
		t.Fatalf("service agent claim %+v %v", res, err)
	}
	if k, _ := e.attemptCredential(res.Response.Lease.AttemptID); k != SourceCredentialPlatform {
		t.Fatalf("service agent attempt %s", k)
	}
	e.release(e.local, res.Response, "source_auth_required")
	e.idleBoth()
	e.enqueueAs(e.member, "local-none")
	c = e.claimOK(e.local, e.local.workers[0], "p2n")
	if k, _ := e.attemptCredential(c.Lease.AttemptID); k != SourceCredentialNone {
		t.Fatalf("service agent attempt without a platform token %s", k)
	}
	e.release(e.local, c, "source_auth_required")
	e.idleBoth()

	// The owner saves a personal token: every trigger's run reads with it.
	e.saveToken(e.user)
	manual := e.enqueueAs(e.member, "member")
	e.noClaim(e.remote, e.remote.workers[0], "p3")
	// While the service's node cannot read personal tokens the run says so.
	e.beat(e.local, hb(e.local.workers, "idle", e.localCaps[:2]))
	if w := e.waiting(manual.ID); w != nodeproto.WaitingPersonalTokenNode {
		t.Fatalf("waiting %q", w)
	}
	e.idleBoth()
	if w := e.waiting(manual.ID); w != "" {
		t.Fatalf("waiting with the service's node %q", w)
	}
	c = e.claimOK(e.local, e.local.workers[0], "l1")
	if c.Lease.RunID != manual.ID || c.Job.Source.Credential == nil || c.Job.Source.Credential.Kind != nodeproto.CredentialPersonal || c.Job.Source.Credential.UserID != e.user {
		t.Fatalf("member's run %+v", c.Job.Source)
	}
	if k, h := e.attemptCredential(c.Lease.AttemptID); k != SourceCredentialPersonal || h != "github.com" {
		t.Fatalf("personal attempt %s %s", k, h)
	}
	if e.count("SELECT count(*) FROM events WHERE run_id=$1 AND type='attempt.leased' AND payload->>'source_credential'='personal'", manual.ID) != 1 {
		t.Fatal("the leased event does not record the credential")
	}
	v, err := e.s.GetRunView(e.ctx, e.member, manual.ID)
	if err != nil || v.SourceCredential == nil || *v.SourceCredential != (SourceCredential{Kind: "personal", Host: "github.com"}) {
		t.Fatalf("run view %+v %v", v.SourceCredential, err)
	}
	e.release(e.local, c, "handler_error")
	e.idleBoth()

	// A scheduled run.
	sc, err := e.s.CreateSchedule(e.ctx, e.user, e.project.ID, domain.NewID(), ScheduleInput{Cron: "0 3 * * *", Timezone: "UTC", Run: json.RawMessage(scheduleRun)})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	e.setNext(sc.ID, at)
	e.materializeAt(at.Add(time.Minute))
	e.noClaim(e.remote, e.remote.workers[0], "p4")
	c = e.claimOK(e.local, e.local.workers[0], "l2")
	if c.Job.Source.Credential == nil || c.Job.Source.Credential.UserID != e.user {
		t.Fatalf("scheduled run %+v", c.Job.Source)
	}
	e.release(e.local, c, "handler_error")
	e.idleBoth()

	// A webhook pull request started by the member's webhook configuration.
	pin := testPullRequestPin(strings.Repeat("b", 40), false)
	d := WebhookDelivery{ProjectID: e.project.ID, DeliveryID: domain.NewID(), Digest: domain.Digest([]byte("d")), Event: "pull_request", ActorID: e.member, Host: "github.com",
		Repository: "acme/widget", RepositoryID: 9, PullNumber: 7, HeadSHA: pin.HeadSHA, RequestID: "req_" + strings.Repeat("0", 24)}
	pin.HeadRepository = "acme/widget"
	if err := e.s.StoreWebhookDelivery(e.ctx, d); err != nil {
		t.Fatal(err)
	}
	if d, err = e.s.ClaimWebhookDelivery(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.s.EnqueueWebhookPullRequest(e.ctx, d, pin); err != nil {
		t.Fatal(err)
	}
	e.noClaim(e.remote, e.remote.workers[0], "p5")
	c = e.claimOK(e.local, e.local.workers[0], "l3")
	if c.Job.PullRequest == nil || c.Job.Source.Credential == nil || c.Job.Source.Credential.UserID != e.user {
		t.Fatalf("webhook run %+v %+v", c.Job.Source, c.Job.PullRequest)
	}
	e.release(e.local, c, "handler_error")
	e.idleBoth()

	// The service's node without the personal capability is not offered it
	// either, and the owner's removal returns to the platform token.
	plainLocal := e.enroll("local-old")
	e.beat(plainLocal, hb(plainLocal.workers, "idle", []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.ControllerSourcesCapability}))
	waiting := e.enqueueAs(e.member, "after")
	e.noClaim(plainLocal, plainLocal.workers[0], "o1")
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(e.user), e.user, "github.com"); err != nil {
		t.Fatal(err)
	}
	c = e.claimOK(plainLocal, plainLocal.workers[0], "o2")
	if c.Lease.RunID != waiting.ID || c.Job.Source.Credential != nil {
		t.Fatalf("after removal %+v", c.Job.Source)
	}
	raw, _ := json.Marshal(c)
	if strings.Contains(string(raw), "token") {
		t.Fatalf("claim mentions a token: %s", raw)
	}
}

// TC-1010: which node is the service's own agent is a server-side fact
// (nodes.service_agent, set by codeye up/start), not a capability a node
// reports. A remote node that reports every capability of the service's
// agent is never offered a personal-token job (the run waits with
// personal_token_not_available_on_node; the job would carry only the
// owner's ID anyway, never a token or a path), and a rejection reported for
// an attempt of a node that is not the service's agent does not change the
// owner's stored state. One node at a time carries the mark.
func TestOnlyTheServiceAgentFetchesWithAPersonalToken(t *testing.T) {
	e := newGitEnv(t)
	e.saveToken(e.user)
	pretender := []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.ControllerSourcesCapability, nodeproto.UserGitCredentialsCapability, nodeproto.GitSourceCapability("github.com")}
	e.beat(e.remote, hb(e.remote.workers, "idle", pretender))
	r := e.enqueueAs(e.member, "pretender")
	e.noClaim(e.remote, e.remote.workers[0], "p1")
	if w := e.waiting(r.ID); w != nodeproto.WaitingPersonalTokenNode {
		t.Fatalf("waiting %q", w)
	}
	if e.count("SELECT count(*) FROM attempts WHERE run_id=$1", r.ID) != 0 {
		t.Fatal("the pretending node got an attempt")
	}
	// The service's agent takes it; the job names the owner only.
	e.beat(e.local, hb(e.local.workers, "idle", e.localCaps))
	c := e.claimOK(e.local, e.local.workers[0], "l1")
	raw, _ := json.Marshal(c.Job)
	if c.Job.Source.Credential == nil || strings.Contains(string(raw), "secrets") || strings.Contains(string(raw), "github-users") {
		t.Fatalf("job %s", raw)
	}
	// The mark moves to another node (a later codeye start): a rejection
	// reported for the earlier attempt is no longer believed.
	other := e.enroll("next-service")
	if err := e.s.MarkServiceAgent(e.ctx, other.id); err != nil {
		t.Fatal(err)
	}
	if e.count("SELECT count(*) FROM nodes WHERE service_agent") != 1 || e.count("SELECT count(*) FROM nodes WHERE service_agent AND id=$1", other.id) != 1 {
		t.Fatal("the service mark is not on one node")
	}
	e.release(e.local, c, nodeproto.ReasonGitPersonalTokenRejected)
	if cred, _ := e.s.GitCredentialOf(e.ctx, e.user, "github.com"); cred.State != GitCredentialValid {
		t.Fatalf("a node that is not the service's agent changed the stored state: %+v", cred)
	}
	// The earlier node, no longer marked, is not offered the next one.
	e.beat(e.local, hb(e.local.workers, "idle", e.localCaps))
	next := e.enqueueAs(e.member, "next")
	e.noClaim(e.local, e.local.workers[0], "l2")
	if w := e.waiting(next.ID); w != nodeproto.WaitingPersonalTokenNode {
		t.Fatalf("waiting after the mark moved %q", w)
	}
	// A revoked node cannot be marked.
	if err := e.s.RevokeNode(e.ctx, e.remote.id); err != nil {
		t.Fatal(err)
	}
	if err := e.s.MarkServiceAgent(e.ctx, e.remote.id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked node marked: %v", err)
	}
}

// TC-1003, TC-1004: a disabled owner's personal token is not used and the
// platform token is not used instead: the run fails at the claim with its
// own reason (the credential that was to be used recorded) until an
// administrator removes the token. A fetch the host refused marks the
// owner's token rejected; a repository the token cannot see does not. A
// later fetch with it by the marked service agent makes it valid again.
func TestDisabledOwnerAndRejectedToken(t *testing.T) {
	e := newGitEnv(t)
	e.idleBoth()
	e.saveToken(e.user)
	ok := e.enqueueAs(e.member, "ok")
	c := e.claimOK(e.local, e.local.workers[0], "l1")
	e.release(e.local, c, nodeproto.ReasonGitPersonalTokenNoAccess)
	if cred, _ := e.s.GitCredentialOf(e.ctx, e.user, "github.com"); cred.State != GitCredentialValid {
		t.Fatalf("no access changed the state: %+v", cred)
	}
	e.idleBoth()
	e.enqueueAs(e.member, "refused")
	c = e.claimOK(e.local, e.local.workers[0], "l2")
	e.release(e.local, c, nodeproto.ReasonGitPersonalTokenRejected)
	if cred, _ := e.s.GitCredentialOf(e.ctx, e.user, "github.com"); cred.State != GitCredentialRejected || cred.LastCheckResult != "git_rejected" {
		t.Fatalf("a refused fetch did not mark the token: %+v", cred)
	}
	_ = ok
	// A later fresh fetch with the token clears the rejection, but only when
	// the attempt is the marked service agent's: the mark moved away after
	// this claim, so the snapshot of the first one changes nothing.
	e.idleBoth()
	e.enqueueAs(e.member, "unmarked")
	c = e.claimOK(e.local, e.local.workers[0], "l2u")
	if err := e.s.MarkServiceAgent(e.ctx, e.remote.id); err != nil {
		t.Fatal(err)
	}
	e.fixGitSnapshot(e.local, c, "1")
	if cred, _ := e.s.GitCredentialOf(e.ctx, e.user, "github.com"); cred.State != GitCredentialRejected {
		t.Fatalf("an unmarked node's fetch cleared the rejection: %+v", cred)
	}
	e.release(e.local, c, "source_unavailable")
	if err := e.s.MarkServiceAgent(e.ctx, e.local.id); err != nil {
		t.Fatal(err)
	}
	e.idleBoth()
	e.enqueueAs(e.member, "fetched")
	c = e.claimOK(e.local, e.local.workers[0], "l2f")
	e.fixGitSnapshot(e.local, c, "2")
	if cred, _ := e.s.GitCredentialOf(e.ctx, e.user, "github.com"); cred.State != GitCredentialValid || cred.LastCheckResult != "valid" {
		t.Fatalf("a successful fetch did not clear the rejection: %+v", cred)
	}
	e.release(e.local, c, "source_unavailable")
	e.idleBoth()
	if err := e.s.DisableUser(e.ctx, e.user); err != nil {
		t.Fatal(err)
	}
	r := e.enqueueAs(e.member, "disabled")
	ctx := WithPlatformCredentialHosts(e.ctx, []string{"github.com"})
	if res, err := e.s.ClaimAttempt(ctx, e.local.id, e.local.workers[0], "l3"); err != nil || res.Response != nil {
		t.Fatalf("claim of a disabled owner's run %+v %v", res, err)
	}
	v, err := e.s.GetRunView(e.ctx, e.member, r.ID)
	if err != nil || v.Status != domain.RunFailed || v.SourceCredential == nil || v.SourceCredential.Kind != SourceCredentialPersonal {
		t.Fatalf("disabled owner run %s %+v %v", v.Status, v.SourceCredential, err)
	}
	if e.count("SELECT count(*) FROM events WHERE run_id=$1 AND type='run.failed' AND payload->>'reason'=$2", r.ID, nodeproto.ReasonGitPersonalTokenOwnerDisabled) != 1 ||
		e.count("SELECT count(*) FROM attempts WHERE run_id=$1", r.ID) != 0 {
		t.Fatal("the run did not fail with its reason before any attempt")
	}
	admin := e.newUser()
	sqlExec(t, e.s, "UPDATE users SET is_admin=true WHERE id=$1", admin)
	if _, err := e.s.RemoveGitCredential(e.ctx, UserPrincipal(admin), e.user, "github.com"); err != nil {
		t.Fatal(err)
	}
	again := e.enqueueAs(e.member, "platform-again")
	res, err := e.s.ClaimAttempt(ctx, e.remote.id, e.remote.workers[0], "p1")
	if err != nil || res.Response == nil || res.Response.Lease.RunID != again.ID || res.Response.Job.Source.Credential != nil {
		t.Fatalf("after the administrator's removal %+v %v", res, err)
	}
	// The remote node takes it again; it reads its own credential file.
	if k, _ := e.attemptCredential(res.Response.Lease.AttemptID); k != SourceCredentialUnknown {
		t.Fatalf("after removal %s", k)
	}
	// The recorded credential of an attempt is fixed.
	if _, err := e.s.pool.Exec(e.ctx, "UPDATE attempts SET source_credential='none' WHERE id=$1", res.Response.Lease.AttemptID); err == nil {
		t.Fatal("an attempt's credential changed")
	}
}

// TC-1005: only the owner changes where a Git project's source comes from.
// A manager (or an administrator who is not the owner) cannot point it at
// another repository or provider, whether or not the owner keeps a token
// now; the branch and the other settings stay open to a manager.
func TestOnlyTheOwnerRepointsAGitProject(t *testing.T) {
	e := newGitEnv(t)
	manager := e.nodeEnv.member(domain.RoleManager)
	revise := func(actor, url, branch string) error {
		p, err := e.s.GetProject(e.ctx, e.user, e.project.ID)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(p.Config, &cfg); err != nil {
			t.Fatal(err)
		}
		src := cfg["source"].(map[string]any)
		src["repository_url"] = url
		if branch != "" {
			src["branch"] = branch
		}
		raw, _ := json.Marshal(cfg)
		_, err = e.s.ReviseProject(e.ctx, actor, e.project.ID, p.Revision, raw)
		return err
	}
	for _, tokens := range []bool{false, true} {
		if tokens {
			e.saveToken(e.user)
		}
		if err := revise(manager, "https://github.com/acme/other", ""); !errors.Is(err, ErrSourceOwnerOnly) || !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("manager repointed (owner token %v): %v", tokens, err)
		}
	}
	if err := revise(manager, "https://github.com/acme/widget", "release"); err != nil {
		t.Fatalf("manager changed the branch: %v", err)
	}
	if err := revise(e.user, "https://github.com/acme/other", ""); err != nil {
		t.Fatalf("owner repointed: %v", err)
	}
	if !sameGitOrigin([]byte(`{"kind":"local","source_root_id":"a"}`), []byte(`{"kind":"local","source_root_id":"b"}`)) ||
		sameGitOrigin([]byte(`{"kind":"local"}`), []byte(`{"kind":"git","repository_url":"https://github.com/a/b"}`)) {
		t.Fatal("origin comparison")
	}
	// The project view shows a member that the owner's token reads it, never whose.
	p, err := e.s.GetProjectSummary(e.ctx, manager, e.project.ID)
	if err != nil || !p.OwnerPersonalToken {
		t.Fatalf("summary %+v %v", p, err)
	}
}

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/findingissue"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// What a GitHub credential lets CODEYE do on a repository
// (docs/GITHUB.md#권한-확인): the platform's on any repository for an
// administrator (GET /admin/github-credentials/permissions), and for a
// project's managers the credentials the project's own work uses on its
// repository (GET /projects/{id}/github-permissions). The finding's issue
// button uses the same check. It is live and read-only
// (github.Client.CheckPermissions); its result is kept for a short time per
// host, repository and token so that opening several cards or pressing
// again does not spend the account's rate limit, and every answer says when
// GitHub was asked. Nothing is stored.

// permissionTTL is how long one check's result is reused.
const permissionTTL = 30 * time.Second

// permissionTimeout bounds one whole check (a handful of GET requests) of
// the two permission screens; issueCheckTimeout the check behind the issue
// button, which must not hold the finding's fold long. A check that runs
// out of time leaves the rest not_checked, never granted.
// They are variables so tests can shorten them.
var (
	permissionTimeout = 20 * time.Second
	issueCheckTimeout = 10 * time.Second
)

// permissionCacheSize bounds the kept results.
const permissionCacheSize = 256

// repositoryForm is OWNER/REPO as GitHub names repositories; the owner
// takes the account login form (github.ValidLogin: Enterprise Server and
// managed users add '_' and '.').
var repositoryForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}/[A-Za-z0-9._-]{1,100}$`)

type permissionResult struct {
	check     github.PermissionCheck
	checkedAt time.Time
	// done is closed when check is filled; requests for the same key wait
	// for it instead of asking GitHub again.
	done chan struct{}
}

// permissionCache keeps recent checks of this process. It is not shared
// between controllers: each asks GitHub at most once per key and TTL.
type permissionCache struct {
	mu      sync.Mutex
	entries map[string]*permissionResult
}

// get returns the result for key, running check once for all concurrent
// callers when there is no fresh one.
func (c *permissionCache) get(ctx context.Context, key string, check func() github.PermissionCheck) (github.PermissionCheck, time.Time) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*permissionResult{}
	}
	now := time.Now()
	if e, ok := c.entries[key]; ok {
		select {
		case <-e.done:
			if now.Sub(e.checkedAt) < permissionTTL {
				c.mu.Unlock()
				return e.check, e.checkedAt
			}
		default:
			c.mu.Unlock()
			select {
			case <-e.done:
				return e.check, e.checkedAt
			case <-ctx.Done():
				return github.PermissionCheck{}, time.Time{}
			}
		}
	}
	if len(c.entries) >= permissionCacheSize {
		for k, e := range c.entries {
			select {
			case <-e.done:
				if now.Sub(e.checkedAt) >= permissionTTL {
					delete(c.entries, k)
				}
			default:
			}
		}
	}
	e := &permissionResult{done: make(chan struct{})}
	if len(c.entries) < permissionCacheSize {
		c.entries[key] = e
	}
	c.mu.Unlock()
	e.check = check()
	e.checkedAt = time.Now().UTC()
	close(e.done)
	// A check cut short (a timeout, a network failure) serves the requests
	// that waited for it but not the next ones: they ask GitHub again.
	if cutShort(e.check) {
		c.mu.Lock()
		if c.entries[key] == e {
			delete(c.entries, key)
		}
		c.mu.Unlock()
	}
	return e.check, e.checkedAt
}

func cutShort(check github.PermissionCheck) bool {
	for _, c := range check.Capabilities {
		if c.Reason == github.KindUnavailable {
			return true
		}
	}
	return false
}

type permissionView struct {
	Host       string  `json:"host"`
	Repository *string `json:"repository"`
	CheckedAt  string  `json:"checked_at"`
	// TokenKind is none, classic, app_installation, other or unknown.
	TokenKind    string               `json:"token_kind"`
	Scopes       []string             `json:"scopes"`
	Account      *string              `json:"account"`
	Installation *github.Installation `json:"installation"`
	Capabilities []github.Capability  `json:"capabilities"`
}

// everyCapability is a check whose capabilities all have one state and
// reason.
func everyCapability(state, reason string) github.PermissionCheck {
	check := github.PermissionCheck{TokenKind: github.TokenUnknown}
	for _, name := range github.Capabilities {
		check.Capabilities = append(check.Capabilities, github.Capability{Name: name, State: state, Reason: reason})
	}
	return check
}

// repositoryPermissions checks (or reuses the recent check of) client's
// credential for host on repository ("" for the token alone). A check that could not finish in
// time has every capability not_checked with github_unavailable.
func (s *Server) repositoryPermissions(ctx context.Context, host, repository string, client *github.Client, budget time.Duration) (github.PermissionCheck, time.Time) {
	sum := sha256.Sum256([]byte(client.BaseURL + "\x00" + client.Token))
	key := host + "\x00" + strings.ToLower(repository) + "\x00" + hex.EncodeToString(sum[:])
	check, at := s.permissions.get(ctx, key, func() github.PermissionCheck {
		// The check outlives a request that gives up waiting: its result
		// serves the next one.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
		defer cancel()
		return client.CheckPermissions(cctx, repository)
	})
	if at.IsZero() {
		check, at = everyCapability(github.StateNotChecked, github.KindUnavailable), time.Now().UTC()
	}
	return check, at
}

func permissionViewOf(host, repository string, check github.PermissionCheck, at time.Time) permissionView {
	v := permissionView{Host: host, Repository: optStr(repository), CheckedAt: at.UTC().Format(time.RFC3339), TokenKind: check.TokenKind,
		Scopes: check.Scopes, Account: optStr(check.Account), Installation: check.Installation, Capabilities: check.Capabilities}
	return v
}

// GET /admin/github-credentials/permissions?host=H&repository=OWNER/REPO:
// what the platform credential of an approved host may do, on the
// repository when one is given. Read-only requests to GitHub; nothing is
// recorded. Not audited: it changes nothing.
func (s *Server) adminGitHubPermissions(q *request) {
	if !onlyQuery(q, "host", "repository") {
		return
	}
	query := q.r.URL.Query()
	host := strings.ToLower(query.Get("host"))
	repository := query.Get("repository")
	if domain.ValidateHost(host) != nil || (query.Has("repository") && !repositoryForm.MatchString(repository)) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "host must be a Git host and repository OWNER/REPO", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	provider, err := s.store.ProviderForHost(ctx, host)
	if errors.Is(err, domain.ErrNotFound) {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "this host is not an approved Git provider", false)
		return
	}
	if err != nil {
		s.storeError(q, err)
		return
	}
	client, _ := s.inst.platform().Client(provider.Host, provider.APIURL)
	if client == nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "this host's GitHub API cannot be used (offline policy or API address)", false)
		return
	}
	wctx, wcancel := permissionWait(q)
	defer wcancel()
	check, at := s.repositoryPermissions(wctx, host, repository, client, permissionTimeout)
	q.w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(q.w, http.StatusOK, permissionViewOf(host, repository, check, at))
}

// permissionWait lets a request wait for a whole check.
func permissionWait(q *request) (context.Context, context.CancelFunc) {
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(permissionTimeout + storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(permissionTimeout + storeTimeout))
	return context.WithTimeout(q.r.Context(), permissionTimeout)
}

// credentialFileUnreadable is the reason nothing could be checked when the
// service cannot read its own platform credential file (the state the
// administrator's credential list shows).
const credentialFileUnreadable = "credential_file_unreadable"

// credentialCheck is what one credential may do on a project's repository.
type credentialCheck struct {
	// credential is whose it is: postgres.SourceCredentialPlatform,
	// SourceCredentialPersonal (the owner's token) or SourceCredentialNone
	// (no stored token: public repositories are read anonymously).
	credential string
	// token: there is a stored token and the service can read it.
	token bool
	check github.PermissionCheck
	// at is when GitHub was asked, zero when it was not.
	at time.Time
}

// projectCapability is one capability and whose credential does that work.
type projectCapability struct {
	github.Capability
	Credential string `json:"credential"`
}

// projectPermissionView is GET /projects/{id}/github-permissions. It holds
// no scope, account name or token kind: a manager is not the administrator
// of the platform token nor the owner of the personal one.
type projectPermissionView struct {
	Host       *string `json:"host"`
	Repository *string `json:"repository"`
	// UnavailableReason says why there is nothing to check (the capabilities
	// are then empty and GitHub was not asked).
	UnavailableReason *string `json:"unavailable_reason"`
	// CheckedAt is when GitHub was asked: the older time when two
	// credentials were checked, null when none was.
	CheckedAt    *string             `json:"checked_at"`
	Capabilities []projectCapability `json:"capabilities"`
}

// GET /projects/{id}/github-permissions (owner or manager): whether the
// credentials that do the project's GitHub work may do it on the project's
// repository. The host and repository come from the project alone.
func (s *Server) projectGitHubPermissions(q *request) {
	if !onlyQuery(q) {
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	p, err := s.store.GetProjectSummary(ctx, q.session.UserID, q.params[0])
	if err == nil && p.Role != postgres.RoleOwner && !domain.Role(p.Role).CanManage() {
		err = domain.ErrForbidden
	}
	if err != nil {
		s.storeError(q, err)
		return
	}
	view := projectPermissionView{Capabilities: []projectCapability{}}
	host, repository, ok := projectRepository(p.Source)
	if ok {
		view.Host, view.Repository = &host, &repository
		if ok, err = s.hasGitHubAPI(ctx, host); err != nil {
			s.storeError(q, err)
			return
		}
	}
	q.w.Header().Set("Cache-Control", "private, no-store")
	if !ok {
		view.UnavailableReason = optStr(findingissue.ReasonNotGitHub)
		writeJSON(q.w, http.StatusOK, view)
		return
	}
	// Whose credential reads the source is decided by the function the
	// project's own GitHub requests use, so the answer cannot differ.
	source, err := s.sourceGitHub(ctx, q.session.UserID, p.ID, host)
	if err != nil && !source.personal {
		s.storeError(q, err)
		return
	}
	platform := source.client
	if source.personal {
		platform, _ = s.platformGitHub(ctx, host)
	}
	wctx, wcancel := permissionWait(q)
	defer wcancel()
	var reads, writes credentialCheck
	var wg sync.WaitGroup
	wg.Go(func() { writes = s.platformCheck(wctx, host, repository, platform, source.personal) })
	if source.personal {
		wg.Go(func() { reads = s.personalCheck(wctx, host, repository, source.client, err) })
	}
	wg.Wait()
	if !source.personal {
		reads = writes
	}
	var at time.Time
	for _, c := range []credentialCheck{reads, writes} {
		if !c.at.IsZero() && (at.IsZero() || c.at.Before(at)) {
			at = c.at
		}
	}
	if !at.IsZero() {
		view.CheckedAt = optStr(at.UTC().Format(time.RFC3339))
	}
	for _, name := range github.Capabilities {
		c := credentialOf(name, reads, writes)
		view.Capabilities = append(view.Capabilities, projectCapability{Capability: c.check.Capability(name), Credential: c.credential})
	}
	writeJSON(q.w, http.StatusOK, view)
}

// credentialOf is the check of the credential that does the work of a
// capability: reads is the credential the project's source is read with,
// writes the platform's.
func credentialOf(capability string, reads, writes credentialCheck) credentialCheck {
	switch capability {
	case github.CapWritePullRequestComments, github.CapWriteIssues:
		return writes
	case github.CapReadCollaboratorPermission:
		// The commenter's role is read like the source (handleWebhookDelivery),
		// but a comment is a mention only of the platform account
		// (githubWebhook): without a platform token no mention is taken.
		if !writes.token {
			return writes
		}
	}
	return reads
}

// hasGitHubAPI reports whether host is an approved provider whose GitHub
// API this service may use.
func (s *Server) hasGitHubAPI(ctx context.Context, host string) (bool, error) {
	provider, err := s.store.ProviderForHost(ctx, host)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.inst.platform().APIAddress(provider.Host, provider.APIURL)
	return err == nil, nil
}

// platformCheck checks the platform credential. When it has no token and
// only writes with it (writesOnly), GitHub is not asked: nothing is written
// without a token.
func (s *Server) platformCheck(ctx context.Context, host, repository string, client *github.Client, writesOnly bool) credentialCheck {
	switch {
	case client == nil:
		reason := github.KindUnavailable
		if _, err := github.ReadPlatformCredentials(s.inst.platform().CredentialFile); err != nil {
			reason = credentialFileUnreadable
		}
		return credentialCheck{credential: postgres.SourceCredentialPlatform, check: everyCapability(github.StateNotChecked, reason)}
	case client.Token == "" && writesOnly:
		return credentialCheck{credential: postgres.SourceCredentialNone, check: everyCapability(github.StateMissing, github.ReasonNoCredential)}
	}
	c := credentialCheck{credential: postgres.SourceCredentialPlatform, token: client.Token != ""}
	if !c.token {
		c.credential = postgres.SourceCredentialNone
	}
	c.check, c.at = s.repositoryPermissions(ctx, host, repository, client, permissionTimeout)
	return c
}

// personalCheck checks the owner's personal token. err is why it cannot be
// used (sourceGitHub); the platform token never stands in for it, so what
// it would read is missing. A refused token is only reported here: the
// token's stored state is changed by the work that uses it.
func (s *Server) personalCheck(ctx context.Context, host, repository string, client *github.Client, err error) credentialCheck {
	c := credentialCheck{credential: postgres.SourceCredentialPersonal}
	switch {
	case errors.Is(err, errPersonalTokenOwnerDisabled), errors.Is(err, errPersonalTokenUnavailable):
		c.check = everyCapability(github.StateMissing, err.Error())
	case client == nil:
		c.check = everyCapability(github.StateNotChecked, github.KindUnavailable)
	default:
		c.check, c.at = s.repositoryPermissions(ctx, host, repository, client, permissionTimeout)
	}
	return c
}

// issueReasonOfPermission is the issue button's reason for a missing
// write_issues capability, in the words the creation itself uses.
func issueReasonOfPermission(reason string) string {
	switch reason {
	case github.ReasonIssuesDisabled:
		return findingissue.ReasonIssuesDisabled
	case github.ReasonArchived:
		return findingissue.ReasonArchived
	case github.KindNotFound, github.ReasonInstallationExcludes:
		return findingissue.ReasonNotFound
	case github.ReasonTokenRefused:
		return findingissue.ReasonUnauthorized
	case github.ReasonNoCredential:
		return findingissue.ReasonNoToken
	}
	return findingissue.ReasonForbidden
}

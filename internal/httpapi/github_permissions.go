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
)

// What the platform GitHub credential lets CODEYE do on a repository
// (GET /admin/github-credentials/permissions, docs/GITHUB.md#권한-확인),
// and the same check behind the finding's issue button. The check is live
// and read-only (github.Client.CheckPermissions); its result is kept for a
// short time per host, repository and token so that opening several cards
// or pressing again does not spend the platform account's rate limit, and
// every answer says when GitHub was asked. Nothing is stored.

// permissionTTL is how long one check's result is reused.
const permissionTTL = 30 * time.Second

// permissionTimeout bounds one whole check (a handful of GET requests) of
// the administrator's screen; issueCheckTimeout the check behind the issue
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

// repositoryPermissions checks (or reuses the recent check of) the
// platform credential of host on repository ("" for the token alone).
// client is the platform client of host. A check that could not finish in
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
		check = github.PermissionCheck{TokenKind: github.TokenUnknown}
		for _, name := range github.Capabilities {
			check.Capabilities = append(check.Capabilities, github.Capability{Name: name, State: github.StateNotChecked, Reason: github.KindUnavailable})
		}
		at = time.Now().UTC()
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
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(permissionTimeout + storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(permissionTimeout + storeTimeout))
	wctx, wcancel := context.WithTimeout(q.r.Context(), permissionTimeout)
	defer wcancel()
	check, at := s.repositoryPermissions(wctx, host, repository, client, permissionTimeout)
	q.w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(q.w, http.StatusOK, permissionViewOf(host, repository, check, at))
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

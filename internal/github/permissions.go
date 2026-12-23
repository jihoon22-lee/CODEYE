package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// What a GitHub credential lets CODEYE do on one repository, found
// with read-only requests (docs/GITHUB.md#권한-확인). Nothing here writes:
// a write capability is derived from what GitHub reports (the classic
// token's scopes, the repository's settings, a refused read), never tried.
// A capability GitHub does not let a token read about is unknown, and
// unknown is never granted.

// Capabilities, named after the GitHub calls CODEYE makes.
const (
	// CapReadRepository: GET /repos/{o}/{r} (Metadata), every analysis.
	CapReadRepository = "read_repository"
	// CapReadContents: the Git fetch of the analysis (Contents), checked
	// with GET /repos/{o}/{r}/commits.
	CapReadContents = "read_contents"
	// CapReadPullRequests: the pull-request analysis (Pull requests).
	CapReadPullRequests = "read_pull_requests"
	// CapWritePullRequestComments: the result comment of a pull request
	// (POST and PATCH of issue comments: Issues or Pull requests write).
	CapWritePullRequestComments = "write_pull_request_comments"
	// CapWriteIssues: an issue from a finding (POST /repos/{o}/{r}/issues).
	CapWriteIssues = "write_issues"
	// CapReadCollaboratorPermission: the webhook mention's check of the
	// commenter's role (GET /repos/{o}/{r}/collaborators/{u}/permission).
	CapReadCollaboratorPermission = "read_collaborator_permission"
)

// Capabilities lists every capability in the order they are reported.
var Capabilities = []string{CapReadRepository, CapReadContents, CapReadPullRequests, CapWritePullRequestComments, CapWriteIssues, CapReadCollaboratorPermission}

// Capability states.
const (
	StateGranted = "granted"
	StateMissing = "missing"
	// StateUnknown: GitHub does not tell (a fine-grained token's or an
	// installation token's write permissions, an empty repository).
	StateUnknown = "unknown"
	// StateNotChecked: the check stopped before it (no repository given, a
	// refused token, a rate limit, a network failure).
	StateNotChecked = "not_checked"
)

// Capability reasons besides the Error kinds (github_forbidden,
// github_not_found, github_rate_limited, github_unavailable,
// github_response_invalid, github_body_too_large), which name the answer of
// the request that decided the state.
const (
	ReasonReadSucceeded         = "read_request_succeeded"
	ReasonClassicScope          = "classic_scope"
	ReasonClassicScopeMissing   = "classic_scope_missing"
	ReasonPermissionsNotExposed = "token_permissions_not_exposed"
	ReasonIssuesDisabled        = "issues_disabled"
	ReasonArchived              = "repository_archived"
	ReasonRepositoryEmpty       = "repository_empty"
	ReasonNoCredential          = "no_credential"
	ReasonTokenRefused          = "token_refused"
	ReasonInstallationExcludes  = "installation_excludes_repository"
	ReasonRepositoryNotGiven    = "repository_not_given"
	ReasonAccountUnknown        = "account_unknown"
)

// Token kinds. The kind comes from GitHub's answers, never from the token
// text: a classic token (or OAuth token) is answered with an
// X-OAuth-Scopes header that lists its scopes; an installation token is
// refused GET /user and lists its repositories; any other token (a
// fine-grained one, or a classic one GitHub lists no scope for) is "other".
const (
	TokenNone            = "none"
	TokenClassic         = "classic"
	TokenAppInstallation = "app_installation"
	TokenOther           = "other"
	// TokenUnknown: the check stopped before GitHub said.
	TokenUnknown = "unknown"
)

// Capability is one capability's state and the reason for it.
type Capability struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// Installation is what an installation token's repository listing says.
type Installation struct {
	// RepositorySelection is all or selected ("" when GitHub left it out).
	RepositorySelection string `json:"repository_selection"`
	TotalCount          int    `json:"total_count"`
	// IncludesRepository: whether the checked repository is in the listing
	// (nil without a repository, or when the listing was not read whole).
	IncludesRepository *bool `json:"includes_repository"`
}

// PermissionCheck is the outcome of one check. It holds no token text.
type PermissionCheck struct {
	TokenKind string
	// Scopes are a classic token's scopes as GitHub lists them, nil for
	// other kinds.
	Scopes       []string
	Account      string
	Installation *Installation
	Capabilities []Capability
}

// Capability returns the named capability.
func (p PermissionCheck) Capability(name string) Capability {
	for _, c := range p.Capabilities {
		if c.Name == name {
			return c
		}
	}
	return Capability{Name: name, State: StateNotChecked, Reason: ReasonRepositoryNotGiven}
}

// scopeForm bounds a scope name GitHub lists (repo, read:org, admin:repo_hook).
var scopeForm = regexp.MustCompile(`^[a-z0-9_:]{1,64}$`)

// maxInstallationPages bounds the installation's repository listing.
const maxInstallationPages = 10

// stops reports whether err ends the check: the remaining requests would
// fail the same way (a rate limit, a network failure, an answer that is
// not GitHub's).
func stops(err error) bool {
	if err == nil {
		return false
	}
	switch KindOf(err) {
	case KindRateLimited, KindUnavailable, KindInvalid, KindTooLarge:
		return true
	}
	return false
}

// refused reports a read GitHub definitely refused: 403 without a rate
// limit, or 404 (GitHub answers 404 for a private resource a token may not
// see).
func refused(err error) bool {
	if err == nil {
		return false
	}
	k := KindOf(err)
	return k == KindForbidden || k == KindNotFound
}

func statusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// CheckPermissions finds what the client's token may do on repository
// (OWNER/REPO, "" for the token alone) with GET requests only. The caller
// bounds the time with ctx.
func (c *Client) CheckPermissions(ctx context.Context, repository string) PermissionCheck {
	out := PermissionCheck{TokenKind: TokenNone}
	caps := map[string]Capability{}
	set := func(name, state, reason string) {
		if _, done := caps[name]; !done {
			caps[name] = Capability{Name: name, State: state, Reason: reason}
		}
	}
	rest := func(state, reason string) {
		for _, n := range Capabilities {
			set(n, state, reason)
		}
	}
	finish := func() PermissionCheck {
		for _, n := range Capabilities {
			out.Capabilities = append(out.Capabilities, caps[n])
		}
		return out
	}

	if c.Token != "" {
		out.TokenKind = TokenUnknown
		var u User
		h, err := c.do(ctx, http.MethodGet, "/user", nil, &u)
		switch {
		case err == nil:
			if !ValidLogin(u.Login) {
				rest(StateNotChecked, KindInvalid)
				return finish()
			}
			out.Account = u.Login
			out.TokenKind = TokenOther
			// A classic token is one GitHub lists scopes for. An absent or
			// empty header says nothing documented about the token, so its
			// writes stay unknown rather than missing.
			var scopes []string
			for _, v := range h.Values("X-OAuth-Scopes") {
				for _, s := range strings.Split(v, ",") {
					if s = strings.TrimSpace(s); scopeForm.MatchString(s) && !slices.Contains(scopes, s) {
						scopes = append(scopes, s)
					}
				}
			}
			if len(scopes) > 0 {
				slices.Sort(scopes)
				out.TokenKind, out.Scopes = TokenClassic, scopes
			}
		case KindOf(err) == KindUnauthorized:
			rest(StateMissing, ReasonTokenRefused)
			return finish()
		case KindOf(err) == KindForbidden:
			// An installation token may not read GET /user; its listing says
			// which repositories it covers.
			inst, ierr := c.installation(ctx, repository)
			if ierr == nil {
				out.TokenKind = TokenAppInstallation
				out.Installation = &inst
				// Outside the installation the token writes nothing there; a
				// public repository may still be readable, which the reads
				// below ask GitHub.
				if inst.IncludesRepository != nil && !*inst.IncludesRepository {
					set(CapWritePullRequestComments, StateMissing, ReasonInstallationExcludes)
					set(CapWriteIssues, StateMissing, ReasonInstallationExcludes)
				}
			} else if stops(ierr) {
				rest(StateNotChecked, KindOf(ierr))
				return finish()
			}
		default:
			rest(StateNotChecked, KindOf(err))
			return finish()
		}
	}

	// Without a token nothing is written and no role is read, whatever the
	// repository answers.
	if out.TokenKind == TokenNone {
		set(CapWritePullRequestComments, StateMissing, ReasonNoCredential)
		set(CapWriteIssues, StateMissing, ReasonNoCredential)
		set(CapReadCollaboratorPermission, StateMissing, ReasonNoCredential)
	}
	// The token's scopes alone decide a write before any repository: a
	// classic token with neither repo nor public_repo writes nowhere.
	classicWrites := out.TokenKind == TokenClassic && !slices.Contains(out.Scopes, "repo") && !slices.Contains(out.Scopes, "public_repo")
	if repository == "" {
		if classicWrites {
			set(CapWritePullRequestComments, StateMissing, ReasonClassicScopeMissing)
			set(CapWriteIssues, StateMissing, ReasonClassicScopeMissing)
		}
		rest(StateNotChecked, ReasonRepositoryNotGiven)
		return finish()
	}

	path := repoPath(repository)
	var repo struct {
		Private   bool `json:"private"`
		Archived  bool `json:"archived"`
		HasIssues bool `json:"has_issues"`
	}
	if _, err := c.do(ctx, http.MethodGet, path, nil, &repo); err != nil {
		switch {
		case KindOf(err) == KindUnauthorized:
			rest(StateMissing, ReasonTokenRefused)
		case refused(err):
			// A repository the token cannot see cannot be read or written.
			rest(StateMissing, KindOf(err))
		default:
			rest(StateNotChecked, KindOf(err))
		}
		return finish()
	}
	set(CapReadRepository, StateGranted, ReasonReadSucceeded)

	// probe sends one read; false when the check must stop.
	probe := func(name, target string) (bool, error) {
		_, err := c.do(ctx, http.MethodGet, target, nil, nil)
		switch {
		case err == nil:
			set(name, StateGranted, ReasonReadSucceeded)
		case name == CapReadContents && statusOf(err) == http.StatusConflict:
			// GitHub answers 409 for the commits of an empty repository.
			set(name, StateUnknown, ReasonRepositoryEmpty)
		case refused(err):
			set(name, StateMissing, KindOf(err))
		case KindOf(err) == KindUnauthorized:
			// The token was refused during the check (revoked meanwhile).
			rest(StateMissing, ReasonTokenRefused)
			return false, err
		case stops(err):
			rest(StateNotChecked, KindOf(err))
			return false, err
		default:
			set(name, StateUnknown, KindOf(err))
		}
		return true, err
	}
	if ok, _ := probe(CapReadContents, path+"/commits?per_page=1"); !ok {
		return finish()
	}
	ok, pullsErr := probe(CapReadPullRequests, path+"/pulls?state=all&per_page=1")
	if !ok {
		return finish()
	}
	// The issue listing is read only to find a refused Issues permission;
	// it is not a capability of its own.
	var issuesErr error
	if repo.HasIssues {
		_, issuesErr = c.do(ctx, http.MethodGet, path+"/issues?state=all&per_page=1", nil, nil)
		switch {
		case issuesErr != nil && KindOf(issuesErr) == KindUnauthorized:
			rest(StateMissing, ReasonTokenRefused)
			return finish()
		case stops(issuesErr):
			rest(StateNotChecked, KindOf(issuesErr))
			return finish()
		}
	}
	switch {
	case out.TokenKind == TokenNone:
	case out.Account == "":
		set(CapReadCollaboratorPermission, StateNotChecked, ReasonAccountUnknown)
	default:
		if ok, _ := probe(CapReadCollaboratorPermission, path+"/collaborators/"+url.PathEscape(out.Account)+"/permission"); !ok {
			return finish()
		}
	}

	classicGrants := out.TokenKind == TokenClassic && (slices.Contains(out.Scopes, "repo") || (slices.Contains(out.Scopes, "public_repo") && !repo.Private))
	write := func(name string, extra func() (string, bool)) {
		if repo.Archived {
			set(name, StateMissing, ReasonArchived)
		}
		if extra != nil {
			if reason, ok := extra(); ok {
				set(name, StateMissing, reason)
			}
		}
		switch {
		case out.TokenKind == TokenClassic && classicGrants:
			set(name, StateGranted, ReasonClassicScope)
		case out.TokenKind == TokenClassic:
			set(name, StateMissing, ReasonClassicScopeMissing)
		default:
			set(name, StateUnknown, ReasonPermissionsNotExposed)
		}
	}
	write(CapWriteIssues, func() (string, bool) {
		if !repo.HasIssues {
			return ReasonIssuesDisabled, true
		}
		if refused(issuesErr) {
			return KindOf(issuesErr), true
		}
		return "", false
	})
	// A comment needs Issues or Pull requests write: missing only when the
	// token may read neither.
	write(CapWritePullRequestComments, func() (string, bool) {
		if refused(pullsErr) && repo.HasIssues && refused(issuesErr) {
			return KindOf(issuesErr), true
		}
		return "", false
	})
	return finish()
}

// installation reads an installation token's repository listing and
// whether repository is in it.
func (c *Client) installation(ctx context.Context, repository string) (Installation, error) {
	var out Installation
	next := "/installation/repositories?per_page=100"
	found := false
	whole := false
	for page := 0; page < maxInstallationPages; page++ {
		var batch struct {
			TotalCount          int    `json:"total_count"`
			RepositorySelection string `json:"repository_selection"`
			Repositories        []struct {
				FullName string `json:"full_name"`
			} `json:"repositories"`
		}
		h, err := c.do(ctx, http.MethodGet, next, nil, &batch)
		if err != nil {
			return Installation{}, err
		}
		if page == 0 {
			out.TotalCount, out.RepositorySelection = batch.TotalCount, batch.RepositorySelection
		}
		for _, r := range batch.Repositories {
			if strings.EqualFold(r.FullName, repository) {
				found = true
			}
		}
		if next = nextLink(h); next == "" {
			whole = true
			break
		}
	}
	if out.RepositorySelection != "all" && out.RepositorySelection != "selected" {
		out.RepositorySelection = ""
	}
	if repository != "" && (found || whole) {
		out.IncludesRepository = &found
	}
	return out, nil
}

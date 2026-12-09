package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// A web user's personal Git tokens (docs/GITHUB.md#개인-토큰, A128):
//
//	GET  /account/git-credentials               the caller's own entries
//	PUT  /account/git-credentials               {host, token}
//	POST /account/git-credentials/check         {host}
//	POST /account/git-credentials/remove        {host}
//	POST /admin/users/{id}/git-credentials/remove {host}  (administrator)
//
// A token is optional. Saved, it reads the Git source of the projects the
// caller owns on that host, and nothing else. The save asks the host's API
// who the token belongs to (GET /user, the platform token's check) and
// stores it only when the host answers for an account. The token is read
// from the request body only; no answer, log line, audit row or error text
// holds it, and the database never does.

// Personal token states of an entry as shown. valid and rejected are
// stored; none (no token) and unavailable (the row exists but this
// service cannot read the file entry, as after a restore on another
// machine) are what the service sees now.
const (
	personalNone        = "none"
	personalUnavailable = "unavailable"
)

type gitCredentialCheckView struct {
	Result    string    `json:"result"`
	CheckedAt time.Time `json:"checked_at"`
}

// gitCredentialView is one host on the caller's account screen.
type gitCredentialView struct {
	Host string `json:"host"`
	// State is none, valid, rejected or unavailable.
	State string `json:"state"`
	// Login is the GitHub account the token answered for (the caller's
	// own entry only).
	Login *string `json:"login"`
	// TokenKind is classic or fine_grained when the token's form says so.
	TokenKind *string                 `json:"token_kind"`
	LastCheck *gitCredentialCheckView `json:"last_check"`
	SavedAt   *time.Time              `json:"saved_at"`
	// CanSave: the host is one of the configured git_hosts.
	CanSave bool `json:"can_save"`
	// CheckAvailableAt is when the next save or re-check is allowed, null
	// when it is allowed now.
	CheckAvailableAt *time.Time `json:"check_available_at"`
	// PersonalFetchAvailable: the service's own agent can fetch with a
	// personal token now (marked by codeye up/start, heartbeat fresh, token
	// directory given). While false, runs that read with a personal token
	// wait with personal_token_not_available_on_node.
	PersonalFetchAvailable bool `json:"personal_fetch_available"`
}

type gitCredentialsView struct {
	Items []gitCredentialView `json:"items"`
	// PersonalFetchAvailable is gitCredentialView.PersonalFetchAvailable.
	PersonalFetchAvailable bool `json:"personal_fetch_available"`
}

// gitHosts are the configured git_hosts this service fetches from.
func (s *Server) gitHosts() []string {
	if s.inst == nil {
		return nil
	}
	return s.inst.platform().Hosts
}

func (s *Server) gitCredentialItems(q *request) (gitCredentialsView, error) {
	ctx, cancel := q.ctx()
	defer cancel()
	rows, err := s.store.GitCredentials(ctx, q.session.UserID)
	if err != nil {
		return gitCredentialsView{}, err
	}
	configured := s.gitHosts()
	byHost := map[string]postgres.GitCredential{}
	hosts := []string{}
	for _, h := range configured {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	for _, r := range rows {
		byHost[r.Host] = r
		if !slices.Contains(hosts, r.Host) {
			hosts = append(hosts, r.Host)
		}
	}
	sort.Strings(hosts)
	attempts, err := s.store.GitCredentialAttempts(ctx, q.session.UserID)
	if err != nil {
		return gitCredentialsView{}, err
	}
	available, err := s.store.PersonalFetchAvailable(ctx)
	if err != nil {
		return gitCredentialsView{}, err
	}
	file := s.personalFile(q.session.UserID)
	stored, _ := github.ReadUserCredentials(file)
	out := gitCredentialsView{Items: []gitCredentialView{}, PersonalFetchAvailable: available}
	for _, h := range hosts {
		it := gitCredentialView{Host: h, State: personalNone, CanSave: slices.Contains(configured, h) && file != "", PersonalFetchAvailable: available}
		if at, ok := attempts[h]; ok {
			if next := at.Add(githubCheckInterval); next.After(time.Now()) {
				it.CheckAvailableAt = &next
			}
		}
		if r, ok := byHost[h]; ok {
			it.State = r.State
			if e, has := stored[h]; !has || e.Source != github.SourcePersonal {
				it.State = personalUnavailable
			}
			login := r.Login
			it.Login, it.TokenKind = &login, r.TokenKind
			saved := r.UpdatedAt
			it.SavedAt = &saved
			it.LastCheck = &gitCredentialCheckView{Result: r.LastCheckResult, CheckedAt: r.CheckedAt}
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// personalFile is the caller's token file ("" without a state directory).
func (s *Server) personalFile(user string) string {
	if s.inst == nil {
		return ""
	}
	return github.UserCredentialFile(s.inst.platform().UserCredentialDir, user)
}

func (s *Server) listGitCredentials(q *request) {
	if !onlyQuery(q) {
		return
	}
	v, err := s.gitCredentialItems(q)
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, v)
}

// writeGitCredentialItem answers with host's entry as the list shows it. A
// host the list no longer shows (its token was just removed and it is not
// one of the configured git_hosts any more) is answered as an entry
// without a token that cannot be saved.
func (s *Server) writeGitCredentialItem(q *request, host string) {
	v, err := s.gitCredentialItems(q)
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	for _, it := range v.Items {
		if it.Host == host {
			writeJSON(q.w, http.StatusOK, it)
			return
		}
	}
	writeJSON(q.w, http.StatusOK, gitCredentialView{Host: host, State: personalNone, PersonalFetchAvailable: v.PersonalFetchAvailable})
}

// readHost decodes {"host": string} (plus token when withToken).
func readHostBody(q *request, withToken bool) (host, token string, ok bool) {
	body, ok := q.readBody()
	if !ok {
		return "", "", false
	}
	if withToken {
		var in struct {
			Host  string `json:"host"`
			Token string `json:"token"`
		}
		if domain.DecodeStrict(body, &in) == nil {
			host, token = strings.ToLower(in.Host), strings.TrimSpace(in.Token)
		}
		if host == "" || domain.ValidateHost(host) != nil || !github.ValidToken(token) {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", `body must be {"host": string, "token": string}; the token must be one line of printable characters`, false)
			return "", "", false
		}
		return host, token, true
	}
	var in struct {
		Host string `json:"host"`
	}
	if domain.DecodeStrict(body, &in) == nil {
		host = strings.ToLower(in.Host)
	}
	if host == "" || domain.ValidateHost(host) != nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", `body must be {"host": string}`, false)
		return "", "", false
	}
	return host, "", true
}

// probePersonal asks host's API who token belongs to, as the service start
// does for the platform token. It writes the refusal and returns ok false
// unless the host answered for an account.
func (s *Server) probePersonal(q *request, host, token string) (string, bool) {
	pctx, pcancel := q.ctx()
	provider, err := s.store.ProviderForHost(pctx, host)
	pcancel()
	if err != nil {
		writeError(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "the provider of this host is not registered, so the token could not be checked; nothing was saved", true)
		return "", false
	}
	platform := s.inst.platform()
	probe := instance.ProbeGitHub(q.r.Context(), platform.CABundle, host, provider.APIURL, platform.PublicAPI, token)
	switch {
	case probe.Reason == checkTokenRefused:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_TOKEN_REFUSED", "GitHub refused the token; nothing was saved", false)
	case probe.Reason == github.KindForbidden:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_FORBIDDEN", "GitHub did not allow the token to read its account; nothing was saved", false)
	case probe.Reason == github.KindRateLimited:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "GITHUB_RATE_LIMITED", "the GitHub API rate limit is exhausted; nothing was saved", true)
	case probe.Reason != "" || probe.Login == "":
		writeError(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "the GitHub API could not be reached or answered unexpectedly; the token was not checked and nothing was saved", true)
	default:
		return probe.Login, true
	}
	return "", false
}

// PUT /account/git-credentials {host, token}
func (s *Server) saveGitCredential(q *request) {
	host, token, ok := readHostBody(q, true)
	if !ok {
		return
	}
	file := s.personalFile(q.session.UserID)
	if file == "" {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "personal tokens need the service's state directory", false)
		return
	}
	if !slices.Contains(s.gitHosts(), host) {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "this host is not one of the configured git_hosts", false)
		return
	}
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(githubCheckTimeout + 4*storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(githubCheckTimeout + 4*storeTimeout))
	ctx, cancel := q.ctx()
	err := s.store.ReserveGitCredentialSave(ctx, q.session.UserID, host, githubCheckInterval)
	cancel()
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	login, ok := s.probePersonal(q, host, token)
	if !ok {
		return
	}
	var previous github.Credential
	var had bool
	err = github.UpdateUserCredentials(file, func(c github.PlatformCredentials) (bool, error) {
		previous, had = c[host]
		c[host] = github.Credential{SchemaVersion: github.CredentialSchema, Host: host, Token: token, Source: github.SourcePersonal, Login: login}
		return true, nil
	})
	if err != nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the personal token file cannot be written; nothing was saved", false)
		return
	}
	sctx, scancel := q.ctx()
	defer scancel()
	if _, err := s.store.SaveGitCredential(sctx, q.session.UserID, host, login, postgres.TokenKind(token)); err != nil {
		// No token without its row and audit row: put the earlier entry back.
		if rerr := github.UpdateUserCredentials(file, func(c github.PlatformCredentials) (bool, error) {
			if had {
				c[host] = previous
			} else {
				delete(c, host)
			}
			return true, nil
		}); rerr != nil {
			s.log.Error("a personal token saved without its row could not be undone", "host", host, "error", rerr.Error())
		}
		s.githubCredentialError(q, err)
		return
	}
	s.writeGitCredentialItem(q, host)
}

// POST /account/git-credentials/check {host}: GET /user with the stored
// token once more, at most once a minute per host.
func (s *Server) checkGitCredential(q *request) {
	host, _, ok := readHostBody(q, false)
	if !ok {
		return
	}
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(githubCheckTimeout + 3*storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(githubCheckTimeout + 3*storeTimeout))
	ctx, cancel := q.ctx()
	err := s.store.ReserveGitCredentialCheck(ctx, q.session.UserID, host, githubCheckInterval)
	cancel()
	if errors.Is(err, domain.ErrNotFound) {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "no personal token is saved for this host", false)
		return
	}
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	token, err := github.UserHostToken(s.personalFile(q.session.UserID), host)
	if err != nil {
		writeError(q.w, q.r, http.StatusConflict, "GIT_PERSONAL_TOKEN_UNAVAILABLE", "the personal token cannot be read on this service; save it again or remove it", false)
		return
	}
	result, login := github.KindUnavailable, ""
	pctx, pcancel := q.ctx()
	provider, perr := s.store.ProviderForHost(pctx, host)
	pcancel()
	if perr == nil {
		platform := s.inst.platform()
		probe := instance.ProbeGitHub(q.r.Context(), platform.CABundle, host, provider.APIURL, platform.PublicAPI, token)
		switch {
		case probe.Reason == "" && probe.Login != "":
			result, login = checkValid, probe.Login
		case probe.Reason == checkTokenRefused || probe.Reason == "token_invalid":
			result = checkTokenRefused
		case strings.HasPrefix(probe.Reason, "github_"):
			result = probe.Reason
		}
	}
	rctx, rcancel := q.ctx()
	defer rcancel()
	if _, err := s.store.RecordGitCredentialCheck(rctx, q.session.UserID, host, result, login); err != nil {
		s.githubCredentialError(q, err)
		return
	}
	s.writeGitCredentialItem(q, host)
}

// POST /account/git-credentials/remove {host}: the caller's way back to
// the platform token for their projects on that host.
func (s *Server) removeGitCredential(q *request) {
	host, _, ok := readHostBody(q, false)
	if !ok {
		return
	}
	if s.removePersonal(q, postgres.UserPrincipal(q.session.UserID), q.session.UserID, host) {
		s.writeGitCredentialItem(q, host)
	}
}

// POST /admin/users/{id}/git-credentials/remove {host}: an administrator
// removes another account's token (a disabled owner's, so that the owner's
// projects read with the platform token again). The administrator never
// reads it; the answer says only that it is gone.
func (s *Server) adminRemoveGitCredential(q *request) {
	host, _, ok := readHostBody(q, false)
	if !ok {
		return
	}
	if s.removePersonal(q, q.principal(), q.params[0], host) {
		writeJSON(q.w, http.StatusOK, map[string]any{"user_id": q.params[0], "host": host, "removed": true})
	}
}

// removePersonal deletes user's row for host and the file entry. The file
// entry goes first; if the row cannot be removed it is put back.
func (s *Server) removePersonal(q *request, by postgres.Principal, user, host string) bool {
	file := s.personalFile(user)
	var previous github.Credential
	var had bool
	if file != "" {
		err := github.UpdateUserCredentials(file, func(c github.PlatformCredentials) (bool, error) {
			previous, had = c[host]
			delete(c, host)
			return had, nil
		})
		if err != nil {
			writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the personal token file cannot be written; nothing was removed", false)
			return false
		}
	}
	ctx, cancel := q.ctx()
	defer cancel()
	if _, err := s.store.RemoveGitCredential(ctx, by, user, host); err != nil {
		if had {
			if rerr := github.UpdateUserCredentials(file, func(c github.PlatformCredentials) (bool, error) {
				c[host] = previous
				return true, nil
			}); rerr != nil {
				s.log.Error("a personal token whose row could not be removed could not be put back", "host", host, "error", rerr.Error())
			}
		}
		if errors.Is(err, domain.ErrNotFound) {
			writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "no personal token is saved for this host", false)
			return false
		}
		s.githubCredentialError(q, err)
		return false
	}
	return true
}

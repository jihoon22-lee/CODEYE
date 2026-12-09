package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// The platform token an administrator saves in the web instead of editing
// the service configuration (docs/GITHUB.md#플랫폼-github-계정):
//
//	PUT  /admin/github-credentials/token        {host, token}
//	POST /admin/github-credentials/token/remove {host}
//
// The save asks the host's API who the token belongs to (GET /user, the
// request of the service start) and stores it only when the host answers
// for an account; a refused token and an unreachable host both leave
// everything as it was. The stored entry is marked as saved by an
// administrator, which the service start keeps when the configuration
// supplies no token for the host. The token is read from the request body
// only; no answer, log line, audit row or error text holds it.

// adminTokenState is the host's state if an administrator may save a token
// for it, or writes the refusal and returns nil.
func (s *Server) adminTokenState(q *request, host string) *instance.GitHubCredentialState {
	if s.inst == nil || s.inst.GitHubCredentials == nil || s.inst.StateDir == "" {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the GitHub credentials are managed on the service machine (codeye status)", false)
		return nil
	}
	states, err := s.inst.GitHubCredentials.States()
	if err != nil {
		s.githubCredentialError(q, err)
		return nil
	}
	for i := range states {
		if states[i].Host == host {
			return &states[i]
		}
	}
	writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "this host is not one of the configured git_hosts", false)
	return nil
}

func (s *Server) writeGitHubItem(q *request, host string) {
	ctx, cancel := q.ctx()
	defer cancel()
	v, err := s.githubCredentialItems(ctx, q)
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
	writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "this host is not one of the configured git_hosts", false)
}

func (s *Server) adminSaveGitHubToken(q *request) {
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Host  string `json:"host"`
		Token string `json:"token"`
	}
	host := ""
	if domain.DecodeStrict(body, &in) == nil {
		host, in.Token = strings.ToLower(in.Host), strings.TrimSpace(in.Token)
	}
	if host == "" || domain.ValidateHost(host) != nil || !github.ValidToken(in.Token) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", `body must be {"host": string, "token": string}; the token must be one line of printable characters`, false)
		return
	}
	state := s.adminTokenState(q, host)
	if state == nil {
		return
	}
	if !state.GitHost {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "this host is not one of the configured git_hosts", false)
		return
	}
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(githubCheckTimeout + 4*storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(githubCheckTimeout + 4*storeTimeout))
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.ReserveGitHubCheck(ctx, q.principal(), host, githubCheckInterval); err != nil {
		s.githubCredentialError(q, err)
		return
	}
	pctx, pcancel := q.ctx()
	provider, err := s.store.ProviderForHost(pctx, host)
	pcancel()
	if err != nil {
		writeError(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "the provider of this host is not registered, so the token could not be checked; nothing was saved", true)
		return
	}
	platform := s.inst.platform()
	probe := instance.ProbeGitHub(q.r.Context(), platform.CABundle, host, provider.APIURL, platform.PublicAPI, in.Token)
	switch {
	case probe.Reason == "token_refused":
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_TOKEN_REFUSED", "GitHub refused the token; nothing was saved", false)
		return
	case probe.Reason == github.KindForbidden:
		writeError(q.w, q.r, http.StatusUnprocessableEntity, "GITHUB_FORBIDDEN", "GitHub did not allow the token to read its account; nothing was saved", false)
		return
	case probe.Reason == github.KindRateLimited:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "GITHUB_RATE_LIMITED", "the GitHub API rate limit is exhausted; nothing was saved", true)
		return
	case probe.Reason != "" || probe.Login == "":
		writeError(q.w, q.r, http.StatusBadGateway, "GITHUB_UNAVAILABLE", "the GitHub API could not be reached or answered unexpectedly; the token was not checked and nothing was saved", true)
		return
	}
	path := github.PlatformCredentialFile(s.inst.StateDir)
	var previous github.Credential
	var had bool
	err = github.UpdatePlatformCredentials(path, func(c github.PlatformCredentials) (bool, error) {
		previous, had = c[host]
		c[host] = github.Credential{SchemaVersion: github.CredentialSchema, Host: host, Token: in.Token, Source: github.SourceAdministrator, Login: probe.Login}
		return true, nil
	})
	if err != nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the stored credential file cannot be read or written; nothing was saved", false)
		return
	}
	rctx, rcancel := q.ctx()
	defer rcancel()
	if err := s.store.RecordGitHubTokenSaved(rctx, q.principal(), host, probe.Login); err != nil {
		// No save without its audit row: put the earlier entry back (no
		// file when there was none).
		if rerr := github.UpdatePlatformCredentials(path, func(c github.PlatformCredentials) (bool, error) {
			if had {
				c[host] = previous
			} else {
				delete(c, host)
			}
			return true, nil
		}); rerr != nil {
			s.log.Error("the platform token saved without its audit row could not be undone", "host", host, "error", rerr.Error())
		}
		s.githubCredentialError(q, err)
		return
	}
	s.writeGitHubItem(q, host)
}

func (s *Server) adminRemoveGitHubToken(q *request) {
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Host string `json:"host"`
	}
	host := strings.ToLower(in.Host)
	if domain.DecodeStrict(body, &in) != nil || domain.ValidateHost(strings.ToLower(in.Host)) != nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", `body must be {"host": string}`, false)
		return
	}
	host = strings.ToLower(in.Host)
	state := s.adminTokenState(q, host)
	if state == nil {
		return
	}
	if !state.Administrator {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "no token saved by an administrator for this host; a token from the configuration is removed there", false)
		return
	}
	path := github.PlatformCredentialFile(s.inst.StateDir)
	var previous github.Credential
	removed := false
	err := github.UpdatePlatformCredentials(path, func(c github.PlatformCredentials) (bool, error) {
		cur, ok := c[host]
		if !ok || cur.Source != github.SourceAdministrator {
			return false, nil
		}
		previous, removed = cur, true
		delete(c, host)
		return true, nil
	})
	if err != nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the stored credential file cannot be read or written; nothing was removed", false)
		return
	}
	if !removed {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "no token saved by an administrator for this host", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.RecordGitHubTokenRemoved(ctx, q.principal(), host); err != nil {
		if rerr := github.UpdatePlatformCredentials(path, func(c github.PlatformCredentials) (bool, error) {
			c[host] = previous
			return true, nil
		}); rerr != nil {
			s.log.Error("the platform token removed without its audit row could not be put back", "host", host, "error", rerr.Error())
		}
		s.githubCredentialError(q, err)
		return
	}
	s.writeGitHubItem(q, host)
}

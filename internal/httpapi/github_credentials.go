package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The platform GitHub credentials of the installation as the administrator
// sees them (GET /admin/github-credentials) and the re-check of one host
// (POST /admin/github-credentials/check). The states are those of
// `codeye status` and `codeye doctor` (instance.GitHubCredentialStates);
// the last check is the structured result of GET /user with the stored
// token, recorded by the service start and by re-checks. No token, and no
// part of one, is ever in an answer.

// GitHubCredentialSource reads the installation's credential states. It is
// present only on a controller managing its local installation.
type GitHubCredentialSource interface {
	States() ([]instance.GitHubCredentialState, error)
}

// githubCheckInterval is how often an administrator may re-check one host.
const githubCheckInterval = time.Minute

// githubCheckTimeout bounds the re-check's one GitHub request (as at start).
const githubCheckTimeout = 15 * time.Second

// Check results (github_credential_checks.result) besides the github_* kinds.
const (
	checkValid        = "valid"
	checkTokenRefused = "token_refused"
	checkNoCredential = "no_credential"
)

type githubCheckView struct {
	Result    string    `json:"result"`
	CheckedAt time.Time `json:"checked_at"`
	// CheckedBy is "start" (the service start) or "administrator".
	CheckedBy         string  `json:"checked_by"`
	CheckedByUserID   *string `json:"checked_by_user_id"`
	CheckedByUsername *string `json:"checked_by_username"`
}

type githubCredentialView struct {
	Host string `json:"host"`
	// Kind is the approved provider's kind (github, ghes); null when the
	// host is not an approved provider.
	Kind   *string `json:"kind"`
	State  string  `json:"state"`
	Reason *string `json:"reason"`
	// TokenFile is "ok" or why the configured token file cannot be used;
	// null without a token_file setting.
	TokenFile *string `json:"token_file"`
	// Source names the token source: "env NAME", "file PATH", "stored", or
	// "administrator" for a token an administrator saved in the web.
	Source string `json:"source"`
	// ConfigSource is the configured source ("env NAME", "file PATH") that
	// replaces an administrator-saved token at a start that supplies one.
	ConfigSource *string `json:"config_source"`
	// CanSave: the host is one of the git_hosts, so a token may be saved.
	CanSave bool `json:"can_save"`
	// CanRemove: the stored token was saved by an administrator.
	CanRemove bool `json:"can_remove"`
	// Account is the GitHub login the last valid check reported.
	Account   *string          `json:"account"`
	LastCheck *githubCheckView `json:"last_check"`
	// CanCheck: a token is stored, so a re-check has something to send.
	CanCheck bool `json:"can_check"`
	// PersonalTokens is how many web users keep a personal token for the
	// host (A128): all an administrator sees of them.
	PersonalTokens int `json:"personal_tokens"`
	// CheckAvailableAt is when the next re-check is accepted (null: now).
	CheckAvailableAt *time.Time `json:"check_available_at"`
}

type githubCredentialsView struct {
	// Managed is false on a controller that does not manage its local
	// installation: the states are then shown by codeye status on the
	// service machine.
	Managed              bool                   `json:"managed"`
	CheckIntervalSeconds int                    `json:"check_interval_seconds"`
	Items                []githubCredentialView `json:"items"`
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Server) githubCredentialItems(ctx context.Context, q *request) (githubCredentialsView, error) {
	out := githubCredentialsView{CheckIntervalSeconds: int(githubCheckInterval.Seconds()), Items: []githubCredentialView{}}
	if s.inst == nil || s.inst.GitHubCredentials == nil {
		return out, nil
	}
	out.Managed = true
	states, err := s.inst.GitHubCredentials.States()
	if err != nil {
		return out, err
	}
	checks, err := s.store.GitHubChecks(ctx, q.principal())
	if err != nil {
		return out, err
	}
	provs, err := s.store.ListProvidersBy(ctx, q.principal())
	if err != nil {
		return out, err
	}
	personal, err := s.store.GitCredentialCounts(ctx, q.principal())
	if err != nil {
		return out, err
	}
	kinds := map[string]string{}
	for _, p := range provs {
		kinds[p.Host] = p.Kind
	}
	for _, st := range states {
		it := githubCredentialView{Host: st.Host, State: st.State, Reason: optStr(st.Reason), TokenFile: optStr(st.TokenFile), Source: st.Source,
			ConfigSource: optStr(st.ConfigSource), CanSave: st.GitHost, CanRemove: st.Administrator,
			CanCheck: st.State == instance.GitHubConfigured || st.State == instance.GitHubStoredUnchecked, PersonalTokens: personal[st.Host]}
		if k, ok := kinds[st.Host]; ok {
			it.Kind = &k
		}
		// A check outlives its token (a host dropped from the configuration, a
		// start given no token after a refusal, a restored database): a valid
		// result and its account are shown only while a token is stored; a
		// refusal stays, since it explains why the token is gone.
		if c, ok := checks[st.Host]; ok && (it.CanCheck || c.Result != checkValid) {
			if c.CheckedAt != nil && c.Result != "" {
				v := &githubCheckView{Result: c.Result, CheckedAt: *c.CheckedAt, CheckedBy: "start", CheckedByUserID: c.CheckedBy, CheckedByUsername: c.CheckedByUsername}
				if c.CheckedBy != nil {
					v.CheckedBy = "administrator"
				}
				it.LastCheck = v
				if c.Result == checkValid {
					it.Account = optStr(c.Login)
				}
			}
			if next := c.AttemptedAt.Add(githubCheckInterval); next.After(time.Now()) {
				it.CheckAvailableAt = &next
			}
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (s *Server) adminGitHubCredentials(q *request) {
	if !onlyQuery(q) {
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	v, err := s.githubCredentialItems(ctx, q)
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, v)
}

func (s *Server) githubCredentialError(q *request, err error) {
	if errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrInvalid) {
		s.storeError(q, err)
		return
	}
	var throttled *postgres.ThrottledError
	if errors.As(err, &throttled) {
		secs := throttled.RetryAfterSeconds()
		q.w.Header().Set("Retry-After", itoa(secs))
		writeErrorDetails(q.w, q.r, http.StatusTooManyRequests, "RATE_LIMITED", "this host was checked a moment ago; retry later", true, map[string]any{"retry_after_seconds": secs})
		return
	}
	writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "cannot read the installation's GitHub credentials", true)
}

// POST /admin/github-credentials/check {host}: the check of the service
// start once more (GET /user with the stored token), at most once a minute
// per host. The answer is the host's item with the new last_check.
func (s *Server) adminCheckGitHubCredential(q *request) {
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Host string `json:"host"`
	}
	if domain.DecodeStrict(body, &in) != nil || domain.ValidateHost(strings.ToLower(in.Host)) != nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", `body must be {"host": string}`, false)
		return
	}
	host := strings.ToLower(in.Host)
	if s.inst == nil || s.inst.GitHubCredentials == nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "the GitHub credentials are managed on the service machine (codeye status)", false)
		return
	}
	states, err := s.inst.GitHubCredentials.States()
	if err != nil {
		s.githubCredentialError(q, err)
		return
	}
	var state *instance.GitHubCredentialState
	for i := range states {
		if states[i].Host == host {
			state = &states[i]
		}
	}
	if state == nil {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "no platform credential is configured or stored for this host", false)
		return
	}
	if state.State != instance.GitHubConfigured && state.State != instance.GitHubStoredUnchecked {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "no stored token to check for this host; supply one and run codeye up", false)
		return
	}
	// The reservation, the GitHub request and the record may together take
	// longer than the server's general deadlines (each is bounded on its own).
	rc := http.NewResponseController(q.w)
	_ = rc.SetReadDeadline(time.Now().Add(githubCheckTimeout + 3*storeTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(githubCheckTimeout + 3*storeTimeout))
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.ReserveGitHubCheck(ctx, q.principal(), host, githubCheckInterval); err != nil {
		s.githubCredentialError(q, err)
		return
	}
	result, login := s.checkGitHub(q.r.Context(), host)
	rctx, rcancel := q.ctx()
	defer rcancel()
	if err := s.store.RecordGitHubCheck(rctx, q.principal(), host, result, login); err != nil {
		s.githubCredentialError(q, err)
		return
	}
	v, err := s.githubCredentialItems(rctx, q)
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
	writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "no platform credential is configured or stored for this host", false)
}

// checkGitHub sends the start's check: GET /user with the stored token of
// host. The result is valid, token_refused, a github_* kind, or
// no_credential when no token is stored after all. The provider's API
// address must be read (as at start): without it the check is
// github_unavailable, not a request to another address. A login of another
// form than an account login is github_response_invalid (Client.User).
func (s *Server) checkGitHub(ctx context.Context, host string) (result, login string) {
	pctx, pcancel := context.WithTimeout(ctx, storeTimeout)
	p, err := s.store.ProviderForHost(pctx, host)
	pcancel()
	if err != nil {
		return github.KindUnavailable, ""
	}
	client, _ := s.inst.platform().Client(host, p.APIURL)
	if client == nil {
		return github.KindUnavailable, ""
	}
	if client.Token == "" {
		return checkNoCredential, ""
	}
	cctx, cancel := context.WithTimeout(ctx, githubCheckTimeout)
	defer cancel()
	user, err := client.User(cctx)
	switch kind := github.KindOf(err); {
	case err == nil:
		return checkValid, user.Login
	case kind == github.KindUnauthorized:
		return checkTokenRefused, ""
	default:
		return kind, ""
	}
}

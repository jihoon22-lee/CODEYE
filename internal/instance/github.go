package instance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// GitHub configures installation credentials. Each token_env entry binds the
// name of an operator-supplied environment variable to one configured Git
// host; each token_file entry binds the absolute path of a file only the
// service account can read (a service started by systemd has no shell
// environment). When both are given for a host the variable is tried first.
type GitHub struct {
	Enabled   *bool             `json:"enabled,omitempty"`
	TokenEnv  map[string]string `json:"token_env,omitempty"`
	TokenFile map[string]string `json:"token_file,omitempty"`
}

func (g GitHub) On() bool { return g.Enabled == nil || *g.Enabled }

var tokenEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// maxEnvNameLength is the longest variable name accepted; a real token is
// longer and a name of this length is not plausible.
const maxEnvNameLength = 64

// tokenPrefixes begin the tokens of GitHub and the common Git hosts.
var tokenPrefixes = []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "xoxb-"}

// LooksLikeToken reports a configured "variable name" that is a token (or
// too long to be a name). Such a value is never printed.
func LooksLikeToken(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range tokenPrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return len(name) > maxEnvNameLength
}

// errTokenInEnvName is the validation error for a token pasted where a
// variable name belongs; it does not repeat the value.
var errTokenInEnvName = errors.New("github.token_env holds an environment variable NAME (for example CODEYE_PLATFORM_GITHUB_TOKEN), not a token: put the token in that variable or in a file named by github.token_file; the value is not repeated here")

// safeEnvName is name for messages: a value that looks like a token is not
// shown.
func safeEnvName(name string) string {
	if LooksLikeToken(name) {
		return "(an invalid name)"
	}
	return name
}

func (g GitHub) validate(hosts map[string]bool) error {
	for host, name := range g.TokenEnv {
		if LooksLikeToken(name) {
			return errTokenInEnvName
		}
		if !hosts[host] || !tokenEnvName.MatchString(name) {
			return domain.ErrInvalid
		}
	}
	for host, path := range g.TokenFile {
		if !hosts[host] || !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return domain.ErrInvalid
		}
	}
	return nil
}

// GitHubSetup describes one host's configured platform connection. Detail,
// when set, says what to do about Reason; it never contains a token.
type GitHubSetup struct {
	Host   string
	Login  string
	Reason string
	Detail string
}

// Reasons that mean no token was supplied on this start (as opposed to a
// token that was supplied and rejected).
const (
	ReasonTokenEnvEmpty       = "token_env_empty"
	ReasonTokenFileMissing    = "token_file_missing"
	ReasonTokenFileUnreadable = "token_file_unreadable"
	ReasonTokenFileMode       = "token_file_mode"
	ReasonTokenFileEmpty      = "token_file_empty"
)

// NoTokenSupplied reports whether reason says this start received no
// usable token from the configured source.
func NoTokenSupplied(reason string) bool {
	switch reason {
	case ReasonTokenEnvEmpty, ReasonTokenFileMissing, ReasonTokenFileUnreadable, ReasonTokenFileMode, ReasonTokenFileEmpty:
		return true
	}
	return false
}

const maxTokenFileBytes = 4096

// ReadTokenFile reads a platform token from path. The file must be a regular
// file that group and others cannot access. On failure the reason is one of
// the ReasonTokenFile* codes and detail says how to fix it; the token is
// never part of either.
func ReadTokenFile(path string) (token, reason, detail string) {
	// A FIFO or device would block the open or the read forever, and a
	// symbolic link would make the mode check apply to another file.
	lst, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", ReasonTokenFileMissing, fmt.Sprintf("the token file %s does not exist; create it (mode 0600) with the token as its only content", path)
		}
		return "", ReasonTokenFileUnreadable, fmt.Sprintf("the token file %s cannot be examined by the service account; make it readable by that account only (chown, chmod 600)", path)
	}
	if !lst.Mode().IsRegular() {
		return "", ReasonTokenFileUnreadable, fmt.Sprintf("%s is not a regular file (a link, directory, pipe or device is refused); point github.token_file at the file itself", path)
	}
	f, err := openTokenFile(path)
	if err != nil {
		return "", ReasonTokenFileUnreadable, fmt.Sprintf("the token file %s cannot be opened by the service account; make it readable by that account only (chown, chmod 600)", path)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", ReasonTokenFileUnreadable, fmt.Sprintf("%s is not a regular file; point github.token_file at the file itself", path)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return "", ReasonTokenFileMode, fmt.Sprintf("the token file %s is accessible by group or others (mode %04o); run chmod 600 %s", path, st.Mode().Perm(), path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxTokenFileBytes+1))
	if err != nil || len(raw) > maxTokenFileBytes {
		return "", ReasonTokenFileUnreadable, fmt.Sprintf("the token file %s cannot be read or is larger than %d bytes; it holds only the token", path, maxTokenFileBytes)
	}
	token = strings.TrimSpace(string(raw))
	if token == "" {
		return "", ReasonTokenFileEmpty, fmt.Sprintf("the token file %s is empty; write the token into it", path)
	}
	return token, "", ""
}

// SetupGitHub resolves an explicitly configured token for host. Public
// GitHub is skipped offline even if previously listed in the configuration.
func SetupGitHub(ctx context.Context, cfg *Config, host, apiURL string) (GitHubSetup, *github.Credential) {
	st := GitHubSetup{Host: host}
	if !cfg.GitHub.On() || !github.HostAllowed(host, cfg.Offline, cfg.GitHosts) {
		st.Reason = "disabled"
		return st, nil
	}
	envName, file := cfg.GitHub.TokenEnv[host], cfg.GitHub.TokenFile[host]
	if envName == "" && file == "" {
		st.Reason = "no_token"
		return st, nil
	}
	var token string
	if envName != "" && !LooksLikeToken(envName) {
		token = strings.TrimSpace(os.Getenv(envName))
		if token == "" {
			st.Reason = ReasonTokenEnvEmpty
			st.Detail = fmt.Sprintf("the variable %s is empty in this process; a service started by systemd does not see the shell's variables (use github.token_file)", safeEnvName(envName))
		}
	}
	if token == "" && file != "" {
		var reason, detail string
		if token, reason, detail = ReadTokenFile(file); token == "" {
			st.Reason, st.Detail = reason, detail
		}
	}
	if token == "" {
		return st, nil
	}
	st.Reason, st.Detail = "", ""
	probe := ProbeGitHub(ctx, cfg.CABundle, host, apiURL, github.APIBase(), token)
	st.Login, st.Reason = probe.Login, probe.Reason
	if !probe.Usable {
		return st, nil
	}
	return st, &github.Credential{SchemaVersion: github.CredentialSchema, Host: host, Token: token, Source: github.SourcePlatform, Login: st.Login}
}

// GitHubProbe is the outcome of asking a host's API who a token belongs to.
type GitHubProbe struct {
	// Login is the account when GitHub answered; Reason is "" then, else why
	// not (token_invalid, api_not_configured, token_refused, or a github_*
	// kind).
	Login, Reason string
	// Usable: the token is worth storing. False for a token of an invalid
	// form, an API address that is not configured and a token GitHub refused;
	// true for a valid token and when GitHub could not be asked (the token is
	// kept, unchecked, as at start).
	Usable bool
}

// ProbeGitHub is the check of the service start and of an administrator's
// saved token: GET /user on the host's API with token. publicAPI is the API
// address of github.com when the provider has none of its own (tests point
// it at a fake). The token is not part of the result.
func ProbeGitHub(ctx context.Context, caBundle, host, apiURL, publicAPI, token string) GitHubProbe {
	if !github.ValidToken(token) {
		return GitHubProbe{Reason: "token_invalid"}
	}
	base, err := github.ProviderAPI(host, apiURL)
	if err != nil {
		return GitHubProbe{Reason: "api_not_configured"}
	}
	if host == github.Host && apiURL == "" {
		base = publicAPI
	}
	client, err := github.NewWithCA(base, token, caBundle)
	if err != nil {
		return GitHubProbe{Reason: "github_unavailable"}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	user, err := client.User(probeCtx)
	switch kind := github.KindOf(err); {
	case err == nil:
		return GitHubProbe{Login: user.Login, Usable: true}
	case kind == github.KindUnauthorized:
		return GitHubProbe{Reason: "token_refused"}
	default:
		return GitHubProbe{Reason: kind, Usable: true}
	}
}

package instance

import (
	"slices"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// GitHub credential states shown by `codeye status` and `codeye doctor`.
const (
	// GitHubConfigured: the credential file of the installation holds a
	// token for the host.
	GitHubConfigured = "configured"
	// GitHubStoredUnchecked: the credential file holds a token an earlier
	// start stored; the latest start was given no token, kept it and did not
	// check it. Remove the host or its token setting, or set
	// github.enabled false, to drop it.
	GitHubStoredUnchecked = "stored_unchecked"
	// GitHubMissing: a token source is configured but no token is stored.
	GitHubMissing = "missing"
	// GitHubUnreadable: the stored credentials or the configured token file
	// cannot be read.
	GitHubUnreadable = "unreadable"
)

// GitHubCredentialState is one Git host's platform credential as seen from
// the files alone; it never carries a token.
type GitHubCredentialState struct {
	Host  string `json:"host"`
	State string `json:"state"`
	// Reason is set unless the state is configured.
	Reason string `json:"reason,omitempty"`
	// TokenFile is the state of the configured token file: "ok", or why it
	// cannot be used (token_file_missing, token_file_mode, ...). Absent
	// without a token_file setting. It is shown even when a stored
	// credential exists, since the next start would not find a token there.
	TokenFile string `json:"token_file,omitempty"`
	// Source names where the token comes from: "administrator" when the
	// stored credential was saved by an administrator in the web, else what
	// the start reads: "env NAME", "file PATH", or "stored" when the host has
	// only a stored credential.
	Source string `json:"source"`
	// ConfigSource is the configured source ("env NAME", "file PATH") that
	// replaces an administrator-saved token on a start that supplies one;
	// set only while Source is "administrator".
	ConfigSource string `json:"config_source,omitempty"`
	// GitHost: the host is one of the configuration's git_hosts, so an
	// administrator may save a token for it.
	GitHost bool `json:"-"`
	// Administrator: the stored credential was saved by an administrator.
	Administrator bool `json:"-"`
}

// GitHubCredentialStates reports each configured Git host and each host that
// has a configured token source or a stored credential. It reads the installation's credential file
// and, for a host without a stored credential, checks the configured token
// file; the environment of the running service is not visible from here.
// nil when platform GitHub is disabled or nothing is configured.
func GitHubCredentialStates(cfg *Config) []GitHubCredentialState {
	if !cfg.GitHub.On() {
		return nil
	}
	stored, storedErr := github.ReadPlatformCredentials(github.PlatformCredentialFile(cfg.StateDir))
	hosts := map[string]bool{}
	for _, host := range cfg.GitHosts {
		hosts[host] = true
	}
	for host := range cfg.GitHub.TokenEnv {
		hosts[host] = true
	}
	for host := range cfg.GitHub.TokenFile {
		hosts[host] = true
	}
	for host := range stored {
		hosts[host] = true
	}
	var states []GitHubCredentialState
	for host := range hosts {
		if !github.HostAllowed(host, cfg.Offline, cfg.GitHosts) {
			continue
		}
		st := GitHubCredentialState{Host: host, Source: gitHubSource(cfg, host), GitHost: slices.Contains(cfg.GitHosts, host)}
		fileReason := ""
		if path := cfg.GitHub.TokenFile[host]; path != "" {
			st.TokenFile = "ok"
			if _, reason, _ := ReadTokenFile(path); reason != "" {
				st.TokenFile, fileReason = reason, reason
			}
		}
		cred, has := stored[host]
		if has && cred.Source == github.SourceAdministrator {
			st.Administrator = true
			if cfgSource := gitHubConfigSource(cfg, host); cfgSource != "" {
				st.ConfigSource = cfgSource
			}
			st.Source = github.SourceAdministrator
		}
		switch {
		case storedErr != nil:
			st.State, st.Reason = GitHubUnreadable, "credential_file_unreadable"
		case has && cred.Unchecked:
			st.State, st.Reason = GitHubStoredUnchecked, "no_token_last_start"
		case has:
			st.State = GitHubConfigured
		case fileReason == ReasonTokenFileMissing || fileReason == ReasonTokenFileEmpty:
			st.State, st.Reason = GitHubMissing, fileReason
		case fileReason != "":
			st.State, st.Reason = GitHubUnreadable, fileReason
		default:
			st.State, st.Reason = GitHubMissing, "not_stored_yet"
			if gitHubConfigSource(cfg, host) == "" {
				st.Reason = "no_token_source"
			}
		}
		states = append(states, st)
	}
	sort.Slice(states, func(i, j int) bool { return states[i].Host < states[j].Host })
	return states
}

// gitHubConfigSource is the configured token source of host ("" when none).
func gitHubConfigSource(cfg *Config, host string) string {
	if src := gitHubSource(cfg, host); src != "stored" {
		return src
	}
	return ""
}

func gitHubSource(cfg *Config, host string) string {
	var sources []string
	if name := cfg.GitHub.TokenEnv[host]; name != "" {
		sources = append(sources, "env "+safeEnvName(name))
	}
	if path := cfg.GitHub.TokenFile[host]; path != "" {
		sources = append(sources, "file "+path)
	}
	if len(sources) == 0 {
		return "stored"
	}
	return strings.Join(sources, " or ")
}

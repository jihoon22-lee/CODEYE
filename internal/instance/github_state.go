package instance

import (
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// GitHub credential states shown by `codeye status` and `codeye doctor`.
const (
	// GitHubConfigured: the credential file of the installation holds a
	// token for the host.
	GitHubConfigured = "configured"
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
	// Source names where the token comes from at start: "env NAME",
	// "file PATH", or "stored" when the host has only a stored credential.
	Source string `json:"source"`
}

// GitHubCredentialStates reports each host that has a configured token
// source or a stored credential. It reads the installation's credential file
// and, for a host without a stored credential, checks the configured token
// file; the environment of the running service is not visible from here.
// nil when platform GitHub is disabled or nothing is configured.
func GitHubCredentialStates(cfg *Config) []GitHubCredentialState {
	if !cfg.GitHub.On() {
		return nil
	}
	stored, storedErr := github.ReadPlatformCredentials(github.PlatformCredentialFile(cfg.StateDir))
	hosts := map[string]bool{}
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
		st := GitHubCredentialState{Host: host, Source: gitHubSource(cfg, host)}
		switch {
		case storedErr != nil:
			st.State, st.Reason = GitHubUnreadable, "credential_file_unreadable"
		case hasCredential(stored, host):
			st.State = GitHubConfigured
		case cfg.GitHub.TokenFile[host] != "":
			if _, reason, _ := ReadTokenFile(cfg.GitHub.TokenFile[host]); reason == "" {
				st.State, st.Reason = GitHubMissing, "not_stored_yet"
			} else if reason == ReasonTokenFileMissing || reason == ReasonTokenFileEmpty {
				st.State, st.Reason = GitHubMissing, reason
			} else {
				st.State, st.Reason = GitHubUnreadable, reason
			}
		default:
			st.State, st.Reason = GitHubMissing, "not_stored_yet"
		}
		states = append(states, st)
	}
	sort.Slice(states, func(i, j int) bool { return states[i].Host < states[j].Host })
	return states
}

func hasCredential(creds github.PlatformCredentials, host string) bool {
	_, ok := creds[host]
	return ok
}

func gitHubSource(cfg *Config, host string) string {
	var sources []string
	if name := cfg.GitHub.TokenEnv[host]; name != "" {
		sources = append(sources, "env "+name)
	}
	if path := cfg.GitHub.TokenFile[host]; path != "" {
		sources = append(sources, "file "+path)
	}
	if len(sources) == 0 {
		return "stored"
	}
	return strings.Join(sources, " or ")
}

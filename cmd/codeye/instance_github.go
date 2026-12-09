package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// configurePlatformGitHub replaces credentials using only this installation's
// explicit host configuration (github.token_env, github.token_file). User
// token files are never read.
//
// The credential file under <state_dir>/secrets is the copy the controller and
// the agent read, and it may be the only one: a service started by systemd
// has no shell variables, so a start that is given no token (empty variable,
// missing or unreadable token file) keeps the credential an earlier start
// stored for that host, says so, and does not check it again. A token that
// was supplied and refused, a host that is no longer configured and
// github.enabled=false still remove the stored credential. A token an
// administrator saved in the web is kept when the start supplies none, and
// is checked like a supplied one; a token supplied by token_env or
// token_file replaces it.
func configurePlatformGitHub(ctx context.Context, s *postgres.Store, cfg *instance.Config, layout instance.Layout, out io.Writer) ([]httpapi.SetupGitHub, error) {
	connections, err := writePlatformGitHub(ctx, cfg, layout, out, func(ctx context.Context, host string) (string, error) {
		provider, err := s.ProviderForHost(ctx, host)
		return provider.APIURL, err
	})
	if err != nil {
		return nil, err
	}
	// The web's administrator screen shows when each token was last checked:
	// record this start's checks. A failed record only loses that time.
	for _, c := range connections {
		if result, ok := startCheckResult(c); ok {
			if err := s.RecordGitHubCheck(ctx, postgres.OperatorPrincipal(), c.Host, result, c.Account); err != nil {
				fmt.Fprintf(out, "github: %s: the check result was not recorded for the web (%v)\n", c.Host, err)
			}
		}
	}
	return connections, nil
}

// startCheckResult is the outcome of this start's GET /user for a host, and
// false when the start sent none (no token supplied, a kept credential,
// GitHub disabled, a token of an invalid form).
func startCheckResult(c httpapi.SetupGitHub) (string, bool) {
	switch {
	case !c.Enabled:
		return "", false
	case c.Reason == "" && c.Account != "":
		return "valid", true
	case c.Reason == "token_refused":
		return "token_refused", true
	case c.Token && strings.HasPrefix(c.Reason, "github_"):
		return c.Reason, true
	}
	return "", false
}

// managedGitHubCredentials gives the web the states codeye status shows,
// read from the installation's configuration and state directory on each
// request (codeye up may change them while the controller runs).
type managedGitHubCredentials struct {
	path, stateDir string
}

func (m managedGitHubCredentials) States() ([]instance.GitHubCredentialState, error) {
	cfg, err := instance.LoadForStateDir(m.path, knownTools(), m.stateDir)
	if err != nil {
		return nil, err
	}
	if cfg.StateDir != m.stateDir {
		return nil, errors.New("installation directory changed")
	}
	return instance.GitHubCredentialStates(cfg), nil
}

// writePlatformGitHub is configurePlatformGitHub with the provider's API
// address supplied by apiURL.
func writePlatformGitHub(ctx context.Context, cfg *instance.Config, layout instance.Layout, out io.Writer, apiURL func(context.Context, string) (string, error)) ([]httpapi.SetupGitHub, error) {
	creds := github.PlatformCredentials{}
	credFile := github.PlatformCredentialFile(layout.Root)
	// A stored file that cannot be read is left exactly as it is: rewriting it
	// from this start's hosts alone would drop what it holds.
	earlier, readErr := github.ReadPlatformCredentials(credFile)
	if readErr != nil {
		fmt.Fprintf(out, "github: the stored credentials %s cannot be read (%v); the file is left untouched and nothing changes this start\n", credFile, readErr)
	}
	connections := []httpapi.SetupGitHub{}
	for _, host := range cfg.GitHosts {
		if !github.HostAllowed(host, cfg.Offline, cfg.GitHosts) {
			continue
		}
		api, err := apiURL(ctx, host)
		if err != nil {
			return nil, err
		}
		st, cred := instance.SetupGitHub(ctx, cfg, host, api)
		if cred != nil {
			creds[host] = *cred
		}
		kept, savedByAdmin, adminRefused := false, false, false
		if old, ok := earlier[host]; ok && cred == nil && cfg.GitHub.On() {
			switch {
			case old.Source == github.SourceAdministrator && (instance.NoTokenSupplied(st.Reason) || st.Reason == "no_token"):
				// A token an administrator saved in the web stays when the
				// configuration supplies none, and is checked like a supplied
				// one: a refusal drops it, a host that cannot be reached keeps it.
				probe := instance.ProbeGitHub(ctx, cfg.CABundle, host, api, github.APIBase(), old.Token)
				if probe.Reason == "token_refused" {
					st.Login, st.Reason, st.Detail = "", probe.Reason, ""
					adminRefused = true
					break
				}
				old.Unchecked = probe.Login == ""
				if probe.Login != "" {
					old.Login = probe.Login
				}
				creds[host], kept, savedByAdmin = old, true, true
				st.Login, st.Reason, st.Detail = old.Login, probe.Reason, ""
			case instance.NoTokenSupplied(st.Reason):
				old.Unchecked = true
				creds[host], kept = old, true
				st.Login = old.Login
			}
		}
		connections = append(connections, httpapi.SetupGitHub{Enabled: cfg.GitHub.On(), Host: host, Token: cred != nil || kept, Account: st.Login, Reason: st.Reason})
		switch {
		case savedByAdmin:
			if st.Reason == "" {
				fmt.Fprintf(out, "github: platform account %s on %s (token saved by an administrator in the web; no token_env or token_file supplied one)\n", st.Login, host)
			} else {
				fmt.Fprintf(out, "github: %s: keeping the token saved by an administrator; GitHub could not be asked (%s)\n", host, st.Reason)
			}
		case kept:
			fmt.Fprintf(out, "github: %s: no token on this start (%s); keeping the credential stored by an earlier start, not checked now\n", host, st.Reason)
			if st.Detail != "" {
				fmt.Fprintf(out, "github: %s\n", st.Detail)
			}
		case st.Login != "":
			fmt.Fprintf(out, "github: platform account %s on %s\n", st.Login, host)
		case st.Reason != "":
			fmt.Fprintf(out, "github: %s (%s)\n", host, st.Reason)
			if st.Detail != "" {
				fmt.Fprintf(out, "github: %s\n", st.Detail)
			}
			switch old, was := earlier[host]; {
			case adminRefused:
				fmt.Fprintf(out, "github: %s: the token saved by an administrator was refused and is removed\n", host)
			case was && old.Source == github.SourceAdministrator && cred == nil && st.Reason == "token_refused":
				// The configuration supplied a token and GitHub refused it. A
				// supplied token replaces an administrator's (A131), so the
				// earlier entry is not used in its place and is removed.
				fmt.Fprintf(out, "github: %s: the token from the configuration was refused; the token an administrator saved earlier is not used in its place while the configuration supplies one, and is removed\n", host)
			}
		}
	}
	if readErr != nil {
		return connections, nil
	}
	if err := github.WritePlatformCredentials(credFile, creds); err != nil {
		return nil, err
	}
	return connections, nil
}

func platformGitHub(cfg *instance.Config, layout instance.Layout) github.Platform {
	return github.Platform{CredentialFile: github.PlatformCredentialFile(layout.Root), UserCredentialDir: github.UserCredentialDir(layout.Root),
		CABundle: cfg.CABundle, Offline: cfg.Offline, Hosts: cfg.GitHosts, PublicAPI: github.APIBase()}
}

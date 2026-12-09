package instance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github"
)

func TestSetupGitHubUsesExplicitPlatformSource(t *testing.T) {
	cfg := &Config{GitHosts: []string{github.Host}}
	t.Setenv("GH_TOKEN", "personal-token-123")
	t.Setenv("GITHUB_TOKEN", "personal-token-456")
	if st, c := SetupGitHub(context.Background(), cfg, github.Host, ""); st.Reason != "no_token" || c != nil {
		t.Fatalf("implicit personal token: %q", st.Reason)
	}
	cfg.GitHub.TokenEnv = map[string]string{github.Host: "CODEYE_TEST_PLATFORM_TOKEN"}
	t.Setenv("CODEYE_TEST_PLATFORM_TOKEN", "")
	if st, c := SetupGitHub(context.Background(), cfg, github.Host, ""); st.Reason != "token_env_empty" || c != nil {
		t.Fatalf("empty explicit token: %q", st.Reason)
	}
	cfg.Offline = true
	t.Setenv("CODEYE_TEST_PLATFORM_TOKEN", "platform-token-123")
	if st, c := SetupGitHub(context.Background(), cfg, github.Host, ""); st.Reason != "disabled" || c != nil {
		t.Fatalf("public host offline: %q", st.Reason)
	}
}

func TestGitHubConfigField(t *testing.T) {
	state := filepath.Join(t.TempDir(), "s")
	raw := `{"schema_version":"0.1","state_dir":` + q(filepath.ToSlash(state)) + `,"github":{"enabled":false}}`
	if runtime.GOOS == "windows" {
		t.Skip("absolute Unix path")
	}
	c, err := Parse([]byte(raw), nil)
	if err != nil || c.GitHub.On() {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Parse([]byte(strings.Replace(raw, `"enabled":false`, `"token":"x"`, 1)), nil); err == nil {
		t.Fatal("a token in the configuration is accepted")
	}
}

// TC-372: github.token_file is validated like token_env, and the file must
// be a private regular file.
func TestGitHubTokenFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes and paths")
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "token")
	if err := os.WriteFile(good, []byte("  ghp_filetoken0123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, reason, _ := ReadTokenFile(good); tok != "ghp_filetoken0123456789" || reason != "" {
		t.Fatalf("%q %q", tok, reason)
	}
	for _, c := range []struct {
		name   string
		mode   os.FileMode
		body   string
		reason string
		hint   string
	}{
		{"open", 0o640, "ghp_filetoken0123456789", ReasonTokenFileMode, "chmod 600"},
		{"world", 0o644, "ghp_filetoken0123456789", ReasonTokenFileMode, "chmod 600"},
		{"empty", 0o600, " \n", ReasonTokenFileEmpty, "is empty"},
	} {
		path := filepath.Join(dir, c.name)
		if err := os.WriteFile(path, []byte(c.body), c.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, c.mode); err != nil {
			t.Fatal(err)
		}
		tok, reason, detail := ReadTokenFile(path)
		if tok != "" || reason != c.reason || !strings.Contains(detail, c.hint) || strings.Contains(detail, "ghp_") {
			t.Errorf("%s: %q %q %q", c.name, tok, reason, detail)
		}
	}
	if _, reason, _ := ReadTokenFile(filepath.Join(dir, "none")); reason != ReasonTokenFileMissing {
		t.Errorf("missing: %q", reason)
	}
	if _, reason, _ := ReadTokenFile(dir); reason != ReasonTokenFileUnreadable {
		t.Errorf("directory: %q", reason)
	}
	state := filepath.Join(dir, "s")
	parse := func(github string) error {
		_, err := Parse([]byte(`{"schema_version":"0.1","state_dir":`+q(state)+`,"git_hosts":["github.com"],"github":`+github+`}`), nil)
		return err
	}
	if err := parse(`{"token_file":{"github.com":"` + good + `"}}`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"token_file":{"github.com":"relative/token"}}`, `{"token_file":{"other.example":"` + good + `"}}`, `{"token_file":{"github.com":"` + dir + `/../token"}}`} {
		if parse(bad) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TC-372: the credential state shown by status and doctor comes from the
// files only and distinguishes stored, missing and unreadable.
func TestGitHubCredentialStates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths")
	}
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	tokenFile := filepath.Join(dir, "token")
	cfg, err := Parse([]byte(`{"schema_version":"0.1","state_dir":`+q(state)+`,"git_hosts":["github.com"],"github":{"token_file":{"github.com":"`+tokenFile+`"}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	one := func() GitHubCredentialState {
		t.Helper()
		got := GitHubCredentialStates(cfg)
		if len(got) != 1 {
			t.Fatalf("%+v", got)
		}
		return got[0]
	}
	if st := one(); st.State != GitHubMissing || st.Reason != ReasonTokenFileMissing {
		t.Fatalf("no file: %+v", st)
	}
	if err := os.WriteFile(tokenFile, []byte("ghp_filetoken0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if st := one(); st.State != GitHubUnreadable || st.Reason != ReasonTokenFileMode {
		t.Fatalf("open file: %+v", st)
	}
	if err := os.Chmod(tokenFile, 0o600); err != nil {
		t.Fatal(err)
	}
	if st := one(); st.State != GitHubMissing || st.Reason != "not_stored_yet" {
		t.Fatalf("readable, not stored: %+v", st)
	}
	creds := github.PlatformCredentials{"github.com": {SchemaVersion: github.CredentialSchema, Host: "github.com", Token: "ghp_filetoken0123456789", Source: "platform"}}
	if err := github.WritePlatformCredentials(github.PlatformCredentialFile(state), creds); err != nil {
		t.Fatal(err)
	}
	if st := one(); st.State != GitHubConfigured || st.Reason != "" || !strings.HasPrefix(st.Source, "file ") {
		t.Fatalf("stored: %+v", st)
	}
	if err := os.WriteFile(github.PlatformCredentialFile(state), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := one(); st.State != GitHubUnreadable {
		t.Fatalf("broken credential file: %+v", st)
	}
}

// TC-372: a token pasted where a variable name belongs is rejected by name
// and never repeated; a pipe or a link is refused as a token file without
// blocking; a kept credential is a state of its own and a bad token file is
// shown next to a stored credential.
func TestTokenEnvHoldsNamesNotTokens(t *testing.T) {
	state := filepath.Join(t.TempDir(), "s")
	for _, value := range []string{"ghp_abcdefghijklmnopqrstuvwxyz0123456789", "github_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz", "GHP_UPPERCASEPASTEDTOKEN0123", strings.Repeat("A", 65)} {
		raw := `{"schema_version":"0.1","state_dir":` + q(state) + `,"git_hosts":["github.com"],"github":{"token_env":{"github.com":"` + value + `"}}}`
		_, err := Parse([]byte(raw), nil)
		if err == nil || !strings.Contains(err.Error(), "NAME") || strings.Contains(err.Error(), value) {
			t.Errorf("%.12s...: %v", value, err)
		}
		// Whatever reaches the output paths without validation is not shown.
		cfg := &Config{GitHosts: []string{"github.com"}, StateDir: state}
		cfg.GitHub.TokenEnv = map[string]string{"github.com": value}
		for _, st := range GitHubCredentialStates(cfg) {
			if strings.Contains(st.Source, value) {
				t.Errorf("source shows the value: %s", st.Source)
			}
		}
		setup, _ := SetupGitHub(context.Background(), cfg, "github.com", "")
		if strings.Contains(setup.Detail+setup.Reason, value) {
			t.Errorf("setup shows the value: %+v", setup)
		}
	}
	good := `{"schema_version":"0.1","state_dir":` + q(state) + `,"git_hosts":["github.com"],"github":{"token_env":{"github.com":"CODEYE_PLATFORM_GITHUB_TOKEN"}}}`
	if _, err := Parse([]byte(good), nil); err != nil {
		t.Fatal(err)
	}
}

func TestKeptCredentialIsItsOwnState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths")
	}
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("ghp_filetoken0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse([]byte(`{"schema_version":"0.1","state_dir":`+q(state)+`,"git_hosts":["github.com"],"github":{"token_file":{"github.com":"`+tokenFile+`"}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	cred := github.Credential{SchemaVersion: github.CredentialSchema, Host: "github.com", Token: "ghp_filetoken0123456789", Source: "platform"}
	write := func(c github.Credential) {
		if err := github.WritePlatformCredentials(github.PlatformCredentialFile(state), github.PlatformCredentials{"github.com": c}); err != nil {
			t.Fatal(err)
		}
	}
	one := func() GitHubCredentialState {
		got := GitHubCredentialStates(cfg)
		if len(got) != 1 {
			t.Fatalf("%+v", got)
		}
		return got[0]
	}
	write(cred)
	if st := one(); st.State != GitHubConfigured || st.TokenFile != ReasonTokenFileMode {
		t.Fatalf("a stored credential next to a badly protected token file: %+v", st)
	}
	cred.Unchecked = true
	write(cred)
	if st := one(); st.State != GitHubStoredUnchecked || st.Reason != "no_token_last_start" || st.TokenFile != ReasonTokenFileMode {
		t.Fatalf("kept: %+v", st)
	}
	if err := os.Chmod(tokenFile, 0o600); err != nil {
		t.Fatal(err)
	}
	if st := one(); st.State != GitHubStoredUnchecked || st.TokenFile != "ok" {
		t.Fatalf("kept, file now fine: %+v", st)
	}
}

// TC-1064: every configured Git host has a state, so an administrator can save
// a token for it; a host without a token source says so. A token saved by an
// administrator is reported as such, with the configured source that would
// replace it at the next start; the value is never part of a state.
func TestGitHubCredentialStatesOfConfiguredHosts(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	token := "gh" + "p_" + strings.Repeat("a", 36)
	cfg := &Config{StateDir: state, GitHosts: []string{"github.com", "ghe.example.test"}}
	by := func(host string) GitHubCredentialState {
		t.Helper()
		for _, st := range GitHubCredentialStates(cfg) {
			if st.Host == host {
				return st
			}
		}
		t.Fatalf("no state for %s", host)
		return GitHubCredentialState{}
	}
	if st := by("github.com"); st.State != GitHubMissing || st.Reason != "no_token_source" || st.Source != "stored" || !st.GitHost || st.Administrator || st.ConfigSource != "" {
		t.Fatalf("no source: %+v", st)
	}
	creds := github.PlatformCredentials{"github.com": {SchemaVersion: github.CredentialSchema, Host: "github.com", Token: token, Source: github.SourceAdministrator, Login: "octo"}}
	if err := github.WritePlatformCredentials(github.PlatformCredentialFile(state), creds); err != nil {
		t.Fatal(err)
	}
	if st := by("github.com"); st.State != GitHubConfigured || st.Source != "administrator" || !st.Administrator || st.ConfigSource != "" {
		t.Fatalf("administrator: %+v", st)
	}
	cfg.GitHub.TokenEnv = map[string]string{"github.com": "CODEYE_PLATFORM_GITHUB_TOKEN"}
	if st := by("github.com"); st.Source != "administrator" || st.ConfigSource != "env CODEYE_PLATFORM_GITHUB_TOKEN" {
		t.Fatalf("with a configured source: %+v", st)
	}
	// A token of the configuration is not an administrator's.
	creds["github.com"] = github.Credential{SchemaVersion: github.CredentialSchema, Host: "github.com", Token: token, Source: github.SourcePlatform}
	if err := github.WritePlatformCredentials(github.PlatformCredentialFile(state), creds); err != nil {
		t.Fatal(err)
	}
	if st := by("github.com"); st.Administrator || st.Source != "env CODEYE_PLATFORM_GITHUB_TOKEN" || st.ConfigSource != "" {
		t.Fatalf("platform: %+v", st)
	}
	for _, st := range GitHubCredentialStates(cfg) {
		if raw, _ := json.Marshal(st); strings.Contains(string(raw), token) {
			t.Fatalf("token in %s", raw)
		}
	}
	cfg.GitHub.Enabled = new(bool)
	if len(GitHubCredentialStates(cfg)) != 0 {
		t.Fatal("states of a disabled platform GitHub")
	}
}

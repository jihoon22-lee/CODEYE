package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// TC-481: a start records only the checks it sent (GET /user): a valid
// token with its account, a refused token, or a GitHub error with a token
// in hand; no token, a kept credential, a token of an invalid form or
// GitHub disabled record nothing.
func TestStartCheckResult(t *testing.T) {
	for _, c := range []struct {
		in   httpapi.SetupGitHub
		want string
		ok   bool
	}{
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Token: true, Account: "octo"}, "valid", true},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Reason: "token_refused"}, "token_refused", true},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Token: true, Reason: "github_unavailable"}, "github_unavailable", true},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Reason: "github_unavailable"}, "", false},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Token: true, Account: "octo", Reason: "token_env_empty"}, "", false},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Reason: "token_invalid"}, "", false},
		{httpapi.SetupGitHub{Enabled: true, Host: "github.com", Reason: "no_token"}, "", false},
		{httpapi.SetupGitHub{Enabled: false, Host: "github.com", Reason: "disabled"}, "", false},
	} {
		if got, ok := startCheckResult(c.in); got != c.want || ok != c.ok {
			t.Errorf("%+v: %q %v, want %q %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TC-372: the platform token reaches a service that has no shell variables
// through github.token_file. A start that is given no token keeps the
// credential an earlier start stored for the host and says so; a token that
// is refused for its file mode, a host that is no longer configured and
// github.enabled=false are not kept. No token is ever printed.
func TestPlatformGitHubKeepsStoredCredentialWithoutToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths and modes")
	}
	const host = "localhost:1"
	const token = "ghp_testtoken0123456789abcdef"
	base := t.TempDir()
	state := filepath.Join(base, "state")
	tokenFile := filepath.Join(base, "github-token")
	write := func(content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(tokenFile, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(tokenFile, mode); err != nil {
			t.Fatal(err)
		}
	}
	config := func(github string) *instance.Config {
		t.Helper()
		cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","git_hosts":["`+host+`"],"github":`+github+`}`), knownTools())
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	layout := instance.Layout{Root: state}
	api := func(context.Context, string) (string, error) { return "", nil }
	stored := func() github.PlatformCredentials {
		t.Helper()
		creds, err := github.ReadPlatformCredentials(github.PlatformCredentialFile(state))
		if err != nil {
			t.Fatal(err)
		}
		return creds
	}
	start := func(cfg *instance.Config) string {
		t.Helper()
		var out bytes.Buffer
		if _, err := writePlatformGitHub(context.Background(), cfg, layout, &out, api); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), token) {
			t.Fatalf("the token is printed:\n%s", out.String())
		}
		return out.String()
	}
	withFile := `{"token_file":{"` + host + `":"` + tokenFile + `"}}`

	// First start: the token comes from the file.
	write(token+"\n", 0o600)
	start(config(withFile))
	if got := stored()[host]; got.Token != token {
		t.Fatalf("the token was not stored: %+v", got)
	}
	// The file is gone (or the unit has no variable): the stored copy stays.
	if err := os.Remove(tokenFile); err != nil {
		t.Fatal(err)
	}
	text := start(config(withFile))
	if stored()[host].Token != token || !strings.Contains(text, "keeping the credential stored by an earlier start") || !strings.Contains(text, "token_file_missing") {
		t.Fatalf("stored credential not kept:\n%s", text)
	}
	// A variable that is empty in this process behaves the same way.
	t.Setenv("CODEYE_TEST_EMPTY_TOKEN", "")
	text = start(config(`{"token_env":{"` + host + `":"CODEYE_TEST_EMPTY_TOKEN"}}`))
	if stored()[host].Token != token || !strings.Contains(text, "token_env_empty") || !strings.Contains(text, "github.token_file") {
		t.Fatalf("empty variable:\n%s", text)
	}
	// A token file that group or others can read is refused with the fix,
	// and what was stored stays.
	write(token+"\n", 0o644)
	text = start(config(withFile))
	if stored()[host].Token != token || !strings.Contains(text, "chmod 600 "+tokenFile) || !strings.Contains(text, "token_file_mode") {
		t.Fatalf("group-readable file:\n%s", text)
	}
	// The states shown by status and doctor, never the value.
	states := instance.GitHubCredentialStates(config(withFile))
	if len(states) != 1 || states[0].State != instance.GitHubStoredUnchecked || states[0].TokenFile != instance.ReasonTokenFileMode || strings.Contains(states[0].Source, token) {
		t.Fatalf("%+v", states)
	}
	// A host without a token source is not kept; neither is a disabled platform.
	text = start(config(`{}`))
	if len(stored()) != 0 {
		t.Fatalf("an unconfigured host kept its credential:\n%s", text)
	}
	write(token+"\n", 0o600)
	start(config(withFile))
	if stored()[host].Token != token {
		t.Fatal("stored again")
	}
	start(config(`{"enabled":false,"token_file":{"` + host + `":"` + tokenFile + `"}}`))
	if len(stored()) != 0 {
		t.Fatal("github.enabled=false kept the credential")
	}
}

// TC-372: a stored credential file that cannot be read is left exactly as it
// is: it is not rewritten from this start's hosts alone.
func TestUnreadableStoredCredentialsAreLeftUntouched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths")
	}
	base := t.TempDir()
	state := filepath.Join(base, "state")
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","git_hosts":["localhost:1"],"github":{"token_env":{"localhost:1":"CODEYE_TEST_NO_SUCH_TOKEN"}}}`), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	file := github.PlatformCredentialFile(state)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	const damaged = "{this is not json"
	if err := os.WriteFile(file, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	api := func(context.Context, string) (string, error) { return "", nil }
	if _, err := writePlatformGitHub(context.Background(), cfg, instance.Layout{Root: state}, &out, api); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(file); string(raw) != damaged || !strings.Contains(out.String(), "left untouched") {
		t.Fatalf("file %q\n%s", raw, out.String())
	}
}

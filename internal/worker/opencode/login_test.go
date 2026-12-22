package opencode

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// A shared login reads no key: the selection of a configuration file's model
// names the endpoint and the package and marks the key as kept by OpenCode,
// even when the key the file names cannot be read.
func TestKeylessNativeSelectionReadsNoKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	file := `{"model":"local/Local LLM","provider":{"local":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"{file:absent-key}"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NativeSelection(path, "", "", true, dir); err == nil {
		t.Fatal("the managed selection read a key that is not there")
	}
	name, p, err := NativeSelectionKeyless(path, "", true, dir)
	if err != nil || name != "local/Local LLM" || p.APIKey != "" || !p.KeyInStore || p.BaseURL != "http://127.0.0.1:9000/v1" {
		t.Fatalf("%q %+v %v", name, p, err)
	}
}

// The message of a shared login hands the executor the share and no key.
func TestSharedLoginMessageCarriesTheShare(t *testing.T) {
	dataHome := t.TempDir()
	for _, login := range []string{executor.LoginStore, executor.LoginHome} {
		cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", Login: login, Timeout: time.Minute}
		if login == executor.LoginStore {
			cfg.DataDir = dataHome
		} else {
			cfg.AccountHome = t.TempDir()
		}
		var seen executor.Spec
		if reply := ask(t.Context(), t, cfg, t.TempDir(), captureRun(&seen)); reply.Reason != "" {
			t.Fatalf("%s: %+v", login, reply)
		}
		if seen.OpenCodeShare == nil || seen.OpenCodeShare.Mode != login {
			t.Fatalf("%s: share %+v", login, seen.OpenCodeShare)
		}
		if login == executor.LoginStore && (seen.OpenCodeProvider == nil || seen.OpenCodeProvider.APIKey != "" || !seen.OpenCodeProvider.KeyInStore || seen.OpenCodeShare.DataHome != dataHome) {
			t.Fatalf("store: provider %+v share %+v", seen.OpenCodeProvider, seen.OpenCodeShare)
		}
		if login == executor.LoginHome && seen.OpenCodeProvider != nil {
			t.Fatalf("home: provider %+v", seen.OpenCodeProvider)
		}
		// Only a home message selects the dedicated deny-all agent.
		agent := slices.Index(seen.Args, "--agent")
		if (login == executor.LoginHome) != (agent >= 0) || (agent >= 0 && seen.Args[agent+1] != executor.HomeAgent) {
			t.Fatalf("%s: argv %v", login, seen.Args)
		}
	}
	// A managed message shares nothing.
	var seen executor.Spec
	if reply := ask(t.Context(), t, localConfig(t, time.Minute), t.TempDir(), captureRun(&seen)); reply.Reason != "" || seen.OpenCodeShare != nil || slices.Contains(seen.Args, "--agent") {
		t.Fatalf("managed: %+v %+v", reply, seen.OpenCodeShare)
	}
}

// A login that does not fit the settings is not a valid configuration.
func TestSharedLoginSettingsRefusals(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "opencode")
	for name, cfg := range map[string]Config{
		"unknown mode":        {Executable: exe, Model: "openai/m", Login: "both"},
		"store, relative dir": {Executable: exe, Model: "openai/m", Login: executor.LoginStore, DataDir: "data"},
		"store with a key":    {Executable: exe, Model: "openai/m", Login: executor.LoginStore, DataDir: t.TempDir(), CredentialFile: "/srv/key.json"},
	} {
		if cfg.valid() {
			t.Errorf("%s accepted", name)
		}
	}
}

// A home login's model is offered tools only when its provider's tool calls
// were verified: the account configuration's provider package (judged by
// reading the file, running nothing) or the OpenAI and Anthropic names. A
// message without tools is sent either way.
func TestHomeToolsAreJudgedFromTheAccountConfiguration(t *testing.T) {
	provider := func(pkg string) string {
		return `{"provider":{"acct":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9/v1"},"models":{"m":{"name":"m"}}}}}`
	}
	for name, c := range map[string]struct {
		config, model string
		tools         bool
	}{
		"verified package":    {provider("@ai-sdk/openai-compatible"), "acct/m", true},
		"unverified package":  {provider("@ai-sdk/google"), "acct/m", false},
		"unknown provider":    {`{}`, "acct/m", false},
		"built in openai":     {`{}`, "openai/gpt-6.2-sol", true},
		"built in anthropic":  {`{}`, "anthropic/claude-sonnet-5-5", true},
		"no configuration":    {"", "other/m", false},
		"configuration entry": {provider("@ai-sdk/anthropic"), "acct/m", true},
	} {
		home := t.TempDir()
		if c.config != "" {
			dir := filepath.Join(home, ".config", "opencode")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(c.config), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cfg := Config{Executable: filepath.Join(home, "opencode"), Model: c.model, Login: executor.LoginHome, AccountHome: home, Timeout: time.Minute}
		want := ReasonToolsNotVerified
		if c.tools {
			want = ""
		}
		if reason, rule := cfg.ToolSessions("2.4.5"); reason != want {
			t.Errorf("%s: ToolSessions %q (%s), want %q", name, reason, rule, want)
		}
		starts := 0
		runner := released(testRelease, func(context.Context, executor.Spec) executor.Result { starts++; return successful(events("5")) })
		s := stepSession(t, cfg, t.TempDir(), runner)
		if r := s.Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1}); r.Reason != want || (starts == 1) != c.tools {
			t.Errorf("%s: with tools %+v after %d runs", name, r, starts)
		}
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != "" {
			t.Errorf("%s: without tools %+v", name, r)
		}
	}
	// store and managed are not affected by this judgement.
	if (Config{Model: "other/m", Login: executor.LoginStore, DataDir: t.TempDir()}).homeWithoutTools() {
		t.Fatal("store judged by the home rule")
	}
}

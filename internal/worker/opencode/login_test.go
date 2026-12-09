package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// The call of a shared login hands the executor the share and no key, and its
// reply carries the login, so the report records that the account's own login
// was used. A refused login keeps the same record.
func TestSharedLoginCallCarriesShareAndRecordsIt(t *testing.T) {
	dataHome := t.TempDir()
	for _, login := range []string{executor.LoginStore, executor.LoginHome} {
		cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", Login: login, Timeout: time.Minute}
		if login == executor.LoginStore {
			cfg.DataDir = dataHome
		} else {
			cfg.AccountHome = t.TempDir()
		}
		if err := cfg.ValidSettings(); err != nil {
			t.Fatalf("%s: %v", login, err)
		}
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
		var seen executor.Spec
		starts := 0
		reply := cfg.Review(t.Context(), versionedRun(t, "opencode v2.4.5", &seen, &starts), q)
		if reply.Reason != "" || reply.Login != login {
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
		// Only a home call selects the dedicated deny-all agent.
		agent := slices.Index(seen.Args, "--agent")
		if (login == executor.LoginHome) != (agent >= 0) || (agent >= 0 && seen.Args[agent+1] != executor.HomeAgent) {
			t.Fatalf("%s: argv %v", login, seen.Args)
		}
	}
	// A managed call shares nothing.
	var seen executor.Spec
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: time.Minute}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
	if reply := cfg.Review(t.Context(), captureRun(t, &seen), q); reply.Login != "" || seen.OpenCodeShare != nil || slices.Contains(seen.Args, "--agent") {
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

// A home call runs through OpenCode 2.x only: the dedicated agent, the
// default agent and the disabling of the account's servers were measured
// there, so a 1.x executable ends before any model request.
func TestHomeLoginNeedsOpenCodeTwo(t *testing.T) {
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", Login: executor.LoginHome, AccountHome: t.TempDir(), Timeout: time.Minute}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`)}
	var seen executor.Spec
	starts := 0
	reply := cfg.Review(t.Context(), versionedRun(t, "1.19.6", &seen, &starts), q)
	if starts != 0 || reply.Reason != ReasonInvalidShare || reply.Version != "1.19.6" {
		t.Fatalf("1.x: %+v, %d model calls", reply, starts)
	}
	reply = cfg.Review(t.Context(), versionedRun(t, "opencode v2.4.5", &seen, &starts), q)
	if starts != 1 || reply.Reason != "" || reply.Version != "2.4.5" {
		t.Fatalf("2.x: %+v, %d model calls", reply, starts)
	}
	// store is not refused on 1.x: it changes nothing but the data directory
	// (measured on 2.4.5 only; no 1.x measurement is claimed).
	store := Config{Executable: cfg.Executable, Model: "openai/gpt-6.2-sol", Login: executor.LoginStore, DataDir: t.TempDir(), Timeout: time.Minute}
	if reply := store.Review(t.Context(), versionedRun(t, "1.19.6", &seen, &starts), q); reply.Reason == ReasonInvalidShare {
		t.Fatalf("store on 1.x: %+v", reply)
	}
}

// Direct reading in a home call needs a provider whose tool calls were
// verified: the account configuration's provider package (judged by
// reading the file, running nothing) or the OpenAI and Anthropic names.
// Otherwise the call runs without it and the reply says so; it is never a
// settings failure.
func TestHomeDirectReadingIsJudgedFromTheAccountConfiguration(t *testing.T) {
	write := func(t *testing.T, home, body string) {
		dir := filepath.Join(home, ".config", "opencode")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	provider := func(pkg string) string {
		return `{"provider":{"acct":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9/v1"},"models":{"m":{"name":"m"}}}}}`
	}
	for name, c := range map[string]struct {
		config, model string
		explores      bool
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
			write(t, home, c.config)
		}
		cfg := Config{Executable: filepath.Join(home, "opencode"), Model: c.model, Login: executor.LoginHome, AccountHome: home, Explore: true, Timeout: time.Minute}
		if got := cfg.Explores("investigate"); got != c.explores {
			t.Errorf("%s: Explores = %v, want %v", name, got, c.explores)
		}
		if err := cfg.ValidSettings(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
		var seen executor.Spec
		starts := 0
		reply := cfg.Review(t.Context(), versionedRun(t, "opencode v2.4.5", &seen, &starts), q)
		if reply.DirectReadingOff == c.explores || (reply.Reason != "") {
			t.Errorf("%s: %+v", name, reply)
		}
	}
	// A role not set to read directly records nothing.
	home := t.TempDir()
	cfg := Config{Executable: filepath.Join(home, "opencode"), Model: "other/m", Login: executor.LoginHome, AccountHome: home, Timeout: time.Minute}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
	var seen executor.Spec
	starts := 0
	if reply := cfg.Review(t.Context(), versionedRun(t, "opencode v2.4.5", &seen, &starts), q); reply.DirectReadingOff {
		t.Fatalf("%+v", reply)
	}
	// store and managed are not affected by this judgement.
	if (Config{Model: "other/m", Login: executor.LoginStore, DataDir: home, Explore: true}).homeWithoutDirectReading() {
		t.Fatal("store judged by the home rule")
	}
}

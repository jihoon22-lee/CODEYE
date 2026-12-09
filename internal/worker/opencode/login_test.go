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
		reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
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

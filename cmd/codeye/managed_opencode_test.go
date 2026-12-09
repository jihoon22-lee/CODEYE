package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func TestManagedOpenCodeRejectsInvalidUpdateWithoutReplacingConnection(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	settings := filepath.Join(home, "codeye.json")
	profile := filepath.Join(home, "opencode.jsonc")
	broken := filepath.Join(home, "broken.jsonc")
	write := func(path string, contents []byte) {
		t.Helper()
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config, err := json.Marshal(map[string]any{
		"schema_version": "0.1", "state_dir": state,
		"agent": map[string]any{"model": map[string]any{"review_max_calls": 33, "effort": "medium",
			"roles": map[string]any{"investigate": map[string]any{"effort": "high", "timeout_seconds": 1200}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	write(settings, config)
	write(profile, []byte(`{// Internal model fixture
  "model":"lab/reviewer",
  "provider":{"lab":{"options":{"baseURL":"http://127.0.0.1:9000/v1"}}}
}`))
	write(broken, []byte(`{"provider": [`))
	publicKey := filepath.Join(home, "public.json")
	write(publicKey, []byte(`{"schema_version":"0.1","provider":"openai","api_key":"fixture"}`))
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	connection := newManagedOpenCode(settings, state, true, "")
	valid := httpapi.OpenCodeFields{Executable: executable, ConfigFile: "~/opencode.jsonc"}
	saved, err := connection.Save(valid)
	if err != nil || !saved.Editable || !saved.Configured || saved.ConfigFile != profile || saved.EffectiveModel == nil || *saved.EffectiveModel != "lab/reviewer" {
		t.Fatalf("saving a readable native profile: %#v, %v", saved, err)
	}
	// The effort and role settings are file settings: the view shows them
	// and a save through the connection keeps them.
	if saved.Effort != "medium" || saved.Roles["investigate"].Effort != "high" || saved.Roles["investigate"].TimeoutSeconds != 1200 {
		t.Fatalf("role settings after a save: %#v", saved)
	}
	before, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		fields httpapi.OpenCodeFields
		reason string
	}{
		{"missing executable", httpapi.OpenCodeFields{Executable: filepath.Join(home, "missing"), ConfigFile: profile}, "opencode_unavailable"},
		{"malformed native profile", httpapi.OpenCodeFields{Executable: executable, ConfigFile: broken}, "opencode_config_invalid"},
		{"offline endpoint missing", httpapi.OpenCodeFields{Executable: executable, CredentialFile: publicKey, Model: "openai/model"}, "model_endpoint_not_configured"},
		{"missing credential", httpapi.OpenCodeFields{Executable: executable, ConfigFile: profile, CredentialFile: "~/missing-auth.json"}, "model_credential_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate, err := connection.Save(tc.fields)
			if !errors.Is(err, httpapi.ErrOpenCodeValidation) || candidate.Reason != tc.reason {
				t.Fatalf("rejection = %v (%q), want validation error with %q", err, candidate.Reason, tc.reason)
			}
			after, err := os.ReadFile(settings)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("rejected save replaced the working configuration: %v", err)
			}
			current, err := connection.Get()
			if err != nil || !current.Configured || current.ConfigFile != profile {
				t.Fatalf("active connection after rejection: %#v, %v", current, err)
			}
		})
	}
}

// The connection lists the models the selected OpenCode configuration file
// registers (the service account's own configuration while none is selected),
// by name only, and saves a file that registers models without a default so
// that one of them can be chosen.
func TestManagedOpenCodeListsRegisteredModels(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	settings := filepath.Join(home, "codeye.json")
	key := "fixture-" + "key-0000000000"
	registered := `{"providers":{"local":{"name":"Local AI","package":"@ai-sdk/openai-compatible",
	  "settings":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"` + key + `"},"compatibility":{"maxTokensField":"max_tokens"},
	  "models":{"Local LLM":{"name":"Local LLM"},"Other":{}}}}}`
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config, _ := json.Marshal(map[string]any{"schema_version": "0.1", "state_dir": state})
	write(settings, string(config))
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	connection := newManagedOpenCode(settings, state, true, "")

	view, err := connection.Get()
	if err != nil || view.ModelsSource != httpapi.ModelsSourceNone || view.Models == nil || len(view.Models) != 0 || view.ModelsError != "" {
		t.Fatalf("no configuration anywhere: %#v, %v", view, err)
	}
	// The service account's own configuration, not selected.
	write(filepath.Join(home, ".config", "opencode", "opencode.jsonc"), `{// own
	  "model":"own/alias","provider":{"own":{"name":"Own","npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9002/v1"},"models":{"alias":{}}}}}`)
	view, _ = connection.Get()
	if view.ModelsSource != httpapi.ModelsSourceDefaultConfig || view.ModelsFile != "~/.config/opencode/opencode.jsonc" || view.ConfigFile != "" ||
		len(view.Models) != 1 || view.Models[0].ID != "own/alias" || !view.Models[0].Default {
		t.Fatalf("the service account's configuration: %#v", view)
	}
	// The setup summary does not list models, and so does not read the file.
	if status, err := connection.Status(); err != nil || len(status.Models) != 0 || status.ModelsSource != httpapi.ModelsSourceNone || status.ModelsFile != "" {
		t.Fatalf("status lists models: %#v, %v", status, err)
	}
	// A default file outside the home directory is named by its base name only.
	elsewhere := t.TempDir()
	write(filepath.Join(elsewhere, "opencode", "opencode.json"), `{"provider":{"own":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9002/v1"},"models":{"alias":{}}}}}`)
	var outside httpapi.OpenCodeSettings
	registeredModels(&outside, instance.ModelEnv{Home: home, ConfigFile: filepath.Join(elsewhere, "opencode", "opencode.json")})
	if outside.ModelsFile != "opencode.json" || len(outside.Models) != 1 {
		t.Fatalf("a default file outside the home: %#v", outside)
	}
	// A home written with a trailing separator still contains its files, and
	// the file outside it is still shown by its base name only.
	inside := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	var slashHome, slashOutside httpapi.OpenCodeSettings
	registeredModels(&slashHome, instance.ModelEnv{Home: home + string(filepath.Separator), ConfigFile: inside})
	if slashHome.ModelsFile != "~/.config/opencode/opencode.jsonc" || len(slashHome.Models) != 1 {
		t.Fatalf("a home with a trailing separator: %#v", slashHome)
	}
	registeredModels(&slashOutside, instance.ModelEnv{Home: home + string(filepath.Separator), ConfigFile: filepath.Join(elsewhere, "opencode", "opencode.json")})
	if slashOutside.ModelsFile != "opencode.json" {
		t.Fatalf("a file outside a home with a trailing separator: %#v", slashOutside)
	}
	// A file that registers models and names no default is saved without a model.
	selected := filepath.Join(home, "registered.json")
	write(selected, registered)
	saved, err := connection.Save(httpapi.OpenCodeFields{Executable: executable, ConfigFile: selected})
	if err != nil || saved.Configured || saved.Reason != "model_not_configured" || saved.ConfigFile != selected || saved.ModelsSource != httpapi.ModelsSourceConfigFile ||
		saved.ModelsFile != "" || len(saved.Models) != 2 || saved.Models[0].ID != "local/Local LLM" || saved.Models[0].Provider != "Local AI" || saved.Models[0].Default {
		t.Fatalf("saving a file without a default model: %#v, %v", saved, err)
	}
	data, _ := json.Marshal(saved)
	for _, secret := range []string{key, "127.0.0.1", "baseURL", "max_tokens"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatalf("the view carries %q: %s", secret, data)
		}
	}
	// One of them is chosen; the name has a space.
	saved, err = connection.Save(httpapi.OpenCodeFields{Executable: executable, ConfigFile: selected, Model: "local/Local LLM"})
	if err != nil || !saved.Configured || saved.EffectiveModel == nil || *saved.EffectiveModel != "local/Local LLM" {
		t.Fatalf("choosing a registered model: %#v, %v", saved, err)
	}
	// A model name that is not valid is a reason of its own, not "not configured".
	if bad, err := connection.Save(httpapi.OpenCodeFields{Executable: executable, ConfigFile: selected, Model: "local/Local LLM "}); !errors.Is(err, httpapi.ErrOpenCodeValidation) || bad.Reason != "model_name_invalid" {
		t.Fatalf("an invalid name: %#v, %v", bad, err)
	}
	// A name shaped like a credential is refused as well: a call record would
	// refuse it, so saving it would end every review.
	credential := "s" + "k-" + "proj-abc123def456"
	if bad, err := connection.Save(httpapi.OpenCodeFields{Executable: executable, ConfigFile: selected, Model: "local/vendor/" + credential}); !errors.Is(err, httpapi.ErrOpenCodeValidation) || bad.Reason != "model_name_invalid" {
		t.Fatalf("a credential-shaped name: %#v, %v", bad, err)
	}
	// A file that cannot be read says so; it lists nothing.
	if _, err := connection.Save(httpapi.OpenCodeFields{Executable: executable, ConfigFile: filepath.Join(home, "absent.json")}); err == nil {
		t.Fatal("saved a file that does not exist")
	}
	broken := filepath.Join(home, "broken.json")
	write(broken, `{"providers": [`)
	var listing httpapi.OpenCodeSettings
	registeredModels(&listing, instance.ModelEnv{Home: home})
	if listing.ModelsSource != httpapi.ModelsSourceDefaultConfig || listing.ModelsError != "" {
		t.Fatalf("default listing: %#v", listing)
	}
	listing = httpapi.OpenCodeSettings{OpenCodeFields: httpapi.OpenCodeFields{ConfigFile: broken}, Models: []opencode.RegisteredModel{}}
	registeredModels(&listing, instance.ModelEnv{Home: home})
	if listing.ModelsSource != httpapi.ModelsSourceConfigFile || listing.ModelsError != "unreadable" || len(listing.Models) != 0 {
		t.Fatalf("an unreadable file: %#v", listing)
	}
}

// Detection on a fresh account with no settings and nothing installed finds
// nothing and says so with empty lists, not errors.
func TestManagedOpenCodeDetectsNothingOnAFreshAccount(t *testing.T) {
	home := t.TempDir()
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	connection := newManagedOpenCode(filepath.Join(home, "no-settings.json"), filepath.Join(home, "state"), true, "")
	found, err := connection.Detect(t.Context())
	if err != nil || found.Executables == nil || len(found.Executables) != 0 || found.ConfigFile.Exists || found.ConfigFile.Models == nil ||
		len(found.ConfigFile.Models) != 0 || found.ConfigFile.Path != "" || found.Login.StoreFound {
		t.Fatalf("a fresh account: %+v, %v", found, err)
	}
	raw, _ := json.Marshal(found)
	if string(raw) != `{"executables":[],"config_file":{"exists":false,"models":[],"models_truncated":false},"login":{"store_found":false}}` {
		t.Fatalf("shape: %s", raw)
	}
}

// Detection lists the installer's executable and the PATH ones with their
// release, the default configuration file with the registered models by name
// only, and whether OpenCode's data directory exists (not what is in it). A
// configuration file outside the account's home is named but has no path to
// paste, and an unreadable one is reported as such.
func TestManagedOpenCodeDetectsWhatTheAccountHas(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in executables are POSIX shell scripts")
	}
	home := t.TempDir()
	onPath := t.TempDir()
	fake := func(dir, version string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "opencode")
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+version+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	fake(filepath.Join(home, ".opencode", "bin"), "opencode v2.4.5")
	pathExe := fake(onPath, "9.9.9")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secret := "fixture-" + "key-0000000000"
	write(filepath.Join(home, ".config", "opencode", "opencode.json"), `{"model":"local/Local LLM","provider":{"local":{"name":"Local","npm":"@ai-sdk/openai-compatible",
	  "options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"`+secret+`","headers":{"X-Token":"`+secret+`"}},"models":{"Local LLM":{},"Other":{}}}}}`)
	write(filepath.Join(home, ".local", "share", "opencode", "opencode.db"), secret)
	env := instance.ModelEnv{Home: home, Getenv: func(k string) string {
		if k == "PATH" {
			return onPath
		}
		return ""
	}}
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return env }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	connection := newManagedOpenCode(filepath.Join(home, "no-settings.json"), filepath.Join(home, "state"), true, "")

	found, err := connection.Detect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantExe := []httpapi.DetectedExecutable{{Path: "~/.opencode/bin/opencode", Version: "2.4.5", Support: "tested"}, {Path: pathExe, Version: "9.9.9", Support: "untested"}}
	if !reflect.DeepEqual(found.Executables, wantExe) {
		t.Fatalf("executables %+v, want %+v", found.Executables, wantExe)
	}
	cf := found.ConfigFile
	if !cf.Exists || cf.Name != "opencode.json" || cf.Path != "~/.config/opencode/opencode.json" || len(cf.Models) != 2 || cf.Models[0].ID != "local/Local LLM" ||
		!cf.Models[0].Default || cf.ModelsError != "" || !found.Login.StoreFound {
		t.Fatalf("configuration or login: %+v", found)
	}
	raw, _ := json.Marshal(found)
	for _, leaked := range []string{secret, "127.0.0.1", "X-Token", "baseURL", home} {
		if bytes.Contains(raw, []byte(leaked)) {
			t.Fatalf("the detection holds %q: %s", leaked, raw)
		}
	}

	// A configuration file outside the home is named only.
	elsewhere := t.TempDir()
	write(filepath.Join(elsewhere, "opencode", "opencode.json"), `{"provider":{"own":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9002/v1"},"models":{"alias":{}}}}}`)
	env.ConfigFile = filepath.Join(elsewhere, "opencode", "opencode.json")
	found, _ = connection.Detect(t.Context())
	if cf := found.ConfigFile; !cf.Exists || cf.Name != "opencode.json" || cf.Path != "" || len(cf.Models) != 1 || strings.Contains(string(mustJSON(t, found)), elsewhere) {
		t.Fatalf("a configuration outside the home: %+v", found.ConfigFile)
	}
	// An unreadable file exists, lists no model and says why.
	write(env.ConfigFile, `{not json`)
	found, _ = connection.Detect(t.Context())
	if cf := found.ConfigFile; !cf.Exists || cf.ModelsError != "unreadable" || len(cf.Models) != 0 || cf.Models == nil {
		t.Fatalf("an unreadable configuration: %+v", cf)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// One detection runs at a time: a second request while one runs is busy.
func TestManagedOpenCodeDetectionIsOneAtATime(t *testing.T) {
	connection := newManagedOpenCode(filepath.Join(t.TempDir(), "x.json"), t.TempDir(), true, "")
	connection.detecting.Lock()
	defer connection.detecting.Unlock()
	if _, err := connection.Detect(t.Context()); !errors.Is(err, httpapi.ErrOpenCodeBusy) {
		t.Fatalf("a second detection: %v", err)
	}
}

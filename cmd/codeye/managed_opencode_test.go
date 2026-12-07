package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

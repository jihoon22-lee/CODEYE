//go:build linux || windows

package executor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every OpenCode call, key file, relay, native or keyless, points 1.x's
// system configuration directory at one that does not exist, so a file in
// /etc/opencode (or the platform's equivalent) cannot turn tools on.
func TestEveryCallHidesTheSystemConfigDir(t *testing.T) {
	relay := &LocalModelRelay{BaseURL: "http://127.0.0.1:9/v1", Token: strings.Repeat("r", 40), Model: "gpt-6.2-sol"}
	for _, c := range []struct {
		name, model string
		provider    *ModelProvider
	}{
		{"keyless", "opencode/big-pickle", nil},
		{"key file", "openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: strings.Repeat("k", 24)}},
		{"relay", GatewayProvider + "/gpt-6.2-sol", RelayProvider(relay)},
		{"native", "openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: strings.Repeat("k", 24), Native: &NativeModel{}}},
	} {
		ws := newWorkspace(t)
		spec := helperSpec(t, ws, "env")
		spec.OpenCodeModel, spec.OpenCodeProvider = c.model, c.provider
		p, err := prepare(spec)
		if err != nil {
			t.Fatalf("%s: %+v", c.name, err)
		}
		dir := p.env[ManagedConfigDirEnv]
		if !filepath.IsAbs(dir) || !strings.HasPrefix(dir, p.dir) {
			t.Fatalf("%s: %s=%q", c.name, ManagedConfigDirEnv, dir)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s: the directory exists: %v", c.name, err)
		}
	}
	// A command that is not an OpenCode call does not get it.
	ws := newWorkspace(t)
	p, err := prepare(helperSpec(t, ws, "env"))
	if err != nil || p.env[ManagedConfigDirEnv] != "" {
		t.Fatalf("%+v %v", err, p.env)
	}
}

// Through OpenCode 2.x the profile also turns off the start-up lookups of
// local model servers; the selected provider keeps its own entry, and a 1.x
// profile is unchanged.
func TestServerGenerationTurnsOffLocalDiscovery(t *testing.T) {
	key := &ModelProvider{ID: "openai", APIKey: strings.Repeat("k", 24)}
	before := managedOpenCodeEnv("openai/gpt-6.2-sol", key, time.Minute, nil, false)["OPENCODE_CONFIG_CONTENT"]
	for _, local := range LocalDiscoveryProviders {
		if strings.Contains(before, local) {
			t.Fatalf("1.x profile changed: %s", before)
		}
	}
	type profile struct {
		Provider map[string]struct {
			Options map[string]any `json:"options"`
		} `json:"provider"`
		Enabled []string `json:"enabled_providers"`
	}
	var got profile
	after := managedOpenCodeEnv("openai/gpt-6.2-sol", key, time.Minute, nil, true)["OPENCODE_CONFIG_CONTENT"]
	if err := json.Unmarshal([]byte(after), &got); err != nil {
		t.Fatal(err)
	}
	for _, local := range LocalDiscoveryProviders {
		if base, ok := got.Provider[local].Options["baseURL"]; !ok || base != "" {
			t.Fatalf("%s: %s", local, after)
		}
	}
	if got.Provider["openai"].Options["apiKey"] == nil || len(got.Enabled) != 1 || got.Enabled[0] != "openai" {
		t.Fatalf("selected provider: %s", after)
	}
	// Keyless: there was no provider block, the lookups are still off.
	var keyless profile
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("opencode/big-pickle", nil, time.Minute, nil, true)["OPENCODE_CONFIG_CONTENT"]), &keyless); err != nil {
		t.Fatal(err)
	}
	if len(keyless.Provider) != len(LocalDiscoveryProviders) {
		t.Fatalf("keyless: %+v", keyless.Provider)
	}
	// A local provider chosen as the model keeps its own endpoint.
	ollama := &ModelProvider{ID: "ollama", APIKey: strings.Repeat("k", 24), BaseURL: "http://127.0.0.1:11434/v1", OpenAICompatible: true}
	var local profile
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("ollama/qwen", ollama, time.Minute, nil, true)["OPENCODE_CONFIG_CONTENT"]), &local); err != nil {
		t.Fatal(err)
	}
	if local.Provider["ollama"].Options["baseURL"] != "http://127.0.0.1:11434/v1" {
		t.Fatalf("selected local provider lost its endpoint: %+v", local.Provider["ollama"])
	}
}

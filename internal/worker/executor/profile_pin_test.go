package executor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// pinnedProviders are one provider of every branch of the managed profile:
// the relay, a credential of OpenAI and of Anthropic, an OpenAI-compatible
// endpoint, a native model with its own limits and a model that needs no
// key.
func pinnedProviders() map[string]struct {
	model    string
	provider *ModelProvider
} {
	relay := &LocalModelRelay{BaseURL: "http://127.0.0.1:4567/v1", Token: "tok-0123456789abcdef0123456789abcdef", Model: "claude-opus-5-5",
		OutputTokens: 16384, ContextTokens: 262144 + 16384 + 16384}
	return map[string]struct {
		model    string
		provider *ModelProvider
	}{
		"relay":     {"codeye-gateway/claude-opus-5-5", RelayProvider(relay)},
		"openai":    {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}},
		"anthropic": {"anthropic/claude-sonnet-5-5", &ModelProvider{ID: "anthropic", APIKey: "sk-ant-test-0123456789"}},
		"compat":    {"local/qwen/coder", &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9/v1", OpenAICompatible: true}},
		"native": {"internal/alias", &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/anthropic", ID: "upstream/model", Limit: map[string]int{"context": 200000, "output": 32000},
			Headers: map[string]string{"X-Test": "fixture"}}}},
		"keyless": {"opencode/big-pickle", nil},
	}
}

// Without effort or role settings the whole managed environment of every
// provider branch stays byte for byte what it was before those settings
// existed, so a review run without them sends the same model requests.
func TestProfilesWithoutRoleSettingsUnchanged(t *testing.T) {
	want := map[string]string{
		"relay":     "e228f74d48db2c346f74f2a1a86656ef15971e910e608d51984e5fb14f6333bd",
		"openai":    "dd33be2f4db2fd75cb5d3fd58af68b33c501f19b4b02ed1c5f889fb7d853d170",
		"anthropic": "1a4b70c26bb3b2dce97769d29cffb330b9517e7039a6052ab9f7de77059fdce5",
		"compat":    "45f425e7aaa929af57744a94ce3e347cf9b2e84e8410d9c5480c7eb433ec47f7",
		"native":    "fbf4d6c108a1ec4bce135abe33b33eb5f507eb2cb614ad868561deeaa1958024",
		"keyless":   "e154c847e8530109b82ef41a56f4fdfaab4f2bee8757c54b2f97ca88ca2e7aff",
	}
	for name, c := range pinnedProviders() {
		env := managedOpenCodeEnv(c.model, c.provider, 600*time.Second)
		data, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != want[name] {
			t.Errorf("%s profile changed: %s\n%s", name, got, env["OPENCODE_CONFIG_CONTENT"])
		}
	}
}

// The effort and the call's output cap go into the selected model's entry:
// reasoningEffort for the OpenAI SDKs (Responses and OpenAI-compatible,
// which the relay is), effort for the Anthropic SDK, nothing for a kind
// whose option was not verified. The relay's output cap travels in its own
// limits (LocalModelRelay.OutputTokens).
func TestEffortAndOutputInProfile(t *testing.T) {
	models := func(t *testing.T, env map[string]string) map[string]map[string]any {
		t.Helper()
		var s struct {
			Provider map[string]struct {
				Models map[string]map[string]any `json:"models"`
			} `json:"provider"`
		}
		if err := json.Unmarshal([]byte(env["OPENCODE_CONFIG_CONTENT"]), &s); err != nil {
			t.Fatal(err)
		}
		out := map[string]map[string]any{}
		for _, p := range s.Provider {
			for name, m := range p.Models {
				out[name] = m
			}
		}
		return out
	}
	want := map[string]string{"relay": "reasoningEffort", "openai": "reasoningEffort", "anthropic": "effort", "compat": "reasoningEffort", "native": "effort", "keyless": ""}
	for name, c := range pinnedProviders() {
		if got := EffortOption(c.provider); got != want[name] {
			t.Errorf("%s: effort option %q, want %q", name, got, want[name])
		}
		if c.provider == nil {
			continue
		}
		c.provider.Effort, c.provider.OutputTokens, c.provider.ContextTokens = "high", 24000, 300000
		_, modelName, _ := strings.Cut(c.model, "/")
		entry := models(t, managedOpenCodeEnv(c.model, c.provider, 600*time.Second))[modelName]
		options, _ := entry["options"].(map[string]any)
		if options[want[name]] != "high" || len(options) != 1 {
			t.Errorf("%s: model options %v", name, entry["options"])
		}
		limit, _ := entry["limit"].(map[string]any)
		context := float64(300000)
		if name == "native" {
			context = 200000 // the operator's own context limit stays
		}
		if name != "relay" && (limit["output"] != float64(24000) || limit["context"] != context) {
			t.Errorf("%s: limit %v", name, entry["limit"])
		}
	}
	// A provider kind without a verified option carries no effort.
	google := &ModelProvider{ID: "google", APIKey: "k-0123456789", Effort: "high"}
	native := &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9/v1", Native: &NativeModel{Package: "@ai-sdk/google"}, Effort: "high"}
	for _, p := range []*ModelProvider{google, native} {
		if EffortOption(p) != "" || strings.Contains(managedOpenCodeEnv(p.ID+"/m", p, 0)["OPENCODE_CONFIG_CONTENT"], "high") {
			t.Fatalf("%s carries an effort", p.ID)
		}
	}
}

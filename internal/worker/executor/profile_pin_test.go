package executor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type pinnedProvider struct {
	model    string
	provider *ModelProvider
	timeout  time.Duration
}

// pinnedProviders are one provider of every branch of the managed profile:
// a credential of OpenAI (with and without an endpoint) and of Anthropic, an
// OpenAI-compatible endpoint, native models with and without their own
// limits and with compatibility settings, a native model of OpenCode's own
// provider (no package), a model that needs no key, and a call without a
// time limit.
func pinnedProviders() map[string]pinnedProvider {
	const limit = 600 * time.Second
	return map[string]pinnedProvider{
		"openai":      {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}, limit},
		"openai-base": {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789"}, limit},
		"anthropic":   {"anthropic/claude-sonnet-5-5", &ModelProvider{ID: "anthropic", APIKey: "sk-ant-test-0123456789"}, limit},
		"compat":      {"local/qwen/coder", &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9/v1", OpenAICompatible: true}, limit},
		"native": {"internal/alias", &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/anthropic", ID: "upstream/model", Limit: map[string]int{"context": 200000, "output": 32000},
			Headers: map[string]string{"X-Test": "fixture"}}}, limit},
		"native-unlimited": {"internal/alias", &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/openai-compatible", ID: "upstream/model"}}, limit},
		"native-compat": {"local/Local LLM", &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/openai-compatible", ID: "Local LLM", Name: "Local LLM", Limit: map[string]int{"context": 131072, "output": 8192},
			Compatibility: map[string]any{"maxTokensField": "max_tokens", "streamUsage": true}}}, limit},
		"native-opencode": {"opencode/alias", &ModelProvider{ID: "opencode", APIKey: "k-zen-0123456789", Native: &NativeModel{ID: "big-pickle"}}, limit},
		"keyless":         {"opencode/big-pickle", nil, limit},
		"no-timeout":      {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}, 0},
	}
}

// The managed environment of a message is pinned byte for byte for every
// provider branch: without tools, without tools at an effort, with the
// platform's tools, and with both. A change here changes the request every
// conversation of an analysis sends.
func TestConversationProfilesArePinned(t *testing.T) {
	want := map[string][4]string{
		"anthropic":        {"b7398edf79fda03f", "a5a4e43a6cccc3a0", "90721e364f03162d", "dd0d2a0837ddb569"},
		"compat":           {"b346e8ef1c088328", "ed967efdf4e360b0", "b967299016eed212", "95fd76b57002c0a6"},
		"keyless":          {"752d14de316ea9be", "752d14de316ea9be", "f4b673d99ab33c69", "f4b673d99ab33c69"},
		"native":           {"193dcdadfe40baa2", "250d2f73b9580077", "784e88cd0c01c2c9", "e5252c6472eedc84"},
		"native-compat":    {"a8301e0a9387d40b", "56ade35c4e129d57", "b42980f9f9aaba53", "8f02c22eed549524"},
		"native-opencode":  {"28d7c65dd3d4bd82", "28d7c65dd3d4bd82", "dd6e8a667c98a27c", "dd6e8a667c98a27c"},
		"native-unlimited": {"642873e00c42da03", "a257691034009ddd", "4ab16700e39a4c90", "f0b3d243ddee8c19"},
		"no-timeout":       {"bee54ffd20883331", "1a6ba6e1f5823c03", "d09c08ec457913f3", "df7e29289ad38810"},
		"openai":           {"e15c96274c9c206f", "e1bdbac2059ce991", "6bbaea0f2bd0cca4", "db9984c9499c026a"},
		"openai-base":      {"b4125333d5b45298", "d06da80a8a9e8f64", "7a42685611856bd0", "b1695af704bbf4c6"},
	}
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	for name, c := range pinnedProviders() {
		for i, form := range []struct {
			effort string
			tools  *ToolEndpoint
		}{{"", nil}, {"high", nil}, {"", tools}, {"high", tools}} {
			if c.provider != nil {
				c.provider.Effort = form.effort
			}
			env := managedOpenCodeEnv(c.model, c.provider, c.timeout, form.tools, true)
			data, err := json.Marshal(env)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			if got := hex.EncodeToString(sum[:8]); got != want[name][i] {
				t.Errorf("%s profile %d changed: %s\n%s", name, i, got, env["OPENCODE_CONFIG_CONTENT"])
			}
		}
	}
}

// The effort goes into the selected model's entry: reasoningEffort for the
// OpenAI SDKs (Responses and OpenAI-compatible), effort for the Anthropic
// SDK, nothing for a kind whose option was not verified.
func TestEffortInProfile(t *testing.T) {
	want := map[string]string{"openai": "reasoningEffort", "openai-base": "reasoningEffort", "anthropic": "effort", "compat": "reasoningEffort",
		"native": "effort", "native-unlimited": "reasoningEffort", "native-opencode": "", "keyless": "", "no-timeout": "reasoningEffort"}
	for name, c := range pinnedProviders() {
		if name == "native-compat" {
			// OpenCode 2.x's own form of the entry: TestNativeCompatibilityProfile.
			continue
		}
		if got := EffortOption(c.provider); got != want[name] {
			t.Errorf("%s: effort option %q, want %q", name, got, want[name])
		}
		if c.provider == nil {
			continue
		}
		c.provider.Effort = "high"
		_, modelName, _ := strings.Cut(c.model, "/")
		var s struct {
			Provider map[string]struct {
				Models map[string]map[string]any `json:"models"`
			} `json:"provider"`
		}
		if err := json.Unmarshal([]byte(managedOpenCodeEnv(c.model, c.provider, 600*time.Second, nil, true)["OPENCODE_CONFIG_CONTENT"]), &s); err != nil {
			t.Fatal(err)
		}
		entry := s.Provider[c.provider.ID].Models[modelName]
		options, _ := entry["options"].(map[string]any)
		if (want[name] == "" && entry["options"] != nil) || (want[name] != "" && (options[want[name]] != "high" || len(options) != 1)) {
			t.Errorf("%s: model options %v", name, entry["options"])
		}
	}
	// A provider kind without a verified option carries no effort.
	google := &ModelProvider{ID: "google", APIKey: "k-0123456789", Effort: "high"}
	native := &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9/v1", Native: &NativeModel{Package: "@ai-sdk/google"}, Effort: "high"}
	for _, p := range []*ModelProvider{google, native} {
		if EffortOption(p) != "" || strings.Contains(managedOpenCodeEnv(p.ID+"/m", p, 0, nil, true)["OPENCODE_CONFIG_CONTENT"], "high") {
			t.Fatalf("%s carries an effort", p.ID)
		}
	}
}

// A message with the platform's tools offers the codeye_* tools through its
// loopback endpoint and nothing else: every other tool is off and denied,
// and the selected model declares tool calls. Only the provider kinds whose
// tool calls were verified may have them.
func TestToolProfileOffersOnlyPlatformTools(t *testing.T) {
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	for name, c := range pinnedProviders() {
		verified := name != "compat" && name != "keyless" && name != "native-opencode"
		if ToolCallVerified(c.provider) != verified {
			t.Fatalf("%s: verified %v", name, !verified)
		}
		if !verified || name == "native-compat" {
			// OpenCode 2.x's own form: TestNativeToolProfileCarriesOnlyThePlatformTools.
			continue
		}
		var s struct {
			Permission map[string]string `json:"permission"`
			Tools      map[string]bool   `json:"tools"`
			MCP        map[string]struct {
				Type    string            `json:"type"`
				URL     string            `json:"url"`
				Headers map[string]string `json:"headers"`
				OAuth   *bool             `json:"oauth"`
			} `json:"mcp"`
			Provider map[string]struct {
				Models map[string]map[string]any `json:"models"`
			} `json:"provider"`
		}
		if err := json.Unmarshal([]byte(ManagedProfile(c.model, c.provider, c.timeout, tools)), &s); err != nil {
			t.Fatal(err)
		}
		m := s.MCP[ToolServer]
		if len(s.MCP) != 1 || m.Type != "remote" || m.URL != tools.URL || m.Headers["Authorization"] != "Bearer "+tools.Token || m.OAuth == nil || *m.OAuth {
			t.Fatalf("%s: mcp %+v", name, s.MCP)
		}
		if len(s.Tools) != 2 || s.Tools["*"] || !s.Tools["codeye_*"] || len(s.Permission) != 2 || s.Permission["*"] != "deny" || s.Permission["codeye_*"] != "allow" {
			t.Fatalf("%s: tools %v permission %v", name, s.Tools, s.Permission)
		}
		_, model, _ := strings.Cut(c.model, "/")
		if s.Provider[c.provider.ID].Models[model]["tool_call"] != true {
			t.Fatalf("%s: model entry %v", name, s.Provider[c.provider.ID].Models[model])
		}
	}
	for _, bad := range []*ToolEndpoint{
		{URL: "http://localhost:40001/mcp", Token: tools.Token}, {URL: "http://127.0.0.1:40001/other", Token: tools.Token},
		{URL: "https://127.0.0.1:40001/mcp", Token: tools.Token}, {URL: tools.URL, Token: "short"}, {URL: tools.URL, Token: tools.Token + "\n"},
	} {
		if bad.valid() {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if !tools.valid() {
		t.Fatal("refused a valid endpoint")
	}
}

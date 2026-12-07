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
// the relay, a credential of OpenAI (with and without an endpoint) and of
// Anthropic, an OpenAI-compatible endpoint, native models with and without
// their own limits, a native model of OpenCode's own provider (no package),
// a model that needs no key, and a call without a time limit.
func pinnedProviders() map[string]pinnedProvider {
	relay := &LocalModelRelay{BaseURL: "http://127.0.0.1:4567/v1", Token: "tok-0123456789abcdef0123456789abcdef", Model: "claude-opus-5-5",
		OutputTokens: 16384, ContextTokens: 262144 + 16384 + 16384}
	const limit = 600 * time.Second
	return map[string]pinnedProvider{
		"relay":       {"codeye-gateway/claude-opus-5-5", RelayProvider(relay), limit},
		"openai":      {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}, limit},
		"openai-base": {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789"}, limit},
		"anthropic":   {"anthropic/claude-sonnet-5-5", &ModelProvider{ID: "anthropic", APIKey: "sk-ant-test-0123456789"}, limit},
		"compat":      {"local/qwen/coder", &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9/v1", OpenAICompatible: true}, limit},
		"native": {"internal/alias", &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/anthropic", ID: "upstream/model", Limit: map[string]int{"context": 200000, "output": 32000},
			Headers: map[string]string{"X-Test": "fixture"}}}, limit},
		"native-unlimited": {"internal/alias", &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
			Package: "@ai-sdk/openai-compatible", ID: "upstream/model"}}, limit},
		"native-opencode": {"opencode/alias", &ModelProvider{ID: "opencode", APIKey: "k-zen-0123456789", Native: &NativeModel{ID: "big-pickle"}}, limit},
		"keyless":         {"opencode/big-pickle", nil, limit},
		"no-timeout":      {"openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}, 0},
	}
}

// Without effort or role settings the whole managed environment of every
// provider branch stays byte for byte what it was before those settings
// existed, so a review run without them sends the same model requests. The
// digests were computed with the code before those settings existed.
func TestProfilesWithoutRoleSettingsUnchanged(t *testing.T) {
	want := map[string]string{
		"relay":            "e228f74d48db2c346f74f2a1a86656ef15971e910e608d51984e5fb14f6333bd",
		"openai":           "dd33be2f4db2fd75cb5d3fd58af68b33c501f19b4b02ed1c5f889fb7d853d170",
		"openai-base":      "e9ff2d5281d23c41dd8ce242db9846d449da57a61b7d0371fe6569ed8dc5edba",
		"anthropic":        "1a4b70c26bb3b2dce97769d29cffb330b9517e7039a6052ab9f7de77059fdce5",
		"compat":           "45f425e7aaa929af57744a94ce3e347cf9b2e84e8410d9c5480c7eb433ec47f7",
		"native":           "fbf4d6c108a1ec4bce135abe33b33eb5f507eb2cb614ad868561deeaa1958024",
		"native-unlimited": "083bf05309936e5bcf0cdd823de6993a4b7781236327d100bd72a82eaef237d4",
		"native-opencode":  "f09913bb14fac9fe9efd52e7cef5ea146c1197a95342f21a0f4ee6f1bc2b3fb9",
		"keyless":          "e154c847e8530109b82ef41a56f4fdfaab4f2bee8757c54b2f97ca88ca2e7aff",
		"no-timeout":       "3b751aea0d8bc951d16b307e45ef88c983e1a77d4cb516b1b1b3e3962987665c",
	}
	for name, c := range pinnedProviders() {
		env := managedOpenCodeEnv(c.model, c.provider, c.timeout, nil, false)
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
	want := map[string]string{"relay": "reasoningEffort", "openai": "reasoningEffort", "openai-base": "reasoningEffort", "anthropic": "effort",
		"compat": "reasoningEffort", "native": "effort", "native-unlimited": "reasoningEffort", "native-opencode": "", "keyless": "", "no-timeout": "reasoningEffort"}
	for name, c := range pinnedProviders() {
		if got := EffortOption(c.provider); got != want[name] {
			t.Errorf("%s: effort option %q, want %q", name, got, want[name])
		}
		if c.provider == nil {
			continue
		}
		c.provider.Effort, c.provider.OutputTokens, c.provider.ContextTokens = "high", 24000, 300000
		_, modelName, _ := strings.Cut(c.model, "/")
		entry := models(t, managedOpenCodeEnv(c.model, c.provider, 600*time.Second, nil, false))[modelName]
		options, _ := entry["options"].(map[string]any)
		if (want[name] == "" && entry["options"] != nil) || (want[name] != "" && (options[want[name]] != "high" || len(options) != 1)) {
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
		if EffortOption(p) != "" || strings.Contains(managedOpenCodeEnv(p.ID+"/m", p, 0, nil, false)["OPENCODE_CONFIG_CONTENT"], "high") {
			t.Fatalf("%s carries an effort", p.ID)
		}
	}
}

// An exploring call offers the platform's codeye_* tools through its
// loopback endpoint and nothing else: every other tool is off and denied,
// and the selected model declares tool calls. Only the provider kinds whose
// tool calls were verified (an OpenAI or Anthropic credential) may explore;
// every other branch of the profile is refused before a process starts.
// The relay's Messages front is the only relay provider that may explore:
// OpenCode's Anthropic package against the relay's base URL, its token
// as the key, the model entry declaring tool calls, the effort as the
// Anthropic option. Its descriptor must declare the front for a Claude
// model; the chat completions front never explores.
func TestRelayFrontProfile(t *testing.T) {
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	relay := &LocalModelRelay{BaseURL: "http://127.0.0.1:4567/v1", Token: "tok-0123456789abcdef0123456789abcdef", Model: "claude-sonnet-5-5",
		ToolRoundTrips: RelayMessagesFront, OutputTokens: 16384, ContextTokens: 400000}
	front := RelayFrontProvider(relay)
	front.Effort = "medium"
	if !ToolCallVerified(front) || ToolCallVerified(RelayProvider(relay)) || EffortOption(front) != "effort" || !front.RelayFront() {
		t.Fatal("front provider kind")
	}
	if !validOpenCode("codeye-gateway/claude-sonnet-5-5", front) {
		t.Fatal("front refused")
	}
	var s struct {
		Provider map[string]struct {
			NPM     string                    `json:"npm"`
			Options map[string]any            `json:"options"`
			Models  map[string]map[string]any `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal([]byte(ManagedExploreProfile("codeye-gateway/claude-sonnet-5-5", front, time.Minute, tools)), &s); err != nil {
		t.Fatal(err)
	}
	p := s.Provider[GatewayProvider]
	m := p.Models["claude-sonnet-5-5"]
	if p.NPM != "@ai-sdk/anthropic" || p.Options["baseURL"] != relay.BaseURL || p.Options["apiKey"] != relay.Token || m["tool_call"] != true ||
		m["options"].(map[string]any)["effort"] != "medium" || m["limit"].(map[string]any)["context"] != float64(400000) {
		t.Fatalf("front profile %+v", p)
	}
	for _, bad := range []*LocalModelRelay{
		{BaseURL: relay.BaseURL, Token: relay.Token, Model: "gpt-6.2-sol", ToolRoundTrips: RelayMessagesFront},
		{BaseURL: relay.BaseURL, Token: relay.Token, Model: "claude-sonnet-5-5"},
	} {
		if ToolCallVerified(RelayFrontProvider(bad)) {
			t.Fatalf("explores without a declared front: %+v", bad)
		}
	}
	if (&LocalModelRelay{BaseURL: relay.BaseURL, Token: relay.Token, Model: "claude-sonnet-5-5", ToolRoundTrips: "chat"}).Valid("codeye-gateway/claude-sonnet-5-5") {
		t.Fatal("unknown front accepted")
	}
}

func TestExploreProfileOffersOnlyPlatformTools(t *testing.T) {
	tools := &ToolEndpoint{URL: "http://127.0.0.1:40001/mcp", Token: strings.Repeat("t", 43)}
	for name, c := range pinnedProviders() {
		verified := name == "openai" || name == "openai-base" || name == "anthropic" || name == "no-timeout"
		if ToolCallVerified(c.provider) != verified {
			t.Fatalf("%s: verified %v", name, !verified)
		}
		if !verified {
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
		if err := json.Unmarshal([]byte(ManagedExploreProfile(c.model, c.provider, c.timeout, tools)), &s); err != nil {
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

// TC-448: OpenCode sends min(declared output limit, its maximum), 32000
// unless OutputTokenMaxEnv sets it. The managed environment sets it to the
// declared cap only when that cap is above 32000; every other environment,
// a native model's own limit included, is the one the pins above hold.
func TestOutputTokenMaxOnlyAboveDefault(t *testing.T) {
	relay := func(output int) *ModelProvider {
		return RelayProvider(&LocalModelRelay{BaseURL: "http://127.0.0.1:4567/v1", Token: strings.Repeat("t", 32), Model: "claude-opus-5-5",
			OutputTokens: output, ContextTokens: 1 << 20})
	}
	key := func(output int) *ModelProvider {
		return &ModelProvider{ID: "anthropic", APIKey: "k", OutputTokens: output, ContextTokens: 1 << 20}
	}
	native := &ModelProvider{ID: "corp", APIKey: "k", Native: &NativeModel{Package: "@ai-sdk/anthropic", Limit: map[string]int{"context": 200000, "output": 64000}}}
	for name, c := range map[string]struct {
		model string
		p     *ModelProvider
		want  string
	}{
		"no provider":    {"opencode/big-pickle", nil, ""},
		"key, none":      {"anthropic/claude-opus-5-5", key(0), ""},
		"key, 32000":     {"anthropic/claude-opus-5-5", key(32000), ""},
		"key, 32001":     {"anthropic/claude-opus-5-5", key(32001), "32001"},
		"key, 64000":     {"anthropic/claude-opus-5-5", key(64000), "64000"},
		"relay, 16384":   {"codeye-gateway/claude-opus-5-5", relay(16384), ""},
		"relay, 65536":   {"codeye-gateway/claude-opus-5-5", relay(65536), "65536"},
		"front, 48000":   {"codeye-gateway/claude-opus-5-5", RelayFrontProvider(relay(48000).relay), "48000"},
		"native's limit": {"corp/m", native, ""},
	} {
		env := managedOpenCodeEnv(c.model, c.p, 10*time.Minute, nil, false)
		if got, set := env[OutputTokenMaxEnv]; got != c.want || set != (c.want != "") {
			t.Errorf("%s: %s=%q (set %v), want %q", name, OutputTokenMaxEnv, got, set, c.want)
		}
	}
	if OutputTokenMaxEnv != "OPENCODE_EXPERIMENTAL_OUTPUT_TOKEN_MAX" || OpenCodeOutputTokenMax != 32000 {
		t.Fatal("OpenCode 1.19.6's output maximum and its variable")
	}
}

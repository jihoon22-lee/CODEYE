package executor

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestManagedModelEnvironment(t *testing.T) {
	// An operator's ordinary tool environment cannot inject model config, keys or
	// a different provider endpoint into the managed profile.
	for _, key := range []string{"OPENCODE_API_KEY", "OPENCODE_CONFIG_CONTENT", "OPENCODE_SERVER_PASSWORD"} {
		if _, err := validateEnv(map[string]string{key: "example"}); err == nil {
			t.Fatalf("accepted %s", key)
		}
	}
	for _, s := range []string{"opencode/", "opencode/foo\n", "model", "/model", "Open/model", "opencode/safe/../../elsewhere", "p/a//b", "p/./m",
		"p/a ", "p/ a", "p/a  b", "p/a   b", strings.Repeat("p", 40) + "/" + strings.Repeat("a", 120), "p/a\tb", "p/a\nb", "p/a\u00a0b", "p/a\u3000b", "p q/model", "p /model", " p/model", "p/vendor/ model", "p/vendor /model", "p/a#b", "p/" + strings.Repeat("a", 129)} {
		if ValidOpenCodeModel(s) {
			t.Fatalf("accepted %q", s)
		}
	}
	for _, s := range []string{"opencode/big-pickle", "openai/gpt-6.2-sol", "anthropic/claude-opus-5-5", "openrouter/vendor/model:free",
		"local/Local LLM", "local/Two Words", "local/a b", strings.Repeat("p", 40) + "/" + strings.Repeat("a", 119), "local/vendor/Two Words:free", "local/" + strings.Repeat("a", 127) + "b"} {
		if !ValidOpenCodeModel(s) {
			t.Fatalf("rejected %q", s)
		}
	}
	// A key-backed provider must match the model's provider and have a
	// one-line key and an http(s) URL.
	key := &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789"}
	for name, ok := range map[string]bool{"openai/gpt-6.2-sol": true, "anthropic/claude": false} {
		if validOpenCode(name, key) != ok {
			t.Fatalf("%s with an openai key: want %v", name, ok)
		}
	}
	if !validOpenCode("openai/gpt-6.2-sol", nil) {
		t.Fatal("credential-free rule")
	}
	for _, bad := range []ModelProvider{{ID: "openai", APIKey: "a\nb"}, {ID: "openai"}, {ID: "openai", APIKey: "k", BaseURL: "ftp://x"},
		{ID: "openai", APIKey: "k", BaseURL: "http://u:p@127.0.0.1/v1"}} {
		if ValidProvider(&bad) {
			t.Fatalf("accepted %+v", bad)
		}
	}
	env := managedOpenCodeEnv("opencode/test", nil, 0, nil, false)
	var settings struct {
		Providers  []string `json:"enabled_providers"`
		Model      string
		Small      string `json:"small_model"`
		Permission string
		Share      string
		Tools      map[string]bool
	}
	if err := json.Unmarshal([]byte(env["OPENCODE_CONFIG_CONTENT"]), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Providers) != 1 || settings.Providers[0] != "opencode" || settings.Model != "opencode/test" || settings.Small != settings.Model ||
		settings.Permission != "deny" || settings.Share != "disabled" || len(settings.Tools) != 1 || settings.Tools["*"] {
		t.Fatal("unexpected model/tool permission policy")
	}
	for _, key := range []string{"OPENCODE_DISABLE_MODELS_FETCH", "OPENCODE_DISABLE_AUTOUPDATE", "OPENCODE_DISABLE_PROJECT_CONFIG", "OPENCODE_DISABLE_DEFAULT_PLUGINS"} {
		if env[key] != "1" {
			t.Fatalf("missing %s", key)
		}
	}
}

// A key-backed provider declares the model (OpenCode's offline catalog may
// not list it) and passes the key and endpoint only in the profile.
func TestProviderProfile(t *testing.T) {
	p := &ModelProvider{ID: "openai", APIKey: "sk-test-0123456789", BaseURL: "http://127.0.0.1:9/v1"}
	got := managedOpenCodeEnv("openai/gpt-6.2-sol", p, 600*time.Second, nil, false)["OPENCODE_CONFIG_CONTENT"]
	want := `{"autoupdate":false,"enabled_providers":["openai"],"formatter":false,"lsp":false,"model":"openai/gpt-6.2-sol","permission":"deny","plugin":[],"provider":{"openai":{"models":{"gpt-6.2-sol":{"name":"gpt-6.2-sol"}},"options":{"apiKey":"sk-test-0123456789","baseURL":"http://127.0.0.1:9/v1","chunkTimeout":600000,"headerTimeout":600000}}},"share":"disabled","small_model":"openai/gpt-6.2-sol","snapshot":false,"tools":{"*":false}}`
	if got != want {
		t.Fatalf("got %s", got)
	}
	compat := &ModelProvider{ID: "local", APIKey: "k", BaseURL: "http://127.0.0.1:9/v1", OpenAICompatible: true}
	var s struct {
		Provider map[string]struct {
			NPM    string                    `json:"npm"`
			Models map[string]map[string]any `json:"models"`
		}
	}
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("local/qwen/coder", compat, 0, nil, false)["OPENCODE_CONFIG_CONTENT"]), &s); err != nil {
		t.Fatal(err)
	}
	if s.Provider["local"].NPM != "@ai-sdk/openai-compatible" || s.Provider["local"].Models["qwen/coder"]["tool_call"] != false {
		t.Fatalf("%+v", s)
	}
	// The key is masked in recorded commands and output without the caller
	// listing it in Redact.
	if v := secretValues(Spec{OpenCodeProvider: p}); len(v) != 1 || v[0] != p.APIKey {
		t.Fatal(v)
	}
}

func TestNativeProviderProfileKeepsIsolationAndMasksHeaders(t *testing.T) {
	p := &ModelProvider{ID: "internal", BaseURL: "http://127.0.0.1:9000/v1", Native: &NativeModel{
		Package: "@ai-sdk/openai-compatible", ID: "upstream/model",
		Headers: map[string]string{"X-Test": "fixture", "Authorization": "Bearer private-token"},
	}}
	if !validOpenCode("internal/alias", p) || validOpenCode("unrelated/alias", p) {
		t.Fatal("native keyless provider validation")
	}
	var profile struct {
		Permission string          `json:"permission"`
		Plugin     []string        `json:"plugin"`
		Tools      map[string]bool `json:"tools"`
		Provider   map[string]struct {
			Options map[string]any            `json:"options"`
			Models  map[string]map[string]any `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("internal/alias", p, 0, nil, false)["OPENCODE_CONFIG_CONTENT"]), &profile); err != nil {
		t.Fatal(err)
	}
	provider := profile.Provider["internal"]
	if profile.Permission != "deny" || len(profile.Plugin) != 0 || len(profile.Tools) != 1 || profile.Tools["*"] ||
		provider.Options["apiKey"] != nil || provider.Options["baseURL"] != p.BaseURL || provider.Models["alias"]["tool_call"] != false || provider.Models["alias"]["id"] != "upstream/model" {
		t.Fatal("native provider profile failed keyless or isolation requirements")
	}
	secrets := secretValues(Spec{OpenCodeProvider: p})
	if output := redactString("Bearer private-token, private-token, fixture", secrets); strings.Contains(output, "private-token") || strings.Contains(output, "fixture") {
		t.Fatal("native header credentials survived redaction")
	}
	// The operator's own timeouts stay; the ones it left unset wait as long
	// as the call may run.
	p.Native.Timeouts = map[string]any{"headerTimeout": 120000, "timeout": false}
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("internal/alias", p, 600*time.Second, nil, false)["OPENCODE_CONFIG_CONTENT"]), &profile); err != nil {
		t.Fatal(err)
	}
	if o := profile.Provider["internal"].Options; o["headerTimeout"] != float64(120000) || o["timeout"] != false || o["chunkTimeout"] != float64(600000) {
		t.Fatalf("native timeouts %v", o)
	}
}

// The OpenCode switches a call may set carry no secret: the self-update
// switch and the log level of 2.x's private server. Every other OPENCODE_
// variable still counts as a credential (the managed profile sets its own).
func TestOpenCodeSwitchesAreNotCredentials(t *testing.T) {
	for key, sensitive := range map[string]bool{
		"OPENCODE_DISABLE_AUTOUPDATE": false, "OPENCODE_LOG_LEVEL": false, "opencode_log_level": false,
		"OPENCODE_CONFIG_CONTENT": true, "OPENCODE_SERVER_PASSWORD": true, "OPENCODE_PASSWORD": true, "OPENCODE_API_KEY": true,
	} {
		if got := isSensitiveEnv(key); got != sensitive {
			t.Errorf("%s: sensitive %v, want %v", key, got, sensitive)
		}
	}
}

func TestNativeCompatibilityProfile(t *testing.T) {
	newProvider := func(compat map[string]any) *ModelProvider {
		return &ModelProvider{ID: "local", APIKey: "fixture-key-0000000000", BaseURL: "http://127.0.0.1:9000/v1", Effort: "high",
			Native: &NativeModel{Package: "@ai-sdk/openai-compatible", ID: "upstream/two words", Name: "Local LLM", Limit: map[string]int{"context": 1048576, "output": 131072},
				Headers: map[string]string{"X-Route": "lab"}, Timeouts: map[string]any{"timeout": false}, Compatibility: compat}}
	}
	compat := map[string]any{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": false}
	type entry struct {
		Package       string            `json:"package"`
		Settings      map[string]any    `json:"settings"`
		Headers       map[string]string `json:"headers"`
		Compatibility map[string]any    `json:"compatibility"`
		Models        map[string]struct {
			ModelID      string         `json:"modelID"`
			Name         string         `json:"name"`
			Limit        map[string]int `json:"limit"`
			Capabilities map[string]any `json:"capabilities"`
			Settings     map[string]any `json:"settings"`
		} `json:"models"`
	}
	var two struct {
		Providers map[string]entry          `json:"providers"`
		Provider  map[string]map[string]any `json:"provider"`
		Enabled   []string                  `json:"enabled_providers"`
		Tools     map[string]bool           `json:"tools"`
		LSP       bool                      `json:"lsp"`
	}
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("local/Local LLM", newProvider(compat), time.Minute, nil, true)["OPENCODE_CONFIG_CONTENT"]), &two); err != nil {
		t.Fatal(err)
	}
	local := two.Providers["local"]
	model := local.Models["Local LLM"]
	if local.Package != "@ai-sdk/openai-compatible" || local.Settings["baseURL"] != "http://127.0.0.1:9000/v1" || local.Settings["apiKey"] != "fixture-key-0000000000" ||
		local.Settings["timeout"] != false || local.Settings["headerTimeout"] != float64(60000) || local.Settings["chunkTimeout"] != float64(60000) ||
		local.Headers["X-Route"] != "lab" || !reflect.DeepEqual(local.Compatibility, compat) {
		t.Fatalf("2.x connection: %+v", local)
	}
	if model.ModelID != "upstream/two words" || model.Name != "Local LLM" || model.Limit["context"] != 1048576 || model.Limit["output"] != 131072 ||
		model.Capabilities["tools"] != false || model.Settings["reasoningEffort"] != "high" {
		t.Fatalf("2.x model: %+v", model)
	}
	if _, legacy := two.Provider["local"]; legacy || len(two.Enabled) != 1 || two.Enabled[0] != "local" || two.Tools["*"] || two.LSP || len(two.Provider) != len(LocalDiscoveryProviders) {
		t.Fatalf("2.x profile around the entry: %+v", two)
	}
	// A native model without compatibility keeps the legacy entry on 2.x.
	var plain struct {
		Providers map[string]any `json:"providers"`
		Provider  map[string]any `json:"provider"`
	}
	if err := json.Unmarshal([]byte(managedOpenCodeEnv("local/Local LLM", newProvider(nil), time.Minute, nil, true)["OPENCODE_CONFIG_CONTENT"]), &plain); err != nil || plain.Providers != nil || plain.Provider["local"] == nil {
		t.Fatalf("no compatibility: %v %+v", err, plain)
	}
}

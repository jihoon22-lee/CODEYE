//go:build linux || windows

package executor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shareRun runs the environment helper as one OpenCode call of model through
// p and share, and returns what the child saw.
func shareRun(t *testing.T, p *ModelProvider, share *OpenCodeShare) (map[string]string, Result) {
	t.Helper()
	ws := newWorkspace(t)
	spec := helperSpec(t, ws, "env")
	spec.OpenCodeModel, spec.OpenCodeProvider, spec.OpenCodeShare = "openai/gpt-6.2-sol", p, share
	res := run(t, spec)
	if res.Status != StatusExited {
		return nil, res
	}
	var env []string
	if err := json.Unmarshal(res.Stdout.Data, &env); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	return got, res
}

// profileOf is the call's OPENCODE_CONFIG_CONTENT as a map.
func profileOf(t *testing.T, env map[string]string) map[string]any {
	t.Helper()
	var profile map[string]any
	if err := json.Unmarshal([]byte(env["OPENCODE_CONFIG_CONTENT"]), &profile); err != nil {
		t.Fatalf("%v: %q", err, env["OPENCODE_CONFIG_CONTENT"])
	}
	return profile
}

// TC-1020: the three modes' environments. The managed call keeps its isolated
// home and the key in the profile. store adds XDG_DATA_HOME and nothing else
// and its profile carries no key. home runs in the account's home with no XDG
// directory set. Both shared calls keep the whole deny set and the switches.
func TestOpenCodeLoginEnvironments(t *testing.T) {
	key := strings.Repeat("k", 24)
	managed, res := shareRun(t, &ModelProvider{ID: "openai", APIKey: key}, nil)
	if managed == nil {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(managed["OPENCODE_CONFIG_CONTENT"], key) {
		t.Fatal("the recorded profile shows the key")
	}
	if _, set := managed["XDG_DATA_HOME"]; set || !strings.Contains(managed["OPENCODE_CONFIG_CONTENT"], `"apiKey"`) || filepath.Dir(managed["HOME"]) != res.Command.TempDir {
		t.Fatalf("managed environment changed: %v", managed)
	}
	data := t.TempDir()
	store, res := shareRun(t, &ModelProvider{ID: "openai", KeyInStore: true}, &OpenCodeShare{Mode: LoginStore, DataHome: data})
	if store == nil {
		t.Fatalf("%+v", res)
	}
	want, _ := filepath.EvalSymlinks(data)
	if store["XDG_DATA_HOME"] != want || filepath.Dir(store["HOME"]) != res.Command.TempDir {
		t.Fatalf("store: XDG_DATA_HOME=%q HOME=%q", store["XDG_DATA_HOME"], store["HOME"])
	}
	home := t.TempDir()
	account, res := shareRun(t, nil, &OpenCodeShare{Mode: LoginHome, Home: home})
	if account == nil {
		t.Fatalf("%+v", res)
	}
	wantHome, _ := filepath.EvalSymlinks(home)
	if account["HOME"] != wantHome || account["USERPROFILE"] != wantHome {
		t.Fatalf("home: HOME=%q USERPROFILE=%q, want %q", account["HOME"], account["USERPROFILE"], wantHome)
	}
	for _, name := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		if _, set := account[name]; set {
			t.Errorf("home sets %s", name)
		}
		if name != "XDG_DATA_HOME" {
			if _, set := store[name]; set {
				t.Errorf("store sets %s", name)
			}
		}
	}
	// What a call carries besides the home is the same in every mode: temp
	// directories stay per run, the switches and the deny set stay.
	for name, env := range map[string]map[string]string{"managed": managed, "store": store, "home": account} {
		if !strings.Contains(env["TMPDIR"], "codeye-exec-") {
			t.Errorf("%s: TMPDIR %q is not a per-run directory", name, env["TMPDIR"])
		}
		for _, sw := range []string{"OPENCODE_DISABLE_AUTOUPDATE", "OPENCODE_DISABLE_PROJECT_CONFIG", "OPENCODE_DISABLE_DEFAULT_PLUGINS", "OPENCODE_DISABLE_MODELS_FETCH"} {
			if env[sw] != "1" {
				t.Errorf("%s: %s=%q", name, sw, env[sw])
			}
		}
		profile := profileOf(t, env)
		if profile["permission"] != "deny" || profile["model"] != "openai/gpt-6.2-sol" {
			t.Errorf("%s: deny set or model missing: %v", name, profile)
		}
		if tools, _ := profile["tools"].(map[string]any); tools["*"] != false {
			t.Errorf("%s: tools %v", name, profile["tools"])
		}
		if plugin, _ := profile["plugin"].([]any); plugin == nil || len(plugin) != 0 {
			t.Errorf("%s: plugin %v", name, profile["plugin"])
		}
		if name != "managed" && strings.Contains(env["OPENCODE_CONFIG_CONTENT"], "apiKey") {
			t.Errorf("%s: the profile carries an apiKey", name)
		}
	}
}

// TC-1021: a shared call is refused when its directory cannot be one: not
// absolute, missing, a file, overlapping the call's own directories or a
// protected root; a key beside a shared login and a keyless provider without
// one are refused too. Nothing is started.
func TestOpenCodeShareRefusals(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	keyless := &ModelProvider{ID: "openai", KeyInStore: true}
	for _, c := range []struct {
		name  string
		p     *ModelProvider
		share *OpenCodeShare
		code  string
	}{
		{"relative", keyless, &OpenCodeShare{Mode: LoginStore, DataHome: "data"}, "invalid_opencode_share"},
		{"missing", keyless, &OpenCodeShare{Mode: LoginStore, DataHome: filepath.Join(t.TempDir(), "absent")}, "invalid_opencode_share"},
		{"a file", keyless, &OpenCodeShare{Mode: LoginStore, DataHome: file}, "invalid_opencode_share"},
		{"home as a file", nil, &OpenCodeShare{Mode: LoginHome, Home: file}, "invalid_opencode_share"},
		{"store with a home", keyless, &OpenCodeShare{Mode: LoginStore, DataHome: t.TempDir(), Home: t.TempDir()}, "invalid_opencode_share"},
		{"home with a data home", nil, &OpenCodeShare{Mode: LoginHome, Home: t.TempDir(), DataHome: t.TempDir()}, "invalid_opencode_share"},
		{"unknown mode", nil, &OpenCodeShare{Mode: "both", Home: t.TempDir()}, "invalid_opencode_share"},
		{"a key beside the login", &ModelProvider{ID: "openai", APIKey: strings.Repeat("k", 24)}, &OpenCodeShare{Mode: LoginStore, DataHome: t.TempDir()}, "invalid_opencode_share"},
		{"keyless without a login", keyless, nil, "invalid_opencode_model"},
	} {
		ws := newWorkspace(t)
		spec := helperSpec(t, ws, "cwd")
		spec.OpenCodeModel, spec.OpenCodeProvider, spec.OpenCodeShare = "openai/gpt-6.2-sol", c.p, c.share
		res := run(t, spec)
		if res.Status != StatusRejected || res.Reason != c.code {
			t.Errorf("%s: %s %s", c.name, res.Status, res.Reason)
		}
	}
	// The data directory must not hold the workspace, the temporary parent or
	// a protected source path.
	parent := t.TempDir()
	ws := filepath.Join(parent, "work")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	for name, mutate := range map[string]func(*Spec) *OpenCodeShare{
		"holds the workspace": func(s *Spec) *OpenCodeShare { return &OpenCodeShare{Mode: LoginStore, DataHome: parent} },
		"inside the workspace": func(s *Spec) *OpenCodeShare {
			inner := filepath.Join(ws, "data")
			_ = os.Mkdir(inner, 0o700)
			return &OpenCodeShare{Mode: LoginStore, DataHome: inner}
		},
		"holds a protected source": func(s *Spec) *OpenCodeShare {
			s.ProtectedRoots = []string{filepath.Join(source, "project")}
			return &OpenCodeShare{Mode: LoginStore, DataHome: source}
		},
		"the temporary parent": func(s *Spec) *OpenCodeShare { return &OpenCodeShare{Mode: LoginStore, DataHome: s.TempParent} },
	} {
		spec := helperSpec(t, ws, "cwd")
		spec.OpenCodeModel, spec.OpenCodeProvider = "openai/gpt-6.2-sol", keyless
		spec.OpenCodeShare = mutate(&spec)
		res := run(t, spec)
		if res.Status != StatusRejected || res.Reason != "opencode_data_overlaps_workspace" {
			t.Errorf("%s: %s %s", name, res.Status, res.Reason)
		}
	}
}

// TC-1022: a keyless provider's profile is the keyed profile without the key:
// the model entry, endpoint and waits stay, so a model OpenCode's catalog
// does not list is still declared. The store's key is what OpenCode adds.
func TestKeylessProfileIsTheKeyedOneWithoutTheKey(t *testing.T) {
	key := strings.Repeat("k", 24)
	for _, base := range []string{"", "http://127.0.0.1:9/v1"} {
		keyed := managedOpenCodeEnv("openai/gpt-6.2-sol", &ModelProvider{ID: "openai", APIKey: key, BaseURL: base}, 0, nil, true)["OPENCODE_CONFIG_CONTENT"]
		bare := managedOpenCodeEnv("openai/gpt-6.2-sol", &ModelProvider{ID: "openai", KeyInStore: true, BaseURL: base}, 0, nil, true)["OPENCODE_CONFIG_CONTENT"]
		var profile map[string]any
		if err := json.Unmarshal([]byte(keyed), &profile); err != nil {
			t.Fatal(err)
		}
		options := profile["provider"].(map[string]any)["openai"].(map[string]any)["options"].(map[string]any)
		delete(options, "apiKey")
		want, _ := json.Marshal(profile)
		if bare != string(want) || strings.Contains(bare, "apiKey") || strings.Contains(bare, key) {
			t.Fatalf("base %q:\n keyless %s\n keyed-without-key %s", base, bare, want)
		}
	}
	// A native model keeps its entry and gains nothing: no apiKey either.
	native := &ModelProvider{ID: "local", KeyInStore: true, BaseURL: "http://127.0.0.1:9/v1", Native: &NativeModel{Package: "@ai-sdk/openai-compatible", Name: "Local LLM"}}
	if !validOpenCode("local/Local LLM", native) {
		t.Fatal("a keyless native model is not accepted")
	}
	if got := managedOpenCodeEnv("local/Local LLM", native, 0, nil, true)["OPENCODE_CONFIG_CONTENT"]; strings.Contains(got, "apiKey") || !strings.Contains(got, "127.0.0.1:9") {
		t.Fatalf("native profile: %s", got)
	}
	// Without the share the executor never accepts a keyless provider, and
	// the plain validator refuses a keyless relay.
	if validOpenCode("codeye-gateway/gpt-6.2-sol", &ModelProvider{ID: GatewayProvider, KeyInStore: true}) {
		t.Fatal("a keyless gateway provider is accepted")
	}
	if !ValidLogin("") || !ValidLogin("managed") || !ValidLogin("store") || !ValidLogin("home") || ValidLogin("both") {
		t.Fatal("login modes")
	}
}

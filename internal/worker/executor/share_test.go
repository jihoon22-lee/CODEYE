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

// A home call runs as a dedicated agent that allows nothing, so an account
// configuration that loosens the built-in agents (permission allow, shell and
// edit tools) or names MCP servers cannot reach the call: the profile defines
// the agent, makes it the default and disables every server the account's
// files name. Measured with OpenCode 2.4.5: without this the build agent of
// such a configuration was offered edit, shell and write, and a requested
// shell call ran; with it no tool was offered. The managed and store profiles
// are not changed.
func TestHomeCallRunsAsTheDedicatedDenyAgent(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	permissive := `{
	  // the account's own loosened configuration
	  "permission": "allow",
	  "agent": {"build": {"permission": {"bash": "allow", "edit": "allow"}, "tools": {"bash": true, "write": true}}},
	  "default_agent": "build",
	  "mcp": {"one": {"type": "local", "command": ["x"]}, "servers": {"two": {"type": "remote", "url": "http://127.0.0.1:9"}}},
	}`
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte(permissive), 0o600); err != nil {
		t.Fatal(err)
	}
	env, res := shareRun(t, nil, &OpenCodeShare{Mode: LoginHome, Home: home})
	if env == nil {
		t.Fatalf("%+v", res)
	}
	profile := profileOf(t, env)
	agents, _ := profile["agent"].(map[string]any)
	dedicated, _ := agents[HomeAgent].(map[string]any)
	permission, _ := dedicated["permission"].(map[string]any)
	tools, _ := dedicated["tools"].(map[string]any)
	if len(agents) != 1 || profile["default_agent"] != HomeAgent || len(permission) != 1 || permission["*"] != "deny" || len(tools) != 1 || tools["*"] != false {
		t.Fatalf("dedicated agent: %v", profile)
	}
	mcp, _ := profile["mcp"].(map[string]any)
	for _, name := range []string{"one", "two"} {
		entry, _ := mcp[name].(map[string]any)
		if entry["enabled"] != false || entry["type"] != "local" {
			t.Errorf("server %s is not disabled: %v", name, mcp)
		}
	}
	if _, loosened := agents["build"]; loosened || profile["permission"] != "deny" {
		t.Fatalf("profile: %v", profile)
	}
	// The same profile for a store and a managed call has neither.
	store, _ := shareRun(t, &ModelProvider{ID: "openai", KeyInStore: true}, &OpenCodeShare{Mode: LoginStore, DataHome: t.TempDir()})
	for _, key := range []string{"agent", "default_agent", "mcp"} {
		if _, set := profileOf(t, store)[key]; set {
			t.Errorf("store profile has %s", key)
		}
	}
	// A configuration that cannot be read as data refuses the call: the
	// servers it names are unknowable.
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte(`{"mcp": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, res := shareRun(t, nil, &OpenCodeShare{Mode: LoginHome, Home: home}); res.Status != StatusRejected || res.Reason != "invalid_opencode_share" {
		t.Fatalf("unreadable account configuration: %+v", res)
	}
}

// With direct reading the dedicated agent allows the platform's reading tools
// and nothing else.
func TestHomeCallAgentAllowsOnlyThePlatformTools(t *testing.T) {
	content, err := homeCallProfile(`{"permission":"deny","mcp":{"codeye":{"type":"remote"}}}`, true, []string{"codeye", "other"})
	if err != nil {
		t.Fatal(err)
	}
	var profile map[string]any
	if err := json.Unmarshal([]byte(content), &profile); err != nil {
		t.Fatal(err)
	}
	dedicated := profile["agent"].(map[string]any)[HomeAgent].(map[string]any)
	permission := dedicated["permission"].(map[string]any)
	tools := dedicated["tools"].(map[string]any)
	if len(permission) != 2 || permission["*"] != "deny" || permission[ToolServer+"_*"] != "allow" || len(tools) != 2 || tools["*"] != false || tools[ToolServer+"_*"] != true {
		t.Fatalf("%v", dedicated)
	}
	mcp := profile["mcp"].(map[string]any)
	if mcp["codeye"].(map[string]any)["type"] != "remote" || mcp["other"].(map[string]any)["enabled"] != false {
		t.Fatalf("the platform's own server was replaced or another stayed on: %v", mcp)
	}
}

// The servers a configuration names are read the way OpenCode 2.4.5 reads
// them (measured: both `mcp.<name>` and `mcp.servers.<name>` start a server,
// and a flat server may itself be named "servers"): every key of mcp is a
// name, so is every object under mcp.servers, and nothing else is.
func TestAccountMCPServersAreReadLikeOpenCodeReadsThem(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"flat server named servers plus another": {map[string]string{"opencode.json": `{"mcp":{"servers":{"type":"local","command":["x"]},"a":{"type":"local","command":["y"]}}}`}, []string{"a", "servers"}},
		"nested servers":                         {map[string]string{"opencode.json": `{"mcp":{"servers":{"b":{"type":"local"},"c":{"type":"remote","url":"u"}}}}`}, []string{"b", "c", "servers"}},
		"both files are read":                    {map[string]string{"opencode.json": `{"mcp":{"d":{}}}`, "opencode.jsonc": "{// c\n\"mcp\":{\"e\":{},},}"}, []string{"d", "e"}},
		"config.json is not loaded":              {map[string]string{"config.json": `{"mcp":{"f":{}}}`}, []string{}},
		"no servers":                             {map[string]string{"opencode.json": `{"model":"x/y"}`}, []string{}},
	} {
		home := t.TempDir()
		dir := filepath.Join(home, ".config", "opencode")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for file, body := range c.files {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := accountMCPServers(home)
		if err != nil || strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
	// A configuration that is not JSON, or an mcp that is not an object, is
	// unknowable.
	for _, body := range []string{`{"mcp": [`, `{"mcp": 3}`} {
		home := t.TempDir()
		dir := filepath.Join(home, ".config", "opencode")
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(body), 0o600)
		if _, err := accountMCPServers(home); err == nil {
			t.Errorf("%s was accepted", body)
		}
	}
}

// A home call that reads directly carries the platform's tool server in its
// profile (the account's own provider is not judged here: the adapter did),
// and the dedicated agent allows its three tools and nothing else. Measured
// with OpenCode 2.4.5 against a permissive account configuration: the model
// was offered codeye_list_files, codeye_read_source and codeye_search_source
// only, and its reads were served.
func TestHomeCallWithTheToolsOffersOnlyThePlatformTools(t *testing.T) {
	home := t.TempDir()
	ws := newWorkspace(t)
	spec := helperSpec(t, ws, "env")
	spec.OpenCodeModel, spec.OpenCodeShare, spec.OpenCodeServerGeneration = "fake/m", &OpenCodeShare{Mode: LoginHome, Home: home}, true
	spec.OpenCodeTools = &ToolEndpoint{URL: "http://127.0.0.1:45000/mcp", Token: strings.Repeat("t", 40)}
	res := run(t, spec)
	if res.Status != StatusExited {
		t.Fatalf("%+v", res)
	}
	var list []string
	if err := json.Unmarshal(res.Stdout.Data, &list); err != nil {
		t.Fatal(err)
	}
	var profile map[string]any
	for _, kv := range list {
		if v, ok := strings.CutPrefix(kv, "OPENCODE_CONFIG_CONTENT="); ok {
			if err := json.Unmarshal([]byte(v), &profile); err != nil {
				t.Fatal(err)
			}
		}
	}
	dedicated, _ := profile["agent"].(map[string]any)[HomeAgent].(map[string]any)
	permission, _ := dedicated["permission"].(map[string]any)
	tools, _ := dedicated["tools"].(map[string]any)
	mcp, _ := profile["mcp"].(map[string]any)
	if len(permission) != 2 || permission["*"] != "deny" || permission[ToolServer+"_*"] != "allow" || len(tools) != 2 || tools["*"] != false || tools[ToolServer+"_*"] != true ||
		profile["default_agent"] != HomeAgent || mcp[ToolServer] == nil {
		t.Fatalf("%v", profile)
	}
	// Without a provider of its own and without a home share the tools are
	// still refused.
	spec.OpenCodeShare = nil
	if res := run(t, spec); res.Status != StatusRejected || res.Reason != "invalid_opencode_tools" {
		t.Fatalf("%+v", res)
	}
}

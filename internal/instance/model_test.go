package instance

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// fakeHome is a home with an executable ~/.opencode/bin/opencode and
// optional OpenCode auth.json and opencode.json; the real home is never read.
func fakeHome(t *testing.T, auth, ocConfig string) ModelEnv {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, ".opencode", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		p := filepath.Join(home, ".local", "share", "opencode")
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "auth.json"), []byte(auth), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ocConfig != "" {
		p := filepath.Join(home, ".config", "opencode")
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "opencode.json"), []byte(ocConfig), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ModelEnv{Getenv: func(string) string { return "" }, Home: home}
}

func modelConfig(t *testing.T, model string) (*Config, Layout) {
	t.Helper()
	base := t.TempDir()
	state := filepath.Join(base, "state")
	extra := ""
	if model != "" {
		extra = `,"agent":{"model":` + model + `}`
	}
	c, err := Parse([]byte(cfg(state, extra)), tools)
	if err != nil {
		t.Fatal(err)
	}
	return c, Layout{Root: state}
}

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// up stores the first key variable that is set; the file is private and
// rewritten only when the key changes. Resolution then picks the
// provider's default model and the user's OpenCode install.
func TestModelSecretFromEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	c, layout := modelConfig(t, "")
	home := fakeHome(t, "", "")
	if m, err := ResolveModel(c, layout, home); m != nil || err != nil {
		t.Fatalf("no key: %+v %v", m, err)
	}
	if s, err := WriteModelSecretFromEnv(layout, env(nil)); err != nil || s.Changed || s.Provider != "" {
		t.Fatalf("%+v %v", s, err)
	}
	const key = "sk-test-from-env-0123456789"
	s, err := WriteModelSecretFromEnv(layout, env(map[string]string{"ANTHROPIC_API_KEY": "sk-ant", "OPENAI_API_KEY": key}))
	if err != nil || !s.Changed || s.Provider != "openai" || s.EnvVar != "OPENAI_API_KEY" {
		t.Fatalf("%+v %v", s, err)
	}
	st, err := os.Stat(layout.ModelSecret())
	dir, derr := os.Stat(layout.SecretsDir())
	if err != nil || derr != nil || st.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
		t.Fatalf("modes %v %v", st, dir)
	}
	raw, _ := os.ReadFile(layout.ModelSecret())
	if !bytes.Contains(raw, []byte(key)) || !bytes.Contains(raw, []byte(`"provider":"openai"`)) {
		t.Fatal("secret content")
	}
	again, err := WriteModelSecretFromEnv(layout, env(map[string]string{"OPENAI_API_KEY": key}))
	if err != nil || again.Changed {
		t.Fatal("unchanged key rewritten")
	}
	m, err := ResolveModel(c, layout, home)
	if err != nil || m.ID != "openai/gpt-6.2-sol" || m.CredentialFile != layout.ModelSecret() || m.Source != ModelSourceSecret ||
		m.OpenCode != filepath.Join(home.Home, ".opencode", "bin", "opencode") || m.Timeout != 600*time.Second || m.Notice != "" {
		t.Fatalf("%+v %v", m, err)
	}
	if !ModelProbeDue(layout, m) {
		t.Fatal("first probe not due")
	}
	if err := os.MkdirAll(layout.RunDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := RecordModelProbe(layout, m, true, ""); err != nil || ModelProbeDue(layout, m) {
		t.Fatal("probe record")
	}
	probe, _ := os.ReadFile(layout.ModelProbeRecord())
	if bytes.Contains(probe, []byte(key)) {
		t.Fatal("probe record holds the key")
	}
	// A failed probe keeps what the provider answered (A136); a verified
	// one and one that failed for another reason keep nothing of it.
	answered := &opencode.ProviderFailure{Status: 530, Error: "provider.internal"}
	if err := RecordModelProbeWith(layout, m.ProbeFingerprint(), false, "model_unavailable", true, answered); err != nil {
		t.Fatal(err)
	}
	if status, reason, f := ModelProbeDetail(layout, m); status != "failed" || reason != "model_unavailable" || f == nil || *f != *answered {
		t.Fatalf("detail %s %s %+v", status, reason, f)
	}
	if err := RecordModelProbeWith(layout, m.ProbeFingerprint(), false, "model_timeout", true, answered); err != nil {
		t.Fatal(err)
	}
	if _, _, f := ModelProbeDetail(layout, m); f != nil {
		t.Fatalf("a timeout kept provider detail %+v", f)
	}
	if err := RecordModelProbe(layout, m, true, ""); err != nil {
		t.Fatal(err)
	}
	// A new key changes the configuration: the probe is due again.
	time.Sleep(10 * time.Millisecond)
	if s, _ := WriteModelSecretFromEnv(layout, env(map[string]string{"OPENAI_API_KEY": key + "x"})); !s.Changed {
		t.Fatal("new key not stored")
	}
	if !ModelProbeDue(layout, m) {
		t.Fatal("probe not due after a key change")
	}
	if _, err := WriteModelSecretFromEnv(layout, env(map[string]string{"OPENAI_API_KEY": "two\nlines"})); err == nil || strings.Contains(err.Error(), "two") {
		t.Fatalf("multi-line key: %v", err)
	}
}

// Credential sources in order: agent.model.credential_file, the state
// secret, OpenCode's auth.json (type api only). The model: agent.model.name,
// the OpenCode config's model of that provider, the default table.
// A changed effort asks for a new probe, and so does a record of a check
// that held no conversation.
func TestProbeFingerprintFollowsModelSettings(t *testing.T) {
	m := &ResolvedModel{ID: "openai/gpt-6.2-sol", OpenCode: "/opt/opencode", CredentialFile: "/k.json"}
	base := m.ProbeFingerprint()
	if base != "conversation\x00openai/gpt-6.2-sol\x00/opt/opencode\x00/k.json" {
		t.Fatalf("fingerprint %q", base)
	}
	m.Effort = "medium"
	if m.ProbeFingerprint() == base {
		t.Fatal("the effort is not in the fingerprint")
	}
}

// A probe recorded without a settled tool check (the admin screen's check
// before it ends, or a check that was cut off) leaves a model of an OpenCode
// configuration file due; a model reached with a key has no tool check.
func TestModelProbeDueUntilTheToolsAreChecked(t *testing.T) {
	_, layout := modelConfig(t, "")
	if err := os.MkdirAll(layout.RunDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	m := &ResolvedModel{ID: "local/Local LLM", OpenCode: "/opt/opencode", ConfigFile: filepath.Join(t.TempDir(), "absent.json")}
	for name, record := range map[string]func() error{
		"plain":         func() error { return RecordModelProbeFor(layout, m.ProbeFingerprint(), true, "") },
		"not completed": func() error { return RecordModelProbeWith(layout, m.ProbeFingerprint(), true, "", false) },
	} {
		if err := record(); err != nil {
			t.Fatal(err)
		}
		if !ModelProbeDue(layout, m) {
			t.Errorf("%s: the tool check is not due", name)
		}
	}
	if err := RecordModelProbeWith(layout, m.ProbeFingerprint(), true, "", true); err != nil || ModelProbeDue(layout, m) {
		t.Fatalf("a probe with the tool check is not enough: %v", err)
	}
	key := &ResolvedModel{ID: "openai/gpt-6.2-sol", OpenCode: "/opt/opencode", CredentialFile: "/k.json"}
	if err := RecordModelProbeFor(layout, key.ProbeFingerprint(), true, ""); err != nil || ModelProbeDue(layout, key) {
		t.Fatalf("a model reached with a key: %v", err)
	}
}

// TC-1807: the settings that no longer do anything are read whatever their
// values, named, and change nothing about the model.
func TestRetiredModelSettingsAreIgnored(t *testing.T) {
	const now = `"name":"openai/gpt-6.2-sol","effort":"low"`
	const old = `,"review_max_calls":1,"review_parallel":99,"review_request_bytes":1,"review_output_tokens":null,"roles":{"probe":{"model":"x"}},"explore":true,"explore_budget":[],` +
		`"investigation_split":true,"investigation_perspectives":true,"repository_map":false,"review_supplements":"yes","review_path":"excerpt","recheck_static_off":true,"relay_file":""`
	c, _ := modelConfig(t, "{"+now+"}")
	d, layout := modelConfig(t, "{"+now+old+"}")
	if got := c.RetiredSettings(); got != nil || RetiredSettingsText(got) != "" {
		t.Fatalf("without retired settings: %v", got)
	}
	names := d.RetiredSettings()
	if len(names) != 14 || names[0] != "agent.model.relay_file" || !strings.HasPrefix(RetiredSettingsText(names), "settings no longer used: agent.model.relay_file, agent.model.review_max_calls, ") {
		t.Fatalf("%v", names)
	}
	if _, err := Parse([]byte(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"review_calls":1}}}`), tools); err == nil {
		t.Fatal("a setting that never existed was accepted")
	}
	if runtime.GOOS == "windows" {
		return // the OpenCode of fakeHome is a POSIX shell script
	}
	home := fakeHome(t, "", "")
	a, errA := ResolveModel(c, layout, home)
	b, errB := ResolveModel(d, layout, home)
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("%+v (%v)\n%+v (%v)", a, errA, b, errB)
	}
}

func TestModelResolutionOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	auth := `{"anthropic":{"type":"api","key":"sk-ant-0123"},"openai":{"type":"oauth","access":"x"}}`
	home := fakeHome(t, auth, `{"model":"anthropic/claude-sonnet-5-5"}`)

	// auth.json only: the first DefaultModels provider with an api entry,
	// the OpenCode config's model for it.
	c, layout := modelConfig(t, "")
	m, err := ResolveModel(c, layout, home)
	if err != nil || m.ID != "anthropic/claude-sonnet-5-5" || m.Source != ModelSourceOpenCode || m.CredentialFile != home.OpenCodeAuthFile() {
		t.Fatalf("auth: %+v %v", m, err)
	}
	// The state secret wins over auth.json; a bare name keeps its provider.
	if _, err := WriteModelSecretFromEnv(layout, env(map[string]string{"OPENAI_API_KEY": "sk-openai-0123"})); err != nil {
		t.Fatal(err)
	}
	c.Agent.Model = &Model{Name: "gpt-6.1-sol"}
	if m, err = ResolveModel(c, layout, home); err != nil || m.ID != "openai/gpt-6.1-sol" || m.Source != ModelSourceSecret {
		t.Fatalf("secret: %+v %v", m, err)
	}
	// A name of another provider falls through to auth.json for it.
	c.Agent.Model = &Model{Name: "anthropic/claude-opus-5-5", TimeoutSeconds: 30}
	if m, err = ResolveModel(c, layout, home); err != nil || m.ID != "anthropic/claude-opus-5-5" || m.Source != ModelSourceOpenCode || m.Timeout != 30*time.Second {
		t.Fatalf("named provider: %+v %v", m, err)
	}
	// An explicit credential file wins over both.
	explicit := filepath.Join(t.TempDir(), "key.json")
	if err := os.WriteFile(explicit, []byte(`{"schema_version":"0.1","provider":"local","api_key":"k","base_url":"http://127.0.0.1:1/v1","openai_compatible":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Agent.Model = &Model{CredentialFile: explicit, Name: "local/qwen/coder", OpenCode: "/opt/oc"}
	if m, err = ResolveModel(c, layout, home); err != nil || m.ID != "local/qwen/coder" || m.Source != ModelSourceConfig || m.OpenCode != "/opt/oc" {
		t.Fatalf("explicit: %+v %v", m, err)
	}
	// A name with a slash is PROVIDER/MODEL; it must match the key's provider.
	c.Agent.Model = &Model{CredentialFile: explicit, Name: "qwen/coder"}
	if _, err = ResolveModel(c, layout, home); err == nil {
		t.Fatal("credential of another provider accepted")
	}
	// No default for an unknown provider without a name.
	c.Agent.Model = &Model{CredentialFile: explicit}
	if _, err = ResolveModel(c, layout, home); err == nil {
		t.Fatal("unknown provider without a model name")
	}
	// A provider with no key anywhere still starts, with a notice.
	c.Agent.Model = &Model{Name: "mistral/large"}
	if m, err = ResolveModel(c, layout, home); err != nil || m.Source != ModelSourceNone || m.CredentialFile != "" || m.Notice == "" {
		t.Fatalf("keyless: %+v %v", m, err)
	}
	// A model whose only connection was the relay is not reached with a key
	// found elsewhere.
	relay := &Model{Name: "codeye-gateway/gpt-6.2-sol", Effort: "medium"}
	relay.RelayFile = json.RawMessage(`"/srv/relay.json"`)
	c.Agent.Model = relay
	if m, err = ResolveModel(c, layout, home); !errors.Is(err, ErrRelayRetired) || m != nil {
		t.Fatalf("relay: %+v %v", m, err)
	}
	// With another connection the retired setting changes nothing.
	relay.Name, relay.CredentialFile = "local/qwen/coder", explicit
	if m, err = ResolveModel(c, layout, home); err != nil || m.Source != ModelSourceConfig || m.Caller().Effort != "medium" {
		t.Fatalf("relay and a key file: %+v %v", m, err)
	}
	// A shared secret file is reported, not silently skipped.
	if err := os.Chmod(layout.ModelSecret(), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Agent.Model = nil
	if _, err = ResolveModel(c, layout, home); err == nil {
		t.Fatal("secret readable by others accepted")
	}
	// No OpenCode anywhere.
	if err := os.Chmod(layout.ModelSecret(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = ResolveModel(c, layout, ModelEnv{Home: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "OpenCode not found") || !strings.Contains(err.Error(), "https://opencode.ai/install") || !strings.Contains(err.Error(), "agent.model.opencode") {
		t.Fatalf("no opencode: %v", err)
	}
}

func TestNativeConfigReusesMatchingStoredAuth(t *testing.T) {
	home := fakeHome(t, `{"openai":{"type":"api","key":"stored-openai"},"corp":{"type":"api","key":"stored-corp"},"anthropic":{"type":"oauth","access":"unused"}}`, "")
	// This test exercises provider selection. Supply the known binary path
	// directly, since Windows does not represent the fixture's POSIX mode.
	home.Executable = filepath.Join(home.Home, ".opencode", "bin", "opencode")
	path := filepath.Join(home.Home, "opencode.jsonc")
	c, layout := modelConfig(t, `{"config_file":`+strconv.Quote(path)+`}`)
	for _, tc := range []struct {
		name, raw, model, source, endpoint string
		offline, fail                      bool
	}{
		{"model only", `{"model":"openai/m"}`, "openai/m", ModelSourceOpenCode, "", false, false},
		{"public offline", `{"model":"openai/m"}`, "", "", "", true, true},
		{"environment reference", `{"model":"openai/m","provider":{"openai":{"options":{"apiKey":"{env:OPENAI_API_KEY}"}}}}`, "openai/m", ModelSourceOpenCode, "", false, false},
		{"custom provider", `{"model":"corp/m","provider":{"corp":{"options":{"baseURL":"https://llm.example/v1"}}}}`, "corp/m", ModelSourceOpenCode, "https://llm.example/v1", true, false},
		{"inline key", `{"model":"corp/m","provider":{"corp":{"options":{"baseURL":"https://llm.example/v1","apiKey":"inline"}}}}`, "corp/m", ModelSourceOpenCodeConfig, "https://llm.example/v1", true, false},
		{"unrelated or OAuth key", `{"model":"anthropic/m"}`, "", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			c.Offline = tc.offline
			m, err := ResolveModel(c, layout, home)
			if tc.fail {
				if err == nil {
					t.Fatal("resolved unsupported native credentials or a public offline endpoint")
				}
				return
			}
			if err != nil || m.ID != tc.model || m.Source != tc.source || m.NativeEndpoint != tc.endpoint {
				t.Fatalf("resolution does not match native settings: %+v, %v", m, err)
			}
			if tc.source == ModelSourceOpenCode && m.CredentialFile != home.OpenCodeAuthFile() {
				t.Fatal("resolved credential is not the installed auth.json")
			}
		})
	}
}

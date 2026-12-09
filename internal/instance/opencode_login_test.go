package instance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// TC-1023: agent.model.opencode_login takes managed, store or home; a login
// OpenCode keeps itself is no alternative to a key file or a relay, and the
// data directory belongs to store alone and is an absolute, clean path.
func TestOpenCodeLoginSettingIsValidated(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	// Absolute paths in the platform's own form, as JSON strings.
	q := func(name string) string {
		b, _ := json.Marshal(filepath.Join(t.TempDir(), name))
		return string(b)
	}
	rawDir, _ := json.Marshal(filepath.Join(t.TempDir(), "a") + string(filepath.Separator) + ".." + string(filepath.Separator) + "oc-data")
	uncleaned := string(rawDir)
	for name, c := range map[string]struct {
		model string
		ok    bool
	}{
		"absent":                            {`{"name":"openai/gpt-6.2-sol"}`, true},
		"managed":                           {`{"opencode_login":"managed"}`, true},
		"store":                             {`{"opencode_login":"store","name":"openai/gpt-6.2-sol"}`, true},
		"store with a directory":            {`{"opencode_login":"store","opencode_data_dir":` + q("oc-data") + `}`, true},
		"home":                              {`{"opencode_login":"home"}`, true},
		"unknown":                           {`{"opencode_login":"both"}`, false},
		"store with a key file":             {`{"opencode_login":"store","credential_file":` + q("model.json") + `}`, false},
		"home with a relay":                 {`{"opencode_login":"home","relay_file":` + q("relay.json") + `}`, false},
		"a directory, no login":             {`{"opencode_data_dir":` + q("oc-data") + `}`, false},
		"a directory with home":             {`{"opencode_login":"home","opencode_data_dir":` + q("oc-data") + `}`, false},
		"a relative directory":              {`{"opencode_login":"store","opencode_data_dir":"data"}`, false},
		"an unclean directory":              {`{"opencode_login":"store","opencode_data_dir":` + uncleaned + `}`, false},
		"a managed key file":                {`{"opencode_login":"managed","credential_file":` + q("model.json") + `}`, true},
		"a shared login with a config file": {`{"opencode_login":"store","config_file":` + q("opencode.json") + `}`, true},
	} {
		_, err := Parse([]byte(cfg(state, `,"agent":{"model":`+c.model+`}`)), tools)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// loginEnv is a home with an account data directory, as the service account
// has it; the real home is never read.
func loginEnv(t *testing.T) (ModelEnv, string) {
	t.Helper()
	env := fakeHome(t, "", "")
	data := filepath.Join(env.Home, ".local", "share")
	if err := os.MkdirAll(filepath.Join(data, "opencode"), 0o700); err != nil {
		t.Fatal(err)
	}
	return env, data
}

// TC-1024: a shared login resolves without any key lookup: a key file of the
// state or an auth.json in the account's data directory is not read, the
// directories are the account's own (or the setting's), the source says so,
// and doctor's view of the credential is its own state, never found.
func TestSharedLoginResolution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stands in for OpenCode")
	}
	env, data := loginEnv(t)
	// A key CODEYE could read exists; the shared login must not use it.
	if err := os.WriteFile(filepath.Join(data, "opencode", "auth.json"), []byte(`{"openai":{"type":"api","key":"auth-json-credential"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, layout := modelConfig(t, `{"opencode_login":"store","name":"openai/gpt-6.2-sol"}`)
	m, err := ResolveModel(c, layout, env)
	if err != nil || m == nil {
		t.Fatalf("%v %v", m, err)
	}
	want, _ := filepath.EvalSymlinks(data)
	got, _ := filepath.EvalSymlinks(m.DataDir)
	if m.Login != "store" || got != want || m.Source != ModelSourceOpenCodeLogin || m.CredentialFile != "" || m.ID != "openai/gpt-6.2-sol" || m.AccountHome != "" {
		t.Fatalf("%+v", m)
	}
	caller := m.Caller()
	if caller.Login != "store" || caller.DataDir != m.DataDir || caller.CredentialFile != "" || !caller.Shared() {
		t.Fatalf("%+v", caller)
	}
	if st := ModelCredential(c, layout, env); st.State != "opencode_login" || st.Login != "store" || st.Provider != "openai" || st.Source != "" || st.Reason != "" {
		t.Fatalf("%+v", st)
	}

	// The setting overrides the account's own data directory; a directory
	// that is not one is an error that names the setting, not a missing key.
	other := t.TempDir()
	c, layout = modelConfig(t, `{"opencode_login":"store","name":"openai/gpt-6.2-sol","opencode_data_dir":"`+other+`"}`)
	if m, err = ResolveModel(c, layout, env); err != nil || m.DataDir != other {
		t.Fatalf("%+v %v", m, err)
	}
	c, layout = modelConfig(t, `{"opencode_login":"store","name":"openai/gpt-6.2-sol","opencode_data_dir":"`+filepath.Join(other, "absent")+`"}`)
	if _, err = ResolveModel(c, layout, env); !errors.Is(err, ErrOpenCodeDataDir) {
		t.Fatalf("%v", err)
	}

	// home uses the account's home, and the account's own default model
	// when none is named.
	c, layout = modelConfig(t, `{"opencode_login":"home"}`)
	if _, err = ResolveModel(c, layout, env); err == nil || !strings.Contains(err.Error(), "PROVIDER/MODEL") {
		t.Fatalf("a home login without any model: %v", err)
	}
	envWithConfig, _ := loginEnv(t)
	if err := os.MkdirAll(filepath.Join(envWithConfig.Home, ".config", "opencode"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envWithConfig.Home, ".config", "opencode", "opencode.json"), []byte(`{"model":"local/Local LLM"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envWithConfig.Home, ".opencode", "bin", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if m, err = ResolveModel(c, layout, envWithConfig); err != nil || m.ID != "local/Local LLM" || m.AccountHome != envWithConfig.Home || m.Login != "home" || m.DataDir != "" {
		t.Fatalf("%+v %v", m, err)
	}
	if st := ModelCredential(c, layout, envWithConfig); st.State != "opencode_login" || st.Login != "home" {
		t.Fatalf("%+v", st)
	}

	// Offline there is no endpoint to name without a configuration file.
	c, layout = modelConfig(t, `{"opencode_login":"store","name":"openai/gpt-6.2-sol"}`)
	c.Offline = true
	if _, err = ResolveModel(c, layout, env); !errors.Is(err, opencode.ErrNativeEndpoint) {
		t.Fatalf("%v", err)
	}
}

// A model of an OpenCode configuration file under a shared login needs no key
// in the file and no key file: the file names the endpoint and the model, a
// key it names (even one it reads from the environment) is not looked at.
func TestSharedLoginWithConfigFileReadsNoKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stands in for OpenCode")
	}
	env, _ := loginEnv(t)
	file := filepath.Join(env.Home, "opencode.json")
	body := `{"model":"local/Local LLM","provider":{"local":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:9/v1","apiKey":"{env:LOCAL_KEY}"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, layout := modelConfig(t, `{"opencode_login":"store","config_file":"`+file+`"}`)
	m, err := ResolveModel(c, layout, env)
	if err != nil || m.ID != "local/Local LLM" || m.Source != ModelSourceOpenCodeLogin || m.NativeEndpoint != "http://127.0.0.1:9/v1" || m.Login != "store" {
		t.Fatalf("%+v %v", m, err)
	}
	// The same file without a login still wants its key.
	c, layout = modelConfig(t, `{"config_file":"`+file+`"}`)
	if _, err = ResolveModel(c, layout, env); err == nil {
		t.Fatal("the managed mode accepted a file whose key is in the environment")
	}
	// The fingerprint of the probe follows the login: a changed mode or
	// directory is a new credential and asks for a new probe.
	managed, _ := ResolveModel(mustModelConfig(t, `{"name":"openai/gpt-6.2-sol","credential_file":"`+writeKeyFile(t, env.Home)+`"}`), layout, env)
	shared, _ := ResolveModel(mustModelConfig(t, `{"opencode_login":"store","name":"openai/gpt-6.2-sol"}`), layout, env)
	home, _ := ResolveModel(mustModelConfig(t, `{"opencode_login":"home","name":"openai/gpt-6.2-sol"}`), layout, env)
	if managed == nil || shared == nil || home == nil || managed.ProbeFingerprint() == shared.ProbeFingerprint() || shared.ProbeFingerprint() == home.ProbeFingerprint() {
		t.Fatal("the probe fingerprint ignores the login")
	}
}

func mustModelConfig(t *testing.T, model string) *Config {
	c, _ := modelConfig(t, model)
	return c
}

func writeKeyFile(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "model.json")
	if err := os.WriteFile(p, []byte(`{"schema_version":"0.1","provider":"openai","api_key":"`+strings.Repeat("k", 24)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The administrator's edit sets and clears the two settings, leaves them when
// the edit names neither, and drops a data directory when another mode is
// chosen.
func TestOpenCodeEditSetsTheLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	state := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(path, []byte(cfg(state, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	dir := filepath.Join(t.TempDir(), "oc-data")
	c, err := EditFile(path, tools, ConfigEdit{OpenCode: &OpenCodeEdit{Model: "openai/gpt-6.2-sol", Login: str("store"), DataDir: str(dir)}})
	if err != nil || c.Agent.Model.OpenCodeLogin != "store" || c.Agent.Model.OpenCodeDataDir != dir {
		t.Fatalf("%+v %v", c.Agent.Model, err)
	}
	// Absent values leave the saved ones.
	c, err = EditFile(path, tools, ConfigEdit{OpenCode: &OpenCodeEdit{Model: "openai/gpt-6.2-sol"}})
	if err != nil || c.Agent.Model.OpenCodeLogin != "store" || c.Agent.Model.OpenCodeDataDir != dir {
		t.Fatalf("%+v %v", c.Agent.Model, err)
	}
	c, err = EditFile(path, tools, ConfigEdit{OpenCode: &OpenCodeEdit{Model: "openai/gpt-6.2-sol", Login: str("home")}})
	if err != nil || c.Agent.Model.OpenCodeLogin != "home" || c.Agent.Model.OpenCodeDataDir != "" {
		t.Fatalf("%+v %v", c.Agent.Model, err)
	}
	c, err = EditFile(path, tools, ConfigEdit{OpenCode: &OpenCodeEdit{Model: "openai/gpt-6.2-sol", Login: str("managed"), DataDir: str("")}})
	if err != nil || c.Agent.Model.OpenCodeLogin != "" || c.Agent.Model.OpenCodeDataDir != "" {
		t.Fatalf("%+v %v", c.Agent.Model, err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "opencode_login") {
		t.Fatalf("managed is written: %s", raw)
	}
}

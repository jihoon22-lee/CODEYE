package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// captureRun answers the version probe and the model call and keeps the
// spec of the model call.
func captureRun(t *testing.T, seen *executor.Spec) runnerFunc {
	return func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful(Version + "\n")
		}
		*seen = s
		proof, err := os.ReadFile(s.Args[len(s.Args)-1])
		if err != nil {
			t.Fatal(err)
		}
		return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
	}
}

// Without effort or role settings a call runs the same command with the
// same prompt, timeout and provider as before those settings existed.
func TestCallWithoutRoleSettingsUnchanged(t *testing.T) {
	scratch := t.TempDir()
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: 7 * time.Minute}
	q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
	var seen executor.Spec
	reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
	if reply.Reason != "" {
		t.Fatal(reply.Reason)
	}
	want := []string{"run", "--pure", "--print-logs", "--log-level", "ERROR", "--model", "opencode/fixture", "--format", "json", "--title", "CODEYE investigate", "--dir", seen.Dir, "--file", seen.Args[len(seen.Args)-1]}
	if !reflect.DeepEqual(seen.Args, want) || seen.Timeout != 7*time.Minute || seen.OpenCodeModel != "opencode/fixture" || seen.OpenCodeProvider != nil {
		t.Fatalf("call changed: %v %s %s %v", seen.Args, seen.Timeout, seen.OpenCodeModel, seen.OpenCodeProvider)
	}
	if reply.RequestDigest != "a08f9bd7b098414f280d168bc38f81c27946e36a4d0a793e5b08b6cf3e31044b" {
		t.Fatalf("prompt changed: %s", reply.RequestDigest)
	}
	if reply.Model != "opencode/fixture" || reply.Effort != "" || reply.SettingNotApplied {
		t.Fatalf("model %s effort %q %v", reply.Model, reply.Effort, reply.SettingNotApplied)
	}
}

// A role's setting picks the call's model, effort, output cap and time
// limit; a role without one takes the model-wide effort and the rest of the
// model-wide settings.
func TestRoleSettingsSelectTheCall(t *testing.T) {
	dir := t.TempDir()
	path := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", CredentialFile: path, Timeout: 10 * time.Minute,
		Effort: "medium", Roles: map[string]RoleSetting{
			"investigate": {Effort: "high", Model: "gpt-6.1-sol", OutputTokens: 24000, TimeoutSeconds: 900},
			"verify":      {OutputTokens: 20000},
		}}
	if err := cfg.ValidSettings(); err != nil {
		t.Fatal(err)
	}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
	var seen executor.Spec
	reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
	p := seen.OpenCodeProvider
	if reply.Reason != "" || seen.OpenCodeModel != "openai/gpt-6.1-sol" || !slicesContain(seen.Args, "openai/gpt-6.1-sol") ||
		seen.Timeout != 15*time.Minute || p.Effort != "high" || p.OutputTokens != 24000 || p.ContextTokens != MaxRequestBytes+relayOverheadTokens+24000 {
		t.Fatalf("investigate call: %+v %v %s %+v", reply, seen.Args, seen.Timeout, p)
	}
	if reply.Model != "openai/gpt-6.1-sol" || reply.Effort != "high" || reply.SettingNotApplied {
		t.Fatalf("investigate reply: %s %q", reply.Model, reply.Effort)
	}
	q.Role = "verify"
	reply = cfg.Review(t.Context(), captureRun(t, &seen), q)
	p = seen.OpenCodeProvider
	if reply.Reason != "" || seen.OpenCodeModel != cfg.Model || seen.Timeout != cfg.Timeout || p.Effort != "medium" || p.OutputTokens != 20000 || reply.Effort != "medium" {
		t.Fatalf("verify call: %+v %s %+v", reply, seen.Timeout, p)
	}
	q.Role = "documents"
	reply = cfg.Review(t.Context(), captureRun(t, &seen), q)
	if p = seen.OpenCodeProvider; reply.Effort != "medium" || p.Effort != "medium" || p.OutputTokens != 0 || p.ContextTokens != 0 {
		t.Fatalf("documents call: %+v %+v", reply, p)
	}
}

// A provider kind whose effort option was not verified gets no effort; the
// reply says the setting was not applied instead of naming an effort that
// was never sent.
func TestEffortNotAppliedToAnUnverifiedProvider(t *testing.T) {
	dir := t.TempDir()
	path := writeCredential(t, dir, `{"schema_version":"0.1","provider":"google","api_key":"k-one"}`, 0o600)
	for _, cfg := range []Config{
		{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: time.Minute, Effort: "high"},
		{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "google/gemini-fixture", CredentialFile: path, Timeout: time.Minute, Effort: "high"},
	} {
		var seen executor.Spec
		reply := cfg.Review(t.Context(), captureRun(t, &seen), Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Input: json.RawMessage(`{}`)})
		if reply.Reason != "" || reply.Effort != "" || !reply.SettingNotApplied || (seen.OpenCodeProvider != nil && seen.OpenCodeProvider.Effort != "") {
			t.Fatalf("%s: %+v", cfg.Model, reply)
		}
	}
}

// The relay carries the effort as an OpenAI-compatible option and a role's
// output cap as the relay model's output limit.
func TestRelayCallCarriesRoleSettings(t *testing.T) {
	dir := t.TempDir()
	descriptor := filepath.Join(dir, "relay.json")
	if err := os.WriteFile(descriptor, []byte(`{"base_url":"http://127.0.0.1:4567/v1","token":"tok-0123456789abcdef0123456789abcdef","model":"claude-opus-5-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "codeye-gateway/claude-opus-5-5", RelayFile: descriptor, Timeout: time.Minute,
		Roles: map[string]RoleSetting{"investigate": {Effort: "xhigh", OutputTokens: 32000}}}
	if err := cfg.ValidSettings(); err != nil {
		t.Fatal(err)
	}
	var seen executor.Spec
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
	reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
	if reply.Reason != "" || reply.Effort != "xhigh" || seen.OpenCodeProvider.Effort != "xhigh" || !seen.OpenCodeProvider.Relay() {
		t.Fatalf("%+v %+v", reply, seen.OpenCodeProvider)
	}
	env := relayEnv(t, seen)
	if !strings.Contains(env, `"limit":{"context":1096960,"output":32000}`) || !strings.Contains(env, `"options":{"reasoningEffort":"xhigh"}`) {
		t.Fatalf("relay profile %s", env)
	}
	// Without a role setting the relay keeps the review budget's limits and
	// sends no effort (the relay then applies its own default).
	q.Role = "verify"
	reply = cfg.Review(t.Context(), captureRun(t, &seen), q)
	if env := relayEnv(t, seen); reply.Effort != "" || reply.SettingNotApplied || !strings.Contains(env, `"output":16384`) || strings.Contains(env, "reasoningEffort") {
		t.Fatalf("verify relay call %+v %s", reply, env)
	}
}

// The operator's settings are checked before any call: known roles and
// effort levels, a role model of the model's provider (the relay serves
// one model), and limits of the model-wide settings.
func TestRoleSettingsValidation(t *testing.T) {
	base := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-opus-5-5", Timeout: time.Minute}
	for name, c := range map[string]struct {
		effort string
		roles  map[string]RoleSetting
		ok     bool
	}{
		"empty":           {"", nil, true},
		"effort":          {"max", nil, true},
		"bad effort":      {"extreme", nil, false},
		"role":            {"", map[string]RoleSetting{"triage": {Effort: "low", Model: "anthropic/claude-sonnet-5-5"}}, true},
		"bare role model": {"", map[string]RoleSetting{"triage": {Model: "claude-sonnet-5-5"}}, true},
		"unknown role":    {"", map[string]RoleSetting{"probe": {Effort: "low"}}, false},
		"other provider":  {"", map[string]RoleSetting{"verify": {Model: "openai/gpt-6.2-sol"}}, false},
		"bad role effort": {"", map[string]RoleSetting{"verify": {Effort: "HIGH"}}, false},
		"output":          {"", map[string]RoleSetting{"verify": {OutputTokens: MaxOutputTokens + 1}}, false},
		"timeout":         {"", map[string]RoleSetting{"verify": {TimeoutSeconds: 1801}}, false},
		"negative":        {"", map[string]RoleSetting{"verify": {TimeoutSeconds: -1}}, false},
	} {
		cfg := base
		cfg.Effort, cfg.Roles = c.effort, c.roles
		if err := cfg.ValidSettings(); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	relay := Config{Model: "codeye-gateway/gpt-6.2-sol", RelayFile: "/r", Roles: map[string]RoleSetting{"verify": {Model: "gpt-6.1-sol"}}}
	if relay.ValidSettings() == nil {
		t.Fatal("relay accepted a second model")
	}
	relay.Roles["verify"] = RoleSetting{Model: "gpt-6.2-sol"}
	if err := relay.ValidSettings(); err != nil {
		t.Fatal(err)
	}
}

// TC-448: a role's output cap goes up to the review budget's largest
// output, which is also the relay's largest --max-output-tokens and the
// largest cap a call record carries; above OpenCode's default it is
// carried by OpenCode's maximum (TestDeclaredCapAboveOpenCodeDefault).
func TestRoleOutputCapRange(t *testing.T) {
	if MaxRoleOutputTokens != MaxOutputTokens || MaxOutputTokens != record.MaxCallOutputCap || HighEffortOutputTokens > MaxRoleOutputTokens {
		t.Fatalf("role cap %d, budget %d, record %d, high effort %d", MaxRoleOutputTokens, MaxOutputTokens, record.MaxCallOutputCap, HighEffortOutputTokens)
	}
	for _, n := range []int{MinOutputTokens, 32000, 48000, HighEffortOutputTokens, MaxRoleOutputTokens} {
		if err := ValidRoleSettings("", map[string]RoleSetting{"verify": {OutputTokens: n}}); err != nil {
			t.Fatalf("%d: %v", n, err)
		}
	}
	for _, n := range []int{MinOutputTokens - 1, MaxRoleOutputTokens + 1} {
		err := ValidRoleSettings("", map[string]RoleSetting{"verify": {OutputTokens: n}})
		if err == nil || !strings.Contains(err.Error(), "65536") || !strings.Contains(err.Error(), "roles.verify.output_tokens") {
			t.Fatalf("%d: %v", n, err)
		}
	}
}

// TC-448: the cap a call declares is the one the managed environment
// raises OpenCode's maximum to; a call that declares 32000 or less, or
// nothing, leaves it unset (executor TestOutputTokenMaxOnlyAboveDefault).
func TestDeclaredCapAboveOpenCodeDefault(t *testing.T) {
	dir := t.TempDir()
	key := writeCredential(t, dir, `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789"}`, 0o600)
	descriptor := filepath.Join(dir, "relay.json")
	if err := os.WriteFile(descriptor, []byte(`{"base_url":"http://127.0.0.1:4567/v1","token":"tok-0123456789abcdef0123456789abcdef","model":"claude-opus-5-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	role := func(r RoleSetting) map[string]RoleSetting { return map[string]RoleSetting{"investigate": r} }
	for name, c := range map[string]struct {
		cfg  Config
		want int
	}{
		"key, none":           {Config{Model: "anthropic/claude-opus-5-5", CredentialFile: key}, 0},
		"key, 32000":          {Config{Model: "anthropic/claude-opus-5-5", CredentialFile: key, Roles: role(RoleSetting{OutputTokens: 32000})}, 32000},
		"key, 48000":          {Config{Model: "anthropic/claude-opus-5-5", CredentialFile: key, Roles: role(RoleSetting{OutputTokens: 48000})}, 48000},
		"key, xhigh":          {Config{Model: "anthropic/claude-opus-5-5", CredentialFile: key, Effort: "xhigh"}, 64000},
		"relay, budget":       {Config{Model: "codeye-gateway/claude-opus-5-5", RelayFile: descriptor}, DefaultOutputTokens},
		"relay, budget 65536": {Config{Model: "codeye-gateway/claude-opus-5-5", RelayFile: descriptor, OutputTokens: 65536}, 65536},
		"relay, role 64000":   {Config{Model: "codeye-gateway/claude-opus-5-5", RelayFile: descriptor, Roles: role(RoleSetting{OutputTokens: 64000})}, 64000},
	} {
		cfg := c.cfg
		cfg.Executable, cfg.Timeout = filepath.Join(dir, "opencode"), 10*time.Minute
		var seen executor.Spec
		reply := cfg.Review(t.Context(), captureRun(t, &seen), Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)})
		if reply.Reason != "" || reply.OutputCap != c.want || executor.DeclaredOutputCap(seen.OpenCodeProvider) != c.want {
			t.Errorf("%s: %s, reply cap %d, declared %d, want %d", name, reply.Reason, reply.OutputCap, executor.DeclaredOutputCap(seen.OpenCodeProvider), c.want)
		}
		profile := executor.ManagedProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout)
		if c.want > 0 && !strings.Contains(profile, `"output":`+strconv.Itoa(c.want)) {
			t.Errorf("%s: profile %s", name, profile)
		}
	}
}

// TC-449: a call at effort xhigh or max on a Claude model whose role sets
// no output cap declares HighEffortOutputTokens and gets the time limit of
// that cap; an explicit cap or time limit, another effort and a model that
// is not a Claude model keep what they had.
func TestHighEffortDefaultsTheCapAndTheTimeout(t *testing.T) {
	descriptor := filepath.Join(t.TempDir(), "relay.json")
	dir := t.TempDir()
	key := writeCredential(t, dir, `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789"}`, 0o600)
	// An OpenAI-compatible endpoint and a native configuration get no
	// default even when their provider is named anthropic: the kind of
	// provider decides, not the name.
	router := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","openai_compatible":true,"base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	native := filepath.Join(dir, "opencode.json")
	if p, err := ReadCredential(router, "anthropic"); err != nil || !p.OpenAICompatible {
		t.Fatalf("the OpenAI-compatible credential must be readable: %v", err)
	}
	role := func(r RoleSetting) map[string]RoleSetting { return map[string]RoleSetting{"investigate": r} }
	for name, c := range map[string]struct {
		cfg     Config
		role    string
		cap     int
		timeout time.Duration
	}{
		"model-wide xhigh":        {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Effort: "xhigh"}, "verify", 64000, 1200 * time.Second},
		"role max":                {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Roles: role(RoleSetting{Effort: "max"})}, "investigate", 64000, 1200 * time.Second},
		"other role":              {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Roles: role(RoleSetting{Effort: "max"})}, "verify", 0, 600 * time.Second},
		"high":                    {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Effort: "high"}, "verify", 0, 600 * time.Second},
		"explicit cap":            {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Roles: role(RoleSetting{Effort: "xhigh", OutputTokens: 32000})}, "investigate", 32000, 600 * time.Second},
		"explicit time":           {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Roles: role(RoleSetting{Effort: "xhigh", TimeoutSeconds: 900})}, "investigate", 64000, 900 * time.Second},
		"longer model time":       {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Effort: "xhigh", Timeout: 1500 * time.Second}, "verify", 64000, 1500 * time.Second},
		"role model not claude":   {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Effort: "xhigh", Roles: role(RoleSetting{Model: "other-model"})}, "investigate", 0, 600 * time.Second},
		"not claude":              {Config{Model: "openai/gpt-6.2-sol", CredentialFile: key, Effort: "xhigh"}, "verify", 0, 600 * time.Second},
		"router claude":           {Config{Model: "openrouter/anthropic/claude-sonnet-5-5", Effort: "xhigh"}, "verify", 0, 600 * time.Second},
		"compatible anthropic":    {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: router, Effort: "xhigh"}, "verify", 0, 600 * time.Second},
		"native anthropic":        {Config{Model: "anthropic/claude-sonnet-5-5", ConfigFile: native, Effort: "xhigh"}, "verify", 0, 600 * time.Second},
		"probe":                   {Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Effort: "xhigh"}, "probe", 0, 600 * time.Second},
		"relay budget":            {Config{Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: descriptor}, "verify", DefaultOutputTokens, 600 * time.Second},
		"relay xhigh":             {Config{Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: descriptor, Effort: "xhigh"}, "verify", 64000, 1200 * time.Second},
		"relay xhigh, budget max": {Config{Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: descriptor, Effort: "xhigh", OutputTokens: 65536}, "verify", 65536, 1229 * time.Second},
		"relay budget max":        {Config{Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: descriptor, OutputTokens: 65536}, "verify", 65536, 1229 * time.Second},
		"relay probe":             {Config{Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: descriptor, Effort: "xhigh", OutputTokens: 65536}, "probe", 65536, 600 * time.Second},
		"relay gpt xhigh":         {Config{Model: "codeye-gateway/gpt-6.2-sol", RelayFile: descriptor, Effort: "xhigh"}, "verify", DefaultOutputTokens, 600 * time.Second},
	} {
		cfg := c.cfg
		if cfg.Timeout == 0 {
			cfg.Timeout = DefaultTimeout
		}
		if got, timeout := cfg.RoleLimits(c.role); got != c.cap || timeout != c.timeout {
			t.Errorf("%s: cap %d, timeout %s; want %d, %s", name, got, timeout, c.cap, c.timeout)
		}
	}
	for cap, want := range map[int]time.Duration{0: 600 * time.Second, 32000: 600 * time.Second, 32001: 601 * time.Second, 48000: 900 * time.Second, 64000: 1200 * time.Second} {
		if got := CallTimeout(DefaultTimeout, cap); got != want {
			t.Errorf("CallTimeout(600s, %d) = %s, want %s", cap, got, want)
		}
	}
	if got := CallTimeout(1700*time.Second, 65536); got != 1700*time.Second {
		t.Errorf("a longer base stays: %s", got)
	}
	if got := CallTimeout(time.Second, 200000); got != MaxTimeout {
		t.Errorf("bounded by MaxTimeout: %s", got)
	}
}

// TC-450: a reply the provider stopped at its output cap (OpenCode's
// finish reason length) stays model_output_incomplete and says so with
// the cap the call declared; another incomplete finish does not.
func TestCapStopIsTold(t *testing.T) {
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: time.Minute, Effort: "xhigh"}
	for finish, capped := range map[string]bool{"length": true, "content-filter": false} {
		run := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful(Version + "\n")
			}
			proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
			return successful(strings.Replace(events(`{"workspace_proof":"`+strings.TrimSpace(string(proof))+`","result":{}}`), `"reason":"stop"`, `"reason":"`+finish+`"`, 1))
		})
		reply := cfg.Review(t.Context(), run, Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)})
		if reply.Reason != "model_output_incomplete" || reply.OutputCapReached != capped || reply.CapStopped() != capped || reply.OutputCap != HighEffortOutputTokens || reply.Effort != "xhigh" || reply.Output != nil {
			t.Fatalf("%s: %+v", finish, reply)
		}
	}
	// The mark belongs to model_output_incomplete: a cleanup failure after
	// the stop (recovery_required) is not a cap stop.
	if (Reply{Reason: "recovery_required", OutputCapReached: true}).CapStopped() {
		t.Fatal("a recovery_required call counted as a cap stop")
	}
}

// A settings error names the role and the rule it breaks and carries its
// own reason code, so configuration surfaces tell it apart from a missing
// model.
func TestSettingsErrorNamesTheRole(t *testing.T) {
	cfg := Config{Model: "anthropic/claude-opus-5-5", Roles: map[string]RoleSetting{"verify": {Model: "openai/gpt-6.2-sol"}}}
	err := cfg.ValidSettings()
	var se *SettingsError
	if !errors.As(err, &se) || se.Role != "verify" || se.Field != "model" || !strings.Contains(se.Rule, "provider") {
		t.Fatalf("%#v", err)
	}
	if ReasonSettingsInvalid != "model_settings_invalid" || !strings.Contains(err.Error(), "roles.verify.model") {
		t.Fatalf("%s %v", ReasonSettingsInvalid, err)
	}
	if err := ValidRoleSettings("extreme", nil); !errors.As(err, &se) || se.Role != "" || se.Field != "effort" {
		t.Fatalf("model-wide effort: %#v", err)
	}
}

// The effort leaves OpenCode as each provider's own parameter. Explicit
// opt-in, never a paid call: run it against scripts/fake_model_upstream.py
// --dump DIR (CODEYE_TEST_EFFORT_UPSTREAM=http://127.0.0.1:PORT/v1,
// CODEYE_TEST_EFFORT_DUMP=DIR) and optionally a relay started with
// --test-upstream in front of it (CODEYE_TEST_REVIEW_RELAY, its ready file;
// a gpt-* relay model; CODEYE_TEST_REVIEW_LEDGER, its ledger), with
// CODEYE_TEST_OPENCODE_BIN the OpenCode binary. A role with nothing set
// sends no effort.
func TestLiveEffortReachesTheUpstream(t *testing.T) {
	upstream, dump := os.Getenv("CODEYE_TEST_EFFORT_UPSTREAM"), os.Getenv("CODEYE_TEST_EFFORT_DUMP")
	if upstream == "" || dump == "" {
		t.Skip("effort transport against the fake upstream not requested")
	}
	dir := t.TempDir()
	latest := func(t *testing.T) map[string]any {
		t.Helper()
		entries, err := os.ReadDir(dump)
		if err != nil || len(entries) == 0 {
			t.Fatalf("no dump: %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(dump, entries[len(entries)-1].Name()))
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	type check struct {
		name, model, credential string
		relay                   string
		effort                  func(map[string]any) any
	}
	checks := []check{
		{"openai", "openai/gpt-6.2-sol", `{"schema_version":"0.1","provider":"openai","api_key":"fake-key-0123456789","base_url":"` + upstream + `"}`, "",
			func(p map[string]any) any { r, _ := p["reasoning"].(map[string]any); return r["effort"] }},
		{"anthropic", "anthropic/claude-sonnet-5-5", `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"` + upstream + `"}`, "",
			func(p map[string]any) any { r, _ := p["output_config"].(map[string]any); return r["effort"] }},
	}
	lastReserve := func(t *testing.T) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(os.Getenv("CODEYE_TEST_REVIEW_LEDGER"))
		if err != nil {
			t.Fatalf("relay ledger (CODEYE_TEST_REVIEW_LEDGER): %v", err)
		}
		var last map[string]any
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var rec map[string]any
			if json.Unmarshal([]byte(line), &rec) == nil && rec["type"] == "reserve" {
				last = rec
			}
		}
		if last == nil {
			t.Fatal("no reservation in the relay ledger")
		}
		return last
	}
	if relay := os.Getenv("CODEYE_TEST_REVIEW_RELAY"); relay != "" {
		desc, err := readRelay(relay)
		if err != nil {
			t.Fatal(err)
		}
		checks = append(checks, check{"relay", "codeye-gateway/" + desc.Model, "", relay,
			func(p map[string]any) any { r, _ := p["reasoning"].(map[string]any); return r["effort"] }})
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			cfg := Config{Executable: os.Getenv("CODEYE_TEST_OPENCODE_BIN"), Model: c.model, Timeout: 2 * time.Minute, RelayFile: c.relay,
				Roles: map[string]RoleSetting{"investigate": {Effort: "high", OutputTokens: 24000}}}
			if c.credential != "" {
				cfg.CredentialFile = writeCredential(t, dir, c.credential, 0o600)
			}
			for _, role := range []string{"verify", "investigate"} {
				q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: role, Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
				reply := cfg.Review(t.Context(), &executor.Executor{}, q)
				if reply.Reason != "" && reply.Reason != "model_output_invalid" {
					t.Fatalf("%s: %s (cleanup %s)", role, reply.Reason, reply.Cleanup)
				}
				payload := latest(t)
				got := c.effort(payload)
				var cap any
				for _, k := range []string{"max_output_tokens", "max_tokens", "max_completion_tokens"} {
					if v, ok := payload[k]; ok {
						cap = v
					}
				}
				// OpenCode 2.x sends no cap to OpenAI; the call says so.
				omitted := releaseMajor(reply.Version) >= serverGeneration && c.name == "openai"
				switch {
				case role == "investigate" && omitted && (cap != nil || reply.OutputCap != 0 || !reply.SettingNotApplied):
					t.Fatalf("investigate sent output cap %v, declared %d, setting not applied %v", cap, reply.OutputCap, reply.SettingNotApplied)
				case role == "investigate" && !omitted && (cap != float64(24000) || reply.OutputCap != 24000):
					t.Fatalf("investigate sent output cap %v, want the role's 24000", cap)
				}
				switch {
				case role == "investigate" && (got != "high" || reply.Effort != "high"):
					t.Fatalf("investigate sent effort %v, recorded %q", got, reply.Effort)
				case role == "verify" && reply.Effort != "":
					t.Fatalf("verify recorded effort %q", reply.Effort)
				case role == "verify" && c.relay == "" && got != nil:
					// Nothing set: OpenCode sends no effort field at all.
					t.Fatalf("verify sent effort %v with nothing set", got)
				}
				if c.relay != "" {
					// The relay's upstream body always carries an effort; what
					// OpenCode sent is the reservation's effort_source: none
					// (the relay's default, as before) unless the role set one.
					want := map[string]string{"verify": "default", "investigate": "client"}[role]
					if source := lastReserve(t)["effort_source"]; source != want {
						t.Fatalf("%s: relay effort_source %v, want %s", role, source, want)
					}
				}
				t.Logf("%s %s: upstream effort %v, output cap %v, recorded %q", c.name, role, got, cap, reply.Effort)
			}
		})
	}
}

func relayEnv(t *testing.T, s executor.Spec) string {
	t.Helper()
	p := s.OpenCodeProvider
	return executor.ManagedProfile(s.OpenCodeModel, p, s.Timeout)
}

// TC-451: the declared output cap reaches the wire with the real OpenCode
// binary. Explicit opt-in, never a paid call: the same environment as
// TestLiveEffortReachesTheUpstream (scripts/fake_model_upstream.py --dump;
// optionally a --test-upstream relay started with --max-output-tokens
// 65536 and its ledger). Each case sends one investigate call and reads the
// request the fake upstream received: max_tokens (Messages) or
// max_output_tokens (Responses) is the declared cap, above 32000 too; a
// call at xhigh on a Claude model with no cap sends 64000; through the
// relay the reservation's output cap is the declared one, not clamped.
func TestLiveOutputCapReachesTheUpstream(t *testing.T) {
	upstream, dump, bin := os.Getenv("CODEYE_TEST_EFFORT_UPSTREAM"), os.Getenv("CODEYE_TEST_EFFORT_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || dump == "" || bin == "" {
		t.Skip("output cap transport against the fake upstream not requested (CODEYE_TEST_EFFORT_UPSTREAM, CODEYE_TEST_EFFORT_DUMP, CODEYE_TEST_OPENCODE_BIN)")
	}
	dir := t.TempDir()
	latest := func(t *testing.T) map[string]any {
		t.Helper()
		entries, err := os.ReadDir(dump)
		if err != nil || len(entries) == 0 {
			t.Fatalf("no dump: %v", err)
		}
		var names []string
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				names = append(names, e.Name())
			}
		}
		raw, err := os.ReadFile(filepath.Join(dump, names[len(names)-1]))
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	sent := func(p map[string]any) any {
		for _, k := range []string{"max_tokens", "max_output_tokens", "max_completion_tokens"} {
			if v, ok := p[k]; ok {
				return v
			}
		}
		return nil
	}
	type target struct{ model, credential, relay string }
	targets := map[string]target{
		"anthropic": {"anthropic/claude-sonnet-5-5", `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"` + upstream + `"}`, ""},
		"openai":    {"openai/gpt-6.2-sol", `{"schema_version":"0.1","provider":"openai","api_key":"fake-key-0123456789","base_url":"` + upstream + `"}`, ""},
	}
	relay := os.Getenv("CODEYE_TEST_REVIEW_RELAY")
	if relay != "" {
		desc, err := readRelay(relay)
		if err != nil {
			t.Fatal(err)
		}
		targets["relay"] = target{"codeye-gateway/" + desc.Model, "", relay}
	}
	lastReserve := func(t *testing.T) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(os.Getenv("CODEYE_TEST_REVIEW_LEDGER"))
		if err != nil {
			t.Fatalf("relay ledger (CODEYE_TEST_REVIEW_LEDGER): %v", err)
		}
		var last map[string]any
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var rec map[string]any
			if json.Unmarshal([]byte(line), &rec) == nil && rec["type"] == "reserve" {
				last = rec
			}
		}
		return last
	}
	for name, tg := range targets {
		for _, c := range []struct {
			setting RoleSetting
			want    int
		}{
			{RoleSetting{OutputTokens: 16384}, 16384},
			{RoleSetting{OutputTokens: 32000}, 32000},
			{RoleSetting{OutputTokens: 48000}, 48000},
			{RoleSetting{OutputTokens: 64000}, 64000},
			{RoleSetting{Effort: "xhigh"}, 64000},
		} {
			if c.setting.Effort != "" && !ClaudeModel(tg.model) {
				continue
			}
			t.Run(fmt.Sprintf("%s/%d/%s", name, c.setting.OutputTokens, c.setting.Effort), func(t *testing.T) {
				cfg := Config{Executable: bin, Model: tg.model, Timeout: 2 * time.Minute, RelayFile: tg.relay,
					Roles: map[string]RoleSetting{"investigate": c.setting}}
				if tg.credential != "" {
					cfg.CredentialFile = writeCredential(t, dir, tg.credential, 0o600)
				}
				q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
				reply := cfg.Review(t.Context(), &executor.Executor{}, q)
				if reply.Reason != "" && reply.Reason != "model_output_invalid" {
					t.Fatalf("%s (cleanup %s)", reply.Reason, reply.Cleanup)
				}
				if releaseMajor(reply.Version) >= serverGeneration && name == "openai" {
					// OpenCode 2.x sends no cap to OpenAI; the call says so.
					if got := sent(latest(t)); got != nil || reply.OutputCap != 0 || !reply.SettingNotApplied {
						t.Fatalf("sent output cap %v, declared %d, setting not applied %v", got, reply.OutputCap, reply.SettingNotApplied)
					}
					return
				}
				if got := sent(latest(t)); got != float64(c.want) || reply.OutputCap != c.want {
					t.Fatalf("sent output cap %v, declared %d, want %d", got, reply.OutputCap, c.want)
				}
				if tg.relay != "" {
					if r := lastReserve(t); r["output_cap"] != float64(c.want) {
						t.Fatalf("relay reserved output cap %v (requested %v), want %d", r["output_cap"], r["output_cap_requested"], c.want)
					}
				}
				t.Logf("%s: declared %d, sent %v", name, reply.OutputCap, sent(latest(t)))
			})
		}
	}
}

// TC-450: a reply the provider stops at its output cap reaches the record
// as such through the real OpenCode binary. Explicit opt-in, never a paid
// call: CODEYE_TEST_CAPPED_UPSTREAM is scripts/fake_model_upstream.py
// --mode capped (http://127.0.0.1:PORT/v1), CODEYE_TEST_OPENCODE_BIN the
// binary, and optionally CODEYE_TEST_CAPPED_RELAY a --test-upstream relay
// ready file in front of it (--max-output-tokens 65536).
func TestLiveCapStopIsTold(t *testing.T) {
	upstream, bin := os.Getenv("CODEYE_TEST_CAPPED_UPSTREAM"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || bin == "" {
		t.Skip("cap stop against the capped fake upstream not requested (CODEYE_TEST_CAPPED_UPSTREAM, CODEYE_TEST_OPENCODE_BIN)")
	}
	key := func(provider string) string {
		return writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"`+provider+`","api_key":"fake-key-0123456789","base_url":"`+upstream+`"}`, 0o600)
	}
	cases := map[string]Config{
		"anthropic xhigh": {Model: "anthropic/claude-sonnet-5-5", Effort: "xhigh", CredentialFile: key("anthropic")},
		"openai 48000":    {Model: "openai/gpt-6.2-sol", Roles: map[string]RoleSetting{"investigate": {OutputTokens: 48000}}, CredentialFile: key("openai")},
	}
	if relay := os.Getenv("CODEYE_TEST_CAPPED_RELAY"); relay != "" {
		desc, err := readRelay(relay)
		if err != nil {
			t.Fatal(err)
		}
		cases["relay xhigh"] = Config{Model: "codeye-gateway/" + desc.Model, RelayFile: relay, Effort: "xhigh"}
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			cfg.Executable, cfg.Timeout = bin, 2*time.Minute
			want, _ := cfg.RoleLimits("investigate")
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			if releaseMajor(reply.Version) >= serverGeneration && cfg.Provider() == "openai" {
				// OpenCode 2.x sends OpenAI no cap: the provider's own stopped it.
				want = 0
			}
			if reply.Reason != "model_output_incomplete" || !reply.OutputCapReached || reply.OutputCap != want || reply.Output != nil {
				t.Fatalf("reason %q, cap reached %v, cap %d (want %d), cleanup %s", reply.Reason, reply.OutputCapReached, reply.OutputCap, want, reply.Cleanup)
			}
			t.Logf("%s: %s at the declared cap %d (effort %q)", name, reply.Reason, reply.OutputCap, reply.Effort)
		})
	}
}

// A key-file call that declares an output cap declares a context of the
// request, OpenCode's own messages and the cap; exploring, it also holds the
// exploration budget, as the relay's Messages front does, so OpenCode does
// not compact the conversation (its threshold is the context less the cap).
func TestExploringCallDeclaresTheExplorationRoom(t *testing.T) {
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789"}`, 0o600)
	cfg := Config{Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, RequestBytes: MinRequestBytes, ExploreBudget: explore.Budget{Bytes: 64 << 10}}
	for exploring, want := range map[bool]int{false: MinRequestBytes + relayOverheadTokens + HighEffortOutputTokens,
		true: MinRequestBytes + relayOverheadTokens + HighEffortOutputTokens + 64<<10 + frontOverheadTokens} {
		p, why := cfg.provider(exploring)
		if why != "" {
			t.Fatal(why)
		}
		cfg.applySettings(p, "xhigh", HighEffortOutputTokens, exploring)
		if p.OutputTokens != HighEffortOutputTokens || p.ContextTokens != want {
			t.Errorf("exploring %v: output %d context %d, want %d", exploring, p.OutputTokens, p.ContextTokens, want)
		}
	}
	// No cap declared: nothing is, exploring or not.
	p, _ := cfg.provider(true)
	cfg.applySettings(p, "", 0, true)
	if p.OutputTokens != 0 || p.ContextTokens != 0 {
		t.Errorf("no cap: output %d context %d", p.OutputTokens, p.ContextTokens)
	}
}

// A role model shaped like a credential is refused when the settings are
// saved, whether it is written with a provider or as a bare model name, since
// every call of it would end with an invalid record.
func TestRoleModelShapedLikeACredentialIsRefused(t *testing.T) {
	key := "s" + "k-" + "proj-abc123def456"
	for _, name := range []string{"local/vendor/" + key, key, "vendor/" + key} {
		err := ValidRoleSettings("", map[string]RoleSetting{"verify": {Model: name}})
		var se *SettingsError
		if !errors.As(err, &se) || se.Role != "verify" || se.Field != "model" {
			t.Errorf("%q: %#v", name, err)
		}
	}
	if err := ValidRoleSettings("", map[string]RoleSetting{"verify": {Model: "local/vendor/model:free"}}); err != nil {
		t.Fatal(err)
	}
}

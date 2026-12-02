package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The hello's effort and role settings become the worker's call
// configuration; a hello without them gives the configuration of before.
func TestWorkerModelTakesRoleSettings(t *testing.T) {
	h := &workerproto.Hello{ModelExecutable: "/opt/opencode", ModelName: "anthropic/claude-opus-5-5", ModelTimeoutSeconds: 300,
		ModelEffort: "medium", ModelRoles: map[string]workerproto.ModelRole{"investigate": {Effort: "high", OutputTokens: 32000, TimeoutSeconds: 1200}}}
	cfg := workerModel(h)
	want := map[string]opencode.RoleSetting{"investigate": {Effort: "high", OutputTokens: 32000, TimeoutSeconds: 1200}}
	if cfg.Effort != "medium" || !reflect.DeepEqual(cfg.Roles, want) || cfg.Timeout != 5*time.Minute {
		t.Fatalf("%+v", cfg)
	}
	plain := workerModel(&workerproto.Hello{ModelExecutable: "/opt/opencode", ModelName: "anthropic/claude-opus-5-5"})
	if plain.Effort != "" || plain.Roles != nil {
		t.Fatalf("%+v", plain)
	}
}

// A role model of the native profile reads its own private files (a header
// from a file); an attempt protects them like the model's own.
func TestRoleModelFilesAreProtected(t *testing.T) {
	root := t.TempDir()
	state, service := filepath.Join(root, "state"), filepath.Join(root, "service.json")
	profile := filepath.Join(root, "settings", "opencode.json")
	for _, dir := range []string{filepath.Dir(profile), filepath.Join(root, "tokens"), filepath.Join(root, "project")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "tokens", "second"), "header-fixture\n")
	write(profile, `{"model":"corp/first","provider":{"corp":{"options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"k-fixture"},`+
		`"models":{"first":{},"second":{"headers":{"X-Token":"{file:../tokens/second}"}}}}}}`)
	write(service, fmt.Sprintf(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"opencode":%q,"config_file":%q,"roles":{"verify":{"model":"second"}}}}}`,
		filepath.Join(root, "opencode"), profile))
	worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{})}
	protected := worker.prepareAttempt(filepath.Join(root, "attempt"))
	if worker.caller.Model != "corp/first" || worker.caller.Roles["verify"].Model != "second" {
		t.Fatalf("caller %+v", worker.caller)
	}
	if err := source.CheckProtected(root, "tokens", protected); !errors.Is(err, source.ErrHoldsProtected) {
		t.Fatalf("the role model's header file is not protected: %v", err)
	}
	if err := source.CheckProtected(root, "project", protected); err != nil {
		t.Fatal(err)
	}
}

// codeye model probe shows the effort and role settings the review calls
// will use; without them its output is as before.
func TestModelProbeShowsRoleSettings(t *testing.T) {
	r := modelProbeResult{Provider: "anthropic", Model: "anthropic/claude-opus-5-5", Version: opencode.Version, VersionTested: true, Verified: true,
		Effort: "medium", Roles: map[string]opencode.RoleSetting{"verify": {OutputTokens: 20000}, "investigate": {Effort: "high", Model: "claude-sonnet-5-5", TimeoutSeconds: 1200}}}
	want := "model settings: effort medium; investigate: model anthropic/claude-sonnet-5-5, effort high, timeout 1200s; verify: output 20000 tokens\n"
	if got := r.text(); !strings.Contains(got, want) {
		t.Fatalf("got\n%s", got)
	}
	r.Effort, r.Roles = "", nil
	if got := r.text(); strings.Contains(got, "model settings") {
		t.Fatalf("got\n%s", got)
	}
	// TC-449: an xhigh or max effort on a Claude model shows the cap its
	// calls get by default and a set cap below the recommended one.
	r.Effort, r.Roles, r.HighEffortKind = "xhigh", map[string]opencode.RoleSetting{"verify": {OutputTokens: 32000}, "investigate": {Effort: "max"}, "triage": {Effort: "low"}}, true
	want = "model settings: effort xhigh (a role without output_tokens: output 64000 tokens, timeout scaled with it); " +
		"investigate: effort max, output 64000 tokens (default for effort max); triage: effort low; " +
		"verify: output 32000 tokens (below the 64000 recommended for effort xhigh: calls may stop at the cap)\n"
	if got := r.text(); !strings.Contains(got, want) {
		t.Fatalf("got\n%s", got)
	}
	// A Claude model through a provider kind that gets no default (a native
	// configuration or an OpenAI-compatible endpoint, whatever its provider
	// is named) is told to set the cap; a model that is not a Claude model
	// is told nothing.
	r.Model, r.Roles, r.HighEffortKind = "anthropic/claude-sonnet-5-5", map[string]opencode.RoleSetting{"investigate": {Effort: "max"}}, false
	want = "model settings: effort xhigh (set output_tokens: 64000 is recommended for it, and this provider gets no default); " +
		"investigate: effort max, no output_tokens (64000 is recommended for effort max, and this provider gets no default)\n"
	if got := r.text(); !strings.Contains(got, want) {
		t.Fatalf("got\n%s", got)
	}
	r.Model = "openai/gpt-6.2-sol"
	if got := r.text(); strings.Contains(got, "64000") {
		t.Fatalf("not a Claude model:\n%s", got)
	}
}

// codeye start passes the configured effort and role settings to an agent
// that is not reading the configuration file itself; none adds no flag.
func TestModelAgentArgsCarryRoleSettings(t *testing.T) {
	m := &instance.ResolvedModel{OpenCode: "/opt/opencode", ID: "anthropic/claude-opus-5-5", Timeout: opencode.DefaultTimeout,
		Effort: "low", Roles: map[string]opencode.RoleSetting{"verify": {Effort: "high"}}}
	args := resolvedModelArgs(m)
	i := slices.Index(args, "--model-roles")
	if !slices.Contains(args, "--model-effort") || args[slices.Index(args, "--model-effort")+1] != "low" || i < 0 || args[i+1] != `{"verify":{"effort":"high"}}` {
		t.Fatalf("args %v", args)
	}
	m.Effort, m.Roles = "", nil
	if got := strings.Join(resolvedModelArgs(m), " "); strings.Contains(got, "--model-effort") || strings.Contains(got, "--model-roles") {
		t.Fatalf("args without settings %s", got)
	}
}

// A role setting that breaks a rule against the model (here a role model of
// another provider) is reported as such, naming the role and the rule, by
// codeye up/start, codeye model probe and GET /admin/opencode, instead of
// as a missing model.
func TestRoleSettingsErrorIsReported(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	settings := filepath.Join(home, "codeye.json")
	profile := filepath.Join(home, "opencode.json")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte(`{"model":"lab/reviewer","provider":{"lab":{"options":{"baseURL":"http://127.0.0.1:9000/v1"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`{"schema_version":"0.1","state_dir":%q,"database":{"mode":"external"},"agent":{"model":{"opencode":%q,"config_file":%q,"roles":{"verify":{"model":"openai/gpt-6.2-sol"}}}}}`,
		state, executable, profile)
	if err := os.WriteFile(settings, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENCODE_API_KEY", "")

	view, err := newManagedOpenCode(settings, state, true, "").Get()
	if err != nil || view.Reason != opencode.ReasonSettingsInvalid || !strings.Contains(view.SettingsError, "roles.verify.model") || view.Configured {
		t.Fatalf("admin view %#v %v", view, err)
	}

	cfg, err := instance.LoadForStateDir(settings, knownTools(), state)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if m := setupInstanceModel(t.Context(), cfg, instance.Layout{Root: state}, true, &out); m != nil ||
		!strings.Contains(out.String(), opencode.ReasonSettingsInvalid) || !strings.Contains(out.String(), "roles.verify.model") {
		t.Fatalf("up: %v\n%s", m, out.String())
	}

	var probeOut, probeErr strings.Builder
	if code := modelCommand(t.Context(), []string{"probe", "--config", settings}, &probeOut, &probeErr); code != 1 ||
		!strings.Contains(probeErr.String(), opencode.ReasonSettingsInvalid) || !strings.Contains(probeErr.String(), "roles.verify.model") {
		t.Fatalf("probe %d: %s%s", code, probeOut.String(), probeErr.String())
	}
}

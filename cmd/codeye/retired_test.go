package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1807: an agent started with options that no longer do anything runs as
// if they were absent and names them in one line without their values; the
// model connection is not replaced by anything they say.
func TestAgentIgnoresRetiredOptions(t *testing.T) {
	var got agent.Config
	saved := newAgent
	newAgent = func(cfg agent.Config) (*agent.Agent, error) {
		got = cfg
		return nil, &agent.ExitError{Code: agent.ExitUsage, Msg: "stop here"}
	}
	t.Cleanup(func() { newAgent = saved })
	base := []string{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--opencode", "/opt/opencode", "--model", "openai/m"}
	var stderr bytes.Buffer
	if code, _ := runNode(context.Background(), base, io.Discard, &stderr); code != agent.ExitUsage || strings.Contains(stderr.String(), "no longer used") {
		t.Fatalf("without retired options: %d %s", code, stderr.String())
	}
	want := got
	stderr.Reset()
	old := []string{"--model-relay-file", "/srv/relay-value.json", "--model-roles", `{"verify":{"effort":"high"}}`, "--model-explore", "--model-explore-budget", `{"tool_calls":5}`,
		"--model-investigation-split", "--model-investigation-perspectives=true", "--model-repository-map", "--model-review-supplements",
		"--model-review-path", "direct", "--model-recheck-static-off", "--review-max-calls", "1", "--review-parallel", "99", "--review-request-bytes", "x", "--review-output-tokens", "-1", "--opencode-copy-unused"}
	code, _ := runNode(context.Background(), slices.Concat(base, old), io.Discard, &stderr)
	text := stderr.String()
	if code != agent.ExitUsage || !strings.Contains(text, "stop here") {
		t.Fatalf("retired options stopped the agent: %d %s", code, text)
	}
	got.Log, want.Log, got.Drain, want.Drain = nil, nil, nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("retired options changed the agent:\n%+v\n%+v", got, want)
	}
	line, _, _ := strings.Cut(text, "\n")
	for _, f := range retiredAgentFlags {
		if !strings.Contains(line, "--"+f.name) {
			t.Errorf("%s is not named: %s", f.name, line)
		}
	}
	if !strings.HasPrefix(line, "codeye agent: settings no longer used: ") || strings.Contains(text, "relay-value") {
		t.Fatalf("line %q", line)
	}
}

// TC-1807: a service configuration whose only model connection was the relay
// has no model: the start names the retired setting and says what to set,
// the agent gets no model flags, and a key stored for another provider is
// not used in its place.
func TestRelayOnlyConfigurationHasNoModel(t *testing.T) {
	base := t.TempDir()
	home, state := filepath.Join(base, "home"), filepath.Join(base, "state")
	calls := filepath.Join(base, "calls")
	exe := writeOpenCodeScript(t, filepath.Join(home, ".opencode", "bin", "opencode"), testedOpenCode, "echo x >> "+calls)
	if err := os.MkdirAll(filepath.Join(state, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	layout := instance.Layout{Root: state}
	if err := os.WriteFile(layout.ModelSecret(), []byte(`{"schema_version":"0.1","provider":"openai","api_key":"sk-probe-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = instance.SystemModelEnv })
	for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENCODE_API_KEY"} {
		t.Setenv(name, "")
	}
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"},"agent":{"model":{"opencode":"`+exe+`","name":"codeye-gateway/m","relay_file":"/srv/relay.json"}}}`), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if m := setupInstanceModel(context.Background(), cfg, layout, false, &out); m != nil || !strings.Contains(out.String(), "agent.model.relay_file is no longer used") || !strings.Contains(out.String(), "credential_file") {
		t.Fatalf("%+v\n%s", m, out.String())
	}
	if args := modelAgentArgs(cfg, layout); args != nil {
		t.Fatalf("agent model flags %v", args)
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Fatal("a model was called")
	}
	// The worker, which reads the file itself, ends every message with that.
	service := filepath.Join(base, "codeye.json")
	if err := os.WriteFile(service, []byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"},"agent":{"model":{"relay_file":"/srv/relay.json"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{Home: home})}
	scratch := filepath.Join(base, "attempt")
	worker.prepareAttempt(scratch)
	s, err := worker.OpenStageSession(nil, scratch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.Send(t.Context(), opencode.Message{Text: "x"}); r.Reason != opencode.ReasonConfigurationUnusable {
		t.Fatalf("message: %q", r.Reason)
	}
}

// TC-1807: the start names the retired settings of the configuration once,
// before it does anything with them.
func TestStartNamesRetiredSettings(t *testing.T) {
	cfg, layout := slowModelSetup(t, "0")
	cfg.Agent.Model = parsedModel(t, `{"effort":"low","roles":{"verify":{"effort":"high"}},"explore":true}`)
	savedDB, savedOpen := openInstanceDatabase, openStore
	t.Cleanup(func() { openInstanceDatabase, openStore = savedDB, savedOpen })
	openInstanceDatabase = func(context.Context, *instance.Config, instance.Layout, dbOptions) (*instanceDB, error) {
		return &instanceDB{managed: true, running: true}, nil
	}
	openStore = func(context.Context) (*postgres.Store, error) { return nil, errors.New("stub: no database") }
	var out, errb bytes.Buffer
	bringUp(context.Background(), cfg, layout, bringUpOptions{noProbe: true}, &out, &errb)
	const want = "configuration: settings no longer used: agent.model.roles, agent.model.explore (they have no effect; remove them from the configuration file)\n"
	if strings.Count(out.String(), "no longer used") != 1 || !strings.Contains(out.String(), want) {
		t.Fatalf("%s\n%s", out.String(), errb.String())
	}
}

func parsedModel(t *testing.T, model string) *instance.Model {
	t.Helper()
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":`+model+`}}`), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Agent.Model
}

// TC-1807: a worker started by an agent of an earlier build reads the hello
// it sends and uses none of the retired fields.
func TestWorkerReadsAnEarlierHello(t *testing.T) {
	const kept = `{"type":"hello","id":"1","protocol":"p","worker_id":"w","data_root":"","scratch_root":"","limits":{"max_files":0,"max_file_bytes":0,"max_total_bytes":0,"retries":0},` +
		`"git_executable":"","go_executable":"","go_mod_cache":"","tool_path":"","lease_margin_seconds":0,"model_executable":"/opt/opencode","model_name":"openai/m","model_effort":"low"`
	const retired = `,"review_max_calls":99,"review_parallel":4,"review_request_bytes":262144,"review_output_tokens":16384,"model_relay_file":"/srv/relay.json","model_roles":{"verify":{"effort":"high"}},` +
		`"model_explore":true,"model_explore_budget":{"tool_calls":5},"model_review_options":["repository_map"],"model_review_path":"direct","model_recheck_static_off":true,"model_copy_unused":true`
	read := func(line string) *workerproto.Hello {
		t.Helper()
		conn := workerproto.NewConn(strings.NewReader(line+"\n"), io.Discard)
		conn.Start()
		m, ok := <-conn.Incoming()
		h, isHello := m.(*workerproto.Hello)
		if !ok || !isHello {
			t.Fatalf("not read: %v", conn.Err())
		}
		return h
	}
	now, earlier := read(kept+"}"), read(kept+retired+"}")
	if a, b := workerModel(now), workerModel(earlier); a.Model != b.Model || a.Effort != "low" || b.Effort != "low" || a.CredentialFile != b.CredentialFile || a.ConfigFile != b.ConfigFile {
		t.Fatalf("model %+v, %+v", a, b)
	}
	env := func(h *workerproto.Hello) string {
		paths := &workerRuntimePaths{}
		paths.setFacts(h, nil, nil)
		doc, err := paths.attemptEnvironment(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	if a, b := env(now), env(earlier); a != b {
		t.Fatalf("the retired fields count in the node facts:\n%s\n%s", a, b)
	}
}

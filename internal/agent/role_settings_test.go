package agent

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// --model-effort and --model-roles are checked when the agent starts and
// reach every worker's hello unchanged; none set keeps the hello as before.
func TestRoleSettingsReachTheHello(t *testing.T) {
	for name, cfg := range map[string]Config{
		"effort":  {ModelEffort: "extreme"},
		"role":    {ModelRoles: map[string]opencode.RoleSetting{"probe": {Effort: "low"}}},
		"timeout": {ModelRoles: map[string]opencode.RoleSetting{"verify": {TimeoutSeconds: 4000}}},
	} {
		cfg.ControllerURL, cfg.StateDir, cfg.Workers = "http://127.0.0.1:1", t.TempDir(), 1
		_, err := New(cfg)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Code != ExitUsage || !strings.HasPrefix(exit.Msg, "--model-") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// With a model the settings are checked against it when the agent starts,
	// not at each call (where every review would fail model_not_configured).
	for name, cfg := range map[string]Config{
		"other provider": {ModelName: "anthropic/claude-opus-5-5", ModelRoles: map[string]opencode.RoleSetting{"verify": {Model: "openai/gpt-6.2-sol"}}},
		"relay model":    {ModelName: "codeye-gateway/gpt-6.2-sol", ModelRelayFile: "/abs/relay.json", ModelRoles: map[string]opencode.RoleSetting{"verify": {Model: "gpt-6.1-sol"}}},
	} {
		cfg.ControllerURL, cfg.StateDir, cfg.Workers = "http://127.0.0.1:1", t.TempDir(), 1
		cfg.ModelExecutable = "/abs/opencode"
		_, err := New(cfg)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Code != ExitUsage || !strings.Contains(exit.Msg, "roles.verify.model") {
			t.Errorf("%s: %v", name, err)
		}
	}
	roles := map[string]opencode.RoleSetting{"investigate": {Effort: "high", Model: "m2", OutputTokens: 32000, TimeoutSeconds: 1200}}
	hello := &workerproto.Hello{}
	setModelRoles(hello, Config{ModelEffort: "medium", ModelRoles: roles})
	want := map[string]workerproto.ModelRole{"investigate": {Effort: "high", Model: "m2", OutputTokens: 32000, TimeoutSeconds: 1200}}
	if hello.ModelEffort != "medium" || !reflect.DeepEqual(hello.ModelRoles, want) {
		t.Fatalf("hello %+v", hello)
	}
	empty := &workerproto.Hello{}
	setModelRoles(empty, Config{})
	if empty.ModelEffort != "" || empty.ModelRoles != nil {
		t.Fatalf("empty settings changed the hello: %+v", empty)
	}
}

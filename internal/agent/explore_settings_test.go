package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// --model-explore, a role's explore and --model-explore-budget are checked
// when the agent starts: a role that cannot explore, a budget the call
// record cannot hold and an exploring call through the relay are settings
// errors naming the setting. Set, they reach every worker's hello; unset,
// the hello's bytes are what they were before exploration existed.
func TestExploreSettingsAtAgentStart(t *testing.T) {
	yes := true
	for name, c := range map[string]struct {
		cfg  Config
		want string
	}{
		"role":   {Config{ModelRoles: map[string]opencode.RoleSetting{"documents": {Explore: &yes}}}, "roles.documents.explore"},
		"budget": {Config{ModelExploreBudget: explore.Budget{ToolCalls: explore.MaxToolCalls}}, "explore_budget.tool_calls"},
		"relay":  {Config{ModelName: "codeye-gateway/gpt-6.2-sol", ModelRelayFile: "/abs/relay.json", ModelExplore: true, ModelExecutable: "/abs/opencode"}, "explore"},
	} {
		c.cfg.ControllerURL, c.cfg.StateDir, c.cfg.Workers = "http://127.0.0.1:1", t.TempDir(), 1
		_, err := New(c.cfg)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Code != ExitUsage || !strings.Contains(exit.Msg, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	hello := &workerproto.Hello{}
	setModelRoles(hello, Config{ModelExplore: true, ModelExploreBudget: explore.Budget{ToolCalls: 8},
		ModelRoles: map[string]opencode.RoleSetting{"verify": {Explore: new(bool)}}})
	if !hello.ModelExplore || hello.ModelExploreBudget == nil || hello.ModelExploreBudget.ToolCalls != 8 ||
		hello.ModelRoles["verify"].Explore == nil || *hello.ModelRoles["verify"].Explore {
		t.Fatalf("hello %+v", hello)
	}
	empty := &workerproto.Hello{ModelName: "openai/gpt-6.2-sol"}
	setModelRoles(empty, Config{})
	b, _ := json.Marshal(empty)
	if strings.Contains(string(b), "explore") {
		t.Fatalf("hello without exploration changed: %s", b)
	}
}

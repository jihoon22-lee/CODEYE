package opencode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The probe makes the tool round trip for a model of an OpenCode
// configuration file whose direct reading is on for some role, and for no
// other: not for a model whose direct reading is off, not for a key file or
// a relay (their tool calls were verified on both OpenCode generations, and a
// relay's call is priced), and it never leaves a review role's switches
// changed.
func TestProbesExplorationOnlyForAConfigurationFileModel(t *testing.T) {
	native := nativeExploreConfig(t, "@ai-sdk/openai-compatible")
	if !native.ProbesExploration() {
		t.Fatal("a configuration file model with direct reading on is not probed")
	}
	off := native
	off.Explore = false
	if off.ProbesExploration() {
		t.Fatal("probed with direct reading off")
	}
	oneRole := off
	oneRole.Roles = map[string]RoleSetting{"verify": {Explore: boolp(true)}}
	if !oneRole.ProbesExploration() {
		t.Fatal("not probed with direct reading on for one role")
	}
	for name, cfg := range map[string]Config{
		"key file": {Model: "openai/gpt-6.2-sol", CredentialFile: "/k.json", Explore: true},
		"relay":    {Model: "codeye-gateway/claude-opus-5-5", RelayFile: "/r.json", Explore: true},
		"keyless":  {Model: "opencode/big-pickle", Explore: true},
	} {
		if cfg.ProbesExploration() {
			t.Errorf("%s: probed", name)
		}
		if got := cfg.ProbeExploration(t.Context(), nil, t.TempDir()); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The switch of the probe is no switch of a review role.
	if (Config{}).Explores("probe") || native.Explores("documents") || !native.Explores("probe") {
		t.Fatal("probe switch")
	}
}

// The probe's tool round trip is judged from what the platform's server
// served. A model that calls the tools is verified; one that answers
// without a call is not confirmed (the call is still a normal one); a
// server that refuses tools, a tool outside the platform's and a tool call
// written as text each fail with the call's own reason. None of this is
// asked of the model's words.
func TestLiveNativeConfigProbeRoundTrip(t *testing.T) {
	bin := nativeBin(t)
	f := nativeFiles[0]
	probe := func(t *testing.T, base string) *ExplorationProbe {
		path := f.write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
		home := filepath.Dir(path)
		digest, _ := PinNativeConfig(path, f.model, home)
		cfg := Config{Executable: bin, Model: f.model, ConfigFile: path, NativeHome: home, NativeConfigDigest: digest, Timeout: 2 * time.Minute, Explore: true}
		got := cfg.ProbeExploration(t.Context(), &executor.Executor{}, t.TempDir())
		if got == nil || got.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%+v", got)
		}
		return got
	}
	t.Run("calls the tools", func(t *testing.T) {
		base, _ := startFakeUpstream(t, "--tools", "explore")
		if got := probe(t, base); got.Status != ProbeExplorationVerified || got.ToolCalls == 0 || got.Reason != "" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("never calls a tool", func(t *testing.T) {
		base, _ := startFakeUpstream(t)
		if got := probe(t, base); got.Status != ProbeExplorationNoToolCall || got.ToolCalls != 0 || got.Reason != "" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("calls a tool outside the platform's", func(t *testing.T) {
		base, _ := startFakeUpstream(t, "--tools", "foreign")
		if got := probe(t, base); got.Status != ProbeExplorationFailed || got.Reason != "policy_blocked" {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("server rejects tools", func(t *testing.T) {
		base := chatServer(t, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"tools are not supported by this model","type":"invalid_request_error"}}`)
		})
		if got := probe(t, base); got.Status != ProbeExplorationFailed || got.Reason != "model_unavailable" || got.ToolCalls != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("tool call written as text", func(t *testing.T) {
		base := chatServer(t, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			text, _ := json.Marshal(`{"name":"codeye_read_source","arguments":{"path":"probe/check.txt"}}`)
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
		})
		if got := probe(t, base); got.Status != ProbeExplorationFailed || got.Reason != "model_output_invalid" || got.ToolCalls != 0 {
			t.Fatalf("%+v", got)
		}
	})
}

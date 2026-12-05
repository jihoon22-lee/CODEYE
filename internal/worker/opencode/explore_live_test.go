package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// TestLiveTimeoutCleansUpTheProcessTree: a call the provider does not
// answer in time ends model_timeout with the process tree's cleanup
// confirmed, whatever processes the binary started (OpenCode 2.x runs its
// session in a child server). Explicit opt-in, never a paid call:
// CODEYE_TEST_SLOW_UPSTREAM is scripts/fake_model_upstream.py
// --delay-seconds 60 (http://127.0.0.1:PORT/v1) and CODEYE_TEST_OPENCODE_BIN
// the binary.
func TestLiveTimeoutCleansUpTheProcessTree(t *testing.T) {
	upstream, bin := os.Getenv("CODEYE_TEST_SLOW_UPSTREAM"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || bin == "" || runtime.GOOS != "linux" {
		t.Skip("timeout against the slow fake upstream not requested (CODEYE_TEST_SLOW_UPSTREAM, CODEYE_TEST_OPENCODE_BIN; Linux)")
	}
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openai","api_key":"fake-key-0123456789","base_url":"`+upstream+`"}`, 0o600)
	cfg := Config{Executable: bin, Model: "openai/gpt-6.2-sol", CredentialFile: key, Timeout: 8 * time.Second}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
	var started []executor.ProcessIdentity
	runner := runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
		spec.OnStarted = func(_ context.Context, id executor.ProcessIdentity) error {
			started = append(started, id)
			return nil
		}
		return (&executor.Executor{}).Run(ctx, spec)
	})
	reply := cfg.Review(t.Context(), runner, q)
	if reply.Reason != "model_timeout" || reply.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("reason %q, cleanup %s", reply.Reason, reply.Cleanup)
	}
	if len(started) != 2 {
		t.Fatalf("%d processes started", len(started))
	}
	// Nothing of the run's process group is left: the executor confirmed
	// its group empty, and no process runs the binary from this call.
	if out, err := exec.Command("pgrep", "-s", strconv.Itoa(started[1].PID)).Output(); err == nil {
		t.Fatalf("session %d still has processes: %s", started[1].PID, out)
	}
	t.Logf("OpenCode %s: %s, cleanup %s", reply.Version, reply.Reason, reply.Cleanup)
}

// liveSource is a two-file snapshot for the live round trip.
type liveSource struct{}

func (liveSource) Files() []explore.File {
	return []explore.File{{Path: "app/charge.go", Size: 64}, {Path: "app/refund.go", Size: 64}}
}

func (liveSource) Lines(p string) ([]string, string, error) {
	if p != "app/charge.go" && p != "app/refund.go" {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("// %s line %d amount", filepath.Base(p), i))
	}
	return lines, "", nil
}

func (liveSource) EvidenceID(p string, start, end int) string {
	return fmt.Sprintf("ev_%s_%d_%d", strings.NewReplacer("/", "_", ".", "_").Replace(p), start, end)
}

// TestLiveExplorationRoundTrip is the platform tools' round trip through the
// adapter and the real OpenCode binary, for each provider kind exploration
// accepts with a key file. Explicit opt-in, never a paid call: run
// scripts/fake_model_upstream.py --tools explore --dump DIR
// (CODEYE_TEST_EXPLORE_UPSTREAM=http://127.0.0.1:PORT/v1,
// CODEYE_TEST_EXPLORE_DUMP=DIR) with CODEYE_TEST_OPENCODE_BIN the binary.
// Each call's requests offer the three platform tools and no other, the
// tool calls reach the platform's server under their codeye_ names, and the
// answer after them is collected.
func TestLiveExplorationRoundTrip(t *testing.T) {
	upstream, dump, bin := os.Getenv("CODEYE_TEST_EXPLORE_UPSTREAM"), os.Getenv("CODEYE_TEST_EXPLORE_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || dump == "" || bin == "" {
		t.Skip("exploration against the fake upstream not requested (CODEYE_TEST_EXPLORE_UPSTREAM, CODEYE_TEST_EXPLORE_DUMP, CODEYE_TEST_OPENCODE_BIN)")
	}
	dumped := func() []string {
		names, _ := filepath.Glob(filepath.Join(dump, "*.json"))
		slices.Sort(names)
		return names
	}
	offered := func(t *testing.T, path string) []string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range payload.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		return names
	}
	want := []string{"codeye_list_files", "codeye_read_source", "codeye_search_source"}
	input := json.RawMessage(`{"scope":{"excerpts":[{"id":"ev_app_charge_go_1_3","path":"app/charge.go","start_line":1,"end_line":3,"kind":"code","text":"1| // charge.go line 1 amount"}]}}`)
	for _, provider := range []struct{ id, model string }{{"openai", "gpt-6.2-sol"}, {"anthropic", "claude-sonnet-5-5"}} {
		t.Run(provider.id, func(t *testing.T) {
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"`+provider.id+`","api_key":"fake-key-0123456789","base_url":"`+upstream+`"}`, 0o600)
			cfg := Config{Executable: bin, Model: provider.id + "/" + provider.model, CredentialFile: key, Timeout: 2 * time.Minute, Explore: true}
			before := len(dumped())
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return candidates.", Input: input, Explore: liveSource{}}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			if reply.Reason != "" || reply.Exploration == nil || len(reply.Exploration.Calls) == 0 || reply.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("reason %q, cleanup %s, exploration %+v", reply.Reason, reply.Cleanup, reply.Exploration)
			}
			for _, call := range reply.Exploration.Calls {
				// The record names the tool without the server's prefix.
				if !slices.Contains(want, executor.ToolServer+"_"+call.Tool) {
					t.Fatalf("tool call %+v", call)
				}
			}
			requests := dumped()[before:]
			if len(requests) < 2 {
				t.Fatalf("%d requests", len(requests))
			}
			for _, r := range requests {
				if got := offered(t, r); !slices.Equal(got, want) {
					t.Fatalf("%s offers %v, want %v", filepath.Base(r), got, want)
				}
			}
			t.Logf("%s (OpenCode %s): %d requests, %d tool calls, %d turns", provider.id, reply.Version, len(requests), len(reply.Exploration.Calls), reply.Exploration.Turns)
		})
	}
}

// TestLiveNativeConfigCall: a model chosen from an operator's OpenCode
// configuration file (the admin screen's path) reaches the provider through
// the real binary with the file's model ID, headers and output limit.
// Explicit opt-in, never a paid call: the fake upstream of
// TestLiveEffortReachesTheUpstream (CODEYE_TEST_EFFORT_UPSTREAM,
// CODEYE_TEST_EFFORT_DUMP) and CODEYE_TEST_OPENCODE_BIN.
func TestLiveNativeConfigCall(t *testing.T) {
	upstream, dump, bin := os.Getenv("CODEYE_TEST_EFFORT_UPSTREAM"), os.Getenv("CODEYE_TEST_EFFORT_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || dump == "" || bin == "" {
		t.Skip("native configuration against the fake upstream not requested (CODEYE_TEST_EFFORT_UPSTREAM, CODEYE_TEST_EFFORT_DUMP, CODEYE_TEST_OPENCODE_BIN)")
	}
	for _, tc := range []struct{ pkg, id, capField string }{
		{"@ai-sdk/anthropic", "claude-sonnet-5-5", "max_tokens"},
		{"@ai-sdk/openai", "gpt-6.2-sol", "max_output_tokens"},
	} {
		t.Run(tc.pkg, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "opencode.json")
			raw := `{"model":"corp/alias","provider":{"corp":{"npm":"` + tc.pkg + `","options":{"baseURL":"` + upstream + `","apiKey":"fake-key-0123456789","timeout":60000},` +
				`"models":{"alias":{"id":"` + tc.id + `","name":"Alias","limit":{"context":200000,"output":12000},"headers":{"X-Codeye-Fixture":"native"}}}}}}`
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			digest, _ := PinNativeConfig(path, "corp/alias", dir)
			cfg := Config{Executable: bin, Model: "corp/alias", ConfigFile: path, NativeHome: dir, NativeConfigDigest: digest, Timeout: 2 * time.Minute}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			if reply.Reason != "" && reply.Reason != "model_output_invalid" {
				t.Fatalf("%s (cleanup %s)", reply.Reason, reply.Cleanup)
			}
			names, _ := filepath.Glob(filepath.Join(dump, "*.json"))
			slices.Sort(names)
			last := names[len(names)-1]
			var payload map[string]any
			raw2, _ := os.ReadFile(last)
			if err := json.Unmarshal(raw2, &payload); err != nil {
				t.Fatal(err)
			}
			headers, _ := os.ReadFile(strings.TrimSuffix(last, ".json") + ".headers")
			if payload["model"] != tc.id || !strings.Contains(strings.ToLower(string(headers)), `"x-codeye-fixture": "native"`) {
				t.Fatalf("model %v, headers %s", payload["model"], headers)
			}
			t.Logf("%s (OpenCode %s): model %v, %s %v", tc.pkg, reply.Version, payload["model"], tc.capField, payload[tc.capField])
		})
	}
}

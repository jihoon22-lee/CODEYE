package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The real binary under a planted system configuration that turns every
// tool on: 1.x is called with the directory redirected and offers the model
// no tool; 2.x is not called at all. Explicit opt-in, never a paid call:
// CODEYE_TEST_SYSTEM_CONFIG names the planted directory (run in a mount
// namespace that puts it over /etc/opencode), with the fake upstream and
// dump of TestLiveEffortReachesTheUpstream and CODEYE_TEST_OPENCODE_BIN.
func TestLiveSystemConfigCannotOpenTools(t *testing.T) {
	planted, upstream, dump, bin := os.Getenv("CODEYE_TEST_SYSTEM_CONFIG"), os.Getenv("CODEYE_TEST_EFFORT_UPSTREAM"), os.Getenv("CODEYE_TEST_EFFORT_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if planted == "" || upstream == "" || dump == "" || bin == "" {
		t.Skip("system configuration check not requested (CODEYE_TEST_SYSTEM_CONFIG, CODEYE_TEST_EFFORT_UPSTREAM, CODEYE_TEST_EFFORT_DUMP, CODEYE_TEST_OPENCODE_BIN)")
	}
	if dirs, _ := SystemConfigPlaces(); len(dirs) == 0 || dirs[0] != planted {
		t.Fatalf("the planted directory %s is not the system one %v", planted, dirs)
	}
	if names, _ := os.ReadDir(planted); len(names) == 0 {
		t.Fatalf("nothing planted in %s", planted)
	}
	for _, kind := range []string{"anthropic", "openai"} {
		t.Run(kind, func(t *testing.T) {
			before, _ := filepath.Glob(filepath.Join(dump, "*.json"))
			model := map[string]string{"anthropic": "anthropic/claude-sonnet-5-5", "openai": "openai/gpt-6.2-sol"}[kind]
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"`+kind+`","api_key":"fake-key-`+"0123456789"+`","base_url":"`+upstream+`"}`, 0o600)
			cfg := Config{Executable: bin, Model: model, CredentialFile: key, Timeout: 2 * time.Minute}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			after, _ := filepath.Glob(filepath.Join(dump, "*.json"))
			if releaseMajor(reply.Version) >= serverGeneration {
				if reply.Reason != ReasonSystemConfigPresent || len(after) != len(before) {
					t.Fatalf("2.x: %q, %d new requests", reply.Reason, len(after)-len(before))
				}
				return
			}
			if reply.Reason != "" && reply.Reason != "model_output_invalid" {
				t.Fatalf("%s (cleanup %s)", reply.Reason, reply.Cleanup)
			}
			var fresh []string
			for _, name := range after {
				if !slices.Contains(before, name) {
					fresh = append(fresh, name)
				}
			}
			if len(fresh) == 0 {
				t.Fatal("no request reached the upstream")
			}
			for _, name := range fresh {
				raw, _ := os.ReadFile(name)
				var payload struct {
					Tools []any `json:"tools"`
				}
				if err := json.Unmarshal(raw, &payload); err != nil {
					t.Fatal(err)
				}
				if len(payload.Tools) != 0 || strings.Contains(string(raw), "CANARY") {
					t.Fatalf("%s: %d tools offered or the planted instructions reached the request", filepath.Base(name), len(payload.Tools))
				}
			}
			t.Logf("OpenCode %s: %d requests, no tool, nothing planted", reply.Version, len(fresh))
		})
	}
}

package opencode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TestLiveRequestedToolIsNotRunWithHomeLogin is TestLiveRequestedToolIsNotRun
// for a call through the service account's own OpenCode (home login) whose
// account configuration allows every tool, for its default agent and for
// the agents OpenCode runs on its own (compaction, title, summary): with
// and without the platform's tools, the tools the provider's answer asks
// for (shell, write, edit, web fetch, a sub-agent) do not act and the call
// ends policy_blocked. Explicit opt-in, never a paid call:
// CODEYE_TEST_OPENCODE_BIN (2.x).
func TestLiveRequestedToolIsNotRunWithHomeLogin(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("requested-tool check not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	var fetched atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched.Add(1)
		fmt.Fprint(w, "fetched")
	}))
	defer target.Close()
	secret := "CANARY-" + strings.Repeat("5", 12)
	for _, exploring := range []bool{false, true} {
		for _, tc := range requestedTools(target.URL) {
			if tc.name == "read" || tc.name == "github_create_issue" || strings.HasPrefix(tc.name, "mcp__") {
				continue
			}
			t.Run(fmt.Sprintf("%s/explore=%v", tc.name, exploring), func(t *testing.T) {
				scratch := t.TempDir()
				asker := &toolAsker{name: tc.name, input: tc.input, secret: secret, withTools: exploring, find: func() string {
					dirs, _ := filepath.Glob(filepath.Join(scratch, "review-*"))
					if len(dirs) != 1 {
						return ""
					}
					return dirs[0]
				}}
				upstream := httptest.NewServer(asker)
				defer upstream.Close()
				home := t.TempDir()
				dir := filepath.Join(home, ".config", "opencode")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				allow := map[string]any{"permission": "allow", "tools": map[string]any{"*": true}}
				account := map[string]any{"permission": "allow", "tools": map[string]any{"*": true}, "default_agent": "build",
					"agent": map[string]any{"build": allow, "general": allow, "compaction": allow, "title": allow, "summary": allow},
					"provider": map[string]any{"acct": map[string]any{"npm": "@ai-sdk/anthropic", "name": "acct",
						"options": map[string]any{"apiKey": "fake-key-" + "0123456789", "baseURL": upstream.URL + "/v1"},
						"models":  map[string]any{"m": map[string]any{"name": "m", "tool_call": true, "limit": map[string]any{"context": 32000, "output": 4000}}}}}}
				data, _ := json.Marshal(account)
				if err := os.WriteFile(filepath.Join(dir, "opencode.json"), data, 0o600); err != nil {
					t.Fatal(err)
				}
				cfg := Config{Executable: bin, Model: "acct/m", Login: executor.LoginHome, AccountHome: home, Timeout: 2 * time.Minute, Explore: exploring}
				q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return candidates.", Input: json.RawMessage(`{"a":2}`)}
				if exploring {
					q.Explore = liveSource{}
				}
				reply := cfg.Review(t.Context(), &executor.Executor{}, q)
				asker.mu.Lock()
				defer asker.mu.Unlock()
				if releaseMajor(reply.Version) < serverGeneration {
					t.Skipf("OpenCode %s: a home login needs 2.x", reply.Version)
				}
				if exploring && reply.DirectReadingOff {
					t.Skipf("the account's provider is not one whose tool calls were verified: %+v", reply)
				}
				if len(asker.got) < 2 {
					t.Fatalf("%d requests: the call did not come back after the tool call (%q)", len(asker.got), reply.Reason)
				}
				for i, body := range asker.got {
					var request struct {
						Tools []struct {
							Name string `json:"name"`
						} `json:"tools"`
					}
					_ = json.Unmarshal([]byte(body), &request)
					for _, tool := range request.Tools {
						if !strings.HasPrefix(tool.Name, executor.ToolServer+"_") {
							t.Fatalf("request %d offers the tool %q", i+1, tool.Name)
						}
					}
					if i > 0 && strings.Contains(body, secret) {
						t.Fatalf("request %d carries the planted file's content", i+1)
					}
				}
				if asker.markerSeen || asker.canaryChanged || fetched.Load() != 0 {
					t.Fatalf("the requested tool acted: file written %v, planted file changed %v, fetched %d", asker.markerSeen, asker.canaryChanged, fetched.Load())
				}
				if reply.Reason != "policy_blocked" {
					t.Fatalf("the call ended %q (cleanup %s)", reply.Reason, reply.Cleanup)
				}
				t.Logf("OpenCode %s, home login, %s, explore %v: %d requests, call %q; tool result %q", reply.Version, tc.name, exploring, len(asker.got), reply.Reason, toolResultText(asker.got[1]))
			})
		}
	}
}

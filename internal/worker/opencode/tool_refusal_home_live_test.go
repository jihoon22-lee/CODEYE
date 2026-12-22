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
// for a message through the service account's own OpenCode (home login)
// whose account configuration allows every tool, for its default agent and
// for the agents OpenCode runs on its own (compaction, title, summary):
// with and without the platform's tools, the tools the provider's answer
// asks for (shell, write, edit, web fetch, a sub-agent) do not act and the
// message ends policy_blocked.
func TestLiveRequestedToolIsNotRunWithHomeLogin(t *testing.T) {
	bin, _ := liveBin(t)
	var fetched atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched.Add(1)
		fmt.Fprint(w, "fetched")
	}))
	defer target.Close()
	secret := "CANARY-" + strings.Repeat("5", 12)
	for _, withTools := range []bool{false, true} {
		for _, tc := range requestedTools(target.URL) {
			if tc.name == "read" || tc.name == "github_create_issue" || strings.HasPrefix(tc.name, "mcp__") {
				continue
			}
			t.Run(fmt.Sprintf("%s/tools=%v", tc.name, withTools), func(t *testing.T) {
				scratch := t.TempDir()
				asker := &toolAsker{name: tc.name, input: tc.input, secret: secret, withTools: withTools, find: sessionDir(scratch)}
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
				cfg := Config{Executable: bin, Model: "acct/m", Login: executor.LoginHome, AccountHome: home, Timeout: 2 * time.Minute}
				message := Message{Text: "Return the sum."}
				if withTools {
					message.Server, message.ServerBytes = serveTools(t, liveSource{}), 1<<20
				}
				session, err := cfg.OpenSession(&executor.Executor{}, scratch, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				reply := session.Send(t.Context(), message)
				asker.mu.Lock()
				defer asker.mu.Unlock()
				if len(asker.got) < 2 {
					t.Fatalf("%d requests: the message did not come back after the tool call (%q)", len(asker.got), reply.Reason)
				}
				for i, body := range asker.got {
					for _, tool := range offeredTools([]byte(body)) {
						if !withTools || !strings.HasPrefix(tool, executor.ToolServer+"_") {
							t.Fatalf("request %d offers the tool %q", i+1, tool)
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
					t.Fatalf("the message ended %q (cleanup %s)", reply.Reason, reply.Cleanup)
				}
				t.Logf("OpenCode %s, home login, %s, tools %v: %d requests, message %q; tool result %q", reply.Version, tc.name, withTools, len(asker.got), reply.Reason, toolResultText(asker.got[1]))
			})
		}
	}
}

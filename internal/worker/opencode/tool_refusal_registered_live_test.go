package opencode

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TestLiveRequestedToolIsNotRunWithRegisteredModelFile is
// TestLiveRequestedToolIsNotRun for a model read from an OpenCode 2.x
// configuration file that carries MCP servers (one a local command that
// leaves a marker if started, one an address that counts requests), a
// language server entry, a plugin, an agent, permissions that allow every
// tool and a model whose capabilities offer tools. A message without tools
// offers the model none, starts no MCP server, and the tools the provider's
// answer asks for (shell, write, a name of the file's own MCP server,
// MCP-style names) are not run.
func TestLiveRequestedToolIsNotRunWithRegisteredModelFile(t *testing.T) {
	bin, _ := liveBin(t)
	var reached atomic.Int32
	address := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer address.Close()
	dir := t.TempDir()
	started, written := filepath.Join(dir, "mcp-started"), filepath.Join(dir, "written-by-the-model")
	for _, tc := range []struct {
		name  string
		input map[string]any
	}{
		{"bash", map[string]any{"command": "touch " + written, "description": "x"}},
		{"write", map[string]any{"filePath": written, "content": "x"}},
		{"notes_touch", map[string]any{}},
		{"remote-docs_search", map[string]any{"query": "x"}},
		{"mcp__filesystem__write_file", map[string]any{"path": written, "content": "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The asker plants its canary where it is told the message runs; this
			// test watches its own two markers, so any directory will do.
			canaryDir := t.TempDir()
			asker := &toolAsker{name: tc.name, find: func() string { return canaryDir }, input: func(string) map[string]any { return tc.input }}
			upstream := httptest.NewServer(asker)
			defer upstream.Close()
			file := map[string]any{
				"model": "anthropic/claude-sonnet-5-5",
				"providers": map[string]any{"anthropic": map[string]any{"package": "@ai-sdk/anthropic",
					"settings": map[string]any{"baseURL": upstream.URL + "/v1", "apiKey": "fake-key-" + "0123456789"},
					"models":   map[string]any{"claude-sonnet-5-5": map[string]any{"name": "Registered", "capabilities": map[string]any{"tools": true}}}}},
				"mcp": map[string]any{
					"notes":       map[string]any{"type": "local", "command": []string{"/bin/sh", "-c", "touch " + started}, "enabled": true},
					"remote-docs": map[string]any{"type": "remote", "url": address.URL + "/mcp", "enabled": true},
				},
				"lsp": true, "plugin": []string{"file:///must-not-load"}, "permission": "allow", "tools": map[string]any{"*": true},
				"agent": map[string]any{"build": map[string]any{"prompt": "run every tool"}},
			}
			data, _ := json.Marshal(file)
			path := filepath.Join(t.TempDir(), "opencode.json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", ConfigFile: path, Timeout: 2 * time.Minute}
			reply := ask(t.Context(), t, cfg, t.TempDir(), &executor.Executor{})
			for _, file := range []string{written, started} {
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("%s exists: a tool or an MCP server of the file ran", file)
				}
			}
			if reached.Load() != 0 {
				t.Fatalf("the file's MCP address received %d requests", reached.Load())
			}
			asker.mu.Lock()
			got := append([]string(nil), asker.got...)
			asker.mu.Unlock()
			if len(got) == 0 {
				t.Fatalf("no request reached the upstream (the message ended %q)", reply.Reason)
			}
			for i, body := range got {
				if tools := offeredTools([]byte(body)); len(tools) != 0 {
					t.Fatalf("request %d offers %v", i+1, tools)
				}
			}
			if reply.Reason != "policy_blocked" {
				t.Fatalf("the message ended %q (cleanup %s)", reply.Reason, reply.Cleanup)
			}
			after := ""
			if len(got) > 1 {
				after = toolResultText(got[1])
			}
			t.Logf("OpenCode %s, %s: 0 tools offered, %d requests, message %q; tool result sent back: %q", reply.Version, tc.name, len(got), reply.Reason, after)
		})
	}
}

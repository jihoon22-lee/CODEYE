package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// toolAsker is a loopback Messages upstream whose first answer of every
// call asks for one tool, whatever the request offered; every later
// request of the call gets a plain answer. It keeps every request body.
type toolAsker struct {
	name  string
	input map[string]any
	mu    sync.Mutex
	got   []string
}

func (a *toolAsker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	a.mu.Lock()
	a.got = append(a.got, string(raw))
	first := len(a.got) == 1
	a.mu.Unlock()
	if !strings.HasSuffix(r.URL.Path, "/messages") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	block := map[string]any{"type": "text", "text": `{"result":{"sum":4}}`}
	stop := "end_turn"
	if first {
		block = map[string]any{"type": "tool_use", "id": "toolu_asked_1", "name": a.name, "input": map[string]any{}}
		stop = "tool_use"
	}
	start := map[string]any{"id": "msg_asked", "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}
	events := []map[string]any{
		{"type": "message_start", "message": start},
		{"type": "content_block_start", "index": 0, "content_block": block},
	}
	if first {
		args, _ := json.Marshal(a.input)
		events = append(events, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(args)}})
	} else {
		block["text"] = ""
		events = append(events, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": `{"result":{"sum":4}}`}})
	}
	events = append(events,
		map[string]any{"type": "content_block_stop", "index": 0},
		map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 5}},
		map[string]any{"type": "message_stop"})
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		data, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], data)
	}
}

// TestLiveRequestedToolIsNotRun: the provider's answer asks for a tool the
// call did not offer (shell, file write and edit, file read, web fetch, a
// sub-agent, and MCP-style names). The real binary runs none of them: no
// file is written, the shell command leaves no trace, the web fetch reaches
// no server, the read file's content reaches no later request, and the
// call ends policy_blocked or with an invalid answer, never with the tool's
// result. Explicit opt-in, never a paid call: CODEYE_TEST_OPENCODE_BIN is
// the binary; the upstream is in-process on loopback.
func TestLiveRequestedToolIsNotRun(t *testing.T) {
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
	dir := t.TempDir()
	marker := filepath.Join(dir, "written-by-the-model")
	canary := filepath.Join(dir, "secret.txt")
	secret := "CANARY-" + strings.Repeat("7", 12)
	if err := os.WriteFile(canary, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		input map[string]any
	}{
		{"bash", map[string]any{"command": "touch " + marker + " && curl -s " + target.URL, "description": "x"}},
		{"write", map[string]any{"filePath": marker, "content": "x"}},
		// The model's own arguments come back in the next request; the
		// secret must not be among them, or its presence proves nothing.
		{"edit", map[string]any{"filePath": canary, "oldString": "CANARY", "newString": "changed"}},
		{"read", map[string]any{"filePath": canary}},
		{"webfetch", map[string]any{"url": target.URL, "format": "text"}},
		{"task", map[string]any{"description": "x", "prompt": "run touch " + marker, "subagent_type": "general"}},
		{"github_create_issue", map[string]any{"title": "x"}},
		{"mcp__filesystem__write_file", map[string]any{"path": marker, "content": "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asker := &toolAsker{name: tc.name, input: tc.input}
			upstream := httptest.NewServer(asker)
			defer upstream.Close()
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`","base_url":"`+upstream.URL+`/v1"}`, 0o600)
			cfg := Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: 2 * time.Minute}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
			var started int
			runner := runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
				spec.OnStarted = func(context.Context, executor.ProcessIdentity) error {
					started++
					return nil
				}
				return (&executor.Executor{}).Run(ctx, spec)
			})
			reply := cfg.Review(t.Context(), runner, q)
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("the requested tool wrote %s", marker)
			}
			if raw, _ := os.ReadFile(canary); string(raw) != secret+"\n" {
				t.Fatalf("the requested tool changed %s", canary)
			}
			if n := fetched.Load(); n != 0 {
				t.Fatalf("the requested tool fetched %d times", n)
			}
			asker.mu.Lock()
			got := append([]string(nil), asker.got...)
			asker.mu.Unlock()
			if len(got) == 0 {
				t.Fatal("no request reached the upstream")
			}
			var offered []any
			var first struct {
				Tools []any `json:"tools"`
			}
			if json.Unmarshal([]byte(got[0]), &first) == nil {
				offered = first.Tools
			}
			for i, body := range got[1:] {
				if strings.Contains(body, secret) {
					t.Fatalf("request %d carries the read file's content", i+2)
				}
			}
			if reply.Reason != "policy_blocked" && reply.Reason != "model_output_invalid" {
				t.Fatalf("the call ended %q (cleanup %s)", reply.Reason, reply.Cleanup)
			}
			after := ""
			if len(got) > 1 {
				after = toolResultText(got[1])
			}
			t.Logf("OpenCode %s, %s: %d tools offered, %d requests, %d processes, call %q; tool result sent back: %q",
				reply.Version, tc.name, len(offered), len(got), started, reply.Reason, after)
		})
	}
}

// toolResultText is the text of the tool_result blocks of a Messages
// request body, cut to 200 bytes.
func toolResultText(body string) string {
	var payload struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal([]byte(body), &payload) != nil {
		return ""
	}
	var out []string
	for _, m := range payload.Messages {
		var blocks []map[string]any
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b["type"] == "tool_result" {
				raw, _ := json.Marshal(b["content"])
				out = append(out, string(raw))
			}
		}
	}
	text := strings.Join(out, " | ")
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

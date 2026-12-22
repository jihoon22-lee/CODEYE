package opencode

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// cappedChatUpstream is a loopback chat completions server of a reasoning
// model. A request whose newest user message holds MSG-CAP is answered with
// reasoning only and the finish reason length (the step used its whole
// output cap and wrote no answer); so is OpenCode's continuation request of
// a message that holds MSG-CAPALL. The continuation of a message that holds
// MSG-CAPTOOL calls codeye_read_file, and the request with its result
// gets the answer. Every other request gets a short answer.
// It keeps the output cap each request carried.
type cappedChatUpstream struct {
	mu   sync.Mutex
	caps []any
}

func (u *cappedChatUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		MaxTokens any `json:"max_tokens"`
		Messages  []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &body)
	newest := ""
	for _, m := range body.Messages {
		if m.Role == "user" {
			data, _ := json.Marshal(m.Content)
			newest = string(data)
		}
	}
	continuation := strings.Contains(newest, "output token limit")
	toolResult := false
	for _, m := range body.Messages {
		toolResult = toolResult || m.Role == "tool"
	}
	capped := strings.Contains(newest, "MSG-CAP") || continuation && strings.Contains(string(raw), "MSG-CAPALL")
	callTool := continuation && strings.Contains(string(raw), "MSG-CAPTOOL") && !toolResult
	u.mu.Lock()
	u.caps = append(u.caps, body.MaxTokens)
	u.mu.Unlock()
	chunk := func(delta map[string]any, finish any, usage any) {
		event := map[string]any{"id": "c1", "object": "chat.completion.chunk", "created": 1, "model": "m",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
		if usage != nil {
			event["usage"] = usage
		}
		data, _ := json.Marshal(event)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)
	chunk(map[string]any{"reasoning_content": "thinking on and on"}, nil, nil)
	switch {
	case capped:
		chunk(map[string]any{}, "length", map[string]any{"prompt_tokens": 50, "completion_tokens": 2000, "total_tokens": 2050})
	case callTool:
		chunk(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_cap_1", "type": "function",
			"function": map[string]any{"name": "codeye_read_file", "arguments": `{"path":"app/charge.go","start_line":1,"end_line":3}`}}}}, nil, nil)
		chunk(map[string]any{}, "tool_calls", map[string]any{"prompt_tokens": 50, "completion_tokens": 5, "total_tokens": 55})
	default:
		chunk(map[string]any{"content": "ANSWER-PLAIN"}, nil, nil)
		chunk(map[string]any{}, "stop", map[string]any{"prompt_tokens": 50, "completion_tokens": 3, "total_tokens": 53,
			"prompt_tokens_details": map[string]any{"cached_tokens": 40}})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// sent is the output caps of the requests since the first n.
func (u *cappedChatUpstream) sent(n int) []any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]any(nil), u.caps[n:]...)
}

// TC-1618, TC-1619: through the real OpenCode binary, a message whose step
// the model server ends with the finish reason length and reasoning only is
// followed by OpenCode's own continuation requests. When the continuation
// answers (one request more), or calls a tool and then answers, the message
// is answered with that text (TC-1619). When the two continuations are cut
// too, OpenCode ends with its output-limit error and the message ends with
// model_step_output_cap: no text, the cap named, the session still open for
// the next message (TC-1618). A message with tools ends the same way. Each
// request carries the output limit of the file's model (131072).
func TestLiveSessionCapStop(t *testing.T) {
	const outputLimit = 131072
	bin, release := liveBin(t)
	up := &cappedChatUpstream{}
	upstream := httptest.NewServer(up)
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "opencode.json")
	file := withoutToolSources(registeredFile(upstream.URL, filepath.Join(t.TempDir(), "m"), "http://127.0.0.1:9/mcp", "max_tokens", true, outputLimit))
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Executable: bin, Model: "local/Local LLM", ConfigFile: path, Timeout: 2 * time.Minute}
	s, err := cfg.OpenSession(&executor.Executor{}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		text             string
		tools, capped    bool
		requests, called int
	}{
		{"MSG-ONE: answer.", false, false, 1, 0},
		{"MSG-CAP: think.", false, false, 2, 0},
		{"MSG-CAPTOOL: read.", true, false, 3, 1},
		{"MSG-CAPALL: think.", false, true, 3, 0},
		{"MSG-CAPALL: read.", true, true, 3, 0},
		{"MSG-AFTER: answer.", false, false, 1, 0},
	} {
		message, calls := Message{Text: m.text}, func() int { return 0 }
		if m.tools {
			server := serveTools(t, liveSource{})
			message.Server, message.ServerBytes, calls = server, 1<<20, func() int { return len(server.Calls()) }
		}
		before := len(up.sent(0))
		r := s.Send(t.Context(), message)
		want := ""
		if m.capped {
			want = ReasonStepOutputCap
		}
		if r.Reason != want || r.OutputCapReached != m.capped || (r.Text == "") != m.capped || r.Cleanup != executor.CleanupConfirmed || r.SessionID == "" {
			t.Fatalf("OpenCode %s, %q: %+v", release, m.text, r)
		}
		if m.requests == 1 && (r.Usage == nil || r.Usage.Input != 10 || r.Usage.Cache.Read != 40) {
			t.Fatalf("%q: a prompt of 50 tokens, 40 of them cached, is recorded as %+v", m.text, r.Usage)
		}
		caps := up.sent(before)
		if len(caps) != m.requests || calls() != m.called {
			t.Fatalf("%q: %d requests and %d tool calls, want %d and %d", m.text, len(caps), calls(), m.requests, m.called)
		}
		for _, c := range caps {
			if c != float64(outputLimit) {
				t.Fatalf("a request carried max_tokens %v, want %d", c, outputLimit)
			}
		}
	}
	if c := s.Close(); c != executor.CleanupConfirmed {
		t.Fatalf("close: %s", c)
	}
}

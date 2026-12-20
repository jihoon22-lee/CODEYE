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
// MSG-CAPTOOL calls codeye_read_source, and the request with its result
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
			"function": map[string]any{"name": "codeye_read_source", "arguments": `{"path":"app/charge.go","start_line":1,"end_line":3}`}}}}, nil, nil)
		chunk(map[string]any{}, "tool_calls", map[string]any{"prompt_tokens": 50, "completion_tokens": 5, "total_tokens": 55})
	default:
		chunk(map[string]any{"content": "ANSWER-PLAIN"}, nil, nil)
		chunk(map[string]any{}, "stop", map[string]any{"prompt_tokens": 50, "completion_tokens": 3, "total_tokens": 53})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// sent is the output caps of the requests since the first n.
func (u *cappedChatUpstream) sent(n int) []any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]any(nil), u.caps[n:]...)
}

// TC-1618, TC-1619: through the real OpenCode 2.x binary, a session-role
// message whose step the model server ends with the finish reason length and
// reasoning only is followed by OpenCode's own continuation requests. When
// the continuation answers (one request more), or calls a tool and then
// answers, the message is answered with that text and counts the empty
// capped step (TC-1619). When the two continuations are cut too, OpenCode
// ends with its output-limit error and the message ends with
// model_step_output_cap: no text, the cap named, the session still open for
// the next message (TC-1618). A message with tools ends the same way. Without a role cap each request carries the model's own output
// limit (131072 in the file); with output_tokens 2000 for the role, 2000.
// Explicit opt-in, never a paid call: CODEYE_TEST_OPENCODE_BIN (2.x); the
// model server is in-process on loopback.
func TestLiveSessionCapStop(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("session cap stop not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	up := &cappedChatUpstream{}
	upstream := httptest.NewServer(up)
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "opencode.json")
	file := withoutToolSources(registeredFile(upstream.URL, filepath.Join(t.TempDir(), "m"), "http://127.0.0.1:9/mcp", "max_tokens", true, 131072))
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		roles map[string]RoleSetting
		cap   float64
	}{{nil, 131072}, {map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}, 2000}} {
		cfg := Config{Executable: bin, Model: "local/Local LLM", ConfigFile: path, Timeout: 2 * time.Minute, Roles: tc.roles}
		s, err := cfg.OpenSession(&executor.Executor{}, t.TempDir(), strings.Repeat("0", 64), SessionRoleRecheck, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []struct {
			msg      Message
			requests int
			capped   bool
			empty    int
		}{
			{Message{Text: "MSG-ONE: answer."}, 1, false, 0},
			{Message{Text: "MSG-CAP: think."}, 2, false, 1},
			{Message{Text: "MSG-CAPTOOL: read.", Explore: liveSource{}}, 3, false, 1},
			{Message{Text: "MSG-CAPALL: think."}, 3, true, 0},
			{Message{Text: "MSG-CAPALL: read.", Explore: liveSource{}}, 3, true, 0},
			{Message{Text: "MSG-AFTER: answer."}, 1, false, 0},
		} {
			before := len(up.sent(0))
			r := s.Send(t.Context(), m.msg)
			caps := up.sent(before)
			t.Logf("OpenCode %s, cap %v, %.20q: reason %q, text %q, cap reached %v, empty capped steps %d, declared %d, usage %+v, requests %d", r.Version, tc.cap, m.msg.Text, r.Reason, r.Text, r.OutputCapReached, r.CappedSteps, r.OutputCap, r.Usage, len(caps))
			if releaseMajor(r.Version) < serverGeneration && r.Version != "" {
				t.Skipf("OpenCode %s: sessions need 2.x", r.Version)
			}
			if m.empty > 0 && (r.Exploration == nil) != (m.msg.Explore == nil) {
				t.Fatalf("%q: exploration %+v", m.msg.Text, r.Exploration)
			}
			want := ""
			if m.capped {
				want = ReasonStepOutputCap
			}
			if r.Reason != want || r.OutputCapReached != m.capped || (r.Text == "") != m.capped || r.CappedSteps != m.empty || r.Cleanup != executor.CleanupConfirmed || r.SessionID == "" || len(caps) != m.requests {
				t.Fatalf("%q: %+v, %d requests", m.msg.Text, r, len(caps))
			}
			if wantCap := int(tc.cap); tc.roles != nil && r.OutputCap != wantCap {
				t.Fatalf("declared %d", r.OutputCap)
			}
			for _, c := range caps {
				if c != tc.cap {
					t.Fatalf("a request carried max_tokens %v, want %v", c, tc.cap)
				}
			}
		}
		if c := s.Close(); c != executor.CleanupConfirmed {
			t.Fatalf("close: %s", c)
		}
	}
}

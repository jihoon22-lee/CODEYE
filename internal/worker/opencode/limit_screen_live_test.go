package opencode

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// stallingAsker is a loopback Messages upstream: with tool set, its first
// answer asks for that tool; every other request is held open, with no
// byte sent, until the client goes away.
type stallingAsker struct {
	tool     string
	requests atomic.Int32
}

func (a *stallingAsker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/messages") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	// The whole body is read first: the server notices a client that went
	// away only after that.
	_, _ = io.Copy(io.Discard, r.Body)
	if n := a.requests.Add(1); n > 1 || a.tool == "" {
		// Held until the client goes away, or the test's bound.
		select {
		case <-r.Context().Done():
		case <-time.After(90 * time.Second):
		}
		return
	}
	start := map[string]any{"id": "msg_stall_1", "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}
	events := []map[string]any{
		{"type": "message_start", "message": start},
		{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": "toolu_stall_1", "name": a.tool, "input": map[string]any{}}},
		{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"command":"true","description":"x"}`}},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 5}},
		{"type": "message_stop"},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		data, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], data)
	}
}

// TestLiveLimitEndedMessageIsScreened (TC-1638): the provider answers a
// session message's first request with a call to a tool the message did
// not offer and then holds the next request until the message's time limit
// ends the real OpenCode process. The tool request reaches the event stream
// before the kill, and the message ends policy_blocked; the same message
// whose provider holds the first request ends model_timeout. Explicit
// opt-in, never a paid call: CODEYE_TEST_OPENCODE_BIN is the binary; the
// upstream is in-process on loopback.
func TestLiveLimitEndedMessageIsScreened(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("limit-ended screening check not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	for _, tc := range []struct {
		name, tool, reason string
	}{
		{"tool call, then a held request", "bash", "policy_blocked"},
		{"held first request", "", "model_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asker := &stallingAsker{tool: tc.tool}
			upstream := httptest.NewServer(asker)
			defer upstream.Close()
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`","base_url":"`+upstream.URL+`/v1"}`, 0o600)
			cfg := Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: 2 * time.Minute}
			s, err := cfg.OpenSession(&executor.Executor{}, t.TempDir(), strings.Repeat("0", 64), SessionRoleRecheck, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			reply := s.Send(t.Context(), Message{Text: "질문을 쓰세요.", Timeout: 25 * time.Second})
			if reply.Version != "" && releaseMajor(reply.Version) < serverGeneration {
				t.Skipf("sessions need OpenCode %d.x (%s)", serverGeneration, reply.Version)
			}
			if reply.Reason != tc.reason || reply.Cleanup != executor.CleanupConfirmed || reply.Stopped.PID == 0 {
				t.Fatalf("OpenCode %s: %q cleanup %s stopped %+v after %d requests", reply.Version, reply.Reason, reply.Cleanup, reply.Stopped, asker.requests.Load())
			}
			if tc.tool != "" && asker.requests.Load() < 2 {
				t.Fatalf("OpenCode %s: %d requests, the tool result never came back", reply.Version, asker.requests.Load())
			}
			t.Logf("OpenCode %s, %s: %d requests, %q", reply.Version, tc.name, asker.requests.Load(), reply.Reason)
		})
	}
}

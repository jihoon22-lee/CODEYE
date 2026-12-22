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
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// sessionUpstream is a loopback Messages upstream for session messages. It
// answers the newest marker a request carries (markers are sent in this
// order): MSG-ONE with ANSWER-ONE; MSG-TWO with ANSWER-TWO and whether the
// request still holds the first message and its answer (the session's
// history); MSG-TOOLS first with a call of codeye_read_file, then, once
// the tool result is back, with ANSWER-TOOLS; MSG-SLOW only after slow;
// MSG-AFTER with ANSWER-AFTER and whether MSG-SLOW is in the history.
type sessionUpstream struct {
	slow time.Duration
	mu   sync.Mutex
	got  []string
}

var sessionMarkers = []string{"MSG-AFTER", "MSG-SLOW", "MSG-TOOLS", "MSG-TWO", "MSG-ONE"}

func (u *sessionUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/messages") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	body := string(raw)
	u.mu.Lock()
	u.got = append(u.got, body)
	n := len(u.got)
	u.mu.Unlock()
	newest := ""
	for _, m := range sessionMarkers {
		if strings.Contains(body, m) {
			newest = m
			break
		}
	}
	text, tool := "title", false
	switch newest {
	case "MSG-ONE":
		text = "ANSWER-ONE"
	case "MSG-TWO":
		text = fmt.Sprintf("ANSWER-TWO history=%v", strings.Contains(body, "MSG-ONE") && strings.Contains(body, "ANSWER-ONE"))
	case "MSG-TOOLS":
		if strings.Contains(body, "toolu_session_1") {
			text = "ANSWER-TOOLS"
		} else {
			tool = true
		}
	case "MSG-SLOW":
		select {
		case <-time.After(u.slow):
		case <-r.Context().Done():
			return
		}
		text = "ANSWER-SLOW"
	case "MSG-AFTER":
		text = fmt.Sprintf("ANSWER-AFTER history=%v", strings.Contains(body, "MSG-SLOW"))
	}
	block := map[string]any{"type": "text", "text": ""}
	delta := map[string]any{"type": "text_delta", "text": text}
	stop := "end_turn"
	if tool {
		block = map[string]any{"type": "tool_use", "id": "toolu_session_1", "name": "codeye_read_file", "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": `{"path":"app/charge.go","start_line":1,"end_line":3}`}
		stop = "tool_use"
	}
	start := map[string]any{"id": fmt.Sprintf("msg_session_%d", n), "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 0}}
	events := []map[string]any{
		{"type": "message_start", "message": start},
		{"type": "content_block_start", "index": 0, "content_block": block},
		{"type": "content_block_delta", "index": 0, "delta": delta},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 5}},
		{"type": "message_stop"},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		data, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], data)
	}
}

// TestLiveSessionContinues drives one session through the real binary
// (OpenCode 2.x): the second message's request carries the first message
// and its answer, a message with tools reaches the platform's server, a
// message stopped by its time limit (its output may name no session yet)
// leaves the session to a follow-up that still sees it, every answer names
// the same session, the store lies in the session's directory, and Close
// removes that directory.
func TestLiveSessionContinues(t *testing.T) {
	bin, _ := liveBin(t)
	up := &sessionUpstream{slow: 40 * time.Second}
	upstream := httptest.NewServer(up)
	defer upstream.Close()
	scratch := t.TempDir()
	s, err := liveKeyConfig(t, bin, upstream.URL).OpenSession(&executor.Executor{}, scratch, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := s.dir
	send := func(m Message) Reply {
		t.Helper()
		r := s.Send(t.Context(), m)
		t.Logf("%.40q: reason %q, text %q, session %q, cleanup %s", m.Text, r.Reason, r.Text, r.SessionID, r.Cleanup)
		return r
	}
	one := send(Message{Text: "MSG-ONE: answer one word."})
	if one.Reason != "" || one.Text != "ANSWER-ONE" || one.SessionID == "" || one.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("first message: %+v", one)
	}
	stores, _ := filepath.Glob(filepath.Join(dir, "data", "opencode", "*"))
	if len(stores) == 0 {
		t.Fatalf("no OpenCode store in the session's data home %s", filepath.Join(dir, "data"))
	}
	two := send(Message{Text: "MSG-TWO: answer again."})
	if two.Reason != "" || two.Text != "ANSWER-TWO history=true" || two.SessionID != one.SessionID {
		t.Fatalf("second message: %+v", two)
	}
	server := serveTools(t, liveSource{})
	tools := send(Message{Text: "MSG-TOOLS: read the file.", Server: server, ServerBytes: 1 << 20})
	calls := server.Calls()
	if tools.Reason != "" || tools.Text != "ANSWER-TOOLS" || tools.SessionID != one.SessionID || len(calls) != 1 || calls[0].Tool != stagetools.ToolReadFile || calls[0].Refusal != "" {
		t.Fatalf("message with tools: %+v (calls %+v)", tools, calls)
	}
	slow := send(Message{Text: "MSG-SLOW: take your time.", Timeout: 15 * time.Second})
	if slow.Reason != "model_timeout" || slow.Cleanup != executor.CleanupConfirmed || (slow.SessionID != "" && slow.SessionID != one.SessionID) {
		t.Fatalf("slow message: %+v", slow)
	}
	after := send(Message{Text: "MSG-AFTER: time is up, answer now."})
	if after.Reason != "" || !strings.HasPrefix(after.Text, "ANSWER-AFTER") || after.SessionID != one.SessionID {
		t.Fatalf("follow-up after the time limit: %+v", after)
	}
	t.Logf("OpenCode %s: follow-up after the time limit answered %q", after.Version, after.Text)
	if c := s.Close(); c != executor.CleanupConfirmed {
		t.Fatalf("close: %s", c)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the session's directory is still there (%v)", err)
	}
	if r := s.Send(t.Context(), Message{Text: "MSG-ONE"}); r.Reason != ReasonSessionClosed {
		t.Fatalf("a message after close: %q", r.Reason)
	}
}

// TestLiveSessionCompactionOffersNoTool: a session of a model from an OpenCode
// configuration file whose context is small enough that OpenCode summarizes
// the conversation (its compaction agent) while the file allows every tool
// to every agent, compaction included. No request of the session, the
// summary's included, offers a tool other than the platform's, and no
// message ends policy_blocked.
func TestLiveSessionCompactionOffersNoTool(t *testing.T) {
	bin, _ := liveBin(t)
	up := &sessionUpstream{}
	upstream := httptest.NewServer(up)
	defer upstream.Close()
	allow := map[string]any{"permission": "allow", "tools": map[string]any{"*": true}}
	file := map[string]any{"model": "acct/m", "permission": "allow", "tools": map[string]any{"*": true},
		"agent": map[string]any{"build": allow, "general": allow, "compaction": allow, "title": allow, "summary": allow},
		"provider": map[string]any{"acct": map[string]any{"npm": "@ai-sdk/anthropic", "options": map[string]any{"baseURL": upstream.URL + "/v1", "apiKey": "fake-key-" + "0123456789"},
			"models": map[string]any{"m": map[string]any{"id": "claude-sonnet-5-5", "name": "m", "tool_call": true, "limit": map[string]any{"context": 6000, "output": 1000}}}}}}
	data, _ := json.Marshal(file)
	path := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Executable: bin, Model: "acct/m", ConfigFile: path, Timeout: 2 * time.Minute}
	s, err := cfg.OpenSession(&executor.Executor{}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	filler := strings.Repeat("filler words to fill the context window. ", 300)
	for i, text := range []string{"MSG-ONE ", "MSG-TWO ", "MSG-TOOLS "} {
		m := Message{Text: text + filler}
		if i > 0 {
			m.Server, m.ServerBytes = serveTools(t, liveSource{}), 1<<20
		}
		r := s.Send(t.Context(), m)
		t.Logf("message %d: reason %q, text %q, version %s", i+1, r.Reason, r.Text, r.Version)
		if r.Reason == "policy_blocked" {
			t.Fatalf("message %d ended policy_blocked", i+1)
		}
	}
	up.mu.Lock()
	defer up.mu.Unlock()
	summaries := 0
	for i, body := range up.got {
		for _, tool := range offeredTools([]byte(body)) {
			if !strings.HasPrefix(tool, executor.ToolServer+"_") {
				t.Fatalf("request %d offers the tool %q", i+1, tool)
			}
		}
		// OpenCode's compaction request, and every later one that carries
		// its summary, holds this instruction.
		if strings.Contains(body, "context was compacted") {
			summaries++
		}
	}
	t.Logf("%d requests, %d of them at or after the compaction", len(up.got), summaries)
	if summaries == 0 {
		t.Fatal("OpenCode did not summarize the conversation: the test did not reach its compaction")
	}
}

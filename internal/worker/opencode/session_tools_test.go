package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// mcpCall makes one MCP request to a message's tool endpoint, as OpenCode
// would, and returns the result's text.
func mcpCall(t *testing.T, ep *executor.ToolEndpoint, method string, params any) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out["result"].(map[string]any)
}

// toolEvents is a message's stream that called one platform tool before
// answering.
func toolEvents(session, tool, text string) string {
	use, _ := json.Marshal(map[string]any{"type": "tool_use", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t", "tool": tool}})
	start, _ := json.Marshal(map[string]any{"type": "step_start", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t"}})
	finish, _ := json.Marshal(map[string]any{"type": "step_finish", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t", "reason": "tool-calls"}})
	return string(start) + "\n" + string(use) + "\n" + string(finish) + "\n" + sessionEvents(session, text)
}

// TC-1537: messages that carry a session-profile state serve its tools
// (the submission tool among them) on that state: a finding submitted in
// the first message keeps its ID, the second message's finding continues
// the numbering, and the state's counts span both messages. A message with
// tools but no source is refused before anything runs.
func TestSessionMessagesShareTheToolState(t *testing.T) {
	cfg := keyConfig(t)
	s, err := cfg.OpenSession(nil, t.TempDir(), strings.Repeat("0", 64), "session", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	state, err := explore.NewSession(explore.Profile{OfferSubmit: true})
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	n := 0
	var answers []string
	s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		n++
		if spec.OpenCodeTools == nil {
			t.Fatal("no tools for a message with a session state")
		}
		var names []string
		for _, tool := range mcpCall(t, spec.OpenCodeTools, "tools/list", nil)["tools"].([]any) {
			names = append(names, tool.(map[string]any)["name"].(string))
		}
		if !slices.Contains(names, explore.ToolSubmit) {
			t.Fatalf("tools %v", names)
		}
		res := mcpCall(t, spec.OpenCodeTools, "tools/call", map[string]any{"name": "codeye_submit_finding", "arguments": map[string]any{
			"title": "Refund twice", "claim": "a retried refund is paid twice when the first reply is lost", "reason": "no idempotency key",
			"category": "correctness", "severity": "high",
			"locations": []any{map[string]any{"path": "app/refund.go", "start_line": n, "end_line": n + 1}}}})
		answers = append(answers, res["content"].([]any)[0].(map[string]any)["text"].(string))
		return successful(toolEvents("ses_1", "codeye_submit_finding", "done"))
	})
	for _, text := range []string{"review", "follow-up"} {
		if r := s.Send(t.Context(), Message{Text: text, Explore: liveSource{}, Tools: state}); r.Reason != "" || r.Text != "done" || r.Exploration == nil {
			t.Fatalf("%s: %+v", text, r)
		}
	}
	if !reflect.DeepEqual(answers, []string{"accepted: F1", "accepted: F2"}) {
		t.Fatalf("answers %q", answers)
	}
	if sum := state.Summary(); sum.Counts.Messages != 2 || sum.Counts.Findings != 2 || len(state.Findings()) != 2 {
		t.Fatalf("summary %+v", sum.Counts)
	}
	if r := s.Send(t.Context(), Message{Text: "x", Tools: state}); r.Reason != "invalid_review_input" || n != 2 {
		t.Fatalf("tools without a source: %+v", r)
	}
}

// TC-1526: a first message whose tool server could not start ran no model
// process, so the session stays open and the next message starts it; a
// message sent without tools whose output uses a platform tool is
// policy_blocked, as a request without tools is.
func TestSessionMessageWithoutAStartedModelOrTools(t *testing.T) {
	cfg := keyConfig(t)
	s, err := cfg.OpenSession(nil, t.TempDir(), strings.Repeat("0", 64), "session", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var runs [][]string
	stream := sessionEvents("ses_1", "first")
	s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		runs = append(runs, spec.Args)
		return successful(stream)
	})
	closed, err := explore.NewSession(explore.Profile{OfferSubmit: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	if r := s.Send(t.Context(), Message{Text: "x", Explore: liveSource{}, Tools: closed}); r.Reason != ReasonExplorationUnavailable || len(runs) != 0 {
		t.Fatalf("tool server not started: %+v, runs %v", r, runs)
	}
	if r := s.Send(t.Context(), Message{Text: "y"}); r.Reason != "" || r.Text != "first" || s.ID() != "ses_1" || !slices.Contains(runs[0], "--title") {
		t.Fatalf("the session did not stay open: %+v", r)
	}
	stream = toolEvents("ses_1", "codeye_read_source", "after a tool")
	if r := s.Send(t.Context(), Message{Text: "z"}); r.Reason != "policy_blocked" || r.Text != "" {
		t.Fatalf("a tool in a message without tools: %+v", r)
	}
}

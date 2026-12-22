package opencode

import (
	"encoding/json"
	"testing"
)

// toolEvents is a message's stream that called one platform tool before
// answering.
func toolEvents(session, tool, text string) string {
	use, _ := json.Marshal(map[string]any{"type": "tool_use", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t", "tool": tool}})
	start, _ := json.Marshal(map[string]any{"type": "step_start", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t"}})
	finish, _ := json.Marshal(map[string]any{"type": "step_finish", "sessionID": session, "part": map[string]any{"sessionID": session, "messageID": "msg_t", "reason": "tool-calls"}})
	return string(start) + "\n" + string(use) + "\n" + string(finish) + "\n" + sessionEvents(session, text)
}

// TC-1526: a message sent without tools whose output uses a platform tool is
// policy_blocked and brings no text.
func TestSessionMessageWithoutTools(t *testing.T) {
	s := stepSession(t, keyConfig(t), t.TempDir(), endedRunner(exited(0), []string{toolEvents("ses_1", "codeye_read_file", "after a tool")}))
	if r := s.Send(t.Context(), Message{Text: "z"}); r.Reason != "policy_blocked" || r.Text != "" {
		t.Fatalf("a tool in a message without tools: %+v", r)
	}
}

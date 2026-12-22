package opencode

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// toolLines is one step that called a platform tool.
func toolLines(input int) string {
	return sessionLine("step_start", nil) + sessionLine("tool_use", map[string]any{"tool": "codeye_list_files"}) +
		sessionLine("step_finish", map[string]any{"reason": "tool-calls", "tokens": map[string]any{"input": input, "output": 1,
			"cache": map[string]int{"read": 10 * input, "write": 2}}})
}

// A message that was cancelled, failed or ended without an answer keeps
// the steps its output started and the tokens of those it finished.
func TestCutMessageKeepsItsStepsAndUsage(t *testing.T) {
	want := Usage{Input: 12, Output: 2}
	want.Cache.Read, want.Cache.Write = 120, 4
	stream := []byte(toolLines(5) + toolLines(7))
	cancelled := executor.Result{Status: executor.StatusCancelled, Cleanup: executor.CleanupConfirmed}
	for name, result := range map[string]executor.Result{"cancelled": cancelled, "failed": exited(1), "without an answer": exited(0)} {
		reply := stepSession(t, keyConfig(t), t.TempDir(), endedRunner(result, []string{string(stream)})).
			Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1})
		if reply.Reason == "" || reply.Steps != 2 || reply.Usage == nil || *reply.Usage != want || !reply.StepDone {
			t.Fatalf("%s: %+v usage %+v", name, reply, reply.Usage)
		}
	}
	for name, raw := range map[string]string{"no output": "", "not events": "not json\n"} {
		if n, u := stepsSeen([]byte(raw)); n != 0 || u != nil {
			t.Fatalf("%s: %d steps, usage %+v", name, n, u)
		}
	}
}

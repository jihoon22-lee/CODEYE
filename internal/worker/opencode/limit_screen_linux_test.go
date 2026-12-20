//go:build linux

package opencode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// TC-1634: an exploring call the tool budget cut (past its grace) ends
// policy_blocked when its stream requested bash, and with the budget's own
// reason when it did not.
func TestBudgetCutCallIsScreened(t *testing.T) {
	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: dir + "/opencode", Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true,
		ExploreBudget: explore.Budget{ToolCalls: 1, Grace: 1}}
	for _, tc := range []struct {
		name   string
		stdout string
		reason string
	}{
		{"platform tools only", stepEvents(toolStep("codeye_read_source", 5)), ReasonExplorationBudget},
		{"bash among them", stepEvents(toolStep("codeye_read_source", 5), toolStep("bash", 5)), "policy_blocked"},
	} {
		run := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
			if len(s.Args) == 1 {
				return successful(Version + "\n")
			}
			for range 4 {
				if toolCall(s.OpenCodeTools, "codeye_read_source", map[string]any{"path": "a.go", "start_line": 1, "end_line": 1}) != nil {
					break
				}
			}
			<-ctx.Done()
			return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: stopped,
				Stdout: executor.Stream{Data: []byte(tc.stdout)}}
		})
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
		if reply := cfg.Review(t.Context(), run, q); reply.Reason != tc.reason || reply.Provider != nil || reply.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
	}
}

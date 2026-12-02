package review

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// fencedCaller sends each scripted answer through the real OpenCode client
// as the event stream of a model that wraps its JSON reply in one code fence.
type fencedCaller struct{ inner *scriptedCaller }

func (fencedCaller) Exploration(string, string) (bool, explore.Budget) {
	return false, explore.Budget{}
}

type streamRunner func(executor.Spec) executor.Result

func (f streamRunner) Run(_ context.Context, s executor.Spec) executor.Result { return f(s) }

func exited(stdout string) executor.Result {
	code := 0
	return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stdout)}}
}

func (f fencedCaller) Review(ctx context.Context, _ executor.Runner, q opencode.Request) opencode.Reply {
	cfg := opencode.Config{Executable: filepath.Join(q.Scratch, "approved-cli"), Model: "opencode/fixture", Timeout: time.Minute}
	return cfg.Review(ctx, streamRunner(func(s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return exited(opencode.Version + "\n")
		}
		proof, err := os.ReadFile(s.Args[len(s.Args)-1])
		if err != nil {
			return executor.Result{}
		}
		answer := f.inner.Review(ctx, nil, q)
		text := "```json\n{\"workspace_proof\":\"" + strings.TrimSpace(string(proof)) + "\",\"result\":" + string(answer.Output) + "}\n```"
		var lines strings.Builder
		for _, kind := range []string{"step_start", "text", "step_finish"} {
			part := map[string]any{"type": kind, "sessionID": "session", "messageID": "msg"}
			switch kind {
			case "text":
				part["text"] = text
			case "step_finish":
				part["reason"], part["tokens"] = "stop", map[string]int{"input": 10, "output": 5}
			}
			line, _ := json.Marshal(map[string]any{"type": kind, "sessionID": "session", "part": part})
			lines.Write(line)
			lines.WriteByte('\n')
		}
		return exited(lines.String())
	}), q)
}

// An accepted answer wrapped in one code fence is read as written: the role
// makes one call, and the record has no rejected call and no output error.
func TestFencedReplyUsesNoRepairCall(t *testing.T) {
	j := modulesJob(t, nil)
	inner := &scriptedCaller{script: validScript(t)}
	_, res := runRole(t, j, vetStub{}, fencedCaller{inner}, "1.27.4")
	if r := res["review.environment"]; r.Status != domain.TaskSucceeded || inner.calls("environment") != 1 {
		t.Fatalf("environment %+v calls=%d", r, inner.calls("environment"))
	}
	rec := readRecord(t, j, "environment")
	if len(rec.Calls) != 1 || rec.Calls[0].Outcome != callAccepted || len(rec.Calls[0].OutputErrors) != 0 {
		t.Fatalf("calls %+v", rec.Calls)
	}
}

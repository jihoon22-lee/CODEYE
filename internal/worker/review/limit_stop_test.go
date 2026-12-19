package review

import (
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// stoppedReply is a message whose process the call ended at a limit
// (reason: the step limit or the time limit), with its identity.
func stoppedReply(reason string, pid int) opencode.Reply {
	return opencode.Reply{Reason: reason, Cleanup: executor.CleanupConfirmed, Stopped: executor.ProcessIdentity{PID: pid, StartTime: 1}}
}

func pids(ids []executor.ProcessIdentity) []int {
	var out []int
	for _, id := range ids {
		out = append(out, id.PID)
	}
	return out
}

// TC-1609: a session or recheck task that succeeds names, in its result,
// every process its messages' calls ended at a limit (A195): the session
// whose first message the step limit cut, whose restart and follow-up the
// time limit cut, and that submitted a finding ends time_limit and names
// all three; a session completed after a restart names the cut first
// message; a recheck whose answers the step limit cut names it. A task that
// fails names none, so the worker refuses its ended processes as before.
func TestLimitStoppedMessagesNamedOnSuccess(t *testing.T) {
	submitsThenCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return stoppedReply(opencode.ReasonStepTimeout, 101)
	}
	timedOut := func(pid int) sessionStep {
		return func(func(string, any) string, opencode.Message) opencode.Reply {
			return stoppedReply("model_timeout", pid)
		}
	}
	readsThenCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return stoppedReply(opencode.ReasonStepTimeout, 201)
	}
	done := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 21, "end_line": 30})
		return answered("끝")
	}
	cutSilent := func(func(string, any) string, opencode.Message) opencode.Reply {
		return stoppedReply(opencode.ReasonStepTimeout, 301)
	}
	for _, tc := range []struct {
		name    string
		script  [][]sessionStep
		outcome string
		status  domain.TaskStatus
		stopped []int
	}{
		{"time limit after restart", [][]sessionStep{{submitsThenCut}, {timedOut(102), timedOut(103)}}, record.SessionTimeLimit, domain.TaskSucceeded, []int{101, 102, 103}},
		{"completed after restart", [][]sessionStep{{readsThenCut}, {done}}, record.SessionCompleted, domain.TaskSucceeded, []int{201}},
		{"failed, nothing read", [][]sessionStep{{cutSilent}, {cutSilent}, {cutSilent, timedOut(302)}}, record.SessionFailed, domain.TaskFailed, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			c := &sessionCaller{t: t, choice: directChoice, script: tc.script}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			r := s.sessionTask("d01")
			rec := readSession(t, j, "d01")
			if rec.Session.Outcome != tc.outcome || r.Status != tc.status || !slices.Equal(pids(r.StoppedAtLimit), tc.stopped) {
				t.Fatalf("outcome %s task %s %s stopped %v", rec.Session.Outcome, r.Status, r.Reason, pids(r.StoppedAtLimit))
			}
			if tc.outcome == record.SessionTimeLimit && !slices.Contains(r.Limitations, limSessionTimeLimit) {
				t.Fatalf("limitations %v", r.Limitations)
			}
		})
	}

	// Through the handler's entry point, as the worker calls it: the names
	// reach the task result the worker checks.
	t.Run("handler entry", func(t *testing.T) {
		j := modulesJob(t, nil)
		c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{submitsThenCut}, {timedOut(102), timedOut(103)}}}
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		r := h.Run(t.Context(), j, analysis.TaskSpec{Key: record.TaskSessionPrefix + "d01"}, nil)
		if r.Status != domain.TaskSucceeded || !slices.Equal(pids(r.StoppedAtLimit), []int{101, 102, 103}) {
			t.Fatalf("task %s %s stopped %v", r.Status, r.Reason, pids(r.StoppedAtLimit))
		}
	})

	answersCut := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 16})
		return stoppedReply(opencode.ReasonStepTimeout, 401)
	}
	held := func(func(string, any) string, opencode.Message) opencode.Reply { return stepHeldReply() }
	questionCut := func(func(string, any) string, opencode.Message) opencode.Reply {
		return stoppedReply(opencode.ReasonStepTimeout, 501)
	}
	runOf := [][]sessionStep{{askQuestions}, {readsGateway, concludes(stands)}}
	for _, tc := range []struct {
		name    string
		rest    [][]sessionStep
		status  domain.TaskStatus
		stopped []int
	}{
		{"answers cut", slices.Concat([][]sessionStep{{askQuestions}, {answersCut, concludes(stands)}}, runOf), domain.TaskSucceeded, []int{401}},
		{"question cut, then held", [][]sessionStep{{questionCut}, {held}}, domain.TaskFailed, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, j, run := recheckSetup(t, [][]sessionStep{oneSession("Forward retries once too often", "medium")}, tc.rest)
			r := run("r001")
			if r.Status != tc.status || !slices.Equal(pids(r.StoppedAtLimit), tc.stopped) {
				t.Fatalf("task %s %s stopped %v recheck %+v", r.Status, r.Reason, pids(r.StoppedAtLimit), readRecheck(t, j, "r001").Recheck)
			}
		})
	}
}

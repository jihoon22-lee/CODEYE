package run

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1608: the worker's success rule. Every recorded execution must have
// exited with an exit code, uncertain cleanup and incomplete or truncated
// stdout refuse it; the only other execution accepted is one the handler
// named in StoppedAtLimit that ended cancelled or timed out with confirmed
// cleanup and complete stdout.
func TestExecutionsSupportSuccessRule(t *testing.T) {
	code := 0
	named := executor.ProcessIdentity{PID: 4242, StartTime: 7}
	other := executor.ProcessIdentity{PID: 4243, StartTime: 7}
	exited := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Process: other}
	stopped := func(mod func(*executor.Result)) executor.Result {
		r := executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: named}
		if mod != nil {
			mod(&r)
		}
		return r
	}
	for _, tc := range []struct {
		name     string
		recorded []executor.Result
		named    []executor.ProcessIdentity
		want     bool
	}{
		{"exited only", []executor.Result{exited}, nil, true},
		{"none recorded", nil, nil, true},
		{"step limit cut named", []executor.Result{exited, stopped(nil)}, []executor.ProcessIdentity{named}, true},
		{"call deadline named", []executor.Result{stopped(func(r *executor.Result) { r.Reason = "context_deadline" })}, []executor.ProcessIdentity{named}, true},
		{"process timer named", []executor.Result{stopped(func(r *executor.Result) { r.Status, r.Reason = executor.StatusTimedOut, "wall_clock_timeout" })}, []executor.ProcessIdentity{named}, true},
		{"cut not named", []executor.Result{exited, stopped(nil)}, nil, false},
		{"another process named", []executor.Result{stopped(nil)}, []executor.ProcessIdentity{other}, false},
		{"same pid other start", []executor.Result{stopped(nil)}, []executor.ProcessIdentity{{PID: named.PID, StartTime: 8}}, false},
		{"zero identity", []executor.Result{stopped(func(r *executor.Result) { r.Process = executor.ProcessIdentity{} })}, []executor.ProcessIdentity{{}}, false},
		{"named cleanup uncertain", []executor.Result{stopped(func(r *executor.Result) { r.Cleanup = executor.CleanupUncertain })}, []executor.ProcessIdentity{named}, false},
		{"named stdout truncated", []executor.Result{stopped(func(r *executor.Result) { r.Stdout.Truncated = true })}, []executor.ProcessIdentity{named}, false},
		{"named stdout incomplete", []executor.Result{stopped(func(r *executor.Result) { r.Stdout.Incomplete = true })}, []executor.ProcessIdentity{named}, false},
		{"named start failed", []executor.Result{stopped(func(r *executor.Result) { r.Status = executor.StatusStartFailed })}, []executor.ProcessIdentity{named}, false},
		{"named rejected", []executor.Result{stopped(func(r *executor.Result) { r.Status, r.Cleanup = executor.StatusRejected, executor.CleanupNotStarted })}, []executor.ProcessIdentity{named}, false},
		{"exited without code", []executor.Result{{Status: executor.StatusExited, Cleanup: executor.CleanupConfirmed, Process: named}}, []executor.ProcessIdentity{named}, false},
		{"exited uncertain", []executor.Result{{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupUncertain}}, nil, false},
		{"exited truncated", []executor.Result{{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Truncated: true}}}, nil, false},
	} {
		if got := executionsSupportSuccess(tc.recorded, tc.named); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

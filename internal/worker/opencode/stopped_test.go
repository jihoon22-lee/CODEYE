package opencode

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// TC-1609: a session-role call names its model process as stopped
// (Reply.Stopped) only when the call itself ended it at a limit it applies
// (its own deadline or process timer, the step limit, the tool budget, the
// failing-provider watch) and its cleanup was confirmed; the caller's
// cancellation, an uncertain cleanup and a process that exited are not.
func TestStoppedAtLimit(t *testing.T) {
	cut := executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: executor.ProcessIdentity{PID: 7, StartTime: 1}}
	stoppedBy := func(cause error) context.Context {
		ctx, stop := context.WithCancelCause(context.Background())
		stop(cause)
		return ctx
	}
	deadline, cancel := context.WithTimeoutCause(context.Background(), time.Nanosecond, errReviewDeadline)
	defer cancel()
	<-deadline.Done()
	parent, cancelParent := context.WithCancel(context.Background())
	cancelParent()
	own, stop := context.WithCancelCause(parent)
	defer stop(nil)
	uncertain := cut
	uncertain.Cleanup = executor.CleanupUncertain
	code := 0
	exited := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Process: cut.Process}
	timedOut := cut
	timedOut.Status, timedOut.Reason = executor.StatusTimedOut, "wall_clock_timeout"
	noPID := cut
	noPID.Process = executor.ProcessIdentity{}
	for _, tc := range []struct {
		name string
		ctx  context.Context
		run  executor.Result
		want bool
	}{
		{"step limit", stoppedBy(errStepLimit), cut, true},
		{"tool budget", stoppedBy(explore.ErrBudgetExceeded), cut, true},
		{"provider watch", stoppedBy(errProviderFailing), cut, true},
		{"own deadline", deadline, cut, true},
		{"process timer", context.Background(), timedOut, true},
		{"caller cancelled", own, cut, false},
		{"source read failed", stoppedBy(explore.ErrSourceFailed), cut, false},
		{"uncertain cleanup", stoppedBy(errStepLimit), uncertain, false},
		{"exited", stoppedBy(errStepLimit), exited, false},
		{"no process", stoppedBy(errStepLimit), noPID, false},
	} {
		if got := stoppedAtLimit(tc.ctx, tc.run); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TC-1609: a session message the step limit cut names its model process in
// Reply.Stopped; one the caller cancelled names none.
func TestSessionReplyNamesStoppedProcess(t *testing.T) {
	cfg := keyConfig(t)
	cfg.stepLimit = 50 * time.Millisecond
	proc := executor.ProcessIdentity{PID: 9, StartTime: 3}
	runner := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		<-ctx.Done()
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: proc}
	})
	got := stepSession(t, cfg, t.TempDir(), SessionRoleReview, runner).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
	if got.Reason != ReasonStepTimeout || got.Stopped != proc {
		t.Fatalf("step cut %+v", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cfg.stepLimit = time.Minute
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	got = stepSession(t, cfg, t.TempDir(), SessionRoleReview, runner).Send(ctx, Message{Text: "검토", Timeout: 30 * time.Second})
	if got.Reason != "cancelled" || got.Stopped != (executor.ProcessIdentity{}) {
		t.Fatalf("caller cancelled %+v", got)
	}
}

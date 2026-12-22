//go:build linux

package run

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// limitHandler runs one process that exits, then one its own call ends at a
// short limit (the call's context deadline, as a model call's time limit
// does), and claims success. With account set it names the ended process in
// StoppedAtLimit, as the review handler does for a session that ends
// time_limit (A195).
type limitHandler struct {
	account bool
	// script replaces the limited process's script ("sleep 300": the limit
	// ends it).
	script string
}

func (h *limitHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:deep-review"}
}

func (h *limitHandler) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return []analysis.TaskSpec{{Key: "t.one", Required: true}}, nil
}

func (h *limitHandler) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, r executor.Runner) analysis.TaskResult {
	spec := func(script string) executor.Spec {
		return executor.Spec{Executable: "/bin/sh", Args: []string{"-c", script}, WorkspaceRoot: job.Snapshot.WorkspaceDir, Dir: job.Snapshot.WorkspaceDir,
			Env: map[string]string{"PATH": "/usr/bin:/bin"}, Timeout: time.Minute}
	}
	first := r.Run(ctx, spec("echo ok"))
	script := h.script
	if script == "" {
		script = "sleep 300"
	}
	limited, cancel := context.WithTimeout(ctx, 2*time.Second)
	cut := r.Run(limited, spec(script))
	cancel()
	out := analysis.TaskResult{Status: domain.TaskSucceeded, Limitations: []string{"session_time_limit"}}
	for i, res := range []executor.Result{first, cut} {
		if ex, err := analysis.WriteExecution(filepath.Join(job.Scratch, task.Key+string(rune('a'+i))), "sh", res); err == nil {
			out.Executions = append(out.Executions, ex)
		}
	}
	if h.account {
		out.StoppedAtLimit = []executor.ProcessIdentity{cut.Process}
	}
	return out
}

// runLimitJob runs h through the worker with runner (nil: the executor) on
// a job from a controller that reads the stopped_at_limit mark (limitStops)
// or not, and returns the completion and the decoded result manifest.
func runLimitJob(t *testing.T, h analysis.Handler, runner executor.Runner, limitStops bool) (*workerproto.Complete, analysis.ResultManifest) {
	t.Helper()
	return runJobWith(t, h, runner, func(job *workerproto.Job) { job.LimitStops = limitStops })
}

// runJobWith runs h through the worker with runner (nil: the executor) on a
// local job that edit changes, and returns the completion and the decoded
// result manifest.
func runJobWith(t *testing.T, h analysis.Handler, runner executor.Runner, edit func(*workerproto.Job)) (*workerproto.Complete, analysis.ResultManifest) {
	t.Helper()
	c, m, _ := runJobSeen(t, h, runner, edit)
	if len(m.Tasks) != 1 {
		t.Fatalf("%d tasks in the manifest", len(m.Tasks))
	}
	return c, m
}

// runJobSeen is runJobWith with the agent that saw the worker's messages.
func runJobSeen(t *testing.T, h analysis.Handler, runner executor.Runner, edit func(*workerproto.Job)) (*workerproto.Complete, analysis.ResultManifest, *fakeAgent) {
	t.Helper()
	e := newEnv(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		code := Main(context.Background(), Config{In: inR, Out: outW, Runner: runner,
			Handlers: func(context.Context, *workerproto.Hello, executor.Runner) ([]analysis.Handler, []string, error) {
				return []analysis.Handler{h}, nil, nil
			}})
		outW.Close()
		done <- code
	}()
	defer func() {
		inW.Close()
		<-done
	}()
	fa := &fakeAgent{t: t, started: make(chan *workerproto.ProcessStarted, 8), complete: make(chan *workerproto.Complete, 1), ready: make(chan *workerproto.Ready, 1),
		artifacts: map[string][]byte{}, roles: map[string]string{}, media: map[string]string{}, serverIDs: map[string]string{}}
	fa.conn = workerproto.NewConn(outR, inW)
	fa.conn.Start()
	go fa.loop()
	fa.hello(e)
	job := localJob(e)
	edit(job)
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	c := waitComplete(t, fa)
	if c.ResultManifestClientArtifact == nil {
		t.Fatalf("complete %+v", c)
	}
	fa.mu.Lock()
	raw := fa.artifacts[*c.ResultManifestClientArtifact]
	fa.mu.Unlock()
	var m analysis.ResultManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("manifest invalid: %v\n%s", err, raw)
	}
	return c, m, fa
}

// TC-1605: a task whose handler names, in StoppedAtLimit, the process its
// own call ended at a limit stays succeeded at the worker: the real process
// was ended by the call's deadline (cancelled, cleanup confirmed), the
// manifest lists it with stopped_at_limit, keeps the task's limitation and
// validates. Without the handler naming it the same run fails with
// handler_error (TC-1606).
func TestLimitStoppedProcessKeepsTaskSucceeded(t *testing.T) {
	c, m := runLimitJob(t, &limitHandler{account: true}, nil, true)
	task := m.Tasks[0]
	if c.Outcome != "succeeded" || task.Status != domain.TaskSucceeded || task.Reason != nil || len(task.Executions) != 2 {
		t.Fatalf("complete %+v task %+v", c, task)
	}
	ok, cut := task.Executions[0], task.Executions[1]
	if ok.Status != executor.StatusExited || ok.StoppedAtLimit {
		t.Fatalf("exited execution %+v", ok)
	}
	if cut.Status != executor.StatusCancelled || cut.Reason != "context_deadline" || cut.Cleanup != executor.CleanupConfirmed || !cut.StoppedAtLimit {
		t.Fatalf("limited execution %+v", cut)
	}
	if len(task.Limitations) != 1 || task.Limitations[0] != "session_time_limit" {
		t.Fatalf("limitations %v", task.Limitations)
	}
}

// TC-1606: the same run fails with handler_error when the handler does not
// name the ended process, when it names a process that ended some other way
// (killed by a signal, not by the call's limit), and when the job comes from
// a controller that does not read the mark (no limit_stops); no execution
// is marked stopped_at_limit.
func TestUnaccountedStopFailsTask(t *testing.T) {
	for _, tc := range []struct {
		name       string
		h          *limitHandler
		limitStops bool
	}{
		{"not named", &limitHandler{account: false}, true},
		{"ended otherwise", &limitHandler{account: true, script: "kill -9 $$"}, true},
		{"older controller", &limitHandler{account: true}, false},
	} {
		name, h := tc.name, tc.h
		t.Run(name, func(t *testing.T) {
			c, m := runLimitJob(t, h, nil, tc.limitStops)
			task := m.Tasks[0]
			if c.Outcome != "failed" || task.Status != domain.TaskFailed || task.Reason == nil || *task.Reason != "handler_error" {
				t.Fatalf("complete %+v task %+v", c, task)
			}
			for _, ex := range task.Executions {
				if ex.StoppedAtLimit {
					t.Fatalf("execution marked %+v", ex)
				}
			}
		})
	}
}

// TC-1607: a named process whose cleanup was not confirmed never lets the
// task succeed: the worker refuses the success and the attempt ends
// uncertain. (The runner reports every process of the task uncertain; the
// rule's unit test, TC-1608, holds the named process alone uncertain.)
func TestLimitStoppedProcessWithUncertainCleanupFails(t *testing.T) {
	c, m := runLimitJob(t, &limitHandler{account: true}, uncertainRunner{note: "escaped_descendant_alive"}, true)
	task := m.Tasks[0]
	if c.CleanupState != "uncertain" || task.Status == domain.TaskSucceeded {
		t.Fatalf("complete %+v task %+v", c, task)
	}
	for _, ex := range task.Executions {
		if ex.StoppedAtLimit {
			t.Fatalf("execution marked %+v", ex)
		}
	}
}

// capStopsHandler keeps whether its job said the controller reads cap stops.
type capStopsHandler struct{ reads *bool }

func (h capStopsHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:deep-review"}
}

func (h capStopsHandler) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return []analysis.TaskSpec{{Key: "t.one", Required: true}}, nil
}

func (h capStopsHandler) Run(_ context.Context, job analysis.Job, _ analysis.TaskSpec, _ executor.Runner) analysis.TaskResult {
	*h.reads = job.SessionCapStops
	return analysis.TaskResult{Status: domain.TaskSucceeded}
}

// TC-1616: the controller's session_cap_stops sign reaches the handler's
// job as it came (A196).
func TestSessionCapStopsReachTheHandler(t *testing.T) {
	for _, want := range []bool{true, false} {
		var got bool
		c, _ := runJobWith(t, capStopsHandler{reads: &got}, nil, func(job *workerproto.Job) { job.SessionCapStops = want })
		if c.Outcome != "succeeded" || got != want {
			t.Fatalf("session_cap_stops %v: outcome %s, handler saw %v", want, c.Outcome, got)
		}
	}
}

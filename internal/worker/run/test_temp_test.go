//go:build linux

package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// tempHandler asks for the short test temp root and for another parent and
// records the TMPDIR each command saw.
type tempHandler struct {
	root, other string
	seen        []string
}

func (h *tempHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "temp", Version: "1", Capability: "analysis:deep-review"}
}
func (h *tempHandler) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return []analysis.TaskSpec{{Key: "t.temp", Required: true}}, nil
}
func (h *tempHandler) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, r executor.Runner) analysis.TaskResult {
	out := analysis.TaskResult{Status: domain.TaskSucceeded}
	// What an earlier command of the attempt could have left behind.
	if err := os.Mkdir(filepath.Join(h.root, "r-left"), 0o700); err != nil {
		return analysis.TaskResult{Status: domain.TaskFailed, Reason: "handler_error"}
	}
	for i, parent := range []string{h.root, h.other} {
		res := r.Run(ctx, executor.Spec{Executable: "/bin/sh", Args: []string{"-c", `printf %s "$TMPDIR"`}, WorkspaceRoot: job.Snapshot.WorkspaceDir,
			Dir: job.Snapshot.WorkspaceDir, Env: map[string]string{"PATH": "/usr/bin:/bin"}, Timeout: time.Minute, TempParent: parent, TempPrefix: "r"})
		ex, err := analysis.WriteExecution(filepath.Join(job.Scratch, task.Key), "sh"+string(rune('0'+i)), res)
		if err != nil || res.ExitCode == nil || *res.ExitCode != 0 {
			return analysis.TaskResult{Status: domain.TaskFailed, Reason: "handler_error"}
		}
		h.seen = append(h.seen, string(res.Stdout.Data))
		out.Executions = append(out.Executions, ex)
	}
	return out
}

// TC-1493 (worker side): the worker keeps the short test temp root of its
// hello as a command's temp parent, gives every other parent the attempt's
// own temp, and empties the root when the attempt's cleanup is confirmed.
func TestWorkerKeepsOnlyTheShortTestTempRoot(t *testing.T) {
	e := newEnv(t)
	h := &tempHandler{root: filepath.Join(e.state, "t", "abcd"), other: t.TempDir()}
	if err := os.MkdirAll(h.root, 0o700); err != nil {
		t.Fatal(err)
	}
	fa, in, done, _ := startWorker(t, h)
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, TestTempRoot: h.root}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fa.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no ready")
	}
	job := localJob(e)
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" || c.CleanupState != "confirmed" {
		t.Fatalf("complete %+v", c)
	}
	if len(h.seen) != 2 {
		t.Fatalf("seen %v", h.seen)
	}
	if want := h.root + string(filepath.Separator) + "r"; !strings.HasPrefix(h.seen[0], want) || filepath.Base(h.seen[0]) != "tmp" {
		t.Fatalf("short root temp %q", h.seen[0])
	}
	if want := filepath.Join(e.scratch, job.Attempt.ID, "tmp") + string(filepath.Separator); !strings.HasPrefix(h.seen[1], want) {
		t.Fatalf("other parent was kept: %q", h.seen[1])
	}
	entries, err := os.ReadDir(h.root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("short root not emptied: %v, %v", entries, err)
	}
	in.Close()
	<-done
}

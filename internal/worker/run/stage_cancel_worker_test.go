//go:build linux

package run

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// stagedHandler finishes its first task and then runs one that waits for the
// cancel, for the profile whose stages leave a result each.
type stagedHandler struct{ testHandler }

func (h *stagedHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:stages"}
}

func (h *stagedHandler) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return []analysis.TaskSpec{{Key: "t.first", Required: true}, {Key: "t.waits", Required: true}, {Key: "t.never", Required: true}}, nil
}

func (h *stagedHandler) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, r executor.Runner) analysis.TaskResult {
	one := testHandler{script: "echo done"}
	if task.Key != "t.first" {
		one.script = "sleep 300"
	}
	return one.Run(ctx, job, task, r)
}

// TC-1716: a cancelled analysis by stages keeps what its finished tasks
// left: the completion is cancelled and names a manifest that lists the
// finished task with its artifacts and the others as cancelled.
func TestCancelledStagesKeepTheFinishedTasks(t *testing.T) {
	e := newEnv(t)
	fa, in, done, _ := startWorker(t, &stagedHandler{})
	defer in.Close()
	fa.hello(e)
	job := localJob(e)
	job.Profile = domain.ProfileStages
	fa.conn.Send(job)
	for range 2 {
		select {
		case <-fa.started:
		case <-time.After(15 * time.Second):
			t.Fatal("process not started")
		}
	}
	fa.conn.Send(&workerproto.Cancel{Reason: workerproto.CancelRunRequested})
	c := waitComplete(t, fa)
	if c.Outcome != "cancelled" || c.CleanupState != "confirmed" || c.Reason == nil || *c.Reason != "cancelled" || c.ResultManifestClientArtifact == nil {
		t.Fatalf("complete %+v", c)
	}
	var m analysis.ResultManifest
	fa.mu.Lock()
	raw := fa.artifacts[*c.ResultManifestClientArtifact]
	fa.mu.Unlock()
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("manifest: %v\n%s", err, raw)
	}
	if len(m.Tasks) != 3 {
		t.Fatalf("manifest %s", raw)
	}
	first, waits, never := m.Tasks[0], m.Tasks[1], m.Tasks[2]
	if first.Status != domain.TaskSucceeded || len(first.Executions) != 1 || first.Executions[0].StdoutArtifactID == nil {
		t.Errorf("finished task %+v", first)
	}
	if waits.Status != domain.TaskCancelled || waits.Reason == nil || *waits.Reason != "cancelled" {
		t.Errorf("cancelled task %+v", waits)
	}
	if never.Status != domain.TaskCancelled || len(never.Executions) != 0 {
		t.Errorf("task that did not start %+v", never)
	}
	in.Close()
	<-done
}

func TestProjectNameIsTheSourcesOwn(t *testing.T) {
	for _, c := range []struct {
		source workerproto.JobSource
		want   string
	}{
		{workerproto.JobSource{Kind: "git", RepositoryURL: "https://git.example.com/team/shop.git"}, "shop"},
		{workerproto.JobSource{Kind: "git", RepositoryURL: "https://git.example.com/team/shop/"}, "shop"},
		{workerproto.JobSource{Kind: "git", RepositoryURL: "git@git.example.com:shop.git"}, "shop"},
		{workerproto.JobSource{Kind: "local", ApprovedRoot: "/srv/code", RelativePath: "shop"}, "shop"},
		{workerproto.JobSource{Kind: "local", ApprovedRoot: "/srv/shop", RelativePath: "."}, "shop"},
		{workerproto.JobSource{Kind: "local", ApprovedRoot: "/", RelativePath: "."}, ""},
		{workerproto.JobSource{Kind: "git"}, ""},
	} {
		if got := projectName(c.source); got != c.want {
			t.Errorf("projectName(%+v) = %q, want %q", c.source, got, c.want)
		}
	}
}

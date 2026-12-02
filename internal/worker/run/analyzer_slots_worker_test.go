//go:build linux

package run

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// slotTask is one task of slotHandler: a shell script run with a timeout,
// or no process at all (unsupported).
type slotTask struct {
	spec    analysis.TaskSpec
	script  string // "" starts nothing
	timeout time.Duration
	// write names a workspace file the task creates (a task that is not
	// read-only).
	write string
}

// slotHandler runs its tasks through the worker's runner and records which
// tasks were running at once, the weight in flight and the end order.
type slotHandler struct {
	tasks []slotTask

	mu       sync.Mutex
	running  map[string]int
	weight   int
	maxW     int
	together bool
	ended    []string
}

func (h *slotHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:deep-review"}
}

func (h *slotHandler) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	out := make([]analysis.TaskSpec, len(h.tasks))
	for i, t := range h.tasks {
		out[i] = t.spec
	}
	return out, nil
}

func (h *slotHandler) Run(ctx context.Context, job analysis.Job, spec analysis.TaskSpec, r executor.Runner) analysis.TaskResult {
	var task slotTask
	for _, t := range h.tasks {
		if t.spec.Key == spec.Key {
			task = t
		}
	}
	h.mu.Lock()
	if h.running == nil {
		h.running = map[string]int{}
	}
	h.running[spec.Key] = max(spec.Slots, 1)
	h.weight += max(spec.Slots, 1)
	h.maxW = max(h.maxW, h.weight)
	h.together = h.together || len(h.running) > 1
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.weight -= h.running[spec.Key]
		delete(h.running, spec.Key)
		h.ended = append(h.ended, spec.Key)
		h.mu.Unlock()
	}()
	if task.script == "" {
		return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: "tool_not_configured"}
	}
	script := task.script
	if task.write != "" {
		script = "echo x > " + task.write + "; " + script
	}
	res := r.Run(ctx, executor.Spec{Executable: "/bin/sh", Args: []string{"-c", script}, WorkspaceRoot: job.Snapshot.WorkspaceDir, Dir: job.Snapshot.WorkspaceDir,
		Env: map[string]string{"PATH": "/usr/bin:/bin"}, Timeout: task.timeout})
	ex, err := analysis.WriteExecution(filepath.Join(job.Scratch, spec.Key), "sh", res)
	out := analysis.TaskResult{Status: domain.TaskFailed, Reason: "tool_failed"}
	if err == nil {
		out.Executions = []analysis.Execution{ex}
	}
	switch {
	case res.Status == executor.StatusExited && res.ExitCode != nil && *res.ExitCode == 0:
		out.Status, out.Reason = domain.TaskSucceeded, ""
	case res.Status == executor.StatusTimedOut:
		out.Status, out.Reason = domain.TaskTimedOut, "timeout"
	case res.Status == executor.StatusCancelled:
		out.Status, out.Reason = domain.TaskCancelled, "cancelled"
	}
	return out
}

// slotPlan: an alone task, a shared span whose members end in an order
// other than the plan's (one fails, one times out, one starts nothing), an
// alone task, and a second span.
func slotPlan() []slotTask {
	s := func(key string, slots int) analysis.TaskSpec {
		return analysis.TaskSpec{Key: key, Stage: domain.StageStaticAnalysis, Slots: slots}
	}
	return []slotTask{
		{spec: analysis.TaskSpec{Key: "a.first", Required: true, Stage: domain.StageStaticAnalysis}, script: "echo first", timeout: time.Minute},
		{spec: s("s.one", 2), script: "sleep 0.9; echo one", timeout: time.Minute},
		{spec: s("s.two", 1), script: "sleep 0.6; echo two", timeout: time.Minute},
		{spec: s("s.three", 1), script: "sleep 0.3; echo three >&2; exit 3", timeout: time.Minute},
		{spec: s("s.four", 1), script: "sleep 30", timeout: 400 * time.Millisecond},
		{spec: s("s.five", 1)},
		{spec: s("s.six", 1), script: "echo six", timeout: time.Minute},
		{spec: analysis.TaskSpec{Key: "m.middle", Stage: domain.StageStaticAnalysis}, script: "echo middle", timeout: time.Minute},
		{spec: s("t.one", 1), script: "sleep 0.3; echo t1", timeout: time.Minute},
		{spec: s("t.two", 1), script: "echo t2", timeout: time.Minute},
	}
}

type slotOutcome struct {
	h        *slotHandler
	complete *workerproto.Complete
	manifest analysis.ResultManifest
	report   []byte
	kinds    []string
	// logs are the codes of the worker's log messages.
	logs []string
}

func runSlotPlan(t *testing.T, tasks []slotTask, slots int) slotOutcome {
	t.Helper()
	e := newEnv(t)
	// A task may leave a directory it cannot delete (a failed restore):
	// give the test's directories back before they are removed.
	t.Cleanup(func() {
		for _, root := range []string{e.state, e.data, e.scratch} {
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.IsDir() {
					_ = os.Chmod(p, 0o700)
				}
				return nil
			})
		}
	})
	h := &slotHandler{tasks: tasks}
	fa, in, done, _ := startWorker(t, h)
	defer func() {
		in.Close()
		<-done
	}()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-fa.started:
			case <-stop:
				return
			}
		}
	}()
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, AnalyzerSlots: slots}); err != nil {
		t.Fatal(err)
	}
	<-fa.ready
	job := localJob(e)
	job.Attempt = workerproto.AttemptRef{ID: "00000000-0000-4000-8000-000000000001", RunID: "00000000-0000-4000-8000-000000000002", Epoch: 1}
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	out := slotOutcome{h: h, complete: waitComplete(t, fa)}
	out.kinds = fa.kinds()
	fa.mu.Lock()
	for _, m := range fa.msgs {
		if l, ok := m.(*workerproto.Log); ok {
			out.logs = append(out.logs, l.Code)
		}
	}
	fa.mu.Unlock()
	if out.complete.ResultManifestClientArtifact == nil {
		t.Fatalf("complete %+v", out.complete)
	}
	fa.mu.Lock()
	defer fa.mu.Unlock()
	if err := json.Unmarshal(fa.artifacts[*out.complete.ResultManifestClientArtifact], &out.manifest); err != nil {
		t.Fatal(err)
	}
	rep, err := report.Build(reportInput(t, fa, out.manifest, *out.complete.ResultManifestClientArtifact), report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	out.report = normalizedReport(t, slotsRun{manifest: out.manifest, report: rep})
	return out
}

// TC-441: the same plan run one task at a time and with analyzer slots
// gives the same report (identifiers and times aside), the same statuses
// and reasons of the failed, timed-out and unsupported siblings, while the
// shared tasks really ran together within the slot limit and ended in an
// order other than the plan's. Tasks outside a span never overlap anything.
func TestAnalyzerSlotsGiveTheSequentialReport(t *testing.T) {
	serial := runSlotPlan(t, slotPlan(), 1)
	parallel := runSlotPlan(t, slotPlan(), 4)
	if serial.h.together || serial.h.maxW != 2 {
		t.Fatalf("one slot ran tasks together: max weight %d", serial.h.maxW)
	}
	if !parallel.h.together || parallel.h.maxW > 4 || parallel.h.maxW < 3 {
		t.Fatalf("slots 4: together %v max weight %d", parallel.h.together, parallel.h.maxW)
	}
	var planOrder []string
	for _, task := range slotPlan() {
		planOrder = append(planOrder, task.spec.Key)
	}
	if slices.Equal(parallel.h.ended, planOrder) || !slices.Equal(serial.h.ended, planOrder) {
		t.Fatalf("end order serial %v slots %v", serial.h.ended, parallel.h.ended)
	}
	// The alone tasks start after every earlier task ended and before any
	// later one started.
	for _, alone := range []string{"a.first", "m.middle"} {
		at := slices.Index(parallel.h.ended, alone)
		if at != slices.Index(planOrder, alone) {
			t.Fatalf("%s ended at %d: %v", alone, at, parallel.h.ended)
		}
	}
	rows := taskRows(parallel.manifest)
	want := map[string]string{"a.first": "succeeded/", "s.one": "succeeded/", "s.two": "succeeded/", "s.three": "failed/tool_failed", "s.four": "timed_out/timeout",
		"s.five": "unsupported/tool_not_configured", "s.six": "succeeded/", "m.middle": "succeeded/", "t.one": "succeeded/", "t.two": "succeeded/"}
	for k, v := range want {
		if rows[k] != v {
			t.Fatalf("slots: %s is %s, want %s (%v)", k, rows[k], v, rows)
		}
	}
	if !slices.Equal(taskKeys(serial.manifest), taskKeys(parallel.manifest)) || serial.complete.Outcome != parallel.complete.Outcome || parallel.complete.CleanupState != "confirmed" {
		t.Fatalf("manifests: %v / %v, outcomes %+v / %+v", taskKeys(serial.manifest), taskKeys(parallel.manifest), serial.complete, parallel.complete)
	}
	// The scripts print no times: every stream is byte-identical too.
	streams := func(m analysis.ResultManifest) map[string][]string {
		out := map[string][]string{}
		for _, task := range m.Tasks {
			for _, a := range task.Artifacts {
				out[task.Key] = append(out[task.Key], a.Role+":"+a.SHA256)
			}
		}
		return out
	}
	if a, b := streams(serial.manifest), streams(parallel.manifest); !reflect.DeepEqual(a, b) {
		t.Fatalf("streams differ:\n%v\n%v", a, b)
	}
	if string(serial.report) != string(parallel.report) {
		t.Fatalf("reports differ:\n%s", firstDifference(serial.report, parallel.report))
	}
}

func taskKeys(m analysis.ResultManifest) []string {
	var out []string
	for _, task := range m.Tasks {
		out = append(out, task.Key)
	}
	return out
}

// A task of a span that writes into the workspace (a wrong declaration)
// never reaches a task after the span: the copy is restored once the span
// ended, every task of the span carries workspace_changed_in_shared_span
// (not the single-task codes: which task wrote is unknown), the worker logs
// the change, and the alone task after it sees no leftover.
func TestAnalyzerSlotsRestoreTheWorkspaceAfterTheSpan(t *testing.T) {
	tasks := []slotTask{
		{spec: analysis.TaskSpec{Key: "s.writer", Stage: domain.StageStaticAnalysis, Slots: 1}, script: "sleep 0.2", write: "leftover.txt", timeout: time.Minute},
		{spec: analysis.TaskSpec{Key: "s.reader", Stage: domain.StageStaticAnalysis, Slots: 1}, script: "sleep 0.2", timeout: time.Minute},
		{spec: analysis.TaskSpec{Key: "z.after", Required: true, Stage: domain.StageStaticAnalysis}, script: "test ! -e leftover.txt", timeout: time.Minute},
	}
	r := runSlotPlan(t, tasks, 2)
	if !r.h.together {
		t.Fatal("span did not run together")
	}
	for _, task := range r.manifest.Tasks {
		has := slices.Contains(task.Limitations, LimWorkspaceChangedInSpan)
		if has != strings.HasPrefix(task.Key, "s.") || slices.Contains(task.Limitations, LimWorkspaceLeftovers) || slices.Contains(task.Limitations, LimWorkspaceRestoreError) {
			t.Fatalf("%s limitations %v", task.Key, task.Limitations)
		}
	}
	if rows := taskRows(r.manifest); rows["z.after"] != "succeeded/" {
		t.Fatalf("after the span: %v", rows)
	}
	if !slices.Contains(r.logs, "shared_span_changed_workspace") || slices.Contains(r.logs, "shared_span_restore_failed") {
		t.Fatalf("logs %v", r.logs)
	}
}

// A restore after a span that fails (a directory a task left that cannot be
// removed) is a restore failure, not a change: every task of the span
// carries workspace_restore_failed as a task run alone would, the worker
// logs the failure and not a change, and the task after the span sees the
// copy as it was left (and the restore after it fails as well, as in a
// sequential run).
func TestAnalyzerSlotsReportAFailedRestoreAfterTheSpan(t *testing.T) {
	tasks := []slotTask{
		{spec: analysis.TaskSpec{Key: "s.writer", Stage: domain.StageStaticAnalysis, Slots: 1}, script: "mkdir -p stuck/sub && chmod 500 stuck && sleep 0.2", timeout: time.Minute},
		{spec: analysis.TaskSpec{Key: "s.reader", Stage: domain.StageStaticAnalysis, Slots: 1}, script: "sleep 0.2", timeout: time.Minute},
		{spec: analysis.TaskSpec{Key: "z.after", Required: true, Stage: domain.StageStaticAnalysis}, script: "test -d stuck/sub", timeout: time.Minute},
	}
	r := runSlotPlan(t, tasks, 2)
	if !r.h.together {
		t.Fatal("span did not run together")
	}
	for _, task := range r.manifest.Tasks {
		if !slices.Contains(task.Limitations, LimWorkspaceRestoreError) || slices.Contains(task.Limitations, LimWorkspaceChangedInSpan) {
			t.Fatalf("%s limitations %v", task.Key, task.Limitations)
		}
	}
	if rows := taskRows(r.manifest); rows["z.after"] != "succeeded/" {
		t.Fatalf("after the span: %v", rows)
	}
	if !slices.Contains(r.logs, "shared_span_restore_failed") || slices.Contains(r.logs, "shared_span_changed_workspace") {
		t.Fatalf("logs %v", r.logs)
	}
}

// A cancel while a span runs stops every running task, starts no queued
// one, confirms every process group empty and reports cancelled.
func TestAnalyzerSlotsCancelStopsTheSpan(t *testing.T) {
	e := newEnv(t)
	var tasks []slotTask
	for _, k := range []string{"s.a", "s.b", "s.c", "s.d"} {
		tasks = append(tasks, slotTask{spec: analysis.TaskSpec{Key: k, Stage: domain.StageStaticAnalysis, Slots: 1}, script: "sleep 300 & sleep 300; wait", timeout: 10 * time.Minute})
	}
	h := &slotHandler{tasks: tasks}
	fa, in, done, _ := startWorker(t, h)
	defer in.Close()
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, AnalyzerSlots: 2}); err != nil {
		t.Fatal(err)
	}
	<-fa.ready
	fa.conn.Send(localJob(e))
	var groups []int
	for range 2 {
		select {
		case ps := <-fa.started:
			groups = append(groups, ps.PGID)
		case <-time.After(15 * time.Second):
			t.Fatal("processes not started")
		}
	}
	time.Sleep(200 * time.Millisecond)
	fa.conn.Send(&workerproto.Cancel{Reason: workerproto.CancelRunRequested})
	c := waitComplete(t, fa)
	if c.Outcome != "cancelled" || c.CleanupState != "confirmed" {
		t.Fatalf("complete %+v", c)
	}
	for _, g := range groups {
		if groupAlive(g) {
			t.Fatalf("process group %d survived cancel", g)
		}
	}
	h.mu.Lock()
	ran := len(h.ended)
	h.mu.Unlock()
	if ran != 2 {
		t.Fatalf("%d tasks ran; queued tasks must not start after a cancel", ran)
	}
	in.Close()
	<-done
}

// A lease lost while a span runs ends the attempt as lease_lost after the
// running tasks were stopped and their processes confirmed gone.
func TestAnalyzerSlotsLeaseLossStopsTheSpan(t *testing.T) {
	e := newEnv(t)
	var tasks []slotTask
	for _, k := range []string{"s.a", "s.b", "s.c"} {
		tasks = append(tasks, slotTask{spec: analysis.TaskSpec{Key: k, Stage: domain.StageStaticAnalysis, Slots: 1}, script: "sleep 300", timeout: 10 * time.Minute})
	}
	h := &slotHandler{tasks: tasks}
	fa, in, done, _ := startWorker(t, h)
	defer in.Close()
	if err := fa.conn.Send(&workerproto.Hello{Protocol: workerproto.Protocol, WorkerID: domain.NewID(), DataRoot: e.data, ScratchRoot: e.scratch, AnalyzerSlots: 3}); err != nil {
		t.Fatal(err)
	}
	<-fa.ready
	fa.conn.Send(localJob(e))
	var groups []int
	for range 3 {
		select {
		case ps := <-fa.started:
			groups = append(groups, ps.PGID)
		case <-time.After(15 * time.Second):
			t.Fatal("processes not started")
		}
	}
	fa.conn.Send(&workerproto.Cancel{Reason: workerproto.CancelLeaseLost})
	c := waitComplete(t, fa)
	if c.Outcome != "failed" || c.Reason == nil || *c.Reason != workerproto.CancelLeaseLost || c.CleanupState != "confirmed" {
		t.Fatalf("complete %+v", c)
	}
	for _, g := range groups {
		if groupAlive(g) {
			t.Fatalf("process group %d survived lease loss", g)
		}
	}
	in.Close()
	<-done
}

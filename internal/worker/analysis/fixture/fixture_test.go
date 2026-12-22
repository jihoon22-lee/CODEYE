//go:build codeye_fixture && linux

package fixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func job(t *testing.T, mode string) analysis.Job {
	base := t.TempDir()
	snap, ws, scratch := filepath.Join(base, "snapshot"), filepath.Join(base, "workspace"), filepath.Join(base, "scratch")
	for _, d := range []string{snap, ws, scratch} {
		os.MkdirAll(d, 0700)
	}
	if mode != "" {
		os.WriteFile(filepath.Join(snap, ModeFile), []byte(mode+"\n"), 0600)
	}
	os.WriteFile(filepath.Join(ws, "a.txt"), []byte("x"), 0600)
	return analysis.Job{Snapshot: source.Snapshot{Root: base, SnapshotDir: snap, WorkspaceDir: ws}, Scratch: scratch}
}

func runAll(t *testing.T, ctx context.Context, j analysis.Job) []analysis.TaskResult {
	h := New()
	tasks, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	var out []analysis.TaskResult
	for _, task := range tasks {
		out = append(out, h.Run(ctx, j, task, &executor.Executor{}))
	}
	return out
}

func TestFixtureModes(t *testing.T) {
	ctx := context.Background()
	if r := runAll(t, ctx, job(t, "")); len(r) != 1 || r[0].Status != domain.TaskSucceeded || len(r[0].Artifacts) != 1 {
		t.Fatalf("succeed %+v", r)
	}
	if r := runAll(t, ctx, job(t, "fail")); r[0].Status != domain.TaskFailed {
		t.Fatalf("fail %+v", r)
	}
	if r := runAll(t, ctx, job(t, "partial")); len(r) != 2 || r[0].Status != domain.TaskSucceeded || r[1].Status != domain.TaskFailed {
		t.Fatalf("partial %+v", r)
	}
	if r := runAll(t, ctx, job(t, "unsupported")); r[0].Status != domain.TaskUnsupported || r[0].Reason != "analysis_unsupported" {
		t.Fatalf("unsupported %+v", r)
	}
	// Without a model every stage has a record that says so.
	j := job(t, "no_model")
	r := runAll(t, ctx, j)
	if len(r) != 14 || r[0].Status != domain.TaskSucceeded {
		t.Fatalf("no_model %+v", r)
	}
	for _, s := range r[1:] {
		b, err := os.ReadFile(s.Artifacts[0].Path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := stagedoc.Decode(b, stagedoc.Expect{TaskKey: filepath.Base(filepath.Dir(s.Artifacts[0].Path))})
		if err != nil || d.Condition != "model_not_configured" || s.Reason != d.Condition || s.Status != domain.TaskUnsupported {
			t.Errorf("no_model %+v %+v %v", s, d, err)
		}
	}
	cctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	r = runAll(t, cctx, job(t, "sleep"))
	if r[0].Status != domain.TaskCancelled || len(r[0].Executions) != 1 || r[0].Executions[0].Result.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("sleep %+v", r)
	}
	// pause works the given seconds, then succeeds; a bad count falls back to 15.
	start := time.Now()
	if r := runAll(t, ctx, job(t, "pause\n1")); r[0].Status != domain.TaskSucceeded || time.Since(start) < time.Second {
		t.Fatalf("pause %+v after %s", r, time.Since(start))
	}
	for _, text := range []string{"pause", "pause\n0", "pause\n601", "pause\n1; rm -rf /"} {
		if n := pauseSeconds(job(t, text)); n != 15 {
			t.Errorf("%q: %d", text, n)
		}
	}
}

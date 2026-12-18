package testexec

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

type uncertainRunner struct{ specs []executor.Spec }

func (r *uncertainRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	r.specs = append(r.specs, spec)
	return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupUncertain}
}

// A check of the cached toolchain whose cleanup is not confirmed ends the
// test task cleanup_uncertain with the check as its only process: the tests
// do not start with another go.
func TestUncertainToolchainCheckStopsTheTests(t *testing.T) {
	mc, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-go1.99.0."+runtime.GOOS+"-"+runtime.GOARCH)
	exe := "go"
	if runtime.GOOS == "windows" {
		exe = "go.exe"
	}
	for _, d := range []string{"bin", filepath.Join("src", "runtime")} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte("go1.99.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", exe), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	gotoolchaintest.Record(t, root)
	h := New(nil, Config{Go: packtest.GoExecutable(t), GoModCache: mc})
	fx := packtest.NewFixture(t, "", map[string]string{
		"go.mod":      "module example.test/tc\n\ngo 1.99.0\n",
		"x/x_test.go": "package x\nimport \"testing\"\nfunc TestX(t *testing.T) {}\n",
	}, domain.Scope{Kind: "full"})
	job := fx.Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.Profile = "with-tests"
	job.AllowRepositoryCode = true
	p, err := plans(job)
	if err != nil || len(p) != 1 || p[0].spec.Key != goKey {
		t.Fatalf("plan %+v, %v", p, err)
	}
	runner := &uncertainRunner{}
	res := h.Run(context.Background(), job, p[0].spec, runner)
	if res.Status != domain.TaskFailed || res.Reason != pack.ReasonCleanupUncertain {
		t.Fatalf("status %s reason %s", res.Status, res.Reason)
	}
	if len(runner.specs) != 1 || len(res.Executions) != 1 || res.Executions[0].Name != "go-toolchain-probe" {
		t.Fatalf("processes %d, executions %+v", len(runner.specs), res.Executions)
	}
}

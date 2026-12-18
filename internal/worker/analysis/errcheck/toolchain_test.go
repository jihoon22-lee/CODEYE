package errcheck

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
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
// task cleanup_uncertain with the check as its only process.
func TestUncertainToolchainCheckStopsTheTask(t *testing.T) {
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
	goh, err := govet.New(govet.Config{GoExecutable: packtest.GoExecutable(t), GoModCache: mc})
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(t.TempDir(), "errcheck")
	if err := os.WriteFile(tool, []byte("not executed\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := New(tool, goh)
	if err != nil {
		t.Fatal(err)
	}
	fx := packtest.NewFixture(t, "", map[string]string{"go.mod": "module example.test/ec\n\ngo 1.99.0\n", "clean/c.go": "package clean\n\nfunc Add(a, b int) int { return a + b }\n"}, domain.Scope{Kind: "full"})
	runner := &uncertainRunner{}
	res := packtest.RunTask(t, a, fx.Job, Name, runner)
	if res.Status != domain.TaskFailed || res.Reason != pack.ReasonCleanupUncertain {
		t.Fatalf("status %s reason %s", res.Status, res.Reason)
	}
	if len(runner.specs) != 1 || len(res.Executions) != 1 || res.Executions[0].Name != "go-toolchain-probe" {
		t.Fatalf("processes %d, executions %+v", len(runner.specs), res.Executions)
	}
}

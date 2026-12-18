package govet

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func fakeGoRoot(t *testing.T, root, version string) string {
	t.Helper()
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	for _, d := range []string{filepath.Join(root, "bin"), filepath.Join(root, "src", "runtime")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte(version+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "bin", name)
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

type versionRunner struct{ version string }

func (r versionRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	zero := 0
	res := executor.Result{Status: executor.StatusExited, ExitCode: &zero, Cleanup: executor.CleanupConfirmed}
	res.Stdout.Data = []byte("go version " + r.version + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	return res
}

// ForModule swaps the go, GOROOT and PATH of one module's tasks for the
// toolchain of the node's module cache and leaves the configured handler as it was.
func TestForModuleRunsTheModuleWithTheCachedToolchain(t *testing.T) {
	mc := tempDir(t)
	cachedRoot := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-go1.27.5."+runtime.GOOS+"-"+runtime.GOARCH)
	cached := fakeGoRoot(t, cachedRoot, "go1.27.5")
	gotoolchaintest.Record(t, cachedRoot)
	node := fakeGoRoot(t, filepath.Join(tempDir(t), "node"), "go1.27.4")
	h, err := New(Config{GoExecutable: node, GoModCache: mc})
	if err != nil {
		t.Fatal(err)
	}
	scratch := tempDir(t)
	same := h.ForModule(context.Background(), versionRunner{"go1.27.5"}, []byte("module m\n\ngo 1.27.4\n"), scratch)
	if same != h || h.ToolchainLimitation() != "" || h.ProtectedModCache() == "" {
		t.Fatal("a node that satisfies the module keeps its own go")
	}
	got := h.ForModule(context.Background(), versionRunner{"go1.27.5"}, []byte("module m\n\ngo 1.27.5\n"), scratch)
	if got == h || got.Executable() != cached || got.GoRoot() != filepath.Dir(filepath.Dir(cached)) {
		t.Fatalf("go %s root %s", got.Executable(), got.GoRoot())
	}
	if env := got.Env("g", "p", mc); env["PATH"] != filepath.Dir(cached) || env["GOTOOLCHAIN"] != "local" || env["GOPROXY"] != "off" {
		t.Fatalf("env %v", env)
	}
	if got.ToolchainLimitation() != "go_toolchain_from_module_cache" || got.ProtectedModCache() != "" {
		t.Fatalf("note %q protected %q", got.ToolchainLimitation(), got.ProtectedModCache())
	}
	if h.Executable() != node || h.ToolchainLimitation() != "" {
		t.Fatal("the configured handler changed")
	}
	// A cached go that reports another version is not used and the module
	// says so.
	bad := h.ForModule(context.Background(), versionRunner{"go1.27.4"}, []byte("module m\n\ngo 1.27.5\n"), scratch)
	if bad.Executable() != node || bad.ToolchainLimitation() != "go_toolchain_unverified" {
		t.Fatalf("go %s note %q", bad.Executable(), bad.ToolchainLimitation())
	}
}

func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// uncertainRunner answers every process as one whose cleanup is not confirmed.
type uncertainRunner struct{ specs []executor.Spec }

func (r *uncertainRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	r.specs = append(r.specs, spec)
	return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupUncertain}
}

// A check of the cached toolchain whose cleanup is not confirmed ends the
// task cleanup_uncertain with the check as its only execution: no other go
// runs, and the result is not a plain failure that lets the attempt go on.
func TestUncertainToolchainCheckStopsTheTask(t *testing.T) {
	mc := tempDir(t)
	cachedRoot := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-go1.99.0."+runtime.GOOS+"-"+runtime.GOARCH)
	fakeGoRoot(t, cachedRoot, "go1.99.0")
	gotoolchaintest.Record(t, cachedRoot)
	fx := newFixture(t, "", map[string]string{"go.mod": "module example.test/probe\n\ngo 1.99.0\n", "clean/c.go": fixClean}, domain.Scope{})
	h := newHandler(t, Config{GoModCache: mc})
	runner := &uncertainRunner{}
	res := runAll(t, h, fx.Job, runner)["go-vet"]
	if res.Status != domain.TaskFailed || res.Reason != ReasonCleanupUncertain {
		t.Fatalf("status %s reason %s", res.Status, res.Reason)
	}
	if len(runner.specs) != 1 || len(res.Executions) != 1 || res.Executions[0].Name != "go-toolchain-probe" || res.Executions[0].Result.Cleanup != executor.CleanupUncertain {
		t.Fatalf("processes %d, executions %+v", len(runner.specs), res.Executions)
	}
}

package deps

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func goExeName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

// goRootAt writes a Go root of the given version and returns its go command.
func goRootAt(t *testing.T, root, version string) string {
	t.Helper()
	writeTree(t, root, map[string]string{"VERSION": version + "\ntime 2026-01-01T00:00:00Z\n", "src/runtime/x.go": "package runtime\n"})
	exe := filepath.Join(root, "bin", goExeName())
	writeTree(t, root, map[string]string{"bin/" + goExeName(): "fake"})
	chmodExec(t, exe)
	return exe
}

// A module that asks for a newer Go than the node's is fetched with the
// toolchain the operator's module cache holds for it. The check of that go
// and every later go command use it, the operator cache is no protected root
// (the executor refuses a tool inside one), and the record carries the note.
func TestGoFetchUsesTheToolchainOfTheModuleCache(t *testing.T) {
	const want = "go1.27.5"
	job, _ := jobOf(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.5\n\nrequire github.com/spf13/pflag v1.0.5\n", "go.sum": goSum, "main.go": "package main\n"})
	operator := tempDir(t)
	cachedRoot := filepath.Join(operator, "golang.org", "toolchain@v0.0.1-"+want+"."+runtime.GOOS+"-"+runtime.GOARCH)
	cachedGo := goRootAt(t, cachedRoot, want)
	gotoolchaintest.Record(t, cachedRoot)
	nodeGo := goRootAt(t, filepath.Join(tempDir(t), "node"), "go1.27.4")
	r := &fakeRunner{fn: func(ctx context.Context, s executor.Spec) executor.Result {
		if slices.Equal(s.Args, []string{"version"}) {
			if s.Executable == cachedGo {
				return exited(0, "go version "+want+" "+runtime.GOOS+"/"+runtime.GOARCH+"\n", "")
			}
			return exited(0, "go version go1.27.4 "+runtime.GOOS+"/"+runtime.GOARCH+"\n", "")
		}
		return goScript(func(context.Context, executor.Spec) executor.Result { return exited(0, downloadJSON, "") })(ctx, s)
	}}
	res := handler(t, Config{GoExecutable: nodeGo, GoModCache: operator}).Run(context.Background(), job, analysis.TaskSpec{Key: "deps.go"}, r)
	if res.Status != domain.TaskSucceeded {
		t.Fatalf("result = %+v", res)
	}
	for i, s := range r.specs {
		if s.Executable != cachedGo || s.Env["GOTOOLCHAIN"] != "local" || s.Env["PATH"] != filepath.Dir(cachedGo) {
			t.Fatalf("spec %d runs %s with PATH %q GOTOOLCHAIN %q", i, s.Executable, s.Env["PATH"], s.Env["GOTOOLCHAIN"])
		}
		if i > 0 && slices.Contains(s.ProtectedRoots, operator) {
			t.Fatalf("spec %d protects the cache the toolchain comes from", i)
		}
	}
	rec := readRecord(t, job, "deps.go")
	if !slices.Contains(rec.Limitations, "go_toolchain_from_module_cache") {
		t.Fatalf("limitations %v", rec.Limitations)
	}
	if rec.Manager.Version == nil || *rec.Manager.Version != want {
		t.Fatalf("manager %+v", rec.Manager)
	}
}

// With no such toolchain in the cache the fetch runs the node's go and the
// go command's refusal ends the task as before.
func TestGoFetchWithoutACachedToolchainKeepsTheNodesGo(t *testing.T) {
	job, _ := jobOf(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.5\n\nrequire github.com/spf13/pflag v1.0.5\n", "go.sum": goSum, "main.go": "package main\n"})
	nodeGo := goRootAt(t, filepath.Join(tempDir(t), "node"), "go1.27.4")
	r := &fakeRunner{fn: goScript(func(context.Context, executor.Spec) executor.Result {
		return exited(1, "", "go: go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)")
	})}
	res := handler(t, Config{GoExecutable: nodeGo, GoModCache: tempDir(t)}).Run(context.Background(), job, analysis.TaskSpec{Key: "deps.go"}, r)
	if res.Status != domain.TaskFailed || res.Reason != "toolchain_unavailable" {
		t.Fatalf("result = %s/%s", res.Status, res.Reason)
	}
	for i, s := range r.specs {
		if s.Executable != nodeGo {
			t.Fatalf("spec %d runs %s", i, s.Executable)
		}
	}
	if rec := readRecord(t, job, "deps.go"); slices.Contains(rec.Limitations, "go_toolchain_from_module_cache") {
		t.Fatalf("limitations %v", rec.Limitations)
	}
}

func chmodExec(t *testing.T, p string) {
	t.Helper()
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

// tempDir is a temporary directory with its links resolved (macOS keeps
// temporary directories behind one), the form the module cache is read in.
func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A check of the cached toolchain whose cleanup is not confirmed ends the
// fetch cleanup_uncertain: the check is the only process, it is kept as an
// execution, and the node's go is not used instead.
func TestGoFetchStopsWhenTheToolchainCheckCleanupIsUncertain(t *testing.T) {
	const want = "go1.27.5"
	job, _ := jobOf(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.5\n\nrequire github.com/spf13/pflag v1.0.5\n", "go.sum": goSum, "main.go": "package main\n"})
	operator := tempDir(t)
	cachedRoot := filepath.Join(operator, "golang.org", "toolchain@v0.0.1-"+want+"."+runtime.GOOS+"-"+runtime.GOARCH)
	goRootAt(t, cachedRoot, want)
	gotoolchaintest.Record(t, cachedRoot)
	nodeGo := goRootAt(t, filepath.Join(tempDir(t), "node"), "go1.27.4")
	r := &fakeRunner{fn: func(context.Context, executor.Spec) executor.Result {
		return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupUncertain}
	}}
	res := handler(t, Config{GoExecutable: nodeGo, GoModCache: operator}).Run(context.Background(), job, analysis.TaskSpec{Key: "deps.go"}, r)
	if res.Status != domain.TaskFailed || res.Reason != depdoc.ReasonCleanupUncertain {
		t.Fatalf("result = %s/%s", res.Status, res.Reason)
	}
	if len(r.specs) != 1 || len(res.Executions) != 1 || res.Executions[0].Name != "go-toolchain-probe" {
		t.Fatalf("processes %d, executions %+v", len(r.specs), res.Executions)
	}
}

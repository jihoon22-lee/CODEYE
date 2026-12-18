package govet

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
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
	recordToolchain(t, cachedRoot)
	node := fakeGoRoot(t, filepath.Join(tempDir(t), "node"), "go1.27.4")
	h, err := New(Config{GoExecutable: node, GoModCache: mc})
	if err != nil {
		t.Fatal(err)
	}
	scratch := tempDir(t)
	same := h.ForModule(context.Background(), versionRunner{"go1.27.5"}, []byte("module m\n\ngo 1.27.4\n"), scratch, false)
	if same != h || h.ToolchainLimitation() != "" || h.ProtectedModCache() == "" {
		t.Fatal("a node that satisfies the module keeps its own go")
	}
	got := h.ForModule(context.Background(), versionRunner{"go1.27.5"}, []byte("module m\n\ngo 1.27.5\n"), scratch, false)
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
	if code := h.ForModule(context.Background(), versionRunner{"go1.27.5"}, []byte("module m\n\ngo 1.27.5\n"), scratch, true); code != h {
		t.Fatal("a job that runs repository code takes no toolchain from the module cache")
	}
	// A cached go that reports another version is not used.
	if bad := h.ForModule(context.Background(), versionRunner{"go1.27.4"}, []byte("module m\n\ngo 1.27.5\n"), scratch, false); bad != h {
		t.Fatal("an unverified toolchain was used")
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

// recordToolchain writes the ziphash the go command keeps for the toolchain at root.
func recordToolchain(t *testing.T, root string) {
	t.Helper()
	name := filepath.Base(root)
	h, err := gotoolchain.DirHash(root, "golang.org/"+name)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(root)), "cache", "download", "golang.org", "toolchain", "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, strings.TrimPrefix(name, "toolchain@")+".ziphash"), []byte(h), 0o644); err != nil {
		t.Fatal(err)
	}
}

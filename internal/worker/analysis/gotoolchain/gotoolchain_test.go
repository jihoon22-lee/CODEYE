package gotoolchain_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func find(mc, required string) []gotoolchain.Candidate {
	c, _ := gotoolchain.Find(mc, required)
	return c
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

// goRoot writes a Go root with a VERSION file, a bin/go and src/runtime.
func goRoot(t *testing.T, root, ver string) string {
	t.Helper()
	for _, d := range []string{filepath.Join(root, "bin"), filepath.Join(root, "src", "runtime")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte(ver+"\ntime 2026-01-01T00:00:00Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", exeName()), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "bin", exeName())
}

// cached writes a toolchain of the module cache the way the go command
// leaves it.
func cached(t *testing.T, modcache, ver string) string {
	t.Helper()
	root := filepath.Join(modcache, "golang.org", "toolchain@v0.0.1-"+ver+"."+runtime.GOOS+"-"+runtime.GOARCH)
	exe := goRoot(t, root, ver)
	gotoolchaintest.Record(t, root)
	return exe
}

type fakeRunner struct {
	runs    []executor.Spec
	version func(exe string) string
	exit    int
}

func (f *fakeRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	f.runs = append(f.runs, spec)
	res := executor.Result{Status: executor.StatusExited, ExitCode: &f.exit, Cleanup: executor.CleanupConfirmed}
	res.Stdout.Data = []byte("go version " + f.version(spec.Executable) + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
	return res
}

func TestRequiredTakesTheHigherOfGoAndToolchainLines(t *testing.T) {
	for _, c := range []struct{ gomod, want string }{
		{"module m\n\ngo 1.27.5\n", "go1.27.5"},
		{"module m\n\ngo 1.21\ntoolchain go1.22.3\n", "go1.22.3"},
		{"module m\n\ngo 1.23.4\ntoolchain go1.22.3\n", "go1.23.4"},
		{"module m\n\ngo 1.24 // comment\ntoolchain default\n", "go1.24"},
		{"module m\n\ntoolchain local\n", ""},
		{"module m\n", ""},
		{"module m\n\ngo not-a-version\n", ""},
		{"module m\nrequire (\n\tgo 1.99\n)\n", ""},
	} {
		if got := gotoolchain.Required([]byte(c.gomod)); got != c.want {
			t.Errorf("gotoolchain.Required(%q) = %q, want %q", c.gomod, got, c.want)
		}
	}
}

func TestFindPicksTheLowestSatisfyingToolchain(t *testing.T) {
	mc := tempDir(t)
	cached(t, mc, "go1.27.4")
	cached(t, mc, "go1.28.1")
	cached(t, mc, "go1.27.6")
	cached(t, mc, "go1.27.5")
	// A toolchain of another platform is not usable.
	other := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-go1.27.5.plan9-arm")
	goRoot(t, other, "go1.27.5")
	got := find(mc, "go1.27.5")
	var vs []string
	for _, c := range got {
		vs = append(vs, c.Version)
	}
	if len(vs) != 3 || vs[0] != "go1.27.5" || vs[1] != "go1.27.6" || vs[2] != "go1.28.1" {
		t.Fatalf("candidates %v", vs)
	}
	if want := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-go1.27.5."+runtime.GOOS+"-"+runtime.GOARCH, "bin", exeName()); got[0].Executable != want {
		t.Fatalf("executable %s, want %s", got[0].Executable, want)
	}
	if find(mc, "go1.29") != nil || find("", "go1.27.5") != nil || find(mc, "") != nil || find("relative", "go1.27.5") != nil {
		t.Fatal("no toolchain satisfies, or the input is not usable")
	}
}

func TestFindRefusesLinksAndNonExecutables(t *testing.T) {
	mc := tempDir(t)
	outside := tempDir(t)
	goRoot(t, filepath.Join(outside, "root"), "go1.27.5")
	parent := filepath.Join(mc, "golang.org")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	suffix := "." + runtime.GOOS + "-" + runtime.GOARCH
	if err := os.Symlink(filepath.Join(outside, "root"), filepath.Join(parent, "toolchain@v0.0.1-go1.27.5"+suffix)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// A real directory whose bin/go is a link out of the cache.
	linked := filepath.Join(parent, "toolchain@v0.0.1-go1.27.6"+suffix)
	goRoot(t, linked, "go1.27.6")
	exe := filepath.Join(linked, "bin", exeName())
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "root", "bin", exeName()), exe); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got := find(mc, "go1.27.5"); len(got) != 0 {
		t.Fatalf("a toolchain behind a link was found: %+v", got)
	}
	if runtime.GOOS != "windows" {
		cached(t, mc, "go1.27.7")
		if err := os.Chmod(filepath.Join(parent, "toolchain@v0.0.1-go1.27.7"+suffix, "bin", "go"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := find(mc, "go1.27.5"); len(got) != 0 {
			t.Fatalf("a non-executable go was found: %+v", got)
		}
	}
}

func TestFindFollowsAModuleCacheThatIsItselfALink(t *testing.T) {
	real := tempDir(t)
	cached(t, real, "go1.27.5")
	link := filepath.Join(tempDir(t), "mod")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got := find(link, "go1.27.5"); len(got) != 1 {
		t.Fatalf("the operator's own cache path may be a link: %+v", got)
	}
}

func selectParams(t *testing.T, node, gomod string, mc string) gotoolchain.Params {
	t.Helper()
	nodeExe := goRoot(t, filepath.Join(tempDir(t), "node"), node)
	return gotoolchain.Params{Go: nodeExe, Modcache: mc, GoMod: []byte(gomod), Env: map[string]string{"GOTOOLCHAIN": "local", "GOPROXY": "off", "PATH": filepath.Dir(nodeExe), "GOROOT": "/node/root"}, Scratch: tempDir(t)}
}

func TestSelectUsesTheCachedToolchainOnlyWhenTheNodeIsTooOld(t *testing.T) {
	mc := tempDir(t)
	want := cached(t, mc, "go1.27.5")
	run := &fakeRunner{version: func(string) string { return "go1.27.5" }}
	got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc))
	if got.Executable != want || got.Version != "go1.27.5" || got.Root != filepath.Dir(filepath.Dir(want)) {
		t.Fatalf("choice %+v", got)
	}
	if len(run.runs) != 1 {
		t.Fatalf("one version check expected: %d", len(run.runs))
	}
	spec := run.runs[0]
	if spec.Executable != want || len(spec.Args) != 1 || spec.Args[0] != "version" || spec.Env["GOTOOLCHAIN"] != "local" || spec.Env["GOPROXY"] != "off" ||
		spec.Env["PATH"] != filepath.Dir(want) {
		t.Fatalf("probe spec %+v", spec)
	}
	if _, ok := spec.Env["GOROOT"]; ok {
		t.Fatal("the node's GOROOT must not reach the cached toolchain")
	}

	// Nothing to switch to: the node satisfies the module, the module names no
	// version, the node's version is unknown or the cache is empty.
	for name, p := range map[string]gotoolchain.Params{
		"node new enough": selectParams(t, "go1.27.5", "module m\n\ngo 1.27.5\n", mc),
		"no requirement":  selectParams(t, "go1.27.4", "module m\n", mc),
		"unknown node":    selectParams(t, "devel", "module m\n\ngo 1.27.5\n", mc),
		"no cache":        selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", ""),
		"empty cache":     selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", tempDir(t)),
		"cache too old":   selectParams(t, "go1.27.4", "module m\n\ngo 1.28.0\n", mc),
	} {
		run := &fakeRunner{version: func(string) string { return "go1.27.5" }}
		if got := gotoolchain.Select(context.Background(), run, p); got.Executable != "" || len(run.runs) != 0 {
			t.Errorf("%s: choice %+v, runs %d", name, got, len(run.runs))
		}
	}
}

func TestSelectWantsTheVersionTheDirectoryNames(t *testing.T) {
	mc := tempDir(t)
	cached(t, mc, "go1.27.5")
	good := cached(t, mc, "go1.27.6")
	// The lowest candidate reports another version: the next one is taken.
	run := &fakeRunner{version: func(exe string) string {
		if exe == good {
			return "go1.27.6"
		}
		return "go1.27.4"
	}}
	if got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc)); got.Executable != good {
		t.Fatalf("choice %+v", got)
	}
	run = &fakeRunner{version: func(string) string { return "go1.27.5" }, exit: 2}
	if got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc)); got.Executable != "" {
		t.Fatalf("a failing go was chosen: %+v", got)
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

func TestFindAcceptsOnlyWhatTheSignedLogHolds(t *testing.T) {
	mc := tempDir(t)
	exe := cached(t, mc, "go1.27.5")
	root := filepath.Dir(filepath.Dir(exe))
	if got, refused := gotoolchain.Find(mc, "go1.27.5"); len(got) != 1 || refused {
		t.Fatalf("an intact toolchain is found: %v %v", got, refused)
	}
	lookup := gotoolchaintest.Lookup(mc, "golang.org/toolchain", "v0.0.1-go1.27.5."+runtime.GOOS+"-"+runtime.GOARCH)
	original, err := os.ReadFile(lookup)
	if err != nil {
		t.Fatal(err)
	}
	tile := gotoolchaintest.Tile(mc)
	tileOriginal, err := os.ReadFile(tile)
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(why string) {
		t.Helper()
		if got, refused := gotoolchain.Find(mc, "go1.27.5"); len(got) != 0 || !refused {
			t.Fatalf("%s: found %v refused %v", why, got, refused)
		}
	}

	// Forged: a changed file with a log that was rewritten to match. The log
	// is signed by a key that is not the database's.
	if err := os.WriteFile(exe, []byte("planted"), 0o755); err != nil {
		t.Fatal(err)
	}
	refuse("changed file against the old record")
	gotoolchaintest.RecordUntrusted(t, root)
	refuse("record signed by another key")
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lookup, original, 0o644); err != nil {
		t.Fatal(err)
	}

	// Tampered records.
	for name, mutate := range map[string]func([]byte) []byte{
		"hash line": func(b []byte) []byte { return bytes.Replace(b, []byte(" h1:"), []byte(" h1:AAAA"), 1) },
		"signature": func(b []byte) []byte { i := bytes.LastIndex(b, []byte(" ")); b[i+5] ^= 1; return b },
		"tree size": func(b []byte) []byte { return bytes.Replace(b, []byte("tree\n7\n"), []byte("tree\n9\n"), 1) },
		"record id": func(b []byte) []byte { return append([]byte("4"), b[1:]...) },
	} {
		if err := os.WriteFile(lookup, mutate(bytes.Clone(original)), 0o644); err != nil {
			t.Fatal(err)
		}
		refuse("tampered " + name)
	}
	if err := os.WriteFile(lookup, original, 0o644); err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(tileOriginal)
	flipped[2*sha256.Size] ^= 1
	if err := os.WriteFile(tile, flipped, 0o644); err != nil {
		t.Fatal(err)
	}
	refuse("tampered tile")
	if err := os.Remove(tile); err != nil {
		t.Fatal(err)
	}
	refuse("missing tile")
	if err := os.WriteFile(tile, tileOriginal, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lookup); err != nil {
		t.Fatal(err)
	}
	refuse("missing record")
	if err := os.WriteFile(lookup, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := gotoolchain.Find(mc, "go1.27.5"); len(got) != 1 {
		t.Fatal("restored cache is accepted again")
	}

	if runtime.GOOS != "windows" {
		// Group-writable directories are refused.
		if err := os.Chmod(filepath.Dir(exe), 0o775); err != nil {
			t.Fatal(err)
		}
		refuse("group-writable bin")
		if err := os.Chmod(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

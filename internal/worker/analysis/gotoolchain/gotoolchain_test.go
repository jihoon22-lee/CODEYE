package gotoolchain_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain/gotoolchaintest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func find(mc, required string) (gotoolchain.Candidate, error) { return gotoolchain.Find(mc, required) }

// refused is an error Find gives for a toolchain that is there but fails a check.
func refused(err error) bool { return err != nil && !errors.Is(err, gotoolchain.ErrNotInCache) }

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
	for required, want := range map[string]string{"go1.27.5": "go1.27.5", "go1.27.6": "go1.27.6", "go1.27.7": "go1.28.1", "go1.0": "go1.27.4"} {
		got, err := find(mc, required)
		if err != nil || got.Version != want {
			t.Fatalf("%s: %+v %v, want %s", required, got, err, want)
		}
		if exe := filepath.Join(mc, "golang.org", "toolchain@v0.0.1-"+want+"."+runtime.GOOS+"-"+runtime.GOARCH, "bin", exeName()); got.Executable != exe {
			t.Fatalf("executable %s, want %s", got.Executable, exe)
		}
	}
	for name, args := range map[string][2]string{"too new": {mc, "go1.29"}, "no cache": {"", "go1.27.5"}, "no requirement": {mc, ""}, "relative": {"relative", "go1.27.5"}} {
		if _, err := find(args[0], args[1]); !errors.Is(err, gotoolchain.ErrNotInCache) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// The lowest toolchain that satisfies the requirement is the only one that is
// looked at: when it fails a check, Find says so and does not move on to a
// higher one that would pass.
func TestFindRefusesLinksAndNonExecutablesWithoutTakingAnother(t *testing.T) {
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
	cached(t, mc, "go1.27.9")
	if got, err := find(mc, "go1.27.5"); !refused(err) {
		t.Fatalf("a toolchain behind a link, or the next one in its place: %+v %v", got, err)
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
	if got, err := find(mc, "go1.27.6"); !refused(err) {
		t.Fatalf("a go behind a link was found: %+v %v", got, err)
	}
	if runtime.GOOS != "windows" {
		cached(t, mc, "go1.27.7")
		if err := os.Chmod(filepath.Join(parent, "toolchain@v0.0.1-go1.27.7"+suffix, "bin", "go"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := find(mc, "go1.27.7"); !refused(err) {
			t.Fatalf("a non-executable go was found: %+v %v", got, err)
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
	if got, err := find(link, "go1.27.5"); err != nil || got.Version != "go1.27.5" {
		t.Fatalf("the operator's own cache path may be a link: %+v %v", got, err)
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
	// The lowest candidate reports another version: it is refused, and the
	// next one, which would report the right version, is not tried.
	run := &fakeRunner{version: func(exe string) string {
		if exe == good {
			return "go1.27.6"
		}
		return "go1.27.4"
	}}
	if got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc)); got.Executable != "" || !got.Unverified || len(run.runs) != 1 {
		t.Fatalf("choice %+v, probes %d", got, len(run.runs))
	}
	run = &fakeRunner{version: func(string) string { return "go1.27.5" }, exit: 2}
	if got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc)); got.Executable != "" || !got.Unverified {
		t.Fatalf("a failing go was chosen: %+v", got)
	}
}

// A probe whose cleanup is not confirmed is uncertain, not a plain failure
// and not a reason to carry on.
func TestSelectReportsAnUnconfirmedProbeCleanup(t *testing.T) {
	mc := tempDir(t)
	cached(t, mc, "go1.27.5")
	run := &uncertainRunner{}
	got := gotoolchain.Select(context.Background(), run, selectParams(t, "go1.27.4", "module m\n\ngo 1.27.5\n", mc))
	if !got.Uncertain || got.Executable != "" || got.Unverified || got.Probe.Cleanup != executor.CleanupUncertain || run.n != 1 {
		t.Fatalf("choice %+v, probes %d", got, run.n)
	}
}

type uncertainRunner struct{ n int }

func (u *uncertainRunner) Run(context.Context, executor.Spec) executor.Result {
	u.n++
	return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupUncertain}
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
	if got, err := find(mc, "go1.27.5"); err != nil || got.Executable != exe {
		t.Fatalf("an intact toolchain is found: %v %v", got, err)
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
		if got, err := find(mc, "go1.27.5"); !refused(err) {
			t.Fatalf("%s: found %v %v", why, got, err)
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
	if _, err := find(mc, "go1.27.5"); err != nil {
		t.Fatalf("restored cache is accepted again: %v", err)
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

// The zip a toolchain's hash covers holds every go.mod as _go.mod, and the go
// command copies each to a go.mod beside it. Only such a copy is left out of
// the hash: src/go.mod and src/cmd/go.mod are part of the toolchain.
func TestAGoModOtherThanTheCommandsCopyIsPartOfTheHash(t *testing.T) {
	mc := tempDir(t)
	exe := cached(t, mc, "go1.27.5")
	root := filepath.Dir(filepath.Dir(exe))
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/_go.mod", "module std\n\ngo 1.27\n")
	write("src/cmd/_go.mod", "module cmd\n\ngo 1.27\n")
	gotoolchaintest.Record(t, root)
	if _, err := find(mc, "go1.27.5"); err != nil {
		t.Fatalf("a toolchain with _go.mod files only: %v", err)
	}
	// What the go command leaves after it unpacked the toolchain.
	write("src/go.mod", "module std\n\ngo 1.27\n")
	write("src/cmd/go.mod", "module cmd\n\ngo 1.27\n")
	if _, err := find(mc, "go1.27.5"); err != nil {
		t.Fatalf("the copies the go command makes are not part of the hash: %v", err)
	}
	write("src/go.mod", "module std\n\ngo 1.27\n\nreplace a => b\n")
	if got, err := find(mc, "go1.27.5"); !refused(err) {
		t.Fatalf("a changed src/go.mod was accepted: %+v %v", got, err)
	}
	write("src/go.mod", "module std\n\ngo 1.27\n")
	// A go.mod with no _go.mod beside it is a file the zip never held.
	write("src/runtime/go.mod", "module x\n")
	if got, err := find(mc, "go1.27.5"); !refused(err) {
		t.Fatalf("an added go.mod was accepted: %+v %v", got, err)
	}
	if err := os.Remove(filepath.Join(root, "src", "runtime", "go.mod")); err != nil {
		t.Fatal(err)
	}
	// A changed _go.mod is a changed file of the zip.
	write("src/cmd/_go.mod", "module cmd\n\ngo 1.28\n")
	if got, err := find(mc, "go1.27.5"); !refused(err) {
		t.Fatalf("a changed _go.mod was accepted: %+v %v", got, err)
	}
}

// Every directory and file of the toolchain and every directory down to it
// must belong to the service account, be closed to group and others and (a
// file) have one hard link; the hash alone does not say who can change them.
func TestEveryEntryOfTheToolchainMustBeOwnedClosedAndUnlinked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no owner and mode bits to check")
	}
	mc := tempDir(t)
	exe := cached(t, mc, "go1.27.5")
	root := filepath.Dir(filepath.Dir(exe))
	deep := filepath.Join(root, "src", "runtime", "deep.go")
	if err := os.MkdirAll(filepath.Join(root, "src", "runtime", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deep, []byte("package runtime\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotoolchaintest.Record(t, root)
	if _, err := find(mc, "go1.27.5"); err != nil {
		t.Fatalf("an intact toolchain: %v", err)
	}
	for name, change := range map[string]func() func(){
		"group-writable file deep inside": func() func() {
			must(t, os.Chmod(deep, 0o664))
			return func() { must(t, os.Chmod(deep, 0o644)) }
		},
		"world-writable directory deep inside": func() func() {
			d := filepath.Join(root, "src", "runtime", "sub")
			must(t, os.Chmod(d, 0o777))
			return func() { must(t, os.Chmod(d, 0o755)) }
		},
		"file with a second hard link": func() func() {
			other := filepath.Join(tempDir(t), "other")
			if err := os.Link(deep, other); err != nil {
				t.Skipf("hard links unavailable: %v", err)
			}
			return func() { must(t, os.Remove(other)) }
		},
		"group-writable golang.org": func() func() {
			d := filepath.Join(mc, "golang.org")
			must(t, os.Chmod(d, 0o775))
			return func() { must(t, os.Chmod(d, 0o755)) }
		},
		"group-writable module cache root": func() func() {
			must(t, os.Chmod(mc, 0o775))
			return func() { must(t, os.Chmod(mc, 0o755)) }
		},
	} {
		undo := change()
		if got, err := find(mc, "go1.27.5"); !refused(err) {
			t.Errorf("%s: accepted %+v %v", name, got, err)
		}
		undo()
		if _, err := find(mc, "go1.27.5"); err != nil {
			t.Fatalf("%s: restored toolchain is refused: %v", name, err)
		}
	}
	// A link inside the tree.
	link := filepath.Join(root, "src", "runtime", "link.go")
	if err := os.Symlink(deep, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got, err := find(mc, "go1.27.5"); !refused(err) {
		t.Errorf("a link inside the toolchain: accepted %+v %v", got, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A tile or record that is not a plain file of the expected size is refused
// without reading it through: a link to a device that never ends would
// otherwise be read until memory runs out, a file of any size read whole.
func TestACacheFileThatIsNotAPlainSmallFileIsRefused(t *testing.T) {
	mc := tempDir(t)
	cached(t, mc, "go1.27.5")
	tile := gotoolchaintest.Tile(mc)
	original, err := os.ReadFile(tile)
	if err != nil {
		t.Fatal(err)
	}
	refusedWithin := func(why string) {
		t.Helper()
		done := make(chan error, 1)
		go func() { _, err := find(mc, "go1.27.5"); done <- err }()
		select {
		case err := <-done:
			if !refused(err) {
				t.Fatalf("%s: %v", why, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: the read did not end", why)
		}
	}
	must(t, os.Remove(tile))
	must(t, os.WriteFile(tile, bytes.Repeat([]byte{1}, 4<<20), 0o644))
	refusedWithin("oversized tile")
	must(t, os.Remove(tile))
	must(t, os.Mkdir(tile, 0o755))
	refusedWithin("tile is a directory")
	must(t, os.Remove(tile))
	if runtime.GOOS != "windows" {
		if err := os.Symlink("/dev/zero", tile); err == nil {
			refusedWithin("tile is a link to a device")
			must(t, os.Remove(tile))
		}
		lookup := gotoolchaintest.Lookup(mc, "golang.org/toolchain", "v0.0.1-go1.27.5."+runtime.GOOS+"-"+runtime.GOARCH)
		saved, err := os.ReadFile(lookup)
		must(t, err)
		must(t, os.Remove(lookup))
		if err := os.Symlink("/dev/zero", lookup); err == nil {
			must(t, os.WriteFile(tile, original, 0o644))
			refusedWithin("record is a link to a device")
			must(t, os.Remove(lookup))
		}
		must(t, os.WriteFile(lookup, saved, 0o644))
	}
	must(t, os.WriteFile(tile, original, 0o644))
	if _, err := find(mc, "go1.27.5"); err != nil {
		t.Fatalf("restored: %v", err)
	}
}

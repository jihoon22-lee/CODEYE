package govet

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// fakeModuleCache fills a module cache under a temporary directory with
// example.test/dep v1.0.0 through the go command from a file:// proxy (no
// network), and returns the cache and the go.sum lines the go command
// computed for it.
func fakeModuleCache(t *testing.T) (cache, sum string) {
	t.Helper()
	base := t.TempDir()
	proxy := filepath.Join(base, "proxy", "example.test", "dep", "@v")
	if err := os.MkdirAll(proxy, 0o700); err != nil {
		t.Fatal(err)
	}
	gomod := "module example.test/dep\n\ngo 1.22\n"
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(proxy, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("list", "v1.0.0\n")
	write("v1.0.0.info", `{"Version":"v1.0.0","Time":"2026-01-01T00:00:00Z"}`)
	write("v1.0.0.mod", gomod)
	zf, err := os.Create(filepath.Join(proxy, "v1.0.0.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, body := range map[string]string{"go.mod": gomod, "dep.go": "package dep\n\nfunc F() int { return 1 }\n"} {
		w, err := zw.Create("example.test/dep@v1.0.0/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}
	cache = filepath.Join(base, "cache")
	work := filepath.Join(base, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.test/w\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(base, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	goExe := newHandler(t, Config{}).resolvedGo
	r := (&executor.Executor{}).Run(context.Background(), executor.Spec{Executable: goExe, Args: []string{"mod", "download", "-json", "example.test/dep@v1.0.0"},
		WorkspaceRoot: work, Dir: work, TempParent: tmp, Timeout: 2 * time.Minute, Env: map[string]string{
			"PATH": filepath.Dir(goExe), "GOENV": "off", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "-modcacherw",
			"GOPROXY": "file://" + filepath.ToSlash(filepath.Join(base, "proxy")), "GOSUMDB": "off", "GOMODCACHE": cache,
			"GOCACHE": filepath.Join(base, "gocache"), "GOPATH": filepath.Join(base, "gopath"), "GOTELEMETRY": "off"}})
	if r.Status != executor.StatusExited || r.ExitCode == nil || *r.ExitCode != 0 {
		t.Fatalf("go mod download: %+v\n%s", r, r.Stderr.Data)
	}
	out := r.Stdout.Data
	var d struct{ Sum, GoModSum string }
	if err := json.Unmarshal(out, &d); err != nil || d.Sum == "" || d.GoModSum == "" {
		t.Fatalf("go mod download output %s: %v", out, err)
	}
	return cache, "example.test/dep v1.0.0 " + d.Sum + "\nexample.test/dep v1.0.0/go.mod " + d.GoModSum + "\n"
}

// A cache entry that is there but that the go command cannot use (a .mod it
// cannot read, a .mod that is a directory, an extracted module that is a
// file and no zip) makes go vet fail with "module lookup disabled". The
// go.sum also names an old go.mod-only version that really is absent, as
// most go.sum files do. The facts must record the unusable entry as
// missing, so repairing the cache changes the digest (a later run analyses),
// and the run may end unsupported only when the go command named the entry
// it had to look up; otherwise it stays failed/dependency_unavailable.
func TestRealVetUnusableCacheEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes and the cache layout checks are POSIX")
	}
	cache, sum := fakeModuleCache(t)
	old := "example.test/old v0.1.0/go.mod h1:" + strings.Repeat("A", 43) + "=\n"
	files := map[string]string{
		"go.mod":  "module example.test/m\n\ngo 1.22\n\nrequire example.test/dep v1.0.0\n",
		"go.sum":  sum + old,
		"main.go": "package main\n\nimport \"example.test/dep\"\n\nfunc main() { _ = dep.F() }\n",
	}
	download := filepath.Join(cache, "cache", "download", "example.test", "dep", "@v")
	modFile, dir, zipFile := filepath.Join(download, "v1.0.0.mod"), filepath.Join(cache, "example.test", "dep@v1.0.0"), filepath.Join(download, "v1.0.0.zip")
	h := newHandler(t, Config{GoModCache: cache})

	// The intact cache analyses.
	fx := newFixture(t, "", files, domain.Scope{})
	if res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]; res.Status != domain.TaskSucceeded {
		t.Fatalf("intact cache: %s/%s", res.Status, res.Reason)
	}
	intact := digestOf(t, factsOf(t, fx.Job, cache))

	cases := []struct {
		name           string
		break_, repair func(t *testing.T)
		entry          string // the go.sum version the facts must call missing
	}{
		{"mod unreadable", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root reads a file of mode 000")
			}
			must(t, os.Chmod(modFile, 0))
		}, func(t *testing.T) { must(t, os.Chmod(modFile, 0o644)) }, "v1.0.0/go.mod"},
		{"mod is a directory", func(t *testing.T) {
			must(t, os.Rename(modFile, modFile+".kept"))
			must(t, os.Mkdir(modFile, 0o700))
		}, func(t *testing.T) {
			must(t, os.Remove(modFile))
			must(t, os.Rename(modFile+".kept", modFile))
		}, "v1.0.0/go.mod"},
		{"module directory is a file and no zip", func(t *testing.T) {
			must(t, os.Rename(dir, dir+".kept"))
			must(t, os.WriteFile(dir, []byte("x"), 0o600))
			must(t, os.Rename(zipFile, zipFile+".kept"))
		}, func(t *testing.T) {
			must(t, os.Remove(dir))
			must(t, os.Rename(dir+".kept", dir))
			must(t, os.Rename(zipFile+".kept", zipFile))
		}, "v1.0.0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.break_(t)
			// The cases share one cache: repair it even when this case
			// stops early, so the next case starts from the intact cache.
			repaired := false
			defer func() {
				if !repaired {
					c.repair(t)
				}
			}()
			fx := newFixture(t, "", files, domain.Scope{})
			broken := factsOf(t, fx.Job, cache)
			gone := false
			for _, e := range broken.Entries {
				gone = gone || e.Path == "example.test/dep" && e.Version == c.entry && e.Missing
			}
			if !gone {
				t.Fatalf("an unusable entry is recorded as present: %+v", broken.Entries)
			}
			fx.Job.GoModuleFacts = map[string]string{".": digestOf(t, broken)}
			res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
			doc, _ := readDoc(t, res)
			var out [][]byte
			for _, e := range res.Executions {
				if e.Name == execList || e.Name == execVet {
					out = append(out, e.Result.Stdout.Data, e.Result.Stderr.Data)
				}
			}
			named := false
			for _, m := range NamedModules(out...) {
				named = named || m == [2]string{"example.test/dep", "v1.0.0"}
			}
			switch {
			case res.Status == domain.TaskFailed && res.Reason == ReasonDependency:
			case res.Status == domain.TaskUnsupported && res.Reason == ReasonModulesNotCached && named:
			default:
				t.Fatalf("%s/%s (named %v) failures %+v", res.Status, res.Reason, named, doc.StderrFailures)
			}
			t.Logf("%s: %s/%s, go named the module: %v", c.name, res.Status, res.Reason, named)
			c.repair(t)
			repaired = true
			if now := digestOf(t, factsOf(t, fx.Job, cache)); now == digestOf(t, broken) || now != intact {
				t.Fatal("the repaired cache does not change the recorded facts")
			}
		})
	}
}

// Only output that names the looked-up versions, all recorded missing,
// explains a failure.
func TestExplainedByMissing(t *testing.T) {
	f := OfflineModuleFacts{Entries: []OfflineModuleEntry{
		{Path: "example.test/a", Version: "v1.0.0", Missing: true},
		{Path: "example.test/a", Version: "v1.0.0/go.mod", Missing: false},
		{Path: "example.test/b", Version: "v2.0.0/go.mod", Missing: true},
		{Path: "example.test/c", Version: "v1.0.0", Missing: false},
	}}
	lookup := "main.go:3:8: module lookup disabled by GOPROXY=off\n"
	for name, c := range map[string]struct {
		out  string
		want bool
	}{
		"nothing named":     {lookup, false},
		"downloading a":     {"go: downloading example.test/a v1.0.0\n" + lookup, true},
		"go.mod line of b":  {"go: example.test/b@v2.0.0: module lookup disabled by GOPROXY=off\n", true},
		"c is cached":       {"go: downloading example.test/a v1.0.0\ngo: downloading example.test/c v1.0.0\n", false},
		"unknown version":   {"go: downloading example.test/a v1.0.1\n", false},
		"crlf line endings": {"go: downloading example.test/a v1.0.0\r\n", true},
	} {
		if got := f.ExplainedByMissing([]byte(c.out)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

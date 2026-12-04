package govet

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const (
	cmpGoMod = "module example.test/probe\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.6.0\n"
	cmpGoSum = "github.com/google/go-cmp v0.6.0 h1:ofyhxvXcZhMsU5ulbFiLKl/XBFqE1GSq7atu8tAmTRI=\ngithub.com/google/go-cmp v0.6.0/go.mod h1:17dUlkBOakJ0+DkrSSNjCkIjxS6bF9zb3elmeNGIjoY=\n"
	cmpMain  = "package main\n\nimport \"github.com/google/go-cmp/cmp\"\n\nfunc main() { _ = cmp.Equal(1, 2) }\n"
)

func touch(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func factsOf(t *testing.T, job analysis.Job, cache string) OfflineModuleFacts {
	t.Helper()
	f, err := ModuleFacts(job.Snapshot.SnapshotDir, includedFiles(job.Snapshot.Manifest), ".", cache)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func digestOf(t *testing.T, f OfflineModuleFacts) string {
	t.Helper()
	d, err := f.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The facts read go.sum from the snapshot and the cache's files, nothing
// else; a cache file that appears changes them.
func TestModuleFacts(t *testing.T) {
	sum := cmpGoSum + "github.com/BurntSushi/toml v1.4.0/go.mod h1:x=\n"
	fx := newFixture(t, "", map[string]string{"go.mod": cmpGoMod, "go.sum": sum, "main.go": cmpMain}, domain.Scope{})
	empty := factsOf(t, fx.Job, "")
	if empty.Cache || empty.GoSum == "" || len(empty.Entries) != 3 || empty.MissingModules() != 3 {
		t.Fatalf("no cache: %+v", empty)
	}
	cache := t.TempDir()
	none := factsOf(t, fx.Job, cache)
	if !none.Cache || none.MissingModules() != 3 || digestOf(t, none) == digestOf(t, empty) {
		t.Fatalf("empty cache: %+v", none)
	}
	// The case encoding of the cache: BurntSushi is stored as !burnt!sushi.
	touch(t, filepath.Join(cache, "cache", "download", "github.com", "!burnt!sushi", "toml", "@v", "v1.4.0.mod"))
	touch(t, filepath.Join(cache, "cache", "download", "github.com", "google", "go-cmp", "@v", "v0.6.0.mod"))
	partial := factsOf(t, fx.Job, cache)
	if partial.MissingModules() != 1 || digestOf(t, partial) == digestOf(t, none) {
		t.Fatalf("go.mod files cached: %+v", partial)
	}
	for _, e := range partial.Entries {
		if e.Missing != (e.Version == "v0.6.0") {
			t.Fatalf("entry %+v", e)
		}
	}
	// A module line needs a completely extracted module (the directory and
	// .ziphash, no .partial) or the zip.
	download := filepath.Join(cache, "cache", "download", "github.com", "google", "go-cmp", "@v")
	if err := os.MkdirAll(filepath.Join(cache, "github.com", "google", "go-cmp@v0.6.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if f := factsOf(t, fx.Job, cache); f.MissingModules() != 1 {
		t.Fatalf("a directory without .ziphash is not extracted: %+v", f)
	}
	touch(t, filepath.Join(download, "v0.6.0.ziphash"))
	touch(t, filepath.Join(download, "v0.6.0.partial"))
	partialDir := factsOf(t, fx.Job, cache)
	if partialDir.MissingModules() != 1 {
		t.Fatalf("a .partial extraction is not usable: %+v", partialDir)
	}
	if err := os.Remove(filepath.Join(download, "v0.6.0.partial")); err != nil {
		t.Fatal(err)
	}
	full := factsOf(t, fx.Job, cache)
	if full.MissingModules() != 0 || digestOf(t, full) == digestOf(t, partialDir) {
		t.Fatalf("everything cached: %+v", full)
	}
	if err := os.RemoveAll(filepath.Join(cache, "github.com", "google", "go-cmp@v0.6.0")); err != nil {
		t.Fatal(err)
	}
	touch(t, filepath.Join(download, "v0.6.0.zip"))
	zipOnly := factsOf(t, fx.Job, cache)
	if zipOnly.MissingModules() != 0 {
		t.Fatalf("the zip alone is usable: %+v", zipOnly)
	}
	if again := factsOf(t, fx.Job, cache); digestOf(t, again) != digestOf(t, zipOnly) || digestOf(t, zipOnly) == digestOf(t, full) {
		t.Fatal("facts are not stable, or miss a change of the cache")
	}

	// A module with vendor/modules.txt reads the vendor directory.
	vendored := newFixture(t, "", map[string]string{"go.mod": cmpGoMod, "go.sum": cmpGoSum, "vendor/modules.txt": "# github.com/google/go-cmp v0.6.0\n", "main.go": cmpMain}, domain.Scope{})
	if v := factsOf(t, vendored.Job, ""); !v.Vendor || len(v.Entries) != 0 || v.MissingModules() != 0 {
		t.Fatalf("vendor: %+v", v)
	}
	// No go.sum: nothing is named.
	bare := newFixture(t, "", map[string]string{"go.mod": cmpGoMod, "main.go": cmpMain}, domain.Scope{})
	if b := factsOf(t, bare.Job, ""); b.GoSum != "" || len(b.Entries) != 0 {
		t.Fatalf("no go.sum: %+v", b)
	}
	// A go.sum that is not the manifest's is an error (no facts, no skip).
	changed := map[string]source.Entry{}
	for p, e := range includedFiles(fx.Job.Snapshot.Manifest) {
		if p == "go.sum" {
			e.SHA256 = strings.Repeat("0", 64)
		}
		changed[p] = e
	}
	if _, err := ModuleFacts(fx.Job.Snapshot.SnapshotDir, changed, ".", ""); err == nil {
		t.Fatal("a go.sum that differs from the manifest gave facts")
	}
	// Path elements that would leave the cache are never looked up.
	for _, bad := range []string{"", "../x", "/abs", "a!b", `a\b`} {
		if escapeModule(bad) != "" {
			t.Fatalf("escapeModule(%q) = %q", bad, escapeModule(bad))
		}
	}
	all, err := AttemptModuleFacts(fx.Job.Snapshot, domain.Scope{}, cache)
	if err != nil || len(all) != 1 || all[0].Module != "." {
		t.Fatalf("attempt facts %+v %v", all, err)
	}
}

// TC-731 at the handler: go vet ends unsupported/go_modules_not_cached only
// when the job does not fetch, the facts were recorded with the inputs, the
// cache is still in that state and every dependency error is a disabled
// lookup. Every other case stays failed/dependency_unavailable.
func TestRealVetModulesNotCached(t *testing.T) {
	files := map[string]string{"go.mod": cmpGoMod, "go.sum": cmpGoSum, "main.go": cmpMain, "clean/c.go": fixClean}
	// go.sum names another missing module but not the one main.go needs:
	// "missing go.sum entry" is the source's, not the cache's.
	noEntry := map[string]string{"go.mod": cmpGoMod, "go.sum": "github.com/BurntSushi/toml v1.4.0/go.mod h1:x=\n", "main.go": cmpMain}
	cases := []struct {
		name       string
		files      map[string]string
		depRoot    bool
		fetch      bool
		record     func(t *testing.T, job analysis.Job) map[string]string
		status     domain.TaskStatus
		reason     string
		stderrHint string
	}{
		{"recorded facts, fetching off", files, false, false, recordFacts, domain.TaskUnsupported, ReasonModulesNotCached, "module lookup disabled"},
		{"node cannot fetch", files, false, true, recordFacts, domain.TaskUnsupported, ReasonModulesNotCached, ""},
		{"fetch switched on", files, true, true, recordFacts, domain.TaskFailed, ReasonDependency, ""},
		{"no recorded facts", files, false, false, func(*testing.T, analysis.Job) map[string]string { return nil }, domain.TaskFailed, ReasonDependency, ""},
		{"cache changed since", files, false, false, func(*testing.T, analysis.Job) map[string]string {
			return map[string]string{".": strings.Repeat("0", 64)}
		}, domain.TaskFailed, ReasonDependency, ""},
		{"missing go.sum entry", noEntry, false, false, recordFacts, domain.TaskFailed, ReasonDependency, "missing go.sum entry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := Config{}
			if c.depRoot {
				cfg.DependencyCacheRoot = t.TempDir()
			}
			h := newHandler(t, cfg)
			fx := newFixture(t, "", c.files, domain.Scope{})
			fx.Job.AllowDependencyFetch = c.fetch
			fx.Job.GoModuleFacts = c.record(t, fx.Job)
			res := runAll(t, h, fx.Job, &mutatingRunner{inner: &executor.Executor{}})["go-vet"]
			doc, _ := readDoc(t, res)
			if res.Status != c.status || res.Reason != c.reason || doc.Outcome.TaskStatus != c.status || *doc.Outcome.Reason != c.reason {
				t.Fatalf("status %s/%s, document %+v, failures %+v", res.Status, res.Reason, doc.Outcome, doc.StderrFailures)
			}
			if c.stderrHint != "" && !slices.ContainsFunc(doc.StderrFailures, func(f StderrFailure) bool { return strings.Contains(f.Message, c.stderrHint) }) {
				t.Fatalf("stderr failures %+v", doc.StderrFailures)
			}
			// Not run is never passed: the package that needs the module stays
			// dependency_unavailable and the document is no clean parse.
			for _, p := range doc.Inventory {
				if p.Dir == "." && p.State != PackageDependencyUnavailable {
					t.Fatalf("main package %+v", p)
				}
			}
			if doc.Parse.OK || doc.Outcome.ExitClass != ExitConfigurationError {
				t.Fatalf("parse ok %v, exit class %s", doc.Parse.OK, doc.Outcome.ExitClass)
			}
		})
	}
}

func recordFacts(t *testing.T, job analysis.Job) map[string]string {
	t.Helper()
	return map[string]string{".": digestOf(t, factsOf(t, job, ""))}
}

func TestIsLookupDisabled(t *testing.T) {
	for s, want := range map[string]bool{
		"main.go:3:8: module lookup disabled by GOPROXY=off":                                        true,
		"cannot find module providing package x: import lookup disabled by -mod=readonly":           true,
		"missing go.sum entry for module providing package x; module lookup disabled":               false,
		"verifying module: github.com/a/b@v1.0.0: module lookup disabled by GOPROXY=off":            false,
		"no required module provides package x; to add it:\n\tgo get x":                             false,
		"go: inconsistent vendoring in /w:":                                                         false,
		"go: github.com/google/go-cmp@v0.6.0: missing go.sum entry for go.mod file; to add it: ...": false,
	} {
		if IsLookupDisabled(s) != want {
			t.Errorf("IsLookupDisabled(%q) = %v", s, !want)
		}
	}
	list := func(stdout, stderr string) *executor.Result {
		return &executor.Result{Stdout: executor.Stream{Data: []byte(stdout)}, Stderr: executor.Stream{Data: []byte(stderr)}}
	}
	lookup := `{"ImportPath":"m","DepsErrors":[{"Err":"module lookup disabled by GOPROXY=off"}]}`
	if !ListLookupDisabledOnly(list(lookup, "go: downloading github.com/google/go-cmp v0.6.0\n")) {
		t.Fatal("lookup-only list not recognised")
	}
	for _, r := range []*executor.Result{
		list(`{"ImportPath":"m"}`, ""),
		list(lookup, "go: github.com/x@v1: missing go.sum entry for go.mod file\n"),
		list(lookup+`{"ImportPath":"n","Error":{"Err":"go.mod requires go >= 1.99 (running go 1.27; GOTOOLCHAIN=local)"}}`, ""),
		list(lookup+"garbage", ""),
		{Stdout: executor.Stream{Data: []byte(lookup), Truncated: true}},
		nil,
	} {
		if ListLookupDisabledOnly(r) {
			t.Fatalf("list %+v taken for a disabled lookup only", r)
		}
	}
}

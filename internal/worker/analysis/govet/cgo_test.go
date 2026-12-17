package govet

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// cgoFiles is a module like the owner project the cgo pass answers: lib
// defines Error only in its file that imports "C" (a !cgo stub keeps the
// package compiling without cgo), app uses lib.Error, so app does not
// type-check with cgo off. Only libc headers are needed.
func cgoFiles() map[string]string {
	return map[string]string{
		"go.mod": "module example.test/cgofx\n\ngo 1.22\n",
		"lib/lib.go": "package lib\n\n/*\n#include <stdlib.h>\nstatic int twice(int x) { return 2 * x; }\n*/\nimport \"C\"\n\nimport \"fmt\"\n\n" +
			"// Error exists only with cgo.\ntype Error struct{ Code int }\n\nfunc Twice(s string) int {\n\tfmt.Printf(\"%d\\n\", s)\n\treturn int(C.twice(C.int(len(s))))\n}\n",
		"lib/stub.go": "//go:build !cgo\n\npackage lib\n\nfunc Twice(s string) int { return 2 * len(s) }\n",
		"app/app.go":  "package app\n\nimport (\n\t\"fmt\"\n\n\t\"example.test/cgofx/lib\"\n)\n\nfunc Use() error {\n\tvar e lib.Error\n\tfmt.Printf(\"%d\\n\", \"app\")\n\t_ = e\n\treturn nil\n}\n",
	}
}

// cgoToolPath is the operator tool path the real cgo tests use; a test that
// needs a C compiler skips without one (CODEYE_TEST_TOOLPATH, as the Rust
// pack's linker tests).
func cgoToolPath() string {
	if p, ok := os.LookupEnv("CODEYE_TEST_TOOLPATH"); ok {
		return p
	}
	return "/usr/bin:/bin"
}

func requireCC(t *testing.T) {
	t.Helper()
	if findCgoTools(cgoToolPath()).cc == "" {
		t.Skip("no cc in the test tool path (CODEYE_TEST_TOOLPATH): the cgo pass cannot run")
	}
}

func execNames(doc Document) string {
	var names []string
	for _, e := range doc.Executions {
		names = append(names, e.Name)
	}
	return strings.Join(names, ",")
}

// TC-1496: with the repository-code grant and a C compiler, the packages
// the run without cgo left out are listed, probed and vetted with cgo on.
// The task succeeds over every package, the diagnostic in the file that
// imports "C" points at its source line, and nothing names a cache or node
// path.
func TestRealVetCgoPass(t *testing.T) {
	requireCC(t)
	fx := newFixture(t, "", cgoFiles(), domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	h := newHandler(t, Config{ToolPath: cgoToolPath()})
	res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
	doc, raw := readDoc(t, res)
	if res.Status != domain.TaskSucceeded || !contains(res.Limitations, LimCgoEnabled) || contains(res.Limitations, LimCgoDisabled) || contains(res.Limitations, LimPackagesNotAnalyzed) {
		t.Fatalf("status %s/%s %v %+v", res.Status, res.Reason, res.Limitations, doc.StderrFailures)
	}
	if got := execNames(doc); got != "go.version,go.modedit,go.list,go.vet,go.list.compiled,go.list.cgo,go.list.compiled.cgo,go.vet.split" {
		t.Fatalf("executions %s", got)
	}
	for _, e := range doc.Executions {
		if e.Status != executor.StatusExited || e.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("execution %+v", e)
		}
	}
	lines := map[string]int{}
	for _, o := range doc.Observations {
		if o.Location == nil {
			t.Fatalf("unresolved observation %+v", o)
		}
		lines[o.Location.Path] = o.Location.StartLine
	}
	if !reflect.DeepEqual(lines, map[string]int{"lib/lib.go": 15, "app/app.go": 11}) {
		t.Fatalf("observation lines %v", lines)
	}
	for _, p := range doc.Inventory {
		if p.Dir == "lib" && (!reflect.DeepEqual(p.GoFiles, []string{"lib/lib.go"}) || !reflect.DeepEqual(p.IgnoredGoFiles, []string{"lib/stub.go"})) {
			t.Fatalf("lib inventory follows the cgo list: %+v", p)
		}
	}
	if doc.Coverage.UnitsNotAnalyzed != nil || doc.Coverage.ProcessedGoFiles == nil || *doc.Coverage.ProcessedGoFiles != 2 {
		t.Fatalf("coverage %+v", doc.Coverage)
	}
	assertNoNodePaths(t, raw, fx.Job.Snapshot.WorkspaceDir, fx.Job.Scratch)
	if strings.Contains(string(raw), "go-build") || strings.Contains(string(raw), "_cgo_") {
		t.Fatal("the document names a cgo work or cache file")
	}
	// The cgo executions had cgo on and the tool path on PATH; the first
	// ones had neither.
	for _, e := range res.Executions {
		cgo := strings.HasSuffix(e.Name, ".cgo") || e.Name == execVetSplit
		if cgo != slices.Contains(e.Result.Command.EnvKeys, "CC") {
			t.Fatalf("%s env keys %v", e.Name, e.Result.Command.EnvKeys)
		}
	}
}

// TC-1497: without the grant, or without a C compiler, cgo is not tried:
// the A155 second run stands (here: nothing compiles, so the task fails as
// before) and the task names what was missing.
func TestRealVetCgoNotTried(t *testing.T) {
	for _, c := range []struct {
		name     string
		allow    bool
		toolPath string
		want     string
	}{
		{"no grant", false, cgoToolPath(), LimCgoNotAllowed},
		{"no compiler", true, "", LimCgoCompilerUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := cgoFiles()
			files["d/d.go"] = "package d\n\nfunc D() int { return 1 }\n"
			fx := newFixture(t, "", files, domain.Scope{})
			fx.Job.AllowRepositoryCode = c.allow
			h := newHandler(t, Config{ToolPath: c.toolPath})
			res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
			doc, _ := readDoc(t, res)
			if res.Status != domain.TaskSucceeded || !contains(res.Limitations, c.want) || !contains(res.Limitations, LimCgoDisabled) || !contains(res.Limitations, LimPackagesNotAnalyzed) {
				t.Fatalf("status %s/%s %v", res.Status, res.Reason, res.Limitations)
			}
			if got := execNames(doc); got != "go.version,go.modedit,go.list,go.vet,go.list.compiled,go.vet.split" {
				t.Fatalf("executions %s", got)
			}
			for _, e := range res.Executions {
				if strings.Contains(e.Name, "cgo") {
					t.Fatalf("cgo ran: %s", e.Name)
				}
			}
			if stateOf(doc, "app") != PackageFailedTypecheck || stateOf(doc, "lib") != PackageAnalyzedClean {
				t.Fatalf("states app=%s lib=%s", stateOf(doc, "app"), stateOf(doc, "lib"))
			}
		})
	}
}

// TC-1498: a package whose C header is missing fails only with cgo on. It
// is left out of the cgo run as failed_typecheck with the compiler's
// message, and every other package is analyzed with cgo on.
func TestRealVetCgoMissingHeader(t *testing.T) {
	requireCC(t)
	files := cgoFiles()
	files["hdr/hdr.go"] = "package hdr\n\n// #include <codeye_no_such_header.h>\nimport \"C\"\n\nfunc H() int { return int(C.nothing) }\n"
	fx := newFixture(t, "", files, domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	h := newHandler(t, Config{ToolPath: cgoToolPath()})
	res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
	doc, _ := readDoc(t, res)
	if res.Status != domain.TaskSucceeded || !contains(res.Limitations, LimCgoEnabled) || !contains(res.Limitations, LimPackagesNotAnalyzed) {
		t.Fatalf("status %s/%s %v", res.Status, res.Reason, res.Limitations)
	}
	for dir, want := range map[string]string{"app": PackageAnalyzedWithFindings, "lib": PackageAnalyzedWithFindings, "hdr": PackageFailedTypecheck} {
		if got := stateOf(doc, dir); got != want {
			t.Fatalf("%s state %q, want %q", dir, got, want)
		}
	}
	want := []UnitGap{{Unit: "example.test/cgofx/hdr", Path: "hdr", Scope: GapScopePackage, Reason: GapFailedTypecheck}}
	if !reflect.DeepEqual(doc.Coverage.UnitsNotAnalyzed, want) {
		t.Fatalf("units %+v", doc.Coverage.UnitsNotAnalyzed)
	}
	for _, p := range doc.Inventory {
		if p.Dir == "hdr" && !strings.Contains(strings.Join(p.Errors, "\n"), "codeye_no_such_header.h") {
			t.Fatalf("hdr errors %v", p.Errors)
		}
	}
}

// TC-1499: a test file that uses a name only cgo defines is analyzed with
// cgo on (the package gains its tests). A test file that imports "C"
// itself is refused by the go command in both build contexts ("use of cgo
// in test not supported"): that is no type error, so go vet fails as
// before and no cgo runs. Cgo that does not analyze more is not used: a
// tie keeps cgo off.
func TestRealVetCgoTestFiles(t *testing.T) {
	requireCC(t)
	h := newHandler(t, Config{ToolPath: cgoToolPath()})
	files := cgoFiles()
	delete(files, "app/app.go")
	files["only/only.go"] = "package only\n\nfunc R() int { return 1 }\n"
	files["only/only_test.go"] = "package only\n\nimport (\n\t\"testing\"\n\n\t\"example.test/cgofx/lib\"\n)\n\nfunc TestR(t *testing.T) { _ = lib.Error{} }\n"
	fx := newFixture(t, "", files, domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	res := runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
	doc, _ := readDoc(t, res)
	if res.Status != domain.TaskSucceeded || !contains(res.Limitations, LimCgoEnabled) || contains(res.Limitations, LimPackageTestsNotAnalyzed) || doc.Coverage.UnitsNotAnalyzed != nil {
		t.Fatalf("test file with a cgo name: %s/%s %v", res.Status, res.Reason, res.Limitations)
	}

	files = cgoFiles()
	delete(files, "app/app.go")
	files["own/own.go"] = "package own\n\nfunc R() int { return 1 }\n"
	files["own/own_test.go"] = "package own\n\n// #include <stdlib.h>\nimport \"C\"\n\nimport \"testing\"\n\nfunc TestR(t *testing.T) {}\n"
	fx = newFixture(t, "", files, domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	res = runAll(t, h, fx.Job, &executor.Executor{})["go-vet"]
	doc, _ = readDoc(t, res)
	if res.Status != domain.TaskFailed || res.Reason != ReasonVetFailed || !contains(res.Limitations, LimCgoDisabled) || strings.Contains(execNames(doc), "cgo") || strings.Contains(execNames(doc), "split") {
		t.Fatalf("test file importing C: %s/%s %v %s", res.Status, res.Reason, res.Limitations, execNames(doc))
	}

	// Both build contexts analyze one package: the one without cgo stays.
	tie := Split{Full: []string{"a"}, Failed: map[string]string{"b": GapFailedTypecheck}}
	if Better(tie, tie) || !Better(Split{Full: []string{"a", "b"}}, tie) || !Better(Split{Full: []string{"a"}}, Split{NoTests: []string{"a"}}) {
		t.Fatal("Better")
	}
}

// TC-1500: the cgo environment is explicit: CGO_ENABLED=1, CC (and CXX,
// PKG_CONFIG when found) as absolute tool path entries, PATH the go
// binary's directory and the tool path, no CGO_*FLAGS or allow-lists, and
// the rest of the analyzer environment unchanged. A cgo execution that
// times out with its cleanup confirmed leaves the A155 result in place; an
// uncertain cleanup still decides the task.
func TestCgoEnvironmentAndFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		if findCgoTools(`C:\Windows`).cc != "" {
			t.Fatal("cgo is not tried on Windows")
		}
		return
	}
	dir := t.TempDir()
	for _, name := range []string{"cc", "pkg-config", "ar"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h := newHandler(t, Config{ToolPath: "relative:" + dir + ":" + dir})
	base := h.Env("/c", "/p", "/m")
	env := h.CgoEnv(base)
	if env["CGO_ENABLED"] != "1" || env["CC"] != filepath.Join(dir, "cc") || env["PKG_CONFIG"] != filepath.Join(dir, "pkg-config") || env["CXX"] != "" ||
		env["PATH"] != filepath.Dir(h.ResolvedGo())+string(os.PathListSeparator)+dir || base["CGO_ENABLED"] != "0" {
		t.Fatalf("cgo env %v", env)
	}
	for k := range env {
		if strings.HasPrefix(k, "CGO_") && k != "CGO_ENABLED" || strings.HasPrefix(k, "PKG_CONFIG_") {
			t.Fatalf("unexpected %s", k)
		}
		if _, ok := base[k]; !ok && k != "CC" && k != "PKG_CONFIG" {
			t.Fatalf("new key %s", k)
		}
	}
	if (&Handler{}).CgoBlocked(analysis.Job{AllowRepositoryCode: true}) != LimCgoCompilerUnavailable || h.CgoBlocked(analysis.Job{}) != LimCgoNotAllowed || h.CgoBlocked(analysis.Job{AllowRepositoryCode: true}) != "" {
		t.Fatal("CgoBlocked")
	}

	requireCC(t)
	real := newHandler(t, Config{ToolPath: cgoToolPath()})
	for _, c := range []struct {
		name    string
		cleanup executor.Cleanup
		status  string
		reason  string
	}{
		{"timeout", executor.CleanupConfirmed, string(domain.TaskSucceeded), ""},
		{"uncertain", executor.CleanupUncertain, string(domain.TaskFailed), ReasonCleanupUncertain},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := cgoFiles()
			files["d/d.go"] = "package d\n\nfunc D() int { return 1 }\n"
			fx := newFixture(t, "", files, domain.Scope{})
			fx.Job.AllowRepositoryCode = true
			runner := &mutatingRunner{inner: &executor.Executor{}, mutate: func(sub string, r *executor.Result) {
				if sub == "list" && slices.Contains(r.Command.EnvKeys, "CC") && slices.Contains(r.Command.Argv, "-export") {
					r.Status, r.ExitCode, r.Cleanup = executor.StatusTimedOut, nil, c.cleanup
				}
			}}
			res := runAll(t, real, fx.Job, runner)["go-vet"]
			doc, _ := readDoc(t, res)
			if string(res.Status) != c.status || res.Reason != c.reason {
				t.Fatalf("status %s/%s %v", res.Status, res.Reason, res.Limitations)
			}
			if c.reason == "" && (!contains(res.Limitations, LimCgoNotUsed) || strings.Contains(execNames(doc), "cgo") || stateOf(doc, "d") != PackageAnalyzedClean) {
				t.Fatalf("fallback %v %s", res.Limitations, execNames(doc))
			}
			names := ""
			for _, e := range res.Executions {
				names += e.Name + ","
			}
			if !strings.Contains(names, ExecCompiledCgo) {
				t.Fatalf("the task's record keeps the cgo probe: %s", names)
			}
		})
	}
}

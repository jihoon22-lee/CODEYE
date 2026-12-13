package errcheck

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// splitFiles: good and only discard an error each, bad does not
// type-check, user imports bad, and only's test file names a symbol that
// exists only with cgo.
func splitFiles() map[string]string {
	return map[string]string{
		"go.mod":            "module example.org/check\n\ngo 1.22\n",
		"good/good.go":      "package good\n\nimport \"os\"\n\nfunc Clean(p string) { os.Remove(p) }\n",
		"bad/bad.go":        "package bad\n\nfunc F() int { return \"s\" }\n",
		"user/user.go":      "package user\n\nimport \"example.org/check/bad\"\n\nfunc G() int { return bad.F() }\n",
		"only/only.go":      "package only\n\nimport \"os\"\n\nfunc R(p string) { os.Remove(p) }\n",
		"only/only_test.go": "package only\n\nimport \"testing\"\n\nfunc TestR(t *testing.T) { _ = onlyWithCgo }\n",
	}
}

// splitCheck runs go for real and answers errcheck the way errcheck
// v1.30.0 does on this fixture (measured with go1.27.4): the first run
// stops at the package that does not type-check, the second reports the
// discarded errors of the packages it was given.
type splitCheck struct {
	real  executor.Runner
	exe   string
	specs *[]executor.Spec
}

func (f splitCheck) Run(ctx context.Context, spec executor.Spec) executor.Result {
	if spec.Executable != f.exe {
		return f.real.Run(ctx, spec)
	}
	*f.specs = append(*f.specs, spec)
	code := 2
	res := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Containment: executor.ContainmentNone,
		Command: executor.CommandRecord{Executable: spec.Executable, Argv: append([]string{spec.Executable}, spec.Args...), Dir: analysis.RedactedMarker, EnvKeys: []string{}}}
	switch {
	case len(spec.Args) == 1 && spec.Args[0] == "-version":
		code = 0
		res.Stdout.Data = []byte("errcheck v1.30.0\n")
	case slices.Contains(spec.Args, "./..."):
		res.Stderr.Data = []byte("error: failed to check packages: errors while loading package example.org/check/bad: [bad/bad.go:3:23: cannot use \"s\" (untyped string constant) as int value in return statement]\n")
	default:
		code = 1
		res.Stdout.Data = []byte(filepath.Join(spec.Dir, "good", "good.go") + ":5:31:\tos.Remove(p)\n" + filepath.Join(spec.Dir, "only", "only.go") + ":5:27:\tos.Remove(p)\n")
	}
	res.Stdout.TotalBytes, res.Stderr.TotalBytes = int64(len(res.Stdout.Data)), int64(len(res.Stderr.Data))
	return res
}

// TC-1340: errcheck stops at the first package that does not type-check.
// The compile probe classifies the packages, the go list and errcheck run
// again on the ones that compile (only's test file deleted through a go
// build overlay named in GOFLAGS, never in the argv), and the task
// succeeds with the left-out packages in coverage.units_not_analyzed.
func TestSplitChecksThePackagesThatCompile(t *testing.T) {
	a, runner, specs := splitAnalyzer(t)
	f := packtest.NewFixture(t, "", splitFiles(), domain.Scope{Kind: "full"})
	r := packtest.RunTask(t, a, f.Job, Name, runner)
	if r.Status != domain.TaskSucceeded || !slices.Contains(r.Limitations, govet.LimPackagesNotAnalyzed) || !slices.Contains(r.Limitations, govet.LimPackageTestsNotAnalyzed) {
		t.Fatalf("status %s/%s, limits %v", r.Status, r.Reason, r.Limitations)
	}
	d, _ := packtest.ReadEnvelope(t, f.Job, r, "CODEYE_ERRCHECK_DUMP")
	var names []string
	for _, e := range d.Executions {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"go.modedit", "go.list", execCheck, govet.ExecCompiled, execListSplit, execCheckSplit}) {
		t.Fatalf("executions %v", names)
	}
	var paths []string
	for _, o := range d.Observations {
		if o.RawRef.Execution != execCheckSplit || o.Path == nil {
			t.Fatalf("observation %+v", o)
		}
		paths = append(paths, *o.Path)
	}
	if !slices.Equal(paths, []string{"good/good.go", "only/only.go"}) {
		t.Fatalf("observations at %v", paths)
	}
	if !slices.Equal(d.Coverage.ProcessedPaths, []string{"good/good.go", "only/only.go"}) {
		t.Fatalf("processed %v", d.Coverage.ProcessedPaths)
	}
	want := []obsdoc.UnitGap{
		{Unit: "example.org/check/bad", Path: "bad", Scope: obsdoc.UnitScopeWhole, Reason: govet.GapFailedTypecheck},
		{Unit: "example.org/check/user", Path: "user", Scope: obsdoc.UnitScopeWhole, Reason: govet.GapImportsFailedPackage},
		{Unit: "example.org/check/only", Path: "only", Scope: obsdoc.UnitScopeTestFiles, Reason: govet.GapTestsFailedTypecheck},
	}
	if !slices.Equal(d.Coverage.UnitsNotAnalyzed, want) {
		t.Fatalf("units not analyzed %+v", d.Coverage.UnitsNotAnalyzed)
	}
	if len(*specs) > 0 {
		last := (*specs)[len(*specs)-1]
		if !strings.HasPrefix(last.Env["GOFLAGS"], "-overlay=") || slices.ContainsFunc(last.Args, func(a string) bool { return strings.Contains(a, "overlay") }) ||
			!slices.Equal(last.Args, []string{"-mod=readonly", "example.org/check/good", "example.org/check/only"}) {
			t.Fatalf("second run env %q args %v", last.Env["GOFLAGS"], last.Args)
		}
	}
}

// TC-1340: when no package compiles nothing is checked again and the task
// stays failed/errcheck_packages_unavailable.
func TestSplitNothingCompiles(t *testing.T) {
	a, runner, _ := splitAnalyzer(t)
	files := map[string]string{"go.mod": splitFiles()["go.mod"], "bad/bad.go": splitFiles()["bad/bad.go"]}
	f := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
	r := packtest.RunTask(t, a, f.Job, Name, runner)
	if r.Status != domain.TaskFailed || r.Reason != "errcheck_packages_unavailable" || slices.Contains(r.Limitations, govet.LimPackagesNotAnalyzed) {
		t.Fatalf("status %s/%s, limits %v", r.Status, r.Reason, r.Limitations)
	}
	d, _ := packtest.ReadEnvelope(t, f.Job, r, "CODEYE_ERRCHECK_DUMP")
	var names []string
	for _, e := range d.Executions {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"go.modedit", "go.list", execCheck, govet.ExecCompiled}) || d.Coverage.UnitsNotAnalyzed != nil {
		t.Fatalf("executions %v, units not analyzed %+v", names, d.Coverage.UnitsNotAnalyzed)
	}
}

// splitAnalyzer is errcheck with the real tool when CODEYE_TEST_ERRCHECK
// names it, otherwise with splitCheck answering for it.
func splitAnalyzer(t *testing.T) (*Analyzer, executor.Runner, *[]executor.Spec) {
	t.Helper()
	exe := os.Getenv("CODEYE_TEST_ERRCHECK")
	specs := &[]executor.Spec{}
	var runner executor.Runner = &executor.Executor{}
	if exe == "" {
		exe = filepath.Join(t.TempDir(), "errcheck")
		if err := os.WriteFile(exe, []byte("not executed\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		runner = splitCheck{real: runner, exe: exe, specs: specs}
	}
	g, err := govet.New(govet.Config{GoExecutable: packtest.GoExecutable(t)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(exe, g)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return a, runner, specs
}

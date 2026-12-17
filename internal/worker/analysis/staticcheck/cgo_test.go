package staticcheck

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// cgoFiles: lib defines Error only in its file that imports "C" (a !cgo
// stub keeps it compiling without cgo) and has an SA4006 in that file and
// an unused function in each of its files; app uses lib.Error. Only libc
// headers are needed.
func cgoFiles() map[string]string {
	return map[string]string{
		"go.mod": fixGoMod,
		"lib/lib.go": "package lib\n\n// #include <stdlib.h>\nimport \"C\"\n\nimport \"strconv\"\n\n// Error exists only with cgo.\ntype Error struct{ Code int }\n\n" +
			"func Parse(s string) int {\n\tn, err := strconv.Atoi(s)\n\tn, err = strconv.Atoi(s + \"0\")\n\t_ = err\n\treturn n + int(C.abs(1))\n}\n\nfunc unusedInCgoFile() {}\n",
		"lib/plain.go": "package lib\n\nfunc unusedInPlainFile() {}\n",
		"lib/stub.go":  "//go:build !cgo\n\npackage lib\n\nfunc Parse(s string) int { return len(s) }\n",
		"app/app.go":   "package app\n\nimport \"example.test/sc/lib\"\n\n// Use uses a name only cgo defines.\nfunc Use() error {\n\tvar e lib.Error\n\t_ = e\n\treturn nil\n}\n",
	}
}

func cgoToolPath() string {
	if p, ok := os.LookupEnv("CODEYE_TEST_TOOLPATH"); ok {
		return p
	}
	return "/usr/bin:/bin"
}

// TC-1501: Staticcheck's cgo pass. With the grant and a C compiler the
// left-out package is checked with cgo on: the task succeeds over both
// packages, target property cgo_enabled is "1", the SA4006 in the file that
// imports "C" points at its source line, U1000 is reported in the plain
// file but not in the cgo file (limitation unused_not_reported_in_cgo_files),
// and the probe's messages are no tool error. Without the grant the A155
// run stands and the task records cgo_not_allowed.
func TestRealStaticcheckCgoPass(t *testing.T) {
	exe := testStaticcheck(t)
	goh, err := govet.New(govet.Config{GoExecutable: packtest.GoExecutable(t), ToolPath: cgoToolPath()})
	if err != nil {
		t.Fatal(err)
	}
	if goh.CCompiler() == "" {
		t.Skip("no cc in the test tool path (CODEYE_TEST_TOOLPATH): the cgo pass cannot run")
	}
	a, err := New(Config{Executable: exe, Go: goh})
	if err != nil {
		t.Fatal(err)
	}
	fx := newFixture(t, "", cgoFiles(), domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	res := packtest.RunTask(t, a, fx.Job, "staticcheck", &executor.Executor{})
	doc, raw := readEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, govet.LimCgoEnabled) || slices.Contains(res.Limitations, govet.LimCgoDisabled) ||
		!slices.Contains(res.Limitations, LimUnusedNotReportedInCgoFiles) || doc.Target.Properties["cgo_enabled"] != "1" {
		t.Fatalf("status %s/%s %v %+v %v", res.Status, res.Reason, res.Limitations, doc.ToolErrors, doc.Target.Properties)
	}
	var names []string
	for _, e := range doc.Executions {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "go.version,staticcheck.version,go.modedit,go.list,staticcheck.check,go.list.compiled,go.list.cgo,go.list.compiled.cgo,staticcheck.split" {
		t.Fatalf("executions %v", names)
	}
	got := map[string]int{}
	for _, o := range doc.Observations {
		if o.Location == nil {
			t.Fatalf("unresolved %+v", o)
		}
		got[o.RuleID+" "+o.Location.Path] = o.Location.StartLine
	}
	if !reflect.DeepEqual(got, map[string]int{"SA4006 lib/lib.go": 12, "U1000 lib/plain.go": 3}) {
		t.Fatalf("observations %v", got)
	}
	if len(doc.ToolErrors) != 0 || doc.Coverage.UnitsNotAnalyzed != nil {
		t.Fatalf("tool errors %+v units %+v", doc.ToolErrors, doc.Coverage.UnitsNotAnalyzed)
	}
	if strings.Contains(string(raw), fx.Job.Snapshot.WorkspaceDir) || strings.Contains(string(raw), "go-build") {
		t.Fatal("node or cache path in the envelope")
	}

	fx = newFixture(t, "", cgoFiles(), domain.Scope{})
	res = packtest.RunTask(t, a, fx.Job, "staticcheck", &executor.Executor{})
	doc, _ = readEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, govet.LimCgoNotAllowed) || doc.Target.Properties["cgo_enabled"] != "0" {
		t.Fatalf("without the grant %s/%s %v", res.Status, res.Reason, res.Limitations)
	}
	for _, e := range res.Executions {
		if strings.Contains(e.Name, "cgo") {
			t.Fatalf("cgo ran without the grant: %s", e.Name)
		}
	}
}

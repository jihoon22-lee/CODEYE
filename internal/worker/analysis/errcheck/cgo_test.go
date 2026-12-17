package errcheck

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1502: errcheck's cgo pass with the real tool. lib discards an error in
// its file that imports "C" and app, which uses a name only cgo defines,
// discards one too. With the grant and a C compiler the go list, compile
// probe, split list and check run with cgo on; both discards are observed
// at their source lines and the cgo file counts as processed. Without a
// compiler the A155 run stands with cgo_compiler_unavailable.
func TestRealCgoPass(t *testing.T) {
	exe := os.Getenv("CODEYE_TEST_ERRCHECK")
	if exe == "" {
		t.Skip("CODEYE_TEST_ERRCHECK is not set")
	}
	toolPath := "/usr/bin:/bin"
	if p, ok := os.LookupEnv("CODEYE_TEST_TOOLPATH"); ok {
		toolPath = p
	}
	files := map[string]string{
		"go.mod":      "module example.org/cgofx\n\ngo 1.22\n",
		"lib/lib.go":  "package lib\n\n// #include <stdlib.h>\nimport \"C\"\n\nimport \"os\"\n\n// Error exists only with cgo.\ntype Error struct{ Code int }\n\nfunc Clean(p string) int {\n\tos.Remove(p)\n\treturn int(C.abs(1))\n}\n",
		"lib/stub.go": "//go:build !cgo\n\npackage lib\n\nfunc Clean(p string) int { return 0 }\n",
		"app/app.go":  "package app\n\nimport (\n\t\"os\"\n\n\t\"example.org/cgofx/lib\"\n)\n\nfunc Use(p string) {\n\tvar e lib.Error\n\t_ = e\n\tos.Remove(p)\n}\n",
	}
	for _, c := range []struct {
		name, toolPath, want string
	}{{"cgo", toolPath, govet.LimCgoEnabled}, {"no compiler", "", govet.LimCgoCompilerUnavailable}} {
		t.Run(c.name, func(t *testing.T) {
			g, err := govet.New(govet.Config{GoExecutable: packtest.GoExecutable(t), ToolPath: c.toolPath})
			if err != nil {
				t.Fatal(err)
			}
			if c.toolPath != "" && g.CCompiler() == "" {
				t.Skip("no cc in the test tool path (CODEYE_TEST_TOOLPATH)")
			}
			a, err := New(exe, g)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.Probe(context.Background(), &executor.Executor{}, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			f := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
			f.Job.AllowRepositoryCode = true
			r := packtest.RunTask(t, a, f.Job, Name, &executor.Executor{})
			d, _ := packtest.ReadEnvelope(t, f.Job, r, "CODEYE_ERRCHECK_DUMP")
			if !slices.Contains(r.Limitations, c.want) {
				t.Fatalf("status %s/%s %v", r.Status, r.Reason, r.Limitations)
			}
			var names []string
			for _, e := range d.Executions {
				names = append(names, e.Name)
			}
			if c.want == govet.LimCgoCompilerUnavailable {
				// Without cgo app is left out, lib analyzed with its stub.
				if r.Status != domain.TaskSucceeded || !slices.Contains(r.Limitations, govet.LimPackagesNotAnalyzed) || strings.Contains(strings.Join(names, ","), "cgo") {
					t.Fatalf("status %s/%s %v", r.Status, r.Reason, names)
				}
				return
			}
			if r.Status != domain.TaskSucceeded || strings.Join(names, ",") != "go.modedit,go.list,errcheck.check,go.list.compiled,go.list.cgo,go.list.compiled.cgo,go.list.split,errcheck.split" {
				t.Fatalf("status %s/%s %v", r.Status, r.Reason, names)
			}
			got := map[string]int{}
			for _, o := range d.Observations {
				got[o.Location.Path] = o.Location.StartLine
			}
			if got["lib/lib.go"] != 12 || got["app/app.go"] != 12 || len(got) != 2 {
				t.Fatalf("observations %v", got)
			}
			if !slices.Contains(d.Coverage.ProcessedPaths, "lib/lib.go") || slices.Contains(d.Coverage.ProcessedPaths, "lib/stub.go") {
				t.Fatalf("processed %v", d.Coverage.ProcessedPaths)
			}
		})
	}
}

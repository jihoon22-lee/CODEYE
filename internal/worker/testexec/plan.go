package testexec

import (
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/goplan"
)

const (
	goKey     = "test.go"
	jsUnit    = "test.javascript-unit"
	jsModule  = "test.javascript-module"
	jsE2E     = "test.javascript-e2e"
	pythonKey = "test.python"
	rustKey   = "test.rust"
	noEntries = "test.unavailable"
)

type testPlan struct {
	omittedModules   []string
	spec             analysis.TaskSpec
	dir              string
	args             []string
	dependencies     bool
	unsupportedScope bool
	runner           string
	pythonSource     bool // import the current module's src layout in an existing suite
	workspacePytest  *pytestWorkspace
	// nodeReporter: a node-test script names its own --test-reporter, so
	// the runner's output is whatever that reporter writes.
	nodeReporter   bool
	standaloneNode bool
	cargoHome      string // verified cache for this module, or a fresh scratch home
}

func task(key, dir, title string, args ...string) testPlan {
	return testPlan{spec: analysis.TaskSpec{Key: key, Title: title, Stage: domain.StageTest, Required: true}, dir: dir, args: args}
}

// withOmissions retains the module paths whose test entry points were not planned.
func withOmissions(plans []testPlan, ecosystem string, dirs []string) []testPlan {
	if len(dirs) == 0 {
		return plans
	}
	p := task("test."+ecosystem+".omitted", ".", "모듈 한도로 테스트 생략")
	p.spec.Required = false
	p.omittedModules = dirs
	return append(plans, p)
}

func plans(job analysis.Job) ([]testPlan, error) {
	return selectedPlans(job, true)
}

func goPlans(job analysis.Job, files map[string]source.Entry, splitGo bool) ([]testPlan, error) {
	goModules, omittedGo, err := govet.PlanModules(job.Snapshot.Manifest, job.Scope, goKey, "Go 테스트")
	if err != nil {
		return nil, err
	}
	var out []testPlan
	modules := goplan.Tests(goModules, files, govet.ModuleDirs(files), splitGo)
	for _, mod := range stableGoSelections(job, goModules, modules) {
		out = append(out, task(mod.Key, mod.ModuleDir, mod.Title, mod.Patterns...))
	}
	return withOmissions(out, "go", omittedGo), nil
}

func selectedPlans(job analysis.Job, splitGo bool) ([]testPlan, error) {
	manifest := job.Snapshot.Manifest
	files := govet.IncludedFiles(manifest)
	out, err := goPlans(job, files, splitGo)
	if err != nil {
		return nil, err
	}
	js, err := javascriptPlans(job)
	if err != nil {
		return nil, err
	}
	out = append(out, js...)
	out = append(out, cmakePlans(job, files)...)
	java, err := javaPlans(job)
	if err != nil {
		return nil, err
	}
	out = append(out, java...)
	py, err := pythonPlans(job, files)
	if err != nil {
		return nil, err
	}
	out = append(out, py...)
	rustModules, omittedRust, err := rustpack.PlanModules(job)
	if err != nil {
		return nil, err
	}
	for _, mod := range rustModules {
		if pack.PathInScope(mod.Dir, job.Scope) {
			out = append(out, rustTestPlans(files, mod)...)
		}
	}
	out = withOmissions(out, "rust", omittedRust)
	if len(out) == 0 {
		out = append(out, task(noEntries, ".", "기존 테스트 진입점 확인"))
	}
	return out, nil
}

func javascriptPlans(job analysis.Job) ([]testPlan, error) {
	pkgs, omitted, err := jsts.TestPackages(job)
	if err != nil {
		return nil, err
	}
	var out []testPlan
	for _, pkg := range pkgs {
		for _, script := range pkg.Scripts {
			key, title := jsUnit, "JavaScript 단위 테스트"
			switch script.Kind {
			case jsts.TestModule:
				key, title = jsModule, "JavaScript 모듈 테스트"
			case jsts.TestE2E:
				key, title = jsE2E, "JavaScript E2E 테스트"
			}
			p := task(key+pkg.Suffix, pkg.Dir, title, script.Name)
			p.unsupportedScope = !pkg.WholeModule
			p.runner = javascriptRunner(script.Command)
			p.nodeReporter = p.runner == "node-test" && strings.Contains(script.Command, "--test-reporter")
			if script.Name == "test" {
				p.spec.Title = "JavaScript 테스트"
			}
			p.dependencies = pkg.Dependencies
			out = append(out, p)
		}
	}
	if job.Revision != nil {
		out = append(out, standaloneNodePlans(job, len(pkgs))...)
	}
	return withOmissions(out, "javascript", omitted), nil
}

// A simple direct invocation lets us add the framework's reporter arguments
// without applying them to the wrong command in a compound npm script.
func javascriptRunner(command string) string {
	if strings.ContainsAny(command, "\n\r;|&<>$\x60\\#") {
		return ""
	}
	args := strings.Fields(command)
	if len(args) == 0 {
		return ""
	}
	switch path.Base(args[0]) {
	case "jest", "vitest":
		return path.Base(args[0])
	case "node":
		if slices.Contains(args[1:], "--test") {
			return "node-test"
		}
	case "playwright":
		if len(args) > 1 && args[1] == "test" {
			return "playwright"
		}
	}
	return ""
}

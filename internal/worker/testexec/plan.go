package testexec

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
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
	manifest := job.Snapshot.Manifest
	files := govet.IncludedFiles(manifest)
	goModules, omittedGo, err := govet.PlanModules(manifest, job.Scope, goKey, "Go 테스트")
	if err != nil {
		return nil, err
	}
	var out []testPlan
	goDirs := govet.ModuleDirs(files)
	for _, mod := range goModules {
		inScope := govet.GoFilesInScope(files, goDirs, mod.ModuleDir, mod.Patterns)
		if slices.ContainsFunc(inScope, func(p string) bool { return strings.HasSuffix(p, "_test.go") }) {
			out = append(out, task(mod.Key, mod.ModuleDir, mod.Title, mod.Patterns...))
		}
	}
	out = withOmissions(out, "go", omittedGo)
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
	pyModules, omittedPython, err := python.DependencyModules(job)
	if err != nil {
		return nil, err
	}
	var pyDirs []string
	for _, m := range pyModules {
		pyDirs = append(pyDirs, m.Dir)
	}
	pyDirs = append(pyDirs, omittedPython...)
	for _, mod := range pyModules {
		if !pack.PathInScope(mod.Dir, job.Scope) {
			continue
		}
		// unittest's conventional test directory may be a namespace-free
		// directory, so use it directly when present.
		if start := pythonTests(mod.Dir, pyDirs, files); start != "" {
			p := task(pythonKey+mod.Suffix, mod.Dir, "Python 테스트", start)
			p.runner = "unittest"
			if usesPytest(job, mod.Dir, pyDirs, files) {
				p.runner = "pytest"
				p.args = nil
				for _, nested := range pyDirs {
					if nested != mod.Dir && pack.UnderDir(nested, mod.Dir) {
						p.args = append(p.args, "--ignore="+strings.TrimPrefix(nested, strings.TrimPrefix(mod.Dir+"/", "./")))
					}
				}
			}
			out = append(out, p)
		}
	}
	out = withOmissions(out, "python", omittedPython)
	rustModules, omittedRust, err := rustpack.PlanModules(manifest, job.Scope)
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

func pythonTests(dir string, moduleDirs []string, files map[string]source.Entry) string {
	start := ""
	for file := range files {
		base := path.Base(file)
		if !(strings.HasPrefix(base, "test") && strings.HasSuffix(base, ".py") || strings.HasSuffix(base, "_test.py")) || anypack.UnderDataDir(file) {
			continue
		}
		owner, ok := govet.OwningModule(file, moduleDirs)
		if !ok || owner != dir {
			continue
		}
		relative := strings.TrimPrefix(file, strings.TrimPrefix(dir+"/", "./"))
		if strings.HasPrefix(relative, "tests/") {
			return "tests"
		}
		start = "."
	}
	return start
}

func usesPytest(job analysis.Job, dir string, moduleDirs []string, files map[string]source.Entry) bool {
	if _, ok := files[path.Join(dir, "pytest.ini")]; ok {
		return true
	}
	for _, candidate := range []struct{ file, marker string }{
		{"pyproject.toml", "[tool.pytest"}, {"setup.cfg", "[tool:pytest]"}, {"tox.ini", "[pytest]"},
	} {
		entry, ok := files[path.Join(dir, candidate.file)]
		if !ok || entry.Size == nil || *entry.Size > 1<<20 {
			continue
		}
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, entry.Path)
		if err == nil && slices.ContainsFunc(strings.Split(string(body), "\n"), func(line string) bool {
			return strings.HasPrefix(strings.TrimSpace(line), candidate.marker)
		}) {
			return true
		}
	}
	for name, entry := range files {
		owner, ok := govet.OwningModule(name, moduleDirs)
		if !ok || owner != dir || entry.Size == nil || *entry.Size > 1<<20 || anypack.UnderDataDir(name) {
			continue
		}
		if path.Base(name) == "conftest.py" || strings.HasPrefix(path.Base(name), "test_") || strings.HasSuffix(name, "_test.py") {
			if path.Base(name) == "conftest.py" || strings.HasSuffix(name, "_test.py") {
				return true
			}
			body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, name)
			if err == nil && slices.ContainsFunc(strings.Split(string(body), "\n"), func(line string) bool {
				return strings.HasPrefix(line, "import pytest") || strings.HasPrefix(line, "from pytest import ") || strings.HasPrefix(line, "def test_")
			}) {
				return true
			}
		}
	}
	return false
}

type packageScripts struct {
	Scripts              map[string]string `json:"scripts"`
	Dependencies         json.RawMessage   `json:"dependencies"`
	DevDependencies      json.RawMessage   `json:"devDependencies"`
	OptionalDependencies json.RawMessage   `json:"optionalDependencies"`
}

func javascriptPlans(job analysis.Job) ([]testPlan, error) {
	mods, err := jsts.Modules(job.Snapshot.Manifest, job.Scope)
	if err != nil {
		return nil, err
	}
	var omitted []string
	excluded := map[string]bool{}
	for _, m := range mods {
		if m.BeyondLimit {
			omitted = append(omitted, m.Dir)
			excluded[m.Dir] = true
		}
	}

	var out []testPlan
	var n int
	full := job
	full.Scope = domain.Scope{Kind: "full"}
	for _, file := range anypack.Files(full, func(p string) bool { return path.Base(p) == "package.json" }, true) {
		if excluded[path.Dir(file.Path)] || file.Size == nil || *file.Size > 1<<20 || anypack.ThirdPartyDirectory(file.Path) {
			continue
		}
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, file.Path)
		var pkg packageScripts
		if err != nil || json.Unmarshal(body, &pkg) != nil {
			continue
		}
		dir := path.Dir(file.Path)
		wholeModule := pack.PathInScope(dir, job.Scope)
		if !wholeModule && dir != "." && !slices.ContainsFunc(job.Scope.Paths, func(p string) bool { return pack.UnderDir(strings.TrimPrefix(p, "./"), dir) }) {
			continue
		}
		var suffix string
		if dir != "." {
			n++
			suffix = fmt.Sprintf(".m%02d", n)
		}
		seenCommands := map[string]bool{}
		for _, candidate := range []struct {
			key, title string
			scripts    []string
		}{
			{jsUnit, "JavaScript 단위 테스트", []string{"test:unit", "test"}},
			{jsModule, "JavaScript 모듈 테스트", []string{"test:module", "test:integration"}},
			{jsE2E, "JavaScript E2E 테스트", []string{"test:e2e", "e2e"}},
		} {
			for _, script := range candidate.scripts {
				command := strings.TrimSpace(pkg.Scripts[script])
				if command == "" || seenCommands[command] || script == "test" && aggregateScript(command, pkg.Scripts) {
					continue
				}
				seenCommands[command] = true
				p := task(candidate.key+suffix, dir, candidate.title, script)
				p.unsupportedScope = !wholeModule
				p.runner = javascriptRunner(command)
				if script == "test" {
					p.spec.Title = "JavaScript 테스트"
				}
				p.dependencies = declaredDependencies(pkg.Dependencies, pkg.DevDependencies, pkg.OptionalDependencies)
				out = append(out, p)
				break
			}
		}
	}
	return withOmissions(out, "javascript", omitted), nil
}

func aggregateScript(command string, scripts map[string]string) bool {
	for _, name := range []string{"test:module", "test:integration", "test:e2e", "e2e"} {
		if scripts[name] != "" && (strings.Contains(command, "npm run "+name) || strings.Contains(command, "npm run-script "+name)) {
			return true
		}
	}
	return false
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

func declaredDependencies(groups ...json.RawMessage) bool {
	for _, group := range groups {
		var values map[string]json.RawMessage
		if len(group) != 0 && (json.Unmarshal(group, &values) != nil || len(values) != 0) {
			return true
		}
	}
	return false
}

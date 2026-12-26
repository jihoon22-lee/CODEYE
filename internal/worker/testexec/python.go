package testexec

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const (
	pythonRootSuite   = "python-root"
	maxPythonRootArgs = 32 << 10
)

// Match unittest discovery's importable test*.py names. Passing dotted or
// directory-like names to unittest would instead request a specific test.
var rootTestName = regexp.MustCompile(`^test[\pL\pN_]*\.py$`)

type pythonSuite struct {
	start      string
	root       []string
	rootBytes  int
	pytest     bool
	candidates []string
}

// Assign each candidate to the innermost module once. Omitted modules
// still own their files, and cannot change the parent module's runner.
func pythonSuites(dirs []string, files map[string]source.Entry) map[string]*pythonSuite {
	out := make(map[string]*pythonSuite)
	for file, entry := range files {
		name := path.Base(file)
		conftest := name == "conftest.py"
		suffix := strings.HasSuffix(name, "_test.py")
		if !conftest && !suffix && !(strings.HasPrefix(name, "test") && strings.HasSuffix(name, ".py")) {
			continue
		}
		dir, ok := govet.OwningModule(file, dirs)
		if !ok || anypack.UnderDataDir(file) {
			continue
		}
		s := out[dir]
		if s == nil {
			s = &pythonSuite{}
			out[dir] = s
		}
		if entry.Size != nil && *entry.Size <= 1<<20 {
			if conftest || suffix {
				s.pytest = true
			} else if strings.HasPrefix(name, "test_") {
				s.candidates = append(s.candidates, entry.Path)
			}
		}
		if conftest {
			continue
		}
		rel := pack.RelTo(file, dir)
		if strings.HasPrefix(rel, "tests/") {
			s.start = "tests"
		} else if s.start == "" {
			s.start = "."
		}
		if rel == name && rootTestName.MatchString(name) {
			s.rootBytes += len(name) + 1
			if s.rootBytes <= maxPythonRootArgs {
				s.root = append(s.root, name)
			}
		}
	}
	return out
}

func pythonPlans(job analysis.Job, files map[string]source.Entry) ([]testPlan, error) {
	modules, omitted, err := python.DependencyModules(job)
	if err != nil {
		return nil, err
	}
	if len(modules) == 0 {
		return withOmissions(nil, "python", omitted), nil
	}
	dirs := make([]string, 0, len(modules)+len(omitted))
	for _, m := range modules {
		dirs = append(dirs, m.Dir)
	}
	dirs = append(dirs, omitted...)
	suites := pythonSuites(dirs, files)
	var out []testPlan
	for _, mod := range modules {
		s := suites[mod.Dir]
		if s == nil || s.start == "" || !pack.PathInScope(mod.Dir, job.Scope) {
			continue
		}
		p := task(pythonKey+mod.Suffix, mod.Dir, "Python 테스트")
		if s.usesPytest(job, mod.Dir, files) {
			p.runner = "pytest"
			for _, nested := range dirs {
				if nested != mod.Dir && pack.UnderDir(nested, mod.Dir) {
					p.args = append(p.args, "--ignore="+pack.RelTo(nested, mod.Dir))
				}
			}
			out = append(out, p)
			continue
		}
		p.runner = "unittest"
		p.args = []string{s.start}
		out = append(out, p)
		// Discovery from "." skips a plain tests/ but can revisit tests/
		// with __init__.py. Name just the top-level files in a second task.
		if s.start == "tests" && s.rootBytes > 0 {
			root := task("test."+pythonRootSuite+mod.Suffix, mod.Dir, "Python 모듈 최상위 테스트")
			root.runner = "unittest"
			if s.rootBytes > maxPythonRootArgs {
				root.unsupportedScope = true
			} else {
				slices.Sort(s.root)
				root.args = s.root
			}
			out = append(out, root)
		}
	}
	return withOmissions(out, "python", omitted), nil
}

func (s *pythonSuite) usesPytest(job analysis.Job, dir string, files map[string]source.Entry) bool {
	if s.pytest {
		return true
	}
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
	for _, file := range s.candidates {
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, file)
		if err == nil && slices.ContainsFunc(strings.Split(string(body), "\n"), func(line string) bool {
			return strings.HasPrefix(line, "import pytest") || strings.HasPrefix(line, "from pytest import ") || strings.HasPrefix(line, "def test_")
		}) {
			return true
		}
	}
	return false
}

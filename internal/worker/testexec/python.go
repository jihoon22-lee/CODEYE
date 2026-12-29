package testexec

import (
	"fmt"
	"maps"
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
	start        string
	starts       map[string]bool // true for a package importable from the module root
	root         []string
	rootBytes    int
	sourceLayout bool
	pytest       bool
	candidates   []string
}

// unittest only descends through directories with __init__.py. Start at
// the closest ordinary directory, keeping the package chain below it.
func (s *pythonSuite) addStart(dir, rel string, files map[string]source.Entry) {
	if s.starts == nil {
		s.starts = map[string]bool{}
	}
	base := path.Dir(rel)
	for base != "." && base != "tests" {
		if _, ok := files[path.Join(dir, base, "__init__.py")]; !ok {
			break
		}
		base = path.Dir(base)
	}
	if top, _, nested := strings.Cut(rel, "/"); base == "." && nested {
		s.starts[top] = true
	} else {
		s.starts[base] = false
	}
}

func (s *pythonSuite) discoveryRoots() []string {
	if len(s.starts) == 0 {
		return []string{s.start}
	}
	_, tests := s.starts["tests"]
	roots := make(map[string]bool)
	for start, pkg := range s.starts {
		if tests && (start == "tests" || start == ".") {
			// The tests/ suite and the existing, explicit top-level file
			// selection must not be rediscovered through ".".
			continue
		}
		if pkg && !tests {
			start = "."
		}
		roots[start] = true
	}
	sorted := slices.Sorted(maps.Keys(roots))
	if tests {
		return append([]string{"tests"}, sorted...)
	}
	return sorted
}

// A child Python module is a separate job, even when its root looks like
// an importable package. unittest has no equivalent of pytest --ignore.
func entersPythonModule(start string, modules []string, files map[string]source.Entry) bool {
next:
	for _, child := range modules {
		if child == start || !pack.UnderDir(child, start) {
			continue
		}
		for dir := child; dir != start; dir = path.Dir(dir) {
			if _, ok := files[path.Join(dir, "__init__.py")]; !ok {
				continue next
			}
		}
		return true
	}
	return false
}

// Manifest paths are slash-separated and already clean. Walk their
// parents instead of comparing each source file against every module.
func pythonOwner(file string, modules map[string]*pythonSuite) (string, *pythonSuite, bool) {
	for {
		at := strings.LastIndexByte(file, '/')
		if at < 0 {
			s, ok := modules["."]
			return ".", s, ok
		}
		file = file[:at]
		if s, ok := modules[file]; ok {
			return file, s, true
		}
	}
}

// Assign each candidate to the innermost module once. Omitted modules
// still own their files, and cannot change the parent module's runner.
func pythonSuites(dirs []string, files map[string]source.Entry, peer bool) map[string]*pythonSuite {
	// A nil value reserves a module boundary without creating a suite.
	out := make(map[string]*pythonSuite, len(dirs))
	for _, dir := range dirs {
		out[dir] = nil
	}
	for file := range files {
		name := path.Base(file)
		conftest := name == "conftest.py"
		suffix := strings.HasSuffix(name, "_test.py")
		candidate := conftest || suffix || strings.HasPrefix(name, "test") && strings.HasSuffix(name, ".py")
		// Only the module that owns a source file may add its import root.
		// Do not infer a package layout from a test fixture or a stub alone.
		if !candidate && (!peer || !strings.HasSuffix(name, ".py") || !strings.Contains(file, "src/")) {
			continue
		}
		dir, s, ok := pythonOwner(file, out)
		if !ok || (!candidate && s != nil && s.sourceLayout) || anypack.UnderDataDir(file) {
			continue
		}
		if s == nil {
			s = &pythonSuite{}
			out[dir] = s
		}
		rel := pack.RelTo(file, dir)
		if !candidate {
			if strings.HasPrefix(rel, "src/") && !strings.HasPrefix(rel, "src/tests/") && !strings.HasPrefix(rel, "src/test/") {
				s.sourceLayout = true
			}
			continue
		}
		entry := files[file]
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
		if peer && rootTestName.MatchString(name) {
			s.addStart(dir, rel, files)
		}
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
	for dir, s := range out {
		if s == nil || s.start == "" {
			delete(out, dir)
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
	suites := pythonSuites(dirs, files, job.Revision != nil)
	var out []testPlan
	extra := pack.MaxModules
	for _, mod := range modules {
		s := suites[mod.Dir]
		if s == nil || s.start == "" || !pack.PathInScope(mod.Dir, job.Scope) {
			continue
		}
		p := task(pythonKey+mod.Suffix, mod.Dir, "Python 테스트")
		// A package literally named "src" is imported from the module root.
		_, namedPackage := files[path.Join(mod.Dir, "src", "__init__.py")]
		p.pythonSource = s.sourceLayout && !namedPackage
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
		starts := s.discoveryRoots()
		if len(starts)-1 > extra {
			// Never present a truncated set of roots as the whole module.
			p.unsupportedScope = true
			out = append(out, p)
			continue
		}
		extra -= len(starts) - 1
		for i, start := range starts {
			run := p
			if i > 0 {
				run.spec.Key += fmt.Sprintf(".dir%02d", i)
			}
			if job.Revision != nil && entersPythonModule(path.Join(mod.Dir, start), dirs, files) {
				run.unsupportedScope = true
			}
			pkg := s.starts[start]
			if strings.HasPrefix(start, "-") {
				start = "./" + start
			}
			run.args = []string{start}
			if pkg {
				run.args = append(run.args, "-t", ".")
			}
			out = append(out, run)
		}
		// Discovery from "." skips a plain tests/ but can revisit tests/
		// with __init__.py. Name just the top-level files in a second task.
		if starts[0] == "tests" && s.rootBytes > 0 {
			root := task("test."+pythonRootSuite+mod.Suffix, mod.Dir, "Python 모듈 최상위 테스트")
			root.runner = "unittest"
			root.pythonSource = p.pythonSource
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

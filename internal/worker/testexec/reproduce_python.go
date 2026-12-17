package testexec

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// reachWrapper is fixed platform text, written to the run's scratch and run
// by the operator's interpreter: it records the lines executed in function
// bodies of the cited file (sys.monitoring, or a trace function before
// Python 3.12) and then runs the test runner module as python -m would,
// with the start directory first on sys.path. Module and class bodies run
// on import whether or not the test calls the code, so their lines do not
// count. The lines are written when the runner returns.
const reachWrapper = `import json, os, runpy, sys
target = os.path.realpath(sys.argv[1])
out = sys.argv[2]
hits = set()
def _counted(code):
    return code.co_flags & 1 and os.path.realpath(code.co_filename) == target
def _local(frame, event, arg):
    if event == "line":
        hits.add(frame.f_lineno)
    return _local
def _global(frame, event, arg):
    if _counted(frame.f_code):
        hits.add(frame.f_lineno)
        return _local
    return None
mon = getattr(sys, "monitoring", None)
if mon is not None:
    tool = mon.PROFILER_ID
    mon.use_tool_id(tool, "codeye-reach")
    def _line(code, line):
        if _counted(code):
            hits.add(line)
            return None
        return mon.DISABLE
    mon.register_callback(tool, mon.events.LINE, _line)
    mon.set_events(tool, mon.events.LINE)
else:
    import threading
    sys.settrace(_global)
    threading.settrace(_global)
sys.path[0] = os.getcwd()
module = sys.argv[4]
sys.argv = [module] + sys.argv[5:]
try:
    runpy.run_module(module, run_name="__main__", alter_sys=True)
finally:
    with open(out, "w") as f:
        json.dump({"lines": sorted(hits)}, f)
`

// pythonTarget runs the test with the module's runner (pytest when the
// module uses it, else unittest) from the module directory, through the
// reach wrapper.
func (r *Reproducer) pythonTarget(job analysis.Job, req ReproductionRequest, files map[string]source.Entry, scratch string) reproductionTarget {
	t := reproductionTarget{language: "python", testName: pyReproductionName}
	if r.h.tools.Python == "" {
		t.unsupported = ReproductionTool
		return t
	}
	mods, omitted, err := python.DependencyModules(job)
	if err != nil {
		t.unsupported = ReproductionFramework
		return t
	}
	var dirs []string
	var mod *python.DependencyModule
	for i, m := range mods {
		dirs = append(dirs, m.Dir)
		if (m.Dir == "." || strings.HasPrefix(req.CitedPath, m.Dir+"/")) && (mod == nil || len(m.Dir) > len(mod.Dir)) {
			mod = &mods[i]
		}
	}
	dirs = append(dirs, omitted...)
	if mod == nil {
		t.unsupported = ReproductionFramework
		return t
	}
	if owner, ok := govet.OwningModule(req.CitedPath, dirs); !ok || owner != mod.Dir {
		t.unsupported = ReproductionFramework
		return t
	}
	t.moduleDir = mod.Dir
	start := pythonTests(mod.Dir, dirs, files)
	if start == "" {
		start = "."
	}
	rel := path.Join(start, "test_codeye_reproduction.py")
	t.testPath = path.Join(mod.Dir, rel)
	t.runner = "unittest"
	if usesPytest(job, mod.Dir, dirs, files) {
		t.runner = "pytest"
	}
	modulePath := strings.TrimSuffix(strings.TrimPrefix(req.CitedPath, strings.TrimPrefix(mod.Dir+"/", "./")), ".py")
	t.file, t.checks = assemblePython(t.runner, req, strings.ReplaceAll(modulePath, "/", "."))
	wrapper := filepath.Join(scratch, "codeye_reach.py")
	if err := os.WriteFile(wrapper, []byte(reachWrapper), 0o600); err != nil {
		t.unsupported = "scratch_unavailable"
		return t
	}
	env := nativeEnv(joinPath([]string{filepath.Dir(r.h.tools.Python)}, r.h.toolPath()))
	env["PYTHONNOUSERSITE"], env["PYTHONDONTWRITEBYTECODE"], env["PYTHONIOENCODING"] = "1", "1", "utf-8"
	if site := python.PreparedSite(job, r.h.tools.DependencyCacheRoot, pythonKey+mod.Suffix, pythonKey, mod.Dir); site != "" {
		env["PYTHONPATH"] = site
	}
	t.spec = executor.Spec{Executable: r.h.tools.Python}
	t.env = func(int) map[string]string { return copyEnv(env) }
	cited := filepath.Join(job.Snapshot.WorkspaceDir, filepath.FromSlash(req.CitedPath))
	reachFile := func(n int) string { return filepath.Join(scratch, "reach-"+strconv.Itoa(n)+".json") }
	junit := func(n int) string { return filepath.Join(scratch, "junit-"+strconv.Itoa(n)+".xml") }
	dotted := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(rel, "./"), ".py"), "/", ".")
	t.args = func(n int) []string {
		os.Remove(reachFile(n))
		os.Remove(junit(n))
		args := []string{"-B", wrapper, cited, reachFile(n), "-m"}
		if t.runner == "pytest" {
			return append(args, "pytest", "-p", "no:cacheprovider", "-p", "no:xdist", "-p", "no:randomly", "-o", "junit_family=xunit1",
				"--junitxml="+junit(n), strings.TrimPrefix(rel, "./")+"::"+pyReproductionName)
		}
		return append(args, "unittest", "-v", dotted+"."+pyReproductionClass+"."+pyReproductionName)
	}
	t.classify = func(n int, res executor.Result) string {
		if strings.Contains(string(res.Stderr.Data), "No module named pytest") || strings.Contains(string(res.Stderr.Data), "No module named 'pytest'") {
			return ReproductionFramework
		}
		if t.runner == "pytest" {
			return classifyJUnit(scratch, filepath.Base(junit(n)))
		}
		return classifyUnittest(res)
	}
	t.reach = func(n int) ReproductionReach {
		return pythonReach(scratch, filepath.Base(reachFile(n)), req.CitedStart, req.CitedEnd)
	}
	return t
}

var (
	pyImportLine  = regexp.MustCompile(`^(import\s+[\w.]+(\s+as\s+\w+)?(\s*,\s*[\w.]+(\s+as\s+\w+)?)*|from\s+[\w.]+\s+import\s+[\w*][\w\s,*]*)$`)
	pyAssertion   = regexp.MustCompile(`(^|\s)assert\s|self\.assert\w*\(|self\.fail\(|pytest\.raises\(|raise\s+AssertionError`)
	pyReachTamper = regexp.MustCompile(`settrace|setprofile|sys\.monitoring|\bpytest_\w+|\bsys\.path\b`)
)

// assemblePython writes the pytest function or the unittest method around
// the model's body.
func assemblePython(runner string, req ReproductionRequest, module string) ([]byte, []ReproductionCheck) {
	shape := len(req.Body) <= maxReproductionBody && len(req.Imports) <= maxImports && strings.TrimSpace(req.Body) != ""
	var b strings.Builder
	if runner == "unittest" {
		b.WriteString("import unittest\n")
	}
	for _, imp := range req.Imports {
		imp = strings.TrimSpace(imp)
		if len(imp) > maxImportBytes || !pyImportLine.MatchString(imp) {
			shape = false
			continue
		}
		b.WriteString(imp + "\n")
	}
	if runner == "unittest" {
		b.WriteString("\n\nclass " + pyReproductionClass + "(unittest.TestCase):\n    def " + pyReproductionName + "(self):\n")
		b.WriteString(indent(req.Body, "        "))
	} else {
		b.WriteString("\n\ndef " + pyReproductionName + "():\n")
		b.WriteString(indent(req.Body, "    "))
	}
	text := strings.Join(req.Imports, "\n") + "\n" + req.Body
	return []byte(b.String()), []ReproductionCheck{{CheckShape, shape}, {CheckReachUntouched, !pyReachTamper.MatchString(text)},
		{CheckAssertion, pyAssertion.MatchString(req.Body)}, {CheckCitedReference, req.Symbol == "" || wordIn(text, req.Symbol)},
		{CheckCitedNotMocked, !mocksCited(text, []string{module, req.Symbol}, "patch")}}
}

// wordIn reports whether s holds word as an identifier.
func wordIn(s, word string) bool {
	return regexp.MustCompile(`(^|[^\w$])` + regexp.QuoteMeta(word) + `($|[^\w$])`).MatchString(s)
}

// mocksCited reports a line calling a mocking function (name) whose
// arguments name one of the cited targets in quotes.
func mocksCited(text string, targets []string, name string) bool {
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, name) {
			continue
		}
		for _, target := range targets {
			if target == "" {
				continue
			}
			for _, q := range []string{`"`, `'`, "`"} {
				if strings.Contains(line, q+target) || strings.Contains(line, "."+target+q) {
					return true
				}
			}
		}
	}
	return false
}

// reproductionCase is one testcase element of a JUnit report.
type reproductionCase struct {
	Name    string    `xml:"name,attr"`
	Failure *struct{} `xml:"failure"`
	Error   *struct{} `xml:"error"`
	Skipped *struct{} `xml:"skipped"`
}

// classifyJUnit reads pytest's JUnit XML (every testcase element, whatever
// the nesting). A collection error is reported as a case named after the
// module; the named test must be the only case.
func classifyJUnit(scratch, name string) string {
	b, ok := readProduced(scratch, name)
	if !ok {
		return TestNotRun
	}
	var cases []reproductionCase
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return TestNotRun
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "testcase" {
			var c reproductionCase
			if d.DecodeElement(&c, &se) != nil {
				return TestNotRun
			}
			cases = append(cases, c)
		}
	}
	if len(cases) != 1 {
		return TestNotRun
	}
	c := cases[0]
	if c.Name != pyReproductionName {
		if c.Error != nil {
			return TestNotCompiled
		}
		return TestNotRun
	}
	switch {
	case c.Skipped != nil:
		return TestSkipped
	case c.Failure != nil || c.Error != nil:
		return TestFailed
	}
	return TestPassed
}

var (
	unittestLine = regexp.MustCompile(`(?m)^(\w+) \(([\w.]+)\)(?:\n.*?)?\s\.\.\. (ok|FAIL|ERROR|skipped|expected failure|unexpected success)`)
	unittestRan  = regexp.MustCompile(`(?m)^Ran (\d+) tests? in `)
)

// classifyUnittest reads unittest's verbose report on stderr: one test,
// the named method of the platform's class; a module that failed to import
// is reported as a _FailedTest.
func classifyUnittest(res executor.Result) string {
	text := string(res.Stderr.Data)
	ran := unittestRan.FindAllStringSubmatch(text, -1)
	results := unittestLine.FindAllStringSubmatch(text, -1)
	if len(results) == 1 && strings.Contains(results[0][2], "_FailedTest") {
		return TestNotCompiled
	}
	if len(ran) != 1 || ran[0][1] != "1" || len(results) != 1 {
		return TestNotRun
	}
	r := results[0]
	if r[1] != pyReproductionName || !strings.HasSuffix(r[2], pyReproductionClass) && !strings.HasSuffix(r[2], pyReproductionClass+"."+pyReproductionName) {
		return TestNotRun
	}
	switch r[3] {
	case "ok":
		if res.ExitCode != nil && *res.ExitCode == 0 {
			return TestPassed
		}
		return TestNotRun
	case "skipped":
		return TestSkipped
	}
	return TestFailed
}

// pythonReach reads the wrapper's line file; a missing or unreadable file is
// unavailable.
func pythonReach(scratch, name string, start, end int) ReproductionReach {
	b, ok := readProduced(scratch, name)
	if !ok {
		return ReproductionReach{State: ReachUnavailable}
	}
	var doc struct {
		Lines *[]int `json:"lines"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Lines == nil {
		return ReproductionReach{State: ReachUnavailable}
	}
	executed := map[int]bool{}
	for _, l := range *doc.Lines {
		executed[l] = true
	}
	return reachOf(executed, start, end)
}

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
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// reachWrapper is fixed platform text, written to the run's scratch and run
// by the operator's interpreter: it records the cited lines executed in
// function bodies of the cited file while the platform's test function is
// running (sys.monitoring, or a trace function before Python 3.12), and runs
// the test runner module as python -m would, with the start directory first
// on sys.path. Code run on import or collection, and module and class
// bodies, do not count. The lines are written when the runner returns.
const reachWrapper = `import json, os, runpy, sys
target = os.path.realpath(sys.argv[1])
test_file = os.path.realpath(sys.argv[2])
first, last = int(sys.argv[3]), int(sys.argv[4])
out = sys.argv[5]
hits = set()
active = [0]
def _counted(code):
    return code.co_flags & 1 and os.path.realpath(code.co_filename) == target
def _test(code):
    return code.co_name == "test_codeye_reproduction" and os.path.realpath(code.co_filename) == test_file
def _hit(line):
    if active[0] > 0 and first <= line <= last:
        hits.add(line)
mon = getattr(sys, "monitoring", None)
if mon is not None:
    tool = mon.PROFILER_ID
    mon.use_tool_id(tool, "codeye-reach")
    ev = mon.events
    def _start(code, offset):
        if _test(code):
            active[0] += 1
            return None
        return mon.DISABLE
    def _return(code, offset, value):
        if _test(code):
            active[0] -= 1
            return None
        return mon.DISABLE
    def _unwind(code, offset, exc):
        if _test(code):
            active[0] -= 1
    def _line(code, line):
        if _counted(code):
            _hit(line)
            return None
        return mon.DISABLE
    mon.register_callback(tool, ev.PY_START, _start)
    mon.register_callback(tool, ev.PY_RETURN, _return)
    mon.register_callback(tool, ev.PY_UNWIND, _unwind)
    mon.register_callback(tool, ev.LINE, _line)
    mon.set_events(tool, ev.PY_START | ev.PY_RETURN | ev.PY_UNWIND | ev.LINE)
else:
    import threading
    def _local(frame, event, arg):
        if event == "line":
            _hit(frame.f_lineno)
        return _local
    def _in_test(frame, event, arg):
        if event == "return":
            active[0] -= 1
        return _in_test
    def _global(frame, event, arg):
        if _test(frame.f_code):
            active[0] += 1
            return _in_test
        if _counted(frame.f_code):
            return _local
        return None
    sys.settrace(_global)
    threading.settrace(_global)
sys.path[0] = os.getcwd()
module = sys.argv[7]
sys.argv = [module] + sys.argv[8:]
try:
    runpy.run_module(module, run_name="__main__", alter_sys=True)
finally:
    with open(out, "w") as f:
        json.dump({"lines": sorted(hits)}, f)
`

// shapeChecker is fixed platform text run by the operator's interpreter in
// isolated mode before the test runs: it parses the assembled file (no code
// runs) and prints ok only for module-level imports followed by the
// platform's test function, or for pytest's absence its unittest class
// holding that one method; syntax for a file that does not parse.
const shapeChecker = `import ast, sys
try:
    tree = ast.parse(open(sys.argv[1], encoding="utf-8").read())
except Exception:
    print("syntax")
    raise SystemExit(0)
def fn(node, args):
    a = node.args if isinstance(node, ast.FunctionDef) else None
    return (a is not None and node.name == "test_codeye_reproduction" and not node.decorator_list and node.returns is None
        and [x.arg for x in a.posonlyargs + a.args] == args and not (a.vararg or a.kwarg or a.kwonlyargs or a.defaults))
rest = [n for n in tree.body if not isinstance(n, (ast.Import, ast.ImportFrom))]
seen_rest = False
ordered = True
for n in tree.body:
    if isinstance(n, (ast.Import, ast.ImportFrom)):
        ordered = ordered and not seen_rest
    else:
        seen_rest = True
ok = ordered and len(rest) == 1
if ok and sys.argv[2] == "pytest":
    ok = fn(rest[0], [])
elif ok:
    c = rest[0]
    ok = (isinstance(c, ast.ClassDef) and c.name == "CodeyeReproductionTest" and not c.decorator_list and not c.keywords
        and len(c.bases) == 1 and ast.unparse(c.bases[0]) == "unittest.TestCase" and len(c.body) == 1 and fn(c.body[0], ["self"]))
print("ok" if ok else "shape")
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
	if strings.HasPrefix(dotted, "-") {
		t.unsupported = ReproductionPathUnsafe
		return t
	}
	t.args = func(n int) []string {
		os.Remove(reachFile(n))
		os.Remove(junit(n))
		args := []string{"-B", wrapper, cited, filepath.Join(job.Snapshot.WorkspaceDir, filepath.FromSlash(t.testPath)),
			strconv.Itoa(req.CitedStart), strconv.Itoa(req.CitedEnd), reachFile(n), "-m"}
		if t.runner == "pytest" {
			return append(args, "pytest", "-p", "no:cacheprovider", "-p", "no:xdist", "-p", "no:randomly", "-o", "junit_family=xunit1",
				"--junitxml="+junit(n), "./"+strings.TrimPrefix(rel, "./")+"::"+pyReproductionName)
		}
		return append(args, "unittest", "-v", dotted+"."+pyReproductionClass+"."+pyReproductionName)
	}
	t.classify = func(n int, res executor.Result) string {
		if strings.Contains(string(res.Stderr.Data), "No module named pytest") || strings.Contains(string(res.Stderr.Data), "No module named 'pytest'") {
			return ReproductionFramework
		}
		if t.runner == "pytest" {
			return classifyJUnit(scratch, filepath.Base(junit(n)), res)
		}
		return classifyUnittest(res)
	}
	checker := filepath.Join(scratch, "codeye_shape.py")
	if err := os.WriteFile(checker, []byte(shapeChecker), 0o600); err != nil {
		t.unsupported = "scratch_unavailable"
		return t
	}
	testFile := filepath.Join(job.Snapshot.WorkspaceDir, filepath.FromSlash(t.testPath))
	t.prepare = func(run func(string, []string, time.Duration) (executor.Result, bool)) (string, bool) {
		res, ok := run("reproduce.python-shape", []string{"-I", "-B", checker, testFile, t.runner}, 20*time.Second)
		if !ok || res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 {
			return "", false
		}
		switch strings.TrimSpace(string(res.Stdout.Data)) {
		case "ok":
			return "", true
		case "syntax":
			return ReproductionNotCompiled, false
		}
		return ReproductionTestRejected, false
	}
	t.reach = func(n int) ReproductionReach {
		return pythonReach(scratch, filepath.Base(reachFile(n)), req.CitedStart, req.CitedEnd)
	}
	return t
}

var (
	pyImportLine  = regexp.MustCompile(`^(import[ \t]+[\w.]+([ \t]+as[ \t]+\w+)?([ \t]*,[ \t]*[\w.]+([ \t]+as[ \t]+\w+)?)*|from[ \t]+[\w.]+[ \t]+import[ \t]+[\w*][\w \t,*]*)$`)
	pyAssertion   = regexp.MustCompile(`(^|\s)assert\s|self\.assert\w*\(|self\.fail\(|pytest\.raises\(|raise\s+AssertionError`)
	pyReachTamper = regexp.MustCompile(`settrace|setprofile|sys\.monitoring|\bpytest_\w+|\bsys\.path\b`)
)

// pyLineBreaks are the characters other than a newline that Python or its
// line splitting treats as a line end; a body holding one could start a
// line outside the indented test function.
const pyLineBreaks = "\r\v\f\x1c\x1d\x1e\u0085\u2028\u2029"

// assemblePython writes the pytest function or the unittest method around
// the model's body.
func assemblePython(runner string, req ReproductionRequest, module string) ([]byte, []ReproductionCheck) {
	body := strings.ReplaceAll(req.Body, "\r\n", "\n")
	shape := len(req.Body) <= maxReproductionBody && len(req.Imports) <= maxImports && strings.TrimSpace(body) != "" &&
		!strings.ContainsAny(body, pyLineBreaks)
	var b strings.Builder
	if runner == "unittest" {
		b.WriteString("import unittest\n")
	}
	for _, imp := range req.Imports {
		imp = strings.TrimSpace(imp)
		if len(imp) > maxImportBytes || strings.ContainsAny(imp, pyLineBreaks+"\n") || !pyImportLine.MatchString(imp) {
			shape = false
			continue
		}
		b.WriteString(imp + "\n")
	}
	if runner == "unittest" {
		b.WriteString("\n\nclass " + pyReproductionClass + "(unittest.TestCase):\n    def " + pyReproductionName + "(self):\n")
		b.WriteString(indent(body, "        "))
	} else {
		b.WriteString("\n\ndef " + pyReproductionName + "():\n")
		b.WriteString(indent(body, "    "))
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

// maxReportDepth bounds the element nesting of a JUnit report and
// maxReportCases its test cases.
const (
	maxReportDepth = 16
	maxReportCases = 1000
)

// reproductionCase is one testcase element of a JUnit report.
type reproductionCase struct {
	name                    string
	failure, error, skipped bool
}

// classifyJUnit reads pytest's JUnit XML (every testcase element, whatever
// the nesting, within maxReportDepth). A collection error is reported as a
// case named after the module; the named test must be the only case, and a
// pass needs a zero exit.
func classifyJUnit(scratch, name string, res executor.Result) string {
	b, ok := readProduced(scratch, name)
	if !ok {
		return TestNotRun
	}
	var cases []reproductionCase
	d := xml.NewDecoder(bytes.NewReader(b))
	depth, caseDepth := 0, -1
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return TestNotRun
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			if depth++; depth > maxReportDepth {
				return TestNotRun
			}
			switch {
			case tok.Name.Local == "testcase" && caseDepth < 0:
				if len(cases) >= maxReportCases {
					return TestNotRun
				}
				c := reproductionCase{}
				for _, a := range tok.Attr {
					if a.Name.Local == "name" {
						c.name = a.Value
					}
				}
				cases = append(cases, c)
				caseDepth = depth
			case caseDepth >= 0 && depth == caseDepth+1:
				c := &cases[len(cases)-1]
				switch tok.Name.Local {
				case "failure":
					c.failure = true
				case "error":
					c.error = true
				case "skipped":
					c.skipped = true
				}
			}
		case xml.EndElement:
			if depth == caseDepth {
				caseDepth = -1
			}
			depth--
		}
	}
	if depth != 0 || len(cases) != 1 {
		return TestNotRun
	}
	c := cases[0]
	if c.name != pyReproductionName {
		if c.error {
			return TestNotCompiled
		}
		return TestNotRun
	}
	switch {
	case c.skipped:
		return TestSkipped
	case c.failure || c.error:
		return TestFailed
	}
	return passedOnZero(TestPassed, res)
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
		return passedOnZero(TestPassed, res)
	case "skipped":
		return TestSkipped
	}
	return TestFailed
}

// pythonReach reads the wrapper's line file, {"lines": [...]}, holding at
// most the cited lines; a missing, unreadable or longer file is
// unavailable.
func pythonReach(scratch, name string, start, end int) ReproductionReach {
	b, ok := readProduced(scratch, name)
	if !ok {
		return ReproductionReach{State: ReachUnavailable}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	want := func(v json.Token) bool {
		tok, err := d.Token()
		return err == nil && tok == v
	}
	if !want(json.Delim('{')) || !want("lines") || !want(json.Delim('[')) {
		return ReproductionReach{State: ReachUnavailable}
	}
	executed := map[int]bool{}
	for n := 0; d.More(); n++ {
		tok, err := d.Token()
		num, isNum := tok.(json.Number)
		line, convErr := num.Int64()
		if err != nil || !isNum || convErr != nil || n >= maxReproductionLines || line < int64(start) || line > int64(end) {
			return ReproductionReach{State: ReachUnavailable}
		}
		executed[int(line)] = true
	}
	if !want(json.Delim(']')) || !want(json.Delim('}')) {
		return ReproductionReach{State: ReachUnavailable}
	}
	if _, err := d.Token(); err != io.EOF {
		return ReproductionReach{State: ReachUnavailable}
	}
	return reachOf(executed, start, end)
}

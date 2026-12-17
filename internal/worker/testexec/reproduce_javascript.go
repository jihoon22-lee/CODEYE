package testexec

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// javascriptTarget runs the test next to the cited file with the module's
// test runner: jest or vitest through the module's npm script, node --test
// directly. Coverage comes from jest's V8 provider, from vitest's
// @vitest/coverage-v8 when the module has it, and from NODE_V8_COVERAGE for
// node --test; a runner without coverage ends reach-unavailable.
func (r *Reproducer) javascriptTarget(job analysis.Job, req ReproductionRequest, scratch string) reproductionTarget {
	t := reproductionTarget{language: "javascript", testName: ReproductionTestName}
	all, err := javascriptPlans(job)
	if err != nil {
		t.unsupported = ReproductionFramework
		return t
	}
	var p *testPlan
	for i, c := range all {
		if c.omittedModules != nil || c.runner != "jest" && c.runner != "vitest" && c.runner != "node-test" {
			continue
		}
		if c.dir != "." && !strings.HasPrefix(req.CitedPath, c.dir+"/") {
			continue
		}
		if p == nil || len(c.dir) > len(p.dir) {
			p = &all[i]
		}
	}
	if p == nil {
		t.unsupported = ReproductionFramework
		return t
	}
	t.runner, t.moduleDir = p.runner, p.dir
	if r.h.tools.Node == "" || p.runner != "node-test" && r.h.tools.Npm == "" {
		t.unsupported = ReproductionTool
		return t
	}
	if p.dependencies && !javascriptDependencies(job, p.dir) {
		t.unsupported = ReproductionDependencies
		return t
	}
	ext := path.Ext(req.CitedPath)
	base := strings.TrimSuffix(path.Base(req.CitedPath), ext)
	t.testPath = path.Join(path.Dir(req.CitedPath), "codeye-reproduction.test"+ext)
	module := false
	switch ext {
	case ".mjs", ".mts":
		module = true
	case ".js", ".ts", ".jsx", ".tsx":
		module = packageType(job, p.dir) == "module"
	}
	var imports []string
	t.file, imports, t.checks = assembleJavaScript(p.runner, module, base, req)
	// The baseline loads the same imports with an empty test, so code the
	// imports run on loading is not counted as the test's.
	t.baselinePath = path.Join(path.Dir(req.CitedPath), "codeye-reproduction-baseline.test"+ext)
	t.baseline = javascriptFile(p.runner, module, imports, reproductionBaselineName, "")
	checker := filepath.Join(scratch, "codeye_shape.cjs")
	if err := os.WriteFile(checker, []byte(javascriptShapeChecker), 0o600); err != nil {
		t.unsupported = "scratch_unavailable"
		return t
	}
	syntax := "js"
	switch ext {
	case ".ts", ".mts", ".cts":
		syntax = "ts"
	case ".jsx", ".tsx":
		syntax = "jsx"
	}
	workspace := job.Snapshot.WorkspaceDir
	dir := filepath.Join(workspace, filepath.FromSlash(p.dir))
	// rel is a module-relative path; positional arguments start with ./ so
	// a directory name never reads as an option.
	rel := func(snapshotPath string) string {
		if p.dir == "." {
			return snapshotPath
		}
		return strings.TrimPrefix(snapshotPath, p.dir+"/")
	}
	testArg := func(n int) string {
		if n == 0 {
			return "./" + rel(t.baselinePath)
		}
		return "./" + rel(t.testPath)
	}
	title := func(n int) string {
		if n == 0 {
			return reproductionBaselineName
		}
		return ReproductionTestName
	}
	testFile := func(n int) string {
		if n == 0 {
			return filepath.Join(workspace, filepath.FromSlash(t.baselinePath))
		}
		return filepath.Join(workspace, filepath.FromSlash(t.testPath))
	}
	cited := filepath.Join(workspace, filepath.FromSlash(req.CitedPath))
	env := nativeEnv(joinPath([]string{filepath.Dir(r.h.tools.Node)}, r.h.toolPath()))
	env["npm_config_offline"], env["npm_config_audit"], env["npm_config_fund"], env["CI"] = "true", "false", "false", "true"
	t.spec = executor.Spec{Executable: r.h.tools.Node}
	report := func(n int) string { return filepath.Join(scratch, "report-"+strconv.Itoa(n)+".json") }
	coverage := func(n int) string { return filepath.Join(scratch, "coverage-"+strconv.Itoa(n)) }
	pattern := func(n int) string { return "^" + title(n) + "$" }
	vitestCoverage := p.runner == "vitest" && hasPackage(workspace, dir, "@vitest/coverage-v8")
	t.env = func(n int) map[string]string {
		e := copyEnv(env)
		if p.runner == "node-test" {
			e["NODE_V8_COVERAGE"] = coverage(n)
		}
		return e
	}
	t.args = func(n int) []string {
		os.Remove(report(n))
		os.RemoveAll(coverage(n))
		switch p.runner {
		case "jest":
			return []string{r.h.tools.Npm, "--offline", "run", p.args[0], "--", "--json", "--outputFile=" + report(n), "--runTestsByPath", testArg(n),
				"--testNamePattern=" + pattern(n), "--coverage", "--coverageProvider=v8", "--collectCoverageFrom=" + rel(req.CitedPath),
				"--coverageReporters=json", "--coverageDirectory=" + coverage(n), "--coverageThreshold={}"}
		case "vitest":
			args := []string{r.h.tools.Npm, "--offline", "run", p.args[0], "--", "--run", testArg(n), "--testNamePattern=" + pattern(n), "--reporter=json", "--outputFile=" + report(n)}
			if vitestCoverage {
				args = append(args, "--coverage.enabled", "--coverage.provider=v8", "--coverage.include="+rel(req.CitedPath),
					"--coverage.reporter=json", "--coverage.reportsDirectory="+coverage(n))
			}
			return args
		}
		// node --test hands the path to a child node as given, so it gets
		// the absolute path, which no option starts like.
		return []string{"--test", "--test-reporter=tap", "--test-name-pattern=" + pattern(n), testFile(n)}
	}
	t.prepare = func(run func(string, []string, time.Duration) (executor.Result, bool)) (string, bool) {
		res, ok := run("reproduce.javascript-shape", []string{"--no-warnings", "--expose-internals", checker, testFile(1), ReproductionTestName, syntax}, 20*time.Second)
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
	t.classify = func(n int, res executor.Result) string {
		if p.runner == "node-test" {
			return classifyTAP(res, title(n))
		}
		return classifyJestReport(scratch, filepath.Base(report(n)), testFile(n), title(n), res)
	}
	source, _ := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, req.CitedPath)
	t.reach = func(n int) ReproductionReach {
		switch {
		case p.runner == "node-test":
			return v8Reach(scratch, filepath.Base(coverage(n)), cited, source, module, req.CitedStart, req.CitedEnd)
		case p.runner == "jest" || vitestCoverage:
			return istanbulReach(scratch, filepath.Join(filepath.Base(coverage(n)), "coverage-final.json"), cited, req.CitedStart, req.CitedEnd)
		}
		return ReproductionReach{State: ReachUnavailable}
	}
	return t
}

// packageType is the "type" field of the module's package.json.
func packageType(job analysis.Job, dir string) string {
	b, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, path.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(b, &pkg)
	return pkg.Type
}

// hasPackage reports an installed package in a node_modules directory of
// dir or one of its parents within the work copy.
func hasPackage(workspace, dir, name string) bool {
	for d := dir; ; d = filepath.Dir(d) {
		if info, err := os.Stat(filepath.Join(d, "node_modules", filepath.FromSlash(name), "package.json")); err == nil && info.Mode().IsRegular() {
			return true
		}
		if d == workspace || !strings.HasPrefix(d, workspace) {
			return false
		}
	}
}

var (
	jsImportLine  = regexp.MustCompile(`^(import\s[^;]+\sfrom\s+["'][^"']+["'];?|import\s+["'][^"']+["'];?|(const|let|var)\s+[^;=]+=\s*require\(\s*["'][^"']+["']\s*\);?)$`)
	jsAssertion   = regexp.MustCompile(`\bexpect\(|\bassert(\.\w+)?\(`)
	jsReachTamper = regexp.MustCompile(`takeCoverage|stopCoverage|NODE_V8_COVERAGE|__coverage__`)
	jsMockCall    = regexp.MustCompile(`\.(mock|doMock|module)\(`)
)

// javascriptShapeChecker is fixed platform text run by the operator's node
// before the test runs: it parses the assembled file with the acorn parser
// node carries (no code runs; TypeScript types are erased first) and prints
// ok only for import and require declarations followed by exactly one
// top-level call test(title, async () => { ... }); syntax for a file that
// does not parse. JSX is not parsed and reads as shape.
const javascriptShapeChecker = `'use strict';
const acorn = require('internal/deps/acorn/acorn/dist/acorn');
const fs = require('node:fs');
const [file, title, syntax] = process.argv.slice(2);
const say = (s) => { process.stdout.write(s + '\n'); process.exit(0); };
let src = fs.readFileSync(file, 'utf8');
if (syntax === 'ts') {
  try { src = require('node:module').stripTypeScriptTypes(src); } catch (e) { say('syntax'); }
}
let ast = null;
for (const sourceType of ['module', 'script']) {
  try { ast = acorn.parse(src, { ecmaVersion: 'latest', sourceType }); break; } catch (e) {}
}
if (!ast) say(syntax === 'jsx' ? 'shape' : 'syntax');
const isRequire = (n) => n && n.type === 'CallExpression' && n.callee.type === 'Identifier' && n.callee.name === 'require' &&
  n.arguments.length === 1 && n.arguments[0].type === 'Literal' && typeof n.arguments[0].value === 'string';
const body = ast.body;
let ok = body.length >= 1;
for (const n of body.slice(0, -1)) {
  if (n.type === 'ImportDeclaration') continue;
  if (n.type === 'VariableDeclaration' && n.declarations.every((d) => isRequire(d.init))) continue;
  ok = false;
}
const last = body[body.length - 1];
const call = last && last.type === 'ExpressionStatement' ? last.expression : null;
const fn = call && call.arguments && call.arguments[1];
ok = ok && !!call && call.type === 'CallExpression' && call.callee.type === 'Identifier' && call.callee.name === 'test' &&
  call.arguments.length === 2 && call.arguments[0].type === 'Literal' && call.arguments[0].value === title &&
  fn.type === 'ArrowFunctionExpression' && fn.async && fn.params.length === 0 && fn.body.type === 'BlockStatement';
say(ok ? 'ok' : 'shape');
`

// assembleJavaScript writes the runner's test call around the model's body
// and checks it; it also returns the accepted import lines.
func assembleJavaScript(runner string, module bool, base string, req ReproductionRequest) ([]byte, []string, []ReproductionCheck) {
	shape := len(req.Body) <= maxReproductionBody && len(req.Imports) <= maxImports && strings.TrimSpace(req.Body) != ""
	var imports []string
	for _, imp := range req.Imports {
		imp = strings.TrimSpace(imp)
		if len(imp) > maxImportBytes || strings.ContainsAny(imp, "\n\r\u2028\u2029") || !jsImportLine.MatchString(imp) {
			shape = false
			continue
		}
		imports = append(imports, imp)
	}
	text := strings.Join(req.Imports, "\n") + "\n" + req.Body
	mocked := false
	for _, line := range strings.Split(text, "\n") {
		if jsMockCall.MatchString(line) && regexp.MustCompile(`["'][^"']*\b`+regexp.QuoteMeta(base)+`(\.[a-z]+)?["']`).MatchString(line) {
			mocked = true
		}
	}
	return javascriptFile(runner, module, imports, ReproductionTestName, req.Body), imports, []ReproductionCheck{{CheckShape, shape},
		{CheckReachUntouched, !jsReachTamper.MatchString(text)}, {CheckAssertion, jsAssertion.MatchString(req.Body)},
		{CheckCitedReference, req.Symbol == "" || wordIn(text, req.Symbol)}, {CheckCitedNotMocked, !mocked}}
}

// javascriptFile is the test file: node --test gets its test and assert
// imports in the module system of the file, vitest its test and expect,
// jest uses its globals.
func javascriptFile(runner string, module bool, imports []string, title, body string) []byte {
	var b strings.Builder
	switch {
	case runner == "vitest":
		b.WriteString("import { test, expect } from \"vitest\";\n")
	case runner == "node-test" && module:
		b.WriteString("import test from \"node:test\";\nimport assert from \"node:assert/strict\";\n")
	case runner == "node-test":
		b.WriteString("const test = require(\"node:test\");\nconst assert = require(\"node:assert/strict\");\n")
	}
	for _, imp := range imports {
		b.WriteString(imp + "\n")
	}
	b.WriteString("\ntest(" + strconv.Quote(title) + ", async () => {\n")
	if strings.TrimSpace(body) != "" {
		b.WriteString(indent(body, "  "))
	}
	b.WriteString("});\n")
	return []byte(b.String())
}

// classifyJestReport reads the JSON report jest and vitest write: the test
// file failing with no test results did not load (not compiled); exactly
// one test may have run, the platform's (title), and a pass needs a zero
// exit.
func classifyJestReport(scratch, name, testFile, title string, res executor.Result) string {
	b, ok := readProduced(scratch, name)
	if !ok {
		return TestNotRun
	}
	var doc struct {
		TestResults []struct {
			Name             string `json:"name"`
			Status           string `json:"status"`
			AssertionResults []struct {
				Title  string `json:"title"`
				Status string `json:"status"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return TestNotRun
	}
	active, state := 0, ""
	for _, file := range doc.TestResults {
		ours := samePath(file.Name, testFile)
		if ours && len(file.AssertionResults) == 0 && file.Status == "failed" {
			return TestNotCompiled
		}
		for _, a := range file.AssertionResults {
			switch a.Status {
			case "passed", "failed":
				active++
				if ours && a.Title == title {
					state = a.Status
				}
			case "pending", "skipped", "todo", "disabled":
				if ours && a.Title == title && state == "" {
					state = TestSkipped
				}
			}
		}
	}
	switch {
	case active == 1 && state == "passed":
		return passedOnZero(TestPassed, res)
	case active == 1 && state == "failed":
		return TestFailed
	case active == 0 && state == TestSkipped:
		return TestSkipped
	}
	return TestNotRun
}

func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

var tapLine = regexp.MustCompile(`^(not )?ok \d+ - (.*?)(?: # (SKIP|TODO)\b.*)?$`)

// classifyTAP reads node --test's TAP: the top-level results at column 0.
// One result named after the test file is the file failing to load.
func classifyTAP(res executor.Result, title string) string {
	var results [][]string
	for _, line := range strings.Split(string(res.Stdout.Data), "\n") {
		if m := tapLine.FindStringSubmatch(line); m != nil {
			results = append(results, m)
		}
	}
	if len(results) != 1 {
		return TestNotRun
	}
	m := results[0]
	if m[2] != title {
		if m[1] != "" && strings.Contains(m[2], "codeye-reproduction") {
			return TestNotCompiled
		}
		return TestNotRun
	}
	switch {
	case m[3] != "":
		return TestSkipped
	case m[1] != "":
		return TestFailed
	}
	return passedOnZero(TestPassed, res)
}

// maxCoordinate bounds a line or column of a coverage report, so span
// arithmetic cannot overflow.
const maxCoordinate = 1 << 30

// istanbulPos is a line and column of istanbul's report; a null or absent
// column is the end of the line.
type istanbulPos struct {
	Line   int  `json:"line"`
	Column *int `json:"column"`
}

func (p istanbulPos) col() int {
	if p.Column == nil {
		return maxCoordinate
	}
	return *p.Column
}

func (p istanbulPos) valid() bool {
	return p.Line >= 1 && p.Line <= maxCoordinate && p.col() >= 0 && p.col() <= maxCoordinate
}

// before reports whether p is at or before q.
func (p istanbulPos) before(q istanbulPos) bool {
	return p.Line < q.Line || p.Line == q.Line && p.col() <= q.col()
}

type istanbulRange struct {
	Start istanbulPos `json:"start"`
	End   istanbulPos `json:"end"`
}

func (r istanbulRange) valid() bool { return r.Start.valid() && r.End.valid() && r.Start.before(r.End) }

// istanbulReach reads coverage-final.json: a cited line is executed when
// the narrowest statement that holds it lies inside a function (fnMap) and
// has a count. Statements outside every function run on loading and do not
// count. The cited file must be in the report; anything unreadable is
// unavailable.
func istanbulReach(scratch, name, cited string, start, end int) ReproductionReach {
	b, ok := readProduced(scratch, name)
	if !ok {
		return ReproductionReach{State: ReachUnavailable}
	}
	var doc map[string]struct {
		Path         string                   `json:"path"`
		StatementMap map[string]istanbulRange `json:"statementMap"`
		FnMap        map[string]struct {
			Loc istanbulRange `json:"loc"`
		} `json:"fnMap"`
		S map[string]int `json:"s"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return ReproductionReach{State: ReachUnavailable}
	}
	for key, file := range doc {
		if !samePath(key, cited) && !samePath(file.Path, cited) {
			continue
		}
		for _, st := range file.StatementMap {
			if !st.valid() {
				return ReproductionReach{State: ReachUnavailable}
			}
		}
		for _, fn := range file.FnMap {
			if !fn.Loc.valid() {
				return ReproductionReach{State: ReachUnavailable}
			}
		}
		executed := map[int]bool{}
		for l := start; l <= end; l++ {
			best := ""
			for id, st := range file.StatementMap {
				if st.Start.Line > l || st.End.Line < l {
					continue
				}
				if best == "" || narrower(st, file.StatementMap[best]) {
					best = id
				}
			}
			if best == "" {
				continue
			}
			count, ok := file.S[best]
			if !ok {
				return ReproductionReach{State: ReachUnavailable}
			}
			st := file.StatementMap[best]
			inFunction := false
			for _, fn := range file.FnMap {
				if fn.Loc.Start.before(st.Start) && st.End.before(fn.Loc.End) {
					inFunction = true
				}
			}
			executed[l] = inFunction && count > 0
		}
		return reachOf(executed, start, end)
	}
	return ReproductionReach{State: ReachUnavailable}
}

// narrower reports whether a spans fewer lines than b, or as many lines and
// fewer columns; coordinates are bounded by maxCoordinate.
func narrower(a, b istanbulRange) bool {
	al, bl := a.End.Line-a.Start.Line, b.End.Line-b.Start.Line
	if al != bl {
		return al < bl
	}
	return a.End.col()-a.Start.col() < b.End.col()-b.Start.col()
}

// v8Reach reads the NODE_V8_COVERAGE files of every process: a cited line
// is executed when the narrowest range at its first non-blank character has
// a count and is not the script's own top-level range (module loading runs
// that whether or not the test calls the code). Offsets are UTF-16 units of
// the cited file's text; an ES module's text is compiled without a leading
// byte order mark, a CommonJS module's with it.
func v8Reach(scratch, dir, cited string, source []byte, module bool, start, end int) ReproductionReach {
	files, ok := readProducedDir(scratch, dir)
	if !ok || len(source) == 0 {
		return ReproductionReach{State: ReachUnavailable}
	}
	if module {
		source = bytes.TrimPrefix(source, []byte("\uFEFF"))
	}
	type rng struct {
		Start  int `json:"startOffset"`
		End    int `json:"endOffset"`
		Count  int `json:"count"`
		script bool
	}
	var ranges []rng
	seen := false
	for _, b := range files {
		var doc struct {
			Result []struct {
				URL       string `json:"url"`
				Functions []struct {
					FunctionName string `json:"functionName"`
					Ranges       []rng  `json:"ranges"`
				} `json:"functions"`
			} `json:"result"`
		}
		if json.Unmarshal(b, &doc) != nil {
			return ReproductionReach{State: ReachUnavailable}
		}
		for _, script := range doc.Result {
			u, err := url.Parse(script.URL)
			if err != nil || u.Scheme != "file" || !samePath(u.Path, cited) {
				continue
			}
			seen = true
			for i, f := range script.Functions {
				top := i == 0 && f.FunctionName == "" && len(f.Ranges) > 0 && f.Ranges[0].Start == 0
				for _, r := range f.Ranges {
					if r.Start < 0 || r.End < r.Start || r.End > maxCoordinate {
						return ReproductionReach{State: ReachUnavailable}
					}
					r.script = top
					ranges = append(ranges, r)
				}
			}
		}
	}
	if !seen {
		return ReproductionReach{State: ReachUnavailable}
	}
	offsets := lineOffsets(string(source))
	executed := map[int]bool{}
	for l := start; l <= end && l <= len(offsets); l++ {
		off := offsets[l-1]
		if off < 0 {
			continue
		}
		best := -1
		for i, r := range ranges {
			if r.Start <= off && off < r.End && (best < 0 || r.End-r.Start < ranges[best].End-ranges[best].Start) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		executed[l] = !ranges[best].script && ranges[best].Count > 0
	}
	return reachOf(executed, start, end)
}

// lineOffsets is the UTF-16 offset of each line's first non-blank
// character, -1 for a blank line.
func lineOffsets(text string) []int {
	var out []int
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		first := -1
		at := offset
		for _, r := range line {
			if first < 0 && r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\uFEFF' {
				first = at
			}
			at += len(utf16.Encode([]rune{r}))
		}
		out = append(out, first)
		offset = at
	}
	return out
}

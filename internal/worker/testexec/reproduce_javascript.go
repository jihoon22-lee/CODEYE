package testexec

import (
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
	t.file, t.checks = assembleJavaScript(p.runner, module, base, req)
	workspace := job.Snapshot.WorkspaceDir
	dir := filepath.Join(workspace, filepath.FromSlash(p.dir))
	rel := func(snapshotPath string) string {
		if p.dir == "." {
			return snapshotPath
		}
		return strings.TrimPrefix(snapshotPath, p.dir+"/")
	}
	testFile := filepath.Join(workspace, filepath.FromSlash(t.testPath))
	cited := filepath.Join(workspace, filepath.FromSlash(req.CitedPath))
	env := nativeEnv(joinPath([]string{filepath.Dir(r.h.tools.Node)}, r.h.toolPath()))
	env["npm_config_offline"], env["npm_config_audit"], env["npm_config_fund"], env["CI"] = "true", "false", "false", "true"
	t.spec = executor.Spec{Executable: r.h.tools.Node}
	report := func(n int) string { return filepath.Join(scratch, "report-"+strconv.Itoa(n)+".json") }
	coverage := func(n int) string { return filepath.Join(scratch, "coverage-"+strconv.Itoa(n)) }
	pattern := "^" + ReproductionTestName + "$"
	vitestCoverage := p.runner == "vitest" && hasPackage(workspace, dir, "@vitest/coverage-v8")
	t.env = func(n int) map[string]string {
		e := copyEnv(env)
		if p.runner == "node-test" && n > 0 {
			e["NODE_V8_COVERAGE"] = coverage(n)
		}
		return e
	}
	t.args = func(n int) []string {
		os.Remove(report(n))
		os.RemoveAll(coverage(n))
		switch p.runner {
		case "jest":
			return []string{r.h.tools.Npm, "--offline", "run", p.args[0], "--", "--json", "--outputFile=" + report(n), "--runTestsByPath", rel(t.testPath),
				"--testNamePattern", pattern, "--coverage", "--coverageProvider=v8", "--collectCoverageFrom=" + rel(req.CitedPath),
				"--coverageReporters=json", "--coverageDirectory=" + coverage(n), "--coverageThreshold={}"}
		case "vitest":
			args := []string{r.h.tools.Npm, "--offline", "run", p.args[0], "--", "--run", rel(t.testPath), "-t", pattern, "--reporter=json", "--outputFile=" + report(n)}
			if vitestCoverage {
				args = append(args, "--coverage.enabled", "--coverage.provider=v8", "--coverage.include="+rel(req.CitedPath),
					"--coverage.reporter=json", "--coverage.reportsDirectory="+coverage(n))
			}
			return args
		}
		return []string{"--test", "--test-reporter=tap", "--test-name-pattern=" + pattern, rel(t.testPath)}
	}
	t.classify = func(n int, res executor.Result) string {
		if p.runner == "node-test" {
			return classifyTAP(res)
		}
		return classifyJestReport(report(n), testFile)
	}
	source, _ := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, req.CitedPath)
	t.reach = func(n int) ReproductionReach {
		switch {
		case p.runner == "node-test":
			return v8Reach(coverage(n), cited, source, req.CitedStart, req.CitedEnd)
		case p.runner == "jest" || vitestCoverage:
			return istanbulReach(filepath.Join(coverage(n), "coverage-final.json"), cited, req.CitedStart, req.CitedEnd)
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

// assembleJavaScript writes the runner's test call around the model's body;
// node --test gets its test and assert imports in the module system of the
// file, vitest its test and expect, jest uses its globals.
func assembleJavaScript(runner string, module bool, base string, req ReproductionRequest) ([]byte, []ReproductionCheck) {
	shape := len(req.Body) <= maxReproductionBody && len(req.Imports) <= maxImports && strings.TrimSpace(req.Body) != ""
	var b strings.Builder
	switch {
	case runner == "vitest":
		b.WriteString("import { test, expect } from \"vitest\";\n")
	case runner == "node-test" && module:
		b.WriteString("import test from \"node:test\";\nimport assert from \"node:assert/strict\";\n")
	case runner == "node-test":
		b.WriteString("const test = require(\"node:test\");\nconst assert = require(\"node:assert/strict\");\n")
	}
	for _, imp := range req.Imports {
		imp = strings.TrimSpace(imp)
		if len(imp) > maxImportBytes || !jsImportLine.MatchString(imp) {
			shape = false
			continue
		}
		b.WriteString(imp + "\n")
	}
	b.WriteString("\ntest(" + strconv.Quote(ReproductionTestName) + ", async () => {\n")
	b.WriteString(indent(req.Body, "  "))
	b.WriteString("});\n")
	text := strings.Join(req.Imports, "\n") + "\n" + req.Body
	mocked := false
	for _, line := range strings.Split(text, "\n") {
		if jsMockCall.MatchString(line) && regexp.MustCompile(`["'][^"']*\b`+regexp.QuoteMeta(base)+`(\.[a-z]+)?["']`).MatchString(line) {
			mocked = true
		}
	}
	return []byte(b.String()), []ReproductionCheck{{CheckShape, shape}, {CheckReachUntouched, !jsReachTamper.MatchString(text)},
		{CheckAssertion, jsAssertion.MatchString(req.Body)}, {CheckCitedReference, req.Symbol == "" || wordIn(text, req.Symbol)},
		{CheckCitedNotMocked, !mocked}}
}

// classifyJestReport reads the JSON report jest and vitest write: the test
// file failing with no test results did not load (not compiled); exactly
// one test may have run, the platform's.
func classifyJestReport(p, testFile string) string {
	b, err := os.ReadFile(p)
	if err != nil {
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
				if ours && a.Title == ReproductionTestName {
					state = a.Status
				}
			case "pending", "skipped", "todo", "disabled":
				if ours && a.Title == ReproductionTestName && state == "" {
					state = TestSkipped
				}
			}
		}
	}
	switch {
	case active == 1 && state == "passed":
		return TestPassed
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
func classifyTAP(res executor.Result) string {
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
	if m[2] != ReproductionTestName {
		if m[1] != "" && strings.Contains(m[2], "codeye-reproduction.test") {
			return TestNotCompiled
		}
		return TestNotRun
	}
	switch {
	case m[3] != "":
		return TestSkipped
	case m[1] != "":
		return TestFailed
	case res.ExitCode != nil && *res.ExitCode == 0:
		return TestPassed
	}
	return TestNotRun
}

// istanbulReach reads coverage-final.json: a cited line is executed when
// the narrowest statement that holds it has a count. The cited file must be
// in the report; anything unreadable is unavailable.
func istanbulReach(p, cited string, start, end int) ReproductionReach {
	b, err := os.ReadFile(p)
	if err != nil {
		return ReproductionReach{State: ReachUnavailable}
	}
	type pos struct{ Line, Column int }
	var doc map[string]struct {
		Path         string `json:"path"`
		StatementMap map[string]struct {
			Start pos `json:"start"`
			End   pos `json:"end"`
		} `json:"statementMap"`
		S map[string]int `json:"s"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return ReproductionReach{State: ReachUnavailable}
	}
	for key, file := range doc {
		if !samePath(key, cited) && !samePath(file.Path, cited) {
			continue
		}
		executed := map[int]bool{}
		for l := start; l <= end; l++ {
			best, span := "", -1
			for id, st := range file.StatementMap {
				if st.Start.Line > l || st.End.Line < l {
					continue
				}
				w := (st.End.Line-st.Start.Line)*1_000_000 + st.End.Column - st.Start.Column
				if span < 0 || w < span {
					best, span = id, w
				}
			}
			if best == "" {
				continue
			}
			count, ok := file.S[best]
			if !ok {
				return ReproductionReach{State: ReachUnavailable}
			}
			executed[l] = count > 0
		}
		return reachOf(executed, start, end)
	}
	return ReproductionReach{State: ReachUnavailable}
}

// v8Reach reads the NODE_V8_COVERAGE files of every process: a cited line
// is executed when the narrowest range at its first non-blank character has
// a count and is not the script's own top-level range (module loading runs
// that whether or not the test calls the code). Offsets are UTF-16 units of
// the cited file's text.
func v8Reach(dir, cited string, source []byte, start, end int) ReproductionReach {
	entries, err := os.ReadDir(dir)
	if err != nil || len(source) == 0 {
		return ReproductionReach{State: ReachUnavailable}
	}
	type rng struct {
		Start  int `json:"startOffset"`
		End    int `json:"endOffset"`
		Count  int `json:"count"`
		script bool
	}
	var ranges []rng
	seen := false
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return ReproductionReach{State: ReachUnavailable}
		}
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

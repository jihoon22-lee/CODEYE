package testexec

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// goTarget runs the test as an internal test of the cited file's package:
// go test -run of the one test name with statement coverage of the package.
func (r *Reproducer) goTarget(job analysis.Job, req ReproductionRequest, files map[string]source.Entry, scratch string) reproductionTarget {
	t := reproductionTarget{language: "go", runner: "go-test", testName: goReproductionName}
	if r.h.goTool == nil {
		t.unsupported = ReproductionTool
		return t
	}
	mods, _, err := govet.PlanModules(job.Snapshot.Manifest, job.Scope, goKey, "Go")
	if err != nil {
		t.unsupported = ReproductionFramework
		return t
	}
	var mod *govet.ModuleTask
	best := -1
	for i, m := range mods {
		if (m.ModuleDir == "." || strings.HasPrefix(req.CitedPath, m.ModuleDir+"/")) && len(m.ModuleDir) > best {
			mod, best = &mods[i], len(m.ModuleDir)
		}
	}
	if mod == nil {
		// A Go file outside the planned modules (no go.mod, beyond the
		// module limit or out of scope) has no package to test it in.
		t.unsupported = ReproductionFramework
		return t
	}
	t.moduleDir = mod.ModuleDir
	pkgDir := path.Dir(req.CitedPath)
	t.testPath = path.Join(pkgDir, "codeye_reproduction_test.go")
	body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, req.CitedPath)
	if err != nil {
		t.unsupported = ReproductionRequestInvalid
		return t
	}
	clause, err := parser.ParseFile(token.NewFileSet(), "", body, parser.PackageClauseOnly)
	if err != nil {
		t.unsupported = ReproductionNotBuildable
		return t
	}
	t.file, t.checks = assembleGo(clause.Name.Name, req)
	t.baselinePath = path.Join(pkgDir, "codeye_reproduction_baseline_test.go")
	t.baseline = []byte("package " + clause.Name.Name + "\n\nimport \"testing\"\n\nfunc " + goBaselineName + "(t *testing.T) {}\n")
	cache, _, _ := r.h.goTool.ModuleCache(job, mod.Key, goKey, mod.ModuleDir)
	if cache == "" {
		cache = filepath.Join(scratch, "mod-cache")
	}
	env := r.h.goTool.Env(filepath.Join(scratch, "go-cache"), filepath.Join(scratch, "gopath"), cache)
	if err := govet.DisableTelemetry(env, filepath.Join(scratch, "config")); err != nil {
		t.unsupported = "scratch_unavailable"
		return t
	}
	t.spec = executor.Spec{Executable: r.h.goTool.Executable()}
	t.env = func(int) map[string]string { return copyEnv(env) }
	rel := "."
	if mod.ModuleDir != "." {
		rel = strings.TrimPrefix(pkgDir, mod.ModuleDir+"/")
		if pkgDir == mod.ModuleDir {
			rel = "."
		}
	} else {
		rel = pkgDir
	}
	// A directory name holding "..." would make the package path a
	// wildcard that runs other packages' tests.
	if strings.Contains(rel, "...") {
		t.unsupported = ReproductionPathUnsafe
		return t
	}
	pattern := "./" + rel
	if rel == "." {
		pattern = "."
	}
	coverName := func(n int) string { return "cover-" + strconv.Itoa(n) + ".out" }
	cover := func(n int) string { return filepath.Join(scratch, coverName(n)) }
	t.args = func(n int) []string {
		os.Remove(cover(n))
		name := goReproductionName
		if n == 0 {
			name = goBaselineName
		}
		return []string{"test", "-json", "-vet=off", "-count=1", "-timeout=150s", "-run", "^" + name + "$",
			"-covermode=set", "-coverprofile=" + cover(n), pattern}
	}
	testRel := strings.TrimPrefix(t.testPath, mod.ModuleDir+"/")
	if mod.ModuleDir == "." {
		testRel = t.testPath
	}
	t.classify = func(n int, res executor.Result) string {
		if n == 0 {
			return classifyGo(res, testRel, goBaselineName)
		}
		return classifyGo(res, testRel, goReproductionName)
	}
	var modulePath string
	t.prepare = func(run func(string, []string, time.Duration) (executor.Result, bool)) (string, bool) {
		res, ok := run("reproduce.go-module", []string{"mod", "edit", "-json"}, 20*time.Second)
		if !ok || res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 {
			return ReproductionNotBuildable, false
		}
		p, replaces, parsed := govet.ParseModEdit(res.Stdout.Data)
		if !parsed {
			return ReproductionNotBuildable, false
		}
		if len(govet.EscapingReplaces(replaces, mod.ModuleDir)) > 0 {
			return "replace_outside_snapshot", false
		}
		modulePath = p
		return "", true
	}
	citedRel := strings.TrimPrefix(req.CitedPath, mod.ModuleDir+"/")
	if mod.ModuleDir == "." {
		citedRel = req.CitedPath
	}
	t.reach = func(n int) ReproductionReach {
		if modulePath == "" {
			return ReproductionReach{State: ReachUnavailable}
		}
		return goReach(scratch, coverName(n), modulePath+"/"+citedRel, req.CitedStart, req.CitedEnd)
	}
	return t
}

func copyEnv(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}

// assembleGo writes the test file around the model's imports and body and
// checks it. A file that does not parse comes back empty with a failed
// shape check: the model's code did not compile.
func assembleGo(pkg string, req ReproductionRequest) ([]byte, []ReproductionCheck) {
	var b strings.Builder
	b.WriteString("package " + pkg + "\n\nimport (\n\t\"testing\"\n")
	shape := len(req.Body) <= maxReproductionBody && len(req.Imports) <= maxImports
	for _, imp := range req.Imports {
		imp = strings.TrimSpace(imp)
		if imp == "" || len(imp) > maxImportBytes || strings.ContainsAny(imp, "\n\r;") {
			shape = false
			continue
		}
		if !strings.Contains(imp, "\"") {
			imp = strconv.Quote(imp)
		}
		if imp == `"testing"` {
			continue
		}
		b.WriteString("\t" + imp + "\n")
	}
	b.WriteString(")\n\nfunc " + goReproductionName + "(t *testing.T) {\n")
	b.WriteString(indent(req.Body, "\t"))
	b.WriteString("}\n")
	file := []byte(b.String())
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "codeye_reproduction_test.go", file, parser.ParseComments)
	if err != nil {
		return nil, []ReproductionCheck{{CheckShape, false}}
	}
	// One function, the platform's, and imports only: a body that closed the
	// function to declare more (TestMain, init, other tests) is refused.
	var fn *ast.FuncDecl
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if fn != nil || d.Recv != nil || d.Name.Name != goReproductionName {
				shape = false
			}
			fn = d
		case *ast.GenDecl:
			if d.Tok != token.IMPORT {
				shape = false
			}
		}
	}
	untouched := true
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "C" || p == "unsafe" {
			untouched = false
		}
	}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:") || strings.HasPrefix(c.Text, "// +build") {
				untouched = false
			}
		}
	}
	asserts, named := false, req.Symbol == ""
	if fn != nil && fn.Body != nil {
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok && x.Name == "t" {
						switch sel.Sel.Name {
						case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
							asserts = true
						}
					}
				}
			case *ast.Ident:
				named = named || n.Name == req.Symbol
			case *ast.SelectorExpr:
				named = named || n.Sel.Name == req.Symbol
			}
			return true
		})
	}
	return file, []ReproductionCheck{{CheckShape, shape && fn != nil}, {CheckReachUntouched, untouched}, {CheckAssertion, asserts},
		{CheckCitedReference, named}, {CheckCitedNotMocked, true}}
}

// indent prefixes every non-empty line of body.
func indent(body, prefix string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(strings.ReplaceAll(body, "\r\n", "\n"), "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			b.WriteString(prefix)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// goEvent is one line of go test -json.
type goEvent struct {
	Action, Package, Test, ImportPath, Output, FailedBuild string
}

// classifyGo reads go test -json: a build failure whose message names the
// test file is the test's (not compiled), any other is the package's; else
// exactly the named test must have run at the top level, and a pass needs
// a zero exit.
func classifyGo(res executor.Result, testRel, test string) string {
	var buildFailed, inTest bool
	ran := map[string]bool{}
	final := ""
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout.Data))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var e goEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch {
		case e.Action == "build-output":
			line := strings.TrimPrefix(e.Output, "./")
			if strings.HasPrefix(line, testRel+":") || strings.HasPrefix(line, path.Base(testRel)+":") {
				inTest = true
			}
		case e.Action == "build-fail" || e.FailedBuild != "":
			buildFailed = true
		case e.Test != "" && !strings.Contains(e.Test, "/"):
			switch e.Action {
			case "run":
				ran[e.Test] = true
			case "pass", "fail", "skip":
				if e.Test == test {
					final = e.Action
				}
			}
		}
	}
	if buildFailed {
		if inTest {
			return TestNotCompiled
		}
		if strings.Contains(string(res.Stderr.Data)+string(res.Stdout.Data), "module lookup disabled by GOPROXY=off") {
			return ReproductionDependencies
		}
		return TestNotBuildable
	}
	if len(ran) != 1 || !ran[test] {
		return TestNotRun
	}
	switch final {
	case "pass":
		return passedOnZero(TestPassed, res)
	case "fail":
		return TestFailed
	case "skip":
		return TestSkipped
	}
	return TestNotRun
}

// goReach reads a set-mode cover profile: a block with a count marks its
// lines executed (the end line only when the block reaches into it). The
// profile must be complete and name the cited file; anything else is
// unavailable, never a pass.
func goReach(scratch, profile, file string, start, end int) ReproductionReach {
	b, ok := readProduced(scratch, profile)
	if !ok || !bytes.HasPrefix(b, []byte("mode: ")) {
		return ReproductionReach{State: ReachUnavailable}
	}
	seen := false
	executed := map[int]bool{}
	for _, line := range strings.Split(string(b), "\n")[1:] {
		if line == "" {
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			return ReproductionReach{State: ReachUnavailable}
		}
		var sl, sc, el, ec, stmts, count int
		if _, err := fmt.Sscanf(rest, "%d.%d,%d.%d %d %d", &sl, &sc, &el, &ec, &stmts, &count); err != nil {
			return ReproductionReach{State: ReachUnavailable}
		}
		if sl < 1 || el < sl || sc < 0 || ec < 0 || stmts < 0 || count < 0 {
			return ReproductionReach{State: ReachUnavailable}
		}
		if name != file {
			continue
		}
		seen = true
		if count == 0 {
			continue
		}
		last := el
		if ec <= 1 {
			last = el - 1
		}
		// Only the cited lines matter; the profile is written by the test
		// process, so its ranges are never walked beyond them.
		for l := max(sl, start); l <= min(last, end); l++ {
			executed[l] = true
		}
	}
	if !seen {
		return ReproductionReach{State: ReachUnavailable}
	}
	return reachOf(executed, start, end)
}

// reachOf lists the executed cited lines.
func reachOf(executed map[int]bool, start, end int) ReproductionReach {
	var lines []int
	for l := start; l <= end; l++ {
		if executed[l] {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ReproductionReach{State: ReachMissing}
	}
	return ReproductionReach{State: ReachConfirmed, Executed: lines}
}

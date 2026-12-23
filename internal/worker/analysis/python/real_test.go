package python

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Real-tool tests (docs/analyzers/python.md#importstub-공백). Each is skipped unless its tool is named
// by CODEYE_TEST_RUFF, CODEYE_TEST_MYPY, CODEYE_TEST_BANDIT or
// CODEYE_TEST_PYRIGHT (+ CODEYE_TEST_NODE). The fixture projects are in
// fixtures/python/. With CODEYE_PYTHON_CAPTURE=<dir> the tool streams are
// written there for the replay tests (see replay_test.go).

// loadFixture reads fixtures/python/<name> as a file map.
func loadFixture(t *testing.T, name string) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "fixtures", "python", name)
	files := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		files[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return files
}

type realRun struct {
	res analysis.TaskResult
	doc obsdoc.Document
	raw []byte
	fx  fixture
	rr  *recordingRunner
}

// runReal runs one task of a on a fixture through the real executor and
// checks what every real run must hold: the source and snapshot are
// unchanged, no tool cache or bytecode is left in the workspace, and the
// envelope names no node path.
func runReal(t *testing.T, a planner, fixtureName, key string, extra ...string) realRun {
	t.Helper()
	r := runWith(t, a, fixtureName, key, &executor.Executor{}, extra...)
	for i, res := range r.rr.results {
		// docs/ANALYZERS.md#실행-규칙: no tool leaves a background child (daemon, worker
		// process, telemetry) behind; cleanup is confirmed for every run.
		if res.Cleanup != executor.CleanupConfirmed || res.LeftoverKilled {
			t.Fatalf("execution %d cleanup %s leftover %v", i, res.Cleanup, res.LeftoverKilled)
		}
	}
	capture(t, fixtureName, key, r)
	return r
}

// runWith is runReal through runner (the real executor or a replay).
// editJob, when set by a test, changes the job runWith runs (not in
// parallel tests).
var editJob func(*analysis.Job)

func runWith(t *testing.T, a planner, fixtureName, key string, runner executor.Runner, extra ...string) realRun {
	t.Helper()
	files := loadFixture(t, fixtureName)
	fx := newFixture(t, files, domain.Scope{})
	if editJob != nil {
		editJob(&fx.Job)
	}
	before, snapBefore := packtest.TreeHash(t, fx.SourceRoot), packtest.TreeHash(t, fx.Job.Snapshot.SnapshotDir)
	rr := &recordingRunner{inner: runner}
	res := packtest.RunTask(t, a, fx.Job, key, rr)
	doc, raw := readEnvelope(t, fx.Job, res)
	if packtest.TreeHash(t, fx.SourceRoot) != before || packtest.TreeHash(t, fx.Job.Snapshot.SnapshotDir) != snapBefore {
		t.Fatal("source or snapshot changed")
	}
	_ = filepath.WalkDir(fx.Job.Snapshot.WorkspaceDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && slices.Contains([]string{".ruff_cache", ".mypy_cache", "__pycache__", "PLUGIN_EXECUTED"}, d.Name()) {
			t.Errorf("workspace has %s", p)
		}
		return nil
	})
	for _, s := range rr.specs {
		if s.Dir != filepath.Join(fx.Job.Snapshot.WorkspaceDir, filepath.FromSlash(doc.Module.Dir)) || s.Timeout <= 0 || s.Env["PATH"] == "" || len(s.Env) > 6 {
			t.Fatalf("spec %+v", s)
		}
		for _, arg := range s.Args {
			if strings.Contains(arg, fx.SourceRoot) {
				t.Fatalf("argv names the source root: %v", s.Args)
			}
		}
	}
	paths := append([]string{fx.SourceRoot, fx.Job.Snapshot.WorkspaceDir, fx.Job.Scratch, fx.Job.Snapshot.Root, os.Getenv("HOME")}, extra...)
	packtest.AssertNoNodePaths(t, raw, paths...)
	return realRun{res: res, doc: doc, raw: raw, fx: fx, rr: rr}
}

func wantStatus(t *testing.T, r realRun, status domain.TaskStatus, class string) {
	t.Helper()
	if r.res.Status != status || r.doc.Outcome.ExitClass != class {
		t.Fatalf("outcome %s/%s %+v tool errors %+v\n%s", r.res.Status, r.res.Reason, r.doc.Outcome, r.doc.ToolErrors, r.raw)
	}
}

func wantProcessed(t *testing.T, d obsdoc.Document, want ...string) {
	t.Helper()
	if !slices.Equal(d.Coverage.ProcessedPaths, want) {
		t.Fatalf("processed %v, want %v (coverage %+v)", d.Coverage.ProcessedPaths, want, d.Coverage)
	}
}

func wantTarget(t *testing.T, d obsdoc.Document, version, source string) {
	t.Helper()
	if d.Target.Properties["python_version"] != version || d.Target.Properties["python_version_source"] != source {
		t.Fatalf("target %+v", d.Target.Properties)
	}
}

// findObs returns the active observations of rule.
func findObs(d obsdoc.Document, rule string) []obsdoc.Observation {
	var out []obsdoc.Observation
	for _, o := range d.Observations {
		if o.RuleID == rule && !o.Suppressed {
			out = append(out, o)
		}
	}
	return out
}

// snapshotLine is line n (1-based) of a fixture file.
func snapshotLine(t *testing.T, fx fixture, rel string, n int) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fx.Job.Snapshot.SnapshotDir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(b), "\n")[n-1]
}

// ---- ruff ----

// TC-108: ruff on the findings project. Exit 1 with findings is
// success_with_findings; the CODEYE rule pack is applied in isolation (no S
// rules: bandit owns security), the target version comes from
// requires-python, rune columns become byte columns, every planned file is
// processed (the .pyi stub included) and nothing is cached in the workspace.
func TestRealRuffFindings(t *testing.T) {
	checkRuffFindings(t, runReal(t, newRuffT(t), "findings", "ruff"))
}

func checkRuffFindings(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantProcessed(t, r.doc, "app/__init__.py", "app/core.py", "app/stubs.pyi")
	wantTarget(t, r.doc, "3.11", SourceRequiresPython)
	got := rulesOf(r.doc, false)
	for _, rule := range []string{"F401", "E711", "E722", "B006", "F821"} {
		if got[rule] != 1 {
			t.Fatalf("rule %s: %v", rule, got)
		}
	}
	for rule := range got {
		if strings.HasPrefix(rule, "S") {
			t.Fatalf("ruff S rule ran: %v", got)
		}
	}
	o := findObs(r.doc, "F821")[0]
	line := snapshotLine(t, r.fx, "app/core.py", o.Location.StartLine)
	if o.Location.ColumnUnit != "byte" || !strings.HasPrefix(line[o.Location.StartCol-1:], "undefined_suffix") || line[o.Location.StartCol-1:o.Location.EndCol-1] != "undefined_suffix" {
		t.Fatalf("F821 location %+v on %q", o.Location, line)
	}
	rp := r.doc.RulePack
	if rp.RepositoryConfig != obsdoc.RepoConfigOverridden || rp.SourceSuppressions != obsdoc.SuppressReported || len(rp.UnreportedSuppressionRules) != 0 {
		t.Fatalf("rule pack %+v", rp)
	}
	var names []string
	for _, e := range r.doc.Executions {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"ruff.version", "ruff.files", "ruff.check", "ruff.check-ignore-noqa"}) {
		t.Fatalf("executions %v", names)
	}
	check := r.rr.specs[2]
	if !slices.Contains(check.Args, "--isolated") || !slices.Contains(check.Args, "--no-cache") || !slices.Contains(check.Args, "--target-version") ||
		check.Env["RUFF_CACHE_DIR"] == "" || !strings.HasPrefix(check.Env["RUFF_CACHE_DIR"], r.fx.Job.Scratch) {
		t.Fatalf("check spec %v %v", check.Args, check.Env)
	}
	if r.doc.Tool.Version == nil || !r.doc.Tool.VersionTested {
		t.Fatalf("tool %+v", r.doc.Tool)
	}
}

func TestRealRuffClean(t *testing.T) { checkRuffClean(t, runReal(t, newRuffT(t), "clean", "ruff")) }

func checkRuffClean(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithoutFindings)
	wantProcessed(t, r.doc, "pkg/__init__.py", "pkg/util.py")
	wantTarget(t, r.doc, "3.12", SourceVersionFile)
	if len(r.doc.Observations) != 0 || r.doc.Coverage.Units[UnitAnalyzedClean] != 2 {
		t.Fatalf("clean %+v %+v", r.doc.Observations, r.doc.Coverage)
	}
}

// TC-109: every ruff suppression form of the fixture (# noqa: X, bare
// # noqa, # ruff: noqa: X) is reported through the --ignore-noqa run.
func TestRealRuffSuppressionsReported(t *testing.T) {
	checkRuffSuppressionsReported(t, runReal(t, newRuffT(t), "suppressions", "ruff"))
}

func checkRuffSuppressionsReported(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	if active, hidden := rulesOf(r.doc, false), rulesOf(r.doc, true); active["F401"] != 1 || hidden["F401"] != 3 || len(active) != 1 || len(hidden) != 1 {
		t.Fatalf("active %v suppressed %v", active, hidden)
	}
	if !hasLimit(r.doc, LimSuppressed) || r.doc.RulePack.SourceSuppressions != obsdoc.SuppressReported {
		t.Fatalf("limitations %v rule pack %+v", r.doc.Limitations, r.doc.RulePack)
	}
	for _, o := range r.doc.Observations {
		if o.Suppressed && !slices.Contains([]string{"sup/ruff_line.py", "sup/ruff_file.py"}, *o.Path) {
			t.Fatalf("suppressed %+v", o)
		}
	}
}

// Repository ruff configuration is overridden: ruff.toml selects only E501,
// yet the CODEYE selection reports F401.
func TestRealRuffRepositoryConfigOverridden(t *testing.T) {
	r := runReal(t, newRuffT(t), "config", "ruff")
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	if got := rulesOf(r.doc, false); got["F401"] != 1 || got["E501"] != 0 {
		t.Fatalf("rules %v", got)
	}
}

// A syntax error is a tool error of that file, never an observation, and
// the task fails: the file was not analyzed.
func TestRealRuffSyntaxError(t *testing.T) {
	checkRuffSyntaxError(t, runReal(t, newRuffT(t), "syntax", "ruff"))
}

// One file that does not parse leaves the rest analyzed: the task succeeds
// with the file as a syntax_error unit and its syntax error as observation.
func checkRuffSyntaxError(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	checkUnparsable(t, r, "invalid-syntax", []string{"ok.py"}, "broken.py")
}

// TC-191: two unparsable files (a syntax error and Python 2 print) next to a
// healthy file with a real finding: the finding stands, each broken file is
// one syntax observation and a syntax_error unit.
func TestRealRuffUnparsableFiles(t *testing.T) {
	checkRuffUnparsable(t, runReal(t, newRuffT(t), "syntaxmix", "ruff"))
}

func checkRuffUnparsable(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "invalid-syntax", []string{"app.py"}, "broken.py", "legacy.py")
	if got := findObs(r.doc, "E722"); len(got) != 1 || *got[0].Path != "app.py" {
		t.Fatalf("E722 on app.py: %+v", got)
	}
}

// Nested modules are separate tasks with their own target version; skipped
// directories (venv, hidden) are never analyzed.
func TestRealRuffNestedModules(t *testing.T) {
	a := newRuffT(t)
	r := runReal(t, a, "nested", "ruff")
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantProcessed(t, r.doc, "root_mod.py")
	wantTarget(t, r.doc, "3.10", SourceRequiresPython)
	sub := runReal(t, a, "nested", "ruff.m01")
	wantStatus(t, sub, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantProcessed(t, sub.doc, "sub/pkg/__init__.py", "sub/pkg/m.py")
	wantTarget(t, sub.doc, "3.13", SourceRequiresPython)
	if sub.doc.Module.Dir != "sub" || findObs(sub.doc, "F401")[0].Unit != "sub/pkg/m.py" {
		t.Fatalf("sub module %+v %+v", sub.doc.Module, sub.doc.Observations)
	}
}

// docs/analyzers/python.md#python-엔진-중복: the overlap fixture's constructs are ruff findings; the
// type checkers' same checks are disabled (see the mypy and pyright tests).
func TestRealRuffOverlap(t *testing.T) {
	checkRuffOverlap(t, runReal(t, newRuffT(t), "overlap", "ruff"))
}

func checkRuffOverlap(t *testing.T, r realRun) {
	t.Helper()
	got := rulesOf(r.doc, false)
	for _, rule := range []string{"F821", "F811", "F524", "F631", "B015", "PLE0604"} {
		if got[rule] == 0 {
			t.Fatalf("rule %s: %v", rule, got)
		}
	}
}

// ---- mypy ----

func TestRealMypyFindings(t *testing.T) {
	checkMypyFindings(t, runReal(t, newMypyT(t), "findings", "mypy"))
}

// TC-1484: asked for the options (analysis.Job.ToolOptions) and with a
// repository configuration that leaves untyped definitions unchecked
// (MypyTypedPass), mypy runs once more without --check-untyped-defs and
// marks the results only the option reports (extra_option); the checks,
// their results and the task outcome are as without the pass.
func TestRealMypyUntypedDefinitions(t *testing.T) {
	a := newMypyT(t)
	defer func() { editJob = nil }()
	editJob = func(j *analysis.Job) { j.ToolOptions, j.MypyTypedPass = true, true }
	r := runReal(t, a, "untyped", "mypy")
	editJob = nil
	checkMypyUntyped(t, r, true)
}

func checkMypyUntyped(t *testing.T, r realRun, typed bool) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	marks := map[int]string{}
	for _, o := range r.doc.Observations {
		marks[o.Location.StartLine] = o.ExtraOption
	}
	want := map[int]string{5: "", 9: ""}
	if typed {
		want[9] = obsdoc.ExtraOptionCheckUntypedDefs
	}
	if !reflect.DeepEqual(marks, want) {
		t.Fatalf("typed pass %v: marks %v, want %v", typed, marks, want)
	}
	ran := false
	for _, s := range r.rr.specs {
		if !slices.Contains(s.Args, "--version") && !slices.Contains(s.Args, "--check-untyped-defs") {
			ran = true
			if !slices.Contains(s.Args, "--config-file=") || slices.ContainsFunc(s.Args, func(a string) bool { return strings.HasSuffix(a, "pyproject.toml") }) {
				t.Fatalf("typed pass argv %v", s.Args)
			}
		}
	}
	if ran != typed || strings.Contains(string(r.raw), `"extra_option"`) != typed {
		t.Fatalf("typed pass %v: ran %v", typed, ran)
	}
}

func checkMypyFindings(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantProcessed(t, r.doc, "app/__init__.py", "app/core.py", "app/stubs.pyi")
	wantTarget(t, r.doc, "3.11", SourceRequiresPython)
	got := rulesOf(r.doc, false)
	if got["return-value"] != 1 || got["name-defined"] != 0 {
		t.Fatalf("rules %v", got)
	}
	o := findObs(r.doc, "return-value")[0]
	if line := snapshotLine(t, r.fx, "app/core.py", o.Location.StartLine); !strings.HasPrefix(line[o.Location.StartCol-1:], "x") {
		t.Fatalf("location %+v on %q", o.Location, line)
	}
	rp := r.doc.RulePack
	if rp.RepositoryConfig != obsdoc.RepoConfigOverridden || rp.SourceSuppressions != obsdoc.SuppressHonored || !slices.Contains(rp.Selection, "--config-file=") {
		t.Fatalf("rule pack %+v", rp)
	}
	if r.res.Status == domain.TaskSucceeded && !hasLimit(r.doc, LimNoThirdParty) {
		t.Fatalf("limitations %v", r.doc.Limitations)
	}
}

// TC-110: unresolved imports and missing stubs are coverage units and
// limitations, never observations; mypy reports no follow-on error for them.
func TestRealMypyImportsAreCoverageGaps(t *testing.T) {
	checkMypyImportsAreCoverageGaps(t, runReal(t, newMypyT(t), "imports", "mypy"))
}

func checkMypyImportsAreCoverageGaps(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithoutFindings)
	u := r.doc.Coverage.Units
	if u[UnitImportUnresolved] != 1 || u[UnitStubMissing] != 2 || len(r.doc.Observations) != 0 || !hasLimit(r.doc, LimImportsUnresolved) || !hasLimit(r.doc, LimStubsMissing) {
		t.Fatalf("units %v observations %+v limitations %v", u, r.doc.Observations, r.doc.Limitations)
	}
	wantTarget(t, r.doc, "3.12", SourceRequiresPython)
}

// The repository's mypy configuration (mypy.ini, [tool.mypy]) declares a
// path plugin and disables return-value. mypy runs with the CODEYE
// configuration only: the plugin never runs and the error is reported.
func TestRealMypyRepositoryConfigAndPluginNotExecuted(t *testing.T) {
	r := runReal(t, newMypyT(t), "config", "mypy")
	if got := rulesOf(r.doc, false); got["return-value"] != 1 {
		t.Fatalf("rules %v (%s)", got, r.raw)
	}
	for _, root := range []string{r.fx.SourceRoot, r.fx.Job.Snapshot.WorkspaceDir, r.fx.Job.Scratch} {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Name() == "PLUGIN_EXECUTED" {
				t.Fatalf("plugin executed: %s", p)
			}
			return nil
		})
	}
	for _, s := range r.rr.specs {
		if len(s.Args) > 1 && !slices.Contains(s.Args, "--config-file=") {
			t.Fatalf("mypy without the CODEYE configuration: %v", s.Args)
		}
	}
}

// mypy suppressions are honored: # type: ignore hides its error without a
// record, the pyright-only comment does not.
func TestRealMypySuppressionsHonored(t *testing.T) {
	checkMypySuppressionsHonored(t, runReal(t, newMypyT(t), "suppressions", "mypy"))
}

func checkMypySuppressionsHonored(t *testing.T, r realRun) {
	t.Helper()
	if got := rulesOf(r.doc, false); got["return-value"] != 2 || len(rulesOf(r.doc, true)) != 0 {
		t.Fatalf("rules %v", got)
	}
	if r.doc.RulePack.SourceSuppressions != obsdoc.SuppressHonored {
		t.Fatalf("rule pack %+v", r.doc.RulePack)
	}
}

func TestRealMypySyntaxError(t *testing.T) {
	checkMypySyntaxError(t, runReal(t, newMypyT(t), "syntax", "mypy"))
}

// mypy stops at the first file it cannot parse; the pack runs it again
// without that file, so the others are type-checked.
func checkMypySyntaxError(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "syntax", []string{"ok.py"}, "broken.py")
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.r01")
}

// TC-191 for mypy: one rerun per unparsable file, then the type check of the
// rest with its real finding.
func TestRealMypyUnparsableFiles(t *testing.T) {
	checkMypyUnparsable(t, runReal(t, newMypyT(t), "syntaxmix", "mypy"))
}

func checkMypyUnparsable(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "syntax", []string{"app.py"}, "broken.py", "legacy.py")
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.r01", "mypy.check.r02")
	if got := findObs(r.doc, "return-value"); len(got) != 1 || *got[0].Path != "app.py" {
		t.Fatalf("return-value on app.py: %+v", got)
	}
}

// TC-1319: a module with its stub next to it (pkg/shape.py, pkg/shape.pyi).
// mypy is given the stub alone, so the pair does not stop it; the source is
// a planned file that was not type-checked.
func TestRealMypyStubNextToSource(t *testing.T) {
	checkMypyStubNextToSource(t, runReal(t, newMypyT(t), "stubpair", "mypy"))
}

func checkMypyStubNextToSource(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantExecutions(t, r.doc, "mypy.version", "mypy.check")
	wantProcessed(t, r.doc, "app.py", "pkg/__init__.py", "pkg/shape.pyi")
	if got := findObs(r.doc, "arg-type"); len(got) != 1 || *got[0].Path != "app.py" {
		t.Fatalf("arg-type on app.py (the stub's types): %+v", got)
	}
	if !slices.Contains(r.doc.Limitations, LimStubShadowed) || !slices.Contains(r.doc.Limitations, LimFilesNotProcessed) ||
		r.doc.Target.Properties[PropStubShadowed] != "pkg/shape.py" || r.doc.Coverage.Units[UnitNotAnalyzed] != 1 || len(r.doc.ToolErrors) != 0 {
		t.Fatalf("limitations %v properties %v coverage %+v tool errors %+v", r.doc.Limitations, r.doc.Target.Properties, r.doc.Coverage, r.doc.ToolErrors)
	}
	for _, s := range r.rr.specs {
		for _, a := range s.Args {
			if !strings.HasPrefix(a, "@") {
				continue
			}
			if b, err := os.ReadFile(a[1:]); err != nil || strings.Contains(string(b), "shape.py\n") || !strings.Contains(string(b), "shape.pyi\n") {
				t.Fatalf("file list %q %v: want the stub without its source", b, err)
			}
		}
	}
}

// TC-1601: two corpus.py and two run.py in sibling directories that are not
// packages (tool-a, tool-b) have the same module names. mypy checks the
// scope in two runs, one per directory, so each run.py's import corpus is
// its own directory's (the assignment errors prove which file each import
// read); every file is processed once.
func TestRealMypySameNameModules(t *testing.T) {
	checkMypySameNameModules(t, runReal(t, newMypyT(t), "samename", "mypy"))
}

func checkMypySameNameModules(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.g02")
	wantProcessed(t, r.doc, "main.py", "tool-a/corpus.py", "tool-a/run.py", "tool-b/corpus.py", "tool-b/run.py")
	got := map[string]int{}
	for _, o := range r.doc.Observations {
		got[o.RuleID+" "+*o.Path]++
	}
	want := map[string]int{"return-value main.py": 1, "assignment tool-a/run.py": 1, "return-value tool-b/corpus.py": 1, "assignment tool-b/corpus.py": 1,
		"assignment tool-b/run.py": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("observations %v, want %v", got, want)
	}
	for _, o := range findObs(r.doc, "assignment") {
		// tool-a's corpus.words returns list[str], tool-b's int.
		if strings.HasSuffix(*o.Path, "run.py") && (*o.Path == "tool-a/run.py") != strings.Contains(o.RawMessage, `"list[str]"`) {
			t.Fatalf("%s resolved the other corpus: %s", *o.Path, o.RawMessage)
		}
	}
	if !slices.Contains(r.doc.Limitations, LimMypySplitRuns) || slices.Contains(r.doc.Limitations, LimFilesNotProcessed) ||
		slices.Contains(r.doc.Limitations, LimMypySameNameUnchecked) || len(r.doc.ToolErrors) != 0 || r.doc.Coverage.FilesUnlisted != 0 {
		t.Fatalf("limitations %v coverage %+v tool errors %+v", r.doc.Limitations, r.doc.Coverage, r.doc.ToolErrors)
	}
	var lists []string
	for _, s := range r.rr.specs {
		for _, a := range s.Args {
			if strings.HasPrefix(a, "@") {
				b, err := os.ReadFile(a[1:])
				if err != nil {
					t.Fatal(err)
				}
				lists = append(lists, string(b))
			}
		}
	}
	if want := []string{"./main.py\n./tool-a/corpus.py\n./tool-a/run.py\n", "./tool-b/corpus.py\n./tool-b/run.py\n"}; !slices.Equal(lists, want) {
		t.Fatalf("file lists %q, want %q", lists, want)
	}
}

// TC-1601: with the typed pass asked for (A177), each group gets its own
// pass after both groups' checks, and only the result of the untyped
// function in the second group (tool-b/corpus.py draft) is marked.
func TestRealMypySameNameTypedPass(t *testing.T) {
	a := newMypyT(t)
	defer func() { editJob = nil }()
	editJob = func(j *analysis.Job) { j.ToolOptions, j.MypyTypedPass = true, true }
	r := runReal(t, a, "samename", "mypy")
	editJob = nil
	checkMypySameNameTypedPass(t, r)
}

func checkMypySameNameTypedPass(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.g02", "mypy.check.typed", "mypy.check.g02.typed")
	for _, o := range r.doc.Observations {
		marked := o.ExtraOption == obsdoc.ExtraOptionCheckUntypedDefs
		if want := *o.Path == "tool-b/corpus.py" && o.RuleID == "assignment"; marked != want {
			t.Fatalf("%s %s line %d marked %v, want %v", o.RuleID, *o.Path, o.Location.StartLine, marked, want)
		}
	}
}

// TC-1601: every file of the second run cannot be parsed (tool-b). The run
// and its rerun leave both out as unparsable; the first run's files stand
// and the task succeeds on them.
func TestRealMypySameNameModulesUnparsableGroup(t *testing.T) {
	checkMypySameNameUnparsableGroup(t, runReal(t, newMypyT(t), "samenamesyntax", "mypy"))
}

func checkMypySameNameUnparsableGroup(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "syntax", []string{"main.py", "tool-a/corpus.py", "tool-a/run.py"}, "tool-b/corpus.py", "tool-b/run.py")
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.g02", "mypy.check.g02.r01")
	if !slices.Contains(r.doc.Limitations, LimMypySplitRuns) || r.doc.Coverage.FilesUnlisted != 0 {
		t.Fatalf("limitations %v coverage %+v", r.doc.Limitations, r.doc.Coverage)
	}
}

// TC-1604: the module names the pack computes are mypy's own: on layouts
// with directories that are not package names (my-app, scripts-dev, 2024),
// a package inside one, a -stubs twin and a src layout, every file's name
// is in the line precision report of its run, so every file is processed.
func TestRealMypyModuleNames(t *testing.T) {
	r := runReal(t, newMypyT(t), "modulenames", "mypy")
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithoutFindings)
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.g02")
	wantProcessed(t, r.doc, "2024/main.py", "foo-stubs/x.pyi", "foo/x.py", "lib/x.py", "main.py", "my-app/pkg/__init__.py", "my-app/pkg/mod.py",
		"my-app/plain/mod2.py", "scripts-dev/check.py", "src/lib/__init__.py", "src/lib/x.py")
	if !slices.Contains(r.doc.Limitations, LimMypySplitRuns) || slices.Contains(r.doc.Limitations, LimFilesNotProcessed) || len(r.doc.ToolErrors) != 0 {
		t.Fatalf("limitations %v tool errors %+v", r.doc.Limitations, r.doc.ToolErrors)
	}
}

// TC-1320: mypy gives the code "syntax" to a type comment error that does
// not stop it (exit 1, every file checked). The record is an observation of
// a file mypy processed, not an unparsable file.
func TestRealMypySyntaxCodeWithoutStop(t *testing.T) {
	checkMypySyntaxCodeWithoutStop(t, runReal(t, newMypyT(t), "typecomment", "mypy"))
}

func checkMypySyntaxCodeWithoutStop(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantExecutions(t, r.doc, "mypy.version", "mypy.check")
	wantProcessed(t, r.doc, "app.py", "typed.py")
	if got := rulesOf(r.doc, false); got["syntax"] != 1 || got["misc"] != 1 || got["return-value"] != 1 || len(got) != 3 {
		t.Fatalf("rules %v", got)
	}
	if slices.Contains(r.doc.Limitations, LimUnparsable) || r.doc.Coverage.Units[UnitSyntaxError] != 0 {
		t.Fatalf("limitations %v coverage %+v", r.doc.Limitations, r.doc.Coverage)
	}
}

// TC-1320: a file mypy stops at can carry other records than the syntax
// error (a type comment error of the same file). The file is left out of
// the rerun and its first syntax error is its one observation.
func TestRealMypyStoppedFileWithOtherRecords(t *testing.T) {
	checkMypyStoppedFileWithOtherRecords(t, runReal(t, newMypyT(t), "typecommentstop", "mypy"))
}

func checkMypyStoppedFileWithOtherRecords(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "syntax", []string{"app.py"}, "typed.py")
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.r01")
	if got := rulesOf(r.doc, false); got["syntax"] != 1 || got["return-value"] != 1 || len(got) != 2 {
		t.Fatalf("rules %v: want the first syntax error and return-value", got)
	}
}

// A healthy file that imports the unparsable one: the rerun skips that
// module (follow_imports = skip in a scratch configuration) instead of
// stopping at its syntax error again (TC-191).
func TestRealMypyUnparsableImported(t *testing.T) {
	checkMypyUnparsableImported(t, runReal(t, newMypyT(t), "syntaximport", "mypy"))
}

func checkMypyUnparsableImported(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "syntax", []string{"app.py"}, "broken.py")
	wantExecutions(t, r.doc, "mypy.version", "mypy.check", "mypy.check.r01")
	if got := findObs(r.doc, "return-value"); len(got) != 1 || *got[0].Path != "app.py" || got[0].Location.StartLine != 9 {
		t.Fatalf("return-value on app.py:9: %+v", got)
	}
	if got := rulesOf(r.doc, false); len(got) != 2 {
		t.Fatalf("rules %v: want only the syntax error and return-value", got)
	}
	var rerun []string
	for _, s := range r.rr.specs {
		if slices.ContainsFunc(s.Args, func(a string) bool { return strings.HasSuffix(a, "files.r01.txt") }) {
			rerun = s.Args
		}
	}
	i := slices.Index(rerun, "--config-file")
	if i < 0 || i+1 >= len(rerun) || filepath.Base(rerun[i+1]) != "mypy.r01.ini" {
		t.Fatalf("rerun argv %v: want the skip configuration", rerun)
	}
}

func wantExecutions(t *testing.T, d obsdoc.Document, names ...string) {
	t.Helper()
	var got []string
	for _, e := range d.Executions {
		got = append(got, e.Name)
	}
	if !slices.Equal(got, names) {
		t.Fatalf("executions %v, want %v", got, names)
	}
}

func TestRealMypyOverlapDisabled(t *testing.T) {
	checkMypyOverlapDisabled(t, runReal(t, newMypyT(t), "overlap", "mypy"))
}

func checkMypyOverlapDisabled(t *testing.T, r realRun) {
	t.Helper()
	got := rulesOf(r.doc, false)
	for _, code := range []string{"name-defined", "no-redef", "str-format", "await-not-async"} {
		if got[code] != 0 {
			t.Fatalf("overlap code %s reported: %v", code, got)
		}
	}
}

// ---- pyright ----

func TestRealPyrightFindings(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightFindings(t, a, runReal(t, a, "findings", "pyright", a.cfg.Node.Dir, filepath.Dir(a.resolved)))
}

func checkPyrightFindings(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	wantProcessed(t, r.doc, "app/__init__.py", "app/core.py", "app/stubs.pyi")
	wantTarget(t, r.doc, "3.11", SourceRequiresPython)
	got := rulesOf(r.doc, false)
	if got["reportReturnType"] != 1 || got["reportUndefinedVariable"] != 0 {
		t.Fatalf("rules %v", got)
	}
	for _, s := range r.rr.specs {
		if s.Executable != a.cfg.Node.Executable || s.Args[0] != a.resolved || s.Env["PATH"] != a.cfg.Node.Dir {
			t.Fatalf("pyright spec %s %v %v", s.Executable, s.Args, s.Env)
		}
	}
	rp := r.doc.RulePack
	if rp.RepositoryConfig != obsdoc.RepoConfigOverridden || rp.SourceSuppressions != obsdoc.SuppressHonored {
		t.Fatalf("rule pack %+v", rp)
	}
}

func TestRealPyrightImportsAreCoverageGaps(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightImportsAreCoverageGaps(t, a, runReal(t, a, "imports", "pyright", a.cfg.Node.Dir))
}

func checkPyrightImportsAreCoverageGaps(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithoutFindings)
	u := r.doc.Coverage.Units
	if u[UnitImportUnresolved] != 1 || u[UnitImportSourceMissing] != 2 || len(r.doc.Observations) != 0 {
		t.Fatalf("units %v observations %+v", u, r.doc.Observations)
	}
}

// pyrightconfig.json and [tool.pyright] turn checking off; the CODEYE
// configuration in scratch replaces both.
func TestRealPyrightRepositoryConfigOverridden(t *testing.T) {
	a := newPyrightT(t)
	r := runReal(t, a, "config", "pyright", a.cfg.Node.Dir)
	if got := rulesOf(r.doc, false); got["reportReturnType"] != 1 {
		t.Fatalf("rules %v", got)
	}
}

// Without a configured environment pyright runs python/python3 from PATH to
// find the search paths. The node directory of this test holds logging fake
// interpreters next to node; the CODEYE configuration (an empty scratch
// venv) must keep pyright from running any of them.
func TestRealPyrightExecutesNoInterpreter(t *testing.T) {
	exe := testTool(t, "CODEYE_TEST_PYRIGHT")
	node := testNode(t)
	dir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "python-called")
	if err := os.Symlink(node.Executable, filepath.Join(dir, "node")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"python", "python3"} {
		script := "#!/bin/sh\necho \"$0 $*\" >> " + logFile + "\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a, err := NewPyright(Config{Executable: exe, Node: &pack.Toolchain{Name: "node", Executable: filepath.Join(dir, "node"), Dir: dir}})
	if err != nil {
		t.Fatal(err)
	}
	r := runReal(t, a, "findings", "pyright", dir)
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	if b, err := os.ReadFile(logFile); err == nil {
		t.Fatalf("pyright ran an interpreter: %s", b)
	}
}

func TestRealPyrightSuppressionsHonored(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightSuppressionsHonored(t, a, runReal(t, a, "suppressions", "pyright", a.cfg.Node.Dir))
}

func checkPyrightSuppressionsHonored(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	if got := rulesOf(r.doc, false); got["reportReturnType"] != 1 || len(rulesOf(r.doc, true)) != 0 {
		t.Fatalf("rules %v", got)
	}
}

func TestRealPyrightSyntaxError(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightSyntaxError(t, a, runReal(t, a, "syntax", "pyright", a.cfg.Node.Dir))
}

func checkPyrightSyntaxError(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	checkUnparsable(t, r, PyrightSyntaxRule, []string{"ok.py"}, "broken.py")
}

// TC-191 for pyright: it checks every file in one run; the parser errors of
// each broken file become one observation, the rest stands.
func TestRealPyrightUnparsableFiles(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightUnparsable(t, a, runReal(t, a, "syntaxmix", "pyright", a.cfg.Node.Dir))
}

func checkPyrightUnparsable(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	checkUnparsable(t, r, PyrightSyntaxRule, []string{"app.py"}, "broken.py", "legacy.py")
	if got := findObs(r.doc, "reportReturnType"); len(got) != 1 || *got[0].Path != "app.py" {
		t.Fatalf("reportReturnType on app.py: %+v", got)
	}
}

func TestRealPyrightOverlapDisabled(t *testing.T) {
	a := newPyrightT(t)
	checkPyrightOverlapDisabled(t, a, runReal(t, a, "overlap", "pyright", a.cfg.Node.Dir))
}

func checkPyrightOverlapDisabled(t *testing.T, a *Pyright, r realRun) {
	t.Helper()
	got := rulesOf(r.doc, false)
	for _, rule := range []string{"reportUndefinedVariable", "reportRedeclaration", "reportAssertAlwaysTrue", "reportUnusedExpression", "reportUnsupportedDunderAll"} {
		if got[rule] != 0 {
			t.Fatalf("overlap rule %s reported: %v", rule, got)
		}
	}
}

// ---- bandit ----

func TestRealBanditFindings(t *testing.T) {
	checkBanditFindings(t, runReal(t, newBanditT(t), "findings", "bandit"))
}

func checkBanditFindings(t *testing.T, r realRun) {
	t.Helper()
	wantStatus(t, r, domain.TaskSucceeded, obsdoc.ExitSuccessWithFindings)
	// bandit reads .py only: the stub is not in its scope.
	wantProcessed(t, r.doc, "app/__init__.py", "app/core.py")
	if *r.doc.Coverage.FilesInScope != 2 {
		t.Fatalf("files in scope %d", *r.doc.Coverage.FilesInScope)
	}
	got := rulesOf(r.doc, false)
	if got["B602"] != 1 || got["B404"] != 1 {
		t.Fatalf("rules %v", got)
	}
	for _, skipped := range []string{"B101", "B105", "B106", "B107", "B613"} {
		if got[skipped] != 0 {
			t.Fatalf("skipped test %s ran", skipped)
		}
	}
	for _, o := range r.doc.Observations {
		if o.Category != "security" || o.RawSeverity == nil {
			t.Fatalf("observation %+v", o)
		}
	}
	o := findObs(r.doc, "B602")[0]
	if line := snapshotLine(t, r.fx, "app/core.py", o.Location.StartLine); !strings.HasPrefix(line[o.Location.StartCol-1:], "subprocess.call") {
		t.Fatalf("location %+v on %q", o.Location, line)
	}
	if r.doc.Target.Properties["python_version_applied"] != "false" || r.doc.Target.Properties["parser_python_version"] == "" {
		t.Fatalf("target %+v", r.doc.Target.Properties)
	}
}

// TC-109: # nosec with a test id is reported through --ignore-nosec.
func TestRealBanditSuppressionsReported(t *testing.T) {
	checkBanditSuppressionsReported(t, runReal(t, newBanditT(t), "suppressions", "bandit"))
}

func checkBanditSuppressionsReported(t *testing.T, r realRun) {
	t.Helper()
	active, hidden := rulesOf(r.doc, false), rulesOf(r.doc, true)
	if active["B602"] != 1 || hidden["B602"] != 1 || hidden["B404"] != 1 || active["B404"] != 0 {
		t.Fatalf("active %v suppressed %v", active, hidden)
	}
	if r.doc.RulePack.SourceSuppressions != obsdoc.SuppressReported {
		t.Fatalf("rule pack %+v", r.doc.RulePack)
	}
}

// .bandit in the target directory skips B602 and B404 when bandit reads
// it; the CODEYE --ini file replaces it.
func TestRealBanditRepositoryConfigOverridden(t *testing.T) {
	r := runReal(t, newBanditT(t), "config", "bandit")
	if got := rulesOf(r.doc, false); got["B602"] != 1 || got["B404"] != 1 {
		t.Fatalf("rules %v", got)
	}
}

func TestRealBanditSyntaxError(t *testing.T) {
	checkBanditSyntaxError(t, runReal(t, newBanditT(t), "syntax", "bandit"))
}

// bandit skips a file it cannot parse and scans the rest; the error has no
// position, so the file is counted, not observed.
func checkBanditSyntaxError(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "", []string{"ok.py"}, "broken.py")
}

// TC-191 for bandit.
func TestRealBanditUnparsableFiles(t *testing.T) {
	checkBanditUnparsable(t, runReal(t, newBanditT(t), "syntaxmix", "bandit"))
}

func checkBanditUnparsable(t *testing.T, r realRun) {
	t.Helper()
	checkUnparsable(t, r, "", []string{"app.py"}, "broken.py", "legacy.py")
	if got := findObs(r.doc, "B602"); len(got) != 1 || *got[0].Path != "app.py" {
		t.Fatalf("B602 on app.py: %+v", got)
	}
}

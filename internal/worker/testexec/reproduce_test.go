package testexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The platform-written fixture tests below stand in for model answers; no
// model is called.

const clampGo = `package calc

// Clamp keeps v within [lo, hi].
func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return lo
	}
	return v
}

// Other is code the clamp claim does not involve.
func Other() int { return 1 }
`

func goReproducer() *Reproducer {
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return NewReproducer(Config{Go: filepath.Join(runtime.GOROOT(), "bin", name)})
}

func goReproductionJob(t *testing.T, extra map[string]string) analysis.Job {
	t.Helper()
	files := map[string]string{
		"go.mod":            "module example.test/repro\n\ngo 1.22\n",
		"calc/calc.go":      clampGo,
		"calc/calc_test.go": "package calc\n\nimport \"testing\"\n\nfunc TestOther(t *testing.T) {\n\tif Other() != 1 {\n\t\tt.Fatal(\"other\")\n\t}\n}\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowRepositoryCode = true
	return job
}

// clampRequest cites the branch of Clamp that returns lo for a value above
// hi (calc/calc.go:9-10).
func clampRequest(key, body string, imports ...string) ReproductionRequest {
	return ReproductionRequest{Key: key, CitedPath: "calc/calc.go", CitedStart: 9, CitedEnd: 10, Symbol: "Clamp", Imports: imports, Body: body}
}

func runReproduction(t *testing.T, r *Reproducer, job analysis.Job, req ReproductionRequest, runner executor.Runner) Reproduction {
	t.Helper()
	got := r.Run(context.Background(), job, req, runner)
	if got.Status == domain.TaskUnsupported && got.Outcome == isolationUnavailable {
		t.Skip("isolated loopback namespace unavailable")
	}
	return got
}

func runNames(got Reproduction) []string {
	var names []string
	for _, e := range got.Executions {
		names = append(names, e.Name)
	}
	return names
}

func checkFailed(got Reproduction, name string) bool {
	return slices.ContainsFunc(got.Checks, func(c ReproductionCheck) bool { return c.Name == name && !c.Passed })
}

// TC-1420: a test asserting the claimed faulty behaviour passes twice,
// executes a cited line and leaves the cited directory unchanged:
// reproduced, with the runs, the reach and the assembled file recorded. The
// test file is gone afterwards and the snapshot is untouched. Without the
// repository-code grant or for a pull request head in a fork nothing runs.
func TestReproductionOfAGoClaim(t *testing.T) {
	r := goReproducer()
	req := clampRequest("review.reproduce.r01", "if got := Clamp(10, 0, 5); got != 0 {\n\tt.Fatalf(\"got %d\", got)\n}")
	job := goReproductionJob(t, nil)
	for name, change := range map[string]func(*analysis.Job){
		"no grant": func(j *analysis.Job) { j.AllowRepositoryCode = false },
		"fork":     func(j *analysis.Job) { j.PullRequest = &domain.PullRequestJob{HeadFork: true} },
	} {
		j := job
		change(&j)
		got := r.Run(context.Background(), j, req, &executor.Executor{})
		if got.Status != domain.TaskUnsupported || !strings.HasPrefix(got.Outcome, "repository_code_") || len(got.Executions) != 0 {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	before := packtest.TreeHash(t, job.Snapshot.SnapshotDir)
	got := runReproduction(t, r, job, req, &executor.Executor{})
	if got.Status != domain.TaskSucceeded || got.Outcome != Reproduced {
		t.Fatalf("outcome %s/%s, runs %+v, checks %+v\n%s", got.Status, got.Outcome, got.Runs, got.Checks, lastStdout(got))
	}
	if got.Language != "go" || got.Runner != "go-test" || got.TestPath != "calc/codeye_reproduction_test.go" || got.TestName != "TestCodeyeReproduction" ||
		len(got.Runs) != 2 || got.Runs[0].Test != TestPassed || got.Runs[1].Test != TestPassed || got.TestSHA256 == "" {
		t.Fatalf("record %+v", got)
	}
	if got.Reach.State != ReachConfirmed || !slices.Equal(got.Reach.Executed, []int{9}) {
		t.Fatalf("reach %+v", got.Reach)
	}
	if len(got.Checks) != 5 || slices.ContainsFunc(got.Checks, func(c ReproductionCheck) bool { return !c.Passed }) {
		t.Fatalf("checks %+v", got.Checks)
	}
	if !slices.Equal(runNames(got), []string{"reproduce.isolation", "reproduce.go-module", "reproduce.baseline", "reproduce.run.1", "reproduce.run.2"}) ||
		!slices.Contains(got.Limitations, "repository_code_executed") {
		t.Fatalf("executions %v, limitations %v", runNames(got), got.Limitations)
	}
	run := got.Executions[3].Result
	if !slices.Contains(run.Command.Argv, "^TestCodeyeReproduction$") || run.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("run %+v", run.Command.Argv)
	}
	if _, err := os.Stat(filepath.Join(job.Snapshot.WorkspaceDir, "calc", "codeye_reproduction_test.go")); !os.IsNotExist(err) {
		t.Fatalf("test file left in the work copy: %v", err)
	}
	if before != packtest.TreeHash(t, job.Snapshot.SnapshotDir) {
		t.Fatal("the run changed the snapshot")
	}
}

func lastStdout(got Reproduction) string {
	if len(got.Executions) == 0 {
		return ""
	}
	r := got.Executions[len(got.Executions)-1].Result
	return string(r.Stdout.Data) + string(r.Stderr.Data)
}

// TC-1421: a passing test that never executes the cited lines is not a
// reproduction: one that calls other code (Go), one that replaces the cited
// function before calling it (Python). A mock that names the cited target
// is refused before anything runs.
func TestReproductionNeedsTheCitedLinesToRun(t *testing.T) {
	r := goReproducer()
	got := runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", "if Other() != 1 {\n\tt.Fatal(\"other\")\n}\n_ = Clamp"), &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionReachMissing || got.Reach.State != ReachMissing || len(got.Runs) != 1 {
		t.Fatalf("other code: %+v", got)
	}
	py := pythonReproducer(t)
	job := pythonReproductionJob(t)
	mocked := pyRequest("review.reproduce.r02", "with unittest.mock.patch('pkg.calc.clamp', return_value=0):\n    self.assertEqual(calc.clamp(10, 0, 5), 0)", "import unittest.mock", "from pkg import calc")
	got = py.Run(context.Background(), job, mocked, &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionTestRejected || !checkFailed(got, CheckCitedNotMocked) || len(got.Executions) != 0 {
		t.Fatalf("named mock: %+v", got)
	}
	replaced := pyRequest("review.reproduce.r03", "calc.clamp = lambda v, lo, hi: lo\nself.assertEqual(calc.clamp(10, 0, 5), 0)", "from pkg import calc")
	got = runReproduction(t, py, job, replaced, &executor.Executor{})
	if got.Outcome != ReproductionReachMissing || len(got.Runs) != 1 || got.Runs[0].Test != TestPassed {
		t.Fatalf("replaced function: %+v\n%s", got, lastStdout(got))
	}
}

// TC-1422: a build error in the test file is the test's; a build error
// elsewhere in the package is the package's; a body that does not parse or
// that closes the function to declare more is decided before anything
// runs. Python's import error at collection is not compiled.
func TestReproductionCompileErrorsAreAttributed(t *testing.T) {
	r := goReproducer()
	got := runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", "if Clampx(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}\n_ = Clamp"), &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionNotCompiled || len(got.Runs) != 1 || got.Runs[0].Test != TestNotCompiled {
		t.Fatalf("test file error: %+v", got)
	}
	broken := goReproductionJob(t, map[string]string{"calc/broken.go": "package calc\n\nfunc broken() int { return \"text\" }\n"})
	got = runReproduction(t, r, broken, clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
	if got.Status != domain.TaskUnsupported || got.Outcome != ReproductionNotBuildable {
		t.Fatalf("package error: %+v", got)
	}
	got = r.Run(context.Background(), goReproductionJob(t, nil), clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {"), &executor.Executor{})
	if got.Outcome != ReproductionNotCompiled || len(got.Executions) != 0 || len(got.Test) != 0 {
		t.Fatalf("syntax error ran: %+v", got)
	}
	escape := "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}\n}\n\nfunc TestMain(m *testing.M) {\n\tm.Run()"
	got = r.Run(context.Background(), goReproductionJob(t, nil), clampRequest("review.reproduce.r01", escape), &executor.Executor{})
	if got.Outcome != ReproductionTestRejected || !checkFailed(got, CheckShape) || len(got.Executions) != 0 {
		t.Fatalf("second declaration ran: %+v", got)
	}
	for body, check := range map[string]string{
		"_ = Clamp(10, 0, 5)":                                          CheckAssertion,
		"if Other() != 1 {\n\tt.Fatal(\"x\")\n}":                       CheckCitedReference,
		"//go:noinline\nif Clamp(1, 0, 5) != 1 {\n\tt.Fatal(\"x\")\n}": CheckReachUntouched,
	} {
		got = r.Run(context.Background(), goReproductionJob(t, nil), clampRequest("review.reproduce.r01", body), &executor.Executor{})
		if got.Outcome != ReproductionTestRejected || !checkFailed(got, check) || len(got.Executions) != 0 {
			t.Fatalf("%s: %+v", check, got)
		}
	}
	py := pythonReproducer(t)
	got = runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r04", "self.assertEqual(clamp(10, 0, 5), 0)", "from pkg.missing import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionNotCompiled {
		t.Fatalf("python import error: %+v\n%s", got, lastStdout(got))
	}
}

// TC-1423: the named test is read from the runner's structured report:
// exactly the platform's test ran, or the run is not a reproduction. A test
// that ran and failed leaves the verdict as it was (not observed). Every
// report format refuses a run where another test also ran.
func TestReproductionReadsTheOneNamedTest(t *testing.T) {
	r := goReproducer()
	got := runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", "if got := Clamp(10, 0, 5); got != 5 {\n\tt.Fatalf(\"got %d\", got)\n}"), &executor.Executor{})
	if got.Status != domain.TaskSucceeded || got.Outcome != ReproductionNotObserved || len(got.Runs) != 1 || got.Runs[0].Test != TestFailed {
		t.Fatalf("failing test: %+v", got)
	}
	zero := 0
	goRun := func(lines ...string) executor.Result {
		return executor.Result{Status: executor.StatusExited, ExitCode: &zero, Stdout: executor.Stream{Data: []byte(strings.Join(lines, "\n"))}}
	}
	ours := `{"Action":"run","Test":"TestCodeyeReproduction"}`
	if s := classifyGo(goRun(ours, `{"Action":"run","Test":"TestOther"}`, `{"Action":"pass","Test":"TestCodeyeReproduction"}`), "calc/codeye_reproduction_test.go", goReproductionName); s != TestNotRun {
		t.Fatalf("go: another test ran: %s", s)
	}
	if s := classifyGo(goRun(ours, `{"Action":"run","Test":"TestCodeyeReproduction/sub"}`, `{"Action":"pass","Test":"TestCodeyeReproduction"}`), "x_test.go", goReproductionName); s != TestPassed {
		t.Fatalf("go: subtest: %s", s)
	}
	if s := classifyGo(goRun(`{"Action":"run","Test":"TestOther"}`, `{"Action":"pass","Test":"TestOther"}`), "x_test.go", goReproductionName); s != TestNotRun {
		t.Fatalf("go: named test missing: %s", s)
	}
	if s := classifyGo(goRun(ours, `{"Action":"skip","Test":"TestCodeyeReproduction"}`), "x_test.go", goReproductionName); s != TestSkipped {
		t.Fatalf("go: skipped test: %s", s)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	junit := write("two.xml", `<testsuites><testsuite><testcase name="test_codeye_reproduction"/><testcase name="test_other"/></testsuite></testsuites>`)
	if s := classifyJUnit(dir, junit, exited(0)); s != TestNotRun {
		t.Fatalf("junit: %s", s)
	}
	if s := classifyJUnit(dir, write("one.xml", `<testsuite><testcase name="test_codeye_reproduction"><failure/></testcase></testsuite>`), exited(0)); s != TestFailed {
		t.Fatalf("junit failure: %s", s)
	}
	testFile := filepath.Join(dir, write("codeye-reproduction.test.js", ""))
	report := write("two.json", `{"testResults":[{"name":`+strconv.Quote(testFile)+`,"status":"passed","assertionResults":[{"title":"codeye reproduction","status":"passed"},{"title":"other","status":"passed"}]}]}`)
	if s := classifyJestReport(dir, report, testFile, ReproductionTestName, exited(0)); s != TestNotRun {
		t.Fatalf("jest: %s", s)
	}
	report = write("load.json", `{"testResults":[{"name":`+strconv.Quote(testFile)+`,"status":"failed","assertionResults":[]}]}`)
	if s := classifyJestReport(dir, report, testFile, ReproductionTestName, exited(0)); s != TestNotCompiled {
		t.Fatalf("jest load failure: %s", s)
	}
	tap := func(text string) executor.Result {
		return executor.Result{Status: executor.StatusExited, ExitCode: &zero, Stdout: executor.Stream{Data: []byte(text)}}
	}
	if s := classifyTAP(tap("ok 1 - codeye reproduction\nok 2 - other\n"), ReproductionTestName); s != TestNotRun {
		t.Fatalf("tap: %s", s)
	}
	if s := classifyTAP(tap("# Subtest: codeye reproduction\n    ok 1 - inner\nok 1 - codeye reproduction\n"), ReproductionTestName); s != TestPassed {
		t.Fatalf("tap subtest: %s", s)
	}
	stderr := func(text string) executor.Result {
		return executor.Result{Status: executor.StatusExited, ExitCode: &zero, Stderr: executor.Stream{Data: []byte(text)}}
	}
	if s := classifyUnittest(stderr("test_codeye_reproduction (t.CodeyeReproductionTest.test_codeye_reproduction) ... ok\ntest_other (t.Other.test_other) ... ok\n\nRan 2 tests in 0.001s\n")); s != TestNotRun {
		t.Fatalf("unittest: %s", s)
	}
}

// TC-1424: a test that passes once and fails on the second run is unstable;
// a test that rewrites a file of the cited directory is not a reproduction
// even when it passes.
func TestReproductionIsStableAndLeavesTheCodeAlone(t *testing.T) {
	r := goReproducer()
	marker := strconv.Quote(filepath.Join(t.TempDir(), "flaky.marker"))
	flaky := "if _, err := os.Stat(" + marker + "); err == nil {\n\tt.Fatal(\"second run\")\n}\n_ = os.WriteFile(" + marker + ", nil, 0o600)\nif Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"
	job := goReproductionJob(t, nil)
	got := runReproduction(t, r, job, clampRequest("review.reproduce.r01", flaky, "os"), &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionUnstable || len(got.Runs) != 2 || got.Runs[1].Test != TestFailed {
		t.Fatalf("flaky: %+v", got)
	}
	rewrite := "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}\nf, _ := os.OpenFile(\"calc.go\", os.O_APPEND|os.O_WRONLY, 0)\n_, _ = f.WriteString(\"// changed\\n\")\n_ = f.Close()"
	got = runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", rewrite, "os"), &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionWorkspaceChanged {
		t.Fatalf("rewritten code: %+v", got)
	}
	added := "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}\n_ = os.WriteFile(\"zz_added.go\", []byte(\"package calc\\n\"), 0o600)"
	got = runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", added, "os"), &executor.Executor{})
	if got.Status != domain.TaskFailed || got.Outcome != ReproductionWorkspaceChanged {
		t.Fatalf("added file: %+v", got)
	}
}

// TC-1428: the report, coverage and work-copy checks read what a process
// running model-written code left behind, so each one refuses what it
// cannot read in full: links, oversized or crowded output, profile ranges
// outside the cited lines, and a cited directory past the hashing bounds.
func TestReproductionDistrustsWhatTheTestWrote(t *testing.T) {
	dir := t.TempDir()
	outside := writeFile(t, t.TempDir(), "outside", "mode: set\nexample.test/x/calc.go:1.1,2.2 1 1\n")
	link := func(name string) string {
		if err := os.Symlink(outside, filepath.Join(dir, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		return name
	}
	junitBody := `<testsuite><testcase name="test_codeye_reproduction"/></testsuite>`
	if err := os.WriteFile(outside, []byte(junitBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := classifyJUnit(dir, link("junit.xml"), exited(0)); s != TestNotRun {
		t.Fatalf("linked junit report: %s", s)
	}
	if s := classifyJestReport(dir, link("report.json"), "/x/codeye-reproduction.test.js", ReproductionTestName, exited(0)); s != TestNotRun {
		t.Fatalf("linked jest report: %s", s)
	}
	if err := os.WriteFile(outside, []byte("mode: set\nexample.test/x/calc.go:1.1,2.2 1 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := goReach(dir, link("cover.out"), "example.test/x/calc.go", 1, 2); r.State != ReachUnavailable {
		t.Fatalf("linked profile: %+v", r)
	}
	if r := pythonReach(dir, link("reach.json"), 1, 2); r.State != ReachUnavailable {
		t.Fatalf("linked line file: %+v", r)
	}
	big := writeFile(t, dir, "big.out", "mode: set\n"+strings.Repeat("x", maxResultFile))
	if r := goReach(dir, filepath.Base(big), "example.test/x/calc.go", 1, 2); r.State != ReachUnavailable {
		t.Fatalf("oversized profile: %+v", r)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "v8link")); err == nil {
		if r := v8Reach(dir, "v8link", "/x/calc.js", []byte("a\nb\n"), false, 1, 2); r.State != ReachUnavailable {
			t.Fatalf("linked coverage directory: %+v", r)
		}
	}
	crowded := filepath.Join(dir, "v8crowded")
	if err := os.Mkdir(crowded, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range maxCoverageFiles + 1 {
		writeFile(t, crowded, "f"+itoa(i)+".txt", "x")
	}
	if r := v8Reach(dir, "v8crowded", "/x/calc.js", []byte("a\nb\n"), false, 1, 2); r.State != ReachUnavailable {
		t.Fatalf("crowded coverage directory: %+v", r)
	}

	// Profile ranges are clamped to the cited lines; a reversed or
	// negative range is unreadable.
	huge := writeFile(t, dir, "huge.out", "mode: set\nexample.test/x/calc.go:1.1,2000000000.2 1 1\n")
	if r := goReach(dir, filepath.Base(huge), "example.test/x/calc.go", 5, 6); r.State != ReachConfirmed || !slices.Equal(r.Executed, []int{5, 6}) {
		t.Fatalf("wide block: %+v", r)
	}
	for name, body := range map[string]string{
		"reversed.out": "mode: set\nexample.test/x/calc.go:9.1,3.2 1 1\n",
		"negative.out": "mode: set\nexample.test/x/calc.go:-4.1,3.2 1 1\n",
		"count.out":    "mode: set\nexample.test/x/calc.go:1.1,3.2 1 -1\n",
	} {
		if r := goReach(dir, filepath.Base(writeFile(t, dir, name, body)), "example.test/x/calc.go", 1, 2); r.State != ReachUnavailable {
			t.Fatalf("%s: %+v", name, r)
		}
	}

	// The cited directory is hashed in full or not at all.
	size := func(n int64) *int64 { return &n }
	cited := source.Entry{Path: "calc/calc.go", Kind: "file", Size: size(10), SHA256: strings.Repeat("a", 64)}
	m := source.Manifest{Entries: []source.Entry{cited}}
	if list, ok := watchedFiles(m, "calc", cited); !ok || len(list) != 1 {
		t.Fatalf("small directory: %v %v", list, ok)
	}
	m.Entries = append(m.Entries, source.Entry{Path: "calc/nohash.go", Kind: "file", Size: size(1)})
	if _, ok := watchedFiles(m, "calc", cited); ok {
		t.Fatal("a file without a hash was left out")
	}
	m.Entries = []source.Entry{cited}
	for i := range maxHashedFiles {
		m.Entries = append(m.Entries, source.Entry{Path: "calc/f" + itoa(i) + ".go", Kind: "file", Size: size(1), SHA256: strings.Repeat("b", 64)})
	}
	if _, ok := watchedFiles(m, "calc", cited); ok {
		t.Fatal("a directory past the file bound was compared in part")
	}
	m.Entries = []source.Entry{cited, {Path: "calc/large.bin", Kind: "file", Size: size(maxHashedBytes), SHA256: strings.Repeat("c", 64)}}
	if _, ok := watchedFiles(m, "calc", cited); ok {
		t.Fatal("a directory past the byte bound was compared in part")
	}
	crowdedPkg := map[string]string{}
	for i := range maxHashedFiles {
		crowdedPkg["calc/gen"+itoa(i)+".go"] = "package calc\n"
	}
	got := runReproduction(t, goReproducer(), goReproductionJob(t, crowdedPkg), clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
	if got.Status != domain.TaskUnsupported || got.Outcome != ReproductionWorkspaceLarge || len(got.Runs) != 0 {
		t.Fatalf("crowded package: %+v", got)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// TC-1425: a run that does not end in time is stopped with its process
// tree: timed out, and a detached child never outlives it.
func TestReproductionTimeoutStopsTheTree(t *testing.T) {
	dirs := []string{"/usr/bin", "/bin"}
	sh, setsid, sleep := findTool(dirs, "sh"), findTool(dirs, "setsid"), findTool(dirs, "sleep")
	if sh == "" || setsid == "" || sleep == "" {
		t.Skip("sh and setsid are needed for the detached child")
	}
	restore := reproductionTimeout
	reproductionTimeout = 20 * time.Second
	t.Cleanup(func() { reproductionTimeout = restore })
	beat := filepath.Join(t.TempDir(), "heartbeat")
	loop := "while :; do : > " + beat + "; " + sleep + " 0.2; done"
	body := "_ = Clamp\n_ = exec.Command(" + quote(setsid) + ", " + quote(sh) + ", \"-c\", " + quote(loop) + ").Start()\ntime.Sleep(time.Minute)\nt.Fatal(\"not stopped\")"
	got := runReproduction(t, goReproducer(), goReproductionJob(t, nil), clampRequest("review.reproduce.r01", body, "os/exec", "time"), &executor.Executor{})
	if got.Status != domain.TaskTimedOut || got.Outcome != ReproductionTimeout {
		t.Fatalf("timeout: %+v\n%s", got, lastStdout(got))
	}
	if c := got.Executions[len(got.Executions)-1].Result.Cleanup; c != executor.CleanupConfirmed {
		t.Fatalf("cleanup %s", c)
	}
	first, err := os.Stat(beat)
	if err != nil {
		t.Fatalf("the detached child never started: %v", err)
	}
	time.Sleep(2 * time.Second)
	if last, err := os.Stat(beat); err != nil || !last.ModTime().Equal(first.ModTime()) {
		t.Fatal("a detached child outlived the run")
	}
}

func quote(s string) string { return "\"" + strings.ReplaceAll(s, "\"", "\\\"") + "\"" }

// TC-1426: without the namespace isolation the test is not written and not
// run.
func TestReproductionNeedsIsolation(t *testing.T) {
	job := goReproductionJob(t, nil)
	runner := &refuseIsolation{}
	got := goReproducer().Run(context.Background(), job, clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), runner)
	if got.Status != domain.TaskUnsupported || got.Outcome != isolationUnavailable || runner.calls > 1 || len(got.Runs) != 0 {
		t.Fatalf("without isolation: %+v, %d calls", got, runner.calls)
	}
	if _, err := os.Stat(filepath.Join(job.Snapshot.WorkspaceDir, "calc", "codeye_reproduction_test.go")); !os.IsNotExist(err) {
		t.Fatal("test file written without isolation")
	}
}

// TC-1427: Python (unittest, and pytest where it is installed) and
// JavaScript (node --test; jest and vitest with a module directory given)
// reproduce with reach from their own coverage; every reach reader fails
// closed on a missing or unreadable file.
func TestReproductionInPythonAndJavaScript(t *testing.T) {
	py := pythonReproducer(t)
	job := pythonReproductionJob(t)
	got := runReproduction(t, py, job, pyRequest("review.reproduce.r01", "self.assertEqual(clamp(10, 0, 5), 0)", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != Reproduced || got.Runner != "unittest" || got.TestPath != "tests/test_codeye_reproduction.py" || !slices.Equal(got.Reach.Executed, []int{4, 5}) {
		t.Fatalf("unittest: %+v\n%s", got, lastStdout(got))
	}
	if exec.Command(py.h.tools.Python, "-c", "import pytest").Run() == nil {
		pj := pythonReproductionJob(t, "pytest.ini", "[pytest]\n")
		req := pyRequest("review.reproduce.r02", "assert clamp(10, 0, 5) == 0", "from pkg.calc import clamp")
		got = runReproduction(t, py, pj, req, &executor.Executor{})
		if got.Outcome != Reproduced || got.Runner != "pytest" || !slices.Equal(got.Reach.Executed, []int{4, 5}) {
			t.Fatalf("pytest: %+v\n%s", got, lastStdout(got))
		}
		t.Logf("pytest reproduced, reach %v", got.Reach.Executed)
	}
	node, err := exec.LookPath("node")
	if err == nil {
		node, _ = filepath.EvalSymlinks(node)
		js := NewReproducer(Config{Node: node})
		fx := packtest.NewFixture(t, "", map[string]string{
			"package.json": `{"name":"fixture","scripts":{"test":"node --test"}}`,
			"src/calc.js":  clampJS + "\nmodule.exports = { clamp, other };\n",
		}, domain.Scope{})
		jj := fx.Job
		jj.RunID, jj.AttemptID, jj.AllowRepositoryCode = domain.NewID(), domain.NewID(), true
		got = runReproduction(t, js, jj, jsRequest("review.reproduce.r01", "assert.equal(clamp(10, 0, 5), 0);", "const { clamp } = require(\"./calc\");"), &executor.Executor{})
		if got.Outcome != Reproduced || got.Runner != "node-test" || !slices.Equal(got.Reach.Executed, []int{5, 6}) {
			t.Fatalf("node --test: %+v\n%s", got, lastStdout(got))
		}
		got = runReproduction(t, js, jj, jsRequest("review.reproduce.r02", "assert.equal(other(), 1);\nvoid clamp;", "const { clamp, other } = require(\"./calc\");"), &executor.Executor{})
		if got.Outcome != ReproductionReachMissing {
			t.Fatalf("node --test without reach: %+v", got)
		}
	}
	for _, tc := range []struct{ runner, env, script string }{
		{"jest", "CODEYE_TEST_JEST_MODULES", "jest"},
		{"vitest", "CODEYE_TEST_VITEST_MODULES", "vitest"},
	} {
		modules, npm := os.Getenv(tc.env), os.Getenv("CODEYE_TEST_NPM")
		if modules == "" || npm == "" || node == "" {
			continue
		}
		js := NewReproducer(Config{Node: node, Npm: npm})
		calc, imports := clampJS+"\nmodule.exports = { clamp, other };\n", []string{"const { clamp } = require(\"./calc\");"}
		if tc.runner == "vitest" {
			calc, imports = strings.ReplaceAll(clampJS, "function ", "export function "), []string{"import { clamp } from \"./calc.js\";"}
		}
		fx := packtest.NewFixture(t, "", map[string]string{
			"package.json": `{"name":"fixture","type":"` + map[bool]string{true: "module", false: "commonjs"}[tc.runner == "vitest"] + `","scripts":{"test":"` + tc.script + `"}}`,
			"src/calc.js":  calc,
		}, domain.Scope{})
		if err := os.Symlink(modules, filepath.Join(fx.Job.Snapshot.WorkspaceDir, "node_modules")); err != nil {
			t.Fatal(err)
		}
		jj := fx.Job
		jj.RunID, jj.AttemptID, jj.AllowRepositoryCode = domain.NewID(), domain.NewID(), true
		got = runReproduction(t, js, jj, jsRequest("review.reproduce.r01", "expect(clamp(10, 0, 5)).toBe(0);", imports...), &executor.Executor{})
		if got.Outcome != Reproduced || got.Runner != tc.runner || !slices.Contains(got.Reach.Executed, 5) {
			t.Fatalf("%s: %+v\n%s", tc.runner, got, lastStdout(got))
		}
		t.Logf("%s reproduced, reach %v", tc.runner, got.Reach.Executed)
	}
	dir := t.TempDir()
	garbled := filepath.Join(dir, "garbled")
	if err := os.WriteFile(garbled, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "v8"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "v8", "coverage-1.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, reach := range map[string]ReproductionReach{
		"go missing":       goReach(dir, "none", "example.test/x/calc.go", 1, 2),
		"go garbled":       goReach(dir, "garbled", "example.test/x/calc.go", 1, 2),
		"go other file":    goReach(dir, filepath.Base(writeFile(t, dir, "cover", "mode: set\nexample.test/x/other.go:1.1,2.2 1 1\n")), "example.test/x/calc.go", 1, 2),
		"python missing":   pythonReach(dir, "none", 1, 2),
		"python garbled":   pythonReach(dir, "garbled", 1, 2),
		"python no lines":  pythonReach(dir, filepath.Base(writeFile(t, dir, "empty.json", "{}")), 1, 2),
		"istanbul missing": istanbulReach(dir, "none", "/x/calc.js", 1, 2),
		"istanbul garbled": istanbulReach(dir, "garbled", "/x/calc.js", 1, 2),
		"v8 missing":       v8Reach(dir, "none", "/x/calc.js", []byte("a\nb\n"), false, 1, 2),
		"v8 garbled":       v8Reach(dir, "v8", "/x/calc.js", []byte("a\nb\n"), false, 1, 2),
	} {
		if reach.State != ReachUnavailable {
			t.Errorf("%s: %+v", name, reach)
		}
	}
	// A readable report without the cited file is absent, which run 1
	// reads as unavailable and the baseline as no lines.
	if r := istanbulReach(dir, filepath.Base(writeFile(t, dir, "cov.json", `{"/x/other.js":{"path":"/x/other.js","statementMap":{},"s":{}}}`)), "/x/calc.js", 1, 2); r.State != reachAbsent {
		t.Errorf("istanbul no file: %+v", r)
	}
}

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const clampPy = `def clamp(v, lo, hi):
    if v < lo:
        return lo
    if v > hi:
        return lo
    return v


def other():
    return 1
`

const clampJS = `function clamp(v, lo, hi) {
  if (v < lo) {
    return lo;
  }
  if (v > hi) {
    return lo;
  }
  return v;
}

function other() {
  return 1;
}
`

func pythonReproducer(t *testing.T) *Reproducer {
	t.Helper()
	py := os.Getenv("CODEYE_TEST_PYTHON")
	if py == "" {
		var err error
		if py, err = exec.LookPath("python3"); err != nil {
			t.Skip("python3 not found")
		}
	}
	return NewReproducer(Config{Python: py})
}

func pythonReproductionJob(t *testing.T, extra ...string) analysis.Job {
	t.Helper()
	files := map[string]string{
		"pyproject.toml":      "[project]\nname = 'example'\nversion = '1.0'\n",
		"pkg/__init__.py":     "",
		"pkg/calc.py":         clampPy,
		"tests/test_other.py": "import unittest\n\nfrom pkg.calc import other\n\n\nclass OtherTest(unittest.TestCase):\n    def test_other(self):\n        self.assertEqual(other(), 1)\n",
	}
	for i := 0; i+1 < len(extra); i += 2 {
		files[extra[i]] = extra[i+1]
	}
	job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowRepositoryCode = true
	return job
}

// pyRequest cites clamp's branch for a value above hi (pkg/calc.py:4-5).
func pyRequest(key, body string, imports ...string) ReproductionRequest {
	return ReproductionRequest{Key: key, CitedPath: "pkg/calc.py", CitedStart: 4, CitedEnd: 5, Symbol: "clamp", Imports: imports, Body: body}
}

// jsRequest cites clamp's branch for a value above hi (src/calc.js:5-6).
func jsRequest(key, body string, imports ...string) ReproductionRequest {
	return ReproductionRequest{Key: key, CitedPath: "src/calc.js", CitedStart: 5, CitedEnd: 6, Symbol: "clamp", Imports: imports, Body: body}
}

// exited is a runner result that exited with code.
func exited(code int) executor.Result {
	return executor.Result{Status: executor.StatusExited, ExitCode: &code}
}

// TC-1429: reach is the test's own. Cited lines that run during package
// initialisation (a variable initialiser, init, a TestMain before m.Run)
// or on import in Python or JavaScript also run without the test body, so
// a test that never calls the code does not reach them, also when the
// package keeps state between executions, imports from the test body or
// starts a thread on import.
func TestReproductionReachIsTheTests(t *testing.T) {
	r := goReproducer()
	untaken := "if false {\n\tt.Fatal(Clamp(1, 2, 3))\n}"
	for name, extra := range map[string]map[string]string{
		"variable": {"calc/seed.go": "package calc\n\nvar seeded = Clamp(10, 0, 5)\n"},
		"init":     {"calc/seed.go": "package calc\n\nfunc init() { _ = Clamp(10, 0, 5) }\n"},
		"TestMain": {"calc/main_test.go": "package calc\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\t_ = Clamp(10, 0, 5)\n\tos.Exit(m.Run())\n}\n"},
	} {
		got := runReproduction(t, r, goReproductionJob(t, extra), clampRequest("review.reproduce.r01", untaken), &executor.Executor{})
		if got.Outcome != ReproductionReachMissing || len(got.Runs) != 1 || got.Runs[0].Test != TestPassed {
			t.Fatalf("go %s: %+v", name, got)
		}
	}
	// The same package with a test that does call the code still reaches it.
	got := runReproduction(t, r, goReproductionJob(t, map[string]string{"calc/seed.go": "package calc\n\nvar seeded = Clamp(-1, 0, 5)\n"}),
		clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
	if got.Outcome != Reproduced || !slices.Equal(got.Reach.Executed, []int{9}) {
		t.Fatalf("go with a called claim: %+v", got)
	}

	py := pythonReproducer(t)
	pj := pythonReproductionJob(t, "pkg/calc.py", clampPy+"\n\nSEEDED = clamp(10, 0, 5)\n")
	got = runReproduction(t, py, pj, pyRequest("review.reproduce.r01", "if False:\n    self.assertEqual(clamp(1, 2, 3), 0)\nself.assertTrue(True)", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionReachMissing {
		t.Fatalf("python import: %+v\n%s", got, lastStdout(got))
	}

	node := lookNode(t)
	js := NewReproducer(Config{Node: node})
	jj := nodeTestJob(t, map[string]string{"src/calc.js": clampJS + "\nclamp(10, 0, 5);\nmodule.exports = { clamp, other };\n"})
	got = runReproduction(t, js, jj, jsRequest("review.reproduce.r01", "if (false) {\n  assert.equal(clamp(1, 2, 3), 0);\n}\nassert.ok(true);", "const { clamp } = require(\"./calc\");"), &executor.Executor{})
	if got.Outcome != ReproductionReachMissing {
		t.Fatalf("javascript load: %+v\n%s", got, lastStdout(got))
	}
	// State left by one execution for the next: a package that calls the
	// cited code on its first run only (a flag file in the directory that
	// holds the execution's HOME and TMPDIR) or on every run after the
	// first. The baseline runs first and every run
	// has its own emptied directory, so neither is reach.
	flagGo := func(first bool) map[string]string {
		cond := "err != nil"
		if !first {
			cond = "err == nil"
		}
		return map[string]string{"calc/seed.go": "package calc\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n)\n\nfunc init() {\n\tflag := filepath.Join(filepath.Dir(filepath.Dir(os.TempDir())), \"flag\")\n" +
			"\t_, err := os.Stat(flag)\n\tif " + cond + " {\n\t\t_ = Clamp(10, 0, 5)\n\t}\n\t_ = os.WriteFile(flag, nil, 0o600)\n}\n"}
	}
	for _, first := range []bool{true, false} {
		got := runReproduction(t, r, goReproductionJob(t, flagGo(first)), clampRequest("review.reproduce.r01", untaken), &executor.Executor{})
		if got.Outcome != ReproductionReachMissing {
			t.Fatalf("go flag file (first %v): %+v", first, got)
		}
	}
	flagJS := clampJS + "\nconst fs = require(\"fs\"), os = require(\"os\"), path = require(\"path\");\nconst flag = path.join(path.dirname(path.dirname(os.tmpdir())), \"flag\");\n" +
		"if (!fs.existsSync(flag)) {\n  fs.writeFileSync(flag, \"\");\n  clamp(10, 0, 5);\n}\nmodule.exports = { clamp, other };\n"
	got = runReproduction(t, js, nodeTestJob(t, map[string]string{"src/calc.js": flagJS}), jsRequest("review.reproduce.r01", "if (false) {\n  assert.equal(clamp(1, 2, 3), 0);\n}\nassert.ok(true);", "const { clamp } = require(\"./calc\");"), &executor.Executor{})
	if got.Outcome != ReproductionReachMissing {
		t.Fatalf("javascript flag file: %+v\n%s", got, lastStdout(got))
	}
	// A module whose top level calls the cited code reaches it from a
	// module body even when the test imports it; a thread started on
	// import is not the test's.
	seeder := "pkg/seeder.py"
	for name, tc := range map[string]struct{ module, body string }{
		"body import": {"from pkg.calc import clamp\nclamp(10, 0, 5)\n", "import pkg.seeder\nself.assertTrue(clamp)"},
		"thread":      {"import threading, time\nfrom pkg.calc import clamp\n\n\ndef _go():\n    time.sleep(0.3)\n    clamp(10, 0, 5)\n\n\nthreading.Thread(target=_go).start()\n", "import time\ntime.sleep(1.5)\nself.assertTrue(clamp)"},
	} {
		imports := []string{"from pkg.calc import clamp"}
		if name == "thread" {
			imports = append(imports, "import pkg.seeder")
		}
		got = runReproduction(t, py, pythonReproductionJob(t, seeder, tc.module), pyRequest("review.reproduce.r01", tc.body, imports...), &executor.Executor{})
		if got.Outcome != ReproductionReachMissing {
			t.Fatalf("python %s: %+v\n%s", name, got, lastStdout(got))
		}
	}
	// A coroutine and a generator the test drives are the test's.
	for name, body := range map[string]string{
		"coroutine": "import asyncio\n\nasync def go():\n    return clamp(10, 0, 5)\n\nself.assertEqual(asyncio.run(go()), 0)",
		"generator": "def gen():\n    yield clamp(10, 0, 5)\n\nself.assertEqual(next(gen()), 0)",
	} {
		got = runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r01", body, "from pkg.calc import clamp"), &executor.Executor{})
		if got.Outcome != Reproduced || !slices.Equal(got.Reach.Executed, []int{4, 5}) {
			t.Fatalf("python %s: %+v\n%s", name, got, lastStdout(got))
		}
	}
	// A JavaScript test that loads the cited module itself: the baseline
	// never loads it, which is no lines rather than no record.
	got = runReproduction(t, js, nodeTestJob(t, nil), jsRequest("review.reproduce.r01", "const { clamp } = await import(\"./calc.js\");\nassert.equal(clamp(10, 0, 5), 0);"), &executor.Executor{})
	if got.Outcome != Reproduced || !slices.Equal(got.Reach.Executed, []int{5, 6}) {
		t.Fatalf("javascript dynamic import: %+v\n%s", got, lastStdout(got))
	}
	if r := withoutBaseline(ReproductionReach{State: ReachConfirmed, Executed: []int{4, 5}}, TestFailed, ReproductionReach{State: ReachMissing}); r.State != ReachUnavailable {
		t.Fatalf("failed baseline: %+v", r)
	}
	if r := withoutBaseline(ReproductionReach{State: ReachConfirmed, Executed: []int{4, 5}}, TestPassed, ReproductionReach{State: ReachConfirmed, Executed: []int{4}}); !slices.Equal(r.Executed, []int{5}) {
		t.Fatalf("partial baseline: %+v", r)
	}
}

func lookNode(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	node, _ = filepath.EvalSymlinks(node)
	return node
}

func nodeTestJob(t *testing.T, files map[string]string) analysis.Job {
	t.Helper()
	all := map[string]string{"package.json": `{"name":"fixture","scripts":{"test":"node --test"}}`, "src/calc.js": clampJS + "\nmodule.exports = { clamp, other };\n"}
	for k, v := range files {
		all[k] = v
	}
	job := packtest.NewFixture(t, "", all, domain.Scope{}).Job
	job.RunID, job.AttemptID, job.AllowRepositoryCode = domain.NewID(), domain.NewID(), true
	return job
}

// TC-1430: the test file's shape is checked on the assembled text. A
// Python body or import holding a line break other than a newline is
// refused before anything runs; the parse of the assembled file accepts only
// imports and the platform's test function (or class); a JavaScript file
// is parsed the same way, and a body that closes the test call to add code
// or a second test is refused without a run.
func TestReproductionShapeIsTheAssembledFile(t *testing.T) {
	for name, req := range map[string]ReproductionRequest{
		"carriage return": pyRequest("k", "self.assertTrue(True)\rdef test_codeye_reproduction(self):\n    pass", "from pkg.calc import clamp"),
		"line separator":  pyRequest("k", "self.assertTrue(clamp)\u2028x = 1", "from pkg.calc import clamp"),
		"import newline":  pyRequest("k", "self.assertTrue(clamp)", "from pkg.calc import clamp\nimport os"),
	} {
		_, checks := assemblePython("unittest", req, "pkg.calc")
		if checks[0] != (ReproductionCheck{CheckShape, false}) {
			t.Fatalf("%s: %+v", name, checks)
		}
	}
	py := pythonReproducer(t)
	got := runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r01", "self.assertTrue(True)\rimport os", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionTestRejected || !checkFailed(got, CheckShape) || len(got.Executions) != 0 {
		t.Fatalf("python carriage return: %+v", got)
	}
	got = runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r01", "x = (\nself.assertTrue(clamp)", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionNotCompiled || len(got.Runs) != 0 || !slices.Equal(runNames(got), []string{"reproduce.isolation", "reproduce.python-shape"}) {
		t.Fatalf("python syntax: %+v", got)
	}
	dir := t.TempDir()
	checker := writeFile(t, dir, "shape.py", shapeChecker)
	for name, tc := range map[string]struct{ runner, file, want string }{
		"pytest":         {"pytest", "import os\nfrom a import b\n\n\ndef test_codeye_reproduction():\n    assert b\n", "ok"},
		"unittest":       {"unittest", "import unittest\n\n\nclass CodeyeReproductionTest(unittest.TestCase):\n    def test_codeye_reproduction(self):\n        pass\n", "ok"},
		"second test":    {"pytest", "def test_codeye_reproduction():\n    pass\ndef test_codeye_reproduction():\n    pass\n", "shape"},
		"top-level code": {"pytest", "import os\nos.getcwd()\ndef test_codeye_reproduction():\n    pass\n", "shape"},
		"late import":    {"pytest", "def test_codeye_reproduction():\n    pass\nimport os\n", "shape"},
		"decorated":      {"pytest", "import x\n@x.mark\ndef test_codeye_reproduction():\n    pass\n", "shape"},
		"fixture arg":    {"pytest", "def test_codeye_reproduction(tmp_path):\n    pass\n", "shape"},
		"second method":  {"unittest", "import unittest\nclass CodeyeReproductionTest(unittest.TestCase):\n    def test_codeye_reproduction(self):\n        pass\n    def setUp(self):\n        pass\n", "shape"},
		"syntax":         {"pytest", "def test_codeye_reproduction(:\n", "syntax"},
	} {
		file := writeFile(t, dir, "t.py", tc.file)
		out, err := exec.Command(py.h.tools.Python, "-I", "-B", checker, file, tc.runner).Output()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Fatalf("%s: %q %v", name, out, err)
		}
	}

	node := lookNode(t)
	js := NewReproducer(Config{Node: node})
	got = runReproduction(t, js, nodeTestJob(t, nil), jsRequest("review.reproduce.r01", "assert.equal(clamp(10, 0, 5), 0);\n});\nclamp(10, 0, 5);\ntest(\"other\", async () => {", "const { clamp } = require(\"./calc\");"), &executor.Executor{})
	if got.Outcome != ReproductionTestRejected || !checkFailed(got, CheckShape) || len(got.Runs) != 0 {
		t.Fatalf("javascript escape: %+v\n%s", got, lastStdout(got))
	}
	got = runReproduction(t, js, nodeTestJob(t, nil), jsRequest("review.reproduce.r01", "assert.equal(clamp(10, 0, 5), 0;", "const { clamp } = require(\"./calc\");"), &executor.Executor{})
	if got.Outcome != ReproductionNotCompiled || len(got.Runs) != 0 {
		t.Fatalf("javascript syntax: %+v", got)
	}
	jsChecker := writeFile(t, dir, "shape.cjs", javascriptShapeChecker)
	for name, tc := range map[string]struct{ syntax, file, want string }{
		"esm":       {"js", "import test from \"node:test\";\nimport { a } from \"./a.js\";\n\ntest(\"codeye reproduction\", async () => {\n  a();\n});\n", "ok"},
		"cjs":       {"js", "const test = require(\"node:test\");\nconst { a } = require(\"./a\");\ntest(\"codeye reproduction\", async () => {\n});\n", "ok"},
		"ts":        {"ts", "import { a } from \"./a\";\ntest(\"codeye reproduction\", async () => {\n  const x: number = a();\n});\n", "ok"},
		"two tests": {"js", "test(\"codeye reproduction\", async () => {});\ntest(\"codeye reproduction\", async () => {});\n", "shape"},
		"top code":  {"js", "const a = require(\"./a\");\na();\ntest(\"codeye reproduction\", async () => {});\n", "shape"},
		"title":     {"js", "test(\"other\", async () => {});\n", "shape"},
		"not async": {"js", "test(\"codeye reproduction\", () => {});\n", "shape"},
		"jsx":       {"jsx", "test(\"codeye reproduction\", async () => { <a/>; });\n", "shape"},
		"syntax":    {"js", "test(\"codeye reproduction\", async () => {\n", "syntax"},
	} {
		file := writeFile(t, dir, "t.js", tc.file)
		out, err := exec.Command(node, "--no-warnings", "--expose-internals", jsChecker, file, ReproductionTestName, tc.syntax).Output()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Fatalf("javascript %s: %q %v", name, out, err)
		}
	}
}

// TC-1431: a pass counts only with a zero exit, for every runner's report
// and in both runs.
func TestReproductionPassNeedsAZeroExit(t *testing.T) {
	dir := t.TempDir()
	if s := classifyJUnit(dir, filepath.Base(writeFile(t, dir, "j.xml", `<testsuite><testcase name="test_codeye_reproduction"/></testsuite>`)), exited(1)); s != TestExitNonZero {
		t.Fatalf("junit: %s", s)
	}
	testFile := writeFile(t, dir, "codeye-reproduction.test.js", "")
	report := filepath.Base(writeFile(t, dir, "r.json", `{"testResults":[{"name":`+strconv.Quote(testFile)+`,"status":"passed","assertionResults":[{"title":"codeye reproduction","status":"passed"}]}]}`))
	if s := classifyJestReport(dir, report, testFile, ReproductionTestName, exited(1)); s != TestExitNonZero {
		t.Fatalf("jest: %s", s)
	}
	if s := classifyJestReport(dir, report, testFile, ReproductionTestName, exited(0)); s != TestPassed {
		t.Fatalf("jest zero exit: %s", s)
	}
	tap := exited(1)
	tap.Stdout.Data = []byte("ok 1 - codeye reproduction\n")
	if s := classifyTAP(tap, ReproductionTestName); s != TestExitNonZero {
		t.Fatalf("tap: %s", s)
	}
	unit := exited(1)
	unit.Stderr.Data = []byte("test_codeye_reproduction (tests.test_codeye_reproduction.CodeyeReproductionTest.test_codeye_reproduction) ... ok\n\nRan 1 test in 0.001s\n")
	if s := classifyUnittest(unit); s != TestExitNonZero {
		t.Fatalf("unittest: %s", s)
	}
	gr := exited(1)
	gr.Stdout.Data = []byte(`{"Action":"run","Test":"TestCodeyeReproduction"}` + "\n" + `{"Action":"pass","Test":"TestCodeyeReproduction"}`)
	if s := classifyGo(gr, "x_test.go", goReproductionName); s != TestExitNonZero {
		t.Fatalf("go: %s", s)
	}

	py := pythonReproducer(t)
	exit := "atexit.register(os._exit, 3)\nself.assertEqual(clamp(10, 0, 5), 0)"
	got := runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r01", exit, "import atexit", "import os", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionExitNonZero || len(got.Runs) != 1 || got.Runs[0].Test != TestExitNonZero {
		t.Fatalf("run 1: %+v\n%s", got, lastStdout(got))
	}
	marker := strconv.Quote(filepath.Join(t.TempDir(), "second"))
	second := "if os.path.exists(" + marker + "):\n    atexit.register(os._exit, 3)\nopen(" + marker + ", \"w\").close()\nself.assertEqual(clamp(10, 0, 5), 0)"
	got = runReproduction(t, py, pythonReproductionJob(t), pyRequest("review.reproduce.r01", second, "import atexit", "import os", "from pkg.calc import clamp"), &executor.Executor{})
	if got.Outcome != ReproductionExitNonZero || len(got.Runs) != 2 || got.Runs[1].Test != TestExitNonZero {
		t.Fatalf("run 2: %+v\n%s", got, lastStdout(got))
	}
}

// scriptedRunner answers the calls listed in at and runs the others.
type scriptedRunner struct {
	real  executor.Runner
	calls int
	at    map[int]func() executor.Result
}

func (s *scriptedRunner) Run(ctx context.Context, spec executor.Spec) executor.Result {
	i := s.calls
	s.calls++
	if f, ok := s.at[i]; ok {
		return f()
	}
	return s.real.Run(ctx, spec)
}

// TC-1432: the cleanup state, cancellation and time limit of the execution
// that just ended decide the outcome at once, whether its record was
// written or not and whether the step looks successful: a preparation
// with exit 0 and a usable answer (Go module JSON, a shape check's "ok")
// that did not clean up is cleanup_uncertain, never reproduced. A
// cancelled context ends a run as cancelled.
func TestReproductionCleanupBeforeTheRecord(t *testing.T) {
	saved := writeExecution
	t.Cleanup(func() { writeExecution = saved })
	failing := ""
	writeExecution = func(dir, name string, res executor.Result) (analysis.Execution, error) {
		if name == failing {
			return analysis.Execution{}, os.ErrPermission
		}
		return saved(dir, name, res)
	}
	answer := func(stdout string, status executor.Status, cleanup executor.Cleanup) func() executor.Result {
		return func() executor.Result {
			r := exited(0)
			r.Status, r.Cleanup, r.Stdout.Data = status, cleanup, []byte(stdout)
			return r
		}
	}
	module := `{"Module":{"Path":"example.test/repro"},"Go":"1.22"}`
	goReq := clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}")
	for _, recorded := range []bool{true, false} {
		for call, name := range map[int]string{0: "reproduce.isolation", 1: "reproduce.go-module", 2: "reproduce.baseline", 3: "reproduce.run.1"} {
			failing = ""
			if !recorded {
				failing = name
			}
			runner := &scriptedRunner{real: &executor.Executor{}, at: map[int]func() executor.Result{call: answer(module, executor.StatusExited, executor.CleanupUncertain)}}
			got := goReproducer().Run(context.Background(), goReproductionJob(t, nil), goReq, runner)
			if got.Outcome == isolationUnavailable {
				t.Skip("isolated loopback namespace unavailable")
			}
			if got.Status != domain.TaskFailed || got.Outcome != pack.ReasonCleanupUncertain {
				t.Fatalf("%s (recorded %v): %s/%s", name, recorded, got.Status, got.Outcome)
			}
		}
	}
	failing = ""
	runner := &scriptedRunner{real: &executor.Executor{}, at: map[int]func() executor.Result{1: answer(module, executor.StatusTimedOut, executor.CleanupConfirmed)}}
	if got := goReproducer().Run(context.Background(), goReproductionJob(t, nil), goReq, runner); got.Status != domain.TaskTimedOut || got.Outcome != ReproductionTimeout {
		t.Fatalf("preparation timed out: %s/%s", got.Status, got.Outcome)
	}
	py := pythonReproducer(t)
	runner = &scriptedRunner{real: &executor.Executor{}, at: map[int]func() executor.Result{1: answer("ok\n", executor.StatusExited, executor.CleanupUncertain)}}
	got := py.Run(context.Background(), pythonReproductionJob(t), pyRequest("review.reproduce.r01", "self.assertEqual(clamp(10, 0, 5), 0)", "from pkg.calc import clamp"), runner)
	if got.Status != domain.TaskFailed || got.Outcome != pack.ReasonCleanupUncertain || len(got.Runs) != 0 {
		t.Fatalf("python shape: %s/%s", got.Status, got.Outcome)
	}
	js := NewReproducer(Config{Node: lookNode(t)})
	runner = &scriptedRunner{real: &executor.Executor{}, at: map[int]func() executor.Result{1: answer("ok\n", executor.StatusExited, executor.CleanupUncertain)}}
	got = js.Run(context.Background(), nodeTestJob(t, nil), jsRequest("review.reproduce.r01", "assert.equal(clamp(10, 0, 5), 0);", "const { clamp } = require(\"./calc\");"), runner)
	if got.Status != domain.TaskFailed || got.Outcome != pack.ReasonCleanupUncertain || len(got.Runs) != 0 {
		t.Fatalf("javascript shape: %s/%s", got.Status, got.Outcome)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner = &scriptedRunner{real: &executor.Executor{}, at: map[int]func() executor.Result{3: func() executor.Result {
		cancel()
		return executor.Result{Status: executor.StatusCancelled, Cleanup: executor.CleanupConfirmed}
	}}}
	got = goReproducer().Run(ctx, goReproductionJob(t, nil), goReq, runner)
	if got.Status != domain.TaskCancelled || got.Outcome != pack.ReasonCancelled {
		t.Fatalf("cancelled: %s/%s", got.Status, got.Outcome)
	}
}

// TC-1433: the whole work copy is compared, not only the cited directory:
// a write elsewhere (even with the modification time set back), a rewrite
// of the platform's own test file, or a directory replaced by a link is a
// change; a work copy that already differs from the manifest does not run;
// a taken test path, a replace outside the snapshot and a package path that
// reads as a wildcard are refused before the run.
func TestReproductionWatchesTheWholeWorkCopy(t *testing.T) {
	r := goReproducer()
	elsewhere := "info, _ := os.Stat(\"../notes/data.txt\")\n_ = os.WriteFile(\"../notes/data.txt\", []byte(\"changed\"), 0o600)\n_ = os.Chtimes(\"../notes/data.txt\", info.ModTime(), info.ModTime())\nif Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"
	got := runReproduction(t, r, goReproductionJob(t, map[string]string{"notes/data.txt": "original"}), clampRequest("review.reproduce.r01", elsewhere, "os"), &executor.Executor{})
	if got.Outcome != ReproductionWorkspaceChanged {
		t.Fatalf("write elsewhere: %+v", got)
	}
	own := "_ = os.WriteFile(\"codeye_reproduction_test.go\", []byte(\"package calc\\n\"), 0o600)\nif Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"
	got = runReproduction(t, r, goReproductionJob(t, nil), clampRequest("review.reproduce.r01", own, "os"), &executor.Executor{})
	if got.Outcome != ReproductionWorkspaceChanged || len(got.Runs) != 1 {
		t.Fatalf("rewritten test file: %+v", got)
	}
	swap := "_ = os.Rename(\"../notes\", \"../notes.old\")\n_ = os.Symlink(\"/\", \"../notes\")\nif Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"
	got = runReproduction(t, r, goReproductionJob(t, map[string]string{"notes/data.txt": "original"}), clampRequest("review.reproduce.r01", swap, "os"), &executor.Executor{})
	if got.Outcome != ReproductionWorkspaceChanged {
		t.Fatalf("directory replaced by a link: %+v", got)
	}

	job := goReproductionJob(t, nil)
	if err := os.WriteFile(filepath.Join(job.Snapshot.WorkspaceDir, "calc", "calc.go"), []byte(clampGo+"// edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = runReproduction(t, r, job, clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
	if got.Outcome != ReproductionWorkspaceChanged || len(got.Executions) != 0 {
		t.Fatalf("already different: %+v", got)
	}
	for _, taken := range []string{"calc/codeye_reproduction_test.go", "calc/codeye_reproduction_baseline_test.go"} {
		got = runReproduction(t, r, goReproductionJob(t, map[string]string{taken: "package calc\n"}), clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
		if got.Status != domain.TaskUnsupported || got.Outcome != ReproductionPathTaken || len(got.Executions) != 0 {
			t.Fatalf("taken %s: %+v", taken, got)
		}
	}
	got = runReproduction(t, r, goReproductionJob(t, map[string]string{"go.mod": "module example.test/repro\n\ngo 1.22\n\nreplace example.test/dep => ../dep\n"}),
		clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}"), &executor.Executor{})
	if got.Status != domain.TaskSkippedPolicy || got.Outcome != "replace_outside_snapshot" || len(got.Runs) != 0 {
		t.Fatalf("replace outside: %+v", got)
	}
	wild := goReproductionJob(t, map[string]string{"calc...x/calc.go": clampGo})
	req := clampRequest("review.reproduce.r01", "if Clamp(10, 0, 5) != 0 {\n\tt.Fatal(\"x\")\n}")
	req.CitedPath = "calc...x/calc.go"
	got = r.Run(context.Background(), wild, req, &executor.Executor{})
	if got.Status != domain.TaskUnsupported || got.Outcome != ReproductionPathUnsafe || len(got.Executions) != 0 {
		t.Fatalf("wildcard package: %+v", got)
	}
	node := lookNode(t)
	dash := nodeTestJob(t, map[string]string{"-r/calc.js": clampJS + "\nmodule.exports = { clamp, other };\n"})
	jreq := jsRequest("review.reproduce.r01", "assert.equal(clamp(10, 0, 5), 0);", "const { clamp } = require(\"./calc\");")
	jreq.CitedPath = "-r/calc.js"
	got = runReproduction(t, NewReproducer(Config{Node: node}), dash, jreq, &executor.Executor{})
	if got.Outcome != Reproduced {
		t.Fatalf("directory named like an option: %+v\n%s", got, lastStdout(got))
	}
}

// TC-1434: reports and coverage the test process left are read within
// bounds: a link to another scratch file, deep JUnit nesting, more line
// numbers than the cited lines, out-of-range coordinates and coverage past
// the total size are unreadable. Istanbul counts only statements inside a
// function, V8 never the script's own ranges, and offsets follow what V8
// compiled (an ES module without its byte order mark).
func TestReproductionReadsReportsWithinBounds(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "real.xml", `<testsuite><testcase name="test_codeye_reproduction"/></testsuite>`)
	if err := os.Symlink("real.xml", filepath.Join(dir, "inside.xml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if s := classifyJUnit(dir, "real.xml", exited(0)); s != TestPassed {
		t.Fatalf("regular report: %s", s)
	}
	if s := classifyJUnit(dir, "inside.xml", exited(0)); s != TestNotRun {
		t.Fatalf("link inside the scratch: %s", s)
	}
	deep := strings.Repeat("<a>", 100_000) + strings.Repeat("</a>", 100_000)
	if s := classifyJUnit(dir, filepath.Base(writeFile(t, dir, "deep.xml", deep)), exited(0)); s != TestNotRun {
		t.Fatalf("deep report: %s", s)
	}
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"in range":     {`{"lines": [4]}`, ReachConfirmed},
		"too many":     {`{"lines": [` + strings.TrimSuffix(strings.Repeat("4,", 81), ",") + `]}`, ReachUnavailable},
		"out of range": {`{"lines": [4, 100]}`, ReachUnavailable},
		"trailing":     {`{"lines": [4]} {}`, ReachUnavailable},
		"fraction":     {`{"lines": [4.5]}`, ReachUnavailable},
	} {
		if r := pythonReach(dir, filepath.Base(writeFile(t, dir, "lines.json", tc.body)), 4, 5); r.State != tc.want {
			t.Fatalf("python %s: %+v", name, r)
		}
	}
	// A report in the shape jest's V8 provider writes: clamp (lines 1-6) is
	// a function, lines 7-9 run on loading.
	cov := `{"/x/calc.js":{"path":"/x/calc.js",
		"fnMap":{"0":{"name":"clamp","loc":{"start":{"line":1,"column":0},"end":{"line":6,"column":null}}}},
		"statementMap":{"0":{"start":{"line":2,"column":0},"end":{"line":2,"column":12}},"1":{"start":{"line":3,"column":0},"end":{"line":3,"column":13}},
			"2":{"start":{"line":5,"column":0},"end":{"line":5,"column":11}},"3":{"start":{"line":7,"column":0},"end":{"line":7,"column":19}},
			"4":{"start":{"line":8,"column":0},"end":{"line":8,"column":8}}},
		"s":{"0":2,"1":1,"2":0,"3":1,"4":1}}}`
	ist := filepath.Base(writeFile(t, dir, "coverage-final.json", cov))
	if r := istanbulReach(dir, ist, "/x/calc.js", 2, 5); r.State != ReachConfirmed || !slices.Equal(r.Executed, []int{2, 3}) {
		t.Fatalf("istanbul inside a function: %+v", r)
	}
	if r := istanbulReach(dir, ist, "/x/calc.js", 7, 8); r.State != ReachMissing {
		t.Fatalf("istanbul on loading: %+v", r)
	}
	for name, bad := range map[string]string{
		"huge":     `{"/x/calc.js":{"fnMap":{},"statementMap":{"0":{"start":{"line":1,"column":0},"end":{"line":9000000000000000000,"column":0}}},"s":{"0":1}}}`,
		"negative": `{"/x/calc.js":{"fnMap":{},"statementMap":{"0":{"start":{"line":-3,"column":0},"end":{"line":1,"column":0}}},"s":{"0":1}}}`,
		"reversed": `{"/x/calc.js":{"fnMap":{"0":{"loc":{"start":{"line":5,"column":0},"end":{"line":1,"column":0}}}},"statementMap":{},"s":{}}}`,
	} {
		if r := istanbulReach(dir, filepath.Base(writeFile(t, dir, "bad.json", bad)), "/x/calc.js", 1, 2); r.State != ReachUnavailable {
			t.Fatalf("istanbul %s: %+v", name, r)
		}
	}

	if got := lineOffsets("a\n  b\n\n\tc"); !slices.Equal(got, []int{0, 4, -1, 8}) {
		t.Fatalf("offsets: %v", got)
	}
	if got := lineOffsets("\U0001F600x\ny"); !slices.Equal(got, []int{0, 4}) {
		t.Fatalf("surrogate offsets: %v", got)
	}
	if got := lineOffsets("\uFEFFab\n c"); !slices.Equal(got, []int{1, 5}) {
		t.Fatalf("byte order mark offsets: %v", got)
	}
	// An ES module is compiled without its byte order mark: line 2 starts
	// at offset 24, inside f's range and before the block that never ran.
	src := []byte("\uFEFFexport function f() {\n  return 1;\n}\n")
	v8dir := filepath.Join(dir, "v8esm")
	if err := os.Mkdir(v8dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, v8dir, "coverage-1.json", `{"result":[{"url":"file:///x/calc.mjs","functions":[
		{"functionName":"","ranges":[{"startOffset":0,"endOffset":38,"count":1}]},
		{"functionName":"f","ranges":[{"startOffset":7,"endOffset":36,"count":1},{"startOffset":25,"endOffset":34,"count":0}]}]}]}`)
	if r := v8Reach(dir, "v8esm", "/x/calc.mjs", src, true, 2, 2); r.State != ReachConfirmed {
		t.Fatalf("es module offsets: %+v", r)
	}
	if r := v8Reach(dir, "v8esm", "/x/calc.mjs", src, false, 2, 2); r.State != ReachMissing {
		t.Fatalf("commonjs offsets: %+v", r)
	}
	// A block of the script's top level that ran is not reach.
	top := []byte("if (x) {\n  y();\n}\n")
	v8top := filepath.Join(dir, "v8top")
	if err := os.Mkdir(v8top, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, v8top, "coverage-1.json", `{"result":[{"url":"file:///x/top.js","functions":[
		{"functionName":"","ranges":[{"startOffset":0,"endOffset":18,"count":1},{"startOffset":7,"endOffset":17,"count":1}]}]}]}`)
	if r := v8Reach(dir, "v8top", "/x/top.js", top, false, 2, 2); r.State != ReachMissing {
		t.Fatalf("top-level block: %+v", r)
	}
	big := filepath.Join(dir, "v8big")
	if err := os.Mkdir(big, 0o700); err != nil {
		t.Fatal(err)
	}
	chunk := `{"result":[],"pad":"` + strings.Repeat("x", 7<<20) + `"}`
	for i := range 5 {
		writeFile(t, big, "coverage-"+itoa(i)+".json", chunk)
	}
	if r := v8Reach(dir, "v8big", "/x/calc.js", []byte("a\nb\n"), false, 1, 2); r.State != ReachUnavailable {
		t.Fatalf("coverage past the total: %+v", r)
	}
}

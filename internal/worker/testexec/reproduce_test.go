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
	if !slices.Equal(runNames(got), []string{"reproduce.isolation", "reproduce.go-module", "reproduce.run.1", "reproduce.baseline", "reproduce.run.2"}) ||
		!slices.Contains(got.Limitations, "repository_code_executed") {
		t.Fatalf("executions %v, limitations %v", runNames(got), got.Limitations)
	}
	run := got.Executions[2].Result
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
	report := write("two.json", `{"testResults":[{"name":"`+testFile+`","status":"passed","assertionResults":[{"title":"codeye reproduction","status":"passed"},{"title":"other","status":"passed"}]}]}`)
	if s := classifyJestReport(dir, report, testFile, ReproductionTestName, exited(0)); s != TestNotRun {
		t.Fatalf("jest: %s", s)
	}
	report = write("load.json", `{"testResults":[{"name":"`+testFile+`","status":"failed","assertionResults":[]}]}`)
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
		"istanbul no file": istanbulReach(dir, filepath.Base(writeFile(t, dir, "cov.json", `{"/x/other.js":{"path":"/x/other.js","statementMap":{},"s":{}}}`)), "/x/calc.js", 1, 2),
		"v8 missing":       v8Reach(dir, "none", "/x/calc.js", []byte("a\nb\n"), false, 1, 2),
		"v8 garbled":       v8Reach(dir, "v8", "/x/calc.js", []byte("a\nb\n"), false, 1, 2),
	} {
		if reach.State != ReachUnavailable {
			t.Errorf("%s: %+v", name, reach)
		}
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

package testexec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// A reproduction test is a test the platform assembles from a model's
// imports and body for one review candidate, writes next to the cited code in
// the attempt work copy and runs itself (docs/EXECUTION.md#재현-테스트-실행,
// A167). The test asserts the claimed faulty behaviour: only a pass of the
// one named test, twice and with a zero exit, that executed a cited line
// the test itself reached, with the work copy unchanged, is reproduced.
// Every other result keeps the candidate's verdict and names why.

// Outcome codes of a reproduction run. Reproduced is the only one that
// reproduces; NotObserved is a test that ran and failed and refutes nothing.
const (
	Reproduced                   = "reproduced"
	ReproductionNotObserved      = "reproduction_not_observed"
	ReproductionTestRejected     = "reproduction_test_rejected"
	ReproductionNotCompiled      = "reproduction_test_not_compiled"
	ReproductionNotBuildable     = "reproduction_package_not_buildable"
	ReproductionNotRun           = "reproduction_test_not_run"
	ReproductionSkipped          = "reproduction_test_skipped"
	ReproductionExitNonZero      = "reproduction_runner_exit_nonzero"
	ReproductionReachMissing     = "reproduction_reach_missing"
	ReproductionReachUnavailable = "reproduction_reach_unavailable"
	ReproductionUnstable         = "reproduction_unstable"
	ReproductionWorkspaceChanged = "reproduction_workspace_changed"
	ReproductionWorkspaceLarge   = "reproduction_workspace_too_large"
	ReproductionTimeout          = "reproduction_timeout"
	ReproductionLanguage         = domain.ReasonReproductionLanguage
	ReproductionFramework        = "reproduction_framework_unavailable"
	ReproductionDependencies     = "reproduction_dependencies_unavailable"
	ReproductionTool             = "reproduction_tool_unavailable"
	ReproductionPathTaken        = "reproduction_test_path_taken"
	ReproductionPathUnsafe       = "reproduction_test_path_unsafe"
	ReproductionRequestInvalid   = "reproduction_request_invalid"
)

// Reach states of the cited lines.
const (
	ReachConfirmed   = "confirmed"
	ReachMissing     = "missing"
	ReachUnavailable = "unavailable"
	// reachAbsent: a readable coverage record without the cited file (the
	// run never loaded it). The baseline reads it as no lines; run 1 as
	// unavailable.
	reachAbsent = "absent"
)

// States of the named test in one run, read from the runner's report.
const (
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestSkipped = "skipped"
	// TestNotCompiled: the build or the collection of the test file failed.
	TestNotCompiled = "not_compiled"
	// TestNotBuildable: the build failed outside the test file.
	TestNotBuildable = "not_buildable"
	// TestNotRun: the named test did not run, or other tests ran too.
	TestNotRun = "not_run"
	// TestExitNonZero: the report says passed but the runner exited non-zero.
	TestExitNonZero = "exit_nonzero"
)

// The fixed test names and the limits of a request.
const (
	ReproductionTestName     = "codeye reproduction"
	reproductionBaselineName = "codeye reproduction baseline"
	goReproductionName       = "TestCodeyeReproduction"
	goBaselineName           = "TestCodeyeReproductionBaseline"
	pyReproductionName       = "test_codeye_reproduction"
	pyReproductionClass      = "CodeyeReproductionTest"
	maxReproductionBody      = 16 << 10
	maxReproductionLines     = 80
	maxImports               = 32
	maxImportBytes           = 200
	maxHashedFiles           = 512
	maxHashedBytes           = 64 << 20
	maxStateEntries          = 200_000
	maxCoverageFiles         = 64
	maxCoverageBytes         = 32 << 20
	reproductionScratch      = "reproduce"
)

// passedOnZero keeps a passing report only for a runner that exited 0.
func passedOnZero(state string, res executor.Result) string {
	if state == TestPassed && !pack.ExitedZero(&res) {
		return TestExitNonZero
	}
	return state
}

// runScratch is the directory of one execution's outputs and writable
// state (its HOME and TMPDIR are made inside it): run n, 0 being the
// baseline, or the preparation for n < 0. It is emptied before each
// execution, so nothing passes from one execution to the next through it.
func runScratch(scratch string, n int) string {
	if n < 0 {
		return filepath.Join(scratch, "prepare")
	}
	return filepath.Join(scratch, "run-"+strconv.Itoa(n))
}

// writeExecution records one execution (a variable for the record-failure
// test).
var writeExecution = analysis.WriteExecution

// reproductionTimeout bounds each run of the test (a variable for the
// timeout test).
var reproductionTimeout = 3 * time.Minute

// ReproductionRequest is one candidate's test as the platform runs it.
type ReproductionRequest struct {
	// Key names the run's scratch directory (the task key).
	Key string
	// CitedPath is the snapshot path of the cited file and CitedStart..
	// CitedEnd the cited lines (at most 80) whose execution is the reach.
	CitedPath            string
	CitedStart, CitedEnd int
	// Symbol is the cited declaration's identifier the test must name;
	// empty skips that check.
	Symbol string
	// Imports are the test's import lines (Go import specs) and Body the
	// statements of the test function; the platform owns the rest.
	Imports []string
	Body    string
}

// ReproductionCheck is one static check of the assembled test.
type ReproductionCheck struct {
	Name   string
	Passed bool
}

// ReproductionRun is one run of the test: its execution name and the named
// test's state in the runner's report.
type ReproductionRun struct {
	Execution string
	Test      string
}

// ReproductionReach is what coverage says about the cited lines.
type ReproductionReach struct {
	State      string
	Path       string
	Start, End int
	Executed   []int
}

// Reproduction is the platform's account of one reproduction run.
type Reproduction struct {
	Status   domain.TaskStatus
	Outcome  string
	Language string
	Runner   string
	// TestPath is the work-copy path of the test file and TestName the
	// test's name; Test is the assembled file and TestSHA256 its digest.
	TestPath, TestName string
	Test               []byte
	TestSHA256         string
	Checks             []ReproductionCheck
	Runs               []ReproductionRun
	Reach              ReproductionReach
	Executions         []analysis.Execution
	Limitations        []string
}

// Names of the static checks (A167).
const (
	CheckShape          = "shape"
	CheckReachUntouched = "reach_untouched"
	CheckAssertion      = "assertion"
	CheckCitedReference = "cited_reference"
	CheckCitedNotMocked = "cited_not_mocked"
)

// Reproducer runs reproduction tests with the node's test tools.
type Reproducer struct{ h *Handler }

// NewReproducer is a Reproducer with the same tools as the existing test
// tasks (agent.tests and the analyzer toolchains).
func NewReproducer(tools Config) *Reproducer { return &Reproducer{h: New(nil, tools)} }

// reproductionTarget is where and how one language runs the test.
type reproductionTarget struct {
	language, runner string
	// moduleDir is the snapshot directory the runner starts in and testPath
	// the snapshot path of the test file.
	moduleDir, testPath, testName string
	// spec is the command without per-run arguments; args builds them.
	spec executor.Spec
	args func(run int) []string
	env  func(run int) map[string]string
	// assembled file and its checks.
	file   []byte
	checks []ReproductionCheck
	// baselinePath and baseline are a second platform test with an empty
	// body, in the same package or with the same imports, run as run 0
	// with the same flags: what it covers ran without the model's body
	// (package initialisation, imports, TestMain) and is not reach.
	baselinePath string
	baseline     []byte
	// prepare runs tool commands before the first run (the Go module path,
	// the Python file's shape); a failed shape check is ReproductionTestRejected.
	prepare func(run func(name string, args []string, timeout time.Duration) (executor.Result, bool)) (string, bool)
	// classify and reach read one run's results (run 0 is the baseline).
	classify func(run int, res executor.Result) string
	reach    func(run int) ReproductionReach
	// unsupported is a reason found while locating the target.
	unsupported string
}

// Run assembles, checks and runs one reproduction test in the attempt work
// copy and decides the outcome from the runner's structured report, the
// coverage of the cited lines, a second run and the cited directory's
// hashes. It needs the repository-code grant and never runs for a pull
// request head in a fork.
func (r *Reproducer) Run(ctx context.Context, job analysis.Job, req ReproductionRequest, runner executor.Runner) Reproduction {
	out := Reproduction{Reach: ReproductionReach{State: ReachUnavailable, Path: req.CitedPath, Start: req.CitedStart, End: req.CitedEnd}}
	end := func(status domain.TaskStatus, outcome string) Reproduction {
		out.Status, out.Outcome = status, outcome
		return out
	}
	if ctx.Err() != nil {
		return end(domain.TaskCancelled, pack.ReasonCancelled)
	}
	if job.PullRequest != nil && job.PullRequest.HeadFork {
		return end(domain.TaskUnsupported, pack.ReasonRepositoryCodeFromFork)
	}
	if !job.AllowRepositoryCode {
		return end(domain.TaskUnsupported, pack.RepositoryCodeReason(job))
	}
	files := govet.IncludedFiles(job.Snapshot.Manifest)
	cited, ok := files[req.CitedPath]
	if !ok || !analysis.ValidTaskKey(req.Key) || req.CitedStart < 1 || req.CitedEnd < req.CitedStart || req.CitedEnd-req.CitedStart >= maxReproductionLines ||
		!filepath.IsAbs(job.Scratch) || !filepath.IsAbs(job.Snapshot.WorkspaceDir) {
		return end(domain.TaskFailed, ReproductionRequestInvalid)
	}
	scratch := filepath.Join(job.Scratch, reproductionScratch, req.Key)
	if err := os.MkdirAll(filepath.Dir(scratch), 0o700); err != nil {
		return end(domain.TaskFailed, "scratch_unavailable")
	}
	if err := os.Mkdir(scratch, 0o700); err != nil {
		return end(domain.TaskFailed, "scratch_unavailable")
	}
	t := r.target(job, req, files, scratch)
	out.Language, out.Runner, out.TestPath, out.TestName, out.Checks = t.language, t.runner, t.testPath, t.testName, t.checks
	if t.unsupported != "" {
		return end(domain.TaskUnsupported, t.unsupported)
	}
	if len(t.file) > 0 {
		out.Test = t.file
		sum := sha256.Sum256(t.file)
		out.TestSHA256 = hex.EncodeToString(sum[:])
	}
	for _, c := range t.checks {
		if !c.Passed {
			if c.Name == CheckShape && t.language == "go" && len(t.file) == 0 {
				return end(domain.TaskFailed, ReproductionNotCompiled)
			}
			return end(domain.TaskFailed, ReproductionTestRejected)
		}
	}
	workspace := job.Snapshot.WorkspaceDir
	platform := []string{t.testPath}
	if t.baselinePath != "" {
		platform = append(platform, t.baselinePath)
	}
	for _, p := range platform {
		if _, taken := files[p]; taken {
			return end(domain.TaskUnsupported, ReproductionPathTaken)
		}
		if _, err := os.Lstat(filepath.Join(workspace, filepath.FromSlash(p))); !errors.Is(err, os.ErrNotExist) {
			return end(domain.TaskUnsupported, ReproductionPathTaken)
		}
	}
	watched, complete := watchedFiles(job.Snapshot.Manifest, path.Dir(req.CitedPath), cited)
	if !complete {
		return end(domain.TaskUnsupported, ReproductionWorkspaceLarge)
	}
	if !unchanged(workspace, watched) {
		return end(domain.TaskFailed, ReproductionWorkspaceChanged)
	}
	before, ok, _ := workCopyState(workspace, job.Snapshot.Manifest, platform, nil)
	if !ok {
		return end(domain.TaskUnsupported, ReproductionWorkspaceLarge)
	}
	// written holds the size and digest of each platform test file as the
	// platform wrote it.
	written := map[string]string{}
	// intact compares the work copy with its state before the first run:
	// every manifest file's identity and change time, every manifest
	// directory's names, the cited directory's contents, and the platform's
	// own test files, so run 2 runs the text run 1 ran.
	intact := func() bool {
		_, ok, same := workCopyState(workspace, job.Snapshot.Manifest, platform, &before)
		if !ok || !same || !unchanged(workspace, watched) {
			return false
		}
		for p, sum := range written {
			if got, err := fileSHA256(filepath.Join(workspace, filepath.FromSlash(p))); err != nil || got != sum {
				return false
			}
		}
		return true
	}
	dir := filepath.Join(workspace, filepath.FromSlash(t.moduleDir))
	base := t.spec
	base.WorkspaceRoot, base.Dir = workspace, dir
	base.ProtectedRoots = []string{job.Snapshot.SnapshotDir}
	base.Timeout, base.StdoutLimit, base.StderrLimit = reproductionTimeout, 8<<20, 2<<20
	base.Redact = append(base.Redact, govet.RedactForms([]string{workspace, job.Snapshot.SnapshotDir, job.Scratch, base.Executable, r.h.tools.GoModCache, r.h.tools.DependencyCacheRoot})...)
	launched := false
	// stop ends the run when an execution was cancelled, timed out, could
	// not be cleaned up, did not start or was not recorded.
	stop := func(res executor.Result, recorded bool) (Reproduction, bool) {
		status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&res}, ctx.Err() != nil)
		if reason != "" {
			if status == domain.TaskTimedOut {
				reason = ReproductionTimeout
			}
			return end(status, reason), true
		}
		if !recorded {
			return end(domain.TaskFailed, analysis.ReasonHandlerError), true
		}
		if !pack.StreamsComplete(&res) {
			return end(domain.TaskFailed, "output_truncated"), true
		}
		return Reproduction{}, false
	}
	// ended is set by execute when an execution ends the reproduction.
	var ended *Reproduction
	// execute runs one command in its own run directory, records it and
	// judges its cleanup, cancellation, time limit and record at once, so
	// no step can look at a result that did not end cleanly. ok is false
	// when it ended the reproduction (ended is set).
	execute := func(n int, name string, spec executor.Spec) (executor.Result, bool) {
		spec.TempParent = runScratch(scratch, n)
		res := runner.Run(ctx, spec)
		ex, err := writeExecution(scratch, name, res)
		if err == nil {
			out.Executions = append(out.Executions, ex)
		}
		if o, done := stop(res, err == nil); done {
			ended = &o
			return res, false
		}
		return res, true
	}
	// fresh empties run n's directory; no test process is alive then.
	fresh := func(n int) bool {
		d := runScratch(scratch, n)
		return os.RemoveAll(d) == nil && os.Mkdir(d, 0o700) == nil
	}
	if !fresh(-1) {
		return end(domain.TaskFailed, "scratch_unavailable")
	}
	probe, _, ok := r.h.isolate(base, filepath.Join(runScratch(scratch, -1), "isolation.started"))
	if !ok {
		return end(domain.TaskUnsupported, isolationUnavailable)
	}
	res, ok := execute(-1, "reproduce.isolation", probe)
	if !ok {
		return *ended
	}
	if !pack.ExitedZero(&res) {
		return end(domain.TaskUnsupported, isolationUnavailable)
	}
	contents := map[string][]byte{t.testPath: t.file}
	if t.baselinePath != "" {
		contents[t.baselinePath] = t.baseline
	}
	for _, rel := range platform {
		p := filepath.Join(workspace, filepath.FromSlash(rel))
		if err := writeNew(p, contents[rel]); err != nil {
			return end(domain.TaskFailed, "scratch_unavailable")
		}
		defer os.Remove(p)
		sum := sha256.Sum256(contents[rel])
		written[rel] = hex.EncodeToString(sum[:])
	}
	if t.prepare != nil {
		// The preparation runs tool commands, not repository code.
		reason, ok := t.prepare(func(name string, args []string, timeout time.Duration) (executor.Result, bool) {
			env := t.env(-1)
			if env == nil {
				o := end(domain.TaskFailed, "scratch_unavailable")
				ended = &o
				return executor.Result{}, false
			}
			spec := base
			spec.Args, spec.Env, spec.Timeout = args, env, timeout
			return execute(-1, name, spec)
		})
		if ended != nil {
			return *ended
		}
		if !ok {
			switch reason {
			case "":
				reason = analysis.ReasonHandlerError
			case ReproductionTestRejected:
				for i := range out.Checks {
					if out.Checks[i].Name == CheckShape {
						out.Checks[i].Passed = false
					}
				}
			}
			status := domain.TaskFailed
			if reason == "replace_outside_snapshot" {
				status = domain.TaskSkippedPolicy
			}
			return end(status, reason)
		}
	}
	// testRun runs run n (0 is the baseline) in an emptied run directory,
	// reads the named test's state and then its reach before anything else
	// runs; done ends the reproduction.
	testRun := func(n int, name string) (string, ReproductionReach, bool) {
		if !fresh(n) {
			o := end(domain.TaskFailed, "scratch_unavailable")
			ended = &o
			return "", ReproductionReach{}, true
		}
		args, env := t.args(n), t.env(n)
		if args == nil || env == nil {
			o := end(domain.TaskFailed, "scratch_unavailable")
			ended = &o
			return "", ReproductionReach{}, true
		}
		spec := base
		spec.Args, spec.Env = args, env
		marker := filepath.Join(runScratch(scratch, n), "started")
		_, command, _ := r.h.isolate(spec, marker)
		res, ok := execute(n, name, command)
		started := testLaunched(marker)
		if started && !launched {
			launched = true
			out.Limitations = append(out.Limitations, pack.LimRepositoryCodeExecuted)
		}
		if !ok {
			return "", ReproductionReach{}, true
		}
		if !started {
			o := end(domain.TaskUnsupported, isolationUnavailable)
			ended = &o
			return "", ReproductionReach{}, true
		}
		state := passedOnZero(t.classify(n, res), res)
		reach := t.reach(n)
		if !intact() {
			o := end(domain.TaskFailed, ReproductionWorkspaceChanged)
			ended = &o
			return state, reach, true
		}
		return state, reach, false
	}
	// The baseline runs first, before the model's test has run at all, so
	// nothing the test leaves behind can change what the baseline covers.
	var baseState string
	var baseReach ReproductionReach
	if t.baselinePath != "" {
		var done bool
		baseState, baseReach, done = testRun(0, "reproduce.baseline")
		if done {
			out.Status, out.Outcome = ended.Status, ended.Outcome
			return out
		}
	}
	for n := 1; n <= 2; n++ {
		name := "reproduce.run." + string(rune('0'+n))
		state, reach, done := testRun(n, name)
		if state != "" {
			out.Runs = append(out.Runs, ReproductionRun{Execution: name, Test: state})
		}
		if done {
			out.Status, out.Outcome = ended.Status, ended.Outcome
			return out
		}
		if state == TestExitNonZero {
			return end(domain.TaskFailed, ReproductionExitNonZero)
		}
		if n == 2 {
			if state != TestPassed {
				return end(domain.TaskFailed, ReproductionUnstable)
			}
			continue
		}
		switch state {
		case TestPassed:
		case TestFailed:
			return end(domain.TaskSucceeded, ReproductionNotObserved)
		case TestSkipped:
			return end(domain.TaskFailed, ReproductionSkipped)
		case TestNotCompiled:
			return end(domain.TaskFailed, ReproductionNotCompiled)
		case TestNotBuildable:
			return end(domain.TaskUnsupported, ReproductionNotBuildable)
		case ReproductionFramework, ReproductionDependencies:
			return end(domain.TaskUnsupported, state)
		default:
			return end(domain.TaskFailed, ReproductionNotRun)
		}
		if reach.State == reachAbsent {
			reach = ReproductionReach{State: ReachUnavailable}
		}
		if t.baselinePath != "" && reach.State == ReachConfirmed {
			reach = withoutBaseline(reach, baseState, baseReach)
		}
		out.Reach = reach
		out.Reach.Path, out.Reach.Start, out.Reach.End = req.CitedPath, req.CitedStart, req.CitedEnd
		switch out.Reach.State {
		case ReachConfirmed:
		case ReachMissing:
			out.Reach.Executed = nil
			return end(domain.TaskFailed, ReproductionReachMissing)
		default:
			out.Reach.State, out.Reach.Executed = ReachUnavailable, nil
			return end(domain.TaskFailed, ReproductionReachUnavailable)
		}
	}
	return end(domain.TaskSucceeded, Reproduced)
}

// withoutBaseline removes from reach the cited lines the baseline run also
// executed. A baseline that did not pass or has no readable record leaves
// the reach unavailable; one that never loaded the cited file executed
// none of its lines.
func withoutBaseline(reach ReproductionReach, state string, baseline ReproductionReach) ReproductionReach {
	if state != TestPassed || baseline.State == ReachUnavailable || baseline.State == "" {
		return ReproductionReach{State: ReachUnavailable}
	}
	var lines []int
	for _, l := range reach.Executed {
		if !slices.Contains(baseline.Executed, l) {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ReproductionReach{State: ReachMissing}
	}
	return ReproductionReach{State: ReachConfirmed, Executed: lines}
}

// writeNew creates the test file; an existing file is never overwritten.
func writeNew(p string, body []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// watchedFiles are the manifest files of the cited file's directory, the
// cited file first: a test that rewrote the code it runs could make any
// behaviour appear. complete is false when a file of the directory has no
// manifest hash or the directory is past the hashing bounds, so the check
// never compares a partial list.
func watchedFiles(m source.Manifest, dir string, cited source.Entry) (list []source.Entry, complete bool) {
	list = []source.Entry{cited}
	if cited.Size == nil || cited.SHA256 == "" {
		return nil, false
	}
	total := *cited.Size
	for _, e := range m.Entries {
		if e.Kind != "file" || e.ExcludedReason != "" || e.Path == cited.Path || path.Dir(e.Path) != dir {
			continue
		}
		if e.SHA256 == "" || e.Size == nil || len(list) >= maxHashedFiles || total+*e.Size > maxHashedBytes {
			return nil, false
		}
		total += *e.Size
		list = append(list, e)
	}
	return list, true
}

// workState is what the work copy looks like to the reproduction: the
// identity, size, mode and modification and change times of every
// manifest file and the names in every directory that holds one. A write,
// a replacement, a new name or a removal changes it, whatever the test sets
// the modification time to.
type workState struct {
	files map[string]fileStamp
	dirs  map[string][]string
}

// workCopyState reads the state of every included manifest file and of the
// directories that hold them, through a root at the work copy, leaving out
// the platform's own test files (checked by digest instead). A directory
// that is no longer a directory (a link, a FIFO) reads as changed. With
// want it compares as it goes and stops at the first difference (same
// false). Past maxStateEntries files or names it is not read (ok false).
func workCopyState(workspace string, m source.Manifest, platform []string, want *workState) (st workState, ok, same bool) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return workState{}, false, false
	}
	defer root.Close()
	st = workState{files: map[string]fileStamp{}, dirs: map[string][]string{}}
	var dirs []string
	for _, e := range m.Entries {
		if e.Kind != "file" || e.ExcludedReason != "" {
			continue
		}
		if len(st.files) >= maxStateEntries {
			return workState{}, false, false
		}
		stamp := stampOf(root, filepath.FromSlash(e.Path))
		if want != nil && want.files[e.Path] != stamp {
			return st, true, false
		}
		st.files[e.Path] = stamp
		for d := path.Dir(e.Path); ; d = path.Dir(d) {
			if _, seen := st.dirs[d]; seen {
				break
			}
			st.dirs[d] = nil
			dirs = append(dirs, d)
			if d == "." || d == "/" {
				break
			}
		}
	}
	if want != nil && len(want.files) != len(st.files) {
		return st, true, false
	}
	names := 0
	for _, d := range dirs {
		list, readable := dirList(root, d)
		if !readable {
			list = []string{"\x00not a directory"}
		}
		list = slices.DeleteFunc(list, func(n string) bool { return slices.Contains(platform, path.Join(d, n)) })
		if names += len(list); names > maxStateEntries {
			return workState{}, false, false
		}
		if want != nil && !slices.Equal(want.dirs[d], list) {
			return st, true, false
		}
		st.dirs[d] = list
	}
	return st, true, want == nil || len(want.dirs) == len(st.dirs)
}

// dirList is the sorted names of one directory of the root; a path that is
// not a directory itself (Lstat) is not read.
func dirList(root *os.Root, d string) ([]string, bool) {
	fi, err := root.Lstat(filepath.FromSlash(d))
	if err != nil || !fi.IsDir() {
		return nil, false
	}
	f, err := root.Open(filepath.FromSlash(d))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	list, err := f.Readdirnames(maxStateEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false
	}
	slices.Sort(list)
	return list, true
}

// readProduced reads one report or coverage file the test process wrote,
// through a root at the scratch directory: a regular file (not a link) of
// at most maxResultFile bytes. Anything else reads as missing.
func readProduced(scratch, name string) ([]byte, bool) {
	root, err := os.OpenRoot(scratch)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	return readTestReport(root, name)
}

// readProducedDir reads the .json files of one coverage directory under
// the scratch directory: a real directory of at most maxCoverageFiles
// entries whose files are regular, each within maxResultFile and together
// within maxCoverageBytes.
func readProducedDir(scratch, name string) ([][]byte, bool) {
	root, err := os.OpenRoot(scratch)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	if fi, err := root.Lstat(name); err != nil || !fi.IsDir() {
		return nil, false
	}
	d, err := root.Open(name)
	if err != nil {
		return nil, false
	}
	defer d.Close()
	entries, err := d.ReadDir(maxCoverageFiles + 1)
	if (err != nil && !errors.Is(err, io.EOF)) || len(entries) > maxCoverageFiles {
		return nil, false
	}
	var out [][]byte
	total := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, ok := readTestReport(root, filepath.Join(name, e.Name()))
		total += len(b)
		if !ok || total > maxCoverageBytes {
			return nil, false
		}
		out = append(out, b)
	}
	return out, true
}

// unchanged reports whether every watched file of the work copy still has
// its manifest content.
func unchanged(workspace string, list []source.Entry) bool {
	for _, e := range list {
		sum, err := fileSHA256(filepath.Join(workspace, filepath.FromSlash(e.Path)))
		if err != nil || sum != e.SHA256 {
			return false
		}
	}
	return true
}

func fileSHA256(p string) (string, error) {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxHashedBytes+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// target locates the language, runner, module and test path of req and
// assembles the test.
func (r *Reproducer) target(job analysis.Job, req ReproductionRequest, files map[string]source.Entry, scratch string) reproductionTarget {
	switch reproductionLanguage(req.CitedPath) {
	case "go":
		return r.goTarget(job, req, files, scratch)
	case "python":
		return r.pythonTarget(job, req, files, scratch)
	case "javascript":
		return r.javascriptTarget(job, req, scratch)
	}
	return reproductionTarget{unsupported: ReproductionLanguage}
}

// reproductionLanguage is the reproduction runner family of a cited file,
// or "" when none runs it.
func reproductionLanguage(cited string) string {
	switch strings.ToLower(path.Ext(cited)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".cts", ".tsx":
		return "javascript"
	}
	return ""
}

// ReproducibleLanguage reports whether a reproduction runner exists for
// the cited file's language. Whether the node has the runner's tools is
// decided when the test runs.
func ReproducibleLanguage(cited string) bool { return reproductionLanguage(cited) != "" }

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
// one named test, twice, that executed a cited line, with the cited
// directory unchanged, is reproduced. Every other result keeps the
// candidate's verdict and names why.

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
	ReproductionReachMissing     = "reproduction_reach_missing"
	ReproductionReachUnavailable = "reproduction_reach_unavailable"
	ReproductionUnstable         = "reproduction_unstable"
	ReproductionWorkspaceChanged = "reproduction_workspace_changed"
	ReproductionWorkspaceLarge   = "reproduction_workspace_too_large"
	ReproductionTimeout          = "reproduction_timeout"
	ReproductionLanguage         = "reproduction_language_unsupported"
	ReproductionFramework        = "reproduction_framework_unavailable"
	ReproductionDependencies     = "reproduction_dependencies_unavailable"
	ReproductionTool             = "reproduction_tool_unavailable"
	ReproductionPathTaken        = "reproduction_test_path_taken"
	ReproductionRequestInvalid   = "reproduction_request_invalid"
)

// Reach states of the cited lines.
const (
	ReachConfirmed   = "confirmed"
	ReachMissing     = "missing"
	ReachUnavailable = "unavailable"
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
)

// The fixed test names and the limits of a request.
const (
	ReproductionTestName = "codeye reproduction"
	goReproductionName   = "TestCodeyeReproduction"
	pyReproductionName   = "test_codeye_reproduction"
	pyReproductionClass  = "CodeyeReproductionTest"
	maxReproductionBody  = 16 << 10
	maxReproductionLines = 80
	maxImports           = 32
	maxImportBytes       = 200
	maxHashedFiles       = 512
	maxHashedBytes       = 64 << 20
	maxCoverageFiles     = 64
	maxCoverageBytes     = 32 << 20
	reproductionScratch  = "reproduce"
)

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
	// prepare runs before the first run (the Go module path).
	prepare func(run func(name string, args []string, timeout time.Duration) (executor.Result, bool)) (string, bool)
	// classify and reach read one run's results.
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
	testFile := filepath.Join(workspace, filepath.FromSlash(t.testPath))
	if _, taken := files[t.testPath]; taken {
		return end(domain.TaskUnsupported, ReproductionPathTaken)
	}
	if _, err := os.Lstat(testFile); !errors.Is(err, os.ErrNotExist) {
		return end(domain.TaskUnsupported, ReproductionPathTaken)
	}
	citedDir := filepath.Join(workspace, filepath.FromSlash(path.Dir(req.CitedPath)))
	watched, complete := watchedFiles(job.Snapshot.Manifest, path.Dir(req.CitedPath), cited)
	if !complete {
		return end(domain.TaskUnsupported, ReproductionWorkspaceLarge)
	}
	if !unchanged(workspace, watched) {
		return end(domain.TaskFailed, ReproductionWorkspaceChanged)
	}
	listing, ok := dirNames(citedDir)
	if !ok {
		return end(domain.TaskUnsupported, ReproductionWorkspaceLarge)
	}
	dir := filepath.Join(workspace, filepath.FromSlash(t.moduleDir))
	base := t.spec
	base.WorkspaceRoot, base.Dir, base.TempParent = workspace, dir, scratch
	base.ProtectedRoots = []string{job.Snapshot.SnapshotDir}
	base.Timeout, base.StdoutLimit, base.StderrLimit = reproductionTimeout, 8<<20, 2<<20
	base.Redact = append(base.Redact, govet.RedactForms([]string{workspace, job.Snapshot.SnapshotDir, job.Scratch, base.Executable, r.h.tools.GoModCache, r.h.tools.DependencyCacheRoot})...)
	launched := false
	run := func(name string, spec executor.Spec) (executor.Result, bool) {
		res := runner.Run(ctx, spec)
		ex, err := analysis.WriteExecution(scratch, name, res)
		if err != nil {
			return res, false
		}
		out.Executions = append(out.Executions, ex)
		return res, true
	}
	// stop ends the run when an execution was cancelled, timed out, could
	// not be cleaned up or did not start.
	stop := func(res executor.Result) (Reproduction, bool) {
		status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&res}, ctx.Err() != nil)
		if reason == "" {
			if !pack.StreamsComplete(&res) {
				return end(domain.TaskFailed, "output_truncated"), true
			}
			return Reproduction{}, false
		}
		if status == domain.TaskTimedOut {
			reason = ReproductionTimeout
		}
		return end(status, reason), true
	}
	probe, _, ok := r.h.isolate(base, filepath.Join(scratch, "isolation.started"))
	if !ok {
		return end(domain.TaskUnsupported, isolationUnavailable)
	}
	res, recorded := run("reproduce.isolation", probe)
	if !recorded {
		return end(domain.TaskFailed, analysis.ReasonHandlerError)
	}
	if o, done := stop(res); done {
		return o
	}
	if !pack.ExitedZero(&res) {
		return end(domain.TaskUnsupported, isolationUnavailable)
	}
	if err := writeNew(testFile, t.file); err != nil {
		return end(domain.TaskFailed, "scratch_unavailable")
	}
	defer os.Remove(testFile)
	isolatedRun := func(name string, args []string, env map[string]string) (executor.Result, bool, bool) {
		spec := base
		spec.Args, spec.Env = args, env
		marker := filepath.Join(scratch, name+".started")
		_, command, _ := r.h.isolate(spec, marker)
		res, recorded := run(name, command)
		if testLaunched(marker) && !launched {
			launched = true
			out.Limitations = append(out.Limitations, pack.LimRepositoryCodeExecuted)
		}
		return res, recorded, testLaunched(marker)
	}
	if t.prepare != nil {
		// The preparation runs a tool command, not repository code.
		reason, ok := t.prepare(func(name string, args []string, timeout time.Duration) (executor.Result, bool) {
			spec := base
			spec.Args, spec.Env, spec.Timeout = args, t.env(0), timeout
			return run(name, spec)
		})
		if !ok {
			if o, done := stop(lastResult(out.Executions)); done {
				return o
			}
			if reason == "" {
				reason = analysis.ReasonHandlerError
			}
			status := domain.TaskFailed
			if reason == "replace_outside_snapshot" {
				status = domain.TaskSkippedPolicy
			}
			return end(status, reason)
		}
	}
	for n := 1; n <= 2; n++ {
		name := "reproduce.run." + string(rune('0'+n))
		res, recorded, started := isolatedRun(name, t.args(n), t.env(n))
		if !recorded {
			return end(domain.TaskFailed, analysis.ReasonHandlerError)
		}
		if o, done := stop(res); done {
			return o
		}
		if !started {
			return end(domain.TaskUnsupported, isolationUnavailable)
		}
		state := t.classify(n, res)
		out.Runs = append(out.Runs, ReproductionRun{Execution: name, Test: state})
		if n == 1 {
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
			out.Reach = t.reach(n)
			out.Reach.Path, out.Reach.Start, out.Reach.End = req.CitedPath, req.CitedStart, req.CitedEnd
			switch out.Reach.State {
			case ReachConfirmed:
			case ReachMissing:
				return end(domain.TaskFailed, ReproductionReachMissing)
			default:
				out.Reach.State, out.Reach.Executed = ReachUnavailable, nil
				return end(domain.TaskFailed, ReproductionReachUnavailable)
			}
		} else if state != TestPassed {
			return end(domain.TaskFailed, ReproductionUnstable)
		}
	}
	after, ok := dirNames(citedDir)
	if filepath.Dir(testFile) == citedDir {
		after = slices.DeleteFunc(after, func(n string) bool { return n == filepath.Base(testFile) })
	}
	if !unchanged(workspace, watched) || !ok || !slices.Equal(listing, after) {
		return end(domain.TaskFailed, ReproductionWorkspaceChanged)
	}
	return end(domain.TaskSucceeded, Reproduced)
}

func lastResult(list []analysis.Execution) executor.Result {
	if len(list) == 0 {
		return executor.Result{}
	}
	return list[len(list)-1].Result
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

// dirNames lists the names in the cited file's directory (the test file is
// removed before the second listing), so a file the test added is seen.
func dirNames(dir string) ([]string, bool) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	names, err := f.Readdirnames(maxHashedFiles * 4)
	if (err != nil && !errors.Is(err, io.EOF)) || len(names) >= maxHashedFiles*4 {
		return nil, false
	}
	slices.Sort(names)
	return names, true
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
	switch ext := strings.ToLower(path.Ext(req.CitedPath)); ext {
	case ".go":
		return r.goTarget(job, req, files, scratch)
	case ".py":
		return r.pythonTarget(job, req, files, scratch)
	case ".js", ".mjs", ".cjs", ".jsx", ".ts", ".mts", ".cts", ".tsx":
		return r.javascriptTarget(job, req, scratch)
	}
	return reproductionTarget{unsupported: ReproductionLanguage}
}

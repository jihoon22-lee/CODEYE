// Package testexec runs existing repository tests on the attempt workspace.
package testexec

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nativepath"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

const (
	Capability              = "analysis:stages"
	runName                 = "test.run"
	isolationName           = "test.isolation"
	accountName             = "test.isolation-account"
	commandTimeout          = 10 * time.Minute
	toolUnavailable         = "test_tool_unavailable"
	dependenciesUnavailable = "test_dependencies_unavailable"
	isolationUnavailable    = "test_isolation_unavailable"
	driveUnavailable        = "test_drive_isolation_unavailable"
	// LimRunAsNamespaceRoot: the tests ran as root (uid 0) of their user
	// namespace because the node could not map the platform account there.
	LimRunAsNamespaceRoot = "test_ran_as_namespace_root"
)

type Config struct {
	// TempRoot is a short directory the worker owns for the per-run home and
	// temp of test commands (see tempParent); empty: the task scratch.
	TempRoot                                                                string
	Pnpm, Yarn, AccountHome                                                 string
	Go, GoModCache, Node, Npm, Python, Cargo, ToolPath, DependencyCacheRoot string
	CMake, CTest, Java, Maven, Gradle, MavenRepository, GradleHome, Nextest string
	GoTestRun                                                               string
	GoRace                                                                  bool
}

type Handler struct {
	base     analysis.Handler
	tools    Config
	goTool   *govet.Handler
	rustTool *rustpack.Analyzer
}

func New(base analysis.Handler, tools Config) *Handler {
	g, _ := govet.New(govet.Config{GoExecutable: tools.Go, GoModCache: tools.GoModCache, DependencyCacheRoot: tools.DependencyCacheRoot})
	r, _ := rustpack.New(rustpack.KindCheck, rustpack.Config{Cargo: tools.Cargo, ToolPath: tools.ToolPath, DependencyCacheRoot: tools.DependencyCacheRoot})
	tools.Node, tools.Npm = regularPath(tools.Node, true), regularPath(tools.Npm, false)
	tools.Pnpm, tools.Yarn = regularPath(tools.Pnpm, false), regularPath(tools.Yarn, false)
	// Python discovers its virtual environment from the invoked interpreter path.
	if regularPath(tools.Python, true) == "" {
		tools.Python = ""
	}
	return &Handler{base: base, tools: tools, goTool: g, rustTool: r}
}

// Unwrap is the analysis the tests run after: through it the node finds the
// secrets analyzer for a pull request's merge base (analysis.TreeScannerOf)
// and the modules the repository settings leave out (analysis.ExcludedModulesOf).
func (h *Handler) Unwrap() analysis.Handler { return h.base }

func (h *Handler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "with-tests", Version: "1", Capability: Capability}
}

func (h *Handler) Plan(ctx context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	base, err := h.base.Plan(ctx, job)
	if err != nil {
		return nil, err
	}
	p, err := selectedPlans(job, h.tools.GoTestRun == "")
	if err != nil {
		return nil, err
	}
	for _, t := range p {
		base = append(base, t.spec)
	}
	return base, nil
}

func testKind(key string) string {
	kind, _, _ := strings.Cut(strings.TrimPrefix(key, "test."), ".")
	return kind
}

func (h *Handler) Run(ctx context.Context, job analysis.Job, spec analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	if !strings.HasPrefix(spec.Key, "test.") {
		return h.base.Run(ctx, job, spec, runner)
	}
	if ctx.Err() != nil {
		return analysis.TaskResult{Status: domain.TaskCancelled, Reason: pack.ReasonCancelled}
	}
	if spec.Key == noEntries {
		return unsupported("test_entries_unavailable")
	}
	// A scope summary runs no project code and keeps its planning reason when execution is disabled.
	if _, reason := analysis.ModuleOmission(spec.Key); !job.AllowRepositoryCode && reason == "" {
		return unsupported(pack.RepositoryCodeReason(job))
	}
	var list []testPlan
	var err error
	switch testKind(spec.Key) {
	case "go":
		list, err = goPlans(job, govet.IncludedFiles(job.Snapshot.Manifest), h.tools.GoTestRun == "")
	case "python", pythonRootSuite:
		list, err = pythonPlans(job, govet.IncludedFiles(job.Snapshot.Manifest))
	default:
		list, err = selectedPlans(job, h.tools.GoTestRun == "")
	}
	if err != nil {
		return pack.Failed(analysis.ReasonHandlerError)
	}
	for _, p := range list {
		if p.spec.Key == spec.Key {
			if len(p.omittedModules) > 0 {
				return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: analysis.ReasonTestModuleLimit, OmittedModules: p.omittedModules}
			}
			if p.runner == "pytest" {
				p.workspacePytest = h.pytestWorkspace(job, list, p.dir)
			}
			return h.run(ctx, job, p, runner)
		}
	}
	return pack.Failed(pack.ReasonUnknownTask)
}

func unsupported(reason string) analysis.TaskResult {
	return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: reason}
}

func (h *Handler) run(ctx context.Context, job analysis.Job, p testPlan, runner executor.Runner) analysis.TaskResult {
	key := testKind(p.spec.Key)
	if p.unsupportedScope {
		switch key {
		case pythonRootSuite:
			return unsupported("test_argument_limit")
		case "python":
			// Too many roots leaves the module without a selection.
			// An overlapping root has its own plan, independent of siblings.
			if len(p.args) == 0 {
				return unsupported("test_discovery_limit")
			}
			return unsupported("test_discovery_overlap")
		}
		return unsupported("test_scope_unsupported")
	}
	scratch := filepath.Join(job.Scratch, "tests", p.spec.Key)
	if err := os.MkdirAll(filepath.Dir(scratch), 0o700); err != nil {
		return pack.Failed("scratch_unavailable")
	}
	if err := os.Mkdir(scratch, 0o700); err != nil {
		return pack.Failed("scratch_unavailable")
	}
	workspace := job.Snapshot.WorkspaceDir
	dir := filepath.Join(workspace, filepath.FromSlash(p.dir))
	var before []preparation
	var spec executor.Spec
	var reason, toolchainNote string
	if key == "cmake" {
		spec, before, reason = h.cmakeCommand(scratch, dir)
	} else if w := p.workspacePytest; w != nil {
		dir = workspace
		venv, err := os.MkdirTemp(dir, ".codeye-venv-*")
		if err != nil {
			return pack.Failed("scratch_unavailable")
		}
		defer os.RemoveAll(venv)
		spec, before = h.workspacePytestCommand(w, scratch, venv)
	} else {
		goTool := h.goTool
		if key == "go" && goTool != nil {
			// A module that asks for a newer Go than the node's is tested
			// with the toolchain the node's module cache holds for it.
			goTool = goTool.ForSnapshotModule(ctx, runner, job.Snapshot.SnapshotDir, govet.IncludedFiles(job.Snapshot.Manifest), p.dir, scratch)
			if probe := goTool.ToolchainUncertain(); probe != nil {
				return govet.UncertainToolchainTask(filepath.Join(scratch, "exec"), probe)
			}
			toolchainNote = goTool.ToolchainLimitation()
		}
		if (key == "rust" || key == "rust-nextest") && h.rustTool != nil {
			home, note, remove, err := h.rustTool.PrepareModule(job, p.spec.Key, "test."+key, p.dir)
			if err != nil {
				return pack.Failed(rustpack.ReasonWorkspaceDrift)
			}
			if remove != nil {
				defer remove()
			}
			p.cargoHome, toolchainNote = home, note
		}
		spec, reason = h.commandWith(goTool, job, p, key, scratch, dir)
	}
	if reason == "scratch_unavailable" {
		return pack.Failed(reason)
	}
	if reason != "" {
		return unsupported(reason)
	}
	fullSpec := func(spec executor.Spec) executor.Spec {
		spec.WorkspaceRoot, spec.Dir, spec.TempParent = workspace, dir, h.tempParent(scratch)
		if spec.TempParent != scratch {
			spec.TempPrefix = shortTempPrefix
		}
		spec.ProtectedRoots = []string{job.Snapshot.SnapshotDir}
		if spec.Timeout == 0 {
			spec.Timeout = commandTimeout
		}
		spec.StdoutLimit, spec.StderrLimit = 8<<20, 2<<20
		withAccount(spec.Env)
		spec.Redact = append(spec.Redact, govet.RedactForms([]string{workspace, job.Snapshot.SnapshotDir, job.Scratch, h.tools.TempRoot, spec.Executable, h.tools.GoModCache, h.tools.DependencyCacheRoot})...)
		return spec
	}
	spec = fullSpec(spec)
	var executions []analysis.Execution
	run := func(name string, spec executor.Spec) (executor.Result, error) {
		res := runner.Run(ctx, spec)
		out, err := analysis.WriteExecution(scratch, name, res)
		if err == nil {
			executions = append(executions, out)
		}
		return res, err
	}
	startedPath := filepath.Join(scratch, "started")
	box, ok := h.sandbox()
	if !ok {
		return unsupported(isolationUnavailable)
	}
	if !box.supports(spec) {
		return unsupported(driveUnavailable)
	}
	for _, step := range before {
		if !box.supports(step.spec) {
			return unsupported(driveUnavailable)
		}
	}
	isolation, err := run(isolationName, box.loopbackProbe(spec))
	if err != nil {
		return pack.Failed(analysis.ReasonHandlerError)
	}
	if status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&isolation}, ctx.Err() != nil); reason != "" {
		return analysis.TaskResult{Status: status, Reason: reason, Executions: executions}
	}
	if !pack.ExitedZero(&isolation) || !pack.StreamsComplete(&isolation) {
		return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: box.setupReason(&isolation), Executions: executions}
	}
	// Tests run as the platform account when the node can map it inside
	// the namespace; otherwise as the namespace root, which the result says.
	user := h.account()
	var limitations []string
	if toolchainNote != "" {
		limitations = append(limitations, toolchainNote)
	}
	accountCheck, err := run(accountName, box.accountProbe(spec, user))
	if err != nil {
		return pack.Failed(analysis.ReasonHandlerError)
	}
	if status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&accountCheck}, ctx.Err() != nil); reason != "" {
		return analysis.TaskResult{Status: status, Reason: reason, Executions: executions}
	}
	if !pack.ExitedZero(&accountCheck) || !pack.StreamsComplete(&accountCheck) {
		user = nil
		limitations = append(limitations, LimRunAsNamespaceRoot)
	}
	isolated := box.command(spec, startedPath, user)
	for _, step := range before {
		marker := filepath.Join(scratch, step.name+".started")
		res, err := run(step.name, box.command(fullSpec(step.spec), marker, user))
		out := analysis.TaskResult{Executions: executions, Limitations: limitations}
		launched := testLaunched(marker)
		if launched {
			out.Limitations = append(out.Limitations, pack.LimRepositoryCodeExecuted)
		}
		if err != nil {
			out.Status, out.Reason = domain.TaskFailed, analysis.ReasonHandlerError
			return out
		}
		if status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&res}, ctx.Err() != nil); reason != "" {
			out.Status, out.Reason = status, reason
			return out
		}
		if !launched {
			out.Status, out.Reason = domain.TaskUnsupported, box.setupReason(&res)
			return out
		}
		if !pack.ExitedZero(&res) || !pack.StreamsComplete(&res) {
			out.Status, out.Reason = domain.TaskFailed, "test_preparation_failed"
			return out
		}
	}
	var goModulePath string
	if key == "go" {
		probe := spec
		probe.Args, probe.Timeout = []string{"mod", "edit", "-json"}, 20*time.Second
		res, err := run("test.go-module", probe)
		if err != nil {
			return pack.Failed(analysis.ReasonHandlerError)
		}
		if status, reason, _ := pack.ExecutionOutcome([]*executor.Result{&res}, ctx.Err() != nil); reason != "" {
			return analysis.TaskResult{Status: status, Reason: reason, Executions: executions}
		}
		modulePath, replaces, parsed := govet.ParseModEdit(res.Stdout.Data)
		goModulePath = modulePath
		if !pack.ExitedZero(&res) || !pack.StreamsComplete(&res) || !parsed {
			return analysis.TaskResult{Status: domain.TaskFailed, Reason: "test_command_failed", Executions: executions}
		}
		if len(govet.EscapingReplaces(replaces, p.dir)) > 0 {
			return analysis.TaskResult{Status: domain.TaskSkippedPolicy, Reason: "replace_outside_snapshot", Executions: executions}
		}
	}
	var reportsBefore []javaReport
	if key == "maven" || key == "gradle" {
		var ok bool
		reportsBefore, ok = javaReports(workspace, p)
		if !ok {
			return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: "test_results_unavailable", Executions: executions}
		}
	}
	res, err := run(runName, isolated)
	launched := testLaunched(startedPath)
	out := analysis.TaskResult{Executions: executions, Limitations: limitations}
	if launched || len(before) > 0 {
		out.Limitations = append(out.Limitations, pack.LimRepositoryCodeExecuted)
	}
	if isJavaScript(key) && p.runner == "" {
		out.Limitations = append(out.Limitations, "test_script_reported_exit_only")
	}
	var results testResults
	if launched && err == nil && ctx.Err() == nil && res.Status == executor.StatusExited && res.Cleanup == executor.CleanupConfirmed && pack.StreamsComplete(&res) {
		var name string
		if key == "maven" || key == "gradle" {
			name, results = key, javaResults(workspace, p, reportsBefore)
		} else {
			name, results = gatherResults(p, key, scratch, res)
		}
		if results.hasTests() {
			linkResultCases(ctx, job, p, name, goModulePath, res.Stdout.Data, results.cases)
			if artifact, ok := resultArtifact(job, p, scratch, name, res, results); ok {
				out.Artifacts = append(out.Artifacts, artifact)
				if job.Revision != nil {
					out.PytestErrors = results.pytestErrors
				}
			} else {
				out.Status, out.Reason = domain.TaskFailed, analysis.ReasonHandlerError
				return out
			}
		}
	}
	switch state, reason, _ := pack.ExecutionOutcome([]*executor.Result{&res}, ctx.Err() != nil); {
	case reason != "":
		out.Status, out.Reason = state, reason
	case err != nil:
		out.Status, out.Reason = domain.TaskFailed, analysis.ReasonHandlerError
	case !launched:
		out.Status, out.Reason = domain.TaskUnsupported, box.setupReason(&res)
	case !pack.StreamsComplete(&res):
		out.Status, out.Reason = domain.TaskFailed, "output_truncated"
	case p.runner == "pytest" && strings.Contains(string(res.Stderr.Data), "No module named pytest"):
		out.Status, out.Reason = domain.TaskUnsupported, toolUnavailable
	case p.runner == "pytest" && pack.ExitCode(&res) == 5:
		out.Status, out.Reason = domain.TaskUnsupported, "no_tests_executed"
	case p.runner == "ctest" && results.confirmed && !results.hasTests() && pack.ExitCode(&res) == 8:
		out.Status, out.Reason = domain.TaskUnsupported, "no_tests_executed"
	case p.runner == "unittest" && pack.ExitCode(&res) == 5 && unittestRanNone(res.Stderr.Data):
		out.Status, out.Reason = domain.TaskUnsupported, "no_tests_executed"
	case results.frameworkFailed && (results.uncollectedSuites > 0 || results.counts.Failed == 0):
		out.Status, out.Reason = domain.TaskFailed, resultdoc.ReasonSuiteFailed
		out.UncollectedSuites = results.uncollectedSuites
	case !pack.ExitedZero(&res):
		out.Status, out.Reason = domain.TaskFailed, "test_command_failed"
		if reason := missingEnvironment(key, p.runner, res, results); reason != "" {
			out.Reason = reason
		}
	case results.counts.Failed > 0:
		out.Status, out.Reason = domain.TaskFailed, "test_command_failed"
	case key != "go" && key != "rust" && p.runner != "unittest" && !results.confirmed && !results.hasTests():
		out.Status, out.Reason = domain.TaskUnsupported, "test_results_unavailable"
	case !results.hasTests() || results.counts.Passed == 0:
		out.Status, out.Reason = domain.TaskUnsupported, "no_tests_executed"
	default:
		out.Status = domain.TaskSucceeded
	}
	if key == "go" && out.Status == domain.TaskFailed && (out.Reason == "test_command_failed" || out.Reason == dependenciesUnavailable) &&
		pack.ExitCode(&res) > 0 && res.Cleanup == executor.CleanupConfirmed {
		if artifact, ok := goFailureArtifact(ctx, job, p, scratch, goModulePath, res); ok {
			out.Artifacts = append(out.Artifacts, artifact)
		}
	}
	return out
}

// shortTempPrefix names a test command's per-run directory below the short
// temp root; the executor appends up to ten digits.
const shortTempPrefix = "r"

// tempParent is where the executor creates a test command's home and
// temp. Tests put UNIX sockets there, whose path may hold at most 107
// bytes, so the worker's short temp root wins over the deep task scratch.
func (h *Handler) tempParent(scratch string) string {
	if root := h.tools.TempRoot; filepath.IsAbs(root) {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root
		}
	}
	return scratch
}

// Only interpret the launcher exit code before a test starts. A test is
// free to use the same exit code for its own failures.
func (s sandbox) setupReason(r *executor.Result) string {
	if len(s.drives) != 0 && pack.ExitCode(r) == 124 {
		return driveUnavailable
	}
	return isolationUnavailable
}

func (h *Handler) account() *account { return platformAccount() }

func testLaunched(marker string) bool {
	info, err := os.Lstat(marker)
	return err == nil && info.Mode().IsRegular()
}

func isJavaScript(key string) bool { return strings.HasPrefix(key, "javascript-") }

func regularPath(p string, executable bool) string {
	if !filepath.IsAbs(p) {
		return ""
	}
	r, err := nativepath.Resolve(p)
	if err != nil {
		return ""
	}
	fi, err := os.Stat(r)
	if err != nil || !fi.Mode().IsRegular() || executable && runtime.GOOS != "windows" && fi.Mode().Perm()&0o111 == 0 {
		return ""
	}
	return r
}

// missingEnvironment names what the node lacks when a failed test command
// says so in a form only the tool prints: a dependency that was not
// prepared, a Go toolchain older than the module requires, or a Playwright
// browser that was never installed. The task stays failed; only the reason
// changes. "" keeps test_command_failed.
func missingEnvironment(key, runner string, res executor.Result, results testResults) string {
	switch {
	case missingDependencies(key, res):
		return dependenciesUnavailable
	case key == "go" && results.counts.Total() == 0 && goToolchainTooOld.Match(res.Stderr.Data):
		return govet.ReasonToolchain
	case runner == "node-test" && !results.hasTests() && nodeTestUnsupported.Match(res.Stderr.Data):
		return toolUnavailable
	case runner == "playwright" && results.counts.Passed == 0 && playwrightBrowserMissing(res):
		return toolUnavailable
	}
	return ""
}

var nodeTestUnsupported = regexp.MustCompile(`(?m)^.*node(?:\.exe)?: bad option: --test(?:-reporter=tap|-concurrency=1)?\r?$`)

// goToolchainTooOld is the go command's own refusal to run a module that
// requires a newer Go while it may not switch toolchains.
var goToolchainTooOld = regexp.MustCompile(`(?m)^go: [^\r\n]*requires go >= [0-9][^ \r\n]* \(running go [0-9][^ \r\n;]*; GOTOOLCHAIN=local\)\r?$`)

// playwrightBrowserMissing: Playwright could not launch a browser because
// its executable is not in the browser cache (playwright install not run).
func playwrightBrowserMissing(res executor.Result) bool {
	combined := string(res.Stdout.Data) + "\n" + string(res.Stderr.Data)
	return strings.Contains(combined, ".launch: Executable doesn't exist at ") && strings.Contains(combined, "ms-playwright")
}

// unittestRanNone: Python 3.12 and later end a discovery that found no
// test with exit code 5 and this summary.
func unittestRanNone(stderr []byte) bool {
	return len(unittestRun.FindAllSubmatch(stderr, 2)) == 1 && unittestNone.Match(stderr) && unittestRanZero.Match(stderr)
}

var (
	unittestNone    = regexp.MustCompile(`(?m)^NO TESTS RAN\r?$`)
	unittestRanZero = regexp.MustCompile(`(?m)^Ran 0 tests in [0-9.]+s\r?$`)
)

func missingDependencies(key string, res executor.Result) bool {
	combined := string(res.Stderr.Data) + "\n" + string(res.Stdout.Data)
	switch key {
	case "go":
		return strings.Contains(combined, "module lookup disabled by GOPROXY=off")
	case "rust", "rust-nextest":
		return strings.Contains(combined, "no matching package named") && strings.Contains(combined, "offline")
	case "python", pythonRootSuite:
		return strings.Contains(combined, "ModuleNotFoundError:")
	case "maven", "gradle":
		return strings.Contains(combined, "offline mode") && (strings.Contains(combined, "not been downloaded") ||
			strings.Contains(combined, "No cached version") || strings.Contains(combined, "has not been cached"))
	default:
		return false
	}
}

func dependencyExpect(job analysis.Job) depdoc.Expect {
	files := govet.IncludedFiles(job.Snapshot.Manifest)
	return depdoc.Expect{Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID,
		Lookup: func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok }}
}

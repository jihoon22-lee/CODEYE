// Package analysis defines the contract between the worker and analysis
// handlers: a handler plans tasks from an immutable
// snapshot and runs each task only through the executor.Runner it is
// given. Handlers never import os/exec, never use the network and never
// assert cleanup; the worker derives cleanup from the executor results it
// recorded itself.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// HandlerInfo identifies a handler. Capability is "analysis:<profile>".
type HandlerInfo struct{ Name, Version, Capability string }

// Job is one attempt as seen by a handler.
type Job struct {
	// Revision is fixed at enqueue. TakeWork is scoped to this task and
	// assigned only while the worker is actually running it.
	Revision *domain.AnalysisRevision
	TakeWork TakeWork
	// AllowModelReview is set from the node operator's explicit source grant.
	AllowModelReview bool
	// AllowRepositoryCode is the node operator's explicit grant to run
	// repository-controlled code (build scripts, configuration programs,
	// plugins, proc macros) for this job's source (--repo-code-source-root,
	// docs/ANALYZERS.md#저장소-코드-실행-허가). Only node configuration and the job set it; nothing in
	// the snapshot or its configuration can.
	AllowRepositoryCode bool
	// ModelReviewWithheld and RepositoryCodeWithheld: the grant is missing
	// only because the service does not offer it to the project's owner
	// (the administrator's switches); the skipped tasks say so.
	ModelReviewWithheld, RepositoryCodeWithheld bool
	// RepositoryCodeFromFork: the grant is missing because the run is of a
	// pull request whose head is in a fork (A157); the skipped tasks say so.
	RepositoryCodeFromFork bool
	// RawConfidence: the controller's report builder reads a tool's own
	// confidence on an observation (obsdoc raw_confidence, builder 36,
	// A143). Only then does an analyzer write it, so a worker never sends
	// an earlier controller a field its strict decoder refuses.
	RawConfidence bool
	// ToolOptions: the controller's report builder reads the observation
	// fact extra_option (A177); only then does an analyzer write it.
	// MypyTypedPass is set with it when the repository's own mypy
	// configuration leaves the bodies of untyped functions unchecked
	// somewhere (the worker reads that from its tool_settings record): mypy
	// then runs once more without --check-untyped-defs to tell which
	// results only that option reports. Neither changes what an analyzer
	// checks or reports; analyzers never read the record itself (TC-1247).
	ToolOptions   bool
	MypyTypedPass bool
	// AllowDependencyFetch lets the dependency tasks fetch the modules'
	// third-party dependencies from their registries (the project's
	// fetch_dependencies choice and the node operator's switch,
	// docs/ARCHITECTURE.md#의존성-준비). Without it no dependency task is planned.
	AllowDependencyFetch bool
	// GoModuleFacts are the digests of the offline module facts the worker
	// recorded with the analysis inputs (govet.ModuleFacts), keyed by Go
	// module directory. nil when the inputs were not recorded: a missing
	// module then stays a failure (docs/analyzers/dependencies.md#받기를-끈-노드의-없는-모듈).
	GoModuleFacts    map[string]string
	RunID, AttemptID string
	Epoch            int64
	Profile          string
	Scope            domain.Scope
	// Snapshot.SnapshotDir is read-only; Snapshot.WorkspaceDir is a fresh
	// writable clone for this attempt. Snapshot.Digest is the manifest digest.
	Snapshot source.Snapshot
	// ProjectName is what the source calls itself: the repository's or the
	// folder's name.
	ProjectName string
	// SourceDir is the private local source path, used only to reject local auxiliary dependency inputs from the original project.
	SourceDir string
	// Scratch is the attempt-private writable directory; every file a
	// handler returns (execution streams, artifacts) must live inside it.
	Scratch string
	// Checklist is the project's saved checklist as the run started with it,
	// nil when nothing was saved or the controller sends none
	// (docs/EXECUTION.md#점검-목록과-실행-방법의-저장).
	Checklist *checklist.Saved
	// PullRequest is the pull request of a pull-request run, nil for every
	// other run.
	PullRequest *domain.PullRequestJob
	// GoBuildCache is the attempt's Go build and Staticcheck cache (A105)
	// when it is fixed in advance; otherwise GoBuildCacheSource opens it
	// when a Go analyzer task first asks. Neither: each Go analyzer task
	// uses empty caches in its own scratch.
	GoBuildCache       *BuildCache
	GoBuildCacheSource *BuildCacheSource
	// ReclaimCache asks the node to free at least bytes of its cache
	// storage area by removing project build caches no attempt uses, and
	// answers the bytes freed (dependency fetches call it before giving up
	// for the quota). nil: nothing can be reclaimed.
	ReclaimCache func(ctx context.Context, bytes int64) int64
	// Conversation tells the controller which of its conversations with the
	// model the running task holds now: number (from 1) of total. nil: the
	// controller does not read it.
	Conversation func(number, total int)
	// RecordBuildCache: the result manifest may carry tasks[].build_cache
	// (the controller sent the project, so it reads the field).
	RecordBuildCache bool
	// ToolsNotSetUp are the analyzer tools the repository's configuration
	// files do not set up, for the analyzers that then leave the check to
	// another one (pack.Descriptor.Alternative).
	ToolsNotSetUp []string
	// RepositorySettings is the effect of the repository's settings file
	// (docs/DECISIONS.md A114) when an entry of it applies; nil otherwise,
	// and the job is then exactly the job of a run without the file. Scope
	// is already its effective scope. Analyzers see the whole manifest;
	// the report builder classifies the observations the exclusions and
	// turned-off rules name.
	RepositorySettings *reposettings.Applied
}

// WithoutRepositorySettings is the job as the secrets analyzer sees it:
// the run's requested scope and no settings (decision A114).
func (j Job) WithoutRepositorySettings() Job {
	if j.RepositorySettings == nil {
		return j
	}
	j.Scope, j.RepositorySettings = j.RepositorySettings.Requested, nil
	return j
}

// SettingsSuppressed reports whether the repository settings leave out an
// analyzer observation: one at a path they exclude or of a rule they turn
// off. A secrets analyzer's observation never is (docs/DECISIONS.md A114).
func (j Job) SettingsSuppressed(purpose, analyzer, rule, path string) bool {
	a := j.RepositorySettings
	if a == nil || purpose == reposettings.PurposeSecrets {
		return false
	}
	return (path != "" && a.Excludes(path)) || a.RuleDisabled(analyzer, rule)
}

// GoCacheDirs returns the GOCACHE and STATICCHECK_CACHE of a Go analyzer
// task of job, or ok=false when the job has no shared cache (the task then
// uses empty directories in its scratch).
func (j Job) GoCacheDirs() (gocache, staticcheck string, ok bool) {
	c := j.SharedBuildCache()
	if c == nil || c.Dir == "" {
		return "", "", false
	}
	return filepath.Join(c.Dir, "go"), filepath.Join(c.Dir, "staticcheck"), true
}

// SharedBuildCache is the job's shared Go build cache, opening it on first
// use; nil without one.
func (j Job) SharedBuildCache() *BuildCache {
	if j.GoBuildCache != nil {
		return j.GoBuildCache
	}
	if j.GoBuildCacheSource != nil {
		return j.GoBuildCacheSource.Get()
	}
	return nil
}

// BuildCacheRecord is the task result's build cache record of job: nil
// unless the job has a shared cache and the manifest may carry it.
func (j Job) BuildCacheRecord() *BuildCache {
	shared := j.SharedBuildCache()
	if !j.RecordBuildCache || shared == nil {
		return nil
	}
	c := *shared
	return &c
}

// TaskSpec is one planned task.
type TaskSpec struct {
	Key      string // stable, ^[a-z][a-z0-9_.-]{0,63}$
	Required bool   // required_for_verdict
	Title    string
	// Stage is the display stage (docs/ARCHITECTURE.md#표시-단계와-task-단계) sent with task_created. Empty
	// means "not recorded"; the server never infers it from Key.
	Stage domain.Stage
	// Weight is the optional estimate weight (1..1000) sent with task_created
	// for the weighted progress. 0 means not declared (the server counts
	// the task as 1). Handlers must not claim a weight they have not measured.
	Weight int
	// Slots marks a task that only reads the attempt workspace and the
	// snapshot, writes only below its own scratch directory and reads no
	// other task's output: the worker may run it while other such tasks of
	// the attempt run, and it occupies Slots of the attempt's analyzer slots
	// (docs/EXECUTION.md#분석기-동시-실행). 0, the default, runs the task
	// alone in plan order. It is never sent to the controller.
	Slots int
}

// Execution is one executor.Runner.Run call made by a handler. Name is stable
// within the task (e.g. "go.vet"); StdoutPath/StderrPath are regular files in
// Job.Scratch holding the captured (already redacted) stream bytes.
type Execution struct {
	Name                   string
	Result                 executor.Result
	StdoutPath, StderrPath string
}

// ArtifactFile is an extra file produced by the handler, inside Job.Scratch.
type ArtifactFile struct{ Path, Role, MediaType string }

// PytestErrors counts JUnit failure records with an explicit pytest phase.
// These are already included in the test report's failed count.
type PytestErrors struct {
	Setup, Teardown int
}

// TaskResult is the handler's structured outcome for one task. Status is never
// succeeded if a required execution did not exit (except a process the
// handler names in StoppedAtLimit), its output was truncated/unparsed, or
// the parser failed. The worker may still downgrade it.
type TaskResult struct {
	Status      domain.TaskStatus
	Reason      string
	Executions  []Execution
	Artifacts   []ArtifactFile
	Limitations []string

	// UncollectedSuites counts failed test files without individual
	// results for the worker's basic checks. It is not a test case count.
	UncollectedSuites int
	PytestErrors      PytestErrors

	// StoppedAtLimit names, by process identity, the processes the
	// handler's own calls ended at a limit they apply (a model call's time
	// limit, its step limit, its tool budget) and that the task's outcome
	// accounts for: the task's record lists each such call with the reason
	// it ended. On a succeeded task the worker accepts exactly these
	// executions when they ended cancelled or timed out with confirmed
	// cleanup and complete output, and the manifest marks them
	// (ManifestExecution.StoppedAtLimit); every other execution must still
	// have exited (A195).
	StoppedAtLimit []executor.ProcessIdentity

	// RecordStatus is what the record of an analysis stage says became of
	// the stage (guide.Status*); "" for every other task.
	RecordStatus string

	// OmittedModules lists the dependency or test module paths left outside the plan.
	OmittedModules []string

	// SecretSpans are where the values the secrets analysis found stand in
	// the snapshot's files, by observation ID (A251). An observation is
	// missing when the analysis does not know it exactly. They stay in the
	// memory of the worker: no record, event or log says them.
	SecretSpans map[string]SecretSpan

	// BuildCache is set by a Go analyzer task that ran with the job's
	// shared cache (Job.BuildCacheRecord); the manifest records it.
	BuildCache *BuildCache
}

// SecretSpan are the bytes [Start, End) of an observation's file that are the
// value found.
type SecretSpan struct{ Start, End int }

// Handler plans and runs the tasks of one capability.
type Handler interface {
	Info() HandlerInfo
	// Plan derives tasks from the job (snapshot manifest, scope) without
	// executing any process.
	Plan(ctx context.Context, job Job) ([]TaskSpec, error)
	// Run executes one planned task. Processes are started only via runner.
	Run(ctx context.Context, job Job, task TaskSpec, runner executor.Runner) TaskResult
}

// Media types and artifact roles shared with the worker and the report builder.
const (
	MediaResultManifest = "application/vnd.codeye.result-manifest+json"
	MediaObservations   = "application/vnd.codeye.observations+json"
	RoleResultManifest  = "result_manifest"
	RoleObservations    = "observations"
	RoleStdout          = "stdout"
	RoleStderr          = "stderr"
)

// Reasons used by handlers for task results.
const (
	ReasonDependencyModuleLimit = "dependency_module_limit_exceeded"
	ReasonTestModuleLimit       = "test_module_limit_exceeded"
	ReasonAnalysisUnsupported   = "analysis_unsupported"
	ReasonHandlerError          = "handler_error"
)

var (
	taskKeyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	namePattern       = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	capabilityPattern = regexp.MustCompile(`^analysis:[a-z][a-z0-9-]{0,63}$`)
)

// ValidTaskKey reports whether k is a valid task key (also used for execution names).
func ValidTaskKey(k string) bool { return taskKeyPattern.MatchString(k) }

// ErrInvalid wraps every validation error of this package.
var ErrInvalid = errors.New("analysis_invalid")

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Validate checks a HandlerInfo.
func (i HandlerInfo) Validate() error {
	if !namePattern.MatchString(i.Name) {
		return invalidf("handler name %q is invalid", i.Name)
	}
	if i.Version == "" || len(i.Version) > 64 {
		return invalidf("handler %s version is invalid", i.Name)
	}
	if !capabilityPattern.MatchString(i.Capability) {
		return invalidf("handler %s capability %q is invalid", i.Name, i.Capability)
	}
	return nil
}

// Registry is an explicit, immutable set of handlers (no init() globals).
type Registry struct {
	byCapability map[string]Handler
	ordered      []Handler
}

// NewRegistry validates handlers; a nil handler, invalid info, duplicate
// capability or duplicate name is an error.
func NewRegistry(hs ...Handler) (*Registry, error) {
	r := &Registry{byCapability: map[string]Handler{}}
	names := map[string]bool{}
	for _, h := range hs {
		if h == nil {
			return nil, invalidf("nil handler")
		}
		info := h.Info()
		if err := info.Validate(); err != nil {
			return nil, err
		}
		if _, dup := r.byCapability[info.Capability]; dup {
			return nil, invalidf("duplicate capability %s", info.Capability)
		}
		if names[info.Name] {
			return nil, invalidf("duplicate handler name %s", info.Name)
		}
		names[info.Name] = true
		r.byCapability[info.Capability] = h
		r.ordered = append(r.ordered, h)
	}
	sort.Slice(r.ordered, func(a, b int) bool { return r.ordered[a].Info().Capability < r.ordered[b].Info().Capability })
	return r, nil
}

// Handlers returns the handlers sorted by capability.
func (r *Registry) Handlers() []Handler { return append([]Handler(nil), r.ordered...) }

// Infos returns the handler infos sorted by capability (heartbeat capabilities).
func (r *Registry) Infos() []HandlerInfo {
	out := make([]HandlerInfo, 0, len(r.ordered))
	for _, h := range r.ordered {
		out = append(out, h.Info())
	}
	return out
}

// Lookup returns the handler for a capability.
func (r *Registry) Lookup(capability string) (Handler, bool) {
	h, ok := r.byCapability[capability]
	return h, ok
}

// WriteExecution stores the captured streams of r as dir/<name>.stdout and
// dir/<name>.stderr (0600, created exclusively) and returns the Execution.
// dir must be absolute; callers keep it inside Job.Scratch.
func WriteExecution(dir, name string, r executor.Result) (Execution, error) {
	if !filepath.IsAbs(dir) {
		return Execution{}, invalidf("execution dir must be absolute")
	}
	if !ValidTaskKey(name) {
		return Execution{}, invalidf("execution name %q is invalid", name)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Execution{}, err
	}
	e := Execution{Name: name, Result: r, StdoutPath: filepath.Join(dir, name+".stdout"), StderrPath: filepath.Join(dir, name+".stderr")}
	if err := writeExclusive(e.StdoutPath, r.Stdout.Data); err != nil {
		return Execution{}, err
	}
	if err := writeExclusive(e.StderrPath, r.Stderr.Data); err != nil {
		return Execution{}, err
	}
	return e, nil
}

// WriteFileExclusive creates path (0600) and writes data; an existing file is an error.
func WriteFileExclusive(path string, data []byte) error { return writeExclusive(path, data) }

func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

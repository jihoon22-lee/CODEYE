// Package agent is the node agent: it enrolls with the controller, keeps
// node heartbeats, supervises worker processes, claims work, renews leases
// with a monotonic watchdog, forwards worker events/artifacts, journals every
// process it may own, and reconciles that journal after a restart. It never
// touches the database and is the only holder of the node secret.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// Exit codes of `codeye agent`.
const (
	ExitOK        = 0
	ExitRuntime   = 1
	ExitUsage     = 2
	ExitEnroll    = 3
	ExitRevoked   = 4
	maxWorkers    = 16
	defaultMargin = 10 * time.Second
)

// ExitError carries a process exit code.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

// Config of one agent.
type Config struct {
	ModelExecutable, ModelName, ModelRelayFile string
	// ModelCredentialFile is where workers read the provider API key at each
	// model call (--model-credential-file).
	ModelCredentialFile string
	ModelConfigFile     string
	ModelSettings       *workerproto.ModelSettings
	// ModelTimeout bounds one model call (--model-timeout); 0 means 600 s.
	ModelTimeout time.Duration
	// ReviewMaxCalls is the model call ceiling per review attempt
	// (--review-max-calls); 0 means record.DefaultMaxCalls.
	ReviewMaxCalls int
	// ReviewParallel is how many independent review pairs of an attempt
	// run at once (--review-parallel); 0 means record.DefaultParallel.
	ReviewParallel int
	// AnalyzerSlots is how many weight units of read-only analyzer tasks
	// one attempt runs at once (--analyzer-slots); 0 means
	// DefaultAnalyzerSlots of the node's CPUs and worker count.
	AnalyzerSlots int
	// ReviewRequestBytes and ReviewOutputTokens are the review request
	// budget (--review-request-bytes, --review-output-tokens); 0 means the
	// default.
	ReviewRequestBytes int
	ReviewOutputTokens int
	// ModelEffort and ModelRoles are the reasoning effort of every review
	// call and the per-role settings (--model-effort, --model-roles); empty
	// sends no effort and keeps every role on the settings above.
	ModelEffort string
	ModelRoles  map[string]opencode.RoleSetting
	// ModelExplore and ModelExploreBudget are the exploration switch of the
	// exploring roles and its budget (--model-explore,
	// --model-explore-budget); off, no call explores.
	ModelExplore       bool
	ModelExploreBudget explore.Budget
	// ModelCopyUnused: the executable is not the service's verified copy of
	// OpenCode (--opencode-copy-unused); review steps carry
	// opencode_copy_unused.
	ModelCopyUnused bool
	// ModelOpenCodeLogin, ModelOpenCodeDataDir and ModelOpenCodeHome are the
	// shared OpenCode login of the calls (--opencode-login,
	// --opencode-data-dir); the home is the agent's own account's.
	ModelOpenCodeLogin   string
	ModelOpenCodeDataDir string
	ModelOpenCodeHome    string
	// ModelReviewOptions are the review's comparison options
	// (--model-investigation-split and the others,
	// docs/REVIEW.md#조사-분리와-보충-후보); all off by default.
	ModelReviewOptions opencode.ReviewOptions
	// ModelReviewPath is the review path (--model-review-path,
	// docs/REVIEW.md#검토-경로) as opencode.Config holds it: "" (auto, the
	// default), excerpt or direct.
	ModelReviewPath string
	// ModelRecheckStaticOff turns off the direct path's recheck of the
	// static analysis results (--model-recheck-static-off).
	ModelRecheckStaticOff bool
	ModelSourceRoots      map[string]bool
	ControllerURL         string
	StateDir              string
	Name                  string
	EnrollTokenFile       string
	// SourceRoots is the private mapping source_root_id → absolute path.
	SourceRoots map[string]string
	// RepositoryCodeSourceRoots are the local source roots whose jobs may run
	// repository-controlled code (--repo-code-source-root, docs/ANALYZERS.md#저장소-코드-실행-허가).
	// Git sources never get the grant.
	RepositoryCodeSourceRoots map[string]bool
	// ProjectAnalysisPolicy (--project-analysis-policy, the agent `codeye up`
	// starts) makes every job follow its project's analysis choices
	// (nodeproto.Job.Analysis) as far as the service offers them
	// (nodeproto.Job.Offered), for local and Git sources alike. Without it
	// ModelSourceRoots and RepositoryCodeSourceRoots are the upper bound and
	// the project's choices and the offer can only narrow them.
	ProjectAnalysisPolicy bool
	// ControllerSources (--controller-sources, the agent `codeye up` starts
	// on the controller's machine) advertises nodeproto.ControllerSourcesCapability:
	// jobs for any source root the controller approves arrive with the
	// root's path, and any Git host the controller approves is fetched.
	ControllerSources bool
	// ControllerRecord (--controller-record, with --controller-sources) is the
	// process record of the controller `codeye up` started on this machine. A
	// node identity registered under another controller address is kept only
	// when the new address is the origin that record names; any other change
	// of address is refused.
	ControllerRecord string

	// ProtectedDirs (--protected-dir): a local project folder that contains
	// or lies inside one of these is refused before acquisition, however
	// the project was registered (the service: the state and backup
	// directories).
	ProtectedDirs []string
	// Workers is the static worker count (default mode).
	Workers int
	// Autoscale starts with zero workers and starts/drains/stops
	// workers only on controller commands; MaxWorkers is then the local
	// hard cap reported to the controller (1..16).
	Autoscale            bool
	MaxWorkers           int
	ToolPath             string
	JavaClasspathCatalog string
	GitExecutable        string
	GitHosts             []string
	// GitCredentialFile (--git-credential-file) is where workers read a Git
	// host token for a fetch of that host; it may not exist yet.
	GitCredentialFile string
	// GitUserCredentialDir (--git-user-credential-dir, with
	// --controller-sources: only the agent the service starts on its own
	// machine) holds the users' personal token files (A128). The agent then
	// advertises nodeproto.UserGitCredentialsCapability and hands a worker
	// the one file of the project owner a job names.
	GitUserCredentialDir string
	GoExecutable         string
	Tests                *workerproto.TestSettings
	GoModCache           string
	// GoBuildCache (--go-build-cache) keeps each project's Go build and
	// Staticcheck cache under <state>/cache/go-build between attempts
	// (A105); off, each attempt keeps one cache in its scratch.
	// GoBuildCacheMaxBytes bounds all of them (0: DefaultGoBuildCacheMaxBytes).
	GoBuildCache         bool
	GoBuildCacheMaxBytes int64
	// DependencyFetch (--dependency-fetch) is the operator's switch for the
	// dependency tasks; a job fetches only when its project's
	// fetch_dependencies choice is on too. The other Dependency fields are its
	// options; zero values are the defaults.
	DependencyFetch        bool
	DependencyCacheDir     string
	GoProxy                string
	GoSumDB                string
	GoPrivate              string
	GoNoProxy              string
	GoNoSumDB              string
	DependencyTimeout      time.Duration
	DependencyTotalTimeout time.Duration
	DependencyMaxBytes     int64
	// NpmRegistry (--npm-registry) is the registry every JS package manager
	// of the dependency tasks uses ("" = npm's, or yarn's for yarn).
	NpmRegistry string
	// PackageManagers are the package manager paths of the dependency
	// tasks by flag name (deps.ManagerFlags: --npm, --pnpm, --python, --uv,
	// --yarn); PipIndexURL is --pip-index-url.
	PackageManagers map[string]string
	PipIndexURL     string
	// MavenRepositoryURL (--maven-repository-url) is the repository of the
	// Java dependency task ("" = Maven Central).
	MavenRepositoryURL string
	// Offline (--offline) keeps the workers off every built-in public
	// default: registries, checksum database, model endpoint
	// (docs/OPERATIONS.md#오프라인-모드).
	Offline bool
	// CABundle (--ca-bundle) is the PEM file the fetch, Git and model
	// processes trust; it must parse as PEM certificates at start.
	CABundle string
	// AnalyzerTools are absolute analyzer tool paths by tool name, one
	// agent flag per tool (--staticcheck PATH, docs/ANALYZERS.md), and the shared
	// toolchains under their reserved names (--node PATH, docs/ANALYZERS.md#도구-경로). The
	// worker build decides which names it knows.
	AnalyzerTools map[string]string
	// BrowserExecutable (--browser) is the Chromium of the isolated space
	// ("" = the worker looks for one).
	BrowserExecutable string
	// AdvertiseWithoutBaseline (--advertise-without-baseline) lets the node
	// take analysis work even when no baseline analyzer is usable: the tasks of
	// unusable tools are recorded unsupported instead of the run waiting for a
	// node that would never appear.
	AdvertiseWithoutBaseline bool
	Limits                   workerproto.Limits
	// WorkerCommand is the worker argv (default: this executable + "worker").
	WorkerCommand []string
	Log           io.Writer
	// Transcript, if set, records all worker IPC (tests).
	Transcript io.Writer

	// Drain (codeye stop) asks the agent to finish: no new claims and
	// no new workers; running attempts finish normally. Once nothing runs,
	// the agent shuts down like on a signal and exits 0 when every cleanup is
	// confirmed. A nil channel never drains.
	Drain <-chan struct{}
	// StorageQuota (docs/OPERATIONS.md#저장-영역과-상한) are node storage area limits in bytes
	// (quota.NodeAreas). Areas at or over their limit are reported in the
	// heartbeat (storage_quota_exceeded) and the controller refuses new
	// claims for this node; running attempts are never interrupted.
	StorageQuota map[string]int64
	// StorageLogDir locates the "logs" area (the service log directory).
	StorageLogDir string
	// RetentionMode (off, report or apply; empty is report), RetentionEvery
	// and RetentionOlderThan configure the periodic sweep of this node's
	// snapshot copies and workspaces (retention.go). RetentionFirst delays
	// the first sweep (tests; zero is a minute).
	RetentionMode      string
	RetentionEvery     time.Duration
	RetentionOlderThan time.Duration
	RetentionFirst     time.Duration

	// Timing overrides (tests); zero uses the controller's values.
	HeartbeatInterval time.Duration
	LeaseDuration     time.Duration
	LeaseMargin       time.Duration
	ShutdownTimeout   time.Duration
}

// Agent is one running node agent.
type Agent struct {
	cfg     Config
	client  *Client
	journal *Journal
	cache   *snapshotCache
	spawner *spawner
	ident   *Identity
	scaler  Scaler
	boot    string

	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	workers   map[string]*workerProc
	shutting  bool
	draining  bool
	claiming  int
	starting  int
	kickCh    chan struct{}
	hbNow     chan struct{}
	logMu     sync.Mutex
	failures  int
	lastStart time.Time

	// Capability probe (autoscale): analysis handlers advertised by the most
	// recent worker handshake (probe worker or a started worker).
	probeHandlers []workerproto.HandlerInfo
	probed        bool
	probing       bool
	lastProbe     time.Time

	// Storage areas over their limit, re-measured at most every
	// storageMeasureEvery (heartbeat path).
	quotaExceeded []string
	quotaChecked  time.Time
	// cacheAreaMu guards the cache area measurement the build cache
	// refusal reuses and the retired build cache directories logged as not
	// removable.
	cacheAreaMu     sync.Mutex
	cacheAreaUsed   int64
	cacheAreaAt     time.Time
	leftoversLogged map[string]bool

	// sweeping: an apply sweep removes snapshot copies; no claim starts.
	sweeping bool

	// recoveryAnswers are the answers to operator recovery confirmations the
	// controller offered, kept (under mu) until a heartbeat carried them.
	recoveryAnswers recoveryAnswers
	// ackWrites are attempts whose acknowledgement reached the controller and
	// whose operator_acked record is still to be journaled (under mu).
	ackWrites map[string]bool
}

// storageMeasureEvery bounds how often the node storage areas are walked.
const storageMeasureEvery = 30 * time.Second

// probeRetry is the delay between failed capability probes (autoscale).
const probeRetry = 30 * time.Second

// Analyzer slots of an attempt (--analyzer-slots,
// docs/EXECUTION.md#분석기-동시-실행). The worker bounds the hello's value by
// the same maximum.
const (
	MaxAnalyzerSlots        = 64
	maxDefaultAnalyzerSlots = 4
)

// DefaultAnalyzerSlots shares the node's CPUs among the workers that may run
// at once (the static count, or the autoscale cap), so busy workers together
// keep about one analyzer core per CPU: cpus / workers, between 1 and 4.
// Analyzers that use several cores weigh more than one slot.
func DefaultAnalyzerSlots(cpus, workers int) int {
	return min(maxDefaultAnalyzerSlots, max(1, cpus/max(workers, 1)))
}

// DefaultGoBuildCacheMaxBytes bounds the project Go build caches of a node
// together when --go-build-cache-max-bytes is not given.
const DefaultGoBuildCacheMaxBytes int64 = 10 << 30

// GoBuildCacheDir is where the agent keeps the project Go build caches.
func (c Config) GoBuildCacheDir() string { return filepath.Join(c.StateDir, "cache", "go-build") }

// New validates cfg.
func New(cfg Config) (*Agent, error) {
	if cfg.StateDir == "" || !filepath.IsAbs(cfg.StateDir) {
		return nil, &ExitError{ExitUsage, "--state-dir must be an absolute path"}
	}
	if cfg.Workers < 0 || cfg.Workers > maxWorkers {
		return nil, &ExitError{ExitUsage, "--workers must be 0..16"}
	}
	if cfg.Autoscale && (cfg.MaxWorkers < 1 || cfg.MaxWorkers > maxWorkers) {
		return nil, &ExitError{ExitUsage, "--max-workers must be 1..16"}
	}
	switch {
	case cfg.AnalyzerSlots == 0:
		workers := cfg.Workers
		if cfg.Autoscale {
			workers = cfg.MaxWorkers
		}
		// GOMAXPROCS, not NumCPU: it follows a container's CPU quota
		// (cgroup limit) and an operator's GOMAXPROCS setting.
		cfg.AnalyzerSlots = DefaultAnalyzerSlots(runtime.GOMAXPROCS(0), workers)
	case cfg.AnalyzerSlots < 1 || cfg.AnalyzerSlots > MaxAnalyzerSlots:
		return nil, &ExitError{ExitUsage, fmt.Sprintf("--analyzer-slots must be between 1 and %d", MaxAnalyzerSlots)}
	}
	if cfg.GoBuildCacheMaxBytes < 0 {
		return nil, &ExitError{ExitUsage, "--go-build-cache-max-bytes must not be negative"}
	}
	if cfg.GoBuildCacheMaxBytes == 0 {
		cfg.GoBuildCacheMaxBytes = DefaultGoBuildCacheMaxBytes
	}
	for id, p := range cfg.SourceRoots {
		if !domain.ValidID(id) || !filepath.IsAbs(p) {
			return nil, &ExitError{ExitUsage, "--source-root must be UUID=/absolute/path"}
		}
	}
	for id := range cfg.ModelSourceRoots {
		if cfg.SourceRoots[id] == "" {
			return nil, &ExitError{ExitUsage, "model source root must have a local source mapping"}
		}
	}
	for id := range cfg.RepositoryCodeSourceRoots {
		if cfg.SourceRoots[id] == "" {
			return nil, &ExitError{ExitUsage, "repository-code source root must have a local source mapping"}
		}
	}
	for i, h := range cfg.GitHosts {
		h = strings.ToLower(h)
		if domain.ValidateHost(h) != nil {
			return nil, &ExitError{ExitUsage, "invalid --git-host"}
		}
		cfg.GitHosts[i] = h
	}
	if cfg.ReviewMaxCalls == 0 {
		cfg.ReviewMaxCalls = record.DefaultMaxCalls
	} else if !record.ValidMaxCalls(cfg.ReviewMaxCalls) {
		return nil, &ExitError{ExitUsage, "--review-max-calls must be between 15 and 2013"}
	}
	if cfg.ReviewParallel == 0 {
		cfg.ReviewParallel = record.DefaultParallel
	} else if !record.ValidParallel(cfg.ReviewParallel) {
		return nil, &ExitError{ExitUsage, fmt.Sprintf("--review-parallel must be between 1 and %d", record.MaxParallel)}
	}
	if !opencode.ValidRequestBytes(cfg.ReviewRequestBytes) {
		return nil, &ExitError{ExitUsage, fmt.Sprintf("--review-request-bytes must be between %d and %d", opencode.MinRequestBytes, opencode.MaxRequestBytes)}
	}
	if !opencode.ValidOutputTokens(cfg.ReviewOutputTokens) {
		return nil, &ExitError{ExitUsage, fmt.Sprintf("--review-output-tokens must be between %d and %d", opencode.MinOutputTokens, opencode.MaxOutputTokens)}
	}
	if err := opencode.ValidRoleSettings(cfg.ModelEffort, cfg.ModelRoles); err != nil {
		return nil, &ExitError{ExitUsage, "--model-effort or --model-roles: " + err.Error()}
	}
	if err := opencode.ValidExploreBudget(cfg.ModelExploreBudget); err != nil {
		return nil, &ExitError{ExitUsage, "--model-explore-budget: " + err.Error()}
	}
	// With a model the settings are checked against it now (a role model of
	// the same provider; through the relay, the relay's model), not at each
	// call where every review would fail model_not_configured.
	if !opencode.ValidReviewPath(cfg.ModelReviewPath) {
		return nil, &ExitError{ExitUsage, "--model-review-path must be one of " + strings.Join(opencode.ReviewPaths, ", ")}
	}
	if cfg.ModelName != "" {
		check := opencode.Config{Model: cfg.ModelName, RelayFile: cfg.ModelRelayFile, CredentialFile: cfg.ModelCredentialFile, ConfigFile: cfg.ModelConfigFile,
			Effort: cfg.ModelEffort, Roles: cfg.ModelRoles, Explore: cfg.ModelExplore, ExploreBudget: cfg.ModelExploreBudget,
			Login: cfg.ModelOpenCodeLogin}
		if err := check.ValidSettings(); err != nil {
			return nil, &ExitError{ExitUsage, "--model-roles or --model-explore: " + err.Error()}
		}
	}
	if cfg.ModelRelayFile != "" && cfg.ModelCredentialFile != "" {
		return nil, &ExitError{ExitUsage, "--model-relay-file and --model-credential-file are alternatives"}
	}
	if err := checkOpenCodeLogin(cfg); err != nil {
		return nil, &ExitError{ExitUsage, err.Error()}
	}
	if cfg.ModelRelayFile != "" && cfg.ModelConfigFile != "" {
		return nil, &ExitError{ExitUsage, "--model-relay-file and --model-config-file are alternatives"}
	}
	if cfg.ModelSettings != nil && (!filepath.IsAbs(cfg.ModelSettings.InstancePath) || !filepath.IsAbs(cfg.ModelSettings.StateDir)) {
		return nil, &ExitError{ExitUsage, "--model-instance-config must be an absolute path"}
	}
	if cfg.ModelTimeout < 0 || cfg.ModelTimeout > 30*time.Minute || (cfg.ModelTimeout != 0 && cfg.ModelTimeout < time.Second) {
		return nil, &ExitError{ExitUsage, "--model-timeout must be between 1s and 30m"}
	}
	if cfg.DependencyTimeout < 0 || cfg.DependencyTotalTimeout < 0 || cfg.DependencyMaxBytes < 0 {
		return nil, &ExitError{ExitUsage, "dependency limits must not be negative"}
	}
	// The value is not echoed: it would be the credential.
	if domain.GoSettingCarriesCredentials(cfg.GoProxy) || domain.GoSettingCarriesCredentials(cfg.GoSumDB) {
		return nil, &ExitError{ExitUsage, "--go-proxy and --go-sumdb must not carry credentials"}
	}
	if !domain.ValidRegistryURL(cfg.NpmRegistry) {
		return nil, &ExitError{ExitUsage, "--npm-registry must be an http(s) URL without credentials"}
	}
	if !domain.ValidPackageIndexURL(cfg.PipIndexURL) {
		return nil, &ExitError{ExitUsage, "--pip-index-url must be one http(s) URL without credentials"}
	}
	if !domain.ValidPackageIndexURL(cfg.MavenRepositoryURL) {
		return nil, &ExitError{ExitUsage, "--maven-repository-url must be one http(s) URL without credentials"}
	}
	if cfg.CABundle != "" {
		if !filepath.IsAbs(cfg.CABundle) {
			return nil, &ExitError{ExitUsage, "--ca-bundle must be an absolute path"}
		}
		if _, err := executor.CheckCABundle(cfg.CABundle); err != nil {
			return nil, &ExitError{ExitUsage, "--ca-bundle: " + err.Error()}
		}
	}
	for _, p := range cfg.PackageManagers {
		if p != "" && !filepath.IsAbs(p) {
			return nil, &ExitError{ExitUsage, "tool paths must be absolute"}
		}
	}
	for _, p := range []string{cfg.JavaClasspathCatalog, cfg.GitExecutable, cfg.GoExecutable, cfg.GoModCache, cfg.DependencyCacheDir, cfg.ModelExecutable, cfg.ModelRelayFile, cfg.ModelCredentialFile, cfg.ModelConfigFile, cfg.GitCredentialFile, cfg.GitUserCredentialDir, cfg.BrowserExecutable} {
		if p != "" && !filepath.IsAbs(p) {
			return nil, &ExitError{ExitUsage, "tool paths must be absolute"}
		}
	}
	if cfg.GitUserCredentialDir != "" && !cfg.ControllerSources {
		return nil, &ExitError{ExitUsage, "--git-user-credential-dir needs --controller-sources (only the service's own agent reads personal tokens)"}
	}
	for _, p := range cfg.AnalyzerTools {
		if p != "" && !filepath.IsAbs(p) {
			return nil, &ExitError{ExitUsage, "tool paths must be absolute"}
		}
	}
	for area, limit := range cfg.StorageQuota {
		if !quota.ValidNodeArea(area) || limit <= 0 {
			return nil, &ExitError{ExitUsage, "--storage-quota must be AREA=BYTES (snapshot, workspace, cache, logs)"}
		}
	}
	if cfg.StorageQuota[quota.Logs] > 0 && (cfg.StorageLogDir == "" || !filepath.IsAbs(cfg.StorageLogDir)) {
		return nil, &ExitError{ExitUsage, "a logs quota needs an absolute --storage-log-dir"}
	}
	if cfg.RetentionMode == "" {
		cfg.RetentionMode = RetentionReport
	}
	if cfg.RetentionEvery == 0 {
		cfg.RetentionEvery = DefaultRetentionEvery
	}
	if cfg.RetentionOlderThan == 0 {
		cfg.RetentionOlderThan = DefaultRetentionOlderThan
	}
	if (cfg.RetentionMode != RetentionOff && cfg.RetentionMode != RetentionReport && cfg.RetentionMode != RetentionApply) ||
		cfg.RetentionEvery < time.Minute || cfg.RetentionOlderThan < time.Hour ||
		cfg.RetentionEvery > nodeproto.MaxRetentionEvery || cfg.RetentionOlderThan > nodeproto.MaxRetentionAge {
		return nil, &ExitError{ExitUsage, "--retention-mode must be off, report or apply, --retention-every 1m..720h and --retention-older-than 1h..876000h (36500 days)"}
	}
	if cfg.ToolPath == "" {
		cfg.ToolPath = "/usr/bin:/bin"
	}
	if len(cfg.WorkerCommand) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cfg.WorkerCommand = []string{exe, "worker"}
	}
	if cfg.Log == nil {
		cfg.Log = io.Discard
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = 30 * time.Second
	}
	if cfg.Name == "" {
		cfg.Name, _ = os.Hostname()
	}
	client, err := NewClient(cfg.ControllerURL)
	if err != nil {
		return nil, &ExitError{ExitUsage, err.Error()}
	}
	var scaler Scaler = &StaticScaler{N: cfg.Workers}
	if cfg.Autoscale {
		scaler = &ControllerScaler{Cap: cfg.MaxWorkers}
	}
	return &Agent{cfg: cfg, client: client, workers: map[string]*workerProc{}, kickCh: make(chan struct{}, 1), hbNow: make(chan struct{}, 1), boot: domain.NewID()[:8], scaler: scaler}, nil
}

func (ag *Agent) dataRoot() string { return filepath.Join(ag.cfg.StateDir, "data") }

// dependencyCache is the shared dependency cache: --dependency-cache-dir or
// <state>/cache/deps.
func (ag *Agent) dependencyCache() string {
	if ag.cfg.DependencyCacheDir != "" {
		return ag.cfg.DependencyCacheDir
	}
	return filepath.Join(ag.cfg.StateDir, "cache", "deps")
}

// dependencies is the hello's dependency configuration; nil while the
// operator's switch is off.
func (ag *Agent) dependencies() *workerproto.Dependencies {
	if !ag.cfg.DependencyFetch {
		return nil
	}
	return &workerproto.Dependencies{CacheRoot: ag.dependencyCache(), AgentStateDir: ag.cfg.StateDir, GoProxy: ag.cfg.GoProxy,
		GoSumDB: ag.cfg.GoSumDB, GoPrivate: ag.cfg.GoPrivate, GoNoProxy: ag.cfg.GoNoProxy, GoNoSumDB: ag.cfg.GoNoSumDB,
		ModuleTimeoutS: int(ag.cfg.DependencyTimeout / time.Second), TotalTimeoutS: int(ag.cfg.DependencyTotalTimeout / time.Second),
		MaxDownloadBytes: ag.cfg.DependencyMaxBytes, CacheQuotaBytes: ag.cfg.StorageQuota[quota.Cache], NpmRegistry: ag.cfg.NpmRegistry,
		PackageManagers: packageManagers(ag.cfg.PackageManagers), PipIndexURL: ag.cfg.PipIndexURL,
		MavenRepositoryURL: ag.cfg.MavenRepositoryURL}
}

// packageManagers are the configured package manager paths (nil when none).
func packageManagers(m map[string]string) map[string]string {
	var out map[string]string
	for name, p := range m {
		if p != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = p
		}
	}
	return out
}

func (ag *Agent) heartbeatInterval() time.Duration {
	if ag.cfg.HeartbeatInterval > 0 {
		return ag.cfg.HeartbeatInterval
	}
	if ag.ident != nil && ag.ident.HeartbeatSeconds > 0 {
		return time.Duration(ag.ident.HeartbeatSeconds) * time.Second
	}
	return nodeproto.HeartbeatSeconds * time.Second
}

func (ag *Agent) leaseDuration() time.Duration {
	if ag.cfg.LeaseDuration > 0 {
		return ag.cfg.LeaseDuration
	}
	if ag.ident != nil && ag.ident.LeaseSeconds > 0 {
		return time.Duration(ag.ident.LeaseSeconds) * time.Second
	}
	return nodeproto.LeaseSeconds * time.Second
}

func (ag *Agent) leaseMargin() time.Duration {
	if ag.cfg.LeaseMargin > 0 {
		return ag.cfg.LeaseMargin
	}
	return defaultMargin
}

// log writes one JSON line: code plus key/value pairs. Never pass secrets.
func (ag *Agent) log(level, code string, kv ...string) {
	m := map[string]string{"time": time.Now().UTC().Format(time.RFC3339Nano), "level": level, "code": code}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	ag.logMu.Lock()
	defer ag.logMu.Unlock()
	_, _ = ag.cfg.Log.Write(append(b, '\n'))
}

func (ag *Agent) kick() {
	select {
	case ag.kickCh <- struct{}{}:
	default:
	}
}

func (ag *Agent) heartbeatSoon() {
	select {
	case ag.hbNow <- struct{}{}:
	default:
	}
}

// Run executes the agent until ctx ends or the node is revoked.
func (ag *Agent) Run(ctx context.Context) error {
	if err := os.MkdirAll(ag.cfg.StateDir, 0700); err != nil {
		return &ExitError{ExitRuntime, "cannot create state dir"}
	}
	_ = os.Chmod(ag.cfg.StateDir, 0700)
	for _, d := range []string{ag.dataRoot(), filepath.Join(ag.cfg.StateDir, "workers")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			return &ExitError{ExitRuntime, "cannot create state dir"}
		}
	}
	// Exclusive ownership before reading or writing anything else in the
	// state dir: a second agent fails without touching journal or identity.
	unlock, err := lockStateDir(ag.cfg.StateDir)
	if err != nil {
		return &ExitError{ExitRuntime, "state dir is in use by another agent"}
	}
	defer unlock()
	if err := ag.loadOrEnroll(ctx); err != nil {
		return err
	}
	var j *Journal
	j, err = OpenJournal(filepath.Join(ag.cfg.StateDir, "journal.jsonl"))
	if err != nil {
		return &ExitError{ExitRuntime, "cannot open journal"}
	}
	if ag.cfg.RetentionOlderThan > 0 {
		j.ClosedKeep = ag.cfg.RetentionOlderThan
	}
	ag.journal = j
	defer j.Close()
	if ag.cache, err = openSnapshotCache(filepath.Join(ag.cfg.StateDir, "snapshots.jsonl")); err != nil {
		return &ExitError{ExitRuntime, "cannot open snapshot cache"}
	}
	// Reconcile before the first heartbeat: unfinished attempts become
	// cleanup reports; they are never re-run.
	ag.reconcileStartup()
	if err := j.Compact(); err != nil {
		ag.log("warn", "journal_compact_failed")
	}
	ag.spawner = newSpawner()
	ag.ctx, ag.cancel = context.WithCancel(context.Background())
	defer ag.cancel()
	if ag.cfg.Autoscale {
		// Zero workers at rest: learn the analysis capabilities from one
		// short-lived probe worker before the first heartbeat, so the
		// controller can see this node as capable without a running worker.
		ag.probe(ctx)
	}

	if ag.cfg.RetentionMode != RetentionOff {
		go ag.retentionLoop(ag.ctx)
	}
	// Before any work: after an unclean stop no project build cache is
	// trusted.
	ag.discardGoBuildCachesAfterUncleanStop()
	if ag.cfg.GoBuildCache {
		go ag.goBuildCacheLoop(ag.ctx)
	}
	revoked := false
	if err := ag.heartbeat(ctx); IsUnauthenticated(err) {
		revoked = true
	}
	hb := time.NewTicker(ag.heartbeatInterval())
	defer hb.Stop()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	drain := ag.cfg.Drain
	for !revoked {
		ag.reconcileWorkers(ctx)
		ag.claimIdle()
		ag.retryProbe(ctx)
		if ag.drained() {
			ag.log("info", "agent_drained")
			return ag.stopInOrder()
		}
		select {
		case <-ctx.Done():
			return ag.stopInOrder()
		case <-drain:
			drain = nil
			ag.beginDrain()
			ag.heartbeatSoon()
		case <-hb.C:
			if err := ag.heartbeat(ctx); IsUnauthenticated(err) {
				revoked = true
			}
		case <-ag.hbNow:
			if err := ag.heartbeat(ctx); IsUnauthenticated(err) {
				revoked = true
			}
		case <-ag.kickCh:
		case <-poll.C:
		}
	}
	ag.log("error", "node_revoked")
	_ = ag.shutdown()
	return &ExitError{ExitRevoked, "node revoked"}
}

// stopInOrder shuts the agent down and, when every attempt's cleanup was
// confirmed, records the orderly stop the next start reads (the build
// caches are then trusted).
func (ag *Agent) stopInOrder() error {
	err := ag.shutdown()
	if err == nil {
		ag.markGoBuildCacheCleanStop()
	}
	return err
}

var errStateLocked = errors.New("state dir locked")

// normalizeURL is the identity binding key of a controller URL.
func normalizeURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// checkOpenCodeLogin checks the shared OpenCode login flags: a mode the
// product knows, the directories it needs as absolute paths, and no key
// file or relay beside a login OpenCode keeps itself.
func checkOpenCodeLogin(cfg Config) error {
	switch cfg.ModelOpenCodeLogin {
	case "", executor.LoginManaged:
		if cfg.ModelOpenCodeDataDir != "" {
			return errors.New("--opencode-data-dir needs --opencode-login store")
		}
		return nil
	case executor.LoginStore:
		if !filepath.IsAbs(cfg.ModelOpenCodeDataDir) {
			return errors.New("--opencode-login store needs an absolute --opencode-data-dir")
		}
	case executor.LoginHome:
		if cfg.ModelOpenCodeDataDir != "" || !filepath.IsAbs(cfg.ModelOpenCodeHome) {
			return errors.New("--opencode-login home runs in the account's home and takes no --opencode-data-dir")
		}
	default:
		return errors.New("--opencode-login must be managed, store or home")
	}
	if cfg.ModelRelayFile != "" || cfg.ModelCredentialFile != "" {
		return errors.New("--opencode-login store or home uses the login OpenCode keeps: it is no alternative to --model-relay-file or --model-credential-file")
	}
	return nil
}

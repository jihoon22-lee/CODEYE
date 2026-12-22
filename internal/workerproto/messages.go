// Package workerproto defines the agent↔worker JSONL protocol
// (codeye-worker/0.1): one UTF-8 JSON object per line on the worker's stdin
// (agent→worker) and stdout (worker→agent). It holds no HTTP client and no
// credential: the worker never sees the node secret, DSN or tokens.
package workerproto

import (
	"encoding/json"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Protocol is the version string exchanged in hello/ready.
const Protocol = "codeye-worker/0.1"

// MaxLine bounds one encoded message (including the newline).
const MaxLine = 1 << 20

// Message types.
const (
	TypeHello          = "hello"
	TypeJob            = "job"
	TypeReply          = "reply"
	TypeStopNewTasks   = "stop_new_tasks"
	TypeCancel         = "cancel"
	TypeShutdown       = "shutdown"
	TypeReady          = "ready"
	TypeEvent          = "event"
	TypeArtifact       = "artifact"
	TypeIntent         = "intent"
	TypeProcessStarted = "process_started"
	TypeProcessEnded   = "process_ended"
	TypeComplete       = "complete"
	TypeIdle           = "idle"
	TypeLog            = "log"
	TypeReclaimCache   = "reclaim_cache"
)

// Reply error codes.
const (
	ErrStaleAttempt      = "stale_attempt"
	ErrConflict          = "conflict"
	ErrUnavailable       = "unavailable"
	ErrIntegrityMismatch = "integrity_mismatch"
	ErrInvalid           = "invalid"
)

// Intent kinds (§7): recorded before any child can exist.
const (
	IntentSourceAcquireStarted = "source_acquire_started"
	IntentSourceAcquireDone    = "source_acquire_done"
	IntentTaskExecStarted      = "task_exec_started"
)

// Cancel reasons.
const (
	CancelRunRequested = "run_cancel_requested"
	CancelLeaseLost    = "lease_lost"
	CancelShutdown     = "agent_shutdown"
)

// Header is common to every message.
type Header struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	ReplyTo string `json:"reply_to,omitempty"`
}

// Limits mirrors source.Limits on the wire.
type Limits struct {
	MaxFiles      int   `json:"max_files"`
	MaxFileBytes  int64 `json:"max_file_bytes"`
	MaxTotalBytes int64 `json:"max_total_bytes"`
	Retries       int   `json:"retries"`
}

// ModelRole is one review role's model settings on the wire
// (opencode.RoleSetting).
type ModelRole struct {
	Effort         string `json:"effort,omitempty"`
	Model          string `json:"model,omitempty"`
	OutputTokens   int    `json:"output_tokens,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	// Explore is the role's exploration switch; absent keeps the
	// model-wide one (Hello.ModelExplore).
	Explore *bool `json:"explore,omitempty"`
}

// ExploreBudget bounds one exploring model call on the wire (explore.Budget);
// a zero field takes its default.
type ExploreBudget struct {
	ToolCalls int `json:"tool_calls,omitempty"`
	Bytes     int `json:"bytes,omitempty"`
	ReadLines int `json:"read_lines,omitempty"`
	ReadBytes int `json:"read_bytes,omitempty"`
	Grace     int `json:"grace,omitempty"`
}

// Hello is the first agent→worker message.
type Hello struct {
	ModelExecutable string `json:"model_executable,omitempty"`
	// ReviewMaxCalls is the node operator's model call ceiling per review
	// attempt; 0 means the default (docs/REVIEW.md#모듈-단위-검토-분할).
	ReviewMaxCalls int `json:"review_max_calls,omitempty"`
	// ReviewParallel is how many independent review pairs of an attempt run
	// at once; 0 means one at a time (docs/REVIEW.md#호출-상한과-승인).
	ReviewParallel int `json:"review_parallel,omitempty"`
	// AnalyzerSlots is how many weight units of read-only analyzer tasks of
	// an attempt run at once (docs/EXECUTION.md#분석기-동시-실행); 0 means
	// one task at a time.
	AnalyzerSlots int `json:"analyzer_slots,omitempty"`
	// ReviewRequestBytes and ReviewOutputTokens are the node operator's
	// review request budget; 0 means the default (docs/REVIEW.md#요청-크기).
	ReviewRequestBytes int `json:"review_request_bytes,omitempty"`
	ReviewOutputTokens int `json:"review_output_tokens,omitempty"`
	// ModelName is PROVIDER/MODEL.
	ModelName      string `json:"model_name,omitempty"`
	ModelRelayFile string `json:"model_relay_file,omitempty"`
	// ModelCredentialFile is the file the worker reads the provider's API
	// key from at every model call (docs/REVIEW.md#모델-설정); the key itself
	// never travels in the hello.
	ModelCredentialFile string `json:"model_credential_file,omitempty"`
	ModelConfigFile     string `json:"model_config_file,omitempty"`
	// ModelSettings is present only on the native instance's local worker.
	ModelSettings *ModelSettings `json:"model_settings,omitempty"`
	// ModelTimeoutSeconds bounds one model call; 0 means the default (600).
	ModelTimeoutSeconds int `json:"model_timeout_seconds,omitempty"`
	// ModelEffort is the reasoning effort of every review call and
	// ModelRoles the per-role settings (codeye agent --model-effort,
	// --model-roles; docs/REVIEW.md#역할별-모델-설정); absent: no effort is
	// sent and every role uses the model-wide settings.
	ModelEffort string               `json:"model_effort,omitempty"`
	ModelRoles  map[string]ModelRole `json:"model_roles,omitempty"`
	// ModelExplore turns the read-only exploration of the exploring roles
	// on and ModelExploreBudget bounds each exploring call (codeye agent
	// --model-explore, --model-explore-budget;
	// docs/REVIEW.md#모델-직접-읽기); absent: no call explores.
	ModelExplore       bool           `json:"model_explore,omitempty"`
	ModelExploreBudget *ExploreBudget `json:"model_explore_budget,omitempty"`
	// ModelCopyUnused: ModelExecutable is not the service's verified copy
	// of OpenCode (docs/OPERATIONS.md#opencode-판-고정); review steps carry
	// opencode_copy_unused.
	ModelCopyUnused bool `json:"model_copy_unused,omitempty"`
	// ModelOpenCodeLogin is how the calls reach the provider's credential:
	// "store" or "home" use the service account's own OpenCode login
	// (agent.model.opencode_login, codeye agent --opencode-login), absent is
	// the managed mode. The worker has no host environment, so the agent
	// resolves the directories: ModelOpenCodeDataDir is the XDG data home of
	// "store" and ModelOpenCodeHome the account's home of "home"
	// (docs/REVIEW.md#opencode-로그인-방식). Paths, never a key.
	ModelOpenCodeLogin   string `json:"model_opencode_login,omitempty"`
	ModelOpenCodeDataDir string `json:"model_opencode_data_dir,omitempty"`
	ModelOpenCodeHome    string `json:"model_opencode_home,omitempty"`
	// ModelReviewOptions are the names of the review's comparison options
	// turned on, sorted (codeye agent --model-investigation-split and the
	// others; docs/REVIEW.md#조사-분리와-보충-후보); absent: all off.
	ModelReviewOptions []string `json:"model_review_options,omitempty"`
	// ModelReviewPath is the review path (codeye agent --model-review-path;
	// docs/REVIEW.md#검토-경로): excerpt or direct; absent: auto, the default.
	ModelReviewPath string `json:"model_review_path,omitempty"`
	// ModelRecheckStaticOff turns off the direct path's recheck of the
	// static analysis results (codeye agent --model-recheck-static-off;
	// docs/REVIEW.md#정적-분석-결과-다시-확인); absent: on.
	ModelRecheckStaticOff bool `json:"model_recheck_static_off,omitempty"`
	// GitCredentialFile is the file the worker reads a Git host token from
	// for one fetch of that host (the service's GitHub token,
	// docs/GITHUB.md); the token never travels in the hello, and analyzers
	// and the model never see it.
	GitCredentialFile string `json:"git_credential_file,omitempty"`
	Header
	Protocol      string `json:"protocol"`
	WorkerID      string `json:"worker_id"`
	DataRoot      string `json:"data_root"`
	ScratchRoot   string `json:"scratch_root"`
	Limits        Limits `json:"limits"`
	GitExecutable string `json:"git_executable"`
	GoExecutable  string `json:"go_executable"`
	GoModCache    string `json:"go_mod_cache"`
	// GoBuildCacheRoot keeps the Go analyzers' build and Staticcheck caches
	// of each project between attempts (<root>/<project>/<tools>, A105);
	// absent: one cache per attempt in its scratch.
	GoBuildCacheRoot string `json:"go_build_cache_root,omitempty"`
	// TestTempRoot is a short per-worker directory for the home and temp of
	// test commands, so that UNIX socket paths below it fit; absent: the
	// task scratch.
	TestTempRoot string `json:"test_temp_root,omitempty"`
	// ReclaimCache: the agent answers reclaim_cache (ReclaimCache). A worker
	// sends it only then: an agent from before the message treats an
	// unknown message as a protocol error and stops the worker, and the
	// worker binary at the agent's executable path can be newer than the
	// running agent after an in-place upgrade.
	ReclaimCache bool `json:"reclaim_cache,omitempty"`
	// AnalyzerTools are operator analyzer tool paths by tool name and the
	// shared toolchain paths under their reserved names (node, docs/ANALYZERS.md
	// §2.4); absent when none is configured.
	AnalyzerTools map[string]string `json:"analyzer_tools,omitempty"`
	// TestPackageManagers carries the operator's npm and Python paths even
	// when dependency fetching is off.
	TestPackageManagers map[string]string `json:"test_package_managers,omitempty"`
	Tests               *TestSettings     `json:"tests,omitempty"`
	// BrowserExecutable is the operator's Chromium for the isolated space
	// ("" = look for one). AccountHome is the service account's home, which
	// the space keeps out of sight: the worker's own HOME is a scratch
	// directory.
	BrowserExecutable    string `json:"browser_executable,omitempty"`
	AccountHome          string `json:"account_home,omitempty"`
	ToolPath             string `json:"tool_path"`
	JavaClasspathCatalog string `json:"java_classpath_catalog,omitempty"`
	LeaseMarginSeconds   int    `json:"lease_margin_seconds"`

	// AdvertiseWithoutBaseline: advertise the analysis capability even when no
	// baseline analyzer is usable; its tasks end unsupported (the service).
	AdvertiseWithoutBaseline bool `json:"advertise_without_baseline,omitempty"`

	// Offline is the node operator's offline mode (codeye agent --offline,
	// docs/OPERATIONS.md#오프라인-모드): no built-in public registry, checksum
	// database or model endpoint is used.
	Offline bool `json:"offline,omitempty"`
	// CABundle is the PEM file the processes that reach a registry, a Git
	// host or the model endpoint trust (--ca-bundle).
	CABundle string `json:"ca_bundle,omitempty"`

	// Dependencies is the node operator's dependency fetch configuration
	// (--dependency-fetch and its options, docs/ARCHITECTURE.md#의존성-준비);
	// absent when the operator did not turn fetching on.
	Dependencies *Dependencies `json:"dependencies,omitempty"`
}

// TestSettings are node operator settings for the isolated test runners.
type TestSettings struct {
	GoRun           string `json:"go_run,omitempty"`
	GoRace          bool   `json:"go_race,omitempty"`
	MavenRepository string `json:"maven_repository,omitempty"`
	GradleHome      string `json:"gradle_home,omitempty"`
}

// ModelSettings names the trusted host settings a managed worker reloads at the
// beginning of a review attempt. These fields carry paths, never key values.
type ModelSettings struct {
	InstancePath   string `json:"instance_path"`
	StateDir       string `json:"state_dir"`
	Home           string `json:"home,omitempty"`
	Executable     string `json:"executable,omitempty"`
	OpenCodeConfig string `json:"opencode_config,omitempty"`
	OpenCodeAuth   string `json:"opencode_auth,omitempty"`
	// OpenCodeDataHome is the XDG data home of the service account's
	// OpenCode, as the agent resolved it (the default of the store login).
	OpenCodeDataHome string `json:"opencode_data_home,omitempty"`
}

// Dependencies configures the dependency tasks of a worker.
type Dependencies struct {
	// CacheRoot is the absolute shared dependency cache.
	CacheRoot string `json:"cache_root"`
	// AgentStateDir locates the rest of the cache storage area for the
	// quota check.
	AgentStateDir string `json:"agent_state_dir"`
	// GoProxy is the registry part of GOPROXY ("" = proxy.golang.org);
	// GoSumDB, GoPrivate, GoNoProxy and GoNoSumDB are the operator's GOSUMDB,
	// GOPRIVATE, GONOPROXY and GONOSUMDB ("" = Go's defaults).
	GoProxy          string `json:"go_proxy,omitempty"`
	GoSumDB          string `json:"go_sumdb,omitempty"`
	GoPrivate        string `json:"go_private,omitempty"`
	GoNoProxy        string `json:"go_noproxy,omitempty"`
	GoNoSumDB        string `json:"go_nosumdb,omitempty"`
	ModuleTimeoutS   int    `json:"module_timeout_s"`
	TotalTimeoutS    int    `json:"total_timeout_s"`
	MaxDownloadBytes int64  `json:"max_download_bytes"`
	// CacheQuotaBytes is the cache storage area limit (0 = none).
	CacheQuotaBytes int64 `json:"cache_quota_bytes"`
	// NpmRegistry is the registry URL of npm, pnpm and yarn ("" = npm's,
	// or yarn's for yarn).
	NpmRegistry string `json:"npm_registry,omitempty"`

	// PackageManagers are the operator's package manager paths by flag name
	// (deps.ManagerFlags: npm, pnpm, python, uv, yarn); a fetcher without its manager
	// ends package_manager_not_configured.
	PackageManagers map[string]string `json:"package_managers,omitempty"`
	// PipIndexURL is the Python package index (--pip-index-url, "" = PyPI).
	PipIndexURL string `json:"pip_index_url,omitempty"`
	// MavenRepositoryURL is the Maven repository of the Java dependency
	// task (--maven-repository-url, "" = Maven Central).
	MavenRepositoryURL string `json:"maven_repository_url,omitempty"`
}

// AttemptRef identifies the attempt a message belongs to.
type AttemptRef struct {
	ID    string `json:"id"`
	RunID string `json:"run_id"`
	Epoch int64  `json:"epoch"`
}

// JobSource is the source the agent resolved from its private mapping.
type JobSource struct {
	Kind          string `json:"kind"` // local | git
	ApprovedRoot  string `json:"approved_root,omitempty"`
	RelativePath  string `json:"relative_path,omitempty"`
	RepositoryURL string `json:"repository_url,omitempty"`
	Branch        string `json:"branch,omitempty"`
	AllowedHost   string `json:"allowed_host,omitempty"`
	// AllowedLocalRoot lets a Git source be a file:// repository under this
	// directory. Only test builds (codeye_fixture) set it.
	AllowedLocalRoot string `json:"allowed_local_root,omitempty"`
	// ProtectedDirs: a local project folder that contains or lies inside
	// one of these is refused before acquisition (the service: the state
	// and backup directories).
	ProtectedDirs []string `json:"protected_dirs,omitempty"`
	// CredentialKind "personal": this fetch must use the project owner's
	// personal token (A128) from CredentialFile, the owner's token file on
	// the service machine, and nothing else. CredentialFile is "" when this
	// agent cannot read personal tokens; the fetch then fails with
	// personal_token_not_available_on_node. Both are empty for every other
	// fetch, which reads the hello's GitCredentialFile as before.
	CredentialKind string `json:"credential_kind,omitempty"`
	CredentialFile string `json:"credential_file,omitempty"`
}

// CredentialPersonal is JobSource.CredentialKind of a personal-token fetch.
const CredentialPersonal = "personal"

// JobSnapshot pins a retry to a cached snapshot. Root is "" when the agent
// has no cached copy (the worker then fails with snapshot_unavailable).
type JobSnapshot struct {
	ID             string `json:"id"`
	ManifestDigest string `json:"manifest_digest"`
	Root           string `json:"root"`
}

// Job hands one claimed attempt to the worker.
type Job struct {
	// AllowModelReview: the job's source may be sent to the configured
	// model (the operator's per-root grant, or the project's choice under
	// --project-analysis-policy).
	AllowModelReview bool `json:"allow_model_review,omitempty"`
	// AllowRepositoryCode is the repository-code grant for the job
	// (docs/ANALYZERS.md#저장소-코드-실행-허가): the operator's per-root grant, or the project's
	// choice under --project-analysis-policy. Absent means not granted.
	AllowRepositoryCode bool `json:"allow_repository_code,omitempty"`
	// AllowDependencyFetch: the dependency tasks may fetch this job's
	// third-party dependencies (the operator's --dependency-fetch and the
	// project's fetch_dependencies choice). Absent means no fetching.
	AllowDependencyFetch bool `json:"allow_dependency_fetch,omitempty"`
	// ModelReviewWithheld and RepositoryCodeWithheld: the project chose the
	// model or its build scripts and the node allows them, but the service
	// does not offer them to the project's owner (the administrator's
	// switches); the tasks record their own reason for it.
	ModelReviewWithheld    bool `json:"model_review_withheld,omitempty"`
	RepositoryCodeWithheld bool `json:"repository_code_withheld,omitempty"`
	// RepositoryCodeFromFork: the project chose its build scripts and the
	// node allows them, but the run is of a pull request whose head is in
	// another repository (a fork): code nobody on the project wrote does not
	// run (docs/DECISIONS.md A157). The tasks record their own reason.
	RepositoryCodeFromFork bool `json:"repository_code_from_fork,omitempty"`
	// IgnoreRepositorySettings: the project's ignore_repository_settings
	// choice. The worker reads the repository's settings file and applies
	// none of it (docs/DECISIONS.md A114, 7). Absent means apply.
	IgnoreRepositorySettings bool `json:"ignore_repository_settings,omitempty"`
	// RepositorySettings: the controller reads the result manifest's
	// repository_settings record (nodeproto.Job). Without it the worker
	// neither reads nor applies the settings file and records nothing,
	// exactly as before the file existed.
	RepositorySettings bool `json:"repository_settings,omitempty"`
	// ToolSettings: the controller reads the result manifest's
	// tool_settings record (nodeproto.Job). Without it the worker reads no
	// analyzer configuration file and records nothing.
	ToolSettings bool `json:"tool_settings,omitempty"`
	// ToolOptions: the controller reads the options of the tool_settings
	// record (its options edition) and the observation fact extra_option
	// (nodeproto.Job). Without it the worker records neither.
	ToolOptions bool `json:"tool_options,omitempty"`
	// LimitStops: the controller reads the result manifest's
	// stopped_at_limit mark (nodeproto.Job). Without it the worker ignores
	// TaskResult.StoppedAtLimit: a task with a process its call ended at a
	// limit fails with handler_error and nothing is marked.
	LimitStops bool `json:"limit_stops,omitempty"`
	// SessionCapStops: the controller reads a session-role call recorded
	// with the outcome model_step_output_cap and a recheck run's third try
	// (nodeproto.Job, A196). Without it the worker records such a call as
	// model_output_incomplete and reads it as before.
	SessionCapStops bool `json:"session_cap_stops,omitempty"`
	// StageProgress: the controller reads which conversation a stage holds
	// and what its record says became of it (nodeproto.Job, A219). Without
	// it the worker sends neither.
	StageProgress bool `json:"stage_progress,omitempty"`
	// ExcludedModules: the controller reads the repository_settings
	// record's excluded_modules (nodeproto.Job, A219). Without it the
	// worker leaves the modules out of the plan and out of the record.
	ExcludedModules bool `json:"excluded_modules,omitempty"`

	Header
	Attempt   AttemptRef      `json:"attempt"`
	Profile   string          `json:"profile"`
	Scope     json.RawMessage `json:"scope"`
	Resources json.RawMessage `json:"resources"`
	Source    JobSource       `json:"source"`
	Snapshot  *JobSnapshot    `json:"snapshot"`
	// RunVersion is the run version after claim (expected_version of the first
	// run_advance).
	RunVersion int64 `json:"run_version"`
	// PullRequest is the pull request of a Git job (nodeproto.Job).
	PullRequest *domain.PullRequestJob `json:"pull_request,omitempty"`
	// SourceExcerptEditions are the excerpt editions the controller reads
	// (nodeproto.Job); absent when the controller did not say.
	SourceExcerptEditions []string `json:"source_excerpt_editions,omitempty"`
	// ProjectID names the node's Go build cache of the project
	// (nodeproto.Job, A105); absent from older controllers.
	ProjectID string `json:"project_id,omitempty"`
	// GoBuildCacheRefused, when set, is why the agent does not let this
	// attempt use the project's Go build cache (analysis.BuildCacheAreaFull
	// or BuildCacheDiskLow): its Go analyzers share a cache of the attempt
	// and the manifest records the reason.
	GoBuildCacheRefused string `json:"go_build_cache_refused,omitempty"`
}

// ReplyError carries a stable code only.
type ReplyError struct {
	Code string `json:"code"`
}

// Reply answers a request message.
type Reply struct {
	Header
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ReplyError     `json:"error,omitempty"`
}

// StopNewTasks asks the worker to start no further task.
type StopNewTasks struct {
	Header
	Reason string `json:"reason"`
}

// Cancel asks the worker to cancel the running attempt.
type Cancel struct {
	Header
	Reason string `json:"reason"`
}

// Shutdown asks an idle worker to exit.
type Shutdown struct {
	Header
}

// HandlerInfo is advertised in ready.
type HandlerInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Capability string `json:"capability"`
}

// Ready is the worker's answer to hello.
type Ready struct {
	Header
	Protocol string        `json:"protocol"`
	PID      int           `json:"pid"`
	Handlers []HandlerInfo `json:"handlers"`
}

// Event is forwarded by the agent to POST /attempts/{id}/events.
type Event struct {
	Header
	AttemptID     string          `json:"attempt_id"`
	Epoch         int64           `json:"epoch"`
	ClientEventID string          `json:"client_event_id"`
	Kind          string          `json:"kind"`
	Payload       json.RawMessage `json:"payload"`
	// SnapshotRoot is IPC-only (snapshot_fixed): the local snapshot root the
	// agent records in its private cache. It is never sent to the server.
	SnapshotRoot string `json:"snapshot_root,omitempty"`
}

// Artifact asks the agent to upload a file.
type Artifact struct {
	Header
	AttemptID        string `json:"attempt_id"`
	Epoch            int64  `json:"epoch"`
	ClientArtifactID string `json:"client_artifact_id"`
	Path             string `json:"path"`
	Role             string `json:"role"`
	MediaType        string `json:"media_type"`
	SHA256           string `json:"sha256"`
	SizeBytes        int64  `json:"size_bytes"`
}

// Intent is journaled before a step that may create unidentified children.
type Intent struct {
	Header
	AttemptID string `json:"attempt_id"`
	Epoch     int64  `json:"epoch"`
	Kind      string `json:"kind"`
	TaskKey   string `json:"task_key,omitempty"`
	Ordinal   int    `json:"ordinal,omitempty"`
	Result    string `json:"result,omitempty"`
}

// ProcessStarted is sent from executor OnStarted.
type ProcessStarted struct {
	Header
	AttemptID   string `json:"attempt_id"`
	Epoch       int64  `json:"epoch"`
	TaskKey     string `json:"task_key"`
	Ordinal     int    `json:"ordinal"`
	PID         int    `json:"pid"`
	StartTime   uint64 `json:"start_time"`
	PGID        int    `json:"pgid"`
	Containment string `json:"containment"`
}

// ProcessEnded is sent after executor.Run returned.
type ProcessEnded struct {
	Header
	AttemptID      string `json:"attempt_id"`
	Epoch          int64  `json:"epoch"`
	TaskKey        string `json:"task_key"`
	Ordinal        int    `json:"ordinal"`
	PID            int    `json:"pid"`
	StartTime      uint64 `json:"start_time"`
	Cleanup        string `json:"cleanup"`
	LeftoverKilled bool   `json:"leftover_killed"`
	// CleanupNotes are the executor's codes for why cleanup is uncertain
	// (nodeproto.ValidCleanupNote); empty when it is confirmed.
	CleanupNotes []string `json:"cleanup_notes,omitempty"`
}

// Complete ends the attempt.
type Complete struct {
	Header
	AttemptID                    string  `json:"attempt_id"`
	Epoch                        int64   `json:"epoch"`
	Outcome                      string  `json:"outcome"`
	CleanupState                 string  `json:"cleanup_state"`
	ResultManifestClientArtifact *string `json:"result_manifest_client_artifact_id"`
	Reason                       *string `json:"reason"`
	CleanupMethod                string  `json:"cleanup_method"`
}

// Idle says the worker is free for the next claim.
type Idle struct {
	Header
}

// ReclaimCache asks the agent to free at least Bytes of the node's cache
// storage area by removing project Go build caches no attempt uses (a
// dependency fetch short of room). The reply's result is ReclaimResult.
type ReclaimCache struct {
	Header
	AttemptID string `json:"attempt_id"`
	Epoch     int64  `json:"epoch"`
	Bytes     int64  `json:"bytes"`
}

// ReclaimResult is the bytes the agent freed.
type ReclaimResult struct {
	Freed int64 `json:"freed"`
}

// Log is a bounded diagnostic line without secrets.
type Log struct {
	Header
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// newByType returns a zero message for strict decoding.
func newByType(t string) any {
	switch t {
	case TypeHello:
		return &Hello{}
	case TypeJob:
		return &Job{}
	case TypeReply:
		return &Reply{}
	case TypeStopNewTasks:
		return &StopNewTasks{}
	case TypeCancel:
		return &Cancel{}
	case TypeShutdown:
		return &Shutdown{}
	case TypeReady:
		return &Ready{}
	case TypeEvent:
		return &Event{}
	case TypeArtifact:
		return &Artifact{}
	case TypeIntent:
		return &Intent{}
	case TypeProcessStarted:
		return &ProcessStarted{}
	case TypeProcessEnded:
		return &ProcessEnded{}
	case TypeComplete:
		return &Complete{}
	case TypeIdle:
		return &Idle{}
	case TypeLog:
		return &Log{}
	case TypeReclaimCache:
		return &ReclaimCache{}
	}
	return nil
}

// header returns the embedded header of a message pointer.
func header(m any) *Header {
	switch v := m.(type) {
	case *Hello:
		return &v.Header
	case *Job:
		return &v.Header
	case *Reply:
		return &v.Header
	case *StopNewTasks:
		return &v.Header
	case *Cancel:
		return &v.Header
	case *Shutdown:
		return &v.Header
	case *Ready:
		return &v.Header
	case *Event:
		return &v.Header
	case *Artifact:
		return &v.Header
	case *Intent:
		return &v.Header
	case *ProcessStarted:
		return &v.Header
	case *ProcessEnded:
		return &v.Header
	case *Complete:
		return &v.Header
	case *Idle:
		return &v.Header
	case *Log:
		return &v.Header
	case *ReclaimCache:
		return &v.Header
	}
	return nil
}

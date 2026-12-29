// Package nodeproto defines the JSON wire types of the CODEYE node protocol
// (protocol "0.1"): enrollment, node heartbeat, claim, attempt heartbeat,
// attempt events, artifact upload, completion and cleanup reports.
//
// It is shared by the controller (internal/httpapi node routes) and the node
// agent HTTP client. It imports only the standard library and internal/domain;
// it must never import storage, migrations or a database driver (the node
// never touches the database).
package nodeproto

import (
	"regexp"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// ProtocolVersion is the only node protocol version this build speaks.
const ProtocolVersion = "0.1"

// Timing defaults the controller announces at enrollment.
const (
	HeartbeatSeconds = 5
	// LeaseSeconds is how long an attempt stays with its node without a
	// renewal. An analysis runs for hours, and a machine short of memory can
	// stop answering for a minute, so the lease outlasts such a stall.
	LeaseSeconds = 180
	// NodeStaleSeconds: a node whose last heartbeat is older than this gets no
	// new claims (waiting_reason node_stale).
	NodeStaleSeconds = 20
)

// Request/response headers used by node routes.
const (
	HeaderIdempotencyKey = "Idempotency-Key"
	HeaderWorkerID       = "X-CODEYE-Worker-ID"
	HeaderLeaseEpoch     = "X-CODEYE-Lease-Epoch"
	HeaderArtifactRole   = "X-CODEYE-Artifact-Role"
	HeaderContentSHA256  = "X-Content-SHA256"
)

// MaxArtifactBytes is the largest single artifact upload.
const MaxArtifactBytes = 64 << 20

// Error codes of the node protocol (error envelope).
const (
	CodeNodeUnauthenticated = "NODE_UNAUTHENTICATED" // 401
	CodeStaleAttempt        = "STALE_ATTEMPT"        // 409
	CodeIntegrityMismatch   = "INTEGRITY_MISMATCH"   // 422
	CodeProtocolUnsupported = "PROTOCOL_UNSUPPORTED" // 422
)

// --- enrollment ------------------------------------------------------------

// EnrollRequest is POST /api/v1/nodes/enroll (no bearer).
type EnrollRequest struct {
	EnrollmentToken string `json:"enrollment_token"`
	Name            string `json:"name"`
	ProtocolVersion string `json:"protocol_version"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
}

// EnrollResponse is the 201 body. NodeSecret is returned exactly once.
type EnrollResponse struct {
	NodeID           string `json:"node_id"`
	NodeSecret       string `json:"node_secret"`
	PoolID           string `json:"pool_id"`
	HeartbeatSeconds int    `json:"heartbeat_seconds"`
	LeaseSeconds     int    `json:"lease_seconds"`
}

// --- node heartbeat --------------------------------------------------------

// Worker states an agent may report.
const (
	WorkerStarting = "starting"
	WorkerIdle     = "idle"
	WorkerBusy     = "busy"
	WorkerDraining = "draining"
	WorkerStopped  = "stopped"
	WorkerFailed   = "failed"
)

// ObservedWorker is one worker process the agent supervises.
type ObservedWorker struct {
	ID        string  `json:"id"`
	State     string  `json:"state"`
	AttemptID *string `json:"attempt_id"`
}

// Capacity is what the node reports as available. Units are bytes.
type Capacity struct {
	CPUCores             float64 `json:"cpu_cores"`
	MemoryAvailableBytes int64   `json:"memory_available_bytes"`
	DiskAvailableBytes   int64   `json:"disk_available_bytes"`
}

// Cleanup states and verification methods.
const (
	CleanupConfirmed = "confirmed"
	CleanupUncertain = "uncertain"

	MethodProcessGroupEmpty = "process_group_empty"
	MethodJobObjectClosed   = "job_object_closed"
	MethodNoProcessStarted  = "no_process_started"
)

// CleanupReport tells the controller the real cleanup result of an attempt.
type CleanupReport struct {
	AttemptID    string    `json:"attempt_id"`
	WorkerID     string    `json:"worker_id"`
	LeaseEpoch   int64     `json:"lease_epoch"`
	CleanupState string    `json:"cleanup_state"`
	Method       string    `json:"method"`
	VerifiedAt   time.Time `json:"verified_at"`
}

// NodeHeartbeatRequest is POST /api/v1/nodes/{node_id}/heartbeat.
type NodeHeartbeatRequest struct {
	ProtocolVersion     string           `json:"protocol_version"`
	ObservedWorkers     []ObservedWorker `json:"observed_workers"`
	Capacity            Capacity         `json:"capacity"`
	Capabilities        []string         `json:"capabilities"`
	LastCommandSequence int64            `json:"last_command_sequence"`
	CleanupReports      []CleanupReport  `json:"cleanup_reports"`
	// WorkerScaling (optional) is ScalingStatic (absent: the agent keeps
	// its own --workers N) or ScalingController (the agent starts and stops
	// workers only on controller commands). Static agents omit it, so their
	// heartbeat bytes are unchanged.
	WorkerScaling string `json:"worker_scaling,omitempty"`
	// MaxWorkers is the agent's local hard worker cap; required with
	// ScalingController, absent otherwise.
	MaxWorkers int `json:"max_workers,omitempty"`
	// StorageQuotaExceeded (optional) lists the node storage areas
	// (snapshot, workspace, cache, logs) at or over the operator's limit. The
	// controller then creates no new attempt on this node. Agents without a
	// quota omit it, so their heartbeat bytes are unchanged.
	StorageQuotaExceeded []string `json:"storage_quota_exceeded,omitempty"`
	// OperatorRecoveryResults (optional) answer OperatorRecoveries the
	// controller offered in an earlier response (docs/EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길).
	// An agent sends the field only after a controller offered something,
	// so an older controller never receives it.
	OperatorRecoveryResults []OperatorRecoveryResult `json:"operator_recovery_results,omitempty"`
}

// Worker scaling modes (heartbeat worker_scaling).
const (
	ScalingStatic     = "static"
	ScalingController = "controller"
	// MaxNodeWorkers bounds a controller-scaled node's reported max_workers.
	MaxNodeWorkers = 64
)

// Command kinds. cancel_attempt is derived from run cancellation;
// start_worker/drain_worker/stop_worker are issued by the autoscaler only
// to nodes that declared ScalingController. drain_worker lets a busy worker
// finish its attempt and then exit; stop_worker is sent only for idle workers.
const (
	CommandCancelAttempt = "cancel_attempt"
	CommandStartWorker   = "start_worker"
	CommandDrainWorker   = "drain_worker"
	CommandStopWorker    = "stop_worker"
)

// Command is a desired-state instruction. Sequence is per node and strictly
// increasing in commit order; the agent dedupes by CommandID.
type Command struct {
	CommandID string  `json:"command_id"`
	Sequence  int64   `json:"sequence"`
	Kind      string  `json:"kind"`
	WorkerID  *string `json:"worker_id"`
	AttemptID *string `json:"attempt_id"`
}

// CleanupResult answers one CleanupReport. Code is null when accepted.
type CleanupResult struct {
	AttemptID string  `json:"attempt_id"`
	Accepted  bool    `json:"accepted"`
	Code      *string `json:"code"`
}

// Node states of an operator recovery confirmation (the
// OperatorRecoveryResult state, and the controller's record of it).
const (
	// RecoveryPending: offered or not yet offered, no answer from the node.
	RecoveryPending = "pending"
	// RecoveryAcknowledged: the node wrote the confirmation to its journal;
	// the attempt no longer keeps its working copy.
	RecoveryAcknowledged = "acknowledged"
	// RecoveryProcessesAlive: a process the journal recorded for the attempt
	// is still alive. The node keeps protecting the attempt and the
	// controller offers the confirmation again.
	RecoveryProcessesAlive = "recovery_processes_alive"
	// RecoveryUnverifiable: the node cannot tell whether the recorded
	// processes are gone (an unsupported platform, an unreadable process
	// table). Protection stays; the controller offers it again.
	RecoveryUnverifiable = "unverifiable"
	// RecoveryRejected: the node refused it (Code says why); not offered
	// again.
	RecoveryRejected = "rejected"
)

// Codes of an operator recovery answer (OperatorRecoveryResult.Code): the
// rejection codes of state rejected (final), and RecoveryNotFinished and
// RecoveryJournalFailed of state unverifiable (offered again).
const (
	RecoveryUnknownAttempt = "unknown_attempt"
	RecoveryNodeMismatch   = "node_mismatch"
	RecoveryWorkerMismatch = "worker_mismatch"
	RecoveryEpochMismatch  = "epoch_mismatch"
	RecoveryNotFinished    = "attempt_not_finished"
	RecoveryJournalFailed  = "journal_write_failed"
	// Why the node cannot verify an attempt on its own (state unverifiable):
	// the journal has a task start without a process identity, a source
	// acquisition that never finished, a torn tail, nothing recorded that
	// could be checked, or a process group that cannot be listed.
	RecoveryIdentityMissing     = "process_identity_missing"
	RecoverySourceOpen          = "source_open"
	RecoveryJournalTorn         = "journal_torn"
	RecoveryNothingToCheck      = "nothing_to_check"
	RecoveryGroupNotCheckable   = "group_not_checkable"
	RecoveryIdentityUnsupported = "process_identity_unsupported"
	RecoveryProcessTableFailed  = "process_table_unreadable"
)

// How the node checked the attempt's processes before it closed the attempt
// (OperatorRecoveryResult.Verification).
const (
	// VerifiedIdentityAndGroup: every recorded process identity (pid and
	// start time) is gone and no process is left in its process group.
	VerifiedIdentityAndGroup = "identity_and_group"
	// VerifiedIdentityWindowsJob (Windows): every recorded identity (the
	// worker's and each task's) is gone. The job object a task ran in belongs
	// to the agent that started it and cannot be listed afterwards, so its
	// descendants were not looked at.
	VerifiedIdentityWindowsJob = "identity_windows_job"
	// VerifiedOperatorAsserted: the operator stated on the node itself
	// (codeye cleanup --close-recovered-attempt --operator-checked) that they
	// checked by hand what the node could not verify.
	VerifiedOperatorAsserted = "operator_asserted"
	// VerifiedAlreadyConfirmed: the node's own cleanup confirmation or an
	// earlier operator confirmation had already closed the attempt.
	VerifiedAlreadyConfirmed = "already_confirmed"
)

// MaxOperatorRecoveries bounds the offers of one heartbeat response and the
// results of one heartbeat request.
const MaxOperatorRecoveries = 100

// OperatorRecovery is an operator's confirmation of a recovery_required
// attempt, offered to the node that ran it until the node answers. The node
// accepts it only for an attempt it ran: NodeID, WorkerID and LeaseEpoch
// must equal what its identity and journal record.
type OperatorRecovery struct {
	AttemptID   string    `json:"attempt_id"`
	NodeID      string    `json:"node_id"`
	WorkerID    string    `json:"worker_id"`
	LeaseEpoch  int64     `json:"lease_epoch"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

// OperatorRecoveryResult is the node's answer to one OperatorRecovery.
// ProcessesAlive counts the recorded processes (or members of their
// process groups) found alive when State is RecoveryProcessesAlive.
type OperatorRecoveryResult struct {
	AttemptID      string `json:"attempt_id"`
	State          string `json:"state"`
	Code           string `json:"code,omitempty"`
	Verification   string `json:"verification,omitempty"`
	ProcessesAlive int    `json:"processes_alive,omitempty"`
}

// NodeHeartbeatResponse is the 200 body. OperatorRecoveries is absent from
// older controllers and when nothing awaits the node; an older agent ignores
// the field.
type NodeHeartbeatResponse struct {
	ServerTime         time.Time          `json:"server_time"`
	Commands           []Command          `json:"commands"`
	CleanupResults     []CleanupResult    `json:"cleanup_results"`
	OperatorRecoveries []OperatorRecovery `json:"operator_recoveries,omitempty"`
}

// --- claim -----------------------------------------------------------------

// ClaimRequest is POST /api/v1/nodes/{node_id}/claims with header Idempotency-Key.
type ClaimRequest struct {
	WorkerID string `json:"worker_id"`
}

// Lease is the ownership the controller granted. RunVersion is the run's
// version right after the claim committed.
type Lease struct {
	RunID           string    `json:"run_id"`
	AttemptID       string    `json:"attempt_id"`
	WorkerID        string    `json:"worker_id"`
	LeaseEpoch      int64     `json:"lease_epoch"`
	ExpiresAt       time.Time `json:"expires_at"`
	ProjectRevision int64     `json:"project_revision"`
	SnapshotID      *string   `json:"snapshot_id"`
	RunVersion      int64     `json:"run_version"`
	// LeaseSeconds is the length of this lease and of each renewal. It counts
	// before the length announced at enrollment, which a node stored once.
	// Controllers that do not know the field omit it.
	LeaseSeconds int `json:"lease_seconds,omitempty"`
}

// JobSource is the declared source. For kind "local" SourceRootID and
// RelativePath are set (the agent maps the root ID to its own private path);
// RootPath, the root's server path, is sent only to a node that advertises
// ControllerSourcesCapability. For kind "git" only RepositoryURL, Branch and
// Host are set.
type JobSource struct {
	Kind          string `json:"kind"`
	SourceRootID  string `json:"source_root_id,omitempty"`
	RelativePath  string `json:"relative_path,omitempty"`
	RootPath      string `json:"root_path,omitempty"`
	RepositoryURL string `json:"repository_url,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Host          string `json:"host,omitempty"`
	// Credential is set only when the fetch must use the project owner's
	// personal token (A128); only a node advertising
	// UserGitCredentialsCapability receives it. It names the account whose
	// token file the agent hands to the worker; the token never travels.
	// Absent: the node's own Git credential file, as before.
	Credential *JobCredential `json:"credential,omitempty"`
}

// JobCredential names the token a fetch uses without carrying it.
type JobCredential struct {
	// Kind is CredentialPersonal.
	Kind string `json:"kind"`
	// UserID is the project owner whose personal token file holds the
	// host's token.
	UserID string `json:"user_id"`
}

// CredentialPersonal: the project owner's personal token.
const CredentialPersonal = "personal"

// JobSnapshot is set only for a retry of a run whose snapshot is already fixed.
// The worker must load it locally and must never re-acquire the source.
type JobSnapshot struct {
	ID             string  `json:"id"`
	ManifestDigest string  `json:"manifest_digest"`
	Kind           string  `json:"kind"`
	Consistency    string  `json:"consistency"`
	SourceSHA      *string `json:"source_sha"`
}

// AnalysisOffer says which of a project's analysis choices the service
// offers to its owner: administrators' projects get both; other users'
// projects follow the service switches.
type AnalysisOffer struct {
	ModelReview  bool `json:"model_review"`
	BuildScripts bool `json:"build_scripts"`
}

// Resources is the reservation the claim made for this attempt (admission
// bookkeeping, not an OS limit).
type Resources struct {
	CPUMillis   int64 `json:"cpu_millis"`
	MemoryBytes int64 `json:"memory_bytes"`
	DiskBytes   int64 `json:"disk_bytes"`
}

// Job is the work description of a lease.
type Job struct {
	Revision *domain.AnalysisRevision `json:"analysis_revision,omitempty"`
	Profile  string                   `json:"profile"`
	Scope    domain.Scope             `json:"scope"`
	// Analysis are the project's analysis choices (defaults applied). A node
	// started with --project-analysis-policy follows them; other nodes take
	// their per-source-root grants as the upper bound. Absent from older
	// controllers.
	Analysis  *domain.AnalysisChoices `json:"analysis,omitempty"`
	Source    JobSource               `json:"source"`
	Snapshot  *JobSnapshot            `json:"snapshot"`
	Resources Resources               `json:"resources"`
	// Offered is what the service lets the run use (an administrator's
	// run everything, another user's run the administrator's switches);
	// nil from older controllers means everything. A node never allows more
	// than its own configuration and the project's choices either.
	Offered *AnalysisOffer `json:"offered,omitempty"`
	// PullRequest is set only for a pull-request run of a Git source: the
	// worker fetches its head commit and reviews its changed files first
	// (docs/GITHUB.md). Absent for every other run.
	PullRequest *domain.PullRequestJob `json:"pull_request,omitempty"`
	// SourceExcerptEditions are the source-excerpts artifact editions the
	// controller's report builder reads (sourceexcerpt.ReadableEditions).
	// A worker writes the wide edition only when it is listed; absent from
	// older controllers, which read only the narrow editions.
	SourceExcerptEditions []string `json:"source_excerpt_editions,omitempty"`
	// ProjectID names the node's Go build cache of the project (A105). A
	// controller that sends it also accepts tasks[].build_cache in the
	// result manifest. Absent from older controllers: the node then keeps
	// one cache per attempt and records nothing.
	ProjectID string `json:"project_id,omitempty"`
	// RepositorySettings: the controller's report builder reads the result
	// manifest's repository_settings record (builder 34, A114). Only then
	// does a node read and apply the repository's settings file and record
	// it. Absent from older controllers, whose strict result manifest
	// decoder would refuse the record: the run is analysed as before.
	RepositorySettings bool `json:"repository_settings,omitempty"`
	// ToolSettings: the controller's report builder reads the result
	// manifest's tool_settings record (builder 36, A143). Only then does a
	// node read the repository's analyzer configuration files as data and
	// record them. Absent from older controllers, whose strict result
	// manifest decoder would refuse the record.
	ToolSettings bool `json:"tool_settings,omitempty"`
	// ToolOptions: the report builder also reads the options of the
	// tool_settings record (ESLint's type-checked sign, mypy's codes and
	// options, pyright's rules turned off) and the observation fact
	// extra_option (A177). Only then does a node record them. Absent from
	// older controllers, whose strict decoders would refuse both.
	ToolOptions bool `json:"tool_options,omitempty"`
	// LimitStops: the controller's report builder accepts a result
	// manifest execution marked stopped_at_limit, and a succeeded task
	// with such an execution (A195). Only then does a node let a handler's
	// process that its own call ended at a limit support a succeeded task.
	// Absent from older controllers, whose strict result manifest decoder
	// would refuse the mark: such a task fails as before.
	LimitStops bool `json:"limit_stops,omitempty"`
	// StageProgress: the controller reads task_progress events and the
	// record_status of a task_status event (A219). Only then does a node
	// send them. Absent from older controllers, which would refuse both:
	// a stage's progress is then its task's status alone.
	StageProgress bool `json:"stage_progress,omitempty"`
	// ExcludedModules: the controller's report builder reads the
	// repository_settings record's excluded_modules (A219). Only then does
	// a node write them. Absent from older controllers, whose strict result
	// manifest decoder would refuse the field.
	ExcludedModules bool `json:"excluded_modules,omitempty"`
}

// ClaimResponse is the 200 body. 204 (no body) means nothing claimable.
type ClaimResponse struct {
	Lease Lease `json:"lease"`
	Job   Job   `json:"job"`
}

// --- attempt heartbeat -----------------------------------------------------

// AttemptHeartbeatRequest is POST /api/v1/attempts/{attempt_id}/heartbeat.
type AttemptHeartbeatRequest struct {
	WorkerID   string `json:"worker_id"`
	LeaseEpoch int64  `json:"lease_epoch"`
}

// AttemptHeartbeatResponse is the 200 body.
type AttemptHeartbeatResponse struct {
	ExpiresAt       time.Time `json:"expires_at"`
	CancelRequested bool      `json:"cancel_requested"`
}

// --- attempt events --------------------------------------------------------

// Event kinds.
const (
	EventSnapshotFixed = "snapshot_fixed"
	EventTaskCreated   = "task_created"
	EventTaskStatus    = "task_status"
	EventTaskProgress  = "task_progress"
	EventRunAdvance    = "run_advance"
	// EventInputsIdentified reports the analysis inputs of an attempt after
	// source acquisition and before snapshot_fixed (InputsIdentifiedPayload).
	// A controller that predates it answers 4xx; the worker then analyses.
	EventInputsIdentified = "inputs_identified"
)

// InputsIdentifiedPayload is the worker's half of the analysis input key
// (docs/EXECUTION.md#입력이-같은-예약-실행의-생략): SourceDigest is the
// content digest of the acquired source (source.ContentDigest; no
// acquisition time), EnvironmentDigest the digest of everything on the node
// that can change the result (worker build, analyzer and toolchain versions,
// effective model and review settings, the job's analysis selections). Both
// are lowercase SHA-256 hex. Paths and credentials never travel.
type InputsIdentifiedPayload struct {
	SourceDigest      string `json:"source_digest"`
	EnvironmentDigest string `json:"environment_digest"`
}

// Input decisions of inputs_identified.
const (
	InputsAnalyse = "analyse"
	InputsSkip    = "skip"
)

// EventRequest is POST /api/v1/attempts/{attempt_id}/events. Payload is one
// of the *Payload types below, chosen by Kind. The same ClientEventID with the
// same canonical body replays the stored response; a different body is 409.
type EventRequest struct {
	WorkerID      string `json:"worker_id"`
	LeaseEpoch    int64  `json:"lease_epoch"`
	ClientEventID string `json:"client_event_id"`
	Kind          string `json:"kind"`
	Payload       any    `json:"payload"`
}

// SnapshotFixedPayload fixes the run input. ManifestArtifactID must be a
// finalized source_manifest artifact of this attempt whose sha256 equals
// ManifestDigest. kind/consistency: local/stable_copy_best_effort with
// SourceSHA null, or git/git_commit with SourceSHA 40|64 hex.
type SnapshotFixedPayload struct {
	ManifestDigest     string  `json:"manifest_digest"`
	Kind               string  `json:"kind"`
	Consistency        string  `json:"consistency"`
	SourceSHA          *string `json:"source_sha"`
	ManifestArtifactID string  `json:"manifest_artifact_id"`
}

// TaskCreatedPayload declares a task. Key is unique per run; on a retried run
// the same key returns the existing task (its current version). Stage is the
// optional display stage (domain.Stage, docs/ARCHITECTURE.md#표시-단계와-task-단계); workers may omit it
// and the task is stored without one. On key reuse an omitted stage keeps the
// stored one, a stage for a task stored without one is recorded once, and a
// different stage is a conflict. Weight is the optional estimate weight
// 1..1000 of the task for the weighted progress (undeclared counts as 1); it
// follows the same first-record rule as Stage. Controllers that predate the field reject
// it, so the controller is upgraded before the workers.
type TaskCreatedPayload struct {
	Key      string  `json:"key"`
	Required bool    `json:"required"`
	Stage    *string `json:"stage,omitempty"`
	Weight   *int    `json:"weight,omitempty"`
}

// TaskStatusPayload moves a task. ExpectedVersion is the task version.
// RecordStatus is what the record of an analysis stage says became of the
// stage (guide.Status*), which the task's own status does not: a stage that
// could not start the app ends as succeeded. Only a task that ended has one,
// and only a controller that sent Job.StageProgress reads it.
type TaskStatusPayload struct {
	TaskID          string  `json:"task_id"`
	ExpectedVersion int64   `json:"expected_version"`
	Status          string  `json:"status"`
	Reason          *string `json:"reason"`
	RecordStatus    *string `json:"record_status,omitempty"`
}

// ValidRecordStatus reports a state the record of an analysis stage can say
// the stage ended in (guide.Status*).
func ValidRecordStatus(s string) bool {
	switch s {
	case "done", "partial", "not_done", "not_applicable":
		return true
	}
	return false
}

// MaxConversations bounds TaskProgressPayload.Total.
const MaxConversations = 10000

// TaskProgressPayload says which of its conversations a running task holds
// now: number Number (from 1) of Total. It moves nothing: the task keeps its
// status and version.
type TaskProgressPayload struct {
	TaskID string `json:"task_id"`
	Number int    `json:"number"`
	Total  int    `json:"total"`
}

// RunAdvancePayload moves the run to running or finalizing. ExpectedVersion is
// optional: when set it must equal the current run version (409 otherwise).
type RunAdvancePayload struct {
	ExpectedVersion *int64 `json:"expected_version,omitempty"`
	Status          string `json:"status"`
}

// EventResponse is the 200 body. Sequence is the run event sequence and
// RunVersion the run version after the event. SnapshotID is set for
// snapshot_fixed, TaskID and Version (task version) for task_created and
// Version for task_status.
type EventResponse struct {
	Work       *WorkReceipt `json:"agent_work,omitempty"`
	Sequence   int64        `json:"sequence"`
	RunVersion int64        `json:"run_version"`
	SnapshotID *string      `json:"snapshot_id,omitempty"`
	TaskID     *string      `json:"task_id,omitempty"`
	Version    *int64       `json:"version,omitempty"`
	// InputsDecision (inputs_identified) is analyse or skip; on skip
	// BasisRunID is the run whose report still stands and the worker ends
	// the attempt with OutcomeSkipped.
	InputsDecision *string `json:"inputs_decision,omitempty"`
	BasisRunID     *string `json:"basis_run_id,omitempty"`
	// Checklist (snapshot_fixed) is the project's saved checklist the run
	// starts from, with the files that changed since the analysis that last
	// went through it. Absent when nothing is saved.
	Checklist *checklist.Saved `json:"checklist,omitempty"`
}

// --- artifacts -------------------------------------------------------------

// Artifact roles.
const (
	RoleSourceManifest = "source_manifest"
	RoleResultManifest = "result_manifest"
	RoleStdout         = "stdout"
	RoleStderr         = "stderr"
	RoleObservations   = "observations"
	RoleRawOutput      = "raw_output"
	RoleOther          = "other"
)

// ValidArtifactRole reports whether r is a known artifact role.
func ValidArtifactRole(r string) bool {
	switch r {
	case RoleSourceManifest, RoleResultManifest, RoleStdout, RoleStderr, RoleObservations, RoleRawOutput, RoleOther:
		return true
	}
	return false
}

// ArtifactResponse is the 201 body of
// PUT /api/v1/attempts/{attempt_id}/artifacts/{client_artifact_id}.
type ArtifactResponse struct {
	ArtifactID string `json:"artifact_id"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"size_bytes"`
	Finalized  bool   `json:"finalized"`
}

// --- completion and cleanup ------------------------------------------------

// Outcomes.
const (
	OutcomeSucceeded = "succeeded"
	OutcomePartial   = "partial"
	OutcomeFailed    = "failed"
	OutcomeCancelled = "cancelled"
	// OutcomeSkipped ends an attempt whose inputs_identified answer was skip
	// (reason inputs_unchanged); the run becomes skipped.
	OutcomeSkipped = "skipped"
)

// CompleteRequest is POST /api/v1/attempts/{attempt_id}/complete.
// ResultManifestID is required for succeeded/partial.
type CompleteRequest struct {
	WorkerID         string  `json:"worker_id"`
	LeaseEpoch       int64   `json:"lease_epoch"`
	Outcome          string  `json:"outcome"`
	CleanupState     string  `json:"cleanup_state"`
	ResultManifestID *string `json:"result_manifest_id"`
	Reason           *string `json:"reason"`
	// CleanupNotes say why cleanup_state is uncertain (closed codes,
	// at most MaxCleanupNotes); absent when it is confirmed or the agent
	// predates them.
	CleanupNotes []CleanupNote `json:"cleanup_notes,omitempty"`
}

// CleanupRequest is POST /api/v1/attempts/{attempt_id}/cleanup. Only
// cleanup_state "confirmed" is accepted.
type CleanupRequest struct {
	WorkerID     string    `json:"worker_id"`
	LeaseEpoch   int64     `json:"lease_epoch"`
	CleanupState string    `json:"cleanup_state"`
	Method       string    `json:"method"`
	VerifiedAt   time.Time `json:"verified_at"`
}

// RunAck is the 202 body of complete and cleanup.
type RunAck struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int64  `json:"version"`
	URL     string `json:"url"`
}

// --- reason codes ------------------------------------------------------------

// Run waiting reasons (GET /runs/{id} progress.waiting_reason for queued runs).
const (
	WaitingExecutionUnavailable = "execution_unavailable" // no enrolled, unrevoked node
	WaitingNodeStale            = "node_stale"
	WaitingNoCapableNode        = "no_capable_node"
	WaitingCapacityFull         = "capacity_full"
	WaitingSnapshotUnavailable  = "snapshot_unavailable"
	WaitingRequestUnavailable   = "request_unavailable" // run created before requests were stored, whose request body is unknown
	WaitingProjectLimit         = "project_limit"       // the project already runs project_max_running attempts
	WaitingPoolPaused           = "pool_paused"         // every capable node's pool has max_workers = 0
	// The project's owner keeps a personal token for its Git host and no
	// fresh node that reads personal tokens (the service machine's own
	// agent) is enrolled: the run waits for one.
	WaitingPersonalTokenNode = "personal_token_not_available_on_node"
	// A storage quota is reached (the artifact store, or a storage area
	// of every capable node that would otherwise have room).
	WaitingStorageQuotaExceeded = "storage_quota_exceeded"
)

// Completion/task reasons.
const (
	ReasonSnapshotUnavailable = "snapshot_unavailable"
	ReasonSourceUnavailable   = "source_unavailable"
	// ReasonSourceAuthRequired: the Git host serves the repository only
	// with credentials (private or nonexistent); none are sent.
	ReasonSourceAuthRequired = "source_auth_required"
	// Personal-token fetch failures (A128). None of them falls back to
	// the platform token or an anonymous fetch.
	// ReasonGitPersonalTokenRejected: the Git host refused the owner's
	// personal token (authentication failed); its stored state becomes
	// rejected.
	ReasonGitPersonalTokenRejected = "git_personal_token_rejected"
	// ReasonGitPersonalTokenNoAccess: the Git host took the token but does
	// not show the repository to its account (not found or forbidden).
	ReasonGitPersonalTokenNoAccess = "git_personal_token_no_access"
	// ReasonGitPersonalTokenUnavailable: the token file or its entry for
	// the host is missing or unreadable (a restore on another machine).
	ReasonGitPersonalTokenUnavailable = "git_personal_token_unavailable"
	// ReasonGitPersonalTokenOwnerDisabled: the owner's account is disabled;
	// its token is not used.
	ReasonGitPersonalTokenOwnerDisabled = "git_personal_token_owner_disabled"
	// ReasonPersonalTokenNotAvailableOnNode: a job that needs a personal
	// token reached a node that cannot read the token files.
	ReasonPersonalTokenNotAvailableOnNode = "personal_token_not_available_on_node"
	// ReasonSourceUnreachable: the Git host could not be reached.
	ReasonSourceUnreachable = "source_unreachable"
	// ReasonSourceHoldsCodeyeData: the local project folder contains, or
	// lies inside, CODEYE's own state or backup directory.
	ReasonSourceHoldsCodeyeData   = "source_holds_codeye_data"
	ReasonSourceUnstable          = "source_unstable"
	ReasonSourceLimitExceeded     = "source_limit_exceeded"
	ReasonSourceUnsupported       = "source_unsupported"
	ReasonSnapshotIntegrityFailed = "snapshot_integrity_failed"
	ReasonAnalysisUnsupported     = "analysis_unsupported"
	ReasonLeaseLost               = "lease_lost"
	ReasonCancelled               = "cancelled"
	ReasonInputsUnchanged         = "inputs_unchanged"
	ReasonHandlerError            = "handler_error"
	ReasonArtifactUploadFailed    = "artifact_upload_failed"
	ReasonDependencyFailed        = "dependency_failed"
	ReasonActorRevoked            = "actor_revoked"
	// ReasonProfileReplaced: the run waited with a request for an analysis
	// the service no longer has (domain.ReplacedProfiles).
	ReasonProfileReplaced    = "profile_replaced"
	ReasonSourceGrantRevoked = "source_grant_revoked"

	ReasonSourceEntriesLimitExceeded = "source_entries_limit_exceeded"
	ReasonSourceBytesLimitExceeded   = "source_bytes_limit_exceeded"
)

var reasonPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ValidReason reports whether s is a well-formed reason code (the vocabulary
// is open; the format is fixed).
func ValidReason(s string) bool { return reasonPattern.MatchString(s) }

// --- capabilities ------------------------------------------------------------

var (
	profilePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	taskKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
)

// ValidTaskKey reports whether k is a valid task key.
func ValidTaskKey(k string) bool { return taskKeyPattern.MatchString(k) }

// AnalysisCapability is "analysis:<profile>".
func AnalysisCapability(profile string) string { return "analysis:" + profile }

// LocalSourceCapability is "source:local:<source_root_id>".
func LocalSourceCapability(rootID string) string { return "source:local:" + rootID }

// GitSourceCapability is "source:git:<host>" (lowercase host[:port]).
func GitSourceCapability(host string) string { return "source:git:" + strings.ToLower(host) }

// MaxCapabilities bounds a heartbeat's capability list.
const MaxCapabilities = 128

// ControllerSourcesCapability is advertised by a node on the controller's
// machine running as the same service account (the agent `codeye up`
// starts, --controller-sources): it takes jobs for every source root and Git
// host the controller approves, and the claim sends it the root's path.
const ControllerSourcesCapability = "source:controller"

// UserGitCredentialsCapability is advertised by the agent the service
// starts on its own machine (ControllerSourcesCapability with the
// personal token directory): it may fetch a project with its owner's
// personal token (A128). It only says the agent was given the directory:
// the claim also requires the server-side mark the operator CLI sets on the
// service's own node (nodes.service_agent), so a node that reports it on
// its own gains nothing.
const UserGitCredentialsCapability = "source:controller:user-git-credentials"

// ValidCapability reports whether c is one of the capability forms.
func ValidCapability(c string) bool {
	switch {
	case c == ControllerSourcesCapability, c == UserGitCredentialsCapability:
		return true
	case strings.HasPrefix(c, "analysis:"):
		return profilePattern.MatchString(strings.TrimPrefix(c, "analysis:"))
	case strings.HasPrefix(c, "source:local:"):
		return domain.ValidID(strings.TrimPrefix(c, "source:local:"))
	case strings.HasPrefix(c, "source:git:"):
		h := strings.TrimPrefix(c, "source:git:")
		return h == strings.ToLower(h) && domain.ValidateHost(h) == nil
	}
	return false
}

// Node data retention (docs/OPERATIONS.md#보존-정리, decision A98). Before
// it removes snapshot copies an agent asks which of them no unfinished run
// needs (POST nodes/{id}/snapshot-releases); the controller forgets that the
// node holds the released ones in the same transaction. After each sweep the
// agent reports what it found and removed (POST nodes/{id}/retention-sweeps).

// MaxSnapshotRelease bounds one release request.
const MaxSnapshotRelease = 200

// SnapshotReleaseRequest names snapshot copies by manifest digest.
type SnapshotReleaseRequest struct {
	ManifestDigests []string `json:"manifest_digests"`
}

// SnapshotReleaseResponse lists the digests the agent may remove.
type SnapshotReleaseResponse struct {
	Released []string `json:"released"`
}

// Retention modes of a node sweep.
const (
	RetentionReport = "report"
	RetentionApply  = "apply"
)

// Upper bounds of the retention settings (the same as the instance
// configuration's every_hours 720 and older_than_days 36500): a larger age
// would put the cutoff before the dates PostgreSQL can hold and a larger
// period never comes; both are refused where they are read.
const (
	MaxRetentionEvery = 720 * time.Hour
	MaxRetentionAge   = 36500 * 24 * time.Hour
)

// Outcomes of a node sweep.
const (
	SweepSucceeded = "succeeded"
	SweepPartial   = "partial"
	SweepFailed    = "failed"
)

// RetentionSweepReport is one finished sweep of a node's data. Counts are
// directories (candidates, removed, failed) and bytes; Detail counts by kind
// (snapshot, workspace, retired_agent) and why entries were kept.
type RetentionSweepReport struct {
	Mode             string           `json:"mode"`
	OlderThanSeconds int64            `json:"older_than_seconds"`
	StartedAt        time.Time        `json:"started_at"`
	FinishedAt       time.Time        `json:"finished_at"`
	Outcome          string           `json:"outcome"`
	Reason           string           `json:"reason,omitempty"`
	Candidates       int64            `json:"candidates"`
	CandidateBytes   int64            `json:"candidate_bytes"`
	Removed          int64            `json:"removed"`
	RemovedBytes     int64            `json:"removed_bytes"`
	Failed           int64            `json:"failed"`
	More             bool             `json:"more"`
	Detail           map[string]int64 `json:"detail"`
}

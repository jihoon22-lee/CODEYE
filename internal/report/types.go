// Package report builds the CODEYE structured report from verified,
// structured run data: database task rows, the attempt's result_manifest and
// the artifacts it references. It performs no I/O and calls no model: the
// publisher (internal/reportsvc) loads and re-hashes every byte it passes in.
//
// Every number, status and verdict is computed here from structured data.
// Tool observations, finding candidates and human decisions stay separate
// records; a tool-only finding is always validation=unreviewed. A report
// cannot claim completion or a clean verdict unless the required AI review
// tasks succeeded and a registered decoder accepted their result bytes.
package report

import (
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	"time"
)

// Version identifiers of this builder. BuilderVersion is part of the input
// digest: a new builder version publishes a new report revision.
const (
	SchemaVersion = "0.1"
	BuilderID     = "codeye-report"
	// Stored revisions keep their original builder and schema. Bump this
	// version when the same accepted inputs would produce a different report.
	BuilderVersion             = "43"
	TestCaseResultsSince       = 19
	AnalysisEvidenceSince      = 17
	GoTestFailureEvidenceSince = 18
	DocumentExcerptSince       = 18
	// PathSeveritySince is the first builder that lowers the default severity
	// of a tool finding on a path that is not shipped code and records the
	// path class of every located observation.
	PathSeveritySince = 23
	// ShippedFocusSince is the first builder that leaves an investigation
	// candidate whose evidence is all on paths that are not shipped code out
	// of the findings and counts it (code_review.candidates_not_shipped).
	ShippedFocusSince = 24
	// HypothesisNotShippedSince is the first builder that keeps a model
	// hypothesis about tool diagnostics on paths that are not shipped code
	// out of the action items, the summary's actionable and pending counts,
	// its priorities and the pull request comment's list, and counts it
	// (code_review.hypotheses_not_shipped).
	HypothesisNotShippedSince = 25
	// ExcerptOmittedSince is the first builder that states, for every code
	// or document evidence of a finding without a stored excerpt, why the
	// text is absent (excerpt_omitted), and that writes the platform IDs a
	// model put in a finding's prose as what they refer to.
	ExcerptOmittedSince = 28
	// OpeningSince is the first builder that stores the overview's opening
	// (overview.opening, openingOf) for the Markdown, HTML and web renderers
	// to share, and that writes its own sentences in the findings and the
	// snapshot description in the polite style of the rest of the report.
	OpeningSince = 29
	// ExcerptScreenSince is the first builder that names the credential
	// screen and the excerpt bundle's caps as the reason a cited range has no
	// text (ReasonExcerptCredentialScreen, ReasonExcerptBundleLimit), and
	// whose renderers mark a supported AI review finding none of whose
	// located code or document evidence shows text (citedTextAbsent).
	ExcerptScreenSince = 31
	// MergedSince is the first builder that folds AI review findings of
	// different review scopes that state one defect into one finding and
	// records the folded ones on it (foldDuplicateFindings,
	// Finding.MergedFindings).
	MergedSince = 32
	// ChangeScopeSince is the first builder that writes, for a pull-request
	// run, what the review saw of the change (pull_request.change), each
	// finding's relation to the change (Finding.ChangeRelation) and the
	// removed lines an AI review finding cites (Evidence.Removed).
	ChangeScopeSince = 33
	// ResultGradeSince (grade.go) is 36, TidyUpSince 37, ToolchainVersionsSince 38,
	// AIReviewOptionalSince (build_ai_review.go) 39, DirectReviewSince
	// (review_direct.go) 40, AnalysisSince (analysis.go) 43.
)

// Why a located code or document evidence of a finding has no excerpt
// (Evidence.ExcerptOmitted, builder ExcerptOmittedSince).
const (
	// ReasonExcerptNotStored: the attempt's excerpt bundle holds no window
	// for the cited lines (the worker could not read or keep them).
	ReasonExcerptNotStored = "excerpt_not_stored"
	// ReasonExcerptSecretWithheld: a secret detection names the file.
	ReasonExcerptSecretWithheld = "excerpt_secret_withheld"
	// ReasonExcerptReportBudget: the report's excerpt text cap was spent.
	ReasonExcerptReportBudget = "excerpt_report_budget"
	// ReasonExcerptCredentialScreen: a credential path, or a file the
	// excerpt credential screen withholds whole
	// (sourceexcerpt.OmitCredentialScreen). Builder ExcerptScreenSince.
	ReasonExcerptCredentialScreen = "excerpt_credential_screen"
	// ReasonExcerptBundleLimit: the worker could read the lines but the
	// excerpt bundle's byte or window cap left no room
	// (sourceexcerpt.OmitBundleLimit). Builder ExcerptScreenSince.
	ReasonExcerptBundleLimit = "excerpt_bundle_limit"
)

// Report statuses (schemas/report.schema.json).
const (
	StatusCompleted = "completed"
	StatusPartial   = "partial"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Quality verdicts. None of them is a safety certification.
const (
	VerdictAttention    = "attention_required"
	VerdictNoActionable = "no_actionable_findings"
	VerdictInconclusive = "inconclusive"
)

// AI review states (coverage.ai_review.status).
const (
	AIReviewNotRequested = "not_requested"
	AIReviewNotPerformed = "not_performed"
	AIReviewPartial      = "partial"
	AIReviewPerformed    = "performed"
)

// Report is the stored, canonical report document. Field names follow
// schemas/report.schema.json (v0.1 plus the builder's additive properties).
type Report struct {
	// scopeNonShipped is set by Build when the reviewable scope holds no
	// shipped code (record.ShippedSourceIn is false); sections store it as
	// code_review.subject.
	scopeNonShipped bool
	// exploration counts the exploring calls composeReviews listed; sections
	// store it as code_review.exploration.
	exploration *Exploration
	// reviewOptions counts what the comparison options did (review_options.go).
	reviewOptions *ReviewOptionCounts
	// narrowed holds, per AI review finding ID, the code lines its candidate
	// pointed at with a line range of its own (record.OriginCited), as Build
	// read them from the review records. Folding compares these lines only
	// (foldDuplicateFindings); a stored revision does not carry them.
	narrowed map[string]map[string][]lineSpan
	// direct is what composeDirect derived of a direct review run; the
	// sections store it (code_review.sessions, recheck, review_path,
	// session_list, session_coverage).
	direct         *directReview
	Project        *ProjectInfo  `json:"project,omitempty"`
	SchemaVersion  string        `json:"schema_version"`
	Demo           bool          `json:"demo"`
	ID             string        `json:"id"`
	RunID          string        `json:"run_id"`
	Revision       int           `json:"revision"`
	CreatedAt      string        `json:"created_at"`
	Status         string        `json:"status"`
	QualityVerdict string        `json:"quality_verdict"`
	Builder        Builder       `json:"builder"`
	Export         Export        `json:"export"`
	Inputs         Inputs        `json:"inputs"`
	Attempt        Attempt       `json:"attempt"`
	Summary        Summary       `json:"summary"`
	Coverage       Coverage      `json:"coverage"`
	Tasks          []Task        `json:"tasks"`
	Executions     []Execution   `json:"executions"`
	Artifacts      []Artifact    `json:"artifacts"`
	Observations   []Observation `json:"observations"`
	Findings       []Finding     `json:"findings"`
	Limitations    []string      `json:"limitations"`

	// Analysis is the first part of a stages run's report (builder
	// AnalysisSince on, analysis.go).
	Analysis *Analysis `json:"analysis,omitempty"`

	// Per-analysis sections (builder 5, sections_types.go). Absent in
	// earlier revisions, which renderers show with the flat layout.
	Overview       *Overview              `json:"overview,omitempty"`
	Environment    *EnvironmentSection    `json:"environment,omitempty"`
	Documents      *DocumentsSection      `json:"documents,omitempty"`
	StaticAnalysis *StaticAnalysisSection `json:"static_analysis,omitempty"`
	Metrics        *MetricsSection        `json:"metrics,omitempty"`
	Secrets        *SecretsSection        `json:"secrets,omitempty"`
	CodeReview     *CodeReviewSection     `json:"code_review,omitempty"`
	// Gaps is omitted when empty; the overview's gap line carries its count.
	Gaps []Gap `json:"gaps,omitempty"`
	// PullRequest is the pull-request block of a pull-request run (builder
	// 9, pull_request.go); absent for every other run.
	PullRequest *PullRequestSection `json:"pull_request,omitempty"`
	// RepositorySettings is what the repository's settings file did to the
	// run (builder RepositorySettingsSince on, every report;
	// repository_settings.go).
	RepositorySettings *RepositorySettings `json:"repository_settings,omitempty"`
}

// Builder identifies the code and input that produced the report.
type Builder struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	InputDigest string `json:"input_digest"`
	// ResultManifestArtifactID is null when the attempt uploaded no
	// result_manifest (failed/cancelled attempts); only DB task rows are shown.
	ResultManifestArtifactID *string `json:"result_manifest_artifact_id"`
}

// Export describes the projection a document is. The stored report is
// include_code=true; Project(false) produces the code-free export.
type Export struct {
	IncludeCode bool `json:"include_code"`
}

// ProjectInfo records the source and worker interval for this revision.
type ProjectInfo struct {
	Name       string `json:"name"`
	Source     string `json:"source,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type Inputs struct {
	SnapshotID     string  `json:"snapshot_id"`
	SourceKind     string  `json:"source_kind"`
	Description    string  `json:"description"`
	CommitSHA      *string `json:"commit_sha"`
	ManifestSHA256 string  `json:"manifest_sha256"`
	Profile        string  `json:"profile"`
	// SourceCredential is which credential fetched the Git snapshot
	// (builder SourceCredentialSince on, when the controller recorded it;
	// A128). It never holds a token or an account.
	SourceCredential *SourceCredential `json:"source_credential,omitempty"`
}

// SourceCredential names the kind of credential a Git fetch used and the
// host it was sent to: personal (the project owner's personal token),
// platform (the service's token for the host), none (anonymous) or unknown
// (a node other than the service's agent fetched with its own machine's
// credentials, which the controller does not see).
type SourceCredential struct {
	Kind string `json:"kind"`
	Host string `json:"host"`
}

// SourceCredentialSince is the first builder that records the credential
// of the snapshot's Git fetch in inputs.source_credential.
const SourceCredentialSince = 35

// Attempt is the attempt whose accepted completion the report describes.
// CompletionStatus is the run status the controller recorded at completion.
type Attempt struct {
	ID               string  `json:"id"`
	Number           int64   `json:"number"`
	LeaseEpoch       int64   `json:"lease_epoch"`
	CompletionStatus string  `json:"completion_status"`
	CleanupState     string  `json:"cleanup_state"`
	Reason           *string `json:"reason"`
}

// Summary holds the single set of counts every format renders.
type Summary struct {
	TotalFindings          int      `json:"total_findings"`
	ActionableFindings     int      `json:"actionable_findings"`
	PendingCandidates      int      `json:"pending_candidates"`
	RefutedFindings        int      `json:"refuted_findings"`
	RawObservations        int      `json:"raw_observations"`
	UnresolvedObservations int      `json:"unresolved_observations"`
	Priorities             []string `json:"priorities"`

	// HiddenFindings counts findings whose publication-time human
	// disposition hides them from the action counts. They stay in
	// TotalFindings and in comparison. Omitted when zero (older revisions).
	HiddenFindings int `json:"hidden_findings,omitempty"`

	// MetricObservations counts the observations of RawObservations that
	// are structure metrics (docs/ANALYZERS.md: complexity, duplication). They
	// are never findings, candidates or actionable; omitted when zero.
	MetricObservations int `json:"metric_observations,omitempty"`

	// Areas are the default list by area and the reference results
	// (builder ResultGradeSince on, grade.go); absent in earlier revisions.
	Areas *AreaCounts `json:"areas,omitempty"`
}

// ReviewCall records one model request of a review record.
type ReviewCall struct {
	Role    string `json:"role"`
	Purpose string `json:"purpose,omitempty"`
	Model   string `json:"model"`
	// Effort is the reasoning effort the call sent; absent when it sent
	// none (and in reports of records without the field).
	Effort string `json:"effort,omitempty"`
	// OutputCap is the output cap of a call the provider stopped at that
	// cap (outcome model_output_incomplete, or model_step_output_cap for a
	// session-role message); absent otherwise.
	OutputCap int `json:"output_cap,omitempty"`
	// OutputRecovered names what the client changed to read the answer of an
	// accepted call (record.RecoveryCode: output_trailing_text_dropped,
	// output_closers_repaired, output_inner_closer_repaired,
	// output_repeated_answer_dropped, output_null_members_dropped);
	// absent on a call read as written and on every call that was not
	// accepted.
	OutputRecovered []string `json:"output_recovered,omitempty"`
	Version         string   `json:"opencode_version"`
	PackDigest      string   `json:"pack_sha256"`
	RequestDigest   string   `json:"request_sha256"`
	Outcome         string   `json:"outcome"`
	// PackID/PackVersion are the instruction pack the call was made with.
	PackID      string `json:"pack_id"`
	PackVersion string `json:"pack_version"`
	// TaskKey is the review task whose record holds the call (builder 6): a
	// whole-run role or a slice task.
	TaskKey string `json:"task_key,omitempty"`
	// Turns, ToolCalls and ToolDigest are an exploring call's reply turns,
	// the number of its tool calls and their chained digest (builder 27,
	// review_exploration.go); absent on a call that did not explore.
	Turns      int    `json:"turns,omitempty"`
	ToolCalls  int    `json:"tool_calls,omitempty"`
	ToolDigest string `json:"tool_calls_sha256,omitempty"`
	// ProviderStatus, ProviderError and ProviderEarlier are the record's
	// provider detail of a call that ended because of its provider
	// (record.Call, A136); absent on every other call.
	ProviderStatus  int    `json:"provider_status,omitempty"`
	ProviderError   string `json:"provider_error,omitempty"`
	ProviderEarlier bool   `json:"provider_failure_earlier,omitempty"`
}

type Coverage struct {
	ReviewCalls        []ReviewCall   `json:"review_calls,omitempty"`
	ScopeMode          string         `json:"scope_mode"`
	InventoryFiles     int            `json:"inventory_files"`
	ToolProcessedFiles *int           `json:"tool_processed_files"`
	LLMExposedFiles    *int           `json:"llm_exposed_files"`
	TestStatus         string         `json:"test_status"`
	Notes              []string       `json:"notes"`
	AIReview           AIReview       `json:"ai_review"`
	Tools              []ToolCoverage `json:"tools"`
}

// AIReview reports whether the required model review actually happened.
// Reason is null only when Status is performed or not_requested.
type AIReview struct {
	Status        string         `json:"status"`
	Reason        *string        `json:"reason"`
	RequiredTasks []AIReviewTask `json:"required_tasks"`
	// OptionalTasks are planned review tasks not required for the verdict
	// (environment/interpret, documents without documents). They
	// are listed with their outcome and reason and never count as performed.
	OptionalTasks []AIReviewTask `json:"optional_tasks,omitempty"`
	// ReviewOptions are the comparison options the run's review records
	// name, sorted (review_options.go); absent when none was on.
	ReviewOptions []string `json:"review_options,omitempty"`
}

// AIReviewTask is one required review task key and what was verified for it.
// Result: accepted (task succeeded and a registered decoder accepted its
// bytes) | not_planned | not_succeeded | result_missing | result_rejected.
type AIReviewTask struct {
	Key        string  `json:"key"`
	TaskStatus *string `json:"task_status"`
	Result     string  `json:"result"`
	// Reason is the task's reason code (every plan).
	Reason *string `json:"reason,omitempty"`
}

// ToolCoverage is one analyzer task's scope, copied from its decoded artifact.
type ToolCoverage struct {
	TaskKey        string         `json:"task_key"`
	Analyzer       string         `json:"analyzer"`
	ToolVersion    *string        `json:"tool_version"`
	ExitClass      string         `json:"exit_class"`
	PartialParse   bool           `json:"partial_parse"`
	FilesInScope   int            `json:"files_in_scope"`
	ProcessedFiles *int           `json:"processed_files"`
	IgnoredFiles   int            `json:"ignored_files"`
	UnlistedFiles  int            `json:"unlisted_files"`
	Packages       map[string]int `json:"packages"`
	StderrFailures int            `json:"stderr_failures"`
	AnalyzerErrors int            `json:"analyzer_errors"`
	Limitations    []string       `json:"limitations"`

	// ProcessedPaths are the snapshot files the tool analyzed in an accepted
	// succeeded task. Only these locations count as inspected when a
	// comparison decides a vanished finding was resolved. Omitted when the
	// adapter does not record them (and in revisions before builder 3).
	ProcessedPaths []string `json:"processed_paths,omitempty"`
	// RuleContext is the rule pack and configuration the tool ran with
	// (builder 4, docs/ANALYZERS.md#규칙-문맥과-소스-안-억제). A comparison resolves a vanished finding only
	// when it is known and equal on both sides. Omitted in revisions before
	// builder 4; RuleContextOf synthesizes go vet's.
	RuleContext *RuleContext `json:"rule_context,omitempty"`
	// SeverityTable is the default-severity table that decided the
	// severity of the row's tool findings (<rule pack>/<table version>,
	// builder 22, docs/ANALYZERS.md#기본-심각도). Omitted when the analyzer has
	// no table for the rule pack it ran with: its findings keep low.
	SeverityTable string `json:"severity_table,omitempty"`
}

// Task is one DB task row as accepted by the controller (the authority).
type Task struct {
	ID                 string  `json:"id"`
	Key                string  `json:"key"`
	Status             string  `json:"status"`
	RequiredForVerdict bool    `json:"required_for_verdict"`
	Reason             *string `json:"reason"`
}

// Execution is one process run inside a task, bound to its stream artifacts.
// ID is "<task_key>/<name>"; TaskExecutionID is the server row key
// "<attempt_id>/<task_id>/<ordinal>".
type Execution struct {
	ID               string           `json:"id"`
	TaskKey          string           `json:"task_key"`
	TaskExecutionID  string           `json:"task_execution_id"`
	Name             string           `json:"name"`
	Status           string           `json:"status"`
	ExitCode         *int             `json:"exit_code"`
	Reason           *string          `json:"reason"`
	Cleanup          string           `json:"cleanup"`
	Argv             []string         `json:"argv"`
	Cwd              string           `json:"cwd"`
	EnvKeys          []string         `json:"env_keys"`
	StdoutArtifactID *string          `json:"stdout_artifact_id"`
	StderrArtifactID *string          `json:"stderr_artifact_id"`
	StdoutTruncated  bool             `json:"stdout_truncated"`
	StderrTruncated  bool             `json:"stderr_truncated"`
	StartedAt        *string          `json:"started_at"`
	EndedAt          *string          `json:"ended_at"`
	TestCases        *TestCaseResults `json:"test_cases,omitempty"`
	GoTestFailures   []GoTestFailure  `json:"go_test_failures,omitempty"`
}

// GoTestFailure points to the source declaration of a named failed Go test
// from this execution. A code-free export omits the test name.
type GoTestFailure struct {
	Name string `json:"name,omitempty"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

// Artifact is a finalized attempt artifact bound by sha256 and size. Raw bytes
// are never embedded in the report. Decoded tells whether a registered decoder
// accepted the bytes (false for raw streams and unknown documents).
type Artifact struct {
	ID        string  `json:"id"`
	TaskKey   *string `json:"task_key"`
	Role      string  `json:"role"`
	MediaType string  `json:"media_type"`
	SHA256    string  `json:"sha256"`
	SizeBytes int64   `json:"size_bytes"`
	Decoder   *string `json:"decoder"`
}

// Observation is one raw tool diagnostic, never rewritten by later stages.
// RawMessage is null in the code-free export.
type Observation struct {
	ID              string  `json:"id"`
	TaskKey         string  `json:"task_key"`
	TaskExecutionID string  `json:"task_execution_id"`
	Tool            string  `json:"tool"`
	ToolVersion     *string `json:"tool_version"`
	RuleID          string  `json:"rule_id"`
	RawSeverity     *string `json:"raw_severity"`
	// RawConfidence is the tool's own confidence in the result as the tool
	// states it (bandit HIGH, MEDIUM, LOW), from builder ResultGradeSince;
	// absent when the tool gives none.
	RawConfidence *string `json:"raw_confidence,omitempty"`
	RawMessage    *string `json:"raw_message"`
	// extraOption is the analyzer's extra_option fact (A177): read when
	// the report is built to grade the result, not stored.
	extraOption    string
	Location       *ObservationLocation `json:"location"`
	LocationState  string               `json:"location_state"`
	EvidenceState  string               `json:"evidence_state"`
	RawRef         RawRef               `json:"raw_ref"`
	Related        []RelatedObservation `json:"related_locations,omitempty"`
	SuggestedFixes int                  `json:"suggested_fix_count"`
	// Suppressed marks a diagnostic the tool reported as hidden by an
	// in-source suppression (builder 4). It is never a finding; a comparison
	// uses it to tell "suppressed" from "fixed".
	Suppressed bool `json:"suppressed,omitempty"`
	// Metric marks a structure measurement over its threshold (docs/ANALYZERS.md),
	// never a defect: it is never a finding. Its numbers hold no code, so
	// the code-free export keeps them.
	Metric *ObservationMetric `json:"metric,omitempty"`
	// PathClass is the class of the observation's file when it is not
	// shipped code: test, example, benchmark, generated or vendored
	// (record.PathClass, builder 23). Omitted for shipped code, an
	// observation without a location and revisions before builder 23. The
	// default severity of a tool finding and the shipped/not-shipped counts
	// of the diagnostics fold read this one value.
	PathClass string `json:"path_class,omitempty"`
	// Reference is why the result is reference rather than on the default
	// list (grade.go, builder ResultGradeSince); omitted on the default
	// list, for a suppressed diagnostic and in earlier revisions.
	Reference string `json:"reference,omitempty"`
	// Judgement is what the static analysis stage said of the result (builder
	// AnalysisSince on, stages runs only).
	Judgement *ObservationJudgement `json:"judgement,omitempty"`
}

// RelatedObservation carries a tool-reported position or note of one diagnostic.
type RelatedObservation struct {
	Kind          string                 `json:"kind"`
	RawMessage    *string                `json:"raw_message,omitempty"`
	Location      *ObservationLocation   `json:"location,omitempty"`
	LocationState string                 `json:"location_state"`
	RawRef        *RawRef                `json:"raw_ref,omitempty"`
	Excerpt       *sourceexcerpt.Excerpt `json:"excerpt,omitempty"`
}

// ObservationMetric is the measured value of a metric observation (the
// envelope's metric, docs/ANALYZERS.md).
type ObservationMetric struct {
	Name               string                 `json:"name"`
	Value              int                    `json:"value"`
	Threshold          int                    `json:"threshold"`
	Unit               string                 `json:"unit"`
	Counterpart        *ObservationLocation   `json:"counterpart,omitempty"`
	Excerpt            *sourceexcerpt.Excerpt `json:"excerpt,omitempty"`
	CounterpartExcerpt *sourceexcerpt.Excerpt `json:"counterpart_excerpt,omitempty"`
}

// Evidence states of an observation location (report-level check).
const (
	EvidenceVerified         = "verified_against_source_manifest"
	EvidenceManifestMismatch = "source_manifest_mismatch"
	EvidenceUnresolved       = "unresolved"
)

type ObservationLocation struct {
	SnapshotID string `json:"snapshot_id"`
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	StartCol   int    `json:"start_col"`
	EndCol     int    `json:"end_col"`
	ColumnUnit string `json:"column_unit"`
	BlobSHA256 string `json:"blob_sha256"`
}

// RawRef points into a stored raw stream artifact.
type RawRef struct {
	ArtifactID  string `json:"artifact_id"`
	SHA256      string `json:"sha256"`
	StreamIndex int    `json:"stream_index"`
	JSONPointer string `json:"json_pointer"`
	ByteStart   int64  `json:"byte_start"`
	ByteEnd     int64  `json:"byte_end"`
}

// Finding follows schemas/finding.schema.json v0.1.
type Finding struct {
	SchemaVersion      string         `json:"schema_version"`
	ID                 string         `json:"id"`
	Title              string         `json:"title"`
	Category           string         `json:"category"`
	Severity           string         `json:"severity"`
	SeverityReason     string         `json:"severity_reason"`
	Validation         string         `json:"validation"`
	Disposition        string         `json:"disposition"`
	Conditions         []Condition    `json:"conditions"`
	Impact             string         `json:"impact"`
	Locations          []Location     `json:"locations"`
	Claims             []Claim        `json:"claims"`
	Evidence           []Evidence     `json:"evidence"`
	CounterevidenceIDs []string       `json:"counterevidence_ids"`
	ObservationIDs     []string       `json:"observation_ids"`
	Fingerprint        string         `json:"fingerprint,omitempty"`
	Recommendation     Recommendation `json:"recommendation"`
	Verification       []string       `json:"verification"`
	Limitations        []string       `json:"limitations"`

	// FingerprintBasis records the fp2 identity inputs; absent in
	// revisions before builder 3, whose fingerprints are kept as stored.
	FingerprintBasis *FingerprintBasis `json:"fingerprint_basis,omitempty"`
	// DispositionVersion is the human review version stamped at publication
	// when Disposition is not open.
	DispositionVersion *int64 `json:"disposition_version,omitempty"`
	// LeadRefinement marks a review finding whose candidate a lead
	// follow-up refined (builder 26 on).
	LeadRefinement *LeadRefinement `json:"lead_refinement,omitempty"`
	// MergedFindings are the AI review findings of other review scopes the
	// builder folded into this one because their cited code and verdict
	// match (builder 32 on, foldDuplicateFindings). Each carries its own
	// statement and evidence; this finding's fields stay what its own verify
	// call established.
	MergedFindings []MergedFinding `json:"merged_findings,omitempty"`
	// ChangeRelation is where the finding lies relative to a pull request's
	// change (builder ChangeScopeSince on, pull-request reports only): on its
	// changed or removed lines, elsewhere in a file it changes, or outside
	// it. The platform derives it from the pinned change, never the model.
	// A finding that took others in (MergedFindings) has the strongest
	// relation among itself and them: on its changed lines before elsewhere
	// in a changed file before outside the change.
	ChangeRelation string `json:"change_relation,omitempty"`
	// ChangeRelationFrom is the ID of the merged finding whose place gave
	// ChangeRelation when a merged finding's place is closer to the change
	// than this finding's own; empty when its own place gave it.
	ChangeRelationFrom string `json:"change_relation_from,omitempty"`
	// Reference is why the finding is reference rather than on the default
	// list (grade.go, builder ResultGradeSince); omitted on the default list
	// and in earlier revisions.
	Reference string `json:"reference,omitempty"`
	// Recheck is what the recheck did with a direct review finding's
	// candidate (builder DirectReviewSince on, review_direct.go); absent on
	// every other finding.
	Recheck *FindingRecheck `json:"recheck,omitempty"`
	// Problem is the stages' record of the problem this finding stands for
	// (builder AnalysisSince on, analysis.go); absent on every other finding.
	Problem *FindingProblem `json:"problem,omitempty"`
}

type Condition struct {
	Statement   string   `json:"statement"`
	Status      string   `json:"status"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type Location struct {
	SnapshotID string `json:"snapshot_id"`
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	Symbol     string `json:"symbol,omitempty"`
}

type Claim struct {
	Assertion   string   `json:"assertion"`
	Kind        string   `json:"kind"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// Evidence is a reference to a collected fact. Only the collection layer
// (decoders over verified artifacts) creates evidence.
type Evidence struct {
	Excerpt         *sourceexcerpt.Excerpt `json:"excerpt,omitempty"`
	ID              string                 `json:"id"`
	Kind            string                 `json:"kind"`
	Description     string                 `json:"description"`
	Location        *Location              `json:"location,omitempty"`
	BlobSHA256      string                 `json:"blob_sha256,omitempty"`
	ArtifactID      string                 `json:"artifact_id,omitempty"`
	TaskExecutionID string                 `json:"task_execution_id,omitempty"`
	ExitStatus      string                 `json:"exit_status,omitempty"`
	JSONPointer     *string                `json:"json_pointer,omitempty"`
	// ExcerptOmitted is the reason a located code or document evidence has
	// no excerpt in a report with code (a ReasonExcerpt code).
	ExcerptOmitted string `json:"excerpt_omitted,omitempty"`
	// Removed is the place of removed-code evidence (kind removed, builder
	// ChangeScopeSince on): lines of the merge base a pull request removed,
	// which are in no snapshot, so the evidence has no location.
	Removed *RemovedLines `json:"removed,omitempty"`
	// CommandID is the number of the command an execution evidence of a
	// problem is (analysis.commands).
	CommandID string `json:"command_id,omitempty"`
}

// RemovedLines are lines of the merge base a pull request removed: the
// base-side path and lines, and the digest of the diff the node computed
// them from.
type RemovedLines struct {
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	DiffSHA256 string `json:"diff_sha256"`
}

type Recommendation struct {
	Summary   string   `json:"summary"`
	Tradeoffs []string `json:"tradeoffs"`
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

package record

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Review stage records (schema 0.2) are written by the review roles. A
// record is not cumulative: it holds only its own stage's calls and binds
// every upstream input by the SHA-256 of the artifact bytes it read.
const (
	SchemaVersion = "0.2"
	// SchemaVersionSlice is a role record of one review slice
	// (review.investigate.sNNN, review.verify.sNNN): 0.2 plus the required
	// slice reference. Every other role record stays 0.2, byte for byte.
	SchemaVersionSlice = "0.3"
	// SchemaVersionContract adds the optional whole-run investigation probe
	// and the single contract followup record.
	SchemaVersionContract = "0.4"
	// SchemaVersionWorkflow adds accepted HTTP route selections to documents.
	SchemaVersionWorkflow = "0.5"
	// SchemaVersionWorkflowReading retains submitted HTTP source context on a whole-run investigation.
	SchemaVersionWorkflowReading = "0.6"
	// SchemaVersionCitedLines is every role record of a worker that sends
	// whole files and declaration units with line numbers: the shape decides
	// the variant (a slice reference, the contract stage, a probe, workflow
	// selections or reading), the evidence holds sent units and the narrowed
	// line ranges the model cited (origin cited), candidates explain their
	// mechanism and the prose bounds are wider (bounds).
	SchemaVersionCitedLines = "0.7"

	StageEnvironment = "environment"
	StageDocuments   = "documents"
	StageInvestigate = "investigate"
	StageInterpret   = "interpret"
	StageVerify      = "verify"
	StageContract    = "contract"

	// Upstream states. Only accepted inputs reach a downstream role.
	UpstreamAccepted    = "accepted"
	UpstreamSkipped     = "skipped"
	UpstreamFailed      = "failed"
	UpstreamUnavailable = "unavailable"

	// LimExecutionClaim marks model prose that claimed running tools or tests,
	// or reproducing a defect. The platform rejects it (heuristic check).
	LimExecutionClaim = "execution_claim_rejected"

	maxEvidence     = 40
	maxObservations = 16
	// maxText bounds the JSON-encoded size of one review model text
	// field of the earlier record versions; maxListText one verification
	// condition, assumption or step.
	maxText     = 400
	maxListText = 600
	// LegacyProseText is maxText for readers of the earlier records.
	LegacyProseText = maxText
	// Bounds of schema SchemaVersionCitedLines. MaxProseText bounds one
	// model prose field, MaxMechanismText a candidate's mechanism and
	// MaxCandidates the candidates of one investigation. The worker applies
	// the bounds its request budget derives (never more than these).
	MaxProseText     = 1200
	MaxMechanismText = 2400
	MaxCandidates    = 16
	maxCitedEvidence = 256
	// OriginCited marks a line range the model cited inside a sent excerpt,
	// OriginHeader the package and import lines sent with a unit that does
	// not start the file, OriginDeclaration the enclosing declarations a
	// verifier gets of a cited range.
	OriginCited       = "cited"
	OriginHeader      = "header"
	OriginDeclaration = "declaration"
	// RoleMaxCalls bounds the first request, repairs and retries together.
	RoleMaxCalls = 3
)

// Stages are the whole-run roles in plan order. The lead follow-up of an
// investigation (StageLeads, schema 0.9) runs between it and its verify
// and writes a record only when it calls.
var Stages = []string{StageEnvironment, StageDocuments, StageInvestigate, StageInterpret, StageVerify}

// PackRef identifies the instruction pack a record was produced with.
type PackRef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// Upstream is one input of a stage: a platform discovery or tool artifact or
// an earlier role record. SHA256 is the artifact bytes read (accepted).
type Upstream struct {
	Source string `json:"source"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// ObservationRef is an adapter-issued tool observation given to a stage.
type ObservationRef struct {
	ID        string `json:"id"`
	TaskKey   string `json:"task_key"`
	Tool      string `json:"tool"`
	RuleID    string `json:"rule_id"`
	Path      string `json:"path,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
}

// EnvironmentNote is the environment role's per-module impact note. The
// platform verdicts are not part of it; the model cannot change them.
type EnvironmentNote struct {
	Module            string   `json:"module"`
	RequirementIDs    []string `json:"requirement_ids"`
	EvidenceIDs       []string `json:"evidence_ids"`
	AffectedChecks    string   `json:"affected_checks"`
	StillCheckable    string   `json:"still_checkable"`
	NeededObservation string   `json:"needed_observation"`
}

// Contract is a documented expectation scoped to a path.
type Contract struct {
	Statement   string   `json:"statement"`
	AppliesTo   string   `json:"applies_to"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// Conflict is two sides of guidance that disagree in one scope.
type Conflict struct {
	Scope          string   `json:"scope"`
	Summary        string   `json:"summary"`
	Impact         string   `json:"impact"`
	FirstEvidence  []string `json:"first_evidence_ids"`
	SecondEvidence []string `json:"second_evidence_ids"`
}

// Question is an open question handed to code review.
type Question struct {
	Question    string   `json:"question"`
	AppliesTo   string   `json:"applies_to"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// InstructionNote records instruction-like document content that was
// treated as data (for example a request to change permissions).
type InstructionNote struct {
	Note        string   `json:"note"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// InterpretationLimit is a tool observation the interpret role could not
// relate to code.
type InterpretationLimit struct {
	ObservationIDs []string `json:"observation_ids"`
	Statement      string   `json:"statement"`
}

// Candidate keeps the 0.1 candidate fields (so verification and report
// findings work unchanged) with its origin stage and, for interpret, the
// tool observations it is linked to.
type Candidate struct {
	CandidateText
	Origin         string   `json:"origin"`
	ObservationIDs []string `json:"observation_ids,omitempty"`
}

// Call is one model request of the stage. OutputErrors are the fixed
// platform codes the output of this call was rejected with.
type Call struct {
	Role    string `json:"role"`
	Purpose string `json:"purpose,omitempty"`
	Model   string `json:"model"`
	// Effort is the reasoning effort the call sent (domain.ModelEfforts);
	// absent when it sent none, which is also how records written before
	// the setting existed read.
	Effort string `json:"effort,omitempty"`
	// OutputCap is the output cap a call the provider stopped at that cap
	// declared (its outcome is model_output_incomplete, or
	// model_step_output_cap for a session-role message); absent on every
	// other call and when the call declared no cap.
	OutputCap     int      `json:"output_cap,omitempty"`
	Version       string   `json:"opencode_version"`
	PackID        string   `json:"pack_id"`
	PackVersion   string   `json:"pack_version"`
	PackDigest    string   `json:"pack_sha256"`
	PackFiles     []string `json:"pack_files"`
	RequestDigest string   `json:"request_sha256"`
	RequestBytes  int      `json:"request_bytes"`
	Usage         *Usage   `json:"usage"`
	Attempt       int      `json:"attempt"`
	Outcome       string   `json:"outcome"`
	OutputErrors  []string `json:"output_errors"`
	// Turns, ToolCalls and ToolDigest are set on an exploring call only
	// (exploration.go): the steps of its reply, its tool calls in arrival
	// order and their chained digest. A call that did not explore, and
	// every record written before exploration existed, has none of them.
	Turns      int        `json:"turns,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolDigest string     `json:"tool_calls_sha256,omitempty"`
	// ProviderStatus and ProviderError are what the model provider answered
	// a call that ended because of it (ProviderOutcome), as OpenCode
	// reported it: the HTTP status and OpenCode's error type
	// (docs/REVIEW.md#공급자가-계속-실패할-때, A136). ProviderEarlier: the call was not
	// sent, because an earlier call of the attempt to the same model ended
	// so and that still held; the status and type are that call's. All are
	// absent on every other call and in records written before them.
	ProviderStatus  int    `json:"provider_status,omitempty"`
	ProviderError   string `json:"provider_error,omitempty"`
	ProviderEarlier bool   `json:"provider_failure_earlier,omitempty"`
	// StepEarlier: the call was not sent, because the attempt holds the
	// model after session-role calls the step limit cut before they finished
	// a step (A190); its outcome is model_step_timeout and it carries no
	// request digest or size, OpenCode version or usage.
	StepEarlier bool `json:"step_limit_earlier,omitempty"`
	// SessionStep is the step of a direct review session's message
	// (SessionSteps); absent on every call of the excerpt path.
	SessionStep string `json:"session_step,omitempty"`
	// Run is the recheck run (1 or 2) a recheck call belongs to; absent on
	// every other call.
	Run int `json:"run,omitempty"`
}

// ProviderOutcome reports whether a call outcome is one a provider's answer
// ends a call with: only such a call may carry provider detail.
func ProviderOutcome(outcome string) bool {
	switch outcome {
	case "model_unavailable", "model_rate_limited", "model_auth_failed", "model_not_found":
		return true
	}
	return false
}

// providerErrors are the provider error types a call is recorded with as
// they are; any other type OpenCode named is recorded as "other". The list
// is opencode.ProviderErrors (this package imports no model code; a test
// there compares the two) and the enum of the schemas.
var providerErrors = []string{
	"APIError",
	"ModelNotFoundError",
	"ProviderAuthError",
	"ProviderModelNotFoundError",
	"provider.auth",
	"provider.budget-limit",
	"provider.chatgpt-limit",
	"provider.chatgpt-workspace-limit",
	"provider.content-filter",
	"provider.error",
	"provider.free-limit",
	"provider.go-limit",
	"provider.internal",
	"provider.invalid-output",
	"provider.invalid-request",
	"provider.model-budget-limit",
	"provider.no-route",
	"provider.quota",
	"provider.rate-limit",
	"provider.timeout",
	"provider.transport",
	"provider.unknown",
	"provider.unsupported-operation",
}

// ProviderErrors is the list of provider error types recorded as they are.
func ProviderErrors() []string { return slices.Clone(providerErrors) }

// validProviderError reports whether s is a recordable provider error type.
func validProviderError(s string) bool { return s == "other" || slices.Contains(providerErrors, s) }

// ValidCallProvider reports whether a call's provider detail is absent or
// belongs to a call that ended for its provider: a status 100..599 and a
// known error type (or "other"), each optional; a call not sent for an earlier
// failure carries no request digest or size, OpenCode version or usage, and
// neither does one not sent for the step limit's hold (StepEarlier).
func ValidCallProvider(c Call) bool {
	if c.StepEarlier && (c.Outcome != StepTimeoutOutcome || c.RequestDigest != "" || c.RequestBytes != 0 || c.Version != "" || c.Usage != nil || len(c.ToolCalls) != 0) {
		return false
	}
	if c.ProviderStatus == 0 && c.ProviderError == "" && !c.ProviderEarlier {
		return true
	}
	if !ProviderOutcome(c.Outcome) || (c.ProviderStatus != 0 && (c.ProviderStatus < 100 || c.ProviderStatus > 599)) ||
		(c.ProviderError != "" && !validProviderError(c.ProviderError)) {
		return false
	}
	return !c.ProviderEarlier || (c.RequestDigest == "" && c.RequestBytes == 0 && c.Version == "" && c.Usage == nil && len(c.ToolCalls) == 0)
}

// SliceRef names the review slice of a 0.3 record and the modules its
// files belong to.
type SliceRef struct {
	Key     string   `json:"key"`
	Modules []string `json:"modules"`
}

// Record is one stage artifact of the review.
type Record struct {
	Schema    string  `json:"schema_version"`
	Pack      PackRef `json:"pack"`
	Snapshot  string  `json:"snapshot_manifest_digest"`
	RunID     string  `json:"run_id"`
	AttemptID string  `json:"attempt_id"`
	Stage     string  `json:"stage"`
	// Slice is set on 0.3 records only (nil is omitted, so 0.2 bytes do not
	// change).
	Slice               *SliceRef               `json:"slice,omitempty"`
	Outcome             string                  `json:"outcome"`
	FailureReason       string                  `json:"failure_reason,omitempty"`
	Upstream            []Upstream              `json:"upstream"`
	Evidence            []Excerpt               `json:"evidence"`
	Observations        []ObservationRef        `json:"observations"`
	EnvironmentNotes    []EnvironmentNote       `json:"environment_notes,omitempty"`
	Contracts           []Contract              `json:"contracts,omitempty"`
	Conflicts           []Conflict              `json:"conflicts,omitempty"`
	Questions           []Question              `json:"questions,omitempty"`
	InstructionNotes    []InstructionNote       `json:"instruction_notes,omitempty"`
	DocumentQuality     []DocumentQuality       `json:"document_quality,omitempty"`
	WorkflowSelections  []WorkflowSelection     `json:"workflow_selections,omitempty"`
	WorkflowReading     *WorkflowReading        `json:"workflow_reading,omitempty"`
	Strengths           []Strength              `json:"strengths,omitempty"`
	ContractComparisons []ContractComparison    `json:"contract_comparisons,omitempty"`
	PartialSupport      *ContractPartialSupport `json:"partial_support,omitempty"`
	ContractProbe       *ContractProbe          `json:"contract_probe,omitempty"`
	Candidates          []Candidate             `json:"candidates,omitempty"`
	Limits              []InterpretationLimit   `json:"interpretation_limits,omitempty"`
	Verifications       []Verification          `json:"verifications,omitempty"`
	// TriageGroups are the diagnostic groups of a triage record (0.8).
	TriageGroups []TriageGroup `json:"triage_groups,omitempty"`
	// LeadLimit is how many leads the investigate request offered
	// (MaxLeads; absent when it offered none), Leads are the investigation's
	// leads with their resolution and LeadFollowup what a follow-up sent and
	// decided (0.9).
	LeadLimit    int           `json:"lead_limit,omitempty"`
	Leads        []Lead        `json:"leads,omitempty"`
	LeadFollowup *LeadFollowup `json:"lead_followup,omitempty"`
	// SearchShown names the files, with their line numbers where known,
	// that searches showed the model when their tool calls could not be
	// stored (LimExplorationReduced): what the model was shown stays
	// recorded.
	SearchShown []ShownLines `json:"search_shown,omitempty"`
	// ChangeContext is the pull-request change an investigate or verify
	// request described (change.go); absent for every other record.
	ChangeContext *ChangeRef `json:"change_context,omitempty"`
	// ReviewOptions are the comparison options the attempt ran with, sorted
	// (docs/REVIEW.md#조사-분리와-보충-후보); absent when none was on.
	ReviewOptions []string `json:"review_options,omitempty"`
	// Passes are the whole-run investigation's purpose exchanges, RepositoryMap
	// what an investigation request's map held, and SupplementTrimmed the
	// excerpts the supplementary instructions displaced from an
	// investigation request.
	Passes            []Pass         `json:"passes,omitempty"`
	RepositoryMap     *RepositoryMap `json:"repository_map,omitempty"`
	SupplementTrimmed int            `json:"supplement_trimmed_excerpts,omitempty"`
	// SupplementRepairItems counts the repair items review_supplements
	// named in a contract follow-up's rejected outputs.
	SupplementRepairItems int `json:"supplement_repair_items,omitempty"`
	// OutOfPlaceComparisons counts the contract comparisons and probe a
	// split investigation's defect exchange answered although its contract
	// asks for none: left out, with LimComparisonsOutOfPlace.
	OutOfPlaceComparisons int      `json:"out_of_place_comparisons,omitempty"`
	Limitations           []string `json:"limitations"`
	Calls                 []Call   `json:"calls"`
	// Session is the session part of a 0.10 record (session.go); absent
	// on every other record.
	Session *Session `json:"session,omitempty"`
	// Recheck is the recheck part of a 0.10 record (recheck.go); absent on
	// every other record.
	Recheck *Recheck `json:"recheck,omitempty"`
}

// Accepted reports whether the record carries an accepted stage result.
func (r Record) Accepted() bool { return r.Outcome == OutcomeAccepted }

// bounds are the limits a record version enforces.
type bounds struct {
	evidence     int
	observations int
	lines        int // lines of one evidence entry (a cited range: MaxCitedLines)
	text         int
	mechanism    int // 0: no mechanism field
	listText     int
	candidates   int // investigate candidates of one record
	origins      map[string]bool
	ids          *regexp.Regexp
}

func boundsOf(schema string) bounds {
	switch schema {
	case SchemaVersionCitedLines:
		return bounds{evidence: maxCitedEvidence, observations: maxObservations, lines: MaxSourceBytes, text: MaxProseText, mechanism: MaxMechanismText, listText: MaxProseText,
			candidates: MaxCandidates, origins: citedOrigins, ids: candidateIDRuleWide}
	case SchemaVersionLeads:
		return bounds{evidence: maxCitedEvidence, observations: maxObservations, lines: MaxSourceBytes, text: MaxProseText, mechanism: MaxMechanismText, listText: MaxProseText,
			candidates: MaxCandidates, origins: citedOrigins, ids: candidateIDRuleWide}
	case SchemaVersionTriage:
		return bounds{evidence: maxCitedEvidence, observations: MaxTriageObservations, lines: MaxSourceBytes, text: MaxProseText, mechanism: MaxMechanismText, listText: MaxProseText,
			candidates: MaxTriageGroups, origins: citedOrigins, ids: triageCandidID}
	}
	return bounds{evidence: maxEvidence, observations: maxObservations, lines: 80, text: maxText, listText: maxListText, candidates: 4, origins: origins, ids: candidateIDRule}
}

// ProseText bounds one model prose field to limit JSON-encoded bytes (and
// the credential and execution-claim rules of ModelText).
func ProseText(s string, limit int) bool {
	return SafeText(s) && JSONLen(s) <= limit && !ClaimsExecution(s)
}

var (
	candidateIDRule     = regexp.MustCompile(`^(investigate|interpret)_[1-4]$`)
	candidateIDRuleWide = regexp.MustCompile(`^(investigate|interpret)_([1-9]|1[0-6])$`)
	citedOrigins        = map[string]bool{"": true, "context": true, "caller": true, "test": true, "observation": true,
		OriginCited: true, OriginHeader: true, OriginDeclaration: true, OriginExplored: true}
	moduleRef     = regexp.MustCompile(`^(cpp|go|java|javascript|python|rust):(\.|[^:\x00-\x1f]+)$`)
	requirementID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}@[^@\x00-\x1f]+$`)
	observationID = regexp.MustCompile(`^obs_[0-9a-f]{20}$`)
	taskKey       = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	packID        = regexp.MustCompile(`^[a-z][a-z0-9.-]{0,63}$`)
	kinds         = map[string]bool{"code": true, "test": true, "document": true, "manifest": true}
	origins       = map[string]bool{"": true, "context": true, "caller": true, "test": true, "observation": true}
	// Upstream sources each stage may name. Interpret names analyzer tasks:
	// any task key outside the discovery and review namespaces (docs/ANALYZERS.md);
	// the report binds each to that task's accepted observations artifact.
	stageSources = map[string][]string{
		StageEnvironment: {"env.discover"},
		StageDocuments:   {"docs.discover"},
		StageInvestigate: {"review.environment", "review.documents"},
		StageInterpret:   {analyzerSource},
		StageLeads:       {"review.investigate"},
		StageVerify:      {"review.documents", "review.investigate", "review.interpret", TaskLeads},
	}
)

// Execution claims: affirmative past-tense statements of running, executing,
// passing tests or reproducing. Negations ("실행하지 않았다") and reported
// speech ("실행했다고 볼 수 없다") do not match. This is a heuristic guard on
// model prose, not a proof that a claim is absent.
var executionClaim = regexp.MustCompile(`(재현|실행|통과)(됨|된 것|되는 것)[을를] 확인(했|하였)|(재현|실행|구동|통과)(했|하였|됐|되었|해 ?봤|해 ?보았|해 ?본 결과)(다|고|으며|음|습니다|으나|지만|으므로|는데)?(?:[.,!\s)]|$)|(?i:\b(?:i|we)\s+(?:have\s+)?(?:ran|run|executed|reproduced|re-ran)\b)|(?i:\b(?:successfully|was|were|been)\s+reproduced\b)|(?i:\btests?\s+(?:passed|have\s+passed)\b)`)

// ClaimsExecution reports model prose that claims an execution or a
// reproduction the platform never performed.
func ClaimsExecution(s string) bool { return executionClaim.MatchString(s) }

// ValidCallEffort reports whether a call record's effort is one of
// domain.ModelEfforts or empty (no effort sent).
func ValidCallEffort(s string) bool { return s == "" || domain.ValidModelEffort(s) }

// MaxCallOutputCap is the largest output cap a call declares
// (opencode.MaxOutputTokens).
const MaxCallOutputCap = 65536

// ValidCallOutputCap reports whether a call record's output cap is absent
// (0) or, on a call that ended at its cap (model_output_incomplete, or
// StepOutputCapOutcome for a session-role message), 1..MaxCallOutputCap.
func ValidCallOutputCap(outputCap int, outcome string) bool {
	return outputCap == 0 || ((outcome == "model_output_incomplete" || outcome == StepOutputCapOutcome) && outputCap > 0 && outputCap <= MaxCallOutputCap)
}

// ModelText bounds one review model text field (JSON-encoded size, credentials,
// execution claims).
func ModelText(s string) bool {
	return SafeText(s) && JSONLen(s) <= maxText && !ClaimsExecution(s)
}

// JSONLen is the size of s encoded as a JSON string by encoding/json
// (HTML-escaped, so <, > and & take six bytes each).
func JSONLen(s string) int {
	b, _ := json.Marshal(s)
	return len(b)
}

// ValidScopePath accepts "." or a snapshot-relative path.
func ValidScopePath(p string) bool { return p == "." || domain.ValidateEvidencePath(p) == nil }

// ScopeUnder reports whether p is dir or lies below it.
func ScopeUnder(p, dir string) bool { return dir == "." || p == dir || strings.HasPrefix(p, dir+"/") }

// DocumentDir returns the containing directory of a snapshot-relative path.
func DocumentDir(p string) string {
	d := path.Dir(p)
	if d == "" {
		return "."
	}
	return d
}

// Decode strictly parses and validates a role record.
func Decode(body []byte, want Expect) (Record, error) {
	var r Record
	if len(body) > MaxBytes {
		return Record{}, invalid("record too large")
	}
	if err := domain.DecodeStrict(body, &r); err != nil {
		return Record{}, invalid("not strict JSON: %v", err)
	}
	if err := Validate(r, want); err != nil {
		return Record{}, err
	}
	return r, nil
}

// Marshal validates before encoding.
func Marshal(r Record, want Expect) ([]byte, error) {
	if err := Validate(r, want); err != nil {
		return nil, err
	}
	b, err := json.Marshal(r)
	if err != nil || len(b) > MaxBytes {
		return nil, invalid("record encoding")
	}
	return b, nil
}

// Validate checks a role record against the attempt and snapshot manifest.
// Model content is checked again with the worker's rules, so a decoder never
// accepts what the worker would have rejected.
func Validate(r Record, want Expect) error {
	if r.Schema == SchemaVersionSession {
		if r.Stage == StageRecheck {
			return validateRecheck(r, want)
		}
		return validateSession(r, want)
	}
	if r.Session != nil || r.Stage == StageSession || r.Recheck != nil || r.Stage == StageRecheck {
		return invalid("session content on an excerpt-path record")
	}
	switch r.Schema {
	case SchemaVersion:
		if r.Slice != nil || want.Slice != "" || r.Stage == StageContract || r.ContractProbe != nil {
			return invalid("slice reference on a whole-run record")
		}
	case SchemaVersionSlice:
		if err := checkSlice(r, want); err != nil {
			return err
		}
		if r.ContractProbe != nil {
			return invalid("contract probe on a slice")
		}
	case SchemaVersionContract:
		if r.Slice != nil || want.Slice != "" || (r.Stage != StageContract && (r.Stage != StageInvestigate || r.ContractProbe == nil)) {
			return invalid("contract record version")
		}
	case SchemaVersionWorkflow:
		if r.Slice != nil || want.Slice != "" || r.ContractProbe != nil {
			return invalid("workflow record version")
		}
	case SchemaVersionWorkflowReading:
		if r.Slice != nil || want.Slice != "" || r.Stage != StageInvestigate || !r.Accepted() || r.WorkflowReading == nil {
			return invalid("workflow reading requires an accepted global investigation")
		}
	case SchemaVersionCitedLines:
		if (r.Slice != nil) != (want.Slice != "") {
			return invalid("slice reference")
		}
		if r.Slice != nil {
			if err := checkSlice(r, want); err != nil {
				return err
			}
			if r.ContractProbe != nil || r.WorkflowReading != nil || r.WorkflowSelections != nil {
				return invalid("whole-run content on a slice")
			}
		}
		if r.WorkflowReading != nil && (r.Stage != StageInvestigate || !r.Accepted()) {
			return invalid("workflow reading requires an accepted global investigation")
		}
	case SchemaVersionLeads:
		if (r.Slice != nil) != (want.Slice != "") {
			return invalid("slice reference")
		}
		if r.Slice != nil {
			if err := checkSlice(r, want); err != nil {
				return err
			}
			if r.ContractProbe != nil || r.WorkflowReading != nil || r.WorkflowSelections != nil {
				return invalid("whole-run content on a slice")
			}
		}
		if r.Stage == StageLeads && (r.ContractProbe != nil || r.WorkflowReading != nil || r.WorkflowSelections != nil || r.ContractComparisons != nil || r.Strengths != nil) {
			return invalid("investigation content on a lead follow-up")
		}
		if r.WorkflowReading != nil && (r.Stage != StageInvestigate || !r.Accepted()) {
			return invalid("workflow reading requires an accepted global investigation")
		}
	case SchemaVersionTriage:
		if err := checkTriageSlot(r, want); err != nil {
			return err
		}
		if r.ContractProbe != nil || r.WorkflowReading != nil || r.WorkflowSelections != nil || r.ContractComparisons != nil {
			return invalid("whole-run content on a triage record")
		}
	default:
		return invalid("schema_version")
	}
	b := boundsOf(r.Schema)
	switch {
	case (r.Stage != StageContract && r.Stage != StageTriage && r.Stage != StageLeads && !slices.Contains(Stages, r.Stage)) || (want.Stage != "" && want.Stage != r.Stage) ||
		(r.Stage == StageTriage && r.Schema != SchemaVersionTriage) || (r.Stage == StageLeads && r.Schema != SchemaVersionLeads):
		return invalid("stage")
	case !packID.MatchString(r.Pack.ID) || !version.MatchString(r.Pack.Version):
		return invalid("pack identity")
	case !hex64.MatchString(r.Snapshot) || !domain.ValidID(r.RunID) || !domain.ValidID(r.AttemptID):
		return invalid("snapshot or attempt identifiers")
	case want.Lookup == nil || r.Snapshot != want.Snapshot || r.RunID != want.RunID || r.AttemptID != want.AttemptID:
		return invalid("record belongs to another snapshot or attempt")
	case r.Upstream == nil || r.Evidence == nil || r.Observations == nil || r.Limitations == nil || r.Calls == nil:
		return invalid("missing list")
	case len(r.Evidence)-exploredEvidence(r) > b.evidence || len(r.Observations) > b.observations:
		return invalid("input size")
	case !codes(r.Limitations):
		return invalid("limitations")
	}
	switch r.Outcome {
	case OutcomeAccepted:
		if r.FailureReason != "" {
			return invalid("accepted record with failure_reason")
		}
	case OutcomeFailed:
		if !ValidCode(r.FailureReason) {
			return invalid("failed record without failure_reason")
		}
	default:
		return invalid("outcome")
	}
	if err := checkUpstream(r); err != nil {
		return err
	}
	if err := checkChangeRef(r); err != nil {
		return err
	}
	catalog := map[string]Excerpt{}
	for _, e := range r.Evidence {
		check := checkExcerpt(e, r.Snapshot, want.Lookup, b)
		if e.Kind == KindRemoved {
			check = checkRemovedExcerpt(e, r.Snapshot, r.ChangeContext)
		}
		if err := check; err != nil {
			return err
		}
		if _, dup := catalog[e.ID]; dup {
			return invalid("duplicate evidence id")
		}
		catalog[e.ID] = e
	}
	observations := map[string]ObservationRef{}
	for _, o := range r.Observations {
		if !observationID.MatchString(o.ID) || !taskKey.MatchString(o.TaskKey) || !ValidCode(strings.ReplaceAll(o.Tool, ".", "_")) || o.RuleID == "" || len(o.RuleID) > 64 ||
			(o.Path != "" && domain.ValidateEvidencePath(o.Path) != nil) || o.StartLine < 0 || (o.Path == "") != (o.StartLine == 0) {
			return invalid("observation reference")
		}
		if _, dup := observations[o.ID]; dup {
			return invalid("duplicate observation")
		}
		observations[o.ID] = o
	}
	if err := checkCitedRanges(r); err != nil {
		return err
	}
	if err := checkStageContent(r, catalog, observations, b); err != nil {
		return err
	}
	// The marker of a candidate that was not sent to verification is the
	// platform's decision from its evidence and the scope.
	if r.Stage == StageVerify && PackSetsAside(r.Pack.Version) && want.ShippedSource != nil && !NotShippedMatches(r.Candidates, r.Verifications, catalog, *want.ShippedSource) {
		return invalid("candidate_not_shipped does not match the evidence of the candidates")
	}
	if err := checkTriage(r, catalog, observations, b); err != nil {
		return err
	}
	if err := checkLeads(r, catalog, r.Snapshot, want.Lookup, b); err != nil {
		return err
	}
	if err := checkInsights(r, catalog, b); err != nil {
		return err
	}
	if err := checkWorkflowSelections(r); err != nil {
		return err
	}
	if err := checkWorkflowReading(r, catalog); err != nil {
		return err
	}
	if err := checkExploration(r, catalog); err != nil {
		return inPart(PartCall, err)
	}
	if err := checkOptions(r); err != nil {
		return err
	}
	return inPart(PartCall, checkCalls(r))
}

// analyzerSource marks the interpret stage's upstream rule in stageSources.
const analyzerSource = "(analyzer task)"

// Review slices (docs/REVIEW.md#모듈-단위-검토-분할).
const (
	// TaskScope is the review.scope task: it fixes the slice inputs and
	// makes no model call.
	TaskScope = "review.scope"
	// MaxSliceModules bounds the modules of one slice (a slice holds at most
	// eight files).
	MaxSliceModules = 8
)

var sliceKey = regexp.MustCompile(`^s(00[1-9]|0[1-9][0-9]|[1-9][0-9]{2})$`)

// ValidSliceKey accepts s001 through s999.
func ValidSliceKey(k string) bool { return sliceKey.MatchString(k) }

// SliceTask splits a slice task key (review.investigate.s001,
// review.verify.s001) into its stage and slice key.
func SliceTask(key string) (stage, slice string, ok bool) {
	rest, found := strings.CutPrefix(key, "review.")
	if !found {
		return "", "", false
	}
	stage, slice, found = strings.Cut(rest, ".")
	if !found || (stage != StageInvestigate && stage != StageVerify) || !ValidSliceKey(slice) {
		return "", "", false
	}
	return stage, slice, true
}

// ValidModuleRef accepts a module ID <ecosystem>:<dir>.
func ValidModuleRef(id string) bool {
	_, dir, _ := strings.Cut(id, ":")
	return moduleRef.MatchString(id) && (dir == "." || domain.ValidateEvidencePath(dir) == nil)
}

// checkSlice validates the slice reference of a 0.3 record: an investigate
// or verify stage of the expected slice, with one to MaxSliceModules sorted
// distinct module IDs.
func checkSlice(r Record, want Expect) error {
	s := r.Slice
	switch {
	case s == nil || s.Modules == nil:
		return invalid("slice record without its slice")
	case r.Stage != StageInvestigate && r.Stage != StageVerify && r.Stage != StageLeads:
		return invalid("slice stage")
	case !ValidSliceKey(s.Key) || s.Key != want.Slice:
		return invalid("slice key")
	case len(s.Modules) == 0 || len(s.Modules) > MaxSliceModules || !slices.IsSorted(s.Modules):
		return invalid("slice modules")
	}
	for i, m := range s.Modules {
		if !ValidModuleRef(m) || (i > 0 && s.Modules[i-1] == m) {
			return invalid("slice module")
		}
	}
	return nil
}

// upstreamSources are the sources a record's stage may name: a slice
// investigate also reads review.scope; a slice verify reads the documents
// record, its own slice's investigate record and review.scope.
func upstreamSources(r Record) []string {
	if r.Slice == nil {
		return stageSources[r.Stage]
	}
	if r.Schema == SchemaVersionTriage {
		// A triage slot reads the analyzer tasks and the whole-run
		// interpretation (whose hypotheses it leaves out); its verify reads
		// the documents record and the slot's triage record.
		if r.Stage == StageTriage {
			return []string{analyzerSource, "review." + StageInterpret}
		}
		return []string{"review.documents", "review." + StageTriage + "." + r.Slice.Key}
	}
	switch r.Stage {
	case StageInvestigate:
		return []string{"review.environment", "review.documents", TaskScope}
	case StageLeads:
		return []string{"review.investigate." + r.Slice.Key, TaskScope}
	}
	return []string{"review.documents", "review.investigate." + r.Slice.Key, TaskScope, LeadsTaskKey(r.Slice.Key)}
}

// AnalyzerTaskKey reports whether key can name an analyzer task: a valid
// task key outside discovery, dependencies, test execution and model review.
func AnalyzerTaskKey(key string) bool {
	return taskKey.MatchString(key) && key != "env.discover" && key != "docs.discover" &&
		!strings.HasPrefix(key, "review.") && !strings.HasPrefix(key, "deps.") && !strings.HasPrefix(key, "test.")
}

func checkUpstream(r Record) error {
	seen := map[string]bool{}
	for _, u := range r.Upstream {
		allowed := false
		for _, s := range upstreamSources(r) {
			allowed = allowed || u.Source == s || (s == analyzerSource && AnalyzerTaskKey(u.Source))
		}
		if r.Stage == StageContract {
			_, _, isSlice := SliceTask(u.Source)
			allowed = u.Source == "review.documents" || u.Source == "review.investigate" || u.Source == TaskScope || isSlice
		}
		if !allowed || seen[u.Source] {
			return invalid("upstream source")
		}
		seen[u.Source] = true
		switch u.State {
		case UpstreamAccepted:
			if !hex64.MatchString(u.SHA256) || u.Reason != "" {
				return invalid("accepted upstream without its artifact digest")
			}
		case UpstreamSkipped, UpstreamFailed, UpstreamUnavailable:
			if u.SHA256 != "" || !ValidCode(u.Reason) {
				return invalid("upstream state")
			}
		default:
			return invalid("upstream state")
		}
	}
	if r.Stage == StageContract {
		return checkContractUpstream(r, seen)
	}
	return nil
}

func checkExcerpt(e Excerpt, snapshot string, lookup func(string) (string, bool), b bounds) error {
	lines := b.lines
	if e.Origin == OriginCited {
		lines = MaxCitedLines
	}
	switch {
	case domain.ValidateEvidencePath(e.Path) != nil || !hex64.MatchString(e.SHA256) || e.Start < 1 || e.End < e.Start || e.End-e.Start+1 > lines:
		return invalid("evidence location")
	case !kinds[e.Kind] || !b.origins[e.Origin] || e.Text != "" || e.Within != "" || (e.Symbol != "" && !symbol.MatchString(e.Symbol)):
		return invalid("evidence attributes")
	case (e.Origin == OriginCited || e.Origin == OriginHeader || e.Origin == OriginDeclaration) && (e.Kind != "code" && e.Kind != "test"):
		return invalid("evidence origin")
	case (e.Kind == "code" || e.Kind == "test") && !sourceKindMatches(e.Path, e.Kind):
		return invalid("evidence kind")
	case (e.Origin == "caller" || e.Origin == "test") != (e.Symbol != "") || (e.Origin == "test" && e.Kind != "test") || (e.Origin == "caller" && e.Kind != "code"):
		return invalid("evidence origin")
	case (e.Kind == "document" || e.Kind == "manifest") && e.Origin != "" && (e.Kind != "document" || e.Origin != OriginExplored):
		return invalid("evidence origin")
	case e.Kind == "document" && SourceEcosystem(e.Path) == "java" && !e.IsJavaAPIDocument():
		return invalid("Java document evidence path")
	case e.ID != ExcerptID(snapshot, e.Path, e.SHA256, e.Start, e.End):
		return invalid("evidence id is not bound to its location")
	}
	if sha, ok := lookup(e.Path); !ok || sha != e.SHA256 {
		return invalid("evidence path or blob not in snapshot")
	}
	if !e.ValidDirectivePath() {
		return invalid("evidence directive path")
	}
	if !e.ValidPackageReference(false) {
		return invalid("evidence package reference")
	}
	if p := e.PackageReference; !p.IsZero() {
		manifest, manifestOK := lookup(p.ManifestPath)
		entry, entryOK := lookup(p.EntryPath)
		if !manifestOK || !entryOK || manifest != p.ManifestSHA256 || entry != p.EntrySHA256 {
			return invalid("evidence package blobs not in snapshot")
		}
	}
	if e.DirectivePath != "" {
		if _, ok := lookup(e.DirectivePath); !ok {
			return invalid("directive path not in snapshot")
		}
	}
	return nil
}

// refs checks 1..max unique IDs of the catalog whose kinds are in want.
func refs(ids []string, catalog map[string]Excerpt, max int, want ...string) bool {
	if len(ids) == 0 || len(ids) > max || !idsOK(ids, catalog, max) {
		return false
	}
	for _, id := range ids {
		if !slices.Contains(want, catalog[id].Kind) {
			return false
		}
	}
	return true
}

// docsCover reports whether every cited document applies to scope: a rule
// of a sub-directory is never generalized to a parent or the repository.
func docsCover(ids []string, catalog map[string]Excerpt, scope string) bool {
	for _, id := range ids {
		if !ScopeUnder(scope, catalog[id].DocumentScope()) {
			return false
		}
	}
	return true
}

func checkStageContent(r Record, catalog map[string]Excerpt, observations map[string]ObservationRef, b bounds) error {
	empty := func(n ...int) bool {
		for _, v := range n {
			if v != 0 {
				return false
			}
		}
		return true
	}
	notes, docs := len(r.EnvironmentNotes), len(r.Contracts)+len(r.Conflicts)+len(r.Questions)+len(r.InstructionNotes)
	failed := r.Outcome == OutcomeFailed
	switch r.Stage {
	case StageEnvironment:
		if !empty(docs, len(r.Candidates), len(r.Limits), len(r.Verifications), len(r.Observations)) || notes > 4 || (failed && notes != 0) || (!failed && notes == 0) {
			return invalid("environment content")
		}
	case StageDocuments:
		if !empty(notes, len(r.Candidates), len(r.Limits), len(r.Verifications), len(r.Observations)) || (failed && docs != 0) ||
			len(r.Contracts) > 6 || len(r.Conflicts) > 3 || len(r.Questions) > 4 || len(r.InstructionNotes) > 3 {
			return invalid("documents content")
		}
	case StageInvestigate:
		if !empty(notes, docs, len(r.Limits), len(r.Verifications), len(r.Observations)) || len(r.Candidates) > b.candidates || (failed && len(r.Candidates) != 0) {
			return invalid("investigate content")
		}
	case StageInterpret:
		if !empty(notes, docs, len(r.Verifications)) || len(r.Candidates) > 2 || len(r.Limits) > 3 || len(r.Observations) == 0 ||
			(failed && len(r.Candidates)+len(r.Limits) != 0) || (!failed && len(r.Candidates)+len(r.Limits) == 0) {
			return invalid("interpret content")
		}
	case StageVerify:
		if !empty(notes, docs, len(r.Limits)) || len(r.Candidates) > b.candidates+2 || len(r.Verifications) != len(r.Candidates) {
			return invalid("verify content")
		}
	case StageContract:
		if !empty(notes, docs, len(r.Candidates), len(r.Limits), len(r.Verifications), len(r.Observations)) {
			return invalid("contract content")
		}
	case StageLeads:
		if !empty(notes, docs, len(r.Limits), len(r.Verifications), len(r.Observations)) || len(r.Candidates) > b.candidates || (failed && len(r.Candidates) != 0) {
			return invalid("lead follow-up content")
		}
	case StageTriage:
		// A failed record may hold no group: its request could not be built.
		if !empty(notes, docs, len(r.Limits), len(r.Verifications)) || len(r.Candidates) > b.candidates || (len(r.TriageGroups) == 0 && r.Outcome != OutcomeFailed) {
			return invalid("triage content")
		}
	}
	for _, n := range r.EnvironmentNotes {
		if !moduleRef.MatchString(n.Module) || n.RequirementIDs == nil || n.EvidenceIDs == nil || len(n.RequirementIDs) > 4 ||
			!ProseText(n.AffectedChecks, b.text) || !ProseText(n.StillCheckable, b.text) || !ProseText(n.NeededObservation, b.text) {
			return invalid("environment note")
		}
		_, dir, _ := strings.Cut(n.Module, ":")
		for i, id := range n.RequirementIDs {
			_, p, _ := strings.Cut(id, "@")
			if !requirementID.MatchString(id) || DocumentDir(p) != dir || slices.Contains(n.RequirementIDs[:i], id) {
				return invalid("environment note requirement of another module or duplicate")
			}
		}
		if (len(n.EvidenceIDs) > 0 && !refs(n.EvidenceIDs, catalog, 4, "manifest")) || (len(n.RequirementIDs) > 0) != (len(n.EvidenceIDs) > 0) {
			return invalid("environment note evidence")
		}
		for _, id := range n.EvidenceIDs {
			if DocumentDir(catalog[id].Path) != dir {
				return invalid("environment note evidence of another module")
			}
		}
	}
	for _, c := range r.Contracts {
		if !ProseText(c.Statement, b.text) || !ValidScopePath(c.AppliesTo) || !refs(c.EvidenceIDs, catalog, 4, "document") ||
			!DocumentClaimCovers(c.EvidenceIDs, catalog, c.AppliesTo, c.Statement) {
			return invalid("contract")
		}
	}
	for _, c := range r.Conflicts {
		if !ProseText(c.Summary, b.text) || !ProseText(c.Impact, b.text) || !ValidScopePath(c.Scope) || !refs(c.FirstEvidence, catalog, 3, "document") || !refs(c.SecondEvidence, catalog, 3, "document") ||
			!docsCover(c.FirstEvidence, catalog, c.Scope) || !docsCover(c.SecondEvidence, catalog, c.Scope) {
			return invalid("conflict")
		}
		for _, a := range c.FirstEvidence {
			for _, b := range c.SecondEvidence {
				if catalog[a].DocumentPath() == catalog[b].DocumentPath() {
					return invalid("conflict sides cite the same document")
				}
			}
		}
	}
	for _, q := range r.Questions {
		if !ProseText(q.Question, b.text) || !ValidScopePath(q.AppliesTo) || !refs(q.EvidenceIDs, catalog, 4, "document") ||
			!DocumentClaimCovers(q.EvidenceIDs, catalog, q.AppliesTo, q.Question) {
			return invalid("question")
		}
	}
	for _, n := range r.InstructionNotes {
		if !ProseText(n.Note, b.text) || !refs(n.EvidenceIDs, catalog, 3, "document") {
			return invalid("instruction note")
		}
	}
	if err := checkCandidates(r, catalog, observations, b); err != nil {
		return inPart(PartCandidate, err)
	}
	for _, l := range r.Limits {
		if !ProseText(l.Statement, b.text) || len(l.ObservationIDs) == 0 || len(l.ObservationIDs) > 4 {
			return invalid("interpretation limit")
		}
		for i, id := range l.ObservationIDs {
			if _, ok := observations[id]; !ok || slices.Contains(l.ObservationIDs[:i], id) {
				return invalid("interpretation limit observation")
			}
		}
	}
	return nil
}

// checkCandidates checks an excerpt-path record's candidates and, on a
// verify record, their verifications.
func checkCandidates(r Record, catalog map[string]Excerpt, observations map[string]ObservationRef, b bounds) error {
	failed := r.Outcome == OutcomeFailed
	counts := map[string]int{}
	for _, c := range r.Candidates {
		counts[c.Origin]++
		if c.ID != fmt.Sprintf("%s_%d", c.Origin, counts[c.Origin]) || !b.ids.MatchString(c.ID) {
			return invalid("candidate id")
		}
		if (r.Stage == StageInvestigate || r.Stage == StageInterpret || r.Stage == StageTriage) && c.Origin != r.Stage {
			return invalid("candidate origin")
		}
		if r.Stage == StageLeads && c.Origin != StageInvestigate {
			return invalid("candidate origin")
		}
		if (r.Schema == SchemaVersionTriage) != (c.Origin == StageTriage) {
			return invalid("candidate origin")
		}
		// A refined investigate candidate of a lead follow-up, and the
		// verify record that checks it, may cite up to MaxRefinedEvidence;
		// checkLeadFollowup and LeadFollowupMatches bound it to refinements,
		// and the report takes a verify only with its upstream's candidates
		// unchanged.
		cite := MaxCandidateEvidence
		if (r.Stage == StageLeads || r.Stage == StageVerify) && c.Origin == StageInvestigate {
			cite = MaxRefinedEvidence
		}
		if !candidateTextWithin(c.CandidateText, b) || !refs(c.Evidence, catalog, cite, "code", "test", "document", KindRemoved) || !hasKind(c.Evidence, catalog, "code") ||
			(b.mechanism > 0 && (c.Origin == StageInvestigate || c.Origin == StageInterpret) && r.Stage == c.Origin && c.Mechanism == "") {
			return invalid("candidate %s", c.ID)
		}
		maxObs := 4
		if c.Origin == StageTriage {
			maxObs = MaxGroupObservations
		}
		if (c.Origin == StageInterpret || c.Origin == StageTriage) != (len(c.ObservationIDs) > 0) || len(c.ObservationIDs) > maxObs {
			return invalid("candidate observations")
		}
		for i, id := range c.ObservationIDs {
			if _, ok := observations[id]; !ok || slices.Contains(c.ObservationIDs[:i], id) {
				return invalid("candidate observation reference")
			}
		}
	}
	if r.Stage == StageVerify {
		// A slice verify checks its own slice's investigate candidates only.
		if counts[StageInterpret] > 2 || counts[StageInvestigate] > b.candidates || counts[StageTriage] > MaxTriageGroups || (r.Slice != nil && counts[StageInterpret] > 0) {
			return invalid("verify candidates")
		}
		reviewed := 0
		for i, v := range r.Verifications {
			if v.CandidateID != r.Candidates[i].ID {
				return invalid("verification order")
			}
			if err := CheckVerificationWithin(v, catalog, b.listText); err != nil {
				return err
			}
			for _, s := range append(append(append([]string{v.SeverityReason, v.Impact}, v.ValidConditions...), v.InvalidConditions...), append(v.UnresolvedAssumptions, v.NextVerification...)...) {
				if ClaimsExecution(s) {
					return invalid("verification claims an execution")
				}
			}
			if v.Verdict != VerdictUnreviewed {
				reviewed++
			}
		}
		// Candidates the platform did not send (LimCandidateNotShipped) are
		// not a verification the stage did or failed to complete.
		notSent := len(NotShippedSet(r.Verifications))
		if (failed && reviewed != 0) || (!failed && len(r.Candidates) > 0 && reviewed == 0 && notSent != len(r.Candidates)) {
			return invalid("verification outcomes do not match stage")
		}
	}
	return nil
}

// CandidateTextOK bounds the prose of a review candidate of the earlier
// record versions (no mechanism).
func CandidateTextOK(c CandidateText) bool { return candidateTextWithin(c, boundsOf(SchemaVersion)) }

// CandidateTextWithin bounds the prose of a review candidate: text per field
// and mechanism for the optional mechanism (0 forbids one).
func CandidateTextWithin(c CandidateText, text, mechanism int) bool {
	return candidateTextWithin(c, bounds{text: text, mechanism: mechanism})
}

func candidateTextWithin(c CandidateText, b bounds) bool {
	if c.Mechanism != "" && (b.mechanism == 0 || !ProseText(c.Mechanism, b.mechanism)) {
		return false
	}
	return ProseText(c.Title, b.text) && ProseText(c.Condition, b.text) && ProseText(c.Impact, b.text) &&
		ProseText(c.Improvement, b.text) && ProseText(c.Counterpoint, b.text)
}

// checkCitedRanges keeps a cited range inside what the record sent: every
// excerpt of origin cited lies within another excerpt of the same blob that
// is not itself a citation. A verifier also carries the cited ranges of its
// candidates as they came (the report binds them to the upstream record),
// and may narrow one of those further.
func checkCitedRanges(r Record) error {
	cited := map[string]bool{}
	if r.Stage == StageVerify || r.Stage == StageLeads {
		for _, c := range r.Candidates {
			for _, id := range c.Evidence {
				cited[id] = true
			}
		}
	}
	// A lead follow-up sends the cited lines of its leads and candidates as
	// excerpts of their own, as the investigation recorded them: an accepted
	// record lists what it sent, and a failed one records only what it sent.
	sent := map[string]bool{}
	if r.Stage == StageLeads {
		for _, e := range r.Evidence {
			sent[e.ID] = r.LeadFollowup == nil || slices.Contains(r.LeadFollowup.Sent, e.ID)
		}
	}
	for _, e := range r.Evidence {
		if e.Origin != OriginCited || cited[e.ID] || sent[e.ID] {
			continue
		}
		if !slices.ContainsFunc(r.Evidence, func(x Excerpt) bool {
			return (x.Origin != OriginCited || cited[x.ID] || sent[x.ID]) && x.ID != e.ID && x.Path == e.Path && x.SHA256 == e.SHA256 && x.Start <= e.Start && e.End <= x.End
		}) {
			return invalid("cited range outside the sent evidence")
		}
	}
	return nil
}

func checkCalls(r Record) error {
	purposes := r.Stage == StageInvestigate && r.Slice == nil && slices.ContainsFunc(r.Calls, func(c Call) bool { return slices.Contains(InvestigationPurposes, c.Purpose) })
	if purposes {
		if err := checkPurposeCalls(r); err != nil {
			return err
		}
	}
	if (!purposes && len(r.Calls) > RoleMaxCalls) || (r.Stage == StageContract && len(r.Calls) > ContractMaxCalls) || (r.Stage == StageLeads && len(r.Calls) > LeadsMaxCalls) {
		return invalid("too many calls")
	}
	accepted, degraded := false, slices.Contains(r.Limitations, LimOutputDegraded)
	for i, c := range r.Calls {
		if c.Role != r.Stage || c.Attempt != i+1 || c.SessionStep != "" || c.Run != 0 || !ValidCode(c.Outcome) || c.PackID != r.Pack.ID || c.PackVersion != r.Pack.Version ||
			!hex64.MatchString(c.PackDigest) || len(c.PackFiles) == 0 || len(c.PackFiles) > 24 || c.RequestBytes < 0 || c.OutputErrors == nil || !codes(c.OutputErrors) ||
			(c.Usage != nil && (c.Usage.Input < 0 || c.Usage.Output < 0)) {
			return invalid("call provenance")
		}
		for j, f := range c.PackFiles {
			if domain.ValidateEvidencePath(f) != nil || Sensitive([]byte(f)) || slices.Contains(c.PackFiles[:j], f) {
				return invalid("pack file")
			}
		}
		ok := c.Outcome == OutcomeAccepted
		last := i == len(r.Calls)-1
		extra := c.Purpose != ""
		if extra && purposes {
			// checkPurposeCalls placed it; its provenance is checked below.
		} else if extra && (c.Purpose != WorkflowSelectionPurpose || (r.Schema != SchemaVersionWorkflow && r.Schema != SchemaVersionCitedLines) ||
			r.Stage != StageDocuments || !r.Accepted() || !accepted || !last ||
			(ok && slices.ContainsFunc(c.OutputErrors, func(code string) bool { return !RecoveryCode(code) }))) {
			return invalid("workflow call sequence")
		}
		// The primary output is the last call but for the purpose calls
		// after it (a workflow selection, the investigation's exchanges).
		primaryLast := !slices.ContainsFunc(r.Calls[i+1:], func(c Call) bool { return c.Purpose == "" })
		// A verifier accepts candidates per item, so both of its calls may
		// carry accepted items; any other stage accepts one primary output,
		// the last one unless the platform degraded an earlier output after
		// the later calls failed (LimOutputDegraded).
		if ok && !extra && r.Stage != StageVerify && r.Stage != StageTriage && (accepted || (!degraded && (len(c.OutputErrors) != 0 || !primaryLast))) {
			return invalid("call sequence")
		}
		accepted = accepted || ok
		if (ok || c.Model != "") && !ValidModelIdentity(c.Model) {
			return invalid("model identity")
		}
		if !ValidCallEffort(c.Effort) {
			return invalid("model effort")
		}
		if !ValidCallOutputCap(c.OutputCap, c.Outcome) {
			return invalid("model output cap")
		}
		if !ValidCallProvider(c) {
			return invalid("model provider failure")
		}
		if (ok || c.Version != "") && !ValidClientVersion(c.Version) {
			return invalid("model client version")
		}
		if (ok || c.RequestDigest != "" || c.Usage != nil) && !hex64.MatchString(c.RequestDigest) {
			return invalid("request digest")
		}
	}
	// A verify record with nothing to send makes no call: no candidate at
	// all, or only candidates the platform did not send (LimCandidateNotShipped).
	noCall := r.Stage == StageVerify && (len(r.Candidates) == 0 || len(NotShippedSet(r.Verifications)) == len(r.Candidates))
	if noCall && len(r.Calls) != 0 {
		return invalid("empty verify with a call")
	}
	if r.Accepted() && !noCall && !accepted {
		return invalid("accepted record without an accepted call")
	}
	if !r.Accepted() && accepted {
		return invalid("failed record keeps an accepted call")
	}
	return nil
}

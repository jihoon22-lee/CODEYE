package record

import "slices"

// Codes a review section of a published report holds.

// Classifications of a triage group.
const (
	TriageProblem  = "problem"
	TriageHarmless = "harmless"
	TriageUnclear  = "unclear"
)

// Kinds of a direct review session: a plain one, and the one that compared
// the documents with the code.
const (
	SessionKindCode      = "code"
	SessionKindDocuments = "documents"
)

// Outcomes of a direct review session.
const (
	// SessionCompleted: the session ended its first message itself.
	SessionCompleted = "completed"
	// SessionTimeLimit: the first message reached its time limit and the
	// follow-up was answered or something was submitted.
	SessionTimeLimit = "time_limit"
	// SessionFailed: no usable result.
	SessionFailed    = "failed"
	SessionCancelled = "cancelled"
	// SessionRecoveryRequired: a process or the session's directory could
	// not be confirmed cleaned up.
	SessionRecoveryRequired = "recovery_required"
)

// SessionOutcomes lists the session outcomes.
var SessionOutcomes = []string{SessionCompleted, SessionTimeLimit, SessionFailed, SessionCancelled, SessionRecoveryRequired}

// Outcomes of a recheck: what its runs decided together.
const (
	// RecheckSupported: every planned run concluded that the claim stands.
	RecheckSupported = "supported"
	// RecheckRefuted: a run refuted the claim with a valid citation.
	RecheckRefuted = "refuted"
	// RecheckInconclusive: every planned run answered, not all of them that
	// the claim stands, and none refuted it.
	RecheckInconclusive = "inconclusive"
	// RecheckNotRechecked: a run failed and none refuted the claim.
	RecheckNotRechecked = "not_rechecked"
	// RecheckNotRun: the time of the recheck had passed before its turn.
	RecheckNotRun = "not_run"
)

// RecheckAnswered reports an outcome an answer decided.
func RecheckAnswered(outcome string) bool {
	return outcome == RecheckSupported || outcome == RecheckRefuted || outcome == RecheckInconclusive
}

// Refusal codes of a tool call that served nothing.
const (
	ToolNotInSnapshot = "not_in_snapshot"
	ToolExcluded      = "excluded_from_snapshot"
	ToolSymlink       = "symlink"
	ToolWithheld      = "secret_withheld"
	ToolOutsideScope  = "outside_scope"
	ToolOutsideChange = "outside_change"
	ToolGenerated     = "generated_file"
	ToolTooLarge      = "file_too_large"
	ToolUnreadable    = "unreadable"
	ToolInvalid       = "invalid_arguments"
	ToolBudget        = "exploration_budget_exhausted"
	// ToolLineTooLong: the first line asked for is longer than one read
	// served.
	ToolLineTooLong = "line_too_long"
	// ToolLineOverBudget: the first line asked for fits one read but not
	// what was left of the call's budget.
	ToolLineOverBudget = "line_exceeds_remaining_budget"
	// ToolNotProjectSource: a file below a build output or installed
	// dependency directory.
	ToolNotProjectSource = "not_project_source"
)

// ToolRefusals lists every refusal code.
var ToolRefusals = []string{ToolNotInSnapshot, ToolExcluded, ToolSymlink, ToolWithheld, ToolOutsideScope, ToolOutsideChange,
	ToolGenerated, ToolTooLarge, ToolUnreadable, ToolInvalid, ToolBudget, ToolLineTooLong, ToolNotProjectSource,
	ToolLineOverBudget}

// MaxToolCalls bounds the tool calls of one model call.
const MaxToolCalls = 96

// Options of the review, as a run named them.
const (
	OptionInvestigationPerspectives = "investigation_perspectives"
	OptionInvestigationSplit        = "investigation_split"
	OptionRepositoryMap             = "repository_map"
	OptionReviewSupplements         = "review_supplements"
)

// ReviewOptionNames are the option names, sorted.
var ReviewOptionNames = []string{OptionInvestigationPerspectives, OptionInvestigationSplit, OptionRepositoryMap, OptionReviewSupplements}

// Purposes of a further exchange of a review role: the comparison of the
// documented contracts, the second search for defects and the choice of the
// HTTP routes a document names.
const (
	ContractComparisonsPurpose = "contract_comparisons"
	DefectPerspectivesPurpose  = "defect_perspectives"
	WorkflowSelectionPurpose   = "workflow_selection"
)

// InvestigationPurposes are the purposes of the whole-run investigation.
var InvestigationPurposes = []string{ContractComparisonsPurpose, DefectPerspectivesPurpose}

// States of the repository map an investigation request carried.
const (
	MapSent      = "sent"
	MapNotNeeded = "not_needed"
	MapNoRoom    = "no_room"
	MapFailed    = "failed"
)

// MapTrim counts what trimming took off the repository map, step by step.
type MapTrim struct {
	Symbols   int `json:"symbols"`
	Relations int `json:"relations"`
	Files     int `json:"files"`
}

// What a follow-up did with a candidate: it kept, refined or contested each
// one and could add one per lead.
const (
	DispositionKept      = "kept"
	DispositionRefined   = "refined"
	DispositionAdded     = "added"
	DispositionContested = "contested"
)

// Dispositions lists what a follow-up did with a candidate.
var Dispositions = []string{DispositionKept, DispositionRefined, DispositionContested, DispositionAdded}

// Why a lead was not followed up.
const (
	// The investigation's request already carried what the lead needs.
	LeadInRequest = "lead_already_in_request"
	// The cited lines hold no call of the symbol (definition) or no
	// definition of it (callers).
	LeadSymbolNotAtAnchor = "lead_symbol_not_at_anchor"
	LeadDefinitionMissing = "lead_definition_not_found"
	LeadCallersMissing    = "lead_callers_not_found"
	// More than one declaration could be meant.
	LeadAmbiguous = "lead_ambiguous"
	// The location lies outside the run's scope, outside the files a pull
	// request changes, in a file the secrets screen withholds, in a
	// generated file or on another secondary path.
	LeadOutsideScope  = "lead_outside_scope"
	LeadOutsideChange = "lead_outside_change"
	LeadWithheld      = "lead_secret_withheld"
	LeadGenerated     = "lead_generated_file"
	LeadSecondary     = "lead_secondary_path"
	// The search for it reached its file or byte limit first.
	LeadScanLimit = "lead_scan_limit"
	// The follow-up had no room left for it.
	LeadOverCap    = "lead_over_cap"
	LeadLanguage   = "lead_language_unsupported"
	LeadReadFailed = "lead_read_failed"
)

// LeadReasons are the codes of an unresolved lead.
var LeadReasons = []string{LeadInRequest, LeadSymbolNotAtAnchor, LeadDefinitionMissing, LeadCallersMissing, LeadAmbiguous,
	LeadOutsideScope, LeadOutsideChange, LeadWithheld, LeadGenerated, LeadSecondary, LeadScanLimit, LeadOverCap, LeadLanguage, LeadReadFailed}

// LeadReason reports a code of an unresolved lead.
func LeadReason(code string) bool { return slices.Contains(LeadReasons, code) }

// Why a source file was in no review slice.
const (
	ScopeReasonWithheld = "secret_file_withheld"
	// ScopeReasonNotSecretScanned: the secrets analyzer did not show it read
	// the file; nothing was detected there.
	ScopeReasonNotSecretScanned = "source_file_not_secret_scanned"
	ScopeReasonUnreadable       = "source_file_unreadable"
	ScopeReasonTooLarge         = "source_file_too_large"
	ScopeReasonEmpty            = "source_file_empty"
	ScopeReasonLineLimit        = "review_line_input_limit"
	ScopeReasonSlotLimit        = "review_slice_limit"
	ScopeReasonBlankRange       = "source_blank_range"
)

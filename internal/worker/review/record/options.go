package record

import (
	"slices"
	"strings"
)

// The review's comparison options (docs/REVIEW.md#조사-분리와-보충-후보) as
// records name them; opencode.ReviewOptions holds the same names.
const (
	OptionInvestigationPerspectives = "investigation_perspectives"
	OptionInvestigationSplit        = "investigation_split"
	OptionRepositoryMap             = "repository_map"
	OptionReviewSupplements         = "review_supplements"
)

// ReviewOptionNames are the option names, sorted.
var ReviewOptionNames = []string{OptionInvestigationPerspectives, OptionInvestigationSplit, OptionRepositoryMap, OptionReviewSupplements}

// The purposes of the whole-run investigation's further exchanges: the
// document-contract comparison of a split investigation and the second
// defect exchange by perspectives. Each has its own call bound
// (PurposeMaxCalls) and is counted under PurposeTask in the attempt's call
// ledger.
const (
	ContractComparisonsPurpose = "contract_comparisons"
	DefectPerspectivesPurpose  = "defect_perspectives"
	// PurposeMaxCalls bounds one purpose exchange: its request and one
	// format repair or retry of a reply that was not JSON.
	PurposeMaxCalls = 2
	// MaxPerspectiveCandidates bounds the second defect exchange's
	// candidates.
	MaxPerspectiveCandidates = 4
)

// InvestigationPurposes are the purposes in the order a record holds them.
var InvestigationPurposes = []string{ContractComparisonsPurpose, DefectPerspectivesPurpose}

// PurposeTask is the call ledger's key of a purpose exchange of task.
func PurposeTask(task, purpose string) string { return task + "/" + purpose }

// purposeOf is the purpose of a ledger key made by PurposeTask.
func purposeOf(key string) (string, bool) {
	_, p, ok := strings.Cut(key, "/")
	return p, ok && slices.Contains(InvestigationPurposes, p)
}

// WholeRunCalls is the most the whole-run roles can call with options on:
// WholeRunMaxCalls and PurposeMaxCalls for each purpose exchange the
// options add.
func WholeRunCalls(options []string) int {
	n := WholeRunMaxCalls
	for _, o := range options {
		if o == OptionInvestigationSplit || o == OptionInvestigationPerspectives {
			n += PurposeMaxCalls
		}
	}
	return n
}

// validWholeRunCalls reports a whole_run_max_calls a scope artifact may
// record: the bound without options or with one or two purpose exchanges.
func validWholeRunCalls(n int) bool {
	return n == WholeRunMaxCalls || n == WholeRunMaxCalls+PurposeMaxCalls || n == WholeRunMaxCalls+2*PurposeMaxCalls
}

// Pass states and the reasons a purpose exchange was not sent.
const (
	PassAccepted = "accepted"
	PassRejected = "rejected"
	PassFailed   = "failed"
	PassNotSent  = "not_sent"

	PassNoContracts      = "no_contracts"
	PassCallBudget       = "call_budget"
	PassInputTooLarge    = "input_too_large"
	PassCandidateLimit   = "candidate_limit_reached"
	PassInputUnavailable = "input_unavailable"
)

// The limitations of a purpose exchange that ended without its result
// (rejected, failed, or not sent for a reason other than PassNoContracts
// or PassCandidateLimit): the task was accepted on its first exchange.
const (
	LimContractComparisonPassUnavailable = "contract_comparison_pass_unavailable"
	LimDefectPerspectivesPassUnavailable = "defect_perspectives_pass_unavailable"
	// LimSupplementsTrimmedInput: the supplementary instructions took room
	// a request's excerpts had without them (SupplementTrimmed counts the
	// excerpts).
	LimSupplementsTrimmedInput = "review_supplements_trimmed_input"
)

// PassLimitation is the limitation of purpose's exchange ending without
// its result.
func PassLimitation(purpose string) string {
	if purpose == ContractComparisonsPurpose {
		return LimContractComparisonPassUnavailable
	}
	return LimDefectPerspectivesPassUnavailable
}

// Pass is one purpose exchange of the whole-run investigation: how it ended
// and, for the second defect exchange, the candidates it returned, those
// the platform dropped as duplicates of the first exchange's and those it
// kept.
type Pass struct {
	Purpose    string `json:"purpose"`
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
	Calls      int    `json:"calls"`
	Returned   int    `json:"candidates_returned,omitempty"`
	Duplicates int    `json:"duplicates_dropped,omitempty"`
	Kept       int    `json:"candidates_kept,omitempty"`
}

// Repository map states.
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

// RepositoryMap is what an investigation request's repository map held;
// the map itself is not stored.
type RepositoryMap struct {
	State     string  `json:"state"`
	Files     int     `json:"files"`
	Symbols   int     `json:"symbols"`
	Relations int     `json:"relations"`
	Bytes     int     `json:"bytes"`
	Hidden    int     `json:"hidden_files"`
	Trimmed   MapTrim `json:"trimmed"`
	// Bounded: the computation stopped at one of its bounds.
	Bounded bool `json:"computation_bounded,omitempty"`
}

// checkOptions checks the option fields of a record: the sorted option
// names, the passes of a whole-run investigation, the repository map of an
// investigation and the supplements' trimming count.
func checkOptions(r Record) error {
	if r.ReviewOptions != nil {
		if len(r.ReviewOptions) == 0 || !slices.IsSorted(r.ReviewOptions) {
			return invalid("review options")
		}
		for i, o := range r.ReviewOptions {
			if !slices.Contains(ReviewOptionNames, o) || (i > 0 && r.ReviewOptions[i-1] == o) {
				return invalid("review options")
			}
		}
	}
	on := func(o string) bool { return slices.Contains(r.ReviewOptions, o) }
	if r.Passes != nil {
		if r.Stage != StageInvestigate || r.Slice != nil || !r.Accepted() || len(r.Passes) == 0 {
			return invalid("passes outside an accepted whole-run investigation")
		}
		last := -1
		for _, p := range r.Passes {
			at := slices.Index(InvestigationPurposes, p.Purpose)
			if at <= last {
				return invalid("pass order")
			}
			last = at
			if (p.Purpose == ContractComparisonsPurpose && !on(OptionInvestigationSplit)) || (p.Purpose == DefectPerspectivesPurpose && !on(OptionInvestigationPerspectives)) {
				return invalid("pass without its option")
			}
			calls := 0
			accepted := false
			for _, c := range r.Calls {
				if c.Purpose == p.Purpose {
					calls++
					accepted = accepted || c.Outcome == OutcomeAccepted
				}
			}
			if p.Calls != calls || p.Returned < 0 || p.Duplicates < 0 || p.Kept < 0 || p.Duplicates+p.Kept > p.Returned ||
				(p.Purpose != DefectPerspectivesPurpose && p.Returned != 0) {
				return invalid("pass counts")
			}
			unavailable := slices.Contains(r.Limitations, PassLimitation(p.Purpose))
			switch p.State {
			case PassAccepted:
				if !accepted || p.Reason != "" || unavailable {
					return invalid("accepted pass")
				}
			case PassRejected, PassFailed:
				if accepted || calls == 0 || !ValidCode(p.Reason) || p.Returned != 0 || !unavailable {
					return invalid("pass without its result")
				}
			case PassNotSent:
				quiet := p.Reason == PassNoContracts || p.Reason == PassCandidateLimit
				if calls != 0 || p.Returned != 0 || !slices.Contains([]string{PassNoContracts, PassCallBudget, PassInputTooLarge, PassCandidateLimit, PassInputUnavailable}, p.Reason) ||
					(p.Reason == PassNoContracts && p.Purpose != ContractComparisonsPurpose) || (p.Reason == PassCandidateLimit && p.Purpose != DefectPerspectivesPurpose) ||
					quiet == unavailable {
					return invalid("pass not sent")
				}
			default:
				return invalid("pass state")
			}
		}
	}
	for _, purpose := range InvestigationPurposes {
		if slices.ContainsFunc(r.Calls, func(c Call) bool { return c.Purpose == purpose }) && !slices.ContainsFunc(r.Passes, func(p Pass) bool { return p.Purpose == purpose }) {
			return invalid("purpose call without its pass")
		}
	}
	if m := r.RepositoryMap; m != nil {
		sent := m.State == MapSent
		switch {
		case r.Stage != StageInvestigate || !on(OptionRepositoryMap):
			return invalid("repository map outside an investigation with the option")
		case m.State != MapSent && m.State != MapNotNeeded && m.State != MapNoRoom && m.State != MapFailed:
			return invalid("repository map state")
		case m.Files < 0 || m.Symbols < 0 || m.Relations < 0 || m.Bytes < 0 || m.Hidden < 0 || m.Trimmed.Symbols < 0 || m.Trimmed.Relations < 0 || m.Trimmed.Files < 0:
			return invalid("repository map counts")
		case sent && (m.Files == 0 || m.Bytes == 0), !sent && (m.Files != 0 || m.Symbols != 0 || m.Relations != 0 || m.Bytes != 0 || m.Trimmed != MapTrim{}):
			return invalid("repository map counts")
		}
	}
	if r.SupplementRepairItems < 0 || (r.SupplementRepairItems > 0 && (r.Stage != StageContract || !on(OptionReviewSupplements))) {
		return invalid("supplement repair items")
	}
	if r.SupplementTrimmed < 0 || (r.SupplementTrimmed > 0) != slices.Contains(r.Limitations, LimSupplementsTrimmedInput) ||
		(r.SupplementTrimmed > 0 && !on(OptionReviewSupplements)) {
		return invalid("supplement trimming")
	}
	return nil
}

// checkPurposeCalls checks the calls of a whole-run investigation that
// holds purpose exchanges: the first exchange's calls (at most
// RoleMaxCalls, one accepted), then each purpose's calls in
// InvestigationPurposes order, contiguous, at most PurposeMaxCalls and at
// most one accepted, all after the accepted first exchange.
func checkPurposeCalls(r Record) error {
	primary := 0
	for primary < len(r.Calls) && r.Calls[primary].Purpose == "" {
		primary++
	}
	if primary > RoleMaxCalls || !slices.ContainsFunc(r.Calls[:primary], func(c Call) bool { return c.Outcome == OutcomeAccepted }) {
		return invalid("investigation call sequence")
	}
	last := -1
	for i := primary; i < len(r.Calls); {
		p := r.Calls[i].Purpose
		at := slices.Index(InvestigationPurposes, p)
		if at <= last {
			return invalid("purpose call sequence")
		}
		last = at
		n, accepted := 0, 0
		for ; i < len(r.Calls) && r.Calls[i].Purpose == p; i++ {
			n++
			if r.Calls[i].Outcome == OutcomeAccepted {
				accepted++
			}
		}
		if n > PurposeMaxCalls || accepted > 1 {
			return invalid("purpose call sequence")
		}
	}
	return nil
}

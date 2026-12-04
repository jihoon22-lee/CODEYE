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

// IsPurposeTask reports a ledger key made by PurposeTask. The call
// ceiling does not count these calls: the ceiling bounds what the review
// would call without the options, and each purpose exchange adds at most
// PurposeMaxCalls on top of it, so turning an option on never takes a call
// from a slot, a lead, the contract follow-up or a triage slot.
func IsPurposeTask(key string) bool {
	_, ok := purposeOf(key)
	return ok
}

// Pass states and the reasons a purpose exchange was not sent.
const (
	PassAccepted = "accepted"
	PassRejected = "rejected"
	PassFailed   = "failed"
	PassNotSent  = "not_sent"

	PassNoContracts      = "no_contracts"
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
	// LimComparisonsOutOfPlace: the split investigation's defect exchange
	// answered comparisons or a probe its contract does not ask for; they
	// were left out (OutOfPlaceComparisons counts them) and the exchange
	// stands. The comparison exchange compares the contracts.
	LimComparisonsOutOfPlace = "contract_comparisons_out_of_place"
	// ErrComparisonOutOfPlace is the output error of such an answer: an
	// item left out at once, asking no repair of its own.
	ErrComparisonOutOfPlace = "contract_comparison_out_of_place"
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
	// Dropped audits each candidate dropped as a duplicate: one entry per
	// Duplicates.
	Dropped []DroppedCandidate `json:"dropped,omitempty"`
}

// DroppedCandidate is a candidate of the second defect exchange the platform
// dropped as one the first exchange reported: its title, the code lines it
// cited (Narrowed: a range of its own, the lines the rule compared) and the
// first exchange's candidate whose narrowed lines it matched. It has no
// category: candidates get one at verification.
type DroppedCandidate struct {
	Title   string       `json:"title"`
	Ranges  []CitedRange `json:"ranges"`
	Matched string       `json:"matched_candidate_id"`
}

// CitedRange is a cited code range.
type CitedRange struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Narrowed  bool   `json:"narrowed,omitempty"`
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
		// A failed record keeps the passes the attempt ran before it failed
		// or was cancelled (with their calls' accepted outputs discarded).
		if r.Stage != StageInvestigate || r.Slice != nil || (!r.Accepted() && r.Outcome != OutcomeFailed) || len(r.Passes) == 0 {
			return invalid("passes outside a whole-run investigation")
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
					accepted = accepted || keptOutput(r, c)
				}
			}
			if p.Calls != calls || p.Returned < 0 || p.Duplicates < 0 || p.Kept < 0 || p.Duplicates+p.Kept > p.Returned ||
				(p.Purpose != DefectPerspectivesPurpose && p.Returned != 0) || len(p.Dropped) != p.Duplicates {
				return invalid("pass counts")
			}
			for _, d := range p.Dropped {
				if strings.TrimSpace(d.Title) == "" || len(d.Ranges) == 0 || (r.Accepted() && !slices.ContainsFunc(r.Candidates, func(c Candidate) bool { return c.ID == d.Matched })) {
					return invalid("dropped candidate")
				}
				narrowed := false
				for _, x := range d.Ranges {
					if x.Path == "" || x.StartLine < 1 || x.EndLine < x.StartLine {
						return invalid("dropped candidate")
					}
					narrowed = narrowed || x.Narrowed || x.StartLine == x.EndLine
				}
				if !narrowed {
					return invalid("dropped candidate without narrowed lines")
				}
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
				if calls != 0 || p.Returned != 0 || !slices.Contains([]string{PassNoContracts, PassInputTooLarge, PassCandidateLimit, PassInputUnavailable}, p.Reason) ||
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
	if r.OutOfPlaceComparisons < 0 || (r.OutOfPlaceComparisons > 0) != slices.Contains(r.Limitations, LimComparisonsOutOfPlace) ||
		(r.OutOfPlaceComparisons > 0 && (r.Stage != StageInvestigate || r.Slice != nil || !on(OptionInvestigationSplit))) {
		return invalid("out-of-place comparisons")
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

// OutcomeDiscarded is the outcome a failed record gives a call whose
// output had been accepted before the stage failed or was cancelled.
const OutcomeDiscarded = "result_discarded"

// keptOutput reports a call whose output was accepted: in a failed record,
// one whose accepted output was discarded.
func keptOutput(r Record, c Call) bool {
	return c.Outcome == OutcomeAccepted || (r.Outcome == OutcomeFailed && c.Outcome == OutcomeDiscarded)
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
	if primary > RoleMaxCalls || !slices.ContainsFunc(r.Calls[:primary], func(c Call) bool { return keptOutput(r, c) }) {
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
			if keptOutput(r, r.Calls[i]) {
				accepted++
			}
		}
		if n > PurposeMaxCalls || accepted > 1 {
			return invalid("purpose call sequence")
		}
	}
	return nil
}

package opencode

import (
	"fmt"
	"slices"
)

// ReviewOptions are the review's comparison options (docs/REVIEW.md#조사-분리와-보충-후보).
// Each is off by default and independent of the others; all off, every
// request is the one before the options existed.
type ReviewOptions struct {
	// InvestigationSplit splits the whole-run investigation into a defect
	// exchange and a document-contract comparison exchange.
	InvestigationSplit bool `json:"investigation_split,omitempty"`
	// InvestigationPerspectives adds a second defect exchange by
	// perspectives to the whole-run investigation.
	InvestigationPerspectives bool `json:"investigation_perspectives,omitempty"`
	// RepositoryMap adds the platform's repository map to the
	// investigation requests' leftover room.
	RepositoryMap bool `json:"repository_map,omitempty"`
	// ReviewSupplements attaches the supplementary instruction files.
	ReviewSupplements bool `json:"review_supplements,omitempty"`
	// ReproductionTests plans the reproduction test tasks after the review
	// (docs/REVIEW.md#재현-테스트). It is not a comparison option: Names
	// leaves it out, so the records of the other roles stay as they are.
	ReproductionTests bool `json:"reproduction_tests,omitempty"`
}

// The option names, in the order Names lists them (sorted).
const (
	OptionInvestigationPerspectives = "investigation_perspectives"
	OptionInvestigationSplit        = "investigation_split"
	OptionRepositoryMap             = "repository_map"
	OptionReviewSupplements         = "review_supplements"
)

// OptionNames are the option names, sorted.
var OptionNames = []string{OptionInvestigationPerspectives, OptionInvestigationSplit, OptionRepositoryMap, OptionReviewSupplements}

// Names lists the options turned on, sorted; nil when none is.
func (o ReviewOptions) Names() []string {
	var out []string
	for _, n := range OptionNames {
		if o.On(n) {
			out = append(out, n)
		}
	}
	return out
}

// On reports whether the named option is on.
func (o ReviewOptions) On(name string) bool {
	switch name {
	case OptionInvestigationPerspectives:
		return o.InvestigationPerspectives
	case OptionInvestigationSplit:
		return o.InvestigationSplit
	case OptionRepositoryMap:
		return o.RepositoryMap
	case OptionReviewSupplements:
		return o.ReviewSupplements
	}
	return false
}

// ParseReviewOptions is the options of a sorted list of names without
// repeats (a Hello's model_review_options).
func ParseReviewOptions(names []string) (ReviewOptions, error) {
	var o ReviewOptions
	if !slices.IsSorted(names) {
		return o, fmt.Errorf("review options are not sorted")
	}
	for i, n := range names {
		if i > 0 && names[i-1] == n {
			return o, fmt.Errorf("review option %q repeated", n)
		}
		switch n {
		case OptionInvestigationPerspectives:
			o.InvestigationPerspectives = true
		case OptionInvestigationSplit:
			o.InvestigationSplit = true
		case OptionRepositoryMap:
			o.RepositoryMap = true
		case OptionReviewSupplements:
			o.ReviewSupplements = true
		default:
			return o, fmt.Errorf("unknown review option %q", n)
		}
	}
	return o, nil
}

// ReviewOptions is the attempt's review options (review.Caller). A Config
// is one attempt's configuration already, so the scratch directory does not
// change the answer.
func (cfg Config) ReviewOptions(string) ReviewOptions { return cfg.Options }

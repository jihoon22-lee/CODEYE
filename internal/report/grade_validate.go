package report

import (
	"reflect"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// validGrades checks the grades and the area counts against the revision's
// own lists (read and build time, A107): grades only from
// ResultGradeSince, closed reason codes (tidy-up from TidyUpSince), none on
// a suppressed diagnostic,
// a tool finding graded like its observations, and summary.areas counting
// exactly the revision's graded findings and measurements.
func validGrades(r Report, x *rules) error {
	graded := builderAtLeast(r.Builder.Version, ResultGradeSince)
	tidy := builderAtLeast(r.Builder.Version, TidyUpSince)
	obs := make(map[string]Observation, len(r.Observations))
	for _, o := range r.Observations {
		obs[o.ID] = o
		if o.RawConfidence != nil && (!graded || o.Metric != nil || !rawSeverityPattern.MatchString(*o.RawConfidence)) {
			return invalidf("observation %s raw confidence is invalid", o.ID)
		}
		switch {
		case o.Reference == "":
		case !graded || o.Suppressed || !slices.Contains(ReferenceReasons, o.Reference) || o.Reference == RefUnreviewed || (o.Reference == RefTidyUp || o.Reference == RefCompilerVersion) && !tidy:
			return invalidf("observation %s reference grade is invalid", o.ID)
		}
		// At build time a diagnostic in test or example code is graded so
		// (the first rule of grading) unless it is a provider's secret
		// format; reading checks only the codes.
		if x != nil && graded && !o.Suppressed && o.Location != nil && x.resultPathClass(o.Location.Path) != "" && o.Reference != RefTestCode && !providerSecret(o) {
			return invalidf("observation %s in test or example code is not graded so", o.ID)
		}
	}
	ai := aiFindings(r)
	for _, f := range r.Findings {
		if f.Reference != "" && (!graded || !slices.Contains(ReferenceReasons, f.Reference) || (f.Reference == RefTidyUp || f.Reference == RefCompilerVersion) && !tidy) {
			return invalidf("finding %s reference grade is invalid", f.ID)
		}
		if graded && !ai[f.ID] && f.Reference != toolFindingReference(f, obs) {
			return invalidf("finding %s is graded unlike its observations", f.ID)
		}
	}
	if s := r.Secrets; s != nil && s.NotScannedFiles != nil {
		if !graded || len(s.NotScannedFiles) == 0 || !slices.IsSorted(s.NotScannedFiles) || len(slices.Compact(slices.Clone(s.NotScannedFiles))) != len(s.NotScannedFiles) ||
			slices.ContainsFunc(s.NotScannedFiles, func(p string) bool { return domain.ValidateEvidencePath(p) != nil }) {
			return invalidf("secrets not scanned files are invalid")
		}
	}
	if s := r.Secrets; s != nil && s.WithheldDetections != nil {
		if !graded || len(s.WithheldDetections) == 0 {
			return invalidf("secrets withheld detections are invalid")
		}
		for _, d := range s.WithheldDetections {
			if !slices.Contains(s.TaskKeys, d.TaskKey) || domain.ValidateEvidencePath(d.Path) != nil || !withheldRulePattern.MatchString(d.RuleID) ||
				d.StartLine < 1 || d.EndLine < d.StartLine {
				return invalidf("secrets withheld detection in %q is invalid", d.Path)
			}
		}
	}
	switch {
	case !graded && r.Summary.Areas != nil:
		return invalidf("summary areas before builder %d", ResultGradeSince)
	case graded && (r.Summary.Areas == nil || !reflect.DeepEqual(*r.Summary.Areas, *computeAreas(r))):
		return invalidf("summary areas differ from the graded results")
	}
	return nil
}

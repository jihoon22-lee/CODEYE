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
	ai := aiFindings(r)
	owners := staticOwners(r, ai)
	problems := stageProblems(r)
	for _, o := range r.Observations {
		obs[o.ID] = o
		if o.RawConfidence != nil && (!graded || o.Metric != nil || !rawSeverityPattern.MatchString(*o.RawConfidence)) {
			return invalidf("observation %s raw confidence is invalid", o.ID)
		}
		switch {
		case o.Reference == "":
		case (o.Reference == RefRecheckRefuted || o.Reference == RefRecheckInconclusive) && !o.Suppressed && validStaticGrade(r, o, owners):
			// A static analysis row its recheck moved (StaticRecheckSince).
		case (o.Reference == RefRecheckRefuted || o.Reference == RefRecheckFixed) && !o.Suppressed && o.Judgement != nil && problems[o.Judgement.FindingID].Problem != nil &&
			problemReference(problems[o.Judgement.FindingID].Problem.Verdict) == o.Reference:
			// A row folded with its problem (AnalysisSince).
		case !graded || o.Suppressed || !slices.Contains(ReferenceReasons, o.Reference) || o.Reference == RefUnreviewed || o.Reference == RefRecheckRefuted || o.Reference == RefRecheckFixed || o.Reference == RefRecheckInconclusive || o.Reference == RefRecheckNotDone || (o.Reference == RefTidyUp || o.Reference == RefCompilerVersion) && !tidy:
			return invalidf("observation %s reference grade is invalid", o.ID)
		}
		// At build time a diagnostic in test or example code is graded so
		// (the first rule of grading) unless it is a provider's secret
		// format; reading checks only the codes.
		if x != nil && graded && !o.Suppressed && o.Location != nil && x.resultPathClass(o.Location.Path) != "" && o.Reference != RefTestCode && !providerSecret(o) {
			return invalidf("observation %s in test or example code is not graded so", o.ID)
		}
	}
	for _, f := range r.Findings {
		if f.Reference != "" && (!graded || !slices.Contains(ReferenceReasons, f.Reference) || (f.Reference == RefTidyUp || f.Reference == RefCompilerVersion) && !tidy) {
			return invalidf("finding %s reference grade is invalid", f.ID)
		}
		if x := f.Problem; x != nil {
			if f.Reference != problemReference(x.Verdict) || !ai[f.ID] {
				return invalidf("finding %s is graded unlike its problem's verdict", f.ID)
			}
			continue
		}
		if !ai[f.ID] && (f.Reference == RefRecheckRefuted || f.Reference == RefRecheckFixed) && f.Recheck == nil && r.staged() {
			// A tool finding folded with the problem its result became.
			if f.Reference != toolFindingReference(f, obs) {
				return invalidf("finding %s is graded unlike its observations", f.ID)
			}
			continue
		}
		if direct := f.Reference == RefRecheckRefuted || f.Reference == RefRecheckInconclusive || f.Reference == RefRecheckNotDone; direct && f.Recheck == nil || f.Reference == RefRecheckFixed ||
			ai[f.ID] && f.Recheck != nil && !recheckGrade(r.Builder.Version, f.Recheck.Outcome, f.Reference) ||
			!ai[f.ID] && direct && f.Reference != staticPlacement(f.Recheck) {
			return invalidf("finding %s recheck grade is invalid", f.ID)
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

// recheckGrade reports a grade a direct review finding of this recheck
// outcome can have in a revision of builder version (aiReference without
// the path rule, which reading does not apply): refuted is recheck_refuted;
// otherwise its own reason or test code, and supported is on the default
// list or test code. An outcome without an answer is on the default list or
// test code from UnrecheckedListedSince, before it recheck_not_done or test
// code.
func recheckGrade(version, outcome, ref string) bool {
	switch outcome {
	case RecheckOutcomeRefuted:
		return ref == RefRecheckRefuted
	case RecheckOutcomeSupported:
		return ref == "" || ref == RefTestCode
	case RecheckOutcomeInconclusive:
		return ref == RefRecheckInconclusive || ref == RefTestCode
	}
	if builderAtLeast(version, UnrecheckedListedSince) {
		return ref == "" || ref == RefTestCode
	}
	return ref == RefRecheckNotDone || ref == RefTestCode
}

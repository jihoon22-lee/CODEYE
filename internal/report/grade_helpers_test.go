package report

import "slices"

// atBuilder sets the builder of a report made by this builder to version and
// takes out what that builder could not have written: the grades and the
// area counts before ResultGradeSince.
func atBuilder(r *Report, version string) {
	r.Builder.Version = version
	if builderAtLeast(version, ResultGradeSince) {
		if r.Summary.Areas == nil {
			gradeResults(r, nil)
			r.Summary.Areas = computeAreas(*r)
		}
		if !builderAtLeast(version, TidyUpSince) {
			// That builder had no tidy-up grade: those results were on the
			// default list.
			untidy(r)
		}
		return
	}
	r.Summary.Areas = nil
	if r.Secrets != nil && (r.Secrets.NotScannedFiles != nil || r.Secrets.WithheldDetections != nil) {
		s := *r.Secrets
		s.NotScannedFiles, s.WithheldDetections = nil, nil
		r.Secrets = &s
	}
	r.Observations = slices.Clone(r.Observations)
	for i := range r.Observations {
		r.Observations[i].Reference, r.Observations[i].RawConfidence = "", nil
	}
	r.Findings = slices.Clone(r.Findings)
	for i := range r.Findings {
		r.Findings[i].Reference = ""
	}
}

// untidy grades a report as a builder before TidyUpSince did: the tidy-up
// results are on the default list.
func untidy(r *Report) {
	r.Observations = slices.Clone(r.Observations)
	obs := map[string]Observation{}
	for i := range r.Observations {
		if r.Observations[i].Reference == RefTidyUp {
			r.Observations[i].Reference = ""
		}
		obs[r.Observations[i].ID] = r.Observations[i]
	}
	r.Findings = slices.Clone(r.Findings)
	ai := aiFindings(*r)
	for i := range r.Findings {
		if !ai[r.Findings[i].ID] {
			r.Findings[i].Reference = toolFindingReference(r.Findings[i], obs)
		}
	}
	r.Summary.Areas = computeAreas(*r)
}

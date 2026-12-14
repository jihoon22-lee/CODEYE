package report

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
		return
	}
	r.Summary.Areas = nil
	if r.Secrets != nil && (r.Secrets.NotScannedFiles != nil || r.Secrets.WithheldDetections != nil) {
		s := *r.Secrets
		s.NotScannedFiles, s.WithheldDetections = nil, nil
		r.Secrets = &s
	}
	r.Observations = append([]Observation(nil), r.Observations...)
	for i := range r.Observations {
		r.Observations[i].Reference, r.Observations[i].RawConfidence = "", nil
	}
	r.Findings = append([]Finding(nil), r.Findings...)
	for i := range r.Findings {
		r.Findings[i].Reference = ""
	}
}

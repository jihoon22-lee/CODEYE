package report

// graded reports a revision that stores its area counts (builder
// ResultGradeSince on). The display rules below apply to such revisions;
// earlier ones keep the outputs their builders produced.
func graded(r Report) bool { return r.Summary.Areas != nil }

// reviewCallSent reports a model call whose request was sent: the client
// digests the prompt only when it sends it, so a record of a call that was
// never sent (model_not_configured, a provider failure earlier in the run)
// has no request digest.
func reviewCallSent(c ReviewCall) bool { return c.RequestDigest != "" }

// sentReviewCalls is the number of model calls the run sent.
func sentReviewCalls(r Report) int {
	n := 0
	for _, c := range r.Coverage.ReviewCalls {
		if reviewCallSent(c) {
			n++
		}
	}
	return n
}

// modelInputSent reports a run that sent source to a model: its AI review
// ran, or at least one call was sent. Only such a run has something to say
// about what the model input held back.
func modelInputSent(r Report) bool { return AIReviewRan(r) || sentReviewCalls(r) > 0 }

// shownCoverageNote is the coverage-line note as a graded revision shows
// it: the gap count is the one stored gap count (summary.areas.gaps), and
// notes on files not sent to the AI are left out when nothing was sent. ok
// is false for a note that is not shown.
func shownCoverageNote(r Report, n OpeningNote) (OpeningNote, bool) {
	if !graded(r) {
		return n, true
	}
	switch n.Code {
	case "analysis_gaps":
		if r.Summary.Areas.Gaps == 0 {
			return n, false
		}
		return countNote(n.Code, r.Summary.Areas.Gaps), true
	case "review_scope_not_sent", "review_primary_not_sent":
		return n, modelInputSent(r)
	}
	return n, true
}

// shownSectionCounts are a section's stored overview counts as a graded
// revision shows them: the gaps section counts the one stored gap count,
// the AI review the calls it sent.
func shownSectionCounts(r Report, key string, counts map[string]int) map[string]int {
	if !graded(r) || counts == nil {
		return counts
	}
	out := make(map[string]int, len(counts))
	for k, n := range counts {
		out[k] = n
	}
	if _, ok := out["gaps"]; ok && key == SectionGaps {
		out["gaps"] = r.Summary.Areas.Gaps
	}
	if _, ok := out["calls"]; ok && key == SectionCodeReview {
		out["calls"] = sentReviewCalls(r)
	}
	if r.Analysis != nil {
		// What a model role of the earlier reviews counts; the analysis
		// says what the stages read and found.
		for _, k := range map[string][]string{
			SectionEnvironment: {"notes"},
			SectionDocuments:   {"read", "not_read", "contracts", "conflicts", "questions", "instruction_notes"},
			SectionCodeReview:  {"calls"},
		}[key] {
			delete(out, k)
		}
	}
	return out
}

// CallLabel names a model call record of the run records: a call that was
// never sent is a request not sent (graded revisions).
func (v view) CallLabel(c ReviewCall) string {
	if graded(v.R) && !reviewCallSent(c) {
		return v.L.Label("appendix.call_not_sent")
	}
	return v.L.Label("appendix.call")
}

// modelInputShown reports whether the secrets section says what the model
// input held back: always for an earlier builder's revision; for a graded
// one only when source went to a model (modelInputSent), or when a failed
// screen kept it from a review that had a model. A run without AI says
// nothing about AI there.
func modelInputShown(r Report) bool {
	if !graded(r) || modelInputSent(r) {
		return true
	}
	sc := r.Secrets
	return sc != nil && sc.ModelInput == ScreenFailed && r.Coverage.AIReview.Status != AIReviewNotRequested && !noModel(r)
}

// secretsNoneText is the sentence under the detections of a secrets section
// whose default list is empty. A graded revision with detections in its
// reference says where they are; otherwise it is the "none found" sentence
// worded by how far the scan ran (noneText).
func secretsNoneText(l Locale, r Report) string {
	coverage := SecretsCoverage(r)
	if graded(r) && (coverage == CheckAll || coverage == CheckSome) {
		if n := r.Summary.Areas.ByArea[AreaSecrets]; n > 0 {
			key := "secrets.none_default"
			if coverage == CheckSome {
				key += "_partial"
			}
			return tf(l, key, n)
		}
	}
	return noneText(l, "secrets.none", coverage)
}

// shownSectionState is a section's stored stage state as a graded revision
// shows it: the AI review that did not run shows the words of its section's
// first line (aiNotRunText), not the stage state of its tasks.
func shownSectionState(l Locale, r Report, key, state string) string {
	if key == SectionCodeReview && graded(r) && !AIReviewRan(r) {
		return "– " + aiNotRunText(l, r)
	}
	return lab(l, "state", state)
}

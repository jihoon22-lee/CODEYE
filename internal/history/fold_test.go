package history

import (
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// folded is first with second folded into it, as the builder records it.
func folded(first, second report.Finding) report.Finding {
	b := *second.FingerprintBasis
	first.MergedFindings = []report.MergedFinding{{ID: second.ID, TaskKey: "review.investigate.s001", Title: "t", Condition: "c", Impact: "i", Severity: second.Severity,
		Evidence: []report.MergedEvidence{{ID: "ev_" + second.ID, Kind: "code", Location: &second.Locations[0]}}, CounterevidenceIDs: []string{},
		Fingerprint: second.Fingerprint, FingerprintBasis: &b}}
	return first
}

func reviewed(s Side) Side {
	s.Report.Coverage.AIReview.Status = report.AIReviewPerformed
	s.Report.Coverage.ReviewCalls = []report.ReviewCall{{Role: "investigate", Model: "m", PackDigest: "p"}}
	return s
}

// TC-635: a fold changes no comparison entry. Whichever of two review
// scopes' findings of one defect a report shows, both fingerprints are
// occurrences of it: against a baseline that listed both (a builder 31
// revision) or showed the other one, both entries persist, nothing is new,
// resolved or absent, and the occurrence of the folded one names the
// finding that shows it.
func TestFoldKeepsComparisonEntries(t *testing.T) {
	a, b := modelFinding("review_investigate_1", "a.go"), modelFinding("review_s001_investigate_1", "b.go")
	cases := map[string]struct{ base, cur []report.Finding }{
		"builder 31 listed both":  {[]report.Finding{a, b}, []report.Finding{folded(a, b)}},
		"the other one was shown": {[]report.Finding{folded(b, a)}, []report.Finding{folded(a, b)}},
		"the fold came apart":     {[]report.Finding{folded(a, b)}, []report.Finding{a, b}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			base := reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, c.base...))
			cur := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, c.cur...))
			cmp := Compare(cur, base)
			if len(cmp.Entries) != 2 || cmp.Counts[StatePersisting] != 2 {
				t.Fatalf("entries %+v counts %v", cmp.Entries, cmp.Counts)
			}
			for _, e := range cmp.Entries {
				if len(e.Current) != 1 || len(e.Baseline) != 1 || e.Ambiguous {
					t.Fatalf("entry %+v", e)
				}
			}
		})
	}
	cur := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, folded(a, b)))
	for _, e := range Compare(cur, reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, a, b))).Entries {
		if e.Current[0].FindingID != a.ID || (e.Fingerprint == b.Fingerprint && e.Current[0].Path != "b.go") {
			t.Fatalf("occurrence %+v of %s", e.Current[0], e.Fingerprint)
		}
	}
}

// TC-636: the current view counts a folded finding's fingerprint as an
// occurrence, as the builder does when it stamps dispositions, so a review
// set on one fingerprint is applied only where it names one finding.
func TestFoldedFingerprintsCountForReviews(t *testing.T) {
	a, b := modelFinding("review_investigate_1", "a.go"), modelFinding("review_s001_investigate_1", "b.go")
	// A strong identity (a move key): a review would carry to one finding.
	strong := *a.FingerprintBasis
	strong.MoveKey = a.Fingerprint
	a.FingerprintBasis = &strong
	review := map[string]Review{a.Fingerprint: {Fingerprint: a.Fingerprint, Version: 1, Disposition: "acknowledged"}}
	alone := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, a))
	c := Compare(alone, reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"})))
	if o := ApplyReviews(&c, alone, review, time.Now()); o.Findings[0].CurrentDisposition != "acknowledged" {
		t.Fatalf("the review does not carry to one finding: %+v", o.Findings[0])
	}
	b.Fingerprint = a.Fingerprint
	cur := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, folded(a, b)))
	if n := report.FingerprintOccurrences(cur.Report.Findings); n[a.Fingerprint] != 2 {
		t.Fatalf("occurrences %v", n)
	}
	c = Compare(cur, reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"})))
	o := ApplyReviews(&c, cur, review, time.Now())
	if o.Findings[0].CurrentDisposition != "open" {
		t.Fatalf("a review on an ambiguous fingerprint applied: %+v", o.Findings[0])
	}
}

// TC-640: a review set on a folded finding's fingerprint is shown on its
// entry under the finding that shows it and is not applied to that finding;
// a review on the finding that shows it applies to it alone. The counts are
// the shown findings' own, so a folded finding a person dismissed earlier
// neither hides the finding that shows it nor counts twice.
func TestReviewOfAFoldedFindingIsShownNotApplied(t *testing.T) {
	a, b := modelFinding("review_investigate_1", "a.go"), modelFinding("review_s001_investigate_1", "b.go")
	strong := func(f *report.Finding) {
		x := *f.FingerprintBasis
		x.MoveKey = f.Fingerprint
		f.FingerprintBasis = &x
	}
	strong(&a)
	strong(&b)
	cur := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, folded(a, b)))
	base := reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"}))
	onFolded := map[string]Review{b.Fingerprint: {Fingerprint: b.Fingerprint, Version: 3, Disposition: "false_positive"}}
	c := Compare(cur, base)
	o := ApplyReviews(&c, cur, onFolded, time.Now())
	v := o.Findings[0]
	if v.CurrentDisposition != "open" || v.ReviewMatch != MatchNone || v.Review != nil || len(v.Merged) != 1 ||
		v.Merged[0].FindingID != b.ID || v.Merged[0].Review == nil || v.Merged[0].Review.Disposition != "false_positive" || v.Merged[0].ReviewMatch != MatchApplied {
		t.Fatalf("view %+v merged %+v", v, v.Merged)
	}
	if o.Summary.Current != o.Summary.AtPublication || o.Summary.Current.Total != 1 {
		t.Fatalf("counts %+v", o.Summary)
	}
	onShown := map[string]Review{a.Fingerprint: {Fingerprint: a.Fingerprint, Version: 1, Disposition: "false_positive"}}
	c = Compare(cur, base)
	o = ApplyReviews(&c, cur, onShown, time.Now())
	if v := o.Findings[0]; v.CurrentDisposition != "false_positive" || v.Merged[0].Review != nil || v.Merged[0].ReviewMatch != MatchNone {
		t.Fatalf("view %+v merged %+v", v, v.Merged)
	}
}

// TC-644: the trend says where the counting changed: a revision that folded
// findings carries how many, so a drop in action items at the first
// revision of a folding builder reads as findings counted once, not as
// defects resolved. The comparison's new and resolved entries are not
// affected (TC-635).
func TestTrendCountsTheFoldedFindings(t *testing.T) {
	a, b := modelFinding("review_investigate_1", "a.go"), modelFinding("review_s001_investigate_1", "b.go")
	if v := RevisionOf(reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, folded(a, b))).Report); v.MergedFindings != 1 || v.Summary.Total != 1 {
		t.Fatalf("revision %+v", v)
	}
	if v := RevisionOf(reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, a, b)).Report); v.MergedFindings != 0 || v.Summary.Total != 2 {
		t.Fatalf("revision %+v", v)
	}
}

// TC-641: an issue made for a finding stays linked after the finding is
// folded into another: the finding that shows it links that issue when its
// own fingerprint has none, both are linked when both have one, and each
// folded entry names its own.
func TestIssueOfAFoldedFindingStaysLinked(t *testing.T) {
	a, b := modelFinding("review_investigate_1", "a.go"), modelFinding("review_s001_investigate_1", "b.go")
	cur := reviewed(vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "b.go"}, folded(a, b)))
	c := Compare(cur, reviewed(vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "b.go"})))
	o := ApplyReviews(&c, cur, nil, time.Now())
	o.SetIssues(map[string]IssueLink{b.Fingerprint: {Number: 7, URL: "https://example.invalid/issues/7"}})
	if v := o.Findings[0]; v.Issue == nil || v.Issue.Number != 7 || v.Merged[0].Issue == nil || v.Merged[0].Issue.Number != 7 {
		t.Fatalf("the folded finding's issue is lost: %+v %+v", v.Issue, v.Merged)
	}
	o = ApplyReviews(&c, cur, nil, time.Now())
	o.SetIssues(map[string]IssueLink{a.Fingerprint: {Number: 3, URL: "https://example.invalid/issues/3"}, b.Fingerprint: {Number: 7, URL: "https://example.invalid/issues/7"}})
	if v := o.Findings[0]; v.Issue == nil || v.Issue.Number != 3 || v.Merged[0].Issue == nil || v.Merged[0].Issue.Number != 7 {
		t.Fatalf("both issues are not shown: %+v %+v", v.Issue, v.Merged)
	}
}

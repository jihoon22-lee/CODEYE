package history

import (
	"strconv"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Project trend (docs/REPORT.md#프로젝트-추세): for each run, the action items of its newest
// published revision and how that revision compares with the run's default baseline. Every
// value comes from a stored revision or from Compare; a point that the rule below does not
// let compare carries the reason instead of a number.

// Reasons a trend point shows no new/resolved numbers, in the order they are checked.
const (
	TrendNoReport                   = "no_report"                     // the run has no published report
	TrendReportFailed               = "report_failed"                 // the run's report is failed
	TrendReportCancelled            = "report_cancelled"              // the run's report is cancelled
	TrendAIReviewIncomplete         = "ai_review_incomplete"          // the run's report is partial and its AI review was not (fully) performed
	TrendReportPartial              = "report_partial"                // the run's report is partial for another reason
	TrendNoBaseline                 = "no_baseline"                   // no earlier run with the same source variant, profile, scope and pull request has a completed or partial fp2 report
	TrendBaselineAIReviewIncomplete = "baseline_ai_review_incomplete" // the baseline is partial and its AI review was not (fully) performed
	TrendBaselinePartial            = "baseline_partial"              // the baseline is partial for another reason
	TrendSchemeDiffers              = "fingerprint_scheme_differs"    // one side predates fp2 fingerprints
)

// TrendReasons lists the reasons in the order TrendReason checks them.
var TrendReasons = []string{TrendNoReport, TrendReportFailed, TrendReportCancelled, TrendAIReviewIncomplete, TrendReportPartial,
	TrendNoBaseline, TrendBaselineAIReviewIncomplete, TrendBaselinePartial, TrendSchemeDiffers}

// Revision is what the trend reads of one published revision: the report status and AI
// review status that decide comparability, the builder version that decides the fingerprint
// scheme, and the summary counts at publication (the dispositions stamped in the revision).
type Revision struct {
	Status         string
	AIReview       string
	BuilderVersion string
	Summary        Counts
}

// RevisionOf reads a stored revision. The counts are the comparison's at_publication counts
// (report.ComputeSummary over the stored findings), equal to the validated stored summary.
func RevisionOf(r report.Report) Revision {
	return Revision{Status: r.Status, AIReview: r.Coverage.AIReview.Status, BuilderVersion: r.Builder.Version, Summary: countsOf(r.Findings, r.Observations)}
}

func fp2Version(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= report.FingerprintSince
}

// TrendReason decides whether the trend shows new/resolved numbers for a run: "" when it
// does, else the first reason that applies. cur is the run's newest revision (nil: no
// report), base its default baseline's revision (nil: none). Only two completed revisions
// are compared: a partial revision is shown with its action items, but its new and resolved
// numbers are withheld (the comparison screen still lists every entry with its own reason).
func TrendReason(cur, base *Revision) string {
	switch {
	case cur == nil:
		return TrendNoReport
	case cur.Status == "failed":
		return TrendReportFailed
	case cur.Status == "cancelled":
		return TrendReportCancelled
	case cur.Status != "completed" && cur.AIReview != report.AIReviewPerformed:
		return TrendAIReviewIncomplete
	case cur.Status != "completed":
		return TrendReportPartial
	case base == nil:
		return TrendNoBaseline
	case base.Status != "completed" && base.AIReview != report.AIReviewPerformed:
		return TrendBaselineAIReviewIncomplete
	case base.Status != "completed":
		return TrendBaselinePartial
	case !fp2Version(cur.BuilderVersion) || !fp2Version(base.BuilderVersion):
		return TrendSchemeDiffers
	}
	return ""
}

// Change is the comparison of one trend point with its baseline: the entry counts by
// comparison state (the same numbers the comparison screen shows for this pair) and how many
// of the new entries carry a reason, that is, the baseline could not have observed them under
// the same conditions (another tool version, a check that did not run there, …).
type Change struct {
	Counts        map[string]int `json:"counts"`
	NewWithReason int            `json:"new_with_reason"`
}

// ChangeOf compares cur with base. ok is false when Compare finds the pair not comparable.
func ChangeOf(cur, base Side) (Change, bool) {
	c := Compare(cur, base)
	if !c.Comparable {
		return Change{}, false
	}
	ch := Change{Counts: c.Counts}
	for _, e := range c.Entries {
		if e.State == StateNew && e.Reason != nil {
			ch.NewWithReason++
		}
	}
	return ch, true
}

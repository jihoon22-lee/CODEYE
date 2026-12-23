package history

import (
	"strconv"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Project trend (docs/REPORT.md#프로젝트-추세): for each run, the action items of its newest
// published revision and how that revision compares with the run's default baseline. Every
// value comes from a stored revision or from Compare; a point that cannot be compared carries
// the reason instead of a number.

// Reasons a trend point shows no new/resolved numbers, in the order they are checked. TrendReason
// decides the ones that follow from the rows; the trend handler adds the ones that come from
// reading a body: not computed before the request's deadline, a report or baseline that can no
// longer be read (deleted or purged meanwhile, or failing validation).
const (
	TrendNoReport           = "no_report"                  // the run has no published report
	TrendNotComputed        = "not_computed_yet"           // the request's deadline came before this point was computed
	TrendReportUnreadable   = "report_unreadable"          // the run's report can no longer be read
	TrendReportFailed       = "report_failed"              // the run's report is failed
	TrendReportCancelled    = "report_cancelled"           // the run's report is cancelled
	TrendNoBaseline         = "no_baseline"                // no earlier run with the same source variant, profile, scope and pull request has a completed or partial fp2 report
	TrendSchemeDiffers      = "fingerprint_scheme_differs" // one side predates fp2 fingerprints
	TrendBaselineUnreadable = "baseline_unreadable"        // the baseline's report can no longer be read
)

// TrendReasons lists the reasons in the order they are checked.
var TrendReasons = []string{TrendNoReport, TrendNotComputed, TrendReportUnreadable, TrendReportFailed, TrendReportCancelled, TrendNoBaseline, TrendSchemeDiffers, TrendBaselineUnreadable}

// Revision is what the trend reads of one published revision: its report status and AI review
// status, the builder version that decides the fingerprint scheme, and the summary counts at
// publication (the dispositions stamped in the revision).
type Revision struct {
	Status         string
	AIReview       string
	BuilderVersion string
	Summary        Counts
	// MergedFindings counts the AI review findings folded into others
	// (report.MergedCount, builder 32 on): from that builder on, two review
	// scopes' findings of one defect are one action item.
	MergedFindings int
	// CarriedFindings counts the action items an earlier analysis found
	// (report.CarriedCount). It is left out of the encoded form at zero.
	CarriedFindings int `json:",omitempty"`
}

// RevisionOf reads a stored revision. The counts are the comparison's at_publication counts:
// the revision's own summary.
func RevisionOf(r report.Report) Revision {
	return Revision{Status: r.Status, AIReview: r.Coverage.AIReview.Status, BuilderVersion: r.Builder.Version, Summary: countsIn(r.Summary),
		MergedFindings: report.MergedCount(r.Findings), CarriedFindings: report.CarriedCount(r)}
}

func fp2Version(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= report.FingerprintSince
}

// TrendReason decides whether the trend shows new/resolved numbers for a run: "" when it
// does, else the first reason that applies. cur is the run's newest revision (nil: no report),
// base its default baseline's revision (nil: none; only Status and BuilderVersion are read).
// A partial run or baseline is compared: what one side could not observe is left out of the
// counts entry by entry (Change), and the point says how much was left out.
func TrendReason(cur, base *Revision) string {
	switch {
	case cur == nil:
		return TrendNoReport
	case cur.Status == "failed":
		return TrendReportFailed
	case cur.Status == "cancelled":
		return TrendReportCancelled
	case base == nil:
		return TrendNoBaseline
	case !fp2Version(cur.BuilderVersion) || !fp2Version(base.BuilderVersion):
		return TrendSchemeDiffers
	}
	return ""
}

// Change is the comparison of one trend point with its baseline. Counts are the entry counts
// by comparison state, the numbers the comparison screen shows for this pair. The trend counts
// only what the comparison itself marks as observed on both sides: New is the new entries
// without a reason (the baseline could have seen them under the same conditions) and
// NewLeftOut those with one (another tool version, a check or AI review that did not run
// there, a partial baseline, …); resolved is Counts["resolved_observed"] and the vanished
// entries whose resolution was not verified are Counts["absent_unverified"].
type Change struct {
	Counts     map[string]int `json:"counts"`
	New        int            `json:"new"`
	NewLeftOut int            `json:"new_left_out"`
}

// ChangeOf compares cur with base. ok is false when Compare finds the pair not comparable.
func ChangeOf(cur, base Side) (Change, bool) {
	c := Compare(cur, base)
	if !c.Comparable {
		return Change{}, false
	}
	ch := Change{Counts: c.Counts}
	for _, e := range c.Entries {
		if e.State != StateNew {
			continue
		}
		if e.Reason != nil {
			ch.NewLeftOut++
		} else {
			ch.New++
		}
	}
	return ch, true
}

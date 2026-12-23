package history

import (
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Review is the latest human review version of one fingerprint in a
// project (an append-only row of finding_reviews).
type Review struct {
	Fingerprint string
	Version     int64
	Disposition string
	Reason      string
	PathPrefix  *string
	ExpiresAt   *time.Time
	ActorID     string
	CreatedAt   time.Time
	// The finding the person judged: run, report revision and finding ID.
	RunID          string
	ReportRevision int
	FindingID      string
}

// ReviewView is a review as served with a comparison.
type ReviewView struct {
	Version        int64      `json:"version"`
	Disposition    string     `json:"disposition"`
	Reason         string     `json:"reason"`
	PathPrefix     *string    `json:"path_prefix"`
	ExpiresAt      *time.Time `json:"expires_at"`
	Expired        bool       `json:"expired"`
	ActorID        string     `json:"actor_id"`
	CreatedAt      time.Time  `json:"created_at"`
	RunID          string     `json:"run_id"`
	ReportRevision int        `json:"report_revision"`
	FindingID      string     `json:"finding_id"`
}

func viewOf(r Review, now time.Time) *ReviewView {
	return &ReviewView{Version: r.Version, Disposition: r.Disposition, Reason: r.Reason, PathPrefix: r.PathPrefix, ExpiresAt: r.ExpiresAt,
		Expired: r.ExpiresAt != nil && !r.ExpiresAt.After(now), ActorID: r.ActorID, CreatedAt: r.CreatedAt, RunID: r.RunID, ReportRevision: r.ReportRevision, FindingID: r.FindingID}
}

// How the latest review relates to one finding now.
const (
	MatchNone       = "none"         // no review for the fingerprint
	MatchApplied    = "applied"      // the review's disposition is in effect
	MatchCandidate  = "candidate"    // ambiguous or weak identity: needs a person to confirm on this finding
	MatchExpired    = "expired"      // the review's expiry passed: open again
	MatchOutOfScope = "out_of_scope" // the review's path scope does not cover the finding
	MatchOpen       = "reverted"     // the latest review set the finding back to open
)

// FindingView is one finding of the current revision with its comparison
// state and dispositions: the one stamped at publication (immutable) and the
// one in effect now.
type FindingView struct {
	FindingID              string      `json:"finding_id"`
	Fingerprint            *string     `json:"fingerprint"`
	State                  *string     `json:"state"`
	PublicationDisposition string      `json:"publication_disposition"`
	CurrentDisposition     string      `json:"current_disposition"`
	ReviewMatch            string      `json:"review_match"`
	Review                 *ReviewView `json:"review"`
	// Issue is the GitHub issue a project member made for the finding's
	// identity (any run), so a report list can show it without a request
	// per finding; absent when there is none (SetIssues).
	Issue *IssueLink `json:"issue,omitempty"`
	// Merged are the findings folded into this one (report.MergedFinding),
	// each with the review and issue of its own fingerprint. A review of a
	// folded finding is shown here and never applied to this finding: its
	// disposition and the counts stay this finding's own.
	Merged []MergedView `json:"merged,omitempty"`
}

// MergedView is a folded finding's identity with the latest review and the
// created issue of its fingerprint. ReviewMatch says how the review would
// relate to the folded finding were it listed (Effective); it is not in
// effect on the finding that shows it.
type MergedView struct {
	FindingID   string      `json:"finding_id"`
	Fingerprint *string     `json:"fingerprint"`
	ReviewMatch string      `json:"review_match"`
	Review      *ReviewView `json:"review"`
	Issue       *IssueLink  `json:"issue,omitempty"`
}

// IssueLink is the number and address of a finding's created issue.
type IssueLink struct {
	Number int64  `json:"number"`
	URL    string `json:"url"`
}

// SetIssues attaches the created issue of each finding's fingerprint, and
// of each folded finding's to its entry. A finding whose own fingerprint has
// no issue shows the first issue of a finding folded into it: the issue was
// made for the same defect when the report listed that one. A finding
// without an fp2 identity has no issue of its own.
func (o *Overlay) SetIssues(issues map[string]IssueLink) {
	for i := range o.Findings {
		v := &o.Findings[i]
		if fp := v.Fingerprint; fp != nil {
			if link, ok := issues[*fp]; ok {
				v.Issue = &link
			}
		}
		for j := range v.Merged {
			m := &v.Merged[j]
			if m.Fingerprint == nil {
				continue
			}
			if link, ok := issues[*m.Fingerprint]; ok {
				m.Issue = &link
				if v.Issue == nil {
					v.Issue = &link
				}
			}
		}
	}
}

// Counts are the summary counts of one revision under one disposition view.
// They are recomputed with report.ComputeSummary, so they follow the same
// rules as the stored summary of the revision's builder.
type Counts struct {
	Total      int `json:"total_findings"`
	Actionable int `json:"actionable_findings"`
	Pending    int `json:"pending_candidates"`
	Refuted    int `json:"refuted_findings"`
	Hidden     int `json:"hidden_findings"`
}

// countsOf counts findings by the rules of the builder that wrote them: today's judgements stand
// in no report, so they are counted when they are read.
func countsOf(builder string, findings []report.Finding, obs []report.Observation) Counts {
	return countsIn(report.ComputeSummaryAt(builder, findings, obs))
}

func countsIn(s report.Summary) Counts {
	return Counts{Total: s.TotalFindings, Actionable: s.ActionableFindings, Pending: s.PendingCandidates, Refuted: s.RefutedFindings, Hidden: s.HiddenFindings}
}

// Effective decides the disposition of finding f of revision side now. A
// non-open review is applied when it is not expired, its path scope covers
// the finding and either the person set it on this very finding (same run,
// revision and finding ID), or this revision was published with it on the
// finding, or the fingerprint names exactly one finding of this revision with a
// strong identity (report.DispositionCarries). Published with it is a problem
// an analysis goes on with from an earlier one: it is the one the person
// judged however its identity looks.
func Effective(r *Review, f report.Finding, side Side, matches int, now time.Time) (string, string) {
	if r == nil {
		return "open", MatchNone
	}
	switch {
	case r.Disposition == "open":
		return "open", MatchOpen
	case r.ExpiresAt != nil && !r.ExpiresAt.After(now):
		return "open", MatchExpired
	case f.FingerprintBasis == nil || !report.ReviewApplies(r.PathPrefix, f.FingerprintBasis.Paths):
		return "open", MatchOutOfScope
	case (r.RunID == side.RunID && r.ReportRevision == side.Revision && r.FindingID == f.ID) || (f.DispositionVersion != nil && *f.DispositionVersion == r.Version) ||
		report.DispositionCarries(f.FingerprintBasis, matches):
		return r.Disposition, MatchApplied
	}
	return "open", MatchCandidate
}

// Overlay is the per-finding and summary view of the current revision.
type Overlay struct {
	Findings []FindingView `json:"findings"`
	Summary  struct {
		AtPublication Counts `json:"at_publication"`
		Current       Counts `json:"current"`
	} `json:"summary"`
}

// ApplyReviews sets the review of every entry and returns the per-finding
// view of cur. reviews are keyed by fingerprint; now is the database clock.
// Findings without an fp2 identity keep their stored disposition.
func ApplyReviews(c *Comparison, cur Side, reviews map[string]Review, now time.Time) Overlay {
	var o Overlay
	o.Findings = []FindingView{}
	state := map[string]string{}
	for i := range c.Entries {
		e := &c.Entries[i]
		state[entryKey(e.Fingerprint, e.problem)] = e.State
		if r, ok := reviews[e.Fingerprint]; ok {
			e.Review = viewOf(r, now)
		}
	}
	// Folded findings count as occurrences of their fingerprint, as they did
	// when the builder stamped the dispositions.
	matches := report.FingerprintOccurrences(cur.Report.Findings)
	current := make([]report.Finding, len(cur.Report.Findings))
	for i, f := range cur.Report.Findings {
		v := FindingView{FindingID: f.ID, PublicationDisposition: f.Disposition, CurrentDisposition: f.Disposition, ReviewMatch: MatchNone}
		if f.FingerprintBasis != nil && report.ValidFingerprint(f.Fingerprint) {
			fp := f.Fingerprint
			v.Fingerprint = &fp
			s, ok := state[entryKey(fp, f.ID)]
			if !ok && (f.Problem == nil || f.Problem.Verdict != report.VerdictFixed) {
				s, ok = state[fp]
			}
			if ok {
				st := s
				v.State = &st
			}
			var r *Review
			if x, ok := reviews[fp]; ok {
				r = &x
				v.Review = viewOf(x, now)
			}
			v.CurrentDisposition, v.ReviewMatch = Effective(r, f, cur, matches[fp], now)
		}
		for _, m := range f.MergedFindings {
			mv := MergedView{FindingID: m.ID, ReviewMatch: MatchNone}
			if m.FingerprintBasis != nil && report.ValidFingerprint(m.Fingerprint) {
				fp := m.Fingerprint
				mv.Fingerprint = &fp
				if x, ok := reviews[fp]; ok {
					mv.Review = viewOf(x, now)
					_, mv.ReviewMatch = Effective(&x, report.Finding{ID: m.ID, FingerprintBasis: m.FingerprintBasis}, cur, matches[fp], now)
				}
			}
			v.Merged = append(v.Merged, mv)
		}
		g := f
		g.Disposition = v.CurrentDisposition
		current[i] = g
		o.Findings = append(o.Findings, v)
	}
	o.Summary.AtPublication = countsIn(cur.Report.Summary)
	o.Summary.Current = countsOf(cur.Report.Builder.Version, current, cur.Report.Observations)
	return o
}

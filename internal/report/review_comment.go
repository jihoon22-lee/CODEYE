package report

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// The line comment of one finding on a pull request
// (docs/GITHUB.md#변경-줄-댓글). It is built like the GitHub issue body of
// the fix request (fix_request.go): the finding's structured fields under
// fixed labels, every stored sentence one line without code blocks or code
// spans and made plain GitHub text by gitHubPlain, no excerpt and no
// evidence, and the only link is CODEYE's own address of the finding.

// maxReviewText bounds each stored sentence of a line comment; the whole
// comment stays far below GitHub's 65,536 characters.
const maxReviewText = 400

var (
	reviewFence = regexp.MustCompile("(?s)(```|~~~).*?(```|~~~|$)")
	reviewSpan  = regexp.MustCompile("`[^`\n]*`")
)

// reviewText is stored prose as one plain line of a line comment: code
// blocks are dropped and code spans become "…" (a pull request is outside
// the service: the comment carries no code, as the result comment), then
// the line is cut and made inert.
func reviewText(s string) string {
	s = reviewFence.ReplaceAllString(s, " ")
	s = reviewSpan.ReplaceAllString(s, "…")
	return gitHubPlain(fixCut(fixOneLine(s), maxReviewText))
}

// ActionItems are the findings the report counts as action items
// (summary.actionable_findings): a supported or reproduced validation, no
// hiding disposition, not a hypothesis about code that is not shipped, and a
// model reading that repeats a tool finding counted once. They come in the
// order of the overview's action cards: primary paths first, then examples
// and tests, each most severe first (reproduced before supported at the same
// severity), the report's order otherwise.
func ActionItems(r Report) []Finding {
	// From builder ResultGradeSince the stored opening's items to check
	// first are the list: no info-severity item and nothing in test or
	// example code.
	if o := r.Overview; o != nil && o.Opening != nil && builderAtLeast(r.Builder.Version, ResultGradeSince) {
		byID := make(map[string]Finding, len(r.Findings))
		for _, f := range r.Findings {
			byID[f.ID] = f
		}
		// Line comments carry the AI items of the list; a tool result is
		// already where the tool reported it.
		ai := aiFindings(r)
		out := []Finding{}
		for _, id := range o.Opening.Actions {
			if ai[id] {
				out = append(out, byID[id])
			}
		}
		return out
	}
	primary, secondary := actionableFindings(r, findingSecondary)
	out := append([]Finding(nil), primary...)
	for _, f := range secondary {
		if !findingHeldBack(f) {
			out = append(out, f)
		}
	}
	return out
}

// LineCommentItems are the findings a run comments on the changed lines of its
// pull request, in the order they are sent: the action items, or of an
// analysis by stages the errors, vulnerabilities and document gaps of the
// change that the recheck confirmed, most severe first. A folded one waits in
// the report.
func LineCommentItems(r Report) []Finding {
	if r.Analysis == nil {
		return ActionItems(r)
	}
	return slices.DeleteFunc(openProblems(r), func(f Finding) bool {
		return f.Problem.Verdict != VerdictReproduced && f.Problem.Verdict != VerdictByCode
	})
}

// FirstProblems are the problems of an analysis by stages to see first: the
// ones its summary chose, and without any the errors, vulnerabilities and
// document gaps, confirmed ones first.
func FirstProblems(r Report) []Finding {
	if r.Analysis == nil {
		return nil
	}
	byID := make(map[string]Finding, len(r.Findings))
	for _, f := range r.Findings {
		byID[f.ID] = f
	}
	var out []Finding
	for _, p := range r.Analysis.Priorities {
		// A later judgement may have moved one off its item's list.
		if f := byID[p.FindingID]; f.Problem != nil && slices.Contains(r.Analysis.Results.Of(f.Problem.ResultItem).FindingIDs, f.ID) {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return openProblems(r)
	}
	return out
}

// openProblems are the errors, vulnerabilities and document gaps on their
// items' lists without the folded ones, confirmed ones first and each part
// most severe first.
func openProblems(r Report) []Finding {
	byID := make(map[string]Finding, len(r.Findings))
	for _, f := range r.Findings {
		byID[f.ID] = f
	}
	var out []Finding
	for _, item := range []string{ItemError, ItemVulnerability, ItemDocGap} {
		x := r.Analysis.Results.Of(item)
		for _, id := range x.FindingIDs[:len(x.FindingIDs)-x.Folded] {
			out = append(out, byID[id])
		}
	}
	slices.SortStableFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(count(unconfirmedProblem(a)), count(unconfirmedProblem(b))), cmp.Compare(severityRank[a.Severity], severityRank[b.Severity]))
	})
	return out
}

// ReviewCommentInput names the finding of a line comment.
type ReviewCommentInput struct {
	Report    Report
	FindingID string
	// Link is the finding's address in CODEYE; "" leaves it out.
	Link string
	// Marker is the hidden line that identifies the comment (CODEYE's own
	// random ID, never the fingerprint).
	Marker string
}

// secretRelated reports a finding of a secrets analyzer (one of its
// observations comes from a secrets task) or one with a location in a file
// the secrets section names.
func secretRelated(r Report, f Finding) bool {
	tasks := map[string]string{}
	for _, o := range r.Observations {
		tasks[o.ID] = o.TaskKey
	}
	for _, id := range f.ObservationIDs {
		if obsdoc.IsSecretTask(tasks[id]) {
			return true
		}
	}
	if r.Secrets == nil {
		return false
	}
	for _, d := range r.Secrets.Detections {
		for _, loc := range f.Locations {
			if d.Path != nil && *d.Path == loc.Path {
				return true
			}
		}
	}
	return false
}

// BuildReviewComment is the Markdown body of the finding's line comment.
func BuildReviewComment(in ReviewCommentInput, l Locale) (string, error) {
	r := in.Report
	var f *Finding
	for i := range r.Findings {
		if r.Findings[i].ID == in.FindingID {
			f = &r.Findings[i]
			break
		}
	}
	if f == nil {
		return "", ErrFindingNotInReport
	}
	text := reviewText
	labelOr := func(key, raw string) string {
		if v, ok := l.Labels[key]; ok {
			return v
		}
		return text(raw)
	}
	origin := "model"
	if FindingOrigin(*f) == SARIFOriginTool {
		origin = "tool"
	}
	// A finding of a secrets analyzer, or one located in a file with a
	// secret detection, carries no stored text at all: the report holds no
	// secret value, but a comment on a pull request is no place to depend on
	// that.
	secret := secretRelated(r, *f)
	title := text(fixCut(findingDisplayTitle(l, r, *f), maxIssueTitle))
	if secret {
		title = l.Label("review_comment.secret_title")
	}
	about := []string{
		l.Label("fix.severity") + ": " + labelOr("severity."+f.Severity, f.Severity),
		l.Label("fix.validation") + ": " + labelOr("validation."+f.Validation, f.Validation) + " (" + labelOr("fix.meaning."+f.Validation, f.Validation) + ")",
		l.Label("fix.origin") + ": " + l.Label("fix.origin."+origin),
	}
	footer := l.Label("review_comment.footer")
	if r.Analysis != nil && f.Problem != nil {
		// A problem the stages found says what its recheck decided and which
		// stage found it.
		about = append(about[:1], l.Label("analysis.col.verdict")+": "+findingState(l, *f), l.Label("analysis.problem.stage")+": "+text(stageTitle(r, f.Problem.Stage)))
		footer = l.Label("review_comment.stages_footer")
	}
	var out []string
	out = append(out, "**"+title+"**", "", strings.Join(about, " · "))
	var lines []string
	if secret {
		lines = append(lines, "- "+l.Label("review_comment.secret"))
	}
	if s := strings.TrimSpace(f.Impact); s != "" && !secret {
		lines = append(lines, "- "+l.Label("fix.impact")+": "+text(s))
	}
	shown := 0
	for _, c := range f.Conditions {
		if strings.TrimSpace(c.Statement) == "" || secret {
			continue
		}
		if shown == 2 {
			break
		}
		key := c.Status
		if key == "" {
			key = "other"
		}
		lines = append(lines, "- "+labelOr("fix.condition."+key, c.Status)+": "+text(c.Statement))
		shown++
	}
	if ps := fixParagraphs(f.Recommendation.Summary, false); len(ps) > 0 && !secret {
		lines = append(lines, "- "+l.Label("review_comment.recommendation")+": "+text(ps[0]))
	}
	if len(lines) > 0 {
		out = append(out, "")
		out = append(out, lines...)
	}
	if in.Link != "" {
		// The link is the service's own address, never stored text.
		out = append(out, "", "["+l.Label("review_comment.link")+"]("+in.Link+")")
	}
	out = append(out, "", "<sub>"+footer+"</sub>")
	if in.Marker != "" {
		out = append(out, in.Marker)
	}
	return strings.Join(out, "\n") + "\n", nil
}

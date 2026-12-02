package report

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The fix request of one finding (docs/REPORT.md#발견-카드의-동작): the text a
// developer pastes into a coding assistant, and the body of the GitHub issue
// CODEYE creates for the finding. One builder makes both from the report's
// structured fields and the fixed labels of messages_fix_request_ko.go: no
// model call and no sentence of its own beyond the labels. It holds what the
// projected report holds, nothing else (the code-free projection has no
// excerpt, prose or identity, and secrets are never stored). The
// verification state keeps the tool diagnostic, the AI code review candidate
// and the verification outcome apart.

// FixRequestTarget is where the text goes.
type FixRequestTarget int

const (
	// FixRequestClipboard is the copied text: stored text as it is.
	FixRequestClipboard FixRequestTarget = iota
	// FixRequestGitHubIssue is a GitHub issue body: stored text cannot
	// mention anyone, reference an issue, autolink or carry HTML (so no
	// hidden marker of its own), each location gets a link to the analysed
	// commit when the report has one, and the body ends with the issue
	// marker.
	FixRequestGitHubIssue
)

// MaxIssueBody bounds an issue body below GitHub's 65,536 characters.
const MaxIssueBody = 60000

// maxIssueTitle bounds an issue title below GitHub's 256 characters.
const maxIssueTitle = 200

// FixRequestInput names the finding and what the caller adds.
type FixRequestInput struct {
	// Report is the projected report (with or without code).
	Report    Report
	FindingID string
	// Link is the address of the finding in CODEYE; "" leaves it out.
	Link string
	// Current is the project's current judgement; "" when not known.
	Current string
	Target  FixRequestTarget
	// Marker is the hidden line that identifies the issue (GitHub issue
	// target only).
	Marker string
}

// FixRequest is the title and Markdown body of a finding's fix request.
type FixRequest struct {
	Title string
	Body  string
}

// ErrFindingNotInReport: the revision has no finding of that ID.
var ErrFindingNotInReport = fmt.Errorf("finding is not in the report")

var (
	fixSpace     = regexp.MustCompile(`\s+`)
	fixParagraph = regexp.MustCompile(`\n[^\S\n]*\n\s*`)
	fixOpener    = regexp.MustCompile("^(#|`{3}|~{3})")
	fixBackticks = regexp.MustCompile("`+")
	fixMention   = regexp.MustCompile(`@([A-Za-z0-9])`)
	fixIssueRef  = regexp.MustCompile(`#([0-9])`)
	fixGHRef     = regexp.MustCompile(`(?i)\b(gh)-([0-9])`)
	fixAutolink  = regexp.MustCompile(`(?i)(https?:|www)(//|\.)`)
)

// fixOneLine is stored text as one line: a stored line break followed by
// "## " or a code fence would otherwise open a section or a block of its own.
func fixOneLine(s string) string { return strings.TrimSpace(fixSpace.ReplaceAllString(s, " ")) }

// fixParagraphs keeps the recommendation's paragraphs (blank lines), each one
// line; a paragraph that would open a heading or a fence starts with a
// backslash so Markdown shows it as text.
func fixParagraphs(s string) []string {
	var out []string
	for _, p := range fixParagraph.Split(s, -1) {
		p = fixOneLine(p)
		if p == "" {
			continue
		}
		if fixOpener.MatchString(p) {
			p = `\` + p
		}
		out = append(out, p)
	}
	return out
}

// fixFenced wraps stored code in a fence longer than any run of backticks in
// it, so the code cannot close the fence.
func fixFenced(text string) []string {
	longest := 0
	for _, m := range fixBackticks.FindAllString(text, -1) {
		longest = max(longest, len(m))
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return []string{fence, text, fence}
}

// gitHubPlain neutralizes stored text for a GitHub issue: HTML, mentions,
// issue references and autolinks become text. "&" is escaped first, so a
// character reference cannot turn into a mention after the replacements.
func gitHubPlain(s string) string {
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	s = fixMention.ReplaceAllString(s, "@⁠$1")
	s = fixIssueRef.ReplaceAllString(s, "#⁠$1")
	s = fixGHRef.ReplaceAllString(s, "${1}⁠-$2")
	return fixAutolink.ReplaceAllString(s, "$1⁠$2")
}

func fixRange(path string, start, end int) string {
	if start == end {
		return path + ":" + strconv.Itoa(start)
	}
	return path + ":" + strconv.Itoa(start) + "–" + strconv.Itoa(end)
}

// findingDisplayTitle is the title the report screens show: a tool
// diagnostic's title names the rule in words when the catalog has them.
func findingDisplayTitle(l Locale, r Report, f Finding) string {
	if len(f.ObservationIDs) > 0 {
		for _, o := range r.Observations {
			if o.ID == f.ObservationIDs[0] {
				return diagnosticFindingTitle(l, f, o)
			}
		}
	}
	return f.Title
}

// BuildFixRequest builds the fix request of in.FindingID.
func BuildFixRequest(in FixRequestInput, l Locale) (FixRequest, error) {
	r := in.Report
	var f *Finding
	for i := range r.Findings {
		if r.Findings[i].ID == in.FindingID {
			f = &r.Findings[i]
			break
		}
	}
	if f == nil {
		return FixRequest{}, ErrFindingNotInReport
	}
	issue := in.Target == FixRequestGitHubIssue
	text := func(s string) string {
		s = fixOneLine(s)
		if issue {
			s = gitHubPlain(s)
		}
		return s
	}
	label := func(key string) string { return l.Label(key) }
	labelOr := func(key, raw string) string {
		if v, ok := l.Labels[key]; ok {
			return v
		}
		return text(raw)
	}

	var out []string
	blank := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	section := func(heading string, lines []string) {
		if len(lines) == 0 {
			return
		}
		blank()
		out = append(out, heading)
		out = append(out, lines...)
	}
	item := func(name, value string) []string {
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{"- " + name + ": " + text(value)}
	}

	title := fixOneLine(findingDisplayTitle(l, r, *f))
	out = append(out, fmt.Sprintf(label("fix.heading"), text(title)), label("fix.intro"))

	var source []string
	if r.Project != nil {
		source = append(source, item(label("fix.project"), r.Project.Name)...)
	}
	source = append(source, item(label("fix.report"), fmt.Sprintf(label("fix.report_value"), r.RunID, r.Revision))...)
	source = append(source, item(label("fix.finding"), f.ID)...)
	if in.Link != "" {
		// The link is the service's own address, never stored text.
		source = append(source, "- "+label("fix.link")+": "+in.Link)
	}
	source = append(source, item(label("fix.snapshot"), r.Inputs.SnapshotID)...)
	if r.Inputs.CommitSHA != nil {
		source = append(source, item(label("fix.commit"), *r.Inputs.CommitSHA)...)
	}
	section(label("fix.source"), source)

	var where []string
	seen := map[string]bool{}
	ranged := false
	for _, loc := range f.Locations {
		if loc.StartLine >= 1 && loc.EndLine >= loc.StartLine {
			ranged = true
		}
	}
	for _, loc := range f.Locations {
		place := loc.Path
		if ranged {
			if loc.StartLine < 1 || loc.EndLine < loc.StartLine {
				continue
			}
			place = fixRange(loc.Path, loc.StartLine, loc.EndLine)
		}
		place = text(place)
		if seen[place] {
			continue
		}
		seen[place] = true
		where = append(where, "- "+place)
		// A link to the analysed commit; GitHub shows the lines of a permalink
		// to its own repository in the issue.
		if issue && ranged {
			if u := snapshotBrowserURL(r, loc.Path, loc.StartLine, loc.EndLine); u != "" {
				where = append(where, "  "+u)
			}
		}
	}
	section(label("fix.where"), where)

	origin := "model"
	if FindingOrigin(*f) == SARIFOriginTool {
		origin = "tool"
	}
	status := []string{
		"- " + label("fix.validation") + ": " + labelOr("validation."+f.Validation, f.Validation) + " (" + labelOr("fix.meaning."+f.Validation, f.Validation) + ")",
		"- " + label("fix.origin") + ": " + label("fix.origin."+origin),
	}
	severity := "- " + label("fix.severity") + ": " + labelOr("severity."+f.Severity, f.Severity)
	if strings.TrimSpace(f.SeverityReason) != "" {
		severity += " (" + text(f.SeverityReason) + ")"
	}
	status = append(status, severity)
	if f.Disposition != "open" || (in.Current != "" && in.Current != "open") {
		at := labelOr("disposition."+f.Disposition, f.Disposition)
		value := fmt.Sprintf(label("fix.disposition_value"), at)
		if in.Current != "" {
			value = fmt.Sprintf(label("fix.disposition_current"), at, labelOr("disposition."+in.Current, in.Current))
		}
		status = append(status, "- "+label("fix.disposition")+": "+value)
	}
	status = append(status, "- "+label("fix.confidence"))
	section(label("fix.status"), status)

	section(label("fix.problem"), item(label("fix.impact"), f.Impact))

	var conditions []string
	for _, c := range f.Conditions {
		key := c.Status
		if key == "" {
			key = "other"
		}
		conditions = append(conditions, item(labelOr("fix.condition."+key, c.Status), c.Statement)...)
	}
	section(label("fix.conditions"), conditions)

	counter := map[string]bool{}
	for _, id := range f.CounterevidenceIDs {
		counter[id] = true
	}
	var evidence []string
	for _, c := range f.Claims {
		name := label("fix.claim.other")
		if v, ok := l.Labels["fix.claim."+c.Kind]; ok && (c.Kind == "observed" || c.Kind == "inferred") {
			name = v
		}
		evidence = append(evidence, "- "+name+": "+text(c.Assertion))
	}
	ordered := make([]Evidence, 0, len(f.Evidence))
	for _, e := range f.Evidence {
		if !counter[e.ID] {
			ordered = append(ordered, e)
		}
	}
	for _, e := range f.Evidence {
		if counter[e.ID] {
			ordered = append(ordered, e)
		}
	}
	for _, e := range ordered {
		where := ""
		if e.Location != nil {
			if e.Location.StartLine >= 1 && e.Location.EndLine >= e.Location.StartLine {
				where = " (" + text(fixRange(e.Location.Path, e.Location.StartLine, e.Location.EndLine)) + ")"
			} else if e.Location.Path != "" {
				where = " (" + text(e.Location.Path) + ")"
			}
		}
		prefix := ""
		if counter[e.ID] {
			prefix = label("fix.counter") + ": "
		}
		evidence = append(evidence, "- "+prefix+text(e.Description)+where)
		if e.Excerpt != nil && e.Excerpt.Text != "" {
			evidence = append(evidence, fixFenced(e.Excerpt.Text)...)
		}
	}
	section(label("fix.evidence"), evidence)

	var limits []string
	for _, s := range f.Limitations {
		if t, ok := l.CodeLabel(s); ok {
			limits = append(limits, "- "+t)
		} else {
			limits = append(limits, "- "+text(s))
		}
	}
	section(label("fix.limits"), limits)

	var advice []string
	for i, p := range fixParagraphs(f.Recommendation.Summary) {
		if issue {
			p = gitHubPlain(p)
		}
		if i > 0 {
			advice = append(advice, "")
		}
		advice = append(advice, p)
	}
	section(label("fix.recommendation"), advice)

	var checks []string
	for _, v := range f.Verification {
		if v = text(v); v != "" {
			checks = append(checks, "- "+v)
		}
	}
	section(label("fix.verification"), checks)

	body := strings.Join(out, "\n") + "\n"
	res := FixRequest{Title: title, Body: body}
	if issue {
		res.Title = fixCut(fmt.Sprintf(label("fix.issue_title"), title), maxIssueTitle)
		ending := "\n" + in.Marker + "\n"
		if len(body)+len(ending) > MaxIssueBody {
			cut := "\n\n" + label("fix.issue_cut") + "\n"
			n := MaxIssueBody - len(ending) - len(cut)
			for n > 0 && !utf8.RuneStart(body[n]) {
				n--
			}
			body = body[:n] + cut
		}
		res.Body = body + ending
	}
	return res, nil
}

func fixCut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit-1]) + "…"
}

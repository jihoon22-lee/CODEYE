package report

import (
	"fmt"
	"regexp"
	"slices"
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
	// No word boundary: "x_https://", "1http://" and "_www." are broken
	// too (a word joiner inside other text is invisible and harmless).
	fixGHRef  = regexp.MustCompile(`(?i)(gh)-([0-9])`)
	fixScheme = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]{1,30}:|www)(/|\.|[a-z0-9])`)
	// fixIdent is an identifier CODEYE itself supplies (run, snapshot and
	// finding IDs, the commit): shown whole in a code span of an issue.
	fixIdent  = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,200}$`)
	fixHexRun = regexp.MustCompile(`[0-9A-Fa-f]{7,}`)
)

// fixOneLine is stored text as one line: a stored line break followed by
// "## " or a code fence would otherwise open a section or a block of its own.
func fixOneLine(s string) string { return strings.TrimSpace(fixSpace.ReplaceAllString(s, " ")) }

// fixParagraphs keeps the recommendation's paragraphs (blank lines), each one
// line; a paragraph that would open a heading or a fence starts with a
// backslash so Markdown shows it as text (escapeOpener; the GitHub issue
// escapes every Markdown character instead).
func fixParagraphs(s string, escapeOpener bool) []string {
	var out []string
	for _, p := range fixParagraph.Split(s, -1) {
		p = fixOneLine(p)
		if p == "" {
			continue
		}
		if escapeOpener && fixOpener.MatchString(p) {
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

// gitHubInert breaks what GitHub turns into a notification or a link after
// Markdown parsing (it works on the text nodes, so a backslash escape alone
// does not stop it): a word joiner (U+2060) follows "@" (user, team and
// e-mail mentions), "#" (issue references, also owner/repo#N), "GH-", the
// "scheme:" of a URL and "www", and splits every run of seven or more hex
// digits (commit references) every six digits; a word joiner precedes every
// "$", which keeps GitHub from rendering math ($...$, $$...$$) where a
// backslash escape, an entity or a joiner after the "$" does not (checked
// with GitHub's Markdown rendering API, gfm with a repository context, on
// 2026-12-03). The text reads the same. Bidirectional controls and
// zero-width characters of the input are removed first (they can make the
// text read differently from what it holds, and could hide a run the breakers
// look for), so the only invisible characters left are these word joiners.
func gitHubInert(s string) string {
	s = strings.Map(func(r rune) rune {
		if invisibleControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.ReplaceAll(s, "$", "\u2060$")
	s = strings.ReplaceAll(s, "@", "@\u2060")
	s = strings.ReplaceAll(s, "#", "#\u2060")
	s = fixGHRef.ReplaceAllString(s, "${1}-\u2060$2")
	s = fixScheme.ReplaceAllString(s, "$1\u2060$2")
	return fixHexRun.ReplaceAllStringFunc(s, func(run string) string {
		var b strings.Builder
		for i, r := range run {
			if i > 0 && i%6 == 0 {
				b.WriteRune('\u2060')
			}
			b.WriteRune(r)
		}
		return b.String()
	})
}

// invisibleControl reports the bidirectional controls (U+202A–U+202E
// embeddings and overrides, U+2066–U+2069 isolates, U+200E/U+200F and U+061C
// marks) and the zero-width and invisible format characters (U+200B–U+200D,
// U+2060–U+2064, U+FEFF, U+180E) removed from text GitHub shows.
func invisibleControl(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C:
		return true
	case r >= 0x200B && r <= 0x200D, r >= 0x2060 && r <= 0x2064, r == 0xFEFF, r == 0x180E:
		return true
	}
	return false
}

// fixMarkdownSpecial are the ASCII characters with a meaning in GitHub
// Flavored Markdown (emphasis, links and images, code, HTML and entities,
// tables, headings, lists, block quotes, setext underlines, strikethrough).
// "$" (math) is left unescaped: gitHubInert puts a word joiner before it,
// the form GitHub's renderer was seen to leave as text.
const fixMarkdownSpecial = "\\`*_{}[]()#+-.!|<>~&=:\""

// gitHubPlain renders untrusted text (stored from the analysed repository or
// a model) as plain text in a GitHub issue: every Markdown-significant ASCII
// character is backslash-escaped (the backslash itself first, by doing it in
// one pass), so no link, image, HTML, entity, emphasis, code span, table or
// block can form, and gitHubInert keeps it from mentioning anyone or
// referencing an issue, a commit or a URL. Only CODEYE's own links (the
// permalinks to the analysed commit and the link back to the finding) are
// written unescaped, and only by the builder.
func gitHubPlain(s string) string {
	s = gitHubInert(s)
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && strings.ContainsRune(fixMarkdownSpecial, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// gitHubTitle is an issue title: one line, no code span, and nothing that
// mentions or references (titles render references, not other Markdown, so
// they are not backslash-escaped).
func gitHubTitle(s string) string {
	return gitHubInert(strings.ReplaceAll(fixOneLine(s), "`", "'"))
}

// openFence is the fence of the code block a body ends inside, or "". In an
// issue body only the builder writes a line of backticks alone: stored text
// outside a block has its backticks escaped, and a block's own text never
// holds a run as long as its fence (fixFenced).
func openFence(body string) string {
	fence := ""
	for _, line := range strings.Split(body, "\n") {
		if len(line) < 3 || strings.Trim(line, "`") != "" {
			continue
		}
		if fence == "" {
			fence = line
		} else if line == fence {
			fence = ""
		}
	}
	return fence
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

	// ident is an identifier CODEYE supplies: whole in a code span of an
	// issue (so it can be copied, and GitHub links nothing in it), as it is
	// in the clipboard text.
	ident := func(s string) string {
		if issue && fixIdent.MatchString(s) {
			return "`" + s + "`"
		}
		return text(s)
	}
	identItem := func(name, value string) []string {
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{"- " + name + ": " + ident(value)}
	}

	title := fixOneLine(findingDisplayTitle(l, r, *f))
	out = append(out, fmt.Sprintf(label("fix.heading"), text(title)), label("fix.intro"))

	var source []string
	// The project's name in CODEYE stays out of an issue: the issue is in the
	// project's own repository already, and the name is the service's label,
	// which a public issue tracker does not need.
	if r.Project != nil && !issue {
		source = append(source, item(label("fix.project"), r.Project.Name)...)
	}
	source = append(source, "- "+label("fix.report")+": "+fmt.Sprintf(label("fix.report_value"), ident(r.RunID), r.Revision))
	source = append(source, identItem(label("fix.finding"), f.ID)...)
	if in.Link != "" {
		// The link is the service's own address, never stored text.
		source = append(source, "- "+label("fix.link")+": "+in.Link)
	}
	source = append(source, identItem(label("fix.snapshot"), r.Inputs.SnapshotID)...)
	if r.Inputs.CommitSHA != nil {
		source = append(source, identItem(label("fix.commit"), *r.Inputs.CommitSHA)...)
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
		// to its own repository in the issue. It is there without code too:
		// the issue is in that repository, and its readers can read the lines.
		if issue && ranged {
			if u := commitBrowserURL(r, loc.Path, loc.StartLine, loc.EndLine); u != "" {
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
	problem, commands := f.Problem, map[string]AnalysisCommand{}
	if problem == nil || r.Analysis == nil {
		problem = &FindingProblem{}
	} else {
		// A problem the stages found says which one and what its recheck said.
		status = append(item(label("analysis.problem.stage"), stageTitle(r, problem.Stage)),
			"- "+label("analysis.col.verdict")+": "+strings.Join(slices.DeleteFunc([]string{findingState(l, *f), text(said(problem.VerdictReason))}, func(s string) bool { return s == "" }), " — "))
		if problem.Earlier != nil {
			status = append(status, "- "+label("analysis.earlier")+": "+earlierText(l, *f))
		}
		for _, c := range r.Analysis.Commands {
			commands[c.ID] = c
		}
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
	section(label("fix.status"), status)

	section(label("fix.problem"), slices.Concat(item(label("fix.impact"), f.Impact),
		item(label("analysis.problem.broken_promise"), said(problem.BrokenPromise)), item(label("analysis.problem.user_harm"), said(problem.UserHarm))))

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
	against := "fix.counter"
	if problemFixed(*f) {
		against = counterKey(*f)
	}
	for _, e := range ordered {
		if carriedRecord(*f, e) {
			continue // of this service: it says nothing of the code
		}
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
			prefix = label(against) + ": "
		}
		evidence = append(evidence, "- "+prefix+text(e.Description)+where)
		if e.Excerpt != nil && e.Excerpt.Text != "" {
			evidence = append(evidence, fixFenced(e.Excerpt.Text)...)
		}
		// The command that showed the problem, to run it again.
		if c := commands[e.CommandID]; said(c.Command) != "" {
			evidence = append(evidence, fixFenced(c.Command)...)
		}
	}
	section(label("fix.evidence"), evidence)

	var limits []string
	for _, s := range f.Limitations {
		// A recorded limitation code is the catalog's fixed text, and so is a
		// ":detail" that is a code itself; any other detail comes from the run
		// and is treated like stored text.
		base, detail, hasDetail := strings.Cut(s, ":")
		t, ok := l.CodeLabel(base)
		switch {
		case !ok:
			limits = append(limits, "- "+text(s))
		case hasDetail:
			if _, coded := l.CodeLabel(detail); coded {
				limits = append(limits, "- "+text(l.Code(s)))
				continue
			}
			limits = append(limits, "- "+t+" ("+text(detail)+")")
		default:
			limits = append(limits, "- "+t)
		}
	}
	section(label("fix.limits"), limits)

	var advice []string
	for i, p := range fixParagraphs(f.Recommendation.Summary, !issue) {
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
		res.Title = fixCut(fmt.Sprintf(label("fix.issue_title"), gitHubTitle(title)), maxIssueTitle)
		ending := "\n" + in.Marker + "\n"
		if len(body)+len(ending) > MaxIssueBody {
			cut := "\n\n" + label("fix.issue_cut") + "\n"
			room := MaxIssueBody - len(ending) - len(cut)
			// A code block the cut leaves open is closed so the note and the
			// marker stay outside it.
			n, closing := room, ""
			for {
				for n > 0 && !utf8.RuneStart(body[n]) {
					n--
				}
				closing = ""
				if fence := openFence(body[:n]); fence != "" {
					closing = "\n" + fence
				}
				if n+len(closing) <= room || n <= 0 {
					break
				}
				n = room - len(closing)
			}
			body = body[:n] + closing + cut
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

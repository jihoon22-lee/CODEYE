// Package prcomment renders and posts the one CODEYE comment of a pull
// request (docs/GITHUB.md#결과-댓글): the analyzed head, the top findings in
// the changed files, the counts of the rest and the gaps that matter. The
// comment carries no code: tool messages, evidence and code excerpts are
// never copied, and the model's title and impact are cut to one line
// without code spans.
package prcomment

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Limits of a rendered comment.
const (
	// MaxBody stays below GitHub's comment limit (65536 characters).
	MaxBody      = 60000
	maxFindings  = 5
	maxDiagnoses = 5
	maxGaps      = 5
	maxLine      = 200
)

// Input is what a comment is rendered from.
type Input struct {
	ProjectID, RunID string
	PublicOrigin     string
	// Version is the publication version: the run's creation time in
	// microseconds. A later run of the pull request has a higher one.
	Version int64
	Pin     domain.PullRequest
	// Report is the stored report of the run (nil before it is published:
	// the comment then says the analysis has no report yet).
	Report *report.Report
	// CurrentHead is the pull request's head now, "" when unknown.
	CurrentHead string
	// Inline is what the run's line comments came to (nil: not known, as in
	// a preview, which never states counts before anything is posted).
	Inline *postgres.InlineOutcome
	// OnLines are the finding IDs that have a line comment on the changes.
	OnLines map[string]bool
	// NotFoundAgain are the line comments of earlier runs that may be closed.
	NotFoundAgain []EarlierComment
}

// ProjectMarker is the hidden line that identifies the CODEYE comment of a
// project on a pull request.
func ProjectMarker(projectID string) string {
	return "<!-- codeye:pull-request-comment project=" + projectID + " -->"
}

var publicationMarker = regexp.MustCompile(`<!-- codeye:publication run=([0-9a-f-]{36}) version=([0-9]{1,20}) head=([0-9a-f]{40,64}) -->`)

// Publication is what the publication marker of a posted comment says.
type Publication struct {
	RunID   string
	Version int64
	Head    string
}

// ParsePublication reads the publication marker of a comment body.
func ParsePublication(body string) (Publication, bool) {
	m := publicationMarker.FindStringSubmatch(body)
	if m == nil {
		return Publication{}, false
	}
	v, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return Publication{}, false
	}
	return Publication{RunID: m[1], Version: v, Head: m[3]}, true
}

// Render is the comment body in Korean.
func Render(in Input) string {
	var b strings.Builder
	b.WriteString(ProjectMarker(in.ProjectID) + "\n")
	fmt.Fprintf(&b, "<!-- codeye:publication run=%s version=%d head=%s -->\n", in.RunID, in.Version, in.Pin.HeadSHA)
	b.WriteString("### " + msg("title") + "\n\n")
	p := in.Pin
	r := in.Report
	if r == nil {
		fmt.Fprintf(&b, msg("no_report")+"\n", short(p.HeadSHA))
		return finish(&b, msg("report_sentence"))
	}
	if r.Analysis != nil {
		fmt.Fprintf(&b, "- "+msg("staged.status")+"\n", report.Korean.Label("status."+r.Status))
		fmt.Fprintf(&b, "- "+msg("head")+"\n", short(p.HeadSHA), short(p.BaseSHA))
		if in.CurrentHead != "" && in.CurrentHead != p.HeadSHA {
			fmt.Fprintf(&b, "- **"+msg("head_moved")+"**\n", short(in.CurrentHead))
		}
		staged(&b, in)
		return closing(&b, reportSentence(in)+"\n")
	}
	fmt.Fprintf(&b, "- "+msg("status")+"\n", report.Korean.Label("status."+r.Status), report.Korean.Label("verdict."+r.QualityVerdict))
	if line := areaLine(r); line != "" {
		b.WriteString("- " + line + "\n")
	}
	if line := directLine(r); line != "" {
		b.WriteString("- " + line + "\n")
	}
	fmt.Fprintf(&b, "- "+msg("head")+"\n", short(p.HeadSHA), short(p.BaseSHA))
	if in.CurrentHead != "" && in.CurrentHead != p.HeadSHA {
		fmt.Fprintf(&b, "- **"+msg("head_moved")+"**\n", short(in.CurrentHead))
	}
	s := r.PullRequest
	if s != nil {
		if s.Review.SentToModel != nil {
			fmt.Fprintf(&b, "- "+msg("files")+"\n", s.Review.Reviewable, *s.Review.SentToModel)
		} else {
			fmt.Fprintf(&b, "- "+msg("files_no_model")+"\n", s.Review.Reviewable)
		}
		if s.FilesRemoved > 0 {
			fmt.Fprintf(&b, "- "+msg("files_removed")+"\n", s.FilesRemoved)
		}
		switch s.LineBasis {
		case report.LineBasisMixed:
			fmt.Fprintf(&b, "- "+msg("basis_mixed")+"\n", s.FilesWithoutLines)
		case report.LineBasisFiles:
			b.WriteString("- " + msg("basis_files") + "\n")
		}
	}
	for _, line := range settingsLines(r, p) {
		b.WriteString("- " + line + "\n")
	}
	b.WriteString("\n")
	shownF, shownO, omitted := 0, 0, 0
	if s != nil {
		findings, observations := changedItems(r, s)
		omitted = max(0, len(findings)-maxFindings)
		// A diagnostic a listed finding stands on is not listed again.
		covered := map[string]bool{}
		for i, f := range findings {
			if i == maxFindings {
				break
			}
			for _, id := range f.f.ObservationIDs {
				covered[id] = true
			}
		}
		var rest []report.Observation
		for _, o := range observations {
			if covered[o.ID] {
				shownO++
			} else {
				rest = append(rest, o)
			}
		}
		observations = rest
		if len(findings) > 0 {
			b.WriteString("#### " + msg("findings") + "\n\n")
			for i, f := range findings {
				if i == maxFindings {
					break
				}
				shownF++
				fmt.Fprintf(&b, "%d. **[%s] %s** — %s", i+1, severity(f.f.Severity), oneLine(f.f.Title), place(f.path, f.line))
				if in.OnLines[f.f.ID] {
					b.WriteString(" · " + msg("on_lines"))
				}
				if link := FindingLink(in.PublicOrigin, in.ProjectID, in.RunID, f.f.ID); link != "" {
					// The service's own address, never stored text.
					b.WriteString(" · [" + msg("finding_link") + "](" + link + ")")
				}
				b.WriteString("\n")
				if x := f.f.Recheck; x != nil {
					b.WriteString("   " + recheckLine(f.f) + "\n")
				}
				if impact := oneLine(f.f.Impact); impact != "" {
					b.WriteString("   " + impact + "\n")
				}
			}
			b.WriteString("\n")
		}
		if len(observations) > 0 && shownF < maxFindings {
			b.WriteString("#### " + msg("diagnostics") + "\n\n")
			for i, o := range observations {
				if i == maxDiagnoses {
					break
				}
				shownO++
				fmt.Fprintf(&b, "- %s %s — %s\n", plain(o.Tool), code(o.RuleID), place(o.Location.Path, o.Location.StartLine))
			}
			b.WriteString("\n")
		}
		inF, inO := s.Findings.InChanges(), s.Observations.InChanges()
		if inF+inO == 0 {
			b.WriteString(noneInChanges(*r) + "\n\n")
			fmt.Fprintf(&b, msg("elsewhere")+"\n\n", s.Findings.PreExisting(), s.Observations.PreExisting())
		} else {
			fmt.Fprintf(&b, msg("rest")+"\n\n", inF-shownF, inO-shownO, s.Findings.PreExisting(), s.Observations.PreExisting())
		}
	}
	if line := inlineLine(in.Inline, false); line != "" {
		b.WriteString(line + "\n\n")
	}
	if gaps := gapLines(r); len(gaps) > 0 {
		b.WriteString("#### " + msg("gaps") + "\n\n")
		for _, g := range gaps {
			b.WriteString("- " + g + "\n")
		}
		b.WriteString("\n")
	}
	footer := reportSentence(in)
	if omitted > 0 {
		footer = fmt.Sprintf(msg("omitted"), omitted) + " " + footer
	}
	return finish(&b, footer)
}

// reportSentence points to the run's report.
func reportSentence(in Input) string {
	if in.PublicOrigin == "" {
		return msg("report_sentence")
	}
	return fmt.Sprintf(msg("report_link"), in.PublicOrigin+"/#project="+url.QueryEscape(in.ProjectID)+"&run="+url.QueryEscape(in.RunID))
}

// areaLine is the report's default list by area and the reference count,
// the numbers the report's first screen shows (summary.areas, builder 36
// on); "" for an earlier revision.
func areaLine(r *report.Report) string {
	a := r.Summary.Areas
	if a == nil {
		return ""
	}
	parts := make([]string, 0, len(report.Areas)+1)
	for _, area := range report.Areas {
		if area == report.AreaCodeReview && !report.AIReviewRan(*r) {
			// An AI review that did not run has no count: a dash, not 0.
			parts = append(parts, report.Korean.Label("area."+area)+" —")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d", report.Korean.Label("area."+area), a.Of(area)))
	}
	parts = append(parts, fmt.Sprintf("%s %d", report.Korean.Label("area.reference"), a.Reference))
	return strings.Join(parts, " · ")
}

// recheckLine is the recheck of a listed finding: its result and the runs
// that answered. A finding on the default list whose recheck slot never
// started shows the name alone.
func recheckLine(f report.Finding) string {
	x := f.Recheck
	name := report.Korean.Label("recheck." + x.Outcome)
	if report.UnrecheckedListed(f) && x.RunsPlanned == 0 {
		return name
	}
	return fmt.Sprintf(msg("recheck"), name, x.RunsPlanned, x.RunsDone)
}

// directLine is what the AI review that read the repository found: the
// problems it suspects after the recheck, the ones it did not answer, and
// the ones it moved to the reference group, by result; "" when that path
// did not run or no review of it ended with a result. Before
// report.UnrecheckedListedSince the ones it did not answer were in the
// reference group.
func directLine(r *report.Report) string {
	c := r.CodeReview
	if c == nil || c.Recheck == nil || c.Sessions == nil || c.Sessions.Accepted == 0 {
		// No review ended with a result: the area line's dash says so.
		return ""
	}
	k := c.Recheck
	line := fmt.Sprintf(msg("direct_listed"), k.Candidates, k.Supported, k.NotRechecked+k.NotRun, k.Refuted, k.Inconclusive)
	if n, err := strconv.Atoi(r.Builder.Version); err != nil || n < report.UnrecheckedListedSince {
		line = fmt.Sprintf(msg("direct"), k.Candidates, k.Supported, k.Refuted, k.Inconclusive, k.NotRechecked+k.NotRun)
	}
	if o := c.StaticRecheck; o != nil {
		// The static analysis rows the recheck examined: the area line
		// above already counts them where they were placed.
		line += "\n- " + fmt.Sprintf(msg("static_recheck"), o.Rows, o.Supported, o.Refuted, o.Inconclusive, o.NotRechecked+o.NotRun)
	}
	return line
}

// settingsLines say what the repository settings did to the run, from the
// report's settings section and the pin's changed files: that the base
// commit's file was applied and how many changed files it left out of the
// analysis, that the base file could not be read, and that the pull
// request changes the file. A run the settings did not touch gets none, so
// its comment is the one it was before settings existed.
func settingsLines(r *report.Report, p domain.PullRequest) []string {
	s := r.RepositorySettings
	if s == nil {
		return nil
	}
	var out []string
	switch s.State {
	case reposettings.StateApplied:
		excluded := 0
		// A pull-request run analyses the whole repository.
		if a := report.SettingsEffect(s, domain.Scope{Kind: "full"}); a != nil {
			for _, f := range p.Files {
				if f.Status != "removed" && a.Excludes(f.Path) {
					excluded++
				}
			}
		}
		out = append(out, fmt.Sprintf(msg("settings_applied"), short(s.BaseSHA), excluded, s.SuppressedObservations))
	case reposettings.StateUnavailable:
		out = append(out, fmt.Sprintf(msg("settings_unavailable"), short(s.BaseSHA)))
	}
	if s.PullRequestChange == reposettings.ChangeChanged {
		out = append(out, msg("settings_changed"))
	}
	return out
}

// inlineLine says what the line comments came to, "" when there is nothing
// to say (turned off, no action item, not tried yet). The items of an
// analysis by stages have a name of their own.
func inlineLine(o *postgres.InlineOutcome, staged bool) string {
	if o == nil {
		return ""
	}
	msg := func(k string) string {
		if t, ok := messages["staged."+k]; ok && staged {
			return t
		}
		return msg(k)
	}
	var parts []string
	switch o.State {
	case postgres.InlineOutcomePosted, postgres.InlineOutcomePartial, postgres.InlineOutcomeFailed:
		if n := o.Posted + o.Already; n > 0 {
			parts = append(parts, fmt.Sprintf(msg("inline_posted"), n, o.Posted, o.Already))
			if o.Already > 0 {
				parts = append(parts, msg("inline_already"))
			}
		}
		if o.Reason != "" && o.NotPosted > 0 {
			parts = append(parts, fmt.Sprintf(msg("inline_failed"), o.NotPosted, inlineReason(o.Reason)))
		}
	case postgres.InlineOutcomePending:
		// The result comment is posted while the line comments wait for a
		// later attempt, which updates this line.
		if n := o.Posted + o.Already; n > 0 {
			parts = append(parts, fmt.Sprintf(msg("inline_posted"), n, o.Posted, o.Already))
		}
		parts = append(parts, fmt.Sprintf(msg("inline_pending"), inlineReason(o.Reason)))
	case postgres.InlineOutcomeSkipped:
		parts = append(parts, fmt.Sprintf(msg("inline_skipped"), inlineReason(o.Reason)))
		if n := o.Posted + o.Already; n > 0 {
			parts = append(parts, fmt.Sprintf(msg("inline_posted"), n, o.Posted, o.Already))
		}
	case postgres.InlineOutcomeNothing:
		if o.Outside == 0 {
			return ""
		}
	default:
		return ""
	}
	var rest []string
	if o.Outside > 0 {
		rest = append(rest, fmt.Sprintf(msg("inline_outside"), o.Outside))
	}
	if o.OverLimit > 0 {
		rest = append(rest, fmt.Sprintf(msg("inline_over_limit"), o.Limit, o.OverLimit))
	}
	if len(rest) > 0 {
		parts = append(parts, fmt.Sprintf(msg("inline_rest"), strings.Join(rest, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "- " + strings.Join(parts, " ")
}

func inlineReason(reason string) string {
	if t, ok := inlineReasons[reason]; ok {
		return t
	}
	return code(reason)
}

// ConfiguredOrigin uses the same first, canonical public address as the service.
func ConfiguredOrigin(origins []string) string {
	if len(origins) == 0 {
		return ""
	}
	return origins[0]
}

func finish(b *strings.Builder, ending string) string {
	return closing(b, "<sub>"+msg("footer")+"</sub>\n\n"+ending+"\n")
}

// closing ends the comment with footer, cutting what stands before it to
// keep the comment within MaxBody.
func closing(b *strings.Builder, footer string) string {
	out := b.String()
	if len(out)+len(footer) > MaxBody {
		mark := "\n\n" + msg("cut") + "\n"
		cut := MaxBody - len(footer) - len(mark)
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + mark
	}
	return out + footer
}

type findingAt struct {
	f     report.Finding
	path  string
	line  int
	scope string
}

var severityOrder = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

// changedItems are the open findings and the diagnostics in the changes on
// the report's default list (a reference result is counted, not listed):
// the findings on the changed (or removed) lines before those elsewhere in a
// changed file whose lines GitHub did not list, then by validation class
// (reproduced, supported, a triage problem not yet confirmed, other
// unconfirmed ones; report.ValidationClass), most severe first within a
// class, in the order of the section's items otherwise.
func changedItems(r *report.Report, s *report.PullRequestSection) ([]findingAt, []report.Observation) {
	findings := map[string]report.Finding{}
	for _, f := range r.Findings {
		findings[f.ID] = f
	}
	observations := map[string]report.Observation{}
	for _, o := range r.Observations {
		observations[o.ID] = o
	}
	var fs []findingAt
	var os []report.Observation
	for _, it := range s.Items {
		switch it.Kind {
		case "finding":
			// A candidate that was not sent to verification, or a hypothesis about
			// diagnostics outside shipped code, is listed in the report, never in
			// the short list of a comment.
			if f, ok := findings[it.ID]; ok && f.Disposition == "open" && f.Validation != report.ValidationRefuted && !report.FindingNotShipped(f) && !report.FindingHypothesisNotShipped(f) && f.Reference == "" {
				fs = append(fs, findingAt{f: f, path: it.Path, line: it.Line, scope: it.Scope})
			}
		case "observation":
			if o, ok := observations[it.ID]; ok && o.Location != nil && o.Reference == "" {
				os = append(os, o)
			}
		}
	}
	sort.SliceStable(fs, func(i, j int) bool {
		if li, lj := fs[i].scope == report.ScopeChangedLines, fs[j].scope == report.ScopeChangedLines; li != lj {
			return li
		}
		a, b := fs[i].f, fs[j].f
		if ca, cb := report.ValidationClass(a), report.ValidationClass(b); ca != cb {
			return ca < cb
		}
		return rank(severityOrder, a.Severity, 5) < rank(severityOrder, b.Severity, 5)
	})
	return fs, os
}

func rank(m map[string]int, k string, missing int) int {
	if v, ok := m[k]; ok {
		return v
	}
	return missing
}

// gapLines are the report's gaps grouped by section and code, most
// frequent first, at most maxGaps lines. A graded report (builder 36 on)
// lists the gaps its one gap count counts: the gaps that only say the AI
// review did not run are left out, as on the report's first screen.
func gapLines(r *report.Report) []string {
	type key struct{ section, code string }
	count := map[key]int{}
	var keys []key
	gaps := r.Gaps
	if r.Summary.Areas != nil {
		gaps, _ = report.CountedGaps(*r)
	}
	for _, g := range gaps {
		k := key{g.Section, g.Code}
		if count[k] == 0 {
			keys = append(keys, k)
		}
		count[k]++
	}
	sort.SliceStable(keys, func(i, j int) bool { return count[keys[i]] > count[keys[j]] })
	var out []string
	for i, k := range keys {
		if i == maxGaps {
			out = append(out, fmt.Sprintf(msg("gaps_more"), len(keys)-maxGaps))
			break
		}
		out = append(out, fmt.Sprintf("%s: %s (%d)", report.Korean.Label("section."+k.section), report.Korean.Label("gap."+k.code), count[k]))
	}
	return out
}

func severity(s string) string {
	if t, ok := severities[s]; ok {
		return t
	}
	return plain(s)
}

func place(path string, line int) string {
	if line > 0 {
		return code(path + ":" + strconv.Itoa(line))
	}
	return code(path)
}

func short(sha string) string {
	if len(sha) > 7 {
		return code(sha[:7])
	}
	return code(sha)
}

var (
	codeSpan = regexp.MustCompile("`[^`]*`")
	fence    = regexp.MustCompile("(?s)```.*?(```|$)")
	mention  = regexp.MustCompile(`@([A-Za-z0-9])`)
	issueRef = regexp.MustCompile(`#([0-9])`)
	// GH-123 is an issue reference too; URLs and www. addresses autolink.
	ghRef     = regexp.MustCompile(`(?i)\b(gh)-([0-9])`)
	autolink  = regexp.MustCompile(`(?i)(https?:|www)(//|\.)`)
	spaceRuns = regexp.MustCompile(`\s+`)
)

// oneLine is model text made safe for the comment: code fences and code
// spans are dropped, the first line kept and cut, HTML and the CODEYE
// marker neutralized, and mentions and issue references broken so the
// comment notifies nobody and links nothing.
func oneLine(s string) string {
	s = fence.ReplaceAllString(s, " ")
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = codeSpan.ReplaceAllString(s, "…")
	s = strings.TrimSpace(spaceRuns.ReplaceAllString(plain(s), " "))
	if utf8.RuneCountInString(s) > maxLine {
		s = string([]rune(s)[:maxLine-1]) + "…"
	}
	return s
}

// plain neutralizes text outside code spans: HTML (and so the hidden
// markers), mentions, issue references, links and markdown emphasis. "&"
// is escaped first, so a character reference such as &#64; or &commat;
// shows as text and cannot become a mention or a reference after the
// other replacements.
func plain(s string) string {
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "`", "'", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "|", "\\|").Replace(s)
	s = mention.ReplaceAllString(s, "@⁠$1")
	s = issueRef.ReplaceAllString(s, "#⁠$1")
	s = ghRef.ReplaceAllString(s, "${1}⁠-$2")
	return autolink.ReplaceAllString(s, "$1⁠$2")
}

// code is a code span for a path or rule; backticks and line breaks in it
// are replaced so the span cannot end early.
func code(s string) string {
	s = strings.NewReplacer("`", "'", "\n", " ", "\r", " ").Replace(s)
	return "`" + s + "`"
}

// noneInChanges says the changes had no finding or diagnostic only of what
// the run analyzed: as is when every analysis task completed, of the
// analyzed part when some did, and the analysis state when none did.
func noneInChanges(r report.Report) string {
	switch c := report.AnalysisCoverage(r); c {
	case report.CheckAll:
		return msg("none_in_changes")
	case report.CheckSome:
		return msg("none_in_changes_partial")
	default:
		return report.Korean.Label("check." + c)
	}
}

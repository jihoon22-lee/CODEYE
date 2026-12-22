package report

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

func displayDocumentScope(scope string) string {
	scope = strings.TrimSpace(scope)
	if scope == "." {
		return ""
	}
	return scope
}

func scopedDocumentText(scope, text string) string {
	if scope = displayDocumentScope(scope); scope != "" {
		return "[" + scope + "] " + text
	}
	return text
}

func comparisonCoversContract(comparisons []DocComparison, contract DocContract) bool {
	if openingText(contract.Statement, "") == "" {
		return false
	}
	for _, comparison := range comparisons {
		if strings.TrimSpace(comparison.Statement) == strings.TrimSpace(contract.Statement) &&
			displayDocumentScope(comparison.AppliesTo) == displayDocumentScope(contract.AppliesTo) &&
			!slices.ContainsFunc(contract.EvidenceIDs, func(id string) bool { return !slices.Contains(comparison.DocumentEvidenceIDs, id) }) {
			return true
		}
	}
	return false
}

// withInsights adds the same evidence-backed assessments to both export layouts.
func withInsights(v secView) secView {
	for i := range v.Sections {
		block := &v.Sections[i]
		switch block.ID {
		case SectionDocuments:
			lead, records := readingLead(block.Parts)
			block.Parts = []secPart{lead}
			if reading := v.documentReading(v.R.Documents); reading != nil {
				block.Parts = append(block.Parts, secPart{Reading: reading})
			}
			block.Parts = append(block.Parts, secPart{Fold: v.L.Label("docs.reading_discovery"), Parts: records})
		case SectionCodeReview:
			block.Parts = v.codeReviewReadingOrder(block.Parts)
		}
	}
	v.Actions = v.buildActions()
	return v
}

func readingLead(parts []secPart) (secPart, []secPart) {
	records := slices.Clone(parts)
	lead := secPart{Paras: records[0].Paras[:1]}
	records[0].Paras = records[0].Paras[1:]
	return lead, records
}

type workflowReadingView struct {
	Heading, Context string
	Items            []secItem
}

func (v secView) workflowCitations(w *RelatedWorkflow, evidence []SectionEvidence) *workflowReadingView {
	if w == nil {
		return nil
	}
	ids := w.evidenceIDs()
	items := make([]secItem, 0, len(ids))
	for i, role := range []string{"read", "change", "test"} {
		sources := v.sourceCitations([]string{ids[i]}, evidence)
		if len(sources) > 0 {
			items = append(items, secItem{Label: v.L.Label("workflow." + role), Sources: sources})
		}
	}
	return &workflowReadingView{Heading: v.L.Label("workflow.heading"), Context: v.L.Label("workflow.context"), Items: items}
}

func mdWorkflowCitations(p func(...string), reading *workflowReadingView) {
	if reading == nil {
		return
	}
	p("**", mdText(reading.Heading), "**")
	p()
	p(mdText(reading.Context))
	p()
	for _, item := range reading.Items {
		p(mdText(item.Label))
		mdCitations(p, item.Sources)
	}
}

func comparisonAnchor(i int) string { return "document-comparison-" + strconv.Itoa(i+1) }
func strengthAnchor(i int) string   { return "code-strength-" + strconv.Itoa(i+1) }

type sourceCitation struct {
	File, Range, Location, Coverage                   string
	ID, Anchor, Jump                                  string
	ExcerptLocation, Text, Omitted                    string
	URL, LinkLabel                                    string
	ActionLabel, StoredLabel                          string
	CitationLabel, PreviewLabel, FullLabel, WrapLabel string
	Example                                           *documentExample
	ExampleLabel                                      string
	StartLine, EndLine, ExcerptStart                  int
	CoveredByPreview, PrintLocation                   bool
}

type sourcePreview struct {
	Location, Label, Citation, CitationLabel    string
	File, PreviewRange, FullRange, FullLocation string
	PreviewLabel, FullLabel, WrapLabel          string
	Lines, FullLines                            []sourcePreviewLine
}

type sourcePreviewLine struct {
	Number int
	Text   string
	Focus  bool
}

func (s sourceCitation) Preview() *sourcePreview {
	return s.previewFor("")
}

var previewIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

func (s sourceCitation) previewFor(title string) *sourcePreview {
	if s.Text == "" || s.ExcerptStart < 1 {
		return nil
	}
	lines := strings.Split(s.Text, "\n")
	inside := s.StartLine >= s.ExcerptStart && s.EndLine < s.ExcerptStart+len(lines)
	focus := -1
	if inside && s.StartLine == s.EndLine {
		focus = s.StartLine - s.ExcerptStart
	} else {
		focus = previewSymbolLine(lines, title)
	}
	if focus < 0 && inside && s.EndLine-s.StartLine < 5 {
		focus = s.StartLine - s.ExcerptStart
	}
	first, last := 0, len(lines)
	if focus >= 0 {
		first = max(0, min(focus-1, len(lines)-5))
		last = min(first+5, len(lines))
	}
	preview := &sourcePreview{
		Location: sourceRange(s.File, s.ExcerptStart+first, s.ExcerptStart+last-1), Label: s.StoredLabel,
		File: s.File, PreviewRange: strconv.Itoa(s.ExcerptStart+first) + "–" + strconv.Itoa(s.ExcerptStart+last-1),
		PreviewLabel: s.PreviewLabel, FullLabel: s.FullLabel, WrapLabel: s.WrapLabel,
	}
	if first > 0 || last < len(lines) {
		preview.FullRange = strconv.Itoa(s.ExcerptStart) + "–" + strconv.Itoa(s.ExcerptStart+len(lines)-1)
		preview.FullLocation = s.ExcerptLocation
		if s.StartLine == s.ExcerptStart && s.EndLine == s.ExcerptStart+len(lines)-1 {
			preview.FullLabel = s.CitationLabel
		}
		for index, text := range lines {
			preview.FullLines = append(preview.FullLines, sourcePreviewLine{s.ExcerptStart + index, text, index == focus})
		}
	}
	if s.EndLine-s.StartLine >= 5 && preview.Location != s.Location {
		preview.Citation, preview.CitationLabel = s.Location, s.CitationLabel
	}
	for index := first; index < last; index++ {
		preview.Lines = append(preview.Lines, sourcePreviewLine{s.ExcerptStart + index, lines[index], index == focus})
	}
	return preview
}

func previewSymbolLine(lines []string, title string) int {
	if exact := strings.TrimSpace(title); exact != "" {
		found := -1
		for i, line := range lines {
			if strings.TrimSpace(line) != exact {
				continue
			}
			if found >= 0 {
				found = -1
				break
			}
			found = i
		}
		if found >= 0 {
			return found
		}
	}
	for _, part := range inlineCodeParts(title) {
		if !part.Code || !previewIdentifier.MatchString(part.Text) {
			continue
		}
		token := regexp.MustCompile(`\b` + part.Text + `\b`)
		found := -1
		for i, line := range lines {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "# ") || !token.MatchString(line) {
				continue
			}
			if found >= 0 {
				found = -1
				break
			}
			found = i
		}
		if found >= 0 {
			return found
		}
	}
	return -1
}

func (s sourceCitation) Brief() sourceCitation {
	if s.URL != "" {
		s.Text = ""
	}
	return s
}

func (v secView) sourceCitations(ids []string, evidence []SectionEvidence) []sourceCitation {
	var list []sourceCitation
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		for _, e := range evidence {
			if e.ID != id {
				continue
			}
			source := v.citeSectionEvidence(e)
			if !seen[source.Location] {
				list = append(list, source)
				seen[source.Location] = true
			}
			break
		}
	}
	return list
}

func (v secView) citeSectionEvidence(e SectionEvidence) sourceCitation {
	s := newSourceCitation(v.L, e.Kind, e.Path, e.StartLine, e.EndLine, e.Excerpt)
	s.ID = e.ID
	s.URL = snapshotBrowserURL(v.R, e.Path, e.StartLine, e.EndLine)
	s.LinkLabel = v.L.Label("opening.open_source")
	return s
}

func newSourceCitation(l Locale, kind, path string, start, end int, excerpt *sourceexcerpt.Excerpt) sourceCitation {
	s := citeSource(path, start, end, excerpt)
	s.ActionLabel = l.Label("evidence.view_code")
	switch kind {
	case "document":
		s.ActionLabel = l.Label("evidence.view_document")
		if excerpt != nil && (excerpt.StartLine > start || excerpt.EndLine < end) {
			s.Coverage = tf(l, "docs.citation_stored_ranges", start, end, excerpt.StartLine, excerpt.EndLine)
		}
	case "test":
		s.ActionLabel = l.Label("evidence.view_test_code")
	case "manifest":
		s.ActionLabel = l.Label("evidence.view_manifest")
	}
	s.StoredLabel = l.Label("evidence.stored_excerpt")
	s.CitationLabel = l.Label("evidence.cited_range")
	s.PreviewLabel = l.Label("evidence.preview")
	s.FullLabel = l.Label("evidence.full_saved")
	s.WrapLabel = l.Label("evidence.wrap")
	return s
}

// citeFindingEvidence cites one located evidence of a finding. In a report
// with code, a code or document evidence without stored text states why
// instead of showing nothing: the reason the builder recorded
// (excerpt_omitted), or for a builder before ExcerptOmittedSince, which
// recorded none, that the text was not stored.
func (v secView) citeFindingEvidence(e Evidence) sourceCitation {
	s := v.citeEvidence(e.Kind, e.Location.Path, e.Location.StartLine, e.Location.EndLine, e.Excerpt)
	s.Omitted = excerptOmittedText(v.L, v.R, e)
	return s
}

// citedTextAbsent is a supported AI review finding of a report with code
// (builder ExcerptScreenSince) none of whose located code or document
// evidence shows text: the verdict is the verification record's, but the
// reader cannot see the lines it rests on, so the renderers say so beside it.
func citedTextAbsent(r Report, f Finding) bool {
	if !r.Export.IncludeCode || !builderAtLeast(r.Builder.Version, ExcerptScreenSince) ||
		f.Validation != ValidationSupported || !usesModelExcerpts(&r, f.ID) {
		return false
	}
	located := false
	for _, e := range f.Evidence {
		if e.Location == nil || e.Kind != "code" && e.Kind != "document" {
			continue
		}
		if e.Excerpt != nil {
			return false
		}
		located = true
	}
	return located
}

// citedTextNote is the note of citedTextAbsent, or "".
func citedTextNote(l Locale, r Report, f Finding) string {
	if citedTextAbsent(r, f) {
		return l.Label("finding.cited_text_absent")
	}
	return ""
}

// validationState is the finding's state label (findingState) with
// citedTextNote.
func validationState(l Locale, r Report, f Finding) string {
	return withNote(findingState(l, f), citedTextNote(l, r, f))
}

// findingState is the label of a finding's validation, or for a direct
// review finding on the default list the recheck did not answer its name
// "다시 확인 못 함" (UnrecheckedListed). A problem the stages found says what
// the recheck decided.
func findingState(l Locale, f Finding) string {
	if f.Problem != nil {
		return lab(l, "analysis.value", cmp.Or(f.Problem.Verdict, "suggested"))
	}
	if UnrecheckedListed(f) {
		return lab(l, "recheck", f.Recheck.Outcome)
	}
	return lab(l, "validation", f.Validation)
}

func withNote(state, note string) string {
	if note == "" {
		return state
	}
	return state + " · " + note
}

// findingStates are the citedTextNote of the findings that have one, for a
// part that lists findings in full (secPart.States).
func findingStates(l Locale, r Report, findings []Finding) map[string]string {
	var out map[string]string
	for _, f := range findings {
		if note := citedTextNote(l, r, f); note != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[f.ID] = note
		}
	}
	return out
}

func excerptOmittedText(l Locale, r Report, e Evidence) string {
	if !r.Export.IncludeCode || e.Excerpt != nil || e.Location == nil || (e.Kind != "code" && e.Kind != "document") {
		return ""
	}
	reason := e.ExcerptOmitted
	if reason == "" {
		reason = ReasonExcerptNotStored
	}
	text, _ := l.CodeLabel(reason)
	return text
}

func (v secView) citeEvidence(kind, path string, start, end int, excerpt *sourceexcerpt.Excerpt) sourceCitation {
	s := newSourceCitation(v.L, kind, path, start, end, excerpt)
	if v.Summary {
		s.URL = snapshotBrowserURL(v.R, path, start, end)
		s.LinkLabel = v.L.Label("opening.open_source")
	}
	return s
}

// snapshotBrowserURL derives only a link to the stored Git snapshot, in an
// export with code. URLs in model content are never used as navigation
// targets.
func snapshotBrowserURL(r Report, path string, start, end int) string {
	if !r.Export.IncludeCode {
		return ""
	}
	return commitBrowserURL(r, path, start, end)
}

// commitBrowserURL is the repository's page of a line range at the analysed
// commit: https://{host}/{owner}/{repo}/blob/{commit}/{path}#L{start}-L{end}.
// Every path segment is percent-encoded except unreserved characters, so the
// address holds nothing Markdown, GitHub's autolinker or a mention could act
// on. "" when the report is not of a Git commit of its project.
func commitBrowserURL(r Report, path string, start, end int) string {
	if r.Project == nil || r.Inputs.SourceKind != string(domain.SourceGit) || r.Inputs.CommitSHA == nil ||
		!domain.ValidObjectID(*r.Inputs.CommitSHA) || domain.ValidateEvidencePath(path) != nil || start < 1 || end < start {
		return ""
	}
	host, err := domain.RepositoryHost(r.Project.Source)
	if err != nil {
		return ""
	}
	repo := domain.RepositoryPath(r.Project.Source)
	if pr := r.PullRequest; pr != nil && pr.HeadRepository != "" && !strings.EqualFold(pr.HeadRepository, repo) {
		return ""
	}
	escape := func(p string) string {
		segments := strings.Split(p, "/")
		for i, segment := range segments {
			segments[i] = strictPathSegment(segment)
		}
		return strings.Join(segments, "/")
	}
	return "https://" + host + "/" + escape(repo) + "/blob/" + *r.Inputs.CommitSHA + "/" + escape(path) +
		"#L" + strconv.Itoa(start) + "-L" + strconv.Itoa(end)
}

// strictPathSegment percent-encodes every byte of a path segment but the
// unreserved characters A-Z a-z 0-9 - . _ ~ (RFC 3986).
func strictPathSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sourceRange(path string, start, end int) string {
	return path + ":" + strconv.Itoa(start) + "-" + strconv.Itoa(end)
}

var locationRange = regexp.MustCompile(`:(\d+)-(\d+)$`)

// displayLocation changes only presentation. Stored locations, links and
// identities still use their original paths and ranges.
func displayLocation(location string) string {
	match := locationRange.FindStringSubmatchIndex(location)
	if match == nil {
		return location
	}
	first, last := location[match[2]:match[3]], location[match[4]:match[5]]
	if first == last {
		return location[:match[3]]
	}
	return location[:match[3]] + "–" + last
}

func citeSource(path string, start, end int, excerpt *sourceexcerpt.Excerpt) sourceCitation {
	s := sourceCitation{File: path, Range: strconv.Itoa(start) + "-" + strconv.Itoa(end), Location: sourceRange(path, start, end), StartLine: start, EndLine: end}
	if excerpt != nil {
		s.ExcerptStart = excerpt.StartLine
		s.ExcerptLocation = sourceRange(path, excerpt.StartLine, excerpt.EndLine)
		s.Text = excerpt.Text
	}
	return s
}

// A fence longer than any backtick run in the snapshot keeps its lines literal.
func mdCitations(p func(...string), sources []sourceCitation) {
	for _, x := range sources {
		mdReadingAnchor(p, x.Anchor)
		if x.Example != nil {
			p("**", mdText(x.ExampleLabel), "** ", mdCodeSpan(x.Example.Call), " → ", mdCodeSpan(x.Example.Output))
			p()
		}
		if x.Jump != "" {
			if x.URL != "" {
				p("[", mdCode(x.Location), "](#", x.Jump, ") · [", mdText(x.LinkLabel), "](<", x.URL, ">)")
			} else {
				p("[", mdCode(x.Location), "](#", x.Jump, ")")
			}
		} else if x.URL == "" {
			p(mdCode(x.Location))
		} else {
			p(mdCode(x.Location), " · [", mdText(x.LinkLabel), "](<", x.URL, ">)")
		}
		p()
		if x.Omitted != "" {
			p("_", mdText(x.Omitted), "_")
			p()
		}
		if x.Text != "" {
			if x.ExcerptLocation != "" && x.ExcerptLocation != x.Location {
				p(mdCode(x.ExcerptLocation))
				p()
			}
			fence := strings.Repeat("`", max(3, longestBacktickRun(x.Text)+1))
			p(fence)
			p(x.Text)
			p(fence)
			p()
		}
	}
}

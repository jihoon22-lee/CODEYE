package report

import (
	"bytes"
	"cmp"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Detail levels of the Markdown and HTML exports
// (docs/REPORT.md#내보내기-상세도). The summary opens with selected evidence,
// then groups long lists in each analysis section. The full level shows every
// row. Both read the same stored report as the JSON export.
const (
	DetailSummary = "summary"
	DetailFull    = "full"
)

// Finding validations (docs/REPORT.md#검증-상태).
const (
	ValidationUnreviewed   = "unreviewed"
	ValidationSupported    = "supported"
	ValidationReproduced   = "reproduced"
	ValidationRefuted      = "refuted"
	ValidationInconclusive = "inconclusive"
)

// ValidDetail reports a detail level the exports accept.
func ValidDetail(d string) bool { return d == DetailSummary || d == DetailFull }

// RenderMarkdownAt renders r at a detail level. A report without sections
// (builder 4 and earlier) has one layout for both levels.
func RenderMarkdownAt(r Report, digest string, l Locale, detail string) []byte {
	var buf bytes.Buffer
	// bytes.Buffer writes never return an error.
	_ = WriteMarkdownAt(&buf, r, digest, l, detail)
	return buf.Bytes()
}

// TextLayout is the translated model for one report projection and detail
// level. Its two writers render independently without retaining output.
type TextLayout struct {
	v secView
}

// PrepareText builds the shared model once. The caller owns the report
// and locale and must leave them unchanged while using the layout.
func PrepareText(r Report, digest string, l Locale, detail string) *TextLayout {
	if !r.hasSections() {
		return &TextLayout{v: secView{view: newView(r, digest, l)}}
	}
	var v secView
	if detail == DetailFull {
		v = withInsights(newSecView(r, digest, l))
		v.buildProjectOpening()
	} else {
		v = newSummaryView(r, digest, l)
	}
	if v.brief {
		return &TextLayout{v: v}
	}
	// The overview uses the test summary. Build its table first so a
	// navigation count never reconstructs the cases of a large suite.
	if v.ReadsTests() {
		tests := v.TestRunPart()
		v.testPart = &tests
	}
	v.overviewRows = v.ReadingOverview()
	return &TextLayout{v: v}
}

// WriteMarkdownAt writes one Markdown export directly to w.
func WriteMarkdownAt(w io.Writer, r Report, digest string, l Locale, detail string) error {
	return PrepareText(r, digest, l, detail).WriteMarkdown(w)
}

func (layout *TextLayout) WriteMarkdown(w io.Writer) error {
	var err error
	write := func(s string) {
		if err == nil {
			_, err = io.WriteString(w, s)
		}
	}
	line := func(parts ...string) {
		for _, s := range parts {
			write(s)
		}
		write("\n")
	}
	switch {
	case !layout.v.R.hasSections():
		renderLegacyMarkdown(line, layout.v.view)
	case layout.v.Summary:
		renderMarkdownSummary(line, layout.v)
	default:
		renderMarkdownSections(line, layout.v)
	}
	return err
}

// RenderHTMLAt is RenderMarkdownAt for the self-contained HTML page.
func RenderHTMLAt(r Report, digest string, l Locale, detail string) ([]byte, error) {
	var buf bytes.Buffer
	if err := WriteHTMLAt(&buf, r, digest, l, detail); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteHTMLAt executes the same templates for in-memory and discarded exports.
func WriteHTMLAt(w io.Writer, r Report, digest string, l Locale, detail string) error {
	return PrepareText(r, digest, l, detail).WriteHTML(w)
}

func (layout *TextLayout) WriteHTML(w io.Writer) error {
	if !layout.v.R.hasSections() {
		return htmlTemplate.Execute(w, layout.v.view)
	}
	return htmlSectionsTemplate.Execute(w, layout.v)
}

func (v secView) ReportStatus() string  { return lab(v.L, "report.status", v.R.Status) }
func (v secView) HasStatusBanner() bool { return v.R.Status != StatusCompleted }

// summaryShown is how many entries a grouped list shows before "외 N".
const summaryShown = 5

// summaryMessageRunes cuts a one-line description.
const summaryMessageRunes = 100

// secondaryPath reports a path below a secondary path segment
// (docs/REPORT.md#조치-항목-우선-배치; the segments have not changed since the
// rule was introduced, before builder 19). The report side
// is path-only: it does not see generated-file headers.
//
// The renderers keep their own copy of the segments and the match: a stored
// revision is drawn from its bytes and from rules fixed for the builders that
// wrote it, so a later change to record.DefaultSecondary (which the worker
// uses to choose review scope) does not regroup old revisions. A release
// that wants a different grouping adds it gated by builder version
// (docs/DECISIONS.md A107).
func secondaryPath(p string) bool {
	dirs := strings.Split(strings.ToLower(p), "/")
	dirs = dirs[:len(dirs)-1]
	goFile := strings.HasSuffix(strings.ToLower(p), ".go")
	for i := range dirs {
		for _, s := range renderSecondarySegments {
			if goFile && (s == "build" || s == "dist") {
				continue
			}
			parts := strings.Split(s, "/")
			if i+len(parts) <= len(dirs) && slices.Equal(dirs[i:i+len(parts)], parts) {
				return true
			}
		}
	}
	return false
}

// renderSecondarySegments are those segments ("build" and "dist" do not
// apply to Go files).
var renderSecondarySegments = []string{"fixtures", "testdata", "test-data", "tests/data", "examples", "samples", "demo", "vendor",
	"third_party", "node_modules", "generated", "gen", "mocks", "__snapshots__", "dist", "build"}

// secondaryDir reports a module or document directory below a secondary
// path ("." never is).
func secondaryDir(dir string) bool {
	return dir != "" && dir != "." && secondaryPath(strings.TrimSuffix(dir, "/")+"/x")
}

// moduleDir is the directory of a module ID <ecosystem>:<dir>.
func moduleDir(id string) string {
	_, dir, ok := strings.Cut(id, ":")
	if !ok {
		return id
	}
	return dir
}

// cutLine is s on one line, cut to n runes.
func cutLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// shortList is the first summaryShown entries of list and "외 N" for the
// rest; the whole list when it is that short.
func shortList(l Locale, list []string) string {
	if len(list) <= summaryShown {
		return strings.Join(list, ", ")
	}
	return strings.Join(list[:summaryShown], ", ") + " " + tf(l, "summary.more", len(list)-summaryShown)
}

// placesText lists locations primary first: every location when there are
// at most summaryShown, else the first primary ones (or, without any, the
// first two secondary ones) and how many more there are, of which how many
// are below a secondary path.
func placesText(l Locale, primary, secondary []string) string {
	if len(primary)+len(secondary) <= summaryShown {
		return strings.Join(append(append([]string{}, primary...), secondary...), ", ")
	}
	shown := primary[:min(summaryShown, len(primary))]
	if len(shown) == 0 {
		shown = secondary[:min(2, len(secondary))]
	}
	rest := len(primary) + len(secondary) - len(shown)
	restSecondary := len(secondary)
	if len(primary) == 0 {
		restSecondary -= len(shown)
	}
	out := strings.Join(shown, ", ") + " " + tf(l, "summary.more_places", rest)
	if restSecondary > 0 {
		out += " " + tf(l, "summary.of_secondary", restSecondary)
	}
	return out
}

// sevRank orders finding severities; an unknown value ranks lowest.
func sevRank(s string) int {
	switch s {
	case "critical":
		return 5
	case "high":
		return 4
	case "medium":
		return 3
	case "low":
		return 2
	case "info":
		return 1
	}
	return 0
}

// ruleGroup is the diagnostics of one rule of one analyzer in one language.
type ruleGroup struct {
	Analyzer, Rule     string
	Count              int
	Severity           string
	sev                int
	Message            string
	Primary, Secondary []string
	ObservationIDs     []string
	order              int
	main               bool
}

// staticGroups groups the located and unlocated diagnostics of a language's
// diagnostics tools by analyzer and rule (the .mNN tasks of one analyzer
// merge). Suppressed diagnostics and metrics are not in a group. Higher
// severity comes first, then main source locations.
func (v secView) staticGroups(lang StaticLanguage, obs map[string]Observation, sevOf map[string]string) []ruleGroup {
	byKey := map[string]*ruleGroup{}
	var groups []*ruleGroup
	analyzers := map[string]int{}
	for _, x := range lang.Tools {
		if p := optText(x.Purpose, PurposeDiagnostics); p != PurposeDiagnostics {
			continue
		}
		analyzer := optText(x.Analyzer, x.TaskKey)
		if _, ok := analyzers[analyzer]; !ok {
			analyzers[analyzer] = len(analyzers)
		}
		for _, id := range x.ObservationIDs {
			o, ok := obs[id]
			if !ok || o.Suppressed || o.Metric != nil {
				continue
			}
			k := analyzer + "\x00" + o.RuleID
			g := byKey[k]
			if g == nil {
				g = &ruleGroup{Analyzer: analyzer, Rule: o.RuleID, Message: cutLine(v.L.ruleDescription(analyzer, o.RuleID, v.Message[o.ID]), summaryMessageRunes), order: analyzers[analyzer]}
				byKey[k] = g
				groups = append(groups, g)
			}
			g.Count++
			g.ObservationIDs = append(g.ObservationIDs, o.ID)
			sev := sevOf[o.ID]
			if sev == "" && o.RawSeverity != nil {
				sev = *o.RawSeverity
			}
			if rank := sevRank(sev); g.Severity == "" || rank > g.sev {
				g.Severity, g.sev = sev, rank
			}
			loc := l0(v.L)
			if o.Location != nil {
				loc = sourceRange(o.Location.Path, o.Location.StartLine, o.Location.EndLine)
				if o.EvidenceState == EvidenceVerified && productLocation(o.Location.Path, o.Location.StartLine, o.Location.EndLine) {
					g.main = true
				}
			}
			if o.Location != nil && secondaryPath(o.Location.Path) {
				g.Secondary = append(g.Secondary, loc)
			} else {
				if o.Location != nil && len(g.Primary) == 0 {
					g.Message = cutLine(v.L.ruleDescription(analyzer, o.RuleID, v.Message[o.ID]), summaryMessageRunes)
				}
				g.Primary = append(g.Primary, loc)
			}
		}
	}
	out := make([]ruleGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a], out[b]
		switch {
		case x.sev != y.sev:
			return x.sev > y.sev
		case x.main != y.main:
			return x.main
		case x.Count != y.Count:
			return x.Count > y.Count
		case x.order != y.order:
			return x.order < y.order
		}
		return x.Rule < y.Rule
	})
	return out
}

// l0 is the location text of an unlocated diagnostic.
func l0(l Locale) string { return l.Label("none") }

// newSummaryView is the summary layout's section model.
func newSummaryView(r Report, digest string, l Locale) secView {
	if r.hasReadingSummary() {
		v := secView{view: newView(r, digest, l), Summary: true}
		v.brief = true
		v.Sections = v.analysisSections()
		if len(r.Gaps) > 0 {
			v.Sections = append(v.Sections, v.summaryGaps(secBlock{ID: SectionGaps, Title: l.Label("section.gaps")}))
		}
		v.Appendix = []secPart{{Paras: []string{l.Label("assessment.open_full")}}}
		v.dropDanglingLinks()
		return v
	}
	full := newSecView(r, digest, l)
	v := secView{view: full.view, taskGaps: full.taskGaps, testEvidence: full.testEvidence, Summary: true}
	byID := map[string]secBlock{}
	for _, s := range full.Sections {
		byID[s.ID] = s
	}
	obs, findings := v.observations, v.findings
	order := SectionKeys

	// Separate the opening review from the structured coverage and totals.
	ov := byID["overview"]
	v.buildProjectOpening()
	ov.Parts = nil
	if r.PullRequest != nil && r.Analysis == nil { // the analysis opens with it
		ov.Parts = []secPart{{Paras: pullRequestParas(r, l)[:1]}}
	}
	fullOverview := byID["overview"].Parts
	detail := fullOverview[0]
	detail.Paras = append(pullRequestParas(r, l), summarySentences(r, l, obs)...)
	table := *fullOverview[1].Table
	rows := map[string][]secCell{}
	for i, s := range r.Overview.Sections {
		rows[s.Key] = table.Rows[i]
	}
	table.Rows = nil
	for _, k := range order {
		if row, ok := rows[k]; ok {
			table.Rows = append(table.Rows, row)
		}
	}
	if limits := v.openingLimits(); len(limits.Paras)+len(limits.List) > 0 {
		v.OverviewDetail = append(v.OverviewDetail, limits)
	}
	v.OverviewDetail = append(v.OverviewDetail, detail, secPart{Heading: fullOverview[1].Heading, Table: &table})
	v.OverviewDetail = append(v.OverviewDetail, fullOverview[2:]...)
	scope := secPart{Heading: l.Label("coverage"), Paras: slices.Concat(v.Notes, v.Limitations)}
	scope.List = []secItem{{Label: l.Label("coverage.scope"), Text: lab(l, "scope", r.Coverage.ScopeMode)}}
	if r.Analysis == nil || v.ReadsTests() {
		scope.List = append(scope.List, secItem{Label: l.Label("tests.test"), Text: lab(l, "tests.summary", r.Coverage.TestStatus)})
	}
	if r.Analysis == nil {
		scope.List = append(scope.List, secItem{Label: l.Label("ai_review"), Text: lab(l, "review_status", r.Coverage.AIReview.Status)})
		if reason := r.Coverage.AIReview.Reason; reason != nil {
			scope.List[len(scope.List)-1].Text += " · " + reasonText(l, *reason)
		}
	}
	scopeRows := []countRow{{"inventory_files", l.Label("count.inventory_files"), strconv.Itoa(r.Coverage.InventoryFiles)}, {"tool_processed_files", l.Label("count.processed_files"), v.Processed}, {"llm_exposed_files", l.Label("count.exposed_files"), optInt(r.Coverage.LLMExposedFiles, l.Label("unknown"))}}
	if r.Analysis != nil {
		scopeRows = scopeRows[:2]
	}
	for _, row := range scopeRows {
		scope.List = append(scope.List, secItem{Label: row.Label, Text: row.Value})
	}
	if s := r.RepositorySettings; s != nil && s.ExcludedFiles > 0 {
		scope.List = append(scope.List, secItem{Label: l.Label("count.settings_excluded_files"), Text: strconv.Itoa(s.ExcludedFiles), Link: SectionRepositorySettings})
	}
	v.OverviewDetail = append(v.OverviewDetail, scope)
	v.Sections = append(v.Sections, ov)
	if b, ok := byID[SectionRepositorySettings]; ok {
		v.Sections = append(v.Sections, b)
	}

	for _, k := range order {
		b, ok := byID[k]
		if !ok {
			continue
		}
		switch k {
		case SectionCodeReview:
			b = v.summaryCodeReview(b, findings)
		case SectionStaticAnalysis:
			b = v.summaryStatic(b, obs, findings)
		case SectionMetrics:
			b = v.summaryMetrics(b, obs)
		case SectionSecrets:
			b = v.summarySecrets(b)
		case SectionEnvironment:
			b = v.summaryEnvironment(b)
		case SectionDocuments:
			b = v.summaryDocuments(b)
		case SectionGaps:
			b = v.summaryGaps(b)
		}
		v.Sections = append(v.Sections, b)
	}
	v.Sections = append(v.analysisSections(), v.Sections...)
	v.Appendix = v.summaryAppendix()
	for i := range v.Sections {
		for j := range v.Sections[i].Parts {
			x := &v.Sections[i].Parts[j]
			x.ShowEmpty = x.Empty != "" && (x.Table == nil || len(x.Table.Rows) == 0) && len(x.List) == 0 && len(x.Findings) == 0 && len(x.Cards) == 0
		}
	}
	v = withInsights(v)
	v.dropDanglingLinks()
	return v
}

// reviewScopeLine says how many code and test files of the primary paths the
// model was sent. It is empty when the ledger lists no module.
func reviewScopeLine(l Locale, c *CodeReviewSection) string {
	s := reviewScopeOf(c)
	if s == nil {
		return ""
	}
	return scopeLine(l, *s)
}

// summarySentences say in words what the run found and covered, from the
// stored sections only.
func summarySentences(r Report, l Locale, obs map[string]Observation) []string {
	var out []string
	if c := r.CodeReview; c != nil && r.Analysis == nil {
		var by = map[string]int{}
		for _, id := range c.FindingIDs {
			for _, f := range r.Findings {
				if f.ID == id {
					by[f.Validation]++
				}
			}
		}
		if n := len(c.FindingIDs); n > 0 {
			s := tf(l, "summary.model_findings", n, by[ValidationSupported]+by[ValidationReproduced])
			var rest []string
			for _, x := range []string{ValidationReproduced, ValidationInconclusive, ValidationRefuted, ValidationUnreviewed} {
				if by[x] > 0 {
					rest = append(rest, tf(l, "summary.validation."+x, by[x]))
				}
			}
			if len(rest) > 0 {
				s += " (" + strings.Join(rest, ", ") + ")"
			}
			out = append(out, s+".")
		} else if len(c.Roles) > 0 && (!graded(r) || AIReviewRan(r)) {
			// An AI review that did not run is said once, by the scope's
			// limits (openingLimits).
			out = append(out, aiNoneText(l, "summary.model_none", r.Coverage.AIReview.Status))
		}
		if s := reviewScopeLine(l, c); s != "" {
			out = append(out, s)
		}
	}
	if s := r.StaticAnalysis; s != nil {
		diag, suppressed, secondary, required := 0, 0, 0, 0
		rules, tools := map[string]bool{}, map[string]bool{}
		for _, lang := range s.Languages {
			for _, x := range lang.Tools {
				if x.Required && x.TaskStatus != string(domain.TaskSucceeded) {
					required++
				}
				if optText(x.Purpose, PurposeDiagnostics) != PurposeDiagnostics {
					continue
				}
				for _, id := range x.ObservationIDs {
					o, ok := obs[id]
					if !ok || o.Metric != nil {
						continue
					}
					diag++
					if o.Suppressed {
						suppressed++
						continue
					}
					analyzer := optText(x.Analyzer, x.TaskKey)
					rules[analyzer+"\x00"+o.RuleID], tools[analyzer] = true, true
					if o.Location != nil && secondaryPath(o.Location.Path) {
						secondary++
					}
				}
			}
		}
		line := tf(l, "summary.static", diag, len(rules), len(tools))
		if suppressed > 0 {
			line += " " + tf(l, "summary.static_suppressed", suppressed)
		}
		if secondary > 0 {
			line += " " + tf(l, "summary.static_secondary", secondary)
		}
		if required > 0 {
			line += " " + tf(l, "summary.required_not_succeeded", required)
		}
		out = append(out, line)
	}
	if m := r.Metrics; m != nil && len(m.Metrics) > 0 {
		n := 0
		for _, g := range m.Metrics {
			n += len(g.ObservationIDs)
		}
		out = append(out, tf(l, "summary.metrics", n, len(m.Metrics)))
	}
	if n, files := secretCounts(r.Secrets); n > 0 {
		out = append(out, tf(l, "summary.secrets", n, files))
	}
	gaps, aiOnly := r.Gaps, []Gap(nil)
	if graded(r) {
		// The one gap count; the gaps that only say the AI review did not
		// run are told apart.
		gaps, aiOnly = CountedGaps(r)
	}
	if len(gaps) > 0 {
		reasons := map[string]bool{}
		for _, g := range gaps {
			reasons[g.Section+"\x00"+g.Code] = true
		}
		out = append(out, tf(l, "summary.gaps", len(gaps), len(reasons)))
	}
	if len(aiOnly) > 0 {
		out = append(out, tf(l, "gaps.ai_only_line", len(aiOnly)))
	}
	return out
}

// summaryCodeReview keeps the lead, counts and roles, folds the ledger and
// shows the supported and reproduced findings as cards, the others as one
// row each.
func (v secView) summaryCodeReview(b secBlock, findings map[string]Finding) secBlock {
	l := v.L
	c := v.R.CodeReview
	var ordered []Finding
	for _, id := range c.FindingIDs {
		if finding, ok := findings[id]; ok {
			ordered = append(ordered, finding)
		}
	}
	if v.R.Analysis != nil {
		if len(ordered) > 0 {
			b.Parts = v.reviewFindingParts(ordered)
		}
		return b
	}
	parts := []secPart{b.Parts[0]}
	if !graded(v.R) || AIReviewRan(v.R) {
		// An AI review that did not run has no findings to list: its line
		// says so.
		parts = append(parts, v.reviewFindingParts(ordered)...)
	}
	for _, p := range b.Parts[1:] {
		switch {
		case c.Ledger != nil && p.Fold == ledgerSummary(l, *c.Ledger):
			continue
		case p.Heading == l.Label("review.findings"):
			if len(p.Paras) > 0 {
				// How many findings were folded into others.
				parts = append(parts, secPart{Paras: p.Paras})
			}
			continue
		}
		parts = append(parts, p)
	}
	if c.Ledger != nil {
		parts = append(parts, secPart{Fold: ledgerSummary(l, *c.Ledger), Parts: v.summaryLedger(*c.Ledger)})
	}
	b.Parts = parts
	return b
}

func (v secView) findingCard(f Finding) secCard {
	l := v.L
	c := secCard{ID: f.ID, Title: f.Title, State: validationState(l, v.R, f), Severity: lab(l, "severity", f.Severity), Tone: "attention"}
	if f.Validation == ValidationSupported || f.Validation == ValidationReproduced {
		c.Tone = "ready"
	}
	if len(f.Locations) > 0 {
		location := f.Locations[0]
		c.Location = sourceRange(location.Path, location.StartLine, location.EndLine)
		c.ShortLocation = c.Location
		if slash := strings.LastIndexByte(location.Path, '/'); slash >= 0 {
			c.ShortLocation = "…/" + sourceRange(location.Path[slash+1:], location.StartLine, location.EndLine)
		}
	}
	var previewSource sourceCitation
	if v.R.Export.IncludeCode {
		for _, evidence := range f.Evidence {
			if evidence.Kind == "code" && evidence.Location != nil && !slices.Contains(f.CounterevidenceIDs, evidence.ID) {
				source := findingCitation(l, evidence)
				if preview := source.previewFor(f.Title); preview != nil {
					c.Preview, previewSource = preview, source
					break
				}
			}
		}
	}
	seen := make(map[string]bool, len(f.Evidence))
	add := func(target *[]secItem, label, text string, refs []string) {
		item := secItem{Label: l.Label(label), Text: openingText(text, "")}
		for _, e := range f.Evidence {
			if e.Location == nil || !slices.Contains(refs, e.ID) {
				continue
			}
			x := v.citeFindingEvidence(e)
			if !seen[x.Location] {
				if c.Preview != nil && x.Text != "" && x.ExcerptLocation == previewSource.ExcerptLocation && x.Text == previewSource.Text {
					x.CoveredByPreview = true
					x.PrintLocation = x.Location != previewSource.Location
				}
				item.Sources = append(item.Sources, x)
				seen[x.Location] = true
			}
		}
		if item.Text != "" || len(item.Codes) > 0 || len(item.Sources) > 0 {
			*target = append(*target, item)
		}
	}
	var impactRefs []string
	for _, x := range f.Claims {
		if x.Assertion == f.Impact {
			impactRefs = append(impactRefs, x.EvidenceIDs...)
		}
	}
	add(&c.Lines, "opening.impact", f.Impact, impactRefs)
	add(&c.Lines, "opening.recommendation", f.Recommendation.Summary, nil)
	add(&c.Lines, "opening.severity_reason", f.SeverityReason, nil)
	if x := f.Recheck; x != nil {
		c.Context = append(c.Context, secItem{Label: lab(l, "recheck", x.Outcome), Text: recheckDetail(l, *x)})
		for _, q := range recheckQuestions(f) {
			add(&c.Context, "finding.recheck_questions", q, nil)
		}
	}
	c.Context = append(c.Context, v.readingNotes(f)...)
	if x := f.LeadRefinement; x != nil {
		add(&c.Context, "finding.lead_refinement", openingText(x.OriginalTitle, l.Label("finding.lead_refinement")), nil)
	}
	if len(f.MergedFindings) > 0 {
		// The folded findings' evidence is theirs, not this finding's: their
		// places are text in the disclosure, never sources of this card.
		add(&c.Context, "finding.merged", mergedText(l, f), nil)
		for _, m := range f.MergedFindings {
			add(&c.Context, "finding.merged_item", m.Title+" — "+strings.Join(mergedDetails(l, m), " — "), nil)
		}
	}
	for _, x := range f.Conditions {
		add(&c.Context, "opening.condition."+x.Status, x.Statement, x.EvidenceIDs)
	}
	for _, x := range f.Claims {
		if x.Assertion != f.Impact && (x.Assertion != f.Title || len(f.Conditions) == 0) {
			add(&c.Context, "opening.claim."+x.Kind, x.Assertion, x.EvidenceIDs)
		}
	}
	for _, x := range f.Verification {
		add(&c.Context, "opening.verification", x, nil)
	}
	for _, e := range f.Evidence {
		if slices.Contains(f.CounterevidenceIDs, e.ID) {
			add(&c.Context, counterKey(f), e.Description, []string{e.ID})
		}
	}
	add(&c.Context, "opening.disposition", lab(l, "disposition", f.Disposition), nil)
	return c
}

// findingSecondary reports a finding supported only by secondary source.
// If no source evidence has line ranges, use the recorded finding locations.
func findingSecondary(f Finding) bool {
	if findingHeldBack(f) {
		return true
	}
	hasSource := false
	for _, e := range f.Evidence {
		loc := e.Location
		if (e.Kind != "code" && e.Kind != "test") || loc == nil || loc.Path == "" || loc.StartLine < 1 || loc.EndLine < loc.StartLine {
			continue
		}
		hasSource = true
		if e.Kind == "code" && productLocation(loc.Path, loc.StartLine, loc.EndLine) {
			return false
		}
	}
	if hasSource {
		return true
	}
	for _, x := range f.Locations {
		if !secondaryPath(x.Path) {
			return false
		}
	}
	return len(f.Locations) > 0
}

// summaryLedger is the ledger with one row per primary module and one sum
// row for the modules below a secondary path, and the slots folded into
// runs of the same state.
func (v secView) summaryLedger(x ReviewLedger) []secPart {
	l := v.L
	parts := ledgerParts(l, x, graded(v.R) && sentReviewCalls(v.R) == 0)
	head := parts[0]
	if x.PrimarySlotsBudgetExhausted > 0 {
		head.Paras = append(head.Paras, tf(l, "summary.ledger_refused_slots", x.PrimarySlotsBudgetExhausted))
	}
	mt := *parts[1].Table
	mt.Rows = nil
	var sum LedgerModule
	secondary := 0
	accepted := 0
	for i, m := range x.Modules {
		if m.Class == record.ClassSecondary || (m.Class == "" && secondaryDir(moduleDir(m.ModuleID))) {
			secondary++
			sum.FilesEligible += m.FilesEligible
			sum.FilesSentToModel += m.FilesSentToModel
			sum.BytesSent += m.BytesSent
			sum.FilesTruncated += m.FilesTruncated
			sum.FilesWithheld += m.FilesWithheld
			sum.FilesUnreadable += m.FilesUnreadable
			sum.FilesBudgetExhausted += m.FilesBudgetExhausted
			sum.FilesSecondaryNotReached += m.FilesSecondaryNotReached
			sum.FilesNotPlanned += m.FilesNotPlanned
			sum.FilesNotSent += m.FilesNotSent
			sum.FilesWithCompletedReview += m.FilesWithCompletedReview
			if m.FilesAccepted != nil {
				accepted += *m.FilesAccepted
			}
			continue
		}
		mt.Rows = append(mt.Rows, parts[1].Table.Rows[i])
	}
	if secondary > 0 {
		row := []secCell{txt(tf(l, "summary.ledger_secondary_modules", secondary)), txt("-"), num(sum.FilesEligible), num(sum.FilesSentToModel), num(sum.BytesSent),
			num(sum.FilesTruncated), num(sum.FilesWithheld), num(sum.FilesUnreadable), num(sum.FilesBudgetExhausted), num(sum.FilesNotPlanned), num(sum.FilesNotSent), num(sum.FilesWithCompletedReview)}
		if ledgerClasses(&x) {
			row = slices.Insert(row, 1, txt(lab(l, "class", record.ClassSecondary)))
			row = slices.Insert(row, 11, num(sum.FilesSecondaryNotReached))
		}
		if x.Files != nil {
			column := 4
			if ledgerClasses(&x) {
				column++
			}
			row = slices.Insert(row, column, num(accepted))
		}
		mt.Rows = append(mt.Rows, row)
	}
	// Slots: consecutive slots of one state and reason share a row.
	type run struct {
		first, last, status, reason string
		n                           int
		modules                     []string
	}
	var runs []run
	seen := map[string]bool{}
	slotOf := map[string]LedgerSlice{}
	modulesOf := map[string][]string{}
	var keys []string
	for _, m := range x.Modules {
		for _, s := range m.Slices {
			if !seen[s.TaskKey] {
				seen[s.TaskKey] = true
				keys = append(keys, s.TaskKey)
				slotOf[s.TaskKey] = s
			}
			modulesOf[s.TaskKey] = append(modulesOf[s.TaskKey], m.ModuleID)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		_, ka, _ := record.SliceTask(a)
		_, kb, _ := record.SliceTask(b)
		if c := cmp.Compare(ka, kb); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	for _, k := range keys {
		stage, slot, _ := record.SliceTask(k)
		if stage != record.StageInvestigate {
			continue
		}
		s := slotOf[k]
		reason := optText(s.Reason, "")
		if n := len(runs); n > 0 && runs[n-1].status == s.Status && runs[n-1].reason == reason {
			runs[n-1].last, runs[n-1].n = slot, runs[n-1].n+1
		} else {
			runs = append(runs, run{first: slot, last: slot, status: s.Status, reason: reason, n: 1})
		}
		r := &runs[len(runs)-1]
		for _, m := range modulesOf[k] {
			if !slices.Contains(r.modules, m) {
				r.modules = append(r.modules, m)
			}
		}
	}
	st := &secTable{Head: []string{l.Label("col.slots"), l.Label("col.status"), l.Label("col.reason"), l.Label("col.modules")}}
	for _, r := range runs {
		span := strings.TrimLeft(r.first, "s0")
		if r.last != r.first {
			span += "–" + strings.TrimLeft(r.last, "s0")
		}
		reason := "-"
		if r.reason != "" {
			reason = reasonText(l, r.reason)
		}
		st.Rows = append(st.Rows, []secCell{txt(tf(l, "summary.slot_span", span, r.n)), txt(lab(l, "task_status", r.status)), txt(reason), txt(shortList(l, r.modules))})
	}
	taskNote := l.Label("summary.slots_lead")
	if len(runs) == 0 {
		taskNote = l.Label("ledger.no_tasks")
	}
	out := []secPart{head, {Heading: parts[1].Heading, Table: &mt, Empty: l.Label("ledger.none")}, {Heading: parts[2].Heading, Paras: []string{taskNote}, Table: st}}
	return append(out, parts[3:]...)
}

// summaryStatic is one tool table per language with one row per analyzer
// and one table of rule groups.
func (v secView) summaryStatic(b secBlock, obs map[string]Observation, findings map[string]Finding) secBlock {
	l := v.L
	languages := regularStaticLanguages(v.R)
	sevOf := staticSeverities(v.R, findings)
	parts := []secPart{b.Parts[0]}
	for _, lang := range languages {
		reading := v.staticInspectionParts(lang, obs)
		parts = append(parts, reading...)
		heading := l.Label("static.language_unknown")
		if len(reading) > 0 {
			heading = reading[0].Heading
		}
		groups := v.staticGroups(lang, obs, sevOf)
		if len(groups) == 0 {
			continue
		}
		withRelated := slices.ContainsFunc(groups, func(group ruleGroup) bool {
			return slices.ContainsFunc(group.ObservationIDs, func(id string) bool {
				return len(obs[id].Related) > 0
			})
		})
		if withRelated {
			part := v.staticResults(lang, obs)
			part.Heading = tf(l, "summary.static_rules", heading)
			parts = append(parts, part)
			continue
		}
		gt := &secTable{Head: []string{l.Label("col.tool"), l.Label("col.rule"), l.Label("col.count"), l.Label("col.severity"), l.Label("col.message"), l.Label("col.location")}}
		for _, g := range groups {
			gt.Rows = append(gt.Rows, []secCell{code(g.Analyzer), code(g.Rule), num(g.Count), txt(lab(l, "severity", g.Severity)), txt(g.Message), txt(placesText(l, g.Primary, g.Secondary))})
		}
		parts = append(parts, secPart{Heading: tf(l, "summary.static_rules", heading), Table: gt})
	}
	suppressed := 0
	for _, lang := range languages {
		for _, x := range lang.Tools {
			for _, id := range x.ObservationIDs {
				if o, ok := obs[id]; ok && o.Suppressed && o.Metric == nil {
					suppressed++
				}
			}
		}
	}
	tail := []string{tf(l, "summary.static_full", len(StaticFindingIDs(v.R)))}
	if suppressed > 0 {
		tail = append(tail, tf(l, "summary.static_suppressed_rows", suppressed))
	}
	parts = append(parts, secPart{Paras: tail})
	b.Parts = parts
	return b
}

func (v secView) summaryMetrics(b secBlock, obs map[string]Observation) secBlock {
	b.Parts = append([]secPart{b.Parts[0]}, v.goDependencyParts(true)...)
	b.Parts = append(b.Parts, v.measurementParts(obs, false)...)
	return b
}

// summarySecrets lists the detections on primary paths and counts the
// others by rule.
func (v secView) summarySecrets(b secBlock) secBlock {
	l := v.L
	sc := v.R.Secrets
	parts := []secPart{b.Parts[0], b.Parts[1]}
	dt := &secTable{Head: []string{l.Label("col.rule"), l.Label("col.location"), l.Label("col.evidence_state")}, RowIDs: []string{}}
	if graded(v.R) {
		// A graded revision lists its default list and folds the reference
		// detections by reason, as the full layout does: the stored grade,
		// not the path, decides the list.
		reference := map[string]string{}
		for _, o := range v.R.Observations {
			reference[o.ID] = o.Reference
		}
		byReason := map[string]*secTable{}
		for _, x := range sc.Detections {
			t := dt
			if ref := reference[x.ObservationID]; ref != "" {
				if byReason[ref] == nil {
					byReason[ref] = &secTable{Head: dt.Head, RowIDs: []string{}}
				}
				t = byReason[ref]
			}
			t.RowIDs = append(t.RowIDs, x.ObservationID)
			t.Rows = append(t.Rows, []secCell{code(x.RuleID), code(detectionPlace(l, x)), txt(l.Label("secrets.location_" + x.EvidenceState))})
		}
		for _, x := range sc.WithheldDetections {
			dt.RowIDs = append(dt.RowIDs, "")
			dt.Rows = append(dt.Rows, []secCell{code(x.RuleID), code(withheldPlace(x)), txt(l.Label("secrets.withheld_file"))})
		}
		p := secPart{Heading: l.Label("secrets.detections"), Table: dt, Empty: secretsNoneText(l, v.R)}
		for _, code := range ReferenceReasons {
			if t := byReason[code]; t != nil {
				p.Parts = append(p.Parts, secPart{Fold: tf(l, "keyfacts.reference_reason", lab(l, "reference", code), len(t.Rows)), Table: t})
			}
		}
		b.Parts = append(parts, p)
		return b
	}
	rules := map[string]int{}
	var ruleOrder []string
	for _, x := range sc.Detections {
		if x.Path != nil && secondaryPath(*x.Path) {
			if rules[x.RuleID] == 0 {
				ruleOrder = append(ruleOrder, x.RuleID)
			}
			rules[x.RuleID]++
			continue
		}
		dt.RowIDs = append(dt.RowIDs, x.ObservationID)
		dt.Rows = append(dt.Rows, []secCell{code(x.RuleID), code(detectionPlace(l, x)), txt(l.Label("secrets.location_" + x.EvidenceState))})
	}
	for _, x := range sc.WithheldDetections {
		dt.RowIDs = append(dt.RowIDs, "")
		dt.Rows = append(dt.Rows, []secCell{code(x.RuleID), code(withheldPlace(x)), txt(l.Label("secrets.withheld_file"))})
	}
	p := secPart{Heading: l.Label("secrets.detections"), Table: dt, Empty: noneText(l, "secrets.none", SecretsCoverage(v.R))}
	if len(ruleOrder) > 0 {
		var counts []string
		n := 0
		for _, r := range ruleOrder {
			counts = append(counts, r+" "+strconv.Itoa(rules[r]))
			n += rules[r]
		}
		p.Paras = append(p.Paras, tf(l, "summary.secrets_secondary", n, strings.Join(counts, ", ")))
		if len(dt.Rows) == 0 {
			p.Empty = ""
		}
	}
	if n := len(sc.NotScannedFiles); n > 0 {
		p.Paras = append(p.Paras, tf(l, "secrets.not_scanned_files", n, strings.Join(sc.NotScannedFiles, ", ")))
	}
	parts = append(parts, p)
	b.Parts = parts
	return b
}

// summaryEnvironment keeps the environment section but lists only primary
// modules: the modules, requirements and verdicts of modules below a
// secondary path are counted, and verdicts that are not satisfied or
// mismatched are grouped by tool and reason.
func (v secView) summaryEnvironment(b secBlock) secBlock {
	l := v.L
	e := v.R.Environment
	if e.Discovery != DiscoveryAccepted {
		return b
	}
	secondaryModule := map[string]bool{}
	var secondaryIDs []string
	for _, m := range e.Modules {
		if secondaryDir(m.Path) {
			secondaryModule[m.ID] = true
			secondaryIDs = append(secondaryIDs, m.ID)
		}
	}
	var parts []secPart
	for _, p := range b.Parts {
		switch p.Heading {
		case l.Label("env.modules"):
			t := &secTable{Head: p.Table.Head}
			for i, m := range e.Modules {
				if !secondaryModule[m.ID] {
					t.Rows = append(t.Rows, p.Table.Rows[i])
				}
			}
			p.Table = t
			if len(secondaryIDs) > 0 {
				p.Paras = append(p.Paras, tf(l, "summary.env_secondary_modules", len(secondaryIDs), shortList(l, secondaryIDs)))
			}
		case l.Label("env.requirements"):
			t := &secTable{Head: p.Table.Head}
			n := 0
			for i, q := range e.Requirements {
				if secondaryModule[q.Module] {
					n++
					continue
				}
				t.Rows = append(t.Rows, p.Table.Rows[i])
			}
			p.Table = t
			if n > 0 {
				p.Paras = append(p.Paras, tf(l, "summary.env_secondary_requirements", n))
			}
		case l.Label("env.verdicts"):
			t := &secTable{Head: []string{l.Label("col.module"), l.Label("col.tool"), l.Label("col.requirement"), l.Label("col.status"), l.Label("col.reason")}}
			type key struct{ tool, status, reason string }
			grouped := map[key][]string{}
			var keys []key
			secondary := map[string]int{}
			var secondaryMismatch [][]secCell
			for i, x := range e.Verdicts {
				if secondaryModule[x.Module] {
					// A mismatch stays visible (the overview points to it);
					// the other verdicts of secondary modules are counted.
					if x.Status == "mismatch" {
						secondaryMismatch = append(secondaryMismatch, p.Table.Rows[i])
						continue
					}
					secondary[x.Status]++
					continue
				}
				if x.Status == "satisfied" || x.Status == "mismatch" {
					t.Rows = append(t.Rows, p.Table.Rows[i])
					continue
				}
				k := key{x.Tool, x.Status, optText(x.Reason, "-")}
				if _, ok := grouped[k]; !ok {
					keys = append(keys, k)
				}
				grouped[k] = append(grouped[k], x.Module)
			}
			for _, k := range keys {
				t.Rows = append(t.Rows, []secCell{txt(shortList(l, grouped[k])), code(k.tool), code("-"), txt(lab(l, "verdict_env", k.status)), txt(reasonText(l, k.reason))})
			}
			t.Rows = append(t.Rows, secondaryMismatch...)
			p.Table = t
			if len(secondary) > 0 {
				var counts []string
				total := 0
				for _, s := range []string{"satisfied", "unknown"} {
					if secondary[s] > 0 {
						counts = append(counts, lab(l, "verdict_env", s)+" "+strconv.Itoa(secondary[s]))
						total += secondary[s]
					}
				}
				p.Paras = append(p.Paras, tf(l, "summary.env_secondary_verdicts", total, strings.Join(counts, ", ")))
			}
		}
		parts = append(parts, p)
	}
	b.Parts = parts
	return b
}

// summaryDocuments lists the documents that were read on primary paths and
// counts the others by state; the module table keeps primary modules.
func (v secView) summaryDocuments(b secBlock) secBlock {
	l := v.L
	d := v.R.Documents
	if d.Discovery != DiscoveryAccepted {
		return b
	}
	var parts []secPart
	for _, p := range b.Parts {
		switch p.Heading {
		case l.Label("docs.items"):
			t := &secTable{Head: p.Table.Head}
			notRead := map[string][]string{}
			var states []string
			secondary := 0
			for i, x := range d.Items {
				if secondaryPath(x.Path) {
					secondary++
					continue
				}
				if x.Status == "selected" {
					t.Rows = append(t.Rows, p.Table.Rows[i])
					continue
				}
				if _, ok := notRead[x.Status]; !ok {
					states = append(states, x.Status)
				}
				notRead[x.Status] = append(notRead[x.Status], x.Path)
			}
			p.Table = t
			for _, s := range states {
				p.Paras = append(p.Paras, tf(l, "summary.docs_state", lab(l, "doc_status", s), len(notRead[s]), shortList(l, notRead[s])))
			}
			if secondary > 0 {
				p.Paras = append(p.Paras, tf(l, "summary.docs_secondary", secondary))
			}
		case l.Label("docs.modules"):
			t := &secTable{Head: p.Table.Head}
			n := 0
			for i, m := range d.Modules {
				if secondaryDir(moduleDir(m.Module)) {
					n++
					continue
				}
				t.Rows = append(t.Rows, p.Table.Rows[i])
			}
			p.Table = t
			if n > 0 {
				p.Paras = append(p.Paras, tf(l, "summary.docs_secondary_modules", n))
			}
		case l.Label("docs.overlaps"):
			t := &secTable{Head: p.Table.Head}
			n := 0
			for i, o := range d.Overlaps {
				if secondaryDir(o.Path) {
					n++
					continue
				}
				t.Rows = append(t.Rows, p.Table.Rows[i])
			}
			p.Table = t
			if n > 0 {
				p.Paras = append(p.Paras, tf(l, "summary.docs_secondary_overlaps", n))
			}
		}
		parts = append(parts, p)
	}
	b.Parts = parts
	return b
}

// summaryGaps groups the gaps by section, gap and detail.
func (v secView) summaryGaps(b secBlock) secBlock {
	l := v.L
	type key struct{ section, code, detail, note string }
	names := map[string]string{}
	for _, dep := range v.R.Environment.Dependencies {
		names[dep.TaskKey] = optText(dep.Module, optText(dep.Manager, l.Label("env.dependencies")))
	}
	for _, lang := range v.R.StaticAnalysis.Languages {
		for _, tool := range lang.Tools {
			name := l.Labels["inspection.name."+checkIdentity(tool)]
			if name == "" {
				name = optText(tool.Tool, optText(tool.Analyzer, l.Label("col.tool")))
			}
			names[tool.TaskKey] = name
		}
	}
	for _, role := range v.R.CodeReview.Roles {
		names[role.Key] = reviewRoleLabel(l, role.Key)
	}
	table := func(gaps []Gap) *secTable {
		grouped := map[key][]string{}
		var keys []key
		for _, g := range gaps {
			k := key{g.Section, g.Code, optText(g.Detail, ""), gapNote(l, g)}
			if _, ok := grouped[k]; !ok {
				keys = append(keys, k)
			}
			subject := optText(g.Subject, "-")
			if name := names[subject]; name != "" {
				subject = name
			}
			grouped[k] = append(grouped[k], subject)
		}
		t := &secTable{Head: []string{l.Label("col.section"), l.Label("col.gap"), l.Label("col.detail"), l.Label("col.count"), l.Label("col.subject")}}
		for _, k := range keys {
			detail := "-"
			if k.note != "" {
				detail = k.note
			} else if k.detail != "" {
				detail = reasonText(l, k.detail)
			}
			t.Rows = append(t.Rows, []secCell{txt(lab(l, "section", k.section)), txt(lab(l, "gap", k.code)), txt(detail), num(len(grouped[k])), txt(strings.Join(grouped[k], ", "))})
		}
		return t
	}
	if !graded(v.R) {
		b.Parts = []secPart{{Paras: []string{l.Label("gaps.lead")}, Table: table(v.R.Gaps), Empty: l.Label("gaps.none")}}
		return b
	}
	// The one gap count, as the full layout shows it; the gaps that only
	// say the AI review did not run fold under the line that says so.
	counted, aiOnly := CountedGaps(v.R)
	p := secPart{Paras: []string{tf(l, "reading.gaps_count", groupedCount(v.R.Summary.Areas.Gaps)), l.Label("gaps.lead")}, Table: table(counted), Empty: l.Label("gaps.none")}
	if len(aiOnly) > 0 {
		p.Parts = []secPart{{Fold: tf(l, "gaps.ai_only", len(aiOnly)), Table: table(aiOnly)}}
	}
	b.Parts = []secPart{p}
	return b
}

// summaryAppendix retains publication records and the technical keys of incomplete tasks.
func (v secView) summaryAppendix() []secPart {
	l := v.L
	r := v.R
	var out []secPart
	execs := map[string]int{}
	for _, e := range r.Executions {
		execs[e.Status]++
	}
	var es []string
	for s, n := range execs {
		es = append(es, lab(l, "execution_status", s)+" "+strconv.Itoa(n))
	}
	sort.Strings(es)
	var bytes int64
	for _, a := range r.Artifacts {
		bytes += a.SizeBytes
	}
	out = append(out, secPart{Heading: l.Label("summary.records"), Paras: []string{
		tf(l, "summary.executions", len(r.Executions), joinOr(es, "-")),
		tf(l, "summary.artifacts", len(r.Artifacts), bytes),
		l.Label("summary.full_hint"),
	}})
	tasks := &secTable{Head: []string{l.Label("col.task"), l.Label("col.status"), l.Label("col.reason")}}
	for _, t := range r.Tasks {
		if t.Status == string(domain.TaskSucceeded) || (t.Status == string(domain.TaskSkippedPolicy) && domain.NothingToDo(optText(t.Reason, ""))) {
			continue
		}
		tasks.Rows = append(tasks.Rows, []secCell{code(t.Key), code(t.Status), code(optText(t.Reason, "-"))})
	}
	if len(tasks.Rows) > 0 {
		out = append(out, secPart{Fold: l.Label("tasks"), Table: tasks})
	}
	return out
}

// dropDanglingLinks removes in-page links whose target the summary does not
// show (a tool finding among the priorities, an observation row).
func (v *secView) dropDanglingLinks() {
	ids := map[string]bool{"appendix": true}
	var visit func([]secPart)
	visit = func(parts []secPart) {
		for _, p := range parts {
			if p.Anchor != "" {
				ids[p.Anchor] = true
			}
			for _, c := range p.Cards {
				ids[c.ID] = true
			}
			if t := p.Table; t != nil {
				for _, id := range t.RowIDs {
					ids[id] = true
				}
				for _, id := range t.ObservationIDs {
					ids[id] = true
				}
			}
			for _, f := range p.Findings {
				ids[f.ID] = true
			}
			visit(p.Parts)
		}
	}
	for _, s := range v.Sections {
		ids[s.ID] = true
		visit(s.Parts)
	}
	visit(v.Appendix)
	visit(v.OverviewDetail)
	var fix func([]secPart)
	fix = func(parts []secPart) {
		for i := range parts {
			p := &parts[i]
			for j := range p.List {
				if p.List[j].Link != "" && !ids[p.List[j].Link] {
					p.List[j].Link = ""
				}
			}
			if t := p.Table; t != nil {
				for _, row := range t.Rows {
					for k := range row {
						if row[k].Anchor != "" && !ids[row[k].Anchor] {
							row[k].Anchor = ""
						}
					}
				}
			}
			fix(p.Parts)
		}
	}
	for i := range v.Sections {
		fix(v.Sections[i].Parts)
	}
	fix(v.Appendix)
	fix(v.OverviewDetail)
}

// --- Markdown ----------------------------------------------------------------

func renderMarkdownSummary(p func(...string), v secView) {
	r, digest, l := v.R, v.Digest, v.L

	if r.Project != nil {
		p("# ", mdText(r.Project.Name))
		p()
		p(mdText(l.Label("title")))
	} else {
		p("# ", mdText(l.Label("title")))
	}
	p()
	p("**", mdText(v.ReportStatus()), "**")
	if source := v.HeaderSource(); source != "" {
		p(mdText(l.Label("report.target")), " · ", mdCode(source))
	}
	timing := v.HeaderTiming()
	for _, at := range timing.Times {
		p(mdText(at.Label), " · ", mdText(at.Display))
	}
	if timing.Duration != "" {
		p(mdText(l.Label("identity.duration")), " · ", mdText(timing.Duration))
	}
	p()
	if v.HasStatusBanner() {
		p("> ", mdText(v.Banner))
		p()
	}
	mdAreaLine(p, v.KeyFacts())
	if !r.Export.IncludeCode {
		p(mdText(l.Label("opening.code_free")))
		p()
	}
	mdPart(p, v.ReadingGuide(), l)
	mdCoverageLine(p, v.Actions)

	for _, s := range v.Sections {
		mdSectionAnchor(p, s.ID)
		p("## ", mdText(s.Title))
		p()
		for _, part := range s.Parts {
			mdComparisonAnchor(p, v.Decision, v.Behaviors, part.Anchor)
			mdPart(p, part, l)
		}
		if s.ID == "overview" {
			mdActionBlock(p, v.Actions, l)
			mdReadingOverview(p, v)
			mdPart(p, secPart{Fold: l.Label("opening.coverage_details"), Parts: v.OverviewDetail}, l)
		}
	}
	p("## ", mdText(l.Label("section.appendix")))
	p()
	for _, part := range v.Appendix {
		mdPart(p, part, l)
	}
	identity := &secTable{Head: []string{l.Label("col.item"), l.Label("opening.value")}}
	for _, field := range v.Identity() {
		identity.Rows = append(identity.Rows, []secCell{txt(field.Label), txt(field.Value)})
	}
	mdPart(p, secPart{Heading: l.Label("opening.source_details"), Table: identity}, l)
	mdTechnical(p, r, v.view, l)
	p("digest sha256: ", mdCode(digest))
}

func mdDecision(p func(...string), d projectDecision, l Locale) {
	p("### ", mdText(d.Title))
	p()
	p(mdText(d.State))
	p()
	if d.Review && (d.DocumentClaim == "" && len(d.ComparisonRows) == 0 || d.AdditionalObservation) {
		p("> ", mdText(l.Label("insight.interpretation")))
		p()
	}
	for _, row := range d.ComparisonRows {
		p("**", mdText(row.Label), "** ", mdInlineComparison(row.Text))
		p()
		for _, source := range row.Sources {
			mdCitations(p, []sourceCitation{source.Brief()})
		}
	}
	if d.DocumentClaim != "" {
		p(mdText(d.DocumentClaim))
		p()
	}
	if d.Reason != "" {
		if d.ReasonLabel != "" {
			p("**", mdText(d.ReasonLabel), "** ", mdText(d.Reason))
		} else {
			p(mdText(d.Reason))
		}
		p()
	}
	if d.Condition != "" {
		p("**", mdText(l.Label("decision.option")), "** ", mdText(d.Condition))
		p()
	}
	if d.Boundary != "" {
		p("**", mdText(l.Label("decision.unconfirmed")), "** ", mdText(d.Boundary))
		p()
	}
	if d.Limitation != "" {
		p("**", mdText(l.Label("decision.finding_limitation")), "** ", mdText(d.Limitation))
		p()
	}
	if d.Next != "" {
		label := "opening.verification"
		if d.Tone == "action" {
			label = "decision.next"
			if d.Limitation != "" {
				label = "decision.conditional_action"
			}
		}
		p("**", mdText(l.Label(label)), "** ", mdText(d.Next))
		p()
	}
	if d.Scope != "" {
		p(mdText(l.Label("col.applies_to")), " ", mdCode(d.Scope))
		p()
	}
	if d.Followup {
		p(mdText(l.Label("decision.followup")))
		p()
	}
	for _, source := range d.Sources {
		mdCitations(p, []sourceCitation{source.Brief()})
	}
	if d.Action != nil {
		line := d.Action.State
		if d.Action.Title != "" {
			line += " · " + d.Action.Title
		}
		label := "decision.priority_action"
		if d.Action.Limitation != "" {
			label = "decision.priority_review"
		}
		p("**", mdText(l.Label(label)), "** ", mdText(line))
		p()
		if d.Action.Limitation != "" {
			p("**", mdText(l.Label("decision.finding_limitation")), "** ", mdText(d.Action.Limitation))
			p()
		}
		mdCitations(p, []sourceCitation{d.Action.Source.Brief()})
	}
	if len(d.ComparisonCounts) == 0 {
		return
	}
	counts := make([]string, 0, len(d.ComparisonCounts))
	for _, row := range d.ComparisonCounts {
		counts = append(counts, mdText(row.Label)+" "+row.Value)
	}
	p("**", mdText(d.ComparisonHeading), "** · ", strings.Join(counts, " · "))
	p()
	if d.ComparisonExample != "" {
		p("**", mdText(l.Label("decision.document_claim")), "** ", mdInlineComparison(d.ComparisonExample))
		p()
	}
	anchor := d.ComparisonAnchor
	if anchor == "" {
		anchor = "documents"
	}
	p("[", mdText(l.Label("decision.documents")), "](#", anchor, ")")
	p()
}

func mdInlineComparison(s string) string {
	var prose strings.Builder
	for _, part := range inlineCodeParts(s) {
		if part.Code {
			prose.WriteString(mdCodeSpan(oneLine(part.Text)))
		} else {
			prose.WriteString(mdText(part.Text))
		}
	}
	return prose.String()
}

func mdSectionAnchor(p func(...string), section string) {
	mdReadingAnchor(p, section)
}

func mdComparisonAnchor(p func(...string), d projectDecision, behaviors projectBehaviors, anchor string) {
	if anchor != "" && (anchor == d.ComparisonAnchor || slices.ContainsFunc(behaviors.Rows, func(row projectBehavior) bool {
		return row.Anchor == anchor
	})) {
		p("<a id=\"", anchor, "\"></a>")
		p()
	}
}

// mdCards renders the finding cards of a part.
func mdCards(p func(...string), cards []secCard) {
	for _, c := range cards {
		mdReadingAnchor(p, c.ID)
		p("#### ", mdText(c.Title))
		p()
		if c.State != "" {
			p(mdText(c.State + " · " + c.Severity))
			p()
		}
		for _, items := range [][]secItem{c.Lines, c.Context} {
			for _, it := range items {
				mdItem(p, it)
			}
		}
		p()
	}
}

// FindingNotShipped reports a model candidate the platform did not send to
// verification because all its evidence is on paths that are not shipped code
// (builder 24): unreviewed with the limitation candidate_not_shipped. It is
// listed with the items of secondary paths and is neither an action item nor a
// pending candidate: it does not move the verdict.
func FindingNotShipped(f Finding) bool {
	return f.Validation == ValidationUnreviewed && slices.Contains(f.Limitations, record.LimCandidateNotShipped)
}

// FindingHypothesisNotShipped reports a model hypothesis about tool
// diagnostics that all lie on paths that are not shipped code, whose own
// evidence is on such paths too (builder 25, record.HypothesisNotShipped). It
// keeps the validation the model's verification gave it and is listed with the
// items of secondary paths, but it is neither an action item nor a pending
// candidate: it does not move the verdict, the priorities or the pull request
// comment. The report decides it from the recorded observations and evidence,
// whatever became of the verification.
func FindingHypothesisNotShipped(f Finding) bool {
	return slices.Contains(f.Limitations, record.LimHypothesisNotShipped)
}

// findingHeldBack reports a finding that is listed with the items of
// secondary paths and counted by neither the action items nor the pending
// candidates: a candidate not sent to verification or a hypothesis about
// diagnostics outside shipped code.
func findingHeldBack(f Finding) bool {
	return FindingNotShipped(f) || FindingHypothesisNotShipped(f)
}

package report

import (
	"fmt"
	"html/template"
	"iter"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The sectioned layout of reports built with SectionsSince or later
// (docs/REPORT.md#분석-종류별-절): the overview first, then one section per
// analysis kind, the consolidated gaps and the raw records. Both text
// formats render the same section model, so every number is read once from
// the stored blocks. A report without sections keeps the flat layout.

// secView is the translated section model shared by Markdown and HTML.
type secView struct {
	view
	// Prepared together before either writer runs. Older navigation
	// counts use the same outcome rows as the Markdown and HTML tables.
	testPart       *secPart
	overviewRows   []overviewReadingRow
	taskGaps       map[[2]string]bool
	testEvidence   map[string][]testLine
	rechecks       recheckOwners
	Sections       []secBlock
	Appendix       []secPart
	OverviewDetail []secPart
	Decision       projectDecision
	Behaviors      projectBehaviors
	// Actions is the opening of the overview: what to act on first.
	Actions actionBlock
	// Summary selects the summary layout (render_summary.go): the appendix
	// is Appendix instead of the full record tables.
	Summary bool
}

// secBlock is one top-level section.
type secBlock struct {
	ID, Title string
	State     string // translated state with its icon; "" for none
	Parts     []secPart
}

// secPart is one piece of a section, rendered in field order: heading,
// paragraphs, the model-interpretation label, counts, table, list, findings.
type secPart struct {
	Sources  []sourceCitation
	Reading  *sectionReading
	Fold     string
	Parts    []secPart
	Heading  string
	Anchor   string
	Paras    []string
	Model    string
	Counts   []countRow
	Table    *secTable
	List     []secItem
	Workflow *workflowReadingView
	Findings []Finding
	// States are the notes beside the validation of Findings, by ID
	// (findingStates).
	States map[string]string
	// Notes are what the stages recorded of the problems among Findings, by
	// ID (problemNotes).
	Notes map[string][]secItem
	// Cards are the short finding cards of the summary layout.
	Cards []secCard
	Tone  string
	// Empty is shown instead of an empty table, list or finding list;
	// ShowEmpty is set when the part has none of them.
	Empty     string
	ShowEmpty bool
}

type secTable struct {
	Head        []string
	Rows        [][]secCell
	TestResults bool
	// NoteBelow puts a cell's note on a line of its own.
	NoteBelow bool
	// Details is parallel to Rows when a table has an individual inspection.
	// Details in every table with the same DetailGroup open one at a time.
	Details     []secTableDetail
	DetailGroup string
	// ObservationIDs, when set, name the observation of each row (HTML row
	// id and data-observation).
	ObservationIDs []string
	// RowIDs, when set, are the HTML row ids of the summary layout's rows
	// (a finding or a detection the overview links to).
	RowIDs []string
}

type secTableDetail struct {
	ID, Label, Text  string
	Sources          []sourceCitation
	Notes            []inspectionNote
	OtherDiagnostics []secTableDetail
}

type inspectionNote struct {
	Label, Text string
	Source      *sourceCitation
}

func (t secTable) DetailColumns() int { return len(t.Head) + 1 }

// A large row sends chunks of its text directly through html/template.
// This definition is shared by both the flat and sectioned layouts.
const htmlTextCells = `{{define "text-cells"}}{{if .Large}}{{range .Large}}<td>{{if .Code}}<code>{{end}}{{range cellText .Text}}{{.}}{{end}}{{if .Code}}</code>{{end}}</td>{{end}}{{else}}{{.Compact}}{{end}}{{end}}`

// Stream large cell text in pieces so html/template can release escaped
// bytes as it goes. Each piece ends between complete UTF-8 characters.
func cellText(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		const block = 16 << 10
		for start := 0; start < len(text); {
			end := min(len(text), start+block)
			for end < len(text) && !utf8.RuneStart(text[end]) {
				end++
			}
			if !yield(text[start:end]) {
				return
			}
			start = end
		}
	}
}

type htmlCells struct {
	Compact template.HTML
	Large   []secCell
}

// Keep only a small block of text nodes in memory, measured before
// escaping and including space for the tags. Larger tables use the row
// writer, which can in turn stream a single oversized cell.
const maxCompactHTML = 32 << 10

// Match html/template's text context, including its encoding of '+'.
// Never use this for attributes, links or raw markup.
func escapeTextNode(s string) string {
	return strings.ReplaceAll(template.HTMLEscapeString(s), "+", "&#43;")
}

// pathTextHTML is used only for text inside code elements. Escape the
// complete text first and insert the same break after every slash.
func pathTextHTML(text string) template.HTML {
	return template.HTML(strings.ReplaceAll(escapeTextNode(text), "/", "/<wbr>"))
}

func cellBytes(row []secCell) int {
	size := len(row) * len("<td><code></code></td>")
	for i := range row {
		size += len(row[i].Text)
		if size > maxCompactHTML {
			break
		}
	}
	return size
}

// All varying content here is text. Links and attributes stay in the template.
func writeCompactCells(b *strings.Builder, row []secCell, noteBelow bool) {
	for i := range row {
		c := &row[i]
		if c.Code {
			b.WriteString("<td><code>")
		} else {
			b.WriteString("<td>")
		}
		b.WriteString(escapeTextNode(c.Text))
		if c.Code {
			b.WriteString("</code>")
		}
		if c.Note != "" {
			if noteBelow {
				b.WriteString("<br>")
			}
			b.WriteString(`<small class="report-test-detail">`)
			b.WriteString(escapeTextNode(c.Note))
			b.WriteString("</small>")
		}
		b.WriteString("</td>")
	}
}

func plainCellsHTML(row []secCell) htmlCells {
	size := cellBytes(row)
	if size > maxCompactHTML {
		return htmlCells{Large: slices.Clone(row)}
	}
	var b strings.Builder
	b.Grow(size)
	writeCompactCells(&b, row, false)
	return htmlCells{Compact: template.HTML(b.String())}
}

type htmlRows struct {
	Compact template.HTML
	Plain   bool
}

// A positive size allows the whole table body to be emitted together.
// Plain is independent: when rows must be emitted one at a time, only
// text and code can use the simple cell writer. Check both in one pass.
func (t *secTable) rowLayout() (size int, plain bool) {
	if t.TestResults {
		return 0, false
	}
	plain = true
	size = len(t.Rows) * len("<tr></tr>\n\n")
	for _, row := range t.Rows {
		size += len(row) * len("<td><code></code></td>")
		for i := range row {
			c := &row[i]
			if c.Anchor != "" || c.URL != "" {
				return 0, false
			}
			size += len(c.Text)
			if c.Note != "" {
				plain = false
				size += len(`<br><small class="report-test-detail"></small>`) + len(c.Note)
			}
			if !plain && size > maxCompactHTML {
				return 0, false
			}
		}
	}
	if size > maxCompactHTML || len(t.Details) != 0 || len(t.ObservationIDs) != 0 || len(t.RowIDs) != 0 {
		return 0, plain
	}
	return size, plain
}

func (t *secTable) writeCompactRows(b *strings.Builder) {
	for _, row := range t.Rows {
		b.WriteString("<tr>")
		writeCompactCells(b, row, t.NoteBelow)
		b.WriteString("</tr>\n\n")
	}
}

func (t *secTable) HTMLRows() htmlRows {
	size, plain := t.rowLayout()
	if size == 0 {
		return htmlRows{Plain: plain}
	}
	var b strings.Builder
	b.Grow(size)
	t.writeCompactRows(&b)
	return htmlRows{Compact: template.HTML(b.String()), Plain: plain}
}

// A link, observation id or source citation needs the full item template.
// In the compact form all varying strings appear only in text context.
func plainItemsSize(items []secItem) int {
	size := len(items) * len("<li></li>")
	for i := range items {
		c := &items[i]
		if c.Link != "" || c.ObservationID != "" || len(c.Sources) > 0 {
			return 0
		}
		size += len(c.Text)
		if c.Label != "" {
			size += len("<strong></strong> ") + len(c.Label)
		}
		for _, text := range c.Codes {
			size += len(" <code></code>") + len(text)
			if size > maxCompactHTML {
				return 0
			}
		}
		if size > maxCompactHTML {
			return 0
		}
	}
	return size
}

func plainItemsHTML(items []secItem) template.HTML {
	size := plainItemsSize(items)
	if size == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(size)
	writePlainItems(&b, items)
	return template.HTML(b.String())
}

func writePlainItems(b *strings.Builder, items []secItem) {
	for i := range items {
		c := &items[i]
		b.WriteString("<li>")
		if c.Label != "" {
			b.WriteString("<strong>")
			b.WriteString(escapeTextNode(c.Label))
			b.WriteString("</strong> ")
		}
		b.WriteString(escapeTextNode(c.Text))
		for _, text := range c.Codes {
			b.WriteString(" <code>")
			b.WriteString(escapeTextNode(text))
			b.WriteString("</code>")
		}
		b.WriteString("</li>")
	}
}

// A small leaf with only text nodes can be sent to the template in one
// piece. Keep every dynamic attribute, nested section and translated guide
// in the regular template. Size the complete part before escaping so its
// table and list never need separate intermediate buffers.
func plainPartSize(p *secPart, guides map[string]bool) int {
	if p.Anchor != "" || p.Model != "" || p.Reading != nil || p.Workflow != nil ||
		len(p.Parts) != 0 || len(p.Cards) != 0 || len(p.Findings) != 0 ||
		len(p.Counts) != 0 || len(p.Sources) != 0 {
		return 0
	}
	size := len("\n\n\n\n")
	if p.Fold != "" {
		size += len("<details class=\"report-reading-records\"><summary></summary></details>") + len(p.Fold)
	}
	if p.Heading != "" {
		size += len("<h3></h3>\n") + len(p.Heading)
	}
	if size > maxCompactHTML {
		return 0
	}
	for _, text := range p.Paras {
		size += len("<p></p>\n") + len(text)
		if size > maxCompactHTML || guides[text] {
			return 0
		}
	}
	if table := p.Table; table != nil && len(table.Rows) != 0 {
		if table.DetailGroup != "" {
			return 0
		}
		n, _ := table.rowLayout()
		if n == 0 {
			return 0
		}
		size += len("<div class=\"scroll\"><table><tr></tr>\n</table></div>\n") + n
		for _, label := range table.Head {
			size += len("<th scope=\"col\"></th>") + len(label)
			if size > maxCompactHTML {
				return 0
			}
		}
	}
	if len(p.List) > 0 {
		n := plainItemsSize(p.List)
		if n == 0 {
			return 0
		}
		size += len("<ul></ul>\n") + n
	}
	if p.ShowEmpty {
		size += len("<p></p>") + len(p.Empty)
	}
	if size > maxCompactHTML {
		return 0
	}
	return size
}

// Preserve the part template's whitespace as well as its text encoding.
func plainPartHTML(p *secPart, guides map[string]bool) template.HTML {
	size := plainPartSize(p, guides)
	if size == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(size)
	text := func(open, value, close string) {
		b.WriteString(open)
		b.WriteString(escapeTextNode(value))
		b.WriteString(close)
	}
	b.WriteByte('\n')
	if p.Fold != "" {
		text("<details class=\"report-reading-records\"><summary>", p.Fold, "</summary>")
	}
	b.WriteByte('\n')
	if p.Heading != "" {
		text("<h3>", p.Heading, "</h3>\n")
	}
	for _, line := range p.Paras {
		text("<p>", line, "</p>\n")
	}
	if table := p.Table; table != nil && len(table.Rows) != 0 {
		b.WriteString("<div class=\"scroll\"><table><tr>")
		for _, label := range table.Head {
			text("<th scope=\"col\">", label, "</th>")
		}
		b.WriteString("</tr>\n")
		table.writeCompactRows(&b)
		b.WriteString("</table></div>\n")
	}
	if len(p.List) > 0 {
		b.WriteString("<ul>")
		writePlainItems(&b, p.List)
		b.WriteString("</ul>\n")
	}
	if p.ShowEmpty {
		text("<p>", p.Empty, "</p>")
	}
	b.WriteString("\n\n")
	if p.Fold != "" {
		b.WriteString("</details>")
	}
	return template.HTML(b.String())
}

func executionCells(e Execution) htmlCells {
	return plainCellsHTML([]secCell{
		code(e.ID), code(e.Status), txt(optInt(e.ExitCode, "없음")), code(e.Cleanup),
		code(strings.Join(e.Argv, " ")), code(e.Cwd),
		code(artRef(e.StdoutArtifactID, e.StdoutTruncated)), code(artRef(e.StderrArtifactID, e.StderrTruncated)),
	})
}

func artifactCells(a Artifact) htmlCells {
	return plainCellsHTML([]secCell{
		code(a.ID), code(optText(a.TaskKey, "-")), code(a.Role), code(a.MediaType), code(a.SHA256),
		txt(strconv.FormatInt(a.SizeBytes, 10)), code(optText(a.Decoder, "-")),
	})
}

// secCard is one finding of the summary layout: its title and a few lines.
type secCard struct {
	ID, Title, State, Severity, Location, ShortLocation, Tone string
	Lines, Context                                            []secItem
	Preview                                                   *sourcePreview
}

// secCell is plain text or a code span; Anchor links to an in-page id.
type secCell struct {
	Text   string
	Code   bool
	Anchor string
	URL    string
	Note   string
	Suffix string
}

// secItem is one list entry: text followed by code spans.
type secItem struct {
	Label         string
	Text          string
	Codes         []string
	Link          string // in-page anchor of the entry's subject
	ObservationID string
	Sources       []sourceCitation
}

func txt(s string) secCell  { return secCell{Text: s} }
func code(s string) secCell { return secCell{Text: s, Code: true} }
func link(s string) secCell { return secCell{Text: s, Code: true, Anchor: s} }
func num(n int) secCell     { return secCell{Text: strconv.Itoa(n)} }

// lab translates prefix.code, falling back to the bare code.
func lab(l Locale, prefix, c string) string {
	if t, ok := l.Labels[prefix+"."+c]; ok {
		return t
	}
	return c
}

// gapNote is the sentence a gap carries beyond its detail code: the two Go
// versions of a toolchain gap (A166), or the two TypeScript versions a
// compiler-version gap keeps in its subject, repository first (A163). Empty
// when the gap has none.
func gapNote(l Locale, g Gap) string {
	if g.Toolchain != nil {
		return tf(l, "gap.toolchain_versions_note", g.Toolchain.Required, g.Toolchain.Node)
	}
	if g.Code != GapCompilerVersionDiffers || g.Detail != nil {
		return ""
	}
	_, versions, ok := strings.Cut(deref(g.Subject), " · TypeScript ")
	repo, used, two := strings.Cut(versions, " · ")
	if !ok || !two {
		return ""
	}
	return tf(l, "gap.compiler_version_differs_note", repo, used)
}

func tf(l Locale, key string, args ...any) string { return fmt.Sprintf(l.Label(key), args...) }

// attentionText is the sentence of an attention item. A template without a
// verb (model_review_not_performed carries a count of 1 that means "present")
// is used as is: Sprintf would append %!(EXTRA int=1) for the unused count.
func attentionText(l Locale, code string, count int) string {
	tmpl := l.Label("attention." + code)
	if !strings.Contains(tmpl, "%") {
		return tmpl
	}
	return fmt.Sprintf(tmpl, count)
}

func optText(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

func optInt(p *int, def string) string {
	if p == nil {
		return def
	}
	return strconv.Itoa(*p)
}

// reasonText is a reason code with its translation when one exists.
func reasonText(l Locale, c string) string {
	t, _ := l.CodeLabel(c)
	return t
}

func stageLine(l Locale, st SectionStage) string {
	s := lab(l, "state", st.State)
	if st.State == StateNotRecorded {
		return tf(l, "state_line_unstaged", s, st.Tasks)
	}
	return tf(l, "state_line", s, st.Tasks, st.Succeeded)
}

func countsOf(l Locale, section string, counts map[string]int, order []string) []countRow {
	var out []countRow
	for _, k := range order {
		if v, ok := counts[k]; ok {
			out = append(out, countRow{Name: section + "." + k, Label: lab(l, "count."+section, k), Value: strconv.Itoa(v)})
		}
	}
	return out
}

// countOrder is the display order of each section's overview counts.
var countOrder = map[string][]string{
	SectionEnvironment:    {"modules", "requirements", "satisfied", "mismatch", "unknown", "dependencies", "dependencies_prepared", "notes"},
	SectionDocuments:      {"documents", "read", "not_read", "modules_without_documents", "contracts", "conflicts", "questions", "instruction_notes"},
	SectionStaticAnalysis: {"tools", "succeeded", "not_succeeded", "observations", "findings", "actionable", "pending"},
	SectionMetrics:        {"tools", "observations", "metrics"},
	SectionSecrets:        {"tools", "detections", "files"},
	SectionCodeReview: {"calls", "files_sent_to_model", "files_not_sent_to_model", "primary_modules", "primary_files", "primary_files_sent_to_model",
		"secondary_files", "secondary_files_not_reached", "diagnostics", "diagnostics_triaged", "diagnostics_not_shipped", "candidates_not_shipped", "hypotheses_not_shipped", "findings", "actionable", "pending", "refuted"},
	SectionGaps:               {"gaps"},
	SectionRepositorySettings: {"excluded_files", "patterns", "rules", "suppressed_observations", "rejected"},
}

// dependencyPart is the dependency table: one row per deps.* task with what
// it prepared, or why not.
func (v secView) dependencyPart(deps []EnvDependency) secPart {
	l := v.L
	t := &secTable{Head: []string{l.Label("col.module"), l.Label("col.manager"), l.Label("col.state"), l.Label("col.prepared"), l.Label("col.reason"), l.Label("col.limitations")}}
	for _, d := range deps {
		module, manager, state, counts := d.TaskKey, "-", lab(l, "task_status", d.TaskStatus), "-"
		if d.Module != nil {
			module = *d.Module
		}
		if d.Manager != nil {
			manager = *d.Manager
			if d.ManagerVersion != nil {
				// go reports "go1.27.4": show "go 1.27.4", not the name twice.
				manager += " " + strings.TrimPrefix(*d.ManagerVersion, *d.Manager)
			}
		}
		if d.State != nil {
			state = lab(l, "dep_state", *d.State)
		}
		if d.Prepared != nil {
			counts = strconv.Itoa(*d.Prepared)
			if d.Declared != nil {
				counts += "/" + strconv.Itoa(*d.Declared)
			}
			if d.Failed != nil && *d.Failed > 0 {
				counts += " " + tf(l, "dep_failed", *d.Failed)
			}
		}
		reason := "-"
		switch {
		case d.Reason != nil:
			reason = reasonText(l, *d.Reason)
		case d.TaskReason != nil:
			reason = reasonText(l, *d.TaskReason)
		case d.Result != DiscoveryAccepted:
			reason = lab(l, "result", d.Result)
		}
		var lims []string
		for _, c := range d.Limitations {
			lims = append(lims, l.Code(c))
		}
		lim := "-"
		if len(lims) > 0 {
			lim = strings.Join(lims, "; ")
		}
		why := txt(reason)
		if v.taskGaps[[2]string{d.TaskKey, optText(d.Reason, optText(d.TaskReason, ""))}] && (d.Reason != nil || d.TaskReason != nil) {
			why = secCell{Text: l.Label("inspection.gap_link"), Anchor: SectionGaps}
		}
		t.Rows = append(t.Rows, []secCell{code(module), code(manager), txt(state), txt(counts), why, txt(lim)})
	}
	return secPart{Heading: l.Label("env.dependencies"), Table: t}
}

func reviewRoleLabel(l Locale, key string) string {
	role, _, _ := strings.Cut(strings.TrimPrefix(key, "review."), ".")
	if text, ok := l.Labels["review_role."+role]; ok {
		return text
	}
	return l.Label("col.role")
}

func modelPart(l Locale, m ModelInterpretation) secPart {
	if m.State == ModelPerformed {
		return secPart{Model: l.Label("model.performed")}
	}
	return secPart{Paras: []string{tf(l, "model.not_performed", reasonText(l, optText(m.Reason, m.State)))}}
}

func listPart(heading string, items []secItem, empty string) secPart {
	return secPart{Heading: heading, List: items, Empty: empty}
}

// sectionFindings follows report order, even if a section lists its IDs
// in another order. Each occurrence in the section needs a separate row.
func (v view) sectionFindings(ids []string) []Finding {
	out := make([]Finding, 0, min(len(v.R.Findings), len(ids)))
	if len(ids) == 0 {
		return out
	}
	counts := make(map[string]int, len(ids))
	for _, id := range ids {
		counts[id]++
	}
	for i := range v.R.Findings {
		id := v.R.Findings[i].ID
		for range counts[id] {
			f := v.R.Findings[i]
			f.Title = v.FindingTitle[id]
			out = append(out, f)
		}
	}
	return out
}

func newSecView(r Report, digest string, l Locale) secView {
	v := secView{view: newView(r, digest, l), testEvidence: testLines(r.Executions)}
	v.rechecks = indexRecheckOwners(r)
	v.taskGaps = map[[2]string]bool{}
	for _, g := range r.Gaps {
		if g.Subject != nil {
			v.taskGaps[[2]string{*g.Subject, optText(g.Detail, "")}] = true
		}
	}
	obs, findings := v.observations, v.findings
	title := func(k string) string { return lab(l, "section", v.labelKey("section.", k)) }
	states := map[string]string{}
	for _, s := range r.Overview.Sections {
		if s.State != nil {
			states[s.Key] = shownSectionState(l, r, s.Key, *s.State)
		}
	}
	staticLanguages := regularStaticLanguages(r)
	staticPlanned, staticAccepted := staticCheckCounts(staticLanguages)

	// Overview.
	ov := secBlock{ID: "overview", Title: title("overview")}
	ov.Parts = append(ov.Parts, secPart{Paras: append([]string{tf(l, "overview_lead", lab(l, "status", r.Status), lab(l, "verdict", r.QualityVerdict))}, pullRequestParas(r, l)...), Counts: v.Counts})
	t := &secTable{Head: []string{l.Label("col.section"), l.Label("col.state"), l.Label("col.counts")}}
	for _, s := range r.Overview.Sections {
		var parts []string
		for _, c := range countFixedToo(l, r, countsOf(l, s.Key, shownSectionCounts(r, s.Key, s.Counts), countOrder[s.Key])) {
			parts = append(parts, c.Label+" "+c.Value)
		}
		st := "-"
		if s.State != nil {
			st = shownSectionState(l, r, s.Key, *s.State)
		}
		name := title(s.Key)
		if s.Key == SectionStaticAnalysis {
			name = l.Label("inspection.all_analyzer_counts")
		}
		t.Rows = append(t.Rows, []secCell{{Text: name, Anchor: s.Key}, txt(st), txt(strings.Join(parts, " · "))})
	}
	ov.Parts = append(ov.Parts, secPart{Heading: l.Label("overview_sections"), Table: t})
	// The further records: what the opening does not already show.
	opening := r.opening()
	var remaining []secItem
	for _, a := range opening.RemainingAttention {
		remaining = append(remaining, secItem{Text: attentionText(l, v.labelKey("attention.", a.Code), a.Count), Link: a.Section})
	}
	for _, id := range opening.RemainingPriorities {
		if f, ok := findings[id]; ok {
			remaining = append(remaining, secItem{Text: v.FindingTitle[id] + " — " + lab(l, "validation", f.Validation) + " · " + lab(l, "severity", f.Severity), Link: id})
		}
	}
	if len(remaining) > 0 {
		ov.Parts = append(ov.Parts, listPart(l.Label("overview.remaining"), remaining, ""))
	}
	v.Sections = append(v.Sections, ov)
	// The repository settings file, right after the overview: what it took
	// out of the run is read before the sections that count without it.
	if b, ok := settingsBlock(r, l); ok {
		v.Sections = append(v.Sections, b)
	}

	// Environment.
	e := r.Environment
	env := secBlock{ID: SectionEnvironment, Title: title(SectionEnvironment), State: states[SectionEnvironment]}
	env.Parts = append(env.Parts, secPart{Paras: []string{stageLine(l, e.Stage), lab(l, "discovery", e.Discovery)}, Counts: countsOf(l, SectionEnvironment, overviewCounts(r, SectionEnvironment), countOrder[SectionEnvironment])})
	if e.Discovery == DiscoveryAccepted {
		mt := &secTable{Head: []string{l.Label("col.module"), l.Label("col.ecosystem"), l.Label("col.path"), l.Label("col.in_scope")}}
		for _, m := range e.Modules {
			modulePath := code(m.Path)
			if m.BuildSystem != "" {
				modulePath.Note = m.BuildSystem
				if m.BuildRoot != m.Path {
					modulePath.Note += " · " + m.BuildRoot
				}
			}
			mt.Rows = append(mt.Rows, []secCell{code(m.ID), code(m.Ecosystem), modulePath, txt(lab(l, "in_scope", strconv.FormatBool(m.InScope)))})
		}
		env.Parts = append(env.Parts, secPart{Heading: l.Label("env.modules"), Table: mt})
		qt := &secTable{Head: []string{l.Label("col.module"), l.Label("col.tool"), l.Label("col.constraint"), l.Label("col.comparison"), l.Label("col.source")}}
		for _, q := range e.Requirements {
			qt.Rows = append(qt.Rows, []secCell{code(q.Module), code(q.Tool), code(optText(q.Constraint, l.Label("constraint_withheld"))), code(q.Comparison), code(q.Path + ":" + strconv.Itoa(q.StartLine))})
		}
		env.Parts = append(env.Parts, secPart{Heading: l.Label("env.requirements"), Table: qt, Empty: l.Label("none")})
		ot := &secTable{Head: []string{l.Label("col.tool"), l.Label("col.status"), l.Label("col.version"), l.Label("col.detail")}}
		for _, o := range e.Observed {
			ot.Rows = append(ot.Rows, []secCell{code(o.Tool), txt(lab(l, "obs", o.Status)), code(optText(o.Version, "-")), code(optText(o.Detail, "-"))})
		}
		env.Parts = append(env.Parts, secPart{Heading: l.Label("env.observed"), Table: ot, Empty: l.Label("none")})
		vt := &secTable{Head: []string{l.Label("col.module"), l.Label("col.tool"), l.Label("col.requirement"), l.Label("col.status"), l.Label("col.reason")}}
		sources := map[string]string{}
		for _, q := range e.Requirements {
			sources[q.ID] = sourceRange(q.Path, q.StartLine, q.EndLine)
		}
		for _, x := range e.Verdicts {
			source := "-"
			if path, ok := sources[optText(x.Requirement, "")]; ok {
				source = path
			}
			reason := "-"
			if x.Reason != nil {
				reason = reasonText(l, *x.Reason)
			}
			vt.Rows = append(vt.Rows, []secCell{code(x.Module), code(x.Tool), code(source), txt(lab(l, "verdict_env", x.Status)), txt(reason)})
		}
		env.Parts = append(env.Parts, secPart{Heading: l.Label("env.verdicts"), Table: vt, Empty: l.Label("none")})
		at := &secTable{Head: []string{l.Label("col.tool"), l.Label("col.analyzers"), l.Label("col.status"), l.Label("col.version"), l.Label("col.detail")}}
		for _, a := range e.AnalyzerTools {
			at.Rows = append(at.Rows, []secCell{code(a.Tool), code(strings.Join(a.Analyzers, ", ")), txt(lab(l, "obs", a.Status)), code(optText(a.Version, "-")), code(optText(a.Detail, "-"))})
		}
		env.Parts = append(env.Parts, secPart{Heading: l.Label("env.analyzer_tools"), Table: at, Empty: l.Label("none")})
		if len(e.Limitations) > 0 {
			var items []secItem
			for _, c := range e.Limitations {
				items = append(items, codeItem(l, c))
			}
			env.Parts = append(env.Parts, listPart(l.Label("env.limitations"), items, ""))
		}
	}
	if len(e.Dependencies) > 0 {
		env.Parts = append(env.Parts, v.dependencyPart(e.Dependencies))
	}
	mp := modelPart(l, e.Model)
	if e.Model.State == ModelPerformed {
		mp.Heading = l.Label("env.notes")
		for _, n := range e.Notes {
			mp.List = append(mp.List, secItem{Text: tf(l, "env.note", n.Module, n.AffectedChecks, n.StillCheckable, n.NeededObservation),
				Sources: v.sourceCitations(n.EvidenceIDs, e.Evidence)})
		}
		mp.Empty = l.Label("none")
	}
	if r.Analysis == nil {
		// The stages read the project of their own run; no model role reads
		// this section's results.
		env.Parts = append(env.Parts, mp)
	}
	v.Sections = append(v.Sections, env)

	// Documents.
	d := r.Documents
	docs := secBlock{ID: SectionDocuments, Title: title(SectionDocuments), State: states[SectionDocuments]}
	lead := []string{stageLine(l, d.Stage), lab(l, "discovery", d.Discovery)}
	if b := d.Budget; b != nil {
		lead = append(lead, tf(l, "docs.budget", b.PerDocumentBytes, b.TotalBytes, b.MaxDocuments, b.ReadBytes))
	}
	docs.Parts = append(docs.Parts, secPart{Paras: lead, Counts: countsOf(l, SectionDocuments, overviewCounts(r, SectionDocuments), countOrder[SectionDocuments])})
	if len(d.DocumentationGaps) > 0 {
		table := &secTable{Head: []string{l.Label("docs.gaps.interface"), l.Label("docs.gaps.default"), l.Label("col.source"), l.Label("docs.gaps.searched")}}
		for _, gap := range d.DocumentationGaps {
			name := gap.Symbol
			if name == "" {
				name = l.Label("docs.gaps." + gap.Kind)
			}
			source := gap.Source.Path + ":" + strconv.Itoa(gap.Source.StartLine)
			if gap.Source.EndLine > gap.Source.StartLine {
				source += "–" + strconv.Itoa(gap.Source.EndLine)
			}
			var searched []string
			for _, file := range gap.Searched {
				loc := file.Path
				if file.LineCount > 0 {
					loc += ":1–" + strconv.Itoa(file.LineCount)
				}
				searched = append(searched, loc)
			}
			table.Rows = append(table.Rows, []secCell{code(name), code(gap.Default), code(source), code(strings.Join(searched, ", "))})
		}
		docs.Parts = append(docs.Parts, secPart{Heading: l.Label("docs.gaps.heading"), Paras: []string{l.Label("docs.gaps.note")}, Table: table})
	}
	if d.Discovery == DiscoveryAccepted {
		it := &secTable{Head: []string{l.Label("col.path"), l.Label("col.class"), l.Label("col.applies_to"), l.Label("col.status"), l.Label("col.reason"), l.Label("col.size"), l.Label("col.lines")}}
		for _, x := range d.Items {
			size := "-"
			if x.SizeBytes != nil {
				size = strconv.FormatInt(*x.SizeBytes, 10)
			}
			reason := "-"
			if x.Reason != nil {
				reason = reasonText(l, *x.Reason)
			}
			it.Rows = append(it.Rows, []secCell{code(x.Path), txt(lab(l, "doc_class", x.Class)), txt(displayDocumentScope(x.AppliesTo)), txt(lab(l, "doc_status", x.Status)), txt(reason), txt(size), txt(optInt(x.LineCount, "-"))})
		}
		docs.Parts = append(docs.Parts, secPart{Heading: l.Label("docs.items"), Table: it, Empty: l.Label("none")})
		dm := &secTable{Head: []string{l.Label("col.module"), l.Label("col.status"), l.Label("col.own"), l.Label("col.inherited")}}
		for _, m := range d.Modules {
			dm.Rows = append(dm.Rows, []secCell{code(m.Module), txt(lab(l, "doc_state", m.State)), code(joinOr(m.Own, "-")), code(joinOr(m.Inherited, "-"))})
		}
		docs.Parts = append(docs.Parts, secPart{Heading: l.Label("docs.modules"), Table: dm, Empty: l.Label("none")})
		if len(d.Overlaps) > 0 {
			ol := &secTable{Head: []string{l.Label("col.path"), l.Label("col.documents"), l.Label("col.assessment")}}
			for _, o := range d.Overlaps {
				assessment := lab(l, "overlap", o.Assessment)
				if d.Model.State == ModelPerformed {
					// The documents role read these guidance sets; its
					// conflicts below are the assessment.
					assessment = l.Label("overlap.read_by_model")
				}
				ol.Rows = append(ol.Rows, []secCell{code(o.Path), code(strings.Join(o.Documents, ", ")), txt(assessment)})
			}
			docs.Parts = append(docs.Parts, secPart{Heading: l.Label("docs.overlaps"), Table: ol})
		}
		if len(d.Limitations) > 0 {
			var items []secItem
			for _, c := range d.Limitations {
				items = append(items, codeItem(l, c))
			}
			docs.Parts = append(docs.Parts, listPart(l.Label("docs.limitations"), items, ""))
		}
	}
	dp := modelPart(l, d.Model)
	if optText(d.Model.Reason, "") == "documents_not_selected" && len(d.Items) > 0 &&
		!slices.ContainsFunc(d.Items, func(item DocItem) bool { return optText(item.Reason, "") != "credential_like_content" }) {
		dp.Paras = []string{tf(l, "model.not_performed", l.Label("inspection.documents_withheld"))}
	}
	if r.Analysis == nil {
		docs.Parts = append(docs.Parts, dp)
	}
	v.Sections = append(v.Sections, docs)

	// Static analysis.
	st := secBlock{ID: SectionStaticAnalysis, Title: title(SectionStaticAnalysis)}
	staticHeadline := l.Label("inspection.no_static_tasks")
	if staticPlanned > 0 {
		staticHeadline = tf(l, "reading.static_results", staticAccepted, staticPlanned)
	}
	staticParas := []string{staticHeadline, l.Label("static.lead")}
	areas := r.Summary.Areas
	if areas != nil {
		staticParas = []string{AreaLine(l, *areas, AreaStatic), staticHeadline, l.Label("static.lead")}
	}
	st.Parts = append(st.Parts, secPart{Paras: staticParas, Parts: []secPart{{
		Fold:   l.Label("inspection.all_analyzer_counts"),
		Counts: countsOf(l, SectionStaticAnalysis, overviewCounts(r, SectionStaticAnalysis), countOrder[SectionStaticAnalysis]),
	}}})
	var diag []string
	for _, lang := range staticLanguages {
		st.Parts = append(st.Parts, v.staticResults(lang, obs))
		st.Parts = append(st.Parts, v.staticInspectionParts(lang, obs)...)
		for _, tool := range lang.Tools {
			diag = append(diag, tool.ObservationIDs...)
		}
	}

	if len(diag) > 0 {
		records := v.observationsPart("", diag, obs, l.Label("static.no_observations"))
		records.Fold = tf(l, "inspection.all_diagnostics", len(diag))
		if areas != nil {
			records.Fold = tf(l, "inspection.raw_diagnostics", len(diag))
		}
		st.Parts = append(st.Parts, records)
	}
	static := v.sectionFindings(StaticFindingIDs(r))
	st.Parts = append(st.Parts, secPart{Heading: l.Label("inspection.all_analyzer_findings"), Findings: static, States: findingStates(l, r, static), Empty: noneText(l, "static.no_findings", StaticCoverage(r))})
	v.Sections = append(v.Sections, st)

	// Metrics.
	m := r.Metrics
	mb := secBlock{ID: SectionMetrics, Title: title(SectionMetrics), State: states[SectionMetrics]}
	metricParas := []string{stageLine(l, m.Stage), l.Label("metrics.lead")}
	metricCounts := countsOf(l, SectionMetrics, overviewCounts(r, SectionMetrics), countOrder[SectionMetrics])
	if areas != nil {
		metricParas = append([]string{tf(l, "metrics.areas", AreaLine(l, *areas, AreaStructure), AreaLine(l, *areas, AreaDuplication))}, metricParas...)
		metricCounts = nil
	}
	mb.Parts = append(mb.Parts, secPart{Paras: metricParas, Counts: metricCounts})
	mb.Parts = append(mb.Parts, v.goDependencyParts(true)...)
	mb.Parts = append(mb.Parts, v.measurementParts(obs, true)...)
	v.Sections = append(v.Sections, mb)

	// Secrets.
	sc := r.Secrets
	sb := secBlock{ID: SectionSecrets, Title: title(SectionSecrets), State: states[SectionSecrets]}
	secretParas := []string{stageLine(l, sc.Stage), l.Label("secrets.lead")}
	if modelInputShown(r) {
		secretParas = append(secretParas, v.modelInputText(sc))
	}
	if n := len(sc.NotScannedFiles); n > 0 {
		secretParas = append(secretParas, tf(l, "secrets.not_scanned_files", n, strings.Join(sc.NotScannedFiles, ", ")))
	}
	secretCountRows := countsOf(l, SectionSecrets, overviewCounts(r, SectionSecrets), countOrder[SectionSecrets])
	if areas != nil {
		secretParas = append([]string{AreaLine(l, *areas, AreaSecrets)}, secretParas...)
		secretCountRows = nil
	}
	sb.Parts = append(sb.Parts, secPart{Paras: secretParas, Counts: secretCountRows})
	sb.Parts = append(sb.Parts, v.tasksPart(l.Label("secrets.tasks"), sc.TaskKeys))
	newDetections := func() *secTable {
		return &secTable{Head: []string{l.Label("col.rule"), l.Label("col.location"), l.Label("col.evidence_state"), l.Label("col.finding")}, ObservationIDs: []string{}}
	}
	dt := newDetections()
	// A graded revision lists the detections of its default list and folds
	// the reference ones by reason (test code, a rule the repository turned
	// off).
	byReason := map[string]*secTable{}
	for _, x := range sc.Detections {
		f := secCell{Text: "-"}
		if x.FindingID != nil {
			f = link(*x.FindingID)
		}
		t := dt
		if ref := obs[x.ObservationID].Reference; areas != nil && ref != "" {
			if byReason[ref] == nil {
				byReason[ref] = newDetections()
			}
			t = byReason[ref]
		}
		t.ObservationIDs = append(t.ObservationIDs, x.ObservationID)
		t.Rows = append(t.Rows, []secCell{code(x.RuleID), code(detectionPlace(l, x)), code(x.EvidenceState), f})
	}
	for _, x := range sc.WithheldDetections {
		dt.ObservationIDs = append(dt.ObservationIDs, "")
		dt.Rows = append(dt.Rows, []secCell{code(x.RuleID), code(withheldPlace(x)), txt(l.Label("secrets.withheld_file")), {Text: "-"}})
	}
	detections := secPart{Heading: l.Label("secrets.detections"), Table: dt, Empty: secretsNoneText(l, r)}
	for _, code := range ReferenceReasons {
		if t := byReason[code]; t != nil {
			detections.Parts = append(detections.Parts, secPart{Fold: tf(l, "keyfacts.reference_reason", lab(l, "reference", code), len(t.Rows)), Table: t})
		}
	}
	sb.Parts = append(sb.Parts, detections)
	v.Sections = append(v.Sections, sb)

	// Code review.
	c := r.CodeReview
	cb := secBlock{ID: SectionCodeReview, Title: title(SectionCodeReview), State: states[SectionCodeReview]}
	lead = []string{stageLine(l, c.Stage)}
	if r.Analysis != nil {
		// The problems the stages found, each with its evidence. What the
		// stages did is the analysis's to say.
		lead = nil
	} else if c.Sessions != nil {
		// The review that read the repository has no role tasks: its path,
		// reviews and counts are its own parts below.
		lead = nil
	} else if len(c.Roles) == 0 {
		lead = append(lead, l.Label("review.pack.none"))
	} else {
		calls := c.Calls
		if graded(r) {
			// The calls sent: a record of a call never sent is not a call.
			calls = sentReviewCalls(r)
		}
		lead = append(lead, tf(l, "review.pack", optText(c.PackID, "-")+"@"+optText(c.PackVersion, "-")), tf(l, "review.calls", calls, c.AcceptedCalls))
		if c.RecoveredCalls > 0 {
			lead = append(lead, tf(l, "review.recovered_calls", c.RecoveredCalls))
		}
		// No request was sent: no request size to state.
		switch {
		case graded(r) && calls == 0:
		case c.RequestBytes != nil:
			lead = append(lead, tf(l, "review.request_bytes", *c.RequestBytes))
		default:
			lead = append(lead, l.Label("review.request_bytes_unknown"))
		}
		lead = append(lead, tf(l, "review.exposed", optInt(c.ExposedFiles, l.Label("unknown")), c.InventoryFiles))
	}
	cb.Parts = append(cb.Parts, secPart{Paras: lead, Counts: countFixedToo(l, r, countsOf(l, SectionCodeReview, overviewCounts(r, SectionCodeReview), countOrder[SectionCodeReview]))})
	if len(c.Roles) > 0 {
		rt := &secTable{Head: []string{l.Label("col.role"), l.Label("col.task_status"), l.Label("col.result"), l.Label("col.reason")}}
		for _, x := range c.Roles {
			reason := optText(x.Reason, "-")
			detail := code(reason)
			if x.Reason != nil {
				detail = txt(reasonText(l, reason))
			}
			rt.Rows = append(rt.Rows, []secCell{txt(reviewRoleLabel(l, x.Key)), txt(lab(l, "task_status", optText(x.TaskStatus, "-"))), txt(lab(l, "result", x.Result)), detail})
		}
		cb.Parts = append(cb.Parts, secPart{Heading: l.Label("review.roles"), Table: rt})
	}
	if c.Ledger != nil {
		cb.Parts = append(cb.Parts, secPart{Fold: ledgerSummary(l, *c.Ledger), Parts: ledgerParts(l, *c.Ledger, graded(r) && sentReviewCalls(r) == 0)})
	}
	if c.Sessions != nil {
		cb.Parts = append(cb.Parts, directParts(l, *c)...)
	}
	if c.Exploration != nil {
		cb.Parts = append(cb.Parts, explorationParts(l, *c.Exploration)...)
	}
	if c.LeadFollowups != nil {
		cb.Parts = append(cb.Parts, leadFollowupParts(l, *c.LeadFollowups)...)
	}
	if c.ReviewOptions != nil {
		cb.Parts = append(cb.Parts, reviewOptionParts(l, *c.ReviewOptions)...)
	}
	if areas != nil {
		if !AIReviewRan(r) {
			// An AI review that did not run is one line, not a record of
			// empty tables.
			cb.Parts = []secPart{{Paras: []string{aiNotRunText(l, r)}}}
			if c.Sessions != nil && r.Coverage.AIReview.Status != AIReviewNotRequested {
				// The reviews that ended without a result still show
				// how each ended; a review not requested has none to show.
				cb.Parts = append(cb.Parts, directParts(l, *c)...)
			}
		} else {
			cb.Parts[0].Paras = append([]string{AreaLine(l, *areas, AreaCodeReview)}, cb.Parts[0].Paras...)
		}
	}
	if r.Analysis != nil {
		cb.Parts, cb.State = nil, ""
	}
	reviewed := v.sectionFindings(c.FindingIDs)
	found := secPart{Heading: l.Label("review.findings"), Findings: reviewed, States: findingStates(l, r, reviewed), Notes: problemNotesOf(l, r, reviewed), Empty: aiNoneText(l, "review.no_findings", r.Coverage.AIReview.Status)}
	if c.MergedFindings > 0 {
		found.Paras = []string{tf(l, "review.merged_count", c.MergedFindings)}
	}
	if r.Analysis != nil {
		found.Empty = l.Label("analysis.no_problems")
	}
	if areas == nil || AIReviewRan(r) || r.Analysis != nil {
		cb.Parts = append(cb.Parts, found)
	}
	if len(c.Limits) > 0 && (areas == nil || AIReviewRan(r)) {
		lp := secPart{Heading: l.Label("review.limits"), Model: l.Label("model.performed_observations")}
		for _, x := range c.Limits {
			lp.List = append(lp.List, secItem{Text: x.Statement, Link: SectionStaticAnalysis})
		}
		cb.Parts = append(cb.Parts, lp)
	}
	v.Sections = append(v.Sections, cb)

	// Gaps.
	gb := secBlock{ID: SectionGaps, Title: title(SectionGaps)}
	gapTable := func(gaps []Gap) *secTable {
		gt := &secTable{Head: []string{l.Label("col.section"), l.Label("col.gap"), l.Label("col.subject"), l.Label("col.detail")}}
		for _, g := range gaps {
			detail := "-"
			if note := gapNote(l, g); note != "" {
				detail = note
			} else if g.Detail != nil {
				detail = reasonText(l, *g.Detail)
			}
			gt.Rows = append(gt.Rows, []secCell{txt(title(g.Section)), txt(lab(l, "gap", g.Code)), code(optText(g.Subject, "-")), txt(detail)})
		}
		return gt
	}
	if areas == nil {
		gb.Parts = append(gb.Parts, secPart{Paras: []string{l.Label("gaps.lead")}, Table: gapTable(r.Gaps), Empty: l.Label("gaps.none")})
	} else {
		// The one gap count; the gaps that only say the AI review did not
		// run fold under the line that says so.
		counted, aiOnly := CountedGaps(r)
		gp := secPart{Paras: []string{tf(l, "reading.gaps_count", groupedCount(areas.Gaps)), l.Label("gaps.lead")}, Table: gapTable(counted), Empty: l.Label("gaps.none")}
		if len(aiOnly) > 0 {
			gp.Parts = []secPart{{Fold: tf(l, "gaps.ai_only", len(aiOnly)), Table: gapTable(aiOnly)}}
		}
		gb.Parts = append(gb.Parts, gp)
	}
	v.Sections = append(v.Sections, gb)
	v.Sections = append(v.analysisSections(), v.Sections...)
	for i := range v.Sections {
		for j := range v.Sections[i].Parts {
			x := &v.Sections[i].Parts[j]
			x.ShowEmpty = x.Empty != "" && (x.Table == nil || len(x.Table.Rows) == 0) && len(x.List) == 0 && len(x.Findings) == 0
		}
	}
	return v
}

// explorationParts render the run's read-only exploration: the run's counts,
// the exploring roles, then the refused tool calls by code.
func explorationParts(l Locale, x Exploration) []secPart {
	r := x.Run
	out := []secPart{{Heading: l.Label("explore.heading"), Paras: []string{l.Label("explore.lead"),
		tf(l, "explore.run", r.Calls, r.ToolCalls, r.ReadsRequested, r.ReadsServed, r.ReadsRefused, r.Searches),
		tf(l, "explore.lines", r.LinesRead, r.FilesRead)}}}
	if len(x.Roles) > 0 {
		t := &secTable{Head: []string{l.Label("col.role"), l.Label("explore.col.calls"), l.Label("explore.col.tool_calls"), l.Label("explore.col.reads"),
			l.Label("explore.col.served"), l.Label("explore.col.refused"), l.Label("explore.col.searches"), l.Label("explore.col.lines")}}
		for _, c := range x.Roles {
			t.Rows = append(t.Rows, []secCell{txt(reviewRoleLabel(l, "review."+c.Role)), num(c.Calls), num(c.ToolCalls), num(c.ReadsRequested),
				num(c.ReadsServed), num(c.ReadsRefused), num(c.Searches), num(c.LinesRead)})
		}
		out = append(out, secPart{Heading: l.Label("explore.roles"), Table: t})
	}
	if len(x.Refusals) > 0 {
		t := &secTable{Head: []string{l.Label("col.reason"), l.Label("col.count")}}
		for _, k := range leadReasonsSorted(x.Refusals) {
			t.Rows = append(t.Rows, []secCell{txt(lab(l, "explore.refusal", k)), num(x.Refusals[k])})
		}
		out = append(out, secPart{Heading: l.Label("explore.refusals"), Table: t})
	}
	return out
}

// leadFollowupParts render the run's leads and follow-up tasks: the counts,
// then the unresolved leads and the follow-ups that made no call by reason,
// then what the accepted follow-ups did with the candidates.
func leadFollowupParts(l Locale, x LeadFollowups) []secPart {
	head := secPart{Heading: l.Label("leads.heading"), Paras: []string{l.Label("leads.lead"), tf(l, "leads.asked", x.LeadsAsked, x.LeadsResolved),
		tf(l, "leads.tasks", x.TasksPlanned, x.TasksRun, x.TasksAccepted, x.Calls), tf(l, "leads.new", x.NewExcerpts, x.NewLines)}}
	out := []secPart{head}
	counts := func(heading string, m map[string]int, text func(string) string) {
		if len(m) == 0 {
			return
		}
		t := &secTable{Head: []string{l.Label("col.reason"), l.Label("col.count")}}
		for _, k := range leadReasonsSorted(m) {
			t.Rows = append(t.Rows, []secCell{txt(text(k)), num(m[k])})
		}
		out = append(out, secPart{Heading: l.Label(heading), Table: t})
	}
	reason := func(k string) string { return reasonText(l, k) }
	counts("leads.unresolved", x.LeadsUnresolved, reason)
	counts("leads.not_run", x.TasksNotRun, reason)
	counts("leads.dispositions", x.Dispositions, func(k string) string { return lab(l, "leads.disposition", k) })
	if x.LeadsAsked == 0 {
		return []secPart{{Fold: tf(l, "leads.empty_summary", x.LeadsAsked), Parts: out}}
	}
	return out
}

func ledgerSummary(l Locale, x ReviewLedger) string {
	if x.Files == nil {
		return l.Label("ledger.heading")
	}
	reviewed := 0
	for _, m := range x.Modules {
		if m.FilesAccepted != nil && *m.FilesAccepted > 0 {
			reviewed++
		}
	}
	return tf(l, "ledger.module_summary", len(x.Modules), reviewed)
}

// ledgerParts render the code review ledger: its header, one row per module
// and the slice tasks with the modules they hold.
//
// noneSent is a graded revision whose run sent no model call: the ledger
// then counts no call and states no request size (its records hold the
// sizes of requests that were never sent).
func ledgerParts(l Locale, x ReviewLedger, noneSent bool) []secPart {
	unknown := l.Label("unknown")
	scope := lab(l, "task_status", optText(x.Scope.TaskStatus, "-"))
	if x.Scope.Reason != nil {
		scope += " — " + reasonText(l, *x.Scope.Reason)
	}
	calls := tf(l, "ledger.calls", optInt(x.CallsUsed, unknown), optInt(x.MaxCalls, unknown))
	paras := []string{l.Label("ledger.lead"), l.Label("ledger.status." + x.Status), tf(l, "ledger.scope", scope), calls,
		tf(l, "ledger.bytes", optInt(x.RequestBytesSent, unknown), optInt(x.MaxRequestBytes, unknown))}
	if noneSent {
		paras = append(paras[:3], tf(l, "ledger.calls", "0", optInt(x.MaxCalls, unknown)))
	}
	head := secPart{Heading: l.Label("ledger.heading"), Paras: paras}
	if x.ExtendedCoverage {
		head.Paras = append(head.Paras, l.Label("ledger.extended"))
	}
	mt := &secTable{Head: []string{l.Label("col.module"), l.Label("col.discovered"), l.Label("col.eligible"), l.Label("col.sent"), l.Label("col.bytes_sent"),
		l.Label("col.truncated"), l.Label("col.withheld"), l.Label("col.unreadable"), l.Label("col.budget_exhausted"), l.Label("col.not_planned"),
		l.Label("col.not_sent"), l.Label("col.completed")}}
	// Builder 8 classes each module and counts its secondary files: the
	// class and the secondary files left out within the ceiling get a column
	// so that each row adds up to the eligible files.
	classes := ledgerClasses(&x)
	if classes {
		mt.Head = slices.Insert(mt.Head, 1, l.Label("col.module_class"))
		mt.Head = slices.Insert(mt.Head, 11, l.Label("col.secondary_not_reached"))
	}
	acceptedColumn := 4
	if classes {
		acceptedColumn++
	}
	if x.Files != nil {
		modules, eligible, requested, accepted := 0, 0, 0, 0
		for _, m := range x.Modules {
			eligible += m.FilesEligible
			requested += m.FilesSentToModel
			if m.FilesAccepted != nil && *m.FilesAccepted > 0 {
				modules++
				accepted += *m.FilesAccepted
			}
		}
		head.Paras[0] = tf(l, "ledger.line_coverage", len(x.Modules), modules, eligible, requested, accepted)
		head.Paras[1] = l.Label("ledger.line_status." + x.Status)
		mt.Head[len(mt.Head)-1] = l.Label("col.candidate_followup")
		mt.Head = slices.Insert(mt.Head, acceptedColumn, l.Label("col.investigation_accepted"))
	}
	var order []string
	slicesOf := map[string]LedgerSlice{}
	modulesOf := map[string][]string{}
	for _, m := range x.Modules {
		row := []secCell{code(m.ModuleID), txt(lab(l, "discovered", strconv.FormatBool(m.Discovered))), num(m.FilesEligible), num(m.FilesSentToModel), num(m.BytesSent), num(m.FilesTruncated),
			num(m.FilesWithheld), num(m.FilesUnreadable), num(m.FilesBudgetExhausted), num(m.FilesNotPlanned), num(m.FilesNotSent), num(m.FilesWithCompletedReview)}
		if classes {
			row = slices.Insert(row, 1, txt(lab(l, "class", m.Class)))
			row = slices.Insert(row, 11, num(m.FilesSecondaryNotReached))
		}
		if x.Files != nil {
			row = slices.Insert(row, acceptedColumn, txt(optInt(m.FilesAccepted, unknown)))
		}
		mt.Rows = append(mt.Rows, row)
		for _, s := range m.Slices {
			if _, ok := slicesOf[s.TaskKey]; !ok {
				order = append(order, s.TaskKey)
				slicesOf[s.TaskKey] = s
			}
			modulesOf[s.TaskKey] = append(modulesOf[s.TaskKey], m.ModuleID)
		}
	}
	sort.Strings(order)
	st := &secTable{Head: []string{l.Label("col.task"), l.Label("col.status"), l.Label("col.reason"), l.Label("col.modules")}}
	for _, k := range order {
		s := slicesOf[k]
		reason := "-"
		if s.Reason != nil {
			reason = reasonText(l, *s.Reason)
		}
		st.Rows = append(st.Rows, []secCell{code(k), txt(lab(l, "task_status", s.Status)), txt(reason), code(strings.Join(modulesOf[k], ", "))})
	}
	heading := l.Label("ledger.slices")
	if len(x.Files) > 0 {
		heading = l.Label("ledger.tasks_and_lines")
	}
	parts := []secPart{head, {Heading: l.Label("ledger.modules"), Table: mt, Empty: l.Label("ledger.none")}, {Heading: heading, Table: st, Empty: l.Label("ledger.none")}}
	if len(x.Files) > 0 {
		parts = append(parts, ledgerFilePart(l, x.Files))
	}
	return parts
}

func ledgerFilePart(l Locale, files []LedgerFile) secPart {
	table := &secTable{Head: []string{l.Label("col.path"), l.Label("col.status"), l.Label("ledger.lines.total"),
		l.Label("ledger.lines.requested"), l.Label("ledger.lines.accepted"), l.Label("ledger.lines.remaining")}}
	for _, f := range files {
		total := "-"
		if f.TotalLines > 0 {
			total = strconv.Itoa(f.TotalLines)
		}
		info := "-"
		if f.Reason != "" {
			info = l.Label("ledger.line_reason." + f.Reason)
		} else if len(f.Remaining) > 0 {
			ranges := make([]string, 0, len(f.Remaining))
			for _, r := range f.Remaining {
				span := strconv.Itoa(r.StartLine)
				if r.EndLine != r.StartLine {
					span += "–" + strconv.Itoa(r.EndLine)
				}
				ranges = append(ranges, span+" "+l.Label("ledger.line_reason."+r.Reason))
			}
			info = strings.Join(ranges, " · ")
		}
		table.Rows = append(table.Rows, []secCell{code(f.Path), txt(l.Label("ledger.line_reason." + f.Investigation)),
			txt(total), num(f.SentLines), num(f.ReviewedLines), txt(info)})
	}
	return secPart{Fold: tf(l, "ledger.files", len(files)), Table: table}
}

func detectionPlace(l Locale, x SecretDetection) string {
	if x.Path == nil {
		return l.Label("none")
	}
	if x.StartLine == 0 {
		return *x.Path
	}
	return *x.Path + ":" + strconv.Itoa(x.StartLine) + "-" + strconv.Itoa(x.EndLine)
}

// withheldPlace is the path and lines of a report in a withheld file.
func withheldPlace(x WithheldSecretDetection) string {
	return x.Path + ":" + strconv.Itoa(x.StartLine) + "-" + strconv.Itoa(x.EndLine)
}

// codeItem is a translated code with the code itself; an untranslated code
// is shown once.
func codeItem(l Locale, c string) secItem {
	if t := l.Code(c); t != c {
		return secItem{Text: t}
	}
	return secItem{Text: l.Label("reading.unknown_reason")}
}

func joinOr(list []string, def string) string {
	if len(list) == 0 {
		return def
	}
	return strings.Join(list, ", ")
}

// overviewCounts are the stored overview counts of one section.
func overviewCounts(r Report, key string) map[string]int {
	for _, s := range r.Overview.Sections {
		if s.Key == key {
			return shownSectionCounts(r, key, s.Counts)
		}
	}
	return nil
}

// modelInputText is the secrets section's sentence on how model inputs were
// screened. Inputs left unscreened because a secrets task ran but its result
// is unusable name that task with its state and reason; review then still
// ran on the read filters alone. Every other state keeps its fixed sentence.
func (v secView) modelInputText(sc *SecretsSection) string {
	l := v.L
	if sc.ModelInput == ScreenNotScreened {
		for _, k := range sc.TaskKeys {
			for _, x := range v.R.Tasks {
				if x.Key != k || x.Status == string(domain.TaskSucceeded) || x.Status == string(domain.TaskUnsupported) {
					continue
				}
				reason := "-"
				if x.Reason != nil {
					reason = reasonText(l, *x.Reason)
				}
				return tf(l, "secrets.model_input.not_screened_unusable", x.Key, lab(l, "task_status", x.Status), reason)
			}
		}
	}
	return lab(l, "secrets.model_input", sc.ModelInput)
}

// tasksPart lists the tasks of a section with their state and reason.
func (v secView) tasksPart(heading string, keys []string) secPart {
	l := v.L
	t := &secTable{Head: []string{l.Label("col.task"), l.Label("col.status"), l.Label("col.reason")}}
	for _, k := range keys {
		for _, x := range v.R.Tasks {
			if x.Key == k {
				reason := "-"
				if x.Reason != nil {
					reason = reasonText(l, *x.Reason)
				}
				t.Rows = append(t.Rows, []secCell{code(x.Key), txt(lab(l, "task_status", x.Status)), txt(reason)})
			}
		}
	}
	return secPart{Heading: heading, Table: t, Empty: l.Label("gap.not_planned")}
}

// observationsPart is the observation table of the given IDs.
func (v secView) observationsPart(heading string, ids []string, obs map[string]Observation, empty string) secPart {
	l := v.L
	t := &secTable{Head: []string{"id", l.Label("col.task"), l.Label("col.rule"), l.Label("col.location"), l.Label("col.evidence_state"), l.Label("col.message")}}
	for _, id := range ids {
		o := obs[id]
		loc := l.Label("none")
		if o.Location != nil {
			loc = sourceRange(o.Location.Path, o.Location.StartLine, o.Location.EndLine)
		}
		t.Rows = append(t.Rows, []secCell{{Text: o.ID, Code: true, Anchor: ""}, code(o.TaskKey), code(o.RuleID), code(loc), code(o.EvidenceState), txt(v.Message[o.ID])})
	}
	t.ObservationIDs = ids
	return secPart{Heading: heading, Table: t, Empty: empty}
}

// --- Markdown ----------------------------------------------------------------

func renderMarkdownSections(p func(...string), v secView) {
	r, digest, l := v.R, v.Digest, v.L

	mdHeader(p, r, v.view, l)
	mdAreaLine(p, v.KeyFacts())
	mdPart(p, v.ReadingGuide(), l)
	mdCoverageLine(p, v.Actions)
	for _, s := range v.Sections {
		mdSectionAnchor(p, s.ID)
		p("## ", mdText(s.Title))
		p()
		if s.ID == "overview" {
			mdActionBlock(p, v.Actions, l)
			mdReadingOverview(p, v)
			mdPart(p, secPart{Fold: l.Label("opening.coverage_details"), Parts: s.Parts}, l)
			continue
		}
		for _, part := range s.Parts {
			mdComparisonAnchor(p, v.Decision, v.Behaviors, part.Anchor)
			mdPart(p, part, l)
		}
	}
	p("## ", mdText(l.Label("section.appendix")))
	p()
	p(mdText(l.Label("appendix.lead")))
	p()
	if r.Analysis == nil {
		mdAIReview(p, r, l, "### ")
	}
	mdCoverage(p, r, v.view, l, "### ")
	mdTasks(p, r, l, "### ")
	mdAppendix(p, r, v.view, l, "### ")
	mdTechnical(p, r, v.view, l)
	p("digest sha256: ", mdCode(digest))
}

func mdCell(c secCell) string {
	text := mdText(c.Text)
	if c.Code {
		text = mdCode(c.Text + c.Suffix)
	}
	if c.Anchor == SectionGaps || strings.HasPrefix(c.Anchor, problemAnchor) || strings.HasPrefix(c.Anchor, resultAnchor) {
		text = "[" + text + "](#" + c.Anchor + ")"
	} else if c.URL != "" {
		text = "[" + text + "](<" + c.URL + ">)"
	}
	if c.Note != "" {
		text += " · " + mdText(c.Note)
	}
	return text
}

func mdInspectionDetail(p func(...string), d secTableDetail) {
	mdReadingAnchor(p, d.ID)
	p("<details>")
	p("<summary>", mdText(d.Label), "</summary>")
	p()
	mdCitations(p, d.Sources)
	for _, note := range d.Notes {
		p("**", mdText(note.Label), "** ", mdText(note.Text))
		p()
		if note.Source != nil {
			mdCitations(p, []sourceCitation{*note.Source})
		}
	}
	if d.Text != "" {
		p(mdText(d.Text))
		p()
	}
	for _, diagnostic := range d.OtherDiagnostics {
		mdInspectionDetail(p, diagnostic)
	}
	p("</details>")
	p()
}

func mdPart(p func(...string), part secPart, l Locale) {
	if part.Fold != "" {
		p("<details>")
		p("<summary>", mdText(part.Fold), "</summary>")
		p()
		defer func() {
			p("</details>")
			p()
		}()
	}
	if strings.HasPrefix(part.Anchor, resultAnchor) {
		mdReadingAnchor(p, part.Anchor)
	}
	if part.Heading != "" {
		p("### ", mdText(part.Heading))
		p()
	}
	if part.Reading != nil {
		mdReading(p, part.Reading, l)
	}
	for _, x := range part.Paras {
		p(mdText(x))
		p()
	}
	if part.Model != "" {
		p("> ", mdText(part.Model))
		p()
	}
	if len(part.Counts) > 0 {
		p("| ", mdText(l.Label("col.item")), " | ", mdText(l.Label("col.count")), " |")
		p("|---|---|")
		for _, c := range part.Counts {
			p("| ", mdText(c.Label), " | ", c.Value, " |")
		}
		p()
	}
	if t := part.Table; t != nil && len(t.Rows) > 0 {
		for _, id := range t.RowIDs {
			// A row without an anchor (a report in a withheld file) has none.
			if id != "" {
				mdReadingAnchor(p, id)
			}
		}
		var head, sep []string
		for _, h := range t.Head {
			head, sep = append(head, mdText(h)), append(sep, "---")
		}
		if len(t.Details) > 0 {
			head, sep = append(head, mdText(l.Label("inspection.detail_column"))), append(sep, "---")
		}
		p("| ", strings.Join(head, " | "), " |")
		p("|", strings.Join(sep, "|"), "|")
		for n, row := range t.Rows {
			cells := make([]string, len(row))
			for i, c := range row {
				cells[i] = mdCell(c)
			}
			if len(t.Details) > 0 {
				cells = append(cells, "["+mdText(l.Label("inspection.open_detail"))+"](#"+t.Details[n].ID+")")
			}
			p("| ", strings.Join(cells, " | "), " |")
		}
		p()
		for _, d := range t.Details {
			mdInspectionDetail(p, d)
		}
	}
	if len(part.List) > 0 {
		for _, it := range part.List {
			mdItem(p, it)
			if it.Link != "" {
				p("  [", mdText(l.Label("reading.view")), "](#", it.Link, ")")
			}
		}
		p()
	}
	mdWorkflowCitations(p, part.Workflow)
	for _, f := range part.Findings {
		mdFinding(p, l, f, part.States[f.ID], part.Notes[f.ID], "#### ", true)
	}
	mdCitations(p, part.Sources)
	mdCards(p, part.Cards)
	if part.ShowEmpty {
		p(mdText(part.Empty))
		p()
	}
	for _, child := range part.Parts {
		mdPart(p, child, l)
	}
}

func mdItem(p func(...string), it secItem) {
	line := "-"
	if it.Label != "" {
		line += " **" + mdText(it.Label) + "**"
	}
	if it.Text != "" {
		line += " " + mdText(it.Text)
	}
	for _, c := range it.Codes {
		line += " " + mdCode(c)
	}
	var sources []sourceCitation
	for _, source := range it.Sources {
		if source.Jump != "" {
			line += " [" + mdCode(source.Location) + "](#" + source.Jump + ")"
			if source.URL != "" {
				line += " [" + mdText(source.LinkLabel) + "](<" + source.URL + ">)"
			}
		} else if source.URL != "" && source.Text == "" {
			line += " [" + mdCode(source.Location) + "](<" + source.URL + ">)"
		} else {
			sources = append(sources, source)
		}
	}
	p(line)
	if len(sources) > 0 {
		p()
		mdCitations(func(s ...string) {
			for _, line := range strings.Split(strings.Join(s, ""), "\n") {
				if line == "" {
					p()
				} else {
					p("  ", line)
				}
			}
		}, sources)
	}
}

// --- HTML --------------------------------------------------------------------

var htmlSectionsTemplate = template.Must(template.New("sections").Funcs(htmlFuncs).Parse(htmlTextCells + `<!DOCTYPE html>
<html lang="ko">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="` + savedHTMLContentSecurityPolicy + `">
<meta name="referrer" content="no-referrer">
<title>{{with .R.Project}}{{.Name}} · {{end}}{{.L.Label "title"}}</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>` + sectionedExportCSS + `</style>
</head>
<body class="review-theme report-export">
<header class="export-brand-bar"><div class="export-brand-inner report-brand">
<span class="report-mark">{{reportIcon "eye"}}</span>
<strong>CODEYE</strong><span class="report-brand-label">{{.L.Label "report.document"}}</span>
</div></header>
<div class="report-layout export-page">
<nav class="report-rail" aria-label="{{.L.Label "report.navigation"}}">
<div class="export-desktop-nav"><p class="report-rail-label">{{.L.Label "report.navigation"}}</p>{{template "report_navigation" .}}</div>
<details class="export-mobile-nav">
<summary>{{reportIcon "menu-2"}} {{.L.Label "report.navigation"}} <span class="export-mobile-current"></span> {{reportIcon "chevron-down"}}</summary>
{{template "report_navigation" .}}
</details>
</nav>
<main class="report-main">
<header class="report-hero">
{{if and .R.Project .R.Project.Name}}<h1 class="report-name">{{.R.Project.Name}}</h1>{{else}}<h1 class="report-name">{{.L.Label "title"}}</h1>{{end}}
{{if .Behaviors.Description}}<details class="report-purpose"><summary>{{.L.Label "behavior.project_intro"}}</summary><p>{{.Behaviors.Description}} {{with .Behaviors.Source}}
{{if .URL}}<a href="{{.URL}}" target="_blank" rel="noopener noreferrer"><code>{{.Location}}</code></a>{{else}}<code>{{.Location}}</code>{{end}}{{end}}</p></details>{{end}}
{{with .HeaderSource}}<p class="export-target"><strong>{{$.L.Label "report.target"}}</strong><code title="{{.}}">{{pathText .}}</code></p>{{end}}
<div class="report-verdict" data-status="{{.R.Status}}">
<span class="badge">{{if .HasStatusBanner}}{{reportIcon "clock"}}{{else}}{{reportIcon "circle-check"}}{{end}} {{.ReportStatus}}</span>
</div>
{{$timing := .HeaderTiming}}{{if or $timing.Times .R.Inputs.CommitSHA .R.Inputs.SourceCredential}}<dl class="export-hero-meta">
{{range $timing.Times}}<div>{{reportIcon "clock"}}<dt>{{.Label}}</dt><dd><time datetime="{{.Original}}">{{.Display}}</time></dd></div>{{end}}
{{with $timing.Duration}}<div><dt>{{$.L.Label "identity.duration"}}</dt><dd>{{.}}</dd></div>{{end}}
{{with .R.Inputs.CommitSHA}}<div>{{reportIcon "git-commit"}}<dt>{{$.L.Label "identity.commit"}}</dt><dd><code title="{{.}}">{{short .}}</code></dd></div>{{end}}{{with .SourceCredentialText}}
<div><dt>{{$.L.Label "identity.credential"}}</dt><dd>{{.}}</dd></div>{{end}}
</dl>{{end}}
{{if .HasStatusBanner}}<p class="report-hero-note" role="status">{{.Banner}}</p>{{end}}
{{if not .R.Export.IncludeCode}}<p class="report-hero-note">{{.L.Label "opening.code_free"}}</p>{{end}}
{{template "key_facts" .}}
</header>
{{template "reading_guide" .}}
{{$l := .L}}{{$guides := .GuideLabels}}{{range .Sections}}<section id="{{.ID}}" data-section="{{.ID}}" class="export-section">
<h2>{{.Title}}</h2>
{{if eq .ID "overview"}}
{{if $.Summary}}{{range .Parts}}{{template "part" (pair $l $guides .)}}{{end}}{{end}}
{{template "action_coverage" $}}
<div class="report-overview-cols">
{{template "action_block" $}}
{{template "finding_index" $}}
<div class="report-overview-side">
{{template "reading_overview" $}}
{{if $.ReadsTests}}<div id="test-results" class="report-test-results" data-test-status="{{$.R.Coverage.TestStatus}}">{{template "part" (pair $l $guides $.TestRunPart)}}</div>{{end}}
{{if not $.R.Analysis}}<details class="card report-disclosure">
<summary>{{reportIcon "chevron-down"}} {{$l.Label "reading.context_details"}}</summary>
{{template "decision" $}}
{{if $.Behaviors.Rows}}{{template "behaviors" $}}{{end}}
</details>
{{end}}<details class="card report-disclosure">
<summary>{{reportIcon "chevron-down"}} {{$l.Label "opening.coverage_details"}}</summary>
{{if $.Summary}}{{range $.OverviewDetail}}{{template "part" (pair $l $guides .)}}{{end}}{{else}}{{range .Parts}}{{template "part" (pair $l $guides .)}}{{end}}{{end}}
</details>
</div>
</div>
{{else}}{{range .Parts}}{{template "part" (pair $l $guides .)}}{{end}}{{end}}</section>
{{end}}<section id="appendix" class="export-section">
<h2>{{.L.Label "section.appendix"}}</h2>
{{if .Summary}}<details class="card report-disclosure"><summary>{{reportIcon "chevron-down"}} {{.L.Label "opening.run_details"}}</summary>
{{range .Appendix}}{{template "part" (pair $l $guides .)}}{{end}}</details>
{{else}}<details class="export-guide"><summary>{{tf .L "export.section_guide" 1}}</summary><p>{{.L.Label "appendix.lead"}}</p></details>
{{if not .R.Analysis}}<h3>{{.L.Label "ai_review"}}</h3>
<p>상태: <code data-field="ai_review">{{.R.Coverage.AIReview.Status}}</code> {{with .R.Coverage.AIReview.Reason}}{{reasonHTML $l .}}{{end}}</p>
{{range .R.ProviderAnswers}}<p>모델 공급자 응답: {{if .Status}}HTTP <code>{{.Status}}</code>{{else}}HTTP 상태 없음{{end}}{{if .Error}} <code>{{.Error}}</code>{{end}} · 이 응답으로 끝난 호출 {{.Ended}}개{{if .NotSent}} · 그 때문에 보내지 않은 호출 {{.NotSent}}개{{end}}</p>
{{end}}{{if .R.Coverage.ReviewCalls}}<ul>{{range .R.Coverage.ReviewCalls}}<li>{{$.CallLabel .}} <code>{{.Role}}</code>{{if .Purpose}} ({{$l.Label (printf "call.%s" .Purpose)}}){{end}} · <code>{{.Model}}</code>{{if .Effort}} · effort <code>{{.Effort}}</code>{{end}}{{if .OutputCap}} · 출력 상한 <code>{{.OutputCap}}</code> 소진{{end}}{{if .ProviderStatus}} · 공급자 HTTP <code>{{.ProviderStatus}}</code>{{end}}{{if .ProviderError}} · 공급자 오류 <code>{{.ProviderError}}</code>{{end}}{{if .ProviderEarlier}} · 앞선 호출의 공급자 실패로 보내지 않음{{end}} · OpenCode <code>{{.Version}}</code> · <code>{{.Outcome}}</code> · 지침{{if .PackID}} <code>{{.PackID}}@{{.PackVersion}}</code>{{end}} <code>{{.PackDigest}}</code></li>{{end}}</ul>{{end}}
{{end}}<h3>{{.L.Label "coverage"}}</h3>
<ul>
<li>scope: <code>{{.R.Coverage.ScopeMode}}</code></li>
<li>inventory_files: <span data-count="inventory_files">{{.R.Coverage.InventoryFiles}}</span></li>
<li>tool_processed_files: <span data-count="tool_processed_files">{{.Processed}}</span></li>
{{if not .R.Analysis}}<li>llm_exposed_files: {{derefInt .R.Coverage.LLMExposedFiles "미확정"}}</li>
{{end}}<li>test_status: <code>{{.R.Coverage.TestStatus}}</code></li>
{{range .Notes}}<li>{{.}}</li>{{end}}
</ul>
<h3>{{.L.Label "tasks"}}</h3>
<div class="scroll"><table><tr><th>task</th><th>필수</th><th>상태</th><th>사유</th></tr>
{{range .R.Tasks}}<tr><td><code>{{.Key}}</code></td><td>{{.RequiredForVerdict}}</td><td><code>{{.Status}}</code></td><td>{{reasonCell $l .Reason "없음"}}</td></tr>
{{end}}</table></div>
<h3>{{.L.Label "executions"}}</h3>
<div class="scroll"><table><tr><th>실행</th><th>상태</th><th>exit</th><th>정리</th><th>argv</th><th>cwd</th><th>stdout</th><th>stderr</th></tr>
{{range .R.Executions}}<tr>{{template "text-cells" (executionCells .)}}</tr>
{{end}}</table></div>
<h3>{{.L.Label "artifacts"}}</h3>
<div class="scroll"><table><tr><th>id</th><th>task</th><th>role</th><th>media</th><th>sha256</th><th>bytes</th><th>decoder</th></tr>
{{range .R.Artifacts}}<tr>{{template "text-cells" (artifactCells .)}}</tr>
{{end}}</table></div>
<h3>{{.L.Label "limitations"}}</h3>
<ul>{{range .Limitations}}<li>{{.}}</li>{{end}}</ul>
{{end}}</section>
{{template "part" (pair .L $guides .FindingReferences)}}
<details class="card report-disclosure"><summary>{{reportIcon "chevron-down"}} {{.L.Label "identity.technical"}}</summary>
<div class="scroll"><table>
{{range .Identity}}<tr><th scope="row">{{.Label}}</th><td>{{.Value}}</td></tr>{{end}}
<tr><th>report</th><td><code>{{.R.ID}}</code> rev <span data-field="revision">{{.R.Revision}}</span></td></tr>
<tr><th>digest</th><td><code data-field="digest">{{.DigestShort}}</code></td></tr>
<tr><th>status</th><td><code data-field="status">{{.R.Status}}</code></td></tr>
<tr><th>quality_verdict</th><td><code data-field="quality_verdict">{{.R.QualityVerdict}}</code></td></tr>
<tr><th>run</th><td><code>{{.R.RunID}}</code></td></tr>
<tr><th>attempt</th><td><code>{{.R.Attempt.ID}}</code> #{{i64 .R.Attempt.Number}} epoch {{i64 .R.Attempt.LeaseEpoch}}</td></tr>
<tr><th>snapshot</th><td><code>{{.R.Inputs.SnapshotID}}</code> manifest <code>{{.ManifestShort}}</code></td></tr>
{{with .R.Inputs.CommitSHA}}<tr><th>commit</th><td><code>{{.}}</code></td></tr>{{end}}
<tr><th>profile</th><td><code>{{.R.Inputs.Profile}}</code></td></tr>
<tr><th>created_at</th><td><code>{{.R.CreatedAt}}</code></td></tr>
<tr><th>export</th><td>{{if .R.Export.IncludeCode}}{{.L.Label "export_full"}}{{else}}{{.L.Label "export_codefree"}}{{end}}</td></tr>
</table></div>
<p>digest sha256: <code>{{.Digest}}</code></p>
</details>
<details class="card report-disclosure report-licenses">
<summary>{{reportIcon "chevron-down"}} {{.L.Label "report.licenses"}}</summary>
{{range .AssetNotices}}<h3>{{.Name}}</h3><pre>{{.Text}}</pre>{{end}}
</details>
</main>
</div>
<script id="report-export-navigation">` + reportExportNavigation + `</script>
</body>
</html>
{{define "reading_guide"}}{{with .ReadingGuide}}<details class="report-reading-records export-reading-guide"><summary>{{tf $.L "export.reading_guide" (len .Paras)}}</summary>
{{range .Paras}}<p>{{.}}</p>
{{end}}</details>{{end}}{{end}}
{{define "key_facts"}}{{with .KeyFacts}}{{if .Areas}}<div class="report-keyfacts-block"><dl class="report-keyfacts kf-areas" aria-label="{{.Label}}">
{{range .Areas}}<div class="kf-area"><dt>{{.Label}}</dt><dd data-keyfact="area.{{.Code}}">{{.Text}}</dd></div>
{{end}}<div class="kf-gaps{{if .Gaps}} kf-warn{{end}}"><dt>{{.GapsLabel}}</dt><dd data-keyfact="gaps">{{.Gaps}}</dd></div>
</dl>{{if .Earlier}}<p class="kf-reference">{{.EarlierLabel}}{{range $i, $x := .Earlier}}{{if $i}} ·{{end}} {{$x.Label}} <b data-keyfact="earlier.{{$x.Code}}">{{$x.Text}}</b>{{end}}</p>{{end}}{{with .Reference}}<details class="kf-reference"><summary>{{.Label}} <b data-keyfact="reference">{{.Count}}</b></summary>{{if .Reasons}}<ul>{{range .Reasons}}<li>{{.Label}} <b data-keyfact="reference.{{.Code}}">{{.Count}}</b></li>{{end}}</ul>{{end}}</details>{{end}}</div>{{else}}<dl class="report-keyfacts" aria-label="{{.Label}}">
<div class="kf-total"><dt>{{.FindingsLabel}}</dt><dd data-keyfact="findings">{{.Findings}}</dd></div>
{{range .Severities}}<div class="kf-severity{{with .Code}} kf-{{.}}{{end}}"><dt>{{.Label}}</dt><dd data-keyfact="severity{{with .Code}}.{{.}}{{end}}">{{.Count}}</dd></div>
{{end}}{{if .Refuted}}<div><dt>{{.RefutedLabel}}</dt><dd data-keyfact="refuted">{{.Refuted}}</dd></div>
{{end}}<div class="kf-gaps{{if .Gaps}} kf-warn{{end}}"><dt>{{.GapsLabel}}</dt><dd data-keyfact="gaps">{{.Gaps}}</dd></div>
</dl>{{end}}{{end}}{{end}}
{{define "finding_rows"}}<ul>{{range .}}<li data-severity="{{.Severity}}"><span class="fi-severity">{{.SeverityLabel}}</span>{{if .Link}}<a class="fi-title" href="#{{.Link}}">{{.Title}}</a>{{else}}<span class="fi-title">{{.Title}}</span>{{end}}<span class="fi-meta">{{with .Location}}<code>{{.}}</code>{{end}}{{with .Producer}}<span>{{.}}</span>{{end}}{{with .AI}}<span class="fi-ai">{{.}}</span>{{end}}{{with .Validation}}<span>{{.}}</span>{{end}}</span>{{if .Places}}<details class="fi-places"><summary>{{.PlacesHead}}</summary><ul>{{with .Location}}<li><code>{{.}}</code></li>{{end}}{{range .Places}}<li>{{if .Link}}<a href="#{{.Link}}"><code>{{.Location}}</code></a>{{else}}<code>{{.Location}}</code>{{end}}</li>{{end}}</ul></details>{{end}}</li>
{{end}}</ul>{{end}}
{{define "finding_index"}}{{with .FindingIndex}}{{if or .Rows .Reference .Judged}}<section class="report-finding-index" aria-labelledby="finding-index-heading">
<h3 id="finding-index-heading">{{.Heading}}</h3>
{{with .Measures}}<p class="fi-measures">{{.}}</p>
{{end}}{{if .Rows}}{{template "finding_rows" .Rows}}{{end}}{{if .Reference}}<details class="fi-fold" data-fold="reference"><summary>{{.ReferenceHead}}</summary>{{range .Reference}}<details class="fi-fold" data-reference="{{.Code}}"><summary>{{.Label}}</summary>{{template "finding_rows" .Rows}}</details>{{end}}</details>
{{end}}{{if .Judged}}<details class="fi-fold" data-fold="judged"><summary>{{.JudgedHead}}</summary>{{template "finding_rows" .Judged}}</details>
{{end}}</section>{{end}}{{end}}{{end}}
{{define "reading_overview"}}{{$l := .L}}{{with .ReadingOverview}}<section class="report-overview-results" id="coverage" aria-label="{{$l.Label "reading.outcome"}}">
<h3>{{$l.Label "reading.outcome"}}</h3>
<table><thead><tr><th scope="col">{{$l.Label "reading.area"}}</th><th scope="col">{{$l.Label "col.status"}}</th><th scope="col">{{$l.Label "reading.result"}}</th></tr></thead>
<tbody>{{range .}}<tr><th scope="row"><a class="report-overview-link" href="#{{.Section}}" aria-label="{{tf $l "reading.view_area" .Label}}">{{.Label}}{{reportIcon "chevron-right"}}</a></th><td class="report-result-status">{{if .Status}}<span class="report-status-badge" data-tone="{{.Tone}}">{{.Status}}</span>{{end}}</td><td class="report-result-value">{{range .ValueParts}}{{if .Code}}<span class="report-result-number">{{.Text}}</span>{{else}}{{.Text}}{{end}}{{end}}</td></tr>{{end}}</tbody></table>
</section>{{end}}{{end}}
{{define "report_navigation"}}<ul class="nav nav-vertical">
{{range .Sections}}<li><a href="#{{.ID}}" class="nav-link">{{reportIcon (sectionIcon .ID)}}<span>{{.Title}}</span>{{with $.NavCount .ID}}<small class="report-rail-count" aria-hidden="true">{{.}}</small>{{end}}</a></li>{{end}}
<li><a href="#appendix" class="nav-link">{{reportIcon "list-details"}}<span>{{.L.Label "section.appendix"}}</span></a></li>
</ul>{{end}}
{{define "decision"}}{{$l := .L}}{{with .Decision}}
<div class="card report-group report-decision" data-tone="{{.Tone}}">
<div class="card-body">
<div class="report-decision-state"><span class="report-group-mark">{{reportIcon (groupIcon .Tone)}}</span><span class="decision-label">{{.State}}</span>{{if and .Review (or (and (not .DocumentClaim) (not .ComparisonRows)) .AdditionalObservation)}}<span class="report-group-note" role="note">{{$l.Label "insight.interpretation"}}</span>{{end}}</div>
<h3>{{.Title}}</h3>
{{if .Action}}<p class="report-decision-next"><strong>{{if .Action.Limitation}}{{$l.Label "decision.priority_review"}}{{else}}{{$l.Label "decision.priority_action"}}{{end}}</strong> {{.Action.State}}{{if .Action.Title}} · {{.Action.Title}}{{end}}</p>
{{if .Action.Limitation}}<p class="report-decision-copy"><strong>{{$l.Label "decision.finding_limitation"}}</strong> {{.Action.Limitation}}</p>{{end}}
<div class="report-decision-sources">{{template "citation" .Action.Source}}</div>{{end}}
{{if .ComparisonRows}}<dl class="report-comparison-rows">{{range .ComparisonRows}}<div><dt>{{.Label}}</dt><dd>
<p>{{range inlineCodeParts .Text}}{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}{{end}}</p>
{{if .Sources}}<div class="report-decision-sources">{{range .Sources}}{{template "citation" .}}{{end}}</div>{{end}}
</dd></div>{{end}}</dl>{{end}}
{{if .DocumentClaim}}<p class="report-decision-copy">{{.DocumentClaim}}</p>{{end}}
{{if .Reason}}<p class="report-decision-copy">{{if .ReasonLabel}}<strong>{{.ReasonLabel}}</strong> {{end}}{{.Reason}}</p>{{end}}
{{if .Condition}}<p class="report-decision-copy"><strong>{{$l.Label "decision.option"}}</strong> {{.Condition}}</p>{{end}}
{{if .Boundary}}<p class="report-decision-copy"><strong>{{$l.Label "decision.unconfirmed"}}</strong> {{.Boundary}}</p>{{end}}
{{if .Limitation}}<p class="report-decision-copy"><strong>{{$l.Label "decision.finding_limitation"}}</strong> {{.Limitation}}</p>{{end}}
{{if .Next}}<p class="report-decision-next"><strong>{{if eq .Tone "action"}}{{if .Limitation}}{{$l.Label "decision.conditional_action"}}{{else}}{{$l.Label "decision.next"}}{{end}}{{else}}{{$l.Label "opening.verification"}}{{end}}</strong><span>{{.Next}}</span></p>{{end}}
{{if .Scope}}<p class="report-decision-copy report-decision-scope">{{$l.Label "col.applies_to"}} <code>{{.Scope}}</code></p>{{end}}
{{if .Followup}}<p class="report-decision-copy">{{$l.Label "decision.followup"}}</p>{{end}}
{{if .Sources}}<div class="report-decision-sources">{{range .Sources}}{{template "citation" .}}{{end}}</div>{{end}}
{{if .ComparisonCounts}}<div class="report-document-assessment">
<div class="report-document-assessment-header"><strong>{{.ComparisonHeading}}</strong>
<dl>{{range .ComparisonCounts}}<div><dt>{{.Label}}</dt><dd data-comparison-status="{{.Name}}">{{.Value}}</dd></div>{{end}}</dl></div>
{{if .ComparisonExample}}<p class="report-document-assessment-example"><strong>{{$l.Label "decision.document_claim"}}</strong> {{range inlineCodeParts .ComparisonExample}}{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}{{end}}</p>{{end}}
<a href="#{{or .ComparisonAnchor "documents"}}" class="btn btn-sm btn-ghost-primary report-card-action">{{$l.Label "decision.documents"}}{{reportIcon "chevron-right"}}</a></div>{{end}}
{{if .Glossary}}<details class="report-glossary"><summary>{{reportIcon "chevron-down"}} {{$l.Label "decision.glossary"}}</summary><dl>
{{range .Glossary}}<div><dt>{{.Name}}</dt><dd>{{.Definition}}</dd></div>{{end}}
</dl></details>{{end}}
</div>
</div>
{{end}}{{end}}
{{define "behaviors"}}{{$l := .L}}{{with .Behaviors}}
<section class="card report-card report-behaviors" aria-labelledby="report-behaviors">
<div class="card-body">
<h3 id="report-behaviors">{{$l.Label "behavior.heading"}}</h3>
{{range $i, $row := .Rows}}
{{if eq $i 0}}<article class="report-behavior">
<h4>{{template "behavior_claim" .}}</h4>
{{else}}<details class="report-behavior"><summary>{{template "behavior_claim" .}}</summary>{{end}}
<p class="report-behavior-status">{{$l.Label "behavior.documented"}} · {{$l.Label (printf "decision.comparison.%s" .Status)}}</p>
{{with .Preview}}<details class="report-behavior-preview">
<summary>{{$l.Label "behavior.preview_source"}} · <code>{{.Location}}</code></summary>
{{if .URL}}<p><a href="{{.URL}}" target="_blank" rel="noopener noreferrer">{{.LinkLabel}}</a></p>{{end}}
<pre tabindex="0"><code>{{.Text}}</code></pre></details>{{end}}
{{if .Additional}}<p class="report-behavior-explanation"><strong>{{$l.Label "decision.additional_observation"}}</strong> {{range inlineCodeParts .Additional}}{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}{{end}}</p>{{end}}
{{if .Explanation}}<p class="report-behavior-explanation"><strong>{{$l.Label "behavior.recorded_comparison"}}</strong> {{range inlineCodeParts .Explanation}}{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}{{end}}</p>{{end}}
<div class="report-behavior-links">
{{template "citation" .DocumentSource}}
{{if .CodeSource.Location}}{{template "citation" .CodeSource}}{{end}}
<a class="btn btn-sm btn-ghost-primary" href="#{{.Anchor}}">{{$l.Label "behavior.open_comparison"}}{{reportIcon "chevron-right"}}</a>
</div>
{{template "workflow_reading" .Workflow}}
{{if eq $i 0}}</article>{{else}}</details>{{end}}
{{end}}
</div>
</section>
{{end}}{{end}}
{{define "behavior_claim"}}{{range inlineCodeParts .Claim}}{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}{{end}}{{end}}
{{define "workflow_reading"}}{{with .}}<details class="report-workflow-reading">
<summary>{{.Heading}}</summary><p>{{.Context}}</p>
<ul>{{range .Items}}<li>{{template "item" .}}</li>{{end}}</ul>
</details>{{end}}{{end}}
{{define "section_reading"}}{{$l := .L}}{{with .P.Reading}}<div class="report-reading-groups">
{{if and .IndexLabel (gt (len .Groups) 1)}}<nav aria-label="{{.IndexLabel}}"><ul class="report-reading-index">
{{range .Groups}}<li><a href="#{{.ID}}"><code>{{.Title}}</code></a></li>{{end}}
</ul></nav>{{end}}
{{$sources := .SourcesLabel}}{{range .Groups}}<section class="report-reading-group">
<h4{{if .ID}} id="{{.ID}}" tabindex="-1"{{end}}><code>{{.Title}}</code></h4>
<div class="scroll report-detail-index"><table><thead><tr><th scope="col">{{$l.Label "col.item"}}</th><th scope="col">{{$l.Label "col.status"}}</th><th scope="col">{{$l.Label "col.location"}}</th></tr></thead><tbody>{{range .Categories}}{{$category := .Title}}{{range .Rows}}
{{if .SharedPath}}<tr><td colspan="3"><a href="#{{.ID}}">{{.Title}}</a> <small>{{tf $l "docs.reading_shared" .SharedPath}}</small></td></tr>
{{else}}<tr class="report-reading-row"><td colspan="3"><details name="report-reading-rows" class="report-result-details">
<summary id="{{.ID}}" tabindex="-1"><strong>{{.Title}}</strong><span class="report-index-status">{{if .Status}}<span class="badge report-reading-status">{{.Status}}</span>{{else}}{{.Type}}{{end}}{{if $category}}<small class="report-item-category">{{$category}}</small>{{end}}</span><span class="report-index-location">{{.Location}}</span></summary>
{{range .Aliases}}<span id="{{.}}" tabindex="-1"></span>{{end}}
{{template "source_preview" .Preview}}
{{if .Details}}<ul>{{range .Details}}<li>{{template "item" .}}</li>{{end}}</ul>{{end}}
{{range .Sources}}{{template "citation" .}}{{end}}
{{template "workflow_reading" .Workflow}}
</details></td></tr>{{end}}{{end}}{{end}}</tbody></table></div>
{{if .Sources}}<details class="report-reading-sources"><summary>{{$sources}}</summary>
{{range .Sources}}<div id="{{.Anchor}}" tabindex="-1">
<p class="report-excerpt-label">{{.StoredLabel}} <code>{{displayLocation .ExcerptLocation}}</code></p>
{{if .URL}}<a href="{{.URL}}" class="btn btn-sm btn-ghost-primary report-source-action" target="_blank" rel="noopener noreferrer">{{reportIcon "external-link"}}{{.LinkLabel}}</a>{{end}}
<pre tabindex="0" aria-label="{{.ExcerptLocation}}"><code>{{.Text}}</code></pre>
</div>{{end}}</details>{{end}}
</section>{{end}}</div>{{end}}{{end}}
{{define "inspection_detail"}}{{$l := .L}}{{with .D}}
{{range .Sources}}<div class="report-evidence">{{with .InspectionPreview}}{{template "source_preview" .}}{{else}}{{template "citation_file" .}}{{end}}{{if .URL}} <a href="{{.URL}}" target="_blank" rel="noopener noreferrer">{{.LinkLabel}}</a>{{end}}</div>{{end}}
{{if .Text}}<p>{{.Text}}</p>{{end}}
{{if .Notes}}{{$detail := .}}<ol class="report-inspection-notes">{{range .Notes}}<li><strong>{{.Label}}</strong>{{if .Text}} <span>{{.Text}}</span>{{end}}
{{with .Source}}<div class="report-evidence">{{template "citation_file" .}}{{if .URL}} <a href="{{.URL}}" target="_blank" rel="noopener noreferrer">{{.LinkLabel}}</a>{{end}}{{with .InspectionPreview}}<details name="note-source-{{$detail.ID}}"><summary>{{$l.Label "inspection.related_source"}}</summary>{{template "source_preview" .}}</details>{{end}}</div>{{end}}</li>{{end}}</ol>{{end}}
{{range .OtherDiagnostics}}<details class="report-related-diagnostic" id="{{.ID}}"><summary>{{.Label}}</summary>
{{template "inspection_detail" (inspectionPair $l .)}}</details>{{end}}{{end}}{{end}}
{{define "part"}}{{with .Compact}}{{.}}{{else}}{{$args := .}}{{$l := .L}}{{with .P}}
{{if .Fold}}<details class="report-reading-records"><summary>{{.Fold}}</summary>{{end}}
{{if .Cards}}<section class="report-group" data-tone="{{.Tone}}">
<div class="report-group-title"><span class="report-group-mark">{{reportIcon (groupIcon .Tone)}}</span><h3>{{.Heading}}</h3>{{if .Model}}<p class="report-group-note" role="note">{{.Model}}</p>{{end}}</div>
{{else if .Heading}}<h3{{if .Anchor}} id="{{.Anchor}}" tabindex="-1"{{end}}>{{.Heading}}</h3>
{{end}}{{if .Reading}}{{template "section_reading" $args}}{{end}}{{if .Paras}}{{with splitGuide $args.Guides .Paras}}{{range .Before}}<p>{{.}}</p>
{{end}}{{if .Guide}}<details class="export-guide"><summary>{{tf $l "export.section_guide" (len .Guide)}}</summary>{{range .Guide}}<p>{{.}}</p>{{end}}</details>
{{end}}{{range .After}}<p>{{.}}</p>
{{end}}{{end}}{{end}}{{if and .Model (not .Cards)}}<p class="model" role="note">{{.Model}}</p>
{{end}}{{if .Counts}}<table><tr><th>{{$l.Label "col.item"}}</th><th>{{$l.Label "col.count"}}</th></tr>
{{range .Counts}}<tr><td>{{.Label}}</td><td data-count="{{.Name}}">{{.Value}}</td></tr>
{{end}}</table>
{{end}}{{if and .Table .Table.Rows}}<div class="scroll"><table{{if eq .Table.DetailGroup "metrics-detail"}} class="report-measurement-table"{{else if .Table.TestResults}} class="report-test-result-table"{{end}}>{{if .Table.TestResults}}<thead>{{end}}<tr>{{range .Table.Head}}<th scope="col">{{.}}</th>{{end}}{{if .Table.Details}}<th scope="col">{{$l.Label "inspection.detail_column"}}</th>{{end}}</tr>{{if .Table.TestResults}}</thead>{{end}}
{{$t := .Table}}{{$rows := $t.HTMLRows -}}
{{with $rows.Compact}}{{.}}{{else}}{{$plain := $rows.Plain -}}
{{range $i, $row := $t.Rows}}<tr{{if $t.ObservationIDs}}{{with index $t.ObservationIDs $i}} id="{{.}}" data-observation="{{.}}"{{end}}{{end}}{{if $t.RowIDs}}{{with index $t.RowIDs $i}} id="{{.}}"{{end}}{{end}}>{{if $plain -}}
{{template "text-cells" (plainCells $row)}}{{else -}}
{{range $column, $cell := $row}}<td{{if $t.TestResults}} data-label="{{index $t.Head $column}}"{{end}}>{{if $t.TestResults}}<div class="report-cell-value">{{end}}{{if .Anchor}}<a href="#{{.Anchor}}">{{else if .URL}}<a href="{{.URL}}" target="_blank" rel="noopener noreferrer">{{end}}{{if .Code}}<code>{{if $t.TestResults}}{{pathText .Text}}{{with .Suffix}}<span class="report-test-line">{{.}}</span>{{end}}{{else}}{{.Text}}{{end}}</code>{{else}}{{.Text}}{{end}}{{if or .Anchor .URL}}</a>{{end}}{{if .Note}}{{if $t.NoteBelow}}<br>{{end}}<small class="report-test-detail">{{.Note}}</small>{{end}}{{if $t.TestResults}}</div>{{end}}</td>{{end}}{{end -}}
{{if $t.Details}}<td><details class="report-row-toggle" name="{{$t.DetailGroup}}"><summary aria-controls="{{(index $t.Details $i).ID}}" aria-label="{{(index $t.Details $i).Label}}">{{$l.Label "inspection.open_detail"}}</summary></details></td>{{end}}</tr>
{{if $t.Details}}{{with index $t.Details $i}}<tr class="report-row-detail" id="{{.ID}}"><td colspan="{{$t.DetailColumns}}">
{{template "inspection_detail" (inspectionPair $l .)}}</td></tr>{{end}}{{end}}
{{end}}{{end}}</table></div>
{{end}}{{if .List}}<ul>{{with plainItems .List}}{{.}}{{else}}{{range .List}}<li{{with .ObservationID}} id="{{.}}" data-observation="{{.}}"{{end}}>{{template "item" .}}</li>{{end}}{{end}}</ul>
{{end}}{{if .Workflow}}{{template "workflow_reading" .Workflow}}{{end}}{{range .Sources}}{{template "citation" .}}{{end}}{{$states := .States}}{{$notes := .Notes}}{{range .Findings}}<section class="card export-full-finding" id="{{.ID}}" data-finding="{{.ID}}">
<h4>{{.Title}}</h4>
<ul>
<li>{{lab $l "category" .Category}} · {{tf $l "actions.severity" (lab $l "severity" .Severity)}} — {{.SeverityReason}}</li>
<li>{{$l.Label "col.validation"}} · {{findingState $l .}}{{with index $states .ID}} · {{.}}{{end}} · {{$l.Label "opening.disposition"}} · {{lab $l "disposition" .Disposition}}</li>{{with recheckText $l .}}
<li data-recheck>{{.}}</li>{{end}}{{range recheckQuestions .}}
<li data-recheck-question>{{$l.Label "finding.recheck_questions"}} · {{.}}</li>{{end}}{{range index $notes .ID}}
<li data-problem-note>{{template "item" .}}</li>{{end}}{{with .LeadRefinement}}
<li data-candidate="{{.CandidateID}}" data-task="{{.TaskKey}}" data-lead="{{.Lead}}">{{$l.Label "finding.lead_refinement"}} · {{.OriginalTitle}}</li>{{end}}{{if .MergedFindings}}
<li data-merged="{{mergedIDs .}}"><details class="report-merged"><summary>{{$l.Label "finding.merged"}} · {{mergedText $l .}}</summary><ul>{{range .MergedFindings}}<li data-merged-id="{{.ID}}" data-task="{{.TaskKey}}"><strong>{{.Title}}</strong><ul>{{range mergedDetails $l .}}<li>{{.}}</li>{{end}}</ul></li>{{end}}</ul></details></li>{{end}}{{if .ChangeRelation}}
<li data-change-relation="{{.ChangeRelation}}"{{with .ChangeRelationFrom}} data-change-relation-from="{{.}}"{{end}}>{{$l.Label "finding.change_relation"}} · {{relationText $l .}}</li>{{end}}
{{range .Locations}}<li>{{$l.Label "col.location"}} · <code>{{.Path}}:{{.StartLine}}-{{.EndLine}}</code></li>{{end}}
{{range .Conditions}}<li data-evidence="{{join .EvidenceIDs ","}}">{{lab $l "opening.condition" .Status}} · {{.Statement}}</li>{{end}}
{{$f := .}}
<li>{{$l.Label "opening.impact"}} · {{.Impact}}</li>
{{range .Claims}}<li data-evidence="{{join .EvidenceIDs ","}}">{{lab $l "opening.claim" .Kind}} · {{.Assertion}}</li>{{end}}
{{range .Evidence}}<li data-evidence="{{.ID}}">{{evidenceText $l $f .}} · {{.Description}} {{with .ArtifactID}}<code>{{.}}</code>{{end}} {{with .JSONPointer}}<code>{{.}}</code>{{end}}{{with .Removed}}<code>merge base {{.Path}}:{{.StartLine}}-{{.EndLine}}</code>{{end}}{{if .Location}}{{template "citation" (findingCitation $l .)}}{{end}}</li>{{end}}
{{range .ObservationIDs}}<li><a href="#{{.}}">{{$l.Label "finding.observations"}}</a></li>{{end}}
<li>{{$l.Label "opening.recommendation"}} · {{.Recommendation.Summary}}</li>
{{range .Verification}}<li>{{$l.Label "opening.verification"}} · {{.}}</li>{{end}}
{{range .Limitations}}<li>{{$l.Label "limitations"}} · {{limitationHTML $l .}}</li>{{end}}
</ul></section>
{{end}}{{if .Cards}}<div class="report-export-workbench">
<div class="report-workbench-index">
<table class="report-workbench-table export-workbench-table"><thead><tr><th scope="col">{{$l.Label "col.item"}}</th><th scope="col">{{$l.Label "col.location"}}</th><th scope="col">{{$l.Label "col.validation"}}</th><th scope="col">{{$l.Label "col.severity"}}</th></tr></thead><tbody>
{{range .Cards}}<tr><td colspan="4"><details class="report-result-details" name="report-finding-rows"{{if .ID}} data-finding="{{.ID}}"{{end}}>
<summary{{if .ID}} id="{{.ID}}"{{end}} class="export-workbench-select"><strong>{{.Title}}</strong><code class="report-index-path" title="{{.Location}}" aria-label="{{.Location}}">{{displayLocation .ShortLocation}}</code><span class="report-status-badge" data-tone="{{.Tone}}">{{.State}}</span><small>{{.Severity}}</small></summary>
<div class="export-workbench-body">
<button class="report-plain-action export-workbench-close" type="button" data-report-inspector-close>← {{$l.Label "reading.result_list"}}</button>
<h6 class="report-finding-heading" tabindex="-1">{{.Title}}</h6>
<div class="report-workbench-meta"><span class="report-status-badge" data-tone="{{.Tone}}">{{.State}}</span> <span class="report-detail-severity">{{.Severity}}</span>{{if not .Preview}}<code class="report-index-path report-path-text">{{pathText (displayLocation .Location)}}</code>{{end}}</div>
{{template "source_preview" .Preview}}
{{if .Lines}}<ul class="export-card-points">{{with plainItems .Lines}}{{.}}{{else}}{{range .Lines}}<li>{{template "item" .}}</li>{{end}}{{end}}</ul>{{end}}
{{if .Context}}<details class="report-finding-context"><summary>{{$l.Label "opening.finding_basis"}}</summary><ul class="export-card-points">{{with plainItems .Context}}{{.}}{{else}}{{range .Context}}<li>{{template "item" .}}</li>{{end}}{{end}}</ul></details>{{end}}
</div>
</details></td></tr>
{{end}}</tbody></table></div>
<aside class="report-workbench-detail export-inspector" aria-label="{{$l.Label "col.evidence_state"}}" hidden></aside>
</div></section>
{{end}}{{if .ShowEmpty}}<p>{{.Empty}}</p>{{end}}
{{range .Parts}}{{template "part" (pair $l $args.Guides .)}}{{end}}
{{if .Fold}}</details>{{end}}{{end}}{{end}}{{end}}
{{define "item"}}{{if .Label}}<strong>{{.Label}}</strong> {{end}}{{if .Link}}<a href="#{{.Link}}">{{.Text}}</a>{{else}}{{.Text}}{{end}}{{range .Codes}} <code>{{.}}</code>{{end}}{{range .Sources}}{{template "citation" .}}{{end}}{{end}}
{{define "citation"}}<div class="report-evidence">
{{if .Example}}<p class="report-document-example"><strong>{{.ExampleLabel}}</strong> <code>{{.Example.Call}}</code> → <code>{{.Example.Output}}</code></p>{{end}}
{{if .Jump}}<a href="#{{.Jump}}" class="report-reading-reference">{{template "citation_file" .}}</a>
{{if .URL}}<a class="report-reading-source-link" href="{{.URL}}" target="_blank" rel="noopener noreferrer" aria-label="{{.LinkLabel}} · {{.Location}}" title="{{.LinkLabel}}">{{reportIcon "external-link"}}</a>{{end}}
{{else if .Text}}<details class="report-excerpt"{{if .CoveredByPreview}} data-preview-covered{{end}}>
<summary class="btn btn-sm btn-ghost-primary export-evidence-control" aria-label="{{.ActionLabel}} · {{.Location}}">{{template "citation_action" .}}{{reportIcon "chevron-down"}}</summary>
{{if .URL}}<a href="{{.URL}}" class="btn btn-sm btn-ghost-primary report-source-action" target="_blank" rel="noopener noreferrer">{{reportIcon "external-link"}}{{.LinkLabel}}</a>{{end}}
<p class="report-excerpt-label">{{.StoredLabel}} <code>{{displayLocation .ExcerptLocation}}</code></p>
<pre tabindex="0" aria-label="{{.ExcerptLocation}}"><code>{{.Text}}</code></pre></details>
{{if .PrintLocation}}<p class="report-print-citation">{{template "citation_file" .}}</p>{{end}}
{{else if .URL}}<a href="{{.URL}}" class="btn btn-sm btn-ghost-primary report-source-action export-evidence-control" target="_blank" rel="noopener noreferrer" aria-label="{{.ActionLabel}} · {{.Location}}">{{template "citation_action" .}}{{reportIcon "external-link"}}</a>
{{else}}{{template "citation_file" .}}{{end}}
{{if .Coverage}}<small class="report-source-coverage">{{.Coverage}}</small>{{end}}
{{if .Omitted}}<small class="report-source-omitted">{{.Omitted}}</small>{{end}}
</div>{{end}}
{{define "source_preview"}}{{with .}}<div class="report-selected-source">
<p class="report-excerpt-label"><code class="report-path-text">{{pathText .File}}</code></p>
<div class="report-source-toolbar">
{{if .FullLines}}<button type="button" data-report-source-mode="short" aria-pressed="true">{{.PreviewLabel}} {{.PreviewRange}}</button><button type="button" data-report-source-mode="full" aria-pressed="false">{{.FullLabel}} {{.FullRange}}</button>{{else}}<span>{{.PreviewLabel}} {{.PreviewRange}}</span>{{end}}
{{if and .Citation (ne .FullLabel .CitationLabel)}}<span>{{.CitationLabel}} <code>{{displayLocation .Citation}}</code></span>{{end}}
<button type="button" data-report-source-wrap aria-pressed="false">{{.WrapLabel}}</button>
</div>
<p class="report-print-ranges">{{.Label}} <code>{{displayLocation .Location}}</code>{{if .Citation}} · {{.CitationLabel}} <code>{{displayLocation .Citation}}</code>{{end}}</p>
<pre class="source-window" tabindex="0" aria-label="{{.Location}}" data-mode="short"><code>{{range .Lines}}{{template "preview_line" .}}{{end}}</code></pre>
{{if .FullLines}}<pre class="source-window" tabindex="0" aria-label="{{.FullLocation}}" data-mode="full" hidden><code>{{range .FullLines}}{{template "preview_line" .}}{{end}}</code></pre>{{end}}
</div>{{end}}{{end}}
{{define "preview_line"}}<span class="source-line"{{if .Focus}} data-focus="true"{{end}}><span class="source-line-number" aria-hidden="true">{{.Number}}</span><span class="source-line-code">{{.Text}}</span></span>{{end}}
{{define "citation_action"}}<span class="export-evidence-label">{{.ActionLabel}}</span>{{template "citation_file" .}}{{end}}
{{define "citation_file"}}<span class="report-file" title="{{.Location}}">{{reportIcon "file-description"}}<code class="report-file-name report-path-text">{{pathText .File}}</code><code class="report-file-lines">{{displayLocation (printf ":%s" .Range)}}</code></span>{{end}}`))

type inspectionDetailArgs struct {
	L Locale
	D secTableDetail
}

func newPartArgs(l Locale, guides map[string]bool, p secPart) partArgs {
	return partArgs{L: l, Guides: guides, P: p, Compact: plainPartHTML(&p, guides)}
}

type partArgs struct {
	Compact template.HTML
	L       Locale
	Guides  map[string]bool
	P       secPart
}

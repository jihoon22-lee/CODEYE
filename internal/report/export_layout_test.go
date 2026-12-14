package report

import (
	"fmt"
	"html"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A small reader of the page the HTML renderer writes: html/template output
// with every element closed, void elements and inline SVG. It is enough to
// ask where an element sits in the page and whether a reader sees it without
// opening anything; it is not a general HTML parser.
type pageNode struct {
	tag    string
	attrs  map[string]string
	parent *pageNode
	kids   []*pageNode
	text   string // text of a text node
	order  int    // position in document order
}

var voidTags = map[string]bool{"meta": true, "br": true, "wbr": true, "img": true, "input": true, "link": true, "hr": true}

var pageTag = regexp.MustCompile(`(?s)<(/?)([a-zA-Z][a-zA-Z0-9-]*)((?:[^>"']|"[^"]*"|'[^']*')*?)(/?)>`)
var pageAttr = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:="([^"]*)")?`)

func parsePage(t *testing.T, page string) *pageNode {
	t.Helper()
	root := &pageNode{tag: "#root"}
	cur, n := root, 0
	add := func(node *pageNode) {
		n++
		node.order, node.parent = n, cur
		cur.kids = append(cur.kids, node)
	}
	pos := 0
	for pos < len(page) {
		loc := pageTag.FindStringSubmatchIndex(page[pos:])
		if loc == nil {
			add(&pageNode{text: html.UnescapeString(page[pos:])})
			break
		}
		if loc[0] > 0 {
			add(&pageNode{text: html.UnescapeString(page[pos : pos+loc[0]])})
		}
		m := func(i int) string {
			if loc[2*i] < 0 {
				return ""
			}
			return page[pos+loc[2*i] : pos+loc[2*i+1]]
		}
		closing, tag, rawAttrs, selfClosing := m(1) == "/", strings.ToLower(m(2)), m(3), m(4) == "/"
		pos += loc[1]
		if closing {
			for node := cur; node != root; node = node.parent {
				if node.tag == tag {
					cur = node.parent
					break
				}
			}
			continue
		}
		node := &pageNode{tag: tag, attrs: map[string]string{}}
		for _, a := range pageAttr.FindAllStringSubmatch(rawAttrs, -1) {
			node.attrs[strings.ToLower(a[1])] = html.UnescapeString(a[2])
		}
		add(node)
		if tag == "script" || tag == "style" {
			end := strings.Index(page[pos:], "</"+tag+">")
			if end < 0 {
				t.Fatalf("unclosed %s", tag)
			}
			pos += end + len("</"+tag+">")
			continue
		}
		if !voidTags[tag] && !selfClosing {
			cur = node
		}
	}
	if cur != root {
		t.Fatalf("unclosed <%s> at the end of the page", cur.tag)
	}
	return root
}

func (n *pageNode) walk(visit func(*pageNode)) {
	visit(n)
	for _, k := range n.kids {
		k.walk(visit)
	}
}

func (n *pageNode) hasClass(c string) bool {
	return slices.Contains(strings.Fields(n.attrs["class"]), c)
}

// all returns the elements for which match holds, in document order.
func (n *pageNode) all(match func(*pageNode) bool) []*pageNode {
	var out []*pageNode
	n.walk(func(x *pageNode) {
		if x.tag != "" && match(x) {
			out = append(out, x)
		}
	})
	return out
}

func (n *pageNode) byClass(c string) []*pageNode {
	return n.all(func(x *pageNode) bool { return x.hasClass(c) })
}

func (n *pageNode) byID(id string) *pageNode {
	found := n.all(func(x *pageNode) bool { return x.attrs["id"] == id })
	if len(found) != 1 {
		return nil
	}
	return found[0]
}

func (n *pageNode) textContent() string {
	var b strings.Builder
	n.walk(func(x *pageNode) { b.WriteString(x.text) })
	return strings.Join(strings.Fields(b.String()), " ")
}

// visible reports an element a reader sees without opening anything: no
// hidden ancestor, and every closed details around it is one whose own
// summary holds it.
func (n *pageNode) visible() bool {
	for child, a := n, n.parent; a != nil; child, a = a, a.parent {
		if _, hidden := child.attrs["hidden"]; hidden {
			return false
		}
		if a.tag == "details" {
			if _, open := a.attrs["open"]; !open && child.tag != "summary" {
				return false
			}
		}
	}
	return true
}

// closedFold is the closed details holding n outside its summary, or nil.
func (n *pageNode) closedFold() *pageNode {
	for child, a := n, n.parent; a != nil; child, a = a, a.parent {
		if a.tag == "details" && child.tag != "summary" {
			if _, open := a.attrs["open"]; !open {
				return a
			}
		}
	}
	return nil
}

func (n *pageNode) summary() *pageNode {
	for _, k := range n.kids {
		if k.tag == "summary" {
			return k
		}
	}
	return nil
}

type exportVariant struct {
	name string
	r    Report
	page *pageNode
}

// exportVariants renders the four HTML exports ("HTML" and "HTML 전체", with
// and without code) of each stored example that ends partial with failed,
// skipped and unsupported tasks, gaps and a coverage limit.
func exportVariants(t *testing.T) []exportVariant {
	t.Helper()
	var out []exportVariant
	for _, path := range []string{"../../examples/report.json", "../../examples/report-slices.json", "../../examples/report-pull-request.json"} {
		full := anyExample(t, path)
		for _, detail := range []string{DetailSummary, DetailFull} {
			for _, include := range []bool{true, false} {
				r := Project(full, include)
				b, err := Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				page, err := RenderHTMLAt(r, Digest(b), Korean, detail)
				if err != nil {
					t.Fatal(err)
				}
				name := fmt.Sprintf("%s %s include_code=%v", path[len("../../examples/"):], detail, include)
				out = append(out, exportVariant{name, r, parsePage(t, string(page))})
			}
		}
	}
	return out
}

// anyExample reads a stored example whether or not it is marked demo.
func anyExample(t *testing.T, path string) Report {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"demo": true`) {
		return storedExample(t, path)
	}
	r, err := Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mustOne(t *testing.T, name, what string, nodes []*pageNode) *pageNode {
	t.Helper()
	if len(nodes) != 1 {
		t.Fatalf("%s: %d %s, want one", name, len(nodes), what)
	}
	return nodes[0]
}

// TC-1082: in every HTML export, the markers of what did not fully run stay
// visible with their counts outside any closed fold, and the reading guidance
// is in closed one-line folds whose summary names it.
func TestExportKeepsLimitMarkersVisibleAndFoldsGuidance(t *testing.T) {
	sectionGuides := map[string]bool{}
	for _, key := range guideLabelKeys {
		sectionGuides[Korean.Label(key)] = true
	}
	for _, v := range exportVariants(t) {
		l, r, page := Korean, v.r, v.page
		if r.Status == StatusCompleted || len(r.Gaps) == 0 {
			t.Fatalf("%s: the example has no limit to show", v.name)
		}
		// The run's end state: the badge and the status sentence.
		verdict := mustOne(t, v.name, "verdict", page.byClass("report-verdict"))
		if !verdict.visible() || !strings.Contains(verdict.textContent(), lab(l, "report.status", r.Status)) {
			t.Errorf("%s: the run state %q is not in view", v.name, r.Status)
		}
		status := page.all(func(x *pageNode) bool { return x.hasClass("report-hero-note") && x.attrs["role"] == "status" })
		if len(status) != 1 || !status[0].visible() {
			t.Errorf("%s: the status sentence is not in view", v.name)
		}
		if !r.Export.IncludeCode && !slices.ContainsFunc(page.byClass("report-hero-note"), func(x *pageNode) bool {
			return x.visible() && x.textContent() == l.Label("opening.code_free")
		}) {
			t.Errorf("%s: the code-free note is not in view", v.name)
		}
		// The gap count beside the title.
		gaps := mustOne(t, v.name, "gap count", page.all(func(x *pageNode) bool { return x.attrs["data-keyfact"] == "gaps" }))
		if !gaps.visible() || gaps.textContent() != strconv.Itoa(shownGaps(r)) || !gaps.parent.hasClass("kf-warn") {
			t.Errorf("%s: gap count %q in view=%v, want %d with the warning mark", v.name, gaps.textContent(), gaps.visible(), shownGaps(r))
		}
		// The coverage limits: one line with the count of stored limit notes
		// and the first of them; the whole text folds, the link to the status
		// table does not.
		note := mustOne(t, v.name, "coverage note", page.byClass("report-coverage-note"))
		count := mustOne(t, v.name, "coverage count", note.byClass("rcn-count"))
		if want := tf(l, "actions.coverage_count", len(r.opening().Coverage)); !count.visible() || count.textContent() != want {
			t.Errorf("%s: coverage count %q (in view %v), want %q", v.name, count.textContent(), count.visible(), want)
		}
		if first := mustOne(t, v.name, "first limit", note.byClass("rcn-first")); !first.visible() || first.textContent() == "" {
			t.Errorf("%s: the first limit is not in view", v.name)
		}
		if links := note.all(func(x *pageNode) bool { return x.tag == "a" && x.attrs["href"] == "#coverage" }); len(links) != 1 || !links[0].visible() {
			t.Errorf("%s: the link to the status table is folded", v.name)
		}
		// The table of what each part did: every state badge in view.
		table := mustOne(t, v.name, "status table", page.byClass("report-overview-results"))
		badges := table.byClass("report-status-badge")
		if len(badges) == 0 {
			t.Errorf("%s: the status table has no state", v.name)
		}
		for _, b := range badges {
			if !b.visible() {
				t.Errorf("%s: state %q is folded", v.name, b.textContent())
			}
		}
		// Each analysis section opens with a visible state line: the stage
		// line (performed, partial, failed) where the section draws one, the
		// result line of static analysis and code review otherwise.
		for _, st := range []struct {
			id    string
			stage *SectionStage
		}{
			{SectionEnvironment, stageOf(r.Environment)}, {SectionDocuments, stageOf(r.Documents)},
			{SectionStaticAnalysis, nil}, {SectionMetrics, stageOf(r.Metrics)},
			{SectionSecrets, stageOf(r.Secrets)}, {SectionCodeReview, nil},
		} {
			section := page.byID(st.id)
			if section == nil {
				t.Fatalf("%s: no section %s", v.name, st.id)
			}
			paras := section.all(func(x *pageNode) bool { return x.tag == "p" })
			if len(paras) == 0 || !paras[0].visible() || paras[0].textContent() == "" {
				t.Errorf("%s: section %s does not open with a visible line", v.name, st.id)
				continue
			}
			// A graded revision opens an area's section with the area's
			// stored counts; its stage line follows.
			stage := paras[0]
			if r.Summary.Areas != nil && (st.id == SectionMetrics || st.id == SectionSecrets) && len(paras) > 1 {
				stage = paras[1]
			}
			if st.stage != nil && stage.textContent() != stageLine(l, *st.stage) {
				t.Errorf("%s: section %s opens with %q, not its stage line %q", v.name, st.id, stage.textContent(), stageLine(l, *st.stage))
			}
		}
		// The gap section's lead (a gap is unknown, not zero) and at least
		// its first rows.
		gapSection := page.byID(SectionGaps)
		if gapSection == nil || !slices.ContainsFunc(gapSection.all(func(x *pageNode) bool { return x.tag == "p" }), func(p *pageNode) bool {
			return p.visible() && p.textContent() == l.Label("gaps.lead")
		}) || !slices.ContainsFunc(gapSection.all(func(x *pageNode) bool { return x.tag == "td" }), (*pageNode).visible) {
			t.Errorf("%s: the gap section is folded", v.name)
		}

		// Guidance: the report's reading guide is one closed fold named with
		// its paragraph count; the section guides likewise.
		guide := mustOne(t, v.name, "reading guide", page.byClass("export-reading-guide"))
		if _, open := guide.attrs["open"]; open || guide.tag != "details" || guide.summary() == nil ||
			guide.summary().textContent() != tf(l, "export.reading_guide", len(l.GuideLines)) {
			t.Errorf("%s: the reading guide is not a closed fold named with its count", v.name)
		}
		paragraphs := page.all(func(x *pageNode) bool { return x.tag == "p" })
		for _, line := range l.GuideLines {
			for _, p := range paragraphs {
				if p.textContent() == strings.Join(strings.Fields(line), " ") && p.closedFold() != guide {
					t.Errorf("%s: reading guide paragraph %q is outside its fold", v.name, line)
				}
			}
		}
		folded := 0
		for _, p := range paragraphs {
			text := p.textContent()
			if !sectionGuides[text] && !(text == l.Label("appendix.lead")) {
				continue
			}
			fold := p.closedFold()
			if fold == nil || !fold.hasClass("export-guide") || fold.summary() == nil ||
				!strings.HasPrefix(fold.summary().textContent(), strings.TrimSuffix(tf(l, "export.section_guide", 0), " 0개")) {
				t.Errorf("%s: guide paragraph %q is not in a named closed fold", v.name, text)
			}
			folded++
		}
		if folded == 0 {
			t.Errorf("%s: no section guide paragraph found", v.name)
		}
	}
}

func stageOf[S interface {
	*EnvironmentSection | *DocumentsSection | *StaticAnalysisSection | *MetricsSection | *SecretsSection | *CodeReviewSection
}](s S) *SectionStage {
	switch x := any(s).(type) {
	case *EnvironmentSection:
		if x != nil {
			return &x.Stage
		}
	case *DocumentsSection:
		if x != nil {
			return &x.Stage
		}
	case *StaticAnalysisSection:
		if x != nil {
			return &x.Stage
		}
	case *MetricsSection:
		if x != nil {
			return &x.Stage
		}
	case *SecretsSection:
		if x != nil {
			return &x.Stage
		}
	case *CodeReviewSection:
		if x != nil {
			return &x.Stage
		}
	}
	return nil
}

// TC-1083: the page reads result, process, limits: the counts beside the
// title, then the items to check first, then the list of every finding, then
// the analysis sections, and the gap section and the run records after
// them. The one-line coverage limit may sit next to the result, before the
// items to check first.
func TestExportOrderIsResultThenProcessThenLimits(t *testing.T) {
	for _, v := range exportVariants(t) {
		page := v.page
		pos := func(what string, n *pageNode) int {
			if n == nil {
				t.Fatalf("%s: no %s", v.name, what)
			}
			return n.order
		}
		facts := pos("key facts", mustOne(t, v.name, "key facts", page.byClass("report-keyfacts")))
		actions := pos("actions heading", page.byID("actions-heading"))
		index := pos("finding list", mustOne(t, v.name, "finding list", page.byClass("report-finding-index")))
		overview := page.byID("overview")
		if !slices.Contains(overview.byClass("report-finding-index"), page.byClass("report-finding-index")[0]) {
			t.Errorf("%s: the finding list is not in the overview", v.name)
		}
		firstSection := pos("environment section", page.byID(SectionEnvironment))
		gaps := pos("gap section", page.byID(SectionGaps))
		appendix := pos("run records", page.byID("appendix"))
		coverage := pos("coverage note", mustOne(t, v.name, "coverage note", page.byClass("report-coverage-note")))
		if !(facts < actions && actions < index && index < firstSection && firstSection < gaps && firstSection < appendix) {
			t.Errorf("%s: order key facts %d, actions %d, finding list %d, sections %d, gaps %d, run records %d",
				v.name, facts, actions, index, firstSection, gaps, appendix)
		}
		if !(facts < coverage && coverage < actions) {
			t.Errorf("%s: the coverage line %d is not between the key facts %d and the actions %d", v.name, coverage, facts, actions)
		}
	}
}

// TC-1084: the numbers beside the title and the finding list come from the
// structured findings and gaps: findings not refuted, each severity, refuted
// and gaps, and one row per finding, the most severe first. A report without
// gaps shows a plain zero, not a pass, and an unknown severity has its own
// count.
func TestExportCountsComeFromTheReportData(t *testing.T) {
	check := func(name string, r Report, page *pageNode) {
		t.Helper()
		if r.Summary.Areas != nil {
			checkGradedExport(t, name, r, page)
			return
		}
		open, refuted, bySeverity := 0, 0, map[string]int{}
		for _, f := range r.Findings {
			if f.Validation == ValidationRefuted {
				refuted++
				continue
			}
			open++
			bySeverity[f.Severity]++
		}
		facts := map[string]string{}
		for _, dd := range page.all(func(x *pageNode) bool { return x.attrs["data-keyfact"] != "" }) {
			if !dd.visible() {
				t.Errorf("%s: key fact %s is folded", name, dd.attrs["data-keyfact"])
			}
			facts[dd.attrs["data-keyfact"]] = dd.textContent()
		}
		want := map[string]string{"findings": strconv.Itoa(open), "gaps": strconv.Itoa(len(r.Gaps))}
		if refuted > 0 {
			want["refuted"] = strconv.Itoa(refuted)
		}
		for severity, n := range bySeverity {
			if slices.Contains(keyFactSeverities, severity) {
				want["severity."+severity] = strconv.Itoa(n)
			} else {
				want["severity"] = strconv.Itoa(n + atoi(want["severity"]))
			}
		}
		if fmt.Sprint(facts) != fmt.Sprint(want) {
			t.Errorf("%s: key facts %v, want %v", name, facts, want)
		}
		index := page.byClass("report-finding-index")
		if len(r.Findings) == 0 {
			if len(index) != 0 {
				t.Errorf("%s: a finding list without findings", name)
			}
			return
		}
		rows := index[0].all(func(x *pageNode) bool { return x.tag == "li" })
		if len(rows) != len(r.Findings) {
			t.Fatalf("%s: %d rows for %d findings", name, len(rows), len(r.Findings))
		}
		heading := tf(Korean, "keyfacts.index", open)
		if refuted > 0 {
			heading += tf(Korean, "keyfacts.index_refuted", refuted)
		}
		if got := mustOne(t, name, "list heading", index[0].all(func(x *pageNode) bool { return x.tag == "h3" })).textContent(); got != heading {
			t.Errorf("%s: list heading %q, want %q", name, got, heading)
		}
		for i, row := range rows {
			if !row.visible() {
				t.Errorf("%s: row %d is folded", name, i)
			}
			if i > 0 && sevRank(row.attrs["data-severity"]) > sevRank(rows[i-1].attrs["data-severity"]) {
				t.Errorf("%s: row %d is more severe than the row above it", name, i)
			}
		}
		for _, f := range r.Findings {
			title := findingDisplayTitle(Korean, r, f)
			if !slices.ContainsFunc(rows, func(row *pageNode) bool {
				return row.attrs["data-severity"] == f.Severity && mustOne(t, name, "title", row.byClass("fi-title")).textContent() == strings.Join(strings.Fields(title), " ") &&
					strings.Contains(row.textContent(), lab(Korean, "validation", f.Validation))
			}) {
				t.Errorf("%s: finding %s has no row with its severity, title and validation", name, f.ID)
			}
		}
	}
	for _, v := range exportVariants(t) {
		check(v.name, v.r, v.page)
	}
	// Change the data: one more critical finding, one of unknown severity,
	// every finding refuted but those two, and no gap, in a revision of a
	// builder before the area counts.
	r := storedExample(t, "../../examples/report.json")
	atBuilder(&r, strconv.Itoa(ResultGradeSince-1))
	extra := r.Findings[0]
	extra.ID, extra.Title, extra.Severity, extra.Validation = "export-critical", "치명적인 추가 발견", "critical", ValidationSupported
	odd := extra
	odd.ID, odd.Title, odd.Severity = "export-odd", "심각도를 모르는 발견", "unusual"
	for i := range r.Findings {
		r.Findings[i].Validation = ValidationRefuted
	}
	r.Findings = append(r.Findings, extra, odd)
	r.Gaps = nil
	for _, detail := range []string{DetailSummary, DetailFull} {
		page, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		p := parsePage(t, string(page))
		check("changed data "+detail, r, p)
		gaps := mustOne(t, detail, "gap count", p.all(func(x *pageNode) bool { return x.attrs["data-keyfact"] == "gaps" }))
		if gaps.textContent() != "0" || gaps.parent.hasClass("kf-warn") {
			t.Errorf("%s: zero gaps drawn as %q with the warning mark %v", detail, gaps.textContent(), gaps.parent.hasClass("kf-warn"))
		}
		if first := p.byClass("report-finding-index")[0].all(func(x *pageNode) bool { return x.tag == "li" })[0]; first.attrs["data-severity"] != "critical" {
			t.Errorf("%s: the critical finding is not first", detail)
		}
	}
}

// shownGaps is the gap count beside the title: the stored one from builder
// 36 (TC-1260), the report's gap list before.
func shownGaps(r Report) int {
	if a := r.Summary.Areas; a != nil {
		return a.Gaps
	}
	return len(r.Gaps)
}

// checkGradedExport (TC-1252): from builder 36 the numbers beside the title are the
// stored area counts and the gaps, the reference count folds its reasons,
// the list's open rows are the default list, the most severe first, and
// every finding has a row (the reference and judged ones folded). An AI
// review that did not run shows a dash, not 0 (TC-1258).
func checkGradedExport(t *testing.T, name string, r Report, page *pageNode) {
	t.Helper()
	a := *r.Summary.Areas
	want := map[string]string{"gaps": strconv.Itoa(a.Gaps), "reference": strconv.Itoa(a.Reference)}
	for _, area := range Areas {
		want["area."+area] = strconv.Itoa(a.Of(area))
		if area == AreaCodeReview && !AIReviewRan(r) {
			want["area."+area] = "—"
		}
	}
	for code, n := range a.ByReason {
		want["reference."+code] = strconv.Itoa(n)
	}
	facts := map[string]string{}
	for _, dd := range page.all(func(x *pageNode) bool { return x.attrs["data-keyfact"] != "" }) {
		key := dd.attrs["data-keyfact"]
		if !strings.HasPrefix(key, "reference.") && !dd.visible() {
			t.Errorf("%s: key fact %s is folded", name, key)
		}
		facts[key] = dd.textContent()
	}
	if fmt.Sprint(facts) != fmt.Sprint(want) {
		t.Errorf("%s: key facts %v, want %v", name, facts, want)
	}
	index := page.byClass("report-finding-index")
	if len(r.Findings) == 0 {
		if len(index) != 0 {
			t.Errorf("%s: a finding list without findings", name)
		}
		return
	}
	// A row's folded places are a list of their own, not rows.
	rows := index[0].all(func(x *pageNode) bool {
		return x.tag == "li" && x.parent != nil && x.parent.parent != nil && x.parent.parent.attrs["class"] != "fi-places"
	})
	if len(rows) != len(r.Findings) {
		t.Fatalf("%s: %d rows for %d findings", name, len(rows), len(r.Findings))
	}
	ai := aiFindings(r)
	var open []*pageNode
	for _, row := range rows {
		if row.visible() {
			open = append(open, row)
		}
	}
	defaults := 0
	for _, f := range r.Findings {
		if f.Reference == "" && !hiddenDisposition[f.Disposition] {
			defaults++
		}
	}
	if len(open) != defaults {
		t.Errorf("%s: %d open rows for %d findings on the default list", name, len(open), defaults)
	}
	if got := mustOne(t, name, "list heading", index[0].all(func(x *pageNode) bool { return x.tag == "h3" })).textContent(); got != tf(Korean, "keyfacts.index_default", defaults) {
		t.Errorf("%s: list heading %q", name, got)
	}
	for i := 1; i < len(open); i++ {
		if sevRank(open[i].attrs["data-severity"]) > sevRank(open[i-1].attrs["data-severity"]) {
			t.Errorf("%s: row %d is more severe than the row above it", name, i)
		}
	}
	for _, f := range r.Findings {
		title := strings.Join(strings.Fields(findingDisplayTitle(Korean, r, f)), " ")
		if !slices.ContainsFunc(rows, func(row *pageNode) bool {
			return row.attrs["data-severity"] == f.Severity && mustOne(t, name, "title", row.byClass("fi-title")).textContent() == title &&
				len(row.byClass("fi-ai")) == map[bool]int{true: 1}[ai[f.ID]] &&
				(!ai[f.ID] || strings.Contains(row.textContent(), lab(Korean, "validation", f.Validation)))
		}) {
			t.Errorf("%s: finding %s has no row with its severity, title, AI mark and validation", name, f.ID)
		}
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// TC-1086: every row of the finding list that links somewhere links to an
// element of the same page, and a row links whenever its finding has its own
// anchor there; text from the analysed project is escaped in the list.
func TestExportFindingListLinksAndEscapes(t *testing.T) {
	for _, v := range exportVariants(t) {
		ids := map[string]bool{}
		v.page.walk(func(x *pageNode) {
			if id := x.attrs["id"]; id != "" {
				ids[id] = true
			}
		})
		index := mustOne(t, v.name, "finding list", v.page.byClass("report-finding-index"))
		linked := 0
		for _, a := range index.all(func(x *pageNode) bool { return x.tag == "a" }) {
			target, ok := strings.CutPrefix(a.attrs["href"], "#")
			if !ok || !ids[target] {
				t.Errorf("%s: the row %q links to %q, not an element of this page", v.name, a.textContent(), a.attrs["href"])
			}
			linked++
		}
		own := 0
		for _, f := range v.r.Findings {
			if ids[f.ID] {
				own++
			}
		}
		if linked != own {
			t.Errorf("%s: %d linked rows, %d findings with their own anchor", v.name, linked, own)
		}
	}
	r := storedExample(t, "../../examples/report.json")
	r.Findings[0].Title = `<script>alert(1)</script> & "quoted"`
	r.Findings[0].ObservationIDs = nil
	r.Findings[0].Locations[0].Path = `dir/<img src=x>.go`
	page, err := RenderHTMLAt(r, "0", Korean, DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), "<script>alert(1)") || strings.Contains(string(page), "<img src=x>") {
		t.Fatal("the finding list writes project text as markup")
	}
	p := parsePage(t, string(page))
	if !slices.ContainsFunc(p.byClass("fi-title"), func(x *pageNode) bool { return x.textContent() == `<script>alert(1)</script> & "quoted"` }) {
		t.Fatal("the escaped title is not in the finding list")
	}
}

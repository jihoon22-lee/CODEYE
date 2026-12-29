package report

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Check actual attributes, not CSS selectors such as [href="#overview"]
// shared with layouts that contain other sections. A link must identify
// exactly one element.
func checkInPageLinks(t *testing.T, html []byte) {
	t.Helper()
	page := parsePage(t, string(html))
	ids := map[string]int{}
	var targets []string
	page.walk(func(node *pageNode) {
		if id := node.attrs["id"]; id != "" {
			ids[id]++
		}
		if id, ok := strings.CutPrefix(node.attrs["href"], "#"); ok && id != "" {
			targets = append(targets, id)
		}
	})
	for _, id := range targets {
		if ids[id] != 1 {
			t.Fatalf("link to #%s has %d targets", id, ids[id])
		}
	}
}

// The summary layout (docs/REPORT.md#내보내기-상세도) of the stored
// examples: sections in reading order, no format errors, every in-page
// link has its target, and the full level is the sectioned layout as it was.
func TestSummaryLayout(t *testing.T) {
	for _, path := range []string{"../../examples/report.json", "../../examples/report-slices.json"} {
		t.Run(path, func(t *testing.T) {
			r := storedExample(t, path)
			d := strings.Repeat("0", 64)
			md := string(RenderMarkdownAt(r, d, Korean, DetailSummary))
			html, err := RenderHTMLAt(r, d, Korean, DetailSummary)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(md, "%!") || bytes.Contains(html, []byte("%!")) {
				t.Fatal("format error")
			}
			checkInPageLinks(t, html)
			checkTableWidths(t, md)
			var at []int
			for _, k := range append([]string{"overview"}, SectionKeys...) {
				at = append(at, strings.Index(md, "## "+mdText(Korean.Label("section."+k))+"\n"))
			}
			for i := range at {
				if at[i] < 0 || (i > 0 && at[i] < at[i-1]) {
					t.Fatalf("section order %v", at)
				}
			}
			if strings.Contains(strings.SplitN(md, "## ", 2)[0], r.RunID) {
				t.Fatal("technical identifiers in report header")
			}
			full := RenderMarkdownAt(r, d, Korean, DetailFull)
			checkTableWidths(t, string(full))
			if !bytes.Equal(full, RenderMarkdown(r, d, Korean)) {
				t.Fatal("full level differs from the sectioned layout")
			}
			fullHTML, err := RenderHTMLAt(r, d, Korean, DetailFull)
			if err != nil {
				t.Fatal(err)
			}
			checkInPageLinks(t, fullHTML)
		})
	}
}

// checkTableWidths fails when a Markdown table row has another number of
// cells than its header.
func checkTableWidths(t *testing.T, md string) {
	t.Helper()
	width := 0
	for _, line := range strings.Split(md, "\n") {
		if !strings.HasPrefix(line, "|") {
			width = 0
			continue
		}
		n := strings.Count(strings.ReplaceAll(line, `\|`, ""), "|")
		if width == 0 {
			width = n
		} else if n != width {
			t.Fatalf("table row of %d cells under a header of %d: %s", n-1, width-1, line)
		}
	}
}

// A builder 8 ledger shows each module's class and the secondary files left
// out within the ceiling, so that every row adds up to its eligible files;
// the summary's sum row of the secondary modules does too.
func TestLedgerRowsShowSecondaryFiles(t *testing.T) {
	r := storedExample(t, "../../examples/report-slices.json")
	m := &r.CodeReview.Ledger.Modules[1]
	// Display the go:store row as a secondary module with its own counts.
	m.Class, m.FilesSecondary, m.FilesSecondarySent = "secondary", m.FilesEligible, m.FilesSentToModel
	m.FilesSecondaryNotReached, m.FilesBudgetExhausted = m.FilesBudgetExhausted, 0
	d := strings.Repeat("0", 64)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := string(RenderMarkdownAt(r, d, Korean, detail))
		checkTableWidths(t, md)
		row := "| `go:store` | " + Korean.Label("class.secondary") + " | "
		if detail == DetailSummary {
			row = "| " + mdText(tf(Korean, "summary.ledger_secondary_modules", 1)) + " | " + Korean.Label("class.secondary") + " | "
		}
		i := strings.Index(md, row)
		if i < 0 {
			t.Fatalf("%s: no secondary ledger row", detail)
		}
		line := md[i : i+strings.Index(md[i:], "\n")]
		want := []int{m.FilesBudgetExhausted, m.FilesNotPlanned, m.FilesSecondaryNotReached, m.FilesNotSent, m.FilesWithCompletedReview}
		var cells []string
		for _, n := range want {
			cells = append(cells, strconv.Itoa(n))
		}
		if !strings.HasSuffix(line, " | "+strings.Join(cells, " | ")+" |") {
			t.Fatalf("%s: secondary row %s", detail, line)
		}
	}
}

// Rule groups count every diagnostic once: per language the group counts add
// up to the diagnostics that are neither suppressed nor metrics, and the
// locations a row shows plus its "외 N곳" equal its count.
func TestSummaryStaticGroupsAddUp(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	v := newSecView(r, "0", Korean)
	obs := map[string]Observation{}
	for _, o := range r.Observations {
		obs[o.ID] = o
	}
	total := 0
	for _, lang := range r.StaticAnalysis.Languages {
		want := 0
		for _, x := range lang.Tools {
			if optText(x.Purpose, PurposeDiagnostics) != PurposeDiagnostics {
				continue
			}
			for _, id := range x.ObservationIDs {
				if o := obs[id]; !o.Suppressed && o.Metric == nil {
					want++
				}
			}
		}
		got := 0
		for _, g := range v.staticGroups(lang, obs, nil) {
			got += g.Count
			if len(g.Primary)+len(g.Secondary) != g.Count {
				t.Fatalf("group %+v", g)
			}
		}
		if got != want {
			t.Fatalf("groups %d diagnostics %d", got, want)
		}
		total += got
	}
	if total == 0 {
		t.Fatal("example without diagnostics")
	}
	// placesText: shown plus "외 N곳" is the count.
	more := regexp.MustCompile(`외 (\d+)곳`)
	for _, c := range []struct{ primary, secondary int }{{0, 0}, {3, 2}, {7, 0}, {0, 9}, {2, 30}, {6, 6}} {
		var p, s []string
		for i := range c.primary {
			p = append(p, "a/p"+strconv.Itoa(i)+".go:1")
		}
		for i := range c.secondary {
			s = append(s, "fixtures/s"+strconv.Itoa(i)+".go:1")
		}
		text := placesText(Korean, p, s)
		shown := 0
		if text != "" {
			shown = strings.Count(more.ReplaceAllString(text, ""), ".go:1")
		}
		rest := 0
		if m := more.FindStringSubmatch(text); m != nil {
			rest, _ = strconv.Atoi(m[1])
		}
		if shown+rest != c.primary+c.secondary || (c.primary > 0 && c.primary+c.secondary > summaryShown && strings.Contains(strings.Split(text, " 외 ")[0], "fixtures/")) {
			t.Fatalf("%+v: %q", c, text)
		}
	}
}

func TestRegularStaticOutcomeExcludesMeasurementsAndSecretScans(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	// The results row of a revision before builder 36 counts tasks; a graded
	// row is the area's stored count (TestOneNumberPerArea).
	atBuilder(&r, "35")
	r.StaticAnalysis.Stage.Tasks, r.StaticAnalysis.Stage.Succeeded = 122, 76
	tools := make([]StaticTool, 0, 122)
	for n := range 119 {
		tool := StaticTool{TaskKey: "testdiagnostic.m" + strconv.Itoa(n), TaskStatus: "unsupported", Result: "not_in_result_manifest"}
		if n < 73 {
			tool.TaskStatus, tool.Result = "succeeded", DiscoveryAccepted
		}
		tools = append(tools, tool)
	}
	for _, key := range []string{"lizard", "jscpd", "gitleaks"} {
		// Legacy specialized rows may only identify their purpose by task key.
		tools = append(tools, StaticTool{TaskKey: key, TaskStatus: "succeeded", Result: DiscoveryAccepted})
	}
	r.StaticAnalysis.Languages = []StaticLanguage{{Tools: tools}}
	r.Metrics.TaskKeys = []string{"lizard", "jscpd"}
	r.Secrets.TaskKeys = []string{"gitleaks"}
	for _, level := range []string{DetailSummary, DetailFull} {
		body, err := RenderHTMLAt(r, "digest", Korean, level)
		if err != nil {
			t.Fatal(err)
		}
		md := RenderMarkdownAt(r, "digest", Korean, level)
		numberSpan := regexp.MustCompile(`<span class="report-result-number">([0-9/.,]+)</span>`)
		for _, contents := range [][]byte{numberSpan.ReplaceAll(body, []byte("$1")), md} {
			if bytes.Count(contents, []byte("결과 확보 73/119개 작업")) != 2 ||
				bytes.Contains(contents, []byte("작업 122개")) {
				t.Fatalf("%s did not give regular diagnostics the same summary and headline", level)
			}
		}
	}
}

func TestStaticGroupOrderRespectsSeverityThenMainSource(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	v := newSecView(r, "digest", Korean)
	tools := []StaticTool{
		{TaskKey: "go-vet", ObservationIDs: []string{"fixture-low", "fixture-high"}},
		{TaskKey: "staticcheck", ObservationIDs: []string{"main-low"}},
	}
	observation := func(id, path, severity string) Observation {
		return Observation{ID: id, RuleID: id, RawSeverity: &severity, EvidenceState: EvidenceVerified,
			Location: &ObservationLocation{Path: path, StartLine: 5, EndLine: 5}}
	}
	obs := map[string]Observation{
		"fixture-low":  observation("fixture-low", "fixtures/a.go", "low"),
		"fixture-high": observation("fixture-high", "fixtures/b.go", "high"),
		"main-low":     observation("main-low", "internal/report/a.go", "low"),
	}
	groups := v.staticGroups(StaticLanguage{Tools: tools}, obs, nil)
	for i, want := range []string{"fixture-high", "main-low", "fixture-low"} {
		if groups[i].Rule != want {
			t.Fatalf("group %d was %s, wanted %s", i, groups[i].Rule, want)
		}
	}
}

// The summary takes the one-line description from the projected message: a
// code-free export shows the omission label, never the tool text.
func TestSummaryCodeFreeKeepsMessagesOut(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	p := Project(r, false)
	md := string(RenderMarkdownAt(p, "0", Korean, DetailSummary))
	for _, o := range r.Observations {
		if o.RawMessage != nil && len(*o.RawMessage) > 12 && strings.Contains(md, mdText(cutLine(*o.RawMessage, summaryMessageRunes))) {
			t.Fatalf("code-free summary shows tool text %q", *o.RawMessage)
		}
	}
}

// A documented mismatch can need attention even when no defect candidate was
// proposed. A comparison still awaiting evidence also affects the verdict.
func TestContractDivergenceInVerdict(t *testing.T) {
	r := Report{Status: StatusCompleted, Coverage: Coverage{AIReview: AIReview{Status: AIReviewPerformed}}}
	for _, tc := range []struct{ comparison, want string }{{"match", VerdictNoActionable}, {"unknown", VerdictInconclusive}, {"partial", VerdictAttention}, {"mismatch", VerdictAttention}} {
		r.Documents = &DocumentsSection{Comparisons: []DocComparison{{Status: tc.comparison}}}
		if got := reportVerdict(r); got != tc.want {
			t.Fatalf("comparison %s: %s", tc.comparison, got)
		}
	}
}

// Backticks in a repository document must not close the Markdown export's
// code block and turn the rest of the excerpt into page markup.
func TestSnapshotMarkdownFence(t *testing.T) {
	var lines []string
	text := "~~~\n````\n<img src='https://invalid.test'>"
	mdCitations(func(parts ...string) { lines = append(lines, strings.Join(parts, "")) }, []sourceCitation{{Location: "README.md:3", Text: text}})
	if len(lines) != 6 || lines[2] != "`````" || lines[3] != text || lines[4] != lines[2] {
		t.Fatalf("unexpected code block: %q", lines)
	}
}

package report

import (
	"html/template"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExportGuideParagraphs(t *testing.T) {
	labels := map[string]string{"static.lead": "lead", "measurement.meaning.rate": "rate", "unrelated": "data"}
	v := secView{view: view{L: Locale{Labels: labels}}}
	guides := v.GuideLabels()
	part := splitGuide(guides, []string{"data", "lead", "middle", "rate", "tail"})
	if !slices.Equal(part.Before, []string{"data"}) || !slices.Equal(part.Guide, []string{"lead", "rate"}) ||
		!slices.Equal(part.After, []string{"middle", "tail"}) {
		t.Fatalf("unexpected paragraph order: %+v", part)
	}
	other := splitGuide(secView{}.GuideLabels(), []string{"lead", "rate"})
	if !slices.Equal(other.Before, []string{"lead", "rate"}) || len(other.Guide)+len(other.After) != 0 {
		t.Fatalf("guide labels leaked across translations: %+v", other)
	}
}

func TestExportPlainCells(t *testing.T) {
	table := secTable{Rows: [][]secCell{{txt("name")}, {{Code: true, Text: "<sample>"}}}}
	if !table.HTMLRows().Plain {
		t.Fatal("plain text and code should use simple cells")
	}
	table.TestResults = true
	if table.HTMLRows().Plain {
		t.Fatal("test results must keep labels and path segments")
	}
	table.TestResults = false
	for _, c := range []secCell{{Anchor: "project"}, {URL: "https://example.org"}, {Note: "details"}} {
		table.Rows[1][0] = c
		if table.HTMLRows().Plain {
			t.Fatalf("would omit cell details: %+v", c)
		}
	}
}

// Check the two cell writers against an ordinary text-context action.
// This includes characters HTML escapes differently from Markdown.
func TestTextCellsMatchTemplate(t *testing.T) {
	const reference = `{{range .}}<td>{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}</td>{{end}}`
	standard := template.Must(template.New("reference").Parse(reference))
	render := template.Must(template.New("row").Funcs(htmlFuncs).Parse(htmlTextCells + `<tr>{{template "text-cells" (plainCells .)}}</tr>`))
	var chars strings.Builder
	for i := 0; i < 128; i++ {
		chars.WriteByte(byte(i))
	}
	for _, tc := range []struct {
		name    string
		row     []secCell
		compact bool
	}{
		{"empty", nil, false},
		{"code and text", []secCell{code("한글 + <b>text</b>"), txt("일반 글자"), code(""), txt("")}, true},
		{"characters", []secCell{code(chars.String()), txt(chars.String()), txt("𝄞 🦉 + &#43;")}, true},
		{"wide", []secCell{code(strings.Repeat("한글+<", 8300)), txt("end")}, false},
		{"many", []secCell{txt(strings.Repeat("x", 21000)), txt(strings.Repeat("y", 21000))}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := plainCellsHTML(tc.row).Compact != ""; got != tc.compact {
				t.Fatalf("compact=%t", got)
			}
			var want, got strings.Builder
			if err := standard.Execute(&want, tc.row); err != nil {
				t.Fatal(err)
			}
			if err := render.Execute(&got, tc.row); err != nil {
				t.Fatal(err)
			}
			if got.String() != "<tr>"+want.String()+"</tr>" {
				t.Fatal("text values or markup changed")
			}
		})
	}
}

func TestCellTextKeepsCharacterBoundaries(t *testing.T) {
	text := strings.Repeat("a", (16<<10)-1) + "🦉<+>" + strings.Repeat("한글", 1<<14)
	var got strings.Builder
	for piece := range cellText(text) {
		if !utf8.ValidString(piece) || len(piece) > (16<<10)+utf8.UTFMax-1 {
			t.Fatalf("invalid chunk of length %d", len(piece))
		}
		got.WriteString(piece)
	}
	if got.String() != text {
		t.Fatal("lost a character")
	}
	calls := 0
	cellText(text)(func(piece string) bool { calls++; return false })
	if calls != 1 {
		t.Fatalf("continued to write after stop: %d chunks", calls)
	}
}

func TestAppendixCellsPreserveStreamLabelsAndValues(t *testing.T) {
	decoder, key, output := "json+v2", "build#1", "stdout+1"
	exit := 9
	e := Execution{ID: "compile", Status: "failed", Cleanup: "confirmed", ExitCode: &exit, Argv: []string{"compile", "a+b"}, Cwd: "src", StdoutArtifactID: &output, StdoutTruncated: true}
	a := Artifact{ID: output, TaskKey: &key, Role: "stdout", MediaType: "text/plain", SHA256: "digest", SizeBytes: 1 << 36, Decoder: &decoder}
	for _, tc := range []struct {
		got  htmlCells
		want []secCell
	}{
		{executionCells(e), []secCell{code("compile"), code("failed"), txt("9"), code("confirmed"), code("compile a+b"), code("src"), code("stdout+1 (truncated)"), code("-")}},
		{artifactCells(a), []secCell{code(output), code(key), code("stdout"), code("text/plain"), code("digest"), txt("68719476736"), code(decoder)}},
		{executionCells(Execution{}), []secCell{code(""), code(""), txt("없음"), code(""), code(""), code(""), code("-"), code("-")}},
		{artifactCells(Artifact{}), []secCell{code(""), code("-"), code(""), code(""), code(""), txt("0"), code("-")}},
	} {
		if tc.got.Large != nil || tc.got.Compact != plainCellsHTML(tc.want).Compact {
			t.Fatalf("got %+v, want %+v", tc.got, tc.want)
		}
	}
}

func TestSectionEvidenceUsesContextualCitations(t *testing.T) {
	const source = "https://github.com/example/billing.git"
	sha := strings.Repeat("a", 40)
	for _, mode := range []string{"local", "git", "code-free"} {
		t.Run(mode, func(t *testing.T) {
			r := exampleReport(t)
			if mode != "local" {
				r.Inputs.SourceKind, r.Inputs.CommitSHA, r.Project.Source = "git", &sha, source
			}
			if mode == "code-free" {
				r = Project(r, false)
			}
			for _, detail := range []string{DetailSummary, DetailFull} {
				page, err := RenderHTMLAt(r, "test", Korean, detail)
				if err != nil {
					t.Fatal(err)
				}
				checkInPageLinks(t, page)
				md := string(RenderMarkdownAt(r, "test", Korean, detail))
				for _, section := range []struct {
					key, label, next string
					evidence         []SectionEvidence
				}{
					{SectionEnvironment, "환경", "문서", r.Environment.Evidence},
					{SectionDocuments, "문서", "정적 분석", r.Documents.Evidence},
				} {
					first := `<section id="` + section.key + `" data-section="`
					_, html, ok := strings.Cut(string(page), first)
					if !ok {
						t.Fatalf("%s: section %s missing in HTML", detail, section.key)
					}
					html, _, _ = strings.Cut(html, `<section id="`)
					_, markdown, ok := strings.Cut(md, "\n## "+section.label+"\n")
					if !ok {
						t.Fatalf("%s: section %s missing in Markdown", detail, section.key)
					}
					markdown, _, _ = strings.Cut(markdown, "\n## "+section.next+"\n")
					for _, e := range section.evidence {
						location := sourceRange(e.Path, e.StartLine, e.EndLine)
						if !strings.Contains(html, location) || !strings.Contains(markdown, location) {
							t.Errorf("%s/%s: missing inline citation %q", detail, section.key, location)
						}
						for _, raw := range []string{e.ID, short(e.BlobSHA256)} {
							if strings.Contains(html, raw) || strings.Contains(markdown, raw) {
								t.Errorf("%s/%s: technical evidence data leaked into the section: %q", detail, section.key, raw)
							}
						}
						link := "https://github.com/example/billing/blob/" + sha + "/" + e.Path
						if strings.Contains(html, link) != (mode == "git") {
							t.Errorf("%s/%s: wrong source link visibility for %s", detail, section.key, mode)
						}
					}
					if strings.Contains(html, "근거 ID") || strings.Contains(html, "blob sha256") ||
						(strings.Contains(html, `class="report-excerpt"`) == (mode == "code-free")) {
						t.Errorf("%s/%s: wrong evidence presentation for %s", detail, section.key, mode)
					}
				}
			}
		})
	}
}

func TestUnselectedReviewReasonStaysInDetails(t *testing.T) {
	r := exampleReport(t)
	text := Korean.Code("no_review_scope")
	html, err := RenderHTMLAt(r, "test", Korean, DetailSummary)
	if err != nil {
		t.Fatal(err)
	}
	before, details, ok := strings.Cut(string(html), `<section id="code_review"`)
	if !ok || strings.Contains(before, text) || !strings.Contains(details, text) || strings.Contains(details, "보낼 파일이 남지 않아") {
		t.Fatal("the localized review skip reason must appear only in analysis details")
	}
}

// Compare the complete block with independent text-context actions. The
// template remains responsible for all links, attributes and citations.
func TestCompactListTextAndFallback(t *testing.T) {
	var ascii strings.Builder
	for i := 0; i < 128; i++ {
		ascii.WriteByte(byte(i))
	}
	boundary := strings.Repeat("+", maxCompactHTML-len("<li></li>"))
	for _, tc := range []struct {
		name    string
		items   []secItem
		compact bool
	}{
		{"text", []secItem{{Text: "한글 𝄞 🦉"}, {Label: ascii.String(), Text: "</li> + &#43;", Codes: []string{"<code>", "", ascii.String()}}}, true},
		{"empty strings", []secItem{{}, {Codes: []string{""}}}, true},
		{"limit", []secItem{{Text: boundary}}, true},
		{"text over", []secItem{{Text: boundary + "x"}}, false},
		{"total over", []secItem{{Label: "group"}, {Codes: []string{boundary}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want, got strings.Builder
			for _, item := range tc.items {
				want.WriteString("<li>")
				if err := htmlSectionsTemplate.ExecuteTemplate(&want, "item", item); err != nil {
					t.Fatal(err)
				}
				want.WriteString("</li>")
			}
			fast := plainItemsHTML(tc.items)
			if (fast != "") != tc.compact || tc.compact && string(fast) != want.String() {
				t.Fatal("list text or threshold differs")
			}
			if err := htmlSectionsTemplate.ExecuteTemplate(&got, "part", newPartArgs(Korean, nil, secPart{List: tc.items})); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.String(), "<ul>"+want.String()+"</ul>") {
				t.Fatal("list markup changed")
			}
		})
	}
	for _, other := range []secItem{{Link: "entry"}, {ObservationID: "id"}, {Sources: []sourceCitation{{}}}} {
		if got := plainItemsHTML([]secItem{{Text: "one"}, other}); got != "" {
			t.Fatal("lost an item attribute or citation")
		}
	}
}

func TestCompactTableRowsAndFallback(t *testing.T) {
	const cells = `{{range .}}<td>{{if .Code}}<code>{{.Text}}</code>{{else}}{{.Text}}{{end}}</td>{{end}}`
	standard := template.Must(template.New("expected").Parse(cells))
	boundary := strings.Repeat("+", maxCompactHTML-len("<tr></tr>\n\n")-len("<td><code></code></td>"))
	for _, tc := range []struct {
		name    string
		rows    [][]secCell
		compact bool
	}{
		{"text", [][]secCell{{txt("<tr>한글 + &amp;"), code("a\x00b\n𝄞")}, {}, {txt(""), code("")}}, true},
		{"limit", [][]secCell{{code(boundary)}}, true},
		{"row over", [][]secCell{{code(boundary + "x")}}, false},
		{"large cell", [][]secCell{{txt(strings.Repeat("글자+", 10000))}}, false},
		{"many rows", [][]secCell{{code(boundary)}, {txt("next")}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := secTable{Rows: tc.rows}
			var want, got strings.Builder
			for _, row := range tc.rows {
				want.WriteString("<tr>")
				if err := standard.Execute(&want, row); err != nil {
					t.Fatal(err)
				}
				want.WriteString("</tr>\n\n")
			}
			out := table.HTMLRows()
			if !out.Plain || (out.Compact != "") != tc.compact || tc.compact && string(out.Compact) != want.String() {
				t.Fatal("table text or threshold differs")
			}
			if err := htmlSectionsTemplate.ExecuteTemplate(&got, "part", newPartArgs(Korean, nil, secPart{Table: &table})); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.String(), want.String()+"</table>") {
				t.Fatal("table markup changed")
			}
		})
	}
	for _, table := range []secTable{{TestResults: true}, {Details: []secTableDetail{{ID: "a"}}}, {RowIDs: []string{"one"}}, {ObservationIDs: []string{"a"}}} {
		table.Rows = [][]secCell{{txt("a")}}
		if table.HTMLRows().Compact != "" {
			t.Fatal("compact writer would discard table metadata")
		}
	}
	for _, c := range []secCell{{Anchor: "a"}, {URL: "https://example.org"}, {Note: strings.Repeat("n", maxCompactHTML)}} {
		table := secTable{Rows: [][]secCell{{txt("one")}, {c}}}
		if got := table.HTMLRows(); got.Plain || got.Compact != "" {
			t.Fatal("rich cells cannot use plain writers")
		}
	}
}

// Bypass just the part shortcut to compare the same layout with the
// contextual template. Include combinations that cross the size bound
// only when the heading, table, list and whitespace are counted together.
func TestCompactPartsMatchTemplate(t *testing.T) {
	var chars strings.Builder
	for i := range 128 {
		chars.WriteByte(byte(i))
	}
	text := chars.String() + "제목 + <em> &#43; 🦉"
	boundary := strings.Repeat("+", maxCompactHTML-len("\n\n<p></p>\n\n\n"))
	guides := map[string]bool{"explanation": true}
	table := &secTable{
		Head: []string{text, ""},
		Rows: [][]secCell{{code(text), txt("one")}, {txt(text), code("")}},
	}
	items := []secItem{{Label: text, Text: text, Codes: []string{text, ""}}, {Text: "last"}}
	for _, tc := range []struct {
		name    string
		part    secPart
		compact bool
	}{
		{"empty", secPart{}, true},
		{"text", secPart{Fold: text, Heading: text, Paras: []string{"", text}, ShowEmpty: true, Empty: text}, true},
		{"combined", secPart{Fold: text, Heading: text, Paras: []string{text}, Table: table, List: items}, true},
		{"limit", secPart{Paras: []string{boundary}}, true},
		{"too big", secPart{Paras: []string{boundary + "a"}}, false},
		{"total over", secPart{Heading: strings.Repeat("H", maxCompactHTML-64), Table: table, List: items}, false},
		{"guide", secPart{Paras: []string{"before", "explanation", "after"}}, false},
		{"link", secPart{List: []secItem{{Link: "anchor", Text: text}}}, false},
		{"heading id", secPart{Heading: text, Anchor: "target"}, false},
		{"fold and nested", secPart{Fold: text, Parts: []secPart{{List: items}}}, false},
		{"table metadata", secPart{Table: &secTable{Head: table.Head, Rows: table.Rows, RowIDs: []string{"a", "b"}}}, false},
		{"result labels", secPart{Table: &secTable{Head: table.Head, Rows: table.Rows, TestResults: true}}, false},
		{"metrics", secPart{Table: &secTable{Head: table.Head, Rows: table.Rows, DetailGroup: "metrics-detail"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := newPartArgs(Korean, guides, tc.part)
			if (args.Compact != "") != tc.compact {
				t.Fatal("unexpected writer")
			}
			var got, want strings.Builder
			if err := htmlSectionsTemplate.ExecuteTemplate(&got, "part", args); err != nil {
				t.Fatal(err)
			}
			args.Compact = ""
			if err := htmlSectionsTemplate.ExecuteTemplate(&want, "part", args); err != nil {
				t.Fatal(err)
			}
			if got.String() != want.String() {
				t.Fatalf("different markup: %d / %d bytes", got.Len(), want.Len())
			}
		})
	}
}

func TestCompactPartsLeaveRichContentToTemplate(t *testing.T) {
	for i, p := range []secPart{
		{Model: "model"}, {Reading: &sectionReading{}}, {Workflow: &workflowReadingView{}},
		{Counts: []countRow{{}}}, {Cards: []secCard{{}}}, {Findings: []Finding{{}}},
		{Sources: []sourceCitation{{}}}, {List: []secItem{{Sources: []sourceCitation{{}}}}},
		{Table: &secTable{Rows: [][]secCell{{{URL: "https://example.org"}}}}},
		{Table: &secTable{Rows: [][]secCell{{txt("x")}}, Details: []secTableDetail{{}}}},
	} {
		if plainPartHTML(&p, nil) != "" {
			t.Fatalf("rich part %d", i)
		}
	}
}

// Notes stay after the closing code element, on the same line or a new
// line as in the full template. Oversized notes must not be lost.
func TestCompactTableNoteMarkup(t *testing.T) {
	reference := template.Must(template.New("reference").Parse(`<tr><td><code>{{.Text}}</code>{{if .Below}}<br>{{end}}<small class="report-test-detail">{{.Note}}</small></td></tr>`))
	for _, note := range []string{"<tag> + 한글 & \"literal\"", strings.Repeat("+", maxCompactHTML)} {
		for _, below := range []bool{false, true} {
			c := secCell{Text: "출력 + <code>", Code: true, Note: note}
			table := secTable{Rows: [][]secCell{{c}}, NoteBelow: below}
			out := table.HTMLRows()
			if out.Plain || (out.Compact != "") != (len(note) < maxCompactHTML) {
				t.Fatal("unexpected row mode for note")
			}
			var want, got strings.Builder
			if err := reference.Execute(&want, struct {
				secCell
				Below bool
			}{c, below}); err != nil {
				t.Fatal(err)
			}
			if err := htmlSectionsTemplate.ExecuteTemplate(&got, "part", newPartArgs(Korean, nil, secPart{Table: &table})); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.String(), want.String()+"\n\n</table>") {
				t.Fatal("changed note markup")
			}
		}
	}
}

// Text in a path is escaped like any other text node. Only slash
// boundaries introduce markup, including a leading or trailing slash.
func TestPathTextMatchesTemplate(t *testing.T) {
	standard := template.Must(template.New("old").Parse(`{{range $i, $part := .}}{{if $i}}<wbr>{{end}}{{$part}}{{end}}`))
	for _, s := range []string{"", "file.txt", "/root//", "a/b/한글:29", "a/+/&/'/\"/</>/\x00/𝄞", "a/&amp;///b", strings.Repeat("folder+/", 4096)} {
		var want strings.Builder
		if err := standard.Execute(&want, strings.SplitAfter(s, "/")); err != nil {
			t.Fatal(err)
		}
		if got := string(pathTextHTML(s)); got != want.String() {
			t.Errorf("path %q: got %q, want %q", s, got, want.String())
		}
	}
}

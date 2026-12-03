package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

func omittedEvidence(id, path string, start, end int) Evidence {
	loc := Location{SnapshotID: "snap", Path: path, StartLine: start, EndLine: end}
	return Evidence{ID: id, Kind: "code", Description: "고정 스냅샷의 code 발췌 위치", Location: &loc, BlobSHA256: "sha-" + path}
}

// TC-453: a cited range the excerpt bundle holds no window for gets a stated
// reason, never a silent gap; the model findings take the report's excerpt
// budget first; the report records the limitation.
func TestAttachExcerptsStatesWhyCitedTextIsMissing(t *testing.T) {
	window := func(path string, start, end int) (sourceexcerpt.Key, sourceexcerpt.Excerpt) {
		var lines []string
		for range end - start + 1 {
			lines = append(lines, "x := compute()")
		}
		return sourceexcerpt.Key{Path: path, SHA256: "sha-" + path, Line: start},
			sourceexcerpt.Excerpt{StartLine: start, EndLine: end, Text: strings.Join(lines, "\n")}
	}
	snippets := map[sourceexcerpt.Key][]sourceexcerpt.Excerpt{}
	for _, w := range []struct {
		path       string
		start, end int
	}{{"a.go", 1, 3}, {"tool.go", 7, 7}} {
		k, x := window(w.path, w.start, w.end)
		snippets[k] = append(snippets[k], x)
	}
	secret := "secret.go"
	r := Report{
		Export: Export{IncludeCode: true},
		Findings: []Finding{
			{ID: "fnd_tool", Evidence: []Evidence{omittedEvidence("ev_tool", "tool.go", 7, 7)}},
			{ID: "review_investigate_1", Validation: "supported", Evidence: []Evidence{
				omittedEvidence("ev_a", "a.go", 1, 3),                      // stored
				omittedEvidence("ev_b", "b.go", 40, 44),                    // no window in the bundle
				omittedEvidence("ev_s", secret, 1, 2),                      // withheld by a secret detection
				{ID: "ev_tool_output", Kind: "tool", Description: "도구 출력"}, // not located: no reason
			}},
		},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"review_investigate_1"}}, Documents: &DocumentsSection{}, Environment: &EnvironmentSection{},
	}
	r.Secrets = &SecretsSection{Detections: []SecretDetection{{Path: &secret}}}
	attachExcerpts(&r, snippets, nil, nil, false)

	model := r.Findings[1].Evidence
	if model[0].Excerpt == nil || model[0].ExcerptOmitted != "" {
		t.Errorf("stored citation: excerpt %v, reason %q", model[0].Excerpt, model[0].ExcerptOmitted)
	}
	for i, want := range map[int]string{1: ReasonExcerptNotStored, 2: ReasonExcerptSecretWithheld, 3: ""} {
		if model[i].Excerpt != nil || model[i].ExcerptOmitted != want {
			t.Errorf("evidence %s: excerpt %v, reason %q, want %q", model[i].ID, model[i].Excerpt, model[i].ExcerptOmitted, want)
		}
	}
	if r.Findings[0].Evidence[0].Excerpt == nil {
		t.Error("the tool finding lost its diagnostic window")
	}
	if !slices.Contains(r.Limitations, LimReviewExcerptsMissing) {
		t.Errorf("limitations %v lack %s", r.Limitations, LimReviewExcerptsMissing)
	}
}

func TestAttachExcerptsSpendsTheBudgetOnModelFindingsFirst(t *testing.T) {
	snippets := map[sourceexcerpt.Key][]sourceexcerpt.Excerpt{}
	var tool, model []Evidence
	// 300 diagnostic windows of about 1.7 KB exceed the 256 KiB budget alone.
	line := strings.Repeat("y", 160)
	text := strings.TrimSuffix(strings.Repeat(line+"\n", 9), "\n")
	for i := range 300 {
		path := "lint/f" + strings.Repeat("0", 3-len(itoa(i))) + itoa(i) + ".go"
		snippets[sourceexcerpt.Key{Path: path, SHA256: "sha-" + path, Line: 5}] = []sourceexcerpt.Excerpt{{StartLine: 2, EndLine: 10, Text: text}}
		tool = append(tool, omittedEvidence("ev_t"+itoa(i), path, 5, 5))
	}
	for i := range 4 {
		path := "model" + itoa(i) + ".go"
		snippets[sourceexcerpt.Key{Path: path, SHA256: "sha-" + path, Line: 10}] = []sourceexcerpt.Excerpt{{StartLine: 10, EndLine: 12, Text: "a\nb\nc"}}
		model = append(model, omittedEvidence("ev_m"+itoa(i), path, 10, 12))
	}
	r := Report{Export: Export{IncludeCode: true},
		Findings:   []Finding{{ID: "fnd_lint", Evidence: tool}, {ID: "review_investigate_1", Evidence: model}},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"review_investigate_1"}}, Documents: &DocumentsSection{}, Environment: &EnvironmentSection{}, Secrets: &SecretsSection{}}
	attachExcerpts(&r, snippets, nil, nil, false)
	for _, e := range r.Findings[1].Evidence {
		if e.Excerpt == nil {
			t.Errorf("model evidence %s lost its excerpt to the tool findings (%q)", e.ID, e.ExcerptOmitted)
		}
	}
	budget := 0
	for _, e := range r.Findings[0].Evidence {
		if e.ExcerptOmitted == ReasonExcerptReportBudget {
			budget++
		}
	}
	if budget == 0 {
		t.Fatal("no tool evidence states the report budget as its reason")
	}
	if slices.Contains(r.Limitations, LimReviewExcerptsMissing) {
		t.Error("the review limitation is set although every model citation has text")
	}
}

// The validator requires the reason from builder 28 on in a report with code,
// accepts its absence in an earlier builder's revision, and rejects a reason
// on an evidence that has its excerpt or in a code-free export.
func TestValidateExcerptOmitted(t *testing.T) {
	base := exampleReport(t)
	fi := slices.IndexFunc(base.Findings, func(f Finding) bool {
		return slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.ExcerptOmitted != "" }) && usesModelExcerpts(&base, f.ID)
	})
	if fi < 0 {
		t.Fatal("the example has no model finding with a missing excerpt")
	}
	ei := slices.IndexFunc(base.Findings[fi].Evidence, func(e Evidence) bool { return e.ExcerptOmitted != "" })
	if err := ValidateReport(base); err != nil {
		t.Fatal(err)
	}
	mutate := func(edit func(r *Report, e *Evidence)) Report {
		r := base
		r.Findings = slices.Clone(base.Findings)
		r.Findings[fi].Evidence = slices.Clone(base.Findings[fi].Evidence)
		r.Limitations = slices.Clone(base.Limitations)
		edit(&r, &r.Findings[fi].Evidence[ei])
		return r
	}
	for name, c := range map[string]struct {
		edit  func(r *Report, e *Evidence)
		valid bool
	}{
		"silent gap":     {func(r *Report, e *Evidence) { e.ExcerptOmitted = "" }, false},
		"unknown reason": {func(r *Report, e *Evidence) { e.ExcerptOmitted = "lost" }, false},
		"limitation missing": {func(r *Report, e *Evidence) {
			r.Limitations = slices.DeleteFunc(r.Limitations, func(s string) bool { return s == LimReviewExcerptsMissing })
		}, false},
		"reason beside excerpt": {func(r *Report, e *Evidence) {
			e.Excerpt = &sourceexcerpt.Excerpt{StartLine: e.Location.StartLine, EndLine: e.Location.StartLine, Text: "x"}
		}, false},
		"earlier builder, none": {func(r *Report, e *Evidence) {
			// Builder 27 stored no opening either.
			overview := *r.Overview
			overview.Opening = nil
			r.Overview, r.Builder.Version, e.ExcerptOmitted = &overview, "27", ""
		}, true},
		"secret withheld reason": {func(r *Report, e *Evidence) { e.ExcerptOmitted = ReasonExcerptSecretWithheld }, true},
	} {
		err := ValidateReport(mutate(c.edit))
		if (err == nil) != c.valid {
			t.Errorf("%s: valid=%v, err=%v", name, c.valid, err)
		}
	}
	// The wide bundle edition is an ordinary decoder string to the report.
	wide := base
	wide.Artifacts = slices.Clone(base.Artifacts)
	for i, a := range wide.Artifacts {
		if a.MediaType == sourceexcerpt.MediaType {
			d := sourceexcerpt.MediaType + ";schema_version=" + sourceexcerpt.WideVersion
			wide.Artifacts[i].Decoder = &d
		}
	}
	if err := ValidateReport(wide); err != nil {
		t.Fatalf("a report from a wide bundle is invalid: %v", err)
	}
	// The code-free projection drops the reasons with the excerpts.
	free := Project(base, false)
	for _, f := range free.Findings {
		for _, e := range f.Evidence {
			if e.ExcerptOmitted != "" {
				t.Fatalf("code-free export keeps the reason of %s", e.ID)
			}
		}
	}
	if err := ValidateReport(free); err != nil {
		t.Fatal(err)
	}
}

// The Markdown and HTML show the reason where the code would be, and a stored
// earlier revision with no reason says the text was not stored.
func TestRenderStatesWhyCitedTextIsMissing(t *testing.T) {
	r := exampleReport(t)
	f := slices.IndexFunc(r.Findings, func(f Finding) bool { return f.ID == "review_interpret_1" })
	if f < 0 {
		t.Fatal("example lacks review_interpret_1")
	}
	want, _ := Korean.CodeLabel(ReasonExcerptNotStored)
	for _, builder := range []string{BuilderVersion, "27"} {
		x := r
		x.Builder.Version = builder
		if builder == "27" {
			x.Findings = slices.Clone(r.Findings)
			x.Findings[f].Evidence = slices.Clone(r.Findings[f].Evidence)
			for i := range x.Findings[f].Evidence {
				x.Findings[f].Evidence[i].ExcerptOmitted = ""
			}
		}
		md := string(RenderMarkdownAt(x, "0", Korean, DetailFull))
		html, err := RenderHTMLAt(x, "0", Korean, DetailFull)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(md, "_"+mdText(want)+"_") {
			t.Errorf("builder %s: Markdown does not state the missing text", builder)
		}
		if !strings.Contains(string(html), `class="report-source-omitted">`) {
			t.Errorf("builder %s: HTML does not state the missing text", builder)
		}
	}
	// A code-free export never claims a missing excerpt.
	md := string(RenderMarkdownAt(Project(r, false), "0", Korean, DetailFull))
	if strings.Contains(md, mdText(want)) {
		t.Error("code-free Markdown states a missing excerpt")
	}
}

// A stored document window the budget cannot take states the budget, not a
// missing window.
func TestAttachExcerptsNamesTheBudgetForADocumentWindow(t *testing.T) {
	var lines []string
	for range 30 {
		lines = append(lines, strings.Repeat("d", 60))
	}
	doc := sourceexcerpt.Excerpt{StartLine: 1, EndLine: 30, Text: strings.Join(lines, "\n")}
	evidence := omittedEvidence("ev_doc", "guide.md", 1, 30)
	evidence.Kind = "document"
	key := sourceexcerpt.Key{Path: "guide.md", SHA256: "sha-guide.md", Line: 1}
	// Tool windows spend the budget down to less than the document window.
	snippets := map[sourceexcerpt.Key][]sourceexcerpt.Excerpt{}
	var tool []Evidence
	line := strings.Repeat("y", 160)
	text := strings.TrimSuffix(strings.Repeat(line+"\n", 9), "\n")
	for i := range 180 {
		path := "lint/g" + itoa(i) + ".go"
		snippets[sourceexcerpt.Key{Path: path, SHA256: "sha-" + path, Line: 5}] = []sourceexcerpt.Excerpt{{StartLine: 2, EndLine: 10, Text: text}}
		tool = append(tool, omittedEvidence("ev_g"+itoa(i), path, 5, 5))
	}
	r := Report{Export: Export{IncludeCode: true},
		Findings:   []Finding{{ID: "review_investigate_1", Evidence: append(tool, evidence)}},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"review_investigate_1"}}, Documents: &DocumentsSection{}, Environment: &EnvironmentSection{},
		Secrets: &SecretsSection{}}
	attachExcerpts(&r, snippets, map[sourceexcerpt.Key][]sourceexcerpt.Excerpt{key: {doc}}, nil, false)
	got := r.Findings[0].Evidence[len(tool)]
	if got.Excerpt != nil || got.ExcerptOmitted != ReasonExcerptReportBudget {
		t.Fatalf("document evidence: excerpt %v, reason %q, want %s", got.Excerpt, got.ExcerptOmitted, ReasonExcerptReportBudget)
	}
}

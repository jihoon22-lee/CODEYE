package report

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func gradeObs(id, tool, task, rule, path string, line int) Observation {
	o := Observation{ID: id, Tool: tool, TaskKey: task, RuleID: rule, EvidenceState: EvidenceVerified}
	if path != "" {
		o.Location = &ObservationLocation{Path: path, StartLine: line, EndLine: line}
	}
	return o
}

func severityOf(s string) *string { return &s }

// TC-1241: each structural rule puts a result on reference with one reason;
// the rest stay on the default list. The repository's configuration record
// decides the rules that need it, and without a record those rules do not
// apply.
func TestGradeObservationRules(t *testing.T) {
	tools := &toolsettings.Record{Files: []toolsettings.File{
		{Path: "pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Ruff, On: []string{"B", "F"}, Off: []string{"B023"}, Replaces: true}}},
		{Path: "web/eslint.config.js", SHA256: strings.Repeat("b", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.ESLint}}},
		{Path: "Cargo.toml", SHA256: strings.Repeat("c", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Clippy, On: []string{"clippy::unwrap_in_result"}, Off: []string{"clippy::len_zero"}}}},
		{Path: ".gitleaks.toml", SHA256: strings.Repeat("d", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Gitleaks, Allow: []toolsettings.Allow{{Paths: []string{`^docs/`}}}}}},
		{Path: ".gitleaksignore", SHA256: strings.Repeat("e", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Gitleaks, Ignored: []string{"app/conf.go:jwt:7"}}}},
	}, Unread: []toolsettings.Unread{}}
	bandit := gradeObs("b1", "python.bandit", "bandit", "B603", "app/run.py", 3)
	bandit.RawSeverity = severityOf("LOW")
	banditMedium := bandit
	banditMedium.ID, banditMedium.RawSeverity = "b2", severityOf("MEDIUM")
	cases := []struct {
		o          Observation
		with, none string
	}{
		{gradeObs("o1", "go.staticcheck", "staticcheck", "SA4006", "internal/a.go", 5), "", ""},
		{gradeObs("o2", "go.staticcheck", "staticcheck", "SA4006", "internal/a_test.go", 5), RefTestCode, RefTestCode},
		{gradeObs("o3", "go.staticcheck", "staticcheck", "U1000", "fixtures/x/a.go", 5), RefTestCode, RefTestCode},
		{gradeObs("o4", "javascript.eslint_typed", "eslint-typed", "@typescript-eslint/no-unsafe-call", "api/src/a.ts", 1), RefExtraCheck, ""},
		{gradeObs("o5", "javascript.eslint_typed", "eslint-typed", "@typescript-eslint/no-unsafe-call", "web/src/a.ts", 1), "", ""},
		{gradeObs("o6", "python.pyright", "pyright", "reportOptionalSubscript", "app/a.py", 1), RefExtraCheck, ""},
		{gradeObs("o7", "python.mypy", "mypy", "attr-defined", "app/a.py", 1), RefExtraCheck, ""},
		{gradeObs("o8", "go.errcheck", "errcheck", "unchecked_error", "cmd/main.go", 1), RefExtraCheck, ""},
		{gradeObs("o9", "python.ruff", "ruff", "B023", "app/a.py", 1), RefRepositoryOff, ""},
		{gradeObs("o10", "python.ruff", "ruff", "BLE001", "app/a.py", 1), RefRepositoryOff, ""},
		{gradeObs("o10b", "python.ruff", "ruff", "BLE001", "other/a.py", 1), RefRepositoryOff, ""},
		{gradeObs("o11", "python.ruff", "ruff", "B904", "app/a.py", 1), "", ""},
		{gradeObs("o12", "python.ruff", "ruff", "F841", "app/a.py", 1), "", ""},
		{gradeObs("o13", "rust.clippy", "clippy", "clippy::unwrap_in_result", "src/lib.rs", 1), "", ""},
		{gradeObs("o14", "rust.clippy", "clippy", "clippy::panic_in_result_fn", "src/lib.rs", 1), RefExtraCheck, ""},
		{gradeObs("o15", "rust.clippy", "clippy", "clippy::len_zero", "src/lib.rs", 1), RefRepositoryOff, ""},
		{gradeObs("o16", "rust.clippy", "clippy", "clippy::eq_op", "src/lib.rs", 1), "", ""},
		{gradeObs("o17", "any.gitleaks", "gitleaks", "generic-api-key", "docs/setup.md", 4), RefRepositoryOff, ""},
		{gradeObs("o18", "any.gitleaks", "gitleaks", "jwt", "app/conf.go", 7), RefRepositoryOff, ""},
		{gradeObs("o19", "any.gitleaks", "gitleaks", "jwt", "app/conf.go", 8), "", ""},
		{bandit, RefLowSeverity, RefLowSeverity},
		{banditMedium, "", ""},
		{gradeObs("o20", "go.vet", "go-vet", "printf", "", 0), "", ""},
	}
	for _, c := range cases {
		for _, x := range []struct {
			tools *toolsettings.Record
			want  string
		}{{tools, c.with}, {nil, c.none}} {
			g := gradeContext{tools: x.tools, triage: map[string]string{}, top: map[string]bool{}}
			if got := g.observation(c.o); got != x.want {
				t.Errorf("%s %s %s (record %v): %q, want %q", c.o.ID, c.o.Tool, c.o.RuleID, x.tools != nil, got, x.want)
			}
		}
	}
}

// Without a ruff configuration, ruff's own default selection is the
// repository's: the rules CODEYE adds beyond it are extra checks.
func TestRuffWithoutConfiguration(t *testing.T) {
	g := gradeContext{tools: &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}, triage: map[string]string{}, top: map[string]bool{}}
	for rule, want := range map[string]string{"F401": "", "E711": "", "E501": RefExtraCheck, "B023": RefExtraCheck, "BLE001": RefExtraCheck, "ASYNC109": RefExtraCheck} {
		if got := g.observation(gradeObs("r", "python.ruff", "ruff", rule, "app/a.py", 1)); got != want {
			t.Errorf("%s: %q, want %q", rule, got, want)
		}
	}
}

// TC-1242: the ComplexityDefaultTop most complex product functions stay on
// the default list, test code and the rest are reference; duplication is
// reference when either copy is test or example code.
func TestComplexityTopAndDuplication(t *testing.T) {
	var obs []Observation
	for i := range 14 {
		o := gradeObs(fmt.Sprintf("c%02d", i), "any.lizard", "lizard", "cyclomatic_complexity", fmt.Sprintf("pkg/f%02d.go", i), 1)
		o.Metric = &ObservationMetric{Name: "cyclomatic_complexity", Value: 16 + i, Threshold: 16}
		obs = append(obs, o)
	}
	test := gradeObs("ct", "any.lizard", "lizard", "cyclomatic_complexity", "pkg/f_test.go", 1)
	test.Metric = &ObservationMetric{Name: "cyclomatic_complexity", Value: 99, Threshold: 16}
	obs = append(obs, test)
	dup := gradeObs("d1", "any.jscpd", "jscpd", "duplicated_code", "pkg/a.go", 1)
	dup.Metric = &ObservationMetric{Name: "duplicated_lines", Value: 30, Threshold: 10, Counterpart: &ObservationLocation{Path: "pkg/b.go", StartLine: 1, EndLine: 30}}
	dupTest := dup
	dupTest.ID = "d2"
	dupTest.Metric = &ObservationMetric{Name: "duplicated_lines", Value: 30, Threshold: 10, Counterpart: &ObservationLocation{Path: "tests/fixtures/b.go", StartLine: 1, EndLine: 30}}
	obs = append(obs, dup, dupTest)
	r := Report{Observations: obs}
	gradeResults(&r, nil)
	got := map[string]string{}
	for _, o := range r.Observations {
		got[o.ID] = o.Reference
	}
	for i := range 14 {
		want := ""
		if i < 4 {
			want = RefLessComplex
		}
		if id := fmt.Sprintf("c%02d", i); got[id] != want {
			t.Errorf("%s (value %d): %q, want %q", id, 16+i, got[id], want)
		}
	}
	if got["ct"] != RefTestCode || got["d1"] != "" || got["d2"] != RefTestCode {
		t.Errorf("test function %q, product copy %q, copy into test data %q", got["ct"], got["d1"], got["d2"])
	}
	a := computeAreas(r)
	if !reflect.DeepEqual(*a, AreaCounts{Structure: ComplexityDefaultTop, Duplication: 1, Reference: 6, ByReason: map[string]int{RefLessComplex: 4, RefTestCode: 2}}) {
		t.Errorf("areas %+v", *a)
	}
}

// TC-1245: the area counts take every finding without a hiding disposition
// and every structure measurement once, by area or as reference; AI items
// are on the AI code review area's list unless refuted, unreviewed or test
// code.
func TestAreasCountEveryResultOnce(t *testing.T) {
	obs := []Observation{
		gradeObs("s1", "go.staticcheck", "staticcheck", "SA4006", "a.go", 1),
		gradeObs("s2", "python.pyright", "pyright", "reportX", "b.py", 1),
		gradeObs("g1", "any.gitleaks", "gitleaks", "jwt", "c.go", 1),
		gradeObs("dc", "javascript.dependency_cruiser", "dependency-cruiser", "no-circular", "web/a.ts", 1),
	}
	tool := func(id, obsID string) Finding {
		return Finding{ID: id, ObservationIDs: []string{obsID}, Disposition: "open"}
	}
	ai := func(id, validation, path string) Finding {
		return Finding{ID: id, Validation: validation, Disposition: "open", Locations: []Location{{Path: path, StartLine: 1, EndLine: 1}}}
	}
	hidden := tool("f5", "s1")
	hidden.Disposition = "false_positive"
	r := Report{Observations: obs, Findings: []Finding{tool("f1", "s1"), tool("f2", "s2"), tool("f3", "g1"), tool("f4", "dc"), hidden,
		ai("review_investigate_1", ValidationSupported, "a.go"), ai("review_investigate_2", ValidationRefuted, "a.go"),
		ai("review_investigate_3", ValidationUnreviewed, "a.go"), ai("review_investigate_4", ValidationInconclusive, "tests/a.go"),
		ai("review_investigate_5", ValidationInconclusive, "a.go")},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"review_investigate_1", "review_investigate_2", "review_investigate_3", "review_investigate_4", "review_investigate_5"}}}
	tools := &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}
	gradeResults(&r, tools)
	refs := map[string]string{}
	for _, f := range r.Findings {
		refs[f.ID] = f.Reference
	}
	want := map[string]string{"f1": "", "f2": RefExtraCheck, "f3": "", "f4": "", "f5": "", "review_investigate_1": "", "review_investigate_2": RefNotAProblem,
		"review_investigate_3": RefUnreviewed, "review_investigate_4": RefTestCode, "review_investigate_5": ""}
	for id, w := range want {
		if refs[id] != w {
			t.Errorf("%s: %q, want %q", id, refs[id], w)
		}
	}
	if a := computeAreas(r); !reflect.DeepEqual(*a, AreaCounts{StaticAnalysis: 1, Structure: 1, Secrets: 1, CodeReview: 2, Reference: 4, ByReason: map[string]int{RefNotAProblem: 1, RefUnreviewed: 1, RefTestCode: 1, RefExtraCheck: 1}}) {
		t.Errorf("areas %+v", *a)
	}
}

// TC-1246: grades and area counts are read only from builder 36, with the
// closed reason list, and the stored counts must count the revision's own
// grades.
func TestGradesValidation(t *testing.T) {
	r := exampleReport(t)
	if r.Summary.Areas == nil {
		t.Fatal("the example report has no area counts")
	}
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Report){
		"earlier builder":   func(r *Report) { r.Builder.Version = "35" },
		"unknown reason":    func(r *Report) { r.Findings = slices.Clone(r.Findings); r.Findings[0].Reference = "boring" },
		"counts off":        func(r *Report) { a := *r.Summary.Areas; a.Reference++; r.Summary.Areas = &a },
		"no counts":         func(r *Report) { r.Summary.Areas = nil },
		"excluded unsorted": func(r *Report) { s := *r.Secrets; s.ExcludedFiles = []string{"b/.env", "a/.env"}; r.Secrets = &s },
		"excluded, builder 35": func(r *Report) {
			atBuilder(r, "35")
			s := *r.Secrets
			s.ExcludedFiles = []string{".env"}
			r.Secrets = &s
		},
	} {
		x := r
		edit(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1251: the secret-named files the snapshot or the scan left out (a
// secret file policy, a credential directory) are listed sorted, and the
// secrets section says so in one line in every export.
func TestSecretNamedFilesAreListed(t *testing.T) {
	m := source.Manifest{Entries: []source.Entry{{Path: "app/.env", Kind: "file", ExcludedReason: "secret_file_policy"}, {Path: ".ssh", Kind: "dir", ExcludedReason: "credential_directory"},
		{Path: "big.bin", Kind: "file", ExcludedReason: source.ExcludedFileSize}, {Path: "a.go", Kind: "file"}}}
	if got := secretNamedFiles(m); !slices.Equal(got, []string{".ssh", "app/.env"}) {
		t.Errorf("secret-named files %v", got)
	}
	if got := secretNamedFiles(source.Manifest{}); got != nil {
		t.Errorf("no excluded file: %v", got)
	}
	// The secrets section says it in one line, in every export.
	r := exampleReport(t)
	sc := *r.Secrets
	sc.ExcludedFiles = []string{".ssh", "app/.env"}
	r.Secrets = &sc
	want := tf(Korean, "secrets.excluded_files", 2, ".ssh, app/.env")
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := RenderMarkdownAt(r, "0", Korean, detail)
		if !strings.Contains(string(md), mdText(want)) {
			t.Errorf("%s Markdown lacks %q", detail, mdText(want))
		}
		html, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(html), "스냅샷이나 탐지에서 빠진 비밀정보 파일 2개") {
			t.Errorf("%s HTML lacks the line", detail)
		}
	}
}

// TC-1253: every area and reference code has its short label.
func TestAreaAndReferenceLabels(t *testing.T) {
	for _, code := range append(slices.Clone(Areas), "reference") {
		if _, ok := Korean.Labels["area."+code]; !ok {
			t.Errorf("no label for area %s", code)
		}
	}
	for _, code := range ReferenceReasons {
		if _, ok := Korean.Labels["reference."+code]; !ok {
			t.Errorf("no label for reference %s", code)
		}
	}
}

// TC-1248: from builder 36 the items to check first hold no info-severity
// item (a note counts them) and nothing in test or example code (the
// secondary list takes it); the pull request's action items are the same
// stored list.
func TestItemsToCheckFirstLeaveInfoAndTestCode(t *testing.T) {
	base := exampleReport(t)
	i := slices.IndexFunc(base.Findings, func(f Finding) bool { return f.ID == "review_interpret_1" })
	if i < 0 || base.Findings[i].Validation != ValidationSupported {
		t.Fatal("the example lacks its supported finding")
	}
	info := base
	info.Findings = slices.Clone(base.Findings)
	info.Findings[i].Severity = "info"
	o := openingOf(info)
	if len(o.Actions) != 0 || !slices.ContainsFunc(o.Notes, func(n OpeningNote) bool { return n.Code == OpeningActionsInfo && n.count() == 1 }) {
		t.Errorf("info item: actions %v, notes %+v", o.Actions, o.Notes)
	}
	// Every export says it in one line.
	ov := *info.Overview
	ov.Opening = o
	info.Overview = &ov
	for _, detail := range []string{DetailSummary, DetailFull} {
		if md := string(RenderMarkdownAt(info, "0", Korean, detail)); !strings.Contains(md, mdText(tf(Korean, "actions.info_below", 1))) {
			t.Errorf("%s Markdown lacks the info note", detail)
		}
	}
	test := base
	test.Findings = slices.Clone(base.Findings)
	f := &test.Findings[i]
	f.Evidence = slices.Clone(f.Evidence)
	for j := range f.Evidence {
		if loc := f.Evidence[j].Location; loc != nil {
			moved := *loc
			moved.Path = "scripts/gateway_smoke.py"
			f.Evidence[j].Location = &moved
		}
	}
	o = openingOf(test)
	if len(o.Actions) != 0 || !slices.Contains(o.Secondary, f.ID) {
		t.Errorf("test-code item: actions %v, secondary %v", o.Actions, o.Secondary)
	}
	// An earlier builder decided with its own path rule and kept info items.
	atBuilder(&info, "35")
	if o := openingOf(info); !slices.Contains(o.Actions, "review_interpret_1") {
		t.Errorf("builder 35 left the info item out: %v", o.Actions)
	}
	if items := ActionItems(base); len(items) != 1 || items[0].ID != "review_interpret_1" {
		t.Errorf("action items %v", items)
	}
}

// TC-1245: the Go packages a task left out are gaps, not results: a graded
// report with them validates, counts its results by area as before, and the
// first screen's gap count is the report's own gap list.
func TestPackageGapsStayOutOfTheAreaCounts(t *testing.T) {
	sc := staticcheckTask(t)
	plain := build(t, analyzerFixture(t, nil, goVet(t), staticcheckTask(t)).in, DefaultRegistry())
	sc.doc["coverage"].(map[string]any)["units_not_analyzed"] = []any{
		map[string]any{"unit": "example.test/sc/typeerr", "path": "typeerr", "scope": "package", "reason": "failed_typecheck"},
		map[string]any{"unit": "example.test/sc/only", "path": "only", "scope": "test_files", "reason": "tests_failed_typecheck"},
	}
	r := build(t, analyzerFixture(t, nil, goVet(t), sc).in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if r.Summary.Areas == nil || !reflect.DeepEqual(*r.Summary.Areas, *plain.Summary.Areas) || len(r.Gaps) != len(plain.Gaps)+2 {
		t.Fatalf("areas %+v (without the gaps %+v), gaps %d (%d)", r.Summary.Areas, plain.Summary.Areas, len(r.Gaps), len(plain.Gaps))
	}
	k := secView{view: view{L: Korean, R: r}}.KeyFacts()
	if k.Gaps != len(r.Gaps) || k.Areas == nil {
		t.Fatalf("key facts %+v", k)
	}
	if md := string(RenderMarkdown(r, "", Korean)); !strings.Contains(md, mdText(Korean.Label("section.gaps"))+" "+strconv.Itoa(len(r.Gaps))) {
		t.Fatal("the Markdown area line lacks the gap count")
	}
}

// TC-1251: from builder 36 the overview's secrets notice counts the
// detections on the default list only; earlier revisions count every
// detection, as they were stored.
func TestSecretsNoticeCountsTheDefaultList(t *testing.T) {
	r := exampleReport(t)
	if r.Secrets == nil || len(r.Secrets.Detections) == 0 {
		t.Fatal("the example has no secret detection")
	}
	if got := secretsToCheck(r); got != len(r.Secrets.Detections) {
		t.Fatalf("default-list detections %d of %d", got, len(r.Secrets.Detections))
	}
	graded := r
	graded.Observations = slices.Clone(r.Observations)
	for i := range graded.Observations {
		if graded.Observations[i].ID == r.Secrets.Detections[0].ObservationID {
			graded.Observations[i].Reference = RefTestCode
		}
	}
	if got := secretsToCheck(graded); got != len(r.Secrets.Detections)-1 {
		t.Errorf("a detection in test code is counted: %d", got)
	}
	older := graded
	older.Builder.Version = strconv.Itoa(ResultGradeSince - 1)
	if got := secretsToCheck(older); got != len(r.Secrets.Detections) {
		t.Errorf("an earlier revision counts %d of %d detections", got, len(r.Secrets.Detections))
	}
}

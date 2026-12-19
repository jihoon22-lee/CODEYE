package report

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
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
		{gradeObs("o12", "python.ruff", "ruff", "F841", "app/a.py", 1), RefTidyUp, RefTidyUp},
		{gradeObs("o13", "rust.clippy", "clippy", "clippy::unwrap_in_result", "src/lib.rs", 1), "", ""},
		{gradeObs("o14", "rust.clippy", "clippy", "clippy::panic_in_result_fn", "src/lib.rs", 1), RefExtraCheck, ""},
		{gradeObs("o15", "rust.clippy", "clippy", "clippy::len_zero", "src/lib.rs", 1), RefRepositoryOff, RefTidyUp},
		{gradeObs("o16", "rust.clippy", "clippy", "clippy::eq_op", "src/lib.rs", 1), "", ""},
		{gradeObs("o17", "any.gitleaks", "gitleaks", "generic-api-key", "docs/setup.md", 4), RefRepositoryOff, ""},
		{gradeObs("o18", "any.gitleaks", "gitleaks", "jwt", "app/conf.go", 7), RefRepositoryOff, ""},
		{gradeObs("o19", "any.gitleaks", "gitleaks", "jwt", "app/conf.go", 8), "", ""},
		{bandit, RefExtraCheck, RefLowSeverity}, // the record runs no bandit (TC-1262)
		{banditMedium, RefExtraCheck, ""},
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

// TC-1254: deprecation notices go to reference as deprecated_api by their
// severity family in every tool that has one, the noise list's rules as
// noisy_rule, and a bandit result bandit itself is not confident of
// (raw_confidence LOW) as tool_low_severity when there is no configuration
// record or the repository runs bandit. A bandit result of higher
// confidence, and a confidence other tools do not give, change nothing.
func TestDeprecationNoiseAndToolConfidence(t *testing.T) {
	confident := func(id, level string) Observation {
		o := gradeObs(id, "python.bandit", "bandit", "B608", "app/db.py", 3)
		o.RawSeverity, o.RawConfidence = severityOf("MEDIUM"), severityOf(level)
		return o
	}
	// The record here configures no checker: a type checker or typed lint
	// the repository does not run is an extra check first (A143's order).
	cases := []struct {
		o          Observation
		none, with string
	}{
		{gradeObs("d1", "go.staticcheck", "staticcheck", "SA1019", "internal/a.go", 5), RefDeprecated, RefDeprecated},
		{gradeObs("d2", "python.pyright", "pyright", "reportDeprecated", "app/a.py", 1), RefDeprecated, RefExtraCheck},
		{gradeObs("d3", "python.mypy", "mypy", "deprecated", "app/a.py", 1), RefDeprecated, RefExtraCheck},
		{gradeObs("d4", "javascript.eslint_typed", "eslint-typed", "@typescript-eslint/no-deprecated", "web/src/a.ts", 1), RefDeprecated, RefExtraCheck},
		{gradeObs("d5", "go.staticcheck", "staticcheck", "SA4006", "internal/a.go", 5), "", ""},
		{gradeObs("n1", "javascript.eslint", "eslint", "no-control-regex", "web/src/a.ts", 1), RefNoisyRule, RefNoisyRule},
		{gradeObs("n2", "javascript.eslint", "eslint", "no-empty", "web/src/a.ts", 1), RefTidyUp, RefTidyUp},
		{gradeObs("n3", "javascript.eslint", "eslint", "no-control-regex", "web/src/a_test.ts", 1), RefTestCode, RefTestCode},
		// Every rule of the Opengrep pack is noisy_rule, a rule added later
		// too; test code keeps its own reason (TC-1593).
		{gradeObs("o1", "any.opengrep", "opengrep", "codeye-taint.go-path-traversal", "internal/a.go", 5), RefNoisyRule, RefNoisyRule},
		{gradeObs("o2", "any.opengrep", "opengrep", "a-rule-added-later", "web/src/a.ts", 1), RefNoisyRule, RefNoisyRule},
		{gradeObs("o3", "any.opengrep", "opengrep", "codeye-taint.go-path-traversal", "internal/a_test.go", 5), RefTestCode, RefTestCode},
		// A repository that does not run bandit did not ask for it (TC-1262).
		{confident("c1", "LOW"), RefLowSeverity, RefExtraCheck},
		{confident("c2", "MEDIUM"), "", RefExtraCheck},
		{confident("c3", "HIGH"), "", RefExtraCheck},
	}
	for _, c := range cases {
		for _, x := range []struct {
			tools *toolsettings.Record
			want  string
		}{{nil, c.none}, {&toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}, c.with}} {
			g := gradeContext{tools: x.tools, triage: map[string]string{}, top: map[string]bool{}}
			if got := g.observation(c.o); got != x.want {
				t.Errorf("%s %s %s (record %v): %q, want %q", c.o.ID, c.o.Tool, c.o.RuleID, x.tools != nil, got, x.want)
			}
		}
	}
	// TC-1262: a repository that runs bandit (here from a CI step) has its
	// results graded by bandit's own severity and confidence.
	runs := &toolsettings.Record{Files: []toolsettings.File{{Path: ".github/workflows/lint.yml", SHA256: strings.Repeat("a", 64),
		Settings: []toolsettings.Setting{{Tool: toolsettings.Bandit}}}}, Unread: []toolsettings.Unread{}}
	for level, want := range map[string]string{"LOW": RefLowSeverity, "MEDIUM": "", "HIGH": ""} {
		g := gradeContext{tools: runs, triage: map[string]string{}, top: map[string]bool{}}
		if got := g.observation(confident("b", level)); got != want {
			t.Errorf("bandit %s in a repository that runs it: %q, want %q", level, got, want)
		}
	}
	// A bandit configuration among test fixtures configures no run of the
	// repository, and a result without a place is graded too.
	fixture := &toolsettings.Record{Files: []toolsettings.File{{Path: "fixtures/python/config/.bandit", SHA256: strings.Repeat("a", 64),
		Settings: []toolsettings.Setting{{Tool: toolsettings.Bandit}}}}, Unread: []toolsettings.Unread{}}
	nowhere := confident("u", "MEDIUM")
	nowhere.Location = nil
	for name, x := range map[string]struct {
		tools *toolsettings.Record
		o     Observation
		want  string
	}{
		"fixture configuration":            {fixture, confident("f", "MEDIUM"), RefExtraCheck},
		"no place, no configuration":       {&toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}, nowhere, RefExtraCheck},
		"no place, the repository runs it": {runs, nowhere, ""},
	} {
		g := gradeContext{tools: x.tools, triage: map[string]string{}, top: map[string]bool{}}
		if got := g.observation(x.o); got != x.want {
			t.Errorf("bandit, %s: %q, want %q", name, got, x.want)
		}
	}
	// The confidence is stored from builder 36 only, as a short word.
	r := exampleReport(t)
	i := slices.IndexFunc(r.Observations, func(o Observation) bool { return o.Metric == nil })
	for name, edit := range map[string]func(*Report){
		"builder 35": func(r *Report) { atBuilder(r, "35"); r.Observations[i].RawConfidence = severityOf("LOW") },
		"free text":  func(r *Report) { r.Observations[i].RawConfidence = severityOf("not sure") },
	} {
		x := r
		x.Observations = slices.Clone(r.Observations)
		edit(&x)
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1255: the default severity never rises above the tool's own grade of a
// result when the tool grades every result (bandit): B608 is injection by
// group, but bandit's MEDIUM holds it at medium with its own reason, and
// the triage plan reads the same function.
func TestSeverityStaysAtTheToolsGrade(t *testing.T) {
	for grade, want := range map[string]string{"HIGH": "high", "MEDIUM": "medium", "LOW": "low"} {
		got := builtin.DefaultSeverity("python.bandit", python.BanditRulePackID, python.BanditRulePackVer, "B608", grade, "")
		if got.Severity != want || got.GradeCapped != (want != "high") {
			t.Errorf("B608 %s: %+v, want %s", grade, got, want)
		}
		if got.GradeCapped && !slices.Contains(severity.Reasons(), severity.Reason(got)) {
			t.Errorf("B608 %s: its reason is not a known sentence", grade)
		}
	}
	// A tool without grade caps keeps the family's severity.
	if got := builtin.DefaultSeverity("go.staticcheck", "codeye-go-staticcheck", "", "SA4006", "", ""); got.GradeCapped {
		t.Errorf("staticcheck: %+v", got)
	}
}

// Without a ruff configuration, ruff's own default selection is the
// repository's: the rules CODEYE adds beyond it are extra checks.
func TestRuffWithoutConfiguration(t *testing.T) {
	g := gradeContext{tools: &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}, triage: map[string]string{}, top: map[string]bool{}}
	for rule, want := range map[string]string{"F401": RefTidyUp, "F811": "", "E711": RefTidyUp, "E501": RefExtraCheck, "B023": RefExtraCheck, "BLE001": RefExtraCheck, "ASYNC109": RefExtraCheck} {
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
	if !reflect.DeepEqual(*a, AreaCounts{Structure: ComplexityDefaultTop, Duplication: 1, Reference: 6, ByReason: map[string]int{RefLessComplex: 4, RefTestCode: 2},
		ByArea: map[string]int{AreaStructure: 5, AreaDuplication: 1}}) {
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
	if a := computeAreas(r); !reflect.DeepEqual(*a, AreaCounts{StaticAnalysis: 1, Structure: 1, Secrets: 1, CodeReview: 2, Reference: 4, ByReason: map[string]int{RefNotAProblem: 1, RefUnreviewed: 1, RefTestCode: 1, RefExtraCheck: 1},
		ByArea: map[string]int{AreaCodeReview: 3, AreaStatic: 1}}) {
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
		"earlier builder":      func(r *Report) { r.Builder.Version = "35" },
		"unknown reason":       func(r *Report) { r.Findings = slices.Clone(r.Findings); r.Findings[0].Reference = "boring" },
		"counts off":           func(r *Report) { a := *r.Summary.Areas; a.Reference++; r.Summary.Areas = &a },
		"no counts":            func(r *Report) { r.Summary.Areas = nil },
		"not scanned unsorted": func(r *Report) { s := *r.Secrets; s.NotScannedFiles = []string{"b/.env", "a/.env"}; r.Secrets = &s },
		"not scanned, builder 35": func(r *Report) {
			atBuilder(r, "35")
			s := *r.Secrets
			s.NotScannedFiles = []string{".env"}
			r.Secrets = &s
		},
		"withheld, builder 35": func(r *Report) {
			atBuilder(r, "35")
			s := *r.Secrets
			s.WithheldDetections = []WithheldSecretDetection{{TaskKey: s.TaskKeys[0], Path: ".env", RuleID: "generic-api-key", StartLine: 1, EndLine: 1}}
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

// TC-1251: the files the snapshot withholds for a secret-like name are
// read from the secrets analyzer's envelope (secret_named_files): a report
// in a flagged file is an ordinary secret detection (rule and lines, never
// the value) counted in the secrets area, the files no scan read are one
// line with their count and paths, and clean files are neither. Without a
// list every withheld path of the manifest is not scanned.
func TestSecretNamedFilesAreShown(t *testing.T) {
	doc := readExample(t, "gitl"+"eaks")
	doc["secret_named_files"] = []any{
		map[string]any{"path": ".ssh", "state": source.BaseNotScanned, "reason": "directory_not_scanned"},
		map[string]any{"path": "app/.env", "state": source.BaseFlagged, "findings": []any{
			map[string]any{"rule": "generic-api-key", "start_line": 2, "end_line": 2},
			map[string]any{"rule": "aws-access-token", "start_line": 5, "end_line": 5}}},
		map[string]any{"path": "deploy/server.pem", "state": source.BaseClean},
	}
	lims, _ := doc["limitations"].([]any)
	lims = append(lims, "secret_named_files_flagged", "secret_named_files_not_scanned")
	slices.SortFunc(lims, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	doc["limitations"] = lims
	plain := build(t, analyzerFixture(t, nil, taskSpec{key: "gitl" + "eaks", status: "succeeded", doc: readExample(t, "gitl"+"eaks")}).in, DefaultRegistry())
	r := build(t, analyzerFixture(t, nil, taskSpec{key: "gitl" + "eaks", status: "succeeded", doc: doc}).in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	want := []WithheldSecretDetection{
		{TaskKey: "gitl" + "eaks", Path: "app/.env", RuleID: "generic-api-key", StartLine: 2, EndLine: 2},
		{TaskKey: "gitl" + "eaks", Path: "app/.env", RuleID: "aws-access-token", StartLine: 5, EndLine: 5}}
	if !slices.Equal(r.Secrets.WithheldDetections, want) || !slices.Equal(r.Secrets.NotScannedFiles, []string{".ssh"}) {
		t.Fatalf("withheld %+v, not scanned %v", r.Secrets.WithheldDetections, r.Secrets.NotScannedFiles)
	}
	if plain.Secrets.WithheldDetections != nil || plain.Secrets.NotScannedFiles != nil {
		t.Fatalf("a snapshot that withholds nothing lists %+v", plain.Secrets)
	}
	if got, was := r.Summary.Areas.Secrets, plain.Summary.Areas.Secrets; got != was+2 {
		t.Errorf("secrets area %d, without the withheld file %d", got, was)
	}
	if got, was := secretsToCheck(r), secretsToCheck(plain); got != was+2 {
		t.Errorf("items to check count %d secret detections, without the withheld file %d", got, was)
	}
	if n, files := secretCounts(r.Secrets); n != len(plain.Secrets.Detections)+2 || files != func() int { _, f := secretCounts(plain.Secrets); return f + 1 }() {
		t.Errorf("secrets section counts %d detections in %d files", n, files)
	}
	line := tf(Korean, "secrets.not_scanned_files", 1, ".ssh")
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := string(RenderMarkdownAt(r, "0", Korean, detail))
		html, err := RenderHTMLAt(r, "0", Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		for _, out := range []string{md, string(html)} {
			for _, s := range []string{"app/.env:2-2", "aws-access-token", "app/.env:5-5", Korean.Label("secrets.withheld_file"), "비밀정보 검사 밖의 파일 1개"} {
				if !strings.Contains(out, s) {
					t.Errorf("%s export lacks %q", detail, s)
				}
			}
			if strings.Contains(out, "server.pem") || strings.Contains(out, `id=""`) {
				t.Errorf("%s export names the clean file or an empty anchor", detail)
			}
		}
		if !strings.Contains(md, mdText(line)) {
			t.Errorf("%s Markdown lacks %q", detail, mdText(line))
		}
	}
	// No secrets task carried a list (an earlier worker, a failed task):
	// every withheld path of the manifest is not scanned.
	m := source.Manifest{Entries: []source.Entry{{Path: "app/.env", Kind: "file", ExcludedReason: "secret_file_policy"}, {Path: ".ssh", Kind: "dir", ExcludedReason: "credential_directory"},
		{Path: "big.bin", Kind: "file", ExcludedReason: source.ExcludedFileSize}, {Path: "a.go", Kind: "file"}}}
	found, notScanned := secretNamedResults([]string{"gitl" + "eaks"}, map[string]*taskState{"gitl" + "eaks": {}}, m)
	if found != nil || !slices.Equal(notScanned, []string{".ssh", "app/.env"}) {
		t.Errorf("without a list: %+v, %v", found, notScanned)
	}
	// A list of clean files only: nothing to show.
	found, notScanned = secretNamedResults([]string{"k"}, map[string]*taskState{"k": {secretNamed: []source.BaseScanEntry{{Path: "app/.env", State: source.BaseClean}}}}, m)
	if found != nil || notScanned != nil {
		t.Errorf("clean list: %+v, %v", found, notScanned)
	}
	// A withheld detection the stored task list does not name, or without
	// lines, is refused.
	for name, edit := range map[string]func(*WithheldSecretDetection){
		"unknown task": func(d *WithheldSecretDetection) { d.TaskKey = "other" },
		"no line":      func(d *WithheldSecretDetection) { d.StartLine = 0 },
		"free text":    func(d *WithheldSecretDetection) { d.RuleID = "a rule with words" },
	} {
		x := r
		sc := *r.Secrets
		sc.WithheldDetections = slices.Clone(sc.WithheldDetections)
		edit(&sc.WithheldDetections[0])
		x.Secrets = &sc
		if err := ValidateStored(x); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-1256: on a graded default list, tool results with the same analyzer,
// rule and message are one row that names how many places it stands for
// and folds them; the heading counts both the results and the rows, and
// the area counts still count the results. An AI item is always its own
// row.
func TestDefaultListRepeatsAreOneRow(t *testing.T) {
	r := exampleReport(t)
	ai := aiFindings(r)
	i := slices.IndexFunc(r.Findings, func(f Finding) bool {
		return !ai[f.ID] && f.Reference == "" && !hiddenDisposition[f.Disposition] && len(f.Locations) > 0
	})
	if i < 0 {
		t.Fatal("the example has no default-list tool finding")
	}
	r.Findings = slices.Clone(r.Findings)
	for n := 1; n <= 2; n++ {
		dup := r.Findings[i]
		dup.ID = dup.ID + "_" + strconv.Itoa(n)
		dup.Locations = slices.Clone(dup.Locations)
		dup.Locations[0].StartLine += 100 * n
		r.Findings = append(r.Findings, dup)
	}
	v := newSecView(r, "0", Korean)
	index := v.FindingIndex()
	results := 0
	for _, f := range r.Findings {
		if f.Reference == "" && !hiddenDisposition[f.Disposition] {
			results++
		}
	}
	var repeated *exportFindingRow
	for j := range index.Rows {
		if index.Rows[j].Title == findingDisplayTitle(Korean, r, r.Findings[i]) {
			repeated = &index.Rows[j]
		}
	}
	if repeated == nil || len(repeated.Places) != 2 || repeated.PlacesHead != tf(Korean, "keyfacts.index_places", 3) {
		t.Fatalf("repeated row %+v", repeated)
	}
	if want := tf(Korean, "keyfacts.index_default_rows", results, len(index.Rows)); index.Heading != want || len(index.Rows) != results-2 {
		t.Errorf("heading %q (rows %d), want %q", index.Heading, len(index.Rows), want)
	}
	html, err := RenderHTMLAt(r, "0", Korean, DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `<details class="fi-places"><summary>`+tf(Korean, "keyfacts.index_places", 3)+`</summary>`) {
		t.Error("the HTML lacks the folded places")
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
// item (a note counts them) and nothing in test or example code (its grade
// puts it in reference); the pull request's action items are the AI items
// of the same stored list.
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
	if slices.Contains(o.Actions, "review_interpret_1") || !slices.ContainsFunc(o.Notes, func(n OpeningNote) bool { return n.Code == OpeningActionsInfo && n.count() == 1 }) {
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
	if f.Reference = aiReference(*f); f.Reference != RefTestCode {
		t.Fatalf("the moved item is graded %q", f.Reference)
	}
	o = openingOf(test)
	if slices.Contains(o.Actions, f.ID) {
		t.Errorf("test-code item: actions %v", o.Actions)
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
// first screen's gap count is the stored gap count (summary.areas.gaps).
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
	sameResults := func(a, b AreaCounts) bool { a.Gaps, b.Gaps = 0, 0; return reflect.DeepEqual(a, b) }
	if r.Summary.Areas == nil || !sameResults(*r.Summary.Areas, *plain.Summary.Areas) || r.Summary.Areas.Gaps != plain.Summary.Areas.Gaps+2 || len(r.Gaps) != len(plain.Gaps)+2 {
		t.Fatalf("areas %+v (without the gaps %+v), gaps %d (%d)", r.Summary.Areas, plain.Summary.Areas, len(r.Gaps), len(plain.Gaps))
	}
	k := secView{view: view{L: Korean, R: r}}.KeyFacts()
	if k.Gaps != r.Summary.Areas.Gaps || k.Areas == nil {
		t.Fatalf("key facts %+v", k)
	}
	if md := string(RenderMarkdown(r, "", Korean)); !strings.Contains(md, mdText(Korean.Label("section.gaps"))+" "+strconv.Itoa(r.Summary.Areas.Gaps)) {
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

// TC-1257: from builder 36 the items to check first are the most severe
// results of the default list from every area, at most OpeningFirstMax and
// one per tool rule, with no AI preamble; the tool-diagnostics fold stays
// only for what an AI review that ran said of the diagnostics. The verdict
// never calls such a list "nothing to check", and the pull request's line
// comments carry its AI items only.
func TestGradedOpeningListsEveryArea(t *testing.T) {
	r := exampleReport(t)
	o := r.opening()
	ai := aiFindings(r)
	byID := map[string]Finding{}
	for _, f := range r.Findings {
		byID[f.ID] = f
	}
	obs := map[string]Observation{}
	for _, x := range r.Observations {
		obs[x.ID] = x
	}
	tools, rules := 0, map[string]bool{}
	for i, id := range o.Actions {
		f := byID[id]
		if f.Reference != "" || f.Severity == "info" || hiddenDisposition[f.Disposition] {
			t.Errorf("%s is not a default-list result to check first", id)
		}
		if i > 0 && sevRank(f.Severity) > sevRank(byID[o.Actions[i-1]].Severity) {
			t.Errorf("%s is more severe than the item above it", id)
		}
		if !ai[id] {
			tools++
			x := obs[firstObservation(f)]
			if rules[x.Tool+" "+x.RuleID] {
				t.Errorf("a second item of %s %s", x.Tool, x.RuleID)
			}
			rules[x.Tool+" "+x.RuleID] = true
		}
	}
	if tools == 0 || len(o.Actions) > OpeningFirstMax {
		t.Fatalf("actions %v", o.Actions)
	}
	md, html := renderBoth(t, r, DetailSummary)
	for name, out := range map[string]string{"markdown": md, "html": html} {
		opening := out[:strings.Index(out, Korean.Label("reading.outcome"))]
		for _, want := range []string{tf(Korean, "actions.lead_first", len(o.Actions)), Korean.Label("keyfacts.producer_tool")} {
			if !strings.Contains(opening, want) && !strings.Contains(opening, mdText(want)) {
				t.Errorf("%s: the opening lacks %q", name, want)
			}
		}
		if strings.Contains(opening, mdText(Korean.Label("opening.model.not_performed"))) {
			t.Errorf("%s: the opening speaks of the AI review", name)
		}
	}
	if r.CodeReview.DiagnosticTriage == nil || !strings.Contains(html, `id="tool-diagnostics"`) {
		t.Error("the AI review's triage of the diagnostics is not in the opening")
	}
	// Without the AI review: no AI preamble, no diagnostics fold.
	off := exampleFile(t, "../../examples/report-pull-request.json")
	if AIReviewRan(off) {
		t.Fatal("the example ran its AI review")
	}
	if _, html := renderBoth(t, off, DetailSummary); strings.Contains(html, `id="tool-diagnostics"`) {
		t.Error("an opening without an AI review counts the diagnostics again")
	}
	if notes := off.opening().Coverage; slices.ContainsFunc(notes, func(n OpeningNote) bool { return modelCoverage[n.Code] }) {
		t.Errorf("the opening speaks of the AI review: %+v", notes)
	}
	// A list to check first is attention, whatever the AI review found.
	for _, x := range []Report{r, off} {
		if v := reportVerdict(x); len(x.opening().Actions) > 0 && v == VerdictNoActionable || v != x.QualityVerdict {
			t.Errorf("verdict %s (stored %s) with %d items to check first", v, x.QualityVerdict, len(x.opening().Actions))
		}
	}
	// Line comments: the AI items of the list only.
	for _, f := range ActionItems(r) {
		if !ai[f.ID] || !slices.Contains(o.Actions, f.ID) {
			t.Errorf("action item %s", f.ID)
		}
	}
}

// TC-1259, TC-1258, TC-1260: every place shows one number per area, the
// stored one: the tile beside the title, the navigation, the results table
// and the section's first line. An AI review that did not run is a dash and
// one line; the gaps are the stored gap count, and the gaps that only say
// the AI review did not run fold under their own line.
func TestOneNumberPerArea(t *testing.T) {
	for _, path := range []string{"../../examples/report.json", "../../examples/report-pull-request.json"} {
		r := exampleFile(t, path)
		a := *r.Summary.Areas
		v := newSecView(r, strings.Repeat("0", 64), Korean)
		tiles := map[string]string{}
		for _, x := range v.KeyFacts().Areas {
			tiles[x.Code] = x.Text()
		}
		rows := map[string][]overviewReadingRow{}
		for _, row := range v.ReadingOverview() {
			rows[row.Section] = append(rows[row.Section], row)
		}
		first := func(section string) string {
			for _, b := range v.Sections {
				if b.ID == section && len(b.Parts) > 0 && len(b.Parts[0].Paras) > 0 {
					return b.Parts[0].Paras[0]
				}
			}
			return ""
		}
		for _, area := range Areas {
			want := groupedCount(a.Of(area))
			if area == AreaCodeReview && !AIReviewRan(r) {
				want = "—"
			}
			section := areaSections[area]
			if tiles[area] != want {
				t.Errorf("%s %s: tile %q, want %q", path, area, tiles[area], want)
			}
			noScan := area == AreaSecrets && len(r.Secrets.TaskKeys) == 0
			if !noScan && !slices.ContainsFunc(rows[section], func(row overviewReadingRow) bool { return row.Count == want && row.Label == Korean.Label("area."+area) }) {
				t.Errorf("%s %s: no results row with %q: %+v", path, area, want, rows[section])
			}
			nav := v.NavCount(section)
			if section == SectionMetrics {
				nav, _, _ = strings.Cut(nav, " · ")
				if area == AreaDuplication {
					_, nav, _ = strings.Cut(v.NavCount(section), " · ")
				}
			}
			if nav != want {
				t.Errorf("%s %s: navigation %q, want %q", path, area, nav, want)
			}
			line := first(section)
			if area == AreaCodeReview && !AIReviewRan(r) {
				if line != aiNotRunText(Korean, r) || len(v.Sections[slices.IndexFunc(v.Sections, func(b secBlock) bool { return b.ID == section })].Parts) != 1 {
					t.Errorf("%s: the AI review that did not run is not one line: %q", path, line)
				}
				continue
			}
			if !strings.Contains(line, AreaLine(Korean, a, area)) {
				t.Errorf("%s %s: section line %q lacks %q", path, area, line, AreaLine(Korean, a, area))
			}
		}
		// The gaps: one number everywhere.
		counted, aiOnly := CountedGaps(r)
		if a.Gaps != len(counted) || v.KeyFacts().Gaps != a.Gaps || a.Gaps > 0 && v.NavCount(SectionGaps) != groupedCount(a.Gaps) {
			t.Errorf("%s: gaps stored %d, counted %d, tile %d, navigation %q", path, a.Gaps, len(counted), v.KeyFacts().Gaps, v.NavCount(SectionGaps))
		}
		if a.Gaps > 0 && !slices.ContainsFunc(rows[SectionGaps], func(row overviewReadingRow) bool { return row.Count == groupedCount(a.Gaps) }) {
			t.Errorf("%s: the results table's gap row differs: %+v", path, rows[SectionGaps])
		}
		if gp := v.Sections[slices.IndexFunc(v.Sections, func(b secBlock) bool { return b.ID == SectionGaps })].Parts[0]; len(gp.Table.Rows) != len(counted) ||
			len(aiOnly) > 0 && (len(gp.Parts) != 1 || len(gp.Parts[0].Table.Rows) != len(aiOnly)) {
			t.Errorf("%s: the gap section lists %d, folds %d", path, len(gp.Table.Rows), len(aiOnly))
		}
		if AIReviewRan(r) == (len(aiOnly) > 0) && len(aiOnly) > 0 {
			t.Errorf("%s: a run with its AI review folds %d gaps", path, len(aiOnly))
		}
	}
}

// TC-1261: a graded secrets section lists the detections of its default
// list and folds the reference ones by reason; the section's line and the
// tile count the default list.
func TestSecretsSectionSplitsDefaultAndReference(t *testing.T) {
	r := exampleReport(t)
	if len(r.Secrets.Detections) == 0 {
		t.Fatal("the example has no secret detection")
	}
	d := r.Secrets.Detections[0]
	extra := d
	extra.ObservationID = "obs_secret_in_tests"
	findingID := "fnd_secret_in_tests"
	extra.FindingID = &findingID
	r.Findings = slices.Clone(r.Findings)
	for _, f := range r.Findings {
		if slices.Contains(f.ObservationIDs, d.ObservationID) {
			f.ID, f.ObservationIDs, f.Reference = findingID, []string{extra.ObservationID}, RefTestCode
			r.Findings = append(r.Findings, f)
			break
		}
	}
	r.Secrets = &SecretsSection{Stage: r.Secrets.Stage, TaskKeys: r.Secrets.TaskKeys, ModelInput: r.Secrets.ModelInput, Detections: []SecretDetection{d, extra}}
	r.Observations = slices.Clone(r.Observations)
	for _, x := range r.Observations {
		if x.ID == d.ObservationID {
			x.ID, x.Reference = extra.ObservationID, RefTestCode
			r.Observations = append(r.Observations, x)
			break
		}
	}
	r.Summary.Areas = computeAreas(r)
	if r.Summary.Areas.Secrets != 1 || r.Summary.Areas.ByArea[AreaSecrets] != 1 {
		t.Fatalf("areas %+v", *r.Summary.Areas)
	}
	v := newSecView(r, strings.Repeat("0", 64), Korean)
	b := v.Sections[slices.IndexFunc(v.Sections, func(b secBlock) bool { return b.ID == SectionSecrets })]
	if b.Parts[0].Paras[0] != AreaLine(Korean, *r.Summary.Areas, AreaSecrets) || b.Parts[0].Counts != nil {
		t.Errorf("the section opens with %q", b.Parts[0].Paras[0])
	}
	list := b.Parts[len(b.Parts)-1]
	if len(list.Table.Rows) != 1 || len(list.Parts) != 1 || len(list.Parts[0].Table.Rows) != 1 ||
		list.Parts[0].Fold != tf(Korean, "keyfacts.reference_reason", lab(Korean, "reference", RefTestCode), 1) {
		t.Errorf("listed %d, folds %+v", len(list.Table.Rows), list.Parts)
	}
	// An earlier revision lists every detection in one table.
	atBuilder(&r, "35")
	v = newSecView(r, strings.Repeat("0", 64), Korean)
	b = v.Sections[slices.IndexFunc(v.Sections, func(b secBlock) bool { return b.ID == SectionSecrets })]
	if list := b.Parts[len(b.Parts)-1]; len(list.Table.Rows) != 2 || len(list.Parts) != 0 {
		t.Errorf("builder 35 lists %d, folds %d", len(list.Table.Rows), len(list.Parts))
	}
}

// TC-1263: a secrets detection in test or example code goes to reference
// only for a generic rule (generic-api-key and the other generic-* rules,
// which fixtures fill with made-up values). A provider's credential format
// (code-host token, cloud or payment key, private key) stays on the default
// list in every path, and other tools' results in test code are reference
// as before.
func TestProviderSecretsStayOnTheDefaultListInTestCode(t *testing.T) {
	g := gradeContext{tools: &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}, triage: map[string]string{}, top: map[string]bool{}}
	for _, c := range []struct {
		o    Observation
		want string
	}{
		{gradeObs("s1", "any.gitleaks", "gitleaks", "github-pat", "tests/test_client.py", 3), ""},
		{gradeObs("s2", "any.gitleaks", "gitleaks", "aws-access-token", "fixtures/conf.json", 2), ""},
		{gradeObs("s3", "any.gitleaks", "gitleaks", "stripe-access-token", "src/app_test.go", 9), ""},
		{gradeObs("s4", "any.gitleaks", "gitleaks", "private-key", "testdata/key", 1), ""},
		{gradeObs("s5", "any.gitleaks", "gitleaks", "generic-api-key", "tests/test_client.py", 4), RefTestCode},
		{gradeObs("s6", "any.gitleaks", "gitleaks", "github-pat", "src/client.py", 3), ""},
		{gradeObs("s7", "go.staticcheck", "staticcheck", "SA4006", "src/app_test.go", 9), RefTestCode},
		// A format no provider issues is generic: a password in a curl
		// command, a JSON Web Token of any issuer.
		{gradeObs("s8", "any.gitleaks", "gitleaks", "curl-auth-user", "tests/test_client.py", 5), RefTestCode},
		{gradeObs("s9", "any.gitleaks", "gitleaks", "jwt", "fixtures/token.json", 1), RefTestCode},
		{gradeObs("s10", "any.gitleaks", "gitleaks", "jwt", "src/client.py", 1), ""},
	} {
		if got := g.observation(c.o); got != c.want {
			t.Errorf("%s %s at %s: %q, want %q", c.o.Tool, c.o.RuleID, c.o.Location.Path, got, c.want)
		}
	}
}

// TC-1377: tidy-up follows each tool's own category of the rule and the
// unused local names and imports of every tool, whatever family CODEYE's
// severity table gives the rule, except a security family or a finding in
// the security category; unused code, defect categories and a rule no table
// names stay on the default list. The other reference reasons come first.
func TestTidyUpClassification(t *testing.T) {
	cases := []struct {
		tool, rule, want string
	}{
		// ESLint: suggestion and layout rules, and the unused-variable rules.
		{"javascript.eslint", "prefer-const", RefTidyUp},
		{"javascript.eslint", "no-useless-escape", RefTidyUp},
		{"javascript.eslint", "no-extra-boolean-cast", RefTidyUp},
		{"javascript.eslint", "@typescript-eslint/no-explicit-any", RefTidyUp},
		{"javascript.eslint", "@typescript-eslint/no-unused-expressions", RefTidyUp},
		{"javascript.eslint", "no-unused-vars", RefTidyUp},
		{"javascript.eslint", "@typescript-eslint/no-unused-vars", RefTidyUp},
		{"javascript.eslint_typed", "@typescript-eslint/no-unnecessary-type-assertion", RefTidyUp},
		// ESLint problems stay; suggestions go whatever family CODEYE's
		// severity table gives them (empty block, rejection reason), except
		// a security family: eval-like rules stay whatever the tool calls
		// them.
		{"javascript.eslint", "no-useless-assignment", ""},
		{"javascript.eslint", "no-irregular-whitespace", ""},
		{"javascript.eslint", "no-unreachable", ""},
		{"javascript.eslint", "no-unused-private-class-members", ""},
		{"javascript.eslint", "no-empty", RefTidyUp},
		{"javascript.eslint", "no-case-declarations", RefTidyUp},
		{"javascript.eslint", "prefer-promise-reject-errors", RefTidyUp},
		{"javascript.eslint_typed", "@typescript-eslint/no-implied-eval", ""},
		{"javascript.eslint", "no-eval", ""}, {"javascript.eslint", "no-implied-eval", ""},
		{"javascript.eslint", "no-new-func", ""}, {"javascript.eslint", "no-script-url", ""},
		{"javascript.eslint_typed", "@typescript-eslint/no-unsafe-enum-comparison", RefTidyUp},
		{"javascript.eslint_typed", "@typescript-eslint/no-floating-promises", ""},
		{"javascript.eslint", "codeye/program-diagnostics", ""},
		{"javascript.eslint", "parse-error", ""},
		{"javascript.eslint", "some-future-rule", ""},
		// Staticcheck: SA and U1000 stay; S, ST and QF would be tidy-up.
		{"go.staticcheck", "U1000", ""}, {"go.staticcheck", "SA4006", ""}, {"go.staticcheck", "SA4017", ""},
		{"go.staticcheck", "S1000", RefTidyUp}, {"go.staticcheck", "ST1005", RefTidyUp}, {"go.staticcheck", "QF1001", RefTidyUp},
		{"go.gofmt", "format_mismatch", RefTidyUp}, {"go.vet", "printf", ""},
		// Ruff: pycodestyle and the unused pyflakes rules.
		{"python.ruff", "F401", RefTidyUp}, {"python.ruff", "F841", RefTidyUp}, {"python.ruff", "E401", RefTidyUp},
		{"python.ruff", "E713", RefTidyUp}, {"python.ruff", "F821", ""}, {"python.ruff", "F811", ""}, {"python.ruff", "E999", ""},
		{"python.ruff", "E711", RefTidyUp}, {"python.ruff", "E722", RefTidyUp},
		{"python.pyright", "reportUnusedImport", RefTidyUp}, {"python.pyright", "reportUnusedFunction", ""},
		// Rust: clippy groups, rustc style and unused locals, rustdoc.
		{"rust.clippy", "clippy::needless_return", RefTidyUp}, {"rust.clippy", "clippy::too_many_arguments", RefTidyUp},
		{"rust.clippy", "clippy::doc_markdown", RefTidyUp}, {"rust.clippy", "clippy::eq_op", ""},
		{"rust.clippy", "clippy::await_holding_lock", ""}, {"rust.clippy", "clippy::redundant_clone", ""},
		{"rust.clippy", "clippy::mut_mutex_lock", RefTidyUp}, {"rust.clippy", "clippy::transmute_ptr_to_ref", RefTidyUp},
		{"rust.clippy", "clippy::unknown_future_lint", ""},
		{"rust.cargocheck", "unused_variables", RefTidyUp}, {"rust.cargocheck", "non_snake_case", RefTidyUp},
		{"rust.cargocheck", "dead_code", ""}, {"rust.cargocheck", "unused_must_use", ""}, {"rust.cargocheck", "unused_assignments", ""},
		{"rust.rustdoc", "rustdoc::broken_intra_doc_links", RefTidyUp},
		// tsc: unused local names, not unused properties or type errors.
		{"python.ruff", "F842", RefTidyUp}, {"javascript.tsc", "TS6199", RefTidyUp},
		{"javascript.tsc", "TS6133", RefTidyUp}, {"javascript.tsc", "TS6138", ""}, {"javascript.tsc", "TS2322", ""},
		{"javascript.dependency_cruiser", "no-circular", ""},
	}
	g := gradeContext{tools: nil, triage: map[string]string{}, top: map[string]bool{}}
	for _, c := range cases {
		if got := g.observation(gradeObs("t", c.tool, "task", c.rule, "src/a.x", 3)); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.tool, c.rule, got, c.want)
		}
	}
	// A tool finding in the security category keeps its observations on
	// the default list even when the rule is tidy-up by the tool's type.
	sec := gradeContext{tools: nil, triage: map[string]string{}, top: map[string]bool{}, security: map[string]bool{"s1": true}}
	if got := sec.observation(gradeObs("s1", "javascript.eslint", "eslint", "prefer-const", "src/a.ts", 3)); got != "" {
		t.Errorf("security finding folded: %q", got)
	}
	if got := sec.observation(gradeObs("s2", "javascript.eslint", "eslint", "prefer-const", "src/a.ts", 3)); got != RefTidyUp {
		t.Errorf("other observation: %q", got)
	}
	// The other reasons come first: test code, the repository's own
	// choices, an extra check, the noise list.
	tools := &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}}
	rec := gradeContext{tools: tools, triage: map[string]string{}, top: map[string]bool{}}
	for _, c := range []struct {
		o    Observation
		want string
	}{
		{gradeObs("p1", "javascript.eslint", "eslint", "prefer-const", "src/a.test.ts", 3), RefTestCode},
		{gradeObs("p2", "python.ruff", "ruff", "E501", "app/a.py", 3), RefExtraCheck},
		{gradeObs("p3", "javascript.eslint_typed", "eslint-typed", "@typescript-eslint/no-unnecessary-type-assertion", "src/a.ts", 3), RefExtraCheck},
	} {
		if got := rec.observation(c.o); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.o.Tool, c.o.RuleID, got, c.want)
		}
	}
}

// TC-1378: tidy-up is a grade of builder TidyUpSince on. A builder 36
// revision with a tidy-up grade is refused, the same revision without it
// reads as it was stored, and a tool finding takes its observation's grade.
func TestTidyUpOnlyFromItsBuilder(t *testing.T) {
	r := tidyReport()
	if err := validGrades(r, nil); err != nil {
		t.Fatalf("current builder: %v", err)
	}
	if r.Observations[0].Reference != RefTidyUp || r.Findings[0].Reference != RefTidyUp || r.Summary.Areas.ByReason[RefTidyUp] != 1 || r.Summary.Areas.StaticAnalysis != 1 {
		t.Fatalf("graded %+v %+v areas %+v", r.Observations, r.Findings, r.Summary.Areas)
	}
	old := tidyReport()
	old.Builder.Version = "36"
	if err := validGrades(old, nil); err == nil {
		t.Fatal("a builder 36 revision with a tidy-up grade was accepted")
	}
	atBuilder(&old, "36")
	if err := validGrades(old, nil); err != nil || old.Observations[0].Reference != "" || old.Summary.Areas.StaticAnalysis != 2 {
		t.Fatalf("builder 36: %v %+v areas %+v", err, old.Observations, old.Summary.Areas)
	}
}

func tidyReport() Report {
	r := Report{Builder: Builder{Version: BuilderVersion}}
	r.Observations = []Observation{gradeObs("o1", "javascript.eslint", "eslint", "prefer-const", "src/a.ts", 3), gradeObs("o2", "go.staticcheck", "staticcheck", "U1000", "internal/a.go", 5)}
	r.Findings = []Finding{{ID: "f1", ObservationIDs: []string{"o1"}}, {ID: "f2", ObservationIDs: []string{"o2"}}}
	gradeResults(&r, nil)
	r.Summary.Areas = computeAreas(r)
	return r
}

// optionsRecord is an options edition record (A177) of the given files.
func optionsRecord(files ...toolsettings.File) *toolsettings.Record {
	for i := range files {
		files[i].SHA256 = strings.Repeat("a", 64)
	}
	return &toolsettings.Record{Edition: toolsettings.OptionsEdition, Files: files, Unread: []toolsettings.Unread{}}
}

// TC-1481: with an options edition record a type-aware ESLint result is on
// the default list only where an ESLint configuration that applies to it
// shows type-checked rules; elsewhere, and where no configuration applies,
// it is an extra check. A record without options keeps the earlier rule
// (a configuration is enough).
func TestTypedESLintFollowsTheTypeCheckedSign(t *testing.T) {
	rec := optionsRecord(
		toolsettings.File{Path: "web/eslint.config.js", Settings: []toolsettings.Setting{{Tool: toolsettings.ESLint}}},
		toolsettings.File{Path: "api/eslint.config.mjs", Settings: []toolsettings.Setting{{Tool: toolsettings.ESLint, Options: []string{toolsettings.OptionTypeChecked}}}},
	)
	earlier := &toolsettings.Record{Files: []toolsettings.File{
		{Path: "web/eslint.config.js", SHA256: strings.Repeat("a", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.ESLint}}},
	}, Unread: []toolsettings.Unread{}}
	typed := func(id, path string) Observation {
		return gradeObs(id, "javascript.eslint_typed", "eslint-typed", "@typescript-eslint/no-floating-promises", path, 3)
	}
	cases := []struct {
		o    Observation
		rec  *toolsettings.Record
		want string
	}{
		{typed("t1", "web/src/a.ts"), rec, RefExtraCheck},
		{typed("t2", "api/src/a.ts"), rec, ""},
		{typed("t3", "cli/a.ts"), rec, RefExtraCheck},
		{typed("t4", "web/src/a.ts"), earlier, ""},
		{typed("t5", "web/src/a.ts"), nil, ""},
		// The plain ESLint baseline is CODEYE's own selection and keeps its
		// rules.
		{gradeObs("t6", "javascript.eslint", "eslint", "no-useless-assignment", "web/src/a.ts", 3), rec, ""},
	}
	for _, c := range cases {
		g := gradeContext{tools: c.rec, triage: map[string]string{}, top: map[string]bool{}}
		if got := g.observation(c.o); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.o.ID, c.o.Location.Path, got, c.want)
		}
	}
}

// TC-1482: with an options edition record a mypy result follows the mypy
// configuration of its file: a code the configuration disables there, or
// a module whose errors it ignores, is repository_turned_off; a result the
// analyzer marks as reported only with check_untyped_defs is an extra
// check unless that configuration checks untyped definitions for the
// module. Without the record's options, or without the mark, nothing
// changes.
func TestMypyFollowsTheRepositoryOptions(t *testing.T) {
	rec := optionsRecord(
		toolsettings.File{Path: "pyproject.toml", Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy, Off: []string{"var-annotated"}, Modules: []toolsettings.Module{
			{Patterns: []string{"app.core.*"}, Options: []string{toolsettings.OptionCheckUntypedDefs}},
			{Patterns: []string{"app.vendored_copy"}, Options: []string{toolsettings.OptionIgnoreErrors}},
			{Patterns: []string{"app.views"}, Off: []string{"union-attr"}},
		}}}},
		toolsettings.File{Path: "tools/mypy.ini", Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy, Options: []string{toolsettings.OptionCheckUntypedDefs}}}},
	)
	earlier := &toolsettings.Record{Files: []toolsettings.File{
		{Path: "pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy}}},
	}, Unread: []toolsettings.Unread{}}
	undecided := optionsRecord(
		toolsettings.File{Path: "pyproject.toml", Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy}}},
		toolsettings.File{Path: "svc/pyproject.toml", Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy, Options: []string{toolsettings.OptionUndecided}}, {Tool: toolsettings.Ruff}}},
	)
	mypy := func(id, rule, path string, untyped bool) Observation {
		o := gradeObs(id, "python.mypy", "mypy", rule, path, 7)
		if untyped {
			o.extraOption = obsdoc.ExtraOptionCheckUntypedDefs
		}
		return o
	}
	cases := []struct {
		o    Observation
		rec  *toolsettings.Record
		want string
	}{
		{mypy("m1", "var-annotated", "app/db.py", false), rec, RefRepositoryOff},
		{mypy("m2", "operator", "app/db.py", true), rec, RefExtraCheck},
		{mypy("m3", "operator", "app/db.py", false), rec, ""},
		{mypy("m4", "operator", "app/core/calc.py", true), rec, ""},
		{mypy("m5", "operator", "app/vendored_copy.py", false), rec, RefRepositoryOff},
		{mypy("m6", "union-attr", "app/views.py", false), rec, RefRepositoryOff},
		{mypy("m7", "union-attr", "app/models.py", false), rec, ""},
		{mypy("m8", "operator", "tools/gen.py", true), rec, ""},
		{mypy("m9", "var-annotated", "app/db.py", true), earlier, ""},
		{mypy("m10", "operator", "app/db.py", true), nil, ""},
		// Deeper than the module depth bound with module sections: not
		// decided, like an unread configuration.
		{mypy("m12", "operator", strings.Repeat("d/", toolsettings.MaxModuleDepth)+"x.py", false), rec, RefExtraCheck},
		// No configuration: an extra check as before.
		{mypy("m11", "operator", "x.py", false), optionsRecord(), RefExtraCheck},
		// A nearer configuration whose mypy options could not be read is
		// undecided; the farther one does not replace it.
		{mypy("m13", "operator", "svc/a.py", false), undecided, RefExtraCheck},
		{mypy("m14", "operator", "a.py", false), undecided, ""},
	}
	for _, c := range cases {
		g := gradeContext{tools: c.rec, triage: map[string]string{}, top: map[string]bool{}}
		if got := g.observation(c.o); got != c.want {
			t.Errorf("%s %s %s: %q, want %q", c.o.ID, c.o.RuleID, c.o.Location.Path, got, c.want)
		}
	}
}

// TC-1483: with an options edition record a pyright rule the nearest
// pyright configuration sets to false or "none" is repository_turned_off;
// other rules are on the default list, and an earlier record keeps the
// earlier rule. The mark extra_option is read at build time and never
// stored in the report.
func TestPyrightRulesTurnedOffAndTheMarkIsNotStored(t *testing.T) {
	rec := optionsRecord(toolsettings.File{Path: "pyrightconfig.json", Settings: []toolsettings.Setting{{Tool: toolsettings.Pyright, Off: []string{"reportOptionalMemberAccess"}}}})
	earlier := &toolsettings.Record{Files: []toolsettings.File{
		{Path: "pyrightconfig.json", SHA256: strings.Repeat("a", 64), Settings: []toolsettings.Setting{{Tool: toolsettings.Pyright}}},
	}, Unread: []toolsettings.Unread{}}
	off := gradeObs("p1", "python.pyright", "pyright", "reportOptionalMemberAccess", "app/a.py", 2)
	on := gradeObs("p2", "python.pyright", "pyright", "reportCallIssue", "app/a.py", 2)
	for _, c := range []struct {
		o    Observation
		rec  *toolsettings.Record
		want string
	}{{off, rec, RefRepositoryOff}, {on, rec, ""}, {off, earlier, ""},
		// A pyright configuration that could not be read is undecided.
		{on, optionsRecord(toolsettings.File{Path: "pyrightconfig.json", Settings: []toolsettings.Setting{{Tool: toolsettings.Pyright, Options: []string{toolsettings.OptionUndecided}}}}), RefExtraCheck}} {
		g := gradeContext{tools: c.rec, triage: map[string]string{}, top: map[string]bool{}}
		if got := g.observation(c.o); got != c.want {
			t.Errorf("%s: %q, want %q", c.o.ID, got, c.want)
		}
	}
	marked := gradeObs("m1", "python.mypy", "mypy", "operator", "app/a.py", 2)
	marked.extraOption = obsdoc.ExtraOptionCheckUntypedDefs
	b, err := json.Marshal(marked)
	if err != nil || strings.Contains(string(b), "extra") || strings.Contains(string(b), obsdoc.ExtraOptionCheckUntypedDefs) {
		t.Errorf("stored observation %s %v", b, err)
	}
}

// TC-1482: the mypy configuration is matched once per file, not per
// result: grading many results of a few files with many module sections
// looks the configuration up once for each file (a lookup stores its
// answer), so the work grows with files × sections, not results × sections.
func TestMypyConfigurationOncePerFile(t *testing.T) {
	var modules []toolsettings.Module
	for i := range 200 {
		modules = append(modules, toolsettings.Module{Patterns: []string{fmt.Sprintf("pkg.m%d.*", i), "pkg.*.gen"}, Off: []string{"misc"}})
	}
	rec := optionsRecord(toolsettings.File{Path: "pyproject.toml", Settings: []toolsettings.Setting{{Tool: toolsettings.Mypy, Modules: modules}}})
	c := gradeContext{tools: rec, mypy: map[string]mypyFile{}, triage: map[string]string{}, top: map[string]bool{}}
	for i := range 5000 {
		o := gradeObs(fmt.Sprintf("m%d", i), "python.mypy", "mypy", "misc", fmt.Sprintf("pkg/m%d/a.py", i%20), i+1)
		if got := c.observation(o); got != RefRepositoryOff {
			t.Fatalf("%s: %q", o.ID, got)
		}
	}
	if len(c.mypy) != 20 {
		t.Errorf("lookups %d, want one per file (20)", len(c.mypy))
	}
}

// TC-1596: a diagnostic in a file whose name says it is test support (a
// fixture or a mock next to product code) is graded test_or_example_code and
// is not on the default list; the same rule in a product file stays. A
// revision stored before the rule opens: reading checks reason codes only,
// build-time validation holds the rule.
func TestTestSupportNamedFilesAreGradedTestCode(t *testing.T) {
	obs := []Observation{
		gradeObs("s1", "go.staticcheck", "staticcheck", "SA4006", "web/src/terminal-view-fixture.ts", 1),
		gradeObs("s2", "go.staticcheck", "staticcheck", "SA4006", "web/src/terminal-view.ts", 1),
		gradeObs("s3", "go.staticcheck", "staticcheck", "SA4006", "app/api.mock.py", 1),
	}
	var findings []Finding
	for _, o := range obs {
		findings = append(findings, Finding{ID: "f" + o.ID, ObservationIDs: []string{o.ID}, Disposition: "open"})
	}
	r := Report{Observations: obs, Findings: findings}
	gradeResults(&r, &toolsettings.Record{Files: []toolsettings.File{}, Unread: []toolsettings.Unread{}})
	for i, want := range []string{RefTestCode, "", RefTestCode} {
		if r.Observations[i].Reference != want || r.Findings[i].Reference != want {
			t.Errorf("%s: observation %q finding %q, want %q", r.Observations[i].Location.Path, r.Observations[i].Reference, r.Findings[i].Reference, want)
		}
	}
	if a := computeAreas(r); a.StaticAnalysis != 1 || a.Reference != 2 || a.ByReason[RefTestCode] != 2 {
		t.Errorf("areas %+v", *a)
	}

	stored := exampleReport(t)
	stored.Observations = slices.Clone(stored.Observations)
	set := false
	for i, o := range stored.Observations {
		if !o.Suppressed && o.Location != nil && o.Reference == "" && o.Tool != "any.gitleaks" && o.Metric == nil {
			loc := *o.Location
			loc.Path = "web/src/terminal-view-fixture.ts"
			stored.Observations[i].Location = &loc
			set = true
			break
		}
	}
	if !set {
		t.Skip("the example has no default-list observation to move")
	}
	if err := ValidateStored(stored); err != nil {
		t.Errorf("a stored revision graded before the rule does not open: %v", err)
	}
	if err := ValidateBuilt(stored); err == nil {
		t.Error("build-time validation accepted a default-list diagnostic in a test-support file")
	}
}

package stages

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gograph"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func ptr[T any](v T) *T { return &v }

// putTask adds a finished tool task with one artifact.
func putTask(t *testing.T, w *toolWork, key string, stage domain.Stage, status domain.TaskStatus, reason, media string, doc any) {
	t.Helper()
	r := analysis.TaskResult{Status: status, Reason: reason}
	if doc != nil {
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "doc.json")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		r.Artifacts = []analysis.ArtifactFile{{Path: p, Role: "observations", MediaType: media}}
	}
	w.put(analysis.TaskSpec{Key: key, Stage: stage}, r)
}

func (f facts) text() string {
	var b strings.Builder
	for _, s := range f.Sections {
		b.WriteString("## " + s.Title + "\n" + strings.Join(s.Lines, "\n") + "\n")
	}
	return b.String()
}

func TestEmptyResultsNeedACompleteParse(t *testing.T) {
	rev := domain.NewAnalysisRevision(domain.Digest(nil))
	clean := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "python.ruff"}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded, ExitClass: obsdoc.ExitSuccessWithoutFindings}}
	clean.Parse.OK = true
	partial := clean
	partial.Outcome.PartialParse = true
	bad := clean
	bad.Parse.OK = false
	mismatch := clean
	mismatch.Outcome.ExitClass = obsdoc.ExitSuccessWithFindings
	for name, result := range map[string]any{"clean": clean, "partial": partial, "broken": bad, "inconsistent": mismatch, "absent": nil} {
		t.Run(name, func(t *testing.T) {
			w := &toolWork{job: analysis.Job{Revision: &rev}, results: map[string]analysis.TaskResult{}}
			putTask(t, w, "ruff", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, result)
			note := w.tools(nil)[0].Str("note")
			if strings.Contains(note, "진단 0건") != (name == "clean") || strings.Contains(note, "진단 수 미확인") != (name != "clean") {
				t.Fatal(note)
			}
		})
	}
}

// TC-1708: a stage is handed what the platform's tools found for it: the
// results the report shows first under ids a judgement names, the rest by
// counts, and the measurements with the structure.
func TestToolResultsOfAStage(t *testing.T) {
	snap := testSnapshot(t, map[string]string{"app/a.py": "import os\nprint(1)\nx = 1\n", "app/b.py": "y = 1\n", "README.md": "# shop\n"})
	w := &toolWork{job: analysis.Job{Snapshot: snap}, results: map[string]analysis.TaskResult{}}
	sha, _ := newPlaces(snap).sha("app/a.py")
	loc := func(line int) *obsdoc.Location {
		return &obsdoc.Location{Path: "app/a.py", StartLine: line, StartCol: 1, EndLine: line, EndCol: 2, ColumnUnit: "byte", BlobSHA256: sha}
	}
	putTask(t, w, "env.discover", domain.StageEnvironment, domain.TaskSucceeded, "", envdoc.MediaType, envdoc.Document{Modules: []envdoc.Module{{Path: ".", Ecosystem: "python", InScope: true}},
		Environment: &envdoc.Environment{Requirements: []envdoc.Requirement{{Tool: "python", Constraint: ">=3.11", Source: envdoc.Location{Path: "pyproject.toml", StartLine: 4, EndLine: 4}}},
			Observations: []envdoc.Observation{{Tool: "python", Status: "observed", Version: ptr("3.12.1")}, {Tool: "go", Status: "not_found"}}}})
	putTask(t, w, "docs.discover", domain.StageDocuments, domain.TaskSucceeded, "", envdoc.MediaType, envdoc.Document{Documents: &envdoc.Documents{Items: []envdoc.Doc{{Path: "README.md", Class: "readme", LineCount: ptr(1)}}}})
	putTask(t, w, "deps.python", domain.StageEnvironment, domain.TaskFailed, "dependencies_partial", depdoc.MediaType, depdoc.Record{Module: depdoc.Module{Path: "."}, Manager: depdoc.Manager{Name: "uv"}, State: "partial",
		Counts: depdoc.Counts{Declared: ptr(3), Prepared: 2, Failed: 1}, FailedItems: []depdoc.Failed{{Name: "oddlib", Reason: "not_found"}}})
	analyzer := func(id, purpose string) obsdoc.Document {
		return obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: id, Purpose: purpose}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Coverage: obsdoc.Coverage{ProcessedPaths: []string{"app/a.py"}}}
	}
	bandit := analyzer("python.bandit", "")
	bandit.Observations = []obsdoc.Observation{
		{ID: "o1", RuleID: "B602", Category: "security", RawSeverity: ptr("HIGH"), RawConfidence: ptr("HIGH"), RawMessage: "shell=True", Location: loc(2)},
		{ID: "o2", RuleID: "B404", Category: "security", RawSeverity: ptr("LOW"), RawConfidence: ptr("HIGH"), RawMessage: "import of subprocess", Location: loc(1)},
		{ID: "o3", RuleID: "B404", Category: "security", RawSeverity: ptr("LOW"), RawMessage: "silenced", Location: loc(3), Suppressed: true},
	}
	putTask(t, w, "bandit", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, bandit)
	putTask(t, w, "mypy.m02", domain.StageStaticAnalysis, domain.TaskFailed, "analyzer_error", "", nil)
	putTask(t, w, "mypy.m01", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, analyzer("python.mypy", ""))
	putTask(t, w, "pyright", domain.StageStaticAnalysis, domain.TaskUnsupported, "tool_not_configured", "", nil)
	patterns := analyzer("any.opengrep", "")
	patterns.Observations = []obsdoc.Observation{{ID: "g1", RuleID: "python.taint.ssrf", Category: "security", RawSeverity: ptr("ERROR"), RawMessage: "request input reaches a URL", Location: loc(2)}}
	putTask(t, w, "opengrep", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, patterns)
	leaks := analyzer("any.gitleaks", obsdoc.PurposeSecrets)
	leaks.Observations = []obsdoc.Observation{{ID: "s1", RuleID: "generic", RawMessage: "secret", Location: loc(3)}}
	putTask(t, w, "gitleaks", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, leaks)
	lizard := analyzer("any.lizard", obsdoc.PurposeMetrics)
	lizard.Observations = []obsdoc.Observation{
		{ID: "m1", RuleID: "ccn", RawMessage: "small", Location: loc(1), Metric: &obsdoc.Metric{Name: "cyclomatic_complexity", Value: 16, Threshold: 15}},
		{ID: "m2", RuleID: "ccn", RawMessage: "big", Location: loc(2), Metric: &obsdoc.Metric{Name: "cyclomatic_complexity", Value: 40, Threshold: 15}},
	}
	putTask(t, w, "lizard", domain.StageStructure, domain.TaskSucceeded, "", analysis.MediaObservations, lizard)
	copies := analyzer("any.jscpd", obsdoc.PurposeMetrics)
	copies.Observations = []obsdoc.Observation{{ID: "d1", RuleID: "dup", Location: loc(1), Metric: &obsdoc.Metric{Name: "duplicated_lines", Value: 12, Threshold: 5}, Related: []obsdoc.Related{{Location: loc(3)}}}}
	putTask(t, w, "jscpd", domain.StageStructure, domain.TaskSucceeded, "", analysis.MediaObservations, copies)
	putTask(t, w, "go-vet", domain.StageStaticAnalysis, domain.TaskSucceeded, "", gograph.MediaType, gograph.Document{Module: "example.com/x", Edges: []gograph.Edge{{From: "x/a", To: "x/b", Kind: "production"}, {From: "x/a", To: "x/t", Kind: "test"}}})
	putTask(t, w, "test.python", domain.StageTest, domain.TaskFailed, "tests_failed", resultdoc.MediaType, resultdoc.Document{Runner: "pytest", Counts: resultdoc.Counts{Passed: 3, Failed: 1}, Cases: []resultdoc.Case{{Name: "test_total", Status: "failed", Path: "app/b.py", Line: 1}, {Name: "test_ok", Status: "passed"}}})

	has := func(stage string, want ...string) {
		t.Helper()
		got := w.of(stage).text()
		for _, s := range want {
			if !strings.Contains(got, s) {
				t.Errorf("%s has no %q:\n%s", stage, s, got)
			}
		}
	}
	has("environment", `"path":"."`, "python >=3.11 pyproject.toml:4", `"python":"3.12.1"`, `"go":"not_found"`)
	has("documents", "찾은 문서 1개", "README.md readme 1줄")
	has("build", ".(uv): partial, 받음 2, 적힌 수 3, 못 받음 1", "oddlib not_found")
	has("structure", "복잡한 함수 2곳\napp/a.py:2 cyclomatic_complexity 40", "app/a.py:1 = app/a.py:3 (12줄)", "Go 패키지의 의존 1개(example.com/x)\nx/a -> x/b")
	has("test", "pytest 통과 3, 실패 1", "실패 test_total app/b.py:1")
	has("summary")

	s := w.of("static_analysis")
	text := s.text()
	if !strings.Contains(text, "F1 python.bandit B602 app/a.py:2 ") || strings.Contains(text, "silenced") || !strings.Contains(text, "비밀 값 검사 결과 1건") || strings.Contains(text, "cyclomatic") {
		t.Errorf("%s", text)
	}
	if !strings.Contains(text, "python.bandit B404: 1건, 예 app/a.py:1") {
		t.Errorf("what is not shown first is counted: %s", text)
	}
	if !strings.Contains(text, "코드를 읽고 맞는지 정할 패턴 검사 결과 1건") || !strings.Contains(text, "F2 any.opengrep python.taint.ssrf app/a.py:2 ") || strings.Contains(text, "any.opengrep python.taint.ssrf: ") {
		t.Errorf("rows of a noisy rule are handed over under ids: %s", text)
	}
	if len(s.Order) != 3 || s.Findings["F1"].TaskKey != "bandit" || s.Findings["F1"].ObservationID != "o1" || s.Findings["F2"].ObservationID != "g1" || s.Findings["F3"].ObservationID != "s1" {
		t.Errorf("%v %v", s.Order, s.Findings)
	}
	went := map[string]string{}
	for _, e := range s.Entries["tools"] {
		went[e["name"].(string)] = e["result"].(string) + " " + e["note"].(string)
	}
	if !strings.HasPrefix(went["pyright"], "missing ") || !strings.HasPrefix(went["mypy"], "ran ") || !strings.Contains(went["mypy"], "작업 2개 가운데 1개만") || !strings.Contains(went["bandit"], "파일 1개") || went["lizard"] == "" {
		t.Errorf("%v", went)
	}
	// What the platform records by itself is not asked of the conversation:
	// with every result judged the stage can end.
	p := testGuide(t)
	st := p.Stage("static_analysis")
	judged := map[string][]guide.Entry{"judgements": {{"id": "all", "finding_ids": []any{"F1", "F2", "F3"}, "verdict": "skip"}}}
	if gaps := p.Missing(st, &guide.Result{}, s.known(judged), nil, s.Order); len(gaps) != 0 {
		t.Errorf("left open: %v", gaps)
	}
	if own := s.known(map[string][]guide.Entry{"tools": {{"name": "own", "result": "failed"}}}); len(own["tools"]) != 1 {
		t.Errorf("the conversation's own list stands: %v", own)
	}
	b := p.NewBook(st, nil, w.world())
	for _, e := range s.Entries["tools"] {
		if err := b.Put("tools", e); err != nil {
			t.Error(err)
		}
	}
}

func TestStageNamesSplitPackagesAndUnfinishedWork(t *testing.T) {
	w := &toolWork{results: map[string]analysis.TaskResult{}}
	putTask(t, w, "test.go.p01", domain.StageTest, domain.TaskSucceeded, "", resultdoc.MediaType, resultdoc.Document{Runner: "go", Counts: resultdoc.Counts{Passed: 3, Skipped: 1}})
	putTask(t, w, "test.go.p02", domain.StageTest, domain.TaskTimedOut, "timeout", resultdoc.MediaType, nil)
	putTask(t, w, "test.go.p03", domain.StageTest, domain.TaskFailed, "test_command_failed", resultdoc.MediaType, resultdoc.Document{Runner: "go", Counts: resultdoc.Counts{Failed: 1}, Cases: []resultdoc.Case{{Status: "failed", Name: "TestNew"}}})
	putTask(t, w, "test.go.p04", domain.StageTest, domain.TaskUnsupported, "no_tests_executed", resultdoc.MediaType, resultdoc.Document{Runner: "go", Counts: resultdoc.Counts{Skipped: 1}})
	w.specs[1].Title = "Go 테스트 2/4 · ./api/..."
	text := w.of("test").text()
	for _, want := range []string{"Go 테스트 4묶음 중 집계 3 · 미집계 1 · 통과 3 · 실패 1 · 건너뜀 2", "실패 TestNew", "test.go.p02", "./api/..."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
}

func TestAppGetsPreparationAndRunResultsForEachModule(t *testing.T) {
	w := &toolWork{results: map[string]analysis.TaskResult{}}
	cache := "rust/cargo"
	putTask(t, w, "deps.rust.m01", domain.StageEnvironment, domain.TaskSucceeded, "", depdoc.MediaType, depdoc.Record{Module: depdoc.Module{Path: "demo"}, Manager: depdoc.Manager{Name: "cargo"}, State: depdoc.StatePrepared, Cache: depdoc.Cache{Kind: depdoc.CacheShared, Key: &cache}, Counts: depdoc.Counts{Prepared: 3}})
	putTask(t, w, "deps.javascript", domain.StageEnvironment, domain.TaskSucceeded, "", depdoc.MediaType, depdoc.Record{Module: depdoc.Module{Path: "ui"}, Manager: depdoc.Manager{Name: "npm"}, State: depdoc.StatePrepared, Cache: depdoc.Cache{Kind: depdoc.CacheAttempt}, InstalledDirs: []string{"ui/node_modules"}})
	putTask(t, w, "test.rust.m01", domain.StageTest, domain.TaskFailed, "test_command_failed", "", nil)
	putTask(t, w, "test.javascript-unit", domain.StageTest, domain.TaskUnsupported, "test_tool_unavailable", "", nil)
	for key, dir := range map[string]string{"test.rust.m01": "[REDACTED]/demo", "test.javascript-unit": "/unrelated/host/path"} {
		r := w.results[key]
		r.Executions = []analysis.Execution{{Name: "test.run", Result: executor.Result{Command: executor.CommandRecord{Dir: dir}}}}
		w.results[key] = r
	}
	for _, stage := range []string{"build", "app", "test"} {
		text := w.of(stage).text()
		if strings.Contains(text, "/unrelated/") || strings.Contains(text, cache) {
			t.Fatal(text)
		}
		if stage != "test" && (!strings.Contains(text, "demo(cargo)") || !strings.Contains(text, "자동 검사용 공유 캐시") || !strings.Contains(text, "ui(npm)") || !strings.Contains(text, "자동 검사 사본에 설치")) {
			t.Fatal(text)
		}
		if stage != "build" && (!strings.Contains(text, `실행 폴더 "demo"`) || !strings.Contains(text, "test.rust.m01") || !strings.Contains(text, "test.javascript-unit")) {
			t.Fatal(text)
		}
	}
}

func TestPreparationShowsManagerVersionWithTheAffectedModule(t *testing.T) {
	w := &toolWork{results: map[string]analysis.TaskResult{}}
	const reason = "package_engine_mismatch"
	putTask(t, w, "deps.javascript.m01", domain.StageEnvironment, domain.TaskFailed, reason, depdoc.MediaType,
		depdoc.Record{Module: depdoc.Module{Path: "ui", Ecosystem: "javascript"}, Manager: depdoc.Manager{Name: "pnpm", Version: ptr("11.1.0")}, Reason: ptr(reason), State: depdoc.StateFailed})
	putTask(t, w, "deps.javascript.m02", domain.StageEnvironment, domain.TaskSucceeded, "", depdoc.MediaType,
		depdoc.Record{Module: depdoc.Module{Path: "site", Ecosystem: "javascript"}, Manager: depdoc.Manager{Name: "npm", Version: ptr("10.0.1")}, State: depdoc.StatePrepared, InstalledDirs: []string{"site/node_modules"}})
	if strings.Contains(w.of("build").text(), "11.1.0") {
		t.Fatal("changed the legacy prompt")
	}
	rev := domain.NewAnalysisRevision(domain.Digest(nil))
	w.job.Revision = &rev
	for _, stage := range []string{"build", "static_analysis", "app"} {
		lines := strings.Split(w.of(stage).text(), "\n")
		var failed, prepared bool
		for _, line := range lines {
			if strings.Contains(line, "ui(pnpm)") {
				failed = strings.Contains(line, "11.1.0") && strings.Contains(line, "버전") && strings.Contains(line, "맞지 않음") && !strings.Contains(line, "10.0.1")
			}
			if strings.Contains(line, "site(npm)") {
				prepared = strings.Contains(line, "10.0.1") && !strings.Contains(line, "11.1.0")
			}
		}
		if !failed || !prepared {
			t.Errorf("missing version or wrong module in %s: %v", stage, lines)
		}
	}
}

package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func TestWithTestsReportRequiresAcceptedExecution(t *testing.T) {
	for _, tc := range []struct {
		name, taskStatus, want string
		exit                   *int
		unsupported            bool
	}{
		{name: "verified zero exit", taskStatus: "succeeded", exit: new(0), want: TestPassed},
		{name: "reported success without execution", taskStatus: "succeeded", want: TestNotRun},
		{name: "policy skipped", taskStatus: "skipped_policy", want: TestNotRun},
		{name: "verified failure", taskStatus: "failed", exit: new(1), want: TestFailed},
		{name: "one test unavailable", taskStatus: "succeeded", exit: new(0), unsupported: true, want: TestPartial},
	} {
		t.Run(tc.name, func(t *testing.T) {
			specs := []taskSpec{goVet(t), {key: "test.go", status: tc.taskStatus, required: true}}
			if tc.unsupported {
				specs = append(specs, taskSpec{key: "test.python.omitted", status: "unsupported"})
			}
			f := newFixture(t, specs...)
			f.in.Run.Profile = "with-tests"
			for i := 1; i < len(f.in.Tasks); i++ {
				f.in.Tasks[i].Stage = string(domain.StageTest)
			}
			if tc.exit != nil {
				var manifest analysis.ResultManifest
				if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &manifest); err != nil {
					t.Fatal(err)
				}
				if tc.unsupported {
					reason := analysis.ReasonTestModuleLimit
					manifest.Tasks[2].Reason = &reason
					manifest.Tasks[2].OmittedModules = []string{"packages/z"}
					f.in.Tasks[2].Reason = &reason
				}
				manifest.Tasks[1].Executions = []analysis.ManifestExecution{{
					Name: "test.run", Status: executor.StatusExited, ExitCode: tc.exit, Cleanup: executor.CleanupConfirmed,
					Command: analysis.ManifestCommand{Argv: []string{"go", "test", "./..."}, Dir: ".", EnvKeys: []string{}},
				}}
				f.setManifest(t, manifest)
			}
			r := build(t, f.in, DefaultRegistry())
			for _, language := range r.StaticAnalysis.Languages {
				for _, tool := range language.Tools {
					if testTaskKey(tool.TaskKey) {
						t.Fatalf("test execution leaked into static analysis: %s", tool.TaskKey)
					}
				}
			}
			if r.Coverage.TestStatus != tc.want || has(r.Limitations, LimArtifactMissing+":test.go") || has(r.Coverage.Notes, NoteNoTestsPlanned) {
				t.Fatalf("test coverage = %s, limitations = %v, notes = %v", r.Coverage.TestStatus, r.Limitations, r.Coverage.Notes)
			}
			if has(r.Limitations, LimTestExecutionUnverified) != (tc.taskStatus == "succeeded" && tc.exit == nil) {
				t.Fatalf("test limitations = %v", r.Limitations)
			}
			if tc.want != TestPassed && r.Status == StatusCompleted {
				t.Fatal("a run with incomplete tests received a completed report")
			}
			projected := Project(r, false)
			if err := ValidateBuilt(projected); err != nil {
				t.Fatal(err)
			}
			digest := strings.Repeat("0", 64)
			for _, level := range []string{DetailSummary, DetailFull} {
				html, err := RenderHTMLAt(projected, digest, Korean, level)
				md := RenderMarkdownAt(projected, digest, Korean, level)
				want := Korean.Label("tests.summary." + tc.want)
				if tc.taskStatus == "skipped_policy" {
					want = Korean.Label("tests.not_started")
				}
				if err != nil || !strings.Contains(string(html), want) || !strings.Contains(string(md), want) {
					t.Fatalf("missing test result in %s exports (%v)", level, err)
				}
			}
		})
	}
}

func TestSplitTestTotalsKeepPartialAndFailureDistinct(t *testing.T) {
	r := Report{}
	r.Inputs.Profile = domain.ProfileWithTests
	r.Coverage.TestStatus = TestPartial
	r.Tasks = []Task{
		{Key: "test.go.p01", Status: "succeeded"},
		{Key: "test.go.p02", Status: "timed_out", Reason: new("timeout")},
		{Key: "test.go.p03", Status: "succeeded"},
	}
	for _, k := range []string{"test.go.p01", "test.go.p03"} {
		r.Executions = append(r.Executions, Execution{TaskKey: k, Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(0), Cwd: ".",
			Argv:      []string{"go", "test", "-json", "-race", "./books/..."},
			TestCases: &TestCaseResults{Runner: "go", Counts: resultdoc.Counts{Passed: 3, Skipped: 1}}})
	}
	if got := overallTestStatus(r.Tasks, testExecutions(r.Executions)); got != TestPartial {
		t.Fatal(got)
	}
	part := secView{view: view{L: Korean, R: r}}.TestRunPart()
	if !strings.Contains(part.Fold, "Go 테스트 3묶음 중 집계 2 · 미집계 1 · 통과 6 · 실패 0 · 건너뜀 2") || len(part.Table.Rows) != 3 {
		t.Fatalf("partial: %v", part)
	}
	r.Tasks[2].Status = "failed"
	r.Executions[1].TestCases.Counts.Failed = 1
	r.Coverage.TestStatus = overallTestStatus(r.Tasks, testExecutions(r.Executions))
	part = secView{view: view{L: Korean, R: r}}.TestRunPart()
	if r.Coverage.TestStatus != TestFailed || !strings.Contains(part.Fold, "미집계 1 · 통과 6 · 실패 1 · 건너뜀 2") {
		t.Fatalf("failed: %s", part.Fold)
	}
	r.Tasks = []Task{{Key: "test.go.p04", Status: "unsupported", Reason: new("no_tests_executed")}}
	r.Executions = []Execution{{TaskKey: "test.go.p04", Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(0), TestCases: &TestCaseResults{Runner: "go", Counts: resultdoc.Counts{Skipped: 1}}}}
	r.Coverage.TestStatus = overallTestStatus(r.Tasks, testExecutions(r.Executions))
	part = secView{view: view{L: Korean, R: r}}.TestRunPart()
	if r.Coverage.TestStatus != TestNotRun || !strings.Contains(part.Fold, "Go 테스트 1묶음 중 집계 1 · 미집계 0 · 통과 0 · 실패 0 · 건너뜀 1") {
		t.Fatalf("all skipped: %s", part.Fold)
	}
	if got := goTestTargets([]string{"unshare", "go", "test", "-json", "-run", "Ignore", "./alpha/...", "./beta"}); got != "./alpha/... ./beta" {
		t.Errorf("targets %q", got)
	}
	if got := goTestTargets([]string{"./../outside"}); got != "" {
		t.Fatal(got)
	}
}

func TestUnittestDirectoryInReport(t *testing.T) {
	for _, tc := range []struct {
		start, want string
	}{
		{"scripts", "app/scripts"},
		{"checks/more", "app/checks/more"},
		{"./-checks", "app/-checks"},
		{"tests", "app"},
		{".", "app"},
		{"../other", "app"},
		{"[REDACTED]", "app"},
	} {
		r := Report{}
		r.Inputs.Profile = domain.ProfileWithTests
		const key = "test.python.m01.dir01"
		r.Tasks = []Task{{Key: key, Status: "succeeded"}}
		r.Executions = []Execution{{
			TaskKey: key, Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(0), Cwd: "app",
			Argv:      []string{"launcher", "python", "-B", "-m", "unittest", "discover", "--verbose", "-s", tc.start, "-t", "."},
			TestCases: &TestCaseResults{Runner: "unittest", Counts: resultdoc.Counts{Passed: 3}},
		}}
		r.Coverage.TestStatus = overallTestStatus(r.Tasks, testExecutions(r.Executions))
		rows := secView{view: view{L: Korean, R: r}}.TestRunPart().Table.Rows
		if len(rows) != 1 || rows[0][0].Note != tc.want || !strings.Contains(rows[0][2].Note, "통과 3") {
			t.Errorf("start %q: %+v", tc.start, rows)
		}
	}
}

func TestSeparateRootUnittestFailureInReport(t *testing.T) {
	r := Report{}
	r.Inputs.Profile = domain.ProfileWithTests
	r.Tasks = []Task{{Key: "test.python.m01", Status: "succeeded"}, {Key: "test.python-root.m01", Status: "failed", Reason: new("test_command_failed")}}
	r.Executions = []Execution{
		{TaskKey: r.Tasks[0].Key, Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(0), Cwd: "app", TestCases: &TestCaseResults{Runner: "unittest", Counts: resultdoc.Counts{Passed: 1}}},
		{TaskKey: r.Tasks[1].Key, Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(1), Cwd: "app", TestCases: &TestCaseResults{Runner: "unittest", Counts: resultdoc.Counts{Failed: 1}}},
	}
	r.Coverage.TestStatus = overallTestStatus(r.Tasks, testExecutions(r.Executions))
	part := secView{view: view{L: Korean, R: r}}.TestRunPart()
	if r.Coverage.TestStatus != TestFailed || len(part.Table.Rows) != 2 || part.Table.Rows[0][0].Text != "unittest" ||
		part.Table.Rows[1][0].Text != "unittest · 모듈 최상위" || part.Table.Rows[1][0].Note != "app" || !strings.Contains(part.Table.Rows[1][2].Note, "실패 1") {
		t.Fatalf("separate outcomes: %s %+v", r.Coverage.TestStatus, part.Table)
	}
	r.Tasks[1].Status = "unsupported"
	r.Tasks[1].Reason = new("test_argument_limit")
	if got := overallTestStatus(r.Tasks, testExecutions(r.Executions[:1])); got != TestPartial {
		t.Fatalf("incomplete root group: %s", got)
	}
}

// The two detail levels must each have a consistent overview and case
// table, even for older reports whose navigation derives counts from rows.
func TestPreparedOverviewSharesItsTestResults(t *testing.T) {
	r := exampleReport(t)
	r.Inputs.Profile = domain.ProfileWithTests
	r.Summary.Areas = nil
	r.Coverage.TestStatus = TestFailed
	const key = "test.python.m01"
	const failed = "suite/one+two/테스트"
	r.Tasks = append(r.Tasks, Task{Key: key, Status: "failed", Reason: new("test_command_failed")})
	r.Executions = append(r.Executions, Execution{
		TaskKey: key, Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(1), Cwd: ".",
		TestCases: &TestCaseResults{Runner: "unittest", Counts: resultdoc.Counts{Failed: 1},
			Cases: []resultdoc.Case{{Name: failed, Status: "failed", Path: "app/tests.py", Line: 7}}},
	})
	for _, detail := range []string{DetailSummary, DetailFull} {
		layout := PrepareText(r, "digest", Korean, detail)
		v := layout.v
		table := v.TestRunPart().Table
		rows := v.ReadingOverview()
		if table == nil || len(rows) == 0 || table != v.TestRunPart().Table || &rows[0] != &v.ReadingOverview()[0] {
			t.Fatal("prepared layout rebuilt the test table or overview")
		}
		for _, row := range rows {
			if row.Count != "" && row.Section != SectionCodeReview && v.NavCount(row.Section) != row.Count {
				t.Fatalf("section %s: navigation %q, overview %q", row.Section, v.NavCount(row.Section), row.Count)
			}
		}
		var md, html strings.Builder
		if err := layout.WriteMarkdown(&md); err != nil {
			t.Fatal(err)
		}
		if err := layout.WriteHTML(&html); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(md.String(), failed) || !strings.Contains(html.String(), "suite/<wbr>one&#43;two/<wbr>테스트") {
			t.Fatal("failed test name or path breaks missing")
		}
		without := PrepareText(Project(r, false), "projection", Korean, detail)
		html.Reset()
		if err := without.WriteHTML(&html); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(html.String(), "one&#43;two") || without.v.TestRunPart().Table == table {
			t.Fatal("case data crossed projections")
		}
	}
}

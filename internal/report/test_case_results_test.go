package report

import (
	"bytes"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func caseFixture(t *testing.T, key string) (*testFailureFixture, *resultdoc.Document) {
	t.Helper()
	f := goTestFailureForTask(t, key)
	errout := ArtifactRef{ID: domain.NewID(), Role: analysis.RoleStderr, MediaType: "text/plain", RunID: f.in.Run.ID, AttemptID: f.in.Attempt.ID, SHA256: domain.Digest(nil)}
	f.in.Artifacts = append(f.in.Artifacts, errout)
	f.manifest.Tasks[0].Executions[1].StderrArtifactID = &errout.ID
	doc := resultdoc.Document{SchemaVersion: resultdoc.Version, RunID: f.in.Run.ID, AttemptID: f.in.Attempt.ID, Snapshot: f.in.Snapshot.ManifestDigest, TaskKey: key, Runner: "go",
		StdoutSHA256: f.log.SHA256, StderrSHA256: errout.SHA256, Counts: resultdoc.Counts{Failed: 1}, Cases: []resultdoc.Case{{Name: "TestDistinctCase", Path: testFailureFixturePath, Line: 3, Status: resultdoc.Failed}}}
	return f, &doc
}

func (f *testFailureFixture) bindCases(t *testing.T, doc *resultdoc.Document) {
	t.Helper()
	raw := canonical(t, doc)
	data := ArtifactRef{ID: domain.NewID(), RunID: doc.RunID, AttemptID: doc.AttemptID, Role: "other", MediaType: resultdoc.MediaType, SHA256: domain.Digest(raw), SizeBytes: int64(len(raw))}
	f.in.Artifacts = append(f.in.Artifacts, data)
	f.in.Bodies[data.ID] = raw
	f.manifest.Tasks[0].Artifacts = []analysis.ManifestArtifact{{ArtifactID: data.ID, Role: data.Role, MediaType: data.MediaType, SHA256: data.SHA256, SizeBytes: data.SizeBytes}}
	f.setManifest(t, f.manifest)
}

func TestSplitCaseDocumentsMatchTheirExecution(t *testing.T) {
	const key = "test.go.p04"
	for _, tc := range []struct {
		label, pattern, path, runner string
		accepted                     bool
	}{
		{"matches", "./pkg/...", testFailureFixturePath, "go", true},
		{"wrong file", "./pkg/...", "elsewhere/out_test.go", "go", false},
		{"wrong selection", "./...", testFailureFixturePath, "go", false},
		{"wrong runner", "./pkg/...", testFailureFixturePath, "pytest", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f, doc := caseFixture(t, key)
			cmd := &f.manifest.Tasks[0].Executions[1].Command
			cmd.Argv = append(cmd.Argv[:4], "-vet=off", "-count=1", "-timeout=9m", tc.pattern)
			doc.Cases[0].Path, doc.Runner = tc.path, tc.runner
			f.bindCases(t, doc)
			r := build(t, f.in, DefaultRegistry())
			got := testExecutions(r.Executions)[key].TestCases
			if (got != nil) != tc.accepted || r.Coverage.TestStatus != TestFailed {
				t.Fatalf("cases %+v, status %s", got, r.Coverage.TestStatus)
			}
		})
	}
}

func TestBasicCheckResultsNeedPinnedAnalysis(t *testing.T) {
	f, doc := caseFixture(t, "test.go")
	f.in.Run.Profile = domain.ProfileStages
	f.in.Tasks[0].Stage = string(domain.StageStaticAnalysis)
	f.bindCases(t, doc)
	fact := f.in.Tasks[0]
	if f.in.testStage(fact) {
		t.Fatal("changed interpretation of legacy task")
	}
	rev := domain.NewAnalysisRevision(domain.Digest([]byte("review")))
	f.in.Run.AnalysisRevision = &rev
	if !f.in.testStage(fact) {
		t.Fatal("existing suite lost")
	}
	other := fact
	other.Key = "metrics"
	if f.in.testStage(other) {
		t.Fatal("ordinary analyzer treated as a suite")
	}
}

func TestCaseResultsRequireMatchingExecutionAndHideNames(t *testing.T) {
	f, doc := caseFixture(t, "test.go")
	f.bindCases(t, doc)
	report, err := Build(f.in, DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	row := testExecutions(report.Executions)["test.go"].TestCases
	if row == nil || row.Counts.Failed != 1 || len(row.Cases) != 1 {
		t.Fatalf("cases: %+v", row)
	}
	projected := Project(report, false)
	out, err := Marshal(projected)
	if err != nil || bytes.Contains(out, []byte("TestDistinctCase")) || testExecutions(projected.Executions)["test.go"].TestCases.Counts.Failed != 1 {
		t.Fatalf("invalid code-free projection: %v", err)
	}
	if len(row.Cases) != 1 {
		t.Fatal("redaction mutated stored report")
	}
	doc.StderrSHA256 = domain.Digest([]byte("unrelated stream"))
	f.bindCases(t, doc)
	rejected, err := Build(f.in, DefaultRegistry())
	if err != nil || testExecutions(rejected.Executions)["test.go"].TestCases != nil {
		t.Fatalf("mismatched stream accepted: %v", err)
	}
}

func TestDocComparisonIncludesOnlyCitedTestLocations(t *testing.T) {
	counts := resultdoc.Counts{Passed: 1, Failed: 1}
	e := Execution{TestCases: &TestCaseResults{Runner: "pytest", Counts: counts, Cases: []resultdoc.Case{
		{Name: "test_save", Status: resultdoc.Failed, Path: "tests/store.py", Line: 14},
		{Name: "test_read", Status: resultdoc.Passed, Path: "tests/store.py", Line: 40},
	}}}
	v := secView{testEvidence: testLines([]Execution{e})}
	notes := []SectionEvidence{{ID: "one", Kind: "test", Path: "tests/store.py", StartLine: 13, EndLine: 20}, {ID: "two", Kind: "test", Path: "tests/store.py", StartLine: 14, EndLine: 16},
		{ID: "unrelated", Kind: "test", Path: "tests/store.py", StartLine: 40, EndLine: 42}}
	got := v.citedTestCounts([]string{"one", "two"}, notes)
	if got.Failed != 1 || got.Passed != 0 {
		t.Fatalf("matched wrong test or counted overlapping cites twice: %+v", got)
	}
}

func TestReportedFailedCaseTakesPrecedenceOverZeroExit(t *testing.T) {
	e := Execution{Name: "test.run", Status: "exited", Cleanup: "confirmed", ExitCode: new(0), TestCases: &TestCaseResults{Counts: resultdoc.Counts{Failed: 1}}}
	if testResult(Task{Status: "failed", Reason: new("test_command_failed")}, e) != TestFailed {
		t.Fatal("failed assertion with successful wrapper exit was lost")
	}
}

func TestReportedSuiteFailurePreservesCaseCountsAndRequiresConfirmedExit(t *testing.T) {
	task := Task{Key: "test.javascript-unit", Status: "failed", Reason: new(resultdoc.ReasonSuiteFailed)}
	e := Execution{Name: "test.run", TaskKey: task.Key, Status: "exited", Cleanup: "confirmed", ExitCode: new(0)}
	for _, cases := range []*TestCaseResults{nil, {Runner: "vitest", Counts: resultdoc.Counts{Passed: 2}}} {
		e.TestCases = cases
		if testResult(task, e) != TestFailed || overallTestStatus([]Task{task}, testExecutions([]Execution{e})) != TestFailed {
			t.Fatal("runner failure lost after wrapper returned zero")
		}
		if cases != nil && (cases.Counts.Passed != 2 || cases.Counts.Failed != 0) {
			t.Fatal("runner failure changed individual case totals")
		}
	}
	e.Cleanup = "uncertain"
	if testResult(task, e) != TestNotRun {
		t.Fatal("unconfirmed cleanup reported as a test result")
	}
}

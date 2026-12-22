package report

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

const (
	TestNotRun  = "not_run"
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestPartial = "partial"
)

func testTaskKey(key string) bool { return strings.HasPrefix(key, "test.") }

func testExecutions(executions []Execution) map[string]Execution {
	out := map[string]Execution{}
	for _, execution := range executions {
		if testTaskKey(execution.TaskKey) && execution.Name == "test.run" {
			out[execution.TaskKey] = execution
		}
	}
	return out
}

func confirmedTestExit(execution Execution) bool {
	return execution.Status == string(executor.StatusExited) && execution.Cleanup == string(executor.CleanupConfirmed) &&
		execution.ExitCode != nil && *execution.ExitCode >= 0
}

func testResult(task Task, execution Execution) string {
	if !confirmedTestExit(execution) {
		return TestNotRun
	}
	switch {
	case task.Status == string(domain.TaskSucceeded) && *execution.ExitCode == 0:
		return TestPassed
	case task.Status == string(domain.TaskFailed) && (*execution.ExitCode != 0 || execution.TestCases != nil && execution.TestCases.Counts.Failed > 0) && deref(task.Reason) != "no_tests_executed":
		return TestFailed
	default:
		return TestNotRun
	}
}

func overallTestStatus(tasks []Task, executions map[string]Execution) string {
	passed, selected := 0, 0
	for _, task := range tasks {
		if !testTaskKey(task.Key) {
			continue
		}
		selected++
		switch testResult(task, executions[task.Key]) {
		case TestFailed:
			return TestFailed
		case TestPassed:
			passed++
		}
	}
	switch {
	case passed == 0:
		return TestNotRun
	case passed == selected:
		return TestPassed
	default:
		return TestPartial
	}
}

// ReadsTests reports whether the page has the platform's test results. In a
// stages run without a test task of the platform the test stage's own runs are
// the tests, and the analysis shows them.
func (v secView) ReadsTests() bool {
	return v.R.readsTests() && (v.R.Analysis == nil || slices.ContainsFunc(v.R.Tasks, func(t Task) bool { return testTaskKey(t.Key) }))
}

func (v secView) TestRunPart() secPart {
	r := v.R
	if !v.ReadsTests() {
		return secPart{}
	}
	l := v.L
	executions := testExecutions(r.Executions)
	statusSummary := lab(l, "tests.summary", r.Coverage.TestStatus)
	notStarted := len(executions) == 0
	reasons := map[string]bool{}
	table := &secTable{Head: []string{l.Label("tests.test"), l.Label("tests.declaration"), l.Label("col.status")}, TestResults: true}
	for _, task := range r.Tasks {
		if !testTaskKey(task.Key) {
			continue
		}
		switch domain.TaskStatus(task.Status) {
		case domain.TaskSucceeded, domain.TaskFailed, domain.TaskTimedOut, domain.TaskCancelled:
			notStarted = false
		}
		execution := executions[task.Key]
		status := testResult(task, execution)
		label := lab(l, "tests", status)
		if status == TestNotRun {
			label = lab(l, "task_status", task.Status)
			if task.Status == string(domain.TaskSucceeded) {
				label = l.Label("tests.execution_unverified")
			}
		}
		reason := "-"
		if task.Reason != nil {
			reason = reasonText(l, *task.Reason)
		}
		reasons[reason] = true
		kind, _, _ := strings.Cut(strings.TrimPrefix(task.Key, "test."), ".")
		suite := lab(l, "tests.suite", kind)
		directory := execution.Cwd
		if directory == "." || directory == "[REDACTED]" || domain.ValidateEvidencePath(directory) != nil {
			directory = ""
		}
		details := []string{}
		if execution.ExitCode != nil {
			details = append(details, tf(l, "tests.command_exit", *execution.ExitCode))
		}
		if task.Reason != nil && *task.Reason != "test_command_failed" {
			details = append(details, reason)
		}
		if summary := execution.TestCases; summary != nil {
			counts := summary.Counts
			details = append(details, tf(l, "tests.case_counts", counts.Passed, counts.Failed, counts.Skipped))
			suite = summary.Runner
		}
		state := secCell{Text: label, Note: strings.Join(details, " · ")}
		if status == TestFailed && len(execution.GoTestFailures) > 0 && !locatedFailure(execution.TestCases) {
			state.Text = l.Label("tests.test_failed")
			statusSummary = state.Text
			for i, failure := range execution.GoTestFailures {
				test := txt(l.Label("tests.name_withheld"))
				if r.Export.IncludeCode && failure.Name != "" {
					test = code(failure.Name)
				}
				result := state
				if i == 0 {
					test.Note = suite
					if directory != "" {
						test.Note += " · " + directory
					}
				} else {
					result.Note = ""
				}
				location := code(failure.Path)
				location.Suffix = ":" + strconv.Itoa(failure.Line)
				location.URL = snapshotBrowserURL(r, failure.Path, failure.Line, failure.Line)
				table.Rows = append(table.Rows, []secCell{test, location, result})
			}
			continue
		}
		if summary := execution.TestCases; summary != nil {
			table.Rows = append(table.Rows, []secCell{{Text: suite, Note: directory}, txt("—"), state})
			for _, c := range summary.Cases {
				if c.Status != "failed" {
					continue
				}
				loc := txt("—")
				if c.Path != "" {
					loc = code(c.Path)
					loc.Suffix = ":" + strconv.Itoa(c.Line)
					loc.URL = snapshotBrowserURL(r, c.Path, c.Line, c.Line)
				}
				table.Rows = append(table.Rows, []secCell{code(c.Name), loc, txt(l.Label("tests.test_failed"))})
			}
			continue
		}
		var suiteNotes []string
		if directory != "" {
			suiteNotes = append(suiteNotes, directory)
		}
		if status == TestFailed {
			suiteNotes = append(suiteNotes, l.Label("tests.unidentified"))
		}
		table.Rows = append(table.Rows, []secCell{{Text: suite, Note: strings.Join(suiteNotes, " · ")}, txt("—"), state})
	}
	if r.Coverage.TestStatus == TestNotRun {
		if notStarted {
			statusSummary = l.Label("tests.not_started")
		}
		if len(reasons) == 1 && !reasons["-"] {
			for reason := range reasons {
				statusSummary += " · " + reason
			}
		}
	}
	return secPart{Fold: statusSummary, Table: table}
}

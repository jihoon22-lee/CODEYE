package report

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/faildoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

const (
	TestNotRun  = "not_run"
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestPartial = "partial"
)

// Only versioned runs place an existing suite in basic checks. The
// stored stage and test key must agree before accepting test evidence.
func (in Input) testStage(t TaskFacts) bool {
	return t.Stage == string(domain.StageTest) || in.Run.AnalysisRevision != nil && in.Run.Profile == domain.ProfileStages &&
		t.Stage == string(domain.StageStaticAnalysis) && testTaskKey(t.Key)
}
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
	if task.Status == string(domain.TaskSucceeded) && *execution.ExitCode == 0 {
		return TestPassed
	}
	if task.Status != string(domain.TaskFailed) || deref(task.Reason) == "no_tests_executed" {
		return TestNotRun
	}
	if *execution.ExitCode != 0 || deref(task.Reason) == resultdoc.ReasonSuiteFailed ||
		execution.TestCases != nil && execution.TestCases.Counts.Failed > 0 {
		return TestFailed
	}
	return TestNotRun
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

// GoTestParts counts the completed case documents of partitioned Go
// modules. A missing or incomplete result never contributes a zero-pass
// suite. Both the stage and the report keep the status of every task too.
type GoTestParts struct {
	Total, Counted int
	Cases          resultdoc.Counts
}

// SkippedGoTests distinguishes a completed, skip-only case document
// from a missing result. Its task stays unsupported, never successful.
func SkippedGoTests(status domain.TaskStatus, reason string, c resultdoc.Counts) bool {
	return status == domain.TaskUnsupported && reason == "no_tests_executed" && c.Passed == 0 && c.Failed == 0 && c.Skipped > 0
}

// Add returns the part number, zero for a task outside a split module.
func (p *GoTestParts) Add(key string, counts *resultdoc.Counts) int {
	_, suffix, split := strings.Cut(key, ".p")
	if !split || !faildoc.GoTask(key) {
		return 0
	}
	n, err := strconv.Atoi(suffix)
	if err != nil || n < 1 {
		return 0
	}
	p.Total++
	if counts != nil {
		p.Counted++
		p.Cases.Passed += counts.Passed
		p.Cases.Failed += counts.Failed
		p.Cases.Skipped += counts.Skipped
	}
	return n
}

func (p GoTestParts) Summary(l Locale) string {
	if p.Total == 0 {
		return ""
	}
	s := tf(l, "tests.parts", p.Total, p.Counted, p.Total-p.Counted)
	if p.Counted > 0 {
		s += " · " + tf(l, "tests.case_counts", p.Cases.Passed, p.Cases.Failed, p.Cases.Skipped)
	}
	return s
}

// Only the trailing package arguments of a split command are targets.
// The namespace launcher, flags, temporary paths and tools stay out.
func goTestTargets(argv []string) string {
	i := len(argv)
	for i > 0 {
		arg := argv[i-1]
		if arg != "." && (!strings.HasPrefix(arg, "./") || domain.ValidateEvidencePath(strings.TrimSuffix(arg[2:], "/...")) != nil) {
			break
		}
		i--
	}
	return strings.Join(argv[i:], " ")
}

// Show only the discovery root, never the launcher or the Python path.
// Standard "." and tests/ invocations retain their existing module label.
func unittestDirectory(module string, argv []string) string {
	if n := len(argv); n >= 2 && argv[n-2] == "-t" && argv[n-1] == "." {
		argv = argv[:n-2]
	}
	n := len(argv)
	if n < 6 || !slices.Equal(argv[n-6:n-1], []string{"-m", "unittest", "discover", "--verbose", "-s"}) {
		return module
	}
	start := strings.TrimPrefix(argv[n-1], "./")
	if start == "tests" || strings.Contains(start, "[REDACTED]") || domain.ValidateEvidencePath(start) != nil {
		return module
	}
	if module != "" {
		start = module + "/" + start
	}
	if domain.ValidateEvidencePath(start) != nil {
		return module
	}
	return start
}

func (v secView) TestRunPart() secPart {
	if v.testPart != nil {
		return *v.testPart
	}
	r := v.R
	if !v.ReadsTests() {
		return secPart{}
	}
	l := v.L
	executions := testExecutions(r.Executions)
	var parts GoTestParts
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
		if kind == "python" && (directory != "" || execution.Cwd == ".") {
			directory = unittestDirectory(directory, execution.Argv)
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
			if kind != "python-root" {
				suite = summary.Runner
			}
		}
		var counts *resultdoc.Counts
		if execution.TestCases != nil && (status != TestNotRun ||
			SkippedGoTests(domain.TaskStatus(task.Status), deref(task.Reason), execution.TestCases.Counts)) {
			counts = &execution.TestCases.Counts
		}
		if part := parts.Add(task.Key, counts); part > 0 {
			suite += " · " + tf(l, "tests.part", part)
			if targets := goTestTargets(execution.Argv); targets != "" {
				directory = strings.TrimSpace(directory + " " + targets)
			}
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
	if text := parts.Summary(l); text != "" {
		statusSummary += " · " + text
	}
	return secPart{Fold: statusSummary, Table: table}
}

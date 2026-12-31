package testexec

import (
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

const passedFile = `{"status":"passed","assertionResults":[{"title":"first","status":"passed"}]}`
const brokenFile = `{"status":"failed","assertionResults":[],"message":"unavailable fixture"}`
const failedAssertion = `{"status":"failed","assertionResults":[{"title":"second","status":"failed"}]}`

// Jest and Vitest both report files. Vitest's top-level counts can
// include nested groups. They must never inflate file or case counts.
func TestJestReportSeparatesFileFailuresFromAssertions(t *testing.T) {
	for _, tc := range []struct {
		name, body                string
		confirmed, failed         bool
		files, passed, assertions int
	}{
		{"legacy", `{"testResults":[` + passedFile + `]}`, true, false, 0, 1, 0},
		{"nested", `{"success":false,"numFailedTestSuites":8,"testResults":[` + passedFile + "," + brokenFile + "," + failedAssertion + `]}`, true, true, 1, 1, 1},
		{"empty", `{"testResults":[` + brokenFile + `,{"status":"pending"},{"status":"failed"}]}`, true, true, 2, 0, 0},
		{"summary", `{"success":false,"testResults":[` + passedFile + `]}`, true, true, 0, 1, 0},
		{"suites", `{"numFailedTestSuites":1,"testResults":[` + passedFile + `]}`, true, true, 0, 1, 0},
		{"tests", `{"numFailedTests":1,"testResults":[` + passedFile + `]}`, true, true, 0, 1, 0},
		{"inconsistent", `{"success":true,"testResults":[` + passedFile + "," + brokenFile + `]}`, true, true, 1, 1, 0},
		{"unrelated", `{"success":false}`, false, false, 0, 0, 0},
		{"malformed", `{"testResults":[` + passedFile + `,{"assertionResults":[{"status":"other"}]}]}`, false, false, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := jestResults([]byte(tc.body))
			if got.confirmed != tc.confirmed || got.frameworkFailed != tc.failed || got.uncollectedSuites != tc.files || got.counts != (resultdoc.Counts{Passed: tc.passed, Failed: tc.assertions}) || len(got.cases) != tc.passed+tc.assertions {
				t.Fatalf("report: %+v", got)
			}
		})
	}
}

// TC-279. A project script may swallow the exit code of its test runner.
func TestRunnerFailureSurvivesSuccessfulWrapper(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, Config{Node: self, Npm: self})
	needSandbox(t, h)
	for _, tc := range []struct {
		name, script, report string
		exit, uncollected    int
		status               domain.TaskStatus
		reason               string
		cases                bool
	}{
		{"ok", "jest", `{"success":true,"testResults":[` + passedFile + `]}`, 0, 0, domain.TaskSucceeded, "", true},
		{"mixed", "vitest run", `{"testResults":[` + passedFile + "," + brokenFile + `]}`, 0, 1, domain.TaskFailed, resultdoc.ReasonSuiteFailed, true},
		{"one failed case and one missing file", "jest", `{"testResults":[` + failedAssertion + "," + brokenFile + `]}`, 1, 1, domain.TaskFailed, resultdoc.ReasonSuiteFailed, true},
		{"all missing", "jest", `{"testResults":[` + brokenFile + `]}`, 0, 1, domain.TaskFailed, resultdoc.ReasonSuiteFailed, false},
		{"global failure", "vitest run", `{"success":false,"testResults":[` + passedFile + `]}`, 0, 0, domain.TaskFailed, resultdoc.ReasonSuiteFailed, true},
		{"assertion", "jest", `{"success":false,"testResults":[` + failedAssertion + `]}`, 0, 0, domain.TaskFailed, "test_command_failed", true},
		{"no cases", "vitest run", `{"success":true,"testResults":[]}`, 0, 0, domain.TaskUnsupported, "no_tests_executed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := packtest.NewFixture(t, "", map[string]string{"package.json": `{"scripts":{"test":"` + tc.script + `"}}`, "sample.test.js": "test('first',()=>{})\n"}, domain.Scope{}).Job
			job.AllowRepositoryCode = true
			job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
			got := h.Run(t.Context(), job, analysis.TaskSpec{Key: jsUnit}, &sandboxRunner{exit: tc.exit, frameworkReport: []byte(tc.report)})
			if got.Status != tc.status || got.Reason != tc.reason || got.UncollectedSuites != tc.uncollected || (len(got.Artifacts) > 0) != tc.cases {
				t.Fatalf("%s %s, %d files, %d artifacts", got.Status, got.Reason, got.UncollectedSuites, len(got.Artifacts))
			}
		})
	}
}

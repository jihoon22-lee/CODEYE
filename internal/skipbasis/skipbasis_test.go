package skipbasis

import "testing"

// Which unfinished tasks of a basis repeat with the same inputs: an
// allow-list, denied by default.
func TestTaskGap(t *testing.T) {
	for _, c := range []struct {
		status, reason string
		want           bool
	}{
		{"unsupported", "tool_not_configured", true},
		{"skipped_policy", "model_not_configured", true},
		{"skipped_policy", "model_source_not_approved", true},
		{"unsupported", "javac_unavailable", true},
		{"unsupported", "toolchain_unavailable", true},
		{"unsupported", "go_module_unavailable", true},
		{"unsupported", "java_classes_unavailable", true},
		{"skipped_policy", "no_dependencies", true},
		{"unsupported", "go_modules_not_cached", true},
		{"failed", "go_modules_not_cached", false},
		{"failed", "dependency_unavailable", false},
		{"unsupported", "dependency_unavailable", false},
		{"unsupported", "static_analysis_gap:rust", true},
		{"unsupported", "go_packages_unavailable", false},
		{"unsupported", "registry_unreachable", false},
		{"unsupported", "model_credential_unavailable", false},
		{"skipped_policy", "policy_blocked", false},
		{"unsupported", "opencode_version_unsupported", false},
		{"skipped_policy", "leads_not_admitted", false},
		{"skipped_policy", "leads_slot_not_run", false},
		{"skipped_policy", "dependency_failed", false},
		{"unsupported", "execution_unsupported", false},
		{"unsupported", "a_code_nobody_emits", false},
		{"unsupported", "", false},
		{"failed", "tool_not_configured", false},
		{"timed_out", "wall_clock_timeout", false},
		{"cancelled", "cancelled", false},
		{"budget_exhausted", "review_budget_exhausted", false},
	} {
		if got := TaskGap(c.status, c.reason); got != c.want {
			t.Errorf("%s %q: %v, want %v", c.status, c.reason, got, c.want)
		}
	}
	for code := range Denied {
		if Repeatable(code) {
			t.Errorf("denied %s is repeatable", code)
		}
	}
}

// A partial report stands only when its own gaps repeat; the causes that
// leave every task succeeded (a refused or missing record, an AI review task
// without an accepted result, an unread test result) do not.
func TestReport(t *testing.T) {
	const review = `"ai_review":{"required_tasks":[{"key":"review.code","task_status":"unsupported","result":"not_succeeded","reason":"model_not_configured"}]}`
	const noModelRows = `{"key":"review.investigate","task_status":"unsupported","result":"not_succeeded","reason":"model_not_configured"},` +
		`{"key":"review.verify","task_status":"skipped_policy","result":"skipped","reason":"dependency_failed"}`
	for _, c := range []struct {
		name, status, body string
		want               bool
	}{
		{"completed", "completed", `{}`, true},
		{"failed", "failed", `{"status":"failed"}`, false},
		{"partial, model not configured", "partial", `{"status":"partial","limitations":["ai_review_not_performed","required_task_not_succeeded"],"coverage":{"test_status":"not_run",` + review + `}}`, true},
		{"partial, analyzer pack missing", "partial", `{"status":"partial","limitations":["static_analysis_gap:rust","metrics_not_defects"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[]}}}`, true},
		{"review record refused", "partial", `{"status":"partial","limitations":["review_lineage_mismatch"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[]}}}`, false},
		{"record refused", "partial", `{"status":"partial","limitations":["artifact_rejected:review.code"],"coverage":{"test_status":"not_run"}}`, false},
		{"required record missing", "partial", `{"status":"partial","limitations":["analysis_artifact_missing:go-vet"],"coverage":{"test_status":"not_run"}}`, false},
		{"review result missing", "partial", `{"status":"partial","limitations":["ai_review_partial"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[{"task_status":"succeeded","result":"result_missing"}]}}}`, false},
		{"review result rejected", "partial", `{"status":"partial","limitations":["ai_review_partial"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[{"task_status":"succeeded","result":"result_rejected"}]}}}`, false},
		{"verification incomplete", "partial", `{"status":"partial","limitations":["ai_review_partial"],"coverage":{"test_status":"not_run","ai_review":{"required_tasks":[{"task_status":"succeeded","result":"accepted_incomplete"}]}}}`, false},
		{"review task not succeeded for a transient reason", "partial", `{"status":"partial","limitations":["ai_review_not_performed"],"coverage":{"test_status":"not_run","ai_review":{"optional_tasks":[{"task_status":"failed","result":"not_succeeded","reason":"model_timeout"}]}}}`, false},
		{"test not passed", "partial", `{"status":"partial","limitations":["test_execution_unverified:test.go"],"coverage":{"test_status":"not_run"}}`, false},
		{"tests passed", "partial", `{"status":"partial","limitations":["static_analysis_gap:rust"],"coverage":{"test_status":"passed"}}`, true},
		{"tests failed", "partial", `{"status":"partial","limitations":[],"coverage":{"test_status":"failed"}}`, false},
		{"tests partial", "partial", `{"status":"partial","limitations":[],"coverage":{"test_status":"partial"}}`, false},
		{"unknown test status", "partial", `{"status":"partial","limitations":[],"coverage":{"test_status":"flaky"}}`, false},
		{"no test status", "partial", `{"status":"partial","limitations":[]}`, false},
		{"unknown limitation", "partial", `{"status":"partial","limitations":["something_new"],"coverage":{"test_status":"not_run"}}`, false},
		{"body disagrees", "partial", `{"status":"completed"}`, false},
		{"unreadable", "partial", `not json`, false},
		// A181: the review rows of a run that did not ask for an AI review do not keep it from being
		// a basis; only builder 39 on says not_requested.
		{"not requested, review rows behind the missing model", "partial", `{"status":"partial","builder":{"version":"39"},"limitations":["static_analysis_gap:rust"],"coverage":{"test_status":"not_run","ai_review":{"status":"not_requested","required_tasks":[` + noModelRows + `]}}}`, true},
		{"not requested on an earlier builder", "partial", `{"status":"partial","builder":{"version":"38"},"limitations":["static_analysis_gap:rust"],"coverage":{"test_status":"not_run","ai_review":{"status":"not_requested","required_tasks":[` + noModelRows + `]}}}`, false},
		{"not performed with the same rows", "partial", `{"status":"partial","builder":{"version":"39"},"limitations":["static_analysis_gap:rust"],"coverage":{"test_status":"not_run","ai_review":{"status":"not_performed","required_tasks":[` + noModelRows + `]}}}`, false},
	} {
		if got, why := Report(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s: %v (%s), want %v", c.name, got, why, c.want)
		}
	}
}

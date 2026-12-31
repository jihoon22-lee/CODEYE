package skipbasis

import (
	"slices"
	"strings"
	"testing"
)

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
		{"unsupported", "dependency_download_disabled", true},
		{"failed", "dependency_download_disabled", false},
		{"failed", "go_modules_not_cached", false},
		{"failed", "dependency_unavailable", false},
		{"unsupported", "dependency_unavailable", false},
		{"unsupported", "package_engine_mismatch", false},
		{"failed", "package_engine_mismatch", false},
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

// An analysis by stages stands when every stage was done, does not apply,
// ended as its model said, left only what the platform's limit leaves out,
// or was not held for a reason the same inputs give again. One that was cut
// off, whose record is missing or that names a rule nobody listed does not,
// whatever the report's limitations say (TC-1822, TC-1823, TC-1824). Neither
// does one whose browser was used without pictures, unless the model's server
// refuses them (TC-1825).
func TestReportOfStages(t *testing.T) {
	stage := func(id, status, by, condition string) string {
		s := `{"id":"` + id + `","status":"` + status + `","decided_by":"` + by + `"`
		if condition != "" {
			s += `,"condition":"` + condition + `"`
		}
		return s + `}`
	}
	report := func(limitations string, stages ...string) string {
		return `{"status":"partial","builder":{"version":"43"},"limitations":[` + limitations + `],"coverage":{"test_status":"not_run","ai_review":{"status":"partial","required_tasks":[]}},` +
			`"analysis":{"stages":[` + strings.Join(append([]string{stage("environment", "done", "stage_reported", "")}, stages...), ",") + `]}}`
	}
	const lims, held = `"ai_review_partial","required_task_not_succeeded"`, `"stage_held_without_commands"`
	withheld := stage("build", "not_done", "repository_code_not_allowed", "repository_code_not_allowed")
	for _, c := range []struct{ name, body, why string }{
		{"all done or not applicable", report(lims, stage("summary", "done", "stage_reported", ""), stage("load", "not_applicable", "stage_does_not_apply", "stage_does_not_apply")), ""},
		{"ended in part by the model", report(lims, stage("app", "partial", "stage_reported", ""), stage("load", "not_done", "stage_reported", "")), ""},
		{"only problems over the limit left", report(lims, stage("recheck", "partial", "stage_over_limit", "")), ""},
		{"only tests that could not be run left", report(lims, stage("test", "partial", "stage_tests_not_run", "")), ""},
		{"no model", report(`"ai_review_not_performed"`, stage("documents", "not_done", "model_not_configured", "model_not_configured")), ""},
		{"no permission to run the project", report(lims+","+held, withheld, stage("app", "not_done", "repository_code_not_allowed", "repository_code_not_allowed")), ""},
		{"the app did not start", report(lims, stage("build", "partial", "stage_reported", ""), stage("app", "not_done", "stage_app_not_started", "stage_app_not_started")), ""},
		{"nothing handed over", report(lims, withheld, stage("recheck", "not_done", "stage_nothing_handed_over", "stage_nothing_handed_over")), ""},
		// TC-1896, TC-1919
		{"what the last analysis left taken as it was", report(lims, stage("documents", "done", "stage_documents_unchanged", "stage_documents_unchanged"), stage("checklist", "done", "stage_checklist_unchanged", "stage_checklist_unchanged"), stage("recheck", "done", "stage_problems_unchanged", "stage_problems_unchanged")), ""},

		{"a conversation cut off", report(lims, stage("app", "partial", "stage_cut_short", "")), "stage:app:stage_cut_short"},
		{"nothing before the cut", report(lims, stage("code_review", "not_done", "stage_cut_short", "")), "stage:code_review:stage_cut_short"},
		{"what follows from a stage cut off", report(lims, stage("build", "partial", "stage_cut_short", ""), stage("app", "not_done", "stage_app_not_started", "stage_app_not_started")), "stage:build:stage_cut_short"},
		{"left open", report(lims, stage("recheck", "partial", "stage_incomplete", "")), "stage:recheck:stage_incomplete"},
		{"time reserved for judgments", report(lims, stage("app", "not_done", "stage_qa_time_reserved", "stage_qa_time_reserved")), "stage:app:stage_qa_time_reserved"},
		{"time reserved for later checks", report(lims, stage("conformance", "not_done", "stage_review_time_reserved", "stage_review_time_reserved")), "stage:conformance:stage_review_time_reserved"},
		{"no time left", report(lims, stage("summary", "not_done", "stage_time_used", "stage_time_used")), "stage:summary:stage_time_used"},
		{"not started after a recovery", report(lims, stage("load", "not_done", "stage_not_started_after_recovery", "stage_not_started_after_recovery")), "stage:load:stage_not_started_after_recovery"},
		{"provider gone", report(lims, stage("load", "not_done", "model_unavailable", "model_unavailable")), "stage:load:model_unavailable"},
		{"no space", report(lims, stage("load", "not_done", "space_init_failed", "space_init_failed")), "stage:load:space_init_failed"},
		{"no record", report(lims, stage("load", "not_done", "stage_record_missing", "")), "stage:load:stage_record_missing"},
		{"a rule nobody listed", report(lims, stage("load", "partial", "stage_something_new", "")), "stage:load:stage_something_new"},
		{"a status nobody listed", report(lims, stage("load", "skipped", "stage_reported", "")), "stage:load:stage_reported"},
		{"no stages", strings.Replace(report(lims), stage("environment", "done", "stage_reported", ""), "", 1), "stages_missing"},
		// Only a stage that says why it had no commands explains those that
		// were held without them.
		{"without commands for no stated reason", report(lims+","+held, stage("load", "done", "stage_reported", "")), "limitation:stage_held_without_commands"},

		{"lines of a secret hidden from the model", report(lims+`,"model_input_secret_lines_hidden"`, stage("documents", "done", "stage_reported", "")), ""},

		{"without pictures the model's server refuses", report(lims+`,"stage_held_without_pictures:model_request_refused"`, stage("app", "partial", "stage_reported", "")), ""},
		{"without pictures after a server that was away", report(lims+`,"stage_held_without_pictures:model_unavailable"`, stage("app", "partial", "stage_reported", "")), "limitation:stage_held_without_pictures"},
		{"without pictures for no stated reason", report(lims+`,"stage_held_without_pictures"`, stage("app", "partial", "stage_reported", "")), "limitation:stage_held_without_pictures"},
	} {
		if ok, why := Report("partial", []byte(c.body)); ok != (c.why == "") || why != c.why {
			t.Errorf("%s: %v %q, want %q", c.name, ok, why, c.why)
		}
	}
	// But for tests that could not be run the report would be a completed
	// one: what such a one says otherwise takes nothing from it, unless it
	// has a gap of its own.
	left := stage("test", "partial", "stage_tests_not_run", "")
	failed := strings.Replace(report(`"opencode_version_untested"`, left), `"test_status":"not_run"`, `"test_status":"failed"`, 1)
	if ok, why := Report("partial", []byte(failed)); !ok {
		t.Errorf("tests that could not be run: %q", why)
	}
	for _, gap := range ownGaps {
		if ok, why := Report("partial", []byte(report(`"opencode_version_untested","`+gap+`:x"`, left))); ok || why == "" {
			t.Errorf("tests that could not be run in a report with %s: %v %q", gap, ok, why)
		}
	}
	// The same of a report every stage of which was done.
	for limitation, why := range map[string]string{
		"stage_held_without_pictures:model_request_refused": "",
		"stage_held_without_pictures:model_unavailable":     "limitation:stage_held_without_pictures",
		"stage_held_without_pictures":                       "limitation:stage_held_without_pictures",
		// What a completed report says otherwise takes nothing from it.
		"model_input_not_secret_screened": "",
	} {
		body := `{"status":"completed","limitations":["metrics_not_defects","` + limitation + `"]}`
		if ok, got := Report("completed", []byte(body)); ok != (why == "") || got != why {
			t.Errorf("completed with %s: %v %q, want %q", limitation, ok, got, why)
		}
	}
	// The codes are ones the worker still records: the report builder's test
	// holds the list to that.
	for _, code := range []string{withoutCommands, withoutPictures, requestRefused} {
		if !slices.Contains(DeniedByDefault, code) {
			t.Errorf("%s is not one of the codes denied by default", code)
		}
	}
}

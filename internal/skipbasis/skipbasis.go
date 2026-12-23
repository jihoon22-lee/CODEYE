// Package skipbasis decides whether an earlier run's result stands for the
// same analysis inputs, so a scheduled run with those inputs may be skipped
// (A97, docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
//
// The rule is an allow-list: a gap of the earlier run (a task that did not
// succeed, a report limitation, an analysis stage that was not done) keeps
// it a basis only when its code is one the same inputs give again. Every
// other code, and every code this package has not seen, means the run
// analyses again. A missed skip costs one analysis; a wrong skip hides a
// regression.
package skipbasis

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Task statuses whose reason can make a gap repeatable. A failed, timed-out,
// cancelled or budget-exhausted task can turn out differently next time.
const (
	statusUnsupported   = "unsupported"
	statusSkippedPolicy = "skipped_policy"
)

// Category names why an allowed code repeats with the same inputs.
type Category string

const (
	// NodeTool: the node lacks a tool or a tool lacks a feature; the tool
	// set, the startup probes and the executables are in the key.
	NodeTool Category = "node_tool"
	// Configuration: the operator's or the repository's configuration, or
	// a fixed limit; both are in the key.
	Configuration Category = "configuration"
	// SourceShape: the snapshot's files decide it, and the source content
	// is in the key.
	SourceShape Category = "source_shape"
	// DependencySkip: the dependency task had nothing to do or was not
	// allowed to fetch, decided from the source and the settings.
	DependencySkip Category = "dependency_skip"
	// ReviewPolicy: the model review was not configured, offered, approved
	// or needed, decided from the settings and the source.
	ReviewPolicy Category = "review_policy"
	// ReportGated: a report limitation that only summarizes gaps this
	// package checks one by one (the tasks, the analysis stages and the AI
	// review items).
	ReportGated Category = "report_gated"
	// StageGated: a stage that was not done because of what an earlier
	// stage left; that stage's own row says whether it stands.
	StageGated Category = "stage_gated"
	// OfflineModules: a node that does not fetch dependencies lacks, in its
	// offline module cache, a module version the source's go.sum names;
	// which of those versions the cache holds is in the key (A112).
	OfflineModules Category = "offline_modules"
	// Note: an informational limitation of a tool's configuration or the
	// source layout; it does not depend on anything outside the key.
	Note Category = "note"
)

// Allowed are the codes that repeat with the same inputs.
var Allowed = map[string]Category{
	// The seven missing-node-tool codes.
	"javac_unavailable":        NodeTool,
	"java_release_unavailable": NodeTool,
	"toolchain_unavailable":    NodeTool,
	"tool_unavailable":         NodeTool,
	"gcc_analyzer_unavailable": NodeTool,
	"linker_unavailable":       NodeTool,
	"test_tool_unavailable":    NodeTool,

	"tool_not_configured":                          Configuration,
	"toolchain_not_configured":                     Configuration,
	"build_tool_not_configured":                    Configuration,
	"module_limit_exceeded":                        Configuration,
	"analyzer_module_limit_exceeded":               Configuration,
	"dependency_module_limit_exceeded":             Configuration,
	"test_module_limit_exceeded":                   Configuration,
	"java_compile_input_limit":                     Configuration,
	"java_production_sources_unselected":           Configuration,
	"java_source_version_unresolved":               Configuration,
	"java_classpath_path_unsupported":              Configuration,
	"dependency_cruiser_configuration_unsupported": Configuration,
	"dependency_cruiser_executable_configuration":  Configuration,
	"dependency_cruiser_layout_unsupported":        Configuration,
	"dependency_cruiser_no_parsed_sources":         Configuration,
	"import_linter_configuration_absent":           Configuration,
	"dependency_graph_scope_requires_full":         Configuration,
	"repository_code_not_allowed":                  Configuration,
	"repository_code_not_offered":                  Configuration,
	"repository_code_from_fork":                    Configuration,
	"compile_db_generation_not_allowed":            Configuration,
	"file_size_limit_exceeded":                     Configuration,
	"document_limit_exceeded":                      Configuration,
	"document_budget_exceeded":                     Configuration,
	"documents_out_of_scope":                       Configuration,

	"compile_db_missing":                       SourceShape,
	"cargo_manifest_missing":                   SourceShape,
	"lockfile_missing":                         SourceShape,
	"multiple_lockfiles":                       SourceShape,
	"lockfile_format_unsupported":              SourceShape,
	"lockfile_version_unsupported":             SourceShape,
	"scope_has_no_cargo_package":               SourceShape,
	"no_analyzable_crates":                     SourceShape,
	"no_analyzable_packages":                   SourceShape,
	"no_analyzable_python_files":               SourceShape,
	"no_translation_units":                     SourceShape,
	"no_input_files":                           SourceShape,
	"no_package_json_module":                   SourceShape,
	"nested_module_name_unsupported":           SourceShape,
	"compile_db_build_description_unsupported": SourceShape,
	"gcc_analyzer_c_only":                      SourceShape,
	"analyzer_pack_missing":                    SourceShape,
	"static_analysis_gap":                      SourceShape,
	"static_analysis_not_planned":              SourceShape,
	// go mod edit reads go.mod without the network: an unreadable go.mod
	// or a replace that leaves the snapshot (errcheck.go).
	"go_module_unavailable": SourceShape,
	// With downloads off cargo reads an empty home and the JS/TS tools the
	// snapshot's node_modules, so the source alone lacks the package; the
	// code is given only when that is all that went wrong (A252).
	"dependency_download_disabled": SourceShape,
	// javac succeeded and wrote no class (javapack/run.go).
	"java_classes_unavailable": SourceShape,
	// The model was shown lines without the secrets they hold.
	"model_input_secret_lines_hidden": SourceShape,

	// The Go analyzers end so only when the job does not fetch, the cache
	// is in the state recorded with the key, and every go command error is
	// a disabled lookup (govet.ModulesNotCached).
	"go_modules_not_cached": OfflineModules,

	"no_dependencies":                  DependencySkip,
	"no_dependency_consumer":           DependencySkip,
	"vendored_dependencies":            DependencySkip,
	"offline_no_registry_configured":   DependencySkip,
	"package_manager_not_configured":   DependencySkip,
	"dependency_consumers_not_allowed": DependencySkip,

	"model_not_configured":          ReviewPolicy,
	"model_review_not_offered":      ReviewPolicy,
	"model_source_not_approved":     ReviewPolicy,
	"no_review_scope":               ReviewPolicy,
	"no_documents":                  ReviewPolicy,
	"documents_not_selected":        ReviewPolicy,
	"no_environment_gap":            ReviewPolicy,
	"no_tool_observations":          ReviewPolicy,
	"leads_not_offered":             ReviewPolicy,
	"no_leads":                      ReviewPolicy,
	"no_leads_resolved":             ReviewPolicy,
	"leads_replaced_by_exploration": ReviewPolicy,
	"no_candidates_to_verify":       ReviewPolicy,
	"review_tasks_not_planned":      ReviewPolicy,
	"role_not_planned":              ReviewPolicy,
	"tests_not_planned":             ReviewPolicy,

	"ai_review_not_performed":     ReportGated,
	"ai_review_partial":           ReportGated,
	"required_task_not_succeeded": ReportGated,

	"stage_app_not_started":     StageGated,
	"stage_nothing_handed_over": StageGated,

	"metrics_not_defects": Note,
	// No code excerpts in the report: the excerpts come from the same tool
	// diagnostics and accepted review records, so the same inputs give the
	// same (none); a lost excerpt upload drops only displayed text, never a
	// finding. Every report without a diagnostic carries it.
	"controller_holds_no_snapshot_bytes":         Note,
	"in_source_suppressions_honored":             Note,
	"function_end_lines_not_recorded":            Note,
	"data_directories_excluded":                  Note,
	"third_party_directories_excluded":           Note,
	"nested_build_files_merged":                  Note,
	"observation_columns_not_bytes":              Note,
	"observation_raw_severity_omitted":           Note,
	"code_loading_flags_dropped":                 Note,
	"compile_flags_dropped":                      Note,
	"response_files_dropped":                     Note,
	"include_paths_outside_snapshot":             Note,
	"include_dirs_not_in_snapshot":               Note,
	"forced_include_files_not_in_snapshot":       Note,
	"compiler_wrappers_stripped":                 Note,
	"compile_db_entries_excluded":                Note,
	"multiple_compile_dbs":                       Note,
	"sources_not_in_compile_db":                  Note,
	"duplicate_compile_db_entries":               Note,
	"compile_db_root_not_inferred":               Note,
	"compile_db_flags_mapped":                    Note,
	"go_work_ignored":                            Note,
	"go_work_not_used_by_go_vet":                 Note,
	"default_build_context_only":                 Note,
	"default_features_only":                      Note,
	"host_target_only":                           Note,
	"cgo_disabled":                               Note,
	"build_constraint_ignored_files":             Note,
	"repository_ignore_file_honored":             Note,
	"vendor_directory_used":                      Note,
	"javascript_type_builtins_es2022_dom":        Note,
	"javascript_type_module_resolution_disabled": Note,
	"typescript_deprecations_ignored":            Note,
	"intra_file_flows_only":                      Note,
	"caller_expansion_go_only":                   Note,
	"caller_expansion_package_functions_only":    Note,
	"cap_lints_warn":                             Note,
	"rust_toolchain_file_ignored":                Note,
	"single_target_python_version":               Note,
	"additional_python_versions_ignored":         Note,

	// The repository settings file is part of the source content, its
	// parser of the worker build and the project's switch of the job, all
	// in the key (docs/DECISIONS.md A114).
	"repository_settings_excluded_files": Configuration,
	"repository_settings_rules_disabled": Configuration,
	"repository_settings_rejected":       Configuration,

	// The review path of an earlier release's report: the run kind and the
	// setting were in the key (A189).
	"review_path_configured":   Configuration,
	"review_path_pull_request": Configuration,
}

// Denied are codes named on purpose as never repeatable, with the reason.
// Every other code that is not Allowed is denied too (Repeatable); this
// list records the decisions a reviewer asked for so they are not undone.
var Denied = map[string]string{
	"leads_not_admitted":             "the review call ceiling, the same cause as a budget",
	"leads_slot_not_run":             "the review call ceiling, the same cause as a budget",
	"dependency_failed":              "an I/O error or an invalid scope record",
	"execution_unsupported":          "the containment failed to start",
	"policy_blocked":                 "the model's own reply",
	"opencode_version_unsupported":   "the model executable's version answer",
	"opencode_system_config_present": "a system-wide OpenCode configuration of the moment",
	"model_endpoint_not_configured":  "an offline endpoint check of the moment",
	"go_packages_unavailable":        "go list may have loaded fewer packages for want of modules",
	"dependency_unavailable":         "a module download, or a missing module the recorded inputs do not explain (go_modules_not_cached and dependency_download_disabled are the repeatable cases)",
	"registry_unreachable":           "the network",
	"model_credential_unavailable":   "a credential file of the moment",
	"model_name_invalid":             "a model name the operator entered of the moment",
	"model_configuration_unusable":   "a model configuration the call could not use at the moment",
	"test_execution_unverified":      "a test result that was not read",
	"required_tests_not_performed":   "tests that did not run",
	"artifact_rejected":              "a record the builder refused",
	"analysis_artifact_missing":      "a record that did not arrive",
	"review_verification_incomplete": "a verification that did not finish",
	"cleanup_uncertain":              "a node that did not confirm its cleanup",
	"result_missing":                 "an AI review task without a record",

	"repository_settings_unavailable": "a pull request base the host may serve next time",
}

// base is the code without its ":<task or detail>" suffix.
func base(code string) string {
	if i := strings.IndexByte(code, ':'); i >= 0 {
		return code[:i]
	}
	return code
}

// Repeatable reports whether a reason or limitation code repeats with the
// same inputs. Unknown and empty codes do not.
func Repeatable(code string) bool {
	_, ok := Allowed[base(code)]
	return ok
}

// TaskGap reports whether a task that did not succeed would end the same
// way with the same inputs.
func TaskGap(status, reason string) bool {
	return (status == statusUnsupported || status == statusSkippedPolicy) && Repeatable(reason)
}

// AI review task results (report.AIReviewTask.Result) that are gaps the
// task rows already decide; any other result that is not accepted (missing,
// rejected, accepted but incomplete) is not repeatable.
var gapResults = map[string]bool{"not_planned": true, "skipped": true, "not_succeeded": true}

// aiReviewOptionalSince is report.AIReviewOptionalSince (this package does
// not import the report builder).
const aiReviewOptionalSince = 39

// What this package reads of an analysis stage (internal/guide,
// internal/worker/stages), which it does not import.
const (
	stageDone          = "done"
	stagePartial       = "partial"
	stageNotDone       = "not_done"
	stageNotApplicable = "not_applicable"
	// stageReported is the decided_by of a stage that ended as its model
	// said. A rule not named here means that the platform lowered the status
	// or that a conversation was cut off.
	stageReported = "stage_reported"
	// stageOverLimit is the decided_by of a stage that left only what a
	// limit of the platform leaves out of every analysis.
	stageOverLimit = "stage_over_limit"
	// stageTestsNotRun is the decided_by of a test stage that left only tests
	// of the project that could not be run: what they lack is in the source,
	// the settings or the node's tools, all in the key.
	stageTestsNotRun = "stage_tests_not_run"
	// withoutCommands is the limitation of a stage that can use commands and
	// was held without them.
	withoutCommands = "stage_held_without_commands"
	// withoutPictures is the limitation of a stage that used the browser
	// without seeing its pictures. The code the model's server failed the
	// conversation before it with follows it.
	withoutPictures = "stage_held_without_pictures"
	requestRefused  = "model_request_refused"
)

// reportGaps are the parts of a stored report that say why it is partial.
type reportGaps struct {
	Status      string   `json:"status"`
	Limitations []string `json:"limitations"`
	Builder     struct {
		Version string `json:"version"`
	} `json:"builder"`
	Coverage struct {
		TestStatus string `json:"test_status"`
		AIReview   struct {
			Status        string       `json:"status"`
			RequiredTasks []reviewTask `json:"required_tasks"`
			OptionalTasks []reviewTask `json:"optional_tasks"`
		} `json:"ai_review"`
	} `json:"coverage"`
	// Analysis is nil in the report of a run that was not one by stages.
	Analysis *struct {
		Stages []stage `json:"stages"`
	} `json:"analysis"`
	Tasks []struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"tasks"`
}

// ownGaps are the limitations that make a report partial whatever its stages
// say, omittedModules the reasons of a task that stands for the modules over
// a limit and does the same without a limitation (internal/report).
var (
	ownGaps        = []string{"required_task_not_succeeded", "static_analysis_gap", "static_analysis_not_planned", "analysis_artifact_missing", "artifact_rejected", "cleanup_uncertain"}
	omittedModules = []string{"analyzer_module_limit_exceeded", "dependency_module_limit_exceeded", "test_module_limit_exceeded"}
)

// lacksTestsOnly reports a partial report that would be a completed one had
// the project's tests been able to run. It stands where a completed one does:
// a test that cannot be run on a node is no reason to analyse again each time.
func (r reportGaps) lacksTestsOnly() bool {
	if r.Analysis == nil || slices.ContainsFunc(r.Limitations, func(l string) bool { return slices.Contains(ownGaps, base(l)) }) {
		return false
	}
	for _, t := range r.Tasks {
		if t.Status == statusUnsupported && slices.Contains(omittedModules, t.Reason) {
			return false
		}
	}
	lacks := false
	for _, s := range r.Analysis.Stages {
		switch {
		case s.Status == stagePartial && s.DecidedBy == stageTestsNotRun:
			lacks = true
		case s.Status != stageDone && s.Status != stageNotApplicable:
			return false
		}
	}
	return lacks
}

// stage is how an analysis stage ended: DecidedBy is the rule that gave its
// status, Condition the code of a stage no conversation was held for.
type stage struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	DecidedBy string `json:"decided_by"`
	Condition string `json:"condition"`
}

// stands reports whether the same inputs would leave the stage no better
// off: it was done or does not apply, its model ended it, it left only what
// the platform's limit leaves out or tests that could not be run, or it was
// not held for a reason that repeats. A stage that was cut off, by the
// provider, a time limit or a cleanup nobody confirmed, may be done next
// time, also when all its other conversations ended.
func (s stage) stands() bool {
	switch s.Status {
	case stageDone, stageNotApplicable:
		return true
	case stagePartial, stageNotDone:
		return s.DecidedBy == stageReported || s.DecidedBy == stageOverLimit || s.DecidedBy == stageTestsNotRun || s.Condition != "" && Repeatable(s.Condition)
	}
	return false
}

// withheld reports a stage that says the project's commands may not run. It
// explains the stages that were held without them.
func (s stage) withheld() bool {
	switch s.Condition {
	case "repository_code_not_allowed", "repository_code_not_offered", "repository_code_from_fork":
		return s.Status == stageNotDone
	}
	return false
}

type reviewTask struct {
	Result     string  `json:"result"`
	TaskStatus *string `json:"task_status"`
	Reason     *string `json:"reason"`
}

// stands reports whether the same inputs give the limitation again. Two of
// the stages' limitations need more than their code: a stage was held without
// commands for want of a permission, which a stage of the report says, and
// without pictures because the model's server refuses a request with so many.
// One that was away then may take them next time.
func stands(limitation string, stages []stage) bool {
	switch base(limitation) {
	case withoutCommands:
		return slices.ContainsFunc(stages, stage.withheld)
	case withoutPictures:
		return limitation == withoutPictures+":"+requestRefused
	}
	return Repeatable(limitation)
}

// Report reasons whether a stored report of the basis run (its status
// column and body) stands for the same inputs. A completed report does,
// unless a stage did without the pictures for a reason that may be gone, and
// so does a partial one that lacks nothing but tests that could not be run.
// Any other partial one does only when its body says partial too, every
// limitation is repeatable, no analysis stage was cut off or lost its
// record, no AI review task lacks or lost its record, and no test failed or
// ran in part. Anything else, including a body this function cannot read, is
// a no; the second value names why.
func Report(status string, body []byte) (bool, string) {
	if status != "completed" && status != "partial" {
		return false, "report_not_usable"
	}
	var r reportGaps
	err := json.Unmarshal(body, &r)
	if status == "completed" || err == nil && r.Status == "partial" && r.lacksTestsOnly() {
		for _, l := range r.Limitations {
			if base(l) == withoutPictures && !stands(l, nil) {
				return false, "limitation:" + base(l)
			}
		}
		return true, ""
	}
	if err != nil || r.Status != "partial" {
		return false, "report_unreadable"
	}
	var stages []stage
	if r.Analysis != nil {
		if stages = r.Analysis.Stages; len(stages) == 0 {
			return false, "stages_missing"
		}
	}
	for _, l := range r.Limitations {
		if !stands(l, stages) {
			return false, "limitation:" + base(l)
		}
	}
	// The tasks of a stage that was cut off succeeded, and no limitation
	// says so: only its row does.
	for _, s := range stages {
		if !s.stands() {
			return false, "stage:" + s.ID + ":" + s.DecidedBy
		}
	}
	// A run that did not ask for an AI review (report builder 39 on,
	// docs/DECISIONS.md A181): its review rows ended for want of a model or
	// of the source approval, or were skipped behind those rows
	// (dependency_failed). The model settings and the project's choices are
	// in the key, so the same inputs end them the same way.
	notRequested := false
	if v, err := strconv.Atoi(r.Builder.Version); err == nil && v >= aiReviewOptionalSince && r.Coverage.AIReview.Status == "not_requested" {
		notRequested = true
	}
	for _, list := range [][]reviewTask{r.Coverage.AIReview.RequiredTasks, r.Coverage.AIReview.OptionalTasks} {
		if notRequested {
			break
		}
		for _, t := range list {
			if t.Result == "accepted" {
				continue
			}
			if !gapResults[t.Result] {
				return false, "ai_review:" + t.Result
			}
			if t.Result == "not_planned" {
				continue
			}
			if t.TaskStatus == nil || t.Reason == nil || !TaskGap(*t.TaskStatus, *t.Reason) {
				return false, "ai_review_task"
			}
		}
	}
	// Only the two test states that say nothing failed or went missing
	// (report.TestPassed, report.TestNotRun) keep a basis; any other value,
	// including one a later report builder adds, analyses.
	switch r.Coverage.TestStatus {
	case "passed", "not_run":
		return true, ""
	}
	return false, "tests_" + r.Coverage.TestStatus
}

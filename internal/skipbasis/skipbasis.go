// Package skipbasis decides whether an earlier run's result stands for the
// same analysis inputs, so a scheduled run with those inputs may be skipped
// (A97, docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
//
// The rule is an allow-list: a gap of the earlier run (a task that did not
// succeed, a report limitation, an AI review task without an accepted
// result) keeps it a basis only when its code is one the same inputs give
// again. Every other code, and every code this package has not seen, means
// the run analyses again. A missed skip costs one analysis; a wrong skip
// hides a regression.
package skipbasis

import (
	"encoding/json"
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
	// package checks one by one (the tasks and the AI review items).
	ReportGated Category = "report_gated"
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
	// javac succeeded and wrote no class (javapack/run.go).
	"java_classes_unavailable": SourceShape,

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

	// The review path the setting names, and auto's excerpt path for a pull
	// request's run: the run kind and the review path setting are in the
	// key (A189).
	"review_path_configured":   Configuration,
	"review_path_pull_request": Configuration,
}

// Denied are codes named on purpose as never repeatable, with the reason.
// Every other code that is not Allowed is denied too (Repeatable); this
// list records the decisions a reviewer asked for so they are not undone.
var Denied = map[string]string{
	"leads_not_admitted":              "the review call ceiling, the same cause as a budget",
	"leads_slot_not_run":              "the review call ceiling, the same cause as a budget",
	"dependency_failed":               "an I/O error or an invalid scope record",
	"execution_unsupported":           "the containment failed to start",
	"policy_blocked":                  "the model's own reply",
	"opencode_version_unsupported":    "the model executable's version answer",
	"opencode_system_config_present":  "a system-wide OpenCode configuration of the moment",
	"model_endpoint_not_configured":   "an offline endpoint check of the moment",
	"go_packages_unavailable":         "go list may have loaded fewer packages for want of modules",
	"dependency_unavailable":          "a module download, or a missing module the recorded inputs do not explain (go_modules_not_cached is the repeatable case)",
	"registry_unreachable":            "the network",
	"model_credential_unavailable":    "a credential file of the moment",
	"model_name_invalid":              "a model name the operator entered of the moment",
	"model_configuration_unusable":    "a model configuration the call could not use at the moment",
	"model_compatibility_unsupported": "a configuration file and an OpenCode release of the moment",
	"test_execution_unverified":       "a test result that was not read",
	"required_tests_not_performed":    "tests that did not run",
	"artifact_rejected":               "a record the builder refused",
	"analysis_artifact_missing":       "a record that did not arrive",
	"review_lineage_mismatch":         "a review record that does not match its inputs",
	"review_verification_incomplete":  "a verification that did not finish",
	"cleanup_uncertain":               "a node that did not confirm its cleanup",
	"result_missing":                  "an AI review task without a record",
	"result_rejected":                 "an AI review task whose record was refused",

	"repository_settings_unavailable": "a pull request base the host may serve next time",

	// The choice of auto between the review paths (A189) reads the node's
	// OpenCode release and the model's configuration at the attempt.
	"review_path_opencode_unknown":     "a version probe of the moment, which can time out",
	"review_path_opencode_unsupported": "the model executable's version answer",
	"review_path_tools_not_verified":   "a model configuration and credential the call read at the moment",
	"review_path_tools_verified":       "a model configuration and credential the call read at the moment",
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
}

type reviewTask struct {
	Result     string  `json:"result"`
	TaskStatus *string `json:"task_status"`
	Reason     *string `json:"reason"`
}

// Report reasons whether a stored report of the basis run (its status
// column and body) stands for the same inputs. A completed report does. A
// partial one does only when its body says partial too, every limitation is
// repeatable, no AI review task lacks or lost its record, and no test
// failed or ran in part. Anything else, including a body this function
// cannot read, is a no; the second value names why.
func Report(status string, body []byte) (bool, string) {
	switch status {
	case "completed":
		return true, ""
	case "partial":
	default:
		return false, "report_not_usable"
	}
	var r reportGaps
	if json.Unmarshal(body, &r) != nil || r.Status != "partial" {
		return false, "report_unreadable"
	}
	for _, l := range r.Limitations {
		if !Repeatable(l) {
			return false, "limitation:" + base(l)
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

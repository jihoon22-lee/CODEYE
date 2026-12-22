#!/usr/bin/env python3
"""Validate CODEYE contracts and examples, independently of runtime tests.

Checks local Markdown links and anchors, JSON Schemas,
examples, evidence locations/hashes, counts, DAGs, prompt references,
OpenAPI references/path parameters, and a small set of negative cases.
It is not a complete OpenAPI semantic validator or a product E2E test.
"""
from __future__ import annotations

import copy
import hashlib
import json
import os
from pathlib import Path
import re
import sys
from urllib.parse import unquote

try:
    from jsonschema import ValidationError
except ImportError as exc:
    raise SystemExit("Install the approved packages in scripts/requirements.txt: " + str(exc))

# Other scripts import these names from validate_bundle.
from bundle_checks.common import ROOT, ensure, expect_invalid, json_file, make_validators, within_root, yaml_file
from bundle_checks.report import check_analyzer, check_area_contracts, check_analyzer_observations, check_document_comparisons, check_document_excerpt_contracts, check_excerpt_omitted_contracts, check_opening_contracts, check_go_test_failure_contracts, check_held_back_summary_contract, check_analysis_report, check_direct_review_report, check_lead_builder_contract, check_merged_finding_contracts, check_change_scope_contracts, check_source_credential_contract, check_observations, check_plan, check_report, check_required_work
from bundle_checks.analyzers import check_cpp_pack_contracts, check_js_ts_pack_contracts, check_opengrep_pack, check_python_pack, check_rust_pack, check_staticcheck_pack_contracts, check_structure_pack_contracts
from bundle_checks.review import ROLE_STAGES, check_contract_example, check_environment_example, check_probe_example, check_stage_examples, check_path_class_table, check_not_shipped_examples, check_slice_examples, check_triage_examples, check_workflow_example, pack_selection, shared_excerpt, slice_examples, triage_examples, check_leads_examples, leads_examples, check_explore_example, check_explore_report, check_options_example, check_session_log_example, check_session_record_example, check_recheck_record_example
from bundle_checks.api import api_validator, check_account_contracts, check_activity, check_checklist_contracts, check_comparison_contracts, check_doctor_operations, check_openapi, check_project_lifecycle_contracts, check_retention_contracts, check_schedule_contracts, check_shared_service_contracts, check_stage_enums, check_tools_contract, check_trend_contracts, stage_vocabulary
from bundle_checks.sarif import check_sarif_examples
from bundle_checks.guide import check_analysis_guide, check_practice_app
from bundle_checks.docs import cited_requirement_ids, requirement_ids, check_code_doc_refs, check_doc_ids, check_doc_names, check_holdout_corpus, check_project_defect_corpus, check_markdown_anchors, check_mode_names, check_stage_labels, heading_anchors


def main() -> None:
    check_markdown_anchors()
    link_count = 0
    ignored = {".git", ".claude", ".codeye", ".venv", "node_modules", "dist", "bin", "coverage", "__pycache__"}
    markdown_files = []
    for directory, dirs, files in os.walk(ROOT):
        dirs[:] = sorted(name for name in dirs if name not in ignored)
        markdown_files.extend(Path(directory) / name for name in sorted(files) if name.endswith(".md"))
    anchors = {}
    for path in markdown_files:
        for match in re.finditer(r"\[[^\]]*\]\(([^)]+)\)", path.read_text(encoding="utf-8")):
            target = match.group(1).strip().strip("<>")
            if re.match(r"(?:https?://|mailto:)", target):
                continue
            file_part, _, anchor = target.partition("#")
            file_part = unquote(file_part)
            linked = within_root(path.parent / file_part) if file_part else path
            ensure(linked.exists(), "Broken Markdown link in " + str(path) + ": " + target)
            if anchor and linked.suffix == ".md":
                if linked not in anchors:
                    anchors[linked] = heading_anchors(linked.read_text(encoding="utf-8"))
                ensure(unquote(anchor).lower() in anchors[linked], "Broken Markdown anchor in " + str(path) + ": " + target)
            link_count += 1
    check_doc_names(markdown_files)
    code_refs = check_code_doc_refs()
    doc_ids = check_doc_ids()
    named = check_stage_labels()
    moded = check_mode_names()
    validators = make_validators()
    validators["doctor.schema.json"].validate(json_file(ROOT / "examples/doctor.json"))
    tools_example = json_file(ROOT / "examples/tools.json")
    validators["tools.schema.json"].validate(tools_example)
    check_tools_contract(validators["tools.schema.json"], tools_example)
    validators["state.schema.json"].validate(json_file(ROOT / "examples/state.json"))
    state = validators["state.schema.json"].schema["properties"]
    api = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    for field, name in (("run_status", "RunStatus"), ("attempt_status", "AttemptStatus"), ("cleanup_state", "CleanupState")):
        ensure(set(state[field]["enum"]) == set(api[name]["enum"]), "State/API enum mismatch: " + field)
    stage_order, stored_stages, stage_states = stage_vocabulary()
    check_stage_enums(api, stage_order, stored_stages, stage_states)
    check_schedule_contracts()
    check_comparison_contracts(json_file(ROOT / "examples/report-go-vet.json"))
    check_account_contracts()
    check_checklist_contracts()
    check_project_lifecycle_contracts()
    check_retention_contracts()
    check_trend_contracts()
    check_shared_service_contracts()
    check_holdout_corpus()
    check_project_defect_corpus()
    check_analysis_guide()
    check_practice_app()
    events = yaml_file(ROOT / "api/openapi.yaml")["paths"]["/api/v1/attempts/{attempt_id}/events"]["post"]
    payloads = events["requestBody"]["content"]["application/json"]["schema"]["properties"]["payload"]["oneOf"]
    created = [p for p in payloads if p.get("required") == ["key", "required"]]
    ensure(len(created) == 1 and created[0]["properties"]["stage"]["allOf"] == [{"$ref": "#/components/schemas/TaskStage"}], "task_created stage must use TaskStage")
    activity = json_file(ROOT / "examples/project-activity.json")
    activity_validator = api_validator("ProjectActivity")
    activity_validator.validate(activity)
    check_activity(activity, stage_order)
    local_manifest = json_file(ROOT / "examples/snapshot-manifest.json")
    validators["snapshot-manifest.schema.json"].validate(local_manifest)
    oversized = [entry for entry in local_manifest["entries"] if entry.get("excluded_reason") == "file_size_limit_exceeded"]
    ensure(len(oversized) == 1 and oversized[0]["size_bytes"] > 16 << 20 and "sha256" not in oversized[0],
           "oversized file example needs a size and exclusion reason")
    omitted = json_file(ROOT / "examples/observations-module-limit.json")
    validators["analyzer-observations.schema.json"].validate(omitted)
    coverage = omitted["coverage"]
    ensure(omitted["outcome"]["reason"] == "analyzer_module_limit_exceeded" and not omitted["executions"]
           and coverage["processed_paths"] == [] and coverage["units"]["not_analyzed"] == len(coverage["omitted_modules"]),
           "module limit example must account for every omitted module")
    ensure(not validators["analyzer-observations.schema.json"].is_valid(
        omitted | {"coverage": coverage | {"processed_paths": ["packages/z-last/a.py"]}}),
        "a module limit must not claim processed paths")
    ensure(not validators["snapshot-manifest.schema.json"].is_valid(
        local_manifest | {"entries": [oversized[0] | {"sha256": "0" * 64}]}),
        "a file omitted for size cannot carry a copied blob")
    scope_tasks = json_file(ROOT / "examples/result-manifest-module-limit.json")["tasks"]
    for task, reason in zip(scope_tasks, ("dependency_module_limit_exceeded", "test_module_limit_exceeded"), strict=True):
        ensure(task["reason"] == reason and task["status"] == "unsupported" and not task["required"]
               and not task["executions"] and task["omitted_modules"] == ["packages/y", "packages/z"],
               "omitted dependency and test modules must record exact paths without executions")
    git_manifest = json_file(ROOT / "examples/snapshot-manifest-git.json")
    validators["snapshot-manifest.schema.json"].validate(git_manifest)
    # A pull-request snapshot names its ref instead of a branch: exactly one of the two.
    pull_manifest = {k: v for k, v in git_manifest.items() if k != "source_branch"} | {"source_ref": "refs/pull/7/head"}
    validators["snapshot-manifest.schema.json"].validate(pull_manifest)
    for bad in (pull_manifest | {"source_branch": "main"}, {k: v for k, v in pull_manifest.items() if k != "source_ref"}, pull_manifest | {"source_ref": "refs/heads/main"}):
        ensure(not validators["snapshot-manifest.schema.json"].is_valid(bad), "snapshot manifest must have exactly one of source_branch and source_ref")
    go_graph = json_file(ROOT / "examples/go-package-graph.json")
    validators["go-package-graph.schema.json"].validate(go_graph)
    ensure([edge["kind"] for edge in go_graph["edges"]] == ["external_test", "production"],
           "Go package graph example has no separate production and test evidence")
    plan = json_file(ROOT / "examples/plan.json")
    report = json_file(ROOT / "examples/report.json")
    analyzer = yaml_file(ROOT / "examples/analyzer-ruff.yaml")
    go_vet = yaml_file(ROOT / "examples/analyzer-go-vet.yaml")
    observations = json_file(ROOT / "examples/observations-go-vet.json")
    validators["plan.schema.json"].validate(plan)
    validators["report.schema.json"].validate(report)
    test_failure_negatives = check_go_test_failure_contracts(validators, report)
    print(f"PASS: Go test failure evidence and code-free report projection; {test_failure_negatives} negative cases")
    test_results = json_file(ROOT / "examples/test-results.json")
    validate_test_results = validators["test-results.schema.json"].validate
    validate_test_results(test_results)
    for bad in (test_results | {"counts": {"passed": 0, "failed": 0, "skipped": 0}},
                test_results | {"cases": [{"name": "example", "status": "failed", "path": "tests/example.py"}]}):
        expect_invalid("test result without a terminal case or with an incomplete location", validate_test_results, bad)
    document_excerpt_negatives = check_document_excerpt_contracts(validators, report)
    print(f"PASS: complete document excerpt bounds and builder compatibility; {document_excerpt_negatives} negative cases")
    excerpt_omitted_negatives = check_excerpt_omitted_contracts(validators, report)
    print(f"PASS: cited ranges without text state a reason (builder 28, screen and cap reasons from 31); {excerpt_omitted_negatives} negative cases")
    opening_negatives = check_opening_contracts(validators, report)
    print(f"PASS: the overview opening is IDs, indexes, codes and counts (builder 29); {opening_negatives} negative cases")
    lead_builder_negatives = check_lead_builder_contract(validators, report)
    print(f"PASS: review records 0.9, lead follow-up calls and refined findings need builder 26; {lead_builder_negatives} negative cases")
    merged_negatives = check_merged_finding_contracts(validators, json_file(ROOT / "internal/report/testdata/report-folded.json"))
    print(f"PASS: findings of two review scopes folded into one (builder 32); {merged_negatives} negative cases")
    change_negatives = check_change_scope_contracts(validators, json_file(ROOT / "internal/report/testdata/report-pr-change.json"), json_file(ROOT / "examples/review/investigate.json"))
    print(f"PASS: pull-request change scope, relations, removed-line evidence and record change context (builder 33); {change_negatives} negative cases")
    area_negatives = check_area_contracts(validators, report)
    print(f"PASS: default list and reference grades, area counts and withheld secret files (builder 36); {area_negatives} negative cases")
    credential_negatives = check_source_credential_contract(validators, report)
    print(f"PASS: a Git report names the kind and host of its fetch credential only (builder 35); {credential_negatives} negative cases")
    validators["analyzer.schema.json"].validate(analyzer)
    validators["analyzer.schema.json"].validate(go_vet)
    validators["go-vet-observations.schema.json"].validate(observations)
    check_plan(plan)
    # examples/report.json is the builder's output for fixtures/modules/input
    # (internal/worker/review/report_example_test.go); its evidence hashes bind to that tree.
    modules_root = ROOT / "fixtures/modules/input"
    check_report(report, modules_root)
    # The class of a path that is not shipped code (builder 23): the schema takes its five values, the
    # cross-field check takes it only with a location and from builder 23 on.
    classed = copy.deepcopy(report)
    classed["observations"][0]["path_class"] = "test"
    validators["report.schema.json"].validate(classed)
    check_report(classed, modules_root)
    classed["builder"]["version"] = "22"
    expect_invalid("path class in a builder 22 report", lambda r: check_report(r, modules_root), classed)
    classed["builder"]["version"] = "23"
    classed["observations"][0]["path_class"] = "tests"
    expect_invalid("unknown path class", validators["report.schema.json"].validate, classed)
    observation_negatives = check_additional_observation_example(report, validators["report.schema.json"])
    # examples/report-slices.json is the builder's output for fixtures/modules/slices/input
    # under call ceiling 15 (internal/worker/review/report_slices_example_test.go): review slices and the ledger.
    slices_report = json_file(ROOT / "examples/report-slices.json")
    coverage_root = ROOT / "fixtures/modules/slices/input"
    validators["report.schema.json"].validate(slices_report)
    check_report(slices_report, coverage_root)
    # The same fixture without a secrets scan at the default ceiling: the slices still run, and the
    # report says the model input was not screened.
    unscreened = json_file(ROOT / "internal/report/testdata/report-unscreened.json")
    validators["report.schema.json"].validate(unscreened)
    check_report(unscreened, coverage_root)
    unscreened_ledger = unscreened["code_review"]["ledger"]
    ensure(unscreened_ledger["scope"]["result"] == "accepted" and unscreened_ledger["modules"] and unscreened_ledger["max_calls"] == 99
           and unscreened["secrets"]["model_input"] == "not_screened"
           and any(g["code"] == "model_input_not_screened" for g in unscreened["gaps"])
           and any(f["id"].startswith("review_s") for f in unscreened["findings"]), "Unscreened slice report without its slices or its not-screened state")
    # The same fixture after a secrets scan that ran but failed: review still runs on the read
    # filters alone, nothing is skipped for the screen and the report says the input was not screened.
    unusable = json_file(ROOT / "internal/report/testdata/report-screen-unusable.json")
    validators["report.schema.json"].validate(unusable)
    check_report(unusable, coverage_root)
    unusable_tasks = {t["key"]: t for t in unusable["tasks"]}
    ensure(unusable["secrets"]["model_input"] == "not_screened" and unusable["secrets"]["task_keys"] == ["gitleaks"]
           and unusable_tasks["gitleaks"]["status"] == "failed"
           and unusable["coverage"]["ai_review"]["status"] == "performed"
           and not any(t["reason"] == "secret_screen_failed" for t in unusable["tasks"])
           and any(g["code"] == "model_input_not_screened" for g in unusable["gaps"]), "Unusable-screen report skipped review or lost its not-screened state")
    # A pull-request report built from records made under an applied repository settings file:
    # the section's sums hold and the excluded document is not reported as read.
    settings_report = json_file(ROOT / "internal/report/testdata/report-repository-settings.json")
    validators["report.schema.json"].validate(settings_report)
    rs = settings_report["repository_settings"]
    ensure(rs["state"] == "applied" and rs["source"] == "base"
           and rs["excluded_files"] == sum(x["files"] for x in rs["exclude"]) + rs["include"]["outside_files"] > 0
           and rs["excluded_modules"] == [{"ecosystem": "go", "path": "svc/b"}]
           and rs["suppressed_observations"] == sum(x["observations"] for x in rs["exclude"]) + rs["include"]["observations"] + sum(x["observations"] for x in rs["disable_rules"])
           and any(l.startswith("repository_settings_excluded_files:") for l in settings_report["limitations"])
           and not any(d["status"] == "selected" and d["path"].startswith("docs/") for d in settings_report["documents"]["items"]),
           "Repository settings report without its applied section, its sums, its excluded module or its excluded document")
    # A completed run whose AI review was not requested (A181): no model on the agent, the
    # review tasks unsupported or skipped as their consequence, and still completed.
    not_requested = json_file(ROOT / "internal/report/testdata/report-not-requested.json")
    validators["report.schema.json"].validate(not_requested)
    check_required_work(not_requested)
    ensure(not_requested["status"] == "completed" and not_requested["coverage"]["ai_review"]["status"] == "not_requested"
           and not_requested["coverage"]["ai_review"]["reason"] is None
           and any(t["required_for_verdict"] and t["key"].startswith("review.") and t["status"] != "succeeded" for t in not_requested["tasks"])
           and "required_task_not_succeeded" not in not_requested["limitations"], "Not-requested report without its completed state or its review tasks")
    bad = copy.deepcopy(not_requested)
    next(t for t in bad["tasks"] if t["key"] == "review.investigate").update(status="failed", reason="model_unavailable")
    expect_invalid("failed AI review in a completed not-requested report", check_required_work, bad)
    bad = copy.deepcopy(not_requested)
    bad["coverage"].setdefault("review_calls", []).append({"role": "investigate", "task_key": "review.investigate", "request_sha256": "a" * 64, "outcome": "model_unavailable"})
    expect_invalid("completed not-requested report with a sent review call", check_required_work, bad)
    bad = copy.deepcopy(not_requested)
    bad["builder"]["version"] = "38"
    expect_invalid("completed builder-38 report without a performed AI review", check_required_work, bad)
    # A direct review run (builder 40, A187): every recheck outcome, the counts and the status.
    direct = json_file(ROOT / "examples/report-direct.json")
    validators["report.schema.json"].validate(direct)
    check_direct_review_report(direct)
    for name, edit in (("recheck counts that do not sum", lambda d: d["code_review"]["recheck"].update(supported=d["code_review"]["recheck"]["supported"] + 1)),
                       ("session counts that do not sum", lambda d: d["code_review"]["sessions"].update(failed=1)),
                       ("a refuted finding on the default list", lambda d: next(f for f in d["findings"] if f.get("recheck", {}).get("outcome") == "refuted").pop("reference")),
                       ("an AI review status the counts do not give", lambda d: d["coverage"]["ai_review"].update(status="performed", reason=None))):
        bad = copy.deepcopy(direct)
        edit(bad)
        expect_invalid("direct review report with " + name, check_direct_review_report, bad)
    bad = copy.deepcopy(direct)
    bad["builder"]["version"] = "39"
    expect_invalid("builder-39 report with direct review parts", validators["report.schema.json"].validate, bad)
    # Product-code findings the recheck did not answer (builder 42, A198): on the default
    # list; before builder 42 in reference as recheck_not_done.
    listed = json_file(ROOT / "examples/report-direct-unrechecked.json")
    validators["report.schema.json"].validate(listed)
    check_direct_review_report(listed)
    unanswered = [f for f in listed["findings"] if f.get("recheck", {}).get("outcome") in ("not_rechecked", "not_run")]
    ensure(len(unanswered) == 2 and all("reference" not in f for f in unanswered), "The unrechecked example does not list its unanswered findings")
    bad = copy.deepcopy(listed)
    next(f for f in bad["findings"] if f.get("recheck", {}).get("outcome") == "not_rechecked")["reference"] = "recheck_not_done"
    expect_invalid("builder-42 direct review finding in reference as recheck_not_done", check_direct_review_report, bad)
    bad["builder"]["version"] = "41"
    expect_invalid("builder-41 direct review finding listed without a reference", check_direct_review_report, bad)
    for f in bad["findings"]:
        if f.get("recheck", {}).get("outcome") in ("not_rechecked", "not_run"):
            f["reference"] = "recheck_not_done"
    check_direct_review_report(bad)
    # The static analysis rows a direct run rechecked (builder 41, A188): four placements.
    static = json_file(ROOT / "examples/report-direct-static.json")
    validators["report.schema.json"].validate(static)
    check_direct_review_report(static)
    for name, edit in (("static counts that do not follow the rows", lambda d: d["code_review"]["static_recheck"].update(supported=0)),
                       ("a supported row moved to reference", lambda d: next(o for o in d["observations"] if o["id"] == "obs_8352168de05d1b2815a3").update(reference="recheck_refuted"))):
        bad = copy.deepcopy(static)
        edit(bad)
        expect_invalid("static recheck report with " + name, check_direct_review_report, bad)
    bad = copy.deepcopy(static)
    bad["builder"]["version"] = "40"
    expect_invalid("builder-40 report with static recheck counts", validators["report.schema.json"].validate, bad)
    # The analysis of a stages run (builder 43): thirteen stages, six result items, problems as findings.
    stages = json_file(ROOT / "examples/report-stages.json")
    validators["report.schema.json"].validate(stages)
    check_analysis_report(stages)
    # What the platform's own tasks leave in a real report: the run of the project's tests with its
    # cases, and a module its settings file leaves out.
    ran = [e for e in stages["executions"] if e["name"] == "test.run"]
    ensure(len(ran) == 1 and ran[0]["task_key"] == "test.python" and ran[0]["test_cases"]["counts"]["failed"] == 1
           and any(c["status"] == "failed" for c in ran[0]["test_cases"]["cases"]) and stages["coverage"]["test_status"] == "failed"
           and stages["repository_settings"]["excluded_modules"] == [{"ecosystem": "python", "path": "legacy"}],
           "The stages example lacks the platform's own test run or the module its settings leave out")
    first = lambda d, verdict: next(f for f in d["findings"] if f.get("problem", {}).get("verdict") == verdict)
    for name, edit in (("a count the list does not give", lambda d: d["analysis"]["results"]["error"].update(count=9)),
                       ("a problem in no item", lambda d: d["analysis"]["results"]["vulnerability"].update(finding_ids=[], count=0)),
                       ("a wrong problem on the default list", lambda d: first(d, "wrong").pop("reference")),
                       ("an unconfirmed problem above confirmed ones", lambda d: d["analysis"]["results"]["error"]["finding_ids"].reverse()),
                       ("levels the checklist does not give", lambda d: d["analysis"]["results"]["implementation"].update(works=7, broken=0)),
                       ("a not-done stage left out", lambda d: d["analysis"]["results"]["not_done"].update(count=0, parts=[])),
                       ("a problem citing an unknown command", lambda d: first(d, "reproduced")["problem"]["commands"].append("C999")),
                       ("a screen of another artifact", lambda d: next(c for c in d["analysis"]["commands"] if "screen" in c)["screen"].update(artifact_id="x"))):
        bad = copy.deepcopy(stages)
        edit(bad)
        expect_invalid("analysis report with " + name, check_analysis_report, bad)
    for name, edit in (("an earlier builder", lambda d: d["builder"].update(version="42")),
                       ("no analysis", lambda d: d.pop("analysis")),
                       ("twelve stages", lambda d: d["analysis"]["stages"].pop()),
                       ("a stage not done without a reason", lambda d: next(s for s in d["analysis"]["stages"] if s["status"] == "not_done").pop("reason")),
                       ("a tool finding without a place", lambda d: next(f for f in d["findings"] if "problem" not in f).update(locations=[])),
                       ("an excluded module of an unknown language", lambda d: d["repository_settings"]["excluded_modules"][0].update(ecosystem="any")),
                       ("a problem without a verdict", lambda d: first(d, "wrong")["problem"].pop("verdict"))):
        bad = copy.deepcopy(stages)
        edit(bad)
        expect_invalid("analysis report schema: " + name, validators["report.schema.json"].validate, bad)
    # The same analysis of a pull request: the problems outside its change stand apart.
    staged_pull = json_file(ROOT / "examples/report-stages-pull-request.json")
    validators["report.schema.json"].validate(staged_pull)
    check_analysis_report(staged_pull)
    ensure(staged_pull["analysis"]["results"]["error"]["outside_finding_ids"] and staged_pull["analysis"]["results"]["doc_gap"]["promises"]["outside_change"] == 3 and
           staged_pull["pull_request"]["change"]["state"] == "computed", "The staged pull-request example does not tell what is outside the change")
    for name, edit in (("a problem of the change outside it too", lambda d: d["analysis"]["results"]["error"]["outside_finding_ids"].append(d["analysis"]["results"]["error"]["finding_ids"][0])),
                       ("a problem outside the change in no item", lambda d: d["analysis"]["results"]["vulnerability"].pop("outside_finding_ids")),
                       ("no pull request", lambda d: d.pop("pull_request"))):
        bad = copy.deepcopy(staged_pull)
        edit(bad)
        expect_invalid("staged pull-request report with " + name, check_analysis_report, bad)
    pull_request = json_file(ROOT / "examples/report-pull-request.json")
    validators["report.schema.json"].validate(pull_request)
    ensure(pull_request["inputs"]["source_kind"] == "git"
           and pull_request["inputs"].get("source_credential") == {"kind": "personal", "host": "github.com"},
           "The pull-request example does not name the credential kind and host of its Git fetch")
    pr = pull_request["pull_request"]
    ensure(pr["files_listed"] == pr["files_removed"] + pr["review"]["reviewable"]
           and len(pr["items"]) == sum(pr[k]["changed_lines"] + pr[k]["changed_file"] for k in ("findings", "observations"))
           and all(i["scope"] in ("changed_lines", "changed_file") for i in pr["items"]), "Pull-request report counts are inconsistent")
    bad = copy.deepcopy(pull_request)
    bad["pull_request"]["items"][0]["scope"] = "elsewhere"
    expect_invalid("pull-request item outside the changes", validators["report.schema.json"].validate, bad)
    print(f"PASS: SARIF export examples against the vendored SARIF 2.1.0 schema ({check_sarif_examples()} negative cases)")
    published = json_file(ROOT / "examples/report-go-vet.json")
    validators["report.schema.json"].validate(published)
    check_report(published, ROOT / "fixtures/go-vet")
    check_analyzer(analyzer)
    check_analyzer(go_vet)
    ensure(go_vet["exit_codes"]["findings"] == [], "go vet -json findings are not an exit-code class")
    check_observations(observations)
    gofmt_descriptor = yaml_file(ROOT / "examples/analyzer-gofmt.yaml")
    validators["analyzer.schema.json"].validate(gofmt_descriptor)
    check_analyzer(gofmt_descriptor)
    gofmt = json_file(ROOT / "examples/observations-gofmt.json")
    validators["analyzer-observations.schema.json"].validate(gofmt)
    check_analyzer_observations(gofmt)
    ensure(gofmt["analyzer"]["id"] == "go.gofmt" and gofmt["outcome"]["exit_class"] == "success_with_findings"
           and all(e["command"]["argv"][1:3] == ["-l", "--"] for e in gofmt["executions"])
           and [o["rule_id"] for o in gofmt["observations"]] == ["format_mismatch"], "Read-only gofmt example")
    for name, analyzer_id, rule, runs_code in (
            ("errcheck", "go.errcheck", "unchecked_error", False),
            ("rustdoc", "rust.rustdoc", "rustdoc::broken_intra_doc_links", True)):
        descriptor = yaml_file(ROOT / f"examples/analyzer-{name}.yaml")
        validators["analyzer.schema.json"].validate(descriptor)
        check_analyzer(descriptor)
        observed = json_file(ROOT / f"examples/observations-{name}.json")
        validators["analyzer-observations.schema.json"].validate(observed)
        check_analyzer_observations(observed)
        ensure(descriptor["id"] == observed["analyzer"]["id"] == analyzer_id
               and descriptor["executes_repository_code"] == runs_code
               and descriptor["network_policy"] == "none"
               and any(o["rule_id"] == rule and o["location_state"] == "resolved" for o in observed["observations"]),
               f"{name}: checked rule, location and execution policy")
    for name, required, build, rule in (
            ("pmd", True, False, "UnusedLocalVariable"),
            ("spotbugs", False, True, "NP_ALWAYS_NULL")):
        descriptor = yaml_file(ROOT / f"examples/analyzer-{name}.yaml")
        validators["analyzer.schema.json"].validate(descriptor)
        check_analyzer(descriptor)
        envelope = json_file(ROOT / f"examples/observations-{name}.json")
        validators["analyzer-observations.schema.json"].validate(envelope)
        check_analyzer_observations(envelope)
        ensure(descriptor["id"] == f"java.{name}" and descriptor["requires_build"] == build
               and not descriptor["executes_repository_code"] and descriptor["network_policy"] == "none",
               f"{name}: Java analyzer execution policy")
        ensure(envelope["analyzer"] == {"id": f"java.{name}", "ecosystem": "java", "required": required}
               and envelope["outcome"]["task_status"] == "succeeded"
               and any(o["rule_id"] == rule and o["location_state"] == "resolved" for o in envelope["observations"]),
               f"{name}: checked Java source location")
    for name, identity, rule in (
            ("dependency-cruiser", "javascript.dependency_cruiser", "no-cycle"),
            ("import-linter", "python.import_linter", "layering")):
        descriptor = yaml_file(ROOT / f"examples/analyzer-{name}.yaml")
        validators["analyzer.schema.json"].validate(descriptor)
        check_analyzer(descriptor)
        envelope = json_file(ROOT / f"examples/observations-{name}.json")
        validators["analyzer-observations.schema.json"].validate(envelope)
        check_analyzer_observations(envelope)
        ensure(descriptor["id"] == identity and not descriptor["requires_build"]
               and not descriptor["executes_repository_code"],
               f"{name}: dependency check without repository code")
        ensure(envelope["analyzer"]["id"] == identity and not envelope["analyzer"]["required"]
               and [o["rule_id"] for o in envelope["observations"]] == [rule]
               and envelope["observations"][0]["location_state"] == "resolved", f"{name}: source witness")
    staticcheck_negatives = check_staticcheck_pack_contracts(validators)
    print(f"PASS: analyzer pack contracts (staticcheck descriptor, real envelope example, analyzer_tools; {staticcheck_negatives} negative cases)")
    print(f"PASS: C/C++ pack (cppcheck/clang-tidy descriptors, real envelopes bound to the fixture, expected outcomes; {check_cpp_pack_contracts(validators)} negative cases)")
    print(f"PASS: JS/TS pack contracts (eslint and tsc descriptors, real envelope examples; {check_js_ts_pack_contracts(validators)} negative cases)")
    rust_negatives = check_rust_pack(validators)
    print(f"PASS: Rust pack contracts (cargo check and clippy descriptors, real envelope examples; {rust_negatives} negative cases)")
    check_python_pack(validators)
    print(f"PASS: structure and secrets pack contracts (lizard, jscpd, gitleaks descriptors and real envelopes; {check_structure_pack_contracts(validators)} negative cases)")
    print(f"PASS: pattern taint pack (opengrep descriptor, embedded rule files and real envelope; {check_opengrep_pack(validators)} negative cases)")
    review_validator = validators["review-record.schema.json"]
    pack_doc, role_files = pack_selection()
    role_raw = {stage: (ROOT / "examples/review" / (stage + ".json")).read_text(encoding="utf-8") for stage in ROLE_STAGES}
    role_docs = {stage: json.loads(text) for stage, text in role_raw.items()}
    for doc in role_docs.values():
        review_validator.validate(doc)
    check_stage_examples(role_docs, role_raw, pack_doc, role_files)
    path_rows = check_path_class_table()
    not_shipped_negatives = check_not_shipped_examples(role_docs)
    print(f"PASS: candidate_not_shipped marker bound to the evidence ({path_rows} path classes shared with the Go rule; {not_shipped_negatives} negative cases)")
    held_back_negatives = check_held_back_summary_contract()
    print(f"PASS: held-back hypotheses and set-aside candidates left out of the summary counts and priorities, by builder; {held_back_negatives} negative cases")
    workflow_negatives = check_workflow_example(review_validator, pack_doc, role_files)
    print(f"PASS: workflow routes and submitted source attached to the accepted document contract; {workflow_negatives} negative cases")
    workflow_report = copy.deepcopy(unscreened)
    workflow_artifact = next(a for a in workflow_report["artifacts"] if a["task_key"] == "review.documents" and a["media_type"] == "application/vnd.codeye.review+json")
    workflow_artifact["decoder"] = "application/vnd.codeye.review+json;schema_version=0.5"
    validators["report.schema.json"].validate(workflow_report)
    workflow_report["builder"]["version"] = "13"
    expect_invalid("older builder claiming the workflow document decoder", validators["report.schema.json"].validate, workflow_report)
    workflow_report = copy.deepcopy(report)
    doc_call = next(c for c in workflow_report["coverage"]["review_calls"] if c["role"] == "documents")
    workflow_report["coverage"]["review_calls"].append(dict(doc_call, purpose="workflow_selection"))
    validators["report.schema.json"].validate(workflow_report)
    workflow_report["builder"]["version"] = "13"
    expect_invalid("older builder marking a workflow selection call", validators["report.schema.json"].validate, workflow_report)
    probe_negatives = check_probe_example(review_validator, role_docs, role_raw)
    print(f"PASS: review navigation probe bound to the example snapshot; {probe_negatives} negative cases")
    contract_negatives = check_contract_example(review_validator, pack_doc, role_files)
    print(f"PASS: final contract review bound to accepted documents and overview artifacts; {contract_negatives} negative cases")
    slice_negatives = check_slice_examples(slice_examples(), validators)
    print(f"PASS: review slices (scope and review records bound to the coverage fixture; {slice_negatives} negative cases)")
    triage_negatives = check_triage_examples(triage_examples(), validators)
    print(f"PASS: diagnostic triage slot (triage and verify records bound to the triage fixture; {triage_negatives} negative cases)")
    leads_negatives = check_leads_examples(leads_examples(), validators)
    print(f"PASS: lead follow-up (investigation, follow-up and verify records bound to each other; {leads_negatives} negative cases)")
    explore_negatives = check_explore_example(validators) + check_explore_report(validators, report)
    print(f"PASS: read-only exploration (tool calls chained into the call digest, served reads bound to their excerpts, report counts; {explore_negatives} negative cases)")
    session_negatives = check_session_log_example(validators)
    print(f"PASS: review session tool log (schema, digest chained over the entries, counts; {session_negatives} negative cases)")
    session_record_negatives = check_session_record_example(validators)
    print(f"PASS: direct review session record (schema, tool counts, candidates bound to the submissions, message order; {session_record_negatives} negative cases)")
    recheck_record_negatives = check_recheck_record_example(validators)
    print(f"PASS: recheck record (schema, combined outcome from the runs, served citations, refuting evidence, target upstream, step order; {recheck_record_negatives} negative cases)")
    options_negatives = check_options_example(validators)
    print(f"PASS: review comparison candidates (option files, purpose calls and passes of the example record, report counts; {options_negatives} negative cases)")
    # Review 2.0.0 (docs/REVIEW.md#복구-경로): a stage keeps at most three calls (the
    # request, one repair, one retry of a reply that was not JSON).
    retried = copy.deepcopy(role_docs["verify"])
    first = retried["calls"][0]
    retried["calls"] = [dict(first, attempt=1, output_errors=["evidence_id_dropped", "evidence_id_unknown"]),
                        dict(first, attempt=2, outcome="output_rejected", output_errors=["output_not_json"], usage=None),
                        dict(first, attempt=3)]
    review_validator.validate(retried)
    too_many = copy.deepcopy(retried)
    too_many["calls"].append(dict(first, attempt=4))
    expect_invalid("review stage with four calls", review_validator.validate, too_many)
    fourth = copy.deepcopy(retried)
    fourth["calls"][2]["attempt"] = 4
    expect_invalid("review call attempt 4", review_validator.validate, fourth)
    # A call names the reasoning effort it sent (docs/REVIEW.md#역할별-모델-설정);
    # a call that sent none has no field, as every earlier record.
    with_effort = copy.deepcopy(role_docs["investigate"])
    with_effort["calls"][0]["effort"] = "high"
    review_validator.validate(with_effort)
    with_effort["calls"][0]["effort"] = "extreme"
    expect_invalid("review call with an unknown effort", review_validator.validate, with_effort)
    with_effort["calls"][0]["effort"] = ""
    expect_invalid("review call with an empty effort", review_validator.validate, with_effort)
    # A call that ended for its provider names its HTTP status and OpenCode's
    # error type; a call not sent for an earlier such failure claims no
    # request (docs/REVIEW.md#공급자가-계속-실패할-때, A136).
    provider = copy.deepcopy(role_docs["investigate"])
    failed_call = provider["calls"][0]
    failed_call.update(outcome="model_unavailable", provider_status=530, provider_error="provider.internal")
    review_validator.validate(provider)
    review_validator.validate(dict(provider, calls=[dict(failed_call, provider_error="other")]))
    # One list of provider error types: the record and report schemas, the
    # API and the worker's record package name the same ones.
    provider_errors = json_file(ROOT / "schemas/review-record.schema.json")["$defs"]["call"]["properties"]["provider_error"]["enum"]
    ensure(json_file(ROOT / "schemas/report.schema.json")["$defs"]["reviewCall"]["properties"]["provider_error"]["enum"] == provider_errors, "report provider_error enum differs from the review record's")
    ensure(yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]["OpenCodeSettings"]["properties"]["provider_error"]["enum"] == provider_errors, "OpenCodeSettings provider_error enum differs from the review record's")
    go_list = re.search(r"var providerErrors = \[\]string\{(.*?)\}", (ROOT / "internal/worker/review/record/stage.go").read_text(encoding="utf-8"), re.S)
    ensure(go_list is not None and re.findall(r'"([^"]+)"', go_list.group(1)) + ["other"] == provider_errors, "record.providerErrors differs from the schema enum")
    web_list = re.search(r"export const providerErrors: readonly string\[\] = \[(.*?)\];", (ROOT / "web/src/providerErrors.ts").read_text(encoding="utf-8"), re.S)
    ensure(web_list is not None and re.findall(r"'([^']+)'", web_list.group(1)) == provider_errors, "web providerErrors differs from the schema enum")
    provider["calls"].append(dict(failed_call, attempt=2, request_sha256="", request_bytes=0, opencode_version="", usage=None, provider_failure_earlier=True))
    review_validator.validate(provider)
    for name, change in {
        "review call with provider detail on an accepted call": lambda c: c.update(outcome="accepted"),
        "review call with a provider status out of range": lambda c: c.update(provider_status=1033),
        "review call with a malformed provider error": lambda c: c.update(provider_error="<html>"),
        "review call with an unlisted provider error": lambda c: c.update(provider_error="provider.network"),
    }.items():
        bad = copy.deepcopy(provider)
        change(bad["calls"][0])
        expect_invalid(name, review_validator.validate, bad)
    for name, change in {
        "review call not sent with a request digest": lambda c: c.update(request_sha256="a" * 64),
        "review call not sent with a request size": lambda c: c.update(request_bytes=1024),
        "review call not sent with an OpenCode version": lambda c: c.update(opencode_version="2.4.5"),
        "review call not sent with a timeout outcome": lambda c: c.update(outcome="model_timeout"),
    }.items():
        bad = copy.deepcopy(provider)
        change(bad["calls"][1])
        expect_invalid(name, review_validator.validate, bad)
    # Schema 0.7 (docs/REVIEW.md#schema-07줄-번호-인용): narrowed citations, a
    # candidate's mechanism, wider candidate IDs and longer prose; none of them
    # is valid in an earlier record, which keeps its own bounds.
    wide = copy.deepcopy(role_docs["investigate"])
    wide["evidence"][0]["origin"] = "cited"
    wide["candidates"][0].update(id="investigate_16", mechanism="m" * 2400, impact="i" * 1200)
    review_validator.validate(wide)
    earlier = copy.deepcopy(role_docs["investigate"])
    earlier["schema_version"] = "0.2"
    earlier["candidates"][0].pop("mechanism", None)
    review_validator.validate(earlier)
    seven_negatives = {
        "0.7 mechanism over 2400 bytes": (wide, lambda d: d["candidates"][0].update(mechanism="m" * 2401)),
        "0.7 prose over 1200 bytes": (wide, lambda d: d["candidates"][0].update(impact="i" * 1201)),
        "0.7 candidate ID beyond 16": (wide, lambda d: d["candidates"][0].update(id="investigate_17")),
        "0.7 unknown origin": (wide, lambda d: d["evidence"][0].update(origin="whole")),
        "cited origin on an earlier record": (earlier, lambda d: d["evidence"][0].update(origin="cited")),
        "mechanism on an earlier record": (earlier, lambda d: d["candidates"][0].update(mechanism="m")),
        "fifth candidate ID on an earlier record": (earlier, lambda d: d["candidates"][0].update(id="investigate_5")),
        "prose over 400 bytes on an earlier record": (earlier, lambda d: d["candidates"][0].update(impact="i" * 401)),
    }
    for name, (base, edit) in seven_negatives.items():
        bad = copy.deepcopy(base)
        edit(bad)
        expect_invalid(name, review_validator.validate, bad)
    print(f"PASS: review record schema 0.7 bounds and earlier-record bounds; {len(seven_negatives)} negative cases")
    dependencies = json_file(ROOT / "examples/dependencies.json")
    validators["dependencies.schema.json"].validate(dependencies)
    for name, edit in {
        "succeeded but partial": lambda d: d.update(task_status="succeeded"),
        "failed without reason": lambda d: d.update(reason=None),
        "shared cache without key": lambda d: d["cache"].update(key=None),
        "skipped_policy not skipped": lambda d: d.update(task_status="skipped_policy"),
        "unknown task key": lambda d: d.update(task_key="deps.go.x"),
    }.items():
        bad = copy.deepcopy(dependencies)
        edit(bad)
        expect_invalid("dependency record " + name, validators["dependencies.schema.json"].validate, bad)
    js_dependencies = json_file(ROOT / "examples/dependencies-javascript.json")
    validators["dependencies.schema.json"].validate(js_dependencies)
    for name, edit in {
        "installed_dirs in a shared cache": lambda d: d.update(cache={"kind": "shared", "key": "javascript/pnpm"}),
        "installed_dirs of another ecosystem": lambda d: d.update(module={"ecosystem": "rust", "id": "rust:web", "path": "web"}, task_key="deps.rust.m01"),
        "installed dir not node_modules": lambda d: d.update(installed_dirs=["web/vendor"]),
    }.items():
        bad = copy.deepcopy(js_dependencies)
        edit(bad)
        expect_invalid("dependency record " + name, validators["dependencies.schema.json"].validate, bad)
    for name in ("examples/environment.json", "examples/environment-documents.json"):
        environment = json_file(ROOT / name)
        validators["environment.schema.json"].validate(environment)
        check_environment_example(environment)
    document_search = json_file(ROOT / "examples/documentation-gaps.json")
    validators["environment.schema.json"].validate(document_search)
    discover_docs = document_search["documents"]
    for gap in discover_docs["documentation_gaps"]:
        selected = [item["path"] for item in discover_docs["items"] if item["status"] == "selected"]
        ensure(gap["searched"] == selected, "Documentation search example must use the complete guide set")
        ensure(gap["source"]["start_line"] <= gap["source"]["end_line"], "Invalid source range in documentation search example")
    platform = yaml_file(ROOT / "examples/platform.yaml")
    scheduler = platform["scheduler"]
    ensure(0 < scheduler["heartbeat_seconds"] < scheduler["lease_seconds"] - scheduler["lease_safety_margin_seconds"], "Invalid lease timing")
    for pool in platform["pools"]:
        ensure(0 <= pool["min_workers"] <= pool["max_workers"], "Invalid pool bounds")
    project = yaml_file(ROOT / "examples/project.yaml")
    ensure(project["analysis"]["profile"] == "deep-review", "Unexpected example default profile")
    pack_file = ROOT / "prompts/review/pack.yaml"
    pack = yaml_file(pack_file)
    pack_paths = ["pack.yaml", pack["core"], pack["domains"], *pack["roles"].values(), *pack["languages"].values()]
    digest = hashlib.sha256()
    for relative in sorted(set(pack_paths)):
        path = within_root(pack_file.parent / relative)
        ensure(path.is_file(), "Missing prompt: " + relative)
        digest.update(relative.encode("utf-8") + b"\0" + path.read_bytes() + b"\0")
    # Every defined requirement is cited by a test row or the trace table (check_doc_ids also
    # requires a trace-table row of its own); REQ-a~b ranges name every number in them.
    required = set(requirement_ids((ROOT / "docs/REQUIREMENTS.md").read_text(encoding="utf-8")))
    trace = set(cited_requirement_ids((ROOT / "docs/TESTING.md").read_text(encoding="utf-8")))
    ensure(required.issubset(trace), "Unmapped requirements: " + str(sorted(required - trace)))
    openapi_refs = check_openapi(ROOT / "api/openapi.yaml")
    # Negative cases pick findings by shape, not by position: the builder orders them.
    claimed = next(i for i, f in enumerate(report["findings"]) if f["claims"] and f["claims"][0]["evidence_ids"])
    located = next(i for i, f in enumerate(report["findings"]) if f["locations"])
    bad = copy.deepcopy(report)
    bad["summary"]["total_findings"] += 1
    expect_invalid("invented total", lambda d: check_report(d, modules_root), bad)
    bad = copy.deepcopy(report)
    bad["findings"][claimed]["claims"][0]["evidence_ids"] = ["missing"]
    expect_invalid("missing evidence", lambda d: check_report(d, modules_root), bad)
    bad = copy.deepcopy(report)
    bad["findings"][claimed]["validation"] = "reproduced"
    expect_invalid("reproduced without execution", validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(report)
    bad["findings"][located]["locations"][0]["path"] = "../outside.py"
    expect_invalid("path traversal", lambda d: check_report(d, modules_root), bad)
    bad = copy.deepcopy(published)
    bad["observations"][0]["raw_ref"]["artifact_id"] = "unknown"
    expect_invalid("unbound raw stream", check_report, bad)
    bad = copy.deepcopy(published)
    bad["quality_verdict"] = "no_actionable_findings"
    expect_invalid("clean without AI review", check_report, bad)
    ensure(not published["export"]["include_code"] and all("fingerprint" not in f for f in published["findings"]), "Code-free example carries a fingerprint")
    for field, value in (("fingerprint", "fp2:" + "0" * 64),
                         ("fingerprint_basis", {"scheme": "fp2", "producer": "tool", "analyzer": "go.vet", "rule": "printf", "paths": ["example.go"], "symbols": [], "context": "unavailable", "move_key": "fp2:" + "1" * 64})):
        bad = copy.deepcopy(published)
        bad["findings"][0][field] = value
        expect_invalid("code-free export with " + field, validators["report.schema.json"].validate, bad)
    # Rule context: the code-free export keeps the mode but not the configuration paths or digest.
    context = {"rule_pack": "codeye-go-staticcheck", "rule_pack_version": "2", "selection": ["-checks", "SA*"], "repository_config": "honored",
               "source_suppressions": "reported", "config": "recorded"}
    ok = copy.deepcopy(published)
    ok["coverage"]["tools"][0]["rule_context"] = context
    validators["report.schema.json"].validate(ok)
    check_report(ok, ROOT / "fixtures/go-vet")
    for field, value in (("config_digest", "0" * 64), ("config_paths", ["staticcheck.conf"])):
        bad = copy.deepcopy(ok)
        bad["coverage"]["tools"][0]["rule_context"][field] = value
        expect_invalid("code-free export with rule-context " + field, validators["report.schema.json"].validate, bad)
        expect_invalid("code-free export with rule-context " + field + " (cross-field)", check_report, bad)
    bad = copy.deepcopy(ok)
    bad["coverage"]["tools"][0]["rule_context"]["config"] = "not_read"
    expect_invalid("honored repository configuration marked not read", validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(ok)
    bad["coverage"]["tools"][0]["rule_context"].update(source_suppressions="honored", unreported_suppression_rules=["U1000"])
    expect_invalid("unreported suppression rules without reported suppressions", validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(ok)
    bad["coverage"]["tools"][0]["rule_context"].update(repository_config="overridden", config="not_read", config_digest="0" * 64)
    bad["export"]["include_code"] = True
    expect_invalid("rule context records configuration it did not read", validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(published)
    bad["observations"][0]["suppressed"] = True
    bad["findings"][0]["observation_ids"] = [bad["observations"][0]["id"]]
    expect_invalid("finding from a suppressed observation", check_report, bad)
    # Analysis sections (docs/REPORT.md#분석-종류별-절): a revision without them keeps the flat
    # layout, and a sectioned one partitions observations and findings exactly once.
    ensure("overview" not in published and "overview" in report, "Section presence of the report examples")
    tool_with = lambda d, key: next(t for l in d["static_analysis"]["languages"] for t in l["tools"] if t[key])
    section_cases = {
        "report with only some sections": lambda d: d.pop("secrets"),
        "observation dropped from its section": lambda d: d["secrets"]["detections"].pop(),
        "observation listed twice": lambda d: d["secrets"]["detections"].append(dict(d["secrets"]["detections"][0])),
        "finding in static analysis and code review": lambda d: d["code_review"]["finding_ids"].append(tool_with(d, "finding_ids")["finding_ids"][0]),
        "finding dropped from code review": lambda d: d["code_review"]["finding_ids"].pop(),
        "invented metric maximum": lambda d: d["metrics"]["metrics"][0].update(max_value=d["metrics"]["metrics"][0]["max_value"] + 1),
        "invented section finding count": lambda d: next(s for s in d["overview"]["sections"] if s["key"] == "code_review")["counts"].update(findings=99),
        "invented gap count": lambda d: next(s for s in d["overview"]["sections"] if s["key"] == "gaps")["counts"].update(gaps=99),
        "failed tool row read as success": lambda d: next(t for l in d["static_analysis"]["languages"] for t in l["tools"] if t["task_status"] == "failed").update(exit_class="success_without_findings"),
        "model statement without a performed role": lambda d: d["documents"]["model"].update(state="not_performed"),
        "code-free export with model text": lambda d: (d["export"].update(include_code=False), [o.update(raw_message=None) for o in d["observations"]]),
        "section evidence hash mismatch": lambda d: d["documents"]["evidence"][0].update(blob_sha256="0" * 64),
        "section statement cites unknown evidence": lambda d: d["documents"]["contracts"][0]["evidence_ids"].append("ev_missing"),
        "comparison changes its contract": lambda d: d["documents"]["comparisons"][0].update(statement="다른 문서 계약에 대한 판정이다."),
        "comparison verdict without implementation": lambda d: d["documents"]["comparisons"][0].update(code_evidence_ids=[]),
        "comparison uses code outside its scope": lambda d: d["documents"]["comparisons"][1].update(
            status="match", code_evidence_ids=d["documents"]["comparisons"][0]["code_evidence_ids"]),
    }
    for name, edit in section_cases.items():
        bad = copy.deepcopy(report)
        edit(bad)
        expect_invalid(name, lambda d: check_report(d, modules_root), bad)
    # An AI review the run requested and that ran cannot pass as one it did not request (A181).
    bad = copy.deepcopy(report)
    bad["coverage"]["ai_review"].update(status="not_requested", reason=None)
    bad["status"] = "completed"
    expect_invalid("requested AI review passed as not requested", lambda d: check_report(d, modules_root), bad)
    bad = copy.deepcopy(published)
    bad["gaps"] = []
    expect_invalid("flat revision with a sections block", lambda d: check_report(d, ROOT / "fixtures/go-vet"), bad)
    # Review slices and the ledger (docs/REPORT.md#모듈별-검토-장부).
    ensure(all(r["code_review"].get("ledger", {}).get("files") for r in (slices_report, report)), "Line coverage is missing in the report examples")
    store = lambda d: next(m for m in d["code_review"]["ledger"]["modules"] if m["module_id"] == "go:store")
    ledger_cases = {
        "ledger files that do not add up": lambda d: store(d).update(files_sent_to_model=store(d)["files_sent_to_model"] + 1),
        "ledger status not following its rows": lambda d: d["code_review"]["ledger"].update(status="complete"),
        "ledger dropped while review.scope ran": lambda d: d["code_review"].pop("ledger"),
        "ledger slice differs from its task": lambda d: store(d)["slices"][0].update(status="failed"),
        "ledger counts fewer calls than listed": lambda d: d["code_review"]["ledger"].update(calls_used=1),
        "ledger request bytes differ": lambda d: d["code_review"]["ledger"].update(request_bytes_sent=1),
        "review call naming another role's task": lambda d: d["coverage"]["review_calls"][0].update(task_key="review.verify.s001"),
        "slice finding of an unplanned slice": lambda d: [f.update(id="review_s097_x") for f in d["findings"] if f["id"].startswith("review_s001_")],
        "overview scope not from the ledger": lambda d: next(s for s in d["overview"]["sections"] if s["key"] == "code_review")["counts"].update(files_sent_to_model=0),
        "accepted lines beyond the request": lambda d: d["code_review"]["ledger"]["files"][0].update(reviewed_lines=1_000_000),
        "requested files total differs from the module": lambda d: store(d).update(files_requested=0),
    }
    for name, edit in ledger_cases.items():
        bad = copy.deepcopy(slices_report)
        edit(bad)
        expect_invalid(name, lambda d: check_report(d, coverage_root), bad)
    for name, edit in {"ledger with an invalid ceiling": lambda d: d["code_review"]["ledger"].update(max_calls=14),
                       "ledger with an unknown status": lambda d: d["code_review"]["ledger"].update(status="verified"),
                       "review call with an invalid task key": lambda d: d["coverage"]["review_calls"][0].update(task_key="review.scope")}.items():
        bad = copy.deepcopy(slices_report)
        edit(bad)
        expect_invalid(name, validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(report)
    bad["builder"]["version"] = "5"
    bad["coverage"]["review_calls"][0]["task_key"] = "review.environment"
    expect_invalid("builder-5 revision with a review call task key", lambda d: check_report(d, modules_root), bad)
    bad = copy.deepcopy(plan)
    bad["tasks"][0]["depends_on"] = [bad["tasks"][-1]["id"]]
    expect_invalid("cyclic plan", check_plan, bad)
    bad = copy.deepcopy(analyzer)
    bad["exit_codes"]["findings"] = [0]
    expect_invalid("exit-code overlap", check_analyzer, bad)
    bad = copy.deepcopy(observations)
    bad["observations"].pop()
    expect_invalid("observation count drift", check_observations, bad)
    bad = copy.deepcopy(observations)
    bad["outcome"].update(task_status="succeeded", reason=None, exit_class="success_without_findings")
    expect_invalid("zero findings with observations", check_observations, bad)
    bad = copy.deepcopy(observations)
    bad["executions"][3]["stdout"]["truncated"] = True
    expect_invalid("truncated success", check_observations, bad)
    bad = copy.deepcopy(observations)
    bad["workspace_drift"] = ["clean/c.go"]
    expect_invalid("success with drift", check_observations, bad)
    bad = copy.deepcopy(observations)
    bad["observations"][0]["location_state"] = "unresolved_missing_file"
    expect_invalid("unresolved with location", validators["go-vet-observations.schema.json"].validate, bad)
    bad = copy.deepcopy(observations)
    bad["outcome"].update(task_status="failed", reason=None)
    expect_invalid("failure without reason", validators["go-vet-observations.schema.json"].validate, bad)
    bad = copy.deepcopy(observations)
    bad["executions"][0]["command"]["dir"] = "/home/user/workspace"
    expect_invalid("node path in command dir", validators["go-vet-observations.schema.json"].validate, bad)
    bad = copy.deepcopy(json_file(ROOT / "examples/doctor.json"))
    bad["checks"][0]["status"] = "success"
    expect_invalid("unknown doctor status", validators["doctor.schema.json"].validate, bad)
    bad = copy.deepcopy(json_file(ROOT / "examples/doctor.json"))
    bad["checks"][-1]["id"] = "host"
    expect_invalid("missing doctor capability", validators["doctor.schema.json"].validate, bad)
    check_doctor_operations(validators["doctor.schema.json"], json_file(ROOT / "examples/doctor.json"))
    verify_example = json_file(ROOT / "examples/stored-report-verify.json")
    validators["report-verify.schema.json"].validate(verify_example)
    bad = copy.deepcopy(verify_example)
    bad["builders"][3]["failures"][0]["reason"] = "invalid: status, verdict or builder is invalid"
    expect_invalid("report verify failure with a message instead of a reason code", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    bad["builders"][3]["failures"][0]["title"] = "finding title"
    expect_invalid("report verify failure carrying report content", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    bad["outcome"] = "all_opened"
    expect_invalid("report verify all opened with failures", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    bad["outcome"] = "refused"
    expect_invalid("report verify refusal without its reason", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    bad["builders"][1]["policy"]["revisions"][0]["match"] = "password = \"...\""
    expect_invalid("report verify policy revision carrying the matched text", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    bad["builders"][1]["policy"]["codes"] = {"execution_claim": 1}
    expect_invalid("report verify policy code outside the closed list", validators["report-verify.schema.json"].validate, bad)
    bad = copy.deepcopy(verify_example)
    del bad["builders"][0]["policy"]
    expect_invalid("report verify builder without its policy pass", validators["report-verify.schema.json"].validate, bad)
    stopped = copy.deepcopy(verify_example)
    stopped["stopped_at"] = stopped["builders"][3]["failures"][0]["report_id"]
    stopped["builders"][3]["failures"][0]["reason"] = "render_timeout"
    stopped["builders"][3]["reasons"] = {"render_timeout": 1}
    stopped["complete"] = False
    validators["report-verify.schema.json"].validate(stopped)
    bad = copy.deepcopy(stopped)
    bad["complete"] = True
    expect_invalid("report verify stopped at a revision but complete", validators["report-verify.schema.json"].validate, bad)
    check_upgrade_output(validators["upgrade.schema.json"], json_file(ROOT / "examples/upgrade.json"))
    role_calls = copy.deepcopy(published)
    role_calls["coverage"]["review_calls"] = [
        {key: call[key] for key in ("role", "model", "opencode_version", "pack_sha256", "request_sha256", "outcome", "pack_id", "pack_version")}
        for stage in ROLE_STAGES for call in role_docs[stage]["calls"]]
    validators["report.schema.json"].validate(role_calls)
    bad = copy.deepcopy(role_calls)
    bad["coverage"]["review_calls"][0]["pack_sha256"] = "invalid"
    expect_invalid("unbound report prompt digest", validators["report.schema.json"].validate, bad)
    bad = copy.deepcopy(role_calls)
    del bad["coverage"]["review_calls"][0]["pack_id"]
    expect_invalid("report review call without its pack", validators["report.schema.json"].validate, bad)
    effort = copy.deepcopy(role_calls)
    effort["coverage"]["review_calls"][0]["effort"] = "max"
    validators["report.schema.json"].validate(effort)
    effort["coverage"]["review_calls"][0]["effort"] = "HIGH"
    expect_invalid("report review call with an unknown effort", validators["report.schema.json"].validate, effort)
    provider = copy.deepcopy(role_calls)
    calls = provider["coverage"]["review_calls"]
    calls[0].update(outcome="model_unavailable", provider_status=530, provider_error="provider.internal")
    calls.append(dict(calls[0], request_sha256="", opencode_version="", provider_failure_earlier=True))
    validators["report.schema.json"].validate(provider)
    for name, change in {
        "report review call with provider detail on an accepted call": lambda d: d["coverage"]["review_calls"][0].update(outcome="accepted"),
        "report review call not sent with a request digest": lambda d: d["coverage"]["review_calls"][-1].update(request_sha256="a" * 64),
        "report review call with a provider status out of range": lambda d: d["coverage"]["review_calls"][0].update(provider_status=99),
        "report review call with an unlisted provider error": lambda d: d["coverage"]["review_calls"][0].update(provider_error="provider.network"),
    }.items():
        bad = copy.deepcopy(provider)
        change(bad)
        expect_invalid(name, validators["report.schema.json"].validate, bad)
    # The largest operator-set call ceiling fits the report.
    most = copy.deepcopy(role_calls)
    most["coverage"]["review_calls"] = [dict(role_calls["coverage"]["review_calls"][0]) for _ in range(2013)]
    validators["report.schema.json"].validate(most)
    most["coverage"]["review_calls"].append(dict(role_calls["coverage"]["review_calls"][0]))
    expect_invalid("report with 2014 review calls", validators["report.schema.json"].validate, most)
    role_calls["coverage"]["review_calls"][0]["pack_version"] = "2.0.0 rc1"
    expect_invalid("invalid report pack version", validators["report.schema.json"].validate, role_calls)

    def role_case(stage, edit, check):
        docs = copy.deepcopy(role_docs)
        edit(docs[stage])
        return lambda _: check(docs[stage]) if check else check_stage_examples(docs, role_raw, pack_doc, role_files)

    def set_key(key, value, index=0, field=None):
        def edit(doc):
            if field is None:
                doc[key] = value
            else:
                doc[key][index][field] = value
        return edit

    fake_id = "ev_" + "0" * 24
    role_negative = [
        ("review fabricated evidence", "investigate", lambda d: d["candidates"][0]["evidence_ids"].append(fake_id), None),
        ("review scope generalization", "documents", set_key("contracts", ".", 1, "applies_to"), None),
        ("review pack digest drift", "verify", set_key("calls", "0" * 64, 0, "pack_sha256"), None),
        ("review language guide outside the selection", "investigate", lambda d: d["calls"][0]["pack_files"].insert(3, "languages/python.md"), None),
        ("review altered upstream candidate", "verify", lambda d: d["candidates"][0].update(title=d["candidates"][0]["title"] + "!"), None),
        ("review verify relabels an upstream excerpt", "verify", lambda d: shared_excerpt(d, role_docs["investigate"]).update(origin="declaration"), None),
        ("review model reproduction verdict", "verify", set_key("verifications", "reproduced", 0, "verdict"), review_validator.validate),
        ("review source text", "investigate", lambda d: d["evidence"][0].update(text="raw source"), review_validator.validate),
        ("review platform verdict in environment output", "environment", lambda d: d["environment_notes"][0].update(status="satisfied"), review_validator.validate),
        ("review interpret candidate without observation", "interpret", lambda d: d["candidates"][0].pop("observation_ids"), review_validator.validate),
        ("review failed record keeps accepted call", "documents", lambda d: [d.update(outcome="failed", failure_reason="model_timeout")] + [d.pop(k) for k in ("contracts", "conflicts", "questions", "instruction_notes")], review_validator.validate),
        ("review investigate given raw tool observations", "investigate", lambda d: d.update(observations=docs_obs), review_validator.validate),
        ("review source range outside the file", "investigate", lambda d: d["evidence"][0].update(end_line=100000), None),
        ("review unknown counterevidence", "verify", lambda d: d["verifications"][0].update(counterevidence_ids=[fake_id]), None),
    ]
    docs_obs = copy.deepcopy(role_docs["interpret"]["observations"])
    for name, stage, edit, check in role_negative:
        expect_invalid(name, role_case(stage, edit, check), None)
    bad = copy.deepcopy(activity)
    bad["stages"][3]["counts"]["timed_out"] = 0
    expect_invalid("zero stage count", activity_validator.validate, bad)
    bad = copy.deepcopy(activity)
    bad["stages"][3]["reasons"] = ["tool_failed", "handler_error"]
    expect_invalid("unsorted stage reasons", lambda doc: check_activity(doc, stage_order), bad)
    bad = copy.deepcopy(activity)
    bad["detail"] = None
    expect_invalid("stage detail without run", lambda doc: check_activity(doc, stage_order), bad)
    bad = copy.deepcopy(api)
    bad["TaskStage"] = {"enum": [*stage_order, "lint"]}
    expect_invalid("stage enum drift", lambda doc: check_stage_enums(doc, stage_order, stored_stages, stage_states), bad)
    ensure(not (ROOT / "docs/02-benchmark.md").exists(), "Standalone comparison document is out of scope")
    print(f"PASS: {code_refs} document references from source, schema and example files")
    print(f"PASS: {named} tracked text files and their paths without stage labels")
    print(f"PASS: {doc_ids} acceptance-test, requirement and decision ids unique; every requirement has a trace row; tests cited by decisions, the trace table and document prose exist")
    print(f"PASS: {moded} tracked text files and their paths without run-mode names (outside the history files)")
    print(f"PASS: {link_count} local Markdown file links; {len(validators)} JSON Schemas; 24 example contracts")
    print(f"PASS: example evidence hashes/ranges/counts; DAG; {len(required)} requirements traced; {openapi_refs} OpenAPI references")
    print(f"PASS: task stage enums (domain/OpenAPI/migration 0027/progress: {len(stage_order)} stages, {len(stage_states)} states)")
    print(f"PASS: {25 + len(section_cases) + len(role_negative) + observation_negatives} negative cases; example policy timing; prompt manifest")
    print("Prompt pack SHA-256:", digest.hexdigest())
    print(f"review instructions {pack_doc['version']} (Go-only selection):", ", ".join(f"{role} {value['digest'][:12]}" for role, value in role_files.items()))
    print("Scope: documentation/fixture contracts only; not CODEYE runtime or model-quality evidence.")


def check_additional_observation_example(report: dict, validator) -> int:
    observed = copy.deepcopy(report)
    row = observed["documents"]["comparisons"][0]
    row["status"] = "unknown"
    catalog = {e["id"]: e for e in observed["documents"]["evidence"]}
    source = catalog[row["code_evidence_ids"][0]]
    split = (source["start_line"] + source["end_line"]) // 2

    def window(start, end):
        evidence = dict(source, start_line=start, end_line=end)
        evidence.pop("excerpt", None)
        identity = f'{observed["inputs"]["manifest_sha256"]}\0{evidence["path"]}\0{evidence["blob_sha256"]}\0{start}:{end}'
        evidence["id"] = "ev_" + hashlib.sha256(identity.encode()).hexdigest()[:24]
        observed["documents"]["evidence"].append(evidence)
        catalog[evidence["id"]] = evidence
        return evidence["id"]

    prior = window(source["start_line"], split)
    covered = window(source["start_line"] + 1, split)
    new = window(split + 1, source["end_line"])
    row["code_evidence_ids"] = [prior]
    row["additional_observation"] = {"reason": "호출부에서 별도의 처리 함수까지 읽었지만 전체 경로는 미확인이다.",
                                     "code_evidence_ids": [covered, prior, new]}
    key = "review.contract"
    task = next(t for t in observed["tasks"] if t["key"] == key)
    task.update(status="succeeded")
    role = {"key": key, "result": "accepted", "task_status": "succeeded"}
    for roles in (observed["coverage"]["ai_review"]["optional_tasks"], observed["code_review"]["roles"]):
        roles[:] = [r for r in roles if r["key"] != key] + [role]
    calls = observed["coverage"]["review_calls"]
    calls.append(dict(calls[0], task_key=key, role="contract", outcome="accepted"))
    validator.validate(observed)
    check_document_comparisons(observed, catalog)

    invalid_refs = (("old evidence only", [covered, prior]), ("duplicate evidence", [prior, new, prior]),
                    ("unknown evidence", [new, "ev_" + "0" * 24]))
    for name, refs in invalid_refs:
        row["additional_observation"]["code_evidence_ids"] = refs
        expect_invalid(name, lambda r: check_document_comparisons(r, catalog), observed)

    row["additional_observation"]["code_evidence_ids"] = [prior, new]
    catalog[new] = dict(catalog[new], kind="test")
    expect_invalid("only a test adds lines", lambda r: check_document_comparisons(r, catalog), observed)
    catalog[new] = dict(catalog[new], kind="code", path="other/file.go")
    row["applies_to"] = source["path"]
    expect_invalid("new observation outside narrowed scope", lambda r: check_document_comparisons(r, catalog), observed)
    return len(invalid_refs) + 2



def check_upgrade_output(validator, example):
    """codeye upgrade --format json (A137): the example validates; an upgrade
    reported as done with a failed step, a failure after the switch without
    a failed step or without a next step, a step outside the closed list and
    a dry run that claims a changed service do not."""
    validator.validate(example)
    bad = copy.deepcopy(example)
    bad["steps"][-1]["result"] = "failed"
    expect_invalid("upgrade reported as done with a failed check", validator.validate, bad)
    bad = copy.deepcopy(example)
    bad["outcome"] = "failed_after_switch"
    expect_invalid("failure after the switch without a failed step", validator.validate, bad)
    bad["steps"][-1]["result"] = "failed"
    bad["next"] = []
    expect_invalid("failure after the switch without what to do", validator.validate, bad)
    bad = copy.deepcopy(example)
    bad["steps"].append({"name": "migrate", "result": "done"})
    expect_invalid("upgrade step outside the closed list", validator.validate, bad)
    bad = copy.deepcopy(example)
    bad["outcome"], bad["dry_run"] = "planned", True
    expect_invalid("dry run that changed the service", validator.validate, bad)
    bad = copy.deepcopy(example)
    bad["outcome"] = "failed_before_switch"
    expect_invalid("failure before the switch with a changed service", validator.validate, bad)
    bad = copy.deepcopy(example)
    bad["database"]["url"] = "postgresql://codeye@127.0.0.1/codeye"
    expect_invalid("upgrade output carrying a database URL", validator.validate, bad)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, OSError, ValidationError) as exc:
        print("FAIL:", exc, file=sys.stderr)
        raise SystemExit(1)

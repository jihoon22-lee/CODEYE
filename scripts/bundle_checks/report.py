"""Plan, report and analyzer observation checks."""

from __future__ import annotations

import copy
import hashlib
import json
from pathlib import Path
import re

from .common import ROOT, ensure, expect_invalid, json_file, source_location
from .evidence import document_claim_covers, evidence_document_scope, package_reference_scope
from .guide import result_checker
from .phases import phase_results


# The purposes of a further exchange of the whole-run investigation of an
# earlier release (record.InvestigationPurposes).
PURPOSE_CALLS = ("contract_comparisons", "defect_perspectives")


def check_plan(plan: dict) -> None:
    tasks = plan["tasks"]
    ids = [task["id"] for task in tasks]
    ensure(len(ids) == len(set(ids)), "Duplicate task ID")
    graph = {task["id"]: task["depends_on"] for task in tasks}
    active: set[str] = set()
    visited: set[str] = set()
    def visit(node: str) -> None:
        ensure(node in graph, "Unknown dependency: " + node)
        ensure(node not in active, "Task graph contains a cycle")
        if node in visited:
            return
        active.add(node)
        for dependency in graph[node]:
            visit(dependency)
        active.remove(node)
        visited.add(node)
    for task_id in graph:
        visit(task_id)


def check_go_test_failure_contracts(validators: dict, base: dict) -> int:
    sidecar = json_file(ROOT / "examples/go-test-failures.json")
    check_sidecar = validators["go-test-failures.schema.json"].validate
    check_sidecar(sidecar)
    for key in ("test.go.p01", "test.go.m02.p08"):
        check_sidecar(sidecar | {"task_key": key})
    for key in ("test.go.p00", "test.go.p09", "test.go.p01.m01", "test.python.p01"):
        expect_invalid("invalid Go package group " + key, check_sidecar, sidecar | {"task_key": key})
    failure = sidecar["failures"][0]
    for key, value in (("test", "TestAnswer/child"), ("path", "../answer_test.go"), ("line", 0), ("byte_end", 8388609)):
        expect_invalid("invalid Go test sidecar " + key, check_sidecar, sidecar | {"failures": [failure | {key: value}]})

    report = {key: copy.deepcopy(base[key]) for key in (
        "schema_version", "id", "run_id", "revision", "created_at", "builder", "inputs", "attempt",
    )}
    report.update(demo=True, status="partial", quality_verdict="inconclusive", export={"include_code": True},
                  findings=[], tasks=[], executions=[], artifacts=[], limitations=[])
    report["summary"] = {"total_findings": 0, "actionable_findings": 0, "pending_candidates": 0, "refuted_findings": 0, "priorities": []}
    report["coverage"] = {"scope_mode": "full", "inventory_files": 1, "tool_processed_files": 0, "llm_exposed_files": 0,
                          "test_status": "failed", "notes": []}
    report["builder"]["version"] = "18"
    report["inputs"]["profile"] = "with-tests"
    now = report["created_at"]
    report["tasks"].append({"id": "go-test-fixture", "key": "test.go", "status": "failed",
                            "required_for_verdict": True, "reason": "test_dependencies_unavailable"})
    report["executions"].append({
        "id": "test.go/test.run", "task_key": "test.go", "task_execution_id": "go-test-fixture", "name": "test.run",
        "status": "exited", "exit_code": 1, "reason": None, "cleanup": "confirmed", "argv": ["go", "test", "-json", "./..."],
        "cwd": ".", "env_keys": [], "stdout_artifact_id": "go-test-stdout", "stderr_artifact_id": None,
        "stdout_truncated": False, "stderr_truncated": False, "started_at": now, "ended_at": now,
        "go_test_failures": [{"name": failure["test"], "path": failure["path"], "line": failure["line"]}],
    })
    media = "application/vnd.codeye.go-test-failures+json"
    report["artifacts"].append({"id": "go-test-sidecar", "task_key": "test.go", "role": "other", "media_type": media,
                                "sha256": hashlib.sha256((ROOT / "examples/go-test-failures.json").read_bytes()).hexdigest(),
                                "size_bytes": (ROOT / "examples/go-test-failures.json").stat().st_size,
                                "decoder": media + ";schema_version=0.1"})
    check_report_schema = validators["report.schema.json"].validate
    check_report_schema(report)
    grouped = copy.deepcopy(report)
    group = "test.go.m02.p03"
    grouped["tasks"][-1]["key"] = grouped["executions"][-1]["task_key"] = grouped["artifacts"][-1]["task_key"] = group
    grouped["executions"][-1]["id"] = group + "/test.run"
    check_report_schema(grouped)
    for key, value in (("exit_code", 0), ("stdout_truncated", True), ("name", "test.isolation"), ("task_key", "test.python")):
        bad = copy.deepcopy(report)
        bad["executions"][-1][key] = value
        expect_invalid("invalid Go test execution " + key, check_report_schema, bad)
    bad = copy.deepcopy(report)
    bad["builder"]["version"] = "17"
    expect_invalid("Go test failure evidence predates its builder", check_report_schema, bad)
    bad["builder"]["version"] = "18"
    bad["export"]["include_code"] = False
    expect_invalid("code-free Go test failure exposes a name", check_report_schema, bad)
    del bad["executions"][-1]["go_test_failures"][0]["name"]
    check_report_schema(bad)
    bad["export"]["include_code"] = True
    expect_invalid("code-inclusive Go test failure has no name", check_report_schema, bad)
    return 15


def check_document_excerpt_contracts(validators: dict, base: dict) -> int:
    report = without_leads(base)
    report["builder"]["version"] = "18"
    lines = ["Readable document clause. " * 7 for _ in range(10)] + ["The revision is excluded." * 3]
    row = {"id": "ev_" + "a" * 24, "kind": "document", "path": "README.md", "start_line": 1, "end_line": len(lines),
           "blob_sha256": "a" * 64, "excerpt": {"start_line": 1, "end_line": len(lines), "text": "\n".join(lines)}}
    ensure(1800 < len(row["excerpt"]["text"]) <= 2000, "Document excerpt contract fixture does not distinguish budgets")
    report["documents"]["evidence"].append(row)
    check_report_schema = validators["report.schema.json"].validate
    check_report_schema(report)
    report["builder"]["version"] = "17"
    expect_invalid("long document excerpt predates its builder", check_report_schema, report)
    report["builder"]["version"] = "18"
    row["kind"] = "code"
    expect_invalid("code cannot use the document excerpt budget", check_report_schema, report)
    row["kind"] = "document"
    row["excerpt"]["text"] += "x" * 200
    expect_invalid("document excerpt exceeds its own budget", check_report_schema, report)
    return 3


LEADS_DECODER = "application/vnd.codeye.review+json;schema_version=0.9"


def without_leads(base: dict) -> dict:
    """A copy of a report without its review records on schema 0.9 and its
    lead follow-up calls, the two that bind it to builder 26, without its
    repository settings section, which binds it to builder 34, and without
    the grades and area counts, which bind it to builder 36."""
    report = copy.deepcopy(base)
    report.pop("repository_settings", None)
    report.get("summary", {}).pop("areas", None)
    if isinstance(report.get("secrets"), dict):
        report["secrets"].pop("not_scanned_files", None)
        report["secrets"].pop("withheld_detections", None)
    for row in report.get("observations", []) + report.get("findings", []):
        row.pop("reference", None)
        row.pop("raw_confidence", None)
    report["artifacts"] = [a for a in report.get("artifacts", []) if a.get("decoder") != LEADS_DECODER]
    if "review_calls" in report.get("coverage", {}):
        report["coverage"]["review_calls"] = [c for c in report["coverage"]["review_calls"] if c["role"] != "leads"]
    return report


AREAS = ("static_analysis", "structure", "duplication", "secrets", "code_review")
HIDDEN_DISPOSITIONS = {"false_positive", "suppressed", "accepted_risk", "fixed_by_user"}


def area_reference_counts(report: dict) -> tuple[int, dict]:
    """The reference count and its reasons, recounted from the stored grades
    (docs/REPORT.md#기본-목록과-참고): structure measurements and findings
    without a hiding disposition."""
    reasons: dict = {}
    rows = [o for o in report.get("observations", []) if o.get("metric") and not o.get("suppressed")]
    rows += [f for f in report.get("findings", []) if f.get("disposition") not in HIDDEN_DISPOSITIONS]
    for row in rows:
        if row.get("reference"):
            reasons[row["reference"]] = reasons.get(row["reference"], 0) + 1
    return sum(reasons.values()), reasons


# docs/DECISIONS.md A181: from builder 39 an AI review the run did not ask
# for (no model on the agent, or the source not approved for the model) is
# not_requested, decided from the review task rows (report.reviewNotRequested).
AI_REVIEW_OPTIONAL_SINCE = 39
NOT_REQUESTED_SKIPS = {"model_source_not_approved", "dependency_failed", "no_review_scope", "no_documents", "documents_not_selected",
                       "no_environment_gap", "no_tool_observations", "leads_not_offered", "no_leads", "no_leads_resolved",
                       "leads_replaced_by_exploration"}


def review_not_requested(tasks: list, calls: list = ()) -> bool:
    """report.reviewNotRequested: no sent call (a request digest), and the review rows end for want of a
    model or of the source approval, or as their consequence."""
    if any(c.get("request_sha256") for c in calls):
        return False
    cause = False
    for task in tasks:
        if not task["key"].startswith("review.") or task["key"] == "review.scope":
            continue
        reason = task.get("reason")
        if task["status"] == "unsupported" and reason == "model_not_configured":
            cause = True
        elif task["status"] == "skipped_policy" and reason in NOT_REQUESTED_SKIPS:
            cause = cause or reason == "model_source_not_approved"
        else:
            return False
    return cause


def ai_review_status(report: dict):
    return ((report.get("coverage") or {}).get("ai_review") or {}).get("status")


def not_requested_rule(report: dict) -> bool:
    return ai_review_status(report) == "not_requested" and int(report["builder"]["version"]) >= AI_REVIEW_OPTIONAL_SINCE


def check_required_work(report: dict) -> bool:
    """The status rules on the task rows (docs/REPORT.md#상태와-판정): from builder 39 not_requested follows
    the review tasks and their rows are not required work; a completed report has no required task that
    did not succeed and an AI review that was performed or not requested. Returns whether required work
    is missing."""
    not_requested = not_requested_rule(report)
    if int(report["builder"]["version"]) >= AI_REVIEW_OPTIONAL_SINCE and ai_review_status(report) in ("not_requested", "not_performed"):
        calls = report["coverage"].get("review_calls") or []
        ensure(not_requested == review_not_requested(report["tasks"], calls), "AI review not_requested does not follow the review tasks and calls")
    missing_required = any(task["required_for_verdict"] and task["status"] != "succeeded"
                           and not (not_requested and task["key"].startswith("review.")) for task in report["tasks"])
    ensure(not (report["status"] == "completed" and missing_required), "Completed report has incomplete required work")
    ensure(not (report["status"] == "completed" and ai_review_status(report) not in (None, "performed") and not not_requested),
           "Completed report without a performed or not requested AI review")
    return missing_required


def stored_gap_count(report: dict) -> int:
    """The one gap count (docs/REPORT.md#기본-목록과-참고): every gap but those
    that only say an AI review that did not run did not run."""
    ran = report["coverage"].get("ai_review", {}).get("status") in ("performed", "partial")
    return len([g for g in report.get("gaps", []) if ran or not (
        g.get("section") == "code_review" or g.get("code") in ("model_not_performed", "overlap_not_assessed"))])


def check_area_contracts(validators: dict, base: dict) -> int:
    """summary.areas, references and the secrets section's withheld-file
    fields (not_scanned_files, withheld_detections) bind a report to builder
    36; the stored reference count matches its own grades and every graded
    finding, measurement or report in a withheld file is counted once.
    Returns the negative cases run."""
    check_report_schema = validators["report.schema.json"].validate
    areas = base["summary"].get("areas")
    ensure(areas is not None, "the example report has no area counts")
    total, reasons = area_reference_counts(base)
    ensure(areas["reference"] == total and areas.get("reference_by_reason", {}) == reasons,
           "summary.areas reference differs from the stored grades")
    counted = sum(areas[a] for a in AREAS) + areas["reference"]
    graded = len([o for o in base.get("observations", []) if o.get("metric") and not o.get("suppressed")])
    graded += len([f for f in base.get("findings", []) if f.get("disposition") not in HIDDEN_DISPOSITIONS])
    graded += len((base.get("secrets") or {}).get("withheld_detections", []))
    ensure(counted == graded, "summary.areas does not count every graded result once")
    ensure(sum(areas.get("reference_by_area", {}).values()) == areas["reference"], "summary.areas reference_by_area does not add up")
    ensure(areas["gaps"] == stored_gap_count(base), "summary.areas gaps differs from the stored gaps")
    negatives = 0
    for name, edit in (
        ("area counts before builder 36", lambda r: r["summary"].__setitem__("areas", copy.deepcopy(areas))),
        ("a reference before builder 36", lambda r: r["findings"][0].__setitem__("reference", "test_or_example_code")),
        ("not scanned secret files before builder 36", lambda r: r["secrets"].__setitem__("not_scanned_files", [".env"])),
        ("a report in a withheld file before builder 36", lambda r: r["secrets"].__setitem__("withheld_detections", [
            {"task_key": "secrets.gitleaks", "path": ".env", "rule_id": "generic-api-key", "start_line": 1, "end_line": 1}])),
    ):
        bad = without_leads(base)
        bad["builder"]["version"] = "35"
        check_report_schema(bad)
        edit(bad)
        expect_invalid(name, check_report_schema, bad)
        negatives += 1
    bad = copy.deepcopy(base)
    bad["findings"][0]["reference"] = "boring"
    expect_invalid("an unknown reference reason", check_report_schema, bad)
    bad = copy.deepcopy(base)
    bad["summary"]["areas"]["reference_by_reason"] = {"boring": 1}
    expect_invalid("an unknown reason in the area counts", check_report_schema, bad)
    bad = copy.deepcopy(base)
    bad["summary"]["areas"]["reference_by_area"] = {"reference": 1}
    expect_invalid("an unknown area in the reference counts", check_report_schema, bad)
    bad = copy.deepcopy(base)
    del bad["summary"]["areas"]["gaps"]
    expect_invalid("area counts without the gap count", check_report_schema, bad)
    bad = copy.deepcopy(base)
    bad["secrets"]["withheld_detections"] = [{"task_key": "secrets.gitleaks", "path": ".env", "rule_id": "generic-api-key", "start_line": 1, "end_line": 1, "value": "x"}]
    expect_invalid("a value beside a report in a withheld file", check_report_schema, bad)
    return negatives + 5


def check_lead_builder_contract(validators: dict, base: dict) -> int:
    """A review record on schema 0.9, a lead follow-up call or a refined
    finding binds the report to builder 26 (docs/REPORT.md#단서-후속-조사):
    without them a builder 25 report is valid, with any it is not. Returns
    the negative cases run."""
    check_report_schema = validators["report.schema.json"].validate
    plain = without_leads(base)
    plain["builder"]["version"] = "25"
    check_report_schema(plain)
    record = next(a for a in base["artifacts"] if a.get("decoder") == LEADS_DECODER)
    investigate = next(c for c in base["coverage"]["review_calls"] if c["role"] == "investigate")
    call = dict(investigate, role="leads", task_key="review.leads")
    cases = {
        "review record 0.9 in a builder 25 report": dict(plain, artifacts=plain["artifacts"] + [record]),
        "lead follow-up call in a builder 25 report": dict(plain, coverage=dict(plain["coverage"], review_calls=plain["coverage"]["review_calls"] + [call])),
    }
    for name, report in cases.items():
        expect_invalid(name, check_report_schema, report)
        check_report_schema(dict(report, builder=dict(report["builder"], version="26")))
    # A refined finding's lineage (findings[].lead_refinement): only on an
    # investigation finding, with a follow-up task key, in a builder 26 report.
    lineage = {"task_key": "review.leads", "candidate_id": "investigate_1", "lead": "lead_1", "original_title": "원래 후보의 제목"}

    def refined(report: dict, finding_id: str, **change) -> dict:
        out = copy.deepcopy(report)
        next(f for f in out["findings"] if f["id"] == finding_id)["lead_refinement"] = dict(lineage, **change)
        return out

    check_report_schema(refined(base, "review_investigate_1"))
    lineage_cases = {
        "refined finding in a builder 25 report": refined(plain, "review_investigate_1"),
        "refined finding that is no investigation candidate": refined(base, "review_interpret_1"),
        "refined finding of another task": refined(base, "review_investigate_1", task_key="review.investigate"),
        "refined finding without its original title": refined(base, "review_investigate_1", original_title=""),
    }
    for name, report in lineage_cases.items():
        expect_invalid(name, check_report_schema, report)
    return len(cases) + len(lineage_cases)


HYPOTHESIS_NOT_SHIPPED = "hypothesis_not_shipped"
CANDIDATE_NOT_SHIPPED = "candidate_not_shipped"
# First builders that give the two limitation codes a meaning (internal/report/types.go: ShippedFocusSince,
# HypothesisNotShippedSince). In an older revision the same string is model text and counts for nothing.
CANDIDATE_NOT_SHIPPED_SINCE = 24
HYPOTHESIS_NOT_SHIPPED_SINCE = 25
HIDDEN_DISPOSITIONS = ("false_positive", "suppressed", "accepted_risk", "fixed_by_user")
SEVERITY_RANK = {"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}
TRIAGE_FINDING_ID = re.compile(r"^review_t[0-9]{3}_")


def check_merged_finding_contracts(validators: dict, folded: dict) -> int:
    """Findings folded into another one (findings[].merged_findings, builder 32,
    internal/report/testdata/report-folded.json): the report and its folds
    validate; every merged finding carries its own statement and located
    evidence in the report's snapshot, its counterevidence among that evidence,
    and no merged ID is listed as a finding; the code review section counts the
    folded findings. A fold in a builder 31 report, on a finding that is no
    investigation candidate or not verified, without its statement or evidence,
    or with a malformed record is invalid. Returns the negative cases run."""
    check_report_schema = validators["report.schema.json"].validate
    check_report_schema(folded)
    check_report(folded, ROOT / "fixtures/modules/slices/input")
    ids = {f["id"] for f in folded["findings"]}
    carriers = [f for f in folded["findings"] if f.get("merged_findings")]
    ensure(carriers, "The folded fixture folds nothing")
    snapshot = folded["inputs"]["snapshot_id"]
    for f in carriers:
        for m in f["merged_findings"]:
            evidence = {e["id"] for e in m["evidence"]}
            ensure(m["id"] not in ids and all(e["location"]["snapshot_id"] == snapshot for e in m["evidence"]) and set(m["counterevidence_ids"]) <= evidence,
                   "A merged finding is listed, cites evidence outside the snapshot or counterevidence it lacks")
    ensure(folded["code_review"].get("merged_findings", 0) == sum(len(f["merged_findings"]) for f in carriers),
           "The code review section does not count the folded findings")
    carrier = carriers[0]["id"]

    def changed(change) -> dict:
        out = copy.deepcopy(folded)
        change(out, next(f for f in out["findings"] if f["id"] == carrier))
        return out

    cases = {
        "merged findings in a builder 31 report": changed(lambda r, f: r["builder"].update(version="31")),
        "a merged count in a builder 31 report": changed(lambda r, f: (r["builder"].update(version="31"), f.pop("merged_findings"))),
        "merged findings on a refuted finding": changed(lambda r, f: f.update(validation="refuted")),
        "merged findings on a triage finding": changed(lambda r, f: f.update(id="review_t001_triage_1")),
        "merged finding of no investigation task": changed(lambda r, f: f["merged_findings"][0].update(task_key="review.verify.s001")),
        "merged finding without evidence": changed(lambda r, f: f["merged_findings"][0].update(evidence=[])),
        "merged finding without a title": changed(lambda r, f: f["merged_findings"][0].pop("title")),
        "merged evidence without a place": changed(lambda r, f: f["merged_findings"][0]["evidence"][0].pop("location")),
        "empty merged findings": changed(lambda r, f: f.update(merged_findings=[])),
    }
    for name, report in cases.items():
        expect_invalid(name, check_report_schema, report)
    return len(cases)


def check_source_credential_contract(validators: dict, report: dict) -> int:
    """inputs.source_credential (builder 35, docs/GITHUB.md#개인-토큰): a Git
    snapshot's report names the credential kind and host of the fetch and
    nothing else. It validates on a Git source from builder 35; before
    builder 35, on a local source, with an unknown kind, an upper-case host
    or a token or login beside it, it does not. Returns the negative cases
    run."""
    check_report_schema = validators["report.schema.json"].validate

    def with_credential(edit=None, **credential) -> dict:
        out = without_leads(report)
        out["inputs"].update(source_kind="git", commit_sha="c" * 40, source_credential={"kind": "personal", "host": "github.com", **credential})
        out["builder"]["version"] = "35"
        if edit:
            edit(out)
        return out

    for kind in ("personal", "platform", "none", "unknown"):
        check_report_schema(with_credential(kind=kind))
    cases = {
        "a credential in a builder 34 report": with_credential(lambda r: r["builder"].update(version="34")),
        "a credential on a local source": with_credential(lambda r: r["inputs"].update(source_kind="local")),
        "an unknown credential kind": with_credential(kind="administrator"),
        "an upper-case credential host": with_credential(host="GitHub.com"),
        "a credential with its login": with_credential(login="alice"),
        "a credential with its token": with_credential(token="tok"),
    }
    for name, doc in cases.items():
        expect_invalid(name, check_report_schema, doc)
    return len(cases)


def check_change_scope_contracts(validators: dict, report: dict) -> int:
    """The change scope of a pull-request report (builder 33,
    internal/report/testdata/report-pr-change.json, docs/REPORT.md#변경-범위):
    the report validates and binds to the modules fixture; it states a
    computed change, every finding has a relation, and removed-line evidence
    has no snapshot place. A relation or change block before builder 33,
    removed evidence with a location, a computed change without its diff and
    an unavailable one with one are invalid. A withheld reason on the change
    limitations, a folded finding with its own relation and a survivor naming
    the folded finding that gave its relation validate; an unknown folded
    relation and a source without folded findings do not. The merge-base
    secrets scan (A116) validates as counts with its closed reasons; an
    unknown reason or a scan without its counts does not. Returns the
    negative cases run."""
    check_report_schema = validators["report.schema.json"].validate
    check_report_schema(report)
    check_report(report, ROOT / "fixtures/modules/input")
    change = report["pull_request"]["change"]
    ensure(change["state"] == "computed" and change["removed_blocks"] >= 1, "The pull-request example states no computed change")
    ensure(change.get("base_scan", {}).get("clean", 0) >= 1 and "removed_lines_secret_scanned" in change["limitations"],
           "The pull-request example sends removed lines without a clean merge-base scan")
    ensure(all(f.get("change_relation") for f in report["findings"]), "A finding of a pull-request report has no relation")
    removed = [(f, e) for f in report["findings"] for e in f["evidence"] if e["kind"] == "removed"]
    ensure(removed and all("location" not in e and e["removed"]["diff_sha256"] == change["diff_sha256"] for _, e in removed)
           and all(f["change_relation"] == "on_changed_lines" for f, _ in removed), "Removed evidence has a place, another diff or a finding off the changed lines")
    carrier = removed[0][0]["id"]

    def changed(edit) -> dict:
        out = copy.deepcopy(report)
        edit(out, next(f for f in out["findings"] if f["id"] == carrier))
        return out

    cases = {
        "a change relation in a builder 32 report": changed(lambda r, f: r["builder"].update(version="32")),
        "an unknown change relation": changed(lambda r, f: f.update(change_relation="near_change")),
        "removed evidence with a location": changed(lambda r, f: next(e for e in f["evidence"] if e["kind"] == "removed").update(
            location={"snapshot_id": r["inputs"]["snapshot_id"], "path": "gateway.go", "start_line": 11, "end_line": 13})),
        "removed evidence without its lines": changed(lambda r, f: next(e for e in f["evidence"] if e["kind"] == "removed").pop("removed")),
        "removed lines on code evidence": changed(lambda r, f: next(e for e in f["evidence"] if e["kind"] == "code").update(
            removed={"path": "gateway.go", "start_line": 1, "end_line": 1, "diff_sha256": "0" * 64})),
        "a computed change without its diff": changed(lambda r, f: r["pull_request"]["change"].pop("diff_sha256")),
        "an unavailable change with a merge base": changed(lambda r, f: r["pull_request"]["change"].update(state="unavailable", unavailable="base_unavailable")),
        "a relation source without folded findings": changed(lambda r, f: f.update(change_relation_from="review_s001_investigate_1")),
        "a change limitation with two reasons": changed(lambda r, f: r["pull_request"]["change"].update(limitations=["removed_lines_withheld:a:b"])),
    }
    withheld = changed(lambda r, f: r["pull_request"]["change"].update(limitations=sorted(r["pull_request"]["change"]["limitations"] + ["removed_lines_withheld:high_entropy"])))
    check_report_schema(withheld)
    flagged = {"analyzer": "gitleaks", "files": 3, "clean": 1, "flagged": 1, "findings": 2, "not_scanned": 1, "not_scanned_reasons": ["time_budget"],
               "flagged_files": [{"path": "config/client.go", "rules": ["generic-api-key", "sidekiq-secret"]}]}
    check_report_schema(changed(lambda r, f: r["pull_request"]["change"].update(base_scan=flagged,
                                                                               limitations=sorted(r["pull_request"]["change"]["limitations"] + ["removed_lines_withheld:base_secret"]))))
    cases["an unknown base scan reason"] = changed(lambda r, f: r["pull_request"]["change"].update(base_scan={**flagged, "not_scanned_reasons": ["tool_was_tired"]}))
    cases["a base scan without its counts"] = changed(lambda r, f: r["pull_request"]["change"].update(base_scan={"files": 1}))
    cases["a flagged file without a rule"] = changed(lambda r, f: r["pull_request"]["change"].update(base_scan={**flagged, "flagged_files": [{"path": "a.go", "rules": []}]}))
    cases["a flagged file with a value field"] = changed(lambda r, f: r["pull_request"]["change"].update(base_scan={**flagged, "flagged_files": [{"path": "a.go", "rules": ["r"], "secret": "x"}]}))
    merged = {"id": "review_s001_investigate_1", "task_key": "review.investigate.s001", "title": "t", "condition": "c", "impact": "i", "severity": "medium",
              "evidence": [{"id": "e1", "kind": "code", "location": {"snapshot_id": report["inputs"]["snapshot_id"], "path": "gateway.go", "start_line": 10, "end_line": 11},
                            "blob_sha256": "a" * 64}], "counterevidence_ids": [], "change_relation": "on_changed_lines"}
    folded = changed(lambda r, f: f.update(merged_findings=[merged], change_relation_from=merged["id"], validation="supported"))
    check_report_schema(folded)
    cases["an unknown folded relation"] = changed(lambda r, f: f.update(merged_findings=[{**merged, "change_relation": "near_change"}], validation="supported"))
    for name, doc in cases.items():
        expect_invalid(name, check_report_schema, doc)
    return len(cases)


def marker_in_effect(version: object, since: int) -> bool:
    """Mirror of Report.withoutLaterMarkers: a builder before `since` drops the code from the findings.
    A version that is not an integer is left untouched there, so its markers count."""
    text = str(version if version is not None else "")
    if not re.fullmatch(r"[+-]?[0-9]+", text):
        return True
    return re.fullmatch(r"0|[1-9][0-9]*", text) is not None and int(text) >= since


def summary_counts(report: dict) -> tuple[int, int, int, list[tuple[tuple[int, int], str]]]:
    """The summary counts internal/report ComputeSummary stores: action items, pending candidates, refuted
    findings and the ranked candidates as ((class, severity), ID); the first five are the priorities.

    A hypothesis about diagnostics outside shipped code (hypothesis_not_shipped, builder 25) is neither an
    action item nor a pending candidate whatever its verification said. A candidate not sent to verification
    (unreviewed with candidate_not_shipped, builder 24) is not pending either. Both are listed, not counted.
    Of a stages run (builder 43) an improvement is none of the three unless the recheck found it wrong, a problem
    the recheck did not confirm is pending but never one to check first, a confirmed one that is rare or does not
    happen now is an action item but not one to check first either (builder 44), and a tool result the static
    analysis stage settled is not pending."""
    version = (report.get("builder") or {}).get("version")
    hypothesis_marks = marker_in_effect(version, HYPOTHESIS_NOT_SHIPPED_SINCE)
    candidate_marks = marker_in_effect(version, CANDIDATE_NOT_SHIPPED_SINCE)
    actionable = pending = refuted = 0
    candidates = []
    settled = {o["id"] for o in report.get("observations", []) if "judgement" in o and not o["task_key"].startswith("gitleaks") and
               (o["judgement"]["verdict"] == "skip" or "finding_id" in o["judgement"])}
    for f in report["findings"]:
        problem = f.get("problem")
        if problem and problem["result_item"] == "improvement" and f["validation"] != "refuted":
            continue
        limits = f.get("limitations", [])
        hypothesis = hypothesis_marks and HYPOTHESIS_NOT_SHIPPED in limits
        hidden = f["disposition"] in HIDDEN_DISPOSITIONS
        if f["validation"] in ("supported", "reproduced"):
            if hypothesis:
                continue
            if not hidden:
                actionable += 1
                if not (problem and result_checker().seldom(problem_standing(f))):
                    candidates.append((1, f))
        elif f["validation"] in ("unreviewed", "inconclusive"):
            if hypothesis or (f["validation"] == "unreviewed" and candidate_marks and CANDIDATE_NOT_SHIPPED in limits):
                continue
            if f.get("observation_ids") and set(f["observation_ids"]) <= settled:
                continue
            pending += 1
            if problem:
                continue
            # A reference result (builder 36) is no candidate to check first (ComputeSummary).
            if not hidden and not f.get("reference"):
                candidates.append((2 if TRIAGE_FINDING_ID.match(f["id"]) else 3, f))
        elif f["validation"] == "refuted":
            refuted += 1
    # Class, then severity; the builder breaks the remaining ties with a key the report does not carry.
    ranked = sorted(((c, SEVERITY_RANK.get(f["severity"], 0)), f["id"]) for c, f in candidates)
    return actionable, pending, refuted, ranked


def check_summary_counts(report: dict) -> None:
    summary, ids = report["summary"], [finding["id"] for finding in report["findings"]]
    ensure(len(ids) == len(set(ids)), "Duplicate finding ID")
    ensure(summary["total_findings"] == len(ids), "Finding total mismatch")
    actionable, pending, refuted, ranked = summary_counts(report)
    ensure(summary["actionable_findings"] == actionable, "Actionable count mismatch")
    ensure(summary["pending_candidates"] == pending, "Candidate count mismatch")
    ensure(summary["refuted_findings"] == refuted, "Refuted count mismatch")
    ensure(set(summary["priorities"]).issubset(ids), "Unknown summary priority")
    keys = dict((i, key) for key, i in ranked)
    if report.get("analysis") and int(report["builder"]["version"]) >= 45:
        by_id = {f["id"]: f for f in report["findings"]}
        choices = [p["finding_id"] for p in report["analysis"]["priorities"]]
        ensure(len(choices) == len(set(choices)) <= 7, "Repeated or too many analysis priorities")
        actions = [i for i in choices if i in keys and by_id[i]["validation"] in ("supported", "reproduced")
                   and not by_id[i].get("reference") and by_id[i]["severity"] != "info"][:5]
        opening = report["overview"]["opening"]
        ensure(actions == summary["priorities"] == [i for i in opening["actions"] if by_id.get(i, {}).get("problem")],
               "The opening and summary must follow the analysis priorities")
        return
    ensure(len(summary["priorities"]) == min(5, len(ranked)) and set(summary["priorities"]) <= set(keys) and
           sorted(keys[i] for i in summary["priorities"]) == [key for key, _ in ranked[:5]],
           "Summary priorities are not the best-ranked candidates")


def check_report(report: dict, source_root: Path = ROOT) -> None:
    findings = report["findings"]
    model_findings = set((report.get("code_review") or {}).get("finding_ids", []))
    check_summary_counts(report)
    summary = report["summary"]
    task_ids = [task["id"] for task in report["tasks"]]
    ensure(len(task_ids) == len(set(task_ids)), "Duplicate report task")
    missing_required = check_required_work(report)
    ensure(not (report["quality_verdict"] == "no_actionable_findings" and (missing_required or summary["actionable_findings"])), "Unsupported clean verdict")
    if "observations" in report:
        observations = report["observations"]
        ensure(summary["raw_observations"] == len(observations), "Raw observation count mismatch")
        ensure(summary["unresolved_observations"] == sum(o["evidence_state"] != "verified_against_source_manifest" for o in observations), "Unresolved observation count mismatch")
        rows = {a["id"]: a for a in report["artifacts"]}
        for obs in observations:
            raw = obs["raw_ref"]
            ensure(raw["artifact_id"] in rows, "Unbound raw reference")
            row = rows[raw["artifact_id"]]
            # Analyzer documents may cite either recorded stream (cppcheck writes its XML to stderr).
            ensure(row["role"] in ("stdout", "stderr") and row["sha256"] == raw["sha256"] and row["task_key"] == obs["task_key"], "Incorrect raw stream")
            ensure(0 <= raw["byte_start"] <= raw["byte_end"] <= row["size_bytes"], "Raw byte range invalid")
            ensure((obs["raw_message"] is not None) == report["export"]["include_code"], "Export leaked or omitted diagnostic text")
            # The class of a path that is not shipped code (builder 23, record.PathClass): only for a located observation.
            ensure("path_class" not in obs or (int(report["builder"]["version"]) >= 23 and obs["location"] is not None),
                   "Path class before builder 23 or without a location")
            related_end = raw["byte_start"]
            for note in obs.get("related_locations", []):
                ensure(obs["tool"] in ("cpp.cppcheck", "cpp.clang_tidy", "cpp.gcc_analyzer", "any.opengrep") and "metric" not in obs,
                       "Related note is not from an analyzer that keeps related locations")
                ensure(report["export"]["include_code"] or not ("raw_message" in note or "excerpt" in note),
                       "Code-free export has related tool text")
                if ref := note.get("raw_ref"):
                    ensure(ref["artifact_id"] == raw["artifact_id"] and ref["sha256"] == raw["sha256"] and
                           ref["stream_index"] == raw["stream_index"] and
                           related_end <= ref["byte_start"] < ref["byte_end"] <= raw["byte_end"],
                           "Related note is outside its diagnostic raw range")
                    related_end = ref["byte_end"]
                if loc := note.get("location"):
                    path = source_location(loc, source_root)
                    ensure(hashlib.sha256(path.read_bytes()).hexdigest() == loc["blob_sha256"],
                           "Related note snapshot hash mismatch")
                    check_excerpt(note, path, loc, report["export"]["include_code"], False)
            metric = obs.get("metric", {})
            counterpart = metric.get("counterpart")
            if counterpart is not None:
                ensure(metric["name"] == "duplicated_lines", "Counterpart supplied for a non-duplication metric")
                ensure(counterpart["snapshot_id"] == report["inputs"]["snapshot_id"], "Metric counterpart snapshot mismatch")
                ensure(counterpart["start_col"] == counterpart["end_col"] == 0 and counterpart["column_unit"] == "byte",
                       "Metric counterpart must carry a line range")
                path = source_location(counterpart, source_root)
                ensure(hashlib.sha256(path.read_bytes()).hexdigest() == counterpart["blob_sha256"], "Metric counterpart hash mismatch")
            for key, loc in (("excerpt", obs.get("location")), ("counterpart_excerpt", counterpart)):
                if key not in metric:
                    continue
                ensure(loc is not None and obs["evidence_state"] == "verified_against_source_manifest", "Unbound metric excerpt")
                path = source_location(loc, source_root)
                ensure(hashlib.sha256(path.read_bytes()).hexdigest() == loc["blob_sha256"], "Metric excerpt hash mismatch")
                check_excerpt({"excerpt": metric[key]}, path, loc, report["export"]["include_code"], False)
        # A diagnostic the tool reported as suppressed in source never becomes a finding.
        suppressed = {o["id"] for o in observations if o.get("suppressed")}
        ensure(not any(suppressed & set(f.get("observation_ids", [])) for f in findings), "Finding built from a suppressed observation")
        if report["coverage"]["ai_review"]["status"] != "performed" and not not_requested_rule(report):
            ensure(report["status"] != "completed" and report["quality_verdict"] != "no_actionable_findings", "Incomplete AI review marked clean")
    for graph in report.get("metrics", {}).get("go_package_dependencies", []):
        ensure(graph["snapshot_manifest_digest"] == report["inputs"]["manifest_sha256"],
               "Go package graph snapshot mismatch")
        nodes = {package["import_path"]: package["directory"] for package in graph["packages"]}
        ensure(graph["scope"] != "selected_packages" or graph["status"] != "complete",
               "Selected package graph claims complete coverage")
        for edge in graph["edges"]:
            point = edge["witness"]
            ensure(edge["from"] in nodes and edge["to"] in nodes, "Unbound graph package")
            loc = {"path": point["path"], "start_line": point["line"], "end_line": point["line"]}
            path = source_location(loc, source_root)
            ensure(hashlib.sha256(path.read_bytes()).hexdigest() == point["blob_sha256"], "Go import witness hash mismatch")
    for row in report["coverage"].get("tools", []):
        context = row.get("rule_context")
        if context is None:
            continue
        recorded, include = "config_paths" in context or "config_digest" in context, report.get("export", {}).get("include_code")
        ensure(context["config"] == "recorded" or not recorded, "Rule context records configuration it did not read")
        ensure(include is not False or not recorded, "Code-free export carries rule-context configuration")
        # Same rule as internal/report/validate.go: a recorded context needs a digest; the paths list is
        # omitted when the tool read no file (gitleaks with only the built-in configuration).
        ensure(not (include and context["config"] == "recorded")
               or bool(re.fullmatch(r"[0-9a-f]{64}", str(context.get("config_digest", "")))),
               "Recorded rule context without digest")
    include_code = report.get("export", {}).get("include_code")
    for finding in findings:
        evidence = finding["evidence"]
        evidence_ids = {item["id"] for item in evidence}
        ensure(len(evidence_ids) == len(evidence), "Duplicate evidence ID")
        for claim in finding["claims"]:
            ensure(set(claim["evidence_ids"]).issubset(evidence_ids), "Unknown claim evidence")
        for condition in finding["conditions"]:
            ensure(set(condition["evidence_ids"]).issubset(evidence_ids), "Unknown condition evidence")
            if condition["status"] == "verified":
                ensure(bool(condition["evidence_ids"]), "Verified condition needs evidence")
        ensure(set(finding["counterevidence_ids"]).issubset(evidence_ids), "Unknown counterevidence")
        for location in finding["locations"]:
            ensure(location["snapshot_id"] == report["inputs"]["snapshot_id"], "Snapshot mismatch")
            source_location(location, source_root)
        for item in evidence:
            if item["kind"] in ("code", "document"):
                ensure(item["location"]["snapshot_id"] == report["inputs"]["snapshot_id"], "Evidence snapshot mismatch")
                path = source_location(item["location"], source_root)
                digest = hashlib.sha256(path.read_bytes()).hexdigest()
                ensure(digest == item["blob_sha256"], "Evidence hash mismatch: " + str(path))
                check_excerpt(item, path, item["location"], include_code, finding["id"] in model_findings,
                              int(report.get("builder", {}).get("version", "0")) >= 18)
            check_excerpt_omitted(item, include_code, int(report.get("builder", {}).get("version", "0")))
            if item.get("excerpt_omitted") and finding["id"] in model_findings:
                ensure("review_evidence_excerpt_missing" in report["limitations"],
                       "Model finding without cited text lacks review_evidence_excerpt_missing")
    check_sections(report, source_root)
    check_opening(report)


OPENING_SINCE = 29
OPENING_COVERAGE = {"required_tools_not_succeeded", "analysis_gaps", "review_scope_not_sent", "review_primary_not_sent",
                    "model_review_not_performed", "model_not_requested", "model_not_performed", "model_partial",
                    "repository_settings_excluded_files", "repository_settings_suppressed_observations", "repository_settings_unavailable"}
OPENING_NOTICES = {"secrets_detected", "environment_mismatch", "document_conflicts"}


def check_opening(report: dict) -> None:
    """Builder 29 stores the overview's opening (docs/REPORT.md#조치-항목-우선-배치): IDs of findings that exist,
    each listed once; comparison indexes in range; notices and further attention taken from the overview; the
    lead says actions exactly when there are cards. Earlier builders store none. Like the Go validator this checks
    structure only: a stored revision is never compared with what today's builder would decide (A100)."""
    overview = report.get("overview")
    builder = int(report.get("builder", {}).get("version", "0"))
    if overview is None:
        return
    opening = overview.get("opening")
    if builder < OPENING_SINCE:
        ensure(opening is None, "Opening in a revision of builder %d" % builder)
        return
    ensure(opening is not None, "Builder %d report without an opening" % builder)
    findings = {f["id"]: f for f in report["findings"]}
    listed = opening["actions"] + opening["candidates"] + opening["secondary"] + opening["remaining_priorities"]
    ensure(all(i in findings for i in listed) and len(set(listed)) == len(listed), "Opening lists an unknown finding or one twice")
    ensure((opening["lead"] == "actions") == bool(opening["actions"]), "Opening lead does not match its cards")
    confirmed = lambda f: f["validation"] in ("supported", "reproduced")
    if builder >= 36:
        # From builder 36 the items to check first are default-list results of every area: tool
        # findings, and the AI items the review confirmed (docs/REPORT.md#기본-목록과-참고).
        ai = set((report.get("code_review") or {}).get("finding_ids", []))
        ensure(all(not findings[i].get("reference") and findings[i].get("disposition") not in HIDDEN_DISPOSITIONS
                   and (i not in ai or confirmed(findings[i])) for i in opening["actions"]), "Opening item is not on the default list")
    else:
        ensure(all(confirmed(findings[i]) for i in opening["actions"]), "Opening card is not supported or reproduced")
    ensure(all(findings[i]["validation"] in ("inconclusive", "unreviewed") for i in opening["candidates"]), "Opening candidate is already decided")
    comparisons = report.get("documents", {}).get("comparisons", [])
    ensure(len(set(opening["mismatches"])) == len(opening["mismatches"]) and all(0 <= i < len(comparisons) and comparisons[i]["status"] in ("mismatch", "partial")
           for i in opening["mismatches"]), "Opening mismatch is out of range or matched")
    ensure(all(a in overview["attention"] and a["code"] in OPENING_NOTICES for a in opening["notices"]), "Opening notice is not an overview notice")
    ensure(all(a in overview["attention"] for a in opening["remaining_attention"]), "Opening attention is not the overview's")
    ensure(all(n["code"] in OPENING_COVERAGE for n in opening["coverage"]), "Opening coverage code is unknown")
    for note in opening["notes"]:
        ensure(("reason" in note) == (note["code"] == "review_reason") and ("scope" in note) == (note["code"] == "review_scope"),
               "Opening note carries the wrong argument: " + note["code"])


def check_opening_contracts(validators: dict, base: dict) -> int:
    """The schema and builder halves of overview.opening. Returns the number of negative cases."""
    check_report_schema = validators["report.schema.json"].validate
    report = copy.deepcopy(base)
    opening = report["overview"]["opening"]
    check_report_schema(report)
    check_opening(report)
    cases = 0
    for name, edit in (
        ("unknown lead", lambda o: o.update(lead="nothing_to_do")),
        ("unknown note", lambda o: o["notes"].append({"code": "all_clear"})),
        ("note with a sentence", lambda o: o["notes"].append({"code": "not_assessed", "text": "확인했습니다."})),
        ("negative comparison index", lambda o: o["mismatches"].append(-1)),
    ):
        bad = copy.deepcopy(report)
        edit(bad["overview"]["opening"])
        expect_invalid(name, check_report_schema, bad)
        cases += 1
    for name, edit in (
        ("card of an unknown finding", lambda r: r["overview"]["opening"]["actions"].append("no_such_finding")),
        ("finding listed twice", lambda r: r["overview"]["opening"]["candidates"].extend(r["overview"]["opening"]["actions"])),
        ("lead without cards", lambda r: r["overview"]["opening"].update(actions=[])),
        ("opening in a builder 28 revision", lambda r: r["builder"].update(version="28")),
        ("builder 29 revision without an opening", lambda r: r["overview"].pop("opening")),
    ):
        bad = copy.deepcopy(report)
        edit(bad)
        expect_invalid(name, check_opening, bad)
        cases += 1
    ensure(opening["lead"] == "actions", "The example opening changed; revisit the negative cases")
    return cases


EXCERPT_OMITTED = {"excerpt_not_stored", "excerpt_secret_withheld", "excerpt_report_budget"}
# Reasons builder 31 added (decision A106): the credential screen and the excerpt bundle's caps.
EXCERPT_OMITTED_SCREEN = {"excerpt_credential_screen", "excerpt_bundle_limit"}


def check_excerpt_omitted_contracts(validators: dict, base: dict) -> int:
    """The schema half of excerpt_omitted: a known reason, only beside a missing excerpt of a located code or
    document evidence. Returns the number of negative cases."""
    check_report_schema = validators["report.schema.json"].validate
    report = copy.deepcopy(base)
    finding = next(f for f in report["findings"] if any(e.get("excerpt_omitted") for e in f["evidence"]))
    row = next(e for e in finding["evidence"] if e.get("excerpt_omitted"))
    check_report_schema(report)
    row["excerpt_omitted"] = "lost"
    expect_invalid("unknown excerpt_omitted reason", check_report_schema, report)
    row["excerpt_omitted"] = "excerpt_not_stored"
    row["excerpt"] = {"start_line": row["location"]["start_line"], "end_line": row["location"]["start_line"], "text": "x"}
    expect_invalid("excerpt_omitted beside an excerpt", check_report_schema, report)
    del row["excerpt"]
    stored = row.pop("location")
    expect_invalid("excerpt_omitted without a location", check_report_schema, report)
    row["location"] = stored
    del row["excerpt_omitted"]
    expect_invalid("builder 28 cited range without text or reason",
                   lambda r: check_excerpt_omitted(row, r["export"]["include_code"], int(r["builder"]["version"])), report)
    for reason in sorted(EXCERPT_OMITTED_SCREEN):
        row["excerpt_omitted"] = reason
        check_report_schema(report)
        check_excerpt_omitted(row, True, 31)
        expect_invalid("builder 30 " + reason, lambda r: check_excerpt_omitted(row, True, 30), report)
    return 6


def check_excerpt_omitted(evidence: dict, include_code: bool | None, builder: int) -> None:
    """Builder 28 states why a located code or document evidence of a report with code has no excerpt
    (docs/REPORT.md#근거-발췌와-문서-대조); nothing else carries a reason."""
    missing = (include_code is True and evidence.get("location") is not None
               and evidence["kind"] in ("code", "document") and evidence.get("excerpt") is None)
    reason = evidence.get("excerpt_omitted")
    if reason is None:
        ensure(not (missing and builder >= 28), "Cited range without text states no reason: " + evidence["id"])
        return
    ensure(missing and (reason in EXCERPT_OMITTED or builder >= 31 and reason in EXCERPT_OMITTED_SCREEN),
           "Invalid excerpt_omitted: " + evidence["id"])


def check_held_back_summary_contract() -> int:
    """Findings that are listed but not counted (docs/REPORT.md, decisions A63 and A65): a hypothesis held back
    as hypothesis_not_shipped and a candidate set aside as candidate_not_shipped are neither action items nor
    pending candidates nor priorities, and only for the builders that give the codes a meaning. Returns the
    negative cases run."""
    def row(fid, validation, severity="medium", limits=()):
        return {"id": fid, "validation": validation, "severity": severity, "disposition": "open", "limitations": list(limits),
                "evidence": [], "claims": [], "conditions": [], "counterevidence_ids": [], "locations": []}

    def build(version, findings, actionable, pending, priorities):
        return {"status": "partial", "quality_verdict": "inconclusive", "builder": {"version": version}, "findings": findings,
                "tasks": [], "limitations": [], "coverage": {},
                "summary": {"total_findings": len(findings), "actionable_findings": actionable, "pending_candidates": pending,
                            "refuted_findings": 1, "priorities": priorities}}

    findings = [
        row("review_investigate_1", "supported", "high"),
        row("review_interpret_1", "supported", "high", [HYPOTHESIS_NOT_SHIPPED]),
        row("review_interpret_2", "inconclusive", "high", [HYPOTHESIS_NOT_SHIPPED]),
        row("review_investigate_2", "unreviewed", "high", [CANDIDATE_NOT_SHIPPED]),
        row("review_investigate_3", "inconclusive", "medium"),
        row("review_investigate_4", "refuted", "high", [HYPOTHESIS_NOT_SHIPPED]),
    ]
    check = lambda report: check_report(report, ROOT)
    # Builder 25: the held-back supported hypothesis, the held-back inconclusive one and the set-aside
    # candidate are listed, not counted; a refuted finding is still counted as refuted.
    check(build("25", findings, 1, 1, ["review_investigate_1", "review_investigate_3"]))
    # Builder 24 has only the candidate marker: the hypothesis strings are model text there and count.
    check(build("24", findings, 2, 2, ["review_investigate_1", "review_interpret_1", "review_interpret_2", "review_investigate_3"]))
    # Builder 23 has neither: every inconclusive and unreviewed finding is pending.
    check(build("23", findings, 2, 3, ["review_investigate_1", "review_interpret_1", "review_interpret_2", "review_investigate_2", "review_investigate_3"]))
    # The candidate marker holds only for an unreviewed finding; on an inconclusive one it is model text.
    marked = [row("review_investigate_1", "inconclusive", "low", [CANDIDATE_NOT_SHIPPED])]
    check(build("25", marked, 0, 1, ["review_investigate_1"]) | {"findings": marked, "summary": {
        "total_findings": 1, "actionable_findings": 0, "pending_candidates": 1, "refuted_findings": 0, "priorities": ["review_investigate_1"]}})

    negatives = {
        "pending count includes the held-back findings": build("25", findings, 1, 4, ["review_investigate_1", "review_investigate_3"]),
        "pending count includes only the held-back hypothesis": build("25", findings, 1, 2, ["review_investigate_1", "review_investigate_3"]),
        "actionable count includes the held-back supported hypothesis": build("25", findings, 2, 1, ["review_investigate_1", "review_investigate_3"]),
        "priority names a held-back hypothesis": build("25", findings, 1, 1, ["review_investigate_1", "review_interpret_1"]),
        "priority names a set-aside candidate": build("25", findings, 1, 1, ["review_investigate_2", "review_investigate_3"]),
        "priorities leave out a candidate": build("25", findings, 1, 1, ["review_investigate_1"]),
        "builder 24 counts only what its markers hold back": build("24", findings, 1, 1, ["review_investigate_1", "review_investigate_3"]),
        "builder 23 reads the candidate marker as model text": build("23", findings, 2, 2, ["review_investigate_1", "review_interpret_1", "review_interpret_2", "review_investigate_3"]),
    }
    for name, report in negatives.items():
        expect_invalid(name, check, report)
    return len(negatives)


SECTION_BLOCKS = ("overview", "environment", "documents", "static_analysis", "metrics", "secrets", "code_review")
# Code-free model statements carry this label instead of the model's text (internal/report/govet.go).
TEXT_OMITTED = "원문 생략(코드 미포함 내보내기)."


def check_sections(report: dict, source_root: Path = ROOT) -> None:
    """Cross-field rules of the analysis sections (docs/REPORT.md#분석-종류별-절; validate.go)."""
    present = [key for key in SECTION_BLOCKS + ("gaps",) if key in report]
    if not present:
        return
    ensure(all(key in report for key in SECTION_BLOCKS), "Report with only some analysis sections")
    observations = {o["id"]: o for o in report.get("observations", [])}
    findings = {f["id"]: f for f in report["findings"]}
    # Every observation is in exactly one of static analysis, metrics and secrets.
    placed: list[str] = []
    static_findings: list[str] = []
    for language in report["static_analysis"]["languages"]:
        for tool in language["tools"]:
            placed += tool["observation_ids"]
            static_findings += tool["finding_ids"]
            ensure(all(observations.get(i, {}).get("task_key") == tool["task_key"] and "metric" not in observations[i] for i in tool["observation_ids"]),
                   "Static analysis row lists an observation of another task or a metric")
            ensure(sum(rule["count"] for rule in tool["rules"]) == len(tool["observation_ids"]), "Static analysis rule counts differ from the row")
            ensure(not (tool["task_status"] != "succeeded" and tool["exit_class"] in ("success_without_findings", "success_with_findings")),
                   "Static analysis row reads as success for a task that did not succeed")
    for group in report["metrics"]["metrics"]:
        placed += group["observation_ids"]
        values = [observations[i]["metric"] for i in group["observation_ids"] if "metric" in observations.get(i, {})]
        ensure(len(values) == len(group["observation_ids"]) and values, "Metric group lists a non-metric observation")
        ensure(group["max_value"] == max(m["value"] for m in values) and group["thresholds"] == sorted({m["threshold"] for m in values}),
               "Metric group does not follow its observations")
    for detection in report["secrets"]["detections"]:
        placed.append(detection["observation_id"])
        if detection.get("finding_id") is not None:
            ensure(detection["finding_id"] in static_findings, "Secret detection names a finding outside static analysis")
    ensure(sorted(placed) == sorted(observations), "Observations not partitioned between static analysis, metrics and secrets")
    ensure(len([i for i in report["metrics"]["metrics"] for i in i["observation_ids"]]) == report["summary"].get("metric_observations", 0),
           "Metrics section count differs from the summary")
    # Every finding is in exactly one of static analysis and code review.
    review = report["code_review"]["finding_ids"]
    ensure(sorted(static_findings + review) == sorted(findings), "Findings not partitioned between static analysis and code review")
    overview = {s["key"]: s for s in report["overview"]["sections"]}
    ensure(overview["static_analysis"]["counts"].get("findings", 0) + overview["code_review"]["counts"].get("findings", 0) == report["summary"]["total_findings"],
           "Section finding counts do not add up to the summary")
    ensure(overview["gaps"]["counts"]["gaps"] == len(report.get("gaps", [])), "Gap count differs from the gaps")
    ensure(all(a["section"] in overview for a in report["overview"]["attention"]), "Attention item points at an unknown section")
    # Model statements: none without a performed role; code-free exports carry only the label.
    free = not report["export"]["include_code"]
    def statements(block: dict, lists: dict) -> list[str]:
        out = [entry[field] for name, fields in lists.items() for entry in block.get(name, []) for field in fields]
        ensure(block["model"]["state"] == "performed" or not out, "Model statements without a performed role")
        return out
    texts = statements(report["environment"], {"notes": ("affected_checks", "still_checkable", "needed_observation")})
    texts += statements(report["documents"], {"contracts": ("statement",), "conflicts": ("summary", "impact"),
                                              "questions": ("question",), "instruction_notes": ("note",),
                                              "quality": ("statement",), "comparisons": ("statement", "reason")})
    texts += [row["additional_observation"]["reason"] for row in report["documents"].get("comparisons", [])
              if "additional_observation" in row]
    texts += [entry[field] for entry in report["code_review"].get("strengths", []) for field in ("title", "benefit")]
    texts += [limit["statement"] for limit in report["code_review"]["interpretation_limits"]]
    check_ledger(report)
    check_dependencies(report)
    ensure(not free or all(text == TEXT_OMITTED for text in texts), "Code-free export carries model text")
    # Section evidence resolves in the snapshot named by the report.
    for block in ("environment", "documents", "code_review"):
        evidence_rows = report[block].get("evidence", [])
        catalog = {e["id"]: e for e in evidence_rows}
        ensure(len(catalog) == len(evidence_rows), "Duplicate section evidence")
        for evidence in catalog.values():
            location = {"path": evidence["path"], "start_line": evidence["start_line"], "end_line": evidence["end_line"],
                        "snapshot_id": report["inputs"]["snapshot_id"]}
            path = source_location(location, source_root)
            ensure(hashlib.sha256(path.read_bytes()).hexdigest() == evidence["blob_sha256"], "Section evidence hash mismatch: " + str(path))
            evidence_document_scope(evidence, source_root)
            package_reference_scope(evidence, source_root, redacted=free)
            check_excerpt(evidence, path, location, not free, True, int(report["builder"]["version"]) >= 18)
        cited = [i for entries in report[block].values() if isinstance(entries, list)
                 for entry in entries if isinstance(entry, dict)
                 for key in ("evidence_ids", "first_evidence_ids", "second_evidence_ids", "document_evidence_ids", "code_evidence_ids") for i in entry.get(key, [])]
        ensure(set(cited) <= set(catalog), "Section statement cites evidence the section does not carry")
        if block == "documents":
            check_document_comparisons(report, catalog)


def scope_under(path: str, directory: str) -> bool:
    return directory == "." or path == directory or path.startswith(directory + "/")


def check_document_comparisons(report: dict, catalog: dict) -> None:
    """Check published comparisons against their contracts and snapshot evidence."""
    documents = report["documents"]
    comparisons = documents.get("comparisons", [])
    followed = [row for row in comparisons if "followup" in row or "additional_observation" in row]
    if followed:
        row = followed[0]
        updated = row.get("followup") is True and row["status"] != "unknown" and "additional_observation" not in row
        observed = row["status"] == "unknown" and "followup" not in row and "additional_observation" in row
        ensure(len(followed) == 1 and (updated or observed)
               and int(report["builder"]["version"]) >= 12
               and any(t["key"] == "review.contract" and t["status"] == "succeeded" and not t["required_for_verdict"]
                       for t in report["tasks"])
               and any(t["key"] == "review.contract" and t["result"] == "accepted" and t["task_status"] == "succeeded"
                       for t in report["coverage"]["ai_review"].get("optional_tasks", []))
               and any(t["key"] == "review.contract" and t["result"] == "accepted" and t["task_status"] == "succeeded"
                       for t in report["code_review"]["roles"])
               and any(c.get("task_key") == "review.contract" and c["role"] == "contract" and c["outcome"] == "accepted" and c["request_sha256"]
                       for c in report["coverage"].get("review_calls", [])), "Document comparison followup is invalid")
    contracts = documents["contracts"]
    free = not report["export"]["include_code"]
    ensure(not comparisons or len(comparisons) == len(contracts), "Document comparison count differs from contracts")
    for group, field in (("contracts", "statement"), ("questions", "question")):
        for claim in documents[group]:
            docs = [catalog[id] for id in claim["evidence_ids"]]
            ensure(all(item["kind"] == "document" for item in docs) and
                   document_claim_covers(docs, claim["applies_to"], claim[field], free),
                   "Document claim cites evidence outside its scope or of the wrong kind")
    for comparison, contract in zip(comparisons, contracts):
        scope = comparison["applies_to"]
        doc_ids = comparison["document_evidence_ids"]
        ensure(comparison["statement"] == contract["statement"] and doc_ids == contract["evidence_ids"]
               and scope_under(scope, contract["applies_to"]), "Document comparison differs from its contract")
        docs = [catalog[evidence_id] for evidence_id in doc_ids]
        code = [catalog[evidence_id] for evidence_id in comparison["code_evidence_ids"]]
        ensure(all(item["kind"] in ("code", "test") and scope_under(item["path"], scope) for item in code),
               "Document comparison cites implementation outside its scope or evidence of the wrong kind")

        def implementation(item: dict) -> bool:
            return item["kind"] == "code" and not any(
                doc.get("directive_path") and doc["path"] == item["path"] and item["start_line"] <= doc["end_line"]
                and doc["start_line"] <= item["end_line"] for doc in docs)

        ensure(comparison["status"] == "unknown" or any(implementation(item) for item in code),
               "Document comparison verdict lacks implementation evidence")
        if extra := comparison.get("additional_observation"):
            refs = extra["code_evidence_ids"]
            ensure(1 <= len(refs) <= 4 and len(set(refs)) == len(refs) and set(refs) <= set(catalog),
                   "Additional document observation has invalid evidence references")
            observations = [catalog[evidence_id] for evidence_id in refs]
            ensure(all(item["kind"] in ("code", "test") and scope_under(item["path"], scope)
                       and 0 <= item["end_line"] - item["start_line"] < 80 and item["start_line"] >= 1
                       for item in observations), "Additional document observation cites invalid scoped evidence")

            def fresh_implementation(item: dict) -> bool:
                if not implementation(item) or item["path"].lower().endswith((".d.ts", ".d.mts", ".d.cts", ".pyi")):
                    return False
                return any(not any(old["path"] == item["path"] and old["blob_sha256"] == item["blob_sha256"]
                                   and old["start_line"] <= line <= old["end_line"] for old in code)
                           for line in range(item["start_line"], item["end_line"] + 1))

            ensure(any(fresh_implementation(item) for item in observations),
                   "Additional document observation lacks fresh scoped implementation evidence")


def check_excerpt(evidence: dict, path: Path, citation: dict, include_code: bool | None, model: bool,
                  allow_long_document: bool = False) -> None:
    excerpt = evidence.get("excerpt")
    if excerpt is None:
        return
    ensure(include_code is True, "Code-free export carries source excerpts")
    start, end = excerpt["start_line"], excerpt["end_line"]
    anchor = citation["start_line"]
    lines = [line.removesuffix("\r") for line in path.read_bytes().decode("utf-8").removesuffix("\n").split("\n")]
    ensure(1 <= start <= anchor <= end <= len(lines) and
           (end - start < 9 or model and start == anchor and end <= citation["end_line"] and end - start < 50),
           "Invalid source excerpt lines: " + str(path))
    text = excerpt["text"]
    encoded = json.dumps(text, ensure_ascii=False)
    for ch in "<>&\u2028\u2029":
        encoded = encoded.replace(ch, f"\\u{ord(ch):04x}")
    forbidden_control = any(ch not in "\n\t" and (ord(ch) < 32 or 127 <= ord(ch) <= 159) for ch in text)
    size = len(encoded.encode("utf-8"))
    complete_document = (allow_long_document and model and evidence.get("kind") == "document"
                         and start == anchor and end == citation["end_line"] and end - start < 40)
    ensure(text.strip() and not forbidden_control and (size <= 1800 or complete_document and size <= 2000),
           "Invalid source excerpt text: " + str(path))
    ensure("\n".join(lines[start - 1:end]) == text, "Source excerpt differs from snapshot: " + str(path))


DEPS_TASK = re.compile(r"^deps\.(go|rust|javascript|python|java)(\.m[0-9]{2,3})?$")
# Skip reasons that mean there was nothing to fetch (internal/domain/stage.go NothingToFetch).
NOTHING_TO_FETCH = {"no_dependencies", "vendored_dependencies", "no_dependency_consumer", "dependency_consumers_not_allowed"}


def check_dependencies(report: dict) -> None:
    """The dependency rows of builder 7 (docs/REPORT.md#의존성-목록; internal/report/dependencies.go)."""
    tasks = {t["key"]: t for t in report["tasks"]}
    keys = sorted(k for k in tasks if DEPS_TASK.match(k))
    rows = report["environment"].get("dependencies")
    ensure((rows is not None) == bool(keys), "Dependency rows present without deps tasks, or missing for them")
    ensure(not keys or int(report["builder"]["version"]) >= 7, "Dependency rows in a revision before builder 7")
    if rows is None:
        return
    ensure([r["task_key"] for r in rows] == keys, "Dependency rows differ from the deps tasks or are out of order")
    for row in rows:
        task = tasks[row["task_key"]]
        ensure(row["task_status"] == task["status"] and row["task_reason"] == task["reason"], "Dependency row differs from its task: " + row["task_key"])
        accepted = row["result"] == "accepted"
        ensure(accepted == (row["state"] is not None), "Dependency row facts without an accepted record")
        if accepted:
            ensure((row["state"] == "prepared") == (task["status"] == "succeeded"), "Dependency row state differs from its task status")
            ensure(row["module"] == row["ecosystem"] + ":" + row["path"], "Dependency row module ID differs from its path")
    counts = next(s for s in report["overview"]["sections"] if s["key"] == "environment")["counts"]
    ensure(counts.get("dependencies") == len(rows) and counts.get("dependencies_prepared") == sum(r["task_status"] == "succeeded" for r in rows),
           "Overview dependency counts differ from the rows")
    gaps = {g["subject"] for g in report.get("gaps", []) if g["code"] == "dependencies_not_prepared"}
    expected = {r["task_key"] for r in rows if r["task_status"] != "succeeded" and not (r["task_status"] == "skipped_policy" and r["task_reason"] in NOTHING_TO_FETCH)}
    ensure(gaps == expected, "Dependency gaps differ from the rows that did not prepare")


SLICE_TASK = re.compile(r"^review\.(investigate|verify)\.(s0(?:0[1-9]|[12][0-9]|3[0-2]))$")
# A diagnostic triage slot's tasks (builder 22, docs/REPORT.md#도구-진단-분류).
TRIAGE_TASK = re.compile(r"^review\.(triage|verify)\.(t(?:00[1-9]|0[1-9][0-9]|[1-9][0-9]{2}))$")
# A lead follow-up task (builder 26, docs/REPORT.md#단서-후속-조사).
LEADS_TASK = re.compile(r"^review\.(leads)(?:\.(s(?:00[1-9]|0[1-9][0-9]|[1-9][0-9]{2})))?$")
SLICE_FINDING = re.compile(r"^review_(s[0-9]{3})_")
LEDGER_FILE_COUNTS = ("files_sent_to_model", "files_withheld", "files_unreadable", "files_budget_exhausted", "files_not_planned",
                      "files_secondary_not_reached", "files_not_sent")


def check_ledger(report: dict) -> None:
    """The review slice rules of builder 6 (docs/REPORT.md#모듈별-검토-장부; internal/report/review_slices.go)."""
    builder = int(report["builder"]["version"])
    tasks = {t["key"]: t for t in report["tasks"]}
    for call in report["coverage"].get("review_calls", []):
        if call["role"] == "contract":
            task = tasks.get("review.contract")
            ensure(builder >= 12 and call.get("task_key") == "review.contract" and task is not None
                   and not task["required_for_verdict"], "Contract review call lacks an optional task")
        if "task_key" in call:
            match = SLICE_TASK.match(call["task_key"]) or TRIAGE_TASK.match(call["task_key"]) or LEADS_TASK.match(call["task_key"])
            stage = match.group(1) if match else call["task_key"].removeprefix("review.")
            ensure(builder >= 6 and call["task_key"] in tasks and stage == call["role"], "Review call names a task it does not belong to")
            ensure(not TRIAGE_TASK.match(call["task_key"]) or builder >= 22, "Triage call in a report before builder 22")
            ensure(call["role"] != "leads" or builder >= 26, "Lead follow-up call in a report before builder 26")
    for finding in report["findings"]:
        match = SLICE_FINDING.match(finding["id"])
        ensure(not match or (builder >= 6 and "review.investigate." + match.group(1) in tasks), "Slice finding of a slice that was not planned")
    ledger = report["code_review"].get("ledger")
    ensure((ledger is not None) == (builder >= 6 and "review.scope" in tasks), "Ledger presence differs from the review.scope task")
    if ledger is None:
        return
    scope = tasks["review.scope"]
    ensure(ledger["scope"]["task_status"] == scope["status"] and ledger["scope"].get("reason") == scope["reason"], "Ledger scope differs from its task")
    ensure((ledger["max_calls"] is None) == (ledger["scope"]["result"] != "accepted") and (ledger["modules"] == [] or ledger["max_calls"] is not None), "Ledger budget without its scope artifact")
    # The calls of the comparison candidates' purpose exchanges are outside the call
    # ceiling (docs/REPORT.md#조사-분리와-보충-후보), so the ledger does not count them.
    sent = sum(1 for c in report["coverage"].get("review_calls", [])
               if c.get("request_sha256") and c.get("purpose") not in PURPOSE_CALLS)
    ensure(ledger["calls_used"] is None or ledger["calls_used"] >= sent, "Ledger counts fewer calls than the report lists (calls without a request were never sent)")
    ensure(ledger["request_bytes_sent"] in (None, report["code_review"]["request_bytes"]), "Ledger request bytes differ from the code review section")
    ids = [m["module_id"] for m in ledger["modules"]]
    ensure(ids == sorted(set(ids)), "Ledger modules repeated or out of order")
    if "files" in ledger:
        files = ledger["files"]
        paths = [f["path"] for f in files]
        ensure(builder >= 16 and ledger["scope"]["result"] == "accepted" and paths == sorted(set(paths)), "Ledger line inventory out of order or missing its accepted scope")
        for f in files:
            ensure(f["module_id"] in ids and 0 <= f["reviewed_lines"] <= f["sent_lines"] <= f["total_lines"], "Ledger file totals: " + f["path"])
            ensure(bool(f.get("reason")) == (f["total_lines"] == 0), "Ledger excluded file reason: " + f["path"])
            end = 0
            for r in f["remaining"]:
                ensure(end < r["start_line"] <= r["end_line"] <= f["total_lines"], "Ledger file range: " + f["path"])
                end = r["end_line"]
            ensure(sum(r["end_line"] - r["start_line"] + 1 for r in f["remaining"]) == f["total_lines"] - f["reviewed_lines"],
                   "Ledger remaining lines do not add up: " + f["path"])
            unaccepted = "requested_without_accepted_response"
            unknown = "request_unconfirmed"
            ensure(sum(r["end_line"] - r["start_line"] + 1 for r in f["remaining"] if r["reason"] == unaccepted)
                   == f["sent_lines"] - f["reviewed_lines"], "Ledger requested lines do not add up: " + f["path"])
            state = ("accepted" if f["reviewed_lines"] else unaccepted if f["sent_lines"]
                     else unknown if any(r["reason"] == unknown for r in f["remaining"]) else "not_requested")
            ensure(f["investigation"] == state, "Ledger file request status differs: " + f["path"])
    for module in ledger["modules"]:
        ensure(sum(module.get(k, 0) for k in LEDGER_FILE_COUNTS) == module["files_eligible"], "Ledger module files do not add up: " + module["module_id"])
        ensure(module["files_truncated"] <= module["files_sent_to_model"] and module["files_with_completed_review"] <= module["files_sent_to_model"], "Ledger module counts beyond its sent files")
        if "files" in ledger:
            own = [f for f in ledger["files"] if f["module_id"] == module["module_id"]]
            ensure(len(own) == module["files_eligible"]
                   and sum(f["sent_lines"] > 0 for f in own) == module["files_requested"] == module["files_sent_to_model"]
                   and sum(f["reviewed_lines"] > 0 for f in own) == module["files_accepted"]
                   and module["files_with_completed_review"] <= module["files_accepted"], "Ledger file count differs from module")
        else:
            ensure("files_requested" not in module and "files_accepted" not in module, "Legacy ledger has no request counts")
        for entry in module["slices"]:
            task = tasks.get(entry["task_key"])
            ensure(task is not None and task["status"] == entry["status"] and task["reason"] == entry["reason"], "Ledger slice differs from its task: " + entry["task_key"])
        ensure(module["files_budget_exhausted"] == 0 or any(e["status"] == "budget_exhausted" for e in module["slices"]), "Ledger budget-exhausted files without such a slice")
    complete = bool(ledger["modules"]) and (all(0 < f["reviewed_lines"] == f["total_lines"] for f in ledger["files"])
        if "files" in ledger else all(m["files_with_completed_review"] == m["files_eligible"] for m in ledger["modules"]))
    ran = any(SLICE_TASK.match(k) and k.startswith("review.investigate.") and t["status"] == "succeeded" for k, t in tasks.items())
    ensure(ledger["status"] == ("complete" if complete else "partial" if ran else "overview_only"), "Ledger status differs from its rows")
    counts = next(s for s in report["overview"]["sections"] if s["key"] == "code_review")["counts"]
    if ledger["modules"]:
        sent = sum(m["files_sent_to_model"] for m in ledger["modules"])
        ensure(counts.get("files_sent_to_model") == sent and counts.get("files_not_sent_to_model") == sum(m["files_eligible"] for m in ledger["modules"]) - sent,
               "Overview code review scope differs from the ledger")
        ensure(sent <= (report["coverage"]["llm_exposed_files"] if report["coverage"]["llm_exposed_files"] is not None else sent), "Ledger sends more files than the report exposed")


def check_analyzer(descriptor: dict) -> None:
    codes = descriptor["exit_codes"]
    merged = codes["clean"] + codes["findings"] + codes["error"]
    ensure(len(merged) == len(set(merged)), "Overlapping exit-code categories")


ABSOLUTE = re.compile(r"^(?:/|\\|[A-Za-z]:[\\/])")


def check_observations(doc: dict) -> None:
    """Cross-field rules of the Go vet observations artifact ."""
    observations = doc["observations"]
    ensure(doc["parse"]["observations"] == len(observations), "Observation count mismatch")
    unresolved = sum(1 for o in observations if o["location_state"] != "resolved")
    ensure(doc["parse"]["unresolved_observations"] == unresolved, "Unresolved observation count mismatch")
    ensure(len({o["id"] for o in observations}) == len(observations), "Duplicate observation id")
    vet = [e for e in doc["executions"] if e["name"] == "go.vet"]
    for o in observations:
        ensure(bool(vet) and o["raw_ref"]["stream_sha256"] == vet[0]["stdout"]["sha256"], "Observation not bound to go.vet stdout")
        ensure(o["raw_ref"]["byte_start"] < o["raw_ref"]["byte_end"] <= vet[0]["stdout"]["captured_bytes"], "Raw byte range outside stdout")
        if o["location"] is not None:
            ensure(o["location"]["path"] == o["path"], "Location/path mismatch")
            ensure(o["location"]["start_line"] <= o["location"]["end_line"], "Inverted observation range")
            ensure(o["path"] not in doc["workspace_drift"], "Drifted file linked to code")
    outcome = doc["outcome"]
    if outcome["task_status"] == "succeeded":
        ensure(all(e["status"] == "exited" and e["exit_code"] == 0 and e["cleanup"] == "confirmed" and not e["stdout"]["truncated"] and not e["stdout"]["incomplete"] for e in doc["executions"]), "Succeeded with an unclean execution")
        ensure([e["name"] for e in doc["executions"]] == ["go.version", "go.modedit", "go.list", "go.vet"], "Succeeded without all executions")
        ensure(doc["parse"]["ok"] and doc["parse"]["unparsed_bytes"] == 0, "Succeeded without a complete parse")
        ensure(not doc["workspace_drift"], "Succeeded although the workspace drifted from the snapshot")
        ensure(sum(doc["coverage"]["packages"].get(s, 0) for s in ("analyzed_clean", "analyzed_with_findings")) > 0, "Succeeded without any analyzed package")
        ensure((outcome["exit_class"] == "success_with_findings") == bool(observations), "Exit class does not follow parsed observations")
        ensure(all(p["state"] not in ("unknown", "failed_typecheck", "load_error", "dependency_unavailable") for p in doc["inventory"]), "Succeeded with unanalyzed listed packages")
    if any(p["state"] == "unknown" for p in doc["inventory"]):
        ensure(doc["coverage"]["processed_go_files"] is None, "Processed file count claimed with unknown packages")
    states = {}
    for p in doc["inventory"]:
        states[p["state"]] = states.get(p["state"], 0) + 1
    ensure(states == doc["coverage"]["packages"], "Package state counts mismatch")
    for e in doc["executions"]:
        ensure(not any(ABSOLUTE.match(a) for a in e["command"]["argv"]) and "/" not in e["command"]["argv"][0], "Node path in command")


def check_analyzer_observations(doc: dict) -> None:
    """Cross-field rules of the generic analyzer envelope (docs/ANALYZERS.md; obsdoc.Validate)."""
    observations = doc["observations"]
    parse, outcome, coverage = doc["parse"], doc["outcome"], doc["coverage"]
    ensure(parse["observations"] == len(observations), "Envelope observation count mismatch")
    ensure(parse["tool_errors"] == len(doc["tool_errors"]), "Envelope tool error count mismatch")
    ensure(parse["unresolved_observations"] == sum(1 for o in observations if o["location_state"] != "resolved"), "Envelope unresolved count mismatch")
    ensure(len({o["id"] for o in observations}) == len(observations), "Duplicate envelope observation id")
    ensure(doc["limitations"] == sorted(set(doc["limitations"])), "Envelope limitations must be sorted unique codes")
    # Analyzer purpose (docs/ANALYZERS.md#분석기-목적): a metrics envelope holds only metrics, a
    # secrets envelope none; without a purpose the analyzer is diagnostics.
    purpose = doc["analyzer"].get("purpose")
    ensure(purpose != "metrics" or all("metric" in o for o in observations), "Metrics analyzer with a diagnostic observation")
    ensure(purpose != "secrets" or not any("metric" in o for o in observations), "Secrets analyzer with a metric observation")
    executions = {e["name"]: e for e in doc["executions"]}
    ensure(len(executions) == len(doc["executions"]), "Duplicate envelope execution")
    for o in observations:
        ref = o["raw_ref"]
        ensure(ref["execution"] in executions, "Observation names an unrecorded execution")
        stream = executions[ref["execution"]][ref["stream"]]
        ensure(ref["stream_sha256"] == stream["sha256"], "Observation not bound to its execution stream")
        ensure(ref["byte_start"] < ref["byte_end"] <= stream["captured_bytes"], "Raw byte range outside the captured stream")
        for place in [o] + o["related"]:
            if place["location"] is not None:
                ensure(place["location"]["path"] == place["path"], "Location/path mismatch")
                ensure(place["location"]["start_line"] <= place["location"]["end_line"], "Inverted observation range")
        if o["location"] is not None:
            ensure(o["path"] not in doc["workspace_drift"], "Drifted file linked to code")
    processed = coverage["processed_paths"]
    if processed is not None:
        ensure(processed == sorted(set(processed)), "Processed paths must be sorted unique")
    # Rule context (docs/ANALYZERS.md#규칙-문맥과-소스-안-억제): config files only when the tool honors
    # repository configuration; suppressed observations only when reported.
    rule_pack = doc["rule_pack"]
    config = rule_pack["config_files"]
    ensure(rule_pack["repository_config"] == "honored" or config == [], "Config files without honored repository configuration")
    if config:
        paths = [f["path"] for f in config]
        ensure(paths == sorted(set(paths)), "Config files must be sorted unique paths")
    ensure(rule_pack["source_suppressions"] == "reported" or not any(o["suppressed"] for o in observations), "Suppressed observation without reported source suppressions")
    unreported = rule_pack["unreported_suppression_rules"]
    ensure(unreported == sorted(set(unreported)) and (rule_pack["source_suppressions"] == "reported" or unreported == []), "Unreported suppression rules must be sorted and need reported suppressions")
    active = [o for o in observations if not o["suppressed"]]
    if outcome["task_status"] == "succeeded":
        ensure((outcome["exit_class"] == "success_with_findings") == bool(active), "Exit class does not follow the active (unsuppressed) observations")
        ensure(all(e["status"] == "exited" and e["exit_code"] is not None and e["cleanup"] == "confirmed" and not any(e[s]["truncated"] or e[s]["incomplete"] for s in ("stdout", "stderr")) for e in doc["executions"]), "Succeeded with an unclean execution")
        ensure(parse["ok"] and not doc["tool_errors"] and not doc["workspace_drift"] and processed, "Succeeded without a complete parse or processed files")
    if outcome["exit_class"] == "not_run":
        ensure(not observations and processed == [] and not outcome["partial_parse"], "not_run claims processed files or observations")
    for e in doc["executions"]:
        ensure(not any(ABSOLUTE.match(a) for a in e["command"]["argv"]) and "/" not in e["command"]["argv"][0], "Node path in command")


DIRECT_OUTCOMES = ("supported", "refuted", "inconclusive", "not_rechecked", "not_run")
DIRECT_REFERENCE = {"supported": {None, "test_or_example_code"}, "refuted": {"recheck_refuted"},
                    "inconclusive": {"recheck_inconclusive", "test_or_example_code"},
                    "not_rechecked": {None, "test_or_example_code"}, "not_run": {None, "test_or_example_code"}}
# Before builder 42 a finding the recheck did not answer was in reference (A198).
DIRECT_REFERENCE_BEFORE_LISTED = dict(DIRECT_REFERENCE, not_rechecked={"recheck_not_done", "test_or_example_code"},
                                      not_run={"recheck_not_done", "test_or_example_code"})
UNRECHECKED_LISTED_SINCE = 42


STATIC_PLACEMENT = {"refuted": "recheck_refuted", "inconclusive": "recheck_inconclusive"}


def check_static_recheck(report: dict) -> None:
    """The static analysis rows a direct review rechecked (builder 41,
    docs/REPORT.md#정적-분석-결과-다시-확인): the counts follow the tool findings that carry
    a recheck, and a row its recheck refuted or left unconfirmed has moved its default-list
    observations to that reason and no other observation carries it."""
    cr = report["code_review"]
    rows = [f for f in report["findings"] if "recheck" in f and f["id"] not in cr["finding_ids"]]
    o = cr.get("static_recheck")
    if o is None:
        ensure(not rows, "a tool finding carries a recheck without code_review.static_recheck")
        return
    ensure(int(report["builder"]["version"]) >= 41, "static recheck before builder 41")
    by = {x: sum(1 for f in rows if f["recheck"]["outcome"] == x) for x in DIRECT_OUTCOMES}
    ensure(o["supported"] == by["supported"] and o["refuted"] == by["refuted"] and o["inconclusive"] == by["inconclusive"]
           and o["not_rechecked"] >= by["not_rechecked"] and o["not_run"] >= by["not_run"]
           and sum(o[x] for x in DIRECT_OUTCOMES) == o["rows"] and o["answered"] == o["supported"] + o["refuted"] + o["inconclusive"] <= o["planned"] <= min(o["rows"], 30)
           and o["runs_answered"] == sum(f["recheck"]["runs_done"] for f in rows), "code_review.static_recheck counts do not follow the rows")
    observations = {x["id"]: x for x in report["observations"]}
    moved = set()
    for f in rows:
        ensure(f["recheck"]["sessions"] == [], f"static row {f['id']} names a session")
        code = STATIC_PLACEMENT.get(f["recheck"]["outcome"])
        for oid in f["observation_ids"]:
            ref = observations.get(oid, {}).get("reference")
            if code and ref == code:
                moved.add(oid)
    for oid, x in observations.items():
        if x.get("reference") in STATIC_PLACEMENT.values():
            ensure(oid in moved, f"observation {oid} carries a recheck reason without its row's recheck")


def check_direct_review_report(report: dict) -> None:
    """A direct review report (builder 40, docs/REPORT.md#직접-검토): the counts sum as
    defined, match the findings that carry a recheck, and decide the AI review status."""
    cr = report["code_review"]
    s, k = cr["sessions"], cr["recheck"]
    ensure(int(report["builder"]["version"]) >= 40, "direct review parts before builder 40")
    ensure(s["accepted"] == s["completed"] + s["time_limit"]
           and sum(s[x] for x in ("completed", "time_limit", "failed", "cancelled", "recovery_required", "not_run")) == s["planned"] == len(cr["session_list"]),
           "code_review.sessions counts do not sum")
    rechecked = [f for f in report["findings"] if "recheck" in f and f["id"] in cr["finding_ids"]]
    check_static_recheck(report)
    counts = {o: sum(1 for f in rechecked if f["recheck"]["outcome"] == o) for o in DIRECT_OUTCOMES}
    ensure(k["candidates"] == len(rechecked) and all(k[o] == counts[o] for o in DIRECT_OUTCOMES)
           and k["answered"] == k["supported"] + k["refuted"] + k["inconclusive"] <= k["planned"] <= min(k["candidates"], 30)
           and k["runs_answered"] == sum(f["recheck"]["runs_done"] for f in rechecked)
           and k["runs_answered"] + k["runs_failed"] <= k["runs_planned"], "code_review.recheck counts do not follow the findings")
    validation = {"supported": "supported", "refuted": "refuted", "inconclusive": "inconclusive"}
    grades = DIRECT_REFERENCE if int(report["builder"]["version"]) >= UNRECHECKED_LISTED_SINCE else DIRECT_REFERENCE_BEFORE_LISTED
    for f in rechecked:
        x = f["recheck"]
        ensure(f["id"].startswith("review_sc_") and f["id"] in cr["finding_ids"]
               and f["validation"] == validation.get(x["outcome"], "unreviewed")
               and f.get("reference") in grades[x["outcome"]]
               and set(x["refuting_evidence_ids"]) <= set(f["counterevidence_ids"]), f"direct review finding {f['id']} does not follow its recheck")
    ai = report["coverage"]["ai_review"]
    o = cr.get("static_recheck", {"planned": 0, "answered": 0})
    if ai["status"] != "not_requested":
        want = ("not_performed" if s["accepted"] == 0 else
                "performed" if s["accepted"] == s["planned"] and k["answered"] == k["planned"] and o["answered"] == o["planned"] else "partial")
        ensure(ai["status"] == want, "AI review status does not follow the direct review counts")
    cov = cr["session_coverage"]
    ensure(cov["files_read"] == len(cov["files"]) and cov["complete"] == ("not_opened_files" in cov)
           and cov["lines_read"] == sum(r["end_line"] - r["start_line"] + 1 for f in cov["files"] for r in f["ranges"]),
           "code_review.session_coverage does not sum")


def problem_standing(finding: dict) -> dict:
    """The problem of a finding as check_result.py's stand() places it, from what the report keeps of it."""
    problem = finding["problem"]
    return {"result_item": problem["result_item"], "severity": finding["severity"], "occurs": problem.get("occurs"),
            "verdict": problem.get("verdict"), "promise": "broken_promise" in problem}


ANALYSIS_STAGES = ("environment", "documents", "build", "static_analysis", "structure", "checklist", "test", "code_review",
                   "conformance", "app", "load", "recheck", "summary")
PROBLEM_ITEMS = ("error", "vulnerability", "doc_gap", "improvement")
EARLIER_STATES = ("kept", "confirmed", "fixed", "not_checked")


def check_problems_that_went_on(report: dict, problems: dict[str, dict]) -> None:
    """The problems of the analysis this one went on from (builder 44, docs/REPORT.md#carried-problems): each says what
    became of it, agrees with its verdict and names the analysis whose commands show it, and analysis.earlier counts
    the listed problems by where they come from."""
    earlier, results = report["analysis"].get("earlier"), report["analysis"]["results"]
    carried = {i: p["earlier"] for i, p in problems.items() if "earlier" in p}
    if earlier is None:
        ensure(not carried, "A problem goes on from no analysis")
        return
    ensure(int(report["builder"]["version"]) >= 44, "Problems go on before builder 44")
    ensure(earlier["run_id"] != report["run_id"], "An analysis goes on from itself")
    came = [carried[i]["state"] if i in carried else "new" for item in PROBLEM_ITEMS for i in results[item]["finding_ids"]]
    counts = {k: came.count(k) for k in ("new", *EARLIER_STATES)} | {"fixed": sum(len(results[item].get("fixed_finding_ids", [])) for item in PROBLEM_ITEMS)}
    ensure({k: earlier[k] for k in counts} == counts, "The problems that went on are miscounted")
    for i, e in carried.items():
        verdict, argued = problems[i]["verdict"], e["state"] in ("confirmed", "fixed")
        ensure((e["state"] == "fixed") == (verdict == "fixed") and (argued or verdict != "wrong"), "What became of a problem does not follow its verdict: " + i)
        ensure(report["run_id"] not in (e["found_run_id"], e["evidence_run_id"]), "A problem goes on from this analysis: " + i)
        ensure(argued or not problems[i]["commands"], "A problem nobody argued again names a command: " + i)
        ensure(argued or verdict != "reproduced" or e["commands"], "A reproduced problem names no command: " + i)
        ensure(e["state"] != "confirmed" or verdict not in ("reproduced", "confirmed_by_code") or not {"changed", "gone"} & set(e),
               "A problem seen again still says that its code changed: " + i)


def check_assessment(report: dict, findings: dict, shown: set, commands: dict, checker) -> None:
    """The reading order and citations are a projection of the decisions, even for a failed edit."""
    analysis = report["analysis"]
    paired = any(t["key"] == "stage.judgment" for t in report["tasks"])
    if "assessment" not in analysis:
        ensure(not paired or int(report["builder"]["version"]) < 46, "Missing peer assessment")
        return
    x = analysis["assessment"]
    ensure(int(report["builder"]["version"]) >= 46 and all(not s["recorded"] or
           s["guide_sha256"] == x["revision"]["guide_sha256"] for s in analysis["stages"]),
           "Assessment version mismatch")
    ensure(phase_results(analysis["stages"]) == x["phases"], "Assessment phases disagree with their records")

    first = [q["finding_id"] for q in analysis["priorities"] if findings[q["finding_id"]]["problem"]["result_item"] != "improvement"]
    others = sorted(shown - set(first), key=lambda i: (*checker.reading_order(problem_standing(findings[i])), i))
    urgent = [i for i in others if findings[i]["severity"] in ("critical", "high")
              and findings[i]["problem"]["result_item"] != "improvement"]
    confirmed = {i for i in shown if findings[i]["problem"]["verdict"] in ("confirmed_by_code", "reproduced")}
    actions = [i for i in first + urgent if i in confirmed]
    questions = [i for i in first + urgent if i not in confirmed]
    urgent_ids = set(urgent)
    rest = [i for i in others if i not in urgent_ids]
    ensure(x["actions"] == actions and x["investigate"] == questions and
           actions + questions + rest == [c["finding_id"] for c in x["cases"]], "Assessment order differs from findings")
    ensure(set(x["sources"]) <= confirmed and len(x["sources"]) == len(set(x["sources"])), "Invalid lead sources")
    with_code = report["export"]["include_code"]
    if with_code:
        ensure(bool(x.get("heading")) == bool(analysis.get("overview")) and
               (x["editing"] != "complete" or x.get("heading")) and (not x.get("heading") or not actions or x["sources"]),
               "Incomplete editorial lead")
    else:
        ensure("heading" not in x, "Code-free assessment includes a lead")
    def code_locations(finding):
        return [e["location"] for e in finding["evidence"] if e["kind"] == "code"
                and e.get("location") in finding["locations"]]
    linked = set()
    for case in x["cases"]:
        i = case["finding_id"]
        p = findings[i]["problem"]
        if "related_finding_id" in case:
            target = case["related_finding_id"]
            ensure(int(report["builder"]["version"]) >= 49 and target in confirmed and target not in linked and
                   p["verdict"] == "unconfirmed", "Invalid assessment link")
            other = findings[target]
            ensure("earlier" not in p and "earlier" not in other["problem"] and
                   findings[i]["disposition"] == other["disposition"] == "open" and any(
                       a["snapshot_id"] == b["snapshot_id"] and a["path"] == b["path"] and
                       a["start_line"] <= b["end_line"] and b["start_line"] <= a["end_line"]
                       for a in code_locations(findings[i]) for b in code_locations(other)),
                   "No shared implementation for assessment link")
            linked.add(target)
        if "text" in case:
            ensure(with_code and x["editing"] != "fallback" and i in confirmed and
                   case["text"]["evidence_id"] in {e["id"] for e in findings[i]["evidence"]}, "Unlinked editorial detail")
        else:
            ensure(not with_code or x["editing"] != "complete" or i not in confirmed, "Missing editorial detail")
        observations = {}
        for note in case.get("dissent", []):
            table = "checklist" if note["stage"] == "code_review" else "promises"
            ensure(with_code and any(q["id"] == note["subject"] for q in analysis[table]), "Unbound dissent")
            observations.setdefault((note["stage"], note["subject"]), set()).add(note["result"])
        ensure(all(len(results) > 1 for results in observations.values()), "One-sided dissent")
        proof = False
        for trial in case.get("trials", []):
            present = {k for k in ("experiment", "normal", "actual", "control_actual") if k in trial}
            ensure(len(present) in (0, 4), "Incomplete observation pair")
            if not present:
                continue
            probe, normal = trial["experiment"], trial["normal"]
            ensure(probe != normal and all(k in commands and commands[k].get("exit_code") == 0 and
                   commands[k].get("output", {}).get("artifact_id") for k in (probe, normal)) and
                   commands[probe]["stage"] == commands[normal]["stage"] in ("test", "app", "load"), "Unobserved experiment")
            if {probe, normal} <= set(p.get("commands", [])) and (not with_code or
                    trial["actual"] != trial["expected"] and trial["control_actual"] == trial["control_expected"]):
                proof = True
        if paired and p["verdict"] == "reproduced" and "earlier" not in p:
            ensure(proof, "Reproduction with no observed control")


def check_analysis_report(report: dict) -> None:
    """The analysis of a stages run (builder 43, docs/REPORT.md#분석-결과): every number follows the lists it counts,
    every problem stands in one result item, and every reference leads to something the report holds. A stage counts the
    problems it recorded, not those of an earlier analysis. From builder 44 on every problem is argued again, the
    improvements too, and its item lists it where check_result.py places it: the confirmed ones, the unconfirmed ones,
    and folded at the end the ones that are rare or do not happen now."""
    analysis, results = report["analysis"], report["analysis"]["results"]
    placed_by_occurs, checker = int(report["builder"]["version"]) >= 44, result_checker()
    check_summary_counts(report)
    ensure(tuple(s["id"] for s in analysis["stages"]) == ANALYSIS_STAGES and
           [s["order"] for s in analysis["stages"]] == list(range(1, 14)), "The stages are not the thirteen in their order")
    findings = {f["id"]: f for f in report["findings"]}
    problems = {i: f["problem"] for i, f in findings.items() if "problem" in f}
    commands = {c["id"]: c for c in analysis["commands"]}
    ensure(len(commands) == len(analysis["commands"]), "Duplicate command id")
    placed = []
    for item in PROBLEM_ITEMS:
        r = results[item]
        listed, hidden, outside = r["finding_ids"], r.get("hidden_finding_ids", []), r.get("outside_finding_ids", [])
        wrong, fixed = r["wrong_finding_ids"], r.get("fixed_finding_ids", [])
        everywhere = listed + wrong + fixed + hidden + outside
        placed += everywhere
        ensure(all(i in problems and problems[i]["result_item"] == item for i in everywhere), "A problem stands in another result item: " + item)
        ensure(not outside or "pull_request" in report and all(findings[i]["locations"] for i in outside),
               "A problem is outside the change of no pull request, or has no place: " + item)
        ensure(r["count"] == len(listed), "Problem count mismatch: " + item)
        if placed_by_occurs:
            at = {i: problem_standing(findings[i]) for i in listed + outside}
            groups = [checker.group(at[i]) for i in listed]
            ensure((r["unconfirmed"], r.get("folded", 0)) == (groups.count(1), groups.count(2)), "Unconfirmed or folded problems are miscounted: " + item)
            ensure(all(ids == sorted(ids, key=lambda i: (*checker.reading_order(at[i]), i)) for ids in (listed, outside)), "Problems are not in the order to see them: " + item)
        else:
            open_ = [problems[i].get("verdict") == "unconfirmed" for i in listed]
            ensure(r["unconfirmed"] == sum(open_) and open_ == sorted(open_), "Unconfirmed problems are miscounted or above confirmed ones: " + item)
            ensure("folded" not in r and not any("occurs" in problems[i] for i in everywhere),
                   "A builder before 44 tells how often a problem happens: " + item)
        ensure(all(problems[i].get("verdict") == verdict and findings[i].get("reference") == code for ids, verdict, code in
                   ((wrong, "wrong", "recheck_refuted"), (fixed, "fixed", "recheck_fixed")) for i in ids) and
               not any(problems[i].get("verdict") in ("wrong", "fixed") for i in listed + hidden + outside), "A wrong or fixed problem is listed or a listed one folded: " + item)
        ensure(all(x["done"] <= x["total"] for x in r["looked_at"]) and bool(r["looked_at"]), "What was looked at is missing or impossible: " + item)
    ensure(sorted(placed) == sorted(problems), "A problem is in no result item or in two")
    check_problems_that_went_on(report, problems)
    levels = [c["level"] for c in analysis["checklist"]]
    implementation = results["implementation"]
    ensure(implementation["count"] == len(levels) and all(implementation[k] == levels.count(k) for k in ("works", "broken", "unchecked")), "Implementation counts mismatch")
    answers = [p["result"] for p in analysis["promises"]]
    promises = dict(results["doc_gap"]["promises"])
    ensure(promises.pop("outside_change", 0) == 0 or "pull_request" in report, "Promises are outside the change of no pull request")
    ensure(promises == {k: answers.count(k) for k in ("met", "partial", "different", "missing", "not_tried")}, "Promise counts mismatch")
    not_done = results["not_done"]
    ensure(not_done["count"] == len(not_done["parts"]) and
           [p["stage"] for p in not_done["parts"] if p["kind"] == "stage"] == [s["id"] for s in analysis["stages"] if s["status"] in ("partial", "not_done")] and
           not_done["not_applicable"] == [s["id"] for s in analysis["stages"] if s["status"] == "not_applicable"], "What was not done does not follow the stages")
    shown = {i for item in PROBLEM_ITEMS for i in results[item]["finding_ids"]}
    ensure({p["finding_id"] for p in analysis["priorities"]} <= shown, "A problem to see first is not listed")
    check_assessment(report, findings, shown, commands, checker)
    # Stage counts include the original records of problems joined across
    # stages. The resulting item and checklist count the one surviving card.
    sources = {a["id"]: a.get("task_key") for a in report["artifacts"]}
    records = []
    pointers = set()
    for i, p in problems.items():
        if "earlier" in p:
            continue
        records.append("stage." + p["stage"])
        if int(report["builder"]["version"]) < 45:
            continue
        # The primary record may have its own fallback citation. Other
        # recordEvidence entries point to additional original claims,
        # including several from the same stage as the surviving card.
        own_record = "ev_" + hashlib.sha256((i + "\0record").encode()).hexdigest()[:24]
        for e in findings[i]["evidence"]:
            if e["kind"] != "tool":
                continue
            source = sources.get(e.get("artifact_id"))
            pointer = e.get("json_pointer", "")
            ensure(source and re.fullmatch(r"/result/problems/(0|[1-9][0-9]*)", pointer)
                   and (source, pointer) not in pointers, "Invalid or repeated problem record")
            pointers.add((source, pointer))
            if e["id"] == own_record:
                ensure(source == "stage." + p["stage"], "Problem cites another stage as its origin")
            else:
                records.append(source)
    for stage in analysis["stages"]:
        own = [c for c in analysis["commands"] if c["stage"] == stage["id"]]
        ensure(stage["counts"]["commands"] == len(own) and stage["counts"]["screens"] == sum("artifact_id" in c.get("screen", {}) for c in own) and
               stage["counts"]["problems"] == records.count(stage["task_key"]), "Stage counts mismatch: " + stage["id"])
    cited = [c for p in problems.values() for c in p["commands"]] + [c for r in analysis["recipes"] for c in r["commands"]]
    linked = []
    for entry in analysis["checklist"]:
        cited += entry["test"].get("commands", []) + [c for x in entry["app"]["checks"] for c in x.get("commands", [])]
        linked += entry["finding_ids"]
        screens = [x["screen"] for x in entry["app"]["checks"] if "screen" in x]
        ensure(all("screen" in commands.get(c, {}) for c in screens), "A screen names a command without one")
    for promise in analysis["promises"]:
        cited += promise.get("commands", [])
        linked += promise["finding_ids"]
    ensure(set(cited) <= set(commands), "Unknown command number")
    ensure(set(linked) <= set(problems), "Unknown problem")
    artifacts = {a["id"]: a for a in report["artifacts"]}
    for command in analysis["commands"]:
        for part, media in (("output", "text/plain"), ("screen", "image/png")):
            saved = command.get(part, {}).get("artifact_id")
            ensure(saved is None or (saved in artifacts and artifacts[saved]["media_type"] == media and artifacts[saved]["task_key"] == "stage." + command["stage"]),
                   "A command names a file that is not its stage's artifact: " + command["id"])
    for finding_id, problem in problems.items():
        f = findings[finding_id]
        ensure(finding_id == "problem_" + problem["id"], "A problem finding has another id")
        ensure(("verdict" in problem) == (placed_by_occurs or problem["result_item"] != "improvement" or "recorded_item" in problem),
               "A problem was not argued again: " + finding_id)
        ensure(f["validation"] == {"reproduced": "reproduced", "confirmed_by_code": "supported", "wrong": "refuted", "fixed": "refuted", "unconfirmed": "inconclusive", None: "unreviewed"}[problem.get("verdict")],
               "A problem's validation does not follow its verdict: " + finding_id)
        ensure({e["command_id"] for e in f["evidence"] if e["kind"] == "execution"} == set(problem["commands"]), "A problem's commands are not its evidence: " + finding_id)
    for obs in report["observations"]:
        judgement = obs.get("judgement")
        if judgement:
            ensure(judgement.get("finding_id") is None or judgement["finding_id"] in problems, "A judged result names an unknown problem")
            ensure(judgement["verdict"] != "skip" or obs["task_key"] == "gitleaks" or "reference" in obs, "A skipped tool result is on the default list")


def check_explore_report(validators: dict, report: dict) -> int:
    """The report's exploration fields (docs/REPORT.md#모델-직접-읽기):
    an exploring call of investigate or verify carries turns, its tool call
    count and digest, and code_review.exploration counts with known refusal
    codes; returns the negative cases run."""
    report_v = validators["report.schema.json"]
    doc = copy.deepcopy(report)
    call = next(c for c in doc["coverage"]["review_calls"] if c["role"] == "investigate")
    call.update(turns=3, tool_calls=2, tool_calls_sha256="0" * 64)
    counts = {"calls": 1, "tool_calls": 2, "reads_requested": 2, "reads_served": 1, "reads_refused": 1, "searches": 0, "lines_read": 5, "files_read": 1}
    doc["code_review"]["exploration"] = {"run": counts, "roles": [dict(counts, role="investigate")], "refusals": {"secret_withheld": 1}}
    report_v.validate(doc)
    negatives = 0
    for name, edit in {
        "a refusal code the tools do not have": lambda d: d["code_review"]["exploration"]["refusals"].update(nope=1),
        "a digest without the tool call count": lambda d: next(c for c in d["coverage"]["review_calls"] if c.get("tool_calls_sha256")).pop("tool_calls"),
        "exploration fields on the documents call": lambda d: next(c for c in d["coverage"]["review_calls"] if c["role"] == "documents").update(turns=1),
        "a role row without its role": lambda d: d["code_review"]["exploration"]["roles"][0].pop("role"),
    }.items():
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, report_v.validate, broken)
        negatives += 1
    return negatives


def check_options_report(validators: dict, report: dict) -> int:
    """The report of a review run with every option on
    (examples/options/report.json): the same option names in coverage and the
    code review section, purpose calls under the whole-run investigation and
    pass counts that match them, and a ledger that counts the calls under the
    ceiling. Returns the negative cases run."""
    validate = validators["report.schema.json"].validate

    def check(doc: dict) -> None:
        validate(doc)
        section = doc["code_review"].get("review_options") or {}
        ensure(doc["coverage"]["ai_review"].get("review_options") == section.get("options"), "report review options match the coverage")
        purposes = [c for c in doc["coverage"]["review_calls"] if c.get("purpose") in PURPOSE_CALLS]
        ensure(all(c["role"] == "investigate" and c["task_key"] == "review.investigate" for c in purposes),
               "purpose calls belong to the whole-run investigation")
        for entry in section.get("passes") or []:
            ensure(entry["calls"] == sum(1 for c in purposes if c["purpose"] == entry["purpose"]), f"{entry['purpose']} report calls")
        check_ledger(doc)

    check(report)
    sent = [c for c in report["coverage"]["review_calls"] if c.get("request_sha256")]
    ceiling_calls = sum(1 for c in sent if c.get("purpose") not in PURPOSE_CALLS)
    ensure(report["code_review"]["ledger"]["calls_used"] == ceiling_calls < len(sent),
           "the example ledger counts exactly the calls under the ceiling and has purpose calls beside them")
    cases = {
        "report options that differ from coverage": lambda d: d["code_review"]["review_options"].update(options=["repository_map"]),
        "report purpose call outside the investigation":
            lambda d: next(c for c in d["coverage"]["review_calls"] if c.get("purpose") == "defect_perspectives").update(role="verify"),
        "a ledger below the calls under the ceiling": lambda d: d["code_review"]["ledger"].update(calls_used=ceiling_calls - 1),
    }
    for name, edit in cases.items():
        broken = copy.deepcopy(report)
        edit(broken)
        expect_invalid(name, check, broken)
    stripped = copy.deepcopy(report)
    del stripped["coverage"]["ai_review"]["review_options"]
    del stripped["code_review"]["review_options"]
    for c in stripped["coverage"]["review_calls"]:
        c.pop("purpose", None) if c.get("purpose") in PURPOSE_CALLS else None
    validate(stripped)
    return len(cases)

"""Evidence checks for the paired workflow. Results contain counts, never source or review text."""

from __future__ import annotations

from collections import Counter
from datetime import datetime
from functools import cache
import hashlib
import json
import re


class Invalid(ValueError):
    """A comparison would be ambiguous or discard data."""


def require(ok, message):
    if not ok:
        raise Invalid(message)


def unique(entries):
    result = dict(entries)
    require(len(result) == len(entries), "JSON에 중복된 키가 있습니다.")
    return result


def stored_bytes(digest, stores):
    require(isinstance(digest, str) and re.fullmatch("[a-f0-9]{64}", digest), "산출물 해시가 올바르지 않습니다.")
    for store in stores:
        path = store / "sha256" / digest[:2] / digest
        if path.is_file():
            raw = path.read_bytes()
            require(hashlib.sha256(raw).hexdigest() == digest, "저장한 산출물의 해시가 다릅니다.")
            return raw
    return None


def stage_record(report, name, stores):
    """Only original, hash-matched receipts can establish that each reader actually submitted."""
    if not stores:
        return None
    key = "stage." + name
    rows = [x for x in report["artifacts"] if x.get("task_key") == key
            and x["media_type"] == "application/vnd.codeye.analysis-stage+json"]
    require(len(rows) <= 1, "같은 작업의 단계 기록이 중복됩니다.")
    if not rows:
        return None
    raw = stored_bytes(rows[0]["sha256"], stores)
    if raw is None:
        return None
    doc = json.loads(raw, object_pairs_hook=unique)
    revision = report["analysis"].get("assessment", {}).get("revision")
    stored = next(s for s in report["analysis"]["stages"] if s["id"] == name)
    require(doc["kind"] == "analysis_stage" and doc["run_id"] == report["run_id"]
            and doc["task_key"] == key and doc["stage"] == name
            and doc["snapshot_manifest_digest"] == report["inputs"]["manifest_sha256"]
            and doc["guide_sha256"] == stored["guide_sha256"]
            and (not revision or doc["analysis_revision"] == revision), "단계 원본과 보고서의 분석 대상 또는 지침이 다릅니다.")
    return doc


def reader_counts(report, stage):
    c = Counter()
    for name, table, allowed in (
        ("code_review", "checklist", {"problem", "clear", "not_tried"}),
        ("conformance", "promises", {"met", "missing", "partial", "different", "not_tried"}),
    ):
        doc = stage(name)
        receipts = doc or {}
        sessions = {(item, s.get("role")) for s in receipts.get("conversations", [])
                    if not s.get("discarded") and s.get("messages") for item in s.get("share", [])}
        field = "checklist_id" if name == "code_review" else "promise_id"
        merged = {item[field]: item for item in receipts.get("result", {}).get("checks", [])}
        flagged = {"problem", "different", "missing", "partial"}
        subjects = {row["id"]: row for row in report["analysis"][table]}
        votes = {i: {} for i in subjects}
        for v in receipts.get("independent_reviews", []):
            subject, role = v["subject"], v["role"]
            require(role in ("trace", "counterexample") and subject in subjects
                    and (subject, role) in sessions and role not in votes[subject] and v["result"] in allowed, "독립 검토의 대상, 역할 또는 제출 결과가 다릅니다.")
            votes[subject][role] = v
        for subject, row in subjects.items():
            result = row["code_review"]["errors"] if name == "code_review" else row
            # Some linked promises in a PR are visible even though not assigned.
            if (report.get("pull_request") and name == "conformance" and not votes[subject]
                    and result["result"] == "not_tried" and row.get("finding_ids")
                    and not any(row.get(k) for k in ("commands", "locations", "searched", "note"))):
                c["uncertain_scope"] += 1
                continue
            c["subjects"] += 1
            if doc is None:
                c["missing_records"] += 1
                continue
            values = [v["result"] for v in votes[subject].values()]
            if len(values) != 2:
                c["missing_pairs"] += 1
                continue
            c["paired"] += 1
            if "not_tried" not in values:
                c["both_checked"] += 1
                c["disagreements"] += values[0] != values[1]
            raised = [v for v in votes[subject].values() if v["result"] in flagged]
            if len(raised) == 1:
                c["single_flags"] += 1
                kept = merged.get(subject, {})
                linked = set(raised[0].get("problem_ids", [])) <= set(kept.get("problem_ids", []))
                if result["result"] in flagged and kept.get("result") in flagged and linked:
                    c["preserved_flags"] += 1
    return c


def reader_summary(c):
    data = {k: c[k] for k in ("subjects", "paired", "both_checked", "disagreements", "single_flags",
                              "preserved_flags", "missing_pairs", "missing_records", "uncertain_scope")}
    if not c["subjects"] or c["subjects"] == c["missing_records"]:
        data["status"] = "unmeasured"
    elif c["missing_records"] or c["uncertain_scope"]:
        data["status"] = "partial"
    else:
        data["status"] = "measured"
    return data


def original_pair(trial, finding, commands, artifacts, stage, stores):
    """A card may link a condition from a merged issue via its original JSON pointer."""
    if not stores:
        return None
    name = commands[trial["normal"]]["stage"]
    doc = stage(name)
    if doc is None:
        return None
    keys = ("condition", "control", "expected", "control_expected", "actual", "control_actual", "normal", "experiment")
    condition = " ".join(trial["condition"].split())
    subjects = set()
    if any(" ".join(row["statement"].split()) == condition for row in finding["conditions"]):
        subjects.add(finding["problem"]["id"])
    unresolved = False
    for e in finding["evidence"]:
        match = re.fullmatch(r"/result/problems/([0-9]+)", e.get("json_pointer", ""))
        if not match:
            continue
        artifact = artifacts.get(e.get("artifact_id"), {})
        task = artifact.get("task_key") or ""
        if not task.startswith("stage.") or artifact.get("media_type") != "application/vnd.codeye.analysis-stage+json":
            return False
        source = stage(task.removeprefix("stage."))
        if source is None:
            unresolved = True
            continue
        problems = source["result"].get("problems", [])
        pos = int(match[1])
        if pos >= len(problems):
            return False
        if " ".join(problems[pos]["condition"].split()) == condition:
            subjects.add(problems[pos]["id"])
    matches = [(s["number"], q) for s in doc["conversations"] if not s.get("discarded")
               for q in s.get("trials", []) if all(trial[k] == q.get(k) for k in keys)]
    if not matches:
        return False
    raw = {c["id"]: c for c in doc["commands"]}
    missing = False
    for key, field in (("normal", "control_actual"), ("experiment", "actual")):
        command = trial[key]
        art = artifacts[commands[command]["output"]["artifact_id"]]
        saved = raw.get(command, {})
        if (saved.get("output", {}).get("sha256") != art["sha256"] or saved.get("state") != "exited"
                or saved.get("exit_code") != 0 or art.get("task_key") != "stage." + name):
            return False
        matches = [(i, q) for i, q in matches if saved["conversation"] == i
                   and int(command.removeprefix("C")) > q.get("commands_at_plan", 0)
                   and datetime.fromisoformat(saved["started_at"]) >= datetime.fromisoformat(q["planned_at"])]
        output = stored_bytes(art["sha256"], stores)
        if output is None:
            missing = True
        elif trial[field].encode("utf-8") not in (line.strip() for line in output.splitlines()):
            return False
    if not matches:
        return False
    if not any(q["problem_id"] in subjects for _, q in matches):
        return None if unresolved else False
    return None if missing else True


def paired_results(report, findings, shown, commands, artifacts, phases, stores):
    """Compare the two views with the structured decisions, never the editor's prose."""
    @cache
    def stage(name):
        return stage_record(report, name, stores)

    c = reader_counts(report, stage)
    a = report["analysis"]
    x = a.get("assessment")
    if x is None:
        require(report["builder"]["version"] == "45", "교차 검토 보고서의 요약·상세 기록이 없습니다.")
        return c
    require(x["phases"] == phases, "여섯 단계의 상태가 세부 기록과 다릅니다.")
    cases = unique([(item["finding_id"], item) for item in x["cases"]])
    urgent = {fid for fid in shown if findings[fid]["severity"] in ("critical", "high")}
    urgent.update(p["finding_id"] for p in a["priorities"] if p["finding_id"] in shown)
    urgent = {fid for fid in urgent if findings[fid]["problem"]["result_item"] != "improvement"}
    confirmed = {fid for fid in shown if findings[fid]["problem"].get("verdict") in ("confirmed_by_code", "reproduced")}
    actions, pending = set(x["actions"]), set(x["investigate"])
    c["major"] = len(urgent)
    c["major_missing"] = len(urgent - ((actions | pending) & cases.keys()))
    c["invalid"] += len((cases.keys() ^ shown) | (actions - confirmed) | (pending - (shown - confirmed))
                        | (set(x["sources"]) - confirmed) | ((actions | pending) - urgent))
    c["invalid"] += len(x["actions"]) + len(x["investigate"]) - len(actions | pending)
    for fid in shown:
        row = findings[fid]
        case = cases.get(fid, {})
        if "text" in case:
            c["invalid"] += case["text"]["evidence_id"] not in {e["id"] for e in row["evidence"]}
        p = row["problem"]
        proof = False
        for trial in case.get("trials", []):
            pair = trial.get("normal"), trial.get("experiment")
            if not any(pair):
                continue
            first, second = (commands.get(k, {}) for k in pair)
            if (pair[0] == pair[1] or first.get("stage") not in ("test", "app", "load")
                    or first.get("stage") != second.get("stage")
                    or any(q.get("state") != "exited" or q.get("exit_code") != 0
                           or q.get("output", {}).get("artifact_id") not in artifacts for q in (first, second))):
                c["invalid"] += 1
                continue
            c["observed_trials"] += 1
            if not report["export"]["include_code"]:
                continue
            c["visible_trials"] += 1
            verified = original_pair(trial, row, commands, artifacts, stage, stores)
            if verified is False:
                c["invalid"] += 1
                c["conflicting_trials"] += 1
                continue
            c["checked_trials"] += verified is True
            if (trial["actual"] != trial["expected"] and trial["control_actual"] == trial["control_expected"]
                    and set(pair) <= set(p.get("commands", []))):
                proof = True
        if p.get("verdict") == "reproduced" and p.get("earlier", {}).get("state") not in ("kept", "not_checked"):
            c["paired_reproductions"] += 1
            if not report["export"]["include_code"]:
                c["withheld"] += 1
            elif not proof:
                c["missing_control"] += 1
    return c

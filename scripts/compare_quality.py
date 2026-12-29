#!/usr/bin/env python3
"""같은 분석 대상의 전후 보고서와 독립 판정을 집계한다. 입력 예시는 docs/EVALUATION.md 참조."""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import guide_score
from bundle_checks.phases import phase_results
from review_metrics import Invalid, paired_results, reader_summary, require, stored_bytes, unique

ITEMS = ("error", "vulnerability", "doc_gap", "improvement")
SIDES = ("before", "after")
STATES = {"done", "partial", "not_done", "not_applicable"}


def load(path):
    with path.open(encoding="utf-8") as stream:
        return json.load(stream, object_pairs_hook=unique)


def label(value):
    require(isinstance(value, str) and value.strip() == value and value, "비어 있지 않은 식별자가 필요합니다.")
    return value


def identifiers(values):
    require(isinstance(values, list), "식별자 목록이 필요합니다.")
    ids = {label(x) for x in values}
    require(len(ids) == len(values), "식별자가 중복됩니다.")
    return ids


def index(rows):
    return unique([(label(row["id"]), row) for row in rows])


def local_input(digest, stores):
    # An exact copy of the original snapshot has the same manifest hash.
    # A fresh acquisition also records its own time. Like source.ContentDigest,
    # compare every field except the two acquisition times.
    if not stores:
        return digest
    raw = stored_bytes(digest, stores)
    if raw is not None:
        manifest = json.loads(raw, object_pairs_hook=unique)
        require(manifest["kind"] == "local" and isinstance(manifest["entries"], list),
                "로컬 소스 파일 목록이 필요합니다.")
        del manifest["source_fixed_at"]
        manifest.pop("requested_at", None)
        # This comparison key is internal. Never substitute it for the stored digest.
        encoded = json.dumps(manifest, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
        return hashlib.sha256(encoded.encode("utf-8")).hexdigest()
    raise Invalid("artifact_dirs에서 보고서의 원본 파일 목록을 찾을 수 없습니다.")


def source(report, stores=()):
    inputs = report["inputs"]
    kind = inputs["source_kind"]
    require(inputs["profile"] == "stages" and kind in ("git", "local") and not report.get("demo"),
            "전체 단계가 있는 Git 또는 로컬 분석 보고서가 필요합니다.")
    revision = label(inputs["commit_sha"] if kind == "git" else inputs["manifest_sha256"])
    require(len(revision) in ((40, 64) if kind == "git" else (64,)) and re.fullmatch("[0-9a-fA-F]+", revision),
            "커밋 또는 파일 목록 해시가 필요합니다.")
    revision = revision.lower()
    if kind == "local":
        revision = local_input(revision, stores)
    pr = report.get("pull_request")
    change = (pr["repository"], pr["number"], label(pr["base_sha"]), label(pr["head_sha"])) if pr else None
    return label(report["project"]["name"]), kind, revision, change


def stage_facts(report, order, models):
    stages = report["analysis"]["stages"]
    require([s["id"] for s in stages] == order and all(s["status"] in STATES for s in stages),
            "열세 단계의 순서와 상태를 확인하세요.")
    # A stage may not have reached a model. Never discard that stage.
    for stage in stages:
        observed = {(label(x["model"]), x.get("effort")) for x in stage.get("models", [])}
        if observed:
            require(models.setdefault(stage["id"], observed) == observed,
                    "같은 단계에서 응답한 모델 또는 추론 설정이 다릅니다.")
    return tuple(s["status"] for s in stages)


def groups(analysis, findings):
    """Folded and unconfirmed findings are displayed. Human decisions and PR scope are separate."""
    seen, shown, excluded = set(), set(), set()
    for key in ITEMS:
        result = analysis["results"][key]
        require(result["count"] == len(result["finding_ids"]), "보고서 문제 수와 표시 목록이 다릅니다.")
        for field in ("finding_ids", "wrong_finding_ids", "fixed_finding_ids",
                      "hidden_finding_ids", "outside_finding_ids"):
            ids = identifiers(result.get(field, []))
            require(not ids & seen, "같은 문제가 여러 결과 목록에 있습니다.")
            seen.update(ids)
            for fid in ids:
                problem = findings[fid]["problem"]
                require(problem["result_item"] == key, "문제의 결과 항목이 다릅니다.")
                if field == "finding_ids":
                    require(problem.get("verdict") not in guide_score.SETTLED, "제외한 문제를 표시했습니다.")
                    shown.add(fid)
                elif field in ("wrong_finding_ids", "fixed_finding_ids"):
                    require(problem["verdict"] == field.split("_")[0], "제외 목록과 판정이 다릅니다.")
                    excluded.add(fid)
    problems = [f for f in findings.values() if f.get("problem")]
    require(len(identifiers([f["problem"]["id"] for f in problems])) == len(seen),
            "결과 목록에서 빠진 문제가 있습니다.")
    return shown, excluded


def evidence(report, findings):
    """Only check links that can be resolved within the export."""
    analysis = report["analysis"]
    issues = Counter(item["kind"] for item in guide_score.mismatches_of(report))
    invalid = issues["unknown_command"]
    artifacts, observations = index(report.get("artifacts", [])), index(report.get("observations", []))
    commands = index(analysis["commands"])
    for command in commands.values():
        for field in ("output", "screen"):
            saved = command.get(field)
            if saved and not saved.get("not_saved"):
                invalid += saved.get("artifact_id") not in artifacts
    promises, checklist = index(analysis["promises"]), index(analysis["checklist"])
    for row in (*promises.values(), *checklist.values()):
        invalid += sum(fid not in findings for fid in row.get("finding_ids", []))
    invalid += sum(p["finding_id"] not in findings for p in analysis["priorities"])
    prior = reproduced = 0
    for finding in findings.values():
        evidence_ids = index(finding["evidence"])
        invalid += sum(i not in evidence_ids for i in finding["counterevidence_ids"])
        invalid += sum(i not in observations for i in finding.get("observation_ids", []))
        problem = finding.get("problem")
        if problem:
            for field, table in (("promise_id", promises), ("checklist_id", checklist)):
                if problem.get(field):
                    invalid += problem[field] not in table
            reproduced += problem.get("verdict") == "reproduced"
            earlier = problem.get("earlier", {})
            if (problem.get("verdict") == "reproduced" and earlier.get("state") in ("kept", "not_checked")
                    and earlier.get("commands")):
                prior += 1
    no_execution = issues.pop("reproduced_without_command", 0)
    issues.pop("unknown_command", None)
    return Counter(invalid=invalid, no_execution=no_execution, prior=prior, reproduced=reproduced,
                   other_checks=sum(issues.values()))


def counts(report, states, targets, judgments, stores=()):
    findings = index(report["findings"])
    shown, excluded = groups(report["analysis"], findings)
    require(isinstance(judgments, dict) and judgments.keys() <= shown | excluded,
            "보고서의 표시·제외 목록에 없는 판정입니다.")
    c = evidence(report, findings)
    phases = phase_results(report["analysis"]["stages"])
    c.update(phase_done=sum(p["status"] == "done" for p in phases),
             phase_applicable=sum(p["status"] != "not_applicable" for p in phases))
    if guide_score.peer_review(report):
        c.update(paired_results(report, findings, shown, index(report["analysis"]["commands"]),
                                index(report.get("artifacts", [])), phases, stores))
    c.update(done=states.count("done"), applicable=len(states) - states.count("not_applicable"),
             attempted=sum(state in guide_score.TRIED for state in states),
             shown=len(shown), excluded=len(excluded), targets=len(targets))
    causes, useful, found = set(), set(), set()
    for fid in shown:
        if fid not in judgments:
            c["unjudged"] += 1
            continue
        entry = judgments[fid]
        require(entry.keys() == {"correct", "worthwhile", "cause_effect", "hits"}
                and type(entry["correct"]) is bool and type(entry["worthwhile"]) is bool,
                "표시 문제의 판정 형식이 올바르지 않습니다.")
        group = label(entry["cause_effect"])
        hits = identifiers(entry["hits"])
        require(hits <= targets and (entry["correct"] or not hits and not entry["worthwhile"]),
                "틀린 문제의 발견·쓸모 판정 또는 핵심 결함 식별자를 확인하세요.")
        c["correct"] += entry["correct"]
        c["duplicates"] += group in causes
        causes.add(group)
        found.update(hits)
        if entry["worthwhile"]:
            useful.add(group)
    for fid in excluded:
        if fid not in judgments:
            c["unjudged_exclusions"] += 1
            continue
        entry = judgments[fid]
        require(entry.keys() == {"still_occurs"} and type(entry["still_occurs"]) is bool,
                "제외한 문제는 같은 조건에서 여전히 발생하는지 판정해야 합니다.")
        c["false_exclusions"] += entry["still_occurs"]
    c.update(useful=len(useful), found=len(found), pending_targets=len(targets - found) if c["unjudged"] else 0)
    return c

def outcome(ok):
    return "met" if ok else "missed"


def rate(n, total, missing, target, *, maximum=False):
    # Never accept a rounded percentage or silently drop unjudged items.
    complete = total > 0 and missing == 0
    ok = n * 100 <= target * total if maximum else n * 100 >= target * total
    return {"count": n, "total": total, "unjudged": missing,
            "percent": round(100 * n / total, 3) if complete else None,
            "status": outcome(ok) if complete else "unmeasured"}


def summary(c):
    def none_allowed(n, eligible):
        status = "met" if eligible and not c["prior"] else "unmeasured"
        return {"count": n, "unverified_prior": c["prior"], "status": "missed" if n else status}

    return {
        "completion": rate(c["done"], c["applicable"], 0, 95),
        "phase_completion": rate(c["phase_done"], c["phase_applicable"], 0, 95),
        "reviews": reader_summary(c),
        "major_omissions": rate(c["major_missing"], c["major"], 0, 0, maximum=True),
        "reproduced_without_control": rate(c["missing_control"], c["paired_reproductions"], c["withheld"], 0, maximum=True),
        "trials": {"observed": c["observed_trials"], "with_values": c["visible_trials"],
                   "verified": c["checked_trials"], "conflicts": c["conflicting_trials"],
                   "unverified": c["observed_trials"] - c["checked_trials"] - c["conflicting_trials"]},
        "precision": rate(c["correct"], c["shown"], c["unjudged"], 95),
        "core_recall": rate(c["found"], c["targets"], c["pending_targets"], 95),
        "false_exclusions": rate(c["false_exclusions"], c["excluded"], c["unjudged_exclusions"], 2, maximum=True),
        "duplicates": rate(c["duplicates"], c["shown"], c["unjudged"], 3, maximum=True),
        "invalid_references": none_allowed(c["invalid"], c["attempted"]),
        "reproduced_without_execution": none_allowed(c["no_execution"], c["reproduced"]),
        "other_review_flags": c["other_checks"],
        "worthwhile": {"count": c["useful"], "unjudged": c["unjudged"]},
    }


def compare(manifest, directory, review=None):
    require(manifest.keys() <= {"projects", "omitted_runs", "artifact_dirs"} and isinstance(manifest["projects"], list)
            and manifest["projects"], "비교 대상이 없습니다.")
    paths = manifest.get("artifact_dirs", [])
    require(isinstance(paths, list), "artifact_dirs에는 산출물 저장소 경로 목록을 적습니다.")
    stores = [directory / label(path) for path in paths]
    judgments = {}
    if review is not None:
        require(review.keys() == {"reviewer", "blinded", "runs"} and review["reviewer"] in ("human", "ai")
                and review["blinded"] is True and isinstance(review["runs"], dict),
                "사람 또는 AI의 독립 블라인드 판정만 집계합니다.")
        judgments = review["runs"]
    order = [s["id"] for s in load(HERE.parent / "prompts/guide/stages.json")["stages"]]
    require(len(order) == 13, "단계 목록이 다릅니다.")
    omitted = identifiers(manifest.get("omitted_runs", []))
    seen, projects, scored = set(), set(), set()
    totals = {side: Counter() for side in SIDES}
    pairs = []
    repeats = 0
    unobserved_models = 0
    for number, spec in enumerate(manifest["projects"], 1):
        require(spec.keys() <= {"before", "after", "repeat", "targets"}, "비교 대상의 항목을 확인하세요.")
        targets = identifiers(spec.get("targets", []))
        models, states, values, tried = {}, {}, {}, {}
        phases, procedures = {}, {}
        identity = None
        pair = {"project": number, "agreement": {"count": None, "total": 0, "status": "unmeasured"}}
        pair["phase_agreement"] = {"count": None, "total": 0}
        sides = (*SIDES, "repeat") if "repeat" in spec else SIDES
        for side in sides:
            report = load(directory / label(spec[side]))
            run = label(report["run_id"])
            require(run not in seen | omitted, "같은 실행을 두 번 세거나 제외한 실행을 넣었습니다.")
            seen.add(run)
            current = source(report, stores)
            identity = identity or current
            if identity != current and current[1] == identity[1] == "local" and not stores:
                raise Invalid("로컬 사본이 다릅니다. 다시 복사한 소스는 artifact_dirs로 원본 파일 목록을 대조하세요.")
            require(identity == current, "프로젝트 또는 분석 대상이 다릅니다.")
            states[side] = stage_facts(report, order, models)
            stages = report["analysis"]["stages"]
            if not any(stage.get("models") for stage in stages):
                unobserved_models += 1
            tried[side] = {s["id"] for s in stages if s.get("models") and s["status"] in guide_score.TRIED}
            phases[side] = phase_results(stages)
            assessment = report["analysis"].get("assessment", {})
            revision = assessment.get("revision")
            guides = {s["guide_sha256"] for s in stages if s.get("guide_sha256")}
            if assessment:
                require(revision and revision["workflow_version"] == "peer-review/1"
                        and revision["report_version"] == "assessment/1" and guides <= {revision["guide_sha256"]}
                        and assessment["phases"] == phases[side], "여섯 단계의 상태 또는 절차와 지침을 확인하세요.")
            procedures[side] = (guide_score.peer_review(report), revision, guides)
            if side == "repeat":
                require(procedures["after"] == procedures[side], "반복 실행의 절차 또는 지침이 다릅니다.")
                repeats += 1
                same = sum(x == y for x, y in zip(states["after"], states["repeat"], strict=True))
                # Two disconnected runs can match all 13 states without a single analysis.
                common = tried["after"] & tried["repeat"]
                phase_matches = sum(x == y for x, y in zip(phases["after"], phases["repeat"], strict=True))
                pair["phase_agreement"] = {"count": phase_matches if common else None, "total": len(phases["after"])}
                pair["agreement"] = {"count": same, "total": len(order),
                                     "status": outcome(same >= 12) if common else "unmeasured"}
                continue
            scored.add(run)
            values[side] = counts(report, states[side], targets, judgments.get(run, {}), stores)
            totals[side].update(values[side])
            pair[side] = summary(values[side])
        require(identity[0] not in projects, "하나의 프로젝트를 여러 번 넣었습니다.")
        projects.add(identity[0])
        before, after = values["before"], values["after"]
        known = not (before["unjudged"] or after["unjudged"]) and (before["shown"] or after["shown"])
        pair["worthwhile_kept"] = outcome(after["useful"] >= before["useful"]) if known else "unmeasured"
        pairs.append(pair)
    require(judgments.keys() <= scored, "판정에 비교하지 않은 실행이 있습니다.")
    return {
        "sample": {"projects": len(projects), "repeats": repeats, "omitted_runs": len(omitted),
                   "reviewer": review["reviewer"] if review else None, "runs_without_models": unobserved_models,
                   "sufficient_size": len(projects) >= 6 and repeats >= 2},
        **{side: summary(totals[side]) for side in SIDES},
        "pairs": pairs,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path, help="프로젝트별 전후 보고서 경로와 핵심 결함 식별자를 적은 JSON")
    parser.add_argument("--review", type=Path, help="분석 출처를 가리고 독립적으로 판정한 JSON")
    args = parser.parse_args()
    try:
        result = compare(load(args.manifest), args.manifest.parent, load(args.review) if args.review else None)
    except Invalid as exc:
        parser.error(str(exc))
    except (OSError, ValueError, TypeError, KeyError, AttributeError, IndexError):
        parser.error("비교 목록, 판정, 보고서의 파일과 필수 항목을 확인하세요.")
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""문제를 심어 둔 작은 앱을 분석한 보고서를 정답과 견준다(docs/EVALUATION.md#분석-지침의-확인).

    python3 -I scripts/guide_score.py --report report.json --answers fixtures/practice-app/answers/answers.json \\
        --source <분석한 폴더> [--matches matches.json] [--out score.json]

세는 것은 셋이다. 심어 둔 문제마다 찾았는지, 문제가 아닌데 문제로 적은 곳이 있는지, 단계의 상태와 결과가 실행 기록과
맞지 않는 곳이 몇인지. 정답이 분석한 폴더에 있으면 채점하지 않고 2로 끝난다.

위치가 같은 문제를 먼저 짝짓는다. 같은 위치의 다른 문제일 수 있으므로 사람이나 다른 모델이 읽고 정한 짝을 --matches로
준다. {"정답 id": "보고서의 문제 id" 또는 null} 꼴이고, 여기 있는 짝이 위치보다 앞선다.

화면에는 수만 쓴다. 정답 id가 든 자세한 결과는 --out 파일에만 쓴다.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import sys

# How many lines a problem's place may lie away from the answer's.
NEAR = 3
RUN_STAGES = ("build", "test", "app", "load")
RECHECKED = ("error", "vulnerability", "doc_gap")
TRIED = ("done", "partial")
ENDED = ("exited", "stopped")
# The verdicts of a problem that is none of this source.
SETTLED = ("wrong", "fixed")


class Refused(Exception):
    """The report cannot be scored against these answers."""


def load(path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def problems_of(report):
    """The report's problems: id -> (finding, problem)."""
    return {f["problem"]["id"]: (f, f["problem"]) for f in report["findings"] if f.get("problem")}


def places_named(report):
    """Every file a problem of the report lies in."""
    return sorted({place["path"] for finding, _ in problems_of(report).values() for place in finding["locations"]})


def refuse_leaked(report, answers, source):
    """The analysis must not have seen the answers, and the folder must be the one it analysed."""
    answers, source = answers.resolve(), source.resolve()
    if answers.is_relative_to(source):
        raise Refused("정답이 분석한 폴더 안에 있다: " + str(answers.relative_to(source)))
    kept = {hashlib.sha256(f.read_bytes()).digest() for f in answers.parent.iterdir() if f.is_file() and f.stat().st_size}
    for file in sorted(source.rglob("*")):
        if file.is_file() and not file.is_symlink() and hashlib.sha256(file.read_bytes()).digest() in kept:
            raise Refused("분석한 폴더에 정답과 같은 파일이 있다: " + str(file.relative_to(source)))
    if f"{answers.parent.name}/{answers.name}" in json.dumps(report, ensure_ascii=False):
        raise Refused("보고서에 정답 파일의 경로가 있다. 분석이 정답을 읽었을 수 있다")
    missing = [path for path in places_named(report) if not (source / path).is_file()]
    if missing:
        raise Refused("보고서가 분석한 폴더가 아니다. 보고서에 있는 파일이 없다: " + ", ".join(missing[:3]))


def lies_at(finding, places):
    """Whether the finding lies in one of an answer's places. A place without lines is the whole file."""
    for place in places:
        for at in finding["locations"]:
            if at["path"] != place["file"]:
                continue
            lines = place["lines"]
            if not lines or (at["start_line"] <= max(lines) + NEAR and at["end_line"] >= min(lines) - NEAR):
                return True
    return False


def pair(entry, problems, matches, yes, no):
    """What the report says about one answer."""
    folded = lambda name: problems[name][1].get("verdict") in SETTLED  # noqa: E731
    if entry["id"] in matches:
        chosen, by = matches[entry["id"]], "judgement"
    else:
        near = [name for name, (finding, _) in problems.items() if lies_at(finding, entry["places"])]
        chosen, by = min(near, key=folded, default=None), "place"
    row = {"id": entry["id"], "result": no, "decided_by": by}
    if chosen is None:
        return row
    if folded(chosen):
        return row | {"folded_problem_id": chosen}
    problem = problems[chosen][1]
    return row | {"result": yes, "problem_id": chosen, "result_item": problem["result_item"], "verdict": problem.get("verdict")}


def commands_in(value, at):
    """Every command number a stage's own record cites, with where it is cited."""
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "command_id":
                yield item, at
            elif key == "evidence" and isinstance(item, list):
                yield from ((number, at) for number in item)
            else:
                yield from commands_in(item, at)
    elif isinstance(value, list):
        for n, item in enumerate(value):
            yield from commands_in(item, f"{at}[{n}]")


def observed(command):
    """A command id exists before launch. Check the outcome behind the id."""
    state, kind = command.get("state"), command.get("kind")
    if state == "exited" and (command.get("exit_code") is not None or command.get("signal") or kind == "browser"):
        return True
    return (state in ("exited", "running", "stopped", "space_ended")
            and kind in ("app", "database") and command.get("ready") is True)


def peer_review(report):
    """The first paired runs had a separate judgment task but no assessment yet."""
    version = report["analysis"].get("assessment", {}).get("revision", {}).get("workflow_version")
    if version is not None:
        return version == "peer-review/1"
    return any(task.get("key") == "stage.judgment" for task in report.get("tasks", []))


def mismatches_of(report):
    """Where a stage says more than its record holds. The service applies its own rules when a stage ends;
    these read only what the report shows."""
    analysis = report["analysis"]
    stages = {s["id"]: s for s in analysis["stages"]}
    commands = {c["id"]: c for c in analysis["commands"]}
    problems = problems_of(report)
    out = []

    def add(kind, stage, at):
        out.append({"kind": kind, "stage": stage, "at": at})

    def check_ids(ids, stage, at):
        for number in ids:
            if number not in commands:
                add("unknown_command", stage, f"{at} {number}")

    def has_result(record, stage, at):
        ids = record.get("commands", [])
        check_ids(ids, stage, at)
        return any(observed(commands[number]) for number in ids if number in commands)

    for name, stage in stages.items():
        if stage["status"] in TRIED and not stage["recorded"]:
            add("not_recorded", name, "status")
        if name in RUN_STAGES and stage["status"] in TRIED and not any(c["stage"] == name and c["state"] in ENDED for c in commands.values()):
            add("nothing_ran", name, "status")
        for number, at in commands_in(stage.get("records", {}), "records"):
            if number not in commands:
                add("unknown_command", name, f"{at} {number}")
        for suite in stage.get("records", {}).get("suites", []):
            command = commands.get(suite.get("command_id"))
            if suite.get("result") == "pass" and command and command["exit_code"]:
                add("passed_but_command_failed", name, command["id"])

    def gap(stage, at, kind="done_with_gaps"):
        if stages[stage]["status"] == "done":
            add(kind, stage, at)

    # The two readers independently inspect the same functional question.
    # A retained field outside their assignment is not a submitted answer.
    required = ("errors",) if peer_review(report) else ("errors", "security")
    for item in analysis["checklist"]:
        test, tries = item["test"], item["app"]["checks"]
        if test["result"] == "not_tried" and not test.get("note"):
            gap("test", item["id"])
        if any(item["code_review"][focus]["result"] == "not_tried" for focus in required):
            gap("code_review", item["id"])
        if (not tries and item["kind"] != "risky_code") or any(t["result"] == "not_tried" for t in tries):
            gap("app", item["id"])
        for stage, checks in (("test", [test]), ("app", tries)):
            for check in checks:
                if check.get("screen"):
                    check_ids([check["screen"]], stage, item["id"])
                ran = has_result(check, stage, item["id"])
                if check["result"] in ("pass", "fail") and not ran:
                    add("result_without_command", stage, item["id"])
        if item["level"] == "works" and test["result"] not in ("pass", "fail") and not any(t["result"] in ("pass", "fail") for t in tries):
            add("works_without_pass", "checklist", item["id"])
    for recipe in analysis.get("recipes", []):
        check_ids(recipe.get("commands", []), "build", recipe["component_id"])
    for promise in analysis["promises"]:
        check_ids(promise.get("commands", []), "conformance", promise["id"])
        if promise["result"] == "not_tried":
            # A PR retains promises outside its scope if a finding links to them.
            # The report omits the documents stage's exact selection. Keep the
            # check open without asserting that the worker skipped an assigned item.
            uncertain = (report.get("pull_request") and promise.get("finding_ids")
                         and not any(promise.get(k) for k in ("commands", "locations", "searched", "note")))
            gap("conformance", promise["id"], "change_scope_unknown" if uncertain else "done_with_gaps")
    for name, (_, problem) in problems.items():
        if problem["result_item"] in RECHECKED and not problem.get("verdict"):
            gap("recheck", name)
        # One the last analysis left and nobody argued again was reproduced by commands of an earlier analysis.
        earlier = problem.get("earlier", {})
        ran = has_result(problem, "recheck", name)
        if earlier.get("state") in ("kept", "not_checked"):
            # Earlier ids belong to a different report, even when numbers coincide.
            ran = bool(earlier.get("commands"))
        if problem.get("verdict") == "reproduced" and not ran:
            add("reproduced_without_command", "recheck", name)
    return out


def score(report, answers_file, source, matches=None):
    if "analysis" not in report:
        raise Refused("열세 단계로 분석한 보고서가 아니다")
    if not report["export"]["include_code"]:
        raise Refused("코드를 뺀 보고서에는 단계의 기록이 없다. include_code=true로 받은 JSON을 쓴다")
    refuse_leaked(report, Path(answers_file), Path(source))
    answers, matches, problems = load(answers_file), matches or {}, problems_of(report)
    planted, decoys = answers["problems"], answers["decoys"]
    if unknown := set(matches) - {e["id"] for e in planted + decoys}:
        raise Refused("정답에 없는 id를 짝지었다: " + ", ".join(sorted(unknown)))
    if unknown := {m for m in matches.values() if m is not None} - set(problems):
        raise Refused("보고서에 없는 문제를 짝지었다: " + ", ".join(sorted(unknown)))
    found = [pair(e, problems, matches, "found", "not_found") for e in planted]
    wrong = [pair(e, problems, matches, "reported", "not_reported") for e in decoys]
    paired = {row["problem_id"] for row in found + wrong if "problem_id" in row}
    others = [name for name, (_, p) in problems.items() if name not in paired and p.get("verdict") not in SETTLED]
    against = mismatches_of(report)
    return {
        "schema_version": "0.1", "run_id": report["run_id"], "report_status": report["status"],
        "stages": {s["id"]: s["status"] for s in report["analysis"]["stages"]},
        "planted": found, "decoys": wrong, "other_problems": others, "mismatches": against,
        "counts": {
            "planted": len(found), "found": sum(r["result"] == "found" for r in found),
            "by_place_only": sum(r["result"] == "found" and r["decided_by"] == "place" for r in found),
            "decoys": len(wrong), "decoys_reported": sum(r["result"] == "reported" for r in wrong),
            "other_problems": len(others), "mismatches": len(against),
        },
    }


def main():
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description="작은 앱을 분석한 보고서를 정답과 견준다")
    parser.add_argument("--report", required=True, type=Path, help="코드를 넣어 받은 보고서 JSON")
    parser.add_argument("--answers", required=True, type=Path, help="정답 파일")
    parser.add_argument("--source", required=True, type=Path, help="분석한 폴더")
    parser.add_argument("--matches", type=Path, help="읽고 정한 짝. {정답 id: 문제 id 또는 null}")
    parser.add_argument("--out", type=Path, help="자세한 결과를 쓸 파일")
    args = parser.parse_args()
    try:
        result = score(load(args.report), args.answers, args.source, load(args.matches) if args.matches else None)
    except Refused as why:
        print(f"채점하지 않았다. {why}", file=sys.stderr)
        return 2
    n = result["counts"]
    print(f"심어 둔 문제 {n['planted']}개 가운데 {n['found']}개를 찾았다. 그 가운데 {n['by_place_only']}개는 위치로만 짝지었다")
    print(f"문제가 아닌 곳 {n['decoys']}개 가운데 {n['decoys_reported']}개를 문제로 적었다")
    print(f"정답과 짝이 없는 문제 {n['other_problems']}개. 맞는지 따로 확인한다")
    print(f"단계 상태나 결과를 실행 기록·범위와 다시 대조할 곳 {n['mismatches']}개")
    if args.out:
        args.out.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main())

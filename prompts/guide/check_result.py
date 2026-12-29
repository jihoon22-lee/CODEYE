#!/usr/bin/env python3
"""분석 결과 파일을 검사한다. 표준 라이브러리만 쓴다.

    python3 prompts/guide/check_result.py analysis-result.json
    python3 prompts/guide/check_result.py analysis-result.json --commands commands.jsonl
    python3 prompts/guide/check_result.py analysis-result.json --earlier last/analysis-result.json
    python3 prompts/guide/check_result.py --self-test

틀린 곳마다 한 줄을 쓰고 1로 끝난다. 틀린 곳이 없으면 요약을 쓰고 0으로 끝난다.
"""
import argparse
import copy
import json
import math
import re
import sys
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parents[2]
SCHEMA = HERE / "schemas" / "analysis-result.schema.json"
GUIDE = HERE / "prompts" / "guide"
EXAMPLE = HERE / "examples" / "analysis-result.json"

SEVERITIES = ("critical", "high", "medium", "low")
# 얼마나 자주 생기는지. 적지 않은 기록은 생긴다고 아는 것의 뒤에 둔다.
OCCURS = ("usual", "sometimes", None, "rare", "none")
# 문제를 끝내는 판정. 이것으로 끝난 문제는 다음 분석에 남지 않고 먼저 볼 문제가 아니다.
ENDED = {"wrong": "틀림", "fixed": "고쳐짐"}
RUN_STAGES = ("build", "test", "app", "load")
# 구성 요소의 종류가 정하는, 반드시 해당하는 단계
MUST_APPLY = {
    "web_app": ("build", "test", "app"),
    "api_server": ("build", "test", "app", "load"),
    "cli": ("build", "test", "app"),
    "library": ("build", "test", "app"),
    "desktop_app": ("build", "test", "app"),
    "worker": ("build", "test"),
}

ANNOTATIONS = {"$schema", "$id", "$defs", "title", "description"}
CHECKED = {
    "$ref", "type", "const", "enum", "required", "properties", "additionalProperties", "items",
    "minItems", "maxItems", "uniqueItems", "pattern", "minimum", "allOf", "anyOf", "if", "then",
}


# --- 파일 읽기 --------------------------------------------------------------

def load_json(text):
    """JSON을 읽는다. 같은 필드가 두 번 있거나 수가 아닌 수(NaN, Infinity)가 있으면 거절한다."""
    def finite(word):
        value = float(word)
        if not math.isfinite(value):
            raise ValueError(f"쓸 수 없는 수 {word}")
        return value

    def once(pairs):
        for name, count in Counter(name for name, _ in pairs).items():
            if count > 1:
                raise ValueError(f"같은 필드가 {count}번 있다: {name}")
        return dict(pairs)

    return json.loads(text, parse_float=finite, parse_constant=finite, object_pairs_hook=once)


# --- 결과 양식 -------------------------------------------------------------

def is_type(value, name):
    if name == "object":
        return isinstance(value, dict)
    if name == "array":
        return isinstance(value, list)
    if name == "string":
        return isinstance(value, str)
    if name == "boolean":
        return isinstance(value, bool)
    if name == "number":
        return isinstance(value, (int, float)) and not isinstance(value, bool)
    if name == "integer":
        return is_type(value, "number") and value == int(value)
    raise ValueError(f"모르는 type: {name}")


def same(a, b):
    return a == b and isinstance(a, bool) == isinstance(b, bool)


def show(value):
    text = json.dumps(value, ensure_ascii=False)
    return text if len(text) <= 60 else text[:57] + "..."


def walk(value, schema, root, at):
    """값이 schema에 맞지 않는 곳을 문장으로 돌려준다."""
    errors = []
    if "$ref" in schema:
        errors += walk(value, root["$defs"][schema["$ref"].removeprefix("#/$defs/")], root, at)
    if "type" in schema and not is_type(value, schema["type"]):
        return errors + [f"{at}: 값의 종류가 {schema['type']} 아님: {show(value)}"]
    if "const" in schema and not same(value, schema["const"]):
        errors.append(f"{at}: 정해진 값 {show(schema['const'])}만 쓴다")
    if "enum" in schema and not any(same(value, v) for v in schema["enum"]):
        errors.append(f"{at}: 쓸 수 없는 값 {show(value)}. 쓸 수 있는 값: {', '.join(map(str, schema['enum']))}")
    if isinstance(value, str) and "pattern" in schema and not re.search(schema["pattern"], value):
        errors.append(f"{at}: 모양이 틀린 값 {show(value)}. 규칙: {schema['pattern']}")
    if "minimum" in schema and is_type(value, "number") and value < schema["minimum"]:
        errors.append(f"{at}: {schema['minimum']}보다 작을 수 없다")
    if isinstance(value, dict):
        for name in schema.get("required", []):
            if name not in value:
                errors.append(f"{at}: {name} 필드가 빠졌다")
        known = schema.get("properties", {})
        for name, item in value.items():
            if name in known:
                errors += walk(item, known[name], root, f"{at}.{name}")
            elif schema.get("additionalProperties") is False:
                errors.append(f"{at}: {name} 필드는 양식에 없다")
    if isinstance(value, list):
        if len(value) < schema.get("minItems", 0):
            errors.append(f"{at}: 적어도 {schema['minItems']}개가 있어야 한다")
        if len(value) > schema.get("maxItems", len(value)):
            errors.append(f"{at}: {schema['maxItems']}개까지만 적는다. 지금 {len(value)}개다. 비슷한 것을 하나로 합친다")
        if schema.get("uniqueItems") and len({json.dumps(v, sort_keys=True) for v in value}) != len(value):
            errors.append(f"{at}: 같은 값이 두 번 있다")
        if "items" in schema:
            for n, item in enumerate(value):
                errors += walk(item, schema["items"], root, f"{at}[{n}]")
    for part in schema.get("allOf", []):
        errors += walk(value, part, root, at)
    if "anyOf" in schema and all(walk(value, part, root, at) for part in schema["anyOf"]):
        names = [name for part in schema["anyOf"] for name in part.get("required", [])]
        errors.append(f"{at}: 다음 필드 가운데 적어도 하나를 채운다: {', '.join(names)}")
    if "if" in schema and not walk(value, schema["if"], root, at):
        errors += walk(value, schema.get("then", {}), root, at)
    return errors


def schema_faults(schema, at="schema"):
    """이 검사기가 다루지 못하는 낱말과 닫히지 않은 object를 찾는다."""
    faults = [f"{at}: 검사기가 모르는 낱말 {k}" for k in schema if k not in ANNOTATIONS | CHECKED]
    if schema.get("type") == "object" and schema.get("additionalProperties") is not False:
        faults.append(f"{at}: additionalProperties가 false가 아니다")
    for name in ("properties", "$defs"):
        for key, part in schema.get(name, {}).items():
            faults += schema_faults(part, f"{at}.{key}")
    for name in ("items", "if", "then"):
        if name in schema:
            faults += schema_faults(schema[name], f"{at}.{name}")
    for name in ("allOf", "anyOf"):
        for n, part in enumerate(schema.get(name, [])):
            faults += schema_faults(part, f"{at}.{name}[{n}]")
    return faults


# --- 기록 사이의 관계 --------------------------------------------------------

def location_faults(value, at):
    """상위 폴더로 나가는 경로와 뒤집힌 줄 범위를 찾는다."""
    if isinstance(value, dict):
        return [e for k, v in value.items() for e in location_faults(v, f"{at}.{k}")]
    if not isinstance(value, list):
        if at.endswith((".location", ".path", ".test_path")):
            return location_faults([value], at)
        return []
    if not at.endswith((".locations", ".files", ".scope", ".location", ".path", ".test_path")) or any(
        not isinstance(v, str) for v in value
    ):
        return [e for n, v in enumerate(value) for e in location_faults(v, f"{at}[{n}]")]
    errors = []
    for text in value:
        path, _, lines = text.partition(":")
        if ".." in path.split("/"):
            errors.append(f"{at}: 프로젝트 밖을 가리키는 경로 {text}")
        first, _, last = lines.partition("-")
        if last and int(last) < int(first):
            errors.append(f"{at}: 끝 줄이 첫 줄보다 앞인 범위 {text}")
    return errors


def commands_used(value, at):
    """(명령 번호, 적힌 곳)을 모두 돌려준다."""
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "command_id":
                yield item, f"{at}.{key}"
            elif key == "evidence":
                for number in item:
                    yield number, f"{at}.{key}"
            else:
                yield from commands_used(item, f"{at}.{key}")
    elif isinstance(value, list):
        for n, item in enumerate(value):
            yield from commands_used(item, f"{at}[{n}]")


def left_over(results):
    """지난 분석의 결과들에서 찾아 틀림이나 고쳐짐으로 끝나지 않은 문제. id마다 (문제, 마지막 판정)이고, 결과는 오래된 것부터 준다."""
    left = {}
    for result in results:
        stages = result["stages"]
        left.update((e["id"], (e, {})) for s in stages.values() for e in s.get("problems", []))
        left.update((e["problem_id"], (left[e["problem_id"]][0], e)) for e in stages["recheck"]["verdicts"] if e["problem_id"] in left)
        left = {name: kept for name, kept in left.items() if kept[1].get("verdict") not in ENDED}
    return left


def relation_faults(result, plan, commands=None, left=None):
    errors = []
    left = left or {}
    stages = result["stages"]
    order = [s["id"] for s in plan["stages"]]
    if list(stages) != order:
        errors.append(f"stages: 단계의 순서가 다르다. 맞는 순서: {', '.join(order)}")

    for stage in plan["stages"]:
        for name, keys in stage["records"].items():
            seen = Counter(tuple(e[k] for k in keys) for e in stages[stage["id"]].get(name, []))
            for key, count in seen.items():
                if count > 1:
                    errors.append(f"{stage['id']}.{name}: 같은 이름으로 거듭 적은 항목 {', '.join(map(str, key))}")

    problems = {}
    for name in order:
        for entry in stages[name].get("problems", []):
            if entry["id"] in problems and name != problems[entry["id"]][0]:
                errors.append(f"{name}.problems: {problems[entry['id']][0]}에도 있는 문제 id {entry['id']}")
            if entry["id"] in left:
                errors.append(f"{name}.problems: 지난 분석에서 남은 문제의 id {entry['id']}. 같은 문제면 새로 적지 않는다")
            problems.setdefault(entry["id"], (name, entry))

    items = {e["id"]: e for e in stages["checklist"]["items"]}
    known = {
        "checklist_id": (set(items), "점검 목록"),
        "promise_id": ({e["id"] for e in stages["documents"]["promises"]}, "약속 목록"),
        "problem_id": (set(problems) | set(left), "문제 목록"),
        "component_id": ({e["id"] for e in stages["environment"]["components"]}, "구성 요소 목록"),
    }
    for name in order:
        for list_name, entries in stages[name].items():
            if not isinstance(entries, list):
                continue
            for n, entry in enumerate(entries):
                at = f"{name}.{list_name}[{n}]"
                for field, (ids, where) in known.items():
                    if field in entry and entry[field] not in ids:
                        errors.append(f"{at}: {where}에 없는 {field} {entry[field]}")
                for problem in entry.get("problem_ids", []):
                    if problem not in known["problem_id"][0]:
                        errors.append(f"{at}: 문제 목록에 없는 problem_ids {problem}")
    for entry in stages["checklist"]["removed"]:
        if entry["id"] in items:
            errors.append(f"checklist.removed: 점검 목록에도 있는 항목 {entry['id']}")
    blocked = {e["id"] for e in stages["build"]["blockers"]}
    errors += [f"build.cleared: 막힌 곳에도 있는 {e['id']}" for e in stages["build"].get("cleared", []) if e["id"] in blocked]

    for name in ("app", "load"):
        for entry in stages[name]["problems"]:
            if not entry.get("locations") and "checklist_id" not in entry:
                errors.append(f"{name}.problems: 코드 위치가 없으면 checklist_id를 적는다. 문제 {entry['id']}")

    whole = {e["command_id"] for e in stages["test"]["suites"]}
    for entry in stages["test"]["checks"]:
        if entry["result"] in ("pass", "fail") and set(entry["evidence"]) <= whole:
            errors.append(f"test.checks: 전체를 돌린 번호뿐이다. 이 항목의 테스트만 따로 돌린 번호를 적는다. 점검 항목 {entry['checklist_id']}")

    judged = Counter(f for e in stages["static_analysis"]["judgements"] for f in e["finding_ids"])
    errors += [f"static_analysis.judgements: 거듭 판단한 도구 결과 {f}" for f, n in judged.items() if n > 1]

    kinds = {p: e["result_item"] for p, (e, _) in left.items()} | {p: e["result_item"] for p, (_, e) in problems.items()}
    for entry in stages["conformance"]["checks"]:
        linked = [kinds[p] for p in entry.get("problem_ids", []) if p in kinds]
        if entry["result"] in ("partial", "different", "missing") and linked and set(linked) == {"improvement"}:
            errors.append(f"conformance.checks: 보강할 부분만 가리키는 약속 {entry['promise_id']}")

    verdicts = {e["problem_id"]: e for e in stages["recheck"]["verdicts"]}
    errors += [f"recheck.verdicts: 이번 분석에서 찾은 문제는 고쳐짐으로 끝낼 수 없다: {p}" for p, v in verdicts.items() if v["verdict"] == "fixed" and p not in left]
    first = candidates([e for _, e in problems.values()], verdicts, left)
    for entry in stages["summary"]["priorities"]:
        if entry["problem_id"] not in first:
            errors.append(f"summary.priorities: 먼저 볼 문제의 후보가 아닌 문제 {entry['problem_id']}. 후보: {', '.join(first) or '없음'}")

    errors += location_faults(result, "result")
    if commands is not None:
        errors += [f"{at}: 명령 기록에 없는 번호 {c}" for c, at in commands_used(stages, "stages") if c not in commands]
    return errors + status_faults(stages, items, problems, verdicts, left, result["schema_version"])


def stand(problem, verdict):
    """재확인을 거친 문제. 재확인이 적은 심각도와 occurs가 먼저다. 판정이 없으면 확인 못 함이다.
    일어나지만 어긴 약속도 해도 없으면 보강할 부분이다."""
    at = {name: problem.get(name) for name in ("result_item", "severity", "occurs")}
    at.update({name: verdict[name] for name in ("severity", "occurs") if verdict.get(name)})
    at.update(verdict=verdict.get("verdict", "unconfirmed"), promise=bool(verdict.get("broken_promise")))
    if at["verdict"] in ("reproduced", "confirmed_by_code") and not at["promise"] and not verdict.get("user_harm"):
        at["result_item"] = "improvement"
    return at


def seldom(at):
    """드물거나 지금은 생기지 않고 심각하지도 않은 문제인지. 취약점을 드물게 하는 것은 공격하는 사람이
    일부러 하는 일이므로, 생기지 않을 때만 그렇다고 본다."""
    if at["severity"] in ("critical", "high"):
        return False
    return at["occurs"] == "none" or at["occurs"] == "rare" and at["result_item"] != "vulnerability"


def group(at):
    """볼 순서의 묶음: 확인된 것, 확인하지 못한 것, 드물거나 지금은 생기지 않는 것."""
    return 2 if seldom(at) else 0 if at["verdict"] in ("reproduced", "confirmed_by_code") else 1


def reading_order(at):
    """묶음 안에서는 심각한 것, 약속을 어긴 것, 자주 생기는 것 차례다."""
    return group(at), SEVERITIES.index(at["severity"]), not at["promise"], OCCURS.index(at["occurs"])


def candidates(problems, verdicts, left):
    """먼저 볼 문제로 고를 수 있는 문제의 id를 볼 순서로. 확인된 것이 없으면 확인하지 못한 것, 그것도 없으면 남은 것이다.
    지난 분석에서 남은 문제(left)는 이번에 다시 따지지 않았으면 지난 판정대로다."""
    places = {name: stand(e, verdicts.get(name, last)) for name, (e, last) in left.items()}
    places.update((e["id"], stand(e, verdicts.get(e["id"], {}))) for e in problems)
    places = {name: at for name, at in places.items() if at["verdict"] not in ENDED}
    first = min(map(group, places.values()), default=0)
    return sorted((name for name, at in places.items() if group(at) == first), key=lambda name: (*reading_order(places[name]), name))


def status_faults(stages, items, problems, verdicts, left, version=1):
    """남은 기록보다 높게 적힌 상태를 찾는다."""
    errors = []
    applies = {e["stage"]: e["applies"] for e in stages["environment"]["applicability"]}
    for name in RUN_STAGES:
        if applies.get(name) is False and stages[name]["status"] != "not_applicable":
            errors.append(f"{name}: 환경 파악이 해당하지 않는다고 했으므로 not_applicable이어야 한다")
        if applies.get(name) is True and stages[name]["status"] == "not_applicable":
            errors.append(f"{name}: 환경 파악이 해당한다고 했으므로 not_applicable일 수 없다")

    for part in stages["environment"]["components"]:
        for name in MUST_APPLY.get(part["kind"], ()):
            if applies.get(name) is False:
                errors.append(f"environment.applicability: {part['kind']}인 {part['id']}에는 {name} 단계가 해당한다")

    missing = {}

    def lacks(stage, what, names):
        if names:
            missing.setdefault(stage, []).append(f"{what}: {', '.join(names)}")

    lacks("environment", "applicability에 없는 단계", [s for s in RUN_STAGES if s not in applies])
    lacks("environment", "비어 있는 목록", [] if stages["environment"]["components"] else ["components"])
    for stage, name in (
        ("documents", "files"), ("build", "recipes"), ("structure", "modules"), ("structure", "comparisons"),
        ("checklist", "items"), ("load", "concurrent_checks"), ("load", "measurements"), ("load", "restart_checks"),
    ):
        lacks(stage, "비어 있는 목록", [] if stages[stage].get(name) else [name])

    lacks("build", "막힌 곳", [e["id"] for e in stages["build"]["blockers"]])
    lacks("static_analysis", "돌아간 것", [] if any(e["result"] == "ran" for e in stages["static_analysis"]["tools"]) else ["도구 없음"])
    lacks("test", "결과가 없는 점검 항목", [i for i in items if i not in {e["checklist_id"] for e in stages["test"]["checks"]}])
    lacks("test", "돌리지 못한 테스트", not_run(stages["test"]["suites"]))
    reviewed = {(e["checklist_id"], e["focus"]) for e in stages["code_review"]["checks"] if e["result"] != "not_tried"}
    focuses = ("errors",) if version == 2 else ("errors", "security")
    lacks("code_review", "보지 않은 것", [f"{i}({f})" for i in items for f in focuses if (i, f) not in reviewed])
    compared = {e["promise_id"] for e in stages["conformance"]["checks"] if e["result"] != "not_tried"}
    lacks("conformance", "대조하지 않은 약속", [p["id"] for p in stages["documents"]["promises"] if p["id"] not in compared])
    tried = {e["checklist_id"] for e in stages["app"]["checks"]}
    lacks("app", "써 보지 않은 점검 항목", [i for i, e in items.items() if e["kind"] != "risky_code" and i not in tried])
    lacks("app", "해 보지 못한 것", [e["id"] for e in stages["app"]["checks"] if e["result"] == "not_tried"])
    pressed = stages["load"].get("concurrent_checks", []) + stages["load"]["restart_checks"]
    lacks("load", "해 보지 못한 것", [e["id"] for e in pressed if e["result"] == "not_tried"])
    lacks("recheck", "다시 따지지 않은 문제", unchecked(problems, verdicts) + unsettled(left, verdicts))
    texts = {e["item"] for e in stages["summary"]["texts"]}
    lacks("summary", "글이 없는 항목", [t for t in (("overview",) if version == 2 else SUMMARY_ITEMS) if t not in texts])

    for stage, reasons in missing.items():
        if stages[stage]["status"] == "done":
            errors += [f"{stage}: done으로 적을 수 없다. {r}" for r in reasons]
    return errors


def not_run(suites):
    """돌리지 못했고 같은 이름으로 나중에 돌린 기록도 없는 테스트의 이름."""
    last = {}
    for e in sorted(suites, key=lambda e: int(e["command_id"][1:])):
        last[" ".join(e["name"].split())] = e["result"]
    return [name for name, result in last.items() if result == "could_not_run"]


SUMMARY_ITEMS = ("overview", "error", "vulnerability", "implementation", "doc_gap", "improvement", "not_done")


def unchecked(problems, verdicts):
    return [p for p in problems if p not in verdicts]


def unsettled(left, verdicts):
    """지난 분석의 문제 가운데 그때 확인하지 못했거나 얼마나 자주 생기는지 적지 않았고, 이번에도 다시 따지지 않은 것."""
    return [p for p, (e, last) in left.items() if p not in verdicts
            and (last.get("verdict") not in ("reproduced", "confirmed_by_code") or not (last.get("occurs") or e.get("occurs")))]


def check(result, schema, plan, commands=None, left=None):
    errors = walk(result, schema, schema, "result")
    return errors or relation_faults(result, plan, commands, left)


def summary(result, left):
    stages = result["stages"]
    problems = {e["id"]: (n, e) for n, s in stages.items() for e in s.get("problems", [])}
    verdicts = {e["problem_id"]: e["verdict"] for e in stages["recheck"]["verdicts"]}
    open_ones = unchecked(problems, verdicts)
    state = Counter(s["status"] for s in stages.values())
    item = Counter(e["result_item"] for _, e in problems.values())
    lines = [
        "통과",
        "단계: " + ", ".join(f"{k} {v}" for k, v in sorted(state.items())),
        "문제: " + (", ".join(f"{k} {v}" for k, v in sorted(item.items())) or "없음"),
    ]
    if open_ones:
        lines.append(f"재확인 기록이 없어 확인 못 함으로 세는 문제 {len(open_ones)}건: {', '.join(open_ones)}")
    if left:
        ended = Counter(ENDED[verdicts[p]] for p in left if verdicts.get(p) in ENDED)
        lines.append(f"지난 분석에서 남은 문제 {len(left)}건" + "".join(f", {k} {v}" for k, v in sorted(ended.items())))
    return "\n".join(lines)


# --- 자체 시험 --------------------------------------------------------------

def examples_in(path):
    """단계 글에 든 기록 예를 (목록, 기록)으로 꺼낸다."""
    for block in re.findall(r"```json\n(.*?)```", path.read_text(encoding="utf-8"), re.S):
        try:
            entry = json.loads(block)
            yield entry["list"], entry["entry"]
        except (ValueError, KeyError, TypeError):
            yield "읽을 수 없는 예", block


def words(part, schema):
    """양식 한 부분의 필드 이름과 쓸 수 있는 값을 모은다."""
    if isinstance(part, list):
        return set().union(*(words(p, schema) for p in part))
    if not isinstance(part, dict):
        return set()
    found = set(part.get("enum", [])) | set(part.get("properties", {}))
    if "$ref" in part:
        found |= words(schema["$defs"][part["$ref"].split("/")[-1]], schema)
    return found.union(*(words(p, schema) for p in part.values()))


def stage_list(schema, stage, name):
    return schema["properties"]["stages"]["properties"][stage]["properties"][name]


def guide_faults(schema, plan):
    errors = []
    stage_schemas = schema["properties"]["stages"]["properties"]
    if [s["id"] for s in plan["stages"]] != list(stage_schemas):
        errors.append("stages.json과 결과 양식의 단계가 다르다")
    common = (GUIDE / plan["common"]).read_text(encoding="utf-8")
    for name, entry in examples_in(GUIDE / plan["common"]):
        errors += [f"{plan['common']}: {e}" for e in walk([entry], schema["$defs"][name], schema, name)]
    earlier = set()
    for stage in plan["stages"]:
        lists = {k: v for k, v in stage_schemas[stage["id"]]["properties"].items() if k not in ("status", "reason", "unblock")}
        if set(lists) != set(stage["records"]):
            errors.append(f"stages.json: {stage['id']}의 목록이 결과 양식과 다르다")
        for name, keys in stage["records"].items():
            entry = lists[name].get("items") or schema["$defs"][lists[name]["$ref"].split("/")[-1]]["items"]
            entry = schema["$defs"][entry["$ref"].split("/")[-1]] if "$ref" in entry else entry
            errors += [f"stages.json: {stage['id']}.{name}: 필수 필드가 아닌 {k}" for k in keys if k not in entry["required"]]
        each = stage.get("each", [])
        errors += [f"stages.json: {stage['id']}: 앞 단계에 없는 목록 {r}" for r in stage["receives"] + each if r not in earlier]
        if bool(each) != (stage["per"] != "once") or set(each) & set(stage["receives"]):
            errors.append(f"stages.json: {stage['id']}: 나누어 받는 목록(each)이 per나 receives와 맞지 않는다")
        if "batch" in stage and (stage["per"] not in ("checklist_batch", "promise_batch") or stage["batch"] < 1):
            errors.append(f"stages.json: {stage['id']}: batch는 묶음으로 나눠 받는 단계에 1 이상으로 적는다")
        path = GUIDE / stage["file"]
        if not path.is_file():
            errors.append(f"{stage['file']}: 파일이 없다")
        else:
            text = common + path.read_text(encoding="utf-8")
            absent = [w for w in sorted(words(lists, schema)) if not re.search(rf"\b{re.escape(w)}\b", text)]
            errors += [f"{stage['file']}: 글에 나오지 않는 필드나 값 {w}" for w in absent]
            shown = Counter()
            for name, entry in examples_in(path):
                shown[name] += 1
                if name not in lists:
                    errors.append(f"{stage['file']}: 이 단계에 없는 목록 {name}")
                else:
                    errors += [f"{stage['file']}: {e}" for e in walk([entry], lists[name], schema, name)]
            errors += [f"{stage['file']}: {name}의 기록 예가 {shown[name]}개다" for name in lists if shown[name] != 1]
        earlier |= {f"{stage['id']}.{name}" for name in lists}
    return errors


def edit(result, path, value):
    """점으로 이은 경로의 값을 바꾼다. value가 None이면 지운다."""
    *parents, last = [int(p) if p.isdigit() else p for p in path.split(".")]
    for part in parents:
        result = result[part]
    if value is None:
        del result[last]
    elif last == len(result) and isinstance(result, list):
        result.append(value)
    else:
        result[last] = value


# (바꿀 곳, 새 값, 나와야 하는 오류에 든 말)
MUTATIONS = [
    ({"schema_version": 3}, "schema_version: 쓸 수 없는 값"),
    ({"note": "x"}, "note 필드는 양식에 없다"),
    ({"stages.load": None}, "load 필드가 빠졌다"),
    ({"stages.app.reason": None}, "stages.app: reason 필드가"),
    ({"stages.app.reason": "  "}, "stages.app.reason"),
    ({"stages.structure.unblock": None}, "stages.structure: unblock 필드가"),
    ({"stages.structure.reason": None}, "stages.structure: reason 필드가"),
    ({"stages.build.status": "ok"}, "stages.build.status"),
    ({"stages.checklist.items.0.id": "로그인"}, "items[0].id"),
    ({"stages.checklist.items.0.location": "app/auth.py"}, "items[0].location"),
    ({"stages.checklist.items.0.location": "app/auth.py:0"}, "items[0].location"),
    ({"stages.checklist.items.0.location": "/srv/app/auth.py:3"}, "items[0].location"),
    ({"stages.checklist.items.0.location": "../auth.py:3"}, "프로젝트 밖을 가리키는 경로"),
    ({"stages.test.problems.0.locations.0": "app/loans.py:9-3"}, "끝 줄이 첫 줄보다 앞인 범위"),
    ({"stages.test.checks.0.evidence": ["7"]}, "checks[0].evidence[0]"),
    ({"stages.test.checks.0.evidence": []}, "checks[0].evidence: 적어도 1개"),
    ({"stages.test.checks.0.evidence": ["C7"]}, "전체를 돌린 번호뿐이다"),
    ({"stages.test.checks.2.problem_ids": None}, "checks[2]: problem_ids 필드가"),
    ({"stages.test.suites.0.passed": "14"}, "suites[0].passed: 값의 종류가 integer"),
    ({"stages.test.suites.0.passed": -1}, "suites[0].passed: 0보다"),
    ({"stages.code_review.checks.0.files": ["app/auth.py", "app/auth.py"]}, "같은 값이 두 번"),
    ({"stages.static_analysis.judgements.0.problem_id": None}, "judgements[0]: problem_id 필드가"),
    ({"stages.conformance.checks.3.searched": None}, "checks[3]: searched 필드가"),
    ({"stages.recheck.verdicts.0.evidence": None}, "verdicts[0]: evidence 필드가"),
    ({"stages.recheck.verdicts.0.user_harm": None}, "verdicts[0]: user_harm 필드가"),
    ({"stages.test.problems.1.locations": None}, "적어도 하나를 채운다: locations, evidence"),
    ({"stages.test.checks.0.checklist_id": "logout"}, "점검 목록에 없는 checklist_id logout"),
    ({"stages.conformance.checks.0.promise_id": "pay"}, "약속 목록에 없는 promise_id pay"),
    ({"stages.recheck.verdicts.0.problem_id": "ghost"}, "문제 목록에 없는 problem_id ghost"),
    ({"stages.app.checks.9.problem_ids": ["ghost"]}, "문제 목록에 없는 problem_ids ghost"),
    ({"stages.build.recipes.0.component_id": "db"}, "구성 요소 목록에 없는 component_id db"),
    ({"stages.checklist.items.1.id": "login"}, "checklist.items: 같은 이름으로 거듭 적은 항목 login"),
    ({"stages.load.problems.0.id": "test-create-loan-limit"}, "test에도 있는 문제 id test-create-loan-limit"),
    ({"stages.checklist.removed.0": {"id": "login", "reason": "없앰"}}, "점검 목록에도 있는 항목 login"),
    ({"stages.static_analysis.judgements.1.finding_ids": ["F1"]}, "거듭 판단한 도구 결과 F1"),
    ({"stages.conformance.checks.4.problem_ids": ["test-import-books-untested"]}, "보강할 부분만 가리키는 약속 import-encoding"),
    ({"stages.summary.priorities.0.problem_id": "review-book-sort-query-injection"}, "후보가 아닌 문제 review-book-sort"),
    ({"stages.summary.priorities.0.problem_id": "review-import-books-partial-save"}, "후보가 아닌 문제 review-import-books"),
    ({"stages.summary.priorities.0.problem_id": "test-import-books-untested"}, "후보가 아닌 문제 test-import-books"),
    ({"stages.test.problems.0.occurs": None}, "problems[0]: occurs 필드가"),
    ({"stages.test.problems.0.occurs": "often"}, "problems[0].occurs"),
    ({"stages.recheck.verdicts.0.occurs": None}, "verdicts[0]: occurs 필드가"),
    ({"stages.environment.applicability.3.applies": False}, "load: 환경 파악이 해당하지 않는다고"),
    ({"stages.environment.applicability.2.applies": False}, "web_app인 web에는 app 단계가 해당한다"),
    ({"stages.recheck.verdicts.5.locations": None, "stages.recheck.verdicts.5.evidence": None}, "verdicts[5]: 다음 필드"),
    ({"stages.app.status": "not_applicable"}, "app: 환경 파악이 해당한다고"),
    ({"stages.app.status": "done"}, "app: done으로 적을 수 없다"),
    ({"stages.build.blockers.0": {"id": "db", "title": "DB", "reason": "없음", "unblock": "설치"}}, "막힌 곳: db"),
    ({"stages.build.cleared": [{"id": "db", "result": "works", "reason": "설치했다"}]}, "cleared[0]: evidence 필드가"),
    ({"stages.build.blockers.0": {"id": "db", "title": "DB", "reason": "없음", "unblock": "설치"},
      "stages.build.cleared": [{"id": "db", "result": "not_needed", "reason": "쓰지 않는다"}]}, "막힌 곳에도 있는 db"),
    ({"stages.static_analysis.tools": []}, "static_analysis: done으로 적을 수 없다"),
    ({"stages.structure.status": "done"}, "structure: done으로 적을 수 없다"),
    ({"stages.structure.status": "done", "stages.structure.comparisons": None}, "비어 있는 목록: comparisons"),
    ({"stages.structure.comparisons.0": {"id": "fee", "subject": "연체료", "result": "consistent", "note": "같다",
                                         "locations": ["app/loans.py:88"]}}, "comparisons[0].locations: 적어도 2개"),
    ({"stages.structure.comparisons.0": {"id": "fee", "subject": "연체료", "result": "conflict", "note": "다르다",
                                         "locations": ["app/loans.py:88", "app/cli.py:40"]}}, "comparisons[0]: problem_ids 필드가"),
    ({"stages.load.concurrent_checks": []}, "비어 있는 목록: concurrent_checks"),
    ({"stages.load.concurrent_checks": None}, "비어 있는 목록: concurrent_checks"),
    ({"stages.load.concurrent_checks.0.actual": None}, "concurrent_checks[0]: actual 필드가"),
    ({"stages.load.concurrent_checks.1.problem_ids": None}, "concurrent_checks[1]: problem_ids 필드가"),
    ({"stages.load.concurrent_checks.1.checklist_id": "pay"}, "점검 목록에 없는 checklist_id pay"),
    ({"stages.load.concurrent_checks.0.result": "not_tried", "stages.load.concurrent_checks.0.note": "계정을 만들지 못했다"},
     "해 보지 못한 것: different-books-together"),
    ({"stages.test.checks.6": None, "stages.test.status": "done"}, "test: done으로 적을 수 없다"),
    ({"stages.test.suites.0.result": "could_not_run", "stages.test.suites.0.note": "DB가 없다", "stages.test.status": "done"},
     "돌리지 못한 테스트: pytest 전체"),
    ({"stages.load.problems.0.locations": None, "stages.load.problems.0.checklist_id": None}, "코드 위치가 없으면 checklist_id"),
    ({"stages.code_review.checks.13.result": "not_tried"}, "book-sort-query(security)"),
    ({"stages.recheck.verdicts.7": None}, "recheck: done으로 적을 수 없다"),
    ({"stages.summary.texts.6": None}, "글이 없는 항목: not_done"),
]


def earlier_faults(example, schema, plan):
    """지난 분석에서 남은 문제의 규칙을 시험한다. 예시에서 가장 먼저 볼 문제를 지난 분석이 찾은 것으로 옮긴다."""
    mine = example["stages"]["summary"]["priorities"][0]["problem_id"]

    def result(kept, first=True, **verdict):
        """kept에 맞는 문제만 남기고 그 문제의 판정을 바꾼 결과. verdict=None이면 판정을 지운다."""
        out = copy.deepcopy(example)
        for stage in out["stages"].values():
            if "problems" in stage:
                stage["problems"] = [e for e in stage["problems"] if kept(e["id"])]
        judged = out["stages"]["recheck"]["verdicts"]
        n = next(n for n, e in enumerate(judged) if e["problem_id"] == mine)
        judged[n:n + 1] = [{**judged[n], **verdict}] if verdict.get("verdict", "") is not None else []
        if not first:
            del out["stages"]["summary"]["priorities"][0]
        return out

    def last(**verdict):
        return left_over([result(lambda name: name == mine, **verdict)])

    def others(name):
        return name != mine

    unknown, errors = f"문제 목록에 없는 problem_id {mine}", []
    for what, now, left, expected in (
        ("지난 결과를 주지 않음", result(others), {}, unknown),
        ("다시 확인함", result(others), last(), None),
        ("그대로 둠", result(others, verdict=None), last(), None),
        ("확인 못 했던 것을 그대로 둠", result(others, verdict=None), last(verdict="unconfirmed"), f"다시 따지지 않은 문제: {mine}"),
        ("틀림으로 끝났던 것", result(others), last(verdict="wrong"), unknown),
        ("고쳐짐으로 끝났던 것", result(others), last(verdict="fixed"), unknown),
        ("새로 적음", example, last(), f"지난 분석에서 남은 문제의 id {mine}"),
        ("고쳐짐", result(others, first=False, verdict="fixed"), last(), None),
        ("고쳐졌는데 먼저 볼 문제", result(others, verdict="fixed"), last(), f"후보가 아닌 문제 {mine}"),
        ("이번에 찾았는데 고쳐짐", result(bool, first=False, verdict="fixed"), {}, f"이번 분석에서 찾은 문제는 고쳐짐으로 끝낼 수 없다: {mine}"),
        ("근거 없는 고쳐짐", result(others, first=False, verdict="fixed", locations=[], evidence=[]), last(), "다음 필드 가운데 적어도 하나를 채운다"),
    ):
        found = check(now, schema, plan, left=left)
        if bool(found) != bool(expected) or expected and not any(expected in e for e in found):
            errors.append(f"지난 분석의 문제({what}): 기대 {expected}, 결과 {found}")
    again = result(others)
    again["stages"]["load"]["problems"].append(dict(next(iter(last().values()))[0]))
    if left_over([result(lambda name: name == mine, verdict="wrong"), again]).get(mine) is None:
        errors.append("틀림으로 끝난 뒤 다시 찾은 문제를 남은 것으로 보지 않는다")
    return errors


def self_test(schema, plan):
    errors = schema_faults(schema) + guide_faults(schema, plan)
    example = json.loads(EXAMPLE.read_text(encoding="utf-8"))
    errors += [f"예시: {e}" for e in check(example, schema, plan)]
    if errors:
        return errors

    for changes, expected in MUTATIONS:
        broken = copy.deepcopy(example)
        for path, value in changes.items():
            edit(broken, path, value)
        found = check(broken, schema, plan)
        if not any(expected in e for e in found):
            errors.append(f"놓친 오류: {changes} -> {found}")

    swapped = copy.deepcopy(example)
    swapped["stages"] = dict(sorted(swapped["stages"].items()))
    if not any("순서가 다르다" in e for e in check(swapped, schema, plan)):
        errors.append("놓친 오류: 단계의 순서")

    for text in ('{"a": NaN}', '{"a": 1e999}', '{"a": 1, "a": 2}'):
        try:
            load_json(text)
            errors.append(f"놓친 오류: {text}")
        except ValueError:
            pass

    # 재확인하지 못한 문제가 남은 결과는 통과하고 확인 못 함으로 센다.
    left = copy.deepcopy(example)
    left["stages"]["recheck"].update(status="partial", reason="시간 한도에 걸렸다")
    gone = left["stages"]["recheck"]["verdicts"].pop()["problem_id"]
    if check(left, schema, plan) or gone not in summary(left, {}):
        errors.append("재확인 기록이 없는 문제를 확인 못 함으로 세지 않는다")

    # 돌리지 못한 테스트는 같은 이름으로 나중에 돌리면 남은 일이 아니다.
    first, later = (copy.deepcopy(example["stages"]["test"]["suites"][0]) for _ in range(2))
    first.update(result="could_not_run", note="DB가 없다")
    later.update(command_id="C100", result="fail")
    if not_run([later, first]) or not_run([dict(later, command_id="C1"), first]) != [first["name"]]:
        errors.append("나중에 돌린 테스트를 가려내지 못한다")

    # 서버가 없는 프로젝트의 부하 테스트는 해당 없음이다.
    no_server = copy.deepcopy(example)
    no_server["stages"]["environment"]["applicability"][3]["applies"] = False
    no_server["stages"]["load"] = {"status": "not_applicable", "reason": "요청을 받는 서버가 없다",
                                   "measurements": [], "restart_checks": [], "problems": []}
    without = {e["id"] for e in example["stages"]["load"]["problems"]}
    again = no_server["stages"]["recheck"]
    again["verdicts"] = [e for e in again["verdicts"] if e["problem_id"] not in without]
    errors += [f"해당 없음을 받지 않는다: {e}" for e in check(no_server, schema, plan)]

    # 구조 분석의 문제도 재확인을 거친다. 보강할 부분도 거친다.
    found = copy.deepcopy(example)
    problem = {"id": "structure-loan-days-differ", "result_item": "error", "severity": "medium", "occurs": "none", "title": "x",
               "condition": "x", "impact": "x", "fix": "x", "locations": ["app/loans.py:52", "app/cli.py:40"]}
    found["stages"]["structure"]["problems"] = [problem]
    for item in ("error", "improvement"):
        problem["result_item"] = item
        if not any("structure-loan-days-differ" in e for e in check(found, schema, plan)):
            errors.append(f"재확인하지 않은 구조 분석의 문제를 가려내지 못한다: {item}")
    found["stages"]["recheck"]["verdicts"].append({"problem_id": problem["id"], "verdict": "confirmed_by_code", "reason": "x", "occurs": "none",
                                                   "locations": ["app/loans.py:52"], "broken_promise": "", "user_harm": ""})
    errors += [f"재확인한 보강할 부분을 받지 않는다: {e}" for e in check(found, schema, plan)]

    # 약속은 정한 수까지만 받는다.
    promises = [dict(example["stages"]["documents"]["promises"][0], id=f"promise-{n}") for n in range(121)]
    at = "result.stages.documents.promises"
    for version, limit in ((1, 60), (2, 120)):
        trial = copy.deepcopy(example)
        trial["schema_version"] = version
        trial["stages"]["documents"]["promises"] = promises[:limit]
        if walk(trial, schema, schema, "result"):
            errors.append(f"약속 {limit}개를 받지 않는다")
        trial["stages"]["documents"]["promises"] = promises[:limit + 1]
        if not any(at in e and f"{limit}개까지만" in e for e in walk(trial, schema, schema, "result")):
            errors.append(f"놓친 오류: 약속 {limit + 1}개")

    errors += earlier_faults(example, schema, plan)

    used = {c for c, _ in commands_used(example["stages"], "stages")}
    if check(example, schema, plan, used) or not check(example, schema, plan, used - {"C8"}):
        errors.append("명령 기록에 없는 번호를 가려내지 못한다")
    return errors


def main():
    # 한글을 모르는 콘솔(Windows의 cp1252)에서도 결과를 읽을 수 있게 한다.
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description="분석 결과 파일을 검사한다")
    parser.add_argument("result", nargs="?", type=Path, help="결과 파일")
    parser.add_argument("--commands", type=Path, help="명령 기록 파일. 한 줄에 {\"id\": \"C1\", ...} 하나")
    parser.add_argument("--earlier", type=Path, action="append", default=[], help="같은 프로젝트의 지난 분석 결과 파일. 여러 개면 오래된 것부터 하나씩 준다")
    parser.add_argument("--self-test", action="store_true", help="검사기, 지침, 예시가 서로 맞는지 본다")
    args = parser.parse_args()
    if bool(args.result) == args.self_test:
        parser.error("결과 파일이나 --self-test 가운데 하나를 준다")

    schema = json.loads(SCHEMA.read_text(encoding="utf-8"))
    plan = json.loads((GUIDE / "stages.json").read_text(encoding="utf-8"))
    if args.self_test:
        errors, done = self_test(schema, plan), "자체 시험 통과"
    else:
        try:
            result = load_json(args.result.read_text(encoding="utf-8"))
            commands = None
            if args.commands:
                lines = args.commands.read_text(encoding="utf-8").splitlines()
                commands = {load_json(line)["id"] for line in lines if line.strip()}
            left = left_over([load_json(path.read_text(encoding="utf-8")) for path in args.earlier])
        except (OSError, ValueError, KeyError, TypeError) as error:
            print(f"파일을 읽지 못했다: {error}")
            return 1
        errors = check(result, schema, plan, commands, left)
        done = None if errors else summary(result, left)
    print("\n".join(errors) if errors else done)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())

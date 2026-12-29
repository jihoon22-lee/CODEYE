"""Checks of the analysis guide (prompts/guide), its result form and the practice app."""
from __future__ import annotations

import functools
import importlib.util
import subprocess
import sys

from jsonschema import Draft202012Validator

from .common import ROOT, ensure, json_file


def check_analysis_guide() -> None:
    """The stage texts, stages.json, the form and the filled example agree with each other
    (check_result.py --self-test), and a standard validator reads the form the same way."""
    roles = ROOT / "prompts/guide/roles"
    shared = ("common", "requirements", "document_rule", "discovery", "contract", "expectations", "detail", "overlap", "experiment", "writing", "paragraph", "equivalence")
    for name in (*shared, "environment", "clauses", "journey", "build", "checks",
                 "architecture", "flow", "recovery", "contract_scan", "behavior_scan", "state_scan",
                 "boundary_scan", "trace", "counterexample", "verdict", "referee", "usage", "functional",
                 "journey_qa", "resilience", "writer", "editor", "effect_match", "remedy_match"):
        text = (roles / (name + ".md")).read_text(encoding="utf-8")
        ensure(bool(text.strip()), f"Empty role guide {name}")
        if name not in shared:
            questions = [s for s in text.splitlines() if s.startswith("- ") and s.endswith("?")]
            ensure(3 <= len(questions) <= 5, f"Check role questions for {name}")
    run = subprocess.run([sys.executable, "-I", str(ROOT / "prompts/guide/check_result.py"), "--self-test"],
                         capture_output=True, text=True, timeout=60)
    ensure(run.returncode == 0, "analysis guide self-test failed: " + (run.stdout + run.stderr).strip()[-600:])
    schema = json_file(ROOT / "schemas/analysis-result.schema.json")
    Draft202012Validator.check_schema(schema)
    example = json_file(ROOT / "examples/analysis-result.json")
    validator = Draft202012Validator(schema)
    validator.validate(example)
    merged = json_file(ROOT / "examples/analysis-requirements.json")
    projected = example | {"schema_version": merged["schema_version"],
                           "stages": example["stages"] | {"documents": merged["documents"]}}
    validator.validate(projected)
    ids = {r["id"] for r in merged["documents"]["promises"]}
    ensure(ids == set(merged["readers"]["clauses"]) | set(merged["readers"]["journey"]),
           "Missing independent document requirement")
    rows = merged["documents"]["promises"]
    ensure(len(ids) == len(rows), "Duplicate requirement id")
    ensure({"setup", "limit", "feature"} <= {r["kind"] for r in rows},
           "The example should retain execution requirements and product limits")
    # This example has one complete clause per line. Reader contributions
    # may coincide, but each distinct obligation should appear exactly once.
    passages = merged["passages"]
    obligations = [(k, v["promise"]) for k, v in passages.items() if "promise" in v]
    ensure(sorted(obligations) == sorted((r["location"], r["text"]) for r in rows),
           "A source clause was lost, altered or listed twice")
    notes = {f["path"]: f["note"] for f in merged["documents"]["files"]}
    context = [(k.rsplit(":", 1)[0], v["context"]) for k, v in passages.items() if "context" in v]
    ensure(context and all(content in notes[path] for path, content in context),
           "Document the scope of source materials separately from product requirements")
    for version, bound in ((1, 60), (2, 120)):
        expanded = [merged["documents"]["promises"][0] | {"id": f"save-{n}"} for n in range(bound + 1)]
        projected["schema_version"] = version
        projected["stages"]["documents"]["promises"] = expanded[:bound]
        validator.validate(projected)
        projected["stages"]["documents"]["promises"] = expanded
        ensure(not validator.is_valid(projected), "Exceeded the number of promises")
    for stage in example["stages"]:
        ensure(not validator.is_valid(example | {"stages": {k: v for k, v in example["stages"].items() if k != stage}}),
               "a result without the stage " + stage + " must not be valid")
    print(f"PASS: analysis guide, result form and example ({len(example['stages'])} stages)")


@functools.cache
def result_checker():
    """The functions of prompts/guide/check_result.py, the one Python copy of where a problem stands."""
    spec = importlib.util.spec_from_file_location("check_result", ROOT / "prompts/guide/check_result.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def check_problem_standing() -> None:
    """The checker of a result file places problems as the platform does: both are held to one table of cases
    (internal/guide/testdata/standing.json, read by standing_test.go too)."""
    checker, table = result_checker(), json_file(ROOT / "internal/guide/testdata/standing.json")
    combinations = 0
    for item, rows in table["folded"].items():
        for severity in checker.SEVERITIES:
            for occurs in checker.OCCURS:
                at = {"result_item": item, "severity": severity, "occurs": occurs, "verdict": "reproduced", "promise": False}
                ensure(checker.seldom(at) == (occurs in rows.get(severity, [])), f"check_result.py places a {severity} {item} of {occurs} elsewhere")
                combinations += 1
    ensure(combinations == 80, "The table of folded problems does not have every item")
    for case in table["standing"]:
        at = checker.stand(case["problem"], case["verdict"] or {})
        want = dict(case["want"])
        want.update(result_item=want.pop("item"), occurs=want["occurs"] or None)
        ensure(at == want, "check_result.py: " + case["name"])
    for case in table["candidates"]:
        left = {c["entry"]["id"]: (c["entry"], c["verdict"] or {}) for c in case.get("earlier", [])}
        ensure(checker.candidates(case["problems"], {v["problem_id"]: v for v in case["verdicts"]}, left) == case["want"], "check_result.py: " + case["name"])
    print(f"PASS: where a problem stands ({combinations} combinations, {len(table['standing'])} verdicts, {len(table['candidates'])} choices)")


def check_practice_app() -> None:
    """Every place the practice app's answers name exists in the app, and the app does not hold its answers."""
    base = ROOT / "fixtures/practice-app"
    answers = json_file(base / "answers/answers.json")
    for entry in answers["problems"] + answers["decoys"]:
        ensure(entry["places"], "practice app answer without a place: " + entry["id"])
        for place in entry["places"]:
            path = base / "app" / place["file"]
            ensure(path.is_file(), "practice app answer " + entry["id"] + " names a missing file")
            ensure(max(place["lines"], default=1) <= len(path.read_text(encoding="utf-8").splitlines()),
                   "practice app answer " + entry["id"] + " names a line past the end of its file")
    ids = {entry["id"] for entry in answers["problems"] + answers["decoys"]}
    ensure(len(ids) == len(answers["problems"]) + len(answers["decoys"]), "practice app answers repeat an id")
    print(f"PASS: practice app ({len(answers['problems'])} planted problems, {len(answers['decoys'])} decoys)")

"""Checks of the analysis guide (prompts/guide), its result form and the practice app."""
from __future__ import annotations

import subprocess
import sys

from jsonschema import Draft202012Validator

from .common import ROOT, ensure, json_file


def check_analysis_guide() -> None:
    """The stage texts, stages.json, the form and the filled example agree with each other
    (check_result.py --self-test), and a standard validator reads the form the same way."""
    run = subprocess.run([sys.executable, "-I", str(ROOT / "prompts/guide/check_result.py"), "--self-test"],
                         capture_output=True, text=True, timeout=60)
    ensure(run.returncode == 0, "analysis guide self-test failed: " + (run.stdout + run.stderr).strip()[-600:])
    schema = json_file(ROOT / "schemas/analysis-result.schema.json")
    Draft202012Validator.check_schema(schema)
    example = json_file(ROOT / "examples/analysis-result.json")
    validator = Draft202012Validator(schema)
    validator.validate(example)
    for stage in example["stages"]:
        ensure(not validator.is_valid(example | {"stages": {k: v for k, v in example["stages"].items() if k != stage}}),
               "a result without the stage " + stage + " must not be valid")
    print(f"PASS: analysis guide, result form and example ({len(example['stages'])} stages)")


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

"""SARIF export examples against the vendored official SARIF 2.1.0 schema."""
from __future__ import annotations

import copy
import hashlib

from jsonschema import Draft4Validator

from bundle_checks.common import ROOT, ensure, expect_invalid, json_file

SCHEMA = ROOT / "schemas/third_party/sarif-schema-2.1.0.json"
NOTICE = ROOT / "schemas/third_party/sarif-schema-2.1.0.NOTICE.txt"


def _rules(log: dict) -> None:
    """What the schema cannot check: indexes, kind and level, withheld identity."""
    ensure(log["version"] == "2.1.0" and len(log["runs"]) == 1, "SARIF export must be one 2.1.0 run")
    run = log["runs"][0]
    rules = run["tool"]["driver"]["rules"]
    for result in run["results"]:
        ensure(rules[result["ruleIndex"]]["id"] == result["ruleId"], "SARIF result rule index does not name its rule")
        ensure(result["kind"] == "fail" or result["level"] == "none", "SARIF result of a kind other than fail must have level none")
        ensure(result["properties"]["origin"] in ("tool_diagnostic", "ai_code_review"), "SARIF result without a tool/AI origin")
    descriptors = run["tool"]["driver"].get("notifications", [])
    for note in run["invocations"][0]["toolExecutionNotifications"]:
        ensure(descriptors[note["descriptor"]["index"]]["id"] == note["descriptor"]["id"], "SARIF notification index does not name its descriptor")
    if not run["properties"]["codeye"]["includeCode"]:
        ensure(all("partialFingerprints" not in r for r in run["results"]), "Code-free SARIF must not carry fingerprints")


def check_sarif_examples() -> int:
    raw = SCHEMA.read_bytes()
    digest = hashlib.sha256(raw).hexdigest()
    ensure(digest in NOTICE.read_text(encoding="utf-8"), "The vendored SARIF schema differs from the digest in its notice")
    schema = json_file(SCHEMA)
    Draft4Validator.check_schema(schema)
    validator = Draft4Validator(schema)
    report = json_file(ROOT / "examples/report.json")
    negatives = 0
    for name, include_code in (("examples/report.sarif", True), ("examples/report-nocode.sarif", False)):
        log = json_file(ROOT / name)
        validator.validate(log)
        _rules(log)
        codeye = log["runs"][0]["properties"]["codeye"]
        ensure(codeye["includeCode"] is include_code and codeye["runId"] == report["run_id"], name + " is not the export of examples/report.json")
        ensure(len(log["runs"][0]["results"]) == report["summary"]["total_findings"], name + " results differ from the report's findings")
        bad = copy.deepcopy(log)
        bad["version"] = "2.0.0"
        expect_invalid("SARIF of another version", validator.validate, bad)
        bad = copy.deepcopy(log)
        bad["runs"][0]["results"][0]["kind"] = "fixed"
        expect_invalid("SARIF result kind outside the vocabulary", validator.validate, bad)
        bad = copy.deepcopy(log)
        bad["runs"][0]["results"][0]["kind"], bad["runs"][0]["results"][0]["level"] = "pass", "error"
        expect_invalid("SARIF pass result with a level", _rules, bad)
        negatives += 3
    bad = json_file(ROOT / "examples/report-nocode.sarif")
    bad["runs"][0]["results"][0]["partialFingerprints"] = {"codeyeFindingFingerprint/v1": "fp2:" + "0" * 64}
    expect_invalid("code-free SARIF with a fingerprint", _rules, bad)
    return negatives + 1

"""TC-1719: the scorer of the practice app (scripts/guide_score.py).

The report is the stages example and the answers are made up here for it. The practice app's own answers
are not read.
"""

from __future__ import annotations

import copy
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
sys.path.insert(0, str(SCRIPTS))

import guide_score  # noqa: E402

REPORT = json.loads((ROOT / "examples/report-stages.json").read_text(encoding="utf-8"))
# The analysis after it, which went on with its problems.
CONTINUED = json.loads((ROOT / "examples/report-stages-continued.json").read_text(encoding="utf-8"))
ANSWERS = {
    "problems": [
        {"id": "planted-fee-table", "places": [{"file": "app/loans.py", "lines": [87, 90]}]},
        {"id": "planted-delete", "places": [{"file": "app/config.py", "lines": [1]}, {"file": "app/books.py", "lines": [60]}]},
        {"id": "planted-narrow-screen", "places": [{"file": "app/templates/books.html", "lines": []}]},
        {"id": "planted-login", "places": [{"file": "app/auth.py", "lines": [18]}]},
    ],
    "decoys": [
        {"id": "decoy-sort", "places": [{"file": "app/books.py", "lines": [33]}]},
        {"id": "decoy-export", "places": [{"file": "app/cli.py", "lines": [29]}]},
    ],
}


class ScoreTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.base = Path(folder.name)
        self.source = self.base / "copy"
        for path in sorted({*guide_score.places_named(REPORT), *guide_score.places_named(CONTINUED)}):
            file = self.source / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("line of " + path + "\n", encoding="utf-8")
        self.answers = self.base / "answers/answers.json"
        self.answers.parent.mkdir()
        self.answers.write_text(json.dumps(ANSWERS), encoding="utf-8")

    def score(self, report=REPORT, matches=None):
        return guide_score.score(report, self.answers, self.source, matches)

    def result(self, score, name):
        return next(row for row in score["planted"] + score["decoys"] if row["id"] == name)

    def test_every_planted_problem_is_found_or_not(self):
        score = self.score()
        self.assertEqual({row["id"]: row["result"] for row in score["planted"]},
                         {"planted-fee-table": "found", "planted-delete": "found",
                          "planted-narrow-screen": "not_found", "planted-login": "not_found"})
        fee = self.result(score, "planted-fee-table")
        self.assertEqual((fee["problem_id"], fee["decided_by"], fee["verdict"]),
                         ("static-return-loan-undefined-name", "place", "reproduced"))
        self.assertEqual(self.result(score, "decoy-export")["result"], "reported")
        self.assertEqual((score["counts"]["planted"], score["counts"]["found"], score["counts"]["by_place_only"]), (4, 2, 2))

    def test_a_problem_found_wrong_is_not_found(self):
        # The only problem at the decoy's place was judged wrong, so a reader does not see it.
        sort = self.result(self.score(), "decoy-sort")
        self.assertEqual((sort["result"], sort["folded_problem_id"]), ("not_reported", "static-book-sort-query-injection"))

    def test_a_fixed_problem_is_not_found(self):
        # A problem of the last analysis that is fixed in this source is one of it no more than a wrong one is.
        score = self.score(CONTINUED, {"planted-fee-table": "static-return-loan-undefined-name"})
        fee = self.result(score, "planted-fee-table")
        self.assertEqual((fee["result"], fee["folded_problem_id"]), ("not_found", "static-return-loan-undefined-name"))
        score = self.score(CONTINUED, {"planted-fee-table": None})
        self.assertNotIn("static-return-loan-undefined-name", score["other_problems"])
        self.assertIn("test-create-loan-limit", score["other_problems"])

    def test_a_problem_that_went_on_was_reproduced_by_the_analysis_before(self):
        self.assertEqual(self.score(CONTINUED)["mismatches"], [])
        for name, field in (("review-delete-book-any-member", "earlier"), ("test-create-loan-limit", "earlier"), ("review-create-loan-double-lend", "own")):
            with self.subTest(name):
                report = copy.deepcopy(CONTINUED)
                problem = next(f["problem"] for f in report["findings"] if f.get("problem", {}).get("id") == name)
                (problem["earlier"] if field == "earlier" else problem).update(commands=[])
                self.assertEqual([(m["kind"], m["at"]) for m in self.score(report)["mismatches"]], [("reproduced_without_command", name)])

    def test_a_judge_decides_over_the_place(self):
        score = self.score(matches={"planted-narrow-screen": "app-list-books-narrow-title-hidden", "planted-delete": None})
        narrow, delete = self.result(score, "planted-narrow-screen"), self.result(score, "planted-delete")
        self.assertEqual((narrow["result"], narrow["decided_by"]), ("found", "judgement"))
        self.assertEqual((delete["result"], delete["decided_by"]), ("not_found", "judgement"))
        self.assertEqual((score["counts"]["found"], score["counts"]["by_place_only"]), (2, 1))
        self.assertNotIn("app-list-books-narrow-title-hidden", score["other_problems"])
        self.assertIn("review-delete-book-any-member", score["other_problems"])
        for matches in ({"no-such-answer": None}, {"planted-delete": "no-such-problem"}):
            with self.assertRaises(guide_score.Refused):
                self.score(matches=matches)

    def test_answers_in_the_analysed_copy_are_refused(self):
        inside = self.source / "answers/answers.json"
        inside.parent.mkdir()
        inside.write_bytes(self.answers.read_bytes())
        with self.assertRaisesRegex(guide_score.Refused, "정답"):
            self.score()
        with self.assertRaisesRegex(guide_score.Refused, "정답"):
            guide_score.score(REPORT, inside, self.source, None)
        # Under another name, or only the script that checks the answers.
        inside.rename(self.source / "notes.txt")
        inside.parent.rmdir()
        with self.assertRaisesRegex(guide_score.Refused, "정답"):
            self.score()
        (self.source / "notes.txt").unlink()
        self.score()
        (self.answers.parent / "verify.py").write_text("print('checks the answers')\n", encoding="utf-8")
        (self.source / "verify.py").write_text("print('checks the answers')\n", encoding="utf-8")
        with self.assertRaisesRegex(guide_score.Refused, "정답"):
            self.score()

    def test_a_run_that_read_the_answers_is_refused(self):
        report = copy.deepcopy(REPORT)
        report["analysis"]["commands"][0]["command"] = "cat ../answers/answers.json"
        with self.assertRaisesRegex(guide_score.Refused, "정답"):
            self.score(report)

    def test_another_folder_and_another_report_are_refused(self):
        (self.source / "app/loans.py").unlink()
        with self.assertRaisesRegex(guide_score.Refused, "app/loans.py"):
            self.score()
        with self.assertRaises(guide_score.Refused):
            self.score({k: v for k, v in REPORT.items() if k != "analysis"})
        with self.assertRaisesRegex(guide_score.Refused, "include_code"):
            self.score(REPORT | {"export": {"include_code": False}})

    def test_the_example_has_no_status_against_its_record(self):
        self.assertEqual(self.score()["mismatches"], [])

    def test_statuses_against_the_record_are_counted(self):
        def stage(report, name):
            return next(s for s in report["analysis"]["stages"] if s["id"] == name)

        def item(report, name):
            return next(c for c in report["analysis"]["checklist"] if c["id"] == name)

        def finding(report, name):
            return next(f["problem"] for f in report["findings"] if f.get("problem", {}).get("id") == name)

        def no_commands(report):
            report["analysis"]["commands"] = [c for c in report["analysis"]["commands"] if c["stage"] != "load"]

        def failed_suite(report):
            suite = stage(report, "test")["records"]["suites"][0]
            next(c for c in report["analysis"]["commands"] if c["id"] == suite["command_id"])["exit_code"] = 1

        cases = {
            "not_recorded": lambda r: stage(r, "documents").update(recorded=False),
            "nothing_ran": no_commands,
            "done_with_gaps": lambda r: stage(r, "app").update(status="done"),
            "passed_but_command_failed": failed_suite,
            "result_without_command": lambda r: item(r, "login")["test"].pop("commands"),
            "reproduced_without_command": lambda r: finding(r, "review-delete-book-any-member").update(commands=[]),
            "works_without_pass": lambda r: (item(r, "login")["test"].update(result="not_tried"), item(r, "login")["app"].update(result="not_tried", checks=[])),
            "unknown_command": lambda r: stage(r, "load")["records"]["measurements"][0].update(command_id="C999"),
        }
        for kind, change in cases.items():
            with self.subTest(kind):
                report = copy.deepcopy(REPORT)
                change(report)
                self.assertIn(kind, {m["kind"] for m in self.score(report)["mismatches"]})

    def test_reproduction_needs_an_observed_result(self):
        name = "review-delete-book-any-member"
        for kind, state, end, witnessed in (
                ("shell", "not_started", {}, False),
                ("shell", "space_ended", {"signal": "killed"}, False),
                ("app", "stopped", {"ready": False}, False),
                ("app", "stopped", {"ready": True}, True),
                ("database", "space_ended", {"ready": True}, True),
                ("browser", "exited", {}, True),
                ("browser", "not_started", {}, False),
                ("shell", "exited", {}, False),
                ("shell", "exited", {"signal": "segmentation fault"}, True),
                ("shell", "exited", {"exit_code": 1}, True)):
            with self.subTest(kind=kind, state=state, end=end):
                report = copy.deepcopy(REPORT)
                problem = next(f["problem"] for f in report["findings"] if f.get("problem", {}).get("id") == name)
                self.assertEqual(len(problem["commands"]), 1)
                cmd = next(c for c in report["analysis"]["commands"] if c["id"] == problem["commands"][0])
                cmd.update(kind=kind, state=state, exit_code=None)
                cmd.update(end)
                reasons = [(m["kind"], m["at"]) for m in guide_score.mismatches_of(report)]
                self.assertEqual(("reproduced_without_command", name) in reasons, not witnessed)

    def test_unknown_command_does_not_count_as_an_execution(self):
        report = copy.deepcopy(REPORT)
        problem = next(f["problem"] for f in report["findings"] if f.get("problem", {}).get("verdict") == "reproduced")
        test = next(c["test"] for c in report["analysis"]["checklist"] if c["test"]["result"] == "pass")
        problem["commands"] = test["commands"] = ["C999"]
        errors = [m["kind"] for m in guide_score.mismatches_of(report)]
        self.assertEqual(errors.count("unknown_command"), 2)
        self.assertIn("result_without_command", errors)
        self.assertIn("reproduced_without_command", errors)
        problem["commands"] = ["C999", "C49"]
        self.assertNotIn("reproduced_without_command", [m["kind"] for m in guide_score.mismatches_of(report)])

    def test_checklist_screen_recipe_and_promise_references(self):
        report = copy.deepcopy(REPORT)
        analysis = report["analysis"]
        check = next(c for i in analysis["checklist"] for c in i["app"]["checks"] if c.get("screen"))
        check["screen"] = "C988"
        analysis["recipes"][0]["commands"] = ["C989"]
        analysis["promises"][0]["commands"] = ["C990"]
        errors = guide_score.mismatches_of(report)
        self.assertCountEqual([m["stage"] for m in errors if m["kind"] == "unknown_command"],
                              ["app", "build", "conformance"])

    def test_linked_promise_in_a_pull_request_needs_its_original_scope(self):
        report = json.loads((ROOT / "examples/report-stages-pull-request.json").read_text(encoding="utf-8"))
        promise = next(p for p in report["analysis"]["promises"] if p["id"] == "admin-delete")
        self.assertEqual(guide_score.mismatches_of(report),
                         [{"kind": "change_scope_unknown", "stage": "conformance", "at": promise["id"]}])
        # Still flagged when inspection evidence, a full analysis or no link
        # rules out the special case of a retained, unrelated promise.
        for change in ({"note": "구현 확인이 남았다"}, {"commands": ["C4"]}, {"finding_ids": []}):
            with self.subTest(change=change):
                original = promise.copy()
                promise.update(change)
                self.assertEqual(guide_score.mismatches_of(report)[0]["kind"], "done_with_gaps")
                promise.clear()
                promise.update(original)
        del report["pull_request"]
        self.assertEqual(guide_score.mismatches_of(report)[0]["kind"], "done_with_gaps")

    def test_command_line(self):
        report, out = self.base / "report.json", self.base / "score.json"
        report.write_text(json.dumps(REPORT), encoding="utf-8")
        command = [sys.executable, "-I", str(SCRIPTS / "guide_score.py"), "--report", str(report),
                   "--answers", str(self.answers), "--source", str(self.source), "--out", str(out)]
        run = subprocess.run(command, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(json.loads(out.read_text(encoding="utf-8"))["counts"]["found"], 2)
        # The counts alone are printed: the ids belong with the answers.
        self.assertIn("4개 가운데 2개", run.stdout)
        self.assertNotIn("planted-", run.stdout)
        (self.source / "copied.json").write_bytes(self.answers.read_bytes())
        out.unlink()
        run = subprocess.run(command, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual((run.returncode, run.stdout, out.exists()), (2, "", False))
        self.assertIn("정답", run.stderr)


if __name__ == "__main__":
    unittest.main()

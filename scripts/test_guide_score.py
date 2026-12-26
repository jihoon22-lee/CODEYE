"""TC-1670, TC-1719: compare reports and check the practice app scorer.

The report is the stages example and the answers are made up here for it. The practice app's own answers
are not read.
"""

from __future__ import annotations

import copy
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
sys.path.insert(0, str(SCRIPTS))

import compare_quality
import guide_score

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
        run = subprocess.run(command, check=False, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(json.loads(out.read_text(encoding="utf-8"))["counts"]["found"], 2)
        # The counts alone are printed: the ids belong with the answers.
        self.assertIn("4개 가운데 2개", run.stdout)
        self.assertNotIn("planted-", run.stdout)
        (self.source / "copied.json").write_bytes(self.answers.read_bytes())
        out.unlink()
        run = subprocess.run(command, check=False, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual((run.returncode, run.stdout, out.exists()), (2, "", False))
        self.assertIn("정답", run.stderr)


class ComparisonTests(unittest.TestCase):
    """Only the public example reports and invented, blinded judgments."""

    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name)
        self.first = copy.deepcopy(REPORT)
        self.second = copy.deepcopy(CONTINUED)
        self.repeat = copy.deepcopy(self.second)
        self.repeat["run_id"] = "repeat"
        self.spec = {"before": "before.json", "after": "after.json", "repeat": "again.json", "targets": ["target"]}
        self.manifest = {"projects": [self.spec]}

    def write(self, name, data):
        path = self.root / name
        path.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        return path

    def files(self):
        for name, data in [("before.json", self.first), ("after.json", self.second), ("again.json", self.repeat)]:
            self.write(name, data)

    def compare(self, review=None):
        self.files()
        return compare_quality.compare(self.manifest, self.root, review)

    @staticmethod
    def decisions(report):
        rows = {}
        for item in compare_quality.ITEMS:
            group = report["analysis"]["results"][item]
            for key in group["finding_ids"]:
                rows[key] = {"correct": True, "worthwhile": True, "cause_effect": key, "hits": []}
            for key in group["wrong_finding_ids"] + group.get("fixed_finding_ids", []):
                rows[key] = {"still_occurs": False}
        return rows

    def review(self):
        return {"reviewer": "human", "blinded": True, "runs": {
            report["run_id"]: self.decisions(report) for report in (self.first, self.second)}}

    def test_unjudged_folded_and_hidden(self):
        result = self.compare()
        self.assertFalse(result["sample"]["sufficient_size"])
        # Two folded items are still visible. A hidden human decision is not an exclusion.
        for key, n, excluded in [("before", 11, 1), ("after", 9, 2)]:
            data = result[key]
            self.assertEqual(data["precision"], {"count": 0, "total": n, "unjudged": n,
                                                "percent": None, "status": "unmeasured"})
            self.assertEqual(data["false_exclusions"]["unjudged"], excluded)
            self.assertEqual(data["core_recall"]["unjudged"], 1)
            self.assertIsNone(data["duplicates"]["percent"])
        self.assertEqual(result["pairs"][0]["worthwhile_kept"], "unmeasured")

    def test_criteria_and_same_cause_and_impact(self):
        review = self.review()
        entries = review["runs"][self.second["run_id"]]
        group = self.second["analysis"]["results"]["error"]
        one, two, other = group["finding_ids"][:3]
        for key in (one, two):
            entries[key].update(hits=["target"], cause_effect="shared")
        entries[other].update(correct=False, worthwhile=False)
        entries[group["fixed_finding_ids"][0]]["still_occurs"] = True
        result = self.compare(review)
        now = result["after"]
        self.assertEqual((now["precision"]["count"], now["precision"]["total"]), (8, 9))
        self.assertEqual(now["false_exclusions"]["percent"], 50)
        self.assertEqual(now["duplicates"]["count"], 1)
        self.assertEqual(now["core_recall"]["percent"], 100)
        self.assertEqual(now["worthwhile"]["count"], 7)
        self.assertEqual(result["pairs"][0]["worthwhile_kept"], "missed")
        self.assertEqual(result["before"]["core_recall"]["status"], "missed")

    def test_not_applicable_only_and_repeat_separate(self):
        self.second["analysis"]["stages"][4]["status"] = "not_applicable"
        result = self.compare()
        self.assertEqual(result["after"]["completion"]["total"], 12)
        self.assertEqual(result["after"]["completion"]["count"], 9)
        self.assertEqual(result["pairs"][0]["agreement"], {"count": 12, "total": 13, "status": "met"})
        self.repeat["analysis"]["stages"][0]["status"] = "not_done"
        self.assertEqual(self.compare()["pairs"][0]["agreement"]["status"], "missed")

    def test_thresholds_before_rounding(self):
        for cutoff, maximum in [(95, False), (2, True), (3, True)]:
            rate = compare_quality.rate
            with self.subTest(percent=cutoff):
                self.assertEqual(rate(cutoff, 100, 0, cutoff, maximum=maximum)["status"], "met")
                close = rate(cutoff * 10000 + (1 if maximum else -1), 1000000, 0, cutoff, maximum=maximum)
                self.assertEqual(close["status"], "missed")
                self.assertEqual(rate(0, 0, 0, cutoff, maximum=maximum)["status"], "unmeasured")

    def test_missing_reviews_and_zero_targets(self):
        review = self.review()
        review["reviewer"] = "ai"
        self.spec["targets"] = []
        rows = review["runs"][self.second["run_id"]]
        del rows[self.second["analysis"]["results"]["error"]["finding_ids"][0]]
        result = self.compare(review)
        self.assertEqual(result["sample"]["reviewer"], "ai")
        self.assertEqual(result["after"]["precision"]["unjudged"], 1)
        self.assertIsNone(result["after"]["precision"]["percent"])
        self.assertIsNone(result["before"]["core_recall"]["percent"])
        self.assertEqual(result["after"]["false_exclusions"]["status"], "met")

    def test_evidence_and_earlier_commands(self):
        self.first["analysis"]["commands"][0]["output"] = {"bytes": 20, "not_saved": "too_large"}
        self.first["analysis"]["commands"][1]["output"] = {"bytes": 20, "artifact_id": "absent"}
        self.first["analysis"]["priorities"][0]["finding_id"] = "absent"
        entry = next(f["problem"] for f in self.first["findings"] if f.get("problem", {}).get("verdict") == "reproduced")
        entry["commands"] = ["missing"]
        result = self.compare()
        self.assertEqual(result["before"]["invalid_references"]["count"], 3)
        self.assertEqual(result["before"]["reproduced_without_execution"]["count"], 1)
        prior = result["after"]["reproduced_without_execution"]
        self.assertGreater(prior["unverified_prior"], 0)
        self.assertEqual(prior["status"], "unmeasured")

    def test_no_model_or_repeat_is_not_agreement(self):
        del self.spec["repeat"]
        for report in (self.first, self.second):
            for stage in report["analysis"]["stages"]:
                stage.pop("models", None)
        result = self.compare()
        self.assertEqual(result["sample"]["runs_without_models"], 2)
        self.assertEqual(result["sample"]["repeats"], 0)
        self.assertEqual(result["pairs"][0]["agreement"]["status"], "unmeasured")
        self.assertEqual(result["after"]["completion"]["total"], 13)

    def test_two_empty_runs_cannot_show_model_consistency(self):
        for report in (self.second, self.repeat):
            for stage in report["analysis"]["stages"]:
                stage["status"] = "not_done"
                stage.pop("models", None)
        result = self.compare()
        self.assertEqual(result["pairs"][0]["agreement"], {"count": 13, "total": 13, "status": "unmeasured"})
        self.assertEqual(result["after"]["completion"]["percent"], 0)
        self.assertEqual(result["after"]["invalid_references"]["status"], "unmeasured")

    def test_pr_base_and_head_are_part_of_the_comparison(self):
        for report in (self.first, self.second, self.repeat):
            report["inputs"].update(source_kind="git", commit_sha="d" * 40)
            report["pull_request"] = {"repository": "org/repo", "base_sha": "e" * 40,
                                      "head_sha": "d" * 40, "number": 17}
        self.assertEqual(self.compare()["sample"]["repeats"], 1)
        self.repeat["pull_request"]["base_sha"] = "b" * 40
        with self.assertRaises(compare_quality.Invalid):
            self.compare()

    def test_optional_reference_and_resolution_mismatches(self):
        self.first.pop("observations", None)
        self.first.pop("artifacts", None)
        for row in self.first["findings"]:
            row.pop("observation_ids", None)
        self.first["analysis"]["stages"][0]["recorded"] = False
        before = self.compare()["before"]
        self.assertGreater(before["invalid_references"]["count"], 0)
        self.assertEqual(before["invalid_references"]["status"], "missed")
        self.assertGreater(before["other_review_flags"], 0)

    def put_source(self, report, time, *, mode=420, limitations=None):
        entry = {"path": "sample.txt", "mode": mode, "kind": "file", "size_bytes": 8, "sha256": "1" * 64}
        stored = {"source_fixed_at": time, "kind": "local", "entries": [entry], "limitations": limitations or []}
        raw = json.dumps(stored).encode("utf-8")
        sha = hashlib.sha256(raw).hexdigest()
        report["inputs"]["manifest_sha256"] = sha
        path = self.root / "artifacts" / "sha256" / sha[:2] / sha
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(raw)
        return path

    def test_local_copy_checks_content_and_permissions_across_acquisition_times(self):
        for day, report in enumerate([self.first, self.second, self.repeat], 1):
            self.put_source(report, f"2026-01-0{day}T00:00:00Z")
        with self.assertRaisesRegex(compare_quality.Invalid, "artifact_dirs"):
            self.compare()
        self.manifest["artifact_dirs"] = ["artifacts"]
        self.assertEqual(self.compare()["sample"]["projects"], 1)
        for change in ({"mode": 493}, {"limitations": ["excluded"]}):
            self.put_source(self.repeat, "2026-01-04T00:00:00Z", **change)
            with self.assertRaisesRegex(compare_quality.Invalid, "대상"):
                self.compare()

    def test_local_copy_missing_or_altered_manifest(self):
        self.manifest["artifact_dirs"] = ["artifacts"]
        for report in [self.first, self.second, self.repeat]:
            path = self.put_source(report, "2026-01-01T00:00:00Z")
        path.write_bytes(path.read_bytes() + b" ")
        with self.assertRaisesRegex(compare_quality.Invalid, "해시"):
            self.compare()
        path.unlink()
        with self.assertRaisesRegex(compare_quality.Invalid, "찾을"):
            self.compare()

    def test_refuse_unmatched_inputs(self):
        for change in ("revision", "commit", "project", "run", "stage", "model", "effort", "results"):
            with self.subTest(change=change):
                self.second = copy.deepcopy(CONTINUED)
                if change == "revision":
                    self.second["inputs"]["manifest_sha256"] = "f" * 64
                elif change == "commit":
                    self.second["inputs"].update(source_kind="git", commit_sha="d" * 40)
                elif change == "project":
                    self.second["project"]["name"] = "another"
                elif change == "run":
                    self.second["run_id"] = self.first["run_id"]
                elif change == "stage":
                    self.second["analysis"]["stages"].pop()
                elif change in ("model", "effort"):
                    self.second["analysis"]["stages"][0]["models"][0][change] = "other"
                elif change == "results":
                    self.second["analysis"]["results"]["error"]["finding_ids"].pop()
                with self.assertRaises(compare_quality.Invalid):
                    self.compare()

    def test_refuse_unmatched_judgments(self):
        run = self.second["run_id"]
        for change in ("unknown", "repeat", "blind", "wrong", "target", "type"):
            with self.subTest(change=change):
                review = self.review()
                entries = review["runs"][run]
                one = entries[self.second["analysis"]["results"]["error"]["finding_ids"][0]]
                if change == "unknown":
                    entries["missing"] = {"still_occurs": False}
                elif change == "repeat":
                    review["runs"]["repeat"] = {}
                elif change == "blind":
                    review["blinded"] = False
                elif change == "wrong":
                    one.update(correct=False, hits=["target"])
                elif change == "target":
                    one["hits"] = ["unknown"]
                elif change == "type":
                    one["worthwhile"] = 1
                with self.assertRaises(compare_quality.Invalid):
                    self.compare(review)

    def test_six_pairs_two_repeats_and_exclusions(self):
        projects = []
        for n in range(6):
            p = {"targets": ["target"]}
            for side in ("before", "after", "repeat"):
                if side == "repeat" and n >= 2:
                    continue
                r = copy.deepcopy(REPORT)
                r["inputs"].update(source_kind="git", commit_sha="a" * 40)
                r["project"]["name"] = f"project{n}"
                r["run_id"] = f"{side}-{n}"
                p[side] = self.write(f"{side}-{n}.json", r).name
            projects.append(p)
        manifest = {"projects": projects, "omitted_runs": ["outage"]}
        result = compare_quality.compare(manifest, self.root)
        self.assertTrue(result["sample"]["sufficient_size"])
        self.assertEqual(result["sample"]["omitted_runs"], 1)
        self.assertEqual(result["after"]["completion"]["total"], 6 * 13)
        self.assertEqual(result["after"]["core_recall"]["total"], 6)
        self.assertEqual(result["after"]["precision"]["status"], "unmeasured")
        manifest["omitted_runs"].append("repeat-1")
        with self.assertRaises(compare_quality.Invalid):
            compare_quality.compare(manifest, self.root)

    def test_cli_shows_counts_only_and_rejects_duplicate_keys(self):
        self.files()
        manifest = self.write("cases.json", self.manifest)
        review = self.write("review.json", self.review())
        cmd = [sys.executable, "-I", str(SCRIPTS / "compare_quality.py"), str(manifest), "--review", str(review)]
        result = subprocess.run(cmd, check=True, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual(json.loads(result.stdout)["sample"]["projects"], 1)
        for secret in (self.first["run_id"], self.first["project"]["name"], self.spec["before"]):
            self.assertNotIn(secret, result.stdout)
        review.write_text('{"runs": {}, "runs": {}}', encoding="utf-8")
        result = subprocess.run(cmd, check=False, capture_output=True, text=True, encoding="utf-8", timeout=60)
        self.assertEqual((result.returncode, result.stdout), (2, ""))
        self.assertIn("중복", result.stderr)


if __name__ == "__main__":
    unittest.main()

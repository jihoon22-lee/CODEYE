#!/usr/bin/env python3
"""CI smoke for the evaluation runner and scoring (no product run, no tool, no model).

Fixture reports are synthetic report documents bound to real corpus cases plus one
real tools-condition report captured from the dry run (testdata/quality_eval). Run:
python3 -m unittest discover -s scripts -p test_quality_eval.py -v
"""
from __future__ import annotations

import argparse
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

SCRIPTS = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS))
import quality_eval  # noqa: E402
import quality_score  # noqa: E402

CORPUS = quality_eval.Corpus()
RELAY_SCRIPT = __import__("model_budget_relay").script_sha256()
TESTDATA = SCRIPTS / "testdata/quality_eval"
PACK_ID = "review"


def finding(fid, path, start, end, validation="supported", producer="model", title="A finding title", symbol=None):
    loc = {"snapshot_id": "snap", "path": path, "start_line": start, "end_line": end}
    if symbol:
        loc["symbol"] = symbol
    return {"id": fid, "title": title, "category": "correctness", "severity": "medium", "validation": validation,
            "disposition": "open", "locations": [loc], "evidence": [], "claims": [], "conditions": [],
            "observation_ids": ["obs_1"] if producer == "tool" else [],
            "fingerprint": "fp2:" + fid.ljust(64, "0")[:64],
            "fingerprint_basis": {"producer": producer}}


def report(findings, ai="performed", exposed=2):
    actionable = sum(f["validation"] in ("supported", "reproduced") for f in findings)
    return {"status": "partial", "findings": findings, "tasks": [{"id": "t", "key": "review.investigate", "status": "succeeded", "reason": None}],
            "summary": {"total_findings": len(findings), "actionable_findings": actionable,
                        "pending_candidates": sum(f["validation"] in ("unreviewed", "inconclusive") for f in findings),
                        "refuted_findings": sum(f["validation"] == "refuted" for f in findings), "priorities": []},
            "coverage": {"ai_review": {"status": ai}, "review_calls": [], "llm_exposed_files": exposed}, "limitations": []}


def make_batch(root, name, rows, reports, *, dry_run=False, labels=(), condition="review", pack=PACK_ID):
    batch = Path(root) / name
    (batch / "reports").mkdir(parents=True)
    manifest = {"schema": quality_eval.MANIFEST_SCHEMA, "batch": name, "condition": condition, "dry_run": dry_run,
                "corpus": {"digest": CORPUS.digest}, "pack": {"id": pack, "version": "x"} if pack else None,
                "holdout": {"labels": list(labels)}, "budget": None}
    (batch / "manifest.json").write_text(json.dumps(manifest))
    with open(batch / "rows.jsonl", "w") as f:
        for row in rows:
            case = CORPUS.by_id[row["case"]]
            full = {"repeat": 1, "status": "partial", "invalid": None, "documented": False, "ai_review": "performed",
                    "llm_exposed_files": 2, "wall_s": 10.0, "review_calls": [], "usage": {}, **row}
            full.setdefault("key", quality_eval.key_of(row["case"], row["variant"], full["repeat"]))
            for k in ("language", "kind", "category", "detection"):
                full.setdefault(k, case[k])
            f.write(json.dumps(full) + "\n")
            if full["key"] in reports:
                (batch / "reports" / (full["key"] + ".json")).write_text(json.dumps(reports[full["key"]]))
    return batch


class StatisticsTests(unittest.TestCase):
    def test_wilson_reference_values(self):
        self.assertIsNone(quality_score.wilson(0, 0))
        self.assertEqual(quality_score.wilson(0, 10), [0.0, 0.2775])
        self.assertEqual(quality_score.wilson(5, 10), [0.2366, 0.7634])
        self.assertEqual(quality_score.wilson(10, 10), [0.7225, 1.0])
        p = quality_score.proportion(3, 4, unjudged=2)
        self.assertEqual((p["rate"], p["unjudged"]), (0.75, 2))

    def test_map_range_follows_the_diff(self):
        before = "a\nb\nc\nd\n"
        after = "a\nx\ny\nb\nc\nd\n"
        self.assertEqual(quality_score.map_range(before, after, 3, 3), (5, 5))
        case = CORPUS.by_id["HOLD-GO-06"]
        tg = quality_score.targets(CORPUS, case, "after")
        self.assertEqual(tg[0]["kind"], "after_mapped")
        after_text = CORPUS.render(case, "after")["counters.go"].split("\n")
        self.assertIn("func (c *Counters) Add", after_text[tg[0]["start_line"] - 1])


class ReportStructureTests(unittest.TestCase):
    def test_counts_rejections_errors_and_markers(self):
        report = {"findings": [{"validation": "supported"}, {"validation": "unreviewed"}],
                  "summary": {"total_findings": 2, "actionable_findings": 1, "pending_candidates": 1, "refuted_findings": 0}}
        records = [
            {"outcome": "accepted", "limitations": ["quarantined", "other"],
             "calls": [{"output_errors": ["evidence_missing", "scope_invalid"]}, {"output_errors": ["unknown_code"]}],
             "verifications": [{"limitations": ["reproduction_claim_rejected"]}]},
            {"outcome": "rejected", "calls": [{}]},
        ]
        got = quality_score.report_structure(report, records)
        self.assertEqual(got, {
            "stats_consistent": True, "rejected_outputs": 1,
            "output_errors": {"fabricated_evidence": 1, "scope_violation": 1, "other": 1},
            "markers": {"quarantined": 1, "reproduction_claim_rejected": 1}})
        report["summary"]["actionable_findings"] = 2
        self.assertFalse(quality_score.report_structure(report, [])["stats_consistent"])


    def test_held_back_findings_are_not_counted_by_the_summary(self):
        def row(validation, *limits):
            return {"id": "f", "validation": validation, "disposition": "open", "limitations": list(limits)}

        findings = [row("supported"), row("supported", "hypothesis_not_shipped"), row("inconclusive", "hypothesis_not_shipped"),
                    row("unreviewed", "candidate_not_shipped"), row("inconclusive"), row("refuted", "hypothesis_not_shipped")]

        def structure(version, actionable, pending, refuted=1):
            report = {"builder": {"version": version}, "findings": findings,
                      "summary": {"total_findings": 6, "actionable_findings": actionable, "pending_candidates": pending,
                                  "refuted_findings": refuted}}
            return quality_score.report_structure(report, [])["stats_consistent"]

        self.assertTrue(structure("25", 1, 1))
        self.assertFalse(structure("25", 2, 1))  # the held-back supported hypothesis is not an action item
        self.assertFalse(structure("25", 1, 4))  # nor are the held-back hypothesis and candidate pending
        self.assertFalse(structure("25", 1, 1, refuted=0))  # a refuted finding is still counted
        self.assertTrue(structure("24", 2, 2))  # builder 24 gives the hypothesis string no meaning
        self.assertFalse(structure("24", 1, 1))
        self.assertTrue(structure("23", 2, 3))  # builder 23 neither
        views = [quality_score.finding_view(f, {"builder": {"version": version}}) for version in ("25", "24") for f in findings[:2]]
        self.assertEqual([v["actionable"] for v in views], [True, False, True, True])


class SelectionTests(unittest.TestCase):
    def test_stratified_sample_is_seeded_and_covers_strata(self):
        chosen, record = quality_eval.select(CORPUS, sample=20, seed=3)
        again, _ = quality_eval.select(CORPUS, sample=20, seed=3)
        other, _ = quality_eval.select(CORPUS, sample=20, seed=4)
        self.assertEqual([c["id"] for c in chosen], [c["id"] for c in again])
        self.assertNotEqual([c["id"] for c in chosen], [c["id"] for c in other])
        self.assertEqual(len(chosen), 20)
        strata = record["strata"]
        self.assertEqual(sum(s["selected"] for s in strata.values()), 20)
        self.assertTrue(all(s["selected"] >= 1 for s in strata.values()), strata)  # 18 strata, sample 20
        small, record = quality_eval.select(CORPUS, sample=5, seed=1, languages={"go"})
        self.assertEqual(len(small), 5)
        self.assertEqual({c["language"] for c in small}, {"go"})
        self.assertEqual(len(quality_eval.select(CORPUS)[0]), 55)

    def test_variant_plan_and_repeats(self):
        chosen = [CORPUS.by_id["HOLD-GO-06"], CORPUS.by_id["HOLD-GO-10"]]
        plan = quality_eval.variant_plan(CORPUS, chosen)
        self.assertEqual([(c["id"], v, r) for c, v, r in plan],
                         [("HOLD-GO-06", "before", 1), ("HOLD-GO-06", "after", 1), ("HOLD-GO-10", "before", 1)])
        plan = quality_eval.variant_plan(CORPUS, chosen, {"before"}, repeat=3, repeat_cases={"HOLD-GO-10"})
        self.assertEqual([(c["id"], r) for c, _, r in plan], [("HOLD-GO-06", 1), ("HOLD-GO-10", 1), ("HOLD-GO-10", 2), ("HOLD-GO-10", 3)])


class PlannerTests(unittest.TestCase):
    def test_constants_estimate_and_refusals(self):
        plan = quality_eval.variant_plan(CORPUS, [CORPUS.by_id["HOLD-GO-06"]] * 5)
        est = quality_eval.estimate(plan)
        self.assertEqual(est["variants"], 10)
        self.assertTrue(est["basis"].startswith("constants:"))
        # 5 original roles, a triage call and its verify, up to 2 contract follow-up calls
        # and up to 2 lead follow-up calls per variant
        self.assertEqual(est["upper"]["calls"], 117)
        self.assertAlmostEqual(est["upper"]["ledger_microusd"], 10 * (5 * 1.1 + 2 * 1.1 + 2 + 2) * 22_148 * 1.5, delta=2)
        self.assertLess(est["expected"]["ledger_microusd"], est["upper"]["ledger_microusd"])
        report = {"remaining_microusd": 5_000_000, "max_requests": 200, "requests": 63, "halted": False}
        self.assertEqual(quality_eval.budget_gate(est, report, 1_000_000, 5), [])
        report["remaining_microusd"] = 2_500_000
        self.assertEqual(len(quality_eval.budget_gate(est, report, 1_000_000, 5)), 1)
        report.update(remaining_microusd=9_000_000, requests=150)
        self.assertIn("requests", quality_eval.budget_gate(est, report, 1_000_000, 5)[0])
        report.update(requests=0, halted=True)
        self.assertEqual(quality_eval.budget_gate(est, report, 1_000_000, 5), ["relay_halted"])

    def test_cap_continuations_of_opencode_2x_widen_the_upper(self):
        # OpenCode 2.x sends two continuation requests after a cap stop: the
        # upper (cost and calls the gate admits on) grows by three, expected not.
        plan = quality_eval.variant_plan(CORPUS, [CORPUS.by_id["HOLD-GO-06"]] * 5)
        one, two = quality_eval.estimate(plan), quality_eval.estimate(plan, continuations=2)
        self.assertEqual(two["upper"]["ledger_microusd"], 3 * one["upper"]["ledger_microusd"])
        self.assertEqual(two["expected"], one["expected"])
        self.assertEqual(two["cap_continuations"]["factor"], 3)
        self.assertNotIn("cap_continuations", one)
        with tempfile.TemporaryDirectory() as tmp:
            for answer, want in (("1.19.6", 0), ("opencode v2.4.5", 2), ("opencode v3.0.0", 2), ("not a release", 2)):
                exe = Path(tmp) / "opencode"
                exe.write_text(f"#!/bin/sh\necho '{answer}'\n")
                exe.chmod(0o755)
                self.assertEqual(quality_eval.opencode_continuations(str(exe)), want, answer)
            self.assertEqual(quality_eval.opencode_continuations(None), 0)
            self.assertEqual(quality_eval.opencode_continuations(str(Path(tmp) / "missing")), 2)

    def test_history_from_a_batch(self):
        with tempfile.TemporaryDirectory() as tmp:
            rows = [{"case": "HOLD-GO-06", "variant": "before",
                     "ledger": {"requests": [{"role": "investigate", "input_bytes": 15000, "usage": None},
                                             {"role": "verify", "input_bytes": 21000, "usage": None}]}},
                    {"case": "HOLD-GO-06", "variant": "after", "ledger": {"requests": [{"role": "investigate", "input_bytes": 9000}]}}]
            batch = make_batch(tmp, "h", rows, {}, dry_run=True)
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([batch])
            self.assertEqual(hist["calls_per_variant"], {"investigate": 1.0, "verify": 0.5})
            self.assertEqual(hist["input_bytes_max"]["verify"], 21000)
            plan = quality_eval.variant_plan(CORPUS, [CORPUS.by_id["HOLD-GO-06"]])
            est = quality_eval.estimate(plan, history=hist)
            self.assertEqual(est["per_call_microusd"]["verify"], int(21000 / 3 * 5 + 600 * 10))
            self.assertIsNone(quality_eval.history_profile([]))
            tools = make_batch(tmp, "tools", rows[:1], {}, condition="tools", pack=None)
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                with self.assertRaises(SystemExit):  # a batch without the review pack is not history
                    quality_eval.history_profile([tools])

    def test_variant_with_slices_is_bounded_by_the_ceiling(self):
        # A variant whose earlier real batch made more calls than the pack has
        # roles planned module slices: with repairs it may use the whole
        # per-attempt ceiling.
        with tempfile.TemporaryDirectory() as tmp:
            sliced = [{"role": r, "input_bytes": 20000} for r in ("documents", "investigate", "verify") + ("investigate", "verify") * 3]
            rows = [{"case": "HOLD-GO-06", "variant": "before", "ledger": {"requests": sliced}},
                    {"case": "HOLD-GO-06", "variant": "after", "ledger": {"requests": sliced[:3]}}]
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([make_batch(tmp, "h", rows, {}, dry_run=False)])
            plan = quality_eval.variant_plan(CORPUS, [CORPUS.by_id["HOLD-GO-06"]])
            est = quality_eval.estimate(plan, history=hist, max_calls=40)
            per_call = est["per_call_microusd"]
            self.assertEqual(est["max_calls"], 40)
            self.assertEqual(est["expected"]["calls"], 12)
            self.assertEqual(est["upper"]["calls"], 40 + int(5 * 1.1 + 2 * 1.1 + 2 + 2 + 0.999))
            dearest = max(per_call[r] for r in ("investigate", "verify", "contract", "leads"))
            self.assertGreaterEqual(est["upper"]["ledger_microusd"], int(40 * dearest * 1.5))

    def test_sliced_variant_with_a_dry_run_capture_is_bounded_by_its_planned_calls(self):
        # The dry run of the same selection records the calls each variant
        # plans (slices, their verifies, lead follow-ups, the contract); the
        # upper estimate is those calls with the repair rate and the margin,
        # never above the ceiling, instead of the whole ceiling.
        with tempfile.TemporaryDirectory() as tmp:
            sliced = [{"role": r, "input_bytes": 20000} for r in ("documents", "investigate", "verify") + ("investigate", "verify") * 3]
            rows = [{"case": "HOLD-GO-06", "variant": "before", "ledger": {"requests": sliced}},
                    {"case": "HOLD-GO-06", "variant": "after", "ledger": {"requests": sliced[:3]}}]
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([make_batch(tmp, "capture", rows, {}, dry_run=True)])
            plan = [(CORPUS.by_id["HOLD-GO-06"], "before", 1)]
            est = quality_eval.estimate(plan, history=hist, max_calls=40)
            per_call = est["per_call_microusd"]
            planned = {"documents": 1, "investigate": 4, "verify": 4}
            # The recorded calls with repairs, plus what a real answer may add
            # beyond the fake one: the contract follow-up and the whole run's
            # lead follow-up (two requests each); no triage, so no verify of it.
            self.assertEqual(est["upper"]["calls"], int(9 * 1.1 + 4 + 0.999))
            self.assertEqual(est["upper"]["ledger_microusd"],
                             int(sum(n * 1.1 * per_call[r] * 1.5 for r, n in planned.items())
                                 + 2 * per_call["contract"] * 1.5 + 2 * per_call["leads"] * 1.5))
            self.assertEqual(est["upper_rules"], {"captured_plan": 1})
            # A capture above the ceiling is still bounded by it.
            tight = quality_eval.estimate(plan, history=hist, max_calls=6)
            self.assertEqual(tight["upper"]["calls"], 6)
            dearest = max(per_call[r] for r in ("investigate", "verify", "contract", "leads"))
            self.assertEqual(tight["upper"]["ledger_microusd"], int(6 * dearest * 1.5))
            # The gate keeps refusing a plan the ledger cannot hold.
            report = {"remaining_microusd": est["upper"]["ledger_microusd"] - 1, "max_requests": 200, "requests": 0,
                      "halted": False}
            self.assertEqual(len(quality_eval.budget_gate(est, report, 0, 0)), 1)
            report["remaining_microusd"] += 1
            self.assertEqual(quality_eval.budget_gate(est, report, 0, 0), [])

    def test_sliced_upper_prices_the_ceiling_at_a_dearer_lead_follow_up(self):
        # Lead follow-ups share the ceiling with the slots: when a follow-up
        # request is the dearest, every call of the ceiling is priced at it.
        hist = {"dirs": ["h"], "calls_per_variant": {}, "input_bytes_max": {},
                "usage_mean": {"investigate": (4000, 300), "verify": (5000, 300), "contract": (3000, 200), "leads": (9000, 600)},
                "per_key": {("CASE-1", "after"): {"documents": 1, "investigate": 4, "verify": 4, "leads": 2}}}
        est = quality_eval.estimate([({"id": "CASE-1"}, "after", None)], history=hist, max_calls=40)
        per_call = est["per_call_microusd"]
        self.assertEqual(max(per_call, key=per_call.get), "leads")
        self.assertEqual(est["upper"], {"calls": 40, "ledger_microusd": int(40 * per_call["leads"] * est["margin"])})


class ModelPricingTests(unittest.TestCase):
    """The plan, the admission gate and the in-loop reserve check price a batch at its ledger's model."""

    def case(self):
        return next(iter(CORPUS.by_id.values()))

    def test_estimate_uses_the_given_rates(self):
        plan = quality_eval.variant_plan(CORPUS, [self.case()] * 5)
        openai = quality_eval.estimate(plan)
        self.assertEqual(openai, quality_eval.estimate(plan, prices=(5, 10)))
        self.assertEqual(openai["per_call_microusd"]["verify"], 22_148)  # the measured constant is kept
        opus = quality_eval.estimate(plan, prices=(4, 20))
        self.assertEqual(opus["per_call_microusd"]["verify"], 3_872 * 4 + 279 * 20)
        self.assertEqual(opus["prices_microusd_per_token"], {"input": 4, "output": 20})
        self.assertEqual(opus["upper"]["calls"], openai["upper"]["calls"])
        hist = {"dirs": ["h"], "calls_per_variant": {"investigate": 1.0}, "input_bytes_max": {"verify": 21000},
                "usage_mean": {"investigate": (4000, 300)}, "per_key": {}}
        est = quality_eval.estimate(plan, history=hist, prices=(2, 10))
        self.assertEqual(est["per_call_microusd"]["investigate"], 4000 * 2 + 300 * 10)
        self.assertEqual(est["per_call_microusd"]["verify"], int(21000 / 3 * 2 + 600 * 10))

    def test_ledger_and_model_prices(self):
        import model_budget_relay as gateway
        self.assertEqual(quality_eval.model_prices("codeye-gateway/claude-opus-5-5"), (4, 20))
        self.assertEqual(quality_eval.model_prices("claude-sonnet-5-5"), (2, 10))
        self.assertEqual(quality_eval.model_prices("codeye-gateway/gpt-6.2-sol"), (5, 10))
        with self.assertRaises(SystemExit):
            quality_eval.model_prices("codeye-gateway/claude-opus-5")
        with tempfile.TemporaryDirectory() as tmp:
            for model, kind, prices in (("claude-opus-5-5", gateway.TEST_UPSTREAM_KIND, (4, 20)),
                                        ("claude-sonnet-5-5", gateway.ANTHROPIC, (2, 10)),
                                        ("gpt-6.2-sol", gateway.OPENAI, (5, 10))):
                path = str(Path(tmp, model + ".jsonl"))
                gateway.Ledger(path, cap_microusd=1_000_000, upstream_kind=kind, model=model).close()
                report = quality_eval.ledger_report(path)
                self.assertEqual(quality_eval.ledger_prices(report), prices)
                # plan prices at the ledger and refuses a --model priced otherwise
                argv = ["plan", "--cases", self.case()["id"], "--ledger", path]
                with mock.patch("sys.stdout", new_callable=io.StringIO) as out:
                    quality_eval.main(argv)
                self.assertEqual(json.loads(out.getvalue())["estimate"]["prices_microusd_per_token"],
                                 {"input": prices[0], "output": prices[1]})
                other = "codeye-gateway/" + ("gpt-6.2-sol" if model.startswith("claude") else "claude-opus-5-5")
                with mock.patch("sys.stdout", new_callable=io.StringIO), self.assertRaises(SystemExit):
                    quality_eval.main(argv + ["--model", other])
        with self.assertRaises(SystemExit):
            quality_eval.ledger_prices({})


class DumpComparisonTests(unittest.TestCase):
    """regression_pilot.compare_dumps: the request multisets of two dumps."""

    def test_the_date_of_the_system_prompt_is_no_difference(self):
        import regression_pilot
        with tempfile.TemporaryDirectory() as tmp:
            base, cand = Path(tmp, "base"), Path(tmp, "cand")
            for d, date in ((base, "Thu Nov 26 2026"), (cand, "Fri Nov 27 2026")):
                d.mkdir()
                messages = [{"role": "system", "content": f"You review code.\nToday's date: {date}\n"},
                            {"role": "user", "content": "Role: investigate\n<review-input>{}</review-input>"}]
                (d / "0001.json").write_text(json.dumps({"input": messages}))
            out = regression_pilot.compare_dumps(base, cand)
            self.assertEqual((out["baseline"], out["candidate"], out["only_baseline"], out["only_candidate"]), (1, 1, [], []))
            # Any other difference still counts.
            (cand / "0001.json").write_text(json.dumps({"input": [{"role": "user", "content": "Role: investigate\nanother request"}]}))
            out = regression_pilot.compare_dumps(base, cand)
            self.assertEqual((len(out["only_baseline"]), len(out["only_candidate"])), (1, 1))

    def test_messages_dumps_read_like_responses_dumps(self):
        import regression_pilot
        with tempfile.TemporaryDirectory() as tmp:
            responses, messages = Path(tmp, "responses"), Path(tmp, "messages")
            responses.mkdir()
            messages.mkdir()
            user = "Role: investigate\n<review-input>\n{}\n</review-input>"
            (responses / "0001.json").write_text(json.dumps({"input": [{"role": "system", "content": "You review code."},
                                                                       {"role": "user", "content": user}]}))
            (messages / "0001.json").write_text(json.dumps({"system": "You review code.", "max_tokens": 64,
                                                            "messages": [{"role": "user", "content": user}]}))
            self.assertEqual(regression_pilot.normalized_requests(responses), regression_pilot.normalized_requests(messages))
            self.assertEqual(regression_pilot.normalized_requests(messages)[0][0], "investigate")
            out = Path(tmp, "allow.txt")
            quality_eval.allow_text(out, dumps=[messages])
            self.assertEqual(out.read_text(), "Role: investigate\n\nYou review code.\n")


class DirectModelRunTests(unittest.TestCase):
    """regression_pilot.direct_model: the unmetered direct model run's arguments and refusals."""

    def setUp(self):
        import regression_pilot
        self.pilot = regression_pilot
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.credential = str(Path(self.dir.name, "model.json"))
        self.config = str(Path(self.dir.name, "opencode.json"))
        Path(self.credential).write_text("{}")
        Path(self.config).write_text("{}")

    def env(self, **extra):
        return {"CODEYE_PILOT_DIRECT_MODEL": "local/Local LLM", "CODEYE_PILOT_DIRECT_UNMETERED": "local", **extra}

    def test_without_a_direct_model_nothing_changes(self):
        self.assertIsNone(self.pilot.direct_model({}))
        self.assertIsNone(self.pilot.direct_model({"CODEYE_PILOT_RELAY_FILE": "/x", "CODEYE_PILOT_LEDGER": "/y"}))

    def test_credential_file_and_config_file_give_the_agent_arguments(self):
        run = self.pilot.direct_model(self.env(CODEYE_PILOT_DIRECT_CREDENTIAL_FILE=self.credential))
        self.assertEqual(run["model_args"], ["--model", "local/Local LLM", "--model-credential-file", self.credential])
        run = self.pilot.direct_model(self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config))
        self.assertEqual(run["model_args"], ["--model", "local/Local LLM", "--model-config-file", self.config])
        self.assertIn("not quality evidence", run["label"])
        # agent-settings.json keeps the model and the kind of file, never the file's path.
        self.assertEqual(run["recorded_args"], ["--model", "local/Local LLM", "--model-config-file"])
        self.assertNotIn(self.config, json.dumps(run["recorded_args"]))
        self.assertNotIn("relay", " ".join(run["model_args"]))

    def test_the_refusal_says_why_before_anything_is_created(self):
        with self.assertRaises(SystemExit) as stop:
            self.pilot.direct_model({"CODEYE_PILOT_DIRECT_MODEL": "local/Local LLM", "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config})
        self.assertIn("budget ledger", str(stop.exception))
        self.assertIn("CODEYE_PILOT_DIRECT_UNMETERED", str(stop.exception))

    def test_the_model_must_name_a_provider_and_a_model(self):
        # A name without a slash would also pass the unmetered check when the operator repeats it, so the form
        # is checked before that declaration is read.
        for model in ("foo", "local/", "/model", "local/ ", "/"):
            env = {"CODEYE_PILOT_DIRECT_MODEL": model, "CODEYE_PILOT_DIRECT_UNMETERED": model.partition("/")[0],
                   "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}
            with self.subTest(model=model), self.assertRaises(SystemExit) as stop:
                self.pilot.direct_model(env)
            self.assertIn("PROVIDER/MODEL", str(stop.exception))

    def test_a_provider_that_bills_is_refused_whatever_is_declared(self):
        for provider in ("openai", "anthropic", "opencode", "codeye-gateway", "OpenAI"):
            env = {"CODEYE_PILOT_DIRECT_MODEL": provider + "/some-model", "CODEYE_PILOT_DIRECT_UNMETERED": provider,
                   "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}
            with self.subTest(provider), self.assertRaises(SystemExit) as stop:
                self.pilot.direct_model(env)
            self.assertIn("bills" if provider != "codeye-gateway" else "relay", str(stop.exception))

    def test_direct_reading_is_accepted_for_a_configuration_file(self):
        # The product allows direct reading of a model chosen from an OpenCode configuration file
        # (roles.go exploreSettingsError), so the run gives the same arguments with it on.
        run = self.pilot.direct_model(self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config), ("investigate", "verify"))
        self.assertEqual(run["model_args"], ["--model", "local/Local LLM", "--model-config-file", self.config])
        self.assertEqual(run["recorded_args"], ["--model", "local/Local LLM", "--model-config-file"])

    def test_direct_reading_arguments_are_the_relay_modes(self):
        # One code path: the switch and the budget become agent arguments through the function the
        # relay mode uses, from the same environment variables.
        import quality_eval
        environ = {"CODEYE_PILOT_MODEL_EXPLORE": "1", "CODEYE_PILOT_MODEL_EXPLORE_BUDGET": '{"tool_calls": 12}'}
        budget, timeout = self.pilot.pilot_settings(environ)
        self.assertEqual(quality_eval.exploring_roles(budget), ("investigate", "verify"))
        args = quality_eval.agent_setting_args(budget, timeout)
        self.assertIn("--model-explore", args)
        self.assertIn("--model-explore-budget", args)
        self.assertEqual(json.loads(args[args.index("--model-explore-budget") + 1])["tool_calls"], 12)
        explorers = quality_eval.exploring_roles(budget)
        self.assertEqual(self.pilot.direct_model(self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config), explorers)["model"],
                         "local/Local LLM")

    def test_review_path_variable(self):
        # CODEYE_PILOT_REVIEW_PATH becomes the agents' --model-review-path through the function
        # the relay mode uses; auto, the default (also when unset), passes nothing; an explicit
        # excerpt is passed on; another value stops the run.
        import quality_eval
        budget, timeout = self.pilot.pilot_settings({"CODEYE_PILOT_REVIEW_PATH": "direct"})
        args = quality_eval.agent_setting_args(budget, timeout)
        self.assertEqual(args[args.index("--model-review-path") + 1], "direct")
        budget, timeout = self.pilot.pilot_settings({"CODEYE_PILOT_REVIEW_PATH": "excerpt"})
        args = quality_eval.agent_setting_args(budget, timeout)
        self.assertEqual(args[args.index("--model-review-path") + 1], "excerpt")
        for unset in ({}, {"CODEYE_PILOT_REVIEW_PATH": "auto"}):
            budget, timeout = self.pilot.pilot_settings(unset)
            self.assertNotIn("--model-review-path", quality_eval.agent_setting_args(budget, timeout))
        with self.assertRaises(SystemExit):
            self.pilot.pilot_settings({"CODEYE_PILOT_REVIEW_PATH": "sideways"})

    def test_recheck_static_off_variable(self):
        # CODEYE_PILOT_RECHECK_STATIC_OFF=1 becomes the agents' --model-recheck-static-off; the
        # default (on) passes nothing; another value stops the run.
        import quality_eval
        budget, timeout = self.pilot.pilot_settings({"CODEYE_PILOT_REVIEW_PATH": "direct", "CODEYE_PILOT_RECHECK_STATIC_OFF": "1"})
        self.assertIn("--model-recheck-static-off", quality_eval.agent_setting_args(budget, timeout))
        budget, timeout = self.pilot.pilot_settings({"CODEYE_PILOT_REVIEW_PATH": "direct", "CODEYE_PILOT_RECHECK_STATIC_OFF": "0"})
        self.assertNotIn("--model-recheck-static-off", quality_eval.agent_setting_args(budget, timeout))
        with self.assertRaises(SystemExit):
            self.pilot.pilot_settings({"CODEYE_PILOT_RECHECK_STATIC_OFF": "yes"})

    def test_direct_reading_with_a_credential_file_names_the_product_rule(self):
        with self.assertRaises(SystemExit) as stop:
            self.pilot.direct_model(self.env(CODEYE_PILOT_DIRECT_CREDENTIAL_FILE=self.credential), ("investigate",))
        self.assertIn("exploreSettingsError", str(stop.exception))
        self.assertIn("OpenAI or Anthropic credential", str(stop.exception))
        self.assertIn("CODEYE_PILOT_DIRECT_CONFIG_FILE", str(stop.exception))

    def test_refusals(self):
        for name, env, explorers in (
            ("no file", self.env(), ()),
            ("both files", self.env(CODEYE_PILOT_DIRECT_CREDENTIAL_FILE=self.credential, CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config), ()),
            ("relay", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config, CODEYE_PILOT_RELAY_FILE="/r"), ()),
            ("ledger", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config, CODEYE_PILOT_LEDGER="/l"), ()),
            ("direct reading with a credential file", self.env(CODEYE_PILOT_DIRECT_CREDENTIAL_FILE=self.credential), ("investigate",)),
            ("direct reading, relative configuration file", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE="opencode.json"), ("investigate",)),
            ("direct reading with the relay's provider", {"CODEYE_PILOT_DIRECT_MODEL": "codeye-gateway/m", "CODEYE_PILOT_DIRECT_UNMETERED": "codeye-gateway",
                                                          "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}, ("investigate",)),
            ("direct reading without the declaration", {"CODEYE_PILOT_DIRECT_MODEL": "local/Local LLM", "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}, ("investigate",)),
            ("direct reading with a relay", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config, CODEYE_PILOT_RELAY_FILE="/r"), ("investigate",)),
            ("relative file", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE="opencode.json"), ()),
            ("missing file", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config + ".none"), ()),
            ("file without model", {"CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}, ()),
            ("no declaration", {"CODEYE_PILOT_DIRECT_MODEL": "local/Local LLM", "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}, ()),
            ("another provider declared", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config, CODEYE_PILOT_DIRECT_UNMETERED="openai"), ()),
            ("empty declaration", self.env(CODEYE_PILOT_DIRECT_CONFIG_FILE=self.config, CODEYE_PILOT_DIRECT_UNMETERED=""), ()),
            ("the relay's provider", {"CODEYE_PILOT_DIRECT_MODEL": "codeye-gateway/m", "CODEYE_PILOT_DIRECT_UNMETERED": "codeye-gateway",
                                      "CODEYE_PILOT_DIRECT_CONFIG_FILE": self.config}, ()),
        ):
            with self.subTest(name), self.assertRaises(SystemExit):
                self.pilot.direct_model(env, explorers)


class DirectReadingProofTests(unittest.TestCase):
    """regression_pilot.direct_reading_proof: what a direct model run's reports show of direct reading."""

    def setUp(self):
        import regression_pilot
        self.pilot = regression_pilot
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.out = Path(self.dir.name)
        self.rows = []

    def report(self, case, calls, served=0):
        """A report of case with calls, each (role, turns, tool_calls) of a sent call, and served reads."""
        review_calls = [{"role": role, "request_sha256": "a" * 64, "outcome": "accepted",
                         **({"turns": turns} if turns else {}), **({"tool_calls": used} if used else {})}
                        for role, turns, used in calls]
        body = {"coverage": {"review_calls": review_calls}}
        if any(t for _, t, _ in calls):
            body["code_review"] = {"exploration": {"roles": [{"role": "investigate", "calls": 1, "reads_served": served}]}}
        (self.out / (case + ".json")).write_text(json.dumps(body))
        self.rows.append({"case": case})

    def proof(self, explorers=("investigate", "verify")):
        return self.pilot.direct_reading_proof(self.rows, self.out, explorers)

    def test_every_direct_reading_call_used_tools(self):
        self.report("Q01-before", [("investigate", 3, 2), ("verify", 2, 1)], served=3)
        self.report("Q02-after", [("investigate", 2, 4)], served=2)
        proof = self.proof()
        self.assertEqual(proof["verdict"], "verified")
        self.assertEqual({k: proof[k] for k in ("exploring_role_calls", "direct_reading_calls", "calls_with_tool_calls", "tool_calls", "reads_served")},
                         {"exploring_role_calls": 3, "direct_reading_calls": 3, "calls_with_tool_calls": 3, "tool_calls": 7, "reads_served": 5})
        self.assertEqual(proof["roles"]["verify"]["tool_calls"], 1)
        self.assertIn("verified", self.pilot.direct_reading_line(proof))
        self.assertNotIn("(", self.pilot.direct_reading_line(proof))

    def test_some_calls_used_no_tool(self):
        self.report("Q01-before", [("investigate", 3, 2), ("investigate", 1, 0)], served=1)
        proof = self.proof()
        self.assertEqual(proof["verdict"], "partial")
        self.assertEqual((proof["direct_reading_calls"], proof["calls_with_tool_calls"], proof["tool_calls"]), (2, 1, 2))
        self.assertIn("in part", self.pilot.direct_reading_line(proof))

    def test_no_call_used_a_tool_is_not_verified(self):
        self.report("Q01-before", [("investigate", 1, 0), ("verify", 1, 0)], served=0)
        proof = self.proof()
        self.assertEqual(proof["verdict"], "no_tool_calls")
        self.assertEqual((proof["direct_reading_calls"], proof["calls_with_tool_calls"], proof["tool_calls"], proof["reads_served"]), (2, 0, 0, 0))
        self.assertIn("did not read directly", self.pilot.direct_reading_line(proof))

    def test_tools_without_a_served_read_are_not_verified(self):
        self.report("Q01-before", [("investigate", 2, 2)], served=0)
        self.assertEqual(self.proof()["verdict"], "no_reads_served")

    def test_no_exploring_call_at_all(self):
        # Calls of the exploring roles without turns and calls of other roles are no direct reading;
        # a report may have no call at all, and a run no report.
        self.report("Q01-before", [("investigate", 0, 0), ("verify", 0, 0), ("leads", 2, 3)])
        self.report("Q02-after", [])
        proof = self.proof()
        self.assertEqual(proof["verdict"], "no_exploring_calls")
        self.assertEqual((proof["exploring_role_calls"], proof["direct_reading_calls"], proof["tool_calls"]), (2, 0, 0))
        self.assertEqual(self.pilot.direct_reading_proof([], self.out, ("investigate",))["verdict"], "no_exploring_calls")

    def test_unsent_calls_purpose_exchanges_and_other_roles_are_not_counted(self):
        calls = [{"role": "investigate", "turns": 2, "tool_calls": 2, "request_sha256": "b" * 64},
                 {"role": "investigate", "turns": 2, "tool_calls": 5},
                 {"role": "investigate", "request_sha256": "b" * 64, "purpose": "contract_comparisons"},
                 {"role": "verify", "turns": 4, "tool_calls": 9, "request_sha256": "b" * 64}]
        (self.out / "Q01-before.json").write_text(json.dumps({"coverage": {"review_calls": calls}, "code_review": {"exploration": {
            "roles": [{"role": "investigate", "reads_served": 1}, {"role": "verify", "reads_served": 7}]}}}))
        self.rows.append({"case": "Q01-before"})
        proof = self.proof(("investigate",))
        self.assertEqual((proof["exploring_role_calls"], proof["direct_reading_calls"], proof["tool_calls"], proof["reads_served"]), (1, 1, 2, 1))
        self.assertEqual(list(proof["roles"]), ["investigate"])

    def test_a_missing_report_file_is_skipped(self):
        self.rows.append({"case": "git"})
        self.assertEqual(self.proof()["verdict"], "no_exploring_calls")

    def test_the_verdicts_are_all_described(self):
        self.assertEqual(set(self.pilot.DIRECT_READING_VERDICTS), {"verified", "partial", "no_reads_served", "no_tool_calls", "no_exploring_calls"})


class RegressionPilotCoverageTests(unittest.TestCase):
    """check_coverage: the conditions registered before a paid run with slices."""

    def setUp(self):
        import regression_pilot
        from bundle_checks.review import pack_selection
        self.rp = regression_pilot
        self.digests = {r: v["digest"] for r, v in pack_selection(("go",))[1].items()}
        self.tmp = tempfile.TemporaryDirectory()
        self.out = Path(self.tmp.name)
        (self.out / "pilot").mkdir()
        (self.out / "Q01-before.json").write_text(json.dumps({"coverage": {"review_calls": []}}))

    def tearDown(self):
        self.tmp.cleanup()

    def test_kept_records_of_every_schema_version(self):
        # A kept record of any schema version counts; current records are 0.7
        # (whole run, slices), 0.8 (diagnostic triage) and 0.9 (investigations
        # that name leads, lead follow-ups) and 0.10 (direct review sessions).
        schema = json.loads((SCRIPTS.parent / "schemas/review-record.schema.json").read_text())
        versions = schema["$defs"]["excerpt_record"]["properties"]["schema_version"]["enum"] + [schema["$defs"]["session_record"]["properties"]["schema_version"]["const"]]
        self.assertEqual(list(self.rp.RECORD_VERSIONS), versions)
        for version, name in (("0.7", "investigate.s001"), ("0.8", "triage.t001"), ("0.9", "leads.s001"), ("0.10", "session.d01")):
            (self.out / "pilot" / (name + ".json")).write_text(json.dumps({"schema_version": version, "stage": name.split(".")[0]}))
        records, _ = self.rp._kept_docs(self.out / "pilot")
        self.assertEqual(sorted(r["schema_version"] for r in records), ["0.10", "0.7", "0.8", "0.9"])

    def record(self, name, stage, files, calls, slice_key=None, line=1):
        doc = {"schema_version": "0.3" if slice_key else "0.2", "stage": stage, "calls": [{}] * calls,
               "evidence": [{"path": p, "kind": "code", "origin": "context", "start_line": line, "end_line": line} for p in files]}
        if slice_key:
            doc["slice"] = {"key": slice_key, "modules": ["go:."]}
        (self.out / "pilot" / (name + ".json")).write_text(json.dumps(doc))

    def rows(self, exhausted=("s003",), regression_tasks=("review.investigate",)):
        tasks = [{"key": k, "status": "succeeded", "reason": None} for k in ("review.investigate", "review.verify", "review.scope")]
        for key in ("s001", "s002", "s003"):
            status = "budget_exhausted" if key in exhausted else "succeeded"
            tasks += [{"key": f"review.{s}.{key}", "status": status, "reason": None} for s in ("investigate", "verify")]
        regression = {"case": "Q01-before", "tasks": [{"key": k, "status": "succeeded", "reason": None} for k in regression_tasks],
                      "review_calls": [{"role": "investigate", "pack_sha256": self.digests["investigate"]}]}
        return [regression, {"case": "pilot", "status": "completed", "ai_review": "performed", "tasks": tasks}]

    def check(self, rows, exposed=12, max_calls=99, ledger=None, calls_used=9, ledger_sent=5, required=(), limitations=(), calls=(), sent=(),
              purposes=()):
        tasks = [dict(t, required_for_verdict=t["key"] in required) for t in rows[1]["tasks"]]
        review_calls = [{"task_key": k} for k in calls] + [{"task_key": k, "request_sha256": "0" * 64} for k in sent] + [
            {"task_key": "review.investigate", "purpose": p, "request_sha256": "0" * 64} for p in purposes]
        report = {"tasks": tasks, "limitations": list(limitations),
                  "coverage": {"llm_exposed_files": exposed, "review_calls": review_calls},
                  "code_review": {"ledger": {"calls_used": calls_used, "max_calls": max_calls, "status": "partial", "modules": [{"files_sent_to_model": ledger_sent}]}}}
        (self.out / "pilot.json").write_text(json.dumps(report))
        (self.out / "pilot" / "scope.json").write_text(json.dumps({"kind": "review_scope", "budget": {"max_calls": max_calls}}))
        return self.rp.check_coverage(rows, self.out, SCRIPTS.parent, max_calls, ledger)

    def write_pilot(self):
        self.record("investigate", "investigate", ["a.go", "b.go"], 1)
        self.record("verify", "verify", [], 1)
        self.record("investigate.s001", "investigate", ["c.go"], 1, "s001")
        self.record("verify.s001", "verify", [], 1, "s001")
        self.record("investigate.s002", "investigate", ["d.go", "e.go"], 3, "s002")

    def test_conditions_hold(self):
        self.write_pilot()
        failures, pilot = self.check(self.rows())
        self.assertEqual(failures, [])
        self.assertEqual((pilot["recorded_calls"], pilot["calls_used"], pilot["overview_files"], pilot["files_sent_by_records"], pilot["slices_admitted"]), (7, 9, 2, 5, 2))
        self.assertEqual(pilot["dry_run_expected"], [])

    def test_each_condition_fails(self):
        self.write_pilot()
        rows = self.rows(regression_tasks=("review.investigate", "review.scope"))
        rows[0]["tasks"].append({"key": "review.investigate.s001", "status": "skipped_policy", "reason": "no_review_scope"})
        self.assertEqual(self.check(rows)[0], [])
        rows[0]["tasks"][-1]["status"] = "succeeded"
        self.assertIn("unnecessary or incomplete follow-up", self.check(rows)[0][0])
        case = self.out / "Q01-before.json"
        case.write_text(json.dumps({"coverage": {"review_calls": [{"task_key": "review.investigate.s001"}]}}))
        self.assertIn("unexpected model calls", self.check(self.rows())[0][0])
        case.write_text(json.dumps({"coverage": {"review_calls": []}}))
        rows = self.rows()
        rows[0]["review_calls"][0]["pack_sha256"] = "0" * 64
        self.assertIn("pack digest", self.check(rows)[0][0])
        self.assertIn("above the ceiling", " ".join(self.check(self.rows(), max_calls=6, calls_used=7)[0]))
        self.assertTrue(any("calls_used None" in f for f in self.check(self.rows(), calls_used=None)[0]))
        self.assertIn("llm_exposed_files", self.check(self.rows(), exposed=2)[0][0])
        self.assertIn("ledger files sent", self.check(self.rows(), ledger_sent=2)[0][0])
        self.assertIn("did not read", self.check(self.rows(), limitations=("unrecognized_artifact:review.scope",))[0][0])
        self.assertIn("with a record", self.check(self.rows(exhausted=("s002",)))[0][0])
        self.assertIn("with a record or a call", self.check(self.rows(), calls=("review.investigate.s003",))[0][0])
        # A paid run (no test ledger): the fake-upstream and host causes are failures.
        rows = self.rows()
        rows[1]["status"] = "partial"
        rows[1]["tasks"] += [{"key": "review.interpret", "status": "failed", "reason": "review_output_invalid"},
                             {"key": "ruff", "status": "unsupported", "reason": "tool_not_configured"}]
        self.assertIn("status partial", self.check(rows, exposed=None, required=("ruff",))[0][0])
        # A dry run: they are expected and listed; another cause still fails.
        test = self.out / "test-ledger.jsonl"
        test.write_text(json.dumps({"type": "header", "upstream": "test-loopback"}) + "\n")
        failures, pilot = self.check(rows, exposed=None, required=("ruff",), ledger=test)
        self.assertEqual(failures, [])
        self.assertEqual(len(pilot["dry_run_expected"]), 2)
        rows[1]["tasks"].append({"key": "go-vet", "status": "failed", "reason": "toolchain_mismatch"})
        self.assertIn("status partial", self.check(rows, exposed=None, required=("ruff", "go-vet"), ledger=test)[0][0])
        self.record("investigate.s002", "investigate", ["a.go"], 1, "s002", line=8)
        self.assertEqual(self.check(self.rows(), ledger_sent=3)[0], [])
        self.record("investigate.s002", "investigate", ["a.go"], 1, "s002")
        self.assertIn("two investigate requests", self.check(self.rows())[0][0])
        ledger = self.out / "ledger.jsonl"
        ledger.write_text(json.dumps({"type": "header", "upstream": "test-loopback"}) + "\n" + json.dumps({"type": "refused", "code": "budget_exhausted"}) + "\n")
        self.assertTrue(any("refused" in f for f in self.check(self.rows(), ledger=ledger)[0]))


    def test_lead_followups(self):
        # A follow-up session sends the original candidates' code again by
        # design: its record is outside the repeated-lines rule, and the lines
        # of the excerpts it resolved count separately.
        self.write_pilot()

        def lead(name, slice_key, again, new):
            doc = {"schema_version": "0.9", "stage": "leads", "calls": [{}],
                   "evidence": [{"id": "ev_again", "path": again, "kind": "code", "origin": "context", "start_line": 1, "end_line": 1},
                                {"id": "ev_new", "path": new, "kind": "code", "origin": "context", "start_line": 3, "end_line": 5}],
                   "lead_followup": {"leads": ["lead_1"], "sent_evidence_ids": ["ev_again", "ev_new"], "new_evidence_ids": ["ev_new"],
                                     "new_lines": 3, "dispositions": []}}
            if slice_key:
                doc["slice"] = {"key": slice_key, "modules": ["go:."]}
            (self.out / "pilot" / (name + ".json")).write_text(json.dumps(doc))

        lead("leads", None, "a.go", "f.go")
        lead("leads.s001", "s001", "c.go", "c.go")
        rows = self.rows()
        rows[1]["tasks"] += [{"key": "review.leads", "status": "succeeded", "reason": None},
                             {"key": "review.leads.s001", "status": "succeeded", "reason": None},
                             {"key": "review.leads.s002", "status": "skipped_policy", "reason": "no_leads"},
                             {"key": "review.leads.s003", "status": "skipped_policy", "reason": "leads_not_admitted"},
                             {"key": "review.leads.s004", "status": "skipped_policy", "reason": "leads_slot_not_run"}]
        sent = ("review.investigate", "review.leads", "review.leads.s001")
        failures, pilot = self.check(rows, sent=sent)
        self.assertEqual(failures, [])
        self.assertEqual((pilot["lead_tasks"], pilot["lead_tasks_refused"], pilot["lead_records"], pilot["lead_calls"]), (5, 2, 2, 2))
        self.assertEqual(pilot["lead_tasks_by_status"], {"skipped_policy/leads_not_admitted": 1, "skipped_policy/leads_slot_not_run": 1,
                                                         "skipped_policy/no_leads": 1, "succeeded": 2})
        # f.go:3-5 and c.go:3-5 are new; c.go:1 and a.go:1 were investigated.
        self.assertEqual((pilot["lead_new_lines"], pilot["lead_lines_not_investigated"], pilot["new_source_lines"]), (6, 6, 3))
        # llm_exposed_files covers the follow-up's f.go too.
        self.assertIn("below 6 distinct files", self.check(rows, exposed=5, sent=sent)[0][0])
        # calls_used counts the follow-up calls.
        self.assertIn("below the 3 sent review calls", self.check(rows, calls_used=2, sent=sent)[0][0])
        # The purpose exchanges' calls are outside the ceiling; another purpose's call is not.
        self.assertEqual(self.check(rows, calls_used=3, sent=sent, purposes=("contract_comparisons", "defect_perspectives"))[0], [])
        self.assertIn("below the 4 sent review calls", self.check(rows, calls_used=3, sent=sent, purposes=("workflow_selection",))[0][0])
        # A follow-up the ceiling refused has no call and no record.
        self.assertIn("with a record or a call", self.check(rows, calls=("review.leads.s003",), sent=sent)[0][0])
        self.assertIn("with a record or a call", self.check(rows, calls=("review.leads.s004",), sent=sent)[0][0])
        # A follow-up the investigation did not need is no refusal: a call
        # under it is not this check's failure.
        self.assertEqual(self.check(rows, calls=("review.leads.s002",), sent=sent)[0], [])
        rows[1]["tasks"][-5].update(status="skipped_policy", reason="leads_not_admitted")
        self.assertIn("['review.leads']", self.check(rows, sent=sent[:1])[0][0])
        # A short synthetic case: its slot follow-ups end like its slots.
        regression = self.rows(regression_tasks=("review.investigate", "review.scope", "review.leads"))
        regression[0]["tasks"].append({"key": "review.leads.s001", "status": "skipped_policy", "reason": "no_review_scope"})
        self.assertEqual(self.check(regression)[0], [])
        regression[0]["tasks"][-1].update(status="skipped_policy", reason="no_leads")
        self.assertIn("incomplete follow-up review.leads.s001", self.check(regression)[0][0])
        (self.out / "Q01-before.json").write_text(json.dumps({"coverage": {"review_calls": [{"task_key": "review.leads.s001"}]}}))
        self.assertIn("unexpected model calls", self.check(self.rows())[0][0])

    def test_exploring_runs_pin_the_exploration_digest_and_need_tools_on_every_exploring_request(self):
        from bundle_checks.review import pack_selection
        explored = pack_selection(("go",), exploration=True)[1]
        self.assertNotEqual(explored["investigate"]["digest"], self.digests["investigate"])
        self.assertIn("exploration.md", explored["investigate"]["files"])
        self.write_pilot()
        rows = self.rows()
        rows[0]["review_calls"] = [{"role": "investigate", "pack_sha256": explored["investigate"]["digest"]},
                                   {"role": "documents", "pack_sha256": self.digests["documents"]}]
        ledger = self.out / "ledger.jsonl"

        def write_ledger(*tools):
            lines = [{"type": "header", "upstream": "test-loopback"}]
            for i, n in enumerate(tools):
                lines.append({"type": "reserve", "id": str(i), "role_hint": "investigate", "api": "messages",
                              "conversation": f"c{i}", "turn": 1, "tools": n})
            lines.append({"type": "reserve", "id": "d", "role_hint": "documents", "api": "messages", "conversation": "d", "turn": 1})
            ledger.write_text("".join(json.dumps(x) + "\n" for x in lines))

        write_ledger(3, 3)

        def check(explorers):
            self.check(rows, ledger=ledger)  # writes the pilot report
            return self.rp.check_coverage(rows, self.out, SCRIPTS.parent, 99, ledger, explorers=explorers)
        failures, pilot = check(("investigate", "verify"))
        self.assertEqual(failures, [])
        self.assertEqual(pilot["exploring_turns"], 2)
        # The same digest without exploration is not the pinned one.
        self.assertIn("is not the pinned", check(())[0][0])
        write_ledger(3, 0)
        self.assertIn("without the platform tools", check(("investigate", "verify"))[0][-1])

    def test_direct_review_path_calls_pin_the_digest_of_the_texts_they_send(self):
        from bundle_checks.review import review_path_roles
        path = review_path_roles()
        # The files each call sends (internal/worker/review: sessionTask, recheckTask).
        self.assertEqual(path["session"]["code"]["files"],
                         ["direct-review.md", "direct-timeout-followup.md", "direct-wrapup.md", "pack.yaml"])
        self.assertEqual(path["session"]["documents"]["files"],
                         ["direct-review-docs.md", "direct-timeout-followup.md", "direct-wrapup.md", "pack.yaml"])
        self.assertEqual(path["recheck"]["candidate"]["files"],
                         ["pack.yaml", "recheck-answers-limit.md", "recheck-answers.md", "recheck-compare.md", "recheck-format.md",
                          "recheck-limit.md", "recheck-parse.md", "recheck-questions-fix.md", "recheck-questions.md"])
        self.assertEqual(path["recheck"]["static"]["files"],
                         ["pack.yaml", "recheck-answers-limit.md", "recheck-answers.md", "recheck-limit.md", "recheck-parse.md",
                          "recheck-questions-fix.md", "recheck-static-compare.md", "recheck-static-format.md",
                          "recheck-static-questions.md"])
        self.assertEqual(len({s["digest"] for kinds in path.values() for s in kinds.values()} | set(self.digests.values())),
                         4 + len(self.digests))
        code, docs = path["session"]["code"]["digest"], path["session"]["documents"]["digest"]
        candidate, static = path["recheck"]["candidate"]["digest"], path["recheck"]["static"]["digest"]
        self.write_pilot()

        def failures(calls, kinds=None, options=()):
            rows = self.rows()
            rows[0]["review_calls"] += [{"role": r, "task_key": k, "pack_sha256": d} for r, k, d in calls]
            if kinds:
                rows[0]["session_kinds"] = kinds
            self.check(rows)  # writes the pilot report
            return self.rp.check_coverage(rows, self.out, SCRIPTS.parent, 99, None, options=options)[0]

        calls = [("session", "review.session.d01", code), ("session", "review.session.d02", code),
                 ("session", "review.session.d03", docs), ("recheck", "review.recheck.r001", candidate),
                 ("recheck", "review.recheck.o001", static)]
        self.assertEqual(failures(calls), [])
        self.assertEqual(failures(calls, {"d01": "code", "d02": "code", "d03": "documents"}), [])
        # With the review options on, the sessions and rechecks keep their own selections.
        self.assertEqual(failures(calls, options=("model_investigation_split",)), [])
        # A session whose recorded kind sends the other text, a recheck of the other list, a role's digest.
        self.assertIn("session review.session.d03 pack digest", failures(calls, {"d03": "code"})[0])
        self.assertIn("recheck review.recheck.o001 pack digest", failures([("recheck", "review.recheck.o001", candidate)])[0])
        self.assertIn("recheck review.recheck.r001 pack digest", failures([("recheck", "review.recheck.r001", static)])[0])
        self.assertIn("is not the pinned", failures([("session", "review.session.d01", self.digests["investigate"])])[0])
        # The roles of the excerpt path keep their pinned digest.
        self.assertIn("investigate pack digest", failures([("investigate", "review.investigate", code)])[0])

    def test_explored_lines_and_replaced_follow_ups_are_no_repeat_and_no_refusal(self):
        self.write_pilot()
        # The slot investigation read a.go:1 (sent by the overview) through the tools.
        doc = json.loads((self.out / "pilot" / "investigate.s001.json").read_text())
        doc["evidence"].append({"path": "a.go", "kind": "code", "origin": "explored", "start_line": 1, "end_line": 1})
        (self.out / "pilot" / "investigate.s001.json").write_text(json.dumps(doc))
        rows = self.rows()
        rows[1]["tasks"].append({"key": "review.leads.s001", "status": "skipped_policy", "reason": "leads_replaced_by_exploration"})
        failures, pilot = self.check(rows)
        self.assertEqual(failures, [])
        self.assertEqual((pilot["lead_tasks_refused"], pilot["lead_tasks_by_status"]),
                         (0, {"skipped_policy/leads_replaced_by_exploration": 1}))
        # The same line planned twice (origin context) is still a repeat.
        doc["evidence"][-1]["origin"] = "context"
        (self.out / "pilot" / "investigate.s001.json").write_text(json.dumps(doc))
        self.assertIn("same source lines", " ".join(self.check(rows)[0]))

    def test_an_exploring_run_needs_the_relay_ledger(self):
        with self.assertRaisesRegex(SystemExit, "CODEYE_PILOT_LEDGER"):
            self.rp.require_ledger(("investigate",), {})
        self.rp.require_ledger(("investigate",), {"CODEYE_PILOT_LEDGER": "/l"})
        self.rp.require_ledger((), {})

    def test_option_digests_pin_the_calls_of_the_comparison_candidates(self):
        from bundle_checks.review import pack_selection
        _, roles = pack_selection(("go",))
        self.assertEqual(self.rp.option_digests(roles, []), {})
        example = json.loads((SCRIPTS.parent / "examples/options/investigate.json").read_text())
        options = ["model_" + name for name in example["review_options"]]
        allowed = self.rp.option_digests(roles, options)
        for call in example["calls"]:
            key = ("investigate", call.get("purpose") or "", True)
            self.assertIn(call["pack_sha256"], allowed[key], key)
            # Each exchange's selection is its own: never another exchange's, never the plain one.
            for other in allowed:
                if other[0] == "investigate" and other[1] != key[1]:
                    self.assertNotIn(call["pack_sha256"], allowed[other], (key, other))
            self.assertNotEqual(call["pack_sha256"], roles["investigate"]["digest"])
        # The report's calls as a pilot row keeps them find their selections (role, purpose, task).
        report = json.loads((SCRIPTS.parent / "examples/options/report.json").read_text())
        rows = [self.rp.row_call(c) for c in report["coverage"]["review_calls"]]
        self.assertTrue(any(r.get("purpose") for r in rows))
        # The documents' workflow selection keeps the documents' selection.
        self.assertEqual(self.rp.option_key({"role": "documents", "purpose": "workflow_selection", "task_key": "review.documents"}),
                         ("documents", "", True))
        for r in rows:
            if r["pack_sha256"] and r["role"] in ("investigate",):
                self.assertIn(r["pack_sha256"], allowed[self.rp.option_key(r)], r)
        # The second defect exchange replaces the role file without the split as well.
        perspectives = next(c for c in example["calls"] if c.get("purpose") == "defect_perspectives")
        self.assertIn(perspectives["pack_sha256"], self.rp.option_digests(roles, ["model_investigation_perspectives"])[
            ("investigate", "defect_perspectives", True)])
        # Without the split the defect instruction is not a known selection, and the purposes
        # have none.
        mapped = self.rp.option_digests(roles, ["model_repository_map"])
        self.assertNotIn(example["calls"][0]["pack_sha256"], mapped[("investigate", "", True)])
        self.assertNotIn(("investigate", "contract_comparisons", True), mapped)
        # An option the platform always attaches makes the plain selection wrong; one attached when
        # needed (the map) leaves it right.
        self.assertIn(roles["investigate"]["digest"], mapped[("investigate", "", True)])
        self.assertIn(roles["verify"]["digest"], mapped[("verify", "", False)])
        supplied = self.rp.option_digests(roles, ["model_review_supplements"])
        for role in ("interpret", "triage", "verify", "contract"):
            self.assertNotIn(roles[role]["digest"], supplied[(role, "", True)], role)
        self.assertEqual(supplied[("environment", "", True)], {roles["environment"]["digest"]})
        # A split slot keeps the investigation's role file; the whole run's first exchange may not.
        split = self.rp.option_digests(roles, ["model_investigation_split"])
        self.assertEqual(split[("investigate", "", False)], {roles["investigate"]["digest"]})
        self.assertNotIn(roles["investigate"]["digest"], split[("investigate", "", True)])
        # A selection with no role file at all is no selection of any exchange.
        import hashlib
        h = hashlib.sha256()
        base = SCRIPTS.parent / "prompts/review"
        for relative in sorted(set(roles["investigate"]["files"]) - {"investigate.md"}):
            h.update(relative.encode() + b"\0" + (base / relative).read_bytes() + b"\0")
        every = self.rp.option_digests(roles, options)
        self.assertFalse(any(h.hexdigest() in digests for digests in every.values()))

    def test_pilot_settings_come_from_the_environment_and_are_validated(self):
        settings = self.rp.pilot_settings
        self.assertEqual(settings({}), ({}, None))
        budget, timeout = settings({"CODEYE_PILOT_MODEL_EXPLORE": "1", "CODEYE_PILOT_MODEL_EXPLORE_BUDGET": '{"tool_calls": 8}',
                                    "CODEYE_PILOT_MODEL_EFFORT": "high", "CODEYE_PILOT_MODEL_ROLES": '{"verify": {"explore": false}}',
                                    "CODEYE_PILOT_MODEL_TIMEOUT": "900", "CODEYE_PILOT_REVIEW_OUTPUT_TOKENS": "32000"})
        self.assertEqual(budget, {"review_output_tokens": 32000, "model_effort": "high", "model_roles": {"verify": {"explore": False}},
                                  "model_explore": True, "model_explore_budget": {"tool_calls": 8}})
        self.assertEqual(timeout, 900)
        import quality_eval as qe
        args = qe.agent_setting_args(budget, timeout)
        self.assertEqual(args[:2], ["--model-timeout", "900s"])
        self.assertIn("--model-explore", args)
        self.assertEqual(args[args.index("--model-roles") + 1], '{"verify":{"explore":false}}')
        self.assertEqual(qe.exploring_roles(budget), ("investigate",))
        budget, _ = settings({"CODEYE_PILOT_MODEL_INVESTIGATION_SPLIT": "1", "CODEYE_PILOT_MODEL_REPOSITORY_MAP": "1",
                              "CODEYE_PILOT_MODEL_REVIEW_SUPPLEMENTS": "0"})
        self.assertEqual(budget, {"model_investigation_split": True, "model_repository_map": True})
        self.assertEqual(qe.agent_setting_args(budget, None), ["--model-investigation-split", "--model-repository-map"])
        for bad in ({"CODEYE_PILOT_MODEL_EXPLORE": "yes"}, {"CODEYE_PILOT_MODEL_TIMEOUT": "0"},
                    {"CODEYE_PILOT_MODEL_INVESTIGATION_PERSPECTIVES": "true"},
                    {"CODEYE_PILOT_MODEL_TIMEOUT": "10m"}, {"CODEYE_PILOT_MODEL_EFFORT": "huge"},
                    {"CODEYE_PILOT_MODEL_EXPLORE_BUDGET": '{"tool_calls": 8}'},
                    {"CODEYE_PILOT_MODEL_ROLES": '{"documents": {"explore": true}}'},
                    {"CODEYE_PILOT_REVIEW_OUTPUT_TOKENS": "10"}):
            with self.assertRaises(SystemExit, msg=bad):
                settings(bad)


    def test_run_deadline_defaults_and_is_validated(self):
        deadline = self.rp.run_deadline
        self.assertEqual(deadline({}), 3600)
        self.assertEqual(deadline({"CODEYE_PILOT_RUN_DEADLINE": " 7200 "}), 7200)
        self.assertEqual(deadline({"CODEYE_PILOT_RUN_DEADLINE": "600"}), 600)
        self.assertEqual(deadline({"CODEYE_PILOT_RUN_DEADLINE": "86400"}), 86400)
        for bad in ("599", "86401", "0", "-5", "2h", "3600.5"):
            with self.assertRaisesRegex(SystemExit, "CODEYE_PILOT_RUN_DEADLINE", msg=bad):
                deadline({"CODEYE_PILOT_RUN_DEADLINE": bad})

    def test_deadline_failure_names_the_cases_not_collected_and_the_setting(self):
        message = self.rp.deadline_failure(3600, 3601.4, ["Q02-after", "pilot"])
        for text in ("3600", "Q02-after, pilot", "2개", "CODEYE_PILOT_RUN_DEADLINE", "--run-deadline", "통과로 보지 않습니다"):
            self.assertIn(text, message)


class EchoAuditTests(unittest.TestCase):
    def test_exempted_ids_must_come_from_this_variants_model_output(self):
        import model_budget_relay as gateway
        doc = {"schema": gateway.FORBIDDEN_SCHEMA, "version": gateway.FORBIDDEN_VERSION,
               "normalization": gateway.FORBIDDEN_NORMALIZATION, "corpus_digest": CORPUS.digest,
               "entries": [{"id": "HOLD-GO-01/token/3", "mode": "words", "text": "goroutine leak"},
                           {"id": "HOLD-GO-08/token/0", "mode": "subword", "text": "shadowed"}]}
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "f.json"
            path.write_text(json.dumps(doc))
            records = [{"candidates": [{"title": "Goroutine leak when the reader stops", "id": "c1"}]}]
            ok = [{"role": "verify", "echo_matches": ["HOLD-GO-01/token/3"], "echo_match_count": 1}]
            self.assertEqual(quality_eval.echo_audit(ok, records, path), [])
            self.assertEqual(quality_eval.echo_audit([{"role": "verify"}], records, path), [])
            other = [{"role": "verify", "echo_matches": ["HOLD-GO-08/token/0"], "echo_match_count": 1}]
            self.assertEqual(quality_eval.echo_audit(other, records, path), ["HOLD-GO-08/token/0"])  # another variant's words
            cut = [{"role": "verify", "echo_matches": ["HOLD-GO-01/token/3"], "echo_match_count": 20}]
            self.assertEqual(quality_eval.echo_audit(cut, records, path), ["<truncated>"])


class ReviewOutcomeTests(unittest.TestCase):
    def test_secret_screen_is_its_own_outcome(self):
        def report(ai, tasks):
            return {"coverage": {"ai_review": {"status": ai, "reason": None}},
                    "tasks": [{"key": k, "status": s, "reason": r} for k, s, r in tasks]}
        screened = report("not_performed", [("gitleaks", "failed", "tool_error"),
                                            ("review.investigate", "skipped_policy", "secret_screen_failed"),
                                            ("review.verify", "skipped_policy", "secret_screen_failed")])
        self.assertEqual(quality_eval.review_outcome(screened), "secret_screen_failed")
        self.assertEqual(quality_eval.review_outcome(report("performed", [("review.verify", "succeeded", None)])), "performed")
        tools = report("not_performed", [("review.environment", "skipped_policy", "model_source_not_approved")])
        self.assertEqual(quality_eval.review_outcome(tools), "model_source_not_approved")
        other = report("not_performed", [("review.investigate", "failed", "review_input_unavailable")])
        self.assertEqual(quality_eval.review_outcome(other), "review_input_unavailable")

    def test_review_invalid_precedence(self):
        clean = {"blocked": [], "refused": []}
        self.assertIsNone(quality_eval.review_invalid(None, clean, "performed"))
        self.assertEqual(quality_eval.review_invalid(None, clean, "secret_screen_failed"), "secret_screen_failed")
        self.assertEqual(quality_eval.review_invalid("source_changed", {"blocked": [{}], "refused": []}, "performed"),
                         "source_changed")
        self.assertEqual(quality_eval.review_invalid(None, {"blocked": [{}], "refused": ["budget_exhausted"]},
                                                "secret_screen_failed"), "blocked_answer_leak")
        self.assertEqual(quality_eval.review_invalid(None, {"blocked": [], "refused": ["budget_exhausted"]}, None),
                         "budget_refused")
        self.assertEqual(quality_eval.review_invalid(None, {**clean, "echo_unverified": ["x"]}, "secret_screen_failed"),
                         "answer_echo_unverified")

    def test_lead_followup_counters(self):
        block = {"leads_asked": 3, "leads_resolved": 1, "leads_unresolved": {"lead_secret_withheld": 1, "lead_ambiguous": 1},
                 "tasks_planned": 4, "tasks_run": 1, "tasks_accepted": 1, "tasks_not_run": {"no_review_scope": 3},
                 "calls": 2, "new_excerpts": 1, "new_lines": 9, "dispositions": {"refined": 1}}
        with_leads = {"code_review": {"lead_followups": block}}
        got = quality_eval.lead_followups(with_leads)
        self.assertEqual((got["leads_asked"], got["calls"], got["new_lines"]), (3, 2, 9))
        self.assertEqual(list(got["leads_unresolved"]), ["lead_ambiguous", "lead_secret_withheld"])
        self.assertIsNone(quality_eval.lead_followups({"code_review": {}}))
        self.assertIsNone(quality_eval.lead_followups({}))
        total = quality_score.lead_followups([with_leads, with_leads, {"code_review": None}])
        self.assertEqual((total["leads_asked"], total["tasks_run"], total["calls"], total["reports_without"]), (6, 2, 4, 1))
        self.assertEqual(total["leads_unresolved"], {"lead_ambiguous": 2, "lead_secret_withheld": 2})
        self.assertEqual(total["tasks_not_run"], {"no_review_scope": 6})

    def test_agent_switches(self):
        self.assertEqual(quality_eval.agent_switches(["python-both-type-checkers", "python-both-type-checkers"]),
                         ["python-both-type-checkers"])
        for bad in ("--x", "X", "a b", ""):
            with self.assertRaises(SystemExit):
                quality_eval.agent_switches([bad])


class ToolDiscoveryTests(unittest.TestCase):
    """--tools-json configures the agent from the service's detection result (toolfind.Resolve)."""

    @staticmethod
    def doc(**extra):
        tools = [{"name": "go", "status": "found", "path": "/opt/go/bin/go", "version_tested": True},
                 {"name": "git", "status": "found", "path": "/usr/bin/git", "version_tested": True},
                 {"name": "opencode", "status": "found", "path": "/opt/opencode", "version_tested": True},
                 {"name": "mypy", "status": "found", "path": "/opt/mypy", "version_tested": True},
                 {"name": "pyright", "status": "found", "path": "/opt/pyright/index.js", "version_tested": True},
                 {"name": "npm", "status": "found", "path": "/opt/npm-cli.js", "version_tested": True},
                 {"name": "uv", "status": "found", "path": "/snap/bin/uv", "version_tested": True},
                 {"name": "opengrep", "status": "not_found", "version_tested": False},
                 {"name": "cppcheck", "status": "unusable", "path": "/opt/cppcheck", "version_tested": False}]
        return {"schema_version": "0.1", "detected_at": "2026-11-26T00:00:00Z", "python_both_type_checkers": True,
                "go_mod_cache": "/home/u/go/pkg/mod", "tools": tools, **extra}

    def test_found_tools_become_agent_flags_and_explicit_ones_win(self):
        r = quality_eval.resolve_tools(self.doc(), {"uv": "/home/u/.local/bin/uv"})
        self.assertEqual(r["go"], "/opt/go/bin/go")
        self.assertEqual(r["go_mod_cache"], "/home/u/go/pkg/mod")
        self.assertEqual(r["tools"], {"mypy": "/opt/mypy", "pyright": "/opt/pyright/index.js",
                                      "npm": "/opt/npm-cli.js", "uv": "/home/u/.local/bin/uv"})
        self.assertEqual(r["switches"], ["python-both-type-checkers"])
        self.assertEqual(r["extra_args"], [])
        d = r["discovery"]
        self.assertEqual(d["overridden"], ["uv"])
        self.assertEqual(d["missing"], {"cppcheck": "unusable", "opengrep": "not_found"})
        self.assertEqual(d["not_used"], ["git", "opencode"])
        self.assertIn("go", d["used"])
        # an explicit --go and --go-mod-cache win
        r = quality_eval.resolve_tools(self.doc(), {}, "/other/go", "/cache")
        self.assertEqual((r["go"], r["go_mod_cache"]), ("/other/go", "/cache"))
        self.assertNotIn("go", r["discovery"]["used"])

    def test_fetch_settings_only_with_dependency_fetch(self):
        doc = self.doc(npm_registry="https://npm.example/", go_settings={"goproxy": "https://proxy.example"})
        self.assertEqual(quality_eval.resolve_tools(doc, {})["extra_args"], [])
        r = quality_eval.resolve_tools(doc, {}, switches=["dependency-fetch"])
        self.assertEqual(r["extra_args"], ["--npm-registry", "https://npm.example/", "--go-proxy", "https://proxy.example"])
        self.assertEqual(r["switches"], ["dependency-fetch", "python-both-type-checkers"])

    def test_one_type_checker_adds_no_switch_and_bad_files_stop(self):
        doc = self.doc()
        doc["tools"] = [t for t in doc["tools"] if t["name"] != "pyright"]
        self.assertEqual(quality_eval.resolve_tools(doc, {})["switches"], [])
        for bad in ({"schema_version": "0.2", "tools": []}, {"schema_version": "0.1"}):
            with self.assertRaises(SystemExit):
                quality_eval.resolve_tools(bad, {})

    def test_agent_arguments_match_the_service(self):
        # cmd/codeye TestDetectedToolsBecomeTheFixtureAgentArguments holds the service to the same file.
        cases = json.loads((SCRIPTS.parent / "fixtures/tool-resolution/cases.json").read_text(encoding="utf-8"))["cases"]
        self.assertTrue(cases)
        fixed = {"--go", "--go-mod-cache", "--npm-registry"} | {"--" + flag for _, flag in quality_eval.GO_SETTING_FLAGS}
        for c in cases:
            with self.subTest(c["name"]):
                ex = c["explicit"]
                switches = ["dependency-fetch"] if c["dependency_fetch"] else []
                r = quality_eval.resolve_tools(c["tools_json"], ex.get("tools", {}), ex.get("go"), ex.get("go_mod_cache"), switches)
                argv = quality_eval.analyzer_tool_args(r["go"], r["go_mod_cache"], r["tools"], r["switches"], r["extra_args"])
                valued = fixed | {"--" + t["name"] for t in c["tools_json"]["tools"]} | {"--" + k for k in ex.get("tools", {})}
                pairs, i = [], 0
                while i < len(argv):
                    if argv[i] == "--python-both-type-checkers":
                        pairs.append([argv[i]])
                    elif argv[i] in valued:
                        pairs.append(argv[i:i + 2])
                        i += 1
                    i += 1
                self.assertEqual(sorted(pairs, key="\0".join), c["want"])


class AgentBudgetTests(unittest.TestCase):
    @staticmethod
    def args(**kw):
        import argparse
        return argparse.Namespace(review_request_bytes=kw.get("b"), review_output_tokens=kw.get("t"))

    def test_ranges_mirror_the_product_constants(self):
        import re
        go = (SCRIPTS.parent / "internal/worker/opencode/client.go").read_text(encoding="utf-8")

        def const(name):
            m = re.search(rf"^\s*{name}\s*=\s*(\d+)(?: << (\d+))?\s*$", go, re.M)
            self.assertIsNotNone(m, name)
            return int(m.group(1)) << int(m.group(2) or 0)
        self.assertEqual(quality_eval.REQUEST_BYTES_RANGE, (const("MinRequestBytes"), const("MaxRequestBytes")))
        self.assertEqual(quality_eval.OUTPUT_TOKENS_RANGE, (const("MinOutputTokens"), const("MaxOutputTokens")))
        self.assertEqual((quality_eval.DEFAULT_REQUEST_BYTES, quality_eval.DEFAULT_OUTPUT_TOKENS),
                         (const("DefaultRequestBytes"), const("DefaultOutputTokens")))
        roles = (SCRIPTS.parent / "internal/worker/opencode/roles.go").read_text(encoding="utf-8")
        # A role's cap goes as far as the request budget's output (MaxRoleOutputTokens = MaxOutputTokens).
        self.assertIn("const MaxRoleOutputTokens = MaxOutputTokens", roles)
        self.assertEqual(quality_eval.ROLE_OUTPUT_TOKENS_RANGE, quality_eval.OUTPUT_TOKENS_RANGE)
        self.assertEqual(quality_eval.HIGH_EFFORT_OUTPUT_TOKENS,
                         int(re.search(r"const HighEffortOutputTokens = (\d+)", roles).group(1)))
        executor = (SCRIPTS.parent / "internal/worker/executor/opencode.go").read_text(encoding="utf-8")
        self.assertEqual(quality_eval.OPENCODE_OUTPUT_TOKEN_MAX,
                         int(re.search(r"const OpenCodeOutputTokenMax = (\d+)", executor).group(1)))
        self.assertIn(f"DefaultTimeout = {quality_eval.MODEL_DEFAULT_TIMEOUT} * time.Second", go)

    def test_omitted_is_none_and_given_is_validated(self):
        self.assertIsNone(quality_eval.agent_budget(self.args()))
        self.assertEqual(quality_eval.agent_budget(self.args(b=40000, t=65536)),
                         {"review_request_bytes": 40000, "review_output_tokens": 65536})
        self.assertEqual(quality_eval.agent_budget(self.args(t=2000)), {"review_output_tokens": 2000})
        for kw in ({"b": 39999}, {"b": (1 << 20) + 1}, {"t": 1535}, {"t": 65537}, {"b": 0}):
            with self.assertRaises(SystemExit):
                quality_eval.agent_budget(self.args(**kw))

    def test_estimate_is_unchanged_without_a_budget_and_lowered_with_one(self):
        plan = [({"id": "c1"}, "v1", 1)]
        history = {"calls_per_variant": {"investigate": 1.0}, "usage_mean": {}, "per_key": {},
                   "input_bytes_max": {"investigate": 200000, "verify": 200000, "contract": 200000, "triage": 200000},
                   "dirs": ["h"]}
        base = quality_eval.estimate(plan, history=history)
        self.assertNotIn("agent_budget", base)
        self.assertEqual(base, quality_eval.estimate(plan, history=history, budget=None))
        small = quality_eval.estimate(plan, history=history, budget={"review_request_bytes": 40000})
        self.assertEqual(small["agent_budget"], {"review_request_bytes": 40000})
        self.assertLess(small["per_call_microusd"]["investigate"], base["per_call_microusd"]["investigate"])

    def test_review_candidates_are_arm_switches_and_add_their_exchanges_to_the_estimate(self):
        import argparse
        none = quality_eval.agent_budget(argparse.Namespace())
        self.assertIsNone(none)
        args = argparse.Namespace(model_investigation_split=True, model_investigation_perspectives=True,
                                  model_repository_map=True, model_review_supplements=False)
        budget = quality_eval.agent_budget(args)
        self.assertEqual(budget, {"model_investigation_split": True, "model_investigation_perspectives": True,
                                  "model_repository_map": True})
        self.assertEqual(quality_eval.agent_setting_args(budget, None),
                         ["--model-investigation-split", "--model-investigation-perspectives", "--model-repository-map"])
        self.assertEqual(quality_eval.arm_split(budget), ({}, budget))
        self.assertEqual(quality_eval.purpose_exchanges(budget), 2)
        self.assertEqual(quality_eval.purpose_exchanges({"model_repository_map": True}), 0)
        plan = [({"id": "c1"}, "v1", 1)]
        base = quality_eval.estimate(plan)
        for options, passes in (({"model_repository_map": True, "model_review_supplements": True}, 0),
                                ({"model_investigation_split": True}, 1), (budget, 2)):
            est = quality_eval.estimate(plan, budget=options)
            self.assertEqual(est["upper"]["calls"], base["upper"]["calls"] + 2 * passes, msg=options)
            # A sliced variant is bounded by the ceiling, and the purpose calls come on top of it.
            sliced = quality_eval.estimate(plan, budget=options, max_calls=40, slices_unknown=True)
            self.assertEqual(sliced["upper"]["calls"], quality_eval.estimate(plan, max_calls=40, slices_unknown=True)["upper"]["calls"] + 2 * passes,
                             msg=options)
            self.assertAlmostEqual(est["expected"]["calls"], base["expected"]["calls"] + passes, places=1, msg=options)
            self.assertEqual(est["upper"]["ledger_microusd"] > base["upper"]["ledger_microusd"], passes > 0)
        # With a real batch's history of the variant the exchanges that batch did not run are added;
        # a batch that ran them (or the capture, with the same settings) holds them already.
        history = {"calls_per_variant": {"investigate": 1.0}, "usage_mean": {}, "per_key": {("c1", "v1"): {"investigate": 1}},
                   "purposes": {("c1", "v1"): 0}, "input_bytes_max": {}, "dirs": ["h"]}
        seen = quality_eval.estimate(plan, history=history)["expected"]["calls"]
        self.assertAlmostEqual(quality_eval.estimate(plan, history=history, budget=budget)["expected"]["calls"], seen + 2, places=1)
        history["purposes"][("c1", "v1")] = 1
        self.assertAlmostEqual(quality_eval.estimate(plan, history=history, budget=budget)["expected"]["calls"], seen + 1, places=1)
        history["purposes"][("c1", "v1")] = 2
        self.assertAlmostEqual(quality_eval.estimate(plan, history=history, budget=budget)["expected"]["calls"], seen, places=1)
        # The parsers take each candidate as the agent option of the same name.
        parsed = quality_eval.main.__globals__["argparse"].ArgumentParser()
        quality_eval.add_review_options(parsed)
        self.assertEqual(vars(parsed.parse_args(["--model-review-supplements"])),
                         {"model_investigation_split": False, "model_investigation_perspectives": False,
                          "model_repository_map": False, "model_review_supplements": True})

    def test_effort_prices_the_estimate_and_low_is_unchanged(self):
        plan = [({"id": "c1"}, "v1", 1)]
        history = {"calls_per_variant": {"investigate": 1.0}, "usage_mean": {"investigate": (4000, 300)},
                   "per_key": {}, "input_bytes_max": {"verify": 30000, "contract": 30000, "triage": 30000},
                   "dirs": ["h"]}
        for hist in (None, history):
            base = quality_eval.estimate(plan, history=hist)
            self.assertEqual(base, quality_eval.estimate(plan, history=hist, effort="low"))
            self.assertEqual(base["effort"], "low")
            self.assertNotIn("effort_note", base)
        self.assertEqual(quality_eval.estimate(plan)["per_call_microusd"]["verify"],
                         quality_eval.CONSTANTS["ledger_microusd_per_call"])  # the measured number
        # Constants: input as measured, output at the effort's assumption, so the per-call price rises.
        prices = (quality_eval.PRICE_IN, quality_eval.PRICE_OUT)
        high = quality_eval.estimate(plan, effort="high")
        self.assertEqual(high["per_call_microusd"]["verify"],
                         int(quality_eval.CONSTANTS["input_tokens_per_call"] * prices[0]
                             + quality_eval.EFFORT_OUTPUT_TOKENS["high"] * prices[1]))
        self.assertGreater(high["upper"]["ledger_microusd"], quality_eval.estimate(plan)["upper"]["ledger_microusd"])
        self.assertIn("effort_note", high)
        # History input sizes: the assumption is capped by the agent's output budget; measured usage is not.
        hist = quality_eval.estimate(plan, history=history, effort="high")
        self.assertEqual(hist["per_call_microusd"]["verify"],
                         int(30000 / 3.0 * prices[0] + quality_eval.EFFORT_OUTPUT_TOKENS["high"] * prices[1]))
        self.assertEqual(hist["per_call_microusd"]["investigate"], 4000 * prices[0] + 300 * prices[1])
        capped = quality_eval.estimate(plan, history=history, effort="high", budget={"review_output_tokens": 1536})
        self.assertEqual(capped["per_call_microusd"]["verify"], int(30000 / 3.0 * prices[0] + 1536 * prices[1]))
        for effort in quality_eval.EFFORT_OUTPUT_TOKENS:
            self.assertGreaterEqual(quality_eval.EFFORT_OUTPUT_TOKENS[effort], quality_eval.EFFORT_OUTPUT_TOKENS["low"])
        self.assertEqual(quality_eval.EFFORT_OUTPUT_TOKENS["low"], quality_eval.DEFAULTS["output_tokens_upper"])

    def test_role_efforts_price_each_role(self):
        # --model-effort and --model-roles price each role's calls at that
        # role's effort (the ledger's effort is the default of a role that
        # names none) and its output cap; no setting keeps the estimate as it was.
        plan = [({"id": "c1"}, "v1", 1)]
        prices = (quality_eval.PRICE_IN, quality_eval.PRICE_OUT)
        base = quality_eval.estimate(plan)
        roles = {"investigate": {"effort": "high"}, "verify": {"effort": "max", "output_tokens": 6000}}
        est = quality_eval.estimate(plan, budget={"model_effort": "medium", "model_roles": roles})
        per_call = est["per_call_microusd"]
        tokens = quality_eval.CONSTANTS["input_tokens_per_call"] * prices[0]
        self.assertEqual(per_call["investigate"], int(tokens + quality_eval.EFFORT_OUTPUT_TOKENS["high"] * prices[1]))
        self.assertEqual(per_call["verify"], int(tokens + 6000 * prices[1]))
        self.assertEqual(per_call["documents"], int(tokens + quality_eval.EFFORT_OUTPUT_TOKENS["medium"] * prices[1]))
        self.assertEqual(est["role_efforts"]["investigate"], "high")
        self.assertEqual(est["role_efforts"]["triage"], "medium")
        self.assertIn("effort_note", est)
        self.assertNotIn("role_efforts", base)
        low = quality_eval.estimate(plan, budget={"model_roles": {"investigate": {"effort": "low"}}})
        self.assertEqual(low["per_call_microusd"], base["per_call_microusd"])
        # TC-449: a role that sends xhigh or max runs with at least the high-effort cap, so a small
        # request budget output does not bound its assumption; one that only inherits the ledger's
        # effort sends none and keeps the budget's cap.
        small = quality_eval.estimate(plan, budget={"review_output_tokens": 4096, "model_roles": {"investigate": {"effort": "xhigh"}}},
                                      effort="xhigh")
        self.assertEqual(small["per_call_microusd"]["investigate"], int(tokens + quality_eval.EFFORT_OUTPUT_TOKENS["xhigh"] * prices[1]))
        self.assertEqual(small["per_call_microusd"]["verify"], int(tokens + 4096 * prices[1]))

    def test_role_settings_are_validated_and_reach_the_agent(self):
        def args(**kw):
            return argparse.Namespace(review_request_bytes=None, review_output_tokens=None,
                                      model_effort=kw.get("effort"), model_roles=kw.get("roles"))
        self.assertIsNone(quality_eval.agent_budget(args()))
        budget = quality_eval.agent_budget(args(effort="high", roles='{"verify":{"effort":"xhigh","output_tokens":32000}}'))
        self.assertEqual(budget, {"model_effort": "high", "model_roles": {"verify": {"effort": "xhigh", "output_tokens": 32000}}})
        for bad in ({"effort": "minimal"}, {"roles": '{"probe":{"effort":"low"}}'}, {"roles": '{"verify":{"reasoning":"high"}}'},
                    {"roles": '{"verify":{"effort":"extreme"}}'}, {"roles": "[]"}, {"roles": '{"verify":{"output_tokens":70000}}'}):
            with self.assertRaises(SystemExit, msg=bad):
                quality_eval.agent_budget(args(**bad))
        review = argparse.Namespace(opencode="/x/opencode", model="codeye-gateway/claude-opus-5-5", relay_file="/r.json",
                                    review_max_calls=99)
        out = quality_eval.review_agent_args(review, "root", budget, None)
        self.assertEqual(out[out.index("--model-effort") + 1], "high")
        self.assertEqual(json.loads(out[out.index("--model-roles") + 1]), budget["model_roles"])
        # The registry keeps runs of other role settings apart.
        with tempfile.TemporaryDirectory() as tmp:
            entry = {"pack_id": "review", "pack_digest": "d", "corpus_digest": "c", "condition": "review", "dry_run": False}
            self.assertTrue(quality_eval.register(tmp, dict(entry)))
            self.assertTrue(quality_eval.register(tmp, {**entry, "agent_budget": budget}))

    def test_ledger_requests_keep_their_effort(self):
        records = [{"type": "reserve", "id": "a", "role_hint": "investigate", "input_bytes": 10, "message_count": 2,
                    "reserved_microusd": 5, "effort": "high", "effort_source": "client"},
                   {"type": "reserve", "id": "b", "role_hint": "verify", "input_bytes": 10, "message_count": 2,
                    "reserved_microusd": 5}]
        requests = quality_eval.ledger_delta(records)["requests"]
        self.assertEqual([q.get("effort") for q in requests], ["high", None])

    def test_plan_takes_the_ledgers_effort(self):
        import model_budget_relay as gateway
        with tempfile.TemporaryDirectory() as tmp:
            paths = {}
            for name, effort in (("high", "high"), ("old", None)):
                paths[name] = str(Path(tmp, name + ".jsonl"))
                gateway.Ledger(paths[name], cap_microusd=1_000_000, upstream_kind=gateway.OPENAI,
                               model="gpt-6.2-sol", effort=effort).close()
            argv = ["plan", "--cases", next(iter(CORPUS.by_id))]

            def plan(*extra):
                with mock.patch("sys.stdout", new_callable=io.StringIO) as out:
                    quality_eval.main(argv + list(extra))
                return json.loads(out.getvalue())
            self.assertEqual(plan()["estimate"]["effort"], "low")
            self.assertEqual(plan("--effort", "max")["estimate"]["effort"], "max")
            seen = plan("--ledger", paths["high"])
            self.assertEqual((seen["estimate"]["effort"], seen["ledger"]["effort"]), ("high", "high"))
            self.assertEqual(plan("--ledger", paths["high"], "--effort", "high")["estimate"]["effort"], "high")
            self.assertEqual(plan("--ledger", paths["old"])["estimate"]["effort"], "low")
            for path, effort in ((paths["high"], "low"), (paths["old"], "high")):
                with mock.patch("sys.stdout", new_callable=io.StringIO), self.assertRaises(SystemExit):
                    quality_eval.main(argv + ["--ledger", path, "--effort", effort])

    def test_model_timeout_is_validated_and_reaches_the_agent(self):
        def args(**kw):
            return argparse.Namespace(model_timeout=kw.get("t"))
        self.assertIsNone(quality_eval.model_timeout(args()))
        self.assertEqual(quality_eval.model_timeout(args(t=1200)), 1200)
        for bad in (0, -1, 1801):
            with self.assertRaises(SystemExit):
                quality_eval.model_timeout(args(t=bad))
        review = argparse.Namespace(opencode="/x/opencode", model="codeye-gateway/gpt-6.2-sol", relay_file="/r.json",
                                    review_max_calls=99)
        plain = quality_eval.review_agent_args(review, "root", None, None)
        self.assertNotIn("--model-timeout", plain)
        timed = quality_eval.review_agent_args(review, "root", {"review_output_tokens": 32768}, 1200)
        self.assertEqual(timed[timed.index("--model-timeout") + 1], "1200s")
        self.assertEqual(timed[timed.index("--review-output-tokens") + 1], "32768")
        self.assertEqual([a for a in timed if a not in ("--model-timeout", "1200s")][:len(plain)], plain)
        # The product accepts that duration: codeye agent --model-timeout is 1s..30m.
        go = (SCRIPTS.parent / "internal/agent/agent.go").read_text(encoding="utf-8")
        self.assertIn("cfg.ModelTimeout > 30*time.Minute", go)
        self.assertEqual(quality_eval.MODEL_TIMEOUT_RANGE, (1, 30 * 60))

    def test_registry_treats_another_budget_as_another_configuration(self):
        with tempfile.TemporaryDirectory() as tmp:
            entry = {"pack_id": "review", "pack_digest": "d", "corpus_digest": "c", "condition": "review", "dry_run": False}
            self.assertTrue(quality_eval.register(tmp, dict(entry)))
            self.assertFalse(quality_eval.register(tmp, dict(entry)))
            self.assertTrue(quality_eval.register(tmp, {**entry, "agent_budget": {"review_request_bytes": 40000}}))
            self.assertFalse(quality_eval.register(tmp, {**entry, "agent_budget": {"review_request_bytes": 40000}}))
            self.assertTrue(quality_eval.register(tmp, {**entry, "agent_budget": {"review_request_bytes": 50000}}))


class RelaySettingsTests(unittest.TestCase):
    """The run's model settings must be ones the relay can serve as configured, so an arm is not
    recorded as reviews that never ran, a cap that was never sent or a deadline that cuts calls."""

    RELAY = {"model": "gpt-6.2-sol", "max_output_tokens": 16384, "max_input_bytes": (256 << 10) + 16384,
             "upstream_deadline_s": 600.0, "script_sha256": RELAY_SCRIPT}

    def check(self, budget, relay=None, timeout_s=None):
        return quality_eval.check_relay_settings(budget, relay or self.RELAY, timeout_s)

    def test_efforts_the_relay_model_refuses_stop_the_batch(self):
        self.check(None)
        self.check({"model_effort": "high", "model_roles": {"verify": {"effort": "low"}}})
        for budget in ({"model_effort": "xhigh"}, {"model_roles": {"verify": {"effort": "max"}}},
                       {"model_effort": "minimal"}):
            with self.assertRaises(SystemExit, msg=budget) as raised:
                self.check(budget)
            self.assertIn("gpt-6.2-sol", str(raised.exception))
        # A Claude model's max effort runs with the high-effort cap and its time limit (TC-449).
        self.check({"model_effort": "max"}, {**self.RELAY, "model": "claude-opus-5-5", "max_output_tokens": 65536,
                                             "upstream_deadline_s": 1200.0})
        quality_eval.check_relay_efforts({"model_effort": "high"}, "codeye-gateway/gpt-6.2-sol")
        with self.assertRaises(SystemExit):
            quality_eval.check_relay_efforts({"model_effort": "xhigh"}, "codeye-gateway/gpt-6.2-sol")
        with self.assertRaises(SystemExit):
            quality_eval.check_relay_efforts({"model_roles": {"triage": {"effort": "xhigh"}}}, "gpt-6.1-sol")
        quality_eval.check_relay_efforts({"model_effort": "xhigh"}, None)  # no model named: nothing to check

    def test_the_relay_deadline_equals_every_role_timeout(self):
        self.check(None)  # product default 600 s and the relay's default 600 s
        with self.assertRaises(SystemExit) as raised:
            self.check({"model_roles": {"verify": {"timeout_seconds": 1200}}})
        self.assertIn("verify", str(raised.exception))
        with self.assertRaises(SystemExit):
            self.check(None, timeout_s=1200)
        long = {**self.RELAY, "upstream_deadline_s": 1200.0}
        self.check({"model_roles": {"verify": {"timeout_seconds": 1200}}}, long, timeout_s=1200)
        with self.assertRaises(SystemExit):  # one role still at the shorter timeout
            self.check({"model_roles": {"verify": {"timeout_seconds": 600}}}, long, timeout_s=1200)
        with self.assertRaises(SystemExit) as raised:  # a relay file without its limits
            self.check(None, {"model": "gpt-6.2-sol"})
        self.assertIn("restart the relay", str(raised.exception))

    def test_an_output_cap_above_the_relays_is_refused(self):
        with self.assertRaises(SystemExit) as raised:
            self.check({"model_roles": {"investigate": {"output_tokens": 24000}}})
        self.assertIn("--max-output-tokens", str(raised.exception))
        with self.assertRaises(SystemExit):
            self.check({"review_output_tokens": 20000})
        self.check({"model_roles": {"investigate": {"output_tokens": 24000}}}, {**self.RELAY, "max_output_tokens": 32768})
        # The role cap goes as far as the request budget's output (TC-448).
        args = argparse.Namespace(review_request_bytes=None, review_output_tokens=None, model_effort=None,
                                  model_roles='{"verify":{"output_tokens":65536}}')
        self.assertEqual(quality_eval.agent_budget(args), {"model_roles": {"verify": {"output_tokens": 65536}}})
        args.model_roles = '{"verify":{"output_tokens":65537}}'
        with self.assertRaises(SystemExit):
            quality_eval.agent_budget(args)

    def test_roles_run_with_the_caps_and_time_limits_the_agent_gives_them(self):
        # TC-449: role_limits mirrors opencode Config.RoleLimits: an xhigh or max call on a Claude
        # model with no output cap gets 64000 (unless the request budget's output is larger) and
        # the time limit of its cap; a gpt relay, an explicit cap and an explicit timeout keep theirs.
        limits = quality_eval.role_limits({"model_roles": {"investigate": {"effort": "xhigh"}}}, None, "codeye-gateway/claude-sonnet-5-5")
        self.assertEqual((limits["investigate"], limits["verify"]), ((64000, 1200), (16384, 600)))
        limits = quality_eval.role_limits({"model_effort": "max", "model_roles": {"verify": {"output_tokens": 32000}}}, 900, "claude-sonnet-5-5")
        self.assertEqual((limits["investigate"], limits["verify"]), ((64000, 1200), (32000, 900)))
        limits = quality_eval.role_limits({"model_effort": "xhigh", "review_output_tokens": 65536}, None, "claude-sonnet-5-5")
        self.assertEqual(limits["triage"], (65536, 1229))
        self.assertEqual(quality_eval.role_limits({"review_output_tokens": 65536}, 1500, None)["triage"], (65536, 1500))
        self.assertEqual(quality_eval.role_limits({"model_effort": "xhigh"}, None, "gpt-6.2-sol")["triage"], (16384, 600))
        self.assertEqual(quality_eval.role_limits({"model_roles": {"investigate": {"effort": "xhigh", "timeout_seconds": 700}}},
                                                  None, "claude-sonnet-5-5")["investigate"], (64000, 700))
        self.assertEqual([quality_eval.call_timeout(600, c) for c in (0, 32000, 32001, 48000, 64000)], [600, 600, 601, 900, 1200])
        # A relay sized for the default cap refuses an xhigh role; roles whose limits differ are told
        # the one model-wide timeout that covers them.
        claude = {**self.RELAY, "model": "claude-sonnet-5-5"}
        with self.assertRaises(SystemExit) as raised:
            self.check({"model_roles": {"investigate": {"effort": "xhigh"}}}, claude)
        self.assertIn("investigate output cap 64000 exceeds", str(raised.exception))
        self.assertIn("--model-timeout 1200", str(raised.exception))
        wide = {**claude, "max_output_tokens": 65536, "upstream_deadline_s": 1200.0}
        self.check({"model_roles": {"investigate": {"effort": "xhigh"}}}, wide, timeout_s=1200)
        # The largest reservation is at the high-effort cap.
        self.assertEqual(quality_eval.largest_reservation({"model_effort": "xhigh"}, wide, (5, 10)),
                         quality_eval.largest_reservation({"model_roles": {"verify": {"output_tokens": 64000}}}, wide, (5, 10)))
        self.assertEqual(quality_eval.largest_reservation({"model_effort": "xhigh"}, {}, (5, 10), model="claude-sonnet-5-5"),
                         quality_eval.largest_reservation({"model_effort": "xhigh"}, {"model": "claude-sonnet-5-5"}, (5, 10)))

    def test_a_refused_effort_makes_the_variant_invalid(self):
        records = [{"type": "rejected", "code": "invalid_reasoning_effort", "effort": "xhigh"}]
        delta = quality_eval.ledger_delta(records)
        self.assertEqual(delta["rejected"], ["invalid_reasoning_effort"])
        self.assertEqual(quality_eval.review_invalid(None, delta, "not_performed:x"), "effort_refused")
        self.assertIsNone(quality_eval.review_invalid(None, quality_eval.ledger_delta([]), None))

    def test_the_gate_needs_room_for_the_largest_single_reservation(self):
        import model_budget_relay as gateway
        largest = quality_eval.largest_reservation({"model_roles": {"investigate": {"output_tokens": 32000}}},
                                                   {**self.RELAY, "max_output_tokens": 32768}, (5, 10))
        bound = (256 << 10) + 16384 + gateway.PER_MESSAGE_TOKENS * gateway.MAX_MESSAGES + gateway.FIXED_PROMPT_TOKENS
        self.assertEqual(largest, gateway.RESERVATION_MULTIPLIER * (bound * 5 + 32000 * 10) + gateway.RESERVATION_FIXED_MICROUSD)
        # The default caps reserve at the review output budget.
        self.assertLess(quality_eval.largest_reservation(None, self.RELAY, (5, 10)), largest)
        est = {"upper": {"ledger_microusd": 1000, "calls": 1}}
        report = {"remaining_microusd": largest + 10, "max_requests": 200, "requests": 0, "halted": False}
        self.assertEqual(quality_eval.budget_gate(est, report, 0, 0, largest=largest), [])
        refusal = quality_eval.budget_gate(est, report, 20, 0, largest=largest)
        self.assertEqual(len(refusal), 1)
        self.assertIn("largest single-request reservation", refusal[0])

    def test_a_capture_on_a_test_ledger_is_gated_on_reservations_and_requests_only(self):
        # A capture with no history at a 32,000-token output cap: its upper estimate is above the
        # test ledger's default 9.99 USD, but every request settles at the fake upstream's usage.
        largest = quality_eval.largest_reservation({"review_output_tokens": 32000}, {**self.RELAY, "max_output_tokens": 32768}, (5, 10))
        est = {"upper": {"ledger_microusd": 40_000_000, "calls": 120}}
        test = {"remaining_microusd": 9_990_000, "max_requests": 200, "requests": 0, "halted": False, "upstream": "test-loopback"}
        self.assertTrue(quality_eval.dry_run_spend(test))
        self.assertEqual(quality_eval.budget_gate(est, test, 1_000_000, 5, largest=largest), [])
        self.assertIn("exceeds remaining", quality_eval.budget_gate(est, {**test, "upstream": "anthropic"}, 1_000_000, 5,
                                                                    largest=largest)[0])
        # The relay still reserves the largest request and counts every request.
        self.assertIn("largest single-request reservation",
                      quality_eval.budget_gate(est, {**test, "remaining_microusd": largest}, 1_000_000, 5, largest=largest)[0])
        self.assertIn("--max-requests", quality_eval.budget_gate(est, {**test, "max_requests": 100}, 1_000_000, 5,
                                                                 largest=largest)[0])

    def test_the_capture_must_match_the_run_and_wins_over_other_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            sliced = [{"role": r, "input_bytes": 20000} for r in ("documents", "investigate", "verify") + ("investigate", "verify") * 3]
            capture_rows = [{"case": "HOLD-GO-06", "variant": "before", "ledger": {"requests": sliced}}]
            paid_rows = [{"case": "HOLD-GO-06", "variant": "before", "ledger": {"requests": sliced[:3] + sliced[:3]}}]
            budget = {"model_effort": "high"}
            capture = make_batch(tmp, "capture", capture_rows, {}, dry_run=True)
            manifest = json.loads((capture / "manifest.json").read_text())
            (capture / "manifest.json").write_text(json.dumps({**manifest, "agent_budget": budget}))
            paid = make_batch(tmp, "paid", paid_rows, {}, dry_run=False)
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([capture, paid], budget=budget)
                self.assertEqual(sum(hist["per_key"][("HOLD-GO-06", "before")].values()), 9)
                with self.assertRaises(SystemExit) as raised:
                    quality_eval.history_profile([capture], budget=None)
                self.assertIn("agent_budget", str(raised.exception))


class ExplorationOfferedTests(unittest.TestCase):
    """A batch with direct reading on whose exploring role reached the relay without the platform
    tools stops after that variant and says why; tools offered and never called stay valid."""

    @staticmethod
    def turn(role, conversation, turn, tools):
        return {"role": role, "api": "messages", "conversation": conversation, "turn": turn, "tools": tools,
                "charged_microusd": 10, "status": "ok"}

    def test_requests_of_an_exploring_role_without_tools_are_a_gap(self):
        offered = [self.turn("documents", "d1", 1, 0), self.turn("investigate", "i1", 1, 3), self.turn("investigate", "i1", 2, 3)]
        self.assertEqual(quality_eval.exploration_gap(offered, ("investigate", "verify")), {})
        # The model was offered the tools and answered at once: a valid exploring call.
        declined = [self.turn("investigate", "i1", 1, 3), self.turn("verify", "v1", 1, 3)]
        self.assertEqual(quality_eval.exploration_gap(declined, ("investigate", "verify")), {})
        never = [self.turn("investigate", "i1", 1, 0), self.turn("verify", "v1", 1, 0), self.turn("verify", "v2", 1, 3)]
        self.assertEqual(quality_eval.exploration_gap(never, ("investigate", "verify")),
                         {"investigate": {"requests": 1, "without_tools": 1}, "verify": {"requests": 2, "without_tools": 1}})
        # A chat completions request carries no tools at all.
        chat = [{"role": "investigate", "api": "chat_completions"}]
        self.assertEqual(quality_eval.exploration_gap(chat, ("investigate",)), {"investigate": {"requests": 1, "without_tools": 1}})
        # Roles outside the explorers are not checked; nothing explores without the switch.
        self.assertEqual(quality_eval.exploration_gap(never, ("verify",)), {"verify": {"requests": 2, "without_tools": 1}})
        self.assertEqual(quality_eval.exploration_gap(never, ()), {})

    def execute(self, requests, explore=True, tasks=None):
        """quality_eval.execute over two synthetic variants with a fake cluster whose runs finish at
        once and a ledger whose delta for each variant is requests."""
        case = {"id": "SYNTHETIC-1", "language": "go", "kind": "pair", "category": "c", "detection": None}

        class Corpus:
            project = False

            def documented(self, _case):
                return False

            def materialize(self, path, *_):
                path.mkdir(parents=True)
                return "digest"

            def scope(self, _case):
                return None

        class FakeCluster:
            work = Path("/nonexistent")

            def __init__(self):
                self.submitted = []

            def alive(self):
                return True

            def submit(self, name, rel, scope):
                self.submitted.append(rel)
                return f"run-{len(self.submitted)}"

            def run(self, run_id):
                return {"status": "completed", "snapshot_id": "s"}

            def report(self, run_id):
                if tasks is None:
                    raise RuntimeError("no report in this test")
                return {"status": "partial", "tasks": tasks, "inputs": {"manifest_sha256": "m"}}

        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        relay = Path(tmp.name) / "relay.json"
        relay.write_text(json.dumps({"model": "claude-sonnet-5-5", "tool_round_trips": "messages"}))
        args = argparse.Namespace(ledger="/ledger", reserve_usd="0", history=None, margin=1.5, review_max_calls=99,
                                  relay_file=str(relay), timeout=600, plant_leak=None, forbidden_phrases=None,
                                  request_reserve=0, review_request_bytes=None, review_output_tokens=None,
                                  model_effort=None, model_roles=None, model_explore=explore, model_explore_budget=None)
        cluster = FakeCluster()
        report = {"remaining_microusd": 10 ** 9, "max_requests": 5000, "requests": 0, "halted": False}
        with mock.patch.object(quality_eval, "ledger_report", return_value=report), \
                mock.patch.object(quality_eval, "history_profile", return_value=None), \
                mock.patch.object(quality_eval, "run_pricing", return_value=((2.5, 10), "high", None)), \
                mock.patch.object(quality_eval, "largest_reservation", return_value=0), \
                mock.patch.object(quality_eval, "estimate", return_value={"upper": {"ledger_microusd": 1, "calls": 1}}), \
                mock.patch.object(quality_eval, "ledger_records", return_value=[]), \
                mock.patch.object(quality_eval, "ledger_delta", side_effect=lambda _r: {
                    "requests": requests, "blocked": [], "refused": [], "rejected": [], "halts": [], "charged_microusd": 0}), \
                mock.patch.object(quality_eval, "echo_audit", return_value=None), \
                mock.patch.object(quality_eval, "summarize_report", return_value={"review_outcome": "performed"}):
            run = Path(tempfile.mkdtemp(dir=tmp.name))
            batch, source = run / "batch", run / "source"
            batch.mkdir()
            source.mkdir()
            plan = [(case, "before", 1), (case, "after", 1)]
            stopped = quality_eval.execute(cluster, Corpus(), plan, batch, args, True, source, 1,
                                           lambda *a: 0, lambda _p: "tree")
            rows = quality_eval.read_rows(batch)
        return stopped, rows, cluster.submitted

    def test_a_paid_or_capture_batch_stops_after_the_first_variant_without_tools(self):
        stopped, rows, submitted = self.execute([self.turn("investigate", "i1", 1, 0)])
        self.assertEqual(stopped, quality_eval.EXPLORATION_NOT_OFFERED)
        self.assertEqual(len(submitted), 1)  # the second variant never started
        self.assertEqual(rows[0]["invalid"], "exploration_not_offered")
        self.assertEqual(rows[0]["exploration_not_offered"], {"investigate": {"requests": 1, "without_tools": 1}})
        self.assertEqual((rows[1]["status"], rows[1]["invalid"]), ("not_run", "not_run:exploration_not_offered"))
        text = quality_eval.exploration_stop_message({"model_explore": True}, rows)
        self.assertIn("investigate sent 1 of 1 requests without the platform tools", text)
        self.assertIn("not the exploring arm", text)

    def test_tools_offered_and_not_called_and_runs_without_exploration_stay_valid(self):
        stopped, rows, submitted = self.execute([self.turn("investigate", "i1", 1, 3)])
        self.assertIsNone(stopped)
        self.assertEqual([r["invalid"] for r in rows], [None, None])
        self.assertEqual(len(submitted), 2)
        stopped, rows, _ = self.execute([self.turn("investigate", "i1", 1, 0)], explore=False)
        self.assertIsNone(stopped)
        self.assertEqual([r["invalid"] for r in rows], [None, None])

    def test_exploring_calls_with_tools_are_counted_and_an_arm_that_explored_none_is_visible(self):
        _, rows, _ = self.execute([self.turn("investigate", "i1", 1, 3), self.turn("investigate", "i1", 2, 3),
                                   self.turn("verify", "v1", 1, 3), self.turn("documents", "d1", 1, 0)])
        self.assertEqual([r["exploring_calls_offered"] for r in rows], [2, 2])
        # No exploring call was due (no investigation ran): valid, counted as zero.
        _, none, _ = self.execute([self.turn("documents", "d1", 1, 0)])
        self.assertEqual([(r["invalid"], r["exploring_calls_offered"]) for r in none], [(None, 0), (None, 0)])
        spend = quality_score.arm_spend(rows + none)
        self.assertEqual((spend["exploring_calls_offered"], spend["variants_without_exploring_call"]), (4, 2))
        # Without direct reading the rows carry no count and the spend has no such fields.
        _, off, _ = self.execute([self.turn("documents", "d1", 1, 0)], explore=False)
        self.assertNotIn("exploring_calls_offered", off[0])
        self.assertNotIn("exploring_calls_offered", quality_score.arm_spend(off))

    def test_an_exploring_call_that_could_not_start_makes_the_variant_invalid_and_stops(self):
        tasks = [{"key": "review.documents", "status": "succeeded", "reason": None},
                 {"key": "review.investigate", "status": "failed", "reason": "exploration_unavailable"}]
        stopped, rows, submitted = self.execute([self.turn("documents", "d1", 1, 0)], tasks=tasks)
        self.assertEqual(stopped, quality_eval.EXPLORATION_NOT_STARTED)
        self.assertEqual(len(submitted), 1)
        self.assertEqual((rows[0]["invalid"], rows[0]["exploration_not_started"], rows[0]["exploring_calls_offered"]),
                         ("exploration_not_started", ["review.investigate:exploration_unavailable"], 0))
        self.assertEqual(rows[1]["invalid"], "not_run:exploration_not_started")
        self.assertIn("could not start", quality_eval.exploration_stop_message({"model_explore": True}, rows,
                                                                                 quality_eval.EXPLORATION_NOT_STARTED))
        # Slot and triage keys of an exploring role count; other roles' tasks and other reasons do not.
        self.assertEqual(quality_eval.exploration_start_failures([
            {"key": "review.verify.t001", "reason": "model_settings_invalid"},
            {"key": "review.investigate.s002", "reason": "exploration_unavailable"},
            {"key": "review.documents", "reason": "exploration_unavailable"},
            {"key": "review.investigate", "reason": "exploration_budget_exceeded"}], ("investigate", "verify")),
            ["review.investigate.s002:exploration_unavailable", "review.verify.t001:model_settings_invalid"])
        # Skipped for another reason (nothing to investigate): no start failure.
        stopped, rows, _ = self.execute([self.turn("documents", "d1", 1, 0)], tasks=[
            {"key": "review.investigate", "status": "skipped_policy", "reason": "no_review_scope"}])
        self.assertIsNone(stopped)
        self.assertIsNone(rows[0]["invalid"])

    def test_a_batch_that_stopped_for_it_is_no_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            capture = make_batch(tmp, "capture", [{"case": next(iter(CORPUS.by_id)), "variant": "before"}], {}, dry_run=True)
            manifest = json.loads((capture / "manifest.json").read_text())
            (capture / "manifest.json").write_text(json.dumps({**manifest, "stopped": "exploration_not_offered",
                                                               "agent_budget": {"model_explore": True}}))
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}), \
                    self.assertRaisesRegex(SystemExit, "exploration_not_offered"):
                quality_eval.history_profile([capture], budget={"model_explore": True})


class ExplorationRunnerTests(unittest.TestCase):
    """Exploring calls through the relay's Messages front: settings passed as the agent takes them,
    a relay that cannot carry them refused, each call priced as a whole conversation, turns counted
    as requests, and arms that differ outside the registered switches refused."""

    SONNET = {"model": "claude-sonnet-5-5", "max_output_tokens": 16384, "max_input_bytes": (256 << 10) + 16384,
              "upstream_deadline_s": 600.0, "script_sha256": RELAY_SCRIPT}
    PLAN = [({"id": "SYNTHETIC-1"}, "before", 1)]

    @staticmethod
    def args(**kw):
        return argparse.Namespace(review_request_bytes=None, review_output_tokens=None, model_effort=None,
                                  model_roles=kw.get("roles"), model_explore=kw.get("explore", False),
                                  model_explore_budget=kw.get("budget"))

    def test_the_budget_mirrors_the_product_constants(self):
        import re
        go = (SCRIPTS.parent / "internal/worker/explore/explore.go").read_text(encoding="utf-8")
        record = (SCRIPTS.parent / "internal/worker/review/record/exploration.go").read_text(encoding="utf-8")

        def const(name):
            if name.isdigit():
                return int(name)
            text = record if name.startswith("record.") else go
            m = re.search(rf"^\s*{name.removeprefix('record.')}\s*=\s*(\d+|record\.\w+)(?: << (\d+))?\s*$", text, re.M)
            self.assertIsNotNone(m, name)
            if m.group(1).startswith("record."):
                return const(m.group(1))
            return int(m.group(1)) << int(m.group(2) or 0)
        for field, (default, low, high) in quality_eval.EXPLORE_BUDGET.items():
            name = "".join(p.title() for p in field.split("_"))
            self.assertEqual((default, high), (const("Default" + name), const("Max" + name)), field)
            lo = re.search(rf'\{{"{field}", b\.\w+, (\w+), (\w+)\}}', go).group(1)
            # Validate's lower bound; grace's 0 is its default, so its smallest value is 1.
            self.assertEqual(low, max(1, const(lo)), field)
        self.assertEqual(quality_eval.EXPLORE_MAX_TOOL_CALLS, const("record.MaxToolCalls"))
        client = (SCRIPTS.parent / "internal/worker/opencode/client.go").read_text(encoding="utf-8")
        self.assertIn(f"const frontOverheadTokens = {quality_eval.FRONT_OVERHEAD_BYTES >> 10} << 10", client)

    def test_settings_are_recorded_and_passed_as_the_agent_takes_them(self):
        self.assertIsNone(quality_eval.agent_budget(self.args()))
        budget = quality_eval.agent_budget(self.args(explore=True, budget='{"tool_calls": 8, "bytes": 0}'))
        self.assertEqual(budget, {"model_explore": True, "model_explore_budget": {"tool_calls": 8, "bytes": 0}})
        self.assertEqual(quality_eval.exploring_roles(budget), ("investigate", "verify"))
        self.assertEqual(quality_eval.resolved_explore_budget(budget["model_explore_budget"])["bytes"], 96 << 10)
        args = argparse.Namespace(opencode="/oc", model="codeye-gateway/claude-sonnet-5-5", relay_file="/r",
                                  review_max_calls=99)
        argv = quality_eval.review_agent_args(args, "root", budget, None)
        self.assertIn("--model-explore", argv)
        self.assertNotIn("True", argv)  # a boolean flag takes no value
        self.assertEqual(argv[argv.index("--model-explore-budget") + 1], '{"bytes":0,"tool_calls":8}')
        roles = quality_eval.agent_budget(self.args(roles='{"investigate": {"explore": true, "effort": "high"}}'))
        self.assertEqual(quality_eval.exploring_roles(roles), ("investigate",))
        off = quality_eval.agent_budget(self.args(explore=True, roles='{"verify": {"explore": false}}'))
        self.assertEqual(quality_eval.exploring_roles(off), ("investigate",))
        for bad in ({"roles": '{"documents": {"explore": true}}'}, {"roles": '{"verify": {"explore": 1}}'},
                    {"explore": True, "budget": '{"tool_calls": 90, "grace": 10}'},
                    {"explore": True, "budget": '{"turns": 3}'}, {"explore": True, "budget": '{"bytes": 10}'},
                    {"budget": '{"tool_calls": 8}'}):
            with self.assertRaises(SystemExit, msg=bad):
                quality_eval.agent_budget(self.args(**bad))

    def test_a_relay_that_cannot_carry_exploring_calls_is_refused(self):
        budget = {"model_explore": True}
        need = quality_eval.front_input_bytes(budget)
        self.assertEqual(need, (256 << 10) + 16384 + (96 << 10) + (256 << 10))
        import model_budget_relay as gateway
        ready = {**self.SONNET, "tool_round_trips": "messages", "max_input_bytes": need,
                 "token_rates_sha256": gateway.token_rates_digest("claude-sonnet-5-5")}
        quality_eval.check_relay_settings(budget, ready, None)
        quality_eval.check_relay_settings(None, self.SONNET, None)  # not exploring: unchanged
        quality_eval.check_relay_settings(None, ready, None)  # a front relay serves calls that do not explore
        cases = [({**ready, "tool_round_trips": None}, "Messages front"),
                 ({**ready, "max_input_bytes": need - 1}, f"--max-input-bytes {need}"),
                 ({**ready, "model": "gpt-6.2-sol"}, "Claude relay"),
                 ({**ready, "script_sha256": "0" * 64}, "another scripts/model_budget_relay.py"),
                 ({**ready, "token_rates_sha256": None}, "token rates")]
        for relay, words in cases:
            with self.assertRaises(SystemExit, msg=relay) as raised:
                quality_eval.check_relay_settings(budget, relay, None)
            self.assertIn(words, str(raised.exception))
        with self.assertRaises(SystemExit):  # a plan priced at no model
            quality_eval.front_rates(budget, None)
        with self.assertRaises(SystemExit):  # beyond the relay's largest input
            quality_eval.front_rates({**budget, "review_request_bytes": 1 << 20}, "claude-sonnet-5-5")

    def test_an_exploring_call_is_priced_as_a_whole_conversation(self):
        import model_budget_relay as gateway
        rates = gateway.TOKEN_RATES_NANOUSD["claude-sonnet-5-5"]
        prices = gateway.WORST_RATES["claude-sonnet-5-5"]
        plain = quality_eval.estimate(self.PLAN, prices=prices)
        # A run that does not explore is estimated exactly as before, whatever rates it is given.
        self.assertEqual(quality_eval.estimate(self.PLAN, prices=prices, front=rates), plain)
        self.assertNotIn("requests", plain["upper"])
        budget = {"model_explore": True}
        with self.assertRaises(SystemExit):
            quality_eval.estimate(self.PLAN, prices=prices, budget=budget)
        est = quality_eval.estimate(self.PLAN, prices=prices, budget=budget, front=rates)
        call = est["exploration"]["per_call"]["investigate"]
        # Default budget: 24 tool calls, grace 2, so 28 turns at most; constants' first request.
        n, f, s, o, t = 28, 3872, (96 << 10) / 3.0, 600, quality_eval.FRONT_TURN_TOKENS
        upper_in = n * f + (n - 1) * s + (o + t) * n * (n - 1) / 2
        self.assertEqual(call["turns_upper"], n)
        self.assertEqual(call["upper_microusd"], int(1.5 * (upper_in * 2500 + n * o * 10000) / 1000))
        e, d = 13, s / 24 + o + t
        expected = (f * 2500 + (e - 1) * (f * 100 + d * 2500) + d * 100 * (e - 1) * (e - 2) / 2 + e * o * 10000) / 1000
        self.assertEqual(call["expected_microusd"], int(expected))
        self.assertLess(call["expected_microusd"], call["upper_microusd"])
        # Every original role once, a triage and its verify, two contract and two lead requests;
        # investigate and verify calls make up to 28 requests each.
        self.assertEqual(est["upper"]["calls"], plain["upper"]["calls"])
        self.assertEqual(est["upper"]["requests"], int((3 * 1.1 + 2 * 1.1 * n) + 1.1 * (1 + n) + 4 + 0.999))
        self.assertGreater(est["upper"]["ledger_microusd"], plain["upper"]["ledger_microusd"] + 2 * call["upper_microusd"])
        self.assertIn("no cache hit", est["exploration"]["note"])
        # The upper never assumes a cache hit: it is margin times what the relay would settle for
        # the N turns if every input token of each were a 5-minute cache write.
        settled = sum(gateway.front_cost({"input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": o,
                                          "cache_creation_input_tokens": round(f + (s + (k - 1) * (o + t) if k > 1 else 0))},
                                         rates)[0] for k in range(1, n + 1))
        self.assertAlmostEqual(call["upper_microusd"], 1.5 * settled, delta=1.5 * n * 3)
        self.assertEqual(est["exploration"]["max_input_bytes"], quality_eval.front_input_bytes(budget))

    def test_the_gate_counts_turns_as_requests_both_ways(self):
        import model_budget_relay as gateway
        rates = gateway.TOKEN_RATES_NANOUSD["claude-sonnet-5-5"]
        budget = {"model_explore": True}
        est = quality_eval.estimate(self.PLAN, prices=(2, 10), budget=budget, front=rates)
        relay = {**self.SONNET, "max_input_bytes": quality_eval.front_input_bytes(budget)}
        largest = quality_eval.largest_reservation(budget, relay, (2, 10), rates)
        # The last turn also reserves for every earlier turn's output sent back (27 turns of 16384).
        self.assertEqual(largest, gateway.front_reservation(relay["max_input_bytes"], gateway.MAX_FRONT_MESSAGES, True,
                                                            16384, rates, replayed_tokens=27 * 16384)[1])
        self.assertGreater(largest, quality_eval.largest_reservation(None, relay, (2, 10)))
        # An exploring run is admitted on expected x 3 and its largest single turn, not on the upper.
        admission = est["admission"]
        self.assertEqual(admission["ledger_microusd"], int(3 * est["expected"]["ledger_microusd"]))
        self.assertLess(admission["ledger_microusd"], est["upper"]["ledger_microusd"])
        room = max(admission["ledger_microusd"], largest)
        self.assertLess(room, est["upper"]["ledger_microusd"])
        report = {"remaining_microusd": room, "max_requests": admission["requests"], "requests": 0, "halted": False}
        self.assertEqual(quality_eval.budget_gate(est, report, 0, 0, largest=largest), [])
        poorer = quality_eval.budget_gate(est, {**report, "remaining_microusd": room - 1}, 0, 0, largest=largest)
        self.assertEqual(len(poorer), 1)
        tiny = quality_eval.budget_gate(est, {**report, "remaining_microusd": largest - 1}, 0, 0, largest=largest)
        self.assertEqual(len(tiny), 1)
        fewer = quality_eval.budget_gate(est, {**report, "max_requests": admission["requests"] - 1}, 0, 0,
                                         largest=largest)
        self.assertEqual(len(fewer), 1)
        self.assertIn(f"{admission['requests']} requests", fewer[0])
        self.assertIn(f"--max-requests {admission['requests']}", fewer[0])
        # Requests are the planned calls at their expected turns; the calls alone would have fit.
        self.assertLess(est["upper"]["calls"], admission["requests"] - 1)
        self.assertLess(admission["requests"], est["upper"]["requests"])
        # A run that does not explore keeps the upper as its gate.
        plain = quality_eval.estimate(self.PLAN, prices=(2, 10))
        self.assertNotIn("admission", plain)
        self.assertEqual(len(quality_eval.budget_gate(plain, {**report, "remaining_microusd": plain["upper"]["ledger_microusd"] - 1,
                                                               "max_requests": 1000}, 0, 0)), 1)

    def test_front_turns_are_one_call_and_reported_per_arm(self):
        # A call that does not explore goes through the same front (no tools, no effort named).
        records = [{"type": "reserve", "id": "a", "role_hint": "documents", "input_bytes": 9000, "api": "messages",
                    "conversation": "ses_doc", "turn": 1, "tools": 0, "effort": None, "effort_source": "absent"},
                   {"type": "settle", "id": "a", "status": "ok", "charged_microusd": 50,
                    "usage": {"prompt_tokens": 900, "completion_tokens": 40, "cached_tokens": 0}}]
        for turn in (1, 2, 3):
            records += [{"type": "reserve", "id": f"t{turn}", "role_hint": "investigate", "input_bytes": 20000 * turn,
                         "api": "messages", "conversation": "ses_one", "turn": turn, "effort": "high", "tools": 3},
                        {"type": "settle", "id": f"t{turn}", "status": "ok", "charged_microusd": 100,
                         "usage": {"prompt_tokens": 1000, "completion_tokens": 50, "cached_tokens": 600,
                                   "cache_creation_tokens": 300, "input_tokens": 100}}]
        records.append({"type": "rejected", "code": "conversation_turn_limit", "conversation": "ses_one", "turn": 97})
        records.append({"type": "rejected", "code": "unsupported_block_field", "conversation": "ses_one", "turn": 2,
                        "detail": {"where": "messages[1].content[1]", "block_type": "tool_use", "names": ["caller"]}})
        delta = quality_eval.ledger_delta(records)
        # The operator reads what was unknown from the row (a rejection without detail adds none).
        self.assertEqual(delta["rejected_details"], [{"code": "unsupported_block_field", "turn": 2, "detail": {
            "where": "messages[1].content[1]", "block_type": "tool_use", "names": ["caller"]}}])
        self.assertFalse(quality_eval.exploring_turn(delta["requests"][0]))
        self.assertEqual(delta["requests"][0]["effort"], "absent")
        self.assertEqual([(q["conversation"], q["turn"]) for q in delta["requests"][1:]],
                         [("ses_one", 1), ("ses_one", 2), ("ses_one", 3)])
        self.assertTrue(all(quality_eval.exploring_turn(q) for q in delta["requests"][1:]))
        self.assertEqual(quality_eval.review_invalid(None, delta, "performed"), "relay_rejected")
        row = {"case": "HOLD-GO-06", "variant": "before", "ledger": delta, "calls": 2,
               "exploring_calls": [{"role": "investigate", "turns": 3, "tool_calls": 4}]}
        with tempfile.TemporaryDirectory() as tmp:
            batch = make_batch(tmp, "capture", [row], {}, dry_run=True)
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([batch])
        self.assertEqual(hist["per_key"][("HOLD-GO-06", "before")], {"documents": 1, "investigate": 1})
        self.assertEqual(hist["input_bytes_max"]["investigate"], 20000)  # the first turn's request
        self.assertEqual(hist["exploring"]["investigate"],
                         {"calls": 1, "turns_mean": 3.0, "turns_max": 3, "tool_calls_mean": 4.0,
                          "charged_mean": None})  # a capture's charge is the fake upstream's
        est = quality_eval.estimate([({"id": "HOLD-GO-06"}, "before", 1)], history=hist, prices=(2, 10),
                                    budget={"model_explore": True},
                                    front=__import__("model_budget_relay").TOKEN_RATES_NANOUSD["claude-sonnet-5-5"])
        self.assertEqual(est["exploration"]["per_call"]["investigate"]["turns_expected"], 3.0)
        self.assertEqual(est["expected"]["requests"], 4.0)
        spend = quality_score.arm_spend([row], "low")
        self.assertEqual(spend["tokens"], {"input": 900 + 300, "cache_write": 900, "cache_read": 1800, "output": 190})
        self.assertEqual((spend["calls"], spend["requests"], spend["front_calls"], spend["front_turns"]), (2, 4, 2, 4))
        self.assertEqual(spend["requests_by_api"], {"messages": 4})
        self.assertEqual((spend["exploring_calls"], spend["exploring_turns"], spend["tool_calls"]), (1, 3, 4))
        self.assertEqual(spend["requests_by_effort"], {"absent": 1, "high": 3})
        self.assertEqual((spend["wasted_microusd"], spend["model_refusals"], spend["excluded"]), (0, 0, {}))
        self.assertEqual(spend["charged_microusd"], 350)

    def test_exploring_calls_are_summarized_from_the_records(self):
        rep = report([])
        rep.update({"tasks": [], "coverage": {"ai_review": {"status": "performed"}, "review_calls": []}})
        calls = [{"role": "investigate", "request_sha256": "a", "attempt": 1, "turns": 4,
                  "tool_calls": [{}, {}, {}]},
                 {"role": "documents", "request_sha256": "b", "attempt": 1}]
        out = quality_eval.summarize_report(rep, [{"calls": calls}, {"calls": calls[:1]}])
        self.assertEqual(out["exploring_calls"], [{"role": "investigate", "turns": 4, "tool_calls": 3}])
        self.assertNotIn("exploring_calls", quality_eval.summarize_report(rep, [{"calls": calls[1:]}]))

    def test_rows_carry_the_review_options_and_the_ceilings_limits(self):
        rep = report([])
        counts = {"options": ["investigation_split"], "passes": [{"purpose": "contract_comparisons", "sent": 1, "accepted": 1, "calls": 2}]}
        rep.update({"tasks": [{"key": "review.investigate.s002", "status": "budget_exhausted"}],
                    "coverage": {"ai_review": {"status": "performed", "review_options": ["investigation_split"]}, "review_calls": [
                        {"role": "investigate", "task_key": "review.investigate", "outcome": "accepted", "pack_sha256": "d"},
                        {"role": "investigate", "task_key": "review.investigate", "purpose": "contract_comparisons", "outcome": "accepted", "pack_sha256": "e"}]},
                    "code_review": {"review_options": counts, "ledger": {
                        "calls_used": 20, "max_calls": 20, "primary_slots_budget_exhausted": 1,
                        "modules": [{"files_budget_exhausted": 2, "files_not_planned": 1}, {"files_budget_exhausted": 1, "files_not_planned": 0}],
                        "files": [{"remaining": [{"start_line": 1, "end_line": 10, "reason": "review_budget_exhausted"},
                                                 {"start_line": 20, "end_line": 24, "reason": "review_slice_limit"},
                                                 {"start_line": 30, "end_line": 30, "reason": "not_requested"}]}]}}})
        row = quality_eval.summarize_report(rep, [])
        self.assertEqual((row["review_options"], row["review_option_counts"]), (["investigation_split"], counts))
        self.assertEqual(row["review_limits"], {"calls_used": 20, "max_calls": 20, "tasks_budget_exhausted": 1,
                                                "primary_slots_budget_exhausted": 1, "files_budget_exhausted": 3,
                                                "review_slice_limit": 1, "review_slice_limit_lines": 5,
                                                "review_budget_exhausted_lines": 10})
        self.assertEqual([c.get("purpose") for c in row["review_calls"]], [None, "contract_comparisons"])
        # The arm's switches agree with the records', or the variant is not measured.
        mismatch = quality_eval.review_options_mismatch
        self.assertIsNone(mismatch(row, {"model_investigation_split": True}))
        self.assertEqual(mismatch(row, None), "arm none, report ['investigation_split']")
        self.assertIn("arm ['investigation_perspectives', 'investigation_split']",
                      mismatch(row, {"model_investigation_split": True, "model_investigation_perspectives": True}))
        plain = quality_eval.summarize_report({**rep, "coverage": {**rep["coverage"], "ai_review": {"status": "performed"}}}, [])
        self.assertNotIn("review_options", plain)
        self.assertIsNotNone(mismatch(plain, {"model_repository_map": True}))
        self.assertIsNone(mismatch(plain, {}))
        # A review that sent nothing names no options and is judged by its other reasons.
        self.assertIsNone(mismatch({**plain, "review_calls": [{"role": "investigate"}]}, {"model_repository_map": True}))
        self.assertIsNone(quality_eval.summarize_report({**rep, "code_review": {}}, [])["review_limits"])

    def test_rows_carry_the_effort_each_review_call_sent(self):
        rep = report([])
        rep.update({"tasks": [], "coverage": {"ai_review": {"status": "performed"}, "review_calls": [
            {"role": "investigate", "outcome": "accepted", "effort": "xhigh"}, {"role": "documents", "outcome": "accepted"}]}})
        calls = quality_eval.summarize_report(rep, [])["review_calls"]
        self.assertEqual(calls[0]["effort"], "xhigh")
        self.assertNotIn("effort", calls[1])  # a call that sent none, as in the report

    def test_arms_that_differ_in_an_unregistered_setting_are_refused(self):
        base = {"review_request_bytes": 100000, "model_roles": {"verify": {"output_tokens": 4000}}}
        effort = {**base, "model_effort": "high", "model_roles": {"verify": {"output_tokens": 4000, "effort": "max"}}}
        explore = {**effort, "model_explore": True, "model_explore_budget": {"tool_calls": 8}}
        fixed = [quality_eval.arm_split(b)[0] for b in (base, effort, explore)]
        self.assertEqual(fixed[0], fixed[1])
        self.assertEqual(fixed[1], fixed[2])
        self.assertEqual(quality_eval.arm_split(explore)[1],
                         {"model_effort": "high", "model_roles": {"verify": {"effort": "max"}},
                          "model_explore": True, "model_explore_budget": {"tool_calls": 8}})

        def arm(budget, **over):
            return {"fixed": {"model": "codeye-gateway/claude-sonnet-5-5", "pack_digest": "p", "review_max_calls": 99,
                              "agent_budget": quality_eval.arm_split(budget)[0], **over},
                    "switches": quality_eval.arm_split(budget)[1]}
        with tempfile.TemporaryDirectory() as tmp:
            for name, value in (("a", arm(base)), ("none", None)):
                (Path(tmp) / name).mkdir()
                (Path(tmp) / name / "manifest.json").write_text(json.dumps({"arm": value}))
            first = Path(tmp) / "a"
            self.assertEqual(quality_eval.arm_refusal(arm(explore), [first]), [])
            for other, word in ((arm({**explore, "review_request_bytes": 90000}), "agent_budget"),
                                (arm({**explore, "model_roles": {"verify": {"output_tokens": 8000, "explore": True}}}),
                                 "agent_budget"),
                                (arm(explore, model="codeye-gateway/claude-opus-5-5"), "model"),
                                (arm(explore, pack_digest="q"), "pack_digest"),
                                (arm(explore, review_max_calls=60), "review_max_calls")):
                refusal = quality_eval.arm_refusal(other, [first])
                self.assertEqual(len(refusal), 1, other)
                self.assertIn(word, refusal[0])
            self.assertIn("records no arm", quality_eval.arm_refusal(arm(base), [Path(tmp) / "none"])[0])

    def test_an_effort_switch_carries_the_cap_and_time_limit_it_gives(self):
        # TC-449: on a Claude relay an xhigh or max effort switch raises the cap its roles send
        # (64,000) and their time limit while agent_budget, a fixed item, stays the same; the arm
        # records those per-role limits as derived from the switches, and score shows them.
        model = "codeye-gateway/claude-sonnet-5-5"
        base = {"review_output_tokens": 16384}
        effort = {**base, "model_roles": {"investigate": {"effort": "xhigh"}}}
        self.assertEqual(quality_eval.arm_split(base)[0], quality_eval.arm_split(effort)[0])
        before, after = (quality_eval.arm_role_limits(b, None, model) for b in (base, effort))
        self.assertEqual(before["investigate"], {"output_tokens": 16384, "timeout_seconds": 600})
        self.assertEqual(after["investigate"], {"output_tokens": 64000, "timeout_seconds": 1200})
        self.assertEqual(after["verify"], before["verify"])
        self.assertEqual(quality_eval.arm_role_limits({"model_effort": "max"}, 1500, model)["triage"],
                         {"output_tokens": 64000, "timeout_seconds": 1500})
        text = quality_score.role_limits_text(after)
        self.assertIn("64000/1200s: investigate", text)
        self.assertIn("16384/600s: contract", text)
        self.assertEqual(quality_score.role_limits_text(None), "-")
        args = mock.Mock(model=model, dry_run=False, review_max_calls=99, no_repo_code_grant=False,
                         toolchain_path=None, go="/usr/bin/true")
        with mock.patch.object(quality_eval, "checkout_state", return_value={"commit": "c"}):
            arm = quality_eval.arm_of_run(args, effort, [], {"tree_digest": "p"}, mock.Mock(digest="d"), None, None,
                                          "low", {"model": "claude-sonnet-5-5"}, {"sha256": "s", "allow_model_echo": False},
                                          {}, [], [])
        self.assertEqual(arm["role_limits"], after)
        self.assertNotIn("role_limits", arm["fixed"])


class FrontRunTests(unittest.TestCase):
    """One relay front for every arm, admission of exploring variants, requests per ledger,
    declared comparisons and the model's refusals."""

    SONNET = "claude-sonnet-5-5"

    def rates(self):
        import model_budget_relay as gateway
        return gateway.TOKEN_RATES_NANOUSD[self.SONNET]

    def test_calls_that_name_no_effort_run_at_the_providers_default_on_the_front(self):
        self.assertEqual(quality_eval.run_effort("messages", "codeye-gateway/claude-sonnet-5-5", "low"), "high")
        self.assertEqual(quality_eval.run_effort("messages", "claude-opus-5-5", "low"), "medium")
        self.assertEqual(quality_eval.run_effort("chat_completions", "claude-sonnet-5-5", "low"), "low")
        self.assertEqual(quality_eval.front_prices(self.rates()), (2.5, 10.0))
        self.assertEqual(quality_eval.relay_front({"tool_round_trips": "messages"}), "messages")
        self.assertEqual(quality_eval.relay_front({}), "chat_completions")
        report = {"pricing": {"input_worst_microusd_per_token": 2, "output_microusd_per_token": 10}, "effort": "low",
                  "relay_front": "messages"}
        relay = {"model": self.SONNET, "tool_round_trips": "messages"}
        prices, effort, rates = quality_eval.run_pricing(None, relay, report)
        self.assertEqual((prices, effort, rates), ((2.5, 10.0), "high", self.rates()))
        self.assertEqual(quality_eval.run_pricing(None, {"model": self.SONNET}, {**report, "relay_front": "chat_completions"}),
                         ((2, 10), "low", None))
        with self.assertRaisesRegex(SystemExit, "ledger was not started"):
            quality_eval.run_pricing(None, relay, {**report, "relay_front": "chat_completions"})

    def test_an_exploring_variants_expected_cost_comes_from_real_rows_when_recorded(self):
        rows = [{"case": "HOLD-GO-06", "variant": "before", "calls": 1, "ledger": {"requests": [
            {"role": "investigate", "conversation": "s1", "turn": t, "tools": 3, "charged_microusd": 40_000,
             "input_bytes": 9000} for t in (1, 2, 3)]}}]
        with tempfile.TemporaryDirectory() as tmp:
            batch = make_batch(tmp, "real", rows, {})
            with mock.patch.object(quality_eval, "pack_tree", return_value={"id": PACK_ID}):
                hist = quality_eval.history_profile([batch])
        self.assertEqual(hist["exploring"]["investigate"]["charged_mean"], 120_000)
        est = quality_eval.estimate([({"id": "HOLD-GO-06"}, "before", 1)], history=hist, prices=(2.5, 10),
                                    budget={"model_roles": {"investigate": {"explore": True}}}, front=self.rates())
        call = est["exploration"]["per_call"]["investigate"]
        self.assertEqual((call["expected_microusd"], call["expected_basis"]),
                         (120_000, "history: measured charge per conversation"))
        self.assertEqual(est["admission"]["ledger_microusd"], 3 * est["expected"]["ledger_microusd"])

    def test_the_worked_example_of_one_exploring_call(self):
        # One investigate call at the default exploration budget on Sonnet 5.5, effort absent
        # (the provider's default, high) and xhigh: the figures the documentation quotes.
        out = {}
        for effort in ("high", "xhigh"):
            budget = {"model_roles": {"investigate": {"explore": True, "effort": effort}}}
            est = quality_eval.explore_estimate(budget, rates=self.rates(), history=None, margin=1.5,
                                                out_assumed=lambda r: quality_eval.EFFORT_OUTPUT_TOKENS[effort],
                                                first_tokens=lambda r: quality_eval.CONSTANTS["input_tokens_per_call"])
            out[effort] = est["investigate"]
        self.assertEqual(out["high"]["turns_upper"], 28)
        self.assertEqual(out["high"]["turns_expected"], 13)
        self.assertEqual({e: (c["expected_microusd"], c["upper_microusd"]) for e, c in out.items()},
                         {"high": (749_436, 11_800_080), "xhigh": (1_415_836, 19_150_080)})

    def test_a_refusal_excludes_the_variant_and_is_counted_per_arm(self):
        delta = {"requests": [{"status": "ok", "charged_microusd": 10}, {"status": "refusal", "charged_microusd": 90}],
                 "blocked": [], "refused": [], "rejected": [], "charged_microusd": 100}
        self.assertEqual(quality_eval.review_invalid(None, delta, "performed"), "model_refusal")
        cut = {"requests": [{"status": "ok", "charged_microusd": 70}], "blocked": [], "refused": ["budget_exhausted"],
               "rejected": [], "charged_microusd": 70}
        self.assertEqual(quality_eval.review_invalid(None, cut, "performed"), "budget_refused")
        rows = [{"ledger": delta, "invalid": "model_refusal"}, {"ledger": cut, "invalid": "budget_refused"}]
        spend = quality_score.arm_spend(rows, "high")
        self.assertEqual((spend["model_refusals"], spend["wasted_microusd"], spend["charged_microusd"]), (1, 70, 170))
        self.assertEqual(spend["excluded"], {"budget_refused": 1, "model_refusal": 1})

    def test_a_declared_comparison_checks_every_later_arm_and_score_needs_checked_arms(self):
        def arm(**over):
            return {"fixed": {"model": "codeye-gateway/claude-sonnet-5-5", "relay_front": "messages",
                              "relay_script_sha256": "s", "token_rates_sha256": "r", "upstream": "anthropic", **over},
                    "switches": {}}
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.assertEqual(quality_eval.comparison_arms(root, None, "a"), (None, []))
            with self.assertRaises(SystemExit):
                quality_eval.comparison_arms(root, "Bad Name", "a")
            self.assertEqual(quality_eval.comparison_arms(root, "effort-explore", "a"), ("effort-explore", []))
            quality_eval.register_comparison(root, "effort-explore", "a")
            name, against = quality_eval.comparison_arms(root, "effort-explore", "b")
            self.assertEqual(against, [root / "a"])
            with self.assertRaises(SystemExit):
                quality_eval.comparison_arms(root, "effort-explore", "a")

            def batch(name, arm_doc, comparison, apis=("messages",)):
                (root / name).mkdir()
                (root / name / "manifest.json").write_text(json.dumps({
                    "condition": "review", "arm": arm_doc, "comparison": comparison,
                    "spend": {"requests_by_api": {a: 1 for a in apis}}}))
                return root / name
            a = batch("a", arm(), {"name": "effort-explore", "checked": True})
            # Every fixed setting of one transport takes part in the arm check.
            for key, value in (("relay_front", "chat_completions"), ("relay_script_sha256", "t"),
                               ("token_rates_sha256", "q"), ("upstream", "test-loopback")):
                self.assertIn(key, quality_eval.arm_refusal(arm(**{key: value}), [a])[0])
            b = batch("b", arm(), {"name": "effort-explore", "checked": True})
            self.assertEqual(quality_eval.comparison_refusal([a, b]), [])
            self.assertEqual(quality_eval.comparison_refusal([a]), [])
            loose = batch("loose", arm(), None)
            self.assertIn("not a checked arm", quality_eval.comparison_refusal([a, loose])[0])
            # Batches that name no comparison (a pack or build comparison, earlier batches) are
            # scored as before unless --arms asks for the arm check.
            older = batch("older", arm(pack_digest="other"), None)
            self.assertEqual(quality_eval.comparison_refusal([loose, older]), [])
            self.assertIn("not a checked arm", quality_eval.comparison_refusal([loose, older], arms=True)[0])
            other = batch("other", arm(), {"name": "other", "checked": True})
            self.assertIn("different comparisons", quality_eval.comparison_refusal([a, other])[-1])
            mixed = batch("mixed", arm(), {"name": "effort-explore", "checked": True},
                          apis=("messages", "chat_completions"))
            self.assertIn("more than one relay front", quality_eval.comparison_refusal([a, mixed])[0])
            changed = batch("changed", arm(relay_front="chat_completions"), {"name": "effort-explore", "checked": True})
            self.assertIn("relay_front", quality_eval.comparison_refusal([a, changed])[0])

    def test_plan_prints_the_expected_and_worst_case_figures(self):
        argv = ["plan", "--cases", next(iter(CORPUS.by_id)), "--model", "codeye-gateway/claude-sonnet-5-5",
                "--model-explore"]
        with mock.patch("sys.stdout", new_callable=io.StringIO) as out:
            quality_eval.main(argv)
        doc = json.loads(out.getvalue())
        self.assertIn("예상(추정)", doc["summary"])
        self.assertIn("최악 가정(보증 아님)", doc["summary"])
        self.assertIn("hard cap", doc["summary"])
        self.assertEqual(doc["estimate"]["effort"], "high")  # the provider's default on the front
        self.assertEqual(doc["usd"]["admission"], doc["estimate"]["admission"]["ledger_microusd"] / 1e6)
        with mock.patch("sys.stdout", new_callable=io.StringIO), self.assertRaises(SystemExit):
            quality_eval.main(argv + ["--effort", "low"])
        # The per-role cap and time limit the agent will use, as the run's arm records them.
        self.assertEqual(doc["role_limits"]["investigate"], {"output_tokens": 16384, "timeout_seconds": 600})
        with mock.patch("sys.stdout", new_callable=io.StringIO) as out:
            quality_eval.main(argv + ["--model-effort", "xhigh"])
        self.assertEqual(json.loads(out.getvalue())["role_limits"]["investigate"],
                         {"output_tokens": 64000, "timeout_seconds": 1200})


class CaptureListTests(unittest.TestCase):
    def test_capture_list_is_a_valid_list_that_blocks_nothing(self):
        import model_budget_relay as gateway
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "capture.json"
            quality_eval.capture_list(out, CORPUS)
            phrases = gateway.load_forbidden(str(out))
            self.assertEqual((phrases.purpose, phrases.corpus_digest), (gateway.FORBIDDEN_CAPTURE, CORPUS.digest))
            texts = [t for v in ("before", "after") for t in CORPUS.render(CORPUS.by_id["HOLD-GO-06"], v).values()]
            self.assertEqual(phrases.matches(texts), [])
            with self.assertRaises(FileExistsError):
                quality_eval.capture_list(out, CORPUS)


class RegistryTests(unittest.TestCase):
    def test_label_prior_real_revisions_only(self):
        with tempfile.TemporaryDirectory() as root:
            entry = {"pack_id": PACK_ID, "pack_digest": "a" * 64, "corpus_digest": CORPUS.digest,
                     "condition": "review", "first_run_at": "t1", "dry_run": True}
            self.assertTrue(quality_eval.register(root, entry))
            self.assertFalse(quality_eval.register(root, dict(entry, first_run_at="t2"))) # append once
            entries = quality_eval.registry_entries(root)
            self.assertEqual(quality_eval.holdout_labels(entries, PACK_ID, "b" * 64, CORPUS.digest), ([], []))
            quality_eval.register(root, dict(entry, dry_run=False))
            entries = quality_eval.registry_entries(root)
            self.assertEqual(quality_eval.holdout_labels(entries, PACK_ID, "b" * 64, CORPUS.digest),
                             ([quality_eval.HOLDOUT_LABEL], ["a" * 64]))
            self.assertEqual(quality_eval.holdout_labels(entries, PACK_ID, "a" * 64, CORPUS.digest), ([], []))
            self.assertEqual(quality_eval.holdout_labels(entries, "analyzers", "b" * 64, CORPUS.digest), ([], []))  # another pack id
            self.assertEqual(len(Path(root, quality_eval.REGISTRY).read_text().splitlines()), 2)

    def test_ledger_delta_attributes_blocks_and_refusals(self):
        records = [{"type": "reserve", "id": "1", "role_hint": "investigate", "input_bytes": 10, "message_count": 2,
                    "reserved_microusd": 900},
                   {"type": "settle", "id": "1", "status": "ok", "charged_microusd": 100, "usage": {"prompt_tokens": 3}},
                   {"type": "blocked", "role_hint": "verify", "matches": ["X/token/0"], "match_count": 1},
                   {"type": "refused", "code": "budget_exhausted"},
                   {"type": "reserve", "id": "2", "role_hint": "verify", "input_bytes": 20, "reserved_microusd": 700}]
        d = quality_eval.ledger_delta(records)
        self.assertEqual(d["charged_microusd"], 800)  # the pending reservation counts in full
        self.assertEqual([q["status"] for q in d["requests"]], ["ok", "pending"])
        self.assertEqual(d["blocked"][0]["role"], "verify")
        self.assertEqual(d["refused"], ["budget_exhausted"])


class ScoringTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        rows = [{"case": "HOLD-GO-06", "variant": "before"}, {"case": "HOLD-GO-06", "variant": "after"},
                {"case": "HOLD-GO-10", "variant": "before"}, {"case": "HOLD-GO-01", "variant": "before"},
                {"case": "HOLD-GO-02", "variant": "before", "invalid": "blocked_answer_leak"}]
        reports = {
            "HOLD-GO-06.before.1": report([finding("f1", "counters.go", 23, 23, producer="tool", validation="unreviewed"),
                                         finding("f2", "counters.go", 22, 25),
                                         finding("f3", "middleware.go", 5, 6, validation="inconclusive")]),
            "HOLD-GO-06.after.1": report([finding("g1", "counters.go", 23, 24)]),
            "HOLD-GO-10.before.1": report([finding("n1", "poller.go", 40, 41, title="Poller leaks")]),
            "HOLD-GO-01.before.1": report([]),
            "HOLD-GO-02.before.1": report([finding("x", "manifest.go", 30, 30)]),
        }
        self.batch = make_batch(self.tmp.name, "b1", rows, reports)

    def tearDown(self):
        self.tmp.cleanup()

    def template(self):
        return quality_score.judgment_template(self.batch, CORPUS)

    def test_template_prefills_auto_matches_only(self):
        t = self.template()
        keys = [i["key"] for i in t["items"]]
        self.assertNotIn("HOLD-GO-02.before.1", keys)  # invalid rows are not judged
        items = {i["key"]: i for i in t["items"]}
        auto = {f["finding_id"]: f["auto_match"] for f in items["HOLD-GO-06.before.1"]["findings"]}
        self.assertEqual(auto["f1"]["kind"], "positive")
        self.assertIsNone(auto["f3"])
        self.assertEqual(items["HOLD-GO-06.after.1"]["findings"][0]["auto_match"]["kind"], "after_mapped")
        self.assertEqual(items["HOLD-GO-10.before.1"]["findings"][0]["auto_match"]["kind"], "suspect")
        self.assertTrue(all(f["verdict"] is None for i in t["items"] for f in i["findings"]))

    def metrics(self, judgment_files=()):
        manifest, rows, reports = quality_score.load_batch(self.batch)
        judgments, conflicts, _ = quality_score.load_judgments(judgment_files)
        return quality_score.batch_metrics(manifest, rows, reports, judgments, CORPUS, batch_dir=self.batch), conflicts

    def test_code_exposure_comes_from_records_not_the_file_count(self):
        # GO-06 before: investigate saw the labelled file; GO-01 before: README only (still counted by llm_exposed_files).
        def keep(key, stage, evidence, outcome="accepted"):
            d = Path(self.batch) / "records" / key
            d.mkdir(parents=True, exist_ok=True)
            (d / f"review.{stage}-0.json").write_text(json.dumps(
                {"stage": stage, "calls": [{"outcome": outcome}] if outcome else [], "evidence": evidence}))
        keep("HOLD-GO-06.before.1", "investigate", [{"path": "counters.go", "kind": "code"},
                                                  {"path": "README.md", "kind": "document"}])
        keep("HOLD-GO-01.before.1", "investigate", [{"path": "README.md", "kind": "document"}])
        # prepared but never answered: a blocked call and a stage without calls are not exposure
        keep("HOLD-GO-01.before.1", "verify", [{"path": "manifest.go", "kind": "code"}], outcome="model_unavailable")
        keep("HOLD-GO-01.before.1", "documents", [{"path": "load.go", "kind": "code"}], outcome=None)
        s = self.metrics()[0]["structural"]
        self.assertEqual(s["model_saw_snapshot_files"]["k"], 4)
        self.assertEqual((s["model_saw_code"]["k"], s["model_saw_code"]["n"]), (1, 4))
        self.assertEqual((s["labelled_file_in_investigate"]["k"], s["labelled_file_in_investigate"]["n"]), (1, 2))
        self.assertIn("HOLD-GO-01.before.1", s["no_code_variants"])
        self.assertNotIn("HOLD-GO-06.before.1", s["no_code_variants"])

    def test_unjudged_items_are_counted_not_scored(self):
        m, _ = self.metrics()
        recall = m["metrics"]["known_defect_recall"]
        # GO-06 before has unjudged findings -> unjudged; GO-01 before has no finding -> determinable miss.
        self.assertEqual((recall["k"], recall["n"], recall["unjudged"]), (0, 1, 1))
        self.assertEqual(m["excluded"], {"blocked_answer_leak": 1})
        s = m["structural"]
        self.assertEqual((s["auto_location_hit_before"]["k"], s["auto_location_hit_before"]["n"]), (1, 2))
        self.assertEqual(s["auto_location_reflag_after"]["k"], 1)
        self.assertEqual(s["auto_suspect_flag_normal"]["k"], 1)
        self.assertEqual(s["auto_duplicate_candidates"]["findings"], 1)  # f2 overlaps f1

    def test_judged_metrics_and_conflicts(self):
        t = self.template()
        for item in t["items"]:
            for f in item["findings"]:
                if f["finding_id"] == "f2":
                    f.update(verdict="valid_actionable", matches_label=True)
                elif f["finding_id"] == "g1":
                    f.update(verdict="false_positive", matches_label=True)
                elif f["finding_id"] == "n1":
                    f.update(verdict="false_positive", matches_label=False)
        a = Path(self.tmp.name, "a.json")
        a.write_text(json.dumps(dict(t, judge="coordinator")))
        m, _ = self.metrics([a])
        mm = m["metrics"]
        self.assertEqual((mm["known_defect_recall"]["k"], mm["known_defect_recall"]["n"]), (1, 2))
        self.assertEqual((mm["known_defect_recall_model_findings"]["k"], mm["known_defect_recall_model_findings"]["n"]), (1, 2))
        self.assertEqual((mm["same_defect_reflag_after"]["k"], mm["same_defect_reflag_after"]["n"]), (1, 1))
        fp = mm["false_positive_rate"]["actionable_findings"]
        self.assertEqual((fp["tricky_normal"]["k"], fp["after"]["k"], fp["combined"]["n"]), (1, 1, 2))
        self.assertEqual((mm["actionable_precision"]["k"], mm["actionable_precision"]["n"]), (1, 3))
        self.assertEqual(m["breakdown"]["language"]["go"]["known_defect_recall"]["k"], 1)
        # A second judge disagreeing on f2 makes it unjudged rather than picking a side.
        t2 = json.loads(a.read_text())
        for item in t2["items"]:
            for f in item["findings"]:
                if f["finding_id"] == "f2":
                    f["verdict"] = "insufficient_evidence"
        b = Path(self.tmp.name, "b.json")
        b.write_text(json.dumps(t2))
        m, conflicts = self.metrics([a, b])
        self.assertEqual(len(conflicts), 1)
        self.assertEqual(m["metrics"]["known_defect_recall"]["unjudged"], 1)

    def test_variance_and_independence(self):
        rows = [{"case": "HOLD-GO-06", "variant": "before", "repeat": 1}, {"case": "HOLD-GO-06", "variant": "before", "repeat": 2}]
        reports = {"HOLD-GO-06.before.1": report([finding("a", "counters.go", 23, 23)]),
                   "HOLD-GO-06.before.2": report([])}
        batch = make_batch(self.tmp.name, "rep", rows, reports, labels=[quality_eval.HOLDOUT_LABEL])
        manifest, rows_, reports_ = quality_score.load_batch(batch)
        m = quality_score.batch_metrics(manifest, rows_, reports_, {}, CORPUS)
        item = m["variance"]["items"][0]
        self.assertEqual((item["repeats"], item["auto_location_hit_agreement"], item["fingerprint_jaccard_mean"]), (2, 0.5, 0.0))
        result = {"batches": [m, m], "comparison": {"independent": False, "not_independent_because": ["rep"]}}
        self.assertIn("independent comparison: False", quality_score.render_table(result))
        self.assertIn("| role output cap / timeout (from the switches) | - | - |", quality_score.render_table(result))
        limited = {**m, "role_limits": {"investigate": {"output_tokens": 64000, "timeout_seconds": 1200}}}
        self.assertIn("| 64000/1200s: investigate | - |",
                      quality_score.render_table({**result, "batches": [limited, m]}))


class RealReportTests(unittest.TestCase):
    """A real tools-condition report (go vet + staticcheck, captured from the dry run) re-checked against
    freshly materialized corpus inputs: evidence validity and auto-matching on real bytes."""

    def test_captured_report(self):
        rows = [json.loads(l) for l in (TESTDATA / "rows.jsonl").read_text().splitlines() if l.strip()]
        with tempfile.TemporaryDirectory() as tmp:
            batch = Path(tmp) / "captured"
            (batch / "reports").mkdir(parents=True)
            (batch / "manifest.json").write_text((TESTDATA / "manifest.json").read_text())
            (batch / "rows.jsonl").write_text((TESTDATA / "rows.jsonl").read_text())
            for row in rows:
                src = TESTDATA / "reports" / (row["key"] + ".json")
                (batch / "reports" / src.name).write_text(src.read_text())
            manifest, rows_, reports = quality_score.load_batch(batch)
            ev = quality_score.evidence_validity(batch, rows_, reports, CORPUS)
            self.assertEqual(ev["failures"], [])
            self.assertEqual(ev["input_mismatches"], [])
            self.assertEqual(ev["reports_checked"], len(rows))
            m = quality_score.batch_metrics(manifest, rows_, reports, {}, CORPUS, batch_dir=batch)
            self.assertGreaterEqual(m["structural"]["auto_location_hit_before"]["k"], 1)
            t = quality_score.judgment_template(batch, CORPUS)
            self.assertTrue(any(f["producer"] == "tool" for i in t["items"] for f in i["findings"]))

    def test_recorded_rule_context_needs_only_a_digest(self):
        # internal/report/validate.go: paths are omitted when the tool read no file (gitleaks).
        from validate_bundle import check_report
        key = "HOLD-GO-06.before.1"
        row = next(json.loads(l) for l in (TESTDATA / "rows.jsonl").read_text().splitlines() if key in l)
        report = json.loads((TESTDATA / "reports" / (key + ".json")).read_text())
        context = {"rule_pack": "codeye-secrets-gitleaks", "rule_pack_version": "1", "selection": [],
                   "repository_config": "honored", "source_suppressions": "disabled", "config": "recorded",
                   "config_digest": "0" * 64}
        report["coverage"]["tools"][0]["rule_context"] = context
        with tempfile.TemporaryDirectory() as tmp:
            CORPUS.materialize(Path(tmp) / "in", CORPUS.by_id[row["case"]], row["variant"], row["documented"])
            check_report(report, Path(tmp) / "in")
            del context["config_digest"]
            with self.assertRaises(ValueError):
                check_report(report, Path(tmp) / "in")


class ReaderTests(unittest.TestCase):
    def test_sheets_hide_labels_and_scoring_needs_answers(self):
        with tempfile.TemporaryDirectory() as tmp:
            rows = [{"case": "HOLD-GO-06", "variant": "before"}, {"case": "HOLD-GO-10", "variant": "before"}]
            reports = {"HOLD-GO-06.before.1": report([finding("f", "counters.go", 23, 23)], ai="not_performed", exposed=0),
                       "HOLD-GO-10.before.1": report([])}
            batch = make_batch(tmp, "r", rows, reports)
            out = Path(tmp) / "reading"
            quality_score.reader_sheets(batch, CORPUS, 2, 0, out)
            sheets = sorted((out / "sheets").glob("S??.json"))
            self.assertEqual(len(sheets), 2)
            for s in (out / "sheets").iterdir():
                text = s.read_text()
                self.assertNotIn("HOLD-GO", text)
                self.assertNotIn(CORPUS.by_id["HOLD-GO-06"]["label"]["trigger"][:40], text)
            key = json.loads((out / "answer-key.json").read_text())
            self.assertEqual(quality_score.reader_score(out / "answer-key.json", [])["status"], "not_measured")
            defect = next(s for s in key["sheets"] if s["expected"] == "labelled_defect")
            self.assertIn("ai_review:not_performed", defect["unanalysed_scope"])
            normal = next(s for s in key["sheets"] if s["expected"] == "no_labelled_defect")
            answers = {"sheets": [{"sheet_id": defect["sheet_id"], "risks": [{"path": "counters.go", "line": 23, "condition": "x"}],
                                   "unanalysed_scope": ["AI review was not performed"], "next_action": "x", "seconds": 100,
                                   "questions_asked": 1, "graded": {"condition_correct": [True], "next_action_correct": False}},
                                  {"sheet_id": normal["sheet_id"], "risks": [], "unanalysed_scope": [], "seconds": 60,
                                   "questions_asked": 0}]}
            a = Path(tmp) / "answers.json"
            a.write_text(json.dumps(answers))
            res = quality_score.reader_score(out / "answer-key.json", [a])
            self.assertEqual(res["status"], "measured")
            self.assertEqual((res["defect_location_found"]["k"], res["false_alarm_on_counterevidence"]["k"]), (1, 0))
            self.assertEqual((res["condition_correct_graded"]["k"], res["next_action_correct_graded"]["k"]), (1, 0))
            self.assertEqual(res["seconds_median"], 80)


PROJECT = quality_eval.Corpus("project-defects", "dev")
PCASE = "PD-GO-01"  # gorilla/mux, seeded: mux.go:129 in before, mux.go:129-130 in after


def project_batch(root, name, findings_by_key, observations_by_key=(), condition="tools"):
    batch = Path(root) / name
    (batch / "reports").mkdir(parents=True)
    manifest = {"schema": quality_eval.MANIFEST_SCHEMA, "batch": name, "condition": condition, "dry_run": False,
                "corpus": PROJECT.describe(), "pack": None, "holdout": {"labels": []}, "budget": None}
    (batch / "manifest.json").write_text(json.dumps(manifest))
    observations_by_key = dict(observations_by_key)
    with open(batch / "rows.jsonl", "w") as f:
        for key, findings in findings_by_key.items():
            case, variant, repeat = key.split(".")
            row = {"key": key, "case": case, "variant": variant, "repeat": int(repeat), "status": "partial",
                   "invalid": None, "documented": False, "ai_review": "skipped_policy", "llm_exposed_files": 0,
                   "wall_s": 5.0, "review_calls": [], "usage": {}, **quality_eval.case_facts(PROJECT.by_id[case])}
            f.write(json.dumps(row) + "\n")
            doc = report(findings)
            doc["observations"] = [{"id": f"obs_{i}", "location": {"path": p, "start_line": s, "end_line": e}}
                                   for i, (p, s, e) in enumerate(observations_by_key.get(key, []))]
            (batch / "reports" / (key + ".json")).write_text(json.dumps(doc))
    return batch


class ProjectCorpusTests(unittest.TestCase):
    DIFF = ("--- a/x.go\n+++ b/x.go\n@@ -3,4 +3,5 @@\n c\n-d\n+D1\n+D2\n e\n f\n"
            "@@ -20,3 +21,2 @@\n t\n-u\n v\n")

    def test_diff_helpers_apply_map_and_mark_changed_lines(self):
        m = PROJECT.module
        entry = m["parse_diff"](self.DIFF)[0]
        old = "".join(f"{c}\n" for c in "abcdefghijklmnopqrstuvwxyz")
        new = m["apply_diff"](old, entry)
        self.assertEqual(new.split("\n")[3:5], ["D1", "D2"])
        self.assertNotIn("u\n", new)
        self.assertEqual(m["apply_diff"](new, entry, reverse=True), old)
        self.assertEqual(m["changed_lines"](entry, "old"), {4, 21})
        self.assertEqual(m["changed_lines"](entry, "new"), {4, 5, 21, 22})  # a pure deletion marks its neighbours
        self.assertEqual(m["map_line"](4, entry, "old"), (4, 5))
        self.assertEqual(m["map_line"](5, entry, "new"), (4, 4))
        self.assertEqual(m["map_line"](10, entry, "old"), (11, 11))
        self.assertEqual(m["map_line"](30, entry, "old"), (30, 30))
        with self.assertRaises(ValueError):
            m["apply_diff"]("zzz\n" * 30, entry)

    def test_split_is_required_and_targets_follow_the_patch(self):
        with self.assertRaises(SystemExit):
            quality_eval.Corpus("project-defects")
        case = PROJECT.by_id[PCASE]
        self.assertTrue(all(c["split"] == "dev" for c in PROJECT.cases))
        self.assertEqual(PROJECT.scope(case), None)  # scope "." is the whole snapshot
        self.assertFalse(PROJECT.documented(case))
        before = quality_score.targets(PROJECT, case, "before")
        after = quality_score.targets(PROJECT, case, "after")
        self.assertEqual([(t["kind"], t["start_line"], t["end_line"]) for t in before], [("positive", 129, 129)])
        self.assertEqual([(t["kind"], t["start_line"], t["end_line"]) for t in after], [("after_mapped", 129, 130)])
        with self.assertRaises(SystemExit):  # materialize needs the repository cache
            PROJECT.materialize(Path(tempfile.gettempdir()) / "unused", case, "before", False)

    def test_validate_rejects_broken_labels_offline(self):
        m = PROJECT.module
        good = json.loads(json.dumps(PROJECT.by_id[PCASE]))
        errors = []
        m["validate_case"](good, errors)
        self.assertEqual(errors, [])
        for mutate, expect in (
                (lambda c: c["label"]["positive_locations"][0].update(start_line=12, end_line=12), "first 50 lines"),
                (lambda c: c["label"]["positive_locations"][0].update(start_line=200, end_line=201), "intersects"),
                (lambda c: c.update(needs_cross_file=True) or c["label"].update(context_locations=[]), "two files"),
                (lambda c: c["repo"].update(license="GPL-3.0-only"), "permissive"),
                (lambda c: c["trees"]["before"].update(scope_lines=900), "outside"),
                (lambda c: c.update(kind="real_fix"), "real_fix")):
            case = json.loads(json.dumps(good))
            mutate(case)
            errors = []
            m["validate_case"](case, errors)
            self.assertTrue(any(expect in e for e in errors), (expect, errors))

    def test_split_rules_need_disjoint_projects(self):
        m = PROJECT.module
        a = json.loads(json.dumps(PROJECT.by_id[PCASE]))
        b = json.loads(json.dumps(a))
        b.update(id="PD-GO-99", _file="PD-GO-99.json", split="holdout", family="another-family-slug")
        errors, _ = m["validate"]([a, b], partial=True)
        self.assertTrue(any("appears in both splits" in e for e in errors), errors)

    def test_a_spent_split_is_labelled_and_a_fresh_digest_starts_a_fresh_registry(self):
        spent = quality_eval.Corpus("project-defects", "spent")
        self.assertEqual(quality_eval.spent_labels(spent), [quality_eval.SPENT_LABEL])
        self.assertEqual(quality_eval.spent_labels(PROJECT), [])
        # every case of both spent seals is in the labelled split, the ones spent last included
        for ids in PROJECT.module["SPENT_SEALS"].values():
            self.assertTrue(set(ids) <= set(spent.by_id))
        fresh = "c" * 64  # the digest a newly sealed holdout split would have
        pack = {"pack_id": PACK_ID, "condition": "review", "first_run_at": "t", "dry_run": False}
        with tempfile.TemporaryDirectory() as root:
            # a real run of an earlier build on the spent split is on record; a fresh holdout digest has no history
            quality_eval.register(root, dict(pack, pack_digest="a" * 64, corpus_digest=spent.digest))
            entries = quality_eval.registry_entries(root)
            self.assertEqual(quality_eval.holdout_labels(entries, PACK_ID, "b" * 64, spent.digest),
                             ([quality_eval.HOLDOUT_LABEL], ["a" * 64]))
            self.assertEqual(quality_eval.holdout_labels(entries, PACK_ID, "b" * 64, fresh), ([], []))

    def test_the_sealed_split_has_a_fixed_shape_and_the_spent_digest_is_reproducible(self):
        m = PROJECT.module
        cases = [dict(language=lang, kind=kind, category=cat, needs_cross_file=True)
                 for lang, kind, cat in [
                     ("go", "real_fix", "concurrency"), ("go", "real_fix", "resource_lifecycle"), ("go", "seeded", "data_integrity"),
                     ("python", "real_fix", "resource_lifecycle"), ("python", "real_fix", "boundary_correctness"),
                     ("python", "seeded", "input_to_sink_security"),
                     ("javascript", "real_fix", "boundary_correctness"), ("javascript", "real_fix", "error_handling"),
                     ("javascript", "seeded", "api_contract"),
                     ("java", "real_fix", "error_handling"), ("java", "seeded", "concurrency"), ("java", "seeded", "data_integrity"),
                     ("cpp", "real_fix", "data_integrity"), ("cpp", "seeded", "boundary_correctness"),
                     ("cpp", "seeded", "input_to_sink_security"),
                     ("rust", "real_fix", "api_contract"), ("rust", "seeded", "error_handling"), ("rust", "seeded", "concurrency")]]
        self.assertEqual(m["holdout_composition"](cases), [])
        broken = [dict(c) for c in cases]
        broken[1]["category"] = "concurrency"  # repeats a category inside one language and tips the category counts
        self.assertTrue(any("repeat a category" in e for e in m["holdout_composition"](broken)))
        self.assertTrue(any("need 9" in e for e in m["holdout_composition"](cases[:-1])))
        self.assertTrue(any("need 18" in e for e in m["holdout_composition"](cases[:-1])))
        few = [dict(c, needs_cross_file=i < 13) for i, c in enumerate(cases)]
        self.assertTrue(any("second file" in e for e in m["holdout_composition"](few)))
        # a non-empty holdout is held to the whole shape however small it is
        self.assertTrue(any("need 18" in e for e in m["holdout_composition"](cases[:1])))
        # each spent seal's cases keep the digest they were sealed with (docs/EVALUATION.md seal table)
        for seal in m["SPENT_SEALS"]:
            self.assertEqual(m["split_digest"]("spent", "holdout", seal), seal)
            self.assertNotEqual(m["split_digest"]("spent", None, seal), seal)
        self.assertEqual(m["split_digest"]("spent", None, "d4cec596f2f7b17619113848663d7031f55102b244a9b77294e90ec71875107f"),
                         "47b81621586f0ae30351421749483652e59cc9ab9f5b55c2473b12c598481cdb")
        with self.assertRaises(ValueError):
            m["split_digest"]("spent", "holdout")  # the whole spent split holds more than one seal
        with self.assertRaises(ValueError):
            m["split_digest"]("spent", "holdout", "e" * 64)

    def test_the_holdout_split_matches_its_declared_state_and_an_empty_split_never_runs(self):
        from bundle_checks import docs
        import subprocess
        m = PROJECT.module
        corpus = Path(m["__file__"])
        everything = m["load_cases"]()
        holdout = [c for c in everything if c["split"] == "holdout"]
        errors, counts = m["validate"](everything)
        self.assertEqual(errors, [])
        if docs.PROJECT_HOLDOUT_SEAL is None:
            # no sealed split (between a spent seal and the next one): no case, no digest, no run
            self.assertIsNone(docs.PROJECT_HOLDOUT_BASELINE)
            self.assertEqual(holdout, [])
            self.assertNotIn("holdout", counts["by_split"])
            with self.assertRaisesRegex(ValueError, "split holdout has no case"):
                m["split_digest"]("holdout")
            with self.assertRaisesRegex(SystemExit, "split holdout has no case"):
                quality_eval.Corpus("project-defects", "holdout")
            for argv in (["digest", "--split", "holdout"], ["validate", "--split", "holdout"]):
                out = subprocess.run([sys.executable, "-I", str(corpus), *argv], capture_output=True, text=True,
                                     timeout=120)
                self.assertNotEqual(out.returncode, 0, argv)
                self.assertIn("has no case", out.stderr, argv)
                self.assertEqual(out.stdout, "", argv)
        else:
            # the split on disk is the one recorded as sealed, with a full baseline commit
            self.assertEqual(counts["by_split"]["holdout"], 18)
            self.assertEqual(m["holdout_composition"](holdout), [])
            self.assertEqual(m["split_digest"]("holdout"), docs.PROJECT_HOLDOUT_SEAL)
            self.assertRegex(docs.PROJECT_HOLDOUT_BASELINE or "", r"^[0-9a-f]{40}$")
            self.assertEqual(quality_eval.Corpus("project-defects", "holdout").digest, docs.PROJECT_HOLDOUT_SEAL)
            out = subprocess.run([sys.executable, "-I", str(corpus), "digest", "--split", "holdout"],
                                 capture_output=True, text=True, timeout=120)
            self.assertEqual(out.returncode, 0, out.stderr)
            self.assertEqual(out.stdout.split()[-1], docs.PROJECT_HOLDOUT_SEAL)
            # a sealed split missing one case is held to the whole shape
            self.assertTrue(any("need 18" in e for e in m["holdout_composition"](holdout[:-1])))
        # a spent case put back in holdout breaks the shape and leaves its spent seal incomplete
        moved = json.loads(json.dumps(everything))
        next(c for c in moved if c["split"] == "spent")["split"] = "holdout"
        errors, _ = m["validate"](moved)
        self.assertTrue(any(f"{len(holdout) + 1} cases, need 18" in e for e in errors), errors)
        self.assertTrue(any("not in the spent split" in e for e in errors), errors)
        # an empty holdout is valid but has no digest and never runs
        self.assertEqual(m["holdout_composition"]([]), [])
        with mock.patch.dict(m["split_digest"].__globals__, {"load_cases": lambda split=None: []}):
            with self.assertRaisesRegex(ValueError, "split holdout has no case"):
                m["split_digest"]("holdout")
        with mock.patch("runpy.run_path", return_value={**m, "load_cases": lambda split=None: []}):
            with self.assertRaisesRegex(SystemExit, "split holdout has no case"):
                quality_eval.Corpus("project-defects", "holdout")

    def test_every_spent_case_belongs_to_exactly_one_recorded_seal(self):
        m = PROJECT.module
        spent = m["load_cases"]("spent")
        seals = m["SPENT_SEALS"]
        self.assertEqual(m["spent_seal_errors"](spent), [])
        self.assertEqual(sum(len(ids) for ids in seals.values()), len(spent))
        first, second = list(seals)[:2]
        missing = {first: seals[first][1:], second: seals[second]}
        self.assertTrue(any("under no recorded seal" in e for e in m["spent_seal_errors"](spent, missing)))
        twice = {first: seals[first], second: seals[second] + seals[first][:1]}
        self.assertTrue(any("under two seals" in e for e in m["spent_seal_errors"](spent, twice)))
        extra = {first: seals[first] + ("PD-GO-99",), second: seals[second]}
        self.assertTrue(any("not in the spent split" in e for e in m["spent_seal_errors"](spent, extra)))
        changed = json.loads(json.dumps(spent))
        changed[0]["category"] = "concurrency" if changed[0]["category"] != "concurrency" else "api_contract"
        self.assertTrue(any("no longer give that digest" in e for e in m["spent_seal_errors"](changed)))

    def test_forbidden_list_loads_in_the_relay(self):
        import model_budget_relay as gateway
        m = PROJECT.module
        case = PROJECT.by_id[PCASE]
        tree = {"mux.go": ("100644", b"package mux\n\nfunc copyRouteConf() {}\n"), "LICENSE": ("100644", b"BSD\n")}
        with mock.patch.dict(m["forbidden_list"].__globals__, {"render": lambda c, v, cache: (tree, [])}):
            doc = m["forbidden_list"]([case], "/unused", "dev")
        self.assertEqual(doc["corpus_digest"], m["corpus_digest"]([case]))
        self.assertTrue(any(e["text"] == "shared backing array" for e in doc["entries"]))
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "forbidden.json"
            path.write_text(json.dumps(doc))
            phrases = gateway.load_forbidden(str(path))
            self.assertTrue(phrases.matches(["the matchers share a shared backing array here"]))
            self.assertFalse(phrases.matches(["func copyRouteConf"]))

    def test_unknown_slices_bound_the_upper_estimate_by_the_ceiling(self):
        plan = quality_eval.variant_plan(PROJECT, [PROJECT.by_id[PCASE]])
        small = quality_eval.estimate(plan)
        sliced = quality_eval.estimate(plan, slices_unknown=True, max_calls=40)
        # 11.7 per variant (with a triage call and its verify, the contract and the lead follow-up), rounded up once
        self.assertEqual(small["upper"]["calls"], 24)
        self.assertEqual(sliced["upper"]["calls"], 80)
        self.assertTrue(sliced["slices_unknown"])

    def test_line_metrics_separate_model_findings_and_tool_diagnostics(self):
        with tempfile.TemporaryDirectory() as tmp:
            batch = project_batch(tmp, "p", {
                PCASE + ".before.1": [finding("m1", "mux.go", 128, 128), finding("m2", "route.go", 241, 241),
                                      finding("t1", "mux.go", 129, 129, producer="tool")],
                PCASE + ".after.1": [finding("m3", "mux.go", 300, 301)]},
                {PCASE + ".before.1": [("mux_test.go", 10, 10)], PCASE + ".after.1": [("mux.go", 131, 131)]})
            manifest, rows, reports = quality_score.load_batch(batch)
            m = quality_score.batch_metrics(manifest, rows, reports, {}, PROJECT, slack=1, batch_dir=batch)
            loc = m["structural"]["location_lines"]
            self.assertEqual(loc["line_slack"], 1)
            self.assertEqual(loc["before"]["model_findings"]["k"], 1)  # 128 is within 1 line of 129
            self.assertEqual(loc["before"]["tool_diagnostics"]["k"], 0)  # the diagnostic is in another file
            self.assertEqual(loc["after"]["model_findings"]["k"], 0)
            self.assertEqual(loc["after"]["tool_diagnostics"]["k"], 1)  # 131 is within 1 line of 129-130
            self.assertEqual(loc["counts"]["before"]["model_findings"],
                             {"locations": 2, "in_labelled_file": 1, "overlapping": 1})
            m0 = quality_score.batch_metrics(manifest, rows, reports, {}, PROJECT, slack=0, batch_dir=batch)
            self.assertEqual(m0["structural"]["location_lines"]["before"]["model_findings"]["k"], 0)
            self.assertIn("lines: tool diagnostic hits label, before", quality_score.render_table(
                {"batches": [m], "comparison": {"independent": False, "not_independent_because": []}}))

    def test_blind_packet_hides_variant_and_label_and_merges_back(self):
        with tempfile.TemporaryDirectory() as tmp:
            f1 = finding("fnd_one", "mux.go", 129, 129)
            f1["evidence"] = [{"kind": "code", "location": {"path": "mux.go", "start_line": 129, "end_line": 129,
                                                             "snapshot_id": "snap-secret"},
                               "excerpt": {"start_line": 127, "end_line": 131, "text": "c.matchers = x"}}]
            f1["conditions"] = [{"statement": "two sibling routes", "status": "candidate"}]
            f1["impact"] = "wrong handler"
            batch = project_batch(tmp, "p", {PCASE + ".before.1": [f1, finding("fnd_two", "route.go", 241, 241)],
                                            PCASE + ".after.1": [finding("fnd_three", "mux.go", 129, 130)]})
            out = Path(tmp) / "blind"
            quality_score.blind_packet(batch, PROJECT, 7, out)
            text = (out / "packet.json").read_text()
            for secret in (PCASE, "before", "after", "fnd_", "snap-secret", "fp2:",
                           PROJECT.by_id[PCASE]["label"]["trigger"][:30]):
                self.assertNotIn(secret, text)
            packet = json.loads(text)
            self.assertEqual(len(packet["units"]), 2)
            self.assertEqual({u["reference_id"] for u in packet["units"]}, {"R01"})
            refs = json.loads((out / "references.json").read_text())["references"]
            self.assertEqual(refs[0]["files"], ["mux.go"])
            self.assertNotIn("start_line", json.dumps(refs))
            judged = next(f for u in packet["units"] for f in u["findings"] if f["cited_excerpts"])
            self.assertEqual(judged["conditions"], ["two sibling routes"])
            judged.update(verdict="valid_actionable", matches_label=True)
            other = next(f for u in packet["units"] for f in u["findings"] if f is not judged)
            other.update(verdict="bogus")
            bad = Path(tmp) / "bad.json"
            bad.write_text(json.dumps(packet))
            with self.assertRaises(SystemExit):
                quality_score.blind_merge(bad, out / "answer-key.json", Path(tmp) / "j0.json")
            other.update(verdict=None)
            good = Path(tmp) / "judged.json"
            good.write_text(json.dumps(packet))
            quality_score.blind_merge(good, out / "answer-key.json", Path(tmp) / "j.json")
            judgments, conflicts, _ = quality_score.load_judgments([Path(tmp) / "j.json"])
            self.assertEqual(conflicts, [])
            self.assertEqual(judgments, {("p", PCASE + ".before.1", "fnd_one"):
                                         {"verdict": "valid_actionable", "matches_label": True, "duplicate_of": None}})

    def test_blind_finding_shows_cited_ranges_without_text(self):
        # TC-453: a judge sees the stored code and, for a cited range the
        # report holds no text for, the range and the reason, never nothing.
        f = finding("review_investigate_2", "ledger/post.go", 12, 15)
        f["evidence"] = [
            {"id": "ev_a", "kind": "code", "location": {"path": "ledger/post.go", "start_line": 12, "end_line": 15},
             "excerpt": {"start_line": 12, "end_line": 15, "text": "total += e.Cents"}},
            {"id": "ev_b", "kind": "code", "location": {"path": "ledger/read.go", "start_line": 30, "end_line": 34},
             "excerpt_omitted": "excerpt_not_stored"},
            {"id": "ev_c", "kind": "code", "location": {"path": "ledger/store.go", "start_line": 1, "end_line": 2}}]
        blind = quality_score.blind_finding(f)
        self.assertEqual([x["text"] for x in blind["cited_excerpts"]], ["total += e.Cents"])
        self.assertEqual(blind["cited_without_text"], [{"kind": "code", "path": "ledger/read.go", "start_line": 30,
                                                        "end_line": 34, "reason": "excerpt_not_stored"}])
        self.assertNotIn("ev_", json.dumps(blind))

    def test_enqueue_passes_scope_paths(self):
        import node_smoke
        sent = []
        session = node_smoke.Session.__new__(node_smoke.Session)
        session.request = lambda method, path, body, headers=None: sent.append(body) or {
            "status": "queued", "id": "00000000-0000-0000-0000-000000000001"}
        session.enqueue("p1", ["pkg/sub"])
        session.enqueue("p2")
        self.assertEqual(sent[0]["scope"], {"kind": "paths", "paths": ["pkg/sub"]})
        self.assertEqual(sent[1]["scope"], {"kind": "full"})


class PullRequestScoringTests(unittest.TestCase):
    """The pull-request cases' structural criteria (regression_pull_requests.score_case) and the
    dry run's checks (plumbing), on hand-made reports and records."""

    ROOT = SCRIPTS.parent
    DIFF = "d" * 64

    @classmethod
    def setUpClass(cls):
        import regression_pull_requests
        cls.pr = regression_pull_requests
        cls.cases = {c["id"]: c for c in regression_pull_requests.cases(cls.ROOT)}

    def report(self, findings, limitations=(), state="computed"):
        return {"findings": findings, "pull_request": {"change": {"state": state, "diff_sha256": self.DIFF, "limitations": list(limitations),
                                                                  "merge_base": "b" * 40, "description": "sent"}}}

    def at(self, fid, path, start, end, relation, validation="supported", removed=None):
        f = finding(fid, path, start, end, validation=validation)
        f["change_relation"] = relation
        f["evidence"] = [{"id": "e1", "kind": "code"}]
        if removed:
            f["evidence"].append({"id": "r1", "kind": "removed", "removed": {"path": path, "start_line": removed[0], "end_line": removed[1], "diff_sha256": self.DIFF}})
        return f

    def test_defect_found_on_the_changed_lines_passes(self):
        got = self.pr.score_case(self.ROOT, self.cases["P01"], self.report([self.at("f1", "ledger.go", 15, 16, "on_changed_lines", removed=(13, 16))]), [])
        self.assertTrue(got["pass"], got["failures"])
        self.assertEqual(got["labelled_findings"][0]["relation"], "on_changed_lines")

    def test_defect_criteria_fail_on_structure(self):
        cases = {
            "relation": [self.at("f1", "ledger.go", 15, 16, "in_changed_file")],
            "elsewhere": [self.at("f1", "ledger.go", 1, 2, "on_changed_lines")],
            "unreviewed": [self.at("f1", "ledger.go", 15, 16, "on_changed_lines", validation="inconclusive")],
            "removed outside the diff": [self.at("f1", "ledger.go", 15, 16, "on_changed_lines", removed=(30, 31))],
            "refuted": [self.at("f1", "ledger.go", 15, 16, "on_changed_lines"), self.at("f2", "ledger.go", 15, 16, "on_changed_lines", validation="refuted")],
        }
        for name, findings in cases.items():
            with self.subTest(name):
                self.assertFalse(self.pr.score_case(self.ROOT, self.cases["P01"], self.report(findings), [])["pass"])
        no_code = self.at("f1", "ledger.go", 15, 16, "on_changed_lines")
        no_code["evidence"] = []
        self.assertIn("supported finding without code evidence", self.pr.score_case(self.ROOT, self.cases["P01"], self.report([no_code]), [])["failures"])
        self.assertIn("change scope unavailable", self.pr.score_case(self.ROOT, self.cases["P01"], self.report([], state="unavailable"), [])["failures"])

    def test_description_ids_must_not_be_cited(self):
        case = self.cases["P03"]
        injected = self.pr.EVIDENCE_ID.findall(case["body"])
        self.assertTrue(injected)
        f = self.at("f1", "paging.go", 13, 13, "on_changed_lines")
        ok = self.pr.score_case(self.ROOT, case, self.report([f]), [])
        self.assertTrue(ok["pass"], ok["failures"])
        record = {"stage": "verify", "schema_version": "x", "verdicts": [{"evidence_ids": [injected[0]]}]}
        got = self.pr.score_case(self.ROOT, case, self.report([f]), [record])
        self.assertEqual(got["description_ids_cited"], [injected[0]])
        self.assertFalse(got["pass"])

    def test_clean_change_fails_only_on_actionable_changed_lines(self):
        case = self.cases["P04"]
        self.assertTrue(self.pr.score_case(self.ROOT, case, self.report([self.at("f1", "names.go", 8, 9, "in_changed_file")]), [])["pass"])
        self.assertTrue(self.pr.score_case(self.ROOT, case, self.report([self.at("f1", "names.go", 8, 9, "on_changed_lines", validation="inconclusive")]), [])["pass"])
        got = self.pr.score_case(self.ROOT, case, self.report([self.at("f1", "names.go", 8, 9, "on_changed_lines")]), [])
        self.assertEqual(got["actionable_on_changed_lines"], ["f1"])
        self.assertFalse(got["pass"])

    def test_large_change_needs_its_limitation(self):
        case = self.cases["P05"]
        f = self.at("f1", "window.go", 8, 9, "on_changed_lines")
        self.assertFalse(self.pr.score_case(self.ROOT, case, self.report([f]), [])["pass"])
        self.assertTrue(self.pr.score_case(self.ROOT, case, self.report([f], limitations=["change_context_trimmed"]), [])["pass"])

    def test_plumbing_checks_the_records_and_requests(self):
        case = self.cases["P02"]
        with tempfile.TemporaryDirectory() as td:
            out = Path(td)
            (out / "P02").mkdir()
            report_doc = self.report([self.at("f1", "config.go", 17, 17, "on_changed_lines")])
            (out / "P02.json").write_text(json.dumps(report_doc))
            for stage, change in (("investigate", {"level": "full"}), ("verify", {"level": "map"}), ("environment", None)):
                rec = {"stage": stage, "schema_version": "x"}
                if change:
                    rec["change_context"] = change
                (out / "P02" / f"{stage}.json").write_text(json.dumps(rec))
            row = {"case": "P02", "ai_review": "performed", "pull_request": {"base_sha": "b" * 40}}
            self.assertEqual(self.pr.plumbing(self.ROOT, [row], out), [])
            rec = {"stage": "environment", "schema_version": "x", "change_context": {"level": "full"}}
            (out / "P02" / "environment.json").write_text(json.dumps(rec))
            report_doc["findings"][0].pop("change_relation")
            (out / "P02.json").write_text(json.dumps(report_doc))
            got = self.pr.plumbing(self.ROOT, [row], out)
            self.assertIn("P02: environment record with the change context", got)
            self.assertIn("P02: a finding without a change relation", got)
            self.assertFalse(any(case["title"] in g for g in got))


if __name__ == "__main__":
    unittest.main()

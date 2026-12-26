"""Unit tests of scripts/ci_coverage.py: a split of the Linux CI jobs that drops
or repeats a test, smoke or check is reported."""

from __future__ import annotations

import copy
from pathlib import Path
import sys
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))

import yaml  # noqa: E402

import browser_smoke  # noqa: E402
import ci_coverage  # noqa: E402
import test_postgres  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
SCRIPTS = sorted(p.name for p in (ROOT / "scripts").iterdir() if p.is_file())
CLEANUP = sorted(p.name for p in (ROOT / "fixtures/cleanup").iterdir() if p.is_file())


def workflow():
    return yaml.safe_load(ci_coverage.WORKFLOW.read_text())


def step_with(job, text):
    return next(step for step in job["steps"] if text in str(step.get("run", "")))


class WorkflowCoverageTests(unittest.TestCase):
    def problems(self, flow, scripts=SCRIPTS, cleanup=CLEANUP):
        return ci_coverage.problems_of(flow, scripts, cleanup)

    def assertProblem(self, flow, fragment, **kwargs):
        problems = self.problems(flow, **kwargs)
        self.assertTrue(any(fragment in p for p in problems), f"{fragment!r} not in {problems}")

    def test_repository_workflow_covers_everything_once(self):
        self.assertEqual(self.problems(workflow()), [])

    def test_dropped_go_shard(self):
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["matrix"]["shard"].remove("report-2")
        self.assertProblem(flow, "Go shard report-2 is run by no Linux job")

    def test_repeated_go_shard(self):
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["matrix"]["shard"].append("report-1")
        self.assertProblem(flow, "Go shard report-1 is run more than once")

    def test_whole_go_suite_beside_shards_is_a_repeat(self):
        flow = workflow()
        step = step_with(flow["jobs"]["linux-scheduler"], "test_postgres.py")
        step["run"] = "python scripts/test_postgres.py --scheduler"
        self.assertProblem(flow, "Go shard packages is run more than once")

    def test_unknown_shard_or_option_fails(self):
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["matrix"]["shard"].append("report-9")
        self.assertProblem(flow, "invalid choice")
        flow = workflow()
        step_with(flow["jobs"]["linux-scheduler"], "test_postgres.py")["run"] += " --schedular"
        self.assertProblem(flow, "unrecognized arguments")

    def test_dropped_smoke(self):
        flow = workflow()
        step = step_with(flow["jobs"]["linux-browser-smokes"], "test_postgres.py")
        step["run"] = step["run"].replace(" --web-service", "")
        self.assertProblem(flow, "smoke -- web-service is run by no Linux job")

    def test_new_smoke_must_be_selected_or_explained(self):
        smokes = dict(test_postgres.SMOKES, lint=("instance_smoke", "a new smoke"))
        with mock.patch.object(test_postgres, "SMOKES", smokes):
            self.assertProblem(workflow(), "smoke -- lint is run by no Linux job")

    def test_smoke_listed_as_not_run_must_not_run(self):
        flow = workflow()
        step_with(flow["jobs"]["linux-scheduler"], "test_postgres.py")["run"] += " --ops-drill"
        self.assertProblem(flow, "smoke -- ops-drill is listed as not run on CI")

    def test_nodes_without_web_loses_browser_checks(self):
        flow = workflow()
        step = step_with(flow["jobs"]["linux-browser-smokes"], "test_postgres.py")
        step["run"] = step["run"].replace(" --web ", " ")
        self.assertProblem(flow, "--nodes without --web")

    def test_browser_smokes_need_web_build_and_browser(self):
        flow = workflow()
        job = flow["jobs"]["linux-browser-smokes"]
        job["steps"] = [s for s in job["steps"] if "playwright install" not in str(s.get("run", ""))]
        self.assertProblem(flow, "before any 'playwright install' step")
        flow = workflow()
        job = flow["jobs"]["linux-browser-smokes"]
        job["steps"] = [s for s in job["steps"] if "run build" not in str(s.get("run", ""))]
        self.assertProblem(flow, "before any 'npm --prefix web run build' step")

    def test_dropped_or_new_unittest_file(self):
        flow = workflow()
        step = step_with(flow["jobs"]["linux-contracts"], "test_doc_ids.py")
        step["run"] = step["run"].replace("python -m unittest discover -s scripts -p test_doc_ids.py -v\n", "")
        self.assertProblem(flow, "unittest scripts/test_doc_ids.py is run by no Linux job")
        self.assertProblem(workflow(), "unittest scripts/test_new_contract.py is run by no Linux job",
                           scripts=SCRIPTS + ["test_new_contract.py"])
        # The cleanup fixture step discovers test_*.py, so a new file there is picked up.
        self.assertEqual(self.problems(workflow(), cleanup=CLEANUP + ["test_more.py"]), [])
        flow = workflow()
        step = step_with(flow["jobs"]["linux-contracts"], "fixtures/cleanup")
        step["run"] = step["run"].replace("-p 'test_*.py'", "-p test_cleanup.py")
        self.assertProblem(flow, "unittest fixtures/cleanup/test_more.py is run by no Linux job",
                           cleanup=CLEANUP + ["test_more.py"])

    def test_new_smoke_script_must_be_wired_or_explained(self):
        self.assertProblem(workflow(), "scripts/cache_smoke.py is neither", scripts=SCRIPTS + ["cache_smoke.py"])

    def test_dropped_or_repeated_command(self):
        flow = workflow()
        job = flow["jobs"]["linux-contracts"]
        job["steps"] = [s for s in job["steps"] if "go build -o bin/codeye" not in str(s.get("run", ""))]
        self.assertProblem(flow, "command go build -o bin/codeye ./cmd/codeye is run by no Linux job")
        flow = workflow()
        flow["jobs"]["linux-scheduler"]["steps"].append({"run": "go vet ./..."})
        self.assertProblem(flow, "command go vet ./... is run more than once")

    def test_failures_cannot_be_hidden(self):
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["fail-fast"] = True
        self.assertProblem(flow, "fail-fast: false")
        flow = workflow()
        flow["jobs"]["linux-scheduler"]["continue-on-error"] = True
        self.assertProblem(flow, "continue-on-error")
        flow = workflow()
        step_with(flow["jobs"]["linux-contracts"], "validate_bundle")["continue-on-error"] = True
        self.assertProblem(flow, "has continue-on-error")

    def test_work_that_may_not_run_or_fail_is_not_counted(self):
        flow = workflow()
        step = step_with(flow["jobs"]["linux-contracts"], "test_doc_ids.py")
        step["run"] = step["run"].replace("test_doc_ids.py -v", "test_doc_ids.py -v || true")
        self.assertProblem(flow, "is not a plain")
        self.assertProblem(flow, "unittest scripts/test_doc_ids.py is run by no Linux job")
        flow = workflow()
        step = step_with(flow["jobs"]["linux-contracts"], "go vet")
        step["run"] = step["run"].replace("go vet ./...", "go vet ./... || true")
        self.assertProblem(flow, "command go vet ./... is run by no Linux job")
        flow = workflow()
        step = step_with(flow["jobs"]["linux-scheduler"], "test_postgres.py")
        step["run"] += " || true"
        self.assertProblem(flow, "unrecognized arguments")
        flow = workflow()
        step_with(flow["jobs"]["linux-scheduler"], "test_postgres.py")["if"] = "github.event_name == 'push'"
        self.assertProblem(flow, "runs counted work under a condition")
        flow = workflow()
        flow["jobs"]["linux-browser-smokes"]["if"] = "false"
        self.assertProblem(flow, "a job condition can leave its tests unrun")

    def test_unsupported_matrix_forms(self):
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["matrix"]["exclude"] = [{"shard": "report-1"}]
        self.assertProblem(flow, "matrix exclude is not supported")
        flow = workflow()
        flow["jobs"]["linux-go"]["strategy"]["matrix"] = {"part": ["a"]}
        self.assertProblem(flow, "unresolved matrix value")

    def test_windows_job_does_not_count(self):
        flow = workflow()
        flow["jobs"]["extra"] = copy.deepcopy(flow["jobs"]["linux-scheduler"])
        flow["jobs"]["extra"]["runs-on"] = "windows-2025"
        self.assertEqual(self.problems(flow), [])


class BrowserShardTests(unittest.TestCase):
    def test_every_stubbed_shard_runs_once_and_earlier_failures_count(self):
        with mock.patch.object(browser_smoke.subprocess, "run") as run:
            run.side_effect = [mock.Mock(returncode=code) for code in [1, 0, 0, 2, 0]]
            with self.assertRaises(RuntimeError) as raised:
                browser_smoke.stubbed_screens(ROOT, {})
        self.assertIn("screens.spec.ts 1/3 (exit 1)", str(raised.exception))
        self.assertIn("staged.spec.ts 1/2 (exit 2)", str(raised.exception))
        groups = []
        for call in run.call_args_list:
            cmd = call.args[0]
            self.assertIn("--fully-parallel", cmd)  # shard individual tests within one file
            self.assertIn("--workers=2", cmd)
            groups.append((cmd[cmd.index("--") + 1], next(arg for arg in cmd if arg.startswith("--shard="))))
        self.assertCountEqual(groups, [(name, f"--shard={i}/{n}")
                                       for name, n in [("screens.spec.ts", 3), ("staged.spec.ts", 2)]
                                       for i in range(1, n + 1)])


class GoShardTests(unittest.TestCase):
    def test_partition_is_disjoint_complete_and_balanced(self):
        names = [f"Test{i:03d}" for i in range(17)]
        parts = test_postgres.partition(names, 3)
        self.assertEqual(sorted(n for part in parts for n in part), names)
        self.assertEqual(sorted(len(p) for p in parts), [5, 6, 6])
        # Slow tests spread over the parts; a weight for a test that no longer exists changes nothing.
        weights = {"Test000": 100, "Test001": 90, "Test002": 80, "TestGone": 500}
        parts = test_postgres.partition(names, 3, weights)
        self.assertEqual(sorted(n for part in parts for n in part), names)
        self.assertEqual(sorted(sum(n in part for n in ("Test000", "Test001", "Test002")) for part in parts), [1, 1, 1])
        self.assertEqual(parts, test_postgres.partition(list(reversed(names)), 3, weights))

    def test_shard_names_follow_split_packages(self):
        names = test_postgres.go_shard_names()
        self.assertEqual(names[0], test_postgres.REST_SHARD)
        self.assertEqual(len(names), 1 + sum(parts for _, parts in test_postgres.SPLIT_PACKAGES.values()))
        self.assertEqual(len(names), len(set(names)))

    def test_plan_puts_new_package_in_rest_and_rejects_missing_split(self):
        listed = ["example/new"] + list(test_postgres.SPLIT_PACKAGES)
        tests = {p: [f"Test{p[-1]}{i}" for i in range(5)] for p in test_postgres.SPLIT_PACKAGES}
        with mock.patch.object(test_postgres, "go_packages", return_value=listed), \
                mock.patch.object(test_postgres, "go_tests", side_effect=lambda p, env: tests[p]):
            plan = test_postgres.go_shard_plan({})
            self.assertEqual(plan[test_postgres.REST_SHARD], (["example/new"], None))
            problems, _ = ci_coverage.go_problems({})
            self.assertEqual(problems, [])
        with mock.patch.object(test_postgres, "go_packages", return_value=["example/new"]):
            with self.assertRaises(SystemExit):
                test_postgres.go_shard_plan({})

    def test_one_shard_plan_matches_the_whole_plan(self):
        listed = ["example/a", "example/b"] + list(test_postgres.SPLIT_PACKAGES)
        tests = {p: [f"Test{p[-3:]}{i}" for i in range(9)] + ["TestStoredRevisionsOpenUnderChangedRules"]
                 for p in test_postgres.SPLIT_PACKAGES}
        with mock.patch.object(test_postgres, "go_packages", return_value=listed), \
                mock.patch.object(test_postgres, "go_tests", side_effect=lambda p, env: tests[p]):
            whole = test_postgres.go_shard_plan({})
            for shard in test_postgres.go_shard_names():
                self.assertEqual(test_postgres.go_shard_plan({}, only=shard), {shard: whole[shard]})

    def test_part_without_tests_fails(self):
        package = next(iter(test_postgres.SPLIT_PACKAGES))
        with mock.patch.object(test_postgres, "go_packages", return_value=list(test_postgres.SPLIT_PACKAGES)), \
                mock.patch.object(test_postgres, "go_tests", return_value=["TestOnly"]):
            with self.assertRaisesRegex(SystemExit, "no tests"):
                test_postgres.go_shard_plan({})
        self.assertTrue(package)

    def test_shard_command_selects_exact_names(self):
        package = "github.com/jihoon22-lee/CODEYE/internal/report"
        with mock.patch.object(test_postgres, "go_packages", return_value=list(test_postgres.SPLIT_PACKAGES)), \
                mock.patch.object(test_postgres, "go_tests", return_value=["TestA", "TestB", "TestC", "ExampleD"]):
            command = test_postgres.go_shard_command("report-1", {})
        self.assertEqual(command[-3:], ["-run", "^(ExampleD|TestB)$", package])

    def test_go_list_parsing_keeps_tests_fuzz_and_examples(self):
        out = "TestA\nFuzzB\nExampleC\nBenchmarkD\nok  \texample\t0.01s\n"
        with mock.patch.object(test_postgres.subprocess, "run",
                               return_value=mock.Mock(stdout=out)):
            self.assertEqual(test_postgres.go_tests("example", {}), ["ExampleC", "FuzzB", "TestA"])


if __name__ == "__main__":
    unittest.main()

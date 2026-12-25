"""임시 Native 설치의 실패 정리와 장시간 시험의 판정 기준."""
from contextlib import ExitStack
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

import instance_model_smoke
from private_install import private_install, stop_child
from soak_native import compare, run_once


class TestCleanup(unittest.TestCase):
    @unittest.skipUnless(sys.platform == "linux" and hasattr(os, "pidfd_open"), "Linux pidfd")
    def test_only_private_program_stops_on_timeout(self):
        with tempfile.TemporaryDirectory() as tmp, ExitStack() as cleanup:
            binary = Path(tmp) / "sleep"
            other = Path(tmp) / "other/sleep"
            other.parent.mkdir()
            shutil.copy2(shutil.which("sleep"), binary)
            os.link(binary, other)
            control = subprocess.Popen([other, "60"])
            cleanup.callback(stop_child, control)
            with self.assertRaises(subprocess.TimeoutExpired):
                with private_install(binary):
                    worker = subprocess.Popen([binary, "60"])
                    cleanup.callback(stop_child, worker)
                    raise subprocess.TimeoutExpired("stop", 1)
            self.assertIsNotNone(worker.poll())
            self.assertIsNone(control.poll())

    @unittest.skipUnless(sys.platform == "linux" and hasattr(os, "pidfd_open"), "Linux pidfd")
    def test_unexpected_leftover_is_a_failure(self):
        with tempfile.TemporaryDirectory() as tmp, ExitStack() as cleanup:
            binary = Path(tmp) / "sleep"
            shutil.copy2(shutil.which("sleep"), binary)
            with self.assertRaisesRegex(RuntimeError, "강제로 정리"):
                with private_install(binary):
                    worker = subprocess.Popen([binary, "60"])
                    cleanup.callback(stop_child, worker)
            self.assertIsNotNone(worker.poll())

    def test_upstream_start_failure_reaps_process(self):
        child = Mock()
        child.wait.side_effect = [subprocess.TimeoutExpired("fake", 1), 0]
        with patch.object(instance_model_smoke.subprocess, "Popen", return_value=child), \
                patch.object(instance_model_smoke, "wait_for", side_effect=RuntimeError("start timeout")):
            with self.assertRaisesRegex(RuntimeError, "start timeout"), ExitStack() as stack:
                instance_model_smoke.fake_upstream(stack, Path("."), Path("."), "fake", "normal")
        child.terminate.assert_called_once()
        child.kill.assert_called_once()
        self.assertEqual(child.wait.call_count, 2)


class TestNativeSoak(unittest.TestCase):
    def test_partial_cannot_hide_failed_checks(self):
        session = Mock()
        session.finished.return_value = {"id": "run", "status": "partial", "report": {"revision": 1}}
        report = {"tasks": [{"key": key, "status": "succeeded"}
                            for key in ("cargo-check", "cargo-doc", "clippy", "test.rust")],
                  "coverage": {"test_status": "passed"},
                  "executions": [{"name": "test.run", "test_cases": {"counts": {"failed": 0, "passed": 1, "skipped": 0}}}]}
        session.request.return_value = report
        self.assertEqual(run_once(session, "project"), ("partial", []))
        report["tasks"][0]["status"] = "failed"
        report["executions"] = []
        self.assertEqual(run_once(session, "project"), ("partial", ["cargo-check", "test_cases"]))
        session.finished.return_value["report"] = None
        with self.assertRaises(RuntimeError):
            run_once(session, "project")

    def test_compare_uses_idle_medians_and_disjoint_hours(self):
        data = [(1400, 10), (3600, 50), (4000, 52), (6400, 800), (7200, 70),
                (8500, 52), (9800, 54), (10800, 56)]
        rows = [{"seconds": sec, "rss_kib": {"agent": 12, "worker": x, "controller": 36}} for sec, x in data]
        self.assertIsNone(compare(rows[:-1]))
        result = compare(rows)
        self.assertEqual(result["samples"], [3, 3])
        self.assertEqual((result["first_kib"], result["last_kib"]), (100, 102))
        self.assertAlmostEqual(result["growth_percent"], 2.0)

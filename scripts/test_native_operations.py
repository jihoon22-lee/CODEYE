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
from urllib.error import HTTPError

import instance_model_smoke
from private_install import private_install, stop_child
from soak_native import SoakSession, check_db, compare, measure, run_once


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
    def test_database_probe_repeats_only_connections_and_timeouts(self):
        probe = {"PGCONNECT_TIMEOUT": "1"}
        interrupted = subprocess.CalledProcessError(2, ["psql"])
        with patch("soak_native.subprocess.check_output", side_effect=[
                interrupted, subprocess.TimeoutExpired("psql", 15), "8|1|0|1\n"]) as query, \
                patch("soak_native.time.sleep"), patch("soak_native.emit") as record:
            self.assertEqual(check_db(probe, 8), dict(attempts=8, retries=1, unconfirmed=0, reservations=1, probe_retries=2))
            self.assertEqual(record.call_count, 2)
            self.assertEqual(record.call_args_list[0].kwargs, dict(kind="db_probe_error", number=8, attempt=1, reason="connection"))
            self.assertEqual(record.call_args_list[1].kwargs["reason"], "timeout")
            self.assertEqual(query.call_count, 3)
            self.assertEqual(probe["PGCONNECT_TIMEOUT"], "1")
            self.assertEqual(query.call_args.kwargs["env"]["PGCONNECT_TIMEOUT"], "10")
        with patch("soak_native.subprocess.check_output", side_effect=interrupted) as query, \
                patch("soak_native.time.sleep"), patch("soak_native.emit"):
            with self.assertRaises(RuntimeError):
                check_db(probe, 8)
            self.assertEqual(query.call_count, 3)
        with patch("soak_native.subprocess.check_output", side_effect=subprocess.CalledProcessError(3, ["psql"])) as query:
            with self.assertRaises(subprocess.CalledProcessError):
                check_db(probe, 8)
            query.assert_called_once()
        with patch("soak_native.subprocess.check_output", return_value="8|1|0") as query:
            with self.assertRaises(ValueError):
                check_db(probe, 8)
            query.assert_called_once()

    def test_transient_http_failure_keeps_key(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        with patch("soak_native.Session.request", side_effect=[
                HTTPError("", 503, "unavailable", {}, None), {"id": "one"}]) as send, \
                patch("soak_native.time.sleep"), patch("soak_native.emit") as record:
            self.assertEqual(session.enqueue("project"), "one")
            self.assertEqual(send.call_count, 2)
            self.assertEqual(send.call_args_list[0], send.call_args_list[1])
            self.assertTrue(send.call_args.args[3]["Idempotency-Key"])
            record.assert_called_once_with(kind="http_error", method="POST", attempt=1, reason="http_503")
            self.assertEqual(session.http_errors, 1)
        with patch("soak_native.Session.request", side_effect=TimeoutError) as send, patch("soak_native.emit"):
            with self.assertRaises(RuntimeError):
                session.request("POST", "projects")
            send.assert_called_once()
        with patch("soak_native.Session.request", side_effect=HTTPError("", 409, "conflict", {}, None)) as send:
            with self.assertRaises(HTTPError):
                session.enqueue("project")
            send.assert_called_once()

    def test_probe_retry_does_not_repeat_analysis_or_hide_http_errors(self):
        session = Mock(http_errors=0)

        def once(client, project):
            client.http_errors += 1
            return "partial", []

        db = dict(attempts=1, retries=0, unconfirmed=0, reservations=0, probe_retries=1)
        clock = Mock()
        clock.monotonic.return_value = 0

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        with patch("soak_native.time", clock), \
                patch("soak_native.run_once", side_effect=once) as run, patch("soak_native.check_db", return_value=db), \
                patch("soak_native.sample", return_value=({}, {}, {}, 0)), patch("soak_native.emit"):
            result = measure(session, "project", None, None, {}, Mock(seconds=5, interval=5))
        run.assert_called_once()
        self.assertEqual((result["samples"], result["failures"], result["http_errors"], result["probe_retries"]), (1, 1, 1, 1))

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

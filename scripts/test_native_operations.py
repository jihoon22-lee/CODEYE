"""임시 Native 설치의 실패 정리, 모델 연결과 장시간 시험의 판정 기준."""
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

import evaluation_slots
import instance_model_smoke
from private_install import private_install, stop_child
from soak_native import SoakSession, check_db, compare, measure, pressure, run_once


class TestEvaluationSlots(unittest.TestCase):
    def setUp(self):
        home = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.enterContext(patch.dict(os.environ, HOME=str(home), USERPROFILE=str(home)))

    def test_shared_between_instances_and_released_on_process_exit(self):
        script = str(Path(evaluation_slots.__file__).resolve())
        program = "import sys; print(sys.argv[1], flush=True); sys.stdin.readline()"
        # A real child holds two inherited locks. Neither checkout nor the
        # temporary home the evaluated program uses for its service matters.
        with subprocess.Popen([sys.executable, script, "--slots", "2", "--",
                               sys.executable, "-c", program, "ready with spaces"],
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as child:
            try:
                self.assertEqual(child.stdout.readline().strip(), "ready with spaces")
                with self.assertRaises(TimeoutError), evaluation_slots.reserve(3, timeout=0):
                    self.fail("overcommitted")
                with evaluation_slots.reserve(2, timeout=0) as seats:
                    self.assertEqual(len(seats), 2)
                    with self.assertRaises(TimeoutError), evaluation_slots.reserve(1, timeout=0):
                        self.fail("fifth slot")
            finally:
                child.kill()
                child.wait(timeout=10)
        with evaluation_slots.reserve(4, timeout=0) as seats:
            self.assertEqual(len(seats), 4)

    def test_partial_acquisition_and_error_do_not_keep_slots(self):
        for n in (0, -1, 5, True):
            with self.assertRaises(ValueError), evaluation_slots.reserve(n):
                self.fail("invalid capacity")
        with evaluation_slots.reserve(3):
            with self.assertRaises(TimeoutError), evaluation_slots.reserve(2, timeout=0):
                self.fail("not enough slots")
            with self.assertRaisesRegex(RuntimeError, "interrupted"), evaluation_slots.reserve(1, timeout=0):
                raise RuntimeError("interrupted")
            with evaluation_slots.reserve(1, timeout=0):
                pass

    def test_mock_never_takes_a_real_slot(self):
        def check(*_args):
            with evaluation_slots.reserve(4, timeout=0):
                return True

        with patch.object(instance_model_smoke, "run_install", side_effect=check):
            with patch.object(instance_model_smoke, "REAL", ""):
                self.assertTrue(instance_model_smoke.run(None, None, None, None))
            with patch.object(instance_model_smoke, "REAL", "configured"):
                with self.assertRaises(TimeoutError):
                    instance_model_smoke.run(None, None, None, None)
        with evaluation_slots.reserve(4, timeout=0):
            pass


class TestModelFailure(unittest.TestCase):
    def test_only_saved_stages_can_be_done_after_auth_failure(self):
        names = {f.__name__ for f in instance_model_smoke.mock.STAGES}
        stages = {name: {"id": name, "status": "not_done", "reason": instance_model_smoke.AUTH_FAILED} for name in names}
        analysis = {"stages": list(stages.values())}
        report = {"analysis": analysis, "coverage": {"tools": ["tool"]}}

        def check(previous=None):
            return instance_model_smoke.auth_failure({"status": "partial"}, report, names, previous)

        self.assertEqual(check(), 13)
        for name, condition in (("documents", "stage_documents_unchanged"), ("checklist", "stage_checklist_unchanged")):
            stages[name].update(status="done", recorded=True, reason=None, condition=condition, counts={"conversations": 0})
        with self.assertRaises(AssertionError):
            check()
        analysis["earlier"] = {"run_id": "prior"}
        self.assertEqual(check("prior"), 11)
        with self.assertRaises(AssertionError):
            check("unrelated")
        for name, change in [
            ("documents", {"condition": "other"}), ("documents", {"counts": {"conversations": 1}}),
            ("checklist", {"recorded": False}), ("checklist", {"models": [{"model": "unexpected"}]}),
            ("summary", {"status": "done"}), ("test", {"reason": "other"}),
        ]:
            with self.subTest(stage=name, fields=list(change)), patch.dict(stages[name], change):
                with self.assertRaises(AssertionError):
                    check("prior")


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
                interrupted, subprocess.TimeoutExpired("psql", 15), "8|1|0|1|8\n"]) as query, \
                patch("soak_native.time.sleep"), patch("soak_native.emit") as record:
            self.assertEqual(check_db(probe, 8), dict(attempts=8, retries=1, unconfirmed=0, reservations=1, registered=8, probe_retries=2))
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

    def test_registration_replays_until_confirmed_within_the_run_budget(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        clock = Mock()
        clock.monotonic.return_value = 50

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        lost = [TimeoutError, HTTPError("", 503, "unavailable", {}, None), ConnectionResetError]
        view = {"id": "one", "status": "partial", "report": {"revision": 1}}
        report = {"tasks": [], "executions": [], "coverage": {"test_status": "not_run"}}
        with patch("soak_native.Session.request", side_effect=[*lost, {"id": "one"}, view, report]) as send, \
                patch("soak_native.time", clock), patch("soak_native.emit") as record, \
                patch.object(session, "finished", wraps=session.finished) as wait:
            status, missing = run_once(session, "project")
        self.assertEqual(status, "partial")
        self.assertIn("test_cases", missing)
        self.assertEqual(send.call_args_list[:4], [send.call_args_list[0]] * 4)
        key = send.call_args_list[0].args[3]["Idempotency-Key"]
        self.assertTrue(key)
        self.assertEqual(send.call_args_list[4].args[:2], ("GET", "runs/one"))
        wait.assert_called_once_with("one", timeout=594)
        self.assertEqual(session.http_errors, 3)
        self.assertEqual([c.kwargs["kind"] for c in record.call_args_list],
                         ["http_error"] * 3 + ["enqueue_recovered"])
        self.assertNotIn(key, str(record.call_args_list))
        self.assertNotIn("one", str(record.call_args_list))

    def test_registration_timeout_does_not_start_over(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        clock = Mock()
        clock.monotonic.return_value = 0

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        with patch("soak_native.Session.request", side_effect=TimeoutError) as send, \
                patch("soak_native.time", clock), patch("soak_native.emit"):
            with self.assertRaisesRegex(RuntimeError, "등록 확인 시간 초과"):
                session.enqueue("project", deadline=9)
            self.assertEqual(clock.monotonic(), 9)
            self.assertEqual([c.args[-1] for c in send.call_args_list], [9, 8, 6, 3])
            self.assertEqual(len({c.args[3]["Idempotency-Key"] for c in send.call_args_list}), 1)
            self.assertEqual(session.http_errors, 4)
            send.reset_mock()
            with self.assertRaises(RuntimeError):
                session.request("POST", "projects")
            send.assert_called_once()

    def test_late_success_and_expired_poll_do_not_leak_the_run_id(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        with patch("soak_native.Session.request", return_value={"id": "private-run"}) as send,                 patch("soak_native.time.monotonic", side_effect=[0, 11]):
            with self.assertRaisesRegex(RuntimeError, "^시험 실행 등록 확인 시간 초과$"):
                session.enqueue("project", deadline=10)
            send.assert_called_once()
        with patch("soak_native.Session.finished", side_effect=RuntimeError("run private-run 종료 시간 초과")),                 patch("soak_native.time.monotonic", side_effect=[0, 11]):
            with self.assertRaisesRegex(RuntimeError, "^시험 실행 상태 조회 시간 초과$"):
                session.finished("private-run", timeout=10)

    def test_interruption_preserves_the_last_counts_and_original_failure(self):
        counts = dict(registered=1, attempts=0, retries=0, unconfirmed=0, reservations=0, probe_retries=0)
        for probe, expected in ((counts, counts), (RuntimeError("probe failed"), None)):
            session = Mock(http_errors=0)
            session.enqueue.side_effect = RuntimeError("no receipt")
            with patch("soak_native.check_db", side_effect=[probe]) as check, patch("soak_native.emit") as record:
                with self.assertRaisesRegex(RuntimeError, "no receipt"):
                    measure(session, "project", None, None, {}, Mock(seconds=60, interval=30))
            session.enqueue.assert_called_once()
            check.assert_called_once_with({}, 1)
            record.assert_called_with(kind="interrupted", number=1, http_errors=0, database=expected)

    def test_extra_registration_fails_even_with_one_clean_attempt(self):
        clock = Mock()
        clock.monotonic.return_value = 0

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        db = dict(attempts=1, retries=0, unconfirmed=0, reservations=0, registered=2, probe_retries=0)
        with patch("soak_native.time", clock), patch("soak_native.run_once", return_value=("partial", [])), \
                patch("soak_native.check_db", return_value=db), patch("soak_native.pressure", return_value={}), \
                patch("soak_native.sample", return_value=({}, {}, {}, 0, {})), patch("soak_native.emit"):
            summary = measure(Mock(http_errors=0), "project", None, None, {}, Mock(seconds=10, interval=10))
        self.assertEqual((summary["samples"], summary["failures"]), (1, 1))

    def test_status_wait_recovers_without_restarting_or_extending_other_requests(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        terminal = {"status": "completed", "report": {"revision": 1}}
        with patch("soak_native.Session.request", side_effect=[TimeoutError] * 4 + [terminal]) as send, \
                patch("soak_native.time.sleep"), patch("soak_native.emit") as record:
            self.assertEqual(session.finished("one", timeout=600), terminal)
            self.assertEqual([c.args[:2] for c in send.call_args_list], [("GET", "runs/one")] * 5)
            self.assertEqual([c.kwargs["attempt"] for c in record.call_args_list], [1, 2, 3, 4])
            self.assertEqual(session.http_errors, 4)
        with patch("soak_native.Session.request", side_effect=TimeoutError) as send, \
                patch("soak_native.time.sleep"), patch("soak_native.emit"):
            with self.assertRaises(RuntimeError):
                session.request("GET", "runs/one/report")
            self.assertEqual(send.call_count, 3)

    def test_status_retries_are_bounded_by_original_wait(self):
        with patch("soak_native.Session.request", return_value={"csrf_token": "test"}):
            session = SoakSession(Path("."), "http://localhost", link="#launch=example")
        clock = Mock()
        clock.monotonic.return_value = 0

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        with patch("soak_native.Session.request", side_effect=TimeoutError) as send, \
                patch("soak_native.time", clock), patch("soak_native.emit"):
            with self.assertRaisesRegex(RuntimeError, "시간 초과"):
                session.finished("one", timeout=9)
            self.assertEqual([c.args[-1] for c in send.call_args_list], [9, 8, 6, 3])
            self.assertEqual(clock.monotonic(), 9)
            self.assertEqual(session.http_errors, 4)
            with self.assertRaises(RuntimeError):
                session.enqueue("project")
            self.assertEqual(send.call_count, 7)
            self.assertEqual(send.call_args_list[-1], send.call_args_list[-3])

    def test_pressure_records_only_available_host_windows(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.assertEqual(pressure(root), {})
            (root / "cpu").write_text("some avg10=51.2 avg60=42.3 total=100\nfull avg10=0\n")
            (root / "io").write_text("some avg10=4\nfull avg10=nan avg60=0\n")
            (root / "memory").write_text("full invalid avg10=abc avg60=125\n")
            self.assertEqual(pressure(root), {"cpu_some_avg10": 51.2, "cpu_some_avg60": 42.3, "io_full_avg60": 0})

    def test_probe_retry_does_not_repeat_analysis_or_hide_http_errors(self):
        session = Mock(http_errors=0)

        def once(client, project):
            client.http_errors += 1
            return "partial", []

        db = dict(attempts=1, retries=0, unconfirmed=0, reservations=0, registered=1, probe_retries=1)
        clock = Mock()
        clock.monotonic.return_value = 0

        def advance(seconds):
            clock.monotonic.return_value += seconds

        clock.sleep.side_effect = advance
        with patch("soak_native.time", clock), \
                patch("soak_native.run_once", side_effect=once) as run, patch("soak_native.check_db", return_value=db), \
                patch("soak_native.sample", return_value=({}, {}, {}, 0, {})), patch("soak_native.emit"):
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

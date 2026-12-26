#!/usr/bin/env python3
"""격리된 Linux Native 설치에서 같은 분석을 반복하고, 회차별 유휴 상태와 메모리를 JSONL로 기록한다."""
import argparse
import hashlib
from http.client import IncompleteRead
from itertools import count
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from urllib.error import HTTPError, URLError

from instance_smoke import Session, free_port
from private_install import instances, matches, private_install
from test_postgres import ROOT, temporary_postgres


def emit(**fields):
    print(json.dumps(fields, ensure_ascii=False), flush=True)


def fixture(project):
    (project / ".cargo").mkdir(parents=True)
    (project / ".cargo/config.toml").write_text("[net]\noffline=true\n")
    (project / "Cargo.toml").write_text('[package]\nname="counter"\nversion="0.1.0"\nedition="2021"\n')
    (project / "Cargo.lock").write_text('version = 3\n\n[[package]]\nname = "counter"\nversion = "0.1.0"\n')
    (project / "src").mkdir()
    (project / "src/lib.rs").write_text(
        "pub fn inc(x: i32) -> i32 { x + 1 }\n#[test]\nfn increments() { assert_eq!(inc(4), 5); }\n")


def contents(project):
    return {p.relative_to(project): hashlib.sha256(p.read_bytes()).digest()
            for p in project.rglob("*") if p.is_file()}


def sample(binary, state):
    roles = {role: json.loads((state / "run" / f"{role}.json").read_text())["pid"]
             for role in ("controller", "agent")}
    workers = set(instances(binary)) - set(roles.values())
    if len(workers) != 1:
        raise RuntimeError(f"유휴 워커가 한 개여야 합니다. 관측한 수 {len(workers)}")
    roles["worker"] = workers.pop()
    rss, swap, children = {}, {}, set()
    details = {"anon_kib": {}, "file_kib": {}}
    for role, pid in roles.items():
        if not matches(pid, binary):
            raise RuntimeError(f"{role}의 프로세스가 바뀌었습니다")
        proc = Path("/proc", str(pid))
        if role == "worker" and (proc / "cmdline").read_bytes().split(b"\0")[1] != b"worker":
            raise RuntimeError("워커를 확인할 수 없습니다")
        status = {row.split(":", 1)[0]: row.split()[1] for row in (proc / "status").read_text().splitlines()
                  if row.startswith(("VmRSS:", "VmSwap:", "RssAnon:", "RssFile:"))}
        rss[role], swap[role] = int(status["VmRSS"]), int(status["VmSwap"])
        for key, field in (("anon_kib", "RssAnon"), ("file_kib", "RssFile")):
            if field in status:
                details[key][role] = int(status[field])
        for path in (proc / "task").glob("*/children"):
            try:
                children.update(map(int, path.read_text().split()))
            except FileNotFoundError:
                continue  # 수집 중 끝난 스레드
    return roles, rss, swap, len(children - set(roles.values())), details


def pressure(root=Path("/proc/pressure")):
    """Optional host context for the sample. Do not infer a zero from absent PSI."""
    result = {}
    for resource, mode in (("cpu", "some"), ("memory", "full"), ("io", "full")):
        try:
            lines = (root / resource).read_text().splitlines()
        except OSError:
            continue
        for line in lines:
            if not line.startswith(mode + " "):
                continue
            fields = dict(entry.split("=", 1) for entry in line.split()[1:] if "=" in entry)
            for key in ("avg10", "avg60"):
                try:
                    value = float(fields[key])
                except (KeyError, ValueError):
                    continue
                if 0 <= value <= 100:
                    result[f"{resource}_{mode}_{key}"] = value
    return result


class SoakSession(Session):
    """Continue past transient API errors, but fail every affected sample."""

    http_errors = 0
    _poll_until = None
    _enqueue_until = None

    def enqueue(self, project_id, *, deadline=None):
        # Session.enqueue generates the key exactly once. Only its request
        # may be replayed, and only within the time left for this run.
        self._enqueue_until = deadline
        try:
            return super().enqueue(project_id)
        finally:
            self._enqueue_until = None

    def finished(self, run_id, timeout=240):
        # Only the status query is covered by the existing wait for this run.
        self._poll_until = time.monotonic() + timeout
        try:
            return super().finished(run_id, timeout)
        except RuntimeError:
            # A normal status poll can also expire between two requests.
            # The generic smoke client includes the run ID in that error.
            if time.monotonic() >= self._poll_until:
                raise RuntimeError("시험 실행 상태 조회 시간 초과") from None
            raise
        finally:
            self._poll_until = None

    def request(self, method, path, payload=None, headers=None, raw=False, timeout=10):
        # Repeat the same request, never enqueue again with a fresh key.
        keyed = method == "POST" and bool(headers and headers.get("Idempotency-Key"))
        repeatable = method == "GET" or keyed
        deadline = self._poll_until if method == "GET" else None
        if keyed:
            deadline = self._enqueue_until
        expired = "시험 실행 등록 확인 시간 초과" if keyed else "시험 실행 상태 조회 시간 초과"
        for attempt in count(1):
            limit = timeout
            if deadline is not None:
                limit = min(timeout, deadline - time.monotonic())
                if limit <= 0:
                    raise RuntimeError(expired)
            try:
                result = super().request(method, path, payload, headers, raw, limit)
                # A socket timeout only limits an individual read.
                if deadline is not None and time.monotonic() >= deadline:
                    raise RuntimeError(expired)
                if keyed and deadline is not None and attempt > 1:
                    emit(kind="enqueue_recovered", attempt=attempt)
                return result
            except HTTPError as exc:
                if exc.code not in (502, 503, 504):
                    raise
                exc.close()
                reason = f"http_{exc.code}"
            except (ConnectionError, TimeoutError, URLError, IncompleteRead):
                reason = "transport"
            self.http_errors += 1
            emit(kind="http_error", method=method, attempt=attempt, reason=reason)
            if not repeatable or (deadline is None and attempt >= 3):
                raise RuntimeError("시험 설치의 API 요청을 완료하지 못했습니다")
            delay = min(attempt, 5)
            if deadline is not None:
                delay = min(delay, max(0, deadline - time.monotonic()))
            time.sleep(delay)


def check_db(probe, number):
    sql = """SELECT count(*),
        count(*) FILTER (WHERE number <> 1 OR epoch <> 1),
        count(*) FILTER (WHERE status <> 'released' OR cleanup_state IS DISTINCT FROM 'confirmed'),
        (SELECT count(*) FROM capacity_reservations WHERE released_at IS NULL),
        (SELECT count(*) FROM runs)
        FROM attempts"""
    # The startup probe has a very short connect timeout. A slow connection
    # here must not submit another analysis or erase earlier observations.
    env = dict(probe, PGCONNECT_TIMEOUT="10")
    for attempt in range(1, 4):
        try:
            values = subprocess.check_output(["psql", "-XwAt", "-v", "ON_ERROR_STOP=1", "-c", sql],
                                             env=env, text=True, stderr=subprocess.PIPE, timeout=15)
            fields = ("attempts", "retries", "unconfirmed", "reservations", "registered")
            return dict(zip(fields, map(int, values.strip().split("|")), strict=True), probe_retries=attempt - 1)
        except subprocess.CalledProcessError as exc:
            if exc.returncode != 2:
                raise
            reason = "connection"
        except subprocess.TimeoutExpired:
            reason = "timeout"
        emit(kind="db_probe_error", number=number, attempt=attempt, reason=reason)
        if attempt == 3:
            raise RuntimeError("시도와 예약의 정리 상태를 확인하지 못했습니다")
        time.sleep(attempt)


def run_once(session, project):
    deadline = time.monotonic() + 600
    run = session.enqueue(project, deadline=deadline)
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise RuntimeError("시험 실행 상태 조회 시간 초과")
    view = session.finished(run, timeout=remaining)
    if view["status"] not in ("partial", "completed") or not view.get("report"):
        raise RuntimeError("보고서를 만들지 못했습니다. " + view["status"])
    report = session.request("GET", f"runs/{view['id']}/report?include_code=true", timeout=60)
    results = {task["key"]: task["status"] for task in report["tasks"]}
    cases = [row.get("test_cases", {}).get("counts") for row in report["executions"] if row["name"] == "test.run"]
    missing = [key for key in ("cargo-check", "cargo-doc", "clippy", "test.rust") if results.get(key) != "succeeded"]
    if report["coverage"]["test_status"] != "passed" or cases != [{"failed": 0, "passed": 1, "skipped": 0}]:
        missing.append("test_cases")
    return view["status"], missing


def compare(rows):
    """시작 1시간을 제외하고 이은 1시간과 끝 1시간의 유휴 RSS 합계 중앙값을 비교한다."""
    if not rows or rows[-1]["seconds"] < 10800:
        return None
    first = [row for row in rows if 3600 <= row["seconds"] < 7200]
    last = [row for row in rows if row["seconds"] > rows[-1]["seconds"] - 3600]
    if not first or not last:
        return None
    before, after = (statistics.median(sum(row["rss_kib"].values()) for row in window) for window in (first, last))
    return dict(first_kib=before, last_kib=after, growth_percent=100 * (after / before - 1),
                samples=[len(first), len(last)])


def measure(session, project, binary, state, probe, opts):
    start = time.monotonic()
    rows, failures, restarts = [], 0, 0
    emit(kind="start", duration=opts.seconds, interval=opts.interval, unix=time.time())
    while time.monotonic() - start < opts.seconds:
        began = time.monotonic()
        prior_errors = session.http_errors
        try:
            status, missing = run_once(session, project)
        except (RuntimeError, HTTPError, json.JSONDecodeError):
            # Capture the private database's counts before stopping the
            # service. An interrupted sample is never counted as complete.
            number = len(rows) + 1
            try:
                observed = check_db(probe, number)
            except (RuntimeError, OSError, subprocess.SubprocessError, ValueError):
                observed = None
            emit(kind="interrupted", number=number, http_errors=session.http_errors - prior_errors, database=observed)
            raise
        http_errors = session.http_errors - prior_errors
        elapsed = time.monotonic() - began
        time.sleep(3)
        roles, rss, swap, extra, details = sample(binary, state)
        psi = pressure()
        db = check_db(probe, len(rows) + 1)
        if rows and roles != rows[-1]["roles"]:
            restarts += 1
        ok = (not missing and not http_errors and db["registered"] == db["attempts"] == len(rows) + 1 and not any(
            (extra, db["retries"], db["unconfirmed"], db["reservations"], restarts)))
        failures += int(not ok)
        row = dict(kind="sample", number=len(rows) + 1, seconds=round(time.monotonic() - start, 3),
                   latency=round(elapsed, 3), status=status, missing=missing, roles=roles,
                   rss_kib=rss, swap_kib=swap, extra_children=extra, http_errors=http_errors, ok=ok,
                   pressure=psi, **details, **db)
        rows.append(row)
        emit(**row)
        next_start = min(began + opts.interval, start + opts.seconds)
        time.sleep(max(0, next_start - time.monotonic()))
    memory = compare(rows)
    return dict(kind="end", seconds=round(time.monotonic() - start, 3), samples=len(rows),
                failures=failures, restarts=restarts, memory=memory, http_errors=session.http_errors,
                probe_retries=sum(row['probe_retries'] for row in rows))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--seconds", type=int, default=86400)
    parser.add_argument("--interval", type=int, default=120)
    parser.add_argument("--cargo", type=Path, required=True, help="rustup 대리 실행 파일을 거치지 않는 cargo 경로")
    opts = parser.parse_args()
    if opts.seconds <= 0 or not 1 <= opts.interval <= 150:
        parser.error("시간은 양수, 간격은 1~150초여야 합니다")
    if sys.platform != "linux" or not hasattr(os, "pidfd_open"):
        parser.error("pidfd를 지원하는 Linux가 필요합니다")
    tools = {"cargo": str(opts.cargo.absolute()), "clippy": str(opts.cargo.absolute().with_name("cargo-clippy"))}
    if not all(os.access(p, os.X_OK) for p in [*tools.values(), opts.cargo.with_name("rustc")]):
        parser.error("같은 디렉터리에 cargo, cargo-clippy, rustc가 필요합니다")
    with tempfile.TemporaryDirectory(prefix="codeye-soak-") as tmp:
        base = Path(tmp)
        binary, state, config = base / "codeye", base / "state", base / "config.json"
        project = base / "source/counter"
        fixture(project)
        saved = contents(project)
        subprocess.run(["go", "build", "-o", binary, "./cmd/codeye"], cwd=ROOT, check=True, timeout=600)
        with temporary_postgres(base) as (url, pg_env, probe), private_install(binary):
            env = {k: pg_env[k] for k in ("PATH", "HOME", "LANG", "TMPDIR", "GOMAXPROCS", "GOPROXY", "GOTOOLCHAIN") if k in pg_env}
            (base / "gh-config").mkdir(mode=0o700)
            env.update(CODEYE_DATABASE_URL=url, GH_CONFIG_DIR=str(base / "gh-config"))
            addr = f"127.0.0.1:{free_port()}"
            config.write_text(json.dumps({
                "schema_version": "0.1", "state_dir": str(state), "listen": addr,
                "database": {"mode": "external", "postgres_bin_dir": str(Path(shutil.which("postgres")).parent)},
                "source_roots": [{"label": "work", "path": str(project.parent)}], "github": {"enabled": False},
                "agent": {"go": shutil.which("go"), "max_workers": 1, "tools": tools},
                "quota": {"workspace_bytes": 2 << 30, "artifacts_bytes": 2 << 30},
                "stop": {"drain_timeout_seconds": 60, "cancel_timeout_seconds": 60},
            }))
            config.chmod(0o600)

            def cli(*cmd):
                return subprocess.run([binary, *cmd], cwd=base, env=env, check=True,
                                      capture_output=True, timeout=300).stdout

            cli("migrate")
            summary = None
            try:
                cli("start", "--config", config)
                session = SoakSession(state, "http://" + addr)
                doc = session.request("POST", "projects", {
                    "name": "counter", "local_path": str(project),
                    "analysis": {"send_source_to_model": False, "fetch_dependencies": False, "run_build_scripts": True}})
                summary = measure(session, doc["id"], binary, state, probe, opts)
            finally:
                stopped = json.loads(cli("stop", "--config", config, "--format", "json"))
                clean = stopped["outcome"] == "stopped" and stopped["agent_cleanup"] == "confirmed"
                cleanup = dict(source_unchanged=saved == contents(project), remaining=len(instances(binary)))
                if summary is None or not clean:
                    emit(kind="interrupted_cleanup", confirmed=clean, **cleanup)
                if not clean:
                    raise RuntimeError("정상 종료와 에이전트 정리를 확인하지 못했습니다")
            summary.update(cleanup)
    emit(**summary)
    if summary["failures"] or summary["remaining"] or not summary["source_unchanged"]:
        raise SystemExit("장시간 시험에서 이상을 확인했습니다")
    if summary["memory"] and summary["memory"]["growth_percent"] > 5:
        raise SystemExit("유휴 RSS 증가율이 5%를 초과했습니다")


if __name__ == "__main__":
    main()

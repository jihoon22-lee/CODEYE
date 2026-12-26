"""scheduler·autoscaler 실제 프로세스 시험(Linux Native, 임시 PostgreSQL).

실제 `codeye serve`(controller·autoscaler)와 `-tags codeye_fixture`로 빌드한 `codeye agent --autoscale`,
그 agent가 시작하는 실제 worker 프로세스를 사용한다. fixture handler는 시험용이며 분석 결과가 아니다.
시나리오: TC-71 0→2→0, TC-72 busy3→max1 drain, TC-73 pool·project 예산 대기 사유,
TC-74 agent SIGKILL·재시작과 controller 재시작에서 시작 명령 중복 없음, TC-75 lease 만료 뒤 늦은 complete 409,
TC-490 소스·도구·설정이 같은 두 번째 예약 실행의 생략과 그 다시 시도의 분석,
TC-505·506 controller 보존 정리(기본 report는 세기만, apply로 다시 시작하면 오래된 원시 산출물을 지움),
TC-500·501 실행 중인 run이 있는 프로젝트의 백그라운드 삭제가 controller 재시작을 넘어 끝남.
"""
from contextlib import ExitStack
import json
import os
import signal
import socket
import subprocess
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit

from node_smoke import Session, wait_for


def log(message):
    print(f"[scheduler-smoke {time.strftime('%H:%M:%S')}] {message}", flush=True)


def run(base, root, env):
    directory = base / "scheduler-smoke"
    directory.mkdir(mode=0o700)
    binary = base / "codeye"
    fixture = directory / "codeye-fixture"
    subprocess.run(["go", "build", "-tags", "codeye_fixture", "-o", fixture, "./cmd/codeye"],
                   cwd=root, env=env, check=True, timeout=180)

    def cli(*args):
        result = subprocess.run([binary, *args], cwd=directory, env=env, capture_output=True, timeout=30)
        if result.returncode:
            raise RuntimeError(f"{' '.join(map(str, args[:2]))} 명령 실패 ({result.returncode}): {result.stderr.decode()[-400:]}")
        return result.stdout

    db = urlsplit(env["CODEYE_TEST_DATABASE_URL"])
    sql_env = dict(env, PGHOST=db.hostname, PGPORT=str(db.port), PGDATABASE=db.path[1:],
                   PGUSER=db.username, PGPASSWORD=db.password, PGSSLMODE="disable")

    def scalar(sql):
        return subprocess.check_output(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-At", "-c", sql],
                                       env=sql_env, text=True, timeout=10).strip()

    def count(sql):
        return int(scalar(sql))

    source = directory / "input"
    projects_dirs = []
    for name in ("p1", "p2", "p3"):
        d = source / name
        d.mkdir(parents=True)
        (d / "codeye-fixture-mode").write_text("sleep\n")
        projects_dirs.append(name)
    user = json.loads(cli("user", "create", "--name", "Scheduler fixture"))["id"]
    source_id = json.loads(cli("source-root", "add", "--label", "scheduler-smoke", "--path", source))["id"]
    cli("source-root", "grant", "--root", source_id, "--user", user)
    # 정책: 전역 3, 프로젝트별 기본 1(docs/EXECUTION.md), pool default min0/max2, 짧은 유휴·쿨다운(시험 시간 단축).
    cli("scheduler", "set", "--global-max-running", "3")
    cli("pool", "set", "--name", "default", "--min-workers", "0", "--max-workers", "2",
        "--idle-timeout-seconds", "2", "--scale-up-cooldown-seconds", "0", "--scale-down-cooldown-seconds", "0")

    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    origin = f"http://127.0.0.1:{port}"
    session = Session(origin)
    node_env = {key: env[key] for key in ("PATH", "LANG") if key in env}
    serve_argv = [binary, "serve", "--listen", f"127.0.0.1:{port}", "--artifact-dir", directory / "artifacts",
                  "--reconcile-interval", "500ms"]

    def ready():
        try:
            return session.request("GET", "ready")
        except URLError:
            return None

    def live_workers():
        return count("SELECT count(*) FROM workers WHERE state NOT IN ('stopped','failed')")

    def commands(kind):
        return count(f"SELECT count(*) FROM node_commands WHERE kind='{kind}'")

    def status(run_id):
        return session.request("GET", f"runs/{run_id}")

    def wait_status(run_id, want, children, timeout=60):
        return wait_for(f"run {want}", lambda: status(run_id)["status"] == want, children, timeout)

    def pool_state():
        return json.loads(cli("pool", "list"))["items"][0]

    with ExitStack() as services:
        def spawn(argv, launch_env, log_path):
            handle = services.enter_context(log_path.open("wb"))
            child = subprocess.Popen(argv, cwd=directory, env=launch_env, stdin=subprocess.DEVNULL,
                                     stdout=handle, stderr=handle, start_new_session=True)

            def cleanup():
                if child.poll() is None:
                    child.send_signal(signal.SIGCONT)
                    child.send_signal(signal.SIGINT)
                    try:
                        child.wait(timeout=35)
                    except subprocess.TimeoutExpired:
                        os.killpg(child.pid, signal.SIGKILL)
                        child.wait()
                        raise RuntimeError(f"{log_path.stem} 종료 시간 초과") from None

            services.callback(cleanup)
            return child

        controller_log = directory / "controller.log"
        controller = spawn(serve_argv, env, controller_log)
        children = [controller]
        wait_for("controller 준비", ready, children)
        login = directory / "login"
        cli("login-link", "--user", user, "--output", login, "--origin", origin)
        token = login.read_text().strip().split("#launch=", 1)[1]
        session.csrf = session.request("POST", "session", {"launch_token": token})["csrf_token"]
        projects = [session.request("POST", "projects", {"name": name, "source": {
            "kind": "local", "source_root_id": source_id, "relative_path": name}})["id"] for name in projects_dirs]

        enrollment = directory / "agent.token"
        cli("node", "token", "create", "--pool", "default", "--source-root", source_id, "--output", enrollment)
        state_dir = directory / "agent-state"
        agent_argv = [fixture, "agent", "--controller", origin, "--state-dir", state_dir, "--name", "auto",
                      "--source-root", f"{source_id}={source}", "--autoscale", "--max-workers", "3"]
        agent_log = directory / "agent.log"
        agent = spawn(agent_argv + ["--enroll-token-file", enrollment], node_env, agent_log)
        children.append(agent)
        peer_token = directory / "peer.token"
        cli("node", "token", "create", "--pool", "default", "--source-root", source_id, "--output", peer_token)
        peer = spawn([fixture, "agent", "--controller", origin, "--state-dir", directory / "peer-state",
                      "--name", "peer", "--source-root", f"{source_id}={source}", "--autoscale",
                      "--max-workers", "1", "--enroll-token-file", peer_token], node_env, directory / "peer.log")
        children.append(peer)

        wait_for("두 autoscale 노드 능력 광고", lambda: count(
            "SELECT count(*) FROM nodes WHERE worker_scaling='controller' AND max_workers IN (1,3)"
            " AND 'analysis:stages' = ANY(capabilities)") == 2, children)
        assert live_workers() == 0, "autoscale agent가 워커를 미리 시작함"
        assert "capability_probe" in agent_log.read_text()
        log("TC-74 zero workers + probed capability: ok")

        # --- TC-71: 0 → 2 → 0 ---------------------------------------------------------------------------
        r1, r2 = session.enqueue(projects[0]), session.enqueue(projects[1])
        wait_status(r1, "running", children)
        wait_status(r2, "running", children)
        assert count("SELECT count(DISTINCT node_id) FROM workers WHERE state='busy'") == 2
        assert commands("start_worker") == 2, "max 2를 넘는 시작 명령"
        # TC-73: pool 상한(2)에 걸린 세 번째 run은 대기하고 시작 명령을 더 만들지 않는다.
        r3 = session.enqueue(projects[2])
        time.sleep(3)
        view = status(r3)
        assert view["status"] == "queued" and view["progress"]["waiting_reason"] == "capacity_full", view
        assert commands("start_worker") == 2
        # TC-73: 같은 프로젝트의 두 번째 run은 project_limit(기본 1)으로 대기한다.
        r1b = session.enqueue(projects[0])
        assert status(r1b)["progress"]["waiting_reason"] == "project_limit"
        for rid in (r1, r2):
            session.request("POST", f"runs/{rid}/cancel")
            wait_status(rid, "cancelled", children)
        wait_status(r3, "running", children)
        wait_status(r1b, "running", children)
        for rid in (r3, r1b):
            session.request("POST", f"runs/{rid}/cancel")
            wait_status(rid, "cancelled", children)
        wait_for("유휴 워커 0으로 축소", lambda: live_workers() == 0, children, timeout=60)
        assert agent.poll() is None and controller.poll() is None
        stops = commands("stop_worker")
        assert stops >= 2, stops
        assert count("SELECT count(*) FROM attempts WHERE cleanup_state<>'confirmed'") == 0
        log(f"TC-71 0->2->0: starts={commands('start_worker')} stops={stops}")

        # --- TC-72: busy 3 → max 1, 강제 종료 없이 drain -------------------------------------------------
        cli("pool", "set", "--name", "default", "--max-workers", "3")
        runs = [session.enqueue(p) for p in projects]
        for rid in runs:
            wait_status(rid, "running", children)
        wait_for("busy 3", lambda: count("SELECT count(*) FROM workers WHERE state='busy'") == 3, children)
        cancels_before = commands("cancel_attempt")
        cli("pool", "set", "--name", "default", "--max-workers", "1")
        wait_for("drain 명령 2개", lambda: commands("drain_worker") == 2, children)
        time.sleep(3)
        for rid in runs:
            assert status(rid)["status"] == "running", "drain이 실행 중 작업을 끝냄"
        assert commands("cancel_attempt") == cancels_before, "drain이 취소 명령을 만듦"
        assert pool_state()["capacity_state"] == "over_target_draining"
        drained = scalar("SELECT string_agg(worker_id::text, ',') FROM node_commands WHERE kind='drain_worker'").split(",")
        kept_run = scalar("SELECT a.run_id FROM attempts a WHERE a.status='leased' AND a.worker_id::text NOT IN ("
                          + ",".join(f"'{w}'" for w in drained) + ")")
        # 남은 워커가 비어도 pool 활성 2 >= max 1이므로 새 작업을 받지 않는다.
        session.request("POST", f"runs/{kept_run}/cancel")
        wait_status(kept_run, "cancelled", children)
        kept_project = scalar(f"SELECT project_id FROM runs WHERE id='{kept_run}'")
        late = session.enqueue(kept_project)
        time.sleep(3)
        view = status(late)
        assert view["status"] == "queued" and view["progress"]["waiting_reason"] == "capacity_full", view
        for rid in runs:
            if rid != kept_run:
                session.request("POST", f"runs/{rid}/cancel")
                wait_status(rid, "cancelled", children)
        wait_for("drain된 워커 종료", lambda: count(
            "SELECT count(*) FROM workers WHERE state NOT IN ('stopped','failed') AND id::text IN ("
            + ",".join(f"'{w}'" for w in drained) + ")") == 0, children)
        wait_status(late, "running", children)
        session.request("POST", f"runs/{late}/cancel")
        wait_status(late, "cancelled", children)
        log("TC-72 busy3->max1 drain without kill, new work held: ok")

        # --- TC-74: agent SIGKILL·재시작, controller 재시작에서 중복 시작 없음 ---------------------------
        wait_for("유휴 워커 정리", lambda: live_workers() == 0, children)
        peer.send_signal(signal.SIGINT)
        assert peer.wait(timeout=35) == 0
        children.remove(peer)
        cli("node", "revoke", "--id", scalar("SELECT id FROM nodes WHERE name='peer'"))

        # 이전 워커가 idle이던 순간과 교체 명령이 생긴 순간을 섞지 않는다.
        def warm_worker(starts):
            row = scalar(f"""SELECT w.id, w.last_seen_at FROM workers w
                JOIN node_commands c ON c.node_id=w.node_id AND c.worker_id=w.id
                WHERE w.state='idle' AND c.kind='start_worker'
                  AND (SELECT count(*) FROM node_commands WHERE kind='start_worker')={starts}
                  AND (SELECT count(*) FROM workers WHERE state NOT IN ('stopped','failed'))=1""")
            return row.split("|") if row else None

        initial_starts = commands("start_worker") + 1
        cli("pool", "set", "--name", "default", "--min-workers", "1", "--max-workers", "2")
        previous, _ = wait_for("warm 1", lambda: warm_worker(initial_starts), children)
        agent.send_signal(signal.SIGKILL)
        agent.wait(timeout=10)
        children.remove(agent)
        agent_log2 = directory / "agent-restart.log"
        agent = spawn(agent_argv, node_env, agent_log2)
        children.append(agent)

        def replacement():
            worker = warm_worker(initial_starts + 1)
            return worker if worker and worker[0] != previous else None

        current, _ = wait_for("재시작 뒤 새 워커 준비", replacement, children, timeout=90)

        # 상태 보고를 한 번 더 받고 그 뒤 실제 pool 판단까지 거쳐야 중복 기동을 검사할 수 있다.
        def check_stable_worker():
            def observed():
                worker = warm_worker(initial_starts + 1)
                assert worker and worker[0] == current, "재시작 뒤 워커 교체 또는 중복 시작"
                return worker[1]

            last = observed()
            wait_for("교체 워커의 다음 상태 보고", lambda: observed() != last, children)
            epoch_sql = "SELECT epoch FROM pool_scaler_state s JOIN worker_pools p ON p.id=s.pool_id WHERE p.name='default'"
            epoch = count(epoch_sql)
            wait_for("상태 보고 뒤 조정", lambda: count(epoch_sql) > epoch, children)
            observed()
            assert agent_log2.read_text().count('"code":"worker_ready"') == 1, "같은 명령으로 워커를 두 번 시작"

        check_stable_worker()

        # controller 재시작: 상태가 DB에 있으므로 새 시작 명령이 없다.
        controller.send_signal(signal.SIGINT)
        controller.wait(timeout=35)
        children.remove(controller)
        controller = spawn(serve_argv, env, directory / "controller2.log")
        children.append(controller)
        wait_for("controller 재시작", ready, children)
        check_stable_worker()
        log("TC-74 agent/controller restart without duplicate starts: ok")

        # --- TC-75: lease 만료 뒤 늦은 complete는 409, 실제 정리 확인 뒤 failed -------------------------
        cli("pool", "set", "--name", "default", "--min-workers", "0", "--max-workers", "1")
        stale = session.enqueue(projects[1])
        wait_status(stale, "running", children)
        attempt = scalar(f"SELECT id FROM attempts WHERE run_id='{stale}'")
        agent.send_signal(signal.SIGSTOP)
        log("agent SIGSTOP; waiting for lease expiry (180s) and sweep")
        wait_for("lease 만료 → recovery_required", lambda: scalar(
            f"SELECT status FROM attempts WHERE id='{attempt}'") == "recovery_required", children, timeout=240)
        agent.send_signal(signal.SIGCONT)
        wait_status(stale, "failed", children, timeout=90)
        row = scalar(f"SELECT status || ':' || cleanup_state || ':' || (completion_digest IS NULL) FROM attempts WHERE id='{attempt}'")
        assert row == "released:confirmed:true", row
        complete_409 = [json.loads(line) for line in (directory / "controller2.log").read_text().splitlines()
                        if '"route":"attempts.complete"' in line]
        assert any(e.get("status") == 409 for e in complete_409), complete_409
        attempt_events = [json.loads(line) for line in agent_log2.read_text().splitlines()]
        codes = {event.get("code") for event in attempt_events if event.get("attempt_id") == attempt}
        assert {"lease_lost", "complete_rejected"} <= codes, codes
        assert count(f"SELECT count(*) FROM attempts WHERE run_id='{stale}'") == 1
        log("TC-75 late complete 409 after lease expiry, run failed after confirmed cleanup: ok")

        # --- TC-490: 입력이 같은 두 번째 예약 실행은 분석하지 않고 skipped로 끝난다 -----------------------
        # 실제 serve의 reconcile이 매분 예약을 run으로 만들고, 실제 워커가 소스 확보 뒤 입력 digest를
        # 보고하며, controller가 직전 예약 run의 키와 비교해 정한다(docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
        # no_model: the fixture leaves the gaps of a real analysis without a model (a record of each stage that
        # says so, no code excerpts), which the same inputs give again. The other modes record no stage, and an
        # analysis without the record of a stage is never a skip basis.
        (source / projects_dirs[2] / "codeye-fixture-mode").write_text("no_model\n")
        target = projects[2]
        schedule = session.request("POST", f"projects/{target}/schedules", {
            "cron": "* * * * *", "timezone": "UTC",
            "run": {"profile": "stages", "source_policy": "latest_at_acquire", "scope": {"kind": "full"}}},
            {"Idempotency-Key": "scheduler-smoke-skip"})
        assert schedule["skip_unchanged"] is None and schedule["skips_unchanged"] is True, schedule

        def scheduled_runs():
            return scalar(f"SELECT coalesce(string_agg(id::text, ',' ORDER BY created_at), '') FROM runs WHERE schedule_id='{schedule['id']}'")

        def final(run_id):
            view = status(run_id)
            return view if view["status"] in ("completed", "partial", "failed", "cancelled", "skipped") else None

        first = wait_for("첫 예약 run", lambda: scheduled_runs() or None, children, timeout=90)
        analysed = wait_for("첫 예약 run 분석", lambda: final(first), children, timeout=90)
        assert analysed["status"] in ("completed", "partial") and analysed["snapshot_id"] and analysed.get("report"), analysed
        assert scalar(f"SELECT inputs_decision FROM attempts WHERE run_id='{first}'") == "analyse"
        assert analysed["inputs_reason"] == "basis_missing", analysed
        second = wait_for("두 번째 예약 run", lambda: (scheduled_runs().split(",") + [None])[1], children, timeout=90)
        skipped = wait_for("두 번째 예약 run 종료", lambda: final(second), children, timeout=90)
        if skipped["status"] != "skipped":
            gaps = scalar(f"SELECT coalesce(string_agg(status || ':' || coalesce(reason, ''), ' '), '') FROM tasks WHERE run_id='{first}' AND status<>'succeeded'")
            decided = scalar(f"SELECT coalesce(string_agg(payload::text, ' '), '') FROM events WHERE run_id='{second}' AND type='inputs.identified'")
            digests = scalar("SELECT coalesce(string_agg(run_id::text || ' ' || coalesce(inputs_decision, '-') || ' ' || coalesce(inputs_reason, '-') || ' src=' || "
                             "coalesce(left(inputs_source_digest, 12), '-') || ' env=' || coalesce(left(inputs_environment_digest, 12), '-') || ' key=' || "
                             f"coalesce(left(inputs_digest, 12), '-'), '; '), '') FROM attempts WHERE run_id IN ('{first}', '{second}')")
            body = json.loads(scalar(f"SELECT convert_from(body, 'UTF8') FROM reports WHERE run_id='{first}' ORDER BY revision DESC LIMIT 1") or "{}")
            coverage = body.get("coverage") or {}
            review = coverage.get("ai_review") or {}
            items = [f"{t.get('key')}:{t.get('task_status')}:{t.get('result')}:{t.get('reason')}"
                     for t in (review.get("required_tasks") or []) + (review.get("optional_tasks") or [])]
            raise AssertionError(f"입력이 같은 예약 run이 분석됨: {skipped['status']}; 결정: {decided}; attempt: {digests}; "
                                 f"기준 run의 비성공 task: {gaps}; 기준 보고서 {body.get('status')} 한계 {body.get('limitations')} "
                                 f"AI 검토 {items} 시험 {coverage.get('test_status')}")
        assert skipped["snapshot_id"] is None and skipped.get("report") is None and skipped["finished_at"], skipped
        assert skipped["inputs_reason"] is None, skipped
        assert skipped["skip"]["reason"] == "inputs_unchanged" and skipped["skip"]["basis_run_id"] == first, skipped
        assert skipped["skip"]["basis_report"]["revision"] == analysed["report"]["revision"], skipped
        assert count(f"SELECT count(*) FROM tasks WHERE run_id='{second}'") == 0
        assert count(f"SELECT count(*) FROM reports WHERE run_id='{second}'") == 0
        assert scalar(f"SELECT status || ':' || cleanup_state FROM attempts WHERE run_id='{second}'") == "released:confirmed"
        listed = [s for s in session.request("GET", f"projects/{target}/schedules")["items"] if s["id"] == schedule["id"]][0]
        assert listed["last_occurrence"]["state"] == "enqueued" and listed["last_occurrence"]["inputs_reason"] is None, listed
        history = session.request("GET", f"projects/{target}/runs")["items"]
        row = [r for r in history if r["id"] == second][0]
        assert row["status"] == "skipped" and row["basis_run_id"] == first and not row["has_report"], row
        trend = session.request("GET", f"projects/{target}/trend")["points"]
        assert second not in {p["run_id"] for p in trend} and first in {p["run_id"] for p in trend}, trend
        # 예약을 끄고, 생략된 run을 다시 시도하면 같은 입력이어도 새 수동 run이 분석한다.
        off = session.request("PATCH", f"projects/{target}/schedules/{schedule['id']}", {"enabled": False},
                              {"If-Match": f'"{schedule["version"]}"'})
        assert off["enabled"] is False, off
        retried = session.request("POST", f"runs/{second}/retry")
        assert retried["retry"] == "new_run" and retried["id"] != second, retried
        forced = wait_for("다시 시도한 run 분석", lambda: final(retried["id"]), children, timeout=90)
        assert forced["status"] in ("completed", "partial") and forced["snapshot_id"] and forced["trigger"]["kind"] == "manual", forced
        assert forced["inputs_reason"] == "not_scheduled", forced
        log("TC-490 unchanged scheduled run skipped with its basis; its retry analysed: ok")

        # --- TC-505·506: controller 보존 정리 --------------------------------------------------------------
        # 기본(report)으로 띄운 controller는 시작하며 한 번 세기만 했다. 관리자 화면의 경로가 그 결과를 보인다.
        cli("user", "admin", "--id", user, "--set")
        view = session.request("GET", "admin/retention")
        assert view["mode"] == "report" and view["controller"] and view["controller"]["mode"] == "report", view
        assert view["controller"]["removed"] == 0 and view["controller"]["outcome"] == "succeeded", view
        assert count("SELECT count(*) FROM artifacts WHERE content_removed_at IS NOT NULL") == 0, "report 정리가 지움"
        # 하루가 지난 것처럼 정리 기록과 산출물을 옮기고 apply로 다시 시작하면, 시작하며 오래된 원시 산출물을 지운다.
        controller.send_signal(signal.SIGINT)
        assert controller.wait(timeout=35) == 0
        children.remove(controller)
        scalar("BEGIN; SET LOCAL session_replication_role=replica; "
               "UPDATE artifacts SET created_at=created_at-interval '40 days'; "
               "UPDATE retention_sweeps SET started_at=started_at-interval '2 days', finished_at=finished_at-interval '2 days'; COMMIT")
        raw = count("SELECT count(*) FROM artifacts a JOIN runs r ON r.id=a.run_id WHERE a.role IN ('stdout','stderr','raw_output','other')"
                    " AND r.status IN ('completed','partial','failed','cancelled','skipped')")
        serve_argv += ["--retention-mode", "apply", "--retention-older-than", "720h"]
        controller = spawn(serve_argv, env, directory / "controller3.log")
        children.append(controller)
        wait_for("controller 재시작(apply)", ready, children)
        sweep = wait_for("apply 정리", lambda: (lambda v: v["controller"] if v["controller"] and v["controller"]["mode"] == "apply"
                                                  and v["controller"]["finished_at"] else None)(session.request("GET", "admin/retention")), children)
        marked = count("SELECT count(*) FROM artifacts WHERE content_removed_at IS NOT NULL")
        assert sweep["outcome"] == "succeeded" and sweep["failed"] == 0 and sweep["detail"].get("marked_rows", 0) == marked, sweep
        assert count("SELECT count(*) FROM retention_files") == 0, "지울 차례의 파일이 남음"
        assert count("SELECT count(*) FROM audit_events WHERE action='storage.retention_applied' AND actor_kind='system'") >= (1 if marked else 0)
        assert status(first)["report"]["revision"] == analysed["report"]["revision"], "보존 정리가 보고서를 지움"
        log(f"TC-505/506 retention: report counted, apply marked {marked} of {raw} raw rows and removed {sweep['removed']} files: ok")

        # --- TC-500·501: 실행 중인 run이 있는 프로젝트의 백그라운드 삭제가 controller 재시작을 넘어 끝난다 ----
        (source / projects_dirs[2] / "codeye-fixture-mode").write_text("sleep\n")
        busy = session.enqueue(target)
        wait_status(busy, "running", children)
        agent.send_signal(signal.SIGSTOP)
        deletion = session.request("DELETE", f"projects/{target}")
        assert deletion["state"] == "running" and deletion["project_id"] == target, deletion
        try:
            session.request("GET", f"projects/{target}")
            hidden = False
        except HTTPError as error:
            hidden = error.code == 404
        assert hidden, "삭제를 요청한 프로젝트가 404가 아님"
        time.sleep(3)
        waiting = session.request("GET", f"project-deletions/{target}")
        assert waiting["state"] == "running" and waiting["phase"] == "cancelling_runs" and waiting["rows_deleted"] == 0, waiting
        assert count(f"SELECT count(*) FROM runs WHERE project_id='{target}'") > 0
        controller.send_signal(signal.SIGINT)
        assert controller.wait(timeout=35) == 0
        children.remove(controller)
        controller = spawn(serve_argv, env, directory / "controller4.log")
        children.append(controller)
        wait_for("controller 재시작(삭제 중)", ready, children)
        agent.send_signal(signal.SIGCONT)
        done = wait_for("백그라운드 삭제 완료", lambda: (lambda d: d if d["state"] != "running" else None)(
            session.request("GET", f"project-deletions/{target}")), children, timeout=120)
        assert done["state"] == "completed" and done["phase"] == "done" and done["finished_at"], done
        assert done["files_failed"] == 0 and done["files_removed"] + done["files_kept"] <= done["files_total"], done
        left = scalar("SELECT coalesce(string_agg(c.relname, ','), '') FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid "
                      "JOIN pg_namespace n ON n.oid=c.relnamespace WHERE a.attname='project_id' AND NOT a.attisdropped AND c.relkind='r' AND n.nspname=current_schema() "
                      "AND c.relname NOT IN ('audit_events','project_deletions','project_deletion_files')")
        for table in filter(None, left.split(",")):
            assert count(f"SELECT count(*) FROM {table} WHERE project_id='{target}'") == 0, table
        assert count(f"SELECT count(*) FROM runs WHERE id='{busy}'") == 0
        assert count(f"SELECT count(*) FROM audit_events WHERE action='project.deleted' AND project_id='{target}'") == 1
        log("TC-500/501 deletion with a running run across a controller restart: ok")

        # 정상 종료: agent는 SIGINT로 워커 정리 후 0으로 끝나야 한다.
        agent.send_signal(signal.SIGINT)
        assert agent.wait(timeout=40) == 0, "agent 종료 코드"
        controller.send_signal(signal.SIGINT)
        assert controller.wait(timeout=40) == 0, "controller 종료 코드"
    print("PASS: autoscale 0→2→0·drain·예산 대기 사유·재시작 중복 없음·늦은 complete 409 (시험용 handler)")

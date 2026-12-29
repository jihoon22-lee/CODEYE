"""codeye start의 모델 설정 시험(TC-182~TC-184): API 키 파일 하나로 모델이 하는 단계까지.

scripts/test_postgres.py --instance-model 이 임시 PostgreSQL 안에서 실행한다. 실제 OpenCode 2.x
(~/.opencode/bin/opencode 또는 CODEYE_TEST_OPENCODE_BIN)를 쓰고, 공급자는 OpenAI provider에
base_url만 바꾼 가짜 upstream(scripts/fake_model_upstream.py)이다. 모델 호출 비용은 없다.

1. agent.model 없이 <state>/secrets/model.json만 둔 서비스 설정으로 start → model probe 성공 →
   작은 프로젝트 run → 단계마다 그 모델과 한 대화가 기록되고 보고서가 게시된다.
2. 같은 키 파일의 base_url을 401을 내는 가짜로 바꾼다(재시작 없음, 호출마다 다시 읽음) →
   probe는 request 단계 model_auth_failed → 도구 분석을 마치고 못 한 단계마다 사유를 적는다.
   같은 소스로 이어서 분석할 때 문서와 점검 목록만 대화 없이 이어받고, 첫 분석이면 모두 못 한다.
3. --version만 다른 값을 답하는 OpenCode wrapper로 재시작 → 단계는 실행되고 보고서에
   opencode_version_untested가 남는다.
4. 관리자가 웹 API로 OpenCode JSONC와 auth.json을 지정하고 연결을 확인한 뒤, 같은 서비스에서 다시 분석한다.
매 단계 키가 키 파일 밖(state·로그·산출물·보고서·DB dump·프로세스 argv)에 없는지 확인한다.

CODEYE_SMOKE_REAL_MODEL_CREDENTIAL=PATH(0600 CODEYE 키 파일, base_url 없음)를 주면 가짜 upstream
대신 그 키로 1단계만 실행한다(**실모델, 비용 발생**). 키 파일은 agent.model.credential_file로
가리키기만 하고 복사하지 않으며, 끝에 같은 키 미노출 검사를 한다.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import time
from contextlib import ExitStack
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_stage_model as mock  # noqa: E402
from evaluation_slots import reserve  # noqa: E402
from instance_smoke import Session, free_port, wait_for  # noqa: E402
from private_install import stop_child  # noqa: E402

KEY = "sk-codeye-smoke-" + os.urandom(12).hex()
REAL = os.environ.get("CODEYE_SMOKE_REAL_MODEL_CREDENTIAL", "")


def fake_upstream(cleanup, root, directory, name, mode, *more):
    ready = directory / f"{name}.json"
    process = subprocess.Popen([sys.executable, str(root / "scripts/fake_model_upstream.py"), "--ready-file", str(ready), "--mode", mode, *map(str, more)],
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    cleanup.callback(stop_child, process)
    wait_for(f"fake upstream {name}", lambda: ready.exists() and ready.read_text().strip(), 30)
    return json.loads(ready.read_text())["port"]


# What a stage says when the provider refused the key (internal/worker/stages/conditions.go).
AUTH_FAILED = "모델 공급자가 인증 정보를 거부했다"


def by_model(report):
    """The stages a model held a conversation for, each with the model that did it."""
    held = {x["id"]: x["models"] for x in report["analysis"]["stages"] if x.get("models")}
    assert len(held) > 5 and all(m["model"] == "openai/gpt-6.2-sol" for models in held.values() for m in models), report["analysis"]["stages"]
    assert report["coverage"]["ai_review"]["status"] in ("performed", "partial"), report["coverage"]["ai_review"]
    return held


def auth_failure(view, report, stages, earlier=None):
    """Only a recorded reuse can be done when the provider refused the run."""
    current = report["analysis"]
    rows = {s["id"]: s for s in current["stages"]}
    assert len(current["stages"]) == 13 and set(rows) == stages, sorted(rows)
    assert view["status"] == "partial" and report["coverage"]["tools"], view["status"]
    saved = {}
    if earlier:
        assert current["earlier"]["run_id"] == earlier
        saved = {"documents": "stage_documents_unchanged", "checklist": "stage_checklist_unchanged"}
    else:
        assert not current.get("earlier")
    for name, stage in rows.items():
        if name in saved:
            assert stage["recorded"] and stage["status"] == "done" and not stage.get("reason"), name
            assert stage.get("condition") == saved[name], (name, stage.get("condition"))
            assert not stage.get("models") and stage["counts"]["conversations"] == 0, name
        else:
            assert (stage["status"], stage.get("reason")) == ("not_done", AUTH_FAILED), name
    return len(rows) - len(saved)


def opencode_binary():
    """The OpenCode executable of the smokes that use a real one; None without one."""
    for candidate in (os.environ.get("CODEYE_TEST_OPENCODE_BIN"), shutil.which("opencode"),
                      str(Path.home() / ".opencode/bin/opencode")):
        if candidate and Path(candidate).is_file() and os.access(candidate, os.X_OK):
            return candidate
    return None


def opencode_major(opencode, directory):
    """The major number of the OpenCode release at opencode ("1.19.6" or "opencode v2.4.5"),
    asked as CODEYE asks it: a scratch HOME and self-update off."""
    home = directory / "opencode-version-home"
    home.mkdir(exist_ok=True)
    answer = subprocess.run([opencode, "--version"], env={"HOME": str(home), "TMPDIR": str(home), "PATH": "/usr/bin:/bin",
                            "OPENCODE_DISABLE_AUTOUPDATE": "1"}, capture_output=True, text=True, timeout=30).stdout.strip()
    release = re.fullmatch(r"(?:opencode )?v?([0-9]+)\.[0-9]+\.[0-9]+(?:[-+.][0-9A-Za-z.-]+)?", answer)
    if not release:
        raise SystemExit(f"OpenCode 버전 응답을 읽지 못했습니다: {answer!r}")
    return int(release.group(1))


def run(base, root, env, probe_env):
    with ExitStack() as cleanup:
        if REAL:
            cleanup.enter_context(reserve(1))
        return run_install(base, root, env, probe_env, cleanup)


def run_install(base, root, env, probe_env, cleanup):
    global KEY
    if REAL:
        KEY = json.loads(Path(REAL).read_text())["api_key"]
    opencode = os.environ.get("CODEYE_TEST_OPENCODE_BIN") or str(Path.home() / ".opencode/bin/opencode")
    if not Path(opencode).is_file():
        raise SystemExit("OpenCode 실행 파일이 없습니다(CODEYE_TEST_OPENCODE_BIN)")
    directory = base / "servicel"
    directory.mkdir(mode=0o700)
    if opencode_major(opencode, directory) != 2:
        raise SystemExit("단계의 대화에는 OpenCode 2.x가 필요합니다(CODEYE_TEST_OPENCODE_BIN)")
    binary = base / "codeye"
    base_url = env["CODEYE_DATABASE_URL"]
    subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE instance_model"],
                   env=probe_env, capture_output=True, check=True, timeout=10)
    db_url = base_url.replace("/postgres?", "/instance_model?")
    run_env = dict(env, CODEYE_DATABASE_URL=db_url)
    for k in ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENCODE_API_KEY"):
        run_env.pop(k, None)

    def cli(*args, expect=0, timeout=200):
        result = subprocess.run([str(binary), *map(str, args)], cwd=directory, env=run_env, capture_output=True, text=True, timeout=timeout)
        text = result.stdout + result.stderr
        assert KEY not in text, f"{args[0]}: 키 노출"
        if expect is not None and result.returncode != expect:
            raise RuntimeError(f"{' '.join(map(str, args[:2]))} 종료 코드 {result.returncode} (기대 {expect}): {text[-3000:]}")
        return result

    if not REAL:
        good_port = fake_upstream(cleanup, root, directory, "fake-ok", "normal")
        bad_port = fake_upstream(cleanup, root, directory, "fake-401", "unauthorized")
    state = directory / "state"
    source = directory / "src"
    mock.write_project(source / "notes")
    port = free_port()
    cfg = directory / "config.json"
    doc = {"schema_version": "0.1", "state_dir": str(state), "listen": f"127.0.0.1:{port}", "database": {"mode": "external"},
           "source_roots": [{"label": "work", "path": str(source)}],
           "agent": {"go": shutil.which("go"), "max_workers": 1, "model": {"opencode": opencode}}}
    if REAL:
        doc["agent"]["model"]["credential_file"] = REAL
    cfg.write_text(json.dumps(doc))
    cfg.chmod(0o600)
    (state / "secrets").mkdir(parents=True, mode=0o700)
    secret = state / "secrets/model.json"

    def write_secret(port):
        secret.write_text(json.dumps({"schema_version": "0.1", "provider": "openai", "api_key": KEY,
                                      "base_url": f"http://127.0.0.1:{port}/v1"}) + "\n")
        secret.chmod(0o600)

    if not REAL:
        write_secret(good_port)
    origin = f"http://127.0.0.1:{port}"
    seen_argv = []

    def scan_processes():
        # Every process of this user: the key must never be in an argv.
        for proc in Path("/proc").iterdir():
            if proc.name.isdigit():
                try:
                    argv = (proc / "cmdline").read_bytes()
                except OSError:
                    continue
                assert KEY.encode() not in argv, f"키가 프로세스 인자에 있음: pid {proc.name}"
                seen_argv.append(argv)

    def analyze(session, project_id):
        run_id = session.enqueue(project_id)
        deadline = time.monotonic() + (4 * 3600 if REAL else 900)
        view = None
        while time.monotonic() < deadline:
            scan_processes()
            view = session.request("GET", f"runs/{run_id}")
            if view["status"] in ("partial", "completed", "failed", "cancelled", "recovery_required") and (view.get("report") or view["status"] != "partial"):
                break
            time.sleep(0.3)
        assert view and view.get("report"), view
        report = session.request("GET", f"runs/{run_id}/report?revision={view['report']['revision']}&include_code=true")
        assert KEY not in json.dumps(report), "키가 보고서에 있음"
        return view, report

    def no_key_on_disk():
        checked = 0
        for path in state.rglob("*"):
            if path.is_file() and not path.is_symlink() and path != secret:
                assert KEY.encode() not in path.read_bytes(), f"키가 상태 파일에 있음: {path.relative_to(state)}"
                checked += 1
        dump = subprocess.run([str(Path(shutil.which("pg_dump"))), "--no-owner", "-d", db_url.split("?")[0]],
                              env=dict(probe_env, PGDATABASE="instance_model"), capture_output=True, timeout=60)
        assert dump.returncode == 0 and KEY.encode() not in dump.stdout, "키가 DB에 있음"
        return checked

    try:
        cli("migrate")
        started = cli("start", "--config", cfg).stdout
        assert "CODEYE started" in started, started
        probe = cli("model", "probe", "--config", cfg).stdout
        assert "provider openai, model openai/gpt-6.2-sol" in probe and "OK" in probe, probe
        session = Session(state, origin)

        def register(name):
            return session.request("POST", "projects", {
                "name": name, "local_path": str(source / name),
                "analysis": {"send_source_to_model": True, "fetch_dependencies": False, "run_build_scripts": False},
            })

        project = register("notes")

        # 1. 모델이 하는 단계.
        view, report = analyze(session, project["id"])
        held = by_model(report)
        assert "opencode_version_untested" not in report["limitations"], report["limitations"]
        print(f"  모델이 한 단계: run {view['status']}, {', '.join(held)}")
        if REAL:
            cli("stop", "--config", cfg)
            checked = no_key_on_disk()
            print(f"  키 미노출: 상태 파일 {checked}개·DB dump·보고서·CLI 출력·프로세스 인자 {len(seen_argv)}건 확인")
            print("PASS: 실모델 codeye start 분석(키 파일 하나)")
            return

        # 2. 키 거부: 재시작 없이 다음 호출부터 401. 도구 분석은 계속, 보고서가 사유를 적는다.
        first_run = view["id"]
        stages = {s["id"] for s in report["analysis"]["stages"]}
        assert len(stages) == 13
        write_secret(bad_port)
        failed_probe = cli("model", "probe", "--config", cfg, expect=1).stdout
        assert "FAILED at request: model_auth_failed" in failed_probe, failed_probe
        view, report = analyze(session, project["id"])
        undone = auth_failure(view, report, stages, earlier=first_run)
        markdown, _ = session.request("GET", f"runs/{view['id']}/report?revision={view['report']['revision']}&format=markdown&include_code=true", raw=True)
        assert AUTH_FAILED in markdown.decode().replace("\\", ""), "Markdown 보고서가 못 한 단계의 사유를 적지 않음"
        # A separate project with the same files has no results to reuse.
        mock.write_project(source / "fresh")
        fresh, initial = analyze(session, register("fresh")["id"])
        blocked = auth_failure(fresh, initial, stages)
        print(f"  401 응답으로 수행하지 못한 단계는 이어서 분석할 때 {undone}개, 첫 분석에서 {blocked}개")

        # 3. 시험하지 않은 OpenCode 버전: wrapper로 재시작.
        write_secret(good_port)
        wrapper = directory / "opencode-wrapper"
        # The untested release keeps the real binary's major: the adapter runs a 2.x
        # binary with 2.x arguments (docs/REVIEW.md#opencode-어댑터-계약).
        untested_release = f"{opencode_major(opencode, directory)}.99.0"
        wrapper.write_text(f'#!/bin/sh\nif [ "$1" = --version ]; then echo {untested_release}; exit 0; fi\nexec {opencode} "$@"\n')
        wrapper.chmod(0o755)
        cli("stop", "--config", cfg)
        doc["agent"]["model"] = {"opencode": str(wrapper)}
        cfg.write_text(json.dumps(doc))
        cli("start", "--config", cfg)
        session = Session(state, origin)
        untested = cli("model", "probe", "--config", cfg).stdout
        assert f"{untested_release} (not a tested release" in untested and "OK" in untested, untested
        view, report = analyze(session, project["id"])
        by_model(report)
        assert "opencode_version_untested" in report["limitations"], report["limitations"]
        print(f"  시험하지 않은 OpenCode: run {view['status']}, 한계 opencode_version_untested")

        native = directory / "platform.jsonc"
        native.write_text("// Platform OpenCode profile\n" + json.dumps({
            "model": "openai/gpt-6.2-sol",
            "provider": {"openai": {"options": {"baseURL": f"http://127.0.0.1:{good_port}/v1"}}},
        }))
        auth = directory / "auth.json"
        auth.write_text(json.dumps({"openai": {"type": "api", "key": KEY}}))
        auth.chmod(0o600)
        saved = session.request("PUT", "admin/opencode", {
            "executable": opencode, "config_file": str(native), "credential_file": str(auth), "model": "",
        })
        assert saved["configured"] and saved["effective_model"] == "openai/gpt-6.2-sol", saved
        assert saved["probe"] == "not_probed", saved
        verified = session.request("POST", "admin/opencode/probe", timeout=200)
        assert verified["probe"] == "verified" and KEY not in json.dumps(verified), verified["probe"]
        view, report = analyze(session, project["id"])
        by_model(report)
        assert "opencode_version_untested" not in report["limitations"], report["limitations"]
        print("  웹 설정 저장·연결 확인 후 새 OpenCode 실행 파일과 JSONC로 단계 실행")

        cli("stop", "--config", cfg)
        checked = no_key_on_disk()
        assert stat_mode(secret) == 0o600 and stat_mode(secret.parent) == 0o700
        print(f"  키 미노출: 상태 파일 {checked}개·DB dump·보고서·CLI 출력·프로세스 인자 {len(seen_argv)}건 확인")
        print("PASS: codeye start 모델 설정(API 키 파일, 실패 사유, 시험하지 않은 버전)")
    finally:
        if (state / "run/controller.json").exists() or (state / "run/agent.json").exists():
            subprocess.run([str(binary), "stop", "--config", str(cfg)], cwd=directory, env=run_env, capture_output=True, timeout=200)


def stat_mode(path):
    return path.stat().st_mode & 0o777

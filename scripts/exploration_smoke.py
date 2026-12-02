"""모델 직접 읽기를 제품 경로로 확인하는 시험(TC-437).

scripts/test_postgres.py --instance 가 임시 PostgreSQL 안에서 실행한다. 빌드한 `codeye`의 controller와
`codeye agent`(워커 포함)를 띄우고, 모델은 Messages 앞단을 밝힌 예산 relay
(`model_budget_relay.py --messages-front --test-upstream`) 뒤의 가짜 upstream
(`fake_model_upstream.py --tools explore --dump`)이다. 모델 키도 유료 호출도 없다.

1. 에이전트 플래그 경로: `codeye agent --opencode … --model … --model-relay-file … --model-explore`로 작은 Go
   프로젝트를 분석한다. 가짜 upstream이 플랫폼 도구(`codeye_read_source` 등)만 선언한 요청을 받고, relay
   장부에 도구를 선언한 Messages 회차와 둘째 회차 이상(도구 왕복)이 있으며, 조사와 검증의 모든 요청이 도구를
   선언하고, 게시된 보고서의 AI 코드 검토 절(`code_review.exploration`)과 Markdown 내보내기가 읽기
   요청·제공을 0보다 크게 센다.
2. 서비스 설정 경로: 서비스가 에이전트를 띄우는 대로 `--model-instance-config` 하나만 주고, 설정 파일의
   `agent.model`이 relay·`explore: true`·`roles.verify.explore: false`를 정한다(워커가 시도마다 읽음).
   1과 같은 확인에 더해 검증 요청이 있고 모두 도구를 선언하지 않으며, 보고서의 직접 읽기 역할은 조사뿐이다.
   1과 2에서 가짜 upstream은 조사의 첫 후보가 읽기로 받은 줄을 인용하게 한다. 그 인용을 근거로 가진 AI 검토
   발견은 보고서 JSON(`include_code=true`)에 원문 발췌가 있고, 코드 포함 Markdown(`detail=full`)에 그 원문이
   보인다. AI 검토 발견의 어떤 code·document 근거도 원문 없이 남지 않는다(`excerpt_omitted` 없음, TC-455).
3. 1에서 `--model-explore`만 뺀다. 어떤 요청도 도구를 선언하지 않고, 장부의 모든 회차가 첫 회차이며,
   보고서에 `exploration`이 없다.

실제 OpenCode가 필요하다(CODEYE_TEST_OPENCODE_BIN, PATH의 opencode, ~/.opencode/bin/opencode 순서).
없으면 이유를 밝힌 SKIP 줄을 출력하고 이 시험만 건너뛴다(통과로 세지 않는다). relay가 장부를 fcntl로
잠그므로 Linux·macOS 전용이다.
"""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parent))
from eval_harness import MODEL_KEY_VARIABLES, Cluster  # noqa: E402
from node_smoke import wait_for  # noqa: E402

MODEL = "claude-sonnet-5-5"
PLATFORM_TOOLS = {"codeye_list_files", "codeye_read_source", "codeye_search_source"}

FILES = {
    "go.mod": "module example.test/ledger\n\ngo 1.22\n",
    # The fake upstream reads the first listed file: a code file, so its candidate goes to verify.
    "docs/readme.md": "# ledger\n\nKeeps a running balance of account entries.\n",
    "balance.go": (
        "package ledger\n\n"
        "// Entry is one posting to an account.\n"
        "type Entry struct {\n\tAccount string\n\tCents   int64\n}\n\n"
        "// Balance sums the postings of one account.\n"
        "func Balance(entries []Entry, account string) int64 {\n"
        "\tvar total int64\n"
        "\tfor i := 1; i < len(entries); i++ {\n"
        "\t\tif entries[i].Account == account {\n\t\t\ttotal += entries[i].Cents\n\t\t}\n\t}\n"
        "\treturn total\n}\n"
    ),
    "store/store.go": (
        "package store\n\n"
        "import \"example.test/ledger\"\n\n"
        "// Store keeps entries in memory.\n"
        "type Store struct{ entries []ledger.Entry }\n\n"
        "// Add appends an entry.\n"
        "func (s *Store) Add(e ledger.Entry) { s.entries = append(s.entries, e) }\n\n"
        "// Total is the balance of account.\n"
        "func (s *Store) Total(account string) int64 { return ledger.Balance(s.entries, account) }\n"
    ),
}


def opencode_binary():
    for candidate in (os.environ.get("CODEYE_TEST_OPENCODE_BIN"), shutil.which("opencode"),
                      str(Path.home() / ".opencode/bin/opencode")):
        if candidate and Path(candidate).is_file() and os.access(candidate, os.X_OK):
            return candidate
    return None


def _ready(path, children, name):
    wait_for(name, lambda: path.exists() and path.read_text().strip(), children, 30)
    return json.loads(path.read_text())


def _key_free(env):
    return {k: v for k, v in env.items() if k not in MODEL_KEY_VARIABLES}


def _ledger(path):
    return [json.loads(line) for line in Path(path).read_text().splitlines() if line.strip()]


def _dumped(dump):
    out = []
    for path in sorted(Path(dump).glob("*.json")):
        payload = json.loads(path.read_bytes())
        out.append({t.get("name") for t in payload.get("tools") or [] if isinstance(t, dict)})
    return out


# The text of a codeye_read_source result (internal/worker/explore/server.go).
SERVED_READ = re.compile(r"path: (\S+)\nevidence_id: (ev_[0-9a-f]{24})\nlines: (\d+)-(\d+)")


def _served_reads(dump):
    """(path, first line) of every read the platform served, from the tool results the dumped requests carry."""
    found = set()

    def walk(v):
        if isinstance(v, str):
            found.update((m.group(1), int(m.group(3))) for m in SERVED_READ.finditer(v))
        elif isinstance(v, dict):
            for x in v.values():
                walk(x)
        elif isinstance(v, list):
            for x in v:
                walk(x)
    for path in sorted(Path(dump).glob("*.json")):
        walk(json.loads(path.read_bytes()))
    return found


def _markdown(cluster, run_id):
    from urllib.request import Request
    req = Request(f"{cluster.origin}/api/v1/runs/{run_id}/report?format=markdown&include_code=true&detail=full", method="GET")
    with cluster.api.client.open(req, timeout=10) as response:
        return response.read().decode()


def service_config(work, opencode, relay_ready):
    """The service configuration of the instance run: agent.model with the relay, direct reading on
    and verify's switched off (docs/REVIEW.md#모델-직접-읽기). No state_dir: the agent reads it as
    the parent of its own state directory, as a service's agents do."""
    path = work / "config.json"
    path.write_text(json.dumps({"schema_version": "0.1", "database": {"mode": "external"}, "agent": {"model": {
        "opencode": opencode, "name": "codeye-gateway/" + MODEL, "relay_file": str(relay_ready), "explore": True,
        "roles": {"verify": {"explore": False}}}}}))
    path.chmod(0o600)
    return path


def _analyse(base, binary, env, source, opencode, go, mode, plan="explore"):
    """One analysis of the project through a fresh fake upstream and relay; returns (report, markdown,
    dumped tool sets, ledger). mode: "flags" (codeye agent --model… --model-explore), "service"
    (--model-instance-config, the way the service starts its agents) or "off" (flags without
    --model-explore)."""
    work = base / mode
    work.mkdir(mode=0o700)
    dump = work / "dump"
    dump.mkdir()
    key_free = _key_free(env)
    procs = []
    try:
        fake_ready = work / "fake.json"
        procs.append(subprocess.Popen([sys.executable, str(Path(__file__).resolve().parent / "fake_model_upstream.py"),
                                       "--ready-file", str(fake_ready), "--tools", plan, "--dump", str(dump)],
                                      env=key_free, stdout=subprocess.DEVNULL, stderr=(work / "fake.log").open("wb")))
        port = _ready(fake_ready, procs, "fake upstream")["port"]
        relay_ready, ledger = work / "relay.json", work / "ledger.jsonl"
        procs.append(subprocess.Popen([sys.executable, str(Path(__file__).resolve().parent / "model_budget_relay.py"),
                                       "--ready-file", str(relay_ready), "--ledger", str(ledger), "--model", MODEL,
                                       "--test-upstream", f"http://127.0.0.1:{port}", "--messages-front"],
                                      env=key_free, stdout=subprocess.DEVNULL, stderr=(work / "relay.log").open("wb")))
        _ready(relay_ready, procs, "relay")

        def agent_args(root_id):
            if mode == "service":
                return ["--model-source-root", root_id, "--go", go,
                        "--model-instance-config", str(service_config(work, opencode, relay_ready))]
            return ["--model-source-root", root_id, "--go", go, "--opencode", opencode, "--model", "codeye-gateway/" + MODEL,
                    "--model-relay-file", str(relay_ready), *(["--model-explore"] if mode == "flags" else [])]

        with Cluster(work, binary, env, source, agent_args=agent_args, agents=1, max_workers=2,
                     label="exploration smoke", agent_path=env["PATH"]) as cluster:
            run_id = cluster.submit("ledger", "ledger")
            run = cluster.wait([run_id], 600)[run_id]
            if run["status"] not in ("completed", "partial"):
                raise RuntimeError(f"직접 읽기 시험 run 상태 {run['status']}")
            report = cluster.report(run_id)
            markdown = _markdown(cluster, run_id)
        # Every reservation settles before the relay stops.
        deadline = time.monotonic() + 30
        while True:
            records = _ledger(ledger)
            if sum(r.get("type") == "reserve" for r in records) == sum(r.get("type") == "settle" for r in records):
                break
            if time.monotonic() > deadline:
                raise RuntimeError("relay 예약이 정산되지 않았습니다")
            time.sleep(0.2)
        return report, markdown, _dumped(dump), records, _served_reads(dump)
    finally:
        for p in reversed(procs):
            p.terminate()
            try:
                p.wait(timeout=10)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait(timeout=5)


def _reserves(ledger, role=None):
    return [r for r in ledger if r.get("type") == "reserve" and (role is None or r.get("role_hint") == role)]


def _served_citation_shown(report, markdown, served, label):
    """A model finding that cites lines a read served shows their text in the JSON and the Markdown, and
    no cited range of a model finding is left without text; returns the number of such citations."""
    assert served, f"{label}: 가짜 upstream 요청에 제공된 읽기 결과가 없음"
    review = [f for f in report["findings"] if f["id"].startswith("review_")]
    assert review, f"{label}: AI 검토 발견이 없음"
    shown = 0
    for f in review:
        for e in f["evidence"]:
            loc = e.get("location") or {}
            if e.get("kind") not in ("code", "document") or not loc:
                continue
            text = (e.get("excerpt") or {}).get("text")
            assert text and "excerpt_omitted" not in e, f"{label}: {f['id']}의 인용 {loc.get('path')}:{loc.get('start_line')}에 원문이 없음 ({e.get('excerpt_omitted')})"
            if (loc["path"], loc["start_line"]) in served:
                first = next(line for line in text.splitlines() if line.strip())
                assert first in markdown, f"{label}: 읽기로 받은 인용의 원문이 Markdown에 없음 ({loc['path']})"
                shown += 1
    assert shown, f"{label}: 읽기로 받은 줄을 인용한 AI 검토 발견이 없음 {sorted(served)}"
    assert "review_evidence_excerpt_missing" not in report["limitations"], f"{label}: 원문 없는 인용 한계가 남음"
    return shown


def _explored(report, markdown, dumped, ledger, served, label):
    """The checks of a run with direct reading on; returns (tool requests, tool turns, report counts)."""
    offered = [names for names in dumped if names]
    assert offered and all(names <= PLATFORM_TOOLS for names in offered), f"{label}: 도구를 선언한 요청 없음 또는 플랫폼 밖 도구 {dumped}"
    reserves = _reserves(ledger)
    turns = [r for r in reserves if r.get("api") == "messages" and r.get("tools")]
    assert turns and any((r.get("turn") or 0) >= 2 for r in turns), f"{label}: 장부에 도구를 선언한 회차나 도구 왕복이 없음"
    assert all(r.get("api") == "messages" for r in reserves), f"{label}: Messages 앞단을 지나지 않은 요청"
    investigate = _reserves(ledger, "investigate")
    assert investigate and all(r.get("tools") for r in investigate), f"{label}: 도구 없이 보낸 조사 요청이 있음"
    block = (report.get("code_review") or {}).get("exploration") or {}
    counts = block.get("run") or {}
    assert counts.get("reads_requested", 0) > 0 and counts.get("reads_served", 0) > 0, f"{label}: 보고서 읽기 수 {counts}"
    assert any(r.get("role") == "investigate" for r in block.get("roles", [])), f"{label}: 조사 역할의 읽기가 없음"
    assert "직접 읽기 호출" in markdown, f"{label}: Markdown 보고서에 직접 읽기 줄이 없음"
    _served_citation_shown(report, markdown, served, label)
    return offered, turns, counts, block


def run(base, root, env, probe_env):
    opencode = opencode_binary()
    if opencode is None:
        print("SKIP(TC-437): 실제 OpenCode가 없어 모델 직접 읽기 제품 경로 시험을 실행하지 않았습니다 "
              "(CODEYE_TEST_OPENCODE_BIN 또는 PATH의 opencode)", flush=True)
        return False
    go = shutil.which("go", path=env.get("PATH"))
    if go is None:
        raise RuntimeError("go 실행 파일이 필요합니다")
    binary = base / "codeye"
    directory = base / "exploration"
    directory.mkdir(mode=0o700)
    source = directory / "source"
    for rel, text in FILES.items():
        path = source / "ledger" / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
    results = {}
    for mode in ("flags", "service", "off"):
        name = "exploration_" + mode
        subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", f"CREATE DATABASE {name}"],
                       env=probe_env, capture_output=True, check=True, timeout=10)
        db_env = dict(env, CODEYE_DATABASE_URL=env["CODEYE_DATABASE_URL"].replace("/postgres?", f"/{name}?"))
        subprocess.run([str(binary), "migrate"], cwd=directory, env=db_env, check=True, capture_output=True, timeout=120)
        results[mode] = _analyse(directory, binary, db_env, source, opencode, go, mode)

    offered, turns, counts, _ = _explored(*results["flags"], "직접 읽기 켬(에이전트 플래그)")
    verify_flags = _reserves(results["flags"][3], "verify")
    assert verify_flags and all(r.get("tools") for r in verify_flags), "직접 읽기 켬(에이전트 플래그): 검증 요청이 없거나 도구 없이 보냄"

    # The service path: agent.model.explore on, roles.verify.explore off.
    s_offered, s_turns, s_counts, s_block = _explored(*results["service"], "직접 읽기 켬(서비스 설정)")
    verify_service = _reserves(results["service"][3], "verify")
    assert verify_service, "직접 읽기 켬(서비스 설정): 검증 요청이 없어 역할별 끔을 확인할 수 없음 " + str(
        [(t["key"], t["status"], t.get("reason")) for t in results["service"][0]["tasks"] if t["key"].startswith("review.verify")])
    assert not any(r.get("tools") for r in verify_service), "직접 읽기 켬(서비스 설정): verify.explore가 꺼졌는데 검증 요청이 도구를 선언함"
    assert {r.get("role") for r in s_block.get("roles", [])} == {"investigate"}, "직접 읽기 켬(서비스 설정): 검증 역할의 직접 읽기가 보고서에 있음"

    report_off, markdown_off, dumped_off, ledger_off, _ = results["off"]
    assert dumped_off and not any(dumped_off), "직접 읽기 끔: 도구를 선언한 요청이 있음"
    reserves_off = _reserves(ledger_off)
    assert reserves_off and not any(r.get("tools") for r in reserves_off), "직접 읽기 끔: 장부에 도구를 선언한 회차가 있음"
    assert all((r.get("turn") or 1) == 1 for r in reserves_off), "직접 읽기 끔: 도구 왕복 회차가 있음"
    assert "exploration" not in (report_off.get("code_review") or {}), "직접 읽기 끔: 보고서에 직접 읽기 수가 있음"
    assert "직접 읽기 호출" not in markdown_off, "직접 읽기 끔: Markdown 보고서에 직접 읽기 줄이 있음"
    print(f"PASS(TC-437): 에이전트 플래그 — 도구 선언 요청 {len(offered)}개, 도구 회차 {len(turns)}개(검증 {len(verify_flags)}개 포함), "
          f"읽기 요청 {counts['reads_requested']}·제공 {counts['reads_served']}; 서비스 설정 — 도구 회차 {len(s_turns)}개, "
          f"읽기 요청 {s_counts['reads_requested']}·제공 {s_counts['reads_served']}, 검증 요청 {len(verify_service)}개 모두 도구 없음; "
          f"끔 — 요청 {len(dumped_off)}개 모두 도구 없음", flush=True)
    print("PASS(TC-455): 읽기로 받은 줄을 인용한 AI 검토 발견이 보고서 JSON과 코드 포함 Markdown에 원문을 보임(두 경로)", flush=True)
    return True

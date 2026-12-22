"""모델 직접 읽기를 제품 경로로 확인하는 시험(TC-437).

scripts/test_postgres.py --instance 가 임시 PostgreSQL 안에서 실행한다. 빌드한 `codeye`의 controller와
`codeye agent`(워커 포함)를 띄우고, 모델은 가짜 upstream(`fake_model_upstream.py --tools explore --dump`)이다.
Messages 앞단을 밝힌 relay 파일이 그 주소를 가리키므로 제품은 `--model-relay-file` 경로로 부른다. 검토 경로는
발췌(`--model-review-path excerpt`, 설정 파일의 `review_path`)로 정한다. 모델 키도 유료 호출도 없다.

1. 에이전트 플래그 경로: `codeye agent --opencode … --model … --model-relay-file … --model-explore`로 작은 Go
   프로젝트를 분석한다. 가짜 upstream이 플랫폼 도구(`codeye_read_source` 등)만 선언한 요청을 받고, 받은 요청에
   도구를 선언한 Messages 회차와 둘째 회차 이상(도구 왕복)이 있으며, 조사와 검증의 모든 요청이 도구를
   선언하고, 게시된 보고서의 AI 코드 검토 절(`code_review.exploration`)과 Markdown 내보내기가 읽기
   요청·제공을 0보다 크게 센다.
2. 서비스 설정 경로: 서비스가 에이전트를 띄우는 대로 `--model-instance-config` 하나만 주고, 설정 파일의
   `agent.model`이 relay 파일·`explore: true`·`roles.verify.explore: false`를 정한다(워커가 시도마다 읽음).
   1과 같은 확인에 더해 검증 요청이 있고 모두 도구를 선언하지 않으며, 보고서의 직접 읽기 역할은 조사뿐이다.
   1과 2에서 가짜 upstream은 조사의 첫 후보가 읽기로 받은 줄을 인용하게 한다. 그 인용을 근거로 가진 AI 검토
   발견은 보고서 JSON(`include_code=true`)에 원문 발췌가 있고, 코드 포함 Markdown(`detail=full`)에 그 원문이
   보인다. AI 검토 발견의 어떤 code·document 근거도 원문 없이 남지 않는다(`excerpt_omitted` 없음, TC-455).
3. 1에서 `--model-explore`만 뺀다. 어떤 요청도 도구를 선언하지 않고, 모든 요청이 첫 회차이며,
   보고서에 `exploration`이 없다.

실제 OpenCode가 필요하다(CODEYE_TEST_OPENCODE_BIN, PATH의 opencode, ~/.opencode/bin/opencode 순서).
없으면 이유를 밝힌 SKIP 줄을 출력하고 이 시험만 건너뛴다(통과로 세지 않는다).
"""
from contextlib import ExitStack
import json
from pathlib import Path
import re
import secrets
import shutil
import socket
import subprocess
import sys
import time
from urllib.error import URLError
from urllib.request import Request

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_model_upstream as fake  # noqa: E402
from instance_model_smoke import opencode_binary  # noqa: E402
from node_smoke import Session, service, wait_for  # noqa: E402

MODEL = "claude-sonnet-5-5"
# Environment variables that may hold a model key: no process of this smoke gets them.
MODEL_KEY_VARIABLES = ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "CLAUDE_API_KEY")
TERMINAL = {"completed", "partial", "failed", "cancelled", "recovery_required"}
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


def _ready(path, children, name):
    wait_for(name, lambda: path.exists() and path.read_text().strip(), children, 30)
    return json.loads(path.read_text())


def _key_free(env):
    return {k: v for k, v in env.items() if k not in MODEL_KEY_VARIABLES}


def _dumped(dump):
    """The requests the fake upstream received, in order: the review role, the tools offered, whether it came
    to the Messages API, and which turn of its call it is (each earlier turn is one assistant message)."""
    out = []
    for path in sorted(Path(dump).glob("*.json")):
        payload = json.loads(path.read_bytes())
        headers = json.loads(path.with_suffix(".headers").read_bytes())
        out.append({"role": fake.read_prompt(payload)[0], "tools": set(fake.offered_tools(payload)),
                    "messages": "anthropic-version" in headers,
                    "turn": 1 + sum(m.get("role") == "assistant" for m in payload.get("messages") or [])})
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
    req = Request(f"{cluster.origin}/api/v1/runs/{run_id}/report?format=markdown&include_code=true&detail=full", method="GET")
    with cluster.api.client.open(req, timeout=10) as response:
        return response.read().decode()


class Cluster:
    """A real controller plus one enrolled agent over one approved local source root.

    agent_args(root_id) returns the extra agent arguments (tools, model settings).
    The agent runs with PATH and LANG only.
    """

    def __init__(self, base, binary, env, source, agent_args):
        self.binary, self.env, self.source, self.agent_args = binary, _key_free(env), source, agent_args
        self.work = base / "cluster"
        self.stack = ExitStack()
        self.children = []

    def cli(self, *args):
        r = subprocess.run([self.binary, *args], cwd=self.work, env=self.env, capture_output=True, timeout=30)
        if r.returncode:
            raise RuntimeError(f"운영 명령 실패 {args[0]} ({r.returncode}): {r.stderr.decode(errors='replace')[-300:]}")
        return r.stdout

    def __enter__(self):
        self.work.mkdir(mode=0o700)
        (self.work / "web").mkdir()  # the API is enough here
        try:
            self._start()
        except BaseException:
            self.stack.close()
            raise
        return self

    def _start(self):
        user = json.loads(self.cli("user", "create", "--name", "reader"))["id"]
        self.root_id = json.loads(self.cli("source-root", "add", "--label", "exploration smoke", "--path", self.source))["id"]
        self.cli("source-root", "grant", "--root", self.root_id, "--user", user)
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        self.origin = f"http://127.0.0.1:{port}"
        self.api = Session(self.origin)

        def ready():
            try:
                return self.api.request("GET", "ready")
            except URLError:
                return None

        self.children.append(self.stack.enter_context(service(
            [self.binary, "serve", "--listen", f"127.0.0.1:{port}", "--web-dir", self.work / "web",
             "--artifact-dir", self.work / "artifacts", "--reconcile-interval", "1s"],
            self.work, self.env, self.work / "control.log")))
        wait_for("controller API", ready, self.children)
        link = self.work / "launch"
        self.cli("login-link", "--user", user, "--output", link, "--origin", self.origin)
        self.api.csrf = self.api.request(
            "POST", "session", {"launch_token": link.read_text().strip().split("#launch=", 1)[1]})["csrf_token"]
        link.unlink()
        token = self.work / "agent.enroll"
        self.cli("node", "token", "create", "--pool", "default", "--source-root", self.root_id, "--output", token)
        self.children.append(self.stack.enter_context(service(
            [self.binary, "agent", "--controller", self.origin, "--state-dir", self.work / "agent", "--name", "reader-1",
             "--enroll-token-file", token, "--source-root", f"{self.root_id}={self.source}",
             "--autoscale", "--max-workers", "2", *(str(a) for a in self.agent_args(self.root_id))],
            self.work, {"PATH": self.env["PATH"], "LANG": "C.UTF-8"}, self.work / "agent.log")))
        self.cli("pool", "set", "--name", "default", "--min-workers", "0", "--max-workers", "2", "--idle-timeout-seconds", "3",
                 "--scale-up-cooldown-seconds", "0", "--scale-down-cooldown-seconds", "0")

    def __exit__(self, *exc):
        self.stack.close()
        return False

    def analyse(self, name, rel, timeout):
        """Create the project, run it to the end and return the run."""
        project = self.api.request("POST", "projects", {
            "name": name, "source": {"kind": "local", "source_root_id": self.root_id, "relative_path": rel}})
        run_id = self.api.enqueue(project["id"])
        deadline = time.monotonic() + timeout
        while True:
            if any(p.poll() is not None for p in self.children):
                raise RuntimeError("controller 또는 agent가 종료됐습니다")
            run = self.api.request("GET", "runs/" + run_id)
            if run["status"] in TERMINAL:
                return run
            if time.monotonic() > deadline:
                raise TimeoutError(f"run did not finish in {timeout}s")
            time.sleep(1)


def relay_file(work, port):
    """A relay descriptor that declares the Messages front and names the fake upstream itself."""
    path = work / "relay.json"
    path.write_text(json.dumps({"base_url": f"http://127.0.0.1:{port}/v1", "token": secrets.token_hex(32), "model": MODEL,
                                "tool_round_trips": "messages"}))
    path.chmod(0o600)
    return path


def service_config(work, opencode, relay):
    """The service configuration of the instance run: agent.model with the relay file, direct reading on
    and verify's switched off (docs/REVIEW.md#모델-직접-읽기). No state_dir: the agent reads it as
    the parent of its own state directory, as a service's agents do."""
    path = work / "config.json"
    path.write_text(json.dumps({"schema_version": "0.1", "database": {"mode": "external"}, "agent": {"model": {
        "opencode": opencode, "name": "codeye-gateway/" + MODEL, "relay_file": str(relay), "review_path": "excerpt", "explore": True,
        "roles": {"verify": {"explore": False}}}}}))
    path.chmod(0o600)
    return path


def _analyse(base, binary, env, source, opencode, go, mode):
    """One analysis of the project through a fresh fake upstream; returns (report, markdown, the
    requests it received, the reads they carry). mode: "flags" (codeye agent --model… --model-explore),
    "service" (--model-instance-config, the way the service starts its agents) or "off" (flags without
    --model-explore)."""
    work = base / mode
    work.mkdir(mode=0o700)
    dump = work / "dump"
    dump.mkdir()
    ready = work / "fake.json"
    upstream = subprocess.Popen([sys.executable, str(Path(__file__).resolve().parent / "fake_model_upstream.py"),
                                 "--ready-file", str(ready), "--tools", "explore", "--dump", str(dump)],
                                env=_key_free(env), stdout=subprocess.DEVNULL, stderr=(work / "fake.log").open("wb"))
    try:
        relay = relay_file(work, _ready(ready, [upstream], "fake upstream")["port"])

        def agent_args(root_id):
            if mode == "service":
                return ["--model-source-root", root_id, "--go", go, "--model-instance-config", service_config(work, opencode, relay)]
            return ["--model-source-root", root_id, "--go", go, "--opencode", opencode, "--model", "codeye-gateway/" + MODEL,
                    "--model-relay-file", relay, "--model-review-path", "excerpt", *(["--model-explore"] if mode == "flags" else [])]

        with Cluster(work, binary, env, source, agent_args) as cluster:
            run = cluster.analyse("ledger", "ledger", 600)
            if run["status"] not in ("completed", "partial"):
                raise RuntimeError(f"직접 읽기 시험 run 상태 {run['status']}")
            report = cluster.api.request("GET", f"runs/{run['id']}/report?format=json&include_code=true")
            markdown = _markdown(cluster, run["id"])
        return report, markdown, _dumped(dump), _served_reads(dump)
    finally:
        upstream.terminate()
        try:
            upstream.wait(timeout=10)
        except subprocess.TimeoutExpired:
            upstream.kill()
            upstream.wait(timeout=5)


def _of(requests, role):
    return [r for r in requests if r["role"] == role]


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


def _explored(report, markdown, requests, served, label):
    """The checks of a run with direct reading on; returns (tool requests, report counts, report block)."""
    offered = [r for r in requests if r["tools"]]
    assert offered and all(r["tools"] <= PLATFORM_TOOLS for r in offered), f"{label}: 도구를 선언한 요청 없음 또는 플랫폼 밖 도구 {requests}"
    assert any(r["turn"] >= 2 for r in offered), f"{label}: 도구 왕복이 없음"
    assert all(r["messages"] for r in requests), f"{label}: Messages 앞단으로 오지 않은 요청"
    investigate = _of(requests, "investigate")
    assert investigate and all(r["tools"] for r in investigate), f"{label}: 도구 없이 보낸 조사 요청이 있음"
    block = (report.get("code_review") or {}).get("exploration") or {}
    counts = block.get("run") or {}
    assert counts.get("reads_requested", 0) > 0 and counts.get("reads_served", 0) > 0, f"{label}: 보고서 읽기 수 {counts}"
    assert any(r.get("role") == "investigate" for r in block.get("roles", [])), f"{label}: 조사 역할의 읽기가 없음"
    assert "직접 읽기 호출" in markdown, f"{label}: Markdown 보고서에 직접 읽기 줄이 없음"
    _served_citation_shown(report, markdown, served, label)
    return offered, counts, block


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

    offered, counts, _ = _explored(*results["flags"], "직접 읽기 켬(에이전트 플래그)")
    verify_flags = _of(results["flags"][2], "verify")
    assert verify_flags and all(r["tools"] for r in verify_flags), "직접 읽기 켬(에이전트 플래그): 검증 요청이 없거나 도구 없이 보냄"

    # The service path: agent.model.explore on, roles.verify.explore off.
    s_offered, s_counts, s_block = _explored(*results["service"], "직접 읽기 켬(서비스 설정)")
    verify_service = _of(results["service"][2], "verify")
    assert verify_service, "직접 읽기 켬(서비스 설정): 검증 요청이 없어 역할별 끔을 확인할 수 없음 " + str(
        [(t["key"], t["status"], t.get("reason")) for t in results["service"][0]["tasks"] if t["key"].startswith("review.verify")])
    assert not any(r["tools"] for r in verify_service), "직접 읽기 켬(서비스 설정): verify.explore가 꺼졌는데 검증 요청이 도구를 선언함"
    assert {r.get("role") for r in s_block.get("roles", [])} == {"investigate"}, "직접 읽기 켬(서비스 설정): 검증 역할의 직접 읽기가 보고서에 있음"

    report_off, markdown_off, requests_off, _ = results["off"]
    assert requests_off and not any(r["tools"] for r in requests_off), "직접 읽기 끔: 요청이 없거나 도구를 선언한 요청이 있음"
    assert all(r["turn"] == 1 for r in requests_off), "직접 읽기 끔: 도구 왕복 회차가 있음"
    assert "exploration" not in (report_off.get("code_review") or {}), "직접 읽기 끔: 보고서에 직접 읽기 수가 있음"
    assert "직접 읽기 호출" not in markdown_off, "직접 읽기 끔: Markdown 보고서에 직접 읽기 줄이 있음"
    print(f"PASS(TC-437): 에이전트 플래그 — 도구 선언 요청 {len(offered)}개(검증 {len(verify_flags)}개 포함), "
          f"읽기 요청 {counts['reads_requested']}·제공 {counts['reads_served']}; 서비스 설정 — 도구 선언 요청 {len(s_offered)}개, "
          f"읽기 요청 {s_counts['reads_requested']}·제공 {s_counts['reads_served']}, 검증 요청 {len(verify_service)}개 모두 도구 없음; "
          f"끔 — 요청 {len(requests_off)}개 모두 도구 없음", flush=True)
    print("PASS(TC-455): 읽기로 받은 줄을 인용한 AI 검토 발견이 보고서 JSON과 코드 포함 Markdown에 원문을 보임(두 경로)", flush=True)
    return True

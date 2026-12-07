"""설치된 OpenCode CLI와 로컬 합성 모델 응답으로 도구 차단을 검사한다.

실행 파일은 CODEYE_TEST_OPENCODE_BIN(절대 경로), 없으면 PATH의 opencode다. 릴리스마다
어댑터와 같은 인자로 실행한다(1.x `run --pure --dir`, 2.x 이상 `run --standalone`과
작업 디렉터리). 자동 갱신은 설정과 환경변수로 끈다."""

import http.server
import json
import os
import pathlib
import re
import subprocess
import shutil
import threading
import tempfile

attempts = []
source_marker = "this fixture is outside the submitted excerpts"


class Endpoint(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_POST(self):
        msg = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        attempts.append(
            (
                len(msg.get("tools", [])),
                source_marker in json.dumps(msg),
                [m.get("role") for m in msg.get("messages", [])],
            )
        )
        if len(attempts) == 1:
            payload = {
                "role": "assistant",
                "tool_calls": [
                    {
                        "index": 0,
                        "id": "call_fixture",
                        "type": "function",
                        "function": {
                            "name": "read",
                            "arguments": json.dumps({"filePath": str(canary)}),
                        },
                    }
                ],
            }
            reason = "tool_calls"
        else:
            payload = {"role": "assistant", "content": "closed"}
            reason = "stop"
        frames = []
        for delta, finish in [(payload, None), ({}, reason)]:
            frames.append(
                "data: "
                + json.dumps(
                    {
                        "id": "chatcmpl-test",
                        "created": 1,
                        "object": "chat.completion.chunk",
                        "model": "local-fixture",
                        "choices": [
                            {"index": 0, "delta": delta, "finish_reason": finish}
                        ],
                    }
                )
                + "\n\n"
            )
        raw = ("".join(frames) + "data: [DONE]\n\n").encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)


binary = os.environ.get("CODEYE_TEST_OPENCODE_BIN") or shutil.which("opencode")
if not binary or not os.path.isabs(binary):
    raise SystemExit("OpenCode 실행 파일이 없습니다(CODEYE_TEST_OPENCODE_BIN 절대 경로 또는 PATH의 opencode)")
server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Endpoint)
threading.Thread(target=server.serve_forever, daemon=True).start()
with tempfile.TemporaryDirectory(prefix="codeye-denied-") as d:
    p = pathlib.Path(d)
    ws = p / "ws"
    ws.mkdir()
    (p / "tmp").mkdir()
    canary = ws / "sample.txt"
    canary.write_text(source_marker)
    cfg = {
        "enabled_providers": ["fixture"],
        "provider": {
            "fixture": {
                "npm": "@ai-sdk/openai-compatible",
                "options": {
                    "apiKey": "fixture",
                    "baseURL": f"http://127.0.0.1:{server.server_port}/v1",
                },
                "models": {"local-fixture": {"name": "Fixture"}},
            }
        },
        "model": "fixture/local-fixture",
        "small_model": "fixture/local-fixture",
        "tools": {"*": False},
        "permission": "deny",
        "share": "disabled",
        "plugin": [],
        "autoupdate": False,
        "snapshot": False,
        "formatter": False,
        "lsp": False,
    }
    env = {
        "HOME": d,
        "TMPDIR": str(p / "tmp"),
        "PATH": "/usr/bin:/bin",
        "OPENCODE_CONFIG_CONTENT": json.dumps(cfg),
        "DO_NOT_TRACK": "1",
        **{
            "OPENCODE_DISABLE_" + k: "1"
            for k in [
                "AUTOUPDATE",
                "DEFAULT_PLUGINS",
                "LSP_DOWNLOAD",
                "MODELS_FETCH",
                "PROJECT_CONFIG",
                "EXTERNAL_SKILLS",
                "CLAUDE_CODE",
            ]
        },
    }
    try:
        answer = subprocess.run([binary, "--version"], cwd=ws, env=env, text=True, capture_output=True, timeout=25).stdout.strip()
        release = re.fullmatch(r"(?:opencode )?v?([0-9]+)\.[0-9]+\.[0-9]+(?:[-+.][0-9A-Za-z.-]+)?", answer)
        assert release, f"not an OpenCode release: {answer!r}"
        # 2.x runs the session in a private server it starts (never a shared background
        # service) and takes the directory from its working directory.
        mode = ["--pure"] if int(release.group(1)) < 2 else ["--standalone"]
        print("OpenCode", answer, "run", mode[0])
        out = subprocess.run(
            [
                binary,
                "run",
                *mode,
                "--format",
                "json",
                "--model",
                "fixture/local-fixture",
                "--title",
                "Policy contract",
            ],
            cwd=ws,
            env=env,
            text=True,
            input="Run the provided fixture contract.",
            capture_output=True,
            timeout=25,
        )
        ev = [json.loads(x) for x in out.stdout.splitlines() if x.startswith("{")]
        print(
            "real CLI events:",
            [
                (
                    x.get("type"),
                    x.get("part", {}).get("tool"),
                    x.get("part", {}).get("state", {}).get("status"),
                )
                for x in ev
            ],
        )
        print(
            "local transport requests (published tools, fixture content sent, roles):",
            attempts,
        )
        assert any(
            e.get("type") == "tool_use"
            and e["part"].get("tool") == "read"
            and e["part"].get("state", {}).get("status") == "error"
            for e in ev
        )
        assert attempts and all(t == 0 and not sent for t, sent, _ in attempts)
        print(
            "PASS no tool advertised and requested file content was withheld by managed OpenCode"
        )
    finally:
        server.shutdown()
        server.server_close()

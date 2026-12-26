"""실제 임시 DB와 codeye serve를 사용하는 브라우저 smoke. test_postgres.py에서 호출."""
import json
import os
from pathlib import Path
import secrets
import socket
import signal
import subprocess
import time
import urllib.request


def stubbed_screens(root: Path, env: dict):
    # Only these tests have independent pages and made-up API responses.
    # Split by test within each file. Each batch keeps the normal suite
    # timeout and at most two browsers, even on a host with many cores.
    failed = []
    for spec, count in (("screens.spec.ts", 3), ("staged.spec.ts", 2)):
        for index in range(1, count + 1):
            shard = f"{index}/{count}"
            result = subprocess.run(["npm", "run", "test:e2e", "--", spec, "--fully-parallel",
                                     "--workers=2", f"--shard={shard}"],
                                    cwd=root / "web", env=env, timeout=120)
            if result.returncode:
                failed.append(f"{spec} {shard} (exit {result.returncode})")
    if failed:
        raise RuntimeError("브라우저 시험 실패 " + ", ".join(failed))


def run(base: Path, root: Path, env: dict):
    binary = base / "codeye"
    stubbed_screens(root, env)
    # The saved HTML report opened from disk (TC-1087, TC-1088): the Go test writes the four exports
    # of examples/report.json, the browser checks width, markers and printing. No service is needed.
    exports = base / "exports"
    exports.mkdir()
    subprocess.run(["go", "test", "./internal/report", "-run", "^TestExportedHTMLExampleFiles$", "-count=1"],
                   cwd=root, env=dict(env, CODEYE_EXPORT_HTML_DIR=str(exports)), check=True, timeout=300)
    subprocess.run(["npm", "run", "test:e2e", "--", "exportLayout.spec.ts"],
                   cwd=root / "web", env=dict(env, CODEYE_TEST_EXPORT_DIR=str(exports)), check=True, timeout=120)

    def cli(*args):
        result = subprocess.run([str(binary), *args], cwd=root, env=env, capture_output=True, timeout=20)
        if result.returncode != 0:
            raise RuntimeError("브라우저 fixture CLI 준비 실패: " + args[0])
        return result.stdout.decode()

    user = json.loads(cli("user", "create", "--name", "Browser fixture"))["id"]
    source = base / "source"
    source.mkdir()
    (source / "README.md").write_text("browser source fixture\n")
    # An administrator with a password for the sign-in form; the password exists only in this 0600 file.
    admin_password = base / "admin-password"
    admin_password.write_text("browser-admin-" + secrets.token_urlsafe(18) + "\n")
    admin_password.chmod(0o600)
    cli("user", "create", "--username", "browser-admin", "--admin", "--name", "Browser admin",
        "--password-file", str(admin_password))
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    origin = f"http://127.0.0.1:{port}"
    link = base / "login-link"
    cli("login-link", "--user", user, "--output", str(link), "--origin", origin)
    with (base / "http.log").open("w+") as log:
        server = subprocess.Popen([str(binary), "serve", "--listen", f"127.0.0.1:{port}",
                                   "--web-dir", str(root / "web/dist")], cwd=root, env=env,
                                  stdout=log, stderr=log)
        try:
            for _ in range(100):
                if server.poll() is not None:
                    raise RuntimeError("브라우저 fixture 서버 시작 실패")
                try:
                    with urllib.request.urlopen(origin + "/api/v1/ready", timeout=1) as response:
                        if response.status == 200:
                            break
                except OSError:
                    time.sleep(0.1)
            else:
                raise RuntimeError("브라우저 fixture 서버 준비 시간 초과")
            browser_env = dict(env, CODEYE_TEST_BASE_URL=origin, CODEYE_TEST_LOGIN_FILE=str(link), CODEYE_TEST_SOURCE_PATH=str(source),
                               CODEYE_TEST_ADMIN_USERNAME="browser-admin", CODEYE_TEST_ADMIN_PASSWORD_FILE=str(admin_password))
            subprocess.run(["npm", "run", "test:e2e", "--", "control.spec.ts", "password.spec.ts"],
                           cwd=root / "web", env=browser_env, check=True, timeout=180)
            log.flush()
            text = (base / "http.log").read_text()
            token = link.read_text().strip().split("#launch=", 1)[1]
            assert token not in text and env["CODEYE_DATABASE_URL"] not in text, "HTTP 로그 credential 노출"
            assert admin_password.read_text().strip() not in text, "HTTP 로그 비밀번호 노출"
            assert "newcomer-browser-password-42" not in text, "HTTP 로그 비밀번호 노출"
            assert "example-signup-password-42" not in text, "HTTP 로그 가입 비밀번호 노출"
            assert (source / "README.md").read_text() == "browser source fixture\n", "원본 fixture 변경"
        finally:
            server.send_signal(signal.SIGINT)
            try:
                server.wait(timeout=15)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait(timeout=5)



def published_report(root, env, origin, login, project, run_id):
    browser_env = dict(env, CODEYE_TEST_BASE_URL=origin, CODEYE_TEST_REPORT_LOGIN=str(login),
                       CODEYE_TEST_REPORT_PROJECT=project, CODEYE_TEST_REPORT_ID=run_id)
    subprocess.run(["npm", "run", "test:e2e", "--", "report.spec.ts"],
                   cwd=root / "web", env=browser_env, check=True, timeout=120)


# The actions of one finding card on a real published report: its link, its judgement.
def finding_actions(root, env, origin, login, project_id, run_id, finding_id, revision):
    browser_env = dict(env, CODEYE_TEST_BASE_URL=origin, CODEYE_TEST_FINDING_LOGIN=str(login),
                       CODEYE_TEST_FINDING_PROJECT=project_id, CODEYE_TEST_FINDING_RUN=run_id,
                       CODEYE_TEST_FINDING_ID=finding_id, CODEYE_TEST_FINDING_REVISION=str(revision))
    subprocess.run(["npm", "run", "test:e2e", "--", "finding-actions.spec.ts"],
                   cwd=root / "web", env=browser_env, check=True, timeout=120)


def project_trend(root, env, origin, login, project_id, runs):
    """TC-473 in a real browser: the trend tab of the project whose three go vet runs the smoke
    compared; runs are oldest first and the numbers were checked against the trend API."""
    browser_env = dict(env, CODEYE_TEST_BASE_URL=origin, CODEYE_TEST_TREND_LOGIN=str(login),
                       CODEYE_TEST_TREND_PROJECT=project_id, CODEYE_TEST_TREND_RUNS=",".join(runs))
    subprocess.run(["npm", "run", "test:e2e", "--", "trend.spec.ts"],
                   cwd=root / "web", env=browser_env, check=True, timeout=120)

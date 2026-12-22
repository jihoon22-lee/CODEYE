"""모의 단계 모델로 pull request를 열세 단계로 분석하는 시험(TC-1773).

scripts/test_postgres.py --stages-pull-request 가 임시 PostgreSQL 안에서 실행한다. 저장소는 시험 디렉터리의 거울이고
GitHub는 가짜 서버(scripts/fake_github.py)다. 진짜 GitHub는 부르지 않는다. OpenCode는 실제 2.x이고, 모델은
stage_smoke.py와 같은 가짜 upstream이다. 결과의 내용은 분석의 질에 대해 아무것도 말하지 않는다.

기준 브랜치와 머리의 다른 점은 셋이다. notes.py에서 제목을 화면에 넣는 줄, README의 마지막 문장, 지운 파일 하나.

1. 저장된 목록이 없는 프로젝트의 pull request 하나를 분석한다. 점검 목록은 모델이 만들고 저장하지 않는다. 구현 확인은 바뀐
   것과 관련된 약속만 본다. 바뀐 줄에서 먼 문제는 "이 PR의 변경 밖"에 있다. 결과 댓글 하나와 바뀐 줄의 줄 댓글이 달린다.
2. 기준 브랜치 전체를 분석해 점검 목록을 저장한다.
3. 포크에서 온 pull request를 분석한다. 저장된 목록에서 바뀐 파일과 관련된 항목만 쓰고 목록을 만드는 데 모델을 부르지 않는다.
   저장소의 코드를 실행하지 않아 빌드·테스트·앱·부하 단계는 까닭과 할 일을 적은 못 함이다. 저장된 목록은 그대로다.

실제 OpenCode 2.x가 없으면 SKIP 줄을 찍고 건너뛴다(통과로 세지 않는다).
"""
import json
import os
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_stage_model as mock  # noqa: E402
from bundle_checks.common import make_validators  # noqa: E402
from bundle_checks.report import check_analysis_report, check_report  # noqa: E402
from exploration_smoke import opencode_binary  # noqa: E402
from fake_github import FakeGitHub  # noqa: E402
from instance_model_smoke import KEY, fake_upstream, opencode_major  # noqa: E402
from instance_smoke import Session, free_port, git, git_env, pull_files, wait_for  # noqa: E402
from stage_smoke import NEEDS_COMMANDS, stage_records  # noqa: E402

REPOSITORY = "acme/notes"
# The base has the same lines as the head at the same numbers, so the mock's places hold for both.
BASE = {**mock.PROJECT,
        "notes.py": mock.PROJECT["notes.py"].replace('n["title"] + "</li>"', 'n["title"].replace("<", "&lt;") + "</li>"'),
        "README.md": mock.PROJECT["README.md"].replace(" 메모는 다시 시작해도 남는다.", ""),
        "export.py": '"""메모를 내보내는 명령."""\n'}
SHOWN = mock.place("notes.py", "<li>")
RELATED = ["export-notes", "keep-notes"]  # the promises that name notes.py or stand on the changed line of README.md


def repository(directory):
    """The mirror a node fetches from, with the head of two pull requests; the working copy is on the head."""
    work = directory / "work"
    mock.write_project(work, BASE)
    git(work, "init", "-q", "-b", "main")
    git(work, "add", "-A")
    git(work, "commit", "-q", "-m", "base")
    base = git(work, "rev-parse", "HEAD")
    git(work, "checkout", "-q", "-b", "feature")
    mock.write_project(work)
    (work / "export.py").unlink()
    git(work, "add", "-A")
    git(work, "commit", "-q", "-m", "change")
    head = git(work, "rev-parse", "HEAD")
    mirror = directory / "mirror"
    target = mirror / "github.com" / (REPOSITORY + ".git")
    target.parent.mkdir(parents=True)
    subprocess.run(["git", "clone", "-q", "--bare", "--branch", "main", str(work), str(target)], env=git_env(), check=True, capture_output=True, timeout=30)
    for number in (7, 8):
        git(work, "push", "-q", str(target), f"{head}:refs/pull/{number}/head")
    return work, mirror, base, head


def analysed(session, state, run_id, source):
    """The finished run's view, report and stage records; the report holds to its form."""
    view = session.finished(run_id, timeout=900)
    assert view["status"] in ("completed", "partial") and view["report"], json.dumps(view, ensure_ascii=False)[:3000]
    report = session.request("GET", f"runs/{run_id}/report?include_code=true")
    make_validators()["report.schema.json"].validate(report)
    check_report(report, source)
    check_analysis_report(report)
    return view, report, stage_records(state, report)[0]


def problems(report, field):
    """The problem ids of a list of the four items."""
    names = {f["id"]: f["problem"]["id"] for f in report["findings"] if "problem" in f}
    results = report["analysis"]["results"]
    return sorted(names[i] for item in ("error", "vulnerability", "doc_gap", "improvement") for i in results[item].get(field) or [])


def posted(session, run_id):
    def probe():
        comment = session.request("GET", f"runs/{run_id}")["pull_request"]["comment"]
        return comment if comment["state"] == "posted" and (comment.get("inline") or {}).get("state") not in (None, "pending") else None
    return wait_for(f"run {run_id} 댓글 게시", probe, 120)


def check_pull_request(session, state, fake, run_id, project, work, head):
    """The first pull request: made without a saved list. Whether commands could run here."""
    view, report, records = analysed(session, state, run_id, work)
    assert report["inputs"]["commit_sha"] == head and report["pull_request"]["head_analyzed"], report["inputs"]
    assert list(sorted(records, key=lambda s: records[s]["order"])) == [f.__name__ for f in mock.STAGES], sorted(records)
    for name, record in records.items():
        assert record["change"]["files"] == 3 and record["change"]["merge_base"], (name, record.get("change"))
    # The secret check of the files as they were, without which no removed line reaches a model.
    assert records["environment"]["change"].get("base_scan") or shutil.which("gitleaks") is None, records["environment"]["change"]
    ran = not records["build"].get("condition")

    # The change picks what the stages look at; nothing of it is saved.
    assert [c["promise_id"] for c in records["conformance"]["result"]["checks"]] == RELATED, records["conformance"]["result"]["checks"]
    counts = report["analysis"]["results"]["doc_gap"]["promises"]
    # A promise a problem breaks stays in sight; the one nothing of the change concerns is only counted.
    assert [p["id"] for p in report["analysis"]["promises"]] == ["reject-empty-title", *RELATED] and counts["outside_change"] == 1, counts
    saved = session.request("GET", f"projects/{project}/checklist")
    assert saved["revision"] == 0 and not saved["items"], saved

    # A problem away from the changed lines is kept, apart from the pull request's own.
    outside, own = problems(report, "outside_finding_ids"), problems(report, "finding_ids")
    assert outside == ["review-add-note-length"], (outside, own)
    assert "review-title-into-page-script" in own and problems(report, "wrong_finding_ids") == ["review-list-notes-order"], own
    text, _ = session.request("GET", f"runs/{run_id}/report?format=markdown&include_code=true", raw=True)
    assert "이 PR의 변경 밖" in text.decode(), text.decode()[:2000]

    # One result comment made of the items, and a line comment on the changed line alone.
    comment = posted(session, run_id)
    [result] = fake.comment_list(REPOSITORY, 7)
    for want in (head, "에러", "이 PR의 변경 밖", "모의: 제목의 태그가 화면에서 실행된다"):
        assert want in result["body"], (want, result["body"])
    assert comment["inline"]["state"] == "posted", comment
    [review] = fake.review_list(REPOSITORY, 7)
    assert [f"{c['path']}:{c['line']}" for c in review["comments"]] == [SHOWN], review
    return ran, view, result["body"]


def check_fork(session, state, fake, run_id, project, work, saved):
    """The pull request from a fork: the saved list narrowed to the change, and no code of the fork is run."""
    _, report, records = analysed(session, state, run_id, work)
    listed = records["checklist"]
    assert listed["condition"] == "stage_checklist_from_change" and not listed["conversations"], listed
    ids = [x["id"] for x in listed["result"]["items"]]
    # Every item of the saved list but the command in the folder the pull request leaves alone.
    assert ids == [x["id"] for x in saved["items"] if x["id"] != "count-command"] and len(ids) == 4, ids
    for name in NEEDS_COMMANDS:
        result = records[name]["result"]
        assert result["status"] == "not_done" and result["reason"] and result["unblock"] and not records[name]["commands"], (name, result)
    assert not report["analysis"]["commands"], report["analysis"]["commands"]
    assert session.request("GET", f"projects/{project}/checklist") == saved, "포크의 분석이 저장된 목록을 바꿈"
    posted(session, run_id)
    [result] = fake.comment_list(REPOSITORY, 8)
    assert "못 한 단계" in result["body"], result["body"]


def run(base, root, env, probe_env):
    """Whether the smoke ran (False: no OpenCode 2.x)."""
    opencode = opencode_binary()
    directory = base / "stages-pull-request"
    directory.mkdir(mode=0o700)
    if opencode is None or opencode_major(opencode, directory) != 2:
        print("SKIP: pull request의 단계 분석 smoke(TC-1773): OpenCode 2.x가 없습니다(CODEYE_TEST_OPENCODE_BIN)")
        return False
    subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE stage_pull_request"], env=probe_env, capture_output=True, check=True, timeout=10)
    binary = directory / "codeye"
    subprocess.run(["go", "build", "-tags", "codeye_fixture", "-o", str(binary), "./cmd/codeye"], cwd=root, env=env, check=True, timeout=300)
    work, mirror, base_sha, head = repository(directory)
    token = "gh" + "p_smoke" + os.urandom(12).hex()
    fake = FakeGitHub(token, "codeye-bot", reviews=True)
    files = pull_files(work, base_sha, head)
    fake.add_pull(REPOSITORY, 7, base_sha=base_sha, head_sha=head, files=files, title="Show the title as it is")
    fake.add_pull(REPOSITORY, 8, base_sha=base_sha, head_sha=head, files=files, head_repo="someone/notes", title="The same, from a fork")
    (directory / "gh-config").mkdir(mode=0o700)
    dropped = ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENCODE_API_KEY", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN")
    run_env = {k: v for k, v in env.items() if k not in dropped}
    run_env.update(CODEYE_DATABASE_URL=env["CODEYE_DATABASE_URL"].replace("/postgres?", "/stage_pull_request?"), GH_CONFIG_DIR=str(directory / "gh-config"),
                   CODEYE_TEST_GIT_MIRROR=str(mirror), CODEYE_TEST_GITHUB_API=fake.url, CODEYE_TEST_PLATFORM_TOKEN=token)

    def cli(*args, timeout=200):
        result = subprocess.run([str(binary), *map(str, args)], cwd=directory, env=run_env, capture_output=True, text=True, timeout=timeout)
        assert result.returncode == 0, f"{args[0]}: {(result.stdout + result.stderr)[-3000:]}"

    state, port = directory / "state", free_port()
    model, model_port = fake_upstream(root, directory, "fake-stages", "normal", "--stages")
    config = directory / "config.json"
    config.write_text(json.dumps({
        "schema_version": "0.1", "state_dir": str(state), "listen": f"127.0.0.1:{port}", "database": {"mode": "external"},
        "git_hosts": ["github.com"], "github": {"token_env": {"github.com": "CODEYE_TEST_PLATFORM_TOKEN"}},
        "agent": {"go": shutil.which("go"), "git": shutil.which("git"), "max_workers": 1, "model": {"opencode": opencode}}}))
    config.chmod(0o600)
    (state / "secrets").mkdir(parents=True, mode=0o700)
    secret = state / "secrets/model.json"
    secret.write_text(json.dumps({"schema_version": "0.1", "provider": "openai", "api_key": KEY, "base_url": f"http://127.0.0.1:{model_port}/v1"}) + "\n")
    secret.chmod(0o600)
    try:
        cli("migrate")
        cli("start", "--config", config)
        session = Session(state, f"http://127.0.0.1:{port}")
        provider = next(p["id"] for p in session.request("GET", "providers")["items"] if p["host"] == "github.com")
        project = session.request("POST", "projects", {"name": "notes", "source": {"kind": "git", "provider_id": provider, "repository_url": "https://github.com/" + REPOSITORY},
                                  "analysis": {"send_source_to_model": True, "fetch_dependencies": False, "run_build_scripts": True, "comment_on_pull_request": True}})["id"]

        def enqueue(**more):
            body = {"profile": "stages", "source_policy": "latest_at_acquire", "scope": {"kind": "full"}, **more}
            return session.request("POST", f"projects/{project}/runs", body, {"Idempotency-Key": str(uuid4())})["id"]

        started = time.monotonic()
        ran, view, body = check_pull_request(session, state, fake, enqueue(pull_request={"number": 7}), project, work, head)
        took = time.monotonic() - started
        whole = session.finished(enqueue(), timeout=900)
        assert whole["report"], whole
        saved = session.request("GET", f"projects/{project}/checklist")
        assert saved["revision"] == 1 and len(saved["items"]) == 5, saved
        check_fork(session, state, fake, enqueue(pull_request={"number": 8}), project, work, saved)
        kept = os.environ.get("CODEYE_TEST_KEEP_COMMENT")
        if kept:
            Path(kept).write_text(body)
        cli("stop", "--config", config)
        print(f"PASS: pull request의 열세 단계(TC-1773), 처음 것 {took:.0f}초" + ("" if ran else ". 이 컴퓨터에서 명령을 실행하지 않음"))
        return True
    finally:
        if (state / "run/controller.json").exists() or (state / "run/agent.json").exists():
            subprocess.run([str(binary), "stop", "--config", str(config)], cwd=directory, env=run_env, capture_output=True, timeout=200)
        model.send_signal(signal.SIGTERM)
        model.wait(timeout=10)
        fake.close()

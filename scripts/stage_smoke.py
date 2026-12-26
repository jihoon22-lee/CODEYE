"""모의 단계 모델로 열세 단계를 끝까지 돌리는 시험(TC-1717, TC-1739, TC-1825, TC-1829, TC-1902, TC-1913, TC-1924, TC-1925, TC-1930).

scripts/test_postgres.py --stages 가 임시 PostgreSQL 안에서 실행한다. `codeye start`로 띄운 서비스가 프로필
`stages`로 작은 프로젝트를 분석한다. OpenCode는 실제 2.x이고, 모델은 정해 둔 도구 호출을 차례로 내는 가짜
upstream(`fake_model_upstream.py`, `fake_stage_model.py`)이다. 모델 키도 유료 호출도 없고, 결과의
내용은 분석의 질에 대해 아무것도 말하지 않는다. 지침의 글은 제품에 든 그대로다.

1. 열세 단계의 작업이 정한 순서대로 모두 끝나고, 단계마다 기록 하나가 저장된다. 기록은 저장 양식
   (`schemas/analysis-result.schema.json`)에 맞고 상태가 그 내용과 맞는다. 양식의 낱말을 쓴 종합의 글은 한 번 돌려받아
   다시 적은 글이다(TC-1873).
2. 명령의 출력과 저장한 화면이 기록이 적은 해시로 저장되어 있다.
3. 보고서의 분석 결과가 보고서 양식과 규칙에 맞고, 단계의 상태와 문제가 기록 그대로다. 보고서가 가리키는 출력과 화면을
   그 ID로 읽을 수 있고, 내보낸 Markdown과 HTML이 결과 항목으로 시작하며, 코드를 뺀 보고서에는 단계의 글이 없다.
   보강할 부분까지 모든 문제가 재확인을 거치고, 재확인이 드물거나 지금은 생기지 않는다고 한 문제는 항목의 끝에 접히며,
   먼저 볼 문제는 접히지 않은 확인된 문제에서만 고른다(TC-1913, `check_seldom`).
4. 프로젝트의 원본 폴더는 그대로고, 모델 키는 상태 폴더 어디에도 없다.
5. 저장된 점검 목록으로 두 번 더 분석한다(TC-1739, `check_saved_list`). 같은 소스는 목록을 만들려고 모델을 부르지
   않고, 바뀐 소스는 새 항목만 더한다. 사람이 고치고 뺀 것은 그대로고, 화면 밖 문제의 남음과 고쳐짐을 센다. 두 분석은
   바로 앞 분석의 보고서에서 막힌 곳과 문서를 이어받는다(TC-1902, `check_went_on`). 문서가 그대로여서 문서 읽기는
   모델을 부르지 않고, 말없이 끝내려던 준비 단계는 한 번 돌아와 막힌 곳을 다시 적거나 풀렸다고 적는다. 앞 보고서에
   서 있는 문제도 이어진다(TC-1924). 어느 단계도 그것을 새로 적지 못하고, 재확인은 새 문제와 걸린 코드가 바뀌었거나
   확인하지 못한 문제만 다시 따진다. 두 보고서에는 이어진 문제가 모두 이름과 식별, 처음 찾은 때 그대로 있고 이번에
   어떻게 되었는지가 있다(TC-1925). 고친 문제는 첫 분석과의 비교에서 해결된 것이다(TC-1930).
6. 앱 단계는 화면을 아홉 번 저장한다(TC-1829). 가짜 모델 서버가 요청 하나에 그림을 여덟 개까지 받으면 대화 하나로 끝나고,
   두 개까지만 받으면 끊긴 대화가 남긴 것을 그림 없는 새 대화가 끝낸다. 화면은 모두 저장되고, 그림 없이 한 분석만
   그 사실을 단계 기록과 보고서의 한계에 적는다(TC-1825).

격리 공간을 만들 수 없는 컴퓨터에서는 명령이 꼭 필요한 네 단계가 `not_done`과 할 일로 끝나는 것까지 확인하고,
마지막 줄에 명령을 실행하지 않았다고 적는다. 실제 OpenCode 2.x가 없으면 SKIP 줄을 찍고 건너뛴다(통과로 세지
않는다).
"""
import hashlib
import json
import shutil
import subprocess
import sys
import time
from contextlib import ExitStack
from pathlib import Path
from urllib.request import Request

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_stage_model as mock  # noqa: E402
from bundle_checks.common import make_validators  # noqa: E402
from bundle_checks.report import check_analysis_report, check_report  # noqa: E402
from instance_model_smoke import KEY, fake_upstream, opencode_binary, opencode_major  # noqa: E402
from instance_smoke import Session, free_port  # noqa: E402

MEDIA_STAGE = "application/vnd.codeye.analysis-stage+json"
NEEDS_COMMANDS = ("build", "test", "app", "load")
# What the mock leaves undone; every other stage ends done.
PARTIAL = ("build", "conformance", "app")
# The stages that may hold no conversation where the last analysis left all they need, with the condition they name.
AS_SAVED = {"documents": "stage_documents_unchanged", "checklist": "stage_checklist_unchanged"}


def tree(directory):
    return {str(p.relative_to(directory)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(directory.rglob("*")) if p.is_file()}


def stage_records(state, report):
    """The stored record of every stage, by its id, and the stored files by their hash."""
    records, stored = {}, {}
    for artifact in report["artifacts"]:
        body = (state / "artifacts/sha256" / artifact["sha256"][:2] / artifact["sha256"]).read_bytes()
        assert hashlib.sha256(body).hexdigest() == artifact["sha256"], artifact
        stored[artifact["sha256"]] = (artifact, body)
        if artifact["media_type"] == MEDIA_STAGE:
            record = json.loads(body)
            assert record["stage"] not in records, record["stage"]
            records[record["stage"]] = record
    return records, stored


def went_on(record):
    """The conversations of a stage but the ones the model's server refused: another one went on with those."""
    return [t for t in record["conversations"] if t.get("ended") != "model_request_refused"]


WITHOUT_PICTURES = "stage_held_without_pictures:model_request_refused"


def check_pictures(records, report, conversations):
    """TC-1829: the app stage saved every screen, in so many conversations. TC-1825: only one that went on without
    pictures says so, in its record and in the report."""
    app = records["app"]
    screens = [c["screen"]["name"] for c in app["commands"] if c["screen"]]
    if not screens:
        return False  # no browser here
    assert len(app["conversations"]) == conversations and len(went_on(app)) == 1, app["conversations"]
    assert "notes-page" in screens and len(set(screens)) == len(screens) >= mock.PICTURES, screens
    for said in (app["limitations"], report["limitations"]):
        assert said.count(WITHOUT_PICTURES) == conversations - 1, said
    return True


def check_records(root, records, stored, as_saved=()):
    """Whether commands could run here. as_saved: the stages that took what the last analysis left, without the model."""
    from jsonschema import Draft202012Validator
    assert list(sorted(records, key=lambda s: records[s]["order"])) == [f.__name__ for f in mock.STAGES], sorted(records)
    schema = json.loads((root / "schemas/analysis-result.schema.json").read_text())
    whole = {"schema_version": schema["properties"]["schema_version"]["const"], "project": records["environment"]["project"],
             "stages": {f.__name__: records[f.__name__]["result"] for f in mock.STAGES}}
    problems = [f"{'/'.join(map(str, e.absolute_path))}: {e.message[:200]}" for e in Draft202012Validator(schema).iter_errors(whole)]
    assert not problems, problems[:10]
    ran = not records["build"].get("condition")
    for name, record in records.items():
        result = record["result"]
        if name in NEEDS_COMMANDS and not ran:
            assert result["status"] == "not_done" and result["reason"] and result["unblock"] and not record["conversations"], (name, result)
            continue
        if name in as_saved:
            assert record["condition"] == AS_SAVED[name] and not record["conversations"] and result["status"] == "done", record
            continue
        assert not record.get("condition") and record["conversations"], (name, record.get("condition"))
        if ran:
            assert result["status"] == ("partial" if name in PARTIAL else "done"), (name, result["status"], result.get("reason"), record["changes"])
        for talk in record["conversations"]:
            if ran and name in NEEDS_COMMANDS:
                assert "programs" in talk, (name, talk["number"])
            if "programs" in talk:
                checked = talk["programs"]
                names = checked["found"] + checked["missing"]
                assert "sh" in checked["found"] and "ffmpeg" in names, (name, names)
                assert len(names) == len(set(names)) and all("/" not in tool for tool in names), names
        for talk in went_on(record):
            assert talk["finish"] and not talk.get("ended"), (name, talk)
            if ran and any(e.get("result") == "not_tried" for l in result.values() if isinstance(l, list) for e in l):
                assert talk["tools"]["finish"]["refused"] == 1, (name, talk["tools"])
        for command in record["commands"]:
            for kept in (command["output"], command["screen"]):
                if kept and not kept.get("not_saved"):
                    assert kept["sha256"] in stored, (name, command["id"])
    # The mock's second verdict must follow a new read of the cited file.
    recheck = records["recheck"]
    for verdict in recheck["result"]["verdicts"]:
        if verdict["verdict"] in ("wrong", "fixed"):
            turns = [c for c in went_on(recheck) if c["share"] == [verdict["problem_id"]]]
            assert len(turns) == 2 and turns[1]["tools"].get("read_file") == {"count": 1, "refused": 0}, verdict["problem_id"]
    # TC-1873: a text that named its item as the form does was sent back once and written again.
    texts = {t["item"]: t["text"] for t in records["summary"]["result"]["texts"]}
    sent_back = [item for item, text in texts.items() if text == "모의: 이 항목의 설명이다."]
    # So was the problem to see first that is no candidate (TC-1913).
    assert "not_done" in sent_back and went_on(records["summary"])[0]["tools"]["record"]["refused"] == len(sent_back) + 1, texts
    return ran


def check_seldom(analysis, records, problems):
    """TC-1913: every problem is argued again, the improvements too. The ones the recheck calls rare or not happening now end
    their item, still counted, unless they are severe, and none of them is one to see first."""
    argued = sorted(v["problem_id"] for v in records["recheck"]["result"]["verdicts"])
    assert argued == sorted(p["id"] for p in problems.values()), argued
    folded = {}
    for item in mock.SELDOM:
        r = analysis["results"][item]
        assert r["count"] == len(r["finding_ids"]), r
        folded[item] = [problems[i]["id"] for i in r["finding_ids"][r["count"] - r.get("folded", 0):]]
    assert folded == mock.SELDOM, folded
    first = [problems[p["finding_id"]] for p in analysis["priorities"]]
    assert first and all(p["verdict"] in ("reproduced", "confirmed_by_code") and p["id"] not in folded[p["result_item"]] for p in first), first
    if not records["build"].get("condition"):
        assert [p["id"] for p in first] == ["load-notes-lost-on-restart", "review-title-into-page-script", "test-add-note-empty-title"], first


def read_report(session, run_id, source):
    """The run's report, which keeps the rules of a report and of an analysis."""
    report = session.request("GET", f"runs/{run_id}/report?include_code=true")
    make_validators()["report.schema.json"].validate(report)
    check_report(report, source)
    check_analysis_report(report)
    return report


def check_analysis(session, run_id, source, records):
    """The report's analysis against the stored records, and the files and exports a reader opens."""
    report = read_report(session, run_id, source)
    analysis = report["analysis"]
    for stage in analysis["stages"]:
        record = records[stage["id"]]
        assert stage["recorded"] and stage["status"] == record["result"]["status"], stage
        assert stage["counts"]["commands"] == len(record["commands"]), stage
    written = sorted(p["id"] for r in records.values() for p in r["result"].get("problems", []))
    problems = {f["id"]: f["problem"] for f in report["findings"] if "problem" in f}
    assert written and written == sorted(p["id"] for p in problems.values() if "earlier" not in p), written
    check_seldom(analysis, records, problems)
    hashes = {a["id"]: a["sha256"] for a in report["artifacts"]}
    files = 0
    for command in analysis["commands"]:
        for part, media in (("output", "text/plain; charset=utf-8"), ("screen", "image/png")):
            saved = command.get(part, {}).get("artifact_id")
            if saved:
                body, headers = session.request("GET", f"runs/{run_id}/analysis-files/{saved}", raw=True)
                assert hashlib.sha256(body).hexdigest() == hashes[saved] and headers["Content-Type"] == media, (command["id"], headers["Content-Type"])
                files += 1
    for kind in ("markdown", "html"):
        body, _ = session.request("GET", f"runs/{run_id}/report?format={kind}&include_code=true", raw=True)
        # Markdown escapes punctuation the text itself does not mean as markup.
        text = body.decode().replace("\\", "")
        shown = [analysis["overview"], *(f["title"] for f in report["findings"] if "problem" in f and f["validation"] == "reproduced")]
        assert len(shown) > 1 and all(s in text for s in shown), (kind, [s for s in shown if s not in text])
        assert "드물거나 지금은 생기지 않는 문제 1개" in text, kind
    bare, _ = session.request("GET", f"runs/{run_id}/report", raw=True)
    assert "모의" not in bare.decode(), "코드를 뺀 보고서에 단계의 글이 있습니다"
    return files


def check_progress(session, project_id, run_id, view, records):
    """What the run's screens read: how each stage went, the conversations told while it ran, the kind of analysis."""
    stages = {s["key"]: s for s in view["progress"]["stages"]}
    for name, record in records.items():
        assert stages[name]["record_status"] == record["result"]["status"] and stages[name]["conversation"] is None, stages[name]
    rows = []
    with session.client.open(Request(f"{session.origin}/api/v1/runs/{run_id}/events?cursor=0", headers={"Accept": "text/event-stream"}), timeout=10) as stream:
        # The stored rows come first, then the run's view; the stream itself stays open.
        for line in stream:
            if line.startswith(b"event: run.view"):
                break
            if line.startswith(b"data: "):
                rows.append(json.loads(line[len(b"data: "):]))
    told = [(r["number"], r["total"]) for r in rows if r.get("type") == "task.progress"]
    # Rechecking an exclusion is part of the same problem's share.
    def shares(name, record):
        if name == "recheck":
            return len(record["result"].get("verdicts", []))
        return len(went_on(record))

    sizes = [shares(name, r) for name, r in sorted(records.items(), key=lambda item: item[1]["order"])]
    assert told == [(i + 1, total) for total in sizes if total > 1 for i in range(total)], (told, sizes)
    row = session.request("GET", f"projects/{project_id}/runs")["items"][0]
    assert row["id"] == run_id and row["profile"] == "stages", row
    return len(told)


def check_problems_went_on(last, report, earlier, records):
    """TC-1924: the problems the last report left standing go on. No stage records one of them again, and the recheck argues
    only the new ones and those whose code changed or that nobody could settle. TC-1925: the report has every one of them
    with the name and identity it had, when it was found first and what became of it."""
    before = {f["problem"]["id"]: f for f in last["findings"] if "problem" in f}
    standing = {i for i, f in before.items() if f["problem"].get("verdict") not in ("wrong", "fixed")}
    left = {p["entry"]["id"]: p for p in earlier["problems"]}
    assert left and set(left) == standing and not earlier["more_problems"], (sorted(left), sorted(standing))
    new = [p["id"] for r in records.values() for p in r["result"].get("problems", [])]
    assert not standing & set(new), (new, sorted(standing))
    again = [i for i, p in left.items() if p["state"] != "same" or p["verdict"]["verdict"] == "unconfirmed"]
    recheck = records["recheck"]
    verdicts = {v["problem_id"]: v["verdict"] for v in recheck["result"]["verdicts"]}
    compared = [i for i, v in verdicts.items() if v in ("wrong", "fixed")]
    assert sorted(verdicts) == sorted(new + again), (verdicts, new, again)
    assert len(recheck["conversations"]) == len(verdicts) + len(compared), (verdicts, compared)
    fixed = [i for i, v in verdicts.items() if v == "fixed"]
    assert fixed == [i for i in mock.FIXED if i in left and left[i]["state"] == "changed"], verdicts

    shown = {f["problem"]["id"]: f for f in report["findings"] if "problem" in f}
    assert set(shown) == set(new) | standing and report["analysis"]["earlier"]["run_id"] == last["run_id"], sorted(shown)
    for i in standing:
        now, came = shown[i]["problem"]["earlier"], before[i]["problem"].get("earlier", {"found_run_id": last["run_id"], "found_at": earlier["finished_at"]})
        assert shown[i]["fingerprint"] == before[i]["fingerprint"] and (now["found_run_id"], now["found_at"]) == (came["found_run_id"], came["found_at"]), (i, now, came)
        assert now["state"] == ("fixed" if i in fixed else "confirmed" if i in verdicts else "kept"), (i, now, verdicts)
    assert sorted(i for i, f in shown.items() if "earlier" not in f["problem"]) == sorted(new) and report["analysis"]["earlier"]["fixed"] == len(fixed)


def check_went_on(last, report, records, ran, cleared):
    """TC-1902: the stages go on from the report of the last analysis. Its documents are taken as they were, and what stopped
    its build is recorded again or cleared, after the model tried to end without a word of it."""
    before = {s["id"]: s for s in last["analysis"]["stages"]}
    earlier = records["environment"]["earlier"]
    assert earlier["run_id"] == last["run_id"] and earlier["compared"] and not earlier["left_out"], earlier
    assert all("earlier" not in r for name, r in records.items() if name != "environment")
    check_problems_went_on(last, report, earlier, records)
    documents = records["documents"]["result"]
    assert documents["files"] == before["documents"]["records"]["files"], documents["files"]
    promises = [(p["id"], p["text"], f"{p['location']['path']}:{p['location']['start_line']}") for p in last["analysis"]["promises"]]
    assert promises and [(p["id"], p["text"], p["location"]) for p in documents["promises"]] == promises, documents["promises"]
    if not ran:
        return
    stopped = [b["id"] for b in before["build"]["records"]["blockers"]]
    assert stopped == ["count-not-built"] == [b["id"] for b in earlier["blockers"]], (stopped, earlier["blockers"])
    build = records["build"]
    assert build["conversations"][0]["tools"]["finish"]["refused"] == 1, build["conversations"]
    now = {name: [e["id"] for e in build["result"][name]] for name in ("blockers", "cleared")}
    assert now == {"blockers": [] if cleared else stopped, "cleared": stopped if cleared else []}, now
    shown = next(s for s in report["analysis"]["stages"] if s["id"] == "build")["records"].get("cleared", [])
    assert [(e["id"], e["title"]) for e in shown] == ([("count-not-built", "모의: 세는 명령을 빌드하지 않았다")] if cleared else []), shown


def check_saved_list(root, session, state, project, first, source, ran, most_pictures):
    """TC-1739: the list the first run saved, a person's change to it, a run of the same source and one of a changed source."""
    where = f"projects/{project}/checklist"
    ids = lambda items: sorted(x["id"] for x in items)
    carried = []

    def analyse(last, as_saved, cleared):
        run_id = session.enqueue(project)
        view = session.finished(run_id, timeout=900)
        assert view["status"] in ("completed", "partial") and view["report"], view
        report = read_report(session, run_id, source)
        records, stored = stage_records(state, report)
        assert check_records(root, records, stored, as_saved) == ran
        # A stage that held no conversation tells how it went all the same.
        check_progress(session, project, run_id, view, records)
        check_went_on(last, report, records, ran, cleared)
        carried.append(len(records["environment"]["earlier"]["problems"]))
        return run_id, report, records

    # The whole analysis saved its list, and what built and started the app.
    first_report = session.request("GET", f"runs/{first}/report?include_code=true")
    saved = session.request("GET", where)
    assert saved["revision"] == 1 and saved["author"]["run_id"] == first and saved["last_analysis"]["run_id"] == first, saved
    everything = ["add-note", "count-command", "list-notes", "notes-page", "title-into-page"]
    assert ids(saved["items"]) == ids(saved["last_analysis"]["items"]) == everything and not saved["removed"], saved
    assert [(r["component_id"], r["start"]) for r in saved["recipes"]] == ([("notes-web", "python3 notes.py")] if ran else []), saved["recipes"]

    # A person takes one item out and rewrites another.
    kept = [{k: x[k] for k in ("id", "kind", "name", "how_to_check")} for x in saved["items"] if x["id"] != "count-command"]
    page = next(x for x in kept if x["id"] == "notes-page")
    page["how_to_check"] = "사람이 적은 방법: 첫 화면에 적는 칸이 있는지 본다"
    recipes = [{k: v for k, v in r.items() if k not in ("origin", "change")} for r in saved["recipes"]]
    edit = {"revision": 1, "items": kept, "removed": [{"id": "count-command", "reason": "이제 쓰지 않는다"}], "recipes": recipes}
    assert session.request("PUT", where, edit)["revision"] == 2

    # The same source: the checklist stage asks the model nothing and hands the person's list on.
    # The model's server takes fewer pictures by now.
    most_pictures.write_text("2")
    second, before, records = analyse(first_report, ("documents", "checklist"), cleared=False)
    pictured = ran and check_pictures(records, before, 2)
    left = [i for i in everything if i != "count-command"]
    assert records["checklist"]["saved"] == {"revision": 2, "items": [x["id"] for x in kept]}, records["checklist"]["saved"]
    listed = {x["id"]: x for x in records["checklist"]["result"]["items"]}
    assert sorted(listed) == left and listed["notes-page"]["how_to_check"] == page["how_to_check"], listed
    assert ids(before["analysis"]["checklist"]) == left
    if ran:
        assert "모의: 저장된 방법으로 앱이 뜨는지 확인" in [s["purpose"] for s in records["build"]["result"]["steps"]], records["build"]["result"]["steps"]
    saved = session.request("GET", where)
    assert saved["revision"] == 2 and saved["author"]["kind"] == "user" and saved["last_analysis"]["run_id"] == second, saved

    # The changed source: the model adds what is new and gets past neither of the person's words.
    mock.write_project(source, mock.CHANGED)
    third, after, records = analyse(before, ("documents",), cleared=True)
    print(f"  이어받은 문제: 같은 소스의 분석 {carried[0]}개, 바뀐 소스의 분석 {carried[1]}개")
    # The page has its form now, so the app stage does without the browser and has nothing to say of pictures.
    assert all("browser" not in t["tools"] for t in records["app"]["conversations"]), records["app"]["conversations"]
    assert WITHOUT_PICTURES not in records["app"]["limitations"] + after["limitations"], after["limitations"]
    saved = session.request("GET", where)
    now = {x["id"]: x for x in saved["items"]}
    assert saved["revision"] == 3 and saved["author"]["run_id"] == third and sorted(now) == sorted([*left, "note-form"]), saved
    assert now["notes-page"]["how_to_check"] == page["how_to_check"] and now["notes-page"]["name"] == page["name"], now["notes-page"]
    assert [(x["id"], x["removed_by"]) for x in saved["removed"]] == [("count-command", "user")], saved["removed"]
    if not ran:
        return ". 명령을 실행하지 않아 화면 밖 문제는 견주지 않음", pictured

    # A problem seen only by using the app keeps its identity. The one that is still there persists. The one that is
    # gone is fixed because the recheck was handed it and says so, not because the model found it no more (TC-1930).
    comparison = session.request("GET", f"runs/{third}/comparison?revision=1&baseline={first}")
    names = {f["id"]: f["problem"]["id"] for report in (first_report, after) for f in report["findings"] if "problem" in f}
    states = {names[side["finding_id"]]: e["state"] for e in comparison["entries"] for side in e["current"] + e["baseline"] if side["finding_id"] in names}
    assert comparison["comparable"], comparison["not_comparable_reason"]
    assert states["load-notes-lost-on-restart"] == "persisting", states
    assert states["app-notes-page-no-form"] == "resolved_observed", states
    return "", pictured


def run(base, root, env, probe_env):
    """Whether the smoke ran (False: no OpenCode 2.x)."""
    with ExitStack() as cleanup:
        return run_install(base, root, env, probe_env, cleanup)


def run_install(base, root, env, probe_env, cleanup):
    opencode = opencode_binary()
    directory = base / "stages"
    directory.mkdir(mode=0o700)
    if opencode is None or opencode_major(opencode, directory) != 2:
        print("SKIP: 단계 분석 smoke(TC-1717, TC-1739, TC-1902, TC-1913, TC-1924, TC-1925, TC-1930): OpenCode 2.x가 없습니다(CODEYE_TEST_OPENCODE_BIN)")
        return False
    binary = base / "codeye"
    subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE stage_smoke"], env=probe_env, capture_output=True, check=True, timeout=10)
    run_env = dict(env, CODEYE_DATABASE_URL=env["CODEYE_DATABASE_URL"].replace("/postgres?", "/stage_smoke?"))
    for name in ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENCODE_API_KEY"):
        run_env.pop(name, None)

    def cli(*args, timeout=200):
        result = subprocess.run([str(binary), *map(str, args)], cwd=directory, env=run_env, capture_output=True, text=True, timeout=timeout)
        assert result.returncode == 0, f"{args[0]}: {(result.stdout + result.stderr)[-3000:]}"
        return result.stdout

    state, source, port = directory / "state", directory / "src", free_port()
    mock.write_project(source / "notes")
    # A module the project's settings leave out as a whole.
    for name, text in ((".codeye.yml", 'version: "1"\nexclude:\n  - old/\n'), ("old/pyproject.toml", '[project]\nname = "old"\nversion = "0"\n'), ("old/convert.py", "VALUE = 1\n")):
        path = source / "notes" / name
        path.parent.mkdir(exist_ok=True)
        path.write_text(text)
    before = tree(source)
    most_pictures = directory / "most-pictures"
    most_pictures.write_text("8")
    fake_port = fake_upstream(cleanup, root, directory, "fake-stages", "normal", "--max-pictures-file", most_pictures)
    config = directory / "config.json"
    config.write_text(json.dumps({
        "schema_version": "0.1", "state_dir": str(state), "listen": f"127.0.0.1:{port}", "database": {"mode": "external"},
        "source_roots": [{"label": "work", "path": str(source)}],
        "agent": {"go": shutil.which("go"), "max_workers": 1, "model": {"opencode": opencode}}}))
    config.chmod(0o600)
    (state / "secrets").mkdir(parents=True, mode=0o700)
    secret = state / "secrets/model.json"
    secret.write_text(json.dumps({"schema_version": "0.1", "provider": "openai", "api_key": KEY, "base_url": f"http://127.0.0.1:{fake_port}/v1"}) + "\n")
    secret.chmod(0o600)
    try:
        cli("migrate")
        cli("start", "--config", config)
        session = Session(state, f"http://127.0.0.1:{port}")
        project = session.request("POST", "projects", {"name": "notes", "local_path": str(source / "notes"),
                                  "analysis": {"send_source_to_model": True, "fetch_dependencies": False, "run_build_scripts": True}})
        started = time.monotonic()
        run_id = session.enqueue(project["id"])
        view = session.finished(run_id, timeout=900)
        took = time.monotonic() - started
        assert view["status"] in ("completed", "partial") and view["report"], view
        report = session.request("GET", f"runs/{run_id}/report?revision={view['report']['revision']}")
        records, stored = stage_records(state, report)
        ran = check_records(root, records, stored)
        pictured = ran and check_pictures(records, report, 1)
        files = check_analysis(session, run_id, source / "notes", records)
        told = check_progress(session, project["id"], run_id, view, records)
        assert report["repository_settings"].get("excluded_modules") == [{"ecosystem": "python", "path": "old"}], report["repository_settings"]
        assert tree(source) == before, "프로젝트의 원본 폴더가 바뀌었습니다"
        for path in state.rglob("*"):
            if path.is_file() and not path.is_symlink() and path != secret:
                assert KEY.encode() not in path.read_bytes(), f"키가 상태 파일에 있음: {path.relative_to(state)}"
        commands = sum(len(r["commands"]) for r in records.values())
        screens = sum(1 for r in records.values() for c in r["commands"] if c["screen"])
        again, refused = check_saved_list(root, session, state, project["id"], run_id, source / "notes", ran, most_pictures)
        print("  단계: " + ", ".join(f"{name} {records[name]['result']['status']}" for name in (f.__name__ for f in mock.STAGES)))
        print(f"  대화 {sum(len(r['conversations']) for r in records.values())}개, 명령 {commands}개, 화면 {screens}개, 보고서로 읽은 파일 {files}개, 진행으로 받은 대화 번호 {told}개, {took:.0f}초")
        cli("stop", "--config", config)
        print("PASS: 모의 단계 모델로 열세 단계(TC-1717)" + ("" if ran else f". 명령을 실행하지 않음: {records['build']['condition']}"))
        print("PASS: 모든 문제를 다시 확인하고, 드물거나 지금은 생기지 않는 문제를 접고, 먼저 볼 문제를 나머지에서 고름(TC-1913)")
        print("PASS: 저장된 점검 목록으로 두 번 더 분석(TC-1739)" + again)
        print("PASS: 두 분석이 앞 분석의 막힌 곳과 문서, 남은 문제를 이어받음(TC-1902, TC-1924)" + ("" if ran else ". 명령을 실행하지 않아 막힌 곳은 보지 않음"))
        print("PASS: 두 보고서에 이어받은 문제가 모두 있음(TC-1925)" + (", 고친 문제가 비교에서 해결됨(TC-1930)" if ran else ""))
        print("PASS: 그림을 여덟 개, 두 개까지 받는 모델 서버(TC-1825, TC-1829)" if pictured and refused else "SKIP: 그림을 적게 받는 모델 서버(TC-1825, TC-1829): 격리 공간이나 브라우저가 없습니다")
        return True
    finally:
        if (state / "run/controller.json").exists() or (state / "run/agent.json").exists():
            subprocess.run([str(binary), "stop", "--config", str(config)], cwd=directory, env=run_env, capture_output=True, timeout=200)

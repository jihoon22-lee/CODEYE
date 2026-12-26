"""모의 단계 모델: 정해진 순서로 플랫폼의 도구를 부르는 가짜 모델이다(모델이 아니다).

`fake_model_upstream.py`가 단계 분석의 요청을 이 모듈에 넘긴다. 이 모듈은 지침의 글을 바꾸지도 읽어
이해하지도 않는다. 요청의 끝에서 지금 단계의 이름과 이 대화가 맡은 id만 읽고, 아래의 작은 프로젝트(PROJECT)를
위해 미리 적어 둔 도구 호출을 하나씩 낸다. 그래서 결과는 경로가 끝까지 이어지는지만 보여 주고, 분석의 질에
대해서는 아무것도 말하지 않는다. 기록의 글마다 "모의"라고 적는다.

단계 하나가 함수(generator) 하나다. 부를 도구를 yield하고 그 결과의 글을 받는다. 서버는 상태를 갖지 않는다.
요청마다 지금까지의 도구 결과를 처음부터 다시 먹여 다음 호출을 얻는다(`next_call`).

PROJECT는 파이썬 표준 라이브러리만 쓰는 메모 앱과 `go vet`이 두 곳을 짚는 작은 Go 도구다. 실제로 돌아가는
앱이라 빌드, 테스트, 앱 실행, 부하 단계가 격리 공간에서 명령을 정말로 실행한다.
"""
from __future__ import annotations

import json
import re
from pathlib import Path

GUIDE = Path(__file__).resolve().parents[1] / "prompts/guide/stages.json"
PORT = 18231
# The screenshots the app stage takes of the project's first page.
PICTURES = 9
BASE = f"http://127.0.0.1:{PORT}"

PROJECT = {
    "README.md": (
        "# 메모\n\n"
        "브라우저에서 메모를 적고 본다.\n\n"
        "- 제목이 빈 메모는 400으로 거절한다.\n"
        "- `GET /api/notes`는 적은 메모를 모두 돌려준다.\n"
        "- `python3 notes.py --export notes.csv`로 메모를 내보낸다.\n\n"
        "`python3 notes.py`로 시작하고 `python3 -m unittest`로 시험한다. 메모는 다시 시작해도 남는다.\n"),
    "notes.py": (
        '"""메모 앱: 화면 하나와 API 둘."""\n'
        "import json\n"
        "import os\n"
        "from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer\n\n"
        "NOTES = []\n\n\n"
        "def add(title):\n"
        '    NOTES.append({"title": title})\n'
        "    return len(NOTES)\n\n\n"
        "def page():\n"
        '    items = "".join("<li>" + n["title"] + "</li>" for n in NOTES)\n'
        '    return "<title>메모</title><h1>메모</h1><ul>" + items + "</ul>"\n\n\n'
        "class Handler(BaseHTTPRequestHandler):\n"
        "    def reply(self, status, text, kind):\n"
        "        body = text.encode()\n"
        "        self.send_response(status)\n"
        '        self.send_header("Content-Type", kind + "; charset=utf-8")\n'
        '        self.send_header("Content-Length", str(len(body)))\n'
        "        self.end_headers()\n"
        "        self.wfile.write(body)\n\n"
        "    def do_GET(self):\n"
        '        if self.path == "/api/notes":\n'
        '            return self.reply(200, json.dumps(NOTES), "application/json")\n'
        '        return self.reply(200, page(), "text/html")\n\n'
        "    def do_POST(self):\n"
        '        body = self.rfile.read(int(self.headers["Content-Length"]))\n'
        '        return self.reply(201, json.dumps({"id": add(json.loads(body)["title"])}), "application/json")\n\n'
        "    def log_message(self, *args):\n"
        "        return\n\n\n"
        'if __name__ == "__main__":\n'
        f'    ThreadingHTTPServer(("127.0.0.1", int(os.environ.get("PORT", "{PORT}"))), Handler).serve_forever()\n'),
    "test_notes.py": (
        "import unittest\n\n"
        "import notes\n\n\n"
        "class NotesTest(unittest.TestCase):\n"
        "    def test_add(self):\n"
        '        self.assertEqual(notes.add("장보기"), 1)\n\n\n'
        'if __name__ == "__main__":\n'
        "    unittest.main()\n"),
    "tools/count/go.mod": "module example.test/count\n\ngo 1.22\n",
    "tools/count/main.go": (
        "// Command count prints how many notes a file holds.\n"
        "package main\n\n"
        'import (\n\t"bytes"\n\t"fmt"\n\t"os"\n)\n\n'
        "func main() {\n"
        '\tdata, err := os.ReadFile("notes.json")\n'
        "\tif err != nil {\n"
        '\t\tfmt.Printf("cannot read: %d\\n", "notes.json")\n'
        "\t\tos.Exit(1)\n"
        "\t}\n"
        "\tdata = data\n"
        '\tfmt.Println(bytes.Count(data, []byte("title")))\n'
        "}\n"),
}

# The project after its first analyses: the page has the form its check missed. No line moves, so every
# place above holds for both.
CHANGED = {"notes.py": PROJECT["notes.py"].replace("<h1>메모</h1><ul>", '<h1>메모</h1><form method=post><input name=title></form><ul>')}


def place(path: str, text: str) -> str:
    """The location of the first line of a project file that holds text."""
    for number, line in enumerate(PROJECT[path].split("\n"), start=1):
        if text in line:
            return f"{path}:{number}"
    raise AssertionError(f"{path} has no {text!r}")


def tool(name: str, /, **arguments) -> dict:
    return {"name": "codeye_" + name, "arguments": arguments}


def record(target: str, /, **entry) -> dict:
    return tool("record", list=target, entry=entry)


def finish(status: str = "done", reason: str = "", unblock: str = "") -> dict:
    return tool("finish", status=status, **({"reason": reason} if reason else {}), **({"unblock": unblock} if unblock else {}))


def finish_in_part(reason):
    """Ends a stage that has a not_tried: the platform sends the first partial back and takes the second."""
    answer = yield finish("partial", reason)
    if "refused: not_finished" in answer:
        yield finish("partial", reason)


def problem(ident, item, severity, title, /, **fields) -> dict:
    # Where the last analysis left the same problem the platform sends it back; the checks name it all the same.
    # The mock says of every problem that it happens often; how often it really does is the recheck's word (OCCURS).
    return record("problems", id=ident, result_item=item, severity=severity, occurs="usual", title="모의: " + title,
                  condition="모의 단계 모델이 정해 둔 조건", impact="모의 단계 모델이 정해 둔 영향", fix="모의 단계 모델이 정해 둔 고칠 점", **fields)


NUMBER = re.compile(r"\bC\d+\b")


def number(result: str) -> str:
    """The command number a tool returned."""
    found = NUMBER.search(result)
    return found.group(0) if found else "C0"


class Ask:
    """What the mock reads from one request: the stage, this conversation's
    ids, the tools it may call and the tool results it was handed."""

    def __init__(self, prompt: str, offered: list[str]):
        self.prompt, self.offered = prompt, offered

    def can(self, name: str) -> bool:
        return "codeye_" + name in self.offered

    def ids(self) -> list[str]:
        found = re.findall(r"^이 대화는 다음만 맡는다: (.+)$", self.prompt, re.M)
        return [s.strip() for s in found[-1].split(",")] if found else []

    def knows(self, ident: str) -> bool:
        """An item of the checklist this stage was handed."""
        return f'"id":"{ident}"' in self.prompt

    def candidates(self) -> list[str]:
        """The problems the summary may choose the ones to see first from, in the order it was handed them."""
        _, _, rest = self.prompt.partition("## 먼저 볼 문제의 후보")
        return re.findall(r'"problem_id":"([^"]+)"', rest.partition("\n## ")[0])

    def moved(self) -> bool:
        """The problem to argue again is of the last analysis, and its code changed since."""
        return "그 뒤 이 문제에 걸린 코드가 바뀌었다" in self.prompt

    def findings(self) -> list[tuple[str, str]]:
        """(id, line) of every tool result handed over."""
        return re.findall(r"^(F\d+) (.+)$", self.prompt, re.M)


def environment(ask):
    yield tool("list_files")
    yield tool("read_file", path="notes.py")
    yield record("languages", name="Python", version="적혀 있지 않음", location="notes.py:1")
    yield record("languages", name="Go", version="1.22", location=place("tools/count/go.mod", "go 1.22"))
    yield record("components", id="notes-web", kind="web_app", path="notes.py", role="모의: 메모를 적고 보는 화면과 API")
    yield record("components", id="count", kind="cli", path="tools/count", role="모의: 메모 수를 세는 명령")
    yield record("entry_points", id="notes-main", component_id="notes-web", location=place("notes.py", "__main__"), note="모의: 서버를 시작한다")
    yield record("entry_points", id="count-main", component_id="count", location=place("tools/count/main.go", "func main"), note="모의: 명령을 시작한다")
    for stage in ("build", "test", "app", "load"):
        yield record("applicability", stage=stage, applies=True, reason="모의: 화면과 API가 있는 앱이다")
    yield finish()


def documents(ask):
    yield tool("read_file", path="README.md")
    yield record("files", path="README.md", result="read", note="모의: 기능과 시작하는 법")
    for ident, kind, text in (("reject-empty-title", "feature", "제목이 빈 메모"), ("list-notes", "interface", "GET /api/notes"),
                              ("export-notes", "feature", "--export"), ("keep-notes", "feature", "다시 시작해도 남는다")):
        yield record("promises", id=ident, kind=kind, text="모의: " + text, location=place("README.md", text))
    yield finish()


def build(ask):
    # The mock says where its way of starting came from: the project's saved recipe or its own.
    saved = "저장된 실행 방법" in ask.prompt and '"start":"python3 notes.py"' in ask.prompt
    checked = yield tool("run", command="python3 -m py_compile notes.py test_notes.py && echo compiled", purpose="문법 확인")
    yield record("steps", command_id=number(checked), purpose="모의: 문법 확인", result="pass")
    started = yield tool("app_start", command="python3 notes.py", ready_url=BASE + "/api/notes")
    yield record("steps", command_id=number(started), purpose="모의: 저장된 방법으로 앱이 뜨는지 확인" if saved else "모의: 앱이 뜨는지 확인",
                 result="pass")
    yield tool("stop", id=number(started))
    yield record("recipes", component_id="notes-web", test="python3 -m unittest", start="python3 notes.py", ready_check=BASE + "/api/notes",
                 stop="끝내기 신호", evidence=[number(checked), number(started)])
    end = finish("partial", "모의: 세는 명령을 빌드하지 않았다")
    again = "지난 분석에서 막힌 곳" in ask.prompt
    if again:
        # A forgetful model: it ends without a word of what stopped the last analysis, and is asked for it once.
        yield end
    missing = yield tool("run", command="command -v go || echo 'no go here'; grep -o '<form' notes.py || true", purpose="Go나 적는 칸이 있는지 확인")
    if again and "<form" in missing:
        yield record("cleared", id="count-not-built", result="not_needed", reason="모의: 화면에 칸이 생겨 세는 명령을 쓰지 않는다")
    else:
        yield record("blockers", id="count-not-built", title="모의: 세는 명령을 빌드하지 않았다", reason="모의: 이 단계에서는 Go를 쓰지 않는다",
                     unblock="모의: 할 일이 없다", evidence=[number(missing)])
    yield end


def static_analysis(ask):
    wrong = place("tools/count/main.go", "cannot read")
    fixed = [ident for ident, line in ask.findings() if wrong in line]
    if fixed:
        yield tool("read_file", path="tools/count/main.go")
        yield problem("static-count-format", "error", "medium", "오류 글에 숫자 형식을 쓴다", locations=[wrong])
        yield record("judgements", id="format-mismatch", finding_ids=fixed, verdict="fix", reason="모의: 글이 깨져 나온다", problem_id="static-count-format")
    for ident, _ in ask.findings():
        if ident not in fixed:
            yield record("judgements", id="skip-" + ident.lower(), finding_ids=[ident], verdict="skip", reason="모의: 동작이 달라지지 않는다")
    if fixed:
        yield finish()
    else:
        yield finish("partial", "모의: 도구가 Go 명령의 결과를 넘기지 않았다")


def structure(ask):
    yield tool("search", text="def ")
    yield record("modules", id="notes-app", location=place("notes.py", "class Handler"), role="모의: 화면과 API")
    yield record("flows", id="add-note", description="모의: 요청의 제목이 목록에 들어간다", locations=[place("notes.py", "def do_POST"), place("notes.py", "def add")])
    yield problem("structure-title-shown-differs", "improvement", "low", "화면과 API가 제목을 따로 내보낸다", locations=[place("notes.py", "<li>"), place("notes.py", "json.dumps(NOTES)")])
    yield record("comparisons", id="title-shown", subject="모의: 제목을 내보내는 곳", result="conflict", locations=[place("notes.py", "<li>"), place("notes.py", "json.dumps(NOTES)")],
                 problem_ids=["structure-title-shown-differs"], note="모의: 화면만 태그를 그대로 낸다")
    yield record("risks", id="title-into-page", kind="input_boundary", reason="모의: 받은 제목이 화면에 그대로 나간다", locations=[place("notes.py", "<li>")])
    yield finish()


def checklist(ask):
    if "저장된 점검 목록" in ask.prompt:
        # A careless model: it brings back what a person took out and rewrites a person's words, before
        # it adds the one thing that is new.
        yield tool("read_file", path="notes.py")
        yield record("items", id="count-command", kind="command", name="모의: 메모 수 세기", how_to_check="모의: 파일을 주고 돌린다",
                     location=place("tools/count/main.go", "func main"))
        yield record("items", id="notes-page", kind="screen", name="모의: 다시 지은 이름", how_to_check="모의: 다시 지은 방법", location=place("notes.py", "def page"))
        yield record("items", id="note-form", kind="screen", name="모의: 메모를 적는 칸", how_to_check="모의: 적고 보낸다", location=place("notes.py", "<h1>메모</h1>"))
        yield finish()
        return
    for ident, kind, name, where in (("add-note", "api", "메모 추가", "def do_POST"), ("list-notes", "api", "메모 목록", "/api/notes"),
                                     ("notes-page", "screen", "메모 화면", "def page"), ("title-into-page", "risky_code", "제목을 화면에 넣는 곳", "<li>")):
        yield record("items", id=ident, kind=kind, name="모의: " + name, how_to_check="모의: 정해 둔 요청을 보낸다", location=place("notes.py", where))
    yield record("items", id="count-command", kind="command", name="모의: 메모 수 세기", how_to_check="모의: 파일을 주고 돌린다",
                 location=place("tools/count/main.go", "func main"))
    yield finish()


def test(ask):
    ids = ask.ids()
    if "add-note" not in ids:
        for ident in ids:
            yield record("checks", checklist_id=ident, result="no_test", note="모의: 테스트가 없다")
        yield finish()
        return
    for name, change in (("있던 테스트", ""), ("있던 테스트, 다른 시간대", "TZ=Pacific/Kiritimati ")):
        suite = yield tool("run", command=change + "python3 -m unittest -v test_notes 2>&1", purpose=name)
        yield record("suites", command_id=number(suite), name="모의: " + name, result="pass", passed=1)
    yield tool("write_file", path="test_notes_new.py", content=(
        "import unittest\n\nimport notes\n\n\nclass EmptyTitle(unittest.TestCase):\n    def test_empty_title(self):\n"
        "        with self.assertRaises(ValueError):\n            notes.add(\"\")\n"))
    added = yield tool("run", command="python3 -m unittest test_notes_new 2>&1", purpose="빈 제목을 거절하는지")
    yield problem("test-add-note-empty-title", "error", "high", "빈 제목을 받아들인다", locations=[place("notes.py", "def add")],
                  evidence=[number(added)], checklist_id="add-note", promise_id="reject-empty-title")
    yield record("checks", checklist_id="add-note", result="fail", origin="new", test_path="test_notes_new.py", evidence=[number(added)],
                 problem_ids=["test-add-note-empty-title"], note="모의: 새 테스트가 실패했다")
    for ident in ids:
        if ident == "add-note":
            continue
        yield record("checks", checklist_id=ident, result="no_test", note="모의: 테스트가 없다")
    yield finish()


def code_review(ask):
    ids = ask.ids()
    for ident in ids:
        found = {"errors": [], "security": []}
        if ident == "title-into-page":
            yield tool("read_file", path="notes.py")
            yield problem("review-title-into-page-script", "vulnerability", "high", "제목의 태그가 화면에서 실행된다", locations=[place("notes.py", "<li>")],
                          checklist_id=ident)
            found["security"] = ["review-title-into-page-script"]
        if ident == "list-notes":
            yield problem("review-list-notes-order", "error", "low", "목록의 순서가 바뀐다", locations=[place("notes.py", "json.dumps(NOTES)")], checklist_id=ident)
            found["errors"] = ["review-list-notes-order"]
        if ident == "add-note":
            yield problem("review-add-note-length", "error", "medium", "길이를 적지 않은 요청에 답하지 않는다", locations=[place("notes.py", "Content-Length\"]")],
                          checklist_id=ident)
            found["errors"] = ["review-add-note-length", "test-add-note-empty-title"]
        if ident == "notes-page":
            yield problem("review-notes-page-paging", "improvement", "low", "목록을 나누어 보여 주면 좋다", locations=[place("notes.py", "def page")],
                          checklist_id=ident)
        for focus, problems in found.items():
            extra = {"problem_ids": problems} if problems else {}
            path = "tools/count/main.go" if ident == "count-command" else "notes.py"
            yield record("checks", checklist_id=ident, focus=focus, result="problem" if problems else "clear", files=[path], note="모의: 정해 둔 답", **extra)
    yield finish()


def conformance(ask):
    for ident in ask.ids():
        if ident == "reject-empty-title":
            yield record("checks", promise_id=ident, result="different", locations=[place("notes.py", "def add")],
                         problem_ids=["test-add-note-empty-title"], note="모의: 빈 제목을 저장한다")
        elif ident == "export-notes":
            yield tool("search", text="--export")
            yield problem("doc-export-notes-missing", "doc_gap", "medium", "내보내는 명령이 없다", locations=[place("README.md", "--export")], promise_id=ident)
            yield record("checks", promise_id=ident, result="missing", searched="--export", problem_ids=["doc-export-notes-missing"], note="모의: 코드에 없다")
        elif ident == "keep-notes":
            yield record("checks", promise_id=ident, result="not_tried", note="모의: 앱을 다시 시작해 봐야 안다")
        else:
            yield record("checks", promise_id=ident, result="met", locations=[place("notes.py", "/api/notes")], note="모의: 목록을 돌려준다")
    if "keep-notes" in ask.ids():
        yield from finish_in_part("모의: 다시 시작해 보지 않았다")
    else:
        yield finish()


def app(ask):
    started = yield tool("app_start", command="python3 notes.py", ready_url=BASE + "/api/notes")
    sent = yield tool("run", command=f"curl -s -i -X POST -d '{{\"title\": \"\"}}' {BASE}/api/notes", purpose="빈 제목을 보낸다")
    yield record("checks", id="empty-title-over-http", checklist_id="add-note", result="fail", action="모의: 빈 제목을 보낸다", expected="모의: 400",
                 actual="모의: 201", evidence=[number(sent)], problem_ids=["test-add-note-empty-title"])
    page = yield tool("run", command=f"curl -s {BASE}/", purpose="첫 화면의 HTML")
    if "<form" in page:
        for ident in ("notes-page", "note-form"):
            yield record("checks", id="see-" + ident, checklist_id=ident, result="pass", action="모의: 첫 화면을 받는다", expected="모의: 적는 칸", actual="모의: 적는 칸이 있다",
                         evidence=[number(page)])
    elif ask.can("browser"):
        yield tool("browser", action="open", url=BASE + "/")
        shot = yield tool("browser", action="screenshot", name="notes-page")
        # More pictures than a conversation is shown.
        for more in range(2, PICTURES + 1):
            yield tool("browser", action="screenshot", name=f"notes-page-again-{more}")
        yield problem("app-notes-page-no-form", "error", "medium", "화면에 메모를 적는 칸이 없다", evidence=[number(shot)], checklist_id="notes-page")
        yield record("checks", id="open-page", checklist_id="notes-page", result="fail", action="모의: 첫 화면을 연다", expected="모의: 적는 칸", actual="모의: 목록만 있다",
                     evidence=[number(shot)], screenshot="notes-page", problem_ids=["app-notes-page-no-form"])
    else:
        yield problem("app-notes-page-no-form", "error", "medium", "화면에 메모를 적는 칸이 없다", evidence=[number(page)], checklist_id="notes-page")
        yield record("checks", id="open-page", checklist_id="notes-page", result="fail", action="모의: 첫 화면을 받는다", expected="모의: 적는 칸", actual="모의: 목록만 있다",
                     evidence=[number(page)], problem_ids=["app-notes-page-no-form"])
    listed = yield tool("run", command=f"curl -s {BASE}/api/notes", purpose="목록을 받는다")
    yield record("checks", id="list-over-http", checklist_id="list-notes", result="pass", action="모의: 목록을 받는다", expected="모의: 적은 메모", actual="모의: 적은 메모",
                 evidence=[number(listed)])
    yield record("checks", id="script-title", checklist_id="title-into-page", result="not_tried", note="모의: 코드 검토에서 보았다")
    if ask.knows("count-command"):
        yield record("checks", id="count-run", checklist_id="count-command", result="not_tried", note="모의: 빌드하지 않았다")
    yield tool("stop", id=number(started))
    yield from finish_in_part("모의: 세는 명령을 써 보지 않았다")


def load(ask):
    started = yield tool("app_start", command="python3 notes.py", ready_url=BASE + "/api/notes")
    pressed = yield tool("run", purpose="메모 다섯을 함께 남기고 목록을 받는다", command=(
        f"for i in 1 2 3 4 5; do curl -s -o /dev/null -X POST -d '{{\"title\": \"함께\"}}' {BASE}/api/notes & done; wait; curl -s {BASE}/api/notes"))
    yield record("concurrent_checks", id="notes-together", checklist_id="add-note", result="correct", action="모의: 메모 다섯을 함께 남긴다",
                 expected="모의: 메모 다섯", actual="모의: 메모 다섯", evidence=[number(pressed)])
    for together in (2, 8):
        measured = yield tool("load", url=BASE + "/api/notes", concurrency=together, requests=40)
        numbers = json.loads(measured[measured.index("{"):measured.rindex("}") + 1])
        yield record("measurements", command_id=number(measured), checklist_id="list-notes", target="모의: GET /api/notes", concurrency=together,
                     requests=numbers["requests"], failures=numbers["failures"], p50_ms=numbers["p50_ms"], p95_ms=numbers["p95_ms"])
    yield tool("run", command=f"curl -s -X POST -d '{{\"title\": \"남을 메모\"}}' {BASE}/api/notes", purpose="메모 하나를 남긴다")
    yield tool("stop", id=number(started))
    again = yield tool("app_start", command="python3 notes.py", ready_url=BASE + "/api/notes")
    left = yield tool("run", command=f"curl -s {BASE}/api/notes", purpose="다시 시작한 뒤의 목록")
    yield problem("load-notes-lost-on-restart", "error", "critical", "다시 시작하면 메모가 사라진다", evidence=[number(left)], checklist_id="add-note",
                  promise_id="keep-notes")
    yield record("restart_checks", id="notes-after-restart", stored="모의: 메모", result="data_lost", evidence=[number(left)],
                 problem_ids=["load-notes-lost-on-restart"], note="모의: 목록이 비었다")
    yield tool("stop", id=number(again))
    yield finish()


# The verdicts a report has to tell apart: a problem shown to happen, one read in the code, one that was
# wrong and one nobody could settle. A problem not named here is confirmed by its code.
VERDICTS = {"test-add-note-empty-title": "reproduced", "review-list-notes-order": "wrong", "review-add-note-length": "unconfirmed",
            "load-notes-lost-on-restart": "reproduced", "app-notes-page-no-form": "reproduced"}
# How often each happens to the recheck; one not named here happens often. SELDOM are the ones the report folds:
# the two that are severe stand with the others although they are rare.
OCCURS = {"test-add-note-empty-title": "rare", "review-title-into-page-script": "rare", "review-notes-page-paging": "sometimes",
          "review-add-note-length": "rare", "doc-export-notes-missing": "rare", "structure-title-shown-differs": "none"}
SELDOM = {"error": ["review-add-note-length"], "vulnerability": [], "doc_gap": ["doc-export-notes-missing"], "improvement": ["structure-title-shown-differs"]}
# What CHANGED fixed, with the line that shows it.
FIXED = {"app-notes-page-no-form": place("notes.py", "<h1>메모</h1>")}


def recheck(ask):
    def judge(**entry):
        call = record("verdicts", **entry)
        if "# 대조할 반박 근거" in ask.prompt:
            seen = "모의: 입력란을 표시한다" if entry["verdict"] == "fixed" else "모의: 입력된 순서를 지킨다"
            call["arguments"]["comparison"] = dict(
                condition="모의 단계 모델이 정해 둔 조건", impact="모의 단계 모델이 정해 둔 영향",
                path="모의: notes.py에서 메모 목록을 연다", observed=seen,
            )
        return call

    if "# 대조할 반박 근거" in ask.prompt:
        yield tool("read_file", path="notes.py")
    for ident in ask.ids():
        if ident in FIXED and ask.moved():
            yield judge(problem_id=ident, verdict="fixed", occurs="none", reason="모의: 화면에 적는 칸이 생겼다", locations=[FIXED[ident]])
            continue
        verdict = VERDICTS.get(ident, "confirmed_by_code")
        entry = {"problem_id": ident, "verdict": verdict, "occurs": OCCURS.get(ident, "usual"), "reason": "모의: 정해 둔 답"}
        if verdict == "reproduced" and ask.can("run"):
            shown = yield tool("run", command="python3 -c 'import notes; notes.add(\"\"); print(notes.NOTES)'", purpose="다시 해 본다")
            entry.update(evidence=[number(shown)], broken_promise="", user_harm="모의: 잘못된 메모가 남는다")
        elif verdict == "reproduced":
            entry.update(verdict="unconfirmed", reason="모의: 명령을 돌릴 수 없어 다시 해 보지 못했다")
        elif verdict == "confirmed_by_code":
            where = place("tools/count/main.go", "cannot read") if ident.startswith("static-") else \
                place("README.md", "--export") if ident.startswith("doc-") else place("notes.py", "<li>")
            # A format mistake breaks no promise and harms no user: the report shows it as something to improve.
            entry.update(locations=[where], broken_promise="" if ident.startswith("static-") else "모의: 화면은 메모를 보여 준다",
                         user_harm="" if ident.startswith("static-") else "모의: 남의 글이 실행된다")
        elif verdict == "wrong":
            entry.update(locations=[place("notes.py", "NOTES.append")])
        yield judge(**entry)
    yield finish()


def summary(ask):
    for item in ("overview", "error", "vulnerability", "implementation", "doc_gap", "improvement", "not_done"):
        answer = yield record("texts", item=item, text=f"모의: {item} 항목의 설명이다.")
        if "refused: form_words" in answer:
            yield record("texts", item=item, text="모의: 이 항목의 설명이다.")
    # One that is rare is none of the candidates: it is sent back.
    for order, ident in enumerate(["doc-export-notes-missing", *ask.candidates()[:3]]):
        yield record("priorities", order=max(order, 1), problem_id=ident, reason="모의: 먼저 볼 문제")
    yield finish()


STAGES = (environment, documents, build, static_analysis, structure, checklist, test, code_review, conformance, app, load, recheck, summary)


def titles() -> dict[str, str]:
    """The guide's name of each stage, by its id."""
    return {s["id"]: s["title"] for s in json.loads(GUIDE.read_text())["stages"]}


def stage_of(prompt: str) -> str:
    """The stage a request is about: its last lines name it. "" for another request."""
    found = re.findall(r'^지금 단계는 "(.+)"이다\.', prompt, re.M)
    return next((ident for ident, title in titles().items() if found and title == found[-1]), "")


def next_call(prompt: str, offered: list[str], results: list[str]) -> dict | None:
    """The tool call that follows results, or None once the stage is finished."""
    plan = next((f for f in STAGES if f.__name__ == stage_of(prompt)), None)
    if plan is None:
        return None
    steps = plan(Ask(prompt, offered))
    try:
        call = next(steps)
        for result in results:
            call = steps.send(result)
    except StopIteration:
        return None
    return call


def write_project(directory: Path, files: dict[str, str] = PROJECT) -> None:
    for name, text in files.items():
        path = directory / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

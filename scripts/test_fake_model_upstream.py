#!/usr/bin/env python3
"""Tests of the fake model provider (scripts/fake_model_upstream.py): the shape of its answers on the
three endpoints, the questions of `codeye model probe`, and the scripted stages (TC-1717).
Loopback only; no model and no key."""
from __future__ import annotations

import http.client
import json
import sys
import tempfile
import threading
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_model_upstream as f  # noqa: E402
import fake_stage_model as stage_model  # noqa: E402

SUM = "Add 2 and 3. Answer with the sum only."
FILE = "Read the file probe/numbers.txt with the codeye_read_file tool. It holds two numbers. Answer with their sum only."


def request(api: str, text: str, tools: bool = False, results: tuple[str, ...] = ()) -> dict:
    """A request of one API that asks text, offers the file tool and carries results."""
    if api == "responses":
        items = [{"role": "user", "content": [{"type": "input_text", "text": text}]}]
        for i, r in enumerate(results):
            items += [{"type": "function_call", "call_id": f"c{i}", "name": "codeye_read_file", "arguments": "{}"},
                      {"type": "function_call_output", "call_id": f"c{i}", "output": r}]
        return {"model": "m", "input": items, "max_output_tokens": 64, "tools": [{"type": "function", "name": "codeye_read_file"}] if tools else []}
    messages = [{"role": "user", "content": [{"type": "text", "text": text}]}]
    if api == "messages":
        for i, r in enumerate(results):
            messages += [{"role": "assistant", "content": [{"type": "tool_use", "id": f"t{i}", "name": "codeye_read_file", "input": {}}]},
                         {"role": "user", "content": [{"type": "tool_result", "tool_use_id": f"t{i}", "content": r}]}]
        return {"model": "m", "max_tokens": 64, "system": "be brief", "messages": messages, "tools": [{"name": "codeye_read_file"}] if tools else []}
    messages += [{"role": "tool", "tool_call_id": f"t{i}", "content": r} for i, r in enumerate(results)]
    return {"model": "m", "max_tokens": 64, "messages": messages,
            "tools": [{"type": "function", "function": {"name": "codeye_read_file"}}] if tools else []}


def said(api: str, body: dict) -> tuple[dict | None, str]:
    """(tool call or None, text) of a reply."""
    if api == "responses":
        item = body["output"][0]
        if item["type"] == "function_call":
            return {"name": item["name"], "arguments": json.loads(item["arguments"])}, ""
        return None, item["content"][0]["text"]
    if api == "messages":
        block = body["content"][1]
        return ({"name": block["name"], "arguments": block["input"]}, "") if block["type"] == "tool_use" else (None, block["text"])
    message = body["choices"][0]["message"]
    if message.get("tool_calls"):
        call = message["tool_calls"][0]["function"]
        return {"name": call["name"], "arguments": json.loads(call["arguments"])}, ""
    return None, message["content"]


class AnswerTest(unittest.TestCase):
    def test_probe_questions_on_every_endpoint(self):
        for api in f.REPLIES:
            with self.subTest(api):
                fake = f.FakeUpstream()
                ask = lambda *args, **kw: said(api, fake.respond(request(api, *args, **kw), api)[1])  # noqa: E731
                self.assertEqual(ask(SUM), (None, "5"))
                self.assertEqual(ask(FILE, tools=True), ({"name": "codeye_read_file", "arguments": {"path": "probe/numbers.txt"}}, ""))
                self.assertEqual(ask(FILE, tools=True, results=("1: 17\n2: 25",)), (None, "42"))
                # A request that does not offer the tool gets no call.
                self.assertEqual(ask(FILE), (None, f.TEXT))
                self.assertEqual(ask("something else"), (None, f.TEXT))

    def test_failing_modes(self):
        for mode, (status, messages_type, openai_type) in f.FAILURES.items():
            fake = f.FakeUpstream(mode)
            code, body = fake.respond(request("messages", SUM), "messages")
            self.assertEqual((code, body["type"], body["error"]["type"]), (status, "error", messages_type))
            code, body = fake.respond(request("responses", SUM))
            self.assertEqual((code, body["error"]["type"]), (status, openai_type))


    def test_requests_with_too_many_pictures(self):
        """TC-1829: the number may change while the server runs."""
        tmp = tempfile.TemporaryDirectory(prefix="fake-pictures-")
        self.addCleanup(tmp.cleanup)
        most = Path(tmp.name) / "most"
        fake = f.FakeUpstream(max_pictures_file=most)
        parts = {"responses": {"type": "input_image", "image_url": "data:x"}, "messages": {"type": "image", "source": {"type": "base64"}},
                 "chat": {"type": "image_url", "image_url": {"url": "data:x"}}}
        for api, part in parts.items():
            body = request(api, SUM)
            body["input" if api == "responses" else "messages"][0]["content"] += [part, part]
            for number, status in (("2", 200), ("1", 400)):
                most.write_text(number)
                self.assertEqual(fake.respond(body, api)[0], status, (api, number))


class ServerTest(unittest.TestCase):
    def serve(self, dump=None) -> int:
        server = f.make_server(f.FakeUpstream("normal", dump))
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        return server.server_address[1]

    def post(self, port: int, path: str, body: dict, **headers) -> tuple[int, str, str]:
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        conn.request("POST", path, json.dumps(body), {"Content-Type": "application/json", **headers})
        response = conn.getresponse()
        out = response.status, response.getheader("Content-Type"), response.read().decode()
        conn.close()
        return out

    def test_streams_carry_the_same_answer(self):
        """OpenCode's providers ask for a stream: it holds the events of the same reply."""
        port = self.serve()
        paths = {"responses": "/v1/responses", "messages": "/v1/messages?beta=true", "chat": "/v1/chat/completions"}
        for api, path in paths.items():
            for text, tools in ((SUM, False), (FILE, True)):
                with self.subTest(api, tools=tools):
                    body = request(api, text, tools)
                    status, kind, whole = self.post(port, path, body)
                    self.assertEqual((status, kind), (200, "application/json"))
                    call, answer = said(api, json.loads(whole))
                    status, kind, stream = self.post(port, path, dict(body, stream=True))
                    self.assertEqual((status, kind), (200, "text/event-stream"))
                    events = [json.loads(line[6:]) for line in stream.splitlines() if line.startswith("data: ") and line != "data: [DONE]"]
                    if api == "responses":
                        self.assertEqual((events[0]["type"], events[-1]["type"]), ("response.created", "response.completed"))
                        got = "".join(e["delta"] for e in events if e["type"].endswith(".delta"))
                    elif api == "messages":
                        self.assertEqual((events[0]["type"], events[-1]["type"]), ("message_start", "message_stop"))
                        got = "".join(e["delta"].get("text", e["delta"].get("partial_json", "")) for e in events if e["type"] == "content_block_delta")
                        stop = next(e for e in events if e["type"] == "message_delta")
                        self.assertEqual(stop["delta"]["stop_reason"], "tool_use" if call else "end_turn")
                    else:
                        self.assertTrue(stream.endswith("data: [DONE]\n\n"))
                        deltas = [c["delta"] for e in events for c in e["choices"]]
                        got = "".join(d.get("content") or "".join(t["function"]["arguments"] for t in d.get("tool_calls", [])) for d in deltas)
                    self.assertEqual(json.loads(got) if call else got, call["arguments"] if call else answer)
        self.assertEqual(self.post(port, "/v1/other", {})[0], 404)

    def test_dump_keeps_headers_without_credentials(self):
        tmp = tempfile.TemporaryDirectory(prefix="fake-dump-")
        self.addCleanup(tmp.cleanup)
        dump = Path(tmp.name)
        body = request("messages", SUM)
        secret = "sk-" + "secret-value"
        self.post(self.serve(dump), "/v1/messages", body, **{"x-api-key": secret, "Authorization": "Bearer " + secret, "anthropic-beta": "one"})
        self.assertEqual(json.loads((dump / "0001.json").read_text()), body)
        headers = (dump / "0001.headers").read_text()
        self.assertEqual(json.loads(headers)["anthropic-beta"], "one")
        self.assertNotIn(secret, headers)


class StageModel(unittest.TestCase):
    """TC-1717: the scripted mock of a stage analysis."""

    TOOLS = [{"type": "function", "name": "codeye_" + n} for n in
             ("list_files", "read_file", "search", "run", "output", "stop", "app_start", "browser", "load", "write_file", "record", "records", "finish")]

    def talk(self, stage, share="", tools=None):
        """Every call the fake makes for a stage, each answered as the platform would, and its closing text."""
        upstream = f.FakeUpstream()
        prompt = "F1 go.vet printf tools/count/main.go:13 medium x\nF2 go.vet assign tools/count/main.go:16 medium x\n" + share
        prompt += f'\n\n지금 단계는 "{stage_model.titles()[stage]}"이다. 이 단계의 일만 하고, 기록한 다음 codeye_finish로 끝내라.'
        items, calls = [{"role": "user", "content": [{"type": "input_text", "text": prompt}]}], []
        while len(calls) < 100:
            _, body = upstream.respond({"input": items, "tools": self.TOOLS if tools is None else tools, "model": "m", "max_output_tokens": 100})
            answer = body["output"][0]
            if answer["type"] != "function_call":
                return calls, answer["content"][0]["text"]
            calls.append((answer["name"], json.loads(answer["arguments"])))
            result = f'C{len(calls)}: exit code 0 after 1s\n{{"requests": 40, "failures": 0, "p50_ms": 1, "p95_ms": 2}}'
            items += [answer, {"type": "function_call_output", "call_id": answer["call_id"], "output": result}]
        self.fail(f"{stage} does not end")

    def test_every_stage_records_and_finishes(self):
        self.assertEqual([p.__name__ for p in stage_model.STAGES], list(stage_model.titles()))
        for stage in stage_model.titles():
            with self.subTest(stage):
                calls, last = self.talk(stage, "이 대화는 다음만 맡는다: add-note, title-into-page")
                self.assertEqual(calls[-1][0], "codeye_finish")
                self.assertEqual([c for c in calls if c[0] == "codeye_finish"], calls[-1:])
                self.assertTrue(any(name == "codeye_record" for name, _ in calls))
                self.assertEqual(last, f.TEXT)

    def test_a_share_is_all_a_conversation_records(self):
        calls, _ = self.talk("recheck", "이 대화는 다음만 맡는다: review-list-notes-order")
        self.assertEqual([a["entry"]["problem_id"] for name, a in calls if name == "codeye_record"], ["review-list-notes-order"])

    def test_a_saved_list_is_added_to(self):
        """TC-1739: told of a saved list, the mock tries a removed item and a person's words, and adds the new item."""
        calls, _ = self.talk("checklist", "저장된 점검 목록 1개. 이미 기록되어 있으니 달라진 것만 다시 기록한다")
        self.assertEqual([a["entry"]["id"] for name, a in calls if name == "codeye_record"], ["count-command", "notes-page", "note-form"])
        lines = {name: len(text.splitlines()) for name, text in stage_model.CHANGED.items()}
        self.assertEqual(lines, {"notes.py": len(stage_model.PROJECT["notes.py"].splitlines())})
        self.assertIn("<form", stage_model.CHANGED["notes.py"])

    def test_other_requests_are_answered_as_before(self):
        self.assertEqual(stage_model.stage_of("a request of something else"), "")
        self.assertEqual(self.talk("summary", tools=[]), ([], f.TEXT))


if __name__ == "__main__":
    unittest.main()

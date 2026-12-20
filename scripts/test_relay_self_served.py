#!/usr/bin/env python3
"""Tests of the budget relay's self-served upstream (scripts/model_budget_relay.py
--served-model): a model the operator serves behind an OpenAI-compatible
/chat/completions endpoint, stood in for by scripts/fake_model_upstream.py on
loopback. No real endpoint, no key and no billable call.

Run: python3 -m unittest discover -s scripts -p test_relay_self_served.py -v
"""
from __future__ import annotations

import http.client
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
import unittest

SCRIPTS = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS))
import fake_model_upstream as fake_upstream  # noqa: E402
import model_budget_relay as g  # noqa: E402
import quality_eval  # noqa: E402

MODEL = "Local LLM"
PROVIDER = "local"
TOKEN = "tok-served-" + "0123456789abcdef" + "0123456789"
SESSION = "ses_served0123456789abcdef"
# A key assembled from parts: no key-shaped literal sits in the source.
KEY = "-".join(["local", "test", "key", "0123456789"])
PROMPT = "Role: investigate\nReturn candidates.\n<review-input>\n{\"scope\": {}}\n</review-input>"
TOOLS = [{"type": "function", "function": {"name": n, "description": "platform tool " + n,
                                           "parameters": {"type": "object", "properties": {}}}} for n in g.EXPLORE_TOOLS]
# A direct review session's declaration: the read tools and the finding submission.
SESSION_TOOLS = TOOLS + [{"type": "function", "function": {"name": "codeye_submit_finding", "description": "submit one finding",
                                                           "parameters": {"type": "object", "properties": {}}}}]


def submit_call(ident: str = "call_submit_1", title: str = "Unclosed file") -> dict:
    return {"id": ident, "type": "function",
            "function": {"name": "codeye_submit_finding", "arguments": json.dumps({"title": title})}}


def declaration(port: int, key: str | None = KEY, new_format: bool = True, base: str | None = None) -> str:
    url = base or f"http://127.0.0.1:{port}/v1"
    settings = {"baseURL": url, **({"apiKey": key} if key else {})}
    if new_format:
        return json.dumps({"providers": {PROVIDER: {"settings": settings, "models": [{"id": MODEL, "name": MODEL}]}}})
    return json.dumps({"provider": {PROVIDER: {"options": settings}}})


def write_private(path: Path, text: str, mode: int = 0o600) -> None:
    path.write_text(text)
    path.chmod(mode)


def chat_request(*messages, tools=True, **extra) -> dict:
    body = {"model": MODEL, "max_tokens": 4096, "stream": False,
            "messages": list(messages) or [{"role": "user", "content": PROMPT}]}
    if tools:
        body["tools"] = TOOLS
        body["tool_choice"] = "auto"
    body.update(extra)
    return body


class ServedCase(unittest.TestCase):
    plan = "explore"
    mode = "normal"
    forbidden_text = None

    def setUp(self):
        self.dir = tempfile.TemporaryDirectory(prefix="relay-served-")
        root = Path(self.dir.name)
        self.dump = root / "dump"
        self.dump.mkdir()
        self.fake = fake_upstream.FakeUpstream(self.mode, self.dump, tools=self.plan)
        self.fake.expect_bearer = KEY
        self.server = fake_upstream.make_server(self.fake)
        threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.config = root / "opencode.json"
        write_private(self.config, declaration(self.server.server_address[1]))
        self.ledger_path = str(root / "ledger.jsonl")
        self.ledger = g.Ledger(self.ledger_path, cap_microusd=0, upstream_kind=g.SELF_SERVED_KIND,
                               served={"provider": PROVIDER, "model": MODEL})
        self.events = []
        forbidden = None
        if self.forbidden_text:
            doc = {"schema": g.FORBIDDEN_SCHEMA, "version": g.FORBIDDEN_VERSION, "normalization": g.FORBIDDEN_NORMALIZATION,
                   "entries": [{"id": "leak-1", "text": self.forbidden_text, "mode": "substring"}]}
            forbidden = g.ForbiddenPhrases(json.dumps(doc).encode())
            self.ledger.note_forbidden(forbidden)
        self.gateway = g.Gateway(model=MODEL, ledger=self.ledger, token=TOKEN, log=self.events.append,
                                 upstream=g.ServedUpstream(str(self.config), PROVIDER), max_input_bytes=1 << 20,
                                 served_provider=PROVIDER, forbidden=forbidden, max_output_tokens=8192)
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()

    def tearDown(self):
        self.relay.shutdown()
        self.relay.server_close()
        self.server.shutdown()
        self.server.server_close()
        self.ledger.close()
        self.dir.cleanup()

    def post(self, body, session=SESSION, headers=None):
        hdrs = {"Content-Type": "application/json", "Authorization": "Bearer " + TOKEN}
        if session:
            hdrs["X-Opencode-Session-Id"] = session
        hdrs.update(headers or {})
        connection = http.client.HTTPConnection("127.0.0.1", self.relay.server_address[1], timeout=30)
        connection.request("POST", "/v1/chat/completions", json.dumps(body), hdrs)
        response = connection.getresponse()
        data = response.read()
        connection.close()
        return response.status, data

    def records(self):
        return [json.loads(line) for line in Path(self.ledger_path).read_text().splitlines()]

    def dumped(self):
        return [json.loads(p.read_text()) for p in sorted(self.dump.glob("*.json"))]


class DeclarationTests(unittest.TestCase):
    def test_served_model_refuses_metered_providers_and_needs_the_declaration(self):
        self.assertEqual(g.parse_served_model("local/Local LLM", "local"), ("local", "Local LLM"))
        for provider in ("openai", "anthropic", "opencode", "codeye-gateway", "OpenAI"):
            with self.assertRaises(ValueError, msg=provider):
                g.parse_served_model(provider + "/some-model", provider)
        for spec, declared in (("local/Local LLM", None), ("local/Local LLM", "other"), ("local", "local"),
                               ("local/ Local", "local"), ("local/Local  LLM", "local"), ("/model", ""), ("local/", "local")):
            with self.assertRaises(ValueError, msg=spec):
                g.parse_served_model(spec, declared)

    def test_declaration_reads_both_configuration_formats_and_comments(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as root:
            path = Path(root) / "cfg.json"
            for new_format in (True, False):
                write_private(path, declaration(1234, new_format=new_format))
                self.assertEqual(g.read_declaration(str(path), PROVIDER), ("http://127.0.0.1:1234/v1", KEY))
            write_private(path, '// operator notes\n{ /* c */ "providers": {"local": {"settings": '
                                '{"baseURL": "http://127.0.0.1:1234/v1", "apiKey": "' + KEY + '",},},},}\n')
            self.assertEqual(g.read_declaration(str(path), PROVIDER)[1], KEY)
            write_private(path, declaration(1234, key=None))
            self.assertEqual(g.read_declaration(str(path), PROVIDER)[1], None)

    def test_declaration_refuses_open_files_metered_hosts_and_references(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as root:
            path = Path(root) / "cfg.json"
            write_private(path, declaration(1234), mode=0o644)
            with self.assertRaisesRegex(ValueError, "chmod 600"):
                g.read_declaration(str(path), PROVIDER)
            for base in ("https://api.openai.com/v1", "https://eu.api.anthropic.com/v1", "https://opencode.ai/zen/v1",
                         "ftp://127.0.0.1/v1", "http://user@127.0.0.1/v1", "http://127.0.0.1/v1?x=1"):
                write_private(path, declaration(1234, base=base))
                with self.assertRaises(ValueError, msg=base):
                    g.read_declaration(str(path), PROVIDER)
            write_private(path, declaration(1234, key="{env:LOCAL_KEY}"))
            with self.assertRaisesRegex(ValueError, "reference"):
                g.read_declaration(str(path), PROVIDER)
            write_private(path, declaration(1234))
            with self.assertRaisesRegex(ValueError, "no settings for the provider"):
                g.read_declaration(str(path), "other")

    def test_ledgers_of_the_two_kinds_are_never_shared(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as root:
            served = os.path.join(root, "served.jsonl")
            g.Ledger(served, cap_microusd=0, upstream_kind=g.SELF_SERVED_KIND,
                     served={"provider": PROVIDER, "model": MODEL}).close()
            with self.assertRaises(g.LedgerError):
                g.Ledger(served, upstream_kind=g.SELF_SERVED_KIND, served={"provider": PROVIDER, "model": "Other"})
            with self.assertRaises(g.LedgerError):
                g.Ledger(served, upstream_kind=g.OPENAI, model="gpt-6.1-terra")
            with self.assertRaises(g.LedgerError):
                g.Ledger(served, upstream_kind=g.TEST_UPSTREAM_KIND, served={"provider": PROVIDER, "model": MODEL})
            metered = os.path.join(root, "metered.jsonl")
            g.Ledger(metered, cap_microusd=1_000_000, upstream_kind=g.OPENAI, model="gpt-6.1-terra").close()
            with self.assertRaises(g.LedgerError):
                g.Ledger(metered, upstream_kind=g.SELF_SERVED_KIND, served={"provider": PROVIDER, "model": MODEL})
            # A report of either needs no declaration.
            g.Ledger(served, create=False).close()

    def test_gateway_refuses_a_metered_provider(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as root:
            ledger = g.Ledger(os.path.join(root, "l.jsonl"), cap_microusd=0, upstream_kind=g.SELF_SERVED_KIND,
                              served={"provider": PROVIDER, "model": MODEL})
            for provider in ("openai", "anthropic", "opencode", "codeye-gateway"):
                with self.assertRaises(ValueError, msg=provider):
                    g.Gateway(model=MODEL, ledger=ledger, token=TOKEN, upstream=g.LoopbackServedUpstream(9),
                              served_provider=provider)
            ledger.close()


class ServedRoundTripTests(ServedCase):
    def test_plain_request_is_recorded_unpriced_and_sent_with_the_key_and_a_generic_client_name(self):
        status, data = self.post(chat_request(tools=False))
        self.assertEqual(status, 200, data)
        reply = json.loads(data)
        self.assertEqual(reply["model"], MODEL)
        self.assertEqual(reply["choices"][0]["finish_reason"], "stop")
        self.assertEqual(reply["choices"][0]["message"]["reasoning_content"], "fake reasoning")
        reserve = next(r for r in self.records() if r["type"] == "reserve")
        self.assertEqual((reserve["api"], reserve["reserved_microusd"], reserve["tools"], reserve["turn"]),
                         ("chat_tools", 0, 0, 1))
        self.assertEqual(reserve["role_hint"], "investigate")
        settle = next(r for r in self.records() if r["type"] == "settle")
        self.assertEqual((settle["status"], settle["charged_microusd"]), ("ok", 0))
        headers = json.loads(next(self.dump.glob("*.headers")).read_text())
        self.assertEqual(headers["user-agent"], g.SERVED_USER_AGENT)
        self.assertNotIn("authorization", headers)  # a dump never keeps the credential
        # No key anywhere in what the relay wrote.
        self.assertNotIn(KEY, Path(self.ledger_path).read_text())
        self.assertNotIn(KEY, json.dumps(self.events))

    def test_the_key_is_read_again_at_every_call(self):
        self.assertEqual(self.post(chat_request(tools=False))[0], 200)
        rotated = "-".join(["local", "rotated", "key", "9876543210"])
        write_private(self.config, declaration(self.server.server_address[1], key=rotated))
        self.fake.expect_bearer = rotated
        self.assertEqual(self.post(chat_request(tools=False))[0], 200)
        self.fake.expect_bearer = "-".join(["local", "other", "key", "1111111111"])
        status, data = self.post(chat_request(tools=False))
        self.assertEqual(status, 424, data)  # the endpoint's 401, not retried, not a success
        self.assertEqual(json.loads(data)["error"]["upstream_status"], 401)

    def test_exploring_round_trip_declares_the_tools_and_is_attributed(self):
        status, data = self.post(chat_request())
        self.assertEqual(status, 200, data)
        first = json.loads(data)["choices"][0]
        self.assertEqual(first["finish_reason"], "tool_calls")
        call = first["message"]["tool_calls"][0]
        self.assertEqual(call["function"]["name"], "codeye_list_files")
        second = chat_request({"role": "user", "content": PROMPT},
                              {"role": "assistant", "content": None, "reasoning_content": "fake reasoning",
                               "tool_calls": [call]},
                              {"role": "tool", "tool_call_id": call["id"], "content": "src/main.go\nREADME.md"})
        status, data = self.post(second)
        self.assertEqual(status, 200, data)
        self.assertEqual(json.loads(data)["choices"][0]["finish_reason"], "tool_calls")
        reserves = [r for r in self.records() if r["type"] == "reserve"]
        self.assertEqual([(r["turn"], r["tools"], r["conversation"]) for r in reserves],
                         [(1, 3, SESSION), (2, 3, SESSION)])
        # The tools reached the upstream as declared, the tool result with its id.
        sent = self.dumped()
        self.assertEqual([t["function"]["name"] for t in sent[0]["tools"]], list(g.EXPLORE_TOOLS))
        self.assertEqual(sent[1]["messages"][-1], {"role": "tool", "tool_call_id": call["id"],
                                                   "content": "src/main.go\nREADME.md"})
        self.assertFalse(sent[0]["stream"])
        # The evaluation reads the same records: every exploring request carried the tools.
        requests = quality_eval.ledger_delta(self.records())["requests"]
        self.assertEqual(quality_eval.exploration_gap(requests, ("investigate",)), {})
        self.assertEqual(quality_eval.exploring_calls_offered(requests, ("investigate",)), 1)

    def test_request_of_an_exploring_role_without_the_tools_is_a_gap(self):
        self.assertEqual(self.post(chat_request(tools=False))[0], 200)
        requests = quality_eval.ledger_delta(self.records())["requests"]
        self.assertEqual(quality_eval.exploration_gap(requests, ("investigate",)),
                         {"investigate": {"requests": 1, "without_tools": 1}})

    def test_stream_carries_reasoning_and_tool_calls(self):
        status, data = self.post(chat_request(stream=True, stream_options={"include_usage": True}))
        self.assertEqual(status, 200, data)
        text = data.decode()
        self.assertTrue(text.endswith("data: [DONE]\n\n"))
        chunks = [json.loads(line[6:]) for line in text.splitlines() if line.startswith("data: {")]
        deltas = [c["choices"][0]["delta"] for c in chunks if c["choices"]]
        self.assertTrue(any(d.get("reasoning_content") == "fake reasoning" for d in deltas))
        self.assertTrue(any(d.get("tool_calls") for d in deltas))
        self.assertEqual(chunks[-1]["choices"], [])
        self.assertIn("usage", chunks[-1])
        self.assertEqual([c["choices"][0]["finish_reason"] for c in chunks if c["choices"]][-1], "tool_calls")

    def test_output_cap_and_effort_are_set_by_the_relay_and_the_client(self):
        self.assertEqual(self.post(chat_request(tools=False, max_tokens=100000, reasoning_effort="high"))[0], 200)
        sent = self.dumped()[0]
        self.assertEqual((sent["max_tokens"], sent["reasoning_effort"]), (8192, "high"))
        reserve = next(r for r in self.records() if r["type"] == "reserve")
        self.assertEqual((reserve["effort"], reserve["effort_source"], reserve["output_cap_requested"]), ("high", "client", 100000))
        status, data = self.post(chat_request(tools=False, reasoning_effort="turbo"))
        self.assertEqual((status, json.loads(data)["error"]["code"]), (400, "invalid_reasoning_effort"))

    def test_unknown_fields_are_dropped_and_other_tools_refused(self):
        self.assertEqual(self.post(chat_request(tools=False, temperature=0.5, top_p=1))[0], 200)
        self.assertEqual(self.dumped()[0].keys() & {"temperature", "top_p"}, set())
        reserve = next(r for r in self.records() if r["type"] == "reserve")
        self.assertEqual(reserve["dropped_keys"], ["temperature", "top_p"])
        calls_before = self.fake.calls
        body = chat_request()
        body["tools"] = [{"type": "function", "function": {"name": "read", "parameters": {}}}]
        status, data = self.post(body)
        self.assertEqual((status, json.loads(data)["error"]["code"]), (400, "tool_not_allowed"))
        unmatched = chat_request({"role": "user", "content": PROMPT}, {"role": "tool", "tool_call_id": "x", "content": "y"})
        self.assertEqual(json.loads(self.post(unmatched)[1])["error"]["code"], "tool_result_unmatched")
        self.assertEqual(self.fake.calls, calls_before)
        rejected = [r for r in self.records() if r["type"] == "rejected"]
        self.assertEqual([r["code"] for r in rejected], ["tool_not_allowed", "tool_result_unmatched"])
        self.assertTrue(all(r["api"] == "chat_tools" for r in rejected))


class ServedSessionToolTests(ServedCase):
    """A direct review session declares the read tools and codeye_submit_finding; the self-served
    front admits that declaration, the submission's calls and results, and nothing else."""

    def test_session_declaration_and_submission_history_are_forwarded(self):
        status, data = self.post(chat_request(tools=False) | {"tools": SESSION_TOOLS, "tool_choice": "auto"})
        self.assertEqual(status, 200, data)
        call = submit_call()
        body = chat_request({"role": "user", "content": PROMPT},
                            {"role": "assistant", "content": None, "tool_calls": [call]},
                            {"role": "tool", "tool_call_id": call["id"], "content": "stored finding 1"}, tools=False)
        body |= {"tools": SESSION_TOOLS, "tool_choice": "auto"}
        status, data = self.post(body)
        self.assertEqual(status, 200, data)
        sent = self.dumped()
        self.assertEqual(len(sent), 2)
        self.assertEqual([t["function"]["name"] for t in sent[0]["tools"]], [*g.EXPLORE_TOOLS, "codeye_submit_finding"])
        self.assertEqual(sent[1]["messages"][1]["tool_calls"][0]["function"]["name"], "codeye_submit_finding")
        self.assertEqual(sent[1]["messages"][2], {"role": "tool", "tool_call_id": call["id"], "content": "stored finding 1"})
        self.assertFalse([r for r in self.records() if r["type"] == "rejected"])
        # The turns are exploring turns of one conversation: they declared read tools.
        requests = quality_eval.ledger_delta(self.records())["requests"]
        self.assertEqual([(q["turn"], q["tools"]) for q in requests], [(1, 4), (2, 4)])
        self.assertTrue(all(quality_eval.exploring_turn(q) for q in requests))

    def test_submission_alone_and_other_tools_are_refused(self):
        for tools in (SESSION_TOOLS[3:], [*SESSION_TOOLS, {"type": "function", "function": {"name": "bash", "parameters": {}}}],
                      [SESSION_TOOLS[0], {"type": "function", "function": {"name": "codeye_write_file", "parameters": {}}}]):
            status, data = self.post(chat_request(tools=False) | {"tools": tools, "tool_choice": "auto"})
            self.assertEqual((status, json.loads(data)["error"]["code"]), (400, "tool_not_allowed"), tools)
        foreign = dict(submit_call(), function={"name": "bash", "arguments": "{}"})
        body = chat_request({"role": "user", "content": PROMPT},
                            {"role": "assistant", "content": None, "tool_calls": [foreign]},
                            {"role": "tool", "tool_call_id": foreign["id"], "content": "x"}, tools=False)
        status, data = self.post(body | {"tools": SESSION_TOOLS, "tool_choice": "auto"})
        self.assertEqual((status, json.loads(data)["error"]["code"]), (400, "tool_not_allowed"))
        self.assertEqual(self.fake.calls, 0)
        rejected = [r for r in self.records() if r["type"] == "rejected"]
        self.assertEqual([r["code"] for r in rejected], ["tool_not_allowed"] * 4)

    def test_foreign_call_count_leaves_the_submission_out(self):
        prepared = {"has_tools": True}

        def reply(*names):
            calls = [{"id": f"call_{i}", "type": "function", "function": {"name": n, "arguments": "{}"}} for i, n in enumerate(names)]
            return json.dumps({"model": MODEL, "choices": [{"finish_reason": "tool_calls",
                                                            "message": {"content": None, "tool_calls": calls}}],
                               "usage": {"prompt_tokens": 1, "completion_tokens": 1}}).encode()
        outcome = g.evaluate_served(200, reply("codeye_read_source", "codeye_submit_finding"), prepared, MODEL)
        self.assertEqual((outcome["detail"]["tool_calls"], outcome["detail"]["foreign_tool_calls"]), (2, 0))
        outcome = g.evaluate_served(200, reply("codeye_submit_finding", "bash"), prepared, MODEL)
        self.assertEqual((outcome["detail"]["tool_calls"], outcome["detail"]["foreign_tool_calls"]), (2, 1))

    def test_paid_fronts_keep_their_rules(self):
        # The Messages front refuses the submission by name (two read tools and it stay under
        # that front's list length).
        claude = "claude-sonnet-5-5"
        tools = [{"name": n, "description": "d", "input_schema": {"type": "object"}, "eager_input_streaming": True}
                 for n in (*g.EXPLORE_TOOLS[:2], "codeye_submit_finding")]
        body = {"model": claude, "max_tokens": 1024, "tools": tools, "tool_choice": {"type": "auto"},
                "thinking": {"type": "adaptive"}, "messages": [{"role": "user", "content": PROMPT}]}
        with self.assertRaises(g.RequestRejected) as caught:
            g.prepare_front(json.dumps(body).encode(), body, {"anthropic-version": "2023-06-01", "X-Opencode-Session-Id": SESSION},
                            claude, 1 << 20, 4096)
        self.assertEqual((caught.exception.code, caught.exception.detail["tool"]), ("tool_not_allowed", "codeye_submit_finding"))
        # The paid chat completions path forwards text only: no tool declaration, no tool message.
        paid = "gpt-6.2-sol"
        call = submit_call()
        with self.assertRaises(g.RequestRejected) as caught:
            g.build_upstream_request({"model": paid, "messages": [{"role": "user", "content": PROMPT},
                                                                  {"role": "assistant", "content": None, "tool_calls": [call]}]},
                                     paid, 1 << 20)
        self.assertEqual(caught.exception.code, "tool_messages_not_supported")
        prepared = g.build_upstream_request({"model": paid, "tools": SESSION_TOOLS, "messages": [{"role": "user", "content": PROMPT}]},
                                            paid, 1 << 20)
        self.assertNotIn("tools", prepared["payload"])


class ServedLeakTests(ServedCase):
    forbidden_text = "answer-marker-phrase"

    def test_forbidden_phrase_in_the_submission_is_blocked(self):
        # The submission's description, a submitted finding's arguments and the stored result.
        description = [*TOOLS, {"type": "function", "function": {"name": "codeye_submit_finding",
                                                                  "description": "submit; " + self.forbidden_text}}]
        call = submit_call(title="the " + self.forbidden_text)
        argument = chat_request({"role": "user", "content": PROMPT},
                                {"role": "assistant", "content": None, "tool_calls": [call]},
                                {"role": "tool", "tool_call_id": call["id"], "content": "stored"}, tools=False)
        clean = submit_call()
        result = chat_request({"role": "user", "content": PROMPT},
                              {"role": "assistant", "content": None, "tool_calls": [clean]},
                              {"role": "tool", "tool_call_id": clean["id"], "content": "stored " + self.forbidden_text}, tools=False)
        for body in (chat_request(tools=False) | {"tools": description}, argument | {"tools": SESSION_TOOLS},
                     result | {"tools": SESSION_TOOLS}):
            status, data = self.post(body | {"tool_choice": "auto"})
            self.assertEqual((status, json.loads(data)["error"]["code"]), (403, g.BLOCKED_STATUS))
        self.assertEqual(self.fake.calls, 0)
        blocked = [r for r in self.records() if r["type"] == "blocked"]
        self.assertEqual([r["matches"] for r in blocked], [["leak-1"]] * 3)

    def test_forbidden_phrase_is_blocked_before_the_request_is_sent(self):
        body = chat_request({"role": "user", "content": PROMPT + "\nthe " + self.forbidden_text.upper() + " is here"})
        status, data = self.post(body)
        self.assertEqual((status, json.loads(data)["error"]["code"]), (403, g.BLOCKED_STATUS))
        self.assertEqual(self.fake.calls, 0)
        blocked = [r for r in self.records() if r["type"] == "blocked"]
        self.assertEqual((len(blocked), blocked[0]["matches"], blocked[0]["api"]), (1, ["leak-1"], "chat_tools"))
        self.assertFalse([r for r in self.records() if r["type"] == "reserve"])

    def test_forbidden_phrase_in_a_tool_result_is_blocked_too(self):
        status, data = self.post(chat_request())
        call = json.loads(data)["choices"][0]["message"]["tool_calls"][0]
        body = chat_request({"role": "user", "content": PROMPT},
                            {"role": "assistant", "content": None, "tool_calls": [call]},
                            {"role": "tool", "tool_call_id": call["id"], "content": "see " + self.forbidden_text})
        status, data = self.post(body)
        self.assertEqual((status, json.loads(data)["error"]["code"]), (403, g.BLOCKED_STATUS))
        self.assertEqual(self.fake.calls, 1)
        self.assertEqual(quality_eval.ledger_delta(self.records())["blocked"][0]["matches"], ["leak-1"])

    def test_clean_request_passes_beside_an_active_list(self):
        self.assertEqual(self.post(chat_request(tools=False))[0], 200)
        report = self.ledger.report()
        self.assertEqual((report["blocked_answer_leaks"], len(report["forbidden_lists"])), (0, 1))


class ServedUnavailableTests(ServedCase):
    mode = "unavailable"

    def test_maintenance_503_is_an_upstream_error_never_a_success_or_a_retry(self):
        status, data = self.post(chat_request(tools=False))
        self.assertEqual(status, 424, data)  # never a retryable status
        error = json.loads(data)["error"]
        self.assertEqual((error["code"], error["upstream_status"]), ("upstream_http_error", 503))
        self.assertEqual(self.fake.calls, 1)
        settle = next(r for r in self.records() if r["type"] == "settle")
        self.assertEqual((settle["status"], settle["detail"]["http_status"], settle["charged_microusd"]), ("http_error", 503, 0))
        # Three failures in a row halt the relay: the run stops instead of asking again and again.
        for _ in range(2):
            self.post(chat_request(tools=False))
        status, data = self.post(chat_request(tools=False))
        self.assertEqual((status, json.loads(data)["error"]["code"]), (402, "relay_halted"))
        self.assertEqual(self.fake.calls, 3)


class QualityEvaluationOnServedRelayTests(unittest.TestCase):
    """quality_eval on a self-served relay: nothing is priced, the tool front is accepted for
    direct reading, and every other relay check of the evaluation stays."""
    READY = {"model": MODEL, "pid": 1, "max_output_tokens": 16384, "max_input_bytes": 1 << 20,
             "upstream_deadline_s": 600.0, "script_sha256": g.script_sha256(), "tool_round_trips": "chat_tools",
             "served": {"provider": PROVIDER, "model": MODEL, "unmetered": True}}
    REPORT = {"relay_front": "chat_tools", "unmetered": True, "served": {"provider": PROVIDER, "model": MODEL},
              "remaining_microusd": 0, "max_requests": 5000, "requests": 0, "halted": False}
    EXPLORING = {"model_explore": True}

    def test_front_and_pricing(self):
        self.assertEqual(quality_eval.relay_front(self.READY), "chat_tools")
        prices, effort, rates = quality_eval.run_pricing(self.EXPLORING, self.READY, self.REPORT)
        self.assertEqual((prices, rates), ((0, 0), quality_eval.SERVED_RATES))
        with self.assertRaises(SystemExit):  # a metered ledger cannot serve this relay
            quality_eval.run_pricing(self.EXPLORING, self.READY, {**self.REPORT, "relay_front": "chat_completions"})

    def test_settings_check_keeps_the_limits_and_requires_the_declaration(self):
        quality_eval.check_relay_settings(self.EXPLORING, self.READY, None)
        quality_eval.check_relay_settings(None, self.READY, None)
        quality_eval.check_relay_settings({"model_effort": "xhigh"}, self.READY, None)  # a served model forwards its efforts
        for ready, text in (({**self.READY, "served": None}, "unmetered served provider"),
                            ({**self.READY, "max_input_bytes": 1000}, "--max-input-bytes"),
                            ({**self.READY, "max_output_tokens": 100}, "--max-output-tokens"),
                            ({**self.READY, "upstream_deadline_s": 5.0}, "--upstream-deadline"),
                            ({**self.READY, "script_sha256": "0" * 64}, "another scripts/model_budget_relay.py"),
                            ({**self.READY, "tool_round_trips": None, "served": None}, "relay only|tool front")):
            with self.subTest(text), self.assertRaisesRegex(SystemExit, text):
                quality_eval.check_relay_settings(self.EXPLORING, ready, None)
        with self.assertRaisesRegex(SystemExit, "turbo"):
            quality_eval.check_relay_settings({"model_effort": "turbo"}, self.READY, None)

    def test_nothing_is_reserved_and_the_request_limit_still_gates(self):
        est = quality_eval.estimate([], budget=self.EXPLORING, prices=(0, 0), front=dict(quality_eval.SERVED_RATES))
        self.assertEqual(est["upper"]["ledger_microusd"], 0)
        self.assertEqual(quality_eval.largest_reservation(self.EXPLORING, self.READY, (0, 0), dict(quality_eval.SERVED_RATES)), 0)
        self.assertEqual(quality_eval.budget_gate(est, self.REPORT, 0, 10, largest=0), [])
        full = {**self.REPORT, "requests": 4999}
        est["upper"]["calls"] = 50
        self.assertTrue(quality_eval.budget_gate(est, full, 0, 10, largest=0))

    def test_record_says_unmetered_and_names_no_endpoint(self):
        relay = {"front": "chat_tools", "served": dict(self.READY["served"])}
        record = quality_eval.self_served_record(relay, self.READY)
        self.assertTrue(record["unmetered"])
        self.assertEqual(record["served"], {"provider": PROVIDER, "model": MODEL, "unmetered": True})
        self.assertFalse(record["relay_checks"]["budget_reservation"])
        self.assertTrue(record["relay_checks"]["answer_list_scan"])
        text = json.dumps(record)
        self.assertNotIn("127.0.0.1", text)
        self.assertEqual(quality_eval.self_served_record({"front": "messages"}, {}), {})


class ServedCommandTests(unittest.TestCase):
    def run_relay(self, root: Path, *args: str, ready: bool = True):
        relay = subprocess.Popen([sys.executable, str(SCRIPTS / "model_budget_relay.py"), "--ledger", str(root / "l.jsonl"),
                                  "--ready-file", str(root / "ready.json"), *args],
                                 stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
        deadline = time.monotonic() + 20
        while ready and not (root / "ready.json").exists() and relay.poll() is None and time.monotonic() < deadline:
            time.sleep(0.05)
        return relay

    def test_command_refuses_a_metered_provider_and_an_undeclared_one(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as td:
            root = Path(td)
            write_private(root / "c.json", declaration(1234))
            for args in (["--served-model", "openai/gpt-x", "--unmetered", "openai", "--served-config-file", str(root / "c.json")],
                         ["--served-model", "local/Local LLM", "--served-config-file", str(root / "c.json")],
                         ["--served-model", "local/Local LLM", "--unmetered", "local"],
                         ["--served-model", "local/Local LLM", "--unmetered", "local", "--model", "gpt-6.1-terra",
                          "--served-config-file", str(root / "c.json")]):
                relay = self.run_relay(root, *args, ready=False)
                _, error = relay.communicate(timeout=20)
                self.assertEqual(relay.returncode, 2, args)
                self.assertFalse((root / "ready.json").exists(), error)

    def test_dry_run_relay_serves_the_fake_and_names_no_endpoint(self):
        with tempfile.TemporaryDirectory(prefix="relay-served-") as td:
            root = Path(td)
            fake = fake_upstream.FakeUpstream("normal", None, tools="explore")
            server = fake_upstream.make_server(fake)
            threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
            relay = self.run_relay(root, "--served-model", "local/Local LLM", "--unmetered", "local",
                                   "--test-upstream", f"http://127.0.0.1:{server.server_address[1]}")
            try:
                ready = json.loads((root / "ready.json").read_text())
                self.assertEqual(ready["model"], MODEL)
                self.assertEqual(ready["tool_round_trips"], "chat_tools")
                self.assertEqual(ready["served"], {"provider": "local", "model": MODEL, "unmetered": True})
                self.assertNotIn(str(server.server_address[1]), json.dumps({k: v for k, v in ready.items() if k != "base_url"}))
                connection = http.client.HTTPConnection(*ready["base_url"].split("//")[1].split("/")[0].split(":"))
                connection.request("POST", "/v1/chat/completions", json.dumps(chat_request()),
                                   {"Content-Type": "application/json", "Authorization": "Bearer " + ready["token"],
                                    "X-Opencode-Session-Id": SESSION})
                response = connection.getresponse()
                self.assertEqual((response.status, json.loads(response.read())["choices"][0]["finish_reason"]),
                                 (200, "tool_calls"))
                report = json.loads(subprocess.check_output([sys.executable, str(SCRIPTS / "model_budget_relay.py"),
                                                             "--ledger", str(root / "l.jsonl"), "--report"]))
                self.assertEqual((report["upstream"], report["unmetered"], report["relay_front"], report["charged_microusd_total"]),
                                 ("test-loopback", True, "chat_tools", 0))
                self.assertEqual(report["served"], {"provider": "local", "model": MODEL})
            finally:
                relay.terminate()
                relay.communicate(timeout=20)
                server.shutdown()
                server.server_close()


if __name__ == "__main__":
    unittest.main()

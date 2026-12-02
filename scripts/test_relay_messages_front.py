#!/usr/bin/env python3
"""Tests of the budget relay's Messages front (scripts/model_budget_relay.py):
the tool round trips of an exploring review call on a Claude model, against
the repository's fake upstream (scripts/fake_model_upstream.py) on loopback.
No key and no billable call.

Run: python3 -m unittest discover -s scripts -p test_relay_messages_front.py -v
"""
from __future__ import annotations

import http.client
import json
import os
from pathlib import Path
import random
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

SONNET = "claude-sonnet-5-5"
TOKEN = "tok-front-0123456789abcdef0123456789"
SESSION = "ses_front0123456789abcdef"
BETAS = "thinking-binding-controls-2026-08-01,structured-outputs-2025-11-13"
PROMPT = "Role: investigate\nReturn candidates.\n<review-input>\n{\"scope\": {}}\n</review-input>"
TOOLS = [{"name": n, "description": "platform tool " + n, "input_schema": {"type": "object", "properties": {}},
          "eager_input_streaming": True} for n in g.EXPLORE_TOOLS]


def first_request(**extra) -> dict:
    """Turn 1 as OpenCode 1.19.6's Anthropic provider sends it (measured):
    a system block and the last user block marked for caching, three tools,
    adaptive thinking with block binding, tool_choice auto, a stream."""
    body = {"model": SONNET, "max_tokens": 4096,
            "system": [{"type": "text", "text": "You are OpenCode.", "cache_control": {"type": "ephemeral"}}],
            "messages": [{"role": "user", "content": [{"type": "text", "text": PROMPT, "cache_control": {"type": "ephemeral"}}]}],
            "tools": TOOLS, "tool_choice": {"type": "auto"},
            "thinking": {"type": "adaptive", "block_binding": {"prefix_mismatch_behavior": "drop_block"}},
            "output_config": {"effort": "medium"}, "stream": True}
    body.update(extra)
    return body


def assistant_of(raw: bytes) -> dict:
    """The assistant message a client rebuilds from a streamed reply: every
    block in order, the thinking signature as streamed."""
    blocks: dict[int, dict] = {}
    for _, data in g._sse_events(raw):
        if not isinstance(data, dict):
            continue
        if data.get("type") == "content_block_start":
            blocks[data["index"]] = dict(data["content_block"])
        elif data.get("type") == "content_block_delta":
            block, delta = blocks[data["index"]], data["delta"]
            if delta["type"] == "thinking_delta":
                block["thinking"] = block.get("thinking", "") + delta["thinking"]
            elif delta["type"] == "signature_delta":
                block["signature"] = delta["signature"]
            elif delta["type"] == "text_delta":
                block["text"] = block.get("text", "") + delta["text"]
            elif delta["type"] == "input_json_delta":
                block["_json"] = block.get("_json", "") + delta["partial_json"]
    out = []
    for index in sorted(blocks):
        block = blocks[index]
        if "_json" in block:
            block["input"] = json.loads(block.pop("_json"))
        out.append(block)
    return {"role": "assistant", "content": out}


def next_request(previous: dict, raw: bytes, result: str) -> dict:
    """The next turn: the previous messages without their breakpoints, the
    model's reply and the tool results, the last two marked (as OpenCode
    marks them)."""
    body = json.loads(json.dumps(previous))
    for m in body["messages"]:
        for block in m["content"] if isinstance(m["content"], list) else []:
            block.pop("cache_control", None)
    reply = assistant_of(raw)
    calls = [b for b in reply["content"] if b["type"] == "tool_use"]
    reply["content"][-1]["cache_control"] = {"type": "ephemeral"}
    results = [{"type": "tool_result", "tool_use_id": c["id"], "content": result} for c in calls]
    results[-1]["cache_control"] = {"type": "ephemeral"}
    body["messages"] += [reply, {"role": "user", "content": results}]
    return body


class FrontCase(unittest.TestCase):
    """A Claude relay over the fake upstream in tool mode, through the
    pinned Anthropic upstream class (so the wire is the real one)."""

    plan = "explore"
    cap_microusd = 5_000_000

    def setUp(self):
        self.dir = tempfile.TemporaryDirectory(prefix="relay-front-")
        self.dump = Path(self.dir.name) / "dump"
        self.dump.mkdir()
        self.fake = fake_upstream.FakeUpstream("normal", self.dump, tools=self.plan)
        self.server = fake_upstream.make_server(self.fake)
        threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.ledger_path = os.path.join(self.dir.name, "ledger.jsonl")
        self.ledger = g.Ledger(self.ledger_path, cap_microusd=self.cap_microusd, upstream_kind=g.TEST_UPSTREAM_KIND,
                               model=SONNET)
        self.events = []
        self.gateway = self.make_gateway()
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()

    def make_gateway(self, **options):
        return g.Gateway(model=SONNET, ledger=self.ledger, token=TOKEN, log=self.events.append,
                         upstream=g.LoopbackTestUpstream(self.server.server_address[1], SONNET),
                         max_input_bytes=1 << 20, **options)

    def tearDown(self):
        self.relay.shutdown()
        self.relay.server_close()
        self.server.shutdown()
        self.server.server_close()
        self.ledger.close()
        self.dir.cleanup()

    def post(self, body, headers=None, raw=None, path="/v1/messages"):
        data = raw if raw is not None else json.dumps(body).encode()
        hdrs = {"Content-Type": "application/json", "x-api-key": TOKEN, "anthropic-version": "2023-06-01",
                "anthropic-beta": BETAS, "x-opencode-session-id": SESSION}
        for key, value in (headers or {}).items():
            if value is None:
                hdrs.pop(key, None)
            else:
                hdrs[key] = value
        connection = http.client.HTTPConnection("127.0.0.1", self.gateway.port, timeout=30)
        connection.request("POST", path, body=data, headers=hdrs)
        response = connection.getresponse()
        result = response.status, response.getheader("Content-Type"), response.read()
        connection.close()
        return result, data

    def records(self, kind=None):
        out = [json.loads(line) for line in Path(self.ledger_path).read_text().splitlines()]
        return [r for r in out if kind is None or r["type"] == kind]

    def upstream_calls(self):
        return sorted(self.dump.glob("*.json"))


class ConversationTests(FrontCase):
    def test_turns_are_forwarded_as_received_and_settled_per_kind(self):
        body = first_request()
        (status, kind, raw), sent = self.post(body)
        self.assertEqual((status, kind), (200, "text/event-stream"), raw)
        # The upstream got the client's bytes and the client the upstream's.
        self.assertEqual((self.dump / "0001.json").read_text(), json.dumps(json.loads(sent), ensure_ascii=False, indent=1))
        headers = json.loads((self.dump / "0001.headers").read_text())
        self.assertEqual(headers["anthropic-beta"], BETAS)
        self.assertEqual(headers["anthropic-version"], "2023-06-01")
        self.assertNotIn(TOKEN, (self.dump / "0001.headers").read_text())
        self.assertIn(b'"signature_delta"', raw)
        bodies = [body]
        for result in ("svc/b/charge.go\nsvc/a/creds.go",
                       "path: svc/b/charge.go\nevidence_id: ev_0123456789abcdef01234567\nlines: 1-20\n1: package b"):
            body = next_request(body, raw, result)
            bodies.append(body)
            (status, _, raw), sent = self.post(body)
            self.assertEqual(status, 200, raw)
            forwarded = json.loads(sorted(self.dump.glob("*.json"))[-1].read_text())
            self.assertEqual(forwarded, json.loads(sent))
        # Thinking blocks and their signatures reach the next turn unchanged.
        forwarded = json.loads(sorted(self.dump.glob("*.json"))[-1].read_text())
        signatures = [b["signature"] for m in forwarded["messages"] if m["role"] == "assistant"
                      for b in m["content"] if b["type"] == "thinking"]
        self.assertEqual(signatures, ["fake-signature-1", "fake-signature-2"])
        reserves, settles = self.records("reserve"), self.records("settle")
        self.assertEqual([(r["conversation"], r["turn"], r["api"]) for r in reserves],
                         [(SESSION, 1, "messages"), (SESSION, 2, "messages"), (SESSION, 3, "messages")])
        self.assertEqual([r["role_hint"] for r in reserves], ["investigate"] * 3)
        self.assertEqual([r["messages_sha256"] for r in reserves], [g.messages_digest(b["messages"]) for b in bodies])
        self.assertEqual([s["status"] for s in settles], ["ok", "ok", "ok"])
        self.assertEqual([s["detail"]["stop_reason"] for s in settles], ["tool_use", "tool_use", "tool_use"])
        rates = g.TOKEN_RATES_NANOUSD[SONNET]
        for settle, reserve in zip(settles, reserves):
            tokens = settle["detail"]["tokens"]
            nano = (tokens["input"] * rates["input"] + tokens["cache_write"] * rates["cache_write_5m"]
                    + tokens["cache_read"] * rates["cache_read"] + tokens["output"] * rates["output"])
            self.assertEqual(settle["charged_microusd"], -(-nano // 1000))
            self.assertLessEqual(settle["charged_microusd"], reserve["reserved_microusd"])
        # The later turns read what the earlier ones wrote.
        self.assertEqual(settles[0]["detail"]["tokens"]["cache_read"], 0)
        self.assertGreater(settles[0]["detail"]["tokens"]["cache_write"], 0)
        self.assertGreater(settles[2]["detail"]["tokens"]["cache_read"], 0)
        report = self.ledger.report()["messages_front"]
        self.assertEqual((report["requests"], report["conversations"]), (3, 1))
        self.assertEqual(report["turns_by_conversation"][SESSION]["turns"], 3)
        self.assertEqual(report["tokens"]["cache_read"], sum(s["detail"]["tokens"]["cache_read"] for s in settles))
        self.assertEqual(report["charged_microusd"], sum(s["charged_microusd"] for s in settles))

    def test_a_turn_the_ledger_cannot_attribute_is_refused_before_spending(self):
        body = first_request()
        (_, _, raw), _ = self.post(body)
        second = next_request(body, raw, "a.go")
        cases = {
            "no session header": ({"x-opencode-session-id": None}, second, "conversation_unattributed"),
            "unknown session": ({"x-opencode-session-id": "ses_other0123456789"}, second, "conversation_unattributed"),
            "a changed history": ({}, None, "conversation_unattributed"),
            "turn 1 again": ({}, first_request(), "conversation_id_reused"),
        }
        changed = json.loads(json.dumps(second))
        changed["messages"][0]["content"][0]["text"] = PROMPT + " edited"
        before = len(self.upstream_calls())
        for name, (headers, request, code) in cases.items():
            with self.subTest(name):
                (status, _, error), _ = self.post(request or changed, headers)
                self.assertEqual(status, 400, error)
                self.assertEqual(json.loads(error)["error"]["code"], code)
                self.assertEqual(json.loads(error)["type"], "error")
        self.assertEqual(len(self.upstream_calls()), before)
        (status, _, _), _ = self.post(second)
        self.assertEqual(status, 200)
        (status, _, error), _ = self.post(second)
        self.assertEqual((status, json.loads(error)["error"]["code"]), (400, "conversation_turn_repeated"))
        self.assertEqual(len(self.records("reserve")), 2)
        self.assertTrue({"conversation_unattributed", "conversation_id_reused", "conversation_turn_repeated"}
                        <= {r["code"] for r in self.records("rejected")})

    def test_the_turn_cap_bounds_a_conversation(self):
        self.assertEqual(g.MAX_CONVERSATION_TURNS, 96)
        self.assertEqual(g.MAX_FRONT_MESSAGES, 191)
        state = {"reserves": {}, "settles": {}}
        front = {"conversation": SESSION, "turn": 97, "prefix_sha256": "x"}
        self.assertEqual(g.Ledger._conversation_refusal(state, front), "conversation_turn_limit")
        body = first_request()
        body["messages"] = [{"role": "user", "content": "a"}, {"role": "assistant", "content": "b"}] * 96 \
            + [{"role": "user", "content": "c"}]
        with self.assertRaises(g.RequestRejected) as raised:
            g.prepare_front(json.dumps(body).encode(), body, {"anthropic-version": "2023-06-01",
                                                               "X-Opencode-Session-Id": SESSION,
                                                               "anthropic-beta": BETAS}, SONNET, 1 << 20, 4096)
        self.assertEqual(raised.exception.code, "invalid_messages")


class RefusedBeforeSpendingTests(FrontCase):
    def test_requests_outside_the_rules_never_reach_upstream(self):
        foreign = [dict(TOOLS[0], name="bash")]
        cases = {
            "foreign tool": (first_request(tools=TOOLS + foreign), {}, "tool_not_allowed"),
            "server tool": (first_request(tools=[{"type": "web_search_20260209", "name": "web_search"}]), {}, "tool_not_allowed"),
            "forced tool": (first_request(tool_choice={"type": "any"}), {}, "tool_choice_not_allowed"),
            "sampling field": (first_request(temperature=0), {}, "unsupported_field"),
            "fallbacks": (first_request(fallbacks="default"), {}, "unsupported_field"),
            "unknown beta": (first_request(), {"anthropic-beta": "fast-mode-2026-02-01"}, "beta_not_allowed"),
            "binding without its beta": (first_request(), {"anthropic-beta": None}, "unsupported_thinking"),
            "disabled thinking": (first_request(thinking={"type": "disabled"}), {}, "unsupported_thinking"),
            "one hour cache": (first_request(system=[{"type": "text", "text": "x", "cache_control": {"type": "ephemeral", "ttl": "1h"}}]),
                               {}, "cache_control_not_allowed"),
            "no effort": (first_request(output_config=None) | {"output_config": {}}, {}, "effort_missing"),
            "effort the model does not take": (first_request(output_config={"effort": "minimal"}), {}, "invalid_reasoning_effort"),
            "output above the relay cap": (first_request(max_tokens=g.DEFAULT_MAX_OUTPUT_TOKENS + 1), {}, "max_tokens_above_relay_cap"),
            "other version": (first_request(), {"anthropic-version": "2026-10-21"}, "anthropic_version_not_allowed"),
            "prefill": (first_request(messages=[{"role": "user", "content": "a"}, {"role": "assistant", "content": "b"}]),
                        {}, "assistant_prefill_not_supported"),
            "image": (first_request(messages=[{"role": "user", "content": [{"type": "image", "source": {}}]}]), {},
                      "unsupported_content_block"),
            "result without its call": (first_request(messages=[{"role": "user", "content": [
                {"type": "tool_result", "tool_use_id": "t1", "content": "x"}]}]), {}, "tool_result_unmatched"),
        }
        for name, (body, headers, code) in cases.items():
            with self.subTest(name):
                (status, _, error), _ = self.post(body, headers)
                self.assertIn(status, (400, 413), error)
                self.assertEqual(json.loads(error)["error"]["code"], code)
        self.assertEqual(self.upstream_calls(), [])
        self.assertEqual(self.records("reserve"), [])
        rejected = self.records("rejected")
        self.assertEqual(len(rejected), len(cases))
        self.assertTrue(all(r["api"] == "messages" for r in rejected))
        # The chat front keeps its own path, and a gpt-* relay serves no front.
        self.assertEqual(self.post(first_request(), {"Authorization": "Bearer " + TOKEN}, path="/v1/other")[0][0], 404)

    def test_a_forbidden_phrase_in_a_tool_result_is_blocked(self):
        doc = {"schema": g.FORBIDDEN_SCHEMA, "version": g.FORBIDDEN_VERSION, "normalization": g.FORBIDDEN_NORMALIZATION,
               "entries": [{"id": "leak-1", "text": "double charge window", "mode": "words"}]}
        self.relay.shutdown()
        self.relay.server_close()
        self.gateway = self.make_gateway(forbidden=g.ForbiddenPhrases(json.dumps(doc).encode()))
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()
        body = first_request()
        (status, _, raw), _ = self.post(body)
        self.assertEqual(status, 200)
        leaking = next_request(body, raw, "path: a.go\n1: // the double charge window is open here")
        (status, _, error), _ = self.post(leaking)
        self.assertEqual((status, json.loads(error)["error"]["code"]), (403, g.BLOCKED_STATUS))
        self.assertEqual(len(self.upstream_calls()), 1)
        self.assertEqual(len(self.records("blocked")), 1)
        self.assertEqual(len(self.records("reserve")), 1)


class BudgetTests(FrontCase):
    cap_microusd = 70_000

    def test_the_hard_cap_refuses_mid_conversation(self):
        body = first_request(max_tokens=2048)
        (status, _, raw), _ = self.post(body)
        self.assertEqual(status, 200, raw)
        first = self.records("reserve")[0]["reserved_microusd"]
        self.assertLess(first, self.cap_microusd)
        body = next_request(body, raw, "x" * 20000)
        (status, _, error), _ = self.post(body)
        self.assertEqual(status, 402, error)
        self.assertEqual(json.loads(error)["error"]["code"], "budget_exhausted")
        refused = self.records("refused")
        self.assertEqual([(r["conversation"], r["turn"]) for r in refused], [(SESSION, 2)])
        self.assertEqual(len(self.upstream_calls()), 1)
        report = self.ledger.report()
        self.assertEqual(report["messages_front"]["turns_by_conversation"][SESSION]["turns"], 1)
        self.assertLessEqual(report["charged_microusd_total"], self.cap_microusd)


class SettlementTests(unittest.TestCase):
    """Per-kind prices, the reservation as an upper bound and the reading of
    a streamed reply."""

    def test_each_kind_has_its_rate(self):
        for model, rates in g.TOKEN_RATES_NANOUSD.items():
            for kind, rate_key in (("input_tokens", "input"), ("cache_read_input_tokens", "cache_read"),
                                   ("output_tokens", "output"), ("cache_creation_input_tokens", "cache_write_5m")):
                usage = {"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}
                usage[kind] = 1_000_000
                charged, _, _ = g.front_cost(usage, rates)
                self.assertEqual(charged, rates[rate_key] * 1000, (model, kind))
            usage = {"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": 1_000_000, "cache_read_input_tokens": 0,
                     "cache_creation": {"ephemeral_5m_input_tokens": 0, "ephemeral_1h_input_tokens": 1_000_000}}
            self.assertEqual(g.front_cost(usage, rates)[0], rates["cache_write_1h"] * 1000)
        sonnet = g.TOKEN_RATES_NANOUSD[SONNET]
        # $2 input, $2.50 5-minute write, $0.10 read, $10 output per million tokens.
        self.assertEqual((sonnet["input"], sonnet["cache_write_5m"], sonnet["cache_read"], sonnet["output"]), (2000, 2500, 100, 10000))
        # One read token costs 0.1 microUSD: a fraction is rounded up once.
        one = {"input_tokens": 0, "output_tokens": 0, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 1}
        self.assertEqual(g.front_cost(one, sonnet)[0], 1)

    def test_the_reservation_bounds_every_settlement_within_bounds(self):
        rng = random.Random(7)
        for _ in range(2000):
            model = rng.choice(list(g.TOKEN_RATES_NANOUSD))
            rates = g.TOKEN_RATES_NANOUSD[model]
            body, messages, cap = rng.randint(1, 1 << 20), rng.randint(1, 191), rng.randint(1, 65536)
            bound, reserved = g.front_reservation(body, messages, rng.random() < 0.5, cap, rates)
            parts = sorted(rng.randint(0, bound) for _ in range(3))
            write = parts[0]
            usage = {"input_tokens": parts[1] - parts[0], "cache_creation_input_tokens": write,
                     "cache_read_input_tokens": parts[2] - parts[1], "output_tokens": rng.randint(0, cap),
                     "cache_creation": {"ephemeral_1h_input_tokens": rng.randint(0, write)}}
            self.assertLessEqual(g.front_cost(usage, rates)[0], reserved)

    def stream(self, *events):
        return b"".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n".encode() for e in events)

    def prepared(self):
        return {"reserved_microusd": 50_000, "stream": True, "input_token_bound": 10_000, "output_cap": 1000,
                "rates": g.TOKEN_RATES_NANOUSD[SONNET]}

    def test_stream_readings(self):
        start = {"type": "message_start", "message": {"type": "message", "model": SONNET, "content": [],
                                                      "usage": {"input_tokens": 100, "cache_creation_input_tokens": 50,
                                                                "cache_read_input_tokens": 0, "output_tokens": 1}}}
        delta = {"type": "message_delta", "delta": {"stop_reason": "tool_use"}, "usage": {"output_tokens": 40}}
        stop = {"type": "message_stop"}
        ok = g.evaluate_front(200, self.stream(start, {"type": "ping"}, delta, stop), self.prepared(), SONNET)
        self.assertEqual((ok["status"], ok["detail"]["tokens"]), ("ok", {"input": 100, "cache_write": 50, "cache_read": 0, "output": 40}))
        # message_delta counts are cumulative and win over message_start.
        later = dict(delta, usage={"output_tokens": 40, "input_tokens": 120})
        self.assertEqual(g.evaluate_front(200, self.stream(start, later, stop), self.prepared(), SONNET)["detail"]["tokens"]["input"], 120)
        no_final = dict(delta)
        no_final.pop("usage")
        missing = g.evaluate_front(200, self.stream(start, no_final, stop), self.prepared(), SONNET)
        self.assertEqual((missing["status"], missing["charged"]), ("usage_missing", 50_000))
        error = g.evaluate_front(200, self.stream(start, {"type": "error", "error": {"type": "overloaded_error", "message": "x"}}),
                                 self.prepared(), SONNET)
        self.assertEqual((error["status"], error["charged"], error["ok"]), ("stream_error", 50_000, False))
        refusal = dict(delta, delta={"stop_reason": "refusal"})
        refused = g.evaluate_front(200, self.stream(start, refusal, stop), self.prepared(), SONNET)
        self.assertEqual((refused["status"], refused["charged"], refused["ok"]), ("refusal", 50_000, False))
        cut = g.evaluate_front(200, self.stream(start, delta), self.prepared(), SONNET)
        self.assertEqual((cut["status"], cut["charged"]), ("invalid_response", 50_000))
        huge = dict(delta, usage={"output_tokens": 5000})
        self.assertEqual(g.evaluate_front(200, self.stream(start, huge, stop), self.prepared(), SONNET)["halt"], "usage_out_of_bounds")


class EchoTests(FrontCase):
    """--allow-model-echo learns from every turn the relay returned: the
    model's own tool inputs as well as its text."""

    def setUp(self):
        self.plan_dir = tempfile.TemporaryDirectory(prefix="relay-front-plan-")
        self.addCleanup(self.plan_dir.cleanup)
        self.plan = os.path.join(self.plan_dir.name, "plan.json")
        Path(self.plan).write_text(json.dumps({"steps": [{"name": "codeye_search_source", "arguments": {"text": "settle"}}],
                                               "final": "none"}))
        super().setUp()

    def serve(self, allow_model_echo):
        doc = {"schema": g.FORBIDDEN_SCHEMA, "version": g.FORBIDDEN_VERSION, "normalization": g.FORBIDDEN_NORMALIZATION,
               "entries": [{"id": "word-1", "text": "settle", "mode": "subword"}]}
        self.relay.shutdown()
        self.relay.server_close()
        self.gateway = self.make_gateway(forbidden=g.ForbiddenPhrases(json.dumps(doc).encode()), allow_model_echo=allow_model_echo)
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()

    def test_the_models_own_search_text_is_exempt_only_with_the_flag(self):
        for allow, want in ((True, 200), (False, 403)):
            with self.subTest(allow_model_echo=allow):
                self.serve(allow)
                session = SESSION + ("e" if allow else "s")
                body = first_request()
                (status, _, raw), _ = self.post(body, {"x-opencode-session-id": session})
                self.assertEqual(status, 200)
                self.assertIn(b"settle", raw)  # the model searches the word on its own
                body = next_request(body, raw, "no match")
                (status, _, raw), _ = self.post(body, {"x-opencode-session-id": session})
                self.assertEqual(status, want, raw)
        echoed = [r for r in self.records("reserve") if r.get("echo_matches")]
        self.assertEqual([r["echo_matches"] for r in echoed], [["word-1"]])


class ProcessTests(unittest.TestCase):
    def test_a_claude_relay_declares_the_front_and_a_gpt_relay_does_not(self):
        tmp = tempfile.TemporaryDirectory(prefix="relay-front-proc-")
        self.addCleanup(tmp.cleanup)
        env = {k: v for k, v in os.environ.items() if k not in g.KEY_VARIABLES and not k.lower().endswith("_proxy")}
        for model, want in ((SONNET, {"tool_round_trips": "messages", "effort": "medium"}), ("gpt-6.2-sol", {})):
            ready = os.path.join(tmp.name, model + ".json")
            process = subprocess.Popen([sys.executable, str(SCRIPTS / "model_budget_relay.py"), "--ready-file", ready,
                                        "--ledger", os.path.join(tmp.name, model + ".jsonl"), "--model", model,
                                        "--effort", "medium", "--test-upstream", "http://127.0.0.1:9"],
                                       env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            try:
                deadline = time.monotonic() + 20
                while not os.path.exists(ready):
                    self.assertIsNone(process.poll(), process.stderr.read() if process.poll() is not None else "")
                    self.assertLess(time.monotonic(), deadline)
                    time.sleep(0.05)
                info = json.loads(Path(ready).read_text())
                self.assertEqual({k: info.get(k) for k in ("tool_round_trips", "effort") if k in info}, want)
            finally:
                process.terminate()
                process.communicate(timeout=20)


if __name__ == "__main__":
    unittest.main()

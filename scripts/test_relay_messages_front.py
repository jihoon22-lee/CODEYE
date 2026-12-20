#!/usr/bin/env python3
"""Tests of the budget relay's Messages front (scripts/model_budget_relay.py):
the tool round trips of an exploring review call on a Claude model, against
the repository's fake upstream (scripts/fake_model_upstream.py) on loopback.
No key and no billable call.

Run: python3 -m unittest discover -s scripts -p test_relay_messages_front.py -v
"""
from __future__ import annotations

import hashlib
import http.client
import http.server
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
                               model=SONNET, messages_front=True)
        self.events = []
        self.gateway = self.make_gateway()
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()

    def make_gateway(self, **options):
        return g.Gateway(model=SONNET, ledger=self.ledger, token=TOKEN, log=self.events.append,
                         upstream=g.LoopbackTestUpstream(self.server.server_address[1], SONNET),
                         max_input_bytes=1 << 20, **{"messages_front": True, **options})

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
            # The self-served front admits a session's finding submission; this front does not.
            "session submission": (first_request(tools=TOOLS + [dict(TOOLS[0], name="codeye_submit_finding")]), {}, "tool_not_allowed"),
            "server tool": (first_request(tools=[{"type": "web_search_20260209", "name": "web_search"}]), {}, "tool_not_allowed"),
            "forced tool": (first_request(tool_choice={"type": "any"}), {}, "tool_choice_not_allowed"),
            "sampling field": (first_request(temperature=0), {}, "unsupported_field"),
            "fallbacks": (first_request(fallbacks="default"), {}, "unsupported_field"),
            "unknown beta": (first_request(), {"anthropic-beta": "fast-mode-2026-02-01"}, "beta_not_allowed"),
            "binding without its beta": (first_request(), {"anthropic-beta": None}, "unsupported_thinking"),
            "disabled thinking": (first_request(thinking={"type": "disabled"}), {}, "unsupported_thinking"),
            "one hour cache": (first_request(system=[{"type": "text", "text": "x", "cache_control": {"type": "ephemeral", "ttl": "1h"}}]),
                               {}, "cache_control_not_allowed"),
            "empty output config": (first_request(output_config={}), {}, "unsupported_output_config"),
            "other output config": (first_request(output_config={"effort": "low", "format": {}}), {}, "unsupported_output_config"),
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


class ReplayedBlockTests(FrontCase):
    """What the client echoes back on a replayed block: the direct caller
    the API puts on every tool_use block passes, nothing else does, and a
    rejection names what was unknown (positions and safe names, never values)."""

    def second_turn(self):
        body = first_request()
        (status, _, raw), _ = self.post(body)
        self.assertEqual(status, 200, raw)
        return body, raw, next_request(body, raw, "svc/a.go")

    def tool_uses(self, request):
        return [b for m in request["messages"] if m["role"] == "assistant" for b in m["content"] if b["type"] == "tool_use"]

    def test_a_direct_caller_is_accepted_forwarded_unchanged_and_attributed(self):
        body, raw, second = self.second_turn()
        calls = self.tool_uses(second)
        self.assertTrue(calls and all(c["caller"] == {"type": "direct"} for c in calls))  # the fake emits it, the client echoes it
        (status, _, reply), sent = self.post(second)
        self.assertEqual(status, 200, reply)
        forwarded = sorted(self.dump.glob("*.json"))[-1].read_text()
        self.assertEqual(forwarded, json.dumps(json.loads(sent), ensure_ascii=False, indent=1))
        self.assertIn('"caller"', forwarded)
        reserve = self.records("reserve")[-1]
        self.assertEqual((reserve["turn"], reserve["conversation"]), (2, SESSION))
        # Turn 2's prefix is turn 1's whole request (caller or not): the digest leaves only cache_control out.
        self.assertEqual(reserve["prefix_sha256"], self.records("reserve")[0]["messages_sha256"])
        third = next_request(second, reply, "svc/b.go")
        (status, _, again), _ = self.post(third)
        self.assertEqual(status, 200, again)
        self.assertEqual(self.records("reserve")[-1]["prefix_sha256"], self.records("reserve")[1]["messages_sha256"])
        self.assertEqual(self.records("rejected"), [])

    def test_a_caller_other_than_direct_is_rejected_before_reservation(self):
        _, _, second = self.second_turn()
        variants = {"code execution": {"type": "code_execution_20260120", "tool_id": "srvtoolu_SECRETVALUE"},
                    "older code execution": {"type": "code_execution_20250825", "tool_id": "srvtoolu_x"},
                    "direct with a field": {"type": "direct", "tool_id": "srvtoolu_SECRETVALUE"},
                    "empty": {}, "not an object": "direct", "null": None, "list": ["direct"]}
        before = len(self.upstream_calls())
        for name, caller in variants.items():
            with self.subTest(name):
                request = json.loads(json.dumps(second))
                self.tool_uses(request)[0]["caller"] = caller
                (status, _, error), _ = self.post(request)
                self.assertEqual((status, json.loads(error)["error"]["code"]), (400, "tool_caller_not_allowed"))
        self.assertEqual(len(self.upstream_calls()), before)
        self.assertEqual(len(self.records("reserve")), 1)
        rows = self.records("rejected")
        self.assertEqual(len(rows), len(variants))
        first = rows[0]
        self.assertEqual((first["turn"], first["detail"]["block_type"], first["detail"]["caller_type"]),
                         (2, "tool_use", "code_execution_20260120"))
        self.assertRegex(first["detail"]["where"], r"^messages\[\d+\]\.content\[\d+\]$")
        self.assertEqual(rows[2]["detail"]["names"], ["tool_id"])
        self.assertNotIn("SECRETVALUE", Path(self.ledger_path).read_text())
        self.assertNotIn("SECRETVALUE", json.dumps(self.events))

    def test_a_rejection_names_what_was_unknown_and_never_a_value(self):
        _, _, second = self.second_turn()
        def with_block(request, index, **change):
            request = json.loads(json.dumps(request))
            request["messages"][index]["content"][0].update(change)
            return request
        cases = {
            "unknown field on a replayed tool_use": (self.mutate(second, "tool_use", toolset_name="TEXTVALUE"),
                                                     "unsupported_block_field", {"names": ["toolset_name"], "block_type": "tool_use"}),
            "unknown field on a text block": (with_block(first_request(), 0, citations=[{"cited_text": "TEXTVALUE"}]),
                                              "unsupported_block_field", {"names": ["citations"], "block_type": "text",
                                                                         "where": "messages[0].content[0]"}),
            "unknown block type": (first_request(messages=[{"role": "user", "content": [{"type": "document", "source": "TEXTVALUE"}]}]),
                                   "unsupported_content_block", {"block_type": "document", "where": "messages[0].content[0]"}),
            "unsafe block type": (first_request(messages=[{"role": "user", "content": [{"type": "a b TEXTVALUE"}]}]),
                                  "unsupported_content_block", {"block_type": "_unsafe_name_"}),
            "unknown top level field": (first_request(service_tier="auto", context_management={"x": "TEXTVALUE"}),
                                        "unsupported_field", {"names": ["context_management", "service_tier"], "where": "request"}),
            "unknown message key": (first_request(messages=[{"role": "user", "content": "a", "name": "TEXTVALUE"}]),
                                    "unsupported_role", {"names": ["name"], "where": "messages[0]"}),
            "unknown tool key": (first_request(tools=[dict(TOOLS[0], defer_loading=True)] + TOOLS[1:]),
                                 "tool_not_allowed", {"names": ["defer_loading"], "where": "tools[0]", "tool": TOOLS[0]["name"]}),
            "foreign tool": (first_request(tools=[dict(TOOLS[0], name="bash")]), "tool_not_allowed",
                             {"tool": "bash", "where": "tools[0]"}),
            "unknown system key": (first_request(system=[{"type": "text", "text": "x", "citations": []}]),
                                   "unsupported_block_field", {"names": ["citations"], "where": "system[0]"}),
        }
        for name, (request, code, detail) in cases.items():
            with self.subTest(name):
                before = len(self.records("rejected"))
                (status, _, error), _ = self.post(request)
                self.assertEqual((status, json.loads(error)["error"]["code"]), (400, code), error)
                row = self.records("rejected")[before]
                self.assertEqual(row["code"], code)
                for key, value in detail.items():
                    self.assertEqual(row["detail"][key], value, (name, key))
        (status, _, error), _ = self.post(first_request(), {"anthropic-beta": BETAS + ",weird-beta-2099-01-01"})
        self.assertEqual(json.loads(error)["error"]["code"], "beta_not_allowed")
        self.assertEqual(self.records("rejected")[-1]["detail"], {"where": "anthropic-beta", "names": ["weird-beta-2099-01-01"]})
        self.assertNotIn("TEXTVALUE", Path(self.ledger_path).read_text())
        logged = [e for e in self.events if e.get("event") == "rejected"]
        self.assertTrue(logged and all("detail" in e for e in logged))
        self.assertNotIn("TEXTVALUE", json.dumps(self.events))

    def mutate(self, request, kind, **change):
        request = json.loads(json.dumps(request))
        for message in request["messages"]:
            for block in message["content"] if isinstance(message["content"], list) else []:
                if block["type"] == kind:
                    block.update(change)
        return request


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
    def serve(self, tmp, name, *extra, model=SONNET, ledger=None):
        env = {k: v for k, v in os.environ.items() if k not in g.KEY_VARIABLES and not k.lower().endswith("_proxy")}
        ready = os.path.join(tmp, name + ".json")
        process = subprocess.Popen([sys.executable, str(SCRIPTS / "model_budget_relay.py"), "--ready-file", ready,
                                    "--ledger", ledger or os.path.join(tmp, name + ".jsonl"), "--model", model,
                                    "--effort", "medium", "--test-upstream", "http://127.0.0.1:9", *extra],
                                   env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            deadline = time.monotonic() + 20
            while not os.path.exists(ready):
                if process.poll() is not None:
                    return None, process.returncode, process.stderr.read().decode()
                self.assertLess(time.monotonic(), deadline)
                time.sleep(0.05)
            return json.loads(Path(ready).read_text()), None, ""
        finally:
            if process.poll() is None:
                process.terminate()
            process.communicate(timeout=20)

    def test_the_front_is_an_opt_in_of_a_claude_relay(self):
        tmp = tempfile.TemporaryDirectory(prefix="relay-front-proc-")
        self.addCleanup(tmp.cleanup)
        script = hashlib.sha256((SCRIPTS / "model_budget_relay.py").read_bytes()).hexdigest()
        rates = g.token_rates_digest(SONNET)
        # Without --messages-front a Claude relay declares no front (as on main) and names no effort.
        plain, code, err = self.serve(tmp.name, "plain")
        self.assertIsNotNone(plain, err)
        self.assertNotIn("tool_round_trips", plain)
        self.assertNotIn("effort", plain)
        self.assertEqual(plain["script_sha256"], script)
        front, code, err = self.serve(tmp.name, "front", "--messages-front", "--max-requests", "5000")
        self.assertIsNotNone(front, err)
        self.assertEqual((front["tool_round_trips"], front["script_sha256"], front["token_rates_sha256"]),
                         ("messages", script, rates))
        self.assertNotIn("effort", front)
        header = json.loads(Path(tmp.name, "front.jsonl").read_text().splitlines()[0])
        self.assertEqual((header["messages_front"], header["token_rates_nanousd"], header["max_requests"]),
                         (True, g.TOKEN_RATES_NANOUSD[SONNET], 5000))
        # A gpt-* relay has no front; 5000 requests need the front.
        _, code, err = self.serve(tmp.name, "gpt", "--messages-front", model="gpt-6.2-sol")
        self.assertEqual(code, 2, err)
        _, code, err = self.serve(tmp.name, "many", "--max-requests", "5000")
        self.assertEqual(code, 2, err)
        self.assertIn("--messages-front", err)
        # A ledger is never shared between a front and a chat relay.
        _, code, err = self.serve(tmp.name, "mixed", ledger=os.path.join(tmp.name, "front.jsonl"))
        self.assertEqual(code, 1, err)
        self.assertIn("Messages front", err)

    def test_a_claude_ledger_without_its_token_rates_cannot_serve_the_front(self):
        tmp = tempfile.TemporaryDirectory(prefix="relay-front-old-")
        self.addCleanup(tmp.cleanup)
        old = os.path.join(tmp.name, "old.jsonl")
        header = {"type": "header", "v": g.LEDGER_VERSION, "created_at": "2026-11-30T00:00:00Z", "cap_microusd": 1_000_000,
                  "max_requests": 200, "pricing": g.pricing_for(SONNET), "upstream": g.TEST_UPSTREAM_KIND, "model": SONNET}
        fd = os.open(old, os.O_WRONLY | os.O_CREAT, 0o600)
        os.write(fd, (json.dumps(header) + "\n").encode())
        os.close(fd)
        g.Ledger(old, upstream_kind=g.TEST_UPSTREAM_KIND, model=SONNET).close()  # the chat front still opens it
        with self.assertRaisesRegex(g.LedgerError, "token rates"):
            g.Ledger(old, upstream_kind=g.TEST_UPSTREAM_KIND, model=SONNET, messages_front=True)
        # A header whose rates differ from this relay's is refused on every open.
        changed = dict(header, token_rates_nanousd=dict(g.TOKEN_RATES_NANOUSD[SONNET], cache_read=50), messages_front=True)
        Path(old).write_text(json.dumps(changed) + "\n")
        with self.assertRaisesRegex(g.LedgerError, "pricing"):
            g.Ledger(old, create=False)


class StrictBodyTests(FrontCase):
    """A front body is read once, strictly, as the upstream would read it:
    two readers that disagree on a body could bill what the ledger never
    checked."""

    def test_ambiguous_bodies_are_refused_before_spending(self):
        body = json.dumps(first_request())
        cases = {
            "duplicate top-level key": body[:-1] + ', "model": "claude-opus-5-5"}',
            "duplicate nested key": body.replace('"type": "auto"', '"type": "auto", "type": "any"'),
            "NaN": body.replace('"max_tokens": 4096', '"max_tokens": NaN'),
            "Infinity": body.replace('"max_tokens": 4096', '"max_tokens": Infinity'),
            "lone surrogate": body.replace("Return candidates.", "Return \\ud800 candidates."),
        }
        raws = {name: text.encode() for name, text in cases.items()}
        raws["UTF-16 body"] = body.encode("utf-16")
        raws["UTF-16 without BOM"] = body.encode("utf-16-le")
        raws["UTF-8 BOM"] = b"\xef\xbb\xbf" + body.encode()
        raws["invalid UTF-8"] = body.replace("Return", "Retérn").encode("latin-1")
        for name, raw in raws.items():
            with self.subTest(name):
                (status, _, error), _ = self.post(None, raw=raw)
                self.assertEqual(status, 400, error)
                self.assertEqual(json.loads(error)["error"]["code"], "invalid_json")
        self.assertEqual(self.upstream_calls(), [])
        self.assertEqual(self.records("reserve"), [])
        self.assertEqual([r["code"] for r in self.records("rejected")], ["invalid_json"] * len(raws))
        # A pair of escapes that forms one character is a character.
        (status, _, raw), _ = self.post(None, raw=body.replace("Return", "Return \\ud83d\\ude00").encode())
        self.assertEqual(status, 200, raw)

    def test_a_session_id_with_a_trailing_newline_is_not_a_conversation(self):
        for session in ("ses_front0123456789abcdef\n", "ses_front0123456789abcdef\r"):
            with self.subTest(repr(session)):
                with self.assertRaises(g.RequestRejected) as raised:
                    g.prepare_front(b"{}", first_request(), {"anthropic-version": "2023-06-01",
                                                            "x-opencode-session-id": session, "anthropic-beta": BETAS},
                                    SONNET, 1 << 20, 4096)
                self.assertEqual(raised.exception.code, "conversation_unattributed")


class EffortTests(FrontCase):
    def test_a_request_without_effort_is_forwarded_as_built_and_recorded_absent(self):
        body = first_request()
        del body["output_config"]
        (status, _, raw), sent = self.post(body)
        self.assertEqual(status, 200, raw)
        forwarded = json.loads((self.dump / "0001.json").read_text())
        self.assertEqual(forwarded, json.loads(sent))
        self.assertNotIn("output_config", forwarded)
        reserve = self.records("reserve")[0]
        self.assertEqual((reserve["effort"], reserve["effort_source"]), (None, "absent"))
        self.assertEqual(self.ledger.report()["requests_by_effort"], {"absent": 1})
        # A named effort is still checked against the model's list and kept.
        (status, _, _), _ = self.post(first_request(output_config={"effort": "xhigh"}), {"x-opencode-session-id": SESSION + "x"})
        self.assertEqual(status, 200)
        reserve = self.records("reserve")[1]
        self.assertEqual((reserve["effort"], reserve["effort_source"]), ("xhigh", "client"))


class ServerGenerationTests(FrontCase):
    """OpenCode 2.x's Anthropic requests (measured with 2.4.5): the
    interleaved-thinking beta beside the binding beta, no structured-outputs
    beta, no tool_choice, no eager_input_streaming on the tools."""

    BETAS_2X = "interleaved-thinking-2025-05-14,thinking-binding-controls-2026-08-01"

    def second_generation_request(self):
        body = first_request(tools=[{k: v for k, v in t.items() if k != "eager_input_streaming"} for t in TOOLS])
        del body["tool_choice"]
        return body

    def test_a_2x_turn_is_reserved_forwarded_and_settled_like_any_other(self):
        body = self.second_generation_request()
        (status, _, raw), sent = self.post(body, {"anthropic-beta": self.BETAS_2X})
        self.assertEqual(status, 200, raw)
        forwarded = sorted(self.dump.glob("*.json"))[-1]
        self.assertEqual(json.loads(forwarded.read_text()), json.loads(sent))
        headers = json.loads(forwarded.with_suffix(".headers").read_text())
        self.assertEqual(headers["anthropic-beta"], self.BETAS_2X)
        reserve, settle = self.records("reserve")[-1], self.records("settle")[-1]
        self.assertEqual(reserve["output_cap"], body["max_tokens"])
        # The charge never exceeds what was reserved.
        self.assertEqual(settle["status"], "ok")
        self.assertLessEqual(settle["charged_microusd"], reserve["reserved_microusd"])

    def test_the_interleaved_beta_without_adaptive_thinking_is_refused(self):
        body = self.second_generation_request()
        del body["thinking"]
        (status, _, error), _ = self.post(body, {"anthropic-beta": "interleaved-thinking-2025-05-14"})
        self.assertEqual((status, json.loads(error)["error"]["code"]), (400, "unsupported_thinking"))
        self.assertEqual(self.records("rejected")[-1]["detail"], {"where": "anthropic-beta", "names": ["interleaved-thinking-2025-05-14"]})
        self.assertEqual(self.records("reserve"), [])


class ReplayedOutputTests(FrontCase):
    def test_a_later_turn_reserves_for_the_output_it_replays(self):
        body = first_request()
        (_, _, raw), _ = self.post(body)
        body = next_request(body, raw, "a.go")
        (status, _, raw), sent = self.post(body)
        self.assertEqual(status, 200, raw)
        first, second = self.records("settle")[:2]
        reserve = self.records("reserve")[1]
        replayed = first["detail"]["tokens"]["output"]
        self.assertGreater(replayed, 0)
        self.assertEqual(reserve["replayed_output_tokens"], replayed)
        rates = g.TOKEN_RATES_NANOUSD[SONNET]
        bound, reserved = g.front_reservation(len(sent), len(body["messages"]), True, body["max_tokens"], rates,
                                              replayed_tokens=replayed)
        self.assertEqual((reserve["input_token_bound"], reserve["reserved_microusd"]), (bound, reserved))
        self.assertEqual(bound, g.front_reservation(len(sent), len(body["messages"]), True, body["max_tokens"], rates)[0]
                         + replayed)
        # The ledger checks the figure under its lock: a turn whose replayed
        # output disagrees with the ledger's settled turns is unattributed.
        state = g.Ledger._state(self.records())
        front = dict(reserve, turn=3, prefix_sha256=reserve["messages_sha256"],
                     replayed_output_tokens=replayed)  # misses turn 2's output
        self.assertEqual(g.Ledger._conversation_refusal(state, front), "conversation_unattributed")
        front["replayed_output_tokens"] = replayed + second["detail"]["tokens"]["output"]
        self.assertIsNone(g.Ledger._conversation_refusal(state, front))
        # A turn settled without usage counts its whole output cap.
        state["settles"][second["id"]] = dict(second, status="usage_missing", detail={"stop_reason": "tool_use"})
        self.assertEqual(g.Ledger._replayed(state, SESSION), replayed + body["max_tokens"])

    def test_a_rejected_turn_names_its_turn(self):
        body = first_request()
        (_, _, raw), _ = self.post(body)
        second = next_request(body, raw, "a.go")
        second["temperature"] = 0
        (status, _, _), _ = self.post(second)
        self.assertEqual(status, 400)
        rejected = self.records("rejected")[-1]
        self.assertEqual((rejected["code"], rejected["conversation"], rejected["turn"]), ("unsupported_field", SESSION, 2))


class UsageBoundsTests(unittest.TestCase):
    def stream(self, usage, **message):
        start = {"type": "message_start", "message": {"type": "message", "model": SONNET, "content": [],
                                                      "usage": usage, **message}}
        delta = {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 10}}
        events = (start, delta, {"type": "message_stop"})
        return b"".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n".encode() for e in events)

    def prepared(self):
        return {"reserved_microusd": 50_000, "stream": True, "input_token_bound": 10_000, "output_cap": 1000,
                "rates": g.TOKEN_RATES_NANOUSD[SONNET]}

    def test_usage_the_rates_do_not_price_halts_the_relay(self):
        base = {"input_tokens": 100, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 1}
        fine = [base, dict(base, service_tier="standard"), dict(base, service_tier=None, inference_geo="global"),
                dict(base, cache_creation={"ephemeral_5m_input_tokens": 0, "ephemeral_1h_input_tokens": 0}),
                dict(base, server_tool_use={"web_search_requests": 0, "web_fetch_requests": 0})]
        for usage in fine:
            with self.subTest(usage=usage):
                self.assertEqual(g.evaluate_front(200, self.stream(usage), self.prepared(), SONNET)["status"], "ok")
        bad = {"priority tier": dict(base, service_tier="priority"), "batch tier": dict(base, service_tier="batch"),
               "us inference": dict(base, inference_geo="us"),
               "server tool": dict(base, server_tool_use={"web_search_requests": 1}),
               "unknown count": dict(base, audio_input_tokens=5),
               "unknown nested count": dict(base, cache_creation={"ephemeral_5m_input_tokens": 0, "ephemeral_24h_input_tokens": 3}),
               "unknown speed": dict(base, speed="fast")}
        for name, usage in bad.items():
            with self.subTest(name):
                outcome = g.evaluate_front(200, self.stream(usage), self.prepared(), SONNET)
                self.assertEqual((outcome["status"], outcome["halt"], outcome["ok"]),
                                 ("usage_out_of_bounds", "usage_out_of_bounds", False))
                self.assertGreaterEqual(outcome["charged"], 50_000)
        # An unknown key that counts nothing is no charge.
        self.assertEqual(g.evaluate_front(200, self.stream(dict(base, audio_input_tokens=0)), self.prepared(), SONNET)["status"], "ok")


class OutputBreakdownTests(unittest.TestCase):
    """usage.output_tokens_details is a breakdown of the billed output_tokens:
    thinking_tokens within output_tokens is recorded and never charged on top;
    anything else it counts stays a charge the ledger cannot price."""
    BASE = {"input_tokens": 100, "cache_creation_input_tokens": 50, "cache_read_input_tokens": 0}

    def prepared(self, stream=True):
        return {"reserved_microusd": 50_000, "stream": stream, "input_token_bound": 10_000, "output_cap": 1000,
                "rates": g.TOKEN_RATES_NANOUSD[SONNET]}

    def streamed(self, final_usage, start_usage=None):
        start = {"type": "message_start", "message": {"type": "message", "model": SONNET, "content": [],
                                                      "usage": dict(self.BASE, output_tokens=1, **(start_usage or {}))}}
        delta = {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": final_usage}
        events = (start, delta, {"type": "message_stop"})
        return b"".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n".encode() for e in events)

    def whole(self, usage):
        return json.dumps({"type": "message", "model": SONNET, "stop_reason": "end_turn", "content": [], "usage": usage}).encode()

    def settle(self, output, details="absent", stream=True):
        usage = {"output_tokens": output}
        if details != "absent":
            usage["output_tokens_details"] = details
        if stream:
            return g.evaluate_front(200, self.streamed(usage), self.prepared(), SONNET)
        return g.evaluate_front(200, self.whole(dict(self.BASE, **usage)), self.prepared(False), SONNET)

    def test_a_documented_breakdown_is_recorded_and_not_charged(self):
        for stream in (True, False):
            plain = self.settle(40, stream=stream)
            with_thinking = self.settle(40, {"thinking_tokens": 31}, stream=stream)
            self.assertEqual(with_thinking["status"], "ok", stream)
            self.assertEqual(with_thinking["charged"], plain["charged"])
            self.assertEqual(with_thinking["detail"]["cost_nanousd"], plain["detail"]["cost_nanousd"])
            self.assertEqual(with_thinking["detail"]["tokens"], dict(plain["detail"]["tokens"], thinking=31))
            self.assertNotIn("thinking", plain["detail"]["tokens"])
            self.assertEqual(with_thinking["usage"], plain["usage"])
            for details in ({"thinking_tokens": 0}, {"thinking_tokens": 40}, {}, None, {"thinking_tokens": 3, "other": 0}):
                self.assertEqual(self.settle(40, details, stream=stream)["charged"], plain["charged"], details)

    def test_the_charge_is_the_same_with_and_without_the_breakdown(self):
        rng = random.Random(11)
        for _ in range(500):
            rates = g.TOKEN_RATES_NANOUSD[rng.choice(list(g.TOKEN_RATES_NANOUSD))]
            output = rng.randint(0, 65536)
            usage = {"input_tokens": rng.randint(0, 1 << 20), "cache_creation_input_tokens": rng.randint(0, 1 << 20),
                     "cache_read_input_tokens": rng.randint(0, 1 << 20), "output_tokens": output}
            with_details = dict(usage, output_tokens_details={"thinking_tokens": rng.randint(0, output)})
            self.assertEqual(g.front_cost(with_details, rates)[0], g.front_cost(usage, rates)[0])
            self.assertEqual(g.front_cost(with_details, rates)[2], g.front_cost(usage, rates)[2])
            self.assertEqual(g.unpriced_usage(with_details), [])

    def test_the_final_delta_alone_carries_the_breakdown(self):
        # message_start has no breakdown, the final delta brings it whole: nothing is merged or counted twice.
        outcome = g.evaluate_front(200, self.streamed({"output_tokens": 40, "output_tokens_details": {"thinking_tokens": 25}}),
                                   self.prepared(), SONNET)
        self.assertEqual((outcome["status"], outcome["detail"]["tokens"]["output"], outcome["detail"]["tokens"]["thinking"]),
                         ("ok", 40, 25))
        # A start-time breakdown does not outlive a final delta that has none.
        kept = g.evaluate_front(200, self.streamed({"output_tokens": 40}, {"output_tokens_details": {"thinking_tokens": 9}}),
                                self.prepared(), SONNET)
        self.assertEqual(kept["status"], "ok")
        # A final delta without output usage is no usage at all, breakdown included.
        none = g.evaluate_front(200, self.streamed({}, {"output_tokens_details": {"thinking_tokens": 9}}), self.prepared(), SONNET)
        self.assertEqual((none["status"], none["charged"]), ("usage_missing", 50_000))

    def test_anything_else_in_the_breakdown_halts_with_its_path(self):
        bad = {"another counting key": ({"thinking_tokens": 5, "audio_tokens": 2}, "output_tokens_details.audio_tokens"),
               "nested counting key": ({"thinking_tokens": 5, "foo": {"bar": 1}}, "output_tokens_details.foo"),
               "thinking above output": ({"thinking_tokens": 41}, "output_tokens_details.thinking_tokens"),
               "negative thinking": ({"thinking_tokens": -1}, "output_tokens_details.thinking_tokens"),
               "fractional thinking": ({"thinking_tokens": 2.5}, "output_tokens_details.thinking_tokens"),
               "string thinking": ({"thinking_tokens": "5"}, "output_tokens_details.thinking_tokens"),
               "boolean thinking": ({"thinking_tokens": True}, "output_tokens_details.thinking_tokens"),
               "negative other key": ({"foo": -3}, "output_tokens_details.foo"),
               "unsafe key name": ({"a b": 4}, "output_tokens_details._unsafe_name_"),
               "breakdown not an object": ("many", "output_tokens_details")}
        for stream in (True, False):
            for name, (details, path) in bad.items():
                with self.subTest(name, stream=stream):
                    outcome = self.settle(40, details, stream=stream)
                    self.assertEqual((outcome["status"], outcome["halt"], outcome["ok"]),
                                     ("usage_out_of_bounds", "usage_out_of_bounds", False))
                    self.assertGreaterEqual(outcome["charged"], 50_000)
                    self.assertEqual(outcome["detail"]["unpriced_usage"], [path])
                    self.assertNotIn("thinking", outcome["detail"]["tokens"] if path.endswith("thinking_tokens") else {})

    def test_the_report_sums_thinking_beside_the_priced_kinds(self):
        def turn(rid, thinking):
            tokens = {"input": 1, "cache_write": 0, "cache_read": 0, "output": 10}
            if thinking is not None:
                tokens["thinking"] = thinking
            return ({"api": "messages", "conversation": "c", "turn": 1, "reserved_microusd": 9},
                    {"charged_microusd": 5, "detail": {"tokens": tokens}})
        reserves, settles = {}, {}
        for rid, thinking in (("a", 7), ("b", None), ("c", 3)):
            reserves[rid], settles[rid] = turn(rid, thinking)
        front = g.Ledger._front_report({"reserves": reserves, "settles": settles})
        self.assertEqual(front["tokens"], {"input": 3, "cache_write": 0, "cache_read": 0, "output": 30, "thinking": 10})
        self.assertNotIn("thinking", front["cost_microusd"])


class ResponseCapTests(unittest.TestCase):
    def test_the_largest_reply_fits_the_front_response_cap(self):
        self.assertGreaterEqual(g.front_response_cap(g.HARD_MAX_OUTPUT_TOKENS), g.HARD_MAX_OUTPUT_TOKENS * 512)
        self.assertEqual(g.front_response_cap(1), g.MAX_RESPONSE_BYTES)
        body = b"x" * (g.MAX_RESPONSE_BYTES + 10)

        class Big(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                return

            def do_POST(self):
                self.rfile.read(int(self.headers["Content-Length"]))
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Big)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        upstream = g.LoopbackTestUpstream(server.server_address[1], SONNET)
        with self.assertRaises(g.UpstreamFailure) as raised:
            upstream.post(b"{}", time.monotonic() + 20)
        self.assertEqual(raised.exception.kind, "response_too_large")
        status, raw = upstream.post(b"{}", time.monotonic() + 20, max_bytes=g.front_response_cap(16384))
        self.assertEqual((status, len(raw)), (200, len(body)))


class HeaderTests(FrontCase):
    def test_only_the_relays_own_credentials_and_the_allowed_headers_reach_upstream(self):
        (status, _, raw), _ = self.post(first_request(), {"x-custom-trace": "abc",
                                                          "anthropic-dangerous-direct-browser-access": "true"})
        self.assertEqual(status, 200, raw)
        headers = json.loads(sorted(self.dump.glob("*.headers"))[-1].read_text())
        self.assertNotIn("x-custom-trace", headers)
        self.assertNotIn("anthropic-dangerous-direct-browser-access", headers)
        self.assertNotIn("x-opencode-session-id", headers)
        self.assertEqual(set(headers) - {"host", "accept-encoding", "content-length", "connection"},
                         {"anthropic-beta", "anthropic-version", "content-type", "accept", "user-agent"})
        # The upstream key the relay sends is its own (a dummy here), never the client's token.
        seen = []
        original = self.fake.respond

        def spy(payload, api="responses", headers=None):
            seen.append({k.lower(): v for k, v in (headers or {}).items()})
            return original(payload, api, headers)
        self.fake.respond = spy
        (status, _, raw), _ = self.post(first_request(), {"x-opencode-session-id": SESSION + "k"})
        self.assertEqual(status, 200, raw)
        self.assertEqual(seen[-1]["x-api-key"], g.TEST_UPSTREAM_KEY)
        self.assertNotIn(TOKEN, json.dumps(seen))


class FailureTests(FrontCase):
    def test_an_errored_turn_is_charged_its_reservation_and_three_halt_the_relay(self):
        self.fake.mode = "fail"
        for n in range(3):
            (status, _, error), _ = self.post(first_request(), {"x-opencode-session-id": f"{SESSION}f{n}"})
            self.assertEqual(status, 424, error)
            self.assertEqual(json.loads(error)["error"]["upstream_status"], 500)
        settles, reserves = self.records("settle"), self.records("reserve")
        self.assertEqual([s["status"] for s in settles], ["http_error"] * 3)
        self.assertEqual([s["charged_microusd"] for s in settles], [r["reserved_microusd"] for r in reserves])
        self.assertEqual([h["reason"] for h in self.records("halt")], ["consecutive_failures"])
        (status, _, error), _ = self.post(first_request(), {"x-opencode-session-id": SESSION + "after"})
        self.assertEqual((status, json.loads(error)["error"]["code"]), (402, "relay_halted"))
        self.assertEqual(len(self.upstream_calls()), 3)

    def test_a_refusal_is_charged_its_reservation_and_ends_the_conversation(self):
        original = self.fake.respond

        def refuse(payload, api="responses", headers=None):
            status, body = original(payload, api, headers)
            return status, dict(body, stop_reason="refusal", content=[])
        self.fake.respond = refuse
        body = first_request(stream=False)
        (status, _, error), _ = self.post(body)
        self.assertEqual((status, json.loads(error)["error"]["code"]), (424, "upstream_refusal"))
        settle, reserve = self.records("settle")[0], self.records("reserve")[0]
        self.assertEqual((settle["status"], settle["charged_microusd"]), ("refusal", reserve["reserved_microusd"]))


class RestartTests(FrontCase):
    def test_a_conversation_continues_on_a_restarted_relay(self):
        body = first_request()
        (_, _, raw), _ = self.post(body)
        self.relay.shutdown()
        self.relay.server_close()
        self.ledger.close()
        self.ledger = g.Ledger(self.ledger_path, upstream_kind=g.TEST_UPSTREAM_KIND, model=SONNET, messages_front=True)
        self.gateway = self.make_gateway()
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()
        (status, _, raw), _ = self.post(next_request(body, raw, "a.go"))
        self.assertEqual(status, 200, raw)
        self.assertEqual([(r["conversation"], r["turn"]) for r in self.records("reserve")], [(SESSION, 1), (SESSION, 2)])


class ConcurrencyTests(FrontCase):
    """Two relays (two processes' worth: separate Gateway and Ledger
    objects) on one ledger file run turns at the same time; the ledger's
    lock keeps every reservation within the cap."""

    cap_microusd = 200_000

    def test_concurrent_turns_on_one_ledger_never_commit_past_the_cap(self):
        self.fake.mode = "expensive"  # every turn settles near its bound
        self.fake.delay = 0.2  # overlap the two relays' upstream calls
        second_ledger = g.Ledger(self.ledger_path, upstream_kind=g.TEST_UPSTREAM_KIND, model=SONNET, messages_front=True)
        self.addCleanup(second_ledger.close)
        second = g.Gateway(model=SONNET, ledger=second_ledger, token=TOKEN, log=self.events.append,
                           upstream=g.LoopbackTestUpstream(self.server.server_address[1], SONNET),
                           max_input_bytes=1 << 20, messages_front=True)
        relay = g.start_server(second)
        threading.Thread(target=relay.serve_forever, daemon=True).start()
        self.addCleanup(relay.server_close)
        self.addCleanup(relay.shutdown)
        results = []

        def one(n):
            port = (self.gateway, second)[n % 2].port
            body = json.dumps(first_request(max_tokens=2048)).encode()
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=60)
            connection.request("POST", "/v1/messages", body=body, headers={
                "Content-Type": "application/json", "x-api-key": TOKEN, "anthropic-version": "2023-06-01",
                "anthropic-beta": BETAS, "x-opencode-session-id": f"{SESSION}c{n:02d}"})
            results.append(connection.getresponse().status)
            connection.close()
        threads = [threading.Thread(target=one, args=(n,)) for n in range(12)]
        for t in threads:
            t.start()
        for t in threads:
            t.join(60)
        self.assertEqual(len(results), 12)
        self.assertIn(402, results)
        self.assertIn(200, results)
        # Replay the ledger: at every reserve the committed amount (settled
        # charges plus open reservations) stays within the cap.
        committed, reserved, overlapped = 0, {}, False
        for record in self.records():
            if record["type"] == "reserve":
                overlapped = overlapped or bool(reserved)
                reserved[record["id"]] = record["reserved_microusd"]
                committed += record["reserved_microusd"]
                self.assertLessEqual(committed, self.cap_microusd)
            elif record["type"] == "settle":
                committed += record["charged_microusd"] - reserved.pop(record["id"])
        self.assertTrue(overlapped, "the two relays never held reservations at the same time")
        self.assertLessEqual(self.ledger.report()["charged_microusd_total"], self.cap_microusd)
        self.assertEqual(len(self.records("refused")), results.count(402))
        self.assertEqual(len(self.upstream_calls()), results.count(200))


class FrontOnlyWhenServedTests(FrontCase):
    def test_a_relay_started_without_the_front_answers_404(self):
        self.relay.shutdown()
        self.relay.server_close()
        self.gateway = self.make_gateway(messages_front=False)
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()
        (status, _, error), _ = self.post(first_request())
        self.assertEqual((status, json.loads(error)["error"]["code"]), (404, "messages_front_not_served"))
        self.assertEqual(self.upstream_calls(), [])


class BlockedRecordTests(FrontCase):
    def test_a_blocked_turn_names_its_conversation_and_turn(self):
        doc = {"schema": g.FORBIDDEN_SCHEMA, "version": g.FORBIDDEN_VERSION, "normalization": g.FORBIDDEN_NORMALIZATION,
               "entries": [{"id": "leak-1", "text": "double charge window", "mode": "words"}]}
        self.relay.shutdown()
        self.relay.server_close()
        self.gateway = self.make_gateway(forbidden=g.ForbiddenPhrases(json.dumps(doc).encode()))
        self.relay = g.start_server(self.gateway)
        threading.Thread(target=self.relay.serve_forever, daemon=True).start()
        body = first_request()
        (_, _, raw), _ = self.post(body)
        self.post(next_request(body, raw, "the double charge window"))
        blocked = self.records("blocked")[0]
        self.assertEqual((blocked["api"], blocked["conversation"], blocked["turn"]), ("messages", SESSION, 2))


if __name__ == "__main__":
    unittest.main()

#!/usr/bin/env python3
"""TC-314, TC-389: tests of the dry-run upstream's concurrency, seeded delays and tool mode
(scripts/fake_model_upstream.py). Loopback only; no model and no key."""
from __future__ import annotations

import http.client
import json
import sys
import threading
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_model_upstream as f  # noqa: E402
import fake_stage_model as stage_model  # noqa: E402


def payload(item: int) -> dict:
    prompt = f"Role: investigate\n<review-input>\n{json.dumps({'item': item})}\n</review-input>"
    return {"model": "fixture", "input": [{"role": "user", "content": prompt}], "max_output_tokens": 64}


class SeededDelayTest(unittest.TestCase):
    def test_delay_depends_on_seed_and_request_only(self):
        a = [f.request_delay(payload(i), 1.0, 2.0, 7) for i in range(20)]
        self.assertEqual(a, [f.request_delay(payload(i), 1.0, 2.0, 7) for i in range(20)])
        self.assertTrue(all(1.0 <= d < 3.0 for d in a))
        self.assertNotEqual(a, [f.request_delay(payload(i), 1.0, 2.0, 8) for i in range(20)])
        self.assertEqual(f.request_delay(payload(1), 1.5, 0.0, 7), 1.5)
        # The attachment and other request fields do not move the delay.
        other = payload(3)
        other["input"].insert(0, {"role": "user", "content": "1: " + "a" * 64})
        self.assertEqual(f.request_delay(other, 0.0, 2.0, 7), f.request_delay(payload(3), 0.0, 2.0, 7))


class ConcurrentAnswersTest(unittest.TestCase):
    def test_requests_are_answered_concurrently(self):
        fake = f.FakeUpstream("normal", None, delay=0.4)
        server = f.make_server(fake)
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        port = server.server_address[1]
        statuses: list[int] = []
        lock = threading.Lock()

        def call(i: int) -> None:
            conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
            conn.request("POST", "/v1/responses", json.dumps(payload(i)), {"Content-Type": "application/json"})
            status = conn.getresponse().status
            conn.close()
            with lock:
                statuses.append(status)

        start = time.monotonic()
        threads = [threading.Thread(target=call, args=(i,)) for i in range(4)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        elapsed = time.monotonic() - start
        self.assertEqual(statuses, [200] * 4)
        self.assertEqual(fake.calls, 4)
        self.assertGreaterEqual(fake.peak, 2)
        self.assertEqual(fake.in_flight, 0)
        # Four answers 0.4 s late each, one after another, would take 1.6 s.
        self.assertLess(elapsed, 1.2)


class InvestigationExchangesTest(unittest.TestCase):
    """TC-861: with the comparison candidates on, each whole-run investigation
    exchange gets a distinct valid answer told apart by its output contract;
    the comparison exchange is rejected once, then compares; the second defect
    exchange is rejected once, then repeats a reported candidate and adds a
    new one."""

    INPUT = {"scope": {"whole_run": True, "excerpts": [
        {"id": "ev_" + "a" * 24, "path": "app/main.go", "start_line": 1, "end_line": 3, "kind": "code", "text": "1| a\n2| b\n3| c"},
        {"id": "ev_" + "b" * 24, "path": "app/other.go", "start_line": 1, "end_line": 2, "kind": "code", "text": "1| d\n2| e"},
    ]}}

    @staticmethod
    def payload(contract):
        return {"model": "m", "input": [{"role": "user", "content": "Role: investigate\n" + contract}]}

    def test_purposes(self):
        self.assertEqual(f.purpose_of(self.payload("... Return no contract_comparisons: a later request of this task compares "
                                                   "documents.contracts.")), "defects")
        self.assertEqual(f.purpose_of(self.payload("Return no candidates, strengths or leads: an earlier request of this task "
                                                   "reported them.")), "contract_comparisons")
        self.assertEqual(f.purpose_of(self.payload("Return at most 4 candidates, each a defect already_reported does not list")),
                         "defect_perspectives")
        self.assertEqual(f.purpose_of(self.payload("Role: investigate")), "")
        # A reviewed source quoting a contract does not make a request one of the exchanges.
        quoted = "<review-input>\n" + json.dumps({"text": "each a defect already_reported does not list"}) + "\n</review-input>"
        self.assertEqual(f.purpose_of(self.payload("Role: investigate\n" + quoted)), "")
        for marker in f.PURPOSE_MARKERS:  # each phrase is in the product's contracts
            self.assertIn(marker[1], (Path(__file__).resolve().parent.parent / "internal/worker/review/investigation_passes.go").read_text())

    def test_answers(self):
        defects = f.result_for("investigate", self.INPUT, purpose="defects")
        self.assertNotIn("contract_comparisons", defects)
        self.assertTrue(defects["candidates"])
        comparisons = f.result_for("investigate", self.INPUT, purpose="contract_comparisons")
        self.assertEqual(comparisons, {"contract_comparisons": {}})  # not a list: rejected, a repair follows
        repaired = f.result_for("investigate", dict(self.INPUT, repair={"output_errors": ["output_schema_invalid"]}),
                                purpose="contract_comparisons")
        self.assertEqual(list(repaired), ["contract_comparisons"])
        self.assertIsInstance(repaired["contract_comparisons"], list)
        first = f.result_for("investigate", self.INPUT, purpose="defect_perspectives")["candidates"]
        self.assertEqual(len(first), 1)
        ids = first[0]["evidence_ids"]
        self.assertEqual(len(ids), 2)
        self.assertEqual(ids[0], ids[1])  # evidence_id_duplicate: the product asks for a repair
        repaired = f.result_for("investigate", dict(self.INPUT, repair={"codes": ["evidence_id_duplicate"]}),
                                purpose="defect_perspectives")["candidates"]
        # The repeat cites the defect exchange's line as a range of its own (a narrowed duplicate).
        self.assertEqual(defects["candidates"][0]["evidence_ids"], ["ev_" + "a" * 24 + ":1-1"])
        self.assertEqual([c["evidence_ids"] for c in repaired], [defects["candidates"][0]["evidence_ids"], ["ev_" + "b" * 24]])
        # Without the split the first exchange cites the whole excerpt, as before.
        self.assertEqual(f.result_for("investigate", self.INPUT)["candidates"][0]["evidence_ids"], ["ev_" + "a" * 24])


class LeadsTest(unittest.TestCase):
    """TC-338: the --leads double names leads only when the request offers
    them and the investigation has a candidate, every lead for that
    candidate and never for a name a sent excerpt declares, and answers the
    follow-up with one result per candidate or lead."""

    INPUT = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": [
        {"id": "ev_" + "a" * 24, "path": "app/main.go", "start_line": 3, "end_line": 6, "kind": "code",
         "text": "3| func main() {\n4| \tstore.Load(1)\n5| \tvault.Token()\n6| \thelper.Local()\n7| }"},
        {"id": "ev_" + "b" * 24, "path": "helper/h.go", "start_line": 1, "end_line": 1, "kind": "code",
         "text": "1| func Local() int { return 1 }"},
    ]}}

    def test_investigate_names_undeclared_calls(self):
        out = f.result_for("investigate", self.INPUT, leads=True)
        self.assertEqual([(x["symbol"], x["evidence_id"], x["candidate"]) for x in out["leads"]],
                         [("Load", "ev_" + "a" * 24 + ":4-4", 1), ("Token", "ev_" + "a" * 24 + ":5-5", 1)])
        self.assertNotIn("leads", f.result_for("investigate", self.INPUT))
        # A call into a sent path's package comes first, a standard-library
        # call after the other calls.
        standard = json.loads(json.dumps(self.INPUT))
        standard["scope"]["excerpts"][0]["text"] = "3| func main() {\n4| \tfmt.Println(1)\n5| \tvault.Token()\n6| \thelper.Open()\n7| }"
        self.assertEqual([(x["symbol"], x["evidence_id"], x["candidate"]) for x in f.result_for("investigate", standard, leads=True)["leads"]],
                         [("Open", "ev_" + "a" * 24 + ":6-6", 1), ("Token", "ev_" + "a" * 24 + ":5-5", 1), ("Println", "ev_" + "a" * 24 + ":4-4", 1)])
        unoffered = json.loads(json.dumps(self.INPUT))
        del unoffered["scope"]["lead_limit"]
        self.assertNotIn("leads", f.result_for("investigate", unoffered, leads=True))
        # No candidate, no lead: a lead names the candidate it follows.
        uncited = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": []}}
        out = f.result_for("investigate", uncited, leads=True)
        self.assertEqual(out["candidates"], [])
        self.assertNotIn("leads", out)

    def test_follow_up_refines_and_adds(self):
        follow = {"scope": {"snapshot_manifest_digest": "0" * 64, "excerpts": [
            {"id": "ev_" + "a" * 24, "path": "app/main.go", "start_line": 4, "end_line": 4, "kind": "code", "text": "4| \tstore.Load(1)"},
            {"id": "ev_" + "c" * 24, "path": "store/s.go", "start_line": 10, "end_line": 14, "kind": "code", "text": "10| func Load(n int) {"}]},
            "leads": [{"id": "lead_1", "evidence_id": "ev_" + "a" * 24, "candidate_id": "investigate_1", "resolved_evidence_ids": ["ev_" + "c" * 24]},
                      {"id": "lead_2", "evidence_id": "ev_" + "a" * 24, "candidate_id": "investigate_1", "resolved_evidence_ids": ["ev_" + "c" * 24]},
                      {"id": "lead_3", "evidence_id": "ev_" + "a" * 24, "candidate_id": "investigate_1", "resolved_evidence_ids": []}],
            "candidates": [{"id": "investigate_1", "evidence_ids": ["ev_" + "a" * 24]}]}
        results = f.result_for("leads", follow, leads=True)["results"]
        self.assertEqual([(r["basis"], r["disposition"], r["evidence_ids"]) for r in results],
                         [("investigate_1", "refined", ["ev_" + "a" * 24, "ev_" + "c" * 24]), ("lead_2", "added", ["ev_" + "a" * 24, "ev_" + "c" * 24])])
        self.assertNotIn("lead_3", [r["basis"] for r in results])  # nothing resolved, nothing to cite
        repeated = f.result_for("leads", follow, shape=1.0, leads=True)["results"]
        self.assertEqual(len(repeated), 4)
        self.assertEqual(repeated[0], repeated[1])
        # A refinement keeps every citation of its candidate first and adds
        # one, a resolved excerpt that is not partial (not the lead's line).
        cited = json.loads(json.dumps(follow))
        cited["candidates"][0]["evidence_ids"] = ["ev_" + "d" * 24, "ev_" + "e" * 24]
        first = f.result_for("leads", cited, leads="project")["results"][0]
        self.assertEqual((first["disposition"], first["evidence_ids"]),
                         ("refined", ["ev_" + "d" * 24, "ev_" + "e" * 24, "ev_" + "c" * 24]))
        # A candidate that already cites six is refined with a seventh.
        six = json.loads(json.dumps(follow))
        six["candidates"][0]["evidence_ids"] = ["ev_" + c * 24 for c in "def012"]
        first = f.result_for("leads", six, leads=True)["results"][0]
        self.assertEqual((first["disposition"], len(first["evidence_ids"]), first["evidence_ids"][-1]), ("refined", 7, "ev_" + "c" * 24))
        # The first lead resolved only partially gives nothing, and the
        # candidate's next lead refines it: a basis is used only once a result
        # is emitted.
        partial = json.loads(json.dumps(follow))
        partial["leads"][0]["partial_evidence_ids"] = ["ev_" + "c" * 24]
        self.assertEqual([(r["basis"], r["disposition"], r["evidence_ids"]) for r in f.result_for("leads", partial, leads=True)["results"]],
                         [("investigate_1", "refined", ["ev_" + "a" * 24, "ev_" + "c" * 24])])

    PROJECT = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": [
        {"id": "ev_" + "a" * 24, "path": "app/main.go", "start_line": 3, "end_line": 9, "kind": "code",
         "text": "3| func Run(n int) int {\n4| \tif check(n) {\n5| \t\treturn total(n) + len(xs)\n6| \t}\n7| \tfmt.Println(n)\n"
                 "8| \treturn s.Save(n) + store.Load(n) + Run(n)\n9| }"},
    ]}}

    def test_project_mode_names_undeclared_project_calls(self):
        ev = "ev_" + "a" * 24
        named = [(x["symbol"], x["evidence_id"], x["need"], x["candidate"]) for x in f.result_for("investigate", self.PROJECT, leads="project")["leads"]]
        # Unqualified calls before calls on a receiver; no builtin (len), no
        # keyword (if), no standard namespace (fmt) and no name a sent
        # excerpt declares (Run).
        self.assertEqual(named, [("check", ev + ":4-4", "definition", 1), ("total", ev + ":5-5", "definition", 1), ("Save", ev + ":8-8", "definition", 1)])
        # The qualified mode is unchanged: qualified calls only.
        self.assertEqual([x["symbol"] for x in f.result_for("investigate", self.PROJECT, leads=True)["leads"]], ["Save", "Load", "Println"])
        self.assertEqual(f.result_for("investigate", self.PROJECT, leads="qualified"), f.result_for("investigate", self.PROJECT, leads=True))

    def test_project_mode_leaves_out_builtins_of_six_languages(self):
        lines = {
            "a/x.py": ["print(len(items))", "value = sorted(items)", "logging.info(x)", "return compute(items)"],
            "a/x.ts": ["console.log(parseInt(s))", "const d = new Widget(s)", "if (isNaN(s)) {", "return compute(s)"],
            "a/X.java": ["System.out.println(s.toString())", "String t = String.valueOf(s)", "return compute(s);"],
            "a/x.c": ["char *p = malloc(sizeof(int));", "printf(\"%d\", n);", "return compute(n);"],
            "a/x.rs": ["let v = Some(x).unwrap();", "println!(\"{}\", v);", "compute(v)"],
            "a/x.go": ["n := len(append(xs, 1))", "panic(err)", "return compute(n)"],
        }
        for path, body in lines.items():
            text = "\n".join(f"{i + 1}| {line}" for i, line in enumerate(body))
            request = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": [
                {"id": "ev_" + "a" * 24, "path": path, "start_line": 1, "end_line": len(body), "kind": "code", "text": text}]}}
            with self.subTest(path=path):
                self.assertEqual([x["symbol"] for x in f.result_for("investigate", request, leads="project")["leads"]], ["compute"])

    def test_project_mode_leaves_out_names_the_sent_code_declares(self):
        lines = {
            # a JS/TS method head with no type before its name, with and
            # without a return type; a call that opens a callback block is
            # still a call
            "a/w.ts": ["class Widget {", "  load(x) {", "    return compute(x)", "  }", "  size(): number {", "    return 1", "  }",
                       "}", "run(() => {", "  Widget.load(1)", "})"],
            # a Python class with a base, a Rust struct and a C struct
            "a/m.py": ["class Store(Base):", "    def save(self, x):", "        return Store(compute(x))"],
            "a/s.rs": ["struct Pair(i32, i32);", "fn make() -> Pair {", "    Pair(compute(), 1)", "}"],
        }
        for path, body in lines.items():
            text = "\n".join(f"{i + 1}| {line}" for i, line in enumerate(body))
            request = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": [
                {"id": "ev_" + "a" * 24, "path": path, "start_line": 1, "end_line": len(body), "kind": "code", "text": text}]}}
            want = ["compute", "run"] if path == "a/w.ts" else ["compute"]
            with self.subTest(path=path):
                self.assertEqual([x["symbol"] for x in f.result_for("investigate", request, leads="project")["leads"]], want)

    def test_project_mode_reads_no_call_in_a_string(self):
        lines = {
            # SQL in a Go raw string across lines and a Go const block
            "a/q.go": ["const (", "\tlimit = 3", ")", "var q = `SELECT clock_timestamp()", "WHERE EXISTS (SELECT 1)`",
                       "rows := db.Query(q, fmt.Sprintf(\"%d\", count(n)))"],
            # a call in a quoted string, a JS template literal and a Python docstring
            "a/s.ts": ["log(\"retry(later)\")", "const t = `wait(${n})`", "return compute(t)"],
            "a/d.py": ['"""Runs report(x) on', 'every row."""', "return compute('x(y)')"],
        }
        want = {"a/q.go": ["count", "Query"], "a/s.ts": ["log", "compute"], "a/d.py": ["compute"]}
        for path, body in lines.items():
            text = "\n".join(f"{i + 1}| {line}" for i, line in enumerate(body))
            request = {"scope": {"snapshot_manifest_digest": "0" * 64, "lead_limit": 3, "excerpts": [
                {"id": "ev_" + "a" * 24, "path": path, "start_line": 1, "end_line": len(body), "kind": "code", "text": text}]}}
            with self.subTest(path=path):
                self.assertEqual([x["symbol"] for x in f.result_for("investigate", request, leads="project")["leads"]], want[path])


class MessagesShapeTest(unittest.TestCase):
    """The Messages endpoint gives the scripted answer the Responses endpoint
    gives to the same request, in the Messages shape, and its dumps read the
    same through payload_messages."""

    def post(self, port, path, body):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        conn.request("POST", path, json.dumps(body), {"Content-Type": "application/json"})
        response = conn.getresponse()
        result = response.status, json.loads(response.read())
        conn.close()
        return result

    def test_same_answer_in_both_shapes(self):
        import tempfile
        tmp = tempfile.TemporaryDirectory(prefix="fake-dump-")
        self.addCleanup(tmp.cleanup)
        dump = Path(tmp.name)
        fake = f.FakeUpstream("normal", dump)
        server = f.make_server(fake)
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        port = server.server_address[1]
        responses = payload(1)
        responses["input"].insert(0, {"role": "system", "content": "be brief"})
        messages = {"model": "fixture", "max_tokens": 64, "system": "be brief",
                    "messages": [{"role": "user", "content": responses["input"][1]["content"]}],
                    "output_config": {"effort": "low"}}
        status, a = self.post(port, "/v1/responses", responses)
        self.assertEqual(status, 200)
        status, b = self.post(port, "/v1/messages", messages)
        self.assertEqual(status, 200)
        self.assertEqual((b["type"], b["stop_reason"], b["model"]), ("message", "end_turn", "fixture-fake"))
        self.assertEqual([block["type"] for block in b["content"]], ["thinking", "text"])
        self.assertEqual(b["content"][1]["text"], a["output"][0]["content"][0]["text"])
        self.assertEqual(set(b["usage"]), {"input_tokens", "output_tokens", "cache_creation_input_tokens",
                                           "cache_read_input_tokens", "output_tokens_details"})
        thinking = b["usage"]["output_tokens_details"]["thinking_tokens"]  # the real API's breakdown of output_tokens
        self.assertTrue(0 < thinking <= b["usage"]["output_tokens"])
        self.assertLessEqual(b["usage"]["output_tokens"], 64)
        dumps = [json.loads(p.read_text()) for p in sorted(dump.glob("*.json"))]
        self.assertEqual(dumps[1], messages)  # the payload as received
        self.assertEqual(f.payload_messages(dumps[0]), f.payload_messages(dumps[1]))
        fake.mode = "fail"
        status, error = self.post(port, "/v1/messages", messages)
        self.assertEqual((status, error["type"], error["error"]["type"]), (500, "error", "api_error"))
        # TC-450: capped answers as a model that used its whole output cap: the provider's cap stop,
        # the cap as output usage and half the text (OpenCode reads it as finish reason length).
        fake.mode = "capped"
        status, b = self.post(port, "/v1/messages", messages)
        self.assertEqual((status, b["stop_reason"], b["usage"]["output_tokens"]), (200, "max_tokens", 64))
        self.assertLess(len(b["content"][1]["text"]), len(a["output"][0]["content"][0]["text"]))
        status, c = self.post(port, "/v1/responses", responses)
        self.assertEqual((status, c["status"], c["incomplete_details"], c["output"][0]["status"], c["usage"]["output_tokens"]),
                         (200, "incomplete", {"reason": "max_output_tokens"}, "incomplete", responses["max_output_tokens"]))
        events = f.sse_events(c).decode()
        self.assertIn("event: response.incomplete", events)
        self.assertNotIn("event: response.completed", events)

    def test_messages_stream_carries_the_same_answer(self):
        # OpenCode's Anthropic provider asks for a stream; the double answers
        # it with the Messages events of the same reply, so a request from
        # OpenCode reaches the dump and completes.
        fake = f.FakeUpstream("normal", None)
        server = f.make_server(fake)
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        port = server.server_address[1]
        messages = {"model": "fixture", "max_tokens": 64,
                    "messages": [{"role": "user", "content": [{"type": "text", "text": payload(1)["input"][0]["content"]}]}]}
        status, whole = self.post(port, "/v1/messages", messages)
        self.assertEqual(status, 200)
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        conn.request("POST", "/v1/messages", json.dumps(dict(messages, stream=True)), {"Content-Type": "application/json"})
        response = conn.getresponse()
        self.assertEqual((response.status, response.getheader("Content-Type")), (200, "text/event-stream"))
        events = [json.loads(line[len("data: "):]) for line in response.read().decode().splitlines()
                  if line.startswith("data: ")]
        conn.close()
        self.assertEqual([e["type"] for e in events][0], "message_start")
        self.assertEqual([e["type"] for e in events][-1], "message_stop")
        text = "".join(e["delta"]["text"] for e in events
                       if e["type"] == "content_block_delta" and e["delta"]["type"] == "text_delta")
        self.assertEqual(text, whole["content"][1]["text"])
        stop = next(e for e in events if e["type"] == "message_delta")
        self.assertEqual(stop["delta"]["stop_reason"], "end_turn")
        self.assertEqual(stop["usage"]["output_tokens"], whole["usage"]["output_tokens"])
        self.assertEqual(stop["usage"]["output_tokens_details"], whole["usage"]["output_tokens_details"])  # only on the final delta
        start = next(e for e in events if e["type"] == "message_start")
        self.assertNotIn("output_tokens_details", start["message"]["usage"])
        # The thinking block streams first, its signature as a signature_delta
        # (what a client passes back unchanged on the next turn).
        starts = [e["content_block"]["type"] for e in events if e["type"] == "content_block_start"]
        self.assertEqual(starts, ["thinking", "text"])
        signature = "".join(e["delta"]["signature"] for e in events
                            if e["type"] == "content_block_delta" and e["delta"]["type"] == "signature_delta")
        self.assertTrue(signature.startswith("fake-signature-"))
        self.assertEqual([e["index"] for e in events if e["type"] == "content_block_stop"], [0, 1])

    def test_dump_keeps_headers_without_credentials(self):
        import tempfile
        tmp = tempfile.TemporaryDirectory(prefix="fake-dump-")
        self.addCleanup(tmp.cleanup)
        dump = Path(tmp.name)
        fake = f.FakeUpstream("normal", dump)
        server = f.make_server(fake)
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        conn = http.client.HTTPConnection("127.0.0.1", server.server_address[1], timeout=10)
        body = {"model": "fixture", "max_tokens": 8, "messages": [{"role": "user", "content": "hi"}]}
        conn.request("POST", "/v1/messages", json.dumps(body), {"Content-Type": "application/json", "x-api-key": "sk-secret-value",
                                                                "Authorization": "Bearer sk-secret-value",
                                                                "anthropic-beta": "thinking-binding-controls-2026-08-01"})
        conn.getresponse().read()
        conn.close()
        headers = json.loads((dump / "0001.headers").read_text())
        self.assertEqual(headers["anthropic-beta"], "thinking-binding-controls-2026-08-01")
        self.assertNotIn("sk-secret-value", (dump / "0001.headers").read_text())
        # Readers of a dump take *.json only.
        self.assertEqual(sorted(p.name for p in dump.glob("*.json")), ["0001.json"])

    def test_cache_breakpoints_answer_with_cache_usage(self):
        fake = f.FakeUpstream("normal", None)
        text = "x" * 4000
        first = {"model": "fixture", "max_tokens": 64,
                 "system": [{"type": "text", "text": "s" * 4000, "cache_control": {"type": "ephemeral"}}],
                 "messages": [{"role": "user", "content": [{"type": "text", "text": text, "cache_control": {"type": "ephemeral"}}]}]}
        _, a = fake.respond(first, "messages")
        self.assertEqual(a["usage"]["cache_read_input_tokens"], 0)
        self.assertGreater(a["usage"]["cache_creation_input_tokens"], 1900)
        # The next turn re-sends that prefix (without the old breakpoint) and
        # marks its new end: the earlier prefix is read, the new part written.
        second = json.loads(json.dumps(first))
        del second["messages"][0]["content"][0]["cache_control"]
        second["messages"] += [{"role": "assistant", "content": [{"type": "text", "text": "y" * 400}]},
                               {"role": "user", "content": [{"type": "text", "text": "z" * 400, "cache_control": {"type": "ephemeral"}}]}]
        _, b = fake.respond(second, "messages")
        # The new breakpoint looks back to the prefix the first request
        # wrote, so the whole first turn is read and only the new part written.
        self.assertEqual(b["usage"]["cache_read_input_tokens"], a["usage"]["cache_creation_input_tokens"])
        self.assertTrue(0 < b["usage"]["cache_creation_input_tokens"] < 300)
        third = json.loads(json.dumps(second))
        third["messages"][0]["content"][0]["cache_control"] = {"type": "ephemeral"}
        _, c = fake.respond(third, "messages")
        self.assertGreater(c["usage"]["cache_read_input_tokens"], a["usage"]["cache_creation_input_tokens"])
        self.assertEqual(c["usage"]["cache_creation_input_tokens"], 0)
        # Without a breakpoint the usage is as before: no cache tokens.
        _, d = fake.respond({"model": "fixture", "max_tokens": 64, "messages": [{"role": "user", "content": text}]}, "messages")
        self.assertEqual((d["usage"]["cache_creation_input_tokens"], d["usage"]["cache_read_input_tokens"]), (0, 0))
        self.assertEqual(d["usage"]["input_tokens"], 1000)


class ToolModeTest(unittest.TestCase):
    """--tools: a request that offers tools gets the plan's next tool call in
    the shape of its API, and after the last step the role's answer citing
    what a read served (docs/REVIEW.md#모델-직접-읽기). A request without
    tools is answered as before."""

    SERVED = "codeye read_source\nevidence_id: ev_0123456789abcdef01234567\nlines: 3-9\n3: func Charge() {}"

    def responses(self, results=()):
        body = payload(1)
        body["tools"] = [{"type": "function", "name": n} for n in ("codeye_read_source", "codeye_search_source", "codeye_list_files")]
        for i, r in enumerate(results):
            body["input"].append({"type": "function_call", "call_id": f"c{i}", "name": "codeye_read_source", "arguments": "{}"})
            body["input"].append({"type": "function_call_output", "call_id": f"c{i}", "output": r})
        return body

    def messages(self, results=()):
        body = {"model": "fixture", "max_tokens": 64, "messages": [{"role": "user", "content": payload(1)["input"][0]["content"]}],
                "tools": [{"name": "codeye_read_source", "input_schema": {"type": "object"}}]}
        for i, r in enumerate(results):
            body["messages"].append({"role": "assistant", "content": [{"type": "tool_use", "id": f"t{i}", "name": "codeye_read_source", "input": {}}]})
            body["messages"].append({"role": "user", "content": [{"type": "tool_result", "tool_use_id": f"t{i}", "content": r}]})
        return body

    def answer(self, body):
        text = body["output"][0]["content"][0]["text"]
        return json.loads(text)["result"]

    def test_explore_preset_lists_reads_searches_then_cites(self):
        fake = f.FakeUpstream("normal", None, tools="explore")
        self.assertEqual(f.offered_tools(self.responses()), ["codeye_read_source", "codeye_search_source", "codeye_list_files"])
        status, body = fake.respond(self.responses())
        self.assertEqual((status, body["output"][0]["type"], body["output"][0]["name"]), (200, "function_call", "codeye_list_files"))
        _, body = fake.respond(self.responses(["svc/b/charge.go\nsvc/a/creds.go\n(list cut at 400 paths: narrow it with path_prefix)"]))
        self.assertEqual(json.loads(body["output"][0]["arguments"]), {"path": "svc/b/charge.go", "start_line": 1, "end_line": 20})
        _, body = fake.respond(self.responses(["svc/b/charge.go 120 bytes", self.SERVED]))
        self.assertEqual(body["output"][0]["name"], "codeye_search_source")
        self.assertEqual(json.loads(body["output"][0]["arguments"]), {"text": "func"})
        _, body = fake.respond(self.responses(["svc/b/charge.go 120 bytes", self.SERVED, "no match"]))
        self.assertEqual(body["output"][0]["type"], "message")
        cited = [e for c in self.answer(body)["candidates"] for e in c["evidence_ids"]]
        self.assertEqual(cited, ["ev_0123456789abcdef01234567:3-9"])
        # The stream of a tool call carries its arguments.
        events = f.sse_events(fake.respond(self.responses())[1]).decode()
        self.assertIn("response.function_call_arguments.delta", events)

    def test_messages_shape_uses_tool_use(self):
        fake = f.FakeUpstream("normal", None, tools="explore")
        status, body = fake.respond(self.messages(), "messages")
        self.assertEqual((status, body["stop_reason"]), (200, "tool_use"))
        self.assertEqual([b["type"] for b in body["content"]], ["thinking", "tool_use"])
        self.assertEqual(body["content"][1]["name"], "codeye_list_files")
        self.assertEqual(body["content"][1]["caller"], {"type": "direct"})  # the real API tags every tool_use block
        events = [json.loads(line[6:]) for line in f.message_events(body).decode().splitlines() if line.startswith("data: ")]
        started = next(e for e in events if e["type"] == "content_block_start" and e["content_block"]["type"] == "tool_use")
        self.assertEqual(started["content_block"]["caller"], {"type": "direct"})
        self.assertIn("input_json_delta", f.message_events(body).decode())
        self.assertEqual(f.tool_results(self.messages(["a", "b"])), ["a", "b"])

    def test_presets_and_plan_files(self):
        import tempfile
        endless = f.FakeUpstream("normal", None, tools="endless")
        for n in range(3):
            _, body = endless.respond(self.responses([self.SERVED] * n))
            self.assertEqual(body["output"][0]["name"], "codeye_read_source")
        foreign = f.FakeUpstream("normal", None, tools="foreign")
        self.assertEqual(foreign.respond(self.responses())[1]["output"][0]["name"], "read")
        self.assertEqual(foreign.respond(self.responses(["unavailable tool"]))[1]["output"][0]["type"], "message")
        tmp = tempfile.TemporaryDirectory(prefix="fake-plan-")
        self.addCleanup(tmp.cleanup)
        plan = Path(tmp.name) / "plan.json"
        plan.write_text(json.dumps({"steps": [{"name": "codeye_read_source", "arguments": {"path": "a.go", "start_line": 3, "end_line": 9}}],
                                    "final": "unserved"}))
        planned = f.FakeUpstream("normal", None, tools=str(plan))
        self.assertEqual(json.loads(planned.respond(self.responses())[1]["output"][0]["arguments"])["path"], "a.go")
        cited = [e for c in self.answer(planned.respond(self.responses([self.SERVED]))[1])["candidates"] for e in c["evidence_ids"]]
        self.assertEqual(cited, ["ev_0123456789abcdef01234567:109-114"])
        # Read again on every request: a test may rewrite the plan.
        plan.write_text(json.dumps({"steps": []}))
        self.assertEqual(planned.respond(self.responses())[1]["output"][0]["type"], "message")
        # Without tools in the request the mode answers as before.
        self.assertEqual(planned.respond(payload(1))[1]["output"][0]["type"], "message")


class StageModel(unittest.TestCase):
    """TC-1717: the scripted mock of a stage analysis."""

    TOOLS = [{"type": "function", "name": "codeye_" + n} for n in
             ("list_files", "read_file", "search", "run", "output", "stop", "app_start", "browser", "load", "write_file", "record", "records", "finish")]

    def talk(self, stage, share="", tools=None):
        """Every call the fake makes for a stage, each answered as the platform would, and its closing text."""
        upstream = f.FakeUpstream("normal", None, stages=True)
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

#!/usr/bin/env python3
"""A loopback double of a model provider, so the product and OpenCode run end to end without a model or a key.

It is NOT a model: every reply is fixed, and results produced through it say
nothing about quality.

`POST /v1/responses` answers in the OpenAI Responses shape, `POST /v1/messages`
in the Anthropic Messages shape (a `thinking` block with empty text and a
signature, then the answer) and `POST /v1/chat/completions` as a self-served
OpenAI-compatible server (`reasoning_content`, `tool_calls`). A request with
`"stream": true` gets the same reply as server-sent events of its shape.

What a request is answered with:
- a request of an analysis stage (its prompt names the stage): the next
  scripted tool call of that stage (`fake_stage_model.py`), then a closing
  sentence;
- the two questions of `codeye model probe`: the sum, and for the one that
  names a file, a call of the tool it names and then the sum of the file's
  numbers;
- anything else: a placeholder sentence.
The step of a request is the number of tool results it already carries.

`--mode`: `normal`; `fail` (HTTP 500), `unauthorized` (HTTP 401) and
`unavailable` (HTTP 503) answer every request with that error in the shape of
the endpoint.
`--max-pictures-file FILE` answers a request with more pictures than the
number the file holds at that moment with HTTP 400.
`--dump DIR` writes each payload as received and its request headers beside it
(`NNNN.headers`, without the credential headers).
`--tls-cert CERT --tls-key KEY` serves HTTPS (an internal endpoint behind a
private CA, docs/OPERATIONS.md#운영자-ca).

Stdlib only.
"""
from __future__ import annotations

import argparse
import http.server
import json
import os
import re
import signal
import ssl
import sys
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_stage_model  # noqa: E402

TEXT = "Placeholder from the fake upstream; no model produced this text."
# Request headers a dump never keeps: the credentials.
CREDENTIAL_HEADERS = frozenset({"authorization", "x-api-key", "api-key", "cookie", "proxy-authorization"})
# The questions of `codeye model probe` (cmd/codeye/model.go).
SUM_QUESTION = re.compile(r"\bAdd (\d+) and (\d+)\.")
FILE_QUESTION = re.compile(r"\bRead the file (\S+) with the (codeye_[a-z_]+) tool\. It holds two numbers\.")
FILE_LINE = re.compile(r"^\s*(?:\d+\s*[:|]\s*)?(\d+)\s*$", re.M)


def content_text(content) -> str:
    """The text of a message: a string or the
    list of input_text (or Messages text) parts OpenCode's OpenAI provider
    sends directly."""
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(p.get("text", "") for p in content
                         if isinstance(p, dict) and p.get("type") in ("input_text", "text") and isinstance(p.get("text"), str))
    return ""


def payload_messages(payload) -> list[dict]:
    """[{role, content}] with text content of a Responses payload (`input`)
    or a Messages payload (`system`, then `messages`). Readers of --dump
    files use this, so either shape reads the same."""
    if not isinstance(payload, dict):
        return []
    if "messages" in payload and "input" not in payload:
        out = []
        if payload.get("system"):
            out.append({"role": "system", "content": content_text(payload["system"])})
        source = payload.get("messages")
    else:
        out, source = [], payload.get("input")
    for m in source if isinstance(source, list) else []:
        if isinstance(m, dict):
            out.append({"role": m.get("role"), "content": content_text(m.get("content", ""))})
    return out


def offered_tools(payload: dict) -> list[str]:
    """The tool names a Responses or Messages payload offers."""
    out = []
    for t in payload.get("tools") or []:
        if isinstance(t, dict):
            name = t.get("name") or (t.get("function") or {}).get("name")
            if isinstance(name, str):
                out.append(name)
    return out


def tool_results(payload: dict) -> list[str]:
    """The text of every tool result a Responses or Messages payload carries,
    in order."""
    out: list[str] = []
    if "input" in payload:
        for item in payload.get("input") or []:
            if isinstance(item, dict) and item.get("type") == "function_call_output":
                value = item.get("output")
                out.append(value if isinstance(value, str) else content_text(value))
        return out
    for m in payload.get("messages") or []:
        if isinstance(m, dict) and m.get("role") == "tool":
            # Chat completions: one message per tool result.
            out.append(m["content"] if isinstance(m.get("content"), str) else content_text(m.get("content")))
            continue
        if not isinstance(m, dict) or not isinstance(m.get("content"), list):
            continue
        for block in m["content"]:
            if isinstance(block, dict) and block.get("type") == "tool_result":
                value = block.get("content")
                out.append(value if isinstance(value, str) else content_text(value))
    return out


def pictures(value) -> int:
    """How many pictures a payload carries, in the parts of any of the three shapes."""
    if isinstance(value, dict):
        return (value.get("type") in ("input_image", "image", "image_url")) + sum(map(pictures, value.values()))
    return sum(map(pictures, value)) if isinstance(value, list) else 0


def answer(payload: dict) -> tuple[dict | None, str]:
    """(tool call or None, text) a request is answered with."""
    asked = [m["content"] for m in payload_messages(payload) if m["role"] == "user"]
    offered, results = offered_tools(payload), tool_results(payload)
    stage = next((text for text in asked if fake_stage_model.stage_of(text)), "")
    if stage:
        return (fake_stage_model.next_call(stage, offered, results) if offered else None), TEXT
    for text in reversed(asked):
        if (m := FILE_QUESTION.search(text)) and m.group(2) in offered:
            if not results:
                return {"name": m.group(2), "arguments": {"path": m.group(1)}}, ""
            return None, str(sum(map(int, FILE_LINE.findall(results[-1]))))
        if m := SUM_QUESTION.search(text):
            return None, str(int(m.group(1)) + int(m.group(2)))
    return None, TEXT


# Status, Messages error type and OpenAI error type of the failing modes.
FAILURES = {"fail": (500, "api_error", "server_error"), "unauthorized": (401, "authentication_error", "invalid_request_error"),
            "unavailable": (503, "overloaded_error", "server_error")}
TOO_MANY = "too many pictures"


class FakeUpstream:
    def __init__(self, mode: str = "normal", dump: Path | None = None, max_pictures_file: Path | None = None):
        self.mode = mode
        self.dump = dump
        self.max_pictures_file = max_pictures_file
        self.calls = 0
        self.lock = threading.Lock()

    def respond(self, payload: dict, api: str = "responses", headers: dict | None = None) -> tuple[int, dict]:
        """api: "responses", "messages" or "chat". headers: the request headers, for the dump."""
        with self.lock:
            self.calls += 1
            number = self.calls
        if self.dump is not None:
            (self.dump / f"{number:04d}.json").write_text(json.dumps(payload, ensure_ascii=False, indent=1))
            kept = {k.lower(): v for k, v in (headers or {}).items() if k.lower() not in CREDENTIAL_HEADERS}
            (self.dump / f"{number:04d}.headers").write_text(json.dumps(kept, sort_keys=True, indent=1))
        if self.mode in FAILURES:
            status, messages_type, openai_type = FAILURES[self.mode]
            if api == "messages":
                return status, {"type": "error", "error": {"type": messages_type, "message": f"fake: {self.mode}"}}
            return status, {"error": {"message": f"fake: {self.mode}", "type": openai_type, "code": self.mode}}
        if self.max_pictures_file is not None and pictures(payload) > int(self.max_pictures_file.read_text()):
            if api == "messages":
                return 400, {"type": "error", "error": {"type": "invalid_request_error", "message": TOO_MANY}}
            return 400, {"error": {"message": TOO_MANY, "type": "invalid_request_error", "code": None}}
        call, text = answer(payload)
        written = json.dumps(call["arguments"], ensure_ascii=False) if call else text
        usage_in = max(1, sum(len(m["content"].encode()) for m in payload_messages(payload)) // 4)
        return 200, REPLIES[api](payload, number, call, written, usage_in, max(1, len(written) // 4))


def _responses_reply(payload: dict, number: int, call: dict | None, text: str, usage_in: int, usage_out: int) -> dict:
    item = {"type": "function_call", "id": f"fc_{number}", "call_id": f"call_fake_{number}", "name": call["name"],
            "arguments": text, "status": "completed"} if call else \
        {"type": "message", "id": f"msg_{number}", "role": "assistant", "status": "completed",
         "content": [{"type": "output_text", "text": text, "annotations": []}]}
    return {"id": f"resp_fake_{number}", "object": "response", "status": "completed", "model": str(payload.get("model", "")) + "-fake",
            "service_tier": "default", "incomplete_details": None, "output": [item],
            "usage": {"input_tokens": usage_in, "output_tokens": usage_out, "total_tokens": usage_in + usage_out,
                      "input_tokens_details": {"cached_tokens": 0}, "output_tokens_details": {"reasoning_tokens": 0}}}


def _messages_reply(payload: dict, number: int, call: dict | None, text: str, usage_in: int, usage_out: int) -> dict:
    block = {"type": "tool_use", "id": f"toolu_fake_{number}", "name": call["name"], "input": call["arguments"],
             "caller": {"type": "direct"}} if call else {"type": "text", "text": text}
    return {"id": f"msg_fake_{number}", "type": "message", "role": "assistant", "model": str(payload.get("model", "")) + "-fake",
            "content": [{"type": "thinking", "thinking": "", "signature": f"fake-signature-{number}"}, block],
            "stop_reason": "tool_use" if call else "end_turn", "stop_sequence": None, "stop_details": None,
            "usage": {"input_tokens": usage_in, "output_tokens": usage_out, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
                      "output_tokens_details": {"thinking_tokens": max(1, usage_out // 2)}}}


def _chat_reply(payload: dict, number: int, call: dict | None, text: str, usage_in: int, usage_out: int) -> dict:
    message = {"role": "assistant", "content": None if call else text, "reasoning_content": "fake reasoning"}
    if call:
        message["tool_calls"] = [{"id": f"call_fake_{number}", "type": "function", "function": {"name": call["name"], "arguments": text}}]
    return {"id": f"chatcmpl-fake-{number}", "object": "chat.completion", "created": 0, "model": str(payload.get("model", "")),
            "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if call else "stop"}],
            "usage": {"prompt_tokens": usage_in, "completion_tokens": usage_out, "total_tokens": usage_in + usage_out,
                      "completion_tokens_details": {"reasoning_tokens": 1}}}


REPLIES = {"responses": _responses_reply, "messages": _messages_reply, "chat": _chat_reply}


def sse_events(body: dict) -> bytes:
    """The Responses stream of a completed reply (what OpenCode's OpenAI
    provider requests with "stream": true): created, one text delta, done."""
    message = body["output"][0]
    started = dict(body, status="in_progress", output=[], usage=None, created_at=int(time.time()))
    if message["type"] == "function_call":
        events = [
            {"type": "response.created", "response": started},
            {"type": "response.output_item.added", "output_index": 0, "item": dict(message, status="in_progress", arguments="")},
            {"type": "response.function_call_arguments.delta", "item_id": message["id"], "output_index": 0, "delta": message["arguments"]},
            {"type": "response.function_call_arguments.done", "item_id": message["id"], "output_index": 0, "arguments": message["arguments"]},
            {"type": "response.output_item.done", "output_index": 0, "item": message},
            {"type": "response.completed", "response": dict(body, created_at=started["created_at"])},
        ]
        return _sse(events)
    text = message["content"][0]["text"]
    events = [
        {"type": "response.created", "response": started},
        {"type": "response.output_item.added", "output_index": 0,
         "item": dict(message, status="in_progress", content=[])},
        {"type": "response.content_part.added", "item_id": message["id"], "output_index": 0, "content_index": 0,
         "part": {"type": "output_text", "text": "", "annotations": []}},
        {"type": "response.output_text.delta", "item_id": message["id"], "output_index": 0, "content_index": 0,
         "delta": text, "logprobs": []},
        {"type": "response.output_text.done", "item_id": message["id"], "output_index": 0, "content_index": 0,
         "text": text, "logprobs": []},
        {"type": "response.output_item.done", "output_index": 0, "item": message},
        {"type": "response.completed",
         "response": dict(body, created_at=started["created_at"])},
    ]
    return _sse(events)


def _sse(events: list[dict]) -> bytes:
    out = bytearray()
    for number, event in enumerate(events):
        event["sequence_number"] = number
        out += f"event: {event['type']}\ndata: {json.dumps(event)}\n\n".encode()
    return bytes(out)


def message_events(body: dict) -> bytes:
    """The Messages stream of a completed reply (what OpenCode's Anthropic
    provider requests with "stream": true): every content block in order
    (the thinking block with its signature, then the text or tool_use
    block), then the stop reason and the output usage."""
    started_usage = {k: v for k, v in body["usage"].items() if k != "output_tokens_details"}
    started = dict(body, content=[], stop_reason=None, usage=dict(started_usage, output_tokens=0))
    blocks: list[dict] = []
    for index, block in enumerate(body["content"]):
        if block["type"] == "thinking":
            blocks += [
                {"type": "content_block_start", "index": index, "content_block": {"type": "thinking", "thinking": "", "signature": ""}},
                {"type": "content_block_delta", "index": index, "delta": {"type": "thinking_delta", "thinking": block["thinking"]}},
                {"type": "content_block_delta", "index": index, "delta": {"type": "signature_delta", "signature": block["signature"]}},
            ]
        elif block["type"] == "tool_use":
            blocks += [
                {"type": "content_block_start", "index": index, "content_block": dict(block, input={})},
                {"type": "content_block_delta", "index": index,
                 "delta": {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}},
            ]
        else:
            blocks += [
                {"type": "content_block_start", "index": index, "content_block": {"type": "text", "text": ""}},
                {"type": "content_block_delta", "index": index, "delta": {"type": "text_delta", "text": block["text"]}},
            ]
        blocks.append({"type": "content_block_stop", "index": index})
    events = [
        {"type": "message_start", "message": started},
        *blocks,
        {"type": "message_delta", "delta": {"stop_reason": body["stop_reason"], "stop_sequence": None},
         "usage": {"output_tokens": body["usage"]["output_tokens"],
                   "output_tokens_details": body["usage"]["output_tokens_details"]}},
        {"type": "message_stop"},
    ]
    return b"".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n".encode() for e in events)


def chat_events(body: dict, include_usage: bool) -> bytes:
    """The chat completions stream of a completed reply: a role chunk, the
    reasoning, the content or the tool call, the finish chunk, optionally the
    usage chunk and [DONE]."""
    choice = body["choices"][0]
    message = choice["message"]

    def chunk(delta, finish=None, usage=None):
        data = {"id": body["id"], "object": "chat.completion.chunk", "created": body["created"], "model": body["model"],
                "choices": [{"index": 0, "delta": delta, "finish_reason": finish}] if delta is not None else []}
        if usage is not None:
            data["usage"] = usage
        return "data: " + json.dumps(data) + "\n\n"

    out = [chunk({"role": "assistant", "content": ""}), chunk({"reasoning_content": message["reasoning_content"]})]
    if message.get("tool_calls"):
        call = message["tool_calls"][0]
        out.append(chunk({"tool_calls": [{"index": 0, "id": call["id"], "type": "function",
                                          "function": {"name": call["function"]["name"], "arguments": ""}}]}))
        out.append(chunk({"tool_calls": [{"index": 0, "function": {"arguments": call["function"]["arguments"]}}]}))
    else:
        out.append(chunk({"content": message["content"]}))
    out.append(chunk({}, choice["finish_reason"]))
    if include_usage:
        out.append(chunk(None, usage=body["usage"]))
    out.append("data: [DONE]\n\n")
    return "".join(out).encode()


def make_server(fake: FakeUpstream, port: int = 0) -> http.server.ThreadingHTTPServer:
    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            return

        def do_POST(self):
            # OpenCode 2.x asks Anthropic for /v1/messages?beta=true; the query names no other API.
            path, _, query = self.path.partition("?")
            api = {"/v1/responses": "responses", "/v1/messages": "messages",
                   "/v1/chat/completions": "chat", "/chat/completions": "chat"}.get(path)
            if query not in ("", "beta=true"):
                api = None
            if self.client_address[0] != "127.0.0.1" or api is None:
                self.send_error(404)
                return
            length = int(self.headers.get("Content-Length") or 0)
            try:
                payload = json.loads(self.rfile.read(length))
            except ValueError:
                self.send_error(400)
                return
            status, body = fake.respond(payload, api, dict(self.headers.items()))
            stream = status == 200 and payload.get("stream") is True
            if stream:
                options = payload.get("stream_options")
                data = chat_events(body, isinstance(options, dict) and options.get("include_usage") is True) if api == "chat" \
                    else message_events(body) if api == "messages" else sse_events(body)
            else:
                data = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "text/event-stream" if stream else "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

    server = http.server.ThreadingHTTPServer(("127.0.0.1", port), Handler)
    server.daemon_threads = True
    return server


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--ready-file", required=True, type=Path, help="fresh path; receives {\"port\": N}")
    parser.add_argument("--mode", choices=("normal", *FAILURES), default="normal")
    parser.add_argument("--max-pictures-file", type=Path, help="refuse a request with more pictures than the number in this file")
    parser.add_argument("--dump", type=Path, help="write every received payload here")
    parser.add_argument("--tls-cert", type=Path, help="serve HTTPS with this certificate chain (PEM)")
    parser.add_argument("--tls-key", type=Path, help="the private key of --tls-cert (PEM)")
    args = parser.parse_args(argv)
    if (args.tls_cert is None) != (args.tls_key is None):
        print("--tls-cert and --tls-key go together", file=sys.stderr)
        return 2
    if args.ready_file.exists():
        print("ready file exists", file=sys.stderr)
        return 2
    if args.dump is not None:
        args.dump.mkdir(mode=0o700, parents=True, exist_ok=True)
    fake = FakeUpstream(args.mode, args.dump, args.max_pictures_file)
    server = make_server(fake)
    if args.tls_cert is not None:
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(args.tls_cert, args.tls_key)
        server.socket = context.wrap_socket(server.socket, server_side=True)
    stop = threading.Event()

    def _shutdown(signum, frame):
        if not stop.is_set():
            stop.set()
            threading.Thread(target=server.shutdown, daemon=True).start()

    signal.signal(signal.SIGTERM, _shutdown)
    signal.signal(signal.SIGINT, _shutdown)
    temp = args.ready_file.with_name(args.ready_file.name + f".tmp-{os.getpid()}")
    temp.write_text(json.dumps({"port": server.server_address[1], "pid": os.getpid(), "mode": args.mode}) + "\n")
    os.replace(temp, args.ready_file)
    try:
        server.serve_forever(poll_interval=0.2)
    finally:
        server.server_close()
        try:
            args.ready_file.unlink()
        except FileNotFoundError:
            pass
        print(json.dumps({"event": "stopped", "calls": fake.calls, "at": time.time()}), file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())

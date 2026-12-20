#!/usr/bin/env python3
"""QA-only loopback relay: Chat Completions in (OpenCode), one pinned paid API out.

A Claude relay started with --messages-front also serves the Messages front
(POST /v1/messages), and the product then sends every review call there: each
upstream request (one turn of a call's tool round trips) is one ledger entry.
A front request is read strictly (UTF-8, no duplicate keys, no NaN, no lone
surrogate), checked against fixed rules (the platform's three read-only
tools, adaptive thinking, the measured fields and betas, cache breakpoints of
five minutes, a conversation the ledger can attribute), scanned, reserved at
the dearest input rate, forwarded byte for byte with its anthropic-beta,
settled per token kind (input, cache write, cache read, output) and answered
once, when the upstream reply is complete, with the upstream's own bytes.
Without the flag the relay is the chat completions relay it always was.

This is NOT a CODEYE product component and not the product model path (D10).
It exists only for a human-approved, budget-capped OpenCode integration probe.

Guarantees (see docs/EVALUATION.md):
- Listens on 127.0.0.1 only, per-run random bearer token, no CORS, Origin rejected.
- Rebuilds every upstream payload from text-only messages with an output cap
  (--max-output-tokens, never above the hard maximum).
- The model decides the upstream, and each upstream is pinned via http.client
  (no proxy, no redirect, no retry): gpt-* models go to
  https://api.openai.com/v1/responses with OPENAI_API_KEY, claude-* models to
  https://api.anthropic.com/v1/messages with ANTHROPIC_API_KEY (CLAUDE_API_KEY
  when that is unset). The key is read once from the environment and never
  written or logged.
- No silent switch to another model: the Messages payload carries no fallback
  parameter, a refusal is a failure, and a reply naming another model halts.
- Every upstream request is reserved in a JSONL ledger (flock + fsync) before it
  is sent, at the worst-case prices of its model. Failures, missing usage and
  crashes are charged the full reservation. A ledger belongs to one upstream
  (and a Claude ledger to one model) and a relay refuses any other.
- Errors returned to clients use non-retryable HTTP statuses only, so SDK retry
  loops cannot silently multiply paid calls.
- One request is upstream at a time. A queued request whose client has closed
  its connection (OpenCode gave up at its own timeout) is dropped before it is
  reserved or forwarded; a client that only half-closes after sending looks the
  same and is dropped too.
- with --forbidden-phrases FILE (the evaluation corpus answer list), a
  request whose forwarded text contains a listed phrase is never reserved or
  forwarded; a durable `blocked` ledger record (no charge) is written instead.
  Budget/request-limit refusals are also recorded (`refused`, no charge).
- dry runs only: --test-upstream http://127.0.0.1:PORT replaces the pinned
  endpoint with a loopback fake that is spoken to in the model's API shape. It
  never reads a key, accepts no other host, and binds the ledger to the test
  upstream (a real relay refuses that ledger and a test relay refuses a real
  one). Default behaviour is unchanged.

Stdlib only, on purpose: no provider SDK is installed or downloaded for this
QA tool. Linux/macOS (fcntl).
"""
from __future__ import annotations

import argparse
import decimal
import fcntl
import hashlib
import hmac
import http.client
import http.server
import json
import os
import re
import secrets
import select
import signal
import socket
import ssl
import stat
import sys
import threading
import time
import urllib.parse
import uuid

# ---------------------------------------------------------------------------
# Fixed policy. None of these are configurable from the command line upward.
# ---------------------------------------------------------------------------
UPSTREAM_HOST = "api.openai.com"
UPSTREAM_PORT = 443
UPSTREAM_PATH = "/v1/responses"  # OpenCode-facing side stays /v1/chat/completions
OPENAI_MODELS = ("gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-luna")
SERVICE_TIER = "default"
# Reasoning effort of the Responses API models: a client that names one
# (reasoning_effort, the product's per-role setting) keeps its own, checked
# against these; a client that names none gets the relay's --effort.
OPENAI_EFFORTS = ("low", "medium", "high")
REASONING_EFFORT = "low"
# Anthropic Messages API. The newer API version changes sampling parameters
# and citation/document blocks, none of which the relay sends.
ANTHROPIC_HOST = "api.anthropic.com"
ANTHROPIC_PORT = 443
ANTHROPIC_PATH = "/v1/messages"
ANTHROPIC_VERSION = "2023-06-01"
ANTHROPIC_MODELS = ("claude-opus-5-5", "claude-sonnet-5-5")
# output_config.effort. The API default differs per model (Opus 5.5 medium,
# Sonnet 5.5 high), so the relay always sends one; a client that names none
# gets the relay's --effort. DEFAULT_EFFORT is what --effort defaults to and
# what a ledger without an effort field was run at.
ANTHROPIC_EFFORTS = ("low", "medium", "high", "xhigh", "max")
DEFAULT_EFFORT = REASONING_EFFORT
ALLOWED_MODELS = OPENAI_MODELS + ANTHROPIC_MODELS
OPENAI, ANTHROPIC = "openai", "anthropic"


def efforts_of(model: str) -> tuple[str, ...]:
    """The reasoning efforts the model's upstream accepts."""
    return ANTHROPIC_EFFORTS if model in ANTHROPIC_MODELS else OPENAI_EFFORTS

# Guard against a mistyped --budget-usd, not the budget itself: the cap in force is
# the operator's, recorded in the ledger header. One ledger is shared by every
# process (and every arm of one comparison) that spends against it.
HARD_CAP_MICROUSD = 200_000_000  # $200 per ledger
# Integer microUSD per token. $X per 1M tokens == X microUSD per token.
# Input is priced at the worst case of standard input ($2), 30m cache write
# ($2.50) and 12h cache write ($5). Output ($10) includes reasoning tokens.
PRICE_INPUT_WORST = 5
PRICE_OUTPUT = 10
# Worst-case (input, output) microUSD per token of each model. Claude input is
# the base input price: the relay sends no cache_control, so the API writes no
# cache (5-minute and 1-hour cache writes cost more) and a cache read costs
# less. Output includes thinking tokens.
WORST_RATES = {**{model: (PRICE_INPUT_WORST, PRICE_OUTPUT) for model in OPENAI_MODELS},
               "claude-opus-5-5": (4, 20), "claude-sonnet-5-5": (2, 10)}
# Tenths of a microUSD per token, uncached Standard prices. Informational
# only; admission and settlement keep the worst-case rates above.
STANDARD_RATES = {"gpt-6.2-sol": (20, 100), "gpt-6.1-sol": (20, 100),
                  "gpt-6.1-terra": (10, 50), "gpt-6-luna": (1, 5),
                  "claude-opus-5-5": (40, 200), "claude-sonnet-5-5": (20, 100)}
RESERVATION_MULTIPLIER = 2
RESERVATION_FIXED_MICROUSD = 1000
PER_MESSAGE_TOKENS = 16
FIXED_PROMPT_TOKENS = 256

# The Messages front: an exploring review call's tool round trips (Claude
# models only, docs/EVALUATION.md "Messages front"). Its requests are priced
# per token kind in nanoUSD per token (USD per 1M tokens x 1000) from the
# Anthropic pricing page (platform.claude.com/docs/en/about-claude/pricing,
# read 2026-12-02): base input, 5-minute and 1-hour cache writes, cache reads
# and output (thinking included). Each figure is the model's own listed price,
# not a multiple of its input price. Base input and output equal WORST_RATES.
# A new Claude ledger records this table in its header and every open checks
# it; a ledger without it (created before the table) cannot serve the front.
# Both models bill their whole context window at these rates (the page has
# no long-context tier for them), so no request size changes a rate.
TOKEN_RATES_NANOUSD = {
    "claude-opus-5-5": {"input": 4000, "cache_write_5m": 5000, "cache_write_1h": 8000, "cache_read": 200,
                        "output": 20000},
    "claude-sonnet-5-5": {"input": 2000, "cache_write_5m": 2500, "cache_write_1h": 4000, "cache_read": 100,
                          "output": 10000},
}
# The tools a review call may declare: the platform's read-only tools
# (internal/worker/explore, executor.ToolServer prefix).
EXPLORE_TOOLS = ("codeye_list_files", "codeye_read_source", "codeye_search_source")
# One exploring call makes at most record.MaxToolCalls (96) recorded tool
# calls including its grace and the call that ends it (explore.Budget
# Validate: tool_calls + grace + 1 <= 96); each upstream request after the
# first carries at least one tool result, so a conversation needs at most 96
# requests and 2 x 96 - 1 messages. A request the cancel of a call races
# past that is refused, which spends nothing.
MAX_CONVERSATION_TURNS = 96
MAX_FRONT_MESSAGES = 2 * MAX_CONVERSATION_TURNS - 1
MAX_CACHE_BREAKPOINTS = 4
# The system prompt the API adds when a request declares tools (tool_choice
# auto), per the same pricing page: 286 tokens on both models.
TOOL_SYSTEM_PROMPT_TOKENS = 286
# Top-level fields an exploring call sends (measured from OpenCode 1.19.6's
# Anthropic provider); any other field is refused before spending.
FRONT_FIELDS = frozenset({"model", "max_tokens", "messages", "system", "tools", "tool_choice", "thinking", "stream",
                          "output_config"})
# anthropic-beta values the front forwards: OpenCode sends the first with
# thinking.block_binding (a 400 without it) and the second with tools. Any
# other beta (one may change billing or behaviour) is refused.
BLOCK_BINDING_BETA = "thinking-binding-controls-2026-08-01"
# OpenCode 2.x also sends interleaved-thinking on every request (measured with
# 2.4.5). With adaptive thinking, the only thinking the front accepts, the API
# interleaves thinking between tool calls on its own and the header changes
# nothing: max_tokens still bounds the whole reply (thinking included in
# output_tokens), the stream carries the same thinking blocks the front
# already reads, and stop_reason max_tokens is the same stop. The header is
# accepted only beside adaptive thinking; with manual budget_tokens it would
# let thinking span the turn, and the front refuses that thinking anyway.
INTERLEAVED_THINKING_BETA = "interleaved-thinking-2025-05-14"
ALLOWED_BETAS = (BLOCK_BINDING_BETA, "structured-outputs-2025-11-13", INTERLEAVED_THINKING_BETA)
# OpenCode names its session on every request; one product call is one
# session, so it identifies the conversation.
CONVERSATION_HEADER = "X-Opencode-Session-Id"
CONVERSATION_ID = re.compile(r"[A-Za-z0-9_-]{8,128}")  # used with fullmatch only
# Usage keys the per-kind rates price. Any other key that counts something
# (a non-zero number), a service tier other than standard, a fast speed or a
# regional inference multiplier is a charge the ledger cannot price: the turn
# is charged at least its reservation and the relay halts. The labels and
# their values are the ones the fast mode, data residency and service tier
# pages name (platform.claude.com/docs, read 2026-12-02): usage.speed
# "fast"/"standard", usage.inference_geo "global"/"us" ("us" is 1.1x).
# The only caller a replayed tool_use block may carry (platform.claude.com/docs/en/
# agents-and-tools/tool-use/programmatic-tool-calling, read 2026-12-03).
DIRECT_CALLER = {"type": "direct"}
PRICED_USAGE = ("input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens")
PRICED_CACHE_CREATION = ("ephemeral_5m_input_tokens", "ephemeral_1h_input_tokens")
# usage.output_tokens_details is a read-only breakdown of the already billed
# output_tokens (platform.claude.com/docs/en/build-with-claude/
# thinking-steering-and-cost, "Pricing", read 2026-12-03): thinking_tokens is
# at most output_tokens and never adds to the charge. It is recorded as the
# turn's "thinking" tokens; any other counting key in it stays unpriced.
OUTPUT_DETAILS_KEY = "output_tokens_details"
THINKING_KEY = "thinking_tokens"
STANDARD_USAGE_LABELS = {"service_tier": (None, "standard"), "speed": (None, "standard"),
                         "inference_geo": (None, "global")}
FRONT_PATH = "/v1/messages"
FRONT_ACCEPT = ("*/*", "application/json", "text/event-stream")
# Stop reasons that deliver a turn on the front: a tool call is a turn.
FRONT_FINISH = ("end_turn", "max_tokens", "tool_use")
# Token kinds a front turn is settled and reported by (cache_write sums both
# time to live writes).
FRONT_TOKEN_KINDS = ("input", "cache_write", "cache_read", "output")
# Token kinds the report also sums: thinking is a part of output, never priced.
FRONT_REPORTED_TOKEN_KINDS = FRONT_TOKEN_KINDS + ("thinking",)

# Output tokens per request: the worker's default review output budget and
# its largest (internal/worker/opencode: DefaultOutputTokens, MaxOutputTokens).
# Output includes reasoning tokens, so a higher --effort needs a higher cap.
DEFAULT_MAX_OUTPUT_TOKENS = 16384
HARD_MAX_OUTPUT_TOKENS = 65536
MAX_MESSAGES = 64
# Message text per request: the worker's request budget (default 256 KiB, at
# most 1 MiB) plus room for OpenCode's own messages.
OPENCODE_MESSAGE_BYTES = 16384
DEFAULT_MAX_INPUT_BYTES = (256 << 10) + OPENCODE_MESSAGE_BYTES
HARD_MAX_INPUT_BYTES = (1 << 20) + OPENCODE_MESSAGE_BYTES
DEFAULT_MAX_REQUESTS = 200
HARD_MAX_REQUESTS = 1000
# On the Messages front every turn is a request: an exploring variant needs
# planned calls x turns, so a front ledger may allow more.
HARD_MAX_REQUESTS_FRONT = 5000
FAILURE_HALT_THRESHOLD = 3

# A request body carries its messages JSON-escaped; a response carries up to
# HARD_MAX_OUTPUT_TOKENS of text.
MAX_BODY_BYTES = 4 << 20
MAX_HEADER_BYTES = 16384
MAX_RESPONSE_BYTES = 4 << 20
# A front reply is a stream of small events: FRONT_BYTES_PER_TOKEN bounds one
# output token with its event framing, so the largest max_tokens fits.
FRONT_BYTES_PER_TOKEN = 512
CLIENT_IO_TIMEOUT_S = 30.0
# The worker's default model call timeout (opencode.DefaultTimeout) and its
# longest (opencode.MaxTimeout). --upstream-deadline picks the total time one
# upstream call may take, up to the maximum.
UPSTREAM_DEADLINE_S = 600.0
MAX_UPSTREAM_DEADLINE_S = 1800.0
# A queued request waits for the call ahead of it, then this much longer.
QUEUE_WAIT_MARGIN_S = 60.0
# How often a queued request checks that its client is still connected.
QUEUE_POLL_S = 1.0

LEDGER_VERSION = 1
PRICING = {
    "input_worst_microusd_per_token": PRICE_INPUT_WORST,
    "output_microusd_per_token": PRICE_OUTPUT,
    "reservation_multiplier": RESERVATION_MULTIPLIER,
    "reservation_fixed_microusd": RESERVATION_FIXED_MICROUSD,
    "per_message_tokens": PER_MESSAGE_TOKENS,
    "fixed_prompt_tokens": FIXED_PROMPT_TOKENS,
}


def upstream_of(model: str) -> str:
    """The pinned upstream a model is served by."""
    return ANTHROPIC if model in ANTHROPIC_MODELS else OPENAI


def pricing_for(model: str | None) -> dict:
    """The ledger header pricing of a model. Every OpenAI model shares the
    original constants (so existing ledgers stay valid); a Claude model has
    its own rates."""
    if model is None or upstream_of(model) == OPENAI:
        return PRICING
    rate_in, rate_out = WORST_RATES[model]
    return {**PRICING, "input_worst_microusd_per_token": rate_in, "output_microusd_per_token": rate_out}


for _model, _rates in TOKEN_RATES_NANOUSD.items():
    assert (_rates["input"], _rates["output"]) == tuple(1000 * r for r in WORST_RATES[_model]), _model


def token_rates_digest(model: str) -> str:
    """sha256 of a Claude model's per-kind rate table, as the ready file
    names it for the evaluation runner's arm check."""
    data = json.dumps(TOKEN_RATES_NANOUSD[model], sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(data.encode()).hexdigest()


def front_response_cap(output_cap: int) -> int:
    """The largest front reply the relay reads for a turn of output_cap tokens."""
    return max(MAX_RESPONSE_BYTES, output_cap * FRONT_BYTES_PER_TOKEN + (1 << 20))


class _Invalid(ValueError):
    pass


def _no_duplicates(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise _Invalid("duplicate key")
        out[key] = value
    return out


def _constant(name):
    raise _Invalid("non-finite number")


def _check_text(node) -> None:
    """Raise on a string (key or value) that is not valid Unicode text: a
    lone surrogate from a \\uD800 escape."""
    stack = [node]
    while stack:
        item = stack.pop()
        if isinstance(item, str):
            item.encode("utf-8")
        elif isinstance(item, dict):
            for key, value in item.items():
                key.encode("utf-8")
                stack.append(value)
        elif isinstance(item, list):
            stack.extend(item)


def strict_json(raw: bytes):
    """A front body as exactly one reading: UTF-8 without a byte order mark
    (never UTF-16 or UTF-32), no duplicate key at any depth, no NaN or
    Infinity, no lone surrogate. ValueError otherwise."""
    if raw.startswith(b"\xef\xbb\xbf"):
        raise _Invalid("byte order mark")
    try:
        text = raw.decode("utf-8")
        value = json.loads(text, object_pairs_hook=_no_duplicates, parse_constant=_constant)
        _check_text(value)
    except (UnicodeError, RecursionError) as exc:
        raise _Invalid(type(exc).__name__) from None
    return value


ALLOWED_ROLES = ("system", "developer", "user", "assistant")
INCOMPLETE_FINISH = {"max_output_tokens": "length", "content_filter": "content_filter"}
# Statuses that delivered usable text to the client; anything else is a failure.
NON_FAILURE_STATUSES = ("ok", "usage_missing", "tier_unverified")
HALT_STATUSES = ("usage_out_of_bounds", "tier_mismatch", "model_mismatch")
# Messages API stop reasons that deliver the reply; any other is a failure.
MESSAGES_FINISH = {"end_turn": "stop", "max_tokens": "length"}
# Client-visible statuses. AI SDK style clients retry 408/409/429/5xx; never use them.
RETRYABLE_STATUSES = frozenset({408, 409, 429}) | frozenset(range(500, 600))
SAFE_TOKEN = re.compile(r"^[A-Za-z0-9_.-]{1,64}$")

# Answer blocking. The file is produced by fixtures/quality-holdout/corpus.py forbidden.
FORBIDDEN_SCHEMA = "codeye-forbidden-phrases"
FORBIDDEN_VERSION = 1
FORBIDDEN_NORMALIZATION = "codeye-words-v1"
FORBIDDEN_MAX_BYTES = 16 << 20
BLOCKED_STATUS = "blocked_answer_leak"
FORBIDDEN_CAPTURE = "envelope_capture"
MAX_RECORDED_MATCHES = 16
# CODEYE prompts carry "Role: <role>" on its own line (opencode.Prompt); OpenCode puts the
# attached identity file before it. Review input is JSON, so input text cannot start a line here.
ROLE_HINT = re.compile(r"^Role: ([a-z]{1,32})$", re.M)
# Test-only upstream: an explicit loopback URL, nothing else.
TEST_UPSTREAM = re.compile(r"\Ahttp://127\.0\.0\.1:([0-9]{1,5})/?\Z")
TEST_UPSTREAM_KIND = "test-loopback"
TEST_UPSTREAM_KEY = "test-upstream-no-key"
# Environment variables that may hold a real key; a test relay removes them all.
KEY_VARIABLES = ("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "CLAUDE_API_KEY")


class LedgerError(Exception):
    """The ledger is unusable; the gateway must not send upstream requests."""


class BudgetRefused(Exception):
    def __init__(self, code: str):
        super().__init__(code)
        self.code = code


class RequestRejected(Exception):
    def __init__(self, status: int, code: str, detail: dict | None = None):
        super().__init__(code)
        self.status = status
        self.code = code
        # What was unknown, as safe short identifiers and positions only (never values or
        # message text): recorded on the ledger's rejected row and in the relay log.
        self.detail = detail


class ConversationRefused(Exception):
    """A Messages front request that does not continue a conversation the
    ledger knows (its turn and its earlier messages)."""

    def __init__(self, code: str):
        super().__init__(code)
        self.code = code


class ClientGone(Exception):
    """The client closed its connection before its request was forwarded."""


def client_connected(sock) -> bool:
    """Whether a client that has sent its whole request still holds the
    connection: an HTTP client sends nothing more until the reply, so a
    readable socket that peeks no bytes was closed by the client."""
    try:
        readable, _, _ = select.select([sock], [], [], 0)
        return not readable or sock.recv(1, socket.MSG_PEEK) != b""
    except (OSError, ValueError):
        return False


class UpstreamFailure(Exception):
    def __init__(self, kind: str):
        super().__init__(kind)
        self.kind = kind


def _now() -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def _is_count(value) -> bool:
    return isinstance(value, int) and not isinstance(value, bool) and value >= 0


def _fsync_dir(path: str) -> None:
    fd = os.open(os.path.dirname(os.path.abspath(path)) or ".", os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def parse_budget(text: str) -> int:
    """Parse --budget-usd into integer microUSD, bounded by the hard cap."""
    try:
        value = decimal.Decimal(text)
    except decimal.InvalidOperation:
        raise ValueError("budget must be a decimal USD amount")
    if not value.is_finite() or value <= 0:
        raise ValueError("budget must be positive")
    micro = value * 1_000_000
    if micro != micro.to_integral_value():
        raise ValueError("budget supports at most 6 decimal places")
    micro = int(micro)
    if micro > HARD_CAP_MICROUSD:
        raise ValueError(f"budget exceeds the hard cap of {HARD_CAP_MICROUSD // 1_000_000} USD")
    return micro


def reservation_for(input_bytes: int, message_count: int, output_cap: int,
                    rates: tuple[int, int] = (PRICE_INPUT_WORST, PRICE_OUTPUT)) -> tuple[int, int]:
    """Return (input token upper bound, reserved microUSD) at the model's
    worst-case (input, output) rates.

    BPE tokens cover at least one UTF-8 byte each, so text bytes bound text tokens.
    Chat framing and any provider-injected preamble are covered by fixed allowances,
    and the whole worst-case price is doubled.
    """
    input_bound = input_bytes + PER_MESSAGE_TOKENS * message_count + FIXED_PROMPT_TOKENS
    worst = input_bound * rates[0] + output_cap * rates[1]
    return input_bound, RESERVATION_MULTIPLIER * worst + RESERVATION_FIXED_MICROUSD


# ---------------------------------------------------------------------------
# Ledger
# ---------------------------------------------------------------------------
class Ledger:
    """Append-only JSONL ledger shared by every relay process of one run.

    Each mutation runs under an exclusive flock (cross-process) and a thread lock
    (flock is per open file description), re-reads the whole file and appends one
    fsynced line. A reserve record is durable before the upstream request starts.
    """

    def __init__(self, path: str, *, cap_microusd: int | None = None,
                 max_requests: int | None = None, create: bool = True,
                 upstream_kind: str | None = None, model: str | None = None,
                 effort: str | None = None, messages_front: bool | None = None,
                 served: dict | None = None):
        """served: a self-served relay's provider and model name ({"provider",
        "model"}); a new ledger records it with `unmetered` (every request is
        priced 0) and refuses another served model later. None: a ledger of a
        metered upstream, which refuses a self-served one (and the other way
        round).
        upstream_kind: None (report/clear-halt: any ledger), OPENAI or
        ANTHROPIC (a pinned endpoint; refuses a ledger of any other upstream)
        or TEST_UPSTREAM_KIND (refuses a real ledger; a new test ledger is
        marked in its header). model: the model a relay serves. A Claude
        ledger records its model and that model's prices in the header and
        refuses any other model; an OpenAI ledger keeps the original header
        and is shared by every OpenAI model (they share the worst-case
        rates). effort: the relay's default reasoning effort (requests that
        name none); the header of a new ledger records it and a relay refuses
        a ledger of another default (a header without the field is
        DEFAULT_EFFORT). Requests that name their own effort share the ledger
        and its cap; each reserve records the effort sent. None: any effort.
        messages_front: whether the relay serves the Messages front. A new
        Claude ledger records its per-kind token rates and, with the front,
        `messages_front` (its request limit may then reach
        HARD_MAX_REQUESTS_FRONT); a ledger is never shared between a front
        and a chat relay, and one without token rates cannot serve the
        front. None: either (report/clear-halt)."""
        self.path = path
        self._thread_lock = threading.Lock()
        flags = os.O_RDWR | os.O_APPEND | os.O_CLOEXEC | os.O_NOFOLLOW
        if create:
            flags |= os.O_CREAT
        try:
            self._fd = os.open(path, flags, 0o600)
        except OSError as exc:
            raise LedgerError(f"cannot open ledger: {exc.strerror}") from None
        try:
            info = os.fstat(self._fd)
            if not stat.S_ISREG(info.st_mode):
                raise LedgerError("ledger is not a regular file")
            if info.st_uid != os.getuid():
                raise LedgerError("ledger is owned by another user")
            if info.st_mode & 0o077:
                raise LedgerError("ledger must not be accessible by group/other (chmod 600)")
            with self._locked() as records:
                if not records:
                    if not create or cap_microusd is None:
                        raise LedgerError("ledger is empty")
                    header = {"type": "header", "v": LEDGER_VERSION, "created_at": _now(),
                              "cap_microusd": cap_microusd,
                              "max_requests": max_requests or DEFAULT_MAX_REQUESTS,
                              "pricing": pricing_for(model)}
                    if upstream_kind not in (None, OPENAI):
                        header["upstream"] = upstream_kind  # OpenAI ledgers keep the original header
                    if model is not None and upstream_of(model) == ANTHROPIC:
                        header["model"] = model
                        header["token_rates_nanousd"] = TOKEN_RATES_NANOUSD[model]
                    if messages_front:
                        header["messages_front"] = True
                    if served is not None:
                        header["served"] = {"provider": served["provider"], "model": served["model"]}
                        header["unmetered"] = True
                    if effort is not None:
                        header["effort"] = effort
                    self._append(header)
                    _fsync_dir(path)
                else:
                    kind = records[0].get("upstream", OPENAI)
                    if upstream_kind is not None and kind != upstream_kind:
                        raise LedgerError("ledger belongs to the " + str(kind)[:32]
                                          + " upstream; use a separate ledger for each upstream")
                    if upstream_kind is not None and (
                            (records[0].get("served") is not None) != (served is not None)
                            or served is not None and records[0]["served"] != {"provider": served["provider"],
                                                                                "model": served["model"]}):
                        raise LedgerError("ledger belongs to another self-served model or to a metered upstream; "
                                          "use a separate ledger for each")
                    if model is not None and records[0].get("model") != (model if upstream_of(model) == ANTHROPIC
                                                                         else None):
                        owner = records[0].get("model") or "OpenAI"
                        raise LedgerError("ledger belongs to the " + str(owner)[:32]
                                          + " model; use a separate ledger for each Claude model")
                    if effort is not None and records[0].get("effort", DEFAULT_EFFORT) != effort:
                        raise LedgerError("ledger was started at reasoning effort "
                                          + str(records[0].get("effort", DEFAULT_EFFORT))[:16]
                                          + "; use a separate ledger for each effort")
                    if messages_front and "token_rates_nanousd" not in records[0]:
                        raise LedgerError("ledger has no per-kind token rates (it predates the Messages front); "
                                          "start a new ledger for the Messages front")
                    if messages_front is not None and bool(records[0].get("messages_front")) != bool(messages_front):
                        raise LedgerError("ledger was started " + ("with" if records[0].get("messages_front") else "without")
                                          + " the Messages front; use a separate ledger for each relay front")
                    state = self._state(records)
                    if cap_microusd is not None and cap_microusd < state["cap_microusd"]:
                        self._append({"type": "cap", "at": _now(), "cap_microusd": cap_microusd})
                    if max_requests is not None and max_requests < state["max_requests"]:
                        self._append({"type": "cap", "at": _now(), "max_requests": max_requests})
        except BaseException:
            os.close(self._fd)
            raise

    def close(self) -> None:
        os.close(self._fd)

    # -- low level ---------------------------------------------------------
    class _Lock:
        def __init__(self, ledger: "Ledger"):
            self.ledger = ledger

        def __enter__(self):
            self.ledger._thread_lock.acquire()
            try:
                fcntl.flock(self.ledger._fd, fcntl.LOCK_EX)
                return self.ledger._read()
            except BaseException:
                fcntl.flock(self.ledger._fd, fcntl.LOCK_UN)
                self.ledger._thread_lock.release()
                raise

        def __exit__(self, *exc):
            try:
                fcntl.flock(self.ledger._fd, fcntl.LOCK_UN)
            finally:
                self.ledger._thread_lock.release()

    def _locked(self) -> "Ledger._Lock":
        return Ledger._Lock(self)

    def _read(self) -> list[dict]:
        size = os.fstat(self._fd).st_size
        data = os.pread(self._fd, size, 0) if size else b""
        if len(data) != size:
            raise LedgerError("short ledger read")
        if data and not data.endswith(b"\n"):
            # A torn final line means its write never completed. Reserve records
            # are fsynced before any upstream call, so no request depends on it.
            keep = data.rfind(b"\n") + 1
            os.ftruncate(self._fd, keep)
            os.fsync(self._fd)
            if keep:
                self._append({"type": "repair", "at": _now(), "truncated_bytes": size - keep})
            return self._read()
        records = []
        for number, line in enumerate(data.splitlines(), 1):
            try:
                record = json.loads(line)
            except ValueError:
                raise LedgerError(f"corrupt ledger line {number}; refusing to continue") from None
            if not isinstance(record, dict) or not isinstance(record.get("type"), str):
                raise LedgerError(f"invalid ledger record at line {number}")
            records.append(record)
        if records:
            head = records[0]
            if head.get("type") != "header" or head.get("v") != LEDGER_VERSION:
                raise LedgerError("ledger header missing or unsupported version")
            model = head.get("model")
            if model is not None and model not in ANTHROPIC_MODELS or head.get("pricing") != pricing_for(model) \
                    or "token_rates_nanousd" in head and head["token_rates_nanousd"] != TOKEN_RATES_NANOUSD.get(model):
                raise LedgerError("ledger pricing differs from this relay version")
        return records

    def _append(self, record: dict) -> None:
        line = (json.dumps(record, sort_keys=True, separators=(",", ":")) + "\n").encode()
        written = os.write(self._fd, line)
        if written != len(line):
            raise LedgerError("short ledger write")
        os.fsync(self._fd)

    # -- state -------------------------------------------------------------
    @staticmethod
    def _state(records: list[dict]) -> dict:
        head = records[0]
        cap = min(head["cap_microusd"], HARD_CAP_MICROUSD)
        max_requests = min(head["max_requests"], HARD_MAX_REQUESTS_FRONT if head.get("messages_front") or head.get("served")
                           else HARD_MAX_REQUESTS)
        reserves: dict[str, dict] = {}
        settles: dict[str, dict] = {}
        halted, halt_reasons, failures = False, [], 0
        for record in records[1:]:
            kind = record["type"]
            if kind == "cap":
                if _is_count(record.get("cap_microusd")):
                    cap = min(cap, record["cap_microusd"])
                if _is_count(record.get("max_requests")):
                    max_requests = min(max_requests, record["max_requests"])
            elif kind == "reserve":
                if not _is_count(record.get("reserved_microusd")) or record.get("id") in reserves:
                    raise LedgerError("invalid reserve record")
                reserves[record["id"]] = record
            elif kind == "settle":
                rid = record.get("id")
                if rid not in reserves or rid in settles or not _is_count(record.get("charged_microusd")):
                    raise LedgerError("invalid settle record")
                settles[rid] = record
                failures = 0 if record.get("status") in NON_FAILURE_STATUSES else failures + 1
            elif kind == "halt":
                halted = True
                halt_reasons.append(record.get("reason"))
            elif kind == "clear_halt":
                halted, failures = False, 0
        charged = sum(s["charged_microusd"] for s in settles.values())
        pending = [r for rid, r in reserves.items() if rid not in settles]
        pending_microusd = sum(r["reserved_microusd"] for r in pending)
        return {
            "cap_microusd": cap,
            "max_requests": max_requests,
            "reserves": reserves,
            "settles": settles,
            "pending": pending,
            "committed_microusd": charged + pending_microusd,
            "settled_charged_microusd": charged,
            "pending_reserved_microusd": pending_microusd,
            "halted": halted or failures >= FAILURE_HALT_THRESHOLD,
            "halt_reasons": halt_reasons,
            "consecutive_failures": failures,
        }

    # -- transactions ------------------------------------------------------
    def reserve(self, *, model: str, reserved_microusd: int, input_bytes: int,
                input_token_bound: int, message_count: int, output_cap: int,
                dropped_keys: list[str], role_hint: str | None = None,
                echo_matches: list[str] | None = None, effort: str | None = None,
                effort_source: str | None = None, output_cap_requested: int | None = None,
                front: dict | None = None) -> str:
        """front: the Messages front's fields of a turn (api, conversation,
        turn, messages_sha256, prefix_sha256, ...), recorded on the reserve;
        a turn that does not continue a conversation this ledger knows is
        refused here, under the lock, before anything is reserved."""
        with self._locked() as records:
            state = self._state(records)
            turn = {"api": front.get("api", "messages"), "conversation": front["conversation"], "turn": front["turn"]} \
                if front else {"api": "chat_completions"}
            if front is not None:
                code = self._conversation_refusal(state, front) if front.get("api", "messages") == "messages" \
                    else "conversation_turn_limit" if front["turn"] > MAX_CONVERSATION_TURNS else None
                if code is not None:
                    self._append({"type": "rejected", "at": _now(), "pid": os.getpid(), "code": code,
                                  "effort": effort, **turn})
                    raise ConversationRefused(code)
            refused = None
            if state["halted"]:
                refused = "relay_halted"
            elif len(state["reserves"]) >= state["max_requests"]:
                refused = "request_limit_reached"
            elif state["committed_microusd"] + reserved_microusd > state["cap_microusd"]:
                refused = "budget_exhausted"
            if refused is not None:
                # Durable signal for batch runners; never charged, never forwarded.
                self._append({"type": "refused", "at": _now(), "pid": os.getpid(), "code": refused,
                              "reserved_microusd": reserved_microusd, **turn})
                raise BudgetRefused(refused)
            rid = uuid.uuid4().hex
            self._append({"type": "reserve", "id": rid, "at": _now(), "pid": os.getpid(), "api": "chat_completions",
                          "model": model, "reserved_microusd": reserved_microusd,
                          "input_bytes": input_bytes, "input_token_bound": input_token_bound,
                          "message_count": message_count, "output_cap": output_cap,
                          "dropped_keys": dropped_keys, "role_hint": role_hint,
                          # The effort sent and whether the client named it; a
                          # front request without one runs at the provider's
                          # default (effort None, source "absent").
                          **({"effort": effort, "effort_source": effort_source}
                             if effort is not None or effort_source is not None else {}),
                          # A client that asked for more output than --max-output-tokens.
                          **({"output_cap_requested": output_cap_requested}
                             if output_cap_requested is not None else {}),
                          **({"echo_matches": echo_matches[:MAX_RECORDED_MATCHES], "echo_match_count": len(echo_matches)}
                             if echo_matches else {}),
                          **(front or {})})
            return rid

    @staticmethod
    def _conversation_refusal(state: dict, front: dict) -> str | None:
        """Why a Messages front turn cannot be attributed, None when it can.
        Turn 1 opens a conversation id the ledger has not seen. Turn k > 1
        continues one: turn k - 1 of the same id was reserved with exactly
        the messages this turn repeats before its own last two (the model's
        tool call and its results), settled with a tool call, and no later
        turn exists; its replayed_output_tokens, when given, equals the
        output the ledger settled for the earlier turns."""
        mine = [r for r in state["reserves"].values() if r.get("conversation") == front["conversation"]]
        turn = front["turn"]
        if turn > MAX_CONVERSATION_TURNS:
            return "conversation_turn_limit"
        if turn == 1:
            return "conversation_id_reused" if mine else None
        if any(_is_count(r.get("turn")) and r["turn"] >= turn for r in mine):
            return "conversation_turn_repeated"
        previous = next((r for r in mine if r.get("turn") == turn - 1), None)
        if previous is None or previous.get("messages_sha256") != front["prefix_sha256"]:
            return "conversation_unattributed"
        settle = state["settles"].get(previous["id"])
        if settle is None or (settle.get("detail") or {}).get("stop_reason") != "tool_use" \
                or settle.get("status") not in NON_FAILURE_STATUSES:
            return "conversation_unattributed"
        replayed = front.get("replayed_output_tokens")
        if replayed is not None and replayed != Ledger._replayed(state, front["conversation"]):
            return "conversation_unattributed"
        return None

    @staticmethod
    def _replayed(state: dict, conversation: str) -> int:
        """Output tokens settled for a conversation's turns so far: the
        thinking and tool calls a later turn sends back count as its input,
        whatever their size in the request body. A turn settled without
        usage counts its whole output cap."""
        total = 0
        for rid, reserve in state["reserves"].items():
            if reserve.get("conversation") != conversation:
                continue
            tokens = ((state["settles"].get(rid) or {}).get("detail") or {}).get("tokens") or {}
            total += tokens["output"] if _is_count(tokens.get("output")) else reserve.get("output_cap") or 0
        return total

    def replayed_output(self, conversation: str) -> int:
        with self._locked() as records:
            return self._replayed(self._state(records), conversation)

    def settle(self, rid: str, *, status: str, charged_microusd: int, usage: dict | None,
               detail: dict | None = None, halt_reason: str | None = None) -> None:
        with self._locked() as records:
            state_before = self._state(records)
            self._append({"type": "settle", "id": rid, "at": _now(), "status": status,
                          "charged_microusd": charged_microusd, "usage": usage,
                          "detail": detail or {}})
            state = self._state(self._read())
            if halt_reason is None and state["halted"] and not state_before["halted"]:
                halt_reason = "consecutive_failures"
            if halt_reason is not None:
                self._append({"type": "halt", "at": _now(), "reason": halt_reason, "after": rid})

    def clear_halt(self, reason: str) -> None:
        with self._locked():
            self._append({"type": "clear_halt", "at": _now(), "reason": reason[:200]})

    def note_forbidden(self, phrases: "ForbiddenPhrases", allow_model_echo: bool = False) -> None:
        """Record which answer list this relay process enforces, and whether ids the model
        itself returned earlier in this process are exempt (--allow-model-echo)."""
        with self._locked():
            self._append({"type": "forbidden", "at": _now(), "pid": os.getpid(), "sha256": phrases.sha256,
                          "entries": len(phrases.entries), "corpus_digest": phrases.corpus_digest,
                          "allow_model_echo": bool(allow_model_echo)})

    def block(self, *, matches: list[str], match_count: int, input_bytes: int, message_count: int,
              role_hint: str | None, echo_matches: list[str] | None = None, extra: dict | None = None) -> None:
        """A request that would have carried answer text: recorded, never reserved or charged.
        extra: the front's api, conversation and turn."""
        with self._locked():
            self._append({"type": "blocked", "at": _now(), "pid": os.getpid(), "status": BLOCKED_STATUS,
                          "matches": matches[:MAX_RECORDED_MATCHES], "match_count": match_count,
                          "input_bytes": input_bytes, "message_count": message_count, "role_hint": role_hint,
                          **({"echo_matches": echo_matches[:MAX_RECORDED_MATCHES]} if echo_matches else {}),
                          **(extra or {"api": "chat_completions"})})

    def reject(self, *, code: str, effort, extra: dict | None = None) -> None:
        """A request refused before any reservation (an effort the model does not take, a
        Messages front request outside its rules): recorded (never reserved or charged) so the
        evaluation runner can tell a review that never ran from one that found nothing. extra:
        the front's conversation, turn and role hint."""
        with self._locked():
            self._append({"type": "rejected", "at": _now(), "pid": os.getpid(), "code": code,
                          "effort": effort if isinstance(effort, str) else None,
                          **(extra or {"api": "chat_completions"})})

    @staticmethod
    def _front_report(state: dict) -> dict:
        """The Messages front's turns: conversations, turns, tokens by kind
        and their cost at the per-kind rates (settled turns; a turn charged
        its reservation counts in charged_microusd only)."""
        conversations: dict[str, dict] = {}
        tokens = dict.fromkeys(FRONT_REPORTED_TOKEN_KINDS, 0)
        cost = dict.fromkeys(FRONT_TOKEN_KINDS, 0)
        requests = charged = 0
        for rid, reserve in state["reserves"].items():
            if reserve.get("api") != "messages":
                continue
            requests += 1
            settle = state["settles"].get(rid)
            spent = settle["charged_microusd"] if settle else reserve["reserved_microusd"]
            charged += spent
            entry = conversations.setdefault(str(reserve.get("conversation")),
                                             {"role_hint": reserve.get("role_hint"), "turns": 0, "charged_microusd": 0})
            entry["turns"] = max(entry["turns"], reserve.get("turn") or 0)
            entry["charged_microusd"] += spent
            detail = (settle or {}).get("detail") or {}
            for kind in FRONT_REPORTED_TOKEN_KINDS:
                if _is_count((detail.get("tokens") or {}).get(kind)):
                    tokens[kind] += detail["tokens"][kind]
            for kind in FRONT_TOKEN_KINDS:
                if _is_count((detail.get("cost_nanousd") or {}).get(kind)):
                    cost[kind] += detail["cost_nanousd"][kind]
        return {"requests": requests, "conversations": len(conversations),
                "turns_by_conversation": conversations, "tokens": tokens,
                "cost_microusd": {kind: (value + 999) // 1000 for kind, value in cost.items()},
                "charged_microusd": charged}

    def report(self) -> dict:
        with self._locked() as records:
            state = self._state(records)
        refused_by_code: dict[str, int] = {}
        blocked_by_role: dict[str, int] = {}
        echo_by_role: dict[str, int] = {}
        forbidden_lists = []
        for record in records[1:]:
            if record["type"] == "reserve" and record.get("echo_matches"):
                role = str(record.get("role_hint") or "unknown")
                echo_by_role[role] = echo_by_role.get(role, 0) + 1
            if record["type"] == "refused":
                code = str(record.get("code"))
                refused_by_code[code] = refused_by_code.get(code, 0) + 1
            elif record["type"] == "blocked":
                role = str(record.get("role_hint") or "unknown")
                blocked_by_role[role] = blocked_by_role.get(role, 0) + 1
            elif record["type"] == "forbidden":
                forbidden_lists.append({k: record.get(k) for k in ("at", "pid", "sha256", "entries", "corpus_digest",
                                                                    "allow_model_echo")})
        usage_totals = {"prompt_tokens": 0, "completion_tokens": 0, "cached_tokens": 0,
                        "reasoning_tokens": 0}
        # The effort each request was sent at (a reserve without the field ran
        # at the ledger's default; "absent": a front request that named none
        # ran at the provider's default).
        default_effort = records[0].get("effort", DEFAULT_EFFORT)
        requests_by_effort: dict[str, int] = {}
        for reserve in state["reserves"].values():
            effort = "absent" if reserve.get("effort_source") == "absent" else str(reserve.get("effort", default_effort))
            requests_by_effort[effort] = requests_by_effort.get(effort, 0) + 1
        by_status: dict[str, int] = {}
        standard_tenths = 0
        for record in state["settles"].values():
            by_status[record["status"]] = by_status.get(record["status"], 0) + 1
            usage = record.get("usage") or {}
            for key in usage_totals:
                if _is_count(usage.get(key)):
                    usage_totals[key] += usage[key]
            if _is_count(usage.get("prompt_tokens")) and _is_count(usage.get("completion_tokens")) \
                    and state["reserves"][record["id"]]["model"] in STANDARD_RATES:
                model = state["reserves"][record["id"]]["model"]
                input_rate, output_rate = STANDARD_RATES[model]
                standard_tenths += usage["prompt_tokens"] * input_rate + usage["completion_tokens"] * output_rate
        reserved_total = sum(r["reserved_microusd"] for r in state["reserves"].values())
        report_front = self._front_report(state)
        return {
            "ledger": os.path.abspath(self.path),
            "cap_microusd": state["cap_microusd"],
            "hard_cap_microusd": HARD_CAP_MICROUSD,
            "max_requests": state["max_requests"],
            "requests": len(state["reserves"]),
            "settled": len(state["settles"]),
            "pending_count": len(state["pending"]),
            "settled_by_status": by_status,
            "reserved_microusd_total": reserved_total,
            "settled_charged_microusd": state["settled_charged_microusd"],
            "pending_reserved_microusd": state["pending_reserved_microusd"],
            "charged_microusd_total": state["committed_microusd"],
            "remaining_microusd": max(0, state["cap_microusd"] - state["committed_microusd"]),
            "usage": usage_totals,
            "standard_rate_estimate_microusd": (standard_tenths + 9) // 10,
            "halted": state["halted"],
            "halt_reasons": state["halt_reasons"],
            "consecutive_failures": state["consecutive_failures"],
            "upstream": records[0].get("upstream", OPENAI),
            "model": records[0].get("model"),
            "effort": default_effort,
            "requests_by_effort": requests_by_effort,
            "pricing": records[0]["pricing"],
            "relay_front": "messages" if records[0].get("messages_front")
            else SERVED_TOOL_ROUND_TRIPS if records[0].get("served") else "chat_completions",
            **({"served": records[0]["served"], "unmetered": True} if records[0].get("served") else {}),
            **({"token_rates_nanousd": records[0]["token_rates_nanousd"]} if "token_rates_nanousd" in records[0] else {}),
            "refused_by_code": refused_by_code,
            "blocked_answer_leaks": sum(blocked_by_role.values()),
            "blocked_by_role": blocked_by_role,
            "echo_exempted_requests": sum(echo_by_role.values()),
            "echo_exempted_by_role": echo_by_role,
            "forbidden_lists": forbidden_lists,
            **({"messages_front": report_front} if report_front["requests"] else {}),
            "records": len(records),
            "note": ("charged_microusd_total is the conservative budget debit (worst-case rates; "
                     "full reservation for failures, missing usage and pending/crashed requests). "
                     "standard_rate_estimate_microusd uses reported usage at each model's uncached Standard rates and is "
                     "informational only; neither is a provider invoice."),
        }


# ---------------------------------------------------------------------------
# Request rebuilding
# ---------------------------------------------------------------------------
def _text_of(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts = []
        for part in content:
            if not isinstance(part, dict) or part.get("type") != "text" or not isinstance(part.get("text"), str):
                raise RequestRejected(400, "unsupported_content_part")
            parts.append(part["text"])
        return "\n".join(parts)
    raise RequestRejected(400, "unsupported_content")


def build_upstream_request(request, model: str, max_input_bytes: int,
                           max_output_tokens: int = DEFAULT_MAX_OUTPUT_TOKENS,
                           default_effort: str = DEFAULT_EFFORT) -> dict:
    """Rebuild a text-only upstream payload from an untrusted client request,
    in the API shape of the model's upstream. `texts` is every text the
    payload forwards, one entry per forwarded message (the answer scan and
    the role hint read exactly these)."""
    if not isinstance(request, dict):
        raise RequestRejected(400, "invalid_json_object")
    if request.get("model") != model:
        raise RequestRejected(400, "model_not_allowed")
    messages = request.get("messages")
    if not isinstance(messages, list) or not 1 <= len(messages) <= MAX_MESSAGES:
        raise RequestRejected(400, "invalid_messages")
    rebuilt, total_bytes = [], 0
    for message in messages:
        if not isinstance(message, dict) or message.get("role") not in ALLOWED_ROLES:
            raise RequestRejected(400, "unsupported_role")
        if message.get("tool_calls") or message.get("function_call") or "tool_call_id" in message:
            raise RequestRejected(400, "tool_messages_not_supported")
        text = _text_of(message.get("content"))
        try:
            total_bytes += len(text.encode("utf-8"))
        except UnicodeEncodeError:
            raise RequestRejected(400, "invalid_text") from None
        if total_bytes > max_input_bytes:
            raise RequestRejected(413, "input_too_large")
        rebuilt.append({"role": message["role"], "content": text})
    output_cap, requested = max_output_tokens, None
    for key in ("max_completion_tokens", "max_tokens"):
        if key in request and request[key] is not None:
            value = request[key]
            if not _is_count(value) or value == 0:
                raise RequestRejected(400, "invalid_max_tokens")
            output_cap = min(output_cap, value)
            requested = max(requested or 0, value)
    stream = request.get("stream", False)
    if not isinstance(stream, bool):
        raise RequestRejected(400, "invalid_stream")
    options = request.get("stream_options")
    include_usage = isinstance(options, dict) and options.get("include_usage") is True
    handled = {"model", "messages", "max_completion_tokens", "max_tokens", "stream", "stream_options",
               "reasoning_effort"}
    # The client's effort (the product's per-role setting) wins over the
    # relay's default; an effort the model's upstream does not take is
    # refused before any reservation.
    effort, effort_source = default_effort, "default"
    if request.get("reasoning_effort") is not None:
        effort, effort_source = request["reasoning_effort"], "client"
    if not isinstance(effort, str) or effort not in efforts_of(model):
        raise RequestRejected(400, "invalid_reasoning_effort")
    if upstream_of(model) == ANTHROPIC:
        payload, texts = _messages_payload(model, rebuilt, output_cap, effort)
    else:
        # Responses API payload; every key is pinned here (single output, no tools,
        # no cache retention, no storage, standard tier, the request's reasoning effort).
        payload = {"model": model, "input": rebuilt, "max_output_tokens": output_cap,
                   "reasoning": {"effort": effort}, "service_tier": SERVICE_TIER,
                   "store": False}
        texts = [m["content"] for m in rebuilt]
    dropped = sorted(str(key)[:64] for key in request if key not in handled)[:32]
    # The client's message count (before any merge) sizes the reservation.
    input_bound, reserved = reservation_for(total_bytes, len(rebuilt), output_cap, WORST_RATES[model])
    return {"payload": payload, "texts": texts, "input_bytes": total_bytes, "message_count": len(rebuilt),
            "output_cap": output_cap, "input_token_bound": input_bound,
            "reserved_microusd": reserved, "stream": stream, "include_usage": include_usage,
            "dropped_keys": dropped, "effort": effort, "effort_source": effort_source,
            "output_cap_requested": requested if requested is not None and requested > output_cap else None}


def _messages_payload(model: str, rebuilt: list[dict], output_cap: int, effort: str) -> tuple[dict, list[str]]:
    """Messages API payload; every key is pinned here. System and developer
    text goes to the top-level `system`; the other messages alternate user
    and assistant, consecutive messages of one role joined by a blank line
    (line-anchored markers such as `Role:` stay at a line start).
    Whitespace-only messages are left out: they carry nothing, and an empty
    text block is a likely 400 that would be charged in full. `thinking`
    stays unset (adaptive on these models; disabling it is a 400), and no
    sampling, tool, cache, or fallback key is ever sent: a refusal must
    surface as a failure, never as another model's answer."""
    system, turns = [], []
    for message in rebuilt:
        text = message["content"]
        if not text.strip():
            continue
        if message["role"] in ("system", "developer"):
            system.append(text)
        elif turns and turns[-1]["role"] == message["role"]:
            turns[-1]["content"] += "\n\n" + text
        else:
            turns.append({"role": message["role"], "content": text})
    # Rejected here, before any reservation: the API would answer 400 and the
    # relay would charge the full reservation for it.
    if not turns or turns[0]["role"] != "user":
        raise RequestRejected(400, "first_message_not_user")
    if turns[-1]["role"] != "user":
        raise RequestRejected(400, "assistant_prefill_not_supported")
    payload = {"model": model, "max_tokens": output_cap, "messages": turns, "output_config": {"effort": effort}}
    texts = [m["content"] for m in turns]
    if system:
        payload["system"] = "\n\n".join(system)
        texts.insert(0, payload["system"])
    return payload, texts


# ---------------------------------------------------------------------------
# Messages front: one turn of an exploring call, forwarded as received
# ---------------------------------------------------------------------------
def _front_reject(code: str, status: int = 400, **detail) -> RequestRejected:
    return RequestRejected(status, code, {k: v for k, v in detail.items() if v not in (None, [], "")} or None)


def _safe_name(value) -> str:
    """A name from the request as a short identifier, or a placeholder: a
    rejection records what was unknown, never what it contained."""
    return value if isinstance(value, str) and SAFE_TOKEN.match(value) else "_unsafe_name_"


def _names(values) -> list[str]:
    return sorted({_safe_name(v) for v in values})[:8]


def _cache_control_ok(block: dict) -> int:
    """1 when block carries an accepted breakpoint (ephemeral, default or
    5-minute time to live), 0 without one; a 1-hour or other breakpoint is
    refused (the front reserves at the 5-minute write rate)."""
    if "cache_control" not in block:
        return 0
    marker = block["cache_control"]
    if not isinstance(marker, dict) or marker.get("type") != "ephemeral" or set(marker) - {"type", "ttl"} \
            or marker.get("ttl", "5m") != "5m":
        raise _front_reject("cache_control_not_allowed")
    return 1


def _keys(block: dict, allowed: set[str], where: str) -> None:
    unknown = set(block) - allowed
    if unknown:
        raise _front_reject("unsupported_block_field", where=where, block_type=_safe_name(block.get("type")),
                            names=_names(unknown))


def _strings(value, where: str) -> str:
    """Text of a tool_result content: a string or text blocks."""
    if isinstance(value, str):
        return value
    if isinstance(value, list):
        out = []
        for number, part in enumerate(value):
            place = f"{where}.content[{number}]"
            if not isinstance(part, dict) or part.get("type") != "text" or not isinstance(part.get("text"), str):
                raise _front_reject("unsupported_tool_result_content", where=place,
                                    block_type=_safe_name(part.get("type")) if isinstance(part, dict) else None)
            _keys(part, {"type", "text", "cache_control"}, place)
            if "cache_control" in part:
                raise _front_reject("cache_control_not_allowed", where=place)
            out.append(part["text"])
        return "\n".join(out)
    raise _front_reject("unsupported_tool_result_content", where=where)


def _without_cache_control(node):
    """node with every cache_control removed: breakpoints move from turn to
    turn, so the conversation digest leaves them out."""
    if isinstance(node, dict):
        return {k: _without_cache_control(v) for k, v in node.items() if k != "cache_control"}
    if isinstance(node, list):
        return [_without_cache_control(v) for v in node]
    return node


def messages_digest(messages: list) -> str:
    data = json.dumps(_without_cache_control(messages), sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return hashlib.sha256(data.encode("utf-8")).hexdigest()


def front_reservation(body_bytes: int, message_count: int, tools: bool, output_cap: int,
                      rates: dict, replayed_tokens: int = 0) -> tuple[int, int]:
    """(input token upper bound, reserved microUSD) of a front turn. Every
    token of the prompt covers at least one byte of the request body (text,
    tool definitions and inputs, tool results, thinking blocks and their
    signatures, JSON syntax), plus the per-message and fixed allowances and
    the API's tool system prompt, plus replayed_tokens: the output tokens the
    conversation's earlier turns were settled for (their thinking comes back
    as input, and an omitted thinking display sends it as a signature far
    smaller than its tokens). The whole bound is priced at the 5-minute
    cache write rate, the dearest kind an accepted request can be billed
    for input (a cache hit is never assumed), and doubled like every
    reservation."""
    bound = body_bytes + PER_MESSAGE_TOKENS * message_count + FIXED_PROMPT_TOKENS \
        + (TOOL_SYSTEM_PROMPT_TOKENS if tools else 0) + replayed_tokens
    worst_nano = bound * rates["cache_write_5m"] + output_cap * rates["output"]
    return bound, RESERVATION_MULTIPLIER * -(-worst_nano // 1000) + RESERVATION_FIXED_MICROUSD


def front_cost(usage: dict, rates: dict) -> tuple[int, dict, dict]:
    """(charged microUSD, tokens by kind, nanoUSD by kind) of a front turn's
    usage, each kind at its own rate, rounded up once."""
    breakdown = usage.get("cache_creation") if isinstance(usage.get("cache_creation"), dict) else {}
    write = usage["cache_creation_input_tokens"]
    write_1h = breakdown.get("ephemeral_1h_input_tokens") if _is_count(breakdown.get("ephemeral_1h_input_tokens")) else 0
    write_1h = min(write_1h, write)
    tokens = {"input": usage["input_tokens"], "cache_write": write, "cache_read": usage["cache_read_input_tokens"],
              "output": usage["output_tokens"]}
    details = usage.get(OUTPUT_DETAILS_KEY)
    thinking = details.get(THINKING_KEY) if isinstance(details, dict) else None
    if _is_count(thinking) and thinking <= tokens["output"]:
        tokens["thinking"] = thinking  # a part of output, not a charge
    cost = {"input": tokens["input"] * rates["input"],
            "cache_write": (write - write_1h) * rates["cache_write_5m"] + write_1h * rates["cache_write_1h"],
            "cache_read": tokens["cache_read"] * rates["cache_read"],
            "output": tokens["output"] * rates["output"]}
    return -(-sum(cost.values()) // 1000), tokens, cost


def prepare_front(raw: bytes, request, headers, model: str, max_input_bytes: int,
                  max_output_tokens: int) -> dict:
    """Check one Messages front request against the front's rules and size
    its reservation. The request is forwarded as received, so nothing here
    rewrites it: whatever the rules do not accept is refused before any
    reservation (docs/EVALUATION.md "Messages front")."""
    if not isinstance(request, dict):
        raise _front_reject("invalid_json_object")
    if request.get("model") != model:
        raise _front_reject("model_not_allowed")
    headers = {str(k).lower(): v for k, v in headers.items()}
    unknown = sorted(str(k)[:64] for k in request if k not in FRONT_FIELDS)
    if unknown:
        rejected = _front_reject("unsupported_field", where="request", names=_names(unknown))
        rejected.extra = {"fields": ",".join(k for k in unknown[:8] if SAFE_TOKEN.match(k)) or None}
        raise rejected
    if len(raw) > max_input_bytes:
        raise _front_reject("input_too_large", 413)
    version = headers.get("anthropic-version")
    if version != ANTHROPIC_VERSION:
        raise _front_reject("anthropic_version_not_allowed")
    betas = [b.strip() for b in (headers.get("anthropic-beta") or "").split(",") if b.strip()]
    if any(b not in ALLOWED_BETAS for b in betas):
        raise _front_reject("beta_not_allowed", where="anthropic-beta",
                            names=_names(b for b in betas if b not in ALLOWED_BETAS))
    conversation = headers.get(CONVERSATION_HEADER.lower())
    if not isinstance(conversation, str) or not CONVERSATION_ID.fullmatch(conversation):
        raise _front_reject("conversation_unattributed")
    cap = request.get("max_tokens")
    if not _is_count(cap) or cap == 0:
        raise _front_reject("invalid_max_tokens")
    if cap > max_output_tokens:
        raise _front_reject("max_tokens_above_relay_cap")
    stream = request.get("stream", False)
    if not isinstance(stream, bool):
        raise _front_reject("invalid_stream")
    # Effort: forwarded as the product built the request. Without
    # output_config the turn runs at the provider's default (recorded
    # "absent"); a named effort must be one the model takes.
    effort = None
    if "output_config" in request:
        config = request["output_config"]
        if not isinstance(config, dict) or set(config) != {"effort"}:
            raise _front_reject("unsupported_output_config")
        effort = config["effort"]
        if not isinstance(effort, str) or effort not in efforts_of(model):
            raise _front_reject("invalid_reasoning_effort")
    thinking = request.get("thinking")
    if thinking is not None:
        if not isinstance(thinking, dict) or thinking.get("type") != "adaptive" \
                or set(thinking) - {"type", "display", "block_binding"} \
                or thinking.get("display", "omitted") not in ("omitted", "summarized"):
            raise _front_reject("unsupported_thinking", where="thinking",
                                names=_names(set(thinking) - {"type", "display", "block_binding"}
                                             if isinstance(thinking, dict) else []))
        if "block_binding" in thinking:
            binding = thinking["block_binding"]
            if not isinstance(binding, dict) or set(binding) != {"prefix_mismatch_behavior"} \
                    or binding["prefix_mismatch_behavior"] != "drop_block" or BLOCK_BINDING_BETA not in betas:
                raise _front_reject("unsupported_thinking")
    elif INTERLEAVED_THINKING_BETA in betas:
        raise _front_reject("unsupported_thinking", where="anthropic-beta", names=[INTERLEAVED_THINKING_BETA])
    choice = request.get("tool_choice")
    if choice is not None and (not isinstance(choice, dict) or choice.get("type") != "auto"
                               or set(choice) - {"type", "disable_parallel_tool_use"}):
        raise _front_reject("tool_choice_not_allowed", where="tool_choice",
                            names=_names(set(choice) - {"type", "disable_parallel_tool_use"}
                                         if isinstance(choice, dict) else []))
    texts: list[str] = []
    breakpoints = 0
    tools = request.get("tools")
    if tools is not None:
        if not isinstance(tools, list) or not 1 <= len(tools) <= len(EXPLORE_TOOLS):
            raise _front_reject("tool_not_allowed", where="tools")
        names = set()
        tool_keys = {"type", "name", "description", "input_schema", "eager_input_streaming", "cache_control", "strict"}
        for number, tool in enumerate(tools):
            if not isinstance(tool, dict) or tool.get("type", "custom") != "custom" or tool.get("name") not in EXPLORE_TOOLS \
                    or tool["name"] in names or not isinstance(tool.get("input_schema"), dict) \
                    or set(tool) - tool_keys:
                known = isinstance(tool, dict)
                raise _front_reject("tool_not_allowed", where=f"tools[{number}]",
                                    block_type=_safe_name(tool.get("type", "custom")) if known else None,
                                    tool=_safe_name(tool.get("name")) if known else None,
                                    names=_names(set(tool) - tool_keys) if known else None)
            names.add(tool["name"])
            breakpoints += _cache_control_ok(tool)
            texts.append(str(tool.get("description") or "") + "\n" + json.dumps(tool["input_schema"], ensure_ascii=False))
    system = request.get("system")
    if isinstance(system, str):
        texts.append(system)
    elif isinstance(system, list):
        for number, block in enumerate(system):
            place = f"system[{number}]"
            if not isinstance(block, dict) or block.get("type") != "text" or not isinstance(block.get("text"), str):
                raise _front_reject("unsupported_system", where=place,
                                    block_type=_safe_name(block.get("type")) if isinstance(block, dict) else None)
            _keys(block, {"type", "text", "cache_control"}, place)
            breakpoints += _cache_control_ok(block)
            texts.append(block["text"])
    elif system is not None:
        raise _front_reject("unsupported_system", where="system")
    messages = request.get("messages")
    if not isinstance(messages, list) or not 1 <= len(messages) <= MAX_FRONT_MESSAGES:
        raise _front_reject("invalid_messages")
    if not isinstance(messages[0], dict) or messages[0].get("role") != "user":
        raise _front_reject("first_message_not_user")
    if not isinstance(messages[-1], dict) or messages[-1].get("role") != "user":
        raise _front_reject("assistant_prefill_not_supported")
    calls: set[str] = set()
    turns = 1
    for index, message in enumerate(messages):
        if not isinstance(message, dict) or set(message) - {"role", "content"} or message.get("role") not in ("user", "assistant"):
            raise _front_reject("unsupported_role", where=f"messages[{index}]",
                                names=_names(set(message) - {"role", "content"}) if isinstance(message, dict) else None)
        role, content = message["role"], message.get("content")
        if role == "assistant":
            turns += 1
        if isinstance(content, str):
            texts.append(content)
            continue
        if not isinstance(content, list) or not content:
            raise _front_reject("unsupported_content", where=f"messages[{index}]")
        answered: set[str] = set()
        for number, block in enumerate(content):
            where = f"messages[{index}].content[{number}]"
            kind = block.get("type") if isinstance(block, dict) else None
            if kind == "text" and isinstance(block.get("text"), str):
                _keys(block, {"type", "text", "cache_control"}, where)
                texts.append(block["text"])
            elif kind == "thinking" and role == "assistant" and isinstance(block.get("thinking"), str) \
                    and isinstance(block.get("signature"), str):
                _keys(block, {"type", "thinking", "signature"}, where)
                texts.append(block["thinking"])
            elif kind == "redacted_thinking" and role == "assistant" and isinstance(block.get("data"), str):
                _keys(block, {"type", "data"}, where)
            elif kind == "tool_use" and role == "assistant" and block.get("name") in EXPLORE_TOOLS \
                    and isinstance(block.get("id"), str) and isinstance(block.get("input"), dict):
                _keys(block, {"type", "id", "name", "input", "cache_control", "caller"}, where)
                # The API puts caller on every tool_use block and the client echoes it back. Only a
                # direct call is measured here: a programmatic caller (code execution) is not.
                if "caller" in block and block["caller"] != DIRECT_CALLER:
                    caller = block["caller"]
                    raise _front_reject("tool_caller_not_allowed", where=where, block_type="tool_use",
                                        caller_type=_safe_name(caller.get("type")) if isinstance(caller, dict) else None,
                                        names=_names(set(caller) - {"type"}) if isinstance(caller, dict) else None)
                calls.add(block["id"])
                texts.append(json.dumps(block["input"], ensure_ascii=False))
            elif kind == "tool_result" and role == "user" and isinstance(block.get("tool_use_id"), str):
                _keys(block, {"type", "tool_use_id", "content", "is_error", "cache_control"}, where)
                if block["tool_use_id"] not in calls or block["tool_use_id"] in answered:
                    raise _front_reject("tool_result_unmatched", where=where)
                answered.add(block["tool_use_id"])
                if "is_error" in block and not isinstance(block["is_error"], bool):
                    raise _front_reject("unsupported_content_block", where=where, block_type="tool_result")
                texts.append(_strings(block.get("content", ""), where))
            else:
                raise _front_reject("unsupported_content_block", where=where, role=role,
                                    block_type=_safe_name(kind) if kind is not None else None)
            breakpoints += _cache_control_ok(block)
    if breakpoints > MAX_CACHE_BREAKPOINTS:
        raise _front_reject("cache_control_not_allowed")
    rates = TOKEN_RATES_NANOUSD[model]
    bound, reserved = front_reservation(len(raw), len(messages), bool(tools), cap, rates)
    return {"texts": texts, "input_bytes": len(raw), "message_count": len(messages), "output_cap": cap,
            "input_token_bound": bound, "reserved_microusd": reserved, "stream": stream, "effort": effort,
            "betas": betas, "rates": rates, "has_tools": bool(tools),
            "front": {"api": "messages", "conversation": conversation, "turn": turns,
                      "messages_sha256": messages_digest(messages),
                      "prefix_sha256": messages_digest(messages[:-2]) if turns > 1 else None,
                      "tools": len(tools or []), "cache_breakpoints": breakpoints, "betas": betas,
                      "rates_nanousd": rates}}


def _sse_events(body: bytes) -> list[tuple[str, object]]:
    """(event name, data) of a server-sent event stream; data parsed as JSON
    (None when it is not)."""
    out = []
    for chunk in body.replace(b"\r\n", b"\n").split(b"\n\n"):
        name, data = "", []
        for line in chunk.split(b"\n"):
            if line.startswith(b"event:"):
                name = line[6:].strip().decode("utf-8", "replace")
            elif line.startswith(b"data:"):
                data.append(line[5:].strip())
        if not name and not data:
            continue
        try:
            parsed = json.loads(b"\n".join(data)) if data else None
        except ValueError:
            parsed = None
        out.append((name, parsed))
    return out


def front_message(body: bytes, stream: bool) -> tuple[dict | None, list[str], str | None]:
    """(message, model texts, stream error type) of a front reply: the
    Message object (assembled from the stream's message_start, content
    deltas and message_delta when streamed), the model's own texts (text,
    thinking and tool inputs, for --allow-model-echo) and the type of an
    `error` event."""
    if not stream:
        try:
            data = json.loads(body)
        except ValueError:
            return None, [], None
        if not isinstance(data, dict):
            return None, [], None
        texts = []
        for block in data.get("content") or []:
            if isinstance(block, dict):
                for key in ("text", "thinking"):
                    if isinstance(block.get(key), str):
                        texts.append(block[key])
                if isinstance(block.get("input"), dict):
                    texts.append(json.dumps(block["input"], ensure_ascii=False))
        return data, texts, None
    message, parts, error, delta_usage, stopped = None, {}, None, False, False
    for name, data in _sse_events(body):
        kind = data.get("type") if isinstance(data, dict) else None
        if kind == "message_start" and isinstance(data.get("message"), dict):
            message = dict(data["message"])
            message["usage"] = dict(message.get("usage") or {})
            message["content"] = []
        elif kind == "content_block_delta" and isinstance(data.get("delta"), dict):
            delta = data["delta"]
            for key in ("text", "thinking", "partial_json"):
                if isinstance(delta.get(key), str):
                    parts[data.get("index")] = parts.get(data.get("index"), "") + delta[key]
        elif kind == "message_delta" and message is not None:
            if isinstance(data.get("delta"), dict) and "stop_reason" in data["delta"]:
                message["stop_reason"] = data["delta"]["stop_reason"]
            if isinstance(data.get("usage"), dict):
                # Usage counts in message_delta are cumulative: the last wins.
                message["usage"].update(data["usage"])
                delta_usage = delta_usage or "output_tokens" in data["usage"]
        elif kind == "message_stop":
            stopped = True
        elif kind == "error" or name == "error":
            error = _safe((data.get("error") or {}).get("type")) if isinstance(data, dict) else None
            error = error or "stream_error"
    if message is None or not stopped:
        return None, list(parts.values()), error
    if not delta_usage:
        message["usage"].pop("output_tokens", None)  # message_start's count is not the final one
        message["usage"].pop(OUTPUT_DETAILS_KEY, None)
    return message, list(parts.values()), error


def _counts(value) -> bool:
    """Whether a usage value counts something: a non-zero number, or a
    container holding one."""
    if isinstance(value, bool):
        return False
    if isinstance(value, (int, float)):
        return value != 0
    if isinstance(value, dict):
        return any(_counts(v) for v in value.values())
    if isinstance(value, list):
        return any(_counts(v) for v in value)
    return False


def _output_details_unpriced(details: dict, output_tokens) -> list[str]:
    """Paths in output_tokens_details the ledger does not accept: thinking_tokens
    must be a count within output_tokens, any other key may only be zero."""
    out = []
    for key, value in details.items():
        path = OUTPUT_DETAILS_KEY + "." + (key if isinstance(key, str) and SAFE_TOKEN.match(key) else "_unsafe_name_")
        if key == THINKING_KEY:
            if not _is_count(value) or (_is_count(output_tokens) and value > output_tokens):
                out.append(path)
        elif _counts(value):
            out.append(path)
    return out


def unpriced_usage(usage: dict) -> list[str]:
    """Usage keys of a front reply that the per-kind rates do not price, with
    the path of a nested one (output_tokens_details.NAME)."""
    out = []
    for key, value in usage.items():
        if key in PRICED_USAGE:
            continue
        if key == OUTPUT_DETAILS_KEY:
            if isinstance(value, dict):
                out += _output_details_unpriced(value, usage.get("output_tokens"))
            elif value is not None:
                out.append(key)  # a breakdown that is not an object is not the documented one
            continue
        if key in STANDARD_USAGE_LABELS:
            if value not in STANDARD_USAGE_LABELS[key]:
                out.append(key)
        elif key == "cache_creation" and isinstance(value, dict):
            out += ["cache_creation." + k for k, v in value.items() if k not in PRICED_CACHE_CREATION and _counts(v)]
        elif _counts(value):
            out.append(key)
    return out


def evaluate_front(status: int, body: bytes, prepared: dict, model: str) -> dict:
    """Settle a front turn from its upstream reply: usage at the per-kind
    rates when the reply is a complete Message of the model that stopped
    for an answer or a tool call; the full reservation otherwise (errors,
    a stream error event, a refusal and any other stop, missing usage)."""
    reserved = prepared["reserved_microusd"]
    outcome = {"status": "", "charged": reserved, "usage": None, "detail": {"api": "messages"},
               "halt": None, "ok": False, "texts": []}
    if status != 200:
        detail = {"api": "messages", "http_status": status}
        try:
            data = json.loads(body)
        except ValueError:
            data = None
        error = data.get("error") if isinstance(data, dict) else None
        if isinstance(error, dict):
            details = error.get("details")
            detail["error_code"] = _safe(details.get("error_code")) if isinstance(details, dict) else None
            detail["error_type"] = _safe(error.get("type"))
        outcome.update(status="http_error", detail=detail)
        return outcome
    data, texts, stream_error = front_message(body, prepared["stream"])
    outcome["texts"] = texts
    if stream_error is not None:
        outcome.update(status="stream_error", detail={"api": "messages", "error_type": stream_error})
        return outcome
    if not isinstance(data, dict) or data.get("type") != "message":
        outcome["status"] = "invalid_response"
        return outcome
    usage = data.get("usage") if isinstance(data.get("usage"), dict) else {}
    usage = dict(usage)
    for key in ("cache_creation_input_tokens", "cache_read_input_tokens"):
        if usage.get(key) is None:
            usage[key] = 0
    usage_ok = all(_is_count(usage.get(k)) for k in ("input_tokens", "output_tokens", "cache_creation_input_tokens",
                                                       "cache_read_input_tokens"))
    stop_reason = data.get("stop_reason")
    returned_model = data.get("model")
    detail = {"api": "messages", "model": _safe(returned_model), "stop_reason": _safe(stop_reason)}
    stop_details = data.get("stop_details")
    if isinstance(stop_details, dict) and stop_details.get("category") is not None:
        detail["stop_category"] = _safe(stop_details.get("category"))
    if usage_ok:
        cost, tokens, cost_nano = front_cost(usage, prepared["rates"])
        prompt = tokens["input"] + tokens["cache_write"] + tokens["cache_read"]
        outcome["usage"] = {"prompt_tokens": prompt, "completion_tokens": tokens["output"],
                            "cached_tokens": tokens["cache_read"], "cache_creation_tokens": tokens["cache_write"],
                            "input_tokens": tokens["input"]}
        detail.update(tokens=tokens, cost_nanousd=cost_nano)
    outcome["detail"] = detail
    if not isinstance(returned_model, str) or not (returned_model == model or returned_model.startswith(model + "-")):
        outcome.update(status="model_mismatch", halt="model_mismatch", charged=max(reserved, cost) if usage_ok else reserved)
        return outcome
    unpriced = unpriced_usage(usage)
    if unpriced:
        detail["unpriced_usage"] = [k for k in unpriced[:8] if SAFE_TOKEN.match(k)]
        outcome.update(status="usage_out_of_bounds", halt="usage_out_of_bounds",
                       charged=max(reserved, cost) if usage_ok else reserved)
        return outcome
    if usage_ok and (prompt > prepared["input_token_bound"] or tokens["output"] > prepared["output_cap"]):
        outcome.update(status="usage_out_of_bounds", halt="usage_out_of_bounds", charged=max(reserved, cost))
        return outcome
    if stop_reason not in FRONT_FINISH:
        outcome["status"] = "refusal" if stop_reason == "refusal" else "unexpected_stop"
        return outcome
    outcome["ok"] = True
    if usage_ok:
        outcome.update(status="ok", charged=cost)
    else:
        outcome["status"] = "usage_missing"
    return outcome


def front_error_body(code: str, extra: dict | None = None) -> bytes:
    """A front error in the Messages API's error shape."""
    error = {"type": "qa_relay_error", "message": "relay: " + code, "code": code}
    if extra:
        error.update({k: v for k, v in extra.items() if v is not None})
    return json.dumps({"type": "error", "error": error}).encode()


# ---------------------------------------------------------------------------
# Answer blocking
# ---------------------------------------------------------------------------
def _words(text: str) -> list[str]:
    return re.findall(r"[a-z0-9]+", text.lower())


def _subwords(text: str) -> set[str]:
    out = set()
    for token in re.findall(r"[A-Za-z0-9]+", text):
        out.add(token.lower())
        for part in re.findall(r"[A-Z]+(?![a-z])|[A-Z]?[a-z]+|[0-9]+", token):
            out.add(part.lower())
    return out


class ForbiddenPhrases:
    """The corpus answer list, matched exactly like corpus.py's leakage scan
    (normalization codeye-words-v1): `subword` tokens against whole tokens and
    their camelCase/snake_case parts, `words` phrases against the text's run of
    [a-z0-9]+ words, `substring` against the lowercased text."""

    def __init__(self, data: bytes):
        self.sha256 = hashlib.sha256(data).hexdigest()
        try:
            doc = json.loads(data)
        except ValueError:
            raise ValueError("forbidden phrase file is not JSON") from None
        if not isinstance(doc, dict) or doc.get("schema") != FORBIDDEN_SCHEMA or doc.get("version") != FORBIDDEN_VERSION \
                or doc.get("normalization") != FORBIDDEN_NORMALIZATION:
            raise ValueError("forbidden phrase file has an unknown schema, version or normalization")
        entries = doc.get("entries")
        if not isinstance(entries, list) or not entries:
            raise ValueError("forbidden phrase file has no entries")
        self.corpus_digest = doc.get("corpus_digest") if isinstance(doc.get("corpus_digest"), str) else None
        # "envelope_capture": a sentinel list that blocks nothing, for recording instruction
        # envelopes in a dry run. Only a --test-upstream relay accepts it.
        self.purpose = doc.get("purpose") if isinstance(doc.get("purpose"), str) else None
        self.entries = []
        self.subword: dict[str, str] = {}
        self.phrases: dict[int, dict[str, str]] = {}  # word count -> phrase -> entry id
        self.substrings: list[tuple[str, str]] = []
        for entry in entries:
            if not isinstance(entry, dict) or not isinstance(entry.get("id"), str) or not isinstance(entry.get("text"), str) \
                    or not entry["text"] or entry.get("mode") not in ("subword", "words", "substring"):
                raise ValueError("invalid forbidden phrase entry")
            text, eid, mode = entry["text"], entry["id"], entry["mode"]
            if mode == "subword":
                if not re.fullmatch(r"[a-z0-9]+", text):
                    raise ValueError("invalid subword entry")
                self.subword.setdefault(text, eid)
            elif mode == "words":
                if not re.fullmatch(r"[a-z0-9]+( [a-z0-9]+)+", text):
                    raise ValueError("invalid words entry")
                self.phrases.setdefault(text.count(" ") + 1, {}).setdefault(text, eid)
            else:
                self.substrings.append((text.lower(), eid))
            self.entries.append(eid)

    def matches(self, texts: list[str]) -> list[str]:
        """Entry ids found in any of the texts (each text is one forwarded message)."""
        found = set()
        for text in texts:
            subs = _subwords(text)
            for token in subs & self.subword.keys():
                found.add(self.subword[token])
            seq = _words(text)
            for size, table in self.phrases.items():
                for i in range(len(seq) - size + 1):
                    eid = table.get(" ".join(seq[i:i + size]))
                    if eid is not None:
                        found.add(eid)
            lower = text.lower()
            for needle, eid in self.substrings:
                if needle in lower:
                    found.add(eid)
        return sorted(found)


def load_forbidden(path: str) -> ForbiddenPhrases:
    """Fail closed: a missing, empty, oversized or malformed list is an error."""
    try:
        with open(path, "rb") as handle:
            data = handle.read(FORBIDDEN_MAX_BYTES + 1)
    except OSError as exc:
        raise ValueError(f"cannot read forbidden phrase file: {exc.strerror}") from None
    if not data or len(data) > FORBIDDEN_MAX_BYTES:
        raise ValueError("forbidden phrase file is empty or too large")
    return ForbiddenPhrases(data)


def parse_test_upstream(url: str) -> int:
    """Return the port of an explicit http://127.0.0.1:PORT test upstream; refuse anything else."""
    match = TEST_UPSTREAM.match(url or "")
    if not match or not 1 <= int(match.group(1)) <= 65535:
        raise ValueError("--test-upstream must be http://127.0.0.1:PORT (loopback only)")
    return int(match.group(1))


# ---------------------------------------------------------------------------
# Upstream
# ---------------------------------------------------------------------------
class OpenAIUpstream:
    """Single-shot POST to the pinned OpenAI endpoint. No proxy, redirect or retry."""
    PATH = UPSTREAM_PATH

    def __init__(self, api_key: str, *, _connection_factory=None):
        self._api_key = api_key
        self._factory = _connection_factory or self._https

    @staticmethod
    def _https(timeout: float) -> http.client.HTTPConnection:
        # http.client never consults proxy environment variables or follows redirects.
        return http.client.HTTPSConnection(UPSTREAM_HOST, UPSTREAM_PORT, timeout=timeout,
                                           context=ssl.create_default_context())

    def _headers(self) -> dict:
        return {"Authorization": "Bearer " + self._api_key}

    @staticmethod
    def _tighten(connection, deadline: float) -> None:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise UpstreamFailure("timeout")
        if connection.sock is not None:
            connection.sock.settimeout(remaining)

    def post(self, body: bytes, deadline: float, extra_headers: dict | None = None,
             max_bytes: int = MAX_RESPONSE_BYTES) -> tuple[int, bytes]:
        """extra_headers: the Messages front's forwarded headers (its
        anthropic-beta and Accept); None sends what the chat front always
        sent. max_bytes: the largest reply read (front_response_cap on the
        front). The whole reply is read before it is returned."""
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise UpstreamFailure("timeout")
        connection = self._factory(remaining)
        try:
            # One total deadline across connect, send, header wait and body read.
            connection.connect()
            self._tighten(connection, deadline)
            connection.request("POST", self.PATH, body=body, headers={
                **self._headers(),
                "Content-Type": "application/json",
                "Accept": "application/json",
                "User-Agent": "codeye-qa-relay/1",
                **(extra_headers or {}),
            })
            self._tighten(connection, deadline)
            response = connection.getresponse()
            chunks, size = [], 0
            while True:
                self._tighten(connection, deadline)
                chunk = response.read1(65536) if hasattr(response, "read1") else response.read(65536)
                if not chunk:
                    break
                size += len(chunk)
                if size > max_bytes:
                    raise UpstreamFailure("response_too_large")
                chunks.append(chunk)
            return response.status, b"".join(chunks)
        except UpstreamFailure:
            raise
        except (TimeoutError, socket.timeout):
            raise UpstreamFailure("timeout") from None
        except (OSError, http.client.HTTPException, ValueError):
            raise UpstreamFailure("transport_error") from None
        finally:
            connection.close()


class AnthropicUpstream(OpenAIUpstream):
    """Single-shot POST to the pinned Anthropic Messages endpoint, same
    deadline and limits. No proxy, redirect or retry."""
    PATH = ANTHROPIC_PATH

    @staticmethod
    def _https(timeout: float) -> http.client.HTTPConnection:
        return http.client.HTTPSConnection(ANTHROPIC_HOST, ANTHROPIC_PORT, timeout=timeout,
                                           context=ssl.create_default_context())

    def _headers(self) -> dict:
        return {"x-api-key": self._api_key, "anthropic-version": ANTHROPIC_VERSION}


class LoopbackTestUpstream(OpenAIUpstream):
    """Dry runs: plain HTTP to 127.0.0.1:PORT in the model's API shape (path
    and headers), same deadline and response limits. It never sees a real
    key: the credential is a fixed dummy."""

    def __init__(self, port: int, model: str | None = None):
        super().__init__(TEST_UPSTREAM_KEY,
                         _connection_factory=lambda timeout: http.client.HTTPConnection("127.0.0.1", port, timeout=timeout))
        self.port = port
        self.messages = model is not None and upstream_of(model) == ANTHROPIC
        if self.messages:
            self.PATH = ANTHROPIC_PATH

    def _headers(self) -> dict:
        return AnthropicUpstream._headers(self) if self.messages else OpenAIUpstream._headers(self)


def _safe(value) -> str | None:
    return value if isinstance(value, str) and SAFE_TOKEN.match(value) else None


def _response_text(data: dict) -> tuple[str | None, str | None]:
    """Return (assistant text, finish_reason) from a Responses API object.

    Only assistant message items are read; reasoning and every other output item
    type are ignored and never returned to the client.
    """
    status = data.get("status")
    if status == "completed":
        finish = "stop"
    elif status == "incomplete":
        details = data.get("incomplete_details")
        reason = details.get("reason") if isinstance(details, dict) else None
        finish = INCOMPLETE_FINISH.get(reason, "length")
    else:
        return None, None
    output = data.get("output")
    if not isinstance(output, list):
        return None, None
    texts, refusals, seen_message = [], [], False
    for item in output:
        if not isinstance(item, dict) or item.get("type") != "message" or item.get("role") != "assistant":
            continue
        seen_message = True
        content = item.get("content")
        for part in content if isinstance(content, list) else []:
            if not isinstance(part, dict):
                continue
            if part.get("type") == "output_text" and isinstance(part.get("text"), str):
                texts.append(part["text"])
            elif part.get("type") == "refusal" and isinstance(part.get("refusal"), str):
                refusals.append(part["refusal"])
    if texts or refusals:
        return "".join(texts) if texts else "".join(refusals), finish
    if status == "incomplete" or seen_message:
        return "", finish  # e.g. the output cap was consumed by reasoning
    return None, None


def evaluate_upstream(status: int, body: bytes, prepared: dict, model: str) -> dict:
    """Decide the ledger settlement and the client outcome from a Responses API reply.

    Ledger usage keeps the original field names: prompt_tokens = input_tokens,
    completion_tokens = output_tokens (reasoning included).
    """
    reserved = prepared["reserved_microusd"]
    outcome = {"status": "", "charged": reserved, "usage": None, "detail": {},
               "halt": None, "text": None, "finish": "stop"}
    try:
        data = json.loads(body)
    except ValueError:
        data = None
    if status != 200:
        outcome["status"] = "http_error"
        detail = {"http_status": status}
        error = data.get("error") if isinstance(data, dict) else None
        if isinstance(error, dict):
            detail["error_code"] = _safe(error.get("code"))
            detail["error_type"] = _safe(error.get("type"))
            detail["error_param"] = _safe(error.get("param"))
        outcome["detail"] = detail
        return outcome
    if not isinstance(data, dict):
        outcome["status"] = "invalid_response"
        return outcome
    usage = data.get("usage")
    prompt = usage.get("input_tokens") if isinstance(usage, dict) else None
    completion = usage.get("output_tokens") if isinstance(usage, dict) else None
    usage_ok = _is_count(prompt) and _is_count(completion)
    if usage_ok:
        recorded = {"prompt_tokens": prompt, "completion_tokens": completion}
        in_details = usage.get("input_tokens_details")
        out_details = usage.get("output_tokens_details")
        cached = in_details.get("cached_tokens") if isinstance(in_details, dict) else None
        reasoning = out_details.get("reasoning_tokens") if isinstance(out_details, dict) else None
        if _is_count(cached):
            recorded["cached_tokens"] = cached
        if _is_count(reasoning):
            recorded["reasoning_tokens"] = reasoning
        outcome["usage"] = recorded
        usage_cost = prompt * PRICE_INPUT_WORST + completion * PRICE_OUTPUT
    returned_model = data.get("model")
    tier = data.get("service_tier")
    outcome["detail"] = {"api": "responses", "model": _safe(returned_model), "service_tier": _safe(tier),
                         "response_status": _safe(data.get("status"))}
    if not isinstance(returned_model, str) or not (returned_model == model or returned_model.startswith(model + "-")):
        outcome.update(status="model_mismatch", halt="model_mismatch",
                       charged=max(reserved, usage_cost) if usage_ok else reserved)
        return outcome
    if tier is not None and tier != SERVICE_TIER:
        outcome.update(status="tier_mismatch", halt="tier_mismatch",
                       charged=max(reserved, usage_cost) if usage_ok else reserved)
        return outcome
    if usage_ok and (prompt > prepared["input_token_bound"] or completion > prepared["output_cap"]):
        outcome.update(status="usage_out_of_bounds", halt="usage_out_of_bounds",
                       charged=max(reserved, usage_cost))
        return outcome
    text, finish = _response_text(data)
    if text is None:
        outcome["status"] = "invalid_response"  # failed/cancelled/unknown: full reservation
        return outcome
    outcome["finish"] = finish
    outcome["text"] = text
    if not usage_ok:
        outcome["status"] = "usage_missing"
    elif tier is None:
        outcome["status"] = "tier_unverified"
    else:
        outcome.update(status="ok", charged=usage_cost)
    return outcome


def evaluate_messages(status: int, body: bytes, prepared: dict, model: str) -> dict:
    """Decide the ledger settlement and the client outcome from a Messages API reply.

    Ledger usage: prompt_tokens = input_tokens + cache_creation_input_tokens +
    cache_read_input_tokens, completion_tokens = output_tokens (thinking
    included); cached_tokens and cache_creation_tokens keep the cache counters.
    Only `text` blocks reach the client; `thinking` and every other block are
    dropped. A stop reason other than end_turn or max_tokens (a refusal
    included) is a failure charged the full reservation; its ledger detail
    names the stop reason and the refusal category, never content.
    """
    reserved = prepared["reserved_microusd"]
    rate_in, rate_out = WORST_RATES[model]
    outcome = {"status": "", "charged": reserved, "usage": None, "detail": {},
               "halt": None, "text": None, "finish": "stop"}
    try:
        data = json.loads(body)
    except ValueError:
        data = None
    if status != 200:
        outcome["status"] = "http_error"
        detail = {"http_status": status}
        # {"type": "error", "error": {"type": ..., "message": ...}}; the message is never kept.
        error = data.get("error") if isinstance(data, dict) else None
        if isinstance(error, dict):
            details = error.get("details")
            detail["error_code"] = _safe(details.get("error_code")) if isinstance(details, dict) else None
            detail["error_type"] = _safe(error.get("type"))
            detail["error_param"] = None
        outcome["detail"] = detail
        return outcome
    if not isinstance(data, dict) or data.get("type") != "message":
        outcome["status"] = "invalid_response"
        return outcome
    usage = data.get("usage") if isinstance(data.get("usage"), dict) else {}
    counts = {key: usage.get(key) for key in ("input_tokens", "output_tokens", "cache_creation_input_tokens",
                                              "cache_read_input_tokens")}
    for key in ("cache_creation_input_tokens", "cache_read_input_tokens"):
        if counts[key] is None:
            counts[key] = 0
    usage_ok = all(_is_count(value) for value in counts.values())
    if usage_ok:
        prompt = counts["input_tokens"] + counts["cache_creation_input_tokens"] + counts["cache_read_input_tokens"]
        completion = counts["output_tokens"]
        outcome["usage"] = {"prompt_tokens": prompt, "completion_tokens": completion,
                            "cached_tokens": counts["cache_read_input_tokens"],
                            "cache_creation_tokens": counts["cache_creation_input_tokens"]}
        usage_cost = prompt * rate_in + completion * rate_out
    returned_model = data.get("model")
    stop_reason = data.get("stop_reason")
    stop_details = data.get("stop_details")
    outcome["detail"] = {"api": "messages", "model": _safe(returned_model), "stop_reason": _safe(stop_reason)}
    if isinstance(stop_details, dict) and stop_details.get("category") is not None:
        outcome["detail"]["stop_category"] = _safe(stop_details.get("category"))
    if not isinstance(returned_model, str) or not (returned_model == model or returned_model.startswith(model + "-")):
        outcome.update(status="model_mismatch", halt="model_mismatch",
                       charged=max(reserved, usage_cost) if usage_ok else reserved)
        return outcome
    if usage_ok and (prompt > prepared["input_token_bound"] or completion > prepared["output_cap"]):
        outcome.update(status="usage_out_of_bounds", halt="usage_out_of_bounds",
                       charged=max(reserved, usage_cost))
        return outcome
    finish = MESSAGES_FINISH.get(stop_reason)
    if finish is None:
        outcome["status"] = "refusal" if stop_reason == "refusal" else "unexpected_stop"
        return outcome
    content = data.get("content")
    if not isinstance(content, list):
        outcome["status"] = "invalid_response"
        return outcome
    outcome["finish"] = finish
    # An empty reply (max_tokens spent on thinking) is returned as such, like the OpenAI path.
    outcome["text"] = "".join(block["text"] for block in content
                              if isinstance(block, dict) and block.get("type") == "text"
                              and isinstance(block.get("text"), str))
    if usage_ok:
        outcome.update(status="ok", charged=usage_cost)
    else:
        outcome["status"] = "usage_missing"
    return outcome


# ---------------------------------------------------------------------------
# Client responses
# ---------------------------------------------------------------------------
def completion_body(model: str, text: str, finish: str, usage: dict | None) -> bytes:
    body = {"id": "chatcmpl-relay-" + uuid.uuid4().hex, "object": "chat.completion",
            "created": int(time.time()), "model": model,
            "choices": [{"index": 0, "message": {"role": "assistant", "content": text},
                         "finish_reason": finish}]}
    if usage:
        body["usage"] = _client_usage(usage)
    return json.dumps(body).encode()


def _client_usage(usage: dict) -> dict:
    return {"prompt_tokens": usage["prompt_tokens"], "completion_tokens": usage["completion_tokens"],
            "total_tokens": usage["prompt_tokens"] + usage["completion_tokens"]}


def sse_body(model: str, text: str, finish: str, usage: dict | None, include_usage: bool) -> bytes:
    cid, created = "chatcmpl-relay-" + uuid.uuid4().hex, int(time.time())

    def chunk(choices, extra=None):
        payload = {"id": cid, "object": "chat.completion.chunk", "created": created,
                   "model": model, "choices": choices}
        if extra:
            payload.update(extra)
        return "data: " + json.dumps(payload) + "\n\n"

    events = [chunk([{"index": 0, "delta": {"role": "assistant", "content": ""}, "finish_reason": None}])]
    for start in range(0, len(text), 2048):
        events.append(chunk([{"index": 0, "delta": {"content": text[start:start + 2048]},
                              "finish_reason": None}]))
    events.append(chunk([{"index": 0, "delta": {}, "finish_reason": finish}]))
    if include_usage and usage:
        events.append(chunk([], {"usage": _client_usage(usage)}))
    events.append("data: [DONE]\n\n")
    return "".join(events).encode()


def error_body(code: str, kind: str = "qa_relay_error", extra: dict | None = None) -> bytes:
    error = {"message": "relay: " + code, "type": kind, "code": code}
    if extra:
        error.update({k: v for k, v in extra.items() if v is not None})
    return json.dumps({"error": error}).encode()


# ---------------------------------------------------------------------------
# Self-served upstream: a model the operator serves behind an OpenAI-compatible
# /chat/completions endpoint. It costs nothing, so no request is priced; every
# other check of the relay stays: the answer list scan, the text-only rebuild,
# the output cap, one request at a time, the tools an exploring call may
# declare, the conversation and turn of every request, a durable ledger.
# ---------------------------------------------------------------------------
SELF_SERVED_KIND = "self-served"
SERVED_TOOL_ROUND_TRIPS = "chat_tools"
SERVED_API = SERVED_TOOL_ROUND_TRIPS  # the api a self-served request is recorded under
# A provider or host that bills never goes through this path: its calls need the
# priced ledger of the metered relay.
METERED_PROVIDERS = ("codeye-gateway", "openai", "anthropic", "opencode")
METERED_HOSTS = ("api.openai.com", "api.anthropic.com", "opencode.ai")
# A generic client name: some servers turn the default one of a scripting client away.
SERVED_USER_AGENT = "codeye-eval-client/1"
SERVED_EFFORTS = ("low", "medium", "high", "xhigh", "max")
SERVED_ROLES = ("system", "developer", "user", "assistant", "tool")
SERVED_FINISH = ("stop", "length", "tool_calls")
SERVED_MAX_TOOL_CALLS = 16
# The tools a self-served request may declare and call: the read-only tools
# and the finding submission a direct review session offers
# (internal/worker/explore, sessionTools; a recheck session offers only the
# read tools). The submission reads nothing, so a declaration of it alone is
# refused: every request that declares tools declares a read tool, and a
# turn with tools stays an exploring turn.
SESSION_SUBMIT_TOOL = "codeye_submit_finding"
SERVED_TOOLS = EXPLORE_TOOLS + (SESSION_SUBMIT_TOOL,)
SERVED_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}")
SERVED_MODEL = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:@+/-]*(?: [A-Za-z0-9._:@+/-]+)*")
TOOL_CALL_ID = re.compile(r"[!-~]{1,128}")
MAX_DECLARATION_BYTES = 1 << 20


def parse_served_model(spec: str, unmetered: str | None) -> tuple[str, str]:
    """(provider, model name) of --served-model PROVIDER/MODEL. The operator
    declares in --unmetered that the provider's calls cost nothing; a provider
    that bills is refused whatever is declared."""
    provider, _, name = (spec or "").partition("/")
    if len(spec or "") > 160 or not SERVED_ID.fullmatch(provider) or not SERVED_MODEL.fullmatch(name):
        raise ValueError("--served-model must be PROVIDER/MODEL (one space is allowed in the model name)")
    if provider.lower() in METERED_PROVIDERS:
        raise ValueError(f"the provider {provider} bills its calls: they go through the priced ledger of the "
                         "metered relay (--model), never through a self-served upstream")
    if unmetered != provider:
        raise ValueError(f"--unmetered must name the provider ({provider}) to declare that calls to it cost nothing")
    return provider, name


def _strip_jsonc(text: str) -> str:
    """text without // and /* */ comments (outside strings) and trailing commas."""
    out, i, n, in_string = [], 0, len(text), False
    while i < n:
        c = text[i]
        if in_string:
            out.append(c)
            if c == "\\" and i + 1 < n:
                out.append(text[i + 1])
                i += 1
            elif c == '"':
                in_string = False
        elif c == '"':
            in_string = True
            out.append(c)
        elif text.startswith("//", i):
            i = text.find("\n", i)
            i = n if i < 0 else i
            continue
        elif text.startswith("/*", i):
            j = text.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        else:
            out.append(c)
        i += 1
    return re.sub(r",(\s*[}\]])", r"\1", "".join(out))


def read_declaration(path: str, provider: str) -> tuple[str, str | None]:
    """(base URL, API key or None) of a provider in an OpenCode configuration
    file: `providers.<id>.settings` (2.x) or `provider.<id>.options` (1.x),
    baseURL and apiKey. Read at every call, so the key is never kept; the
    file must be the operator's own and closed to others (chmod 600)."""
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_CLOEXEC)
    except OSError as exc:
        raise ValueError(f"cannot open the declaration file: {exc.strerror}") from None
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077 \
                or info.st_size > MAX_DECLARATION_BYTES:
            raise ValueError("the declaration file must be a regular file of yours, at most 1 MiB, closed to "
                             "group and others (chmod 600)")
        text = os.read(fd, info.st_size).decode("utf-8-sig")
    except UnicodeError:
        raise ValueError("the declaration file is not UTF-8") from None
    finally:
        os.close(fd)
    try:
        try:
            doc = json.loads(text)
        except ValueError:
            doc = json.loads(_strip_jsonc(text))
    except ValueError:
        raise ValueError("the declaration file is not JSON (or JSONC)") from None
    settings = None
    for block, options in (("providers", "settings"), ("provider", "options")):
        entry = (doc.get(block) if isinstance(doc, dict) else None)
        entry = entry.get(provider) if isinstance(entry, dict) else None
        if isinstance(entry, dict) and isinstance(entry.get(options), dict):
            settings = entry[options]
            break
    if settings is None:
        raise ValueError("the declaration file has no settings for the provider " + provider[:64])
    base_url, key = settings.get("baseURL"), settings.get("apiKey")
    parts = urllib.parse.urlsplit(base_url) if isinstance(base_url, str) else None
    try:
        port = parts.port if parts else None
    except ValueError:
        port = -1
    if parts is None or parts.scheme not in ("http", "https") or not parts.hostname or parts.username is not None \
            or parts.password is not None or parts.query or parts.fragment or port == -1 \
            or any(c in base_url for c in " \t\r\n\x00"):
        raise ValueError("baseURL must be an http(s) URL without credentials, query or fragment")
    host = parts.hostname.lower()
    if any(host == h or host.endswith("." + h) for h in METERED_HOSTS):
        raise ValueError("baseURL names a metered endpoint: its calls go through the priced ledger of the metered relay")
    if key is not None and (not isinstance(key, str) or not 1 <= len(key) <= 8192
                            or not all(33 <= ord(c) <= 126 for c in key) or key.startswith(("{env:", "{file:"))):
        raise ValueError("apiKey must be the key itself (a reference such as {env:NAME} is not read)")
    return base_url, key or None


class ServedUpstream(OpenAIUpstream):
    """Single-shot POST to the declared /chat/completions endpoint, the way
    the pinned upstreams are posted to: no proxy, redirect or retry, one total
    deadline. The base URL is fixed when the relay starts; the key is read
    from the declaration file at every call and appears nowhere else."""

    def __init__(self, declaration_file: str, provider: str, *, _connection_factory=None):
        self._file, self._provider = declaration_file, provider
        self._base_url, _ = read_declaration(declaration_file, provider)
        parts = urllib.parse.urlsplit(self._base_url)
        self._parts = parts
        self.PATH = parts.path.rstrip("/") + "/chat/completions"
        super().__init__("", _connection_factory=_connection_factory or self._connect)

    def _connect(self, timeout: float) -> http.client.HTTPConnection:
        parts = self._parts
        if parts.scheme == "https":
            return http.client.HTTPSConnection(parts.hostname, parts.port or 443, timeout=timeout,
                                               context=ssl.create_default_context())
        return http.client.HTTPConnection(parts.hostname, parts.port or 80, timeout=timeout)

    def _headers(self) -> dict:
        try:
            base_url, key = read_declaration(self._file, self._provider)
        except ValueError:
            raise UpstreamFailure("credential_unavailable") from None
        if base_url != self._base_url:
            raise UpstreamFailure("declaration_changed")
        return {"Authorization": "Bearer " + key} if key else {}


class LoopbackServedUpstream(OpenAIUpstream):
    """Dry runs: plain HTTP to 127.0.0.1:PORT in the chat completions shape,
    without a key."""
    PATH = "/v1/chat/completions"

    def __init__(self, port: int):
        super().__init__(TEST_UPSTREAM_KEY,
                         _connection_factory=lambda timeout: http.client.HTTPConnection("127.0.0.1", port, timeout=timeout))
        self.port = port

    def _headers(self) -> dict:
        return {}


def _served_text(content, where: str) -> str:
    """Text of a message content: a string or text parts; None is empty."""
    if content is None:
        return ""
    try:
        return _text_of(content)
    except RequestRejected:
        raise _front_reject("unsupported_content", where=where) from None


def prepare_served(raw: bytes, request, headers, model: str, max_input_bytes: int, max_output_tokens: int) -> dict:
    """Check one chat completions request of a self-served relay and rebuild
    what is forwarded from the fields it accepts: text messages, the assistant's
    tool calls and the tool results, the platform's tools (SERVED_TOOLS: the
    read-only tools, at least one of them, and the session's finding
    submission), an output cap and an effort. Any other field is
    dropped and named in `dropped_keys`; a tool, a message role or a content
    part outside these rules is refused before the request is scanned or sent.
    `texts` is every text the payload forwards."""
    if not isinstance(request, dict):
        raise _front_reject("invalid_json_object")
    if request.get("model") != model:
        raise _front_reject("model_not_allowed")
    if len(raw) > max_input_bytes:
        raise _front_reject("input_too_large", 413)
    headers = {str(k).lower(): v for k, v in headers.items()}
    session = headers.get(CONVERSATION_HEADER.lower())
    texts: list[str] = []
    cap, requested = max_output_tokens, None
    for key in ("max_completion_tokens", "max_tokens"):
        if request.get(key) is not None:
            value = request[key]
            if not _is_count(value) or value == 0:
                raise _front_reject("invalid_max_tokens")
            cap = min(cap, value)
            requested = max(requested or 0, value)
    stream = request.get("stream", False)
    if not isinstance(stream, bool):
        raise _front_reject("invalid_stream")
    options = request.get("stream_options")
    include_usage = isinstance(options, dict) and options.get("include_usage") is True
    effort = request.get("reasoning_effort")
    if effort is not None and effort not in SERVED_EFFORTS:
        raise _front_reject("invalid_reasoning_effort")
    choice = request.get("tool_choice")
    if choice not in (None, "auto"):
        raise _front_reject("tool_choice_not_allowed", where="tool_choice")
    declared = request.get("tools")
    tools = []
    if declared is not None:
        if not isinstance(declared, list) or not 1 <= len(declared) <= len(SERVED_TOOLS):
            raise _front_reject("tool_not_allowed", where="tools")
        names = set()
        for number, tool in enumerate(declared):
            function = tool.get("function") if isinstance(tool, dict) else None
            if not isinstance(function, dict) or tool.get("type") != "function" or function.get("name") not in SERVED_TOOLS \
                    or function["name"] in names or not isinstance(function.get("parameters", {}), dict) \
                    or not isinstance(function.get("description", ""), str) or set(tool) - {"type", "function"} \
                    or set(function) - {"name", "description", "parameters", "strict"}:
                raise _front_reject("tool_not_allowed", where=f"tools[{number}]",
                                    tool=_safe_name(function.get("name")) if isinstance(function, dict) else None)
            names.add(function["name"])
            entry = {"name": function["name"], "description": function.get("description", ""),
                     "parameters": function.get("parameters", {})}
            tools.append({"type": "function", "function": entry})
            texts.append(entry["description"] + "\n" + json.dumps(entry["parameters"], ensure_ascii=False))
        if not names & set(EXPLORE_TOOLS):
            raise _front_reject("tool_not_allowed", where="tools", tool=SESSION_SUBMIT_TOOL)
    messages = request.get("messages")
    if not isinstance(messages, list) or not 1 <= len(messages) <= MAX_FRONT_MESSAGES:
        raise _front_reject("invalid_messages")
    rebuilt, calls, answered, assistants, results = [], set(), set(), 0, 0
    for index, message in enumerate(messages):
        where = f"messages[{index}]"
        role = message.get("role") if isinstance(message, dict) else None
        if role not in SERVED_ROLES:
            raise _front_reject("unsupported_role", where=where, names=[_safe_name(role)] if isinstance(role, str) else None)
        if index == 0 and role in ("assistant", "tool"):
            raise _front_reject("first_message_not_user", where=where)
        if role == "assistant":
            assistants += 1
            text = _served_text(message.get("content"), where)
            entry = {"role": "assistant", "content": text}
            reasoning = message.get("reasoning_content")
            if reasoning is not None:
                if not isinstance(reasoning, str):
                    raise _front_reject("unsupported_content", where=where + ".reasoning_content")
                if reasoning:
                    entry["reasoning_content"] = reasoning
                    texts.append(reasoning)
            made = message.get("tool_calls")
            if made is not None:
                if not isinstance(made, list) or len(made) > SERVED_MAX_TOOL_CALLS:
                    raise _front_reject("unsupported_content", where=where + ".tool_calls")
                entry["tool_calls"] = []
                for number, call in enumerate(made):
                    place = f"{where}.tool_calls[{number}]"
                    function = call.get("function") if isinstance(call, dict) else None
                    if not isinstance(function, dict) or call.get("type", "function") != "function" \
                            or not isinstance(call.get("id"), str) or not TOOL_CALL_ID.fullmatch(call["id"]) \
                            or call["id"] in calls or function.get("name") not in SERVED_TOOLS \
                            or not isinstance(function.get("arguments"), str):
                        raise _front_reject("tool_not_allowed", where=place,
                                            tool=_safe_name(function.get("name")) if isinstance(function, dict) else None)
                    calls.add(call["id"])
                    entry["tool_calls"].append({"id": call["id"], "type": "function",
                                                "function": {"name": function["name"], "arguments": function["arguments"]}})
                    texts.append(function["arguments"])
                if entry["tool_calls"] and not text:
                    entry["content"] = None
            if text:
                texts.append(text)
            rebuilt.append(entry)
        elif role == "tool":
            ident = message.get("tool_call_id")
            if not isinstance(ident, str) or ident not in calls or ident in answered:
                raise _front_reject("tool_result_unmatched", where=where)
            answered.add(ident)
            results += 1
            text = _served_text(message.get("content"), where)
            texts.append(text)
            rebuilt.append({"role": "tool", "tool_call_id": ident, "content": text})
        else:
            text = _served_text(message.get("content"), where)
            texts.append(text)
            rebuilt.append({"role": "system" if role == "developer" else role, "content": text})
    if rebuilt[-1]["role"] == "assistant":
        raise _front_reject("assistant_prefill_not_supported")
    turn = 1 + assistants
    first = next((m["content"] for m in rebuilt if m["role"] == "user"), "")
    conversation = session if isinstance(session, str) and CONVERSATION_ID.fullmatch(session) \
        else "p" + hashlib.sha256(json.dumps([tools, first], sort_keys=True).encode()).hexdigest()[:31]
    payload = {"model": model, "messages": rebuilt, "max_tokens": cap, "stream": False}
    if tools:
        payload["tools"], payload["tool_choice"] = tools, "auto"
    if effort is not None:
        payload["reasoning_effort"] = effort
    handled = {"model", "messages", "max_completion_tokens", "max_tokens", "stream", "stream_options",
               "reasoning_effort", "tools", "tool_choice"}
    return {"texts": texts, "payload": payload, "input_bytes": len(raw), "message_count": len(messages),
            "input_token_bound": sum(len(t.encode()) for t in texts), "output_cap": cap, "reserved_microusd": 0,
            "stream": stream, "include_usage": include_usage, "effort": effort, "has_tools": bool(tools),
            "output_cap_requested": requested if requested is not None and requested > cap else None,
            "dropped_keys": sorted(_safe_name(k) for k in request if k not in handled)[:16],
            "front": {"api": SERVED_API, "conversation": conversation,
                      "conversation_source": "session" if conversation == session else "prompt",
                      "turn": turn, "tools": len(tools), "tool_results": results}}


def evaluate_served(status: int, body: bytes, prepared: dict, model: str) -> dict:
    """Decide the ledger settlement and the client outcome from a chat
    completions reply. Nothing is charged. A reply is delivered when it is a
    stop, a length stop or a tool call whose message holds text or tool calls
    of the expected shape; any other stop is a failure. The reply's own model
    string is recorded, not required to match: a server may name its model
    differently from the name it is asked for."""
    outcome = {"status": "", "charged": 0, "usage": None, "detail": {"api": SERVED_API}, "halt": None,
               "ok": False, "message": None, "finish": "stop", "texts": []}
    try:
        data = json.loads(body)
    except ValueError:
        data = None
    if status != 200:
        outcome["status"] = "http_error"
        detail = {"api": SERVED_API, "http_status": status}
        error = data.get("error") if isinstance(data, dict) else None
        if isinstance(error, dict):
            detail["error_code"] = _safe(error.get("code")) if isinstance(error.get("code"), str) else None
            detail["error_type"] = _safe(error.get("type"))
        outcome["detail"] = detail
        return outcome
    choices = data.get("choices") if isinstance(data, dict) else None
    choice = choices[0] if isinstance(choices, list) and choices and isinstance(choices[0], dict) else None
    message = choice.get("message") if choice else None
    if not isinstance(message, dict):
        outcome["status"] = "invalid_response"
        return outcome
    usage = data.get("usage") if isinstance(data.get("usage"), dict) else {}
    usage_ok = _is_count(usage.get("prompt_tokens")) and _is_count(usage.get("completion_tokens"))
    if usage_ok:
        outcome["usage"] = {"prompt_tokens": usage["prompt_tokens"], "completion_tokens": usage["completion_tokens"]}
        details = usage.get("completion_tokens_details")
        thinking = details.get("reasoning_tokens") if isinstance(details, dict) else None
        if _is_count(thinking):
            outcome["usage"]["reasoning_tokens"] = thinking
    finish = choice.get("finish_reason")
    outcome["detail"].update(reply_model=_safe(data.get("model")), finish_reason=_safe(finish))
    if finish not in SERVED_FINISH:
        outcome["status"] = "unexpected_stop"
        return outcome
    content, reasoning, made = message.get("content"), message.get("reasoning_content"), message.get("tool_calls")
    if (content is not None and not isinstance(content, str)) or (reasoning is not None and not isinstance(reasoning, str)) \
            or (made is not None and (not isinstance(made, list) or len(made) > SERVED_MAX_TOOL_CALLS)):
        outcome["status"] = "invalid_response"
        return outcome
    calls = []
    for call in made or []:
        function = call.get("function") if isinstance(call, dict) else None
        if not isinstance(function, dict) or not isinstance(call.get("id"), str) or not TOOL_CALL_ID.fullmatch(call["id"]) \
                or not isinstance(function.get("name"), str) or not isinstance(function.get("arguments"), str):
            outcome["status"] = "invalid_response"
            return outcome
        calls.append({"id": call["id"], "type": "function",
                      "function": {"name": function["name"], "arguments": function["arguments"]}})
    if calls and not prepared["has_tools"]:
        outcome["status"] = "unrequested_tool_call"
        return outcome
    if finish == "tool_calls" and not calls:
        outcome["status"] = "invalid_response"
        return outcome
    outcome["detail"]["tool_calls"] = len(calls)
    outcome["detail"]["foreign_tool_calls"] = sum(1 for c in calls if c["function"]["name"] not in SERVED_TOOLS)
    if usage_ok:
        outcome["detail"]["tokens"] = {"input": usage["prompt_tokens"], "output": usage["completion_tokens"]}
    outcome.update(ok=True, finish=finish, status="ok" if usage_ok else "usage_missing",
                   message={"content": content, "reasoning_content": reasoning or None, "tool_calls": calls},
                   texts=[t for t in (content, reasoning) if t] + [c["function"]["arguments"] for c in calls])
    return outcome


def served_completion(model: str, message: dict, finish: str, usage: dict | None) -> bytes:
    """The client's chat completion: the reply's text, reasoning and tool calls as validated."""
    out = {"role": "assistant", "content": message["content"]}
    if message["reasoning_content"]:
        out["reasoning_content"] = message["reasoning_content"]
    if message["tool_calls"]:
        out["tool_calls"] = message["tool_calls"]
    body = {"id": "chatcmpl-relay-" + uuid.uuid4().hex, "object": "chat.completion", "created": int(time.time()),
            "model": model, "choices": [{"index": 0, "message": out, "finish_reason": finish}]}
    if usage:
        body["usage"] = _client_usage(usage)
    return json.dumps(body).encode()


def served_sse(model: str, message: dict, finish: str, usage: dict | None, include_usage: bool) -> bytes:
    cid, created = "chatcmpl-relay-" + uuid.uuid4().hex, int(time.time())

    def chunk(choices, extra=None):
        payload = {"id": cid, "object": "chat.completion.chunk", "created": created, "model": model, "choices": choices}
        if extra:
            payload.update(extra)
        return "data: " + json.dumps(payload) + "\n\n"

    def delta(content):
        return chunk([{"index": 0, "delta": content, "finish_reason": None}])

    events = [delta({"role": "assistant", "content": ""})]
    if message["reasoning_content"]:
        events.append(delta({"reasoning_content": message["reasoning_content"]}))
    text = message["content"] or ""
    for start in range(0, len(text), 2048):
        events.append(delta({"content": text[start:start + 2048]}))
    for number, call in enumerate(message["tool_calls"]):
        events.append(delta({"tool_calls": [{"index": number, "id": call["id"], "type": "function",
                                             "function": {"name": call["function"]["name"],
                                                          "arguments": call["function"]["arguments"]}}]}))
    events.append(chunk([{"index": 0, "delta": {}, "finish_reason": finish}]))
    if include_usage and usage:
        events.append(chunk([], {"usage": _client_usage(usage)}))
    events.append("data: [DONE]\n\n")
    return "".join(events).encode()


# ---------------------------------------------------------------------------
# Gateway
# ---------------------------------------------------------------------------
class Gateway:
    def __init__(self, *, model: str, ledger: Ledger, upstream: OpenAIUpstream, token: str,
                 max_input_bytes: int = DEFAULT_MAX_INPUT_BYTES, log=None,
                 forbidden: ForbiddenPhrases | None = None, allow_model_echo: bool = False,
                 max_output_tokens: int = DEFAULT_MAX_OUTPUT_TOKENS, effort: str = DEFAULT_EFFORT,
                 upstream_deadline_s: float | None = None, messages_front: bool = False,
                 served_provider: str | None = None):
        """served_provider: this relay serves a self-served model (`model` is
        its name at the declared endpoint, never a metered one): every request
        is a chat completions request that may declare the platform's tools,
        and none is priced."""
        if allow_model_echo and forbidden is None:
            raise ValueError("allow_model_echo needs an answer list")
        self.served = served_provider is not None
        if self.served and (messages_front or served_provider.lower() in METERED_PROVIDERS):
            raise ValueError("a self-served relay serves no metered provider and no Messages front")
        if messages_front and upstream_of(model) != ANTHROPIC:
            raise ValueError("the Messages front serves Claude models only")
        self.messages_front = messages_front
        if not self.served and effort not in efforts_of(model):
            raise ValueError("effort not accepted by the model's upstream")
        # None follows the module's UPSTREAM_DEADLINE_S.
        if upstream_deadline_s is not None and not 0 < upstream_deadline_s <= MAX_UPSTREAM_DEADLINE_S:
            raise ValueError("upstream_deadline_s out of range")
        self.effort = effort
        self._upstream_deadline_s = upstream_deadline_s
        if not 1 <= max_output_tokens <= HARD_MAX_OUTPUT_TOKENS:
            raise ValueError("max_output_tokens out of range")
        self.max_output_tokens = max_output_tokens
        self.model = model
        self.evaluate = evaluate_served if self.served else \
            evaluate_messages if upstream_of(model) == ANTHROPIC else evaluate_upstream
        self.ledger = ledger
        self.upstream = upstream
        self.token = token.encode()
        self.max_input_bytes = max_input_bytes
        self.forbidden = forbidden
        # --allow-model-echo: entry ids found in upstream answers this process returned. Only
        # the relay's own responses count (never client-supplied assistant messages); kept in
        # memory, so a restart starts strict again.
        self.allow_model_echo = allow_model_echo
        self.emitted: set[str] = set()
        self.emitted_lock = threading.Lock()
        self.in_flight = threading.Semaphore(1)
        self.log = log or (lambda event: print(json.dumps(event), file=sys.stderr, flush=True))
        self.port = 0

    @property
    def upstream_deadline_s(self) -> float:
        return UPSTREAM_DEADLINE_S if self._upstream_deadline_s is None else self._upstream_deadline_s

    def authorized(self, header: str | None) -> bool:
        if not header or not header.startswith("Bearer "):
            return False
        return hmac.compare_digest(header[7:].encode(), self.token)

    def authorized_key(self, header: str | None) -> bool:
        return bool(header) and hmac.compare_digest(header.encode(), self.token)

    def chat(self, body: bytes, client_alive=None) -> tuple[int, str, bytes]:
        try:
            request = json.loads(body)
        except ValueError:
            raise RequestRejected(400, "invalid_json") from None
        try:
            prepared = build_upstream_request(request, self.model, self.max_input_bytes, self.max_output_tokens,
                                              self.effort)
        except RequestRejected as rejected:
            if rejected.code == "invalid_reasoning_effort" and self.ledger is not None and isinstance(request, dict):
                self.ledger.reject(code=rejected.code, effort=request.get("reasoning_effort"))
            raise
        texts = prepared["texts"]
        hint = next((m.group(1) for m in map(ROLE_HINT.search, texts) if m), None)
        echo = None
        if self.forbidden is not None:
            # Scan exactly the text that would be forwarded, one message at a time.
            found = self.forbidden.matches(texts)
            if found and self.allow_model_echo:
                with self.emitted_lock:
                    echo = [i for i in found if i in self.emitted]
                found = [i for i in found if i not in echo]
            if found:  # any id the model did not itself return blocks the whole request
                self.ledger.block(matches=found, match_count=len(found), input_bytes=prepared["input_bytes"],
                                  message_count=prepared["message_count"], role_hint=hint, echo_matches=echo)
                self.log({"event": "blocked", "status": BLOCKED_STATUS, "match_count": len(found), "role_hint": hint})
                raise RequestRejected(403, BLOCKED_STATUS)
        # Wait for the upstream slot; a client that left meanwhile is neither
        # reserved nor forwarded (nothing would read the answer).
        give_up = time.monotonic() + self.upstream_deadline_s + QUEUE_WAIT_MARGIN_S
        while True:
            if client_alive is not None and not client_alive():
                self.log({"event": "client_gone", "role_hint": hint})
                raise ClientGone()
            if self.in_flight.acquire(timeout=max(0.0, min(QUEUE_POLL_S, give_up - time.monotonic()))):
                break
            if time.monotonic() >= give_up:
                raise RequestRejected(424, "relay_busy")
        try:
            if client_alive is not None and not client_alive():
                self.log({"event": "client_gone", "role_hint": hint})
                raise ClientGone()
            try:
                rid = self.ledger.reserve(
                    model=self.model, reserved_microusd=prepared["reserved_microusd"],
                    input_bytes=prepared["input_bytes"], input_token_bound=prepared["input_token_bound"],
                    message_count=prepared["message_count"], output_cap=prepared["output_cap"],
                    dropped_keys=prepared["dropped_keys"], role_hint=hint, echo_matches=echo,
                    effort=prepared["effort"], effort_source=prepared["effort_source"],
                    output_cap_requested=prepared["output_cap_requested"])
            except BudgetRefused as refused:
                self.log({"event": "refused", "code": refused.code,
                          "reserved_microusd": prepared["reserved_microusd"]})
                raise RequestRejected(402, refused.code) from None
            outcome = None
            try:
                upstream_body = json.dumps(prepared["payload"]).encode()
                status, raw = self.upstream.post(upstream_body, time.monotonic() + self.upstream_deadline_s)
                outcome = self.evaluate(status, raw, prepared, self.model)
            except UpstreamFailure as failure:
                outcome = {"status": failure.kind, "charged": prepared["reserved_microusd"],
                           "usage": None, "detail": {}, "halt": None, "text": None}
            finally:
                if outcome is None:  # unexpected gateway error: charge everything
                    outcome = {"status": "gateway_error", "charged": prepared["reserved_microusd"],
                               "usage": None, "detail": {}, "halt": None, "text": None}
                self.ledger.settle(rid, status=outcome["status"], charged_microusd=outcome["charged"],
                                   usage=outcome["usage"], detail=outcome["detail"],
                                   halt_reason=outcome["halt"])
                self.log({"event": "settled", "id": rid, "status": outcome["status"],
                          "reserved_microusd": prepared["reserved_microusd"],
                          "charged_microusd": outcome["charged"], "usage": outcome["usage"]})
        finally:
            self.in_flight.release()
        if outcome["text"] is None or outcome["halt"] is not None:
            detail = outcome["detail"]
            if detail.get("http_status"):
                raise _UpstreamHTTPError(detail)
            raise RequestRejected(424, "upstream_" + outcome["status"])
        if self.allow_model_echo:
            emitted = self.forbidden.matches([outcome["text"]])
            if emitted:
                with self.emitted_lock:
                    self.emitted.update(emitted)
        if prepared["stream"]:
            return 200, "text/event-stream", sse_body(self.model, outcome["text"], outcome["finish"],
                                                      outcome["usage"], prepared["include_usage"])
        return 200, "application/json", completion_body(self.model, outcome["text"], outcome["finish"],
                                                         outcome["usage"])

    def _scan(self, texts: list[str], prepared: dict, hint: str | None, extra: dict | None = None) -> list[str] | None:
        """Block a request whose texts carry an answer-list entry the model
        did not itself return (--allow-model-echo); return the exempted ids.
        extra: the front's api, conversation and turn for the blocked record."""
        echo = None
        if self.forbidden is not None:
            found = self.forbidden.matches(texts)
            if found and self.allow_model_echo:
                with self.emitted_lock:
                    echo = [i for i in found if i in self.emitted]
                found = [i for i in found if i not in echo]
            if found:
                self.ledger.block(matches=found, match_count=len(found), input_bytes=prepared["input_bytes"],
                                  message_count=prepared["message_count"], role_hint=hint, echo_matches=echo,
                                  extra=extra)
                self.log({"event": "blocked", "status": BLOCKED_STATUS, "match_count": len(found), "role_hint": hint})
                raise RequestRejected(403, BLOCKED_STATUS)
        return echo

    def _slot(self, client_alive, hint: str | None) -> None:
        """Wait for the upstream slot; a client that left meanwhile is
        neither reserved nor forwarded (nothing would read the answer)."""
        give_up = time.monotonic() + self.upstream_deadline_s + QUEUE_WAIT_MARGIN_S
        while True:
            if client_alive is not None and not client_alive():
                self.log({"event": "client_gone", "role_hint": hint})
                raise ClientGone()
            if self.in_flight.acquire(timeout=max(0.0, min(QUEUE_POLL_S, give_up - time.monotonic()))):
                return
            if time.monotonic() >= give_up:
                raise RequestRejected(424, "relay_busy")

    def front(self, body: bytes, headers, client_alive=None) -> tuple[int, str, bytes]:
        """One turn of a review call on the Messages front (a Claude relay
        started with --messages-front): read strictly, checked, scanned,
        reserved, forwarded as received with its anthropic-beta, settled
        from the reply's usage per token kind, and the upstream reply
        returned byte for byte once it is complete."""
        if not self.messages_front or upstream_of(self.model) != ANTHROPIC:
            raise RequestRejected(404, "messages_front_not_served")
        conversation = headers.get(CONVERSATION_HEADER)
        conversation = conversation if isinstance(conversation, str) and CONVERSATION_ID.fullmatch(conversation) else None
        request = None
        try:
            try:
                request = strict_json(body)
            except ValueError:
                raise RequestRejected(400, "invalid_json") from None
            prepared = prepare_front(body, request, headers, self.model, self.max_input_bytes, self.max_output_tokens)
        except RequestRejected as rejected:
            if self.ledger is not None:
                effort = (request.get("output_config") or {}).get("effort") \
                    if isinstance(request, dict) and isinstance(request.get("output_config"), dict) else None
                messages = request.get("messages") if isinstance(request, dict) else None
                turn = 1 + sum(1 for m in messages if isinstance(m, dict) and m.get("role") == "assistant") \
                    if isinstance(messages, list) else None
                self.ledger.reject(code=rejected.code, effort=effort,
                                   extra={"api": "messages", "conversation": conversation, "turn": turn,
                                          **({"detail": rejected.detail} if rejected.detail else {})})
            self.log({"event": "rejected", "api": "messages", "code": rejected.code, "detail": rejected.detail})
            raise
        front = prepared["front"]
        # Turn k > 1 sends back the earlier turns' output as input.
        replayed = self.ledger.replayed_output(front["conversation"]) if front["turn"] > 1 else 0
        bound, reserved = front_reservation(prepared["input_bytes"], prepared["message_count"], prepared["has_tools"],
                                            prepared["output_cap"], prepared["rates"], replayed_tokens=replayed)
        prepared.update(input_token_bound=bound, reserved_microusd=reserved)
        front["replayed_output_tokens"] = replayed
        hint = next((m.group(1) for m in map(ROLE_HINT.search, prepared["texts"]) if m), None)
        echo = self._scan(prepared["texts"], prepared, hint,
                          extra={"api": "messages", "conversation": front["conversation"], "turn": front["turn"]})
        self._slot(client_alive, hint)
        try:
            if client_alive is not None and not client_alive():
                self.log({"event": "client_gone", "role_hint": hint})
                raise ClientGone()
            try:
                rid = self.ledger.reserve(
                    model=self.model, reserved_microusd=prepared["reserved_microusd"],
                    input_bytes=prepared["input_bytes"], input_token_bound=prepared["input_token_bound"],
                    message_count=prepared["message_count"], output_cap=prepared["output_cap"],
                    dropped_keys=[], role_hint=hint, echo_matches=echo,
                    effort=prepared["effort"], effort_source="client" if prepared["effort"] is not None else "absent",
                    front=prepared["front"])
            except BudgetRefused as refused:
                self.log({"event": "refused", "code": refused.code, "reserved_microusd": prepared["reserved_microusd"],
                          "conversation": prepared["front"]["conversation"], "turn": prepared["front"]["turn"]})
                raise RequestRejected(402, refused.code) from None
            except ConversationRefused as refused:
                self.log({"event": "rejected", "code": refused.code, "turn": prepared["front"]["turn"]})
                raise RequestRejected(400, refused.code) from None
            outcome = None
            # The client's Accept when it is one a Messages client sends (the
            # body's stream field decides the reply's shape either way).
            accept = next((v for k, v in headers.items() if str(k).lower() == "accept"), None)
            extra = {"Accept": accept if accept in FRONT_ACCEPT
                     else "text/event-stream" if prepared["stream"] else "application/json"}
            if prepared["betas"]:
                extra["anthropic-beta"] = ",".join(prepared["betas"])
            raw = b""
            try:
                status, raw = self.upstream.post(body, time.monotonic() + self.upstream_deadline_s, extra,
                                                 max_bytes=front_response_cap(prepared["output_cap"]))
                outcome = evaluate_front(status, raw, prepared, self.model)
            except UpstreamFailure as failure:
                outcome = {"status": failure.kind, "charged": prepared["reserved_microusd"], "usage": None,
                           "detail": {"api": "messages"}, "halt": None, "ok": False, "texts": []}
            finally:
                if outcome is None:
                    outcome = {"status": "gateway_error", "charged": prepared["reserved_microusd"], "usage": None,
                               "detail": {"api": "messages"}, "halt": None, "ok": False, "texts": []}
                self.ledger.settle(rid, status=outcome["status"], charged_microusd=outcome["charged"],
                                   usage=outcome["usage"], detail=outcome["detail"], halt_reason=outcome["halt"])
                self.log({"event": "settled", "id": rid, "status": outcome["status"],
                          "reserved_microusd": prepared["reserved_microusd"], "charged_microusd": outcome["charged"],
                          "usage": outcome["usage"], "conversation": prepared["front"]["conversation"],
                          "turn": prepared["front"]["turn"]})
        finally:
            self.in_flight.release()
        if not outcome["ok"] or outcome["halt"] is not None:
            detail = outcome["detail"]
            if detail.get("http_status"):
                raise _UpstreamHTTPError(detail)
            raise RequestRejected(424, "upstream_" + outcome["status"])
        if self.allow_model_echo and outcome["texts"]:
            emitted = self.forbidden.matches(outcome["texts"])
            if emitted:
                with self.emitted_lock:
                    self.emitted.update(emitted)
        return 200, "text/event-stream" if prepared["stream"] else "application/json", raw

    def served_chat(self, body: bytes, headers, client_alive=None) -> tuple[int, str, bytes]:
        """One request of a self-served relay: read strictly, checked and
        rebuilt (prepare_served), scanned for answer-list entries, recorded in
        the ledger before it is sent (unpriced), forwarded without streaming,
        settled from the reply and answered in the shape the client asked for
        (JSON or a stream) from the reply as validated."""
        request = None
        try:
            try:
                request = strict_json(body)
            except ValueError:
                raise RequestRejected(400, "invalid_json") from None
            prepared = prepare_served(body, request, headers, self.model, self.max_input_bytes, self.max_output_tokens)
        except RequestRejected as rejected:
            if self.ledger is not None:
                session = {str(k).lower(): v for k, v in headers.items()}.get(CONVERSATION_HEADER.lower())
                messages = request.get("messages") if isinstance(request, dict) else None
                turn = 1 + sum(1 for m in messages if isinstance(m, dict) and m.get("role") == "assistant") \
                    if isinstance(messages, list) else None
                effort = request.get("reasoning_effort") if isinstance(request, dict) else None
                self.ledger.reject(code=rejected.code, effort=effort,
                                   extra={"api": SERVED_API,
                                          "conversation": session if isinstance(session, str)
                                          and CONVERSATION_ID.fullmatch(session) else None, "turn": turn,
                                          **({"detail": rejected.detail} if rejected.detail else {})})
            self.log({"event": "rejected", "api": SERVED_API, "code": rejected.code, "detail": rejected.detail})
            raise
        front = prepared["front"]
        hint = next((m.group(1) for m in map(ROLE_HINT.search, prepared["texts"]) if m), None)
        echo = self._scan(prepared["texts"], prepared, hint,
                          extra={"api": SERVED_API, "conversation": front["conversation"], "turn": front["turn"]})
        self._slot(client_alive, hint)
        try:
            if client_alive is not None and not client_alive():
                self.log({"event": "client_gone", "role_hint": hint})
                raise ClientGone()
            try:
                rid = self.ledger.reserve(
                    model=self.model, reserved_microusd=0, input_bytes=prepared["input_bytes"],
                    input_token_bound=prepared["input_token_bound"], message_count=prepared["message_count"],
                    output_cap=prepared["output_cap"], dropped_keys=prepared["dropped_keys"], role_hint=hint,
                    echo_matches=echo, effort=prepared["effort"],
                    effort_source="client" if prepared["effort"] is not None else "absent",
                    output_cap_requested=prepared["output_cap_requested"], front=front)
            except BudgetRefused as refused:
                self.log({"event": "refused", "code": refused.code, "conversation": front["conversation"],
                          "turn": front["turn"]})
                raise RequestRejected(402, refused.code) from None
            except ConversationRefused as refused:
                self.log({"event": "rejected", "code": refused.code, "turn": front["turn"]})
                raise RequestRejected(400, refused.code) from None
            outcome = None
            try:
                status, raw = self.upstream.post(json.dumps(prepared["payload"]).encode(),
                                                 time.monotonic() + self.upstream_deadline_s,
                                                 {"User-Agent": SERVED_USER_AGENT},
                                                 max_bytes=front_response_cap(prepared["output_cap"]))
                outcome = evaluate_served(status, raw, prepared, self.model)
            except UpstreamFailure as failure:
                outcome = {"status": failure.kind, "charged": 0, "usage": None, "detail": {"api": SERVED_API},
                           "halt": None, "ok": False, "texts": []}
            finally:
                if outcome is None:
                    outcome = {"status": "gateway_error", "charged": 0, "usage": None, "detail": {"api": SERVED_API},
                               "halt": None, "ok": False, "texts": []}
                self.ledger.settle(rid, status=outcome["status"], charged_microusd=0, usage=outcome["usage"],
                                   detail=outcome["detail"], halt_reason=outcome["halt"])
                self.log({"event": "settled", "id": rid, "status": outcome["status"], "usage": outcome["usage"],
                          "conversation": front["conversation"], "turn": front["turn"]})
        finally:
            self.in_flight.release()
        if not outcome["ok"]:
            detail = outcome["detail"]
            if detail.get("http_status"):
                raise _UpstreamHTTPError(detail)
            raise RequestRejected(424, "upstream_" + outcome["status"])
        if self.allow_model_echo and outcome["texts"]:
            emitted = self.forbidden.matches(outcome["texts"])
            if emitted:
                with self.emitted_lock:
                    self.emitted.update(emitted)
        if prepared["stream"]:
            return 200, "text/event-stream", served_sse(self.model, outcome["message"], outcome["finish"],
                                                        outcome["usage"], prepared["include_usage"])
        return 200, "application/json", served_completion(self.model, outcome["message"], outcome["finish"],
                                                           outcome["usage"])

    def models(self) -> bytes:
        return json.dumps({"object": "list", "data": [
            {"id": self.model, "object": "model", "created": 0, "owned_by": "codeye-qa-relay"}]}).encode()


class _UpstreamHTTPError(RequestRejected):
    def __init__(self, detail: dict):
        super().__init__(424, "upstream_http_error")
        self.extra = {"upstream_status": detail.get("http_status"),
                      "upstream_code": detail.get("error_code"),
                      "upstream_type": detail.get("error_type"),
                      "upstream_param": detail.get("error_param")}


def make_handler(gateway: Gateway):
    class Handler(http.server.BaseHTTPRequestHandler):
        server_version = "codeye-qa-relay"
        sys_version = ""
        timeout = CLIENT_IO_TIMEOUT_S
        error_content_type = "application/json"

        def log_message(self, format, *args):  # noqa: A002 - no request lines in logs
            return

        def send_error(self, code, message=None, explain=None):
            # BaseHTTPRequestHandler emits 400/414/431/501/505 itself; keep all non-retryable.
            if code in RETRYABLE_STATUSES:
                code = 400
            self._reply(code, "application/json", error_body("http_" + str(code)))
            self.close_connection = True

        def _reply(self, status: int, content_type: str, body: bytes) -> None:
            if status in RETRYABLE_STATUSES:
                status = 400
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            self.send_header("X-Content-Type-Options", "nosniff")
            self.send_header("Connection", "close")
            self.end_headers()
            if self.command != "HEAD":
                self.wfile.write(body)
            self.close_connection = True

        def _dispatch(self):
            try:
                self._route()
            except ClientGone:  # nobody to answer
                self.close_connection = True
            except (BrokenPipeError, ConnectionResetError):  # the client left before the reply
                gateway.log({"event": "client_gone_before_reply"})
                self.close_connection = True
            except RequestRejected as rejected:
                shape = front_error_body if getattr(self, "front_path", False) else error_body
                self._reply(rejected.status, "application/json",
                            shape(rejected.code, extra=getattr(rejected, "extra", None)))
            except Exception as exc:  # never leak details or drop the connection
                gateway.log({"event": "internal_error", "error": type(exc).__name__})
                self._reply(400, "application/json", error_body("internal_error"))

        def _route(self):
            if self.client_address[0] != "127.0.0.1":
                raise RequestRejected(403, "loopback_only")
            if "Origin" in self.headers or "Access-Control-Request-Method" in self.headers:
                raise RequestRejected(403, "origin_not_allowed")
            if self.headers.get("Host") not in (f"127.0.0.1:{gateway.port}", f"localhost:{gateway.port}"):
                raise RequestRejected(403, "host_not_allowed")
            if sum(len(k) + len(v) for k, v in self.headers.items()) > MAX_HEADER_BYTES:
                raise RequestRejected(431, "headers_too_large")
            # The Messages front (OpenCode's Anthropic provider) sends the
            # token as x-api-key; the chat front keeps the bearer only.
            self.front_path = self.command == "POST" and self.path == FRONT_PATH
            if not gateway.authorized(self.headers.get("Authorization")) and not (
                    self.front_path and gateway.authorized_key(self.headers.get("x-api-key"))):
                raise RequestRejected(401, "unauthorized")
            if self.command == "GET" and self.path == "/v1/models":
                self._reply(200, "application/json", gateway.models())
                return
            if self.command != "POST" or self.path not in ("/v1/chat/completions", FRONT_PATH):
                raise RequestRejected(404, "not_found")
            if "Transfer-Encoding" in self.headers:
                raise RequestRejected(411, "content_length_required")
            if not (self.headers.get("Content-Type") or "").lower().startswith("application/json"):
                raise RequestRejected(415, "json_required")
            length = self.headers.get("Content-Length")
            if length is None or not length.isdigit():
                raise RequestRejected(411, "content_length_required")
            length = int(length)
            if not 0 < length <= MAX_BODY_BYTES:
                raise RequestRejected(413, "body_too_large")
            deadline = time.monotonic() + CLIENT_IO_TIMEOUT_S
            body = bytearray()
            while len(body) < length:
                if time.monotonic() > deadline:
                    raise RequestRejected(400, "body_timeout")
                chunk = self.rfile.read1(length - len(body))
                if not chunk:
                    raise RequestRejected(400, "body_incomplete")
                body += chunk
            alive = lambda: client_connected(self.connection)  # noqa: E731
            if self.front_path:
                status, content_type, payload = gateway.front(bytes(body), self.headers, alive)
            elif gateway.served:
                status, content_type, payload = gateway.served_chat(bytes(body), self.headers, alive)
            else:
                status, content_type, payload = gateway.chat(bytes(body), alive)
            self._reply(status, content_type, payload)

        do_GET = do_POST = do_PUT = do_DELETE = do_PATCH = do_HEAD = do_OPTIONS = _dispatch

    return Handler


class _Server(http.server.ThreadingHTTPServer):
    daemon_threads = True
    request_queue_size = 16


def start_server(gateway: Gateway, port: int = 0) -> _Server:
    server = _Server(("127.0.0.1", port), make_handler(gateway))
    gateway.port = server.server_address[1]
    return server


# ---------------------------------------------------------------------------
# Ready file and CLI
# ---------------------------------------------------------------------------
def write_ready_file(path: str, data: dict) -> tuple[int, int]:
    """Create a fresh 0600 ready file atomically; fail if anything exists at path."""
    if os.path.lexists(path):
        raise FileExistsError("ready file already exists")
    temp = f"{path}.tmp-{os.getpid()}-{secrets.token_hex(4)}"
    fd = os.open(temp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
    try:
        os.write(fd, json.dumps(data).encode() + b"\n")
        os.fsync(fd)
        info = os.fstat(fd)
    finally:
        os.close(fd)
    try:
        os.link(temp, path)  # fails if path appeared meanwhile
    finally:
        os.unlink(temp)
    _fsync_dir(path)
    return info.st_dev, info.st_ino


def remove_ready_file(path: str, identity: tuple[int, int]) -> None:
    try:
        info = os.lstat(path)
        if (info.st_dev, info.st_ino) == identity:
            os.unlink(path)
    except FileNotFoundError:
        pass


def script_sha256() -> str:
    """sha256 of this relay script as it runs."""
    with open(os.path.abspath(__file__), "rb") as source:
        return hashlib.sha256(source.read()).hexdigest()


def _read_api_key(upstream: str = OPENAI) -> str:
    """The upstream's key, removed from the environment. A Claude relay
    removes both of its variables whichever one it uses."""
    if upstream == ANTHROPIC:
        primary = os.environ.pop("ANTHROPIC_API_KEY", None)
        secondary = os.environ.pop("CLAUDE_API_KEY", None)
        key, names = primary or secondary, "ANTHROPIC_API_KEY (or CLAUDE_API_KEY)"
    else:
        key, names = os.environ.pop("OPENAI_API_KEY", None), "OPENAI_API_KEY"
    if not key or not 8 <= len(key) <= 512 or not all(33 <= ord(c) <= 126 for c in key):
        raise SystemExit(names + " is missing or malformed (value not shown)")
    return key


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="QA-only budgeted loopback relay (Chat Completions in; OpenAI Responses API or Anthropic "
                    "Messages API out, chosen by --model; not a product path).")
    parser.add_argument("--ledger", required=True, help="durable JSONL budget ledger (one per run)")
    parser.add_argument("--ready-file", help="fresh path to write {base_url, token, model} (0600)")
    parser.add_argument("--model", choices=ALLOWED_MODELS,
                        help="gpt-* models use the OpenAI upstream (OPENAI_API_KEY), claude-* models the Anthropic "
                             "upstream (ANTHROPIC_API_KEY, else CLAUDE_API_KEY)")
    parser.add_argument("--budget-usd", default="9.99",
                        help=f"ledger cap in USD (default %(default)s, <= {HARD_CAP_MICROUSD // 1_000_000}); "
                             "can lower but never raise an existing ledger")
    parser.add_argument("--max-requests", type=int, default=None,
                        help=f"ledger-wide request cap (default {DEFAULT_MAX_REQUESTS}, <= {HARD_MAX_REQUESTS}; "
                             f"<= {HARD_MAX_REQUESTS_FRONT} with --messages-front, where every turn is a request)")
    parser.add_argument("--messages-front", action="store_true",
                        help="claude-* models only: also serve the Messages front (POST /v1/messages) and declare it "
                             "in the ready file, so the product sends every review call there, forwarded as built. "
                             "Needs a ledger started with this flag (a new one records the per-kind token rates).")
    parser.add_argument("--max-input-bytes", type=int, default=DEFAULT_MAX_INPUT_BYTES,
                        help=f"per-request message text cap (default %(default)s: the worker's default request "
                             f"budget plus OpenCode's messages; <= {HARD_MAX_INPUT_BYTES})")
    parser.add_argument("--max-output-tokens", type=int, default=DEFAULT_MAX_OUTPUT_TOKENS,
                        help=f"per-request output token cap, reserved in full (default %(default)s; "
                             f"<= {HARD_MAX_OUTPUT_TOKENS})")
    parser.add_argument("--effort", default=DEFAULT_EFFORT, metavar="LEVEL",
                        help="reasoning effort sent upstream for a request that names none (default "
                             "%(default)s): " + ", ".join(OPENAI_EFFORTS) + " for gpt-* models; "
                             + ", ".join(ANTHROPIC_EFFORTS) + " for claude-* models. A request that names an "
                             "effort the model takes keeps its own; every reserve records the effort sent. "
                             "The ledger header records this default and a ledger is never shared between "
                             "defaults. Output includes reasoning tokens: raise --max-output-tokens and "
                             "--upstream-deadline with it.")
    parser.add_argument("--upstream-deadline", type=float, default=UPSTREAM_DEADLINE_S, metavar="SECONDS",
                        help=f"total time one upstream call may take (default %(default)s, <= "
                             f"{MAX_UPSTREAM_DEADLINE_S:g}); keep the agent's --model-timeout at least as long")
    parser.add_argument("--port", type=int, default=0, help="loopback port (default: ephemeral)")
    parser.add_argument("--report", action="store_true", help="print the ledger report and exit")
    parser.add_argument("--clear-halt", metavar="REASON",
                        help="append an audited clear_halt record (never changes cap or charges)")
    parser.add_argument("--forbidden-phrases", metavar="FILE",
                        help="answer list from `corpus.py forbidden`; matching requests are blocked "
                             "(ledger `blocked`, no charge, never forwarded). A bad file is a usage error.")
    parser.add_argument("--allow-model-echo", action="store_true",
                        help="opt-in: do not block answer-list ids that occur in an upstream answer this "
                             "process already returned (the model's own words fed back, e.g. investigate -> "
                             "verify). Exempted ids are recorded on the request. Default: block every match.")
    parser.add_argument("--served-model", metavar="PROVIDER/MODEL",
                        help="serve a self-served model instead of --model: PROVIDER/MODEL as the OpenCode "
                             "configuration file (--served-config-file) names it. Every request is a chat "
                             "completions request that may declare the platform's tools; none is priced. "
                             "Needs --unmetered and a ledger of its own.")
    parser.add_argument("--served-config-file", metavar="FILE",
                        help="OpenCode configuration file (2.x `providers.<id>.settings` or 1.x "
                             "`provider.<id>.options`: baseURL, apiKey) holding the endpoint of the provider of "
                             "--served-model; closed to group and others (chmod 600). Read again at every call; "
                             "the key is never logged, recorded or put in the ready file.")
    parser.add_argument("--unmetered", metavar="PROVIDER",
                        help="declare that calls to the provider of --served-model cost nothing (a model served "
                             "on the operator's own machine). A provider that bills (openai, anthropic, opencode, "
                             "codeye-gateway) and its hosts are refused whatever is declared.")
    parser.add_argument("--test-upstream", metavar="URL",
                        help="dry runs only: http://127.0.0.1:PORT fake upstream instead of the pinned "
                             "endpoint, in the model's API shape. Never reads a key; needs a ledger created in "
                             "this mode.")
    return parser


def main(argv=None, *, _connection_factory=None) -> int:
    """CLI entry. _connection_factory is an in-process test hook only (no CLI/env override)."""
    args = _parser().parse_args(argv)
    if args.report or args.clear_halt is not None:
        try:
            ledger = Ledger(args.ledger, create=False)
            if args.clear_halt is not None:
                ledger.clear_halt(args.clear_halt)
            print(json.dumps(ledger.report(), indent=2, sort_keys=True))
            ledger.close()
        except LedgerError as exc:
            print("ledger error:", exc, file=sys.stderr)
            return 1
        return 0
    served = None
    if args.served_model is not None:
        if args.model or args.messages_front:
            print("--served-model serves no --model and no --messages-front", file=sys.stderr)
            return 2
        try:
            served = dict(zip(("provider", "model"), parse_served_model(args.served_model, args.unmetered)))
        except ValueError as exc:
            print("invalid --served-model:", exc, file=sys.stderr)
            return 2
        if (args.served_config_file is None) == (args.test_upstream is None):
            print("--served-model needs --served-config-file (or, for a dry run, --test-upstream)", file=sys.stderr)
            return 2
        if args.max_requests is None:
            args.max_requests = HARD_MAX_REQUESTS_FRONT
        args.model = served["model"]
    elif args.served_config_file is not None or args.unmetered is not None:
        print("--served-config-file and --unmetered belong to --served-model", file=sys.stderr)
        return 2
    if not args.ready_file or not args.model:
        print("--ready-file and --model are required to serve", file=sys.stderr)
        return 2
    try:
        # A self-served model costs nothing: its ledger has no budget to spend.
        cap = 0 if served else parse_budget(args.budget_usd)
    except ValueError as exc:
        print("invalid --budget-usd:", exc, file=sys.stderr)
        return 2
    if args.messages_front and upstream_of(args.model) != ANTHROPIC:
        print("--messages-front serves claude-* models only", file=sys.stderr)
        return 2
    if args.max_requests is not None and not 1 <= args.max_requests <= (
            HARD_MAX_REQUESTS_FRONT if args.messages_front or served else HARD_MAX_REQUESTS):
        print(f"invalid --max-requests: 1..{HARD_MAX_REQUESTS} ({HARD_MAX_REQUESTS_FRONT} with --messages-front)",
              file=sys.stderr)
        return 2
    if not 1 <= args.max_input_bytes <= HARD_MAX_INPUT_BYTES:
        print("invalid --max-input-bytes", file=sys.stderr)
        return 2
    if not 1 <= args.max_output_tokens <= HARD_MAX_OUTPUT_TOKENS:
        print("invalid --max-output-tokens", file=sys.stderr)
        return 2
    if not served and args.effort not in efforts_of(args.model):
        print(f"invalid --effort for {args.model}: choose one of " + ", ".join(efforts_of(args.model)),
              file=sys.stderr)
        return 2
    if not 0 < args.upstream_deadline <= MAX_UPSTREAM_DEADLINE_S:
        print(f"invalid --upstream-deadline: 0 < SECONDS <= {MAX_UPSTREAM_DEADLINE_S:g}", file=sys.stderr)
        return 2
    if not 0 <= args.port <= 65535:
        print("invalid --port", file=sys.stderr)
        return 2
    if os.path.lexists(args.ready_file):
        print("ready file already exists; use a fresh path", file=sys.stderr)
        return 2
    forbidden = None
    if args.forbidden_phrases is not None:
        try:
            forbidden = load_forbidden(args.forbidden_phrases)
        except ValueError as exc:
            print("invalid --forbidden-phrases:", exc, file=sys.stderr)
            return 2
        if forbidden.purpose is not None and (forbidden.purpose != FORBIDDEN_CAPTURE or args.test_upstream is None):
            print("invalid --forbidden-phrases: an envelope-capture list blocks nothing and only runs with --test-upstream",
                  file=sys.stderr)
            return 2
    if args.allow_model_echo and forbidden is None:
        print("--allow-model-echo needs --forbidden-phrases", file=sys.stderr)
        return 2
    test_port = None
    if args.test_upstream is not None:
        try:
            test_port = parse_test_upstream(args.test_upstream)
        except ValueError as exc:
            print("invalid --test-upstream:", exc, file=sys.stderr)
            return 2
        if args.port and args.port == test_port:
            print("invalid --test-upstream: same port as the relay", file=sys.stderr)
            return 2
        # Never read, keep or forward a real key in test mode.
        for name in KEY_VARIABLES:
            os.environ.pop(name, None)
        upstream = LoopbackServedUpstream(test_port) if served else LoopbackTestUpstream(test_port, args.model)
        kind = TEST_UPSTREAM_KIND
    elif served:
        # A metered provider's key must not be reachable from this process.
        for name in KEY_VARIABLES:
            os.environ.pop(name, None)
        try:
            upstream = ServedUpstream(args.served_config_file, served["provider"], _connection_factory=_connection_factory)
        except ValueError as exc:
            print("invalid --served-config-file:", exc, file=sys.stderr)
            return 2
        kind = SELF_SERVED_KIND
    else:
        kind = upstream_of(args.model)
        api_key = _read_api_key(kind)
        upstream = (AnthropicUpstream if kind == ANTHROPIC else OpenAIUpstream)(
            api_key, _connection_factory=_connection_factory)
        del api_key
    try:
        ledger = Ledger(args.ledger, cap_microusd=cap, max_requests=args.max_requests, upstream_kind=kind,
                        model=None if served else args.model, effort=None if served else args.effort,
                        messages_front=args.messages_front, served=served)
        if forbidden is not None:
            ledger.note_forbidden(forbidden, allow_model_echo=args.allow_model_echo)
    except LedgerError as exc:
        print("ledger error:", exc, file=sys.stderr)
        return 1
    gateway = Gateway(model=args.model, ledger=ledger, token=secrets.token_urlsafe(32),
                      upstream=upstream, max_input_bytes=args.max_input_bytes, forbidden=forbidden,
                      allow_model_echo=args.allow_model_echo, max_output_tokens=args.max_output_tokens,
                      effort=args.effort, upstream_deadline_s=args.upstream_deadline,
                      messages_front=args.messages_front, served_provider=served["provider"] if served else None)
    server = start_server(gateway, args.port)
    if test_port is not None and gateway.port == test_port:
        server.server_close()
        ledger.close()
        print("invalid --test-upstream: same port as the relay", file=sys.stderr)
        return 2
    stop = threading.Event()

    def _shutdown(signum, frame):
        if not stop.is_set():
            stop.set()
            threading.Thread(target=server.shutdown, daemon=True).start()

    signal.signal(signal.SIGTERM, _shutdown)
    signal.signal(signal.SIGINT, _shutdown)
    identity = None
    try:
        identity = write_ready_file(args.ready_file, {
            "base_url": f"http://127.0.0.1:{gateway.port}/v1",
            "token": gateway.token.decode(), "model": args.model, "pid": os.getpid(),
            # The evaluation runner checks its settings against these limits.
            "max_output_tokens": args.max_output_tokens, "max_input_bytes": args.max_input_bytes,
            "upstream_deadline_s": args.upstream_deadline,
            # The evaluation runner's arm check compares these across arms.
            "script_sha256": script_sha256(),
            # With --messages-front the relay serves the Messages front at
            # the same base URL and the product sends every review call
            # there, as it built it.
            **({"tool_round_trips": "messages", "token_rates_sha256": token_rates_digest(args.model)}
               if args.messages_front else {}),
            # A self-served relay: every request is a chat completions request that may declare the
            # platform's tools, and none is priced. The endpoint and the key are not named here.
            **({"tool_round_trips": SERVED_TOOL_ROUND_TRIPS,
                "served": {"provider": served["provider"], "model": served["model"], "unmetered": True}}
               if served else {})})
        report = ledger.report()
        gateway.log({"event": "ready", "port": gateway.port, "model": args.model,
                     "cap_microusd": report["cap_microusd"],
                     "charged_microusd_total": report["charged_microusd_total"],
                     "halted": report["halted"], "upstream": kind,
                     "effort": args.effort, "max_output_tokens": args.max_output_tokens,
                     "upstream_deadline_s": args.upstream_deadline,
                     "forbidden_sha256": forbidden.sha256 if forbidden else None,
                     "allow_model_echo": args.allow_model_echo})
        server.serve_forever(poll_interval=0.2)
    except FileExistsError:
        print("ready file already exists; use a fresh path", file=sys.stderr)
        return 2
    finally:
        server.server_close()
        if identity is not None:
            remove_ready_file(args.ready_file, identity)
        # Let an in-flight upstream call settle before closing the ledger. If it
        # cannot, its reservation stays pending and is charged in full.
        if not gateway.in_flight.acquire(timeout=gateway.upstream_deadline_s + 10):
            gateway.log({"event": "shutdown_with_pending_request"})
        ledger.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())

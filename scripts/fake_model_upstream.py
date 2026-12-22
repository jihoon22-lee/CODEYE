#!/usr/bin/env python3
"""Dry-run double: a loopback-only fake of the OpenAI Responses and Anthropic Messages endpoints.

It exists so the evaluation runner, OpenCode and the budget relay can be run end
to end without a model or a key. It is NOT a model: every reply is a fixed
placeholder derived from the request structure (role name, evidence ids), never
from labels, and results produced through it carry no quality information. The
relay reaches it only through `model_budget_relay.py --test-upstream
http://127.0.0.1:PORT`.

`POST /v1/responses` answers in the Responses shape and `POST /v1/messages` in
the Messages shape (a `thinking` block with empty text and a signature unique
to the call, as a model with the thinking display omitted streams it, then
the `text` block, stop reason `end_turn`, and `usage.output_tokens_details.thinking_tokens`
as the real API reports it, on the final `message_delta` when streaming); both give the same scripted answer
to the same request. A request with `"stream": true` gets the same answer as
server-sent events of its shape (the Messages stream carries every block in
order, the thinking block's signature as a `signature_delta`), which is what
OpenCode's OpenAI and Anthropic providers ask for.
A Messages request that marks a cache breakpoint (`cache_control` on a tool,
system or content block, or at the top level) is answered with cache usage:
the longest prefix an earlier request wrote at a breakpoint, within 20 blocks
before a breakpoint of this one, counts as `cache_read_input_tokens`, the rest up to the last breakpoint as
`cache_creation_input_tokens`, what follows as `input_tokens`, all at four
bytes a token of the blocks' canonical JSON. A request without one keeps the
usage it had (no cache tokens).
`POST /v1/chat/completions` (also `/chat/completions`) stands in for a self-served
OpenAI-compatible server: the reply carries `reasoning_content`, a tool call is
`tool_calls` with `finish_reason: "tool_calls"` (the step is the number of `tool`
messages the request holds), a stream ends with `data: [DONE]`, and a client whose
`User-Agent` starts with `python` is answered 403. `--mode unavailable` answers
every API 503, as a server in maintenance does.
`--dump` writes each payload as received, and its request headers beside it
(`NNNN.headers`, without the credential headers); `payload_messages` reads
the messages of either shape. Replies satisfy the relay's settlement rules (model
`<requested>-fake`, `service_tier: default` on Responses, usage within the
request bounds) and the CODEYE review
output contract: `workspace_proof` is copied from the attached identity file and
only evidence ids present in `<review-input>` are cited. A code or test excerpt
longer than the citation limit is cited as a line range inside it
(`ev_…:START-END`), and a candidate states a mechanism.

The documents role states one contract for each of the first three input
documents, in-source API documentation (Javadoc, docstring, rustdoc) first.
The whole-run investigate compares every input contract: an in-source document
is compared on one line of the documented declaration's body, cited as a range
of the code excerpt holding it; another contract on the first code excerpt in
its scope, cited as candidates are. An even-numbered contract with a code
excerpt longer than the citation limit in its scope cites that excerpt without
a range, which the product rejects; the same answer after the format repair
stands for the whole excerpt (`citation_range_unspecified`).

`--shape-errors RATE` (0 to 1, default 0: replies unchanged) makes a share of
the items carry a fault of form on every call, the format repair included, so
the product's repair-then-resolve path runs: a verdict cites the long excerpt
holding its candidate's range without a range (`citation_range_missing`), a
candidate, document contract or environment note repeats an ID, an
interpretation limit repeats its observation ID, a triage answer for a
problem or harmless group repeats its citation and one for an unclear group
names a classification that does not exist (`triage_classification_invalid`,
the group is left out). `--integrity-errors RATE` makes a share of the
verdicts cite an evidence ID the request did not hold (`evidence_id_unknown`),
which the product keeps rejecting: the candidate is quarantined and the
verify task ends incomplete. In a triage answer the chosen group cites such
an ID (problem or harmless; the group is rejected) and the answer adds an
entry for a group the request did not offer (`triage_group_unknown`).

`--mode capped` answers every request as a model that used its whole output
cap: the output usage is the request's cap, the text stops halfway, and the
reply ends with the provider's cap stop (Messages `stop_reason: max_tokens`,
Responses `status: incomplete` with `incomplete_details.reason:
max_output_tokens` and a `response.incomplete` stream event). It shows what
OpenCode and the product make of a call cut at its output cap.

The investigate role also raises a candidate about the first excerpt on a
path that is not shipped code (the request's `path_class`), beside its candidate
about shipped code: the product does not send it to verification and the report
counts it instead of listing it. The triage role classifies the offered
diagnostic groups in turn as problem, harmless and unclear, citing each group's
first context excerpt (as a range when it is longer than the citation limit).
An unclear answer names what is missing (`missing`); a harmless group of two or
more diagnostics is answered part by part (the first diagnostic harmless, the
others unclear). `--shape-errors` also makes a share of the unclear answers name
a function the request holds as the missing definition
(`triage_unclear_input_present`, the answer stands with a limitation) and of the
part answers list a diagnostic twice (`triage_diagnostics_invalid`, the valid part
stands and the rest is not triaged). The choice of an item depends
on its role, the snapshot digest and the item (candidate ID or position), not
on the repair block, so the repair of an item gets the same fault.

Modes: `normal` (small usage), `expensive` (usage at the relay's bounds, to
exhaust a small ledger cap quickly), `fail` (HTTP 500, charged in full by the relay),
`unauthorized` (HTTP 401, which OpenCode does not retry: a fast failing probe). Error
bodies take the shape of the endpoint asked (`{"type": "error", "error": {...}}` on
Messages).
A request with `"stream": true` (OpenCode's OpenAI provider called directly, without
the relay) gets the same reply as a Responses event stream; its `input` content
may be a list of `input_text` parts.
`--tls-cert CERT --tls-key KEY` serves HTTPS (an internal endpoint behind a private
CA, docs/OPERATIONS.md#운영자-ca); the key and certificate are the caller's test files.
`--delay-seconds N` answers each request N seconds late, to see a slow model through the
relay (which sends its headers only once the answer is complete) and OpenCode's waits.
`--delay-jitter J --seed S` adds to that a delay between 0 and J seconds drawn from the
seed and the request's review input, so concurrent requests (codeye agent
--review-parallel) end in a seeded order other than the order they arrived in. Requests
are answered concurrently, each on its own thread; the stop line reports the most
requests in flight at once (`peak_in_flight`).
With the review comparison candidates on (docs/REVIEW.md#조사-분리와-보충-후보) the
whole-run investigation is several exchanges, told apart by their output contracts
(`purpose_of`): the defect exchange answers candidates without comparisons, the
comparison exchange first with `contract_comparisons` of the wrong shape (an
object), which the product rejects, and after the repair with only the
comparisons, and the second defect exchange (its
input lists `already_reported`) first answers a candidate that repeats an
evidence ID, which the product rejects, and after the format repair a candidate
on the first line of the first code excerpt as a range of its own and, when the
request holds a second code excerpt, a new candidate on it. The defect exchange
of a split investigation cites that same line as a range of its own, so with
the split on the product drops the repeated candidate as a duplicate (its
narrowed-line rule); without the split the first exchange cites the whole
excerpt, which that rule does not compare, and the candidate is kept.
`--echo-text TEXT` appends an operator-chosen text to every investigate candidate
title, to see whether a model's own words reach the verify request (the relay's
`--allow-model-echo` path). The text comes from the operator, never from labels.
`--tools PLAN` answers a request that offers tools (`tools` in the payload: the
read-only exploration of docs/REVIEW.md#모델-직접-읽기) with scripted tool
calls before the answer; a request that offers none is answered as without it.
The step of a request is the number of tool results it already carries
(`function_call_output` items of a Responses payload, `tool_result` blocks of a
Messages payload). PLAN is `explore` (list the files, read lines 1-20 of the
first listed path, search the first word of length four or more of that read,
then answer), `endless` (read lines 1-5 of the first excerpt's path on every
step and never answer: a caller the platform's cap has to stop), `foreign`
(call the tool `read`, which is no platform tool, then answer) or a path to a
JSON file read at every request: `{"steps": [{"name": TOOL, "arguments": {...}},
...], "final": "served" | "unserved" | "none"}`. The answer of a plan is the
usual answer of its role whose first candidate cites a line range the tool
results served (`served`: the first served evidence id with its own range;
`unserved`: the same id with lines after its range, which the platform
rejects; `none`: unchanged). A tool call is streamed as the provider streams
one (`function_call` output item; `tool_use` content block with stop reason
`tool_use`).
`--leads` (or `--leads=qualified`) makes an investigation with a candidate whose
request offers leads (`scope.lead_limit`, docs/REVIEW.md#단서-후속-조사) name up to
that many: one per qualified call (`pkg.Name(`) on a sent code line whose name no
sent excerpt declares, each for its first candidate. `--leads=project` chooses
leads the way the lead contract asks a model to: any call on a sent code line,
qualified or not (`Name(`, `pkg.Name(`, `recv.Name(`), whose name no sent
excerpt declares, leaving out the builtins, keywords and standard namespaces of
Go, Java, Python, JS/TS, C/C++ and Rust in a small fixed list (`NOT_PROJECT`),
constructor calls (`new Name(`), comment lines and calls inside string
literals (quoted, or backtick and triple-quoted strings across lines),
up to `lead_limit`, each a `definition` lead of the first candidate. In both
modes the follow-up (role `leads`) refines that candidate from its first lead
and adds one candidate from each other lead (basis the lead). A refinement
keeps every evidence ID of the candidate and adds one citation, the first
resolved excerpt that is not partial (`partial_evidence_ids`); with no such
excerpt that lead gets no result. An added candidate cites the lead's
line and its first resolved excerpt. `--shape-errors` makes a share of the
results repeat (`lead_result_duplicate`, the repeat is dropped). Without
`--leads`, or without a candidate, the investigation names no lead.
`--stages` answers a request of a stage analysis (its prompt names the stage) as
`fake_stage_model.py` does: the next scripted tool call of that stage for the
small project of that module, then a closing sentence. Other requests are
answered as without it.

Stdlib only.
"""
from __future__ import annotations

import argparse
import hashlib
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

# OpenCode 1.x sends the attached identity file as a Read tool result ("1: <proof>") before the prompt;
# 2.x appends it to the prompt text as a file block after the review input.
PROOF = re.compile(r"^1: ([0-9a-f]{64})$", re.M)
PROOF_BLOCK = re.compile(r'^<file name="identity\.txt">\n([0-9a-f]{64})\n', re.M)
REVIEW_INPUT = re.compile(r"<review-input>\n(.*)\n</review-input>", re.S)
ROLE = re.compile(r"^Role: ([a-z]+)$", re.M)
CODE_SUFFIX = re.compile(r"\.(go|py|pyi|js|jsx|mjs|cjs|ts|tsx|mts|cts|rs|c|cc|cpp|cxx|h|hh|hpp|hxx)$")
TEXT = "Placeholder from the dry-run upstream; no model produced this text."
# The longest code or test excerpt a citation may name whole, and the longest
# cited range (record.WholeCitationLines, record.MaxCitedLines).
CITED_LINES = 80


def _evidence(node, out, ranges=None, classes=None):
    """Collect (id, kind) of every cited-able excerpt in the review input, and
    into ranges the citation of each one: its id, or its first lines as a
    range when it is longer than CITED_LINES. classes gets the path class of
    each excerpt a request names as not shipped code."""
    if isinstance(node, dict):
        ident, path = node.get("id") or node.get("evidence_id"), node.get("path")
        if isinstance(ident, str) and ident.startswith("ev_") and isinstance(path, str):
            kind = node.get("kind")
            if kind not in ("code", "document"):
                kind = "code" if CODE_SUFFIX.search(path) else "document"
            out.setdefault(ident, kind)
            if classes is not None and node.get("path_class"):
                classes[ident] = node["path_class"]
            start, end = node.get("start_line"), node.get("end_line")
            if ranges is not None and ident not in ranges:
                ranges[ident] = ident
                if (isinstance(start, int) and isinstance(end, int) and end - start + 1 > CITED_LINES
                        and node.get("origin") != "cited"):
                    ranges[ident] = f"{ident}:{start}-{start + CITED_LINES - 1}"
        for value in node.values():
            _evidence(value, out, ranges, classes)
    elif isinstance(node, list):
        for value in node:
            _evidence(value, out, ranges, classes)


def _texts(node, out):
    """Collect the numbered text of every excerpt of the request by its id."""
    if isinstance(node, dict):
        ident = node.get("id")
        if isinstance(ident, str) and ident.startswith("ev_") and isinstance(node.get("text"), str):
            out[ident] = node["text"]
        for value in node.values():
            _texts(value, out)
    elif isinstance(node, list):
        for value in node:
            _texts(value, out)


FUNCTION = re.compile(r"^\d+\| func ([A-Za-z_][A-Za-z0-9_]*)\(", re.M)
NUMBERED = re.compile(r"^(\d+)\| (.*)$")
QUALIFIED_CALL = re.compile(r"\b([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)\(")
# Qualifiers of common standard-library calls. A snapshot holds no
# definition for them, so the double names them last.
STANDARD_QUALIFIERS = frozenset((
    "atomic", "base64", "binary", "bufio", "bytes", "context", "errors", "exec", "filepath", "flag", "fmt", "fs", "hex",
    "http", "io", "json", "log", "maps", "math", "os", "path", "rand", "reflect", "regexp", "runtime", "sha256", "slices",
    "slog", "sort", "strconv", "strings", "sync", "syscall", "time", "unicode", "url", "utf8"))
DECLARATION = re.compile(r"\bfunc (?:\([^)]*\) )?([A-Za-z_][A-Za-z0-9_]*)\(")
# --leads=project: every call on a line (an optional qualifier or receiver,
# then the name), the declarations of the six languages a sent excerpt may
# hold (Go, Python, Rust and JS functions by keyword; a Java, C/C++ or JS/TS
# method or function head is a line ending in "{" whose first call-like name
# is not a keyword, with or without a type before it; a class, struct,
# interface, enum, trait or type by keyword), comment lines, string
# literals (quoted on one line, or Go/JS backtick and Python triple-quoted
# strings across lines, as SQL in a Go raw string), and the names no
# project holds.
ANY_CALL = re.compile(r"(?:\b([A-Za-z_][A-Za-z0-9_]*)\s*(?:\.|->|::)\s*)?\b([A-Za-z_][A-Za-z0-9_]*)\s*\(")
KEYWORD_DECLARATION = re.compile(r"\b(?:func(?:\s*\([^)]*\))?|def|fn|function)\s+([A-Za-z_][A-Za-z0-9_]*)")
HEAD_DECLARATION = re.compile(r"^\s*(?:[A-Za-z_][\w<>\[\],:*&.?]*\s+)+[*&]*([A-Za-z_][A-Za-z0-9_]*)\s*\([^;]*\)[^;]*\{\s*$")
# A JS/TS method head has no type before its name; its parameters hold no
# call, so a call that opens a callback block is not taken for one.
METHOD_HEAD = re.compile(r"^\s*([A-Za-z_][A-Za-z0-9_]*)\s*\([^;()]*\)\s*(?::\s*[^;{}()]*)?\{\s*$")
TYPE_DECLARATION = re.compile(r"\b(?:class|struct|interface|enum|trait|type|union)\s+([A-Za-z_][A-Za-z0-9_]*)")
COMMENT = re.compile(r"^\s*(?://|#|/\*|\*|--)")
QUOTED = re.compile(r'"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'')
FENCE = re.compile(r'"""|\'\'\'|`')
# A line opening with one of these is a statement, not a declaration head.
CONTROL = frozenset(("if", "for", "while", "switch", "catch", "return", "else", "do", "try", "case", "defer", "go", "await", "yield",
                     "throw", "new", "synchronized", "elif", "with", "assert", "match", "loop", "foreach", "using", "lock"))
NOT_PROJECT = frozenset((
    # keywords that take parentheses
    "if", "for", "while", "switch", "catch", "return", "sizeof", "typeof", "alignof", "decltype", "new", "delete", "throw", "match",
    "await", "yield", "super", "this", "self", "assert", "elif", "not", "and", "or", "in", "lambda", "with", "func", "function", "def", "fn",
    "defer", "go", "select", "case", "else", "do", "try", "synchronized", "import", "require", "loop", "where", "impl",
    "const", "var", "type", "void", "static_assert", "noexcept", "alignas", "typeid", "operator", "__attribute__",
    # Go builtins and conversions
    "append", "cap", "clear", "close", "complex", "copy", "imag", "len", "make", "max", "min", "panic", "print", "println", "real",
    "recover", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "float32", "float64",
    "complex64", "complex128", "string", "byte", "rune", "bool", "error", "any",
    # Python builtins
    "range", "str", "float", "list", "dict", "set", "tuple", "open", "isinstance", "issubclass", "type", "repr", "sorted", "reversed",
    "enumerate", "zip", "map", "filter", "sum", "abs", "all", "getattr", "setattr", "hasattr", "iter", "next", "id", "hash", "format",
    "vars", "dir", "round", "divmod", "chr", "ord", "bytes", "bytearray", "object", "property", "staticmethod", "classmethod", "input",
    # JS/TS builtins
    "parseInt", "parseFloat", "setTimeout", "setInterval", "clearTimeout", "clearInterval", "isNaN", "isFinite", "fetch", "Number",
    "String", "Boolean", "Array", "Object", "Error", "Promise", "Symbol", "Map", "Set", "Date", "RegExp", "BigInt",
    # Java, C/C++ and Rust names a project does not define
    "equals", "hashCode", "toString", "valueOf", "printf", "fprintf", "sprintf", "snprintf", "puts", "malloc", "calloc", "realloc",
    "free", "memcpy", "memmove", "memset", "memcmp", "strlen", "strcmp", "strncmp", "strcpy", "strncpy", "exit", "abort", "Some", "Ok",
    "Err", "Box", "Vec", "Option", "Result", "unwrap", "expect", "clone", "into", "collect", "to_string", "as_str", "push", "iter_mut",
))
# Qualifiers of standard or runtime namespaces (and the Go ones above).
STANDARD_NAMESPACES = STANDARD_QUALIFIERS | frozenset((
    "console", "Math", "JSON", "Object", "Array", "Promise", "Number", "String", "Reflect", "process", "Buffer", "window", "document",
    "System", "Integer", "Long", "Double", "Arrays", "Collections", "Objects", "List", "Set", "Map", "Optional", "Stream", "Files",
    "Paths", "Thread", "sys", "re", "logging", "itertools", "functools", "collections", "subprocess", "shutil", "std", "Vec", "Box"))


def _leads(review_input, limit: int) -> list[dict]:
    """Leads of an investigation that offers them, all for its first
    candidate: one per qualified call on a sent code line whose name no sent
    excerpt declares. Calls whose qualifier names a directory of a sent path
    (a package of the project) come first and calls of standard-library
    qualifiers last."""
    scope = review_input.get("scope") if isinstance(review_input, dict) else None
    excerpts = [e for e in (scope or {}).get("excerpts") or [] if isinstance(e, dict) and e.get("kind") == "code"
                and isinstance(e.get("id"), str) and isinstance(e.get("text"), str)]
    declared = {m for e in excerpts for line in e["text"].split("\n") for m in DECLARATION.findall(line)}
    dirs = {d for e in excerpts if isinstance(e.get("path"), str) for d in e["path"].split("/")[:-1]}
    calls = []
    for e in excerpts:
        for line in e["text"].split("\n"):
            numbered = NUMBERED.match(line)
            if not numbered or DECLARATION.search(numbered.group(2)):
                continue
            for qualifier, name in QUALIFIED_CALL.findall(numbered.group(2)):
                if name not in declared:
                    rank = 0 if qualifier in dirs else 2 if qualifier in STANDARD_QUALIFIERS else 1
                    calls.append((rank, name, f"{e['id']}:{numbered.group(1)}-{numbered.group(1)}"))
    out: list[dict] = []
    for _, name, ref in sorted(calls, key=lambda c: c[0]):
        if len(out) == limit:
            break
        if not any(x["symbol"] == name for x in out):
            out.append({"need": "definition", "evidence_id": ref, "symbol": name, "suspicion": TEXT, "candidate": 1})
    return out


def _code_lines(text: str):
    """(line number, code) for the numbered lines of an excerpt, comment
    lines left out and string literals blanked: quoted strings on a line,
    and backtick and triple-quoted strings that span lines."""
    fence = None
    for line in text.split("\n"):
        numbered = NUMBERED.match(line)
        if not numbered:
            continue
        body, code = numbered.group(2), ""
        if not fence and COMMENT.match(body):
            continue
        while body:
            if fence:
                end = body.find(fence)
                if end < 0:
                    break
                body, fence, code = body[end + len(fence):], None, code + '""'
                continue
            m = FENCE.search(body)
            if not m:
                code += body
                break
            code, fence, body = code + body[:m.start()], m.group(0), body[m.end():]
        yield numbered.group(1), QUOTED.sub('""', code)


def _project_leads(review_input, limit: int) -> list[dict]:
    """Leads of --leads=project, all for the first candidate: one per call
    on a sent code line, qualified or not, whose name no sent excerpt
    declares and that is no builtin, keyword or standard namespace call.
    Calls whose qualifier names a directory of a sent path come first, then
    unqualified calls, then calls on another receiver."""
    scope = review_input.get("scope") if isinstance(review_input, dict) else None
    excerpts = [e for e in (scope or {}).get("excerpts") or [] if isinstance(e, dict) and e.get("kind") == "code"
                and isinstance(e.get("id"), str) and isinstance(e.get("text"), str)]
    declared = set()
    for e in excerpts:
        for line in e["text"].split("\n"):
            numbered = NUMBERED.match(line)
            body = numbered.group(2) if numbered else line
            declared.update(KEYWORD_DECLARATION.findall(body))
            declared.update(TYPE_DECLARATION.findall(body))
            head = HEAD_DECLARATION.match(body) or METHOD_HEAD.match(body)
            if head and body.split()[0] not in CONTROL and head.group(1) not in CONTROL:
                declared.add(head.group(1))
    dirs = {d for e in excerpts if isinstance(e.get("path"), str) for d in e["path"].split("/")[:-1]}
    calls = []
    for e in excerpts:
        for number, body in _code_lines(e["text"]):
            for m in ANY_CALL.finditer(body):
                qualifier, name = m.group(1) or "", m.group(2)
                # A constructor call, new Name(), names a type, not a function.
                if name in declared or name in NOT_PROJECT or qualifier in STANDARD_NAMESPACES or re.search(r"\bnew\s+$", body[:m.start()]):
                    continue
                rank = 1 if not qualifier else 0 if qualifier in dirs else 2
                calls.append((rank, name, f"{e['id']}:{number}-{number}"))
    out: list[dict] = []
    for _, name, ref in sorted(calls, key=lambda c: c[0]):
        if len(out) == limit:
            break
        if not any(x["symbol"] == name for x in out):
            out.append({"need": "definition", "evidence_id": ref, "symbol": name, "suspicion": TEXT, "candidate": 1})
    return out


def _candidates(node, out):
    if isinstance(node, dict):
        for key, value in node.items():
            if key == "candidates" and isinstance(value, list):
                for c in value:
                    if isinstance(c, dict) and isinstance(c.get("id"), str):
                        refs = c.get("evidence_ids") or c.get("evidence") or []
                        out.append((c["id"], [r for r in refs if isinstance(r, str)]))
            else:
                _candidates(value, out)
    elif isinstance(node, list):
        for value in node:
            _candidates(value, out)


def _pick(rate: float, role: str, review_input, item) -> bool:
    """Whether the item gets an injected fault: a deterministic share rate of
    the items, keyed by role, snapshot digest and item."""
    if rate <= 0:
        return False
    snapshot = ""
    if isinstance(review_input, dict):
        scope = review_input.get("scope")
        snapshot = str((scope if isinstance(scope, dict) else review_input).get("snapshot_manifest_digest", ""))
    digest = hashlib.sha256(f"{role}\x00{snapshot}\x00{item}".encode()).digest()
    return int.from_bytes(digest[:8], "big") < rate * 2**64


def _holder(review_input, ident: str) -> str | None:
    """The id of a code excerpt longer than CITED_LINES that the request sends
    and that holds the excerpt ident's lines: citing it alone is the fault
    citation_range_missing."""
    excerpts = []
    scope = review_input.get("scope") if isinstance(review_input, dict) else None
    if isinstance(scope, dict):
        excerpts = [e for e in scope.get("excerpts") or [] if isinstance(e, dict)]
    inner = next((e for e in excerpts if e.get("id") == ident), None)
    if inner is None:
        return None
    for e in excerpts:
        if (e.get("id") != ident and e.get("path") == inner.get("path") and e.get("origin") != "cited"
                and isinstance(e.get("start_line"), int) and isinstance(e.get("end_line"), int)
                and e["end_line"] - e["start_line"] + 1 > CITED_LINES
                and e["start_line"] <= inner.get("start_line", 0) and inner.get("end_line", 0) <= e["end_line"]):
            return e["id"]
    return None


def _under(path: str, scope: str) -> bool:
    return scope in (".", "") or path == scope or path.startswith(scope.rstrip("/") + "/")


def _body_line(doc: dict, lines: dict[int, str]) -> int | None:
    """One line of the declaration an in-source document describes: the line
    after a docstring, else the first line after the opening brace of the
    first declaration below the comment."""
    end = doc.get("end_line")
    if not isinstance(end, int):
        return None
    if str(doc.get("path", "")).endswith((".py", ".pyi")):
        return end + 1 if end + 1 in lines else None
    n = end + 1
    while n in lines and "{" not in lines[n]:
        n += 1
    if n not in lines:
        return None
    rest = lines[n].split("{", 1)[1].strip()
    if rest and rest != "}":
        return n
    return n + 1 if n + 1 in lines else None


def _comparisons(data: dict) -> list[dict]:
    """One comparison per input contract (see the module docstring)."""
    scope = data.get("scope") if isinstance(data.get("scope"), dict) else {}
    excerpts = [e for e in scope.get("excerpts") or [] if isinstance(e, dict) and isinstance(e.get("id"), str)
                and isinstance(e.get("path"), str) and isinstance(e.get("start_line"), int) and isinstance(e.get("end_line"), int)]
    code = [e for e in excerpts if e.get("kind") == "code"]
    text: dict[str, dict[int, str]] = {}
    for e in excerpts:
        if isinstance(e.get("text"), str):
            for n, line in enumerate(e["text"].split("\n")):
                text.setdefault(e["path"], {}).setdefault(e["start_line"] + n, line)
    documents = data.get("documents") if isinstance(data.get("documents"), dict) else {}
    in_source = {d["id"]: d for d in documents.get("evidence") or [] if isinstance(d, dict) and isinstance(d.get("id"), str)
                 and (d.get("directive_path") or str(d.get("path", "")).endswith(".java"))}
    out = []
    for index, contract in enumerate((documents.get("contracts") or [])[:6], start=1):
        if not isinstance(contract, dict) or not isinstance(contract.get("applies_to"), str):
            continue
        applies, refs = contract["applies_to"], [r for r in contract.get("evidence_ids") or [] if isinstance(r, str)]
        cite = None
        doc = next((in_source[r] for r in refs if r in in_source), None)
        if doc is not None:
            line = _body_line(doc, text.get(doc.get("path"), {}))
            holder = next((e for e in code if line is not None and e["path"] == doc.get("path") and _under(e["path"], applies)
                           and e["start_line"] <= line <= e["end_line"]), None)
            if holder is not None:
                cite = f"{holder['id']}:{line}-{line}"
        else:
            scoped = [e for e in code if _under(e["path"], applies) and e.get("origin") != "cited"]
            long = [e for e in scoped if e["end_line"] - e["start_line"] + 1 > CITED_LINES]
            if index % 2 == 0 and long:
                cite = long[0]["id"]  # rejected: a long excerpt needs a range
            elif scoped:
                e = scoped[0]
                cite = e["id"] if e["end_line"] - e["start_line"] + 1 <= CITED_LINES else \
                    f"{e['id']}:{e['start_line']}-{e['start_line'] + CITED_LINES - 1}"
        out.append({"contract_index": index, "applies_to": applies, "status": "match" if cite else "unknown",
                    "reason": TEXT, "document_evidence_ids": refs, "code_evidence_ids": [cite] if cite else []})
    return out


# The output contracts of the whole-run investigation's exchanges with the comparison candidates
# on (internal/worker/review/investigation_passes.go): a phrase each holds and no other does.
PURPOSE_MARKERS = (("defects", "Return no contract_comparisons: a later request of this task compares"),
                   ("contract_comparisons", "Return no candidates, strengths or leads: an earlier request of this task"),
                   ("defect_perspectives", "each a defect already_reported does not list"))


def _one_line(data: dict, cite: str) -> str:
    """The citation of the first line of the excerpt cite names, as a range of its own (a narrowed
    citation the product's duplicate rule compares); a range is kept as it is."""
    if ":" in cite:
        return cite
    scope = data.get("scope") if isinstance(data.get("scope"), dict) else {}
    for e in scope.get("excerpts") or []:
        if isinstance(e, dict) and e.get("id") == cite and isinstance(e.get("start_line"), int):
            return f"{cite}:{e['start_line']}-{e['start_line']}"
    return cite


def purpose_of(payload: dict) -> str:
    """The investigation exchange a request is (PURPOSE_MARKERS), or "" for any other request. Only
    the instructions count: a reviewed source in <review-input> may hold the phrases."""
    text = REVIEW_INPUT.sub("", "\n".join(m["content"] for m in payload_messages(payload)))
    return next((name for name, marker in PURPOSE_MARKERS if marker in text), "")


def result_for(role: str, review_input, echo: str | None = None, shape: float = 0.0, integrity: float = 0.0, leads: bool | str = False,
               purpose: str = "") -> dict:
    """The double's answer to one role request. leads is the --leads mode:
    "qualified" (or True), "project", or off (False, None, ""). purpose is the
    investigation exchange (purpose_of)."""
    evidence: dict[str, str] = {}
    cited: dict[str, str] = {}
    classes: dict[str, str] = {}
    _evidence(review_input, evidence, cited, classes)
    code = [cited[i] for i, k in evidence.items() if k == "code" and i not in classes] or [cited[i] for i, k in evidence.items() if k == "code"]
    aside = [cited[i] for i, k in evidence.items() if k == "code" and i in classes]
    title = "Placeholder candidate (dry run)" + (": " + echo if echo else "")
    candidate = {"title": title, "condition": TEXT, "mechanism": TEXT, "impact": TEXT,
                 "improvement": TEXT, "counterpoint": TEXT, "evidence_ids": code[:1]}
    if role == "probe":  # codeye model probe: {"a": int, "b": int} -> {"sum": a + b}
        data = review_input if isinstance(review_input, dict) else {}
        a, b = data.get("a"), data.get("b")
        return {"sum": a + b} if isinstance(a, int) and isinstance(b, int) else {}
    if role == "investigate" and purpose == "contract_comparisons":
        data = review_input if isinstance(review_input, dict) else {}
        if "repair" not in data:
            return {"contract_comparisons": {}}  # output_schema_invalid: the product asks for a repair
        return {"contract_comparisons": _comparisons(data)}
    if role == "investigate" and purpose == "defect_perspectives":
        data = review_input if isinstance(review_input, dict) else {}
        if not code:
            return {"candidates": []}
        if "repair" not in data:
            return {"candidates": [dict(candidate, title="Placeholder perspective candidate (dry run)", evidence_ids=code[:1] * 2)]}
        out = [dict(candidate, title="Placeholder perspective candidate on reported lines (dry run)", evidence_ids=[_one_line(data, code[0])])]
        if len(code) > 1:
            out.append(dict(candidate, title="Placeholder perspective candidate (dry run)", evidence_ids=code[1:2]))
        return {"candidates": out}
    if role == "investigate":
        data = review_input if isinstance(review_input, dict) else {}
        if code and purpose == "defects":
            # The split's defect exchange cites one line as a range of its own, which the second
            # defect exchange then repeats: a duplicate under the product's narrowed-line rule.
            candidate["evidence_ids"] = [_one_line(data, code[0])]
        if code and _pick(shape, role, review_input, 0):
            candidate["evidence_ids"] = code[:1] * 2  # evidence_id_duplicate
        out = {"candidates": [candidate] if code else []}
        if code and aside and code[0] not in aside:  # a candidate about a test or example: not verified
            out["candidates"].append(dict(candidate, title="Placeholder candidate about a test path (dry run)", evidence_ids=aside[:1]))
        if isinstance(data.get("scope"), dict) and data["scope"].get("whole_run") is True and purpose != "defects":
            comparisons = _comparisons(data)
            if comparisons:
                out["contract_comparisons"] = comparisons
        limit = data["scope"].get("lead_limit") if isinstance(data.get("scope"), dict) else None
        if leads and isinstance(limit, int) and limit > 0 and out["candidates"]:
            named = _project_leads(data, limit) if leads == "project" else _leads(data, limit)
            if named:
                out["leads"] = named
        return out
    if role == "leads":
        data = review_input if isinstance(review_input, dict) else {}
        results, bases = [], set()
        originals = {c["id"]: [i for i in c.get("evidence_ids") or [] if isinstance(i, str)]
                     for c in data.get("candidates") or [] if isinstance(c, dict) and isinstance(c.get("id"), str)}
        for lead in data.get("leads") or []:
            if not isinstance(lead, dict) or not isinstance(lead.get("id"), str) or not isinstance(lead.get("evidence_id"), str):
                continue
            # The first lead of a candidate refines it; any other lead adds.
            basis = lead.get("candidate_id")
            if not isinstance(basis, str) or basis in bases:
                basis = lead["id"]
            ids = [i for i in lead.get("resolved_evidence_ids") or [] if isinstance(i, str)]
            partial = set(i for i in lead.get("partial_evidence_ids") or [] if isinstance(i, str))
            if basis in bases or not ids:
                continue
            line = cited.get(lead["evidence_id"], lead["evidence_id"])
            if basis == lead["id"]:
                evidence = [line, cited.get(ids[0], ids[0])]
            else:
                # A refinement keeps the candidate's citations and adds one
                # line of a whole resolved excerpt; without one this lead gets
                # no result.
                whole = [i for i in ids if i not in partial]
                if not whole:
                    continue
                kept = originals.get(basis, [])
                new = cited.get(whole[0], whole[0])
                if new in kept:
                    continue
                evidence = kept + [new]
            # The basis is used once a result is emitted: a candidate whose
            # first lead gave none is refined from its next.
            bases.add(basis)
            result = dict(candidate, title="Placeholder candidate after a lead (dry run)", basis=basis,
                          disposition="added" if basis == lead["id"] else "refined", evidence_ids=evidence)
            results.append(result)
            if _pick(shape, role, review_input, basis):
                results.append(dict(result))  # lead_result_duplicate
        return {"results": results}
    if role == "verify":
        found: list[tuple[str, list[str]]] = []
        _candidates(review_input, found)
        out = []
        for ident, refs in found:
            cite = refs[:1]
            if cite and _pick(integrity, role + ".integrity", review_input, ident):
                cite = ["ev_" + "0" * 24]  # evidence_id_unknown
            elif cite and _pick(shape, role, review_input, ident):
                holder = _holder(review_input, cite[0])
                cite = [holder] if holder else cite * 2  # citation_range_missing, else evidence_id_duplicate
            out.append({"candidate_id": ident, "verdict": "supported", "category": "correctness", "severity": "low",
                        "severity_reason": TEXT, "impact": TEXT, "valid_conditions": [TEXT], "invalid_conditions": [],
                        "supporting_evidence_ids": cite, "counterevidence_ids": [], "unresolved_assumptions": [],
                        "next_verification": [TEXT]})
        return {"verifications": out}
    if role == "documents":
        data = review_input if isinstance(review_input, dict) else {}
        docs = [d for d in data.get("documents") or [] if isinstance(d, dict)
                and isinstance(d.get("evidence_id"), str) and isinstance(d.get("applies_to"), str)]
        docs.sort(key=lambda d: not (d.get("public_api") or d.get("directive_path")))
        contracts = [{"statement": TEXT, "applies_to": d["applies_to"], "evidence_ids": [d["evidence_id"]]} for d in docs[:3]]
        for index, contract in enumerate(contracts):
            if _pick(shape, role, review_input, index):
                contract["evidence_ids"] = contract["evidence_ids"] * 2  # evidence_id_duplicate
        return {"contracts": contracts, "conflicts": [], "questions": [], "instruction_notes": []}
    if role == "environment":  # one note per gap module, citing that module's requirements
        data = review_input if isinstance(review_input, dict) else {}
        reqs = [r for r in data.get("requirements") or [] if isinstance(r, dict)]
        notes = []
        for module in data.get("gap_modules") or []:
            own = [r for r in reqs if r.get("module") == module]
            repeat = 2 if _pick(shape, role, review_input, module) else 1  # requirement_id_duplicate
            notes.append({"module": module, "requirement_ids": [r.get("id") for r in own if r.get("id")] * repeat,
                          "evidence_ids": sorted({r.get("evidence_id") for r in own if r.get("evidence_id")}),
                          "affected_checks": TEXT, "still_checkable": TEXT, "needed_observation": TEXT})
        return {"notes": notes}
    if role == "triage":
        data = review_input if isinstance(review_input, dict) else {}
        groups = [g for g in data.get("groups") or [] if isinstance(g, dict) and isinstance(g.get("id"), str)]
        out, unknown = [], False
        texts: dict[str, str] = {}
        _texts(review_input, texts)
        for index, g in enumerate(groups):
            context = [cited.get(i, i) for i in g.get("context_evidence_ids") or [] if isinstance(i, str)]
            kind = ("problem", "harmless", "unclear")[index % 3]
            answer = {"group_id": g["id"], "classification": kind, "reason": TEXT}
            if kind == "problem":
                answer.update(title="Placeholder triage problem (dry run)", condition=TEXT, mechanism=TEXT, impact=TEXT, improvement=TEXT)
            if kind != "unclear":
                answer["evidence_ids"] = context[:1]
            else:
                answer["missing"] = [{"kind": "other", "name": ""}]
            count = g.get("diagnostics") if isinstance(g.get("diagnostics"), int) else 0
            parts = kind == "harmless" and count >= 2
            if kind != "unclear" and _pick(integrity, role + ".integrity", review_input, g["id"]):
                answer["evidence_ids"] = ["ev_" + "0" * 24]  # evidence_id_unknown
                unknown = True
            elif _pick(shape, role, review_input, g["id"]):
                functions = FUNCTION.findall(texts.get((g.get("context_evidence_ids") or [""])[0], ""))
                if kind == "unclear" and functions and (index // 3) % 2 == 1:
                    answer["missing"] = [{"kind": "definition", "name": functions[0]}]  # triage_unclear_input_present
                elif kind == "unclear":
                    answer["classification"] = "maybe"  # triage_classification_invalid
                elif not parts:
                    answer["evidence_ids"] = context[:1] * 2  # evidence_id_duplicate
            if parts:
                # A group answered part by part: the first diagnostic is
                # harmless, the others unclear.
                rest = list(range(2, count + 1))
                if _pick(shape, role, review_input, g["id"]):
                    rest = [1] + rest  # triage_diagnostics_invalid
                answer["positions"] = [1]
                out.append(answer)
                answer = {"group_id": g["id"], "classification": "unclear", "reason": TEXT, "positions": rest,
                          "missing": [{"kind": "other", "name": ""}]}
            out.append(answer)
        if unknown:
            out.append({"group_id": "g65", "classification": "unclear", "reason": TEXT})  # triage_group_unknown
        return {"triage": out}
    if role == "interpret":  # at least one item; a limit for the first observation
        data = review_input if isinstance(review_input, dict) else {}
        ids = [o.get("id") for o in data.get("observations") or [] if isinstance(o, dict) and o.get("id")]
        repeat = 2 if _pick(shape, role, review_input, 0) else 1  # observation_id_duplicate
        return {"hypotheses": [], "limits": [{"observation_ids": ids[:1] * repeat, "statement": TEXT}] if ids else []}
    return {}


def content_text(content) -> str:
    """The text of a message: a string (the relay's rebuilt payload) or the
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


def read_prompt(payload: dict) -> tuple[str, object, str]:
    """(role, review input, workspace proof) of a Responses or Messages payload."""
    texts = [m["content"] for m in payload_messages(payload) if m["role"] == "user"]
    prompt = next((t for t in texts if ROLE.search(t)), "")
    found = ROLE.search(prompt)
    role = found.group(1) if found else "unknown"
    match = REVIEW_INPUT.search(prompt)
    review_input = None
    if match:
        try:
            review_input = json.loads(match.group(1))
        except ValueError:
            review_input = None
    head = prompt[:found.start()] if found else prompt
    proofs = PROOF.findall(head)
    if not proofs and match:
        # Only after the review input: the input itself may quote such a block.
        proofs = PROOF_BLOCK.findall(prompt[match.end():])
    return role, review_input, proofs[-1] if proofs else ""


def reply_text(payload: dict, echo: str | None = None, shape: float = 0.0, integrity: float = 0.0, leads: bool | str = False) -> tuple[str, str]:
    """Return (role, assistant text) for a Responses or Messages payload."""
    role, review_input, proof = read_prompt(payload)
    return role, json.dumps({"workspace_proof": proof, "result": result_for(role, review_input, echo, shape, integrity, leads,
                                                                            purpose_of(payload))},
                            ensure_ascii=False)


TOOL_PRESETS = ("explore", "endless", "foreign")
# Blocks a cache breakpoint looks back for an earlier entry (the API's
# lookback window).
CACHE_LOOKBACK = 20
# Request headers a dump never keeps: the key and the relay token.
CREDENTIAL_HEADERS = frozenset({"authorization", "x-api-key", "api-key", "cookie", "proxy-authorization"})
# A served range in a tool result: "evidence_id: ev_…" and "lines: START-END".
SERVED_ID = re.compile(r"evidence_id: (ev_[0-9a-f]{24})\nlines: (\d+)-(\d+)")
LISTED_PATH = re.compile(r"^([^\s(]\S*)$", re.M)
WORD = re.compile(r"[A-Za-z_][A-Za-z0-9_]{3,}")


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


def load_plan(plan: str) -> dict:
    """The steps of a preset, or of a plan file read now (so a test can
    rewrite it between calls)."""
    if plan in TOOL_PRESETS:
        return {"preset": plan}
    data = json.loads(Path(plan).read_text())
    if not isinstance(data, dict) or not isinstance(data.get("steps"), list):
        raise ValueError("a tool plan has steps")
    return data


def _first_excerpt_path(review_input) -> str:
    paths = []

    def walk(node):
        if isinstance(node, dict):
            if isinstance(node.get("path"), str) and isinstance(node.get("id"), str) and node["id"].startswith("ev_"):
                paths.append(node["path"])
            for v in node.values():
                walk(v)
        elif isinstance(node, list):
            for v in node:
                walk(v)
    walk(review_input)
    return paths[0] if paths else "README.md"


def next_tool_call(plan: dict, step: int, results: list[str], review_input) -> dict | None:
    """The tool call of this step, or None for the answer."""
    preset = plan.get("preset")
    if preset == "endless":
        return {"name": "codeye_read_source", "arguments": {"path": _first_excerpt_path(review_input), "start_line": 1, "end_line": 5}}
    if preset == "foreign":
        return {"name": "read", "arguments": {"filePath": "/etc/hostname"}} if step == 0 else None
    if preset == "explore":
        if step == 0:
            return {"name": "codeye_list_files", "arguments": {}}
        if step == 1:
            listed = LISTED_PATH.findall(results[0]) if results else []
            return {"name": "codeye_read_source", "arguments": {"path": listed[0] if listed else _first_excerpt_path(review_input),
                                                                "start_line": 1, "end_line": 20}}
        if step == 2:
            body = results[1].split("\n", 3)[-1] if len(results) > 1 else ""
            words = WORD.findall(body)
            return {"name": "codeye_search_source", "arguments": {"text": words[0] if words else "func"}}
        return None
    steps = plan.get("steps") or []
    return steps[step] if step < len(steps) and isinstance(steps[step], dict) else None


def explored_answer(role: str, review_input, results: list[str], final: str, **kw) -> dict:
    """The role's answer whose first candidate cites what the tools served
    (final "served") or lines after it (final "unserved")."""
    out = result_for(role, review_input, **kw)
    served = [m for r in results for m in SERVED_ID.findall(r)]
    if final == "none" or not served:
        return out
    ident, start, end = served[0][0], int(served[0][1]), int(served[0][2])
    end = min(end, start + CITED_LINES - 1)
    cite = f"{ident}:{start}-{end}" if final == "served" else f"{ident}:{end + 100}-{end + 105}"
    for c in out.get("candidates") or []:
        c["evidence_ids"] = [cite]
        break
    else:
        if role == "investigate":
            out.setdefault("candidates", []).append({"title": "Placeholder candidate from explored source (dry run)", "condition": TEXT,
                                                     "mechanism": TEXT, "impact": TEXT, "improvement": TEXT, "counterpoint": TEXT,
                                                     "evidence_ids": [cite]})
    return out


def request_delay(payload: dict, delay: float, jitter: float, seed: int) -> float:
    """The seconds a request is answered late: delay, plus a share of jitter
    drawn from the seed and the request's review input (the whole payload
    when it has none), so the same request waits as long under any arrival
    order."""
    if jitter <= 0:
        return delay
    texts = [m["content"] for m in payload_messages(payload)]
    found = next((m.group(1) for m in map(REVIEW_INPUT.search, texts) if m), None)
    key = found if found is not None else json.dumps(payload, sort_keys=True)
    digest = hashlib.sha256(f"{seed}\x00{key}".encode()).digest()
    return delay + jitter * int.from_bytes(digest[:8], "big") / 2**64


def has_cache_breakpoint(payload: dict) -> bool:
    """Whether a Messages payload marks a cache breakpoint anywhere."""
    return any(marked for _, marked in cache_segments(payload))


def cache_segments(payload: dict) -> list[tuple[str, bool]]:
    """The prompt of a Messages payload in render order (tools, system,
    messages), one entry per tool or content block: its canonical text
    without `cache_control`, and whether it is a breakpoint. A top-level
    `cache_control` marks the last block."""
    def entry(block) -> tuple[str, bool]:
        if isinstance(block, dict):
            marked = "cache_control" in block
            block = {k: v for k, v in block.items() if k != "cache_control"}
        else:
            marked = False
        return json.dumps(block, sort_keys=True, ensure_ascii=False), marked

    out = [entry(t) for t in payload.get("tools") or []]
    system = payload.get("system")
    out += [entry(b) for b in system] if isinstance(system, list) else [entry(system)] if system else []
    for m in payload.get("messages") or []:
        if not isinstance(m, dict):
            continue
        content = m.get("content")
        blocks = content if isinstance(content, list) else [content]
        out += [(m.get("role", "") + "\x00" + text, marked) for text, marked in map(entry, blocks)]
    if "cache_control" in payload and out:
        out[-1] = (out[-1][0], True)
    return out


class FakeUpstream:
    def __init__(self, mode: str, dump: Path | None, echo: str | None = None, delay: float = 0.0,
                 shape: float = 0.0, integrity: float = 0.0, jitter: float = 0.0, seed: int = 0, leads: bool | str = False,
                 tools: str | None = None, stages: bool = False):
        self.mode = mode
        self.tools = tools
        self.stages = stages
        # When set, a chat completions request without this bearer token is
        # answered 401 (a test of the key a client sends).
        self.expect_bearer: str | None = None
        self.leads = leads
        self.shape = shape
        self.integrity = integrity
        self.delay = delay
        self.jitter = jitter
        self.seed = seed
        self.dump = dump
        self.echo = echo
        self.calls = 0
        # Prefix digests of the cache breakpoints seen (cache_usage).
        self.cached: set[str] = set()
        self.in_flight = 0
        self.peak = 0
        self.lock = threading.Lock()

    def respond(self, payload: dict, api: str = "responses", headers: dict | None = None) -> tuple[int, dict]:
        """api: "responses" (POST /v1/responses) or "messages" (POST /v1/messages).
        headers: the request headers, written beside the dump without the
        credential headers."""
        with self.lock:
            self.calls += 1
            number = self.calls
            self.in_flight += 1
            self.peak = max(self.peak, self.in_flight)
        try:
            return self._respond(payload, number, api, headers)
        finally:
            with self.lock:
                self.in_flight -= 1

    def _chat_reply(self, payload: dict, number: int, call: dict | None, text: str, input_bytes: int, cap: int) -> tuple[int, dict]:
        """A chat completions reply: reasoning_content beside the content, a tool
        call as tool_calls with finish_reason tool_calls (the shape of an
        OpenAI-compatible server). The `capped` mode stops mid-answer with
        finish_reason length."""
        if self.mode == "capped":
            usage_in, usage_out, text, finish = max(1, input_bytes // 4), cap, text[:len(text) // 2], "length"
        elif self.mode == "expensive":
            usage_in, usage_out, finish = input_bytes, cap, "tool_calls" if call else "stop"
        else:
            usage_in, usage_out = max(1, input_bytes // 4), min(cap, max(1, len(text) // 4))
            finish = "tool_calls" if call else "stop"
        reasoning = "fake reasoning"
        message = {"role": "assistant", "content": None if call else text, "reasoning_content": reasoning}
        if call:
            message["tool_calls"] = [{"id": f"call_fake_{number}", "type": "function",
                                      "function": {"name": call["name"], "arguments": json.dumps(call["arguments"])}}]
        return 200, {"id": f"chatcmpl-fake-{number}", "object": "chat.completion", "created": 0,
                     "model": str(payload.get("model", "")), "choices": [{"index": 0, "message": message, "finish_reason": finish}],
                     "usage": {"prompt_tokens": usage_in, "completion_tokens": usage_out, "total_tokens": usage_in + usage_out,
                               "completion_tokens_details": {"reasoning_tokens": min(usage_out, 1)}}}

    def cache_usage(self, payload: dict) -> tuple[int, int, int]:
        """(input, cache write, cache read) tokens of a Messages payload with
        breakpoints, at four bytes a token: the longest prefix an earlier
        request wrote at one of its breakpoints, found within the lookback
        window of a breakpoint of this one, is read; the rest up to the last
        breakpoint is written; what follows it is input. No time to live: an
        entry stays for the fake's lifetime."""
        digest = hashlib.sha256(str(payload.get("model", "")).encode())
        size, positions, marks = 0, [], []
        for text, marked in cache_segments(payload):
            digest.update(text.encode() + b"\x00")
            size += len(text.encode())
            positions.append((digest.hexdigest(), size // 4))
            if marked:
                marks.append(len(positions) - 1)
        total = max(1, size // 4)
        with self.lock:
            # Each breakpoint looks back up to CACHE_LOOKBACK blocks for an
            # entry an earlier request wrote.
            read = max((positions[j][1] for i in marks for j in range(max(0, i - CACHE_LOOKBACK), i + 1)
                        if positions[j][0] in self.cached), default=0)
            self.cached.update(positions[i][0] for i in marks)
        last = positions[marks[-1]][1] if marks else 0
        written = max(0, last - read)
        return max(1, total - read - written), written, read

    def _respond(self, payload: dict, number: int, api: str, headers: dict | None = None) -> tuple[int, dict]:
        if self.dump is not None:
            (self.dump / f"{number:04d}.json").write_text(json.dumps(payload, ensure_ascii=False, indent=1))
            if headers is not None:
                kept = {k.lower(): v for k, v in headers.items() if k.lower() not in CREDENTIAL_HEADERS}
                (self.dump / f"{number:04d}.headers").write_text(json.dumps(kept, sort_keys=True, indent=1))
        wait = request_delay(payload, self.delay, self.jitter, self.seed)
        if wait > 0:
            time.sleep(wait)
        messages_api = api == "messages"
        if self.mode == "unavailable":
            # A server in maintenance.
            return 503, {"error": {"message": "fake: service unavailable", "type": "server_error", "code": "unavailable"}}
        if self.mode == "fail":
            if messages_api:
                return 500, {"type": "error", "error": {"type": "api_error", "message": "fake failure"}}
            return 500, {"error": {"message": "fake failure", "type": "server_error", "code": "fake_failure"}}
        if self.mode == "unauthorized":
            if messages_api:
                return 401, {"type": "error", "error": {"type": "authentication_error", "message": "fake: invalid x-api-key"}}
            return 401, {"error": {"message": "fake: invalid api key", "type": "invalid_request_error", "code": "invalid_api_key"}}
        call = None
        stage_prompt = next((m["content"] for m in payload_messages(payload) if m["role"] == "user" and fake_stage_model.stage_of(m["content"])),
                            "") if self.stages else ""
        if stage_prompt:
            role = "stage"
            offered = offered_tools(payload)
            call = fake_stage_model.next_call(stage_prompt, offered, tool_results(payload)) if offered else None
            text = json.dumps(call["arguments"]) if call else TEXT
        elif self.tools and offered_tools(payload):
            role, review_input, proof = read_prompt(payload)
            plan = load_plan(self.tools)
            results = tool_results(payload)
            call = next_tool_call(plan, len(results), results, review_input)
            answer = explored_answer(role, review_input, results, plan.get("final", "served") if "steps" in plan else "served",
                                     echo=self.echo, shape=self.shape, integrity=self.integrity, leads=self.leads,
                                     purpose=purpose_of(payload))
            text = json.dumps(call["arguments"]) if call else json.dumps({"workspace_proof": proof, "result": answer}, ensure_ascii=False)
        else:
            role, text = reply_text(payload, self.echo, self.shape, self.integrity, self.leads)
        input_bytes = sum(len(m["content"].encode()) for m in payload_messages(payload))
        if api == "chat":
            cap = int(payload.get("max_completion_tokens") or payload.get("max_tokens") or 1)
            return self._chat_reply(payload, number, call, text, input_bytes, cap)
        cap = int(payload.get("max_tokens" if messages_api else "max_output_tokens") or 1)
        if self.mode == "expensive":
            usage_in, usage_out = input_bytes, cap  # the relay's bounds: input bytes and the output cap
        elif self.mode == "capped":
            # The whole cap was written and the answer stops mid-way.
            usage_in, usage_out, text = max(1, input_bytes // 4), cap, text[:len(text) // 2]
        else:
            usage_in, usage_out = max(1, input_bytes // 4), min(cap, max(1, len(text) // 4))
        model = str(payload.get("model", "")) + "-fake"
        if messages_api:
            block = {"type": "tool_use", "id": f"toolu_fake_{number}", "name": call["name"], "input": call["arguments"],
                                                  "caller": {"type": "direct"}} if call \
                else {"type": "text", "text": text}
            written = read = 0
            if self.mode != "expensive" and has_cache_breakpoint(payload):
                usage_in, written, read = self.cache_usage(payload)
            return 200, {"id": f"msg_fake_{number}", "type": "message", "role": "assistant", "model": model,
                         "content": [{"type": "thinking", "thinking": "", "signature": f"fake-signature-{number}"}, block],
                         "stop_reason": "max_tokens" if self.mode == "capped" else "tool_use" if call else "end_turn",
                         "stop_sequence": None, "stop_details": None,
                         "usage": {"input_tokens": usage_in, "output_tokens": usage_out,
                                   "cache_creation_input_tokens": written, "cache_read_input_tokens": read,
                                   # the reply carries a thinking block: its share of the billed output
                                   "output_tokens_details": {"thinking_tokens": min(usage_out, max(1, usage_out // 2))}}}
        capped = self.mode == "capped"
        return 200, {"id": f"resp_fake_{number}", "object": "response", "status": "incomplete" if capped else "completed", "model": model,
                     "service_tier": "default", "incomplete_details": {"reason": "max_output_tokens"} if capped else None,
                     "output": [{"type": "function_call", "id": f"fc_{number}", "call_id": f"call_fake_{number}", "name": call["name"],
                                 "arguments": text, "status": "completed"} if call else
                                {"type": "message", "id": f"msg_{number}", "role": "assistant",
                                 "status": "incomplete" if capped else "completed",
                                 "content": [{"type": "output_text", "text": text, "annotations": []}]}],
                     "usage": {"input_tokens": usage_in, "output_tokens": usage_out,
                               "total_tokens": usage_in + usage_out,
                               "input_tokens_details": {"cached_tokens": 0},
                               "output_tokens_details": {"reasoning_tokens": 0}},
                     "metadata": {"codeye_fake_role": role}}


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
        {"type": "response.incomplete" if body["status"] == "incomplete" else "response.completed",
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
            if api == "chat":
                # A self-served server: it turns the default Python client name away
                # and, when the fake was told a key, a request without it.
                if str(self.headers.get("User-Agent", "")).lower().startswith("python"):
                    self.send_error(403)
                    return
                if fake.expect_bearer is not None and self.headers.get("Authorization") != "Bearer " + fake.expect_bearer:
                    self.send_error(401)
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
    parser.add_argument("--mode", choices=("normal", "expensive", "fail", "unauthorized", "capped", "unavailable"), default="normal")
    parser.add_argument("--dump", type=Path, help="write every received payload here (dry-run analysis only)")
    parser.add_argument("--echo-text", help="append this operator text to investigate candidate titles")
    parser.add_argument("--leads", nargs="?", const="qualified", choices=("qualified", "project"), default=None, metavar="MODE",
                        help="name leads when an investigation offers them and answer their follow-up: qualified (the default "
                             "of a bare --leads) names qualified calls only, project any undeclared project call")
    parser.add_argument("--tools", metavar="PLAN",
                        help="answer a request that offers tools with scripted tool calls: explore, endless, foreign or a plan file")
    parser.add_argument("--stages", action="store_true", help="answer a stage analysis with the scripted tool calls of fake_stage_model.py")
    parser.add_argument("--delay-seconds", type=float, default=0.0, help="answer every request this many seconds late")
    parser.add_argument("--delay-jitter", type=float, default=0.0, metavar="SECONDS",
                        help="add a seeded delay between 0 and SECONDS per request (see --seed)")
    parser.add_argument("--seed", type=int, default=0, help="seed of --delay-jitter")
    parser.add_argument("--shape-errors", type=float, default=0.0, metavar="RATE",
                        help="share (0-1) of items answered with a fault of form on every call")
    parser.add_argument("--integrity-errors", type=float, default=0.0, metavar="RATE",
                        help="share (0-1) of verdicts citing an evidence id the request did not hold")
    parser.add_argument("--tls-cert", type=Path, help="serve HTTPS with this certificate chain (PEM)")
    parser.add_argument("--tls-key", type=Path, help="the private key of --tls-cert (PEM)")
    args = parser.parse_args(argv)
    if (args.tls_cert is None) != (args.tls_key is None):
        print("--tls-cert and --tls-key go together", file=sys.stderr)
        return 2
    if args.tools is not None and args.tools not in TOOL_PRESETS and not Path(args.tools).is_file():
        print("--tools is explore, endless, foreign or a plan file", file=sys.stderr)
        return 2
    if args.ready_file.exists():
        print("ready file exists", file=sys.stderr)
        return 2
    if args.dump is not None:
        args.dump.mkdir(mode=0o700, parents=True, exist_ok=True)
    if not (0 <= args.delay_seconds <= 3600 and 0 <= args.delay_jitter <= 3600):
        print("--delay-seconds and --delay-jitter are between 0 and 3600", file=sys.stderr)
        return 2
    if not (0 <= args.shape_errors <= 1 and 0 <= args.integrity_errors <= 1):
        print("--shape-errors and --integrity-errors are between 0 and 1", file=sys.stderr)
        return 2
    fake = FakeUpstream(args.mode, args.dump, args.echo_text, args.delay_seconds, args.shape_errors, args.integrity_errors,
                        args.delay_jitter, args.seed, args.leads, args.tools, args.stages)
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
        print(json.dumps({"event": "stopped", "calls": fake.calls, "peak_in_flight": fake.peak, "at": time.time()}),
              file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())

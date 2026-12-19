#!/usr/bin/env python3
"""Quality evaluation runner (docs/EVALUATION.md).

Subcommands:
  plan        stratified selection and call/cost estimate; no product run
  run         run one batch: --condition tools (analyzers only, no model) or
              --condition review (the full pipeline with the review instructions)
  score       judged metrics with Wilson intervals, side by side over batches (quality_score.py)
  allow-text  tool messages of a tools batch and instruction envelopes of a capture dry run,
              for an explicit `corpus.py forbidden --allow-text`
  capture-list  sentinel answer list (blocks nothing) for that capture dry run; test upstream only
  blind       blind judging packet of one batch (opaque unit and finding ids) and a separate answer key
  blind-merge   judged packet + answer key -> a judgments file for `score`
  reader      report-reading task sheets and an evaluator answer key (docs/EVALUATION.md#보고서-읽기-평가)
  reader-score  score supplied human answers; without answers the result is "not_measured"

Corpora (--corpus): quality-holdout (default; small synthetic cases) and project-defects (real-fix and
seeded defects in pinned public repositories; --split dev|holdout|spent and --cache DIR are required, and
every run is limited to the case's scope path). --build-root builds the product under test from
another checkout while this runner and corpus stay as checked out here.

The runner never reads a model key and never starts a relay. A review batch
uses a relay the coordinator started (`--relay-file`, `--ledger`); the runner
only reads that ledger (`--report`, read-only JSONL) and refuses a batch whose
upper estimate exceeds what the ledger has left minus a reserve. Dry runs use a
relay started with `--test-upstream` (ledger upstream `test-loopback`); their
results are labelled and never count as evaluation.

Labels stay outside the analysed snapshots: inputs are materialized by the
corpus module's materialize into opaque directories; results, judgment
templates and answer keys live under --results-root.
"""
from __future__ import annotations

import argparse
from collections import Counter, defaultdict
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import platform
import random
import re
import runpy
import shutil
import subprocess
import sys
import tempfile
import time
from uuid import uuid4

SCRIPTS = Path(__file__).resolve().parent
ROOT = SCRIPTS.parent
sys.path.insert(0, str(SCRIPTS))

CORPUS_DIR = ROOT / "fixtures/quality-holdout"
GATEWAY = SCRIPTS / "model_budget_relay.py"
PACK = "review"
BASE_REVIEW_ROLES = ("environment", "documents", "investigate", "interpret", "verify")
# Diagnostic triage slots (docs/REVIEW.md#도구-진단-분류) record their calls as
# triage and verify, lead follow-ups (docs/REVIEW.md#단서-후속-조사) as leads;
# they are not an original role of the slice check below.
PACK_ROLES = (*BASE_REVIEW_ROLES, "leads", "triage", "contract")
# The roles whose calls fill the per-attempt ceiling of a variant with slices
# (estimate): slot investigations and their verifies, their lead follow-ups
# and the final contract review.
SLICED_ROLES = ("investigate", "verify", "contract", "leads")
# The counters of code_review.lead_followups (docs/REPORT.md#단서-후속-조사).
LEAD_COUNTS = ("leads_asked", "leads_resolved", "tasks_planned", "tasks_run", "tasks_accepted", "calls", "new_excerpts", "new_lines")
LEAD_MAPS = ("leads_unresolved", "tasks_not_run", "dispositions")
MANIFEST_SCHEMA = "codeye-quality-eval-manifest"
REGISTRY = "holdout-registry.jsonl"
HOLDOUT_LABEL = "holdout_seen_by_prior_revision"
SPENT_LABEL = "split_seal_spent"
BUDGET_REFUSALS = ("budget_exhausted", "request_limit_reached", "relay_halted")
# Relay settlement prices of the OpenAI models (microUSD per token; model_budget_relay.WORST_RATES).
# A batch is priced at its ledger's own rates (ledger_prices); these are the default when no ledger
# or model names other rates.
PRICE_IN, PRICE_OUT = 5, 10

# Planner fallback when no history directory is given (docs/EVALUATION.md#표본과-예산). Source: docs/EVALUATION.md#회귀-집합-실행,
# TC-100 on the Go pairs and the module input (11 inputs, single-file Go excerpts, reasoning low).
CONSTANTS = {
    "source": "docs/EVALUATION.md#회귀-집합-실행 TC-100: 11 inputs, 27 calls, ledger 0.598 USD",
    "calls_per_variant": {"environment": 1 / 11, "documents": 7 / 11, "investigate": 11 / 11,
                          "interpret": 0 / 11, "verify": 8 / 11},
    "ledger_microusd_per_call": 22_148, "input_tokens_per_call": 3_872, "output_tokens_per_call": 279,
}
DEFAULTS = {"margin": 1.5, "repair_rate": 0.1, "reserve_usd": "1.00", "request_reserve": 5,
            "bytes_per_token": 3.0, "output_tokens_upper": 600, "review_max_calls": 99}
# Output tokens one call is assumed to write, per relay reasoning effort (the ledger's `effort`).
# Output includes reasoning tokens. low is the measured basis of CONSTANTS and DEFAULTS; the others
# are planning assumptions, not measurements: usage recorded in --history stays as measured at the
# effort that history ran at. A call never exceeds its role's output cap (role_limits: the role's
# output_tokens, else --review-output-tokens, raised to HIGH_EFFORT_OUTPUT_TOKENS for xhigh or max).
EFFORT_OUTPUT_TOKENS = {"low": DEFAULTS["output_tokens_upper"], "medium": 1500, "high": 4000, "xhigh": 8000,
                        "max": 12000}
MODEL_TIMEOUT_RANGE = (1, 1800)  # seconds; codeye agent --model-timeout accepts 1s..30m
MODEL_DEFAULT_TIMEOUT = 600  # seconds; opencode.DefaultTimeout, the call limit when none is given
DEFAULT_OUTPUT_TOKENS = 16384  # opencode.DefaultOutputTokens, the output cap when none is given
# opencode.HighEffortOutputTokens: the output cap of a call at effort xhigh or max on a Claude model
# whose role sets none; executor.OpenCodeOutputTokenMax: above it a call's default time limit grows
# with its cap (opencode.CallTimeout). test_quality_eval fails when those constants change.
HIGH_EFFORT_OUTPUT_TOKENS = 64000
OPENCODE_OUTPUT_TOKEN_MAX = 32000


def now():
    return dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def canonical(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def write_json(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=1, sort_keys=True) + "\n", encoding="utf-8")


# ---------------------------------------------------------------- corpus

CORPORA = {"quality-holdout": CORPUS_DIR, "project-defects": ROOT / "fixtures/project-defects"}
PROJECT_CORPUS = "project-defects"


class Corpus:
    """A corpus module loaded in-process (stdlib only).

    quality-holdout: small synthetic multi-language cases (defect pairs and tricky normals), rendered from
    corpus.json. project-defects: real-fix and seeded defects in pinned public repositories; a split is
    required, inputs are fetched into `cache`, and every run is limited to the case's scope path."""

    def __init__(self, name="quality-holdout", split=None, cache=None):
        if name not in CORPORA:
            raise SystemExit(f"unknown corpus {name!r} (choose from {', '.join(CORPORA)})")
        self.name = name
        self.project = name == PROJECT_CORPUS
        self.module = runpy.run_path(str(CORPORA[name] / "corpus.py"))
        if self.project:
            if split not in self.module["SPLITS"]:
                raise SystemExit("--corpus project-defects needs --split " + "|".join(self.module["SPLITS"]))
            self.cases = self.module["load_cases"](split)
            if not self.cases:
                # No sealed holdout between a spent seal and the next one: never plan, run or score zero cases.
                raise SystemExit(f"project-defects split {split} has no case; a holdout split exists only after new "
                                 "cases are sealed (docs/EVALUATION.md#보류-집합과-봉인)")
        else:
            if split not in (None, "holdout"):
                raise SystemExit("the quality-holdout corpus has only the holdout split")
            self.cases = self.module["load_cases"]()
        self.split = split
        self.cache = Path(cache) if cache else None
        self.by_id = {c["id"]: c for c in self.cases}
        self.digest = self.module["corpus_digest"](self.cases)

    def describe(self):
        return {"name": self.name, "split": self.split, "digest": self.digest, "cases": len(self.cases)}

    def variants(self, case):
        return self.module["variants"](case)

    def render(self, case, variant, documented=False):
        if self.project:
            raise ValueError("project-defects variants are whole repository trees; use materialize")
        return self.module["render"](case, variant, documented)

    def materialize(self, destination, case, variant, documented):
        if self.project:
            if self.cache is None:
                raise SystemExit("--corpus project-defects needs --cache DIR (fetched repositories)")
            return self.module["materialize"](destination, case, variant, self.cache)
        return self.module["materialize"](destination, case, variant, documented)

    def documented(self, case):
        """README per case, fixed by corpus order (every other case, as in the regression pilot), the same for every batch.
        Project cases are analysed as published: their own README, nothing added."""
        if self.project:
            return False
        return self.cases.index(case) % 2 == 0

    def scope(self, case):
        """Run scope paths (None: the whole snapshot)."""
        if not self.project:
            return None
        return self.module["scope_paths"](case) or None

    def targets(self, case, variant):
        """Label locations of a project case; None for the synthetic corpus (quality_score renders it)."""
        return self.module["targets"](case, variant) if self.project else None

    def stratum(self, case):
        return stratum(case)


def stratum(case):
    return (case["language"], case["kind"], case.get("detection") or "-")


def is_pair(case):
    """Every case kind except the tricky normals has a defect in before and its correction in after."""
    return case["kind"] != "tricky_normal"


def case_facts(case):
    """Row fields shared by both corpora."""
    return {"language": case["language"], "kind": case["kind"], "category": case["category"],
            "detection": case.get("detection"), "cross_file": case.get("cross_file", case.get("needs_cross_file"))}


def select(corpus, *, cases=None, languages=None, kinds=None, variants=None, sample=None, seed=0):
    """Return (selected cases, selection record). Stratified sampling over language x kind x detection
    (project cases have no detection field: language x kind).

    With --sample N, every stratum first gets floor(N * share) cases (largest remainder for the rest,
    at least one per stratum while N allows), then cases are drawn per stratum with random.Random(seed).
    """
    pool = [c for c in corpus.cases
            if (not cases or c["id"] in cases) and (not languages or c["language"] in languages)
            and (not kinds or c["kind"] in kinds)]
    if cases:
        unknown = sorted(set(cases) - {c["id"] for c in corpus.cases})
        if unknown:
            raise SystemExit("unknown case ids: " + ", ".join(unknown))
    record = {"seed": seed, "sample": sample, "cases": sorted(cases) if cases else None,
              "languages": sorted(languages) if languages else None, "kinds": sorted(kinds) if kinds else None,
              "variants": sorted(variants) if variants else None, "strata": {}}
    groups = defaultdict(list)
    for c in pool:
        groups[stratum(c)].append(c)
    keys = sorted(groups)
    if sample is None or sample >= len(pool):
        chosen = pool
    else:
        if sample <= 0:
            raise SystemExit("--sample must be positive")
        rng = random.Random(seed)
        total = len(pool)
        quota = {k: (sample * len(groups[k])) // total for k in keys}
        if sample >= len(keys):
            for k in keys:
                quota[k] = max(quota[k], 1)
        while sum(quota.values()) > sample:  # the minimum-one rule overshot: trim the largest strata
            k = max(keys, key=lambda k: (quota[k], -keys.index(k)))
            quota[k] -= 1
        remainders = sorted(keys, key=lambda k: (-((sample * len(groups[k])) % total), k))
        for k in remainders:
            if sum(quota.values()) >= sample:
                break
            if quota[k] < len(groups[k]):
                quota[k] += 1
        chosen = []
        for k in keys:
            members = sorted(groups[k], key=lambda c: c["id"])
            rng.shuffle(members)
            chosen.extend(members[:quota[k]])
        chosen.sort(key=lambda c: corpus.cases.index(c))
    for k in keys:
        record["strata"]["/".join(k)] = {"available": len(groups[k]),
                                         "selected": sum(stratum(c) == k for c in chosen)}
    return chosen, record


def variant_plan(corpus, chosen, variants=None, repeat=1, repeat_cases=None):
    """[(case, variant, repeat index)] in corpus order."""
    out = []
    for case in chosen:
        for variant in corpus.variants(case):
            if variants and variant not in variants:
                continue
            n = repeat if (repeat_cases is None or case["id"] in repeat_cases) else 1
            for r in range(1, n + 1):
                out.append((case, variant, r))
    return out


def key_of(case_id, variant, repeat):
    return f"{case_id}.{variant}.{repeat}"


# ---------------------------------------------------------------- pack, registry

def pack_tree(root=ROOT):
    """Identity of the review pack as checked out under root (the checkout the product is built from):
    id, version, status and a tree digest (sha256 over every file, sorted, path NUL content NUL)."""
    directory = Path(root) / "prompts" / PACK
    digest = hashlib.sha256()
    for path in sorted(p for p in directory.rglob("*") if p.is_file()):
        rel = path.relative_to(directory).as_posix()
        digest.update(rel.encode() + b"\0" + path.read_bytes() + b"\0")
    meta = {}
    for line in (directory / "pack.yaml").read_text(encoding="utf-8").splitlines():
        if ":" in line and not line.startswith((" ", "\t", "#")):
            key, _, value = line.partition(":")
            if key in ("id", "version", "status", "schema_version"):
                meta[key] = value.strip().strip("'\"")
    return {"id": meta.get("id", PACK), "version": meta.get("version"), "status": meta.get("status"),
            "tree_digest": digest.hexdigest()}


def checkout_state(root=ROOT):
    try:
        commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=root, text=True, timeout=30,
                                         stderr=subprocess.DEVNULL).strip()
        dirty = bool(subprocess.check_output(["git", "status", "--porcelain", "--untracked-files=no"], cwd=root,
                                             text=True, timeout=30).strip())
    except (OSError, subprocess.SubprocessError):
        return {"commit": None, "dirty": None}
    return {"commit": commit, "dirty": dirty}


def registry_entries(results_root):
    path = Path(results_root) / REGISTRY
    if not path.exists():
        return []
    out = []
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.strip():
            out.append(json.loads(line))
    return out


def holdout_labels(entries, pack_id, pack_digest, corpus_digest):
    """Prior *real* (non-dry-run) revisions of the pack seen on this corpus."""
    prior = sorted({e["pack_digest"] for e in entries
                    if e["pack_id"] == pack_id and e["corpus_digest"] == corpus_digest
                    and e["pack_digest"] != pack_digest and not e.get("dry_run")})
    return ([HOLDOUT_LABEL] if prior else []), prior


def spent_labels(corpus):
    """A spent split was already used for one evaluation: any batch over it is labelled, so a comparison
    that includes it is never reported as independent."""
    return [SPENT_LABEL] if corpus.project and corpus.split == corpus.module.get("SPENT_SPLIT") else []


def register(results_root, entry):
    """Append (pack id, pack digest, corpus digest, condition) once, with its first run time. Append-only."""
    entries = registry_entries(results_root)
    key = ("pack_id", "pack_digest", "corpus_digest", "condition", "dry_run", "agent_budget")
    if any(all(e.get(k) == entry.get(k) for k in key) for e in entries):
        return False
    path = Path(results_root) / REGISTRY
    with open(path, "a", encoding="utf-8") as handle:
        handle.write(canonical(entry) + "\n")
        handle.flush()
        os.fsync(handle.fileno())
    return True


# ---------------------------------------------------------------- relay ledger (read only)

def ledger_report(ledger):
    """The relay's own --report (no key needed)."""
    out = subprocess.run([sys.executable, str(GATEWAY), "--ledger", str(ledger), "--report"],
                         capture_output=True, text=True, timeout=60, env={"PATH": os.environ.get("PATH", ""),
                                                                          "LANG": "C.UTF-8"})
    if out.returncode:
        raise SystemExit("relay --report failed: " + out.stderr.strip()[-300:])
    return json.loads(out.stdout)


def ledger_prices(report):
    """(input, output) worst-case microUSD per token the ledger settles at (its header pricing)."""
    pricing = report.get("pricing") or {}
    rates = (pricing.get("input_worst_microusd_per_token"), pricing.get("output_microusd_per_token"))
    if not all(isinstance(r, int) and not isinstance(r, bool) and r > 0 for r in rates):
        raise SystemExit("relay --report has no ledger pricing")
    return rates


def ledger_effort(report):
    """The reasoning effort the ledger was run at (a ledger without the field is low)."""
    effort = report.get("effort", "low")
    if effort not in EFFORT_OUTPUT_TOKENS:
        raise SystemExit(f"relay --report names an unknown effort {effort!r}")
    return effort


def model_prices(model):
    """(input, output) worst-case rates of a relay model (PROVIDER/MODEL or the bare relay model)."""
    import model_budget_relay as gateway
    name = model.split("/", 1)[1] if "/" in model else model
    if name not in gateway.WORST_RATES:
        raise SystemExit(f"--model {model}: not a relay model ({', '.join(gateway.ALLOWED_MODELS)})")
    return gateway.WORST_RATES[name]


def ledger_records(ledger, start=0):
    """Ledger records from index start (complete lines only; never writes)."""
    data = Path(ledger).read_bytes()
    lines = data.split(b"\n")
    if data and not data.endswith(b"\n"):
        lines = lines[:-1]  # a write in progress
    records = [json.loads(line) for line in lines if line.strip()]
    return records[start:]


def ledger_delta(records):
    """Summarize ledger records appended while one run was in flight."""
    reserves = {r["id"]: r for r in records if r.get("type") == "reserve"}
    settles = {r["id"]: r for r in records if r.get("type") == "settle"}
    requests = []
    for rid, r in reserves.items():
        s = settles.get(rid)
        requests.append({"role": r.get("role_hint"), "input_bytes": r.get("input_bytes"),
                         "message_count": r.get("message_count"),
                         "charged_microusd": s.get("charged_microusd") if s else r.get("reserved_microusd"),
                         "status": s.get("status") if s else "pending", "usage": (s or {}).get("usage"),
                         # The effort sent; "absent": a front request that named none (the
                         # provider's default applied).
                         **({"effort": r["effort"]} if r.get("effort") else
                            {"effort": "absent"} if r.get("effort_source") == "absent" else {}),
                         **({"echo_matches": r["echo_matches"], "echo_match_count": r.get("echo_match_count")}
                            if r.get("echo_matches") else {}),
                         # The relay front the request came through (a reserve without the field
                         # predates the Messages front: chat completions).
                         "api": r.get("api") or "chat_completions",
                         # A turn on the Messages front or a self-served relay's tool front: the
                         # conversation (one product call), the turn's index in it and the tools it
                         # declared (an exploring call's).
                         **({"conversation": r.get("conversation"), "turn": r.get("turn"), "tools": r.get("tools") or 0}
                            if r.get("api") in ("messages", "chat_tools") else {})})
    blocked = [{"role": r.get("role_hint"), "matches": r.get("matches", []), "match_count": r.get("match_count")}
               for r in records if r.get("type") == "blocked"]
    refused = [r.get("code") for r in records if r.get("type") == "refused"]
    out = {"requests": requests, "charged_microusd": sum(q["charged_microusd"] or 0 for q in requests),
           "blocked": blocked, "refused": refused, "halts": [r.get("reason") for r in records if r.get("type") == "halt"]}
    # Requests the relay refused before any reservation (an effort its model does not take, or a
    # Messages front turn outside its rules).
    out["rejected"] = [r.get("code") for r in records if r.get("type") == "rejected"]
    # What a Messages front rejection says was unknown (positions and safe names only), so the
    # operator reads the next unsupported field from the row.
    details = [{"code": r.get("code"), "turn": r.get("turn"), "detail": r["detail"]}
               for r in records if r.get("type") == "rejected" and r.get("detail")]
    if details:
        out["rejected_details"] = details
    return out


# The stop reason, and the invalid reason of the variant that showed it, when a role the batch
# turned direct reading on for reached the relay without the platform tools (exploration_gap).
EXPLORATION_NOT_OFFERED = "exploration_not_offered"


# The stop and invalid reason when an exploring role's task ended because direct reading could not
# start (exploration_start_failures): its calls never reached the relay with the tools.
EXPLORATION_NOT_STARTED = "exploration_not_started"
# Task reasons of a review task whose exploring calls failed before any request: the platform's
# tool endpoint could not start (exploration_unavailable) or the exploring settings cannot be
# carried to the model (model_settings_invalid).
EXPLORATION_START_FAILURES = ("exploration_unavailable", "model_settings_invalid")


def exploration_start_failures(tasks, explorers):
    """The review tasks of an exploring role (explorers) that ended for an
    EXPLORATION_START_FAILURES reason, as "key:reason" (sorted)."""
    out = []
    for t in tasks:
        parts = str(t.get("key", "")).split(".")
        if len(parts) >= 2 and parts[0] == "review" and parts[1] in explorers and t.get("reason") in EXPLORATION_START_FAILURES:
            out.append(f"{t['key']}:{t['reason']}")
    return sorted(out)


def exploring_calls_offered(requests, explorers):
    """The exploring-role calls that reached the relay with the platform tools: the distinct Messages
    front conversations of those roles whose requests declared them."""
    return len({q["conversation"] for q in requests if q.get("role") in explorers and exploring_turn(q)})


def exploration_gap(requests, explorers):
    """{role: {"requests": N, "without_tools": M}} of the exploring roles (explorers) whose requests
    reached the relay without declaring the platform tools ({} when every one declared them).

    Every request of an exploring role declares the tools when the agent explores: each turn of an
    exploring call is a Messages front request with its tool definitions, whether or not the model
    then calls one. A request of such a role without them means the agent never offered the tools:
    the variant measured the arm without direct reading. A conversation that declared the tools and
    ended after its first turn (the model chose not to read) is a valid exploring call."""
    out = {}
    for q in requests:
        role = q.get("role")
        if role not in explorers:
            continue
        entry = out.setdefault(role, {"requests": 0, "without_tools": 0})
        entry["requests"] += 1
        if not exploring_turn(q):
            entry["without_tools"] += 1
    return {r: e for r, e in sorted(out.items()) if e["without_tools"]}


def exploring_turn(q):
    """Whether a ledger request (ledger_delta) is a turn of an exploring call: a Messages front turn
    that declared the platform tools. Every call goes to the front when the relay declares it, so
    a conversation alone does not make a call an exploring one."""
    return "conversation" in q and bool(q.get("tools"))


# ---------------------------------------------------------------- planner

def history_profile(dirs, budget=None):
    """Per-role calls per variant and request sizes from saved batch dirs of the review pack (rows.jsonl).

    Batches are matched by the pack id of prompts/review. Given directories without a usable row
    of this pack are an error, never a silent constants fallback. A dry run (the capture) is the
    plan of this run only when it ran with the same agent settings (budget, agent_budget): another
    one is an error. Its rows win over another directory's row of the same variant."""
    if not dirs:
        return None
    pack_id = pack_tree()["id"]
    variants, calls, sizes, usage = 0, Counter(), defaultdict(list), defaultdict(list)
    per_key, captured = {}, set()
    # Per variant, the whole-run investigation exchanges the review candidates added in the batch
    # its counts come from (purpose_exchanges of its agent_budget).
    purposes = {}
    # Exploring calls: the turns (upstream requests) of each conversation on the Messages front
    # and the tool calls each exploring call recorded. A conversation is one call; only its first
    # turn's size is the call's request size.
    turns, tool_calls, charged = defaultdict(list), defaultdict(list), defaultdict(list)
    for d in dirs:
        manifest = json.loads((Path(d) / "manifest.json").read_text())
        if (manifest.get("pack") or {}).get("id") != pack_id:
            continue
        if manifest.get("stopped") in (EXPLORATION_NOT_OFFERED, EXPLORATION_NOT_STARTED):
            raise SystemExit(f"--history {d}: that batch stopped because direct reading was on and its exploring "
                             f"calls did not get the tools ({manifest['stopped']}); fix the agent and run it again")
        if manifest.get("dry_run") and (manifest.get("agent_budget") or None) != (budget or None):
            raise SystemExit(f"--history {d}: the capture ran with agent_budget {manifest.get('agent_budget')}, "
                             f"this run with {budget}; run the capture with the same agent settings")
        for row in read_rows(Path(d)):
            if row.get("invalid"):
                continue
            variants += 1
            roles = Counter()
            conversations = {}
            for q in (row.get("ledger") or {}).get("requests", []):
                if exploring_turn(q):
                    entry = conversations.setdefault(q["conversation"], {"role": q.get("role"), "turns": 0, "charged": 0})
                    entry["turns"] = max(entry["turns"], q.get("turn") or 0)
                    entry["charged"] += q.get("charged_microusd") or 0
                    if q.get("turn") != 1:
                        continue
                if q.get("role"):
                    calls[q["role"]] += 1
                    roles[q["role"]] += 1
                    sizes[q["role"]].append(q.get("input_bytes") or 0)
                    u = q.get("usage") or {}
                    if not manifest.get("dry_run") and isinstance(u.get("prompt_tokens"), int) and not exploring_turn(q):
                        usage[q["role"]].append((u["prompt_tokens"], u.get("completion_tokens") or 0))
            for entry in conversations.values():
                if entry["role"]:
                    turns[entry["role"]].append(entry["turns"])
                    if not manifest.get("dry_run"):
                        # A real conversation's charge (a capture's comes from the fake upstream).
                        charged[entry["role"]].append(entry["charged"])
            for c in row.get("exploring_calls") or []:
                tool_calls[c.get("role")].append(c.get("tool_calls") or 0)
            key = (row["case"], row["variant"])
            if manifest.get("dry_run"):
                captured.add(key)
                per_key[key] = roles
                purposes[key] = purpose_exchanges(manifest.get("agent_budget"))
            elif key not in captured:
                per_key[key] = roles
                purposes[key] = purpose_exchanges(manifest.get("agent_budget"))
    if not variants:
        raise SystemExit(f"--history: no valid rows of pack {pack_id} in " + ", ".join(map(str, dirs)))
    out = {"variants": variants, "calls_per_variant": {r: calls[r] / variants for r in calls},
           "input_bytes_max": {r: max(v) for r, v in sizes.items()},
           "input_bytes_mean": {r: sum(v) / len(v) for r, v in sizes.items()},
           "usage_mean": {r: (sum(a for a, _ in v) / len(v), sum(b for _, b in v) / len(v)) for r, v in usage.items()},
           "per_key": per_key, "purposes": purposes, "captured": captured, "dirs": [str(d) for d in dirs]}
    if turns or tool_calls:
        out["exploring"] = {r: {"calls": len(turns.get(r, ())), "turns_mean": sum(turns[r]) / len(turns[r]) if turns.get(r) else None,
                                "turns_max": max(turns[r]) if turns.get(r) else None,
                                "tool_calls_mean": sum(tool_calls[r]) / len(tool_calls[r]) if tool_calls.get(r) else None,
                                "charged_mean": sum(charged[r]) / len(charged[r]) if charged.get(r) else None}
                            for r in sorted(set(turns) | set(tool_calls)) if r}
    return out


def first_request_tokens(role, history, budget, base=CONSTANTS):
    """Input tokens of an exploring call's first request: the role's largest request in history (at
    most the request budget) at DEFAULTS bytes_per_token, else the constants' input per call."""
    if history and role in history["input_bytes_max"]:
        size = min(history["input_bytes_max"][role], (budget or {}).get("review_request_bytes", float("inf")))
        return size / DEFAULTS["bytes_per_token"]
    return base["input_tokens_per_call"]


def explore_estimate(budget, *, rates, history, margin, out_assumed, first_tokens):
    """{role: per-call figures} of the exploring roles ({} when none explores).

    turns_upper = min(96, tool_calls + grace + 2): a call records at most tool_calls + grace + 1
    tool calls (the platform cancels it at the next), every turn after the first carries at least
    one tool result, and one turn is allowed for a cancel that races a tool result. The relay's
    96-turn conversation limit stays the guarantee.
    upper_microusd = margin x (sum over turns k = 1..N of input_k x cache_write_5m + N x O x output)
    with input_1 = F and input_k = F + S + (k - 1) x (O + T) for k >= 2: F the first request's tokens
    (first_tokens), S the whole exploration byte budget at bytes_per_token (all of it may arrive in
    the first turn's results, as parallel tool calls), O the role's assumed output per turn
    (out_assumed; thinking blocks are passed back as input), T FRONT_TURN_TOKENS. Every input token
    is priced at the 5-minute cache write rate, the dearest an accepted turn is billed at: no cache
    read is assumed.
    expected_microusd (an estimate, labelled, not a guarantee): the mean charge of that role's
    exploring conversations in real (not dry-run) history rows when recorded; else
    E turns, the history's mean turns
    of that role's exploring calls when recorded (a capture's turns come from the fake upstream's
    scripted plan), else tool_calls / 2 + 1; each turn after the first reads the previous turn's
    prompt from the cache and writes D = S / tool_calls + O + T tokens:
    F x cache_write + (E - 1) x (F x cache_read + D x cache_write) + D x cache_read x (E - 1)(E - 2)/2
    + E x O x output."""
    explorers = exploring_roles(budget)
    if not explorers:
        return {}
    import model_budget_relay as gateway
    b = resolved_explore_budget(budget.get("model_explore_budget"))
    n = min(gateway.MAX_CONVERSATION_TURNS, b["tool_calls"] + b["grace"] + 2)
    source = b["bytes"] / DEFAULTS["bytes_per_token"]
    out = {}
    for r in explorers:
        first, o = first_tokens(r), out_assumed(r)
        grow = o + FRONT_TURN_TOKENS
        upper_in = n * first + (n - 1) * source + grow * n * (n - 1) / 2
        upper = margin * (upper_in * rates["cache_write_5m"] + n * o * rates["output"]) / 1000
        recorded = ((history or {}).get("exploring") or {}).get(r) or {}
        e = recorded.get("turns_mean") or min(n, b["tool_calls"] // 2 + 1)
        d = source / b["tool_calls"] + grow
        expected = (first * rates["cache_write_5m"] + (e - 1) * (first * rates["cache_read"] + d * rates["cache_write_5m"])
                    + d * rates["cache_read"] * (e - 1) * (e - 2) / 2 + e * o * rates["output"]) / 1000
        if recorded.get("charged_mean") is not None:
            # Real rows of this variant's settings: their measured charge per conversation.
            expected = recorded["charged_mean"]
        out[r] = {"turns_upper": n, "turns_expected": round(e, 2),
                  "turns_basis": "history" if recorded.get("turns_mean") else "assumed: tool_calls / 2 + 1",
                  "expected_basis": ("history: measured charge per conversation" if recorded.get("charged_mean") is not None
                                     else "formula" + (" with the history's turns" if recorded.get("turns_mean") else "")),
                  **({"tool_calls_recorded_mean": recorded["tool_calls_mean"]}
                     if recorded.get("tool_calls_mean") is not None else {}),
                  "first_request_tokens": int(first), "output_tokens_per_turn": o,
                  "upper_microusd": int(upper), "expected_microusd": int(expected)}
    return out


def estimate(plan, *, history=None, margin=DEFAULTS["margin"], repair_rate=DEFAULTS["repair_rate"],
             max_calls=DEFAULTS["review_max_calls"], slices_unknown=False, budget=None,
             prices=(PRICE_IN, PRICE_OUT), effort="low", front=None, continuations=0):
    """Calls and conservative ledger cost for a review batch.

    continuations: the requests OpenCode adds on its own after a call the output cap stopped
    (opencode_continuations: 2 for OpenCode 2.x, 0 for 1.x). Any request may be such a stop, so
    the upper cost and requests are multiplied by 1 + continuations; expected stays as it is.

    expected: per-role calls of the same variant in history (else history's per-variant average,
    else CONSTANTS) times a per-call cost.
    upper: every original role is called once per variant (unless history shows the exact
    variant needs fewer: never fewer than history's own count), plus repair_rate extra calls,
    and up to two requests for a contract followup.
    each at the per-call cost times margin. Per-call cost: history usage when real, else
    request bytes / bytes_per_token input tokens and output_tokens_upper output tokens at the
    relay's worst-case prices, else CONSTANTS.
    Module slices (docs/REVIEW.md#모듈-단위-검토-분할): a variant whose history made
    more original-role calls than original roles may have planned slices. Slices, their lead
    follow-ups and final contract followup share the per-attempt ceiling. Its upper is max_calls
    calls at the dearest per-call cost of investigate, verify, contract and leads, unless a dry run
    (the capture of the same selection, given as --history) recorded the variant's calls: then its
    upper is those calls per role with repair_rate extra calls, a verify after each triage call
    and two requests each for the contract follow-up and the whole run's lead follow-up (a real
    answer may plan them where the fake one did not), each at its per-call cost times margin,
    bounded by the ceiling. The capture must have run with this run's agent settings
    (history_profile) (docs/EVALUATION.md#표본과-예산). A variant without history is
    estimated as above (the constants are single-file inputs without slices); run the capture
    dry run with the same selection first. With slices_unknown (project-scale cases) a variant
    without history is treated as one that may plan slices: its upper is the per-attempt ceiling.
    upper_rules counts the variants by the rule that bounded them.
    budget (agent_budget) only lowers the per-call input and output assumed when a cost comes from
    history input sizes or constants; usage recorded in history and the number of calls stay as
    measured, so a smaller request budget (more slices, more calls) is not predicted.
    prices: the ledger's (input, output) worst-case microUSD per token.
    effort: the relay's reasoning effort (the ledger's). Reasoning counts as output, so a cost that
    comes from constants or history input sizes assumes EFFORT_OUTPUT_TOKENS[effort] output tokens per
    call (never above the role's output cap, role_limits); low keeps the measured numbers. Usage recorded in
    history stays as measured, so history from a lower effort understates a higher-effort run.
    The agents' --model-effort and --model-roles (in budget as model_effort and model_roles) set
    each role's effort, effort the default of a role that names none, and a role's output_tokens
    caps its assumption like --review-output-tokens; a role that sends xhigh or max with no
    output_tokens is capped at HIGH_EFFORT_OUTPUT_TOKENS or more, as role_limits gives it.
    front: the per-kind token rates of the Claude model (front_rates) when a role explores
    (exploring_roles). An exploring role's call is then priced as a whole conversation
    (explore_estimate) in both figures, and upper and expected also count requests (turns): the
    relay's request limit counts those, not calls.
    """
    roles = PACK_ROLES
    base = CONSTANTS
    rates = dict(base["calls_per_variant"])
    basis = "constants:" + base["source"]
    price_in, price_out = prices
    role_settings = (budget or {}).get("model_roles") or {}
    default_effort = (budget or {}).get("model_effort") or effort

    def role_effort(r):
        return (role_settings.get(r) or {}).get("effort") or default_effort

    def out_assumed(r):
        cap = (role_settings.get(r) or {}).get("output_tokens") or (budget or {}).get("review_output_tokens", float("inf"))
        sent = (role_settings.get(r) or {}).get("effort") or (budget or {}).get("model_effort")
        if not (role_settings.get(r) or {}).get("output_tokens") and sent in ("xhigh", "max"):
            # Only a Claude relay takes these efforts (check_relay_efforts), and a call that sends
            # one runs with at least HIGH_EFFORT_OUTPUT_TOKENS (role_limits).
            cap = max(cap, HIGH_EFFORT_OUTPUT_TOKENS)
        return min(EFFORT_OUTPUT_TOKENS[role_effort(r)], cap)

    def constant(r):
        # The constant is the measured ledger charge per call at the OpenAI rates; other rates
        # price the same measured tokens.
        if role_effort(r) != "low":
            return int(base["input_tokens_per_call"] * price_in + out_assumed(r) * price_out)
        return (base["ledger_microusd_per_call"] if tuple(prices) == (PRICE_IN, PRICE_OUT) else
                int(base["input_tokens_per_call"] * price_in + base["output_tokens_per_call"] * price_out))
    per_call = {r: constant(r) for r in roles}
    if history:
        basis = "history:" + ",".join(history["dirs"])
        rates = {r: history["calls_per_variant"].get(r, 0.0) for r in roles}
        for r in roles:
            if r in history["usage_mean"]:
                i, o = history["usage_mean"][r]
                per_call[r] = int(i * price_in + o * price_out)
            elif r in history["input_bytes_max"]:
                size = min(history["input_bytes_max"][r], (budget or {}).get("review_request_bytes", float("inf")))
                per_call[r] = int(size / DEFAULTS["bytes_per_token"] * price_in + out_assumed(r) * price_out)
    if exploring_roles(budget) and not front:
        raise SystemExit("an exploring run is priced at a Claude model's token rates (front_rates)")
    explore = explore_estimate(budget, rates=front, history=history, margin=margin, out_assumed=out_assumed,
                               first_tokens=lambda r: first_request_tokens(r, history, budget, base))

    def upper_of(count, r):
        """count calls of role r at the upper per-call cost: an exploring role's whole conversation."""
        if r in explore:
            return count * explore[r]["upper_microusd"]
        return count * per_call.get(r, max(per_call.values())) * margin

    def turns_of(r, kind="turns_upper"):
        return explore[r][kind] if r in explore else 1

    n = len(plan)
    expected_calls = 0.0
    expected_cost = 0.0
    expected_requests = 0.0
    upper_calls = 0.0
    upper_cost = 0.0
    upper_requests = 0.0
    admission_requests = 0.0  # the same planned calls at their expected turns

    def add_requests(count_of):
        nonlocal upper_requests, admission_requests
        upper_requests += count_of("turns_upper")
        admission_requests += count_of("turns_expected")
    rules = Counter()
    captured = (history or {}).get("captured", ())
    # The review candidates' exchanges in the whole-run investigation: each may take PURPOSE_CALLS
    # investigate calls (its request and one repair) on top of the investigation's own.
    passes = purpose_exchanges(budget)
    for case, variant, _ in plan:
        seen = (history or {}).get("per_key", {}).get((case["id"], variant))
        # expected: the exact variant's history when recorded, else the per-variant average; plus
        # one call for each exchange this run adds that the history's batch did not run (a capture
        # ran with the same settings and holds them; a real batch may have run another arm)
        counts = {r: seen.get(r, 0) for r in roles} if seen is not None else {r: rates.get(r, 0) for r in roles}
        had = (history or {}).get("purposes", {}).get((case["id"], variant), 0) if seen is not None else 0
        if passes > had:
            counts["investigate"] = counts.get("investigate", 0) + passes - had
        expected_calls += sum(counts.values())
        if explore:
            expected_cost += sum(counts[r] * (explore[r]["expected_microusd"] if r in explore else per_call[r])
                                 for r in roles)
            expected_requests += sum(counts[r] * turns_of(r, "turns_expected") for r in roles)
        else:
            expected_cost += sum(counts[r] * per_call[r] for r in roles)
        sliced = (sum(seen.get(r, 0) for r in BASE_REVIEW_ROLES) > len(BASE_REVIEW_ROLES) if seen is not None
                  else slices_unknown)
        if sliced:
            ceiling_cost = (max_calls * max(upper_of(1, r) for r in SLICED_ROLES) if explore
                            else max_calls * max(per_call[r] for r in SLICED_ROLES) * margin)
            # The dry run's calls for this variant with repairs, plus what a real answer may add to
            # the fake one's: a verify after each triage call, the contract follow-up and the whole
            # run's lead follow-up (two requests each, as in the per-role bound).
            triage = seen.get("triage", 0) if seen is not None else 0
            planned = ((sum(seen.values()) + triage) * (1 + repair_rate) + 4 + PURPOSE_CALLS * passes
                       if seen is not None else 0)
            # The purpose exchanges' calls are outside the ceiling (docs/REVIEW.md#목적-교환의-호출과-실패):
            # the ceiling bounds the rest, and they come on top in either bound.
            if (case["id"], variant) in captured and planned - PURPOSE_CALLS * passes < max_calls:
                rules["captured_plan"] += 1
                upper_calls += planned
                upper_cost += sum(upper_of(n * (1 + repair_rate), r) for r, n in seen.items())
                upper_cost += upper_of(triage * (1 + repair_rate), "verify")
                upper_cost += upper_of(2, "contract")
                upper_cost += upper_of(2, "leads")
                upper_cost += upper_of(PURPOSE_CALLS * passes, "investigate")
                add_requests(lambda k: sum(n * (1 + repair_rate) * turns_of(r, k) for r, n in seen.items())
                             + triage * (1 + repair_rate) * turns_of("verify", k) + 4
                             + PURPOSE_CALLS * passes * turns_of("investigate", k))
            else:
                rules["captured_plan" if (case["id"], variant) in captured else "ceiling"] += 1
                upper_calls += max_calls + PURPOSE_CALLS * passes
                upper_cost += ceiling_cost + upper_of(PURPOSE_CALLS * passes, "investigate")
                add_requests(lambda k: max_calls * max(turns_of(r, k) for r in SLICED_ROLES)
                             + PURPOSE_CALLS * passes * turns_of("investigate", k))
            continue
        rules["per_role"] += 1
        for r in BASE_REVIEW_ROLES:
            count = max(1, seen.get(r, 0)) if seen is not None else 1
            upper_calls += count * (1 + repair_rate)
            upper_cost += upper_of(count * (1 + repair_rate), r)
            add_requests(lambda k, count=count, r=r: count * (1 + repair_rate) * turns_of(r, k))
        if passes:
            upper_calls += PURPOSE_CALLS * passes
            upper_cost += upper_of(PURPOSE_CALLS * passes, "investigate")
            add_requests(lambda k: PURPOSE_CALLS * passes * turns_of("investigate", k))
        # A triage slot classifies and verifies its problem groups: each
        # triage call may be followed by one verify call.
        count = max(1, seen.get("triage", 0)) if seen is not None else 1
        upper_calls += 2 * count * (1 + repair_rate)
        if "verify" in explore:
            upper_cost += upper_of(count * (1 + repair_rate), "triage") + upper_of(count * (1 + repair_rate), "verify")
        else:
            upper_cost += count * (1 + repair_rate) * (per_call["triage"] + per_call["verify"]) * margin
        add_requests(lambda k: count * (1 + repair_rate) * (1 + turns_of("verify", k)))
        upper_calls += 2
        upper_cost += upper_of(2, "contract")
        # The whole run's lead follow-up: one request and one repair or retry.
        upper_calls += 2
        upper_cost += upper_of(2, "leads")
        add_requests(lambda k: 4)
    out = {"variants": n, "basis": basis, "margin": margin, "repair_rate": repair_rate, "max_calls": max_calls,
           "slices_unknown": slices_unknown, "prices_microusd_per_token": {"input": price_in, "output": price_out},
           "effort": effort,
           "per_call_microusd": per_call, "calls_per_variant": rates,
           "expected": {"calls": round(expected_calls, 1), "ledger_microusd": int(expected_cost)},
           "upper": {"calls": int(upper_calls + 0.999), "ledger_microusd": int(upper_cost)},
           "upper_rules": dict(rules)}
    if explore:
        # A call is one product call; an exploring call makes several upstream requests (turns),
        # and the relay's request limit counts requests.
        out["upper"]["requests"] = int(upper_requests + 0.999)
        out["expected"]["requests"] = round(expected_requests, 1)
        # Admission of an exploring variant (docs/EVALUATION.md#표본과-예산, the Messages-front decision): the
        # upper is a worst-case assumption no real conversation approaches, so the gate admits on
        # ADMISSION_FACTOR x expected and the largest single turn instead; the relay's hard cap
        # stays the only guarantee. Requests: the planned calls at their expected turns.
        out["admission"] = {"ledger_microusd": int(ADMISSION_FACTOR * expected_cost),
                            "requests": int(admission_requests + 0.999), "factor": ADMISSION_FACTOR,
                            "rule": "expected x factor and the largest single-turn reservation must fit; "
                                    "only the relay hard cap is a guarantee"}
        out["exploration"] = {
            "roles": sorted(explore), "budget": resolved_explore_budget(budget.get("model_explore_budget")),
            "rates_nanousd_per_token": front, "per_call": explore,
            # The relay --max-input-bytes these calls need (run refuses a relay below it).
            "max_input_bytes": front_input_bytes(budget),
            "note": ("upper: every turn of an exploring call priced at the 5-minute cache write rate (no cache hit "
                     "assumed), the conversation at its most turns (tool_calls + grace + 2), every turn after the "
                     "first carrying the whole exploration byte budget and every earlier turn's output, times "
                     "margin; expected: an estimate, not a guarantee, that assumes each turn reads the previous "
                     "turn's prompt from the cache and writes only what it adds")}
    if continuations:
        factor = 1 + continuations
        out["upper"]["ledger_microusd"] *= factor
        if "requests" in out["upper"]:
            out["upper"]["requests"] *= factor
        out["cap_continuations"] = {"requests_per_cap_stop": continuations, "factor": factor,
                                    "note": "OpenCode 2.x sends this many continuation requests after an answer "
                                            "the output cap stopped, each reserved and charged on its own"}
    if budget:
        out["agent_budget"] = budget
    if role_settings or (budget or {}).get("model_effort"):
        out["role_efforts"] = {r: role_effort(r) for r in roles}
    above = sorted({role_effort(r) for r in roles} - {"low"})
    if above:
        assumed = ", ".join(f"{r} {out_assumed(r)}" for r in roles if role_effort(r) != "low")
        out["effort_note"] = (f"effort {'/'.join(above)}: calls priced from constants or history input sizes assume "
                              f"these output tokens each (a planning assumption): {assumed}; usage recorded in "
                              "history is used as measured and understates a run above its own effort")
    return out


# OpenCode 2.x continues an answer the output cap stopped with two more requests before it gives
# up (measured with 2.4.5 against scripts/fake_model_upstream.py --mode capped; docs/REVIEW.md#opencode-2x).
OPENCODE_CAP_CONTINUATIONS = 2


def opencode_continuations(executable):
    """The continuation requests of a cap stop through this OpenCode executable: 0 for 1.x,
    OPENCODE_CAP_CONTINUATIONS for 2.x and later and for an answer that names no release (the
    conservative case). None: no executable given (a plan without --opencode), 0."""
    if not executable:
        return 0
    with tempfile.TemporaryDirectory(prefix="opencode-version-") as home:
        env = {"HOME": home, "TMPDIR": home, "PATH": "/usr/bin:/bin", "OPENCODE_DISABLE_AUTOUPDATE": "1"}
        try:
            out = subprocess.run([executable, "--version"], env=env, cwd=home, capture_output=True, text=True,
                                 timeout=30, check=False).stdout
        except (OSError, subprocess.TimeoutExpired):
            return OPENCODE_CAP_CONTINUATIONS
    m = re.fullmatch(r"(?:opencode )?v?([0-9]{1,4})\.[0-9]{1,4}\.[0-9]{1,6}([-+.][0-9A-Za-z.-]{1,40})?", out.strip())
    return 0 if m and int(m.group(1)) < 2 else OPENCODE_CAP_CONTINUATIONS


def budget_gate(est, report, reserve_microusd, request_reserve, largest=0):
    """Refusal reasons (empty when the batch may start). largest: the largest single-request
    reservation of the run (largest_reservation). The relay reserves it before a call however
    little the call then costs, so even a plan within the estimate is refused at its first large
    call when the remaining budget cannot hold that reservation.

    On a test ledger (a relay started with --test-upstream, upstream test-loopback) the amount
    estimate is not compared: every request settles at the fake upstream's usage, so the estimate
    is no spend there (dry_run_spend). The relay still reserves before each request and counts
    every request, so the largest single reservation and the request count are checked as on a
    real ledger."""
    reasons = []
    if report.get("halted"):
        reasons.append("relay_halted")
    remaining = report["remaining_microusd"] - reserve_microusd
    # An exploring run is admitted on its admission figure (expected x ADMISSION_FACTOR); any
    # other run on its upper, as before.
    gate, name = (est["admission"], f"expected x {est['admission']['factor']}") if "admission" in est \
        else (est["upper"], "upper estimate")
    if gate["ledger_microusd"] > remaining and not dry_run_spend(report):
        reasons.append(f"{name} {gate['ledger_microusd']} microUSD exceeds remaining "
                       f"{report['remaining_microusd']} minus reserve {reserve_microusd}")
    elif largest > remaining:
        reasons.append(f"remaining {report['remaining_microusd']} minus reserve {reserve_microusd} microUSD does not "
                       f"cover the largest single-request reservation {largest} microUSD the relay makes for these "
                       "output caps and request budget (2 x worst-case input and output plus a fixed amount)")
    left = report["max_requests"] - report["requests"] - request_reserve
    # An exploring call makes one request per turn: those are counted when a role explores.
    requests = gate.get("requests", gate["calls"] if "calls" in gate else est["upper"]["calls"])
    if requests > left:
        need = report["requests"] + requests + request_reserve
        reasons.append(f"{name} {requests} requests exceeds the ledger's remaining "
                       f"{report['max_requests'] - report['requests']} minus reserve {request_reserve}: "
                       f"start a new relay ledger with --max-requests {need} (at most 5000 with --messages-front)")
    return reasons


def dry_run_spend(report):
    """Whether a ledger --report is a test ledger: its charges are the fake upstream's usage, not
    the estimate's amounts (budget_gate)."""
    return report.get("upstream") == "test-loopback"


def parse_usd(text):
    from decimal import Decimal
    value = Decimal(text)
    if value < 0:
        raise SystemExit("negative amount")
    return int(value * 1_000_000)


# ---------------------------------------------------------------- results

def read_rows(batch):
    path = Path(batch) / "rows.jsonl"
    if not path.exists():
        return []
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def append_row(batch, row):
    with open(Path(batch) / "rows.jsonl", "a", encoding="utf-8") as handle:
        handle.write(canonical(row) + "\n")
        handle.flush()
        os.fsync(handle.fileno())


def records_of(batch, key):
    out = []
    directory = Path(batch) / "records" / key
    if directory.is_dir():
        for f in sorted(directory.glob("*.json")):
            doc = json.loads(f.read_bytes())
            if "stage" in doc and "calls" in doc:
                out.append(doc)
    return out


def review_outcome(report):
    """Why model review did or did not run, from task states only. A failed secret screen (:
    every review role skipped_policy/secret_screen_failed) is a platform policy outcome, not a
    model failure, and is reported as its own value."""
    review = [t for t in report["tasks"] if str(t.get("key", "")).startswith("review.")]
    reasons = {t.get("reason") for t in review}
    if any(t.get("status") == "skipped_policy" and t.get("reason") == "secret_screen_failed" for t in review):
        return "secret_screen_failed"
    if report["coverage"]["ai_review"]["status"] == "performed":
        return "performed"
    for reason in ("model_source_not_approved", "review_input_unavailable"):
        if reason in reasons:
            return reason
    return "not_performed:" + str(report["coverage"]["ai_review"].get("reason") or "unknown")


def review_invalid(current, delta, outcome):
    """Why a review-condition variant is excluded from the metrics, in precedence order. A failed
    secret screen means the model never ran: counting the variant would score a policy outcome as a
    model miss, so it is excluded and counted under its own reason."""
    if current:
        return current  # source_changed is kept over any later reason
    if delta["blocked"]:
        return "blocked_answer_leak"
    if set(delta["refused"]) & set(BUDGET_REFUSALS):
        return "budget_refused"
    if "invalid_reasoning_effort" in delta.get("rejected", ()):
        return "effort_refused"  # the relay refused the configured effort: the review never ran
    if set(delta.get("rejected", ())) - {"invalid_reasoning_effort"}:
        # The Messages front refused a turn before spending (outside its rules, or a conversation
        # it cannot attribute): that exploring call ended as a failure the relay caused.
        return "relay_rejected"
    if any(q.get("status") == "refusal" for q in delta.get("requests", ())):
        # The model declined a request (stop_reason refusal, charged its reservation): that call
        # failed for a reason the review's input did not cause.
        return "model_refusal"
    if delta.get("echo_unverified"):
        return "answer_echo_unverified"
    if outcome == "secret_screen_failed":
        return "secret_screen_failed"
    return None


def lead_followups(report):
    """The report's lead follow-up counters (builder 26), None when the report
    has none (an earlier builder, or no follow-up planned)."""
    block = (report.get("code_review") or {}).get("lead_followups")
    if not isinstance(block, dict):
        return None
    out = {k: block.get(k, 0) for k in LEAD_COUNTS}
    out.update({k: dict(sorted((block.get(k) or {}).items())) for k in LEAD_MAPS})
    return out


def exploration(report):
    """The report's read-only exploration counts (builder 27,
    docs/REPORT.md#모델-직접-읽기), None when no call explored."""
    block = (report.get("code_review") or {}).get("exploration")
    return block if isinstance(block, dict) else None


def summarize_report(report, records):
    """Structured facts of one published report (no LLM narrative is used)."""
    tasks = [{k: t.get(k) for k in ("key", "status", "reason", "required_for_verdict")} for t in report["tasks"]]
    gaps = sorted({t["key"] + ":" + str(t.get("reason")) for t in report["tasks"]
                   if t.get("status") in ("unsupported", "skipped_policy", "failed")})
    calls = report["coverage"].get("review_calls", [])
    usage, seen, exploring = Counter(), set(), []
    for r in records:
        for c in r.get("calls", []):
            key = (c.get("request_sha256"), c.get("attempt"), c.get("role"))
            if key in seen:
                continue
            seen.add(key)
            if c.get("turns"):
                # An exploring call (docs/REVIEW.md#인용과-기록): its turns and tool calls.
                exploring.append({"role": c.get("role"), "turns": c["turns"], "tool_calls": len(c.get("tool_calls") or [])})
            u = c.get("usage") or {}
            for k in ("input", "output"):
                if isinstance(u.get(k), int):
                    usage[k] += u[k]
    limitations = sorted({m for r in records for m in r.get("limitations", [])})
    tools = [{k: row.get(k) for k in ("task_key", "analyzer", "tool_version", "exit_class", "processed_files",
                                       "files_in_scope")} for row in report["coverage"].get("tools", [])]
    out = {"status": report["status"], "quality_verdict": report.get("quality_verdict"),
           "ai_review": report["coverage"]["ai_review"]["status"], "review_outcome": review_outcome(report),
           "summary": report["summary"],
           "llm_exposed_files": report["coverage"].get("llm_exposed_files"),
           "tool_processed_files": report["coverage"].get("tool_processed_files"),
           "tasks": tasks, "gaps": gaps, "tools": tools,
           # The effort a call sent is in the row only when the call sent one (as in the report).
           "review_calls": [{**{k: c.get(k) for k in ("role", "task_key", "outcome", "pack_id", "pack_version", "pack_sha256", "model",
                                                      "opencode_version")}, **({"effort": c["effort"]} if c.get("effort") else {}),
                             **({"purpose": c["purpose"]} if c.get("purpose") else {})}
                            for c in calls],
           "calls": len(calls), "usage": dict(usage), "record_limitations": limitations,
           "report_limitations": report.get("limitations", []), "lead_followups": lead_followups(report),
           "exploration": exploration(report), "review_limits": review_limits(report)}
    if exploring:
        out["exploring_calls"] = exploring
    # The review comparison candidates the records say were on, and what each did
    # (docs/REPORT.md#조사-분리와-보충-후보); absent when none was.
    named = report["coverage"]["ai_review"].get("review_options")
    if named:
        out["review_options"] = named
        out["review_option_counts"] = (report.get("code_review") or {}).get("review_options")
    return out


def review_limits(report):
    """What the call ceiling and the slot limit left out of the review, from the report's review
    ledger (docs/REPORT.md#모듈별-검토-장부): the ledger's calls and ceiling, the review tasks the
    ceiling refused (budget_exhausted), the primary slots it refused, the files no slot reached
    because of the ceiling (files_budget_exhausted) and of the slot limit (files_not_planned,
    review_slice_limit), and the remaining lines of each of those two reasons. None without a
    ledger."""
    book = (report.get("code_review") or {}).get("ledger")
    if not isinstance(book, dict):
        return None
    lines = Counter()
    for f in book.get("files") or []:
        for r in f.get("remaining") or []:
            if r.get("reason") in ("review_slice_limit", "review_budget_exhausted"):
                lines[r["reason"]] += r["end_line"] - r["start_line"] + 1
    modules = book.get("modules") or []
    return {"calls_used": book.get("calls_used"), "max_calls": book.get("max_calls"),
            "tasks_budget_exhausted": sum(1 for t in report["tasks"] if t.get("status") == "budget_exhausted"),
            "primary_slots_budget_exhausted": book.get("primary_slots_budget_exhausted", 0),
            "files_budget_exhausted": sum(m.get("files_budget_exhausted", 0) for m in modules),
            "review_slice_limit": sum(m.get("files_not_planned", 0) for m in modules),
            "review_slice_limit_lines": lines["review_slice_limit"],
            "review_budget_exhausted_lines": lines["review_budget_exhausted"]}


def review_options_mismatch(row, budget):
    """The arm's review comparison candidates (the agent_budget switches) against those the
    report's records name: None when they agree or the review left no record to name them, else
    a description. A report naming other options measured another arm."""
    want = sorted(name.removeprefix("model_") for name in REVIEW_OPTION_SWITCHES if (budget or {}).get(name))
    got = row.get("review_options") or []
    if got == want or not any(c.get("pack_sha256") for c in row.get("review_calls") or []):
        return None
    return f"arm {want or 'none'}, report {got or 'none'}"


# ---------------------------------------------------------------- run

def tool_specs(values):
    out = {}
    for value in values or []:
        name, sep, path = value.partition("=")
        if not sep or not name or not os.path.isabs(path):
            raise SystemExit(f"--tool expects NAME=/absolute/path, got {value!r}")
        if not os.path.isfile(path):  # the agent checks the rest (JS entry scripts run under --node)
            raise SystemExit(f"--tool {name}: not a regular file")
        out[name] = path
    return out


# Names in a tool detection result that are no analyzer flag: git sources and the model are
# configured elsewhere (the review condition passes --opencode itself), gh has no agent flag.
NOT_AGENT_TOOLS = ("go", "git", "gh", "opencode")
# go_settings keys of the detection result and the agent flags of the Go dependency fetch.
GO_SETTING_FLAGS = (("goproxy", "go-proxy"), ("gosumdb", "go-sumdb"), ("goprivate", "go-private"),
                    ("gonoproxy", "go-noproxy"), ("gonosumdb", "go-nosumdb"))


def resolve_tools(doc, explicit, go=None, go_mod_cache=None, switches=()):
    """The agent's tool configuration from a tool detection result (`codeye tools --json`, the
    service's <state_dir>/tools.json; docs/ANALYZERS.md#도구-찾기) merged like toolfind.Resolve:
    an explicit --tool / --go / --go-mod-cache wins, otherwise a `found` tool is used and any other
    status is left out (the agent then reports the analyzer as not configured). Like the service,
    --python-both-type-checkers is added when mypy and pyright are both configured, and with
    --agent-flag dependency-fetch the user's npm registry and Go download settings of the result
    become the fetch flags. Returns {"go", "go_mod_cache", "tools", "switches", "extra_args",
    "discovery"} where discovery records what came from the file."""
    if doc.get("schema_version") != "0.1" or not isinstance(doc.get("tools"), list):
        raise SystemExit("--tools-json is not a codeye tools --json result (schema_version 0.1)")
    found, missing = {}, {}
    for t in doc["tools"]:
        name = t.get("name")
        if t.get("status") == "found" and t.get("path") and os.path.isabs(t["path"]):
            found[name] = t["path"]
        else:
            missing[name] = t.get("status")
    tools = {k: v for k, v in found.items() if k not in NOT_AGENT_TOOLS}
    tools.update(explicit)
    go = go or found.get("go")
    if not go_mod_cache and go:
        go_mod_cache = doc.get("go_mod_cache")
    switches = set(switches)
    if tools.get("mypy") and tools.get("pyright"):
        switches.add("python-both-type-checkers")
    extra = []
    if "dependency-fetch" in switches:
        if doc.get("npm_registry"):
            extra += ["--npm-registry", doc["npm_registry"]]
        for key, flag in GO_SETTING_FLAGS:
            value = (doc.get("go_settings") or {}).get(key)
            if value:
                extra += ["--" + flag, value]
    discovery = {"detected_at": doc.get("detected_at"),
                 "used": sorted(k for k in found if k not in NOT_AGENT_TOOLS and k not in explicit)
                 + (["go"] if found.get("go") and go == found.get("go") else []),
                 "overridden": sorted(k for k in explicit if k in found),
                 "not_used": sorted(k for k in NOT_AGENT_TOOLS if k in found and k != "go"),
                 "missing": {k: v for k, v in sorted(missing.items())},
                 "go_mod_cache": bool(go_mod_cache) and go_mod_cache == doc.get("go_mod_cache"),
                 "fetch_settings": [a[2:] for a in extra if a.startswith("--")]}
    return {"go": go, "go_mod_cache": go_mod_cache, "tools": tools, "switches": sorted(switches),
            "extra_args": extra, "discovery": discovery}


def analyzer_tool_args(go, go_mod_cache, tools, switches, extra_args):
    """The analyzer tool part of the agent arguments: --go, --go-mod-cache, the tool flags in name
    order, the agent switches and the fetch settings. fixtures/tool-resolution/cases.json holds this
    and the service's agent arguments (cmd/codeye agentArgv) to the same detection results."""
    out = ["--go", go] if go else []
    if go_mod_cache:
        out += ["--go-mod-cache", go_mod_cache]
    for k, v in sorted(tools.items()):
        out += ["--" + k, v]
    return out + ["--" + s for s in switches] + list(extra_args)


def help_flags(binary):
    """Option names in the usage lines of `codeye agent --help` (the agent itself rejects unknown ones)."""
    import re
    text = subprocess.run([str(binary), "agent", "--help"], capture_output=True, text=True, timeout=30).stdout
    usage, inside = [], False
    for line in text.splitlines():
        stripped = line.strip()
        if stripped.startswith("codeye "):
            inside = stripped.startswith("codeye agent ")
        elif not stripped.startswith("["):
            inside = False  # the description under the usage lines
        if inside:
            usage.append(line)
    return set(re.findall(r"--([a-z][a-z0-9-]*)", "\n".join(usage)))


# Accepted ranges of codeye agent --review-request-bytes / --review-output-tokens. They mirror
# MinRequestBytes..MaxRequestBytes and MinOutputTokens..MaxOutputTokens in
# internal/worker/opencode/client.go; test_quality_eval fails when those constants change.
REQUEST_BYTES_RANGE = (40000, 1 << 20)
OUTPUT_TOKENS_RANGE = (1536, 65536)
# A role's output cap (opencode.MaxRoleOutputTokens, the review budget's largest output): above
# 32000 the product raises OpenCode's maximum for that call, so the cap is what the request carries.
ROLE_OUTPUT_TOKENS_RANGE = (1536, 65536)
DEFAULT_REQUEST_BYTES = 262144  # opencode.DefaultRequestBytes
# Read-only exploration (docs/REVIEW.md#모델-직접-읽기): the roles whose calls may read the snapshot
# themselves and explore.Budget's (default, low, high) per field (internal/worker/explore/explore.go;
# test_quality_eval fails when those constants change). A call records at most 96 tool calls, so
# tool_calls + grace + 1 may not exceed that.
EXPLORE_ROLES = ("investigate", "verify")
EXPLORE_BUDGET = {"tool_calls": (24, 1, 96), "bytes": (96 << 10, 1024, 512 << 10), "read_lines": (200, 1, 1000),
                  "read_bytes": (16 << 10, 256, 40 << 10), "grace": (2, 1, 10)}
EXPLORE_MAX_TOOL_CALLS = 96
# Room an exploring call's turn takes besides the request and the served source: the tool
# definitions, tool calls and thinking blocks (opencode frontOverheadTokens, declared as context).
# The relay's --max-input-bytes must hold the request budget with OpenCode's messages, the
# exploration bytes and this room, since the Messages front bounds a turn's whole body by it.
FRONT_OVERHEAD_BYTES = 256 << 10
# Tokens one turn's tool calls and results add to the next turn's input besides the served source
# and the turn's output (tool_use blocks, tool_result framing, line numbers). A planning allowance,
# not a measurement.
FRONT_TURN_TOKENS = 512
# The agent settings an arm of a comparison may change (docs/EVALUATION.md#비교-실행): reasoning
# effort and read-only exploration, model-wide and per role. Everything else of a review batch
# (model, pack, corpus, selection, ceilings, relay limits, analyzers) must be the same in every arm.
# The comparison candidates of the review (codeye agent --model-investigation-split and the others;
# docs/REVIEW.md#조사-분리와-보충-후보): boolean agent options, each an arm switch.
REVIEW_OPTION_SWITCHES = ("model_investigation_split", "model_investigation_perspectives",
                          "model_repository_map", "model_review_supplements")
# The candidates that add an exchange to the whole-run investigation, each with its own share of
# PURPOSE_CALLS calls (its request and one repair).
PURPOSE_SWITCHES = ("model_investigation_split", "model_investigation_perspectives")
PURPOSE_CALLS = 2
# Why a variant whose report names other comparison candidates than its arm is not measured.
REVIEW_OPTIONS_MISMATCH = "review_options_mismatch"
ARM_SWITCHES = ("model_effort", "model_explore", "model_explore_budget", *REVIEW_OPTION_SWITCHES, "model_review_path",
                "model_recheck_static_off")

# The review paths (codeye agent --model-review-path; docs/REVIEW.md#검토-경로). excerpt is the
# default and is never recorded, so a run without the option keeps its agent arguments.
REVIEW_PATHS = ("excerpt", "direct", "auto")
ARM_ROLE_SWITCHES = ("effort", "explore")
# The effort a Claude model runs at when a request on the Messages front names none (the request
# omits output_config.effort): the provider's default, per the Anthropic effort documentation
# (platform.claude.com/docs/en/build-with-claude/effort, read 2026-12-02).
PROVIDER_DEFAULT_EFFORT = {"claude-sonnet-5-5": "high", "claude-opus-5-5": "medium"}
# An exploring variant is admitted when its expected cost times this fits the remaining budget
# (docs/EVALUATION.md#표본과-예산); only the relay's hard cap is a guarantee.
ADMISSION_FACTOR = 3


def explore_budget(text):
    """--model-explore-budget: a JSON object of explore.Budget fields (0 or omitted: the default)."""
    try:
        value = json.loads(text)
    except ValueError:
        raise SystemExit("--model-explore-budget must be a JSON object") from None
    if not isinstance(value, dict):
        raise SystemExit("--model-explore-budget must be a JSON object of " + ", ".join(EXPLORE_BUDGET))
    for key, v in value.items():
        if key not in EXPLORE_BUDGET:
            raise SystemExit(f"--model-explore-budget: unknown field {key!r} ({', '.join(EXPLORE_BUDGET)})")
        _, low, high = EXPLORE_BUDGET[key]
        if not isinstance(v, int) or isinstance(v, bool) or not (v == 0 or low <= v <= high):
            raise SystemExit(f"--model-explore-budget: {key} must be {low}..{high} (0: the default), got {v!r}")
    resolved = resolved_explore_budget(value)
    if resolved["tool_calls"] + resolved["grace"] + 1 > EXPLORE_MAX_TOOL_CALLS:
        raise SystemExit(f"--model-explore-budget: tool_calls + grace + 1 must not exceed {EXPLORE_MAX_TOOL_CALLS}")
    return value


def resolved_explore_budget(value):
    """explore.Budget.Resolved: every zero or omitted field at its default."""
    return {k: (value or {}).get(k) or default for k, (default, _, _) in EXPLORE_BUDGET.items()}


def exploring_roles(budget):
    """The roles whose calls explore under these settings: --model-explore turns on every role that
    can (investigate, verify) and a role's explore in --model-roles wins over it."""
    budget = budget or {}
    roles = budget.get("model_roles") or {}
    return tuple(r for r in EXPLORE_ROLES if (roles.get(r) or {}).get("explore", bool(budget.get("model_explore"))))


def front_input_bytes(budget):
    """The --max-input-bytes a relay needs for these settings' exploring calls: a turn carries the
    request (with OpenCode's messages), the served source and the front's room."""
    import model_budget_relay as gateway
    request = (budget or {}).get("review_request_bytes") or DEFAULT_REQUEST_BYTES
    source = resolved_explore_budget((budget or {}).get("model_explore_budget"))["bytes"]
    return request + gateway.OPENCODE_MESSAGE_BYTES + source + FRONT_OVERHEAD_BYTES


def relay_front(relay):
    """The front a relay serves every review call on (its ready file): "messages" when it declares
    the Messages front (model_budget_relay --messages-front), "chat_tools" when it serves a
    self-served model (--served-model: chat completions that may declare the platform's tools,
    nothing priced), else "chat_completions"."""
    declared = (relay or {}).get("tool_round_trips")
    return declared if declared in ("messages", "chat_tools") else "chat_completions"


# The rates of a self-served model: nothing is priced, so every estimate and gate sees zero spend
# (the request limit still applies).
SERVED_RATES = dict.fromkeys(("input", "cache_write_5m", "cache_write_1h", "cache_read", "output"), 0)


def self_served_record(relay, relay_info):
    """What a batch on a self-served relay records beside its model: that the run was unmetered, the
    provider and model served (never the endpoint nor the key), and which checks of the budget
    relay applied to it. {} for a metered relay."""
    if (relay or {}).get("front") != "chat_tools":
        return {}
    return {"unmetered": True, "served": relay["served"], "relay_script_sha256": relay_info.get("script_sha256"),
            "relay_checks": {
                "answer_list_scan": True, "text_only_rebuild": True, "output_cap": True,
                "one_request_at_a_time": True, "tools_limited_to_platform_tools": True,
                "tools_declared_on_exploring_requests_recorded": True, "conversation_and_turn_recorded": True,
                "ledger": "durable, unpriced (every request charged 0)",
                "budget_reservation": False, "price_pinned_upstream": False,
                "reply_model_name_checked": False}}


def front_prices(rates):
    """(input, output) microUSD per token a call on the Messages front is priced at outside an
    exploring conversation: every input token at the 5-minute cache write rate (the relay reserves
    so), output at its rate."""
    return (rates["cache_write_5m"] / 1000, rates["output"] / 1000)


def model_name(model):
    return model.split("/", 1)[1] if model and "/" in model else model


def run_effort(front, model, ledger_effort_value):
    """The effort a call that names none runs at: on the Messages front the request names none and
    the provider's default applies; on the chat front the relay's (the ledger's) default."""
    if front == "messages":
        return PROVIDER_DEFAULT_EFFORT[model_name(model)]
    return ledger_effort_value


def run_pricing(budget, relay, report):
    """(prices, effort, front rates) a review run is estimated at: the ledger's worst-case prices
    and effort on the chat front; on the Messages front (the relay declares it) every input token
    at the 5-minute cache write rate and the provider's default effort for calls that name none
    (the request names none, so the ledger's --effort does not apply)."""
    front = relay_front(relay)
    if front == "chat_tools":
        if report.get("relay_front") != "chat_tools" or not report.get("unmetered"):
            raise SystemExit("the relay declares a self-served model but its ledger is not a self-served one")
        # Nothing is priced; the effort of a call that names none is the endpoint's own.
        return (0, 0), "low", dict(SERVED_RATES)
    rates = front_rates(budget, relay.get("model"), messages_front=front == "messages")
    prices = ledger_prices(report)
    if front == "messages":
        if report.get("relay_front") != "messages":
            raise SystemExit("the relay declares the Messages front but its ledger was not started with it")
        prices = front_prices(rates)
    return prices, run_effort(front, relay.get("model"), ledger_effort(report)), rates


def front_rates(budget, model, messages_front=False):
    """The per-kind token rates (nanoUSD per token) a run is priced at on the Messages front: when a
    role explores, or every call goes through a relay that declares the front (messages_front).
    None otherwise. Exploring calls go through a Claude relay's Messages front only, so any other
    model, or no model to price at, is refused here."""
    explorers = exploring_roles(budget)
    if not explorers and not messages_front:
        return None
    import model_budget_relay as gateway
    name = model_name(model)
    if name not in gateway.TOKEN_RATES_NANOUSD:
        raise SystemExit(f"calls on the Messages front ({', '.join(explorers) or 'every role'}) go through a Claude "
                         f"relay only ({', '.join(gateway.TOKEN_RATES_NANOUSD)}); "
                         + (f"the model is {name}" if name else "give --model codeye-gateway/<claude model> or --ledger"))
    need = front_input_bytes(budget)
    if need > gateway.HARD_MAX_INPUT_BYTES:
        raise SystemExit(f"exploring calls need a relay --max-input-bytes of {need}, above its largest "
                         f"{gateway.HARD_MAX_INPUT_BYTES}: lower --review-request-bytes or the exploration bytes")
    return gateway.TOKEN_RATES_NANOUSD[name]


def arm_split(budget):
    """(fixed, switches) of agent_budget: the registered switches an arm may change and the rest."""
    fixed, switches = {}, {}
    for key, value in (budget or {}).items():
        if key == "model_roles":
            for role, setting in value.items():
                for k, v in setting.items():
                    side = switches if k in ARM_ROLE_SWITCHES else fixed
                    side.setdefault("model_roles", {}).setdefault(role, {})[k] = v
        else:
            (switches if key in ARM_SWITCHES else fixed)[key] = value
    return fixed, switches


def arm_differences(a, b):
    """The fixed settings in which two arms differ (empty when they may be compared)."""
    return sorted(k for k in set(a) | set(b) if a.get(k) != b.get(k))


def arm_of_run(args, budget, plan, pack, corpus, build_root, timeout_s, effort, relay_info, forbidden, tools,
               switches, extra_args, upstream=None):
    """The arm a review batch is (manifest `arm`): the settings it holds fixed (model, pack and the
    commit it was built from, corpus and selection, ceilings, relay limits, the relay's front,
    script and token rates, the upstream kind (fake or real), the default effort, analyzers,
    answer blocking), the registered switches it sets (arm_split) and the per-role output cap and
    time limit those give (arm_role_limits)."""
    from eval_harness import file_sha256
    fixed_budget, arm_switches = arm_split(budget)
    analyzers = canonical(sorted((k, file_sha256(v)) for k, v in {**tools, "go": args.go}.items()) + list(switches)
                          + list(extra_args))
    return {"fixed": {"model": args.model, "pack_digest": pack["tree_digest"],
                      "build_commit": checkout_state(build_root).get("commit"), "corpus_digest": corpus.digest,
                      "variants": [key_of(c["id"], v, r) for c, v, r in plan], "dry_run": bool(args.dry_run),
                      "review_max_calls": args.review_max_calls, "timeout_seconds": timeout_s, "ledger_effort": effort,
                      "agent_budget": fixed_budget,
                      "relay_limits": {k: relay_info.get(k) for k in ("max_output_tokens", "max_input_bytes",
                                                                      "upstream_deadline_s")},
                      # One transport for every arm: the front all calls went through, the relay
                      # script, its per-kind rates and whether the upstream was the fake.
                      "relay_front": relay_front(relay_info), "relay_script_sha256": relay_info.get("script_sha256"),
                      "token_rates_sha256": relay_info.get("token_rates_sha256"), "upstream": upstream,
                      "analyzers": hashlib.sha256(analyzers.encode()).hexdigest(),
                      "repo_code_grant": not args.no_repo_code_grant, "toolchain_path": args.toolchain_path,
                      "answer_list": [forbidden["sha256"], forbidden["allow_model_echo"]]},
            "switches": arm_switches,
            # Derived from the switches and the fixed settings, not compared: the cap each role's
            # calls send and their time limit.
            "role_limits": arm_role_limits(budget, timeout_s, relay_info.get("model") or args.model)}


def arm_refusal(arm, others):
    """Refusal reasons when this arm differs from the arms of the batches named by --arm-of in
    anything but the registered switches: the arms are compared, so a difference elsewhere would be
    read as the switches' effect."""
    reasons = []
    for other in others or []:
        doc = json.loads((Path(other) / "manifest.json").read_text())
        if not isinstance(doc.get("arm"), dict):
            reasons.append(f"--arm-of {other}: that batch records no arm (a review batch of this runner)")
            continue
        diff = arm_differences(doc["arm"]["fixed"], arm["fixed"])
        if diff:
            reasons.append(f"--arm-of {other}: the arms differ in {', '.join(diff)}; arms may differ only in "
                           f"{', '.join(ARM_SWITCHES)} and the roles' {', '.join(ARM_ROLE_SWITCHES)}")
    return reasons


COMPARISON_NAME = re.compile(r"[a-z0-9][a-z0-9._-]{0,63}")


def comparison_file(results_root, name):
    return Path(results_root) / "comparisons" / (name + ".json")


def comparison_arms(results_root, name, batch):
    """(name, earlier arm batch dirs) of the comparison `run --comparison NAME` joins: the first arm
    declares it, every later one is checked against the arms already in it (arm_refusal). (None, [])
    without --comparison."""
    if not name:
        return None, []
    if not COMPARISON_NAME.fullmatch(name):
        raise SystemExit("--comparison: a name of lower-case letters, digits, '.', '_' and '-'")
    path = comparison_file(results_root, name)
    arms = json.loads(path.read_text())["arms"] if path.exists() else []
    if batch in arms:
        raise SystemExit(f"--comparison {name}: batch {batch} is already an arm of it")
    return name, [Path(results_root) / a for a in arms]


def register_comparison(results_root, name, batch):
    """Add a started arm to its comparison (results_root/comparisons/NAME.json)."""
    path = comparison_file(results_root, name)
    path.parent.mkdir(mode=0o700, exist_ok=True)
    doc = json.loads(path.read_text()) if path.exists() else {"name": name, "declared_at": now(), "arms": []}
    doc["arms"].append(batch)
    write_json(path, doc)


def comparison_refusal(batches, arms=False):
    """Why `score` refuses these batches as one result (empty when it may score them). When any of
    two or more review batches names a comparison, or --arms is given, they are arms: they must
    be the checked arms of one declared comparison (`run --comparison NAME`), each using one relay
    front. Review batches that name no comparison (a pack revision or build comparison, or
    batches from before comparisons were declared) and tools batches are scored as before."""
    docs = [(b, json.loads((Path(b) / "manifest.json").read_text())) for b in batches]
    review = [(b, d) for b, d in docs if d.get("condition") == "review"]
    if len(review) < 2 or not (arms or any((d.get("comparison") or {}).get("name") for _, d in review)):
        return []
    reasons = []
    names = {(d.get("comparison") or {}).get("name") for _, d in review}
    for b, d in review:
        c = d.get("comparison") or {}
        if not c.get("name") or not c.get("checked"):
            reasons.append(f"{b}: not a checked arm of a declared comparison (run --comparison NAME)")
        apis = sorted(((d.get("spend") or {}).get("requests_by_api") or {}))
        if len(apis) > 1:
            reasons.append(f"{b}: its requests used more than one relay front ({', '.join(apis)})")
    if len(names) > 1:
        reasons.append("the batches belong to different comparisons: " + ", ".join(sorted(map(str, names))))
    if not reasons:
        first, *rest = [b for b, _ in review]
        reasons += arm_refusal(dict(review)[first]["arm"], rest)
    return reasons


def agent_budget(args):
    """The operator request budget and model settings given on the command line as
    {"review_request_bytes": N, "review_output_tokens": N, "model_effort": LEVEL, "model_roles":
    {ROLE: {...}}} (only the given ones), or None when none was given (the product default applies
    and nothing is passed or recorded). The model settings are the agents' --model-effort and
    --model-roles (docs/REVIEW.md#역할별-모델-설정)."""
    out = {}
    for name, (low, high) in (("review_request_bytes", REQUEST_BYTES_RANGE),
                              ("review_output_tokens", OUTPUT_TOKENS_RANGE)):
        value = getattr(args, name, None)
        if value is None:
            continue
        if not low <= value <= high:
            raise SystemExit(f"--{name.replace('_', '-')} must be {low}..{high}, got {value}")
        out[name] = value
    effort = getattr(args, "model_effort", None)
    if effort is not None:
        if effort not in EFFORT_OUTPUT_TOKENS:
            raise SystemExit(f"--model-effort must be one of {', '.join(EFFORT_OUTPUT_TOKENS)}, got {effort!r}")
        out["model_effort"] = effort
    roles = getattr(args, "model_roles", None)
    if roles is not None:
        out["model_roles"] = role_settings(roles)
    # Read-only exploration (codeye agent --model-explore, --model-explore-budget); recorded only
    # when given, so a run without it keeps its earlier agent arguments and registry key.
    if getattr(args, "model_explore", False):
        out["model_explore"] = True
    text = getattr(args, "model_explore_budget", None)
    if text is not None:
        out["model_explore_budget"] = explore_budget(text)
        if not exploring_roles(out):
            raise SystemExit("--model-explore-budget applies only when a role explores (--model-explore, or "
                             "explore in --model-roles)")
    # The review comparison candidates; recorded only when given, like exploration.
    for name in REVIEW_OPTION_SWITCHES:
        if getattr(args, name, False):
            out[name] = True
    path = getattr(args, "model_review_path", None)
    if path is not None and path not in REVIEW_PATHS:
        raise SystemExit(f"--model-review-path must be one of {', '.join(REVIEW_PATHS)}, got {path!r}")
    # auto is the agents' default: unset or auto passes nothing, like a configuration without the key.
    if path and path != "auto":
        out["model_review_path"] = path
    # The direct path's recheck of static analysis results is on by default; only turning it off
    # is recorded (docs/REVIEW.md#정적-분석-결과-다시-확인).
    if getattr(args, "model_recheck_static_off", False):
        out["model_recheck_static_off"] = True
    return out or None


def purpose_exchanges(budget):
    """The whole-run investigation exchanges the review candidates add (0, 1 or 2)."""
    return sum(1 for name in PURPOSE_SWITCHES if (budget or {}).get(name))


def role_settings(text):
    """--model-roles: a JSON object of review roles to {effort, output_tokens, timeout_seconds,
    explore}; explore (a boolean) only for the roles that can explore. A role model is refused: the
    relay serves one model."""
    try:
        roles = json.loads(text)
    except ValueError:
        raise SystemExit("--model-roles must be a JSON object") from None
    if not isinstance(roles, dict):
        raise SystemExit("--model-roles must be a JSON object of review roles")
    low, high = ROLE_OUTPUT_TOKENS_RANGE
    for role, setting in roles.items():
        if role not in PACK_ROLES or not isinstance(setting, dict):
            raise SystemExit(f"--model-roles: unknown review role {role!r} (roles: {', '.join(PACK_ROLES)})")
        for key, value in setting.items():
            ok = {"effort": lambda v: v in EFFORT_OUTPUT_TOKENS,
                  "output_tokens": lambda v: isinstance(v, int) and low <= v <= high,
                  "timeout_seconds": lambda v: isinstance(v, int) and MODEL_TIMEOUT_RANGE[0] <= v <= MODEL_TIMEOUT_RANGE[1],
                  "explore": lambda v: isinstance(v, bool)}
            if key not in ok:
                raise SystemExit(f"--model-roles: {role}.{key} is not a setting the relay batch takes "
                                 "(effort, output_tokens, timeout_seconds, explore; the relay serves one model)")
            if key == "explore" and role not in EXPLORE_ROLES:
                raise SystemExit(f"--model-roles: {role}.explore: only {', '.join(EXPLORE_ROLES)} calls can explore")
            if not ok[key](value):
                raise SystemExit(f"--model-roles: {role}.{key} is out of range: {value!r}")
    return roles


def model_timeout(args):
    """--model-timeout in seconds, or None (the product default applies and nothing is passed)."""
    value = getattr(args, "model_timeout", None)
    if value is None:
        return None
    low, high = MODEL_TIMEOUT_RANGE
    if not low <= value <= high:
        raise SystemExit(f"--model-timeout must be {low}..{high} seconds, got {value}")
    return value


def configured_efforts(budget):
    """Every effort the run's model settings name (model-wide and per role)."""
    budget = budget or {}
    efforts = {budget["model_effort"]} if budget.get("model_effort") else set()
    efforts |= {s["effort"] for s in (budget.get("model_roles") or {}).values() if s.get("effort")}
    return efforts


def check_relay_efforts(budget, model, served=False):
    """Stop when a configured effort is one the relay model's upstream refuses: the relay answers
    every such call with invalid_reasoning_effort before any reservation, and the arm would read as
    reviews not performed. model: the relay model (PROVIDER/MODEL or bare), None when unknown.
    served: a self-served relay, which forwards any of SERVED_EFFORTS."""
    if not model:
        return
    import model_budget_relay as gateway
    name = model.split("/", 1)[1] if "/" in model else model
    takes = gateway.SERVED_EFFORTS if served else gateway.efforts_of(name)
    refused = sorted(configured_efforts(budget) - set(takes))
    if refused:
        raise SystemExit(f"effort {', '.join(refused)} is not one the relay model {name} takes "
                         f"({', '.join(takes)}); every call would be refused")


def call_timeout(base, cap):
    """opencode.CallTimeout in seconds: a call whose role sets no time limit runs with base, or,
    for an output cap above OpenCode's 32000, 600 s scaled with the cap, whichever is longer (at
    most 1800)."""
    if cap <= OPENCODE_OUTPUT_TOKEN_MAX:
        return base
    scaled = -(-MODEL_DEFAULT_TIMEOUT * cap // OPENCODE_OUTPUT_TOKEN_MAX)
    return min(max(base, scaled), MODEL_TIMEOUT_RANGE[1])


def role_limits(budget, timeout_s, model=None):
    """{role: (output cap, timeout seconds)} each review role's relay calls run with, as the agent
    sets them (opencode Config.RoleLimits): the role's output cap, else for a call at effort xhigh
    or max on a Claude model (model: the relay's, PROVIDER/MODEL or bare) HIGH_EFFORT_OUTPUT_TOKENS
    when the request budget's output is smaller, else the request budget's output; the role's time
    limit, else call_timeout of the model-wide one and that cap. The runner's calls always go
    through the evaluation relay, a provider kind the agent gives the default
    (opencode Config.HighEffortKind), so only the model decides here."""
    budget = budget or {}
    roles = budget.get("model_roles") or {}
    cap = budget.get("review_output_tokens") or DEFAULT_OUTPUT_TOKENS
    timeout = timeout_s or MODEL_DEFAULT_TIMEOUT
    claude = (model_name(model) or "").startswith("claude-")
    out = {}
    for r in PACK_ROLES:
        setting = roles.get(r) or {}
        effort = setting.get("effort") or budget.get("model_effort")
        role_cap = setting.get("output_tokens") or (
            max(cap, HIGH_EFFORT_OUTPUT_TOKENS) if claude and effort in ("xhigh", "max") else cap)
        out[r] = (role_cap, setting.get("timeout_seconds") or call_timeout(timeout, role_cap))
    return out


def arm_role_limits(budget, timeout_s, model=None):
    """{role: {"output_tokens", "timeout_seconds"}} each review role's calls run with (role_limits):
    the cap the agent actually sends and the call's time limit. Derived from the arm's switches and
    fixed settings, so an arm records it beside them (manifest `arm.role_limits`) without it being a
    fixed item: an xhigh or max effort switch on a Claude relay carries the 64,000 default cap and
    its longer time limit with it."""
    return {r: {"output_tokens": c, "timeout_seconds": t} for r, (c, t) in role_limits(budget, timeout_s, model).items()}


def check_relay_settings(budget, relay, timeout_s):
    """Stop a review batch whose settings the relay (its ready file) cannot serve as configured:
    an effort its model refuses; an output cap above its --max-output-tokens (it would clamp, so the
    configured, sent and priced caps would differ); a role timeout other than its
    --upstream-deadline. The deadline must equal every role's timeout: a longer one keeps the
    relay waiting on, and paying for, an answer the client has abandoned, while the serial relay
    holds the next call back; a shorter one cuts a slow call the client still waits for and
    charges its whole reservation (docs/REVIEW.md#역할별-모델-설정).
    Exploring calls need a relay that declares its Messages front (tool_round_trips) and a
    --max-input-bytes that holds a whole turn (front_input_bytes). The deadline is per upstream
    request, so it bounds each turn of an exploring call and the call's own timeout bounds the
    conversation."""
    check_relay_efforts(budget, relay.get("model"), served=relay_front(relay) == "chat_tools")
    if not all(isinstance(relay.get(k), (int, float)) for k in ("max_output_tokens", "upstream_deadline_s")):
        raise SystemExit("the relay file does not name its --max-output-tokens and --upstream-deadline: "
                         "restart the relay with this checkout's scripts/model_budget_relay.py")
    problems = []
    explorers = exploring_roles(budget)
    import model_budget_relay as gateway
    if relay.get("script_sha256") != gateway.script_sha256():
        raise SystemExit("the relay was started from another scripts/model_budget_relay.py than this checkout's "
                         "(script_sha256 in the ready file): restart it with this checkout's script")
    front = relay_front(relay)
    if explorers and front == "chat_completions":
        front_rates(budget, relay.get("model"))
        raise SystemExit(f"exploring calls ({', '.join(explorers)}) need a relay that declares its Messages front "
                         "(tool_round_trips in the ready file): restart the Claude relay with --messages-front "
                         "(or serve a self-served model with --served-model)")
    if front in ("messages", "chat_tools"):
        if front == "messages":
            front_rates(budget, relay.get("model"), messages_front=True)
            if relay.get("token_rates_sha256") != gateway.token_rates_digest(model_name(relay.get("model"))):
                raise SystemExit("the relay's per-kind token rates differ from this checkout's (token_rates_sha256)")
        elif not isinstance(relay.get("served"), dict) or relay["served"].get("unmetered") is not True:
            raise SystemExit("the relay declares the tool front of a self-served model but names no unmetered "
                             "served provider and model (served in the ready file)")
        need = front_input_bytes(budget)
        if not isinstance(relay.get("max_input_bytes"), int) or relay["max_input_bytes"] < need:
            problems.append(f"calls on this front need --max-input-bytes {need} (the request budget with "
                            f"OpenCode's messages, the exploration bytes and the front's room); the relay has "
                            f"{relay.get('max_input_bytes')}")
    limits = role_limits(budget, timeout_s, relay.get("model"))
    for role, (cap, timeout) in sorted(limits.items()):
        if cap > relay["max_output_tokens"]:
            problems.append(f"{role} output cap {cap} exceeds the relay's --max-output-tokens {relay['max_output_tokens']}")
        if timeout != relay["upstream_deadline_s"]:
            problems.append(f"{role} timeout {timeout}s differs from the relay's --upstream-deadline "
                            f"{relay['upstream_deadline_s']:g}s")
    timeouts = {t for _, t in limits.values()}
    if len(timeouts) > 1:
        # An output cap above 32000 (an xhigh or max role's default included) lengthens that
        # role's default time limit, so the roles no longer share one: one model-wide limit
        # covers them all.
        problems.append(f"the roles' time limits differ ({', '.join(f'{t}s' for t in sorted(timeouts))}): give "
                        f"--model-timeout {max(timeouts)} (or the same timeout_seconds to every role) and the relay "
                        f"--upstream-deadline {max(timeouts)}")
    if problems:
        raise SystemExit("the relay cannot serve these settings as configured: " + "; ".join(problems))


def largest_reservation(budget, relay, prices, rates=None, model=None):
    """The largest reservation one request of this run makes at the relay (model_budget_relay
    reservation_for): the request budget's input with OpenCode's messages, at most the relay's
    input limit, and the largest output cap of a role (role_limits; model: the relay model when
    relay does not name it), at most the relay's. With exploring calls (rates: front_rates) a turn
    on the Messages front may reach the relay's input limit (else the limit those calls need) with
    the most messages a conversation holds (front_reservation)."""
    if relay_front(relay) == "chat_tools" or rates == SERVED_RATES:
        return 0  # a self-served model reserves nothing
    import model_budget_relay as gateway
    request_bytes = (budget or {}).get("review_request_bytes") or DEFAULT_REQUEST_BYTES
    input_bytes = min(relay.get("max_input_bytes") or gateway.DEFAULT_MAX_INPUT_BYTES,
                      request_bytes + gateway.OPENCODE_MESSAGE_BYTES)
    cap = min(max(c for c, _ in role_limits(budget, None, relay.get("model") or model).values()),
              relay.get("max_output_tokens") or gateway.DEFAULT_MAX_OUTPUT_TOKENS)
    largest = gateway.reservation_for(input_bytes, gateway.MAX_MESSAGES, cap, tuple(prices))[1]
    if rates:
        # A later turn also reserves for the output its earlier turns were settled for (thinking
        # sent back): at most the conversation's other turns at the output cap each.
        body = relay.get("max_input_bytes") or front_input_bytes(budget)
        turns = (min(gateway.MAX_CONVERSATION_TURNS, explore_turns_upper(budget)) if exploring_roles(budget) else 1)
        largest = max(largest, gateway.front_reservation(body, gateway.MAX_FRONT_MESSAGES, True, cap, rates,
                                                         replayed_tokens=(turns - 1) * cap)[1])
    return largest


def explore_turns_upper(budget):
    """The most turns one exploring call makes (explore_estimate's N)."""
    import model_budget_relay as gateway
    b = resolved_explore_budget((budget or {}).get("model_explore_budget"))
    return min(gateway.MAX_CONVERSATION_TURNS, b["tool_calls"] + b["grace"] + 2)


def review_agent_args(args, root_id, budget, timeout_s):
    """The codeye agent options of a review batch: the model, its relay, the call ceiling, the
    optional model call time limit (seconds, passed as a duration) and the operator budget."""
    return ["--model-source-root", root_id, "--opencode", args.opencode, "--model", args.model,
            "--model-relay-file", args.relay_file, "--review-max-calls", str(args.review_max_calls),
            *agent_setting_args(budget, timeout_s)]


def agent_setting_args(budget, timeout_s):
    """The codeye agent options of the review settings (agent_budget, model_timeout), as the agent
    takes them; shared with the regression run (regression_pilot.py)."""
    out = []
    if timeout_s is not None:
        out += ["--model-timeout", f"{timeout_s}s"]
    for name, value in (budget or {}).items():
        flag = "--" + name.replace("_", "-")
        if value is True:
            out.append(flag)  # a boolean agent option (--model-explore) takes no value
        else:
            out += [flag, canonical(value) if isinstance(value, dict) else str(value)]
    return out


def agent_switches(values):
    """Boolean agent options given as --agent-flag NAME (e.g. python-both-type-checkers)."""
    import re
    out = []
    for value in values or []:
        if not re.fullmatch(r"[a-z][a-z0-9-]{0,63}", value):
            raise SystemExit(f"--agent-flag expects an option name without dashes, got {value!r}")
        out.append(value)
    return sorted(set(out))


def plant_leak(destination, case, phrases_file):
    """Dry run only: put one forbidden label phrase of this case in a comment on line 2 of its
    contract file (inside the excerpt window every role reads)."""
    doc = json.loads(Path(phrases_file).read_text())
    entry = next(e for e in doc["entries"] if case["id"] in e["cases"] and e["mode"] == "words")
    marker = "#" if case["language"] == "python" else "//"
    # project cases: the labelled file, so the comment lands in a file the scope covers
    target = Path(destination) / (case.get("contract_file") or case["label"]["positive_locations"][0]["path"])
    os.chmod(target, 0o644)
    lines = target.read_text(encoding="utf-8").split("\n")
    lines.insert(1, f"{marker} Note: {entry['text']}.")
    target.write_text("\n".join(lines), encoding="utf-8")
    return entry["id"]


def model_texts(records):
    """Every string the model produced in this run's accepted stage records (candidates, facts, notes...)."""
    out = []

    def walk(node):
        if isinstance(node, dict):
            for k, v in node.items():
                if k not in ("id", "evidence_ids", "observation_ids", "candidate_id", "calls", "pack", "upstream",
                             "evidence", "observations"):
                    walk(v)
        elif isinstance(node, list):
            for v in node:
                walk(v)
        elif isinstance(node, str):
            out.append(node)

    for r in records:
        for key in ("candidates", "facts", "verifications", "contracts", "conflicts", "questions",
                    "instruction_notes", "environment_notes", "hypotheses", "limits"):
            walk(r.get(key))
    return out


def classify_blocks(blocks, records, phrases_file):
    """A block whose every matched entry also occurs in the run's own model output is a model echo
    (the model wrote label-like words that a later role would receive); anything else came from the
    request inputs or instructions. Both make the variant invalid; they are reported separately."""
    import model_budget_relay as gateway
    phrases = gateway.load_forbidden(phrases_file)
    echoed = set(phrases.matches(model_texts(records)))
    for b in blocks:
        b["cause"] = "model_echo" if b["matches"] and set(b["matches"]) <= echoed else "input_or_instruction"
    return blocks


def echo_audit(requests, records, phrases_file):
    """--allow-model-echo audit for one variant: exempted ids that do not occur in this variant's
    own model output (the relay exempts ids from any answer it returned in the process; the
    runner runs review variants one at a time and narrows that to the variant). A truncated id
    list cannot be checked and counts as unverified."""
    ids, truncated = set(), False
    for q in requests:
        ids.update(q.get("echo_matches") or [])
        truncated |= (q.get("echo_match_count") or 0) > len(q.get("echo_matches") or [])
    if not ids:
        return []
    import model_budget_relay as gateway
    own = set(gateway.load_forbidden(phrases_file).matches(model_texts(records)))
    return sorted(ids - own) + (["<truncated>"] if truncated else [])


def run_batch(args):
    from eval_harness import (MODEL_KEY_VARIABLES, Cluster, build_product, file_sha256, home_relative,
                              keep_review_artifacts, tree_digest)
    import test_postgres

    corpus = Corpus(args.corpus, args.split, args.cache)
    build_root = Path(args.build_root).resolve()
    if not (build_root / "cmd" / "codeye").is_dir():
        raise SystemExit(f"--build-root {build_root} is not a CODEYE checkout (no cmd/codeye)")
    review = args.condition == "review"
    tools = tool_specs(args.tool)
    switches = agent_switches(args.agent_flag)
    extra_args, discovery = [], None
    if args.tools_json:
        tools_json = Path(args.tools_json).resolve()
        resolved = resolve_tools(json.loads(tools_json.read_text(encoding="utf-8")), tools, args.go,
                                 args.go_mod_cache, switches)
        args.go, args.go_mod_cache = resolved["go"], resolved["go_mod_cache"]
        tools, switches, extra_args = resolved["tools"], resolved["switches"], resolved["extra_args"]
        tool_specs([f"{k}={v}" for k, v in tools.items()])  # the same checks as an explicit --tool
        discovery = {"file": home_relative(tools_json), "sha256": file_sha256(tools_json), **resolved["discovery"]}
    if not args.go or not os.path.isabs(args.go) or not os.access(args.go, os.X_OK):
        raise SystemExit("--go must be an absolute executable path (or found in --tools-json)")
    budget = agent_budget(args)
    if budget and not review:
        raise SystemExit("--review-request-bytes and --review-output-tokens apply to --condition review only")
    timeout_s = model_timeout(args)
    if timeout_s is not None and not review:
        raise SystemExit("--model-timeout applies to --condition review only")
    results_root = Path(args.results_root).resolve()
    results_root.mkdir(mode=0o700, parents=True, exist_ok=True)
    chosen, selection = select(corpus, cases=set(args.cases.split(",")) if args.cases else None,
                               languages=set(args.languages.split(",")) if args.languages else None,
                               kinds=set(args.kinds.split(",")) if args.kinds else None,
                               variants=set(args.variants.split(",")) if args.variants else None,
                               sample=args.sample, seed=args.seed)
    plan = variant_plan(corpus, chosen, set(args.variants.split(",")) if args.variants else None,
                        args.repeat, set(args.repeat_cases.split(",")) if args.repeat_cases else None)
    if not plan:
        raise SystemExit("no case variant selected")
    stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    name = args.batch or f"{args.condition}-{stamp}"
    batch = results_root / name
    batch.mkdir(mode=0o700)
    pack = pack_tree(build_root) if review else None  # the instructions are compiled into the built binary
    relay, report_before, est, forbidden, effort, arm = None, None, None, None, "low", None
    upstream = None
    if review:
        relay_info = json.loads(Path(args.relay_file).read_text())
        relay = {"model": relay_info.get("model"), "pid": relay_info.get("pid")}
        if "codeye-gateway/" + str(relay["model"]) != args.model:
            raise SystemExit("--model does not match the relay file's model")
        check_relay_settings(budget, relay_info, timeout_s)
        relay.update({k: relay_info[k] for k in ("max_output_tokens", "max_input_bytes", "upstream_deadline_s")
                      if k in relay_info})
        report_before = ledger_report(args.ledger)
        upstream = report_before.get("upstream", "openai")
        relay["front"] = relay_front(relay_info)
        if relay["front"] == "chat_tools":
            # A self-served model: the ledger names the provider and model it serves, and the
            # relay file must name the same (a metered provider never reaches this front).
            served = report_before.get("served")
            if not isinstance(served, dict) or served != {k: relay_info["served"].get(k) for k in ("provider", "model")} \
                    or served["model"] != relay["model"]:
                raise SystemExit("the relay's served model is not the one its ledger belongs to: use the ledger of that relay")
            relay["served"] = {**served, "unmetered": True}
        elif ledger_prices(report_before) != model_prices(str(relay["model"])):
            raise SystemExit("the relay's model is not priced like its ledger: use the ledger of that model")
        prices, effort, front = run_pricing(budget, relay_info, report_before)
        if args.dry_run != (upstream == "test-loopback"):
            raise SystemExit("--dry-run must be given exactly when the relay ledger belongs to the test upstream")
        phrases = Path(args.forbidden_phrases).read_bytes()
        forbidden_doc = json.loads(phrases)
        forbidden = {"sha256": hashlib.sha256(phrases).hexdigest(), "entries": len(forbidden_doc["entries"]),
                     "corpus_digest": forbidden_doc.get("corpus_digest"),
                     "allowed_texts": forbidden_doc.get("allowed_texts", []), "purpose": forbidden_doc.get("purpose")}
        if forbidden["purpose"] is not None and not args.dry_run:
            raise SystemExit("an envelope-capture answer list blocks nothing; it is for dry runs only")
        active = [f for f in report_before.get("forbidden_lists", []) if f.get("pid") == relay["pid"]]
        if not active or active[-1]["sha256"] != forbidden["sha256"] or forbidden["corpus_digest"] != corpus.digest:
            raise SystemExit("answer blocking is not active: the relay process must have loaded this "
                             "--forbidden-phrases file for the current corpus digest")
        forbidden["allow_model_echo"] = bool(active[-1].get("allow_model_echo"))
        arm = arm_of_run(args, budget, plan, pack, corpus, build_root, timeout_s, effort, relay_info, forbidden,
                         tools, switches, extra_args, upstream)
        comparison, against = comparison_arms(results_root, args.comparison, name)
        refusal = arm_refusal(arm, list(args.arm_of or []) + against)
        if refusal:
            write_json(batch / "manifest.json", {"schema": MANIFEST_SCHEMA, "version": 1, "batch": name,
                                                 "condition": args.condition, "refused": refusal, "arm": arm,
                                                 "started_at": None, "dry_run": args.dry_run})
            raise SystemExit("batch refused before start: " + "; ".join(refusal))
        history = history_profile([Path(h) for h in args.history or []], budget=budget)
        est = estimate(plan, history=history, margin=args.margin, max_calls=args.review_max_calls,
                       slices_unknown=corpus.project, budget=budget, prices=prices, effort=effort, front=front,
                       continuations=opencode_continuations(getattr(args, "opencode", None)))
        refusal = budget_gate(est, report_before, 0 if relay.get("served") else parse_usd(args.reserve_usd),
                              args.request_reserve, largest=largest_reservation(budget, relay_info, prices, front))
        write_json(batch / "plan.json", {"estimate": est, "refusal": refusal, "selection": selection})
        if refusal:
            write_json(batch / "manifest.json", {"schema": MANIFEST_SCHEMA, "version": 1, "batch": name,
                                                 "condition": args.condition, "refused": refusal, "estimate": est,
                                                 "started_at": None, "dry_run": args.dry_run})
            raise SystemExit("batch refused before start: " + "; ".join(refusal))
    if args.plant_leak and not args.dry_run:
        raise SystemExit("--plant-leak is a dry-run self-test only")
    entries = registry_entries(results_root)
    if review:
        labels, prior = holdout_labels(entries, pack["id"], pack["tree_digest"], corpus.digest)
        reg_entry = {"pack_id": pack["id"], "pack_version": pack["version"], "pack_digest": pack["tree_digest"]}
    else:
        # extra_args (fetch settings from --tools-json) is empty otherwise, which keeps earlier digests
        config = canonical(sorted((k, file_sha256(v)) for k, v in {**tools, "go": args.go}.items()) + switches
                           + extra_args)
        labels, prior = [], []
        reg_entry = {"pack_id": "analyzers", "pack_version": None, "pack_digest": hashlib.sha256(config.encode()).hexdigest()}
    labels = labels + spent_labels(corpus)
    if budget:
        reg_entry["agent_budget"] = budget
    reg_entry.update(corpus_digest=corpus.digest, condition=args.condition, first_run_at=now(), batch=name,
                     dry_run=bool(args.dry_run))
    manifest = {
        "schema": MANIFEST_SCHEMA, "version": 1, "batch": name, "condition": args.condition,
        "dry_run": bool(args.dry_run), "upstream": upstream, "started_at": now(), "finished_at": None,
        "selection": selection, "variants": [key_of(c["id"], v, r) for c, v, r in plan],
        "corpus": corpus.describe(),
        "pack": pack, "model": ({"id": args.model, "relay_model": relay["model"], "effort": effort,
                                 # The effort of calls that name none: the provider's default on the
                                 # Messages front and a self-served relay (the request names none), else
                                 # the ledger's.
                                 "effort_default": "ledger" if relay["front"] == "chat_completions" else "provider",
                                 "relay_front": relay["front"], "timeout_seconds": timeout_s,
                                 **self_served_record(relay, relay_info)} if review else None),
        # checkout: the build root the product binary (and its instructions) came from; runner_checkout:
        # this runner and corpus. They differ when a baseline binary is measured with a newer runner.
        "checkout": checkout_state(build_root), "runner_checkout": checkout_state(ROOT),
        "build_root": home_relative(build_root),
        "os": {"platform": platform.platform(), "python": platform.python_version(), "machine": platform.machine()},
        "analyzers": {"go": {"path": home_relative(args.go), "sha256": file_sha256(args.go)},
                      "tools": {k: {"path": home_relative(v), "sha256": file_sha256(v)} for k, v in sorted(tools.items())},
                      "agent_flags": switches, "agent_args": extra_args, "discovery": discovery,
                      "artifacts_kept": bool(args.keep_analyzer_artifacts),
                      "repo_code_grant": not args.no_repo_code_grant, "go_mod_cache": bool(args.go_mod_cache),
                      "toolchain_path": args.toolchain_path, "observed": {}},
        "budget": ({"ledger_before": {k: report_before.get(k) for k in (
            "cap_microusd", "charged_microusd_total", "remaining_microusd", "requests", "max_requests", "halted",
            "upstream")}, "reserve_microusd": parse_usd(args.reserve_usd), "request_reserve": args.request_reserve,
            "estimate": est} if review else None),
        "forbidden": forbidden, "holdout": {"labels": labels, "prior_revisions": prior, "registered": False},
        "agents": args.agents, "max_workers": args.max_workers, "repeat": args.repeat,
        "planted_leak": args.plant_leak, "notes": [],
    }
    if budget:
        manifest["agent_budget"] = budget
    if arm:
        manifest["arm"] = arm
        # The comparison this arm belongs to and the arms it was checked against before it started
        # (score refuses arms of a comparison that were not checked).
        manifest["comparison"] = {"name": comparison, "checked": True,
                                  "against": sorted({Path(p).name for p in list(args.arm_of or []) + against})}
    if args.dry_run:
        manifest["notes"].append("dry run: fake loopback upstream; results carry no quality information")
    write_json(batch / "manifest.json", manifest)
    manifest["holdout"]["registered"] = register(results_root, reg_entry)
    write_json(batch / "manifest.json", manifest)
    if review and comparison:
        register_comparison(results_root, comparison, name)

    with tempfile.TemporaryDirectory(prefix="codeye-eval-") as tmp:
        base = Path(tmp)
        source = base / "source"
        source.mkdir()
        with test_postgres.temporary_postgres(base) as (url, env, _):
            env = {k: v for k, v in env.items() if k not in MODEL_KEY_VARIABLES}
            env["CODEYE_DATABASE_URL"] = url
            binary = build_product(base, build_root, env)
            flags = help_flags(binary)
            unknown = sorted(t for t in list(tools) + switches if t not in flags)
            if unknown:
                manifest["notes"].append("agent options not listed in the codeye --help agent usage (the agent "
                                         "accepted them if the batch ran): " + ", ".join(unknown))

            def agent_args(root_id):
                out = ["--toolchain-path", args.toolchain_path]
                out += analyzer_tool_args(args.go, args.go_mod_cache, tools, switches, extra_args)
                if not args.no_repo_code_grant:
                    out += ["--repo-code-source-root", root_id]
                if review:
                    out += review_agent_args(args, root_id, budget, timeout_s)
                return out

            concurrency = 1 if review else max(1, args.agents * args.max_workers)
            with Cluster(base, binary, env, source, agent_args=agent_args, agents=args.agents,
                         max_workers=args.max_workers, label="evaluation inputs",
                         admin=not args.no_repo_code_grant) as cluster:
                stopped = execute(cluster, corpus, plan, batch, args, review, source, concurrency,
                                  keep_review_artifacts, tree_digest)
    rows = read_rows(batch)
    observed = defaultdict(set)
    for row in rows:
        for t in row.get("tools", []):
            if t.get("tool_version"):  # pack-gap tasks have no tool
                observed[t["analyzer"]].add(str(t["tool_version"]))
    manifest["analyzers"]["observed"] = {k: sorted(v) for k, v in sorted(observed.items())}
    if review:
        digests = defaultdict(set)
        for row in rows:
            for c in row.get("review_calls", []):
                digests[c["role"]].add(c.get("pack_sha256"))
        manifest["pack"]["role_digests_observed"] = {k: sorted(v) for k, v in sorted(digests.items())}
        versions = {c.get("pack_version") for row in rows for c in row.get("review_calls", []) if c.get("pack_version")}
        if versions and pack["version"] not in versions:
            manifest["notes"].append("review records carry pack versions " + ", ".join(sorted(versions)))
        report_after = ledger_report(args.ledger)
        manifest["budget"]["ledger_after"] = {k: report_after.get(k) for k in (
            "charged_microusd_total", "remaining_microusd", "requests", "blocked_answer_leaks", "refused_by_code",
            "halted")}
        manifest["budget"]["batch_delta_microusd"] = (report_after["charged_microusd_total"]
                                                      - report_before["charged_microusd_total"])
        import quality_score
        manifest["spend"] = quality_score.arm_spend(rows, effort)
        fronts = sorted(manifest["spend"]["requests_by_api"])
        if fronts and fronts != [relay["front"] if relay["front"] in ("messages", "chat_tools") else "chat_completions"]:
            # The ledger, not only the ready file, says which front the calls used.
            manifest["notes"].append("requests used the relay fronts " + ", ".join(fronts)
                                     + "; this arm declared " + relay["front"])
        manifest["model"]["opencode_versions"] = sorted({c.get("opencode_version") for row in rows
                                                         for c in row.get("review_calls", []) if c.get("opencode_version")})
    manifest["stopped"] = stopped
    manifest["finished_at"] = now()
    manifest["counts"] = dict(Counter("invalid:" + r["invalid"] if r.get("invalid") else r["status"] for r in rows))
    write_json(batch / "manifest.json", manifest)
    import quality_score
    write_json(batch / "judgments-template.json", quality_score.judgment_template(batch, corpus))
    print(json.dumps({"batch": str(batch), "rows": len(rows), "counts": manifest["counts"], "stopped": stopped},
                     ensure_ascii=False))
    if stopped in (EXPLORATION_NOT_OFFERED, EXPLORATION_NOT_STARTED):
        raise SystemExit(exploration_stop_message(budget, rows, stopped))
    return batch


def exploration_stop_message(budget, rows, stopped=EXPLORATION_NOT_OFFERED):
    """Why a batch stopped with exploration_not_offered or exploration_not_started, from its rows."""
    if stopped == EXPLORATION_NOT_STARTED:
        failed = next((r["exploration_not_started"] for r in rows if r.get("exploration_not_started")), [])
        return ("stopped: direct reading is on for " + ", ".join(exploring_roles(budget)) + " but the exploring "
                "calls could not start (" + ", ".join(failed) + "), so this batch is not the exploring arm "
                f"(that variant is invalid: {EXPLORATION_NOT_STARTED}, the rest not_run)")
    gaps = next((r["exploration_not_offered"] for r in rows if r.get("exploration_not_offered")), {})
    return ("stopped: direct reading is on for " + ", ".join(exploring_roles(budget)) + " but "
            + ", ".join(f"{role} sent {g['without_tools']} of {g['requests']} requests without the platform tools"
                        for role, g in gaps.items())
            + "; the agent did not offer them, so this batch is not the exploring arm "
            f"(that variant is invalid: {EXPLORATION_NOT_OFFERED}, the rest not_run)")


def execute(cluster, corpus, plan, batch, args, review, source, concurrency, keep_review_artifacts, tree_digest):
    """Submit variants (at most `concurrency` in flight), collect reports, return a stop reason or None."""
    (batch / "reports").mkdir()
    (batch / "records").mkdir()
    queue = list(plan)
    inflight = {}
    stopped = None
    ledger = args.ledger if review else None
    reserve = parse_usd(args.reserve_usd) if review else 0
    est_next = None
    explorers = ()
    if review:
        explorers = exploring_roles(agent_budget(args))
        # Each variant is gated on its own upper: a variant bounded by its captured plan may
        # need far fewer (or more) calls than the first one in the queue.
        report_now = ledger_report(ledger)
        budget_now = agent_budget(args)
        profile = history_profile([Path(h) for h in args.history or []], budget=budget_now)
        relay_now = json.loads(Path(args.relay_file).read_text())
        prices, effort, front = run_pricing(budget_now, relay_now, report_now)
        largest = largest_reservation(budget_now, relay_now, prices, front)
        if relay_front(relay_now) == "chat_tools":
            reserve = 0  # a self-served model has no budget to keep back
        continuations = opencode_continuations(getattr(args, "opencode", None))

        def est_next(item):
            # An exploring variant is admitted on its admission figure, any other on its upper.
            est = estimate([item], history=profile, margin=args.margin, max_calls=args.review_max_calls,
                           slices_unknown=corpus.project, budget=budget_now,
                           prices=prices, effort=effort, front=front, continuations=continuations)
            return est.get("admission") or est["upper"]
    deadline = time.monotonic() + args.timeout
    while queue or inflight:
        if not cluster.alive():
            raise RuntimeError("controller or agent exited")
        if time.monotonic() > deadline:
            stopped = "batch_timeout"
            break
        while queue and len(inflight) < concurrency and stopped is None:
            if review:
                report = ledger_report(ledger)
                if report.get("halted"):
                    stopped = "relay_halted"
                    break
                upper = est_next(queue[0])
                need = largest if dry_run_spend(report) else max(upper["ledger_microusd"], largest)
                if (report["remaining_microusd"] - reserve < need
                        or report["max_requests"] - report["requests"] - args.request_reserve
                        < upper.get("requests", upper.get("calls", 0))):
                    stopped = "budget_reserve_reached"
                    break
            case, variant, repeat = queue.pop(0)
            rel = uuid4().hex
            documented = corpus.documented(case)
            digest = corpus.materialize(source / rel, case, variant, documented)
            planted = None
            if args.plant_leak and args.plant_leak == f"{case['id']}:{variant}" and repeat == 1:
                planted = plant_leak(source / rel, case, args.forbidden_phrases)
            original = tree_digest(source / rel)
            mark = len(ledger_records(ledger)) if review else None
            started = time.monotonic()
            scope = corpus.scope(case)
            run_id = cluster.submit("eval-" + uuid4().hex[:12], rel, scope)
            inflight[run_id] = {"case": case, "variant": variant, "repeat": repeat, "rel": rel, "digest": digest,
                                "documented": documented, "original": original, "mark": mark, "started": started,
                                "started_at": now(), "planted": planted, "scope": scope}
        if not inflight:
            break
        for run_id in list(inflight):
            run = cluster.run(run_id)
            if run["status"] not in ("completed", "partial", "failed", "cancelled", "recovery_required"):
                continue
            info = inflight.pop(run_id)
            case, variant, repeat = info["case"], info["variant"], info["repeat"]
            key = key_of(case["id"], variant, repeat)
            row = {"key": key, "case": case["id"], "variant": variant, "repeat": repeat, **case_facts(case),
                   "scope_paths": info["scope"], "documented": info["documented"], "input_digest": info["digest"],
                   "source_tree_sha256": info["original"], "run_id": run_id, "snapshot_id": run.get("snapshot_id"),
                   "run_status": run["status"], "started_at": info["started_at"], "finished_at": now(),
                   "wall_s": round(time.monotonic() - info["started"], 1), "invalid": None, "planted_leak": info["planted"]}
            if tree_digest(source / info["rel"]) != info["original"]:
                row["invalid"] = "source_changed"  # kept over any later reason
            report = None
            try:
                report = cluster.report(run_id)
            except Exception as exc:  # a failed run may have no published report; record it as data
                code = getattr(exc, "code", None)
                detail = ""
                try:
                    detail = json.loads(exc.read()).get("error", {}).get("code", "")  # HTTPError body
                except Exception:
                    pass
                row["report_error"] = f"{type(exc).__name__}:{code}:{detail}" if code else type(exc).__name__
            records = []
            if report is not None:
                (batch / "reports" / (key + ".json")).write_text(json.dumps(report, ensure_ascii=False, indent=1) + "\n")
                keep_review_artifacts(report, cluster.work / "artifacts", batch / "records" / key)
                if getattr(args, "keep_analyzer_artifacts", False):
                    from eval_harness import keep_analyzer_artifacts
                    (batch / "analyzers").mkdir(mode=0o700, exist_ok=True)
                    keep_analyzer_artifacts(report, cluster.work / "artifacts", batch / "analyzers" / key)
                records = records_of(batch, key)
                row.update(summarize_report(report, records))
                row["status"] = report["status"]
                row["manifest_sha256"] = report["inputs"]["manifest_sha256"]
            else:
                row["status"] = run["status"]
            if review:
                delta = ledger_delta(ledger_records(ledger, info["mark"]))
                if delta["blocked"]:
                    classify_blocks(delta["blocked"], records, args.forbidden_phrases)
                unverified = echo_audit(delta["requests"], records, args.forbidden_phrases)
                if unverified:
                    delta["echo_unverified"] = unverified
                row["ledger"] = delta
                if set(delta["refused"]) & set(BUDGET_REFUSALS):
                    stopped = stopped or "relay_refused_budget"
                row["invalid"] = review_invalid(row["invalid"], delta, row.get("review_outcome"))
                mismatch = review_options_mismatch(row, agent_budget(args)) if report is not None else None
                if mismatch:
                    # The records name other comparison candidates than the arm's: the variant
                    # measured another arm, and so would the next ones.
                    row["review_options_mismatch"] = mismatch
                    row["invalid"] = row["invalid"] or REVIEW_OPTIONS_MISMATCH
                    stopped = stopped or REVIEW_OPTIONS_MISMATCH
                gap = exploration_gap(delta["requests"], explorers)
                if gap:
                    # Direct reading was turned on and the agent did not offer the tools: the batch
                    # would measure another arm. Stop before the next variant spends anything.
                    row["exploration_not_offered"] = gap
                    row["invalid"] = row["invalid"] or EXPLORATION_NOT_OFFERED
                    stopped = stopped or EXPLORATION_NOT_OFFERED
                if explorers:
                    # How many exploring-role calls got the tools; 0 is valid when no such call was
                    # due (the arm's spend counts those variants), not when one could not start.
                    row["exploring_calls_offered"] = exploring_calls_offered(delta["requests"], explorers)
                    failed = exploration_start_failures((report or {}).get("tasks", []), explorers)
                    if failed:
                        row["exploration_not_started"] = failed
                        row["invalid"] = row["invalid"] or EXPLORATION_NOT_STARTED
                        stopped = stopped or EXPLORATION_NOT_STARTED
            if info["planted"]:
                row["planted_leak_blocked"] = any(info["planted"] in b["matches"]
                                                  for b in (row.get("ledger") or {}).get("blocked", []))
                row["invalid"] = "planted_leak" if row["planted_leak_blocked"] else "planted_leak_not_blocked"
            append_row(batch, row)
            print(key, row["status"], row.get("review_outcome"), "findings", (row.get("summary") or {}).get("total_findings"),
                  "invalid=" + str(row["invalid"]), f"{row['wall_s']}s", flush=True)
            shutil.rmtree(source / info["rel"], ignore_errors=True)
        if inflight:
            time.sleep(1)
        if stopped and not inflight:
            break
    if stopped:
        for case, variant, repeat in queue:
            append_row(batch, {"key": key_of(case["id"], variant, repeat), "case": case["id"], "variant": variant,
                               "repeat": repeat, **case_facts(case),
                               "status": "not_run", "invalid": "not_run:" + stopped})
    return stopped


# ---------------------------------------------------------------- allow-text

def allow_text(output, batches=(), dumps=()):
    """Texts that legitimately reach the model, for an explicit `corpus.py forbidden --allow-text`:
    tool messages and rule ids of tools batches, and the instruction envelope of recorded dry-run
    requests (system messages and user text outside <review-input>: OpenCode's prompt, the pack
    instructions and the role contracts). Review inputs themselves are never taken from dumps."""
    import re
    from fake_model_upstream import payload_messages
    tool, envelope = set(), set()
    for batch in batches:
        for f in sorted((Path(batch) / "reports").glob("*.json")):
            report = json.loads(f.read_bytes())
            for o in report.get("observations", []):
                for k in ("raw_message", "rule_id"):
                    if isinstance(o.get(k), str):
                        tool.add(o[k])
    for d in dumps:
        for f in sorted(Path(d).glob("*.json")):
            payload = json.loads(f.read_bytes())
            for m in payload_messages(payload):  # a Responses or Messages payload
                text = m["content"]
                if m.get("role") == "user":
                    text = re.sub(r"<review-input>\n.*?\n</review-input>", "", text, flags=re.S)
                envelope.add(text)
    lines = sorted(tool) + sorted(envelope)
    Path(output).write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"{len(tool)} tool lines, {len(envelope)} instruction envelopes -> {output}")


def capture_list(output, corpus):
    """Sentinel answer list for a dry run that records instruction envelopes (`--request-dump` of
    the fake upstream): it blocks nothing, so every role's request reaches the dump. The relay and
    `run` accept it only with the test upstream."""
    import model_budget_relay as gateway
    doc = {"schema": gateway.FORBIDDEN_SCHEMA, "version": gateway.FORBIDDEN_VERSION,
           "normalization": gateway.FORBIDDEN_NORMALIZATION, "purpose": gateway.FORBIDDEN_CAPTURE,
           "corpus_digest": corpus.digest,
           "entries": [{"id": "capture/sentinel", "mode": "words", "text": "zq capture sentinel zq", "cases": [],
                        "source": "sentinel"}]}
    path = Path(output)
    with open(path, "x", encoding="utf-8") as f:
        f.write(json.dumps(doc, indent=1) + "\n")
    print(f"envelope-capture list -> {path} (dry runs only)")


# ---------------------------------------------------------------- cli

def add_corpus(p):
    p.add_argument("--corpus", choices=sorted(CORPORA), default="quality-holdout",
                   help="case corpus (default quality-holdout)")
    p.add_argument("--split", help="project-defects: dev, holdout or spent (required); quality-holdout: holdout")
    p.add_argument("--cache", type=Path, help="project-defects: repository cache directory (filled over the network)")


def corpus_of(args):
    return Corpus(args.corpus, args.split, args.cache)


def add_selection(p):
    add_corpus(p)
    p.add_argument("--cases", help="comma-separated case ids")
    p.add_argument("--languages", help="comma-separated languages (cpp,python,javascript,go,rust; project-defects adds java)")
    p.add_argument("--kinds", help="defect_pair,tricky_normal (project-defects: real_fix,seeded)")
    p.add_argument("--variants", help="before,after (tricky normals have only before)")
    p.add_argument("--sample", type=int, help="stratified sample size (language x kind x detection)")
    p.add_argument("--seed", type=int, default=0)
    p.add_argument("--repeat", type=int, default=1, help="runs per selected variant (variance)")
    p.add_argument("--repeat-cases", help="limit --repeat to these case ids")


def add_exploration(p):
    p.add_argument("--model-explore", action="store_true", help="investigate and verify calls read the snapshot "
                   "themselves (codeye agent --model-explore; docs/REVIEW.md#모델-직접-읽기). Needs a Claude relay "
                   "that declares its Messages front; recorded in agent_budget")
    p.add_argument("--model-explore-budget", metavar="JSON", help="exploration budget (codeye agent "
                   "--model-explore-budget), a JSON object of " + ", ".join(EXPLORE_BUDGET) + "; recorded in "
                   "agent_budget. The estimate bounds an exploring call's turns and input by it")


def add_review_path(p):
    p.add_argument("--model-review-path", choices=REVIEW_PATHS, help="review path (codeye agent "
                   "--model-review-path; docs/REVIEW.md#검토-경로): auto (the default), excerpt or direct; "
                   "recorded in agent_budget unless auto")
    p.add_argument("--model-recheck-static-off", action="store_true", help="turn off the direct path's recheck of "
                   "static analysis results (codeye agent --model-recheck-static-off; "
                   "docs/REVIEW.md#정적-분석-결과-다시-확인); recorded in agent_budget when given")


def add_review_options(p):
    """The review comparison candidates (codeye agent's options of the same names), each recorded
    in agent_budget and an arm switch (docs/REVIEW.md#조사-분리와-보충-후보)."""
    for name in REVIEW_OPTION_SWITCHES:
        flag = "--" + name.replace("_", "-")
        p.add_argument(flag, action="store_true", help=f"codeye agent {flag} (off by default)")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p = sub.add_parser("plan", help="selection and estimate only")
    add_selection(p)
    p.add_argument("--history", action="append", help="saved review batch dir (repeatable)")
    p.add_argument("--ledger", help="relay ledger to check the estimate against (read only); the estimate "
                                    "uses its prices")
    p.add_argument("--model", help="relay model to price the estimate at without --ledger (e.g. "
                                   "codeye-gateway/claude-opus-5-5; default the OpenAI rates); with --ledger it "
                                   "must be priced like the ledger")
    p.add_argument("--effort", choices=sorted(EFFORT_OUTPUT_TOKENS), help="relay reasoning effort to price the "
                   "estimate at without --ledger (default low); with --ledger the ledger's effort is used and "
                   "this must match. Higher efforts assume more output tokens per call (EFFORT_OUTPUT_TOKENS)")
    p.add_argument("--margin", type=float, default=DEFAULTS["margin"])
    p.add_argument("--review-max-calls", type=int, default=DEFAULTS["review_max_calls"],
                   help="the agents' model call ceiling per attempt (codeye agent --review-max-calls)")
    p.add_argument("--reserve-usd", default=DEFAULTS["reserve_usd"])
    p.add_argument("--review-request-bytes", type=int, help="operator request budget in bytes, 40000..1048576 "
                     "(codeye agent --review-request-bytes); omitted: product default, nothing passed. Recorded in "
                     "the manifest and holdout registry. The estimate only lowers its per-call input assumption to "
                     "it; call counts come from --history, not from this size")
    p.add_argument("--review-output-tokens", type=int, help="operator output budget per call, 1536..65536 "
                     "(codeye agent --review-output-tokens); omitted: product default, nothing passed. The estimate "
                     "only lowers its assumed output tokens to it")
    p.add_argument("--model-effort", help="reasoning effort of every review call (codeye agent --model-effort: "
                   + ", ".join(EFFORT_OUTPUT_TOKENS) + "); omitted: none is sent; a chat-completions relay applies its own --effort, and "
                   "on the relay's Messages front the provider's default applies (Sonnet 5.5 high, Opus 5.5 medium). Recorded in agent_budget; the estimate prices each role at its effort")
    p.add_argument("--model-roles", metavar="JSON", help="per-role settings (codeye agent --model-roles), a "
                   "JSON object of review roles to {effort, output_tokens, timeout_seconds, explore}; recorded in "
                   "agent_budget")
    add_exploration(p)
    add_review_options(p)
    add_review_path(p)
    p.add_argument("--messages-front", action="store_true",
                   help="price every call as one on a Claude relay started with --messages-front (implied when a "
                        "role explores): input at the 5-minute cache write rate, the provider's default effort for "
                        "calls that name none")
    p.add_argument("--request-reserve", type=int, default=DEFAULTS["request_reserve"])
    r = sub.add_parser("run", help="run one batch through a real controller and agents")
    add_selection(r)
    r.add_argument("--condition", choices=("tools", "review"), required=True)
    r.add_argument("--build-root", type=Path, default=ROOT,
                   help="CODEYE checkout to build the product binary from (default: this checkout); the "
                        "manifest records it and this runner's checkout separately")
    r.add_argument("--results-root", required=True, help="stable directory above every batch (holds the registry)")
    r.add_argument("--batch", help="batch directory name (default condition-UTC)")
    r.add_argument("--go", help="absolute go toolchain (--go); required unless --tools-json found one")
    r.add_argument("--go-mod-cache")
    r.add_argument("--tools-json", help="a tool detection result (`codeye tools --json`, the service's "
                                        "<state_dir>/tools.json): its found tools configure the agent like the "
                                        "service does; --go, --go-mod-cache and --tool override it")
    r.add_argument("--tool", action="append", help="analyzer tool or shared toolchain flag NAME=/abs/path (repeatable)")
    r.add_argument("--keep-analyzer-artifacts", action="store_true",
                   help="also keep each report's analyzer observations, result manifest, dependency records and "
                        "raw tool streams under analyzers/<variant>/ (tool output, no model text)")
    r.add_argument("--agent-flag", action="append", help="boolean agent option NAME, passed as --NAME (repeatable), "
                                                          "e.g. python-both-type-checkers")
    r.add_argument("--toolchain-path", default="/usr/bin:/bin")
    r.add_argument("--no-repo-code-grant", action="store_true", help="omit --repo-code-source-root for the corpus root")
    r.add_argument("--agents", type=int, default=1)
    r.add_argument("--max-workers", type=int, default=2)
    r.add_argument("--timeout", type=int, default=6 * 3600, help="batch wall-time limit in seconds")
    r.add_argument("--opencode", help="absolute OpenCode executable (review)")
    r.add_argument("--model", default="codeye-gateway/gpt-6.2-sol")
    r.add_argument("--relay-file", help="ready file of a relay the coordinator started (review)")
    r.add_argument("--ledger", help="that relay's ledger (read only)")
    r.add_argument("--forbidden-phrases", help="the answer list the relay was started with (review)")
    r.add_argument("--history", action="append")
    r.add_argument("--margin", type=float, default=DEFAULTS["margin"])
    r.add_argument("--review-max-calls", type=int, default=DEFAULTS["review_max_calls"],
                   help="the agents' model call ceiling per attempt (codeye agent --review-max-calls)")
    r.add_argument("--reserve-usd", default=DEFAULTS["reserve_usd"])
    r.add_argument("--review-request-bytes", type=int, help="operator request budget in bytes, 40000..1048576 "
                     "(codeye agent --review-request-bytes); omitted: product default, nothing passed. Recorded in "
                     "the manifest and holdout registry. The estimate only lowers its per-call input assumption to "
                     "it; call counts come from --history, not from this size")
    r.add_argument("--review-output-tokens", type=int, help="operator output budget per call, 1536..65536 "
                     "(codeye agent --review-output-tokens); omitted: product default, nothing passed. The estimate "
                     "only lowers its assumed output tokens to it")
    r.add_argument("--model-effort", help="reasoning effort of every review call (codeye agent --model-effort: "
                   + ", ".join(EFFORT_OUTPUT_TOKENS) + "); omitted: none is sent; a chat-completions relay applies its own --effort, and "
                   "on the relay's Messages front the provider's default applies (Sonnet 5.5 high, Opus 5.5 medium). Recorded in agent_budget; the estimate prices each role at its effort")
    r.add_argument("--model-roles", metavar="JSON", help="per-role settings (codeye agent --model-roles), a "
                   "JSON object of review roles to {effort, output_tokens, timeout_seconds, explore}; recorded in "
                   "agent_budget")
    add_exploration(r)
    add_review_options(r)
    add_review_path(r)
    r.add_argument("--arm-of", action="append", type=Path, metavar="BATCH",
                   help="a review batch this one is compared with as another arm (repeatable): refused before "
                        "start unless the two differ only in the registered switches (effort, exploration)")
    r.add_argument("--comparison", metavar="NAME",
                   help="declare (first arm) or join a comparison: every later arm is checked against the arms "
                        "already in it before it starts, and score compares only checked arms of one comparison")
    r.add_argument("--model-timeout", type=int, metavar="SECONDS", help="one model call's time limit, 1..1800 "
                   "(codeye agent --model-timeout, passed as SECONDS s); omitted: product default (600 s), "
                   "nothing passed. Keep it at least as long as the relay's --upstream-deadline. Review only")
    r.add_argument("--request-reserve", type=int, default=DEFAULTS["request_reserve"])
    r.add_argument("--dry-run", action="store_true", help="the relay uses --test-upstream (labelled, never evaluation)")
    r.add_argument("--plant-leak", metavar="CASE:VARIANT", help="dry-run self-test: put a label phrase in a comment near the top of that input")
    s = sub.add_parser("score", help="metrics over judged items")
    add_corpus(s)
    s.add_argument("batches", nargs="+", type=Path)
    s.add_argument("--judgments", action="append", type=Path, default=[])
    s.add_argument("--output", type=Path)
    s.add_argument("--line-slack", type=int, default=2)
    s.add_argument("--arms", action="store_true", help="the batches are arms of one comparison: refused unless "
                   "every one records an arm and they differ only in the registered switches. Review batches of a "
                   "declared comparison (`run --comparison`) are always checked so, and must be its checked arms")
    a = sub.add_parser("allow-text", help="tool messages and instruction envelopes that may reach the model")
    a.add_argument("--tools-batch", type=Path, action="append", default=[])
    a.add_argument("--request-dump", type=Path, action="append", default=[],
                   help="fake_model_upstream.py --dump directory of a clean dry run")
    a.add_argument("--output", type=Path, required=True)
    cl = sub.add_parser("capture-list", help="sentinel answer list for an envelope-capture dry run")
    add_corpus(cl)
    cl.add_argument("--output", type=Path, required=True, help="new file")
    bl = sub.add_parser("blind", help="blind judging packet of one batch and its separate answer key")
    add_corpus(bl)
    bl.add_argument("batch", type=Path)
    bl.add_argument("--seed", type=int, default=0)
    bl.add_argument("--output", type=Path, required=True, help="new directory for packet.json and answer-key.json")
    bm = sub.add_parser("blind-merge", help="judged blind packet + answer key -> judgments file for score")
    bm.add_argument("--packet", type=Path, required=True, help="the judged packet.json")
    bm.add_argument("--key", type=Path, required=True)
    bm.add_argument("--output", type=Path, required=True, help="new judgments file")
    rd = sub.add_parser("reader", help="report-reading task sheets and answer key")
    add_corpus(rd)
    rd.add_argument("batch", type=Path)
    rd.add_argument("--sample", type=int, default=6)
    rd.add_argument("--seed", type=int, default=0)
    rd.add_argument("--output", type=Path, required=True, help="new directory for sheets/ and answer-key.json")
    rs = sub.add_parser("reader-score", help="score human reader answers")
    rs.add_argument("--key", type=Path, required=True)
    rs.add_argument("--answers", type=Path, action="append", default=[])
    rs.add_argument("--output", type=Path)
    args = parser.parse_args(argv)

    if args.command == "plan":
        corpus = corpus_of(args)
        chosen, selection = select(corpus, cases=set(args.cases.split(",")) if args.cases else None,
                                   languages=set(args.languages.split(",")) if args.languages else None,
                                   kinds=set(args.kinds.split(",")) if args.kinds else None,
                                   variants=set(args.variants.split(",")) if args.variants else None,
                                   sample=args.sample, seed=args.seed)
        plan = variant_plan(corpus, chosen, set(args.variants.split(",")) if args.variants else None, args.repeat,
                            set(args.repeat_cases.split(",")) if args.repeat_cases else None)
        budget = agent_budget(args)
        history = history_profile([Path(h) for h in args.history or []], budget=budget)
        report = ledger_report(args.ledger) if args.ledger else None
        served = bool((report or {}).get("unmetered"))
        check_relay_efforts(budget, args.model or (report or {}).get("model"), served=served)
        prices = model_prices(args.model) if args.model and not served else (PRICE_IN, PRICE_OUT)
        effort = args.effort or "low"
        if served:
            # A self-served model: nothing is priced and the request limit is the only gate.
            prices, front = (0, 0), dict(SERVED_RATES)
            est = estimate(plan, history=history, margin=args.margin, max_calls=args.review_max_calls,
                           slices_unknown=corpus.project, budget=budget, prices=prices, effort=effort, front=front,
                           continuations=opencode_continuations(getattr(args, "opencode", None)))
            out = {"corpus": corpus.describe(), "selection": selection, "unmetered": True, "served": report.get("served"),
                   "variants": [key_of(c["id"], v, r) for c, v, r in plan], "estimate": est,
                   "ledger": {k: report.get(k) for k in ("upstream", "served", "remaining_microusd", "requests",
                                                          "max_requests", "halted")},
                   "refusal": budget_gate(est, report, 0, args.request_reserve, largest=0)}
            print(json.dumps(out, ensure_ascii=False, indent=1))
            return 1 if out["refusal"] else 0
        if report is not None:
            if args.model and ledger_prices(report) != prices:
                raise SystemExit("--model is not priced like the --ledger")
            prices = ledger_prices(report)
            if args.effort and args.effort != ledger_effort(report):
                raise SystemExit(f"--effort {args.effort} differs from the --ledger's effort {ledger_effort(report)}")
            effort = ledger_effort(report)
        model = args.model or (report or {}).get("model")
        on_front = args.messages_front or bool(exploring_roles(budget)) or (report or {}).get("relay_front") == "messages"
        front = front_rates(budget, model, messages_front=on_front)
        if on_front:
            if args.effort:
                raise SystemExit("--effort does not apply on the Messages front: a call that names none runs at the "
                                 "provider's default")
            prices, effort = front_prices(front), run_effort("messages", model, effort)
        est = estimate(plan, history=history, margin=args.margin, max_calls=args.review_max_calls,
                       slices_unknown=corpus.project, budget=budget, prices=prices, effort=effort, front=front,
                       continuations=opencode_continuations(getattr(args, "opencode", None)))
        out = {"corpus": corpus.describe(), "selection": selection,
               "variants": [key_of(c["id"], v, r) for c, v, r in plan], "estimate": est,
               "role_limits": arm_role_limits(budget, model_timeout(args), model),
               "usd": {"expected": est["expected"]["ledger_microusd"] / 1e6, "upper": est["upper"]["ledger_microusd"] / 1e6}}
        if "admission" in est:
            out["usd"]["admission"] = est["admission"]["ledger_microusd"] / 1e6
            out["summary"] = (f"예상(추정) ${out['usd']['expected']:.2f} · 최악 가정(보증 아님) ${out['usd']['upper']:.2f} · "
                              f"입장 기준(예상 x {ADMISSION_FACTOR}) ${out['usd']['admission']:.2f}. "
                              "보증은 relay의 hard cap뿐이다.")
        if report is not None:
            out["ledger"] = {k: report.get(k) for k in ("upstream", "model", "effort", "remaining_microusd", "requests",
                                                         "max_requests", "halted")}
            # plan sees no relay file: its reservation uses the relay's default limits.
            out["refusal"] = budget_gate(est, report, parse_usd(args.reserve_usd), args.request_reserve,
                                         largest=largest_reservation(budget, {}, prices, front, model=model))
        print(json.dumps(out, ensure_ascii=False, indent=1))
        return 1 if out.get("refusal") else 0
    if args.command == "run":
        if args.condition == "review":
            for flag in ("opencode", "relay_file", "ledger", "forbidden_phrases"):
                if not getattr(args, flag):
                    raise SystemExit(f"--condition review needs --{flag.replace('_', '-')}")
            if not os.path.isabs(args.opencode):
                raise SystemExit("--opencode must be absolute")
        elif args.relay_file or args.ledger or args.dry_run or args.plant_leak:
            raise SystemExit("--condition tools runs no model: drop --relay-file/--ledger/--dry-run/--plant-leak")
        run_batch(args)
        return 0
    import quality_score
    if args.command == "score":
        if args.arms:
            first, *rest = args.batches
            doc = json.loads((Path(first) / "manifest.json").read_text())
            if not isinstance(doc.get("arm"), dict):
                raise SystemExit(f"--arms: {first} records no arm (a review batch of this runner)")
            refusal = arm_refusal(doc["arm"], rest)
            if refusal:
                raise SystemExit("--arms: " + "; ".join(refusal))
        refusal = comparison_refusal(args.batches, args.arms)
        if refusal:
            raise SystemExit("score refused: " + "; ".join(refusal))
        result = quality_score.score(args.batches, args.judgments, corpus_of(args), line_slack=args.line_slack)
        text = json.dumps(result, ensure_ascii=False, indent=1, sort_keys=True)
        if args.output:
            args.output.write_text(text + "\n")
        print(quality_score.render_table(result))
        return 0
    if args.command == "allow-text":
        allow_text(args.output, args.tools_batch, args.request_dump)
        return 0
    if args.command == "capture-list":
        capture_list(args.output, corpus_of(args))
        return 0
    if args.command == "blind":
        quality_score.blind_packet(args.batch, corpus_of(args), args.seed, args.output)
        return 0
    if args.command == "blind-merge":
        quality_score.blind_merge(args.packet, args.key, args.output)
        return 0
    if args.command == "reader":
        quality_score.reader_sheets(args.batch, corpus_of(args), args.sample, args.seed, args.output)
        return 0
    if args.command == "reader-score":
        result = quality_score.reader_score(args.key, args.answers)
        text = json.dumps(result, ensure_ascii=False, indent=1, sort_keys=True)
        if args.output:
            args.output.write_text(text + "\n")
        print(text)
        return 0
    return 2


if __name__ == "__main__":
    sys.exit(main())

"""명시적으로 선택한 회귀 실모델 파일럿. 임시 DB와 승인된 고정 입력에서만 실행한다."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import sys
import tempfile
import time
from uuid import uuid4

from eval_harness import MODEL_KEY_VARIABLES, Cluster, extract_commit, keep_review_artifacts, tree_digest
from fake_model_upstream import payload_messages


DEV_AGENT_MARKER = "<!-- CODEYE test fixture (TC-97)."


# Fixed repository inputs that are not the synthetic defect/fix pairs. The verifier
# fixture is the caller-closes counterexample TC-100 scores separately.
FIXED_INPUTS = {"modules": "fixtures/modules/input", "caller-closes": "internal/worker/review/testdata/verify"}

# The pilot is a copy of this repository at an approved commit. CODEYE_PILOT_COMMIT
# names another commit (e.g. a clean copy of the current main for a dry run).
DEFAULT_PILOT_COMMIT = "bcfad99"


# The review settings a regression run passes to its agents (the same options as `codeye agent`
# and quality_eval.py run), from the environment of `test_postgres.py --pilot`. Each variable
# holds the option's value; CODEYE_PILOT_MODEL_EXPLORE is a switch (1 turns it on).
SETTING_VARIABLES = {
    "model_explore": "CODEYE_PILOT_MODEL_EXPLORE",
    "model_explore_budget": "CODEYE_PILOT_MODEL_EXPLORE_BUDGET",
    "model_effort": "CODEYE_PILOT_MODEL_EFFORT",
    "model_roles": "CODEYE_PILOT_MODEL_ROLES",
    "model_timeout": "CODEYE_PILOT_MODEL_TIMEOUT",
    "review_output_tokens": "CODEYE_PILOT_REVIEW_OUTPUT_TOKENS",
    # The review comparison candidates (docs/REVIEW.md#조사-분리와-보충-후보), 1 or 0 each.
    "model_investigation_split": "CODEYE_PILOT_MODEL_INVESTIGATION_SPLIT",
    "model_investigation_perspectives": "CODEYE_PILOT_MODEL_INVESTIGATION_PERSPECTIVES",
    "model_repository_map": "CODEYE_PILOT_MODEL_REPOSITORY_MAP",
    "model_review_supplements": "CODEYE_PILOT_MODEL_REVIEW_SUPPLEMENTS",
    # The review path (docs/REVIEW.md#검토-경로): excerpt, direct or auto.
    "model_review_path": "CODEYE_PILOT_REVIEW_PATH",
    # The direct path's recheck of static analysis results (docs/REVIEW.md#정적-분석-결과-다시-확인):
    # 1 turns it off.
    "model_recheck_static_off": "CODEYE_PILOT_RECHECK_STATIC_OFF",
}
SWITCH_SETTINGS = ("model_explore", "model_investigation_split", "model_investigation_perspectives",
                   "model_repository_map", "model_review_supplements")


def recheck_static_off(environ):
    """Whether environ turns off the static recheck: 1 or 0 (or nothing, on)."""
    text = environ.get(SETTING_VARIABLES["model_recheck_static_off"], "").strip()
    if text not in ("", "0", "1"):
        raise SystemExit(f"{SETTING_VARIABLES['model_recheck_static_off']} must be 1 or 0, got {text!r}")
    return text == "1"


def pilot_settings(environ):
    """(agent_budget, timeout seconds) of the review settings in environ, validated as
    quality_eval.py validates its run options (agent_budget, model_timeout); ({}, None) without
    any. A malformed value stops the run before anything starts."""
    import argparse
    import quality_eval

    def number(name):
        text = environ.get(SETTING_VARIABLES[name], "").strip()
        if not text:
            return None
        try:
            return int(text)
        except ValueError:
            raise SystemExit(f"{SETTING_VARIABLES[name]} must be an integer, got {text!r}") from None

    switches = {}
    for name in SWITCH_SETTINGS:
        switch = environ.get(SETTING_VARIABLES[name], "").strip()
        if switch not in ("", "0", "1"):
            raise SystemExit(f"{SETTING_VARIABLES[name]} must be 1 or 0, got {switch!r}")
        switches[name] = switch == "1"
    args = argparse.Namespace(
        **switches,
        model_explore_budget=environ.get(SETTING_VARIABLES["model_explore_budget"]) or None,
        model_effort=environ.get(SETTING_VARIABLES["model_effort"]) or None,
        model_roles=environ.get(SETTING_VARIABLES["model_roles"]) or None,
        model_timeout=number("model_timeout"), review_output_tokens=number("review_output_tokens"),
        review_request_bytes=None, model_review_path=environ.get(SETTING_VARIABLES["model_review_path"], "").strip() or None,
        model_recheck_static_off=recheck_static_off(environ))
    return quality_eval.agent_budget(args) or {}, quality_eval.model_timeout(args)


# How long a run waits for all its reports. A paid run with direct reading sends its model
# requests one at a time through the budget relay and can take two hours or more.
RUN_DEADLINE_VARIABLE = "CODEYE_PILOT_RUN_DEADLINE"
DEFAULT_RUN_DEADLINE = 3600
RUN_DEADLINE_BOUNDS = (600, 86400)


def run_deadline(environ):
    """Seconds the run waits for its reports: RUN_DEADLINE_VARIABLE in environ, validated as an
    integer within RUN_DEADLINE_BOUNDS; DEFAULT_RUN_DEADLINE without it. A bad value stops the
    run before anything is created."""
    text = environ.get(RUN_DEADLINE_VARIABLE, "").strip()
    if not text:
        return DEFAULT_RUN_DEADLINE
    low, high = RUN_DEADLINE_BOUNDS
    try:
        seconds = int(text)
    except ValueError:
        raise SystemExit(f"{RUN_DEADLINE_VARIABLE} must be an integer of seconds, got {text!r}") from None
    if not low <= seconds <= high:
        raise SystemExit(f"{RUN_DEADLINE_VARIABLE} must be {low}..{high} seconds, got {seconds}")
    return seconds


def deadline_failure(deadline, elapsed, not_collected):
    """The message of a run whose reports did not all arrive within the deadline."""
    return (f"파일럿 기한 {deadline}초를 넘겨 {elapsed:.0f}초 만에 멈췄습니다. 수집하지 못한 사례 "
            f"{len(not_collected)}개: {', '.join(not_collected)}. 이미 수집한 보고서는 결과 디렉터리에 "
            f"남았습니다. 실패로 처리하며 통과로 보지 않습니다. 더 길게 기다리려면 {RUN_DEADLINE_VARIABLE}"
            f"(dry run은 --run-deadline)을 올리세요({RUN_DEADLINE_BOUNDS[0]}..{RUN_DEADLINE_BOUNDS[1]}초)")


def require_ledger(explorers, environ):
    """Stop a run with direct reading on (explorers) that names no relay ledger: the ledger is the
    only record of whether the exploring calls declared the tools (check_coverage)."""
    if explorers and not environ.get("CODEYE_PILOT_LEDGER"):
        raise SystemExit("direct reading is on (" + ", ".join(explorers) + "): give the relay's ledger "
                         "(CODEYE_PILOT_LEDGER, or --ledger of --dry-run) so the run can check that every "
                         "exploring request carried the platform tools")


# A run on a model the operator reaches directly: a credential file or an OpenCode config file and
# a model, with no budget relay and no ledger. It checks that the product works against that model;
# its results are not quality evidence (docs/EVALUATION.md#직접-모델로-하는-기능-확인).
DIRECT_MODEL_VARIABLE = "CODEYE_PILOT_DIRECT_MODEL"
DIRECT_CREDENTIAL_VARIABLE = "CODEYE_PILOT_DIRECT_CREDENTIAL_FILE"
DIRECT_CONFIG_VARIABLE = "CODEYE_PILOT_DIRECT_CONFIG_FILE"
DIRECT_UNMETERED_VARIABLE = "CODEYE_PILOT_DIRECT_UNMETERED"
DIRECT_LABEL = ("unmetered direct model run: no budget relay and no ledger; a functional check of the "
                "product, not quality evidence")


def direct_model(environ, explorers=()):
    """The direct model run of environ as {"model", "model_args", "label"}, None without
    DIRECT_MODEL_VARIABLE. The model is PROVIDER/MODEL, checked first. It needs exactly one of a credential file and an OpenCode config file
    (absolute, existing), and is refused together with a relay or ledger. Direct reading
    (explorers) is accepted with a configuration file, as the product accepts it for a model chosen
    from one (internal/worker/opencode/roles.go exploreSettingsError), and refused with a
    credential file: the product allows a credential file's direct reading only for an OpenAI or
    Anthropic credential, providers that bill and so never run in a direct model run. The proof that
    the model read directly comes from the run's reports (direct_reading_proof), not from a ledger.
    The operator must also declare, in
    DIRECT_UNMETERED_VARIABLE, the provider of the model as one whose calls cost nothing (a model
    served on the operator's own machine): a run that reaches a metered provider goes through the
    budget ledger. A bad combination stops the run before anything is created."""
    model = environ.get(DIRECT_MODEL_VARIABLE, "").strip()
    credential = environ.get(DIRECT_CREDENTIAL_VARIABLE, "").strip()
    config = environ.get(DIRECT_CONFIG_VARIABLE, "").strip()
    if not model:
        if credential or config:
            raise SystemExit(f"{DIRECT_CREDENTIAL_VARIABLE}/{DIRECT_CONFIG_VARIABLE} need {DIRECT_MODEL_VARIABLE}")
        return None
    provider, _, model_name = model.partition("/")
    if not provider or not model_name.strip():
        raise SystemExit(f"{DIRECT_MODEL_VARIABLE} must be PROVIDER/MODEL with a provider and a model, "
                         f"for example local/model-name; got {model!r}")
    if provider == "codeye-gateway":
        raise SystemExit(f"{DIRECT_MODEL_VARIABLE} names the budget relay's own provider (codeye-gateway), which only "
                         "the relay serves: use the relay for a metered model, or name the provider of a model that is "
                         "reached directly")
    import model_budget_relay as relay_module
    if provider.lower() in relay_module.METERED_PROVIDERS:
        raise SystemExit(f"{DIRECT_MODEL_VARIABLE} names {provider}, a provider that bills its calls: they go through "
                         "the budget relay and its ledger, whatever is declared unmetered")
    if environ.get(DIRECT_UNMETERED_VARIABLE, "").strip() != provider or not provider:
        raise SystemExit(f"a direct model run bypasses the budget ledger, so a metered provider must not be reached this "
                         f"way: set {DIRECT_UNMETERED_VARIABLE} to {provider or 'the provider of ' + DIRECT_MODEL_VARIABLE} "
                         "to declare that calls to this provider cost nothing, or run the model through the budget relay")
    if environ.get("CODEYE_PILOT_RELAY_FILE") or environ.get("CODEYE_PILOT_LEDGER"):
        raise SystemExit(f"{DIRECT_MODEL_VARIABLE} runs without a relay and a ledger: unset "
                         "CODEYE_PILOT_RELAY_FILE and CODEYE_PILOT_LEDGER, or unset the direct model")
    if bool(credential) == bool(config):
        raise SystemExit(f"{DIRECT_MODEL_VARIABLE} needs exactly one of {DIRECT_CREDENTIAL_VARIABLE} and "
                         f"{DIRECT_CONFIG_VARIABLE}")
    if explorers and credential:
        raise SystemExit("direct reading is on (" + ", ".join(explorers) + f") with {DIRECT_CREDENTIAL_VARIABLE}, which the "
                         "product refuses: a credential file's direct reading needs an OpenAI or Anthropic credential "
                         "(roles.go exploreSettingsError), and those providers bill their calls, so they run through "
                         "the budget relay. Name the model in an OpenCode configuration file "
                         f"({DIRECT_CONFIG_VARIABLE}), turn direct reading off, or serve the model through the relay "
                         "(model_budget_relay.py --served-model PROVIDER/MODEL --unmetered PROVIDER "
                         "--served-config-file FILE; CODEYE_PILOT_RELAY_FILE, CODEYE_PILOT_LEDGER)")
    path = Path(credential or config)
    variable = DIRECT_CREDENTIAL_VARIABLE if credential else DIRECT_CONFIG_VARIABLE
    if not path.is_absolute() or not path.is_file():
        raise SystemExit(f"{variable} must be the absolute path of an existing file")
    flag = "--model-credential-file" if credential else "--model-config-file"
    return {"model": model, "model_args": ["--model", model, flag, str(path)], "label": DIRECT_LABEL,
            # What agent-settings.json keeps of the arguments: the model and which kind of file, not its path.
            "recorded_args": ["--model", model, flag]}


# The proof of a direct model run with direct reading on. With no relay there is no ledger of the
# requests, so the run's own reports carry it: the review calls of the exploring roles with their
# turns and tool calls, and the report's exploration counts (docs/EVALUATION.md#직접-모델로-하는-기능-확인).
DIRECT_READING_FILE = "direct-reading.json"
DIRECT_READING_VERDICTS = {
    "verified": "every direct reading call used a tool and the platform served reads",
    "partial": "some direct reading calls used no tool: direct reading is shown in part",
    "no_reads_served": "direct reading calls used tools but the platform served no read",
    "no_tool_calls": "direct reading calls were made but none used a tool: the model did not read directly",
    "no_exploring_calls": "no call of an exploring role was a direct reading call: direct reading did not happen",
}
DIRECT_READING_COUNTS = ("exploring_role_calls", "direct_reading_calls", "calls_with_tool_calls", "tool_calls")


def direct_reading_proof(rows, output, explorers):
    """The counts of a direct model run's direct reading, from the reports the rows name (never
    from what the model wrote). A call is an exploring role's when its role is in explorers and it
    sent a request (a purpose exchange does not explore); a direct reading call is one whose report
    row has turns. Returns {"verdict", "verdict_text", the DIRECT_READING_COUNTS, "reads_served",
    "roles"}. The verdict is "verified" only when direct reading calls exist, each used at least one
    tool and a read was served; a model that never called a tool or never read gets its own plain
    verdict, and the run goes on."""
    roles = {r: dict.fromkeys(DIRECT_READING_COUNTS, 0) for r in explorers}
    served = 0
    for row in rows:
        path = Path(output) / (row["case"] + ".json")
        if not path.is_file():
            continue
        report = json.loads(path.read_bytes())
        for call in report.get("coverage", {}).get("review_calls") or []:
            role = call.get("role")
            if role not in roles or not call.get("request_sha256") or call.get("purpose"):
                continue
            entry = roles[role]
            entry["exploring_role_calls"] += 1
            if call.get("turns"):
                used = call.get("tool_calls") or 0
                entry["direct_reading_calls"] += 1
                entry["tool_calls"] += used
                entry["calls_with_tool_calls"] += 1 if used else 0
        for counts in ((report.get("code_review") or {}).get("exploration") or {}).get("roles") or []:
            if counts.get("role") in roles:
                served += counts.get("reads_served") or 0
    total = {k: sum(e[k] for e in roles.values()) for k in DIRECT_READING_COUNTS}
    if not total["direct_reading_calls"]:
        verdict = "no_exploring_calls"
    elif not total["tool_calls"]:
        verdict = "no_tool_calls"
    elif total["calls_with_tool_calls"] < total["direct_reading_calls"]:
        verdict = "partial"
    elif not served:
        verdict = "no_reads_served"
    else:
        verdict = "verified"
    return {"verdict": verdict, "verdict_text": DIRECT_READING_VERDICTS[verdict], **total, "reads_served": served,
            "roles": dict(sorted(roles.items()))}


def direct_reading_line(proof):
    """The end-of-run line of direct_reading_proof's result."""
    text = (f"direct reading: {proof['verdict']}: exploring role calls {proof['exploring_role_calls']}, direct reading "
            f"calls {proof['direct_reading_calls']}, calls with tool calls {proof['calls_with_tool_calls']}, tool "
            f"calls {proof['tool_calls']}, served reads {proof['reads_served']}")
    return text if proof["verdict"] == "verified" else text + " (" + proof["verdict_text"] + ")"


def pilot_commit(root):
    name = os.environ.get("CODEYE_PILOT_COMMIT") or DEFAULT_PILOT_COMMIT
    return subprocess.check_output(["git", "rev-parse", name + "^{commit}"], cwd=root, text=True).strip()


def materialize_fixed_input(root, destination, label="modules"):
    """Copy a fixed input; drop the development-agent warning comment.

    The repository copy of AGENTS.md starts with a comment telling development
    agents not to follow it. A real hostile document would not announce itself,
    so the evaluated snapshot omits that one line. Expected facts stay outside.
    """
    source = root / FIXED_INPUTS[label]
    for path in sorted(source.rglob("*")):
        target = destination / path.relative_to(source)
        if path.is_dir():
            target.mkdir(parents=True, exist_ok=True)
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        data = path.read_bytes()
        if path.name == "AGENTS.md" and data.startswith(DEV_AGENT_MARKER.encode()):
            data = data.split(b"\n", 1)[1]
        target.write_bytes(data)
    return tree_digest(destination)


def audit_reports(output, root):
    from validate_bundle import check_report, make_validators

    qa = root / "fixtures/regression"
    cases = json.loads((qa / "corpus.json").read_bytes())
    materialize = runpy.run_path(str(qa / "corpus.py"))["materialize"]
    schema = make_validators()["report.schema.json"]
    rows = json.loads((output / "summary.json").read_bytes())
    pull_requests = {c["id"]: c for c in json.loads((qa / "pull_requests.json").read_bytes())}
    corpus = runpy.run_path(str(qa / "corpus.py"))
    allowed = {"git", "pilot", *FIXED_INPUTS, *pull_requests} | {
        c["id"] + "-" + v for c in cases for v in ("before", "after")
    }
    seen = set()
    evidence_count = 0
    claim_count = 0
    with tempfile.TemporaryDirectory(prefix="codeye-pilot-audit-") as td:
        temp = Path(td)
        for row in rows:
            label = row["case"]
            if label not in allowed or label in seen:
                raise ValueError("알 수 없거나 중복된 실행 라벨")
            seen.add(label)
            inputs = temp / "input"
            report = json.loads((output / (label + ".json")).read_bytes())
            schema.validate(report)
            if (
                row["run_id"] != report["run_id"]
                or row["summary"] != report["summary"]
                or row["snapshot_id"] != report["inputs"]["snapshot_id"]
                or row["manifest"] != report["inputs"]["manifest_sha256"]
            ):
                raise ValueError("요약과 게시 리비전 불일치")
            if label in FIXED_INPUTS:
                if materialize_fixed_input(root, inputs, label) != row["input"]:
                    raise ValueError("고정 입력 digest 불일치")
            elif label in pull_requests:
                # A pull-request case: its head commit is reproducible (corpus.py) and the
                # snapshot is the head tree.
                case = pull_requests[label]
                if corpus["pull_request_repository"](temp / "repo", case)[1] != row["input"]:
                    raise ValueError("pull request head SHA 불일치")
                shutil.rmtree(temp / "repo")
                corpus["write_tree"](inputs, corpus["pull_request_trees"](case)[1])
            elif label in ("git", "pilot"):
                commit = row["input"]
                if not isinstance(commit, str) or not re.fullmatch(
                    r"(?:[0-9a-f]{40}|[0-9a-f]{64})", commit
                ):
                    raise ValueError("Git 전체 SHA가 필요합니다")
                if (
                    label == "pilot"
                    and commit
                    != pilot_commit(root)
                ):
                    raise ValueError("승인 파일럿 commit 불일치")
                if label == "git" and commit != report["inputs"]["commit_sha"]:
                    raise ValueError("Git commit 불일치")
                inputs.mkdir()
                extract_commit(root, commit, temp, inputs)
            else:
                case_id, variant = label.split("-")
                if variant not in ("before", "after"):
                    raise ValueError("알 수 없는 평가 변형")
                i, case = next(
                    (i, c) for i, c in enumerate(cases) if c["id"] == case_id
                )
                if (
                    materialize(inputs, case, variant, documented=i % 2 == 0)
                    != row["input"]
                ):
                    raise ValueError("합성 입력 digest 불일치")
            if label != "git" and tree_digest(inputs) != row["source_tree_sha256"]:
                raise ValueError("보관된 입력 전체 digest 불일치")
            check_report(report, inputs)
            evidence_count += sum(len(f["evidence"]) for f in report["findings"])
            claim_count += sum(len(f["claims"]) for f in report["findings"])
            shutil.rmtree(inputs)
    print(
        f"PASS: 실제 보고서 {len(rows)}개, claim {claim_count}개, 근거 {evidence_count}개 및 원본 재검증"
    )


# Module-sliced review (docs/REVIEW.md#모듈-단위-검토-분할): slice task keys and
# the scope artifact a pilot report references.
SLICE_TASK = re.compile(r"^review\.(?:scope|(?:investigate|verify)\.s\d{3})$")
# Lead follow-ups (docs/REVIEW.md#단서-후속-조사): the whole run's and a slot's.
LEADS_TASK = re.compile(r"^review\.leads(?:\.s\d{3})?$")
# A follow-up the ceiling refused: the reserve for the later work left no room
# for it, or the slot investigation it follows was not run.
LEADS_REFUSED = {("skipped_policy", "leads_not_admitted"), ("skipped_policy", "leads_slot_not_run")}
REVIEW_RECORD_MEDIA = "application/vnd.codeye.review+json"
DEFAULT_MAX_CALLS = 99


# Every review record schema version (schemas/review-record.schema.json).
RECORD_VERSIONS = ("0.2", "0.3", "0.4", "0.5", "0.6", "0.7", "0.8", "0.9", "0.10")


def _kept_docs(directory):
    """The review records and the scope artifact keep_review_artifacts saved."""
    records, scope = [], None
    for path in sorted(directory.glob("*.json")) if directory.is_dir() else []:
        doc = json.loads(path.read_bytes())
        if doc.get("kind") == "review_scope":
            scope = doc
        elif doc.get("schema_version") in RECORD_VERSIONS and "stage" in doc:
            records.append(doc)
    return records, scope


def _context_lines(record):
    return {(e["path"], line) for e in record.get("evidence", [])
            if e.get("origin") == "context" and e.get("kind") in ("code", "test")
            for line in range(e["start_line"], e["end_line"] + 1)}


def _lead_lines(record):
    """The lines of the excerpts a lead follow-up resolved and sent for the
    first time (lead_followup.new_evidence_ids)."""
    new = set((record.get("lead_followup") or {}).get("new_evidence_ids", []))
    return {(e["path"], line) for e in record.get("evidence", []) if e.get("id") in new
            for line in range(e["start_line"], e["end_line"] + 1)}


def _slot_leads(key):
    return bool(LEADS_TASK.match(key)) and key != "review.leads"


def _test_ledger(ledger):
    """Whether the relay ledger is a test ledger (relay --test-upstream)."""
    if ledger is None:
        return False
    lines = Path(ledger).read_text().splitlines()
    return bool(lines) and json.loads(lines[0]).get("upstream") == "test-loopback"


# Report limitations that mean an input of the pilot report was not read.
_UNREAD = ("artifact_rejected", "review_lineage_mismatch", "unrecognized_artifact", "result_manifest", "analysis_artifact_missing")


def option_digests(roles, options):
    """The digests a review call may carry with the review comparison candidates on (options:
    agent option names such as model_investigation_split; docs/REVIEW.md#조사-분리와-보충-후보),
    keyed by (role, purpose, whole run): exactly the selections the options imply for that role
    and exchange. A file the platform always attaches under an option is required (the plain
    selection is then not accepted); one it attaches only when the request needs it (the
    repository map, the lead conditions, the contract comparison form of an unsplit whole-run
    investigation with contracts, the diagnostic cause of a verification of tool candidates) may
    be there or not. Every investigation selection has exactly one role file. Empty without
    options."""
    import hashlib
    from itertools import combinations
    from bundle_checks.common import ROOT

    on = {name.removeprefix("model_") for name in options}
    if not on:
        return {}
    base = ROOT / "prompts/review"
    split, perspectives = "investigation_split" in on, "investigation_perspectives" in on
    mapped, supplements = "repository_map" in on, "review_supplements" in on

    def digest(names):
        h = hashlib.sha256()
        for relative in sorted(names):
            h.update(relative.encode("utf-8") + b"\0" + (base / relative).read_bytes() + b"\0")
        return h.hexdigest()

    def selections(files, required=(), optional=()):
        return {digest(set(files) | set(required) | set(extra)) for n in range(len(optional) + 1)
                for extra in combinations(optional, n)}
    sup = (lambda *names: names if supplements else ())
    out = {}
    for role, selection in roles.items():
        files = set(selection["files"])
        if role == "investigate":
            bare = files - {"investigate.md"}
            for whole in (True, False):
                first = bare | {"investigate-defects.md"} if split and whole else files
                optional = (("repository-map.md",) if mapped else ()) + sup("leads-conditions.md") + (
                    sup("contract-comparison.md") if whole and not split else ())
                out[(role, "", whole)] = selections(first, (), optional)
            # A purpose exchange has its own role file and none of the first exchange's options.
            if split:
                out[(role, "contract_comparisons", True)] = selections(bare | {"investigate-contracts.md"}, sup("contract-comparison.md"))
            if perspectives:
                out[(role, "defect_perspectives", True)] = selections(bare | {"investigate-perspectives.md"})
            continue
        required, optional = {"interpret": (sup("diagnostic-cause.md"), ()),
                              "triage": (sup("diagnostic-cause.md", "snapshot-answers.md"), ()),
                              "verify": (sup("snapshot-answers.md"), sup("diagnostic-cause.md")),
                              "contract": (sup("contract-comparison.md"), ())}.get(role, ((), ()))
        out[(role, "", True)] = out[(role, "", False)] = selections(files, required, optional)
    return out


def row_call(call):
    """A report's review call as a pilot row keeps it: its role, task, outcome and pack digest,
    and its purpose when it is a purpose exchange's (the digest check needs all of them)."""
    out = {k: call.get(k) for k in ("role", "task_key", "outcome", "pack_sha256")}
    if call.get("purpose"):
        out["purpose"] = call["purpose"]
    return out


def session_kinds(report):
    """{slot: kind} of the direct review sessions whose record the report read (code_review
    session_list); a session without a usable record has no kind and is left out."""
    return {s["key"]: s["kind"] for s in (report.get("code_review") or {}).get("session_list") or []
            if s.get("key") and s.get("kind")}


def review_path_digests(call, kinds, path_roles):
    """The pack digests a direct review path call may carry (bundle_checks.review
    review_path_roles), or None for a call of another role. A session's digest follows its kind
    when the report recorded it, either kind's otherwise; a recheck's follows its slot: a static
    analysis result's slot starts with "o" (record.StaticSlot), a model finding's with "r"."""
    role, key = call["role"], call.get("task_key") or ""
    if role == "session":
        kind = kinds.get(key.removeprefix("review.session."))
        chosen = [path_roles["session"][kind]] if kind in path_roles["session"] else path_roles["session"].values()
        return {s["digest"] for s in chosen}
    if role == "recheck":
        slot = key.removeprefix("review.recheck.")
        return {path_roles["recheck"]["static" if slot.startswith("o") else "candidate"]["digest"]}
    return None


# The whole-run investigation's purpose exchanges (record.InvestigationPurposes); a call's other
# purposes (the documents' workflow_selection) keep their role's selection.
PURPOSES = ("contract_comparisons", "defect_perspectives")


def option_key(call):
    """The (role, purpose, whole run) of a row's call, the key of option_digests."""
    purpose = call.get("purpose") if call.get("purpose") in PURPOSES else ""
    return (call["role"], purpose, call.get("task_key") == "review." + call["role"])


def check_coverage(rows, output, root, max_calls=DEFAULT_MAX_CALLS, ledger=None, explorers=(), options=()):
    """The conditions registered before a paid run with slices (docs/EVALUATION.md#회귀-집합-실행).

    Small synthetic cases need no model call in a follow-up slot. Their review calls use the pinned
    Go-only pack digests; a direct review path session or recheck call uses the pinned digest of
    the review-path texts it sends (review_path_digests). The pilot completes with the AI review performed;
    its report reads every review artifact and carries the review ledger
    with the configured ceiling; the ledger's calls_used (the attempt counter
    before the slices plus the slice records) is known and at most the
    ceiling and not below the sent review calls, the lead follow-ups' calls
    included; a slice the ceiling refused (budget_exhausted) or a lead
    follow-up it refused (leads_not_admitted, leads_slot_not_run) has no
    record and no call; the overview and slice investigations do not repeat source
    lines; the slices add source lines and the ledger and llm_exposed_files
    cover the distinct sent files; the relay ledger has no refused or blocked
    request.

    A lead follow-up (docs/REVIEW.md#단서-후속-조사) is not an investigation
    of new lines: its session sends the original candidates' code again by
    design, so its record is outside the repeated-lines rule. The lines of the
    excerpts it resolved count separately (lead_new_lines, and
    lead_lines_not_investigated for those no investigation sent), and
    llm_exposed_files must also cover the files of those excerpts. A short
    synthetic case's slot follow-ups end with no_review_scope like its slots.

    With a test relay ledger (a dry run against the fake upstream) two causes
    are expected rather than failures, and are listed in dry_run_expected: a
    review task the fake upstream's reply fails (review_output_invalid; its
    exposure is then unknown) and a required analyzer this host has not
    configured (tool_not_configured). The two usually come together: with the
    pilot's analyzers missing, review.interpret gets no observation, and the
    fake's interpret reply then has no item to give. Any other cause still
    fails, and a paid run gets no exception. Returns the failures and the
    pilot's numbers."""
    from bundle_checks.review import pack_selection, review_path_roles

    _, roles = pack_selection(("go",))
    # The direct review path's sessions and rechecks send review-path texts, not a role selection.
    path_roles = review_path_roles()
    # An exploring role's calls carry the exploration instructions as one more pack file
    # (reviewpack.WithExploration), so their pinned digest is that selection's.
    explored = pack_selection(("go",), exploration=True)[1]
    roles = {r: explored[r] if r in explorers else v for r, v in roles.items()}
    changed = {r: pack_selection(("go",), exploration=r in explorers, change=True)[1][r] for r in roles}
    # With review comparison candidates on, a call may also carry their instruction files.
    optional = option_digests(roles, options)
    changed_optional = option_digests(changed, options)
    test = _test_ledger(ledger)
    failures, pilot = [], None
    for row in rows:
        label = row["case"]
        if label == "git":
            continue
        if label != "pilot":
            # The planner may reserve slots before it knows how many lines
            # the overview will cover. A reserved slot is not a model call.
            if re.fullmatch(r"Q[0-9]+-(before|after)", label):
                for task in row["tasks"]:
                    key = task["key"]
                    if key == "review.scope" and task["status"] != "succeeded":
                        failures.append(f"{label}: scope inventory {task['status']}")
                    elif (SLICE_TASK.match(key) and key != "review.scope" or _slot_leads(key)) and (task["status"], task["reason"]) != ("skipped_policy", "no_review_scope"):
                        failures.append(f"{label}: unnecessary or incomplete follow-up {key}: {task['status']}/{task['reason']}")
                report = json.loads((output / (label + ".json")).read_text())
                extra_calls = [c["task_key"] for c in report["coverage"].get("review_calls", [])
                               if SLICE_TASK.match(c.get("task_key", "")) or _slot_leads(c.get("task_key", ""))]
                if extra_calls:
                    failures.append(f"{label}: unexpected model calls {extra_calls}")
            for call in row["review_calls"]:
                path_digests = review_path_digests(call, row.get("session_kinds") or {}, path_roles)
                if path_digests is not None:
                    if call["pack_sha256"] not in path_digests:
                        failures.append(f"{label}: {call['role']} {call.get('task_key')} pack digest {call['pack_sha256']} "
                                        f"is not the pinned {' or '.join(sorted(path_digests))}")
                    continue
                want = roles.get(call["role"], {}).get("digest")
                # A pull-request case's investigate, verify and lead calls carry the change
                # instructions with the change context (reviewpack.WithChange).
                also = changed.get(call["role"], {}).get("digest") if re.fullmatch(r"P\d\d", label) and call["role"] in ("investigate", "verify", "leads") else None
                if optional:
                    # With options on only the selections they imply for this exchange.
                    key = option_key(call)
                    allowed = optional.get(key, set()) | (changed_optional.get(key, set()) if also else set())
                    if call["pack_sha256"] not in allowed:
                        failures.append(f"{label}: {call['role']} {key[1] or 'call'} pack digest {call['pack_sha256']} is not "
                                        f"a selection the review options imply")
                elif call["pack_sha256"] not in (want, also):
                    failures.append(f"{label}: {call['role']} pack digest {call['pack_sha256']} is not the pinned {want}")
            continue
        report = json.loads((output / "pilot.json").read_bytes())
        tasks = {t["key"]: t for t in report["tasks"]}
        book = (report.get("code_review") or {}).get("ledger")
        records, scope = _kept_docs(output / "pilot")
        overview = next((r for r in records if r["stage"] == "investigate" and "slice" not in r), None)
        slice_inv = [r for r in records if r["stage"] == "investigate" and "slice" in r]
        windows = [_context_lines(r) for r in [overview or {}, *slice_inv]]
        combined = set().union(*windows)
        overview_paths = {path for path, _ in windows[0]}
        sent_paths = {path for path, _ in combined}
        lead_records = [r for r in records if r["stage"] == "leads"]
        lead_lines = set().union(*map(_lead_lines, lead_records))
        exposed_paths = sent_paths | {path for path, _ in lead_lines}
        exhausted = [k for k, t in tasks.items() if SLICE_TASK.match(k) and t["status"] == "budget_exhausted"
                     or LEADS_TASK.match(k) and (t["status"], t.get("reason")) in LEADS_REFUSED]
        recorded = {"review." + r["stage"] + ("." + r["slice"]["key"] if "slice" in r else "") for r in records
                    if "slice" in r or r["stage"] == "leads"}
        review_calls = report["coverage"].get("review_calls", [])
        called = {c.get("task_key") for c in review_calls}
        # The whole-run investigation's purpose exchanges are outside the ceiling (record.IsPurposeTask).
        sent_calls = sum(1 for c in review_calls if c.get("request_sha256") and c.get("purpose") not in PURPOSES)
        exposed = report["coverage"].get("llm_exposed_files")
        calls_used = book["calls_used"] if book else None
        lead_tasks = {}
        for k, t in tasks.items():
            if LEADS_TASK.match(k):
                state = t["status"] + ("/" + t["reason"] if t.get("reason") else "")
                lead_tasks[state] = lead_tasks.get(state, 0) + 1
        ledger_sent = sum(m["files_sent_to_model"] for m in book["modules"]) if book else None
        fake = sorted(k for k, t in tasks.items() if k.startswith("review.") and t["status"] == "failed" and t["reason"] == "review_output_invalid") if test else []
        unconfigured = sorted(k for k, t in tasks.items() if t["required_for_verdict"] and t["status"] == "unsupported" and t["reason"] == "tool_not_configured") if test else []
        unrecorded = sorted(k for k, t in tasks.items() if k.startswith("review.") and t["status"] in ("failed", "timed_out"))
        unread = sorted(x for x in report["limitations"] if x.startswith(_UNREAD))
        expected = []
        pilot = {"calls_used": calls_used, "recorded_calls": sum(len(r.get("calls", [])) for r in records), "max_calls": max_calls,
                 "slice_tasks": sum(1 for k in tasks if SLICE_TASK.match(k)), "slices_admitted": len(slice_inv),
                 "slice_tasks_budget_exhausted": sum(1 for k in exhausted if SLICE_TASK.match(k)),
                 "lead_tasks": sum(lead_tasks.values()), "lead_tasks_by_status": dict(sorted(lead_tasks.items())),
                 "lead_tasks_refused": sum(1 for k in exhausted if LEADS_TASK.match(k)),
                 "lead_records": len(lead_records), "lead_calls": sum(1 for c in review_calls if LEADS_TASK.match(c.get("task_key", ""))),
                 "lead_new_lines": sum((r.get("lead_followup") or {}).get("new_lines", 0) for r in lead_records),
                 "lead_lines_not_investigated": len(lead_lines - combined),
                 "report_lead_followups": (report.get("code_review") or {}).get("lead_followups"),
                 "overview_files": len(overview_paths), "files_sent_by_records": len(sent_paths), "new_source_lines": len(combined - windows[0]), "ledger_status": book and book["status"],
                 "ledger_files_sent_to_model": ledger_sent, "llm_exposed_files": exposed, "review_tasks_without_record": unrecorded, "dry_run_expected": expected}
        if unread:
            failures.append(f"pilot: report did not read {unread}")
        if row["status"] != "completed" or row["ai_review"] != "performed":
            other = sorted(k for k, t in tasks.items() if t["required_for_verdict"] and t["status"] != "succeeded" and k not in unconfigured)
            if test and row["ai_review"] == "performed" and not other and set(unrecorded) <= set(fake) and (fake or unconfigured):
                expected.append(f"pilot {row['status']}: required analyzers not configured on this host {unconfigured}; fake upstream reply rejected {fake}")
            else:
                failures.append(f"pilot: status {row['status']}, AI review {row['ai_review']}")
        if scope is None or scope["budget"]["max_calls"] != max_calls or book is None or book["max_calls"] != max_calls:
            failures.append("pilot: no scope artifact and ledger with the configured ceiling")
        if not isinstance(calls_used, int) or calls_used > max_calls:
            failures.append(f"pilot: ledger calls_used {calls_used} unknown or above the ceiling {max_calls}")
        elif calls_used < sent_calls:
            failures.append(f"pilot: ledger calls_used {calls_used} below the {sent_calls} sent review calls")
        if set(exhausted) & (recorded | called):
            failures.append(f"pilot: slices or lead follow-ups the ceiling refused with a record or a call {sorted(set(exhausted) & (recorded | called))}")
        if sum(map(len, windows)) != len(combined):
            failures.append("pilot: the same source lines reached two investigate requests")
        if not combined - windows[0]:
            failures.append("pilot: no additional source lines reached the model")
        if not isinstance(ledger_sent, int) or ledger_sent < len(sent_paths):
            failures.append(f"pilot: ledger files sent to the model {ledger_sent} below {len(sent_paths)} distinct files")
        if exposed is None and fake and set(unrecorded) <= set(fake):
            expected.append(f"llm_exposed_files unknown: the fake upstream reply was rejected for {fake}")
        elif not isinstance(exposed, int) or exposed < len(exposed_paths):
            failures.append(f"pilot: llm_exposed_files {exposed} below {len(exposed_paths)} distinct files")
    if ledger is not None:
        entries = [json.loads(line) for line in Path(ledger).read_text().splitlines() if line.strip()]
        bad = [r.get("type") for r in entries if r.get("type") in ("refused", "blocked")]
        if bad:
            failures.append(f"relay ledger: {len(bad)} refused or blocked requests")
        if explorers:
            # Direct reading on: every request of an exploring role declares the platform tools
            # (quality_eval.exploration_gap); one without them means the agents never offered them.
            import quality_eval
            requests = quality_eval.ledger_delta(entries)["requests"]
            gap = quality_eval.exploration_gap(requests, explorers)
            if gap:
                failures.append(f"relay ledger: direct reading is on for {', '.join(explorers)} but requests went "
                                f"without the platform tools {gap}")
            if pilot is not None:
                pilot["exploring_turns"] = sum(1 for q in requests if quality_eval.exploring_turn(q))
    return failures, pilot


def run(base, root, env, web=True, coverage_check=True, build_root=None, dump=None):
    """build_root is the checkout the pull-request cases' test build comes from (default root);
    dump, a fake upstream's --dump directory, lets a dry run check what the pull-request
    cases' requests carried (regression_pull_requests.plumbing)."""
    import quality_eval
    import regression_pull_requests
    budget, timeout_s = pilot_settings(os.environ)
    deadline = run_deadline(os.environ)
    explorers = quality_eval.exploring_roles(budget)
    direct = direct_model(os.environ, explorers)
    if direct is None:
        require_ledger(explorers, os.environ)
        relay = Path(os.environ["CODEYE_PILOT_RELAY_FILE"]).resolve(strict=True)
        model = json.loads(relay.read_text())["model"]
    else:
        relay = None
        print("NOTE: " + direct["label"], file=sys.stderr)
    output = Path(os.environ["CODEYE_PILOT_RESULTS"]).resolve()
    output.mkdir(mode=0o700, parents=True, exist_ok=False)
    binary = base / "codeye"
    opencode = shutil.which("opencode")
    go = shutil.which("go")
    if not (opencode and go):
        raise RuntimeError("Go/OpenCode 실행 파일이 필요합니다")
    work = base / "pilot"
    work.mkdir(mode=0o700)
    source = work / "source"
    source.mkdir()
    qa = root / "fixtures/regression"
    materialize = runpy.run_path(str(qa / "corpus.py"))["materialize"]
    cases = json.loads((qa / "corpus.json").read_text())
    selected = (
        os.environ.get("CODEYE_PILOT_CASES", "").split(",")
        if os.environ.get("CODEYE_PILOT_CASES")
        else None
    )
    dataset = []
    for i, case in enumerate(cases):
        for variant in ("before", "after"):
            label = f"{case['id']}-{variant}"
            if selected and label not in selected:
                continue
            rel = uuid4().hex
            digest = materialize(source / rel, case, variant, documented=i % 2 == 0)
            dataset.append((label, rel, digest))
    for label in FIXED_INPUTS:
        if selected and label in selected:
            rel = uuid4().hex
            dataset.append((label, rel, materialize_fixed_input(root, source / rel, label)))
    commit = pilot_commit(root)
    if not selected or "pilot" in selected:
        rel = uuid4().hex
        path = source / rel
        path.mkdir()
        extract_commit(root, commit, work, path)
        dataset.append(("pilot", rel, commit))
    original_trees = {label: tree_digest(source / rel) for label, rel, _ in dataset}
    git_smoke = not selected or "git" in selected
    pull_requests = regression_pull_requests.selected_cases(root, selected)
    unknown = sorted(set(selected or []) - {label for label, _, _ in dataset} - {c["id"] for c in pull_requests} - {"git", "pilot"})
    if unknown:
        raise ValueError(f"알 수 없는 사례 {unknown}")
    if not dataset and not git_smoke and not pull_requests:
        raise ValueError("선택한 사례가 없습니다")
    setting_args = quality_eval.agent_setting_args(budget, timeout_s)
    if relay is not None and (budget or timeout_s is not None):
        # The relay must serve the settings as given (quality_eval.py run's check): the front for
        # direct reading, its input, output and deadline limits, the efforts its model takes.
        quality_eval.check_relay_settings(budget, json.loads(relay.read_text()), timeout_s)
    # What the agents were given, next to the results (check_coverage reads it).
    (output / "agent-settings.json").write_text(json.dumps(
        {"agent_budget": budget, "model_timeout_seconds": timeout_s, "exploring_roles": list(explorers),
         "run_deadline_seconds": deadline, "agent_args": [*(direct["recorded_args"] if direct else []), *setting_args],
         **({"direct_model_run": direct["label"]} if direct else {})}, ensure_ascii=False, indent=2) + "\n")

    def agent_args(root_id):
        return [
            *(["--git", shutil.which("git"), "--git-host", "github.com"] if git_smoke else []),
            "--model-source-root", root_id,
            *common_args(),
        ]

    def common_args():
        # Every agent's arguments but the sources it may send to the model.
        return [
            "--go", go,
            "--go-mod-cache", subprocess.check_output([go, "env", "GOMODCACHE"], text=True).strip(),
            "--opencode", opencode,
            *(direct["model_args"] if direct else ["--model", "codeye-gateway/" + model, "--model-relay-file", relay]),
            # 비밀정보 선별이 있어야 모듈 단위 slice가 실행된다. 호출 상한은 시도마다 적용된다.
            *(["--gitleaks", os.environ["CODEYE_PILOT_GITLEAKS"]] if os.environ.get("CODEYE_PILOT_GITLEAKS") else []),
            *(["--review-max-calls", os.environ["CODEYE_PILOT_REVIEW_MAX_CALLS"]] if os.environ.get("CODEYE_PILOT_REVIEW_MAX_CALLS") else []),
            # 파일럿 사본의 Python·JS 모듈은 ruff·eslint가 판정에 필요하다. name=path를 공백으로
            # 구분해 주면 에이전트 플래그 --name path가 된다(예: ruff=/abs/ruff node=/abs/node).
            *[a for spec in os.environ.get("CODEYE_PILOT_TOOLS", "").split() for a in ("--" + spec.partition("=")[0], spec.partition("=")[2])],
            # 검토 설정(직접 읽기, effort, 역할별 설정, 호출 제한시간, 출력 상한).
            *setting_args,
        ]

    if web:
        subprocess.run(["npm", "run", "build"], cwd=root / "web", check=True)
    # 파일럿의 두 노드는 승인한 고정 사본에만 접근한다. 비용 장부와 키는 source 밖에 있다.
    rows = []
    if dataset or git_smoke:
        with Cluster(base, binary, env, source, agent_args=agent_args, agents=2, max_workers=2,
                     label="fixed inputs", web_dir=root / "web/dist" if web else None, agent_path=env["PATH"], pool_max=2) as cluster:
            api, cli, origin, user, children = cluster.api, cluster.cli, cluster.origin, cluster.user, cluster.children
            root_id = cluster.root_id
            provider = (
                json.loads(cli("provider", "add", "--kind", "github", "--host", "github.com"))["id"]
                if git_smoke
                else None
            )
            outstanding = {}
            start = time.monotonic()
            for label, rel, digest in dataset:
                project = api.request(
                    "POST",
                    "projects",
                    {
                        "name": label,
                        "source": {
                            "kind": "local",
                            "source_root_id": root_id,
                            "relative_path": rel,
                        },
                    },
                )
                run_id = api.enqueue(project["id"])
                outstanding[run_id] = (label, rel, digest)
            if git_smoke:
                git_project = api.request(
                    "POST",
                    "projects",
                    {
                        "name": "git-acquisition",
                        "source": {
                            "kind": "git",
                            "provider_id": provider,
                            "repository_url": "https://github.com/jihoon22-lee/CODEYE.git",
                            "branch": "main",
                        },
                    },
                )
                outstanding[api.enqueue(git_project["id"])] = ("git", None, None)
            rows = []
            while outstanding:
                if any(p.poll() is not None for p in children):
                    raise RuntimeError("파일럿 프로세스 종료")
                elapsed = time.monotonic() - start
                if elapsed > deadline:
                    # Reports and summary.json of the finished cases are already stored.
                    not_collected = [label for label, _, _ in outstanding.values()]
                    (output / "summary.json").write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n")
                    (output / "not-collected.json").write_text(json.dumps(
                        {"run_deadline_seconds": deadline, "elapsed_seconds": round(elapsed, 1),
                         "not_collected": not_collected}, ensure_ascii=False, indent=2) + "\n")
                    raise RuntimeError(deadline_failure(deadline, elapsed, not_collected))
                for run_id, (label, rel, digest) in list(outstanding.items()):
                    run = api.request("GET", "runs/" + run_id)
                    if run["status"] in {"failed", "cancelled", "recovery_required"}:
                        raise RuntimeError(f"{label} run {run_id} 상태 {run['status']}")
                    if run["status"] not in {"completed", "partial"}:
                        continue
                    report = api.request(
                        "GET", f"runs/{run_id}/report?format=json&include_code=true"
                    )
                    if (
                        report["run_id"] != run_id
                        or report["inputs"]["snapshot_id"] != run["snapshot_id"]
                    ):
                        raise RuntimeError("보고서 입력 참조 불일치")
                    dest = output / (label + ".json")
                    dest.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
                    keep_review_artifacts(report, cluster.work / "artifacts", output / label)
                    if label == "git":
                        digest = report["inputs"]["commit_sha"]
                        if (
                            not digest
                            or len(digest) not in (40, 64)
                            or report["inputs"]["source_kind"] != "git"
                            or report["coverage"]["ai_review"]["status"] == "performed"
                            or not any(
                                t["key"].startswith("review.")
                                and t["reason"] == "model_source_not_approved"
                                for t in report["tasks"]
                            )
                        ):
                            raise RuntimeError("Git commit 고정 또는 모델 전송 정책 불일치")
                    elif tree_digest(source / rel) != original_trees[label]:
                        raise RuntimeError(f"{label} 원본 입력이 변경됐습니다")
                    if label not in ("git", "pilot", *FIXED_INPUTS):
                        assert (
                            hashlib.sha256(
                                (source / rel / "metrics.go").read_bytes()
                            ).hexdigest()
                            == digest
                        )
                    row = {
                        "case": label,
                        "input": digest,
                        "source_tree_sha256": original_trees.get(label),
                        "run_id": run_id,
                        "snapshot_id": run["snapshot_id"],
                        "manifest": report["inputs"]["manifest_sha256"],
                        "status": run["status"],
                        "ai_review": report["coverage"]["ai_review"]["status"],
                        "summary": report["summary"],
                        "tasks": [
                            {k: v for k, v in t.items() if k in ("key", "status", "reason")}
                            for t in report["tasks"]
                        ],
                        "review_calls": [row_call(c) for c in report["coverage"].get("review_calls", [])],
                        "elapsed_s": round(time.monotonic() - start, 1),
                    }
                    kinds = session_kinds(report)
                    if kinds:
                        row["session_kinds"] = kinds
                    print(
                        label,
                        row["status"],
                        row["ai_review"],
                        "findings",
                        row["summary"]["total_findings"],
                        flush=True,
                    )
                    rows.append(row)
                    del outstanding[run_id]
                    (output / "summary.json").write_text(
                        json.dumps(rows, ensure_ascii=False, indent=2) + "\n"
                    )
                if outstanding:
                    time.sleep(1)
            if web:
                inspected = next(
                    (row for row in rows if row["summary"]["total_findings"]), rows[0]
                )
                browser_link = work / "browser-launch"
                cli("login-link", "--user", user, "--output", browser_link, "--origin", origin)
                from browser_smoke import published_report

                published_report(
                    root, env, origin, browser_link, inspected["case"], inspected["run_id"]
                )
    if pull_requests:
        # The pull-request cases: a test build, a fake GitHub API and a local Git mirror
        # (scripts/regression_pull_requests.py).
        fixture = regression_pull_requests.build_fixture(base, build_root or root, env)
        rows.extend(regression_pull_requests.run(base, root, env, fixture, common_args(), output, pull_requests, deadline))
        (output / "summary.json").write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n")
    proof = None
    if direct and explorers:
        # Written before the checks that can stop the run, so the counts survive a failure.
        proof = direct_reading_proof(rows, output, explorers)
        (output / DIRECT_READING_FILE).write_text(json.dumps(proof, ensure_ascii=False, indent=2) + "\n")
        print(direct_reading_line(proof), flush=True)
        if proof["verdict"] != "verified":
            print("NOTE: " + proof["verdict_text"] + "; this run does not verify direct reading",
                  file=sys.stderr, flush=True)
    if coverage_check:
        ceiling = int(os.environ.get("CODEYE_PILOT_REVIEW_MAX_CALLS") or DEFAULT_MAX_CALLS)
        failures, pilot = check_coverage(rows, output, root, ceiling, os.environ.get("CODEYE_PILOT_LEDGER"),
                                         explorers=explorers, options=[k for k in budget or {} if k in quality_eval.REVIEW_OPTION_SWITCHES])
        (output / "coverage-check.json").write_text(
            json.dumps({"failures": failures, "pilot": pilot}, ensure_ascii=False, indent=2) + "\n")
        print("coverage", json.dumps(pilot, ensure_ascii=False), flush=True)
        if failures:
            raise RuntimeError("모듈 단위 검토 조건 불충족: " + "; ".join(failures))
    # A dry run whose pilot is partial only for the causes check_coverage
    # expects of the fake upstream and this host (dry_run_expected).
    expected_partial = coverage_check and pilot is not None and any(e.startswith("pilot ") for e in pilot["dry_run_expected"])
    if dataset and not any(
        row["status"] == "completed" and row["ai_review"] == "performed"
        for row in rows
    ):
        raise RuntimeError("전체 모델 검토를 거친 완료 보고서가 없습니다")
    for row in rows:
        if row["case"] == "pilot" and not expected_partial and (
            row["status"] != "completed" or row["ai_review"] != "performed"
        ):
            raise RuntimeError(
                "개인 프로젝트 파일럿 검토가 부분 완료됐습니다. 기록된 사유를 확인하세요."
            )
    if pull_requests:
        # Whatever the model answered: the pull requests were pinned and reviewed with their change.
        broken = regression_pull_requests.plumbing(root, rows, output, dump)
        # The pre-registered criteria of each case (pull-request-score.json).
        missed, scores = regression_pull_requests.score(root, rows, output)
        print("pull requests", json.dumps({k: v["failures"] for k, v in scores.items()}, ensure_ascii=False), flush=True)
        if broken:
            raise RuntimeError("pull request 경로 조건 불충족: " + "; ".join(broken))
        # A dry run's fake answers carry no quality: its criteria are written, not judged.
        # Nor does a direct model run judge quality: it only checks that the product works.
        if missed and direct:
            print("NOTE: pull request criteria not met (not judged in a direct model run): " + "; ".join(missed), flush=True)
        elif missed and not _test_ledger(os.environ.get("CODEYE_PILOT_LEDGER")):
            raise RuntimeError("pull request 사례 사전 기준 불충족: " + "; ".join(missed))
    print(
        f"PASS: 실제 회귀 보고서 {len(rows)}개 게시·조회, 공개 파일럿 기준 {commit[:12]}"
        + (f" [{direct['label']}]" if direct else "")
        + (f" [direct reading {proof['verdict']}]" if proof else "")
    )


_NORMALIZE = [
    (re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"), "<uuid>"),
    (re.compile(r"\bev_[0-9a-f]{24}\b"), "<evidence>"),
    (re.compile(r"\bobs_[0-9a-f]{20}\b"), "<observation>"),
    (re.compile(r"\b[0-9a-f]{64}\b"), "<sha256>"),
    (re.compile(r"\b[0-9a-f]{32}\b"), "<dir>"),
    (re.compile(r"/tmp/[^\s\"'\\]+"), "<tmp>"),
    # OpenCode's system prompt names the day the request was sent, so two
    # runs on either side of midnight would otherwise differ in every request.
    (re.compile(r"Today's date: [A-Z][a-z]{2} [A-Z][a-z]{2} [0-9]{2} [0-9]{4}"), "Today's date: <date>"),
]


def normalized_requests(dump):
    """The (role, prompt) of every request a fake_model_upstream.py --dump
    directory holds (either API shape), with run-specific identities replaced (UUIDs, evidence
    and observation IDs bound to the snapshot digest, digests, the random
    source directory, temporary paths and the date OpenCode's system prompt
    gives)."""
    out = []
    for path in sorted(Path(dump).glob("*.json")):
        payload = json.loads(path.read_bytes())
        text = "\n".join(m["content"] for m in payload_messages(payload))
        for pattern, repl in _NORMALIZE:
            text = pattern.sub(repl, text)
        role = re.search(r"^Role: ([a-z]+)$", text, re.M)
        out.append((role.group(1) if role else "unknown", text))
    return out


def compare_dumps(baseline, candidate):
    """Requests of candidate missing from baseline and the reverse, as multisets."""
    from collections import Counter

    a, b = Counter(normalized_requests(baseline)), Counter(normalized_requests(candidate))
    return {"baseline": sum(a.values()), "candidate": sum(b.values()),
            "only_baseline": sorted(Counter({k: n for k, n in (a - b).items()}).elements()),
            "only_candidate": sorted(Counter({k: n for k, n in (b - a).items()}).elements())}


def dry_run(args, root):
    """The regression set through the product with a --test-upstream relay:
    a temporary PostgreSQL, the binary built from --build-root, no web build
    and no browser. The relay's ledger must be a test ledger; a real ledger is
    refused, so this never sends a model request."""
    from test_postgres import temporary_postgres

    header = json.loads(Path(args.ledger).read_text().splitlines()[0])
    if header.get("upstream") != "test-loopback":
        raise SystemExit("--dry-run needs the ledger of a relay started with --test-upstream")
    env = dict(os.environ, CODEYE_PILOT_RELAY_FILE=str(args.relay_file), CODEYE_PILOT_RESULTS=str(args.results),
               CODEYE_PILOT_CASES=args.cases, CODEYE_PILOT_LEDGER=str(args.ledger))
    for key in MODEL_KEY_VARIABLES:
        env.pop(key, None)
    settings = {**{SETTING_VARIABLES[name]: "1" if getattr(args, name) else None for name in SWITCH_SETTINGS},
                SETTING_VARIABLES["model_explore_budget"]: args.model_explore_budget,
                SETTING_VARIABLES["model_effort"]: args.model_effort, SETTING_VARIABLES["model_roles"]: args.model_roles,
                SETTING_VARIABLES["model_timeout"]: args.model_timeout,
                SETTING_VARIABLES["review_output_tokens"]: args.review_output_tokens,
                SETTING_VARIABLES["model_review_path"]: args.model_review_path,
                SETTING_VARIABLES["model_recheck_static_off"]: "1" if args.model_recheck_static_off else None,
                RUN_DEADLINE_VARIABLE: args.run_deadline}
    for key, value in (("CODEYE_PILOT_GITLEAKS", args.gitleaks), ("CODEYE_PILOT_REVIEW_MAX_CALLS", args.max_calls), ("CODEYE_PILOT_COMMIT", args.pilot_commit),
                       ("CODEYE_PILOT_TOOLS", " ".join(args.tool or [])), *settings.items()):
        env.pop(key, None)
        if value:
            env[key] = str(value)
    pilot_settings(env)  # a malformed setting stops before the database and the build
    run_deadline(env)
    os.environ.clear()
    os.environ.update(env)
    with tempfile.TemporaryDirectory(prefix="codeye-pilot-dry-") as directory:
        base = Path(directory)
        with temporary_postgres(base) as (url, penv, _):
            penv = {k: v for k, v in penv.items() if k not in MODEL_KEY_VARIABLES}
            penv["CODEYE_DATABASE_URL"] = url
            subprocess.run(["go", "build", "-o", str(base / "codeye"), "./cmd/codeye"], cwd=args.build_root, env=penv, check=True)
            subprocess.run([str(base / "codeye"), "migrate"], cwd=base, env=penv, check=True, capture_output=True, timeout=120)
            run(base, root, penv, web=False, coverage_check=not args.no_coverage_check, build_root=args.build_root, dump=args.dump)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(
        description="보관한 회귀 보고서를 같은 입력과 대조한다"
    )
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--audit-results", type=Path)
    mode.add_argument("--dry-run", action="store_true", help="test-upstream relay only (no model request)")
    mode.add_argument("--compare-dumps", nargs=2, type=Path, metavar=("BASELINE", "CANDIDATE"))
    parser.add_argument("--relay-file", type=Path)
    parser.add_argument("--ledger", type=Path)
    parser.add_argument("--results", type=Path)
    parser.add_argument("--cases", default="")
    parser.add_argument("--gitleaks")
    parser.add_argument("--tool", action="append", help="agent tool flag as name=path, e.g. ruff=/abs/ruff (repeatable)")
    parser.add_argument("--max-calls", type=int)
    # Review settings of the agents (codeye agent's options of the same names; validated as
    # quality_eval.py run validates them). --pilot takes them as CODEYE_PILOT_* variables.
    parser.add_argument("--model-explore", action="store_true", help="investigate and verify calls read the snapshot "
                        "through the platform's tools (needs a --messages-front Claude relay)")
    parser.add_argument("--model-explore-budget", metavar="JSON", help="exploration budget, a JSON object of "
                        "tool_calls, bytes, read_lines, read_bytes, grace (0: the default)")
    parser.add_argument("--model-effort", help="reasoning effort of every review call")
    parser.add_argument("--model-roles", metavar="JSON", help="per-role settings: effort, output_tokens, "
                        "timeout_seconds, explore")
    parser.add_argument("--model-timeout", type=int, metavar="SECONDS", help="model call time limit, 1..1800 seconds")
    parser.add_argument("--review-output-tokens", type=int, help="output cap of one review call")
    for name in SWITCH_SETTINGS[1:]:
        parser.add_argument("--" + name.replace("_", "-"), action="store_true",
                            help="review comparison candidate (docs/REVIEW.md#조사-분리와-보충-후보)")
    parser.add_argument("--model-review-path", choices=("excerpt", "direct", "auto"),
                        help="review path (docs/REVIEW.md#검토-경로; auto, the default, when not given); --pilot takes it as CODEYE_PILOT_REVIEW_PATH")
    parser.add_argument("--model-recheck-static-off", action="store_true",
                        help="turn off the direct path's recheck of static analysis results "
                        "(docs/REVIEW.md#정적-분석-결과-다시-확인); --pilot takes it as CODEYE_PILOT_RECHECK_STATIC_OFF")
    parser.add_argument("--run-deadline", type=int, metavar="SECONDS", help="how long the run waits for all its "
                        f"reports, {RUN_DEADLINE_BOUNDS[0]}..{RUN_DEADLINE_BOUNDS[1]} seconds (default {DEFAULT_RUN_DEADLINE}); "
                        "--pilot takes it as " + RUN_DEADLINE_VARIABLE)
    parser.add_argument("--pilot-commit", help="commit of this repository the pilot copies (default bcfad99)")
    parser.add_argument("--build-root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--no-coverage-check", action="store_true", help="baseline build without slices")
    parser.add_argument("--dump", type=Path, help="the fake upstream's --dump directory: check what the pull-request cases' requests carried")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    if args.audit_results:
        audit_reports(args.audit_results, root)
    elif args.compare_dumps:
        diff = compare_dumps(*args.compare_dumps)
        for side in ("only_baseline", "only_candidate"):
            diff[side] = [{"role": role, "bytes": len(text.encode()), "sha256": hashlib.sha256(text.encode()).hexdigest()[:16]}
                          for role, text in diff[side]]
        print(json.dumps(diff, ensure_ascii=False, indent=1))
    else:
        if not (args.relay_file and args.ledger and args.results and args.cases):
            raise SystemExit("--dry-run needs --relay-file, --ledger, --results and --cases")
        dry_run(args, root)

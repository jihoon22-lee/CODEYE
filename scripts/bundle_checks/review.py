"""Review record, environment example and review instruction checks."""

from __future__ import annotations

import copy
import hashlib
import json
import re
from pathlib import Path, PurePosixPath

from .common import ROOT, ensure, expect_invalid, source_location, within_root, yaml_file


def document_scope(path: str) -> str:
    p = PurePosixPath(path)
    if p.suffix.lower() not in {".md", ".markdown", ".mdx", ".rst", ".adoc", ".asciidoc"}:
        return str(p.parent)
    name = p.name.lower()
    if (name.startswith(("readme", "contributing")) or name in {"agents.md", "agent.md", "claude.md",
            "claude.local.md", "gemini.md"} or (name == "copilot-instructions.md" and p.parent.name.lower() == ".github")):
        return str(p.parent)
    dirs = p.parent.parts
    for i in range(len(dirs) - 1, -1, -1):
        if dirs[i].lower() in {"docs", "doc"}:
            return str(PurePosixPath(*dirs[:i]))
    return str(p.parent)


def evidence_document_scope(evidence: dict, root: Path | None = None) -> str:
    directive = evidence.get("directive_path")
    if directive is None:
        return document_scope(evidence["path"])
    page = PurePosixPath(directive)
    scope = document_scope(directive)
    src = PurePosixPath(evidence["path"])
    formats = {".py": {".md", ".markdown", ".rst"}, ".rs": {".md", ".markdown"}}
    ensure(evidence["kind"] == "document" and page.suffix.lower() in formats.get(src.suffix, set())
           and not page.is_absolute() and ".." not in page.parts and src.is_relative_to(PurePosixPath(scope)),
           "Source API documentation provenance is invalid")
    if root is not None:
        ensure((root / page).is_file(), "Source API documentation page is missing")
    return scope


def package_reference_scope(evidence: dict, root: Path | None = None, redacted: bool = False) -> str | None:
    package = evidence.get("package_reference")
    if package is None:
        return None
    manifest, entry = (PurePosixPath(package[field]) for field in ("manifest_path", "entry_path"))
    doc = PurePosixPath(evidence["path"])
    scope = manifest.parent
    runtime_exts = {".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"}
    excluded_dirs = {"dist", "build", "out", "node_modules", "vendor", "third_party", "testdata", "test", "tests", "__tests__"}
    ensure(evidence["kind"] == "document" and "directive_path" not in evidence and doc.suffix.lower() in {".md", ".mdx", ".markdown"}
           and manifest.name == "package.json" and not manifest.is_absolute() and ".." not in manifest.parts
           and not entry.is_absolute() and ".." not in entry.parts and entry.is_relative_to(scope)
           and entry.suffix.lower() in runtime_exts and not excluded_dirs.intersection(p.lower() for p in entry.parent.parts)
           and not entry.name.lower().endswith((".d.ts", ".d.mts", ".d.cts", ".test-d.ts"))
           and entry.name.lower() not in {"test.js", "test.ts"} and not entry.stem.lower().endswith((".test", ".spec"))
           and ".min." not in entry.name.lower()
           and not doc.is_relative_to(scope) and not scope.is_relative_to(PurePosixPath(evidence_document_scope(evidence))),
           "Package documentation provenance is invalid")
    ensure(all((field in package) != redacted for field in ("name", "callable", "export")), "Package names violate report export mode")
    if root is not None:
        for key, p in (("manifest", manifest), ("entry", entry)):
            ensure(hashlib.sha256((root / p).read_bytes()).hexdigest() == package[key + "_sha256"],
                   "Package documentation blob mismatch: " + str(p))
        if not redacted:
            ensure(json.loads((root / manifest).read_bytes()).get("name") == package["name"], "Package name differs from its manifest")
    return str(scope)


def document_claim_covers(evidence: list[dict], scope: str, statement: str, redacted: bool = False) -> bool:
    outside = [e for e in evidence if not PurePosixPath(scope).is_relative_to(PurePosixPath(evidence_document_scope(e)))]
    if not outside:
        return True
    def names(name: str) -> bool:
        boundary = r"a-zA-Z0-9_.$@/\-"
        return re.search(rf"(?<![{boundary}]){re.escape(name)}(?![{boundary}])", statement) is not None

    anchors = [e for e in outside if "package_reference" in e]
    for anchor in anchors:
        if package_reference_scope(anchor, redacted=redacted) != scope:
            return False
        package = anchor["package_reference"]
        if not redacted and not (names(package["callable"]) or (package["export"] != "default" and names(package["name"]) and names(package["export"]))):
            return False
    return bool(anchors) and all(any(
        "directive_path" not in doc and doc["path"] == anchor["path"]
        and doc.get("blob_sha256", doc.get("sha256")) == anchor.get("blob_sha256", anchor.get("sha256"))
        and (anchor["start_line"] - doc["end_line"] == 1 or doc["start_line"] - anchor["end_line"] == 1)
        for anchor in anchors) for doc in outside if "package_reference" not in doc)


def check_environment_example(doc: dict) -> None:
    """Bind the discovery examples to the fixture input bytes and evidence IDs."""
    root = ROOT / "fixtures/modules/input"
    for r in doc.get("environment", {}).get("requirements", []):
        src = r["source"]
        sha = hashlib.sha256((root / src["path"]).read_bytes()).hexdigest()
        ensure(sha == src["sha256"], "Environment requirement blob mismatch: " + src["path"])
        binding = "\0".join([doc["snapshot_manifest_digest"], src["path"], sha, f'{src["start_line"]}:{src["end_line"]}'])
        ensure(r["evidence_id"] == "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24], "Environment evidence ID mismatch")
    for d in doc.get("documents", {}).get("items", []):
        ensure(d["applies_to"] in (str(PurePosixPath(d["path"]).parent), document_scope(d["path"])),
               "Unexpected document applicability: " + d["path"])
        if d["sha256"] is not None:
            body = (root / d["path"]).read_bytes()
            ensure(hashlib.sha256(body).hexdigest() == d["sha256"] and len(body) == d["size_bytes"], "Document blob mismatch: " + d["path"])


ROLE_STAGES = ("environment", "documents", "investigate", "interpret", "verify")
PACK_ROLES = ("environment", "documents", "investigate", "interpret", "leads", "triage", "verify", "contract")


def compact_json(text: str) -> bytes:
    """Remove the whitespace json.Indent added outside strings; the result is
    the exact record bytes the worker wrote (escapes are kept as written)."""
    out, in_string, escaped = [], False, False
    for ch in text:
        if in_string:
            out.append(ch)
            if escaped:
                escaped = False
            elif ch == "\\":
                escaped = True
            elif ch == '"':
                in_string = False
        elif ch == '"':
            in_string = True
            out.append(ch)
        elif ch not in " \t\r\n":
            out.append(ch)
    return "".join(out).encode("utf-8")


# Language guides follow the snapshot's in-scope source ecosystems (A29).
# The example snapshot has Go source only; TestReviewExampleRecords checks
# that selection against the worker.
ROLE_LANGUAGES = ("cpp", "go", "java", "javascript", "python", "rust")
# The review-path lists (docs/REVIEW.md#검토-경로-지침, reviewpack.ReviewPathNames):
# each text is sent on its own, so no list may name a core, role, domain,
# language, exploration, change or option file.
REVIEW_PATH_NAMES = {
    "direct": ("review", "review_docs", "timeout_followup", "wrapup"),
    "recheck": ("questions", "questions_fix", "answers", "answers_limit", "compare", "format", "limit", "parse"),
    "recheck_static": ("questions", "questions_fix", "answers", "answers_limit", "compare", "format", "limit", "parse"),
}


def check_review_path(pack: dict, pack_dir: Path) -> None:
    """The review_path section: the three lists with every name, each file
    in the pack, ending with one line feed, and none of them a file a role
    selection uses."""
    section = pack.get("review_path")
    ensure(isinstance(section, dict) and tuple(section) == tuple(REVIEW_PATH_NAMES), "review path lists")
    reserved = {"pack.yaml", pack["core"], pack["domains"], pack["exploration"], pack["change"], *pack["roles"].values(), *pack["languages"].values()}
    for value in pack["options"].values():
        reserved |= set(value.values()) if isinstance(value, dict) else {value}
    for name, names in REVIEW_PATH_NAMES.items():
        entries = section[name]
        ensure(isinstance(entries, dict) and sorted(entries) == sorted(names), "review path names: " + name)
        ensure(len(set(entries.values())) == len(entries), "review path file under two names: " + name)
        for key, file in entries.items():
            ensure(file not in reserved, f"review path {name}.{key} names a role-selection file")
            path = within_root(pack_dir / file)
            ensure(path.is_file(), "Missing review path text: " + file)
            body = path.read_bytes()
            ensure(body.endswith(b"\n") and not body.endswith(b"\n\n") and b"\r" not in body, "review path text line ends: " + file)
ROLE_EXAMPLE_LANGUAGES = ("go",)


def pack_selection(languages=ROLE_EXAMPLE_LANGUAGES, exploration=False, change=False) -> tuple[dict, dict]:
    """The review instructions: identity, files and per-role digests (sha256
    over pack.yaml and the role's selected files) for the given in-scope
    ecosystems. exploration adds the direct reading instructions to every
    role's files (reviewpack.WithExploration; only investigate and verify
    calls explore); change adds the pull-request change instructions
    (reviewpack.WithChange; only the investigate, lead follow-up and verify
    calls of a pull-request run that carry its change context)."""
    pack_file = ROOT / "prompts/review/pack.yaml"
    pack = yaml_file(pack_file)
    ensure(pack["id"] == "review" and pack["status"] == "default" and pack["schema_version"] == "0.2", "review pack identity")
    ensure(tuple(pack["roles"]) == PACK_ROLES, "review roles")
    ensure(pack.get("exploration") == "exploration.md" and pack.get("change") == "change.md", "review optional instructions")
    ensure(tuple(pack["languages"]) == ROLE_LANGUAGES and all(f == f"languages/{eco}.md" for eco, f in pack["languages"].items()), "review language guides")
    check_review_path(pack, pack_file.parent)
    for guide in pack["languages"].values():
        ensure(within_root(pack_file.parent / guide).is_file(), "Missing review prompt: " + guide)
    selected = [pack["languages"][eco] for eco in sorted(set(languages)) if eco in pack["languages"]]
    roles = {}
    for role, file in pack["roles"].items():
        names = sorted({"pack.yaml", pack["core"], file, pack["domains"], *selected, *(["exploration.md"] if exploration else []), *(["change.md"] if change else [])})
        digest = hashlib.sha256()
        for relative in names:
            path = within_root(pack_file.parent / relative)
            ensure(path.is_file(), "Missing review prompt: " + relative)
            digest.update(relative.encode("utf-8") + b"\0" + path.read_bytes() + b"\0")
        roles[role] = {"files": names, "digest": digest.hexdigest()}
    return pack, roles


def review_path_selection(list_name: str, names) -> dict:
    """The files and digest of the review-path texts names of list_name a
    call sends (reviewpack.ForReviewPath): pack.yaml and the files those
    names map to in pack.yaml's review_path section, without repeats and
    sorted, hashed the way a role's selection is."""
    pack_file = ROOT / "prompts/review/pack.yaml"
    pack = yaml_file(pack_file)
    check_review_path(pack, pack_file.parent)
    entries = pack["review_path"][list_name]
    for name in names:
        ensure(name in entries, f"unknown review-path text {list_name}.{name}")
    files = sorted({"pack.yaml", *(entries[name] for name in names)})
    digest = hashlib.sha256()
    for relative in files:
        digest.update(relative.encode("utf-8") + b"\0" + within_root(pack_file.parent / relative).read_bytes() + b"\0")
    return {"files": files, "digest": digest.hexdigest()}


def review_path_roles() -> dict:
    """The selections of the direct review path's calls, by role and kind
    (a session's kind is record.SessionKindCode or SessionKindDocuments).

    A session (internal/worker/review/sessions.go, sessionTask) sends the
    direct list's review text, or review_docs for a documents session, with
    the wrap-up note and the time-out follow-up. A recheck
    (internal/worker/review/recheck.go, recheckTask) sends every text of its
    list: recheck for a model finding, recheck_static for a static analysis
    result (a slot whose key starts with "o", record.StaticSlot)."""
    return {
        "session": {
            "code": review_path_selection("direct", ("review", "wrapup", "timeout_followup")),
            "documents": review_path_selection("direct", ("review_docs", "wrapup", "timeout_followup")),
        },
        "recheck": {
            "candidate": review_path_selection("recheck", REVIEW_PATH_NAMES["recheck"]),
            "static": review_path_selection("recheck_static", REVIEW_PATH_NAMES["recheck_static"]),
        },
    }


def carries_upstream_evidence(record: dict, *upstream: dict) -> bool:
    """An excerpt ID is bound to path, blob and lines: a record's excerpt
    with the ID of an upstream excerpt is one of the upstream entries
    unchanged (record.CarriesUpstreamEvidence)."""
    variants = {}
    for u in upstream:
        for e in u.get("evidence", []):
            variants.setdefault(e["id"], []).append(e)
    return all(e in variants.get(e["id"], [e]) for e in record.get("evidence", []))


def shared_excerpt(record: dict, upstream: dict) -> dict:
    """The first excerpt of record whose ID upstream also holds."""
    ids = {e["id"] for e in upstream["evidence"]}
    return next(e for e in record["evidence"] if e["id"] in ids)


def check_stage_examples(docs: dict, raw: dict, pack: dict, roles: dict) -> None:
    """Bind the review stage examples to the fixture bytes, the pack
    files, each other (upstream SHA-256, candidates) and the scope rules."""
    root = ROOT / "fixtures/modules/input"
    first = docs["environment"]
    for stage in ROLE_STAGES:
        doc = docs[stage]
        ensure(doc["stage"] == stage and doc["pack"] == {"id": pack["id"], "version": pack["version"]}, "review stage or pack: " + stage)
        ensure(all(doc[k] == first[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id")), "review examples of different attempts")
        catalog = {}
        for e in doc["evidence"]:
            body = (root / e["path"]).read_bytes()
            sha = hashlib.sha256(body).hexdigest()
            ensure(sha == e["sha256"] and 1 <= e["start_line"] <= e["end_line"] <= len(body.splitlines()), "review evidence blob or range: " + e["path"])
            binding = "\0".join([doc["snapshot_manifest_digest"], e["path"], sha, f'{e["start_line"]}:{e["end_line"]}'])
            ensure(e["id"] == "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24] and e["id"] not in catalog, "review evidence ID")
            evidence_document_scope(e, root)
            package_reference_scope(e, root)
            catalog[e["id"]] = e
        cited = []
        for key in ("environment_notes", "contracts", "conflicts", "questions", "instruction_notes", "candidates", "verifications"):
            for item in doc.get(key, []):
                for field in ("evidence_ids", "first_evidence_ids", "second_evidence_ids", "supporting_evidence_ids", "counterevidence_ids"):
                    cited.extend(item.get(field, []))
        ensure(all(ref in catalog for ref in cited), "review cites evidence it was not given: " + stage)
        # A rule of a sub-directory is never generalized to a parent scope.
        def covers(ids, scope):
            dirs = [evidence_document_scope(catalog[i]) for i in ids]
            return all(d == "." or scope == d or scope.startswith(d + "/") for d in dirs)
        for group, field in (("contracts", "statement"), ("questions", "question")):
            for c in doc.get(group, []):
                ensure(document_claim_covers([catalog[id] for id in c["evidence_ids"]], c["applies_to"], c[field]),
                       "review scope generalized: " + c["applies_to"])
        for c in doc.get("conflicts", []):
            ensure(covers(c["first_evidence_ids"] + c["second_evidence_ids"], c["scope"]), "review conflict scope generalized")
        observations = {o["id"] for o in doc["observations"]}
        for c in doc.get("candidates", []):
            ensure(set(c.get("observation_ids", [])) <= observations, "review candidate cites an unknown observation")
        for call in doc["calls"]:
            ensure(call["role"] == stage and call["pack_files"] == roles[stage]["files"] and call["pack_sha256"] == roles[stage]["digest"], "review call pack digest: " + stage)
            ensure(call["pack_id"] == pack["id"] and call["pack_version"] == pack["version"], "review call pack identity")
        for u in doc["upstream"]:
            if u["state"] == "accepted" and u["source"].startswith("review."):
                sibling = u["source"][len("review."):]
                ensure(hashlib.sha256(compact_json(raw[sibling])).hexdigest() == u["sha256"], "review upstream digest: " + u["source"])
    verify = docs["verify"]
    upstream = docs["investigate"].get("candidates", []) + docs["interpret"].get("candidates", [])
    ensure(verify.get("candidates", []) == upstream, "verify candidates differ from the accepted upstream candidates")
    ensure(carries_upstream_evidence(verify, docs["investigate"], docs["interpret"]), "verify evidence changes an upstream excerpt of the same ID")
    ensure([c["id"] for c in verify.get("candidates", [])] == [v["candidate_id"] for v in verify.get("verifications", [])], "review verification coverage")


def check_probe_example(validator, role_docs: dict, role_raw: dict) -> int:
    """Check the independently read probe location against the overview and snapshot."""
    raw = (ROOT / "examples/review/investigate-probe.json").read_text(encoding="utf-8")
    probe_example = json.loads(raw)
    root = ROOT / "fixtures/modules/input"

    def check(doc: dict) -> None:
        validator.validate(doc)
        base = role_docs["investigate"]
        ensure(all(doc[k] == base[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id", "pack")), "probe attempt identity")
        upstream = {u["source"]: u for u in doc["upstream"]}
        docs_source = upstream["review.documents"]
        ensure(docs_source["state"] == "accepted" and docs_source["sha256"] == hashlib.sha256(compact_json(role_raw["documents"])).hexdigest(), "probe documents digest")
        probe = doc["contract_probe"]
        idx = probe["contract_index"]
        comparisons = [c for c in doc["contract_comparisons"] if c["contract_index"] == idx]
        contracts = role_docs["documents"]["contracts"]
        ensure(idx <= len(contracts) and len(comparisons) == 1 and comparisons[0]["status"] == "unknown", "probe unresolved comparison")
        scope = comparisons[0]["applies_to"]
        ensure(PurePosixPath(scope).is_relative_to(PurePosixPath(contracts[idx - 1]["applies_to"])) and
               comparisons[0]["document_evidence_ids"] == contracts[idx - 1]["evidence_ids"], "probe scope or document citation differs")
        ids = [c["id"] for c in probe["candidates"]]
        ensure(len(ids) == len(set(ids)), "duplicate probe location")
        for candidate in probe["candidates"]:
            ensure(PurePosixPath(candidate["path"]).is_relative_to(PurePosixPath(scope)), "probe source outside comparison scope")
            path = source_location(candidate, root)
            sha = hashlib.sha256(path.read_bytes()).hexdigest()
            start, end = candidate["start_line"], candidate["end_line"]
            binding = "\0".join([doc["snapshot_manifest_digest"], candidate["path"], sha, f"{start}:{end}"])
            ensure(candidate["sha256"] == sha and end - start < 16 and
                   candidate["id"] == "loc_" + hashlib.sha256(binding.encode()).hexdigest()[:24], "probe location binding")
            if symbol := candidate.get("symbol"):
                excerpt = "\n".join(path.read_text(encoding="utf-8").splitlines()[start - 1:end])
                ensure(re.search(r"(?<![\w$])" + re.escape(symbol) + r"(?![\w$])", excerpt), "probe source symbol missing")

    check(probe_example)
    negatives = {
        "probe on a legacy record": lambda d: d.update(schema_version="0.2"),
        "probe for another contract": lambda d: d["contract_probe"].update(contract_index=1),
        "probe literal expression": lambda d: d["contract_probe"].update(literals=["Charge()"]),
        "probe location used as evidence": lambda d: d["contract_comparisons"][0].update(code_evidence_ids=[d["contract_probe"]["candidates"][0]["id"]]),
        "probe location digest drift": lambda d: d["contract_probe"]["candidates"][0].update(sha256="0" * 64),
        "probe location outside file": lambda d: d["contract_probe"]["candidates"][0].update(end_line=1000),
        "probe invented source symbol": lambda d: d["contract_probe"]["candidates"][0].update(symbol="Absent"),
    }
    for name, edit in negatives.items():
        d = copy.deepcopy(probe_example)
        edit(d)
        expect_invalid(name, check, d)
    return len(negatives)


def check_workflow_example(validator, pack: dict, roles: dict) -> int:
    root = ROOT / "fixtures/modules/workflows/input"
    example = json.loads((ROOT / "examples/review/documents-workflow.json").read_text(encoding="utf-8"))

    def check(doc: dict) -> None:
        validator.validate(doc)
        ensure(doc["pack"] == {"id": pack["id"], "version": pack["version"]}, "workflow document pack")
        for call in doc["calls"]:
            ensure(call["pack_files"] == roles["documents"]["files"] and call["pack_sha256"] == roles["documents"]["digest"],
                   "workflow document role digest")
        selected = doc.get("workflow_selections", [])
        indices = [entry["contract_index"] for entry in selected]
        ensure(indices == sorted(set(indices)) and (not indices or indices[-1] <= len(doc["contracts"])) and
               sum(len(entry["route_digests"]) for entry in selected) <= 4, "workflow routes exceed contract or selection bounds")
        for excerpt in doc["evidence"]:
            p = source_location(excerpt, root)
            sha = hashlib.sha256(p.read_bytes()).hexdigest()
            bind = "\0".join([doc["snapshot_manifest_digest"], excerpt["path"], sha, f'{excerpt["start_line"]}:{excerpt["end_line"]}'])
            ensure(excerpt["kind"] == "document" and excerpt["sha256"] == sha and
                   excerpt["id"] == "ev_" + hashlib.sha256(bind.encode()).hexdigest()[:24], "workflow document evidence")

    check(example)
    no_choice = copy.deepcopy(example)
    no_choice.pop("workflow_selections")
    no_choice["calls"].append(dict(no_choice["calls"][0], attempt=2, purpose="workflow_selection",
                                  outcome="output_rejected", output_errors=["workflow_selection_invalid"]))
    check(no_choice)
    negatives = {
        "workflow selections on a legacy record": lambda d: d.update(schema_version="0.2"),
        "workflow selection of absent contract": lambda d: d["workflow_selections"][0].update(contract_index=2),
        "workflow selection repeats contract": lambda d: d["workflow_selections"].append({"contract_index": 1, "route_digests": ["0" * 64]}),
        "workflow alias persisted as selection": lambda d: d["workflow_selections"][0].update(route_digests=["R1"]),
        "workflow call before accepted document response": lambda d: d["calls"].insert(0, no_choice["calls"][1]),
        "workflow call repeated": lambda d: d["calls"].extend([no_choice["calls"][1], dict(no_choice["calls"][1], attempt=3)]),
    }
    for name, edit in negatives.items():
        bad = copy.deepcopy(example)
        edit(bad)
        expect_invalid(name, check, bad)
    return len(negatives) + check_workflow_reading_example(validator, pack, roles)


def check_workflow_reading_example(validator, pack: dict, roles: dict) -> int:
    root = ROOT / "fixtures/modules/workflow-reading/input"
    docs_path = ROOT / "examples/review/documents-workflow-reading.json"
    raw_docs = docs_path.read_text(encoding="utf-8")
    documents = json.loads(raw_docs)
    investigation = json.loads((ROOT / "examples/review/investigate-workflow-reading.json").read_text(encoding="utf-8"))
    validator.validate(documents)

    def check(doc: dict) -> None:
        validator.validate(doc)
        ensure(all(doc[k] == documents[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id", "pack")), "workflow reading attempt binding")
        ensure(doc["pack"] == {"id": pack["id"], "version": pack["version"]}, "workflow reading pack")
        for record in (documents, doc):
            for call in record["calls"]:
                role = roles[record["stage"]]
                ensure(call["pack_files"] == role["files"] and call["pack_sha256"] == role["digest"], "workflow reading role digest")
        upstream = next(u for u in doc["upstream"] if u["source"] == "review.documents")
        ensure(upstream["state"] == "accepted" and upstream["sha256"] == hashlib.sha256(compact_json(raw_docs)).hexdigest(), "workflow reading document digest")
        reading = doc["workflow_reading"]
        matching = [s for s in documents["workflow_selections"] if s["contract_index"] == reading["contract_index"]]
        ensure(len(matching) == 1 and reading["route_digest"] in matching[0]["route_digests"], "workflow reading has no selected route")
        scope = PurePosixPath(documents["contracts"][reading["contract_index"] - 1]["applies_to"])
        catalog = {e["id"]: e for e in doc["evidence"]}
        ids = [reading[k] for k in ("read_evidence_id", "change_evidence_id", "test_evidence_id")]
        ensure(len(set(ids)) == 3 and all(e in catalog for e in ids), "workflow reading has duplicate or missing source")
        ensure([catalog[id]["kind"] for id in ids] == ["code", "code", "test"], "workflow reading source kinds")
        for id in ids:
            e = catalog[id]
            path = source_location(e, root)
            sha = hashlib.sha256(path.read_bytes()).hexdigest()
            bind = "\0".join([doc["snapshot_manifest_digest"], e["path"], sha, f'{e["start_line"]}:{e["end_line"]}'])
            ensure(e["origin"] == "context" and PurePosixPath(e["path"]).is_relative_to(scope) and
                   e["sha256"] == sha and id == "ev_" + hashlib.sha256(bind.encode()).hexdigest()[:24], "workflow reading source binding")
        comparison, = doc["contract_comparisons"]
        ensure(comparison["status"] == "unknown" and comparison["code_evidence_ids"] == ids[:1], "workflow context changed model comparison")

    check(investigation)
    negatives = {
        "workflow reading on an older record": lambda d: d.update(schema_version="0.2"),
        "workflow reading unselected route": lambda d: d["workflow_reading"].update(route_digest="0" * 64),
        "workflow reading missing test": lambda d: d["workflow_reading"].update(test_evidence_id="ev_" + "0" * 24),
        "workflow reading test replaced by handler": lambda d: d["workflow_reading"].update(test_evidence_id=d["workflow_reading"]["read_evidence_id"]),
        "workflow reading promoted to model citation": lambda d: d["contract_comparisons"][0]["code_evidence_ids"].append(d["workflow_reading"]["test_evidence_id"]),
    }
    for name, edit in negatives.items():
        bad = copy.deepcopy(investigation)
        edit(bad)
        expect_invalid(name, check, bad)
    return len(negatives)


def check_contract_example(validator, pack: dict, roles: dict) -> int:
    """Verify the snapshot and prior comparison for a scripted final role."""
    fixture = ROOT / "fixtures/modules/input"
    directory = ROOT / "examples/review/contract"
    raw = {stage: (directory / f"{stage}.json").read_text(encoding="utf-8")
           for stage in ("documents", "investigate", "contract")}
    documents, investigate, final = (json.loads(raw[stage]) for stage in raw)
    for parent in (documents, investigate):
        validator.validate(parent)

    def check(final):
        validator.validate(final)
        identity = ("snapshot_manifest_digest", "run_id", "attempt_id")
        ensure(all(final[key] == documents[key] == investigate[key] for key in identity), "contract example identity")
        expected_upstream = {f"review.{stage}": hashlib.sha256(compact_json(raw[stage])).hexdigest()
                             for stage in ("documents", "investigate")}
        ensure(len(final["upstream"]) == 2 and {u["source"]: u["sha256"] for u in final["upstream"]} == expected_upstream,
               "contract example parent digest")
        ensure(final["pack"] == {"id": pack["id"], "version": pack["version"]}, "contract example pack")
        call, = final["calls"]
        ensure(call["attempt"] == 1 and call["outcome"] == "accepted" and call["pack_files"] == roles["contract"]["files"]
               and call["pack_sha256"] == roles["contract"]["digest"], "contract example call provenance")
        comparison, = final["contract_comparisons"]
        index = investigate["contract_probe"]["contract_index"]
        prior = next(x for x in investigate["contract_comparisons"] if x["contract_index"] == index)
        ensure(prior["status"] == "unknown" and comparison["status"] == "match", "contract example transition")
        ensure(all(comparison[key] == prior[key] for key in ("contract_index", "applies_to", "document_evidence_ids"))
               and comparison["document_evidence_ids"] == documents["contracts"][index - 1]["evidence_ids"], "contract example scope or document")
        evidence = {}
        for e in final["evidence"]:
            body = (fixture / e["path"]).read_bytes()
            sha = hashlib.sha256(body).hexdigest()
            start, end = e["start_line"], e["end_line"]
            binding = "\0".join([final["snapshot_manifest_digest"], e["path"], sha, f"{start}:{end}"])
            ensure(sha == e["sha256"] and 1 <= start <= end <= len(body.split(b"\n"))
                   and e["id"] not in evidence and e["id"] == "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24],
                   "contract evidence binding")
            evidence[e["id"]] = e
        for evidence_id in comparison["document_evidence_ids"]:
            ensure(evidence_id in evidence and evidence[evidence_id]["kind"] == "document"
                   and all(evidence[evidence_id] in parent["evidence"] for parent in (documents, investigate)), "contract document provenance")
        fresh_code = False
        for evidence_id in comparison["code_evidence_ids"]:
            ensure(evidence_id in evidence, "contract comparison cites an unknown excerpt")
            e = evidence[evidence_id]
            scope = comparison["applies_to"]
            ensure(e["kind"] in {"code", "test"} and (scope == "." or e["path"] == scope or e["path"].startswith(scope + "/")),
                   "contract cites out-of-scope or non-code evidence")
            fresh_code |= e["kind"] == "code" and any(
                not any(old["kind"] == "code" and old["path"] == e["path"] and old["start_line"] <= line <= old["end_line"]
                        for old in investigate["evidence"])
                for line in range(e["start_line"], e["end_line"] + 1))
        ensure(fresh_code, "contract finding without fresh scoped implementation")

    check(final)

    def case(mutation):
        changed = copy.deepcopy(final)
        mutation(changed)
        return changed

    cases = {
        "contract on schema 0.2": lambda d: d.update(schema_version="0.2"),
        "contract omitted parent": lambda d: d["upstream"].pop(),
        "contract unbound parent": lambda d: d["upstream"][0].update(sha256="0" * 64),
        "contract changed scope": lambda d: d["contract_comparisons"][0].update(applies_to="svc/b"),
        "contract without implementation": lambda d: d["contract_comparisons"][0].update(code_evidence_ids=[]),
        "contract with documentation as implementation": lambda d: d["contract_comparisons"][0].update(
            code_evidence_ids=d["contract_comparisons"][0]["document_evidence_ids"]),
        "contract with three calls": lambda d: d["calls"].extend(d["calls"] * 2),
        "partial without matching and violating conditions": lambda d: d["contract_comparisons"][0].update(status="partial"),
    }
    for name, mutation in cases.items():
        expect_invalid(name, check, case(mutation))
    return len(cases)


# The slice examples (docs/REVIEW.md#모듈-단위-검토-분할): the review.scope
# artifact and the first slice's records of fixtures/modules/slices/input,
# written by TestSliceExampleRecords. That snapshot has Go, JavaScript and
# Python source.
SLICE_EXAMPLE_LANGUAGES = ("go", "javascript", "python")
SLICE_EXAMPLE_FILES = ("scope", "investigate.s001", "verify.s001")


def slice_examples() -> dict:
    return {name: (ROOT / "examples/review/slices" / (name + ".json")).read_text(encoding="utf-8") for name in SLICE_EXAMPLE_FILES}


def secondary_segment(rule: dict, path: str):
    """The secondary-path segment of the rule a file path's directories
    match (case-insensitive; a segment with / matches consecutive
    directories; not_for_go segments skip .go files), or None. Mirrors
    record.SecondaryRule.Match."""
    dirs = path.lower().split("/")[:-1]
    for seg in rule["segments"]:
        if path.endswith(".go") and seg in rule["not_for_go"]:
            continue
        parts = seg.split("/")
        if any(dirs[i:i + len(parts)] == parts for i in range(len(dirs) - len(parts) + 1)):
            return seg
    return None


def check_scope_artifact(scope: dict) -> None:
    """The scope artifact rules the schema cannot express: blobs of the
    fixture, every eligible file in exactly one place, covered_by_overview
    exactly for the files the overview sent, per-module counts, slot keys in
    order within the plan's slots, file classes from the recorded rule and
    primary slots before secondary ones (docs/REVIEW.md#검토-우선순위)."""
    root = ROOT / "fixtures/modules/slices/input"
    offered = scope["overview"]["offered"]
    ensure(offered == sorted(offered), "scope offered files are not sorted")
    line_coverage = scope["schema_version"] == "0.3"
    placed = {}
    windows = {}
    files = (list(scope["overview"]["files"]) + [f for s in scope["slices"] for f in s["files"]]
             + list(scope.get("excluded", [])) + list(scope.get("unplanned", [])))

    def add_window(path, start, end):
        ensure(1 <= start <= end <= placed[path]["total_lines"], "scope window outside file: " + path)
        previous = windows.setdefault(path, [])
        ensure(not any(start <= b and a <= end for a, b in previous), "scope windows overlap: " + path)
        previous.append((start, end))

    for f in files:
        path = f["path"]
        if line_coverage and path in placed:
            previous = placed[path]
            ensure(f["state"] == "planned" and previous["state"] in ("covered_by_overview", "planned")
                   and all(f[k] == previous[k] for k in ("module", "sha256", "total_lines", "class", "rank")), "scope continuation differs from file: " + path)
        else:
            ensure(path not in placed, "scope file in two places: " + path)
            placed[path] = f
            ensure(hashlib.sha256((root / path).read_bytes()).hexdigest() == f["sha256"], "scope file blob: " + path)
            ensure((f["state"] == "covered_by_overview") == (path in offered), "scope covered_by_overview differs from offered: " + path)
        ensure(f["planned_bytes"] <= f["bound_bytes"], "scope planned bytes above the bound: " + f["path"])
        if line_coverage and f["state"] == "planned":
            add_window(path, f["start_line"], f["start_line"] + f["planned_lines"] - 1)
    for omitted in scope.get("omitted", []):
        add_window(omitted["path"], omitted["start_line"], omitted["end_line"])
    if line_coverage:
        for path, f in placed.items():
            overview_lines = f["planned_lines"] if f["state"] == "covered_by_overview" else 0
            ensure(overview_lines + sum(end - start + 1 for start, end in windows.get(path, [])) == f["total_lines"],
                   "scope file lines do not add up: " + path)
    ensure(set(offered) <= set(placed), "scope offered file outside the plan")
    for m in scope["modules"]:
        held = sum(1 for f in placed.values() if f["module"] == m["id"] and f["state"] != "not_planned")
        ensure(held + m["files_not_planned"] == m["files_eligible"], "scope module count: " + m["id"])
        if line_coverage:
            ensure(sum(1 for f in placed.values() if f["module"] == m["id"] and f["state"] == "not_planned") == m["files_not_planned"],
                   "scope unscheduled file count: " + m["id"])
    for i, s in enumerate(scope["slices"]):
        key = f"s{i + 1:03d}"
        ensure(s["key"] == key and s["investigate_task"] == "review.investigate." + key and s["verify_task"] == "review.verify." + key, "scope slice keys out of order")
        ensure({f["module"] for f in s["files"]} <= set(s["modules"]), "scope slice file outside its modules: " + key)
    if scope["schema_version"] == "0.1":
        return
    ensure(len(scope["slices"]) <= scope["limits"]["slots"], "scope fills more slots than the plan made")
    rule = scope["priority"]["secondary"]
    for f in files:
        seg = secondary_segment(rule, f["path"])
        want = "secondary_path:" + seg if seg else f.get("secondary") if f.get("secondary") == "generated_file" else None
        ensure(f.get("secondary") == want and (f["class"] == "secondary") == (want is not None), "scope file class differs from the rule: " + f["path"])
    for m in scope["modules"]:
        own = [f for f in placed.values() if f["module"] == m["id"]]
        ensure(m["files_secondary"] >= sum(1 for f in own if f["class"] == "secondary") and m["files_secondary_not_planned"] <= min(m["files_secondary"], m["files_not_planned"]), "scope module secondary count: " + m["id"])
    tiers = {"changed": 0, "neighbor": 1, None: 2}
    slot_tiers = [tiers[s.get("pull_request")] for s in scope["slices"]]
    ensure(slot_tiers == sorted(slot_tiers), "scope pull request slots not in order")
    if not line_coverage:
        for tier in tiers.values():
            classes = [s["class"] for s in scope["slices"] if tiers[s.get("pull_request")] == tier]
            ensure(classes == sorted(classes, key=lambda c: c == "secondary"), "scope secondary slot before a primary one")
    for s in scope["slices"]:
        ensure(s["class"] == s["files"][0]["class"] and s["rank"] == s["files"][0]["rank"] and all(f["class"] == s["class"] for f in s["files"]), "scope slot class differs from its files: " + s["key"])


def check_slice_examples(raw: dict, validators: dict) -> int:
    """Validate and bind the slice examples; returns the negative cases run."""

    record_v, scope_v = validators["review-record.schema.json"], validators["review-scope.schema.json"]
    docs = {name: json.loads(text) for name, text in raw.items()}
    pack, roles = pack_selection(SLICE_EXAMPLE_LANGUAGES)

    def check(docs: dict) -> None:
        scope = docs["scope"]
        scope_v.validate(scope)
        check_scope_artifact(scope)
        root = ROOT / "fixtures/modules/slices/input"
        entry = scope["slices"][0]
        for name in ("investigate.s001", "verify.s001"):
            doc = docs[name]
            record_v.validate(doc)
            stage = name.split(".")[0]
            # A slot investigation that offered leads is on 0.9 (docs/REVIEW.md#단서-후속-조사).
            versions = ("0.3", "0.7", "0.9") if stage == "investigate" else ("0.3", "0.7")
            ensure(doc["schema_version"] in versions and doc["stage"] == stage and doc.get("slice") == {"key": entry["key"], "modules": entry["modules"]}, "slice record identity: " + name)
            ensure(all(doc[k] == scope[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id", "pack")), "slice record of another attempt: " + name)
            for e in doc["evidence"]:
                body = (root / e["path"]).read_bytes()
                sha = hashlib.sha256(body).hexdigest()
                binding = "\0".join([doc["snapshot_manifest_digest"], e["path"], sha, f'{e["start_line"]}:{e["end_line"]}'])
                ensure(sha == e["sha256"] and e["id"] == "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24], "slice evidence blob or ID: " + e["path"])
            for call in doc["calls"]:
                ensure(call["role"] == stage and call["pack_files"] == roles[stage]["files"] and call["pack_sha256"] == roles[stage]["digest"], "slice call pack digest: " + name)
            by_source = {u["source"]: u for u in doc["upstream"]}
            ensure(by_source.get("review.scope", {}).get("sha256") == hashlib.sha256(compact_json(raw["scope"])).hexdigest(), "slice upstream scope digest: " + name)
        if scope["schema_version"] == "0.3":
            planned = {(f["path"], f["start_line"], f["start_line"] + f["planned_lines"] - 1) for f in entry["files"]}
            sent = {(e["path"], e["start_line"], e["end_line"]) for e in docs["investigate.s001"]["evidence"] if e.get("origin") == "context" and e["kind"] in ("code", "test")}
        else:
            planned = {f["path"] for f in entry["files"] if f["state"] == "planned"}
            sent = {e["path"] for e in docs["investigate.s001"]["evidence"] if e.get("origin") == "context" and e["kind"] in ("code", "test")}
        ensure(sent and sent <= planned, "slice request outside its planned scope")
        verify = docs["verify.s001"]
        inv = {u["source"]: u for u in verify["upstream"]}.get("review.investigate.s001", {})
        ensure(inv.get("sha256") == hashlib.sha256(compact_json(raw["investigate.s001"])).hexdigest(), "slice verify upstream investigate digest")
        ensure(verify["candidates"] == docs["investigate.s001"]["candidates"], "slice verify candidates differ from its investigate candidates")
        ensure(carries_upstream_evidence(verify, docs["investigate.s001"]), "slice verify evidence changes an investigate excerpt of the same ID")

    check(docs)

    def case(name: str, edit) -> tuple[str, dict]:
        d = copy.deepcopy(docs)
        edit(d)
        return name, d

    def first_file(d):
        return d["scope"]["slices"][1]["files"][1]

    negative = [
        case("slice record without slice", lambda d: d["investigate.s001"].pop("slice")),
        case("0.2 record with a slice", lambda d: d["investigate.s001"].update(schema_version="0.2")),
        case("slice key outside the supported range", lambda d: d["verify.s001"]["slice"].update(key="s1000")),
        case("slice of nine modules", lambda d: d["investigate.s001"]["slice"].update(modules=[f"go:m{i}" for i in range(9)])),
        case("slice verify given an interpret candidate", lambda d: d["verify.s001"]["candidates"][0].update(origin="interpret")),
        case("slice interpret record", lambda d: d["investigate.s001"].update(stage="interpret")),
        case("slice verify relabels an investigate excerpt", lambda d: shared_excerpt(d["verify.s001"], d["investigate.s001"]).update(origin="declaration")),
        case("whole-run record bound to a slice", lambda d: [d["investigate.s001"].pop("slice"), d["investigate.s001"].update(schema_version="0.2")]),
        case("scope file in two slices", lambda d: d["scope"]["slices"][2]["files"].append(dict(first_file(d)))),
        case("scope offered not sorted", lambda d: d["scope"]["overview"]["offered"].reverse()),
        case("scope covered file the overview did not send", lambda d: first_file(d).update(state="covered_by_overview")),
        case("scope state outside the enum", lambda d: first_file(d).update(state="verified")),
        case("scope not_planned miscount", lambda d: d["scope"]["modules"][0].update(files_not_planned=1)),
        case("scope screen outside the enum", lambda d: d["scope"].update(screen="unscreened")),
        case("scope not_screened without its limitation", lambda d: d["scope"].update(screen="not_screened")),
        case("scope ceiling above the supported limit", lambda d: d["scope"]["budget"].update(max_calls=2014)),
        case("scope slice out of order", lambda d: d["scope"]["slices"].reverse()),
        case("scope slot key past s999", lambda d: d["scope"]["slices"][0].update(key="s1000")),
        case("scope fills more slots than planned", lambda d: d["scope"]["limits"].update(slots=len(d["scope"]["slices"]) - 1)),
        case("scope slot limit from older incompatible layout", lambda d: d["scope"]["limits"].update(max_slices=32)),
        case("scope without its priority rule", lambda d: d["scope"].pop("priority")),
        case("scope secondary file without a reason", lambda d: first_file(d).update({"class": "secondary"})),
        case("scope primary file below a secondary path", lambda d: d["scope"]["priority"]["secondary"]["segments"].append("store")),
        case("scope rank outside the enum", lambda d: first_file(d).update(rank="core")),
        case("scope severity without observations", lambda d: first_file(d).update(severity="high")),
        case("scope planned file in the excluded list", lambda d: d["scope"]["excluded"].append(dict(d["scope"]["slices"][-1]["files"].pop(), state="planned"))),
        case("scope 0.1 shape labelled 0.2", lambda d: [d["scope"].pop("priority"), d["scope"].pop("excluded"), d["scope"].update(schema_version="0.1")]),
    ]
    for name, d in negative:
        expect_invalid(name, check, d)
    return len(negative)


# The triage examples (docs/REVIEW.md#도구-진단-분류): the first triage slot's
# records of fixtures/modules/triage/input, written by
# TestDiagnosticTriageReachesTheReport.
TRIAGE_EXAMPLE_FILES = ("triage.t001", "verify.t001")


def triage_examples() -> dict:
    return {name: (ROOT / "examples/review/triage" / (name + ".json")).read_text(encoding="utf-8") for name in TRIAGE_EXAMPLE_FILES}


def check_triage_examples(raw: dict, validators: dict) -> int:
    """Validate and bind the triage examples; returns the negative cases run.
    Beyond the schema: evidence bound to the fixture blobs, groups that do
    not share a diagnostic and cite only sent excerpts, a problem group's
    candidate carrying exactly its diagnostics, cross_tool exactly for
    groups of two tools, and the slot's verify bound to its triage record."""

    record_v = validators["review-record.schema.json"]
    docs = {name: json.loads(text) for name, text in raw.items()}
    pack, roles = pack_selection(("go",))
    root = ROOT / "fixtures/modules/triage/input"

    def check(docs: dict) -> None:
        triage, verify = docs["triage.t001"], docs["verify.t001"]
        for name, doc in docs.items():
            record_v.validate(doc)
            stage = name.split(".")[0]
            ensure(doc["schema_version"] == "0.8" and doc["stage"] == stage and doc["slice"] == {"key": "t001", "modules": []}, "triage record identity: " + name)
            ensure(all(doc[k] == triage[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id", "pack")), "triage record of another attempt: " + name)
            ensure(doc["pack"] == {"id": pack["id"], "version": pack["version"]}, "triage record pack: " + name)
            for e in doc["evidence"]:
                body = (root / e["path"]).read_bytes()
                sha = hashlib.sha256(body).hexdigest()
                binding = "\0".join([doc["snapshot_manifest_digest"], e["path"], sha, f'{e["start_line"]}:{e["end_line"]}'])
                ensure(sha == e["sha256"] and 1 <= e["start_line"] <= e["end_line"] <= len(body.split(b"\n"))
                       and e["id"] == "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24], "triage evidence blob or ID: " + e["path"])
            for call in doc["calls"]:
                ensure(call["role"] == stage and call["pack_files"] == roles[stage]["files"] and call["pack_sha256"] == roles[stage]["digest"], "triage call pack digest: " + name)
        evidence = {e["id"]: e for e in triage["evidence"]}
        tools = {o["id"]: o["tool"] for o in triage["observations"]}
        candidates = {c["id"]: c for c in triage["candidates"]}
        seen, claimed = set(), set()
        # A failed record may hold no group (its request was never built).
        for g in triage.get("triage_groups", []):
            ids = set(g["observation_ids"])
            ensure(ids <= set(tools), "triage group names a diagnostic the record does not carry: " + g["id"])
            ensure(not ids & seen, "triage groups share a diagnostic: " + g["id"])
            seen |= ids
            ensure(g.get("cross_tool", False) == (len({tools[i] for i in ids}) > 1), "triage group cross_tool differs from its tools: " + g["id"])
            cited = g["context_evidence_ids"] + g.get("evidence_ids", [])
            ensure(all(i in evidence and evidence[i]["kind"] in ("code", "test") for i in cited), "triage group cites an excerpt the request did not send: " + g["id"])
            if g.get("classification") == "problem":
                c = candidates.get(g["candidate_id"])
                ensure(c is not None and c["origin"] == "triage" and g["candidate_id"] not in claimed
                       and set(c["observation_ids"]) == ids, "triage problem group and its candidate differ: " + g["id"])
                claimed.add(g["candidate_id"])
        ensure(claimed == set(candidates), "triage candidate without a problem group")
        up = {u["source"]: u for u in verify["upstream"]}.get("review.triage.t001", {})
        ensure(up.get("sha256") == hashlib.sha256(compact_json(raw["triage.t001"])).hexdigest(), "triage verify upstream digest")
        ensure(verify["candidates"] == triage["candidates"], "triage verify candidates differ from the triage candidates")
        ensure(carries_upstream_evidence(verify, triage), "triage verify evidence changes a triage excerpt of the same ID")

    check(docs)

    def case(name: str, edit) -> tuple[str, dict]:
        d = copy.deepcopy(docs)
        edit(d)
        return name, d

    # The Go record check's rule: a failed triage record without groups,
    # candidates or observations is storable (docs/REVIEW.md#요청과-출력).
    failed = copy.deepcopy(docs["triage.t001"])
    failed.update(outcome="failed", observations=[], calls=[], failure_reason="review_input_too_large")
    failed.pop("candidates", None)
    failed.pop("triage_groups")
    record_v.validate(failed)

    def group(d, classification):
        return next(g for g in d["triage.t001"]["triage_groups"] if g.get("classification") == classification)

    negative = [
        case("triage record on schema 0.7", lambda d: d["triage.t001"].update(schema_version="0.7")),
        case("triage record without its slot", lambda d: d["triage.t001"].pop("slice")),
        case("triage slot key of a slice", lambda d: d["triage.t001"]["slice"].update(key="s001")),
        case("accepted triage without groups", lambda d: d["triage.t001"].pop("triage_groups")),
        case("triage group classified critical", lambda d: group(d, "unclear").update(classification="critical")),
        case("harmless group without cited code", lambda d: group(d, "harmless").pop("evidence_ids")),
        case("harmless group with a candidate", lambda d: group(d, "harmless").update(candidate_id="triage_1")),
        case("problem group without its candidate", lambda d: group(d, "problem").pop("candidate_id")),
        case("problem group with a reason", lambda d: group(d, "problem").update(reason="무해하다")),
        case("omitted group with a classification", lambda d: group(d, "unclear").update(omitted="triage_item_rejected")),
        case("triage groups share a diagnostic", lambda d: d["triage.t001"]["triage_groups"][1]["observation_ids"].append(d["triage.t001"]["triage_groups"][0]["observation_ids"][0])),
        case("triage group of an unknown diagnostic", lambda d: group(d, "unclear")["observation_ids"].append("obs_ffffffffffffffffffff")),
        case("triage group cites an unsent excerpt", lambda d: group(d, "harmless").update(evidence_ids=["ev_" + "0" * 24])),
        case("single-tool group marked cross_tool", lambda d: group(d, "unclear").update(cross_tool=True)),
        case("problem candidate drops a diagnostic", lambda d: d["triage.t001"]["candidates"][0]["observation_ids"].pop()),
        case("triage candidate of an investigate origin", lambda d: d["triage.t001"]["candidates"][0].update(origin="investigate")),
        case("triage upstream names a slice", lambda d: d["triage.t001"]["upstream"].append({"source": "review.investigate.s001", "sha256": "0" * 64})),
        case("triage call of another role", lambda d: d["triage.t001"]["calls"][0].update(role="interpret")),
        case("triage verify unbound to its triage record", lambda d: next(u for u in d["verify.t001"]["upstream"] if u["source"] == "review.triage.t001").update(sha256="0" * 64)),
        case("triage verify of other candidates", lambda d: d["verify.t001"]["candidates"].pop()),
        case("triage evidence of another blob", lambda d: d["triage.t001"]["evidence"][0].update(sha256="0" * 64)),
    ]
    for name, d in negative:
        expect_invalid(name, check, d)
    return len(negative)


LEADS_EXAMPLE_FILES = ("investigate.s001", "leads.s001", "verify.s001")


def leads_examples() -> dict:
    return {name: (ROOT / "examples/review/leads" / (name + ".json")).read_text(encoding="utf-8") for name in LEADS_EXAMPLE_FILES}


def excerpt_id(snapshot: str, e: dict) -> str:
    binding = "\0".join([snapshot, e["path"], e["sha256"], f'{e["start_line"]}:{e["end_line"]}'])
    return "ev_" + hashlib.sha256(binding.encode()).hexdigest()[:24]


def check_leads_examples(raw: dict, validators: dict) -> int:
    """Validate and bind the lead examples (docs/REVIEW.md#단서-후속-조사);
    returns the negative cases run. Beyond the schema: every excerpt and
    resolved target ID is bound to its path, blob and lines; a lead cites a
    code excerpt of its investigation and names one of its candidates; a
    resolved target is not an excerpt of the investigation; the follow-up
    sends only resolved leads with their anchors, its new excerpts are
    exactly their targets and its partial ones their partial targets, its
    line count is their lines the investigation did not send, every original
    candidate has one disposition in order and a kept one is unchanged, a
    refined one keeps the original text and every citation of it first and
    in order and adds one or two, each a line of a whole new excerpt of a
    lead of its candidate (its disposition names the lead of the first) and
    one of them a line the investigation did not send (record.RefinementGrounded, record.LeadFollowupMatches), and
    only a refined one cites more than six; the verify names the
    follow-up by its digest and checks its candidates. The
    chain tree of the Go test is synthetic, so the blobs are not read here;
    the Go decoder binds them to the snapshot manifest."""

    record_v = validators["review-record.schema.json"]
    docs = {name: json.loads(text) for name, text in raw.items()}
    pack, roles = pack_selection(("go",))

    def check(docs: dict) -> None:
        inv, fu, ver = docs["investigate.s001"], docs["leads.s001"], docs["verify.s001"]
        for name, doc in docs.items():
            record_v.validate(doc)
            stage = name.split(".")[0]
            ensure(doc["stage"] == stage and doc["slice"]["key"] == "s001" and doc["slice"] == inv["slice"], "lead record identity: " + name)
            ensure(all(doc[k] == inv[k] for k in ("snapshot_manifest_digest", "run_id", "attempt_id", "pack")), "lead record of another attempt: " + name)
            ensure(doc["pack"] == {"id": pack["id"], "version": pack["version"]}, "lead record pack: " + name)
            for e in doc["evidence"]:
                ensure(e["id"] == excerpt_id(doc["snapshot_manifest_digest"], e), "lead record evidence ID: " + name)
            for call in doc["calls"]:
                ensure(call["role"] == stage and call["pack_files"] == roles[stage]["files"] and call["pack_sha256"] == roles[stage]["digest"], "lead record call pack digest: " + name)
        ensure(inv["schema_version"] == "0.9" and fu["schema_version"] == "0.9", "lead records on schema 0.9")
        evidence = {e["id"]: e for e in inv["evidence"]}
        candidates = [c["id"] for c in inv["candidates"]]
        leads = {x["id"]: x for x in inv["leads"]}
        for x in inv["leads"]:
            ensure(x["evidence_id"] in evidence and evidence[x["evidence_id"]]["kind"] in ("code", "test"), "lead cites no code excerpt of its investigation: " + x["id"])
            ensure(x.get("candidate_id") in candidates, "lead of no candidate of its investigation: " + x["id"])
            for target in x.get("targets", []):
                ensure(target["id"] == excerpt_id(inv["snapshot_manifest_digest"], target) and target["end_line"] - target["start_line"] < 60, "lead target binding: " + x["id"])
                ensure(target["id"] not in evidence, "lead target the investigation already sent: " + x["id"])
        f = fu["lead_followup"]
        sent = set(f["sent_evidence_ids"])
        targets = {}
        for lead in f["leads"]:
            x = leads.get(lead)
            ensure(x is not None and x["resolution"] == "resolved" and x["evidence_id"] in sent, "follow-up sends a lead its investigation did not resolve: " + lead)
            targets.update({t["id"]: t for t in x["targets"]})
        catalog = {e["id"]: e for e in fu["evidence"]}
        ensure(sent <= set(catalog) and set(f["new_evidence_ids"]) <= sent, "follow-up excerpts outside its record")
        ensure(set(f["new_evidence_ids"]) == set(targets) and all({k: v for k, v in catalog[i].items()} == targets[i] for i in targets), "follow-up new excerpts differ from the resolved targets")
        # New lines: the lines of the new excerpts the investigation did not
        # send, each counted once per file (record.LeadNewLineSet).
        lines = set()
        for i in f["new_evidence_ids"]:
            e = catalog[i]
            lines |= {(e["path"], e["sha256"], n) for n in range(e["start_line"], e["end_line"] + 1)}
        sent_before = {(e["path"], e["sha256"], n) for e in inv["evidence"] for n in range(e["start_line"], e["end_line"] + 1)}
        ensure(f["new_lines"] == len(lines - sent_before), "follow-up new line count")
        ensure(set(f.get("partial_evidence_ids", [])) == {t["id"] for t in targets.values() if t.get("partial")}, "follow-up partial excerpts differ from the partial targets")
        originals = [d for d in f["dispositions"] if d.get("candidate_id")]
        ensure([d["candidate_id"] for d in originals] == candidates, "follow-up dispositions differ from the investigation's candidates")
        final = {c["id"]: c for c in fu["candidates"]}
        ensure(sorted(d["final_id"] for d in f["dispositions"] if d.get("final_id")) == sorted(final), "follow-up candidates without a disposition")

        def inside(i, outer):
            e, x = catalog.get(i), catalog[outer]
            return e is not None and (e["path"], e["sha256"]) == (x["path"], x["sha256"]) and x["start_line"] <= e["start_line"] and e["end_line"] <= x["end_line"]

        for d in f["dispositions"]:
            if d["disposition"] != "refined" and d.get("final_id"):
                ensure(len(final[d["final_id"]]["evidence_ids"]) <= 6, "follow-up candidate citing more than six without a refinement: " + d["final_id"])
        for d in originals:
            original = next(c for c in inv["candidates"] if c["id"] == d["candidate_id"])
            if d["disposition"] == "kept":
                ensure(dict(final[d["final_id"]], id=original["id"]) == original, "kept candidate changed: " + d["candidate_id"])
            if d["disposition"] == "refined":
                text = {k: v for k, v in original.items() if k not in ("id", "origin", "observation_ids")}
                cited = final[d["final_id"]]["evidence_ids"]
                ensure(d.get("original") == text, "refinement without the investigation's text: " + d["candidate_id"])
                ensure(set(original["evidence_ids"]) <= set(cited), "refinement drops a citation of its candidate: " + d["candidate_id"])
                n = len(original["evidence_ids"])
                ensure(cited[:n] == original["evidence_ids"], "refinement does not keep its candidate's citations first and in order: " + d["candidate_id"])
                new = cited[n:]
                ensure(1 <= len(new) <= 2, "refinement adds no citation or more than two: " + d["candidate_id"])
                # The new citations lie in the whole resolved excerpts of the
                # candidate's leads, and the disposition names the lead of the
                # first.
                own = [[t["id"] for t in leads[x]["targets"] if not t.get("partial")] for x in f["leads"] if leads[x].get("candidate_id") == d["candidate_id"]]
                ensure(all(any(inside(i, w) for ws in own for w in ws) for i in new), "refinement adds a line outside the whole resolved excerpts of its candidate's leads: " + d["candidate_id"])
                first = next((x for x, ws in zip([x for x in f["leads"] if leads[x].get("candidate_id") == d["candidate_id"]], own) if any(inside(new[0], w) for w in ws)), None)
                ensure(d["lead"] == first, "refinement names another lead than the one of its first new citation: " + d["candidate_id"])
                ensure(any({(catalog[i]["path"], catalog[i]["sha256"], k) for k in range(catalog[i]["start_line"], catalog[i]["end_line"] + 1)} - sent_before for i in new),
                       "refinement adds no line the investigation did not send: " + d["candidate_id"])
        ensure(carries_upstream_evidence(fu, inv), "follow-up evidence changes an excerpt of the investigation")
        up = {u["source"]: u for u in ver["upstream"]}
        ensure(up.get("review.leads.s001", {}).get("sha256") == hashlib.sha256(compact_json(raw["leads.s001"])).hexdigest(), "verify is not bound to the follow-up")
        ensure(up.get("review.investigate.s001", {}).get("sha256") == hashlib.sha256(compact_json(raw["investigate.s001"])).hexdigest(), "verify is not bound to the investigation")
        ensure(ver["candidates"] == fu["candidates"], "verify checks other candidates than the follow-up's")
        ensure(carries_upstream_evidence(ver, fu, inv), "verify evidence changes an excerpt of the follow-up")

    check(docs)

    def case(name: str, edit) -> tuple[str, dict]:
        d = copy.deepcopy(docs)
        edit(d)
        return name, d

    def lead(d):
        return d["investigate.s001"]["leads"][0]

    def disposition(d):
        return d["leads.s001"]["lead_followup"]["dispositions"][0]

    def refine_with(d, *lines):
        """The refined candidate also cites these lines, each a new cited
        excerpt of the record: (an evidence ID it lies in, line)."""
        fu = d["leads.s001"]
        for outer, line in lines:
            e = dict(next(x for x in fu["evidence"] if x["id"] == outer), start_line=line, end_line=line, origin="cited")
            e["id"] = excerpt_id(fu["snapshot_manifest_digest"], e)
            fu["evidence"].append(e)
            fu["candidates"][0]["evidence_ids"].append(e["id"])

    whole_new = docs["leads.s001"]["lead_followup"]["new_evidence_ids"][0]
    whole_start = next(e for e in docs["leads.s001"]["evidence"] if e["id"] == whole_new)["start_line"]
    anchor = docs["investigate.s001"]["leads"][0]["evidence_id"]
    anchor_line = next(e for e in docs["investigate.s001"]["evidence"] if e["id"] == anchor)["start_line"]

    failed = copy.deepcopy(docs["leads.s001"])
    failed.update(outcome="failed", failure_reason="review_input_too_large", calls=[])
    failed.pop("lead_followup")
    record_v.validate(failed)
    negative = [
        case("leads on schema 0.7", lambda d: d["investigate.s001"].update(schema_version="0.7")),
        case("lead of an unknown need", lambda d: lead(d).update(need="usages")),
        case("resolved lead with a reason", lambda d: lead(d).update(reason="lead_ambiguous")),
        case("unresolved lead with targets", lambda d: lead(d).update(resolution="unresolved", reason="lead_ambiguous")),
        case("lead of an unknown reason", lambda d: (lead(d).update(resolution="unresolved", reason="lead_guessed"), lead(d).pop("targets"))),
        case("lead in the request without the excerpt", lambda d: (lead(d).update(resolution="unresolved", reason="lead_already_in_request"), lead(d).pop("targets"))),
        case("lead citing an unsent excerpt", lambda d: lead(d).update(evidence_id="ev_" + "0" * 24)),
        case("lead target of another blob", lambda d: lead(d)["targets"][0].update(sha256="0" * 64)),
        case("lead target the investigation sent", lambda d: lead(d)["targets"][0].update(**{k: d["investigate.s001"]["evidence"][0][k] for k in ("id", "path", "sha256", "start_line", "end_line")})),
        case("accepted follow-up without its content", lambda d: d["leads.s001"].pop("lead_followup")),
        case("follow-up on schema 0.7", lambda d: d["leads.s001"].update(schema_version="0.7")),
        case("follow-up call of another role", lambda d: d["leads.s001"]["calls"][0].update(role="investigate")),
        case("follow-up new excerpt not a target", lambda d: d["leads.s001"]["lead_followup"]["new_evidence_ids"].append(d["leads.s001"]["lead_followup"]["sent_evidence_ids"][0])),
        case("follow-up new line count", lambda d: d["leads.s001"]["lead_followup"].update(new_lines=d["leads.s001"]["lead_followup"]["new_lines"] + 1)),
        case("follow-up of an unresolved lead", lambda d: d["leads.s001"]["lead_followup"].update(leads=["lead_2"])),
        case("kept candidate with a lead", lambda d: disposition(d).update(disposition="kept")),
        case("withdrawn candidate", lambda d: disposition(d).update(disposition="withdrawn")),
        case("refinement without the original text", lambda d: disposition(d).pop("original")),
        case("refinement with another original text", lambda d: disposition(d)["original"].update(title="다른 후보의 제목")),
        case("refinement dropping a citation of its candidate", lambda d: d["leads.s001"]["candidates"][0].update(
            evidence_ids=[i for i in d["leads.s001"]["candidates"][0]["evidence_ids"] if i not in d["investigate.s001"]["candidates"][0]["evidence_ids"]])),
        case("refinement citing no new line", lambda d: d["leads.s001"]["candidates"][0].update(evidence_ids=list(d["investigate.s001"]["candidates"][0]["evidence_ids"]))),
        case("refinement adding three citations", lambda d: refine_with(d, (whole_new, whole_start + 2), (whole_new, whole_start + 3))),
        case("refinement adding a line outside its lead's code", lambda d: refine_with(d, (anchor, anchor_line - 1))),
        case("refinement citing the resolved line first", lambda d: d["leads.s001"]["candidates"][0]["evidence_ids"].reverse()),
        case("kept candidate with an original text", lambda d: (disposition(d).update(disposition="kept"), disposition(d).pop("lead"))),
        case("contested candidate without its reason", lambda d: disposition(d).update(disposition="contested", evidence_ids=list(d["leads.s001"]["lead_followup"]["new_evidence_ids"]))),
        case("lead without a candidate", lambda d: lead(d).pop("candidate_id")),
        case("lead of another investigation's candidate", lambda d: lead(d).update(candidate_id="investigate_9")),
        case("offered investigation without its lead limit", lambda d: d["investigate.s001"].pop("lead_limit")),
        case("follow-up candidate without a disposition", lambda d: d["leads.s001"]["lead_followup"].update(dispositions=[])),
        case("verify unbound to the follow-up", lambda d: next(u for u in d["verify.s001"]["upstream"] if u["source"] == "review.leads.s001").update(sha256="0" * 64)),
        case("verify of the investigation's candidates", lambda d: d["verify.s001"].update(candidates=d["investigate.s001"]["candidates"])),
    ]
    for name, d in negative:
        expect_invalid(name, check, d)
    return len(negative)


# The class of a path that is certainly not shipped code (record.PathClass), read
# by the checks of the candidate_not_shipped marker; the table the Go test also
# reads (internal/worker/review/record/testdata/path_class.json) keeps the two equal.
NOT_SHIPPED = "candidate_not_shipped"
SOURCE_TREE = {"src", "lib", "main", "internal", "pkg", "app", "cmd", "include", "source", "sources"}
SOURCE_SUFFIX = {".go": "go", ".py": "python", ".pyi": "python", ".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript",
                 ".ts": "javascript", ".tsx": "javascript", ".mts": "javascript", ".cts": "javascript", ".java": "java", ".rs": "rust",
                 ".c": "cpp", ".cc": "cpp", ".cpp": "cpp", ".cxx": "cpp", ".c++": "cpp", ".h": "cpp", ".hh": "cpp", ".hpp": "cpp", ".hxx": "cpp", ".h++": "cpp"}


def test_file_name(path: str) -> bool:
    lower = path.lower()
    eco = SOURCE_SUFFIX.get(PurePosixPath(lower).suffix)
    base = lower.rsplit("/", 1)[-1]
    stem = base[: -len(PurePosixPath(base).suffix)] if PurePosixPath(base).suffix else base
    if eco == "go":
        return base.endswith("_test.go")
    if eco == "python":
        return base.startswith("test_") or stem.endswith("_test") or base == "conftest.py"
    if eco == "javascript":
        return base in ("test.js", "test.ts") or base.endswith(".test-d.ts") or stem.endswith(".test") or stem.endswith(".spec")
    if eco == "java":
        name = path.rsplit("/", 1)[-1]
        return name.endswith("Test.java") or name.endswith("Tests.java")
    if eco == "rust":
        return base == "tests.rs"
    if eco is None:
        return False
    return stem.startswith("test_") or stem.endswith(("_test", "_tests", "_unittest", "-test"))


def path_class(path: str) -> str:
    dirs = path.lower().split("/")[:-1]
    for d in dirs:
        if d in ("vendor", "third_party", "node_modules"):
            return "vendored"
        if d in ("testdata", "test-data", "__tests__", "__snapshots__"):
            return "test"
    if test_file_name(path):
        return "test"
    for i, d in enumerate(dirs):
        in_tree = any(x in SOURCE_TREE for x in dirs[:i])
        if d == "src" and i + 1 < len(dirs) and dirs[i + 1] == "test" and PurePosixPath(path.lower()).suffix == ".java":
            return "test"
        if in_tree:
            continue
        if (i == 0 and d == "test") or d == "tests":
            return "test"
        if d in ("examples", "example"):
            return "example"
        if d in ("benchmarks", "benches"):
            return "benchmark"
    return ""


def check_path_class_table() -> int:
    table = json.loads((ROOT / "internal/worker/review/record/testdata/path_class.json").read_text(encoding="utf-8"))
    for row in table:
        ensure(path_class(row["path"]) == row["class"], "path class of " + row["path"])
    return len(table)


def check_not_shipped_marker(doc: dict) -> None:
    """A verify record marks a candidate candidate_not_shipped exactly when it is
    an investigation candidate whose code and test evidence all lies on paths that
    are certainly not shipped code (packs 2.10 and later)."""
    catalog = {e["id"]: e for e in doc["evidence"]}
    marked = {v["candidate_id"] for v in doc["verifications"] if v["verdict"] == "unreviewed" and v["limitations"] == [NOT_SHIPPED]}
    for c in doc["candidates"]:
        classes = [path_class(catalog[i]["path"]) for i in c["evidence_ids"] if catalog[i]["kind"] in ("code", "test")]
        decided = c["origin"] == "investigate" and bool(classes) and all(classes)
        ensure(decided == (c["id"] in marked), "candidate_not_shipped marker does not match the evidence of " + c["id"])


def check_not_shipped_examples(docs: dict) -> int:
    """The verify example carries no marker for shipped code; forged markers and a
    decision without its marker are invalid. Returns the negative cases run."""
    verify = docs["verify"]
    check_not_shipped_marker(verify)

    def forged(d):
        v = d["verifications"][0]
        d["verifications"][0] = {**v, "verdict": "unreviewed", "limitations": [NOT_SHIPPED], "category": "", "severity": "", "severity_reason": "", "impact": ""}

    def unmarked(d):
        first = d["candidates"][0]
        for i in first["evidence_ids"]:
            next(e for e in d["evidence"] if e["id"] == i)["path"] = "tests/forged_test.go"

    negatives = [("marker on a candidate of shipped code", forged), ("test-only candidate without its marker", unmarked)]
    for name, edit in negatives:
        doc = copy.deepcopy(verify)
        edit(doc)
        expect_invalid(name, check_not_shipped_marker, doc)
    return len(negatives)


def tool_digest(calls: list) -> str:
    """record.ToolDigest: d0 = SHA-256 of nothing, d(i) = SHA-256 of d(i-1)
    and the compact JSON of call i (the record keeps the fields in the Go
    struct order)."""
    if not calls:
        return ""
    d = hashlib.sha256(b"").digest()
    for c in calls:
        d = hashlib.sha256(d + json.dumps(c, separators=(",", ":"), ensure_ascii=False).encode()).digest()
    return d.hex()


def check_explore_example(validators: dict) -> int:
    """Validate the exploring investigation example
    (docs/REVIEW.md#모델-직접-읽기); returns the negative cases run. Beyond
    the schema: the call's digest chains its tool calls, every served read
    names an excerpt of exactly its range whose ID binds path, blob and
    lines, and the record's stage is one that explores."""
    record_v = validators["review-record.schema.json"]
    doc = json.loads((ROOT / "examples/review/explore/investigate.json").read_text(encoding="utf-8"))

    def check(doc: dict) -> None:
        record_v.validate(doc)
        ensure(doc["stage"] in ("investigate", "verify"), "exploration on a stage that does not explore")
        catalog = {e["id"]: e for e in doc["evidence"]}
        for e in doc["evidence"]:
            ensure(e["id"] == excerpt_id(doc["snapshot_manifest_digest"], e), "explored evidence ID")
        served = 0
        for call in doc["calls"]:
            calls = call.get("tool_calls", [])
            ensure(call.get("tool_calls_sha256", "") == tool_digest(calls), "tool call digest")
            for t in calls:
                if t["tool"] == "read_source" and "evidence_id" in t:
                    e = catalog.get(t["evidence_id"])
                    ensure(e is not None and e["path"] == t["path"] and e["start_line"] == t["start_line"] and e["end_line"] == t["end_line"],
                           "served read without its excerpt")
                    served += 1
        ensure(served > 0 and any(e.get("origin") == "explored" for e in doc["evidence"]), "exploring example serves no read")

    check(doc)
    negatives = 0

    def bad(name: str, edit) -> None:
        nonlocal negatives
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    call = next(i for i, c in enumerate(doc["calls"]) if c.get("tool_calls"))
    tools = doc["calls"][call]["tool_calls"]
    read = next(i for i, t in enumerate(tools) if "evidence_id" in t)
    refused = next(i for i, t in enumerate(tools) if "refusal" in t)
    bad("reordered tool calls", lambda d: d["calls"][call]["tool_calls"].reverse())
    bad("a read wider than its excerpt", lambda d: d["calls"][call]["tool_calls"][read].update(end_line=tools[read]["end_line"] + 1))
    bad("a refused call that served bytes", lambda d: d["calls"][call]["tool_calls"][refused].update(bytes=10))
    bad("an unknown refusal", lambda d: d["calls"][call]["tool_calls"][refused].update(refusal="not_allowed"))
    bad("tool calls without turns", lambda d: d["calls"][call].pop("turns"))

    def field(name: str, i: int, **values) -> None:
        # The digest is recomputed so only the schema can reject the call.
        def edit(d: dict) -> None:
            d["calls"][call]["tool_calls"][i].update(values)
            d["calls"][call]["tool_calls_sha256"] = tool_digest(d["calls"][call]["tool_calls"])
        bad(name, edit)

    field("an argument length on a served call", read, argument_bytes=12)
    field("hit lines on a read", read, hit_lines=[[3]])
    field("a scan bound on a refused call", refused, scan_limited=True)
    bad("exploration on the documents stage", lambda d: d.update(stage="documents"))
    return negatives


def check_session_log_example(validators: dict) -> int:
    """Validate the session tool log example (docs/REVIEW.md#세션-프로필),
    which the tool server's test writes; returns the negative cases run.
    Beyond the schema: an uncut log's digest chains its entries, holds every
    counted call, and its counts add up."""
    log_v = validators["review-session.schema.json"]
    doc = json.loads((ROOT / "examples/review-session.json").read_text(encoding="utf-8"))

    def check(doc: dict) -> None:
        log_v.validate(doc)
        counts, calls = doc["counts"], doc["calls"]
        ensure(counts["logged"] == len(calls) <= counts["calls"], "session log entries and their count")
        ensure(counts["served"] + counts["refused"] == counts["calls"], "served and refused calls")
        ensure(counts["reads"] + counts["searches"] + counts["lists"] + counts["submissions"] + counts["unknown"] == counts["calls"], "calls by tool")
        ensure(len({c["finding"] for c in calls if "finding" in c}) <= counts["findings"] or doc["log_cut"], "findings")
        if not doc["log_cut"]:
            ensure(counts["logged"] == counts["calls"], "an uncut session log holds every call")
            ensure(doc["tool_calls_sha256"] == tool_digest(calls), "session log digest")

    check(doc)
    negatives = 0

    def bad(name: str, edit) -> None:
        nonlocal negatives
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    submit = next(i for i, c in enumerate(doc["calls"]) if c["tool"] == "submit_finding" and "finding" in c)
    refused = next(i for i, c in enumerate(doc["calls"]) if "refusal" in c)
    bad("reordered session calls", lambda d: d["calls"].reverse())
    bad("a dropped entry of an uncut log", lambda d: d["calls"].pop())
    bad("a refused call with a finding", lambda d: d["calls"][refused].update(finding="F9"))
    bad("a submission that served bytes", lambda d: d["calls"][submit].update(bytes=5))
    bad("an unknown session refusal", lambda d: d["calls"][refused].update(refusal="not_allowed"))
    bad("a pattern beside a query", lambda d: d["calls"][refused].update(tool="search_source", pattern="a+", query="a"))
    bad("counts that do not add up", lambda d: d["counts"].update(served=d["counts"]["served"] + 1))
    return negatives


def check_session_record_example(validators: dict) -> int:
    """Validate the direct review session record example (docs/REVIEW.md#직접-검토-세션),
    which the worker's test writes; returns the negative cases run. Beyond the
    schema: the tool counts add up, every candidate of a submission names
    findings of the record, the messages keep the order a task sends them (a
    restart after the first message, the retry or a restart, at most two in a
    row), the restart count matches the restart calls and session_step_cut
    names a call the step limit cut."""
    review_v = validators["review-record.schema.json"]
    doc = json.loads((ROOT / "examples/review/session.json").read_text(encoding="utf-8"))
    steps = ["first", "followup", "retry", "retry_followup"]

    def in_order(calls: list) -> bool:
        last, run = -1, 0
        for i, c in enumerate(calls):
            if c["session_step"] == "restart":
                run += 1
                if i == 0 or run > 2 or calls[i - 1]["session_step"] not in ("first", "retry", "restart"):
                    return False
                continue
            i_step = steps.index(c["session_step"])
            if i_step <= last:
                return False
            last, run = i_step, 0
        return True

    def check(doc: dict) -> None:
        review_v.validate(doc)
        s, t = doc["session"], doc["session"]["tools"]
        ensure(t["reads"] + t["searches"] + t["lists"] + t["submissions"] + t["unknown"] == t["calls"], "session tools by kind")
        ensure(t["served"] + t["refused"] == t["calls"], "session tools served and refused")
        found = {f["id"] for f in s["findings"]}
        for c in s["candidates"]:
            ensure(c["origin"] != "session" or set(c.get("findings", [])) <= found and c.get("findings"), "candidate findings")
            ensure(c["origin"] != "session_final_text" or not s["findings"], "final-text candidates of a session that submitted")
        ensure(in_order(doc["calls"]), "session steps in order")
        ensure(s.get("restarts", 0) == sum(c["session_step"] == "restart" for c in doc["calls"]), "session restarts")
        ensure(any(c["outcome"] == "model_step_timeout" for c in doc["calls"]) == ("session_step_cut" in doc["limitations"]), "session step cut")
        ensure([c["attempt"] for c in doc["calls"]] == list(range(1, len(doc["calls"]) + 1)), "session call numbers")

    check(doc)
    negatives = 0

    def bad(name: str, edit) -> None:
        nonlocal negatives
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    bad("a failed session with candidates", lambda d: (d.update(outcome="failed", failure_reason="model_unavailable"), d["session"].update(outcome="failed")))
    bad("an accepted record of a failed session", lambda d: d["session"].update(outcome="failed"))
    bad("evidence on a session record", lambda d: d["evidence"].append({}))
    bad("a call without its step", lambda d: d["calls"][0].pop("session_step"))
    bad("a session call with tool calls", lambda d: d["calls"][0].update(tool_calls=[{}]))
    bad("steps out of order", lambda d: d["calls"].reverse())
    bad("a reviewed candidate", lambda d: d["session"]["candidates"][0].update(review_state="supported"))
    bad("a candidate naming no finding", lambda d: d["session"]["candidates"][0].update(findings=["F9"]))
    bad("counts that do not add up", lambda d: d["session"]["tools"].update(calls=d["session"]["tools"]["calls"] + 1))
    bad("an excerpt path", lambda d: d["session"]["review_path"].update(path="excerpt"))

    # A session whose first message the step limit cut twice (A190): two
    # restarts, then the follow-up, a call the hold kept from being sent.
    restarted = copy.deepcopy(doc)
    first = restarted["calls"][0]
    cut = dict(first, outcome="model_step_timeout")
    held = dict(first, outcome="model_step_timeout", request_sha256="", request_bytes=0, opencode_version="", usage=None, step_limit_earlier=True)
    restarted["calls"] = [cut, dict(cut, session_step="restart"), dict(first, session_step="restart"), dict(held, session_step="followup")]
    for i, c in enumerate(restarted["calls"]):
        c["attempt"] = i + 1
    restarted["session"]["restarts"] = 2
    restarted["limitations"].append("session_step_cut")
    check(restarted)

    def bad_restart(name: str, edit) -> None:
        nonlocal negatives
        broken = copy.deepcopy(restarted)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    bad_restart("a restart count the calls do not give", lambda d: d["session"].update(restarts=1))
    bad_restart("a step cut the limitations do not name", lambda d: d["limitations"].remove("session_step_cut"))
    bad_restart("a restart after the follow-up", lambda d: d["calls"].append(dict(d["calls"][1], attempt=5)))
    bad_restart("three restarts in a row", lambda d: (d["calls"].insert(3, dict(d["calls"][1])), [c.update(attempt=i + 1) for i, c in enumerate(d["calls"])]))
    bad_restart("a held call with a request", lambda d: d["calls"][3].update(request_sha256=d["calls"][0]["request_sha256"]))
    bad_restart("a held call of another outcome", lambda d: d["calls"][3].update(outcome="model_timeout"))
    return negatives


def check_recheck_record_example(validators: dict) -> int:
    """Validate the recheck record examples (docs/REVIEW.md#후보-다시-확인 and
    #정적-분석-결과-다시-확인), which the worker's tests write; returns the
    negative cases run. Beyond the schema: the combined outcome follows from
    the runs, a refuting run has a valid citation, every evidence entry is a
    refuting run's cited lines, the target is an accepted upstream with the
    same digest, a static slot names an analyzer result and its upstream is
    analyzer tasks only, an answered run used the read, search or list
    tools, a run cut by the tool budget says so in the record's limitations,
    and the calls keep each run's step order."""
    review_v = validators["review-record.schema.json"]
    doc = json.loads((ROOT / "examples/review/recheck.json").read_text(encoding="utf-8"))
    static_doc = json.loads((ROOT / "examples/review/recheck-static.json").read_text(encoding="utf-8"))
    steps = ["questions", "questions_fix", "answers", "compare", "limit", "parse"]

    def combine(runs: list, planned: int) -> str:
        if any(r["outcome"] == "refuted" for r in runs):
            return "refuted"
        stands = sum(r["outcome"] == "stands" for r in runs)
        answered = sum(r["outcome"] in ("stands", "undetermined") for r in runs)
        if stands == planned:
            return "supported"
        if answered == planned:
            return "inconclusive"
        return "not_rechecked"

    def check(doc: dict) -> None:
        review_v.validate(doc)
        k = doc["recheck"]
        if k["outcome"] not in ("not_run", "cancelled", "recovery_required"):
            ensure(combine(k["runs"], k["runs_planned"]) == k["outcome"], "combined outcome")
        cited = {e["id"] for e in doc["evidence"]}
        used = set()
        static = k["slot"].startswith("o")
        ensure(static == (k["target"]["kind"] == "observation"), "slot and target kind")
        ensure(all(u["source"].startswith("review.session.") != static for u in doc["upstream"]), "upstream of the slot's kind")
        budget_cut = False
        for r in k["runs"]:
            ensure(r["tools"]["submissions"] == 0, "a submission in a recheck session")
            tools = r["tools"]
            ensure(r["outcome"] == "failed" or r["code_lines_served"] > 0, "an answer without code served")
            ensure(r["code_lines_served"] == 0 or tools["served"] > 0, "lines served without a served call")
            ensure(not r.get("answers_budget_cut") or r.get("answers_cut"), "a budget cut without cut answers")
            budget_cut = budget_cut or bool(r.get("answers_budget_cut"))
            ensure(not r.get("answers_step_cut") or (r.get("answers_cut") and not r.get("answers_budget_cut")), "a step cut without cut answers")
            ensure(r["outcome"] != "refuted" or any(c["valid"] for c in r["citations"]), "refutation without a valid citation")
            for c in r["citations"]:
                ensure(c["valid"] == ("invalid_reason" not in c), "citation validity")
                ensure(not c["valid"] or c["overlaps_read"] or c["search_hit"], "a valid citation its session never served")
                if "evidence_id" in c:
                    ensure(c["valid"] and r["outcome"] == "refuted" and c["evidence_id"] in cited, "cited evidence")
                    used.add(c["evidence_id"])
        ensure(used == cited, "evidence of the refuting runs only")
        ensure(budget_cut == ("recheck_answers_budget_cut" in doc["limitations"]), "budget cut limitation")
        ensure(any(c["outcome"] == "model_step_timeout" for c in doc["calls"]) == ("recheck_step_cut" in doc["limitations"]), "step cut limitation")
        t = k["target"]
        ensure(any(u["source"] == t["task"] and u["state"] == "accepted" and u.get("sha256") == t["record_sha256"] for u in doc["upstream"]), "target upstream")
        last, tries, capped = {}, {}, {}
        retried = {r["run"]: bool(r.get("retried")) for r in k["runs"]}
        for c in doc["calls"]:
            i = steps.index(c["session_step"])
            run = c["run"]
            ensure(run >= max(last or {0: 0}), "runs in order")
            ensure(i > last.get(run, -1) or i == 0, "steps in order")
            if run not in tries:
                tries[run], capped[run] = 1, False
            elif i <= last[run]:
                # A run is tried once more after a failed try, and a third
                # time only after a try that ended at the output cap (A196).
                ensure(retried.get(run) and (tries[run] == 1 or tries[run] == 2 and capped[run]), "a try the run may not make")
                tries[run], capped[run] = tries[run] + 1, False
            capped[run] = capped[run] or c["outcome"] == "model_step_output_cap"
            last[run] = i
        ensure([c["attempt"] for c in doc["calls"]] == list(range(1, len(doc["calls"]) + 1)), "recheck call numbers")

    check(doc)
    check(static_doc)
    negatives = 0

    def bad(name: str, edit, base: dict = doc) -> None:
        nonlocal negatives
        broken = copy.deepcopy(base)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    bad("an outcome the runs do not give", lambda d: d["recheck"].update(outcome="supported"))
    bad("a refutation without a valid citation", lambda d: [c.update(valid=False, invalid_reason="citation_not_served") for c in d["recheck"]["runs"][1]["citations"]])
    bad("evidence nothing cites", lambda d: [c.pop("evidence_id", None) for c in d["recheck"]["runs"][1]["citations"]])
    bad("a target that is not upstream", lambda d: d["recheck"]["target"].update(record_sha256="0" * 64))
    bad("a call without its run", lambda d: d["calls"][0].pop("run"))
    bad("steps out of order", lambda d: d["calls"].reverse())
    bad("an accepted record not rechecked", lambda d: d["recheck"].update(outcome="not_rechecked"))
    bad("a third run", lambda d: d["recheck"]["runs"].append(copy.deepcopy(d["recheck"]["runs"][0])))
    bad("a session step on a recheck call", lambda d: d["calls"][0].update(session_step="first"))
    bad("a submission in a recheck session", lambda d: d["recheck"]["runs"][0]["tools"].update(submissions=1))
    bad("an answered run without code served", lambda d: d["recheck"]["runs"][1].update(code_lines_served=0), static_doc)
    bad("a budget cut the limitations do not name", lambda d: d["limitations"].remove("recheck_answers_budget_cut"), static_doc)
    bad("a step-cut answers step without its cut or with the budget's", lambda d: [r.update(answers_step_cut=True) for r in d["recheck"]["runs"]], static_doc)
    # A run whose answers step the step limit cut (A190) is valid when the
    # record names the cut call.
    step_cut = copy.deepcopy(doc)
    step_cut["recheck"]["runs"][0].update(answers_cut=True, answers_step_cut=True)
    step_cut["calls"][0].update(outcome="model_step_timeout")
    step_cut["limitations"].append("recheck_step_cut")
    check(step_cut)
    bad("a step-cut call the limitations do not name", lambda d: d["calls"][0].update(outcome="model_step_timeout"))
    # A run whose tries end at the output cap (A196) is tried up to three
    # times; each capped call may name its cap.
    first_try = [copy.deepcopy(c) for c in doc["calls"] if c["run"] == 1]

    def tries(d: dict, outcomes: list) -> None:
        rest = [c for c in d["calls"] if c["run"] != 1]
        calls = []
        for outcome in outcomes:
            calls.append(dict(copy.deepcopy(first_try[0]), outcome=outcome, usage=None, request_sha256="", request_bytes=0))
        calls += [copy.deepcopy(c) for c in first_try] + rest
        for n, c in enumerate(calls, 1):
            c["attempt"] = n
        d["calls"] = calls
        d["recheck"]["runs"][0]["retried"] = True
        d["limitations"].append("recheck_run_retried")

    capped_run = copy.deepcopy(doc)
    tries(capped_run, ["model_step_output_cap", "model_step_output_cap"])
    capped_run["calls"][0]["output_cap"] = 2000
    check(capped_run)
    bad("a third try after a try that did not end at the cap", lambda d: tries(d, ["model_unavailable", "model_unavailable"]))
    bad("a fourth try", lambda d: tries(d, ["model_step_output_cap"] * 3))
    bad("an output cap on a call that did not end at it", lambda d: d["calls"][0].update(output_cap=2000))
    bad("a candidate target on a static slot", lambda d: d["recheck"].update(slot="r001"), static_doc)
    bad("a session record upstream of a static slot",
        lambda d: d["upstream"].append({"source": "review.session.d01", "state": "unavailable", "reason": "review_record_missing"}), static_doc)
    return negatives


def check_explore_report(validators: dict, report: dict) -> int:
    """The report's exploration fields (docs/REPORT.md#모델-직접-읽기):
    an exploring call of investigate or verify carries turns, its tool call
    count and digest, and code_review.exploration counts with known refusal
    codes; returns the negative cases run."""
    report_v = validators["report.schema.json"]
    doc = copy.deepcopy(report)
    call = next(c for c in doc["coverage"]["review_calls"] if c["role"] == "investigate")
    call.update(turns=3, tool_calls=2, tool_calls_sha256="0" * 64)
    counts = {"calls": 1, "tool_calls": 2, "reads_requested": 2, "reads_served": 1, "reads_refused": 1, "searches": 0, "lines_read": 5, "files_read": 1}
    doc["code_review"]["exploration"] = {"run": counts, "roles": [dict(counts, role="investigate")], "refusals": {"secret_withheld": 1}}
    report_v.validate(doc)
    negatives = 0
    for name, edit in {
        "a refusal code the tools do not have": lambda d: d["code_review"]["exploration"]["refusals"].update(nope=1),
        "a digest without the tool call count": lambda d: next(c for c in d["coverage"]["review_calls"] if c.get("tool_calls_sha256")).pop("tool_calls"),
        "exploration fields on the documents call": lambda d: next(c for c in d["coverage"]["review_calls"] if c["role"] == "documents").update(turns=1),
        "a role row without its role": lambda d: d["code_review"]["exploration"]["roles"][0].pop("role"),
    }.items():
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, report_v.validate, broken)
        negatives += 1
    return negatives


REVIEW_OPTIONS = ("investigation_perspectives", "investigation_split", "repository_map", "review_supplements")
PURPOSE_ORDER = ("contract_comparisons", "defect_perspectives")


def option_files() -> dict:
    """The instruction files of each comparison candidate in pack.yaml's options."""
    pack = yaml_file(ROOT / "prompts/review/pack.yaml")
    options = pack.get("options") or {}
    ensure(sorted(options) == list(REVIEW_OPTIONS), "pack.yaml options are the four comparison candidates")
    out = {}
    for name, value in options.items():
        files = sorted(value.values()) if isinstance(value, dict) else [value]
        for file in files:
            ensure(isinstance(file, str) and (ROOT / "prompts/review" / file).is_file(), f"pack.yaml option file {file}")
        out[name] = files
    return out


def check_options_example(validators: dict) -> int:
    """The example with every comparison candidate on (examples/options/,
    docs/REVIEW.md#조사-분리와-보충-후보): the record carries the sorted option
    names, purpose calls after the accepted first exchange in purpose order
    and at most two each, passes whose call counts match the calls, and the
    option files in the calls' pack_files; the report shows the same names in
    coverage and the code review section and counts the passes as the record
    does. Returns the negative cases run."""
    record_v, report_v = validators["review-record.schema.json"], validators["report.schema.json"]
    files = option_files()
    rec = json.loads((ROOT / "examples/options/investigate.json").read_text(encoding="utf-8"))
    rep = json.loads((ROOT / "examples/options/report.json").read_text(encoding="utf-8"))

    def check_record(doc: dict) -> None:
        record_v.validate(doc)
        names = doc.get("review_options") or []
        ensure(names == sorted(set(names)) and set(names) <= set(REVIEW_OPTIONS), "review_options sorted known names")
        purposes = [c.get("purpose", "") for c in doc["calls"]]
        first = [i for i, p in enumerate(purposes) if not p]
        ensure(first and max(first) < min([i for i, p in enumerate(purposes) if p] or [len(purposes)]), "purpose call before the first exchange ended")
        ensure(doc["calls"][max(first)]["outcome"] == "accepted" or not any(purposes), "purpose call after a first exchange that was not accepted")
        seen = [p for p in purposes if p]
        ensure(seen == sorted(seen, key=PURPOSE_ORDER.index), "purpose calls out of order")
        for p in set(seen):
            ensure(seen.count(p) <= 2, f"more than two {p} calls")
        ensure([c["attempt"] for c in doc["calls"]] == list(range(1, len(doc["calls"]) + 1)), "attempts continue across the exchanges")
        for entry in doc.get("passes") or []:
            ensure(entry["calls"] == seen.count(entry["purpose"]), f"{entry['purpose']} pass calls")
            if "candidates_returned" in entry:
                # The rest of the returned candidates failed the usual candidate checks.
                ensure(entry["candidates_returned"] >= entry.get("duplicates_dropped", 0) + entry.get("candidates_kept", 0),
                       "perspective candidates add up")
            # Every duplicate dropped is recorded with the narrowed lines it cited and the
            # earlier candidate it matched.
            dropped = entry.get("dropped") or []
            ensure(len(dropped) == entry.get("duplicates_dropped", 0), f"{entry['purpose']} dropped candidates recorded")
            candidates = {c["id"] for c in doc.get("candidates") or []}
            for d in dropped:
                ensure(d["matched_candidate_id"] in candidates, "a dropped candidate matches a candidate of the record")
                ensure(any(r.get("narrowed") or r["start_line"] == r["end_line"] for r in d["ranges"]),
                       "a dropped candidate cites narrowed lines")
        if "investigation_split" in names:
            ensure("investigate-defects.md" in doc["calls"][0]["pack_files"] and "investigate.md" not in doc["calls"][0]["pack_files"],
                   "the defect exchange uses the defects instruction")
        if "repository_map" in names and (doc.get("repository_map") or {}).get("state") == "sent":
            ensure("repository-map.md" in doc["calls"][0]["pack_files"], "a sent map carries its instruction")
        for c in doc["calls"]:
            purpose = c.get("purpose")
            if purpose == "contract_comparisons":
                ensure("investigate-contracts.md" in c["pack_files"], "the comparison exchange uses the contracts instruction")
            if purpose == "defect_perspectives":
                ensure(files["investigation_perspectives"][0] in c["pack_files"], "the second defect exchange uses its instruction")

    def check_report(doc: dict) -> None:
        report_v.validate(doc)
        options = doc["coverage"]["ai_review"].get("review_options")
        section = doc["code_review"].get("review_options") or {}
        ensure(options == section.get("options") == rec["review_options"], "report review options match the record")
        purposes = [c for c in doc["coverage"]["review_calls"] if c.get("purpose") in PURPOSE_ORDER]
        ensure(all(c["role"] == "investigate" and c["task_key"] == "review.investigate" for c in purposes),
               "purpose calls belong to the whole-run investigation")
        for entry in section.get("passes") or []:
            ensure(entry["calls"] == sum(1 for c in purposes if c["purpose"] == entry["purpose"]), f"{entry['purpose']} report calls")
        # The ledger counts the calls under the ceiling: every sent call but the purpose calls.
        from .report import check_ledger
        check_ledger(doc)

    check_record(rec)
    check_report(rep)
    negatives = 0

    def bad(name: str, check, doc: dict, edit) -> None:
        nonlocal negatives
        broken = copy.deepcopy(doc)
        edit(broken)
        expect_invalid(name, check, broken)
        negatives += 1

    bad("unknown review option", check_record, rec, lambda d: d.update(review_options=["investigation_split", "wider_scope"]))
    bad("unsorted review options", check_record, rec, lambda d: d.update(review_options=list(reversed(d["review_options"]))))
    bad("purpose calls out of order", check_record, rec, lambda d: d["calls"].reverse())
    bad("pass calls that do not match", check_record, rec, lambda d: d["passes"][0].update(calls=2))
    bad("unknown pass purpose", check_record, rec, lambda d: d["passes"][0].update(purpose="defect_hunt"))
    bad("more perspective candidates kept than returned", check_record, rec, lambda d: d["passes"][1].update(candidates_kept=3))
    bad("a duplicate dropped without its record", check_record, rec, lambda d: d["passes"][1].pop("dropped"))
    bad("a dropped candidate matching no candidate", check_record, rec,
        lambda d: d["passes"][1]["dropped"][0].update(matched_candidate_id="investigate_99"))
    bad("a dropped candidate on a whole window", check_record, rec,
        lambda d: d["passes"][1]["dropped"][0].update(ranges=[{"path": "gateway.go", "start_line": 1, "end_line": 40}]))
    bad("three calls of one purpose", check_record, rec,
        lambda d: d["calls"].append(dict(d["calls"][-1], attempt=len(d["calls"]) + 1)))
    bad("a map with an unknown state", check_record, rec, lambda d: d["repository_map"].update(state="partial"))
    bad("report options that differ from coverage", check_report, rep,
        lambda d: d["code_review"]["review_options"].update(options=["repository_map"]))
    bad("report purpose call outside the investigation", check_report, rep,
        lambda d: next(c for c in d["coverage"]["review_calls"] if c.get("purpose") == "defect_perspectives").update(role="verify"))
    ceiling_calls = sum(1 for c in rep["coverage"]["review_calls"] if c.get("request_sha256") and c.get("purpose") not in PURPOSE_ORDER)
    ensure(rep["code_review"]["ledger"]["calls_used"] == ceiling_calls < sum(1 for c in rep["coverage"]["review_calls"] if c.get("request_sha256")),
           "the example ledger counts exactly the calls under the ceiling and has purpose calls beside them")
    bad("a ledger below the calls under the ceiling", check_report, rep,
        lambda d: d["code_review"]["ledger"].update(calls_used=ceiling_calls - 1))
    bad("a purpose call renamed to hide from the ledger", check_report, rep,
        lambda d: next(c for c in d["coverage"]["review_calls"] if not c.get("purpose") and c.get("request_sha256")).update(purpose="workflow_selection") or d["code_review"]["ledger"].update(calls_used=ceiling_calls - 1))
    stripped = copy.deepcopy(rep)
    del stripped["coverage"]["ai_review"]["review_options"]
    del stripped["code_review"]["review_options"]
    for c in stripped["coverage"]["review_calls"]:
        c.pop("purpose", None) if c.get("purpose") in PURPOSE_ORDER else None
    report_v.validate(stripped)  # every switch off: the report without the fields stays valid
    return negatives

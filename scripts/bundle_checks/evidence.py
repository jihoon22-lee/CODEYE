"""Checks of the documents and code a report cites, and of the environment examples."""

from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path, PurePosixPath

from .common import ROOT, ensure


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

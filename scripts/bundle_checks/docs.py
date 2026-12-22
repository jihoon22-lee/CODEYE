"""Holdout corpus, Markdown link, document naming and source naming checks."""

from __future__ import annotations

import os
from pathlib import Path
import re
import sys

from .common import ROOT, ensure


def check_holdout_corpus() -> None:
    """보류 corpus의 구조·위치·digest·누설을 도구 없이 확인하고 봉인 digest와 대조한다."""
    import subprocess

    corpus = ROOT / "fixtures/quality-holdout/corpus.py"
    env = {"PATH": os.environ.get("PATH", ""), "LANG": "C.UTF-8"}
    result = subprocess.run([sys.executable, "-I", str(corpus), "validate"], capture_output=True, text=True, timeout=300, env=env)
    tail = " | ".join((result.stdout + result.stderr).strip().splitlines()[-5:])
    ensure(result.returncode == 0, "holdout corpus validate failed: " + tail)
    out = subprocess.run([sys.executable, "-I", str(corpus), "digest"], capture_output=True, text=True, timeout=300, env=env)
    ensure(out.returncode == 0 and out.stdout.split(), "holdout corpus digest failed")
    sealed = "99904b7bdf1239eb3f0732a465a43ec51ff735594f15f23af11ec701bbc424be"
    ensure(out.stdout.split()[-1] == sealed, "holdout corpus digest differs from the sealed digest; a changed holdout needs a new seal recorded in docs/EVALUATION.md")
    print(f"PASS: holdout corpus (structure, locations, digests, leakage scan; sealed digest {sealed[:12]})")


# Sealed digest of the project-defects holdout split (docs/EVALUATION.md, 봉인 표) and the main commit
# the sealed baseline build comes from. None while no holdout split is sealed: the split must then have
# no case and the table's current-holdout row must say so.
PROJECT_HOLDOUT_SEAL = None
PROJECT_HOLDOUT_BASELINE = None
# Holdout splits spent by one evaluation each. Their cases moved to the `spent` split. Key: the digest
# each group was sealed with (recomputed under the holdout name, corpus.py SPENT_SEALS); value: the
# same cases' digest under the spent name. PROJECT_SPENT_DIGEST is the whole spent split.
PROJECT_SPENT_SEALS = {
    "d4cec596f2f7b17619113848663d7031f55102b244a9b77294e90ec71875107f":
        "47b81621586f0ae30351421749483652e59cc9ab9f5b55c2473b12c598481cdb",
    "60ee262c6ec9cd8937401b68e640e2f868094a1645e631bbd8afb148e05bc8ac":
        "971db8db49c11a545d14546939778968098f7eee6561ccf88b78887226a91e9c",
    "f6c66f6f31676398464447d0bf5830e9d2d748eea18edf0de3372c42c3995b2d":
        "0a0f5418cdd76af635b1777257a8652f9a808e072284cf7666d843e55ded2641",
}
PROJECT_SPENT_DIGEST = "88a8d3561eccf26c271dc78dc584923881dfa711d50978a5618770bc6ddce2a3"
NO_HOLDOUT_ROW = re.compile(r"^\| 프로젝트 규모 holdout\(현재\) \| 없음 \|", re.MULTILINE)


def check_project_defect_corpus() -> None:
    """Project-defects corpus offline: metadata, patches and label locations of every case, the
    declared holdout state (its seal, or no case and no seal), and each spent group against the digest
    it was sealed with. Repositories are not fetched (verify does that)."""
    import subprocess

    corpus = ROOT / "fixtures/project-defects/corpus.py"
    env = {"PATH": os.environ.get("PATH", ""), "LANG": "C.UTF-8"}

    def digest(*argv):
        return subprocess.run([sys.executable, "-I", str(corpus), "digest", *argv], capture_output=True, text=True,
                              timeout=300, env=env)

    result = subprocess.run([sys.executable, "-I", str(corpus), "validate"], capture_output=True, text=True, timeout=300, env=env)
    tail = " | ".join((result.stdout + result.stderr).strip().splitlines()[-5:])
    ensure(result.returncode == 0, "project-defects corpus validate failed: " + tail)
    recorded = (ROOT / "docs/EVALUATION.md").read_text(encoding="utf-8")
    holdout = digest("--split", "holdout")
    if PROJECT_HOLDOUT_SEAL is None:
        ensure(PROJECT_HOLDOUT_BASELINE is None, "PROJECT_HOLDOUT_BASELINE is set without a holdout seal")
        ensure(holdout.returncode != 0 and "has no case" in holdout.stderr,
               "project-defects holdout split has cases but no seal; record its seal in docs/EVALUATION.md and "
               "PROJECT_HOLDOUT_SEAL")
        ensure(NO_HOLDOUT_ROW.search(recorded) is not None,
               "docs/EVALUATION.md seal table must state that no project-scale holdout is sealed")
        holdout_note = "no sealed holdout"
    else:
        ensure(holdout.returncode == 0 and holdout.stdout.split(), "project-defects holdout digest failed")
        ensure(holdout.stdout.split()[-1] == PROJECT_HOLDOUT_SEAL, "project-defects holdout digest differs from its "
               "seal; a changed holdout split needs a new seal recorded in docs/EVALUATION.md")
        ensure(re.fullmatch(r"[0-9a-f]{40}", PROJECT_HOLDOUT_BASELINE or "") is not None,
               "PROJECT_HOLDOUT_BASELINE must be a full commit SHA")
        ensure(NO_HOLDOUT_ROW.search(recorded) is None, "docs/EVALUATION.md seal table still states no sealed holdout")
        for value in (PROJECT_HOLDOUT_SEAL, PROJECT_HOLDOUT_BASELINE):
            ensure(value in recorded, "docs/EVALUATION.md seal table lacks " + value[:12])
        holdout_note = "holdout seal " + PROJECT_HOLDOUT_SEAL[:12]
    checks = [(["--split", "spent"], PROJECT_SPENT_DIGEST, "the spent split")]
    for seal, spent_name in PROJECT_SPENT_SEALS.items():
        checks.append((["--split", "spent", "--seal", seal, "--as-split", "holdout"], seal, "spent seal " + seal[:12]))
        checks.append((["--split", "spent", "--seal", seal], spent_name, f"spent seal {seal[:12]} under the spent name"))
    for argv, want, what in checks:
        out = digest(*argv)
        ensure(out.returncode == 0 and out.stdout.split(), f"project-defects digest of {what} failed: {out.stderr.strip()}")
        ensure(out.stdout.split()[-1] == want, f"project-defects digest of {what} differs from the record; spent cases "
               "must stay as they were when their seal was spent, and a moved split needs its digests recorded")
    for value in (*PROJECT_SPENT_SEALS, *PROJECT_SPENT_SEALS.values(), PROJECT_SPENT_DIGEST):
        ensure(value in recorded, "docs/EVALUATION.md seal table lacks " + value[:12])
    print(f"PASS: project-defects corpus (offline structure, patches, label locations; {holdout_note}, "
          f"{len(PROJECT_SPENT_SEALS)} spent seals, spent split {PROJECT_SPENT_DIGEST[:12]})")


def heading_anchors(text: str) -> set:
    """Collect heading anchors and standalone, attribute-free ID targets."""
    seen = {}
    result = set()
    fence = ""
    for line in text.splitlines():
        delimiter = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line)
        if fence:
            if delimiter and delimiter[1].startswith(fence) and not delimiter[2].strip():
                fence = ""
            continue
        if delimiter and (delimiter[1].startswith("~") or "`" not in delimiter[2]):
            fence = delimiter[1]
            continue
        if explicit := re.fullmatch(r' {0,3}<a id="([a-z][a-z0-9_-]*)"></a>[ \t]*', line):
            result.add(explicit[1])
            continue
        match = re.match(r"#{1,6}\s+(.*?)\s*#*\s*$", line)
        if not match:
            continue
        title = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", match.group(1))
        slug = re.sub(r"[^\w\- ]", "", title.lower()).replace(" ", "-")
        count = seen.get(slug, 0)
        seen[slug] = count + 1
        result.add(slug if count == 0 else f"{slug}-{count}")
    return result


def check_markdown_anchors() -> None:
    sample = """# Heading
# Heading
<a id="document-comparison-1"></a>
    <a id="indented-code"></a>
<a id="extra-attribute" href="/other"></a>
prefix <a id="inline-html"></a>
<div id="arbitrary-html"></div>
````markdown
```
<a id="backtick-fence"></a>
````
~~~
<a id="tilde-fence"></a>
~~~
## Later heading
"""
    ensure(heading_anchors(sample) == {"heading", "heading-1", "document-comparison-1", "later-heading"},
           "Explicit Markdown anchors must be standalone and outside code blocks")


def check_doc_names(markdown_files) -> None:
    """Documents are organized by topic: no numbered file names (labels: check_stage_labels)."""
    for path in markdown_files:
        relative = path.relative_to(ROOT).as_posix()
        if relative.startswith("docs/"):
            ensure(not re.match(r"\d", path.name), "Numbered document name: " + relative)


# Files that describe another project: the docs/ paths in them are that project's.
OTHER_PROJECT_FILES = ("examples/analysis-result.json", "fixtures/practice-app/")


def check_code_doc_refs() -> int:
    """Source, schema and example files cite documents by path and section anchor; each must resolve."""
    ignored = {".git", ".claude", ".codeye", ".venv", "node_modules", "dist", "bin", "coverage", "__pycache__"}
    suffixes = {".go", ".py", ".ts", ".tsx", ".yaml", ".yml", ".json", ".sql", ".css", ".html"}
    anchors = {}
    count = 0
    for directory, dirs, files in os.walk(ROOT):
        dirs[:] = sorted(name for name in dirs if name not in ignored)
        for name in sorted(files):
            path = Path(directory) / name
            if path.suffix not in suffixes or path.relative_to(ROOT).as_posix().startswith(OTHER_PROJECT_FILES):
                continue
            try:
                text = path.read_text(encoding="utf-8")
            except UnicodeDecodeError:
                continue
            for match in re.finditer(r"(?<![\w./-])docs/([A-Z][A-Z-]*\.md)(?:#([\w-]+))?", text):
                doc = ROOT / "docs" / match.group(1)
                where = str(path.relative_to(ROOT)) + ": " + match.group(0)
                ensure(doc.is_file(), "Reference to a missing document in " + where)
                if match.group(2):
                    if doc not in anchors:
                        anchors[doc] = heading_anchors(doc.read_text(encoding="utf-8"))
                    ensure(match.group(2).lower() in anchors[doc], "Reference to a missing section in " + where)
                count += 1
    return count


# Labels that name a build stage, a release or a pack generation instead of
# what a thing does. Contents and tracked path names of every text file are
# checked, in either case: W and two digits as a word or name part (also after
# _, @, / or -), R and a digit before - or _ (case IDs, relay names), _R and a
# digit at a word end, "review" joined to R/V and a digit, the holdout's
# earlier directory name, CODEYE_ with R/W and a digit, and the names of the
# removed pack selection. tests: scripts/test_stage_labels.py.
STAGE_PATTERNS = (
    re.compile(r"(?<![A-Za-z0-9])[Ww]\d{2}(?!\d)"),
    re.compile(r"(?<![A-Za-z0-9])[Rr]\d-[A-Za-z]"),
    re.compile(r"(?<![A-Za-z0-9])[Rr]\d_|_[Rr]\d(?![A-Za-z0-9])"),
    re.compile(r"(?i)review[-._][rv]\d|r\d-quality|codeye_[rw]\d"),
    # Split literals so this file does not match itself.
    re.compile(r"(?i)role" r"pack|role[ -]pack|legacy[ -]pack|--review" r"-pack|review" r"_pack"),
)

# Spellings that contain such a pattern but name something else: a GNU target
# triplet of the C/C++ toolchain probe. API and upstream versions (/api/v1,
# /v1/responses, /api/v3), module versions (pgx/v5), analyzer format IDs
# (go-vet-json-v1), schema_version values and the regression case names
# (Q01-before) do not match the patterns and need no entry.
STAGE_KEEP = ("x86_64-w64-mingw32",)

# Dependency lock files carry content hashes; a hash is not a name.
LOCK_HASH = re.compile(r"\bsha(?:1|256|384|512)-[A-Za-z0-9+/=]+|\bh1:[A-Za-z0-9+/=]+")

def stage_labels(text: str) -> list:
    """The stage-style labels in text, after the keep-list and lock-file hashes are removed."""
    text = LOCK_HASH.sub("", text)
    for keep in STAGE_KEEP:
        text = text.replace(keep, "")
    return [m.group(0) for pattern in STAGE_PATTERNS for m in pattern.finditer(text)]


# The product is one web service whose features follow what the signed-in
# user may do (AGENTS.md): no text may present a run mode by its old names.
# CHANGELOG.md (history) and docs/DECISIONS.md (superseded entries) may.
# Split literals so this file does not match itself.
MODE_PATTERN = re.compile(r"(?i)personal[ -]" r"mode|개인 " r"모드|personal" r"\.json")
MODE_EXEMPT = ("CHANGELOG.md", "docs/DECISIONS.md")


def mode_names(text: str) -> list:
    """The old run-mode names in text (MODE_PATTERN)."""
    return [m.group(0) for m in MODE_PATTERN.finditer(text)]


def check_mode_names(paths=None) -> int:
    """No tracked text file outside MODE_EXEMPT names the old run mode."""
    count = 0
    for relative in tracked_files() if paths is None else paths:
        if relative in MODE_EXEMPT:
            continue
        found = mode_names(relative)
        ensure(not found, "Run-mode name in path " + relative + ": " + ", ".join(found))
        path = ROOT / relative
        if not path.is_file():
            continue
        data = path.read_bytes()
        if b"\0" in data[:8192]:
            continue
        try:
            text = data.decode("utf-8")
        except UnicodeDecodeError:
            continue
        found = mode_names(text)
        ensure(not found, "Run-mode name in " + relative + ": " + ", ".join(sorted(set(found))))
        count += 1
    return count


def tracked_files() -> list:
    """Tracked paths (git ls-files), or every file outside build output when git is unavailable."""
    import subprocess

    try:
        out = subprocess.run(["git", "ls-files", "-z"], cwd=ROOT, capture_output=True, check=True, timeout=60).stdout
        return sorted(p for p in out.decode("utf-8").split("\0") if p)
    except (OSError, subprocess.SubprocessError):
        ignored = {".git", ".claude", ".codeye", ".venv", "node_modules", "dist", "bin", "coverage", "__pycache__"}
        found = []
        for directory, dirs, files in os.walk(ROOT):
            dirs[:] = sorted(name for name in dirs if name not in ignored)
            found.extend((Path(directory) / name).relative_to(ROOT).as_posix() for name in files)
        return sorted(found)


def check_stage_labels(paths=None) -> int:
    """No tracked text file names or contains a stage-style label (STAGE_PATTERNS)."""
    count = 0
    for relative in tracked_files() if paths is None else paths:
        found = stage_labels(relative)
        ensure(not found, "Stage label in path " + relative + ": " + ", ".join(found))
        path = ROOT / relative
        if not path.is_file():
            continue
        data = path.read_bytes()
        if b"\0" in data[:8192]:
            continue
        try:
            text = data.decode("utf-8")
        except UnicodeDecodeError:
            continue
        found = stage_labels(text)
        ensure(not found, "Stage label in " + relative + ": " + ", ".join(sorted(set(found))))
        count += 1
    return count


# 문서의 번호 체계 점검. 두 갈래가 같은 번호를 쓰거나 존재하지 않는 시험을 인용해도 알 수 있도록
# 시험·요구·결정의 번호를 표 행과 결정 머리글에서 읽는다.
TC_ROW = re.compile(r"^\|\s*TC-(\d+)\s*\|")
REQ_ROW = re.compile(r"^\|\s*((?:REQ|NFR)-\d+)\s*\|")
DECISION_TABLE_ROW = re.compile(r"^\|\s*([A-Z]+\d+)\s*\|")
DECISION_HEADING = re.compile(r"^\*\*([A-Z]+\d+) —")
TC_CITATION = re.compile(r"TC-[\dTC~·,\s-]*\d")
# REQ-001, REQ-001,004,005 and REQ-001~003 (a range names every number in it).
REQ_CITATION = re.compile(r"\b(REQ|NFR)-(\d{3}(?:[,~]\d{3})*)")
# Documents whose prose may cite tests. The sealed evaluation results are left out: whoever changes
# the review instructions does not read them (AGENTS.md), so a check must not quote them either.
PROSE_EXCLUDED = {"EVALUATION-RESULTS.md"}


def duplicate_ids(ids) -> list:
    """Identifiers that occur more than once, in first-seen order."""
    seen, repeated = set(), []
    for one in ids:
        if one in seen and one not in repeated:
            repeated.append(one)
        seen.add(one)
    return repeated


def test_case_ids(text: str) -> list:
    """`TC-n` of every acceptance-test table row (the requirement trace table's rows start with REQ/NFR)."""
    return ["TC-" + str(int(m.group(1))) for line in text.splitlines() for m in [TC_ROW.match(line)] if m]


def requirement_ids(text: str) -> list:
    """REQ/NFR ids of the requirement tables, i.e. tables whose header is `ID | 수준 | 요구` or `ID | 요구`.
    The table of requirements not yet met repeats REQ ids with a status column and is not a definition."""
    found, defining = [], False
    for line in text.splitlines():
        if not line.startswith("|"):
            defining = False
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        if cells[0] == "ID":
            defining = cells[1:] in (["수준", "요구"], ["요구"])
            continue
        m = REQ_ROW.match(line)
        if m and defining:
            found.append(m.group(1))
    return found


def decision_ids(text: str) -> list:
    """Decision ids: rows of the decision tables (D..) and bold headings (A..)."""
    found = []
    for line in text.splitlines():
        m = DECISION_HEADING.match(line) or DECISION_TABLE_ROW.match(line)
        if m:
            found.append(m.group(1))
    return found


def cited_test_numbers(text: str) -> list:
    """Every test number named by `TC-a~b·c,d` style citations, ranges expanded to all members."""
    numbers = []
    for citation in TC_CITATION.findall(text):
        for m in re.finditer(r"(\d+)(?:~(\d+))?", citation):
            low = int(m.group(1))
            numbers.extend(range(low, int(m.group(2) or low) + 1))
    return numbers


def cited_requirement_ids(text: str) -> list:
    """Every REQ/NFR id named by `REQ-a`, `REQ-a,b,c` and `REQ-a~b` citations, ranges expanded."""
    found = []
    for family, numbers in REQ_CITATION.findall(text):
        for m in re.finditer(r"(\d{3})(?:~(\d{3}))?", numbers):
            low = int(m.group(1))
            found.extend(f"{family}-{n:03d}" for n in range(low, int(m.group(2) or low) + 1))
    return found


def trace_table_requirement_ids(text: str) -> list:
    """REQ/NFR ids of the first column of the requirement trace table."""
    found = []
    for line in trace_table_lines(text):
        found.extend(cited_requirement_ids(line.split("|")[1]))
    return found


def trace_table_lines(text: str) -> list:
    """Rows of the requirement trace table (they start with REQ or NFR)."""
    start = text.find("## 요구사항 추적표")
    ensure(start >= 0, "docs/TESTING.md has no requirement trace table")
    end = text.find("\n## ", start + 5)
    return [line for line in text[start: end if end >= 0 else len(text)].splitlines() if line.startswith(("| REQ", "| NFR"))]


def prose_documents() -> dict:
    """The Markdown documents under docs/ whose test citations are checked, by file name."""
    return {path.name: path.read_text(encoding="utf-8") for path in sorted((ROOT / "docs").glob("*.md")) if path.name not in PROSE_EXCLUDED}


def decision_test_citations(text: str) -> dict:
    """Test numbers each decision cites before its `에 대해` clause (its first line when it has none)."""
    cited = {}
    for line in text.splitlines():
        m = DECISION_HEADING.match(line)
        if m:
            cited[m.group(1)] = cited_test_numbers(line.split("에 대해")[0])
    return cited


def trace_table_test_numbers(text: str) -> list:
    """Test numbers in the third column of the requirement trace table."""
    numbers = []
    for line in trace_table_lines(text):
        numbers.extend(cited_test_numbers(line.split("|")[3]))
    return numbers


def check_doc_ids(testing=None, requirements=None, decisions=None, prose=None) -> int:
    """Test, requirement and decision ids are unique, every requirement has a row of the trace table,
    and every test a decision header, the trace table or the prose of a document cites exists as a
    row. Migration numbers are not checked here: migrations.Load rejects duplicate or non-contiguous
    versions and TestEmbeddedSetIsValid runs it over the embedded set."""
    testing = (ROOT / "docs/TESTING.md").read_text(encoding="utf-8") if testing is None else testing
    requirements = (ROOT / "docs/REQUIREMENTS.md").read_text(encoding="utf-8") if requirements is None else requirements
    decisions = (ROOT / "docs/DECISIONS.md").read_text(encoding="utf-8") if decisions is None else decisions
    prose = prose_documents() if prose is None else prose
    tests = test_case_ids(testing)
    ensure(tests, "docs/TESTING.md has no acceptance-test rows")
    ensure(not duplicate_ids(tests), "Duplicate acceptance-test ids in docs/TESTING.md: " + ", ".join(duplicate_ids(tests)))
    required = requirement_ids(requirements)
    ensure(required, "docs/REQUIREMENTS.md has no requirement rows")
    ensure(not duplicate_ids(required), "Duplicate requirement ids in docs/REQUIREMENTS.md: " + ", ".join(duplicate_ids(required)))
    decided = decision_ids(decisions)
    ensure(decided, "docs/DECISIONS.md has no decision ids")
    ensure(not duplicate_ids(decided), "Duplicate decision ids in docs/DECISIONS.md: " + ", ".join(duplicate_ids(decided)))
    known = {int(one[3:]) for one in tests}
    for decision, numbers in decision_test_citations(decisions).items():
        missing = sorted(set(numbers) - known)
        ensure(not missing, decision + " cites tests that are not rows in docs/TESTING.md: " + ", ".join("TC-" + str(n) for n in missing))
    missing = sorted(set(trace_table_test_numbers(testing)) - known)
    ensure(not missing, "Requirement trace table cites tests that are not rows: " + ", ".join("TC-" + str(n) for n in missing))
    traced = set(trace_table_requirement_ids(testing))
    untraced = [one for one in required if one not in traced]
    ensure(not untraced, "Requirements without a row in the trace table of docs/TESTING.md: " + ", ".join(untraced))
    unknown = sorted(set(traced) - set(required))
    ensure(not unknown, "Trace table rows name requirements that docs/REQUIREMENTS.md does not define: " + ", ".join(unknown))
    for name, text in sorted(prose.items()):
        missing = sorted(set(cited_test_numbers(text)) - known)
        ensure(not missing, "docs/" + name + " cites tests that are not rows in docs/TESTING.md: " + ", ".join("TC-" + str(n) for n in missing))
    return len(tests) + len(required) + len(decided)

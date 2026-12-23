"""Markdown link, document naming and source naming checks."""

from __future__ import annotations

import os
from pathlib import Path
import re

from .common import ROOT, ensure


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


# GitHub shows a Markdown file well above this size as plain text, without its headings, tables and links.
MAX_MARKDOWN_BYTES = 300_000


def check_doc_sizes(markdown_files) -> None:
    """Every Markdown file is small enough for GitHub to show it as a document."""
    for path in markdown_files:
        size = path.stat().st_size
        ensure(size <= MAX_MARKDOWN_BYTES, f"{path.relative_to(ROOT).as_posix()} has {size} bytes, more than {MAX_MARKDOWN_BYTES}: move a topic to a file of its own")


def check_doc_names(markdown_files) -> None:
    """Documents are organized by topic: no numbered file names (labels: check_stage_labels)."""
    for path in markdown_files:
        relative = path.relative_to(ROOT).as_posix()
        if relative.startswith("docs/"):
            ensure(not re.match(r"\d", path.name), "Numbered document name: " + relative)


# Files that describe another project: the docs/ paths in them are that project's.
OTHER_PROJECT_FILES = ("examples/analysis-result.json", "fixtures/practice-app/")
CODE_DOC_REF = re.compile(r"(?<![\w./-])docs/((?:[A-Z][A-Z-]*|(?:analyzers|changelog|decisions|testing)/[a-z0-9.-]+)\.md)(?:#([\w-]+))?")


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
            for match in CODE_DOC_REF.finditer(text):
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
# _, @, / or -), R and a digit before - or _ (names made of a letter and a digit), _R and a
# digit at a word end, "review" joined to R/V and a digit, R and a digit
# before "-quality", CODEYE_ with R/W and a digit, and the names of the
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
# (go-vet-json-v1) and schema_version values do not match the patterns and
# need no entry.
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
# The change log (history) and the decision record (superseded entries) may.
# Split literals so this file does not match itself.
MODE_PATTERN = re.compile(r"(?i)personal[ -]" r"mode|개인 " r"모드|personal" r"\.json")
MODE_EXEMPT = ("CHANGELOG.md", "docs/changelog/", "docs/DECISIONS.md", "docs/decisions/")


def mode_names(text: str) -> list:
    """The old run-mode names in text (MODE_PATTERN)."""
    return [m.group(0) for m in MODE_PATTERN.finditer(text)]


def check_mode_names(paths=None) -> int:
    """No tracked text file outside MODE_EXEMPT names the old run mode."""
    count = 0
    for relative in tracked_files() if paths is None else paths:
        if relative.startswith(MODE_EXEMPT):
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


def whole_document(name: str) -> str:
    """docs/<name>.md and the files its entries are in by topic (docs/<name in lower case>/), as one text."""
    files = [ROOT / "docs" / (name + ".md"), *sorted((ROOT / "docs" / name.lower()).glob("*.md"))]
    return "\n\n".join(path.read_text(encoding="utf-8") for path in files)


def duplicate_ids(ids) -> list:
    """Identifiers that occur more than once, in first-seen order."""
    seen, repeated = set(), []
    for one in ids:
        if one in seen and one not in repeated:
            repeated.append(one)
        seen.add(one)
    return repeated


# The section of docs/TESTING.md that keeps the numbers of removed tests, as ranges in the first
# column (`| TC-85~90, 128 | ... |`). They are not tests any more but stay citable and unused.
REMOVED_TESTS_HEADING = "## 지운 시험"


def split_removed_tests(text: str) -> tuple:
    """The lines of docs/TESTING.md outside and inside the removed-tests section."""
    live, removed, inside = [], [], False
    for line in text.splitlines():
        if line.startswith("## "):
            inside = line.strip() == REMOVED_TESTS_HEADING
        (removed if inside else live).append(line)
    return live, removed


def test_case_ids(text: str) -> list:
    """`TC-n` of every acceptance-test table row (the requirement trace table's rows start with REQ/NFR)."""
    return ["TC-" + str(int(m.group(1))) for line in split_removed_tests(text)[0] for m in [TC_ROW.match(line)] if m]


def removed_test_ids(text: str) -> list:
    """`TC-n` of every number the removed-tests section lists, ranges expanded."""
    return ["TC-" + str(n) for line in split_removed_tests(text)[1] if line.startswith("| TC-")
            for n in cited_test_numbers(line.split("|")[1])]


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
    """The Markdown documents under docs/ whose test citations are checked, by their path under docs/."""
    paths = {path.relative_to(ROOT / "docs").as_posix(): path for path in sorted((ROOT / "docs").rglob("*.md"))}
    return {name: path.read_text(encoding="utf-8") for name, path in paths.items() if name not in PROSE_EXCLUDED and not name.startswith("changelog/")}


def decision_index(files: dict) -> list:
    """The rows of the number index that the decisions in files (path under docs/ -> text) ask for, by number."""
    rows = []
    for name, text in files.items():
        section = ""
        for line in text.splitlines():
            if line.startswith("## "):
                section = next(iter(heading_anchors(line)))
            elif m := re.match(r"\*\*([A-Z]+(\d+)) — (.+?)\.?\*\*", line):
                rows.append((int(m.group(2)), f"| [{m.group(1)}]({name}#{section}) | {m.group(3)} |"))
    return [row for _, row in sorted(rows)]


def check_decision_index(index=None, files=None) -> None:
    """The number index of docs/DECISIONS.md has a row for every decision of the topic files and no other."""
    index = (ROOT / "docs/DECISIONS.md").read_text(encoding="utf-8") if index is None else index
    if files is None:
        files = {"decisions/" + path.name: path.read_text(encoding="utf-8") for path in sorted((ROOT / "docs/decisions").glob("*.md"))}
    have = [line for line in index.splitlines() if re.match(r"\| \[[A-Z]+\d+\]\(", line)]
    want = decision_index(files)
    for one, other in zip(have + [""] * len(want), want):
        ensure(one == other, "docs/DECISIONS.md#번호-찾아보기 has " + (repr(one) if one else "no row") + " where the decisions ask for " + repr(other))
    ensure(len(have) == len(want), "docs/DECISIONS.md#번호-찾아보기 has a row of no decision: " + (have[len(want)] if len(have) > len(want) else ""))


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
    and every test the trace table cites exists as a row; a decision header and the prose of a
    document may also cite a removed test. Migration numbers are not checked here: migrations.Load rejects duplicate or non-contiguous
    versions and TestEmbeddedSetIsValid runs it over the embedded set."""
    testing = whole_document("TESTING") if testing is None else testing
    requirements = (ROOT / "docs/REQUIREMENTS.md").read_text(encoding="utf-8") if requirements is None else requirements
    decisions = whole_document("DECISIONS") if decisions is None else decisions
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
    removed = removed_test_ids(testing)
    ensure(not duplicate_ids(removed), "Duplicate removed test ids in docs/TESTING.md: " + ", ".join(duplicate_ids(removed)))
    live = {int(one[3:]) for one in tests}
    reused = sorted(live & {int(one[3:]) for one in removed})
    ensure(not reused, "Test ids both removed and in use in docs/TESTING.md: " + ", ".join("TC-" + str(n) for n in reused))
    known = live | {int(one[3:]) for one in removed}
    for decision, numbers in decision_test_citations(decisions).items():
        missing = sorted(set(numbers) - known)
        ensure(not missing, decision + " cites tests that are not rows in docs/TESTING.md: " + ", ".join("TC-" + str(n) for n in missing))
    missing = sorted(set(trace_table_test_numbers(testing)) - live)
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

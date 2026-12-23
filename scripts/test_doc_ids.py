"""Unit tests of the document id checks (scripts/bundle_checks/docs.py check_doc_ids).

Every check has input that must fail it, so a check that stops looking cannot pass unnoticed.
"""

from __future__ import annotations

from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from bundle_checks import docs  # noqa: E402

TESTING = """# 시험

| TC | 조건 | 기대 결과 | 요구 |
|---|---|---|---|
| TC-01 | a | b | REQ-001 |
| TC-590 | a | b | REQ-001 |
| TC-591 | a | b | REQ-001 |

## 지운 시험

| 번호 | 시험하던 것 | 결정 |
|---|---|---|
| TC-2~4, 7 | 지운 것 | A11 |

## 요구사항 추적표

| 요구 | 주요 문서 | 수용 테스트 |
|---|---|---|
| REQ-001~002 | ARCHITECTURE | TC-01,590~591 |
| NFR-001,002 | ARCHITECTURE | TC-590 |
"""

REQUIREMENTS = """## 기능 요구

| ID | 수준 | 요구 |
|---|---|---|
| REQ-001 | MUST | a |
| REQ-002 | MUST | b |

### 아직 충족하지 않은 부분

| ID | 상태 |
|---|---|
| REQ-001 | 일부 |

## 비기능 요구

| ID | 요구 |
|---|---|
| NFR-001 | a |
| NFR-002 | b |
"""

DECISIONS = """## 제품 결정

| ID | 결정 | 이유/결과 |
|---|---|---|
| D01 | a | b |

**A11 — 제목.** (2026-11-17) REQ-004와 TC-590~591에 대해 확정한다.

**A12 — 제목.** (2026-11-18) 번호 없는 결정이다.
"""


PROSE = {"GUIDE.md": "안내 문서는 TC-590~591과 TC-01을 인용한다."}


def check(testing=TESTING, requirements=REQUIREMENTS, decisions=DECISIONS, prose=PROSE):
    return docs.check_doc_ids(testing, requirements, decisions, prose)


class DocIdTests(unittest.TestCase):
    def test_valid_input_passes(self):
        self.assertEqual(check(), 3 + 4 + 3)

    def test_duplicate_test_row_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| TC-591 |", "| TC-590 |"))
        self.assertIn("TC-590", str(caught.exception))

    def test_same_test_number_with_different_padding_is_a_duplicate(self):
        with self.assertRaises(ValueError):
            check(testing=TESTING.replace("| TC-01 |", "| TC-1 |\n| TC-001 |"))

    def test_duplicate_requirement_row_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(requirements=REQUIREMENTS.replace("| REQ-002 |", "| REQ-001 |"))
        self.assertIn("REQ-001", str(caught.exception))

    def test_duplicate_nonfunctional_requirement_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(requirements=REQUIREMENTS.replace("| NFR-002 |", "| NFR-001 |"))
        self.assertIn("NFR-001", str(caught.exception))

    def test_status_table_repeating_a_requirement_is_not_a_duplicate(self):
        self.assertEqual(docs.requirement_ids(REQUIREMENTS), ["REQ-001", "REQ-002", "NFR-001", "NFR-002"])

    def test_duplicate_decision_heading_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(decisions=DECISIONS.replace("**A12 —", "**A11 —"))
        self.assertIn("A11", str(caught.exception))

    def test_decision_table_row_repeating_a_heading_series_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(decisions=DECISIONS.replace("| D01 |", "| D01 |\n| D01 |"))
        self.assertIn("D01", str(caught.exception))

    def test_decision_citing_a_missing_test_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(decisions=DECISIONS.replace("TC-590~591", "TC-590~592"))
        self.assertIn("A11", str(caught.exception))
        self.assertIn("TC-592", str(caught.exception))

    def test_trace_table_citing_a_missing_test_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("TC-01,590~591", "TC-01,590~593"))
        self.assertIn("TC-592", str(caught.exception))

    def test_requirement_without_a_trace_row_fails(self):
        # REQ-002 is still named in a test row's requirement column, which is not a trace row.
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| REQ-001~002 |", "| REQ-001 |").replace("| TC-591 | a | b | REQ-001 |", "| TC-591 | a | b | REQ-002 |"))
        self.assertIn("REQ-002", str(caught.exception))

    def test_nonfunctional_requirement_without_a_trace_row_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| NFR-001,002 |", "| NFR-001 |"))
        self.assertIn("NFR-002", str(caught.exception))

    def test_trace_row_naming_an_undefined_requirement_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| REQ-001~002 |", "| REQ-001~003 |"))
        self.assertIn("REQ-003", str(caught.exception))

    def test_requirement_range_names_every_number(self):
        self.assertEqual(docs.cited_requirement_ids("REQ-001~003, NFR-002,004 그리고 REQ-010"),
                         ["REQ-001", "REQ-002", "REQ-003", "NFR-002", "NFR-004", "REQ-010"])
        self.assertEqual(docs.trace_table_requirement_ids(TESTING), ["REQ-001", "REQ-002", "NFR-001", "NFR-002"])

    def test_prose_citing_a_missing_test_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(prose={"GUIDE.md": "자세한 것은 TC-590과 TC-592에 있다."})
        self.assertIn("GUIDE.md", str(caught.exception))
        self.assertIn("TC-592", str(caught.exception))

    def test_prose_of_the_testing_document_is_checked_too(self):
        with self.assertRaises(ValueError) as caught:
            check(prose={"TESTING.md": TESTING + "\n표 밖의 문장이 TC-600을 인용한다.\n"})
        self.assertIn("TC-600", str(caught.exception))

    def test_sealed_results_are_not_read_as_prose(self):
        self.assertNotIn("EVALUATION-RESULTS.md", docs.prose_documents())

    def test_citation_forms_expand(self):
        self.assertEqual(docs.cited_test_numbers("TC-560~562·596·597과 TC-5, TC-7"), [560, 561, 562, 596, 597, 5, 7])
        self.assertEqual(docs.cited_test_numbers("TC-01,05,96~97, TC-256~258"), [1, 5, 96, 97, 256, 257, 258])

    def test_removed_test_numbers_can_be_cited(self):
        self.assertEqual(docs.removed_test_ids(TESTING), ["TC-2", "TC-3", "TC-4", "TC-7"])
        check(decisions=DECISIONS.replace("TC-590~591에", "TC-590~591과 TC-3에"),
              prose={"GUIDE.md": "지운 TC-2~4와 TC-7."})

    def test_single_number_in_the_removed_section_is_not_a_live_row(self):
        testing = TESTING.replace("| TC-2~4, 7 |", "| TC-7 |")
        self.assertEqual(docs.test_case_ids(testing), ["TC-1", "TC-590", "TC-591"])
        self.assertEqual(docs.removed_test_ids(testing), ["TC-7"])

    def test_removed_test_number_that_is_also_a_row_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| TC-2~4, 7 |", "| TC-2~4, 590 |"))
        self.assertIn("TC-590", str(caught.exception))

    def test_removed_test_number_listed_twice_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("| TC-2~4, 7 |", "| TC-2~4, 4 |"))
        self.assertIn("TC-4", str(caught.exception))

    def test_trace_table_citing_a_removed_test_fails(self):
        with self.assertRaises(ValueError) as caught:
            check(testing=TESTING.replace("TC-01,590~591", "TC-01,3"))
        self.assertIn("TC-3", str(caught.exception))

    def test_removed_decision_keeps_its_id_as_a_table_row(self):
        removed = DECISIONS + "\n## 지운 기능의 결정\n\n| 번호 | 정한 것 | 지운 결정 |\n|---|---|---|\n| A13 | c | A11 |\n"
        self.assertEqual(docs.decision_ids(removed), ["D01", "A11", "A12", "A13"])
        with self.assertRaises(ValueError) as caught:
            check(decisions=removed.replace("| A13 |", "| A12 |"))
        self.assertIn("A12", str(caught.exception))

    def test_empty_inputs_fail(self):
        for kwargs in ({"testing": "# 시험\n## 요구사항 추적표\n"}, {"requirements": "# 요구"}, {"decisions": "# 결정"}):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                check(**kwargs)

    def test_repository_passes(self):
        self.assertGreater(docs.check_doc_ids(), 600)


BODY = """# 기반의 결정

## 저장과 API

**A14 — 저장 `불변조건`.** (2026-11-18) 정한다.

**A9 — 앞의 것.** (2026-11-17) 정한다.
"""
OTHER = "# 다른 결정\n\n## 분석기\n\n**A20 — 도구를 고른다.** (2026-11-19) 정한다.\n"
FILES = {"decisions/base.md": BODY, "decisions/tools.md": OTHER}
INDEX = """## 번호 찾아보기

| 번호 | 정한 것 |
|---|---|
| [A9](decisions/base.md#저장과-api) | 앞의 것 |
| [A14](decisions/base.md#저장과-api) | 저장 `불변조건` |
| [A20](decisions/tools.md#분석기) | 도구를 고른다 |
"""


class DecisionIndexTests(unittest.TestCase):
    def test_every_decision_has_its_row(self):
        docs.check_decision_index(INDEX, FILES)

    def test_a_row_that_does_not_follow_the_decisions_fails(self):
        rows = INDEX.splitlines(keepends=True)
        for name, index in {
            "missing": "".join(rows[:-1]),
            "of no decision": INDEX + "| [A21](decisions/tools.md#분석기) | 없는 결정 |\n",
            "another file": INDEX.replace("decisions/tools.md", "decisions/base.md"),
            "another title": INDEX.replace("도구를 고른다", "도구를 버린다"),
            "out of order": "".join(rows[:4] + [rows[5], rows[4], rows[6]]),
        }.items():
            with self.subTest(name), self.assertRaises(ValueError):
                docs.check_decision_index(index, FILES)

    def test_repository_passes(self):
        docs.check_decision_index()


class DocumentSizeTests(unittest.TestCase):
    def test_a_document_too_large_for_github_fails(self):
        with tempfile.TemporaryDirectory(dir=docs.ROOT) as directory:
            page = Path(directory) / "page.md"
            page.write_bytes(b"a" * docs.MAX_MARKDOWN_BYTES)
            docs.check_doc_sizes([page])
            page.write_bytes(b"a" * (docs.MAX_MARKDOWN_BYTES + 1))
            with self.assertRaises(ValueError):
                docs.check_doc_sizes([page])


if __name__ == "__main__":
    unittest.main()

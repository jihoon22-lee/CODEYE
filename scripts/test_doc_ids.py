"""Unit tests of the document id checks (scripts/bundle_checks/docs.py check_doc_ids).

Every check has input that must fail it, so a check that stops looking cannot pass unnoticed.
"""

from __future__ import annotations

from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from bundle_checks import docs  # noqa: E402

TESTING = """# 시험

| TC | 조건 | 기대 결과 | 요구 |
|---|---|---|---|
| TC-01 | a | b | REQ-001 |
| TC-590 | a | b | REQ-001 |
| TC-591 | a | b | REQ-001 |

## 요구사항 추적표

| 요구 | 주요 문서 | 수용 테스트 |
|---|---|---|
| REQ-001 | ARCHITECTURE | TC-01,590~591 |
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


def check(testing=TESTING, requirements=REQUIREMENTS, decisions=DECISIONS):
    return docs.check_doc_ids(testing, requirements, decisions)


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

    def test_citation_forms_expand(self):
        self.assertEqual(docs.cited_test_numbers("TC-560~562·596·597과 TC-5, TC-7"), [560, 561, 562, 596, 597, 5, 7])
        self.assertEqual(docs.cited_test_numbers("TC-01,05,96~97, TC-256~258"), [1, 5, 96, 97, 256, 257, 258])

    def test_empty_inputs_fail(self):
        for kwargs in ({"testing": "# 시험\n## 요구사항 추적표\n"}, {"requirements": "# 요구"}, {"decisions": "# 결정"}):
            with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                check(**kwargs)

    def test_repository_passes(self):
        self.assertGreater(docs.check_doc_ids(), 600)


if __name__ == "__main__":
    unittest.main()

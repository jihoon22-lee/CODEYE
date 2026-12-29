package report

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func openQuestion(t *testing.T, kind string) *stagesRun {
	t.Helper()
	s := assessmentRun(t)
	const key = "additional-loan"
	p := maps.Clone(s.entry(t, "code_review", "problems", "id", "loan-limit"))
	p["id"], p["title"], p["severity"] = key, "회원 화면에서 추가 대출이 허용될 수 있습니다", "medium"
	delete(p, "checklist_id")
	s.set("structure", "problems", []any{p})
	v := map[string]any{"problem_id": key, "locations": []any{"app/loans.py:39"}, "verdict": "unconfirmed", "reason": "대출 한도에 도달한 회원이 이 화면을 사용할 수 있는지 확인하지 못했습니다.", "occurs": "rare"}
	cause := domain.Digest([]byte("same operation input and effect"))
	s.causes = []stagedoc.Cause{{ProblemID: key, Location: "app/loans.py:39", Signature: cause}, {ProblemID: "loan-limit", Location: "app/loans.py:39", Signature: cause}}
	switch kind {
	case "no receipt":
		s.causes = nil
	case "different":
		s.causes[1].Signature = domain.Digest([]byte("different trigger"))
	case "lost citation":
		v["locations"] = []any{"app/loans.py:41"}
	case "different line":
		s.causes[1].Location = "app/loans.py:40"
	case "same":
	default:
		t.Fatal("unknown case")
	}
	s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
	return s
}

func TestRelatedAssessmentRetainsBothFindings(t *testing.T) {
	for _, kind := range []string{"same", "no receipt", "different", "different line", "lost citation"} {
		t.Run(kind, func(t *testing.T) {
			r := openQuestion(t, kind).build(t)
			x := r.Analysis.Assessment
			const id = "problem_additional-loan"
			i := slices.IndexFunc(x.Cases, func(c AssessmentCase) bool { return c.FindingID == id })
			if i < 0 || len(x.Cases) != 4 || !unconfirmedProblem(r.finding(t, id)) || r.finding(t, "problem_loan-limit").Problem.Verdict != "reproduced" || len(x.Cases[0].Trials) != 1 {
				t.Fatal("changed or missing finding")
			}
			expected := ""
			if kind == "same" {
				expected = "problem_loan-limit"
			}
			if x.Cases[i].RelatedFindingID != expected {
				t.Fatalf("unexpected link: %+v", x.Cases[i])
			}
			for _, code := range []bool{true, false} {
				page := Project(r, code)
				if err := ValidateStored(page); err != nil {
					t.Fatal(err)
				}
				if page.Analysis.Assessment.Cases[i].RelatedFindingID != expected {
					t.Fatal("projection changed the link")
				}
				for _, level := range []string{DetailFull, DetailSummary} {
					html, err := RenderHTMLAt(page, "0", Korean, level)
					if err != nil {
						t.Fatal(err)
					}
					checkInPageLinks(t, html)
					md := string(RenderMarkdownAt(page, "0", Korean, level))
					checkTableWidths(t, md)
					if (strings.Contains(md, "같은 동작에서 확인") && strings.Contains(string(html), "같은 동작에서 확인")) != (kind == "same") {
						t.Fatalf("missing or unrelated link: %s code=%t", level, code)
					}
				}
			}
		})
	}
}

func TestRelatedAssessmentReadsTheSavedEvidenceKind(t *testing.T) {
	here := Location{Path: "lib/entry.txt", StartLine: 2, EndLine: 3, SnapshotID: "snapshot"}
	entry := Finding{ID: "pending", Disposition: "open", Problem: &FindingProblem{Verdict: VerdictUnconfirmed}, Locations: []Location{here}, Evidence: []Evidence{{Kind: "code", Location: &here}}}
	other := Finding{ID: "observed", Disposition: "open", Problem: &FindingProblem{Verdict: VerdictReproduced}, Locations: []Location{here}, Evidence: []Evidence{{Kind: "code", Location: &here}}}
	if !relatedAssessment(entry, other) {
		t.Fatal("reclassified historical evidence")
	}
	other.Evidence[0].Kind = "document"
	if relatedAssessment(entry, other) {
		t.Fatal("document evidence treated as implementation")
	}
}

func TestRelatedAssessmentRejectsInvalidLinks(t *testing.T) {
	for _, kind := range []string{"revision", "other line", "unknown", "self", "confirmed", "second question"} {
		t.Run(kind, func(t *testing.T) {
			r := openQuestion(t, "same").build(t)
			cases := r.Analysis.Assessment.Cases
			for i, c := range cases {
				if c.FindingID == "problem_additional-loan" {
					switch kind {
					case "revision":
						r.Builder.Version = "48"
					case "other line":
						cases[i].RelatedFindingID = "problem_extend-closed"
					case "unknown":
						cases[i].RelatedFindingID = "problem_missing"
					case "self":
						cases[i].RelatedFindingID = c.FindingID
					case "confirmed":
						cases[0].RelatedFindingID = c.FindingID
					case "second question":
						cases[2].RelatedFindingID = "problem_loan-limit"
					}
				}
			}
			if err := ValidateStored(r); err == nil {
				t.Fatal("unexpected link accepted")
			}
		})
	}
}

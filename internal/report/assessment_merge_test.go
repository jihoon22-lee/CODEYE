package report

import (
	"maps"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestPostQAComparisonLinksNewEvidenceWithoutChangingTheVerdict(t *testing.T) {
	for _, mode := range []string{"accepted", "different", "missing", "disputed", "changed-file"} {
		t.Run(mode, func(t *testing.T) {
			s := assessmentRun(t)
			const alias = "qa-borrow-limit"
			p := maps.Clone(s.entry(t, "code_review", "problems", "id", "loan-limit"))
			p["id"], p["title"], p["severity"] = alias, "도서 대출 화면에서 한도를 넘을 수 있음", "medium"
			delete(p, "checklist_id")
			s.set("app", "problems", []any{p})
			v := maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", "loan-limit"))
			v["problem_id"], v["verdict"] = alias, "confirmed_by_code"
			delete(v, "evidence")
			if mode == "disputed" {
				v["verdict"] = "unconfirmed"
			}
			if mode == "changed-file" {
				v["locations"] = []any{"app/sync.py:18"}
			}
			s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
			setup := s.amend
			s.amend = func(d *stagedoc.Document) {
				setup(d)
				if d.Stage != "recheck" {
					return
				}
				for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
					if role == stagedoc.ByEffect && mode == "missing" {
						continue
					}
					c := d.Conversations[0]
					c.Number, c.Role, c.WorkKey = len(d.Conversations)+1, role, "recheck."+role+".4"
					c.Share = []string{"loan-limit", alias}
					c.Equivalence = &stagedoc.Equivalence{Groups: [][]string{c.Share}}
					if mode == "different" && role == stagedoc.ByRemedy {
						c.Equivalence.Groups = [][]string{}
					}
					d.Conversations = append(d.Conversations, c)
				}
			}
			r := s.build(t)
			x := r.Analysis.Assessment
			found := r.finding(t, "problem_loan-limit")
			if found.Problem.Verdict != "reproduced" || !slices.Contains(found.Problem.Commands, "C2") || len(x.Cases[0].Trials) != 1 {
				t.Fatal("trial no longer has command evidence")
			}
			combined := mode == "accepted"
			if (len(x.Cases) == 3) != combined || slices.Contains(r.Analysis.Results.Error.FindingIDs, "problem_"+alias) == combined {
				t.Fatalf("unexpected grouping %v", r.Analysis.Results.Error.FindingIDs)
			}
			for _, code := range []bool{true, false} {
				if err := ValidateStored(Project(r, code)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAgreedFindingsKeepAllReferencesAfterQA(t *testing.T) {
	for _, kind := range []string{"same", "split", "missing", "new-place", "unconfirmed"} {
		t.Run(kind, func(t *testing.T) {
			s := assessmentRun(t)
			const alias = "also-limit"
			a := maps.Clone(s.entry(t, "code_review", "problems", "id", "loan-limit"))
			a["id"], a["title"], a["severity"] = alias, "대출 가능 권수 초과", "medium"
			delete(a, "checklist_id")
			s.set("structure", "problems", []any{a})
			v := maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", "loan-limit"))
			v["problem_id"], v["verdict"], v["occurs"] = alias, "confirmed_by_code", "sometimes"
			delete(v, "evidence")
			if kind == "new-place" {
				v["locations"] = []any{"app/loans.py:46"}
			}
			if kind == "unconfirmed" {
				v["verdict"] = "unconfirmed"
			}
			s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
			s.amendJudgment = func(d *stagedoc.Document) {
				for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
					if kind == "missing" && role == stagedoc.ByEffect {
						continue
					}
					c := d.Conversations[0]
					c.Number, c.Role, c.WorkKey = len(d.Conversations)+1, role, "recheck."+role+".1"
					c.Share = []string{alias, "loan-limit"}
					c.Equivalence = &stagedoc.Equivalence{Groups: [][]string{c.Share}}
					if kind == "split" && role == stagedoc.ByRemedy {
						c.Equivalence.Groups = [][]string{}
					}
					d.Conversations = append(d.Conversations, c)
				}
			}
			r := s.build(t)
			x := r.Analysis.Assessment
			f := r.finding(t, "problem_loan-limit")
			if f.Severity != "critical" || f.Problem.Verdict != "reproduced" || !slices.Contains(f.Problem.Commands, "C2") || !slices.Contains(f.Problem.Commands, "C3") {
				t.Fatal("lost severity or observed commands")
			}
			merged := kind == "same"
			if slices.Contains(r.Analysis.Results.Error.FindingIDs, "problem_"+alias) == merged || (len(x.Cases) == 3) != merged {
				t.Errorf("cards %d", len(x.Cases))
			}
			if merged && (x.Editing != "complete" || len(x.Cases[0].Trials) != 1 || !slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.JSONPointer != nil && *e.JSONPointer == "/result/problems/0" })) {
				t.Error("missing original source or trial")
			}
			for _, code := range []bool{false, true} {
				if err := ValidateStored(Project(r, code)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

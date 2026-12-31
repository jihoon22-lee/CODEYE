package report

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestFirstReproductionJoinsOnlyAfterDirectQAAgreement(t *testing.T) {
	for _, mode := range []string{"agreed", "independent", "missing", "only-code", "split"} {
		t.Run(mode, func(t *testing.T) {
			s := assessmentRun(t)
			const original, deferred, fresh = "limit-rule", "loan-limit", "limit-at-desk"
			for _, item := range []struct{ stage, id string }{{"structure", original}, {"test", fresh}} {
				p := maps.Clone(s.entry(t, "code_review", "problems", "id", deferred))
				p["id"], p["severity"] = item.id, "medium"
				delete(p, "checklist_id")
				s.set(item.stage, "problems", []any{p})
				v := maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", deferred))
				v["problem_id"] = item.id
				if item.id == original || mode == "only-code" {
					v["verdict"] = "confirmed_by_code"
					delete(v, "evidence")
				} else {
					v["evidence"] = []any{"C4", "C5"}
				}
				s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
			}
			for i, id := range []string{"C4", "C5"} {
				cmd := s.commands[i+1]
				cmd.ID = id
				s.commands = append(s.commands, cmd)
			}
			s.amendJudgment = func(d *stagedoc.Document) {
				if mode == "missing" {
					return
				}
				d.Conversations[0].Share = []string{original, deferred}
				status := "unconfirmed"
				if mode == "independent" {
					status = "confirmed_by_code"
				}
				d.Result, _ = json.Marshal(map[string]any{"status": "done", "verdicts": []any{
					map[string]string{"problem_id": original, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "한도 초과 신청을 받습니다."},
					map[string]string{"problem_id": deferred, "verdict": status, "occurs": "usual", "reason": "한도에 걸친 신청을 대조합니다."},
				}})
			}
			setup := s.amend
			s.amend = func(d *stagedoc.Document) {
				setup(d)
				switch d.Stage {
				case "test":
					c := &d.Conversations[0]
					extra := c.Trials[0]
					extra.ProblemID, extra.Normal, extra.Experiment = fresh, "C4", "C5"
					c.Trials = append(c.Trials, extra)
				case "recheck":
					for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
						c := d.Conversations[0]
						c.Number, c.Role, c.WorkKey = len(d.Conversations)+1, role, "recheck."+role+".1"
						c.Share = []string{original, deferred, fresh}
						c.Equivalence = &stagedoc.Equivalence{Groups: [][]string{c.Share}}
						if mode == "split" && role == stagedoc.ByRemedy {
							c.Equivalence.Groups = [][]string{}
						}
						d.Conversations = append(d.Conversations, c)
					}
				}
			}
			r := s.build(t)
			x := r.Analysis.Assessment
			f := r.finding(t, "problem_"+deferred)
			if mode == "agreed" {
				if len(x.Cases) != 3 || len(x.Cases[0].Trials) != 2 || f.Problem.Verdict != "reproduced" || f.Severity != "critical" {
					t.Fatalf("expected one reproduced case with both trials, got %d cases and %d trials", len(x.Cases), len(x.Cases[0].Trials))
				}
				for _, command := range []string{"C2", "C3", "C4", "C5"} {
					if !slices.Contains(f.Problem.Commands, command) {
						t.Errorf("lost command %s", command)
					}
				}
			} else if len(x.Cases) != 5 {
				t.Errorf("joined claims without sufficient evidence: %d cases", len(x.Cases))
			}
			for _, code := range []bool{false, true} {
				if err := ValidateStored(Project(r, code)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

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

func TestAgreedSuggestionContributesEvidenceToOneError(t *testing.T) {
	for _, mode := range []string{"agreed", "differentImpact", "missingCause", "rejected", "unconfirmed"} {
		t.Run(mode, func(t *testing.T) {
			s := assessmentRun(t)
			const issue, alias = "extend-closed", "check-before-extension"
			p := maps.Clone(s.entry(t, "code_review", "problems", "id", issue))
			p["id"], p["result_item"], p["title"] = alias, ItemImprovement, "연장 전 상태 확인"
			delete(p, "checklist_id")
			s.set("structure", "problems", []any{p})
			v := maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", issue))
			v["problem_id"] = alias
			switch mode {
			case "differentImpact":
				v["user_harm"] = "표시하는 기한을 잘못 읽는다"
			case "unconfirmed":
				v["verdict"] = "unconfirmed"
			}
			s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
			s.amendJudgment = func(d *stagedoc.Document) {
				ids := []string{alias, issue}
				first := &d.Conversations[0]
				first.Share = ids
				if mode != "missingCause" {
					for _, id := range ids {
						first.Causes = append(first.Causes, stagedoc.Cause{ProblemID: id, Location: "app/loans.py:56", Signature: strings.Repeat("a", 64)})
					}
				}
				for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
					c := *first
					c.Number, c.Role, c.WorkKey = len(d.Conversations)+1, role, "recheck."+role+".1"
					c.Causes = nil
					c.Equivalence = &stagedoc.Equivalence{Groups: [][]string{ids}}
					if role == stagedoc.ByRemedy && mode == "rejected" {
						c.Equivalence.Groups = [][]string{}
					}
					d.Conversations = append(d.Conversations, c)
				}
			}
			r := s.build(t)
			merged := mode == "agreed"
			if (len(r.Analysis.Assessment.Cases) == 3) != merged || slices.Contains(r.Analysis.Results.Improvement.FindingIDs, "problem_"+alias) == merged {
				t.Fatalf("unexpected result categories: %v", r.Analysis.Results.Improvement.FindingIDs)
			}
			err := r.finding(t, "problem_"+issue)
			if err.Problem.ResultItem != ItemError || err.Problem.Verdict != "confirmed_by_code" || err.Severity != "high" {
				t.Fatal("changed the confirmed error")
			}
			if merged && len(err.Claims[0].EvidenceIDs) < 2 {
				t.Fatal("missing the second source record")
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

func TestReconfirmedEvidenceLeavesUnresolvedQuestionVisible(t *testing.T) {
	for _, kind := range []string{"reproduced", "unchanged", "no-second-match", "changed-decision"} {
		t.Run(kind, func(t *testing.T) { checkRemainingEvidence(t, kind) })
	}
}

func checkRemainingEvidence(t *testing.T, kind string) {
	s := assessmentRun(t)
	const hold = "unverified-limit"
	const observed = "limit-observed"
	confirmed := []string{"counter-limit", "display-limit"}
	first := append(slices.Clone(confirmed), hold)
	final := confirmed
	all := first
	if kind == "reproduced" {
		final = append(slices.Clone(confirmed), observed)
		all = append(slices.Clone(first), observed)
	}
	var prior []any
	for _, id := range all {
		stage := "structure"
		p := maps.Clone(s.entry(t, "code_review", "problems", "id", "loan-limit"))
		v := maps.Clone(s.entry(t, "recheck", "verdicts", "problem_id", "loan-limit"))
		p["id"], v["problem_id"] = id, id
		delete(p, "checklist_id")
		if id == observed {
			stage = "test"
			v["evidence"] = []any{"C4", "C5"}
		} else {
			p["severity"] = "medium"
			v["verdict"] = "confirmed_by_code"
			delete(v, "evidence")
			prior = append(prior, maps.Clone(v))
			if kind == "changed-decision" && id == confirmed[1] {
				v["reason"] = "다시 확인한 처리 조건이 다릅니다."
			}
			if id == hold {
				v["verdict"], v["reason"] = "unconfirmed", "다른 입력 조건을 대조하지 못했습니다."
				delete(v, "broken_promise")
				delete(v, "user_harm")
			}
		}
		s.set(stage, "problems", append(s.list(stage, "problems"), p))
		s.set("recheck", "verdicts", append(s.list("recheck", "verdicts"), v))
	}
	if kind == "reproduced" {
		for i, id := range []string{"C4", "C5"} {
			cmd := s.commands[i+1]
			cmd.ID = id
			s.commands = append(s.commands, cmd)
		}
	}
	agree := func(d *stagedoc.Document, ids []string) {
		for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
			c := d.Conversations[0]
			c.Number, c.Role, c.WorkKey = len(d.Conversations)+1, role, "recheck."+role+".1"
			c.Share = ids
			c.Equivalence = &stagedoc.Equivalence{Groups: [][]string{ids}}
			d.Conversations = append(d.Conversations, c)
		}
	}
	s.amendJudgment = func(d *stagedoc.Document) {
		d.Conversations[0].Share = first
		d.Result, _ = json.Marshal(map[string]any{"status": "done", "verdicts": prior})
		agree(d, first)
	}
	setup := s.amend
	s.amend = func(d *stagedoc.Document) {
		setup(d)
		switch d.Stage {
		case "test":
			if kind != "reproduced" {
				return
			}
			c := &d.Conversations[0]
			extra := c.Trials[0]
			extra.ProblemID, extra.Normal, extra.Experiment = observed, "C4", "C5"
			c.Trials = append(c.Trials, extra)
		case "recheck":
			if kind != "no-second-match" {
				agree(d, final)
			}
		}
	}
	r := s.build(t)
	merged := kind == "reproduced" || kind == "unchanged"
	want := 6
	if merged {
		want = 5
	}
	if got := len(r.Analysis.Assessment.Cases); got != want {
		t.Fatalf("got %d cases, want %d", got, want)
	}
	question := r.finding(t, "problem_"+hold)
	if question.Problem.Verdict != "unconfirmed" || len(question.Problem.Commands) != 0 || !strings.Contains(question.Problem.VerdictReason, "입력 조건") {
		t.Fatal("lost the unanswered question")
	}
	if kind == "reproduced" {
		issue := r.finding(t, "problem_"+observed)
		if issue.Problem.Verdict != "reproduced" || !slices.Contains(issue.Problem.Commands, "C4") || !slices.Contains(issue.Problem.Commands, "C5") {
			t.Fatal("lost paired execution")
		}
		for _, id := range confirmed {
			if slices.Contains(r.Analysis.Results.Error.FindingIDs, "problem_"+id) {
				t.Fatalf("duplicate %s", id)
			}
		}
	} else {
		issue := r.finding(t, "problem_"+confirmed[0])
		if issue.Problem.Verdict != "confirmed_by_code" || len(issue.Problem.Commands) > 0 || (merged && len(issue.Claims[0].EvidenceIDs) < 2) {
			t.Fatal("changed code verdict, invented a reproduction or lost a record")
		}
		if slices.Contains(r.Analysis.Results.Error.FindingIDs, "problem_"+confirmed[1]) == merged {
			t.Fatal("lost a distinct finding or repeated an agreed one")
		}
	}
	for _, code := range []bool{false, true} {
		if err := ValidateStored(Project(r, code)); err != nil {
			t.Fatal(err)
		}
	}
}

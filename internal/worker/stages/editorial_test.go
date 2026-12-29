package stages

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func editorialCases(r *rig, count int) *attempt {
	a := initialCases(r)
	var ps, vs []guide.Entry
	for i := range count {
		id := fmt.Sprintf("case-%d", i)
		p := problem(id, "error", "high", object{"locations": []any{"app/main.py:4"}})
		ps = append(ps, guide.Entry(p))
		vs = append(vs, guide.Entry{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "수량을 검사하기 전에 계산한다", "user_harm": "재고가 늘어난다", "broken_promise": "음수는 처리하지 않는다", "locations": []any{"app/main.py:4"}})
	}
	a.before.Stages["code_review"].Lists["problems"] = ps
	a.before.Stages["recheck"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"verdicts": vs}}
	return a
}

func inventoryNote(id string) object {
	return object{"problem_id": id, "source": "app/main.py:4", "topic": "주문 수량", "heading": "음수로 주문하면 재고가 늘어납니다", "impact": "주문 가능한 수량이 부정확해집니다.", "cause": "주문 수량을 검사하기 전에 재고를 계산합니다.", "action": "계산 전에 음수 주문을 거절해 주세요.", "verify": "음수로 다시 주문한 뒤 재고가 같은지 확인하세요."}
}

func inventoryLead(ids []string) object {
	if len(ids) == 0 {
		ids = []string{}
	}
	return object{"heading": "주문 전 수량 검사를 확인해 주세요", "body": "주문 뒤 재고의 변화와 함께 확인할 범위를 정리했습니다.", "subjects": ids}
}

func TestEditorialScopeAndEvidence(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		tools := c.tools()
		slices.Sort(tools)
		if !slices.Equal(tools, []string{"finish", "record", "records"}) {
			t.Errorf("editor tools %v", tools)
		}
		ids := c.share()
		if len(ids) != 1 || ids[0] != "case-0" {
			t.Errorf("editor received %q", ids)
			return c.finish("not_done", "자료가 없다", "기록을 확인한다")
		}
		refuse := func(list string, o object) {
			t.Helper()
			if _, failed := c.try("record", object{"list": list, "entry": o}); !failed {
				t.Errorf("accepted unexpected %q %v", list, o)
			}
		}
		for _, extra := range []object{{"severity": "low"}, {"verdict": "wrong"}, {"priority": "first"}, {"impact": "전부 통과했습니다"}, {"heading": "재현됐습니다"}, {"action": "세부 사항 2건"}, {"source": "app/main.py:5"}, {"problem_id": "absent"}} {
			n := inventoryNote(ids[0])
			maps.Copy(n, extra)
			refuse("notes", n)
		}
		refuse("lead", inventoryLead([]string{"case-1"}))
		refuse("priorities", object{"problem_id": ids[0]})
		c.record("lead", inventoryLead(ids))
		if msg, failed := c.try("finish", object{"status": "done"}); !failed || !strings.Contains(msg, ids[0]) {
			t.Errorf("no targeted reminder %q", msg)
		}
		c.record("notes", inventoryNote(ids[0]))
		revised := inventoryNote(ids[0])
		revised["topic"] = "주문"
		c.record("notes", revised)
		return c.finish("done", "", "")
	})
	j := r.peer()
	a := editorialCases(r, 3)
	vs := a.before.Stages["recheck"].Lists["verdicts"]
	vs[1]["verdict"] = "unconfirmed"
	vs[2]["verdict"] = "wrong"
	key, _ := a.work.prepare(a.guide.Stage("recheck"), "verdict")
	a.work.done("recheck", key)
	r.run(stageTask("summary"))
	d := r.docs["summary"]
	if len(j.work) != 1 || j.work[0].Resource != "read" || !slices.Contains(j.work[0].Predecessors, "recheck.verdict.1") || len(d.Conversations) != 1 {
		t.Fatalf("dependencies %+v, got %d conversations", j.work, len(d.Conversations))
	}
	c := d.Conversations[0]
	if c.Editorial == nil || c.Editorial.Lead == nil || len(c.Editorial.Notes) != 1 || c.Editorial.Notes[0].Topic != "주문" || c.Records != 2 || r.parts["summary"].Status != "done" || len(r.parts["summary"].Lists["priorities"]) > 0 {
		t.Fatalf("editorial submission %+v", c.Editorial)
	}
}

func TestWriterAssignmentsAndReceipt(t *testing.T) {
	for _, lost := range []string{"", "editor", "writer"} {
		t.Run("receipt_"+lost, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				ids := c.share()
				chief := strings.Contains(c.texts[0], "총괄 편집")
				if chief {
					c.record("lead", inventoryLead(ids))
					if lost != "writer" {
						if strings.Contains(c.texts[0], "상세 원고 형식") {
							t.Error("chief asked to write the finished details again")
						}
						if msg, failed := c.try("record", object{"list": "notes", "entry": inventoryNote(ids[0])}); !failed || !strings.Contains(msg, "lead") {
							t.Errorf("duplicate writing %q", msg)
						}
						return c.finish("done", "", "")
					}
					return c.finish("partial", "상세 내용 일부는 확인하지 못했다", "")
				}
				if _, failed := c.try("record", object{"list": "lead", "entry": inventoryLead(ids)}); !failed {
					t.Error("writer signed the lead")
				}
				for _, id := range ids {
					c.record("notes", inventoryNote(id))
				}
				return c.finish("done", "", "")
			})
			j := r.peer()
			j.decline = lost
			a := editorialCases(r, 18)
			if writerCount(a.articles()) != 2 {
				t.Fatal("expected two writers")
			}
			r.run(stageTask("summary"))
			if len(j.work) < 3 || j.work[len(j.work)-1].Role != "editor" {
				t.Fatalf("order %+v", j.work)
			}
			if lost == "" {
				for _, w := range j.work[:len(j.work)-1] {
					if w.Role != "writer" || !slices.Contains(j.work[len(j.work)-1].Predecessors, w.Key) {
						t.Fatal("writer dependency missing")
					}
				}
			}
			got := map[string]bool{}
			leads := 0
			for _, c := range r.docs["summary"].Conversations {
				if c.Editorial == nil {
					continue
				}
				if c.Editorial.Lead != nil {
					leads++
				}
				for _, n := range c.Editorial.Notes {
					if got[n.ProblemID] {
						t.Error("duplicate note", n.ProblemID)
					}
					got[n.ProblemID] = true
				}
			}
			if (leads == 1) != (lost != "editor") || (len(got) == 18) != (lost != "writer") || (r.parts["summary"].Status == "done") != (lost == "") {
				t.Errorf("lost %s: %d leads %d notes status %s", lost, leads, len(got), r.parts["summary"].Status)
			}
		})
	}
}

func TestLeadGetsActualScopeWithoutAnUnconfirmedConclusion(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		text := c.texts[0]
		for _, s := range []string{"월별 집계와 조회", "다시 열어 조회한다"} {
			if strings.Count(text, s) != 1 {
				t.Errorf("expected one mention of %q", s)
			}
		}
		for _, s := range []string{"앱이 항상 실패한다", "비공개 경로", "사용하지 않은 대안", "완료한 검사의 조치"} {
			if strings.Contains(text, s) {
				t.Errorf("shared unrelated text %q", s)
			}
		}
		if !strings.Contains(text, "연결할 문제 목록 · []") || strings.Contains(text, "case-0") {
			t.Error("unexpected issue given to editor")
		}
		c.record("lead", inventoryLead(nil))
		return c.finish("done", "", "")
	})
	r.peer()
	a := editorialCases(r, 1)
	a.before.Stages["recheck"].Lists["verdicts"][0]["verdict"] = "unconfirmed"
	a.before.Stages["code_review"].Lists["problems"][0]["title"] = "앱이 항상 실패한다"
	a.before.Stages["environment"] = &guide.StageResult{Status: guide.StatusPartial, Lists: map[string][]guide.Entry{"components": {
		{"role": "월별 집계와 조회", "path": "비공개 경로"}, {"role": "월별 집계와 조회"},
	}}}
	a.before.Stages["structure"] = &guide.StageResult{Status: guide.StatusDone, Lists: map[string][]guide.Entry{"modules": {{"role": "사용하지 않은 대안"}}}}
	a.before.Stages["build"] = &guide.StageResult{Status: guide.StatusDone, Unblock: "완료한 검사의 조치"}
	a.before.Stages["app"] = &guide.StageResult{Status: guide.StatusPartial, Unblock: "다시 열어 조회한다"}
	r.run(stageTask("summary"))
	if d := r.docs["summary"]; len(d.Conversations) != 1 || d.Conversations[0].Editorial == nil {
		t.Fatal("lead not written")
	}
}

func TestUnobservedComponentIsNotAnEditorialSource(t *testing.T) {
	area := strings.Repeat("가", 500)
	before := &guide.Result{Stages: map[string]*guide.StageResult{
		"environment": {Status: guide.StatusNotDone, Lists: map[string][]guide.Entry{"components": {{"role": "미완료 기록"}}}},
		"structure":   {Status: guide.StatusDone, Lists: map[string][]guide.Entry{"modules": {{"role": area}}}},
	}}
	var f facts
	editorialScope(&f, before)
	text := factsText(f, minFactBytes)
	if !strings.Contains(text, "가가가") || strings.Contains(text, area) || strings.Contains(text, "미완료 기록") {
		t.Error(text)
	}
}

func TestPublicationWithoutCasesAndWithoutAnEditor(t *testing.T) {
	for _, decline := range []string{"", "editor"} {
		r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
			c.record("lead", inventoryLead(nil))
			return c.finish("done", "", "")
		})
		j := r.peer()
		j.decline = decline
		editorialCases(r, 0)
		r.run(stageTask("summary"))
		p := r.parts["summary"]
		if len(j.work) != 1 || (len(p.Lists["texts"]) == 1) != (decline == "") || (p.Status == "not_done") != (decline != "") {
			t.Errorf("editor=%s: %+v", decline, p)
		}
	}
}

func TestEditorialGroupingRequiresDoubleCitations(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	c := stagedoc.Cause{ProblemID: "case-0", Location: "app/main.py:4", Signature: strings.Repeat("a", 64)}
	other := c
	other.ProblemID = "case-1"
	w := stagedoc.Conversation{Role: "verdict", Finish: &stagedoc.Finish{Status: "done"}, Causes: []stagedoc.Cause{c, other}}
	a.initial = &assessment{causes: stagedoc.AcceptedCauses([]stagedoc.Conversation{w})}
	if len(a.articles()) != 2 {
		t.Fatal("same cause handed to two writers")
	}
	other.Signature = strings.Repeat("b", 64)
	second := w
	second.Causes = []stagedoc.Cause{other}
	a.initial.causes = stagedoc.AcceptedCauses([]stagedoc.Conversation{w, second})
	if len(a.articles()) != 3 {
		t.Fatal("disagreement lost")
	}
	a.initial.causes = stagedoc.AcceptedCauses([]stagedoc.Conversation{w})
	a.before.Stages["recheck"].Lists["verdicts"][1]["locations"] = []any{"app/main.py:3"}
	if len(a.articles()) != 3 {
		t.Fatal("different location collapsed")
	}
}

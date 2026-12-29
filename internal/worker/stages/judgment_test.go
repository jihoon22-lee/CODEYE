package stages

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func initialCases(r *rig) *attempt {
	a := r.h.attempt(r.job)
	var l []guide.Entry
	for i := range 3 {
		p := problem(fmt.Sprintf("case-%d", i), "error", "high", object{"locations": []any{"app/main.py:4"}})
		l = append(l, guide.Entry(p))
	}
	a.before.Stages["code_review"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"problems": l}}
	return a
}

func TestJudgmentConsidersRelatedClaimsTogether(t *testing.T) {
	var items []guide.Entry
	for i, at := range []string{"a.py:2-4", "b.py:5-7", "c.py:10", "b.py:7-9", "a.py:3", "c.py:4-9", "other/c.py:10"} {
		items = append(items, guide.Entry{"id": fmt.Sprint(i), "locations": []any{at}})
	}
	for _, maxBatch := range []int{1, 2, 3, 4} {
		before := inputHash(items)
		groups := judgmentBatches(items, maxBatch)
		seen := map[string]int{}
		for i, rows := range groups {
			if len(rows) == 0 || len(rows) > maxBatch {
				t.Fatalf("size %d with cap %d", len(rows), maxBatch)
			}
			for _, r := range rows {
				if seen[r.Str("id")] != 0 {
					t.Fatal("duplicate assignment")
				}
				seen[r.Str("id")] = i + 1
			}
		}
		if len(seen) != len(items) || before != inputHash(items) || seen["0"] != 1 {
			t.Fatal("input changed or incomplete scope")
		}
		if maxBatch > 1 && (seen["0"] != seen["4"] || seen["1"] != seen["3"]) {
			t.Fatalf("split related claims: %+v", seen)
		}
	}
	if nearby(items[2], items[5]) || nearby(items[2], items[6]) {
		t.Fatal("adjacent lines or names in different directories treated as overlapping")
	}
}

func TestJudgmentIndependentlyChecksEveryExclusionInABatch(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
		if len(c.share()) > 1 && !strings.Contains(c.texts[0], "case-0 / case-2") {
			t.Error("overlap not signaled to judge")
		}
		for _, id := range c.share() {
			v := object{"problem_id": id, "verdict": "wrong", "occurs": "none", "reason": "다른 파일에서 변경 전에 거절한다", "locations": []string{"app/main.py:4"}}
			if id == "case-1" {
				v = object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "수량 계산이 검사보다 먼저다", "broken_promise": "수량이 늘지 않는다", "user_harm": "수량 증가", "locations": []string{"app/main.py:4"}}
				c.use("record", object{"list": "verdicts", "entry": v, "common_cause": object{"location": "app/main.py:4", "cause": "수량 검사 순서", "trigger": "음수 수량 처리", "effect": "수량이 증가함"}})
				continue
			}
			args := reviewRecord(c, v)
			if comparison, ok := args["comparison"].(object); ok && id == "case-2" {
				comparison["condition"] = "양수 수량 처리"
				if _, refused := c.try("record", args); !refused {
					t.Error("opposite condition accepted")
				}
				c.record("verdicts", object{"problem_id": id, "verdict": "unconfirmed", "occurs": "usual", "reason": "다른 입력만 확인했다"})
				continue
			}
			c.use("record", args)
		}
		return c.finish("done", "", "")
	})
	j := r.peer()
	initialCases(r)
	r.run(stageTask("recheck"))
	if len(j.work) != 3 || j.work[0].Role != "verdict" || j.work[1].Role != "verify" || j.work[2].Role != "verify" {
		t.Fatalf("wrong assignments: %+v", j.work)
	}
	for _, w := range j.work[1:] {
		if !slices.Contains(w.Predecessors, j.work[0].Key) {
			t.Error("verified a pending proposal")
		}
	}
	cases := map[string]string{}
	for _, v := range r.parts["recheck"].Lists["verdicts"] {
		cases[v["problem_id"].(string)] = v["verdict"].(string)
	}
	if cases["case-0"] != "wrong" || cases["case-1"] != "confirmed_by_code" || cases["case-2"] != "unconfirmed" {
		t.Fatal(cases)
	}
	if len(r.docs["recheck"].Conversations[0].Causes) != 1 {
		t.Error("the inspected cause was lost")
	}
}

func TestMissingReceiptDoesNotRemoveEarlierDecisions(t *testing.T) {
	r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
		message := "최초 제출 " + c.share()[0]
		if strings.Contains(c.texts[0], "이견과 영향 재검토") {
			message = "다시 확인한 근거 " + c.share()[0]
		}
		c.record("verdicts", object{"problem_id": c.share()[0], "verdict": "unconfirmed", "occurs": "rare", "reason": message})
		return c.finish("done", "", "")
	})
	r.peer()
	take := r.job.TakeWork
	r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
		submit, err := take(ctx, w)
		if w.Role == "verdict" && strings.HasSuffix(w.Key, ".2") {
			return func(status, digest string) error { return domain.ErrUnavailable }, nil
		}
		return submit, err
	}
	initialCases(r)
	r.run(stageTask("recheck"))
	v := map[string]string{}
	for _, row := range r.parts["recheck"].Lists["verdicts"] {
		v[row["problem_id"].(string)] = row["reason"].(string)
	}
	if len(v) != 3 || !strings.Contains(v["case-0"], "최초 제출 case-0") || !strings.Contains(v["case-2"], "최초 제출 case-2") || strings.Contains(v["case-1"], "최초 제출 case-1") || !strings.Contains(v["case-1"], "다시 확인한 근거 case-1") {
		t.Fatal(v)
	}
	if r.parts["recheck"].Status == "done" {
		t.Fatal("lost batch disappeared from coverage")
	}
}

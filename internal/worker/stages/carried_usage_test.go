package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// A caller that prevents the original condition can overturn a storage-only
// reading, whether this is the first report of the issue or a later attempt.
func TestUsageReviewIncludesUnresolvedCarriedErrors(t *testing.T) {
	for _, variant := range []string{"new", "earlier", "unresolved", "proved", "lost"} {
		t.Run(variant, func(t *testing.T) {
			review := func(c *chat) opencode.Reply {
				check := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
				for _, id := range c.share() {
					if id != "order-id" {
						t.Errorf("unexpected claim %s", id)
					}
					entry := object{"problem_id": id, "verdict": "confirmed_by_code", "reason": "저장 단계에서 검사하지 않는다", "locations": []string{"app/main.py:4"}, "broken_promise": "수량 확인", "user_harm": "수량 증가", "occurs": "usual"}
					if check {
						if strings.Contains(c.texts[0], "저장 단계에서 검사하지 않는다") {
							t.Error("previous reader's conclusion disclosed")
						}
						entry["locations"] = []string{"app/main.py:1", "app/main.py:2", "app/main.py:1-4"}
						if variant == "proved" || variant == "lost" {
							entry["reason"] = "입력 화면에서 이 조건이 발생한다"
							c.use("record", supportedUse(entry))
							continue
						}
						entry["verdict"] = "unconfirmed"
						entry["reason"] = "실제 호출 경로를 찾지 못했다"
						delete(entry, "broken_promise")
						delete(entry, "user_harm")
					}
					c.record("verdicts", entry)
				}
				return c.finish("done", "", "")
			}
			p := leftover("order-id", "error", "high", standsAt("app/main.py:4"), nil)
			var r *rig
			if variant == "new" {
				r = newRig(t, testBase(), Limits{}, review)
			} else {
				if variant == "unresolved" {
					p = leftover("order-id", "error", "high", standsAt("app/main.py:4"), map[string]any{"verdict": guide.VerdictUnconfirmed, "reason": "확인 전"})
				}
				r = carriedOn(t, []checklist.Problem{p}, linked(nil), review)
			}
			orderProject(r)
			calls := r.peer()
			if variant == "lost" {
				calls.decline = "usage"
			}
			a := r.h.attempt(r.job)
			usageEntry(a)
			if variant == "new" {
				r.given("code_review", guide.StatusDone, "", "", map[string][]object{"problems": {object(p.Entry)}})
			}
			r.run(preliminary())
			decisions := a.initial.first.lists[listVerdicts]
			if len(calls.work) != 2 || calls.work[1].Role != "usage" || !slices.Contains(calls.work[1].Predecessors, calls.work[0].Key) {
				t.Fatalf("missing independent review: %d grants, %d decisions", len(calls.work), len(decisions))
			}
			want := guide.VerdictUnconfirmed
			if variant == "proved" {
				want = guide.VerdictByCode
			}
			if len(decisions) != 1 || decisions[0].Str("problem_id") != "order-id" || decisions[0].Str("verdict") != want || !strings.Contains(decisions[0].Str("reason"), "저장 단계") {
				t.Errorf("unexpected verdict: %v", decisions)
			}
		})
	}
}

// TC-1919: only the open part of the previous report enters the new
// judgment. Do not put a settled or user-hidden issue back on the queue.
func TestCarriedUsageReviewRespectsTheCurrentJudgmentScope(t *testing.T) {
	claim := func(id string) checklist.Problem {
		return leftover(id, "error", "high", standsAt("app/orders.py:4"), standsAt("app/orders.py:4"))
	}
	settled, changed, hidden := claim("settled"), claim("changed"), claim("hidden")
	changed.Changed = true
	hidden.Changed, hidden.Hidden = true, true
	r := carriedOn(t, []checklist.Problem{settled, changed, hidden}, linked(nil), nil)
	r.peer()
	a := r.h.attempt(r.job)
	usageEntry(a)
	initial := outcome{lists: map[string][]guide.Entry{}}
	for _, id := range []string{"settled", "changed", "hidden"} {
		initial.lists[listVerdicts] = append(initial.lists[listVerdicts], guide.Entry{
			"problem_id": id, "verdict": guide.VerdictByCode, "user_harm": "주문 수량이 달라진다",
		})
	}
	pending, cases := a.useCases(initial)
	if len(pending) != 1 || pending["changed"] != "changed" || len(cases) != 1 || cases[0].Str("id") != "changed" {
		t.Fatalf("unexpected usage review: %v", pending)
	}
	a.initial = a.assess(initial)
	if more, again := a.useCases(initial); len(more)+len(again) != 0 {
		t.Fatal("unchanged claim resubmitted after QA")
	}
}

package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func usageEntry(a *attempt) {
	a.before.Stages["environment"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"entry_points": {
		{"id": "order", "component_id": "sales", "location": "app/main.py:1", "note": "주문 등록"},
	}}}
}

func supportedUse(entry object) object {
	return object{"list": "verdicts", "entry": entry, "use": object{
		"condition": "ordinary", "basis": "caller", "location": "app/main.py:1", "quote": "line",
	}}
}

func TestUsePathRequiresIndependentEvidenceAndAcceptedReceipt(t *testing.T) {
	for _, variant := range []string{"complete", "lost", "partial"} {
		t.Run(variant, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				msg := c.texts[0]
				isCheck := strings.Contains(msg, "담당 질문 · 실제 사용 경로 대조")
				if isCheck {
					if !strings.Contains(msg, "주문 등록") || strings.Contains(msg, "처음의 비공개 판단") || slices.Contains(c.tools(), "run") {
						t.Error("unsupported prompt context or tool")
					}
					for _, verdict := range []string{"confirmed_by_code", "wrong", "fixed", "reproduced"} {
						if _, failed := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "case-0", "verdict": verdict, "reason": "읽기 전", "occurs": "usual", "locations": []string{"app/main.py:4"}}}); !failed {
							t.Errorf("accepted verdict before reading: %s", verdict)
						}
					}
				}
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
				for _, id := range c.share() {
					entry := object{"problem_id": id, "verdict": "confirmed_by_code", "reason": "처음의 비공개 판단", "locations": []string{"app/main.py:4"}, "broken_promise": "변경 전 확인", "user_harm": "수량 증가", "occurs": "usual"}
					if isCheck {
						entry["reason"] = "입력 화면에서 이 조건이 발생한다"
						entry["locations"] = []string{"app/main.py:1", "app/main.py:1-4"}
						if id == "case-1" {
							entry["reason"] = "사용자가 값을 넣으면 호출자가 먼저 거부한다"
							entry["verdict"] = "unconfirmed"
							delete(entry, "user_harm")
							delete(entry, "broken_promise")
						} else {
							for _, proof := range []object{nil, {"condition": "ordinary", "basis": "caller", "location": "app/main.py:1", "quote": "invented"}, {"condition": "ordinary", "basis": "contract", "location": "app/main.py:5", "quote": "line"}, {"condition": "exception", "basis": "entry", "location": "app/main.py:1", "quote": "line"}} {
								if _, blocked := c.try("record", object{"list": "verdicts", "entry": entry, "use": proof}); !blocked {
									t.Error("accepted unsupported use")
								}
							}
							c.use("record", supportedUse(entry))
							continue
						}
					}
					c.record("verdicts", entry)
				}
				if isCheck && variant == "partial" {
					return c.finish("partial", "호출을 확인하지 못했다", "")
				}
				return c.finish("done", "", "")
			})
			h := r.peer()
			if variant == "lost" {
				h.decline = "usage"
			}
			a := initialCases(r)
			usageEntry(a)
			r.run(preliminary())
			if len(h.work) != 2 || h.work[1].Role != "usage" || !slices.Contains(h.work[1].Predecessors, h.work[0].Key) || h.work[1].Resource != "read" {
				t.Fatalf("untracked or premature check: %+v", h.work)
			}
			if (a.initial.first.Status == guide.StatusDone) != (variant == "complete") {
				t.Errorf("wrong status %v", a.initial.first.Status)
			}
			r.run(stageTask("recheck"))
			final := r.parts["recheck"].Lists["verdicts"]
			if len(final) != 3 || len(h.work) != 2 {
				t.Fatal("unchanged results were reopened or lost")
			}
			for _, raw := range final {
				v := guide.Entry(raw)
				confirmed := variant == "complete" && v.Str("problem_id") != "case-1"
				if (v.Str("verdict") == guide.VerdictByCode) != confirmed || !strings.Contains(v.Str("reason"), "처음의 비공개 판단") {
					t.Errorf("unproved or missing finding: %v", v)
				}
				if variant == "complete" && !slices.Contains(v.Strs("locations"), "app/main.py:1-4") {
					t.Error("caller reference missing")
				}
				if !confirmed && (v.Str("verdict") != guide.VerdictUnconfirmed || v.Str("user_harm") != "") {
					t.Error("unsupported claim remained confirmed or was excluded")
				}
			}
		})
	}
}

func TestUsePathRequiresEvidenceAfterDirectInvocation(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := initialCases(r)
	usageEntry(a)
	decision := func(id, result string) guide.Entry {
		return guide.Entry{"problem_id": id, "verdict": result, "reason": "결과", "user_harm": "입력 유실", "locations": []any{"app/main.py:4"}}
	}
	initial := outcome{lists: map[string][]guide.Entry{listVerdicts: {decision("case-0", guide.VerdictUnconfirmed), decision("case-1", guide.VerdictByCode)}}}
	a.initial = a.assess(initial)
	post := outcome{lists: map[string][]guide.Entry{listVerdicts: {decision("case-0", guide.VerdictReproduced), decision("case-1", guide.VerdictReproduced), decision("case-2", guide.VerdictWrong)}}}
	pending, cases := a.useCases(post)
	if len(pending) != 1 || len(cases) != 1 || cases[0].Str("id") != "case-0" {
		t.Fatal("unsupported call promoted or earlier check repeated")
	}
	for _, v := range []guide.Entry{
		{"verdict": "wrong"}, {"verdict": "fixed"}, {"verdict": "reproduced"}, {"verdict": "confirmed_by_code", "locations": []any{"README.md:1"}},
		{"verdict": "unconfirmed", "severity": "low"}, {"verdict": "confirmed_by_code", "evidence": []any{"C1"}, "locations": []any{"app/main.py:4"}},
	} {
		if useDecision(v) {
			t.Errorf("overreaching review %v", v)
		}
	}
}

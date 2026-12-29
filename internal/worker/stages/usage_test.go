package stages

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func usageEntry(a *attempt) {
	a.before.Stages["environment"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"entry_points": {
		{"id": "order", "component_id": "sales", "location": "app/main.py:1", "note": "주문 등록"},
	}}}
}

func orderProject(r *rig) {
	files := maps.Clone(testProject)
	files["app/main.py"] = "# 주문 수량은 화면에서 입력한다. 재고 초과분은 저장할 수 없다.\n# 수량은 하나 이상이어야 한다.\n" + strings.Repeat("line\n", 38)
	r.project(files)
}

func supportedUse(entry object) object {
	return object{"list": "verdicts", "entry": entry, "use": object{
		"condition": "ordinary", "basis": "caller", "location": "app/main.py:1", "quote": "주문 수량은 화면에서 입력한다.",
		"rule_location": "app/main.py:2", "rule_quote": "수량은 하나 이상이어야 한다.",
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
						entry["locations"] = []string{"app/main.py:1", "app/main.py:2", "app/main.py:1-4"}
						if id == "case-1" {
							entry["reason"] = "사용자가 값을 넣으면 호출자가 먼저 거부한다"
							entry["verdict"] = "unconfirmed"
							delete(entry, "user_harm")
							delete(entry, "broken_promise")
						} else {
							for _, invalid := range []object{
								{"quote": "invented"}, {"basis": "contract", "location": "app/main.py:5", "quote": "line"},
								{"condition": "exception", "basis": "entry"}, {"rule_location": ""}, {"rule_quote": ""},
								{"rule_quote": "생성된 시험에만 있는 기대값"},
								{"rule_location": "app/main.py:1", "rule_quote": "화면에서 입력한다."},
								{"rule_location": "app/main.py:1", "rule_quote": "주문 수량은 화면에서 입력한다."},
							} {
								bad := supportedUse(entry)
								maps.Copy(bad["use"].(object), invalid)
								if _, blocked := c.try("record", bad); !blocked {
									t.Errorf("accepted unsupported use: %v", invalid)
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
			orderProject(r)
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

func TestUsageSeparatesTrialObservationFromExpectedBehavior(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	a := initialCases(r)
	usageEntry(a)
	st, ok := a.assignment(a.guide.Stage("recheck"), "usage")
	if !ok {
		t.Fatal("missing usage role")
	}
	item := a.before.List("code_review.problems")[0]
	item["impact"] = "앞선 검토자가 추정한 영향"
	in := promptInput{pack: a.guide, stage: st, before: a.before, share: guide.Share{st.Each[0]: {item}}, mask: func(s string) string { return s }}
	trial := stagedoc.Trial{ProblemID: "case-0", Condition: "구매 생성 제약", Control: "정상 구매 조건",
		Expected: "임의로 상정한 예외", ControlExpected: "가정한 대조값", Actual: "직접 호출 관측값", ControlActual: "기준 호출 관측값"}
	text, err := usagePrompt(in, []stagedoc.Trial{trial})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{trial.Actual, trial.ControlActual, trial.Control, trial.Condition, "## 지킬 것", "## 단계 끝내기", "사용 경로 대조"} {
		if !strings.Contains(text, value) {
			t.Errorf("missing measured condition %q", value)
		}
	}
	for _, value := range []string{trial.Expected, trial.ControlExpected, item.Str("impact"), "## 문제를 적는 법", "재고가 늘어난다"} {
		if strings.Contains(text, value) {
			t.Errorf("assumption supplied to the reviewer %q", value)
		}
	}
}

func TestUsageWithoutDiscoveryResultsCannotConfirmUncheckedClaims(t *testing.T) {
	for _, name := range []string{"environment", "documents"} {
		r := newRig(t, testBase(), Limits{}, nil)
		jobs := r.peer()
		a := initialCases(r)
		a.before.Stages[name] = &guide.StageResult{Status: guide.StatusNotDone, Reason: "확인 실패"}
		v := guide.Entry{"problem_id": "case-0", "verdict": guide.VerdictByCode, "reason": "직접 함수 호출", "locations": []any{"app/main.py:4"}, "occurs": "usual", "user_harm": "수량 증가"}
		out := outcome{lists: map[string][]guide.Entry{listVerdicts: {v}}, status: domain.TaskFailed, reason: nodeRecovery}
		out.Status = guide.StatusPartial
		a.checkUse(t.Context(), a.guide.Stage("recheck"), nil, &out)
		got := out.lists[listVerdicts][0]
		if len(jobs.work) != 0 || out.status != domain.TaskFailed || out.reason != nodeRecovery || got.Str("verdict") != guide.VerdictUnconfirmed ||
			!strings.Contains(got.Str("reason"), "직접 함수 호출") || got.Str("user_harm") != "" || got.Strs("locations")[0] != "app/main.py:4" {
			t.Errorf("failed check promoted or obscured for %s: %+v", name, got)
		}
	}
}

func TestUsageCanVerifyDistinctClausesOnOneLine(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		isUse := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
		for _, id := range c.share() {
			e := object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "locations": []string{"app/main.py:1", "app/main.py:4"}, "reason": "재고 초과 주문 허용", "user_harm": "출고할 수 없음", "broken_promise": "재고 한도"}
			if isUse {
				proof := supportedUse(e)
				use := proof["use"].(object)
				use["rule_location"], use["rule_quote"] = "app/main.py:1", "재고 초과분은 저장할 수 없다."
				c.use("record", proof)
			} else {
				c.record("verdicts", e)
			}
		}
		return c.finish("done", "", "")
	})
	orderProject(r)
	r.peer()
	a := initialCases(r)
	usageEntry(a)
	r.run(preliminary())
	for _, v := range a.initial.first.lists[listVerdicts] {
		if v.Str("verdict") != guide.VerdictByCode {
			t.Fatal(v)
		}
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

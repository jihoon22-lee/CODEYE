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
						if feedback, failed := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "case-0", "verdict": verdict, "reason": "읽기 전", "occurs": "usual", "locations": []string{"app/main.py:4"}}}); !failed || !strings.Contains(feedback, "case-0") || !strings.Contains(feedback, "verdict=unconfirmed") {
							t.Errorf("missing correction before reading %s: %s", verdict, feedback)
						}
					}
					wrong := object{"problem_id": "foreign-id", "verdict": "unconfirmed", "reason": "다른 항목", "occurs": "rare"}
					if text, refused := c.try("record", object{"list": listVerdicts, "entry": wrong}); !refused || strings.Contains(text, "foreign-id") || !strings.Contains(text, "case-0, case-1, case-2") {
						t.Errorf("missing or unexpected assignment IDs: %q", text)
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
								feedback, blocked := c.try("record", bad)
								if !blocked || !strings.Contains(feedback, id) || !strings.Contains(feedback, "unconfirmed") {
									t.Errorf("unsupported use needs a response for the assigned ID: %v %s", invalid, feedback)
								}
								if invalid["quote"] == "invented" && (!strings.Contains(feedback, "use.quote") || strings.Contains(feedback, "invented") || strings.Contains(feedback, "prior_read")) {
									t.Errorf("use the failing field without repeating the submitted text: %s", feedback)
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
				accepted := variant == "complete" || variant == "partial" && v.Str("problem_id") == "case-1"
				if slices.Contains(v.Strs("locations"), "app/main.py:1-4") != accepted {
					t.Errorf("incorrect attribution of caller: %v", v)
				}
				if v.Str("problem_id") == "case-1" && strings.Contains(v.Str("reason"), "호출자가 먼저 거부한다") != accepted {
					t.Errorf("independent uncertainty lost or recovered without a receipt: %v", v)
				}
				if !confirmed && (v.Str("verdict") != guide.VerdictUnconfirmed || v.Str("user_harm") != "") {
					t.Error("unsupported claim remained confirmed or was excluded")
				}
			}
		})
	}
}

// TC-1975. A missing record must not erase the other submissions,
// and a platform fallback must not be counted as their submission.
func TestUsageKeepsSubmittedUncertaintyWhenASiblingIsMissing(t *testing.T) {
	for _, missing := range []bool{false, true} {
		r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
			isUse := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
			c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
			for _, id := range c.share() {
				if !isUse {
					c.record(listVerdicts, object{"problem_id": id, "verdict": "confirmed_by_code", "reason": "수량 검사 순서", "locations": []string{"app/main.py:4"}, "broken_promise": "변경 전 확인", "user_harm": "수량 증가", "occurs": "usual"})
					continue
				}
				if missing && id == "case-1" {
					continue
				}
				c.record(listVerdicts, object{"problem_id": id, "verdict": "unconfirmed", "reason": "입력 제한을 확인해야 한다 " + id, "occurs": "rare", "locations": []string{"app/main.py:1"}})
			}
			if isUse {
				return c.finish("partial", "호출 범위를 모두 확인하지 못했다", "")
			}
			return c.finish("done", "", "")
		})
		orderProject(r)
		r.peer()
		a := initialCases(r)
		usageEntry(a)
		r.run(preliminary())
		r.run(stageTask("recheck"))
		got := a.initial.first
		if got.Status != guide.StatusPartial || len(got.lists[listVerdicts]) != 3 ||
			strings.Contains(got.Reason, "대조하지 못한 지적 1건") != missing {
			t.Errorf("wrong coverage: %s %s", got.Status, got.Reason)
		}
		for _, raw := range r.parts["recheck"].Lists[listVerdicts] {
			v := guide.Entry(raw)
			id := v.Str("problem_id")
			keep := !missing || id != "case-1"
			if v.Str("verdict") != guide.VerdictUnconfirmed || v.Str("user_harm") != "" ||
				!strings.Contains(v.Str("reason"), "수량 검사 순서") || strings.Contains(v.Str("reason"), "입력 제한을 확인해야 한다 "+id) != keep ||
				slices.Contains(v.Strs("locations"), "app/main.py:1") != keep || strings.Contains(v.Str("reason"), "대조를 마치지 못했다") == keep {
				t.Errorf("wrong usage decision for %s: %v", id, v)
			}
		}
	}
}

// The same build command can be an example for a configured checkout,
// or an explicit guarantee for a fresh environment.
func TestDocumentedStartAndPromisedResultAreSeparate(t *testing.T) {
	const rule = "검사 명령을 실행하면 사용량을 표시합니다."
	const environment = "추가 설치 없이 기본 환경에서 이 명령이 동작합니다."
	const source = "from report import counter"
	const reason = "검사 모듈을 불러올 수 없어 실행되지 않는다."
	for _, mode := range []string{"stated", "prepared", "missing", "feature", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				text := c.texts[0]
				if strings.Contains(text, "첫 검토자의 해석") || strings.Contains(text, "선행 제목") || !strings.Contains(text, `"document"`) || !strings.Contains(text, "연결된 문서의 약속과 전제") {
					t.Fatal("the document review revealed a conclusion or lacked an independent reading assignment")
				}
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
				c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 5})
				e := object{"problem_id": "case-0", "verdict": "confirmed_by_code", "occurs": "usual", "reason": reason, "broken_promise": rule, "user_harm": "사용량을 조회하지 못한다.",
					"locations": []string{"README.md:1", "README.md:2", "README.md:3", "app/main.py:1", "app/main.py:2"}}
				proof := func(fields object) object {
					use := object{"condition": "ordinary", "basis": "contract", "location": "app/main.py:1", "quote": source,
						"rule_location": "README.md:2", "rule_quote": rule}
					maps.Copy(use, fields)
					return object{"list": "verdicts", "entry": e, "use": use}
				}
				for _, wrong := range []object{
					{"setup": "prepared", "rule_location": "app/main.py:2"},
					{"setup": "prepared", "rule_location": "README.md:3"},
					{"setup": "prepared", "rule_location": "README.md:1-3"},
				} {
					if _, blocked := c.try("record", proof(wrong)); !blocked {
						t.Fatalf("accepted unlinked rule %v", wrong)
					}
				}
				if mode == "feature" {
					c.use("record", proof(nil))
					return c.finish("done", "", "")
				}
				for _, wrong := range []object{
					{}, {"setup": "stated"}, {"setup": "stated", "scope_location": "app/main.py:2", "scope_quote": rule},
					{"setup": "stated", "scope_location": "README.md:1", "scope_quote": "준비 없이 사용합니다."},
					{"setup": "stated", "scope_location": "README.md:4", "scope_quote": environment},
					{"setup": "prepared", "location": "README.md:1", "quote": environment},
				} {
					if _, blocked := c.try("record", proof(wrong)); !blocked {
						t.Fatalf("accepted unsupported prerequisites %v", wrong)
					}
				}
				switch mode {
				case "stated":
					c.use("record", proof(object{"setup": "stated", "scope_location": "README.md:1", "scope_quote": environment}))
				case "prepared":
					e["locations"] = []string{"app/main.py:3", "README.md:2"}
					c.use("record", proof(object{"setup": "prepared", "location": "app/main.py:3", "quote": "raise ValueError('usage is not implemented')"}))
				default:
					if mode == "unknown" {
						if _, blocked := c.try("record", proof(object{"setup": "prepared"})); !blocked {
							t.Fatal("accepted a missing promise")
						}
					}
					c.record("verdicts", object{"problem_id": "case-0", "verdict": "unconfirmed", "occurs": "usual", "reason": "시작 조건을 확인하지 못했다."})
				}
				return c.finish("done", "", "")
			})
			files := maps.Clone(testProject)
			files["README.md"] = strings.Join([]string{environment, rule, rule, environment, "설명"}, "\n") + "\n"
			files["app/main.py"] = source + "\n# " + rule + "\nraise ValueError('usage is not implemented')\nrun()\n"
			r.project(files)
			r.peer()
			a := initialCases(r)
			usageEntry(a)
			q := a.before.List("code_review.problems")[0]
			q["result_item"], q["title"], q["promise_id"] = "doc_gap", "선행 제목", "usage"
			a.before.Stages["code_review"].Lists["problems"] = []guide.Entry{q}
			kind := "setup"
			if mode == "feature" {
				kind = "feature"
			}
			if mode != "unknown" {
				a.before.Stages["documents"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"promises": {{"id": "usage", "kind": kind, "location": "README.md:2", "text": "첫 검토자의 해석"}}}}
			}
			a.prepare()
			a.currentTask = "stage.recheck"
			a.takeWork = r.job.TakeWork
			initial := guide.Entry{"problem_id": "case-0", "verdict": "confirmed_by_code", "reason": "첫 판단", "occurs": "usual", "broken_promise": rule, "locations": []any{"app/main.py:1"}}
			out := outcome{lists: map[string][]guide.Entry{listVerdicts: {initial}}, status: domain.TaskSucceeded}
			out.Status = guide.StatusDone
			a.checkUse(t.Context(), a.guide.Stage("recheck"), nil, &out)
			want := guide.VerdictByCode
			if mode == "missing" || mode == "unknown" {
				want = guide.VerdictUnconfirmed
			}
			got := out.lists[listVerdicts][0]
			if len(out.talks) != 1 || out.talks[0].Finish == nil || out.talks[0].Finish.Status != "done" || got.Str("verdict") != want ||
				!strings.HasPrefix(got.Str("reason"), "첫 판단 / 사용 경로 독립 검토 · ") || out.Status != guide.StatusDone {
				t.Fatalf("%s: got %v (%s)", mode, got, out.Status)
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
	text, err := usagePrompt(in, []stagedoc.Trial{trial}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{trial.Actual, trial.ControlActual, trial.Control, trial.Condition, "## 지킬 것", "## 단계 끝내기", "사용 경로 대조"} {
		if !strings.Contains(text, value) {
			t.Errorf("missing measured condition %q", value)
		}
	}
	for _, value := range []string{trial.Expected, trial.ControlExpected, item.Str("impact"), "## 문제를 적는 법", "재고가 늘어난다", "연결된 문서의 약속과 전제"} {
		if strings.Contains(text, value) {
			t.Errorf("assumption supplied to the reviewer %q", value)
		}
	}
}

func TestUsageKeepsBothOpinionsAndNamesItsOwnReview(t *testing.T) {
	first := guide.Entry{
		"problem_id": "order", "verdict": guide.VerdictReproduced, "reason": "재고가 늘어났다",
		"broken_promise": "반품된 수량만 더한다", "user_harm": "주문 가능 수량이 달라진다",
		"evidence": []any{"C1", "C2"}, "locations": []any{"order.py:11"},
	}
	referee := guide.Entry{"verdict": guide.VerdictByCode, "reason": "수량을 두 번 반영한다", "locations": []any{"stock.py:12"}}
	prior := settleChallenge(first, referee)
	const original = "첫 판단 · 재고가 늘어났다 / 독립 검토 · 수량을 두 번 반영한다"
	for _, tc := range []struct {
		name, verdict, note string
		check               guide.Entry
	}{
		{"supported", guide.VerdictReproduced, "사용 경로 독립 검토 · 반품 화면에서 같은 요청을 보낸다",
			guide.Entry{"verdict": guide.VerdictByCode, "reason": "반품 화면에서 같은 요청을 보낸다", "locations": []any{"order.py:11", "form.py:3"}}},
		{"uncertain", guide.VerdictUnconfirmed, "사용 경로 독립 검토 · 호출할 수 있는지 확인하지 못했다",
			guide.Entry{"verdict": guide.VerdictUnconfirmed, "reason": "호출할 수 있는지 확인하지 못했다", "locations": []any{"form.py:3"}}},
		{"missing", guide.VerdictUnconfirmed, "사용자가 이 조건에 이를 수 있는지 대조를 마치지 못했다", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := settleUse(prior, tc.check)
			places := []string{"order.py:11", "stock.py:12"}
			if tc.check != nil {
				places = append(places, "form.py:3")
			}
			if got.Str("reason") != original+" / "+tc.note || got.Str("verdict") != tc.verdict ||
				!slices.Equal(got.Strs("locations"), places) || !slices.Equal(got.Strs("evidence"), []string{"C1", "C2"}) {
				t.Fatalf("review: %+v", got)
			}
			for _, field := range []string{"broken_promise", "user_harm"} {
				want := first.Str(field)
				if tc.verdict == guide.VerdictUnconfirmed {
					want = ""
				}
				if got.Str(field) != want {
					t.Fatalf("%s: %s", field, got.Str(field))
				}
			}
			if prior.Str("reason") != original || prior.Str("verdict") != guide.VerdictReproduced || len(prior.Strs("locations")) != 2 {
				t.Fatal("changed the earlier judgment")
			}
		})
	}
}

func TestUsageDoesNotEditQuotedLabels(t *testing.T) {
	const text = "화면에서 ‘첫 판단 · 신청 승인 / 독립 검토 · 취소’라고 표시한다"
	got := settleUse(guide.Entry{"reason": text, "verdict": guide.VerdictByCode},
		guide.Entry{"reason": "신청 이력에서 확인", "verdict": guide.VerdictByCode})
	if got.Str("reason") != text+" / 사용 경로 독립 검토 · 신청 이력에서 확인" {
		t.Fatal(got)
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

func TestEarlierValueNeedsEvidenceOfReadChangeAndReuse(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		useReview := strings.Contains(c.texts[0], "담당 질문 · 실제 사용 경로 대조")
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
		for _, id := range c.share() {
			locations := []string{"app/main.py:1", "app/main.py:2", "app/main.py:3", "app/main.py:4"}
			e := object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "locations": locations, "reason": "변경한 가격을 저장 전에 읽은 값으로 덮어쓴다", "user_harm": "바꾼 값이 사라진다", "broken_promise": "저장 전에 최신 값을 확인한다"}
			if !useReview {
				c.record("verdicts", e)
				continue
			}
			if id == "case-1" {
				// A public operation can violate the documented invariant
				// even on current input. No intervening write is needed.
				e["locations"] = []string{locations[0], locations[3]}
				e["reason"] = "공개 저장 함수에서 마지막 가격을 확인하지 않는다"
				c.use("record", object{"list": "verdicts", "entry": e, "use": object{
					"condition": "exception", "basis": "contract",
					"location": locations[3], "quote": "save(original)",
					"rule_location": locations[0], "rule_quote": "저장 전에 최신 가격을 확인한다",
				}})
				continue
			}
			source := object{
				"condition": "prior_read", "basis": "caller", "location": locations[3], "quote": "save(original)",
				"read_location": locations[1], "read_quote": "original = read_price()",
				"change_location": locations[2], "change_quote": "set_price(new_price)",
				"rule_location": locations[0], "rule_quote": "저장 전에 최신 가격을 확인한다",
			}
			for _, patch := range []object{
				{"basis": "entry"},
				{"condition": "ordinary"},
				{"read_location": ""},
				{"read_quote": "earlier = read_price()"},
				{"change_location": locations[1]},
				{"change_quote": "", "change_location": ""},
				{"read_location": locations[3], "read_quote": "original"},
				{"change_location": locations[1], "change_quote": "read_price()"},
				{"change_location": "app/main.py:5", "change_quote": "set_price(another_price)"},
			} {
				bad := maps.Clone(source)
				maps.Copy(bad, patch)
				if _, refused := c.try("record", object{"list": "verdicts", "entry": e, "use": bad}); !refused {
					t.Fatalf("accepted an incomplete timeline: %v", patch)
				}
			}
			short := maps.Clone(e)
			short["locations"] = []string{locations[0], locations[1], locations[3]}
			if _, refused := c.try("record", object{"list": "verdicts", "entry": short, "use": source}); !refused {
				t.Fatal("missing change in cited locations")
			}
			c.use("record", object{"list": "verdicts", "entry": e, "use": source})
		}
		return c.finish("done", "", "")
	})
	files := maps.Clone(testProject)
	files["app/main.py"] = "# 저장 전에 최신 가격을 확인한다\noriginal = read_price()\nset_price(new_price)\nsave(original)\nset_price(another_price)\n"
	r.project(files)
	r.peer()
	a := initialCases(r)
	usageEntry(a)
	r.run(preliminary())
	for _, v := range a.initial.first.lists[listVerdicts] {
		if v.Str("verdict") != guide.VerdictByCode {
			t.Error("lost the supported condition", v)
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

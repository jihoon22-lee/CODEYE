package stages

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func preliminary() analysis.TaskSpec {
	return analysis.TaskSpec{Key: stagedoc.JudgmentTask, Stage: domain.StageRecheck, Title: "근거 판정"}
}

func TestTrialBindsTheConditionOfANewProblem(t *testing.T) {
	for _, stage := range []string{"test", "app", "load"} {
		t.Run(stage, func(t *testing.T) {
			p, book := testPen(t, stage)
			p.trials = &trialLog{stage: stage, scope: map[string]guide.Entry{}, hand: p.hand, mask: p.mask, evidence: &evidence{},
				problems: func() []guide.Entry { return book.Lists()[listProblems] }}
			raw := func(v any) json.RawMessage {
				t.Helper()
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			write := func(id, condition, impact string, quoted, accept bool) {
				t.Helper()
				var item any = problem(id, "error", "medium", object{"condition": condition, "impact": impact, "locations": []string{"app/main.py:1"}})
				if quoted {
					item = string(raw(item))
				}
				got := p.record(raw(object{"list": listProblems, "entry": item}))
				if got.IsError == accept || !accept && !strings.Contains(got.Text, "condition") {
					t.Fatalf("record %q (accept %t): %s", condition, accept, got.Text)
				}
			}
			plan := func(expected string, accept bool) {
				t.Helper()
				got := p.trials.Call(t.Context(), "trial", raw(object{"action": "plan", "problem_id": "order", "expected": expected, "control": "양수 주문", "control_expected": "left=1"}))
				if got.IsError == accept {
					t.Fatalf("plan %q (accept %t): %s", expected, accept, got.Text)
				}
			}
			write("order", "음수 주문", "수량이 늘어남", false, true)
			plan("left=?", false)
			// An edit wins the race between selecting a problem and accepting
			// the plan. No stale plan or output format should be retained.
			read := p.trials.problems
			p.trials.problems = func() []guide.Entry {
				old := read()
				write("order", "할인 후 음수 주문", "수량이 늘어남", false, true)
				return old
			}
			plan("left=2", false)
			if len(p.trials.records) != 0 || len(p.trials.fields) != 0 {
				t.Fatal("kept stale plan")
			}
			p.trials.problems = read
			plan("left=2", true)
			write("order", "취소 후 음수 주문", "다른 입력", false, false)
			write("order", "할인 후  음수 주문", "재고가 늘어남", true, true)
			write("order", "다른 입력", "다른 결과", true, false)
			write("refund", "취소 후 음수 주문", "수량이 늘어남", false, true)
			items := book.Lists()[listProblems]
			if len(items) != 2 || len(p.trials.records) != 1 || items[0].Str("impact") != "재고가 늘어남" ||
				normalized(items[0].Str("condition")) != p.trials.records[0].Condition {
				t.Fatalf("changed the link between problem and plan: %+v, %+v", items, p.trials.records)
			}
		})
	}
}

func TestNoSavedTrialOutputIsNotAReproduction(t *testing.T) {
	for _, state := range []string{"cut", "not_saved", "missing"} {
		session := []stagedoc.Conversation{{Trials: []stagedoc.Trial{{ProblemID: "old", Normal: "C1", Experiment: "C2", ControlActual: "ok", Actual: "different"}}}}
		commands := []stagedoc.Command{{ID: "C1", Output: &stagedoc.Output{SavedBytes: 12}}, {ID: "C2", Output: &stagedoc.Output{SavedBytes: 34}}}
		switch state {
		case "cut":
			commands[1].Output.Cut = true
		case "not_saved":
			commands[1].Output.NotSaved = "limit"
		case "missing":
			commands[0].Output = nil
		}
		if !dropUnsaved(session, commands) || session[0].Trials[0].Observed() || session[0].Trials[0].ProblemID != "old" {
			t.Fatal("invalid trial or lost plan", state)
		}
	}
}

func TestTrialRepeatKeepsIndependentOutputsWhenStorageIsIncomplete(t *testing.T) {
	for _, lost := range []string{"C2", "C4", "both"} {
		one := stagedoc.Trial{ProblemID: "old", Expected: "unchanged", Control: "normal", ControlExpected: "ok", Actual: "changed", ControlActual: "error", Normal: "C1", Experiment: "C2"}
		two := one
		two.ControlActual, two.Normal, two.Experiment, two.CommandsAtPlan = "ok", "C3", "C4", 2
		session := []stagedoc.Conversation{{Trials: []stagedoc.Trial{one, two}}}
		var commands []stagedoc.Command
		for _, id := range []string{"C1", "C2", "C3", "C4"} {
			if id == lost || lost == "both" && (id == "C2" || id == "C4") {
				continue
			}
			commands = append(commands, stagedoc.Command{ID: id, Output: &stagedoc.Output{SavedBytes: 4}})
		}
		if !dropUnsaved(session, commands) {
			t.Error("incomplete storage not reported")
		}
		rows := session[0].Trials
		switch lost {
		case "C2":
			if len(rows) != 1 || rows[0] != two {
				t.Errorf("intact observation lost: %v", rows)
			}
		case "C4":
			if len(rows) != 2 || rows[0] != one || rows[1].Observed() {
				t.Errorf("first observation changed: %v", rows)
			}
		case "both":
			if len(rows) != 1 || rows[0].Observed() || rows[0].Expected != one.Expected {
				t.Errorf("lost plan: %v", rows)
			}
		}
	}
}

func TestQAOnlySubmitsTheNewFinding(t *testing.T) {
	var initial bool
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if initial && strings.Contains(c.texts[0], "담당 질문 · 같은 문제의") {
			if slices.Contains(c.tools(), "read_file") || len(c.share()) != 0 || strings.Contains(c.texts[0], "수량 검사를 건너뛴다") {
				t.Error("comparison exposed the judgment")
			}
			c.record("groups", object{"sets": [][]int{}})
			return c.finish("done", "", "")
		}
		if initial && !slices.Equal(c.share(), []string{"from-qa"}) {
			t.Fatalf("repeated settled issue: %v", c.share())
		}
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
		for _, id := range c.share() {
			c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "broken_promise": "수량 불변", "user_harm": "수량 증가", "locations": []string{"app/main.py:4"}, "reason": "수량 검사를 건너뛴다"})
		}
		return c.finish("done", "", "")
	})
	r.peer()
	a := initialCases(r)
	r.run(preliminary())
	initial = true
	fresh := problem("from-qa", "error", "medium", object{"locations": []any{"app/main.py:4"}})
	a.before.Stages["test"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"problems": {guide.Entry(fresh)}}}
	r.run(stageTask("recheck"))
	if len(r.parts["recheck"].Lists["verdicts"]) != 4 || len(r.docs["recheck"].Conversations) != 3 || len(r.docs["judgment"].Conversations) != 1 {
		t.Fatal("decisions were lost")
	}
}

func TestTrialRoutingFollowsApplicability(t *testing.T) {
	screen := guide.Entry{"kind": "screen"}
	before := &guide.Result{Stages: map[string]*guide.StageResult{}}
	if trialStage(before, "load", nil) != "test" || trialStage(before, "", screen) != "app" {
		t.Fatal("unavailable load target")
	}
	load := guide.Entry{"stage": "load", "applies": true}
	app := guide.Entry{"stage": "app", "applies": false}
	before.Stages["environment"] = &guide.StageResult{Lists: map[string][]guide.Entry{"applicability": {load, app}}}
	if trialStage(before, "load", screen) != "load" || trialStage(before, "app", screen) != "test" {
		t.Fatal("overrode applicability")
	}
	load["applies"] = false
	if trialStage(before, "load", nil) != "test" {
		t.Fatal("inapplicable service requested")
	}
}

func TestTrialTargetsDistinguishOperationsOnTheSameLine(t *testing.T) {
	a := guide.Entry{"id": "read-invalid-rows", "location": "data.py:3"}
	b := guide.Entry{"id": "export-roundtrip", "location": "data.py:3"}
	p := guide.Entry{"id": "source-export-roundtrip", "locations": []any{"data.py:3-6"}}
	items := []guide.Entry{a, b}
	if got := targetOf(p, items); got.Str("id") != b.Str("id") {
		t.Fatalf("unrelated check: %+v", got)
	}
	p["checklist_id"] = a.Str("id")
	if got := targetOf(p, items); got.Str("id") != a.Str("id") {
		t.Fatal("lost explicit assignment")
	}
	if targetOf(guide.Entry{"id": "unlinked"}, items) != nil {
		t.Fatal("invented link")
	}
}

func TestPlanLocksComparisonFieldsBeforeRunning(t *testing.T) {
	const date = "month=2025-01 days=14"
	for _, tc := range []struct {
		format   string
		expected string
		normal   string
		allowed  bool
	}{
		{"", date, "month=2025-02 days=7", true},
		{"fields", "left_2=0 result=거절", "left_2=1 result=ok", true},
		{"fields", date, "days=14 month=2025-02", false},
		{"", date, "month=2025-02 days=7 extra=1", false},
		{"", date, "month=2025-02 days=", false},
		{"", date, "month=2025-02 days='7'", false},
		{"", date, "month=2025-02 days=<duration>", false},
		{"", date, "month=2025-02 days=...", false},
		{"", date, "month=2025-02  days=7", false},
		{"", date, "month=2025-02 days=7\tdays=1", false},
		{"", "days=1 days=2", "days=3 days=4", false},
		{"", "2025-01 completed", "2025-02 completed", false},
		{"line", "2025-01 completed", "2025-02 completed", true},
		{"json", date, date, false},
	} {
		l := &trialLog{scope: map[string]guide.Entry{"case": {"condition": "월말 예약"}}, evidence: &evidence{}, mask: func(s string) string { return s }}
		request := object{"action": "plan", "problem_id": "case", "expected": tc.expected, "control": "월중 예약", "control_expected": tc.normal}
		if tc.format != "" {
			request["format"] = tc.format
		}
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		got := l.Call(t.Context(), "trial", raw)
		if got.IsError == tc.allowed || (len(l.records) == 1) != tc.allowed || (len(l.fields) > 0) != (tc.allowed && tc.format != "line") {
			t.Errorf("plan %+v resulted in %q, %d records, %v", tc, got.Text, len(l.records), l.fields)
		}
	}
}

func TestTrialResultsRequireTheOriginalConditionAndValidControl(t *testing.T) {
	p := guide.Entry{"id": "month", "condition": "월말  변경"}
	trial := stagedoc.Trial{ProblemID: "month", Condition: "월말 변경", Expected: "days=30", Actual: "days=31",
		ControlExpected: "days=7", ControlActual: "days=7", Experiment: "C1", Normal: "C2"}
	other, differentInput, interrupted, failed := trial, trial, trial, trial
	other.ProblemID = "week"
	differentInput.Condition = "월초 변경"
	interrupted.Normal = ""
	failed.ControlActual = "days=6"
	if matched, differed := trialResults(p, []stagedoc.Trial{other, differentInput, interrupted, failed}); matched || differed {
		t.Error("unrelated or incomplete observations used as evidence")
	}
	if matched, differed := trialResults(p, []stagedoc.Trial{failed, trial}); matched || !differed {
		t.Error("failed setup overrode the successful repeat")
	}
	pass := trial
	pass.Actual = pass.Expected
	if matched, differed := trialResults(p, []stagedoc.Trial{pass, trial}); !matched || !differed {
		t.Error("conflicting observations were lost")
	}
}

func TestObservedTrialsUpdateOnlyTheirOwnDecision(t *testing.T) {
	for _, variant := range []string{"difference", "matched", "bad-control", "repeat", "interrupted", "extra-field", "bad-quotes", "line", "deny-absence"} {
		t.Run(variant, func(t *testing.T) {
			var follow bool
			pending := variant == "interrupted" || variant == "extra-field" || variant == "bad-quotes"
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				denied := func(tool string, data object) {
					t.Helper()
					if _, refused := c.try(tool, data); !refused {
						t.Errorf("accepted unsupported claim: %v", data)
					}
				}
				switch c.stage {
				case "recheck":
					if slices.Contains(c.tools(), "run") {
						t.Error("judge has execution tools")
					}
					c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
					if follow && (!slices.Equal(c.share(), []string{"case-0"}) || !strings.Contains(c.texts[0], "control_actual")) {
						t.Errorf("unrelated case or missing trial: %v", c.share())
					}
					for _, id := range c.share() {
						if !follow && id == "case-0" {
							no := object{"problem_id": id, "verdict": "wrong", "occurs": "none", "reason": "실행 대조 필요", "locations": []string{"app/main.py:4"}}
							denied("record", object{"list": listVerdicts, "entry": no, "needs_trial": true})
							denied("record", object{"list": listVerdicts, "entry": no, "trial_stage": "test"})
						}
						if follow && variant == "deny-absence" {
							no := object{"problem_id": id, "verdict": "wrong", "occurs": "none", "reason": "재고는 그대로다", "locations": []string{"app/main.py:4"}}
							args := reviewRecord(c, no)
							if check, ok := args["comparison"].(object); ok {
								check["behavior"] = "absent"
								if msg, refused := c.try("record", args); !refused || !strings.Contains(msg, "absent") {
									t.Errorf("ignored a controlled difference: %s", msg)
								}
								c.record(listVerdicts, object{"problem_id": id, "verdict": "unconfirmed", "occurs": "usual", "reason": "실행과 코드가 다르다"})
							} else {
								c.use("record", args)
							}
							continue
						}
						v := object{"problem_id": id, "verdict": "reproduced", "occurs": "usual", "reason": "수량 계산을 대조했다", "broken_promise": "수량이 늘지 않는다", "user_harm": "수량 증가", "locations": []string{"app/main.py:4"}, "evidence": []string{"C1", "C2"}}
						denied("record", object{"list": "verdicts", "entry": v})
						if follow {
							v["evidence"] = []string{"C2", "C3"}
							if variant == "repeat" {
								denied("record", object{"list": "verdicts", "entry": v})
								v["evidence"] = []string{"C4", "C5"}
							}
							if variant == "difference" || variant == "repeat" || variant == "line" {
								c.record("verdicts", v)
								continue
							}
							denied("record", object{"list": "verdicts", "entry": v})
						}
						delete(v, "evidence")
						v["verdict"] = "confirmed_by_code"
						c.use("record", object{"list": "verdicts", "entry": v, "needs_trial": id == "case-0"})
					}
				case "test":
					if !slices.Equal(c.share(), []string{"quantity"}) || !strings.Contains(c.texts[0], "case-0") {
						t.Errorf("missing assignment %v", c.share())
					}
					run := func(command string) { c.use("run", object{"command": command, "purpose": "대조한다"}) }
					play := func(id string) object {
						if variant == "line" {
							return object{"action": "plan", "format": "line", "problem_id": id, "expected": "재고 3개", "control": "양수 수량 주문", "control_expected": "재고 2개"}
						}
						return object{"action": "plan", "problem_id": id, "expected": "left=3", "control": "양수 수량 주문", "control_expected": "left=2"}
					}
					run("earlier")
					denied("trial", play("case-1"))
					c.use("trial", play("case-0"))
					retry := object{"action": "repeat", "problem_id": "case-0"}
					denied("trial", retry)
					run("normal")
					run("experiment")
					for _, origin := range []string{"new", "existing"} {
						denied("record", object{"list": "checks", "entry": object{"checklist_id": "quantity", "result": "pass", "origin": origin, "test_path": "tests/test_main.py", "evidence": []string{"C2"}, "note": "기존 시험"}})
					}
					denied("trial", play("case-0"))
					observe := func(normal, trial, actual string) object {
						return object{"action": "observe", "problem_id": "case-0", "normal": normal, "control_actual": "left=2", "experiment": trial, "actual": actual}
					}
					denied("trial", observe("C1", "C3", "left=4"))
					denied("trial", observe("C2", "C2", "left=2"))
					denied("trial", observe("C2", "C3", "invented"))
					row := observe("C2", "C3", "left=4")
					switch variant {
					case "bad-control", "repeat":
						row["control_actual"] = "left=7"
					case "matched":
						row["actual"] = "left=3"
					}
					switch variant {
					case "extra-field":
						row["actual"] = "left=3 debug=on"
						denied("trial", row)
						row["format"] = "line"
						denied("trial", row)
					case "bad-quotes":
						row["control_actual"] = "left='2'"
						denied("trial", row)
					case "line":
						row["actual"], row["control_actual"] = "재고 4개", "재고 2개"
					}
					if !pending {
						c.use("trial", row)
						denied("trial", row)
						if variant == "repeat" {
							denied("trial", object{"action": "repeat", "problem_id": "case-0", "control_expected": "left=7"})
							c.use("trial", retry)
							denied("trial", row)
							run("corrected-setup")
							run("experiment")
							denied("trial", observe("C4", "C3", "left=4"))
							denied("trial", observe("C4", "C5", "left=3 debug=on"))
							c.use("trial", observe("C4", "C5", "left=4"))
						}
						if variant != "bad-control" {
							denied("trial", retry)
						}
					}
					c.record("checks", object{"checklist_id": "quantity", "result": "no_test", "note": "별도 대조 기록"})
					if pending {
						denied("finish", object{"status": "done"})
					}
				default:
					t.Fatalf("unexpected stage %q", c.stage)
				}
				return c.finish("done", "", "")
			})
			work := r.peer()
			r.spaces.answers["earlier"] = "left=2\n"
			r.spaces.answers["normal"] = "left=2\n"
			r.spaces.answers["experiment"] = "left=4\n"
			switch variant {
			case "extra-field":
				r.spaces.answers["experiment"] = "left=3 debug=on\n"
			case "bad-quotes":
				r.spaces.answers["normal"] = "left='2'\n"
			case "line":
				r.spaces.answers["normal"] = "재고 2개\n"
				r.spaces.answers["experiment"] = "재고 4개\n"
			case "repeat":
				r.spaces.answers["experiment"] = "left=4\nleft=3 debug=on\n"
			}
			if variant == "matched" {
				r.spaces.answers["experiment"] = "left=3\n"
			}
			if variant == "bad-control" || variant == "repeat" {
				r.spaces.answers["corrected-setup"] = "left=2\n"
				r.spaces.answers["normal"] = "left=7\n"
			}
			a := initialCases(r)
			l := a.before.List("code_review.problems")
			for _, p := range l {
				p["severity"] = "medium"
			}
			l[0]["checklist_id"] = "quantity"
			a.before.Stages["checklist"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"items": {
				{"id": "other", "kind": "api", "name": "다른 기능", "location": "app/main.py:1", "how_to_check": "읽는다"},
				{"id": "quantity", "kind": "api", "name": "수량", "location": "app/main.py:4", "how_to_check": "계산한다"}}}}
			r.run(preliminary())
			if a.before.Stages["recheck"] != nil || len(a.initial.requests) != 1 || len(r.docs["judgment"].Conversations) != 1 {
				t.Fatalf("bad first decision: %+v", a.initial.requests)
			}
			for _, v := range a.initial.first.lists[listVerdicts] {
				if v.Str("problem_id") == "case-0" && v.Str("verdict") != guide.VerdictUnconfirmed {
					t.Error("an interrupted run would publish an assertion still awaiting QA")
				}
			}
			r.run(stageTask("test"))
			if (pending || variant == "bad-control") && r.parts["test"].Status != "partial" {
				t.Fatalf("incomplete comparison presented as finished: %s", r.parts["test"].Status)
			}
			trials := r.docs["test"].Conversations[0].Trials
			want := 1
			if variant == "repeat" {
				want = 2
				if len(trials) != 2 || trials[0].ControlActual != "left=7" || trials[1].ControlActual != "left=2" || trials[1].CommandsAtPlan != 3 || trials[0].ControlExpected != trials[1].ControlExpected {
					t.Fatalf("lost original or reused commands: %+v", trials)
				}
			}
			if len(r.parts["test"].Lists["checks"]) != 2 || len(trials) != want {
				t.Fatal("missing trial or unselected scope")
			}
			follow = true
			r.run(stageTask("recheck"))
			final := r.parts["recheck"].Lists["verdicts"]
			if len(final) != 3 || len(r.docs["recheck"].Commands) != 0 {
				t.Fatalf("incomplete projection: %+v", final)
			}
			if (len(r.docs["recheck"].Conversations) == 0) != pending {
				t.Error("unneeded or missing follow-up")
			}
			for _, v := range final {
				reason := guide.Entry(v).Str("reason")
				want := "confirmed_by_code"
				if v["problem_id"] == "case-0" {
					want = "unconfirmed"
					if variant == "difference" || variant == "repeat" || variant == "line" {
						want = "reproduced"
					}
				}
				if v["verdict"] != want {
					t.Errorf("want %s, got %+v", want, v)
				}
				if want == "unconfirmed" && (v["broken_promise"] != nil || v["user_harm"] != nil || !strings.Contains(reason, "수량 계산을 대조했다")) {
					t.Errorf("invalid provisional explanation: %+v", v)
				}
				if want == "unconfirmed" && variant == "matched" && !strings.Contains(reason, "기대대로") {
					t.Errorf("missing contradiction: %+v", v)
				}
				if want == "unconfirmed" && variant == "bad-control" && !strings.Contains(reason, "정상 대조가 성립하지 않아") {
					t.Errorf("missing control failure: %+v", v)
				}
			}
			if len(work.work) < 2 || !slices.Contains(work.work[1].Predecessors, work.work[0].Key) {
				t.Error("trial lost judgment dependency")
			}
			if n := len(work.work); n > 2 && !slices.Contains(work.work[n-1].Predecessors, work.work[1].Key) {
				t.Error("judgment lost trial dependency")
			}
		})
	}
}

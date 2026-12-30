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

func TestObservedPromiseUsesOriginalRuleAfterCodeReview(t *testing.T) {
	const rule = "정기 구독은 알림을 보냅니다."
	const caller = "return notify(plan)"
	for _, mode := range []string{"supported", "related", "outside", "missing"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				text := c.texts[0]
				for _, seen := range []string{"actual_count", "normal_count", "연결된 문서의 약속과 전제", `"check_scope":true`} {
					if !strings.Contains(text, seen) {
						t.Errorf("missing %s", seen)
					}
				}
				for _, hidden := range []string{"assumed_count", "미리 정한 답", "누구나 알림을 받는다"} {
					if strings.Contains(text, hidden) {
						t.Errorf("received hypothesis %s", hidden)
					}
				}
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
				c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 3})
				decision := object{
					"problem_id": "case-0", "verdict": guide.VerdictByCode, "reason": "정기 구독에 적용할 약속을 확인했다",
					"occurs": "usual", "broken_promise": rule, "user_harm": "알림 누락",
					"locations": []string{"app/main.py:1", "app/main.py:4", "README.md:2", "README.md:3"},
				}
				evidence := object{
					"condition": "ordinary", "basis": "caller", "location": "app/main.py:1", "quote": caller,
					"rule_location": "README.md:3", "rule_quote": rule,
				}
				proof := object{"list": listVerdicts, "entry": decision, "use": evidence}
				if feedback, blocked := c.try("record", object{"list": listVerdicts, "entry": decision}); !blocked || !strings.Contains(feedback, "entry와 같은 깊이에 use") {
					t.Errorf("missing use needs a specific correction: %s", feedback)
				}
				if feedback, blocked := c.try("record", proof); !blocked || mode != "missing" && !strings.Contains(feedback, "use.rule_location") {
					t.Errorf("the rule must be in the linked passage: %s", feedback)
				}
				evidence["rule_location"] = "README.md:2"
				if mode == "supported" || mode == "related" {
					for _, bad := range []struct {
						fields object
						hint   string
					}{
						{object{}, "use.scope_location"},
						{object{"scope_location": "README.md:2"}, "use.scope_quote"},
						{object{"scope_location": "app/main.py:1", "scope_quote": caller}, "use.scope_location"},
						{object{"scope_location": "README.md:2", "scope_quote": "알림을 보냅니다."}, "use.rule_quote"},
						{object{"scope_location": "README.md:2", "scope_quote": "시험 구독"}, "read_file"},
						{object{"scope_location": "terms.md:1", "scope_quote": "정기 구독"}, "entry.locations"},
					} {
						scope := maps.Clone(evidence)
						scope["rule_quote"] = "알림을 보냅니다."
						maps.Copy(scope, bad.fields)
						if feedback, blocked := c.try("record", object{"list": listVerdicts, "entry": decision, "use": scope}); !blocked || !strings.Contains(feedback, bad.hint) || strings.Contains(feedback, "시험 구독") {
							t.Errorf("expected hint %q without the supplied quote, got %s", bad.hint, feedback)
						}
					}
					evidence["rule_quote"] = "알림을 보냅니다."
					evidence["scope_location"], evidence["scope_quote"] = "README.md:2", "정기 구독"
					if mode == "related" {
						c.use("read_file", object{"path": "terms.md", "start_line": 1, "end_line": 1})
						evidence["scope_location"] = "terms.md:1"
						if _, blocked := c.try("record", proof); !blocked {
							t.Error("accepted scope outside cited locations")
						}
						decision["locations"] = append(decision["locations"].([]string), "terms.md:1")
					}
					c.use("record", proof)
				} else {
					if mode == "missing" {
						if _, blocked := c.try("record", proof); !blocked {
							t.Error("an unresolved promise was accepted")
						}
					}
					c.record(listVerdicts, object{"problem_id": "case-0", "verdict": guide.VerdictUnconfirmed, "occurs": "usual", "reason": "적용 범위 불명"})
				}
				return c.finish("done", "", "")
			})
			files := maps.Clone(testProject)
			files["app/main.py"] = caller + "\n# 입력\n# 계산\nreturn 10\n"
			files["terms.md"] = "정기 구독에는 서비스 공지를 전송한다.\n"
			files["README.md"] = "알림\n" + rule + "\n" + rule + "\n"
			r.project(files)
			r.peer()
			a := initialCases(r)
			usageEntry(a)
			p := a.before.List("code_review.problems")[0]
			p["title"], p["promise_id"] = "미리 정한 답", "notify"
			p["condition"] = "정기 구독"
			if mode == "outside" {
				p["condition"] = "시험 구독"
			}
			if mode != "missing" {
				a.before.Stages["documents"] = &guide.StageResult{Status: guide.StatusDone, Lists: map[string][]guide.Entry{
					"promises": {{"id": "notify", "text": "누구나 알림을 받는다", "kind": "feature", "location": "README.md:2"}},
				}}
			}
			a.prepare()
			a.currentTask = "stage.recheck"
			a.takeWork = r.job.TakeWork
			first := guide.Entry{
				"problem_id": "case-0", "verdict": guide.VerdictByCode, "reason": "코드 판정",
				"occurs": "usual", "user_harm": "알림 누락", "locations": []any{"app/main.py:4"},
			}
			a.initial = a.assess(outcome{lists: map[string][]guide.Entry{listVerdicts: {first}}})
			a.initial.trials = []stagedoc.Trial{{
				ProblemID: "case-0", Condition: p.Str("condition"), Expected: "assumed_count", Actual: "actual_count", Experiment: "C1",
				Control: "기준 구독", ControlExpected: "normal_count", ControlActual: "normal_count", Normal: "C2",
			}}
			second := maps.Clone(first)
			second["verdict"], second["reason"], second["evidence"] = guide.VerdictReproduced, "실행 관측", []any{"C1", "C2"}
			out := outcome{lists: map[string][]guide.Entry{listVerdicts: {second}}, status: domain.TaskSucceeded}
			out.Status = guide.StatusDone
			a.checkUse(t.Context(), a.guide.Stage("recheck"), nil, &out)
			v := out.lists[listVerdicts][0]
			want := guide.VerdictUnconfirmed
			if mode == "supported" || mode == "related" {
				want = guide.VerdictReproduced
			}
			if len(out.talks) != 1 || v.Str("verdict") != want || first.Str("verdict") != guide.VerdictByCode ||
				!strings.Contains(v.Str("reason"), "독립 검토") || !strings.Contains(v.Str("reason"), "실행 관측") ||
				!slices.Equal(v.Strs("evidence"), []string{"C1", "C2"}) {
				t.Fatalf("trial not checked against its promise: %d reviews, %v", len(out.talks), v)
			}
		})
	}
}

// Same implementation and consequence, but different grounds for an expectation.
func TestObservedPromiseKeepsOwnEvidenceInMatchedGroup(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := initialCases(r)
	usageEntry(a)
	claims := a.before.List("code_review.problems")
	claims[0]["promise_id"] = "order-fee"
	first := guide.Entry{"problem_id": "case-0", "verdict": guide.VerdictByCode, "reason": "처음 검토", "user_harm": "알림 누락", "locations": []any{"app/main.py:4"}}
	a.initial = a.assess(outcome{lists: map[string][]guide.Entry{listVerdicts: {first}}})
	a.initial.trials = []stagedoc.Trial{{ProblemID: "case-0", Normal: "C1", Experiment: "C2", Actual: "fee=1", ControlActual: "fee=0"}}
	observed := maps.Clone(first)
	observed["verdict"] = guide.VerdictReproduced
	observed["evidence"] = []any{"C1", "C2"}
	partner := maps.Clone(first)
	partner["problem_id"] = "case-1"
	pair := []string{"case-0", "case-1"}
	out := outcome{lists: map[string][]guide.Entry{listVerdicts: {observed, partner}}}
	for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
		out.talks = append(out.talks, stagedoc.Conversation{
			Role: role, Share: pair, Finish: &stagedoc.Finish{Status: guide.StatusDone},
			Equivalence: &stagedoc.Equivalence{Groups: [][]string{pair}},
		})
	}
	heads := stagedoc.Representatives(out.talks, a.reviewedClaims(out.lists[listVerdicts]))
	if heads[pair[0]] == "" || heads[pair[0]] != heads[pair[1]] {
		t.Fatalf("not a common cause: %v", heads)
	}
	pending, cases := a.useCases(out)
	if len(cases) != 2 || pending[pair[0]] != pair[0] || pending[pair[1]] != pair[1] {
		t.Fatalf("lost independent review: %v", pending)
	}
	// No promotion or no completed observation must not repeat a code review.
	observed["verdict"] = guide.VerdictByCode
	if p, cs := a.useCases(out); len(cs) != 1 || p[pair[1]] != pair[1] {
		t.Fatalf("changed stable verdict: %v", p)
	}
	observed["verdict"] = guide.VerdictReproduced
	a.initial.trials[0].Normal = ""
	if p, cs := a.useCases(out); len(cs) != 1 || p[pair[1]] != pair[1] {
		t.Fatalf("used incomplete observation: %v", p)
	}
}

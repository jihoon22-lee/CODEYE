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
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

func TestObservedPromiseUsesOriginalRuleAfterCodeReview(t *testing.T) {
	checkPromiseScope(t, true)
}

func TestLinkedErrorRequiresOriginalScopeBeforeQA(t *testing.T) {
	checkPromiseScope(t, false)
}

func checkPromiseScope(t *testing.T, observed bool) {
	const rule = "정기 구독은 알림을 보냅니다."
	const caller = "return notify(plan)"
	for _, mode := range []string{"supported", "related", "outside", "missing"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				text := c.texts[0]
				for _, seen := range []string{"연결된 문서의 약속과 전제", `"check_scope":true`} {
					if !strings.Contains(text, seen) {
						t.Errorf("missing %s", seen)
					}
				}
				for _, value := range []string{"actual_count", "normal_count"} {
					if strings.Contains(text, value) != observed {
						t.Errorf("unexpected observation context for %s", value)
					}
				}
				for _, hidden := range []string{"assumed_count", "미리 정한 답", "누구나 알림을 받는다"} {
					if strings.Contains(text, hidden) {
						t.Errorf("received hypothesis %s", hidden)
					}
				}
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
				c.use("read_file", object{"path": "README.md", "start_line": 2, "end_line": 3})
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
					if !strings.Contains(text, `"opening":"README.md:1"`) {
						t.Error("missing document opening")
					}
					c.use("read_file", object{"path": "terms.md", "start_line": 1, "end_line": 1})
					if hint, blocked := c.try("record", proof); !blocked || !strings.Contains(hint, "document.opening") {
						t.Errorf("another file cannot supply the introduction: %s", hint)
					}
					c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 1})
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
			candidate := maps.Clone(first)
			if observed {
				a.initial = a.assess(outcome{lists: map[string][]guide.Entry{listVerdicts: {first}}})
				a.initial.trials = []stagedoc.Trial{{
					ProblemID: "case-0", Condition: p.Str("condition"), Expected: "assumed_count", Actual: "actual_count", Experiment: "C1",
					Control: "기준 구독", ControlExpected: "normal_count", ControlActual: "normal_count", Normal: "C2",
				}}
				candidate["verdict"], candidate["reason"], candidate["evidence"] = guide.VerdictReproduced, "실행 관측", []any{"C1", "C2"}
			}
			out := outcome{lists: map[string][]guide.Entry{listVerdicts: {candidate}}, status: domain.TaskSucceeded}
			out.Status = guide.StatusDone
			a.checkUse(t.Context(), a.guide.Stage("recheck"), nil, &out)
			v := out.lists[listVerdicts][0]
			want, reason := guide.VerdictByCode, "코드 판정"
			var commands []string
			if observed {
				want, reason = guide.VerdictReproduced, "실행 관측"
				commands = []string{"C1", "C2"}
			}
			if mode != "supported" && mode != "related" {
				want = guide.VerdictUnconfirmed
			}
			if len(out.talks) != 1 || v.Str("verdict") != want || first.Str("verdict") != guide.VerdictByCode ||
				!strings.Contains(v.Str("reason"), "독립 검토") || !strings.Contains(v.Str("reason"), reason) ||
				!slices.Equal(v.Strs("evidence"), commands) {
				t.Fatalf("claim not checked against its promise: %d reviews, %v", len(out.talks), v)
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

func TestUsageDocumentsKeepSetupAndPlainCodeDistinct(t *testing.T) {
	before := &guide.Result{Stages: map[string]*guide.StageResult{
		"documents": {Lists: map[string][]guide.Entry{"promises": {
			{"id": "operation", "kind": "feature", "location": "README.md:5"},
			{"id": "prepare", "kind": "setup", "location": "README.md:8"},
		}}},
	}}
	scope := guide.Share{"problems": {
		{"id": "claim", "result_item": "error", "promise_id": "operation"},
		{"id": "setup", "result_item": "error", "promise_id": "prepare"},
		{"id": "gap", "result_item": "doc_gap", "promise_id": "operation"},
		{"id": "plain", "result_item": "error"},
	}}
	got := usageDocuments(before, scope, nil, nil)
	if len(got) != 3 || !got["claim"].checkScope() || got["claim"].location != "README.md:5" || got["gap"].checkScope() || got["gap"].location != "README.md:5" ||
		got["setup"].kind != "setup" || got["setup"].checkScope() || got["setup"].location != "README.md:8" {
		t.Fatalf("unexpected document checks: %v", got)
	}
	if _, has := got["plain"]; has {
		t.Error("unlinked error received a document requirement")
	}
}

func TestUsageOpeningStaysWithinTheOriginalDocument(t *testing.T) {
	for location, want := range map[string]string{
		"": "", "README.md:1": "", "guide.md:0": "", "entry.py:50": "",
		"docs/guide.md:2-8": "docs/guide.md:1", "terms.rst:6": "terms.rst:1-5",
		"notes.ADOC:143-155": "notes.ADOC:1-64",
	} {
		if got := usageOpening(location, nil, nil); got != want {
			t.Errorf("opening for %q = %q, want %q", location, got, want)
		}
	}
}

func TestUsageOpeningIncludesLimitsAfterFencedExamples(t *testing.T) {
	for _, fence := range []string{"````", "~~~"} {
		r := newRig(t, testBase(), Limits{}, nil)
		files := maps.Clone(testProject)
		files["guide.md"] = "# 주문\n" + fence + "sh\n" + strings.Repeat("## sample\n", 14) +
			fence + "\n요금은 현행 요금표를 따른다.\n## 이전 표\n" + strings.Repeat("설명\n", 90)
		r.project(files)
		r.peer()
		a := initialCases(r)
		a.prepare()
		cache := map[string]int{}
		for _, tc := range []struct{ at, want string }{
			{"guide.md:14", "guide.md:1-13"},
			{"guide.md:80-81", "guide.md:1-18"},
			{"guide.md:17", "guide.md:1-16"},
		} {
			if got := usageOpening(tc.at, a.view, cache); got != tc.want {
				t.Errorf("%s with %s = %q, want %q", tc.at, fence, got, tc.want)
			}
		}
	}
}

func TestUsageNeedsEveryLineOfTheOpeningInThisConversation(t *testing.T) {
	const path = "docs/order.md"
	doc := usageDocument{kind: "feature", location: path + ":84", opening: path + ":1-12"}
	claim := guide.Entry{"broken_promise": "배송비를 면제한다"}
	source := &usageSource{RuleLocation: doc.location}
	d := newDocumentReader("usage", nil)
	d.seen.lines[path] = []stagetools.LineRange{
		{Path: path, Start: 5, End: 84},
		{Path: path, Start: 1, End: 3},
	}
	if got := d.documentGap(claim, source, doc); !strings.Contains(got, "document.opening") {
		t.Fatalf("accepted a gap in the introduction: %q", got)
	}
	d.seen.lines[path] = append(d.seen.lines[path], stagetools.LineRange{Path: path, Start: 4, End: 4})
	if got := d.documentGap(claim, source, doc); got != "" {
		t.Fatalf("adjacent reads left a gap: %s", got)
	}
	if got := newDocumentReader("usage", nil).documentGap(claim, source, doc); got == "" {
		t.Fatal("borrowed another reader's introduction")
	}
}

func TestIndependentScopeForCodeMatches(t *testing.T) {
	for _, mode := range []string{"same", "different-rule", "different-condition", "different-location", "only-head", "only-member", "unlinked"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, nil)
			r.peer()
			a := editorialCases(r, 2)
			usageEntry(a)
			ps := a.before.List("code_review.problems")
			ps[0]["promise_id"], ps[1]["promise_id"] = "order", "order"
			switch mode {
			case "different-rule":
				ps[1]["promise_id"] = "special"
			case "different-condition":
				ps[1]["condition"] = "첫 주문을 취소한 직후"
			case "different-location":
				ps[1]["locations"] = []any{"app/main.py:3-5"}
			case "only-head":
				delete(ps[1], "promise_id")
			case "only-member":
				delete(ps[0], "promise_id")
			case "unlinked":
				delete(ps[0], "promise_id")
				delete(ps[1], "promise_id")
			}
			out := outcome{lists: a.before.Stages["recheck"].Lists}
			pair := []string{"case-0", "case-1"}
			for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
				out.talks = append(out.talks, stagedoc.Conversation{Role: role, Share: pair, Finish: &stagedoc.Finish{Status: guide.StatusDone}, Equivalence: &stagedoc.Equivalence{Groups: [][]string{pair}}})
			}
			heads := stagedoc.Representatives(out.talks, a.reviewedClaims(out.lists[listVerdicts]))
			if heads[pair[1]] != pair[0] {
				t.Fatalf("expected a shared implementation: %v", heads)
			}
			pending, cases := a.useCases(out)
			if mode == "same" || mode == "unlinked" {
				if len(cases) != 1 || pending[pair[1]] != pair[0] {
					t.Fatalf("repeated identical check %v", pending)
				}
			} else if len(cases) != 2 || pending[pair[0]] != pair[0] || pending[pair[1]] != pair[1] {
				t.Fatalf("borrowed another claim's document evidence: %v", pending)
			}
		})
	}
}

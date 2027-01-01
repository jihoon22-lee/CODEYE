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
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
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

// A behavior can be present without any evidence that it is required.
// Do not treat silence in the specification as proof against the claim.
func TestExclusionSeparatesObservationFromRequirement(t *testing.T) {
	const rule = "For a blank label, return the string \"0\"."
	const impl = "return \"0\""
	for _, tc := range []struct {
		name, behavior, location, quote, want string
	}{
		{"unrecorded", "", "", "", "unconfirmed"},
		{"unknown", "unknown", "", "", "unconfirmed"},
		{"no rule", "present", "", "", "unconfirmed"},
		{"implementation", "present", "app/main.py:4", impl, "unconfirmed"},
		{"not cited", "present", "README.md:2", rule, "unconfirmed"},
		{"unread", "present", "README.md:3", rule, "unconfirmed"},
		{"invented", "present", "README.md:1", "Always show the digit zero.", "unconfirmed"},
		{"different type", "present", "README.md:1", "For a blank label, return the string 0.", "unconfirmed"},
		{"conflicting", "absent", "README.md:1", rule, "unconfirmed"},
		{"explicit", "present", "README.md:1", rule, "wrong"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const first = "unverified first conclusion"
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				turn := strings.Contains(c.texts[0], "# 대조할 반박 근거")
				c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
				v := object{"verdict": "wrong", "problem_id": "display", "occurs": "none", "locations": []string{"app/main.py:4"}, "reason": first}
				if !turn {
					c.record("verdicts", v)
					return c.finish("done", "", "")
				}
				if strings.Contains(c.texts[0], first) || strings.Contains(c.texts[0], `"verdict":"wrong"`) {
					t.Error("second reader was given the proposed verdict")
				}
				v["reason"] = "직접 확인한 표시 규칙"
				if tc.location == "README.md:1" {
					v["locations"] = []string{"app/main.py:4", "README.md:1"}
				}
				args := reviewRecord(c, v)
				if tc.location == "README.md:3" {
					v["locations"] = []string{"app/main.py:4", "README.md:3"}
				}
				check := args["comparison"].(object)
				check["path"] = "app/main.py:4 와 README.md를 대조"
				check["observed"] = "빈 이름에는 문자열 0을 돌려준다"
				check["behavior"] = tc.behavior
				check["rule_location"], check["rule_quote"] = tc.location, tc.quote
				if msg, refused := c.try("record", args); refused {
					if tc.want == "wrong" || !strings.Contains(msg, "unconfirmed") {
						t.Errorf("unexpected refusal: %s", msg)
					}
					c.record("verdicts", object{"problem_id": "display", "verdict": "unconfirmed", "occurs": "usual", "reason": "표시는 확인했으나 같은 조건의 명세가 없다"})
				}
				return c.finish("done", "", "")
			})
			r.project(map[string]string{"app/main.py": "def label(value):\n    if value:\n        return value\n    " + impl + "\n", "README.md": rule + "\n" + rule + "\n" + rule + "\n"})
			r.peer()
			a := r.h.attempt(r.job)
			p := problem("display", "error", "medium", object{"locations": []any{"app/main.py:4"}, "condition": "입력 이름이 빌 때", "impact": "빈 이름에 0을 표시한다"})
			a.before.Stages["code_review"] = &guide.StageResult{Status: "done", Lists: map[string][]guide.Entry{"problems": {guide.Entry(p)}}}
			r.run(stageTask("recheck"))
			items := r.parts["recheck"].Lists[listVerdicts]
			if len(items) != 1 || items[0]["verdict"] != tc.want {
				t.Fatalf("unexpected decisions: %+v", items)
			}
			why := guide.Entry(items[0]).Str("reason")
			if strings.Contains(why, rule) || strings.Contains(why, first) || tc.want == "wrong" && !strings.Contains(why, "같은 동작을 정한 약속: README.md:1") {
				t.Fatalf("unexpected explanation %q", why)
			}
		})
	}
}

func TestExclusionChecksTheLinkedPromise(t *testing.T) {
	const (
		promise = "모든 주문은 취소 직후 환급합니다."
		rule    = "모든 주문은 취소한 다음 날 환급합니다."
		past    = "이 절은 이전 버전의 동작을 설명합니다."
		term    = "guide.md:2-3"
	)
	for _, tc := range []struct {
		name   string
		accept bool
	}{
		{"another guide alone", false}, {"conflict", false}, {"unknown", false},
		{"other passage", false}, {"neighbour", false}, {"same passage", true},
		{"historical", true}, {"missing link", false}, {"scope not cited", false},
		{"invented scope", false}, {"different source", false}, {"repeated rule", false},
		{"unrelated quote", false}, {"implementation scope", false}, {"absent", true},
		{"explicit exception", true}, {"unread scope", false}, {"same quote", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := promise
			if tc.name == "same passage" {
				original = rule
			}
			header := "현재 버전의 사용 안내입니다."
			if tc.name == "historical" || tc.name == "scope not cited" || tc.name == "missing link" {
				header = past
			}
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				c.use("read_file", object{"path": "app/main.py"})
				v := object{"verdict": "wrong", "problem_id": "refund", "occurs": "none", "reason": "첫 결론", "locations": []string{"app/main.py:1"}}
				if !strings.Contains(c.texts[0], "# 대조할 반박 근거") {
					c.record("verdicts", v)
					return c.finish("done", "", "")
				}
				if strings.Contains(c.texts[0], "첫 결론") || tc.name != "missing link" && !strings.Contains(c.texts[0], `"promise_location":"`+term+`"`) {
					t.Error("the original location must be passed independently of the proposed verdict")
				}
				v["reason"] = "환급 규칙을 확인했다"
				v["locations"] = []string{"app/main.py:1", "guide.md:1", "guide.md:2", "guide.md:3", "README.md:1"}
				if tc.name == "explicit exception" {
					v["locations"] = append(v["locations"].([]string), "limits.md:1")
				}
				args := reviewRecord(c, v)
				check := args["comparison"].(object)
				check["observed"] = "취소 다음 날 환급한다"
				check["behavior"], check["rule_location"], check["rule_quote"] = "present", "README.md:1", rule
				doc := object{"relation": "limited", "location": "guide.md:2", "quote": original, "scope_location": "guide.md:1", "scope_quote": past}
				check["document"] = doc
				switch tc.name {
				case "another guide alone":
					delete(check, "document")
				case "conflict", "unknown", "other passage":
					relation := tc.name
					if relation == "other passage" {
						relation = "matches"
					}
					check["document"] = object{"relation": relation}
				case "neighbour", "same passage":
					check["document"] = object{"relation": "matches"}
					check["rule_location"] = "guide.md:2"
					if tc.name == "neighbour" {
						check["rule_location"] = "guide.md:3"
					}
				case "scope not cited":
					v["locations"] = []string{"app/main.py:1", "README.md:1", "guide.md:2"}
				case "explicit exception", "unread scope":
					doc["scope_location"], doc["scope_quote"] = "limits.md:1", "즉시 환급은 현금 주문에만 적용합니다."
					if tc.name == "unread scope" {
						v["locations"] = append(v["locations"].([]string), "limits.md:1")
					}
				case "same quote":
					doc["scope_location"], doc["scope_quote"] = "guide.md:2", original
				case "invented scope":
					doc["scope_quote"] = "적용되지 않는 예외입니다."
				case "different source":
					doc["location"], doc["quote"] = "README.md:1", rule
				case "repeated rule":
					doc["scope_location"], doc["scope_quote"] = "README.md:1", rule
				case "unrelated quote":
					doc["quote"] = rule
				case "implementation scope":
					doc["scope_location"], doc["scope_quote"] = "app/main.py:1", "delay = 1"
				case "absent":
					check["behavior"] = "absent"
					check["observed"] = "이 입력은 접수 전에 거부된다"
					delete(check, "document")
					delete(check, "rule_location")
					delete(check, "rule_quote")
				}
				msg, refused := c.try("record", args)
				if refused == tc.accept {
					t.Errorf("unexpected response: %s", msg)
				}
				if refused {
					c.record("verdicts", object{"verdict": "unconfirmed", "problem_id": "refund", "reason": "원래 안내와의 차이가 남아 있다", "occurs": "usual"})
				}
				return c.finish("done", "", "")
			})
			r.project(map[string]string{
				"app/main.py": "delay = 1\n", "README.md": rule + "\n",
				"guide.md":  header + "\n" + original + "\n" + rule + "\n",
				"limits.md": "즉시 환급은 현금 주문에만 적용합니다.\n",
			})
			r.peer()
			if tc.name != "missing link" {
				r.given("documents", "done", "", "", map[string][]object{"promises": {{"id": "when", "kind": "feature", "location": term, "text": original}}})
			}
			p := problem("refund", "error", "medium", object{"locations": []string{"guide.md:2", "app/main.py:1"}, "promise_id": "when", "condition": "주문을 취소할 때", "impact": "환급이 하루 늦다"})
			r.given("conformance", "done", "", "", map[string][]object{"problems": {p}})
			r.run(stageTask("recheck"))
			decisions := r.parts["recheck"].Lists[listVerdicts]
			want := guide.VerdictUnconfirmed
			if tc.accept {
				want = guide.VerdictWrong
			}
			if len(decisions) != 1 || decisions[0]["verdict"] != want {
				t.Fatalf("unexpected decision: %v", decisions)
			}
			why := guide.Entry(decisions[0]).Str("reason")
			if strings.Contains(why, promise) || strings.Contains(why, rule) || strings.Contains(why, past) || tc.name == "historical" && !strings.Contains(why, "guide.md:2 · guide.md:1") {
				t.Errorf("unexpected retained explanation: %s", why)
			}
		})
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
			if comparison, ok := args["comparison"].(object); ok {
				comparison["behavior"] = "absent"
			}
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

// TC-1973: a reader may cover several assignments. The status of one
// conversation does not withdraw the other conversation's observations.
func TestRefereeKeepsSubmittedEvidenceAcrossBatches(t *testing.T) {
	for _, variant := range []string{"partial-first", "partial-last", "missing", "lost-receipt"} {
		t.Run(variant, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{Batch: 4}, func(c *chat) opencode.Reply {
				referee := strings.Contains(c.texts[0], "이견과 영향 재검토")
				ids := c.share()
				if referee {
					c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
				}
				for _, id := range ids {
					v := object{"problem_id": id, "verdict": "unconfirmed", "occurs": "usual", "reason": "최초 제출 " + id}
					if referee {
						if variant == "missing" && id == "case-2" {
							continue
						}
						v["reason"], v["locations"] = "독립 근거 "+id, []string{"app/main.py:4"}
						if id == "case-1" {
							proposal := object{"problem_id": id, "verdict": "wrong", "occurs": "none", "reason": "다른 입력에서는 정상", "locations": []string{"app/main.py:4"}}
							if _, refused := c.try("record", object{"list": listVerdicts, "entry": proposal}); !refused {
								t.Error("referee started a second exclusion review")
							}
						}
						if id == "case-0" || id == "case-4" {
							v["verdict"], v["broken_promise"], v["user_harm"] = "confirmed_by_code", "수량을 검사한 뒤 저장한다", "수량이 달라진다"
						}
					}
					c.record("verdicts", v)
				}
				if referee && (len(ids) == 1) == (variant == "partial-last") {
					return c.finish("partial", "확인하지 못한 사용 경로가 있다.", "")
				}
				return c.finish("done", "", "")
			})
			j := r.peer()
			if variant == "lost-receipt" {
				take := r.job.TakeWork
				r.job.TakeWork = func(ctx context.Context, work nodeproto.AgentWork) (analysis.FinishWork, error) {
					finish, err := take(ctx, work)
					if work.Role == "referee" && strings.HasSuffix(work.Key, ".4") {
						return func(string, string) error { return domain.ErrStaleAttempt }, nil
					}
					return finish, err
				}
			}
			a := initialCases(r)
			review := a.before.Stages["code_review"]
			for _, id := range []string{"case-3", "case-4"} {
				p := problem(id, "error", "high", object{"locations": []any{"app/main.py:4"}})
				review.Lists[listProblems] = append(review.Lists[listProblems], guide.Entry(p))
			}
			r.run(stageTask("recheck"))
			part := r.parts["recheck"]
			if len(j.work) != 4 || j.work[2].Role != "referee" || j.work[3].Role != "referee" || len(part.Lists[listVerdicts]) != 5 {
				t.Fatalf("expected two original and two independent assignments, got %d and %d records", len(j.work), len(part.Lists[listVerdicts]))
			}
			if part.Status != "partial" || strings.Contains(part.Reason, "..") || strings.Count(part.Reason, "확인하지 못한 사용 경로가 있다") != 1 {
				t.Errorf("scope: %s %s", part.Status, part.Reason)
			}
			for _, row := range part.Lists[listVerdicts] {
				v := guide.Entry(row)
				id := v.Str("problem_id")
				missing := variant == "missing" && id == "case-2" || variant == "lost-receipt" && id == "case-4"
				confirmed := !missing && (id == "case-0" || id == "case-4")
				why := v.Str("reason")
				if slices.Contains(v.Strs("locations"), "app/main.py:4") == missing {
					t.Errorf("wrong independent location for %s: %v", id, v.Strs("locations"))
				}
				if !strings.Contains(why, "최초 제출 "+id) || strings.Contains(why, "독립 근거 "+id) == missing ||
					strings.Contains(why, "다른 검토를 마치지 못해") != missing ||
					(v.Str("verdict") == guide.VerdictByCode) != confirmed ||
					!confirmed && v.Str("verdict") != guide.VerdictUnconfirmed {
					t.Errorf("%s: %s %s", id, v.Str("verdict"), why)
				}
			}
		})
	}
}

func TestOnlyTheAssignedAndAcceptedRefereeCanSupportADecision(t *testing.T) {
	good := stagedoc.Conversation{Role: "referee", Records: 1, Share: []string{"subject"}, Finish: &stagedoc.Finish{Status: guide.StatusPartial}}
	one := guide.Entry{"problem_id": "subject", "verdict": guide.VerdictUnconfirmed, "evidence": []any{"C2", "C3"}, "reason": "정상 입력만 확인했다"}
	for _, change := range []func(*stagedoc.Conversation){
		func(c *stagedoc.Conversation) { c.Share = []string{"other"} },
		func(c *stagedoc.Conversation) { c.Role = "verify" },
		func(c *stagedoc.Conversation) { c.Finish = nil },
		func(c *stagedoc.Conversation) { c.Records = 0 },
		func(c *stagedoc.Conversation) { c.Ended = "model_timeout" },
		func(c *stagedoc.Conversation) { c.Discarded = true },
		func(c *stagedoc.Conversation) { c.Finish = &stagedoc.Finish{Status: guide.StatusNotDone} },
	} {
		c := good
		change(&c)
		s := submission{outcome: outcome{talks: []stagedoc.Conversation{c}, lists: map[string][]guide.Entry{listVerdicts: {one}}}}
		got := map[string]guide.Entry{}
		s.collectOpinions(got)
		if len(got) != 0 {
			t.Fatalf("accepted opinion from %+v", c)
		}
	}
	for _, code := range []string{guide.VerdictWrong, guide.VerdictFixed} {
		v := guide.Entry{"problem_id": "subject", "verdict": code}
		s := submission{outcome: outcome{talks: []stagedoc.Conversation{good}, lists: map[string][]guide.Entry{listVerdicts: {v}}}}
		got := map[string]guide.Entry{}
		s.collectOpinions(got)
		if len(got) != 0 {
			t.Fatalf("referee excluded a finding with %s", code)
		}
	}
	first := guide.Entry{"verdict": guide.VerdictByCode, "evidence": []any{"C1", "C2"}, "reason": "계산 분기", "user_harm": "값이 달라진다"}
	v := settleChallenge(first, one)
	if v.Str("verdict") != guide.VerdictUnconfirmed || v.Str("user_harm") != "" || !slices.Equal(v.Strs("evidence"), []string{"C1", "C2", "C3"}) {
		t.Fatal(v)
	}
}

func TestCoverageReasonPreservesWholeStatements(t *testing.T) {
	reason := "대화가 끝나지 않았다 / 정상 입력 10 / 10을 확인했다."
	if got := coverageReason(reason, []string{"대화가 끝나지 않았다", "정상 입력 10 / 10을 확인했다.", "대상 한 건이 남았다"}); got != reason+" / 대상 한 건이 남았다" {
		t.Fatal(got)
	}
	if got := coverageReason("다른 입력이 필요하다", []string{"한 건을 확인하지 못했다 / 다른 입력이 필요하다"}); got != "한 건을 확인하지 못했다 / 다른 입력이 필요하다" {
		t.Fatal(got)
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

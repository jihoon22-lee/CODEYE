package review

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-862: the call ceiling does not count the purpose exchanges' calls,
// with and without a schedule: a slot sees the same calls left after four
// purpose calls as without them, and a purpose call is refused only by its
// own bound.
func TestPurposeCallsAreOutsideTheCeiling(t *testing.T) {
	keys := []string{"review.investigate.s001", "review.verify.s001"}
	purposes := []string{record.PurposeTask("review.investigate", record.ContractComparisonsPurpose), record.PurposeTask("review.investigate", record.DefectPerspectivesPurpose)}
	for _, scheduled := range []bool{false, true} {
		j := analysis.Job{Scratch: t.TempDir()}
		ctx := t.Context()
		if scheduled {
			ctx = WithSchedule(ctx, NewSchedule(keys))
		}
		// Every limit is given against the ceiling and lowered by the lead
		// share, which the default ceiling sets aside.
		share := record.LeadShare(record.DefaultMaxCalls)
		whole := &roleStage{ctx: ctx, j: j, task: "review.investigate"}
		if ok, err := whole.callsBelow(1+share, true); !ok || err != nil {
			t.Fatalf("scheduled %v: first call %v %v", scheduled, ok, err)
		}
		for _, p := range purposes {
			task, purpose, _ := strings.Cut(p, "/")
			s := &roleStage{ctx: ctx, j: j, task: task, purpose: purpose}
			for i := range record.PurposeMaxCalls {
				// The ceiling (1) is already used up: the purpose call is
				// still admitted.
				if res := s.reserveCall(); res != nil {
					t.Fatalf("scheduled %v %s call %d: %+v", scheduled, p, i+1, res)
				}
			}
			if res := s.reserveCall(); res == nil || res.Reason != reasonCallCapExceeded {
				t.Fatalf("scheduled %v %s past its bound: %+v", scheduled, p, res)
			}
		}
		slot := &roleStage{ctx: ctx, j: j, task: keys[0]}
		if ok, err := slot.callsBelow(2+share, false); !ok || err != nil {
			t.Fatalf("scheduled %v: the slot lost a call to the purposes: %v %v", scheduled, ok, err)
		}
		if ok, err := slot.callsBelow(1+share, false); ok || err != nil {
			t.Fatalf("scheduled %v: the whole-run call is not counted: %v %v", scheduled, ok, err)
		}
		if n, err := wholeRunCallsUsed(j); err != nil || n != 1 {
			t.Fatalf("scheduled %v: calls before slices %d %v", scheduled, n, err)
		}
	}
}

// emptyPurposes answers each purpose exchange first with an output of the
// wrong shape and, asked to repair it, with no comparisons or candidates, so
// the exchanges use both their calls and change nothing downstream; every
// other request goes to script.
func emptyPurposes(t *testing.T, script map[string]func(int, opencode.Request) opencode.Reply) map[string]func(int, opencode.Request) opencode.Reply {
	first := script["investigate"]
	asked := map[string]int{}
	out := map[string]func(int, opencode.Request) opencode.Reply{}
	for role, f := range script {
		out[role] = f
	}
	out["investigate"] = func(n int, q opencode.Request) opencode.Reply {
		p := investigateExchange(q)
		if p == "" {
			return first(n, q)
		}
		asked[p]++
		if asked[p] == 1 {
			return opencode.Reply{Output: json.RawMessage(`{"candidates":{}}`)}
		}
		if p == record.ContractComparisonsPurpose {
			return asJSON(map[string]any{"contract_comparisons": []any{}})
		}
		return asJSON(map[string]any{"candidates": []any{}})
	}
	return out
}

// ceilingFixture is a run whose later tasks the call ceiling can refuse:
// its job, analyzers, review script, request budget and the ceilings to try
// (from below to past where the default's admission changes).
type ceilingFixture struct {
	name     string
	job      func(*testing.T) analysis.Job
	static   func(*testing.T) analysis.Handler
	script   func(*testing.T) map[string]func(int, opencode.Request) opencode.Reply
	budget   Budget
	observer discovery.Observer
	ceilings []int
}

// ceilingOutcome is how a run ended its tasks other than the whole-run
// investigation (status/reason per key) and the calls counted against the
// ceiling and for the purpose exchanges.
type ceilingOutcome struct {
	results map[string]string
	ceiling int
	purpose int
}

func runCeiling(t *testing.T, fx ceilingFixture, n int, on bool) ceilingOutcome {
	t.Helper()
	j := fx.job(t)
	var caller Caller = &scriptedCaller{script: fx.script(t)}
	if on {
		caller = optionsCaller{&scriptedCaller{script: emptyPurposes(t, fx.script(t))}, opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true}}
	}
	h, err := discovery.Wrap(Handler{Static: fx.static(t), Caller: caller, MaxCalls: n, Budget: fx.budget}, discovery.Config{Observer: fx.observer})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	o := ceilingOutcome{results: map[string]string{}}
	for _, p := range plan {
		res := h.Run(ctx, j, p, nil)
		if p.Key == "review.investigate" {
			if res.Status != domain.TaskSucceeded {
				t.Fatalf("ceiling %d, switches %v: investigate %+v", n, on, res)
			}
			continue
		}
		if strings.HasPrefix(p.Key, "review.") {
			o.results[p.Key] = fmt.Sprintf("%s/%s", res.Status, res.Reason)
		}
	}
	for _, c := range countedCalls(t, j) {
		if record.IsPurposeTask(c) {
			o.purpose++
		} else {
			o.ceiling++
		}
	}
	return o
}

// TC-862: turning the purpose switches on never reduces what the default
// reviews under the same ceiling. At ceilings around those at which the
// default's slots, lead follow-ups and triage slots are refused
// (budget_exhausted), the run with both purpose exchanges (each using both
// its calls: a rejected answer, then the repair) ends every task but the
// whole-run investigation as the default does and counts the same calls
// against the ceiling; the purpose calls come on top of it.
func TestPurposeSwitchesKeepTheDefaultsAdmission(t *testing.T) {
	t.Parallel()
	small := func(Budget) Budget { return smallBudget }(Budget{})
	static := func(h analysis.Handler) func(*testing.T) analysis.Handler {
		return func(*testing.T) analysis.Handler { return h }
	}
	tree, files, diags := admissionTree(30, 40)
	fixtures := []ceilingFixture{
		{name: "slots", job: coverageJob, static: static(secretsStub{}), script: coverageScript, budget: small,
			observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}, ceilings: []int{15, 16, 17, 18, 19, 20, 21, 22}},
		{name: "lead follow-ups", job: func(t *testing.T) analysis.Job { return treeJob(t, chainTree(16)) }, static: static(vetStub{}),
			script: func(t *testing.T) map[string]func(int, opencode.Request) opencode.Reply {
				return (&leadsScript{asked: true}).script(t)
			},
			budget:   small,
			observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}, ceilings: []int{15, 16, 17, 18, 19, 20, 22, 24, 26}},
		{name: "triage slots", job: func(t *testing.T) analysis.Job { return treeJob(t, tree) },
			static: func(t *testing.T) analysis.Handler { return admissionStatic(t, files, diags) },
			script: func(t *testing.T) map[string]func(int, opencode.Request) opencode.Reply {
				s := triageReviewScript(t)
				s["interpret"] = func(_ int, q opencode.Request) opencode.Reply {
					return asJSON(map[string]any{"hypotheses": []map[string]any{}, "limits": []map[string]any{{"observation_ids": []string{decodeAs[interpretInput](t, q).Observations[0].ID}, "statement": "도구 메시지만으로는 영향을 판단할 수 없다."}}})
				}
				return s
			},
			budget: Budget{RequestBytes: MinRequestBytes}, observer: exampleObserver{t: t}, ceilings: []int{18, 19, 20, 21, 22}},
	}
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			t.Parallel()
			var previous map[string]string
			binding := false
			for _, n := range fx.ceilings {
				def, opt := runCeiling(t, fx, n, false), runCeiling(t, fx, n, true)
				if def.purpose != 0 || opt.purpose < record.PurposeMaxCalls || def.ceiling > n || opt.ceiling != def.ceiling {
					t.Fatalf("ceiling %d: default %d calls, with the switches %d (+%d purpose)", n, def.ceiling, opt.ceiling, opt.purpose)
				}
				for k, v := range def.results {
					if opt.results[k] != v {
						t.Errorf("ceiling %d: %s ended %s by default, %s with the switches", n, k, v, opt.results[k])
					}
				}
				// The ceiling binds in the range: a task the default was
				// refused at a lower ceiling runs at a higher one.
				for k, v := range def.results {
					if previous != nil && previous[k] != v && strings.HasPrefix(previous[k], string(domain.TaskBudgetExhausted)) {
						binding = true
					}
				}
				previous = def.results
			}
			if !binding {
				t.Fatal("the ceiling never bound the default in the range")
			}
		})
	}
}

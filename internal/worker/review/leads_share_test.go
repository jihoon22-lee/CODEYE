package review

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-1270: the lead share is a function of the ceiling alone: a tenth of it
// in whole follow-ups, one follow-up at least, none where the ceiling less the
// share could not hold the whole-run roles.
func TestLeadShareIsAFunctionOfTheCeiling(t *testing.T) {
	for ceiling, want := range map[int]int{
		record.WholeRunMaxCalls:     0,
		record.WholeRunMaxCalls + 1: 0,
		17:                          2,
		20:                          2,
		40:                          4,
		99:                          8,
		207:                         20,
		record.MaxMaxCalls:          200,
	} {
		if got := record.LeadShare(ceiling); got != want {
			t.Errorf("ceiling %d: share %d, want %d", ceiling, got, want)
		}
		if got := record.LeadShare(ceiling); got%record.LeadsMaxCalls != 0 || ceiling-got < record.WholeRunMaxCalls {
			t.Errorf("ceiling %d: share %d is not whole follow-ups or leaves the whole-run roles too few calls", ceiling, got)
		}
	}
}

// splitCalls separates the counted calls into the follow-ups' and the rest.
func splitCalls(counted []string) (lead, other int) {
	for _, k := range counted {
		if record.IsPurposeTask(k) {
			continue
		}
		if followupTask(k) {
			lead++
		} else {
			other++
		}
	}
	return lead, other
}

// TC-1271: at ceiling 99 a plan with many later slots admits follow-ups (the
// reserve of every later slot no longer decides), each while its two calls
// fit in the lead share, and none uses a call outside it; at ceiling 40 the
// share of 4 runs out after three one-call follow-ups and the next one is
// refused, in plan order, with leads_not_admitted and no call. Every other
// task ends as it does without leads, and the calls never pass the ceiling.
func TestLeadFollowupsUseTheShareThenAreRefused(t *testing.T) {
	for _, ceiling := range []int{99, 40} {
		t.Run(fmt.Sprint(ceiling), func(t *testing.T) {
			_, plan, base := chainRun(t, &leadsScript{}, 60, ceiling)
			l := &leadsScript{asked: true}
			j, _, res := chainRun(t, l, 60, ceiling)
			sameOtherTasks(t, plan, base, res)
			lead, other := splitCalls(countedCalls(t, j))
			share := record.LeadShare(ceiling)
			if lead > share || other > ceiling-share || lead+other > ceiling {
				t.Fatalf("calls: follow-ups %d of the share %d, others %d of %d", lead, share, other, ceiling-share)
			}
			var ran, refused []string
			for _, p := range plan {
				if slot, ok := record.LeadsTask(p.Key); ok && slot != "" {
					switch {
					case res[p.Key].Status == domain.TaskSucceeded:
						ran = append(ran, p.Key)
					case res[p.Key].Reason == record.ReasonLeadsNotAdmitted:
						refused = append(refused, p.Key)
					}
				}
			}
			if len(ran) == 0 || len(l.requests) != lead {
				t.Fatalf("follow-ups run %v, requests %d, calls %d", ran, len(l.requests), lead)
			}
			if ceiling == 99 && len(ran) < 4 {
				t.Fatalf("only %d follow-ups admitted at ceiling 99 with later slots planned", len(ran))
			}
			if ceiling == 40 {
				if len(ran) != 3 || len(refused) == 0 || slices.Index(plan2keys(plan), refused[0]) < slices.Index(plan2keys(plan), ran[len(ran)-1]) {
					t.Fatalf("share of 4: run %v refused %v", ran, refused)
				}
				if lead != 3 || other != ceiling-share {
					t.Fatalf("calls: follow-ups %d, others %d, want 3 and %d", lead, other, ceiling-share)
				}
			}
			counted := countedCalls(t, j)
			for _, k := range refused {
				if slices.Contains(counted, k) {
					t.Fatalf("%s refused but counted", k)
				}
			}
		})
	}
}

func plan2keys(plan []analysis.TaskSpec) []string {
	keys := make([]string, len(plan))
	for i, p := range plan {
		keys[i] = p.Key
	}
	return keys
}

// TC-1272: the slices see the ceiling less exactly the share, wherever they
// are in the plan and whether or not a follow-up ran: with more slots than
// calls, the calls outside the share fill ceiling less share (to within the
// one call no pair fits), the first and the last slot admitted alike, and the
// follow-ups' calls change nothing about which slots ran.
func TestSlicesSeeTheCeilingLessTheShare(t *testing.T) {
	const ceiling = 40
	share := record.LeadShare(ceiling)
	var done [2][]string
	for i, asked := range []bool{false, true} {
		j, plan, res := chainRun(t, &leadsScript{asked: asked}, 60, ceiling)
		_, other := splitCalls(countedCalls(t, j))
		if other > ceiling-share || other < ceiling-share-1 {
			t.Fatalf("asked %v: %d calls outside the share, want %d or %d", asked, other, ceiling-share, ceiling-share-1)
		}
		for _, p := range plan {
			if stage, _, ok := record.SliceTask(p.Key); ok && stage == record.StageInvestigate && res[p.Key].Status != domain.TaskBudgetExhausted &&
				res[p.Key].Reason != domain.ReasonNoReviewScope {
				done[i] = append(done[i], p.Key)
			}
		}
		if len(done[i]) < 2 {
			t.Fatalf("asked %v: slots run %v", asked, done[i])
		}
	}
	if !slices.Equal(done[0], done[1]) {
		t.Fatalf("slots run without leads %v, with %v", done[0], done[1])
	}
}

// ledgerDecisions runs a plan of slot units (investigate, follow-up, verify)
// through the schedule at the given parallelism and returns what each task
// decided. Main calls count against mainLimit, follow-up calls against the
// share; every follow-up that is admitted makes its calls (or none).
func ledgerDecisions(t *testing.T, slots, parallel, mainLimit, share int, followupCalls bool) map[string]string {
	t.Helper()
	keys := []string{"review.verify"}
	for i := range slots {
		s := fmt.Sprintf("s%03d", i+1)
		keys = append(keys, "review.investigate."+s, "review.leads."+s, "review.verify."+s)
	}
	sched := NewSchedule(keys)
	ctx := WithSchedule(t.Context(), sched)
	l := ledgerOf(ctx)
	j := analysis.Job{Scratch: t.TempDir()}
	var mu sync.Mutex
	out := map[string]string{}
	note := func(k string, ok bool) {
		mu.Lock()
		defer mu.Unlock()
		out[k] += fmt.Sprint(ok, ";")
	}
	sched.Run(ctx, parallel, func(i int) bool {
		k := keys[i]
		switch {
		case followupTask(k):
			ok, err := l.below(ctx, j, k, share-(record.LeadsMaxCalls-1), false)
			if err != nil {
				t.Error(err)
				return false
			}
			note(k, ok)
			for range record.LeadsMaxCalls {
				if ok && followupCalls {
					got, err := l.below(ctx, j, k, share, true)
					if err != nil || !got {
						t.Errorf("%s: admitted but refused a call: %v %v", k, got, err)
						return false
					}
				}
			}
		default:
			ok, err := l.below(ctx, j, k, mainLimit-1, false)
			if err != nil {
				t.Error(err)
				return false
			}
			note(k, ok)
			if !ok {
				return false
			}
			if _, err := l.below(ctx, j, k, mainLimit, true); err != nil {
				t.Error(err)
				return false
			}
		}
		return true
	})
	return out
}

// TC-1273: every decision of the share and of the rest is the sequential
// one at any parallelism, and a follow-up's calls change no decision of a
// task that counts against the ceiling less the share.
func TestLeadShareDecisionsAreTheSequentialOnes(t *testing.T) {
	const slots, mainLimit, share = 12, 14, 6
	want := ledgerDecisions(t, slots, 1, mainLimit, share, true)
	admitted := 0
	for k, v := range want {
		if followupTask(k) && v == "true;" {
			admitted++
		}
	}
	if admitted != share/record.LeadsMaxCalls {
		t.Fatalf("%d follow-ups admitted by the share of %d: %v", admitted, share, want)
	}
	for _, parallel := range []int{2, 4, 12} {
		for i := range 5 {
			if got := ledgerDecisions(t, slots, parallel, mainLimit, share, true); !decisionsEqual(want, got) {
				t.Fatalf("parallel %d run %d decided\n%v\nsequential\n%v", parallel, i, got, want)
			}
		}
	}
	without := ledgerDecisions(t, slots, 4, mainLimit, share, false)
	for k, v := range want {
		if !followupTask(k) && without[k] != v {
			t.Fatalf("%s decided %q with follow-up calls and %q without", k, v, without[k])
		}
	}
}

func decisionsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

package record

import (
	"strings"
	"testing"
)

// TC-1590: the record rules of the step limit: restarts follow the first
// message or the retry, at most two in a row, and match the count; the cut
// limitation matches the calls; a call marked not sent for the hold has the
// step-limit outcome and nothing sent; a recheck run's step cut is a cut
// answers step that is not the budget's.
func TestStepLimitRecordRules(t *testing.T) {
	call := func(step, outcome string) Call {
		return Call{SessionStep: step, Outcome: outcome}
	}
	steps := func(cs ...Call) []Call { return cs }
	cut := StepTimeoutOutcome
	for _, tc := range []struct {
		name  string
		calls []Call
		ok    bool
	}{
		{"first, restart, restart, follow-up", steps(call("first", cut), call("restart", cut), call("restart", cut), call("followup", "accepted")), true},
		{"retry, restart, retry follow-up", steps(call("first", "model_unavailable"), call("retry", cut), call("restart", cut), call("retry_followup", "accepted")), true},
		{"three restarts", steps(call("first", cut), call("restart", cut), call("restart", cut), call("restart", cut)), false},
		{"restart after the follow-up", steps(call("first", cut), call("followup", cut), call("restart", "accepted")), false},
		{"restart first", steps(call("restart", cut)), false},
	} {
		if got := sessionCallOrder(tc.calls); got != tc.ok {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if ValidCallProvider(Call{Outcome: "model_timeout", StepEarlier: true}) ||
		ValidCallProvider(Call{Outcome: cut, StepEarlier: true, RequestDigest: "x"}) ||
		!ValidCallProvider(Call{Outcome: cut, StepEarlier: true}) {
		t.Fatal("step-limit hold marker rules")
	}
}

// TC-1617: a session-role call that ended at its output cap
// (model_step_output_cap) may name the cap it declared, as a review request
// with model_output_incomplete does; no other outcome may. A recheck run's
// third try follows only a try with such a call, and there is no fourth.
func TestCapStopRecordRules(t *testing.T) {
	for outcome, ok := range map[string]bool{StepOutputCapOutcome: true, "model_output_incomplete": true, StepTimeoutOutcome: false, "model_answer_empty": false, OutcomeAccepted: false} {
		if got := ValidCallOutputCap(2000, outcome); got != ok {
			t.Errorf("output cap on %s: %v", outcome, got)
		}
	}
	if ValidCallOutputCap(MaxCallOutputCap+1, StepOutputCapOutcome) || !ValidCallOutputCap(0, StepOutputCapOutcome) {
		t.Fatal("output cap bounds")
	}
	call := func(step, outcome string) Call {
		return Call{Role: StageRecheck, SessionStep: step, Outcome: outcome, Run: 1, PackID: "codeye-review", PackVersion: "1.0.0",
			PackDigest: strings.Repeat("a", 64), PackFiles: []string{"common.md"}, OutputErrors: []string{}}
	}
	capped, failed := StepOutputCapOutcome, "model_unavailable"
	for _, tc := range []struct {
		name  string
		calls []Call
		ok    bool
	}{
		{"capped, capped, third try", []Call{call("questions", capped), call("questions", capped), call("questions", failed)}, true},
		{"failed, capped, third try", []Call{call("questions", failed), call("answers", capped), call("questions", failed)}, true},
		{"capped, failed, third try", []Call{call("questions", capped), call("questions", failed), call("questions", failed)}, false},
		{"third try without a cap", []Call{call("questions", failed), call("questions", failed), call("questions", failed)}, false},
		{"fourth try", []Call{call("questions", capped), call("questions", capped), call("questions", capped), call("questions", failed)}, false},
		{"second try", []Call{call("questions", StepTimeoutOutcome), call("questions", failed)}, true},
	} {
		for i := range tc.calls {
			tc.calls[i].Attempt = i + 1
		}
		r := Record{Pack: PackRef{ID: "codeye-review", Version: "1.0.0"}, Calls: tc.calls,
			Recheck: &Recheck{Runs: []RecheckRun{{Run: 1, Outcome: RunFailed, Failure: failed, Retried: true}}}}
		if err := checkRecheckCalls(r); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if RecheckMaxCalls != RecheckRuns*RecheckCapTries*len(RecheckSteps) {
		t.Fatal("call bound")
	}
}

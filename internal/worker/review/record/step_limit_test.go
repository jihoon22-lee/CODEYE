package record

import "testing"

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

package review

import (
	"context"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// effortCaller answers like inner and reports per role the effort the call
// sent, or that a set effort could not be applied.
func (c effortCaller) Exploration(scratch, role string) (bool, explore.Budget) {
	return c.inner.Exploration(scratch, role)
}

type effortCaller struct {
	inner      Caller
	effort     map[string]string
	notApplied map[string]bool
}

func (c effortCaller) Review(ctx context.Context, runner executor.Runner, q opencode.Request) opencode.Reply {
	r := c.inner.Review(ctx, runner, q)
	r.Effort, r.SettingNotApplied = c.effort[q.Role], c.notApplied[q.Role]
	return r
}

// Each call record names the effort its call sent, so a report and an
// evaluation can tell runs of different settings apart; a call without one
// keeps the record shape it had before (no effort field). A setting the
// provider could not carry is a limitation of the stage.
func TestCallRecordsCarryTheEffortSent(t *testing.T) {
	j := modulesJob(t, nil)
	caller := effortCaller{inner: &scriptedCaller{script: validScript(t)},
		effort: map[string]string{"investigate": "high"}, notApplied: map[string]bool{"verify": true}}
	_, res := runRole(t, j, vetStub{}, caller, "1.27.4")
	if res["review.investigate"].Status != domain.TaskSucceeded || res["review.verify"].Status != domain.TaskSucceeded {
		t.Fatalf("review tasks %+v %+v", res["review.investigate"], res["review.verify"])
	}
	investigate := readRecord(t, j, "investigate")
	if len(investigate.Calls) == 0 || investigate.Calls[0].Effort != "high" || slices.Contains(investigate.Limitations, opencode.LimSettingNotApplied) {
		t.Fatalf("investigate calls %+v limitations %v", investigate.Calls, investigate.Limitations)
	}
	verify := readRecord(t, j, "verify")
	if len(verify.Calls) == 0 || verify.Calls[0].Effort != "" || !slices.Contains(verify.Limitations, opencode.LimSettingNotApplied) {
		t.Fatalf("verify calls %+v limitations %v", verify.Calls, verify.Limitations)
	}
}

// A stored call names a known effort or none.
func TestCallEffortValidation(t *testing.T) {
	for effort, ok := range map[string]bool{"": true, "high": true, "max": true, "HIGH": false, "extreme": false} {
		if got := record.ValidCallEffort(effort); got != ok {
			t.Errorf("%q: %v", effort, got)
		}
	}
}

// capCaller answers like inner except for role, whose calls stop at the
// output cap: model_output_incomplete, the declared cap and effort kept.
type capCaller struct {
	inner Caller
	role  string
	// cleanupFailed: the call's process cleanup failed after the cap stop.
	cleanupFailed bool
}

func (c capCaller) Exploration(scratch, role string) (bool, explore.Budget) {
	return c.inner.Exploration(scratch, role)
}

func (c capCaller) Review(ctx context.Context, runner executor.Runner, q opencode.Request) opencode.Reply {
	if q.Role != c.role {
		return c.inner.Review(ctx, runner, q)
	}
	reply := opencode.Reply{Model: "anthropic/claude-sonnet-5-5", Effort: "xhigh", Version: opencode.Version, RequestDigest: domain.Digest([]byte(q.Instructions)),
		Cleanup: executor.CleanupConfirmed, Reason: "model_output_incomplete", OutputCap: opencode.HighEffortOutputTokens, OutputCapReached: true}
	if c.cleanupFailed {
		reply.Cleanup, reply.Reason = executor.CleanupUncertain, "recovery_required"
	}
	return reply
}

// TC-450: a call the provider stopped at its output cap fails its stage as
// before (model_output_incomplete, no retry, never success); its record
// names the cap the call declared next to the effort it sent and carries
// model_output_cap_reached, so a report tells the cause.
func TestCapStopIsRecorded(t *testing.T) {
	j := modulesJob(t, nil)
	_, res := runRole(t, j, vetStub{}, capCaller{inner: &scriptedCaller{script: validScript(t)}, role: "investigate"}, "1.27.4")
	if res["review.investigate"].Status != domain.TaskFailed || res["review.investigate"].Reason != "model_output_incomplete" {
		t.Fatalf("investigate %+v", res["review.investigate"])
	}
	investigate := readRecord(t, j, "investigate")
	if len(investigate.Calls) != 1 || investigate.Calls[0].OutputCap != opencode.HighEffortOutputTokens || investigate.Calls[0].Effort != "xhigh" ||
		investigate.Calls[0].Outcome != "model_output_incomplete" || !slices.Contains(investigate.Limitations, opencode.LimOutputCapReached) {
		t.Fatalf("investigate calls %+v limitations %v", investigate.Calls, investigate.Limitations)
	}
	// A cap stop whose cleanup then failed ends recovery_required: the mark
	// belongs to model_output_incomplete only, so the record stays valid and
	// names no cap.
	j = modulesJob(t, nil)
	_, res = runRole(t, j, vetStub{}, capCaller{inner: &scriptedCaller{script: validScript(t)}, role: "investigate", cleanupFailed: true}, "1.27.4")
	if res["review.investigate"].Reason != "recovery_required" {
		t.Fatalf("investigate %+v", res["review.investigate"])
	}
	investigate = readRecord(t, j, "investigate")
	if len(investigate.Calls) != 1 || investigate.Calls[0].OutputCap != 0 || investigate.Calls[0].Outcome != "recovery_required" ||
		slices.Contains(investigate.Limitations, opencode.LimOutputCapReached) {
		t.Fatalf("investigate calls %+v limitations %v", investigate.Calls, investigate.Limitations)
	}
	for outputCap, outcome := range map[int]string{0: "accepted", 64000: "model_output_incomplete", 65536: "model_output_incomplete"} {
		if !record.ValidCallOutputCap(outputCap, outcome) {
			t.Errorf("%d %s refused", outputCap, outcome)
		}
	}
	for outputCap, outcome := range map[int]string{64000: "accepted", 65537: "model_output_incomplete", -1: "model_output_incomplete"} {
		if record.ValidCallOutputCap(outputCap, outcome) {
			t.Errorf("%d %s accepted", outputCap, outcome)
		}
	}
}

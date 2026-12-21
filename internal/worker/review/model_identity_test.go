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

// modelNamedCaller answers like inner but reports the call as made with model.
type modelNamedCaller struct {
	inner Caller
	model string
}

func (c modelNamedCaller) Exploration(scratch, role string) (bool, explore.Budget) {
	return c.inner.Exploration(scratch, role)
}

func (c modelNamedCaller) Review(ctx context.Context, runner executor.Runner, q opencode.Request) opencode.Reply {
	r := c.inner.Review(ctx, runner, q)
	r.Model = c.model
	return r
}

// A model the operator registered under a name with spaces, ":", "@", "+" or a
// further "/" completes a review: the handler builds its call records, the
// record validation accepts them and the stage record is stored with the
// model name intact.
func TestRegisteredModelNameCompletesReview(t *testing.T) {
	for _, name := range []string{"local/Local LLM", "local/vendor/Two Words:free", "local/m@2+x"} {
		j := modulesJob(t, nil)
		caller := modelNamedCaller{inner: &scriptedCaller{script: validScript(t)}, model: name}
		_, res := runRole(t, j, vetStub{}, caller, "1.27.4")
		for _, role := range []string{"review.investigate", "review.verify"} {
			if res[role].Status != domain.TaskSucceeded {
				t.Fatalf("%s: %s %+v", name, role, res[role])
			}
		}
		rec := readRecord(t, j, "investigate")
		if len(rec.Calls) == 0 || rec.Calls[0].Model != name {
			t.Fatalf("%s: calls %+v", name, rec.Calls)
		}
	}
}

// A record its own checks refuse (here a model identity with a doubled
// space) fails with a reason that says so, not the one for a file that could
// not be written, and with the code of the part that refused it (TC-1642).
func TestRefusedRecordNamesItsReason(t *testing.T) {
	j := modulesJob(t, nil)
	caller := modelNamedCaller{inner: &scriptedCaller{script: validScript(t)}, model: "local/a  b"}
	_, res := runRole(t, j, vetStub{}, caller, "1.27.4")
	if got := res["review.investigate"]; got.Status != domain.TaskFailed || got.Reason != "review_record_invalid" ||
		!slices.Equal(got.Limitations, []string{record.LimRecordPartCall}) {
		t.Fatalf("investigate %v %v %v", got.Status, got.Reason, got.Limitations)
	}
}

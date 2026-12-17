package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1443: the agent passes the reproduction setting in the hello and the
// controller's reproduction_planned in the job; neither is a comparison
// option, and off neither appears in the claim job, the worker job or the
// hello, so their bytes are as before.
func TestReproductionFieldsReachTheWorker(t *testing.T) {
	for _, on := range []bool{false, true} {
		hello := &workerproto.Hello{}
		setModelRoles(hello, Config{ModelReviewOptions: opencode.ReviewOptions{ReproductionTests: on}})
		if hello.ModelReproductionTests != on || hello.ModelReviewOptions != nil {
			t.Fatalf("on %v: hello %v %v", on, hello.ModelReproductionTests, hello.ModelReviewOptions)
		}
		a := activeAttempt{}
		a.job.ReproductionPlanned = on
		j := (&Agent{}).buildJob(&a)
		if j.ReproductionPlanned != on {
			t.Fatalf("on %v: worker job %v", on, j.ReproductionPlanned)
		}
		for name, v := range map[string]any{"hello": hello, "claim job": a.job, "worker job": j} {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if named := strings.Contains(string(b), "reproduction"); named != on {
				t.Fatalf("on %v: the %s names the reproduction fields %v: %s", on, name, named, b)
			}
		}
	}
	var claim nodeproto.Job
	if err := json.Unmarshal([]byte(`{"reproduction_planned":true}`), &claim); err != nil || !claim.ReproductionPlanned {
		t.Fatalf("claim job %+v %v", claim, err)
	}
}

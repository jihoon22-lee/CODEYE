package review

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// A reply the client names as a JSON object without the envelope is recorded
// as output_envelope_missing, and its repair request says what was missing
// and how to return it; every other repair request keeps its text.
func TestEnvelopeMissingRepairNamesTheFault(t *testing.T) {
	j := modulesJob(t, nil)
	script := validScript(t)
	valid := script["environment"]
	script["environment"] = func(n int, q opencode.Request) opencode.Reply {
		if n == 1 {
			return opencode.Reply{Reason: "model_output_invalid", EnvelopeMissing: true}
		}
		return valid(n, q)
	}
	f := &scriptedCaller{script: script}
	_, res := runRole(t, j, vetStub{}, f, "1.27.4")
	if r := res["review.environment"]; r.Status != domain.TaskSucceeded || f.calls("environment") != 2 {
		t.Fatalf("environment %+v calls=%d", r, f.calls("environment"))
	}
	rec := readRecord(t, j, "environment")
	if len(rec.Calls) != 2 || rec.Calls[0].Outcome != callRejected || !slices.Equal(rec.Calls[0].OutputErrors, []string{"output_envelope_missing"}) {
		t.Fatalf("calls %+v", rec.Calls)
	}
	var reqs []opencode.Request
	for _, q := range f.requests {
		if q.Role == "environment" {
			reqs = append(reqs, q)
		}
	}
	if strings.Contains(reqs[0].Instructions, "without the envelope") || !strings.Contains(reqs[1].Instructions, "without the envelope") ||
		!strings.Contains(reqs[1].Instructions, "workspace_proof") || !strings.Contains(reqs[1].Instructions, "identity.txt") {
		t.Errorf("repair instructions\n%s", reqs[1].Instructions)
	}
	if got := withEnvelopeRepair("x", []string{"output_not_json"}); got != "x" {
		t.Errorf("a plain non-JSON repair changed: %q", got)
	}
	if outputCodes[codeEnvelopeMissing] != classIntegrity {
		t.Errorf("class %q", outputCodes[codeEnvelopeMissing])
	}
}

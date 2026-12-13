package review

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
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

// A reply the client rejected for the shape of its answer text is recorded
// with that shape's code, and the retry request says what the shape was; a
// reply the client named no shape for keeps output_not_json.
func TestUnreadableShapeIsRecordedAndNamedInTheRetry(t *testing.T) {
	for _, c := range []struct{ shape, code, sentence string }{
		{opencode.UnreadableCut, "output_answer_cut", "ended before its JSON object was complete"},
		{opencode.UnreadableSyntax, "output_syntax_invalid", "was not well-formed"},
		{opencode.UnreadableTextBefore, "output_text_before_answer", "text before the JSON object"},
		{opencode.UnreadableNoObject, "output_no_object", "held no JSON object"},
		{opencode.UnreadableSecondAnswer, "output_second_answer", "a second JSON object"},
		{opencode.UnreadableTextAfter, "output_text_after_answer", "text directly after"},
		{"", "output_not_json", ""},
		{"not_a_registered_shape", "output_not_json", ""},
	} {
		t.Run(c.code+"/"+c.shape, func(t *testing.T) {
			j := modulesJob(t, nil)
			script := validScript(t)
			valid := script["environment"]
			script["environment"] = func(n int, q opencode.Request) opencode.Reply {
				if n == 1 {
					return opencode.Reply{Reason: "model_output_invalid", Unreadable: c.shape}
				}
				return valid(n, q)
			}
			f := &scriptedCaller{script: script}
			_, res := runRole(t, j, vetStub{}, f, "1.27.4")
			if r := res["review.environment"]; r.Status != domain.TaskSucceeded || f.calls("environment") != 2 {
				t.Fatalf("environment %+v calls=%d", r, f.calls("environment"))
			}
			rec := readRecord(t, j, "environment")
			if len(rec.Calls) != 2 || rec.Calls[0].Outcome != callRejected || !slices.Equal(rec.Calls[0].OutputErrors, []string{c.code}) {
				t.Fatalf("calls %+v", rec.Calls)
			}
			var reqs []opencode.Request
			for _, q := range f.requests {
				if q.Role == "environment" {
					reqs = append(reqs, q)
				}
			}
			if c.sentence != "" && (strings.Contains(reqs[0].Instructions, c.sentence) || !strings.Contains(reqs[1].Instructions, c.sentence)) {
				t.Errorf("retry instructions do not name the shape\n%s", reqs[1].Instructions)
			}
			for _, sentence := range unreadableRepairRules {
				if c.sentence == "" && strings.Contains(reqs[1].Instructions, sentence) {
					t.Errorf("a plain non-JSON retry names a shape: %q", sentence)
				}
			}
			if outputCodes[c.code] != classIntegrity {
				t.Errorf("class %q", outputCodes[c.code])
			}
		})
	}
	// A shape is named only for an answer the client rejected as invalid.
	if got := notJSONCode(opencode.Reply{Reason: "model_output_incomplete", Unreadable: opencode.UnreadableCut}); got != "output_not_json" {
		t.Errorf("incomplete call named %q", got)
	}
	if got := notJSONCode(opencode.Reply{Reason: "model_output_invalid", EnvelopeMissing: true, Unreadable: opencode.UnreadableCut}); got != "output_envelope_missing" {
		t.Errorf("envelope named %q", got)
	}
}

// Only the investigate requests keep the null their contract asks for
// ("contract_probe"); every other role keeps nothing.
func TestInvestigateRequestsKeepTheProbeNull(t *testing.T) {
	if got := keepNull(record.StageInvestigate); !slices.Equal(got, []string{"contract_probe"}) {
		t.Errorf("investigate keeps %v", got)
	}
	for _, role := range []string{record.StageVerify, record.StageDocuments, record.StageEnvironment, record.StageInterpret} {
		if got := keepNull(role); got != nil {
			t.Errorf("%s keeps %v", role, got)
		}
	}
	j := modulesJob(t, nil)
	f := &scriptedCaller{script: validScript(t)}
	runRole(t, j, vetStub{}, f, "1.27.4")
	seen := map[string]bool{}
	for _, q := range f.requests {
		seen[q.Role] = true
		if want := keepNull(q.Role); !slices.Equal(q.KeepNull, want) {
			t.Errorf("%s request keeps %v, want %v", q.Role, q.KeepNull, want)
		}
	}
	if !seen[record.StageInvestigate] {
		t.Fatalf("no investigate request among %v", seen)
	}
	if !strings.Contains(investigateProbeContract, `"contract_probe"`) || !strings.Contains(investigateProbeContract, "to null") {
		t.Error("the probe contract no longer asks for a null contract_probe; update keepNull")
	}
}

package opencode

import "testing"

// An answer that is one JSON object with neither envelope member is named as
// such and still rejected; any object that holds a member, a wrong proof and
// a non-object answer keep their reasons, and the proof is never compared or
// filled in for the bare result.
func TestEnvelopeMissingNamed(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"bare result", `{"candidates":[{"id":"c1"}]}`, answerWithoutEnvelope},
		{"fenced bare result", "```json\n" + `{"verifications":[]}` + "\n```", answerWithoutEnvelope},
		{"empty object", `{}`, answerWithoutEnvelope},
		{"proof only", `{"workspace_proof":"proof"}`, "model_output_invalid"},
		{"result only", `{"result":{"k":1}}`, reasonProofMismatch},
		{"wrong proof", `{"workspace_proof":"other","result":{"k":1}}`, reasonProofMismatch},
		{"array", `[{"k":1}]`, "model_output_invalid"},
		{"text", `no object`, "model_output_invalid"},
	} {
		out, _, reason := collectAnswer([]byte(tc.answer), "proof")
		if reason != tc.want || out != nil {
			t.Errorf("%s: got %q %s, want %q", tc.name, reason, out, tc.want)
		}
	}
}

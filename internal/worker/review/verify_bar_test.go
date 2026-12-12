package review

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-1311: the verify request carries a candidate's claim (ID, origin,
// title, condition, counterpoint, citations, observations) and not the
// author's account of how the failure happens, its impact or its fix; the
// verify record keeps every candidate whole.
func TestVerifyRequestCarriesTheClaimOnly(t *testing.T) {
	j := modulesJob(t, nil)
	script := validScript(t)
	valid := script["verify"]
	seen := 0
	script["verify"] = func(n int, q opencode.Request) opencode.Reply {
		var in struct {
			Candidates []map[string]json.RawMessage `json:"candidates"`
		}
		if err := json.Unmarshal(q.Input, &in); err != nil {
			t.Fatal(err)
		}
		for _, c := range in.Candidates {
			seen++
			for _, field := range []string{"mechanism", "impact", "improvement"} {
				if _, ok := c[field]; ok {
					t.Errorf("the verify request carries the candidate's %s", field)
				}
			}
			for _, field := range []string{"id", "origin", "title", "condition", "counterpoint", "evidence_ids"} {
				if _, ok := c[field]; !ok {
					t.Errorf("the verify request lacks the candidate's %s", field)
				}
			}
		}
		return valid(n, q)
	}
	runRole(t, j, vetStub{obs: gatewayObservation}, &scriptedCaller{script: script}, "1.27.4")
	if seen == 0 {
		t.Fatal("no candidate reached the verify request")
	}
	inv, intr, v := readRecord(t, j, "investigate"), readRecord(t, j, "interpret"), readRecord(t, j, "verify")
	want := append(slices.Clone(inv.Candidates), intr.Candidates...)
	if len(v.Candidates) != len(want) {
		t.Fatalf("verify record keeps %d of %d candidates", len(v.Candidates), len(want))
	}
	for i, c := range v.Candidates {
		if !reflect.DeepEqual(c.CandidateText, want[i].CandidateText) || c.Impact == "" || c.Improvement == "" || c.Mechanism == "" {
			t.Fatalf("verify record candidate %d is not whole: %+v", i, c)
		}
	}
}

// TC-1312: restatesDiagnostic decides from structured data alone. A supported
// verdict of a triage or interpret candidate restates its diagnostics when
// every code or test range it cites holds the line of one of them; one range
// beside them (another line, another file, a test) is enough. Document
// ranges do not count. Investigate candidates, other verdicts and candidates
// whose diagnostics carry no location are not judged.
func TestRestatesDiagnostic(t *testing.T) {
	catalog := map[string]record.Excerpt{
		"at":      {ID: "at", Path: "a.go", Start: 10, End: 20, Kind: "code"},
		"narrow":  {ID: "narrow", Path: "a.go", Start: 15, End: 15, Kind: "code"},
		"beside":  {ID: "beside", Path: "a.go", Start: 21, End: 30, Kind: "code"},
		"other":   {ID: "other", Path: "b.go", Start: 15, End: 15, Kind: "code"},
		"test":    {ID: "test", Path: "a_test.go", Start: 1, End: 9, Kind: "test"},
		"doc":     {ID: "doc", Path: "README.md", Start: 1, End: 5, Kind: "document"},
		"second":  {ID: "second", Path: "a.go", Start: 40, End: 44, Kind: "code"},
		"between": {ID: "between", Path: "a.go", Start: 16, End: 39, Kind: "code"},
	}
	obs := []record.ObservationRef{
		{ID: "o1", Path: "a.go", StartLine: 15},
		{ID: "o2", Path: "a.go", StartLine: 42},
		{ID: "o3"},
	}
	triage := func(ids ...string) record.Candidate {
		return record.Candidate{Origin: record.StageTriage, ObservationIDs: ids}
	}
	supported := func(ids ...string) record.Verification {
		return record.Verification{Verdict: record.VerdictSupported, SupportingEvidence: ids}
	}
	for _, c := range []struct {
		name string
		c    record.Candidate
		v    record.Verification
		want bool
	}{
		{"only the diagnostic's range", triage("o1"), supported("at"), true},
		{"the diagnostic's line alone", triage("o1"), supported("narrow", "at"), true},
		{"a document beside it", triage("o1"), supported("at", "doc"), true},
		{"every range holds one of two diagnostics", triage("o1", "o2"), supported("at", "second"), true},
		{"a line beside the diagnostic", triage("o1"), supported("at", "beside"), false},
		{"another file", triage("o1"), supported("at", "other"), false},
		{"a test", triage("o1"), supported("at", "test"), false},
		{"a range between two diagnostics holds neither line", triage("o1", "o2"), supported("at", "between"), false},
		{"interpret", record.Candidate{Origin: record.StageInterpret, ObservationIDs: []string{"o1"}}, supported("at"), true},
		{"investigate", record.Candidate{Origin: record.StageInvestigate, ObservationIDs: []string{"o1"}}, supported("at"), false},
		{"refuted", triage("o1"), record.Verification{Verdict: record.VerdictRefuted, SupportingEvidence: []string{"at"}}, false},
		{"no located diagnostic", triage("o3"), supported("at"), false},
	} {
		if got := restatesDiagnostic(c.c, c.v, catalog, obs); got != c.want {
			t.Errorf("%s: restates %v, want %v", c.name, got, c.want)
		}
	}
	held := heldAtDiagnostic(record.Verification{Verdict: record.VerdictSupported, Category: "correctness", Severity: "high", SeverityReason: "근거", Impact: "영향", SupportingEvidence: []string{"at"},
		ValidConditions: []string{"c"}, InvalidConditions: []string{}, Counterevidence: []string{}, UnresolvedAssumptions: []string{}, NextVerification: []string{"n"}, Limitations: []string{}})
	if held.Verdict != record.VerdictInconclusive || held.Severity != "high" || !slices.Equal(held.Limitations, []string{record.LimSupportAtDiagnostic}) ||
		!slices.Equal(held.UnresolvedAssumptions, []string{heldAtDiagnosticAssumption}) || !slices.Equal(held.SupportingEvidence, []string{"at"}) {
		t.Fatalf("held %+v", held)
	}
	if err := record.CheckVerification(held, catalog); err != nil {
		t.Fatalf("held verdict is no valid verification: %v", err)
	}
	kept := heldAtDiagnostic(record.Verification{Verdict: record.VerdictSupported, UnresolvedAssumptions: []string{"모델의 가정"}})
	if !slices.Equal(kept.UnresolvedAssumptions, []string{"모델의 가정"}) {
		t.Fatalf("the model's assumption was replaced: %v", kept.UnresolvedAssumptions)
	}
}

// TC-1313: the verify contract and the verify role instructions name the bar
// the platform applies (lines outside the diagnostics' lines, the
// limitation code) and the only fields a verification takes.
func TestVerifyInstructionsNameTheBar(t *testing.T) {
	role := string(mustRead(t, "../../../prompts/review/verify.md"))
	for _, want := range []string{record.LimSupportAtDiagnostic, "`mechanism`·`evidence_ids`·`*_note`"} {
		if !strings.Contains(role, want) {
			t.Errorf("verify.md does not name %s", want)
		}
	}
	for _, want := range []string{"outside its diagnostics' lines", "else the platform records inconclusive", "never add mechanism, evidence_ids or a *_note field"} {
		if !strings.Contains(verifyContract, want) {
			t.Errorf("the verify contract does not say %q", want)
		}
	}
}

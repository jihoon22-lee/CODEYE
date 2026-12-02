package report

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Stored reports and review records from before the effort field (no
// effort anywhere) still decode, validate and render, without an effort.
func TestReportsAndRecordsWithoutEffortStillRead(t *testing.T) {
	for _, path := range []string{"../../examples/report.json"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(`"effort"`)) {
			t.Fatalf("%s is not an older report", path)
		}
		r := storedExample(t, path)
		if err := ValidateReport(r); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
		html, err := RenderHTML(r, "sha256:"+strings.Repeat("0", 64), Korean)
		if err != nil || len(md) == 0 || bytes.Contains(md, []byte("effort `")) || bytes.Contains(html, []byte("effort <code>")) {
			t.Fatalf("%s: render %v", path, err)
		}
	}
	// exampleStages decodes the stored review records (no effort) with the
	// strict decoder; the composed calls have no effort.
	states, base := exampleStages(t)
	r, _, _ := compose(states, base)
	if len(r.Coverage.ReviewCalls) == 0 {
		t.Fatal("no review calls")
	}
	for _, c := range r.Coverage.ReviewCalls {
		if c.Effort != "" {
			t.Fatalf("call %+v", c)
		}
	}
}

// The report validator takes only the effort levels the schema allows.
func TestReportValidatorChecksTheEffort(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Coverage.ReviewCalls[0].Effort = "high"
	if err := ValidateReport(r); err != nil {
		t.Fatal(err)
	}
	r.Coverage.ReviewCalls[0].Effort = "extreme"
	if err := ValidateReport(r); err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatalf("an unknown effort validated: %v", err)
	}
}

// A call that sent a reasoning effort shows it in the report's call list
// and its Markdown; a call that sent none keeps the earlier shape (no
// effort field), so reports of records without the field read as before.
func TestReviewCallsCarryTheEffortSent(t *testing.T) {
	states, base := exampleStages(t)
	states["review.investigate"].reviewResult.Record.Calls[0].Effort = "high"
	r, _, _ := compose(states, base)
	var withEffort, without int
	for _, c := range r.Coverage.ReviewCalls {
		switch {
		case c.Role == "investigate" && c.Effort == "high":
			withEffort++
		case c.Effort == "":
			without++
		default:
			t.Fatalf("unexpected call %+v", c)
		}
	}
	if withEffort != 1 || without == 0 {
		t.Fatalf("calls with effort %d, without %d", withEffort, without)
	}
	raw, err := json.Marshal(r.Coverage.ReviewCalls)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte(`"effort"`)) != 1 {
		t.Fatalf("effort fields: %s", raw)
	}
	var md strings.Builder
	mdAIReview(func(s ...string) { md.WriteString(strings.Join(s, "") + "\n") }, r, Korean, "## ")
	if !strings.Contains(md.String(), "effort `high`") || strings.Count(md.String(), "effort `") != 1 {
		t.Fatalf("markdown lacks the effort: %s", md.String())
	}
}

// TC-450: the output cap of a call stopped at that cap reaches the report's
// call list and its Markdown and HTML; the validator takes it only on such
// a call, and no other call carries the field.
func TestReviewCallsCarryTheCapReached(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	if bytes.Contains(must(json.Marshal(r)), []byte(`"output_cap"`)) {
		t.Fatal("the stored report already has an output cap")
	}
	c := &r.Coverage.ReviewCalls[0]
	c.OutputCap, c.Effort = 64000, "xhigh"
	if err := ValidateReport(r); err == nil || !strings.Contains(err.Error(), "output cap") {
		t.Fatalf("a cap on a call that did not stop there validated: %v", err)
	}
	c.Outcome = "model_output_incomplete"
	if err := ValidateReport(r); err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
	html, err := RenderHTML(r, "sha256:"+strings.Repeat("0", 64), Korean)
	if err != nil || !bytes.Contains(md, []byte("출력 상한 `64000` 소진")) || !bytes.Contains(html, []byte("출력 상한 <code>64000</code> 소진")) {
		t.Fatalf("render %v", err)
	}
	states, base := exampleStages(t)
	call := &states["review.investigate"].reviewResult.Record.Calls[0]
	call.OutputCap = 64000
	composed, _, _ := compose(states, base)
	raw := must(json.Marshal(composed.Coverage.ReviewCalls))
	if bytes.Count(raw, []byte(`"output_cap":64000`)) != 1 {
		t.Fatalf("output caps: %s", raw)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

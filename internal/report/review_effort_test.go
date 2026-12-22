package report

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// A stored report from before the effort field (no effort anywhere) still
// decodes, validates and renders, without an effort.
func TestReportsWithoutEffortStillRead(t *testing.T) {
	for _, path := range []string{"../../examples/report.json"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(`"effort"`)) {
			t.Fatalf("%s is not an older report", path)
		}
		r := storedExample(t, path)
		if err := ValidateBuilt(r); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
		html, err := RenderHTML(r, "sha256:"+strings.Repeat("0", 64), Korean)
		if err != nil || len(md) == 0 || bytes.Contains(md, []byte("effort `")) || bytes.Contains(html, []byte("effort <code>")) {
			t.Fatalf("%s: render %v", path, err)
		}
	}
}

// The report validator takes only the effort levels the schema allows.
func TestReportValidatorChecksTheEffort(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Coverage.ReviewCalls[0].Effort = "high"
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean); bytes.Count(md, []byte("effort `high`")) != 1 || bytes.Count(md, []byte("effort `")) != 1 {
		t.Fatal("the Markdown does not name the effort of the one call that sent it")
	}
	r.Coverage.ReviewCalls[0].Effort = "extreme"
	if err := ValidateBuilt(r); err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatalf("an unknown effort validated: %v", err)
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
	if err := ValidateBuilt(r); err == nil || !strings.Contains(err.Error(), "output cap") {
		t.Fatalf("a cap on a call that did not stop there validated: %v", err)
	}
	c.Outcome = "model_output_incomplete"
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(r, "sha256:"+strings.Repeat("0", 64), Korean)
	html, err := RenderHTML(r, "sha256:"+strings.Repeat("0", 64), Korean)
	if err != nil || !bytes.Contains(md, []byte("출력 상한 `64000` 소진")) || !bytes.Contains(html, []byte("출력 상한 <code>64000</code> 소진")) {
		t.Fatalf("render %v", err)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

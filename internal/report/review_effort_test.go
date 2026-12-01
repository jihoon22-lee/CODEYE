package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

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

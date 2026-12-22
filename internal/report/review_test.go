package report

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// A review artifact's decoder and a call's purpose are read only on a
// builder that wrote them.
func TestWorkflowReviewNeedsItsBuilder(t *testing.T) {
	r := exampleReport(t)
	atBuilder(&r, "13")
	fileOnlyLedgerForTest(&r)
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("legacy document record invalid: %v", err)
	}
	i := slices.IndexFunc(r.Artifacts, func(a Artifact) bool {
		return deref(a.TaskKey) == "review.documents" && a.MediaType == record.MediaType
	})
	if i < 0 {
		t.Fatal("report example lacks document artifact")
	}
	name := reviewRecordKey(record.SchemaVersionWorkflow).String()
	oldDecoder := r.Artifacts[i].Decoder
	r.Artifacts[i].Decoder = &name
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("old builder claimed a new artifact decoder")
	}
	atBuilder(&r, BuilderVersion)
	overview := currentOverview(r)
	r.Overview = &overview
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("current builder cannot read workflow artifact: %v", err)
	}
	docCall := slices.IndexFunc(r.Coverage.ReviewCalls, func(c ReviewCall) bool { return c.TaskKey == "review.documents" })
	if docCall < 0 {
		t.Fatal("missing primary documents call")
	}
	supplement := r.Coverage.ReviewCalls[docCall]
	supplement.Purpose = record.WorkflowSelectionPurpose
	r.Coverage.ReviewCalls = append(r.Coverage.ReviewCalls, supplement)
	countAddedCallForTest(&r)
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("current builder cannot read workflow call: %v", err)
	}
	const label = "HTTP 경로 보충 선택"
	if md := string(RenderMarkdownAt(r, strings.Repeat("0", 64), Korean, DetailFull)); !strings.Contains(md, label) {
		t.Fatal("workflow call purpose is missing from Markdown details")
	}
	if html, err := RenderHTMLAt(r, strings.Repeat("0", 64), Korean, DetailFull); err != nil || !bytes.Contains(html, []byte(label)) {
		t.Fatalf("workflow call purpose is missing from HTML details: %v", err)
	}
	r.Artifacts[i].Decoder = oldDecoder
	atBuilder(&r, "13")
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("old builder claimed a new purpose for a call")
	}
}

// A plan without a required review task is not_performed, however many
// optional roles succeeded or were skipped.
func TestNoRequiredReviewTaskIsNotPerformed(t *testing.T) {
	no := "no_environment_gap"
	states := map[string]*taskState{
		"review.environment": {facts: TaskFacts{Key: "review.environment", Status: "skipped_policy", Reason: &no}},
		"review.interpret":   {facts: TaskFacts{Key: "review.interpret", Status: "succeeded"}},
	}
	ai := decideAIReview(states)
	if ai.Status != AIReviewNotPerformed || ai.Reason == nil || *ai.Reason != "review_tasks_not_planned" || len(ai.RequiredTasks) != 0 || len(ai.OptionalTasks) != 2 {
		t.Fatalf("%+v", ai)
	}
	if ai.OptionalTasks[0].Result != "skipped" || *ai.OptionalTasks[0].Reason != no {
		t.Fatalf("%+v", ai.OptionalTasks[0])
	}
	// A required role that was skipped is not accepted.
	states["review.verify"] = &taskState{facts: TaskFacts{Key: "review.verify", Status: "skipped_policy", Required: true}}
	if ai = decideAIReview(states); ai.Status != AIReviewNotPerformed || ai.RequiredTasks[0].Result != "skipped" {
		t.Fatalf("%+v", ai)
	}
}

package report

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// reviewRow is one review task of a run built by reviewRun.
type reviewRow struct {
	key, status, reason string
	required            bool
}

// reviewRun is the go vet fixture plus review task rows without records,
// each with its reason in the task facts and the result manifest.
func reviewRun(t *testing.T, rows ...reviewRow) *fixture {
	t.Helper()
	specs := []taskSpec{goVet(t)}
	for _, x := range rows {
		specs = append(specs, taskSpec{key: x.key, status: x.status, required: x.required})
	}
	f := newFixture(t, specs...)
	var rm analysis.ResultManifest
	if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	for _, x := range rows {
		if x.reason == "" {
			continue
		}
		reason := x.reason
		for i := range f.in.Tasks {
			if f.in.Tasks[i].Key == x.key {
				f.in.Tasks[i].Reason = &reason
			}
		}
		for i := range rm.Tasks {
			if rm.Tasks[i].Key == x.key {
				rm.Tasks[i].Reason = &reason
			}
		}
	}
	f.setManifest(t, rm)
	return f
}

// noModelRows are the review tasks of a run on an agent without a model:
// the shape a real run records (the scope reads no model and succeeds, the
// verification waits on the investigation).
func noModelRows(reason string) []reviewRow {
	status := "unsupported"
	if reason == "model_source_not_approved" || reason == "model_review_not_offered" {
		status = "skipped_policy"
	}
	follow := func(r string) string {
		if status == "skipped_policy" {
			return reason
		}
		return r
	}
	return []reviewRow{
		{key: "review.documents", status: status, reason: reason, required: true},
		{key: "review.environment", status: status, reason: reason},
		{key: "review.investigate", status: status, reason: reason, required: true},
		{key: "review.investigate.s001", status: status, reason: reason},
		{key: "review.investigate.s002", status: "skipped_policy", reason: follow("no_review_scope")},
		{key: "review.leads.s001", status: "skipped_policy", reason: follow("dependency_failed")},
		{key: "review.triage.t001", status: status, reason: reason},
		{key: "review.verify.t001", status: "skipped_policy", reason: follow("dependency_failed")},
		{key: "review.verify", status: "skipped_policy", reason: follow("dependency_failed"), required: true},
		{key: "review.contract", status: "skipped_policy", reason: follow("dependency_failed")},
		{key: "review.scope", status: "succeeded"},
	}
}

// TC-1516: a run whose AI review was not requested (no model on the agent,
// or the source not approved for the model) completes when the rest
// succeeded: not_requested with no reason, no required_task_not_succeeded
// or ai_review_not_performed, the conclusion from the items to check first.
func TestRunWithoutRequestedAIReviewCompletes(t *testing.T) {
	for _, reason := range []string{"model_not_configured", "model_source_not_approved"} {
		r := build(t, reviewRun(t, noModelRows(reason)...).in, mustRegistry(t))
		if r.Status != StatusCompleted || r.Coverage.AIReview.Status != AIReviewNotRequested || r.Coverage.AIReview.Reason != nil {
			t.Fatalf("%s: %s %+v %v", reason, r.Status, r.Coverage.AIReview, r.Limitations)
		}
		for _, l := range []string{LimRequiredTaskIncomplete, LimAIReviewNotPerformed, LimAIReviewPartial} {
			if has(r.Limitations, l) {
				t.Fatalf("%s: limitation %s: %v", reason, l, r.Limitations)
			}
		}
		// The structured report keeps every required review task with its
		// result and reason.
		if len(r.Coverage.AIReview.RequiredTasks) != 3 || r.Coverage.AIReview.RequiredTasks[0].Result == "accepted" {
			t.Fatalf("%s: required tasks %+v", reason, r.Coverage.AIReview.RequiredTasks)
		}
		if len(r.Overview.Opening.Actions) == 0 || r.QualityVerdict != VerdictAttention {
			t.Fatalf("%s: verdict %s with items %v", reason, r.QualityVerdict, r.Overview.Opening.Actions)
		}
		for _, a := range r.Overview.Attention {
			if a.Code == "model_review_not_performed" || a.Code == "review_scope_not_sent" || a.Code == "review_primary_not_sent" {
				t.Fatalf("%s: attention %s", reason, a.Code)
			}
		}
		if AIReviewRan(r) {
			t.Fatalf("%s: the AI review counts as run", reason)
		}
		md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
		line := Korean.Label("reading.ai_not_requested")
		if reason == "model_not_configured" {
			line = Korean.Label("reading.ai_not_requested_no_model")
		}
		if !strings.Contains(md, "| AI 코드 검토 | "+mdText(line)+" |") {
			t.Fatalf("%s: markdown does not say the AI review was not part of the run", reason)
		}
	}
}

// TC-1516: without items to check first a completed run without a
// requested AI review concludes no_actionable_findings.
func TestRunWithoutRequestedAIReviewAndNothingToCheck(t *testing.T) {
	f := reviewRun(t, noModelRows("model_not_configured")...)
	f.rewriteDoc(t, func(d map[string]any) {
		d["observations"] = []any{}
		d["parse"].(map[string]any)["observations"] = 0
		d["outcome"].(map[string]any)["exit_class"] = "success_without_findings"
		for _, item := range d["inventory"].([]any) {
			if pkg := item.(map[string]any); pkg["state"] == "analyzed_with_findings" {
				pkg["state"] = "analyzed_clean"
			}
		}
		counts := d["coverage"].(map[string]any)["packages"].(map[string]any)
		counts["analyzed_clean"] = 2
		delete(counts, "analyzed_with_findings")
	})
	r := build(t, f.in, mustRegistry(t))
	if r.Status != StatusCompleted || len(r.Overview.Opening.Actions) != 0 || r.QualityVerdict != VerdictNoActionable {
		t.Fatalf("%s %s %v %v", r.Status, r.QualityVerdict, r.Overview.Opening.Actions, r.Limitations)
	}
	if r.Overview.Opening.Lead != OpeningLeadNoneFound {
		t.Fatalf("lead %s", r.Overview.Opening.Lead)
	}
}

// TC-1517: a requested AI review that did not happen stays partial: a model
// set but unusable, the administrator withholding it, a provider failure.
func TestRequestedAIReviewThatFailedStaysPartial(t *testing.T) {
	cases := map[string][]reviewRow{
		"unusable":  noModelRows("model_configuration_unusable"),
		"withheld":  noModelRows("model_review_not_offered"),
		"budget":    append(noModelRows("model_not_configured"), reviewRow{key: "review.investigate.s003", status: "budget_exhausted", reason: "review_budget_exhausted"}),
		"provider":  {{key: "review.investigate", status: "failed", reason: "model_unavailable", required: true}, {key: "review.verify", status: "skipped_policy", reason: "dependency_failed", required: true}},
		"not_known": {{key: "review.investigate", status: "unsupported", reason: "opencode_version_unsupported", required: true}},
	}
	for name, rows := range cases {
		r := build(t, reviewRun(t, rows...).in, mustRegistry(t))
		if r.Status != StatusPartial || r.Coverage.AIReview.Status != AIReviewNotPerformed || !has(r.Limitations, LimRequiredTaskIncomplete) ||
			!has(r.Limitations, LimAIReviewNotPerformed) || r.QualityVerdict == VerdictNoActionable {
			t.Fatalf("%s: %s %s %s %v", name, r.Status, r.Coverage.AIReview.Status, r.QualityVerdict, r.Limitations)
		}
	}
}

// TC-1518: every other cause of partial stays: a static analysis gap and a
// required tool task that did not succeed.
func TestRunWithoutRequestedAIReviewKeepsOtherGaps(t *testing.T) {
	gap := reviewRun(t, append(noModelRows("model_not_configured"), reviewRow{key: "pack-gap.python", status: "unsupported", reason: "analyzer_pack_missing"})...)
	r := build(t, gap.in, mustRegistry(t))
	if r.Status != StatusPartial || r.Coverage.AIReview.Status != AIReviewNotRequested || !has(r.Limitations, "static_analysis_gap:python") || has(r.Limitations, LimRequiredTaskIncomplete) {
		t.Fatalf("gap: %s %s %v", r.Status, r.Coverage.AIReview.Status, r.Limitations)
	}
	tool := reviewRun(t, append(noModelRows("model_not_configured"), reviewRow{key: "staticcheck", status: "failed", reason: "tool_failed", required: true})...)
	r = build(t, tool.in, mustRegistry(t))
	if r.Status != StatusPartial || r.Coverage.AIReview.Status != AIReviewNotRequested || !has(r.Limitations, LimRequiredTaskIncomplete) {
		t.Fatalf("tool: %s %s %v", r.Status, r.Coverage.AIReview.Status, r.Limitations)
	}
	// A partial report keeps the earlier conclusion rules.
	if r.QualityVerdict != VerdictInconclusive {
		t.Fatalf("tool: a partial report concludes %s", r.QualityVerdict)
	}
}

// TC-1519: validation re-checks the rule on save and on read. not_requested
// must follow the review task rows from builder AIReviewOptionalSince, and a
// revision of an earlier builder keeps the earlier rule (completed needs a
// performed AI review).
func TestNotRequestedValidation(t *testing.T) {
	r := build(t, reviewRun(t, noModelRows("model_not_configured")...).in, mustRegistry(t))
	forged := r
	forged.Coverage.AIReview.Status, forged.Coverage.AIReview.Reason = AIReviewNotPerformed, strPtr("review_results_not_accepted")
	if err := ValidateStored(forged); err == nil {
		t.Fatal("not_performed accepted for a run that did not request the review")
	}
	old := r
	old.Builder.Version = "38"
	if err := ValidateStored(old); err == nil || !strings.Contains(err.Error(), "completed report") {
		t.Fatalf("a builder-38 revision completed without a performed AI review: %v", err)
	}
	failed := build(t, reviewRun(t, noModelRows("model_configuration_unusable")...).in, mustRegistry(t))
	failed.Coverage.AIReview.Status, failed.Coverage.AIReview.Reason = AIReviewNotRequested, nil
	failed.Status = StatusCompleted
	if err := ValidateStored(failed); err == nil {
		t.Fatal("a failed review passed as not requested")
	}
}

// TC-1520: the SARIF run notification of an AI review that was not
// requested is a note, not a warning.
func TestSARIFNotRequestedIsANote(t *testing.T) {
	r := build(t, reviewRun(t, noModelRows("model_not_configured")...).in, mustRegistry(t))
	out, err := RenderSARIF(r, strings.Repeat("0", 64), Korean)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Runs []struct {
			Invocations []struct {
				Notifications []struct {
					Descriptor struct{ ID string } `json:"descriptor"`
					Level      string              `json:"level"`
				} `json:"toolExecutionNotifications"`
			} `json:"invocations"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, inv := range doc.Runs[0].Invocations {
		for _, n := range inv.Notifications {
			if n.Descriptor.ID == "ai_review_not_requested" {
				found = true
				if n.Level != "note" {
					t.Fatalf("level %s", n.Level)
				}
			}
		}
	}
	if !found {
		t.Fatalf("no ai_review_not_requested notification:\n%s", out)
	}
}

// TC-1519: the stored example of a completed run without a requested AI
// review (testdata/report-not-requested.json) is what the builder writes;
// the bundle checks and the web read it. CODEYE_UPDATE_EXAMPLES=1 rewrites it.
func TestNotRequestedStoredExample(t *testing.T) {
	r := build(t, reviewRun(t, noModelRows("model_not_configured")...).in, mustRegistry(t))
	got, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const name = "testdata/report-not-requested.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(name, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what the builder writes; rerun with CODEYE_UPDATE_EXAMPLES=1", name)
	}
	stored, err := Unmarshal(want)
	if err != nil || stored.Status != StatusCompleted || stored.Coverage.AIReview.Status != AIReviewNotRequested {
		t.Fatalf("stored example: %v %s %s", err, stored.Status, stored.Coverage.AIReview.Status)
	}
}

// TC-1523: a review call that went out makes the AI review requested
// whatever the task rows say: the rule needs zero sent calls, so a run whose
// rows look like "no model" but that sent a call is partial, and a stored
// not_requested report listing a sent call is rejected.
func TestSentCallIsARequestedReview(t *testing.T) {
	str := func(s string) *string { return &s }
	states := map[string]*taskState{
		"review.investigate": {facts: TaskFacts{Key: "review.investigate", Status: "unsupported", Reason: str("model_not_configured"), Required: true}},
		"review.verify":      {facts: TaskFacts{Key: "review.verify", Status: "skipped_policy", Reason: str("dependency_failed"), Required: true}},
	}
	if got := decideAIReview(states, nil); got.Status != AIReviewNotRequested {
		t.Fatalf("no call: %s", got.Status)
	}
	sent := []ReviewCall{{Role: "investigate", RequestDigest: strings.Repeat("a", 64), Outcome: "model_unavailable"}}
	got := decideAIReview(states, sent)
	if got.Status != AIReviewNotPerformed || decideStatus("", true, false, got.Status) != StatusPartial {
		t.Fatalf("sent call: %s", got.Status)
	}
	// A call that was never sent (no request digest) changes nothing.
	if got := decideAIReview(states, []ReviewCall{{Role: "investigate", Outcome: "model_not_configured"}}); got.Status != AIReviewNotRequested {
		t.Fatalf("unsent call: %s", got.Status)
	}
	r := build(t, reviewRun(t, noModelRows("model_not_configured")...).in, mustRegistry(t))
	r.Coverage.ReviewCalls = append(r.Coverage.ReviewCalls, ReviewCall{Role: "investigate", TaskKey: "review.investigate", RequestDigest: strings.Repeat("a", 64), Outcome: "model_unavailable"})
	if err := ValidateStored(r); err == nil || !strings.Contains(err.Error(), "not_requested") {
		t.Fatalf("a completed not_requested report with a sent call: %v", err)
	}
}

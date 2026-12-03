package report

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type sarifDoc struct {
	Schema  string `json:"$schema"`
	Version string `json:"version"`
	Runs    []struct {
		Tool struct {
			Driver struct {
				Name          string                `json:"name"`
				Rules         []struct{ ID string } `json:"rules"`
				Notifications []struct{ ID string } `json:"notifications"`
			} `json:"driver"`
		} `json:"tool"`
		Invocations []struct {
			ExecutionSuccessful        bool `json:"executionSuccessful"`
			ToolExecutionNotifications []struct {
				Descriptor struct {
					ID    string `json:"id"`
					Index int    `json:"index"`
				} `json:"descriptor"`
				Level      string         `json:"level"`
				Properties map[string]any `json:"properties"`
			} `json:"toolExecutionNotifications"`
		} `json:"invocations"`
		VersionControlProvenance []struct {
			RepositoryURI string `json:"repositoryUri"`
			RevisionID    string `json:"revisionId"`
		} `json:"versionControlProvenance"`
		Results []struct {
			RuleID    string `json:"ruleId"`
			RuleIndex int    `json:"ruleIndex"`
			Kind      string `json:"kind"`
			Level     string `json:"level"`
			Message   struct {
				Text string `json:"text"`
			} `json:"message"`
			Locations []struct {
				PhysicalLocation struct {
					ArtifactLocation struct {
						URI       string `json:"uri"`
						URIBaseID string `json:"uriBaseId"`
					} `json:"artifactLocation"`
					Region *struct {
						StartLine int `json:"startLine"`
						EndLine   int `json:"endLine"`
					} `json:"region"`
				} `json:"physicalLocation"`
			} `json:"locations"`
			RelatedLocations    []map[string]any  `json:"relatedLocations"`
			PartialFingerprints map[string]string `json:"partialFingerprints"`
			Suppressions        []map[string]any  `json:"suppressions"`
			Properties          map[string]any    `json:"properties"`
		} `json:"results"`
	} `json:"runs"`
}

// sarifOf renders r (projected with or without code) the way the API does.
func sarifOf(t *testing.T, stored Report, includeCode bool) ([]byte, sarifDoc) {
	t.Helper()
	doc := Project(stored, includeCode)
	// Tests that edit a stored example (a disposition, a location) make a
	// report the validator would refuse; the digest is then over plain JSON.
	canonical, err := Marshal(doc)
	if err != nil {
		if canonical, err = json.Marshal(doc); err != nil {
			t.Fatal(err)
		}
	}
	out, err := RenderSARIF(doc, Digest(canonical), Korean)
	if err != nil {
		t.Fatal(err)
	}
	var parsed sarifDoc
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatal(err)
	}
	return out, parsed
}

// checkSARIFRules checks what the schema cannot: the rule and descriptor
// indexes point at the IDs the results name, every kind other than "fail"
// has level "none", and every finding is one result.
func checkSARIFRules(t *testing.T, r Report, d sarifDoc) {
	t.Helper()
	if d.Version != SARIFVersion || d.Schema != SARIFSchemaURI || len(d.Runs) != 1 {
		t.Fatalf("not one SARIF 2.1.0 run: %s %s %d", d.Version, d.Schema, len(d.Runs))
	}
	run := d.Runs[0]
	if run.Tool.Driver.Name != "CODEYE" {
		t.Fatalf("driver %q", run.Tool.Driver.Name)
	}
	if len(run.Results) != r.Summary.TotalFindings || len(run.Results) != len(r.Findings) {
		t.Fatalf("%d results for %d findings (summary %d)", len(run.Results), len(r.Findings), r.Summary.TotalFindings)
	}
	for i, res := range run.Results {
		if res.RuleIndex < 0 || res.RuleIndex >= len(run.Tool.Driver.Rules) || run.Tool.Driver.Rules[res.RuleIndex].ID != res.RuleID {
			t.Fatalf("result %d names rule %q at index %d", i, res.RuleID, res.RuleIndex)
		}
		if res.Kind != "fail" && res.Level != "none" {
			t.Fatalf("result %d of kind %q has level %q", i, res.Kind, res.Level)
		}
		if res.Message.Text == "" {
			t.Fatalf("result %d has no message", i)
		}
		if res.Properties["findingId"] != r.Findings[i].ID || res.Properties["validation"] != r.Findings[i].Validation {
			t.Fatalf("result %d does not carry finding %s", i, r.Findings[i].ID)
		}
	}
	for _, n := range run.Invocations[0].ToolExecutionNotifications {
		if n.Descriptor.Index >= len(run.Tool.Driver.Notifications) || run.Tool.Driver.Notifications[n.Descriptor.Index].ID != n.Descriptor.ID {
			t.Fatalf("notification descriptor %q at %d", n.Descriptor.ID, n.Descriptor.Index)
		}
	}
	if run.Invocations[0].ExecutionSuccessful != (r.Status == StatusCompleted) {
		t.Fatalf("executionSuccessful %v for report status %s", run.Invocations[0].ExecutionSuccessful, r.Status)
	}
}

// The committed examples are the current output; scripts/validate_bundle.py
// validates them against the vendored official SARIF 2.1.0 schema.
// CODEYE_UPDATE_EXAMPLES=1 rewrites them.
func TestSARIFExamplesAreCurrent(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	for name, includeCode := range map[string]bool{"../../examples/report.sarif": true, "../../examples/report-nocode.sarif": false} {
		got, d := sarifOf(t, r, includeCode)
		checkSARIFRules(t, Project(r, includeCode), d)
		if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
			if err := os.WriteFile(name, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
			t.Fatalf("%s is not the current SARIF output; rerun with CODEYE_UPDATE_EXAMPLES=1", name)
		}
	}
}

func TestSARIFKeepsToolDiagnosticsCandidatesAndHumansApart(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	// A human decision that hides a finding, made before publication.
	r.Findings[2].Disposition = "false_positive"
	_, d := sarifOf(t, r, true)
	results := d.Runs[0].Results
	byID := map[string]int{}
	for i, res := range results {
		byID[res.Properties["findingId"].(string)] = i
	}
	refuted := results[byID["review_investigate_1"]]
	if refuted.Kind != "pass" || refuted.Level != "none" || refuted.Properties["origin"] != SARIFOriginModel || len(refuted.Suppressions) != 0 {
		t.Fatalf("refuted candidate: %+v", refuted)
	}
	supported := results[byID["review_interpret_1"]]
	if supported.Kind != "fail" || supported.Level != "note" || !strings.HasPrefix(supported.RuleID, "codeye.review/") {
		t.Fatalf("supported candidate: %+v", supported)
	}
	tool := results[byID["fnd_e67a73d834b3bddb35e6"]]
	if tool.Kind != "fail" || tool.RuleID != "go.staticcheck/SA4006" || tool.Properties["origin"] != SARIFOriginTool || tool.Properties["validation"] != "unreviewed" {
		t.Fatalf("tool diagnostic: %+v", tool)
	}
	hidden := results[2]
	if len(hidden.Suppressions) != 1 || hidden.Suppressions[0]["kind"] != "external" || hidden.Properties["disposition"] != "false_positive" {
		t.Fatalf("hidden finding: %+v", hidden)
	}
	for _, res := range results {
		fp := r.Findings[byID[res.Properties["findingId"].(string)]].Fingerprint
		if res.PartialFingerprints[SARIFFingerprintKey] != fp || fp == "" {
			t.Fatalf("finding %v: partial fingerprint %v, stored %q", res.Properties["findingId"], res.PartialFingerprints, fp)
		}
	}
	// An unverified AI code review candidate asks for review.
	r.Findings[byID["review_interpret_1"]].Validation = ValidationInconclusive
	_, d = sarifOf(t, r, true)
	if res := d.Runs[0].Results[byID["review_interpret_1"]]; res.Kind != "review" || res.Level != "none" {
		t.Fatalf("inconclusive candidate: %+v", res)
	}
}

func TestSARIFLevelMapping(t *testing.T) {
	for severity, level := range map[string]string{"critical": "error", "high": "error", "medium": "warning", "low": "note", "info": "note"} {
		if got := sarifLevel(severity); got != level {
			t.Fatalf("%s -> %s, want %s", severity, got, level)
		}
	}
}

// The code-free SARIF withholds what the code-free projection withholds:
// no fingerprint (nor its basis or move key), tool message, model prose,
// symbol or configuration digest of the stored report appears in it.
func TestSARIFCodeFreeWithholdsWhatTheReportWithholds(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	out, d := sarifOf(t, r, false)
	text := string(out)
	var withheld []string
	for _, f := range r.Findings {
		withheld = append(withheld, f.Fingerprint, strings.TrimPrefix(f.Fingerprint, "fp2:"))
		if b := f.FingerprintBasis; b != nil && b.MoveKey != "" {
			withheld = append(withheld, b.MoveKey)
		}
		for _, l := range f.Locations {
			if l.Symbol != "" {
				withheld = append(withheld, `"`+l.Symbol+`"`)
			}
		}
		if f.Impact != textOmitted && !safeTemplates[f.Impact] && f.Impact != "" {
			withheld = append(withheld, f.Impact)
		}
		for _, c := range f.Claims {
			withheld = append(withheld, c.Assertion)
		}
		for _, e := range f.Evidence {
			if e.Excerpt != nil {
				withheld = append(withheld, e.Excerpt.Text)
			}
		}
		if FindingOrigin(f) == SARIFOriginModel {
			withheld = append(withheld, f.Title)
		}
	}
	for _, o := range r.Observations {
		if o.RawMessage != nil {
			withheld = append(withheld, *o.RawMessage)
		}
	}
	for _, tc := range r.Coverage.Tools {
		if tc.RuleContext != nil && tc.RuleContext.ConfigDigest != "" {
			withheld = append(withheld, tc.RuleContext.ConfigDigest)
		}
	}
	for _, w := range withheld {
		if w != "" && strings.Contains(text, w) {
			t.Fatalf("the code-free SARIF carries %q", w)
		}
	}
	if strings.Contains(text, "partialFingerprints") {
		t.Fatal("the code-free SARIF carries partial fingerprints")
	}
	// The origin of every finding survives the projection.
	for i, res := range d.Runs[0].Results {
		if res.Properties["origin"] != FindingOrigin(r.Findings[i]) {
			t.Fatalf("finding %s origin %v in the code-free SARIF", r.Findings[i].ID, res.Properties["origin"])
		}
	}
}

// Tasks that did not succeed, analyzers that did not run and an AI review
// that was not performed are notifications; a partial report is not a
// successful execution.
func TestSARIFNotifiesWhatDidNotRun(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	_, d := sarifOf(t, r, false)
	inv := d.Runs[0].Invocations[0]
	if inv.ExecutionSuccessful {
		t.Fatal("a partial report is not a successful execution")
	}
	seen := map[string]string{}
	for _, n := range inv.ToolExecutionNotifications {
		if k, ok := n.Properties["taskKey"].(string); ok {
			seen[k] = n.Level
		}
	}
	for _, task := range r.Tasks {
		if _, ok := seen[task.Key]; (task.Status != "succeeded") != ok {
			t.Fatalf("task %s (%s) notified: %v", task.Key, task.Status, ok)
		}
	}
	if seen["jscpd"] == "" || seen["go-vet.m02"] == "" {
		t.Fatalf("the analyzer that did not run and the one that failed are not notified: %v", seen)
	}
	r.Coverage.AIReview.Status = AIReviewNotPerformed
	reason := "review_tasks_not_planned"
	r.Coverage.AIReview.Reason = &reason
	_, d = sarifOf(t, r, false)
	found := false
	for _, n := range d.Runs[0].Invocations[0].ToolExecutionNotifications {
		found = found || n.Descriptor.ID == reason
	}
	if !found {
		t.Fatal("an AI review that was not performed is not notified")
	}
}

func TestSARIFLocations(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Findings[0].Locations = []Location{{SnapshotID: r.Inputs.SnapshotID, Path: "dir with space/a#b.go", StartLine: 0, EndLine: 0}}
	_, d := sarifOf(t, r, true)
	loc := d.Runs[0].Results[0].Locations[0].PhysicalLocation
	if loc.ArtifactLocation.URI != "dir%20with%20space/a%23b.go" || loc.ArtifactLocation.URIBaseID != "SRCROOT" || loc.Region != nil {
		t.Fatalf("location %+v", loc)
	}
	tool := d.Runs[0].Results[2].Locations[0].PhysicalLocation
	if tool.Region == nil || tool.Region.StartLine < 1 || tool.Region.EndLine < tool.Region.StartLine {
		t.Fatalf("tool location %+v", tool)
	}
	// A local folder names no repository; a Git source names it and the commit.
	if vc := d.Runs[0].VersionControlProvenance; len(vc) != 0 {
		t.Fatalf("local provenance %+v", vc)
	}
	commit := strings.Repeat("a", 40)
	project := *r.Project
	project.Source = "https://github.com/octo/billing"
	r.Project, r.Inputs.SourceKind, r.Inputs.CommitSHA = &project, "git", &commit
	_, d = sarifOf(t, r, false)
	if vc := d.Runs[0].VersionControlProvenance; len(vc) != 1 || vc[0].RevisionID != commit || vc[0].RepositoryURI != project.Source {
		t.Fatalf("provenance %+v", vc)
	}
}

// A builder 1 revision (no sections, a go-vet-fp-v1 identity, code-free)
// still renders.
func TestSARIFOfAnOldRevision(t *testing.T) {
	b, err := os.ReadFile("../../examples/report-go-vet.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	out, d := sarifOf(t, r, false)
	checkSARIFRules(t, r, d)
	if res := d.Runs[0].Results[0]; res.Kind != "fail" || !strings.HasPrefix(res.RuleID, "go.vet/") || res.Properties["origin"] != SARIFOriginTool {
		t.Fatalf("old tool finding %+v", res)
	}
	if strings.Contains(string(out), "partialFingerprints") {
		t.Fatal("a code-free export carries fingerprints")
	}
}

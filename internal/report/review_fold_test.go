package report

import (
	"slices"
	"strings"
	"testing"
)

// TC-634: reading checks a fold's structure only (A107): a merged finding
// in a builder 31 revision, a merged ID that is also a listed finding, one
// of the stay's own scope, of a task that was not planned, without its
// statement or its evidence, with evidence outside the snapshot or
// counterevidence it does not carry, is refused.
func TestFoldedFindingsValidation(t *testing.T) {
	r := storedExample(t, "testdata/report-folded.json")
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(r.Findings, func(f Finding) bool { return len(f.MergedFindings) > 0 })
	if at < 0 {
		t.Fatal("the fixture folds nothing")
	}
	for name, change := range map[string]func(r *Report){
		"builder 31":               func(r *Report) { atBuilder(r, "31") },
		"listed twice":             func(r *Report) { r.Findings[at].MergedFindings[0].ID = r.Findings[at].ID },
		"own scope":                func(r *Report) { r.Findings[at].MergedFindings[0].ID = "review_investigate_9" },
		"task not planned":         func(r *Report) { r.Findings[at].MergedFindings[0].TaskKey = "review.investigate.s999" },
		"no title":                 func(r *Report) { r.Findings[at].MergedFindings[0].Title = " " },
		"no condition":             func(r *Report) { r.Findings[at].MergedFindings[0].Condition = "" },
		"impact omitted with code": func(r *Report) { r.Findings[at].MergedFindings[0].Impact = textOmitted },
		"no evidence":              func(r *Report) { r.Findings[at].MergedFindings[0].Evidence = nil },
		"evidence of another snapshot": func(r *Report) {
			l := *r.Findings[at].MergedFindings[0].Evidence[0].Location
			l.SnapshotID = "snap_other"
			r.Findings[at].MergedFindings[0].Evidence[0].Location = &l
		},
		"counter not evidence":  func(r *Report) { r.Findings[at].MergedFindings[0].CounterevidenceIDs = []string{"ev_missing"} },
		"no identity with code": func(r *Report) { r.Findings[at].MergedFindings[0].Fingerprint = "" },
		"empty":                 func(r *Report) { r.Findings[at].MergedFindings = []MergedFinding{} },
		"on a refuted finding":  func(r *Report) { r.Findings[at].Validation = ValidationRefuted },
	} {
		t.Run(name, func(t *testing.T) {
			x := storedExample(t, "testdata/report-folded.json")
			change(&x)
			if err := ValidateStored(x); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// The section's count of folded findings is checked against the
	// findings when the report is built; a negative count never opens.
	miscount := storedExample(t, "testdata/report-folded.json")
	miscount.CodeReview.MergedFindings++
	if err := ValidateBuilt(miscount); err == nil {
		t.Fatal("a miscounted section was built")
	}
	if err := ValidateStored(miscount); err != nil {
		t.Fatalf("reading applies the build-time count: %v", err)
	}
	miscount.CodeReview.MergedFindings = -1
	if err := ValidateStored(miscount); err == nil {
		t.Fatal("a negative count opened")
	}
	// A builder before the fold is not held to it.
	old := Report{Builder: Builder{Version: "31"}, Findings: []Finding{}}
	if err := validateMergedFindings(old, currentRules()); err != nil {
		t.Fatalf("builder 31 held to the fold: %v", err)
	}
	// The code-free export keeps the folded findings' structure and none of
	// their text or identity.
	free := Project(r, false)
	m := free.Findings[at].MergedFindings[0]
	if m.Title != textOmitted || m.Condition != textOmitted || m.Impact != textOmitted || m.Fingerprint != "" || m.FingerprintBasis != nil || len(m.Evidence) == 0 {
		t.Fatalf("code-free merged finding %+v", m)
	}
	if err := ValidateStored(free); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
}

// TC-643: what a report says about the finding that shows a folded one is
// that finding's own: its fix request and its SARIF result and related
// locations name none of the folded finding's places, and the Markdown and
// HTML show those places only inside the disclosure of the folded finding.
func TestFoldedEvidenceStaysInItsDisclosure(t *testing.T) {
	r := storedExample(t, "testdata/report-folded.json")
	at := slices.IndexFunc(r.Findings, func(f Finding) bool { return len(f.MergedFindings) > 0 })
	elsewhere := Location{SnapshotID: r.Inputs.SnapshotID, Path: "zz/folded_only.go", StartLine: 5, EndLine: 6}
	r.Findings[at].MergedFindings[0].Evidence = append(r.Findings[at].MergedFindings[0].Evidence,
		MergedEvidence{ID: "ev_folded_only", Kind: "code", Location: &elsewhere, BlobSHA256: strings.Repeat("c", 64)})
	if err := ValidateStored(r); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("0", 64)
	sarif, err := RenderSARIF(r, digest, Korean)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sarif), elsewhere.Path) {
		t.Fatal("SARIF names a folded finding's place")
	}
	fix, err := BuildFixRequest(FixRequestInput{Report: r, FindingID: r.Findings[at].ID}, Korean)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fix.Title+fix.Body, elsewhere.Path) {
		t.Fatal("the fix request names a folded finding's place")
	}
	md := string(RenderMarkdownAt(r, digest, Korean, DetailFull))
	escaped := mdText(elsewhere.Path)
	shown := 0
	for _, line := range strings.Split(md, "\n") {
		if strings.Contains(line, escaped) {
			shown++
			if !strings.Contains(line, mdText(Korean.Label("finding.merged_locations"))) {
				t.Fatalf("a folded finding's place outside its disclosure: %q", line)
			}
		}
	}
	html, err := RenderHTMLAt(r, digest, Korean, DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	if n, inside := strings.Count(string(html), elsewhere.Path), strings.Count(string(html), Korean.Label("finding.merged_locations")+" · "); shown == 0 || n == 0 || n > inside {
		t.Fatalf("the folded place is shown %d times in Markdown, %d in HTML with %d disclosures", shown, n, inside)
	}
}

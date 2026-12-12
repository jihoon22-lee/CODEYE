package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// TC-593: a cited range without text names a policy or a cap when the
// platform knows it: a credential path (the worker never reads one) and the
// worker's omissions (credential screen, bundle caps) get their own reasons;
// a range the bundle says nothing about stays excerpt_not_stored.
func TestAttachExcerptsNamesThePolicyThatLeftTextOut(t *testing.T) {
	r := Report{
		Export: Export{IncludeCode: true},
		Findings: []Finding{{ID: "review_investigate_1", Validation: ValidationSupported, Evidence: []Evidence{
			omittedEvidence("ev_path", "config/.env.example", 1, 4),
			omittedEvidence("ev_screen", "db.go", 15, 18),
			omittedEvidence("ev_cap", "big.go", 1, 20),
			omittedEvidence("ev_none", "other.go", 3, 5),
		}}},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"review_investigate_1"}}, Documents: &DocumentsSection{}, Environment: &EnvironmentSection{}, Secrets: &SecretsSection{},
	}
	omitted := map[sourceexcerpt.Key]string{
		{Path: "db.go", SHA256: "sha-db.go", Line: 15}:      sourceexcerpt.OmitCredentialScreen,
		{Path: "big.go", SHA256: "sha-big.go", Line: 1}:     sourceexcerpt.OmitBundleLimit,
		{Path: "other.go", SHA256: "other", Line: 3}:        sourceexcerpt.OmitBundleLimit, // another blob
		{Path: "other.go", SHA256: "sha-other.go", Line: 4}: sourceexcerpt.OmitBundleLimit, // another line
	}
	attachExcerpts(&r, map[sourceexcerpt.Key][]sourceexcerpt.Excerpt{}, nil, omitted, false)
	for i, want := range []string{ReasonExcerptCredentialScreen, ReasonExcerptCredentialScreen, ReasonExcerptBundleLimit, ReasonExcerptNotStored} {
		if e := r.Findings[0].Evidence[i]; e.ExcerptOmitted != want {
			t.Errorf("evidence %s: reason %q, want %q", e.ID, e.ExcerptOmitted, want)
		}
	}
	if !slices.Contains(r.Limitations, LimReviewExcerptsMissing) {
		t.Errorf("limitations %v lack %s", r.Limitations, LimReviewExcerptsMissing)
	}
}

// The new reasons are valid from builder 31 on only; read-time validation
// stays structural (A100): it checks the code, not the bundle.
func TestValidateExcerptScreenReasons(t *testing.T) {
	base := exampleReport(t)
	fi := slices.IndexFunc(base.Findings, func(f Finding) bool {
		return slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.ExcerptOmitted != "" }) && usesModelExcerpts(&base, f.ID)
	})
	if fi < 0 {
		t.Fatal("the example has no model finding with a missing excerpt")
	}
	ei := slices.IndexFunc(base.Findings[fi].Evidence, func(e Evidence) bool { return e.ExcerptOmitted != "" })
	for _, reason := range []string{ReasonExcerptCredentialScreen, ReasonExcerptBundleLimit} {
		for builder, valid := range map[string]bool{BuilderVersion: true, "30": false} {
			r := base
			r.Builder.Version = builder
			r.Findings = slices.Clone(base.Findings)
			r.Findings[fi].Evidence = slices.Clone(base.Findings[fi].Evidence)
			r.Findings[fi].Evidence[ei].ExcerptOmitted = reason
			if err := ValidateBuilt(r); (err == nil) != valid {
				t.Errorf("%s in builder %s: valid=%v, err=%v", reason, builder, valid, err)
			}
		}
	}
}

// TC-593: a supported AI review finding none of whose cited ranges shows
// text says so beside its verdict in the Markdown and HTML of builder 31; the
// verdict itself is unchanged, and a revision of builder 30 renders as it did.
func TestRenderMarksSupportedFindingWithoutVisibleText(t *testing.T) {
	r := exampleReport(t)
	f := slices.IndexFunc(r.Findings, func(f Finding) bool { return f.ID == "review_interpret_1" })
	if f < 0 || r.Findings[f].Validation != ValidationSupported {
		t.Fatal("the example's review_interpret_1 is no supported finding")
	}
	// The example's verdict also cites a line beside the diagnostic whose
	// text is stored; without that text none of its cited ranges shows any.
	r.Findings = slices.Clone(r.Findings)
	r.Findings[f].Evidence = slices.Clone(r.Findings[f].Evidence)
	for i, e := range r.Findings[f].Evidence {
		if e.Excerpt != nil {
			r.Findings[f].Evidence[i].Excerpt, r.Findings[f].Evidence[i].ExcerptOmitted = nil, "excerpt_not_stored"
		}
	}
	if !citedTextAbsent(r, r.Findings[f]) {
		t.Fatal("the example's review_interpret_1 is no supported finding without cited text")
	}
	note := Korean.Label("finding.cited_text_absent")
	digest := strings.Repeat("0", 64)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := string(RenderMarkdownAt(r, digest, Korean, detail))
		h, err := RenderHTMLAt(r, digest, Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(md, note) || !strings.Contains(string(h), note) {
			t.Errorf("%s: the note is missing", detail)
		}
	}
	// One stored line of the finding's citations removes the note.
	withText := r
	withText.Findings = slices.Clone(r.Findings)
	withText.Findings[f].Evidence = slices.Clone(r.Findings[f].Evidence)
	for i, e := range withText.Findings[f].Evidence {
		if e.Location != nil && e.Kind == "code" {
			withText.Findings[f].Evidence[i].Excerpt = &sourceexcerpt.Excerpt{StartLine: e.Location.StartLine, EndLine: e.Location.StartLine, Text: "x"}
			withText.Findings[f].Evidence[i].ExcerptOmitted = ""
			break
		}
	}
	if citedTextAbsent(withText, withText.Findings[f]) {
		t.Error("a finding with visible cited text is marked")
	}
	older := r
	older.Builder.Version = "30"
	if citedTextAbsent(older, older.Findings[f]) || strings.Contains(string(RenderMarkdownAt(older, digest, Korean, DetailFull)), note) {
		t.Error("a builder-30 revision is marked")
	}
	if citedTextAbsent(Project(r, false), r.Findings[f]) {
		t.Error("a code-free export is marked")
	}
}

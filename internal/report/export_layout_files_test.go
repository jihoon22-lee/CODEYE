package report

import (
	"os"
	"path/filepath"
	"testing"
)

// The original HTML exports and the assessment summaries with and without
// code are written to CODEYE_EXPORT_HTML_DIR when it is set, so a
// browser can open them from disk (web/e2e/exportLayout.spec.ts). Without the
// variable the test only renders them.
func TestExportedHTMLExampleFiles(t *testing.T) {
	full, assessment := exampleReport(t), assessmentRun(t).build(t)
	dir := os.Getenv("CODEYE_EXPORT_HTML_DIR")
	write := func(name string, source Report, detail string, includeCode bool) {
		t.Helper()
		r := Project(source, includeCode)
		b, err := Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		html, err := RenderHTMLAt(r, Digest(b), Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		if dir == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(dir, name), html, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, variant := range exportHTMLVariants {
		write(variant.name, full, variant.detail, variant.includeCode)
	}
	write("assessment-summary.html", assessment, DetailSummary, true)
	write("assessment-summary-nocode.html", assessment, DetailSummary, false)
}

var exportHTMLVariants = []struct {
	name        string
	detail      string
	includeCode bool
}{
	{"report-summary.html", DetailSummary, true},
	{"report-summary-nocode.html", DetailSummary, false},
	{"report-full.html", DetailFull, true},
	{"report-full-nocode.html", DetailFull, false},
}

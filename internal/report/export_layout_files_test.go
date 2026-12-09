package report

import (
	"os"
	"path/filepath"
	"testing"
)

// The four HTML exports of examples/report.json ("HTML" and "HTML 전체", with
// and without code) are written to CODEYE_EXPORT_HTML_DIR when it is set, so a
// browser can open them from disk (web/e2e/exportLayout.spec.ts). Without the
// variable the test only renders them.
func TestExportedHTMLExampleFiles(t *testing.T) {
	full := exampleReport(t)
	dir := os.Getenv("CODEYE_EXPORT_HTML_DIR")
	for _, variant := range exportHTMLVariants {
		r := Project(full, variant.includeCode)
		b, err := Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		html, err := RenderHTMLAt(r, Digest(b), Korean, variant.detail)
		if err != nil {
			t.Fatal(err)
		}
		if dir == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, variant.name), html, 0o644); err != nil {
			t.Fatal(err)
		}
	}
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

package httpapi

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-375: RenderReport is the one export path of the API and of the operator
// CLI: it renders every format from the stored bytes, prints one digest (the
// JSON projection's) in all of them, and refuses bytes that do not match the
// recorded digest or do not decode.
func TestRenderReportValidatesAndRenders(t *testing.T) {
	// The stored example is marked demo; a published report is not.
	raw, err := os.ReadFile("../../examples/report.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["demo"] = false
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	rec := postgres.ReportRecord{Revision: 1, Body: body, BodySHA256: domain.Digest(body)}
	var digest string
	for _, format := range []string{report.FormatJSON, report.FormatMarkdown, report.FormatHTML, report.FormatSARIF} {
		out, err := RenderReport(rec, format, false, report.DetailSummary)
		if err != nil || len(out.Body) == 0 || out.Digest == "" {
			t.Fatalf("%s: %v", format, err)
		}
		if digest == "" {
			digest = out.Digest
		} else if out.Digest != digest {
			t.Fatalf("%s prints another digest: %s vs %s", format, out.Digest, digest)
		}
		if format != report.FormatJSON && !strings.Contains(string(out.Body), digest) {
			t.Fatalf("%s does not print the JSON digest", format)
		}
	}
	if _, err := RenderReport(rec, "pdf", false, report.DetailSummary); err == nil {
		t.Fatal("an unknown format is rendered")
	}
	tampered := rec
	tampered.BodySHA256 = domain.Digest([]byte("other"))
	if _, err := RenderReport(tampered, report.FormatJSON, false, report.DetailSummary); !errors.Is(err, ErrReportInvalid) {
		t.Fatalf("a body that does not match its digest: %v", err)
	}
	broken := postgres.ReportRecord{Body: []byte(`{"run":"x"}`), BodySHA256: domain.Digest([]byte(`{"run":"x"}`))}
	if _, err := RenderReport(broken, report.FormatMarkdown, false, report.DetailSummary); !errors.Is(err, ErrReportInvalid) {
		t.Fatalf("a body that does not decode: %v", err)
	}
}

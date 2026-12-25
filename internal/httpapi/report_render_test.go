package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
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
	prepared, err := PrepareReport(rec)
	if err != nil {
		t.Fatal(err)
	}
	// Alternate projections and render JSON again after the text exports.
	// No renderer may change data seen later by a different projection.
	for _, format := range []string{report.FormatJSON, report.FormatHTML, report.FormatMarkdown, report.FormatSARIF, report.FormatJSON} {
		levels := []string{report.DetailSummary}
		if format == report.FormatMarkdown || format == report.FormatHTML {
			levels = append(levels, report.DetailFull)
		}
		for _, detail := range levels {
			for _, include := range []bool{true, false} {
				got, err := prepared.Render(format, include, detail)
				if err != nil {
					t.Fatal(err)
				}
				want, err := RenderReport(rec, format, include, detail)
				if err != nil || got.Digest != want.Digest || !bytes.Equal(got.Body, want.Body) {
					t.Fatalf("inconsistent %s %s include=%t: %v", format, detail, include, err)
				}
				if include && got.Digest != rec.BodySHA256 {
					t.Fatal("original digest changed")
				}
			}
		}
	}
	if prepared.markdown != nil {
		t.Fatal("an ordinary download held onto its layout")
	}
	for _, include := range []bool{true, false} {
		for _, detail := range []string{report.DetailSummary, report.DetailFull} {
			if err := prepared.VerifyExport(report.FormatMarkdown, include, detail); err != nil {
				t.Fatal(err)
			}
			md := prepared.markdown
			if md == nil || md.detail != detail || (md.projection == &prepared.original) != include {
				t.Fatal("held the wrong Markdown layout")
			}
			if err := prepared.VerifyExport(report.FormatHTML, include, detail); err != nil {
				t.Fatal(err)
			}
			if prepared.markdown != nil {
				t.Fatal("retained a consumed layout")
			}
		}
	}
	if err := prepared.VerifyExport("pdf", false, report.DetailFull); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("verification accepted unknown format")
	}
	for _, write := range []func(io.Writer, report.Report, string, report.Locale, string) error{report.WriteHTMLAt, report.WriteMarkdownAt} {
		if err := write(brokenReportWriter{}, prepared.original.doc, rec.BodySHA256, report.Korean, report.DetailFull); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("lost write error %v", err)
		}
	}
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

type brokenReportWriter struct{}

func (brokenReportWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

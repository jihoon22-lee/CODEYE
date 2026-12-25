package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reportsvc"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// GET /runs/{id}/report?revision=N&format=json|markdown|html|sarif&include_code=true|false&detail=summary|full
//
// The stored report is canonical JSON with code (tool messages). The default
// export is code-free; include_code=true returns the full evidence to the same
// project readers. Markdown and HTML are rendered at request time from the
// stored bytes (never rebuilt from the run), by default as the summary
// (long lists grouped and cut, docs/REPORT.md#내보내기-상세도); detail=full
// prints every row. JSON is always complete, so detail does not change it.
// ETag is the sha256 of the bytes sent.
func (s *Server) getReport(q *request) {
	query := q.r.URL.Query()
	for k := range query {
		if k != "revision" && k != "format" && k != "include_code" && k != "detail" {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "unknown query parameter", false)
			return
		}
	}
	revision := 0
	if v := query.Get("revision"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1_000_000 {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "revision must be a positive integer", false)
			return
		}
		revision = n
	}
	format := query.Get("format")
	if format == "" {
		format = report.FormatJSON
	}
	if format != report.FormatJSON && format != report.FormatMarkdown && format != report.FormatHTML && format != report.FormatSARIF {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "format must be json, markdown, html or sarif", false)
		return
	}
	includeCode := false
	switch query.Get("include_code") {
	case "", "false":
	case "true":
		includeCode = true
	default:
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "include_code must be true or false", false)
		return
	}
	detail := query.Get("detail")
	if detail == "" {
		detail = report.DetailSummary
	}
	if !report.ValidDetail(detail) {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "detail must be summary or full", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	rec, err := s.store.ExportReport(ctx, q.session.UserID, q.params[0], revision, postgres.ReportExport{Format: format, IncludeCode: includeCode})
	if err != nil {
		s.storeError(q, err)
		return
	}
	out, err := RenderReport(rec, format, includeCode, detail)
	if err != nil {
		if errors.Is(err, ErrReportInvalid) {
			s.log.Error("stored report failed validation", "report_id", rec.ID)
			writeError(q.w, q.r, http.StatusInternalServerError, "REPORT_INVALID", "the report failed validation or could not be rendered", false)
			return
		}
		writeError(q.w, q.r, http.StatusInternalServerError, "REPORT_INVALID", "the report could not be rendered", false)
		return
	}
	h := q.w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-CODEYE-Report-Revision", strconv.Itoa(rec.Revision))
	h.Set("X-CODEYE-Report-SHA256", out.Digest)
	h.Set("X-CODEYE-Include-Code", strconv.FormatBool(includeCode))
	name := "codeye-report-" + rec.RunID + "-r" + strconv.Itoa(rec.Revision)
	if !includeCode {
		name += "-nocode"
	}
	// detail changes only Markdown and HTML; JSON and SARIF are always
	// complete, so their file name does not carry it.
	if detail == report.DetailFull && (format == report.FormatMarkdown || format == report.FormatHTML) {
		name += "-full"
	}
	switch format {
	case report.FormatJSON:
		h.Set("Content-Type", "application/json; charset=utf-8")
	case report.FormatMarkdown:
		h.Set("Content-Type", "text/markdown; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
	case report.FormatHTML:
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", report.HTMLContentSecurityPolicy)
		h.Set("Content-Disposition", `attachment; filename="`+name+`.html"`)
	case report.FormatSARIF:
		h.Set("Content-Type", "application/sarif+json; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="`+name+`.sarif"`)
	}
	etag := out.Digest
	if format != report.FormatJSON {
		etag = report.Digest(out.Body)
	}
	h.Set("ETag", `"`+etag+`"`)
	q.w.WriteHeader(http.StatusOK)
	_, _ = q.w.Write(out.Body)
}

// ErrReportInvalid: the stored report does not decode, does not match its
// recorded digest, or its export failed validation or rendering.
var ErrReportInvalid = errors.New("the stored report failed validation")

// RenderedReport is one export of a stored report.
type RenderedReport struct {
	// Body is the document in the requested format.
	Body []byte
	// Digest is the SHA-256 of the JSON document of the same projection (code
	// included or not), printed in every format so a reader can match
	// Markdown or HTML to the JSON export.
	Digest string
}

// RenderReport validates the stored report rec and renders it in format
// (report.FormatJSON, FormatMarkdown, FormatHTML or FormatSARIF), with or without the
// code evidence, at the given detail level. It is the one path both the API
// and the operator CLI export through: the stored bytes are checked against
// their recorded digest and the schema before anything is projected, and
// Markdown and HTML are rendered from those bytes, never rebuilt from the run.
func RenderReport(rec postgres.ReportRecord, format string, includeCode bool, detail string) (RenderedReport, error) {
	prepared, err := PrepareReport(rec)
	if err != nil {
		return RenderedReport{}, ErrReportInvalid
	}
	return prepared.Render(format, includeCode, detail)
}

// PreparedReport belongs to one request or one sequential verification.
// Its input and returned JSON bytes must not be modified. No projected
// content or authorization is cached across requests.
type PreparedReport struct {
	original    reportProjection
	withoutCode *reportProjection
	// Verification renders Markdown and HTML consecutively. Hold at
	// most one layout, never the Markdown or HTML bytes.
	markdown *verifiedMarkdown
}

type verifiedMarkdown struct {
	projection *reportProjection
	detail     string
	layout     *report.TextLayout
}

type reportProjection struct {
	doc  report.Report
	json RenderedReport
}

// PrepareReport checks the recorded digest and the stored revision once.
func PrepareReport(rec postgres.ReportRecord) (*PreparedReport, error) {
	stored, err := report.OpenStored(rec.Body, rec.BodySHA256)
	if err != nil {
		return nil, err
	}
	return &PreparedReport{original: reportProjection{doc: stored, json: RenderedReport{Body: rec.Body, Digest: rec.BodySHA256}}}, nil
}

// ContentPolicy audits the original, never the code-free projection.
func (p *PreparedReport) ContentPolicy() []string { return report.ContentPolicy(p.original.doc) }

// Render shares only the two canonical JSON representations. Rendered
// Markdown, HTML and SARIF are released by the caller between exports.
func (p *PreparedReport) Render(format string, includeCode bool, detail string) (RenderedReport, error) {
	return p.render(format, includeCode, detail, false)
}

// VerifyExport runs the renderer but keeps no text output.
func (p *PreparedReport) VerifyExport(format string, includeCode bool, detail string) error {
	_, err := p.render(format, includeCode, detail, true)
	return err
}

func (p *PreparedReport) render(format string, includeCode bool, detail string, discard bool) (RenderedReport, error) {
	previous := p.markdown
	p.markdown = nil
	projection := &p.original
	if !includeCode {
		if p.withoutCode == nil {
			doc := report.Project(p.original.doc, false)
			raw, err := report.MarshalStored(doc)
			if err != nil {
				return RenderedReport{}, ErrReportInvalid
			}
			p.withoutCode = &reportProjection{doc: doc, json: RenderedReport{Body: raw, Digest: report.Digest(raw)}}
		}
		projection = p.withoutCode
	}
	doc, digest := projection.doc, projection.json.Digest
	var body []byte
	var err error
	switch format {
	case report.FormatJSON:
		return projection.json, nil
	case report.FormatMarkdown, report.FormatHTML:
		var buf bytes.Buffer
		var w io.Writer = &buf
		if discard {
			w = io.Discard
		}
		var layout *report.TextLayout
		if discard && format == report.FormatHTML && previous != nil && previous.projection == projection && previous.detail == detail {
			layout = previous.layout
		} else {
			layout = report.PrepareText(doc, digest, report.Korean, detail)
		}
		if format == report.FormatMarkdown {
			err = layout.WriteMarkdown(w)
			if discard && err == nil {
				p.markdown = &verifiedMarkdown{projection, detail, layout}
			}
		} else {
			err = layout.WriteHTML(w)
		}
		if err != nil {
			return RenderedReport{}, ErrReportInvalid
		}
		body = buf.Bytes()
	case report.FormatSARIF:
		if body, err = report.RenderSARIF(doc, digest, report.Korean); err != nil {
			return RenderedReport{}, ErrReportInvalid
		}
	default:
		return RenderedReport{}, domain.ErrInvalid
	}
	return RenderedReport{Body: body, Digest: digest}, nil
}

type reportRevisionView struct {
	ID             string    `json:"id"`
	Revision       int       `json:"revision"`
	Status         string    `json:"status"`
	QualityVerdict string    `json:"quality_verdict"`
	SHA256         string    `json:"sha256"`
	SizeBytes      int64     `json:"size_bytes"`
	CreatedAt      time.Time `json:"created_at"`
}

// GET /runs/{id}/reports lists published revisions and export formats.
func (s *Server) listReports(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	list, err := s.store.ListReports(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	items := make([]reportRevisionView, 0, len(list))
	for _, r := range list {
		items = append(items, reportRevisionView{r.ID, r.Revision, r.Status, r.QualityVerdict, r.BodySHA256, r.SizeBytes, r.CreatedAt})
	}
	var latest *int
	if len(items) > 0 {
		n := items[len(items)-1].Revision
		latest = &n
	}
	// The run the comparison view uses by default (same project, source
	// variant, profile and scope; an earlier fp2 report), or null.
	ref, err := s.store.DefaultBaseline(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	var baseline any
	if ref != nil {
		baseline = map[string]any{"run_id": ref.RunID, "revision": ref.Revision, "url": apiPrefix + "/runs/" + q.params[0] + "/comparison"}
	}
	writeJSON(q.w, http.StatusOK, map[string]any{"items": items, "latest_revision": latest, "formats": report.Formats, "default_include_code": false, "default_baseline": baseline})
}

// publishLoop reconciles pending reports at start and then on every tick or
// kick (after an accepted attempt completion) until ctx ends.
func (s *Server) publishLoop(ctx context.Context) {
	t := time.NewTicker(s.publishEvery)
	defer t.Stop()
	for {
		pctx, cancel := context.WithTimeout(ctx, 2*storeTimeout)
		n, err := s.publisher.Reconcile(pctx)
		cancel()
		if err != nil && ctx.Err() == nil && !errors.Is(err, reportsvc.ErrTransient) {
			s.log.Warn("report reconcile failed", "error_class", errorClass(err))
		} else if n > 0 {
			s.log.Info("report reconcile", "published", n)
		}
		s.postComments(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.publishKick:
		}
	}
}

// kickPublisher asks the publish loop for an early pass (non-blocking).
func (s *Server) kickPublisher() {
	if s.publishKick == nil {
		return
	}
	select {
	case s.publishKick <- struct{}{}:
	default:
	}
}

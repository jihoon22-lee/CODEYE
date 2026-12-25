package report_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/prcomment"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// storedReportFiles are the stored report documents of the repository: what
// builders of several versions published, with and without an AI code review,
// a pull request, folded findings, repository settings and the analysis of
// thirteen stages.
func storedReportFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"../../examples/report*.json", "../../examples/options/report.json", "testdata/report-*.json", "testdata/builder*/*.json", "testdata/builder*/*.json.gz"} {
		found, err := filepath.Glob(pattern)
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: %d files (%v)", pattern, len(found), err)
		}
		files = append(files, found...)
	}
	return files
}

func storedReportBytes(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, ".gz") {
		return raw
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if raw, err = io.ReadAll(z); err != nil {
		t.Fatal(err)
	}
	return raw
}

// published is the document as a product run would have stored it: canonical
// JSON that is not marked as a demo.
func published(t *testing.T, raw []byte) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["demo"] = json.RawMessage("false")
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if b, err = domain.CanonicalJSON(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// readOutputs is everything the product makes of a stored report body, each
// as a digest: how it opens, the exports with and without code, the pull
// request comments, the text a person takes from a finding, the comparison
// with other reports and what a person's judgements do to its findings.
func readOutputs(t *testing.T, raw []byte, others map[string]report.Report) map[string]string {
	t.Helper()
	got := map[string]string{}
	put := func(name string, v any) {
		b, ok := v.([]byte)
		if !ok {
			var err error
			if b, err = json.Marshal(v); err != nil {
				t.Fatal(err)
			}
		}
		got[name] = report.Digest(b)
	}
	if _, err := report.OpenStored(raw, domain.Digest(raw)); err != nil {
		put("open-as-stored-refusal", []byte(err.Error()))
	}
	body := published(t, raw)
	digest := domain.Digest(body)
	r, err := report.OpenStored(body, digest)
	if err != nil {
		put("open-refusal", []byte(err.Error()))
		return got
	}
	if err := report.ValidateBuilt(r); err != nil {
		put("validate-as-built-refusal", []byte(err.Error()))
	}
	put("content-policy", report.ContentPolicy(r))
	for include, form := range map[bool]string{true: "code", false: "code-free"} {
		p := report.Project(r, include)
		b, err := report.MarshalStored(p)
		if err != nil {
			t.Fatal(err)
		}
		put("json-"+form, b)
		for _, detail := range []string{report.DetailSummary, report.DetailFull} {
			md := report.RenderMarkdownAt(p, digest, report.Korean, detail)
			put("markdown-"+detail+"-"+form, md)
			h, err := report.RenderHTMLAt(p, digest, report.Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			put("html-"+detail+"-"+form, h)
			// The verifier reuses this projection's layout between formats.
			// Neither write may change the bytes of the independent exports.
			layout := report.PrepareText(p, digest, report.Korean, detail)
			var out bytes.Buffer
			if err := layout.WriteMarkdown(&out); err != nil || !bytes.Equal(out.Bytes(), md) {
				t.Fatalf("shared Markdown %s/%s: %v", form, detail, err)
			}
			out.Reset()
			if err := layout.WriteHTML(&out); err != nil || !bytes.Equal(out.Bytes(), h) {
				t.Fatalf("shared HTML %s/%s: %v", form, detail, err)
			}
		}
		s, err := report.RenderSARIF(p, digest, report.Korean)
		if err != nil {
			t.Fatal(err)
		}
		put("sarif-"+form, s)
		var requests strings.Builder
		for _, f := range p.Findings {
			for _, target := range []report.FixRequestTarget{report.FixRequestClipboard, report.FixRequestGitHubIssue} {
				fix, err := report.BuildFixRequest(report.FixRequestInput{Report: p, FindingID: f.ID, Link: "https://codeye.example/f", Current: "open", Target: target, Marker: "<!-- m -->"}, report.Korean)
				fmt.Fprintln(&requests, f.ID, fix.Title, fix.Body, err)
			}
			comment, err := report.BuildReviewComment(report.ReviewCommentInput{Report: p, FindingID: f.ID, Link: "https://codeye.example/f", Marker: "<!-- m -->"}, report.Korean)
			fmt.Fprintln(&requests, f.ID, comment, err)
		}
		put("finding-texts-"+form, []byte(requests.String()))
	}

	ids := func(fs []report.Finding) []string {
		out := []string{}
		for _, f := range fs {
			out = append(out, f.ID)
		}
		return out
	}
	counted, aiOnly := report.CountedGaps(r)
	rules := map[string]*report.RuleContext{}
	suppressed := map[string][]string{}
	for _, tool := range r.Coverage.Tools {
		rules[tool.TaskKey+" "+tool.Analyzer] = report.RuleContextOf(tool)
		for fp := range report.SuppressedFingerprints(r, tool.Analyzer) {
			suppressed[tool.Analyzer] = append(suppressed[tool.Analyzer], fp)
		}
		slices.Sort(suppressed[tool.Analyzer])
	}
	put("lists", map[string]any{
		"actions": ids(report.ActionItems(r)), "line_comments": ids(report.LineCommentItems(r)), "problems": ids(report.FirstProblems(r)),
		"merged": report.MergedCount(r.Findings), "occurrences": report.FingerprintOccurrences(r.Findings),
		"gaps": counted, "ai_gaps": aiOnly, "ai_ran": report.AIReviewRan(r),
		"coverage": []string{report.AnalysisCoverage(r), report.SecretsCoverage(r), report.StaticCoverage(r)},
		"rules":    rules, "suppressed": suppressed,
	})

	pin := domain.PullRequest{Host: "github.com", Repository: "acme/app", Number: 7, URL: "https://github.com/acme/app/pull/7", Title: "change", State: "open",
		BaseRef: "main", BaseSHA: strings.Repeat("a", 40), HeadRef: "topic", HeadSHA: strings.Repeat("b", 40), HeadRepository: "acme/app"}
	put("pull-request-comment", []byte(prcomment.Render(prcomment.Input{ProjectID: "00000000-0000-4000-8000-000000000001", RunID: "00000000-0000-4000-8000-000000000002",
		PublicOrigin: "https://codeye.example", Version: 1, Pin: pin, Report: &r, CurrentHead: pin.HeadSHA})))

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	side := func(run string, x report.Report) history.Side {
		return history.Side{RunID: run, Revision: 1, CreatedAt: at, Profile: x.Inputs.Profile, Source: json.RawMessage(`{"kind":"git"}`), Report: x}
	}
	put("trend", history.RevisionOf(r))
	dispositions := []string{"acknowledged", "false_positive", "accepted_risk", "fixed_by_user", "suppressed", "open"}
	judged := map[string]history.Review{}
	for i, f := range r.Findings {
		judged[f.Fingerprint] = history.Review{Fingerprint: f.Fingerprint, Version: int64(i + 1), Disposition: dispositions[i%len(dispositions)], Reason: "reason",
			ActorID: "actor", CreatedAt: at, RunID: "cur", ReportRevision: 1, FindingID: f.ID}
	}
	for name, other := range others {
		cur, base := side("cur", r), side("base", other)
		c := history.Compare(cur, base)
		put("compared-with-"+name, c)
		change, ok := history.ChangeOf(cur, base)
		put("change-from-"+name, []any{change, ok})
		put("judged-against-"+name, []any{history.ApplyReviews(&c, cur, judged, at), c})
		put("baseline-of-"+name, history.Compare(base, cur))
	}
	put("compared-with-itself", history.Compare(side("cur", r), side("base", r)))
	return got
}

// TC-1806: a report that is stored opens, shows, exports, compares and
// verifies as it did when testdata/stored-outputs.json was written, whatever
// happens to the code that builds new reports. A digest there changes only with
// a deliberate change of an output; CODEYE_UPDATE_EXAMPLES=1 rewrites the file.
func TestStoredReportsReadAsBefore(t *testing.T) {
	const golden = "testdata/stored-outputs.json"
	others := map[string]report.Report{}
	// Compare to a fixed published baseline even when the current example changes.
	for name, path := range map[string]string{"review": "../../examples/report.json", "stages": "testdata/builder44/report-stages.json.gz"} {
		body := published(t, storedReportBytes(t, path))
		r, err := report.OpenStored(body, domain.Digest(body))
		if err != nil {
			t.Fatal(err)
		}
		others[name] = r
	}
	got := map[string]map[string]string{}
	for _, path := range storedReportFiles(t) {
		got[strings.TrimPrefix(filepath.ToSlash(path), "../../")] = readOutputs(t, storedReportBytes(t, path), others)
	}
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") != "" {
		b, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for file, outputs := range want {
		if len(got[file]) != len(outputs) {
			t.Errorf("%s: %d outputs, was %d", file, len(got[file]), len(outputs))
		}
		for name, digest := range outputs {
			if got[file][name] != digest {
				t.Errorf("%s: %s changed", file, name)
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d stored reports, was %d", len(got), len(want))
	}
}

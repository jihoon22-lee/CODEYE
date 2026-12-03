package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// `codeye report verify` (docs/OPERATIONS.md#저장-보고서-확인): proves that this
// binary opens every stored report revision the way the API does, before and
// after an upgrade. It only reads: a read-only transaction per page of IDs and
// per body, no audit row, no stamp. It prints IDs, versions, counts and
// reason codes, never report content.

const (
	verifyBatch           = 200
	defaultVerifyFailures = 20
	maxVerifyFailures     = 1000
	defaultVerifyTimeout  = 2 * time.Hour
	// defaultRevisionTimeout bounds the exports and the policy pass of one
	// revision. A 5 MB finding text renders in tens of milliseconds per export
	// (docs/OPERATIONS.md#저장-보고서-확인), so minutes mean a renderer fault
	// or an extreme revision, which the operator can allow with a larger bound.
	defaultRevisionTimeout = 5 * time.Minute
)

// Exit codes of codeye report verify: the operator CLI's 0, 1 and 2. A
// refusal (the database schema is one this binary does not read) is 1 with
// outcome "refused".
const (
	verifyAllOpened = 0
	verifyFailures  = 1
	verifyUsage     = 2
	verifyRefused   = 1
)

// Reasons a stored revision does not open (closed list, docs/OPERATIONS.md#저장-보고서-확인).
const (
	reasonDigestMismatch = report.StoredDigestMismatch
	reasonNotAReport     = "not_a_report"
	reasonInvalid        = report.StoredInvalid
	reasonRenderFailed   = "render_failed"
	reasonRenderPanic    = "render_panic"
	reasonRenderTimeout  = "render_timeout"
)

// verifyExports are the exports the API serves for a stored revision. They
// are rendered one at a time, each from the stored bytes as the API does, and
// each is dropped before the next: a revision holds its body, one decoded
// report (and its projection) and one rendered export in memory at a time.
var verifyExports = []struct {
	format, detail string
	includeCode    bool
}{
	{report.FormatJSON, report.DetailSummary, true}, {report.FormatJSON, report.DetailSummary, false},
	{report.FormatMarkdown, report.DetailSummary, true}, {report.FormatMarkdown, report.DetailFull, true},
	{report.FormatMarkdown, report.DetailSummary, false}, {report.FormatMarkdown, report.DetailFull, false},
	{report.FormatHTML, report.DetailSummary, true}, {report.FormatHTML, report.DetailFull, true},
	{report.FormatHTML, report.DetailSummary, false}, {report.FormatHTML, report.DetailFull, false},
	{report.FormatSARIF, report.DetailSummary, true}, {report.FormatSARIF, report.DetailSummary, false},
}

type verifyFailure struct {
	ReportID string `json:"report_id"`
	RunID    string `json:"run_id"`
	Revision int    `json:"revision"`
	Reason   string `json:"reason"`
	// Format is the export that failed (render_failed, render_panic).
	// render_timeout names none: the exports run in order and the walk stops.
	Format string `json:"format,omitempty"`
}

type verifyBuilder struct {
	BuilderVersion    string          `json:"builder_version"`
	Count             int             `json:"count"`
	Opened            int             `json:"opened"`
	Failed            int             `json:"failed"`
	Reasons           map[string]int  `json:"reasons"`
	Failures          []verifyFailure `json:"failures"`
	FailuresTruncated bool            `json:"failures_truncated"`
	Policy            verifyPolicy    `json:"policy"`
}

// verifyPolicyRevision is a stored revision today's content policy would
// refuse: its IDs and the codes, never the matched text.
type verifyPolicyRevision struct {
	ReportID string   `json:"report_id"`
	RunID    string   `json:"run_id"`
	Revision int      `json:"revision"`
	Codes    []string `json:"codes"`
}

// verifyPolicy is the content policy pass over the revisions of one builder
// that open: how many today's build-time content policy would refuse, by
// code, and the first of them. It never fails a revision.
type verifyPolicy struct {
	Refused            int                    `json:"refused"`
	Codes              map[string]int         `json:"codes"`
	Revisions          []verifyPolicyRevision `json:"revisions"`
	RevisionsTruncated bool                   `json:"revisions_truncated"`
}

type verifySchema struct {
	Applied int    `json:"applied"`
	Latest  int    `json:"latest"`
	State   string `json:"state"`
}

// verifyResult is the JSON output (schemas/report-verify.schema.json).
type verifyResult struct {
	SchemaVersion string       `json:"schema_version"`
	Outcome       string       `json:"outcome"`
	Schema        verifySchema `json:"schema"`
	ReportBuilder string       `json:"report_builder"`
	ReportSchema  string       `json:"report_schema"`
	ProjectID     *string      `json:"project_id"`
	After         *string      `json:"after"`
	Verified      int          `json:"verified"`
	Opened        int          `json:"opened"`
	Failed        int          `json:"failed"`
	Gone          int          `json:"gone"`
	// PolicyRefused counts the opened revisions today's content policy would
	// refuse; StrictPolicy makes them fail the exit code.
	PolicyRefused  int             `json:"policy_refused"`
	StrictPolicy   bool            `json:"strict_policy"`
	Complete       bool            `json:"complete"`
	LastReportID   *string         `json:"last_report_id"`
	Builders       []verifyBuilder `json:"builders"`
	RefusedBecause string          `json:"refused_because,omitempty"`
	// StoppedAt is the revision that did not render within --revision-timeout
	// (reason render_timeout); the walk ended there.
	StoppedAt *string `json:"stopped_at,omitempty"`
}

// reportCommand handles `codeye report verify`; args follow the word "report".
func reportCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "verify" {
		fmt.Fprintln(stderr, "usage: codeye report verify [options]; use codeye --help")
		return verifyUsage
	}
	ctx, rest, ok := withConfigArg(ctx, args[1:], stderr)
	if !ok {
		return verifyUsage
	}
	var project, after, format string
	limit, failures := 0, defaultVerifyFailures
	timeout, revisionTimeout := defaultVerifyTimeout, defaultRevisionTimeout
	strict := false
	if !parse("report verify", rest, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.StringVar(&after, "after", "", "")
		fs.IntVar(&limit, "limit", 0, "")
		fs.IntVar(&failures, "failures", defaultVerifyFailures, "")
		fs.StringVar(&format, "format", "text", "")
		fs.DurationVar(&timeout, "timeout", defaultVerifyTimeout, "")
		fs.DurationVar(&revisionTimeout, "revision-timeout", defaultRevisionTimeout, "")
		fs.BoolVar(&strict, "strict-policy", false, "")
	}) {
		return verifyUsage
	}
	switch {
	case format != "text" && format != "json":
		fmt.Fprintln(stderr, "--format must be text or json")
		return verifyUsage
	case project != "" && !domain.ValidID(project), after != "" && !domain.ValidID(after):
		fmt.Fprintln(stderr, "--project must be a project ID and --after a report ID")
		return verifyUsage
	case limit < 0 || failures < 0 || failures > maxVerifyFailures || timeout <= 0 || revisionTimeout <= 0:
		fmt.Fprintf(stderr, "--limit must be 0 (all) or more, --failures 0..%d, --timeout and --revision-timeout positive\n", maxVerifyFailures)
		return verifyUsage
	}
	return withStoreFor(ctx, timeout, stderr, func(ctx context.Context, s *postgres.Store) int {
		res, code := verifyStoredReports(ctx, s, verifyOptions{project: project, after: after, limit: limit, failures: failures,
			strict: strict, revisionTimeout: revisionTimeout})
		if format == "json" {
			_ = printJSON(out, res)
		} else {
			printVerify(out, res)
		}
		if res.Outcome == "database_error" {
			fmt.Fprintln(stderr, "reading the stored reports failed; the counts cover the revisions read before")
		}
		if res.StoppedAt != nil {
			fmt.Fprintf(stderr, "report %s did not render within --revision-timeout %s; the walk stopped there (resume with --after %s)\n",
				*res.StoppedAt, revisionTimeout, *res.StoppedAt)
		}
		return code
	})
}

type verifyOptions struct {
	project, after  string
	limit, failures int
	strict          bool
	revisionTimeout time.Duration
}

// verifyStoredReports walks the stored revisions in ID order and opens each.
func verifyStoredReports(ctx context.Context, s *postgres.Store, o verifyOptions) (verifyResult, int) {
	project, after, limit, failures := o.project, o.after, o.limit, o.failures
	res := verifyResult{SchemaVersion: "0.1", ReportBuilder: report.BuilderVersion, ReportSchema: report.SchemaVersion, Builders: []verifyBuilder{}, StrictPolicy: o.strict}
	if project != "" {
		res.ProjectID = &project
	}
	if after != "" {
		res.After = &after
	}
	st, err := s.SchemaStatus(ctx)
	if err != nil {
		res.Outcome, res.RefusedBecause = "refused", "schema_unreadable"
		return res, verifyRefused
	}
	res.Schema = verifySchema{Applied: st.Applied, Latest: st.Latest, State: st.State}
	switch {
	case st.State == "newer":
		// A later release migrated this database; its reports may be of a
		// builder this binary does not know.
		res.Outcome, res.RefusedBecause = "refused", "schema_newer"
		return res, verifyRefused
	case st.State == "inconsistent":
		res.Outcome, res.RefusedBecause = "refused", "schema_inconsistent"
		return res, verifyRefused
	case st.Applied < postgres.StoredReportsSince:
		res.Outcome, res.RefusedBecause = "refused", "schema_without_reports"
		return res, verifyRefused
	}
	builders := map[string]*verifyBuilder{}
	cursor := after
walk:
	for {
		page := verifyBatch
		if limit > 0 {
			page = min(page, limit-res.Verified)
		}
		if page == 0 {
			break
		}
		refs, err := s.OperatorStoredReports(ctx, project, cursor, page)
		if err != nil {
			res.Outcome = "database_error"
			finishVerify(&res, builders)
			return res, verifyFailures
		}
		for _, ref := range refs {
			rec, err := s.OperatorStoredReport(ctx, ref.ID)
			if errors.Is(err, domain.ErrNotFound) {
				// Purged with its project since the page was read.
				res.Gone++
				cursor = ref.ID
				continue
			}
			if err != nil {
				res.Outcome = "database_error"
				finishVerify(&res, builders)
				return res, verifyFailures
			}
			b := builders[ref.BuilderVersion]
			if b == nil {
				b = &verifyBuilder{BuilderVersion: ref.BuilderVersion, Reasons: map[string]int{}, Failures: []verifyFailure{},
					Policy: verifyPolicy{Codes: map[string]int{}, Revisions: []verifyPolicyRevision{}}}
				builders[ref.BuilderVersion] = b
			}
			b.Count++
			res.Verified++
			reason, format, codes := checkWithin(rec, o.revisionTimeout)
			if reason == "" {
				b.Opened++
				res.Opened++
				if len(codes) > 0 {
					res.PolicyRefused++
					b.Policy.Refused++
					for _, c := range codes {
						b.Policy.Codes[c]++
					}
					if len(b.Policy.Revisions) < failures {
						b.Policy.Revisions = append(b.Policy.Revisions, verifyPolicyRevision{ReportID: rec.ID, RunID: rec.RunID, Revision: rec.Revision, Codes: codes})
					} else {
						b.Policy.RevisionsTruncated = true
					}
				}
			} else {
				b.Failed++
				res.Failed++
				b.Reasons[reason]++
				if len(b.Failures) < failures {
					b.Failures = append(b.Failures, verifyFailure{ReportID: rec.ID, RunID: rec.RunID, Revision: rec.Revision, Reason: reason, Format: format})
				} else {
					b.FailuresTruncated = true
				}
			}
			id := ref.ID
			res.LastReportID, cursor = &id, ref.ID
			if reason == reasonRenderTimeout {
				// The render that did not finish cannot be interrupted; the walk
				// stops so that no other revision runs beside it, and the process
				// ends when the result is printed.
				res.StoppedAt = &id
				break walk
			}
		}
		if len(refs) < page {
			res.Complete = true
			break
		}
	}
	finishVerify(&res, builders)
	if res.Failed > 0 {
		res.Outcome = "failures"
		return res, verifyFailures
	}
	res.Outcome = "all_opened"
	if o.strict && res.PolicyRefused > 0 {
		return res, verifyFailures
	}
	return res, verifyAllOpened
}

// checkRevision opens a revision in every export and, if it opens, runs
// today's content policy over it. It is a variable so that a test can make a
// revision take longer than the bound.
var checkRevision = func(rec postgres.ReportRecord) (reason, format string, codes []string) {
	if reason, format = openStored(rec); reason != "" {
		return reason, format, nil
	}
	return "", "", contentPolicy(rec)
}

// checkWithin is checkRevision within bound: past it the revision fails with
// render_timeout and the caller stops the walk. Rendering takes no context,
// so the unfinished check is left to the end of the process, which follows
// at once; nothing else runs beside it.
func checkWithin(rec postgres.ReportRecord, bound time.Duration) (reason, format string, codes []string) {
	type result struct {
		reason, format string
		codes          []string
	}
	done := make(chan result, 1)
	go func() {
		var r result
		r.reason, r.format, r.codes = checkRevision(rec)
		done <- r
	}()
	t := time.NewTimer(bound)
	defer t.Stop()
	select {
	case r := <-done:
		return r.reason, r.format, r.codes
	case <-t.C:
		return reasonRenderTimeout, "", nil
	}
}

// contentPolicy is today's build-time content policy over a revision that
// opened (report.ContentPolicy): codes only.
func contentPolicy(rec postgres.ReportRecord) []string {
	r, err := report.OpenStored(rec.Body, rec.BodySHA256)
	if err != nil {
		return nil
	}
	return report.ContentPolicy(r)
}

func finishVerify(res *verifyResult, builders map[string]*verifyBuilder) {
	keys := make([]string, 0, len(builders))
	for k := range builders {
		keys = append(keys, k)
	}
	// Numeric builder versions in order, others after them.
	slices.SortFunc(keys, func(a, b string) int {
		x, errA := strconv.Atoi(a)
		y, errB := strconv.Atoi(b)
		switch {
		case errA == nil && errB == nil:
			return x - y
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		}
		if a < b {
			return -1
		}
		return 1
	})
	for _, k := range keys {
		res.Builders = append(res.Builders, *builders[k])
	}
}

// openStored opens rec through the API's read path (httpapi.RenderReport:
// the digest, strict decoding, read-time validation, projection and
// rendering) in every export, and names why it does not open ("" when it
// does).
func openStored(rec postgres.ReportRecord) (reason, format string) {
	for _, ex := range verifyExports {
		if reason := renderStored(rec, ex.format, ex.includeCode, ex.detail); reason != "" {
			if reason == reasonRenderFailed || reason == reasonRenderPanic {
				return reason, ex.format
			}
			return reason, ""
		}
	}
	return "", ""
}

func renderStored(rec postgres.ReportRecord, format string, includeCode bool, detail string) (reason string) {
	defer func() {
		if recover() != nil {
			reason = reasonRenderPanic
		}
	}()
	if _, err := httpapi.RenderReport(rec, format, includeCode, detail); err == nil {
		return ""
	}
	_, err := report.OpenStored(rec.Body, rec.BodySHA256)
	switch {
	case err == nil:
		return reasonRenderFailed
	case report.OpenStoredReason(err) == report.StoredDigestMismatch:
		return reasonDigestMismatch
	}
	if _, err := report.Decode(rec.Body); err != nil {
		return reasonNotAReport
	}
	return reasonInvalid
}

// printVerify is the text form: one row per builder version, the failed
// revisions and where to resume.
func printVerify(out io.Writer, res verifyResult) {
	fmt.Fprintf(out, "database schema   %d of %d (%s)\n", res.Schema.Applied, res.Schema.Latest, res.Schema.State)
	fmt.Fprintf(out, "this binary       report builder %s, report schema %s\n", res.ReportBuilder, res.ReportSchema)
	if res.Outcome == "refused" {
		fmt.Fprintf(out, "refused           %s: %s\n", res.RefusedBecause, refusalAdvice[res.RefusedBecause])
		return
	}
	if res.Schema.State == "outdated" {
		fmt.Fprintln(out, "note              this binary's migrations are not applied yet; reading stored reports needs none of them")
	}
	w := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "BUILDER\tREVISIONS\tOPENED\tFAILED\tREASONS")
	for _, b := range res.Builders {
		reasons := ""
		for _, r := range []string{reasonDigestMismatch, reasonNotAReport, reasonInvalid, reasonRenderFailed, reasonRenderPanic, reasonRenderTimeout} {
			if n := b.Reasons[r]; n > 0 {
				if reasons != "" {
					reasons += ", "
				}
				reasons += fmt.Sprintf("%s %d", r, n)
			}
		}
		if reasons == "" {
			reasons = "-"
		}
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%s\n", b.BuilderVersion, b.Count, b.Opened, b.Failed, reasons)
	}
	_ = w.Flush()
	for _, b := range res.Builders {
		for _, f := range b.Failures {
			extra := ""
			if f.Format != "" {
				extra = " (" + f.Format + ")"
			}
			fmt.Fprintf(out, "failed  report %s  run %s  revision %d  builder %s  %s%s\n", f.ReportID, f.RunID, f.Revision, b.BuilderVersion, f.Reason, extra)
		}
		if b.FailuresTruncated {
			fmt.Fprintf(out, "failed  builder %s: more failed revisions than listed (--failures)\n", b.BuilderVersion)
		}
	}
	for _, b := range res.Builders {
		if b.Policy.Refused == 0 {
			continue
		}
		codes := ""
		for _, c := range report.PolicyCodes {
			if n := b.Policy.Codes[c]; n > 0 {
				if codes != "" {
					codes += ", "
				}
				codes += fmt.Sprintf("%s %d", c, n)
			}
		}
		fmt.Fprintf(out, "policy  builder %s: %d opened revisions today's content policy would refuse (%s)\n", b.BuilderVersion, b.Policy.Refused, codes)
		for _, p := range b.Policy.Revisions {
			fmt.Fprintf(out, "policy  report %s  run %s  revision %d  %s\n", p.ReportID, p.RunID, p.Revision, strings.Join(p.Codes, ","))
		}
		if b.Policy.RevisionsTruncated {
			fmt.Fprintf(out, "policy  builder %s: more revisions than listed (--failures)\n", b.BuilderVersion)
		}
	}
	fmt.Fprintf(out, "verified %d, opened %d, failed %d", res.Verified, res.Opened, res.Failed)
	if res.Gone > 0 {
		fmt.Fprintf(out, ", purged during the walk %d", res.Gone)
	}
	if res.PolicyRefused > 0 {
		fmt.Fprintf(out, ", refused by today's content policy %d", res.PolicyRefused)
		if !res.StrictPolicy {
			fmt.Fprint(out, " (informational; --strict-policy fails on them)")
		}
	}
	fmt.Fprintln(out)
	if res.StoppedAt != nil {
		fmt.Fprintf(out, "stopped report %s did not render within --revision-timeout\n", *res.StoppedAt)
	}
	if !res.Complete && res.LastReportID != nil {
		fmt.Fprintf(out, "not every revision was read; continue with --after %s\n", *res.LastReportID)
	}
}

var refusalAdvice = map[string]string{
	"schema_newer":           "a later CODEYE release migrated this database; verify with that release's binary",
	"schema_inconsistent":    "the migration history does not match this binary's migrations; check the database with codeye doctor",
	"schema_without_reports": "the database has no reports table yet (migration " + strconv.Itoa(postgres.StoredReportsSince) + ")",
	"schema_unreadable":      "the migration history cannot be read",
}

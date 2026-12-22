package report

import (
	"bytes"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// currentOverview is the overview a builder of r's version stores after a
// test edited the sections: with the opening from OpeningSince on.
func currentOverview(r Report) Overview {
	o := overviewOf(r)
	if builderAtLeast(r.Builder.Version, OpeningSince) {
		r.Overview = &o
		o.Opening = openingOf(r)
	}
	return o
}

// fileOnlyLedgerForTest turns a current report into one an older builder
// wrote: the ledger of its version and, before CitedLinesSince, the review
// artifacts under the decoders of the earlier record schemas.
func fileOnlyLedgerForTest(r *Report) {
	// Builders before LeadsSince planned no lead follow-up.
	if version, err := strconv.Atoi(r.Builder.Version); err == nil && version < LeadsSince {
		withoutLeadsForTest(r)
	}
	if version, err := strconv.Atoi(r.Builder.Version); err == nil && version < TriageSince {
		withoutTriageForTest(r)
	}
	if version, err := strconv.Atoi(r.Builder.Version); err == nil && version < CitedLinesSince {
		cited := reviewRecordKey(record.SchemaVersionCitedLines).String()
		for i := range r.Artifacts {
			a := &r.Artifacts[i]
			if a.Decoder == nil || *a.Decoder != cited {
				continue
			}
			key := reviewRecordKey(record.SchemaVersion).String()
			if _, _, ok := record.SliceTask(deref(a.TaskKey)); ok {
				key = reviewRecordKey(record.SchemaVersionSlice).String()
			} else if deref(a.TaskKey) == record.TaskContract {
				key = reviewRecordKey(record.SchemaVersionContract).String()
			}
			a.Decoder = &key
		}
	}
	if r.CodeReview == nil || r.CodeReview.Ledger == nil {
		return
	}
	if r.Builder.Version == "5" {
		r.CodeReview.Ledger = nil
	} else {
		ledger := r.CodeReview.Ledger
		ledger.Files = nil
		for i := range ledger.Modules {
			ledger.Modules[i].FilesAccepted, ledger.Modules[i].FilesRequested = nil, nil
		}
		ledger.Status = ledgerStatus(*ledger, r.Tasks)
	}
	overview := currentOverview(*r)
	r.Overview = &overview
}

// withoutTriageForTest removes what the diagnostic triage slots added to a
// current report: an earlier builder's plan had no triage tasks. The
// example reports' triage made no finding.
func withoutTriageForTest(r *Report) {
	triage := func(key *string) bool { return key != nil && isTriageTask(*key) }
	r.Tasks = slices.DeleteFunc(r.Tasks, func(t Task) bool { return isTriageTask(t.Key) })
	r.Artifacts = slices.DeleteFunc(r.Artifacts, func(a Artifact) bool { return triage(a.TaskKey) })
	calls := len(r.Coverage.ReviewCalls)
	r.Coverage.ReviewCalls = slices.DeleteFunc(r.Coverage.ReviewCalls, func(c ReviewCall) bool { return isTriageTask(c.TaskKey) })
	removed := calls - len(r.Coverage.ReviewCalls)
	r.Coverage.AIReview.OptionalTasks = slices.DeleteFunc(r.Coverage.AIReview.OptionalTasks, func(t AIReviewTask) bool { return isTriageTask(t.Key) })
	if cr := r.CodeReview; cr != nil {
		cr.DiagnosticTriage = nil
		cr.Calls, cr.AcceptedCalls = 0, 0
		for _, c := range r.Coverage.ReviewCalls {
			cr.Calls++
			if c.Outcome == record.OutcomeAccepted {
				cr.AcceptedCalls++
			}
		}
		if l := cr.Ledger; l != nil && l.CallsUsed != nil {
			n := *l.CallsUsed - removed
			l.CallsUsed = &n
		}
	}
}

// withoutLeadsForTest drops the lead follow-up tasks, their artifacts and
// calls and the lead_followups object. The investigate records keep their
// schema (no example investigation names a lead).
func withoutLeadsForTest(r *Report) {
	leads := func(key *string) bool { return key != nil && isLeadsTask(*key) }
	r.Tasks = slices.DeleteFunc(r.Tasks, func(t Task) bool { return isLeadsTask(t.Key) })
	r.Artifacts = slices.DeleteFunc(r.Artifacts, func(a Artifact) bool { return leads(a.TaskKey) })
	r.Coverage.ReviewCalls = slices.DeleteFunc(r.Coverage.ReviewCalls, func(c ReviewCall) bool { return isLeadsTask(c.TaskKey) })
	r.Coverage.AIReview.OptionalTasks = slices.DeleteFunc(r.Coverage.AIReview.OptionalTasks, func(t AIReviewTask) bool { return isLeadsTask(t.Key) })
	// An investigation offered leads is on schema 0.9 (with no lead, its
	// content is that of 0.7); an earlier builder wrote it on 0.7.
	leadsKey, cited := reviewRecordKey(record.SchemaVersionLeads).String(), reviewRecordKey(record.SchemaVersionCitedLines).String()
	for i := range r.Artifacts {
		if a := &r.Artifacts[i]; a.Decoder != nil && *a.Decoder == leadsKey {
			a.Decoder = &cited
		}
	}
	if cr := r.CodeReview; cr != nil {
		cr.LeadFollowups = nil
		cr.Roles = slices.DeleteFunc(cr.Roles, func(t AIReviewTask) bool { return isLeadsTask(t.Key) })
	}
}

func countAddedCallForTest(r *Report) {
	if r.CodeReview != nil && r.CodeReview.Ledger != nil && r.CodeReview.Ledger.CallsUsed != nil {
		n := *r.CodeReview.Ledger.CallsUsed + 1
		r.CodeReview.Ledger.CallsUsed = &n
	}
}

// CODEYE_REAL_REPORT names a stored report.json of a real run (kept outside
// the repository). It must still read and render; the test logs the line
// count of each Markdown form.
func TestRealReportRenders(t *testing.T) {
	path := os.Getenv("CODEYE_REAL_REPORT")
	if path == "" {
		t.Skip("CODEYE_REAL_REPORT not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	digest := Digest(raw)
	for _, detail := range []string{DetailSummary, DetailFull} {
		md := RenderMarkdownAt(r, digest, Korean, detail)
		html, err := RenderHTMLAt(r, digest, Korean, detail)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(md, []byte("%!")) || bytes.Contains(html, []byte("%!")) {
			t.Fatalf("format error in the %s rendering", detail)
		}
		checkInPageLinks(t, html)
		checkTableWidths(t, string(md))
		t.Logf("builder %s, %s: markdown %d lines, html %d bytes", r.Builder.Version, detail, strings.Count(string(md), "\n"), len(html))
		if out := os.Getenv("CODEYE_REAL_REPORT_OUT"); out != "" {
			if err := os.WriteFile(out+"."+detail+".md", md, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

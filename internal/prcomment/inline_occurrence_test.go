package prcomment

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// occurrence is an action item with fingerprint fp(n) and its own ID: a
// fingerprint is a group key, so two items may share one.
func occurrence(id string, n int, path string, start, end int) report.Finding {
	f := finding(n, "high", path, start, end)
	f.ID = id
	return f
}

// countsOf is what the five counts of an outcome add up to.
func countsOf(o postgres.InlineOutcome) int {
	return o.Posted + o.Already + o.Outside + o.OverLimit + o.NotPosted
}

// Two action items with one fingerprint are two occurrences: the one on a
// changed line is commented even when the first is off the diff; a later run
// pairs the commented occurrence with its row (same file, nearest lines) even
// after it shifted, and comments only the occurrence beyond the rows; a run
// with fewer occurrences than rows comments nothing again.
func TestLineCommentsOccurrencesOfOneFingerprint(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}})
	m := newMem()
	p := inlinePoster(fake, m)
	c := github.New(fake.URL, token)
	ctx := context.Background()

	off, on := occurrence("dup_off", 1, "svc/a.go", 40, 40), occurrence("dup_on", 1, "svc/a.go", 2, 2)
	r := &report.Report{Findings: []report.Finding{off, on}}
	res := p.inline(ctx, c, "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
	if res.outcome.Posted != 1 || res.outcome.Outside != 1 || countsOf(res.outcome) != 2 || !res.onLines[on.ID] || res.onLines[off.ID] {
		t.Fatalf("first run %+v on %v", res.outcome, res.onLines)
	}
	if rows := m.postedRows(); len(rows) != 1 || rows[0].Ordinal != 1 || rows[0].LocationStart != 2 {
		t.Fatalf("rows %+v", rows)
	}

	// A push: the commented occurrence shifted by one line, the other came
	// onto a changed line.
	fake.SetHead("acme/widget", 7, headB)
	shifted, arrived := occurrence("dup_on", 1, "svc/a.go", 3, 3), occurrence("dup_off", 1, "svc/a.go", 23, 23)
	res = p.inline(ctx, c, "codeye-bot", job(runB, headB, 1), source(runB, 10), &report.Report{Findings: []report.Finding{arrived, shifted}}, headB, false)
	if res.outcome.Already != 1 || res.outcome.Posted != 1 || countsOf(res.outcome) != 2 || !res.onLines[shifted.ID] || !res.onLines[arrived.ID] {
		t.Fatalf("second run %+v", res.outcome)
	}
	reviews := fake.Reviews("acme/widget", 7)
	if len(reviews) != 2 || len(reviews[1].Comments) != 1 || reviews[1].Comments[0].Line != 23 {
		t.Fatalf("reviews %+v", reviews)
	}
	var ordinals []int
	for _, row := range m.postedRows() {
		ordinals = append(ordinals, row.Ordinal)
	}
	if fmt.Sprint(ordinals) != "[1 2]" {
		t.Fatalf("ordinals %v", ordinals)
	}

	// One occurrence left, two rows: it is one already commented.
	runC := "cccccccc-0000-4000-8000-000000000003"
	res = p.inline(ctx, c, "codeye-bot", job(runC, headB, 1), source(runC, 10), &report.Report{Findings: []report.Finding{occurrence("dup_on", 1, "svc/a.go", 4, 4)}}, headB, false)
	if res.outcome.Already != 1 || countsOf(res.outcome) != 1 || len(fake.Reviews("acme/widget", 7)) != 2 {
		t.Fatalf("third run %+v", res.outcome)
	}
}

// Generated runs with repeated fingerprints, items off the diff, a line
// GitHub refuses, small limits and last attempts: every action item lands in
// exactly one of the five counts, only items paired with a posted row or
// posted now are marked as on the lines, and no occurrence gets two rows.
func TestLineCommentCountsCoverEveryActionItem(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	lines := []int{2, 3, 4, 5, 10, 23, 30}
	for n := range 60 {
		fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 4}, {22, 24}}})
		m := newMem()
		p := inlinePoster(fake, m)
		c := github.New(fake.URL, token)
		for run := range 3 {
			runID := fmt.Sprintf("%08x-0000-4000-8000-%012x", n+1, run+1)
			var fs []report.Finding
			for i := range 1 + rng.IntN(8) {
				l := lines[rng.IntN(len(lines))]
				f := occurrence(fmt.Sprintf("f_%d_%d", run, i), 1+rng.IntN(3), "svc/a.go", l, l)
				if rng.IntN(6) == 0 {
					f.FingerprintBasis = nil
				}
				fs = append(fs, f)
			}
			r := &report.Report{Findings: fs}
			items := report.ActionItems(*r)
			limit := 1 + rng.IntN(5)
			last := rng.IntN(3) == 0
			res := p.inline(context.Background(), c, "codeye-bot", job(runID, headA, 1), source(runID, limit), r, headA, last)
			o := res.outcome
			if countsOf(o) != len(items) {
				t.Fatalf("case %d run %d: %d items, counts %+v", n, run, len(items), o)
			}
			if len(res.onLines) != o.Posted+o.Already {
				t.Fatalf("case %d run %d: %d marked on the lines, %+v", n, run, len(res.onLines), o)
			}
			if o.State == "" || (o.NotPosted > 0 && o.Reason == "") {
				t.Fatalf("case %d run %d: state %q reason %q %+v", n, run, o.State, o.Reason, o)
			}
			seen := map[string]bool{}
			for _, row := range m.rowsNow() {
				k := fmt.Sprintf("%s#%d", row.Fingerprint, row.Ordinal)
				if seen[k] {
					t.Fatalf("case %d: two rows for %s", n, k)
				}
				seen[k] = true
			}
		}
	}
}

// A 2xx GitHub sends that CODEYE cannot read (not JSON, or over the size
// limit) is an unknown outcome: the rows stay and the next attempt finds the
// review by its marker instead of sending it again.
func TestLineCommentUnreadableAnswerIsUnknown(t *testing.T) {
	for name, answer := range map[string][]byte{
		"not json":  []byte(`{"id": oops`),
		"too large": append([]byte(`{"id":1,"body":"`), append(bytes.Repeat([]byte("x"), 8<<20), '"', '}')...),
	} {
		t.Run(name, func(t *testing.T) {
			fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
			fake.SetReviewAnswer(answer)
			m := newMem()
			p := inlinePoster(fake, m)
			r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "low", "svc/a.go", 3, 3)}}
			res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
			if !res.retry || res.outcome.Reason != InlineReasonOutcomeUnknown || res.outcome.Posted != 0 || len(m.rowsNow()) != 2 || countsOf(res.outcome) != 2 {
				t.Fatalf("unreadable %+v rows %d", res.outcome, len(m.rowsNow()))
			}
			fake.SetReviewAnswer(nil)
			res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
			if res.outcome.Posted != 2 || res.outcome.State != postgres.InlineOutcomePosted || len(fake.Reviews("acme/widget", 7)) != 1 || reviewRequests(fake) != 1 {
				t.Fatalf("next attempt %+v, %d reviews", res.outcome, len(fake.Reviews("acme/widget", 7)))
			}
		})
	}
}

// A 422 that says the endpoint was spammed, and a split whose two halves are
// both refused before any review was made, are a rate limit: no further
// splitting, the attempt is repeated. On the last attempt the split goes on
// and only refused comments are counted as refused.
func TestLineCommentsEndpointLimited(t *testing.T) {
	four := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "high", "svc/a.go", 3, 3), finding(3, "high", "svc/a.go", 4, 4), finding(4, "high", "svc/a.go", 23, 23)}}

	spam := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}})
	spam.FailPrefix, spam.FailMethod, spam.FailStatus, spam.FailBody = "/repos/acme/widget/pulls/7/reviews", http.MethodPost, 422, "Validation Failed: the endpoint has been spammed."
	m := newMem()
	res := inlinePoster(spam, m).inline(context.Background(), github.New(spam.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), four, headA, false)
	if !res.retry || res.outcome.State != postgres.InlineOutcomePending || res.outcome.Reason != github.KindRateLimited || reviewRequests(spam) != 1 || len(m.rowsNow()) != 0 || countsOf(res.outcome) != 4 {
		t.Fatalf("spammed %+v, %d requests", res.outcome, reviewRequests(spam))
	}

	// GitHub (the fake) accepts no line at all, as a limited endpoint would.
	for _, last := range []bool{false, true} {
		refused := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{})
		m := newMem()
		res := inlinePoster(refused, m).inline(context.Background(), github.New(refused.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), four, headA, last)
		switch {
		case !last && (!res.retry || res.outcome.Reason != github.KindRateLimited || reviewRequests(refused) != 3):
			t.Fatalf("both halves refused %+v, %d requests", res.outcome, reviewRequests(refused))
		case last && (res.retry || res.outcome.Reason != InlineReasonReviewRejected || res.outcome.State != postgres.InlineOutcomeFailed || reviewRequests(refused) != 7):
			t.Fatalf("last attempt %+v, %d requests", res.outcome, reviewRequests(refused))
		}
		if len(m.rowsNow()) != 0 || countsOf(res.outcome) != 4 {
			t.Fatalf("last=%v rows %d %+v", last, len(m.rowsNow()), res.outcome)
		}
	}
}

// Every not-posted item has a reason: another run sending it is
// being_sent_elsewhere (skipped, not failed, when it is the only cause), a
// comment that cannot be built is comment_unavailable.
func TestLineCommentReasons(t *testing.T) {
	res := (&inlineResult{elsewhere: 2, outcome: postgres.InlineOutcome{NotPosted: 2}}).finish()
	if res.outcome.State != postgres.InlineOutcomeSkipped || res.outcome.Reason != InlineReasonSentElsewhere {
		t.Fatalf("elsewhere %+v", res.outcome)
	}
	res = (&inlineResult{elsewhere: 1, outcome: postgres.InlineOutcome{NotPosted: 1, Already: 1}}).finish()
	if res.outcome.State != postgres.InlineOutcomePartial || res.outcome.Reason != InlineReasonSentElsewhere {
		t.Fatalf("elsewhere with comments %+v", res.outcome)
	}
	res = (&inlineResult{elsewhere: 1, unavailable: 1, outcome: postgres.InlineOutcome{NotPosted: 2}}).finish()
	if res.outcome.State != postgres.InlineOutcomeFailed || res.outcome.Reason != InlineReasonCommentUnavailable {
		t.Fatalf("unavailable %+v", res.outcome)
	}
	for _, reason := range []string{InlineReasonSentElsewhere, InlineReasonCommentUnavailable} {
		if _, ok := inlineReasons[reason]; !ok {
			t.Fatalf("no words for %s", reason)
		}
	}
}

// A permanently rate-limited review endpoint never holds back the result
// comment: it is posted on the first attempt with the line comments shown as
// pending, each later attempt tries the line comments again, and the last
// one ends them with the reason. There is one result comment throughout.
func TestResultCommentIsNotDelayedByLineComments(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "gateway.go", Status: "modified", Patch: patchOf("@@ -1,10 +1,20 @@", strings.Repeat(" l\n", 19)+" l")}},
		map[string][][2]int{"gateway.go": {{1, 20}}})
	fake.FailPrefix, fake.FailMethod, fake.FailStatus = "/repos/acme/widget/pulls/7/reviews", http.MethodPost, 429
	m := newMem()
	p := inlinePoster(fake, m)
	body := exampleReport(t)
	for attempt := 1; attempt <= MaxAttempts; attempt++ {
		m.versions[runA] = 100
		m.sources[runA] = storedSource(postgres.CommentPreview{RunID: runA, ProjectID: project, Pin: pin(headA, true), Version: 100, ReportRevision: 1, ReportBody: body, InlineLimit: 10})
		m.due = append(m.due, postgres.CommentJob{RunID: runA, ProjectID: project, Pin: pin(headA, true), Version: 100, Attempts: attempt, ReportRevision: 1})
		if _, err := p.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		o := m.outcomes[runA]
		cs := fake.Comments("acme/widget", 7)
		if len(cs) != 1 || o.CommentID != cs[0].ID {
			t.Fatalf("attempt %d: %d result comments, outcome %+v", attempt, len(cs), o)
		}
		switch {
		case attempt < MaxAttempts && (o.State != postgres.CommentPending || o.Inline.State != postgres.InlineOutcomePending || !strings.Contains(cs[0].Body, "아직 남기는 중")):
			t.Fatalf("attempt %d: %+v %+v\n%s", attempt, o, o.Inline, cs[0].Body)
		case attempt == MaxAttempts && (o.State != postgres.CommentPosted || o.Inline.State != postgres.InlineOutcomeFailed || o.Inline.Reason != github.KindRateLimited || strings.Contains(cs[0].Body, "아직 남기는 중")):
			t.Fatalf("last attempt: %+v %+v\n%s", o, o.Inline, cs[0].Body)
		}
	}
	if len(fake.Reviews("acme/widget", 7)) != 0 {
		t.Fatal("a review was made")
	}
}

// Locations are repository paths, as GitHub's file names are: a pull-request
// run analyses a Git project, which has no sub-directory scope (only local
// folder projects have a relative path), and a location whose path is not a
// file of the pull request exactly is outside the changes, never guessed.
func TestLineCommentPathsAreRepositoryPaths(t *testing.T) {
	if err := (domain.Source{Kind: domain.SourceGit, ProviderID: domain.NewID(), RepositoryURL: "https://github.com/acme/widget", RelativePath: "svc"}).Validate(); err == nil {
		t.Fatal("a Git project with a sub-directory scope was accepted")
	}
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	r := &report.Report{Findings: []report.Finding{finding(1, "high", "a.go", 2, 2), finding(2, "high", "./svc/a.go", 2, 2), finding(3, "high", "/svc/a.go", 2, 2)}}
	res := inlinePoster(fake, m).inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
	if res.outcome.Outside != 3 || res.outcome.State != postgres.InlineOutcomeNothing || fake.Writes() != 0 {
		t.Fatalf("%+v", res.outcome)
	}
}

// Another run claims the first occurrence of a fingerprint between this
// run's reading of the rows and its claim (it may have paired the items
// differently): this attempt sends none of that fingerprint and releases its
// own claim of it, so no item is commented twice; other fingerprints go on.
func TestLineCommentsLostOccurrenceReleasesTheFingerprint(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}})
	m := newMem()
	m.claimHook = func() {
		m.inline.rows = append(m.inline.rows, postgres.InlineComment{ID: domain.NewID(), RunID: runB, Fingerprint: fp(1), Ordinal: 1, CommitSHA: headA, Path: "svc/a.go",
			LocationStart: 3, LocationEnd: 3, StartLine: 3, Line: 3, State: postgres.InlineSending, BatchID: domain.NewID(), UpdatedAt: m.clock()})
	}
	x, y, other := occurrence("x", 1, "svc/a.go", 2, 2), occurrence("y", 1, "svc/a.go", 3, 3), finding(2, "high", "svc/a.go", 23, 23)
	res := inlinePoster(fake, m).inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10),
		&report.Report{Findings: []report.Finding{x, y, other}}, headA, false)
	if res.outcome.Posted != 1 || res.outcome.NotPosted != 2 || res.outcome.Reason != InlineReasonSentElsewhere || res.outcome.State != postgres.InlineOutcomePartial || countsOf(res.outcome) != 3 {
		t.Fatalf("%+v", res.outcome)
	}
	rv := fake.Reviews("acme/widget", 7)
	if len(rv) != 1 || len(rv[0].Comments) != 1 || rv[0].Comments[0].Line != 23 {
		t.Fatalf("reviews %+v", rv)
	}
	for _, row := range m.rowsNow() {
		if row.Fingerprint == fp(1) && row.RunID == runA {
			t.Fatalf("this run kept a claim of the lost fingerprint: %+v", row)
		}
	}
}

// The line comments of one job are cut off after the inline window (here a
// review GitHub never finishes): the result comment is still posted on that
// attempt, and the review's rows stay for a later attempt to settle.
func TestLineCommentsWindowLeavesTimeForTheResultComment(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "gateway.go", Status: "modified", Patch: patchOf("@@ -1,10 +1,20 @@", strings.Repeat(" l\n", 19)+" l")}},
		map[string][][2]int{"gateway.go": {{1, 20}}})
	release := fake.HoldReviews()
	t.Cleanup(release)
	m := newMem()
	p := inlinePoster(fake, m)
	p.InlineWindow = 300 * time.Millisecond
	m.versions[runA] = 100
	m.sources[runA] = storedSource(postgres.CommentPreview{RunID: runA, ProjectID: project, Pin: pin(headA, true), Version: 100, ReportRevision: 1, ReportBody: exampleReport(t), InlineLimit: 10})
	m.due = append(m.due, postgres.CommentJob{RunID: runA, ProjectID: project, Pin: pin(headA, true), Version: 100, Attempts: 1, ReportRevision: 1})
	start := time.Now()
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := m.outcomes[runA]
	if time.Since(start) > 10*time.Second || len(fake.Comments("acme/widget", 7)) != 1 || o.State != postgres.CommentPending || o.CommentID == 0 ||
		o.Inline.Reason != InlineReasonOutcomeUnknown || len(m.rowsNow()) != 1 {
		t.Fatalf("after %s: %+v %+v rows %d", time.Since(start), o, o.Inline, len(m.rowsNow()))
	}
}

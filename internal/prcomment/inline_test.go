package prcomment

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The line comments of a pull-request run (docs/GITHUB.md#변경-줄-댓글,
// decision A104) against the fake GitHub API: which action items land on
// which lines, the one review that carries them, the cap and the order, the
// text GitHub receives, the database rows that keep a later attempt or run
// from repeating them, and every failure recorded without claiming a post.

// memInline are the line-comment rows of the in-memory store (one pull
// request), unique per fingerprint and ordinal like the table; mu lets two posters share
// them.
type memInline struct {
	mu   sync.Mutex
	rows []postgres.InlineComment
}

func (m *memStore) PullRequestInlineComments(context.Context, string) ([]postgres.InlineComment, error) {
	if m.failInline {
		return nil, fmt.Errorf("database down")
	}
	m.inline.mu.Lock()
	defer m.inline.mu.Unlock()
	return append([]postgres.InlineComment(nil), m.inline.rows...), nil
}

func (m *memStore) ClaimInlineComments(_ context.Context, run, commit string, claims []postgres.InlineClaim) (string, []postgres.InlineComment, error) {
	m.inline.mu.Lock()
	defer m.inline.mu.Unlock()
	if m.claimHook != nil {
		m.claimHook()
		m.claimHook = nil
	}
	batch := domain.NewID()
	var out []postgres.InlineComment
	for _, c := range claims {
		dup := false
		for _, r := range m.inline.rows {
			if r.Fingerprint == c.Fingerprint && r.Ordinal == c.Ordinal {
				dup = true
			}
		}
		if dup {
			continue
		}
		if c.Ordinal < 1 {
			return "", nil, fmt.Errorf("no ordinal")
		}
		row := postgres.InlineComment{ID: domain.NewID(), RunID: run, Fingerprint: c.Fingerprint, Ordinal: c.Ordinal, CommitSHA: commit, Path: c.Path, LocationStart: c.LocationStart, LocationEnd: c.LocationEnd,
			StartLine: c.StartLine, Line: c.Line,
			State: postgres.InlineSending, BatchID: batch, UpdatedAt: m.clock()}
		m.inline.rows = append(m.inline.rows, row)
		out = append(out, row)
	}
	return batch, out, nil
}

func (m *memStore) FinishInlineComments(_ context.Context, review int64, posted map[string]postgres.InlinePostedComment) error {
	m.inline.mu.Lock()
	defer m.inline.mu.Unlock()
	for i := range m.inline.rows {
		r := &m.inline.rows[i]
		if c, ok := posted[r.ID]; ok && r.State == postgres.InlineSending {
			r.State, r.ReviewID = postgres.InlinePosted, &review
			if c.CommentID > 0 {
				id, url := c.CommentID, c.CommentURL
				r.CommentID, r.CommentURL = &id, &url
			}
		}
	}
	return nil
}

func (m *memStore) DropInlineComments(ctx context.Context, ids []string) error {
	_, err := m.drop(ids, 0)
	return err
}

func (m *memStore) DropStaleInlineComments(_ context.Context, ids []string, olderThan time.Duration) (int, error) {
	if olderThan <= 0 {
		return 0, fmt.Errorf("no age")
	}
	return m.drop(ids, olderThan)
}

// drop deletes the named sending rows, only those older than olderThan by
// the store's clock when it is set.
func (m *memStore) drop(ids []string, olderThan time.Duration) (int, error) {
	m.inline.mu.Lock()
	defer m.inline.mu.Unlock()
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	var keep []postgres.InlineComment
	for _, r := range m.inline.rows {
		if gone[r.ID] && r.State == postgres.InlineSending && (olderThan == 0 || m.clock().Sub(r.UpdatedAt) > olderThan) {
			continue
		}
		keep = append(keep, r)
	}
	n := len(m.inline.rows) - len(keep)
	m.inline.rows = keep
	return n, nil
}

// rowsNow copies the rows under the lock (another poster may be writing).
func (m *memStore) rowsNow() []postgres.InlineComment {
	m.inline.mu.Lock()
	defer m.inline.mu.Unlock()
	return append([]postgres.InlineComment(nil), m.inline.rows...)
}

func (m *memStore) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *memStore) postedRows() []postgres.InlineComment {
	var out []postgres.InlineComment
	for _, r := range m.rowsNow() {
		if r.State == postgres.InlinePosted {
			out = append(out, r)
		}
	}
	return out
}

func newMem() *memStore {
	return &memStore{sources: map[string]postgres.CommentPreview{}, posted: map[string]bool{}, versions: map[string]int64{}, outcomes: map[string]postgres.CommentOutcome{}}
}

func fp(n int) string { return fmt.Sprintf("fp2:%064x", n) }

// finding is an action item (a supported model finding on a primary path)
// with an fp2 identity at path:start-end.
func finding(n int, severity, path string, start, end int) report.Finding {
	return report.Finding{SchemaVersion: "0.1", ID: fmt.Sprintf("review_investigate_%d", n), Title: fmt.Sprintf("발견 %d", n), Severity: severity,
		Validation: report.ValidationSupported, Disposition: "open", Fingerprint: fp(n), FingerprintBasis: &report.FingerprintBasis{Scheme: "fp2", Producer: "model"},
		Locations: []report.Location{{Path: path, StartLine: start, EndLine: end}}, Impact: fmt.Sprintf("영향 %d", n),
		Conditions:     []report.Condition{{Statement: fmt.Sprintf("조건 %d", n), Status: "assumed"}},
		Recommendation: report.Recommendation{Summary: fmt.Sprintf("고칠 방향 %d", n)}}
}

func patchOf(lines ...string) *string {
	s := strings.Join(lines, "\n")
	return &s
}

// twoHunks: hunk 1 covers head lines 1-5 (a deletion after line 4), hunk 2
// covers 22-24.
var twoHunks = patchOf("@@ -1,4 +1,5 @@", " a", "+b", "+c", " d", "-old", " e", "@@ -20,2 +22,3 @@", " x", "+y", " z")

func inlineFake(t *testing.T, head string, files []githubtest.File, commentable map[string][][2]int) *githubtest.Server {
	t.Helper()
	fake := githubtest.New(token, "codeye-bot")
	t.Cleanup(fake.Close)
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: head,
		Files: files, Commentable: commentable})
	return fake
}

func inlinePoster(fake *githubtest.Server, m *memStore) *Poster {
	return &Poster{PublicOrigin: "https://codeye.example", Store: m, GitHub: func(context.Context, string) (*github.Client, string) {
		return github.New(fake.URL, token), "codeye-bot"
	}}
}

func job(run, head string, attempts int) postgres.CommentJob {
	return postgres.CommentJob{RunID: run, ProjectID: project, Pin: pin(head, true), Version: 100, Attempts: attempts, ReportRevision: 1}
}

func source(run string, limit int) postgres.CommentPreview {
	return postgres.CommentPreview{RunID: run, ProjectID: project, InlineLimit: limit}
}

// Locations on added and unchanged lines are commented, a range is clamped
// to the one hunk it starts in, a renamed file is found by its new path,
// and a location on deleted-only lines, before any hunk, in a file without
// a patch or with no fp2 identity stays in the result comment. The files
// listing is read across pages.
func TestLineCommentsMapOnlyDiffLines(t *testing.T) {
	files := []githubtest.File{
		{Filename: "svc/a.go", Status: "modified", Patch: twoHunks},
		{Filename: "svc/renamed.go", Status: "renamed", PreviousFilename: "svc/old.go", Patch: patchOf("@@ -10,2 +10,3 @@", " p", "+q", " r")},
		{Filename: "assets/logo.png", Status: "modified"},
		{Filename: "svc/gone.go", Status: "removed", Patch: patchOf("@@ -1,2 +0,0 @@", "-a", "-b")},
	}
	commentable := map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}, "svc/renamed.go": {{10, 12}}}
	fake := inlineFake(t, headA, files, commentable)
	fake.PerPage = 1
	noFP := finding(9, "high", "svc/a.go", 2, 2)
	noFP.FingerprintBasis = nil
	r := &report.Report{Findings: []report.Finding{
		finding(1, "high", "svc/a.go", 2, 3),        // added lines: a two-line comment
		finding(2, "medium", "svc/a.go", 4, 4),      // an unchanged line of the hunk
		finding(3, "medium", "svc/a.go", 4, 23),     // across both hunks: clamped to 4-5
		finding(4, "low", "svc/a.go", 10, 12),       // between the hunks
		finding(5, "low", "svc/renamed.go", 11, 11), // the head path of a rename
		finding(6, "low", "assets/logo.png", 1, 1),  // no patch
		finding(7, "low", "svc/gone.go", 1, 1),      // a removed file
		noFP,
	}}
	m := newMem()
	p := inlinePoster(fake, m)
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
	if res.retry || res.outcome.State != postgres.InlineOutcomePosted || res.outcome.Posted != 4 || res.outcome.Outside != 4 {
		t.Fatalf("outcome %+v", res.outcome)
	}
	reviews := fake.Reviews("acme/widget", 7)
	if len(reviews) != 1 || reviews[0].Event != "COMMENT" || reviews[0].CommitID != headA || len(reviews[0].Comments) != 4 {
		t.Fatalf("reviews %+v", reviews)
	}
	got := map[string]string{}
	for _, c := range reviews[0].Comments {
		got[c.Path+fmt.Sprintf(":%d-%d", c.StartLine, c.Line)] = c.Side + "/" + c.StartSide
	}
	want := map[string]string{"svc/a.go:2-3": "RIGHT/RIGHT", "svc/a.go:0-4": "RIGHT/", "svc/a.go:4-5": "RIGHT/RIGHT", "svc/renamed.go:0-11": "RIGHT/"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("comments at %v, want %v", got, want)
	}
	pages := 0
	for _, rq := range fake.Requests() {
		if strings.HasSuffix(rq.Path, "/pulls/7/files") {
			pages++
		}
	}
	if pages != len(files) {
		t.Fatalf("files read in %d pages", pages)
	}
	if rows := m.postedRows(); len(rows) != 4 || rows[0].ReviewID == nil || rows[0].CommentID == nil || !strings.HasPrefix(*rows[0].CommentURL, "https://") {
		t.Fatalf("rows %+v", m.inline.rows)
	}
}

// At most the limit per run, in the report's order of action items: most
// severe first, the report's order within a severity; the rest are counted.
// All of them go in one review.
func TestLineCommentsCapAndOrder(t *testing.T) {
	var fs []report.Finding
	sev := []string{"low", "medium", "high", "critical"}
	for i := 1; i <= 12; i++ {
		fs = append(fs, finding(i, sev[i%4], "svc/a.go", 2, 2))
		fs[len(fs)-1].Locations[0].StartLine, fs[len(fs)-1].Locations[0].EndLine = i, i
	}
	lines := []string{"@@ -1,1 +1,12 @@"}
	for i := 1; i <= 12; i++ {
		lines = append(lines, "+l")
	}
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: patchOf(lines...)}}, map[string][][2]int{"svc/a.go": {{1, 12}}})
	m := newMem()
	p := inlinePoster(fake, m)
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: fs}, headA, false)
	if res.outcome.Posted != 10 || res.outcome.OverLimit != 2 || res.outcome.State != postgres.InlineOutcomePosted || res.outcome.Limit != 10 {
		t.Fatalf("outcome %+v", res.outcome)
	}
	reviews := fake.Reviews("acme/widget", 7)
	if len(reviews) != 1 || len(reviews[0].Comments) != 10 {
		t.Fatalf("%d reviews", len(reviews))
	}
	var order []int
	for _, c := range reviews[0].Comments {
		order = append(order, c.Line)
	}
	// critical: 3, 7, 11; high: 2, 6, 10; medium: 1, 5, 9; low: 4 (8 and 12 left).
	if fmt.Sprint(order) != "[3 7 11 2 6 10 1 5 9 4]" {
		t.Fatalf("order %v", order)
	}
	if !strings.Contains(reviews[0].Body, "10건") || !strings.Contains(reviews[0].Body, ReviewMarker(m.inline.rows[0].BatchID)) {
		t.Fatalf("review body %q", reviews[0].Body)
	}
}

// The text GitHub receives: no mention, reference, HTML, math, link or code
// block from stored text, only CODEYE's finding link, the automated-review
// note and the origin; and no token anywhere.
func TestLineCommentTextIsInert(t *testing.T) {
	f := finding(1, "high", "svc/a.go", 2, 2)
	f.Title = "@octocat #123 <script>alert(1)</script> $x^2$ [x](https://evil.example) GH-9"
	f.Impact = "```suggestion\nrm -rf /\n``` @org/team"
	f.Conditions = []report.Condition{{Statement: "acme/widget#7 www.evil.example $$a$$", Status: "verified"}}
	f.Recommendation.Summary = "<!-- codeye:line-comment id=00000000-0000-4000-8000-000000000000 --> 1234567890abcdef"
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	var logs bytes.Buffer
	p := inlinePoster(fake, m)
	p.Log = slog.New(slog.NewTextHandler(&logs, nil))
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: []report.Finding{f}}, headA, false)
	if res.outcome.Posted != 1 {
		t.Fatalf("outcome %+v", res.outcome)
	}
	body := fake.Reviews("acme/widget", 7)[0].Comments[0].Body
	t.Logf("line comment:\n%s", body)
	// Escaped characters show as text: what matters is that no unescaped
	// form is left.
	unescaped := strings.NewReplacer("\\<", "", "\\`", "", "\\[", "", "\\]", "").Replace(body)
	for _, bad := range []string{"@octocat", "@org", "#123", "#7", "<script", "](https://evil", "https://evil", "www.evil", "```", "GH-9", "1234567890abcdef", "<!-- codeye:line-comment id=00000000", token} {
		if strings.Contains(unescaped, bad) {
			t.Fatalf("comment carries %q:\n%s", bad, body)
		}
	}
	if strings.Contains(body, "rm ") || strings.Contains(body, "suggestion") {
		t.Fatalf("code from a block went out:\n%s", body)
	}
	for _, d := range []string{"$x", "$$a"} {
		if strings.Contains(body, d) && !strings.Contains(body, "\u2060"+d) {
			t.Fatalf("math not broken (%q):\n%s", d, body)
		}
	}
	link := "https://codeye.example/#/projects/" + project + "/runs/" + runA + "/findings/review_investigate_1"
	for _, want := range []string{"AI 코드 검토", "출처 구분: AI 코드 검토 후보", "심각도: 높음", "검증: ", "(" + link + ")", InlineMarker(m.inline.rows[0].ID)} {
		if !strings.Contains(body, want) {
			t.Fatalf("comment lacks %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "](") != 1 {
		t.Fatalf("more than CODEYE's own link:\n%s", body)
	}
	if strings.Contains(logs.String(), token) || strings.Contains(fmt.Sprintf("%+v", m.inline.rows), token) || strings.Contains(fmt.Sprintf("%+v", res.outcome), token) {
		t.Fatal("token text left the client")
	}
	// A tool finding says so.
	tool := finding(2, "low", "svc/a.go", 3, 3)
	tool.FingerprintBasis.Producer = "tool"
	tool.ID = "fnd_00000000000000000002"
	p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: []report.Finding{tool}}, headA, false)
	rv := fake.Reviews("acme/widget", 7)
	if len(rv) != 2 || !strings.Contains(rv[1].Comments[0].Body, "출처 구분: 도구 진단") {
		t.Fatalf("tool finding comment %+v", rv)
	}
}

// Without a public address the comment has no link at all, and a project
// that omits the report link omits the finding link too.
func TestLineCommentWithoutPublicAddress(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	for _, omit := range []bool{false, true} {
		m := newMem()
		p := inlinePoster(fake, m)
		src := source(runA, 10)
		if omit {
			src.OmitCommentReportLink = true
		} else {
			p.PublicOrigin = ""
		}
		f := finding(1, "high", "svc/a.go", 2, 2)
		f.Fingerprint = fp(100 + len(fake.Reviews("acme/widget", 7)))
		p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), src, &report.Report{Findings: []report.Finding{f}}, headA, false)
		rv := fake.Reviews("acme/widget", 7)
		body := rv[len(rv)-1].Comments[0].Body
		if strings.Contains(body, "](") || strings.Contains(body, "codeye.example") || strings.Contains(body, msg("finding_link")) {
			t.Fatalf("omit=%v link in:\n%s", omit, body)
		}
	}
}

// The same run twice, a later run on the same head, and later runs on new
// heads: a finding (its fingerprint) is commented once per pull request, so
// one already commented is never sent again, neither where it was, nor when
// its lines moved, nor when it disappeared and came back; a new finding is;
// another account's reply stays.
func TestLineCommentsAreNotRepeated(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}})
	m := newMem()
	p := inlinePoster(fake, m)
	ctx := context.Background()
	c := github.New(fake.URL, token)
	stay, move, fixed := finding(1, "high", "svc/a.go", 2, 2), finding(2, "high", "svc/a.go", 3, 3), finding(3, "high", "svc/a.go", 4, 4)
	r := &report.Report{Findings: []report.Finding{stay, move, fixed}}

	res := p.inline(ctx, c, "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
	if res.outcome.Posted != 3 || len(fake.Reviews("acme/widget", 7)) != 1 {
		t.Fatalf("first %+v", res.outcome)
	}
	fake.AddReview("acme/widget", 7, githubtest.Review{Author: "alice", Body: "thanks", CommitID: headA})
	// The same run again (a retry after the result comment failed).
	res = p.inline(ctx, c, "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
	if res.outcome.Posted != 3 || res.outcome.Already != 0 || len(fake.Reviews("acme/widget", 7)) != 2 || res.outcome.State != postgres.InlineOutcomePosted {
		t.Fatalf("same run again %+v", res.outcome)
	}
	// Another run on the same head.
	res = p.inline(ctx, c, "codeye-bot", job(runB, headA, 1), source(runB, 10), r, headA, false)
	if res.outcome.Posted != 0 || res.outcome.Already != 3 || len(fake.Reviews("acme/widget", 7)) != 2 || !res.onLines[stay.ID] {
		t.Fatalf("same head %+v", res.outcome)
	}
	// A push: one finding stays where it was, one moved to another hunk, one
	// was fixed, and one is new.
	fake.SetHead("acme/widget", 7, headB)
	moved := move
	moved.Locations = []report.Location{{Path: "svc/a.go", StartLine: 23, EndLine: 24}}
	fresh := finding(4, "high", "svc/a.go", 22, 22)
	runC := "cccccccc-0000-4000-8000-000000000003"
	res = p.inline(ctx, c, "codeye-bot", job(runC, headB, 1), source(runC, 10), &report.Report{Findings: []report.Finding{stay, moved, fresh}}, headB, false)
	reviews := fake.Reviews("acme/widget", 7)
	if res.outcome.Posted != 1 || res.outcome.Already != 2 || len(reviews) != 3 || !res.onLines[moved.ID] || res.outcome.State != postgres.InlineOutcomePosted {
		t.Fatalf("new head %+v %d reviews", res.outcome, len(reviews))
	}
	last := reviews[2]
	if last.CommitID != headB || len(last.Comments) != 1 || last.Comments[0].Line != 22 {
		t.Fatalf("new head review %+v", last)
	}
	if reviews[1].Author != "alice" || reviews[1].Body != "thanks" {
		t.Fatal("another account's review changed")
	}
	// The record keeps where the moved finding was commented.
	for _, row := range m.rowsNow() {
		if row.Fingerprint == move.Fingerprint && (row.Path != "svc/a.go" || row.LocationStart != 3 || row.Line != 3 || row.CommitSHA != headA) {
			t.Fatalf("moved finding's row %+v", row)
		}
	}
	// Another push: the fixed finding came back, in another file.
	back := fixed
	back.Locations = []report.Location{{Path: "svc/b.go", StartLine: 1, EndLine: 1}}
	runD := "dddddddd-0000-4000-8000-000000000005"
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headA,
		Files:       []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}, {Filename: "svc/b.go", Status: "added", Patch: patchOf("@@ -0,0 +1,2 @@", "+p", "+q")}},
		Commentable: map[string][][2]int{"svc/a.go": {{1, 5}, {22, 24}}, "svc/b.go": {{1, 2}}}})
	res = p.inline(ctx, c, "codeye-bot", job(runD, headA, 1), source(runD, 10), &report.Report{Findings: []report.Finding{back, fresh}}, headA, false)
	if res.outcome.Posted != 0 || res.outcome.Already != 2 || len(fake.Reviews("acme/widget", 7)) != 3 {
		t.Fatalf("came back %+v", res.outcome)
	}
	// A commented finding whose lines are no longer in the diff is still one
	// commented earlier, not one outside the changes.
	away := stay
	away.Locations = []report.Location{{Path: "svc/a.go", StartLine: 12, EndLine: 12}}
	runE := "eeeeeeee-0000-4000-8000-000000000006"
	res = p.inline(ctx, c, "codeye-bot", job(runE, headA, 1), source(runE, 10), &report.Report{Findings: []report.Finding{away}}, headA, false)
	if res.outcome.Already != 1 || res.outcome.Outside != 0 || res.outcome.State != postgres.InlineOutcomePosted || !res.onLines[away.ID] || len(fake.Reviews("acme/widget", 7)) != 3 {
		t.Fatalf("off the diff %+v", res.outcome)
	}
	for _, rq := range fake.Requests() {
		if rq.Method == http.MethodDelete || rq.Method == http.MethodPut || (rq.Method == http.MethodPatch && strings.Contains(rq.Path, "/pulls/")) {
			t.Fatalf("a review or comment was changed: %+v", rq)
		}
	}
}

// The limit is per run: a second attempt of the same run (the result
// comment failed) does not post what the first left over the limit.
func TestLineCommentLimitIsPerRun(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	p := inlinePoster(fake, m)
	r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "low", "svc/a.go", 3, 3)}}
	for attempt := 1; attempt <= 2; attempt++ {
		res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, attempt), source(runA, 1), r, headA, false)
		if res.outcome.Posted != 1 || res.outcome.OverLimit != 1 || len(fake.Reviews("acme/widget", 7)) != 1 {
			t.Fatalf("attempt %d: %+v, %d reviews", attempt, res.outcome, len(fake.Reviews("acme/widget", 7)))
		}
	}
	// A hunk grown around a finding that did not move: the same finding.
	wide := finding(3, "low", "svc/a.go", 3, 30)
	other := "dddddddd-0000-4000-8000-000000000004"
	p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(other, headA, 1), source(other, 10), &report.Report{Findings: []report.Finding{wide}}, headA, false)
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headB,
		Files: []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: patchOf("@@ -1,4 +1,8 @@", " a", "+b", "+c", " d", " e", " f", " g", " h")}}, Commentable: map[string][][2]int{"svc/a.go": {{1, 8}}}})
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runB, headB, 1), source(runB, 10), &report.Report{Findings: []report.Finding{wide}}, headB, false)
	if res.outcome.Already != 1 || res.outcome.Posted != 0 || len(fake.Reviews("acme/widget", 7)) != 2 {
		t.Fatalf("grown hunk %+v", res.outcome)
	}
}

// Another run still sending a finding: it is neither on the lines nor sent
// again by this run.
func TestLineCommentBeingSentElsewhere(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	m.now = time.Now
	f := finding(1, "high", "svc/a.go", 2, 2)
	if _, _, err := m.ClaimInlineComments(context.Background(), runB, headA, []postgres.InlineClaim{{Ordinal: 1, Fingerprint: f.Fingerprint, Path: "svc/a.go", LocationStart: 2, LocationEnd: 2, StartLine: 2, Line: 2}}); err != nil {
		t.Fatal(err)
	}
	p := inlinePoster(fake, m)
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: []report.Finding{f}}, headA, false)
	if res.onLines[f.ID] || res.outcome.Posted+res.outcome.Already != 0 || res.outcome.NotPosted != 1 || len(fake.Reviews("acme/widget", 7)) != 0 ||
		res.outcome.State != postgres.InlineOutcomeSkipped || res.outcome.Reason != InlineReasonSentElsewhere {
		t.Fatalf("%+v", res.outcome)
	}
}

// A refused review (403): nothing is recorded as posted, the reason comes
// from the permission check when it names one, and the rows are dropped.
func TestLineCommentsForbidden(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	fake.AddRepository("acme/widget", githubtest.Repository{})
	fake.FailPrefix, fake.FailMethod, fake.FailStatus, fake.FailBody = "/repos/acme/widget/pulls/7/reviews", http.MethodPost, 403, "Resource not accessible by personal access token"
	m := newMem()
	p := inlinePoster(fake, m)
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10),
		&report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "low", "svc/a.go", 3, 3)}}, headA, false)
	if res.retry || res.outcome.State != postgres.InlineOutcomeFailed || res.outcome.Reason != InlineReasonReviewForbidden || res.outcome.Posted != 0 || res.outcome.NotPosted != 2 {
		t.Fatalf("forbidden %+v", res.outcome)
	}
	if len(m.inline.rows) != 0 || len(res.onLines) != 0 || len(fake.Reviews("acme/widget", 7)) != 0 {
		t.Fatalf("rows %+v", m.inline.rows)
	}
}

// A 422 for one comment keeps the others: the review is split until the
// refused comment is alone; it is counted as not posted.
func TestLineCommentsRejectedLineKeepsTheOthers(t *testing.T) {
	// GitHub (the fake) does not accept line 5, which the patch shows.
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 4}, {22, 24}}})
	m := newMem()
	p := inlinePoster(fake, m)
	fs := []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "high", "svc/a.go", 5, 5), finding(3, "high", "svc/a.go", 3, 3), finding(4, "high", "svc/a.go", 23, 23)}
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: fs}, headA, false)
	if res.outcome.State != postgres.InlineOutcomePartial || res.outcome.Posted != 3 || res.outcome.NotPosted != 1 || res.outcome.Reason != InlineReasonReviewRejected {
		t.Fatalf("partial %+v", res.outcome)
	}
	var lines []int
	for _, rv := range fake.Reviews("acme/widget", 7) {
		for _, c := range rv.Comments {
			lines = append(lines, c.Line)
		}
	}
	if len(lines) != 3 || len(fake.Reviews("acme/widget", 7)) > maxReviewRequests || res.onLines[fs[1].ID] || len(m.postedRows()) != 3 || len(m.inline.rows) != 3 {
		t.Fatalf("posted lines %v rows %+v", lines, m.inline.rows)
	}
}

// A rate limit retries the attempt (nothing kept), and on the last attempt
// ends the line comments with the reason; the head having moved skips them
// without reading the files.
func TestLineCommentsRateLimitAndMovedHead(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	fake.FailPrefix, fake.FailMethod, fake.FailStatus = "/repos/acme/widget/pulls/7/reviews", http.MethodPost, 429
	m := newMem()
	p := inlinePoster(fake, m)
	r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2)}}
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
	if !res.retry || res.outcome.State != postgres.InlineOutcomePending || res.outcome.Reason != github.KindRateLimited || res.after <= 0 || len(m.inline.rows) != 0 {
		t.Fatalf("rate limited %+v", res)
	}
	res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, MaxAttempts), source(runA, 10), r, headA, true)
	if res.retry || res.outcome.State != postgres.InlineOutcomeFailed || res.outcome.NotPosted != 1 || res.outcome.Posted != 0 {
		t.Fatalf("last attempt %+v", res.outcome)
	}
	fake.FailPrefix = ""
	before := len(fake.Requests())
	res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headB, false)
	if res.outcome.State != postgres.InlineOutcomeSkipped || res.outcome.Reason != InlineReasonHeadMoved || len(fake.Requests()) != before {
		t.Fatalf("moved head %+v", res.outcome)
	}
}

// A review whose answer is lost (a timeout, a 502 after GitHub stored it)
// keeps its rows; the next attempt finds the review by its marker instead of
// sending it again.
func TestLineCommentsUnknownOutcomeIsAdopted(t *testing.T) {
	for _, mode := range []string{"timeout", "lost"} {
		t.Run(mode, func(t *testing.T) {
			fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
			c := github.New(fake.URL, token)
			if mode == "timeout" {
				fake.SetReviewFault(false, 2*time.Second)
				c.HTTP = &http.Client{Timeout: 300 * time.Millisecond}
			} else {
				fake.SetReviewFault(true, 0)
			}
			m := newMem()
			p := inlinePoster(fake, m)
			r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "low", "svc/a.go", 3, 3)}}
			res := p.inline(context.Background(), c, "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
			if !res.retry || res.outcome.Reason != InlineReasonOutcomeUnknown || res.outcome.Posted != 0 || len(m.inline.rows) != 2 || len(m.postedRows()) != 0 {
				t.Fatalf("unknown %+v rows %+v", res.outcome, m.inline.rows)
			}
			fake.SetReviewFault(false, 0)
			res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
			if res.retry || res.outcome.Posted != 2 || res.outcome.State != postgres.InlineOutcomePosted || len(fake.Reviews("acme/widget", 7)) != 1 || len(m.postedRows()) != 2 {
				t.Fatalf("adopted %+v reviews %d", res.outcome, len(fake.Reviews("acme/widget", 7)))
			}
			if m.postedRows()[0].CommentID == nil {
				t.Fatal("adopted row has no comment ID")
			}
		})
	}
}

// reviewRequests counts the review creations GitHub received.
func reviewRequests(fake *githubtest.Server) int {
	n := 0
	for _, rq := range fake.Requests() {
		if rq.Method == http.MethodPost && strings.HasSuffix(rq.Path, "/pulls/7/reviews") {
			n++
		}
	}
	return n
}

// Two posters on the same run while GitHub is still making the first one's
// review (the second took the comment after the first's lease ran out, or the
// first's client gave up): the second looks for the review by its marker
// before anything else, finds none yet, and neither drops the first's rows
// nor sends the findings again; it asks for a later attempt, which finds the
// review. Exactly one review is made.
func TestLineCommentsTwoPostersOneReview(t *testing.T) {
	for _, mode := range []string{"first still waiting", "first gave up"} {
		t.Run(mode, func(t *testing.T) {
			fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
			release := fake.HoldReviews()
			t.Cleanup(release)
			m := newMem()
			r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2), finding(2, "low", "svc/a.go", 3, 3)}}
			first, second := inlinePoster(fake, m), inlinePoster(fake, m)
			slow := github.New(fake.URL, token)
			if mode == "first gave up" {
				slow.HTTP = &http.Client{Timeout: 300 * time.Millisecond}
			}
			done := make(chan *inlineResult, 1)
			go func() {
				done <- first.inline(context.Background(), slow, "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false)
			}()
			if mode == "first gave up" {
				res := <-done
				if !res.retry || res.outcome.Reason != InlineReasonOutcomeUnknown || res.outcome.Posted != 0 {
					t.Fatalf("first %+v", res.outcome)
				}
			} else {
				for deadline := time.Now().Add(10 * time.Second); reviewRequests(fake) == 0; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("the first review never reached GitHub")
					}
				}
			}
			// GitHub is still making the first review.
			res := second.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
			if !res.retry || res.outcome.State != postgres.InlineOutcomePending || res.outcome.Reason != InlineReasonOutcomeUnknown || res.outcome.Posted != 0 || res.outcome.NotPosted != 2 {
				t.Fatalf("second %+v", res.outcome)
			}
			if rows := m.rowsNow(); len(rows) != 2 || reviewRequests(fake) != 1 {
				t.Fatalf("the second dropped or sent: rows %+v, %d review requests", rows, reviewRequests(fake))
			}
			release()
			if mode == "first still waiting" {
				if res := <-done; res.outcome.Posted != 2 || res.outcome.State != postgres.InlineOutcomePosted {
					t.Fatalf("first %+v", res.outcome)
				}
			} else {
				for deadline := time.Now().Add(10 * time.Second); len(fake.Reviews("acme/widget", 7)) == 0; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("GitHub never made the review")
					}
				}
			}
			res = second.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 3), source(runA, 10), r, headA, false)
			if res.retry || res.outcome.Posted != 2 || res.outcome.State != postgres.InlineOutcomePosted || len(m.postedRows()) != 2 {
				t.Fatalf("later attempt %+v", res.outcome)
			}
			if n := len(fake.Reviews("acme/widget", 7)); n != 1 || reviewRequests(fake) != 1 {
				t.Fatalf("%d reviews, %d review requests", n, reviewRequests(fake))
			}
		})
	}
}

// A row still being sent that no review holds: younger than settleSending it
// stays (the attempt waits, and on its last attempt reports the outcome as
// unknown without sending it); older, its attempt is over, so it is dropped
// and the finding sent.
func TestLineCommentsSettleBeforeSendingAgain(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	f := finding(1, "high", "svc/a.go", 2, 2)
	r := &report.Report{Findings: []report.Finding{f}}
	claim := func(at time.Time) {
		m.now = func() time.Time { return at }
		if _, _, err := m.ClaimInlineComments(context.Background(), runA, headA, []postgres.InlineClaim{{Ordinal: 1, Fingerprint: f.Fingerprint, Path: "svc/a.go", LocationStart: 2, LocationEnd: 2, StartLine: 2, Line: 2}}); err != nil {
			t.Fatal(err)
		}
		m.now = nil
	}
	p := inlinePoster(fake, m)
	claim(time.Now().Add(-settleSending + time.Minute))
	res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
	if !res.retry || res.outcome.Reason != InlineReasonOutcomeUnknown || len(m.rowsNow()) != 1 || reviewRequests(fake) != 0 {
		t.Fatalf("young %+v", res.outcome)
	}
	res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, MaxAttempts), source(runA, 10), r, headA, true)
	if res.retry || res.outcome.State != postgres.InlineOutcomeFailed || res.outcome.Reason != InlineReasonOutcomeUnknown || res.outcome.NotPosted != 1 || len(m.rowsNow()) != 1 || reviewRequests(fake) != 0 {
		t.Fatalf("young, last attempt %+v", res.outcome)
	}
	m.inline.rows = nil
	claim(time.Now().Add(-settleSending - time.Minute))
	res = p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 2), source(runA, 10), r, headA, false)
	if res.retry || res.outcome.Posted != 1 || len(m.postedRows()) != 1 || reviewRequests(fake) != 1 {
		t.Fatalf("stale %+v", res.outcome)
	}
}

// Line comments off (limit 0), no action item, and a store failure: nothing
// is sent.
func TestLineCommentsOffOrNothing(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "svc/a.go", Status: "modified", Patch: twoHunks}}, map[string][][2]int{"svc/a.go": {{1, 5}}})
	m := newMem()
	p := inlinePoster(fake, m)
	r := &report.Report{Findings: []report.Finding{finding(1, "high", "svc/a.go", 2, 2)}}
	if res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 0), r, headA, false); res.outcome.State != postgres.InlineOutcomeOff {
		t.Fatalf("off %+v", res.outcome)
	}
	unconfirmed := finding(2, "high", "svc/a.go", 2, 2)
	unconfirmed.Validation = report.ValidationUnreviewed
	dismissed := finding(3, "high", "svc/a.go", 2, 2)
	dismissed.Disposition = "false_positive"
	if res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), &report.Report{Findings: []report.Finding{unconfirmed, dismissed}}, headA, false); res.outcome.State != postgres.InlineOutcomeNothing {
		t.Fatalf("nothing %+v", res.outcome)
	}
	m.failInline = true
	if res := p.inline(context.Background(), github.New(fake.URL, token), "codeye-bot", job(runA, headA, 1), source(runA, 10), r, headA, false); !res.retry || res.outcome.Reason != ReasonStore {
		t.Fatalf("store %+v", res.outcome)
	}
	if fake.Writes() != 0 {
		t.Fatalf("%d writes", fake.Writes())
	}
}

// examplePullRequestReport is examples/report.json (one action item, a
// model finding at gateway.go:3-16) as a stored report.
func exampleReport(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report.json")
	if err != nil {
		t.Fatal(err)
	}
	// The stored example is marked demo; a published report is not.
	raw = bytes.Replace(raw, []byte(`"demo": true`), []byte(`"demo": false`), 1)
	r, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, err := report.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// The whole posting attempt: the line comment goes first, then the result
// comment says what it came to; a refused review leaves the result comment
// and the run alone; the outcome is stored with the comment row.
func TestPosterPostsLineCommentsThenResult(t *testing.T) {
	fake := inlineFake(t, headA, []githubtest.File{{Filename: "gateway.go", Status: "modified", Patch: patchOf("@@ -1,10 +1,20 @@", strings.Repeat(" l\n", 19)+" l")}},
		map[string][][2]int{"gateway.go": {{1, 20}}})
	m := newMem()
	var logs bytes.Buffer
	p := inlinePoster(fake, m)
	p.Log = slog.New(slog.NewTextHandler(&logs, nil))
	body := exampleReport(t)
	queue := func(run string, attempts int, limit int) {
		m.versions[run] = 100
		m.sources[run] = storedSource(postgres.CommentPreview{RunID: run, ProjectID: project, Pin: pin(headA, true), Version: 100, ReportRevision: 1, ReportBody: body, InlineLimit: limit})
		m.due = append(m.due, postgres.CommentJob{RunID: run, ProjectID: project, Pin: pin(headA, true), Version: 100, Attempts: attempts, ReportRevision: 1})
	}
	queue(runA, 1, 10)
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	o := m.outcomes[runA]
	if o.State != postgres.CommentPosted || o.Inline == nil || o.Inline.State != postgres.InlineOutcomePosted || o.Inline.Posted != 1 || !strings.HasPrefix(o.Inline.ReviewURL, "https://") {
		t.Fatalf("outcome %+v %+v", o, o.Inline)
	}
	rv := fake.Reviews("acme/widget", 7)
	if len(rv) != 1 || rv[0].Comments[0].StartLine != 3 || rv[0].Comments[0].Line != 16 || rv[0].Comments[0].Path != "gateway.go" {
		t.Fatalf("review %+v", rv)
	}
	cs := fake.Comments("acme/widget", 7)
	if len(cs) != 1 || !strings.Contains(cs[0].Body, fmt.Sprintf(msg("inline_posted"), 1, 1, 0)) {
		t.Fatalf("result comment:\n%s", cs[0].Body)
	}
	t.Logf("result comment:\n%s", cs[0].Body)

	// The result comment fails after the review was made: the next attempt
	// posts the result comment and no second review.
	fake4 := inlineFake(t, headA, []githubtest.File{{Filename: "gateway.go", Status: "modified", Patch: patchOf("@@ -1,10 +1,20 @@", strings.Repeat(" l\n", 19)+" l")}},
		map[string][][2]int{"gateway.go": {{1, 20}}})
	fake4.FailPrefix, fake4.FailMethod, fake4.FailStatus = "/repos/acme/widget/issues/7/comments", http.MethodPost, 429
	m4 := newMem()
	m, p = m4, inlinePoster(fake4, m4)
	queue(runA, 1, 10)
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o := m4.outcomes[runA]; o.State != postgres.CommentPending || o.Inline == nil || o.Inline.Posted != 1 || len(fake4.Reviews("acme/widget", 7)) != 1 {
		t.Fatalf("result comment refused %+v %+v", o, o.Inline)
	}
	fake4.FailPrefix = ""
	queue(runA, 2, 10)
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o := m4.outcomes[runA]; o.State != postgres.CommentPosted || o.Inline.Posted != 1 || len(fake4.Reviews("acme/widget", 7)) != 1 || len(fake4.Comments("acme/widget", 7)) != 1 {
		t.Fatalf("after the retry %+v %+v, %d reviews", o, o.Inline, len(fake4.Reviews("acme/widget", 7)))
	}

	// Turned off for the project: no review, the comment says nothing of it.
	fake2 := inlineFake(t, headA, nil, nil)
	m2 := newMem()
	p2 := inlinePoster(fake2, m2)
	m, p = m2, p2
	queue(runB, 1, 0)
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o := m.outcomes[runB]; o.State != postgres.CommentPosted || o.Inline.State != postgres.InlineOutcomeOff || len(fake2.Reviews("acme/widget", 7)) != 0 {
		t.Fatalf("off %+v", o)
	}
	if b := fake2.Comments("acme/widget", 7)[0].Body; strings.Contains(b, "변경 줄 댓글") {
		t.Fatalf("off comment mentions line comments:\n%s", b)
	}

	// A refused review: the result comment is still posted and says why.
	fake3 := inlineFake(t, headA, []githubtest.File{{Filename: "gateway.go", Status: "modified", Patch: patchOf("@@ -1,10 +1,20 @@", strings.Repeat(" l\n", 19)+" l")}},
		map[string][][2]int{"gateway.go": {{1, 20}}})
	fake3.AddRepository("acme/widget", githubtest.Repository{})
	fake3.FailPrefix, fake3.FailMethod, fake3.FailStatus = "/repos/acme/widget/pulls/7/reviews", http.MethodPost, 403
	m3 := newMem()
	m, p = m3, inlinePoster(fake3, m3)
	queue(runA, 1, 10)
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	o = m3.outcomes[runA]
	if o.State != postgres.CommentPosted || o.Inline.State != postgres.InlineOutcomeFailed || o.Inline.Posted != 0 || o.Inline.NotPosted != 1 {
		t.Fatalf("forbidden review %+v %+v", o, o.Inline)
	}
	if b := fake3.Comments("acme/widget", 7)[0].Body; !strings.Contains(b, inlineReasons[InlineReasonReviewForbidden]) || strings.Contains(b, msg("on_lines")) {
		t.Fatalf("result comment after a refused review:\n%s", b)
	}
	if strings.Contains(logs.String(), token) {
		t.Fatal("token in the log")
	}
	for _, s := range []*githubtest.Server{fake, fake2, fake3} {
		for _, rv := range s.Reviews("acme/widget", 7) {
			if strings.Contains(fmt.Sprintf("%+v", rv), token) {
				t.Fatal("token in a review")
			}
		}
		for _, c := range s.Comments("acme/widget", 7) {
			if strings.Contains(c.Body, token) {
				t.Fatal("token in a comment")
			}
		}
	}
}

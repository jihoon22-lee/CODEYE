package prcomment

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

const (
	token   = "tok-poster-123456"
	project = "11111111-2222-4333-8444-555555555555"
	runA    = "aaaaaaaa-0000-4000-8000-000000000001"
	runB    = "bbbbbbbb-0000-4000-8000-000000000002"
)

var (
	headA = strings.Repeat("a", 40)
	headB = strings.Repeat("b", 40)
	base  = strings.Repeat("1", 40)
)

// prReport is the example go vet report with a pull-request section whose
// changed line holds the finding and its diagnostic. The finding's text
// tries a mention, an issue reference, HTML, the marker and a code span.
func prReport(t *testing.T, head string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report-go-vet.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Findings[0]
	f.Title = "printf 형식 오류 @octocat #12 <b>x</b> `fmt.Printf(\"%d\", s)`"
	f.Impact = "출력이 깨진다. " + ProjectMarker(project) + "\n```go\nsecret := 1\n```"
	o := r.Observations[0]
	sent := 1
	r.PullRequest = &report.PullRequestSection{Number: 7, URL: "https://github.com/acme/widget/pull/7", Repository: "github.com/acme/widget", BaseRef: "main", HeadRef: "fix",
		BaseSHA: base, HeadSHA: head, HeadAnalyzed: true, ChangedFiles: 1, FilesListed: 1, LineBasis: report.LineBasisLines,
		Review:       report.PullRequestReview{Reviewable: 1, InSnapshot: 1, SentToModel: &sent, NotSent: []string{}},
		Findings:     report.PullRequestCounts{ChangedLines: 1},
		Observations: report.PullRequestCounts{ChangedLines: 1},
		Items: []report.PullRequestItem{{Kind: "finding", ID: f.ID, Scope: report.ScopeChangedLines, Path: "example.go", Line: 5},
			{Kind: "observation", ID: o.ID, Scope: report.ScopeChangedLines, Path: "example.go", Line: 5}}}
	body, err := report.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func pin(head string, comment bool) domain.PullRequest {
	return domain.PullRequest{Host: "github.com", Repository: "acme/widget", Number: 7, URL: "https://github.com/acme/widget/pull/7", State: "open", BaseRef: "main", BaseSHA: base,
		HeadRef: "fix", HeadSHA: head, ResolvedAt: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), Comment: comment}
}

// memStore is the poster's database in memory.
type memStore struct {
	due      []postgres.CommentJob
	sources  map[string]postgres.CommentPreview
	posted   map[string]bool
	versions map[string]int64
	outcomes map[string]postgres.CommentOutcome
	// The line comments (inline_test.go).
	inline     memInline
	failInline bool
	// failSide fails the reading of a published report to compare with.
	failSide error
	now      func() time.Time
	// claimHook runs inside ClaimInlineComments (under the lock) before
	// the claims are inserted, as another run claiming at the same time.
	claimHook func()
}

func (m *memStore) DuePullRequestComments(context.Context, int, time.Duration) ([]postgres.CommentJob, error) {
	d := m.due
	m.due = nil
	return d, nil
}

// storedSource is a comment source as the store reads it: the body with the
// digest stored beside it.
func storedSource(c postgres.CommentPreview) postgres.CommentPreview {
	c.ReportSHA256 = domain.Digest(c.ReportBody)
	return c
}

func (m *memStore) PullRequestCommentSource(_ context.Context, run string, _ int) (postgres.CommentPreview, error) {
	return m.sources[run], nil
}

func (m *memStore) PublishedSide(_ context.Context, run string, _ int) (postgres.ComparisonSide, error) {
	src, ok := m.sources[run]
	switch {
	case m.failSide != nil:
		return postgres.ComparisonSide{}, m.failSide
	case !ok || src.ReportBody == nil:
		return postgres.ComparisonSide{}, domain.ErrNotFound
	}
	return postgres.ComparisonSide{RunID: run, Revision: 1, RunCreatedAt: time.UnixMicro(src.Version), Body: src.ReportBody, BodySHA256: src.ReportSHA256,
		Profile: domain.ProfileStages, Scope: domain.Scope{Kind: "full"}, Source: json.RawMessage(`{}`)}, nil
}

func (m *memStore) NewerPullRequestCommentPosted(_ context.Context, run string) (bool, error) {
	for r, ok := range m.posted {
		if ok && r != run && m.versions[r] > m.versions[run] {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) FinishPullRequestComment(_ context.Context, run string, o postgres.CommentOutcome) error {
	m.outcomes[run] = o
	if o.State == postgres.CommentPosted {
		m.posted[run] = true
	}
	return nil
}

func (m *memStore) queue(t *testing.T, run, head string, version int64, attempts int) {
	m.versions[run] = version
	m.sources[run] = storedSource(postgres.CommentPreview{RunID: run, ProjectID: project, Pin: pin(head, true), Version: version, ReportRevision: 1, ReportBody: prReport(t, head)})
	m.due = append(m.due, postgres.CommentJob{RunID: run, ProjectID: project, Pin: pin(head, true), Version: version, Attempts: attempts, ReportRevision: 1})
}

// One comment per project and pull request: the first run creates it, the
// run after a push updates the same comment, an older run never overwrites
// a newer head's comment, a comment that only copies the marker is not
// taken over, the preview writes nothing, and the body has no code, no
// mention and no second marker.
func TestPosterKeepsOneCommentAndNeverGoesBack(t *testing.T) {
	fake := githubtest.New(token, "codeye-bot")
	defer fake.Close()
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headA})
	// Someone pasted the marker into their own comment.
	fake.AddComment("acme/widget", 7, "mallory", ProjectMarker(project)+"\nnot CODEYE")
	m := &memStore{sources: map[string]postgres.CommentPreview{}, posted: map[string]bool{}, versions: map[string]int64{}, outcomes: map[string]postgres.CommentOutcome{}}
	p := &Poster{PublicOrigin: "https://codeye.example", Store: m, GitHub: func(context.Context, string) (*github.Client, string) { return github.New(fake.URL, token), "" }}
	ctx := context.Background()

	// Preview first: nothing is written.
	body, current, err := Preview(ctx, github.New(fake.URL, token), m.preview(t, runA, headA, 100), p.PublicOrigin)
	if err != nil || current != headA || fake.Writes() != 0 {
		t.Fatalf("preview: %v %q writes %d", err, current, fake.Writes())
	}
	for _, bad := range []string{"@octocat", "#12", "<b>", "fmt.Printf", "secret := 1", "```"} {
		if strings.Contains(body, bad) {
			t.Fatalf("comment carries %q:\n%s", bad, body)
		}
	}
	t.Logf("preview:\n%s", body)
	if strings.Count(body, ProjectMarker(project)) != 1 || strings.Count(body, "`example.go:5`") != 1 || !strings.Contains(body, "`aaaaaaa`") {
		t.Fatalf("comment body:\n%s", body)
	}

	m.queue(t, runA, headA, 100, 1)
	if n, err := p.Run(ctx); err != nil || n != 1 || m.outcomes[runA].State != postgres.CommentPosted {
		t.Fatalf("first post: %d %v %+v", n, err, m.outcomes[runA])
	}
	cs := fake.Comments("acme/widget", 7)
	if len(cs) != 2 || cs[1].Author != "codeye-bot" || !strings.Contains(cs[1].Body, "version=100") || cs[0].Body != ProjectMarker(project)+"\nnot CODEYE" {
		t.Fatalf("comments after the first post %+v", cs)
	}

	// A push: the next run updates the same comment.
	fake.SetHead("acme/widget", 7, headB)
	m.queue(t, runB, headB, 200, 1)
	src := m.sources[runB]
	src.OmitCommentReportLink = true
	m.sources[runB] = src
	if _, err := p.Run(ctx); err != nil || m.outcomes[runB].State != postgres.CommentPosted || m.outcomes[runB].CommentID != cs[1].ID {
		t.Fatalf("update: %v %+v", err, m.outcomes[runB])
	}
	cs = fake.Comments("acme/widget", 7)
	if len(cs) != 2 || strings.Contains(cs[1].Body, p.PublicOrigin) || !strings.Contains(cs[1].Body, msg("report_sentence")) {
		t.Fatal("posted comment disclosed the disabled public origin")
	}
	if len(cs) != 2 || !strings.Contains(cs[1].Body, "version=200") || !strings.Contains(cs[1].Body, "`bbbbbbb`") {
		t.Fatalf("comments after the push %+v", cs)
	}

	// The older run's report again (a later revision): superseded, the
	// comment keeps the newer head. Once by the database, once by the
	// marker on GitHub when the database does not know.
	writes := fake.Writes()
	m.queue(t, runA, headA, 100, 1)
	if _, err := p.Run(ctx); err != nil || m.outcomes[runA].State != postgres.CommentSuperseded {
		t.Fatalf("older run: %v %+v", err, m.outcomes[runA])
	}
	delete(m.posted, runB)
	m.queue(t, runA, headA, 100, 1)
	if _, err := p.Run(ctx); err != nil || m.outcomes[runA].State != postgres.CommentSuperseded || fake.Writes() != writes {
		t.Fatalf("older run by marker: %v %+v writes %d→%d", err, m.outcomes[runA], writes, fake.Writes())
	}

	// The current head moved past the analyzed one: the comment says so.
	fake.SetHead("acme/widget", 7, strings.Repeat("c", 40))
	body, _, _ = Preview(ctx, github.New(fake.URL, token), m.preview(t, runB, headB, 200), p.PublicOrigin)
	if !strings.Contains(body, "`ccccccc`") {
		t.Fatalf("moved head not noted:\n%s", body)
	}
}

// A comment uses the platform credential of the pinned host.
func TestPosterPostsWithHostPlatformToken(t *testing.T) {
	fake := githubtest.New("", "")
	defer fake.Close()
	fake.Users = map[string]string{"tok-alice-123456": "alice", "tok-bob-1234567": "bob"}
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headA})
	tokens := map[string]string{"github.com": "tok-alice-123456", "ghe.example": "tok-bob-1234567"}
	var asked []string
	m := &memStore{sources: map[string]postgres.CommentPreview{}, posted: map[string]bool{}, versions: map[string]int64{}, outcomes: map[string]postgres.CommentOutcome{}}
	p := &Poster{Store: m, GitHub: func(_ context.Context, host string) (*github.Client, string) {
		asked = append(asked, host)
		return github.New(fake.URL, tokens[host]), ""
	}}
	m.queue(t, runA, headA, 100, 1)
	if n, err := p.Run(context.Background()); err != nil || n != 1 || m.outcomes[runA].State != postgres.CommentPosted {
		t.Fatalf("post: %d %v %+v", n, err, m.outcomes[runA])
	}
	cs := fake.Comments("acme/widget", 7)
	if len(asked) != 1 || asked[0] != "github.com" || len(cs) != 1 || cs[0].Author != "alice" {
		t.Fatalf("asked %v comments %+v", asked, cs)
	}
	for _, rq := range fake.Requests() {
		if rq.Login != "alice" {
			t.Fatalf("a call carried another token: %+v", rq)
		}
	}
}

func (m *memStore) preview(t *testing.T, run, head string, version int64) postgres.CommentPreview {
	return storedSource(postgres.CommentPreview{RunID: run, ProjectID: project, Pin: pin(head, true), Version: version, ReportRevision: 1, ReportBody: prReport(t, head)})
}

// A rate limit is retried later (and the analysis is untouched); a refused
// token or a missing permission ends the comment as failed; no token at
// all fails without calling GitHub.
func TestPosterFailuresAreRecorded(t *testing.T) {
	fake := githubtest.New(token, "codeye-bot")
	defer fake.Close()
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headA})
	m := &memStore{sources: map[string]postgres.CommentPreview{}, posted: map[string]bool{}, versions: map[string]int64{}, outcomes: map[string]postgres.CommentOutcome{}}
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	p := &Poster{PublicOrigin: "https://codeye.example", Store: m, GitHub: func(context.Context, string) (*github.Client, string) {
		return github.New(fake.URL, token), "codeye-bot"
	}, Now: func() time.Time { return now }}
	ctx := context.Background()

	fake.FailPrefix, fake.FailStatus = "/repos/acme/widget/issues", 429
	m.queue(t, runA, headA, 100, 2)
	if _, err := p.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if o := m.outcomes[runA]; o.State != postgres.CommentPending || o.Reason != github.KindRateLimited || !o.RetryAt.After(now) {
		t.Fatalf("rate limited: %+v", o)
	}
	m.queue(t, runA, headA, 100, MaxAttempts)
	if _, _ = p.Run(ctx); m.outcomes[runA].State != postgres.CommentFailed {
		t.Fatalf("after the last attempt: %+v", m.outcomes[runA])
	}

	fake.FailStatus, fake.FailBody = 403, `{"message":"Resource not accessible by integration"}`
	m.queue(t, runA, headA, 100, 1)
	if _, _ = p.Run(ctx); m.outcomes[runA].State != postgres.CommentFailed || m.outcomes[runA].Reason != github.KindForbidden {
		t.Fatalf("forbidden: %+v", m.outcomes[runA])
	}
	fake.FailPrefix = ""
	before := len(fake.Requests())
	p.GitHub = func(context.Context, string) (*github.Client, string) { return github.New(fake.URL, ""), "" }
	m.queue(t, runA, headA, 100, 1)
	if _, _ = p.Run(ctx); m.outcomes[runA].Reason != ReasonNoToken || len(fake.Requests()) != before {
		t.Fatalf("no token: %+v", m.outcomes[runA])
	}
	if fake.Writes() != 0 {
		t.Fatalf("%d writes", fake.Writes())
	}
}

// TC-612: a stored body that no longer matches the digest stored with it
// (still a valid report) is neither posted nor previewed: the comment fails
// as for a broken report, without a call to GitHub, and the preview answers
// an error.
func TestPosterRefusesABodyAlteredUnderneath(t *testing.T) {
	fake := githubtest.New(token, "codeye-bot")
	defer fake.Close()
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: base, HeadRef: "fix", HeadSHA: headA})
	m := &memStore{sources: map[string]postgres.CommentPreview{}, posted: map[string]bool{}, versions: map[string]int64{}, outcomes: map[string]postgres.CommentOutcome{}}
	p := &Poster{PublicOrigin: "https://codeye.example", Store: m, GitHub: func(context.Context, string) (*github.Client, string) {
		return github.New(fake.URL, token), "codeye-bot"
	}}
	ctx := context.Background()
	m.queue(t, runA, headA, 100, 1)
	src := m.sources[runA]
	src.ReportBody = append(slices.Clone(src.ReportBody), ' ')
	m.sources[runA] = src
	if _, err := p.Run(ctx); err != nil || m.outcomes[runA].State != postgres.CommentFailed || m.outcomes[runA].Reason != ReasonReportBroken {
		t.Fatalf("altered body: %v %+v", err, m.outcomes[runA])
	}
	if _, _, err := Preview(ctx, nil, src, p.PublicOrigin); !errors.Is(err, report.ErrDigestMismatch) {
		t.Fatalf("preview of an altered body: %v", err)
	}
	if fake.Writes() != 0 {
		t.Fatalf("%d writes", fake.Writes())
	}
}

func TestPublicationMarkerRoundTrip(t *testing.T) {
	body := Render(Input{ProjectID: project, RunID: runA, Version: 1763596800000000, Pin: pin(headA, true)})
	p, ok := ParsePublication(body)
	if !ok || p.RunID != runA || p.Version != 1763596800000000 || p.Head != headA {
		t.Fatalf("%+v %v\n%s", p, ok, body)
	}
}

func TestCommentProjectCanOmitPublicLink(t *testing.T) {
	m := &memStore{}
	src := m.preview(t, runA, headA, 100)
	src.OmitCommentReportLink = true
	body, _, err := Preview(context.Background(), nil, src, "https://codeye.example")
	if err != nil || strings.Contains(body, "codeye.example") || !strings.Contains(body, msg("report_sentence")) {
		t.Fatal("project link choice ignored", err)
	}
}

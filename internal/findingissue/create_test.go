package findingissue

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

// memStore keeps the claim rules of postgres.ClaimFindingIssue in memory:
// one row per fingerprint, a live claim makes others wait, a lapsed one is
// taken over (Resumed), a refusal removes the row.
type memStore struct {
	mu   sync.Mutex
	rows map[string]*memRow // fingerprint
}

type memRow struct {
	issue postgres.FindingIssue
	until time.Time
}

func newMemStore() *memStore { return &memStore{rows: map[string]*memRow{}} }

func (m *memStore) ClaimFindingIssue(_ context.Context, actor, project string, in postgres.IssueClaimRequest) (postgres.IssueClaim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row, ok := m.rows[in.Fingerprint]; ok {
		if row.issue.State == postgres.IssueCreated {
			return postgres.IssueClaim{Issue: row.issue, Done: true}, nil
		}
		if time.Now().Before(row.until) {
			return postgres.IssueClaim{}, postgres.ErrIssueInProgress
		}
		row.until = time.Now().Add(in.Lease)
		return postgres.IssueClaim{Issue: row.issue, Resumed: true}, nil
	}
	row := &memRow{issue: postgres.FindingIssue{ID: domain.NewID(), ProjectID: project, Fingerprint: in.Fingerprint, State: postgres.IssueCreating,
		Host: in.Host, Repository: in.Repository, ActorID: actor, RunID: in.RunID, Revision: in.Revision, FindingID: in.FindingID, IncludeCode: in.IncludeCode}, until: time.Now().Add(in.Lease)}
	m.rows[in.Fingerprint] = row
	return postgres.IssueClaim{Issue: row.issue}, nil
}

func (m *memStore) FinishFindingIssue(_ context.Context, _ string, id string, number int64, url string) (postgres.FindingIssue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.issue.ID == id && row.issue.State == postgres.IssueCreating {
			row.issue.State, row.issue.Number, row.issue.URL = postgres.IssueCreated, &number, &url
			return row.issue, nil
		}
	}
	return postgres.FindingIssue{}, domain.ErrConflict
}

func (m *memStore) ReleaseFindingIssue(_ context.Context, id string, refused bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for fp, row := range m.rows {
		if row.issue.ID == id && row.issue.State == postgres.IssueCreating {
			if refused {
				delete(m.rows, fp)
			} else {
				row.until = time.Now()
			}
		}
	}
	return nil
}

const repo = "octo/billing"

type world struct {
	fake   *githubtest.Server
	store  *memStore
	report report.Report
	req    Request
}

func newWorld(t *testing.T, r githubtest.Repository) *world {
	t.Helper()
	raw, err := os.ReadFile("../../examples/report.json")
	if err != nil {
		t.Fatal(err)
	}
	// The example is marked demo; a published report is not.
	raw = []byte(strings.Replace(string(raw), `"demo": true`, `"demo": false`, 1))
	stored, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	fake := githubtest.New("tok-issue-1234567", "codeye-bot")
	t.Cleanup(fake.Close)
	fake.AddRepository(repo, r)
	w := &world{fake: fake, store: newMemStore(), report: stored}
	f := stored.Findings[1]
	w.req = Request{Actor: domain.NewID(), Project: domain.NewID(), Report: stored, Link: "https://codeye.example/#/projects/p/runs/r/findings/" + f.ID,
		Client: github.New(fake.URL, fake.Token), Login: "codeye-bot",
		Claim: postgres.IssueClaimRequest{Fingerprint: f.Fingerprint, RunID: stored.RunID, Revision: stored.Revision, FindingID: f.ID, Host: "github.com", Repository: repo, IncludeCode: true, Key: "k1"}}
	return w
}

func (w *world) posts() int {
	n := 0
	for _, r := range w.fake.Requests() {
		if r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/issues") {
			n++
		}
	}
	return n
}

func TestCreateMakesOneIssueAndThenShowsIt(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	out, err := Create(context.Background(), w.store, w.req)
	if err != nil || !out.Created || out.Issue.Number == nil || *out.Issue.Number != 1 {
		t.Fatalf("create: %+v %v", out, err)
	}
	issues := w.fake.Issues(repo)
	if len(issues) != 1 || !strings.Contains(issues[0].Body, Marker(out.Issue.ID)) || !strings.HasPrefix(issues[0].Title, "[CODEYE] ") ||
		!strings.Contains(issues[0].Body, w.req.Link) || strings.Contains(issues[0].Body, w.req.Claim.Fingerprint) {
		t.Fatalf("issue %+v", issues)
	}
	// The same finding again (another click, a later run): no second issue.
	again, err := Create(context.Background(), w.store, w.req)
	if err != nil || !again.Existing || *again.Issue.Number != 1 || w.posts() != 1 {
		t.Fatalf("again: %+v %v (%d posts)", again, err, w.posts())
	}
}

func TestCreateOnADoubleClickPostsOnce(t *testing.T) {
	w := newWorld(t, githubtest.Repository{CreateDelay: 100 * time.Millisecond})
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, results[i] = Create(context.Background(), w.store, w.req)
		}()
	}
	wg.Wait()
	busy := 0
	for _, err := range results {
		if errors.Is(err, postgres.ErrIssueInProgress) {
			busy++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if w.posts() != 1 || len(w.fake.Issues(repo)) != 1 || busy > 1 {
		t.Fatalf("%d posts, %d issues, %d waited", w.posts(), len(w.fake.Issues(repo)), busy)
	}
}

// GitHub stored the issue but the answer did not arrive (timeout): the
// retry finds the issue by its marker and records it instead of posting
// again.
func TestCreateAfterATimeoutFindsTheIssue(t *testing.T) {
	w := newWorld(t, githubtest.Repository{CreateDelay: 400 * time.Millisecond})
	w.req.Client.HTTP = &http.Client{Timeout: 150 * time.Millisecond}
	_, err := Create(context.Background(), w.store, w.req)
	var r *Refusal
	if !errors.As(err, &r) || r.Reason != ReasonUnavailable || !r.Retryable {
		t.Fatalf("timeout: %v", err)
	}
	time.Sleep(300 * time.Millisecond) // the fake stores the issue before it answers
	// Another account's issue with the same marker is not taken.
	w.fake.AddIssue(repo, githubtest.Issue{Title: "copy", Body: w.fake.Issues(repo)[0].Body, Author: "mallory"})
	w.fake.AddIssue(repo, githubtest.Issue{Title: "pr", Body: w.fake.Issues(repo)[0].Body, Author: "codeye-bot", PullRequest: true})
	w.req.Client.HTTP = nil
	out, err := Create(context.Background(), w.store, w.req)
	if err != nil || !out.Adopted || *out.Issue.Number != 1 {
		t.Fatalf("retry: %+v %v", out, err)
	}
	if w.posts() != 1 {
		t.Fatalf("%d posts", w.posts())
	}
}

func TestCreateSaysWhyGitHubRefused(t *testing.T) {
	for name, c := range map[string]struct {
		repo   githubtest.Repository
		reason string
		posted bool
	}{
		"issues off":   {githubtest.Repository{IssuesOff: true}, ReasonIssuesDisabled, false},
		"no write":     {githubtest.Repository{ReadOnly: map[string]bool{"codeye-bot": true}}, ReasonForbidden, true},
		"unknown repo": {githubtest.Repository{}, ReasonNotFound, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, c.repo)
			if name == "unknown repo" {
				w.req.Claim.Repository = "octo/gone"
			}
			_, err := Create(context.Background(), w.store, w.req)
			var r *Refusal
			if !errors.As(err, &r) || r.Reason != c.reason || r.Retryable {
				t.Fatalf("%v", err)
			}
			if (w.posts() == 1) != c.posted || len(w.store.rows) != 0 {
				t.Fatalf("%d posts, %d rows", w.posts(), len(w.store.rows))
			}
		})
	}
	w := newWorld(t, githubtest.Repository{})
	w.req.Client = github.New(w.fake.URL, "")
	if _, err := Create(context.Background(), w.store, w.req); err == nil || err.Error() != ReasonNoToken {
		t.Fatalf("no token: %v", err)
	}
	// The rate limit is retryable and frees the finding.
	w = newWorld(t, githubtest.Repository{})
	w.fake.FailPrefix, w.fake.FailStatus = "/repos/"+repo+"/issues", http.StatusTooManyRequests
	var r *Refusal
	if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || r.Reason != ReasonRateLimited || !r.Retryable || len(w.store.rows) != 0 {
		t.Fatalf("rate limit: %v", err)
	}
}

// A GitHub Enterprise Server API (under /api/v3) takes the same calls.
func TestCreateOnAnEnterpriseServer(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	ghes := httptest.NewServer(http.StripPrefix("/api/v3", w.fake.Config.Handler))
	defer ghes.Close()
	w.req.Client = github.New(ghes.URL+"/api/v3", w.fake.Token)
	w.req.Claim.Host = "ghes.example.test"
	if out, err := Create(context.Background(), w.store, w.req); err != nil || !out.Created {
		t.Fatalf("%+v %v", out, err)
	}
}

// The code-free choice builds the body from the code-free projection.
func TestCreateWithoutCode(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	w.req.Claim.IncludeCode = false
	if _, err := Create(context.Background(), w.store, w.req); err != nil {
		t.Fatal(err)
	}
	body := w.fake.Issues(repo)[0].Body
	for _, e := range w.report.Findings[1].Evidence {
		if e.Excerpt != nil && strings.Contains(body, strings.TrimSpace(e.Excerpt.Text)) {
			t.Fatal("a code-free issue carries an excerpt")
		}
	}
	for _, c := range w.report.Findings[1].Claims {
		if strings.Contains(body, c.Assertion) {
			t.Fatal("a code-free issue carries model prose")
		}
	}
}

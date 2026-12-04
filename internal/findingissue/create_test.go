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

// memStore keeps the claim rules of the postgres store in memory, on a
// clock the test moves: one row per fingerprint, a live (or settling) claim
// makes others wait, a lapsed one is taken over (Resumed) with the fields of
// the attempt that held it, a rebind records the new request, and a release
// drops the row or lets it lapse after a settle time.
type memStore struct {
	mu    sync.Mutex
	rows  map[string]*memRow // fingerprint
	clock time.Time
}

type memRow struct {
	issue postgres.FindingIssue
	until time.Time
}

func newMemStore() *memStore {
	return &memStore{rows: map[string]*memRow{}, clock: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
}

func (m *memStore) advance(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clock = m.clock.Add(d)
}

func (m *memStore) ClaimFindingIssue(_ context.Context, actor, project string, in postgres.IssueClaimRequest) (postgres.IssueClaim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if row, ok := m.rows[in.Fingerprint]; ok {
		if row.issue.State == postgres.IssueCreated {
			return postgres.IssueClaim{Issue: row.issue, Done: true}, nil
		}
		if m.clock.Before(row.until) {
			return postgres.IssueClaim{}, postgres.ErrIssueInProgress
		}
		// Taken over as it is: the row keeps what the earlier attempt sent.
		row.until = m.clock.Add(in.Lease)
		return postgres.IssueClaim{Issue: row.issue, Resumed: true}, nil
	}
	row := &memRow{issue: postgres.FindingIssue{ID: domain.NewID(), ProjectID: project, Fingerprint: in.Fingerprint, State: postgres.IssueCreating,
		Host: in.Host, Repository: in.Repository, ActorID: actor, RunID: in.RunID, Revision: in.Revision, FindingID: in.FindingID, IncludeCode: in.IncludeCode}, until: m.clock.Add(in.Lease)}
	m.rows[in.Fingerprint] = row
	return postgres.IssueClaim{Issue: row.issue}, nil
}

func (m *memStore) RebindFindingIssue(_ context.Context, actor, project, id string, in postgres.IssueClaimRequest) (postgres.FindingIssue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[in.Fingerprint]
	if !ok || row.issue.ID != id || row.issue.ProjectID != project || row.issue.State != postgres.IssueCreating || !m.clock.Before(row.until) {
		return postgres.FindingIssue{}, domain.ErrConflict
	}
	i := &row.issue
	i.Host, i.Repository, i.ActorID, i.RunID, i.Revision, i.FindingID, i.IncludeCode = in.Host, in.Repository, actor, in.RunID, in.Revision, in.FindingID, in.IncludeCode
	return row.issue, nil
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

func (m *memStore) ReleaseFindingIssue(_ context.Context, id string, drop bool, settle time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for fp, row := range m.rows {
		if row.issue.ID == id && row.issue.State == postgres.IssueCreating {
			if drop {
				delete(m.rows, fp)
			} else {
				row.until = m.clock.Add(settle)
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
	// At once, the claim is still settling: in progress, nothing sent.
	w.req.Client.HTTP = nil
	if _, err := Create(context.Background(), w.store, w.req); !errors.Is(err, postgres.ErrIssueInProgress) || w.posts() != 1 {
		t.Fatalf("immediate retry: %v (%d posts)", err, w.posts())
	}
	w.store.advance(Settle)
	// Another account's issue with the same marker is not taken.
	w.fake.AddIssue(repo, githubtest.Issue{Title: "copy", Body: w.fake.Issues(repo)[0].Body, Author: "mallory"})
	w.fake.AddIssue(repo, githubtest.Issue{Title: "pr", Body: w.fake.Issues(repo)[0].Body, Author: "codeye-bot", PullRequest: true})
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
	// The rate limit is retryable; the next request goes on at once.
	w = newWorld(t, githubtest.Repository{})
	w.fake.FailPrefix, w.fake.FailStatus = "/repos/"+repo+"/issues", http.StatusTooManyRequests
	var r *Refusal
	if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || r.Reason != ReasonRateLimited || !r.Retryable {
		t.Fatalf("rate limit: %v", err)
	}
	w.fake.FailPrefix = ""
	if out, err := Create(context.Background(), w.store, w.req); err != nil || !out.Created || len(w.fake.Issues(repo)) != 1 {
		t.Fatalf("after the rate limit: %+v %v (%d issues)", out, err, len(w.fake.Issues(repo)))
	}
}

// A definite answer GitHub would give again is not called retryable: the
// issue itself refused (validation, size) and a renamed or moved repository
// (redirects are not followed). Nothing exists, so the finding is free.
func TestCreateNamesTerminalRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		prefix, method string
		status         int
		body           string
		reason         string
		posted         bool
	}{
		"validation":      {"/repos/" + repo + "/issues", http.MethodPost, http.StatusUnprocessableEntity, "Validation Failed", ReasonRejected, true},
		"body too long":   {"/repos/" + repo + "/issues", http.MethodPost, http.StatusUnprocessableEntity, "body is too long", ReasonRejected, true},
		"too large":       {"/repos/" + repo + "/issues", http.MethodPost, http.StatusRequestEntityTooLarge, "", ReasonRejected, true},
		"renamed":         {"/repos/" + repo, http.MethodGet, http.StatusMovedPermanently, "Moved Permanently", ReasonMoved, false},
		"moved temporary": {"/repos/" + repo + "/issues", http.MethodPost, http.StatusTemporaryRedirect, "", ReasonMoved, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, githubtest.Repository{})
			w.fake.FailPrefix, w.fake.FailMethod, w.fake.FailStatus, w.fake.FailBody = c.prefix, c.method, c.status, c.body
			_, err := Create(context.Background(), w.store, w.req)
			var r *Refusal
			if !errors.As(err, &r) || r.Reason != c.reason || r.Retryable {
				t.Fatalf("%v", err)
			}
			if (w.posts() == 1) != c.posted || len(w.store.rows) != 0 || len(w.fake.Issues(repo)) != 0 {
				t.Fatalf("%d posts, %d rows, %d issues", w.posts(), len(w.store.rows), len(w.fake.Issues(repo)))
			}
		})
	}
}

// timeOut makes the world's next creation time out after GitHub stored the
// issue (the outcome is unknown to the service).
func (w *world) timeOut(t *testing.T) {
	t.Helper()
	w.fake.AddRepository(repo, githubtest.Repository{CreateDelay: 400 * time.Millisecond})
	w.req.Client.HTTP = &http.Client{Timeout: 150 * time.Millisecond}
	var r *Refusal
	if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || r.Reason != ReasonUnavailable {
		t.Fatalf("timeout: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	w.req.Client.HTTP = nil
	w.fake.AddRepository(repo, githubtest.Repository{})
}

// The first attempt sent the issue with code and timed out; the user then
// unticks the code choice and retries. The retry adopts the issue GitHub
// has, and the record says what that issue holds (with code), not the
// retry's choice.
func TestCreateRetryRecordsWhatWasSent(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	w.timeOut(t)
	w.store.advance(Settle)
	first := w.req.Claim
	w.req.Claim.IncludeCode, w.req.Claim.Key = false, "k2"
	out, err := Create(context.Background(), w.store, w.req)
	if err != nil || !out.Adopted || !out.Issue.IncludeCode || out.Issue.RunID != first.RunID || out.Issue.FindingID != first.FindingID || w.posts() != 1 {
		t.Fatalf("retry: %+v %v (%d posts)", out, err, w.posts())
	}
}

// When the earlier attempt made nothing (GitHub failed before storing), the
// retry finds no marker, records its own choice and sends that.
func TestCreateRetryAfterNothingWasMadeSendsItsOwnChoice(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	w.fake.FailPrefix, w.fake.FailMethod, w.fake.FailStatus = "/repos/"+repo+"/issues", http.MethodPost, http.StatusBadGateway
	var r *Refusal
	if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || r.Reason != ReasonUnavailable || !r.Retryable {
		t.Fatalf("first: %v", err)
	}
	w.fake.FailPrefix = ""
	w.store.advance(Settle)
	w.req.Claim.IncludeCode = false
	out, err := Create(context.Background(), w.store, w.req)
	if err != nil || !out.Created || out.Issue.IncludeCode {
		t.Fatalf("retry: %+v %v", out, err)
	}
	body := w.fake.Issues(repo)[0].Body
	for _, e := range w.report.Findings[1].Evidence {
		if e.Excerpt != nil && strings.Contains(body, strings.TrimSpace(e.Excerpt.Text)) {
			t.Fatal("the code-free retry sent an excerpt")
		}
	}
}

// The platform login is not recorded, and asking GitHub for it fails on the
// resumed claim: the row (and its marker) stays, so the third attempt finds
// the first attempt's issue instead of creating a second.
func TestCreateKeepsTheMarkerWhenTheLoginCannotBeRead(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	w.req.Login = ""
	w.timeOut(t)
	w.store.advance(Settle)
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		w.fake.FailPrefix, w.fake.FailMethod, w.fake.FailStatus = "/user", "", status
		var r *Refusal
		if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || !r.Retryable || len(w.store.rows) != 1 {
			t.Fatalf("login %d: %v, %d rows", status, err, len(w.store.rows))
		}
	}
	w.fake.FailPrefix = ""
	out, err := Create(context.Background(), w.store, w.req)
	if err != nil || !out.Adopted || w.posts() != 1 || len(w.fake.Issues(repo)) != 1 {
		t.Fatalf("third: %+v %v (%d posts)", out, err, w.posts())
	}
}

// A definite refusal on a resumed claim keeps the row: an earlier attempt
// may have made the issue.
func TestCreateNeverDropsAResumedClaim(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	w.timeOut(t)
	w.store.advance(Settle)
	w.fake.AddRepository(repo, githubtest.Repository{ReadOnly: map[string]bool{"codeye-bot": true}})
	w.fake.FailPrefix, w.fake.FailMethod, w.fake.FailStatus = "/repos/"+repo+"/issues", http.MethodGet, http.StatusForbidden
	var r *Refusal
	if _, err := Create(context.Background(), w.store, w.req); !errors.As(err, &r) || r.Reason != ReasonForbidden || len(w.store.rows) != 1 {
		t.Fatalf("resumed refusal: %v, %d rows", err, len(w.store.rows))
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
// Bidirectional controls and zero-width characters in stored text never
// reach the issue GitHub receives; the mention stays broken by CODEYE's own
// joiner, the only invisible character left.
func TestCreateDropsInvisibleControls(t *testing.T) {
	w := newWorld(t, githubtest.Repository{})
	f := &w.req.Report.Findings[1]
	f.Title = "제목 a\u202Eb\u2067c\u200Bd\uFEFFe @alice"
	f.Impact = "영향 x\u202Dy\u200Cz"
	if _, err := Create(context.Background(), w.store, w.req); err != nil {
		t.Fatal(err)
	}
	is := w.fake.Issues(repo)[0]
	for _, text := range []string{is.Title, is.Body} {
		for _, c := range text {
			if c == '\u202E' || c == '\u202D' || c == '\u2067' || c == '\u200B' || c == '\u200C' || c == '\uFEFF' {
				t.Fatalf("U+%04X reached GitHub:\n%q", c, text)
			}
		}
		if !strings.Contains(text, "abcde") || !strings.Contains(text, "@\u2060alice") {
			t.Fatalf("visible text or breaker lost:\n%q", text)
		}
	}
	if !strings.Contains(is.Body, "xyz") {
		t.Fatalf("impact lost:\n%q", is.Body)
	}
}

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

// TC-612: the claim's check reads the stored revision only when it matches
// the digest stored with it: the same bytes with one more space (still a
// valid report) are refused as digest_mismatch.
func TestVerifyRefusesABodyAlteredUnderneath(t *testing.T) {
	raw, err := os.ReadFile("../../examples/report.json")
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), `"demo": true`, `"demo": false`, 1))
	stored, err := report.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	f := stored.Findings[1]
	check := Verify(f.ID, f.Fingerprint)
	if err := check(raw, domain.Digest(raw)); err != nil {
		t.Fatalf("the stored revision: %v", err)
	}
	if err := check(append(raw, ' '), domain.Digest(raw)); !errors.Is(err, report.ErrDigestMismatch) {
		t.Fatalf("an altered body: %v", err)
	}
}

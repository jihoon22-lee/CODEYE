// Package findingissue creates the GitHub issue of one report finding
// (docs/GITHUB.md#발견에서-이슈-만들기) with the platform GitHub account, at
// most once per project and finding identity: the database row of the
// finding's identity is claimed first, the issue body carries only that
// row's random ID as a hidden marker, and a retry after an outcome the
// service could not see looks for the marker in the issues the platform
// account opened before it creates another.
package findingissue

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Lease is how long a claim keeps other requests for the same finding
// waiting: longer than the GitHub calls of one creation (30 seconds each).
const Lease = 3 * time.Minute

// Settle is how long the claim stays held after a creation whose outcome is
// unknown (a timeout or a lost answer): GitHub may still be storing the
// issue, and a marker lookup made sooner could miss it and create a second
// one. Requests in that time are told the creation is in progress.
const Settle = 45 * time.Second

// lookupPages bounds the search for an earlier attempt's issue: the newest
// 300 issues the platform account opened in the repository.
const lookupPages = 3

// Reasons a creation is refused or not finished. They are reason-code
// shaped; the web shows each in words.
const (
	ReasonNotGitHub      = "issue_not_github_repository" // a local or NFS folder, or a host without a GitHub API
	ReasonNoFingerprint  = "issue_no_fingerprint"        // the finding has no fp2 identity to keep the issue on
	ReasonFixed          = "issue_finding_fixed"         // the recheck saw that the problem is no longer there
	ReasonNoToken        = "github_token_missing"        // no platform credential for the host
	ReasonUnauthorized   = "github_unauthorized"         // GitHub refused the platform credential
	ReasonForbidden      = "issue_write_forbidden"       // the platform account may not open issues there
	ReasonIssuesDisabled = "issues_disabled"             // the repository has issues turned off
	ReasonArchived       = "repository_archived"         // the repository is archived (read-only)
	ReasonNotFound       = "repository_not_found"        // the repository is gone or not visible to the account
	ReasonMoved          = "repository_moved"            // GitHub answers with a redirect: the repository was renamed or moved
	ReasonRejected       = "issue_rejected"              // GitHub refused the issue itself (validation, size); a retry fails the same way
	ReasonRateLimited    = "github_rate_limited"
	// ReasonRole: viewers read the issue of a finding but do not make one.
	ReasonRole = "issue_role_required"
	// ReasonUnavailable: GitHub could not be reached or answered
	// unexpectedly. After the creation was sent the outcome is unknown; a
	// retry looks for the issue first and never makes a second one.
	ReasonUnavailable = "github_unavailable"
)

// Refusal is a creation that did not happen (or whose outcome is unknown,
// ReasonUnavailable).
type Refusal struct {
	Reason     string
	Retryable  bool
	RetryAfter time.Duration
}

func (r *Refusal) Error() string { return r.Reason }

// Store is the database side of a creation.
type Store interface {
	ClaimFindingIssue(ctx context.Context, actor, project string, in postgres.IssueClaimRequest) (postgres.IssueClaim, error)
	FinishFindingIssue(ctx context.Context, actor, id string, number int64, url string) (postgres.FindingIssue, error)
	RebindFindingIssue(ctx context.Context, actor, project, id string, in postgres.IssueClaimRequest) (postgres.FindingIssue, error)
	ReleaseFindingIssue(ctx context.Context, id string, drop bool, settle time.Duration) error
}

// Request is one creation.
type Request struct {
	Actor, Project string
	// Claim names the finding, its revision and the repository; Lease and
	// Verify are filled in here.
	Claim postgres.IssueClaimRequest
	// Report is the stored report of the revision (with code); the body is
	// built from its projection (Claim.IncludeCode).
	Report report.Report
	// Link is the finding's address in CODEYE, "" to leave it out.
	Link string
	// Client is the platform client of the host and Login its account (""
	// when not recorded: it is asked from GitHub).
	Client *github.Client
	Login  string
}

// Outcome is the finding's issue and how it came to be: created now,
// found from an earlier attempt (Adopted), or already recorded (Existing).
type Outcome struct {
	Issue    postgres.FindingIssue
	Created  bool
	Adopted  bool
	Existing bool
}

// Marker is the hidden line of an issue body that names the claim row. It
// holds the row's random ID only: the finding identity is an unkeyed digest
// and stays out of a possibly public issue tracker.
func Marker(id string) string { return "<!-- codeye:finding-issue id=" + id + " -->" }

// Body is the issue the finding would get now: the fix request built for a
// GitHub issue from the projection (with or without code).
func Body(r report.Report, findingID, link string, includeCode bool, marker string) (report.FixRequest, error) {
	return report.BuildFixRequest(report.FixRequestInput{Report: report.Project(r, includeCode), FindingID: findingID, Link: link,
		Target: report.FixRequestGitHubIssue, Marker: marker}, report.Korean)
}

// Verify is the claim's check that the stored revision, which must match the
// digest stored with it, has the finding with the fingerprint.
func Verify(findingID, fingerprint string) func([]byte, string) error {
	return func(stored []byte, digest string) error {
		r, err := report.OpenStored(stored, digest)
		if err != nil {
			return err
		}
		for _, f := range r.Findings {
			if f.ID == findingID && f.Fingerprint == fingerprint && f.FingerprintBasis != nil {
				return nil
			}
		}
		return errors.New("finding not in revision")
	}
}

// Create makes (or finds) the finding's issue. Store errors are returned as
// they are; GitHub's answers become a *Refusal.
func Create(ctx context.Context, store Store, req Request) (Outcome, error) {
	if req.Client == nil || req.Client.Token == "" {
		return Outcome{}, &Refusal{Reason: ReasonNoToken}
	}
	req.Claim.Lease = Lease
	req.Claim.Verify = Verify(req.Claim.FindingID, req.Claim.Fingerprint)
	claim, err := store.ClaimFindingIssue(ctx, req.Actor, req.Project, req.Claim)
	if err != nil {
		return Outcome{}, err
	}
	if claim.Done {
		return Outcome{Issue: claim.Issue, Existing: true}, nil
	}
	held := claim.Issue
	marker := Marker(held.ID)
	// release ends the claim when no issue is recorded. drop removes the row,
	// which also forgets its marker: only for a claim no attempt of which can
	// have created an issue (never a resumed one). Otherwise the claim lapses
	// after settle and the next request looks for the marker first.
	release := func(drop bool, settle time.Duration) {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = store.ReleaseFindingIssue(rctx, held.ID, drop && !claim.Resumed, settle)
	}
	// stop answers a GitHub error met before this attempt sent the creation:
	// a definite refusal frees the finding, a passing one (unavailable, rate
	// limit) keeps the row for the next try.
	stop := func(r *Refusal) (Outcome, error) {
		release(!r.Retryable, 0)
		return Outcome{}, r
	}
	login := req.Login
	if login == "" {
		u, err := req.Client.User(ctx)
		if err != nil {
			return stop(refusal(err, false))
		}
		login = u.Login
	}
	repo := held.Repository
	if claim.Resumed {
		// The row still says what the earlier attempt sent: look for its
		// issue in the repository it went to.
		issues, err := req.Client.IssuesBy(ctx, repo, login, lookupPages)
		if err != nil {
			return stop(refusal(err, false))
		}
		for _, i := range issues {
			if i.User != nil && strings.EqualFold(i.User.Login, login) && strings.Contains(i.Body, marker) && i.Number > 0 {
				return finish(ctx, store, req.Actor, held.ID, i, release, true)
			}
		}
		// None: this request's creation replaces the earlier attempt, and the
		// row says so before anything is sent.
		if held, err = store.RebindFindingIssue(ctx, req.Actor, req.Project, held.ID, req.Claim); err != nil {
			release(false, 0)
			return Outcome{}, err
		}
		repo = held.Repository
	}
	info, err := req.Client.Repository(ctx, repo)
	if err != nil {
		return stop(refusal(err, false))
	}
	switch {
	case !info.HasIssues:
		return stop(&Refusal{Reason: ReasonIssuesDisabled})
	case info.Archived:
		return stop(&Refusal{Reason: ReasonArchived})
	}
	content, err := Body(req.Report, held.FindingID, req.Link, held.IncludeCode, marker)
	if err != nil {
		release(true, 0)
		return Outcome{}, err
	}
	created, err := req.Client.CreateIssue(ctx, repo, content.Title, content.Body)
	if err != nil {
		r := refusal(err, true)
		if r.Reason == ReasonUnavailable {
			// The issue may exist or be on its way: hold the finding while
			// GitHub settles, then look for the marker.
			release(false, Settle)
			return Outcome{}, r
		}
		// GitHub answered and made nothing.
		return stop(r)
	}
	return finish(ctx, store, req.Actor, held.ID, created, release, false)
}

func finish(ctx context.Context, store Store, actor, id string, i github.Issue, release func(bool, time.Duration), adopted bool) (Outcome, error) {
	if i.Number < 1 || !strings.HasPrefix(i.HTMLURL, "https://") {
		// Something was answered for a creation that may have happened.
		release(false, Settle)
		return Outcome{}, &Refusal{Reason: ReasonUnavailable, Retryable: true}
	}
	// The issue exists now: record it even if the caller went away.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	rec, err := store.FinishFindingIssue(fctx, actor, id, i.Number, i.HTMLURL)
	if err != nil {
		// The issue exists: the next request finds it by its marker.
		release(false, 0)
		return Outcome{}, err
	}
	return Outcome{Issue: rec, Created: !adopted, Adopted: adopted}, nil
}

// refusal maps a GitHub error. sent says whether the failed call was the
// creation itself (a 410 there means issues are off). Only a failure whose
// cause can pass (no answer, a server error, an answer that cannot be read,
// the rate limit) is retryable; every other answer GitHub gives is a
// definite refusal that a retry would meet again.
func refusal(err error, sent bool) *Refusal {
	var e *github.Error
	errors.As(err, &e)
	status := 0
	if e != nil {
		status = e.Status
	}
	switch github.KindOf(err) {
	case github.KindUnauthorized:
		return &Refusal{Reason: ReasonUnauthorized}
	case github.KindForbidden:
		return &Refusal{Reason: ReasonForbidden}
	case github.KindNotFound:
		if status == 410 && sent {
			return &Refusal{Reason: ReasonIssuesDisabled}
		}
		return &Refusal{Reason: ReasonNotFound}
	case github.KindRateLimited:
		r := &Refusal{Reason: ReasonRateLimited, Retryable: true}
		if e != nil {
			r.RetryAfter = e.RetryAfter
		}
		return r
	case github.KindTooLarge:
		return &Refusal{Reason: ReasonRejected}
	}
	switch {
	case status >= 300 && status <= 399:
		// Redirects are not followed (a renamed repository answers 301).
		return &Refusal{Reason: ReasonMoved}
	case status >= 400 && status <= 499:
		return &Refusal{Reason: ReasonRejected}
	}
	return &Refusal{Reason: ReasonUnavailable, Retryable: true}
}

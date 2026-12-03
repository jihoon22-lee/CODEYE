package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The line-comment rows of a pull request: a claim is skipped for an
// occurrence (fingerprint and ordinal) that already has a row on the pull
// request (any run, any state, any place), another ordinal is its own row, a
// pending row keeps its posted result comment, finishing records the review and comment, dropping
// removes only rows still being sent and, for another attempt, only those
// older than the bound by the database clock, the
// outcome is stored on the comment row and read back by the run view, the
// project's limit reaches the poster, and no token text is ever stored.
func TestPullRequestInlineComments(t *testing.T) {
	s := testStore(t)
	ctx, user, _, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("3", 40)
	runA, err := s.EnqueuePullRequest(ctx, user, p.ID, "i1", json.RawMessage(prBody), testPullRequestPin(head, true))
	if err != nil {
		t.Fatal(err)
	}
	runB, err := s.EnqueuePullRequest(ctx, user, p.ID, "i2", json.RawMessage(prBody), testPullRequestPin(head, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{runA.ID, runB.ID} {
		if _, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) { return true, queuePullRequestComment(ctx, tx, r, 1) }); err != nil {
			t.Fatal(err)
		}
	}
	fp := func(n int) string { return fmt.Sprintf("fp2:%064x", n) }
	claims := []InlineClaim{{Ordinal: 1, Fingerprint: fp(1), Path: "a.go", LocationStart: 1, LocationEnd: 9, StartLine: 2, Line: 3}, {Ordinal: 1, Fingerprint: fp(2), Path: "a.go", LocationStart: 5, LocationEnd: 5, StartLine: 5, Line: 5}}
	batch, rows, err := s.ClaimInlineComments(ctx, runA.ID, head, claims)
	if err != nil || len(rows) != 2 || rows[0].State != InlineSending || rows[0].BatchID != batch || rows[0].RunID != runA.ID {
		t.Fatalf("claim %+v %v", rows, err)
	}
	// Another run (or a retry) gets nothing for the same findings, whether
	// the commented lines differ (a wider hunk) or the finding moved to other
	// lines or another file; only a new finding is claimed.
	wider := claims[0]
	wider.StartLine, wider.Line = 1, 9
	_, again, err := s.ClaimInlineComments(ctx, runB.ID, head, append(claims, wider, InlineClaim{Ordinal: 1, Fingerprint: fp(1), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7},
		InlineClaim{Ordinal: 1, Fingerprint: fp(2), Path: "b.go", LocationStart: 5, LocationEnd: 5, StartLine: 5, Line: 5}, InlineClaim{Ordinal: 1, Fingerprint: fp(3), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7}))
	if err != nil || len(again) != 1 || again[0].Fingerprint != fp(3) || again[0].LocationStart != 7 || again[0].RunID != runB.ID {
		t.Fatalf("second claim %+v %v", again, err)
	}
	// Another attempt may drop a sending row only once it is older than the
	// bound: a fresh one stays (its review may still be on its way).
	if n, err := s.DropStaleInlineComments(ctx, []string{again[0].ID, rows[0].ID}, 5*time.Minute); err != nil || n != 0 {
		t.Fatalf("fresh row dropped: %d %v", n, err)
	}
	if _, err := s.DropStaleInlineComments(ctx, []string{again[0].ID}, 0); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("no bound: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE pull_request_inline_comments SET updated_at=clock_timestamp()-interval '6 minutes' WHERE id=$1`, again[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DropStaleInlineComments(ctx, []string{again[0].ID}, 5*time.Minute); err != nil || n != 1 {
		t.Fatalf("stale row kept: %d %v", n, err)
	}
	_, again, err = s.ClaimInlineComments(ctx, runB.ID, head, []InlineClaim{{Ordinal: 1, Fingerprint: fp(3), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7}})
	if err != nil || len(again) != 1 {
		t.Fatalf("claim after the stale row went %+v %v", again, err)
	}
	// A second occurrence of a fingerprint (a group key) is its own row.
	if _, second, err := s.ClaimInlineComments(ctx, runB.ID, head, []InlineClaim{{Ordinal: 2, Fingerprint: fp(1), Path: "a.go", LocationStart: 30, LocationEnd: 30, StartLine: 30, Line: 30}}); err != nil || len(second) != 1 || second[0].Ordinal != 2 {
		t.Fatalf("second occurrence %+v %v", second, err)
	} else if err := s.DropInlineComments(ctx, []string{second[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishInlineComments(ctx, 501, map[string]InlinePostedComment{rows[0].ID: {CommentID: 9001, CommentURL: "https://github.com/acme/widget/pull/7#discussion_r9001"}, rows[1].ID: {}}); err != nil {
		t.Fatal(err)
	}
	// Dropping touches only rows still being sent, of any age for the
	// attempt that sent them; a posted row is never dropped.
	if err := s.DropInlineComments(ctx, []string{rows[0].ID, again[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE pull_request_inline_comments SET updated_at=clock_timestamp()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DropStaleInlineComments(ctx, []string{rows[0].ID, rows[1].ID}, 5*time.Minute); err != nil || n != 0 {
		t.Fatalf("posted rows dropped: %d %v", n, err)
	}
	all, err := s.PullRequestInlineComments(ctx, runB.ID)
	if err != nil || len(all) != 2 {
		t.Fatalf("rows %+v %v", all, err)
	}
	for _, r := range all {
		if r.State != InlinePosted || *r.ReviewID != 501 {
			t.Fatalf("row %+v", r)
		}
		if r.ID == rows[0].ID && (r.CommentID == nil || *r.CommentID != 9001) || r.ID == rows[1].ID && r.CommentID != nil {
			t.Fatalf("comment of %+v", r)
		}
	}
	for _, bad := range []InlineClaim{{Ordinal: 1, Fingerprint: "nope", Path: "a.go", LocationStart: 1, LocationEnd: 1, StartLine: 1, Line: 1},
		{Ordinal: 1, Fingerprint: fp(3), Path: "a.go", LocationStart: 4, LocationEnd: 5, StartLine: 3, Line: 5},
		{Ordinal: 0, Fingerprint: fp(3), Path: "a.go", LocationStart: 5, LocationEnd: 5, StartLine: 5, Line: 5}} {
		if _, _, err := s.ClaimInlineComments(ctx, runA.ID, head, []InlineClaim{bad}); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("bad claim %+v: %v", bad, err)
		}
	}

	// The outcome rides on the comment row and is shown by the run view.
	o := &InlineOutcome{State: InlineOutcomePartial, Limit: 10, Posted: 2, Already: 1, Outside: 3, OverLimit: 0, NotPosted: 1, Reason: "review_rejected", ReviewURL: "https://github.com/acme/widget/pull/7#pullrequestreview-501"}
	if err := s.FinishPullRequestComment(ctx, runA.ID, CommentOutcome{State: CommentPosted, CommentID: 77, Inline: o}); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetRunView(ctx, user, runA.ID)
	if err != nil || v.PullRequest.Comment == nil || v.PullRequest.Comment.Inline == nil || *v.PullRequest.Comment.Inline != *o {
		t.Fatalf("view %+v %v", v.PullRequest.Comment, err)
	}
	if v, _ := s.GetRunView(ctx, user, runB.ID); v.PullRequest.Comment.Inline != nil {
		t.Fatal("an untouched row has an outcome")
	}
	// The result comment is up while the line comments wait: the pending row
	// keeps the comment's ID and address.
	waiting := &InlineOutcome{State: InlineOutcomePending, Limit: 10, NotPosted: 2, Reason: "github_rate_limited"}
	if err := s.FinishPullRequestComment(ctx, runB.ID, CommentOutcome{State: CommentPending, RetryAt: time.Now().Add(time.Minute), CommentID: 88, CommentURL: "https://github.com/acme/widget/pull/7#issuecomment-88", Inline: waiting}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetRunView(ctx, user, runB.ID); err != nil || v.PullRequest.Comment.State != CommentPending || v.PullRequest.Comment.CommentURL == nil ||
		*v.PullRequest.Comment.CommentID != 88 || *v.PullRequest.Comment.Inline != *waiting {
		t.Fatalf("waiting view %+v %v", v.PullRequest.Comment, err)
	}
	if err := s.FinishPullRequestComment(ctx, runB.ID, CommentOutcome{State: CommentPending, RetryAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetRunView(ctx, user, runB.ID); v.PullRequest.Comment.CommentID == nil || *v.PullRequest.Comment.CommentID != 88 {
		t.Fatal("a later pending attempt forgot the comment")
	}
	if err := s.FinishPullRequestComment(ctx, runB.ID, CommentOutcome{State: CommentPending, RetryAt: time.Now().Add(time.Minute), Inline: &InlineOutcome{State: "bogus"}}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("bad outcome: %v", err)
	}

	// The project's limit reaches the poster: default, then off.
	src, err := s.PullRequestCommentSource(ctx, runA.ID, 0)
	if err != nil || src.InlineLimit != domain.DefaultInlineCommentLimit {
		t.Fatalf("limit %d %v", src.InlineLimit, err)
	}
	off := 0
	if _, err := s.SetProjectAnalysis(ctx, user, p.ID, domain.AnalysisChoices{SendSourceToModel: true, CommentOnPullRequest: true, InlineCommentLimit: &off}); err != nil {
		t.Fatal(err)
	}
	if src, _ := s.PullRequestCommentSource(ctx, runA.ID, 0); src.InlineLimit != 0 {
		t.Fatalf("limit after turning off %d", src.InlineLimit)
	}
	var stored string
	if err := s.pool.QueryRow(ctx, `SELECT string_agg(t::text, ' ') FROM (SELECT row_to_json(i)::text AS t FROM pull_request_inline_comments i UNION ALL SELECT row_to_json(c)::text FROM pull_request_comments c) x`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "tok") || strings.Contains(stored, "Bearer") {
		t.Fatalf("stored rows: %s", stored)
	}
}

// Two runs of one pull request claiming the same occurrences, listed in
// opposite orders, at the same time: each waits for the other's rows instead
// of deadlocking, and every occurrence ends up claimed exactly once.
func TestClaimInlineCommentsInEitherOrder(t *testing.T) {
	s := testStore(t)
	ctx, user, _, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("3", 40)
	var runs []string
	for _, key := range []string{"o1", "o2"} {
		r, err := s.EnqueuePullRequest(ctx, user, p.ID, key, json.RawMessage(prBody), testPullRequestPin(head, true))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) { return true, queuePullRequestComment(ctx, tx, r.ID, 1) }); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, r.ID)
	}
	var claims []InlineClaim
	for n := range 40 {
		claims = append(claims, InlineClaim{Fingerprint: fmt.Sprintf("fp2:%064x", n%8), Ordinal: n/8 + 1, Path: "a.go", LocationStart: n + 1, LocationEnd: n + 1, StartLine: n + 1, Line: n + 1})
	}
	reversed := slices.Clone(claims)
	slices.Reverse(reversed)
	for round := range 5 {
		var wg sync.WaitGroup
		got := make([][]InlineComment, 2)
		errs := make([]error, 2)
		for i, list := range [][]InlineClaim{claims, reversed} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, got[i], errs[i] = s.ClaimInlineComments(ctx, runs[i], head, list)
			}()
		}
		wg.Wait()
		if errs[0] != nil || errs[1] != nil || len(got[0])+len(got[1]) != len(claims) {
			t.Fatalf("round %d: %v %v, %d+%d rows", round, errs[0], errs[1], len(got[0]), len(got[1]))
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM pull_request_inline_comments WHERE project_id=$1`, p.ID); err != nil {
			t.Fatal(err)
		}
	}
}

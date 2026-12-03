package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The line-comment rows of a pull request: a claim is skipped for a finding
// (fingerprint) that already has a row on the pull request (any run, any
// state, any place), finishing records the review and comment, dropping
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
	claims := []InlineClaim{{Fingerprint: fp(1), Path: "a.go", LocationStart: 1, LocationEnd: 9, StartLine: 2, Line: 3}, {Fingerprint: fp(2), Path: "a.go", LocationStart: 5, LocationEnd: 5, StartLine: 5, Line: 5}}
	batch, rows, err := s.ClaimInlineComments(ctx, runA.ID, head, claims)
	if err != nil || len(rows) != 2 || rows[0].State != InlineSending || rows[0].BatchID != batch || rows[0].RunID != runA.ID {
		t.Fatalf("claim %+v %v", rows, err)
	}
	// Another run (or a retry) gets nothing for the same findings, whether
	// the commented lines differ (a wider hunk) or the finding moved to other
	// lines or another file; only a new finding is claimed.
	wider := claims[0]
	wider.StartLine, wider.Line = 1, 9
	_, again, err := s.ClaimInlineComments(ctx, runB.ID, head, append(claims, wider, InlineClaim{Fingerprint: fp(1), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7},
		InlineClaim{Fingerprint: fp(2), Path: "b.go", LocationStart: 5, LocationEnd: 5, StartLine: 5, Line: 5}, InlineClaim{Fingerprint: fp(3), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7}))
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
	_, again, err = s.ClaimInlineComments(ctx, runB.ID, head, []InlineClaim{{Fingerprint: fp(3), Path: "a.go", LocationStart: 7, LocationEnd: 7, StartLine: 7, Line: 7}})
	if err != nil || len(again) != 1 {
		t.Fatalf("claim after the stale row went %+v %v", again, err)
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
	for _, bad := range []InlineClaim{{Fingerprint: "nope", Path: "a.go", LocationStart: 1, LocationEnd: 1, StartLine: 1, Line: 1},
		{Fingerprint: fp(3), Path: "a.go", LocationStart: 4, LocationEnd: 5, StartLine: 3, Line: 5}} {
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

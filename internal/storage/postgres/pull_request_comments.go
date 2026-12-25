package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Pull-request comment states (pull_request_comments.state).
const (
	CommentPending    = "pending"
	CommentPosted     = "posted"
	CommentSuperseded = "superseded"
	CommentFailed     = "failed"
)

// PullRequestComment is the comment row of a pull-request run that asked
// for one: queued when its report is published, then posted, superseded by
// a newer run of the same pull request, or failed.
type PullRequestComment struct {
	RunID, ProjectID string
	State            string
	Attempts         int
	NextAttemptAt    time.Time
	Reason           *string
	CommentID        *int64
	CommentURL       *string
	ReportRevision   *int
	UpdatedAt        time.Time
	// Inline is the outcome of the run's line comments (nil before the
	// first posting attempt reached them).
	Inline *InlineOutcome
}

// CommentJob is one due comment: the run's pin, its publication version
// (the run's creation time in microseconds, so a later run of the pull
// request always has a higher version) and the report revision to render.
type CommentJob struct {
	RunID, ProjectID string
	Pin              domain.PullRequest
	Version          int64
	Attempts         int
	ReportRevision   int
}

// CommentOutcome is how one posting attempt ended. State pending with
// RetryAt schedules another attempt.
type CommentOutcome struct {
	State      string
	Reason     string
	CommentID  int64
	CommentURL string
	RetryAt    time.Time
	// Inline is how the attempt ended the line comments (nil: not reached).
	Inline *InlineOutcome
}

var commentReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// queuePullRequestComment adds (or re-arms, for a later report revision) the
// comment row of a run whose pin asked for a comment. Other runs are left
// alone, and a superseded row stays superseded.
func queuePullRequestComment(ctx context.Context, tx pgx.Tx, runID string, revision int) error {
	_, err := tx.Exec(ctx, `INSERT INTO pull_request_comments(run_id,project_id,repository,number,head_sha,state,report_revision)
		SELECT r.id,r.project_id,lower((r.pull_request->>'host')||'/'||(r.pull_request->>'repository')),(r.pull_request->>'number')::int,r.pull_request->>'head_sha','pending',$2
		FROM runs r WHERE r.id=$1 AND r.pull_request IS NOT NULL AND (r.pull_request->>'comment')::boolean
		ON CONFLICT (run_id) DO UPDATE SET state='pending',report_revision=EXCLUDED.report_revision,attempts=0,reason=NULL,next_attempt_at=clock_timestamp(),updated_at=clock_timestamp()
		WHERE pull_request_comments.state<>'superseded'`, runID, revision)
	return err
}

// DuePullRequestComments takes up to limit pending comments whose time has
// come, oldest first, and leases them for lease (their next attempt moves
// that far ahead and the attempt is counted) so a second poster does not
// take them meanwhile.
func (s *Store) DuePullRequestComments(ctx context.Context, limit int, lease time.Duration) ([]CommentJob, error) {
	if limit < 1 || lease <= 0 {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]CommentJob, error) {
		rows, err := tx.Query(ctx, `UPDATE pull_request_comments c SET attempts=c.attempts+1,next_attempt_at=clock_timestamp()+$2*interval '1 millisecond',updated_at=clock_timestamp()
			FROM runs r WHERE r.id=c.run_id AND c.run_id IN (SELECT q.run_id FROM pull_request_comments q JOIN projects pj ON pj.id=q.project_id AND pj.deleted_at IS NULL
				WHERE q.state='pending' AND q.next_attempt_at<=clock_timestamp() ORDER BY q.next_attempt_at LIMIT $1 FOR UPDATE OF q SKIP LOCKED)
			RETURNING c.run_id::text,c.project_id::text,r.pull_request,r.created_at,c.attempts,c.report_revision`, limit, lease.Milliseconds())
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []CommentJob
		for rows.Next() {
			var j CommentJob
			var raw []byte
			var revision *int
			var created time.Time
			if err := rows.Scan(&j.RunID, &j.ProjectID, &raw, &created, &j.Attempts, &revision); err != nil {
				return nil, err
			}
			j.Version = created.UnixMicro()
			if j.Pin, err = domain.ParsePullRequest(raw); err != nil {
				return nil, err
			}
			if revision != nil {
				j.ReportRevision = *revision
			}
			out = append(out, j)
		}
		return out, rows.Err()
	})
}

// NewerPullRequestCommentPosted reports whether a run of the same pull
// request created after runID already posted its comment: then runID's
// result is older than what the pull request shows and must not replace it.
func (s *Store) NewerPullRequestCommentPosted(ctx context.Context, runID string) (bool, error) {
	if !validIDs(runID) {
		return false, domain.ErrInvalid
	}
	var newer bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pull_request_comments c JOIN pull_request_comments o ON o.project_id=c.project_id AND o.repository=c.repository AND o.number=c.number AND o.run_id<>c.run_id
		JOIN runs rc ON rc.id=c.run_id JOIN runs ro ON ro.id=o.run_id
		WHERE c.run_id=$1 AND o.state='posted' AND ro.created_at>rc.created_at)`, runID).Scan(&newer)
	return newer, err
}

// FinishPullRequestComment records one posting attempt. Pending with a
// RetryAt is the next try; posted, superseded and failed end the row.
func (s *Store) FinishPullRequestComment(ctx context.Context, runID string, o CommentOutcome) error {
	if !validIDs(runID) || (o.Reason != "" && !commentReason.MatchString(o.Reason)) || !validInlineOutcome(o.Inline) {
		return domain.ErrInvalid
	}
	var reason, url *string
	var id *int64
	if o.Reason != "" {
		reason = &o.Reason
	}
	if o.CommentURL != "" {
		url = &o.CommentURL
	}
	if o.CommentID > 0 {
		id = &o.CommentID
	}
	var q string
	var args []any
	switch o.State {
	case CommentPending:
		if o.RetryAt.IsZero() {
			return domain.ErrInvalid
		}
		// A pending row may already have its comment on the pull request (only
		// the line comments wait): its ID and address are kept.
		q, args = "UPDATE pull_request_comments SET next_attempt_at=$2,reason=$3,comment_id=COALESCE($4,comment_id),comment_url=COALESCE($5,comment_url),updated_at=clock_timestamp() WHERE run_id=$1 AND state='pending'",
			[]any{runID, o.RetryAt, reason, id, url}
	case CommentPosted:
		if id == nil {
			return domain.ErrInvalid
		}
		q, args = "UPDATE pull_request_comments SET state='posted',comment_id=$2,comment_url=$3,reason=NULL,updated_at=clock_timestamp() WHERE run_id=$1 AND state='pending'", []any{runID, id, url}
	case CommentSuperseded, CommentFailed:
		q, args = "UPDATE pull_request_comments SET state=$2,reason=$3,updated_at=clock_timestamp() WHERE run_id=$1 AND state='pending'", []any{runID, o.State, reason}
	default:
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (struct{}, error) {
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return struct{}{}, err
		}
		if tag.RowsAffected() == 0 {
			return struct{}{}, domain.ErrConflict
		}
		return struct{}{}, recordInlineOutcome(ctx, tx, runID, o.Inline)
	})
	return err
}

// RunPullRequest is a pull-request run's pin and its comment row (nil
// before the report is published or when the run posts no comment).
type RunPullRequest struct {
	Pin     domain.PullRequest
	Comment *PullRequestComment
}

// loadRunPullRequest reads runID's pin and comment row; nil for a run
// without a pull request.
func loadRunPullRequest(ctx context.Context, tx pgx.Tx, runID string) (*RunPullRequest, error) {
	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT pull_request FROM runs WHERE id=$1", runID).Scan(&raw); err != nil {
		return nil, err
	}
	return runPullRequest(ctx, tx, runID, raw)
}

func runPullRequest(ctx context.Context, tx pgx.Tx, runID string, raw []byte) (*RunPullRequest, error) {
	if raw == nil {
		return nil, nil
	}
	pin, err := domain.ParsePullRequest(raw)
	if err != nil {
		return nil, err
	}
	out := &RunPullRequest{Pin: pin}
	var c PullRequestComment
	var in InlineOutcome
	var inState, inReason, inURL *string
	var inLimit *int
	err = tx.QueryRow(ctx, `SELECT run_id::text,project_id::text,state,attempts,next_attempt_at,reason,comment_id,comment_url,report_revision,updated_at,
		inline_state,inline_limit,inline_posted,inline_already,inline_outside,inline_over_limit,inline_not_posted,inline_reason,inline_review_url FROM pull_request_comments WHERE run_id=$1`, runID).
		Scan(&c.RunID, &c.ProjectID, &c.State, &c.Attempts, &c.NextAttemptAt, &c.Reason, &c.CommentID, &c.CommentURL, &c.ReportRevision, &c.UpdatedAt,
			&inState, &inLimit, &in.Posted, &in.Already, &in.Outside, &in.OverLimit, &in.NotPosted, &inReason, &inURL)
	switch {
	case err == nil:
		c.NextAttemptAt, c.UpdatedAt = c.NextAttemptAt.UTC(), c.UpdatedAt.UTC()
		if inState != nil {
			in.State = *inState
			if inLimit != nil {
				in.Limit = *inLimit
			}
			if inReason != nil {
				in.Reason = *inReason
			}
			if inURL != nil {
				in.ReviewURL = *inURL
			}
			c.Inline = &in
		}
		out.Comment = &c
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	return out, nil
}

// CommentPreview is what a comment preview renders from: the run's pin,
// its publication version and the newest published report (nil Body before
// one exists).
type CommentPreview struct {
	OmitCommentReportLink bool
	// InlineLimit is the project's current line-comment limit (0: off).
	InlineLimit      int
	RunID, ProjectID string
	// RequesterID is the user who started the run (whose token reads the
	// current head).
	RequesterID    string
	Pin            domain.PullRequest
	Version        int64
	Comment        *PullRequestComment
	ReportRevision int
	ReportBody     []byte
	// ReportSHA256 is the digest stored with ReportBody.
	ReportSHA256 string
}

// PullRequestCommentPreview loads a pull-request run for an actor who may
// read it: ErrNotFound for a run the actor cannot see, ErrUnsupported for a
// run without a pull request. revision 0 is the newest report.
func (s *Store) PullRequestCommentPreview(ctx context.Context, actor, runID string, revision int) (CommentPreview, error) {
	if !validIDs(actor, runID) || revision < 0 {
		return CommentPreview{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (CommentPreview, error) {
		r, err := authorizeRunRead(ctx, tx, actor, runID)
		if err != nil {
			return CommentPreview{}, err
		}
		return commentPreview(ctx, tx, r, revision)
	})
}

// PullRequestCommentSource is PullRequestCommentPreview for the controller's
// poster, which acts for no user.
func (s *Store) PullRequestCommentSource(ctx context.Context, runID string, revision int) (CommentPreview, error) {
	if !validIDs(runID) || revision < 0 {
		return CommentPreview{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (CommentPreview, error) {
		r, err := readRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM runs WHERE id=$1", runID))
		if err != nil {
			return CommentPreview{}, err
		}
		return commentPreview(ctx, tx, r, revision)
	})
}

func commentPreview(ctx context.Context, tx pgx.Tx, r Run, revision int) (CommentPreview, error) {
	pr, err := loadRunPullRequest(ctx, tx, r.ID)
	if err != nil {
		return CommentPreview{}, err
	}
	if pr == nil {
		return CommentPreview{}, domain.ErrUnsupported
	}
	out := CommentPreview{RunID: r.ID, ProjectID: r.ProjectID, RequesterID: r.ActorID, Pin: pr.Pin, Version: r.CreatedAt.UnixMicro(), Comment: pr.Comment}
	// The current project choices also apply to previews and queued retries.
	var analysis []byte
	if err := tx.QueryRow(ctx, `SELECT COALESCE((pr.config->'analysis'->>'omit_comment_report_link')::boolean,false),pr.config->'analysis'
		FROM projects p JOIN project_revisions pr ON pr.project_id=p.id AND pr.revision=p.current_revision WHERE p.id=$1`, r.ProjectID).Scan(&out.OmitCommentReportLink, &analysis); err != nil {
		return CommentPreview{}, err
	}
	// A stored object that does not decode keeps the default limit: the
	// line comments follow the result comment, which the run already asked for.
	out.InlineLimit = domain.DefaultInlineCommentLimit
	if len(analysis) > 0 {
		var c domain.AnalysisChoices
		if json.Unmarshal(analysis, &c) == nil {
			out.InlineLimit = c.InlineLimit()
		}
	}
	q := "SELECT revision,body,body_sha256 FROM reports WHERE run_id=$1 ORDER BY revision DESC LIMIT 1"
	args := []any{r.ID}
	if revision > 0 {
		q = "SELECT revision,body,body_sha256 FROM reports WHERE run_id=$1 AND revision=$2"
		args = append(args, revision)
	}
	err = tx.QueryRow(ctx, q, args...).Scan(&out.ReportRevision, &out.ReportBody, &out.ReportSHA256)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return CommentPreview{}, err
	}
	return out, nil
}

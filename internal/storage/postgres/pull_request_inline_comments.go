package postgres

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Line-comment states (pull_request_inline_comments.state).
const (
	InlineSending = "sending"
	InlinePosted  = "posted"
)

// Line-comment outcomes of a result-comment row (pull_request_comments.inline_state).
const (
	InlineOutcomeOff     = "off"
	InlineOutcomeNothing = "nothing"
	InlineOutcomePosted  = "posted"
	InlineOutcomePartial = "partial"
	InlineOutcomeSkipped = "skipped"
	InlineOutcomeFailed  = "failed"
	InlineOutcomePending = "pending"
)

var inlineOutcomes = map[string]bool{InlineOutcomeOff: true, InlineOutcomeNothing: true, InlineOutcomePosted: true, InlineOutcomePartial: true,
	InlineOutcomeSkipped: true, InlineOutcomeFailed: true, InlineOutcomePending: true}

var fingerprintForm = regexp.MustCompile(`^fp2:[0-9a-f]{64}$`)

// InlineComment is one line comment of a finding on a pull request: being
// sent (claimed before the review is created) or posted.
type InlineComment struct {
	ID, RunID   string
	Fingerprint string
	// Ordinal tells apart the occurrences of one fingerprint on the pull
	// request (a fingerprint is a group key: two diagnostics with the same
	// rule and message in one file share one): 1, 2, … in the order they
	// were first commented.
	Ordinal   int
	CommitSHA string
	Path      string
	// LocationStart and LocationEnd are the finding's own range (its
	// identity on the pull request); StartLine and Line the commented lines.
	LocationStart, LocationEnd int
	StartLine                  int
	Line                       int
	State                      string
	BatchID                    string
	ReviewID                   *int64
	CommentID                  *int64
	CommentURL                 *string
	UpdatedAt                  time.Time
}

// InlineClaim is a line comment a run is about to send: the finding's
// own range and the lines the comment goes on.
type InlineClaim struct {
	Fingerprint, Path string
	// Ordinal is the occurrence of the fingerprint the claim is for.
	Ordinal                    int
	LocationStart, LocationEnd int
	StartLine, Line            int
}

// InlinePostedComment names the GitHub comment of a claimed row (0 and "" when the
// review's comments could not be read back).
type InlinePostedComment struct {
	CommentID  int64
	CommentURL string
}

// InlineOutcome is how a posting attempt ended the line comments.
type InlineOutcome struct {
	State     string
	Limit     int
	Posted    int
	Already   int
	Outside   int
	OverLimit int
	NotPosted int
	Reason    string
	ReviewURL string
}

const inlineColumns = "id::text,run_id::text,fingerprint,ordinal,commit_sha,path,location_start,location_end,start_line,line,state,batch_id::text,review_id,comment_id,comment_url,updated_at"

func scanInline(rows pgx.Rows) ([]InlineComment, error) {
	defer rows.Close()
	var out []InlineComment
	for rows.Next() {
		var c InlineComment
		if err := rows.Scan(&c.ID, &c.RunID, &c.Fingerprint, &c.Ordinal, &c.CommitSHA, &c.Path, &c.LocationStart, &c.LocationEnd, &c.StartLine, &c.Line, &c.State, &c.BatchID, &c.ReviewID, &c.CommentID, &c.CommentURL, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.UpdatedAt = c.UpdatedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// PullRequestInlineComments lists the line comments of the pull request of
// runID's comment row for that row's project (sent and posted, any run).
func (s *Store) PullRequestInlineComments(ctx context.Context, runID string) ([]InlineComment, error) {
	if !validIDs(runID) {
		return nil, domain.ErrInvalid
	}
	rows, err := s.pool.Query(ctx, `SELECT `+inlineColumns+` FROM pull_request_inline_comments i
		WHERE (i.project_id,i.repository,i.number)=(SELECT project_id,repository,number FROM pull_request_comments WHERE run_id=$1) ORDER BY i.created_at,i.id`, runID)
	if err != nil {
		return nil, err
	}
	return scanInline(rows)
}

// ClaimInlineComments records the line comments runID is about to send on
// commit as one batch (state sending). A claim whose occurrence (fingerprint
// and ordinal) already has a row on the pull request is skipped, wherever
// that row's lines are: an occurrence is commented once per pull request.
// The claims are inserted in the order of their key, so two runs claiming
// overlapping occurrences wait for each other instead of deadlocking. The
// rows inserted are returned in that order.
func (s *Store) ClaimInlineComments(ctx context.Context, runID, commit string, claims []InlineClaim) (string, []InlineComment, error) {
	if !validIDs(runID) || !domain.ValidObjectID(commit) {
		return "", nil, domain.ErrInvalid
	}
	for _, c := range claims {
		if !fingerprintForm.MatchString(c.Fingerprint) || c.Ordinal < 1 || c.Path == "" || len(c.Path) > 4096 || c.LocationStart < 1 || c.LocationEnd < c.LocationStart ||
			c.StartLine < c.LocationStart || c.Line < c.StartLine || c.Line > c.LocationEnd {
			return "", nil, domain.ErrInvalid
		}
	}
	sorted := slices.Clone(claims)
	slices.SortFunc(sorted, func(a, b InlineClaim) int {
		return cmp.Or(strings.Compare(a.Fingerprint, b.Fingerprint), cmp.Compare(a.Ordinal, b.Ordinal))
	})
	batch := domain.NewID()
	rows, err := transaction(ctx, s, func(tx pgx.Tx) ([]InlineComment, error) {
		var out []InlineComment
		for _, c := range sorted {
			r, err := tx.Query(ctx, `INSERT INTO pull_request_inline_comments(id,project_id,run_id,repository,number,fingerprint,ordinal,commit_sha,path,location_start,location_end,start_line,line,state,batch_id)
				SELECT $2,c.project_id,c.run_id,c.repository,c.number,$3,$11,$4,$5,$6,$7,$8,$9,'sending',$10 FROM pull_request_comments c WHERE c.run_id=$1
				ON CONFLICT (project_id,repository,number,fingerprint,ordinal) DO NOTHING
				RETURNING `+inlineColumns, runID, domain.NewID(), c.Fingerprint, commit, c.Path, c.LocationStart, c.LocationEnd, c.StartLine, c.Line, batch, c.Ordinal)
			if err != nil {
				return nil, err
			}
			got, err := scanInline(r)
			if err != nil {
				return nil, err
			}
			out = append(out, got...)
		}
		return out, nil
	})
	return batch, rows, err
}

// FinishInlineComments marks the named sending rows posted in review; each
// row's GitHub comment is recorded when it was read back (CommentID 0
// otherwise).
func (s *Store) FinishInlineComments(ctx context.Context, review int64, posted map[string]InlinePostedComment) error {
	if review < 1 {
		return domain.ErrInvalid
	}
	for id := range posted {
		if !validIDs(id) {
			return domain.ErrInvalid
		}
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (struct{}, error) {
		for id, c := range posted {
			var cid *int64
			var url *string
			if c.CommentID > 0 {
				cid = &c.CommentID
				if strings.HasPrefix(c.CommentURL, "https://") && len(c.CommentURL) <= 2048 {
					url = &c.CommentURL
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE pull_request_inline_comments SET state='posted',review_id=$2,comment_id=$3,comment_url=$4,updated_at=clock_timestamp() WHERE id=$1 AND state='sending'`,
				id, review, cid, url); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

// DropInlineComments forgets the named sending rows of the attempt that
// claimed them: GitHub answered that it made no review of them, or they were
// never sent.
func (s *Store) DropInlineComments(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if !validIDs(ids...) {
		return domain.ErrInvalid
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM pull_request_inline_comments WHERE id=ANY($1::uuid[]) AND state='sending'`, ids)
	return err
}

// DropStaleInlineComments forgets those of the named sending rows that no
// review was found for and that were last written more than olderThan ago
// by the database clock (so the clocks of the posting hosts do not matter):
// the attempt that sent them is over. A younger row stays, its review may
// still be on its way. It returns how many rows were dropped.
func (s *Store) DropStaleInlineComments(ctx context.Context, ids []string, olderThan time.Duration) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if !validIDs(ids...) || olderThan <= 0 {
		return 0, domain.ErrInvalid
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM pull_request_inline_comments WHERE id=ANY($1::uuid[]) AND state='sending'
		AND updated_at < clock_timestamp() - make_interval(secs => $2)`, ids, olderThan.Seconds())
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// recordInlineOutcome writes the line-comment outcome of a posting attempt
// on runID's comment row (nil leaves it as it is).
func recordInlineOutcome(ctx context.Context, tx pgx.Tx, runID string, o *InlineOutcome) error {
	if o == nil {
		return nil
	}
	var reason, url *string
	if o.Reason != "" {
		reason = &o.Reason
	}
	if o.ReviewURL != "" {
		url = &o.ReviewURL
	}
	_, err := tx.Exec(ctx, `UPDATE pull_request_comments SET inline_state=$2,inline_limit=$3,inline_posted=$4,inline_already=$5,inline_outside=$6,inline_over_limit=$7,inline_not_posted=$8,inline_reason=$9,inline_review_url=$10
		WHERE run_id=$1`, runID, o.State, o.Limit, o.Posted, o.Already, o.Outside, o.OverLimit, o.NotPosted, reason, url)
	return err
}

func validInlineOutcome(o *InlineOutcome) bool {
	if o == nil {
		return true
	}
	return inlineOutcomes[o.State] && o.Limit >= 0 && o.Limit <= domain.MaxInlineCommentLimit && o.Posted >= 0 && o.Already >= 0 && o.Outside >= 0 && o.OverLimit >= 0 && o.NotPosted >= 0 &&
		(o.Reason == "" || commentReason.MatchString(o.Reason)) && (o.ReviewURL == "" || (strings.HasPrefix(o.ReviewURL, "https://") && len(o.ReviewURL) <= 2048))
}

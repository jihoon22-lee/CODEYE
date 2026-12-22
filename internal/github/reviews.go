package github

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// Pull-request reviews (docs/GITHUB.md#변경-줄-댓글): CODEYE posts its line
// comments as one review with the COMMENT event, so the author gets one
// notification, and reads the reviews back to find an earlier attempt's
// review by its hidden marker.

// ReviewEventComment is the review event that neither approves nor asks for
// changes. A review without an event would stay pending (unsubmitted).
const ReviewEventComment = "COMMENT"

// SideRight is the head side of the diff (added and unchanged lines).
const SideRight = "RIGHT"

// ReviewCommentDraft is one line comment of a review being created. Line is
// the head-side line the comment applies to, the last line of a range;
// StartLine is the first line of a multi-line range and is left out for one
// line.
type ReviewCommentDraft struct {
	Path      string `json:"path"`
	Body      string `json:"body"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
}

// ReviewRequest is the body of POST /repos/{o}/{r}/pulls/{n}/reviews.
// CommitID pins the commit the line numbers are read against.
type ReviewRequest struct {
	CommitID string               `json:"commit_id"`
	Body     string               `json:"body"`
	Event    string               `json:"event"`
	Comments []ReviewCommentDraft `json:"comments"`
}

// Review is the part of a pull-request review CODEYE reads.
type Review struct {
	ID       int64  `json:"id"`
	Body     string `json:"body"`
	HTMLURL  string `json:"html_url"`
	CommitID string `json:"commit_id"`
	State    string `json:"state"`
	User     *User  `json:"user"`
}

// ReviewComment is a line comment of a review as GitHub lists it.
type ReviewComment struct {
	ID       int64  `json:"id"`
	Path     string `json:"path"`
	Body     string `json:"body"`
	HTMLURL  string `json:"html_url"`
	ReviewID int64  `json:"pull_request_review_id"`
}

// CreateReview submits a review with its line comments in one request.
// GitHub answers 422 when a comment's line is not in the diff of the commit
// and 403 when the account may not review.
func (c *Client) CreateReview(ctx context.Context, repository string, number int, in ReviewRequest) (Review, error) {
	var out Review
	_, err := c.do(ctx, http.MethodPost, repoPath(repository)+"/pulls/"+strconv.Itoa(number)+"/reviews", in, &out)
	return out, err
}

// maxReviewPages bounds the reviews listing (100 per page).
const maxReviewPages = 10

// Reviews lists a pull request's reviews, oldest first, at most
// maxReviewPages pages.
func (c *Client) Reviews(ctx context.Context, repository string, number int) ([]Review, error) {
	var out []Review
	next := repoPath(repository) + "/pulls/" + strconv.Itoa(number) + "/reviews?per_page=100"
	for page := 0; next != "" && page < maxReviewPages; page++ {
		var batch []Review
		h, err := c.do(ctx, http.MethodGet, next, nil, &batch)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		next = nextLink(h)
	}
	return out, nil
}

// ReviewComments lists the line comments of one review (at most a few
// pages: CODEYE's reviews hold few comments).
func (c *Client) ReviewComments(ctx context.Context, repository string, number int, review int64) ([]ReviewComment, error) {
	var out []ReviewComment
	next := repoPath(repository) + "/pulls/" + strconv.Itoa(number) + "/reviews/" + strconv.FormatInt(review, 10) + "/comments?per_page=100"
	for page := 0; next != "" && page < 3; page++ {
		var batch []ReviewComment
		h, err := c.do(ctx, http.MethodGet, next, nil, &batch)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		next = nextLink(h)
	}
	return out, nil
}

// OutdatedLineComments are the IDs of a pull request's line comments whose
// lines the change no longer shows: GitHub lists them without a line. (The
// comments of one review carry no line at all, so this reads the listing of
// the pull request, at most maxReviewPages pages.)
func (c *Client) OutdatedLineComments(ctx context.Context, repository string, number int) (map[int64]bool, error) {
	out := map[int64]bool{}
	next := repoPath(repository) + "/pulls/" + strconv.Itoa(number) + "/comments?per_page=100"
	for page := 0; next != "" && page < maxReviewPages; page++ {
		var batch []struct {
			ID   int64 `json:"id"`
			Line *int  `json:"line"`
		}
		h, err := c.do(ctx, http.MethodGet, next, nil, &batch)
		if err != nil {
			return nil, err
		}
		for _, x := range batch {
			if x.Line == nil {
				out[x.ID] = true
			}
		}
		next = nextLink(h)
	}
	return out, nil
}

// DiffHunks reads a unified-diff patch (GitHub's per-file patch, hunks
// only) and returns each hunk's head-side line range [first, last]: the
// added and unchanged lines a line comment on the RIGHT side may name. A
// hunk with no head-side line (only deletions) is left out. ok is false
// when the patch does not parse.
func DiffHunks(patch string) ([][2]int, bool) {
	var out [][2]int
	start, count, inHunk := 0, 0, false
	flush := func() {
		if inHunk && count > 0 {
			out = append(out, [2]int{start, start + count - 1})
		}
	}
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			flush()
			s, ok := hunkStart(l)
			if !ok {
				return nil, false
			}
			start, count, inHunk = s, 0, true
		case !inHunk:
			if strings.TrimSpace(l) != "" {
				return nil, false
			}
		case strings.HasPrefix(l, "+"), strings.HasPrefix(l, " "):
			count++
		case strings.HasPrefix(l, "-"), strings.HasPrefix(l, `\`):
			// A deleted line has no head-side number; "\ No newline at end of file".
		case l == "":
			// The text after the patch's last line break.
		default:
			return nil, false
		}
		if len(out) > 10000 {
			return nil, false
		}
	}
	flush()
	if out == nil {
		out = [][2]int{}
	}
	return out, true
}

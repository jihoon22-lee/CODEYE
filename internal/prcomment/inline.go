package prcomment

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Line comments (docs/GITHUB.md#변경-줄-댓글, decision A104): the report's
// action items whose first location lies on a changed hunk of the analysed
// head become line comments of one review (event COMMENT, so the author gets
// one notification). Their positions come from the pull request's patches,
// never guessed: a finding whose location is not on a hunk stays in the
// result comment. Each comment is recorded before the review is sent, so a
// retry never sends it twice, and a finding (its fingerprint) is commented
// once per pull request: a later run does not comment it again when its
// lines moved, nor when it disappeared and came back.

// Reasons of the line comments besides the GitHub error kinds.
const (
	// InlineReasonHeadMoved: the pull request's head is no longer the
	// analysed commit, so the patches GitHub lists are not the analysed ones.
	InlineReasonHeadMoved = "head_moved"
	// InlineReasonReviewForbidden: GitHub refused the review (403) and the
	// permission check named no more precise cause.
	InlineReasonReviewForbidden = "review_write_forbidden"
	// InlineReasonReviewRejected: GitHub refused comments of the review
	// (422) even one by one.
	InlineReasonReviewRejected = "review_rejected"
	// InlineReasonOutcomeUnknown: the last attempt ended without knowing
	// whether GitHub made the review; a later attempt or run looks for it.
	InlineReasonOutcomeUnknown = "review_outcome_unknown"
)

// maxReviewRequests bounds the review requests of one attempt: a review
// GitHub refuses (422) is split in halves to find the comment it refuses,
// and each half that succeeds is a review (and a notification) of its own,
// about log2 of the comments for one refused comment.
const maxReviewRequests = 10

// sendWindow bounds an attempt's claim and review requests (up to
// maxReviewRequests reviews of 30 seconds each would otherwise take 5
// minutes); it equals the comment's lease, as does the posting pass's own
// context.
const sendWindow = Lease

// settleSending is how old a line comment still marked as being sent must be
// before a poster that finds no review holding it may forget it (and so send
// the finding again). A younger one may belong to a review whose request is
// still in flight or that GitHub is still making: the attempt that claimed it
// sends nothing later than sendWindow (2 minutes) after the claim, its last
// database write ends 15 seconds after that, and GitHub ends a request it
// takes more than 10 seconds to process. Five minutes after the claim
// nothing of that attempt is in flight any more. The age is measured by the
// database clock (DropStaleInlineComments).
const settleSending = 5 * time.Minute

// InlineMarker is the hidden line of one line comment: CODEYE's random row
// ID, never the finding's fingerprint.
func InlineMarker(id string) string { return "<!-- codeye:line-comment id=" + id + " -->" }

// ReviewMarker is the hidden line of a review CODEYE creates: the random
// batch ID of its rows.
func ReviewMarker(batch string) string { return "<!-- codeye:line-review batch=" + batch + " -->" }

var inlineMarker = regexp.MustCompile(`<!-- codeye:line-comment id=([0-9a-f-]{36}) -->`)

// FindingLink is a finding's address in the web app ("" without an origin).
func FindingLink(origin, project, run, finding string) string {
	if origin == "" {
		return ""
	}
	return origin + "/#/projects/" + url.PathEscape(project) + "/runs/" + url.PathEscape(run) + "/findings/" + url.PathEscape(finding)
}

// inlineItem is an action item with its place on the diff.
type inlineItem struct {
	f    report.Finding
	path string
	// locStart and locEnd are the finding's own range (its place on the pull
	// request); start and line the commented lines inside one hunk.
	locStart, locEnd int
	start, line      int
}

// inlineResult is what the line comments of one attempt came to.
type inlineResult struct {
	outcome postgres.InlineOutcome
	// onLines are the finding IDs with a line comment on the pull request
	// (by this run or an earlier one, where their lines were then).
	onLines map[string]bool
	// retry: the attempt should be repeated later (a rate limit, GitHub
	// unreachable, an outcome not known yet); after is GitHub's wait.
	retry bool
	after time.Duration
}

func (res *inlineResult) stop(state, reason string) *inlineResult {
	res.outcome.State, res.outcome.Reason = state, reason
	return res
}

// inline sends the run's line comments (or finds those an earlier attempt
// sent). last says this is the comment's last attempt: a passing failure
// then ends the line comments instead of asking for a retry.
func (p *Poster) inline(ctx context.Context, c *github.Client, login string, j postgres.CommentJob, src postgres.CommentPreview, r *report.Report, head string, last bool) *inlineResult {
	res := &inlineResult{outcome: postgres.InlineOutcome{Limit: src.InlineLimit}, onLines: map[string]bool{}}
	if src.InlineLimit <= 0 {
		return res.stop(postgres.InlineOutcomeOff, "")
	}
	items := report.ActionItems(*r)
	if len(items) == 0 {
		return res.stop(postgres.InlineOutcomeNothing, "")
	}
	pin := j.Pin
	if head != pin.HeadSHA {
		res.outcome.NotPosted = len(items)
		return res.stop(postgres.InlineOutcomeSkipped, InlineReasonHeadMoved)
	}
	passing := func(err error) *inlineResult {
		kind := github.KindOf(err)
		switch kind {
		case github.KindRateLimited, github.KindUnavailable:
			if !last {
				res.retry = true
				var e *github.Error
				if errors.As(err, &e) {
					res.after = e.RetryAfter
				}
				return res.stop(postgres.InlineOutcomePending, kind)
			}
		}
		return res.stop(postgres.InlineOutcomeFailed, kind)
	}
	files, err := c.PullRequestFiles(ctx, pin.Repository, pin.Number)
	if err != nil {
		res.outcome.NotPosted = len(items)
		return passing(err)
	}
	hunks := map[string][][2]int{}
	for _, f := range files {
		if f.Patch == nil || f.Status == domain.FileRemoved {
			continue
		}
		if h, ok := github.DiffHunks(*f.Patch); ok {
			hunks[f.Filename] = h
		}
	}
	// Earlier attempts: finish what an unknown outcome left before
	// planning, so nothing is sent twice.
	rows, err := p.Store.PullRequestInlineComments(ctx, j.RunID)
	if err != nil {
		return storeTrouble(res, len(items), last)
	}
	if adopted, err := p.adopt(ctx, c, login, j, rows); err != nil {
		res.outcome.NotPosted = len(items)
		return passing(err)
	} else if adopted {
		// Rows were posted or dropped: read them again.
		if rows, err = p.Store.PullRequestInlineComments(ctx, j.RunID); err != nil {
			return storeTrouble(res, len(items), last)
		}
	}
	// A finding is commented once per pull request: its fingerprint is the
	// key, wherever its lines are now (on this diff or not any more).
	known := map[string]postgres.InlineComment{}
	for _, row := range rows {
		known[row.Fingerprint] = row
	}
	var todo []inlineItem
	seen := map[string]bool{}
	unsettled := 0
	for _, f := range items {
		identified := f.FingerprintBasis != nil && fingerprintForm.MatchString(f.Fingerprint)
		if identified && seen[f.Fingerprint] {
			continue
		}
		seen[f.Fingerprint] = identified
		row, commented := known[f.Fingerprint]
		commented = commented && identified
		switch {
		case commented && row.State == postgres.InlinePosted && row.RunID == j.RunID:
			res.onLines[f.ID] = true
			res.outcome.Posted++
			continue
		case commented && row.State == postgres.InlinePosted:
			res.onLines[f.ID] = true
			res.outcome.Already++
			continue
		}
		it, ok := placeOnDiff(f, hunks)
		switch {
		case !ok:
			res.outcome.Outside++
		case !commented:
			todo = append(todo, it)
		default:
			// Being sent (by this run's earlier attempt or another run) and
			// no review holds it yet: not on the lines until GitHub says so,
			// and not sent twice.
			res.outcome.NotPosted++
			if row.RunID == j.RunID {
				unsettled++
			}
		}
	}
	if len(todo)+res.outcome.Posted+res.outcome.Already+res.outcome.NotPosted == 0 {
		return res.stop(postgres.InlineOutcomeNothing, "")
	}
	if unsettled > 0 {
		// This run's earlier attempt may still have its review in flight:
		// wait for it (a later attempt looks for it again) rather than plan
		// around it. On the last attempt the others are still sent.
		res.outcome.Reason = InlineReasonOutcomeUnknown
		if !last {
			res.retry = true
			res.outcome.State = postgres.InlineOutcomePending
			return res
		}
	}
	// The limit is per run: what an earlier attempt of this run posted
	// counts against it.
	budget := max(src.InlineLimit-res.outcome.Posted, 0)
	if len(todo) > budget {
		res.outcome.OverLimit = len(todo) - budget
		todo = todo[:budget]
	}
	if len(todo) == 0 {
		return res.finish()
	}

	claims := make([]postgres.InlineClaim, len(todo))
	for i, it := range todo {
		claims[i] = postgres.InlineClaim{Fingerprint: it.f.Fingerprint, Path: it.path, LocationStart: it.locStart, LocationEnd: it.locEnd, StartLine: it.start, Line: it.line}
	}
	// The claim and the sending end within sendWindow of the claim whoever
	// called (settleSending, the age a sending row needs before another
	// attempt may drop it, rests on it).
	ctx, cancel := context.WithTimeout(ctx, sendWindow)
	defer cancel()
	batch, claimed, err := p.Store.ClaimInlineComments(ctx, j.RunID, pin.HeadSHA, claims)
	if err != nil {
		return storeTrouble(res, len(todo), last)
	}
	byKey := map[string]postgres.InlineComment{}
	for _, row := range claimed {
		byKey[row.Fingerprint] = row
	}
	origin := commentOrigin(p.PublicOrigin, src)
	var drafts []draft
	for _, it := range todo {
		row, ok := byKey[it.f.Fingerprint]
		if !ok {
			// Another run claimed the same finding meanwhile: it sends it.
			res.outcome.NotPosted++
			continue
		}
		body, err := report.BuildReviewComment(report.ReviewCommentInput{Report: *r, FindingID: it.f.ID, Link: FindingLink(origin, j.ProjectID, j.RunID, it.f.ID),
			Marker: InlineMarker(row.ID)}, report.Korean)
		if err != nil {
			_ = p.Store.DropInlineComments(ctx, []string{row.ID})
			res.outcome.NotPosted++
			continue
		}
		d := draft{rowID: row.ID, findingID: it.f.ID, c: github.ReviewCommentDraft{Path: it.path, Body: body, Line: it.line, Side: github.SideRight}}
		if it.start < it.line {
			d.c.StartLine, d.c.StartSide = it.start, github.SideRight
		}
		drafts = append(drafts, d)
	}
	p.send(ctx, c, j, batch, drafts, res, last)
	if res.outcome.State != "" {
		// send ended the attempt (a refusal, an unknown outcome, a retry).
		return res
	}
	return res.finish()
}

// finish names the outcome from the counts.
func (res *inlineResult) finish() *inlineResult {
	switch {
	case res.outcome.NotPosted > 0 && res.outcome.Posted+res.outcome.Already > 0:
		res.outcome.State = postgres.InlineOutcomePartial
	case res.outcome.NotPosted > 0:
		res.outcome.State = postgres.InlineOutcomeFailed
	default:
		res.outcome.State = postgres.InlineOutcomePosted
	}
	return res
}

// storeTrouble ends an attempt the database failed before anything was
// sent: n placed findings were not commented.
func storeTrouble(res *inlineResult, n int, last bool) *inlineResult {
	if !last {
		res.retry = true
		return res.stop(postgres.InlineOutcomePending, ReasonStore)
	}
	res.outcome.NotPosted += n
	return res.stop(postgres.InlineOutcomeFailed, ReasonStore)
}

// placeOnDiff maps a finding's first ranged location onto one hunk of its file:
// the lines of the range inside the first hunk it overlaps. ok is false when
// the file has no patch or the range touches no hunk.
func placeOnDiff(f report.Finding, hunks map[string][][2]int) (inlineItem, bool) {
	if f.FingerprintBasis == nil || !fingerprintForm.MatchString(f.Fingerprint) {
		// Without an fp2 identity a later run could not tell it was commented.
		return inlineItem{}, false
	}
	for _, loc := range f.Locations {
		if loc.StartLine < 1 || loc.EndLine < loc.StartLine {
			continue
		}
		for _, h := range hunks[loc.Path] {
			start, end := max(loc.StartLine, h[0]), min(loc.EndLine, h[1])
			if start <= end {
				return inlineItem{f: f, path: loc.Path, locStart: loc.StartLine, locEnd: loc.EndLine, start: start, line: end}, true
			}
		}
		return inlineItem{}, false
	}
	return inlineItem{}, false
}

var fingerprintForm = regexp.MustCompile(`^fp2:[0-9a-f]{64}$`)

// draft is one line comment of a review being sent and its row.
type draft struct {
	rowID, findingID string
	c                github.ReviewCommentDraft
}

// send creates the review of drafts. A 422 splits the batch to find the
// comment GitHub refuses (at most maxReviewRequests reviews); a refusal of
// the review itself ends it; an unknown outcome keeps the rows for the next
// attempt, which looks for the review first.
func (p *Poster) send(ctx context.Context, c *github.Client, j postgres.CommentJob, batch string, drafts []draft, res *inlineResult, last bool) {
	queue := [][]draft{drafts}
	requests := 0
	drop := func(ds []draft) {
		ids := make([]string, len(ds))
		for i, d := range ds {
			ids[i] = d.rowID
		}
		_ = p.Store.DropInlineComments(context.WithoutCancel(ctx), ids)
	}
	// stop ends the attempt: the parts not sent yet are dropped (GitHub has
	// none of them) and counted with part as not posted, unless the attempt
	// is to be repeated.
	stop := func(part []draft, keepPart bool, state, reason string, retry bool) {
		left := len(part)
		for _, q := range queue {
			drop(q)
			left += len(q)
		}
		if !keepPart {
			drop(part)
		}
		res.outcome.Reason = reason
		if retry {
			res.retry = true
			res.outcome.State = postgres.InlineOutcomePending
			return
		}
		res.outcome.NotPosted += left
		res.outcome.State = state
		if state == postgres.InlineOutcomeFailed && res.outcome.Posted+res.outcome.Already > 0 {
			res.outcome.State = postgres.InlineOutcomePartial
		}
	}
	for len(queue) > 0 {
		part := queue[0]
		queue = queue[1:]
		if len(part) == 0 {
			continue
		}
		if requests == maxReviewRequests {
			drop(part)
			res.outcome.NotPosted += len(part)
			res.outcome.Reason = InlineReasonReviewRejected
			continue
		}
		requests++
		comments := make([]github.ReviewCommentDraft, len(part))
		for i, d := range part {
			comments[i] = d.c
		}
		rv, err := c.CreateReview(ctx, j.Pin.Repository, j.Pin.Number, github.ReviewRequest{CommitID: j.Pin.HeadSHA, Event: github.ReviewEventComment,
			Body: reviewBody(len(part), batch), Comments: comments})
		if err == nil && rv.ID > 0 {
			p.recordReview(ctx, c, j, rv, part, res)
			continue
		}
		var e *github.Error
		errors.As(err, &e)
		status := 0
		if e != nil {
			status = e.Status
		}
		kind := github.KindOf(err)
		switch {
		case err == nil || kind == github.KindUnavailable || (kind == github.KindInvalid && (status == 0 || status >= 500)):
			// No answer, a server error or an answer that cannot be read: the
			// review may exist. Its rows stay; the next attempt (or a later
			// run) looks for the batch's review before sending anything.
			stop(part, true, postgres.InlineOutcomeFailed, InlineReasonOutcomeUnknown, !last)
			return
		case status == 422 || kind == github.KindTooLarge:
			// GitHub refused a comment of the review (a line not in its diff):
			// halves are sent on their own to keep the others.
			if len(part) == 1 {
				drop(part)
				res.outcome.NotPosted++
				res.outcome.Reason = InlineReasonReviewRejected
				continue
			}
			half := len(part) / 2
			queue = append([][]draft{part[:half], part[half:]}, queue...)
		default:
			// GitHub answered and made nothing: a refused token, a missing
			// permission, a vanished pull request, a rate limit.
			reason := kind
			if kind == github.KindForbidden {
				reason = p.forbiddenReason(ctx, c, j.Pin.Repository)
			}
			retry := kind == github.KindRateLimited && !last
			if retry && e != nil {
				res.after = e.RetryAfter
			}
			stop(part, false, postgres.InlineOutcomeFailed, reason, retry)
			return
		}
	}
}

// recordReview records a created review's rows: their comment IDs are read
// back by marker (when the listing fails the rows are still posted, without
// comment IDs).
func (p *Poster) recordReview(ctx context.Context, c *github.Client, j postgres.CommentJob, rv github.Review, part []draft, res *inlineResult) {
	posted := map[string]postgres.InlinePostedComment{}
	for _, d := range part {
		posted[d.rowID] = postgres.InlinePostedComment{}
	}
	if cs, err := c.ReviewComments(ctx, j.Pin.Repository, j.Pin.Number, rv.ID); err == nil {
		for _, rc := range cs {
			if m := inlineMarker.FindStringSubmatch(rc.Body); m != nil {
				if _, ok := posted[m[1]]; ok {
					posted[m[1]] = postgres.InlinePostedComment{CommentID: rc.ID, CommentURL: rc.HTMLURL}
				}
			}
		}
	}
	// The review exists: record it even if the caller went away.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := p.Store.FinishInlineComments(fctx, rv.ID, posted); err != nil {
		// The rows stay sending; the next attempt finds the review by marker.
		p.log().Warn("line comments not recorded", "run_id", j.RunID, "review_id", rv.ID)
	}
	for _, d := range part {
		res.onLines[d.findingID] = true
	}
	res.outcome.Posted += len(part)
	if strings.HasPrefix(rv.HTMLURL, "https://") {
		res.outcome.ReviewURL = rv.HTMLURL
	}
}

// adopt settles the sending rows of the pull request (this run's and other
// runs'), always before anything is planned or sent: a review of the platform
// account whose body has the batch marker posted them; of the rows no review
// holds, only those older than settleSending are dropped (their attempt is
// over), the younger ones stay so that nobody sends them again while their
// review may still be on its way. It reports whether anything was looked at.
func (p *Poster) adopt(ctx context.Context, c *github.Client, login string, j postgres.CommentJob, rows []postgres.InlineComment) (bool, error) {
	pending := map[string]bool{}
	for _, row := range rows {
		if row.State == postgres.InlineSending {
			pending[row.ID] = true
		}
	}
	if len(pending) == 0 {
		return false, nil
	}
	batches := map[string]bool{}
	for _, row := range rows {
		if pending[row.ID] {
			batches[row.BatchID] = true
		}
	}
	reviews, err := c.Reviews(ctx, j.Pin.Repository, j.Pin.Number)
	if err != nil {
		return false, err
	}
	for _, rv := range reviews {
		if rv.User == nil || !strings.EqualFold(rv.User.Login, login) || rv.ID < 1 {
			continue
		}
		mine := false
		for b := range batches {
			if strings.Contains(rv.Body, ReviewMarker(b)) {
				mine = true
			}
		}
		if !mine {
			continue
		}
		cs, err := c.ReviewComments(ctx, j.Pin.Repository, j.Pin.Number, rv.ID)
		if err != nil {
			return false, err
		}
		posted := map[string]postgres.InlinePostedComment{}
		for _, rc := range cs {
			if m := inlineMarker.FindStringSubmatch(rc.Body); m != nil && pending[m[1]] {
				posted[m[1]] = postgres.InlinePostedComment{CommentID: rc.ID, CommentURL: rc.HTMLURL}
				delete(pending, m[1])
			}
		}
		if len(posted) > 0 {
			if err := p.Store.FinishInlineComments(ctx, rv.ID, posted); err != nil {
				return false, err
			}
		}
	}
	var gone []string
	for id := range pending {
		gone = append(gone, id)
	}
	if len(gone) == 0 {
		return true, nil
	}
	_, err = p.Store.DropStaleInlineComments(ctx, gone, settleSending)
	return true, err
}

// forbiddenReason explains a refused review with the read-only permission
// check (decision A99) when it names a cause.
func (p *Poster) forbiddenReason(ctx context.Context, c *github.Client, repository string) string {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	check := c.CheckPermissions(cctx, repository)
	if capb := check.Capability(github.CapWritePullRequestComments); capb.State == github.StateMissing && capb.Reason != "" {
		return capb.Reason
	}
	return InlineReasonReviewForbidden
}

// reviewBody is the short text of a review: what it is and the batch marker.
func reviewBody(n int, batch string) string {
	return fmt.Sprintf(msg("review_body"), n) + "\n\n<sub>" + msg("review_footer") + "</sub>\n" + ReviewMarker(batch) + "\n"
}

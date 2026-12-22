package prcomment

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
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
// retry never sends it twice, and an occurrence of a finding (its
// fingerprint and ordinal) is commented once per pull request: a later run
// does not comment it again when its lines moved, nor when it disappeared and
// came back.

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
	// InlineReasonSentElsewhere: another run of the pull request is sending
	// the same occurrence now (it is not sent twice).
	InlineReasonSentElsewhere = "being_sent_elsewhere"
	// InlineReasonCommentUnavailable: the comment of the finding could not be
	// built from the report.
	InlineReasonCommentUnavailable = "comment_unavailable"
)

// maxReviewRequests bounds the review requests of one attempt: a review
// GitHub refuses (422) is split in halves to find the comment it refuses,
// and each half that succeeds is a review (and a notification) of its own,
// about log2 of the comments for one refused comment.
const maxReviewRequests = 10

// InlineWindow bounds the line comments of one job (reading the files,
// taking over earlier reviews, claiming and sending): what is left of the
// posting pass's 2 minutes stays for the result comment. A request cut off
// by it ends as an unknown outcome, settled by a later attempt.
const InlineWindow = 45 * time.Second

func (p *Poster) inlineWindow() time.Duration {
	if p.InlineWindow > 0 {
		return p.InlineWindow
	}
	return InlineWindow
}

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
	// ordinal is the occurrence of the fingerprint this item is claimed as.
	ordinal int
}

// inlineResult is what the line comments of one attempt came to.
type inlineResult struct {
	outcome postgres.InlineOutcome
	// onLines are the finding IDs with a line comment on the pull request:
	// matched to a posted row (by this run or an earlier one, where its lines
	// were then) or posted now.
	onLines map[string]bool
	// retry: the attempt should be repeated later (a rate limit, GitHub
	// unreachable, an outcome not known yet); after is GitHub's wait.
	retry bool
	after time.Duration
	// elsewhere and unavailable count the not-posted items another run is
	// sending and those whose comment could not be built.
	elsewhere, unavailable int
}

func (res *inlineResult) stop(state, reason string) *inlineResult {
	res.outcome.State, res.outcome.Reason = state, reason
	return res
}

// inline sends the run's line comments (or finds those an earlier attempt
// sent). last says this is the comment's last attempt: a passing failure
// then ends the line comments instead of asking for a retry. Every action
// item lands in exactly one count of the outcome (posted, already posted,
// outside the changes, over the limit, not posted), except when line
// comments are off.
func (p *Poster) inline(ctx context.Context, c *github.Client, login string, j postgres.CommentJob, src postgres.CommentPreview, r *report.Report, head string, last bool) *inlineResult {
	res := &inlineResult{outcome: postgres.InlineOutcome{Limit: src.InlineLimit}, onLines: map[string]bool{}}
	if src.InlineLimit <= 0 {
		return res.stop(postgres.InlineOutcomeOff, "")
	}
	// The line comments of one job get at most inlineWindow, so the result
	// comment that follows keeps the rest of the posting pass.
	ctx, cancelAll := context.WithTimeout(ctx, p.inlineWindow())
	defer cancelAll()
	items := report.LineCommentItems(*r)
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
	// The lines a comment may stand on: every line the diff shows, and of an
	// analysis by stages, whose scope is the change, the added ones only.
	ranges := github.DiffHunks
	if r.Analysis != nil {
		ranges = github.ChangedLines
	}
	lines := map[string][][2]int{}
	for _, f := range files {
		if f.Patch == nil || f.Status == domain.FileRemoved {
			continue
		}
		if l, ok := ranges(*f.Patch); ok {
			lines[f.Filename] = l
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

	// An occurrence is commented once per pull request. A fingerprint is a
	// group key, so the items of one fingerprint are paired with its rows
	// (same file and nearest lines first): a paired item was commented
	// already, wherever its lines are now; an item beyond the rows is a new
	// occurrence and gets the next ordinal.
	matched, nextOrdinal := matchOccurrences(items, rows)
	var todo []inlineItem
	unsettled := 0
	for i, f := range items {
		row, commented := matched[i]
		switch {
		case commented && row.State == postgres.InlinePosted && row.RunID == j.RunID:
			res.onLines[f.ID] = true
			res.outcome.Posted++
		case commented && row.State == postgres.InlinePosted:
			res.onLines[f.ID] = true
			res.outcome.Already++
		case commented:
			// Being sent (by this run's earlier attempt or another run) and
			// no review holds it yet: not on the lines until GitHub says so,
			// and not sent twice.
			res.outcome.NotPosted++
			if row.RunID == j.RunID {
				unsettled++
			} else {
				res.elsewhere++
			}
		default:
			it, ok := placeOnDiff(f, lines)
			if !ok {
				res.outcome.Outside++
				continue
			}
			nextOrdinal[f.Fingerprint]++
			it.ordinal = nextOrdinal[f.Fingerprint]
			todo = append(todo, it)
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
			res.outcome.NotPosted += len(todo)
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
		claims[i] = postgres.InlineClaim{Fingerprint: it.f.Fingerprint, Ordinal: it.ordinal, Path: it.path, LocationStart: it.locStart, LocationEnd: it.locEnd, StartLine: it.start, Line: it.line}
	}
	// A comment on a finding into which findings of other review scopes were
	// folded (report.MergedFinding) covers their occurrences too: each gets a
	// row of its own fingerprint (the next ordinal) on the comment's lines,
	// with its marker in the comment. When a later report lists such a
	// finding on its own, or shows the defect under it, that row pairs with
	// it and nothing is commented twice.
	type occurrence struct {
		fp      string
		ordinal int
	}
	covers := make([][]occurrence, len(todo))
	for i, it := range todo {
		for _, m := range it.f.MergedFindings {
			if !fingerprintForm.MatchString(m.Fingerprint) {
				continue
			}
			nextOrdinal[m.Fingerprint]++
			o := occurrence{m.Fingerprint, nextOrdinal[m.Fingerprint]}
			covers[i] = append(covers[i], o)
			claims = append(claims, postgres.InlineClaim{Fingerprint: o.fp, Ordinal: o.ordinal, Path: it.path, LocationStart: it.locStart, LocationEnd: it.locEnd, StartLine: it.start, Line: it.line})
		}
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
	byKey := map[occurrence]postgres.InlineComment{}
	for _, row := range claimed {
		byKey[occurrence{row.Fingerprint, row.Ordinal}] = row
	}
	// Another run claimed an occurrence of a fingerprint meanwhile: it may
	// have paired that fingerprint's items differently, so this attempt
	// sends none of the fingerprint (its own claims of it are released) and a
	// later attempt pairs them again with the rows as they are then.
	lost := map[string]bool{}
	for _, it := range todo {
		if _, ok := byKey[occurrence{it.f.Fingerprint, it.ordinal}]; !ok {
			lost[it.f.Fingerprint] = true
		}
	}
	var released []string
	origin := commentOrigin(p.PublicOrigin, src)
	var drafts []draft
	for i, it := range todo {
		row, ok := byKey[occurrence{it.f.Fingerprint, it.ordinal}]
		// A covered occurrence another run claimed meanwhile is that run's to
		// comment; this comment covers the ones it holds.
		var covered []string
		for _, o := range covers[i] {
			if c, ok := byKey[o]; ok {
				covered = append(covered, c.ID)
			}
		}
		if !ok || lost[it.f.Fingerprint] {
			if ok {
				released = append(released, row.ID)
			}
			released = append(released, covered...)
			res.outcome.NotPosted++
			res.elsewhere++
			continue
		}
		marker := InlineMarker(row.ID)
		for _, id := range covered {
			marker += "\n" + InlineMarker(id)
		}
		body, err := report.BuildReviewComment(report.ReviewCommentInput{Report: *r, FindingID: it.f.ID, Link: FindingLink(origin, j.ProjectID, j.RunID, it.f.ID),
			Marker: marker}, report.Korean)
		if err != nil {
			_ = p.Store.DropInlineComments(context.WithoutCancel(ctx), append([]string{row.ID}, covered...))
			res.outcome.NotPosted++
			res.unavailable++
			continue
		}
		d := draft{rowID: row.ID, covered: covered, findingID: it.f.ID, c: github.ReviewCommentDraft{Path: it.path, Body: body, Line: it.line, Side: github.SideRight}}
		if it.start < it.line {
			d.c.StartLine, d.c.StartSide = it.start, github.SideRight
		}
		drafts = append(drafts, d)
	}
	if len(released) > 0 {
		_ = p.Store.DropInlineComments(context.WithoutCancel(ctx), released)
	}
	p.send(ctx, c, j, batch, drafts, r.Analysis != nil, res, last)
	if res.outcome.State != "" {
		// send ended the attempt (a refusal, an unknown outcome, a retry).
		return res
	}
	return res.finish()
}

// matchOccurrences pairs, fingerprint by fingerprint, the identified action
// items with the rows recorded on the pull request: the pairs closest in
// place first (same file and overlapping lines, then same file and nearest
// lines, then another file), so the item that was actually commented keeps
// its row when an occurrence was added or moved. It returns the row of each
// paired item (by index) and, per fingerprint, the highest ordinal in use.
func matchOccurrences(items []report.Finding, rows []postgres.InlineComment) (map[int]postgres.InlineComment, map[string]int) {
	byFP := map[string][]postgres.InlineComment{}
	highest := map[string]int{}
	for _, row := range rows {
		byFP[row.Fingerprint] = append(byFP[row.Fingerprint], row)
		highest[row.Fingerprint] = max(highest[row.Fingerprint], row.Ordinal)
	}
	groups := map[string][]int{}
	var order []string
	for i, f := range items {
		if !identified(f) {
			continue
		}
		if _, ok := groups[f.Fingerprint]; !ok {
			order = append(order, f.Fingerprint)
		}
		groups[f.Fingerprint] = append(groups[f.Fingerprint], i)
	}
	matched := map[int]postgres.InlineComment{}
	type rowKey struct {
		fp      string
		ordinal int
	}
	usedRow := map[rowKey]bool{}
	type pair struct{ item, row, cost int }
	pairUp := func(items []report.Finding, candidates []int, recorded []postgres.InlineComment) {
		var pairs []pair
		for _, i := range candidates {
			for k, row := range recorded {
				pairs = append(pairs, pair{i, k, placeDistance(items[i], row)})
			}
		}
		slices.SortStableFunc(pairs, func(a, b pair) int { return cmp.Compare(a.cost, b.cost) })
		for _, pr := range pairs {
			key := rowKey{recorded[pr.row].Fingerprint, recorded[pr.row].Ordinal}
			if _, done := matched[pr.item]; done || usedRow[key] {
				continue
			}
			usedRow[key] = true
			matched[pr.item] = recorded[pr.row]
		}
	}
	for _, fp := range order {
		pairUp(items, groups[fp], byFP[fp])
	}
	// A finding into which the report folded findings of other review
	// scopes (report.MergedFinding) was commented already when a row of a
	// folded fingerprint is left over: an earlier run showed the defect
	// under that finding. Such rows pair after every item of their own
	// fingerprint, so they never take another item's row.
	for i, f := range items {
		if _, done := matched[i]; done || !identified(f) {
			continue
		}
		var recorded []postgres.InlineComment
		for _, m := range f.MergedFindings {
			for _, row := range byFP[m.Fingerprint] {
				if m.Fingerprint != "" && m.Fingerprint != f.Fingerprint && !usedRow[rowKey{row.Fingerprint, row.Ordinal}] {
					recorded = append(recorded, row)
				}
			}
		}
		pairUp(items, []int{i}, recorded)
	}
	return matched, highest
}

// placeDistance is how far the places an item may be commented on are from
// where a row recorded its finding: 0 for overlapping lines of the same file,
// the gap in lines for the same file, and more than any gap for another file
// or an item without a ranged location.
func placeDistance(f report.Finding, row postgres.InlineComment) int {
	const elsewhere = 1 << 30
	nearest := elsewhere + 1
	for _, loc := range commentPlaces(f) {
		switch {
		case loc.Path != row.Path:
			nearest = min(nearest, elsewhere)
		case loc.EndLine < row.LocationStart:
			nearest = min(nearest, row.LocationStart-loc.EndLine)
		case loc.StartLine > row.LocationEnd:
			nearest = min(nearest, loc.StartLine-row.LocationEnd)
		default:
			return 0
		}
	}
	return nearest
}

// commentPlaces are the places of a finding a line comment may stand on: its
// first ranged one, and every ranged one of a stage's problem, whose first
// place is often the line of a document it breaks.
func commentPlaces(f report.Finding) []report.Location {
	out := slices.DeleteFunc(slices.Clone(f.Locations), func(l report.Location) bool { return l.StartLine < 1 || l.EndLine < l.StartLine })
	if f.Problem == nil && len(out) > 1 {
		return out[:1]
	}
	return out
}

// identified reports a finding with an fp2 identity: without one a later run
// could not tell it was commented.
func identified(f report.Finding) bool {
	return f.FingerprintBasis != nil && fingerprintForm.MatchString(f.Fingerprint)
}

// finish names the outcome from the counts. The reason is the attempt's when
// it has one, else why items were not posted: their comment could not be
// built, or another run is sending them. Another run sending them is not a
// failure: alone it is "skipped", with comments of this pull request
// "partial".
func (res *inlineResult) finish() *inlineResult {
	o := &res.outcome
	if o.Reason == "" {
		switch {
		case res.unavailable > 0:
			o.Reason = InlineReasonCommentUnavailable
		case res.elsewhere > 0:
			o.Reason = InlineReasonSentElsewhere
		}
	}
	switch {
	case o.NotPosted == 0:
		o.State = postgres.InlineOutcomePosted
	case o.NotPosted == res.elsewhere && o.Posted+o.Already == 0:
		o.State = postgres.InlineOutcomeSkipped
	case o.Posted+o.Already > 0:
		o.State = postgres.InlineOutcomePartial
	default:
		o.State = postgres.InlineOutcomeFailed
	}
	return res
}

// storeTrouble ends an attempt the database failed before anything was
// sent: n findings were not commented.
func storeTrouble(res *inlineResult, n int, last bool) *inlineResult {
	res.outcome.NotPosted += n
	if !last {
		res.retry = true
		return res.stop(postgres.InlineOutcomePending, ReasonStore)
	}
	return res.stop(postgres.InlineOutcomeFailed, ReasonStore)
}

// placeOnDiff maps the first of a finding's places (commentPlaces) that lies
// on the lines a comment may stand on: the part of the place inside the first
// range it overlaps. ok is false when the finding has no fp2 identity, the
// file has no patch or no place touches a range. Paths are matched exactly: a
// report's locations are paths of the repository snapshot, as GitHub's file
// names are.
func placeOnDiff(f report.Finding, lines map[string][][2]int) (inlineItem, bool) {
	if !identified(f) {
		return inlineItem{}, false
	}
	for _, loc := range commentPlaces(f) {
		for _, h := range lines[loc.Path] {
			start, end := max(loc.StartLine, h[0]), min(loc.EndLine, h[1])
			if start <= end {
				return inlineItem{f: f, path: loc.Path, locStart: loc.StartLine, locEnd: loc.EndLine, start: start, line: end}, true
			}
		}
	}
	return inlineItem{}, false
}

var fingerprintForm = regexp.MustCompile(`^fp2:[0-9a-f]{64}$`)

// draft is one line comment of a review being sent and its row.
type draft struct {
	rowID, findingID string
	// covered are the rows of the folded findings' occurrences the comment
	// covers; they are posted and dropped with rowID.
	covered []string
	c       github.ReviewCommentDraft
}

// sendPart is a part of the drafts sent as one review; pair names the split
// it came from (-1 for the whole batch).
type sendPart struct {
	ds   []draft
	pair int
}

// send creates the review of drafts. A 422 splits the batch to find the
// comment GitHub refuses (at most maxReviewRequests reviews, halves in the
// order they were made); a refusal of the review itself ends it; an unknown
// outcome (no answer, a server error, a 2xx that cannot be read) keeps the
// rows for the next attempt, which looks for the review first. A 422 that
// says the endpoint is limited, or both halves of a split refused with no
// comment singled out and no review made yet, is a rate limit: GitHub is
// refusing the endpoint, not a line, so splitting stops (on the last attempt
// the split goes on, there being no later one).
func (p *Poster) send(ctx context.Context, c *github.Client, j postgres.CommentJob, batch string, drafts []draft, staged bool, res *inlineResult, last bool) {
	queue := []sendPart{{ds: drafts, pair: -1}}
	requests, made, pairs := 0, 0, 0
	refusedHalves := map[int]int{}
	drop := func(ds []draft) {
		var ids []string
		for _, d := range ds {
			ids = append(append(ids, d.rowID), d.covered...)
		}
		_ = p.Store.DropInlineComments(context.WithoutCancel(ctx), ids)
	}
	// stop ends the attempt: the parts not sent yet are dropped (GitHub has
	// none of them) and counted with part as not posted; keepPart keeps
	// part's rows (GitHub may have made its review).
	stop := func(part []draft, keepPart bool, state, reason string, retry bool) {
		left := len(part)
		for _, q := range queue {
			drop(q.ds)
			left += len(q.ds)
		}
		queue = nil
		if !keepPart {
			drop(part)
		}
		res.outcome.Reason = reason
		res.outcome.NotPosted += left
		if retry {
			res.retry = true
			res.outcome.State = postgres.InlineOutcomePending
			return
		}
		res.outcome.State = state
		if state == postgres.InlineOutcomeFailed && res.outcome.Posted+res.outcome.Already > 0 {
			res.outcome.State = postgres.InlineOutcomePartial
		}
	}
	for len(queue) > 0 {
		part := queue[0]
		queue = queue[1:]
		if len(part.ds) == 0 {
			continue
		}
		if requests == maxReviewRequests {
			drop(part.ds)
			res.outcome.NotPosted += len(part.ds)
			res.outcome.Reason = InlineReasonReviewRejected
			continue
		}
		requests++
		comments := make([]github.ReviewCommentDraft, len(part.ds))
		for i, d := range part.ds {
			comments[i] = d.c
		}
		rv, err := c.CreateReview(ctx, j.Pin.Repository, j.Pin.Number, github.ReviewRequest{CommitID: j.Pin.HeadSHA, Event: github.ReviewEventComment,
			Body: reviewBody(len(part.ds), batch, staged), Comments: comments})
		if err == nil && rv.ID > 0 {
			made++
			p.recordReview(ctx, c, j, rv, part.ds, res)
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
		case err == nil || kind == github.KindUnavailable || (kind == github.KindInvalid && (status == 0 || status >= 500 || (status >= 200 && status <= 299))):
			// No answer, a server error, or a 2xx CODEYE cannot read (no
			// usable review ID): the review may exist. Its rows stay; the next
			// attempt (or a later run) looks for the batch's review before
			// sending anything.
			stop(part.ds, true, postgres.InlineOutcomeFailed, InlineReasonOutcomeUnknown, !last)
			return
		case kind != github.KindRateLimited && (status == 422 || kind == github.KindTooLarge):
			// GitHub refused a comment of the review (a line not in its diff):
			// halves are sent on their own to keep the others.
			if len(part.ds) == 1 {
				drop(part.ds)
				res.outcome.NotPosted++
				res.outcome.Reason = InlineReasonReviewRejected
				continue
			}
			if part.pair >= 0 {
				refusedHalves[part.pair]++
				if refusedHalves[part.pair] == 2 && made == 0 && !last {
					// Both halves refused, nothing singled out, nothing made:
					// the endpoint, not a line, is refused.
					res.after = time.Minute
					stop(part.ds, false, postgres.InlineOutcomeFailed, github.KindRateLimited, true)
					return
				}
			}
			half := len(part.ds) / 2
			queue = append(queue, sendPart{ds: part.ds[:half], pair: pairs}, sendPart{ds: part.ds[half:], pair: pairs})
			pairs++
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
			stop(part.ds, false, postgres.InlineOutcomeFailed, reason, retry)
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
		for _, id := range d.covered {
			posted[id] = postgres.InlinePostedComment{}
		}
	}
	if cs, err := c.ReviewComments(ctx, j.Pin.Repository, j.Pin.Number, rv.ID); err == nil {
		for _, rc := range cs {
			for _, m := range inlineMarker.FindAllStringSubmatch(rc.Body, -1) {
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
			// A comment carries the marker of its row and of each folded
			// finding's row it covers.
			for _, m := range inlineMarker.FindAllStringSubmatch(rc.Body, -1) {
				if pending[m[1]] {
					posted[m[1]] = postgres.InlinePostedComment{CommentID: rc.ID, CommentURL: rc.HTMLURL}
					delete(pending, m[1])
				}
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
func reviewBody(n int, batch string, staged bool) string {
	body := "review_body"
	if staged {
		body = "staged." + body
	}
	return fmt.Sprintf(msg(body), n) + "\n\n<sub>" + msg("review_footer") + "</sub>\n" + ReviewMarker(batch) + "\n"
}

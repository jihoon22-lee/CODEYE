package review

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reviewanswer"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The direct review path (docs/REVIEW.md#직접-검토-세션, A185). With
// review_path direct, or auto on a node whose sessions can use the tools,
// the plan holds review sessions instead of the excerpt path's model roles:
// each session reads the snapshot through the platform's tools for up to
// SessionTime and submits what it finds. The analyzers, the environment
// discovery and the document inventory run as before.

// Bounds of one session.
const (
	SessionTime     = 40 * time.Minute
	SessionFollowup = 10 * time.Minute
	// sessionLinesPerExtra: one more plain session per this many lines of
	// shipped code beyond the first two sessions.
	sessionLinesPerExtra = 40000
	// sessionPlain is the plain sessions every direct plan holds.
	sessionPlain = 2
	// sessionAreaCount is the starting areas one message names.
	sessionAreaCount = 4
	// sessionAreaDepth is how many directory levels an area keeps.
	sessionAreaDepth = 2
)

// Task reasons of the direct path.
const (
	reasonReviewPathChanged = "review_path_changed"
	reasonSessionNotPlanned = "session_not_planned"
	reasonSessionNothing    = "session_no_result"
	limSessionTimeLimit     = "session_time_limit"
)

// SessionCaller is a Caller that can run the direct path's sessions. The
// review path is the one the attempt in scratch runs (the same answer for
// the whole attempt); OpenReviewSession opens one session of role under
// scratch. A Caller without it runs the excerpt path.
type SessionCaller interface {
	ReviewPath(scratch string) opencode.PathChoice
	OpenReviewSession(runner executor.Runner, scratch, snapshotDigest, role string, protected []string) (ReviewSession, error)
}

// ReviewSession is an open session (opencode.Session).
type ReviewSession interface {
	Send(context.Context, opencode.Message) opencode.Reply
	Close() executor.Cleanup
}

var _ ReviewSession = (*opencode.Session)(nil)

// pathChoice is the review path of the attempt j belongs to.
func (h Handler) pathChoice(j analysis.Job) (opencode.PathChoice, SessionCaller) {
	sc, ok := h.Caller.(SessionCaller)
	if !ok {
		return opencode.PathChoice{Setting: opencode.ReviewPathExcerpt, Path: opencode.ReviewPathExcerpt, Reason: opencode.PathConfigured}, nil
	}
	return sc.ReviewPath(j.Scratch), sc
}

// sessionPlan is one planned session: its kind and starting areas.
type sessionPlan struct {
	kind  string
	areas []string
}

// planSessions appends the direct path's session tasks to plan.
func (h Handler) planSessions(j analysis.Job, plan []analysis.TaskSpec) []analysis.TaskSpec {
	for i, p := range sessionLayout(j, h.secondary()) {
		title := "직접 코드 검토 " + record.SessionSlot(i)
		if p.kind == record.SessionKindDocuments {
			title = "문서와 코드 대조 " + record.SessionSlot(i)
		}
		plan = append(plan, analysis.TaskSpec{Key: record.TaskSessionPrefix + record.SessionSlot(i), Required: false, Title: title, Stage: domain.StageCodeReview})
	}
	return plan
}

// sessionLayout is the run's sessions: two plain sessions, one more for
// each full sessionLinesPerExtra lines of shipped code past the first
// sessionLinesPerExtra, and the document comparison
// when the snapshot has eligible documents, at most record.MaxSessions in
// all; none without eligible source. Each plain session starts at other
// areas: the directories of shipped code ranked by their lines, dealt out
// in turn. It reads the snapshot's files but runs nothing, and the same
// snapshot always gives the same layout (Plan and every session task
// compute it).
func sessionLayout(j analysis.Job, rule record.SecondaryRule) []sessionPlan {
	groups := codeGroupsFor(j.Snapshot.Manifest, j.Scope, rule, changedPaths(j), true)
	if groups.eligible == 0 {
		return nil
	}
	areas, total := shippedAreas(j, groups)
	docs := len(discovery.EligibleDocuments(j.Snapshot.Manifest, j.Scope)) > 0
	plain := sessionPlain + max(0, total-sessionLinesPerExtra)/sessionLinesPerExtra
	limit := record.MaxSessions
	if docs {
		limit--
	}
	plain = min(plain, limit)
	var out []sessionPlan
	for i := range plain {
		out = append(out, sessionPlan{kind: record.SessionKindCode, areas: dealAreas(areas, i, plain)})
	}
	if docs {
		out = append(out, sessionPlan{kind: record.SessionKindDocuments, areas: areas[:min(len(areas), sessionAreaCount)]})
	}
	return out
}

// dealAreas are the starting areas of plain session i of n: areas i, i+n,
// i+2n, …; when there are fewer areas than sessions, the list read from
// area i on, so two sessions still start apart where they can.
func dealAreas(areas []string, i, n int) []string {
	if len(areas) == 0 {
		return nil
	}
	var out []string
	if len(areas) > i {
		for k := i; k < len(areas) && len(out) < sessionAreaCount; k += n {
			out = append(out, areas[k])
		}
		return out
	}
	for k := range min(len(areas), sessionAreaCount) {
		out = append(out, areas[(i+k)%len(areas)])
	}
	return out
}

// shippedAreas ranks the areas of the eligible source by their lines of
// shipped code (not test, vendored, generated or secondary material) and
// returns them with the total. Without shipped code the areas of every
// eligible file count. A file that cannot be read counts nothing.
func shippedAreas(j analysis.Job, groups codeGroups) ([]string, int) {
	lines := map[string]int{}
	all := map[string]int{}
	root, err := os.OpenRoot(j.Snapshot.SnapshotDir)
	if err == nil {
		defer root.Close()
	}
	total := 0
	for _, k := range groups.order {
		for _, e := range groups.files[k] {
			a := sessionArea(e.Path)
			all[a]++
			if root == nil || record.PathClass(e.Path) != "" || groups.secondary[e.Path] != "" || record.SourceKind(e.Path) != "code" || *e.Size > maxFileBytes {
				continue
			}
			b, err := readVerified(root, e)
			if err != nil {
				continue
			}
			n := bytes.Count(b, []byte{'\n'})
			if len(b) > 0 && b[len(b)-1] != '\n' {
				n++
			}
			lines[a] += n
			total += n
		}
	}
	rank := lines
	if len(rank) == 0 {
		rank = all
	}
	out := make([]string, 0, len(rank))
	for a := range rank {
		out = append(out, a)
	}
	sort.Slice(out, func(x, y int) bool {
		if rank[out[x]] != rank[out[y]] {
			return rank[out[x]] > rank[out[y]]
		}
		return out[x] < out[y]
	})
	return out, total
}

// sessionArea is the directory of p cut to sessionAreaDepth levels ("."
// for a file at the root).
func sessionArea(p string) string {
	d := path.Dir(p)
	if d == "." {
		return d
	}
	segs := strings.Split(d, "/")
	return strings.Join(segs[:min(len(segs), sessionAreaDepth)], "/")
}

// sessionAttempt is one session of a task: its tool state, its replies and
// whether its first message failed at the provider before any output.
type sessionAttempt struct {
	state   *explore.Session
	replies []opencode.Reply
	steps   []string
	// sent is the bytes of each message's text.
	sent []int
	// earlier are the messages of the session a retry replaced.
	earlier      []opencode.Reply
	earlierSteps []string
	earlierSent  []int
	cleanup      executor.Cleanup
	// early: the first message ended for the provider and nothing came back
	// (no text, no token, no tool call).
	early bool
}

// sessionTask runs session slot.
func (s *roleStage) sessionTask(slot string) analysis.TaskResult {
	if s.h.Caller == nil {
		return result(domain.TaskUnsupported, "model_not_configured")
	}
	choice, sc := s.h.pathChoice(s.j)
	if sc == nil || !choice.Direct() {
		return result(domain.TaskFailed, reasonReviewPathChanged)
	}
	layout := sessionLayout(s.j, s.h.secondary())
	i := -1
	for k := range layout {
		if record.SessionSlot(k) == slot {
			i = k
		}
	}
	if i < 0 {
		return result(domain.TaskFailed, reasonSessionNotPlanned)
	}
	p := layout[i]
	name := reviewpack.TextReview
	if p.kind == record.SessionKindDocuments {
		name = reviewpack.TextReviewDocs
	}
	sel, err := reviewpack.ForReviewPath(reviewpack.ListDirect, name, reviewpack.TextWrapUp, reviewpack.TextTimeoutFollowup)
	if err != nil {
		return result(domain.TaskFailed, "review_instructions_invalid")
	}
	text, err1 := reviewpack.ReviewPathText(reviewpack.ListDirect, name)
	wrap, err2 := reviewpack.ReviewPathText(reviewpack.ListDirect, reviewpack.TextWrapUp)
	follow, err3 := reviewpack.ReviewPathText(reviewpack.ListDirect, reviewpack.TextTimeoutFollowup)
	msg, err4 := reviewpack.Fill(text, map[string]string{reviewpack.PlaceAreas: reviewpack.RenderAreas(p.areas)})
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return result(domain.TaskFailed, "review_instructions_invalid")
	}
	s.pack = sel
	areas := p.areas
	if areas == nil {
		areas = []string{}
	}
	profile := explore.Profile{}.Resolved()
	s.rec = record.Record{Schema: record.SchemaVersionSession, Pack: record.PackRef{ID: sel.ID, Version: sel.Version}, Snapshot: s.j.Snapshot.Digest,
		RunID: s.j.RunID, AttemptID: s.j.AttemptID, Stage: record.StageSession, Outcome: record.OutcomeAccepted, Upstream: []record.Upstream{},
		Evidence: []record.Excerpt{}, Observations: []record.ObservationRef{}, Limitations: []string{record.LimDirectReviewNotShown}, Calls: []record.Call{},
		Session: &record.Session{Key: slot, Kind: p.kind, ReviewPath: record.PathRef{Setting: choice.Setting, Path: choice.Path, Reason: choice.Reason},
			Areas: areas, Limits: record.SessionLimits{TimeSeconds: int(SessionTime / time.Second), WrapUpPercent: explore.WrapUpPercent,
				ToolCalls: profile.ToolCalls, Bytes: profile.Bytes, FollowupSeconds: int(SessionFollowup / time.Second)},
			Findings: []record.SessionFinding{}, Candidates: []record.SessionCandidate{}}}
	src := s.newExploreSource()
	dir := filepath.Join(s.j.Scratch, "review.session."+slot)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.endSession(nil, record.SessionFailed, "review_input_unavailable")
	}
	run := s.runSession(sc, src, filepath.Join(dir, "first"), msg, wrap, follow, record.StepFirst, record.StepFollowup)
	if run.early && run.state != nil {
		// The first session's state is done with: its findings file is
		// closed before a new session starts.
		if err := run.state.Close(); err != nil {
			run.cleanup = executor.CleanupUncertain
		}
		run.state = nil
	}
	if run.early && s.ctx.Err() == nil && run.cleanup == executor.CleanupConfirmed {
		// The first message failed at the provider before anything came
		// back: one more try in a new session. A provider the attempt
		// already holds as failing (A136) ends the retry at once.
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionRetried)
		s.rec.Session.Retried = true
		retry := s.runSession(sc, src, filepath.Join(dir, "retry"), msg, wrap, follow, record.StepRetry, record.StepRetryFollowup)
		// The record keeps both sessions' messages; the outcome is the
		// new session's.
		retry.earlier, retry.earlierSteps, retry.earlierSent = run.replies, run.steps, run.sent
		run = retry
	}
	return s.concludeSession(run, src)
}

// runSession opens one session, sends its first message and, after a time
// limit, the follow-up; it closes the session and its tool state.
func (s *roleStage) runSession(sc SessionCaller, src *exploreSource, dir, msg, wrap, follow, first, followup string) sessionAttempt {
	out := sessionAttempt{cleanup: executor.CleanupConfirmed}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out
	}
	state, err := explore.NewSession(explore.Profile{Timeout: SessionTime, WrapUpNote: wrap, Dir: dir, OfferSubmit: true})
	if err != nil {
		return out
	}
	out.state = state
	sess, err := sc.OpenReviewSession(s.runner, s.j.Scratch, s.j.Snapshot.Digest, opencode.SessionRoleReview, []string{s.j.Snapshot.SnapshotDir})
	if err != nil {
		out.replies = append(out.replies, opencode.Reply{Reason: "review_input_unavailable", Cleanup: executor.CleanupNotStarted})
		out.steps, out.sent = append(out.steps, first), append(out.sent, 0)
		return out
	}
	reply := sess.Send(s.ctx, opencode.Message{Text: msg, Explore: src, Tools: state, Timeout: SessionTime})
	out.replies, out.steps, out.sent = append(out.replies, reply), append(out.steps, first), append(out.sent, len(msg))
	out.early = opencode.ProviderReason(reply.Reason) && reply.Text == "" && reply.Usage == nil && state.Summary().Counts.Calls == 0
	if limitReached(reply.Reason) && reply.Cleanup != executor.CleanupUncertain && s.ctx.Err() == nil {
		state.WrapUpNow()
		f := sess.Send(s.ctx, opencode.Message{Text: follow, Explore: src, Tools: state, Timeout: SessionFollowup})
		out.replies, out.steps, out.sent = append(out.replies, f), append(out.steps, followup), append(out.sent, len(follow))
	}
	for _, r := range out.replies {
		if r.Cleanup == executor.CleanupUncertain {
			out.cleanup = executor.CleanupUncertain
		}
	}
	if c := sess.Close(); c == executor.CleanupUncertain {
		out.cleanup = c
	}
	return out
}

// concludeSession decides the session's outcome from its replies and its
// tool state, never from the model's words, and writes the record.
func (s *roleStage) concludeSession(run sessionAttempt, src *exploreSource) analysis.TaskResult {
	sess := s.rec.Session
	var tokens record.Usage
	counted := false
	replies, steps, sent := append(slices.Clone(run.earlier), run.replies...), append(slices.Clone(run.earlierSteps), run.steps...), append(slices.Clone(run.earlierSent), run.sent...)
	for i, r := range replies {
		s.rec.Limitations = noteVersion(s.rec.Limitations, r)
		call := record.Call{Role: record.StageSession, Model: r.Model, Effort: r.Effort, Version: r.Version, PackID: s.pack.ID, PackVersion: s.pack.Version,
			PackDigest: s.pack.Digest, PackFiles: s.pack.Files, RequestDigest: r.RequestDigest, Usage: usage(r.Usage), Attempt: len(s.rec.Calls) + 1,
			Outcome: callAccepted, OutputErrors: []string{}, SessionStep: steps[i]}
		if r.RequestDigest != "" {
			call.RequestBytes = sent[i]
		}
		if r.Reason != "" {
			call.Outcome = r.Reason
			if !record.ValidCode(call.Outcome) {
				call.Outcome = "model_unavailable"
			}
		}
		noteProvider(&call, r)
		if r.Cleanup == executor.CleanupNotStarted && r.RequestDigest == "" {
			call.Version, call.Usage = "", nil
		}
		s.rec.Calls = append(s.rec.Calls, call)
		if r.Usage != nil {
			tokens.Input += r.Usage.Input
			tokens.Output += r.Usage.Output
			counted = true
		}
	}
	if counted {
		sess.Tokens = &tokens
	}
	sess.Followup = slices.ContainsFunc(run.steps, func(st string) bool { return st == record.StepFollowup || st == record.StepRetryFollowup })
	var findings []explore.Finding
	var cov explore.Coverage
	if run.state != nil {
		sum := run.state.Summary()
		c := sum.Counts
		sess.Tools = record.SessionTools{Calls: c.Calls, Reads: c.Reads, Searches: c.Searches, Lists: c.Lists, Submissions: c.Submissions, Unknown: c.Unknown,
			Served: c.Served, Refused: c.Refused, OverBudget: c.OverBudget, Bytes: c.Bytes, FilesRead: len(sum.Served), WrapUpCall: sum.WrapUpCall,
			Exhausted: sum.Exhausted, LogCut: sum.LogCut, Digest: sum.Digest}
		if sum.LogCut {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionLogCut)
		}
		if sum.Exhausted {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionToolBudget)
		}
		findings, cov = run.state.Findings(), run.state.Coverage()
		if err := run.state.Close(); err != nil {
			run.cleanup = executor.CleanupUncertain
		}
	}
	for _, f := range findings {
		sess.Findings = append(sess.Findings, record.SessionFinding{ID: f.ID, Title: f.Title, Claim: f.Claim, Reason: f.Reason, Category: f.Category,
			Severity: f.Severity, Locations: checkedLocations(cov, f.Locations), Message: f.Message, Call: f.Call})
	}
	var art *analysis.ArtifactFile
	if run.state != nil && sess.Tools.Calls > 0 {
		if a, sum, err := s.writeToolLog(run.state); err == nil {
			art, sess.Tools.LogSHA256 = &a, sum
		}
	}
	outcome, reason := sessionOutcome(s.ctx, run, len(findings))
	if outcome == record.SessionCompleted || outcome == record.SessionTimeLimit {
		if outcome == record.SessionTimeLimit {
			s.rec.Limitations = addLim(s.rec.Limitations, limSessionTimeLimit)
		}
		s.sessionCandidates(run, src, cov)
	}
	return s.endSession(art, outcome, reason)
}

// sessionOutcome is the session's outcome from structured facts: the
// replies' reasons and cleanup, the attempt's context and the accepted
// submissions.
func sessionOutcome(ctx context.Context, run sessionAttempt, findings int) (string, string) {
	switch {
	case run.cleanup == executor.CleanupUncertain:
		return record.SessionRecoveryRequired, "recovery_required"
	case ctx.Err() != nil:
		return record.SessionCancelled, "cancelled"
	case len(run.replies) == 0:
		return record.SessionFailed, "review_input_unavailable"
	}
	first := run.replies[0]
	switch {
	case first.Reason == "":
		return record.SessionCompleted, ""
	case limitReached(first.Reason):
		if len(run.replies) > 1 && run.replies[1].Reason == "" || findings > 0 {
			return record.SessionTimeLimit, ""
		}
		if len(run.replies) > 1 {
			return record.SessionFailed, failureCode(run.replies[1].Reason, reasonSessionNothing)
		}
		return record.SessionFailed, first.Reason
	case first.Reason == "cancelled":
		return record.SessionCancelled, "cancelled"
	}
	return record.SessionFailed, failureCode(first.Reason, "model_unavailable")
}

// limitReached reports a first message the platform ended at a session
// limit: its time (model_timeout) or its tool budget past the grace
// (exploration_budget_exceeded). Both get the follow-up and count as the
// time_limit outcome: what was submitted stays, the follow-up may submit
// the rest.
func limitReached(reason string) bool {
	return reason == "model_timeout" || reason == opencode.ReasonExplorationBudget
}

func failureCode(reason, fallback string) string {
	if reason == "" || !record.ValidCode(reason) {
		return fallback
	}
	return reason
}

// checkedLocations are a finding's locations with the platform's checks
// against what the session's tools served.
func checkedLocations(cov explore.Coverage, locs []explore.Location) []record.SessionLocation {
	out := make([]record.SessionLocation, 0, len(locs))
	for _, l := range locs {
		c := explore.CheckCitation(cov, l.Path, l.StartLine, l.EndLine)
		out = append(out, record.SessionLocation{Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine, Overlaps: c.Overlaps, Contained: c.Contained, SearchHit: c.SearchHit})
	}
	return out
}

// sessionCandidates makes the candidates of an accepted session: its
// accepted submissions, the same title and locations once; for a session
// that submitted nothing, the numbered items of its last answer with a
// path:line citation that resolves in the snapshot. Every other item is
// only counted.
func (s *roleStage) sessionCandidates(run sessionAttempt, src *exploreSource, cov explore.Coverage) {
	sess := s.rec.Session
	last := ""
	for _, r := range run.replies {
		if r.Reason == "" && r.Text != "" {
			last = r.Text
		}
	}
	items := reviewanswer.SplitItems(last).Items
	sess.FinalTextItems = len(items)
	if len(sess.Findings) > 0 {
		sess.FinalTextUnsubmitted = len(items)
		byID := map[string]int{}
		for _, f := range sess.Findings {
			id := record.SessionCandidateID(f.Title, f.Locations)
			if k, ok := byID[id]; ok {
				sess.Candidates[k].Findings = append(sess.Candidates[k].Findings, f.ID)
				continue
			}
			byID[id] = len(sess.Candidates)
			sess.Candidates = append(sess.Candidates, record.SessionCandidate{ID: id, Origin: record.OriginSession, Findings: []string{f.ID}, Title: f.Title,
				Claim: f.Claim, Reason: f.Reason, Category: f.Category, Severity: f.Severity, Locations: f.Locations, State: record.ReviewStateUnreviewed})
		}
		return
	}
	seen := map[string]bool{}
	for _, it := range items {
		c, ok := finalTextCandidate(it, src, cov)
		if !ok || seen[c.ID] || len(sess.Candidates) >= record.MaxSessionCandidates {
			sess.FinalTextUnsubmitted++
			continue
		}
		seen[c.ID] = true
		sess.Candidates = append(sess.Candidates, c)
	}
	if len(sess.Candidates) > 0 {
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionFinalText)
	}
}

// finalTextCandidate is the candidate of one numbered item: its title
// (bounded, one line) and its text, with the item's path:line citations
// that name a file the session's tools may read (as written or, when one
// snapshot path ends with it, by that ending) and lines within it.
func finalTextCandidate(it reviewanswer.Item, src *exploreSource, cov explore.Coverage) (record.SessionCandidate, bool) {
	title := strings.Join(strings.Fields(it.Title), " ")
	claim := strings.TrimSpace(it.Claim)
	if claim == "" {
		claim = strings.TrimSpace(it.Text)
	}
	if !record.SafeText(title) || len(title) > record.MaxSessionTitle || !record.SafeText(claim) || len(claim) > record.MaxSessionProse {
		return record.SessionCandidate{}, false
	}
	var files []string
	for _, f := range src.Files() {
		files = append(files, f.Path)
	}
	var locs []record.SessionLocation
	for _, c := range it.Citations {
		p, suffix := c.Path, false
		if !slices.Contains(files, p) {
			m, res, _ := reviewanswer.ResolveSuffix(p, files)
			if res != reviewanswer.SuffixOne {
				continue
			}
			p, suffix = m, true
		}
		end := c.Start
		if c.HasEnd {
			end = c.End
		}
		lines, refused, err := src.Lines(p)
		if err != nil || refused != "" || c.Start < 1 || end < c.Start || end > len(lines) {
			continue
		}
		chk := explore.CheckCitation(cov, p, c.Start, end)
		locs = append(locs, record.SessionLocation{Path: p, StartLine: c.Start, EndLine: end, Overlaps: chk.Overlaps, Contained: chk.Contained,
			SearchHit: chk.SearchHit, ResolvedBySuffix: suffix})
		if len(locs) == record.MaxSessionLocations {
			break
		}
	}
	if len(locs) == 0 {
		return record.SessionCandidate{}, false
	}
	return record.SessionCandidate{ID: record.SessionCandidateID(title, locs), Origin: record.OriginSessionFinal, Title: title, Claim: claim,
		Locations: locs, State: record.ReviewStateUnreviewed}, true
}

// writeToolLog writes the session's tool log artifact and returns it with
// the SHA-256 of its bytes.
func (s *roleStage) writeToolLog(state *explore.Session) (analysis.ArtifactFile, string, error) {
	b, err := state.Artifact()
	if err != nil {
		return analysis.ArtifactFile{}, "", err
	}
	p := filepath.Join(s.j.Scratch, "review.session."+s.rec.Session.Key+".tools.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return analysis.ArtifactFile{}, "", err
	}
	return analysis.ArtifactFile{Path: p, Role: "other", MediaType: explore.SessionLogMediaType}, domain.Digest(b), nil
}

// endSession writes the session record and returns the task's result:
// succeeded for a completed or time-limited session, otherwise the
// session's own failure, cancellation or recovery.
func (s *roleStage) endSession(log *analysis.ArtifactFile, outcome, reason string) analysis.TaskResult {
	sess := s.rec.Session
	sess.Outcome, sess.Reason = outcome, reason
	res := analysis.TaskResult{Status: domain.TaskSucceeded}
	switch outcome {
	case record.SessionCompleted, record.SessionTimeLimit:
	case record.SessionCancelled:
		res = result(domain.TaskCancelled, "cancelled")
	default:
		res = result(domain.TaskFailed, reason)
	}
	if res.Status != domain.TaskSucceeded {
		s.rec.Outcome, s.rec.FailureReason = record.OutcomeFailed, reason
		sess.Candidates = []record.SessionCandidate{}
		for i := range s.rec.Calls {
			if s.rec.Calls[i].Outcome == callAccepted {
				s.rec.Calls[i].Outcome = callDiscarded
			}
		}
	}
	s.rec.Limitations = s.screenLimitation(s.rec.Limitations)
	if log != nil {
		res.Artifacts = append(res.Artifacts, *log)
	}
	b, err := record.Marshal(s.rec, expectStage(s.j, record.StageSession))
	if err == nil {
		p := filepath.Join(s.j.Scratch, "review.session."+sess.Key+".json")
		if err = os.WriteFile(p, bytes.TrimSpace(b), 0o600); err == nil {
			res.Artifacts = append(res.Artifacts, analysis.ArtifactFile{Path: p, Role: "other", MediaType: MediaType})
		} else {
			err = recordWriteError{err}
		}
	}
	switch {
	case err == nil:
		res.Limitations = addLim(res.Limitations, s.rec.PublicLimitations()...)
	case res.Status != domain.TaskSucceeded:
		res.Limitations = addLim(res.Limitations, "review_record_invalid")
	case errors.As(err, new(recordWriteError)):
		return result(domain.TaskFailed, "review_record_failed")
	default:
		return result(domain.TaskFailed, "review_record_invalid")
	}
	return res
}

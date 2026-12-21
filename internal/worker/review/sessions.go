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
// review_path direct, or auto (the default) on a node whose sessions can use
// the tools and outside a pull request's run,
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
	// SessionRestarts bounds how often the first message is sent again in
	// a new OpenCode session after the step limit cut it, and
	// sessionRestartMin is the least of SessionTime that must be left for a
	// restart (docs/REVIEW.md#직접-검토-세션, A190).
	SessionRestarts   = record.SessionRestarts
	sessionRestartMin = 5 * time.Minute
)

// Task reasons of the direct path.
const (
	reasonReviewPathChanged = "review_path_changed"
	reasonSessionNotPlanned = "session_not_planned"
	reasonSessionNothing    = "session_no_result"
	// reasonSessionNoToolUse: the session's tools never served a line of
	// code (codeLinesServed): no read was served and no search showed a line.
	reasonSessionNoToolUse = "session_no_tool_use"
	// reasonPathNoSession: the direct path was chosen, but the snapshot held
	// nothing a session could read, so the excerpt path's roles ran.
	reasonPathNoSession = "review_path_no_session"
	limSessionTimeLimit = "session_time_limit"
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

// pathChoice is the review path of the attempt j belongs to: the caller's
// choice for the node (opencode.DirectReviewChoice) and, under auto, the
// excerpt path for a pull request's run (opencode.PathChoice.ForRun).
func (h Handler) pathChoice(j analysis.Job) (opencode.PathChoice, SessionCaller) {
	sc, ok := h.Caller.(SessionCaller)
	if !ok {
		return opencode.PathChoice{Setting: opencode.ReviewPathExcerpt, Path: opencode.ReviewPathExcerpt, Reason: opencode.ReasonPathConfigured}, nil
	}
	return sc.ReviewPath(j.Scratch).ForRun(j.PullRequest != nil), sc
}

// sessionPlan is one planned session: its kind and starting areas.
type sessionPlan struct {
	kind  string
	areas []string
}

// sessionLayoutDoc is the run's planned sessions and how many plain
// sessions the shipped lines wanted (record.Session.PlainWanted).
type sessionLayoutDoc struct {
	sessions    []sessionPlan
	plainWanted int
	plain       int
}

// planSessions appends the direct path's session tasks to plan; ok is false
// when there is nothing a session could read (no eligible source and no
// eligible document), and the caller plans as the excerpt path does.
func (h Handler) planSessions(ctx context.Context, j analysis.Job, plan []analysis.TaskSpec) ([]analysis.TaskSpec, bool, error) {
	layout, err := sessionLayout(ctx, j, h.secondary())
	if err != nil || len(layout.sessions) == 0 {
		return plan, false, err
	}
	for i, p := range layout.sessions {
		title := "직접 코드 검토 " + record.SessionSlot(i)
		if p.kind == record.SessionKindDocuments {
			title = "문서와 코드 대조 " + record.SessionSlot(i)
		}
		plan = append(plan, analysis.TaskSpec{Key: record.TaskSessionPrefix + record.SessionSlot(i), Required: false, Title: title, Stage: domain.StageCodeReview})
	}
	// The recheck slots wait for every session (schedule.go); a slot past
	// the run's candidates ends with nothing to do.
	for i := range record.MaxRecheckSlots {
		plan = append(plan, analysis.TaskSpec{Key: record.TaskRecheckPrefix + record.RecheckSlot(i), Required: false, Title: "후보 다시 확인 " + record.RecheckSlot(i), Stage: domain.StageCodeReview})
	}
	// The static analysis results the report shows first are rechecked in
	// slots of their own after the candidates' (static_recheck.go), unless
	// the configuration turns that off.
	if choice, _ := h.pathChoice(j); choice.RecheckStatic {
		for i := range record.MaxRecheckSlots {
			slot := record.StaticRecheckSlot(i)
			plan = append(plan, analysis.TaskSpec{Key: record.TaskRecheckPrefix + slot, Required: false, Title: "정적 분석 결과 다시 확인 " + slot, Stage: domain.StageCodeReview})
		}
	}
	return plan, true, nil
}

// sessionLayout is the run's sessions: two plain sessions, one more for
// each full sessionLinesPerExtra lines of shipped code past the first
// sessionLinesPerExtra, and the document comparison when the snapshot has
// eligible documents (or Java API documents), at most record.MaxSessions in
// all. Each plain session starts at other areas: the directories of shipped
// code ranked by their lines, dealt out in turn. No more than two plain
// sessions get the same areas: when the areas cut to sessionAreaDepth levels
// are fewer than the sessions, the areas go deeper (up to
// sessionAreaMaxDepth), and when twice their number is still fewer, fewer
// plain sessions are planned. Without
// eligible source only the document comparison is planned, and without
// either nothing. It reads the snapshot's files but runs nothing, and the
// same snapshot always gives the same layout (Plan and every session task
// compute it).
func sessionLayout(ctx context.Context, j analysis.Job, rule record.SecondaryRule) (sessionLayoutDoc, error) {
	var out sessionLayoutDoc
	docs := len(discovery.EligibleDocuments(j.Snapshot.Manifest, j.Scope)) > 0
	if !docs {
		var err error
		if docs, err = discovery.HasJavaAPIDocuments(ctx, j.Snapshot, j.Scope, j.PullRequest); err != nil {
			return out, err
		}
	}
	groups := codeGroupsFor(j.Snapshot.Manifest, j.Scope, rule, changedPaths(j), true)
	var areas []string
	if groups.eligible > 0 {
		limit := record.MaxSessions
		if docs {
			limit--
		}
		counted := countedLines(j, groups)
		total := 0
		for _, n := range counted {
			total += n
		}
		out.plainWanted = min(sessionPlain+max(0, total-sessionLinesPerExtra)/sessionLinesPerExtra, limit)
		areas = distinctAreas(groups, counted, out.plainWanted)
		// No more than two plain sessions start at the same areas.
		out.plain = min(out.plainWanted, 2*len(areas))
		for i := range out.plain {
			out.sessions = append(out.sessions, sessionPlan{kind: record.SessionKindCode, areas: dealAreas(areas, i, out.plain)})
		}
	}
	if docs {
		out.sessions = append(out.sessions, sessionPlan{kind: record.SessionKindDocuments, areas: areas[:min(len(areas), sessionAreaCount)]})
	}
	return out, nil
}

// dealAreas are the starting areas of plain session i of n: areas i, i+n,
// i+2n, … when there are at least n areas, so no two sessions share one;
// otherwise (n at most twice the areas) the areas from i mod their number
// on, so sessions i and i+len(areas) alone start at the same areas.
func dealAreas(areas []string, i, n int) []string {
	var out []string
	if len(areas) >= n {
		for k := i; k < len(areas) && len(out) < sessionAreaCount; k += n {
			out = append(out, areas[k])
		}
		return out
	}
	for m := range min(len(areas), sessionAreaCount) {
		out = append(out, areas[(i+m)%len(areas)])
	}
	return out
}

// sessionAreaMaxDepth bounds how deep areas go to find distinct ones.
const sessionAreaMaxDepth = 6

// distinctAreas ranks the areas of the eligible source by their lines of
// shipped code (without shipped code, by their files), with the areas cut
// to the shallowest depth from sessionAreaDepth on that gives want of them,
// else the deepest's. An area the record could not hold (not a path, or
// credential-shaped) is left out.
func distinctAreas(groups codeGroups, counted map[string]int, want int) []string {
	var best []string
	for depth := sessionAreaDepth; depth <= sessionAreaMaxDepth; depth++ {
		rank, all := areaLines(groups, counted, depth)
		if len(rank) == 0 {
			rank = all
		}
		out := make([]string, 0, len(rank))
		for a := range rank {
			if record.ValidSessionArea(a) {
				out = append(out, a)
			}
		}
		sort.Slice(out, func(x, y int) bool {
			if rank[out[x]] != rank[out[y]] {
				return rank[out[x]] > rank[out[y]]
			}
			return out[x] < out[y]
		})
		if len(out) > len(best) {
			best = out
		}
		if len(best) >= want {
			break
		}
	}
	return best
}

// countedLines are the lines of each eligible file of shipped code (not
// test, vendored, generated or secondary material), read once for every
// depth the areas try. A file that cannot be read is left out.
func countedLines(j analysis.Job, groups codeGroups) map[string]int {
	out := map[string]int{}
	root, err := os.OpenRoot(j.Snapshot.SnapshotDir)
	if err != nil {
		return out
	}
	defer root.Close()
	for _, k := range groups.order {
		for _, e := range groups.files[k] {
			if record.PathClass(e.Path) != "" || groups.secondary[e.Path] != "" || record.SourceKind(e.Path) != "code" || *e.Size > maxFileBytes {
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
			out[e.Path] = n
		}
	}
	return out
}

// areaLines counts the shipped lines of each area at depth (counted), and
// each area's eligible files.
func areaLines(groups codeGroups, counted map[string]int, depth int) (lines, all map[string]int) {
	lines, all = map[string]int{}, map[string]int{}
	for _, k := range groups.order {
		for _, e := range groups.files[k] {
			a := sessionArea(e.Path, depth)
			all[a]++
			if n, ok := counted[e.Path]; ok {
				lines[a] += n
			}
		}
	}
	return lines, all
}

// codeLinesServed is the lines of code a session's tools served: the lines
// of its reads' served ranges and the lines its searches showed. A call the
// server refused, a listing and a search without a hit serve none; a session
// (or a recheck's answering session) that served none never read code.
func codeLinesServed(cov explore.Coverage) int {
	n := 0
	for _, f := range cov.Served {
		for _, r := range f.Ranges {
			n += r.End - r.Start + 1
		}
	}
	for _, f := range cov.Hits {
		n += len(f.Lines)
	}
	return n
}

// sessionArea is the directory of p cut to depth levels ("." for a file at
// the root).
func sessionArea(p string, depth int) string {
	d := path.Dir(p)
	if d == "." {
		return d
	}
	segs := strings.Split(d, "/")
	return strings.Join(segs[:min(len(segs), depth)], "/")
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
	// lead is the index in replies of the last first-message reply (the
	// first message or its last restart); a follow-up comes after it.
	lead int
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
	layout, err := sessionLayout(s.ctx, s.j, s.h.secondary())
	switch {
	case err != nil && s.ctx.Err() != nil:
		return result(domain.TaskCancelled, "cancelled")
	case err != nil:
		return result(domain.TaskFailed, "review_input_unavailable")
	}
	i := -1
	for k := range layout.sessions {
		if record.SessionSlot(k) == slot {
			i = k
		}
	}
	if i < 0 {
		return result(domain.TaskFailed, reasonSessionNotPlanned)
	}
	p := layout.sessions[i]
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
			Findings: []record.SessionFinding{}, Candidates: []record.SessionCandidate{}, PlainWanted: layout.plainWanted, PlainPlanned: layout.plain}}
	if layout.plain < layout.plainWanted {
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionAreasFewer)
	}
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
	began := s.now()
	reply := s.sessionReply(sess.Send(s.ctx, opencode.Message{Text: msg, Explore: src, Tools: state, Timeout: SessionTime}))
	out.replies, out.steps, out.sent = append(out.replies, reply), append(out.steps, first), append(out.sent, len(msg))
	// Only a transient failure is tried again: an authentication failure or
	// a model the provider does not serve fails the same way in a new
	// session.
	out.early = opencode.ProviderReason(reply.Reason) && opencode.TransientFailure(reply) && reply.Text == "" && reply.Usage == nil && state.Summary().Counts.Calls == 0
	// A first message the step limit cut, or the provider stopped at its
	// output cap (A196), is sent again in a new OpenCode session with what
	// is left of SessionTime; the tool state (accepted submissions, served
	// ranges, tool budget, wrap-up clock, tool log) continues. Only a call
	// that ran is restarted, never one the attempt's hold kept from being
	// sent.
	for restarts := 0; restarts < SessionRestarts && (stepCutRan(reply) || capStopRan(reply)) && s.ctx.Err() == nil; restarts++ {
		left := SessionTime - s.now().Sub(began)
		if left < sessionRestartMin {
			break
		}
		if sess.Close() == executor.CleanupUncertain {
			out.cleanup, out.lead = executor.CleanupUncertain, len(out.replies)-1
			return out
		}
		next, err := sc.OpenReviewSession(s.runner, s.j.Scratch, s.j.Snapshot.Digest, opencode.SessionRoleReview, []string{s.j.Snapshot.SnapshotDir})
		if err != nil {
			reply = opencode.Reply{Reason: "review_input_unavailable", Cleanup: executor.CleanupNotStarted}
			out.replies, out.steps, out.sent = append(out.replies, reply), append(out.steps, record.StepRestart), append(out.sent, 0)
			out.lead = len(out.replies) - 1
			return out
		}
		sess = next
		reply = s.sessionReply(sess.Send(s.ctx, opencode.Message{Text: msg, Explore: src, Tools: state, Timeout: left}))
		out.replies, out.steps, out.sent = append(out.replies, reply), append(out.steps, record.StepRestart), append(out.sent, len(msg))
	}
	out.lead = len(out.replies) - 1
	if sessionLimit(reply) && reply.Cleanup != executor.CleanupUncertain && s.ctx.Err() == nil {
		state.WrapUpNow()
		f := s.sessionReply(sess.Send(s.ctx, opencode.Message{Text: follow, Explore: src, Tools: state, Timeout: SessionFollowup}))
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
		s.noteStopped(r)
		s.rec.Limitations = noteVersion(s.rec.Limitations, r)
		call := record.Call{Role: record.StageSession, Model: r.Model, Effort: r.Effort, OutputCap: outputCapReached(r), Version: r.Version, PackID: s.pack.ID, PackVersion: s.pack.Version,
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
	sess.Restarts = 0
	for _, st := range steps {
		if st == record.StepRestart {
			sess.Restarts++
		}
	}
	if slices.ContainsFunc(replies, func(r opencode.Reply) bool { return r.Reason == opencode.ReasonStepTimeout }) {
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionStepCut)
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
	var sum explore.SessionSummary
	if run.state != nil {
		sum = run.state.Summary()
	}
	outcome, reason := sessionOutcome(s.ctx, run, len(findings), sum, cov)
	if outcome == record.SessionCompleted || outcome == record.SessionTimeLimit {
		if outcome == record.SessionTimeLimit {
			s.rec.Limitations = addLim(s.rec.Limitations, limSessionTimeLimit)
		}
		s.sessionCandidates(run, src, cov)
	}
	return s.endSession(art, outcome, reason)
}

// sessionOutcome is the session's outcome from structured facts: the
// replies' reasons and cleanup, the attempt's context, the session's tool
// summary and coverage and the accepted submissions. A session whose source
// reads failed fails with that reason, and one whose tools served no line of
// code fails with reasonSessionNoToolUse, whatever its answer said.
func sessionOutcome(ctx context.Context, run sessionAttempt, findings int, sum explore.SessionSummary, cov explore.Coverage) (string, string) {
	switch {
	case run.cleanup == executor.CleanupUncertain:
		return record.SessionRecoveryRequired, "recovery_required"
	case ctx.Err() != nil:
		return record.SessionCancelled, "cancelled"
	case len(run.replies) == 0:
		return record.SessionFailed, "review_input_unavailable"
	}
	first := run.replies[run.lead]
	var follow *opencode.Reply
	if run.lead+1 < len(run.replies) {
		follow = &run.replies[run.lead+1]
	}
	// A first message the attempt's step-limit hold kept from being sent
	// fails with its own reason, as one held for the provider does. A
	// restart follows a first message the step limit cut: whatever ends the
	// restart, the session reached a limit, and what was submitted before
	// stays.
	restarted := run.lead > 0 && run.lead < len(run.steps) && run.steps[run.lead] == record.StepRestart
	limited := sessionLimit(first) || restarted && !answeredMessage(first)
	reached := answeredMessage(first) || limited
	switch {
	case first.Reason == "cancelled":
		return record.SessionCancelled, "cancelled"
	case reached && (sum.SourceFailed || slices.ContainsFunc(run.replies, func(r opencode.Reply) bool { return r.Reason == opencode.ReasonExplorationSourceFailed })):
		return record.SessionFailed, opencode.ReasonExplorationSourceFailed
	case slices.ContainsFunc(run.replies, func(r opencode.Reply) bool { return r.Reason == "policy_blocked" }):
		// The session is one conversation: a message that requested a tool
		// outside the platform's (first, restart or follow-up) fails it, and
		// no submission becomes a candidate, those of the blocked message
		// included, as when the first message is blocked (A197).
		return record.SessionFailed, "policy_blocked"
	case reached && codeLinesServed(cov) == 0:
		return record.SessionFailed, reasonSessionNoToolUse
	}
	switch {
	case answeredMessage(first):
		return record.SessionCompleted, ""
	case limited:
		if follow != nil && answeredMessage(*follow) || findings > 0 {
			return record.SessionTimeLimit, ""
		}
		if follow != nil {
			return record.SessionFailed, failureCode(follow.Reason, reasonSessionNothing)
		}
		return record.SessionFailed, failureCode(first.Reason, "model_unavailable")
	}
	return record.SessionFailed, failureCode(first.Reason, "model_unavailable")
}

// limitReached reports a first message the platform ended at a session
// limit: its time (model_timeout), its tool budget past the grace
// (exploration_budget_exceeded) or the step limit (model_step_timeout). All
// get the follow-up and count as the time_limit outcome: what was submitted
// stays, the follow-up may submit the rest.
func limitReached(reason string) bool {
	return reason == "model_timeout" || reason == opencode.ReasonExplorationBudget || reason == opencode.ReasonStepTimeout
}

// answeredMessage reports a session message that ended by itself: with an
// answer, or with an empty one (model_answer_empty, also a text that was
// only reasoning). A session's result is what it submitted through the
// tool, so an empty last text does not fail it (A190); the call keeps its
// outcome.
func answeredMessage(r opencode.Reply) bool {
	return r.Reason == "" || r.Reason == opencode.ReasonAnswerEmpty
}

// noteStopped keeps the process of a message the call ended at a limit it
// applies (opencode.Reply.Stopped).
func (s *roleStage) noteStopped(r opencode.Reply) {
	if r.Stopped.PID != 0 {
		s.stopped = append(s.stopped, r.Stopped)
	}
}

// sessionLimit reports a first message of a direct review session that
// ended at a limit: a session limit (limitReached) the call reached itself,
// or the provider's output cap (A196), which a direct session handles as
// it handles the step limit. The recheck reads limitReached alone: there a
// message stopped at the cap fails its run, which is tried again.
func sessionLimit(r opencode.Reply) bool {
	return limitReached(r.Reason) && !r.StepEarlier || r.Reason == opencode.ReasonStepOutputCap
}

// stepCutRan reports a call the step limit cut whose process ran and was
// confirmed cleaned up.
func stepCutRan(r opencode.Reply) bool {
	return r.Reason == opencode.ReasonStepTimeout && !r.StepEarlier && r.Cleanup == executor.CleanupConfirmed
}

// now is the stage's clock.
func (s *roleStage) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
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
			sess.Candidates = append(sess.Candidates, record.SessionCandidate{ID: id, Origin: record.OriginSession, Findings: []string{f.ID}, State: record.ReviewStateUnreviewed})
		}
		return
	}
	seen, want := map[string]bool{}, expectStage(s.j, record.StageSession)
	for _, it := range items {
		c, ok := finalTextCandidate(it, src, cov)
		// An item the record would refuse is counted, not kept.
		if !ok || record.CheckFinalTextCandidate(c, want) != nil || seen[c.ID] || len(sess.Candidates) >= record.MaxSessionCandidates {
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
// snapshot path ends with it, by that ending), lines within it, and that
// the session's own tools back (record.SessionLocation.Valid: the lines
// overlap a read or hold a search hit of the session).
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
		if !chk.Overlaps && !chk.SearchHit {
			continue
		}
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
	if res.Status == domain.TaskSucceeded {
		// A completed or time-limited session accounts for every message the
		// platform ended at a limit: its record lists each as a call with
		// the reason it ended, and what was submitted stays (A185, A195).
		res.StoppedAtLimit = slices.Clone(s.stopped)
	}
	if log != nil {
		res.Artifacts = append(res.Artifacts, *log)
	}
	b, err := s.marshalSession()
	if err == nil {
		p := filepath.Join(s.j.Scratch, "review.session."+sess.Key+".json")
		if err = os.WriteFile(p, bytes.TrimSpace(b), 0o600); err == nil {
			res.Artifacts = append(res.Artifacts, analysis.ArtifactFile{Path: p, Role: "other", MediaType: MediaType})
		} else {
			err = recordWriteError{err}
		}
	}
	// A record refused for good names the part that refused it, never the
	// validator's message.
	switch {
	case err == nil:
		res.Limitations = addLim(res.Limitations, s.rec.PublicLimitations()...)
	case errors.As(err, new(recordWriteError)) && res.Status != domain.TaskSucceeded:
		res.Limitations = addLim(res.Limitations, "review_record_invalid")
	case errors.As(err, new(recordWriteError)):
		return result(domain.TaskFailed, "review_record_failed")
	case res.Status != domain.TaskSucceeded:
		res.Limitations = addLim(res.Limitations, "review_record_invalid", record.PartLimitation(record.BlockedPart(err)))
	default:
		res = result(domain.TaskFailed, "review_record_invalid")
		res.Limitations = []string{record.PartLimitation(record.BlockedPart(err))}
	}
	return res
}

// marshalSession encodes the session record. A record that is valid but
// would not fit record.MaxBytes is not lost: the findings' claims and
// reasons and the final-text candidates' claims are cut to
// record.SessionCutText (Session.TextsCut), and while it still does not
// fit the last findings and candidates are left out
// (Session.FindingsDropped); titles, severities and locations of the rest
// stay, and the record names the cut (record.LimSessionTextsCut).
func (s *roleStage) marshalSession() ([]byte, error) {
	want := expectStage(s.j, record.StageSession)
	b, err := record.Marshal(s.rec, want)
	if err == nil || record.Validate(s.rec, want) != nil {
		return b, err
	}
	sess := s.rec.Session
	sess.TextsCut = true
	s.rec.Limitations = addLim(s.rec.Limitations, record.LimSessionTextsCut)
	for i := range sess.Findings {
		f := &sess.Findings[i]
		f.Claim, f.Reason = cutSessionText(f.Claim), cutSessionText(f.Reason)
	}
	for i := range sess.Candidates {
		if c := &sess.Candidates[i]; c.Origin == record.OriginSessionFinal {
			c.Claim = cutSessionText(c.Claim)
			if c.Reason != "" {
				c.Reason = cutSessionText(c.Reason)
			}
		}
	}
	for {
		if b, err = record.Marshal(s.rec, want); err == nil {
			return b, nil
		}
		switch {
		case len(sess.Findings) > 0:
			last := sess.Findings[len(sess.Findings)-1].ID
			sess.Findings = sess.Findings[:len(sess.Findings)-1]
			sess.FindingsDropped++
			kept := sess.Candidates[:0]
			for _, c := range sess.Candidates {
				c.Findings = slices.DeleteFunc(c.Findings, func(id string) bool { return id == last })
				if c.Origin != record.OriginSession || len(c.Findings) > 0 {
					kept = append(kept, c)
				}
			}
			sess.Candidates = kept
		case len(sess.Candidates) > 0:
			sess.Candidates = sess.Candidates[:len(sess.Candidates)-1]
			sess.FindingsDropped++
		default:
			return nil, err
		}
	}
}

// cutSessionText keeps the first record.SessionCutText bytes of a claim or
// reason on a rune boundary.
func cutSessionText(t string) string {
	c, cut := clipUTF8(strings.TrimSpace(t), record.SessionCutText)
	if !cut {
		return t
	}
	if strings.TrimSpace(c) == "" {
		return "…"
	}
	return c + "…"
}

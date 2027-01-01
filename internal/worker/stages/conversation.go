package stages

import (
	"context"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// Model holds the conversations of an attempt, which its scratch directory
// names.
type Model interface {
	// ToolSessions says why the attempt's model cannot use the platform's
	// tools in a conversation: "" when it can.
	ToolSessions(scratch string) (reason, rule string)
	OpenStageSession(runner executor.Runner, scratch string, protected []string) (Session, error)
}

// Session is one conversation (*opencode.Session).
type Session interface {
	Send(ctx context.Context, m opencode.Message) opencode.Reply
	Close() executor.Cleanup
}

const (
	// maxMessages is a conversation's first message and two that ask it to
	// go on.
	maxMessages = 3
	// servedBytes is what the tools of one conversation hand out, recordsBytes
	// what it may read back of its own records beyond that.
	servedBytes  = 20 << 20
	recordsBytes = 4 << 20
	// maxPictures is how many pictures one conversation is shown. Each of
	// its requests holds every picture before it again, and a server that
	// refuses one with too many refuses the rest of the conversation.
	maxPictures = 8
	// shortestMessage is the time a message needs to be worth sending.
	shortestMessage = 30 * time.Second
	// spaceMargin is how long a space outlives the conversation's limit: it
	// is closed when the conversation ends, and this only bounds a failure.
	spaceMargin = 10 * time.Minute
	// serviceTool starts the names the model sees.
	serviceTool = executor.ToolServer + "_"
)

// talk is one conversation to hold.
type talk struct {
	role, key    string
	targets      map[string]guide.Entry
	terms        map[string]usageDocument
	observations []stagedoc.Trial
	citations    *documentReader
	number       int
	stage        *guide.Stage
	share        guide.Share
	book         *guide.Book
	review       *refutation
	// gaps lists what the records leave open for this conversation.
	gaps func() []guide.Gap
	// unseen lists the screens it used and kept no picture of, unanswered what
	// the last analysis left and no record answers for.
	unseen     func() []string
	unanswered func() []guide.Entry
	// prompt writes the first message for the tools it is offered.
	prompt func(tools []string, minutes int) (string, error)
	source explore.Source
	mask   func(string) string
	// commands is whether the conversation gets an isolated space.
	commands bool
	packages bool
	// database is whether the stage's PostgreSQL goes on from one
	// conversation to the next.
	database bool
	evidence *evidence
	spaces   Spaces
	model    Model
	scratch  string
	protect  []string
	limit    time.Duration
	deadline time.Time
	hold     time.Duration
	// once: a conversation before this one waited for the provider in vain,
	// so this one does not wait again until it is answered.
	once bool
	// pictures is how many pictures it is shown.
	pictures int
	taskID   string
	epoch    int64
}

// talked is how a conversation went.
type talked struct {
	undo   func() error
	record stagedoc.Conversation
	turn   guide.Turn
	// stop is a code no later conversation can do anything about: the space
	// that cannot be opened, the provider that refuses the key.
	stop string
	// failed is the code of a provider that did not answer.
	failed string
	// answered: the model answered at least once, however the conversation
	// ended.
	answered bool
	// pictures is how many it was shown.
	pictures int
	// hid: it was shown a line without the secret the line holds.
	hid bool
	// uncertain: a cleanup was not confirmed.
	uncertain bool
	// untested: the OpenCode that answered is a release CODEYE was not
	// exercised with.
	untested bool
	// spent is time that did not count: the wait for the provider.
	spent time.Duration
	// stopped are the processes that were ended at a limit of the
	// conversation's own (A195).
	stopped []executor.ProcessIdentity
	// broken is a failure of the platform itself.
	broken error
}

// run holds one conversation and returns once its session, its tools and
// its space are closed.
func (t talk) run(ctx context.Context, runner executor.Runner) (out talked) {
	begun := time.Now()
	out.record = stagedoc.Conversation{Role: t.role, WorkKey: t.key, Number: t.number, StartedAt: begun.UTC(), Share: shareIDs(t.share), Tools: map[string]stagedoc.Calls{}}
	out.turn.Share = t.share
	hand := t.book.Hand(t.share)
	out.undo = hand.Discard
	files := stagetools.NewReadSet(t.source)
	m := &meter{limit: servedBytes, pictures: t.pictures, now: time.Now}
	finish := func(code string) {
		out.pictures, out.hid = m.seen(), files.Hid()
		out.record.EndedAt = time.Now().UTC()
		out.turn.Records, out.turn.Runs = hand.Count(), hand.Runs()
		out.record.Records = out.turn.Records
		if code != "" {
			c := conditionOf(code)
			out.record.Ended, out.turn.Cut, out.turn.Unblock = code, c.Reason, c.Unblock
		}
	}
	end := begun.Add(t.limit)
	if t.deadline.Before(end) {
		end = t.deadline
	}

	m.deadline = end
	pen := newPen(t.stage, hand, t.gaps, t.mask, m.left)
	pen.unanswered = t.unanswered
	judges := t.role == "usage" || t.role == "verdict" || t.role == "referee"
	if judges || t.role == "trace" || t.role == "counterexample" {
		files.TrackLines = true
		if t.role == "usage" {
			pen.usage = newDocumentReader(t.role, t.source)
			pen.terms = t.terms
			pen.read = pen.usage.seen
		} else {
			pen.read = newReviewEvidence(nil)
		}
		pen.direct = true
	}
	if judges {
		pen.referee = t.role == "referee"
		pen.subjects = map[string]guide.Entry{}
		pen.causes = map[string]stagedoc.Cause{}
		pen.observations = t.observations
		if t.taskID == stagedoc.JudgmentTask && t.role == "verdict" {
			pen.requests = map[string]string{}
		}
		for _, items := range t.share {
			for _, e := range items {
				pen.subjects[e.Str("id")] = e
			}
		}
		defer func() {
			if t.role != "verdict" || out.record.Discarded || out.record.Finish == nil {
				return
			}
			for _, id := range out.record.Share {
				if stage := pen.requests[id]; stage != "" {
					out.record.NeedsTrial = append(out.record.NeedsTrial, id)
					if executionStage(stage) {
						if out.record.TrialStages == nil {
							out.record.TrialStages = map[string]string{}
						}
						out.record.TrialStages[id] = stage
					}
				}
				if k, ok := pen.causes[id]; ok {
					out.record.Causes = append(out.record.Causes, k)
				}
			}
		}()
	}
	if t.citations != nil {
		files.TrackLines = true
		pen.citations = t.citations
		pen.read = t.citations.seen
	}
	if t.review != nil {
		files.TrackLines = true
		pen.review = newReviewEvidence(t.review.problem)
		if t.role == "verify" {
			pen.review.promiseLocation = t.review.promiseLocation
			_, pen.review.differed = trialResults(t.review.problem, t.observations)
			pen.rules = &documentReader{role: t.role, view: t.source, seen: pen.review}
		}
		pen.read = pen.review
	}
	m.over = func() bool { return pen.finished() != nil }
	var sets []stagetools.Toolset
	switch t.role {
	case "writer", "editor":
		pen.annotation = &editorialSheet{chief: t.role == "editor", share: t.share, mask: t.mask}
	case stagedoc.ByEffect, stagedoc.ByRemedy:
		pen.annotation = &equivalenceSheet{ids: shareIDs(t.share)}
	}
	if sheet := pen.annotation; sheet != nil {
		pen.open, pen.unanswered = sheet.gaps, nil
		defer func() {
			if out.uncertain || out.broken != nil {
				return
			}
			sheet.save(&out.record)
			out.turn.Records = out.record.Records
		}()
	} else {
		sets = append(sets, metered{Toolset: files, meter: m, review: pen.read})
	}
	if t.commands {
		s, err := t.spaces.Open(ctx, runner, space.Stage{ID: t.stage.ID, Packages: t.packages, KeepDatabase: t.database, Timeout: time.Until(end) + t.hold + spaceMargin, TaskID: t.taskID, AttemptEpoch: t.epoch})
		if err != nil {
			out.stop = space.RefusalCode(err)
			if out.stop == "" {
				out.broken, out.stop = err, ReasonWorkspace
			}
			finish(out.stop)
			return out
		}
		defer func() {
			r := s.Close()
			if r.Cleanup == executor.CleanupUncertain {
				out.uncertain = true
			}
			if r.Status == executor.StatusCancelled || r.Status == executor.StatusTimedOut {
				out.stopped = append(out.stopped, r.Process)
			}
		}()
		offers := s.Offers()
		if offers.Programs.Valid() {
			out.record.Programs = offers.Programs
		}
		if offers.Browser {
			pen.unseen = t.unseen
		}
		if t.targets != nil {
			trials := &trialLog{scope: t.targets, problems: func() []guide.Entry { return t.book.Lists()[listProblems] }, hand: hand, evidence: t.evidence, stage: t.stage.ID, mask: t.mask}
			defer func() {
				if !out.record.Discarded && !out.uncertain && out.broken == nil {
					trials.mu.Lock()
					out.record.Trials = trials.records
					trials.mu.Unlock()
				}
			}()
			pen.trials = trials
			sets = append(sets, metered{Toolset: trials, meter: m})
		}
		sets = append(sets, metered{Toolset: stagetools.NewCommandSet(watched{s, t.evidence}), meter: m, review: pen.review})
	}
	sets = append(sets, metered{Toolset: pen, meter: m, recording: true})
	var names []string
	for _, set := range sets {
		for _, d := range set.Definitions() {
			names = append(names, serviceTool+d.Name)
		}
	}
	server, err := stagetools.Serve(ctx, sets...)
	if err != nil {
		out.broken = err
		finish(opencode.ReasonExplorationUnavailable)
		return out
	}
	defer func() {
		for _, c := range server.Close() {
			n := out.record.Tools[c.Tool]
			n.Count++
			if c.Refusal != "" {
				n.Refused++
			}
			out.record.Tools[c.Tool] = n
		}
	}()
	text, err := t.prompt(names, max(int(time.Until(end).Minutes()), 1))
	if err != nil {
		out.broken = err
		finish("input_limit")
		return out
	}
	session, err := t.model.OpenStageSession(runner, t.scratch, t.protect)
	if err != nil {
		out.broken = err
		finish(opencode.ReasonConfigurationUnusable)
		return out
	}
	defer func() {
		if session.Close() == executor.CleanupUncertain {
			out.uncertain = true
		}
	}()

	waited := false
	code := ReasonUnfinished
	for out.record.Messages < maxMessages {
		left := time.Until(end)
		if left < shortestMessage && out.record.Messages > 0 || left <= 0 {
			code = ReasonTimeout
			break
		}
		reply := session.Send(ctx, opencode.Message{Text: text, Server: server, ServerBytes: servedBytes + recordsBytes, Finished: pen.done,
			Timeout: min(left, opencode.MaxSessionMessageTimeout)})
		out.record.Messages++
		out.note(reply)
		out.answered = out.answered || reply.Reason == "" || reply.StepDone || hand.Count() > 0
		if reply.Cleanup == executor.CleanupUncertain || reply.Reason == "recovery_required" {
			out.uncertain = true
			code = "recovery_required"
			break
		}
		if reply.Reason == "policy_blocked" {
			// The conversation asked for something outside the platform's
			// tools: none of it is used, and it is not asked again (A197).
			if err := hand.Discard(); err != nil {
				out.broken = err
			}
			out.record.Discarded = true
			code = "policy_blocked"
			break
		}
		if p := pen.last(); p != nil {
			out.turn.Finish = p
			out.record.Finish = &stagedoc.Finish{Status: p.Status, Reason: p.Reason, Unblock: p.Unblock}
			code = ""
			break
		}
		if ctx.Err() != nil {
			code = "cancelled"
			break
		}
		if opencode.ProviderReason(reply.Reason) {
			code = reply.Reason
			if modelGone(reply.Reason) {
				out.stop = reply.Reason
				break
			}
			hold := t.hold
			if requestRefused(reply) {
				// The server is there: it is asked once more, at once.
				code, hold = ReasonRequestRefused, 0
			}
			if waited || t.once && !out.answered || time.Now().Add(hold+shortestMessage).After(t.deadline) || !wait(ctx, hold) {
				out.failed = code
				break
			}
			waited = true
			if hold > 0 {
				// The wait is the provider's, not the conversation's: it gets
				// the time back, within the analysis's own limit.
				out.spent += hold
				if end = end.Add(hold); t.deadline.Before(end) {
					end = t.deadline
				}
				m.extend(end)
			}
			if hand.Count() > 0 || out.record.Steps > 0 {
				text = goOnText
			}
			// The message that was not answered is not counted against the
			// follow-ups.
			out.record.Messages--
			continue
		}
		if reply.Reason == opencode.ReasonSessionLost && out.record.Messages > 1 {
			// Nothing was sent: the message before it named no session. How
			// that one ended is why the conversation ended.
			out.record.Messages--
			break
		}
		code = ended(reply.Reason)
		if !goesOn(reply.Reason) {
			// A late catalog can now serve the next message of this session.
			// Spend only an ordinary follow-up, without reopening the session
			// or retrying a missing tool server.
			if reply.Reason != opencode.ReasonExplorationUnavailable || out.record.Messages != 1 ||
				reply.SessionID == "" || !reply.StepDone || reply.Cleanup != executor.CleanupConfirmed || time.Until(end) < shortestMessage {
				break
			}
			if listed, _ := server.ToolActivity(); listed.IsZero() {
				break
			}
		}
		text = goOnText
	}
	finish(code)
	return out
}

// browsed reports whether the conversation used the app in the browser.
func (o *talked) browsed() bool {
	c := o.record.Tools[stagetools.ToolBrowser]
	return c.Count > c.Refused
}

// note adds what a reply says of its call to the conversation's record.
func (o *talked) note(r opencode.Reply) {
	if r.Model != "" {
		o.record.Model = r.Model
	}
	if r.Effort != "" {
		o.record.Effort = r.Effort
	}
	o.untested = o.untested || opencode.VersionUntested(r.Version)
	o.record.Steps += r.Steps
	if r.Stopped.PID != 0 {
		o.stopped = append(o.stopped, r.Stopped)
	}
	if u := r.Usage; u != nil {
		if o.record.Usage == nil {
			o.record.Usage = &stagedoc.Usage{}
		}
		o.record.Usage.Input += u.Input
		o.record.Usage.Output += u.Output
		o.record.Usage.CacheRead += u.Cache.Read
		o.record.Usage.CacheWrite += u.Cache.Write
	}
}

// ended is the code a conversation without a finish ends with when its last
// message ended with reason.
func ended(reason string) string {
	switch reason {
	case "", opencode.ReasonAnswerEmpty:
		return ReasonUnfinished
	case "model_timeout":
		return ReasonTimeout
	}
	return reason
}

// goesOn reports a message after which the same session takes another one:
// the model stopped by itself or was stopped, and nothing says that the next
// message cannot be answered.
func goesOn(reason string) bool {
	switch reason {
	case opencode.ReasonExplorationUnavailable, opencode.ReasonSessionLost, opencode.ReasonSessionClosed, opencode.ReasonSessionUnsupported, opencode.ReasonSessionVersionChanged,
		opencode.ReasonNotConfigured, opencode.ReasonConfigurationUnusable, "invalid_review_input", "cancelled":
		return false
	}
	return true
}

func shareIDs(s guide.Share) []string {
	var out []string
	for _, list := range sharedLists(s) {
		for _, e := range s[list] {
			out = append(out, e.Str("id"))
		}
	}
	return out
}

func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

package review

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reviewanswer"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The recheck of the direct path's candidates (docs/REVIEW.md#후보-다시-확인,
// A186). After every session of the run has ended, slot k (review.recheck.rNNN)
// takes the k-th candidate of the run in severity order, then plan order,
// then ID, and examines it in up to two independent runs. A run asks a call
// without tools for neutral questions about the claim, has a new session
// answer them with the platform's read, search and list tools, and in the
// same session compares the answers with the claim. The platform reads the
// conclusion line and the citations of the comparison and decides the run's
// and the candidate's outcome from them (record.CombineRecheck).

// Bounds of the recheck.
const (
	RecheckQuestionTime = 10 * time.Minute
	// RecheckAnswerTime bounds the answers and the comparison together.
	RecheckAnswerTime = 15 * time.Minute
	// RecheckFollowupTime bounds each follow-up (the questions' format, the
	// comparison after a step that hit its limit, the limit and the parse
	// follow-ups).
	RecheckFollowupTime = 10 * time.Minute
	// RecheckWallTime bounds the whole recheck phase of an attempt: a slot
	// that starts later is not run.
	RecheckWallTime = 4 * time.Hour
	// recheckMinCompare is the least time the comparison gets of what the
	// answers left.
	recheckMinCompare = time.Minute
	// recheckStartFile records when the attempt's first recheck started.
	recheckStartFile = "review.recheck.start"
)

// Task reasons of the recheck.
const (
	reasonRecheckRunFailed   = "recheck_run_failed"
	reasonRecheckNoQuestions = "recheck_no_questions"
	reasonRecheckUnparsed    = "recheck_answer_unparsed"
)

// recheckItem is one target of the run with what the recheck sends of it:
// a candidate (title, claim, locations) or, on a static slot, a static
// analysis result (tool, rule, message and place; id is its observation).
type recheckItem struct {
	id, task, digest, severity string
	title, claim               string
	locations                  []reviewpack.Location
	tool, rule, message, path  string
	line                       int
	order                      int
}

// sortRecheckItems orders targets by severity, then plan order, then ID.
func sortRecheckItems(items []recheckItem) {
	sort.SliceStable(items, func(a, b int) bool {
		if ra, rb := rankOf(items[a].severity), rankOf(items[b].severity); ra != rb {
			return ra < rb
		}
		if items[a].order != items[b].order {
			return items[a].order < items[b].order
		}
		return items[a].id < items[b].id
	})
}

var severityRank = map[string]int{"high": 0, "medium": 1, "low": 2}

func rankOf(sev string) int {
	if r, ok := severityRank[sev]; ok {
		return r
	}
	return len(severityRank)
}

// recheckItems reads the records of the run's planned sessions and returns
// the distinct candidates of the accepted ones in recheck order, with the
// upstream entry of every planned session.
func (s *roleStage) recheckItems() ([]recheckItem, []record.Upstream, error) {
	// The schedule holds the plan's session tasks; only a run without one
	// (sequential execution) computes the layout again, which reads the
	// snapshot's files.
	sessions, ok := plannedSessions(s.ctx)
	if !ok {
		layout, err := sessionLayout(s.ctx, s.j, s.h.secondary())
		if err != nil {
			return nil, nil, err
		}
		sessions = len(layout.sessions)
	}
	var items []recheckItem
	ups := []record.Upstream{}
	seen := map[string]bool{}
	for i := range sessions {
		slot := record.SessionSlot(i)
		task := record.TaskSessionPrefix + slot
		u := record.Upstream{Source: task}
		b, err := readBounded(filepath.Join(s.j.Scratch, "review.session."+slot+".json"), record.MaxBytes)
		if err != nil {
			u.State, u.Reason = record.UpstreamUnavailable, reasonRecordMissing
			ups = append(ups, u)
			continue
		}
		r, err := record.Decode(b, expectStage(s.j, record.StageSession))
		switch {
		case err != nil:
			u.State, u.Reason = record.UpstreamUnavailable, reasonRecordInvalid
		case !r.Accepted():
			u.State, u.Reason = record.UpstreamFailed, r.FailureReason
		default:
			u.State, u.SHA256 = record.UpstreamAccepted, digestOf(b)
		}
		ups = append(ups, u)
		if u.State != record.UpstreamAccepted {
			continue
		}
		for _, c := range r.Session.Candidates {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			it := recheckItem{id: c.ID, task: task, digest: u.SHA256, order: len(items)}
			title, claim, reason, sev, locs := c.Title, c.Claim, c.Reason, c.Severity, c.Locations
			if f := r.Session.CandidateFinding(c); f != nil {
				title, claim, reason, sev, locs = f.Title, f.Claim, f.Reason, f.Severity, f.Locations
			}
			it.title, it.severity = title, sev
			it.claim = strings.TrimSpace(claim)
			if reason = strings.TrimSpace(reason); reason != "" {
				it.claim += "\n" + reason
			}
			for _, l := range locs {
				it.locations = append(it.locations, reviewpack.Location{Path: l.Path, Start: l.StartLine, End: l.EndLine})
			}
			items = append(items, it)
		}
	}
	sortRecheckItems(items)
	return items, ups, nil
}

// recheckTexts are the filled texts of one item; answers is the answers
// text before the questions fill it.
type recheckTexts struct {
	questions, questionsFix, answers, answersLimit, compare, limit, parse string
}

// recheckMessages fills the texts of list (reviewpack.ListRecheck for a
// candidate, ListRecheckStatic for a static analysis result) for it.
func recheckMessages(list string, it recheckItem) (recheckTexts, error) {
	get := func(name string) string {
		t, err := reviewpack.ReviewPathText(list, name)
		if err != nil {
			return ""
		}
		return t
	}
	format := get(reviewpack.TextFormat)
	finding := map[string]string{reviewpack.PlaceTitle: it.title, reviewpack.PlaceClaim: it.claim, reviewpack.PlaceLocations: reviewpack.RenderLocations(it.locations)}
	if list == reviewpack.ListRecheckStatic {
		finding = map[string]string{reviewpack.PlaceTool: it.tool, reviewpack.PlaceRule: it.rule, reviewpack.PlaceMessage: it.message,
			reviewpack.PlacePath: it.path, reviewpack.PlaceLine: strconv.Itoa(it.line)}
	}
	var out recheckTexts
	var errs []error
	fill := func(name string, values map[string]string) string {
		t, err := reviewpack.Fill(get(name), values)
		errs = append(errs, err)
		return t
	}
	out.questions = fill(reviewpack.TextQuestions, finding)
	out.questionsFix = fill(reviewpack.TextQuestionsFix, map[string]string{})
	compare := map[string]string{reviewpack.PlaceFormat: format}
	for k, v := range finding {
		compare[k] = v
	}
	out.compare = fill(reviewpack.TextCompare, compare)
	out.answersLimit = fill(reviewpack.TextAnswersLimit, map[string]string{reviewpack.PlaceComparison: out.compare})
	out.limit = fill(reviewpack.TextLimit, map[string]string{reviewpack.PlaceFormat: format})
	out.parse = fill(reviewpack.TextParse, map[string]string{reviewpack.PlaceFormat: format})
	out.answers = get(reviewpack.TextAnswers)
	if format == "" || out.answers == "" {
		errs = append(errs, errors.New("no format text"))
	}
	return out, errors.Join(errs...)
}

// recheckStarted returns when the attempt's recheck phase started,
// recording now when this is its first slot.
func (s *roleStage) recheckStarted() (time.Time, error) {
	// The slots start together once the sessions end: the time is written
	// to a file of its own and linked into place, so a slot never reads a
	// start file before its time is in it.
	p := filepath.Join(s.j.Scratch, recheckStartFile)
	now := time.Now().UTC()
	f, err := os.CreateTemp(s.j.Scratch, recheckStartFile+".*")
	if err != nil {
		return time.Time{}, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, werr := f.WriteString(now.Format(time.RFC3339Nano))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return time.Time{}, werr
	}
	if err := os.Link(tmp, p); err == nil {
		return now, nil
	} else if !errors.Is(err, os.ErrExist) {
		return time.Time{}, err
	}
	b, err := readBounded(p, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
}

// recheckTask runs recheck slot.
func (s *roleStage) recheckTask(slot string) analysis.TaskResult {
	if s.h.Caller == nil {
		return result(domain.TaskUnsupported, "model_not_configured")
	}
	choice, sc := s.h.pathChoice(s.j)
	if sc == nil || !choice.Direct() {
		return result(domain.TaskFailed, reasonReviewPathChanged)
	}
	static := record.StaticSlot(slot)
	if static && !choice.RecheckStatic {
		return result(domain.TaskFailed, reasonReviewPathChanged)
	}
	k := slotIndex(slot)
	list, nothing := reviewpack.ListRecheck, domain.ReasonNoRecheckCandidate
	var items []recheckItem
	var ups []record.Upstream
	var withheld int
	var err error
	if static {
		list, nothing = reviewpack.ListRecheckStatic, domain.ReasonNoStaticRecheckRow
		items, ups, withheld, err = s.staticRecheckItems()
	} else {
		items, ups, err = s.recheckItems()
	}
	switch {
	case err != nil && s.ctx.Err() != nil:
		return result(domain.TaskCancelled, "cancelled")
	case err != nil:
		return result(domain.TaskFailed, "review_input_unavailable")
	}
	if k >= len(items) {
		return result(domain.TaskSkippedPolicy, nothing)
	}
	it := items[k]
	sel, err := reviewpack.ForReviewPath(list, reviewpack.ReviewPathNames(list)...)
	if err != nil {
		return result(domain.TaskFailed, "review_instructions_invalid")
	}
	var lims []string
	if static {
		// The tool's message reaches the model as the other roles show it:
		// a message that may hold a value is replaced (shownMessage).
		msg, lim := s.shownMessage(toolObservation{RawMessage: it.message, Location: &toolLocation{Path: it.path, StartLine: it.line, EndLine: it.line}})
		it.message = msg
		if lim != "" {
			lims = addLim(lims, lim)
		}
	}
	texts, err := recheckMessages(list, it)
	if err != nil {
		return result(domain.TaskFailed, "review_instructions_invalid")
	}
	target := record.RecheckTarget{Kind: record.RecheckTargetCandidate, Task: it.task, CandidateID: it.id, RecordSHA256: it.digest, Severity: it.severity}
	if static {
		target = record.RecheckTarget{Kind: record.RecheckTargetObservation, Task: it.task, ObservationID: it.id, RecordSHA256: it.digest, Severity: it.severity}
	}
	s.pack = sel
	s.rec = record.Record{Schema: record.SchemaVersionSession, Pack: record.PackRef{ID: sel.ID, Version: sel.Version}, Snapshot: s.j.Snapshot.Digest,
		RunID: s.j.RunID, AttemptID: s.j.AttemptID, Stage: record.StageRecheck, Outcome: record.OutcomeAccepted, Upstream: ups,
		Evidence: []record.Excerpt{}, Observations: []record.ObservationRef{}, Limitations: append([]string{}, lims...), Calls: []record.Call{},
		Recheck: &record.Recheck{Slot: slot, Target: target, Candidates: len(items), WithheldRows: withheld, RunsPlanned: record.RecheckRuns, Runs: []record.RecheckRun{},
			Limits: record.RecheckLimits{Candidates: record.MaxRecheckSlots, Runs: record.RecheckRuns, QuestionSeconds: int(RecheckQuestionTime / time.Second),
				AnswerSeconds: int(RecheckAnswerTime / time.Second), FollowupSeconds: int(RecheckFollowupTime / time.Second), WallSeconds: int(RecheckWallTime / time.Second)}}}
	if len(items) > record.MaxRecheckSlots {
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckOverLimit)
	}
	start, err := s.recheckStarted()
	switch {
	case err != nil && s.ctx.Err() != nil:
		return result(domain.TaskCancelled, "cancelled")
	case err != nil:
		return result(domain.TaskFailed, "review_input_unavailable")
	}
	if time.Since(start) > RecheckWallTime {
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckWallTime)
		return s.endRecheck(record.RecheckNotRun, record.LimRecheckWallTime)
	}
	src := s.newExploreSource()
	cleanup := executor.CleanupConfirmed
	for n := 1; n <= record.RecheckRuns; n++ {
		var run recheckRun
		for try := 1; ; try++ {
			run = s.recheckRun(sc, src, texts, n)
			if try > 1 {
				run.rec.Retried = true
				s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckRunRetried)
			}
			s.rec.Calls = append(s.rec.Calls, run.calls...)
			// The record names every message the step limit cut or its hold
			// kept from being sent, whatever ends the slot (A190).
			if slices.ContainsFunc(run.calls, func(c record.Call) bool { return c.Outcome == opencode.ReasonStepTimeout }) {
				s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckStepCut)
			}
			if run.cleanup == executor.CleanupUncertain {
				cleanup = executor.CleanupUncertain
			}
			if !retryRun(run.class, try) || cleanup != executor.CleanupConfirmed || s.ctx.Err() != nil {
				break
			}
		}
		for i := range s.rec.Calls {
			s.rec.Calls[i].Attempt = i + 1
		}
		s.rec.Recheck.Runs = append(s.rec.Recheck.Runs, run.rec)
		s.rec.Evidence = append(s.rec.Evidence, run.evidence...)
		// The record names every run the budget cut, whatever ends the slot.
		if run.rec.AnswersBudgetCut {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckAnswersBudgetCut)
		}
		if cleanup != executor.CleanupConfirmed || s.ctx.Err() != nil {
			break
		}
		if n == 1 && run.rec.Outcome == record.RunRefuted {
			s.rec.Recheck.SecondRunSkipped = true
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecheckSecondRunSkipped)
			break
		}
		// Run 2 would fail the same way: it is not started.
		if run.rec.Outcome == record.RunFailed && run.class == failureRepeating {
			break
		}
	}
	switch {
	case cleanup == executor.CleanupUncertain:
		return s.endRecheck(record.RecheckRecoveryRequired, "recovery_required")
	case s.ctx.Err() != nil:
		return s.endRecheck(record.RecheckCancelled, "cancelled")
	}
	outcome := record.CombineRecheck(s.rec.Recheck.Runs, record.RecheckRuns)
	if outcome == record.RecheckNotRechecked {
		return s.endRecheck(outcome, reasonRecheckRunFailed)
	}
	return s.endRecheck(outcome, "")
}

func slotIndex(slot string) int {
	n := 0
	for _, c := range slot[1:] {
		n = n*10 + int(c-'0')
	}
	return n - 1
}

// recheckRun is one try of one run: its record entry, its calls, the cited
// excerpts of a refutation, its cleanup and the class of its failure.
type recheckRun struct {
	rec      record.RecheckRun
	calls    []record.Call
	evidence []record.Excerpt
	cleanup  executor.Cleanup
	class    failureClass
}

// failureClass says what a failed run allows next. A transient failure (a
// provider failure opencode.TransientFailure admits: a rate limit, a time
// limit, the step limit, a provider that failed on its side) is tried once
// more. A run whose message the provider stopped at its output cap
// (opencode.ReasonStepOutputCap) is tried again up to
// record.RecheckCapTries tries in all: the cap ends a runaway step in about
// a minute, and a fresh try may not run away again (A196). A repeating one (repeatingFailure: the settings, the credentials, the
// instructions, a session that could not be opened, or a call the attempt's
// step-limit hold kept from being sent) would fail run 2 the same way, so
// run 2 is not started. Any other failure is the model's behaviour (no questions,
// an answer that could not be read, no tool use, the tool budget): it is not
// tried again, and run 2 still runs.
type failureClass int

const (
	failureModel failureClass = iota
	failureTransient
	failureRepeating
	failureCapped
)

// retryRun reports whether a run whose try ended with class is tried again:
// a transient failure after the first try only, an output cap stop until
// the run has had record.RecheckCapTries tries. Both are one more run of
// the same messages within the recheck's bounds (each message keeps its
// time limit; the wall time is checked when a slot starts).
func retryRun(class failureClass, try int) bool {
	switch class {
	case failureTransient:
		return try < 2
	case failureCapped:
		return try < record.RecheckCapTries
	}
	return false
}

// repeatingFailure reports a failure code run 2 would end with again.
func repeatingFailure(reply opencode.Reply, code string) bool {
	if reply.StepEarlier {
		// The hold lasts for the rest of the attempt (A190).
		return true
	}
	switch code {
	case "review_input_unavailable", "review_instructions_invalid", "model_not_configured", opencode.ReasonAuthFailed, opencode.ReasonModelNotFound,
		opencode.ReasonConfigurationUnusable, opencode.ReasonEndpointNotConfigured, opencode.ReasonModelNameInvalid, opencode.ReasonCompatibilityUnsupported,
		opencode.ReasonInvalidShare, opencode.ReasonExplorationUnavailable:
		return true
	}
	// A provider answer that is not transient (an authentication failure, a
	// model the provider does not serve, a refused request, a quota).
	return opencode.ProviderReason(reply.Reason) && !opencode.TransientFailure(reply)
}

// recheckRun runs one try of run n: the question call, then the answers and
// the comparison in a new session with tools.
func (s *roleStage) recheckRun(sc SessionCaller, src *exploreSource, texts recheckTexts, n int) (out recheckRun) {
	out = recheckRun{rec: record.RecheckRun{Run: n, Followups: []string{}, Questions: []record.RecheckQuestion{}, Citations: []record.RecheckCitation{}},
		cleanup: executor.CleanupConfirmed}
	// stopped is the failure code of a run its cleanup or the attempt's
	// cancellation ended.
	stopped := func() string {
		if out.cleanup == executor.CleanupUncertain {
			return "recovery_required"
		}
		return "cancelled"
	}
	fail := func(reply opencode.Reply, code string) recheckRun {
		out.rec.Outcome, out.rec.Answered, out.rec.Failure = record.RunFailed, "", code
		switch {
		case code == "cancelled" || code == "recovery_required":
		case reply.Reason == opencode.ReasonStepOutputCap:
			out.class = failureCapped
		case opencode.TransientFailure(reply):
			out.class = failureTransient
		case repeatingFailure(reply, code):
			out.class = failureRepeating
		}
		return out
	}
	send := func(sess ReviewSession, m opencode.Message, step string) opencode.Reply {
		r := s.sessionReply(sess.Send(s.ctx, m))
		s.noteStopped(r)
		out.calls = append(out.calls, s.sessionCall(r, record.StageRecheck, step, n, len(m.Text)))
		if r.Cleanup == executor.CleanupUncertain {
			out.cleanup = executor.CleanupUncertain
		}
		return r
	}
	closeSession := func(sess ReviewSession) {
		if sess.Close() == executor.CleanupUncertain {
			out.cleanup = executor.CleanupUncertain
		}
	}
	// The question call: no tool.
	qs, err := sc.OpenReviewSession(s.runner, s.j.Scratch, s.j.Snapshot.Digest, opencode.SessionRoleRecheck, []string{s.j.Snapshot.SnapshotDir})
	if err != nil {
		return fail(opencode.Reply{Reason: "review_input_unavailable"}, "review_input_unavailable")
	}
	q := send(qs, opencode.Message{Text: texts.questions, Timeout: RecheckQuestionTime}, record.StepQuestions)
	// An empty answer (model_answer_empty) is an answer without questions.
	if answeredMessage(q) && reviewanswer.QuestionCount(q.Text) == 0 && out.cleanup == executor.CleanupConfirmed && s.ctx.Err() == nil {
		out.rec.Followups = append(out.rec.Followups, record.StepQuestionsFix)
		q = send(qs, opencode.Message{Text: texts.questionsFix, Timeout: RecheckFollowupTime}, record.StepQuestionsFix)
	}
	closeSession(qs)
	switch {
	case out.cleanup != executor.CleanupConfirmed || s.ctx.Err() != nil:
		return fail(q, stopped())
	case !answeredMessage(q):
		return fail(q, failureCode(q.Reason, "model_unavailable"))
	}
	out.rec.QuestionCount = reviewanswer.QuestionCount(q.Text)
	if out.rec.QuestionCount == 0 {
		return fail(q, reasonRecheckNoQuestions)
	}
	for _, x := range reviewanswer.Questions(q.Text) {
		if len(out.rec.Questions) == record.MaxRecheckQuestions {
			break
		}
		text, _ := clipUTF8(x.Text, record.MaxRecheckQuestionText)
		start, _ := clipUTF8(x.StartFile, record.MaxRecheckQuestionText)
		// A start file the record refuses is dropped; the question stays.
		if record.CheckRecheckQuestion(record.RecheckQuestion{Number: 1, Text: "-", StartFile: start}) != nil {
			start = ""
		}
		// A question the record cannot hold as written (a number below 1 or
		// too long to read, a text it refuses) is left out; QuestionCount
		// still counts its line.
		q := record.RecheckQuestion{Number: x.Number, Text: text, StartFile: start}
		if record.CheckRecheckQuestion(q) != nil {
			continue
		}
		out.rec.Questions = append(out.rec.Questions, q)
	}
	answers, err := reviewpack.Fill(texts.answers, map[string]string{reviewpack.PlaceQuestions: q.Text})
	if err != nil {
		return fail(opencode.Reply{}, "review_instructions_invalid")
	}
	// The answers and the comparison: a new session with read, search and
	// list only.
	state, err := explore.NewSession(explore.Profile{Timeout: RecheckAnswerTime})
	if err != nil {
		return fail(opencode.Reply{}, "review_input_unavailable")
	}
	defer func() {
		sum := state.Summary()
		c := sum.Counts
		out.rec.Tools = record.SessionTools{Calls: c.Calls, Reads: c.Reads, Searches: c.Searches, Lists: c.Lists, Submissions: c.Submissions, Unknown: c.Unknown,
			Served: c.Served, Refused: c.Refused, OverBudget: c.OverBudget, Bytes: c.Bytes, FilesRead: len(sum.Served), WrapUpCall: sum.WrapUpCall,
			Exhausted: sum.Exhausted, LogCut: sum.LogCut, Digest: sum.Digest}
		out.rec.CodeLinesServed = codeLinesServed(state.Coverage())
		if err := state.Close(); err != nil {
			out.cleanup = executor.CleanupUncertain
		}
	}()
	as, err := sc.OpenReviewSession(s.runner, s.j.Scratch, s.j.Snapshot.Digest, opencode.SessionRoleRecheck, []string{s.j.Snapshot.SnapshotDir})
	if err != nil {
		return fail(opencode.Reply{Reason: "review_input_unavailable"}, "review_input_unavailable")
	}
	defer closeSession(as)
	began := time.Now()
	a := send(as, opencode.Message{Text: answers, Explore: src, Tools: state, Timeout: RecheckAnswerTime}, record.StepAnswers)
	compare, limit := texts.compare, RecheckAnswerTime-time.Since(began)
	switch {
	case out.cleanup != executor.CleanupConfirmed || s.ctx.Err() != nil:
		return fail(a, stopped())
	case limitReached(a.Reason) && !a.StepEarlier:
		out.rec.AnswersCut = true
		out.rec.AnswersBudgetCut = a.Reason == opencode.ReasonExplorationBudget
		out.rec.AnswersStepCut = a.Reason == opencode.ReasonStepTimeout
		compare, limit = texts.answersLimit, RecheckFollowupTime
	case !answeredMessage(a):
		return fail(a, failureCode(a.Reason, "model_unavailable"))
	}
	limit = max(limit, recheckMinCompare)
	var said []string
	c := send(as, opencode.Message{Text: compare, Explore: src, Tools: state, Timeout: limit}, record.StepCompare)
	if limitReached(c.Reason) && !c.StepEarlier && out.cleanup == executor.CleanupConfirmed && s.ctx.Err() == nil {
		out.rec.Followups = append(out.rec.Followups, record.StepLimit)
		c = send(as, opencode.Message{Text: texts.limit, Explore: src, Tools: state, Timeout: RecheckFollowupTime}, record.StepLimit)
	}
	if c.Reason == "" {
		said = append(said, c.Text)
	}
	// An empty comparison or limit answer is an answer without a
	// conclusion: it gets the parse follow-up.
	word, ok := reviewanswer.Outcome(c.Text)
	if answeredMessage(c) && !ok && out.cleanup == executor.CleanupConfirmed && s.ctx.Err() == nil {
		out.rec.Followups = append(out.rec.Followups, record.StepParse)
		c = send(as, opencode.Message{Text: texts.parse, Explore: src, Tools: state, Timeout: RecheckFollowupTime}, record.StepParse)
		if c.Reason == "" {
			said = append(said, c.Text)
			word, ok = reviewanswer.Outcome(c.Text)
		}
	}
	switch {
	case out.cleanup != executor.CleanupConfirmed || s.ctx.Err() != nil:
		return fail(c, stopped())
	case !answeredMessage(c):
		return fail(c, failureCode(c.Reason, "model_unavailable"))
	case !ok:
		return fail(c, reasonRecheckUnparsed)
	}
	// An answer of a session whose tools served no line of code (a refused
	// read serves none) is no answer, whatever its conclusion line says.
	if codeLinesServed(state.Coverage()) == 0 {
		return fail(opencode.Reply{}, record.RecheckNoToolUse)
	}
	out.rec.Answered = word
	out.rec.ReasonText = reasonText(said[len(said)-1])
	valid := s.checkCitations(&out, src, state.Coverage(), said)
	switch {
	case word == reviewanswer.Refuted && valid == 0:
		out.rec.Outcome, out.rec.Failure = record.RunUndetermined, record.RecheckCitationInvalid
	case word == reviewanswer.Refuted:
		out.rec.Outcome = record.RunRefuted
		out.evidence = s.refutingEvidence(&out.rec)
	case word == reviewanswer.Stands:
		out.rec.Outcome = record.RunStands
	default:
		out.rec.Outcome = record.RunUndetermined
	}
	return out
}

// reasonText is the explanation after the last conclusion line of an
// answer (or the answer's end), screened and bounded; "" when none can be
// kept. It never decides anything.
func reasonText(answer string) string {
	t := answer
	if i := strings.LastIndex(t, "결론"); i >= 0 {
		t = t[i:]
		if _, after, ok := strings.Cut(t, "\n"); ok {
			t = after
		}
	}
	t, _ = clipUTF8(strings.TrimSpace(t), record.MaxRecheckReason)
	if record.CheckRecheckReason(t) != nil {
		return ""
	}
	return t
}

// checkCitations records the citations of the comparison's answers, each
// checked against the snapshot and what the run's session served, and
// returns how many are valid. A citation the record cannot hold
// (record.CheckRecheckCitation: a path it refuses, a line below 1) or past
// record.MaxRecheckCitations is counted in CitationsWithheld instead; only
// kept citations count as valid.
func (s *roleStage) checkCitations(out *recheckRun, src *exploreSource, cov explore.Coverage, texts []string) int {
	want := expectStage(s.j, record.StageRecheck)
	var files []string
	for _, f := range src.Files() {
		files = append(files, f.Path)
	}
	keys := map[string]bool{}
	valid := 0
	for _, text := range texts {
		for _, c := range reviewanswer.Citations(text) {
			end := c.Start
			if c.HasEnd {
				end = c.End
			}
			cit := record.RecheckCitation{Path: c.Path, StartLine: c.Start, EndLine: end}
			if end < c.Start {
				cit.EndLine = c.Start
			}
			if !slices.Contains(files, c.Path) {
				m, res, _ := reviewanswer.ResolveSuffix(c.Path, files)
				switch res {
				case reviewanswer.SuffixOne:
					cit.Path, cit.ResolvedBySuffix = m, true
				case reviewanswer.SuffixAmbiguous:
					cit.InvalidReason = record.CitationPathAmbiguous
				default:
					cit.InvalidReason = record.CitationNotInSnapshot
				}
			}
			key := cit.Path + "\x00" + strconv.Itoa(cit.StartLine) + "\x00" + strconv.Itoa(cit.EndLine)
			if keys[key] {
				continue
			}
			keys[key] = true
			if cit.InvalidReason == "" {
				lines, refused, err := src.Lines(cit.Path)
				switch {
				case err != nil || refused != "":
					cit.InvalidReason = record.CitationNotInSnapshot
				case end < c.Start || end > len(lines):
					cit.InvalidReason = record.CitationOutsideFile
				default:
					chk := explore.CheckCitation(cov, cit.Path, cit.StartLine, cit.EndLine)
					cit.Overlaps, cit.Contained, cit.SearchHit = chk.Overlaps, chk.Contained, chk.SearchHit
					if !chk.Overlaps && !chk.SearchHit {
						cit.InvalidReason = record.CitationNotServed
					}
				}
			}
			if cit.InvalidReason == record.CitationNotInSnapshot {
				// A path the snapshot does not hold is not checked further.
				cit.Overlaps, cit.Contained, cit.SearchHit = false, false, false
			}
			cit.Valid = cit.InvalidReason == ""
			if record.CheckRecheckCitation(cit, want) != nil || len(out.rec.Citations) == record.MaxRecheckCitations {
				out.rec.CitationsWithheld++
				continue
			}
			if cit.Valid {
				valid++
			}
			out.rec.Citations = append(out.rec.Citations, cit)
		}
	}
	return valid
}

// refutingEvidence makes the cited excerpts of a refuting run's valid
// citations and names them on the citations.
func (s *roleStage) refutingEvidence(run *record.RecheckRun) []record.Excerpt {
	index := map[string]string{}
	for _, e := range s.j.Snapshot.Manifest.Entries {
		if e.Kind == "file" && e.SHA256 != "" && e.ExcludedReason == "" {
			index[e.Path] = e.SHA256
		}
	}
	var out []record.Excerpt
	have := map[string]bool{}
	for _, e := range s.rec.Evidence {
		have[e.ID] = true
	}
	for i := range run.Citations {
		c := &run.Citations[i]
		sha, ok := index[c.Path]
		// A cited range longer than a citation of the excerpt path holds
		// stays a valid citation without an excerpt: the evidence keeps
		// only ranges a reader can be shown whole.
		if !c.Valid || !ok || c.EndLine-c.StartLine+1 > record.MaxCitedLines {
			continue
		}
		id := record.ExcerptID(s.j.Snapshot.Digest, c.Path, sha, c.StartLine, c.EndLine)
		c.EvidenceID = id
		if have[id] {
			continue
		}
		have[id] = true
		kind := record.SourceKind(c.Path)
		if kind == "" {
			kind = "document"
		}
		out = append(out, record.Excerpt{ID: id, Path: c.Path, SHA256: sha, Start: c.StartLine, End: c.EndLine, Kind: kind, Origin: record.OriginCited})
	}
	return out
}

// sessionCall is the record of one message of a session or recheck.
func (s *roleStage) sessionCall(r opencode.Reply, role, step string, run, sent int) record.Call {
	s.rec.Limitations = noteVersion(s.rec.Limitations, r)
	call := record.Call{Role: role, Model: r.Model, Effort: r.Effort, OutputCap: outputCapReached(r), Version: r.Version, PackID: s.pack.ID, PackVersion: s.pack.Version,
		PackDigest: s.pack.Digest, PackFiles: s.pack.Files, RequestDigest: r.RequestDigest, Usage: usage(r.Usage),
		Outcome: callAccepted, OutputErrors: []string{}, SessionStep: step, Run: run}
	if r.RequestDigest != "" {
		call.RequestBytes = sent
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
	return call
}

// endRecheck writes the recheck record and returns the task's result:
// succeeded for an answered recheck, budget_exhausted for one not run,
// otherwise its failure, cancellation or recovery. A record whose write is
// refused for its citations, questions or reason texts is written once more
// without that part (reduceRecheck) and names the reduction and the part. A
// record refused for good fails the task with review_record_invalid and the
// code of the part that refused it; the validator's message never leaves.
func (s *roleStage) endRecheck(outcome, reason string) analysis.TaskResult {
	res, err := s.writeRecheck(outcome, reason)
	// A refusal fails the task as the first write's outcome had it: an
	// answered slot whose reduced record is refused too fails with
	// review_record_invalid, not with the reduced outcome's reason.
	answered := res.Status == domain.TaskSucceeded
	if err != nil && !errors.As(err, new(recordWriteError)) {
		part := record.BlockedPart(err)
		if o, r, ok := s.reduceRecheck(part, outcome, reason); ok {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimRecordReduced, record.PartLimitation(part))
			res, err = s.writeRecheck(o, r)
		}
	}
	switch {
	case err == nil:
		res.Limitations = addLim(res.Limitations, s.rec.PublicLimitations()...)
	case errors.As(err, new(recordWriteError)) && res.Status != domain.TaskSucceeded:
		res.Limitations = addLim(res.Limitations, "review_record_invalid")
	case errors.As(err, new(recordWriteError)):
		return result(domain.TaskFailed, "review_record_failed")
	case !answered:
		res.Limitations = addLim(res.Limitations, "review_record_invalid", record.PartLimitation(record.BlockedPart(err)))
	default:
		res = result(domain.TaskFailed, "review_record_invalid")
		res.Limitations = []string{record.PartLimitation(record.BlockedPart(err))}
	}
	return res
}

// writeRecheck sets the record's outcome from the combined outcome and
// writes the record; the result is the task's for that outcome.
func (s *roleStage) writeRecheck(outcome, reason string) (analysis.TaskResult, error) {
	k := s.rec.Recheck
	k.Outcome, k.Reason = outcome, reason
	res := analysis.TaskResult{Status: domain.TaskSucceeded}
	switch outcome {
	case record.RecheckSupported, record.RecheckRefuted, record.RecheckInconclusive:
	case record.RecheckCancelled:
		res = result(domain.TaskCancelled, "cancelled")
	case record.RecheckNotRun:
		res = result(domain.TaskBudgetExhausted, reason)
	default:
		res = result(domain.TaskFailed, reason)
	}
	if !record.RecheckAnswered(outcome) {
		s.rec.Outcome, s.rec.FailureReason = record.OutcomeFailed, reason
		for i := range s.rec.Calls {
			if s.rec.Calls[i].Outcome == callAccepted {
				s.rec.Calls[i].Outcome = callDiscarded
			}
		}
	}
	s.rec.Limitations = s.screenLimitation(s.rec.Limitations)
	if res.Status == domain.TaskSucceeded {
		// An answered recheck accounts for every message the platform ended
		// at a limit: its record lists each as a call of its run with the
		// reason it ended (A190, A195).
		res.StoppedAtLimit = slices.Clone(s.stopped)
	}
	if s.beforeWrite != nil {
		s.beforeWrite(&s.rec)
	}
	b, err := record.Marshal(s.rec, expectStage(s.j, record.StageRecheck))
	if err != nil {
		return res, err
	}
	p := filepath.Join(s.j.Scratch, "review.recheck."+k.Slot+".json")
	if err := os.WriteFile(p, bytes.TrimSpace(b), 0o600); err != nil {
		return res, recordWriteError{err}
	}
	res.Artifacts = append(res.Artifacts, analysis.ArtifactFile{Path: p, Role: "other", MediaType: MediaType})
	return res, nil
}

// reduceRecheck takes the refused part out of every run: all citations
// (counted in CitationsWithheld, with the cited evidence), all questions
// (QuestionCount still counts them) or all reason texts. A run that refuted
// has no citation left, so it is undetermined (refutation_citation_invalid),
// and a skipped second run is no longer skipped for a refutation. The
// outcome is then computed from the runs as on the normal path; a slot that
// ended otherwise keeps its outcome. ok is false for any other part.
func (s *roleStage) reduceRecheck(part, outcome, reason string) (string, string, bool) {
	k := s.rec.Recheck
	switch part {
	case record.PartCitation:
		for i := range k.Runs {
			run := &k.Runs[i]
			run.CitationsWithheld += len(run.Citations)
			run.Citations = []record.RecheckCitation{}
			if run.Outcome == record.RunRefuted {
				run.Outcome, run.Failure = record.RunUndetermined, record.RecheckCitationInvalid
			}
		}
		s.rec.Evidence = []record.Excerpt{}
		if k.SecondRunSkipped {
			k.SecondRunSkipped = false
			s.rec.Limitations = slices.DeleteFunc(slices.Clone(s.rec.Limitations), func(l string) bool { return l == record.LimRecheckSecondRunSkipped })
		}
	case record.PartQuestion:
		for i := range k.Runs {
			k.Runs[i].Questions = []record.RecheckQuestion{}
		}
	case record.PartText:
		for i := range k.Runs {
			k.Runs[i].ReasonText = ""
		}
	default:
		return outcome, reason, false
	}
	switch outcome {
	case record.RecheckCancelled, record.RecheckRecoveryRequired, record.RecheckNotRun:
		return outcome, reason, true
	}
	outcome = record.CombineRecheck(k.Runs, record.RecheckRuns)
	if outcome == record.RecheckNotRechecked {
		return outcome, reasonRecheckRunFailed, true
	}
	return outcome, "", true
}

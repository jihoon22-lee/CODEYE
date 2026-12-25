package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Conversations (docs/REVIEW.md#세션-호출): the platform sends messages one by
// one into one OpenCode session. Every message is its own OpenCode process
// (`run`, then `run --session ID`) with the same checks, provider, profile
// and cleanup; the session's store is kept between the processes in a
// directory the session owns and removes when it closes. What the model did
// is what the platform's tools took from it: nothing of the answer's text
// decides a state.

// Reasons of a session message that was not sent or could not continue.
const (
	// ReasonSessionUnsupported: continuing a session was verified with
	// OpenCode 2.x only; the executable is 1.x.
	ReasonSessionUnsupported = "session_opencode_unsupported"
	// ReasonSessionVersionChanged: the executable's release changed after
	// the session's first message.
	ReasonSessionVersionChanged = "session_opencode_changed"
	// ReasonSessionLost: an earlier message ran a process but no session
	// was named, or its cleanup was not confirmed, so a further message
	// cannot continue the same conversation.
	ReasonSessionLost = "session_lost"
	// ReasonSessionClosed: the session was closed.
	ReasonSessionClosed = "session_closed"
	// ReasonAnswerEmpty: the message's last step ended with stop and
	// carried no text.
	ReasonAnswerEmpty = "model_answer_empty"
)

// MaxSessionMessageTimeout bounds the time limit of one message: a
// conversation of an analysis stage runs for tens of minutes.
const MaxSessionMessageTimeout = 2 * time.Hour

// sessionTitle is the title of every session.
const sessionTitle = "CODEYE stage"

// ToolServer is a tool endpoint the caller of a session message opened and
// closes itself (stagetools.Server).
type ToolServer interface {
	Endpoint() *executor.ToolEndpoint
	// ToolActivity covers the entire conversation, including earlier messages.
	ToolActivity() (firstList time.Time, called bool)
}

// MaxServerBytes bounds Message.ServerBytes. JSON escapes and the frame of
// each event make the stream longer than what was served.
const MaxServerBytes = 32 << 20

// serverStdout is the event stream's share for n bytes a server answers.
func serverStdout(n int64) int64 { return 6*n + 32<<20 }

// DefaultFinishGrace is how long a message's process may go on after the
// model said its work is finished.
const DefaultFinishGrace = time.Minute

// errFinished is the cause a message's process is ended with when the model
// said it is finished and still did not stop.
var errFinished = errors.New("the model finished its work")

// Message is one message of a session.
type Message struct {
	// Text is sent as written: no wrapper, no attachment.
	Text string
	// Server, when set, is the caller's tool endpoint: the caller decides
	// what its tools do and keeps their log. nil offers no tool. ServerBytes
	// bounds what the server answers over the message (text, and pictures as
	// they are encoded): every answer comes back in the event stream, whose
	// limit follows from it.
	Server      ToolServer
	ServerBytes int64
	// Finished, when set, is closed once the model said through a tool that
	// its work is finished: a process that has not ended FinishGrace later
	// (0: DefaultFinishGrace) is ended, and the message counts as answered.
	Finished    <-chan struct{}
	FinishGrace time.Duration
	// Timeout is the message's time limit (0: Config.Timeout), at most
	// MaxSessionMessageTimeout.
	Timeout time.Duration
}

// Session is one OpenCode session. Its messages are sent one at a time; it
// is not for concurrent use beyond that.
type Session struct {
	cfg       Config
	runner    executor.Runner
	scratch   string
	protected []string

	mu sync.Mutex
	// dir holds the session's store (data) for a managed login.
	dir  string
	data string
	// id is the session the first message named and version the release it
	// ran with.
	id      string
	version string
	broken  string
	closed  bool
	cleanup executor.Cleanup
}

// OpenSession prepares a session under scratch (the attempt's scratch
// directory): its own directory, which holds the session's store for a
// managed login. Nothing is sent until the first Send.
func (cfg Config) OpenSession(runner executor.Runner, scratch string, protected []string) (*Session, error) {
	if !filepath.IsAbs(scratch) {
		return nil, errors.New("scratch must be absolute")
	}
	dir, err := os.MkdirTemp(scratch, "session-")
	if err != nil {
		return nil, err
	}
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &Session{cfg: cfg, runner: runner, scratch: scratch,
		protected: append([]string(nil), protected...), dir: dir, data: data}, nil
}

// ID is the OpenCode session the first message named ("" before).
func (s *Session) ID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id
}

// Send sends m and waits for its answer (Reply.Text) or its failure. A
// message whose process was stopped by its time limit or by the provider
// leaves the session open for a follow-up; one that requested a tool
// outside the platform's ends policy_blocked however it ended (A197). A message whose cleanup was not
// confirmed, or that ran without the session being named, ends it
// (ReasonSessionLost for every later message).
func (s *Session) Send(ctx context.Context, m Message) Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return Reply{Reason: ReasonSessionClosed, Cleanup: executor.CleanupNotStarted}
	case s.broken != "":
		return Reply{Reason: s.broken, Cleanup: executor.CleanupNotStarted}
	case m.Timeout < 0 || m.Timeout > MaxSessionMessageTimeout,
		m.Server != nil && (m.ServerBytes <= 0 || m.ServerBytes > MaxServerBytes), m.Finished != nil && m.Server == nil:
		return Reply{Reason: "invalid_review_input", Cleanup: executor.CleanupNotStarted}
	}
	reply := s.message(ctx, m)
	if s.version == "" && reply.Version != "" && reply.Reason != ReasonSessionUnsupported {
		s.version = reply.Version
	}
	ran := reply.Cleanup != executor.CleanupNotStarted && reply.Cleanup != ""
	switch {
	case reply.Cleanup == executor.CleanupUncertain:
		s.broken = "recovery_required"
	case reply.Reason == ReasonSessionVersionChanged:
		s.broken = ReasonSessionVersionChanged
	case s.id == "" && reply.SessionID != "":
		s.id = reply.SessionID
	case s.id == "" && ran && reply.modelStarted:
		// The process started the conversation but named no session: a
		// further message would start a new one without this one's context.
		s.broken = ReasonSessionLost
	case s.id != "" && reply.SessionID != "" && reply.SessionID != s.id:
		s.broken = ReasonSessionLost
	}
	return reply
}

// message is one OpenCode process of the session.
func (s *Session) message(ctx context.Context, m Message) (reply Reply) {
	cfg, tools := s.cfg, m.Server != nil
	reply.Model, reply.Cleanup = cfg.Model, executor.CleanupNotStarted
	if tools && cfg.homeWithoutTools() {
		reply.Reason = ReasonToolsNotVerified
		return
	}
	if cfg.Model != "" && !executor.ValidOpenCodeModel(cfg.Model) {
		reply.Reason = ReasonModelNameInvalid
		return
	}
	if cfg.Model == "" && cfg.ConfigFile == "" {
		reply.Reason = ReasonNotConfigured
		return
	}
	if !cfg.valid() || s.runner == nil || cfg.ValidSettings() != nil {
		reply.Reason = ReasonConfigurationUnusable
		return
	}
	if m.Timeout > 0 {
		cfg.Timeout = m.Timeout
	}
	if m.Text == "" || len(m.Text) > MaxRequestBytes {
		reply.Reason = "invalid_review_input"
		return
	}
	if held, ok := heldReason(s.scratch, cfg.Model, time.Now()); ok {
		// An earlier message of this attempt found the provider failing: this
		// one ends at once with what that message was answered.
		reply.Reason, reply.ProviderEarlier = held.Reason, true
		reply.Provider = &ProviderFailure{Status: held.Status, Error: held.Error}
		return
	}
	if stepHeld(s.scratch, cfg.Model) {
		// Earlier messages of this attempt never finished a step: this one
		// ends at once, not sent.
		reply.Reason, reply.StepEarlier = ReasonStepTimeout, true
		return
	}
	defer func() {
		if reply.modelStarted {
			noteStep(s.scratch, cfg.Model, reply)
		}
		switch {
		case reply.Cleanup != executor.CleanupConfirmed:
		case reply.Reason == "":
			clearStrike(s.scratch, cfg.Model)
		default:
			holdFailure(s.scratch, cfg.Model, reply, time.Now())
		}
	}()
	ctx, cancel := context.WithTimeoutCause(ctx, cfg.Timeout, errMessageDeadline)
	defer cancel()
	// The step limit, the watch of a failing provider and the end of a model
	// that had finished cancel the message.
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	spec := executor.Spec{Executable: cfg.Executable, Args: []string{"--version"}, WorkspaceRoot: s.dir, Dir: s.dir,
		TempParent: s.scratch, ProtectedRoots: s.protected, OpenCodeModel: cfg.Model,
		Timeout: min(cfg.Timeout, versionProbeTimeout), StdoutLimit: 256, StderrLimit: 4096}
	// The credential is read now, for this message only: a key rotated or
	// removed between messages takes effect at the next one.
	provider, why := cfg.provider()
	if why != "" {
		reply.Reason = why
		return
	}
	if tools && cfg.toolsRefused(provider) != "" {
		reply.Reason = ReasonToolsNotVerified
		return
	}
	if provider != nil && cfg.Effort != "" && executor.EffortOption(provider) != "" {
		provider.Effort, reply.Effort = cfg.Effort, cfg.Effort
	}
	if provider != nil && !provider.KeyInStore {
		spec.OpenCodeProvider = provider
		spec.Redact = []string{provider.APIKey}
	}
	if cfg.CABundle != "" {
		spec.Env = executor.CAEnv(cfg.CABundle)
	}
	run := s.runner.Run(ctx, spec)
	reply.Cleanup, reply.Reason = run.Cleanup, outcome(run)
	// The message's deadline can end a probe before its process timer. A
	// caller deadline and a process that never started stay cancellations.
	if reply.Reason == "model_timeout" || (reply.Reason == "cancelled" && run.Reason == "context_deadline" &&
		errors.Is(context.Cause(ctx), errMessageDeadline)) {
		reply.Reason = ReasonVersionTimeout
	}
	if stoppedAtLimit(ctx, run) {
		// The probe's own time limit ended it: the message ends with that
		// reason and no model process.
		reply.Stopped = run.Process
	}
	if reply.Reason != "" {
		return
	}
	release, ok := ParseVersion(string(run.Stdout.Data))
	if !ok {
		reply.Reason = "opencode_version_unsupported"
		return
	}
	reply.Version = release
	major := releaseMajor(release)
	if major < serverGeneration {
		reply.Reason = ReasonSessionUnsupported
		return
	}
	if s.version != "" && s.version != release {
		// The session's store was written by another release.
		reply.Reason = ReasonSessionVersionChanged
		return
	}
	if _, present := SystemConfig(major); present {
		// The managed profile's tool block would not be the last word.
		reply.Reason = ReasonSystemConfigPresent
		return
	}
	if shared := cfg.share(); shared != nil {
		// The version answer came from the managed environment: the login is
		// shared only by the process that needs it.
		spec.OpenCodeProvider, spec.OpenCodeShare = provider, shared
	} else {
		// A managed process's home is removed when it ends: the session's
		// store stays in the session's directory. A shared login keeps its
		// sessions where it keeps every other one.
		spec.OpenCodeDataHome = s.data
	}
	spec.Args = sessionArgs(cfg.Model, s.id)
	if cfg.Login == executor.LoginHome {
		// The process runs as the dedicated agent the executor defines, never
		// as one the account's own configuration may have loosened.
		spec.Args = slices.Insert(spec.Args, slices.Index(spec.Args, "--model"), "--agent", executor.HomeAgent)
	}
	spec.OpenCodeServerGeneration = true
	env := map[string]string{serverLogLevel: "ERROR"}
	maps.Copy(env, spec.Env)
	spec.Env = env
	spec.Stdin = []byte(m.Text)
	spec.Timeout, spec.StdoutLimit, spec.StderrLimit = cfg.Timeout, 4*maxOutput, 32<<10
	if tools {
		spec.OpenCodeTools = m.Server.Endpoint()
		spec.StdoutLimit += serverStdout(m.ServerBytes)
	}
	// OpenCode's retry notices are read as they come: a provider that keeps
	// failing ends the message (retryVerdict) instead of its whole time
	// limit. A message is also cut when its stream stays silent for the step
	// limit (A190).
	watch := newRetryWatch(ctx, stop)
	steps := newStepWatch(cfg.stepLimitOf(), stop)
	defer steps.close()
	spec.OnStdout = func(chunk []byte) {
		watch.feed(chunk)
		steps.feed(chunk)
	}
	// From here a model process was started: a message that names no session
	// has lost its conversation (Send).
	reply.modelStarted = true
	if m.Finished != nil {
		ended := make(chan struct{})
		defer close(ended)
		go endAfterFinish(m, ended, stop)
	}
	started := time.Now()
	run = s.runner.Run(ctx, spec)
	steps.close()
	out := run.Stdout.Data
	if stoppedAtLimit(ctx, run) {
		reply.Stopped = run.Process
	}
	// Whatever the outcome, the session the output named (a message cut by
	// its time limit can still be continued), the steps it started and the
	// tokens of those it finished.
	reply.StepDone, reply.SessionID = stepFinished(out), sessionOf(out)
	reply.Steps, reply.Usage = stepsSeen(out)
	reply.Cleanup, reply.Reason = run.Cleanup, outcome(run)
	confirmed := run.Cleanup == executor.CleanupConfirmed
	if confirmed && errors.Is(context.Cause(ctx), errFinished) {
		// The model had said it is finished: what it did is the answer, and
		// its process was ended for going on. A request outside the caller's
		// tools still decides (A197).
		reply.Reason = ""
		if foreignRequest(out, tools) {
			reply.Reason = "policy_blocked"
		}
		return
	}
	var listed time.Time
	var called bool
	if tools {
		listed, called = m.Server.ToolActivity()
	}
	if tools && listed.IsZero() && run.Status == executor.StatusExited && confirmed && reply.Reason == "" {
		reply.Reason = ReasonExplorationUnavailable
		if foreignRequest(out, tools) {
			reply.Reason = "policy_blocked"
		}
		return
	}
	if reply.Reason == "recovery_required" {
		return
	}
	if reply.Reason != "" {
		switch cause := context.Cause(ctx); {
		case (run.Status != executor.StatusCancelled || limitCause(ctx)) && foreignRequest(out, tools):
			// However the process ended (a limit the message applies, the
			// provider's output cap, an exit other than 0, a cut output), a
			// stream that requested a tool outside the platform's ends as it
			// does after a clean exit (A197): a limit does not give the same
			// stream a better outcome. An error event before the request
			// keeps the provider failure; the attempt's own cancellation
			// stays.
			reply.Reason = "policy_blocked"
		case errors.Is(cause, errStepLimit):
			// Not a provider failure: no status or type beside it.
			reply.Reason = ReasonStepTimeout
		case errors.Is(cause, errProviderFailing):
			var f ProviderFailure
			reply.Reason, f = watch.result()
			reply.providerRepeated = watch.repeated()
			if f != (ProviderFailure{}) {
				reply.Provider = &f
			}
		case confirmed && ctx.Err() != context.Canceled && providerLimited(run.Stderr.Data):
			reply.Reason = "model_rate_limited"
		case errors.Is(ctx.Err(), context.DeadlineExceeded) && reply.Cleanup != executor.CleanupUncertain:
			reply.Reason = "model_timeout"
		case reply.Reason == "model_unavailable" && confirmed:
			reply.Reason = providerFailure(out)
			reply.Provider = errorFailure(out, reply.Reason)
			reply.providerRepeated = watch.repeated()
			reply.capped()
		}
		return
	}
	var usage *Usage
	var session string
	reply.Text, usage, session, reply.Reason = collectText(out, tools)
	if usage != nil {
		reply.Usage = usage
	}
	if reply.Reason == "" && (session == "" || (s.id != "" && session != s.id)) {
		// The answer belongs to another session than the one continued.
		reply.Reason, reply.Text = invalidAnswer, ""
	}
	// A late catalog can arrive while the process is exiting. Check only
	// single-step answers without tool calls. A later step may have used
	// tools unavailable to the first one. Preserve errors and usage.
	if tools && !called && reply.Steps == 1 && (reply.Reason == "" || reply.Reason == ReasonAnswerEmpty) && beforeCatalog(out, started, listed) {
		reply.Text, reply.Reason = "", ReasonExplorationUnavailable
	}
	reply.Provider = errorFailure(out, reply.Reason)
	reply.providerRepeated = watch.repeated()
	if reply.capped() {
		// The reading stopped at the capped step: the usage is that of every
		// step the output finished, OpenCode's continuations included.
		_, reply.Usage = stepsSeen(out)
	}
	return
}

// OpenCode and its loopback tool server share the machine's clock. Use
// only an unambiguous ordering within this process. Older streams without
// a usable millisecond timestamp retain the ordinary tool-list check.
func beforeCatalog(raw []byte, started, listed time.Time) bool {
	if !started.Before(listed) {
		return false
	}
	first, _, _ := bytes.Cut(raw, []byte{'\n'})
	ev := readEvent(first)
	return ev.Type == "step_start" && ev.Timestamp >= started.UnixMilli() && ev.Timestamp < listed.UnixMilli()
}

// capped gives a message the provider stopped at its output cap its reason.
func (r *Reply) capped() bool {
	if r.Reason != outputCapped {
		return false
	}
	r.OutputCapReached, r.Reason = true, ReasonStepOutputCap
	return true
}

// Close removes the session's directory (its store for a managed call) and
// reports whether that was confirmed: CleanupUncertain means the task must
// end recovery_required. Close may be called again and returns the same.
func (s *Session) Close() executor.Cleanup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.cleanup
	}
	s.closed = true
	s.cleanup = executor.CleanupConfirmed
	if s.broken == "recovery_required" {
		// A process of the session may still hold the directory.
		s.cleanup = executor.CleanupUncertain
		return s.cleanup
	}
	if err := os.RemoveAll(s.dir); err != nil {
		s.cleanup = executor.CleanupUncertain
	}
	return s.cleanup
}

// sessionArgs is the `opencode run` command of a message: a private server
// (never a background service shared across runs), the message on standard
// input, and the session to continue after the first message.
func sessionArgs(model, id string) []string {
	args := []string{"run", "--standalone", "--print-logs", "--log-level", "error", "--model", model, "--format", "json"}
	if id == "" {
		return append(args, "--title", sessionTitle)
	}
	return append(args, "--session", id)
}

// sessionOf is the first session ID the event stream names ("" when none).
func sessionOf(raw []byte) string {
	for line := range bytes.Lines(raw) {
		var event struct {
			Session string `json:"sessionID"`
		}
		if json.Unmarshal(line, &event) == nil && event.Session != "" && !strings.ContainsAny(event.Session, " \t\r\n\x00") && len(event.Session) <= 128 {
			return event.Session
		}
	}
	return ""
}

// collectText reads a message's answer: the steps of one session,
// each opened by step_start and closed by step_finish; a step that ends with
// tool calls is followed by the next, and the text of the step that ends
// with stop is the answer. Only the platform's codeye_* tools may appear,
// and only in a message sent with tools (tools); any other tool use or a
// permission request is policy_blocked, also after a step the output cap
// cut (limitStop). A message whose process did not exit cleanly is
// screened the same way by Session.message (A197). Usage is summed over the steps.
//
// A step the provider stopped at its output cap (finish reason length)
// that carried no tool call and no text beyond one closed leading reasoning
// block is an empty capped step (emptyCappedStep): OpenCode asks the
// provider to go on, and the message reads on as if the step were not there
// (A196). A capped step that carried text, an
// unclosed reasoning block or a tool call, and a message whose last step is
// capped, end with outputCapped.
func collectText(raw []byte, tools bool) (text string, usage *Usage, session, reason string) {
	var buf bytes.Buffer
	var message string
	var open, done, stepTool, lastCapped bool
	for line := range bytes.Lines(raw) {
		var event struct {
			Type    string `json:"type"`
			Session string `json:"sessionID"`
			Part    struct {
				Session string `json:"sessionID"`
				Message string `json:"messageID"`
				Reason  string `json:"reason"`
				Text    string `json:"text"`
				Tool    string `json:"tool"`
				Tokens  *Usage `json:"tokens"`
			} `json:"part"`
		}
		if json.Unmarshal(line, &event) != nil || event.Session == "" {
			return "", nil, session, invalidAnswer
		}
		switch {
		case event.Type == "permission":
			return "", nil, session, "policy_blocked"
		case event.Type == "tool_use" && (!tools || !strings.HasPrefix(event.Part.Tool, executor.ToolServer+"_")):
			return "", nil, session, "policy_blocked"
		case event.Type == "error":
			return "", nil, session, errorEventReason(line)
		case event.Type == retryEvent:
			if done || (session != "" && event.Session != session) {
				return "", nil, session, invalidAnswer
			}
			continue
		}
		if event.Session != event.Part.Session || event.Part.Message == "" || done || (session != "" && session != event.Session) {
			return "", nil, session, invalidAnswer
		}
		session = event.Session
		if event.Type == "step_start" {
			if open {
				return "", nil, session, invalidAnswer
			}
			open, message, stepTool = true, event.Part.Message, false
			buf.Reset()
			continue
		}
		if !open || message != event.Part.Message {
			return "", nil, session, invalidAnswer
		}
		switch event.Type {
		case "text":
			if buf.Len()+len(event.Part.Text) > maxOutput {
				return "", nil, session, limitStop(raw, tools, "model_output_incomplete")
			}
			buf.WriteString(event.Part.Text)
		case "reasoning":
		case "tool_use":
			stepTool = true
		case "step_finish":
			open = false
			if t := event.Part.Tokens; t != nil {
				usage = usage.sum(*t)
			}
			lastCapped = false
			switch event.Part.Reason {
			case "stop":
				done = true
			case "tool-calls":
			case "length":
				if !emptyCappedStep(buf.String(), stepTool) {
					// Its text or tool call was cut: what follows may be a
					// fragment of it. A later request outside the platform's
					// tools still decides (A197).
					return "", usage, session, limitStop(raw, tools, outputCapped)
				}
				lastCapped = true
			default:
				return "", usage, session, limitStop(raw, tools, finishIncomplete(event.Part.Reason))
			}
		default:
			return "", nil, session, invalidAnswer
		}
	}
	if !done {
		if lastCapped {
			return "", usage, session, outputCapped
		}
		return "", usage, session, "model_output_incomplete"
	}
	// A leading reasoning block is not part of the answer (A190).
	text = stripReasoning(buf.String())
	if strings.TrimSpace(text) == "" {
		return "", usage, session, ReasonAnswerEmpty
	}
	return text, usage, session, ""
}

// endAfterFinish ends the message's process when it goes on longer than the
// grace after the model said it is finished.
func endAfterFinish(m Message, ended <-chan struct{}, stop func(error)) {
	select {
	case <-ended:
		return
	case <-m.Finished:
	}
	grace := m.FinishGrace
	if grace <= 0 {
		grace = DefaultFinishGrace
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-ended:
	case <-timer.C:
		stop(errFinished)
	}
}

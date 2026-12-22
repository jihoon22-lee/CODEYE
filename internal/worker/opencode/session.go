package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// Session calls (docs/REVIEW.md#세션-호출): the platform sends messages one by
// one into one OpenCode session and reads each answer as plain text. Every
// message is its own OpenCode process (`run`, then `run --session ID`) with
// the same checks, provider, profile and cleanup as a review request; the
// session's store is kept between the processes in a directory the session
// owns and removes when it closes. Nothing of the answer decides a state:
// the caller parses the text with its own fixed rules.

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

// MaxSessionMessageTimeout bounds the time limit of one session message.
// A direct review session runs for tens of minutes; the review request's
// MaxTimeout (30 minutes) is the bound of a single-answer call.
const MaxSessionMessageTimeout = 2 * time.Hour

// The session roles: a direct review session, a recheck of a candidate and a
// conversation of an analysis stage (docs/EXECUTION.md#분석-단계-실행).
const (
	SessionRoleReview  = "session"
	SessionRoleRecheck = "recheck"
	SessionRoleStage   = "stage"
)

// SessionRole reports a role whose calls are session messages.
func SessionRole(role string) bool {
	switch role {
	case SessionRoleReview, SessionRoleRecheck, SessionRoleStage:
		return true
	}
	return false
}

// ToolServer is a tool endpoint the caller of a session message opened and
// closes itself (stagetools.Server).
type ToolServer interface {
	Endpoint() *executor.ToolEndpoint
	// Listed reports whether the tool list was asked for.
	Listed() bool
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

// sessionTurn is what call needs of one session message.
type sessionTurn struct {
	dir, data string
	// id is the session to continue ("" for the first message) and version
	// the release its first message ran with.
	id, version string
	text        string
	timeout     time.Duration
	budget      *explore.Budget
	tools       *explore.Session
	server      ToolServer
	serverBytes int64
	finished    <-chan struct{}
	finishGrace time.Duration
}

// Message is one message of a session.
type Message struct {
	// Text is sent as written: no wrapper, no attachment.
	Text string
	// Explore, when set, offers the platform's read-only tools over this
	// screened snapshot for this message (its own tool server, opened and
	// closed with the message's process); nil offers no tool.
	Explore explore.Source
	// Budget bounds the message's tools; nil is the configured exploration
	// budget.
	Budget *explore.Budget
	// Tools, when set with Explore, serves the message's tools in the
	// session profile (docs/REVIEW.md#세션-프로필) on this state, which the
	// caller created once for the session (explore.NewSession): counts,
	// budget, served ranges, findings and the tool log continue from the
	// earlier messages, and Budget is not used. nil serves the per-call
	// profile.
	Tools *explore.Session
	// Server, when set, is the caller's own tool endpoint and takes the
	// place of Explore and Tools: the caller decides what its tools do and
	// keeps their log. ServerBytes bounds what the server answers over the
	// message (text, and pictures as they are encoded): every answer comes
	// back in the event stream, whose limit follows from it.
	Server      ToolServer
	ServerBytes int64
	// Finished, when set, is closed once the model said through a tool that
	// its work is finished: a process that has not ended FinishGrace later
	// (0: DefaultFinishGrace) is ended, and the message counts as answered.
	Finished    <-chan struct{}
	FinishGrace time.Duration
	// Timeout is the message's time limit (0: the role's call limit), at
	// most MaxSessionMessageTimeout.
	Timeout time.Duration
}

// Session is one OpenCode session of a review task. Its messages are sent
// one at a time; it is not for concurrent use beyond that.
type Session struct {
	cfg       Config
	runner    executor.Runner
	scratch   string
	snapshot  string
	role      string
	protected []string

	mu      sync.Mutex
	dir     string
	data    string
	id      string
	version string
	broken  string
	closed  bool
	cleanup executor.Cleanup
}

// OpenSession prepares a session of role under scratch (the attempt's
// scratch directory): its own directory, which holds the session's store
// for a managed call. Nothing is sent until the first Send.
func (cfg Config) OpenSession(runner executor.Runner, scratch, snapshotDigest, role string, protected []string) (*Session, error) {
	if !SessionRole(role) {
		return nil, errors.New("not a session role")
	}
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
	return &Session{cfg: cfg, runner: runner, scratch: scratch, snapshot: snapshotDigest, role: role,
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
// outside the platform's ends policy_blocked however it ended (A197),
// which the stages never follow up. A message whose cleanup was not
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
	case m.Timeout < 0 || m.Timeout > MaxSessionMessageTimeout, m.Tools != nil && m.Explore == nil,
		m.Server != nil && (m.Explore != nil || m.ServerBytes <= 0 || m.ServerBytes > MaxServerBytes), m.Finished != nil && m.Server == nil:
		return Reply{Reason: "invalid_review_input", Cleanup: executor.CleanupNotStarted}
	}
	q := Request{Scratch: s.scratch, SnapshotDigest: s.snapshot, Role: s.role, ProtectedRoots: s.protected, Explore: m.Explore, Input: json.RawMessage(`{}`)}
	reply := s.cfg.call(ctx, s.runner, q, &sessionTurn{dir: s.dir, data: s.data, id: s.id, version: s.version,
		text: m.Text, timeout: m.Timeout, budget: m.Budget, tools: m.Tools,
		server: m.Server, serverBytes: m.ServerBytes, finished: m.Finished, finishGrace: m.FinishGrace})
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

// sessionArgs is the `opencode run` command of a session message (2.x):
// a private server, the message on standard input, and the session to
// continue after the first message.
func sessionArgs(model, role, id string) []string {
	args := []string{"run", "--standalone", "--print-logs", "--log-level", "error", "--model", model, "--format", "json"}
	if id == "" {
		return append(args, "--title", "CODEYE "+role)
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

// collectText reads a session message's answer: the steps of one session,
// each opened by step_start and closed by step_finish; a step that ends with
// tool calls is followed by the next, and the text of the step that ends
// with stop is the answer. Only the platform's codeye_* tools may appear,
// and only in a message sent with tools (tools); any other tool use or a
// permission request is policy_blocked, also after a step the output cap
// cut (limitStop). A message whose process did not exit cleanly is
// screened the same way by call (A197). Usage is summed over the steps.
//
// A step the provider stopped at its output cap (finish reason length)
// that carried no tool call and no text beyond one closed leading reasoning
// block is an empty capped step (emptyCappedStep): OpenCode asks the
// provider to go on, and the message reads on as if the step were not there
// (A196). capped counts those steps. A capped step that carried text, an
// unclosed reasoning block or a tool call, and a message whose last step is
// capped, end with LimOutputCapReached.
func collectText(raw []byte, tools bool) (text string, usage *Usage, turns int, session, reason string, capped int) {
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
			return "", nil, turns, session, invalidAnswer, capped
		}
		switch {
		case event.Type == "permission":
			return "", nil, turns, session, "policy_blocked", capped
		case event.Type == "tool_use" && (!tools || !strings.HasPrefix(event.Part.Tool, executor.ToolServer+"_")):
			return "", nil, turns, session, "policy_blocked", capped
		case event.Type == "error":
			return "", nil, turns, session, errorEventReason(line), capped
		case event.Type == retryEvent:
			if done || (session != "" && event.Session != session) {
				return "", nil, turns, session, invalidAnswer, capped
			}
			continue
		}
		if event.Session != event.Part.Session || event.Part.Message == "" || done || (session != "" && session != event.Session) {
			return "", nil, turns, session, invalidAnswer, capped
		}
		session = event.Session
		if event.Type == "step_start" {
			if open {
				return "", nil, turns, session, invalidAnswer, capped
			}
			open, message, stepTool = true, event.Part.Message, false
			buf.Reset()
			continue
		}
		if !open || message != event.Part.Message {
			return "", nil, turns, session, invalidAnswer, capped
		}
		switch event.Type {
		case "text":
			if buf.Len()+len(event.Part.Text) > maxOutput {
				return "", nil, turns, session, limitStop(raw, tools, "model_output_incomplete"), capped
			}
			buf.WriteString(event.Part.Text)
		case "reasoning":
		case "tool_use":
			stepTool = true
		case "step_finish":
			open = false
			turns++
			if t := event.Part.Tokens; t != nil {
				if usage == nil {
					usage = &Usage{}
				}
				usage.Input += t.Input
				usage.Output += t.Output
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
					return "", usage, turns, session, limitStop(raw, tools, LimOutputCapReached), capped
				}
				capped++
				lastCapped = true
			default:
				return "", usage, turns, session, limitStop(raw, tools, finishIncomplete(event.Part.Reason)), capped
			}
		default:
			return "", nil, turns, session, invalidAnswer, capped
		}
	}
	if !done {
		if lastCapped {
			return "", usage, turns, session, LimOutputCapReached, capped
		}
		return "", usage, turns, session, "model_output_incomplete", capped
	}
	// A leading reasoning block is not part of the answer (A190).
	text = stripReasoning(buf.String())
	if strings.TrimSpace(text) == "" {
		return "", usage, turns, session, ReasonAnswerEmpty, capped
	}
	return text, usage, turns, session, "", capped
}

// endAfterFinish ends the message's process when it goes on longer than the
// grace after the model said it is finished.
func (st *sessionTurn) endAfterFinish(ended <-chan struct{}, stop func(error)) {
	select {
	case <-ended:
		return
	case <-st.finished:
	}
	grace := st.finishGrace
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

package opencode

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// sessionLine is one event of a session message's stream.
func sessionLine(kind string, extra map[string]any) string {
	part := map[string]any{"type": kind, "sessionID": "ses_s", "messageID": "msg_s"}
	for k, v := range extra {
		part[k] = v
	}
	line, _ := json.Marshal(map[string]any{"type": kind, "sessionID": "ses_s", "part": part})
	return string(line) + "\n"
}

// pacedRunner is a fake OpenCode whose model run prints lines through
// Spec.OnStdout, waiting gap before each, and then either exits 0 (answer
// true) or waits in silence until the call's context ends and reports the
// cancel with confirmed cleanup, as the executor does.
type pacedRunner struct {
	lines  []string
	gap    time.Duration
	answer bool
	runs   atomic.Int32
}

func (r *pacedRunner) Run(ctx context.Context, s executor.Spec) executor.Result {
	if reflect.DeepEqual(s.Args, []string{"--version"}) {
		return successful("opencode v2.4.5\n")
	}
	r.runs.Add(1)
	var out strings.Builder
	for _, l := range r.lines {
		select {
		case <-ctx.Done():
		case <-time.After(r.gap):
		}
		if ctx.Err() != nil {
			break
		}
		out.WriteString(l)
		if s.OnStdout != nil {
			s.OnStdout([]byte(l))
		}
	}
	if r.answer && ctx.Err() == nil {
		return successful(out.String())
	}
	<-ctx.Done()
	return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(out.String())}}
}

func stepSession(t *testing.T, cfg Config, scratch, role string, r executor.Runner) *Session {
	t.Helper()
	s, err := cfg.OpenSession(r, scratch, strings.Repeat("0", 64), role, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func answerLines(text string) []string {
	return []string{sessionLine("step_start", nil), sessionLine("text", map[string]any{"text": text}),
		sessionLine("step_finish", map[string]any{"reason": "stop", "tokens": map[string]int{"input": 4, "output": 2}})}
}

// TC-1584: a session-role call whose stream goes silent for the step limit
// is cut with model_step_timeout after the same process stop and cleanup
// confirmation as the time limit; it carries no provider detail, keeps the
// session it named and its usage, and says whether a step had finished. A
// call that keeps sending events for longer than the step limit is not cut.
func TestSessionStepLimitCutsASilentStream(t *testing.T) {
	cfg := keyConfig(t)
	cfg.stepLimit = 150 * time.Millisecond
	t.Run("silent from the start", func(t *testing.T) {
		r := &pacedRunner{}
		s := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, r)
		begin := time.Now()
		got := s.Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Reason != ReasonStepTimeout || got.Cleanup != executor.CleanupConfirmed || got.Provider != nil || got.StepDone || got.StepEarlier {
			t.Fatalf("%+v", got)
		}
		if time.Since(begin) > 10*time.Second {
			t.Fatal("the step limit did not end the call")
		}
	})
	t.Run("silent after one step", func(t *testing.T) {
		lines := []string{sessionLine("step_start", nil), sessionLine("step_finish", map[string]any{"reason": "tool-calls", "tokens": map[string]int{"input": 9, "output": 1}}),
			sessionLine("step_start", nil)}
		r := &pacedRunner{lines: lines, gap: 10 * time.Millisecond}
		s := stepSession(t, cfg, t.TempDir(), SessionRoleReview, r)
		got := s.Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
		if got.Reason != ReasonStepTimeout || !got.StepDone || got.SessionID != "ses_s" || got.Usage == nil || got.Usage.Input != 9 {
			t.Fatalf("%+v", got)
		}
		// The session stays open for a follow-up.
		r.lines, r.answer = answerLines("남은 것 없음"), true
		if f := s.Send(t.Context(), Message{Text: "마무리", Timeout: 30 * time.Second}); f.Reason != "" || f.Text != "남은 것 없음" {
			t.Fatalf("follow-up %+v", f)
		}
	})
	t.Run("steady events", func(t *testing.T) {
		lines := []string{sessionLine("step_start", nil)}
		for range 8 {
			lines = append(lines, sessionLine("reasoning", map[string]any{"text": "..."}))
		}
		lines = append(lines, answerLines("답")[1:]...)
		r := &pacedRunner{lines: lines, gap: 60 * time.Millisecond, answer: true}
		s := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, r)
		got := s.Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Reason != "" || got.Text != "답" || !got.StepDone {
			t.Fatalf("%+v", got)
		}
	})
}

// TC-1584: a step cut whose cleanup is not confirmed is recovery_required
// and leaves no strike; the record's outcome code is the adapter's.
func TestStepCutWithUncertainCleanup(t *testing.T) {
	if record.StepTimeoutOutcome != ReasonStepTimeout {
		t.Fatal("record and adapter name the step limit differently")
	}
	cfg := keyConfig(t)
	cfg.stepLimit = 50 * time.Millisecond
	scratch := t.TempDir()
	runner := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		<-ctx.Done()
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupUncertain}
	})
	got := stepSession(t, cfg, scratch, SessionRoleReview, runner).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
	if got.Reason != "recovery_required" || got.Cleanup != executor.CleanupUncertain {
		t.Fatalf("%+v", got)
	}
	if n := countStrikes(scratch, stepBase(cfg.Model)); n != 0 {
		t.Fatalf("%d strikes", n)
	}
}

// TC-1584: a single-answer call has no step limit: a silent wait longer
// than the step limit before its answer is still answered.
func TestSingleAnswerCallHasNoStepLimit(t *testing.T) {
	cfg := localConfig(t, 30*time.Second)
	cfg.stepLimit = 50 * time.Millisecond
	var sawTap bool
	runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		sawTap = s.OnStdout != nil
		time.Sleep(300 * time.Millisecond)
		proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
		return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
	})
	got := cfg.Review(t.Context(), runner, probeRequest(t, t.TempDir()))
	if got.Reason != "" || got.StepDone || got.StepEarlier || !sawTap {
		t.Fatalf("%+v", got)
	}
}

// TC-1585: stepStrikes session-role calls in a row of one attempt cut
// before finishing a step hold the model: every later session-role call of
// the attempt ends at once with model_step_timeout, not started and marked
// as ended by the earlier result, and no process starts. A call that
// finishes a step in between clears the strikes; the hold, once made, stays.
func TestStepStrikesHoldTheModel(t *testing.T) {
	cfg := keyConfig(t)
	cfg.stepLimit = 60 * time.Millisecond
	cut := func(t *testing.T, scratch string, r *pacedRunner) Reply {
		t.Helper()
		s := stepSession(t, cfg, scratch, SessionRoleReview, r)
		return s.Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
	}
	t.Run("four in a row", func(t *testing.T) {
		scratch, silent := t.TempDir(), &pacedRunner{}
		for i := range stepStrikes {
			if got := cut(t, scratch, silent); got.Reason != ReasonStepTimeout || got.StepEarlier {
				t.Fatalf("call %d: %+v", i+1, got)
			}
		}
		if !stepHeld(scratch, cfg.Model) {
			t.Fatal("no hold after four strikes")
		}
		before := silent.runs.Load()
		answering := &pacedRunner{lines: answerLines("답"), answer: true}
		for _, role := range []string{SessionRoleReview, SessionRoleRecheck} {
			s := stepSession(t, cfg, scratch, role, answering)
			got := s.Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
			if got.Reason != ReasonStepTimeout || !got.StepEarlier || got.Cleanup != executor.CleanupNotStarted || got.RequestDigest != "" || got.Provider != nil {
				t.Fatalf("%s: %+v", role, got)
			}
		}
		if answering.runs.Load() != 0 || silent.runs.Load() != before {
			t.Fatal("a held call started a process")
		}
		// A single-answer call is not held by it.
		if r := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful("opencode v2.4.5\n")
			}
			proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
			return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
		}), Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "probe", Instructions: "x", Input: json.RawMessage(`{}`)}); r.Reason != "" {
			t.Fatalf("single answer %+v", r)
		}
	})
	t.Run("a finished step clears the strikes", func(t *testing.T) {
		scratch, silent := t.TempDir(), &pacedRunner{}
		for range stepStrikes - 1 {
			cut(t, scratch, silent)
		}
		// A cut call that finished a step clears them too.
		stepped := &pacedRunner{lines: []string{sessionLine("step_start", nil), sessionLine("step_finish", map[string]any{"reason": "tool-calls"})}}
		if got := cut(t, scratch, stepped); got.Reason != ReasonStepTimeout || !got.StepDone {
			t.Fatalf("%+v", got)
		}
		for range stepStrikes - 1 {
			cut(t, scratch, silent)
		}
		if stepHeld(scratch, cfg.Model) {
			t.Fatal("held although a step finished between the strikes")
		}
		cut(t, scratch, silent)
		if !stepHeld(scratch, cfg.Model) {
			t.Fatal("no hold after four strikes in a row")
		}
		// The hold stays after a finished step.
		noteStep(scratch, cfg.Model, Reply{StepDone: true, Cleanup: executor.CleanupConfirmed})
		if !stepHeld(scratch, cfg.Model) {
			t.Fatal("a finished step lifted the hold")
		}
	})
	t.Run("another model is not held", func(t *testing.T) {
		scratch := t.TempDir()
		for range stepStrikes {
			strikeStep(scratch, cfg.Model)
		}
		if !stepHeld(scratch, cfg.Model) || stepHeld(scratch, "anthropic/other") {
			t.Fatal("hold of the wrong model")
		}
	})
}

// TC-1585: strikes written by parallel workers of one attempt are each
// kept: four concurrent writers hold the model, three do not.
func TestConcurrentStepStrikes(t *testing.T) {
	for _, n := range []int{stepStrikes - 1, stepStrikes, 3 * stepStrikes} {
		scratch := t.TempDir()
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() { strikeStep(scratch, "opencode/fixture") })
		}
		wg.Wait()
		if got, want := stepHeld(scratch, "opencode/fixture"), n >= stepStrikes; got != want {
			t.Fatalf("%d writers: held %v", n, got)
		}
		if got := countStrikes(scratch, stepBase("opencode/fixture")); got != n {
			t.Fatalf("%d writers left %d strikes", n, got)
		}
	}
}

// TC-1586: a session answer loses one leading reasoning block: a closed
// block goes with the whitespace after it; an opening tag without its
// closing tag makes the whole text reasoning (an empty answer); a tag later
// in the text and a text without one stay as written. A single-answer call
// reads its text as before.
func TestSessionAnswerDropsALeadingReasoningBlock(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"[THINK]생각\n[/THINK]\n\n결론: 유지", "결론: 유지"},
		{"  \n<think>a</think>질문 1: 왜?", "질문 1: 왜?"},
		{"[THINK]a[/THINK]b[/THINK]c", "b[/THINK]c"},
		{"[THINK]끝나지 않는 생각", ""},
		{"<think>", ""},
		{"결론: 유지\n[THINK]x[/THINK]", "결론: 유지\n[THINK]x[/THINK]"},
		{"<THINK>x</THINK>y", "<THINK>x</THINK>y"},
		{"  그대로  ", "  그대로  "},
	} {
		if got := stripReasoning(tc.in); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
		}
	}
	cfg := keyConfig(t)
	for in, want := range map[string]Reply{
		"[THINK]숨은 주장[/THINK]\n질문 1: 무엇을 하는가?": {Text: "질문 1: 무엇을 하는가?"},
		"[THINK]숨은 주장":           {Reason: ReasonAnswerEmpty},
		"질문 1: [THINK]x[/THINK]": {Text: "질문 1: [THINK]x[/THINK]"},
	} {
		r := &pacedRunner{lines: answerLines(in), answer: true}
		got := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, r).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Text != want.Text || got.Reason != want.Reason || got.Usage == nil || got.Usage.Output != 2 {
			t.Errorf("%q: %+v", in, got)
		}
	}
	// The excerpt path reads the same text as it did: the block is not
	// removed, so the answer is not the clean envelope.
	runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
		return successful(events(`[THINK]x[/THINK]{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
	})
	got := localConfig(t, 30*time.Second).Review(t.Context(), runner, probeRequest(t, t.TempDir()))
	if got.Reason == "" && len(got.Recovered) == 0 {
		t.Fatalf("the excerpt path removed the block: %+v", got)
	}
}

// TC-1592: a message whose answer is empty finished normally: the session
// stays open and the next message continues it.
func TestSessionStaysOpenAfterAnEmptyAnswer(t *testing.T) {
	cfg := keyConfig(t)
	var args [][]string
	runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		args = append(args, s.Args)
		text := "[THINK]생각뿐"
		if len(args) > 1 {
			text = "질문 1: 무엇인가?"
		}
		return successful(strings.Join(answerLines(text), ""))
	})
	s := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, runner)
	if got := s.Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second}); got.Reason != ReasonAnswerEmpty || got.SessionID != "ses_s" {
		t.Fatalf("%+v", got)
	}
	got := s.Send(t.Context(), Message{Text: "형식", Timeout: 30 * time.Second})
	if got.Reason != "" || got.Text != "질문 1: 무엇인가?" {
		t.Fatalf("%+v", got)
	}
	if i := slices.Index(args[1], "--session"); i < 0 || args[1][i+1] != "ses_s" {
		t.Fatalf("second run %v", args[1])
	}
}

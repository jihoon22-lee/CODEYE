package opencode

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1611: a message sends the configured effort and says so; without one
// it sends none. The profile declares no output cap of its own for a key
// credential and keeps the limits of a configuration file's model.
func TestEffortReachesTheMessage(t *testing.T) {
	send := func(cfg Config) (executor.Spec, Reply) {
		var seen executor.Spec
		reply := ask(t.Context(), t, cfg, t.TempDir(), captureRun(&seen))
		if reply.Reason != "" || seen.OpenCodeProvider == nil {
			t.Fatalf("%+v", reply)
		}
		return seen, reply
	}
	cfg := keyConfig(t)
	if spec, reply := send(cfg); spec.OpenCodeProvider.Effort != "" || reply.Effort != "" {
		t.Fatalf("no effort: %+v %+v", spec.OpenCodeProvider, reply)
	}
	cfg.Effort = "xhigh"
	spec, reply := send(cfg)
	if spec.OpenCodeProvider.Effort != "xhigh" || reply.Effort != "xhigh" {
		t.Fatalf("xhigh: %+v %+v", spec.OpenCodeProvider, reply)
	}
	if profile := executor.ManagedProfile(cfg.Model, spec.OpenCodeProvider, time.Minute, nil); strings.Contains(profile, `"output":`) || !strings.Contains(profile, `"xhigh"`) {
		t.Fatalf("profile %s", profile)
	}
	file := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(file, []byte(withoutToolSources(registeredFile("http://127.0.0.1:9", filepath.Join(t.TempDir(), "m"), "http://127.0.0.1:9/mcp", "max_tokens", true, 131072))), 0o600); err != nil {
		t.Fatal(err)
	}
	native := Config{Executable: cfg.Executable, Model: "local/Local LLM", ConfigFile: file, Timeout: time.Minute}
	spec, _ = send(native)
	if profile := executor.ManagedProfile(native.Model, spec.OpenCodeProvider, time.Minute, nil); !strings.Contains(profile, `"context":1048576`) || !strings.Contains(profile, `"output":131072`) {
		t.Fatalf("configuration file model: %s", profile)
	}
}

// A provider kind whose effort option was not verified gets no effort, and
// the reply names none.
func TestEffortNotSentToAnUnverifiedProvider(t *testing.T) {
	path := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"google","api_key":"k-one"}`, 0o600)
	keyless := localConfig(t, time.Minute)
	google := Config{Executable: keyless.Executable, Model: "google/gemini-fixture", CredentialFile: path, Timeout: time.Minute}
	for _, cfg := range []Config{keyless, google} {
		cfg.Effort = "high"
		var seen executor.Spec
		if reply := ask(t.Context(), t, cfg, t.TempDir(), captureRun(&seen)); reply.Reason != "" || reply.Effort != "" || (seen.OpenCodeProvider != nil && seen.OpenCodeProvider.Effort != "") {
			t.Fatalf("%s: %+v", cfg.Model, reply)
		}
	}
}

// The configured effort is one of the platform's levels.
func TestValidSettings(t *testing.T) {
	for effort, ok := range map[string]bool{"": true, "low": true, "max": true, "extreme": false, "HIGH": false} {
		if err := (Config{Effort: effort}).ValidSettings(); (err == nil) != ok {
			t.Errorf("%q: %v", effort, err)
		}
	}
}

// capLines is a message whose step the provider stopped at its output cap
// with reasoning only; on 2.x OpenCode then asks to go on twice and ends
// with its output-limit error when those are cut too.
func capLines(continuations bool) []string {
	capped := []string{sessionLine("step_start", nil), sessionLine("reasoning", map[string]any{"text": "..."}),
		sessionLine("step_finish", map[string]any{"reason": "length", "tokens": map[string]int{"input": 50, "output": 2000}})}
	if !continuations {
		return capped
	}
	out := append(append(append([]string{}, capped...), capped...), capped...)
	return append(out, `{"type":"error","sessionID":"ses_s","error":{"type":"output-limit","message":"Response still truncated after two output token limit continuations"}}`+"\n")
}

// TC-1612: a session message the provider stopped at its output cap ends
// with model_step_output_cap: a capped step that carried text, even when
// OpenCode's continuation then answered (exit 0), and capped steps that
// ended with its output-limit error (exit 1). It is not the empty answer,
// not the step limit, not a provider failure (no detail, no hold).
// The reply keeps the session and the billed tokens of every capped step.
func TestSessionCapStopHasItsOwnReason(t *testing.T) {
	cfg := keyConfig(t)
	for _, tc := range []struct {
		name   string
		stdout string
		exit   int
		output int64
	}{
		{"capped text, continuation answered", strings.Join(append(cappedText("부분 답"), answerLines("답")...), ""), 0, 2002},
		{"continuations cut too", strings.Join(capLines(true), ""), 1, 6000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
				if reflect.DeepEqual(s.Args, []string{"--version"}) {
					return successful("opencode v2.4.5\n")
				}
				code := tc.exit
				return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(tc.stdout)}}
			})
			got := stepSession(t, cfg, scratch, runner).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
			if got.Reason != ReasonStepOutputCap || !got.OutputCapReached || !got.CapStopped() || got.Text != "" ||
				got.Provider != nil || got.SessionID != "ses_s" || got.Usage == nil || got.Usage.Output != tc.output || got.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("%+v usage %+v", got, got.Usage)
			}
			if ProviderReason(got.Reason) {
				t.Fatal("a cap stop read as a provider failure")
			}
			if _, held := heldReason(scratch, cfg.Model, time.Now()); held {
				t.Fatal("a cap stop held the provider")
			}
		})
	}
}

// TC-1613: a message the provider stopped at its output cap neither strikes
// toward the step-limit hold nor clears the strikes before it, the exit 0
// way (last step capped) and the exit 1 way (OpenCode's output-limit error);
// the hold and its count are otherwise as before.
func TestCapStopLeavesTheStepStrikes(t *testing.T) {
	cfg := keyConfig(t)
	scratch := t.TempDir()
	for range stepStrikes - 1 {
		strikeStep(scratch, cfg.Model)
	}
	capped := &pacedRunner{lines: capLines(false), answer: true}
	for range 3 {
		got := stepSession(t, cfg, scratch, capped).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
		if got.Reason != ReasonStepOutputCap || !got.StepDone || got.StepEarlier {
			t.Fatalf("%+v", got)
		}
	}
	limitError := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		code := 1
		return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(strings.Join(capLines(true), ""))}}
	})
	if got := stepSession(t, cfg, scratch, limitError).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second}); got.Reason != ReasonStepOutputCap || !got.CapStopped() {
		t.Fatalf("output-limit error: %+v", got)
	}
	if n := countStrikes(scratch, stepBase(cfg.Model)); n != stepStrikes-1 {
		t.Fatalf("%d strikes after cap stops, want %d", n, stepStrikes-1)
	}
	if stepHeld(scratch, cfg.Model) {
		t.Fatal("cap stops held the model")
	}
	// The next step cut still completes the four in a row.
	strikeStep(scratch, cfg.Model)
	if !stepHeld(scratch, cfg.Model) {
		t.Fatal("no hold after four strikes around cap stops")
	}
	// A held attempt sends no message.
	got := stepSession(t, cfg, scratch, capped).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
	if got.Reason != ReasonStepTimeout || !got.StepEarlier {
		t.Fatalf("%+v", got)
	}
}

// cappedText is a step the provider stopped at its output cap after it had
// written text.
func cappedText(text string) []string {
	return []string{sessionLine("step_start", nil), sessionLine("text", map[string]any{"text": text}),
		sessionLine("step_finish", map[string]any{"reason": "length", "tokens": map[string]int{"input": 50, "output": 2000}})}
}

// TC-1619: a capped step that carried no answer text (a closed reasoning
// block only counts as none) and no tool call does not end the message: when a
// later step finishes normally the message keeps the outcome and text of
// the steps after it, sums the usage of every step and clears the step strikes as any finished message does. A capped
// step with text, an unclosed reasoning block or a tool call, and a message
// whose last step is capped, still end at the cap: after an unclosed block
// the continuation goes on inside it, and its text is no answer.
func TestEmptyCappedStepIsSkipped(t *testing.T) {
	empty := capLines(false)
	thinkOnly := cappedText("[THINK]닫힌 생각[/THINK]\n")
	thinkOpen := cappedText("[THINK]생각 중")
	thinkTail := answerLines("생각 계속[/THINK]\n결론: refuted")
	toolStep := []string{sessionLine("step_start", nil), sessionLine("tool_use", map[string]any{"tool": "codeye_read_source"}),
		sessionLine("step_finish", map[string]any{"reason": "tool-calls", "tokens": map[string]int{"input": 9, "output": 1}})}
	cappedTool := []string{sessionLine("step_start", nil), sessionLine("tool_use", map[string]any{"tool": "codeye_read_source"}),
		sessionLine("step_finish", map[string]any{"reason": "length", "tokens": map[string]int{"input": 9, "output": 2000}})}
	join := func(parts ...[]string) []byte { return []byte(strings.Join(slices.Concat(parts...), "")) }
	for _, tc := range []struct {
		name   string
		raw    []byte
		tools  bool
		text   string
		reason string
	}{
		{"empty, then answered", join(empty, answerLines("답")), false, "답", ""},
		{"closed reasoning only, then answered", join(thinkOnly, answerLines("답")), false, "답", ""},
		{"unclosed reasoning, then its tail", join(thinkOpen, thinkTail), false, "", outputCapped},
		{"unclosed reasoning, then answered", join(thinkOpen, answerLines("답")), false, "", outputCapped},
		{"closed reasoning and text", join(cappedText("<think>생각</think> 부분"), answerLines("답")), false, "", outputCapped},
		{"two empty, then answered", join(empty, empty, answerLines("답")), false, "답", ""},
		{"empty, then tool calls and an answer", join(empty, toolStep, answerLines("답")), true, "답", ""},
		{"empty, then an empty answer", join(empty, answerLines("[THINK]x")), false, "", ReasonAnswerEmpty},
		{"capped text, then answered", join(cappedText("부분"), answerLines("답")), false, "", outputCapped},
		{"capped tool call, then answered", join(cappedTool, answerLines("답")), true, "", outputCapped},
		{"answered, then empty capped last", join(toolStep, empty), true, "", outputCapped},
		{"empty capped only", join(empty), false, "", outputCapped},
	} {
		text, usage, _, reason := collectText(tc.raw, tc.tools)
		if text != tc.text || reason != tc.reason || usage == nil {
			t.Errorf("%s: text %q reason %q usage %+v", tc.name, text, reason, usage)
		}
	}
	// Through the message: answered, the usage of every step, the strikes
	// cleared.
	cfg := keyConfig(t)
	scratch := t.TempDir()
	for range stepStrikes - 1 {
		strikeStep(scratch, cfg.Model)
	}
	r := &pacedRunner{lines: slices.Concat(empty, empty, answerLines("답")), answer: true}
	got := stepSession(t, cfg, scratch, r).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
	if got.Reason != "" || got.Text != "답" || got.OutputCapReached || got.CapStopped() || got.Usage == nil || got.Usage.Output != 4002 || got.Usage.Input != 104 {
		t.Fatalf("%+v usage %+v", got, got.Usage)
	}
	if n := countStrikes(scratch, stepBase(cfg.Model)); n != 0 {
		t.Fatalf("%d strikes after an answered message", n)
	}
}

// TC-1612: a provider error after an empty capped step is that provider
// failure, with the same reason, detail and hold record (a strike for the
// rate limit and a 5xx outage, the attempt's hold for the typed
// authentication failure)
// whether the process exits 0 or 1: the empty step does not turn the
// failure into a cap stop. After a capped step with text the error stays the
// cap stop, as on exit 0, and an exit 1 with no error event after an empty
// capped step is the cap stop too, and so is OpenCode's own output-limit
// error, with or without an empty capped step before it.
func TestProviderErrorAfterEmptyCappedStep(t *testing.T) {
	errLine := func(kind string, status int) string {
		return `{"type":"error","sessionID":"ses_s","error":{"type":"` + kind + `","status":` + strconv.Itoa(status) + `}}` + "\n"
	}
	cfg := keyConfig(t)
	type hold struct {
		Reason, Error   string
		Status          int
		Strike, Attempt bool
	}
	send := func(t *testing.T, lines []string, exit int) (Reply, *hold) {
		t.Helper()
		scratch := t.TempDir()
		runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful("opencode v2.4.5\n")
			}
			code := exit
			return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(strings.Join(lines, ""))}}
		})
		got := stepSession(t, cfg, scratch, runner).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		h, ok := readHeld(scratch, cfg.Model)
		if !ok {
			return got, nil
		}
		return got, &hold{h.Reason, h.Error, h.Status, h.Strike, h.Until == 0}
	}
	for _, tc := range []struct {
		name   string
		kind   string
		status int
		reason string
		held   hold
	}{
		{"rate limit", "provider.rate-limit", 429, "model_rate_limited", hold{"model_rate_limited", "provider.rate-limit", 429, true, false}},
		{"auth", "provider.auth", 401, ReasonAuthFailed, hold{ReasonAuthFailed, "provider.auth", 401, false, true}},
		// A 5xx outage: the outage rule reads the status from the call
		// records, and a first 5xx of the attempt is a strike (strikeWorthy).
		{"outage", "provider.internal", 503, "model_unavailable", hold{"model_unavailable", "provider.internal", 503, true, false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := slices.Concat(capLines(false), []string{errLine(tc.kind, tc.status)})
			zero, zeroHeld := send(t, lines, 0)
			one, oneHeld := send(t, lines, 1)
			if zero.Reason != tc.reason || zero.Provider == nil || zero.Provider.Status != tc.status || zero.OutputCapReached || zeroHeld == nil || *zeroHeld != tc.held {
				t.Fatalf("exit 0: %+v provider %+v held %+v", zero, zero.Provider, zeroHeld)
			}
			if one.Reason != zero.Reason || one.Provider == nil || *one.Provider != *zero.Provider || one.OutputCapReached || one.CapStopped() || oneHeld == nil || *oneHeld != *zeroHeld {
				t.Fatalf("exit 1: %+v provider %+v held %+v", one, one.Provider, oneHeld)
			}
			// After a capped step with text the error is the cap stop.
			cut := slices.Concat(cappedText("부분"), []string{errLine(tc.kind, tc.status)})
			for _, exit := range []int{0, 1} {
				if got, held := send(t, cut, exit); got.Reason != ReasonStepOutputCap || got.Provider != nil || held != nil {
					t.Fatalf("capped text, exit %d: %+v provider %+v held %v", exit, got, got.Provider, held)
				}
			}
		})
	}
	// OpenCode's own output-limit error, after an empty capped step or with
	// no capped step before it: the cap stop, no provider failure, no hold.
	limit := `{"type":"error","sessionID":"ses_s","error":{"type":"` + outputLimitError + `","message":"Response still truncated"}}` + "\n"
	for name, lines := range map[string][]string{
		"empty capped step, then output-limit": slices.Concat(capLines(false), []string{limit}),
		"output-limit alone":                   slices.Concat([]string{sessionLine("step_start", nil)}, []string{limit}),
	} {
		if got, held := send(t, lines, 1); got.Reason != ReasonStepOutputCap || !got.CapStopped() || got.Provider != nil || held != nil {
			t.Fatalf("%s: %+v provider %+v held %+v", name, got, got.Provider, held)
		}
	}
	// Exit 1 with no error event after an empty capped step: the cap stop.
	for _, lines := range [][]string{capLines(false), slices.Concat(capLines(false), answerLines("답")[:2])} {
		if got, held := send(t, lines, 1); got.Reason != ReasonStepOutputCap || !got.CapStopped() || got.Provider != nil || held != nil {
			t.Fatalf("exit 1 without an error: %+v held %+v", got, held)
		}
	}
}

// TC-1612: a tool call outside the platform's tools or a permission request
// next to an empty capped step ends the message policy_blocked, before or
// after the capped step.
func TestForeignToolAroundCappedStep(t *testing.T) {
	bash := []string{sessionLine("step_start", nil), sessionLine("tool_use", map[string]any{"tool": "bash"}),
		sessionLine("step_finish", map[string]any{"reason": "tool-calls", "tokens": map[string]int{"input": 9, "output": 1}})}
	join := func(parts ...[]string) []byte { return []byte(strings.Join(slices.Concat(parts...), "")) }
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"empty capped step, then bash", join(capLines(false), bash, answerLines("답"))},
		{"bash, then empty capped step", join(bash, capLines(false), answerLines("답"))},
		{"empty capped step, then a permission request", join(capLines(false), []string{sessionLine("permission", nil)}, answerLines("답"))},
	} {
		if _, _, _, reason := collectText(tc.raw, true); reason != "policy_blocked" {
			t.Errorf("%s: %q", tc.name, reason)
		}
	}
}

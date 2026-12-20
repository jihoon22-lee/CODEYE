package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-1610: the session roles take effort and output_tokens with the bounds
// of the other roles; a model, a time limit or a switch of direct reading
// on a session role is refused with a rule that names the setting, and so
// is a cap out of range.
func TestSessionRoleSettings(t *testing.T) {
	for _, role := range []string{SessionRoleReview, SessionRoleRecheck} {
		if !SettingRole(role) {
			t.Fatalf("%s is not a setting role", role)
		}
		if err := ValidRoleSettings("", map[string]RoleSetting{role: {Effort: "low", OutputTokens: MinOutputTokens}}); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if err := ValidRoleSettings("", map[string]RoleSetting{role: {OutputTokens: MaxRoleOutputTokens}}); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		on := true
		for field, r := range map[string]RoleSetting{
			"model":           {Model: "claude-sonnet-5-5"},
			"timeout_seconds": {TimeoutSeconds: 600},
			"explore":         {Explore: &on},
			"output_tokens":   {OutputTokens: MinOutputTokens - 1},
			"effort":          {Effort: "huge"},
		} {
			err := ValidRoleSettings("", map[string]RoleSetting{role: r})
			var se *SettingsError
			if !errors.As(err, &se) || se.Role != role || se.Field != field {
				t.Errorf("%s.%s: %v", role, field, err)
			}
			if field == "model" || field == "timeout_seconds" {
				if !strings.Contains(err.Error(), "session roles") {
					t.Errorf("%s.%s: the rule does not say why: %v", role, field, err)
				}
			}
		}
	}
	// The live probe stays outside the settings.
	if err := ValidRoleSettings("", map[string]RoleSetting{"probe": {Effort: "low"}}); err == nil {
		t.Fatal("probe accepted")
	}
}

// sessionSpec sends one message of role through cfg and returns the model
// process's spec and the reply.
func sessionSpec(t *testing.T, cfg Config, role string) (executor.Spec, Reply) {
	t.Helper()
	var got executor.Spec
	runner := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		got = s
		return successful(strings.Join(answerLines("답"), ""))
	})
	s := stepSession(t, cfg, t.TempDir(), role, runner)
	return got, s.Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
}

// TC-1611: a session-role call sends its role's effort (else the model's)
// and declares its role's output cap as the model entry's output limit,
// and the reply names the cap. Without output_tokens for the role nothing
// is declared, also for a Claude model at effort xhigh, whose review roles
// get the high-effort cap: the call is the same as before the setting. A
// provider kind that cannot carry the cap runs without it and says so.
func TestSessionRoleCapAndEffortReachTheCall(t *testing.T) {
	base := keyConfig(t)
	plain, plainReply := sessionSpec(t, base, SessionRoleRecheck)
	if plain.OpenCodeProvider == nil || plain.OpenCodeProvider.OutputTokens != 0 || plain.OpenCodeProvider.Effort != "" || plainReply.OutputCap != 0 {
		t.Fatalf("no setting: %+v %+v", plain.OpenCodeProvider, plainReply)
	}
	// Another role's settings and the model-wide effort leave the session
	// call's cap alone; xhigh on Claude declares nothing for a session role.
	other := base
	other.Effort = "xhigh"
	other.Roles = map[string]RoleSetting{"investigate": {OutputTokens: 48000}}
	spec, reply := sessionSpec(t, other, SessionRoleRecheck)
	if spec.OpenCodeProvider.OutputTokens != 0 || spec.OpenCodeProvider.Effort != "xhigh" || reply.OutputCap != 0 || reply.Effort != "xhigh" {
		t.Fatalf("model-wide xhigh: %+v %+v", spec.OpenCodeProvider, reply)
	}
	withoutEffort := *spec.OpenCodeProvider
	withoutEffort.Effort = ""
	if !reflect.DeepEqual(plain.Args, spec.Args) ||
		executor.ManagedServerProfile(base.Model, plain.OpenCodeProvider, time.Minute, true) != executor.ManagedServerProfile(base.Model, &withoutEffort, time.Minute, true) {
		t.Fatal("a session call without a role cap changed")
	}
	for _, role := range []string{SessionRoleReview, SessionRoleRecheck} {
		set := base
		set.Effort = "medium"
		set.Roles = map[string]RoleSetting{role: {Effort: "low", OutputTokens: 2000}}
		spec, reply := sessionSpec(t, set, role)
		p := spec.OpenCodeProvider
		if p.OutputTokens != 2000 || p.Effort != "low" || reply.OutputCap != 2000 || reply.Effort != "low" || reply.SettingNotApplied {
			t.Fatalf("%s: provider %+v reply %+v", role, p, reply)
		}
		if profile := executor.ManagedServerProfile(set.Model, p, time.Minute, true); !strings.Contains(profile, `"output":2000`) {
			t.Fatalf("%s: the profile declares no cap", role)
		}
		// The other session role keeps the model's own limit.
		otherRole := SessionRoleRecheck
		if role == otherRole {
			otherRole = SessionRoleReview
		}
		if spec, _ := sessionSpec(t, set, otherRole); spec.OpenCodeProvider.OutputTokens != 0 || spec.OpenCodeProvider.Effort != "medium" {
			t.Fatalf("%s set, %s: %+v", role, otherRole, spec.OpenCodeProvider)
		}
	}
	// A model of an OpenCode configuration file keeps the file's context and
	// gets the role's cap as its output limit.
	file := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(file, []byte(withoutToolSources(registeredFile("http://127.0.0.1:9", filepath.Join(t.TempDir(), "m"), "http://127.0.0.1:9/mcp", "max_tokens", true, 131072))), 0o600); err != nil {
		t.Fatal(err)
	}
	native := Config{Executable: base.Executable, Model: "local/Local LLM", ConfigFile: file, Timeout: time.Minute, Roles: map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}}
	spec, reply = sessionSpec(t, native, SessionRoleRecheck)
	if profile := executor.ManagedServerProfile(native.Model, spec.OpenCodeProvider, time.Minute, true); reply.OutputCap != 2000 ||
		!strings.Contains(profile, `"context":1048576`) || !strings.Contains(profile, `"output":2000`) || strings.Contains(profile, "131072") {
		t.Fatalf("configuration file model: cap %d, profile limits not the file's context and the role's cap", reply.OutputCap)
	}
	// OpenCode 2.x sends OpenAI no cap: recorded as not applied.
	openai := Config{Executable: base.Executable, Model: "openai/gpt-6.2-sol", Timeout: time.Minute, CredentialFile: writeCredential(t, t.TempDir(),
		`{"schema_version":"0.1","provider":"openai","api_key":"fake-key-`+"0123456789"+`"}`, 0o600), Roles: map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}}
	if _, reply := sessionSpec(t, openai, SessionRoleRecheck); reply.OutputCap != 0 || !reply.SettingNotApplied || reply.Reason != "" {
		t.Fatalf("openai: %+v", reply)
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
// The reply keeps the session, the billed tokens of every capped step and
// the declared cap; a review request still ends model_output_incomplete.
func TestSessionCapStopHasItsOwnReason(t *testing.T) {
	if record.StepOutputCapOutcome != ReasonStepOutputCap {
		t.Fatal("record and adapter name the cap stop differently")
	}
	cfg := keyConfig(t)
	cfg.Roles = map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}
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
			got := stepSession(t, cfg, scratch, SessionRoleRecheck, runner).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
			if got.Reason != ReasonStepOutputCap || !got.OutputCapReached || !got.CapStopped() || got.OutputCap != 2000 || got.Text != "" ||
				got.Provider != nil || got.SessionID != "ses_s" || got.Usage == nil || got.Usage.Output != tc.output || got.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("%+v usage %+v", got, got.Usage)
			}
			if ProviderReason(got.Reason) || TransientFailure(got) {
				t.Fatal("a cap stop read as a provider failure")
			}
			if _, held := heldReason(scratch, cfg.Model, time.Now()); held {
				t.Fatal("a cap stop held the provider")
			}
		})
	}
}

// TC-1613: a session-role call the provider stopped at its output cap
// neither strikes toward the step-limit hold nor clears the strikes before
// it; the hold and its count are otherwise as before. The client keeps the
// strikes before the review stage reads session_cap_stops, so this holds
// for every controller: a cap stop that an earlier controller's job records
// as model_output_incomplete leaves the strikes too, the exit 0 way (last
// step capped) and the exit 1 way (OpenCode's output-limit error).
func TestCapStopLeavesTheStepStrikes(t *testing.T) {
	cfg := keyConfig(t)
	scratch := t.TempDir()
	for range stepStrikes - 1 {
		strikeStep(scratch, cfg.Model)
	}
	capped := &pacedRunner{lines: capLines(false), answer: true}
	for range 3 {
		got := stepSession(t, cfg, scratch, SessionRoleReview, capped).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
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
	if got := stepSession(t, cfg, scratch, SessionRoleRecheck, limitError).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second}); got.Reason != ReasonStepOutputCap || !got.CapStopped() {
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
	// A held attempt sends no session-role call, a capped one neither.
	got := stepSession(t, cfg, scratch, SessionRoleRecheck, capped).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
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
// the steps after it, counts the empty capped steps, sums the usage of every
// step and clears the step strikes as any finished message does. A capped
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
		capped int
	}{
		{"empty, then answered", join(empty, answerLines("답")), false, "답", "", 1},
		{"closed reasoning only, then answered", join(thinkOnly, answerLines("답")), false, "답", "", 1},
		{"unclosed reasoning, then its tail", join(thinkOpen, thinkTail), false, "", LimOutputCapReached, 0},
		{"unclosed reasoning, then answered", join(thinkOpen, answerLines("답")), false, "", LimOutputCapReached, 0},
		{"closed reasoning and text", join(cappedText("<think>생각</think> 부분"), answerLines("답")), false, "", LimOutputCapReached, 0},
		{"two empty, then answered", join(empty, empty, answerLines("답")), false, "답", "", 2},
		{"empty, then tool calls and an answer", join(empty, toolStep, answerLines("답")), true, "답", "", 1},
		{"empty, then an empty answer", join(empty, answerLines("[THINK]x")), false, "", ReasonAnswerEmpty, 1},
		{"capped text, then answered", join(cappedText("부분"), answerLines("답")), false, "", LimOutputCapReached, 0},
		{"capped tool call, then answered", join(cappedTool, answerLines("답")), true, "", LimOutputCapReached, 0},
		{"answered, then empty capped last", join(toolStep, empty), true, "", LimOutputCapReached, 1},
		{"empty capped only", join(empty), false, "", LimOutputCapReached, 1},
	} {
		text, usage, _, _, reason, capped := collectText(tc.raw, tc.tools)
		if text != tc.text || reason != tc.reason || capped != tc.capped || usage == nil {
			t.Errorf("%s: text %q reason %q capped %d usage %+v", tc.name, text, reason, capped, usage)
		}
	}
	// Through the call: answered, the count kept, the usage of every step,
	// the strikes cleared.
	cfg := keyConfig(t)
	cfg.Roles = map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}
	scratch := t.TempDir()
	for range stepStrikes - 1 {
		strikeStep(scratch, cfg.Model)
	}
	r := &pacedRunner{lines: slices.Concat(empty, empty, answerLines("답")), answer: true}
	got := stepSession(t, cfg, scratch, SessionRoleRecheck, r).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
	if got.Reason != "" || got.Text != "답" || got.CappedSteps != 2 || got.OutputCapReached || got.CapStopped() || got.Usage == nil || got.Usage.Output != 4002 || got.Usage.Input != 104 {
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
	cfg.Roles = map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}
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
		got := stepSession(t, cfg, scratch, SessionRoleRecheck, runner).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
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
		if _, _, _, _, reason, _ := collectText(tc.raw, true); reason != "policy_blocked" {
			t.Errorf("%s: %q", tc.name, reason)
		}
	}
}

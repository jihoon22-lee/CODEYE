package opencode

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// The streams of this file: an unfinished step with text, the requests a
// call may not make, and a provider error event.
var (
	openStep   = []string{sessionLine("step_start", nil), sessionLine("text", map[string]any{"text": "부분"})}
	bashUse    = sessionLine("tool_use", map[string]any{"tool": "bash"})
	permission = sessionLine("permission", nil)
	stopped    = executor.ProcessIdentity{PID: 4242, StartTime: 7}
)

func providerError(kind string, status int) string {
	return `{"type":"error","sessionID":"ses_s","error":{"type":"` + kind + `","status":` + strconv.Itoa(status) + `}}` + "\n"
}

// endedRunner answers the version probe and ends the model process with
// res, its stdout the lines.
func endedRunner(res executor.Result, lines []string) executor.Runner {
	return runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		res.Stdout.Data = []byte(strings.Join(lines, ""))
		return res
	})
}

func timedOut() executor.Result {
	return executor.Result{Status: executor.StatusTimedOut, Reason: "timeout", Cleanup: executor.CleanupConfirmed, Process: stopped}
}

func exited(code int) executor.Result {
	return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Process: stopped}
}

func usageLimited() executor.Result {
	r := exited(1)
	r.Stderr.Data = []byte(`ERROR service=llm message="stream error" error=AI_APICallError: Free usage limit reached` + "\n")
	return r
}

func truncated() executor.Result {
	r := exited(0)
	r.Stdout.Truncated = true
	return r
}

// TC-1630: a session message that the time limit, an exit other than 0 or
// a cut output ended, and whose stream requested a tool outside the
// platform's or a permission, ends policy_blocked as after a clean exit:
// no provider detail, no hold, no cap mark; the process the time limit
// ended is still named. The same streams without the request end with the
// reason of the way they ended (model_timeout, model_unavailable,
// model_output_incomplete). An exit 1 whose standard error names the
// provider's usage limit is model_rate_limited without the request and
// policy_blocked with it.
func TestLimitEndedMessageIsScreened(t *testing.T) {
	cfg := keyConfig(t)
	for _, end := range []struct {
		name    string
		res     executor.Result
		reason  string
		stopped bool
	}{
		{"time limit", timedOut(), "model_timeout", true},
		{"exit 1", exited(1), "model_unavailable", false},
		{"cut output", truncated(), "model_output_incomplete", false},
		{"exit 1, usage limit on standard error", usageLimited(), "model_rate_limited", false},
	} {
		t.Run(end.name, func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				lines  []string
				reason string
			}{
				{"no request", openStep, end.reason},
				{"bash", slices.Concat(openStep, []string{bashUse}), "policy_blocked"},
				{"permission", slices.Concat(openStep, []string{permission}), "policy_blocked"},
				{"bash after a finished step", slices.Concat(answerLines("답")[:2], []string{sessionLine("step_finish", map[string]any{"reason": "tool-calls"})}, openStep, []string{bashUse}), "policy_blocked"},
			} {
				scratch := t.TempDir()
				got := stepSession(t, cfg, scratch, SessionRoleRecheck, endedRunner(end.res, tc.lines)).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
				if got.Reason != tc.reason || got.Provider != nil || got.OutputCapReached || got.Text != "" || got.SessionID != "ses_s" {
					t.Fatalf("%s: %+v", tc.name, got)
				}
				if (got.Stopped == stopped) != end.stopped {
					t.Fatalf("%s: stopped %+v", tc.name, got.Stopped)
				}
				if _, held := heldReason(scratch, cfg.Model, time.Now()); held {
					t.Fatalf("%s: held", tc.name)
				}
			}
		})
	}
}

// TC-1631: a session message the step limit cut after a request outside
// the platform's tools ends policy_blocked; like a clean-exit
// policy_blocked message it leaves no strike when it finished no step and
// clears the strikes when it did. The same stream without the request is
// the step limit with its strike.
func TestStepCutMessageIsScreened(t *testing.T) {
	cfg := keyConfig(t)
	cfg.stepLimit = 150 * time.Millisecond
	finished := []string{sessionLine("step_start", nil), sessionLine("step_finish", map[string]any{"reason": "tool-calls", "tokens": map[string]int{"input": 9, "output": 1}})}
	for _, tc := range []struct {
		name    string
		lines   []string
		reason  string
		strikes int
	}{
		{"no request", openStep, ReasonStepTimeout, 2},
		{"bash", slices.Concat(openStep, []string{bashUse}), "policy_blocked", 1},
		{"permission after a finished step", slices.Concat(finished, openStep, []string{permission}), "policy_blocked", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			strikeStep(scratch, cfg.Model)
			got := stepSession(t, cfg, scratch, SessionRoleReview, &pacedRunner{lines: tc.lines}).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second})
			if got.Reason != tc.reason || got.Provider != nil || got.CapStopped() {
				t.Fatalf("%+v", got)
			}
			if n := countStrikes(scratch, stepBase(cfg.Model)); n != tc.strikes {
				t.Fatalf("%d strikes, want %d", n, tc.strikes)
			}
			if TransientFailure(got) != (tc.reason == ReasonStepTimeout) {
				t.Fatal("transient")
			}
		})
	}
	// The clean exit of the step-finishing stream does the same to the
	// strikes.
	scratch := t.TempDir()
	strikeStep(scratch, cfg.Model)
	lines := slices.Concat(finished, openStep, []string{permission})
	if got := stepSession(t, cfg, scratch, SessionRoleReview, endedRunner(exited(0), lines)).Send(t.Context(), Message{Text: "검토", Timeout: 30 * time.Second}); got.Reason != "policy_blocked" {
		t.Fatalf("clean exit: %+v", got)
	}
	if n := countStrikes(scratch, stepBase(cfg.Model)); n != 0 {
		t.Fatalf("clean exit: %d strikes", n)
	}
}

// TC-1632: after a capped step that carried text, a later request outside
// the platform's tools or a permission request ends the message
// policy_blocked, with exit 0 (the continuation answered) and exit 1; the
// same streams without it stay the cap stop.
func TestRequestAfterCappedTextStep(t *testing.T) {
	cfg := keyConfig(t)
	cfg.Roles = map[string]RoleSetting{SessionRoleRecheck: {OutputTokens: 2000}}
	bashStep := []string{sessionLine("step_start", nil), bashUse, sessionLine("step_finish", map[string]any{"reason": "tool-calls"})}
	permStep := []string{sessionLine("step_start", nil), permission}
	for _, tc := range []struct {
		name   string
		lines  []string
		reason string
	}{
		{"capped text, then answered", slices.Concat(cappedText("부분"), answerLines("답")), ReasonStepOutputCap},
		{"capped text, then bash", slices.Concat(cappedText("부분"), bashStep, answerLines("답")), "policy_blocked"},
		{"capped text, then a permission request", slices.Concat(cappedText("부분"), permStep), "policy_blocked"},
	} {
		if _, _, _, _, reason, _ := collectText([]byte(strings.Join(tc.lines, "")), false); reason != map[bool]string{true: LimOutputCapReached, false: "policy_blocked"}[tc.reason == ReasonStepOutputCap] {
			t.Fatalf("%s: collectText %q", tc.name, reason)
		}
		for _, code := range []int{0, 1} {
			got := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, endedRunner(exited(code), tc.lines)).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
			if got.Reason != tc.reason || got.OutputCapReached != (tc.reason == ReasonStepOutputCap) || got.Provider != nil {
				t.Fatalf("%s, exit %d: %+v", tc.name, code, got)
			}
		}
	}
	// A review request reads the same: a step cut at the cap, then a tool.
	for name, lines := range map[string][]string{
		"capped text, then bash":                 slices.Concat(cappedText("부분"), bashStep),
		"text over the bound, then a permission": slices.Concat([]string{sessionLine("step_start", nil), sessionLine("text", map[string]any{"text": strings.Repeat("x", maxOutput+1)})}, []string{permission}),
	} {
		raw := []byte(strings.Join(lines, ""))
		if _, _, _, reason := collect(raw, strings.Repeat("a", 64)); reason != "policy_blocked" {
			t.Fatalf("collect %s: %q", name, reason)
		}
		if _, _, _, _, reason := collectSteps(raw, strings.Repeat("a", 64)); reason != "policy_blocked" {
			t.Fatalf("collectSteps %s: %q", name, reason)
		}
	}
	if _, _, _, reason := collect([]byte(strings.Join(cappedText("부분"), "")), strings.Repeat("a", 64)); reason != LimOutputCapReached {
		t.Fatalf("collect without a request: %q", reason)
	}
}

// TC-1633: a provider error event before the request keeps the provider
// failure (reason, status, hold) for a message that exited 1; the request
// before the error event is policy_blocked with no provider detail or hold.
func TestProviderErrorBeforeTheRequest(t *testing.T) {
	cfg := keyConfig(t)
	for _, tc := range []struct {
		kind   string
		status int
		reason string
	}{
		{"provider.internal", 503, "model_unavailable"},
		{"provider.rate-limit", 429, "model_rate_limited"},
	} {
		scratch := t.TempDir()
		lines := slices.Concat(openStep, []string{providerError(tc.kind, tc.status), bashUse})
		got := stepSession(t, cfg, scratch, SessionRoleRecheck, endedRunner(exited(1), lines)).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Reason != tc.reason || got.Provider == nil || got.Provider.Status != tc.status || got.Provider.Error != tc.kind {
			t.Fatalf("%d: %+v provider %+v", tc.status, got, got.Provider)
		}
		if h, held := readHeld(scratch, cfg.Model); !held || h.Status != tc.status {
			t.Fatalf("%d: hold %+v", tc.status, h)
		}
		scratch = t.TempDir()
		lines = slices.Concat(openStep, []string{bashUse, providerError(tc.kind, tc.status)})
		got = stepSession(t, cfg, scratch, SessionRoleRecheck, endedRunner(exited(1), lines)).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Reason != "policy_blocked" || got.Provider != nil {
			t.Fatalf("request first, %d: %+v", tc.status, got)
		}
		if _, held := readHeld(scratch, cfg.Model); held {
			t.Fatalf("request first, %d: held", tc.status)
		}
	}
}

// TC-1634: the platform's own tools in a message sent with tools are no
// request to screen: a message the time limit ended after codeye_* calls
// stays the time limit, and one with bash among them is policy_blocked.
// A review request that served no tool screens every tool, an exploring
// one the platform's only.
func TestPlatformToolsInALimitEndedMessage(t *testing.T) {
	cfg := keyConfig(t)
	read := sessionLine("tool_use", map[string]any{"tool": executor.ToolServer + "_read_source"})
	for _, tc := range []struct {
		name   string
		lines  []string
		reason string
	}{
		{"platform tools", slices.Concat(openStep, []string{read, read}), "model_timeout"},
		{"platform tools and bash", slices.Concat(openStep, []string{read, bashUse}), "policy_blocked"},
	} {
		state, err := explore.NewSession(explore.Profile{Timeout: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		got := stepSession(t, cfg, t.TempDir(), SessionRoleReview, endedRunner(timedOut(), tc.lines)).Send(t.Context(), Message{Text: "검토", Explore: nopSource{}, Tools: state, Timeout: 30 * time.Second})
		_ = state.Close()
		if got.Reason != tc.reason || got.Stopped != stopped {
			t.Fatalf("%s: %+v", tc.name, got)
		}
	}
	// The same platform tool in a message sent without tools.
	got := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, endedRunner(timedOut(), slices.Concat(openStep, []string{read}))).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
	if got.Reason != "policy_blocked" {
		t.Fatalf("without tools: %+v", got)
	}
	if !foreignRequest([]byte(read), false) || foreignRequest([]byte(read), true) || !foreignRequest([]byte(bashUse), true) || !foreignRequest([]byte(permission), true) {
		t.Fatal("foreignRequest")
	}

	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	ecfg := Config{Executable: dir + "/opencode", Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true}
	steps := stepEvents(toolStep("codeye_list_files", 5))
	foreign := stepEvents(toolStep("codeye_list_files", 5), toolStep("bash", 5))
	for _, tc := range []struct {
		name    string
		explore bool
		stdout  string
		reason  string
	}{
		{"exploring, platform tool", true, steps, "model_unavailable"},
		{"exploring, bash", true, foreign, "policy_blocked"},
		{"not exploring, platform tool", false, steps, "policy_blocked"},
	} {
		run := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if len(s.Args) == 1 {
				return successful(Version + "\n")
			}
			return executor.Result{Status: executor.StatusExited, ExitCode: new(1), Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(tc.stdout)}}
		})
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`)}
		if tc.explore {
			q.Explore = nopSource{}
		}
		if reply := ecfg.Review(t.Context(), run, q); reply.Reason != tc.reason {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
	}
}

// TC-1635: a stream a kill cut mid-line is screened up to its last
// complete event: a cut last line neither blocks nor makes the message
// unreadable, and a complete request before it still blocks. The
// attempt's own cancellation stays cancelled whatever the stream holds.
func TestCutStreamIsScreenedToItsLastLine(t *testing.T) {
	cfg := keyConfig(t)
	cutTool := `{"type":"tool_use","sessionID":"ses_s","part":{"type":"tool_use","sessionID":"ses_s","messageID":"msg_s","tool":"ba`
	cutText := `{"type":"text","sessionID":"ses_s","part":{"type":"text","text":"부`
	for _, tc := range []struct {
		name   string
		lines  []string
		reason string
	}{
		{"cut tool line", slices.Concat(openStep, []string{cutTool}), "model_timeout"},
		{"cut text line", slices.Concat(openStep, []string{cutText}), "model_timeout"},
		{"bash, then a cut line", slices.Concat(openStep, []string{bashUse, cutText}), "policy_blocked"},
	} {
		got := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, endedRunner(timedOut(), tc.lines)).Send(t.Context(), Message{Text: "질문", Timeout: 30 * time.Second})
		if got.Reason != tc.reason {
			t.Fatalf("%s: %+v", tc.name, got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		cancel()
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: stopped,
			Stdout: executor.Stream{Data: []byte(strings.Join(slices.Concat(openStep, []string{bashUse}), ""))}}
	})
	if got := stepSession(t, cfg, t.TempDir(), SessionRoleRecheck, run).Send(ctx, Message{Text: "질문", Timeout: 30 * time.Second}); got.Reason != "cancelled" || got.Stopped.PID != 0 {
		t.Fatalf("attempt cancelled: %+v", got)
	}
}

// TC-1634: an exploring call the tool budget cut (past its grace) ends
// policy_blocked when its stream requested bash, and with the budget's own
// reason when it did not.
func TestBudgetCutCallIsScreened(t *testing.T) {
	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: dir + "/opencode", Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true,
		ExploreBudget: explore.Budget{ToolCalls: 1, Grace: 1}}
	for _, tc := range []struct {
		name   string
		stdout string
		reason string
	}{
		{"platform tools only", stepEvents(toolStep("codeye_read_source", 5)), ReasonExplorationBudget},
		{"bash among them", stepEvents(toolStep("codeye_read_source", 5), toolStep("bash", 5)), "policy_blocked"},
	} {
		run := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
			if len(s.Args) == 1 {
				return successful(Version + "\n")
			}
			for range 4 {
				if toolCall(s.OpenCodeTools, "codeye_read_source", map[string]any{"path": "a.go", "start_line": 1, "end_line": 1}) != nil {
					break
				}
			}
			<-ctx.Done()
			return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: stopped,
				Stdout: executor.Stream{Data: []byte(tc.stdout)}}
		})
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
		if reply := cfg.Review(t.Context(), run, q); reply.Reason != tc.reason || reply.Provider != nil || reply.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
	}
}

// TC-1633: a call the failing-provider watch ended (530 notices in a row)
// ends policy_blocked when its stream requested a tool before them, with
// no provider detail and no hold; without the request it keeps the
// provider failure, its detail and its hold.
func TestProviderWatchCutCallIsScreened(t *testing.T) {
	bash := `{"type":"tool_use","sessionID":"session","part":{"type":"tool_use","sessionID":"session","messageID":"msg","tool":"bash"}}` + "\n"
	notices := []string{retryLine(2, "provider.internal", 530, 120*time.Second), retryLineAt(3, "provider.internal", 530, 45*time.Second, 120*time.Second)}
	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"notices only", slices.Concat([]string{stepStartLine()}, notices), "model_unavailable"},
		{"bash, then the notices", slices.Concat([]string{stepStartLine(), bash}, notices), "policy_blocked"},
	} {
		scratch := t.TempDir()
		reply := localConfig(t, 10*time.Minute).Review(t.Context(), &streamingRunner{lines: tc.lines}, probeRequest(t, scratch))
		_, held := heldReason(scratch, "opencode/fixture", time.Now())
		if reply.Reason != tc.want || reply.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
		if tc.want == "policy_blocked" {
			if reply.Provider != nil || held {
				t.Fatalf("%s: provider %+v held %v", tc.name, reply.Provider, held)
			}
			continue
		}
		if reply.Provider == nil || *reply.Provider != (ProviderFailure{Status: 530, Error: "provider.internal"}) || !held {
			t.Fatalf("%s: provider %+v held %v", tc.name, reply.Provider, held)
		}
	}
}

// TC-1634: a direct-reading call that exited 0 without ever listing the
// platform's tools ends policy_blocked when its stream requested bash or a
// permission before any error event, and exploration_unavailable when it
// requested neither or an error event came first (A197).
func TestUnlistedToolsAreScreened(t *testing.T) {
	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: dir + "/opencode", Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true}
	perm := `{"type":"permission","sessionID":"session","part":{"type":"permission","sessionID":"session","messageID":"msga"}}` + "\n"
	errLine := `{"type":"error","sessionID":"session","error":{"type":"provider.internal","status":503}}` + "\n"
	for _, tc := range []struct {
		name, stdout, reason string
	}{
		{"bash", stepEvents(toolStep("bash", 5), answerStep("{}")), "policy_blocked"},
		{"permission", perm + stepEvents(answerStep("{}")), "policy_blocked"},
		{"no request", stepEvents(answerStep("{}")), ReasonExplorationUnavailable},
		{"error event, then bash", errLine + stepEvents(toolStep("bash", 5)), ReasonExplorationUnavailable},
	} {
		run := runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if len(s.Args) == 1 {
				return successful(Version + "\n")
			}
			return successful(tc.stdout)
		})
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
		if reply := cfg.Review(t.Context(), run, q); reply.Reason != tc.reason || reply.Provider != nil {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
	}
}

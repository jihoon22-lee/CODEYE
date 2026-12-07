package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// `opencode --version` answers the bare release on 1.x and the program
// name with a v on 2.x; both are the same release. Anything else is not a
// release and no request is sent.
func TestParseVersion(t *testing.T) {
	for answer, want := range map[string]string{
		"1.19.6\n":                "1.19.6",
		"1.19.5":                  "1.19.5",
		"opencode v2.4.5\n":       "2.4.5",
		"  opencode v2.4.5  \n":   "2.4.5",
		"v2.4.5":                  "2.4.5",
		"opencode 2.4.5":          "2.4.5",
		"opencode v2.5.0-beta.1":  "2.5.0-beta.1",
		"3.0.0+build.7":           "3.0.0+build.7",
		"opencode v12.0.1\r\n":    "12.0.1",
		"99.0":                    "",
		"":                        "",
		"opencode":                "",
		"opencode v2":             "",
		"openCode v2.4.5":         "",
		"opencode vv2.4.5":        "",
		"opencode v2.4.5 (dev)":   "",
		"opencode v2.4.5\n2.4.6":  "",
		"error: opencode v2.4.5":  "",
		"OpenCode 2.4.5 released": "",
	} {
		got, ok := ParseVersion(answer)
		if got != want || ok != (want != "") {
			t.Errorf("ParseVersion(%q) = %q, %v; want %q", answer, got, ok, want)
		}
	}
	for release, major := range map[string]int{"1.19.6": 1, "2.4.5": 2, "12.0.1": 12, "0.9.0": 0} {
		if got := releaseMajor(release); got != major {
			t.Errorf("releaseMajor(%q) = %d, want %d", release, got, major)
		}
	}
}

// The release decides the run command: 1.x keeps the arguments it was
// verified with; 2.x and later run a private server of their own in the
// working directory, with its log level set, and no 1.x-only flag.
func TestRunCommandFollowsTheRelease(t *testing.T) {
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: time.Minute}
	for _, tc := range []struct {
		answer, release string
		server          bool
	}{
		{"1.19.5\n", "1.19.5", false},
		{"1.19.6\n", "1.19.6", false},
		{"opencode v2.4.5\n", "2.4.5", true},
		{"opencode v3.1.0\n", "3.1.0", true},
	} {
		t.Run(tc.release, func(t *testing.T) {
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`)}
			var run executor.Spec
			reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
				if reflect.DeepEqual(s.Args, []string{"--version"}) {
					if len(s.Env) != 0 {
						t.Fatalf("version probe env %v", s.Env)
					}
					return successful(tc.answer)
				}
				run = s
				proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
				return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{"sum":5}}`))
			}), q)
			if reply.Reason != "" || reply.Version != tc.release || VersionUntested(reply.Version) != !VersionTested(tc.release) {
				t.Fatalf("%+v", reply)
			}
			marker := run.Args[len(run.Args)-1]
			want := []string{"run", "--pure", "--print-logs", "--log-level", "ERROR", "--model", cfg.Model, "--format", "json", "--title", "CODEYE verify", "--dir", run.Dir, "--file", marker}
			wantEnv := map[string]string(nil)
			if tc.server {
				want = []string{"run", "--standalone", "--print-logs", "--log-level", "error", "--model", cfg.Model, "--format", "json", "--title", "CODEYE verify", "--file", marker}
				wantEnv = map[string]string{"OPENCODE_LOG_LEVEL": "ERROR"}
			}
			if !reflect.DeepEqual(run.Args, want) || !reflect.DeepEqual(run.Env, wantEnv) || filepath.Dir(marker) != run.Dir {
				t.Fatalf("args %q env %v", run.Args, run.Env)
			}
		})
	}
}

// The log level joins, and never replaces, the caller's environment (the
// CA bundle's variables).
func TestServerLogLevelKeepsTheCAEnvironment(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(bundle, []byte("-----BEGIN CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: time.Minute, CABundle: bundle}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Input: json.RawMessage(`{}`)}
	var run executor.Spec
	cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		run = s
		return successful("")
	}), q)
	want := executor.CAEnv(bundle)
	want["OPENCODE_LOG_LEVEL"] = "ERROR"
	if !reflect.DeepEqual(run.Env, want) {
		t.Fatalf("env %v, want %v", run.Env, want)
	}
}

// 2.x announces each provider retry of the open step with a retry event
// (no part); the answer the step streams after it is collected as usual.
// A retry of another session or after the answer is not accepted.
func TestRetryEventsAreSkipped(t *testing.T) {
	proof := strings.Repeat("a", 64)
	answer := `{"workspace_proof":"` + proof + `","result":{"sum":5}}`
	retry := func(session string) string {
		line, _ := json.Marshal(map[string]any{"type": "retry", "sessionID": session, "messageID": "msg", "attempt": 2,
			"error": map[string]any{"type": "provider.internal", "message": "upstream", "status": 500}})
		return string(line) + "\n"
	}
	lines := strings.SplitAfter(events(answer), "\n")
	withRetry := lines[0] + retry("session") + retry("session") + strings.Join(lines[1:], "")
	if out, usage, _, reason := collect([]byte(withRetry), proof); reason != "" || string(out) != `{"sum":5}` || usage == nil {
		t.Fatalf("collect: %q %s", reason, out)
	}
	if _, _, _, reason := collect([]byte(lines[0]+retry("other")+strings.Join(lines[1:], "")), proof); reason != "model_output_invalid" {
		t.Fatalf("another session's retry: %q", reason)
	}
	if _, _, _, reason := collect([]byte(events(answer)+retry("session")), proof); reason != "model_output_invalid" {
		t.Fatalf("retry after the answer: %q", reason)
	}
	steps := stepEvents(answerStep(answer))
	stepLines := strings.SplitAfter(steps, "\n")
	if out, _, _, turns, reason := collectSteps([]byte(stepLines[0]+retry("session")+strings.Join(stepLines[1:], "")), proof); reason != "" || turns != 1 || string(out) != `{"sum":5}` {
		t.Fatalf("collectSteps: %q %d %s", reason, turns, out)
	}
	if _, _, _, _, reason := collectSteps([]byte(steps+retry("session")), proof); reason != "model_output_invalid" {
		t.Fatalf("collectSteps retry after the answer: %q", reason)
	}
}

// Both error event shapes classify the same: 1.x names the error and puts
// the HTTP status in data.statusCode; 2.x types it and puts the status in
// status. 2.x's output-limit error (the provider's cap stopped the answer
// after two continuations) is the cap stop.
func TestErrorEventShapes(t *testing.T) {
	for line, want := range map[string]string{
		`{"type":"error","error":{"name":"APIError","data":{"statusCode":401}}}`:                           ReasonAuthFailed,
		`{"type":"error","error":{"name":"APIError","data":{"statusCode":429}}}`:                           "model_rate_limited",
		`{"type":"error","error":{"name":"ProviderModelNotFoundError","data":{}}}`:                         ReasonModelNotFound,
		`{"type":"error","error":{"name":"APIError","data":{"statusCode":500}}}`:                           "model_unavailable",
		`{"type":"error","sessionID":"s","error":{"type":"provider.auth","message":"m","status":401}}`:     ReasonAuthFailed,
		`{"type":"error","sessionID":"s","error":{"type":"provider.auth","message":"m"}}`:                  ReasonAuthFailed,
		`{"type":"error","sessionID":"s","error":{"type":"provider.invalid-request","status":404}}`:        ReasonModelNotFound,
		`{"type":"error","sessionID":"","error":{"type":"provider.no-route","message":"m"}}`:               ReasonModelNotFound,
		`{"type":"error","sessionID":"s","error":{"type":"provider.rate-limit","status":429}}`:             "model_rate_limited",
		`{"type":"error","sessionID":"s","error":{"type":"provider.free-limit","message":"m"}}`:            "model_rate_limited",
		`{"type":"error","sessionID":"s","error":{"type":"provider.internal","status":500}}`:               "model_unavailable",
		`{"type":"error","sessionID":"s","error":{"type":"unknown","message":"File not found: identity"}}`: "model_unavailable",
		`{"type":"error","sessionID":"s","error":{"type":"output-limit","message":"Response still cut"}}`:  LimOutputCapReached,
		`{"type":"retry","sessionID":"s","error":{"type":"provider.internal","status":500}}`:               "",
		`{"type":"step_finish","sessionID":"s","part":{"reason":"stop"}}`:                                  "",
	} {
		if got := errorEventReason([]byte(line)); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// A 2.x run that ends with the output-limit error is the provider's cap
// stop: model_output_incomplete with the cap reached, as 1.x's step that
// ends with length.
func TestOutputLimitErrorIsTheCapStop(t *testing.T) {
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: time.Minute,
		Roles: map[string]RoleSetting{"investigate": {OutputTokens: 24000}}}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
	stdout := stepEvents([]map[string]any{{"type": "step_start"}, {"type": "text", "text": "{\"workspace"}, {"type": "step_finish", "reason": "length"}}) +
		`{"type":"error","sessionID":"session","error":{"type":"output-limit","message":"Response still truncated after two output token limit continuations"}}` + "\n"
	reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		code := 1
		return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stdout)}}
	}), q)
	if reply.Reason != "model_output_incomplete" || !reply.CapStopped() || reply.OutputCap != 24000 || reply.Output != nil {
		t.Fatalf("%+v", reply)
	}
	// The continuation 2.x sends after the cap stop is refused (the budget
	// relay's Messages front does): the call is still the cap stop, not an
	// unavailable model. An error before any capped step keeps its class.
	for name, c := range map[string]struct {
		stdout string
		want   string
	}{
		"refused continuation": {stepEvents([]map[string]any{{"type": "step_start"}, {"type": "text", "text": "{\"workspace"}, {"type": "step_finish", "reason": "length"}}) +
			`{"type":"error","sessionID":"session","error":{"type":"unknown","status":400}}` + "\n", "model_output_incomplete"},
		"error before the cap": {`{"type":"error","sessionID":"session","error":{"type":"unknown","status":400}}` + "\n" +
			stepEvents([]map[string]any{{"type": "step_start"}, {"type": "step_finish", "reason": "length"}}), "model_unavailable"},
	} {
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful("opencode v2.4.5\n")
			}
			code := 1
			return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(c.stdout)}}
		}), q)
		if reply.Reason != c.want || reply.CapStopped() != (c.want == "model_output_incomplete") {
			t.Fatalf("%s: %+v", name, reply)
		}
	}
}

// After a step that the cap stopped, 2.x asks the provider to continue in
// a new message of the same session. When that continuation completes, the
// stitched text is still not an answer: the first length step ends the
// call as the cap stop, whether the run exits with success or not.
func TestContinuationAfterTheCapIsNotTheAnswer(t *testing.T) {
	proof := strings.Repeat("a", 64)
	head := []map[string]any{{"type": "step_start"}, {"type": "text", "text": `{"workspace_proof":"` + proof + `","res`}, {"type": "step_finish", "reason": "length"}}
	tail := answerStep(`ult":{"sum":5}}`)
	stitched := stepEvents(head, tail)
	if out, _, _, reason := collect([]byte(stitched), proof); reason != LimOutputCapReached || out != nil {
		t.Fatalf("collect: %q %s", reason, out)
	}
	if out, _, _, _, reason := collectSteps([]byte(stitched), proof); reason != LimOutputCapReached || out != nil {
		t.Fatalf("collectSteps: %q %s", reason, out)
	}
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: time.Minute,
		Roles: map[string]RoleSetting{"investigate": {OutputTokens: 24000}}}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
	reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
		p := strings.TrimSpace(string(proof))
		first := []map[string]any{{"type": "step_start"}, {"type": "text", "text": `{"workspace_proof":"` + p + `","res`}, {"type": "step_finish", "reason": "length"}}
		return successful(stepEvents(first, answerStep(`ult":{}}`)))
	}), q)
	if reply.Reason != "model_output_incomplete" || !reply.CapStopped() || reply.OutputCap != 24000 || reply.Output != nil {
		t.Fatalf("%+v", reply)
	}
}

// A cap-stopped call records the tokens the provider billed for every step
// the output finished: on 2.x the capped answer and the continuations that
// followed (here also ending in the output-limit error), on 1.x the one
// capped step. The text is still not an answer.
func TestCapStopRecordsTheBilledTokens(t *testing.T) {
	capped := func(n int) []map[string]any {
		return []map[string]any{{"type": "step_start"}, {"type": "text", "text": `{"workspace_proof":"x`},
			{"type": "step_finish", "reason": "length", "tokens": map[string]int{"input": 1000 * n, "output": 24000}}}
	}
	limit := `{"type":"error","sessionID":"session","error":{"type":"output-limit","status":0}}` + "\n"
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	for _, tc := range []struct {
		name, version, stdout string
		exit                  int
		want                  Usage
	}{
		{"1.x, one capped step", "1.19.6\n", stepEvents(capped(1)), 0, Usage{Input: 1000, Output: 24000}},
		{"2.x, the capped step and two continuations", "opencode v2.4.5\n", stepEvents(capped(1), capped(2), capped(3)) + limit, 1, Usage{Input: 6000, Output: 72000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: time.Minute,
				Roles: map[string]RoleSetting{"investigate": {OutputTokens: 24000}}}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
			reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
				if reflect.DeepEqual(s.Args, []string{"--version"}) {
					return successful(tc.version)
				}
				code := tc.exit
				return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(tc.stdout)}}
			}), q)
			if !reply.CapStopped() || reply.Output != nil || reply.Usage == nil || *reply.Usage != tc.want {
				t.Fatalf("%+v usage %+v", reply, reply.Usage)
			}
		})
	}
}

// OpenCode 2.x sends OpenAI (provider ID openai) no output cap whatever the
// model declares: the call records no declared cap and that the setting
// was not applied. Other providers, the relay and 1.x keep the cap.
func TestOpenAIOutputCapUnderTheServerGeneration(t *testing.T) {
	for _, tc := range []struct {
		name, provider, model, answer string
		cap                           int
		notApplied                    bool
	}{
		{"openai 2.x", "openai", "openai/gpt-6.2-sol", "opencode v2.4.5", 0, true},
		{"openai 1.x", "openai", "openai/gpt-6.2-sol", "1.19.6", 24000, false},
		{"anthropic 2.x", "anthropic", "anthropic/claude-sonnet-5-5", "opencode v2.4.5", 24000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"`+tc.provider+`","api_key":"fake-key-0123456789","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
			cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: tc.model, CredentialFile: key, Timeout: time.Minute,
				Roles: map[string]RoleSetting{"investigate": {OutputTokens: 24000}}}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`)}
			reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
				if reflect.DeepEqual(s.Args, []string{"--version"}) {
					return successful(tc.answer + "\n")
				}
				proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
				return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{}}`))
			}), q)
			if reply.Reason != "" || reply.OutputCap != tc.cap || reply.SettingNotApplied != tc.notApplied {
				t.Fatalf("%+v", reply)
			}
		})
	}
	// With no cap set nothing is said: the call declared none either way.
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openai","api_key":"fake-key-0123456789","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", CredentialFile: key, Timeout: time.Minute}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "verify", Input: json.RawMessage(`{}`)}
	reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
		return successful(events(`{"workspace_proof":"` + strings.TrimSpace(string(proof)) + `","result":{}}`))
	}), q)
	if reply.Reason != "" || reply.OutputCap != 0 || reply.SettingNotApplied {
		t.Fatalf("no cap: %+v", reply)
	}
}

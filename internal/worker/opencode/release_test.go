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

// A message runs a private server of its own in the session's directory,
// with its log level set and the message on standard input; the version
// probe before it has no environment of its own.
func TestRunCommand(t *testing.T) {
	cfg := localConfig(t, time.Minute)
	for _, release := range []string{"2.4.5", "3.1.0"} {
		scratch := t.TempDir()
		var run executor.Spec
		reply := ask(t.Context(), t, cfg, scratch, runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				if len(s.Env) != 0 {
					t.Fatalf("version probe env %v", s.Env)
				}
				return successful("opencode v" + release + "\n")
			}
			run = s
			return successful(events("5"))
		}))
		if reply.Reason != "" || reply.Version != release || VersionUntested(reply.Version) != !VersionTested(release) {
			t.Fatalf("%+v", reply)
		}
		want := []string{"run", "--standalone", "--print-logs", "--log-level", "error", "--model", cfg.Model, "--format", "json", "--title", "CODEYE stage"}
		if !reflect.DeepEqual(run.Args, want) || !reflect.DeepEqual(run.Env, map[string]string{"OPENCODE_LOG_LEVEL": "ERROR"}) ||
			filepath.Dir(run.Dir) != scratch || run.WorkspaceRoot != run.Dir || string(run.Stdin) != "Return the sum of 2 and 3." || !run.OpenCodeServerGeneration || run.OpenCodeModel != cfg.Model {
			t.Fatalf("args %q env %v dir %s stdin %q", run.Args, run.Env, run.Dir, run.Stdin)
		}
	}
}

// The log level joins, and never replaces, the caller's environment (the
// CA bundle's variables).
func TestServerLogLevelKeepsTheCAEnvironment(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(bundle, []byte("-----BEGIN CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := localConfig(t, time.Minute)
	cfg.CABundle = bundle
	var run executor.Spec
	ask(t.Context(), t, cfg, t.TempDir(), captureRun(&run))
	want := executor.CAEnv(bundle)
	want["OPENCODE_LOG_LEVEL"] = "ERROR"
	if !reflect.DeepEqual(run.Env, want) {
		t.Fatalf("env %v, want %v", run.Env, want)
	}
}

// 2.x announces each provider retry of the open step with a retry event
// (no part); the answer the step streams after it is read as usual. A retry
// of another session or after the answer is not accepted.
func TestRetryEventsAreSkipped(t *testing.T) {
	retry := func(session string) string {
		line, _ := json.Marshal(map[string]any{"type": "retry", "sessionID": session, "messageID": "msg", "attempt": 2,
			"error": map[string]any{"type": "provider.internal", "message": "upstream", "status": 500}})
		return string(line) + "\n"
	}
	lines := strings.SplitAfter(events("answer"), "\n")
	rest := strings.Join(lines[1:], "")
	if text, usage, _, reason := collectText([]byte(lines[0]+retry("session")+retry("session")+rest), false); reason != "" || text != "answer" || usage == nil {
		t.Fatalf("%q %q", reason, text)
	}
	for name, stream := range map[string]string{"another session's retry": lines[0] + retry("other") + rest, "retry after the answer": events("answer") + retry("session")} {
		if _, _, _, reason := collectText([]byte(stream), false); reason != invalidAnswer {
			t.Fatalf("%s: %q", name, reason)
		}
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
		`{"type":"error","sessionID":"s","error":{"type":"output-limit","message":"Response still cut"}}`:  outputCapped,
		`{"type":"retry","sessionID":"s","error":{"type":"provider.internal","status":500}}`:               "",
		`{"type":"step_finish","sessionID":"s","part":{"reason":"stop"}}`:                                  "",
	} {
		if got := errorEventReason([]byte(line)); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// A message whose capped step was followed by a refused continuation, by a
// continuation that completed or by OpenCode's output-limit error ends at
// the output cap and carries no text; an error before any capped step keeps
// its own class. The usage is that of every step the output finished.
func TestCapStopAndItsContinuations(t *testing.T) {
	capped := func(n int) string {
		return sessionLine("step_start", nil) + sessionLine("text", map[string]any{"text": "부분"}) +
			sessionLine("step_finish", map[string]any{"reason": "length", "tokens": map[string]int{"input": 1000 * n, "output": 24000}})
	}
	failed := func(kind string) string {
		return `{"type":"error","sessionID":"ses_s","error":{"type":"` + kind + `","status":400}}` + "\n"
	}
	for name, c := range map[string]struct {
		stdout string
		exit   int
		reason string
		usage  Usage
	}{
		"refused continuation":   {capped(1) + failed("unknown"), 1, ReasonStepOutputCap, Usage{Input: 1000, Output: 24000}},
		"completed continuation": {capped(1) + strings.Join(answerLines("나머지"), ""), 0, ReasonStepOutputCap, Usage{Input: 1004, Output: 24002}},
		"output-limit error":     {capped(1) + capped(2) + capped(3) + failed(outputLimitError), 1, ReasonStepOutputCap, Usage{Input: 6000, Output: 72000}},
		"error before the cap":   {failed("unknown") + capped(1), 1, "model_unavailable", Usage{Input: 1000, Output: 24000}},
	} {
		reply := ask(t.Context(), t, keyConfig(t), t.TempDir(), endedRunner(exited(c.exit), []string{c.stdout}))
		if reply.Reason != c.reason || reply.CapStopped() != (c.reason == ReasonStepOutputCap) || reply.Text != "" || reply.Usage == nil || *reply.Usage != c.usage {
			t.Fatalf("%s: %+v usage %+v", name, reply, reply.Usage)
		}
	}
	// The mark belongs to the cap stop: a cleanup failure after it is not one.
	if (Reply{Reason: "recovery_required", OutputCapReached: true}).CapStopped() {
		t.Fatal("a recovery_required message counted as a cap stop")
	}
}

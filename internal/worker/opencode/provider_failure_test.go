package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// retryLine is a 2.x retry notice as OpenCode 2.4.5 prints it (measured
// against a self-served model whose front answered HTTP 530): the next
// attempt's time and the provider's response body, which is never kept.
func retryLine(attempt int, kind string, status int, wait time.Duration) string {
	return retryLineAt(attempt, kind, status, 0, wait)
}

// retryLineAt is a notice OpenCode stamped at after now (its own clock).
func retryLineAt(attempt int, kind string, status int, at, wait time.Duration) string {
	errBody := map[string]any{"type": kind, "message": "Provider request failed with HTTP 530 (POST http://127.0.0.1:9/v1/chat/completions)",
		"response": map[string]any{"body": "<!doctype html><title>front error | host.example</title>"}}
	if status != 0 {
		errBody["status"] = status
	}
	stamp := time.Now().Add(at)
	line, _ := json.Marshal(map[string]any{"type": "retry", "timestamp": stamp.UnixMilli(), "sessionID": "session", "messageID": "msg", "attempt": attempt,
		"nextRetryAt": stamp.Add(wait).UnixMilli(), "error": errBody})
	return string(line) + "\n"
}

func stepStartLine() string { return strings.SplitAfter(events("x"), "\n")[0] }

// streamingRunner is a fake OpenCode whose model run prints stdout through
// Spec.OnStdout as the real executor does while the process runs. With
// answer "" it then waits until the call's context ends (the measured case:
// OpenCode keeps retrying in silence) and reports the cancel with confirmed
// cleanup; otherwise it prints the answer and exits 0.
type streamingRunner struct {
	version string
	lines   []string
	answer  func(proof string) string
	runs    atomic.Int32
	elapsed time.Duration
}

func (r *streamingRunner) Run(ctx context.Context, s executor.Spec) executor.Result {
	if reflect.DeepEqual(s.Args, []string{"--version"}) {
		return successful(cmp.Or(r.version, "opencode v2.4.5") + "\n")
	}
	r.runs.Add(1)
	begin := time.Now()
	defer func() { r.elapsed = time.Since(begin) }()
	var out strings.Builder
	for _, l := range r.lines {
		out.WriteString(l)
		if s.OnStdout != nil {
			// Split each line in two chunks: the watch reads lines, not reads.
			s.OnStdout([]byte(l[:len(l)/2]))
			s.OnStdout([]byte(l[len(l)/2:]))
		}
	}
	if r.answer == nil {
		<-ctx.Done()
		status, reason := executor.StatusCancelled, "context_cancelled"
		if ctx.Err() == context.DeadlineExceeded {
			reason = "context_deadline"
		}
		return executor.Result{Status: status, Reason: reason, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(out.String())}}
	}
	proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
	out.WriteString(r.answer(strings.TrimSpace(string(proof))))
	return successful(out.String())
}

func sumAnswer(proof string) string {
	lines := strings.SplitAfter(events(`{"workspace_proof":"`+proof+`","result":{"sum":5}}`), "\n")
	return strings.Join(lines[1:], "")
}

func probeRequest(t *testing.T, scratch string) Request {
	t.Helper()
	return Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "probe", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
}

func localConfig(t *testing.T, timeout time.Duration) Config {
	return Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: timeout}
}

// The rule's numbers: a transient failure ends at its second notice in a
// row once the row has lasted 30 seconds, a rate limit at its third,
// authentication and a model not served at once, and any notice whose next
// attempt leaves less than answerRoom.
func TestRetryVerdict(t *testing.T) {
	unavailable := ProviderFailure{Status: 530, Error: "provider.internal"}
	for _, tc := range []struct {
		name              string
		f                 ProviderFailure
		consecutive       int
		since, wait, left time.Duration
		want              string
	}{
		{"first 530 with time to wait", unavailable, 1, 0, 120 * time.Second, 599 * time.Second, ""},
		{"second 530 after the announced 120 s", unavailable, 2, 120 * time.Second, 120 * time.Second, 479 * time.Second, "model_unavailable"},
		{"fast retries within 30 s", unavailable, 4, 13 * time.Second, 10 * time.Second, 580 * time.Second, ""},
		{"fast retries past 30 s", unavailable, 6, 31 * time.Second, 10 * time.Second, 560 * time.Second, "model_unavailable"},
		{"first 530 whose wait does not fit", unavailable, 1, 0, 120 * time.Second, 60 * time.Second, "model_unavailable"},
		{"wait that leaves too little to answer", unavailable, 1, 0, 31 * time.Second, 60 * time.Second, "model_unavailable"},
		{"no deadline", unavailable, 1, 0, 120 * time.Second, -1, ""},
		{"no announced wait", unavailable, 1, 0, -1, 10 * time.Second, ""},
		{"network failure without status", ProviderFailure{}, 2, 40 * time.Second, time.Second, time.Minute, "model_unavailable"},
		{"rate limit tolerated twice", ProviderFailure{Status: 429, Error: "provider.rate-limit"}, 2, 40 * time.Second, 10 * time.Second, 500 * time.Second, ""},
		{"rate limit third", ProviderFailure{Status: 429}, 3, 40 * time.Second, 10 * time.Second, 500 * time.Second, "model_rate_limited"},
		{"rate limit third within 30 s", ProviderFailure{Status: 429}, 3, 5 * time.Second, 10 * time.Second, 500 * time.Second, ""},
		{"rate limit retry-after beyond the call", ProviderFailure{Error: "provider.rate-limit"}, 1, 0, 15 * time.Minute, 590 * time.Second, "model_rate_limited"},
		{"auth", ProviderFailure{Status: 401, Error: "provider.auth"}, 1, 0, time.Second, time.Hour, ReasonAuthFailed},
		{"forbidden", ProviderFailure{Status: 403}, 1, 0, time.Second, time.Hour, ReasonAuthFailed},
		{"not found", ProviderFailure{Status: 404}, 1, 0, time.Second, time.Hour, ReasonModelNotFound},
	} {
		if got := retryVerdict(tc.f, tc.consecutive, tc.since, tc.wait, tc.left); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Only the status and a well-formed error type are kept from an event:
// never the message, the body, the URL or a host name.
func TestEventFailureKeepsStatusAndTypeOnly(t *testing.T) {
	line := retryLine(2, "provider.internal", 530, time.Minute)
	f := eventFailure([]byte(line))
	if f == nil || *f != (ProviderFailure{Status: 530, Error: "provider.internal"}) {
		t.Fatalf("%+v", f)
	}
	data, _ := json.Marshal(f)
	for _, leak := range []string{"127.0.0.1", "host.example", "doctype", "POST"} {
		if strings.Contains(string(data), leak) {
			t.Fatalf("kept %q: %s", leak, data)
		}
	}
	for line, want := range map[string]*ProviderFailure{
		`{"type":"error","error":{"name":"APIError","data":{"statusCode":503}}}`:           {Status: 503, Error: "APIError"},
		`{"type":"error","error":{"type":"provider.internal","status":530}}`:               {Status: 530, Error: "provider.internal"},
		`{"type":"error","error":{"type":"has space <b>","status":99999}}`:                 nil,
		`{"type":"retry","error":{"type":"provider.network"}}`:                             {Error: "provider.network"},
		`{"type":"step_finish","sessionID":"s","part":{"reason":"stop"}}`:                  nil,
		`{"type":"error","error":{"type":"` + strings.Repeat("a", 65) + `","status":500}}`: {Status: 500},
	} {
		if got := eventFailure([]byte(line)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", line, got, want)
		}
	}
}

// The watch reads whole lines across chunks, counts notices in a row and
// starts again after any other event; an over-long line counts as progress.
func TestRetryWatchCountsNoticesInARow(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	var cause error
	w := newRetryWatch(ctx, func(err error) { cause = err })
	w.feed([]byte(stepStartLine()))
	w.feed([]byte(retryLine(2, "provider.internal", 500, 2*time.Second)))
	w.feed([]byte(`{"type":"text","sessionID":"session","part":{"sessionID":"session","messageID":"msg","text":"x"}}` + "\n"))
	notice := retryLine(3, "provider.internal", 500, 2*time.Second)
	for _, b := range []byte(notice) {
		w.feed([]byte{b})
	}
	if reason, _ := w.result(); reason != "" || cause != nil {
		t.Fatalf("a blip between progress ended the call: %q", reason)
	}
	w.feed([]byte(`{"type":"text","part":{"text":"` + strings.Repeat("y", retryLineLimit) + `"}}` + "\n"))
	w.feed([]byte(retryLine(4, "provider.internal", 500, 2*time.Second)))
	if reason, _ := w.result(); reason != "" {
		t.Fatalf("an over-long line did not count as progress: %q", reason)
	}
	w.feed([]byte(retryLine(5, "provider.internal", 500, 2*time.Second)))
	if reason, _ := w.result(); reason != "" {
		t.Fatalf("two notices within 30 s ended the call: %q", reason)
	}
	w.feed([]byte(retryLineAt(6, "provider.internal", 500, 31*time.Second, 2*time.Second)))
	if reason, f := w.result(); reason != "model_unavailable" || f.Status != 500 || cause != errProviderFailing {
		t.Fatalf("%q %+v %v", reason, f, cause)
	}
}

// The measured case: OpenCode 2.x announces a 530 at once and then retries
// in silence. The call ends at the second notice with the provider's status
// instead of waiting out its limit, and its process cleanup is the
// executor's (confirmed here).
func TestRetryNoticesEndTheCallWithTheProviderStatus(t *testing.T) {
	scratch := t.TempDir()
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 120*time.Second), retryLineAt(3, "provider.internal", 530, 120*time.Second, 120*time.Second)}}
	begin := time.Now()
	reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, scratch))
	if reply.Reason != "model_unavailable" || reply.Provider == nil || *reply.Provider != (ProviderFailure{Status: 530, Error: "provider.internal"}) ||
		reply.ProviderEarlier || reply.Cleanup != executor.CleanupConfirmed || time.Since(begin) > 30*time.Second {
		t.Fatalf("%+v after %s", reply, time.Since(begin))
	}
	// The first notice alone waits while its next attempt fits the call.
	one := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 120*time.Second)}}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)
	if reply := localConfig(t, 10*time.Minute).Review(ctx, one, probeRequest(t, t.TempDir())); reply.Reason != "cancelled" || reply.Provider != nil {
		t.Fatalf("one notice with time to wait: %+v", reply)
	}
	// A call whose time cannot hold the announced wait ends at the first
	// notice (codeye start's bounded check is such a call).
	short := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 120*time.Second)}}
	if reply := localConfig(t, time.Minute).Review(t.Context(), short, probeRequest(t, t.TempDir())); reply.Reason != "model_unavailable" || reply.Provider == nil || reply.Provider.Status != 530 {
		t.Fatalf("short call: %+v", reply)
	}
}

// One failed attempt that OpenCode's next attempt survives is a good answer
// with no provider detail.
func TestOneRetryThenAnAnswerSucceeds(t *testing.T) {
	for _, kind := range []struct {
		error  string
		status int
	}{{"provider.internal", 530}, {"provider.rate-limit", 429}} {
		r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, kind.error, kind.status, time.Second)}, answer: sumAnswer}
		reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, t.TempDir()))
		if reply.Reason != "" || string(reply.Output) != `{"sum":5}` || reply.Provider != nil {
			t.Fatalf("%s: %+v", kind.error, reply)
		}
	}
	// Two rate-limit notices are tolerated too, and so are OpenCode's own
	// short retries of a provider that fails three times within 30 s.
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.rate-limit", 429, time.Second), retryLine(3, "provider.rate-limit", 429, time.Second)}, answer: sumAnswer}
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, t.TempDir())); reply.Reason != "" {
		t.Fatalf("two rate limits: %+v", reply)
	}
	r = &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 2*time.Second), retryLineAt(3, "provider.internal", 530, 2*time.Second, 4*time.Second),
		retryLineAt(4, "provider.internal", 530, 6*time.Second, 7*time.Second)}, answer: sumAnswer}
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, t.TempDir())); reply.Reason != "" || reply.Provider != nil {
		t.Fatalf("three fast 530s then an answer: %+v", reply)
	}
}

// A rate limit that keeps coming ends model_rate_limited with the status.
func TestRateLimitNoticesEndRateLimited(t *testing.T) {
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.rate-limit", 429, 20*time.Second), retryLineAt(3, "provider.rate-limit", 429, 20*time.Second, 20*time.Second),
		retryLineAt(4, "provider.rate-limit", 429, 40*time.Second, 20*time.Second)}}
	reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, t.TempDir()))
	if reply.Reason != "model_rate_limited" || reply.Provider == nil || *reply.Provider != (ProviderFailure{Status: 429, Error: "provider.rate-limit"}) {
		t.Fatalf("%+v", reply)
	}
}

// An authentication failure announced in a retry notice ends the call at
// that notice.
func TestAuthFailureInARetryNoticeEndsAtOnce(t *testing.T) {
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.auth", 401, time.Second)}}
	reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, t.TempDir()))
	if reply.Reason != ReasonAuthFailed || reply.Provider == nil || reply.Provider.Status != 401 || reply.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("%+v", reply)
	}
}

// A call that really times out with no provider error stays model_timeout
// with no provider detail, and records no failure for later calls.
func TestTimeoutWithoutNoticeStaysTimeout(t *testing.T) {
	scratch := t.TempDir()
	r := &streamingRunner{lines: []string{stepStartLine()}}
	reply := localConfig(t, 200*time.Millisecond).Review(t.Context(), r, probeRequest(t, scratch))
	if reply.Reason != "model_timeout" || reply.Provider != nil {
		t.Fatalf("%+v", reply)
	}
	if _, held := heldReason(scratch, "opencode/fixture", time.Now()); held {
		t.Fatal("a timeout was held for later calls")
	}
}

// A cancel of the caller is a cancel, whatever notices came before it.
func TestCallerCancelWinsOverRetryNotices(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 120*time.Second)}}
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	reply := localConfig(t, 10*time.Minute).Review(ctx, r, probeRequest(t, t.TempDir()))
	if reply.Reason != "cancelled" || reply.Provider != nil {
		t.Fatalf("%+v", reply)
	}
}

// OpenCode's final error event (1.x and 2.x shapes) carries the status and
// type next to the reason it already gave.
func TestErrorEventCarriesTheProviderStatus(t *testing.T) {
	for stdout, want := range map[string]ProviderFailure{
		stepStartLine() + `{"type":"error","sessionID":"session","error":{"type":"provider.internal","message":"m","status":530}}` + "\n": {Status: 530, Error: "provider.internal"},
		`{"type":"error","sessionID":"session","error":{"name":"APIError","data":{"statusCode":503,"message":"m"}}}` + "\n":               {Status: 503, Error: "APIError"},
	} {
		cfg := localConfig(t, time.Minute)
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful("opencode v2.4.5\n")
			}
			code := 1
			return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stdout)}}
		}), probeRequest(t, t.TempDir()))
		if reply.Reason != "model_unavailable" || reply.Provider == nil || *reply.Provider != want {
			t.Fatalf("%s: %+v", stdout, reply)
		}
	}
}

// Later calls of the attempt to the same model end at once with the held
// reason and detail and start no process; another model, another attempt
// and the end of the hold call again. Authentication holds for the attempt.
func TestLaterCallsOfTheAttemptStopEarly(t *testing.T) {
	scratch := t.TempDir()
	dead := []string{stepStartLine(), retryLine(2, "provider.internal", 530, time.Second), retryLineAt(3, "provider.internal", 530, 31*time.Second, time.Second)}
	first := &streamingRunner{lines: dead}
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), first, probeRequest(t, scratch)); reply.Reason != "model_unavailable" {
		t.Fatalf("first: %+v", reply)
	}
	later := &streamingRunner{lines: []string{stepStartLine()}, answer: sumAnswer}
	begin := time.Now()
	for range 4 {
		reply := localConfig(t, 10*time.Minute).Review(t.Context(), later, probeRequest(t, scratch))
		if reply.Reason != "model_unavailable" || !reply.ProviderEarlier || reply.Provider == nil || *reply.Provider != (ProviderFailure{Status: 530, Error: "provider.internal"}) ||
			reply.Cleanup != executor.CleanupNotStarted || reply.Model != "opencode/fixture" || reply.Version != "" {
			t.Fatalf("later: %+v", reply)
		}
	}
	if later.runs.Load() != 0 || time.Since(begin) > 5*time.Second {
		t.Fatalf("later calls ran %d processes in %s", later.runs.Load(), time.Since(begin))
	}
	other := localConfig(t, 10*time.Minute)
	other.Model = "opencode/other"
	if reply := other.Review(t.Context(), later, probeRequest(t, scratch)); reply.Reason != "" {
		t.Fatalf("another model: %+v", reply)
	}
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), later, probeRequest(t, t.TempDir())); reply.Reason != "" {
		t.Fatalf("another attempt: %+v", reply)
	}
	if _, held := heldReason(scratch, "opencode/fixture", time.Now().Add(providerHold)); held {
		t.Fatal("the hold of an unavailable provider does not end")
	}
	auth := t.TempDir()
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.auth", 401, time.Second)}}, probeRequest(t, auth)); reply.Reason != ReasonAuthFailed {
		t.Fatalf("auth: %+v", reply)
	}
	if h, held := heldReason(auth, "opencode/fixture", time.Now().Add(24*time.Hour)); !held || h.Reason != ReasonAuthFailed || h.Status != 401 {
		t.Fatalf("auth hold: %+v %v", h, held)
	}
	// A request the provider refused alone (400) and OpenCode's own error
	// are the call's: nothing is held; a final 5xx is held.
	for stdout, want := range map[string]bool{
		`{"type":"error","sessionID":"session","error":{"type":"provider.invalid-request","status":400}}`: false,
		`{"type":"error","sessionID":"session","error":{"type":"unknown","message":"File not found"}}`:    false,
		`{"type":"error","sessionID":"session","error":{"type":"provider.internal","status":503}}`:        true,
	} {
		scratch := t.TempDir()
		reply := localConfig(t, time.Minute).Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful("opencode v2.4.5\n")
			}
			code := 1
			return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stepStartLine() + stdout + "\n")}}
		}), probeRequest(t, scratch))
		if _, held := heldReason(scratch, "opencode/fixture", time.Now()); held != want || reply.Reason != "model_unavailable" {
			t.Fatalf("%s: held %v, %+v", stdout, held, reply)
		}
		if strings.Contains(stdout, "unknown") && reply.Provider != nil {
			t.Fatalf("OpenCode's own error recorded as the provider's: %+v", reply.Provider)
		}
	}
	// A rejected answer is the call's own: nothing is held.
	content := t.TempDir()
	bad := &streamingRunner{lines: []string{stepStartLine()}, answer: func(string) string { return strings.Join(strings.SplitAfter(events("not json"), "\n")[1:], "") }}
	if reply := localConfig(t, 10*time.Minute).Review(t.Context(), bad, probeRequest(t, content)); reply.Reason != "model_output_invalid" {
		t.Fatalf("content: %+v", reply)
	}
	if _, held := heldReason(content, "opencode/fixture", time.Now()); held {
		t.Fatal("a rejected answer was held")
	}
}

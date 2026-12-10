package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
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

// exitingRunner is a fake OpenCode whose model run prints stdout through
// Spec.OnStdout and exits 1.
func exitingRunner(stdout string) runnerFunc {
	return func(_ context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		if s.OnStdout != nil {
			s.OnStdout([]byte(stdout))
		}
		code := 1
		return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stdout)}}
	}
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

// Only the status and a known error type (any other type as "other") are
// kept from an event: never the message, the body, the URL or a host name.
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
		`{"type":"error","error":{"type":"has space <b>","status":99999}}`:                 {Error: OtherProviderError},
		`{"type":"retry","error":{"type":"provider.network"}}`:                             {Error: OtherProviderError},
		`{"type":"step_finish","sessionID":"s","part":{"reason":"stop"}}`:                  nil,
		`{"type":"error","error":{"type":"` + strings.Repeat("a", 65) + `","status":500}}`: {Status: 500, Error: OtherProviderError},
		`{"type":"error","error":"Provider request failed"}`:                               nil,
		`{"type":"retry","error":{"type":7,"status":"530"}}`:                               {Status: 530},
		`{"type":"retry","error":{"type":"provider.internal","status":530.5}}`:             {Error: "provider.internal"},
		`{"type":"error","error":{"name":"UnknownError","data":"text"}}`:                   {Error: OtherProviderError},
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
	r := &streamingRunner{lines: []string{stepStartLine(), retryLine(2, "provider.internal", 530, 120*time.Second), retryLineAt(3, "provider.internal", 530, 45*time.Second, 120*time.Second)}}
	begin := time.Now()
	reply := localConfig(t, 10*time.Minute).Review(t.Context(), r, probeRequest(t, scratch))
	if reply.Reason != "model_unavailable" || reply.Provider == nil || *reply.Provider != (ProviderFailure{Status: 530, Error: "provider.internal"}) ||
		reply.ProviderEarlier || reply.Cleanup != executor.CleanupConfirmed || time.Since(begin) > 30*time.Second {
		t.Fatalf("%+v after %s", reply, time.Since(begin))
	}
	// Failed request after request: the attempt's later calls wait out the
	// hold at once.
	if h, held := heldReason(scratch, "opencode/fixture", time.Now()); !held || h.Until == 0 {
		t.Fatalf("not held for a bounded time: %+v %v", h, held)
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
	shortScratch := t.TempDir()
	if reply := localConfig(t, time.Minute).Review(t.Context(), short, probeRequest(t, shortScratch)); reply.Reason != "model_unavailable" || reply.Provider == nil || reply.Provider.Status != 530 {
		t.Fatalf("short call: %+v", reply)
	}
	// One request's failure holds nothing yet.
	if _, held := heldReason(shortScratch, "opencode/fixture", time.Now()); held {
		t.Fatal("one failed request held the model")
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

// An authentication failure or a model not served announced in a retry
// notice ends the call at that notice. What OpenCode typed so (or a 401)
// holds the model for the rest of the attempt; a bare 403 or 404 holds
// nothing until a second call of the attempt fails the same way, and then
// for providerHold only.
func TestAuthFailureInARetryNoticeEndsAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		status     int
		reason     string
		forAttempt bool
	}{
		{"typed auth", "provider.auth", 401, ReasonAuthFailed, true},
		{"bare 401", "", 401, ReasonAuthFailed, true},
		{"typed no route", "provider.no-route", 404, ReasonModelNotFound, true},
		{"bare 403", "", 403, ReasonAuthFailed, false},
		{"bare 404", "", 404, ReasonModelNotFound, false},
		{"404 of another type", "provider.invalid-request", 404, ReasonModelNotFound, false},
	} {
		scratch := t.TempDir()
		notice := []string{stepStartLine(), retryLine(2, tc.kind, tc.status, time.Second)}
		reply := localConfig(t, 10*time.Minute).Review(t.Context(), &streamingRunner{lines: notice}, probeRequest(t, scratch))
		if reply.Reason != tc.reason || reply.Provider == nil || reply.Provider.Status != tc.status || reply.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%s: %+v", tc.name, reply)
		}
		h, held := heldReason(scratch, "opencode/fixture", time.Now().Add(24*time.Hour))
		if tc.forAttempt {
			if !held || h.Reason != tc.reason || h.Status != tc.status || h.Until != 0 {
				t.Fatalf("%s: not held for the attempt: %+v %v", tc.name, h, held)
			}
			continue
		}
		if _, now := heldReason(scratch, "opencode/fixture", time.Now()); now || held {
			t.Fatalf("%s: one refused request held the model", tc.name)
		}
		// The second call of the attempt that fails the same way holds the
		// model for providerHold, not for the attempt.
		second := &streamingRunner{lines: notice}
		if reply := localConfig(t, 10*time.Minute).Review(t.Context(), second, probeRequest(t, scratch)); reply.Reason != tc.reason || second.runs.Load() != 1 {
			t.Fatalf("%s: second call: %+v", tc.name, reply)
		}
		if h, held := heldReason(scratch, "opencode/fixture", time.Now()); !held || h.Reason != tc.reason || h.Until == 0 {
			t.Fatalf("%s: second failure not held: %+v %v", tc.name, h, held)
		}
		if _, held := heldReason(scratch, "opencode/fixture", time.Now().Add(providerHold)); held {
			t.Fatalf("%s: held past providerHold", tc.name)
		}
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
	// are the call's: nothing is held, however often. A final 5xx of one
	// request holds the model once a second call fails the same way; after
	// notices of failed request after request it holds at once.
	for _, tc := range []struct {
		stdout             string
		afterOne, afterTwo bool
	}{
		{`{"type":"error","sessionID":"session","error":{"type":"provider.invalid-request","status":400}}`, false, false},
		{`{"type":"error","sessionID":"session","error":{"type":"unknown","message":"File not found"}}`, false, false},
		{`{"type":"error","sessionID":"session","error":{"type":"provider.internal","status":503}}`, false, true},
		{retryLine(2, "provider.internal", 503, time.Second) + retryLine(3, "provider.internal", 503, time.Second) +
			`{"type":"error","sessionID":"session","error":{"type":"provider.internal","status":503}}`, true, true},
	} {
		scratch := t.TempDir()
		final := exitingRunner(stepStartLine() + tc.stdout + "\n")
		for i, want := range []bool{tc.afterOne, tc.afterTwo} {
			reply := localConfig(t, time.Minute).Review(t.Context(), final, probeRequest(t, scratch))
			if _, held := heldReason(scratch, "opencode/fixture", time.Now()); held != want || reply.Reason != "model_unavailable" || reply.ProviderEarlier {
				t.Fatalf("%s: call %d held %v, %+v", tc.stdout, i+1, held, reply)
			}
			if strings.Contains(tc.stdout, "unknown") && reply.Provider != nil {
				t.Fatalf("OpenCode's own error recorded as the provider's: %+v", reply.Provider)
			}
			if want {
				break
			}
		}
	}
	// A second failure of another kind starts the count again.
	mixed := t.TempDir()
	for _, status := range []int{503, 502} {
		localConfig(t, time.Minute).Review(t.Context(), exitingRunner(stepStartLine()+`{"type":"error","error":{"type":"provider.internal","status":`+strconv.Itoa(status)+`}}`+"\n"), probeRequest(t, mixed))
	}
	if _, held := heldReason(mixed, "opencode/fixture", time.Now()); held {
		t.Fatal("two different failures held the model")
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

// measuredNotice is a retry notice in the shape OpenCode 2.4.5 printed for
// a front that answered 530 with Retry-After: 120, without nextRetryAt: the
// wait is read from error.retryAfterMs (or a top-level retryAfterMs).
func measuredNotice(topLevel bool) string {
	errBody := `{"type":"provider.internal","message":"Provider request failed with HTTP 530 (POST http://127.0.0.1:9/v1/chat/completions)","status":530,"response":{"body":"<!doctype html>"}`
	if topLevel {
		return `{"type":"retry","timestamp":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `,"sessionID":"s","messageID":"m","attempt":2,"retryAfterMs":120000,"error":` + errBody + "}}\n"
	}
	return `{"type":"retry","timestamp":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `,"sessionID":"s","messageID":"m","attempt":2,"error":` + errBody + `,"retryAfterMs":120000}}` + "\n"
}

// A notice without nextRetryAt is timed by its retryAfterMs, in the error
// (measured) or at the top level: a call whose time cannot hold the wait
// ends at the first one.
func TestRetryAfterWithoutNextRetryAt(t *testing.T) {
	for _, top := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		var cause error
		w := newRetryWatch(ctx, func(err error) { cause = err })
		w.feed([]byte(measuredNotice(top)))
		cancel()
		if reason, f := w.result(); reason != "model_unavailable" || f != (ProviderFailure{Status: 530, Error: "provider.internal"}) || cause != errProviderFailing {
			t.Fatalf("top level %v: %q %+v", top, reason, f)
		}
	}
	// With time to wait, the same notice lets OpenCode try again.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	w := newRetryWatch(ctx, func(error) {})
	w.feed([]byte(measuredNotice(false)))
	if reason, _ := w.result(); reason != "" {
		t.Fatalf("ended with time to wait: %q", reason)
	}
}

// A line is judged by its type first: any line that is not a retry notice
// starts the row again, whatever its other fields hold (an error given as
// text, a timestamp as a string) and an unreadable line too; a notice with
// a timestamp of another type is timed by the worker's clock.
func TestRetryWatchReadsUnexpectedShapes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	for _, between := range []string{
		`{"type":"text","error":"text","timestamp":"soon","part":{"text":"x"}}`,
		`{"type":"step_start","timestamp":"2026-12-10T00:00:00Z","error":7}`,
		`{"type":"error","error":"Provider request failed"}`,
		`not json`,
		`{"type":["retry"]}`,
	} {
		w := newRetryWatch(ctx, func(error) {})
		w.feed([]byte(retryLine(2, "provider.internal", 530, time.Second)))
		w.feed([]byte(between + "\n"))
		w.feed([]byte(retryLineAt(3, "provider.internal", 530, 31*time.Second, time.Second)))
		if reason, _ := w.result(); reason != "" {
			t.Fatalf("%s did not start the row again: %q", between, reason)
		}
	}
	// Notices whose fields have unexpected types still count, on the
	// worker's clock.
	base := time.Now()
	clock := base
	w := newRetryWatch(ctx, func(error) {})
	w.now = func() time.Time { return clock }
	w.feed([]byte(`{"type":"retry","timestamp":"later","nextRetryAt":"x","error":{"type":"provider.internal","status":"530","retryAfterMs":"2000"}}` + "\n"))
	clock = base.Add(31 * time.Second)
	w.feed([]byte(`{"type":"retry","timestamp":{},"attempt":"3","error":{"type":"provider.internal","status":530}}` + "\n"))
	if reason, f := w.result(); reason != "model_unavailable" || f.Status != 530 {
		t.Fatalf("notices of unexpected field types: %q %+v", reason, f)
	}
}

// A timestamp more than clockSkew from the worker's clock, ahead or
// behind, is not read: the worker's clock times the row, so neither a clock
// far ahead ends a call at its second notice nor does one far behind keep
// a failing provider waiting.
func TestRetryWatchFallsBackToTheWorkerClock(t *testing.T) {
	for _, skew := range []time.Duration{10 * time.Minute, -10 * time.Minute, 2 * time.Hour, -2 * time.Hour} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		base := time.Now()
		clock := base
		w := newRetryWatch(ctx, func(error) {})
		w.now = func() time.Time { return clock }
		notice := func(attempt int, stamp time.Time) []byte {
			line, _ := json.Marshal(map[string]any{"type": "retry", "timestamp": stamp.UnixMilli(), "attempt": attempt,
				"nextRetryAt": stamp.Add(2 * time.Second).UnixMilli(), "error": map[string]any{"type": "provider.internal", "status": 530}})
			return append(line, '\n')
		}
		// OpenCode's clock says 40 s passed (skewed further), the worker's 1 s.
		w.feed(notice(2, base.Add(skew)))
		clock = base.Add(time.Second)
		w.feed(notice(3, base.Add(skew+40*time.Second)))
		if reason, _ := w.result(); reason != "" {
			t.Fatalf("skew %s: a skewed clock ended the call: %q", skew, reason)
		}
		// The worker's clock says 31 s passed since the row began.
		clock = base.Add(31 * time.Second)
		w.feed(notice(4, base.Add(skew+41*time.Second)))
		if reason, _ := w.result(); reason != "model_unavailable" {
			t.Fatalf("skew %s: the worker's clock did not time the row: %q", skew, reason)
		}
		cancel()
	}
	// Within clockSkew OpenCode's own clock times the row.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	w := newRetryWatch(ctx, func(error) {})
	w.feed([]byte(retryLineAt(2, "provider.internal", 530, -40*time.Second, time.Second)))
	w.feed([]byte(retryLine(3, "provider.internal", 530, time.Second)))
	if reason, _ := w.result(); reason != "model_unavailable" {
		t.Fatalf("OpenCode's clock within the skew was not read: %q", reason)
	}
}

// The caller's cancel that comes before the watch's verdict is a cancel:
// a notice that would end the call after it changes nothing and holds
// nothing.
func TestCallerCancelBeforeTheVerdict(t *testing.T) {
	scratch := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	runner := runnerFunc(func(rctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		first := stepStartLine() + retryLine(2, "provider.internal", 530, time.Second)
		s.OnStdout([]byte(first))
		cancel()
		<-rctx.Done()
		second := retryLineAt(3, "provider.internal", 530, 31*time.Second, time.Second)
		s.OnStdout([]byte(second))
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(first + second)}}
	})
	reply := localConfig(t, 10*time.Minute).Review(ctx, runner, probeRequest(t, scratch))
	if reply.Reason != "cancelled" || reply.Provider != nil {
		t.Fatalf("%+v", reply)
	}
	if _, err := os.Stat(heldPath(scratch, "opencode/fixture")); !os.IsNotExist(err) {
		t.Fatalf("a cancelled call left a hold record: %v", err)
	}
}

// A call the watch ends whose process cleanup is uncertain is
// recovery_required, like any such call, and holds nothing: the call's end
// is not known.
func TestStopWithUncertainCleanupIsRecoveryRequired(t *testing.T) {
	scratch := t.TempDir()
	runner := runnerFunc(func(rctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful("opencode v2.4.5\n")
		}
		out := stepStartLine() + retryLine(2, "provider.internal", 530, time.Second) + retryLineAt(3, "provider.internal", 530, 31*time.Second, time.Second)
		s.OnStdout([]byte(out))
		<-rctx.Done()
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupUncertain, Stdout: executor.Stream{Data: []byte(out)}}
	})
	reply := localConfig(t, 10*time.Minute).Review(t.Context(), runner, probeRequest(t, scratch))
	if reply.Reason != "recovery_required" || reply.Cleanup != executor.CleanupUncertain || reply.Provider != nil {
		t.Fatalf("%+v", reply)
	}
	if _, err := os.Stat(heldPath(scratch, "opencode/fixture")); !os.IsNotExist(err) {
		t.Fatalf("a call of uncertain cleanup left a hold record: %v", err)
	}
}

// Error types are recorded from one list, the record package's too.
func TestProviderErrorsAreTheRecordsList(t *testing.T) {
	if !reflect.DeepEqual(ProviderErrors(), record.ProviderErrors()) {
		t.Fatalf("opencode %v, record %v", ProviderErrors(), record.ProviderErrors())
	}
	if !ValidProviderError(OtherProviderError) || ValidProviderError("provider.network") || ValidProviderError("") {
		t.Fatal("ValidProviderError")
	}
}

// The two clocks are never mixed in one row's length: when the row's first
// notice or the current one has no usable timestamp, the worker's clock
// times the row, in either order.
func TestRetryWatchDoesNotMixClocks(t *testing.T) {
	notice := func(stamp any) []byte {
		line, _ := json.Marshal(map[string]any{"type": "retry", "timestamp": stamp, "attempt": 2,
			"error": map[string]any{"type": "provider.internal", "status": 530, "retryAfterMs": 2000}})
		return append(line, '\n')
	}
	for name, stamps := range map[string][2]func(time.Time) any{
		"unstamped then stamped": {func(time.Time) any { return "soon" }, func(b time.Time) any { return b.Add(45 * time.Second).UnixMilli() }},
		"stamped then unstamped": {func(b time.Time) any { return b.Add(-45 * time.Second).UnixMilli() }, func(time.Time) any { return nil }},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		base := time.Now()
		clock := base
		w := newRetryWatch(ctx, func(error) {})
		w.now = func() time.Time { return clock }
		w.feed(notice(stamps[0](base)))
		clock = base.Add(time.Second)
		w.feed(notice(stamps[1](clock)))
		if reason, _ := w.result(); reason != "" {
			t.Fatalf("%s: mixed clocks ended the call after 1 s: %q", name, reason)
		}
		clock = base.Add(31 * time.Second)
		w.feed(notice(stamps[1](clock)))
		if reason, _ := w.result(); reason != "model_unavailable" {
			t.Fatalf("%s: the worker's clock did not time the row: %q", name, reason)
		}
		cancel()
	}
}

// A strike is cleared by a call the provider answered in between: two
// single failures with an answer between them hold nothing.
func TestAnAnswerClearsTheStrike(t *testing.T) {
	scratch := t.TempDir()
	failing := exitingRunner(stepStartLine() + `{"type":"error","error":{"type":"provider.internal","status":503}}` + "\n")
	localConfig(t, time.Minute).Review(t.Context(), failing, probeRequest(t, scratch))
	if reply := localConfig(t, time.Minute).Review(t.Context(), &streamingRunner{lines: []string{stepStartLine()}, answer: sumAnswer}, probeRequest(t, scratch)); reply.Reason != "" {
		t.Fatalf("answer: %+v", reply)
	}
	if _, err := os.Stat(heldPath(scratch, "opencode/fixture")); !os.IsNotExist(err) {
		t.Fatalf("the strike outlived an answer: %v", err)
	}
	localConfig(t, time.Minute).Review(t.Context(), failing, probeRequest(t, scratch))
	if _, held := heldReason(scratch, "opencode/fixture", time.Now()); held {
		t.Fatal("two failures with an answer between them held the model")
	}
}

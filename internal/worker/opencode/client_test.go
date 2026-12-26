package opencode

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// testRelease is what the fake executables of these tests answer to
// --version.
const testRelease = "opencode v2.4.5\n"

type runnerFunc func(context.Context, executor.Spec) executor.Result

func (f runnerFunc) Run(ctx context.Context, s executor.Spec) executor.Result { return f(ctx, s) }

func successful(stdout string) executor.Result {
	code := 0
	return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(stdout)}}
}

// events is the stream of a message answered with text in one step.
func events(text string) string {
	parts := []map[string]any{{"type": "step_start"}, {"type": "reasoning", "text": "private reasoning"}, {"type": "text", "text": text}, {"type": "step_finish", "reason": "stop", "tokens": map[string]int{"input": 10, "output": 5}}}
	var lines strings.Builder
	for _, part := range parts {
		kind := part["type"]
		part["sessionID"], part["messageID"] = "session", "msg"
		line, _ := json.Marshal(map[string]any{"type": kind, "sessionID": "session", "part": part})
		lines.Write(line)
		lines.WriteByte('\n')
	}
	return lines.String()
}

// released answers --version with the release and the model process with
// run.
func released(release string, run func(context.Context, executor.Spec) executor.Result) runnerFunc {
	return func(ctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful(release)
		}
		return run(ctx, s)
	}
}

// captureRun keeps the spec of the model process and answers it.
func captureRun(seen *executor.Spec) runnerFunc {
	return released(testRelease, func(_ context.Context, s executor.Spec) executor.Result {
		*seen = s
		return successful(events("5"))
	})
}

// ask opens a session under scratch, sends one message and closes the
// session.
func ask(ctx context.Context, t *testing.T, cfg Config, scratch string, r executor.Runner) Reply {
	t.Helper()
	s, err := cfg.OpenSession(r, scratch, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	return s.Send(ctx, Message{Text: "Return the sum of 2 and 3."})
}

func TestMissingModelAndUnsupportedVersion(t *testing.T) {
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Timeout: time.Second}
	calls := 0
	runner := runnerFunc(func(context.Context, executor.Spec) executor.Result { calls++; return successful("99.0") })
	if reply := ask(t.Context(), t, cfg, t.TempDir(), runner); reply.Reason != ReasonNotConfigured || calls != 0 {
		t.Fatal(reply)
	}
	cfg.Model = "opencode/free"
	if reply := ask(t.Context(), t, cfg, t.TempDir(), runner); reply.Reason != "opencode_version_unsupported" || calls != 1 {
		t.Fatal(reply)
	}
}

func TestVersionProbeAndModelTimeoutsAreSeparate(t *testing.T) {
	for _, tc := range []struct {
		name, reason, version string
		failedSpec            int
		status                executor.Status
		cleanup               executor.Cleanup
		limit, probeLimit     time.Duration
	}{
		{name: "version timeout", reason: ReasonVersionTimeout, failedSpec: 1, limit: time.Minute, probeLimit: 30 * time.Second, status: executor.StatusTimedOut, cleanup: executor.CleanupConfirmed},
		{name: "short configured limit", reason: ReasonVersionTimeout, failedSpec: 1, limit: 12 * time.Second, probeLimit: 12 * time.Second, status: executor.StatusTimedOut, cleanup: executor.CleanupConfirmed},
		{name: "model timeout", reason: "model_timeout", version: "2.4.5", failedSpec: 2, limit: time.Minute, probeLimit: 30 * time.Second, status: executor.StatusTimedOut, cleanup: executor.CleanupConfirmed},
		{name: "cancelled version probe", reason: "cancelled", failedSpec: 1, limit: time.Minute, probeLimit: 30 * time.Second, status: executor.StatusCancelled, cleanup: executor.CleanupConfirmed},
		{name: "version executable cannot start", reason: "model_unavailable", failedSpec: 1, limit: time.Minute, probeLimit: 30 * time.Second, status: executor.StatusStartFailed, cleanup: executor.CleanupNotStarted},
		{name: "unconfirmed timeout cleanup", reason: "recovery_required", failedSpec: 1, limit: time.Minute, probeLimit: 30 * time.Second, status: executor.StatusTimedOut, cleanup: executor.CleanupUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			cfg := Config{Executable: filepath.Join(scratch, "opencode"), Model: "opencode/fixture", Timeout: tc.limit}
			s, err := cfg.OpenSession(nil, scratch, nil)
			if err != nil {
				t.Fatal(err)
			}
			var workdir string
			calls := 0
			s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
				calls++
				workdir = spec.Dir
				switch calls {
				case 1:
					if !reflect.DeepEqual(spec.Args, []string{"--version"}) || spec.Timeout != tc.probeLimit || len(spec.Stdin) != 0 {
						t.Fatalf("unexpected version probe: %v, timeout %v", spec.Args, spec.Timeout)
					}
					if tc.failedSpec == 2 {
						return successful(testRelease)
					}
				case 2:
					if spec.Args[0] != "run" || spec.Timeout != tc.limit || len(spec.Stdin) == 0 {
						t.Fatalf("unexpected model invocation: %v, timeout %v", spec.Args, spec.Timeout)
					}
				}
				return executor.Result{Status: tc.status, Cleanup: tc.cleanup}
			})
			reply := s.Send(t.Context(), Message{Text: "Return the sum."})
			s.Close()
			if reply.Reason != tc.reason || reply.Version != tc.version || reply.Cleanup != tc.cleanup || reply.Usage != nil || calls != tc.failedSpec {
				t.Fatalf("%d process invocations, reply %+v", calls, reply)
			}
			if _, err := os.Stat(workdir); (tc.cleanup == executor.CleanupUncertain && err != nil) ||
				(tc.cleanup != executor.CleanupUncertain && !os.IsNotExist(err)) {
				t.Fatalf("unexpected workspace state for %s: %v", tc.cleanup, err)
			}
		})
	}
}

func TestVersionProbeDeadlineKeepsCallerCancellationSeparate(t *testing.T) {
	for _, tc := range []struct {
		name, runnerReason, reason string
		callerDeadline             bool
	}{
		{name: "message deadline during probe", runnerReason: "context_deadline", reason: ReasonVersionTimeout},
		{name: "message deadline before probe", runnerReason: "cancelled_before_start", reason: "cancelled"},
		{name: "caller deadline", runnerReason: "context_deadline", reason: "cancelled", callerDeadline: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const shortLimit = 30 * time.Millisecond
			ctx := t.Context()
			scratch := t.TempDir()
			cfg := Config{Executable: filepath.Join(scratch, "opencode"), Model: "opencode/fixture", Timeout: shortLimit}
			if tc.callerDeadline {
				cfg.Timeout = time.Minute
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, shortLimit)
				defer cancel()
			}
			reply := ask(ctx, t, cfg, scratch, runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
				if !reflect.DeepEqual(spec.Args, []string{"--version"}) {
					t.Fatalf("unexpected call after version probe failed: %v", spec.Args)
				}
				<-ctx.Done()
				return executor.Result{Status: executor.StatusCancelled, Reason: tc.runnerReason, Cleanup: executor.CleanupConfirmed}
			}))
			if reply.Reason != tc.reason || reply.Version != "" || reply.Usage != nil {
				t.Fatalf("unexpected reply: %+v", reply)
			}
		})
	}
}

// Only a stream that ends one step of the named session with stop is an
// answer.
func TestEventGates(t *testing.T) {
	valid := events("answer")
	for name, c := range map[string]struct{ stream, want string }{
		"output cap":     {strings.Replace(valid, `"reason":"stop"`, `"reason":"length"`, 1), outputCapped},
		"content filter": {strings.Replace(valid, `"reason":"stop"`, `"reason":"content-filter"`, 1), "model_output_incomplete"},
		"tool use":       {strings.Replace(valid, `"type":"text"`, `"type":"tool_use"`, 2), "policy_blocked"},
		"trailing text":  {valid + "oops", invalidAnswer},
		"empty":          {"", "model_output_incomplete"},
		"over the bound": {events(strings.Repeat("x", maxOutput+1)), "model_output_incomplete"},
	} {
		if text, _, _, got := collectText([]byte(c.stream), false); got != c.want || text != "" {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
	if text, usage, session, reason := collectText([]byte(valid), false); text != "answer" || usage == nil || *usage != (Usage{Input: 10, Output: 5}) || session != "session" || reason != "" {
		t.Errorf("%q %+v %q %q", text, usage, session, reason)
	}
}

func writeCredential(t *testing.T, dir string, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, "model.json")
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// The credential is read at every message, from either a CODEYE credential or
// an OpenCode auth.json entry of type api; a missing, shared or mismatched
// file makes no request.
func TestCredentialReadAtCallTime(t *testing.T) {
	scratch := t.TempDir()
	dir := t.TempDir()
	var seen []*executor.ModelProvider
	runner := released(testRelease, func(_ context.Context, s executor.Spec) executor.Result {
		seen = append(seen, s.OpenCodeProvider)
		if s.OpenCodeProvider == nil || !slices.Contains(s.Redact, s.OpenCodeProvider.APIKey) {
			t.Fatal("key not masked")
		}
		return successful(events("5"))
	})
	path := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(dir, "opencode"), Model: "openai/gpt-6.2-sol", CredentialFile: path, Timeout: time.Minute}
	if r := ask(t.Context(), t, cfg, scratch, runner); r.Reason != "" || seen[0].APIKey != "sk-one" || seen[0].BaseURL != "http://127.0.0.1:9/v1" {
		t.Fatalf("%+v", r)
	}
	writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-two"}`, 0o600)
	if r := ask(t.Context(), t, cfg, scratch, runner); r.Reason != "" || seen[1].APIKey != "sk-two" {
		t.Fatal("key not re-read")
	}
	auth := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(auth, []byte(`{"openai":{"type":"api","key":"sk-auth"},"anthropic":{"type":"oauth","access":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.CredentialFile = auth
	if r := ask(t.Context(), t, cfg, scratch, runner); r.Reason != "" || seen[2].APIKey != "sk-auth" {
		t.Fatal("auth.json entry")
	}
	before := len(seen)
	for name, c := range map[string]Config{
		"oauth entry":     {Executable: cfg.Executable, Model: "anthropic/claude-opus-5-5", CredentialFile: auth, Timeout: time.Minute},
		"missing file":    {Executable: cfg.Executable, Model: cfg.Model, CredentialFile: filepath.Join(dir, "none.json"), Timeout: time.Minute},
		"other provider":  {Executable: cfg.Executable, Model: "anthropic/claude-opus-5-5", CredentialFile: path, Timeout: time.Minute},
		"readable by all": {Executable: cfg.Executable, Model: cfg.Model, CredentialFile: writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openai","api_key":"k"}`, 0o644), Timeout: time.Minute},
		"multi-line key":  {Executable: cfg.Executable, Model: cfg.Model, CredentialFile: writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openai","api_key":"a\nb"}`, 0o600), Timeout: time.Minute},
		"unknown field":   {Executable: cfg.Executable, Model: cfg.Model, CredentialFile: writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openai","api_key":"k","x":1}`, 0o600), Timeout: time.Minute},
	} {
		if runtime.GOOS == "windows" && name == "readable by all" {
			continue
		}
		if r := ask(t.Context(), t, c, scratch, runner); r.Reason != ReasonCredentialUnavailable {
			t.Errorf("%s: %s", name, r.Reason)
		}
	}
	if len(seen) != before {
		t.Fatal("a request was made without a usable credential")
	}
}

// Another OpenCode 2.x release runs and is marked untested; 1.x and an
// answer that is not a release version are refused.
func TestUntestedVersion(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		version, reason string
		untested        bool
	}{
		{"2.0.0-beta.1", "", true},
		{"2.4.5", "", false},
		{"2.6.3", "", false},
		{"2.6.7", "", false},
		{"2.6.7-beta.1", "", true},
		{"2.99.0", "", true},
		{"1.20.0", ReasonSessionUnsupported, false},
		{"99.0", "opencode_version_unsupported", false},
		{"opencode", "opencode_version_unsupported", false},
	} {
		version, want := tc.version, tc.reason
		runner := released(version+"\n", func(context.Context, executor.Spec) executor.Result { return successful(events("5")) })
		r := ask(t.Context(), t, Config{Executable: filepath.Join(dir, "opencode"), Model: "opencode/free", Timeout: time.Minute}, t.TempDir(), runner)
		if r.Reason != want {
			t.Fatalf("%s: %q", version, r.Reason)
		}
		if want == "" && (r.Version != version || VersionUntested(r.Version) != tc.untested) {
			t.Fatalf("%s: version %q", version, r.Version)
		}
	}
}

// Every release of TestedVersions is tested; another release and an
// unreported version are told apart.
func TestTestedVersions(t *testing.T) {
	for _, v := range TestedVersions {
		if VersionUntested(v) {
			t.Errorf("%s is untested", v)
		}
	}
	if !VersionUntested("1.19.6") || !VersionUntested("2.4.6") || VersionUntested("") || TestedVersionList() != "2.4.5, 2.6.3, 2.6.7" {
		t.Fatalf("untested 1.19.6 %v, empty %v, list %q", VersionUntested("1.19.6"), VersionUntested(""), TestedVersionList())
	}
}

// A failed `opencode run` is classified by its JSON error event.
func TestProviderFailureReasons(t *testing.T) {
	for status, want := range map[int]string{401: ReasonAuthFailed, 403: ReasonAuthFailed, 404: ReasonModelNotFound, 429: "model_rate_limited", 500: "model_unavailable"} {
		line := `{"type":"error","sessionID":"s","error":{"name":"APIError","data":{"message":"x","statusCode":` + strconv.Itoa(status) + `}}}` + "\n"
		if got := providerFailure([]byte(`{"type":"step_start"}` + "\n" + line)); got != want {
			t.Errorf("%d: %s", status, got)
		}
	}
	if got := providerFailure([]byte(`{"type":"error","error":{"name":"ProviderModelNotFoundError","data":{}}}`)); got != ReasonModelNotFound {
		t.Fatal(got)
	}
	if got := providerFailure([]byte("not json")); got != "model_unavailable" {
		t.Fatal(got)
	}
	r := ask(t.Context(), t, localConfig(t, time.Minute), t.TempDir(), exitingRunner(`{"type":"error","sessionID":"s","error":{"name":"APIError","data":{"statusCode":401}}}`+"\n"))
	if r.Reason != ReasonAuthFailed || r.Version != "2.4.5" {
		t.Fatalf("%+v", r)
	}
}

// TestLiveInFlightCancel: once the upstream has received the request, the
// caller cancels and the real binary's cleanup is confirmed.
func TestLiveInFlightCancel(t *testing.T) {
	bin, _ := liveBin(t)
	asker := &stallingAsker{}
	upstream := httptest.NewServer(asker)
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	submitted := make(chan bool, 1)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				submitted <- false
				return
			case <-tick.C:
				if asker.requests.Load() > 0 {
					submitted <- true
					cancel()
					return
				}
			}
		}
	}()
	reply := ask(ctx, t, liveKeyConfig(t, bin, upstream.URL), t.TempDir(), &executor.Executor{})
	cancel()
	if !<-submitted || reply.Reason != "cancelled" || reply.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("cancel: reason=%s cleanup=%s", reply.Reason, reply.Cleanup)
	}
}

// TestLiveTimeoutCleansUpTheProcessTree: a message the provider does not
// answer in time ends model_timeout with the process tree's cleanup
// confirmed, whatever processes the binary started (OpenCode 2.x runs its
// session in a child server).
func TestLiveTimeoutCleansUpTheProcessTree(t *testing.T) {
	bin, release := liveBin(t)
	if runtime.GOOS != "linux" {
		t.Skip("asks pgrep for the process group")
	}
	upstream := httptest.NewServer(&stallingAsker{})
	defer upstream.Close()
	cfg := liveKeyConfig(t, bin, upstream.URL)
	cfg.Timeout = 8 * time.Second
	var started []executor.ProcessIdentity
	reply := ask(t.Context(), t, cfg, t.TempDir(), runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
		spec.OnStarted = func(_ context.Context, id executor.ProcessIdentity) error {
			started = append(started, id)
			return nil
		}
		return (&executor.Executor{}).Run(ctx, spec)
	}))
	if reply.Reason != "model_timeout" || reply.Cleanup != executor.CleanupConfirmed || len(started) != 2 {
		t.Fatalf("OpenCode %s: reason %q, cleanup %s, %d processes started", release, reply.Reason, reply.Cleanup, len(started))
	}
	if out, err := exec.Command("pgrep", "-s", strconv.Itoa(started[1].PID)).Output(); err == nil {
		t.Fatalf("session %d still has processes: %s", started[1].PID, out)
	}
}

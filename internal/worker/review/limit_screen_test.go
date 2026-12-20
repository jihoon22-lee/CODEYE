package review

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// clientSessionCaller opens real opencode sessions on a fake runner, so the
// stage reads the replies the client makes of hand-made event streams.
type clientSessionCaller struct {
	noExploration
	t      *testing.T
	cfg    opencode.Config
	runner executor.Runner
}

func (c *clientSessionCaller) Review(context.Context, executor.Runner, opencode.Request) opencode.Reply {
	c.t.Error("a model role was called on the direct path")
	return opencode.Reply{Reason: "model_unavailable"}
}

func (c *clientSessionCaller) ReviewPath(string) opencode.PathChoice { return directChoice }

func (c *clientSessionCaller) OpenReviewSession(_ executor.Runner, scratch, digest, role string, protected []string) (ReviewSession, error) {
	return c.cfg.OpenSession(c.runner, scratch, digest, role, protected)
}

// streamLine is one event of a session message's stream.
func streamLine(kind string, extra map[string]any) string {
	part := map[string]any{"type": kind, "sessionID": "ses_s", "messageID": "msg_s"}
	for k, v := range extra {
		part[k] = v
	}
	line, _ := json.Marshal(map[string]any{"type": kind, "sessionID": "ses_s", "part": part})
	return string(line) + "\n"
}

// callTool calls a tool of the message's tool server as OpenCode would
// (name "" lists the tools).
func callTool(t *testing.T, ep *executor.ToolEndpoint, name string, args any) {
	t.Helper()
	method, params := "tools/list", any(nil)
	if name != "" {
		method, params = "tools/call", map[string]any{"name": name, "arguments": args}
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	// No kept connection: the server closes with the message's process.
	req.Close = true
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

// TC-1636: a direct review session whose first message read and submitted
// through the platform's tools and then requested bash ends as the same
// stream does after a clean exit, also when the time limit cut it: the
// session fails policy_blocked, keeps no candidate and gets no follow-up.
// Without the bash request the cut message is the time limit, the
// follow-up answers and the submission stays. A follow-up the time limit
// cut after a bash request is policy_blocked; the session keeps its
// submission as with a clean-exit policy_blocked follow-up, and names both
// processes the time limit ended.
func TestLimitCutSessionWithAForeignTool(t *testing.T) {
	cred := filepath.Join(t.TempDir(), "model.json")
	if err := os.WriteFile(cred, []byte(`{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := opencode.Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: cred, Timeout: time.Minute}
	toolUse := func(tool string) string { return streamLine("tool_use", map[string]any{"tool": tool}) }
	first := []string{streamLine("step_start", nil), toolUse(executor.ToolServer + "_" + explore.ToolRead), toolUse(executor.ToolServer + "_" + explore.ToolSubmit)}
	answer := []string{streamLine("step_start", nil), streamLine("text", map[string]any{"text": "끝"}), streamLine("step_finish", map[string]any{"reason": "stop", "tokens": map[string]int{"input": 4, "output": 2}})}
	for _, tc := range []struct {
		name     string
		lines    []string
		cut      bool
		follow   []string
		outcome  string
		reason   string
		calls    []string
		accepted int
		stopped  int
	}{
		{"time limit, bash", append(append([]string{}, first...), toolUse("bash")), true, nil, record.SessionFailed, "policy_blocked", []string{"policy_blocked"}, 0, 0},
		{"clean exit, bash", append(append(append([]string{}, first...), toolUse("bash"), streamLine("step_finish", map[string]any{"reason": "tool-calls"})), answer...), false, nil,
			record.SessionFailed, "policy_blocked", []string{"policy_blocked"}, 0, 0},
		{"time limit, platform tools only", first, true, nil, record.SessionTimeLimit, "", []string{"model_timeout", "accepted"}, 1, 1},
		{"time limit, then a follow-up cut after bash", first, true, []string{streamLine("step_start", nil), toolUse("bash")}, record.SessionTimeLimit, "",
			[]string{"model_timeout", "policy_blocked"}, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var runs atomic.Int32
			runner := runnerOf(func(_ context.Context, s executor.Spec) executor.Result {
				if reflect.DeepEqual(s.Args, []string{"--version"}) {
					code := 0
					return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte("opencode v2.4.5\n")}}
				}
				code := 0
				callTool(t, s.OpenCodeTools, "", nil)
				if n := runs.Add(1); n > 1 && tc.follow != nil {
					return executor.Result{Status: executor.StatusTimedOut, Reason: "timeout", Cleanup: executor.CleanupConfirmed, Process: executor.ProcessIdentity{PID: 4243, StartTime: 8},
						Stdout: executor.Stream{Data: []byte(strings.Join(tc.follow, ""))}}
				} else if n > 1 {
					return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(strings.Join(answer, ""))}}
				}
				callTool(t, s.OpenCodeTools, explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
				callTool(t, s.OpenCodeTools, explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
				out := executor.Stream{Data: []byte(strings.Join(tc.lines, ""))}
				if tc.cut {
					return executor.Result{Status: executor.StatusTimedOut, Reason: "timeout", Cleanup: executor.CleanupConfirmed, Process: executor.ProcessIdentity{PID: 4242, StartTime: 7}, Stdout: out}
				}
				return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: out}
			})
			j := modulesJob(t, nil)
			c := &clientSessionCaller{t: t, cfg: cfg, runner: runner}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			r := s.sessionTask("d01")
			rec := readSession(t, j, "d01")
			var calls []string
			for _, call := range rec.Calls {
				calls = append(calls, call.Outcome)
				if call.ProviderStatus != 0 || call.OutputCap != 0 {
					t.Fatalf("call %+v", call)
				}
			}
			sess := rec.Session
			if sess.Outcome != tc.outcome || sess.Reason != tc.reason || !reflect.DeepEqual(calls, tc.calls) || len(sess.Candidates) != tc.accepted || int(runs.Load()) != len(tc.calls) {
				t.Fatalf("calls %v runs %d session %+v", calls, runs.Load(), sess)
			}
			if (r.Status == domain.TaskSucceeded) != (tc.outcome == record.SessionTimeLimit) || (tc.reason != "" && r.Reason != tc.reason) {
				t.Fatalf("task %s %s", r.Status, r.Reason)
			}
			if len(r.StoppedAtLimit) != tc.stopped {
				t.Fatalf("stopped %+v", r.StoppedAtLimit)
			}
		})
	}
}

type runnerOf func(context.Context, executor.Spec) executor.Result

func (f runnerOf) Run(ctx context.Context, s executor.Spec) executor.Result { return f(ctx, s) }

// TC-1637: a recheck question call that ended policy_blocked fails its run
// the same way whether or not the time limit ended its process: no further
// try of the run, run 2 still runs, the slot fails as one run failed.
func TestRecheckBlockedCallAfterALimit(t *testing.T) {
	pid := executor.ProcessIdentity{PID: 4242, StartTime: 7}
	for _, stopped := range []executor.ProcessIdentity{{}, pid} {
		blocked := func(func(string, any) string, opencode.Message) opencode.Reply {
			return opencode.Reply{Reason: "policy_blocked", Stopped: stopped, Cleanup: executor.CleanupConfirmed}
		}
		j, run := capRecheckSetup(t, true, [][]sessionStep{{blocked}, {askQuestions}, {readsGateway, concludes(stands)}})
		r := run("r001")
		rec := readRecheck(t, j, "r001")
		one := rec.Recheck.Runs[0]
		if one.Retried || one.Failure != "policy_blocked" || rec.Calls[0].Outcome != "policy_blocked" || len(rec.Recheck.Runs) != 2 {
			t.Fatalf("stopped %+v: runs %+v calls %+v", stopped, rec.Recheck.Runs, rec.Calls)
		}
		if r.Status != domain.TaskFailed || r.Reason != "recheck_run_failed" || len(r.StoppedAtLimit) != 0 {
			t.Fatalf("stopped %+v: %s %s %+v", stopped, r.Status, r.Reason, r.StoppedAtLimit)
		}
	}
}

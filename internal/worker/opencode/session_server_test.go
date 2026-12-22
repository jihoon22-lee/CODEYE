package opencode

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

type fakeServer struct{ listed bool }

func (f *fakeServer) Endpoint() *executor.ToolEndpoint {
	return &executor.ToolEndpoint{URL: "http://127.0.0.1:9/mcp", Token: strings.Repeat("a", 32)}
}
func (f *fakeServer) Listed() bool { return f.listed }

// TC-1699: a session message takes the caller's own tool endpoint: each
// message names it to the process, the event stream has room for what the
// server may answer, and a process that never asked for the tools answered
// without them.
func TestSessionMessageWithTheCallersToolServer(t *testing.T) {
	cfg := keyConfig(t)
	server := &fakeServer{listed: true}
	stream := toolEvents("ses_1", "codeye_run", "done")
	var specs []executor.Spec
	s := stepSession(t, cfg, t.TempDir(), SessionRoleStage, runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		specs = append(specs, spec)
		return successful(stream)
	}))
	for range 2 {
		if r := s.Send(t.Context(), Message{Text: "x", Server: server, ServerBytes: 1 << 20}); r.Reason != "" || r.Text != "done" || r.SessionID != "ses_1" || r.Usage == nil || r.Steps != 2 {
			t.Fatalf("%+v", r)
		}
	}
	for i, spec := range specs {
		if !reflect.DeepEqual(spec.OpenCodeTools, server.Endpoint()) || spec.StdoutLimit < 6<<20 || spec.StdoutLimit > 256<<20 {
			t.Errorf("message %d: tools %+v, stdout limit %d", i, spec.OpenCodeTools, spec.StdoutLimit)
		}
	}
	stream = toolEvents("ses_1", "bash", "done")
	if r := s.Send(t.Context(), Message{Text: "x", Server: server, ServerBytes: 1 << 20}); r.Reason != "policy_blocked" {
		t.Errorf("a tool of somebody else: %+v", r)
	}
	server.listed, stream = false, sessionEvents("ses_1", "done")
	if r := s.Send(t.Context(), Message{Text: "x", Server: server, ServerBytes: 1 << 20}); r.Reason != ReasonExplorationUnavailable {
		t.Errorf("tools nobody asked for: %+v", r)
	}
	for name, m := range map[string]Message{
		"no bound on what it answers": {Text: "x", Server: server},
		"too much":                    {Text: "x", Server: server, ServerBytes: MaxServerBytes + 1},
		"beside the snapshot tools":   {Text: "x", Server: server, ServerBytes: 1, Explore: liveSource{}},
		"a finish without tools":      {Text: "x", Finished: make(chan struct{})},
	} {
		if r := s.Send(t.Context(), m); r.Reason != "invalid_review_input" {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

// TC-1699: a model that said it is finished and goes on is ended after the
// grace. The message counts as answered, its process as stopped by the call
// itself, and neither its end nor a message cut by its own time limit keeps
// the attempt's next conversation from starting.
func TestSessionMessageEndsAfterTheModelFinished(t *testing.T) {
	cfg := keyConfig(t)
	proc := executor.ProcessIdentity{PID: 9, StartTime: 3}
	runs := 0
	hang := runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		runs++
		<-ctx.Done()
		return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: proc,
			Stdout: executor.Stream{Data: []byte(toolEvents("ses_1", "codeye_finish", ""))}}
	})
	scratch := t.TempDir()
	finished := make(chan struct{})
	close(finished)
	r := stepSession(t, cfg, scratch, SessionRoleStage, hang).Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1,
		Finished: finished, FinishGrace: 20 * time.Millisecond, Timeout: time.Minute})
	if r.Reason != "" || r.Stopped != proc || r.SessionID != "ses_1" || r.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("finished: %+v", r)
	}
	for i := range stepStrikes + 1 {
		r = stepSession(t, cfg, scratch, SessionRoleStage, hang).Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1, Timeout: 20 * time.Millisecond})
		if r.Reason != "model_timeout" || r.Stopped != proc || runs != i+2 {
			t.Fatalf("conversation %d cut by its time limit: %+v after %d runs", i, r, runs)
		}
	}
}

// foreignStreams are event streams of a stage message that requested
// something outside the caller's tools, after a call to one of them.
func foreignStreams(own string) map[string]string {
	begin := sessionLine("step_start", nil) + sessionLine("tool_use", map[string]any{"tool": own})
	return map[string]string{"another tool": begin + bashUse, "a permission": begin + permission}
}

// TC-1701: a message that was ended after its finish is screened like every
// other end (A197): a request outside the caller's tools makes it
// policy_blocked, and its process stays named as stopped by the call.
func TestFinishedSessionMessageIsScreenedForForeignRequests(t *testing.T) {
	proc := executor.ProcessIdentity{PID: 9, StartTime: 3}
	for name, stream := range foreignStreams("codeye_finish") {
		t.Run(name, func(t *testing.T) {
			finished := make(chan struct{})
			close(finished)
			s := stepSession(t, keyConfig(t), t.TempDir(), SessionRoleStage, runnerFunc(func(ctx context.Context, spec executor.Spec) executor.Result {
				if reflect.DeepEqual(spec.Args, []string{"--version"}) {
					return successful("opencode v2.6.3\n")
				}
				<-ctx.Done()
				return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Process: proc,
					Stdout: executor.Stream{Data: []byte(stream)}}
			}))
			r := s.Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1,
				Finished: finished, FinishGrace: 20 * time.Millisecond, Timeout: time.Minute})
			if r.Reason != "policy_blocked" || r.Stopped != proc || r.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("%+v", r)
			}
		})
	}
}

// TC-1701: a message whose process never asked for the caller's tool list
// is screened as well: the request outside the tools decides, not the
// missing tools.
func TestUnlistedToolServerIsScreenedForForeignRequests(t *testing.T) {
	for name, stream := range foreignStreams("codeye_run") {
		t.Run(name, func(t *testing.T) {
			s := stepSession(t, keyConfig(t), t.TempDir(), SessionRoleStage, runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
				if reflect.DeepEqual(spec.Args, []string{"--version"}) {
					return successful("opencode v2.6.3\n")
				}
				return successful(stream)
			}))
			if r := s.Send(t.Context(), Message{Text: "x", Server: &fakeServer{}, ServerBytes: 1}); r.Reason != "policy_blocked" {
				t.Fatalf("%+v", r)
			}
		})
	}
}

// TC-1700: whether a node can hold tool sessions is known before anything
// is sent, with what is missing.
func TestToolSessionsSaysWhatIsMissing(t *testing.T) {
	key := keyConfig(t)
	other := key
	other.CredentialFile = writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"openrouter","api_key":"fake-key-`+"0123456789"+`"}`, 0o600)
	other.Model = "openrouter/some/model"
	gone := key
	gone.CredentialFile += ".missing"
	for name, c := range map[string]struct {
		cfg     Config
		version string
		want    string
	}{
		"ready":               {key, "2.6.3", ""},
		"no model":            {Config{Executable: key.Executable}, "2.6.3", ReasonNotConfigured},
		"OpenCode 1.x":        {key, "1.15.0", ReasonToolsUnsupported},
		"release not known":   {key, "", ReasonToolsVersionUnknown},
		"provider unverified": {other, "2.6.3", ReasonToolsNotVerified},
		"no key":              {gone, "2.6.3", ReasonCredentialUnavailable},
	} {
		if got, rule := c.cfg.ToolSessions(c.version); got != c.want {
			t.Errorf("%s: %q (%s), want %q", name, got, rule, c.want)
		}
	}
	if SettingRole(SessionRoleStage) {
		t.Error("a stage takes the model's own settings")
	}
}

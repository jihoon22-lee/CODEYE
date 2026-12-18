package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// sessionEvents is the event stream of one session message answering text.
func sessionEvents(session, text string) string {
	parts := []map[string]any{{"type": "step_start"}, {"type": "text", "text": text}, {"type": "step_finish", "reason": "stop", "tokens": map[string]int{"input": 7, "output": 3}}}
	var lines strings.Builder
	for _, part := range parts {
		kind := part["type"]
		part["sessionID"], part["messageID"] = session, "msg_"+session
		line, _ := json.Marshal(map[string]any{"type": kind, "sessionID": session, "part": part})
		lines.Write(line)
		lines.WriteByte('\n')
	}
	return lines.String()
}

func keyConfig(t *testing.T) Config {
	t.Helper()
	key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`"}`, 0o600)
	return Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: time.Minute}
}

// TC-1525: the messages of a session run one OpenCode process each in the
// session's own directory: the first `run` names a title and no session,
// every later one continues the session the first output named; the
// message is the standard input as written (no wrapper, no attachment);
// a managed call keeps its store in the session's data home; the answer is
// the text of the last step; Close removes the directory and a later
// message is refused.
func TestSessionMessagesContinueOneSession(t *testing.T) {
	cfg := keyConfig(t)
	scratch := t.TempDir()
	s, err := cfg.OpenSession(nil, scratch, strings.Repeat("0", 64), "recheck", nil)
	if err != nil {
		t.Fatal(err)
	}
	var runs [][]string
	var stdins []string
	s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		if spec.Dir != s.dir || spec.WorkspaceRoot != s.dir || spec.OpenCodeDataHome != filepath.Join(s.dir, "data") || spec.OpenCodeTools != nil {
			t.Fatalf("dir %q, data home %q, tools %v", spec.Dir, spec.OpenCodeDataHome, spec.OpenCodeTools)
		}
		runs = append(runs, spec.Args)
		stdins = append(stdins, string(spec.Stdin))
		return successful(sessionEvents("ses_1", "answer "+string(spec.Stdin)))
	})
	one := s.Send(t.Context(), Message{Text: "첫 질문"})
	two := s.Send(t.Context(), Message{Text: "둘째 질문", Timeout: 90 * time.Second})
	if one.Reason != "" || one.Text != "answer 첫 질문" || one.SessionID != "ses_1" || one.Usage == nil || one.Usage.Output != 3 || one.RequestDigest == "" {
		t.Fatalf("first: %+v", one)
	}
	if two.Reason != "" || two.Text != "answer 둘째 질문" || s.ID() != "ses_1" {
		t.Fatalf("second: %+v", two)
	}
	if !slices.Contains(runs[0], "--title") || slices.Contains(runs[0], "--session") || slices.Contains(runs[0], "--file") {
		t.Fatalf("first run %v", runs[0])
	}
	if i := slices.Index(runs[1], "--session"); i < 0 || runs[1][i+1] != "ses_1" || slices.Contains(runs[1], "--title") {
		t.Fatalf("second run %v", runs[1])
	}
	if !reflect.DeepEqual(stdins, []string{"첫 질문", "둘째 질문"}) {
		t.Fatalf("stdin %q", stdins)
	}
	dir := s.dir
	if c := s.Close(); c != executor.CleanupConfirmed {
		t.Fatal(c)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("directory kept: %v", err)
	}
	if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != ReasonSessionClosed {
		t.Fatal(r.Reason)
	}
	if c := s.Close(); c != executor.CleanupConfirmed {
		t.Fatal(c)
	}
}

// TC-1526: what ends or refuses a session. OpenCode 1.x cannot continue a
// session; a release that changes after the first message ends it; a
// message whose cleanup was not confirmed ends it (recovery_required, and
// Close reports the cleanup uncertain); a process that ran without naming
// a session ends it (session_lost); an answer of another session is not
// read; an empty answer is model_answer_empty; a message stopped by its time
// limit keeps the session for a follow-up; review roles cannot open a
// session and session roles cannot send a review request; a time limit
// above MaxSessionMessageTimeout is refused.
func TestSessionEndsAndRefusals(t *testing.T) {
	version := func(v string) executor.Result { return successful(v + "\n") }
	open := func(t *testing.T, cfg Config, run func(n int, spec executor.Spec) executor.Result) *Session {
		t.Helper()
		s, err := cfg.OpenSession(nil, t.TempDir(), strings.Repeat("0", 64), "session", nil)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
			if reflect.DeepEqual(spec.Args, []string{"--version"}) {
				return run(0, spec)
			}
			n++
			return run(n, spec)
		})
		return s
	}
	t.Run("1.x", func(t *testing.T) {
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			if n > 0 {
				t.Fatal("ran a 1.x session message")
			}
			return version("1.19.6")
		})
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != ReasonSessionUnsupported {
			t.Fatal(r.Reason)
		}
	})
	t.Run("release changed", func(t *testing.T) {
		probes := 0
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			if n == 0 {
				probes++
				if probes == 1 {
					return version("opencode v2.6.3")
				}
				return version("opencode v2.7.0")
			}
			if n > 1 {
				t.Fatal("ran a message after the release changed")
			}
			return successful(sessionEvents("ses_1", "a"))
		})
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != "" {
			t.Fatal(r.Reason)
		}
		if r := s.Send(t.Context(), Message{Text: "y"}); r.Reason != ReasonSessionVersionChanged {
			t.Fatal(r.Reason)
		}
		if r := s.Send(t.Context(), Message{Text: "z"}); r.Reason != ReasonSessionVersionChanged || r.Cleanup != executor.CleanupNotStarted {
			t.Fatal(r)
		}
	})
	t.Run("cleanup uncertain", func(t *testing.T) {
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			if n == 0 {
				return version("opencode v2.6.3")
			}
			return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupUncertain}
		})
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != "recovery_required" {
			t.Fatal(r.Reason)
		}
		if r := s.Send(t.Context(), Message{Text: "y"}); r.Reason != "recovery_required" || r.Cleanup != executor.CleanupNotStarted {
			t.Fatal(r)
		}
		if c := s.Close(); c != executor.CleanupUncertain {
			t.Fatal(c)
		}
	})
	t.Run("no session named", func(t *testing.T) {
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			if n == 0 {
				return version("opencode v2.6.3")
			}
			code := 1
			return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed}
		})
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason == "" {
			t.Fatal("accepted")
		}
		if r := s.Send(t.Context(), Message{Text: "y"}); r.Reason != ReasonSessionLost {
			t.Fatal(r.Reason)
		}
	})
	t.Run("another session", func(t *testing.T) {
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			switch n {
			case 0:
				return version("opencode v2.6.3")
			case 1:
				return successful(sessionEvents("ses_1", "a"))
			}
			return successful(sessionEvents("ses_2", "b"))
		})
		s.Send(t.Context(), Message{Text: "x"})
		if r := s.Send(t.Context(), Message{Text: "y"}); r.Reason != invalidAnswer || r.Text != "" {
			t.Fatal(r)
		}
		if r := s.Send(t.Context(), Message{Text: "z"}); r.Reason != ReasonSessionLost {
			t.Fatal(r.Reason)
		}
	})
	t.Run("empty answer", func(t *testing.T) {
		s := open(t, keyConfig(t), func(n int, _ executor.Spec) executor.Result {
			if n == 0 {
				return version("opencode v2.6.3")
			}
			return successful(sessionEvents("ses_1", "  \n"))
		})
		if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != ReasonAnswerEmpty || s.ID() != "ses_1" {
			t.Fatal(r.Reason)
		}
	})
	t.Run("time limit keeps the session", func(t *testing.T) {
		var timeouts []time.Duration
		s := open(t, keyConfig(t), func(n int, spec executor.Spec) executor.Result {
			switch n {
			case 0:
				return version("opencode v2.6.3")
			case 1:
				return successful(sessionEvents("ses_1", "a"))
			case 2:
				timeouts = append(timeouts, spec.Timeout)
				return executor.Result{Status: executor.StatusTimedOut, Cleanup: executor.CleanupConfirmed}
			}
			if i := slices.Index(spec.Args, "--session"); i < 0 || spec.Args[i+1] != "ses_1" {
				t.Fatalf("follow-up %v", spec.Args)
			}
			return successful(sessionEvents("ses_1", "after"))
		})
		s.Send(t.Context(), Message{Text: "x"})
		if r := s.Send(t.Context(), Message{Text: "y", Timeout: 40 * time.Minute}); r.Reason != "model_timeout" {
			t.Fatal(r.Reason)
		}
		if r := s.Send(t.Context(), Message{Text: "z"}); r.Reason != "" || r.Text != "after" {
			t.Fatal(r)
		}
		if !reflect.DeepEqual(timeouts, []time.Duration{40 * time.Minute}) {
			t.Fatalf("time limits %v", timeouts)
		}
	})
	t.Run("roles and limits", func(t *testing.T) {
		cfg := keyConfig(t)
		if _, err := cfg.OpenSession(nil, t.TempDir(), strings.Repeat("0", 64), "verify", nil); err == nil {
			t.Fatal("a review role opened a session")
		}
		if _, err := cfg.OpenSession(nil, "relative", strings.Repeat("0", 64), "session", nil); err == nil {
			t.Fatal("a relative scratch opened a session")
		}
		q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "session", Input: json.RawMessage(`{}`)}
		if r := cfg.Review(t.Context(), runnerFunc(func(context.Context, executor.Spec) executor.Result {
			t.Fatal("ran")
			return executor.Result{}
		}), q); r.Reason != "invalid_review_role" {
			t.Fatal(r.Reason)
		}
		s := open(t, cfg, func(int, executor.Spec) executor.Result { t.Fatal("ran"); return executor.Result{} })
		for _, m := range []Message{{Text: "x", Timeout: MaxSessionMessageTimeout + time.Second}, {Text: ""}} {
			if r := s.Send(t.Context(), m); r.Reason != "invalid_review_input" {
				t.Fatal(r.Reason)
			}
		}
	})
}

// TC-1528: a session of the service account's own OpenCode keeps its store
// where that login keeps every call's: no data home is set.
func TestSessionWithSharedLoginSetsNoDataHome(t *testing.T) {
	home := t.TempDir()
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "acct/m", Login: executor.LoginHome, AccountHome: home, Timeout: time.Minute}
	s, err := cfg.OpenSession(nil, t.TempDir(), strings.Repeat("0", 64), "session", nil)
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	s.runner = runnerFunc(func(_ context.Context, spec executor.Spec) executor.Result {
		if reflect.DeepEqual(spec.Args, []string{"--version"}) {
			return successful("opencode v2.6.3\n")
		}
		ran = true
		if spec.OpenCodeShare == nil || spec.OpenCodeDataHome != "" || !slices.Contains(spec.Args, "--agent") {
			t.Fatalf("share %+v, data home %q, args %v", spec.OpenCodeShare, spec.OpenCodeDataHome, spec.Args)
		}
		return successful(sessionEvents("ses_1", "a"))
	})
	if r := s.Send(t.Context(), Message{Text: "x"}); r.Reason != "" || !ran {
		t.Fatalf("%+v", r)
	}
}

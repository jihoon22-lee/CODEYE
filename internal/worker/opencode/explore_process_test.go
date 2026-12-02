//go:build linux

package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// toolCall posts one tool call to an endpoint from a goroutine (no t).
func toolCall(ep *executor.ToolEndpoint, name string, args any) error {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// A model that calls on past the budget's grace has its call cancelled the
// way a timeout is: the real executor ends the whole process tree (a shell
// and the child it started) and confirms the cleanup before the reply.
func TestBudgetCancelCleansUpTheProcessTree(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process tree check uses Linux signals")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true,
		ExploreBudget: explore.Budget{ToolCalls: 1, Grace: 1}}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
	pidFile := filepath.Join(t.TempDir(), "pid")
	real := &executor.Executor{}
	run := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
		if len(s.Args) == 1 {
			return successful(Version + "\n")
		}
		ep := s.OpenCodeTools
		go func() {
			for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(pidFile); err == nil {
					break
				}
			}
			for range 4 {
				if toolCall(ep, "codeye_read_source", map[string]any{"path": "a.go", "start_line": 1, "end_line": 1}) != nil {
					return
				}
			}
		}()
		s.Executable, s.Args = sh, []string{"-c", `sleep 120 & echo $! > "$1"; wait`, "sh", pidFile}
		return real.Run(ctx, s)
	})
	start := time.Now()
	reply := cfg.Review(t.Context(), run, q)
	if reply.Reason != ReasonExplorationBudget || reply.Cleanup != executor.CleanupConfirmed || time.Since(start) > 60*time.Second {
		t.Fatalf("reply %s cleanup %s after %s", reply.Reason, reply.Cleanup, time.Since(start))
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the child %d outlived the cancelled call: %v", pid, err)
	}
}

// The tool endpoint's bearer token reaches OpenCode only inside its managed
// profile: never in argv, the prompt or the reply, and the executor masks
// it in what it records even when the process prints its environment.
func TestToolTokenOnlyInTheProfile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses env(1)")
	}
	envExe, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env")
	}
	dir := t.TempDir()
	cred := writeCredential(t, dir, `{"schema_version":"0.1","provider":"openai","api_key":"sk-one","base_url":"http://127.0.0.1:9/v1"}`, 0o600)
	cfg := Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "openai/gpt-6.2-sol", CredentialFile: cred, Timeout: time.Minute, Explore: true}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
	var token string
	var res executor.Result
	run := runnerFunc(func(ctx context.Context, s executor.Spec) executor.Result {
		if len(s.Args) == 1 {
			return successful(Version + "\n")
		}
		token = s.OpenCodeTools.Token
		for _, a := range s.Args {
			if strings.Contains(a, token) {
				t.Errorf("token in argv %q", a)
			}
		}
		if strings.Contains(string(s.Stdin), token) || strings.Contains(fmt.Sprint(s.Env), token) {
			t.Error("token in the prompt or the call's own environment")
		}
		s.Executable, s.Args = envExe, nil
		res = (&executor.Executor{}).Run(ctx, s)
		return res
	})
	reply := cfg.Review(t.Context(), run, q)
	if token == "" {
		t.Fatal("no endpoint")
	}
	meta, _ := json.Marshal(res)
	if bytes.Contains(meta, []byte(token)) || bytes.Contains(res.Stdout.Data, []byte(token)) || bytes.Contains(res.Stderr.Data, []byte(token)) ||
		strings.Contains(fmt.Sprintf("%+v", reply), token) {
		t.Fatal("token leaked into the result or the reply")
	}
	masked := 0
	for line := range strings.Lines(string(res.Stdout.Data)) {
		if strings.Contains(line, "[REDACTED]") {
			masked++
			if !strings.HasPrefix(line, "OPENCODE_CONFIG_CONTENT=") {
				t.Fatalf("token outside the profile: %s", line)
			}
		}
	}
	if masked != 1 {
		t.Fatalf("profile lines masked: %d", masked)
	}
}

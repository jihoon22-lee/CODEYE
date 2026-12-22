package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The tool endpoint's bearer token reaches OpenCode only inside its managed
// profile: never in argv, the message or the reply, and the executor masks
// it in what it records even when the process prints its environment.
func TestToolTokenOnlyInTheProfile(t *testing.T) {
	envExe, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env")
	}
	server := &fakeServer{listed: true}
	token := server.Endpoint().Token
	var res executor.Result
	runner := released(testRelease, func(ctx context.Context, s executor.Spec) executor.Result {
		for _, a := range s.Args {
			if strings.Contains(a, token) {
				t.Errorf("token in argv %q", a)
			}
		}
		if strings.Contains(string(s.Stdin), token) || strings.Contains(fmt.Sprint(s.Env), token) {
			t.Error("token in the message or the process's own environment")
		}
		s.Executable, s.Args = envExe, nil
		res = (&executor.Executor{}).Run(ctx, s)
		return res
	})
	reply := stepSession(t, keyConfig(t), t.TempDir(), runner).Send(t.Context(), Message{Text: "x", Server: server, ServerBytes: 1, Timeout: time.Minute})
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

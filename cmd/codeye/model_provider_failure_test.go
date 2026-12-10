package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// deadProviderOpenCode writes an executable that answers --version as
// OpenCode 2.4.5 and every run as OpenCode does when the provider's front
// answers HTTP 530: retry notices 31 s apart on its clock, then silence (it
// sleeps on).
func deadProviderOpenCode(t *testing.T, dir string) string {
	t.Helper()
	exe := filepath.Join(dir, "opencode")
	notice := func(attempt int) string {
		// OpenCode's clock: the second notice 31 s after the first.
		stamp := time.Now().Add(time.Duration(attempt-2) * 31 * time.Second)
		line, _ := json.Marshal(map[string]any{"type": "retry", "timestamp": stamp.UnixMilli(), "sessionID": "s", "messageID": "m", "attempt": attempt, "nextRetryAt": stamp.Add(2 * time.Second).UnixMilli(),
			"error": map[string]any{"type": "provider.internal", "message": "Provider request failed with HTTP 530 (POST http://127.0.0.1:9/v1/chat/completions)", "status": 530,
				"response": map[string]any{"body": "error code: 1033"}}})
		return string(line)
	}
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'opencode v2.4.5'; exit 0; fi\n" +
		"echo '{\"type\":\"step_start\",\"sessionID\":\"s\",\"part\":{\"type\":\"step-start\",\"sessionID\":\"s\",\"messageID\":\"m\"}}'\n" +
		"echo '" + notice(2) + "'\necho '" + notice(3) + "'\nexec sleep 600\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// codeye model probe against a provider that keeps failing answers in
// seconds with the provider's status and error type, in its JSON and text,
// instead of waiting out the call's limit (A136); the URL and body stay out.
func TestModelProbeShowsTheProviderAnswerQuickly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell script stands in for OpenCode")
	}
	if _, present := opencode.SystemConfig(2); present {
		t.Skip("a system-wide OpenCode configuration is present: OpenCode 2.x calls are not made")
	}
	dir := t.TempDir()
	args := []string{"probe", "--executable", deadProviderOpenCode(t, dir), "--model", "local/Local LLM", "--opencode-config-file", nativeProbeFile(t, dir, "@ai-sdk/openai-compatible"), "--timeout", "10m", "--json"}
	var out, errb bytes.Buffer
	begin := time.Now()
	code := modelCommand(context.Background(), args, &out, &errb)
	if elapsed := time.Since(begin); elapsed > time.Minute {
		t.Fatalf("the probe took %s", elapsed)
	}
	var r modelProbeResult
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("%v\n%s%s", err, out.String(), errb.String())
	}
	if code != 1 || r.Verified || r.Stage != probeStageRequest || r.Reason != "model_unavailable" || r.ProviderStatus != 530 || r.ProviderError != "provider.internal" || r.Cleanup != "confirmed" {
		t.Fatalf("%d %+v", code, r)
	}
	text := r.text()
	if !strings.Contains(text, "FAILED at request: model_unavailable (the model provider answered HTTP 530, provider.internal) - ") {
		t.Fatalf("text: %s", text)
	}
	for _, leak := range []string{"127.0.0.1:9", "1033", "fixture-secret"} {
		if strings.Contains(out.String()+text+errb.String(), leak) {
			t.Fatalf("%q reached the output", leak)
		}
	}
}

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

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// testedOpenCode is the OpenCode release the scripts of these tests answer.
const testedOpenCode = "2.4.5"

// authFailedEvent is OpenCode's line for a provider that rejects the key.
const authFailedEvent = `{"type":"error","sessionID":"s","error":{"name":"APIError","data":{"statusCode":401}}}`

// writeOpenCodeScript writes a shell script that stands in for OpenCode: it
// answers --version with release and does run for every message.
func writeOpenCodeScript(t *testing.T, exe, release, run string) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("shell script stands in for OpenCode")
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'opencode v"+release+"'; exit 0; fi\n"+run+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// answeringOpenCode answers every message with text, whatever it was asked:
// it never lists or calls a platform tool.
func answeringOpenCode(t *testing.T, dir, release, text string) string {
	t.Helper()
	var run strings.Builder
	for _, part := range []map[string]any{{"type": "step_start"}, {"type": "text", "text": text}, {"type": "step_finish", "reason": "stop", "tokens": map[string]int{"input": 1, "output": 1}}} {
		part["sessionID"], part["messageID"] = "s", "m"
		line, err := json.Marshal(map[string]any{"type": part["type"], "sessionID": "s", "part": part})
		if err != nil {
			t.Fatal(err)
		}
		run.WriteString("echo '" + string(line) + "'\n")
	}
	return writeOpenCodeScript(t, filepath.Join(dir, "opencode"), release, run.String())
}

func nativeProbeFile(t *testing.T, dir, pkg string) string {
	t.Helper()
	path := filepath.Join(dir, "opencode.json")
	file := `{"model":"local/Local LLM","provider":{"local":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func skipWithSystemConfig(t *testing.T) {
	t.Helper()
	if _, present := opencode.SystemConfig(2); present {
		t.Skip("a system-wide OpenCode configuration is present: OpenCode 2.x calls are not made")
	}
}

// probeJSON runs codeye model probe and returns its exit status, text form
// and result.
func probeJSON(t *testing.T, args ...string) (int, string, modelProbeResult) {
	t.Helper()
	var out, errb bytes.Buffer
	code := modelCommand(context.Background(), append([]string{"probe", "--timeout", "30s", "--json"}, args...), &out, &errb)
	var r modelProbeResult
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("%v\n%s%s", err, out.String(), errb.String())
	}
	text := r.text()
	for _, secret := range []string{"fixture-secret", "sk-probe-key"} {
		if strings.Contains(out.String()+text+errb.String(), secret) {
			t.Fatal("the key reached the output")
		}
	}
	return code, text + errb.String(), r
}

// The probe is one message of a conversation, as an analysis stage holds it:
// the last number of the answer decides, a release that cannot hold
// conversations fails with that reason, and a model reached with a key is
// not asked to use a tool.
func TestModelProbeAsksInAConversation(t *testing.T) {
	skipWithSystemConfig(t)
	dir := t.TempDir()
	cred := filepath.Join(dir, "model.json")
	if err := os.WriteFile(cred, []byte(`{"schema_version":"0.1","provider":"openai","api_key":"sk-probe-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := func(release, answer string) (int, string, modelProbeResult) {
		return probeJSON(t, "--executable", answeringOpenCode(t, dir, release, answer), "--model", "openai/gpt-6.2-sol", "--credential-file", cred)
	}
	for _, answer := range []string{"5", "2 + 3 = 5."} {
		if code, text, r := probe(testedOpenCode, answer); code != 0 || !r.Verified || !r.VersionTested || r.ToolCheck != nil || !strings.Contains(text, "model probe: OK") || strings.Contains(text, "tools") {
			t.Fatalf("answer %q: %d %+v\n%s", answer, code, r, text)
		}
	}
	for _, release := range []string{"2.6.7", "2.99.0"} {
		code, text, r := probe(release, "5")
		tested := release == "2.6.7"
		if code != 0 || !r.Verified || r.VersionTested != tested || strings.Contains(text, "not a tested release") == tested {
			t.Fatalf("release %s: %d %+v\n%s", release, code, r, text)
		}
	}
	if code, text, r := probe(testedOpenCode, "I cannot say."); code != 1 || r.Verified || r.Stage != probeStageOutput || r.Reason != "model_output_invalid" || !strings.Contains(text, "FAILED at output") {
		t.Fatalf("wrong answer: %d %+v\n%s", code, r, text)
	}
	if code, text, r := probe("1.20.0", "5"); code != 1 || r.Verified || r.Stage != probeStageOpenCode || r.Reason != opencode.ReasonSessionUnsupported || !strings.Contains(text, "OpenCode 1.20.0 (not a tested release: ") || !strings.Contains(text, "2.x") {
		t.Fatalf("1.x: %d %+v\n%s", code, r, text)
	}
}

// TC-1883: a login option names a connection as --credential-file does, so
// without --executable and --model it is refused. The service's own model,
// which answers here, is not probed in its place.
func TestModelProbeLoginOptionsNeedTheirConnection(t *testing.T) {
	skipWithSystemConfig(t)
	dir := t.TempDir()
	exe := answeringOpenCode(t, dir, testedOpenCode, "5")
	cred, config := filepath.Join(dir, "model.json"), filepath.Join(dir, "codeye", "config.json")
	service, err := json.Marshal(map[string]any{"schema_version": "0.1", "state_dir": filepath.Join(dir, "state"),
		"agent": map[string]any{"model": map[string]any{"opencode": exe, "credential_file": cred, "name": "openai/gpt-6.2-sol"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{cred: `{"schema_version":"0.1","provider":"openai","api_key":"sk-probe-key"}`, config: string(service)} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: dir} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })
	probe := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := modelCommand(context.Background(), append([]string{"probe", "--timeout", "30s"}, args...), &out, &errb)
		return code, out.String() + errb.String()
	}
	if code, text := probe(); code != 0 || !strings.Contains(text, "model probe: OK") {
		t.Fatalf("the service configuration: %d\n%s", code, text)
	}
	for _, args := range [][]string{
		{"--opencode-login", "home"}, {"--opencode-login", "store"}, {"--opencode-data-dir", dir}, {"--opencode-login", "store", "--opencode-data-dir", dir},
		{"--opencode-login", "home", "--executable", exe}, {"--opencode-login", "home", "--model", "openai/gpt-6.2-sol"},
		{"--opencode-login", "home", "--config", config},
	} {
		if code, text := probe(args...); code != 2 || !strings.Contains(text, "needs both --executable and --model") || strings.Contains(text, "model probe: OK") {
			t.Errorf("%v: %d\n%s", args, code, text)
		}
	}
}

// A model of an OpenCode configuration file is also asked to read a file
// with the platform's tool. What that finds is printed and changes neither
// Verified nor the exit status.
func TestModelProbeChecksToolsOfAConfigurationFileModel(t *testing.T) {
	skipWithSystemConfig(t)
	dir := t.TempDir()
	probe := func(pkg string) (int, string, modelProbeResult) {
		return probeJSON(t, "--executable", answeringOpenCode(t, dir, testedOpenCode, "5"), "--model", "local/Local LLM", "--opencode-config-file", nativeProbeFile(t, dir, pkg))
	}
	// The model is never offered the tools.
	code, text, r := probe("@ai-sdk/openai-compatible")
	if code != 0 || !r.Verified || r.ToolCheck == nil || r.ToolCheck.Status != toolCheckFailed || r.ToolCheck.Reason != opencode.ReasonExplorationUnavailable ||
		!strings.Contains(text, "tools FAILED: exploration_unavailable") {
		t.Fatalf("no tools offered: %d %+v\n%s", code, r.ToolCheck, text)
	}
	// A provider package whose tool calls were not verified is named
	// without a second message.
	code, text, r = probe("@ai-sdk/xai")
	if r.Verified && (code != 0 || r.ToolCheck == nil || r.ToolCheck.Status != toolCheckUnsupported || r.ToolCheck.Reason != opencode.ReasonToolsNotVerified || !strings.Contains(text, "tools NOT AVAILABLE (model_tools_not_verified)")) {
		t.Fatalf("unverified package: %d %+v\n%s", code, r.ToolCheck, text)
	}
}

// The text of each outcome of the tool check says what follows for the
// stages a model does.
func TestModelProbeTextOfTheToolCheck(t *testing.T) {
	base := modelProbeResult{Provider: "local", Model: "local/Local LLM", Version: testedOpenCode, VersionTested: true, Verified: true}
	for status, want := range map[string]string{
		toolCheckVerified:    "tools OK - the model read a file with the platform's tool (2 tool calls)",
		toolCheckNoCall:      "tools NOT CONFIRMED - the model answered without calling the platform's tool",
		toolCheckUnsupported: "tools NOT AVAILABLE (model_unavailable) - a rule",
		toolCheckFailed:      "tools FAILED: model_unavailable - OpenCode or the provider failed",
		toolCheckNotChecked:  "tools NOT CHECKED - the check did not finish (model_unavailable)",
	} {
		r := base
		r.ToolCheck = &modelToolCheck{Status: status, Reason: "model_unavailable", Rule: "a rule", ToolCalls: 2}
		if got := r.text(); !strings.Contains(got, want) {
			t.Errorf("%q: %s", status, got)
		}
	}
	if got := base.text(); strings.Contains(got, "tools") {
		t.Errorf("no check: %s", got)
	}
	r := base
	r.Verified, r.Reason, r.Stage = false, "model_unavailable", probeStageRequest
	r.ToolCheck = &modelToolCheck{Status: toolCheckVerified}
	if strings.Contains(r.text(), "tools OK") {
		t.Fatal("the tool check is shown for a failed probe")
	}
	// The configured effort is shown, as every conversation sends it.
	base.Effort = "medium"
	if got := base.text(); !strings.Contains(got, "model settings: effort medium\n") {
		t.Errorf("effort: %s", got)
	}
}

// A tool check the caller's deadline cuts off is reported as not checked and
// does not count as a conclusive check; it never vanishes from the result.
func TestModelProbeToolCheckCutOffIsReported(t *testing.T) {
	skipWithSystemConfig(t)
	dir := t.TempDir()
	cfg := opencode.Config{Executable: answeringOpenCode(t, dir, testedOpenCode, "5"), Model: "local/Local LLM", ConfigFile: nativeProbeFile(t, dir, "@ai-sdk/openai-compatible"), Timeout: opencode.DefaultTimeout}
	if !cfg.ProbesTools() {
		t.Fatal("the tools of the configuration are not probed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := modelProbeResult{Verified: true, Version: testedOpenCode}
	probeTools(ctx, cfg, &r)
	if r.ToolCheck == nil || r.ToolCheck.Status != toolCheckNotChecked || r.toolsChecked() || !r.Verified {
		t.Fatalf("%+v", r.ToolCheck)
	}
	if text := r.text(); !strings.Contains(text, "tools NOT CHECKED") {
		t.Fatal(text)
	}
	if !(modelProbeResult{}).toolsChecked() {
		t.Fatal("nothing to check counts as not checked")
	}
}

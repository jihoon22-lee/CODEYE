package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// packageConfig is a Config for the model of an OpenCode configuration file
// whose provider has the given package.
func packageConfig(t *testing.T, pkg string) Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	file := `{"model":"local/Local LLM","provider":{"local":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{Executable: filepath.Join(dir, "opencode"), Model: "local/Local LLM", ConfigFile: path, NativeHome: dir, Timeout: time.Minute}
}

// A model of an OpenCode configuration file is offered tools when its
// provider's package is one whose tool calls were verified. With another
// package a message with tools ends before any process starts, and the rule
// names the package and the verified ones; an unreadable file has its own
// reason.
func TestConfigurationFileModelToolSessions(t *testing.T) {
	for _, pkg := range executor.NativeToolPackages {
		if reason, rule := packageConfig(t, pkg).ToolSessions("2.4.5"); reason != "" {
			t.Errorf("%s: %s (%s)", pkg, reason, rule)
		}
	}
	unverified := packageConfig(t, "@ai-sdk/google")
	reason, rule := unverified.ToolSessions("2.4.5")
	if reason != ReasonToolsNotVerified || !strings.Contains(rule, "@ai-sdk/google") || !strings.Contains(rule, "were not verified") || !strings.Contains(rule, "@ai-sdk/openai-compatible") {
		t.Fatalf("an unverified package: %s (%s)", reason, rule)
	}
	missing := packageConfig(t, "@ai-sdk/openai-compatible")
	missing.ConfigFile = filepath.Join(t.TempDir(), "absent.json")
	if reason, _ := missing.ToolSessions("2.4.5"); reason != ReasonConfigurationUnusable {
		t.Fatalf("unreadable file: %q", reason)
	}
	for want, cfg := range map[string]Config{ReasonToolsNotVerified: unverified, ReasonConfigurationUnusable: missing} {
		var seen executor.Spec
		r := stepSession(t, cfg, t.TempDir(), captureRun(&seen)).Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1})
		if r.Reason != want || seen.Args != nil || r.Cleanup != executor.CleanupNotStarted {
			t.Fatalf("%s: %+v, ran %v", want, r, seen.Args)
		}
	}
	// A verified package's message carries the caller's endpoint, and the
	// profile declares tool calls.
	cfg := packageConfig(t, "@ai-sdk/openai-compatible")
	var seen executor.Spec
	if r := stepSession(t, cfg, t.TempDir(), captureRun(&seen)).Send(t.Context(), Message{Text: "x", Server: &fakeServer{listed: true}, ServerBytes: 1}); r.Reason != "" {
		t.Fatalf("%+v", r)
	}
	profile := executor.ManagedProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout, seen.OpenCodeTools)
	if !strings.Contains(profile, `"tool_call":true`) || strings.Count(profile, `"mcp":`) != 1 || !strings.Contains(profile, "fixture-secret") {
		t.Fatalf("profile %s", profile)
	}
}

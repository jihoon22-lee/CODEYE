package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// TC-1809: whether a stage's conversation can use the platform's tools
// follows the release of the service's kept copy of OpenCode, the executable
// the calls run, not that of the configured one; a release that is not the
// copy's is read once per worker.
func TestToolsFollowTheKeptCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	instance.CopyLauncherScripts = true
	t.Cleanup(func() { instance.CopyLauncherScripts = false })
	base := t.TempDir()
	state, service := filepath.Join(base, "state"), filepath.Join(base, "service.json")
	source := filepath.Join(base, "bin", "opencode")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.4.5'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(base, "opencode.json")
	body := `{"$schema":"https://opencode.ai/config.json","lsp":true,"mcp":{},"providers":{"local":{"name":"Local AI","package":"@ai-sdk/openai-compatible",` +
		`"settings":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"placeholder"},"compatibility":{"streamUsage":true},` +
		`"models":{"Local LLM":{"name":"Local LLM","limit":{"context":131072,"output":16384}}}}}}`
	if err := os.WriteFile(native, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"schema_version":"0.1","state_dir":%q,"database":{"mode":"external"},"agent":{"model":{"config_file":%q,"name":"local/Local LLM","opencode":%q}}}`, state, native, source)
	if err := os.WriteFile(service, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	rec, err := instance.TakeOpenCodeCopy(t.Context(), instance.Layout{Root: state}, source)
	if err != nil || rec.Version != "2.4.5" {
		t.Fatalf("copy %+v: %v", rec, err)
	}
	// The configured executable answers another release.
	saved := readOpenCodeVersions
	t.Cleanup(func() { readOpenCodeVersions = saved })
	reads := 0
	readOpenCodeVersions = func(_ context.Context, paths []string) []instance.FoundOpenCode {
		reads++
		return []instance.FoundOpenCode{{Path: paths[0], Version: "1.19.6"}}
	}
	worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{Home: filepath.Join(base, "home")})}
	scratch := filepath.Join(base, "attempt")
	worker.prepareAttempt(scratch)
	if got := worker.checked(scratch); got.Executable != rec.Path || got.CopyUnused {
		t.Fatalf("the copy does not run: %+v", got)
	}
	if reason, rule := worker.ToolSessions(scratch); reason != "" || worker.version != "2.4.5" || reads != 0 {
		t.Fatalf("on the kept 2.4.5 copy: %s (%s), release %q, %d reads", reason, rule, worker.version, reads)
	}
	// Without the copy the configured executable's release counts.
	if err := os.Remove(rec.Path); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"next", "last"} {
		attempt := filepath.Join(base, name)
		worker.prepareAttempt(attempt)
		if reason, _ := worker.ToolSessions(attempt); reason != opencode.ReasonToolsUnsupported || reads != 1 {
			t.Fatalf("on the configured 1.19.6: %q, %d reads", reason, reads)
		}
	}
}

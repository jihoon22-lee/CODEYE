package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The node facts of an attempt (A97): per-worker values do not count, tool
// versions and identities, the effective model settings and the worker
// build do, and no credential is read into them.
func TestAttemptEnvironmentFacts(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "staticcheck")
	if err := os.WriteFile(tool, []byte("v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	cred := filepath.Join(dir, "credential")
	if err := os.WriteFile(cred, []byte("secret-model-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(workerID string, versions map[string]string, cfg opencode.Config) string {
		t.Helper()
		model := &instanceModelCaller{static: cfg}
		paths := &workerRuntimePaths{caller: model}
		h := &workerproto.Hello{WorkerID: workerID, ScratchRoot: filepath.Join(dir, workerID), DataRoot: filepath.Join(dir, "data", workerID),
			AnalyzerTools: map[string]string{"staticcheck": tool}}
		paths.setFacts(h, versions, []string{"ruff:not_configured"})
		scratch := filepath.Join(dir, "scratch-"+workerID)
		model.prepareAttempt(scratch)
		doc, err := paths.attemptEnvironment(scratch)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	cfg := opencode.Config{Model: "anthropic/claude-sonnet-5-5", Effort: "high", CredentialFile: cred}
	v1 := map[string]string{"staticcheck": "2026.1"}
	base := env("w1", v1, cfg)
	if strings.Contains(base, "secret-model-key") || !strings.Contains(base, `"credential_present":true`) {
		t.Fatalf("credential: %s", base)
	}
	if got := env("w2", v1, cfg); got != base {
		t.Fatalf("per-worker values counted:\n%s\n%s", base, got)
	}
	if got := env("w1", map[string]string{"staticcheck": "2026.2"}, cfg); got == base {
		t.Fatal("a new tool version is a new environment")
	}
	other := cfg
	other.Effort = "medium"
	if got := env("w1", v1, other); got == base {
		t.Fatal("a new model effort is a new environment")
	}
	if err := os.WriteFile(tool, []byte("v2 binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := env("w1", v1, cfg); got == base {
		t.Fatal("a replaced tool file is a new environment")
	}
	if (&workerRuntimePaths{}).facts != nil {
		t.Fatal("unexpected facts")
	}
	if _, err := (&workerRuntimePaths{}).attemptEnvironment(dir); err == nil {
		t.Fatal("no handlers built: no facts")
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
)

// TC-572: the build cache flags reach the agent's configuration: on by
// default with the agent's limit, off with --go-build-cache=false, and the
// given limit.
func TestAgentGoBuildCacheFlags(t *testing.T) {
	var got []agent.Config
	defer func(f func(agent.Config) (*agent.Agent, error)) { newAgent = f }(newAgent)
	newAgent = func(cfg agent.Config) (*agent.Agent, error) {
		got = append(got, cfg)
		return nil, errors.New("not started")
	}
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte(strings.Repeat("t", 43)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := []string{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--enroll-token-file", token}
	for _, extra := range [][]string{nil, {"--go-build-cache=false"}, {"--go-build-cache-max-bytes", "12345"}} {
		runNode(context.Background(), append(append([]string{}, base...), extra...), &bytes.Buffer{}, &bytes.Buffer{})
	}
	if len(got) != 3 {
		t.Fatalf("agent built %d times", len(got))
	}
	if !got[0].GoBuildCache || got[0].GoBuildCacheMaxBytes != 0 || got[1].GoBuildCache || !got[2].GoBuildCache || got[2].GoBuildCacheMaxBytes != 12345 {
		t.Fatalf("configurations %v/%d %v %v/%d", got[0].GoBuildCache, got[0].GoBuildCacheMaxBytes, got[1].GoBuildCache, got[2].GoBuildCache, got[2].GoBuildCacheMaxBytes)
	}
}

func TestRunNodeDispatchAndUsage(t *testing.T) {
	ctx := context.Background()
	if _, ok := runNode(ctx, []string{"doctor"}, &bytes.Buffer{}, &bytes.Buffer{}); ok {
		t.Fatal("doctor must not be a node command")
	}
	cases := [][]string{
		{"agent"},
		{"agent", "--controller", "http://127.0.0.1:1"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--source-root", "not-a-mapping"},
		{"agent", "--controller", "http://example.com", "--state-dir", t.TempDir()},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--workers", "17"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--git", "git"},
		{"worker", "--anything"},
		// --autoscale excludes an explicit --workers; --max-workers needs --autoscale and 1..16.
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--autoscale", "--workers", "1"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--max-workers", "2"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--autoscale", "--max-workers", "17"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--autoscale", "--max-workers", "0"},
		// The call ceiling is 15..2013: never below the whole-run roles' worst case.
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--review-max-calls", "14"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--review-max-calls", "2014"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--review-max-calls", "0"},
		// The review pairs run 1..16 at once.
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--review-parallel", "0"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--review-parallel", "17"},
		// An attempt's analyzer slots are 1..64 (0, the default, derives them).
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--analyzer-slots", "-1"},
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--analyzer-slots", "65"},
		// TC-572: the Go build cache limit is not negative.
		{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--go-build-cache-max-bytes", "-1"},
	}
	for _, args := range cases {
		var stderr bytes.Buffer
		code, ok := runNode(ctx, args, &bytes.Buffer{}, &stderr)
		if !ok || code != 2 {
			t.Errorf("%v: code %d ok %v (%s)", args, code, ok, stderr.String())
		}
	}
	// A secret-looking rejected flag value is never echoed.
	var stderr bytes.Buffer
	runNode(ctx, []string{"agent", "--bogus=hunter2-SECRET"}, &bytes.Buffer{}, &stderr)
	if strings.Contains(stderr.String(), "hunter2") {
		t.Fatal("rejected argument echoed")
	}
}

func TestAgentWithoutEnrollmentTokenExitsUsage(t *testing.T) {
	var stderr bytes.Buffer
	code, _ := runNode(context.Background(), []string{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir()}, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "enroll-token-file") {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
}

func TestAutoscalePreservesModelSourcePolicy(t *testing.T) {
	root := "12345678-1234-4234-8234-123456789abc"
	args := []string{"agent", "--controller", "http://127.0.0.1:1", "--state-dir", t.TempDir(), "--autoscale",
		"--model-source-root", root, "--opencode", filepath.Join(t.TempDir(), "opencode"), "--model", "test/sample"}
	var stderr bytes.Buffer
	code, _ := runNode(context.Background(), args, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "model source root must have a local source mapping") {
		t.Fatalf("unconfigured model-source-root: %d %s", code, stderr.String())
	}
	args = append(args, "--source-root", root+"="+t.TempDir())
	stderr.Reset()
	code, _ = runNode(context.Background(), args, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "enroll-token-file") {
		t.Fatalf("approved model-source-root: %d %s", code, stderr.String())
	}
}

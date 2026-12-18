package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1544: the review path reaches the attempt's caller from the agent's
// flag (the hello) and from the service configuration; excerpt, the
// default, adds no flag, no hello field and no configuration JSON; auto
// reads the executable's release once, outside the plan, and the copy's
// recorded release when the copy runs.
func TestReviewPathReachesTheCaller(t *testing.T) {
	dir := t.TempDir()
	saved := readOpenCodeVersions
	t.Cleanup(func() { readOpenCodeVersions = saved })
	probes := 0
	readOpenCodeVersions = func(_ context.Context, paths []string) []instance.FoundOpenCode {
		probes++
		return []instance.FoundOpenCode{{Path: paths[0], Version: "2.4.5"}}
	}
	key := filepath.Join(dir, "key.json")
	if err := os.WriteFile(key, []byte(`{"schema_version":"0.1","provider":"openai","api_key":"`+"fake-key-"+"0123456789"+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	base := &workerproto.Hello{ModelExecutable: filepath.Join(dir, "opencode"), ModelName: "openai/gpt-x", ModelCredentialFile: key}
	if workerModel(base).ReviewPath != "" || checkHelloOptions(base) != nil {
		t.Fatal("the default hello")
	}
	for _, bad := range []string{"excerpt", "both"} {
		h := *base
		h.ModelReviewPath = bad
		if checkHelloOptions(&h) == nil {
			t.Fatalf("hello review path %q accepted", bad)
		}
	}
	h := *base
	h.ModelReviewPath = opencode.ReviewPathAuto
	caller := &instanceModelCaller{static: workerModel(&h)}
	caller.prepareAttempt(filepath.Join(dir, "a1"))
	if got := caller.ReviewPath(filepath.Join(dir, "a1")); !got.Direct() || got.Reason != opencode.PathToolsVerified {
		t.Fatalf("auto on 2.4.5: %+v", got)
	}
	// The recheck's sessions open on the same caller (role recheck); an
	// unknown role is refused.
	if err := os.MkdirAll(filepath.Join(dir, "a1"), 0o700); err != nil {
		t.Fatal(err)
	}
	for role, ok := range map[string]bool{opencode.SessionRoleReview: true, opencode.SessionRoleRecheck: true, "investigate": false} {
		s, err := caller.OpenReviewSession(&executor.Executor{}, filepath.Join(dir, "a1"), strings.Repeat("0", 64), role, nil)
		if (err == nil) != ok {
			t.Fatalf("role %s: %v", role, err)
		}
		if err == nil {
			s.Close()
		}
	}
	caller.prepareAttempt(filepath.Join(dir, "a2"))
	if probes != 1 {
		t.Fatalf("the release was read %d times", probes)
	}
	if got := caller.ReviewPath(filepath.Join(dir, "unprepared")); got.Direct() {
		t.Fatal("an attempt the caller did not prepare runs the direct path")
	}
	// The service configuration.
	state, service := filepath.Join(dir, "state"), filepath.Join(dir, "service.json")
	write := func(extra string) {
		t.Helper()
		body := fmt.Sprintf(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"opencode":%q,"name":"codeye-gateway/claude-sonnet-5-5","relay_file":%q%s}}}`,
			filepath.Join(dir, "opencode"), filepath.Join(dir, "relay.json"), extra)
		if err := os.WriteFile(service, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sh := &workerproto.Hello{ModelSettings: localModelSettings(service, state, instance.ModelEnv{})}
	svc := &instanceModelCaller{settings: sh.ModelSettings}
	write(`,"review_path":"direct"`)
	svc.prepareAttempt(filepath.Join(dir, "s1"))
	if got := svc.ReviewPath(filepath.Join(dir, "s1")); !got.Direct() || got.Setting != opencode.ReviewPathDirect {
		t.Fatalf("service direct: %+v", got)
	}
	write(`,"review_path":"excerpt"`)
	svc.prepareAttempt(filepath.Join(dir, "s2"))
	if got := svc.ReviewPath(filepath.Join(dir, "s2")); got.Direct() {
		t.Fatalf("service excerpt: %+v", got)
	}
	write(`,"review_path":"sideways"`)
	if _, err := instance.LoadForStateDir(service, knownTools(), state); err == nil || !strings.Contains(err.Error(), "review_path") {
		t.Fatalf("an unknown review path loaded: %v", err)
	}
	// The agent's flags: none for excerpt.
	m := &instance.ResolvedModel{OpenCode: "/opt/opencode", ID: "openai/gpt-x", Timeout: opencode.DefaultTimeout}
	if slices.Contains(resolvedModelArgs(m), "--model-review-path") {
		t.Fatal("excerpt passes a flag")
	}
	m.ReviewPath = opencode.ReviewPathAuto
	if args := strings.Join(resolvedModelArgs(m), " "); !strings.Contains(args, "--model-review-path auto") {
		t.Fatalf("args %s", args)
	}
	// The static recheck (docs/REVIEW.md#정적-분석-결과-다시-확인): on by
	// default on the direct path; recheck_static_off turns it off in the
	// service's configuration, the agent's flag and the hello alike.
	if !svcChoice(t, svc, dir, "s3", write, `,"review_path":"direct"`).RecheckStatic {
		t.Fatal("the static recheck is off by default")
	}
	if svcChoice(t, svc, dir, "s4", write, `,"review_path":"direct","recheck_static_off":true`).RecheckStatic {
		t.Fatal("recheck_static_off left the static recheck on")
	}
	if slices.Contains(resolvedModelArgs(m), "--model-recheck-static-off") {
		t.Fatal("the default passes the off flag")
	}
	m.RecheckStaticOff = true
	if !slices.Contains(resolvedModelArgs(m), "--model-recheck-static-off") {
		t.Fatal("the off flag is not passed")
	}
	off := *base
	off.ModelReviewPath, off.ModelRecheckStaticOff = opencode.ReviewPathDirect, true
	if got := opencode.DirectReviewChoice(workerModel(&off), "2.4.5"); !got.Direct() || got.RecheckStatic {
		t.Fatalf("hello off: %+v", got)
	}
	on := *base
	on.ModelReviewPath = opencode.ReviewPathDirect
	if got := opencode.DirectReviewChoice(workerModel(&on), "2.4.5"); !got.RecheckStatic {
		t.Fatalf("hello default: %+v", got)
	}
}

func svcChoice(t *testing.T, svc *instanceModelCaller, dir, attempt string, write func(string), extra string) opencode.PathChoice {
	t.Helper()
	write(extra)
	svc.prepareAttempt(filepath.Join(dir, attempt))
	return svc.ReviewPath(filepath.Join(dir, attempt))
}

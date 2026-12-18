package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1544, TC-1577: the review path reaches the attempt's caller from the
// agent's flag (the hello) and from the service configuration; auto, the
// default, adds no flag, no hello field and no configuration JSON, and
// reads the executable's release once, outside the plan; an explicit
// excerpt is passed on and kept.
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
	// An older supervisor's explicit "auto" reads as the default.
	older := *base
	older.ModelReviewPath = opencode.ReviewPathAuto
	if checkHelloOptions(&older) != nil || workerModel(&older).ReviewPath != "" {
		t.Fatal("an explicit auto in the hello")
	}
	for _, bad := range []string{"sideways", "both"} {
		h := *base
		h.ModelReviewPath = bad
		if checkHelloOptions(&h) == nil {
			t.Fatalf("hello review path %q accepted", bad)
		}
	}
	caller := &instanceModelCaller{static: workerModel(base)}
	caller.prepareAttempt(filepath.Join(dir, "a1"))
	if got := caller.ReviewPath(filepath.Join(dir, "a1")); !got.Direct() || got.Reason != opencode.ReasonPathToolsVerified {
		t.Fatalf("the default on 2.4.5: %+v", got)
	}
	excerpt := *base
	excerpt.ModelReviewPath = opencode.ReviewPathExcerpt
	if checkHelloOptions(&excerpt) != nil || opencode.DirectReviewChoice(workerModel(&excerpt), "2.4.5").Direct() {
		t.Fatal("an explicit excerpt in the hello")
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
	// Without the key (a configuration from before the default changed):
	// auto, here on a relay file that cannot be read.
	write(``)
	svc.prepareAttempt(filepath.Join(dir, "s2b"))
	if got := svc.ReviewPath(filepath.Join(dir, "s2b")); got.Setting != opencode.ReviewPathAuto || got.Direct() || got.Reason != opencode.ReasonPathToolsNotVerified {
		t.Fatalf("service without the key: %+v", got)
	}
	write(`,"review_path":"sideways"`)
	if _, err := instance.LoadForStateDir(service, knownTools(), state); err == nil || !strings.Contains(err.Error(), "review_path") {
		t.Fatalf("an unknown review path loaded: %v", err)
	}
	// The agent's flags: none for auto, the default.
	m := &instance.ResolvedModel{OpenCode: "/opt/opencode", ID: "openai/gpt-x", Timeout: opencode.DefaultTimeout}
	if slices.Contains(resolvedModelArgs(m), "--model-review-path") {
		t.Fatal("the default passes a flag")
	}
	m.ReviewPath = opencode.ReviewPathExcerpt
	if args := strings.Join(resolvedModelArgs(m), " "); !strings.Contains(args, "--model-review-path excerpt") {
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

// TC-1578: the common setup takes the direct path by default. A service
// configuration without review_path, a model of an OpenCode 2.x
// configuration file whose provider package was verified, the managed
// login and the service's kept copy of OpenCode at 2.4.5: auto reads the
// release of the copy the calls run (not of the configured executable) and
// chooses the direct path.
func TestDefaultReviewPathOnTheKeptCopy(t *testing.T) {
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
	// The configured executable answers another release: the choice must
	// not read it while the copy runs.
	saved := readOpenCodeVersions
	t.Cleanup(func() { readOpenCodeVersions = saved })
	readOpenCodeVersions = func(_ context.Context, paths []string) []instance.FoundOpenCode {
		return []instance.FoundOpenCode{{Path: paths[0], Version: "1.19.6"}}
	}
	worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{Home: filepath.Join(base, "home")})}
	scratch := filepath.Join(base, "attempt")
	worker.prepareAttempt(scratch)
	if got := worker.checked(scratch); got.Executable != rec.Path || got.CopyUnused {
		t.Fatalf("the copy does not run: %+v", got)
	}
	got := worker.ReviewPath(scratch)
	if !got.Direct() || got.Setting != opencode.ReviewPathAuto || got.Reason != opencode.ReasonPathToolsVerified || !got.RecheckStatic || worker.version != "2.4.5" {
		t.Fatalf("default on the kept 2.4.5 copy: %+v (release %q)", got, worker.version)
	}
	if got.ForRun(true).Reason != opencode.ReasonPathPullRequest {
		t.Fatal("a pull request's run took the direct path")
	}
}

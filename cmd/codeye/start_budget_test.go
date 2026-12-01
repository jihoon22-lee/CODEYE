package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// slowModelSetup is a service configuration whose OpenCode answers the
// version question and then takes the given time to fail the check request.
func slowModelSetup(t *testing.T, delay string) (*instance.Config, instance.Layout) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("shell script stands in for OpenCode")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	exe := filepath.Join(home, ".opencode", "bin", "opencode")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo " + opencode.Version + "; exit 0; fi\nsleep " + delay + "\n" +
		"echo '{\"type\":\"error\",\"sessionID\":\"s\",\"error\":{\"name\":\"APIError\",\"data\":{\"statusCode\":401}}}'\nexit 1\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(base, "state")
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","database":{"mode":"external"},"source_roots":[{"label":"w","path":"/srv/src"}]}`), knownTools())
	if err != nil {
		t.Fatal(err)
	}
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = instance.SystemModelEnv })
	t.Setenv("OPENAI_API_KEY", "sk-test-budget-0123456789")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENCODE_API_KEY", "")
	return cfg, instance.Layout{Root: state}
}

// TC-370: a model check that outlasts the budget of a step does not use up
// the steps after it, and a start that fails after it stops the database it
// started. (Before, the one budget of the whole start ran out during the
// check: the store opened with an expired deadline and the database was
// stopped.)
func TestBringUpSlowCheckKeepsLaterStepsAlive(t *testing.T) {
	cfg, layout := slowModelSetup(t, "1.5")
	oldBudget, oldOpen, oldDB := stepBudget, openStore, openInstanceDatabase
	t.Cleanup(func() { stepBudget, openStore, openInstanceDatabase = oldBudget, oldOpen, oldDB })
	stepBudget = 400 * time.Millisecond
	stopped := 0
	openInstanceDatabase = func(context.Context, *instance.Config, instance.Layout, dbOptions) (*instanceDB, error) {
		return &instanceDB{managed: true, running: true, started: true, stopHook: func(context.Context) error { stopped++; return nil }}, nil
	}
	var storeCtxErr error
	openStore = func(ctx context.Context) (*postgres.Store, error) {
		storeCtxErr = ctx.Err()
		return nil, errors.New("stub: no database")
	}
	var out, errb bytes.Buffer
	started := time.Now()
	up, code := bringUp(context.Background(), cfg, layout, bringUpOptions{}, &out, &errb)
	if time.Since(started) < time.Second {
		t.Fatalf("the check did not outlast the step budget (%s):\n%s", time.Since(started), out.String())
	}
	if up != nil || code == 0 || !strings.Contains(errb.String(), "stub: no database") {
		t.Fatalf("code %d\n%s", code, errb.String())
	}
	if storeCtxErr != nil {
		t.Fatalf("the later step began with a spent budget: %v", storeCtxErr)
	}
	if strings.Contains(errb.String(), "deadline exceeded") || !strings.Contains(out.String(), "FAILED at request") {
		t.Fatalf("out:\n%s\nerr:\n%s", out.String(), errb.String())
	}
	if stopped != 1 {
		t.Fatalf("a failed later step stopped the database %d times, want once", stopped)
	}
}

// TC-370: a check that the start bound cut off is not recorded (the next
// codeye up makes it again), says so, and never mentions a flag codeye start
// does not have or the model's own call timeout.
func TestStartBoundCutIsNotRecorded(t *testing.T) {
	cfg, layout := slowModelSetup(t, "5")
	var out bytes.Buffer
	started := time.Now()
	m := setupInstanceModelBound(context.Background(), cfg, layout, false, 700*time.Millisecond, &out)
	if m == nil || time.Since(started) > 4*time.Second {
		t.Fatalf("model %v after %s\n%s", m, time.Since(started), out.String())
	}
	text := out.String()
	if !strings.Contains(text, "cut off after 700ms and is not recorded") || strings.Contains(text, "--no-probe") || strings.Contains(text, "timeout_seconds") {
		t.Fatalf("%s", text)
	}
	if !instance.ModelProbeDue(layout, m) || instance.ModelProbeResult(layout, m) != "not_probed" {
		t.Fatal("a check the bound cut off was recorded")
	}
}

// TC-370: codeye model probe records its outcome for the service's model, so
// the recheck it is documented as updates what up and the setup screen show.
func TestModelProbeRecordsItsOutcome(t *testing.T) {
	cfg, layout := slowModelSetup(t, "0")
	var out bytes.Buffer
	m := setupInstanceModel(context.Background(), cfg, layout, true, &out)
	if m == nil || instance.ModelProbeResult(layout, m) != "not_probed" {
		t.Fatalf("%v\n%s", m, out.String())
	}
	file := filepath.Join(filepath.Dir(layout.Root), "config.json")
	if err := os.WriteFile(file, []byte(`{"schema_version":"0.1","state_dir":"`+layout.Root+`","database":{"mode":"external"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := modelCommand(context.Background(), []string{"probe", "--config", file}, &stdout, &stderr); code != 1 {
		t.Fatalf("code %d\n%s%s", code, stdout.String(), stderr.String())
	}
	if status, reason := instance.ModelProbeStatus(layout, m); status != "failed" || reason == "" {
		t.Fatalf("recorded %q %q", status, reason)
	}
}

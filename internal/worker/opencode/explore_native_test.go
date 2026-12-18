package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// nativeExploreConfig is a Config for the model of an OpenCode
// configuration file with the given package, direct reading on.
func nativeExploreConfig(t *testing.T, pkg string) Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	file := `{"model":"local/Local LLM","provider":{"local":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9000/v1","apiKey":"fixture-secret"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{Executable: filepath.Join(dir, "opencode"), Model: "local/Local LLM", ConfigFile: path, NativeHome: dir, Timeout: time.Minute, Explore: true}
}

// A model of an OpenCode configuration file may explore when its provider's
// package is one whose tool calls were verified; any other package is a
// settings error naming the package, the role and what was verified. A file
// that cannot be read is not judged here: the call that reads it gives the
// precise reason.
func TestNativeExploreSettings(t *testing.T) {
	for _, pkg := range executor.NativeToolPackages {
		if err := nativeExploreConfig(t, pkg).ValidSettings(); err != nil {
			t.Errorf("%s: %v", pkg, err)
		}
	}
	cfg := nativeExploreConfig(t, "@ai-sdk/google")
	err := cfg.ValidSettings()
	var se *SettingsError
	if !errors.As(err, &se) || se.Role != "investigate" || se.Field != "explore" ||
		!strings.Contains(se.Rule, "@ai-sdk/google") || !strings.Contains(se.Rule, "were not verified") || !strings.Contains(se.Rule, "@ai-sdk/openai-compatible") {
		t.Fatalf("an unverified package: %v", err)
	}
	// One role may be turned off to keep the other exploring.
	cfg.Explore, cfg.Roles = true, map[string]RoleSetting{"investigate": {Explore: boolp(false)}, "verify": {Explore: boolp(false)}}
	if err := cfg.ValidSettings(); err != nil {
		t.Fatalf("every role switched off: %v", err)
	}
	// The same file with direct reading off is no settings error.
	cfg = nativeExploreConfig(t, "@ai-sdk/google")
	cfg.Explore = false
	if err := cfg.ValidSettings(); err != nil {
		t.Fatalf("switch off: %v", err)
	}
	// An unreadable file passes the settings check and ends the call with
	// its own reason, not a settings reason.
	missing := nativeExploreConfig(t, "@ai-sdk/openai-compatible")
	missing.ConfigFile = filepath.Join(t.TempDir(), "absent.json")
	if err := missing.ValidSettings(); err != nil {
		t.Fatalf("unreadable file: %v", err)
	}
	reply := missing.Review(t.Context(), runnerFunc(func(context.Context, executor.Spec) executor.Result {
		t.Fatal("process started")
		return executor.Result{}
	}),
		Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`), Explore: nopSource{}})
	if reply.Reason != ReasonConfigurationUnusable {
		t.Fatalf("unreadable file: %q", reply.Reason)
	}
	// A call asked to explore with an unverified package ends at once with
	// the settings reason and the rule, and starts no process.
	ran := false
	reply = nativeExploreConfig(t, "@ai-sdk/google").Review(t.Context(), runnerFunc(func(context.Context, executor.Spec) executor.Result { ran = true; return executor.Result{} }),
		Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Input: json.RawMessage(`{}`), Explore: nopSource{}})
	if ran || reply.Reason != ReasonSettingsInvalid || !strings.Contains(reply.SettingsRule, "@ai-sdk/google") || reply.Cleanup != executor.CleanupNotStarted {
		t.Fatalf("unverified package call: %+v ran %v", reply, ran)
	}
}

// versionedRun answers --version with the release and captures the call
// that follows.
func versionedRun(t *testing.T, release string, seen *executor.Spec, starts *int) runnerFunc {
	capture := captureRun(t, seen)
	return func(ctx context.Context, s executor.Spec) executor.Result {
		if reflect.DeepEqual(s.Args, []string{"--version"}) {
			return successful(release + "\n")
		}
		*starts++
		return capture(ctx, s)
	}
}

// Through OpenCode 1.x a model of an OpenCode configuration file does not
// explore: the call asks for the version, then ends with the settings
// reason and a rule naming the executable's release, without a model
// request. Through OpenCode 2.x the call carries the platform's endpoint and
// declares tool calls; asked not to explore it is the call it was.
func TestNativeExplorationNeedsOpenCodeTwo(t *testing.T) {
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
	cfg := nativeExploreConfig(t, "@ai-sdk/openai-compatible")
	var seen executor.Spec
	starts := 0
	reply := cfg.Review(t.Context(), versionedRun(t, "1.19.6", &seen, &starts), q)
	if starts != 0 || reply.Reason != ReasonSettingsInvalid || reply.Version != "1.19.6" || reply.Cleanup != executor.CleanupConfirmed ||
		!strings.Contains(reply.SettingsRule, "investigate.explore") || !strings.Contains(reply.SettingsRule, "2.x") || !strings.Contains(reply.SettingsRule, "1.19.6") {
		t.Fatalf("1.x: %+v, %d model calls", reply, starts)
	}
	for _, release := range []string{"opencode v2.4.5", "opencode v2.9.0"} {
		reply = cfg.Review(t.Context(), versionedRun(t, release, &seen, &starts), q)
		// The scripted process lists no tool: the call ends as one whose tools
		// were never offered. What matters is what it was started with.
		if reply.Reason != ReasonExplorationUnavailable || starts == 0 || seen.OpenCodeTools == nil || !seen.OpenCodeServerGeneration {
			t.Fatalf("%s: %+v spec %+v", release, reply, seen)
		}
		profile := executor.ManagedServerExploreProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout, seen.OpenCodeTools, true)
		if !strings.Contains(profile, `"tool_call":true`) || strings.Count(profile, `"mcp":`) != 1 || !strings.Contains(profile, "fixture-secret") {
			t.Fatalf("profile %s", profile)
		}
	}
}

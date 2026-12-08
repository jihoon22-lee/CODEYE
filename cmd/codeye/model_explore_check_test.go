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

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// scriptedOpenCode writes an executable that answers --version with release
// and every run with the probe's correct answer, whatever it was asked: it
// never lists or calls a platform tool.
func scriptedOpenCode(t *testing.T, dir, release string) string {
	t.Helper()
	exe := filepath.Join(dir, "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '" + release + "'; exit 0; fi\nfor a; do p=$a; done\nproof=$(cat \"$p\")\n" +
		"printf '{\"type\":\"step_start\",\"sessionID\":\"s\",\"part\":{\"type\":\"step_start\",\"sessionID\":\"s\",\"messageID\":\"m\"}}\\n'\n" +
		"printf '{\"type\":\"text\",\"sessionID\":\"s\",\"part\":{\"type\":\"text\",\"sessionID\":\"s\",\"messageID\":\"m\",\"text\":\"{\\\\\"workspace_proof\\\\\":\\\\\"%s\\\\\",\\\\\"result\\\\\":{\\\\\"sum\\\\\":5}}\"}}\\n' \"$proof\"\n" +
		"printf '{\"type\":\"step_finish\",\"sessionID\":\"s\",\"part\":{\"type\":\"step_finish\",\"sessionID\":\"s\",\"messageID\":\"m\",\"reason\":\"stop\",\"tokens\":{\"input\":1,\"output\":1}}}\\n'\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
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

// The probe of a model of an OpenCode configuration file whose direct
// reading is on makes a second call that must use the platform's tools, and
// says what it found without changing whether the plain answer was verified
// or the exit status: a model that answers but is never offered or never
// calls the tools is reported, a release that cannot explore with it is
// reported, and the probe of the same model with direct reading off or of a
// model that is not from a configuration file makes no second call and
// prints nothing about it.
func TestModelProbeChecksDirectReadingOfAConfigurationFileModel(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell script stands in for OpenCode")
	}
	probe := func(t *testing.T, release string, extra ...string) (int, string, modelProbeResult) {
		dir := t.TempDir()
		args := []string{"probe", "--executable", scriptedOpenCode(t, dir, release), "--model", "local/Local LLM", "--opencode-config-file", nativeProbeFile(t, dir, "@ai-sdk/openai-compatible"), "--timeout", "30s", "--json"}
		var out, errb bytes.Buffer
		code := modelCommand(context.Background(), append(args, extra...), &out, &errb)
		var r modelProbeResult
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("%v\n%s%s", err, out.String(), errb.String())
		}
		text := r.text()
		if strings.Contains(out.String()+text+errb.String(), "fixture-secret") {
			t.Fatal("the key reached the output")
		}
		return code, text, r
	}
	// Direct reading off: no second call, no field.
	code, text, r := probe(t, "1.19.6")
	if code != 0 || !r.Verified || r.ExploreCheck != nil || strings.Contains(text, "direct reading") {
		t.Fatalf("switch off: %d %+v\n%s", code, r, text)
	}
	// On, through OpenCode 1.x: the configuration cannot explore there.
	code, text, r = probe(t, "1.19.6", "--explore")
	if code != 0 || !r.Verified || r.ExploreCheck == nil || r.ExploreCheck.Status != opencode.ProbeExplorationUnsupported || !strings.Contains(text, "direct reading NOT AVAILABLE") ||
		!strings.Contains(text, "2.x") || !strings.Contains(text, "model_settings_invalid") {
		t.Fatalf("1.x: %d %+v\n%s", code, r.ExploreCheck, text)
	}
	// On, through OpenCode 2.x whose model is never offered the tools: the
	// plain answer still verifies, and the tool round trip is reported.
	if _, present := opencode.SystemConfig(2); present {
		t.Skip("a system-wide OpenCode configuration is present: OpenCode 2.x calls are not made")
	}
	code, text, r = probe(t, "opencode v2.4.5", "--explore")
	if code != 0 || !r.Verified || r.ExploreCheck == nil || r.ExploreCheck.Status != opencode.ProbeExplorationFailed || r.ExploreCheck.Reason != opencode.ReasonExplorationUnavailable ||
		!strings.Contains(text, "direct reading FAILED at the tool round trip: exploration_unavailable") || !strings.Contains(text, "no fallback") {
		t.Fatalf("2.x: %d %+v\n%s", code, r.ExploreCheck, text)
	}
}

// The text of each outcome of the tool round trip names the roles that
// explore and what follows for their calls.
func TestModelProbeTextOfTheToolRoundTrip(t *testing.T) {
	base := modelProbeResult{Provider: "local", Model: "local/Local LLM", Version: opencode.Version, VersionTested: true, Verified: true, Explore: []string{"investigate", "verify"}}
	for status, want := range map[string]string{
		opencode.ProbeExplorationVerified:    "direct reading OK",
		opencode.ProbeExplorationNoToolCall:  "direct reading NOT CONFIRMED - the model answered without calling any platform tool",
		opencode.ProbeExplorationUnsupported: "direct reading NOT AVAILABLE",
		opencode.ProbeExplorationFailed:      "direct reading FAILED at the tool round trip",
		opencode.ProbeExplorationNotChecked:  "direct reading NOT CHECKED - the tool round trip did not finish",
	} {
		r := base
		r.ExploreCheck = &opencode.ExplorationProbe{Status: status, Reason: "model_unavailable", Rule: "investigate.explore needs 2.x"}
		got := r.text()
		if !strings.Contains(got, want) || (status != opencode.ProbeExplorationVerified && !strings.Contains(got, "investigate, verify")) {
			t.Errorf("%q: %s", status, got)
		}
	}
	// Without a check the text says nothing about direct reading's round trip.
	if got := base.text(); strings.Contains(got, "direct reading") {
		t.Errorf("no check: %s", got)
	}
	// A failed plain probe prints nothing about the round trip.
	r := base
	r.Verified, r.Reason, r.Stage = false, "model_unavailable", probeStageRequest
	r.ExploreCheck = &opencode.ExplorationProbe{Status: opencode.ProbeExplorationVerified}
	if strings.Contains(r.text(), "direct reading") {
		t.Fatal("the round trip is shown for a failed probe")
	}
}

// A round trip the caller's deadline cuts off is reported as not checked
// and does not count as a conclusive check; it never vanishes from the result.
func TestModelProbeRoundTripCutOffIsReported(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell script stands in for OpenCode")
	}
	dir := t.TempDir()
	cfg := opencode.Config{Executable: scriptedOpenCode(t, dir, "opencode v2.4.5"), Model: "local/Local LLM", ConfigFile: nativeProbeFile(t, dir, "@ai-sdk/openai-compatible"), Explore: true}
	if !cfg.ProbesExploration() {
		t.Fatal("the configuration is not probed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := modelProbeResult{Verified: true, Explore: []string{"investigate"}}
	probeExploration(ctx, cfg, &r)
	if r.ExploreCheck == nil || r.ExploreCheck.Status != opencode.ProbeExplorationNotChecked || r.ExploreCheck.Reason != "cancelled" || r.exploreChecked() || !r.Verified {
		t.Fatalf("%+v", r.ExploreCheck)
	}
	if text := r.text(); !strings.Contains(text, "direct reading NOT CHECKED") {
		t.Fatal(text)
	}
	if !(modelProbeResult{}).exploreChecked() {
		t.Fatal("no round trip to make counts as checked")
	}
}

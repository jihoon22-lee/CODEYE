package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-856: the review's comparison options reach the attempt's caller on both
// paths a node gets its model from, the agent's flags (the hello) and the
// service configuration a later attempt reads again, and each option is part
// of the attempt's analysis input key on both: a run with an option is never
// a cached result of the run without it. All off, the key is the one before
// the options existed (no field in the hello or the model facts).
func TestReviewOptionsReachTheCallerAndTheInputKey(t *testing.T) {
	dir := t.TempDir()
	env := func(caller *instanceModelCaller, h *workerproto.Hello, scratch string) string {
		t.Helper()
		paths := &workerRuntimePaths{caller: caller}
		paths.setFacts(h, map[string]string{}, nil)
		caller.prepareAttempt(scratch)
		doc, err := paths.attemptEnvironment(scratch)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	t.Run("agent flags", func(t *testing.T) {
		base := &workerproto.Hello{ModelExecutable: filepath.Join(dir, "opencode"), ModelName: "codeye-gateway/claude-sonnet-5-5", ModelRelayFile: filepath.Join(dir, "relay.json")}
		off := env(&instanceModelCaller{static: workerModel(base)}, base, filepath.Join(dir, "off"))
		if strings.Contains(off, `"model_review_options"`) || strings.Contains(off, `"Options":`) {
			t.Fatalf("an attempt without options names them: %s", off)
		}
		seen := map[string]bool{off: true}
		for _, name := range opencode.OptionNames {
			h := *base
			h.ModelReviewOptions = []string{name}
			caller := &instanceModelCaller{static: workerModel(&h)}
			scratch := filepath.Join(dir, "flag-"+name)
			doc := env(caller, &h, scratch)
			if seen[doc] {
				t.Fatalf("option %s does not change the input key", name)
			}
			seen[doc] = true
			if got := caller.ReviewOptions(scratch).Names(); !slices.Equal(got, []string{name}) {
				t.Fatalf("option %s: caller answers %v", name, got)
			}
			if got := caller.ReviewOptions(filepath.Join(dir, "unprepared")).Names(); got != nil {
				t.Fatalf("an attempt the caller did not prepare has options %v", got)
			}
		}
		// A list the supervisor could not have written stops the worker at
		// its hello: never a run whose switches silently did not take effect.
		for _, list := range [][]string{{"repository_map", "investigation_split"}, {"repository_map", "repository_map"}, {"wider_scope"}} {
			bad := *base
			bad.ModelReviewOptions = list
			if err := checkHelloOptions(&bad); err == nil {
				t.Fatalf("the hello list %v was accepted", list)
			}
		}
		for _, list := range [][]string{nil, opencode.OptionNames} {
			ok := *base
			ok.ModelReviewOptions = list
			if err := checkHelloOptions(&ok); err != nil {
				t.Fatalf("the hello list %v: %v", list, err)
			}
		}
	})
	t.Run("service configuration", func(t *testing.T) {
		state, service := filepath.Join(dir, "state"), filepath.Join(dir, "service.json")
		write := func(extra string) {
			t.Helper()
			body := fmt.Sprintf(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"opencode":%q,"name":"codeye-gateway/claude-sonnet-5-5","relay_file":%q%s}}}`,
				filepath.Join(dir, "opencode"), filepath.Join(dir, "relay.json"), extra)
			if err := os.WriteFile(service, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h := &workerproto.Hello{ModelSettings: localModelSettings(service, state, instance.ModelEnv{})}
		write(``)
		caller := &instanceModelCaller{settings: h.ModelSettings}
		off := env(caller, h, filepath.Join(dir, "svc-off"))
		seen := map[string]bool{off: true}
		for _, name := range opencode.OptionNames {
			write(fmt.Sprintf(`,%q:true`, name))
			scratch := filepath.Join(dir, "svc-"+name)
			doc := env(caller, h, scratch)
			if seen[doc] {
				t.Fatalf("option %s from the service configuration does not change the input key", name)
			}
			seen[doc] = true
			if got := caller.ReviewOptions(scratch).Names(); !slices.Equal(got, []string{name}) {
				t.Fatalf("option %s: caller answers %v", name, got)
			}
		}
		write(``)
		if got := env(caller, h, filepath.Join(dir, "svc-again")); got != off {
			t.Fatal("turning the options off again does not give the key without them")
		}
	})
	var _ review.OptionsCaller = (*instanceModelCaller)(nil)
}

// The agent passes every option of the configuration as its flag, in the
// order of the names, and none when all are off.
func TestReviewOptionAgentArgs(t *testing.T) {
	m := &instance.ResolvedModel{OpenCode: "/opt/opencode", ID: "anthropic/claude-sonnet-5-5", Timeout: opencode.DefaultTimeout}
	if args := resolvedModelArgs(m); slices.ContainsFunc(args, func(a string) bool {
		return strings.Contains(a, "investigation") || strings.Contains(a, "map") || strings.Contains(a, "supplements")
	}) {
		t.Fatalf("options off: %v", args)
	}
	m.Review = opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true, RepositoryMap: true, ReviewSupplements: true}
	args := strings.Join(resolvedModelArgs(m), " ")
	for _, flag := range []string{"--model-investigation-perspectives", "--model-investigation-split", "--model-repository-map", "--model-review-supplements"} {
		if !strings.Contains(args, flag) {
			t.Fatalf("%s missing: %s", flag, args)
		}
	}
}

// TC-1442: the reproduction setting's path from the agent to the attempt.
// This build refuses --model-reproduction-tests (as it refuses
// agent.model.reproduction_tests); the rest of the path is in place: the
// configuration passes the flag, the hello carries model_reproduction_tests
// only when on, the worker's caller answers it, and it is part of the
// attempt's analysis input key without being a comparison option.
func TestReproductionSettingPath(t *testing.T) {
	dir := t.TempDir()
	var stderr strings.Builder
	if code := runAgent(t.Context(), []string{"--controller", "http://127.0.0.1:1", "--state-dir", dir, "--model-reproduction-tests"}, &stderr); code != agent.ExitUsage ||
		!strings.Contains(stderr.String(), "--model-reproduction-tests is not available in this build") {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	m := &instance.ResolvedModel{OpenCode: "/opt/opencode", ID: "anthropic/claude-sonnet-5-5", Timeout: opencode.DefaultTimeout}
	if slices.Contains(resolvedModelArgs(m), "--model-reproduction-tests") {
		t.Fatal("the flag is passed with the setting off")
	}
	m.Review.ReproductionTests = true
	if !slices.Contains(resolvedModelArgs(m), "--model-reproduction-tests") {
		t.Fatal("the flag is not passed with the setting on")
	}

	base := &workerproto.Hello{ModelExecutable: filepath.Join(dir, "opencode"), ModelName: "codeye-gateway/claude-sonnet-5-5", ModelRelayFile: filepath.Join(dir, "relay.json")}
	if b, err := json.Marshal(base); err != nil || strings.Contains(string(b), "model_reproduction_tests") {
		t.Fatalf("the hello names the setting while off: %s %v", b, err)
	}
	key := func(h *workerproto.Hello, scratch string) (string, opencode.ReviewOptions) {
		t.Helper()
		caller := &instanceModelCaller{static: workerModel(h)}
		paths := &workerRuntimePaths{caller: caller}
		paths.setFacts(h, map[string]string{}, nil)
		caller.prepareAttempt(scratch)
		doc, err := paths.attemptEnvironment(scratch)
		if err != nil {
			t.Fatal(err)
		}
		return string(doc), caller.ReviewOptions(scratch)
	}
	off, offOpts := key(base, filepath.Join(dir, "off"))
	on := *base
	on.ModelReproductionTests = true
	if b, err := json.Marshal(&on); err != nil || !strings.Contains(string(b), `"model_reproduction_tests":true`) {
		t.Fatalf("hello %s %v", b, err)
	}
	onKey, onOpts := key(&on, filepath.Join(dir, "on"))
	if offOpts.ReproductionTests || !onOpts.ReproductionTests || onOpts.Names() != nil {
		t.Fatalf("caller answers %+v off and %+v on", offOpts, onOpts)
	}
	if onKey == off {
		t.Fatal("the setting does not change the input key")
	}
}

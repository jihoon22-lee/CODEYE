package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Every call through a Claude relay that declares its Messages front goes
// there, exploring or not: OpenCode's Anthropic package against the relay,
// the request as the product builds it for a direct Anthropic call (no
// effort unless the role names one). An exploring call is offered the
// platform tools and declares room for the exploration. A relay of another
// model, or one whose descriptor declares no front, cannot explore: a
// settings error, and no process starts.
func TestEveryCallThroughTheRelayFront(t *testing.T) {
	dir := t.TempDir()
	const token = "tok-0123456789abcdef0123456789abcdef"
	front := writeCredential(t, dir, `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"claude-sonnet-5-5","tool_round_trips":"messages","effort":"low"}`, 0o600)
	exe := filepath.Join(t.TempDir(), "opencode")
	cfg := Config{Executable: exe, Model: "codeye-gateway/claude-sonnet-5-5", RelayFile: front, Timeout: time.Minute, Explore: true}
	if err := cfg.ValidSettings(); err != nil {
		t.Fatal(err)
	}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
	var seen executor.Spec
	reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
	// The scripted process lists no tool, so the call ends as unavailable;
	// what matters is what it was started with.
	if reply.Reason != ReasonExplorationUnavailable || seen.OpenCodeTools == nil || !seen.OpenCodeProvider.RelayFront() {
		t.Fatalf("%+v %+v", reply, seen.OpenCodeProvider)
	}
	// No effort is added: the role names none, so the request names none
	// and the provider's default applies (an "effort" a relay's ready file
	// still carries is not read).
	if reply.Effort != "" || reply.SettingNotApplied {
		t.Fatalf("effort recorded %q", reply.Effort)
	}
	type profileDoc struct {
		Provider map[string]struct {
			NPM     string                    `json:"npm"`
			Options map[string]any            `json:"options"`
			Models  map[string]map[string]any `json:"models"`
		} `json:"provider"`
	}
	model := func(profile string) (string, map[string]any, map[string]any) {
		t.Helper()
		var doc profileDoc
		if err := json.Unmarshal([]byte(profile), &doc); err != nil {
			t.Fatal(err)
		}
		p := doc.Provider[executor.GatewayProvider]
		return p.NPM, p.Options, p.Models["claude-sonnet-5-5"]
	}
	npm, opts, m := model(executor.ManagedExploreProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout, seen.OpenCodeTools))
	if npm != "@ai-sdk/anthropic" || opts["baseURL"] != "http://127.0.0.1:4567/v1" || opts["apiKey"] != token || m["tool_call"] != true {
		t.Fatalf("profile %v %v %v", npm, opts, m)
	}
	if _, named := m["options"]; named {
		t.Fatalf("model options %v", m["options"])
	}
	// The declared context holds the exploration budget besides the request.
	limit, _ := m["limit"].(map[string]any)
	out, ctxTokens := cfg.relayLimits()
	if limit["output"] != float64(out) || limit["context"] != float64(ctxTokens+cfg.ExploreBudget.Resolved().Bytes+frontOverheadTokens) {
		t.Fatalf("limit %v", limit)
	}
	// A role effort is named as the role names it.
	withRole := cfg
	withRole.Roles = map[string]RoleSetting{"investigate": {Effort: "high"}}
	if reply := withRole.Review(t.Context(), captureRun(t, &seen), q); reply.Effort != "high" || seen.OpenCodeProvider.Effort != "high" {
		t.Fatalf("role effort: %+v", reply)
	}
	// A call that does not explore goes to the same front, without tools
	// and without the exploration's room.
	plain := cfg
	plain.Explore = false
	q.Explore = nil
	for _, role := range []string{"investigate", "verify", "triage"} {
		q.Role = role
		if reply := plain.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "" || !seen.OpenCodeProvider.RelayFront() || reply.Effort != "" || seen.OpenCodeTools != nil {
			t.Fatalf("%s call: %+v front %v", role, reply, seen.OpenCodeProvider.RelayFront())
		}
		npm, _, m := model(executor.ManagedProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout))
		limit, _ := m["limit"].(map[string]any)
		if npm != "@ai-sdk/anthropic" || m["tool_call"] != false || limit["context"] != float64(ctxTokens) || m["options"] != nil {
			t.Fatalf("%s profile %v %v", role, npm, m)
		}
	}
	q.Role = "investigate"
	// The same relay without the front keeps the chat completions front.
	chat := plain
	chat.RelayFile = writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"claude-sonnet-5-5"}`, 0o600)
	if reply := chat.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "" || seen.OpenCodeProvider.RelayFront() || !seen.OpenCodeProvider.Relay() {
		t.Fatalf("chat relay: %+v", reply)
	}
	q.Explore = nopSource{}

	refused := func(t *testing.T, cfg Config, wantRule string) {
		t.Helper()
		ran := false
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if len(s.Args) > 0 && s.Args[0] == "run" {
				ran = true
			}
			return successful(Version + "\n")
		}), q)
		if ran || reply.Reason != ReasonSettingsInvalid {
			t.Fatalf("%+v ran %v", reply, ran)
		}
		err := cfg.exploreSettingsError("investigate", nil, false)
		if cfg.Model != "codeye-gateway/claude-sonnet-5-5" {
			var se *SettingsError
			if !errors.As(err, &se) || !strings.Contains(se.Rule, wantRule) {
				t.Fatalf("settings error %v", err)
			}
		}
	}
	// A Claude relay without the front: refused at call time, naming why.
	chatOnly := writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"claude-sonnet-5-5"}`, 0o600)
	noFront := cfg
	noFront.RelayFile = chatOnly
	refused(t, noFront, "")
	r, _ := readRelay(chatOnly)
	if err := noFront.exploreSettingsError("investigate", executor.RelayProvider(r), true); err == nil || !strings.Contains(err.Error(), "declares no Messages front") {
		t.Fatalf("no front: %v", err)
	}
	// A gpt-* relay: refused before any call, whatever its descriptor says.
	gpt := writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"gpt-6.2-sol","tool_round_trips":"messages"}`, 0o600)
	openai := Config{Executable: exe, Model: "codeye-gateway/gpt-6.2-sol", RelayFile: gpt, Timeout: time.Minute, Explore: true}
	refused(t, openai, "only a Claude relay carries tool round trips")
	if desc, _ := readRelay(gpt); desc.MessagesFront() {
		t.Fatal("a gpt relay declared a Messages front")
	}
	// A descriptor naming an unknown front is no relay at all, for any call.
	bad := cfg
	bad.RelayFile = writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"claude-sonnet-5-5","tool_round_trips":"responses"}`, 0o600)
	if reply := bad.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != ReasonSettingsInvalid && reply.Reason != "model_relay_unavailable" {
		t.Fatalf("unknown front: %+v", reply)
	}
	bad.Explore = false
	q.Explore = nil
	if reply := bad.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "model_relay_unavailable" {
		t.Fatalf("unknown front, plain call: %+v", reply)
	}
}

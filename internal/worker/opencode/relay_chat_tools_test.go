package opencode

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// A self-served model's relay declares the tool front of chat completions:
// every call goes through OpenCode's OpenAI-compatible package against the
// relay, an exploring call is offered the platform tools and declares tool
// calls, and a call that does not explore declares none. The model name may
// hold a space. A descriptor that names a metered model on this front is no
// relay at all.
func TestEveryCallThroughTheSelfServedToolFront(t *testing.T) {
	dir := t.TempDir()
	const token = "tok-" + "0123456789abcdef" + "0123456789abcdef"
	served := writeCredential(t, dir, `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"Local LLM","tool_round_trips":"chat_tools","served":{"provider":"local","model":"Local LLM","unmetered":true}}`, 0o600)
	exe := filepath.Join(t.TempDir(), "opencode")
	cfg := Config{Executable: exe, Model: "codeye-gateway/Local LLM", RelayFile: served, Timeout: time.Minute, Explore: true}
	if err := cfg.ValidSettings(); err != nil {
		t.Fatal(err)
	}
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("1", 64), Role: "investigate", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2}`), Explore: nopSource{}}
	var seen executor.Spec
	reply := cfg.Review(t.Context(), captureRun(t, &seen), q)
	// The scripted process lists no tool, so the call ends as unavailable;
	// what matters is what it was started with.
	if reply.Reason != ReasonExplorationUnavailable || seen.OpenCodeTools == nil || !seen.OpenCodeProvider.ChatToolsFront() {
		t.Fatalf("%+v %+v", reply, seen.OpenCodeProvider)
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
		return p.NPM, p.Options, p.Models["Local LLM"]
	}
	npm, opts, m := model(executor.ManagedExploreProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout, seen.OpenCodeTools))
	if npm != "@ai-sdk/openai-compatible" || opts["baseURL"] != "http://127.0.0.1:4567/v1" || opts["apiKey"] != token || m["tool_call"] != true {
		t.Fatalf("profile %v %v %v", npm, opts, m)
	}
	limit, _ := m["limit"].(map[string]any)
	out, ctxTokens := cfg.relayLimits()
	if limit["output"] != float64(out) || limit["context"] != float64(ctxTokens+cfg.ExploreBudget.Resolved().Bytes+frontOverheadTokens) {
		t.Fatalf("limit %v", limit)
	}
	// A call that does not explore: the same front, no tools, tool calls undeclared.
	plain := cfg
	plain.Explore = false
	q.Explore = nil
	if reply := plain.Review(t.Context(), captureRun(t, &seen), q); reply.Reason != "" || !seen.OpenCodeProvider.ChatToolsFront() || seen.OpenCodeTools != nil {
		t.Fatalf("plain call: %+v", reply)
	}
	_, _, m = model(executor.ManagedProfile(seen.OpenCodeModel, seen.OpenCodeProvider, seen.Timeout))
	if m["tool_call"] != false {
		t.Fatalf("plain profile %v", m)
	}
	// A metered model on this front is no relay.
	bad := cfg
	bad.RelayFile = writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"gpt-6.2-sol","tool_round_trips":"chat_tools"}`, 0o600)
	bad.Model = "codeye-gateway/gpt-6.2-sol"
	q.Explore = nopSource{}
	if reply := bad.Review(t.Context(), captureRun(t, &seen), q); reply.Reason == "" {
		t.Fatalf("metered model on the self-served front: %+v", reply)
	}
	// A descriptor of a self-served model without the front is no relay either.
	plainDesc := writeCredential(t, t.TempDir(), `{"base_url":"http://127.0.0.1:4567/v1","token":"`+token+`","model":"Local LLM"}`, 0o600)
	noFront := cfg
	noFront.RelayFile = plainDesc
	if reply := noFront.Review(t.Context(), captureRun(t, &seen), q); reply.Reason == "" {
		t.Fatalf("a descriptor without the front explored: %+v", reply)
	}
}

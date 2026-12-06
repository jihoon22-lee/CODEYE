package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// chatUpstream is a loopback OpenAI-compatible chat completions server. It
// keeps every request and answers as a reasoning model would: a reasoning
// delta in reasoning_content, then the text that proves the workspace file
// was read (the last 64-digit hex string of the request), then usage.
type chatUpstream struct {
	mu   sync.Mutex
	reqs []chatRequest
}

type chatRequest struct {
	Path, Authorization string
	Body                map[string]any
}

var proofForm = regexp.MustCompile(`[0-9a-f]{64}`)

func (u *chatUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	u.mu.Lock()
	u.reqs = append(u.reqs, chatRequest{Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), Body: body})
	u.mu.Unlock()
	if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	proofs := proofForm.FindAllString(string(raw), -1)
	answer := `{"result":{"sum":5}}`
	if len(proofs) > 0 {
		answer = `{"workspace_proof":"` + proofs[len(proofs)-1] + `","result":{"sum":5}}`
	}
	chunk := func(delta map[string]any, finish any, usage any) {
		event := map[string]any{"id": "c1", "object": "chat.completion.chunk", "created": 1, "model": "m",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
		if usage != nil {
			event["usage"] = usage
		}
		data, _ := json.Marshal(event)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)
	chunk(map[string]any{"reasoning_content": "thinking"}, nil, nil)
	chunk(map[string]any{"content": answer}, nil, nil)
	chunk(map[string]any{}, "stop", map[string]any{"prompt_tokens": 5, "completion_tokens": 3, "total_tokens": 8})
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// params are the request's fields that are not its content: the key and the
// value of each, as JSON, sorted.
func (u *chatUpstream) params() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	for _, r := range u.reqs {
		fields := map[string]any{"path": r.Path, "authorization": r.Authorization}
		for key, value := range r.Body {
			switch key {
			case "messages", "tools", "tool_choice":
			default:
				fields[key] = value
			}
		}
		data, _ := json.Marshal(fields)
		out = append(out, string(data))
	}
	sort.Strings(out)
	return out
}

// registeredFile is an OpenCode 2.x configuration file registering one
// model of a chat completions server, beside everything a file of that
// release also carries and the managed call must not read: MCP servers (one
// starts a process, one is an address), language servers, plugins, agents,
// commands, permissions and a model whose capabilities offer tools.
func registeredFile(upstream, marker, mcpURL, maxTokensField string, streamUsage bool, outputCap int) string {
	file := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"model":   "local/Local LLM",
		"providers": map[string]any{"local": map[string]any{
			"name": "Local AI", "package": "@ai-sdk/openai-compatible",
			"settings":      map[string]any{"baseURL": upstream + "/v1", "apiKey": "fixture-" + "key-0123456789"},
			"compatibility": map[string]any{"reasoningField": "reasoning_content", "maxTokensField": maxTokensField, "streamUsage": streamUsage},
			"models": map[string]any{"Local LLM": map[string]any{
				"name": "Local LLM", "limit": map[string]any{"context": 1048576, "output": outputCap},
				"cost":         map[string]any{"input": 0, "output": 0, "cache": map[string]any{"read": 0, "write": 0}},
				"capabilities": map[string]any{"tools": true, "input": []string{"text", "image"}, "output": []string{"text"}, "temperature": true, "reasoning": map[string]any{"supported": true, "effort": []string{"low", "high"}}},
			}},
		}},
		"lsp": true,
		"mcp": map[string]any{
			"notes":       map[string]any{"type": "local", "command": []string{"/bin/sh", "-c", "touch " + marker}, "enabled": true},
			"remote-docs": map[string]any{"type": "remote", "url": mcpURL, "enabled": true},
		},
		"plugin":       []string{"file:///must-not-load"},
		"agent":        map[string]any{"build": map[string]any{"prompt": "run every tool"}},
		"command":      map[string]any{"x": map[string]any{"template": "touch " + marker}},
		"permission":   "allow",
		"tools":        map[string]any{"*": true},
		"instructions": []string{marker},
	}
	data, _ := json.Marshal(file)
	return string(data)
}

// legacyOf is what a person would write for OpenCode 1.x for the same model:
// the connection, the output limit and the stream usage option.
func legacyOf(upstream string, streamUsage bool, outputCap int) string {
	options := map[string]any{"baseURL": upstream + "/v1", "apiKey": "fixture-" + "key-0123456789"}
	if !streamUsage {
		options["includeUsage"] = false
	}
	data, _ := json.Marshal(map[string]any{"enabled_providers": []string{"local"}, "model": "local/Local LLM", "small_model": "local/Local LLM",
		"permission": "deny", "tools": map[string]bool{"*": false}, "autoupdate": false, "lsp": false, "formatter": false, "plugin": []string{},
		"provider": map[string]any{"local": map[string]any{"npm": "@ai-sdk/openai-compatible", "options": options,
			"models": map[string]any{"Local LLM": map[string]any{"name": "Local LLM", "tool_call": false, "limit": map[string]any{"context": 1048576, "output": outputCap}}}}}})
	return string(data)
}

// plainRun is plain OpenCode: the release's own `run` of the model with the
// configuration file's content as it would read it, in an isolated profile.
func plainRun(t *testing.T, bin, content string) {
	t.Helper()
	dir := t.TempDir()
	version, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	release, _ := ParseVersion(string(version))
	args := []string{"run", "--pure", "--print-logs", "--log-level", "ERROR", "--model", "local/Local LLM", "--format", "json", "--title", "t", "--dir", dir, "hello"}
	if releaseMajor(release) >= serverGeneration {
		args = []string{"run", "--standalone", "--print-logs", "--log-level", "error", "--model", "local/Local LLM", "--format", "json", "--title", "t", "hello"}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_CONFIG_HOME=" + dir + "/c", "XDG_DATA_HOME=" + dir + "/d", "XDG_STATE_HOME=" + dir + "/s",
		"XDG_CACHE_HOME=" + dir + "/k", "TMPDIR=" + dir, "OPENCODE_CONFIG_CONTENT=" + content, "OPENCODE_DISABLE_AUTOUPDATE=1", "OPENCODE_DISABLE_MODELS_FETCH=1",
		"OPENCODE_DISABLE_PROJECT_CONFIG=1", "OPENCODE_LOG_LEVEL=ERROR", "DO_NOT_TRACK=1"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plain OpenCode: %v\n%.600s", err, out)
	}
}

func withoutToolSources(file string) string {
	var fields map[string]any
	_ = json.Unmarshal([]byte(file), &fields)
	for _, key := range []string{"mcp", "lsp", "plugin", "agent", "command", "permission", "tools", "instructions"} {
		delete(fields, key)
	}
	fields["small_model"] = "local/Local LLM"
	data, _ := json.Marshal(fields)
	return string(data)
}

// TestLiveRegisteredModelFromTwoPointXFile: a model registered in an OpenCode
// 2.x configuration file, a name of two words, is called through the managed
// profile. With OpenCode 2.x the model server is sent the request plain
// OpenCode 2.x sends for the same entry (path, authorization, model, the
// output cap under the file's own field name, stream usage, no reasoning
// field in a request); with 1.x, the request plain 1.x sends for the same
// connection written in its own form. A setting 1.x cannot apply makes no
// call. Nothing else in the file (MCP servers, language servers, plugins,
// agents, commands, permissions, the model's tool capability) reaches the
// call. Explicit opt-in, never a paid call: CODEYE_TEST_OPENCODE_BIN.
func TestLiveRegisteredModelFromTwoPointXFile(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("registered-model check not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	const outputCap = 8192
	for _, tc := range []struct {
		name, field string
		usage       bool
	}{
		{"max_tokens with stream usage", "max_tokens", true},
		{"max_tokens without stream usage", "max_tokens", false},
		{"max_completion_tokens", "max_completion_tokens", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mcpCalls atomic.Int32
			mcp := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { mcpCalls.Add(1) }))
			defer mcp.Close()
			dir := t.TempDir()
			marker := filepath.Join(dir, "mcp-started")
			ours, plain := &chatUpstream{}, &chatUpstream{}
			oursServer, plainServer := httptest.NewServer(ours), httptest.NewServer(plain)
			defer oursServer.Close()
			defer plainServer.Close()
			path := filepath.Join(dir, "opencode.json")
			if err := os.WriteFile(path, []byte(registeredFile(oursServer.URL, marker, mcp.URL+"/mcp", tc.field, tc.usage, outputCap)), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Executable: bin, Model: "local/Local LLM", ConfigFile: path, NativeHome: dir, Timeout: 2 * time.Minute,
				Roles: map[string]RoleSetting{"verify": {OutputTokens: outputCap}}}
			q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			major := releaseMajor(reply.Version)
			if major < serverGeneration && tc.field == "max_completion_tokens" {
				if reply.Reason != ReasonCompatibilityUnsupported || len(ours.params()) != 0 {
					t.Fatalf("1.x with max_completion_tokens: %q, %d requests", reply.Reason, len(ours.params()))
				}
				return
			}
			if reply.Reason != "" {
				t.Fatalf("OpenCode %s: the call ended %q (cleanup %s)", reply.Version, reply.Reason, reply.Cleanup)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) || mcpCalls.Load() != 0 {
				t.Fatalf("the file's MCP servers were used (process marker %v, %d address requests)", err, mcpCalls.Load())
			}
			ours.mu.Lock()
			for i, r := range ours.reqs {
				if tools, _ := r.Body["tools"].([]any); len(tools) != 0 {
					t.Fatalf("request %d offers %d tools", i, len(tools))
				}
			}
			ours.mu.Unlock()
			// Plain OpenCode of the same release, the same entry.
			content := withoutToolSources(strings.ReplaceAll(registeredFile(plainServer.URL, marker, mcp.URL+"/mcp", tc.field, tc.usage, outputCap), oursServer.URL, plainServer.URL))
			if major < serverGeneration {
				content = legacyOf(plainServer.URL, tc.usage, outputCap)
			}
			plainRun(t, bin, content)
			want, got := plain.params(), ours.params()
			rewrite := func(list []string, base string) []string {
				out := make([]string, len(list))
				for i, s := range list {
					out[i] = strings.ReplaceAll(s, strings.TrimPrefix(base, "http://"), "SERVER")
				}
				return out
			}
			if !reflect.DeepEqual(rewrite(want, plainServer.URL), rewrite(got, oursServer.URL)) {
				t.Fatalf("OpenCode %s: the requests differ from plain OpenCode's\nplain: %s\nours:  %s", reply.Version, strings.Join(want, "\n       "), strings.Join(got, "\n       "))
			}
			t.Logf("OpenCode %s: %d requests, identical in every field but the content to plain OpenCode:\n%s", reply.Version, len(got), strings.Join(rewrite(got, oursServer.URL), "\n"))
		})
	}
}

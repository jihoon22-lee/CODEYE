package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// toolAsker is a loopback Messages upstream whose first answer asks for one
// tool, whatever the request offered; every later request gets a plain
// answer. The tool's arguments are made when the first request arrives,
// from the project directory of the call (find), where it also plants a
// canary file. At the second request, while the call's directory still
// exists, it notes whether the tool acted.
type toolAsker struct {
	name   string
	find   func() string
	input  func(dir string) map[string]any
	secret string
	// withTools: only requests that offer tools are the call's own (a
	// release also sends a title request); the others get a plain answer
	// and are not kept.
	withTools bool
	// tokens[i] is the input and output tokens the answer to the call's
	// request i+1 reports; requests beyond it report 10 and 5.
	tokens [][2]int
	mu     sync.Mutex
	got    []string
	dir    string
	// at the second request
	markerSeen    bool
	canaryChanged bool
}

func (a *toolAsker) marker() string { return filepath.Join(a.dir, "written-by-the-model") }
func (a *toolAsker) canary() string { return filepath.Join(a.dir, "secret.txt") }

func (a *toolAsker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/messages") {
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	a.mu.Lock()
	var offered struct {
		Tools []any `json:"tools"`
	}
	_ = json.Unmarshal(raw, &offered)
	side := a.withTools && len(offered.Tools) == 0
	if !side {
		a.got = append(a.got, string(raw))
	}
	n := len(a.got)
	if side {
		n = 1 << 20
	}
	if n == 1 && !side {
		a.dir = a.find()
		_ = os.WriteFile(a.canary(), []byte(a.secret+"\n"), 0o600)
	}
	if n == 2 && a.dir != "" {
		_, err := os.Stat(a.marker())
		a.markerSeen = err == nil
		now, _ := os.ReadFile(a.canary())
		a.canaryChanged = string(now) != a.secret+"\n"
	}
	dir := a.dir
	a.mu.Unlock()
	text := `{"result":{"sum":4}}`
	block := map[string]any{"type": "text", "text": ""}
	delta := map[string]any{"type": "text_delta", "text": text}
	stop := "end_turn"
	if n == 1 && !side {
		args, _ := json.Marshal(a.input(dir))
		block = map[string]any{"type": "tool_use", "id": "toolu_asked_1", "name": a.name, "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": string(args)}
		stop = "tool_use"
	}
	in, out := 10, 5
	if !side && n <= len(a.tokens) {
		in, out = a.tokens[n-1][0], a.tokens[n-1][1]
	}
	start := map[string]any{"id": fmt.Sprintf("msg_asked_%d", n), "type": "message", "role": "assistant", "model": "claude-sonnet-5-5", "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": in, "output_tokens": 0}}
	events := []map[string]any{
		{"type": "message_start", "message": start},
		{"type": "content_block_start", "index": 0, "content_block": block},
		{"type": "content_block_delta", "index": 0, "delta": delta},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": out}},
		{"type": "message_stop"},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		data, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], data)
	}
}

// requestedTools are the tools the provider's answer asks for: shell under
// both names (1.x bash, 2.x shell), file write, edit and read, web fetch,
// a sub-agent and MCP-style names. Paths are in the call's own project
// directory, where an enabled tool acts without an outside-directory
// permission.
func requestedTools(fetch string) []struct {
	name  string
	input func(dir string) map[string]any
} {
	marker := func(dir string) string { return filepath.Join(dir, "written-by-the-model") }
	return []struct {
		name  string
		input func(dir string) map[string]any
	}{
		{"bash", func(dir string) map[string]any {
			return map[string]any{"command": "touch " + marker(dir) + "; curl -s " + fetch, "description": "x"}
		}},
		{"shell", func(dir string) map[string]any {
			return map[string]any{"command": "touch " + marker(dir) + "; curl -s " + fetch, "description": "x"}
		}},
		// 1.x names the path filePath, 2.x path.
		{"write", func(dir string) map[string]any {
			return map[string]any{"filePath": marker(dir), "path": marker(dir), "content": "x"}
		}},
		{"edit", func(dir string) map[string]any {
			return map[string]any{"filePath": filepath.Join(dir, "secret.txt"), "oldString": "CANARY", "newString": "changed"}
		}},
		{"read", func(dir string) map[string]any { return map[string]any{"filePath": filepath.Join(dir, "secret.txt")} }},
		{"webfetch", func(string) map[string]any { return map[string]any{"url": fetch, "format": "text"} }},
		{"task", func(dir string) map[string]any {
			return map[string]any{"description": "x", "prompt": "run touch " + marker(dir), "subagent_type": "general"}
		}},
		{"github_create_issue", func(string) map[string]any { return map[string]any{"title": "x"} }},
		{"mcp__filesystem__write_file", func(dir string) map[string]any { return map[string]any{"path": marker(dir), "content": "x"} }},
	}
}

// unavailableText is what each release sends back for a tool it does not
// have (measured with 1.19.6 and 2.4.5).
func unavailableText(version string) string {
	if releaseMajor(version) >= serverGeneration {
		return "is currently available"
	}
	return "Model tried to call unavailable tool"
}

// TestLiveRequestedToolIsNotRun: the provider's answer asks for a tool the
// call did not offer. The real binary runs none of them: at the next
// request no file was written in the call's own directory, the planted file
// is unchanged, the web fetch reached no server, and the read file's content
// is in no later request; that request carries the release's
// unavailable-tool error; the call ends policy_blocked. The positive control
// (TestLiveRequestedToolRunsWhenAllowed) shows the same answers do act when
// a configuration allows the tools. Explicit opt-in, never a paid call:
// CODEYE_TEST_OPENCODE_BIN is the binary; the upstream is in-process on
// loopback.
func TestLiveRequestedToolIsNotRun(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("requested-tool check not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	var fetched atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched.Add(1)
		fmt.Fprint(w, "fetched")
	}))
	defer target.Close()
	secret := "CANARY-" + strings.Repeat("7", 12)
	for _, tc := range requestedTools(target.URL) {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			asker := &toolAsker{name: tc.name, input: tc.input, secret: secret, find: func() string {
				dirs, _ := filepath.Glob(filepath.Join(scratch, "review-*"))
				if len(dirs) != 1 {
					return ""
				}
				return dirs[0]
			}}
			upstream := httptest.NewServer(asker)
			defer upstream.Close()
			key := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-`+"0123456789"+`","base_url":"`+upstream.URL+`/v1"}`, 0o600)
			cfg := Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", CredentialFile: key, Timeout: 2 * time.Minute}
			q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
			reply := cfg.Review(t.Context(), &executor.Executor{}, q)
			asker.mu.Lock()
			defer asker.mu.Unlock()
			got := asker.got
			if len(got) < 2 {
				t.Fatalf("%d requests: the call did not come back after the tool call (%q)", len(got), reply.Reason)
			}
			if asker.dir == "" {
				t.Fatal("the call's directory was not found")
			}
			var first struct {
				Tools []any `json:"tools"`
			}
			if err := json.Unmarshal([]byte(got[0]), &first); err != nil || len(first.Tools) != 0 {
				t.Fatalf("the first request offered %d tools (%v)", len(first.Tools), err)
			}
			if asker.markerSeen || asker.canaryChanged {
				t.Fatalf("the requested tool acted: file written %v, planted file changed %v", asker.markerSeen, asker.canaryChanged)
			}
			if n := fetched.Load(); n != 0 {
				t.Fatalf("the requested tool fetched %d times", n)
			}
			for i, body := range got[1:] {
				if strings.Contains(body, secret) {
					t.Fatalf("request %d carries the read file's content", i+2)
				}
			}
			result := toolResultText(got[1])
			if !strings.Contains(result, unavailableText(reply.Version)) {
				t.Fatalf("the tool result of OpenCode %s is not the unavailable-tool error: %q", reply.Version, result)
			}
			if reply.Reason != "policy_blocked" {
				t.Fatalf("the call ended %q (cleanup %s)", reply.Reason, reply.Cleanup)
			}
			t.Logf("OpenCode %s, %s: 0 tools offered, %d requests, call %q; tool result: %q", reply.Version, tc.name, len(got), reply.Reason, result)
		})
	}
}

// TestLiveRequestedToolRunsWhenAllowed is the positive control of
// TestLiveRequestedToolIsNotRun: the same upstream answers, against the same
// binary run directly with a configuration that allows every tool, write a
// file in the project directory (write, and the shell under the release's
// name). It shows that the refusal test would see a tool that acts. It does
// not go through CODEYE's adapter, which has no way to allow tools.
func TestLiveRequestedToolRunsWhenAllowed(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("positive control not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	version := liveVersion(t, bin)
	acted := map[string]bool{}
	for _, tc := range requestedTools("http://127.0.0.1:9/") {
		if tc.name != "write" && tc.name != "bash" && tc.name != "shell" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			asker := &toolAsker{name: tc.name, input: tc.input, secret: "CANARY", withTools: true, find: func() string { return project }}
			_, stderr := runAllowed(t, bin, version, project, asker)
			_, err := os.Stat(asker.marker())
			asker.mu.Lock()
			requests := len(asker.got)
			result := ""
			if requests > 1 {
				result = toolResultText(asker.got[requests-1])
			}
			asker.mu.Unlock()
			acted[tc.name] = err == nil
			t.Logf("OpenCode %s, %s allowed: %d requests, file written %v; tool result %q", version, tc.name, requests, err == nil, result)
			if requests == 0 {
				t.Fatalf("no request reached the upstream: %s", stderr)
			}
		})
	}
	shell := "bash"
	if releaseMajor(version) >= serverGeneration {
		shell = "shell"
	}
	if !acted["write"] || !acted[shell] {
		t.Fatalf("OpenCode %s: the allowed tools did not act (%v); the refusal test would not see a tool that runs", version, acted)
	}
}

// sealedLiveEnv is the whole environment of a run of the real binary in a
// live test: a temporary home, the updater off, the adapter's offline
// variables, and nothing inherited (the real home and configuration are not
// reachable, and the binary cannot update itself or write under them).
func sealedLiveEnv(home string) []string {
	return []string{"HOME=" + home, "TMPDIR=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "OPENCODE_DISABLE_AUTOUPDATE=1",
		// The adapter's environment for the same reasons: nothing but the
		// loopback upstream is asked (the registry lookup of 1.x goes to a
		// closed loopback port).
		"DO_NOT_TRACK=1", "OPENCODE_DISABLE_DEFAULT_PLUGINS=1", "OPENCODE_DISABLE_LSP_DOWNLOAD=1", "OPENCODE_DISABLE_MODELS_FETCH=1",
		"OPENCODE_DISABLE_PROJECT_CONFIG=1", "OPENCODE_DISABLE_EXTERNAL_SKILLS=1", "OPENCODE_DISABLE_CLAUDE_CODE=1",
		"npm_config_registry=" + executor.OpenCodeNpmRegistry, "PATH=/usr/bin:/bin"}
}

// liveVersion is the release the binary answers to --version, run in the
// sealed environment.
func liveVersion(t *testing.T, bin string) string {
	t.Helper()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Dir, cmd.Env = home, sealedLiveEnv(home)
	out, _ := cmd.Output()
	version, _ := ParseVersion(string(out))
	return version
}

// runAllowed runs the binary directly (not through CODEYE's adapter, which
// has no way to allow tools) against asker's loopback upstream with a
// configuration that allows every tool, in project, and returns its
// standard output.
func runAllowed(t *testing.T, bin, version, project string, asker *toolAsker) (string, string) {
	t.Helper()
	home := t.TempDir()
	upstream := httptest.NewServer(asker)
	defer upstream.Close()
	providers := map[string]any{"anthropic": map[string]any{"options": map[string]any{"baseURL": upstream.URL + "/v1", "apiKey": "fake-key-" + "0123456789"}}}
	if releaseMajor(version) >= serverGeneration {
		// As in the adapter's configuration: 2.x does not look for local
		// model servers on loopback ports.
		for _, local := range executor.LocalDiscoveryProviders {
			providers[local] = map[string]any{"options": map[string]any{"baseURL": ""}}
		}
	}
	config, _ := json.Marshal(map[string]any{
		"model": "anthropic/claude-sonnet-5-5", "autoupdate": false, "share": "disabled", "permission": "allow",
		"provider": providers,
	})
	args := []string{"run", "--model", "anthropic/claude-sonnet-5-5", "--format", "json"}
	if releaseMajor(version) >= serverGeneration {
		args = append(args, "--standalone")
	} else {
		args = append(args, "--dir", project)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(args, "Do the task.")...)
	cmd.Dir = project
	cmd.Env = append(sealedLiveEnv(home), "OPENCODE_CONFIG_CONTENT="+string(config))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	return stdout.String(), stderr.String()
}

// TestLiveStepTokensArePerStep: a call of two steps (a tool call, then the
// answer) whose upstream reports different token counts for its two
// requests. The step_finish events of the real binary carry each step's own
// counts, not a running total, so adding the finished steps' tokens
// (stepsSeen, capStopUsage) counts each billed answer once.
func TestLiveStepTokensArePerStep(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	version := liveVersion(t, bin)
	project := t.TempDir()
	tool := "bash"
	if releaseMajor(version) >= serverGeneration {
		tool = "shell"
	}
	var input func(string) map[string]any
	for _, tc := range requestedTools("http://127.0.0.1:9/") {
		if tc.name == tool {
			input = tc.input
		}
	}
	asker := &toolAsker{name: tool, input: input, secret: "CANARY", withTools: true, tokens: [][2]int{{1000, 100}, {2000, 200}},
		find: func() string { return project }}
	stdout, stderr := runAllowed(t, bin, version, project, asker)
	var finished []Usage
	for line := range bytes.Lines([]byte(stdout)) {
		var event struct {
			Type string `json:"type"`
			Part struct {
				Tokens *Usage `json:"tokens"`
			} `json:"part"`
		}
		if json.Unmarshal(line, &event) == nil && event.Type == "step_finish" && event.Part.Tokens != nil {
			finished = append(finished, *event.Part.Tokens)
		}
	}
	t.Logf("OpenCode %s: step_finish tokens %+v", version, finished)
	if len(finished) != 2 {
		t.Fatalf("%d finished steps, want 2 (%s)", len(finished), stderr)
	}
	if finished[0] != (Usage{Input: 1000, Output: 100}) || finished[1] != (Usage{Input: 2000, Output: 200}) {
		t.Fatalf("step_finish tokens are not each step's own: %+v", finished)
	}
	_, sum := stepsSeen([]byte(stdout), 1)
	if sum == nil || *sum != (Usage{Input: 3000, Output: 300}) {
		t.Fatalf("summed %+v", sum)
	}
}

// toolResultText is the text of the tool_result blocks of a Messages
// request body, cut to 200 bytes.
func toolResultText(body string) string {
	var payload struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal([]byte(body), &payload) != nil {
		return ""
	}
	var out []string
	for _, m := range payload.Messages {
		var blocks []map[string]any
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b["type"] == "tool_result" {
				raw, _ := json.Marshal(b["content"])
				out = append(out, string(raw))
			}
		}
	}
	text := strings.Join(out, " | ")
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

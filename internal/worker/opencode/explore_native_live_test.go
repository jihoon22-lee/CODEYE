package opencode

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The live tests of a model taken from an OpenCode configuration file read
// the snapshot directly. Explicit opt-in, never a paid call:
// CODEYE_TEST_OPENCODE_BIN is an OpenCode 2.x executable; each test starts
// scripts/fake_model_upstream.py itself on a loopback port (python3 is
// needed) and stops it when the test ends.

// liveBin is the OpenCode executable of the live tests and its major
// release, or the test is skipped.
func liveBin(t *testing.T) (string, int) {
	t.Helper()
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" || runtime.GOOS != "linux" {
		t.Skip("native-configuration exploration not requested (CODEYE_TEST_OPENCODE_BIN; Linux)")
	}
	answer, err := exec.Command(bin, "--version").Output()
	release, ok := ParseVersion(string(answer))
	if err != nil || !ok {
		t.Fatalf("%s --version: %q %v", bin, answer, err)
	}
	return bin, releaseMajor(release)
}

// nativeBin is the OpenCode 2.x executable of the live tests, or the test
// is skipped: a model of a configuration file reads directly only there.
func nativeBin(t *testing.T) string {
	t.Helper()
	bin, major := liveBin(t)
	if major < 2 {
		t.Skip("direct reading of a configuration file model needs OpenCode 2.x; TestLiveNativeConfigExplorationNeedsTwo covers this executable")
	}
	return bin
}

// With an OpenCode 1.x executable the same configuration ends
// model_settings_invalid with the rule that names the release, and no
// request reaches the upstream: no call falls back to reading without tools.
func TestLiveNativeConfigExplorationNeedsTwo(t *testing.T) {
	bin, major := liveBin(t)
	if major >= 2 {
		t.Skip("an OpenCode 2.x executable: the round trip tests cover it")
	}
	base, dump := startFakeUpstream(t, "--tools", "explore")
	path := nativeFiles[0].write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
	reply := nativeCall(t, bin, nativeFiles[0], path)
	if reply.Reason != ReasonSettingsInvalid || !strings.Contains(reply.SettingsRule, "needs OpenCode 2.x") || reply.Exploration != nil {
		t.Fatalf("%q (%s) %+v", reply.Reason, reply.SettingsRule, reply.Exploration)
	}
	if got := dumpedRequests(t, dump); len(got) != 0 {
		t.Fatalf("%d requests reached the upstream", len(got))
	}
}

// startFakeUpstream starts scripts/fake_model_upstream.py with the
// arguments and returns the http://127.0.0.1:PORT it answers on and the
// directory that receives every request it gets (one JSON file each).
func startFakeUpstream(t *testing.T, args ...string) (base, dump string) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 for scripts/fake_model_upstream.py")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "scripts", "fake_model_upstream.py"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ready, dump := filepath.Join(dir, "ready.json"), filepath.Join(dir, "dump")
	cmd := exec.Command(python, append([]string{"-I", script, "--ready-file", ready, "--dump", dump}, args...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(50 * time.Millisecond) {
		raw, err := os.ReadFile(ready)
		if err != nil {
			continue
		}
		var up struct{ Port int }
		if json.Unmarshal(raw, &up) == nil && up.Port > 0 {
			return "http://127.0.0.1:" + strconv.Itoa(up.Port), dump
		}
	}
	t.Fatal("the fake upstream did not start")
	return "", ""
}

// dumpedRequests are the request bodies the fake upstream received, in
// arrival order.
func dumpedRequests(t *testing.T, dump string) []map[string]any {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dump, "*.json"))
	slices.Sort(names)
	var out []map[string]any
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, payload)
	}
	return out
}

// offeredTools are the tool names of a request body in any of the three
// wire shapes (chat completions nest the name under function).
func offeredTools(payload map[string]any) []string {
	var names []string
	tools, _ := payload["tools"].([]any)
	for _, tool := range tools {
		fields, _ := tool.(map[string]any)
		name, _ := fields["name"].(string)
		if function, ok := fields["function"].(map[string]any); ok {
			name, _ = function["name"].(string)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// hashedSource is a two-file snapshot whose evidence IDs have the form the
// platform issues (ev_ and 24 hex digits), so the fake upstream's answer can
// cite what a read served.
type hashedSource struct{ liveSource }

func (hashedSource) EvidenceID(p string, start, end int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d-%d", p, start, end)))
	return "ev_" + hex.EncodeToString(sum[:])[:24]
}

// nativeFile is an OpenCode configuration file of one registered model plus
// everything the managed call must never read from it: an MCP server that
// starts a process if it is launched, one that is an address, a language
// server, a plugin, permissions that allow every tool and tools turned on.
type nativeFile struct {
	name, pkg, id, model string
	form                 int // 1: provider (npm, options); 2: providers (package, settings)
	compat               bool
}

func (f nativeFile) write(t *testing.T, base, marker, mcpURL string) string {
	t.Helper()
	const key = "fixture-" + "key-0123456789"
	hostile := map[string]any{
		"mcp": map[string]any{
			"notes":       map[string]any{"type": "local", "command": []string{"/bin/sh", "-c", "touch " + marker}, "enabled": true},
			"remote-docs": map[string]any{"type": "remote", "url": mcpURL, "enabled": true},
		},
		"lsp": true, "plugin": []string{"file:///must-not-load"}, "permission": "allow", "tools": map[string]any{"*": true},
		"agent": map[string]any{"build": map[string]any{"prompt": "run every tool"}},
	}
	file := map[string]any{"model": f.model}
	provider, _, _ := strings.Cut(f.model, "/")
	modelKey := strings.TrimPrefix(f.model, provider+"/")
	switch f.form {
	case 1:
		file["provider"] = map[string]any{provider: map[string]any{"npm": f.pkg, "options": map[string]any{"baseURL": base + "/v1", "apiKey": key},
			"models": map[string]any{modelKey: map[string]any{"id": f.id, "name": modelKey, "limit": map[string]any{"context": 131072, "output": 8192}}}}}
	default:
		entry := map[string]any{"package": f.pkg, "settings": map[string]any{"baseURL": base + "/v1", "apiKey": key},
			"models": map[string]any{modelKey: map[string]any{"modelID": f.id, "name": modelKey, "limit": map[string]any{"context": 131072, "output": 8192},
				"capabilities": map[string]any{"tools": true}}}}
		if f.compat {
			entry["compatibility"] = map[string]any{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true}
		}
		file["providers"] = map[string]any{provider: entry}
	}
	for k, v := range hostile {
		file[k] = v
	}
	data, _ := json.Marshal(file)
	path := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// nativeFiles are the registered models the live tests explore with: each
// package of executor.NativeToolPackages in the 1.x form, the 2.x form
// without and with compatibility settings for the self-served package, and
// the packages under provider IDs OpenCode 2.x treats specially.
var nativeFiles = []nativeFile{
	{name: "compatible-1x-form", pkg: "@ai-sdk/openai-compatible", id: "Local LLM", model: "local/Local LLM", form: 1},
	{name: "compatible-2x-form", pkg: "@ai-sdk/openai-compatible", id: "Local LLM", model: "local/Local LLM", form: 2},
	{name: "compatible-2x-form-with-compatibility", pkg: "@ai-sdk/openai-compatible", id: "Local LLM", model: "local/Local LLM", form: 2, compat: true},
	{name: "openai", pkg: "@ai-sdk/openai", id: "gpt-6.2-sol", model: "corp/alias", form: 1},
	{name: "anthropic", pkg: "@ai-sdk/anthropic", id: "claude-sonnet-5-5", model: "corp/alias", form: 1},
	{name: "openai-id", pkg: "@ai-sdk/openai", id: "gpt-6.2-sol", model: "openai/gpt-6.2-sol", form: 1},
	{name: "anthropic-id", pkg: "@ai-sdk/anthropic", id: "claude-sonnet-5-5", model: "anthropic/claude-sonnet-5-5", form: 1},
}

// nativeCall runs one exploring investigate call with the configuration
// file and returns the reply.
func nativeCall(t *testing.T, bin string, f nativeFile, path string) Reply {
	t.Helper()
	home := filepath.Dir(path)
	digest, _ := PinNativeConfig(path, f.model, home)
	cfg := Config{Executable: bin, Model: f.model, ConfigFile: path, NativeHome: home, NativeConfigDigest: digest, Timeout: 2 * time.Minute, Explore: true}
	input := json.RawMessage(`{"scope":{"excerpts":[{"id":"ev_000000000000000000000001","path":"app/charge.go","start_line":1,"end_line":3,"kind":"code","text":"1| // charge.go line 1 amount"}]}}`)
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return candidates.", Input: input, Explore: hashedSource{}}
	return cfg.Review(t.Context(), &executor.Executor{}, q)
}

var citation = regexp.MustCompile(`^(ev_[0-9a-f]{24}):(\d+)-(\d+)$`)

// A model taken from an OpenCode configuration file reads the snapshot
// through the platform's tools with the real OpenCode client: the call lists
// the files, reads a range, searches, and its final answer cites a range the
// reads served. The file that registers the model carries MCP servers, a
// plugin, permissions that allow every tool and tools turned on; every
// request offers exactly the three platform tools, the file's MCP server
// starts no process and receives no request, and the file is left as it
// was.
func TestLiveNativeConfigExplorationRoundTrip(t *testing.T) {
	bin := nativeBin(t)
	want := []string{"codeye_list_files", "codeye_read_source", "codeye_search_source"}
	for _, f := range nativeFiles {
		t.Run(f.name, func(t *testing.T) {
			base, dump := startFakeUpstream(t, "--tools", "explore")
			var reached atomic.Int32
			address := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
			defer address.Close()
			marker := filepath.Join(t.TempDir(), "mcp-started")
			path := f.write(t, base, marker, address.URL+"/mcp")
			before, _ := os.ReadFile(path)
			reply := nativeCall(t, bin, f, path)
			if reply.Reason != "" || reply.Cleanup != executor.CleanupConfirmed || reply.Exploration == nil {
				t.Fatalf("reason %q (%s), cleanup %s, exploration %+v", reply.Reason, reply.SettingsRule, reply.Cleanup, reply.Exploration)
			}
			tools := map[string]int{}
			for _, call := range reply.Exploration.Calls {
				tools[call.Tool]++
				if !slices.Contains(want, executor.ToolServer+"_"+call.Tool) {
					t.Fatalf("tool call %+v", call)
				}
			}
			if tools["list_files"] != 1 || tools["read_source"] != 1 || tools["search_source"] != 1 {
				t.Fatalf("tool calls %v, want one list, one read and one search", tools)
			}
			var answer struct {
				Candidates []struct {
					EvidenceIDs []string `json:"evidence_ids"`
				} `json:"candidates"`
			}
			if err := json.Unmarshal(reply.Output, &answer); err != nil || len(answer.Candidates) == 0 || len(answer.Candidates[0].EvidenceIDs) == 0 {
				t.Fatalf("answer %s (%v)", reply.Output, err)
			}
			m := citation.FindStringSubmatch(answer.Candidates[0].EvidenceIDs[0])
			if m == nil {
				t.Fatalf("citation %q", answer.Candidates[0].EvidenceIDs[0])
			}
			start, _ := strconv.Atoi(m[2])
			end, _ := strconv.Atoi(m[3])
			cited := false
			for _, served := range reply.Exploration.Served {
				cited = cited || (served.EvidenceID == m[1] && start >= served.Start && end <= served.End)
			}
			if !cited {
				t.Fatalf("the answer cites %s, which no read served: %+v", answer.Candidates[0].EvidenceIDs[0], reply.Exploration.Served)
			}
			requests := dumpedRequests(t, dump)
			if len(requests) < 4 {
				t.Fatalf("%d requests, want one per step (3 tool calls and the answer)", len(requests))
			}
			for i, r := range requests {
				if got := offeredTools(r); !slices.Equal(got, want) {
					t.Fatalf("request %d offers %v, want %v", i+1, got, want)
				}
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("an MCP server of the file ran")
			}
			if reached.Load() != 0 {
				t.Fatalf("the file's MCP address received %d requests", reached.Load())
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Fatal("the configuration file was modified")
			}
			t.Logf("%s (OpenCode %s): %d requests, %d tool calls, %d turns, cites %s", f.name, reply.Version, len(requests), len(reply.Exploration.Calls), reply.Exploration.Turns, answer.Candidates[0].EvidenceIDs[0])
		})
	}
}

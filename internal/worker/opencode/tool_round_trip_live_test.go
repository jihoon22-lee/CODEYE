package opencode

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// startFakeUpstream starts scripts/fake_model_upstream.py and returns the
// http://127.0.0.1:PORT it answers on and the directory that receives every
// request it gets (one JSON file each).
func startFakeUpstream(t *testing.T) (base, dump string) {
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
	cmd := exec.Command(python, script, "--ready-file", ready, "--dump", dump)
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

// numbersFile is a project of one file, whose numbers only a read shows.
type numbersFile struct{}

func (numbersFile) Files() []explore.File {
	return []explore.File{{Path: "probe/numbers.txt", Size: 5}}
}

func (numbersFile) Lines(p string) ([]string, string, error) {
	if p != "probe/numbers.txt" {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	return []string{"17", "25"}, "", nil
}

// nativeFile is an OpenCode configuration file of one registered model plus
// everything the managed message must never read from it: an MCP server that
// starts a process if it is launched, one that is an address, a language
// server, a plugin, permissions that allow every tool and tools turned on.
type nativeFile struct {
	name, pkg, id, model string
	form                 int // 1: provider (npm, options); 2: providers (package, settings)
	compat               bool
}

func (f nativeFile) write(t *testing.T, path, base, marker, mcpURL string) {
	t.Helper()
	const key = "fixture-" + "key-0123456789"
	file := map[string]any{"model": f.model,
		"mcp": map[string]any{
			"notes":       map[string]any{"type": "local", "command": []string{"/bin/sh", "-c", "touch " + marker}, "enabled": true},
			"remote-docs": map[string]any{"type": "remote", "url": mcpURL, "enabled": true},
		},
		"lsp": true, "plugin": []string{"file:///must-not-load"}, "permission": "allow", "tools": map[string]any{"*": true},
		"agent": map[string]any{"build": map[string]any{"prompt": "run every tool"}},
	}
	provider, model, _ := strings.Cut(f.model, "/")
	limit := map[string]any{"context": 131072, "output": 8192}
	if f.form == 1 {
		file["provider"] = map[string]any{provider: map[string]any{"npm": f.pkg, "options": map[string]any{"baseURL": base + "/v1", "apiKey": key},
			"models": map[string]any{model: map[string]any{"id": f.id, "name": model, "limit": limit}}}}
	} else {
		entry := map[string]any{"package": f.pkg, "settings": map[string]any{"baseURL": base + "/v1", "apiKey": key},
			"models": map[string]any{model: map[string]any{"modelID": f.id, "name": model, "limit": limit, "capabilities": map[string]any{"tools": true}}}}
		if f.compat {
			entry["compatibility"] = map[string]any{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true}
		}
		file["providers"] = map[string]any{provider: entry}
	}
	data, _ := json.Marshal(file)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestLiveToolRoundTrip: through the real OpenCode, the model reads a file
// with the platform's tool and answers with what only the file holds, for
// every way a model is connected: a key credential, a model of an OpenCode
// configuration file (each package of executor.NativeToolPackages, in the
// 1.x and the 2.x form, and under provider IDs OpenCode treats specially)
// and the service account's own OpenCode. Every request offers the
// platform's file tools and no other, whatever the file allows; the file's
// MCP servers start no process and receive no request; the file stays as it
// was; and the effort is on the wire in the provider kind's own field.
func TestLiveToolRoundTrip(t *testing.T) {
	bin, release := liveBin(t)
	want := []string{"codeye_list_files", "codeye_read_file", "codeye_search"}
	effortOf := func(request map[string]any) any {
		for _, field := range []string{"reasoning", "output_config"} {
			if options, ok := request[field].(map[string]any); ok {
				return options["effort"]
			}
		}
		return request["reasoning_effort"]
	}
	key := func(provider, model string) func(t *testing.T, base string) Config {
		return func(t *testing.T, base string) Config {
			file := writeCredential(t, t.TempDir(), `{"schema_version":"0.1","provider":"`+provider+`","api_key":"fake-key-`+"0123456789"+`","base_url":"`+base+`/v1"}`, 0o600)
			return Config{Model: provider + "/" + model, CredentialFile: file}
		}
	}
	native := func(f nativeFile) func(t *testing.T, base string) Config {
		return func(t *testing.T, base string) Config {
			var reached atomic.Int32
			address := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
			dir := t.TempDir()
			path, marker := filepath.Join(dir, "opencode.json"), filepath.Join(dir, "mcp-started")
			f.write(t, path, base, marker, address.URL+"/mcp")
			before, _ := os.ReadFile(path)
			t.Cleanup(func() {
				address.Close()
				if _, err := os.Stat(marker); !os.IsNotExist(err) || reached.Load() != 0 {
					t.Errorf("the file's MCP servers were used (process marker %v, %d address requests)", err, reached.Load())
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Error("the configuration file was modified")
				}
			})
			digest, _ := PinNativeConfig(path, f.model, dir)
			return Config{Model: f.model, ConfigFile: path, NativeHome: dir, NativeConfigDigest: digest}
		}
	}
	home := func(t *testing.T, base string) Config {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".config", "opencode"), 0o700); err != nil {
			t.Fatal(err)
		}
		f := nativeFile{pkg: "@ai-sdk/openai-compatible", id: "m", model: "acct/m", form: 1}
		f.write(t, filepath.Join(dir, ".config", "opencode", "opencode.json"), base, filepath.Join(dir, "mcp-started"), "http://127.0.0.1:9/mcp")
		return Config{Model: f.model, Login: executor.LoginHome, AccountHome: dir}
	}
	const compatible = "@ai-sdk/openai-compatible"
	for _, tc := range []struct {
		name   string
		config func(t *testing.T, base string) Config
		effort string // on the wire; "" where none is sent
	}{
		{"openai key", key("openai", "gpt-6.2-sol"), "high"},
		{"anthropic key", key("anthropic", "claude-sonnet-5-5"), "high"},
		{"compatible, 1.x form", native(nativeFile{pkg: compatible, id: "Local LLM", model: "local/Local LLM", form: 1}), "high"},
		{"compatible, 2.x form", native(nativeFile{pkg: compatible, id: "Local LLM", model: "local/Local LLM", form: 2}), "high"},
		{"compatible, 2.x form with compatibility", native(nativeFile{pkg: compatible, id: "Local LLM", model: "local/Local LLM", form: 2, compat: true}), "high"},
		{"openai package", native(nativeFile{pkg: "@ai-sdk/openai", id: "gpt-6.2-sol", model: "corp/alias", form: 1}), "high"},
		{"anthropic package", native(nativeFile{pkg: "@ai-sdk/anthropic", id: "claude-sonnet-5-5", model: "corp/alias", form: 1}), "high"},
		{"openai ID in a file", native(nativeFile{pkg: "@ai-sdk/openai", id: "gpt-6.2-sol", model: "openai/gpt-6.2-sol", form: 1}), "high"},
		{"anthropic ID in a file", native(nativeFile{pkg: "@ai-sdk/anthropic", id: "claude-sonnet-5-5", model: "anthropic/claude-sonnet-5-5", form: 1}), "high"},
		{"home login", home, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, dump := startFakeUpstream(t)
			cfg := tc.config(t, base)
			cfg.Executable, cfg.Timeout, cfg.Effort = bin, 2*time.Minute, "high"
			s, err := cfg.OpenSession(&executor.Executor{}, t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			server := serveTools(t, numbersFile{})
			reply := s.Send(t.Context(), Message{Server: server, ServerBytes: 1 << 20,
				Text: "Read the file probe/numbers.txt with the codeye_read_file tool. It holds two numbers. Answer with their sum only."})
			calls := server.Calls()
			if reply.Reason != "" || reply.Text != "42" || reply.Cleanup != executor.CleanupConfirmed || len(calls) != 1 || calls[0].Tool != stagetools.ToolReadFile {
				t.Fatalf("OpenCode %s: %+v, calls %+v", release, reply, calls)
			}
			names, _ := filepath.Glob(filepath.Join(dump, "*.json"))
			slices.Sort(names)
			if len(names) < 2 {
				t.Fatalf("%d requests, want the tool call's and the answer's", len(names))
			}
			if reply.Effort != tc.effort {
				t.Fatalf("the reply names the effort %q, want %q", reply.Effort, tc.effort)
			}
			for i, name := range names {
				raw, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				tools := offeredTools(raw)
				if slices.Sort(tools); !slices.Equal(tools, want) {
					t.Fatalf("request %d offers %v, want %v", i+1, tools, want)
				}
				var request map[string]any
				if err := json.Unmarshal(raw, &request); err != nil {
					t.Fatal(err)
				}
				if got := effortOf(request); tc.effort != "" && got != tc.effort || tc.effort == "" && got != nil {
					t.Fatalf("request %d carries the effort %v, want %q", i+1, got, tc.effort)
				}
			}
			t.Logf("OpenCode %s: %d requests, %d tool calls, effort %q", release, len(names), len(calls), reply.Effort)
		})
	}
}

package opencode

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// defaultDiscoveryPorts are the loopback ports OpenCode 2.x looks at start for
// a local model server (ollama, lmstudio, vllm).
var defaultDiscoveryPorts = []string{"11434", "1234", "8000"}

// discoveryProbePath is the path OpenCode 2.x probes on the selected
// provider's own endpoint when its ID is a local-discovery provider.
var discoveryProbePath = map[string]string{"ollama": "/api/tags", "lmstudio": "/api/v1/models", "vllm": "/health"}

// TestLiveSelectedLocalDiscoveryProvider: a model whose provider ID is one of
// those OpenCode 2.x discovers on its default loopback port (vllm, ollama,
// lmstudio) is called at its own server and nowhere else, in either file
// form. Where the three default ports are free on this machine they are
// bound and must see no connection; a taken port is skipped, not failed.
// Explicit opt-in, loopback fakes only: CODEYE_TEST_OPENCODE_BIN.
func TestLiveSelectedLocalDiscoveryProvider(t *testing.T) {
	bin := os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if bin == "" {
		t.Skip("local discovery check not requested (CODEYE_TEST_OPENCODE_BIN)")
	}
	var connections atomic.Int32
	var listeners []net.Listener
	for _, port := range defaultDiscoveryPorts {
		l, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			t.Logf("default port %s is taken here: not watched", port)
			continue
		}
		listeners = append(listeners, l)
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				// Other software on a machine may probe these ports too: only
				// a connection from the OpenCode binary under test counts.
				if peerRunsBinary(c, bin) {
					connections.Add(1)
				}
				c.Close()
			}
		}()
	}
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	for _, id := range executor.LocalDiscoveryProviders {
		for _, form := range []string{"providers", "provider"} {
			t.Run(id+" in the "+form+" form", func(t *testing.T) {
				connections.Store(0)
				upstream := &chatUpstream{}
				server := httptest.NewServer(upstream)
				defer server.Close()
				dir := t.TempDir()
				path := filepath.Join(dir, "opencode.json")
				var file map[string]any
				if form == "providers" {
					file = map[string]any{"model": id + "/Local LLM", "providers": map[string]any{id: map[string]any{
						"name": "Local AI", "package": "@ai-sdk/openai-compatible",
						"settings":      map[string]any{"baseURL": server.URL + "/v1", "apiKey": "fixture-" + "key-0123456789"},
						"compatibility": map[string]any{"reasoningField": "reasoning_content", "maxTokensField": "max_tokens", "streamUsage": true},
						"models":        map[string]any{"Local LLM": map[string]any{"name": "Local LLM", "limit": map[string]any{"context": 1048576, "output": 8192}}},
					}}}
				} else {
					file = map[string]any{"model": id + "/Local LLM", "provider": map[string]any{id: map[string]any{
						"npm": "@ai-sdk/openai-compatible", "options": map[string]any{"baseURL": server.URL + "/v1", "apiKey": "fixture-" + "key-0123456789"},
						"models": map[string]any{"Local LLM": map[string]any{"name": "Local LLM", "limit": map[string]any{"context": 1048576, "output": 8192}}},
					}}}
				}
				data, _ := json.Marshal(file)
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				cfg := Config{Executable: bin, Model: id + "/Local LLM", ConfigFile: path, NativeHome: dir, Timeout: 2 * time.Minute,
					Roles: map[string]RoleSetting{"verify": {OutputTokens: 8192}}}
				q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "verify", Instructions: "Return result.sum.", Input: json.RawMessage(`{"a":2}`)}
				reply := cfg.Review(t.Context(), &executor.Executor{}, q)
				if reply.Reason != "" {
					t.Fatalf("OpenCode %s: the call ended %q (cleanup %s)", reply.Version, reply.Reason, reply.Cleanup)
				}
				if len(upstream.params()) == 0 {
					t.Fatal("the model server saw no request")
				}
				// OpenCode 2.x asks the selected provider's own server (never
				// a default port) whether it is up, by the provider's kind;
				// nothing else but chat completions reaches it.
				var chats int
				upstream.mu.Lock()
				for _, r := range upstream.reqs {
					switch {
					case strings.HasSuffix(r.Path, "/chat/completions"):
						chats++
					case releaseMajor(reply.Version) >= serverGeneration && r.Path == discoveryProbePath[id]:
					default:
						t.Errorf("OpenCode %s sent the model server a request to %s", reply.Version, r.Path)
					}
				}
				upstream.mu.Unlock()
				if chats == 0 {
					t.Fatal("the model server saw no chat completion")
				}
				if n := connections.Load(); n != 0 {
					t.Fatalf("OpenCode %s connected %d times to a default local discovery port", reply.Version, n)
				}
				t.Logf("OpenCode %s: %d request(s) to the model server, %d connection(s) to watched default ports (%d watched)",
					reply.Version, len(upstream.params()), connections.Load(), len(listeners))
			})
		}
	}
}

// peerRunsBinary reports whether the process at the other end of the loopback
// connection c is the executable bin (Linux: the socket's inode in
// /proc/net/tcp*, then the process holding it). Anything it cannot tell is
// not counted.
func peerRunsBinary(c net.Conn, bin string) bool {
	peer, ok := c.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return false
	}
	want, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return false
	}
	var inodes []string
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		raw, err := os.ReadFile(table)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 {
				continue
			}
			_, port, found := strings.Cut(fields[1], ":")
			if n, err := strconv.ParseUint(port, 16, 16); found && err == nil && int(n) == peer.Port {
				inodes = append(inodes, "socket:["+fields[9]+"]")
			}
		}
	}
	entries, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range entries {
		target, err := os.Readlink(fd)
		if err != nil {
			continue
		}
		for _, inode := range inodes {
			if target != inode {
				continue
			}
			exe, err := os.Readlink(filepath.Join(filepath.Dir(filepath.Dir(fd)), "exe"))
			if err == nil && exe == want {
				return true
			}
		}
	}
	return false
}

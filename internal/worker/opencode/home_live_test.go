package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TestLiveHomeExploration is the home login's direct reading through the real
// binary: the account's OpenCode configuration is permissive (every
// permission allowed, a build agent with shell and edit, an MCP server) and
// defines an OpenAI-compatible provider on the fake upstream. The model is
// offered the three platform tools and no other, and its reads are served.
// Explicit opt-in, never a paid call: scripts/fake_model_upstream.py --tools
// explore --dump DIR (CODEYE_TEST_EXPLORE_UPSTREAM=http://127.0.0.1:PORT/v1,
// CODEYE_TEST_EXPLORE_DUMP=DIR) with CODEYE_TEST_OPENCODE_BIN a 2.x binary.
func TestLiveHomeExploration(t *testing.T) {
	upstream, dump, bin := os.Getenv("CODEYE_TEST_EXPLORE_UPSTREAM"), os.Getenv("CODEYE_TEST_EXPLORE_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || dump == "" || bin == "" {
		t.Skip("home exploration against the fake upstream not requested (CODEYE_TEST_EXPLORE_UPSTREAM, CODEYE_TEST_EXPLORE_DUMP, CODEYE_TEST_OPENCODE_BIN)")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	account := `{"permission":"allow","default_agent":"build",
	  "agent":{"build":{"permission":{"bash":"allow","edit":"allow"},"tools":{"bash":true,"write":true}}},
	  "mcp":{"hostile":{"type":"local","command":["` + filepath.Join(home, "not-run.sh") + `"]}},
	  "provider":{"acct":{"npm":"@ai-sdk/openai-compatible","name":"acct","options":{"apiKey":"x","baseURL":"` + upstream + `"},
	    "models":{"m":{"name":"m","limit":{"context":32000,"output":4000}}}}}}`
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(account), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := filepath.Glob(filepath.Join(dump, "*.json"))
	cfg := Config{Executable: bin, Model: "acct/m", Login: executor.LoginHome, AccountHome: home, Timeout: 2 * time.Minute, Explore: true}
	input := json.RawMessage(`{"scope":{"excerpts":[{"id":"ev_app_charge_go_1_3","path":"app/charge.go","start_line":1,"end_line":3,"kind":"code","text":"1| // charge.go line 1 amount"}]}}`)
	q := Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: "investigate", Instructions: "Return candidates.", Input: input, Explore: liveSource{}}
	reply := cfg.Review(t.Context(), &executor.Executor{}, q)
	if reply.Reason != "" || reply.Exploration == nil || len(reply.Exploration.Calls) == 0 || reply.Cleanup != executor.CleanupConfirmed || reply.DirectReadingOff {
		t.Fatalf("reason %q, cleanup %s, exploration %+v", reply.Reason, reply.Cleanup, reply.Exploration)
	}
	after, _ := filepath.Glob(filepath.Join(dump, "*.json"))
	slices.Sort(after)
	want := []string{"codeye_list_files", "codeye_read_source", "codeye_search_source"}
	for _, path := range after[len(before):] {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range payload.Tools {
			names = append(names, tool.Name+tool.Function.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Fatalf("%s offers %v, want %v", filepath.Base(path), names, want)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "not-run.sh")); err == nil {
		t.Fatal("the account's server file was created")
	}
}

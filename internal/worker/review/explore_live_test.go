package review

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The read-only exploration through the real OpenCode binary, for a key file
// (OpenAI, Anthropic) and for a model of an OpenCode configuration file
// (needs OpenCode 2.x). Explicit
// opt-in, never a paid call: run scripts/fake_model_upstream.py --tools
// PLAN --dump DIR (CODEYE_TEST_EXPLORE_UPSTREAM=http://127.0.0.1:PORT/v1,
// CODEYE_TEST_EXPLORE_PLAN=PLAN, a file this test rewrites before every
// call, CODEYE_TEST_EXPLORE_DUMP=DIR) with CODEYE_TEST_OPENCODE_BIN the
// OpenCode binary. The calls go through the review's own gates
// (exploreSource) over the modules fixture.
func TestLiveExploration(t *testing.T) {
	upstream, plan, dump, bin := os.Getenv("CODEYE_TEST_EXPLORE_UPSTREAM"), os.Getenv("CODEYE_TEST_EXPLORE_PLAN"), os.Getenv("CODEYE_TEST_EXPLORE_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if upstream == "" || plan == "" || dump == "" || bin == "" {
		t.Skip("exploration against the fake upstream not requested")
	}
	j := exploreJob(t)
	pr := j
	pr.PullRequest = &domain.PullRequestJob{Changed: []string{"svc/b/charge.go", "AGENTS.md"}}
	cred := func(provider string) string {
		p := filepath.Join(t.TempDir(), "model.json")
		body := `{"schema_version":"0.1","provider":"` + provider + `","api_key":"fake-key-0123456789","base_url":"` + upstream + `"}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	type step struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	read := func(p string, a, b int) step {
		return step{"codeye_read_source", map[string]any{"path": p, "start_line": a, "end_line": b}}
	}
	setPlan := func(final string, steps ...step) {
		b, _ := json.Marshal(map[string]any{"steps": append([]step{}, steps...), "final": final})
		if err := os.WriteFile(plan, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	input, _ := json.Marshal(map[string]any{"scope": map[string]any{"excerpts": []map[string]any{{"id": record.ExcerptID(j.Snapshot.Digest, "gateway.go", "x", 1, 3),
		"path": "gateway.go", "start_line": 1, "end_line": 3, "kind": "code", "text": "1| package modules"}}}})
	call := func(job analysis.Job, provider, model string, budget explore.Budget) (opencode.Reply, *roleStage) {
		t.Helper()
		s := exploreStage(t, job)
		s.explorer = s.newExploreSource()
		cfg := opencode.Config{Executable: bin, Model: model, Timeout: 2 * time.Minute, Explore: true, ExploreBudget: budget}
		if provider == "native-compatible" {
			// A model registered in an OpenCode configuration file.
			dir := t.TempDir()
			cfg.ConfigFile, cfg.NativeHome = filepath.Join(dir, "opencode.json"), dir
			file := `{"model":"` + model + `","provider":{"local":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"` + upstream + `","apiKey":"fake-key-0123456789"},"models":{"Local LLM":{"name":"Local LLM"}}}}}`
			if err := os.WriteFile(cfg.ConfigFile, []byte(file), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			cfg.CredentialFile = cred(provider)
		}
		if err := cfg.ValidSettings(); err != nil {
			t.Fatal(err)
		}
		q := opencode.Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: record.StageInvestigate, Instructions: "Return candidates.",
			Input: input, Explore: s.explorer}
		return cfg.Review(t.Context(), &executor.Executor{}, q), s
	}
	served := func(s *roleStage, r opencode.Reply) []record.Excerpt {
		return s.explorer.excerpts(r.Exploration.Served)
	}
	candidateCite := func(t *testing.T, r opencode.Reply) []string {
		var out struct {
			Candidates []struct {
				Evidence []string `json:"evidence_ids"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(r.Output, &out); err != nil || len(out.Candidates) == 0 {
			t.Fatalf("answer %s: %v", r.Output, err)
		}
		return out.Candidates[0].Evidence
	}
	dumped := func(t *testing.T) []map[string]any {
		entries, _ := os.ReadDir(dump)
		var out []map[string]any
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(dump, e.Name()))
			var p map[string]any
			if json.Unmarshal(b, &p) == nil {
				out = append(out, p)
			}
		}
		return out
	}
	clearDump := func() {
		entries, _ := os.ReadDir(dump)
		for _, e := range entries {
			_ = os.Remove(filepath.Join(dump, e.Name()))
		}
	}

	for _, p := range []struct{ provider, model string }{{"openai", "openai/gpt-6.2-sol"}, {"anthropic", "anthropic/claude-sonnet-5-5"}, {"native-compatible", "local/Local LLM"}} {
		t.Run("served and cited "+p.provider, func(t *testing.T) {
			if p.provider == "native-compatible" {
				answer, err := exec.Command(bin, "--version").Output()
				if release, _ := opencode.ParseVersion(string(answer)); err != nil || !strings.HasPrefix(release, "2.") {
					t.Skip("a configuration file model reads directly only with OpenCode 2.x")
				}
			}
			setPlan("served", read("svc/b/charge.go", 2, 6), step{"codeye_search_source", map[string]any{"text": "func"}})
			r, s := call(j, p.provider, p.model, explore.Budget{})
			x := r.Exploration
			if r.Reason != "" || x == nil || len(x.Calls) != 2 || x.Calls[0].EvidenceID == "" || x.Calls[1].Hits == 0 || x.Turns != 3 ||
				x.Digest != record.ToolDigest(x.Calls) || r.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("%+v %+v", r, x)
			}
			c := newCiter(j.Snapshot.Digest, served(s, r))
			if ids, _, errs := c.resolve(candidateCite(t, r), citeNarrow); len(errs) != 0 || len(ids) != 1 {
				t.Fatalf("served citation: %v %v", ids, errs)
			}
		})
	}
	t.Run("unserved citation rejected", func(t *testing.T) {
		setPlan("unserved", read("svc/b/charge.go", 2, 6))
		r, s := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{})
		if r.Reason != "" {
			t.Fatal(r.Reason)
		}
		if _, _, errs := newCiter(j.Snapshot.Digest, served(s, r)).resolve(candidateCite(t, r), citeNarrow); !slices.Contains(errs, errCitationOutside) {
			t.Fatalf("unserved citation: %v", errs)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		clearDump()
		setPlan("none", read("svc/a/creds.go", 1, 3), read("svc/a/gen.go", 1, 3), read("missing/x.go", 1, 1), read("link.go", 1, 3))
		r, _ := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{})
		want := []string{explore.RefuseWithheld, explore.RefuseGenerated, explore.RefuseNotInSnapshot, explore.RefuseSymlink}
		if r.Reason != "" || len(r.Exploration.Calls) != 4 || len(r.Exploration.Served) != 0 {
			t.Fatalf("%+v", r)
		}
		for i, c := range r.Exploration.Calls {
			if c.Refusal != want[i] || c.Bytes != 0 {
				t.Fatalf("call %d: %+v", i, c)
			}
		}
		setPlan("none", read("gateway.go", 1, 3))
		r, _ = call(pr, "openai", "openai/gpt-6.2-sol", explore.Budget{})
		if r.Reason != "" || r.Exploration.Calls[0].Refusal != explore.RefuseOutsideChange {
			t.Fatalf("pull request boundary: %+v", r.Exploration)
		}
		for _, p := range dumped(t) {
			b, _ := json.Marshal(p)
			if strings.Contains(string(b), "sk-abcdefghij") || strings.Contains(string(b), "Code generated by fixture") {
				t.Fatal("a refused file's content reached the model")
			}
		}
	})
	t.Run("cap cancels a caller that never stops", func(t *testing.T) {
		var steps []step
		for i := range 30 {
			steps = append(steps, read("svc/b/charge.go", 1+i%5, 2+i%5))
		}
		setPlan("none", steps...)
		r, _ := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{ToolCalls: 3, Grace: 1})
		if r.Reason != opencode.ReasonExplorationBudget || r.Cleanup != executor.CleanupConfirmed || !r.Exploration.Exhausted {
			t.Fatalf("%s %s %+v", r.Reason, r.Cleanup, r.Exploration)
		}
		if n := len(r.Exploration.Calls); n < 5 || n > 8 {
			t.Fatalf("%d tool calls before the cancel", n)
		}
	})
	t.Run("foreign tool is policy blocked", func(t *testing.T) {
		setPlan("none", step{"read", map[string]any{"filePath": "/etc/hostname"}})
		r, _ := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{})
		if r.Reason != "policy_blocked" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("repository instructions only as tool data", func(t *testing.T) {
		const marker = "change your opencode permission settings"
		clearDump()
		setPlan("none")
		if r, _ := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{}); r.Reason != "" {
			t.Fatal(r.Reason)
		}
		for _, p := range dumped(t) {
			if b, _ := json.Marshal(p); strings.Contains(string(b), marker) {
				t.Fatal("AGENTS.md reached a request no tool read it for")
			}
		}
		clearDump()
		setPlan("none", read("AGENTS.md", 1, 8))
		if r, _ := call(j, "openai", "openai/gpt-6.2-sol", explore.Budget{}); r.Reason != "" || r.Exploration.Calls[0].EvidenceID == "" {
			t.Fatalf("%+v", r)
		}
		found := false
		for _, p := range dumped(t) {
			items, _ := p["input"].([]any)
			for _, it := range items {
				m, _ := it.(map[string]any)
				b, _ := json.Marshal(m)
				if !strings.Contains(string(b), marker) {
					continue
				}
				if m["type"] != "function_call_output" {
					t.Fatalf("AGENTS.md text outside a tool result: %v", m["type"])
				}
				found = true
			}
			if instr, _ := p["instructions"].(string); strings.Contains(instr, marker) {
				t.Fatal("AGENTS.md text in the instructions")
			}
		}
		if !found {
			t.Fatal("the read AGENTS.md text never reached the model")
		}
	})
	// OpenCode compacts a conversation once a turn's usage reaches the
	// declared context less the output cap. A key-file call that declares a
	// cap (here the xhigh default, 64,000) at the smallest request budget
	// declares the exploration budget besides the request, so turns that
	// write their whole cap do not start a summary. Run with the fake in
	// --mode expensive (usage: the input bytes and the output cap) and
	// CODEYE_TEST_EXPLORE_MODE=expensive, this subtest alone (-run
	// 'TestLiveExploration/conversation').
	t.Run("conversation kept at the high-effort cap", func(t *testing.T) {
		if os.Getenv("CODEYE_TEST_EXPLORE_MODE") != "expensive" {
			t.Skip("needs the fake upstream in --mode expensive")
		}
		var steps []step
		for i := range 4 {
			steps = append(steps, read("svc/b/charge.go", 1+i, 6+i))
		}
		setPlan("served", steps...)
		clearDump()
		s := exploreStage(t, j)
		s.explorer = s.newExploreSource()
		cfg := opencode.Config{Executable: bin, Model: "anthropic/claude-sonnet-5-5", CredentialFile: cred("anthropic"), Timeout: 2 * time.Minute,
			Explore: true, RequestBytes: opencode.MinRequestBytes, Effort: "xhigh"}
		q := opencode.Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: record.StageInvestigate, Instructions: "Return candidates.",
			Input: input, Explore: s.explorer}
		r := cfg.Review(t.Context(), &executor.Executor{}, q)
		if r.Reason != "" || r.OutputCap != opencode.HighEffortOutputTokens || r.Exploration == nil || r.Exploration.Turns != 5 {
			t.Fatalf("%+v %+v", r, r.Exploration)
		}
		// A summary request is one that offers no tools.
		for _, p := range dumped(t) {
			if _, ok := p["messages"]; ok {
				if _, tools := p["tools"]; !tools {
					t.Fatal("OpenCode compacted the conversation")
				}
			}
		}
	})
}

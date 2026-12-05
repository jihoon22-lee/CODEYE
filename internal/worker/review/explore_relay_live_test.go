package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The read-only exploration through the evaluation relay's Messages front,
// with the real OpenCode binary. Explicit opt-in, never a paid call: run
// scripts/fake_model_upstream.py --tools PLAN --dump DIR
// (CODEYE_TEST_FRONT_FAKE=http://127.0.0.1:PORT, CODEYE_TEST_FRONT_PLAN=PLAN,
// a file this test rewrites before every call, CODEYE_TEST_FRONT_DUMP=DIR)
// with CODEYE_TEST_OPENCODE_BIN the OpenCode binary and python3 on PATH.
// The test starts its own relays (scripts/model_budget_relay.py
// --test-upstream --messages-front, a fresh test ledger each) in front of
// the fake, so a ledger holds only the turns of its subtest. Linux and
// macOS only (the relay locks its ledger with fcntl).
func TestLiveExplorationThroughTheRelay(t *testing.T) {
	fake, plan, dump, bin := os.Getenv("CODEYE_TEST_FRONT_FAKE"), os.Getenv("CODEYE_TEST_FRONT_PLAN"), os.Getenv("CODEYE_TEST_FRONT_DUMP"), os.Getenv("CODEYE_TEST_OPENCODE_BIN")
	if fake == "" || plan == "" || dump == "" || bin == "" {
		t.Skip("exploration through the relay against the fake upstream not requested")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	relayScript, _ := filepath.Abs(filepath.Join("..", "..", "..", "scripts", "model_budget_relay.py"))
	const model = "claude-sonnet-5-5"
	leakText := "zebra marmalade window"
	j := modulesJob(t, func(root string) {
		writeFile(t, root, "svc/c/note.go", "package c\n\n// "+leakText+"\nfunc Note() {}\n")
	})

	startRelay := func(t *testing.T, extra ...string) (ready, ledger string) {
		t.Helper()
		dir := t.TempDir()
		ready, ledger = filepath.Join(dir, "ready.json"), filepath.Join(dir, "ledger.jsonl")
		args := append([]string{relayScript, "--ready-file", ready, "--ledger", ledger, "--model", model, "--test-upstream", fake,
			"--messages-front"}, extra...)
		cmd := exec.Command(python, args...)
		for _, kv := range os.Environ() {
			if k, _, _ := strings.Cut(kv, "="); k != "ANTHROPIC_API_KEY" && k != "CLAUDE_API_KEY" && k != "OPENAI_API_KEY" {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		deadline := time.Now().Add(20 * time.Second)
		for {
			if info, err := os.Stat(ready); err == nil && info.Size() > 0 {
				return ready, ledger
			}
			if time.Now().After(deadline) {
				t.Fatalf("relay not ready: %s", stderr.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	records := func(t *testing.T, ledger string) []map[string]any {
		t.Helper()
		raw, err := os.ReadFile(ledger)
		if err != nil {
			t.Fatal(err)
		}
		var out []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var r map[string]any
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		return out
	}
	ofType := func(rs []map[string]any, kind string) []map[string]any {
		var out []map[string]any
		for _, r := range rs {
			if r["type"] == kind {
				out = append(out, r)
			}
		}
		return out
	}
	// settled waits until every reservation of the ledger is settled: a
	// cancelled call's last request still completes at the relay.
	settled := func(t *testing.T, ledger string) []map[string]any {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for {
			rs := records(t, ledger)
			if len(ofType(rs, "reserve")) == len(ofType(rs, "settle")) {
				return rs
			}
			if time.Now().After(deadline) {
				t.Fatal("a reservation never settled")
			}
			time.Sleep(100 * time.Millisecond)
		}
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
	dumped := func() []string {
		entries, _ := os.ReadDir(dump)
		var out []string
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				out = append(out, filepath.Join(dump, e.Name()))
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
	payload := func(t *testing.T, path string) map[string]any {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	headers := func(t *testing.T, path string) map[string]string {
		b, err := os.ReadFile(strings.TrimSuffix(path, ".json") + ".headers")
		if err != nil {
			t.Fatal(err)
		}
		var h map[string]string
		if err := json.Unmarshal(b, &h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	input, _ := json.Marshal(map[string]any{"scope": map[string]any{"excerpts": []map[string]any{{"id": record.ExcerptID(j.Snapshot.Digest, "gateway.go", "x", 1, 3),
		"path": "gateway.go", "start_line": 1, "end_line": 3, "kind": "code", "text": "1| package modules"}}}})
	roles := map[string]opencode.RoleSetting{"investigate": {OutputTokens: 4096}}
	call := func(job analysis.Job, cfg opencode.Config) (opencode.Reply, *roleStage) {
		t.Helper()
		s := exploreStage(t, job)
		s.explorer = s.newExploreSource()
		cfg.Executable, cfg.Timeout, cfg.Explore = bin, 2*time.Minute, true
		if err := cfg.ValidSettings(); err != nil {
			t.Fatal(err)
		}
		q := opencode.Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: record.StageInvestigate, Instructions: "Return candidates.",
			Input: input, Explore: s.explorer}
		return cfg.Review(t.Context(), &executor.Executor{}, q), s
	}
	// plainCall is a review call that does not explore.
	plainCall := func(cfg opencode.Config) opencode.Reply {
		t.Helper()
		cfg.Executable, cfg.Timeout = bin, 2*time.Minute
		if err := cfg.ValidSettings(); err != nil {
			t.Fatal(err)
		}
		q := opencode.Request{Scratch: t.TempDir(), SnapshotDigest: strings.Repeat("0", 64), Role: record.StageInvestigate, Instructions: "Return candidates.",
			Input: input}
		return cfg.Review(t.Context(), &executor.Executor{}, q)
	}
	viaRelay := func(ready string, budget explore.Budget) opencode.Config {
		return opencode.Config{Model: "codeye-gateway/" + model, RelayFile: ready, ExploreBudget: budget, Roles: roles}
	}
	num := func(v any) int64 { f, _ := v.(float64); return int64(f) }

	var relayed map[string]any
	var relayedHeaders map[string]string
	t.Run("a read and a search, one ledger entry per turn", func(t *testing.T) {
		ready, ledger := startRelay(t)
		clearDump()
		setPlan("served", read("svc/b/charge.go", 2, 6), step{"codeye_search_source", map[string]any{"text": "func"}})
		r, s := call(j, viaRelay(ready, explore.Budget{}))
		x := r.Exploration
		if r.Reason != "" || x == nil || len(x.Calls) != 2 || x.Calls[0].EvidenceID == "" || x.Calls[1].Hits == 0 || x.Turns != 3 ||
			x.Digest != record.ToolDigest(x.Calls) || r.Cleanup != executor.CleanupConfirmed || r.Effort != "" {
			t.Fatalf("%+v %+v", r, x)
		}
		c := newCiter(j.Snapshot.Digest, s.explorer.excerpts(x.Served))
		var answer struct {
			Candidates []struct {
				Evidence []string `json:"evidence_ids"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(r.Output, &answer); err != nil || len(answer.Candidates) == 0 {
			t.Fatalf("answer %s", r.Output)
		}
		if ids, _, errs := c.resolve(answer.Candidates[0].Evidence, citeNarrow); len(errs) != 0 || len(ids) != 1 {
			t.Fatalf("served citation: %v %v", ids, errs)
		}
		rs := settled(t, ledger)
		reserves, settles := ofType(rs, "reserve"), ofType(rs, "settle")
		files := dumped()
		if len(reserves) != 3 || len(settles) != 3 || len(files) != 3 {
			t.Fatalf("%d reserves, %d settles, %d upstream requests", len(reserves), len(settles), len(files))
		}
		conversation := reserves[0]["conversation"]
		var tokens [4]int64
		for i, res := range reserves {
			if res["api"] != "messages" || res["conversation"] != conversation || num(res["turn"]) != int64(i+1) || res["role_hint"] != "investigate" ||
				res["effort"] != nil || res["effort_source"] != "absent" || num(res["output_cap"]) != 4096 {
				t.Fatalf("reserve %d: %v", i, res)
			}
			st := settles[i]
			detail, _ := st["detail"].(map[string]any)
			kinds, _ := detail["tokens"].(map[string]any)
			if st["status"] != "ok" || kinds == nil || num(st["charged_microusd"]) > num(res["reserved_microusd"]) {
				t.Fatalf("settle %d: %v", i, st)
			}
			// Each kind at its own rate (nanoUSD per token, Sonnet 5.5).
			nano := num(kinds["input"])*2000 + num(kinds["cache_write"])*2500 + num(kinds["cache_read"])*100 + num(kinds["output"])*10000
			if num(st["charged_microusd"]) != (nano+999)/1000 {
				t.Fatalf("turn %d charged %v for %v", i+1, st["charged_microusd"], kinds)
			}
			for k, kind := range []string{"input", "cache_write", "cache_read", "output"} {
				tokens[k] += num(kinds[kind])
			}
			wantStop := "tool_use"
			if i == 2 {
				wantStop = "end_turn"
			}
			if detail["stop_reason"] != wantStop {
				t.Fatalf("turn %d stop %v", i+1, detail["stop_reason"])
			}
		}
		if tokens[1] == 0 || tokens[2] == 0 {
			t.Fatalf("no cache write or read over the conversation: %v", tokens)
		}
		// What the upstream received on the last turn: the tools, the tool
		// results, the thinking blocks of earlier turns with their
		// signatures, the cache breakpoints, the betas.
		last := payload(t, files[2])
		relayed, relayedHeaders = last, headers(t, files[2])
		var signatures []string
		var results int
		marks := 0
		for _, m := range last["messages"].([]any) {
			msg := m.(map[string]any)
			blocks, _ := msg["content"].([]any)
			for _, b := range blocks {
				block := b.(map[string]any)
				if block["type"] == "thinking" {
					signatures = append(signatures, block["signature"].(string))
				}
				if block["type"] == "tool_result" {
					results++
				}
				if _, ok := block["cache_control"]; ok {
					marks++
				}
			}
		}
		// OpenCode 1.x marks two message blocks; 2.x moves one of the two
		// breakpoints to the last tool. Either way the turn carries two.
		toolMarks := 0
		for _, tool := range last["tools"].([]any) {
			if _, ok := tool.(map[string]any)["cache_control"]; ok {
				toolMarks++
			}
		}
		if len(signatures) != 2 || results != 2 || marks+toolMarks != 2 || len(last["tools"].([]any)) != 3 {
			t.Fatalf("last turn: signatures %v, results %d, breakpoints %d in messages and %d in tools", signatures, results, marks, toolMarks)
		}
		for _, sig := range signatures {
			if !strings.HasPrefix(sig, "fake-signature-") {
				t.Fatalf("signature changed: %q", sig)
			}
		}
		if h := relayedHeaders["anthropic-beta"]; !strings.Contains(h, "thinking-binding-controls-2026-08-01") {
			t.Fatalf("beta header not forwarded: %v", relayedHeaders)
		}
		// The role names no effort, so the request names none.
		if config, named := last["output_config"]; named {
			t.Fatalf("output_config %v", config)
		}
		t.Logf("tokens input %d, cache write %d, cache read %d, output %d; product usage %+v", tokens[0], tokens[1], tokens[2], tokens[3], r.Usage)
	})

	t.Run("the request equals a direct Anthropic call's", func(t *testing.T) {
		if relayed == nil {
			t.Skip("the relayed conversation did not run")
		}
		clearDump()
		setPlan("served", read("svc/b/charge.go", 2, 6), step{"codeye_search_source", map[string]any{"text": "func"}})
		cred := filepath.Join(t.TempDir(), "model.json")
		body := `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"` + fake + `/v1"}`
		if err := os.WriteFile(cred, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		r, _ := call(j, opencode.Config{Model: "anthropic/" + model, CredentialFile: cred, Roles: roles})
		files := dumped()
		if r.Reason != "" || len(files) != 3 {
			t.Fatalf("direct call: %+v, %d requests", r, len(files))
		}
		direct, directHeaders := payload(t, files[2]), headers(t, files[2])
		shape := func(p map[string]any) map[string]any {
			out := map[string]any{}
			for k, v := range p {
				switch k {
				case "system", "messages":
				default:
					out[k] = v
				}
			}
			var blocks [][]string
			for _, m := range p["messages"].([]any) {
				var kinds []string
				for _, b := range m.(map[string]any)["content"].([]any) {
					block := b.(map[string]any)
					kind := block["type"].(string)
					if _, ok := block["cache_control"]; ok {
						kind += "+cache"
					}
					kinds = append(kinds, kind)
				}
				blocks = append(blocks, kinds)
			}
			out["blocks"] = blocks
			var sys []bool
			for _, b := range p["system"].([]any) {
				_, ok := b.(map[string]any)["cache_control"]
				sys = append(sys, ok)
			}
			out["system_breakpoints"] = sys
			return out
		}
		a, _ := json.Marshal(shape(relayed))
		b, _ := json.Marshal(shape(direct))
		if !bytes.Equal(a, b) {
			t.Fatalf("relayed request\n%s\ndirect request\n%s", a, b)
		}
		for _, h := range []string{"anthropic-beta", "anthropic-version"} {
			if relayedHeaders[h] != directHeaders[h] {
				t.Fatalf("%s: relayed %q direct %q", h, relayedHeaders[h], directHeaders[h])
			}
		}
	})

	t.Run("a call that does not explore goes through the front as a direct Anthropic call", func(t *testing.T) {
		ready, ledger := startRelay(t)
		clearDump()
		setPlan("served")
		r := plainCall(opencode.Config{Model: "codeye-gateway/" + model, RelayFile: ready, Roles: roles})
		files := dumped()
		if r.Reason != "" || r.Effort != "" || r.Exploration != nil || len(files) != 1 {
			t.Fatalf("relayed call: %+v, %d requests", r, len(files))
		}
		relayedBody, relayedHdr := payload(t, files[0]), headers(t, files[0])
		rs := settled(t, ledger)
		reserves := ofType(rs, "reserve")
		if len(reserves) != 1 || reserves[0]["api"] != "messages" || num(reserves[0]["turn"]) != 1 || reserves[0]["effort_source"] != "absent" ||
			reserves[0]["role_hint"] != "investigate" || ofType(rs, "settle")[0]["status"] != "ok" {
			t.Fatalf("ledger %v", rs)
		}
		clearDump()
		cred := filepath.Join(t.TempDir(), "model.json")
		body := `{"schema_version":"0.1","provider":"anthropic","api_key":"fake-key-0123456789","base_url":"` + fake + `/v1"}`
		if err := os.WriteFile(cred, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		d := plainCall(opencode.Config{Model: "anthropic/" + model, CredentialFile: cred, Roles: roles})
		files = dumped()
		if d.Reason != "" || len(files) != 1 {
			t.Fatalf("direct call: %+v, %d requests", d, len(files))
		}
		directBody, directHdr := payload(t, files[0]), headers(t, files[0])
		if _, named := relayedBody["output_config"]; named {
			t.Fatalf("relayed output_config %v", relayedBody["output_config"])
		}
		// Two calls differ only in their per-call workspace (its paths and
		// the proof the attachment carries) and in the provider part of the
		// model ID OpenCode's system prompt names.
		perCall := regexp.MustCompile(`[0-9a-f]{64}|` + regexp.QuoteMeta(os.TempDir()) + `[^"\\\s]*`)
		normal := func(p map[string]any) string {
			b, _ := json.Marshal(p)
			s := strings.ReplaceAll(string(b), executor.GatewayProvider+"/"+model, "anthropic/"+model)
			// OpenCode 2.x names the provider ID on a line of its own.
			s = strings.ReplaceAll(s, "Provider ID: "+executor.GatewayProvider, "Provider ID: anthropic")
			return perCall.ReplaceAllString(s, "<per-call>")
		}
		if a, b := normal(relayedBody), normal(directBody); a != b {
			t.Fatalf("relayed request\n%s\ndirect request\n%s", a, b)
		}
		for _, h := range []string{"anthropic-beta", "anthropic-version", "content-type", "accept"} {
			if relayedHdr[h] != directHdr[h] {
				t.Fatalf("%s: relayed %q direct %q", h, relayedHdr[h], directHdr[h])
			}
		}
	})

	t.Run("the platform cap cancels a caller that never stops", func(t *testing.T) {
		ready, ledger := startRelay(t)
		clearDump()
		var steps []step
		for i := range 30 {
			steps = append(steps, read("svc/b/charge.go", 1+i%5, 2+i%5))
		}
		setPlan("none", steps...)
		r, _ := call(j, viaRelay(ready, explore.Budget{ToolCalls: 3, Grace: 1}))
		if r.Reason != opencode.ReasonExplorationBudget || r.Cleanup != executor.CleanupConfirmed || !r.Exploration.Exhausted {
			t.Fatalf("%s %s %+v", r.Reason, r.Cleanup, r.Exploration)
		}
		rs := settled(t, ledger)
		reserves := ofType(rs, "reserve")
		if n := len(dumped()); len(reserves) != n || n < 5 {
			t.Fatalf("%d ledger entries for %d upstream requests", len(reserves), n)
		}
		for i, res := range reserves {
			if num(res["turn"]) != int64(i+1) {
				t.Fatalf("turn %d: %v", i+1, res["turn"])
			}
		}
		t.Logf("%d tool calls, %d turns spent", len(r.Exploration.Calls), len(reserves))
	})

	t.Run("a forbidden phrase in a tool result is refused before spending", func(t *testing.T) {
		list := filepath.Join(t.TempDir(), "forbidden.json")
		doc := `{"schema":"codeye-forbidden-phrases","version":1,"normalization":"codeye-words-v1","entries":[{"id":"planted-1","text":"` + leakText + `","mode":"words"}]}`
		if err := os.WriteFile(list, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		ready, ledger := startRelay(t, "--forbidden-phrases", list)
		clearDump()
		setPlan("none", read("svc/c/note.go", 1, 4))
		r, _ := call(j, viaRelay(ready, explore.Budget{}))
		if r.Reason == "" || r.Exploration == nil || len(r.Exploration.Calls) != 1 {
			t.Fatalf("%+v", r)
		}
		rs := settled(t, ledger)
		if len(ofType(rs, "reserve")) != 1 || len(ofType(rs, "blocked")) != 1 || len(dumped()) != 1 {
			t.Fatalf("ledger %v, %d upstream requests", rs, len(dumped()))
		}
		for _, f := range dumped() {
			if b, _ := os.ReadFile(f); bytes.Contains(b, []byte(leakText)) {
				t.Fatal("the planted text reached the upstream")
			}
		}
	})

	t.Run("a tool definition other than the platform's is refused before spending", func(t *testing.T) {
		ready, ledger := startRelay(t)
		clearDump()
		var desc struct {
			BaseURL string `json:"base_url"`
			Token   string `json:"token"`
		}
		b, _ := os.ReadFile(ready)
		_ = json.Unmarshal(b, &desc)
		body := `{"model":"` + model + `","max_tokens":1024,"output_config":{"effort":"medium"},"messages":[{"role":"user","content":"Role: investigate"}],` +
			`"tools":[{"name":"bash","input_schema":{"type":"object"}}]}`
		req, _ := http.NewRequest("POST", desc.BaseURL+"/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", desc.Token)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("X-Opencode-Session-Id", "ses_live0123456789")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		rs := records(t, ledger)
		if resp.StatusCode != 400 || e.Error.Code != "tool_not_allowed" || len(ofType(rs, "reserve")) != 0 || len(ofType(rs, "rejected")) != 1 || len(dumped()) != 0 {
			t.Fatalf("status %d %q, ledger %v", resp.StatusCode, e.Error.Code, rs)
		}
	})

	t.Run("the hard cap refuses mid-conversation and the call fails with its turns recorded", func(t *testing.T) {
		// A first conversation sizes the turns; the second runs under a
		// cap that holds the first turn and not the second.
		ready, ledger := startRelay(t)
		setPlan("none", read("svc/b/charge.go", 1, 5))
		if r, _ := call(j, viaRelay(ready, explore.Budget{})); r.Reason != "" {
			t.Fatalf("sizing call: %+v", r)
		}
		rs := settled(t, ledger)
		reserves, settles := ofType(rs, "reserve"), ofType(rs, "settle")
		first, second, charged := num(reserves[0]["reserved_microusd"]), num(reserves[1]["reserved_microusd"]), num(settles[0]["charged_microusd"])
		capMicro := first + (charged+second-first)/2
		if capMicro < first || capMicro >= charged+second {
			t.Fatalf("no cap between the turns: %d %d %d", first, charged, second)
		}
		ready, ledger = startRelay(t, "--budget-usd", fmt.Sprintf("%d.%06d", capMicro/1_000_000, capMicro%1_000_000))
		clearDump()
		r, _ := call(j, viaRelay(ready, explore.Budget{}))
		if r.Reason == "" || r.Exploration == nil || len(r.Exploration.Calls) != 1 {
			t.Fatalf("%+v %+v", r, r.Exploration)
		}
		rs = settled(t, ledger)
		refused := ofType(rs, "refused")
		if len(ofType(rs, "reserve")) != 1 || len(refused) != 1 || refused[0]["code"] != "budget_exhausted" || num(refused[0]["turn"]) != 2 || len(dumped()) != 1 {
			t.Fatalf("ledger %v", rs)
		}
		t.Logf("failed call reason %s, %d turns seen, ledger refused turn %v", r.Reason, r.Exploration.Turns, refused[0]["turn"])
	})
}

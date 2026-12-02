package explore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// fakeSource serves fixed files; refused maps a path to its refusal code.
type fakeSource struct {
	files   map[string]string
	refused map[string]string
}

func (f fakeSource) Files() []File {
	var out []File
	for _, p := range []string{"app/a.go", "app/b.go", "secret/key.go", "z.md"} {
		if _, ok := f.files[p]; ok {
			out = append(out, File{Path: p, Size: int64(len(f.files[p]))})
		}
	}
	return out
}

func (f fakeSource) Lines(p string) ([]string, string, error) {
	if code := f.refused[p]; code != "" {
		return nil, code, nil
	}
	text, ok := f.files[p]
	if !ok {
		return nil, RefuseNotInSnapshot, nil
	}
	return strings.Split(text, "\n"), "", nil
}

func (f fakeSource) EvidenceID(p string, start, end int) string {
	return fmt.Sprintf("ev_%s_%d_%d", strings.ReplaceAll(p, "/", "_"), start, end)
}

func source() fakeSource {
	var long []string
	for i := 1; i <= 300; i++ {
		long = append(long, fmt.Sprintf("line %d Needle", i))
	}
	return fakeSource{files: map[string]string{
		"app/a.go":      "package app\nfunc Needle() {}\n",
		"app/b.go":      strings.Join(long, "\n"),
		"secret/key.go": "const Needle = \"withheld\"",
		"z.md":          "Needle in a document",
	}, refused: map[string]string{"secret/key.go": RefuseWithheld}}
}

func rpc(t *testing.T, s *Server, token, method string, params any) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, s.Endpoint().URL, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func callTool(t *testing.T, s *Server, name string, args any) (string, bool) {
	t.Helper()
	status, out := rpc(t, s, s.token, "tools/call", map[string]any{"name": name, "arguments": args})
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	res := out["result"].(map[string]any)
	return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"].(bool)
}

// Every request needs the call's bearer token; a wrong or missing token
// gets nothing, and the endpoint is gone once the call ends.
func TestEndpointNeedsTheTokenAndEndsWithTheCall(t *testing.T) {
	s, err := Start(source(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ep := s.Endpoint()
	if !strings.HasPrefix(ep.URL, "http://127.0.0.1:") || len(ep.Token) != 64 {
		t.Fatalf("endpoint %+v", ep)
	}
	for _, tok := range []string{"", "wrong" + s.token[5:]} {
		if status, _ := rpc(t, s, tok, "tools/list", nil); status != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d", tok, status)
		}
	}
	if status, out := rpc(t, s, s.token, "initialize", map[string]any{"protocolVersion": "2025-11-25"}); status != 200 ||
		out["result"].(map[string]any)["protocolVersion"] != "2025-11-25" {
		t.Fatalf("initialize %d %v", status, out)
	}
	if _, out := rpc(t, s, s.token, "tools/list", nil); len(out["result"].(map[string]any)["tools"].([]any)) != 3 {
		t.Fatalf("tools %v", out)
	}
	log := s.Close()
	if !log.Listed || len(log.Calls) != 0 {
		t.Fatalf("log %+v", log)
	}
	if _, err := http.Post(ep.URL, "application/json", strings.NewReader("{}")); err == nil {
		t.Fatal("endpoint still answers after the call")
	}
}

// A read serves the asked lines within the read cap with the evidence ID
// of exactly those lines; a refused file serves nothing but its code, and
// a search shows no line of a refused file.
func TestReadSearchAndListThroughTheGates(t *testing.T) {
	s, _ := Start(source(), Budget{ReadLines: 50}, nil)
	defer s.Close()
	text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 10, "end_line": 500})
	if isErr || !strings.HasPrefix(text, "path: app/b.go\nevidence_id: ev_app_b.go_10_59\nlines: 10-59 of 300\n10| line 10 Needle\n") {
		t.Fatalf("read: %q", text[:min(len(text), 200)])
	}
	text, isErr = callTool(t, s, "codeye_read_source", map[string]any{"path": "secret/key.go", "start_line": 1, "end_line": 1})
	if !isErr || text != "refused: "+RefuseWithheld || strings.Contains(text, "withheld\"") {
		t.Fatalf("withheld read: %q", text)
	}
	for _, args := range []map[string]any{{"path": "../etc/passwd", "start_line": 1, "end_line": 2}, {"path": "/abs", "start_line": 1, "end_line": 1},
		{"path": "app/a.go", "start_line": 9, "end_line": 9}, {"path": "app/a.go", "start_line": 2, "end_line": 1}} {
		if text, isErr := callTool(t, s, "codeye_read_source", args); !isErr || text != "refused: "+RefuseInvalid {
			t.Fatalf("%v: %q", args, text)
		}
	}
	if text, _ := callTool(t, s, "codeye_read_source", map[string]any{"path": "nope.go", "start_line": 1, "end_line": 1}); text != "refused: "+RefuseNotInSnapshot {
		t.Fatalf("missing: %q", text)
	}
	text, _ = callTool(t, s, "codeye_search_source", map[string]any{"text": "Needle", "path_prefix": "app"})
	if strings.Contains(text, "secret/") || !strings.HasPrefix(text, "path: app/a.go\n  line 2: func Needle() {}\npath: app/b.go\n  line 1: line 1 Needle\n") ||
		strings.Count(text, "\n  line ") != 40 || strings.Count(text, "\npath: ") != 1 {
		t.Fatalf("search: %q", text[:min(len(text), 300)])
	}
	text, _ = callTool(t, s, "codeye_search_source", map[string]any{"text": "withheld"})
	if text != "no matching lines\n" {
		t.Fatalf("search revealed a withheld file: %q", text)
	}
	if text, isErr := callTool(t, s, "codeye_search_source", map[string]any{"text": "api_key = \"abcdefghijklmnop\""}); !isErr || text != "refused: "+RefuseInvalid {
		t.Fatalf("credential query: %q", text)
	}
	text, _ = callTool(t, s, "codeye_list_files", map[string]any{})
	if !strings.HasPrefix(text, "app/a.go\napp/b.go\n") || !strings.Contains(text, "z.md\n") || strings.Contains(text, "bytes") {
		t.Fatalf("list: %q", text)
	}
	if text, isErr := callTool(t, s, "codeye_shell", map[string]any{}); !isErr || text != "refused: "+RefuseInvalid {
		t.Fatalf("unknown tool: %q", text)
	}
	log := s.Close()
	if len(log.Calls) != 12 || log.Calls[0].EvidenceID != "ev_app_b.go_10_59" || log.Calls[0].Bytes == 0 || log.Calls[1].Refusal != RefuseWithheld ||
		log.Calls[1].Bytes != 0 || log.Calls[7].Hits != 40 || len(log.Calls[7].HitPaths) != 2 || len(log.Calls[7].HitLines[0]) != 1 || log.Calls[7].HitLines[1][38] != 39 || log.Calls[9].Query != "" || log.Calls[11].Tool != "unknown" {
		t.Fatalf("calls %+v", log.Calls)
	}
	if got := log.Served[0]; got.Path != "app/b.go" || got.Start != 10 || got.End != 59 || got.EvidenceID != "ev_app_b.go_10_59" ||
		!strings.HasPrefix(got.Text, "line 10 Needle\nline 11 Needle\n") || !strings.HasSuffix(got.Text, "\nline 59 Needle") || len(log.Served) != 1 {
		t.Fatalf("served %v", log.Served[:1])
	}
}

// Once the budget is spent every call gets the fixed message; a model that
// goes on past the grace has its call cancelled, once.
func TestBudgetMessageThenCancel(t *testing.T) {
	cancelled := 0
	s, _ := Start(source(), Budget{ToolCalls: 2, Grace: 1}, func(error) { cancelled++ })
	defer s.Close()
	read := map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1}
	for i := range 5 {
		text, isErr := callTool(t, s, "codeye_read_source", read)
		if (i < 2) == isErr || (i >= 2 && text != BudgetMessage) {
			t.Fatalf("call %d: %q", i, text)
		}
		if want := max(0, i-2); cancelled != min(want, 1) {
			t.Fatalf("call %d: cancelled %d", i, cancelled)
		}
	}
	log := s.Close()
	if !log.Exhausted || !log.Cancelled || len(log.Calls) != 5 || log.Calls[4].Refusal != RefuseBudget {
		t.Fatalf("log %+v", log)
	}
	// The byte budget ends a read early, then refuses the next.
	s2, _ := Start(source(), Budget{Bytes: 1024}, nil)
	defer s2.Close()
	text, _ := callTool(t, s2, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 1, "end_line": 200})
	if !strings.Contains(text, "lines: 1-") || strings.Contains(text, "lines: 1-200") {
		t.Fatalf("over the byte budget: %q", text[:80])
	}
	spent := false
	for range 3 {
		text, _ := callTool(t, s2, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 250, "end_line": 260})
		spent = spent || text == BudgetMessage
	}
	if !spent {
		t.Fatal("the byte budget never ran out")
	}
}

// The digest chains the calls in order: the same calls give the same
// digest, another order or another field another one.
func TestDigestIsDeterministicAndOrderSensitive(t *testing.T) {
	a := Call{Tool: ToolRead, Path: "a.go", StartLine: 1, EndLine: 2, EvidenceID: "ev_1", Bytes: 9}
	b := Call{Tool: ToolSearch, Query: "x", Hits: 1, Bytes: 3}
	d := Digest([]Call{a, b})
	if d == "" || d != Digest([]Call{a, b}) || d == Digest([]Call{b, a}) || Digest(nil) != "" {
		t.Fatal("digest not deterministic or not order-sensitive")
	}
	b.Bytes = 4
	if d == Digest([]Call{a, b}) {
		t.Fatal("digest ignores a field")
	}
	if len(d) != 64 || Digest([]Call{a}) == d {
		t.Fatal(d)
	}
}

// The budget's bounds keep one read below what OpenCode passes whole.
func TestBudgetBounds(t *testing.T) {
	if MaxReadBytes >= 50<<10 || MaxReadLines >= 2000 || DefaultReadBytes > MaxReadBytes {
		t.Fatal("a read could be cut by OpenCode")
	}
	if f, _ := (Budget{}).Validate(); f != "" {
		t.Fatal(f)
	}
	for _, b := range []Budget{{ToolCalls: MaxToolCalls + 1}, {ReadBytes: MaxReadBytes + 1}, {Grace: -1}, {Bytes: 10}} {
		if f, _ := b.Validate(); f == "" {
			t.Fatalf("accepted %+v", b)
		}
	}
	if r := (Budget{Grace: 0}).Resolved(); r.Grace != DefaultGrace || r.ToolCalls != DefaultToolCalls {
		t.Fatalf("%+v", r)
	}
}

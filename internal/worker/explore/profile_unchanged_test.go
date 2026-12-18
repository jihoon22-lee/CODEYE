package explore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// manyFiles is a fixed snapshot with more files than one search or listing
// of the per-call profile checks, so its scan bounds show.
type manyFiles struct{ fakeSource }

func (w manyFiles) Files() []File {
	out := w.fakeSource.Files()
	for i := range 120 {
		p := fmt.Sprintf("many/f%03d.go", i)
		out = append(out, File{Path: p, Size: int64(len(w.files[p]))})
	}
	return out
}

func many() manyFiles {
	f := source()
	for i := range 120 {
		f.files[fmt.Sprintf("many/f%03d.go", i)] = fmt.Sprintf("package many\n// Mark %d\n", i)
	}
	return manyFiles{f}
}

// transcript runs a fixed sequence of requests against one server and
// returns every response body and the closed log, as JSON.
func transcript(t *testing.T, src Source, budget Budget, calls [][2]any) []any {
	t.Helper()
	cancelled := 0
	s, err := Start(src, budget, func(error) { cancelled++ })
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	raw := func(method string, params any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequest(http.MethodPost, s.Endpoint().URL, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+s.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		out = append(out, b.String())
	}
	raw("initialize", map[string]any{"protocolVersion": "2025-11-25"})
	raw("tools/list", nil)
	for _, c := range calls {
		raw("tools/call", map[string]any{"name": c[0], "arguments": c[1]})
	}
	log := s.Close()
	out = append(out, log, Digest(log.Calls), cancelled)
	return out
}

// The per-call profile is unchanged by the session profile: the tool list,
// every tool result, the log and its digest are byte for byte what they
// were before the session profile existed (testdata/per-call-profile.json,
// written from that code). CODEYE_UPDATE_GOLDEN=1 rewrites the file.
func TestPerCallProfileIsUnchanged(t *testing.T) {
	read := func(p string, a, b int) map[string]any {
		return map[string]any{"path": p, "start_line": a, "end_line": b}
	}
	calls := [][2]any{
		{"codeye_read_source", read("app/b.go", 10, 500)},
		{"codeye_read_source", read("secret/key.go", 1, 1)},
		{"codeye_read_source", read("../etc/passwd", 1, 2)},
		{"codeye_read_source", read("app/a.go", 9, 9)},
		{"codeye_read_source", read("nope.go", 1, 1)},
		{"codeye_search_source", map[string]any{"text": "Needle", "path_prefix": "app"}},
		{"codeye_search_source", map[string]any{"text": "withheld"}},
		{"codeye_search_source", map[string]any{"text": "Mark 1"}},
		{"codeye_search_source", map[string]any{"text": "nothing here"}},
		{"codeye_search_source", map[string]any{"pattern": "Ne+dle"}},
		{"codeye_list_files", map[string]any{}},
		{"codeye_list_files", map[string]any{"path_prefix": "many/", "glob": "*.go"}},
		{"codeye_submit_finding", map[string]any{"title": "x"}},
		{"codeye_shell", map[string]any{}},
		{"codeye_read_source", "not an object"},
		{"codeye_read_source", read("app/a.go", 1, 2)},
		{"codeye_read_source", read("app/a.go", 1, 2)},
		{"codeye_read_source", read("app/a.go", 1, 2)},
		{"codeye_read_source", read("app/a.go", 1, 2)},
	}
	got := map[string]any{
		"default": transcript(t, many(), Budget{}, calls),
		"tight":   transcript(t, many(), Budget{ToolCalls: 14, Bytes: 4096, ReadLines: 20, Grace: 2}, calls),
	}
	b, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "per-call-profile.json")
	if os.Getenv("CODEYE_UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b)+"\n" {
		i := 0
		for i < len(want) && i < len(b) && want[i] == b[i] {
			i++
		}
		t.Fatalf("the per-call profile changed at byte %d: %q", i, strings.TrimSpace(string(b[max(0, i-200):min(len(b), i+200)])))
	}
}

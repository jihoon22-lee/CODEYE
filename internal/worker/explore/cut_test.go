package explore

import (
	"strings"
	"testing"
)

// A search or listing cut by its cap or by the budget says so, also when
// it could show nothing: a cut result never reads as "no matching lines"
// or "no files".
func TestCutResultsSayTheyWereCut(t *testing.T) {
	s, _ := Start(source(), Budget{}, nil)
	capped, _ := callTool(t, s, "codeye_search_source", map[string]any{"text": "Needle", "path_prefix": "app"})
	text := capped
	if !strings.HasSuffix(text, "(search cut at 40 matching lines: narrow it with path_prefix or a longer text)\n") {
		t.Fatalf("hit cap: %q", text[max(0, len(text)-200):])
	}
	text, _ = callTool(t, s, "codeye_search_source", map[string]any{"text": "func Needle"})
	if text != "path: app/a.go\n  line 2: func Needle() {}\n" {
		t.Fatalf("uncut search: %q", text)
	}
	log := s.Close()
	if !log.Calls[0].Truncated || log.Calls[1].Truncated || log.Calls[0].Bytes != len(capped) || log.Calls[1].Bytes != len(text) {
		t.Fatalf("calls %+v", log.Calls[:2])
	}

	// The budget leaves room for no matching line and no path.
	src := source()
	long := strings.Repeat("Needle ", 40)
	src.files["z.md"] = long + "\n"
	src.files["app/a.go"] = strings.Repeat("a", 330)
	s, _ = Start(src, Budget{Bytes: 1024, ReadBytes: 1024}, nil)
	defer s.Close()
	if text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1}); isErr {
		t.Fatalf("read: %q", text)
	}
	if text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1}); isErr {
		t.Fatalf("read: %q", text)
	}
	text, _ = callTool(t, s, "codeye_search_source", map[string]any{"text": "Needle ", "path_prefix": "z.md"})
	if strings.Contains(text, "no matching lines") || !strings.Contains(text, "matching lines exist") || !strings.Contains(text, "budget") {
		t.Fatalf("budget cut search: %q", text)
	}
	log = s.Close()
	if c := log.Calls[2]; !c.Truncated || c.Hits != 0 || c.Bytes != len(text) {
		t.Fatalf("budget cut search %+v", c)
	}
	recordable(t, log)

	// A listing whose first path does not fit the budget.
	s, _ = Start(newWideSource(), Budget{Bytes: 2048}, nil)
	defer s.Close()
	text, _ = callTool(t, s, "codeye_list_files", map[string]any{})
	if text != "files exist, but none is listed\n(list cut: the rest of this request's budget does not hold more paths)\n" {
		t.Fatalf("budget cut list: %q", text)
	}
	if c := s.Close().Calls[0]; !c.Truncated || c.Bytes != len(text) {
		t.Fatalf("budget cut list %+v", c)
	}
}

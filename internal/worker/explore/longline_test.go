package explore

import (
	"strings"
	"testing"
)

// A first line longer than one read serves gets its own refusal with the
// line's length, not the budget message; a first line longer than what is
// left of the budget gets another (line_exceeds_remaining_budget, never
// the spent budget's code) that says how much is left. Neither spends the
// budget, and reads of shorter lines are still served.
func TestLongFirstLineIsNotTheBudget(t *testing.T) {
	src := source()
	src.files["z.md"] = strings.Repeat("x", 20000) + "\nshort\n" + strings.Repeat("y", 900) + "\n"
	s, _ := Start(src, Budget{Bytes: 1024}, nil)
	defer s.Close()
	text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "z.md", "start_line": 1, "end_line": 2})
	if !isErr || text == BudgetMessage || !strings.HasPrefix(text, "refused: "+RefuseLineTooLong) || !strings.Contains(text, "20000 bytes") {
		t.Fatalf("long line: %q", text)
	}
	if text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 1, "end_line": 20}); isErr {
		t.Fatalf("read after the long line: %q", text)
	}
	text, isErr = callTool(t, s, "codeye_read_source", map[string]any{"path": "z.md", "start_line": 3, "end_line": 3})
	if !isErr || text == BudgetMessage || !strings.HasPrefix(text, "refused: "+RefuseLineOverBudget) || !strings.Contains(text, "900 bytes") {
		t.Fatalf("line over the remaining budget: %q", text)
	}
	if text, isErr := callTool(t, s, "codeye_read_source", map[string]any{"path": "z.md", "start_line": 2, "end_line": 2}); isErr {
		t.Fatalf("short read: %q", text)
	}
	log := s.Close()
	if log.Exhausted || log.Calls[0].Refusal != RefuseLineTooLong || log.Calls[0].Path != "z.md" || log.Calls[2].Refusal != RefuseLineOverBudget {
		t.Fatalf("log %+v", log)
	}
	recordable(t, log)
}

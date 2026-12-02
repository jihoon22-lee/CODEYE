package explore

import (
	"strings"
	"testing"
)

// The tool texts the model sees carry the call's budget and the platform's
// bounds as numbers, describe every argument, and name the output markers
// the tools really print (the evidence ID line, the cut notes, the refusal
// prefix), so a change of an output format shows here.
func TestToolTexts(t *testing.T) {
	s := &Server{budget: Budget{ReadLines: 123, ReadBytes: 4567}.Resolved()}
	want := map[string][]string{
		ToolRead:   {"123 lines", "4567 bytes", "evidence_id: <id>", "lines: <first>-<last> of <total>", "\"<n>| <text>\""},
		ToolSearch: {"40 matching lines", "80 files or 8 MiB", "240 bytes", "\"search cut\"", "no evidence ID", "codeye_read_source"},
		ToolList:   {"400 paths", "400 files or 8 MiB", "\"list cut\""},
	}
	tools := s.tools()
	if len(tools) != len(want) {
		t.Fatalf("%d tools", len(tools))
	}
	for _, tool := range tools {
		name := tool["name"].(string)
		text := tool["description"].(string)
		marks := append(want[name], "refused: <code>", "not what the file contains", "exploration budget", "fixed message")
		for _, mark := range marks {
			if !strings.Contains(text, mark) {
				t.Errorf("%s description lacks %q: %s", name, mark, text)
			}
		}
		if strings.Contains(text, "%!") {
			t.Errorf("%s description is badly formatted: %s", name, text)
		}
		props := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
		for arg, p := range props {
			d, _ := p.(map[string]any)["description"].(string)
			if d == "" || strings.Contains(d, "%!") {
				t.Errorf("%s.%s description %q", name, arg, d)
			}
		}
	}
	if !strings.Contains(BudgetMessage, "final answer") || !strings.Contains(BudgetMessage, "Stop calling tools") {
		t.Errorf("budget message %q", BudgetMessage)
	}
}

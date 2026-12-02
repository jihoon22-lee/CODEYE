package explore

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// wideSource has many files whose paths are near the evidence path limit,
// every line matching "Needle": the largest record a call can make.
type wideSource struct{ paths []string }

func newWideSource() wideSource { return wideOf(strings.Repeat("d", 4000)) }

// wideOf is a wideSource whose 60 files lie below dir.
func wideOf(dir string) wideSource {
	var w wideSource
	for i := range 60 {
		w.paths = append(w.paths, fmt.Sprintf("%s/f%02d.go", dir, i))
	}
	return w
}

func (w wideSource) Files() []File {
	out := make([]File, len(w.paths))
	for i, p := range w.paths {
		out[i] = File{Path: p, Size: 400}
	}
	return out
}

func (w wideSource) Lines(p string) ([]string, string, error) {
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "x := Needle"
	}
	return lines, "", nil
}

func (w wideSource) EvidenceID(p string, start, end int) string {
	return fmt.Sprintf("ev_%s_%d_%d", p[len(p)-6:len(p)-3], start, end)
}

// recordBytes is the JSON a call's exploration adds to its record: its
// tool calls and the explored excerpts its reads served.
func recordBytes(log Log) int {
	n := 0
	for _, c := range log.Calls {
		b, _ := json.Marshal(c)
		n += len(b) + 1
	}
	for _, s := range log.Served {
		b, _ := json.Marshal(record.Excerpt{ID: s.EvidenceID, Path: s.Path, SHA256: strings.Repeat("0", 64), Start: s.Start, End: s.End,
			Kind: "document", Origin: record.OriginExplored})
		n += len(b) + 1
	}
	return n
}

// Under the largest budget, with paths near the length limit and every
// line a match, a call's exploration stays within
// record.MaxCallExplorationBytes: the server stops serving before the
// record would pass it, and the record's three exploring calls fit
// record.MaxBytes with the rest of the record. Paths of characters JSON
// escapes (six bytes each) count at their JSON length: within the bound
// they are read, beyond it refused.
func TestRecordFitsUnderTheLargestBudget(t *testing.T) {
	for _, dir := range []string{strings.Repeat("d", 4000), strings.Repeat("&", 600), strings.Repeat("<", 2000)} {
		recordFits(t, wideOf(dir))
	}
}

func recordFits(t *testing.T, w wideSource) {
	t.Helper()
	b := Budget{ToolCalls: MaxToolCalls - MaxGrace - 1, Bytes: MaxBytes, ReadLines: MaxReadLines, ReadBytes: MaxReadBytes, Grace: MaxGrace}
	if field, rule := b.Validate(); field != "" {
		t.Fatal(field, rule)
	}
	s, err := Start(w, b, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	budget := false
	for i := range MaxToolCalls {
		var text string
		switch i % 3 {
		case 0:
			text, _ = callTool(t, s, "codeye_search_source", map[string]any{"text": "Needle"})
		case 1:
			text, _ = callTool(t, s, "codeye_read_source", map[string]any{"path": w.paths[i%len(w.paths)], "start_line": 1, "end_line": 1})
		default:
			text, _ = callTool(t, s, "codeye_read_source", map[string]any{"path": w.paths[(i+7)%len(w.paths)], "start_line": 2, "end_line": 20})
		}
		budget = budget || text == BudgetMessage
	}
	log := s.Close()
	recordable(t, log)
	if n := recordBytes(log); n > record.MaxCallExplorationBytes || !budget || !log.Exhausted {
		t.Fatalf("record bytes %d of %d, budget message %v", n, record.MaxCallExplorationBytes, budget)
	}
	if record.RoleMaxCalls*record.MaxCallExplorationBytes > record.MaxBytes/4 {
		t.Fatal("the exploration of a record may take more than a quarter of its bytes")
	}
}

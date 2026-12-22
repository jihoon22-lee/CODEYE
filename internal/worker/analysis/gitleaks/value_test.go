package gitleaks

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1848: the analysis hands on where a value stands only for a report both
// scans make and whose place holds the text gitleaks measured. The envelope
// says neither the value nor the place.
func TestValueSpansAreOnlyThoseOfSureReports(t *testing.T) {
	const value = "tulip-0419-harbour"
	// The value is on line 2, after k = ", as gitleaks counts its columns there.
	text := "a\nk = \"" + value + "\"\nb\nc\n"
	record := func(file string, change func(f map[string]any)) string {
		f := map[string]any{"start_line": 2, "end_line": 2, "start_column": 2, "end_column": 2 + len("k = \""+value), "entropy": entropy(value), "around": []int{5, 1, 6, 1}}
		if change != nil {
			change(f)
		}
		around := ""
		for i, n := range f["around"].([]int) {
			around += fmt.Sprintf(`,%q:%d`, []string{"value_before", "value_after", "line_before", "line_after"}[i], n)
		}
		return fmt.Sprintf(`{"rule":"private-key","file":%q,"symlink":"","start_line":%d,"end_line":%d,"start_column":%d,"end_column":%d,"entropy":%.4f%s}`,
			file, f["start_line"], f["end_line"], f["start_column"], f["end_column"], f["entropy"], around) + "\n"
	}
	cases := map[string]struct {
		change func(f map[string]any)
		// read are the lines the read check reports, nil for none.
		read [][2]int
		sure bool
	}{
		"both.txt":      {nil, [][2]int{{2, 2}}, true},
		"longer.txt":    {nil, [][2]int{{2, 3}}, false},
		"alone.txt":     {nil, nil, false},
		"elsewhere.txt": {nil, [][2]int{{3, 3}}, false},
		"no_place.txt":  {func(f map[string]any) { f["around"] = []int{} }, [][2]int{{2, 2}}, false},
		"no_line.txt":   {func(f map[string]any) { f["around"] = []int{5, 1} }, [][2]int{{2, 2}}, false},
		// The text a byte beside the value has the same letters.
		"beside.txt": {func(f map[string]any) { f["start_column"], f["end_column"] = 3, 3+len("k = \""+value) }, [][2]int{{2, 2}}, false},
		// gitleaks counts from the start of a file whose last line has no end.
		"from_top.txt":   {func(f map[string]any) { f["around"] = []int{5, 1, 7, 1} }, [][2]int{{2, 2}}, true},
		"decoded.txt":    {func(f map[string]any) { f["entropy"] = 3.1 }, [][2]int{{2, 2}}, false},
		"next.txt":       {func(f map[string]any) { f["start_column"] = 3 }, [][2]int{{2, 2}}, false},
		"past.txt":       {func(f map[string]any) { f["end_column"] = 900 }, [][2]int{{2, 2}}, false},
		"below.txt":      {func(f map[string]any) { f["start_line"], f["end_line"] = 9, 9 }, [][2]int{{9, 9}}, false},
		"all_around.txt": {func(f map[string]any) { f["around"] = []int{900, 900, 6, 1} }, [][2]int{{2, 2}}, false},
		"negative.txt":   {func(f map[string]any) { f["around"] = []int{-1, 1, 6, 1} }, [][2]int{{2, 2}}, false},
	}
	files := map[string][]byte{"main.go": []byte("package main\n"), "copy.txt": []byte(text)}
	var scanned, read []string
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		files[name] = []byte(text)
		scanned = append(scanned, record(name, cases[name].change))
		for _, l := range cases[name].read {
			read = append(read, templateRecord("private-key", pieceOf(name, 0), l[0], l[1]))
		}
	}
	read = append(read, templateRecord("private-key", pieceOf("copy.txt", 0), 2, 2))
	c := replayCase{files: files, scans: map[string]anypacktest.Recorded{".": readReport(nil, nil, scanned...)},
		read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
			pieces, _ := readPieces(t, spec)
			return readReport(pieces, nil, read...)
		}}
	p := replay(t, c)
	if p.res.Status != domain.TaskSucceeded {
		t.Fatalf("%s/%s", p.res.Status, p.res.Reason)
	}
	for _, o := range p.doc.Observations {
		span, known := p.res.SecretSpans[o.ID]
		if known != cases[o.Unit].sure || known && text[span.Start:span.End] != value {
			t.Errorf("%s: %v %+v", o.Unit, known, span)
		}
	}
	if len(p.res.SecretSpans) != 2 || len(p.doc.Observations) != len(cases)+2 {
		t.Errorf("%d spans, %d observations", len(p.res.SecretSpans), len(p.doc.Observations))
	}
	for _, a := range p.res.Artifacts {
		if b, err := os.ReadFile(a.Path); err != nil || strings.Contains(string(b), value) || strings.Contains(string(b), "span") {
			t.Errorf("%s holds a value or its place: %v", a.Path, err)
		}
	}
	// Neither is the place in a file gitleaks may have cut, nor the one an
	// untested gitleaks gives.
	files["both.txt"] = append(files["both.txt"], strings.Repeat("d\n", pieceText/2)...)
	if p = replay(t, c); p.res.Status != domain.TaskSucceeded || len(p.res.SecretSpans) != 1 {
		t.Errorf("a long file: %s %v", p.res.Status, p.res.SecretSpans)
	}
	c.mutate = func(s executor.Spec, r *executor.Result) {
		if s.Args[0] == "version" {
			r.Stdout.Data = []byte("8.99.0\n")
		}
	}
	if p = replay(t, c); p.res.Status != domain.TaskSucceeded || p.res.SecretSpans != nil {
		t.Errorf("an untested release: %s %v", p.res.Status, p.res.SecretSpans)
	}
	// A scan that failed is not sure of anything.
	c.mutate = func(s executor.Spec, r *executor.Result) {
		if isReadScan(s) {
			r.Status, r.ExitCode = executor.StatusTimedOut, nil
		}
	}
	if p = replay(t, c); p.res.Status == domain.TaskSucceeded || p.res.SecretSpans != nil {
		t.Errorf("a failed scan: %s %v", p.res.Status, p.res.SecretSpans)
	}
}

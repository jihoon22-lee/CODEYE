package stagetools

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
)

// TC-1677: the search that discovers an unreadable file and later searches
// in other conversations must report the same gap without naming the file.
func TestSearchDistinguishesUnreadableFromAbsent(t *testing.T) {
	snapshot := packtest.NewFixture(t, "", map[string]string{
		"tests/a.py":  "example\x00",
		"tests/b.py":  "example\x00",
		"tests/c.py":  "example\n",
		"tests/d.py":  "example\n",
		"tests/e.txt": "example\x00",
		"tests2/a.py": "example\x00",
	}, domain.Scope{Kind: "full"}).Job.Snapshot
	v := sourceview.New(snapshot, sourceview.Screen{Withheld: map[string]bool{"tests/d.py": true}}, nil)
	check := func(tool, args, want string) {
		t.Helper()
		r := NewReadSet(v)
		r.TrackLines = true
		got := r.Call(t.Context(), tool, json.RawMessage(args))
		if got.IsError || got.Text != want {
			t.Errorf("%s %s: %q, want %q", tool, args, got.Text, want)
		}
		for _, line := range got.Shown {
			if line != (LineRange{Path: "tests/c.py", Start: 1, End: 1}) {
				t.Errorf("unexpected evidence: %+v", line)
			}
		}
	}
	check(ToolListFiles, `{"path_prefix":"tests","glob":"a.py"}`, "tests/a.py\n(1 file)\n")
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			check(ToolSearch, `{"pattern":"example","glob":"tests/a.py"}`, "no matching lines\n(1 file not searched because its contents were not readable)\n")
		})
	}
	group.Wait()
	check(ToolListFiles, `{"path_prefix":"tests/a.py"}`, "(1 matching file not readable here)\n")
	check(ToolListFiles, `{"glob":"tests/a.py"}`, "(1 matching file not readable here)\n")
	for range 2 {
		check(ToolSearch, `{"pattern":"example","path_prefix":"tests","glob":"*.py"}`, "tests/c.py\n  1: example\n(1 line in 1 file; 2 files not searched because their contents were not readable)\n")
		check(ToolListFiles, `{"path_prefix":"tests","glob":"*.py"}`, "tests/c.py\n(1 file; 2 matching files not readable here)\n")
	}
	for _, path := range []string{"tests/d.py", "tests/missing.py"} {
		check(ToolListFiles, `{"glob":"`+path+`"}`, "no files\n")
		check(ToolSearch, `{"pattern":"example","path_prefix":"`+path+`"}`, "no matching lines\n")
	}
	check(ToolListFiles, `{"path_prefix":"tests2"}`, "tests2/a.py\n(1 file)\n")
	check(ToolListFiles, `{"glob":"*.txt"}`, "tests/e.txt\n(1 file)\n")
}

func TestEmptyListStillReportsUnreadableTotals(t *testing.T) {
	snapshot := packtest.NewFixture(t, "", map[string]string{"data.bin": "binary\x00"}, domain.Scope{Kind: "full"}).Job.Snapshot
	read := NewReadSet(sourceview.New(snapshot, sourceview.Screen{}, nil))
	if result := read.Call(t.Context(), ToolReadFile, json.RawMessage(`{"path":"data.bin"}`)); !result.IsError {
		t.Fatal("expected refusal")
	}
	got := read.Call(t.Context(), ToolListFiles, nil)
	if got.IsError || !strings.Contains(got.Text, "1 unreadable") || strings.Contains(got.Text, "data.bin") || strings.Contains(got.Text, "no files") {
		t.Errorf("missing count on empty list: %q", got.Text)
	}
}

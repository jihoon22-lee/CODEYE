package stagetools

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// files is a project by path. A text that starts with "!" is a refusal
// code found only by reading.
type files map[string]string

func (f files) Files() []explore.File {
	var out []explore.File
	for _, p := range slices.Sorted(maps.Keys(f)) {
		if !strings.HasPrefix(f[p], "!path ") {
			out = append(out, explore.File{Path: p, Size: int64(len(f[p]))})
		}
	}
	return out
}

func (f files) Lines(p string) ([]string, string, error) {
	text, ok := f[p]
	switch {
	case !ok:
		return nil, explore.RefuseNotInSnapshot, nil
	case text == "!error":
		return nil, "", errors.New("open /srv/state/" + p)
	case strings.HasPrefix(text, "!"):
		return nil, strings.TrimPrefix(strings.TrimPrefix(text, "!"), "path "), nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n"), "", nil
}

func (f files) Refused() map[string]int {
	return map[string]int{explore.RefuseExcluded: 7, explore.RefuseWithheld: 1}
}

func ask(t *testing.T, f files, tool, args string) Result {
	t.Helper()
	r := NewReadSet(f).Call(t.Context(), tool, json.RawMessage(args))
	if len(r.Text) > maxReadResult+500 || strings.Count(r.Text, "\n") > 2000 {
		t.Errorf("%s %s: %d bytes, %d lines are more than OpenCode passes on whole", tool, args, len(r.Text), strings.Count(r.Text, "\n"))
	}
	return r
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// The read tools show the project as it was received, with why a file is
// not shown (TC-1677).
func TestReadFileServesLines(t *testing.T) {
	f := files{"src/a.py": "one\ntwo\nthree\n", "long.txt": numbered(5000), "wide.txt": strings.Repeat("w", 100000) + "\nnext\n", "empty": "", "key.env": "!" + explore.RefuseWithheld, "bad": "!error", "big.csv": "!path " + explore.RefuseTooLarge}
	for args, want := range map[string]string{
		`{"path":"src/a.py"}`:                                "src/a.py, lines 1-3 of 3\n1| one\n2| two\n3| three\n",
		`{"path":"/work/src/a.py","start_line":2}`:           "src/a.py, lines 2-3 of 3\n2| two\n3| three\n",
		`{"path":"./src/a.py","start_line":2,"end_line":2}`:  "src/a.py, lines 2-2 of 3\n2| two\n",
		`{"path":"src/a.py","start_line":"3","end_line":99}`: "src/a.py, lines 3-3 of 3\n3| three\n",
		`{"path":"empty"}`:                                   "empty, lines 1-1 of 1\n1| \n",
	} {
		if r := ask(t, f, "read_file", args); r.IsError || r.Text != want {
			t.Errorf("%s: %q", args, r.Text)
		}
	}
	r := ask(t, f, "read_file", `{"path":"long.txt"}`)
	if r.IsError || !strings.HasPrefix(r.Text, "long.txt, lines 1-") || !strings.Contains(r.Text, "of 5000") || !strings.Contains(r.Text, "start_line") {
		t.Errorf("%.80q ... %q", r.Text, r.Text[max(0, len(r.Text)-120):])
	}
	r = ask(t, f, "read_file", `{"path":"wide.txt"}`)
	if r.IsError || !strings.Contains(r.Text, "[cut: the line has 100000 bytes]") || !strings.Contains(r.Text, "2| next\n") {
		t.Errorf("%.80q ... %q", r.Text, r.Text[max(0, len(r.Text)-120):])
	}
	for args, want := range map[string]string{
		`{"path":"key.env"}`:                 "refused: secret_withheld (",
		`{"path":"big.csv"}`:                 "refused: file_too_large (",
		`{"path":"missing.py"}`:              "refused: not_in_snapshot (",
		`{"path":"src"}`:                     "is a directory",
		`{"path":"../etc/passwd"}`:           "refused: invalid_arguments (",
		`{"path":"/etc/passwd"}`:             "refused: invalid_arguments (",
		`{}`:                                 "path is missing",
		`{"path":"src/a.py","start_line":9}`: "the file has 3 lines",
		`{"path":"src/a.py","start_line":3,"end_line":2}`: "end_line is below start_line",
		`{"path":"src/a.py","start_line":0}`:              "start_line",
	} {
		if r := ask(t, f, "read_file", args); !r.IsError || !strings.Contains(r.Text, want) {
			t.Errorf("%s: %q", args, r.Text)
		}
	}
	if r := ask(t, f, "read_file", `{"path":"bad"}`); !r.IsError || strings.Contains(r.Text, "/srv") {
		t.Errorf("%q", r.Text)
	}
}

// TC-1870: a search looks at the large files after all the others, so the rows
// of a dump take neither its time nor its room from the code; a read of one
// is told the lines it wants and gets no more at a time than of any file.
func TestLargeFilesAreSearchedLast(t *testing.T) {
	f := files{"a/rows.csv": strings.Repeat("order,1,2,3\n", lateFile/12+1), "src/a.py": "x\norder()\n", "src/b.py": strings.Repeat("order()\n", 150), "z.csv": "order,1\n" + strings.Repeat("row,123\n", lateFile/8-1)}
	r := ask(t, f, "search", `{"pattern":"order"}`)
	at := func(p string) int { return strings.Index("\n"+r.Text, "\n"+p+"\n") }
	if r.IsError || at("src/a.py") != 0 || at("src/b.py") < 0 || at("z.csv") < at("src/b.py") || at("a/rows.csv") < at("z.csv") || !strings.Contains(r.Text, "(200 lines in 4 files; stopped at a/rows.csv line 49, ") {
		t.Errorf("%.200q ... %q", r.Text, r.Text[max(0, len(r.Text)-120):])
	}
	if r := ask(t, f, "search", `{"pattern":"order","path_prefix":"a","glob":"*.csv"}`); r.IsError || !strings.HasPrefix(r.Text, "a/rows.csv\n  1: order,1,2,3\n") {
		t.Errorf("%.80q", r.Text)
	}
	r = ask(t, f, "read_file", `{"path":"a/rows.csv","start_line":40000}`)
	if r.IsError || !strings.HasPrefix(r.Text, "a/rows.csv, lines 40000-41499 of 43691\n40000| order,1,2,3\n") || !strings.HasSuffix(r.Text, "(go on with start_line 41500)\n") {
		t.Errorf("%.80q ... %q", r.Text, r.Text[max(0, len(r.Text)-60):])
	}
}

func TestListFilesNamesOrCountsThem(t *testing.T) {
	f := files{"README.md": "x", "src/a.py": "x", "src/sub/b.py": "x", "web/c.ts": "x", "big.csv": "!path " + explore.RefuseTooLarge}
	for args, want := range map[string]string{
		`{}`:                      "README.md\nsrc/a.py\nsrc/sub/b.py\nweb/c.ts\n(4 files; not readable here: 7 excluded_from_snapshot, 1 secret_withheld)\n",
		``:                        "README.md\nsrc/a.py\nsrc/sub/b.py\nweb/c.ts\n(4 files; not readable here: 7 excluded_from_snapshot, 1 secret_withheld)\n",
		`{"path_prefix":"src/"}`:  "src/a.py\nsrc/sub/b.py\n(2 files)\n",
		`{"path_prefix":"/work"}`: "README.md\nsrc/a.py\nsrc/sub/b.py\nweb/c.ts\n(4 files; not readable here: 7 excluded_from_snapshot, 1 secret_withheld)\n",
		`{"path_prefix":"sr"}`:    "no files\n",
		`{"glob":"**/*.py"}`:      "src/a.py\nsrc/sub/b.py\n(2 files)\n",
		`{"glob":"*.ts"}`:         "web/c.ts\n(1 file)\n",
	} {
		if r := ask(t, f, "list_files", args); r.IsError || r.Text != want {
			t.Errorf("%s: %q", args, r.Text)
		}
	}
	if r := ask(t, f, "list_files", `{"glob":"{a"}`); !r.IsError || !strings.Contains(r.Text, "glob") {
		t.Errorf("%q", r.Text)
	}
	many := files{"top.md": "x"}
	for i := range 4000 {
		many[fmt.Sprintf("pkg%02d/sub%d/file%04d.go", i%40, i%2, i)] = "x"
	}
	r := ask(t, many, "list_files", `{}`)
	if !strings.HasPrefix(r.Text, "4001 files are too many to list; by directory:\n") || !strings.Contains(r.Text, "pkg03/ 100\n") || !strings.Contains(r.Text, "top.md\n") || !strings.Contains(r.Text, "path_prefix") {
		t.Errorf("%.300q", r.Text)
	}
	if r = ask(t, many, "list_files", `{"path_prefix":"pkg03"}`); !strings.Contains(r.Text, "pkg03/sub1/file0003.go\n") || !strings.Contains(r.Text, "(100 files)") {
		t.Errorf("%.300q", r.Text)
	}
}

func TestSearchFindsLines(t *testing.T) {
	f := files{"src/a.py": "import os\ndef pay(amount):\n    return amount\n", "src/b.ts": "pay(1)\nPay(2)\n", "key.env": "!" + explore.RefuseWithheld,
		"wide.js": strings.Repeat("x", 5000) + "pay(3)" + strings.Repeat("y", 5000) + "\n", "many.txt": strings.Repeat("hit\n", 5000)}
	for args, want := range map[string]string{
		`{"pattern":"pay\\(\\d"}`:                              "src/b.ts\n  1: pay(1)\nwide.js\n  1: ...",
		`{"pattern":"(?i)pay\\(","path_prefix":"src"}`:         "src/a.py\n  2: def pay(amount):\nsrc/b.ts\n  1: pay(1)\n  2: Pay(2)\n(3 lines in 2 files)\n",
		`{"pattern":"pay(","literal":true,"glob":"*.py"}`:      "src/a.py\n  2: def pay(amount):\n(1 line in 1 file)\n",
		`{"pattern":"pay(","literal":"true","glob":"*.py"}`:    "src/a.py\n  2: def pay(amount):\n(1 line in 1 file)\n",
		`{"pattern":"pay(amount","glob":"*.py"}`:               "src/a.py\n  2: def pay(amount):\n(1 line in 1 file; the pattern is no regular expression and was taken as exact text)\n",
		`{"pattern":"nowhere"}`:                                "no matching lines\n",
		`{"pattern":"^import","path_prefix":"/work/src/a.py"}`: "src/a.py\n  1: import os\n(1 line in 1 file)\n",
	} {
		if r := ask(t, f, "search", args); r.IsError || !strings.HasPrefix(r.Text, want) {
			t.Errorf("%s: %.300q", args, r.Text)
		}
	}
	if r := ask(t, f, "search", `{"pattern":"pay\\(3"}`); !strings.Contains(r.Text, "xpay(3)y") || len(r.Text) > 1000 {
		t.Errorf("the match of a long line is not shown: %.300q", r.Text)
	}
	if r := ask(t, f, "search", `{"pattern":"hit"}`); r.IsError || !strings.Contains(r.Text, "stopped at") {
		t.Errorf("%.300q", r.Text[max(0, len(r.Text)-200):])
	}
	for args, want := range map[string]string{`{}`: "pattern is missing", `{"pattern":"` + strings.Repeat("a", 2000) + `"}`: "at most", `{"pattern":"x","path_prefix":"../.."}`: "path_prefix"} {
		if r := ask(t, f, "search", args); !r.IsError || !strings.Contains(r.Text, want) {
			t.Errorf("%.40s: %q", args, r.Text)
		}
	}
	// A pattern may be spaces: indentation is something to look for.
	if r := ask(t, f, "search", `{"pattern":"    ","path_prefix":"src/a.py"}`); r.IsError || !strings.Contains(r.Text, "3: ") {
		t.Errorf("%q", r.Text)
	}
}

// secretFiles is a project whose lines hold secrets at the given numbers.
type secretFiles struct {
	files
	hidden map[int]bool
}

func (f secretFiles) Hidden(string) map[int]bool { return f.hidden }

// What a read says of lines hidden for the secret they hold, and whether one
// was in what it gave at all (TC-1850).
func TestReadSaysWhereASecretWasHidden(t *testing.T) {
	src := secretFiles{files: files{"a.py": "one\n[REDACTED]\n[REDACTED]\nfour\n"}, hidden: map[int]bool{2: true, 3: true}}
	for _, c := range []struct {
		tool, args, want string
		hid              bool
	}{
		{ToolReadFile, `{"path":"a.py"}`, "a.py, lines 1-4 of 4\n1| one\n2| [REDACTED]\n3| [REDACTED]\n4| four\n(2 lines shown as [REDACTED] for a secret)\n", true},
		{ToolReadFile, `{"path":"a.py","start_line":3,"end_line":3}`, "a.py, lines 3-3 of 4\n3| [REDACTED]\n(1 line shown as [REDACTED] for a secret)\n", true},
		{ToolReadFile, `{"path":"a.py","start_line":4}`, "a.py, lines 4-4 of 4\n4| four\n", false},
		{ToolSearch, `{"pattern":"four"}`, "a.py\n  4: four\n(1 line in 1 file)\n", false},
		{ToolSearch, `{"pattern":"RED"}`, "a.py\n  2: [REDACTED]\n  3: [REDACTED]\n(2 lines in 1 file)\n", true},
	} {
		r := NewReadSet(src)
		if got := r.Call(t.Context(), c.tool, json.RawMessage(c.args)); got.Text != c.want || r.Hid() != c.hid {
			t.Errorf("%s: %q, hid %v", c.args, got.Text, r.Hid())
		}
	}
}

// TC-1677, TC-1850: the text stays the same, but the reviewer may cite
// only complete lines actually returned by the tool.
func TestShownLinesStopAtClippingAndOmissions(t *testing.T) {
	src := secretFiles{files: files{"a": "line one\n[REDACTED]\nline three\nline four\n" + strings.Repeat("line ", maxLineShown) + "\nline six\n"}, hidden: map[int]bool{2: true}}
	r := NewReadSet(src)
	for _, c := range []struct {
		tool, args string
		want       []LineRange
	}{
		{ToolReadFile, `{"path":"a"}`, []LineRange{{"a", 1, 1}, {"a", 3, 4}, {"a", 6, 6}}},
		{ToolReadFile, `{"path":"a","start_line":2,"end_line":2}`, nil},
		{ToolSearch, `{"pattern":"line|REDACTED"}`, []LineRange{{"a", 1, 1}, {"a", 3, 4}, {"a", 6, 6}}},
		{ToolSearch, `{"pattern":"three|six"}`, []LineRange{{"a", 3, 3}, {"a", 6, 6}}},
		{ToolListFiles, `{}`, nil},
		{ToolReadFile, `{"path":"missing"}`, nil},
	} {
		r.TrackLines = false
		plain := r.Call(t.Context(), c.tool, json.RawMessage(c.args))
		r.TrackLines = true
		got := r.Call(t.Context(), c.tool, json.RawMessage(c.args))
		if plain.Shown != nil || got.Text != plain.Text || !slices.Equal(got.Shown, c.want) {
			t.Errorf("%s: shown %v, want %v", c.args, got.Shown, c.want)
		}
	}
	many := NewReadSet(files{"b": numbered(maxReadLines + 1)})
	many.TrackLines = true
	for _, c := range []struct {
		tool, args string
		end        int
	}{
		{ToolReadFile, `{"path":"b"}`, maxReadLines},
		{ToolSearch, `{"pattern":"line"}`, maxHits},
	} {
		got := many.Call(t.Context(), c.tool, json.RawMessage(c.args))
		if !slices.Equal(got.Shown, []LineRange{{"b", 1, c.end}}) {
			t.Errorf("%s: %v", c.tool, got.Shown)
		}
	}
}

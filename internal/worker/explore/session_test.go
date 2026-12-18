package explore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

func newSession(t *testing.T, p Profile) *Session {
	t.Helper()
	x, err := NewSession(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	return x
}

func startSession(t *testing.T, x *Session, cancel func(error)) *Server {
	t.Helper()
	s, err := StartSession(source(), x, cancel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// callAll is callTool that also returns every text of the result.
func callAll(t *testing.T, s *Server, name string, args any) ([]string, bool) {
	t.Helper()
	status, out := rpc(t, s, s.token, "tools/call", map[string]any{"name": name, "arguments": args})
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	res := out["result"].(map[string]any)
	var texts []string
	for _, c := range res["content"].([]any) {
		texts = append(texts, c.(map[string]any)["text"].(string))
	}
	return texts, res["isError"].(bool)
}

func toolNames(t *testing.T, s *Server) []string {
	t.Helper()
	_, out := rpc(t, s, s.token, "tools/list", nil)
	var names []string
	for _, tool := range out["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	return names
}

func finding(title string, locs ...map[string]any) map[string]any {
	l := []any{}
	for _, x := range locs {
		l = append(l, x)
	}
	return map[string]any{"title": title, "claim": "Needle panics when the list is empty.", "reason": "line 2 indexes without a check",
		"category": "correctness", "severity": "medium", "locations": l}
}

func loc(p string, a, b int) map[string]any {
	return map[string]any{"path": p, "start_line": a, "end_line": b}
}

// TC-1532: the session profile's defaults and bounds; the per-call profile
// offers neither the submission tool nor the session arguments (its bytes
// are pinned by TestPerCallProfileIsUnchanged), the session profile offers
// all four tools.
func TestSessionProfileDefaultsAndTools(t *testing.T) {
	r := Profile{OfferSubmit: true}.Resolved()
	if r.ToolCalls != 800 || r.Bytes != 8<<20 || r.SearchFiles != 50000 || r.SearchBytes != 512<<20 || r.ReadLines != DefaultReadLines || r.Grace != DefaultGrace {
		t.Fatalf("defaults %+v", r)
	}
	for _, bad := range []Profile{{ToolCalls: 1501}, {Bytes: 10}, {Bytes: MaxSessionBytes + 1}, {Timeout: -1}, {WrapUpNote: strings.Repeat("x", MaxWrapUpNote+1)}, {Dir: "rel"}, {SearchBytes: -1}} {
		if f, _ := bad.Validate(); f == "" {
			t.Fatalf("accepted %+v", bad)
		}
		if _, err := NewSession(bad); err == nil {
			t.Fatalf("NewSession accepted %+v", bad)
		}
	}
	if f, _ := (Profile{OfferSubmit: true, ToolCalls: 1500}).Validate(); f != "" {
		t.Fatal(f)
	}
	per, _ := Start(source(), Budget{}, nil)
	defer per.Close()
	if got := toolNames(t, per); !slices.Equal(got, []string{ToolRead, ToolSearch, ToolList}) {
		t.Fatalf("per-call tools %v", got)
	}
	x := newSession(t, Profile{OfferSubmit: true})
	s := startSession(t, x, nil)
	if got := toolNames(t, s); !slices.Equal(got, []string{ToolRead, ToolSearch, ToolList, ToolSubmit}) {
		t.Fatalf("session tools %v", got)
	}
	_, out := rpc(t, s, s.token, "tools/list", nil)
	b, _ := json.Marshal(out)
	for _, want := range []string{"pattern", "glob", `"enum":["correctness"`, `"enum":["high","medium","low"]`, "50000 files or 512 MiB"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("session tool list lacks %q", want)
		}
	}
}

// TC-1533: the session's budget is its own: past the per-call record's 96
// calls and 80 KiB, carried across the messages of the session, with the
// grace counted per message; the submission tool is still served once the
// budget is spent.
func TestSessionBudgetSpansMessages(t *testing.T) {
	x := newSession(t, Profile{OfferSubmit: true, ToolCalls: 150, Bytes: 1 << 20, Grace: 1})
	s1 := startSession(t, x, nil)
	for i := range 120 {
		texts, isErr := callAll(t, s1, "codeye_read_source", loc("app/b.go", 1+i%100, 200))
		if isErr {
			t.Fatalf("read %d refused: %q", i, texts[0])
		}
	}
	log1 := s1.Close()
	if len(log1.Served) != 120 || log1.Calls != nil || log1.Exhausted {
		t.Fatalf("message 1: %d served, calls %v", len(log1.Served), log1.Calls)
	}
	if sum := x.Summary(); sum.Counts.Calls != 120 || sum.Counts.Bytes <= record.MaxCallExplorationBytes || sum.Counts.Messages != 1 {
		t.Fatalf("summary %+v", sum.Counts)
	}
	cancelled := 0
	s2 := startSession(t, x, func(error) { cancelled++ })
	for i := range 30 {
		if _, isErr := callAll(t, s2, "codeye_read_source", loc("app/a.go", 1, 1)); isErr {
			t.Fatalf("read %d of message 2 refused", i)
		}
	}
	for i := range 3 {
		texts, _ := callAll(t, s2, "codeye_search_source", map[string]any{"text": "Needle"})
		if texts[0] != SessionBudgetMessage {
			t.Fatalf("over the budget %d: %q", i, texts[0])
		}
	}
	if cancelled != 1 {
		t.Fatalf("cancelled %d", cancelled)
	}
	texts, isErr := callAll(t, s2, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2)))
	if isErr || texts[0] != "accepted: F1" {
		t.Fatalf("submission after the budget: %q", texts)
	}
	s2.Close()
	// A third message gets its own grace before it is cancelled.
	cancelled = 0
	s3 := startSession(t, x, func(error) { cancelled++ })
	callAll(t, s3, "codeye_list_files", nil)
	if cancelled != 0 {
		t.Fatal("the grace of a new message was not its own")
	}
	callAll(t, s3, "codeye_list_files", nil)
	sum := x.Summary()
	if cancelled != 1 || !sum.Exhausted || !sum.Cancelled || sum.Counts.Budgeted != 150 || sum.Counts.OverBudget != 5 || sum.Counts.Messages != 3 ||
		sum.Counts.Calls != 156 || sum.Counts.Submissions != 1 {
		t.Fatalf("summary %+v cancelled %d", sum, cancelled)
	}
}

// manySource is source() with files past the per-call search bound.
type manySource struct{ fakeSource }

func (m manySource) Files() []File {
	out := m.fakeSource.Files()
	for i := range 300 {
		p := fmt.Sprintf("pkg/d%d/f%03d.go", i%3, i)
		out = append(out, File{Path: p, Size: int64(len(m.files[p]))})
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// TC-1534: a session search covers the whole snapshot (past the per-call
// 80 files), takes an RE2 pattern or exact text and a glob, refuses a
// pattern that does not compile with a structured code, and every file
// still passes the gates: a withheld file shows no match and is not listed.
func TestSessionSearchPatternAndGlob(t *testing.T) {
	src := manySource{source()}
	for i := range 300 {
		src.files[fmt.Sprintf("pkg/d%d/f%03d.go", i%3, i)] = fmt.Sprintf("package d\nvar v%03d = %d\n", i, i)
	}
	x := newSession(t, Profile{OfferSubmit: true})
	s, err := StartSession(src, x, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	texts, _ := callAll(t, s, "codeye_search_source", map[string]any{"text": "var v299 "})
	if !strings.Contains(texts[0], "path: pkg/d2/f299.go\n  line 2: var v299 = 299\n") || strings.Contains(texts[0], "search cut") {
		t.Fatalf("whole-snapshot search: %q", texts[0])
	}
	texts, _ = callAll(t, s, "codeye_search_source", map[string]any{"pattern": `^var v2[0-9]8 = `, "glob": "pkg/d1/**"})
	if strings.Count(texts[0], "  line 2: ") != 4 || !strings.Contains(texts[0], "pkg/d1/f298.go") || strings.Contains(texts[0], "pkg/d2/") {
		t.Fatalf("pattern and glob: %q", texts[0])
	}
	texts, _ = callAll(t, s, "codeye_search_source", map[string]any{"pattern": "Need(le|ed)"})
	if strings.Contains(texts[0], "secret/") || !strings.Contains(texts[0], "app/a.go") {
		t.Fatalf("pattern search through the gates: %q", texts[0])
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"pattern": "(unclosed"}, "refused: invalid_pattern (error parsing regexp: missing closing ): `(unclosed`)"},
		{map[string]any{"pattern": `(a)\1`}, "refused: invalid_pattern ("},
		{map[string]any{"pattern": "x", "text": "x"}, "refused: invalid_arguments (give text or pattern, not both)"},
		{map[string]any{}, "refused: invalid_arguments"},
		{map[string]any{"text": "x", "glob": "{a,{b}}"}, "refused: invalid_arguments (glob: nested {)"},
	} {
		texts, isErr := callAll(t, s, "codeye_search_source", c.args)
		if !isErr || !strings.HasPrefix(texts[0], c.want) {
			t.Fatalf("%v: %q", c.args, texts[0])
		}
	}
	texts, _ = callAll(t, s, "codeye_list_files", map[string]any{"glob": "*.{go,md}"})
	if strings.Contains(texts[0], "secret/key.go") || !strings.Contains(texts[0], "z.md\n") || !strings.Contains(texts[0], "pkg/d2/f299.go\n") || strings.Count(texts[0], "\n") != 303 {
		t.Fatalf("glob listing: %q", texts[0][:200])
	}
	texts, _ = callAll(t, s, "codeye_list_files", map[string]any{"path_prefix": "pkg", "glob": "f29?.go"})
	if strings.Count(texts[0], "\n") != 10 {
		t.Fatalf("glob by name: %q", texts[0])
	}
	s.Close()
	art, err := x.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	var doc SessionLog
	_ = json.Unmarshal(art, &doc)
	if doc.Calls[1].Pattern == "" || doc.Calls[1].Glob != "pkg/d1/**" || doc.Calls[1].Query != "" || doc.Calls[3].Refusal != RefuseInvalidPattern {
		t.Fatalf("log %+v", doc.Calls[:4])
	}
}

func TestGlobRegexp(t *testing.T) {
	for _, c := range []struct {
		glob string
		yes  []string
		no   []string
	}{
		{"*.go", []string{"a.go", "x/y/a.go"}, []string{"a.go.txt", "a.md"}},
		{"internal/*.go", []string{"internal/a.go"}, []string{"internal/x/a.go", "a/internal/a.go"}},
		{"internal/**/*.go", []string{"internal/a.go", "internal/x/y/a.go"}, []string{"cmd/a.go"}},
		{"**/test_?.py", []string{"test_a.py", "x/test_b.py"}, []string{"x/test_ab.py"}},
		{"*.{ts,tsx}", []string{"a/b.ts", "b.tsx"}, []string{"b.js"}},
		{"a+b(c).go", []string{"a+b(c).go"}, []string{"aab(c).go"}},
	} {
		re, err := globRegexp(c.glob)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.yes {
			if !re.MatchString(p) {
				t.Fatalf("%s did not match %s", c.glob, p)
			}
		}
		for _, p := range c.no {
			if re.MatchString(p) {
				t.Fatalf("%s matched %s", c.glob, p)
			}
		}
	}
	if _, err := globRegexp("{a,b"); err == nil {
		t.Fatal("unclosed brace accepted")
	}
}

// TC-1535: the session keeps the ranges reads served, merged per file, and
// the lines searches showed; CheckCitation relates a cited range to them
// (overlap, strict containment, search hit), and the coverage continues
// across messages.
func TestSessionCoverageAndCitationCheck(t *testing.T) {
	x := newSession(t, Profile{OfferSubmit: true})
	s1 := startSession(t, x, nil)
	callAll(t, s1, "codeye_read_source", loc("app/b.go", 10, 20))
	callAll(t, s1, "codeye_read_source", loc("app/b.go", 30, 40))
	callAll(t, s1, "codeye_read_source", loc("secret/key.go", 1, 1))
	s1.Close()
	s2 := startSession(t, x, nil)
	callAll(t, s2, "codeye_read_source", loc("app/b.go", 21, 25))
	callAll(t, s2, "codeye_search_source", map[string]any{"text": "func Needle"})
	s2.Close()
	cov := x.Coverage()
	want := Coverage{Served: []FileRanges{{Path: "app/b.go", Ranges: []LineRange{{10, 25}, {30, 40}}}}, Hits: []FileLines{{Path: "app/a.go", Lines: []int{2}}}}
	if a, b := fmt.Sprint(cov), fmt.Sprint(want); a != b {
		t.Fatalf("coverage %s, want %s", a, b)
	}
	if sum := x.Summary(); fmt.Sprint(sum.Served) != fmt.Sprint(want.Served) {
		t.Fatalf("summary served %v", sum.Served)
	}
	for _, c := range []struct {
		path       string
		start, end int
		want       CitationCheck
		valid      bool
	}{
		{"app/b.go", 12, 24, CitationCheck{Overlaps: true, Contained: true}, true}, // across two adjacent reads
		{"app/b.go", 24, 31, CitationCheck{Overlaps: true}, true},                  // spans the gap
		{"app/b.go", 26, 29, CitationCheck{}, false},                               // in the gap
		{"app/b.go", 41, 50, CitationCheck{}, false},                               // after
		{"app/a.go", 1, 3, CitationCheck{SearchHit: true}, true},                   // holds a hit line
		{"app/a.go", 1, 1, CitationCheck{}, false},                                 // not the hit line
		{"secret/key.go", 1, 1, CitationCheck{}, false},                            // refused read
		{"app/b.go", 20, 10, CitationCheck{}, false},                               // malformed
		{"app/b.go", 10, 25, CitationCheck{Overlaps: true, Contained: true}, true}, // exactly
		{"app/b.go", 9, 25, CitationCheck{Overlaps: true, Contained: false}, true}, // one line before
		{"app/bb.go", 10, 25, CitationCheck{Overlaps: false, Contained: false}, false},
	} {
		got := CheckCitation(cov, c.path, c.start, c.end)
		if got != c.want || got.Valid() != c.valid {
			t.Fatalf("%s:%d-%d: %+v valid %v", c.path, c.start, c.end, got, got.Valid())
		}
	}
}

// TC-1536: the tool log is its own artifact under its schema; its digest
// chains every call; past MaxSessionLogBytes the log stops taking entries
// and says so, while the digest and counts still cover every call.
func TestSessionLogArtifact(t *testing.T) {
	x := newSession(t, Profile{OfferSubmit: true, WrapUpNote: "note", ToolCalls: 10})
	s, err := StartSession(platformIDs{source()}, x, nil)
	if err != nil {
		t.Fatal(err)
	}
	callAll(t, s, "codeye_read_source", loc("app/a.go", 1, 2))
	callAll(t, s, "codeye_search_source", map[string]any{"pattern": "Need+le", "glob": "*.go"})
	callAll(t, s, "codeye_list_files", map[string]any{"glob": "*.md"})
	callAll(t, s, "codeye_read_source", loc("secret/key.go", 1, 1))
	callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2)))
	callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("nope.go", 2, 2)))
	callAll(t, s, "codeye_shell", nil)
	for range 6 {
		callAll(t, s, "codeye_read_source", loc("app/a.go", 1, 1))
	}
	s.Close()
	art, err := x.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	var doc SessionLog
	if err := json.Unmarshal(art, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.LogCut || doc.Digest != SessionDigest(doc.Calls) || doc.Counts.Calls != 13 || doc.Counts.Logged != 13 || doc.WrapUpCall == 0 ||
		doc.Calls[4].Finding != "F1" || doc.Calls[5].Refusal != RefuseNotInSnapshot || doc.Calls[6].Tool != record.ToolUnknown {
		t.Fatalf("artifact %s", art)
	}
	validateSchema(t, "review-session.schema.json", art)
	// The example is the bytes this session writes; CODEYE_UPDATE_EXAMPLE=1
	// rewrites it.
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, art, "", "  ")
	pretty.WriteByte('\n')
	example := "../../../examples/review-session.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLE") == "1" {
		if err := os.WriteFile(example, pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(example); err != nil || !bytes.Equal(b, pretty.Bytes()) {
		t.Fatalf("examples/review-session.json is not what the session writes: %v", err)
	}

	// The cut: a session whose entries pass the bound.
	y := newSession(t, Profile{OfferSubmit: true, ToolCalls: 1500, Bytes: MaxSessionBytes})
	y.mu.Lock()
	big := strings.Repeat("p/", 2000) + "x.go"
	for range 2500 {
		y.note(SessionCall{Call: Call{Tool: ToolRead, Path: big, Refusal: RefuseNotInSnapshot}, Message: 1})
	}
	y.mu.Unlock()
	art, err = y.Artifact()
	if err != nil || len(art) > MaxSessionLogBytes {
		t.Fatalf("%v %d", err, len(art))
	}
	_ = json.Unmarshal(art, &doc)
	if !doc.LogCut || doc.Counts.Calls != 2500 || doc.Counts.Logged >= 2500 || len(doc.Calls) != doc.Counts.Logged || doc.Counts.Refused != 2500 || doc.Digest == SessionDigest(doc.Calls) {
		t.Fatalf("cut log: cut %v counts %+v", doc.LogCut, doc.Counts)
	}
	validateSchema(t, "review-session.schema.json", art)
}

// platformIDs is a source whose evidence IDs have the platform's shape.
type platformIDs struct{ fakeSource }

func (p platformIDs) EvidenceID(path string, start, end int) string {
	return record.ExcerptID("snapshot", path, "blob", start, end)
}

// validateSchema validates doc against a schema of schemas/ with the
// repository's validators (scripts/bundle_checks).
func validateSchema(t *testing.T, schema string, doc []byte) {
	t.Helper()
	if err := exec.Command("python3", "-c", "import jsonschema, referencing, yaml").Run(); err != nil {
		t.Log("not validated: python3 with jsonschema is required for schema validation")
		return
	}
	cmd := exec.Command("python3", "-c", `import json,sys
sys.path.insert(0,"../../../scripts")
from bundle_checks.common import make_validators
make_validators()[sys.argv[1]].validate(json.load(sys.stdin))`, schema)
	cmd.Stdin = bytes.NewReader(doc)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// TC-1537: a submission is checked (text bounded and screened, a known
// category and severity, every location through the gates and within its
// file), stored at once in the durable file, answered with its ID, and
// the same title and locations again answer the earlier ID; IDs continue
// across messages, and the sixty-first finding is refused.
func TestSubmitFinding(t *testing.T) {
	dir := t.TempDir()
	x := newSession(t, Profile{OfferSubmit: true, Dir: dir})
	s1 := startSession(t, x, nil)
	key := "api_key = \"" + "abcdefgh" + "ijklmnop\""
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{finding("Empty list"), "refused: invalid_arguments (locations)"},
		{finding("Empty list", loc("secret/key.go", 1, 1)), "refused: secret_withheld (locations[0])"},
		{finding("Empty list", loc("nope.go", 1, 1)), "refused: not_in_snapshot (locations[0])"},
		{finding("Empty list", loc("../x.go", 1, 1)), "refused: invalid_arguments (locations[0])"},
		{finding("Empty list", loc("app/a.go", 2, 9)), "refused: invalid_arguments (locations[0]: lines 2-9; the file has 3 lines)"},
		{finding("Empty list", loc("app/a.go", 0, 1)), "refused: invalid_arguments (locations[0]: lines 0-1; the file has 3 lines)"},
		{finding("two\nlines", loc("app/a.go", 1, 1)), "refused: invalid_arguments (title)"},
		{finding(strings.Repeat("t", MaxFindingTitle+1), loc("app/a.go", 1, 1)), "refused: invalid_arguments (title)"},
		{finding(key, loc("app/a.go", 1, 1)), "refused: secret_withheld (title)"},
		{func() map[string]any { f := finding("x", loc("app/a.go", 1, 1)); f["claim"] = "  "; return f }(), "refused: invalid_arguments (claim)"},
		{func() map[string]any { f := finding("x", loc("app/a.go", 1, 1)); f["category"] = "style"; return f }(), "refused: invalid_arguments (category)"},
		{func() map[string]any { f := finding("x", loc("app/a.go", 1, 1)); f["severity"] = "info"; return f }(), "refused: invalid_arguments (severity)"},
		{func() map[string]any {
			f := finding("x", loc("app/a.go", 1, 1))
			f["locations"] = "app/a.go:1"
			return f
		}(), "refused: invalid_arguments"},
	} {
		texts, isErr := callAll(t, s1, "codeye_submit_finding", c.args)
		if !isErr || texts[0] != c.want {
			t.Fatalf("%v: %q", c.args, texts)
		}
	}
	if texts, _ := callAll(t, s1, "codeye_submit_finding", finding(" Empty  list ", loc("app/a.go", 2, 2), loc("app/b.go", 1, 3))); texts[0] != "accepted: F1" {
		t.Fatal(texts)
	}
	// The same title and locations (in another order, other spacing) answer
	// the earlier ID; another title or location is a new finding.
	if texts, _ := callAll(t, s1, "codeye_submit_finding", finding("Empty list", loc("app/b.go", 1, 3), loc("app/a.go", 2, 2))); texts[0] != "accepted: F1 (already stored)" {
		t.Fatal(texts)
	}
	if texts, _ := callAll(t, s1, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2))); texts[0] != "accepted: F2" {
		t.Fatal(texts)
	}
	s1.Close()
	// The findings are readable from the durable file without the server.
	got, err := ReadFindings(dir)
	if err != nil || len(got) != 2 || got[0].ID != "F1" || got[0].Title != "Empty list" || len(got[0].Locations) != 2 || got[1].Message != 1 || got[0].Call != 14 {
		t.Fatalf("%v %+v", err, got)
	}
	s2 := startSession(t, x, nil)
	for i := 3; i <= MaxFindings; i++ {
		if texts, _ := callAll(t, s2, "codeye_submit_finding", finding(fmt.Sprintf("Finding %d", i), loc("app/b.go", i, i))); texts[0] != fmt.Sprintf("accepted: F%d", i) {
			t.Fatal(texts)
		}
	}
	if texts, isErr := callAll(t, s2, "codeye_submit_finding", finding("One more", loc("app/b.go", 1, 1))); !isErr || texts[0] != "refused: finding_limit_reached (60 findings are stored)" {
		t.Fatal(texts)
	}
	if texts, _ := callAll(t, s2, "codeye_submit_finding", finding("Finding 7", loc("app/b.go", 7, 7))); texts[0] != "accepted: F7 (already stored)" {
		t.Fatal(texts)
	}
	s2.Close()
	got, err = ReadFindings(dir)
	if err != nil || len(got) != MaxFindings || got[59].ID != "F60" || got[59].Message != 2 || !slices.EqualFunc(got, x.Findings(), func(a, b Finding) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
		t.Fatalf("%v %d", err, len(got))
	}
	if sum := x.Summary(); sum.Counts.Findings != MaxFindings || sum.Counts.Budgeted != 0 {
		t.Fatalf("%+v", sum.Counts)
	}
	// A write cut short by a stop is not a finding; a broken whole line is
	// an error.
	f, _ := os.OpenFile(filepath.Join(dir, findingsFile), os.O_WRONLY|os.O_APPEND, 0)
	_, _ = f.WriteString(`{"id":"F61","tit`)
	_ = f.Close()
	if got, err := ReadFindings(dir); err != nil || len(got) != MaxFindings {
		t.Fatalf("torn line: %v %d", err, len(got))
	}
	_ = os.WriteFile(filepath.Join(dir, findingsFile), []byte("{\"id\":\n"), 0o600)
	if _, err := ReadFindings(dir); err == nil {
		t.Fatal("a broken line was read")
	}
	// A second session cannot take over the same store.
	if _, err := NewSession(Profile{OfferSubmit: true, Dir: dir}); err == nil {
		t.Fatal("two sessions share one findings file")
	}
}

// A store that cannot take the finding answers a refusal and keeps nothing.
func TestSubmitFindingStoreFailure(t *testing.T) {
	x := newSession(t, Profile{OfferSubmit: true, Dir: t.TempDir()})
	_ = x.store.Close()
	s := startSession(t, x, nil)
	if texts, isErr := callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2))); !isErr || texts[0] != "refused: "+RefuseStoreFailed {
		t.Fatal(texts)
	}
	if len(x.Findings()) != 0 {
		t.Fatal("a finding the store refused was kept")
	}
}

// TC-1538: once 80% of the session's tool calls or time is used, or the
// worker starts it, every tool result carries the profile's note as a
// after a blank line in its one text, refusals and submissions too; an
// empty note appends nothing.
func TestWrapUpNote(t *testing.T) {
	const note = "fixed note"
	x := newSession(t, Profile{OfferSubmit: true, ToolCalls: 10, WrapUpNote: note})
	s := startSession(t, x, nil)
	for i := range 12 {
		texts, _ := callAll(t, s, "codeye_read_source", loc("app/a.go", 1, 1))
		if wrap := strings.HasSuffix(texts[0], "\n\n"+note); wrap != (i >= 7) || len(texts) != 1 {
			t.Fatalf("call %d: %q", i, texts)
		}
	}
	texts, _ := callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2)))
	if len(texts) != 1 || texts[0] != "accepted: F1\n\n"+note {
		t.Fatal(texts)
	}
	if sum := x.Summary(); sum.WrapUpCall != 8 || sum.Counts.Bytes != 10*len("package app\n") {
		t.Fatalf("summary %+v", sum)
	}

	// By time: the clock starts with the first message.
	now := time.Unix(1000, 0)
	y := newSession(t, Profile{OfferSubmit: true, Timeout: 10 * time.Minute, WrapUpNote: note})
	y.now = func() time.Time { return now }
	s2 := startSession(t, y, nil)
	now = now.Add(7*time.Minute + 59*time.Second)
	if texts, _ := callAll(t, s2, "codeye_list_files", nil); strings.Contains(texts[0], note) {
		t.Fatal(texts)
	}
	now = now.Add(time.Second)
	if texts, _ := callAll(t, s2, "codeye_read_source", loc("nope.go", 1, 1)); texts[0] != "refused: not_in_snapshot\n\n"+note {
		t.Fatal(texts)
	}

	// Started by the worker; no note, nothing appended.
	z := newSession(t, Profile{OfferSubmit: true, WrapUpNote: note})
	s3 := startSession(t, z, nil)
	z.WrapUpNow()
	if texts, _ := callAll(t, s3, "codeye_list_files", nil); !strings.HasSuffix(texts[0], "\n\n"+note) {
		t.Fatal(texts)
	}
	w := newSession(t, Profile{OfferSubmit: true, ToolCalls: 2})
	s4 := startSession(t, w, nil)
	w.WrapUpNow()
	for range 3 {
		if texts, _ := callAll(t, s4, "codeye_list_files", nil); len(texts) != 1 || strings.HasSuffix(texts[0], "\n\n") {
			t.Fatal(texts)
		}
	}
	if w.Summary().WrapUpCall != 0 {
		t.Fatal("an empty note started a wrap-up")
	}
}

// A source that fails while a session tool reads it ends the message's
// request and marks the session.
func TestSessionSourceFailure(t *testing.T) {
	var cause error
	x := newSession(t, Profile{OfferSubmit: true})
	s, _ := StartSession(failing{source()}, x, func(c error) { cause = c })
	defer s.Close()
	if texts, _ := callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2))); texts[0] != "refused: unreadable (locations[0])" {
		t.Fatal(texts)
	}
	if !errors.Is(cause, ErrSourceFailed) || !x.Summary().SourceFailed || !s.Close().SourceFailed {
		t.Fatal("source failure not reported")
	}
}

type failing struct{ fakeSource }

func (f failing) Lines(string) ([]string, string, error) { return nil, "", errors.New("blob changed") }

// The artifact schema names exactly the session's refusal codes and tools.
func TestSessionSchemaVocabulary(t *testing.T) {
	b, err := os.ReadFile("../../../schemas/review-session.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs struct {
			Call struct {
				Properties struct {
					Tool    struct{ Enum []string } `json:"tool"`
					Refusal struct{ Enum []string } `json:"refusal"`
				} `json:"properties"`
			} `json:"call"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	p := schema.Defs.Call.Properties
	if !slices.Equal(p.Refusal.Enum, SessionRefusals) || !slices.Equal(p.Tool.Enum, []string{ToolRead, ToolSearch, ToolList, ToolSubmit, record.ToolUnknown}) {
		t.Fatalf("schema %v %v", p.Tool.Enum, p.Refusal.Enum)
	}
}

// A session that was closed takes no further call, even on a message
// server that is still open: nothing is answered as accepted that the
// durable store did not take.
func TestClosedSessionStoresNothing(t *testing.T) {
	dir := t.TempDir()
	x := newSession(t, Profile{OfferSubmit: true, Dir: dir})
	s := startSession(t, x, nil)
	if texts, _ := callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2))); texts[0] != "accepted: F1" {
		t.Fatal(texts)
	}
	_ = x.Close()
	for _, c := range []struct {
		tool string
		args map[string]any
	}{{"codeye_submit_finding", finding("Another", loc("app/a.go", 1, 1))}, {"codeye_read_source", loc("app/a.go", 1, 1)}} {
		if texts, isErr := callAll(t, s, c.tool, c.args); !isErr || strings.HasPrefix(texts[0], "accepted") || !strings.HasPrefix(texts[0], "refused") {
			t.Fatalf("%s after Close: %q", c.tool, texts)
		}
	}
	got, err := ReadFindings(dir)
	if err != nil || len(got) != 1 || len(x.Findings()) != 1 || x.Summary().Counts.Calls != 1 {
		t.Fatalf("%v %d %d %+v", err, len(got), len(x.Findings()), x.Summary().Counts)
	}
	// The store refuses on its own too, whatever reaches it after Close.
	x.mu.Lock()
	err = x.storeFinding(Finding{ID: "F2"})
	x.mu.Unlock()
	if err == nil {
		t.Fatal("a closed store took a finding")
	}
}

// failingStore is the findings file with one write or sync made to fail,
// a write after writing half of its bytes.
type failingStore struct {
	*os.File
	failWrite, failSync, failTruncate bool
}

func (f *failingStore) Write(b []byte) (int, error) {
	if f.failWrite {
		f.failWrite = false
		n, _ := f.File.Write(b[:len(b)/2])
		return n, errors.New("disk full")
	}
	return f.File.Write(b)
}

func (f *failingStore) Sync() error {
	if f.failSync {
		f.failSync = false
		return errors.New("sync failed")
	}
	return f.File.Sync()
}

func (f *failingStore) Truncate(n int64) error {
	if f.failTruncate {
		return errors.New("truncate failed")
	}
	return f.File.Truncate(n)
}

// A write or sync that fails is taken back: the refused finding leaves no
// partial line and no line on disk, its ID is not used, and the next
// finding is read back whole. A failure that cannot be taken back refuses
// every later finding.
func TestFindingStoreTakesBackAFailedWrite(t *testing.T) {
	dir := t.TempDir()
	x := newSession(t, Profile{OfferSubmit: true, Dir: dir})
	fs := &failingStore{File: x.store.(*os.File)}
	x.store = fs
	s := startSession(t, x, nil)
	submit := func(title string, line int) string {
		texts, _ := callAll(t, s, "codeye_submit_finding", finding(title, loc("app/b.go", line, line)))
		return texts[0]
	}
	fs.failWrite = true
	if got := submit("Torn", 1); got != "refused: "+RefuseStoreFailed {
		t.Fatal(got)
	}
	if got := submit("After the torn write", 2); got != "accepted: F1" {
		t.Fatal(got)
	}
	fs.failSync = true
	if got := submit("Not synced", 3); got != "refused: "+RefuseStoreFailed {
		t.Fatal(got)
	}
	if got := submit("Not synced", 3); got != "accepted: F2" {
		t.Fatal(got)
	}
	got, err := ReadFindings(dir)
	if err != nil || len(got) != 2 || got[0].Title != "After the torn write" || got[1].ID != "F2" || got[1].Title != "Not synced" {
		t.Fatalf("%v %+v", err, got)
	}
	fs.failWrite, fs.failTruncate = true, true
	if got := submit("Cannot take back", 4); got != "refused: "+RefuseStoreFailed {
		t.Fatal(got)
	}
	fs.failTruncate = false
	if got := submit("Later", 5); got != "refused: "+RefuseStoreFailed {
		t.Fatalf("a broken store took a finding: %q", got)
	}
	if len(x.Findings()) != 2 {
		t.Fatal(x.Findings())
	}
}

// bigSource is one file of size bytes of letters, in lines of lineBytes.
type bigSource struct{ lines []string }

func (b bigSource) Files() []File {
	n := 0
	for _, l := range b.lines {
		n += len(l) + 1
	}
	return []File{{Path: "big/letters.go", Size: int64(n)}}
}

func (b bigSource) Lines(p string) ([]string, string, error) {
	if p != "big/letters.go" {
		return nil, RefuseNotInSnapshot, nil
	}
	return b.lines, "", nil
}

func (bigSource) EvidenceID(string, int, int) string { return "ev_big" }

func letters(total, lineBytes int) bigSource {
	var lines []string
	for total > 0 {
		n := min(total, lineBytes)
		lines = append(lines, strings.Repeat("a", n))
		total -= n
	}
	return bigSource{lines}
}

// A pattern search is bounded: a pattern that compiles to a large program
// is refused, a match reads a line's first MaxPatternLineBytes bytes, and
// one search stops at its time limit with a cut note; the request's end
// stops it within a line, so Close does not wait for it. The costliest
// pattern found within the bounds is measured on a 4 MiB file.
func TestPatternSearchIsBounded(t *testing.T) {
	for _, p := range []string{`\pL{1000}x`, `.{300}x`, `(a*){100}x`} {
		x := newSession(t, Profile{OfferSubmit: true})
		s := startSession(t, x, nil)
		if texts, isErr := callAll(t, s, "codeye_search_source", map[string]any{"pattern": p}); !isErr || !strings.HasPrefix(texts[0], "refused: invalid_pattern (the pattern compiles to ") {
			t.Fatalf("%s: %q", p, texts)
		}
	}
	// The costliest of these candidates on a line of letters, at most
	// MaxPatternInsts instructions each.
	line := strings.Repeat("a", MaxPatternLineBytes)
	worst, cost := "", time.Duration(0)
	for _, p := range []string{`\pL{250}x`, `.{250}x`, `(?:a?){80}a{80}x`, `(a*){60}x`, `(\pL|\pN){80}x`, `[\pL\pN]{250}x`} {
		if n := patternSize(p); n > MaxPatternInsts {
			t.Fatalf("%s: %d instructions", p, n)
		}
		re := regexp.MustCompile(p)
		start := time.Now()
		re.MatchString(line)
		if d := time.Since(start); d > cost {
			worst, cost = p, d
		}
	}
	t.Logf("costliest pattern %s: %v per %d-byte line", worst, cost, MaxPatternLineBytes)

	for _, src := range []bigSource{letters(4<<20, 4096), letters(4<<20, 4<<20)} {
		x := newSession(t, Profile{OfferSubmit: true})
		s, err := StartSession(src, x, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.searchTime = time.Second
		start := time.Now()
		texts, _ := callAll(t, s, "codeye_search_source", map[string]any{"pattern": worst})
		took := time.Since(start)
		t.Logf("%d lines: %v, %q", len(src.lines), took, texts[0])
		if took > time.Second+4*cost+2*time.Second {
			t.Fatalf("search took %v", took)
		}
		if len(src.lines) > 1 && !strings.Contains(texts[0], "(search cut: one search runs at most 1 seconds") {
			t.Fatalf("no time cut: %q", texts[0])
		}
		s.Close()
	}

	// Close ends a running search within one line's matching.
	x := newSession(t, Profile{OfferSubmit: true})
	s, err := StartSession(letters(64<<20, 4096), x, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []string, 1)
	go func() {
		texts, _ := callAll(t, s, "codeye_search_source", map[string]any{"pattern": worst})
		done <- texts
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	s.Close()
	if took := time.Since(start); took > 4*cost+2*time.Second {
		t.Fatalf("Close waited %v for a search", took)
	}
	<-done
}

// TC-1532: a session that does not choose OfferSubmit (a recheck session,
// which reads and searches only) lists three tools and no word of the
// submission tool, refuses a call to it as an unknown tool, stores
// nothing, answers a spent budget without naming it, and cannot be given
// a findings folder.
func TestReadOnlySessionOffersNoSubmission(t *testing.T) {
	if _, err := NewSession(Profile{Dir: t.TempDir()}); err == nil {
		t.Fatal("a findings folder without the submission tool")
	}
	x := newSession(t, Profile{ToolCalls: 1})
	s := startSession(t, x, nil)
	if got := toolNames(t, s); !slices.Equal(got, []string{ToolRead, ToolSearch, ToolList}) {
		t.Fatalf("tools %v", got)
	}
	_, out := rpc(t, s, s.token, "tools/list", nil)
	if b, _ := json.Marshal(out); strings.Contains(string(b), ToolSubmit) {
		t.Fatal("the tool list names the submission tool")
	}
	if texts, isErr := callAll(t, s, "codeye_submit_finding", finding("Empty list", loc("app/a.go", 2, 2))); !isErr || texts[0] != "refused: "+RefuseInvalid {
		t.Fatal(texts)
	}
	if texts, _ := callAll(t, s, "codeye_list_files", nil); texts[0] != ReadOnlyBudgetMessage {
		t.Fatal(texts)
	}
	art, _ := x.Artifact()
	var doc SessionLog
	_ = json.Unmarshal(art, &doc)
	if len(x.Findings()) != 0 || x.store != nil || doc.Calls[0].Tool != record.ToolUnknown || doc.Counts.Submissions != 0 || doc.Counts.Unknown != 1 {
		t.Fatalf("%+v", doc)
	}
}

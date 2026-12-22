package reposettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const example = `# CODEYE settings for this repository
version: 1
exclude:
  - "gen/**"           # generated code
  - "**/*_test_data.go"
  - third_party/
include:
  - services/api
disable_rules:
  python.ruff:
    - E501
  javascript.eslint:
    - "@typescript-eslint/no-explicit-any"
`

var catalog = Catalog{"python.ruff": "", "javascript.eslint": "", "go.vet": "", "secrets.gitleaks": PurposeSecrets}

// TC-760: the documented example parses into its four keys.
func TestParseTheDocumentedExample(t *testing.T) {
	s, reason := Parse([]byte(example), catalog)
	if reason != "" {
		t.Fatalf("refused: %s", reason)
	}
	if !slices.Equal(s.Exclude, []string{"gen/**", "**/*_test_data.go", "third_party/"}) || !slices.Equal(s.Include, []string{"services/api"}) {
		t.Fatalf("lists %+v", s)
	}
	want := []Rule{{"python.ruff", "E501"}, {"javascript.eslint", "@typescript-eslint/no-explicit-any"}}
	if !slices.Equal(s.DisableRules, want) || len(s.Rejected) != 0 {
		t.Fatalf("rules %+v rejected %+v", s.DisableRules, s.Rejected)
	}
}

// TC-761: hostile files are refused as a whole and nothing of them is
// expanded, included or looked up.
func TestHostileFilesAreRefused(t *testing.T) {
	deep := "version: 1\na:\n  b:\n    c:\n      d:\n        e: x\n"
	var many strings.Builder
	many.WriteString("version: 1\nexclude:\n")
	for i := range 1200 {
		many.WriteString("  - p" + strconv.Itoa(i) + "\n")
	}
	bomb := "version: 1\nbase: &a [x, x, x]\nexclude: *a\n"
	cases := map[string]struct{ raw, reason string }{
		"huge":             {"version: 1\n# " + strings.Repeat("x", MaxFileBytes), ReasonTooLarge},
		"deep":             {deep, ReasonTooDeep},
		"many":             {many.String(), ReasonTooManyEntries},
		"anchor and alias": {bomb, ReasonUnsupportedSyntax},
		"alias":            {"version: 1\nexclude: *a\n", ReasonUnsupportedSyntax},
		"tag":              {"version: !!int 1\n", ReasonUnsupportedSyntax},
		"merge key":        {"version: 1\nx:\n  <<: y\n", ReasonUnsupportedSyntax},
		"documents":        {"version: 1\n---\nversion: 1\n", ReasonUnsupportedSyntax},
		"directive":        {"%YAML 1.2\nversion: 1\n", ReasonUnsupportedSyntax},
		"flow map":         {"version: 1\nexclude: {a: b}\n", ReasonUnsupportedSyntax},
		"flow list":        {"version: 1\nexclude: [a, b]\n", ReasonUnsupportedSyntax},
		"block scalar":     {"version: 1\nexclude: |\n  a\n", ReasonUnsupportedSyntax},
		"tab indent":       {"version: 1\nexclude:\n\t- a\n", ReasonUnsupportedSyntax},
		"escape":           {"version: 1\nexclude:\n  - \"\\x41\"\n", ReasonUnsupportedSyntax},
		"env expansion":    {"version: 1\nexclude:\n  - ${HOME}\n", ""},
		"not utf-8":        {"version: 1\nexclude:\n  - \xff\xfe\n", ReasonNotUTF8},
		"nul":              {"version: 1\x00\n", ReasonNotUTF8},
		"duplicate key":    {"version: 1\nversion: 1\n", ReasonDuplicateKey},
		"no version":       {"exclude:\n  - a\n", ReasonVersionMissing},
		"version 2":        {"version: 2\n", ReasonVersionUnknown},
		"a list":           {"- version\n", ReasonNotAMapping},
		"unterminated":     {"version: 1\nexclude:\n  - \"a\n", ReasonSyntaxError},
		"bad indent":       {"version: 1\nexclude:\n  - a\n   - b\n", ReasonSyntaxError},
		"map in list":      {"version: 1\nexclude:\n  - a: b\n", ReasonUnsupportedSyntax},
		"include file":     {"version: 1\n!include other.yml\n", ReasonSyntaxError},
		"tagged include":   {"version: 1\nexclude: !include other.yml\n", ReasonUnsupportedSyntax},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, reason := Parse([]byte(c.raw), catalog)
			if reason != c.reason {
				t.Fatalf("reason %q, want %q (%+v)", reason, c.reason, s)
			}
		})
	}
	// "${HOME}" is not expanded: it is refused as its own text (braces are
	// not part of the pattern syntax).
	s, _ := Parse([]byte(cases["env expansion"].raw), catalog)
	if len(s.Exclude) != 0 || len(s.Rejected) != 1 || s.Rejected[0].Value != "${HOME}" || s.Rejected[0].Reason != ReasonInvalidPattern {
		t.Fatalf("expansion %+v", s)
	}
}

// TC-762: entries are refused one by one, with a reason and only safe text
// shown back; unknown keys are reported and not obeyed.
func TestEntriesAreRefusedOneByOne(t *testing.T) {
	raw := "version: 1\n" +
		"exclude:\n  - /etc/passwd\n  - ../outside\n  - a/../b\n  - \"a\\\\b\"\n  - \"[ab]\"\n  - a/**x/b\n  - \"\"\n  - ok/**\n  - ok/**\n  - \"a\u202eb\"\n" +
		"include:\n  - /abs\n  - ../up\n  - src/\n" +
		"disable_rules:\n  secrets.gitleaks:\n    - generic-api-key\n  no.such:\n    - X\n  python.ruff:\n    - E501\n    - \"bad rule\"\n    - E501\n  go.vet: printf\n" +
		"tools:\n  ruff: /usr/bin/evil\n" +
		"model: gpt\n" +
		"\"<script>\": 1\n"
	s, reason := Parse([]byte(raw), catalog)
	if reason != "" {
		t.Fatalf("refused: %s", reason)
	}
	if !slices.Equal(s.Exclude, []string{"ok/**"}) || !slices.Equal(s.Include, []string{"src"}) || !slices.Equal(s.DisableRules, []Rule{{"python.ruff", "E501"}}) {
		t.Fatalf("applied %+v", s)
	}
	got := map[string]int{}
	for _, x := range s.Rejected {
		got[x.Entry+":"+x.Reason]++
		if x.Value != "" && SafeValue(x.Value) != x.Value {
			t.Fatalf("unsafe value shown: %q", x.Value)
		}
		if strings.Contains(x.Value, "<") || strings.ContainsRune(x.Value, '\u202e') {
			t.Fatalf("markup or bidi control shown: %+v", x)
		}
	}
	want := map[string]int{
		"exclude:absolute_path": 2, "exclude:parent_path": 2, "exclude:invalid_pattern": 4, "exclude:duplicate": 1,
		"include:absolute_path": 1, "include:parent_path": 1,
		"disable_rules:secrets_not_disableable": 1, "disable_rules:unknown_analyzer": 1, "disable_rules:invalid_rule": 1,
		"disable_rules:duplicate": 1, "disable_rules:not_a_list": 1,
		"key:unknown_key": 3,
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d, want %d (all %v)", k, got[k], n, got)
		}
	}
	for _, x := range s.Rejected {
		if x.Entry == "key" && x.Value == "<script>" {
			t.Fatal("an unsafe key name was echoed")
		}
	}
}

// TC-763: the bounded glob syntax.
func TestPatternMatching(t *testing.T) {
	cases := []struct {
		pattern string
		yes, no []string
	}{
		{"gen", []string{"gen", "gen/a.go", "gen/x/y.go"}, []string{"src/gen/a.go", "generated/a.go"}},
		{"gen/", []string{"gen/a.go"}, []string{"gen", "src/gen/a.go"}},
		{"gen/**", []string{"gen/a.go", "gen/x/y.go"}, []string{"src/gen/a.go"}},
		{"**/gen/**", []string{"gen/a.go", "src/gen/a.go", "a/b/gen/c/d.go"}, []string{"generated/a.go"}},
		{"*.pb.go", []string{"x.pb.go"}, []string{"a/x.pb.go", "x.go"}},
		{"**/*.pb.go", []string{"x.pb.go", "a/b/x.pb.go"}, []string{"a/x.pb.gox"}},
		{"src/?.go", []string{"src/a.go"}, []string{"src/ab.go", "src/a/b.go"}},
		{"src/*/testdata", []string{"src/x/testdata/f.json"}, []string{"src/testdata/f.json", "src/x/y/testdata/f"}},
		{"**", []string{"a", "a/b/c"}, nil},
		{"a/**/b", []string{"a/b", "a/x/b", "a/x/y/b/z"}, []string{"a/xb", "b/a/b"}},
		{"*", []string{"a", "a/b"}, nil},
		{"vendor/*.go", []string{"vendor/a.go"}, []string{"vendor/a/b.go"}},
		{"한글/**", []string{"한글/파일.go"}, []string{"한/파일.go"}},
		{"*a*a*a*a*a*a*a*ab", nil, []string{strings.Repeat("a", 200)}},
		{"*a?c*", []string{"xaycz", "ayc"}, []string{"ac", "a/yc"}},
	}
	for _, c := range cases {
		p, why := compilePattern(c.pattern)
		if why != "" {
			t.Fatalf("%s refused: %s", c.pattern, why)
		}
		for _, path := range c.yes {
			if !p.matches(path) {
				t.Errorf("%s should match %s", c.pattern, path)
			}
		}
		for _, path := range c.no {
			if p.matches(path) {
				t.Errorf("%s should not match %s", c.pattern, path)
			}
		}
	}
	refused := map[string]string{
		"/abs": ReasonAbsolutePath, "C:/x": ReasonAbsolutePath, "a\\b": ReasonAbsolutePath, "..": ReasonParentPath, "a/../b": ReasonParentPath,
		"./a": ReasonInvalidPattern, "a//b": ReasonInvalidPattern, "a**": ReasonInvalidPattern, "[a]": ReasonInvalidPattern, "{a,b}": ReasonInvalidPattern,
		"!a": ReasonInvalidPattern, "a\tb": ReasonInvalidPattern, strings.Repeat("a/", 17) + "a": ReasonInvalidPattern,
		"**/**/**/**/**": ReasonInvalidPattern, strings.Repeat("x", 300): ReasonInvalidPattern,
		strings.Repeat("*a", 9): ReasonInvalidPattern, "?" + strings.Repeat("x", 63): ReasonInvalidPattern,
	}
	for p, want := range refused {
		if _, why := compilePattern(p); why != want {
			t.Errorf("%q: %q, want %q", p, why, want)
		}
	}
}

// worstFile is the costliest file the parser accepts: the full pattern
// cost spent on components after a "**" that hold the longest wildcard
// components, and the rest of the pattern count on long literal paths.
func worstFile() string {
	var b strings.Builder
	b.WriteString("version: 1\nexclude:\n")
	// Each long wildcard component after a "**" reads every component of a
	// path; "*" also matches it, so every later one is tried at every
	// position too. The last component ends in a rune no path has.
	long := strings.Repeat("*a", 8)[:15] + strings.Repeat("?", 47) // 8 stars, 62 runes
	shapes := []string{
		"**/" + long + "b/" + long + "b/" + long, // cost 7
		"**/" + strings.Repeat("*/", 14) + "*",   // cost 31, every part at every position
	}
	cost := []int{7, 31}
	spent, k := 0, 0
	for i := range MaxPatterns {
		switch {
		case spent+cost[i%2] <= MaxPatternCost:
			spent += cost[i%2]
			// Distinct by the last rune, which no run of a's matches.
			fmt.Fprintf(&b, "  - \"%s%c\"\n", shapes[i%2], rune('b'+k))
			k++
		default:
			lit := strings.Repeat(strings.Repeat("a", 14)+"/", 15) + fmt.Sprintf("z%d", i)
			fmt.Fprintf(&b, "  - \"%s\"\n", lit)
		}
	}
	return b.String()
}

// TC-763: matching is linear in the paths whatever the file says. The
// worst accepted file over a manifest of long paths that keep every
// wildcard alive does at most a fixed multiple of the path bytes in
// matching steps (a count, not a time), a second pass over the same
// manifest matches nothing again (the per-path cache), and a file over
// the cost budget is refused entry by entry.
func TestPatternMatchingIsBounded(t *testing.T) {
	s, reason := Parse([]byte(worstFile()), catalog)
	if reason != "" || len(s.Exclude) != MaxPatterns || len(s.Rejected) != 0 {
		t.Fatalf("worst file: %q, %d patterns, rejected %+v", reason, len(s.Exclude), s.Rejected)
	}
	// Paths of about 4 KB: components that start every wildcard, and
	// components the literal patterns compare in full.
	var paths []string
	pathBytes, bound := int64(0), int64(0)
	for i := range 400 {
		comp := strings.Repeat("a", 200)
		if i%2 == 1 {
			comp = strings.Repeat("a", 14)
		}
		p := strings.TrimSuffix(strings.Repeat(comp+"/", 4000/(len(comp)+1)), "/") + fmt.Sprintf("/c%d", i)
		paths = append(paths, p)
		n, l := int64(strings.Count(p, "/")+1), int64(len(p))
		pathBytes += l
		// The documented bound: every cost unit tries every component and
		// reads the whole path once, every pattern compares its anchored
		// parts once and reads at most the path in them.
		bound += MaxPatternCost*(n+1+l) + MaxPatterns*(maxPatternComponents+l)
	}
	m := manifestOf(paths...)
	a := Build(s, domain.Scope{Kind: "full"})
	start := time.Now()
	first := a.CountExcluded(m)
	steps := a.MatchSteps()
	if steps == 0 || steps > bound {
		t.Fatalf("%d steps over %d path bytes, bound %d", steps, pathBytes, bound)
	}
	_ = a.View(m)
	if a.CountExcluded(m) != first || a.MatchSteps() != steps {
		t.Fatalf("a second pass matched again: %d steps after %d", a.MatchSteps(), steps)
	}
	t.Logf("%d paths, %d bytes: %d steps (%.1f per byte, bound %.1f), %v", len(paths), pathBytes, steps, float64(steps)/float64(pathBytes), float64(bound)/float64(pathBytes), time.Since(start))

	// One more costly pattern is refused, not matched.
	over := strings.Replace(worstFile(), "exclude:\n", "exclude:\n  - \"**/*/*/*/*.x\"\n", 1)
	s, _ = Parse([]byte(over), catalog)
	if !slices.ContainsFunc(s.Rejected, func(r Rejection) bool { return r.Reason == ReasonPatternBudget }) {
		t.Fatalf("over the budget: %+v", s.Rejected)
	}
}

func entry(p string) source.Entry {
	n := int64(1)
	return source.Entry{Path: p, Kind: "file", Size: &n, SHA256: strings.Repeat("a", 64), Mode: 0o644}
}

func manifestOf(paths ...string) source.Manifest {
	m := source.Manifest{Entries: []source.Entry{}}
	for _, p := range paths {
		m.Entries = append(m.Entries, entry(p))
	}
	return m
}

// TC-764: include narrows the run scope, an include outside the requested
// scope and settings that would leave nothing are refused, and the
// settings file itself is never excluded.
func TestResolveScopeAndEverything(t *testing.T) {
	m := manifestOf(".codeye.yml", "a/x.go", "b/y.go", "gen/z.go")
	full := domain.Scope{Kind: "full"}
	s := Resolve(Settings{Exclude: []string{"gen"}, Include: []string{"a", "gen"}}, full, m)
	a := Build(s, full)
	if !slices.Equal(a.Effective.Paths, []string{".codeye.yml", "a", "gen"}) || a.Effective.Kind != "paths" {
		t.Fatalf("effective %+v", a.Effective)
	}
	if a.Exclusion("b/y.go") != OutsideInclude || a.Exclusion("gen/z.go") != 0 || a.Excludes("a/x.go") || a.Excludes(FileName) || a.CountExcluded(m) != 2 {
		t.Fatalf("exclusions b=%d gen=%d count=%d", a.Exclusion("b/y.go"), a.Exclusion("gen/z.go"), a.CountExcluded(m))
	}
	// A run that asked for b only: an include of a shares nothing with it.
	only := domain.Scope{Kind: "paths", Paths: []string{"b"}}
	s = Resolve(Settings{Include: []string{"a"}}, only, m)
	if len(s.Include) != 0 || len(s.Rejected) != 1 || s.Rejected[0].Reason != ReasonIncludeOutsideScope || Build(s, only).Effective.Kind != "paths" ||
		!slices.Equal(Build(s, only).Effective.Paths, []string{"b"}) {
		t.Fatalf("outside %+v", s)
	}
	// The requested paths narrow to the overlap.
	both := domain.Scope{Kind: "paths", Paths: []string{"a/x.go", "b"}}
	if eff := Build(Settings{Include: []string{"a"}}, both).Effective; !slices.Equal(eff.Paths, []string{"a/x.go"}) {
		t.Fatalf("overlap %+v", eff)
	}
	// Everything excluded: neither list applies, rules still do.
	for _, set := range []Settings{{Exclude: []string{"**"}}, {Exclude: []string{"*"}}, {Include: []string{"missing"}}, {Exclude: []string{"a", "b", "gen"}}} {
		set.DisableRules = []Rule{{"go.vet", "printf"}}
		s := Resolve(set, full, m)
		if len(s.Exclude)+len(s.Include) != 0 || len(s.DisableRules) != 1 || s.Rejected[len(s.Rejected)-1].Reason != ReasonExcludesEverything {
			t.Fatalf("%+v resolved to %+v", set, s)
		}
		if a := Build(s, full); a.CountExcluded(m) != 0 || !a.Active() {
			t.Fatalf("%+v still excludes", set)
		}
	}
	// The secrets analyzer's own view: the requested scope.
	if Build(Settings{Include: []string{"a"}}, full).Requested.Kind != "full" {
		t.Fatal("requested scope lost")
	}
}

func TestViewMarksOnlyExcludedFiles(t *testing.T) {
	m := manifestOf("a/x.go", "gen/z.go", ".codeye.yml")
	m.Entries[0].ExcludedReason = ""
	a := Build(Settings{Exclude: []string{"gen", "**/*.yml"}}, domain.Scope{Kind: "full"})
	v := a.View(m)
	if v.Entries[1].ExcludedReason != ViewExcluded || v.Entries[0].ExcludedReason != "" || v.Entries[2].ExcludedReason != "" {
		t.Fatalf("view %+v", v.Entries)
	}
	if m.Entries[1].ExcludedReason != "" {
		t.Fatal("the view changed the manifest")
	}
	if Build(Settings{}, domain.Scope{}).View(m).Entries[1].ExcludedReason != "" {
		t.Fatal("an empty effect changed the view")
	}
}

func snapshotWith(t *testing.T, files map[string]string) source.Snapshot {
	t.Helper()
	dir := t.TempDir()
	m := source.Manifest{Entries: []source.Entry{}}
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(content))
		n := int64(len(content))
		m.Entries = append(m.Entries, source.Entry{Path: p, Kind: "file", Size: &n, SHA256: hex.EncodeToString(sum[:]), Mode: 0o644})
	}
	slices.SortFunc(m.Entries, func(a, b source.Entry) int { return strings.Compare(a.Path, b.Path) })
	return source.Snapshot{SnapshotDir: dir, Manifest: m}
}

// TC-765: what the worker records for each kind of file.
func TestMakeRecordsEveryState(t *testing.T) {
	full := domain.Scope{Kind: "full"}
	s := snapshotWith(t, map[string]string{FileName: "version: 1\nexclude:\n  - gen\nfoo: bar\n", "gen/a.go": "x", "main.go": "y", "sub/.codeye.yml": "version: 1\nexclude:\n  - '**'\n", "x/.codeye.yaml": ""})
	rec, a := Make(Input{Snapshot: s, Requested: full, Catalog: catalog})
	if rec.State != StateApplied || rec.Source != SourceHead || rec.SHA256 == "" || !slices.Equal(rec.Exclude, []string{"gen"}) || rec.ExcludedFiles != 1 || a == nil ||
		!slices.Equal(rec.IgnoredFiles, []string{"sub/.codeye.yml", "x/.codeye.yaml"}) || len(rec.Rejected) != 1 || rec.Validate() != nil {
		t.Fatalf("applied %+v %v", rec, rec.Validate())
	}
	// The project's switch: read, not applied.
	rec, a = Make(Input{Snapshot: s, Requested: full, Catalog: catalog, Ignore: true})
	if rec.State != StateIgnored || rec.SHA256 == "" || a != nil || len(rec.Exclude) != 0 || rec.Validate() != nil {
		t.Fatalf("ignored %+v", rec)
	}
	// No file, a refused file, a file with no valid entry.
	none := snapshotWith(t, map[string]string{"main.go": "y"})
	if rec, a := Make(Input{Snapshot: none, Requested: full}); rec.State != StateAbsent || a != nil || rec.Validate() != nil {
		t.Fatalf("absent %+v", rec)
	}
	bad := snapshotWith(t, map[string]string{FileName: "version: 1\nexclude: *x\n"})
	if rec, a := Make(Input{Snapshot: bad, Requested: full}); rec.State != StateRejected || rec.Reason != ReasonUnsupportedSyntax || a != nil || rec.Validate() != nil {
		t.Fatalf("rejected %+v", rec)
	}
	empty := snapshotWith(t, map[string]string{FileName: "version: 1\nexclude:\n  - /etc\n", "main.go": "y"})
	if rec, a := Make(Input{Snapshot: empty, Requested: full}); rec.State != StateApplied || a != nil || len(rec.Rejected) != 1 || rec.Validate() != nil {
		t.Fatalf("nothing valid %+v", rec)
	}
	// A link, a submodule or an oversized entry of that name is not read.
	for _, e := range []source.Entry{{Path: FileName, Kind: "symlink", ExcludedReason: "link_not_followed"}, {Path: FileName, Kind: "submodule", ExcludedReason: "submodule_not_acquired"},
		{Path: FileName, Kind: "file", ExcludedReason: source.ExcludedFileSize}} {
		snap := source.Snapshot{SnapshotDir: t.TempDir(), Manifest: source.Manifest{Entries: []source.Entry{e}}}
		rec, a := Make(Input{Snapshot: snap, Requested: full})
		if rec.State != StateRejected || a != nil || (rec.Reason != ReasonNotRegularFile && rec.Reason != ReasonTooLarge) || rec.Validate() != nil {
			t.Fatalf("%s: %+v", e.Kind, rec)
		}
	}
	// A file whose bytes are not the manifest's is not used.
	changed := snapshotWith(t, map[string]string{FileName: "version: 1\n"})
	if err := os.WriteFile(filepath.Join(changed.SnapshotDir, FileName), []byte("version: 1\nexclude:\n  - '**'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec, _ := Make(Input{Snapshot: changed, Requested: full}); rec.State != StateRejected || rec.Reason != ReasonUnreadable {
		t.Fatalf("changed bytes %+v", rec)
	}
}

// TC-766: a symlinked settings file in the snapshot copy is not followed.
func TestSymlinkedSettingsFileIsNotFollowed(t *testing.T) {
	s := snapshotWith(t, map[string]string{"outside.yml": "version: 1\nexclude:\n  - '**'\n"})
	if err := os.Symlink(filepath.Join(s.SnapshotDir, "outside.yml"), filepath.Join(s.SnapshotDir, FileName)); err != nil {
		t.Skip("symlinks:", err)
	}
	// The acquisition records a link as a link; even a manifest that claims
	// a regular file is refused because the bytes do not match.
	n := int64(5)
	s.Manifest.Entries = append(s.Manifest.Entries, source.Entry{Path: FileName, Kind: "file", Size: &n, SHA256: strings.Repeat("b", 64)})
	rec, a := Make(Input{Snapshot: s, Requested: domain.Scope{Kind: "full"}})
	if rec.State != StateRejected || a != nil {
		t.Fatalf("link followed: %+v", rec)
	}
}

// TC-767: a pull request applies its base's settings, never the head's.
func TestPullRequestUsesTheBaseSettings(t *testing.T) {
	base := strings.Repeat("1", 40)
	full := domain.Scope{Kind: "full"}
	head := snapshotWith(t, map[string]string{FileName: "version: 1\nexclude:\n  - src\n", "src/a.go": "x", "lib/b.go": "y"})
	content := []byte("version: 1\nexclude:\n  - lib\n")
	sum := sha256.Sum256(content)
	head.BaseSettings = &source.BaseSettings{SchemaVersion: source.BaseSettingsVersion, BaseSHA: base, State: source.BaseSettingsFound, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]), Content: content}
	rec, a := Make(Input{Snapshot: head, Requested: full, PullRequest: true, BaseSHA: base})
	if rec.State != StateApplied || rec.Source != SourceBase || rec.BaseSHA != base || !slices.Equal(rec.Exclude, []string{"lib"}) || rec.PullRequestChange != ChangeChanged ||
		rec.HeadSHA256 == "" || a == nil || a.Excludes("src/a.go") || !a.Excludes("lib/b.go") || rec.Validate() != nil {
		t.Fatalf("base settings %+v", rec)
	}
	// Unreadable base: no settings at all, not the head's.
	head.BaseSettings = &source.BaseSettings{SchemaVersion: source.BaseSettingsVersion, BaseSHA: base, State: source.BaseSettingsUnavailable, Reason: source.BaseSettingsUnreadable}
	if rec, a := Make(Input{Snapshot: head, Requested: full, PullRequest: true, BaseSHA: base}); rec.State != StateUnavailable || rec.Reason != ReasonBaseUnreadable || a != nil || rec.Validate() != nil {
		t.Fatalf("unreadable base %+v", rec)
	}
	// A project that ignores the file is not affected by the base.
	if rec, a := Make(Input{Snapshot: head, Requested: full, PullRequest: true, BaseSHA: base, Ignore: true}); rec.State != StateIgnored || rec.Reason != "" || a != nil ||
		rec.Validate() != nil || !Consistent(rec, head.Manifest, true, base) {
		t.Fatalf("unreadable base of an ignoring project %+v", rec)
	}
	// No record (a snapshot of another base): unavailable too.
	head.BaseSettings = nil
	if rec, _ := Make(Input{Snapshot: head, Requested: full, PullRequest: true, BaseSHA: base}); rec.State != StateUnavailable || rec.Reason != ReasonBaseNotRecorded {
		t.Fatalf("missing base %+v", rec)
	}
	// Absent at base, present at head: the pull request adds the file.
	head.BaseSettings = &source.BaseSettings{SchemaVersion: source.BaseSettingsVersion, BaseSHA: base, State: source.BaseSettingsAbsent}
	if rec, a := Make(Input{Snapshot: head, Requested: full, PullRequest: true, BaseSHA: base}); rec.State != StateAbsent || rec.PullRequestChange != ChangeChanged || a != nil || rec.Validate() != nil {
		t.Fatalf("added by the pull request %+v", rec)
	}
	// Same bytes at both: unchanged.
	same := snapshotWith(t, map[string]string{FileName: string(content), "lib/b.go": "y", "a.go": "z"})
	same.BaseSettings = &source.BaseSettings{SchemaVersion: source.BaseSettingsVersion, BaseSHA: base, State: source.BaseSettingsFound, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]), Content: content}
	if rec, _ := Make(Input{Snapshot: same, Requested: full, PullRequest: true, BaseSHA: base}); rec.PullRequestChange != ChangeUnchanged {
		t.Fatalf("unchanged %+v", rec)
	}
}

func TestRecordValidation(t *testing.T) {
	good := Record{State: StateApplied, Source: SourceHead, SHA256: strings.Repeat("a", 64), Exclude: []string{"gen"}, Include: []string{}, DisableRules: []Rule{}, Rejected: []Rejection{}, IgnoredFiles: []string{}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	// A record without excluded modules is written as before them.
	if raw, err := json.Marshal(good); err != nil || strings.Contains(string(raw), "excluded_modules") {
		t.Fatalf("%s %v", raw, err)
	}
	good.ExcludedFiles, good.ExcludedModules = 2, []ExcludedModule{{Ecosystem: "go", Path: "legacy"}, {Ecosystem: "python", Path: "."}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Record){
		"state":       func(r *Record) { r.State = "maybe" },
		"source":      func(r *Record) { r.Source = "" },
		"pattern":     func(r *Record) { r.Exclude = []string{"/etc"} },
		"nil list":    func(r *Record) { r.Include = nil },
		"absent+file": func(r *Record) { r.State = StateAbsent },
		"unsafe value": func(r *Record) {
			r.Rejected = []Rejection{{Entry: "exclude", Index: 0, Value: "<b>", Reason: "invalid_pattern"}}
		},
		"entry":       func(r *Record) { r.Rejected = []Rejection{{Entry: "tools", Index: 0, Reason: "unknown_key"}} },
		"base no sha": func(r *Record) { r.Source = SourceBase },
		"rule":        func(r *Record) { r.DisableRules = []Rule{{"Go Vet", "x"}} },
		"unsorted":    func(r *Record) { r.IgnoredFiles = []string{"b/.codeye.yml", "a/.codeye.yml"} },
		"module path": func(r *Record) { r.ExcludedModules = []ExcludedModule{{Ecosystem: "go", Path: "../x"}} },
		"module ecosystem": func(r *Record) {
			r.ExcludedModules = []ExcludedModule{{Ecosystem: "Go!", Path: "x"}}
		},
		"modules unsorted": func(r *Record) {
			r.ExcludedModules = []ExcludedModule{{Ecosystem: "go", Path: "b"}, {Ecosystem: "go", Path: "a"}}
		},
		"module twice": func(r *Record) {
			r.ExcludedModules = []ExcludedModule{{Ecosystem: "go", Path: "a"}, {Ecosystem: "go", Path: "a"}}
		},
		"modules without exclude": func(r *Record) { r.Exclude = []string{} },
		"modules without files":   func(r *Record) { r.ExcludedFiles = 0 },
	} {
		r := good
		mutate(&r)
		if r.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

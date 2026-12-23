package python

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TC-1600: the module names mypy 2.4.1 gave these layouts with the pack's
// flags (measured, docs/analyzers/python.md#mypy-같은-이름-모듈), and the base
// directory each name is relative to.
func TestMypyModuleOf(t *testing.T) {
	inits := map[string]bool{"pkg": true, "my-app/pkg": true, "src/lib": true, "bad-name": true}
	hasInit := func(dir string) bool { return inits[dir] }
	cases := []struct {
		rel  string
		src  bool
		want mypyModule
	}{
		{"main.py", false, mypyModule{"main", "."}},
		{"a/utils.py", false, mypyModule{"a.utils", "."}},
		{"pkg/__init__.py", false, mypyModule{"pkg", "."}},
		{"pkg/x.pyi", false, mypyModule{"pkg.x", "."}},
		{"my-app/corpus.py", false, mypyModule{"corpus", "my-app"}},
		{"my-app/plain/mod2.py", false, mypyModule{"mod2", "my-app/plain"}},
		{"my-app/pkg/mod.py", false, mypyModule{"pkg.mod", "my-app"}},
		{"2024/main.py", false, mypyModule{"main", "2024"}},
		{"v1.0/main.py", false, mypyModule{"main", "v1.0"}},
		{"my dir/main.py", false, mypyModule{"main", "my dir"}},
		{"foo/x.py", false, mypyModule{"foo.x", "."}},
		{"foo-stubs/x.pyi", false, mypyModule{"foo.x", "."}},
		{"-x.py", false, mypyModule{"-x", "."}},
		{"src/lib/x.py", true, mypyModule{"lib.x", "src"}},
		{"src/tool.py", true, mypyModule{"tool", "src"}},
		{"src/lib/x.py", false, mypyModule{"src.lib.x", "."}},
		{"café/x.py", false, mypyModule{"café.x", "."}},
	}
	for _, c := range cases {
		if got := mypyModuleOf(c.rel, c.src, hasInit); got != c.want {
			t.Errorf("%s (src %v): %+v, want %+v", c.rel, c.src, got, c.want)
		}
	}
	// The names come from the files on disk, including an __init__.py the
	// scope did not select.
	files := map[string]source.Entry{"sub/pkg/__init__.py": {}, "sub/pkg/m.py": {}, "sub/x-y/pkg/__init__.pyi": {}, "sub/x-y/pkg/m.py": {}}
	got := mypyModules([]string{"sub/pkg/m.py", "sub/x-y/pkg/m.py"}, "sub", false, files)
	if got["sub/pkg/m.py"] != (mypyModule{"pkg.m", "."}) || got["sub/x-y/pkg/m.py"] != (mypyModule{"pkg.m", "x-y"}) {
		t.Fatalf("%+v", got)
	}
}

// TC-1600: the partition keeps the files of one base directory together,
// puts each unit into the first group without its names, keeps path order
// and leaves out the units past the bound; the same input gives the same
// groups.
func TestMypyPartition(t *testing.T) {
	mods := func(files ...string) ([]string, map[string]mypyModule) {
		m := map[string]mypyModule{}
		for _, f := range files {
			m[f] = mypyModuleOf(f, false, func(string) bool { return false })
		}
		slices.Sort(files)
		return files, m
	}
	given, m := mods("main.py", "tool-a/corpus.py", "tool-a/run.py", "tool-b/corpus.py", "tool-b/run.py", "tool-b/only.py", "lib/x.py")
	groups, left := mypyPartition(given, m, MypyMaxGroups)
	want := [][]string{{"lib/x.py", "main.py", "tool-a/corpus.py", "tool-a/run.py"}, {"tool-b/corpus.py", "tool-b/only.py", "tool-b/run.py"}}
	if !reflect.DeepEqual(groups, want) || left != nil {
		t.Fatalf("groups %v left %v", groups, left)
	}
	// Without a repeated name: one group, the files in their order.
	given, m = mods("a/x.py", "b/x.py", "main.py")
	if groups, left := mypyPartition(given, m, MypyMaxGroups); !reflect.DeepEqual(groups, [][]string{given}) || left != nil {
		t.Fatalf("groups %v left %v", groups, left)
	}
	// A directory and its -stubs twin under one base: the unit is cut.
	given, m = mods("foo/x.py", "foo-stubs/x.pyi", "main.py")
	if groups, _ := mypyPartition(given, m, MypyMaxGroups); !reflect.DeepEqual(groups, [][]string{{"foo-stubs/x.pyi", "main.py"}, {"foo/x.py"}}) {
		t.Fatalf("groups %v", groups)
	}
	// The bound: 20 example directories with one main.py each.
	var many []string
	for i := range 20 {
		many = append(many, fmt.Sprintf("%02d-example/main.py", i))
	}
	given, m = mods(many...)
	groups, left = mypyPartition(given, m, MypyMaxGroups)
	if len(groups) != MypyMaxGroups || len(left) != 20-MypyMaxGroups || left[0] != fmt.Sprintf("%02d-example/main.py", MypyMaxGroups) {
		t.Fatalf("%d groups, left %v", len(groups), left)
	}
	again, againLeft := mypyPartition(given, m, MypyMaxGroups)
	if !reflect.DeepEqual(groups, again) || !reflect.DeepEqual(left, againLeft) {
		t.Fatal("partition not deterministic")
	}
	for _, g := range groups {
		seen := map[string]bool{}
		for _, f := range g {
			if seen[m[f].Name] {
				t.Fatalf("group %v repeats %s", g, m[f].Name)
			}
			seen[m[f].Name] = true
		}
	}
}

// TC-1603: only the measured duplicate record of two listed files names a
// file to leave out.
func TestMypyDuplicate(t *testing.T) {
	rec := `{"file": "tool-b/corpus.py", "line": -1, "column": -1, "end_line": -1, "end_column": 0, "message": "Duplicate module named \"corpus\" (also at \"tool-a/corpus.py\")", "hint": "See the docs", "code": null, "severity": "error"}` + "\n"
	list := []string{"tool-a/corpus.py", "tool-b/corpus.py"}
	roots := []string{"/ws"}
	if got, ok := mypyDuplicate([]byte(rec), list, ".", roots); !ok || got != "tool-b/corpus.py" {
		t.Fatalf("%q %v", got, ok)
	}
	if _, ok := mypyDuplicate([]byte(rec), list[:1], ".", roots); ok {
		t.Fatal("a file outside the list must not be left out")
	}
	if _, ok := mypyDuplicate([]byte(rec+rec), list, ".", roots); ok {
		t.Fatal("two records are not the measured shape")
	}
	other := `{"file": "a.py", "line": -1, "column": -1, "end_line": -1, "end_column": 0, "message": "Something else", "hint": null, "code": null, "severity": "error"}` + "\n"
	if _, ok := mypyDuplicate([]byte(other), []string{"a.py"}, ".", roots); ok {
		t.Fatal("another blocking record is not a duplicate")
	}
}

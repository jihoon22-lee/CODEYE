package goplan

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func selected(t *testing.T, paths []string, scope domain.Scope, split bool) []govet.ModuleTask {
	t.Helper()
	var manifest source.Manifest
	for _, file := range paths {
		manifest.Entries = append(manifest.Entries, source.Entry{Kind: "file", Path: file})
	}
	files := govet.IncludedFiles(manifest)
	dirs := govet.ModuleDirs(files)
	modules, _, err := govet.PlanModules(manifest, scope, "test.go", "Go 테스트")
	if err != nil {
		t.Fatal(err)
	}
	plan := Tests(modules, files, dirs, split)
	got, want := map[string]int{}, map[string]int{}
	for _, m := range modules {
		names := govet.GoFilesInScope(files, dirs, m.ModuleDir, m.Patterns)
		if slices.ContainsFunc(names, func(f string) bool { return strings.HasSuffix(f, "_test.go") }) {
			for _, f := range names {
				want[f]++
			}
		}
	}
	keys := map[string]bool{}
	for _, p := range plan {
		names := govet.GoFilesInScope(files, dirs, p.ModuleDir, p.Patterns)
		if keys[p.Key] || !slices.ContainsFunc(names, func(f string) bool { return strings.HasSuffix(f, "_test.go") }) {
			t.Fatalf("duplicate key or no test in %v", p)
		}
		keys[p.Key] = true
		for _, f := range names {
			got[f]++
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("covered %v, expected exactly %v", got, want)
	}
	return plan
}

func TestDisjointPackageGroupsRespectScope(t *testing.T) {
	files := []string{"go.mod", "a.go", "lib/a.go", "lib/a_test.go", "lib/alpha/b_test.go", "lib/alpha/sub/c_test.go",
		"lib/beta/d_test.go", "lib/beta/nested/e.go", "lib/gamma/f_test.go", "lib/other/g.go",
		"another/h_test.go", "lib/vendor/v_test.go", "lib/testdata/z_test.go", "lib/_old/old_test.go",
		"lib/inner/go.mod", "lib/inner/a_test.go", "lib/inner/a/b_test.go", "lib/inner/c/d_test.go", "lib/inner/e_test.go"}
	// The nested module has only three packages even though four files are present.
	full := domain.Scope{Kind: "full"}
	plan := selected(t, files, full, true)
	if len(plan) != 7 || plan[0].Key != "test.go.p01" || plan[6].Key != "test.go.m01" {
		t.Fatalf("%v", plan)
	}
	slices.Reverse(files)
	if !reflect.DeepEqual(plan, selected(t, files, full, true)) {
		t.Fatal("manifest order changed the plan")
	}
	if p := selected(t, files, full, false); len(p) != 2 || p[0].Key != "test.go" {
		t.Fatalf("explicit -run split: %v", p)
	}
	for _, tc := range []struct {
		paths []string
		n     int
	}{
		{[]string{"lib"}, 6}, {[]string{"lib/a_test.go"}, 1}, {[]string{"lib/alpha", "lib/beta", "lib/gamma"}, 1},
		{[]string{"lib/other"}, 0}, {[]string{"lib/alpha/sub"}, 1},
	} {
		if p := selected(t, files, domain.Scope{Kind: "paths", Paths: tc.paths}, true); len(p) != tc.n {
			t.Errorf("%v: %v", tc.paths, p)
		}
	}
}

func TestGoPartitionLimitsAndNestedModules(t *testing.T) {
	var files []string
	for i := range 9 {
		dir := fmt.Sprintf("app%02d", i)
		files = append(files, dir+"/go.mod")
		for j := range 17 {
			files = append(files, fmt.Sprintf("%s/pkg%02d/t_test.go", dir, j))
		}
	}
	got := selected(t, files, domain.Scope{Kind: "full"}, true)
	if len(got) != 9+maxExtra || got[7].Key != "test.go.m01.p08" || got[len(got)-1].Key != "test.go.m09" {
		t.Fatalf("parts %d: %v", len(got), got)
	}
	for _, name := range []string{"dots...", "x.go", strings.Repeat("a", maxArgumentBytes)} {
		m := govet.ModuleTask{Key: "test.go", ModuleDir: ".", Patterns: []string{"./..."}}
		if p := partition(m, []string{"a/a_test.go", "b/b_test.go", "c/c_test.go", name + "/x_test.go"}, maxParts); len(p) != 0 {
			t.Fatal("unsafe or overlong pattern was expanded")
		}
	}
}

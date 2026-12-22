package architecture

import (
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
)

// TC-1722: a narrowed scope keeps the files of the modules it holds whole;
// a module with a source outside the scope is left out.
func TestWholeModulesOfANarrowedScope(t *testing.T) {
	files := map[string]string{
		"package.json": "{}", "root.js": "x", "web/package.json": "{}", "web/src/a.ts": "x", "web/src/b.ts": "x", "web/README.md": "x",
		"api/package.json": "{}", "api/a.js": "x", "api/lib/b.js": "x", "api/node_modules/m/package.json": "{}",
		"pkg/__init__.py": "x", "pkg/m.py": "x",
	}
	for _, tc := range []struct {
		name  string
		scope []string
		tool  string
		want  []string
	}{
		{"whole module", []string{"web"}, DependencyCruiser, []string{"web/src/a.ts", "web/src/b.ts"}},
		// Every source of the module is in scope, whatever else lies beside it.
		{"all sources of the module", []string{"web/src"}, DependencyCruiser, []string{"web/src/a.ts", "web/src/b.ts"}},
		{"half a module", []string{"api/lib"}, DependencyCruiser, nil},
		{"one whole, one half", []string{"web", "api/lib"}, DependencyCruiser, []string{"web/src/a.ts", "web/src/b.ts"}},
		{"root module", []string{"root.js"}, DependencyCruiser, []string{"root.js"}},
		{"all Python", []string{"pkg"}, ImportLinter, []string{"pkg/__init__.py", "pkg/m.py"}},
		{"half the Python", []string{"pkg/m.py"}, ImportLinter, nil},
	} {
		fx := packtest.NewFixture(t, "", files, domain.Scope{Kind: "paths", Paths: tc.scope})
		var got []string
		for _, e := range wholeModules(fx.Job, tc.tool, inputs(fx.Job, tc.tool)) {
			got = append(got, e.Path)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	fx := packtest.NewFixture(t, "", files, domain.Scope{})
	if in := inputs(fx.Job, DependencyCruiser); len(wholeModules(fx.Job, DependencyCruiser, in)) != len(in) || len(in) != 5 {
		t.Errorf("full scope: %d files", len(in))
	}
}

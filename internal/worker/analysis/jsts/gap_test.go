package jsts_test

import (
	"fmt"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func sideEffectMessage(spec string) string {
	return fmt.Sprintf("Cannot find module or type declarations for side-effect import of '%s'.", spec)
}

// TC-1204: only a TS2882 for a relative non-code file that is in the
// snapshot is an asset import; everything else stays a dependency gap.
func TestSideEffectAssetClassification(t *testing.T) {
	files := map[string]source.Entry{
		"src/styles/main.css": {Path: "src/styles/main.css", Kind: "file"},
		"src/logo.SVG":        {Path: "src/logo.SVG", Kind: "file"},
		"assets/font.css":     {Path: "assets/font.css", Kind: "file"},
		"src/other.ts":        {Path: "src/other.ts", Kind: "file"},
		"src/styles":          {Path: "src/styles", Kind: "dir"},
		"src/data.js":         {Path: "src/data.js", Kind: "file"},
	}
	for _, c := range []struct {
		name string
		code int
		file string
		spec string
		want bool
	}{
		{"existing stylesheet", 2882, "src/main.tsx", "./styles/main.css", true},
		{"query after the name", 2882, "src/main.tsx", "./styles/main.css?inline", true},
		{"parent directory", 2882, "src/pages/home.tsx", "../../assets/font.css", true},
		{"extension case", 2882, "src/main.tsx", "./logo.SVG", true},
		{"missing file", 2882, "src/main.tsx", "./styles/missing.css", false},
		{"no extension", 2882, "src/main.tsx", "./styles", false},
		{"directory", 2882, "src/main.tsx", "./styles/", false},
		{"package", 2882, "src/main.tsx", "some-pkg/style.css", false},
		{"package that looks like a path", 2882, "src/main.tsx", "@scope/pkg/main.css", false},
		{"absolute path", 2882, "src/main.tsx", "/src/styles/main.css", false},
		{"leaves the snapshot", 2882, "src/main.tsx", "../../../etc/main.css", false},
		{"code file", 2882, "src/main.tsx", "./other.ts", false},
		{"script file", 2882, "src/main.tsx", "./data.js", false},
		{"other code", 2307, "src/main.tsx", "./styles/main.css", false},
	} {
		if got := jsts.SideEffectAsset(c.code, c.file, sideEffectMessage(c.spec), files); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if jsts.SideEffectAsset(2882, "src/main.tsx", "Cannot find module './styles/main.css' or its corresponding type declarations.", files) {
		t.Error("a value import is not a side-effect import")
	}
}

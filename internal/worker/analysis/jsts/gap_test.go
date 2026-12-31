package jsts_test

import (
	"fmt"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func sideEffectMessage(spec string) string {
	return fmt.Sprintf("Cannot find module or type declarations for side-effect import of '%s'.", spec)
}

// TC-1204: without a mapping, only relative asset paths qualify.
func TestSideEffectAssetClassification(t *testing.T) {
	var chain jsts.ConfigChain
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
		if got := chain.SideEffectAsset(c.code, c.file, sideEffectMessage(c.spec), files); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if chain.SideEffectAsset(2882, "src/main.tsx", "Cannot find module './styles/main.css' or its corresponding type declarations.", files) {
		t.Error("a value import is not a side-effect import")
	}
}

func TestSideEffectAssetMappings(t *testing.T) {
	fx := packtest.NewFixture(t, "", map[string]string{
		"web/tsconfig.json": `{
			// Only the selected config supplies paths.
			"compilerOptions": {"baseUrl": "./src", "paths": {
				"@/*": ["*"], "theme": ["theme.css"], "ui/*": ["styles/*"],
				"ui/other/*": ["absent/*"], "@/badge.svg": ["missing.svg"],
				"two/*": ["styles/*", "more/*"], "*": ["styles/*"],
			}}
		}`,
		"web/local.json":                `{"compilerOptions":{"paths":{"@/*":["./src/*"]}}}`,
		"web/child.json":                `{"extends":"./local.json","compilerOptions":{"baseUrl":"."}}`,
		"web/root.json":                 `{"references":[{"path":"./local.json"}]}`,
		"web/outside.json":              `{"compilerOptions":{"paths":{"@/*":["./src/*"],"out":["../../*"]}}}`,
		"web/src/theme.css":             "body {}",
		"web/src/badge.svg":             "<svg/>",
		"web/src/styles/main.css":       "body {}",
		"web/src/styles/other/main.css": "body {}",
		"web/src/main.ts":               "export {}",
	}, domain.Scope{})
	files := jsts.Included(fx.Job.Snapshot.Manifest)
	read := func(file string) jsts.ConfigChain {
		t.Helper()
		cfg, err := jsts.ReadChain(fx.Job.Snapshot.SnapshotDir, files, "web/"+file)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	local := read("local.json")
	if !local.SideEffectAsset(2882, "web/src/main.ts", sideEffectMessage("@/badge.svg"), files) {
		t.Fatal("mapping relative to the selected config was lost")
	}
	for _, file := range []string{"child.json", "root.json", "outside.json"} {
		cfg := read(file)
		if cfg.SideEffectAsset(2882, "web/src/main.ts", sideEffectMessage("@/theme.css"), files) {
			t.Errorf("borrowed a mapping from an inherited, referenced or out-of-bounds config %s", file)
		}
	}
	cfg := read("tsconfig.json")
	files["web/src/node_modules/theme.css"] = source.Entry{Kind: "file"}
	files["web/src/ignored.css"] = source.Entry{Kind: "file", ExcludedReason: "ignored"}
	for spec, want := range map[string]bool{
		"@/theme.css": true, "theme": true, "ui/main.css?inline": true, "@/styles/main.css#one": true,
		"@/missing.css": false, "@/badge.svg": false, "@/main.ts": false, "@/styles": false,
		"ui/other/main.css": false, "two/main.css": false, "main.css": false,
		"@/styles/../theme.css": false, "@/styles//main.css": false, "#app/theme.css": false,
		"@/node_modules/theme.css": false, "@/ignored.css": false,
	} {
		if got := cfg.SideEffectAsset(2882, "web/src/main.ts", sideEffectMessage(spec), files); got != want {
			t.Errorf("asset %q = %v, want %v", spec, got, want)
		}
	}
	if cfg.SideEffectAsset(2307, "web/src/main.ts", sideEffectMessage("theme"), files) {
		t.Fatal("value import was treated as a stylesheet")
	}
}

package jsts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TC-1506: which unresolved imports are limits of the files concerned.
func TestRepositoryImportClassification(t *testing.T) {
	for _, c := range []struct {
		name    string
		code    int
		rel     string
		message string
		spec    string
		ok      bool
	}{
		{"generated module", 2307, "src/doctor.ts", "Cannot find module './generated/doctor-validator.js' or its corresponding type declarations.", "./generated/doctor-validator.js", true},
		{"parent directory", 2307, "src/deep/a.ts", "Cannot find module '../gen/x' or its corresponding type declarations.", "../gen/x", true},
		{"side-effect import of a missing file", 2882, "src/a.ts", "Cannot find module or type declarations for side-effect import of './polyfill'.", "./polyfill", true},
		{"package", 2307, "src/a.ts", "Cannot find module 'zod' or its corresponding type declarations.", "", false},
		{"scoped package", 2307, "src/a.ts", "Cannot find module '@scope/pkg/sub' or its corresponding type declarations.", "", false},
		{"alias", 2307, "src/a.ts", "Cannot find module '@/gen/x' or its corresponding type declarations.", "", false},
		{"leaves the snapshot", 2307, "a.ts", "Cannot find module '../outside' or its corresponding type declarations.", "", false},
		{"through node_modules", 2307, "src/a.ts", "Cannot find module '../node_modules/x/index.js' or its corresponding type declarations.", "", false},
		{"absolute", 2307, "src/a.ts", "Cannot find module '/abs/x' or its corresponding type declarations.", "", false},
		{"missing types of node", 2591, "src/a.ts", "Cannot find name 'node:test'. Do you need to install type definitions for node?", "", false},
		{"untyped module", 7016, "src/a.ts", "Could not find a declaration file for module './legacy.js'.", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec, ok := RepositoryImport(c.code, c.rel, c.message)
			if spec != c.spec || ok != c.ok {
				t.Fatalf("got %q %v", spec, ok)
			}
		})
	}
}

// TC-1506: the majority boundary is more than half of the checked files.
func TestMostlyAffectedBoundary(t *testing.T) {
	for _, c := range []struct {
		affected, checked int
		most              bool
	}{{0, 0, false}, {1, 3, false}, {3, 7, false}, {3, 6, false}, {4, 7, true}, {2, 3, true}, {1, 1, true}} {
		if got := MostlyAffected(c.affected, c.checked); got != c.most {
			t.Errorf("%d of %d: %v", c.affected, c.checked, got)
		}
	}
}

// TC-1506: the files that import an affected file are affected, through
// relative imports in every written form, and the others are not.
func TestAffectedFilesFollowRelativeImports(t *testing.T) {
	dir := t.TempDir()
	src := map[string]string{
		"src/a.ts":              "import { v } from \"./generated/v.js\";\nexport const x = v;\n",
		"src/b.ts":              "import { x } from \"./a.js\";\nexport const y = x;\n",
		"src/c.ts":              "export * from './b';\n",
		"src/d.tsx":             "const m = await import(\"./c\");\n",
		"src/lib/index.ts":      "import { y } from '../b.js';\nexport const z = y;\n",
		"src/e.ts":              "import { z } from './lib';\n",
		"src/f.js":              "const a = require('./h.js');\n",
		"src/h.js":              "module.exports = 1;\n",
		"src/g.ts":              "import fs from \"node:fs\";\nimport { q } from \"@/alias/a\";\nexport const g = fs;\n",
		"src/untouched/z.ts":    "export const z = 1;\n",
		"src/uses-untouched.ts": "import { z } from './untouched/z.js';\n",
	}
	manifest := map[string]source.Entry{}
	var files []string
	for p, text := range src {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest[p] = source.Entry{Path: p, Kind: "file"}
		files = append(files, p)
	}
	slices.Sort(files)
	got := AffectedFiles([]ImportGap{{File: "src/a.ts", Spec: "./generated/v.js"}}, files, dir, manifest)
	var list []string
	for f := range got {
		list = append(list, f)
	}
	slices.Sort(list)
	want := []string{"src/a.ts", "src/b.ts", "src/c.ts", "src/d.tsx", "src/e.ts", "src/lib/index.ts"}
	if !slices.Equal(list, want) {
		t.Fatalf("affected %v, want %v", list, want)
	}
}

// TC-1506: the unit gaps are one per importing file and specifier, in path
// order, and bounded.
func TestImportUnitGaps(t *testing.T) {
	got := UnitGaps([]ImportGap{{"src/b.ts", "./x.js"}, {"src/a.ts", "./y.js"}, {"src/a.ts", "./x.js"}, {"src/a.ts", "./x.js"}})
	if len(got) != 3 || got[0].Path != "src/a.ts" || got[0].Unit != "./x.js" || got[2].Path != "src/b.ts" || got[0].Scope != "import" || got[0].Reason != ReasonModuleNotFound {
		t.Fatalf("%+v", got)
	}
	var many []ImportGap
	for i := range 100 {
		many = append(many, ImportGap{File: "src/f" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".ts", Spec: "./x.js"})
	}
	if n := len(UnitGaps(many)); n != 64 {
		t.Fatalf("%d unit gaps", n)
	}
}

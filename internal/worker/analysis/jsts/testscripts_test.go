package jsts_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
)

func TestSelectTestScripts(t *testing.T) {
	for name, tc := range map[string]struct {
		scripts map[string]string
		want    []jsts.TestScript
	}{
		"none":              {map[string]string{"build": "tsc"}, nil},
		"blank":             {map[string]string{"test": "  "}, nil},
		"unit prefers unit": {map[string]string{"test:unit": "jest", "test": "mocha"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test:unit", Command: "jest"}}},
		"same command once": {map[string]string{"test": "jest", "test:integration": "jest"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test", Command: "jest"}}},
		"aggregate skipped": {map[string]string{"test": "npm run test:e2e && true", "test:e2e": "playwright test"}, []jsts.TestScript{{Kind: jsts.TestE2E, Name: "test:e2e", Command: "playwright test"}}},
		"three kinds":       {map[string]string{"test": "a", "test:module": "b", "e2e": "c"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test", Command: "a"}, {Kind: jsts.TestModule, Name: "test:module", Command: "b"}, {Kind: jsts.TestE2E, Name: "e2e", Command: "c"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := jsts.SelectTestScripts(tc.scripts); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWorkspaceTestForwarding(t *testing.T) {
	for _, mode := range []string{
		"direct", "explicit-run", "different-target", "different-name", "different-script", "no-target",
		"extra-argument", "more-work", "new-line", "wildcard", "root-hook", "child-hook", "duplicate-name",
		"no-workspace", "not-a-member", "negative-pattern", "no-revision", "narrow", "unknown-manifest", "nested-list", "extra-key",
	} {
		t.Run(mode, func(t *testing.T) {
			const cmd = "pnpm --filter @shop/client test:unit"
			scripts := map[string]string{"test:unit": cmd, "test:module": "node --test integration/*.mjs"}
			child := map[string]string{"test:unit": "node --test unit/*.mjs"}
			files := map[string]string{
				"pnpm-workspace.yaml": "packages:\n  - 'apps/*'\n  - packages/*\n",
				"pnpm-lock.yaml":      "lockfileVersion: '9.0'\n",
				"apps/client/main.js": "export const name = 1",
			}
			switch mode {
			case "explicit-run":
				scripts["test:unit"] = "pnpm --filter @shop/client run test:unit"
			case "different-target":
				scripts["test:unit"] = "pnpm --filter @shop/api test:unit"
			case "different-name":
				scripts["test:unit"] = "pnpm --filter @shop/client test"
			case "different-script":
				child = map[string]string{"test": "node --test unit/*.mjs"}
			case "no-target":
				child = nil
			case "extra-argument":
				scripts["test:unit"] = cmd + " --coverage"
			case "more-work":
				scripts["test:unit"] = cmd + " && node check.js"
			case "new-line":
				scripts["test:unit"] = "pnpm --filter @shop/client\ntest:unit"
			case "wildcard":
				scripts["test:unit"] = "pnpm --filter @shop/* test:unit"
			case "root-hook":
				scripts["pretest:unit"] = "node build.js"
			case "child-hook":
				child["posttest:unit"] = "node verify.js"
			case "duplicate-name":
				files["apps/second/package.json"] = `{"name":"@shop/client"}`
			case "no-workspace":
				delete(files, "pnpm-workspace.yaml")
			case "not-a-member":
				files["pnpm-workspace.yaml"] = "packages:\n  - server/*\n"
			case "negative-pattern":
				files["pnpm-workspace.yaml"] += "  - '!apps/client'\n"
			case "nested-list":
				files["pnpm-workspace.yaml"] = "packages:\n  - packages/*\n    - apps/*\n"
			case "extra-key":
				files["pnpm-workspace.yaml"] += "includeWorkspaceRoot: true\n"
			case "unknown-manifest":
				files["apps/legacy/package.json"] = "{"
			}
			manifest := func(name string, scripts map[string]string) string {
				body, err := json.Marshal(map[string]any{"name": name, "scripts": scripts})
				if err != nil {
					t.Fatal(err)
				}
				return string(body)
			}
			files["package.json"] = manifest("@shop/root", scripts)
			files["apps/client/package.json"] = manifest("@shop/client", child)
			job := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"}).Job
			if mode != "no-revision" {
				rev := domain.NewAnalysisRevision(strings.Repeat("1", 64))
				job.Revision = &rev
			}
			if mode == "narrow" {
				job.Scope = domain.Scope{Kind: "paths", Paths: []string{"apps/client"}}
			}
			pkgs, omitted, err := jsts.TestPackages(job)
			if err != nil || len(omitted) > 0 {
				t.Fatal(err, omitted)
			}
			var selected []string
			for _, p := range pkgs {
				if mode == "narrow" && p.Dir == "." && p.WholeModule {
					t.Fatal("root package became executable outside the selected scope")
				}
				for _, s := range p.Scripts {
					selected = append(selected, p.Dir+"/"+s.Name)
				}
			}
			keep := mode != "direct" && mode != "explicit-run"
			if slices.Contains(selected, "./test:unit") != keep ||
				!slices.Contains(selected, "./test:module") ||
				slices.Contains(selected, "apps/client/test:unit") != (mode != "no-target" && mode != "different-script") {
				t.Errorf("unexpected tests %v", selected)
			}
		})
	}
}

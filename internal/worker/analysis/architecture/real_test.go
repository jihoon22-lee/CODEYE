package architecture

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func TestRealDependencyCruiser(t *testing.T) {
	node, entry := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_DEPENDENCY_CRUISER")
	if node == "" || entry == "" {
		t.Skip("configure Node and dependency-cruiser")
	}
	runner := &executor.Executor{}
	a, err := New(DependencyCruiser, entry, &pack.Toolchain{Executable: node, Dir: filepath.Dir(node)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	rules := `{"forbidden":[{"name":"no-cycle","severity":"error","from":{},"to":{"circular":true}}]}`
	for _, c := range []struct {
		name, other, config string
		reason              string
	}{
		{"violation", `import "./a.js";`, ".dependency-cruiser.json", ""},
		{"clean", `export const b=2;`, ".dependency-cruiser.json", ""},
		// A core module and an uninstalled package appear in the module
		// list as targets that were not followed.
		{"external", `import fs from "fs"; import pad from "left-pad"; export const b=[fs, pad];`, ".dependency-cruiser.json", ""},
		{"skip", `import "./a.js";`, ".dependency-cruiser.cjs", "dependency_cruiser_executable_configuration"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := packtest.NewFixture(t, "", map[string]string{"a.js": `import "./b.js";`, "b.js": c.other, c.config: rules}, domain.Scope{})
			result := packtest.RunTask(t, a, fx.Job, a.desc.Name, runner)
			doc, body := packtest.ReadEnvelope(t, fx.Job, result, "CODEYE_ARCHITECTURE_DUMP")
			if result.Reason != c.reason || c.reason != "" && (result.Status != domain.TaskUnsupported || len(result.Executions) != 0) {
				t.Fatalf("task %+v\n%s", result, body)
			}
			if c.reason != "" {
				return
			}
			if result.Status != domain.TaskSucceeded || len(doc.Coverage.ProcessedPaths) != 2 || (len(doc.Observations) > 0) != (c.name == "violation") {
				t.Fatalf("result %+v\n%s", result, body)
			}
			if len(doc.Observations) > 0 && (doc.Observations[0].LocationState != obsdoc.LocationResolved || doc.Observations[0].RuleID != "no-cycle") {
				t.Fatalf("evidence %+v", doc.Observations)
			}
		})
	}
}

// A repository rule that forbids a core module or an unresolved package
// reports violations whose target is a module entry that was not followed.
// Each one is an observation at the importing file and line.
func TestRealDependencyCruiserForbiddenTargets(t *testing.T) {
	node, entry := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_DEPENDENCY_CRUISER")
	if node == "" || entry == "" {
		t.Skip("configure Node and dependency-cruiser")
	}
	runner := &executor.Executor{}
	a, err := New(DependencyCruiser, entry, &pack.Toolchain{Executable: node, Dir: filepath.Dir(node)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	rules := `{"forbidden":[{"name":"no-core","severity":"error","from":{},"to":{"dependencyTypes":["core"]}},` +
		`{"name":"no-unresolvable","severity":"error","from":{},"to":{"couldNotResolve":true}}]}`
	fx := packtest.NewFixture(t, "", map[string]string{
		"a.js": "import \"./b.js\";\nimport fs from \"fs\";\nimport pad from \"left-pad\";\nexport const a = [fs, pad];\n",
		"b.js": "export const b = 2;\n", ".dependency-cruiser.json": rules}, domain.Scope{})
	result := packtest.RunTask(t, a, fx.Job, a.desc.Name, runner)
	doc, body := packtest.ReadEnvelope(t, fx.Job, result, "")
	if result.Status != domain.TaskSucceeded || doc.Coverage.Units["dependency_violation_unmapped"] != 0 {
		t.Fatalf("task %+v\n%s", result, body)
	}
	lines := map[string]int{}
	for _, o := range doc.Observations {
		if o.Location != nil && *o.Path == "a.js" {
			lines[o.RuleID] = o.Location.StartLine
		}
	}
	if lines["no-core"] != 2 || lines["no-unresolvable"] != 3 {
		t.Fatalf("observations %+v\n%s", doc.Observations, body)
	}
}

func TestRealImportLinter(t *testing.T) {
	entry := os.Getenv("CODEYE_TEST_IMPORT_LINTER")
	if entry == "" {
		t.Skip("configure Import Linter")
	}
	runner := &executor.Executor{}
	a, err := New(ImportLinter, entry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, body, options, reason string }{
		{"violation", "import pkg.b\n", "", ""},
		{"clean", "value=1\n", "", ""},
		{"skip", "import pkg.b\n", "contract_types = forbidden: pkg.a.CustomContract\n", "import_linter_custom_contract_unsupported"},
	} {
		t.Run(c.name, func(t *testing.T) {
			config := "[importlinter]\nroot_package=pkg\n" + c.options + "\n[importlinter:contract:layering]\nname=Layering\ntype=forbidden\nsource_modules=pkg.a\nforbidden_modules=pkg.b\n"
			fx := packtest.NewFixture(t, "", map[string]string{"src/pkg/__init__.py": "raise RuntimeError('project code executed')\n", "src/pkg/a.py": c.body, "src/pkg/b.py": "value=2\n", ".importlinter": config}, domain.Scope{})
			result := packtest.RunTask(t, a, fx.Job, a.desc.Name, runner)
			doc, body := packtest.ReadEnvelope(t, fx.Job, result, "CODEYE_ARCHITECTURE_DUMP")
			if result.Reason != c.reason || c.reason != "" && result.Status != domain.TaskUnsupported {
				t.Fatalf("task %+v\n%s", result, body)
			}
			if c.reason != "" {
				return
			}
			if result.Status != domain.TaskSucceeded || len(doc.Coverage.ProcessedPaths) != 3 || (len(doc.Observations) > 0) != (c.name == "violation") {
				t.Fatalf("result %+v\n%s", result, body)
			}
			if len(doc.Observations) > 0 && (doc.Observations[0].LocationState != obsdoc.LocationResolved || doc.Observations[0].RuleID != "layering") {
				t.Fatalf("evidence %+v", doc.Observations)
			}
		})
	}
}

func TestRealDependencyCruiserTypeScript(t *testing.T) {
	node, entry := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_DEPENDENCY_CRUISER_WITH_TYPESCRIPT")
	if node == "" || entry == "" {
		t.Skip("configure dependency-cruiser in an installation that includes TypeScript")
	}
	runner := &executor.Executor{}
	a, err := New(DependencyCruiser, entry, &pack.Toolchain{Executable: node, Dir: filepath.Dir(node)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	fx := packtest.NewFixture(t, "", map[string]string{
		"a.ts": `import { b } from "./b.js"; export const a: () => number = () => b();`,
		"b.ts": `import { a } from "./a.js"; export const b: () => number = () => a();`,
	}, domain.Scope{})
	result := packtest.RunTask(t, a, fx.Job, a.desc.Name, runner)
	doc, body := packtest.ReadEnvelope(t, fx.Job, result, "CODEYE_ARCHITECTURE_DUMP")
	if result.Status != domain.TaskSucceeded || len(doc.Coverage.ProcessedPaths) != 2 ||
		len(doc.Observations) != 1 || doc.Observations[0].LocationState != obsdoc.LocationResolved {
		t.Fatalf("TypeScript dependency result %+v\n%s", result, body)
	}
}

// TC-1357: with the managed rule a cycle that closes only through a
// dynamic import() is not reported, a static cycle is, once, with its path,
// even when each of its files reaches the other through a dynamic import
// first (measured with 18.8.0).
func TestRealDependencyCruiserStaticCycles(t *testing.T) {
	node, entry := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_DEPENDENCY_CRUISER")
	if node == "" || entry == "" {
		t.Skip("configure Node and dependency-cruiser")
	}
	runner := &executor.Executor{}
	a, err := New(DependencyCruiser, entry, &pack.Toolchain{Executable: node, Dir: filepath.Dir(node)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	fx := packtest.NewFixture(t, "", map[string]string{
		// Static cycle a <-> b; each also reaches the other through a
		// dynamic import and a static one back.
		"a.js": "export const la = () => import('./d.js');\nimport { b } from './b.js';\nexport const a = () => b;\n",
		"b.js": "export const lb = () => import('./c.js');\nimport { a } from './a.js';\nexport const b = () => a;\n",
		"c.js": "import { a } from './a.js';\nexport const c = a;\n",
		"d.js": "import { b } from './b.js';\nexport const d = b;\n",
		// A cycle only through a lazy code-split boundary.
		"panel.js":  "export const open = () => import('./report.js');\n",
		"report.js": "import { open } from './panel.js';\nexport const r = open;\n",
	}, domain.Scope{})
	result := packtest.RunTask(t, a, fx.Job, a.desc.Name, runner)
	doc, body := packtest.ReadEnvelope(t, fx.Job, result, "CODEYE_ARCHITECTURE_DUMP")
	if result.Status != domain.TaskSucceeded || len(doc.Observations) != 1 || !slices.Contains(doc.RulePack.Selection, managedCruiserSelection) {
		t.Fatalf("result %+v\n%s", result, body)
	}
	o := doc.Observations[0]
	if o.RawMessage != "Dependency rule violated: no-circular-dependencies (cycle: a.js -> b.js -> a.js)" || o.Location == nil || o.Location.Path != "a.js" || o.Location.StartLine != 2 {
		t.Fatalf("cycle %+v %+v", o, o.Location)
	}
}

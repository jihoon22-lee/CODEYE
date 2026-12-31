package eslint

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts/jststest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Real ESLint tests run only with CODEYE_TEST_ESLINT and CODEYE_TEST_NODE
// (CI has no Node tools). CODEYE_JSTS_CAPTURE=DIR also writes the redacted
// eslint.check streams and exit code of each case to DIR, which is how
// testdata/*.stdout|stderr|exit were captured (docs/ANALYZERS.md#실제-도구-시험과-출력-캡처):
//
//	CODEYE_JSTS_CAPTURE=$PWD/internal/worker/analysis/eslint/testdata \
//	  go test -count=1 -run TestRealESLint ./internal/worker/analysis/eslint/

// Fixture sources stay strings (or under fixtures/js-ts) so the
// repository's own lint never sees the intentionally defective code.
const (
	pkgJSON   = "{\"name\":\"jsts-case\",\"private\":true}\n"
	fixClean  = "export function add(a, b) {\n  return a + b;\n}\n"
	fixBroken = "export function broken( {\n  return 1;\n}\n"
	// suppressions (docs/ANALYZERS.md#규칙-문맥과-소스-안-억제): an inline rule-off comment, a disable
	// line, a disable block and a bulk suppressions file in the module. The
	// managed run turns all of them off, so every problem is reported.
	fixSup     = "/* eslint no-unused-vars: off */\nexport function run(f) {\n  // eslint-disable-next-line no-empty\n  try { f(); } catch {}\n  const hidden = 1;\n  /* eslint-disable */\n  debugger;\n  /* eslint-enable */\n}\n"
	fixSupFile = "{\"index.js\":{\"no-debugger\":{\"count\":1}}}\n"
	// a TS module whose import cannot resolve (no node_modules in a snapshot).
	fixGapTSConfig = "{\"compilerOptions\":{\"target\":\"ES2022\",\"module\":\"ESNext\",\"moduleResolution\":\"Bundler\",\"lib\":[\"ES2022\"],\"strict\":true},\"include\":[\"src\"]}\n"
	fixGapMain     = "import { z } from \"zod\";\n\nexport const schema = z.object({ name: z.string() });\n\nexport function lengths(items: string[]): number[] {\n  return items.map((x) => x.length);\n}\n\nexport async function later(): Promise<number> {\n  return 1;\n}\n"
)

func caseFiles(extra map[string]string) map[string]string {
	out := map[string]string{"package.json": pkgJSON}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

const promiseRejectionJS = `export function request(message) {
  return Promise.reject("Request failed: " + message);
}
export function upload(open) {
  return new Promise((resolve, reject) => {
    queueMicrotask(() => open ? resolve("Uploaded") : reject(404));
  });
}
export const fromUnknown = (reason) => Promise.reject(reason);
export const fromError = () => Promise.reject(new Error("Failed"));
export const fromNoReason = () => Promise.reject();
export const fromCustomPromise = (Promise) => Promise.reject("Expected");
export const fromCustomCallback = (reject) => reject("Expected");
`

const promiseRejectionTS = `export function request(reason: string): Promise<never> {
  return Promise.reject(reason);
}
`

func promiseRejectionFiles() map[string]string {
	return caseFiles(map[string]string{
		"tsconfig.json":  fixGapTSConfig,
		"request.js":     promiseRejectionJS,
		"src/request.ts": promiseRejectionTS,
	})
}

func checkPromiseRejections(t *testing.T, doc obsdoc.Document) {
	t.Helper()
	if doc.Outcome.TaskStatus != domain.TaskSucceeded || doc.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings ||
		!slices.Equal(doc.Coverage.ProcessedPaths, []string{"request.js", "src/request.ts"}) || len(doc.Observations) != 2 {
		t.Fatalf("promise rejection warnings: outcome %+v, coverage %+v, observations %+v", doc.Outcome, doc.Coverage, doc.Observations)
	}
	if doc.RulePack.Version != RulePackVersion || !slices.Contains(doc.RulePack.Selection, promiseRejectRule+" warn (JS files, allowEmptyReject=true)") {
		t.Fatalf("rules %+v", doc.RulePack)
	}
	for i, line := range []int{2, 6} {
		o := doc.Observations[i]
		if o.RuleID != promiseRejectRule || o.Category != "error_handling" || o.RawSeverity == nil || *o.RawSeverity != "warning" ||
			o.Location == nil || o.Location.Path != "request.js" || o.Location.StartLine != line || o.RawRef.JSONPointer == "" {
			t.Fatalf("rejection diagnosis %+v", o)
		}
	}
}

func TestRealESLintPromiseRejections(t *testing.T) {
	fx := packtest.NewFixture(t, "", promiseRejectionFiles(), domain.Scope{})
	base := newReal(t, false)
	res := packtest.RunTask(t, base, fx.Job, "eslint", &executor.Executor{})
	jststest.Capture(t, "promise-rejection", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	checkPromiseRejections(t, doc)
	check := res.Executions[len(res.Executions)-1].Result
	if check.ExitCode == nil || *check.ExitCode != 0 {
		t.Fatalf("ESLint warnings should exit zero: %+v", check)
	}

	typed := newReal(t, true)
	res = packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	doc, _ = jststest.ReadEnvelope(t, fx.Job, res)
	if doc.Outcome.TaskStatus != domain.TaskSucceeded || !mapsEqual(packtest.Rules(doc), map[string]int{"@typescript-eslint/" + promiseRejectRule: 1}) ||
		!slices.Equal(doc.Coverage.ProcessedPaths, []string{"src/request.ts"}) {
		t.Fatalf("typed rejection diagnosis: outcome %+v, coverage %+v, observations %+v", doc.Outcome, doc.Coverage, doc.Observations)
	}
}

// TC-111: the baseline lints every package.json module of the monorepo and
// the root sources outside them, the type-aware task lints the TS module's
// tsconfig program; no repository configuration program runs, the source
// and snapshot are unchanged and no node path is recorded.
func TestRealESLintMonorepo(t *testing.T) {
	base, typed := newReal(t, false), newReal(t, true)
	fx := packtest.NewFixture(t, filepath.Join(t.TempDir(), "공백 & (dir)"), jststest.MonorepoFiles(t, 4), domain.Scope{})
	before, snapBefore := packtest.TreeHash(t, fx.SourceRoot), packtest.TreeHash(t, fx.Job.Snapshot.SnapshotDir)
	tasks, err := base.Plan(context.Background(), fx.Job)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("baseline plan %v %+v", err, tasks)
	}
	cases := []struct {
		a       *Analyzer
		key     string
		capture string
		rules   []string
		absent  []string
		paths   []string
	}{
		{base, "eslint", "monorepo-root", []string{"no-unused-vars", "no-empty"}, nil, []string{"scripts/release.mjs"}},
		{base, "eslint.m01", "monorepo-app", []string{"@typescript-eslint/no-explicit-any", "@typescript-eslint/no-unused-vars", "prefer-const"},
			[]string{"no-undef", "no-unused-vars"}, []string{"packages/app/src/index.ts", "packages/app/src/suppressed.ts", "packages/app/src/util.ts", "packages/app/tools/gen.ts"}},
		{base, "eslint.m02", "monorepo-lib", []string{"no-unused-vars", "no-cond-assign", "no-dupe-keys"}, nil, []string{"packages/lib/eslint.config.js", "packages/lib/index.js"}},
		{typed, "eslint-typed.m01", "monorepo-typed", []string{"@typescript-eslint/no-floating-promises", "@typescript-eslint/no-misused-promises",
			"@typescript-eslint/no-unsafe-member-access", "@typescript-eslint/no-unsafe-return", "@typescript-eslint/require-await"},
			[]string{"@typescript-eslint/no-explicit-any", "@typescript-eslint/no-unused-vars", "prefer-const"}, []string{"packages/app/src/index.ts", "packages/app/src/suppressed.ts", "packages/app/src/util.ts"}},
	}
	for _, c := range cases {
		res := packtest.RunTask(t, c.a, fx.Job, c.key, &executor.Executor{})
		jststest.Capture(t, c.capture, res)
		doc, raw := jststest.ReadEnvelope(t, fx.Job, res)
		if res.Status != domain.TaskSucceeded || doc.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings || doc.Outcome.PartialParse {
			t.Fatalf("%s: %s/%s %+v errors %+v", c.key, res.Status, res.Reason, doc.Outcome, doc.ToolErrors)
		}
		check := res.Executions[len(res.Executions)-1]
		if check.Name != execCheck || check.Result.ExitCode == nil || *check.Result.ExitCode != 1 || len(check.Result.Stderr.Data) != 0 {
			t.Fatalf("%s: eslint must exit 1 with findings and a clean stderr: %+v", c.key, check.Result)
		}
		rules := packtest.Rules(doc)
		for _, r := range c.rules {
			if rules[r] == 0 {
				t.Fatalf("%s: rule %s missing: %v", c.key, r, rules)
			}
		}
		for _, r := range c.absent {
			if rules[r] != 0 {
				t.Fatalf("%s: rule %s must not run here: %v", c.key, r, rules)
			}
		}
		if !slices.Equal(doc.Coverage.ProcessedPaths, c.paths) {
			t.Fatalf("%s: processed %v", c.key, doc.Coverage.ProcessedPaths)
		}
		for _, o := range doc.Observations {
			if o.LocationState != obsdoc.LocationResolved || o.Location.ColumnUnit != "byte" || o.Suppressed || o.RawRef.Stream != "stdout" || o.RawRef.JSONPointer == "" {
				t.Fatalf("%s: observation %+v", c.key, o)
			}
		}
		if doc.RulePack.SourceSuppressions != obsdoc.SuppressDisabled || len(doc.RulePack.UnreportedSuppressionRules) != 0 || doc.Tool.Version == nil || !doc.Tool.VersionTested {
			t.Fatalf("%s: rule pack %+v tool %+v", c.key, doc.RulePack, doc.Tool)
		}
		if c.a.typed {
			if doc.RulePack.RepositoryConfig != obsdoc.RepoConfigHonored || len(doc.RulePack.ConfigFiles) != 2 || doc.Coverage.Units[FileOutsideTSConfig] != 1 ||
				!slices.Contains(doc.Limitations, "files_outside_tsconfig_program") {
				t.Fatalf("%s: typed rule pack %+v coverage %+v", c.key, doc.RulePack, doc.Coverage)
			}
		} else if doc.RulePack.RepositoryConfig != obsdoc.RepoConfigOverridden || len(doc.RulePack.ConfigFiles) != 0 {
			t.Fatalf("%s: rule pack %+v", c.key, doc.RulePack)
		}
		if c.key == "eslint" && !slices.Contains(doc.Limitations, "no_package_json_module") && doc.Module.Name != "jsts-fixture" {
			t.Fatalf("root module %+v %v", doc.Module, doc.Limitations)
		}
		packtest.AssertNoNodePaths(t, raw, nodePaths(c.a, fx)...)
	}
	if _, err := os.Stat(filepath.Join(fx.Job.Snapshot.WorkspaceDir, "packages", "lib", "CONFIG_LOADED")); err == nil {
		t.Fatal("the repository eslint.config.js was executed")
	}
	if packtest.TreeHash(t, fx.SourceRoot) != before || packtest.TreeHash(t, fx.Job.Snapshot.SnapshotDir) != snapBefore {
		t.Fatal("source or snapshot changed")
	}
	// Same input, fresh attempt: IDs are content derived.
	fx2 := packtest.NewFixture(t, "", jststest.MonorepoFiles(t, 4), domain.Scope{})
	d1, _ := jststest.ReadEnvelope(t, fx.Job, analysis.TaskResult{Artifacts: []analysis.ArtifactFile{{Role: analysis.RoleObservations, MediaType: analysis.MediaObservations,
		Path: obsdoc.ArtifactPath(fx.Job.Scratch, "eslint.m02")}}})
	d2, _ := jststest.ReadEnvelope(t, fx2.Job, packtest.RunTask(t, base, fx2.Job, "eslint.m02", &executor.Executor{}))
	if len(d1.Observations) != len(d2.Observations) {
		t.Fatal("observation count differs between runs")
	}
	for i := range d1.Observations {
		if d1.Observations[i].ID != d2.Observations[i].ID {
			t.Fatalf("observation ids differ between runs: %s %s", d1.Observations[i].ID, d2.Observations[i].ID)
		}
	}
}

func TestRealESLintClean(t *testing.T) {
	a := newReal(t, false)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixClean}), domain.Scope{})
	res := packtest.RunTask(t, a, fx.Job, "eslint", &executor.Executor{})
	jststest.Capture(t, "clean", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	check := res.Executions[len(res.Executions)-1]
	if res.Status != domain.TaskSucceeded || doc.Outcome.ExitClass != obsdoc.ExitSuccessWithoutFindings || len(doc.Observations) != 0 ||
		!slices.Equal(doc.Coverage.ProcessedPaths, []string{"index.js"}) || *check.Result.ExitCode != 0 {
		t.Fatalf("clean %s %+v %+v", res.Status, doc.Outcome, doc.Coverage)
	}
}

// A file ESLint cannot parse is a fatal message (exit 1): ESLint lints the
// other file, so the task succeeds with that file's observations, the parse
// error as the broken file's observation, the broken file left out of the
// processed files and unparsable_files_not_analyzed (TC-193).
func TestRealESLintParseError(t *testing.T) {
	a := newReal(t, false)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixBroken, "ok.js": "const unused = 1;\n"}), domain.Scope{})
	res := packtest.RunTask(t, a, fx.Job, "eslint", &executor.Executor{})
	jststest.Capture(t, "parse-error", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	check := res.Executions[len(res.Executions)-1]
	checkParseError(t, res, doc, *check.Result.ExitCode)

	// With no parsable file nothing was linted: the task fails.
	fx = packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixBroken}), domain.Scope{})
	res = packtest.RunTask(t, a, fx.Job, "eslint", &executor.Executor{})
	doc, _ = jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskFailed || res.Reason != ReasonParseErrors || doc.Coverage.ProcessedPaths != nil || len(packtest.Rules(doc)) != 1 {
		t.Fatalf("only a broken file: %s/%s %+v rules %v", res.Status, res.Reason, doc.Coverage, packtest.Rules(doc))
	}
}

func checkParseError(t *testing.T, res analysis.TaskResult, doc obsdoc.Document, exit int) {
	t.Helper()
	if res.Status != domain.TaskSucceeded || doc.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings || doc.Outcome.PartialParse || exit != 1 {
		t.Fatalf("parse error %s/%s %+v", res.Status, res.Reason, doc.Outcome)
	}
	var parse []obsdoc.Observation
	for _, o := range doc.Observations {
		if o.RuleID == ParseErrorRule {
			parse = append(parse, o)
		}
	}
	if len(doc.ToolErrors) != 0 || len(parse) != 1 || *parse[0].Path != "index.js" || parse[0].LocationState != obsdoc.LocationResolved || packtest.Rules(doc)["no-unused-vars"] != 1 ||
		!slices.Equal(doc.Coverage.ProcessedPaths, []string{"ok.js"}) || doc.Coverage.Units[FileParseError] != 1 || !slices.Contains(doc.Limitations, LimUnparsable) {
		t.Fatalf("tool errors %+v observations %+v coverage %+v limitations %v", doc.ToolErrors, doc.Observations, doc.Coverage, doc.Limitations)
	}
}

// TC-113 (docs/ANALYZERS.md#규칙-문맥과-소스-안-억제, per family on the real tool): eslint-disable
// comments, inline rule configuration and a repository
// eslint-suppressions.json are all turned off by --no-inline-config and the
// empty managed suppressions file. Every problem is an active observation,
// suppressedMessages stays empty and the rule pack records disabled.
func TestRealESLintSuppressionsDisabled(t *testing.T) {
	a := newReal(t, false)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixSup, "eslint-suppressions.json": fixSupFile}), domain.Scope{})
	res := packtest.RunTask(t, a, fx.Job, "eslint", &executor.Executor{})
	jststest.Capture(t, "suppressions", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	rules := packtest.Rules(doc)
	if res.Status != domain.TaskSucceeded || rules["no-empty"] != 1 || rules["no-unused-vars"] != 1 || rules["no-debugger"] != 1 {
		t.Fatalf("suppressions %s/%s rules %v errors %+v", res.Status, res.Reason, rules, doc.ToolErrors)
	}
	if doc.RulePack.SourceSuppressions != obsdoc.SuppressDisabled || !slices.Contains(doc.RulePack.Selection, "--no-inline-config") {
		t.Fatalf("rule pack %+v", doc.RulePack)
	}
	check := res.Executions[len(res.Executions)-1]
	if strings.Contains(string(check.Result.Stdout.Data), "\"suppressedMessages\":[{") || len(check.Result.Stderr.Data) != 0 {
		t.Fatalf("eslint suppressed or warned: %s %s", check.Result.Stdout.Data, check.Result.Stderr.Data)
	}
}

// TC-112: a TS module whose import is not installed (a snapshot never holds
// node_modules). The baseline needs no types and succeeds; the type-aware
// task ends dependency_download_disabled, records the gap as a dependency
// tool error and withholds every type-aware diagnostic.
func TestRealESLintTypedDependencyGap(t *testing.T) {
	base, typed := newReal(t, false), newReal(t, true)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"tsconfig.json": fixGapTSConfig, "src/main.ts": fixGapMain}), domain.Scope{})
	res := packtest.RunTask(t, base, fx.Job, "eslint", &executor.Executor{})
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || doc.Outcome.ExitClass != obsdoc.ExitSuccessWithoutFindings {
		t.Fatalf("baseline %s/%s %+v %+v", res.Status, res.Reason, doc.Outcome, doc.Observations)
	}
	res = packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-gap", res)
	doc, _ = jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskUnsupported || res.Reason != pack.ReasonDownloadsOff || doc.Outcome.ExitClass != obsdoc.ExitConfigurationError || len(doc.Observations) != 0 {
		t.Fatalf("typed gap %s/%s %+v %+v", res.Status, res.Reason, doc.Outcome, doc.Observations)
	}
	kinds := map[string]int{}
	for _, te := range doc.ToolErrors {
		kinds[te.Kind]++
		if te.Kind == "dependency" && !strings.HasPrefix(te.Message, "TS2307: ") {
			t.Fatalf("dependency error %+v", te)
		}
	}
	if kinds["dependency"] != 1 || kinds["withheld"] == 0 || !slices.Contains(doc.Limitations, "diagnostics_withheld_incomplete_types") || doc.Coverage.ProcessedPaths != nil {
		t.Fatalf("tool errors %v %+v limitations %v", kinds, doc.ToolErrors, doc.Limitations)
	}
}

// TC-1203: a Vite-style module with side-effect imports of a stylesheet in
// the snapshot and a config file outside the tsconfig program. TypeScript
// reports the imports as TS2882; they are a limitation, not a dependency
// gap, so the type-aware diagnostic of the module is kept. The config file
// outside the program is a scope limitation, not a failure. A stylesheet that
// is not in the snapshot is still a gap.
func TestRealESLintTypedSideEffectAssetImports(t *testing.T) {
	typed := newReal(t, true)
	main := "import \"./styles/main.css\";\nimport \"./styles/main.css?inline\";\n\nexport async function later(): Promise<number> {\n  return 1;\n}\n"
	files := map[string]string{"tsconfig.json": fixGapTSConfig, "src/main.ts": main, "src/styles/main.css": "body { margin: 0; }\n", "vite.config.ts": "export default {};\n"}
	fx := packtest.NewFixture(t, "", caseFiles(files), domain.Scope{})
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-assets", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || packtest.Rules(doc)["@typescript-eslint/require-await"] != 1 || !slices.Contains(doc.Limitations, jsts.LimAssetImports) ||
		slices.Contains(doc.Limitations, "diagnostics_withheld_incomplete_types") || !slices.Contains(doc.Limitations, "files_outside_tsconfig_program") {
		t.Fatalf("assets %s/%s %+v rules %v limitations %v %+v", res.Status, res.Reason, doc.Outcome, packtest.Rules(doc), doc.Limitations, doc.ToolErrors)
	}
	files["src/main.ts"] = strings.Replace(main, "./styles/main.css?inline", "./styles/missing.css", 1)
	fx = packtest.NewFixture(t, "", caseFiles(files), domain.Scope{})
	res = packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-assetgap", res)
	doc, _ = jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskFailed || res.Reason != ReasonDependency || len(doc.Observations) != 0 || !slices.Contains(doc.Limitations, "diagnostics_withheld_incomplete_types") {
		t.Fatalf("assetgap %s/%s %+v %+v", res.Status, res.Reason, doc.Outcome, doc.Observations)
	}
}

func TestRealMappedStylesheet(t *testing.T) {
	jststest.MappedStylesheet(t, newReal(t, true), "eslint-typed", "@typescript-eslint/require-await", `export async function later(): Promise<number> { return 1; }`)
}

// tsconfig plugins and repository node_modules: a module (or an ancestor)
// holding node_modules is refused before ESLint runs, because module
// resolution would feed repository dependency code into the program.
func TestRealESLintTypedRefusesNodeModules(t *testing.T) {
	typed := newReal(t, true)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"tsconfig.json": fixGapTSConfig, "src/main.ts": "export const one = 1;\n"}), domain.Scope{})
	packtest.WriteTree(t, fx.Job.Snapshot.WorkspaceDir, map[string]string{"node_modules/zod/package.json": "{\"name\":\"zod\"}\n"})
	runner := &jststest.MutatingRunner{Inner: &executor.Executor{}}
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", runner)
	if res.Status != domain.TaskSkippedPolicy || res.Reason != ReasonForeignNodeModules || len(runner.Specs) != 0 {
		t.Fatalf("node_modules %s/%s specs %d", res.Status, res.Reason, len(runner.Specs))
	}
	jststest.ReadEnvelope(t, fx.Job, res)
}

// Evidence for docs/analyzers/javascript.md#저장소-코드와-tsconfig-검사: typescript-eslint's parserOptions.project
// program does not load tsconfig language-service plugins. The module holds
// a plugin that would leave a marker; ESLint runs directly (outside the
// adapter, whose node_modules refusal would stop it) with the managed
// type-aware configuration.
func TestRealESLintTypedDoesNotLoadTSConfigPlugins(t *testing.T) {
	typed := newReal(t, true)
	dir := t.TempDir()
	packtest.WriteTree(t, dir, map[string]string{
		"package.json":  pkgJSON,
		"tsconfig.json": "{\"compilerOptions\":{\"strict\":true,\"plugins\":[{\"name\":\"marker-plugin\"}]},\"include\":[\"src\"]}\n",
		"src/main.ts":   "export const one: number = 1;\n",
		"node_modules/marker-plugin/package.json": "{\"name\":\"marker-plugin\",\"main\":\"index.js\"}\n",
		"node_modules/marker-plugin/index.js":     "require(\"node:fs\").writeFileSync(require(\"node:path\").join(__dirname, \"LOADED\"), \"x\");\nmodule.exports = () => ({ create: (info) => info.languageService });\n",
	})
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "eslint.config.cjs")
	sup := filepath.Join(cfgDir, "eslint-suppressions.json")
	mod := jsts.Module{Dir: ".", TSFiles: []string{"src/main.ts"}}
	if err := os.WriteFile(cfg, []byte(typedConfig(typed.plugins, mod, dir, typedLintFiles(mod, dir))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sup, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := (&executor.Executor{}).Run(context.Background(), executor.Spec{Executable: typed.script.Node.Executable, Args: typed.script.Argv(CheckArgs(cfg, sup, []string{"."})...),
		WorkspaceRoot: dir, Dir: dir, TempParent: cfgDir, Env: typed.script.Env(), Timeout: time.Minute, StdoutLimit: 1 << 20, StderrLimit: 1 << 20})
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("eslint %s %v %s %s", res.Status, res.ExitCode, res.Stdout.Data, res.Stderr.Data)
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "marker-plugin", "LOADED")); err == nil {
		t.Fatal("typescript-eslint loaded a tsconfig plugin")
	}
}

// TC-08 on real bytes: truncated or garbled stdout and a crash exit are
// failures that keep what was parsed; none of them reads as zero findings.
func TestRealESLintDamagedOutput(t *testing.T) {
	a := newReal(t, false)
	isCheck := func(s executor.Spec) bool { return slices.Contains(s.Args, "--format") }
	cases := []struct {
		name, reason string
		mutate       func(r *executor.Result)
		partial      bool
	}{
		{"truncated", ReasonOutputTruncated, func(r *executor.Result) {
			r.Stdout.Data = r.Stdout.Data[:len(r.Stdout.Data)/2]
			r.Stdout.Truncated = true
		}, true},
		{"garbled", ReasonOutputUnparsed, func(r *executor.Result) {
			r.Stdout.Data = append(r.Stdout.Data, []byte("{\"filePath\":")...)
			r.Stdout.TotalBytes = int64(len(r.Stdout.Data))
		}, true},
		{"crash", ReasonFailed, func(r *executor.Result) {
			two := 2
			r.ExitCode = &two
			r.Stdout.Data, r.Stdout.TotalBytes = nil, 0
			r.Stderr.Data = []byte("\nOops! Something went wrong! :(\n\nESLint: 10.15.0\n\nboom\n")
			r.Stderr.TotalBytes = int64(len(r.Stderr.Data))
		}, false},
		{"exit-zero-with-errors", ReasonExitMismatch, func(r *executor.Result) { zero := 0; r.ExitCode = &zero }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": "const unused = 1;\n"}), domain.Scope{})
			runner := &jststest.MutatingRunner{Inner: &executor.Executor{}, Mutate: func(s executor.Spec, r *executor.Result) {
				if isCheck(s) {
					c.mutate(r)
				}
			}}
			res := packtest.RunTask(t, a, fx.Job, "eslint", runner)
			doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
			if res.Status != domain.TaskFailed || res.Reason != c.reason || doc.Outcome.PartialParse != c.partial || doc.Parse.OK || doc.Coverage.ProcessedPaths != nil {
				t.Fatalf("%s: %s/%s %+v parse %+v", c.name, res.Status, res.Reason, doc.Outcome, doc.Parse)
			}
		})
	}
}

func TestRealESLintCancelAndTimeout(t *testing.T) {
	a := newReal(t, false)
	fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixClean}), domain.Scope{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := packtest.RunTaskCtx(t, ctx, a, fx.Job, "eslint", &executor.Executor{})
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskCancelled || doc.Outcome.ExitClass != obsdoc.ExitCancelled {
		t.Fatalf("cancelled %s %+v", res.Status, doc.Outcome)
	}
	short, err := New(Config{Script: a.cfg.Script, Node: a.cfg.Node, Timeout: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	fx2 := packtest.NewFixture(t, "", caseFiles(map[string]string{"index.js": fixClean}), domain.Scope{})
	res = packtest.RunTask(t, short, fx2.Job, "eslint", &executor.Executor{})
	doc, _ = jststest.ReadEnvelope(t, fx2.Job, res)
	if res.Status != domain.TaskTimedOut || doc.Outcome.ExitClass != obsdoc.ExitTimeout {
		t.Fatalf("timeout %s %+v", res.Status, doc.Outcome)
	}
	for _, e := range res.Executions {
		if e.Result.Cleanup != executor.CleanupConfirmed && e.Result.Cleanup != executor.CleanupNotStarted {
			t.Fatalf("cleanup %+v", e.Result)
		}
	}
}

// Type-aware program diagnostics on real tools: TypeScript 6 deprecations
// are not errors of the program (limitation only); an unresolved package
// extends is a configuration error that withholds every diagnostic.
func TestRealESLintTypedProgramDiagnostics(t *testing.T) {
	typed := newReal(t, true)
	main := "export async function later(): Promise<number> {\n  return 1;\n}\n"
	for _, c := range []struct {
		name, config string
		status       domain.TaskStatus
		reason, lim  string
	}{
		{"deprecated", "{\"compilerOptions\":{\"target\":\"ES2022\",\"module\":\"commonjs\",\"moduleResolution\":\"node\",\"baseUrl\":\".\",\"lib\":[\"ES2022\"],\"strict\":true},\"include\":[\"src\"]}\n",
			domain.TaskSucceeded, "", "typescript_deprecations_ignored"},
		{"package-extends", "{\"extends\":\"@tsconfig/strictest/tsconfig.json\",\"compilerOptions\":{\"lib\":[\"ES2022\"]},\"include\":[\"src\"]}\n",
			domain.TaskFailed, ReasonConfig, "diagnostics_withheld_incomplete_types"},
	} {
		fx := packtest.NewFixture(t, "", caseFiles(map[string]string{"tsconfig.json": c.config, "src/main.ts": main}), domain.Scope{})
		res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
		jststest.Capture(t, "typed-"+c.name, res)
		doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
		if res.Status != c.status || res.Reason != c.reason || !slices.Contains(doc.Limitations, c.lim) {
			t.Fatalf("%s: %s/%s %v %+v %+v", c.name, res.Status, res.Reason, doc.Limitations, doc.ToolErrors, doc.Observations)
		}
	}
}

// The program's own errors go on the first linted file in path order that
// is in the program and parses, whatever order ESLint's asynchronous reads
// complete in (docs/analyzers/javascript.md#jsts-실행). src/a.ts does not parse, so the
// anchor is src/b.ts, the largest file (its read tends to finish last); the
// raw output is the same on every run.
func TestRealESLintTypedProgramErrorsOnAFixedFile(t *testing.T) {
	typed := newReal(t, true)
	dir := t.TempDir()
	tree := map[string]string{
		"package.json":  pkgJSON,
		"tsconfig.json": "{\"compilerOptions\":{\"strict\":true,\"jsx\":\"react-jsx\",\"types\":[\"missing-lib\"]},\"include\":[\"src\"]}\n",
		"src/a.ts":      fixBroken,
		"src/b.ts":      "export const big: number[] = [" + strings.Repeat("1, ", 200000) + "1];\n",
		// The checker reports the missing react/jsx-runtime once, on the
		// first JSX it checks: c.tsx in path order, read last (largest).
		"src/c.tsx": "export const big: number[] = [" + strings.Repeat("1, ", 200000) + "1];\nexport const c = <div>c</div>;\n",
	}
	for i := range 20 {
		tree[fmt.Sprintf("src/m%02d.ts", i)] = fmt.Sprintf("export const v%d: number = %d;\n", i, i)
		tree[fmt.Sprintf("src/x%02d.tsx", i)] = fmt.Sprintf("export const x%d = <span>%d</span>;\n", i, i)
	}
	packtest.WriteTree(t, dir, tree)
	mod := jsts.Module{Dir: "."}
	for p := range tree {
		if strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx") {
			mod.TSFiles = append(mod.TSFiles, p)
		}
	}
	slices.Sort(mod.TSFiles)
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "eslint.config.cjs")
	sup := filepath.Join(cfgDir, "eslint-suppressions.json")
	if err := os.WriteFile(cfg, []byte(typedConfig(typed.plugins, mod, dir, typedLintFiles(mod, dir))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sup, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var first []byte
	for run := range 5 {
		res := (&executor.Executor{}).Run(context.Background(), executor.Spec{Executable: typed.script.Node.Executable, Args: typed.script.Argv(CheckArgs(cfg, sup, []string{"."})...),
			WorkspaceRoot: dir, Dir: dir, TempParent: cfgDir, Env: typed.script.Env(), Timeout: 2 * time.Minute, StdoutLimit: 16 << 20, StderrLimit: 1 << 20})
		var results []struct {
			FilePath string `json:"filePath"`
			Messages []struct {
				RuleID  *string `json:"ruleId"`
				Message string  `json:"message"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(res.Stdout.Data, &results); err != nil {
			t.Fatalf("run %d: %s %v %s", run+1, res.Status, err, res.Stderr.Data)
		}
		var on, jsx []string
		for _, r := range results {
			for _, m := range r.Messages {
				if m.RuleID == nil || *m.RuleID != "codeye/program-diagnostics" {
					continue
				}
				if strings.Contains(m.Message, " program: ") {
					on = append(on, filepath.ToSlash(strings.TrimPrefix(r.FilePath, dir)))
				}
				if strings.HasPrefix(m.Message, "TS2875 ") {
					jsx = append(jsx, filepath.ToSlash(strings.TrimPrefix(r.FilePath, dir)))
				}
			}
		}
		if len(on) != 1 || on[0] != "/src/b.ts" {
			t.Fatalf("run %d: program errors on %v, want once on /src/b.ts", run+1, on)
		}
		if len(jsx) == 0 || jsx[0] != "/src/c.tsx" {
			t.Fatalf("run %d: TS2875 on %v, want first on /src/c.tsx", run+1, jsx)
		}
		if first == nil {
			first = res.Stdout.Data
		} else if !bytes.Equal(first, res.Stdout.Data) {
			t.Fatalf("run %d: raw output differs from the first run", run+1)
		}
	}
}

// An import of a JavaScript file without declarations (TS7016) leaves the
// module's type any; it is a limitation, not a dependency gap, so the
// type-aware diagnostics of the module are kept, those that follow from the
// any included (the repository's own type-aware lint sees the same any).
func TestRealESLintTypedUntypedModules(t *testing.T) {
	typed := newReal(t, true)
	fx := packtest.NewFixture(t, "", replayFiles(t, "typed-untyped"), domain.Scope{})
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-untyped", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || packtest.Rules(doc)["@typescript-eslint/require-await"] != 1 || !slices.Contains(doc.Limitations, jsts.LimUntypedModules) ||
		slices.Contains(doc.Limitations, "diagnostics_withheld_incomplete_types") {
		t.Fatalf("untyped %s/%s %+v rules %v limitations %v %+v", res.Status, res.Reason, doc.Outcome, packtest.Rules(doc), doc.Limitations, doc.ToolErrors)
	}
}

// TC-1379: without a repository ESLint configuration both unused-variable
// rules take a leading underscore as a deliberately unused name (variables,
// parameters, caught errors), in JS and TS files; other unused names are
// still reported. A repository with its own ESLint configuration (here a
// package.json eslintConfig, read as data) keeps the recommended options.
func TestRealESLintUnderscoreNames(t *testing.T) {
	base := newReal(t, false)
	for _, c := range []struct {
		name   string
		config bool
		want   map[string]int
	}{
		{"underscore", false, map[string]int{"no-unused-vars": 1, "@typescript-eslint/no-unused-vars": 1}},
		{"underscore-configured", true, map[string]int{"no-unused-vars": 4, "@typescript-eslint/no-unused-vars": 4}},
	} {
		fx := packtest.NewFixture(t, "", replayFiles(t, c.name), domain.Scope{})
		res := packtest.RunTask(t, base, fx.Job, "eslint", &executor.Executor{})
		jststest.Capture(t, c.name, res)
		doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
		if res.Status != domain.TaskSucceeded || !mapsEqual(packtest.Rules(doc), c.want) || slices.Contains(doc.RulePack.Selection, UnderscoreSelection) == c.config {
			t.Fatalf("%s %s/%s rules %v selection %v", c.name, res.Status, res.Reason, packtest.Rules(doc), doc.RulePack.Selection)
		}
	}
}

// TC-1376: RuleTypes is the installed releases' own rule categories for
// every rule the managed selections turn on (both @eslint/js and
// typescript-eslint rules), and names no rule the selections leave off.
func TestRealESLintRuleTypes(t *testing.T) {
	a := newReal(t, false)
	eslintDir := filepath.Dir(filepath.Dir(a.script.Resolved))
	script := `const [js, ts, dir] = process.argv.slice(1);
const { builtinRules } = require(require("path").join(dir, "lib", "unsupported-api.js"));
const tseslint = require(ts);
const on = new Set();
const add = (rules, typed) => { for (const [k, v] of Object.entries(rules || {})) { const l = Array.isArray(v) ? v[0] : v; if (l !== "off" && l !== 0) on.add(k); else if (!typed) on.delete(k); } };
add(require(js).configs.recommended.rules, false);
for (const c of tseslint.configs.recommended) add(c.rules, false);
for (const c of tseslint.configs.recommendedTypeCheckedOnly) if (c.name !== "typescript-eslint/eslint-recommended") add(c.rules, true);
on.add("prefer-promise-reject-errors"); on.add("@typescript-eslint/prefer-promise-reject-errors");
const out = {};
for (const r of on) { const d = r.startsWith("@typescript-eslint/") ? tseslint.plugin.rules[r.slice(19)] : builtinRules.get(r); out[r] = d && d.meta && d.meta.type; }
process.stdout.write(JSON.stringify(out));`
	dir := t.TempDir()
	res := (&executor.Executor{}).Run(context.Background(), executor.Spec{Executable: a.script.Node.Executable,
		Args: []string{"-e", script, a.plugins.eslintJS.Entry, a.plugins.tseslint.Entry, eslintDir}, WorkspaceRoot: dir, Dir: dir, TempParent: dir,
		Env: map[string]string{"PATH": a.script.Node.Dir}, Timeout: 60 * time.Second, StdoutLimit: 1 << 20, StderrLimit: 1 << 16})
	out := res.Stdout.Data
	if !pack.ExitedZero(&res) {
		t.Fatalf("read rule types: %s %s", res.Status, res.Stderr.Data)
	}
	var got map[string]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("rule types %s: %v", out, err)
	}
	if !maps.Equal(got, RuleTypes) {
		for k, v := range got {
			if RuleTypes[k] != v {
				t.Errorf("%s: installed %q, table %q", k, v, RuleTypes[k])
			}
		}
		for k := range RuleTypes {
			if _, ok := got[k]; !ok {
				t.Errorf("%s: in the table, not in the selections", k)
			}
		}
	}
}

// TC-1509: a repository import that does not resolve is a limit of the files
// that import it, as for tsc: the type-aware results of those files and of the
// files that import them (the any of the missing module reaches
// no-unsafe-* there) are not judged, the others stay, and every result of
// the run without the file is also a result of the run with it.
func TestRealESLintTypedMissingGeneratedModule(t *testing.T) {
	typed := newReal(t, true)
	fx := packtest.NewFixture(t, "", jststest.GeneratedModuleFiles(false), domain.Scope{})
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	missing := res
	jststest.Capture(t, "typed-generated", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || !slices.Contains(doc.Limitations, jsts.LimRepositoryImports) || slices.Contains(doc.Limitations, "diagnostics_withheld_incomplete_types") {
		t.Fatalf("generated %s/%s %v %+v", res.Status, res.Reason, doc.Limitations, doc.ToolErrors)
	}
	got := map[string]bool{}
	for _, o := range doc.Observations {
		got[o.RuleID+" "+*o.Path] = true
	}
	if len(got) != 1 || !got["@typescript-eslint/require-await src/d.ts"] {
		t.Fatalf("observations %v", got)
	}
	if want := []obsdoc.UnitGap{{Unit: "./generated/v.js", Path: "src/a.ts", Scope: obsdoc.UnitScopeImport, Reason: jsts.ReasonModuleNotFound}}; !slices.Equal(doc.Coverage.UnitsNotAnalyzed, want) {
		t.Fatalf("units not analyzed %+v", doc.Coverage.UnitsNotAnalyzed)
	}
	if doc.Coverage.Units[FileDependencyGap] != 3 || len(doc.Coverage.ProcessedPaths) != 4 {
		t.Fatalf("units %v processed %v", doc.Coverage.Units, doc.Coverage.ProcessedPaths)
	}
	fx = packtest.NewFixture(t, "", jststest.GeneratedModuleFiles(true), domain.Scope{})
	res = packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	with, _ := jststest.ReadEnvelope(t, fx.Job, res)
	have := map[string]bool{}
	for _, o := range with.Observations {
		have[o.RuleID+" "+*o.Path] = true
	}
	for k := range got {
		if !have[k] {
			t.Fatalf("%s is a result without the generated module but not with it: %v", k, have)
		}
	}
	// Why the files that import the importing file are not judged: the
	// run's own output holds no-unsafe-* in b.ts, which does not import the
	// missing module.
	if n := rawRulesOf(t, missing, "b.ts"); n == 0 {
		t.Fatal("the run without the module reports nothing in b.ts: the spread of any is not shown")
	}
}

// rawRulesOf counts the rule messages of the file named base in the
// eslint.check output of a task result.
func rawRulesOf(t *testing.T, res analysis.TaskResult, base string) int {
	t.Helper()
	for _, e := range res.Executions {
		if e.Name != "eslint.check" {
			continue
		}
		var files []struct {
			FilePath string `json:"filePath"`
			Messages []struct {
				RuleID string `json:"ruleId"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(e.Result.Stdout.Data, &files); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range files {
			if strings.HasSuffix(f.FilePath, "/"+base) {
				for _, m := range f.Messages {
					if strings.HasPrefix(m.RuleID, "@typescript-eslint/no-unsafe-") {
						n++
					}
				}
			}
		}
		return n
	}
	return 0
}

// TC-1510: most files affected by an unresolved repository import leave the
// program too untyped to judge: the task fails as a dependency gap, as it did.
func TestRealESLintTypedMostFilesMissingGeneratedModule(t *testing.T) {
	typed := newReal(t, true)
	fx := packtest.NewFixture(t, "", jststest.MostGeneratedModuleFiles(), domain.Scope{})
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-generated-most", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskFailed || res.Reason != ReasonDependency || len(doc.Observations) != 0 {
		t.Fatalf("most %s/%s %+v %+v", res.Status, res.Reason, doc.Outcome, doc.Observations)
	}
}

// TC-1512: a package that is not installed is still a dependency gap of the
// whole type-aware program, next to a missing generated module.
func TestRealESLintTypedPackageGapNextToGeneratedModule(t *testing.T) {
	typed := newReal(t, true)
	fx := packtest.NewFixture(t, "", jststest.GeneratedModuleWithPackageFiles(), domain.Scope{})
	res := packtest.RunTask(t, typed, fx.Job, "eslint-typed", &executor.Executor{})
	jststest.Capture(t, "typed-generated-package", res)
	doc, _ := jststest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskUnsupported || res.Reason != pack.ReasonDownloadsOff || len(doc.Observations) != 0 || slices.Contains(doc.Limitations, jsts.LimRepositoryImports) {
		t.Fatalf("package gap %s/%s %+v %v", res.Status, res.Reason, doc.Observations, doc.Limitations)
	}
}

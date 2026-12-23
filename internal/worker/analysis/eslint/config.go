package eslint

import (
	"encoding/json"
	"path"
	"path/filepath"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The managed configuration replaces the repository's eslint.config.* (and
// any legacy .eslintrc), which are executable JavaScript CODEYE never loads
// without the repository-code grant. It is generated per task into task
// scratch, outside the snapshot, and loads @eslint/js and typescript-eslint
// by the absolute entry files of the operator's tool directory, so no module
// is resolved from the project or its ancestors (docs/analyzers/javascript.md#jsts-실행).

var (
	jsGlobs = []string{"**/*.js", "**/*.jsx", "**/*.mjs", "**/*.cjs"}
	tsGlobs = []string{"**/*.ts", "**/*.tsx", "**/*.mts", "**/*.cts"}
	// dataIgnores mirror pack.SourceFiles: hidden, testdata, vendor and
	// node_modules directories are data, not the project's own source.
	dataIgnores = []string{"**/.*/**", "**/testdata/**", "**/vendor/**", "**/node_modules/**"}
)

// globEscape makes a directory name a literal minimatch pattern.
func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[]{}()!+@\`, r) {
			b.WriteString("[" + string(r) + "]")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ignores are the module-relative ignore patterns of a task: nested modules
// (their own tasks) and data directories.
func ignores(mod jsts.Module, typed bool) []string {
	out := append([]string{}, dataIgnores...)
	for _, n := range mod.Nested {
		out = append(out, globEscape(jsts.Rel(n, mod.Dir))+"/**")
	}
	if typed {
		// The type-aware task lints TypeScript files only; without this,
		// ESLint's default file patterns would "lint" JS with no rule.
		out = append(out, jsGlobs...)
	}
	return out
}

// unusedUnderscoreOptions are the unused-variable options of a module
// without a repository ESLint configuration: a variable, parameter or caught
// error whose name starts with an underscore is deliberately unused.
var unusedUnderscoreOptions = map[string]string{"varsIgnorePattern": "^_", "argsIgnorePattern": "^_", "caughtErrorsIgnorePattern": "^_"}

// UnderscoreSelection is the selection entry of a baseline task that
// ignores underscore names.
const UnderscoreSelection = "no-unused-vars and @typescript-eslint/no-unused-vars ignore names starting with _ (no repository ESLint configuration)"

// repositoryConfig reports an ESLint configuration of the repository that
// applies to the module: an eslint.config.* or a legacy .eslintrc* in the
// module directory or above it, or a package.json there with an
// eslintConfig key. The names are only looked up in the manifest and a
// package.json is read as data (digest-checked); nothing is run, and the
// repository settings record (internal/toolsettings), which only the report
// reads, is not used.
func repositoryConfig(snapshotDir string, files map[string]source.Entry, dir string) bool {
	for d := dir; ; d = path.Dir(d) {
		for _, name := range eslintConfigNames {
			if _, ok := files[jsts.Join(d, name)]; ok {
				return true
			}
		}
		if packageESLintConfig(snapshotDir, files, jsts.Join(d, "package.json")) {
			return true
		}
		if d == "." || d == "/" || d == "" {
			return false
		}
	}
}

// eslintConfigNames are the configuration files ESLint 10 and its legacy
// format read.
var eslintConfigNames = []string{"eslint.config.js", "eslint.config.mjs", "eslint.config.cjs", "eslint.config.ts", "eslint.config.mts", "eslint.config.cts",
	".eslintrc", ".eslintrc.js", ".eslintrc.cjs", ".eslintrc.json", ".eslintrc.yml", ".eslintrc.yaml"}

// packageESLintConfig reports a package.json of the snapshot with a
// top-level eslintConfig key.
func packageESLintConfig(snapshotDir string, files map[string]source.Entry, p string) bool {
	e, ok := files[p]
	if !ok {
		return false
	}
	b, err := govet.ReadSnapshotFile(snapshotDir, p)
	if err != nil || obsdoc.SHA256Hex(b) != e.SHA256 {
		return false
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return false
	}
	_, ok = top["eslintConfig"]
	return ok
}

func lit(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// baselineConfig is the codeye-js-eslint configuration: @eslint/js
// recommended on JS and TS files, typescript-eslint recommended on TS files
// (its eslint-recommended part turns off the core rules TypeScript itself
// checks), no-undef off everywhere (TS: tsc reports it; JS: the globals come
// from the repository's executable configuration, which is not loaded).
// The core rejection rule runs on JS only; the type-aware task already
// checks rejection reasons on TS. With underscore (the repository has no
// ESLint configuration for the module) both unused-variable rules take a
// leading underscore as a deliberately unused name, the convention
// TypeScript's own unused-parameter check follows; a repository with its
// own configuration keeps the recommended options, since CODEYE cannot read
// what that configuration chose without running it.
func baselineConfig(p plugins, mod jsts.Module, underscore bool) string {
	var b strings.Builder
	b.WriteString("\"use strict\";\n")
	b.WriteString("// CODEYE-managed ESLint configuration " + RulePackID + " v" + RulePackVersion + " (generated for one task; never the repository's).\n")
	b.WriteString("const js = require(" + lit(p.eslintJS.Entry) + ");\n")
	b.WriteString("const tseslint = require(" + lit(p.tseslint.Entry) + ");\n")
	b.WriteString("const JS = " + lit(jsGlobs) + ";\n")
	b.WriteString("const TS = " + lit(tsGlobs) + ";\n")
	b.WriteString("module.exports = [\n")
	b.WriteString("  { name: \"codeye/ignores\", ignores: " + lit(ignores(mod, false)) + " },\n")
	b.WriteString("  { name: \"codeye/jsx\", files: JS, languageOptions: { parserOptions: { ecmaFeatures: { jsx: true } } } },\n")
	b.WriteString("  { ...js.configs.recommended, name: \"codeye/eslint-js-recommended\", files: [...JS, ...TS] },\n")
	b.WriteString("  ...tseslint.configs.recommended.map((c) => ({ ...c, files: TS })),\n")
	b.WriteString("  { name: \"codeye/no-undef-off\", files: [...JS, ...TS], rules: { \"no-undef\": \"off\" } },\n")
	b.WriteString("  { name: \"codeye/promise-rejections\", files: JS, rules: { " + lit(promiseRejectRule) + ": [\"warn\", { allowEmptyReject: true }] } },\n")
	if underscore {
		// After the recommended spreads, and only where each rule is on: the
		// core rule on JS (typescript-eslint turns it off on TS), the
		// typescript-eslint rule on TS. The level restates the recommended one.
		opts := lit(unusedUnderscoreOptions)
		b.WriteString("  { name: \"codeye/unused-underscore-js\", files: JS, rules: { \"no-unused-vars\": [\"error\", " + opts + "] } },\n")
		b.WriteString("  { name: \"codeye/unused-underscore-ts\", files: TS, rules: { \"@typescript-eslint/no-unused-vars\": [\"error\", " + opts + "] } },\n")
	}
	b.WriteString("];\n")
	return b.String()
}

// programRule is the managed codeye/program-diagnostics rule of the
// type-aware task. It reports, as tool records the adapter never turns into
// observations, the program's own errors (configuration, options, global)
// once and the dependency-gap diagnostics of each linted file (the code list
// is jsts.GapCodes, shared with the tsc adapter). typescript-eslint cannot
// tell that a type came from a module it could not resolve; without this
// signal a type-aware run with missing dependencies would look complete.
//
// What it reports must not depend on the order ESLint lints the files: that
// order follows I/O timing, and the TypeScript checker reports some errors
// once, on whichever file it checks first (a missing react/jsx-runtime,
// TS2875). On its first visit of a program the rule therefore checks the
// linted files (LINT, sorted) in path order, before any other rule asked the
// checker anything, and keeps each file's gap diagnostics and then the
// program's own errors; every visit reports from that record. The program's
// own errors go on one fixed file: the first of LINT that is in the program
// and parses.
const programRule = `const GAP = new Set(%GAP%);
const LINT = %LINT%;
const programs = new WeakMap();
const reported = new Set();
function flat(m) {
  if (typeof m === "string") return m;
  let s = m.messageText;
  for (const n of m.next || []) s += "\n" + flat(n);
  return s;
}
function gaps(p, sf) {
  const out = [];
  for (const d of p.getSemanticDiagnostics(sf)) {
    if (!GAP.has(d.code) || d.file !== sf || d.start === undefined) continue;
    const at = sf.getLineAndCharacterOfPosition(d.start);
    out.push({ loc: { line: at.line + 1, column: at.character }, code: String(d.code), text: flat(d.messageText) });
  }
  return out;
}
function prepare(p) {
  let st = programs.get(p);
  if (st) return st;
  st = { anchor: undefined, own: [], files: new Map() };
  for (const f of LINT) {
    const sf = p.getSourceFile(f);
    if (sf === undefined) continue;
    if (st.anchor === undefined && p.getSyntacticDiagnostics(sf).length === 0) st.anchor = f;
    st.files.set(f, gaps(p, sf));
  }
  const seen = new Set();
  for (const d of [...p.getConfigFileParsingDiagnostics(), ...p.getOptionsDiagnostics(), ...p.getGlobalDiagnostics()]) {
    if (d.category !== 1) continue;
    const text = flat(d.messageText);
    if (seen.has(d.code + text)) continue;
    seen.add(d.code + text);
    st.own.push({ code: String(d.code), text });
  }
  programs.set(p, st);
  return st;
}
const codeye = { meta: { name: "codeye", version: "1" }, rules: { "program-diagnostics": {
  meta: { type: "problem", schema: [], messages: { d: "TS{{code}} {{scope}}: {{text}}" } },
  create(context) {
    const s = context.sourceCode.parserServices;
    if (!s || !s.program || !s.esTreeNodeToTSNodeMap) return {};
    return { Program(node) {
      const p = s.program;
      const sf = s.esTreeNodeToTSNodeMap.get(node);
      const st = prepare(p);
      if (context.filename === st.anchor && !reported.has(context.filename)) {
        reported.add(context.filename);
        for (const d of st.own) context.report({ loc: { line: 1, column: 0 }, messageId: "d", data: { code: d.code, scope: "program", text: d.text } });
      }
      if (!sf) return;
      const list = st.files.get(context.filename) || gaps(p, sf);
      for (const d of list) context.report({ loc: d.loc, messageId: "d", data: { code: d.code, scope: "file", text: d.text } });
    } };
  } } } };
`

// typedConfig is the codeye-ts-eslint-typed v1 configuration:
// typescript-eslint recommended-type-checked-only (without its
// eslint-recommended part, whose syntactic rules the baseline runs) on TS
// files of the module's tsconfig program, plus codeye/program-diagnostics.
// The project is "./tsconfig.json" relative to tsconfigRootDir: a relative
// path without glob characters is used as is, while an absolute workspace
// path holding "(", "[" or "*" would be expanded as a glob. lint are the
// absolute paths of the files the task lints, sorted (typedLintFiles).
func typedConfig(p plugins, mod jsts.Module, moduleAbs string, lint []string) string {
	var b strings.Builder
	b.WriteString("\"use strict\";\n")
	b.WriteString("// CODEYE-managed ESLint configuration " + TypedRulePackID + " v" + TypedRulePackVersion + " (generated for one task; never the repository's).\n")
	b.WriteString("const tseslint = require(" + lit(p.tseslint.Entry) + ");\n")
	b.WriteString("const TS = " + lit(tsGlobs) + ";\n")
	b.WriteString(strings.NewReplacer("%GAP%", lit(jsts.GapCodes), "%LINT%", lit(lint)).Replace(programRule))
	b.WriteString("module.exports = [\n")
	b.WriteString("  { name: \"codeye/ignores\", ignores: " + lit(ignores(mod, true)) + " },\n")
	b.WriteString("  ...tseslint.configs.recommendedTypeCheckedOnly.filter((c) => c.name !== \"typescript-eslint/eslint-recommended\").map((c) => ({ ...c, files: TS })),\n")
	b.WriteString("  { name: \"codeye/typed\", files: TS, plugins: { codeye }, rules: { \"codeye/program-diagnostics\": \"error\" },\n")
	b.WriteString("    languageOptions: { parserOptions: { project: [\"./tsconfig.json\"], tsconfigRootDir: " + lit(moduleAbs) + " } } },\n")
	b.WriteString("];\n")
	return b.String()
}

// typedLintFiles are the absolute paths of the module's TypeScript files the
// type-aware configuration lints, in manifest order (sorted): the files whose
// name ends exactly as tsGlobs (the globs are case-sensitive, jsts.IsTS is
// not).
func typedLintFiles(mod jsts.Module, workspace string) []string {
	out := []string{}
	for _, f := range mod.TSFiles {
		for _, g := range tsGlobs {
			if strings.HasSuffix(f, strings.TrimPrefix(g, "**/*")) {
				out = append(out, filepath.Join(workspace, filepath.FromSlash(f)))
				break
			}
		}
	}
	return out
}

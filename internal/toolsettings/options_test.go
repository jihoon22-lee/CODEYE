package toolsettings

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TC-1476: an ESLint configuration's text, never run, is searched for the
// signs of type-checked rules: type information for the parser
// (parserOptions.project, projectService) or a type-checked preset by its
// flat or legacy name. Comments, disableTypeChecked and the presets without
// type information are no sign. A record without options keeps none.
func TestESLintTypeCheckedSign(t *testing.T) {
	cases := []struct {
		base, text string
		typed      bool
	}{
		{"eslint.config.js", "export default tseslint.config(...tseslint.configs.recommendedTypeChecked)", true},
		{"eslint.config.mjs", "export default [...tseslint.configs.strictTypeCheckedOnly]", true},
		{"eslint.config.ts", "export default [{ languageOptions: { parserOptions: { projectService: true } } }]", true},
		{"eslint.config.js", "export default [{ languageOptions: { parserOptions: { project: './tsconfig.json' } } }]", true},
		{".eslintrc.json", `{"extends": ["plugin:@typescript-eslint/recommended-requiring-type-checking"]}`, true},
		{".eslintrc.cjs", "module.exports = { parserOptions: { 'project': ['./tsconfig.json'] } }", true},
		{".eslintrc.yml", "extends:\n  - plugin:@typescript-eslint/strict-type-checked\n", true},
		{".eslintrc", "parserOptions:\n  project: ./tsconfig.json\n", true},
		{".eslintrc", `{"parserOptions": {"project": true}}`, true},
		// No sign: the presets without type information, a preset that
		// turns type-checked rules off, signs in comments only, rules alone.
		{"eslint.config.js", "export default tseslint.config(js.configs.recommended, ...tseslint.configs.recommended)", false},
		{"eslint.config.js", "export default [...tseslint.configs.recommended, tseslint.configs.disableTypeChecked]", false},
		{"eslint.config.js", "// ...tseslint.configs.recommendedTypeChecked\n/* projectService: true */\nexport default [{ rules: { 'no-console': 'off' } }]", false},
		{"eslint.config.js", "export default [{ rules: { '@typescript-eslint/no-unused-vars': 'error' } }] // see https://typescript-eslint.io", false},
		{".eslintrc.yml", "# extends: plugin:@typescript-eslint/recommended-type-checked\nrules:\n  no-console: off\n", false},
		{"eslint.config.js", "const s = '// projectService: true';\nexport default []", true},
	}
	for _, c := range cases {
		got, err := parseFile(".eslintrc", c.base, []byte(c.text), true)
		if err != nil || len(got) != 1 || got[0].Tool != ESLint {
			t.Fatalf("%s %q: %v %v", c.base, c.text, got, err)
		}
		if typed := slices.Contains(got[0].Options, OptionTypeChecked); typed != c.typed {
			t.Errorf("%s %q: type-checked %v, want %v", c.base, c.text, typed, c.typed)
		}
		plain, _ := parseFile(".eslintrc", c.base, []byte(c.text), false)
		if !reflect.DeepEqual(plain, []Setting{{Tool: ESLint}}) {
			t.Errorf("%s without options: %v", c.base, plain)
		}
	}
	got, err := parseFile("package.json", "package.json", []byte(`{"eslintConfig":{"extends":["plugin:@typescript-eslint/recommended-type-checked"]}}`), true)
	if err != nil || !reflect.DeepEqual(got, []Setting{{Tool: ESLint, Options: []string{OptionTypeChecked}}}) {
		t.Errorf("package.json eslintConfig: %v %v", got, err)
	}
}

// TC-1477: mypy's codes and options are read from every file mypy reads:
// pyproject.toml [tool.mypy] with its [[tool.mypy.overrides]] (module as a
// string or a list, also inline), and the [mypy] and [mypy-<patterns>]
// sections of mypy.ini, .mypy.ini and setup.cfg (comma lists, continuation
// lines, configparser booleans). strict turns on check_untyped_defs unless
// the same section sets it false.
func TestMypyOptions(t *testing.T) {
	cases := []struct {
		kind, text string
		want       Setting
	}{
		{"pyproject.toml", "[tool.mypy]\npython_version = \"3.11\"\nignore_missing_imports = true\ndisable_error_code = [\"var-annotated\"]\n",
			Setting{Tool: Mypy, Off: []string{"var-annotated"}}},
		{"pyproject.toml", "[tool.mypy]\nstrict = true\n", Setting{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}}},
		{"pyproject.toml", "[tool.mypy]\nstrict = true\ncheck_untyped_defs = false\n", Setting{Tool: Mypy}},
		{"pyproject.toml", "[tool.mypy]\ndisable_error_code = \"misc, index\"\n\n[[tool.mypy.overrides]]\nmodule = \"pkg.legacy.*\"\nignore_errors = true\n\n[[tool.mypy.overrides]]\nmodule = [\"pkg.core\", \"pkg.*.api\"]\ncheck_untyped_defs = true\ndisable_error_code = [\"union-attr\"]\n\n[[tool.mypy.overrides]]\nmodule = \"pkg.quiet\"\nfollow_imports = \"skip\"\n",
			Setting{Tool: Mypy, Off: []string{"index", "misc"}, Modules: []Module{
				{Patterns: []string{"pkg.legacy.*"}, Options: []string{OptionIgnoreErrors}},
				{Patterns: []string{"pkg.core", "pkg.*.api"}, Off: []string{"union-attr"}, Options: []string{OptionCheckUntypedDefs}},
			}}},
		{"pyproject.toml", "[tool.mypy]\ncheck_untyped_defs = true\noverrides = [{ module = \"old\", check_untyped_defs = false }]\n",
			Setting{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}, Modules: []Module{{Patterns: []string{"old"}, Options: []string{OptionNoCheckUntypedDefs}}}}},
		{"mypy.ini", "[mypy]\n# codes the team turned off\ndisable_error_code = var-annotated,\n    operator\ncheck_untyped_defs = True\n\n[mypy-tests.*,scripts.*]\nignore_errors = yes\n",
			Setting{Tool: Mypy, Off: []string{"operator", "var-annotated"}, Options: []string{OptionCheckUntypedDefs}, Modules: []Module{{Patterns: []string{"tests.*", "scripts.*"}, Options: []string{OptionIgnoreErrors}}}}},
		{".mypy.ini", "[mypy]\n", Setting{Tool: Mypy}},
		{"setup.cfg", "[metadata]\nname = x\n[mypy]\nstrict: 1\n[mypy-foo.*]\ndisable_error_code = attr-defined\n",
			Setting{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}, Modules: []Module{{Patterns: []string{"foo.*"}, Off: []string{"attr-defined"}}}}},
	}
	for _, c := range cases {
		got, err := parseFile(c.kind, c.kind, []byte(c.text), true)
		if err != nil {
			t.Fatalf("%s %q: %v", c.kind, c.text, err)
		}
		var mypy *Setting
		for i := range got {
			if got[i].Tool == Mypy {
				mypy = &got[i]
			}
		}
		if mypy == nil || !reflect.DeepEqual(*mypy, c.want) {
			t.Errorf("%s %q:\n got %+v\nwant %+v", c.kind, c.text, mypy, c.want)
		}
		rec := Record{Edition: OptionsEdition, Files: []File{{Path: c.kind, SHA256: strings.Repeat("a", 64), Settings: got}}, Unread: []Unread{}}
		if err := rec.Validate(); err != nil {
			t.Errorf("%s: %v", c.kind, err)
		}
		if plain, _ := parseFile(c.kind, c.kind, []byte(c.text), false); !slices.ContainsFunc(plain, func(s Setting) bool { return reflect.DeepEqual(s, Setting{Tool: Mypy}) }) {
			t.Errorf("%s without options: %v", c.kind, plain)
		}
	}
	for _, bad := range []struct{ kind, text string }{
		{"mypy.ini", "[mypy]\ncheck_untyped_defs = maybe\n"},
		{"pyproject.toml", "[tool.mypy]\nstrict = \"yes\"\n"},
		{"pyproject.toml", "[tool.mypy]\ndisable_error_code = [1]\n"},
	} {
		if _, err := parseFile(bad.kind, bad.kind, []byte(bad.text), true); err == nil {
			t.Errorf("%s %q: read", bad.kind, bad.text)
		}
	}
}

// TC-1478: the mypy configuration of a file is the one mypy takes: the
// nearest directory at or above the file with a mypy configuration, and in
// one directory mypy.ini, .mypy.ini, pyproject.toml, setup.cfg in that
// order (measured with mypy 2.4.1). A module section applies when a
// pattern matches a module name the file can have below the
// configuration's directory; sections apply in file order and disabled
// codes add up.
func TestMypyConfigurationOfAFile(t *testing.T) {
	file := func(p string, s Setting) File {
		return File{Path: p, SHA256: strings.Repeat("a", 64), Settings: []Setting{s}}
	}
	rec := Record{Edition: OptionsEdition, Files: []File{
		file(".mypy.ini", Setting{Tool: Mypy, Off: []string{"misc"}}),
		file("pyproject.toml", Setting{Tool: Mypy, Off: []string{"index"}}),
		file("setup.cfg", Setting{Tool: Mypy, Off: []string{"operator"}}),
		file("svc/pyproject.toml", Setting{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}, Modules: []Module{
			{Patterns: []string{"app.legacy.*"}, Off: []string{"union-attr"}, Options: []string{OptionNoCheckUntypedDefs}},
			{Patterns: []string{"app.*.gen"}, Options: []string{OptionIgnoreErrors}},
		}}),
		file("svc/setup.cfg", Setting{Tool: Mypy, Off: []string{"arg-type"}}),
		file("web/pyproject.toml", Setting{Tool: Ruff}),
	}, Unread: []Unread{}}
	if s, dir, ok := rec.Mypy("app/a.py"); !ok || dir != "." || !reflect.DeepEqual(s.Off, []string{"misc"}) {
		t.Errorf("root file: %v %q %v", s, dir, ok)
	}
	if s, dir, ok := rec.Mypy("web/a.py"); !ok || dir != "." || !reflect.DeepEqual(s.Off, []string{"misc"}) {
		t.Errorf("a directory without mypy configuration takes the parent's: %v %q %v", s, dir, ok)
	}
	cases := []struct {
		path    string
		off     []string
		untyped bool
		ignored bool
	}{
		{"svc/app/core.py", nil, true, false},
		{"svc/src/app/legacy/old.py", []string{"union-attr"}, false, false},
		{"svc/app/legacy/__init__.py", []string{"union-attr"}, false, false},
		{"svc/app/x/gen.py", nil, true, true},
		{"svc/app/x/y/gen.py", nil, true, true},
		{"svc/app/gen.py", nil, true, false},
	}
	for _, c := range cases {
		s, dir, ok := rec.Mypy(c.path)
		if !ok || dir != "svc" {
			t.Fatalf("%s: %q %v", c.path, dir, ok)
		}
		off, untyped, ignored, _ := s.MypyFor(c.path, dir)
		if !reflect.DeepEqual(off, c.off) && (len(off) > 0 || len(c.off) > 0) || untyped != c.untyped || ignored != c.ignored {
			t.Errorf("%s: off %v untyped %v ignored %v, want %v %v %v", c.path, off, untyped, ignored, c.off, c.untyped, c.ignored)
		}
	}
	if !rec.MypyLeavesUntyped() {
		t.Error("a configuration without check_untyped_defs leaves untyped definitions unchecked")
	}
	strict := Record{Edition: OptionsEdition, Files: []File{file("pyproject.toml", Setting{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}})}, Unread: []Unread{}}
	if strict.MypyLeavesUntyped() {
		t.Error("check_untyped_defs everywhere leaves nothing unchecked")
	}
	if (Record{Files: []File{}, Unread: []Unread{}}).MypyLeavesUntyped() {
		t.Error("no mypy configuration")
	}
}

// TC-1479: pyright's rules set to false or "none" are read from
// pyrightconfig.json and [tool.pyright]; pyrightconfig.json wins in one
// directory. typeCheckingMode and other keys are not read.
func TestPyrightRulesOff(t *testing.T) {
	got, err := parseFile("pyrightconfig.json", "pyrightconfig.json", []byte(`{"typeCheckingMode":"basic","reportOptionalMemberAccess":false,"reportMissingImports":"none","reportUnusedImport":"warning","include":["src"]}`), true)
	if err != nil || !reflect.DeepEqual(got, []Setting{{Tool: Pyright, Off: []string{"reportMissingImports", "reportOptionalMemberAccess"}}}) {
		t.Errorf("pyrightconfig.json: %v %v", got, err)
	}
	got, err = parseFile("pyproject.toml", "pyproject.toml", []byte("[tool.pyright]\nreportPrivateUsage = false\nreportAttributeAccessIssue = \"none\"\nreportCallIssue = \"error\"\n"), true)
	if err != nil || !reflect.DeepEqual(got, []Setting{{Tool: Pyright, Off: []string{"reportAttributeAccessIssue", "reportPrivateUsage"}}}) {
		t.Errorf("[tool.pyright]: %v %v", got, err)
	}
	rec := Record{Edition: OptionsEdition, Files: []File{
		{Path: "pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Pyright, Off: []string{"reportPrivateUsage"}}}},
		{Path: "pyrightconfig.json", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Pyright, Off: []string{"reportCallIssue"}}}},
	}, Unread: []Unread{}}
	if s, ok := rec.Pyright("app/a.py"); !ok || !reflect.DeepEqual(s.Off, []string{"reportCallIssue"}) {
		t.Errorf("pyrightconfig.json first: %v %v", s, ok)
	}
}

// TC-1480: the options exist only in an options edition record; a record
// without the edition refuses them (an earlier controller never gets
// them), Make writes the edition only when asked, and an options edition
// refuses options a tool does not have.
func TestOptionsEdition(t *testing.T) {
	rec := func(edition int, s Setting) Record {
		return Record{Edition: edition, Files: []File{{Path: "pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []Setting{s}}}, Unread: []Unread{}}
	}
	options := []Setting{
		{Tool: Mypy, Off: []string{"var-annotated"}},
		{Tool: Mypy, Options: []string{OptionCheckUntypedDefs}},
		{Tool: Mypy, Modules: []Module{{Patterns: []string{"a.*"}, Options: []string{OptionIgnoreErrors}}}},
		{Tool: Pyright, Off: []string{"reportCallIssue"}},
		{Tool: ESLint, Options: []string{OptionTypeChecked}},
	}
	for _, s := range options {
		if err := rec(0, s).Validate(); err == nil {
			t.Errorf("record without the edition holds %+v", s)
		}
		if err := rec(OptionsEdition, s).Validate(); err != nil {
			t.Errorf("options edition %+v: %v", s, err)
		}
	}
	for _, s := range []Setting{
		{Tool: ESLint, Options: []string{OptionCheckUntypedDefs}},
		{Tool: Mypy, Options: []string{OptionTypeChecked}},
		{Tool: Mypy, Options: []string{OptionIgnoreErrors, OptionCheckUntypedDefs}},
		{Tool: Mypy, Modules: []Module{{Patterns: []string{"a b"}, Options: []string{OptionIgnoreErrors}}}},
		{Tool: Mypy, Modules: []Module{{Patterns: []string{"a"}}}},
		{Tool: Mypy, Modules: []Module{{Patterns: []string{"a"}, Options: []string{OptionCheckUntypedDefs, OptionNoCheckUntypedDefs}}}},
		{Tool: Pyright, Options: []string{OptionTypeChecked}},
		{Tool: Golangci, Off: []string{"errcheck"}},
		{Tool: Ruff, Options: []string{OptionTypeChecked}},
	} {
		if err := rec(OptionsEdition, s).Validate(); err == nil {
			t.Errorf("options edition holds %+v", s)
		}
	}
	if err := (Record{Edition: 3, Files: []File{}, Unread: []Unread{}}).Validate(); err == nil {
		t.Error("unknown edition")
	}
}

// TC-1478: the configuration text comes from the analysed repository. A
// mypy configuration up to MaxEntries kept entries is read; one over it is
// refused as a whole while it is read (errTooMany, unread as too_large),
// never kept in part. Repeated patterns and codes are kept once, a pattern
// longer than the record's value bound is not kept, and matching a long
// many-star pattern against a long module name stays bounded.
func TestMypyConfigurationBounds(t *testing.T) {
	codesText := func(n int) string {
		list := make([]string, n)
		for i := range list {
			list[i] = fmt.Sprintf("c%d", i)
		}
		return strings.Join(list, ", ")
	}
	if got, err := parseFile("mypy.ini", "mypy.ini", []byte("[mypy]\ndisable_error_code = "+codesText(MaxEntries)+"\n"), true); err != nil || len(got[0].Off) != MaxEntries {
		t.Errorf("at the bound: %v", err)
	}
	for _, text := range []string{
		"[mypy]\ndisable_error_code = " + codesText(MaxEntries+1) + "\n",
		"[mypy]\ndisable_error_code = c0\n" + strings.Repeat("    c1\n", MaxEntries+1),
		strings.Repeat("[mypy-a]\nignore_errors = True\n", MaxEntries),
	} {
		if _, err := parseFile("mypy.ini", "mypy.ini", []byte(text), true); !errors.Is(err, errTooMany) {
			t.Errorf("over the bound (%d bytes): %v", len(text), err)
		}
	}
	var toml strings.Builder
	toml.WriteString("[tool.mypy]\n")
	for range MaxEntries {
		toml.WriteString("[[tool.mypy.overrides]]\nmodule = \"a\"\nignore_errors = true\n")
	}
	if _, err := parseFile("pyproject.toml", "pyproject.toml", []byte(toml.String()), true); !errors.Is(err, errTooMany) {
		t.Errorf("pyproject over the bound: %v", err)
	}
	got, err := parseFile("mypy.ini", "mypy.ini", []byte("[mypy]\ndisable_error_code = misc, misc, index\n[mypy-a.*, a.*]\nignore_errors = 1\n"), true)
	if err != nil || !reflect.DeepEqual(got[0].Off, []string{"index", "misc"}) || !reflect.DeepEqual(got[0].Modules[0].Patterns, []string{"a.*"}) {
		t.Errorf("repeats: %+v %v", got, err)
	}
	// A pattern past the record's bounds refuses the whole file.
	for _, p := range []string{strings.Repeat("x", maxValue+1), strings.Repeat("x.", MaxModuleDepth) + "y"} {
		if _, err := parseFile("mypy.ini", "mypy.ini", []byte("[mypy]\n[mypy-a, "+p+"]\nignore_errors = 1\n"), true); !errors.Is(err, errTooMany) {
			t.Errorf("pattern of %d bytes: %v", len(p), err)
		}
	}
	long := strings.TrimSuffix(strings.Repeat("*.", 63), ".") + ".z"
	name := strings.TrimSuffix(strings.Repeat("a.", 4000), ".")
	if !ValidModulePattern(long) || moduleMatch(long, name) || !moduleMatch(long, name+".z") {
		t.Error("many-star pattern")
	}
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"a.b", "a.b", true}, {"a.b", "a.b.c", false}, {"a.b.*", "a.b", true}, {"a.b.*", "a.b.c.d", true}, {"a.b.*", "a.bc", false},
		{"a.*.c", "a.x.c", true}, {"a.*.c", "a.x.y.c", true}, {"a.*.c", "a.c", false}, {"*", "anything.at.all", true}, {"a.*.c.*", "a.x.c.d", true},
	} {
		if got := moduleMatch(c.pattern, c.name); got != c.want {
			t.Errorf("%s ~ %s: %v", c.pattern, c.name, got)
		}
	}
}

// TC-1478: a path at MaxModuleDepth parts is matched against every module
// section, with work bounded by sections × path parts × pattern parts; a
// deeper path is not matched at all and the file's configuration is not
// decided (the report treats it like an unread configuration).
func TestMypyModuleDepthBound(t *testing.T) {
	stars := strings.TrimSuffix(strings.Repeat("*.", 63), ".") + ".zz"
	var modules []Module
	for range MaxEntries / 2 {
		modules = append(modules, Module{Patterns: []string{stars}, Off: []string{"misc"}})
	}
	s := Setting{Tool: Mypy, Modules: modules}
	path := func(parts int) string { return strings.Repeat("p/", parts-1) + "m.py" }
	steps := 0
	off, _, _, decided := s.mypyFor(path(MaxModuleDepth), ".", &steps)
	if !decided || len(off) != 0 {
		t.Fatalf("at the bound: decided %v off %v", decided, off)
	}
	// Each pattern is tried on each suffix; each try is at most
	// (pattern parts + 1) × (suffix parts + 1) steps.
	if bound := len(modules) * MaxModuleDepth * 65 * (MaxModuleDepth + 1); steps == 0 || steps > bound {
		t.Errorf("steps %d, bound %d", steps, bound)
	}
	steps = 0
	if _, _, _, decided := s.mypyFor(path(MaxModuleDepth+1), ".", &steps); decided || steps != 0 {
		t.Errorf("over the bound: decided %v after %d steps", decided, steps)
	}
	// A setting without module sections decides any depth.
	if _, _, _, decided := (Setting{Tool: Mypy}).MypyFor(path(MaxModuleDepth*4), "."); !decided {
		t.Error("no module sections")
	}
}

// TC-1478: a candidate file left unread that mypy would take before the
// chosen one leaves the file's mypy configuration undecided; one mypy
// would not take first does not.
func TestMypyUnreadConfigurationIsUndecided(t *testing.T) {
	rec := Record{Edition: OptionsEdition, Files: []File{
		{Path: "pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Mypy}}},
		{Path: "svc/pyproject.toml", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Mypy}}},
	}, Unread: []Unread{{Path: "mypy.ini", Reason: ReasonTooLarge}, {Path: "svc/setup.cfg", Reason: ReasonTooLarge}}}
	if _, _, ok := rec.Mypy("app/a.py"); ok {
		t.Error("an unread mypy.ini next to pyproject.toml is taken first")
	}
	if _, dir, ok := rec.Mypy("svc/a.py"); !ok || dir != "svc" {
		t.Errorf("an unread setup.cfg after pyproject.toml: %q %v", dir, ok)
	}
}

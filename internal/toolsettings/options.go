package toolsettings

import (
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// The options of an options edition record (OptionsEdition), read as data.

// typeCheckedSign is what an ESLint configuration's text shows when it
// turns on type-checked rules: type information for the parser
// (parserOptions.project or projectService, without which no type-checked
// rule runs) or a type-checked typescript-eslint preset by its flat or
// legacy name. disableTypeChecked names none of these.
var typeCheckedSign = regexp.MustCompile(`\b(?:recommended|strict|stylistic)TypeChecked(?:Only)?\b` +
	`|plugin:@typescript-eslint/(?:recommended-requiring-type-checking|(?:recommended|strict|stylistic)-type-checked(?:-only)?|all)\b` +
	`|\bprojectService\b|\bproject["']?\s*:`)

// eslintSetting is the ESLint setting of a configuration text. The text is
// searched with its comments removed; it is never run, so a shared
// configuration it imports is not seen.
func eslintSetting(b []byte, yaml, options bool) Setting {
	s := Setting{Tool: ESLint}
	if !options {
		return s
	}
	text := withoutJSComments(string(b))
	if yaml {
		text = withoutHashComments(string(b))
	}
	if typeCheckedSign.MatchString(text) {
		s.Options = []string{OptionTypeChecked}
	}
	return s
}

// withoutJSComments drops // and /* */ comments outside string literals.
func withoutJSComments(s string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			b.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
			b.WriteByte(c)
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += end + 3
			b.WriteByte(' ')
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// withoutHashComments drops YAML comments: # at a line start or after a
// blank, outside quotes.
func withoutHashComments(s string) string {
	lines := strings.Split(s, "\n")
	for n, line := range lines {
		var quote byte
		for i := 0; i < len(line); i++ {
			c := line[i]
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
				line = line[:i]
			}
		}
		lines[n] = line
	}
	return strings.Join(lines, "\n")
}

// pyrightOff reports a pyright rule key set to false or "none".
func pyrightOff(key string, off bool) bool {
	return off && strings.HasPrefix(key, "report") && ruleText.MatchString(key)
}

// pyrightOffJSON are the rules a pyrightconfig.json turns off, sorted.
func pyrightOffJSON(top map[string]json.RawMessage) []string {
	var out []string
	for k, raw := range top {
		v := string(bytes.TrimSpace(raw))
		if pyrightOff(k, v == "false" || v == `"none"`) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// mypyValues are the options one mypy section sets; nil is not set.
type mypyValues struct {
	off              []string
	checkUntypedDefs *bool
	strict           *bool
	ignoreErrors     *bool
}

// mypyReader collects mypy's global section and its per-module sections in
// file order.
type mypyReader struct {
	global  mypyValues
	modules []*mypyModule
}

type mypyModule struct {
	patterns []string
	values   mypyValues
}

// section starts a per-module section.
func (r *mypyReader) section(patterns []string) *mypyModule {
	m := &mypyModule{patterns: patterns}
	r.modules = append(r.modules, m)
	return m
}

// tomlKey reads a key of [tool.mypy] or of one [[tool.mypy.overrides]].
func (r *mypyReader) tomlKey(table, key string, v tomlValue) error {
	switch table {
	case "tool.mypy":
		if key == "overrides" && v.kind == kindArray {
			// overrides = [{ module = "x", ... }]
			for _, x := range v.list {
				if x.kind != kindTable {
					return errMalformed
				}
				m := r.section(nil)
				for k, val := range x.table {
					if err := m.tomlKey(k, val); err != nil {
						return err
					}
				}
			}
			return nil
		}
		return r.global.tomlKey(key, v)
	case "tool.mypy.overrides":
		if len(r.modules) == 0 {
			return errMalformed
		}
		return r.modules[len(r.modules)-1].tomlKey(key, v)
	}
	return nil
}

func (m *mypyModule) tomlKey(key string, v tomlValue) error {
	if key == "module" {
		switch v.kind {
		case kindString:
			m.patterns = append(m.patterns, v.text)
		case kindArray:
			list, ok := v.strings()
			if !ok {
				return errMalformed
			}
			m.patterns = append(m.patterns, list...)
		default:
			return errMalformed
		}
		return nil
	}
	return m.values.tomlKey(key, v)
}

func (mv *mypyValues) tomlKey(key string, v tomlValue) error {
	switch key {
	case "disable_error_code":
		switch v.kind {
		case kindString:
			mv.off = append(mv.off, commaList(v.text)...)
		case kindArray:
			list, ok := v.strings()
			if !ok {
				return errMalformed
			}
			mv.off = append(mv.off, list...)
		default:
			return errMalformed
		}
	case "check_untyped_defs", "strict", "ignore_errors":
		if v.kind != kindScalar || v.text != "true" && v.text != "false" {
			return errMalformed
		}
		mv.set(key, v.text == "true")
	}
	return nil
}

func (mv *mypyValues) set(key string, on bool) {
	switch key {
	case "check_untyped_defs":
		mv.checkUntypedDefs = &on
	case "strict":
		mv.strict = &on
	case "ignore_errors":
		mv.ignoreErrors = &on
	}
}

func commaList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// mypyINI reads a mypy.ini, .mypy.ini or setup.cfg: the [mypy] section and
// the [mypy-<patterns>] sections, as Python's configparser reads them
// (key = value or key: value, indented continuation lines, # and ; comment
// lines, booleans 1/yes/true/on and 0/no/false/off).
func mypyINI(b []byte) ([]Setting, error) {
	r := &mypyReader{}
	var cur *mypyValues
	type entry struct {
		key, value string
		into       *mypyValues
	}
	var entries []*entry
	var last *entry
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";"):
			continue
		case line[0] == ' ' || line[0] == '\t':
			if last != nil {
				last.value += "\n" + trimmed
			}
			continue
		case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			last, cur = nil, nil
			switch {
			case name == "mypy":
				cur = &r.global
			case strings.HasPrefix(name, "mypy-"):
				m := r.section(commaList(strings.TrimPrefix(name, "mypy-")))
				cur = &m.values
			}
			continue
		}
		last = nil
		if cur == nil {
			continue
		}
		i := strings.IndexAny(trimmed, "=:")
		if i < 0 {
			continue
		}
		last = &entry{key: strings.TrimSpace(trimmed[:i]), value: strings.TrimSpace(trimmed[i+1:]), into: cur}
		entries = append(entries, last)
	}
	for _, e := range entries {
		switch e.key {
		case "disable_error_code":
			e.into.off = append(e.into.off, commaList(strings.ReplaceAll(e.value, "\n", ","))...)
		case "check_untyped_defs", "strict", "ignore_errors":
			switch strings.ToLower(e.value) {
			case "1", "yes", "true", "on":
				e.into.set(e.key, true)
			case "0", "no", "false", "off":
				e.into.set(e.key, false)
			default:
				return nil, errMalformed
			}
		}
	}
	s, err := r.setting(true)
	if err != nil {
		return nil, err
	}
	return []Setting{s}, nil
}

// codes are the error codes of a list that a record keeps, sorted.
func codes(list []string) []string {
	var out []string
	for _, c := range list {
		if c = strings.TrimSpace(c); ruleText.MatchString(c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// setting is the mypy setting of the sections read. strict turns on
// check_untyped_defs unless the section sets it false.
func (r *mypyReader) setting(options bool) (Setting, error) {
	s := Setting{Tool: Mypy}
	if !options {
		return s, nil
	}
	g := r.global
	s.Off = codes(g.off)
	if g.checkUntypedDefs != nil && *g.checkUntypedDefs || g.checkUntypedDefs == nil && g.strict != nil && *g.strict {
		s.Options = append(s.Options, OptionCheckUntypedDefs)
	}
	if g.ignoreErrors != nil && *g.ignoreErrors {
		s.Options = append(s.Options, OptionIgnoreErrors)
	}
	for _, m := range r.modules {
		mod := Module{Off: codes(m.values.off)}
		for _, p := range m.patterns {
			if p = strings.TrimSpace(p); mypyModulePattern.MatchString(p) && !slices.Contains(mod.Patterns, p) {
				mod.Patterns = append(mod.Patterns, p)
			}
		}
		if v := m.values.checkUntypedDefs; v != nil {
			if *v {
				mod.Options = append(mod.Options, OptionCheckUntypedDefs)
			} else {
				mod.Options = append(mod.Options, OptionNoCheckUntypedDefs)
			}
		}
		if v := m.values.ignoreErrors; v != nil && *v {
			mod.Options = append(mod.Options, OptionIgnoreErrors)
		}
		slices.Sort(mod.Options)
		// A section without a pattern this record can match, or that
		// changes nothing read here, is left out.
		if len(mod.Patterns) > 0 && len(mod.Off)+len(mod.Options) > 0 {
			s.Modules = append(s.Modules, mod)
		}
	}
	return s, nil
}

// mypyConfigOrder is the order in which mypy takes the configuration files
// of one directory (measured with mypy 2.4.1: a .mypy.ini with an empty
// [mypy] section wins over pyproject.toml, pyproject.toml over setup.cfg).
var mypyConfigOrder = []string{"mypy.ini", ".mypy.ini", "pyproject.toml", "setup.cfg"}

// Mypy is the mypy setting that applies to file p and the directory of its
// configuration file: mypy reads one configuration file, the first of
// mypyConfigOrder that sets mypy up in the nearest directory at or above
// the one it runs in (it searches the parent directories, measured with
// 2.4.1). A repository runs mypy where the configuration is, so the file
// nearest to p is taken.
func (r Record) Mypy(p string) (Setting, string, bool) {
	return r.nearest(Mypy, p, mypyConfigOrder)
}

// pyrightConfigOrder: pyright takes pyrightconfig.json over the
// [tool.pyright] table of pyproject.toml in the same directory.
var pyrightConfigOrder = []string{"pyrightconfig.json", "pyproject.toml"}

// Pyright is the pyright setting that applies to file p: the nearest
// configuration file at or above it.
func (r Record) Pyright(p string) (Setting, bool) {
	s, _, ok := r.nearest(Pyright, p, pyrightConfigOrder)
	return s, ok
}

// nearest is the setting of tool in the deepest configuration file at or
// above p, the first of order in one directory, and that file's directory.
func (r Record) nearest(tool, p string, order []string) (Setting, string, bool) {
	best, bestDepth, bestRank := -1, -1, 0
	for i, f := range r.Files {
		dir := path.Dir(f.Path)
		if dir != "." && !strings.HasPrefix(p, dir+"/") {
			continue
		}
		if !slices.ContainsFunc(f.Settings, func(s Setting) bool { return s.Tool == tool }) {
			continue
		}
		depth, rank := strings.Count(f.Path, "/"), slices.Index(order, path.Base(f.Path))
		if rank < 0 {
			rank = len(order)
		}
		if depth > bestDepth || depth == bestDepth && rank < bestRank {
			best, bestDepth, bestRank = i, depth, rank
		}
	}
	if best < 0 {
		return Setting{}, "", false
	}
	for _, s := range r.Files[best].Settings {
		if s.Tool == tool {
			return s, path.Dir(r.Files[best].Path), true
		}
	}
	return Setting{}, "", false
}

// MypyFor is what a mypy setting says for the module of file p (relative to
// the repository; dir is the configuration file's directory): the error
// codes it disables there, whether it checks untyped definitions and
// whether it ignores the module's errors. A section applies when one of its
// patterns matches a module name p can have: the dotted path from dir or
// from any directory below it (mypy's name depends on where it runs and on
// the package bases). Sections apply in file order, each option set by the
// last section that sets it; disabled codes add up.
func (s Setting) MypyFor(p, dir string) (off []string, checkUntypedDefs, ignoreErrors bool) {
	off = slices.Clone(s.Off)
	checkUntypedDefs = slices.Contains(s.Options, OptionCheckUntypedDefs)
	ignoreErrors = slices.Contains(s.Options, OptionIgnoreErrors)
	names := moduleNames(p, dir)
	for _, m := range s.Modules {
		if !slices.ContainsFunc(m.Patterns, func(pat string) bool {
			return slices.ContainsFunc(names, func(n string) bool { return moduleMatch(pat, n) })
		}) {
			continue
		}
		off = append(off, m.Off...)
		switch {
		case slices.Contains(m.Options, OptionCheckUntypedDefs):
			checkUntypedDefs = true
		case slices.Contains(m.Options, OptionNoCheckUntypedDefs):
			checkUntypedDefs = false
		}
		if slices.Contains(m.Options, OptionIgnoreErrors) {
			ignoreErrors = true
		}
	}
	return off, checkUntypedDefs, ignoreErrors
}

// moduleNames are the dotted module names file p can have below dir.
func moduleNames(p, dir string) []string {
	if dir != "." {
		p = strings.TrimPrefix(p, dir+"/")
	}
	p = strings.TrimSuffix(strings.TrimSuffix(p, ".pyi"), ".py")
	parts := strings.Split(p, "/")
	if len(parts) > 1 && parts[len(parts)-1] == "__init__" {
		parts = parts[:len(parts)-1]
	}
	out := make([]string, 0, len(parts))
	for i := range parts {
		out = append(out, strings.Join(parts[i:], "."))
	}
	return out
}

// moduleMatch is mypy's module pattern match: "a.b" names a.b, "a.b.*"
// a.b and every module below it, and a * between parts any parts.
func moduleMatch(pattern, name string) bool {
	if rest, ok := strings.CutSuffix(pattern, ".*"); ok && !strings.Contains(rest, "*") {
		return name == rest || strings.HasPrefix(name, rest+".")
	}
	if !strings.Contains(pattern, "*") {
		return name == pattern
	}
	expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`) + "$"
	ok, err := regexp.MatchString(expr, name)
	return err == nil && ok
}

// MypyLeavesUntyped reports a mypy configuration that leaves the bodies of
// functions without annotations unchecked somewhere: its global section
// does not check them, or a module section turns the check off. Only then
// can a mypy result exist only because CODEYE checks them.
func (r Record) MypyLeavesUntyped() bool {
	for _, f := range r.Files {
		for _, s := range f.Settings {
			if s.Tool != Mypy {
				continue
			}
			if !slices.Contains(s.Options, OptionCheckUntypedDefs) && !slices.Contains(s.Options, OptionIgnoreErrors) ||
				slices.ContainsFunc(s.Modules, func(m Module) bool { return slices.Contains(m.Options, OptionNoCheckUntypedDefs) }) {
				return true
			}
		}
	}
	return false
}

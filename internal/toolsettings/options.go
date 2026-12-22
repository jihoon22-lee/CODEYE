package toolsettings

import (
	"bytes"
	"encoding/json"
	"errors"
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
// file order. It counts what it keeps as it reads (sections, patterns,
// codes) and stops past MaxEntries: a configuration over the bound is not
// read at all (errTooMany), never taken as complete when read in part.
type mypyReader struct {
	global  mypyValues
	modules []*mypyModule
	entries int
}

// errTooMany: the file holds more than a record keeps (MaxEntries); the
// file is unread (too_large), like a file over the size bound.
var errTooMany = errors.New("too many entries")

// count adds n kept entries and refuses the file past MaxEntries.
func (r *mypyReader) count(n int) error {
	r.entries += n
	if r.entries > MaxEntries {
		return errTooMany
	}
	return nil
}

type mypyModule struct {
	patterns []string
	values   mypyValues
}

// section starts a per-module section.
func (r *mypyReader) section(patterns []string) (*mypyModule, error) {
	if err := r.count(1 + len(patterns)); err != nil {
		return nil, err
	}
	m := &mypyModule{patterns: patterns}
	r.modules = append(r.modules, m)
	return m, nil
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
				m, err := r.section(nil)
				if err != nil {
					return err
				}
				for k, val := range x.table {
					if err := m.tomlKey(r, k, val); err != nil {
						return err
					}
				}
			}
			return nil
		}
		return r.global.tomlKey(r, key, v)
	case "tool.mypy.overrides":
		if len(r.modules) == 0 {
			return errMalformed
		}
		return r.modules[len(r.modules)-1].tomlKey(r, key, v)
	}
	return nil
}

func (m *mypyModule) tomlKey(r *mypyReader, key string, v tomlValue) error {
	if key == "module" {
		var list []string
		switch v.kind {
		case kindString:
			list = []string{v.text}
		case kindArray:
			var ok bool
			if list, ok = v.strings(); !ok {
				return errMalformed
			}
		default:
			return errMalformed
		}
		if err := r.count(len(list)); err != nil {
			return err
		}
		m.patterns = append(m.patterns, list...)
		return nil
	}
	return m.values.tomlKey(r, key, v)
}

func (mv *mypyValues) tomlKey(r *mypyReader, key string, v tomlValue) error {
	switch key {
	case "disable_error_code":
		var list []string
		switch v.kind {
		case kindString:
			list = commaList(v.text)
		case kindArray:
			var ok bool
			if list, ok = v.strings(); !ok {
				return errMalformed
			}
		default:
			return errMalformed
		}
		if err := r.count(len(list)); err != nil {
			return err
		}
		mv.off = append(mv.off, list...)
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

// mypyFile is the mypy setting of a mypy.ini, .mypy.ini or setup.cfg: the
// options read, or mypy undecided when they cannot be read.
func mypyFile(b []byte) []Setting {
	if s, err := mypyINI(b); err == nil {
		return s
	}
	return []Setting{undecided(Mypy)}
}

// undecided is the setting of a tool the file sets up but whose options
// could not be read (OptionUndecided).
func undecided(tool string) Setting {
	return Setting{Tool: tool, Options: []string{OptionUndecided}}
}

// mypyINI reads a mypy.ini, .mypy.ini or setup.cfg: the [mypy] section and
// the [mypy-<patterns>] sections, as Python's configparser reads them
// (key = value or key: value, indented continuation lines, # and ; comment
// lines, booleans 1/yes/true/on and 0/no/false/off). Only the keys read are
// kept, each line of them counted against MaxEntries as it is read.
func mypyINI(b []byte) ([]Setting, error) {
	r := &mypyReader{}
	var cur *mypyValues
	type entry struct {
		key   string
		parts []string
		into  *mypyValues
	}
	var entries []*entry
	var last *entry
	lines := 0
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";"):
			continue
		case line[0] == ' ' || line[0] == '\t':
			if last != nil {
				if lines++; lines > MaxEntries {
					return nil, errTooMany
				}
				last.parts = append(last.parts, trimmed)
			}
			continue
		case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			last, cur = nil, nil
			switch {
			case name == "mypy":
				cur = &r.global
			case strings.HasPrefix(name, "mypy-"):
				m, err := r.section(commaList(strings.TrimPrefix(name, "mypy-")))
				if err != nil {
					return nil, err
				}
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
		key := strings.TrimSpace(trimmed[:i])
		switch key {
		case "disable_error_code", "check_untyped_defs", "strict", "ignore_errors":
		default:
			continue
		}
		if lines++; lines > MaxEntries {
			return nil, errTooMany
		}
		last = &entry{key: key, parts: []string{strings.TrimSpace(trimmed[i+1:])}, into: cur}
		entries = append(entries, last)
	}
	for _, e := range entries {
		switch e.key {
		case "disable_error_code":
			list := commaList(strings.Join(e.parts, ","))
			if err := r.count(len(list)); err != nil {
				return nil, err
			}
			e.into.off = append(e.into.off, list...)
		default:
			switch strings.ToLower(strings.Join(e.parts, " ")) {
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

// codes are the error codes of a list that a record keeps, sorted and
// without repeats.
func codes(list []string) []string {
	seen := make(map[string]bool, len(list))
	var out []string
	for _, c := range list {
		if c = strings.TrimSpace(c); ruleText.MatchString(c) && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// ValidModulePattern is a mypy module pattern a record keeps: dotted names
// and * parts, at most maxValue bytes.
func ValidModulePattern(p string) bool {
	return len(p) <= maxValue && mypyModulePattern.MatchString(p)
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
		seen := make(map[string]bool, len(m.patterns))
		for _, p := range m.patterns {
			p = strings.TrimSpace(p)
			switch {
			case len(p) > maxValue || strings.Count(p, ".") >= MaxModuleDepth:
				// Past what a record keeps: the file is unread as a whole,
				// never kept without the section.
				return Setting{}, errTooMany
			case !ValidModulePattern(p):
				return Setting{}, errMalformed
			case !seen[p]:
				seen[p] = true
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
		// A section that changes nothing read here is left out.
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

// MypyAbsent reports a repository that does not set mypy up: no file of the
// record holds a mypy setting and none that could hold one was left unread.
func (r Record) MypyAbsent() bool {
	return len(r.Files)+len(r.Unread) < MaxFiles &&
		!slices.ContainsFunc(r.Files, func(f File) bool {
			return slices.ContainsFunc(f.Settings, func(s Setting) bool { return s.Tool == Mypy })
		}) &&
		!slices.ContainsFunc(r.Unread, func(u Unread) bool { return slices.Contains(mypyConfigOrder, path.Base(u.Path)) })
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
	// A candidate file left unread that the tool would take before the
	// chosen one (nearer, or first in the same directory) leaves the
	// configuration undecided: it is not replaced by a file the tool would
	// not read.
	for _, u := range r.Unread {
		dir := path.Dir(u.Path)
		rank := slices.Index(order, path.Base(u.Path))
		if rank < 0 || dir != "." && !strings.HasPrefix(p, dir+"/") {
			continue
		}
		if depth := strings.Count(u.Path, "/"); depth > bestDepth || depth == bestDepth && rank < bestRank {
			return Setting{}, "", false
		}
	}
	for _, s := range r.Files[best].Settings {
		if s.Tool == tool {
			// A file whose options could not be read is taken like an
			// unread one: undecided, and no farther file replaces it.
			if slices.Contains(s.Options, OptionUndecided) {
				return Setting{}, "", false
			}
			return s, path.Dir(r.Files[best].Path), true
		}
	}
	return Setting{}, "", false
}

// MaxModuleDepth bounds the parts of a module name the record matches mypy
// module sections against. A Python package is far shallower; a deeper
// path (repository data) is not matched at all and its configuration
// cannot be decided (MypyFor).
const MaxModuleDepth = 64

// MypyFor is what a mypy setting says for the module of file p (relative to
// the repository; dir is the configuration file's directory): the error
// codes it disables there, whether it checks untyped definitions and
// whether it ignores the module's errors. A section applies when one of its
// patterns matches a module name p can have: the dotted path from dir or
// from any directory below it (mypy's name depends on where it runs and on
// the package bases). Sections apply in file order, each option set by the
// last section that sets it; disabled codes add up. decided is false for a
// file deeper than MaxModuleDepth parts when the setting has module
// sections: they are not matched, and the caller treats the file like one
// whose configuration could not be read.
func (s Setting) MypyFor(p, dir string) (off []string, checkUntypedDefs, ignoreErrors, decided bool) {
	return s.mypyFor(p, dir, nil)
}

// mypyFor is MypyFor counting matching steps in steps (when not nil).
func (s Setting) mypyFor(p, dir string, steps *int) (off []string, checkUntypedDefs, ignoreErrors, decided bool) {
	off = slices.Clone(s.Off)
	checkUntypedDefs = slices.Contains(s.Options, OptionCheckUntypedDefs)
	ignoreErrors = slices.Contains(s.Options, OptionIgnoreErrors)
	if len(s.Modules) == 0 {
		return off, checkUntypedDefs, ignoreErrors, true
	}
	parts := moduleParts(p, dir)
	if len(parts) > MaxModuleDepth {
		return nil, false, false, false
	}
	for _, m := range s.Modules {
		if !slices.ContainsFunc(m.Patterns, func(pat string) bool {
			pp := strings.Split(pat, ".")
			// Every suffix of the path is a name the module can have.
			for i := range parts {
				if matchParts(pp, parts[i:], steps) {
					return true
				}
			}
			return false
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
	return off, checkUntypedDefs, ignoreErrors, true
}

// moduleParts are the parts of the dotted module name of file p below dir
// (package __init__ dropped), split once.
func moduleParts(p, dir string) []string {
	if dir != "." {
		p = strings.TrimPrefix(p, dir+"/")
	}
	p = strings.TrimSuffix(strings.TrimSuffix(p, ".pyi"), ".py")
	parts := strings.Split(p, "/")
	if len(parts) > 1 && parts[len(parts)-1] == "__init__" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// moduleMatch is matchParts on dotted text.
func moduleMatch(pattern, name string) bool {
	return matchParts(strings.Split(pattern, "."), strings.Split(name, "."), nil)
}

// matchParts is mypy's module pattern match on dotted parts: "a.b" names
// a.b, a trailing ".*" names the module and every module below it, and a *
// part between others one or more parts ("a.*.c" names a.x.c and a.x.y.c).
// It compares parts without regular expressions; a * part keeps one
// backtrack point, so the work is bounded by the product of the two part
// counts (both bounded by the record).
func matchParts(pat, parts []string, steps *int) bool {
	count := func() {
		if steps != nil {
			*steps++
		}
	}
	count()
	trailing := len(pat) > 1 && pat[len(pat)-1] == "*"
	if trailing {
		pat = pat[:len(pat)-1]
	}
	pi, ni := 0, 0
	star, starEnd := -1, 0
	for ni < len(parts) {
		count()
		switch {
		case pi < len(pat) && pat[pi] == "*":
			star, starEnd = pi, ni+1
			pi, ni = pi+1, ni+1
		case pi < len(pat) && pat[pi] == parts[ni]:
			pi, ni = pi+1, ni+1
		case pi == len(pat) && trailing:
			// The rest is below the matched module.
			return true
		case star >= 0:
			starEnd++
			pi, ni = star+1, starEnd
		default:
			return false
		}
	}
	return pi == len(pat)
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

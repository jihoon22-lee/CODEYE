package toolsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/jsonc"
)

var errMalformed = errors.New("malformed")

// parse reads one configuration file for a record without options. kind
// is kindOf's name; the result is sorted by tool and holds only the tools
// the file sets up.
func parse(kind string, b []byte) ([]Setting, error) {
	return parseFile(kind, kind, b, false)
}

// parseFile reads one configuration file named base; with options it also
// reads the options of an options edition record (OptionsEdition).
func parseFile(kind, base string, b []byte, options bool) ([]Setting, error) {
	switch kind {
	case "pyproject.toml":
		return pyproject(b, options)
	case "ruff.toml", ".ruff.toml":
		return ruffFile(b)
	case "setup.cfg":
		if !iniHasSection(b, func(s string) bool { return s == "mypy" || strings.HasPrefix(s, "mypy-") }) {
			return nil, nil
		}
		if options {
			return mypyFile(b), nil
		}
		return []Setting{{Tool: Mypy}}, nil
	case "mypy.ini", ".mypy.ini":
		if options {
			return mypyFile(b), nil
		}
		return []Setting{{Tool: Mypy}}, nil
	case "pyrightconfig.json":
		if options {
			// pyright reads its configuration as JSON with comments and
			// trailing commas. What cannot be read leaves pyright
			// undecided, never absent.
			var top map[string]json.RawMessage
			if json.Unmarshal(jsonc.StripJSONC(b), &top) != nil {
				return []Setting{undecided(Pyright)}, nil
			}
			return []Setting{{Tool: Pyright, Off: pyrightOffJSON(top)}}, nil
		}
		return []Setting{{Tool: Pyright}}, nil
	case "package.json":
		var top map[string]json.RawMessage
		if json.Unmarshal(b, &top) != nil {
			return nil, errMalformed
		}
		if cfg, ok := top["eslintConfig"]; ok {
			return []Setting{eslintSetting(cfg, false, options)}, nil
		}
		return nil, nil
	case ".eslintrc":
		// .eslintrc without an extension is JSON or YAML.
		ext := path.Ext(base)
		yaml := ext == ".yml" || ext == ".yaml" || base == ".eslintrc" && !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{"))
		return []Setting{eslintSetting(b, yaml, options)}, nil
	case ".golangci":
		return []Setting{{Tool: Golangci}}, nil
	case "Cargo.toml":
		return cargo(b)
	case ".gitleaks.toml":
		return gitleaksConfig(b)
	case ".gitleaksignore":
		return gitleaksIgnore(b)
	case ".bandit":
		return []Setting{{Tool: Bandit}}, nil
	case "ci":
		// A hook or CI file that names bandit runs it; the file is text,
		// read for the word only.
		if banditWord.Match(b) {
			return []Setting{{Tool: Bandit}}, nil
		}
		return nil, nil
	}
	return nil, nil
}

var banditWord = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])bandit([^A-Za-z0-9_-]|$)`)

func pyproject(b []byte, options bool) ([]Setting, error) {
	ruff := Setting{Tool: Ruff}
	seen := map[string]bool{}
	mypy := &mypyReader{}
	// mypyErr: mypy's options could not be read (a value of the wrong
	// kind, a pattern or count past the bounds). Only mypy is then
	// undecided; the file's other tools keep their settings.
	var mypyErr error
	pyright := Setting{Tool: Pyright}
	err := tomlEach(b, func(table string, _ bool, key string, v tomlValue) error {
		switch {
		case table == "tool.mypy" || strings.HasPrefix(table, "tool.mypy."):
			seen[Mypy] = true
			if options && mypyErr == nil {
				mypyErr = mypy.tomlKey(table, key, v)
			}
		case table == "tool.pyright" || strings.HasPrefix(table, "tool.pyright."):
			seen[Pyright] = true
			if options && table == "tool.pyright" && pyrightOff(key, v.kind == kindString && v.text == "none" || v.kind == kindScalar && v.text == "false") {
				pyright.Off = append(pyright.Off, key)
			}
		case table == "tool.bandit" || strings.HasPrefix(table, "tool.bandit."):
			seen[Bandit] = true
		case table == "tool.ruff" || table == "tool.ruff.lint":
			seen[Ruff] = true
			return ruffKey(&ruff, key, v)
		case strings.HasPrefix(table, "tool.ruff."):
			seen[Ruff] = true
		}
		return nil
	}, func(table string) {
		for _, t := range []string{"tool.bandit", "tool.mypy", "tool.pyright", "tool.ruff"} {
			if table == t || strings.HasPrefix(table, t+".") {
				seen[strings.TrimPrefix(t, "tool.")] = true
			}
		}
		if options && table == "tool.mypy.overrides" && mypyErr == nil {
			_, mypyErr = mypy.section(nil)
		}
	})
	if err != nil {
		return nil, err
	}
	var out []Setting
	if seen[Bandit] {
		out = append(out, Setting{Tool: Bandit})
	}
	if seen[Mypy] {
		s, err := mypy.setting(options)
		if mypyErr != nil || err != nil {
			s = undecided(Mypy)
		}
		out = append(out, s)
	}
	if seen[Pyright] {
		out = append(out, pyright.sorted())
	}
	if seen[Ruff] {
		out = append(out, ruff.sorted())
	}
	return out, nil
}

func ruffFile(b []byte) ([]Setting, error) {
	ruff := Setting{Tool: Ruff}
	err := tomlEach(b, func(table string, _ bool, key string, v tomlValue) error {
		if table == "" || table == "lint" {
			return ruffKey(&ruff, key, v)
		}
		return nil
	}, nil)
	if err != nil {
		return nil, err
	}
	return []Setting{ruff.sorted()}, nil
}

// ruffKey reads ruff's rule selection keys; the other keys are not read.
func ruffKey(s *Setting, key string, v tomlValue) error {
	switch key {
	case "select", "extend-select", "ignore", "extend-ignore":
	default:
		return nil
	}
	list, ok := v.strings()
	if !ok {
		return errMalformed
	}
	switch key {
	case "select":
		s.Replaces = true
		s.On = append(s.On, list...)
	case "extend-select":
		s.On = append(s.On, list...)
	default:
		s.Off = append(s.Off, list...)
	}
	return nil
}

// cargo reads [lints.clippy] and [workspace.lints.clippy]: a lint at warn,
// deny or forbid is on, at allow off. Groups (clippy::pedantic) are kept as
// named.
func cargo(b []byte) ([]Setting, error) {
	s := Setting{Tool: Clippy}
	found := false
	err := tomlEach(b, func(table string, _ bool, key string, v tomlValue) error {
		if table != "lints.clippy" && table != "workspace.lints.clippy" {
			return nil
		}
		found = true
		level := v.text
		if v.kind == kindTable {
			level = v.table["level"].text
		} else if v.kind != kindString {
			return errMalformed
		}
		lint := "clippy::" + strings.ReplaceAll(strings.Trim(key, `"'`), "-", "_")
		switch level {
		case "warn", "deny", "forbid":
			s.On = append(s.On, lint)
		case "allow":
			s.Off = append(s.Off, lint)
		}
		return nil
	}, func(table string) {
		if table == "lints.clippy" || table == "workspace.lints.clippy" {
			found = true
		}
	})
	if err != nil || !found {
		return nil, err
	}
	return []Setting{s.sorted()}, nil
}

// gitleaksConfig reads the allowlists of a gitleaks configuration: the
// [allowlist] table and the [[allowlists]] array. An entry counts when it
// names paths and needs no value to match as well (condition OR, the
// default, or no value patterns).
func gitleaksConfig(b []byte) ([]Setting, error) {
	type entry struct {
		paths, rules         []string
		values, conditionAnd bool
	}
	var entries []*entry
	var cur *entry
	err := tomlEach(b, func(table string, array bool, key string, v tomlValue) error {
		if table != "allowlist" && table != "allowlists" {
			return nil
		}
		if cur == nil {
			return errMalformed
		}
		switch key {
		case "paths":
			list, ok := v.strings()
			if !ok {
				return errMalformed
			}
			cur.paths = append(cur.paths, list...)
		case "targetRules":
			list, ok := v.strings()
			if !ok {
				return errMalformed
			}
			cur.rules = append(cur.rules, list...)
		case "regexes", "stopwords":
			if list, ok := v.strings(); !ok || len(list) > 0 {
				cur.values = true
			}
		case "condition":
			cur.conditionAnd = strings.EqualFold(v.text, "and")
		}
		return nil
	}, func(table string) {
		cur = nil
		if table == "allowlist" || table == "allowlists" {
			cur = &entry{}
			entries = append(entries, cur)
		}
	})
	if err != nil {
		return nil, err
	}
	s := Setting{Tool: Gitleaks}
	for _, e := range entries {
		if len(e.paths) == 0 || (e.values && e.conditionAnd) {
			continue
		}
		for _, p := range e.paths {
			if _, err := regexp.Compile(p); err != nil || !safeValue(p) {
				return nil, errMalformed
			}
		}
		rules := slices.Clone(e.rules)
		slices.Sort(rules)
		s.Allow = append(s.Allow, Allow{Paths: e.paths, Rules: slices.Compact(rules)})
	}
	if len(s.Allow) == 0 {
		return nil, nil
	}
	return []Setting{s}, nil
}

// gitleaksIgnore reads a .gitleaksignore: one fingerprint per line,
// [commit:]path:rule:line. Comments and blank lines are skipped.
func gitleaksIgnore(b []byte) ([]Setting, error) {
	var out []string
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 3 {
			continue
		}
		mid := parts[:len(parts)-2]
		if len(mid) > 1 && hexCommit.MatchString(mid[0]) {
			mid = mid[1:]
		}
		entry := strings.Join(mid, ":") + ":" + parts[len(parts)-2] + ":" + parts[len(parts)-1]
		if ignoreEntry(entry) {
			out = append(out, entry)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	slices.Sort(out)
	return []Setting{{Tool: Gitleaks, Ignored: slices.Compact(out)}}, nil
}

var hexCommit = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func (s Setting) sorted() Setting {
	for _, l := range []*[]string{&s.On, &s.Off} {
		slices.Sort(*l)
		*l = slices.Compact(*l)
		if len(*l) == 0 {
			*l = nil
		}
	}
	return s
}

// iniHasSection reports a [section] header the predicate accepts.
func iniHasSection(b []byte, ok func(string) bool) bool {
	for _, raw := range bytes.Split(b, []byte("\n")) {
		line := strings.TrimSpace(string(raw))
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && ok(strings.TrimSpace(line[1:len(line)-1])) {
			return true
		}
	}
	return false
}

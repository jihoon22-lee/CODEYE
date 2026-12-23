package stages

import (
	"path"
	"regexp"
	"strings"
)

// importForms are the lines by which a file names another one it uses.
var importForms = map[string]*regexp.Regexp{
	"go":     regexp.MustCompile(`^\s*(?:import\s+)?(?:[\w.]+\s+)?"([\w./~+-]+)"\s*(?://.*)?$`),
	"python": regexp.MustCompile(`^\s*(?:from\s+(\.*[\w.]*)\s+import\s+([\w\s,.*(]+)|import\s+([\w\s,.]+))`),
	"script": regexp.MustCompile(`(?:\bfrom|\bimport|\brequire)\s*\(?\s*['"]([^'"]+)['"]`),
	"java":   regexp.MustCompile(`^\s*import\s+(?:static\s+)?([\w.]+?)(\.\*)?\s*;?\s*$`),
	"c":      regexp.MustCompile(`^\s*#\s*include\s+"([^"]+)"`),
	"rust":   regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:use\s+((?:crate|self|super)(?:::\w+)+)|mod\s+(\w+)\s*;)`),
}

// importForm is the kind of import lines a file has, "" for none that is
// read.
func importForm(file string) string {
	switch ext := strings.ToLower(path.Ext(file)); ext {
	case ".java", ".kt":
		return "java"
	case ".cs":
		return ""
	default:
		if form := languageForms[ext]; form != "brace" {
			return form
		}
		return "c"
	}
}

// moduleOf is the name a file is imported by: its path without the extension
// of a language, and the folder for a file that stands for it.
func moduleOf(file string) string {
	if languageForms[strings.ToLower(path.Ext(file))] == "" {
		return file
	}
	name := strings.TrimSuffix(file, path.Ext(file))
	if base := path.Base(name); base == "index" || base == "__init__" || base == "mod" {
		return path.Dir(name)
	}
	return name
}

// imports finds the files that use one of a set of files, from their import
// lines. It reads names, not types: a name two files end in counts for both.
type imports struct {
	// modules are the names of the set's files, tails every ending of them,
	// and folders every ending of the folders they stand in.
	modules, tails, folders map[string]bool
	// packages are the folders whose Go package or Java package holds one of
	// them: its other files use them without an import.
	packages map[string]bool
	// graph are the folders a Go package imports, by its own folder.
	graph map[string][]string
}

func newImports(files []string, graph map[string][]string) *imports {
	x := &imports{modules: map[string]bool{}, tails: map[string]bool{}, folders: map[string]bool{}, packages: map[string]bool{}, graph: graph}
	endings := func(of string, to map[string]bool) {
		for {
			to[of] = true
			_, rest, more := strings.Cut(of, "/")
			if !more {
				return
			}
			of = rest
		}
	}
	for _, f := range files {
		x.modules[moduleOf(f)] = true
		endings(moduleOf(f), x.tails)
		dir := path.Dir(f)
		endings(dir, x.folders)
		if form := importForm(f); form == "go" || form == "java" {
			x.packages[dir+"\x00"+form] = true
		}
	}
	return x
}

// use reports whether file, with these lines, uses one of the set.
func (x *imports) use(file string, lines []string) bool {
	form := importForm(file)
	if form == "" {
		return false
	}
	dir := path.Dir(file)
	if x.packages[dir+"\x00"+form] {
		return true
	}
	if form == "go" {
		for _, to := range x.graph[dir] {
			if x.packages[to+"\x00go"] {
				return true
			}
		}
	}
	for _, line := range lines {
		if m := importForms[form].FindStringSubmatch(line); m != nil && x.named(form, file, dir, m[1:]) {
			return true
		}
	}
	return false
}

// named reports whether one import line names a file of the set.
func (x *imports) named(form, file, dir string, m []string) bool {
	module := func(p string) string { return strings.TrimSuffix(moduleOf(path.Clean(p)), "/index") }
	at := func(p string) bool { return x.modules[module(p)] }
	switch form {
	case "go":
		for p := m[0]; ; {
			if x.packages[p+"\x00go"] {
				return true
			}
			_, rest, more := strings.Cut(p, "/")
			if !more {
				return false
			}
			p = rest
		}
	case "script":
		spec := m[0]
		if strings.HasPrefix(spec, ".") {
			return at(path.Join(dir, spec))
		}
		for _, alias := range []string{"@/", "~/", "#/", "src/"} {
			if rest, ok := strings.CutPrefix(spec, alias); ok {
				return x.tails[module(rest)]
			}
		}
		return at(spec)
	case "c":
		return at(path.Join(dir, m[0])) || x.tails[moduleOf(m[0])]
	case "java":
		p := strings.ReplaceAll(m[0], ".", "/")
		if m[1] != "" {
			return x.folders[p] || x.tails[p]
		}
		return x.tails[p] || strings.Contains(p, "/") && strings.Contains(path.Dir(p), "/") && x.tails[path.Dir(p)]
	case "rust":
		if m[1] != "" {
			own := strings.TrimSuffix(file, path.Ext(file))
			return at(path.Join(dir, m[1])) || at(path.Join(own, m[1]))
		}
		segments := strings.Split(m[0], "::")
		for len(segments) > 0 && (segments[0] == "crate" || segments[0] == "self" || segments[0] == "super") {
			segments = segments[1:]
		}
		for n := len(segments); n > 0; n-- {
			if x.tails[strings.Join(segments[:n], "/")] {
				return true
			}
		}
		return false
	}
	return x.python(dir, m)
}

func (x *imports) python(dir string, m []string) bool {
	names := func(list string) []string {
		var out []string
		for _, n := range strings.Split(list, ",") {
			if n, _, _ = strings.Cut(strings.TrimSpace(n), " "); n != "" && n != "*" {
				out = append(out, n)
			}
		}
		return out
	}
	module := func(dotted string) bool {
		p := strings.ReplaceAll(dotted, ".", "/")
		if strings.Contains(p, "/") {
			return x.tails[p]
		}
		return x.modules[p] || x.modules[path.Join(dir, p)]
	}
	if m[2] != "" {
		for _, n := range names(m[2]) {
			if module(n) {
				return true
			}
		}
		return false
	}
	from := strings.TrimLeft(m[0], ".")
	up := len(m[0]) - len(from)
	if up == 0 {
		if module(from) {
			return true
		}
		for _, n := range names(m[1]) {
			if module(from + "." + n) {
				return true
			}
		}
		return false
	}
	base := dir
	for range up - 1 {
		base = path.Dir(base)
	}
	base = path.Join(base, strings.ReplaceAll(from, ".", "/"))
	if x.modules[base] {
		return true
	}
	for _, n := range names(m[1]) {
		if x.modules[path.Join(base, n)] {
			return true
		}
	}
	return false
}

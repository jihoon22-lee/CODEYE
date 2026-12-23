package python

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// mypyModule is the module name mypy gives one given file and the base
// directory its name is relative to (module-relative, "." is the module
// directory).
type mypyModule struct {
	Name string
	Base string
}

// mypyModuleOf mirrors SourceFinder.crawl_up of mypy 2.4 under the pack's
// flags (docs/analyzers/python.md#mypy-같은-이름-모듈): namespace packages on,
// --explicit-package-bases with the module directory (the working
// directory) and, in a src layout, src (MYPYPATH) as the only bases. From the
// file's directory upwards, a base ends the name; a directory with
// __init__.py or __init__.pyi joins it (mypy stops with "is not a valid
// Python package name" when its name is not an identifier); a directory
// without one joins only if a directory above it is a base or a package, and
// a name that is not an identifier ends the walk there. A "-stubs" suffix is
// dropped from a directory name. rel is module-relative; hasInit tells
// whether a module-relative directory holds an __init__ file.
func mypyModuleOf(rel string, src bool, hasInit func(dir string) bool) mypyModule {
	isBase := func(dir string) bool { return dir == "." || src && dir == "src" }
	type up struct {
		name, base string
		ok         bool
	}
	var helper func(dir string) up
	crawlDir := func(dir string) (string, string) {
		if r := helper(dir); r.ok {
			return r.name, r.base
		}
		return "", dir
	}
	helper = func(dir string) up {
		if isBase(dir) {
			return up{"", dir, true}
		}
		parent, name := path.Dir(dir), strings.TrimSuffix(path.Base(dir), "-stubs")
		if hasInit(dir) {
			// An __init__ in a directory whose name is not an identifier
			// stops mypy before checking; the name is then never used.
			mod, base := crawlDir(parent)
			return up{joinModule(mod, name), base, true}
		}
		if name == "" || !pyIdentifier(name) {
			return up{}
		}
		r := helper(parent)
		if !r.ok {
			return up{}
		}
		return up{joinModule(r.name, name), r.base, true}
	}
	dir, file := path.Dir(rel), path.Base(rel)
	stem := strings.TrimSuffix(strings.TrimSuffix(file, ".pyi"), ".py")
	mod, base := crawlDir(dir)
	if stem == "__init__" {
		return mypyModule{mod, base}
	}
	return mypyModule{joinModule(mod, stem), base}
}

func joinModule(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

// pyIdentifier approximates Python's str.isidentifier: exact for ASCII
// names; for other names it uses the Unicode categories of XID_Start and
// XID_Continue without their NFKC closure. A name it judges differently from
// mypy gives a wrong module name; the duplicate fallback covers that
// (mypyDuplicate).
func pyIdentifier(s string) bool {
	for i, r := range s {
		switch {
		case r == '_', unicode.IsLetter(r), unicode.Is(unicode.Nl, r), unicode.Is(unicode.Other_ID_Start, r):
		case i > 0 && (unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Nd, r) ||
			unicode.Is(unicode.Pc, r) || unicode.Is(unicode.Other_ID_Continue, r)):
		default:
			return false
		}
	}
	return s != ""
}

// mypyModules are the module names of the given files (snapshot paths of
// the module at moduleDir); files are the snapshot's included files, the
// files on disk in the attempt workspace.
func mypyModules(given []string, moduleDir string, src bool, files map[string]source.Entry) map[string]mypyModule {
	hasInit := func(dir string) bool {
		for _, n := range []string{"__init__.py", "__init__.pyi"} {
			if _, ok := files[path.Join(moduleDir, dir, n)]; ok {
				return true
			}
		}
		return false
	}
	out := make(map[string]mypyModule, len(given))
	for _, f := range given {
		out[f] = mypyModuleOf(pack.RelTo(f, moduleDir), src, hasInit)
	}
	return out
}

// MypyMaxGroups bounds the mypy runs of one scope with same-named modules.
// A run of a small group takes under a second with the shared cache
// (measured with 2.4.1); 16 runs cover numbered example directories that
// each hold a main.py while the task's one time limit bounds them all.
const MypyMaxGroups = 16

// mypyPartition splits the given files (sorted) into groups in which no
// two files share a module name, so mypy does not stop with "Duplicate
// module named". Files with the same base directory stay together: Python
// puts a script's own directory first on its path, so an import in it
// means the same-named module of that directory, and mypy resolves an import
// to the given file of that name in the same run (measured). The units are
// the files of one base directory (the module directory first, then the
// others in path order); a unit that holds a name twice (a directory and its
// -stubs twin) is cut into the first occurrences, the second ones and so on.
// Each unit goes into the first group that holds none of its names, or a new
// group while there are fewer than limit; a unit that fits nowhere is left
// out (left, sorted). Groups keep the path order. The result is
// deterministic; it can use more groups than the fewest possible when
// units overlap in different names.
func mypyPartition(given []string, mods map[string]mypyModule, limit int) (groups [][]string, left []string) {
	byBase := map[string][]string{}
	for _, f := range given {
		b := mods[f].Base
		byBase[b] = append(byBase[b], f)
	}
	bases := make([]string, 0, len(byBase))
	for b := range byBase {
		bases = append(bases, b)
	}
	slices.SortFunc(bases, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == ".":
			return -1
		case b == ".":
			return 1
		}
		return strings.Compare(a, b)
	})
	var units [][]string
	for _, b := range bases {
		var subs [][]string
		seen := map[string]int{}
		for _, f := range byBase[b] {
			k := seen[mods[f].Name]
			seen[mods[f].Name]++
			if k == len(subs) {
				subs = append(subs, nil)
			}
			subs[k] = append(subs[k], f)
		}
		units = append(units, subs...)
	}
	var names []map[string]bool
	for _, u := range units {
		placed := false
		for gi := range groups {
			if !slices.ContainsFunc(u, func(f string) bool { return names[gi][mods[f].Name] }) {
				groups[gi] = append(groups[gi], u...)
				for _, f := range u {
					names[gi][mods[f].Name] = true
				}
				placed = true
				break
			}
		}
		if placed {
			continue
		}
		if len(groups) >= limit {
			left = append(left, u...)
			continue
		}
		set := map[string]bool{}
		for _, f := range u {
			set[mods[f].Name] = true
		}
		groups, names = append(groups, append([]string{}, u...)), append(names, set)
	}
	if len(groups) == 0 {
		groups = [][]string{{}}
	}
	for _, g := range groups {
		slices.Sort(g)
	}
	slices.Sort(left)
	return groups, left
}

// MypyMaxDuplicateDrops bounds the reruns that leave out a file mypy still
// reported as a duplicate module after the partition (a layout the mirror
// names differently from mypy).
const MypyMaxDuplicateDrops = 4

// mypyDuplicatePattern is mypy 2.4's message for two given files with one
// module name (build.load_graph): the record's file is the later of the two
// in the file list, the message names the earlier.
var mypyDuplicatePattern = regexp.MustCompile(`^Duplicate module named "[^"]+" \(also at "(.+)"\)$`)

// mypyDuplicate reads a run that stopped at a duplicate module (exit 2):
// exactly one record, without a position and without a code, of the
// measured message, whose two files are both in the run's list. It returns
// the record's file (the later one), the file to leave out.
func mypyDuplicate(stdout []byte, list []string, moduleDir string, roots []string) (string, bool) {
	ls := parseJSONLines(stdout)
	if len(ls.Values) != 1 || ls.UnparsedBytes > 0 || ls.DecodeError != "" {
		return "", false
	}
	var rec mypyRecord
	if decodeStrict(ls.Values[0].Raw, &rec) != nil || rec.File == nil || rec.Line == nil || *rec.Line >= 1 || rec.Code != nil ||
		rec.Severity == nil || *rec.Severity != "error" || rec.Message == nil {
		return "", false
	}
	m := mypyDuplicatePattern.FindStringSubmatch(*rec.Message)
	if m == nil {
		return "", false
	}
	later, ok1 := govet.StripWorkspace(*rec.File, moduleDir, roots, true)
	earlier, ok2 := govet.StripWorkspace(m[1], moduleDir, roots, true)
	if !ok1 || !ok2 || later == earlier || !slices.Contains(list, later) || !slices.Contains(list, earlier) {
		return "", false
	}
	return later, true
}

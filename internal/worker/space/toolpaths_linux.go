package space

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// systemTrees are shown whole in every space, read-only. The root's own
// /bin, /sbin and /lib* follow as the links or directories they are.
var systemTrees = []string{"/usr", "/nix/store"}

// systemPath are the directories of the system in a space's PATH, behind the
// tools'.
var systemPath = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}

var systemLinks = []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"}

// developerTools are the programs FindTools looks for: the build and run
// tools of the languages an analysis meets, and the services an app may
// need beside it.
var developerTools = []string{
	"python3", "python", "pip3", "pip", "uv", "uvx", "poetry", "pipenv", "pdm", "hatch",
	"node", "npm", "npx", "pnpm", "yarn", "bun", "deno",
	"go", "gofmt", "cargo", "rustc",
	"java", "javac", "mvn", "gradle", "kotlinc",
	"gcc", "g++", "cc", "c++", "clang", "clang++", "make", "cmake", "ninja", "meson", "pkg-config",
	"git", "jq", "curl", "sqlite3", "ruby", "php",
	"redis-server", "mysqld", "mariadbd", "mongod", "memcached",
}

// FindTools looks for the usual build and run tools in the directories of
// pathList (a PATH value) for Config.Tools. A rustup proxy is left out: it
// needs the account's rustup home, so the caller names the toolchain's own
// cargo.
func FindTools(pathList string) []string {
	var out []string
	for _, name := range developerTools {
		for _, dir := range filepath.SplitList(pathList) {
			if !filepath.IsAbs(dir) {
				continue
			}
			p := filepath.Join(dir, name)
			real, ok := executableFile(p)
			if !ok || filepath.Base(real) == "rustup" {
				continue
			}
			out = append(out, p)
			break
		}
	}
	return out
}

// executableFile resolves p to a regular file the account may run.
func executableFile(p string) (string, bool) {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return "", false
	}
	return real, true
}

// toolView is what a space shows for the node's tools.
type toolView struct {
	// Shown are files and directories visible at their own path.
	Shown []string
	// Path are the directories that go in front of the system's in PATH.
	Path []string
	// Links are names for tools PATH would not give or give wrong: name to
	// file.
	Links map[string]string
	// Roots are the install directories by tool name.
	Roots map[string]string
}

// sight decides which of the node's own paths a space may show. Everything
// shown beside the system goes through allows.
type sight struct {
	home string
	// hidden are the resolved paths that stay out of sight.
	hidden []string
	// shared are directories of the service account that are never shown
	// whole. What lies below one may be.
	shared []string
}

// accountDirs are the names of the directories in a home that many programs
// write to. None is shown whole, in whichever home it lies.
var accountDirs = []string{".local", ".config", ".cache", ".cargo", ".rustup", ".ssh", ".gnupg"}

func newSight(home string, hidden []string) sight {
	s := sight{}
	if home != "" {
		s.home = resolved(home)
		// Each on its own: any of them may be a link to another disk.
		for _, d := range append([]string{"", ".local/share", ".local/state", ".local/lib", ".local/opt", ".local/bin", "go"}, accountDirs...) {
			s.shared = append(s.shared, resolved(filepath.Join(home, d)))
		}
	}
	for _, h := range hidden {
		if h != "" {
			s.hidden = append(s.hidden, resolved(h))
		}
	}
	return s
}

// privateDir is the name of the directories that hold keys.
const privateDir = "private"

// allows reports whether the resolved path p may be shown: not a path at or
// below a hidden one, not a directory that holds one, not one named
// private, and not a directory that is no one program's installation.
func (s sight) allows(p string) bool {
	if s.holdsHidden(p) || slices.ContainsFunc(s.hidden, func(h string) bool { return below(p, h) }) {
		return false
	}
	if b := filepath.Base(p); (b == privateDir || slices.Contains(accountDirs, b)) && isDir(p) {
		return false
	}
	return !isDir(p) || !slices.ContainsFunc(s.shared, func(d string) bool { return below(d, p) }) && !sharedDir(p, s.home)
}

func (s sight) holdsHidden(dir string) bool {
	return slices.ContainsFunc(s.hidden, func(h string) bool { return below(h, dir) })
}

// resolved follows the links of p as far as p exists: a path that is made
// later is known by where it will be.
func resolved(p string) string {
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	if d := filepath.Dir(p); d != p {
		return filepath.Join(resolved(d), filepath.Base(p))
	}
	return p
}

// viewTools decides what of the node a tool needs. A tool below a system
// tree is already there. Any other shows its install directory (the one
// above bin) where sight allows it, else the tool's own file, else nothing.
// Of two tools of one name the first counts.
func viewTools(tools []string, sight sight) toolView {
	v := toolView{Links: map[string]string{}, Roots: map[string]string{}}
	show := func(p string) bool {
		if !sight.allows(p) {
			return false
		}
		for _, s := range v.Shown {
			if below(p, s) {
				return true
			}
		}
		v.Shown = slices.DeleteFunc(v.Shown, func(s string) bool { return below(s, p) })
		v.Shown = append(v.Shown, p)
		return true
	}
	addPath := func(dir string) {
		if !slices.Contains(v.Path, dir) && !slices.Contains(systemPath, dir) {
			v.Path = append(v.Path, dir)
		}
	}
	chosen := map[string]string{}
	choose := func(name, file string) {
		if chosen[name] == "" {
			chosen[name] = file
		}
	}
	add := func(tool string) {
		if !filepath.IsAbs(tool) {
			return
		}
		tool = filepath.Clean(tool)
		real, err := filepath.EvalSymlinks(tool)
		if err != nil {
			return
		}
		name := filepath.Base(tool)
		if isDir(real) {
			if !inSystem(real) && !show(real) {
				return
			}
			if bin := filepath.Join(real, "bin"); isDir(bin) {
				addPath(bin)
			} else {
				addPath(real)
			}
			return
		}
		if inSystem(real) {
			if d := filepath.Dir(tool); inSystem(d) {
				addPath(d)
			}
			choose(name, real)
			return
		}
		root := installDir(real)
		if !show(root) {
			if show(real) {
				choose(name, real)
			}
			return
		}
		if v.Roots[name] == "" {
			v.Roots[name] = root
		}
		if base := pythonHome(root); base != "" && !inSystem(base) && !show(installDir(base)) {
			// A virtual environment runs the Python it was made from.
			show(base)
		}
		if bin := filepath.Join(root, "bin"); filepath.Dir(tool) == bin || executableIn(bin, name) {
			addPath(bin)
		}
		choose(name, real)
	}
	for _, t := range tools {
		add(t)
	}
	for name, file := range chosen {
		if firstInPath(append(slices.Clone(v.Path), systemPath...), name) != file {
			v.Links[name] = file
		}
	}
	slices.Sort(v.Shown)
	return v
}

// firstInPath is the file a shell finds under name, its links followed.
func firstInPath(dirs []string, name string) string {
	for _, d := range dirs {
		if real, ok := executableFile(filepath.Join(d, name)); ok {
			return real
		}
	}
	return ""
}

func executableIn(dir, name string) bool {
	_, ok := executableFile(filepath.Join(dir, name))
	return ok
}

// installDir is the directory a tool's installation takes: the parent of
// its bin, the tree above an npm package, else the file's own directory.
func installDir(file string) string {
	if i := strings.Index(file, "/lib/node_modules/"); i > 0 {
		return file[:i]
	}
	dir := filepath.Dir(file)
	if b := filepath.Base(dir); b == "bin" || b == "sbin" {
		return filepath.Dir(dir)
	}
	return dir
}

// pythonHome is the interpreter a virtual environment at root was made
// from, or "".
func pythonHome(root string) string {
	f, err := os.Open(filepath.Join(root, "pyvenv.cfg"))
	if err != nil {
		return ""
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		if k, val, ok := strings.Cut(s.Text(), "="); ok && strings.TrimSpace(k) == "home" {
			if real, ok := executableFile(filepath.Join(strings.TrimSpace(val), "python3")); ok {
				return real
			}
		}
	}
	return ""
}

// sharedDir reports a directory that is no one tool's installation: a
// directory of the system's top, the account's home and what lies directly
// in it, and the per-user trees many programs write to.
func sharedDir(dir, home string) bool {
	if dir == "/" || filepath.Dir(dir) == "/" || dir == "/usr/local" || (home != "" && below(home, dir)) {
		return true
	}
	if home == "" || !below(dir, home) {
		return false
	}
	rel, _ := filepath.Rel(home, dir)
	segs := strings.Split(rel, "/")
	switch {
	case len(segs) == 1:
		// ~/miniconda3 is an installation; ~/.cargo, ~/go and ~/projects
		// are not.
		return strings.HasPrefix(segs[0], ".") || segs[0] == "go" || !isDir(filepath.Join(dir, "bin")) || !isDir(filepath.Join(dir, "lib"))
	case segs[0] == ".cache":
		// A test runner's browser is one installation; other caches are not.
		return len(segs) < 4 || segs[1] != "ms-playwright" && segs[1] != "puppeteer"
	case segs[0] == ".config" || segs[0] == ".ssh" || segs[0] == ".gnupg":
		return true
	case segs[0] == ".local":
		return len(segs) == 2
	}
	return false
}

func inSystem(p string) bool {
	return slices.ContainsFunc(systemTrees, func(t string) bool { return below(p, t) }) ||
		slices.ContainsFunc(systemLinks, func(t string) bool { return below(p, t) })
}

// below reports whether p is dir or lies in it.
func below(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

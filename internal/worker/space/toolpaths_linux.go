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
	// Links are names for tools whose directory is not shown: name to file.
	Links map[string]string
	// Roots are the install directories by tool name.
	Roots map[string]string
}

// viewTools decides what of the node a tool needs. A tool below a system
// tree is already there. Any other shows its install directory (the one
// above bin), but never a directory many programs or the account's own
// files share: of those only the tool's own file is shown. A tool at or
// below a hidden path is not shown at all.
func viewTools(tools []string, home string, hidden []string) toolView {
	v := toolView{Links: map[string]string{}, Roots: map[string]string{}}
	show := func(p string) {
		for _, s := range v.Shown {
			if below(p, s) {
				return
			}
		}
		v.Shown = slices.DeleteFunc(v.Shown, func(s string) bool { return below(s, p) })
		v.Shown = append(v.Shown, p)
	}
	addPath := func(dir string) {
		if !slices.Contains(v.Path, dir) {
			v.Path = append(v.Path, dir)
		}
	}
	var add func(tool string)
	add = func(tool string) {
		if !filepath.IsAbs(tool) {
			return
		}
		tool = filepath.Clean(tool)
		real, err := filepath.EvalSymlinks(tool)
		if err != nil || slices.ContainsFunc(hidden, func(h string) bool { return below(real, h) }) {
			return
		}
		st, err := os.Stat(real)
		if err != nil {
			return
		}
		if st.IsDir() {
			if sharedDir(real, home) {
				return
			}
			if !inSystem(real) {
				show(real)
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
			} else {
				v.Links[filepath.Base(tool)] = real
			}
			return
		}
		root := installDir(real)
		if sharedDir(root, home) {
			show(real)
			v.Links[filepath.Base(tool)] = real
			return
		}
		show(root)
		v.Roots[filepath.Base(tool)] = root
		if base := pythonHome(root); base != "" {
			// A virtual environment runs the Python it was made from.
			if b := installDir(base); !inSystem(base) && !sharedDir(b, home) {
				show(b)
			}
		}
		switch bin := filepath.Join(root, "bin"); {
		case filepath.Dir(tool) == bin || executableIn(bin, filepath.Base(tool)):
			addPath(bin)
		default:
			v.Links[filepath.Base(tool)] = real
		}
	}
	for _, t := range tools {
		add(t)
	}
	slices.Sort(v.Shown)
	return v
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
	case segs[0] == ".config" || segs[0] == ".cache" || segs[0] == ".ssh" || segs[0] == ".gnupg":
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

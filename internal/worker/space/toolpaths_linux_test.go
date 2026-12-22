package space

import (
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"testing"
)

// node builds a fake account home: exe makes a program, link a symlink.
type node struct {
	t    *testing.T
	home string
}

func newNode(t *testing.T) node {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return node{t, filepath.Join(dir, "home-2", "service")}
}

func (n node) exe(rel string) string { return n.file(rel, "#!/bin/sh\n", 0o755) }

func (n node) file(rel, body string, mode os.FileMode) string {
	n.t.Helper()
	p := filepath.Join(n.home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		n.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		n.t.Fatal(err)
	}
	return p
}

func (n node) link(rel, to string) string {
	n.t.Helper()
	p := filepath.Join(n.home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		n.t.Fatal(err)
	}
	if err := os.Symlink(to, p); err != nil {
		n.t.Fatal(err)
	}
	return p
}

func (n node) at(rels ...string) []string {
	out := []string{}
	for _, r := range rels {
		out = append(out, filepath.Join(n.home, r))
	}
	return out
}

// Below the service account's home only a tool's own installation is shown:
// never the home, a directory of its settings or one many programs share
// (TC-1660).
func TestToolsShowOnlyTheirInstallation(t *testing.T) {
	for _, c := range []struct {
		name  string
		make  func(n node) []string
		shown []string
		path  []string
		links map[string]string
	}{
		{name: "a link in the personal bin to an installation", make: func(n node) []string {
			n.exe(".local/lib/node-v24/bin/node")
			n.exe(".local/lib/node-v24/lib/node_modules/npm/bin/npm-cli.js")
			n.link(".local/lib/node-v24/bin/npm", "../lib/node_modules/npm/bin/npm-cli.js")
			return []string{n.link(".local/bin/node", n.home+"/.local/lib/node-v24/bin/node"), n.link(".local/bin/npm", n.home+"/.local/lib/node-v24/bin/npm")}
		}, shown: []string{".local/lib/node-v24"}, path: []string{".local/lib/node-v24/bin"}},
		{name: "a single file in the personal bin", make: func(n node) []string {
			n.file(".local/bin/other-secret", "x", 0o600)
			return []string{n.exe(".local/bin/uv")}
		}, shown: []string{".local/bin/uv"}, links: map[string]string{"uv": ".local/bin/uv"}},
		{name: "a tool in the cargo home", make: func(n node) []string {
			n.file(".cargo/credentials.toml", "x", 0o600)
			return []string{n.exe(".cargo/bin/just")}
		}, shown: []string{".cargo/bin/just"}, links: map[string]string{"just": ".cargo/bin/just"}},
		{name: "a rust toolchain", make: func(n node) []string {
			return []string{n.exe(".rustup/toolchains/stable-x86_64/bin/cargo")}
		}, shown: []string{".rustup/toolchains/stable-x86_64"}, path: []string{".rustup/toolchains/stable-x86_64/bin"}},
		{name: "go's own workspace", make: func(n node) []string {
			n.file("go/pkg/mod/private.example/x/x.go", "package x", 0o600)
			n.exe("go/lib/x")
			return []string{n.exe("go/bin/staticcheck")}
		}, shown: []string{"go/bin/staticcheck"}, links: map[string]string{"staticcheck": "go/bin/staticcheck"}},
		{name: "an installation directly in the home", make: func(n node) []string {
			n.file("miniconda3/lib/python3.12/os.py", "", 0o644)
			return []string{n.exe("miniconda3/bin/python3")}
		}, shown: []string{"miniconda3"}, path: []string{"miniconda3/bin"}},
		{name: "a virtual environment and the python it is made from", make: func(n node) []string {
			n.exe(".pyenv/versions/3.12/bin/python3")
			n.file(".local/share/pipx/venvs/ruff/pyvenv.cfg", "home = "+n.home+"/.pyenv/versions/3.12/bin\nversion = 3.12\n", 0o644)
			n.exe(".local/share/pipx/venvs/ruff/bin/ruff")
			return []string{n.link(".local/bin/ruff", n.home+"/.local/share/pipx/venvs/ruff/bin/ruff")}
		}, shown: []string{".local/share/pipx/venvs/ruff", ".pyenv/versions/3.12"}, path: []string{".local/share/pipx/venvs/ruff/bin"}},
		{name: "a renamed link", make: func(n node) []string {
			n.exe(".local/lib/maven-3/bin/mvn")
			return []string{n.link("bin/maven", n.home+"/.local/lib/maven-3/bin/mvn")}
		}, shown: []string{".local/lib/maven-3"}, links: map[string]string{"maven": ".local/lib/maven-3/bin/mvn"}},
		{name: "a program among the settings", make: func(n node) []string {
			n.file(".config/app/token", "x", 0o600)
			return []string{n.exe(".config/app/bin/app")}
		}, shown: []string{".config/app/bin/app"}, links: map[string]string{"app": ".config/app/bin/app"}},
		{name: "a tool directory", make: func(n node) []string {
			n.exe(".local/share/tools/cpp/bin/clang-tidy")
			return n.at(".local/share/tools/cpp")
		}, shown: []string{".local/share/tools/cpp"}, path: []string{".local/share/tools/cpp/bin"}},
		{name: "a directory that is no installation", make: func(n node) []string {
			n.exe(".local/share/x")
			return n.at(".local/share", ".local", "")
		}},
		{name: "a tool of the service itself", make: func(n node) []string {
			return []string{n.exe(".local/state/codeye/tools/bin/x"), n.home + "/missing"}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := newNode(t)
			v := viewTools(c.make(n), newSight(n.home, n.at(".local/state/codeye")))
			links := map[string]string{}
			for k, r := range c.links {
				links[k] = filepath.Join(n.home, r)
			}
			if !slices.Equal(v.Shown, n.at(c.shown...)) && len(v.Shown)+len(c.shown) > 0 {
				t.Errorf("shown %v, want %v", v.Shown, c.shown)
			}
			if !slices.Equal(v.Path, n.at(c.path...)) && len(v.Path)+len(c.path) > 0 {
				t.Errorf("path %v, want %v", v.Path, c.path)
			}
			if !maps.Equal(v.Links, links) {
				t.Errorf("links %v, want %v", v.Links, links)
			}
		})
	}
}

// A directory that holds a hidden path is never shown, whoever asks for it:
// of the tool in it only its own file is (TC-1681).
func TestADirectoryThatHoldsAHiddenPathIsNotShown(t *testing.T) {
	const state, project = "srv/service/state", "projects/other"
	for _, c := range []struct {
		name  string
		make  func(n node) []string
		shown []string
		links map[string]string
	}{
		{name: "the installation holds the state", make: func(n node) []string {
			return []string{n.exe("srv/service/bin/tool")}
		}, shown: []string{"srv/service/bin/tool"}, links: map[string]string{"tool": "srv/service/bin/tool"}},
		{name: "the installation holds it further down", make: func(n node) []string {
			return []string{n.exe("srv/bin/tool")}
		}, shown: []string{"srv/bin/tool"}, links: map[string]string{"tool": "srv/bin/tool"}},
		{name: "a directory argument", make: func(n node) []string { return n.at("srv", "srv/service", state) }},
		{name: "the python of a virtual environment", make: func(n node) []string {
			n.exe("srv/service/bin/python3")
			n.file("opt/venv/pyvenv.cfg", "home = "+n.home+"/srv/service/bin\n", 0o644)
			return []string{n.exe("opt/venv/bin/ruff")}
		}, shown: []string{"opt/venv", "srv/service/bin/python3"}},
		{name: "a tool of another project", make: func(n node) []string {
			return []string{n.exe("projects/other/.venv/bin/ruff")}
		}},
		{name: "the way there is a link", make: func(n node) []string {
			n.exe("srv/service/bin/tool")
			return []string{n.link("alias", n.home+"/srv/service") + "/bin/tool"}
		}, shown: []string{"srv/service/bin/tool"}, links: map[string]string{"tool": "srv/service/bin/tool"}},
		{name: "an installation beside it", make: func(n node) []string {
			return []string{n.exe("srv/tool/bin/tool")}
		}, shown: []string{"srv/tool"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := newNode(t)
			n.file(state+"/key", "x", 0o600)
			n.file(project+"/main.go", "x", 0o600)
			v := viewTools(c.make(n), newSight(n.home, n.at(state, project)))
			if got, want := v.Shown, n.at(c.shown...); !slices.Equal(got, want) && len(got)+len(want) > 0 {
				t.Errorf("shown %v, want %v", got, want)
			}
			links := map[string]string{}
			for k, r := range c.links {
				links[k] = filepath.Join(n.home, r)
			}
			if !maps.Equal(v.Links, links) {
				t.Errorf("links %v, want %v", v.Links, links)
			}
		})
	}
}

// The check knows a hidden path that is reached through a link or not made
// yet, and the account's shared directories wherever they lie.
func TestSightFollowsLinks(t *testing.T) {
	n := newNode(t)
	disk := filepath.Dir(n.home) + "/disk"
	n.file("../disk/local/bin/uv", "#!/bin/sh\n", 0o755)
	n.link(".local", disk+"/local")
	n.link("state", disk+"/app/state")
	s := newSight(n.home, []string{n.home + "/state/later", n.home + "/new/config"})
	for p, want := range map[string]bool{
		disk + "/local": false, disk: false, disk + "/local/bin": false, disk + "/local/bin/uv": true,
		n.home: false, filepath.Dir(n.home): false, n.home + "/new": false, n.home + "/new/config/x": false,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := s.allows(p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
	if err := os.MkdirAll(disk+"/app/state/later", 0o755); err != nil {
		t.Fatal(err)
	}
	if s := newSight(n.home, []string{n.home + "/state/later"}); s.allows(disk+"/app") || s.allows(disk+"/app/state/later/x") {
		t.Error("a hidden path behind a link is shown")
	}
	for _, d := range n.at(".config", ".cache", ".config/app", ".cache/tool") {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if s.allows(d) {
			t.Errorf("%s is shown", d)
		}
	}
}

func TestTheNodesChoiceOfAToolIsTheOneInside(t *testing.T) {
	n := newNode(t)
	real, err := filepath.EvalSymlinks("/usr/bin/env")
	if err != nil {
		t.Skip("no /usr/bin/env")
	}
	n.exe("srv/new/bin/env")
	n.exe("srv/new/bin/tool")
	n.exe("srv/old/bin/tool")
	n.exe("srv/old/bin/other")
	s := newSight(n.home, nil)
	// The node's own env goes before the system's, whatever else is named.
	v := viewTools(append([]string{"/usr/bin/sh"}, n.at("srv/new/bin/env")...), s)
	if !slices.Equal(v.Path, n.at("srv/new/bin")) || len(v.Links) != 0 {
		t.Errorf("%+v", v)
	}
	// The system's env was chosen, but another one lies beside a tool.
	v = viewTools(append([]string{"/usr/bin/env"}, n.at("srv/new/bin/tool")...), s)
	if v.Links["env"] != real || len(v.Links) != 1 {
		t.Errorf("%+v", v)
	}
	// Two installations hold the same name: the first one named counts.
	v = viewTools(n.at("srv/old/bin/other", "srv/new/bin/tool", "srv/old/bin/tool"), s)
	if !maps.Equal(v.Links, map[string]string{"tool": n.home + "/srv/new/bin/tool"}) {
		t.Errorf("%+v", v)
	}
}

func TestToolsOfTheSystemNeedNothingShown(t *testing.T) {
	v := viewTools([]string{"/usr/bin/env", "/bin/sh"}, newSight("/home/nobody", nil))
	if len(v.Shown) != 0 || len(v.Links) != 0 {
		t.Errorf("%+v", v)
	}
}

func TestFindToolsLeavesTheRustupProxyOut(t *testing.T) {
	n := newNode(t)
	n.exe(".cargo/bin/rustup")
	n.link(".cargo/bin/cargo", "rustup")
	n.exe("tools/node")
	n.file("tools/npm", "not executable", 0o644)
	got := FindTools(filepath.Join(n.home, ".cargo/bin") + ":relative:" + filepath.Join(n.home, "tools"))
	if want := n.at("tools/node"); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// A worker runs with a scratch HOME: the account's home is known all the
// same, and another account's own directories are not shown whole either
// (TC-1681).
func TestTheAccountsHomeIsNotTheWorkers(t *testing.T) {
	u, err := user.Current()
	if err != nil || u.HomeDir == "" {
		t.Skip("the account has no home")
	}
	t.Setenv("HOME", t.TempDir())
	if got := (&Attempt{}).accountHome(); got != u.HomeDir {
		t.Errorf("%s, want %s", got, u.HomeDir)
	}
	if got := (&Attempt{cfg: Config{Home: "/srv/account"}}).accountHome(); got != "/srv/account" {
		t.Errorf("%s", got)
	}
	n := newNode(t)
	tool := n.file("other/.local/bin/tool", "x", 0o755)
	if v := viewTools([]string{tool}, newSight("", nil)); !slices.Equal(v.Shown, []string{tool}) {
		t.Errorf("%+v", v)
	}
}

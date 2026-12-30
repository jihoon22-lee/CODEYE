package jsts

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
)

// Kinds of the test scripts a package can run.
const (
	TestUnit   = "unit"
	TestModule = "module"
	TestE2E    = "e2e"
)

// TestScript is one package.json script a test run executes.
type TestScript struct {
	// Kind is TestUnit, TestModule or TestE2E.
	Kind string
	// Name is the script name (test:unit, test, ...); Command its text.
	Name, Command string
}

// SelectTestScripts picks the scripts a test run executes from a package's
// scripts: the first present of each kind's names, a command at most once,
// and a plain "test" that only forwards to a later kind's script left out.
// The test run and the dependency install use this one function.
func SelectTestScripts(scripts map[string]string) []TestScript {
	var out []TestScript
	seen := map[string]bool{}
	for _, candidate := range []struct {
		kind  string
		names []string
	}{
		{TestUnit, []string{"test:unit", "test"}},
		{TestModule, []string{"test:module", "test:integration"}},
		{TestE2E, []string{"test:e2e", "e2e"}},
	} {
		for _, name := range candidate.names {
			command := strings.TrimSpace(scripts[name])
			if command == "" || seen[command] || name == "test" && aggregateScript(command, scripts) {
				continue
			}
			seen[command] = true
			out = append(out, TestScript{Kind: candidate.kind, Name: name, Command: command})
			break
		}
	}
	return out
}

func aggregateScript(command string, scripts map[string]string) bool {
	for _, name := range []string{"test:module", "test:integration", "test:e2e", "e2e"} {
		if scripts[name] != "" && (strings.Contains(command, "npm run "+name) || strings.Contains(command, "npm run-script "+name)) {
			return true
		}
	}
	return false
}

// TestPackage is a package.json directory of the snapshot that a test run
// plans scripts for.
type TestPackage struct {
	// Dir is the snapshot-relative directory ("." = root).
	Dir string
	// Suffix numbers the non-root packages (.m01...) in path order.
	Suffix string
	// WholeModule is false when the scope names only some of the package's
	// files; such a package is not run.
	WholeModule bool
	// Scripts are the selected scripts; Dependencies reports declared
	// dependencies.
	Scripts      []TestScript
	Dependencies bool
}

type packageScripts struct {
	Scripts              map[string]string `json:"scripts"`
	Dependencies         json.RawMessage   `json:"dependencies"`
	DevDependencies      json.RawMessage   `json:"devDependencies"`
	OptionalDependencies json.RawMessage   `json:"optionalDependencies"`
}

// TestPackages lists the package.json directories in the job scope that a
// test run considers, with their selected scripts, and the module
// directories beyond the module limit (left out).
func TestPackages(job analysis.Job) ([]TestPackage, []string, error) {
	mods, err := Modules(job.Snapshot.Manifest, job.Scope)
	if err != nil {
		return nil, nil, err
	}
	var omitted []string
	excluded := map[string]bool{}
	for _, m := range mods {
		if m.BeyondLimit {
			omitted = append(omitted, m.Dir)
			excluded[m.Dir] = true
		}
	}
	var out []TestPackage
	complete := len(omitted) == 0
	hooks := map[string]bool{}
	n := 0
	full := job
	full.Scope = domain.Scope{Kind: "full"}
	for _, file := range anypack.Files(full, func(p string) bool { return path.Base(p) == "package.json" }, true) {
		if excluded[path.Dir(file.Path)] || file.Size == nil || *file.Size > 1<<20 || anypack.ThirdPartyDirectory(file.Path) {
			complete = false
			continue
		}
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, file.Path)
		var pkg packageScripts
		if err != nil || json.Unmarshal(body, &pkg) != nil {
			complete = false
			continue
		}
		dir := path.Dir(file.Path)
		whole := pack.PathInScope(dir, job.Scope)
		if !whole && dir != "." && !slices.ContainsFunc(job.Scope.Paths, func(p string) bool { return pack.UnderDir(strings.TrimPrefix(p, "./"), dir) }) {
			continue
		}
		tp := TestPackage{Dir: dir, WholeModule: whole, Scripts: SelectTestScripts(pkg.Scripts),
			Dependencies: declaredDependencies(pkg.Dependencies, pkg.DevDependencies, pkg.OptionalDependencies)}
		for _, s := range tp.Scripts {
			if pkg.Scripts["pre"+s.Name] != "" || pkg.Scripts["post"+s.Name] != "" {
				hooks[Join(dir, s.Name)] = true
			}
		}
		if dir != "." {
			n++
			tp.Suffix = fmt.Sprintf(".m%02d", n)
		}
		out = append(out, tp)
	}
	if complete && job.Revision != nil && (job.Scope.Kind == "full" || job.Scope.Kind == "") {
		dropWorkspaceForwarders(job, out, hooks)
	}
	return out, omitted, nil
}

var (
	workspaceForward = regexp.MustCompile(`^pnpm[ \t]+--filter[ \t]+(@[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*)[ \t]+(?:run[ \t]+)?([a-z:-]+)$`)
	workspacePath    = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*(/\*)?$`)
)

// Only recognize a simple, positive packages list. Exclusions, other
// settings and more complex YAML leave the original scripts in place.
func workspaceMembers(body string) []string {
	header, rest, ok := strings.Cut(body, "\n")
	if !ok || strings.TrimSuffix(header, "\r") != "packages:" {
		return nil
	}
	indent := -1
	var dirs []string
	for raw := range strings.SplitSeq(rest, "\n") {
		line := strings.TrimLeft(raw, " ")
		width := len(raw) - len(line)
		line = strings.TrimRight(line, " \r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if indent >= 0 && width != indent {
			return nil
		}
		indent = width
		p, ok := strings.CutPrefix(line, "- ")
		if !ok {
			return nil
		}
		if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[0] == p[len(p)-1] {
			p = p[1 : len(p)-1]
		}
		if !workspacePath.MatchString(p) {
			return nil
		}
		dirs = append(dirs, p)
	}
	return dirs
}

// Root scripts that do nothing except invoke an already selected member
// test would run the same suite twice. Keep module suffixes stable and
// let the member task collect its own framework report.
func dropWorkspaceForwarders(job analysis.Job, pkgs []TestPackage, hooks map[string]bool) {
	root := slices.IndexFunc(pkgs, func(p TestPackage) bool { return p.Dir == "." && p.WholeModule })
	if root < 0 || !slices.ContainsFunc(pkgs[root].Scripts, func(s TestScript) bool { return workspaceForward.MatchString(s.Command) }) {
		return
	}
	files := Included(job.Snapshot.Manifest)
	dir := job.Snapshot.SnapshotDir
	const config = "pnpm-workspace.yaml"
	if e := files[config]; e.Size == nil || *e.Size > 1<<20 {
		return
	}
	body, ok := readData(dir, files, config)
	if !ok {
		return
	}
	dirs := workspaceMembers(string(body))
	if len(dirs) == 0 {
		return
	}
	targets := map[string]*TestPackage{}
	for i := range pkgs {
		p := &pkgs[i]
		name := ModuleName(dir, files, p.Dir)
		if _, exists := targets[name]; exists {
			targets[name] = nil
		} else {
			targets[name] = p
		}
	}
	pkgs[root].Scripts = slices.DeleteFunc(pkgs[root].Scripts, func(s TestScript) bool {
		m := workspaceForward.FindStringSubmatch(s.Command)
		if m == nil || m[2] != s.Name || hooks[s.Name] {
			return false
		}
		p := targets[m[1]]
		if p == nil || p.Dir == "." || !p.WholeModule || hooks[Join(p.Dir, s.Name)] {
			return false
		}
		if !slices.ContainsFunc(p.Scripts, func(child TestScript) bool { return child.Name == s.Name }) {
			return false
		}
		return slices.ContainsFunc(dirs, func(pattern string) bool {
			match, _ := path.Match(pattern, p.Dir)
			return match
		})
	})
}

func declaredDependencies(groups ...json.RawMessage) bool {
	for _, group := range groups {
		var values map[string]json.RawMessage
		if len(group) != 0 && (json.Unmarshal(group, &values) != nil || len(values) != 0) {
			return true
		}
	}
	return false
}

// RunsTests reports whether a test run executes scripts of a package that
// the install root serves: a package belongs to the deepest root at or
// above it, as node resolution finds the nearest installed tree first.
func RunsTests(roots []InstallRoot, root InstallRoot, pkgs []TestPackage) bool {
	for _, p := range pkgs {
		if !p.WholeModule || len(p.Scripts) == 0 {
			continue
		}
		owner, depth := "", -1
		for _, r := range roots {
			if d := depthOf(r.Dir); d > depth && Contains(r.Dir, p.Dir) {
				owner, depth = r.Dir, d
			}
		}
		if depth >= 0 && owner == root.Dir {
			return true
		}
	}
	return false
}

// Contains reports whether dir is at or under base ("." holds everything).
func Contains(base, dir string) bool {
	return base == "." || dir == base || strings.HasPrefix(dir, base+"/")
}

func depthOf(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

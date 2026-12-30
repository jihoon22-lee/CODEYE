package testexec

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
)

type pytestWorkspace struct {
	imports []string
	targets []string
}

type workspaceProject struct {
	Tool struct {
		UV struct {
			Workspace struct {
				Members []string
				Exclude []string
			}
		}
		Pytest struct {
			Options struct {
				Testpaths []string
				Addopts   string
			} `toml:"ini_options"`
		}
	}
}

type workspaceLock struct {
	Package []struct {
		Source struct{ Editable string }
	}
}

// Keep the normal module command when the root options can select more
// paths, change configuration or pass arguments to an unknown plugin.
var pytestFlags = regexp.MustCompile(`^(?:(?:-[qvs]+|--strict-(?:config|markers)|--disable-warnings|` +
	`--import-mode=(?:prepend|append|importlib)|-[mk]\s+(?:[\w.]+|'[\w. ()]+'|"[\w. ()]+"))(?:\s+|$))*$`)

func (h *Handler) pytestWorkspace(job analysis.Job, plans []testPlan, dir string) *pytestWorkspace {
	if job.Revision == nil || job.Scope.Kind != "full" || !job.AllowDependencyFetch ||
		h.tools.Python == "" || runtime.GOOS == "windows" {
		return nil
	}
	files := govet.IncludedFiles(job.Snapshot.Manifest)
	if _, ok := files["uv.lock"]; !ok {
		return nil
	}
	site := python.PreparedWorkspaceSite(job, h.tools.DependencyCacheRoot)
	if site == "" || strings.ContainsRune(site, os.PathListSeparator) {
		return nil
	}
	// A venv hides the machine's packages. Do not lose an installed
	// pytest when the workspace only pinned runtime dependencies.
	if fi, err := os.Stat(filepath.Join(site, "pytest", "__main__.py")); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	return sharedPytest(job, files, plans, dir, site)
}

// Test paths are rooted in the checked-out workspace. Only one task may
// own each path. Running the root's testpaths with --ignore=member does
// not exclude tests that pytest receives as explicit collection roots.
func sharedPytest(job analysis.Job, files map[string]source.Entry, plans []testPlan, dir, site string) *pytestWorkspace {
	snapshot, err := os.OpenRoot(job.Snapshot.SnapshotDir)
	if err != nil {
		return nil
	}
	defer snapshot.Close()
	work, err := os.OpenRoot(job.Snapshot.WorkspaceDir)
	if err != nil {
		return nil
	}
	defer work.Close()
	read := func(name string, target any) bool {
		e, ok := files[name]
		if !ok || e.Size == nil || *e.Size > 1<<20 {
			return false
		}
		// A previous task may have generated a different configuration.
		// Use the common environment only for the original declarations.
		if _, err := sourceview.ReadVerified(work, e, 1<<20); err != nil {
			return false
		}
		data, err := sourceview.ReadVerified(snapshot, e, 1<<20)
		return err == nil && toml.Unmarshal(data, target) == nil
	}
	var project workspaceProject
	if !read("pyproject.toml", &project) {
		return nil
	}
	members := project.Tool.UV.Workspace.Members
	opts := project.Tool.Pytest.Options
	if len(members) == 0 || len(members) > pack.MaxModules || len(project.Tool.UV.Workspace.Exclude) > 0 ||
		len(opts.Testpaths) == 0 || len(opts.Testpaths) > pack.MaxModules || !pytestFlags.MatchString(strings.TrimSpace(opts.Addopts)) {
		return nil
	}
	var lock workspaceLock
	if !read("uv.lock", &lock) {
		return nil
	}
	dirs := append([]string{"."}, members...)
	imports := workspaceImports(job.Snapshot.WorkspaceDir, plans, dirs, lock, files, read)
	if len(imports) == 0 {
		return nil
	}
	targets := workspaceTargets(files, dirs, opts.Testpaths)
	if len(targets) != len(plans) || len(targets[dir]) == 0 {
		return nil
	}
	for _, p := range plans {
		if len(targets[p.dir]) == 0 {
			return nil
		}
	}
	return &pytestWorkspace{imports: append(imports, site), targets: targets[dir]}
}

func workspaceImports(workspace string, plans []testPlan, dirs []string, lock workspaceLock, files map[string]source.Entry, read func(string, any) bool) []string {
	editable := map[string]bool{}
	for _, pkg := range lock.Package {
		if rel := pkg.Source.Editable; rel != "" && rel != "." {
			if editable[rel] {
				return nil
			}
			editable[rel] = true
		}
	}
	if len(editable) != len(dirs)-1 || !filepath.IsAbs(workspace) {
		return nil
	}
	suites := map[string]testPlan{}
	for _, p := range plans {
		if p.runner != "pytest" || p.unsupportedScope || p.dir != "." && !editable[p.dir] {
			return nil
		}
		if _, exists := suites[p.dir]; exists {
			return nil
		}
		suites[p.dir] = p
	}
	var imports []string
	for i, rel := range dirs {
		if i != 0 && (!workspacePath(rel) || !editable[rel] || !suites[rel].pythonSource) {
			return nil
		}
		for _, name := range []string{"pytest.ini", ".pytest.ini", "pytest.toml", ".pytest.toml", "setup.cfg", "tox.ini"} {
			if _, ok := files[path.Join(rel, name)]; ok {
				return nil
			}
		}
		if rel != "." {
			delete(editable, rel)
			var member struct {
				Tool struct{ Pytest, UV map[string]any }
			}
			if !read(path.Join(rel, "pyproject.toml"), &member) || member.Tool.Pytest != nil || member.Tool.UV != nil {
				return nil
			}
			if _, ok := files[path.Join(rel, "uv.lock")]; ok {
				return nil
			}
		}
		if suites[rel].pythonSource {
			imports = append(imports, filepath.Join(workspace, filepath.FromSlash(rel), "src"))
		}
	}
	for _, s := range imports {
		if !filepath.IsAbs(s) || strings.ContainsRune(s, os.PathListSeparator) {
			return nil
		}
		if fi, err := os.Lstat(s); err != nil || !fi.IsDir() {
			return nil
		}
	}
	return imports
}

func workspacePath(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "@") && !strings.ContainsAny(s, ":\\*?[]\r\n\x00")
}

func workspaceTargets(files map[string]source.Entry, dirs, paths []string) map[string][]string {
	owners := map[string][]string{}
	argBytes := 0
	for i, rel := range paths {
		argBytes += len(rel) + 1
		if !workspacePath(rel) || argBytes > maxPythonRootArgs {
			return nil
		}
		for _, p := range paths[:i] {
			if pack.UnderDir(rel, p) || pack.UnderDir(p, rel) {
				return nil
			}
		}
		for _, dir := range dirs {
			if pack.UnderDir(dir, rel) {
				return nil
			}
		}
		owner, ok := govet.OwningModule(rel, dirs)
		if !ok {
			return nil
		}
		owners[owner] = append(owners[owner], rel)
	}
	// A partial list must not silently remove a locally discovered suite.
	used := map[string]bool{}
	for file := range files {
		name := path.Base(file)
		if !strings.HasSuffix(name, ".py") || !(strings.HasPrefix(name, "test") || strings.HasSuffix(name, "_test.py")) || anypack.UnderDataDir(file) {
			continue
		}
		root, ok := govet.OwningModule(file, paths)
		if !ok {
			return nil
		}
		used[root] = true
	}
	if len(used) != len(paths) {
		return nil
	}
	return owners
}

// A fresh interpreter prefix belongs to the working copy. No package
// installation or activation script is needed. Each task runs only its
// own roots with the shared source layout and the root's pinned packages.
func (h *Handler) workspacePytestCommand(w *pytestWorkspace, scratch, venv string) (executor.Spec, []preparation) {
	bin := filepath.Join(venv, "bin")
	tools := h.toolPath()
	setup := executor.Spec{
		Executable: h.tools.Python, Args: []string{"-I", "-B", "-m", "venv", "--without-pip", venv},
		Env: nativeEnv(joinPath([]string{filepath.Dir(h.tools.Python)}, tools)),
	}
	env := pythonEnv(bin, tools)
	env["PYTHONPATH"] = strings.Join(w.imports, string(os.PathListSeparator))
	env["VIRTUAL_ENV"] = venv
	spec := executor.Spec{Executable: filepath.Join(bin, "python"), Args: pytestArgs(scratch, true, w.targets), Env: env}
	return spec, []preparation{{"test.python-venv", setup}}
}

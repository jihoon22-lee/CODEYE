package testexec

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/goplan"
)

func (h *Handler) command(job analysis.Job, p testPlan, key, scratch, dir string) (executor.Spec, string) {
	return h.commandWith(h.goTool, job, p, key, scratch, dir)
}

// commandWith is command with the go toolchain a Go module's tests run with
// (the configured one, or the one its go.mod needs from the node's module cache).
func (h *Handler) commandWith(goTool *govet.Handler, job analysis.Job, p testPlan, key, scratch, dir string) (executor.Spec, string) {
	toolPath := h.toolPath()
	switch {
	case key == "go":
		if goTool == nil {
			return executor.Spec{}, toolUnavailable
		}
		parent, _, split := strings.Cut(p.spec.Key, ".p")
		cache, _, _ := goTool.ModuleCache(job, parent, goKey, p.dir)
		if cache == "" {
			cache = filepath.Join(scratch, "mod-cache")
		}
		buildCache := filepath.Join(scratch, "go-cache")
		if split {
			// The parts of one module can reuse compilation, never test
			// results (-count=1). Keep this inside the attempt's test area.
			buildCache = filepath.Join(job.Scratch, "tests", parent+"-go-cache")
		}
		env := goTool.Env(buildCache, filepath.Join(scratch, "gopath"), cache)
		if err := govet.DisableTelemetry(env, filepath.Join(scratch, "config")); err != nil {
			return executor.Spec{}, "scratch_unavailable"
		}
		if h.tools.GoRace {
			cc := findTool(toolPath, "cc")
			if cc == "" {
				return executor.Spec{}, toolUnavailable
			}
			env["CGO_ENABLED"], env["CC"] = "1", cc
			env["PATH"] = joinPath([]string{filepath.Dir(goTool.Executable())}, toolPath)
		}
		return executor.Spec{Executable: goTool.Executable(), Args: goplan.Arguments(p.args, h.tools.GoTestRun, h.tools.GoRace), Env: env}, ""
	case isJavaScript(key):
		if h.tools.Node == "" || !p.standaloneNode && h.tools.Npm == "" {
			return executor.Spec{}, toolUnavailable
		}
		if p.dependencies && !javascriptDependencies(job, p.dir) {
			return executor.Spec{}, dependenciesUnavailable
		}
		env := nativeEnv(joinPath([]string{filepath.Dir(h.tools.Node)}, toolPath))
		if p.standaloneNode {
			env["CI"] = "true"
			args := append([]string{"--test", "--test-reporter=tap", "--test-concurrency=1", "--"}, p.args...)
			return executor.Spec{Executable: h.tools.Node, Args: args, Env: env}, ""
		}
		if err := h.packageCommands(scratch, env); err != nil {
			return executor.Spec{}, "scratch_unavailable"
		}
		env["npm_config_offline"] = "true"
		env["npm_config_audit"] = "false"
		env["npm_config_fund"] = "false"
		env["CI"] = "true"
		args := []string{h.tools.Npm, "--offline", "run", p.args[0]}
		report := filepath.Join(scratch, "framework-report")
		redact := []string{h.tools.Npm, h.tools.Pnpm, h.tools.Yarn}
		switch p.runner {
		case "jest":
			args = append(args, "--", "--json", "--testLocationInResults", "--outputFile", report)
		case "vitest":
			args = append(args, "--", "--run", "--includeTaskLocation", "--reporter=json", "--outputFile="+report)
		case "playwright":
			args = append(args, "--", "--reporter=json", "--retries=0")
			env["PLAYWRIGHT_JSON_OUTPUT_FILE"] = report
			if cache := h.playwrightCache(); cache != "" {
				env["PLAYWRIGHT_BROWSERS_PATH"] = cache
				redact = append(redact, filepath.Dir(cache))
			}
		case "node-test":
			// Node 24 prints the spec reporter by default, also to a pipe.
			// TAP is the format nodeResults reads. A script that
			// names its own reporter keeps it: two reporters without
			// destinations stop node before any test runs.
			if !p.nodeReporter {
				env["NODE_OPTIONS"] = "--test-reporter=tap"
			}
		}
		return executor.Spec{Executable: h.tools.Node, Args: args, Env: env, Redact: redact}, ""
	case key == "python" || key == pythonRootSuite:
		if h.tools.Python == "" {
			return executor.Spec{}, toolUnavailable
		}
		env := pythonEnv(filepath.Dir(h.tools.Python), toolPath)
		// Additional discovery roots share the owning module's dependency tree.
		moduleTask, _, _ := strings.Cut(p.spec.Key, ".dir")
		site := python.PreparedSite(job, h.tools.DependencyCacheRoot, moduleTask, "test."+key, p.dir)
		if imports := pythonImports(dir, p.pythonSource, site); imports != "" {
			env["PYTHONPATH"] = imports
		}
		var args []string
		if key == pythonRootSuite {
			args = append([]string{"-B", "-m", "unittest", "--verbose"}, p.args...)
		} else if p.runner == "pytest" {
			args = pytestArgs(scratch, job.Revision != nil, p.args)
		} else {
			args = append([]string{"-B", "-m", "unittest", "discover", "--verbose", "-s"}, p.args...)
		}
		return executor.Spec{Executable: h.tools.Python, Args: args, Env: env}, ""
	case key == "rust" || key == "rust-nextest":
		if h.rustTool == nil {
			return executor.Spec{}, toolUnavailable
		}
		cache := p.cargoHome
		if cache == "" {
			cache = filepath.Join(scratch, "cargo-home")
		}
		env := h.rustTool.FetchEnv(cache, filepath.Join(scratch, "cargo-target"), "")
		env["CARGO_NET_OFFLINE"] = "true"
		env["PATH"] = joinPath([]string{h.rustTool.ToolchainDir()}, toolPath)
		args := []string{"test", "--workspace", "--offline"}
		if _, err := os.Stat(filepath.Join(dir, "Cargo.lock")); err == nil {
			args = append(args, "--locked")
		}
		args = append(args, p.args...)
		rust := executor.Spec{Executable: h.rustTool.Cargo(), Args: args, Env: env}
		if key == "rust-nextest" {
			return h.nextestCommand(job, p, scratch, rust)
		}
		return rust, ""
	case key == "maven" || key == "gradle":
		return h.javaCommand(p, scratch)
	default:
		return executor.Spec{}, toolUnavailable
	}
}

func pythonEnv(bin string, tools []string) map[string]string {
	env := nativeEnv(joinPath([]string{bin}, tools))
	env["PYTHONNOUSERSITE"], env["PYTHONDONTWRITEBYTECODE"], env["PYTHONIOENCODING"] = "1", "1", "utf-8"
	return env
}

func pytestArgs(scratch string, peer bool, selection []string) []string {
	args := []string{"-B", "-m", "pytest", "-o", "junit_family=xunit1",
		"--junitxml=" + filepath.Join(scratch, "framework-report")}
	// A single setup error can repeat the full source context in
	// both stdout and JUnit for every affected test.
	if peer {
		args = append(args, "--tb=short")
	}
	return append(args, selection...)
}

func javascriptDependencies(job analysis.Job, module string) bool {
	for _, relative := range depdoc.InstalledTrees(job.Scratch, dependencyExpect(job)) {
		dir := filepath.Dir(filepath.FromSlash(relative))
		if dir != "." && filepath.ToSlash(dir) != module && !strings.HasPrefix(module, filepath.ToSlash(dir)+"/") {
			continue
		}
		root := filepath.Join(job.Snapshot.WorkspaceDir, filepath.FromSlash(relative))
		if info, err := os.Lstat(root); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func (h *Handler) toolPath() []string {
	if h.tools.ToolPath == "" && runtime.GOOS != "windows" {
		return []string{"/usr/bin", "/bin"}
	}
	var dirs []string
	for _, dir := range filepath.SplitList(h.tools.ToolPath) {
		if filepath.IsAbs(dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// Load this checkout before installed packages. Keep the prepared site
// when present and never create an empty search component.
func pythonImports(dir string, source bool, site string) string {
	if !source || !filepath.IsAbs(dir) || strings.ContainsRune(dir, os.PathListSeparator) {
		return site
	}
	root := filepath.Join(dir, "src")
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return site
	}
	if site == "" {
		return root
	}
	return root + string(os.PathListSeparator) + site
}

func joinPath(head, tail []string) string {
	return strings.Join(append(head, tail...), string(os.PathListSeparator))
}

func nativeEnv(path string) map[string]string {
	env := map[string]string{"LANG": "C.UTF-8", "PATH": path}
	if runtime.GOOS == "windows" {
		env["SystemRoot"] = os.Getenv("SystemRoot")
	}
	return env
}

func findTool(dirs []string, name string) string {
	for _, dir := range dirs {
		if p := regularPath(filepath.Join(dir, name), true); p != "" {
			return p
		}
	}
	return ""
}

func (h *Handler) tool(configured, name string) string {
	if configured != "" {
		return regularPath(configured, true)
	}
	return findTool(h.toolPath(), name)
}

// The launcher is fixed text. The validated tool paths, script name and
// arguments remain positional arguments throughout. The marker records that
// the private loopback is ready and the launcher reached the test command.
// The launcher stays process 1 of the PID namespace and runs the test as its
// child: a test that is process 1 sees its own PID as 1, which tests of
// process identity take for init, and the kernel drops signals it has no
// handler for. The explicit exit keeps the test from being the last command,
// which bash and zsh would exec in place of the shell. A test that a signal
// ends leaves 128 plus the signal number as the exit code.
const loopbackLauncher = `"$1" link set dev lo up || exit 125
marker=$2
mount_tool=$3
short_tmp=$4
shift 4
while [ "$1" != -- ]; do
    "$mount_tool" -n -i -t tmpfs -o ro,mode=0555,size=4K tmpfs "$1" || exit 124
    shift
done
shift
if [ -n "$short_tmp" ] && "$mount_tool" -n -i --bind "$TMPDIR" "$short_tmp"; then
    export TMPDIR="$short_tmp" TMP="$short_tmp" TEMP="$short_tmp"
fi
[ -n "$marker" ] || exit 0
: > "$marker" || exit 125
"$@"
exit $?`

// account is the uid and gid a test sees inside the sandbox. The outer user
// namespace maps the platform account to root so the launcher can bring the
// loopback up. A nested user namespace then maps that root back to the
// platform account's own IDs before the test command starts.
type account struct{ uid, gid int }

func (a *account) args(unshare string) []string {
	if a == nil {
		return nil
	}
	return []string{unshare, "--user", "--map-user=" + strconv.Itoa(a.uid), "--map-group=" + strconv.Itoa(a.gid), "--"}
}

// sandbox holds the namespace tools found on the node's tool path.
type sandbox struct {
	unshare, ip, shell, mount string
	drives                    []string
}

// The PID namespace prevents a test's detached children from outliving
// the suite. The launcher is its init and is killed if unshare exits; the
// namespace's other processes go with it.
var namespacePrefix = []string{"--user", "--map-root-user", "--net", "--pid", "--fork", "--kill-child", "--mount", "--propagation", "private", "--mount-proc", "--"}

func (h *Handler) sandbox() (sandbox, bool) {
	if runtime.GOOS != "linux" {
		return sandbox{}, false
	}
	dirs := h.toolPath()
	s := sandbox{unshare: findTool(dirs, "unshare"), ip: findTool(append(dirs, "/usr/sbin", "/sbin"), "ip"), shell: findTool(dirs, "sh")}
	s.mount = findTool(dirs, "mount")
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return sandbox{}, false
	}
	s.drives = windowsDrives(string(info))
	return s, s.unshare != "" && s.ip != "" && s.shell != ""
}

func (s sandbox) spec(spec executor.Spec, args ...string) executor.Spec {
	out := spec
	out.Executable, out.Args = s.unshare, append(append([]string{}, namespacePrefix...), args...)
	out.Redact = append(append([]string{}, spec.Redact...), s.unshare, s.ip, s.shell, spec.Executable)
	return out
}

// Probe the same private mounts and loopback as the test, without running
// repository code. The marker is created only after isolation succeeds.
func (s sandbox) loopbackProbe(spec executor.Spec) executor.Spec {
	probe := s.launch(spec, "codeye-isolation", "", nil)
	probe.Timeout, probe.StdoutLimit, probe.StderrLimit = 10*time.Second, 64<<10, 64<<10
	return probe
}

// accountProbe checks that the namespace root can map itself back to the
// platform account. util-linux unshare before 2.36 has no --map-user.
func (s sandbox) accountProbe(spec executor.Spec, a *account) executor.Spec {
	probe := s.spec(spec, append(a.args(s.unshare), s.ip, "link", "show", "dev", "lo")...)
	probe.Timeout, probe.StdoutLimit, probe.StderrLimit = 10*time.Second, 64<<10, 64<<10
	return probe
}

// command runs spec in the namespaces, as the platform account when a is
// set and as the namespace root otherwise.
func (s sandbox) command(spec executor.Spec, startedPath string, a *account) executor.Spec {
	return s.launch(spec, "codeye-test", startedPath, a)
}

func (s sandbox) launch(spec executor.Spec, name, marker string, a *account) executor.Spec {
	args := []string{s.shell, "-c", loopbackLauncher, name, s.ip, marker, s.mount, s.tempAlias(spec, marker)}
	args = append(args, s.drives...)
	args = append(args, "--")
	if marker != "" {
		args = append(args, a.args(s.unshare)...)
		args = append(args, spec.Executable)
		args = append(args, spec.Args...)
	}
	out := s.spec(spec, args...)
	if s.mount != "" {
		out.Redact = append(out.Redact, s.mount)
	}
	out.Redact = append(out.Redact, s.drives...)
	return out
}

// platformAccount is the worker's own uid and gid.
func platformAccount() *account {
	return &account{uid: os.Getuid(), gid: os.Getgid()}
}

// platformUserName is the platform account's login name, "" when the account
// database does not name the uid.
func platformUserName() string {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return ""
	}
	return u.Username
}

// withAccount names the platform account in USER and LOGNAME, which a
// login shell sets and tests read for the current user, unless the command
// sets them itself.
func withAccount(env map[string]string) {
	if env == nil || runtime.GOOS == "windows" {
		return
	}
	name := platformUserName()
	if name == "" {
		return
	}
	for _, key := range []string{"USER", "LOGNAME"} {
		if _, ok := env[key]; !ok {
			env[key] = name
		}
	}
}

package testexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// noAnalyzers is the inner handler of the dependency wrapper: the test
// task path needs the dependency tasks only.
type noAnalyzers struct{}

func (noAnalyzers) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "none", Version: "1"}
}
func (noAnalyzers) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return nil, nil
}
func (noAnalyzers) Run(context.Context, analysis.Job, analysis.TaskSpec, executor.Runner) analysis.TaskResult {
	return analysis.TaskResult{Status: domain.TaskFailed, Reason: "unknown_task"}
}

// TC-1470: a project's test script names its runner by the bare command
// ("vitest run", "jest"), which npm run finds in node_modules/.bin. The
// dependency task installs the tree with each package manager from the
// public registry, then the native test task and a reproduction run the
// script on it. The download cache was filled before by the resolve that
// wrote the lockfile (for yarn 1 an install with executable links off):
// the links come from the install, whatever filled the cache. It needs the
// network
// and the operator's tools: CODEYE_TEST_DEPS_NETWORK=1, CODEYE_TEST_NODE,
// CODEYE_TEST_NPM, and CODEYE_TEST_YARN and CODEYE_TEST_PNPM for those
// managers.
func TestNativeSuitesFindInstalledRunners(t *testing.T) {
	if os.Getenv("CODEYE_TEST_DEPS_NETWORK") != "1" {
		t.Skip("set CODEYE_TEST_DEPS_NETWORK=1 to install from the npm registry")
	}
	node, npm := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_NPM")
	if node == "" || npm == "" {
		t.Skip("set CODEYE_TEST_NODE and CODEYE_TEST_NPM to the node binary and the npm entry script")
	}
	if resolved, err := filepath.EvalSymlinks(node); err == nil {
		node = resolved
	}
	runners := map[string]struct{ script, dependency, kind, file, body, calc, imports string }{
		"vitest": {"vitest run", `"@vitest/coverage-v8":"3.2.4","vitest":"3.2.4"`, "module", "src/sum.test.ts",
			"import { expect, test } from \"vitest\";\nimport { sum } from \"./sum\";\n\ntest(\"adds\", () => {\n  expect(sum(1, 2)).toBe(3);\n});\n",
			strings.ReplaceAll(clampJS, "function ", "export function "), "import { clamp } from \"./calc.js\";"},
		"jest": {"jest", `"jest":"29.7.0"`, "commonjs", "src/sum.test.js",
			"test(\"adds\", () => {\n  expect(1 + 2).toBe(3);\n});\n",
			clampJS + "\nmodule.exports = { clamp, other };\n", "const { clamp } = require(\"./calc\");"},
	}
	for _, manager := range []string{deps.ManagerNpm, deps.ManagerYarn, deps.ManagerPnpm} {
		for _, runner := range []string{"vitest", "jest"} {
			t.Run(manager+"-"+runner, func(t *testing.T) {
				script := npm
				switch manager {
				case deps.ManagerYarn:
					script = os.Getenv("CODEYE_TEST_YARN")
				case deps.ManagerPnpm:
					script = os.Getenv("CODEYE_TEST_PNPM")
				}
				if script == "" {
					t.Skipf("set CODEYE_TEST_%s to the %s entry script", strings.ToUpper(manager), manager)
				}
				r := runners[runner]
				pkg := `{"name":"installed-runner","private":true,"type":"` + r.kind + `","scripts":{"test":"` + r.script + `"},"devDependencies":{` + r.dependency + `}}` + "\n"
				base := t.TempDir()
				cacheRoot := filepath.Join(base, "cache", "deps")
				lockName, lock := lockfileFor(t, node, manager, script, pkg, filepath.Join(cacheRoot, "javascript", manager))
				files := map[string]string{
					"package.json":  pkg,
					"tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","strict":true,"allowJs":true},"include":["src"]}` + "\n",
					"src/sum.ts":    "export function sum(a: number, b: number): number {\n  return a + b;\n}\n",
					"src/calc.js":   r.calc,
					r.file:          r.body,
					lockName:        lock,
				}
				fx := packtest.NewFixture(t, filepath.Join(base, "fixture"), files, domain.Scope{})
				job := fx.Job
				job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
				job.AllowRepositoryCode, job.AllowDependencyFetch = true, true
				cfg := deps.Config{CacheRoot: cacheRoot, NodeExecutable: node, JSConsumer: true}
				switch manager {
				case deps.ManagerNpm:
					cfg.NpmScript = script
				case deps.ManagerYarn:
					cfg.YarnScript = script
				case deps.ManagerPnpm:
					cfg.PnpmScript = script
				}
				wrapped, err := deps.Wrap(noAnalyzers{}, cfg, deps.JSFetcher{})
				if err != nil {
					t.Fatal(err)
				}
				tools := Config{Node: node, Npm: npm, DependencyCacheRoot: cacheRoot}
				h := New(wrapped, tools)
				ctx := context.Background()
				installed := h.Run(ctx, job, analysis.TaskSpec{Key: "deps.javascript"}, &executor.Executor{})
				if installed.Status != domain.TaskSucceeded {
					t.Fatalf("install: %s/%s", installed.Status, installed.Reason)
				}
				// The runner's executable link stays in the tree and its
				// target is executable.
				workspace := job.Snapshot.WorkspaceDir
				target, err := filepath.EvalSymlinks(filepath.Join(workspace, "node_modules", ".bin", runner))
				if err != nil {
					t.Fatalf("no executable link for %s: %v", runner, err)
				}
				if rel, err := filepath.Rel(workspace, target); err != nil || strings.HasPrefix(rel, "..") {
					t.Fatalf("executable link leaves the workspace copy: %s", target)
				}
				if info, err := os.Stat(target); err != nil || info.Mode().Perm()&0o100 == 0 {
					t.Fatalf("executable link target %s is not executable: %v", target, err)
				}
				got := h.Run(ctx, job, analysis.TaskSpec{Key: jsUnit}, &executor.Executor{})
				if got.Status == domain.TaskUnsupported && got.Reason == isolationUnavailable {
					assertNoTestRun(t, got)
					t.Skip("isolated loopback namespace unavailable")
				}
				if got.Status != domain.TaskSucceeded || len(got.Executions) == 0 {
					var out string
					if n := len(got.Executions); n > 0 {
						res := got.Executions[n-1].Result
						out = string(res.Stdout.Data) + string(res.Stderr.Data)
					}
					t.Fatalf("test execution: %s/%s\n%s", got.Status, got.Reason, out)
				}
				// A reproduction runs the same script on the same tree.
				repro := runReproduction(t, NewReproducer(tools), job, jsRequest("review.reproduce.r01", "expect(clamp(10, 0, 5)).toBe(0);", r.imports), &executor.Executor{})
				if repro.Outcome != Reproduced || repro.Runner != runner {
					t.Fatalf("reproduction: %+v\n%s", repro, lastStdout(repro))
				}
				if _, err := os.Stat(filepath.Join(fx.SourceRoot, "node_modules")); err == nil {
					t.Fatal("node_modules written into the source")
				}
			})
		}
	}
}

// lockfileFor resolves the package with the manager outside the fixture
// and returns the name and content of the lockfile the project would
// commit. The download cache is the one the dependency task uses next.
func lockfileFor(t *testing.T, node, manager, script, pkg, cache string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o600); err != nil {
		t.Fatal(err)
	}
	user, global := filepath.Join(dir, "user.npmrc"), filepath.Join(dir, "global.npmrc")
	for _, f := range []string{user, global} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var args []string
	var name string
	switch manager {
	case deps.ManagerNpm:
		name = "package-lock.json"
		args = []string{"install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "--cache", cache, "--userconfig", user, "--globalconfig", global}
	case deps.ManagerYarn:
		name = "yarn.lock"
		args = []string{"install", "--ignore-scripts", "--no-bin-links", "--non-interactive", "--cache-folder", cache, "--modules-folder", filepath.Join(dir, "nm")}
	case deps.ManagerPnpm:
		name = "pnpm-lock.yaml"
		args = []string{"install", "--lockfile-only", "--ignore-scripts", "--store-dir", cache, "--config.manage-package-manager-versions=false"}
	}
	cmd := exec.Command(node, append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + filepath.Dir(node), "HOME=" + dir, "CI=true", "YARN_IGNORE_PATH=1"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s lockfile: %v\n%s", manager, err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return name, string(b)
}

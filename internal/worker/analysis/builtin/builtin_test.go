package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/errcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/eslint"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/staticcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/tsc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func goPath(t *testing.T) string {
	if p := os.Getenv("CODEYE_TEST_GO"); p != "" {
		return p
	}
	exe := "go"
	if runtime.GOOS == "windows" {
		exe = "go.exe"
	}
	//lint:ignore SA1019 the test needs the toolchain that built it, without PATH search
	p := filepath.Join(runtime.GOROOT(), "bin", exe)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("go toolchain not found (set CODEYE_TEST_GO): %v", err)
	}
	return p
}

type failingRunner struct{}

func (failingRunner) Run(_ context.Context, s executor.Spec) executor.Result {
	return executor.Result{Status: executor.StatusStartFailed, Cleanup: executor.CleanupNotStarted}
}

func reasons(missing []Unavailable) []string {
	var out []string
	for _, m := range missing {
		out = append(out, m.Name+":"+m.Reason)
	}
	return out
}

// cppUnconfigured, pythonUnconfigured, jsUnconfigured and rustUnconfigured
// are the C/C++, Python, JS/TS and Rust analyzers when none of their tool paths is
// set: members that plan unsupported tasks.
var (
	cppUnconfigured    = []string{"cppcheck:not_configured", "clang-tidy:not_configured", "gcc-analyzer:not_configured"}
	pythonUnconfigured = []string{"ruff:not_configured", "mypy:not_configured", "pyright:not_configured", "bandit:not_configured", "import-linter:not_configured"}
	jsUnconfigured     = []string{"eslint:not_configured", "tsc:not_configured", "eslint-typed:not_configured", "dependency-cruiser:not_configured"}
	rustUnconfigured   = []string{"cargo-check:not_configured", "clippy:not_configured", "cargo-doc:not_configured"}
	javaUnconfigured   = []string{"pmd:not_configured", "spotbugs:not_configured"}
)

// withPacks appends the rest of the unconfigured analyzers in catalog order.
func withPacks(r ...string) []string {
	return slices.Concat(r, []string{"errcheck:not_configured"}, cppUnconfigured, pythonUnconfigured, jsUnconfigured, rustUnconfigured, javaUnconfigured, anyMissing)
}

// Start from the same explicit list as the empty node. A partial
// installation must report every other analyzer, in the same order.
func unconfiguredExcept(available ...string) []string {
	all := withPacks("go-vet:not_configured", "staticcheck:not_configured", "gofmt:not_configured")
	return slices.DeleteFunc(all, func(reason string) bool {
		name, _, _ := strings.Cut(reason, ":")
		return slices.Contains(available, name)
	})
}

// Keep the partial-installation check active without the optional binaries.
// The opt-in probes also cover an actual baseline and a node with only
// optional analyzers.
func TestPartialCatalogWithStubTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script tools")
	}
	dir := t.TempDir()
	cfg := Config{ProbeDir: t.TempDir(), Tools: map[string]string{
		"ruff":   fakeTool(t, dir, "ruff", "echo 'ruff 0.16.3'"),
		"lizard": fakeTool(t, dir, "lizard", "echo '1.26.1'"),
	}}
	hs, missing, versions := HandlersWithVersions(t.Context(), cfg, &executor.Executor{})
	if len(hs) != 1 || !slices.Equal(reasons(missing), unconfiguredExcept("ruff", "lizard")) {
		t.Fatalf("partial installation: %d handlers, missing %v", len(hs), reasons(missing))
	}
	if len(versions) != 2 || versions["ruff"] != "0.16.3" || versions["lizard"] != "1.26.1" {
		t.Fatalf("wrong versions for stub tools: %v", versions)
	}
}

func TestHandlersAdvertiseOnlyProbedToolchains(t *testing.T) {
	ctx := context.Background()
	if hs, missing := Handlers(ctx, Config{}, &executor.Executor{}); len(hs) != 0 || !slices.Equal(reasons(missing), unconfiguredExcept()) {
		t.Fatalf("unconfigured: %d %+v", len(hs), missing)
	}
	if hs, missing := Handlers(ctx, Config{GoExecutable: "relative/go"}, &executor.Executor{}); len(hs) != 0 || missing[0].Reason != "invalid_config" {
		t.Fatalf("invalid: %d %+v", len(hs), missing)
	}
	// staticcheck alone is extra depth: without a baseline nothing is advertised.
	if hs, missing := Handlers(ctx, Config{Tools: map[string]string{"staticcheck": filepath.Join(t.TempDir(), "staticcheck")}}, &executor.Executor{}); len(hs) != 0 ||
		!slices.Equal(reasons(missing), withPacks("go-vet:not_configured", "staticcheck:toolchain_not_configured", "gofmt:not_configured")) {
		t.Fatalf("staticcheck without go: %d %+v", len(hs), missing)
	}
	goExe := goPath(t)
	probe := t.TempDir()
	if hs, missing := Handlers(ctx, Config{GoExecutable: goExe, ProbeDir: probe}, failingRunner{}); len(hs) != 0 || missing[0].Reason != "probe_failed" {
		t.Fatalf("probe failure advertised: %d %+v", len(hs), missing)
	}
	hs, missing := Handlers(ctx, Config{GoExecutable: goExe, ProbeDir: probe}, &executor.Executor{})
	if len(hs) != 1 || !slices.Equal(reasons(missing), withPacks("staticcheck:not_configured")) {
		t.Fatalf("real probe: %d %+v", len(hs), missing)
	}
	reg, err := analysis.NewRegistry(hs...)
	if err != nil || len(reg.Infos()) != 1 || reg.Infos()[0].Capability != "analysis:stages" || reg.Infos()[0].Name != pack.CompositeName {
		t.Fatalf("registry: %v %+v", err, reg)
	}
	c, ok := hs[0].(*pack.Composite)
	if !ok {
		t.Fatalf("composite handler is %T", hs[0])
	}
	var ids []string
	for _, d := range c.Descriptors() {
		ids = append(ids, d.ID)
	}
	if !slices.Equal(ids, []string{"go.vet", "go.staticcheck", "go.gofmt", "go.errcheck", "cpp.cppcheck", "cpp.clang_tidy", "cpp.gcc_analyzer", "python.ruff", "python.mypy", "python.pyright", "python.bandit", "python.import_linter", "javascript.eslint", "javascript.tsc", "javascript.eslint_typed", "javascript.dependency_cruiser", "rust.cargocheck", "rust.clippy", "rust.rustdoc", "java.pmd", "java.spotbugs", "any.lizard", "any.jscpd", "any.gitleaks", "any.opengrep"}) {
		t.Fatalf("catalog order %v", ids)
	}
	// A configured staticcheck path that is not a file is invalid: the
	// analyzer stays a member and its tasks report tool_unavailable.
	hs, missing = Handlers(ctx, Config{GoExecutable: goExe, ProbeDir: probe, Tools: map[string]string{"staticcheck": filepath.Join(t.TempDir(), "missing")}}, &executor.Executor{})
	if len(hs) != 1 || !slices.Equal(reasons(missing), withPacks("staticcheck:invalid_config")) {
		t.Fatalf("invalid staticcheck: %d %+v", len(hs), missing)
	}
	// An unknown tool of a newer agent is reported, never run.
	_, missing = Handlers(ctx, Config{GoExecutable: goExe, ProbeDir: probe, Tools: map[string]string{"ruff-next": "/x"}}, &executor.Executor{})
	if !slices.Contains(reasons(missing), "ruff-next:unknown_tool") {
		t.Fatalf("unknown tool: %+v", missing)
	}
	entries, _ := os.ReadDir(probe)
	if len(entries) != 0 {
		var tree []string
		_ = filepath.Walk(probe, func(p string, fi os.FileInfo, err error) error {
			if fi != nil {
				tree = append(tree, p[len(probe):]+" "+fi.Mode().String())
			}
			return nil
		})
		t.Fatalf("probe left files: %v (tree %v)", entries, tree)
	}
}

func TestToolFlagsAndProbes(t *testing.T) {
	if got := ToolFlags(); !slices.Equal(got, []string{"bandit", "cargo", "clang-tidy", "clippy", "cppcheck", "dependency-cruiser", "errcheck", "eslint", "gcc", "gitleaks", "import-linter", "jscpd", "lizard", "mypy", "opengrep", "pmd", "pyright", "ruff", "spotbugs", "staticcheck", "tsc"}) {
		t.Fatalf("flags %v", got)
	}
	tc := fakeRust(t, false)
	all := Probes(Config{GoExecutable: "/go", Tools: map[string]string{"staticcheck": "/sc", "cargo": filepath.Join(tc, "cargo"), "clippy": filepath.Join(tc, "cargo-clippy")}})
	var tools []string
	for _, p := range all {
		tools = append(tools, p.Tool)
	}
	if !slices.Equal(tools, []string{"bandit", "cargo", "clang-tidy", "clippy", "cppcheck", "dependency-cruiser", "errcheck", "eslint", "gcc", "gitleaks", "import-linter", "jscpd", "lizard", "mypy", "opengrep", "pmd", "pyright", "ruff", "spotbugs", "staticcheck", "tsc"}) {
		t.Fatalf("probe tools %v", tools)
	}
	// The C/C++ probes are checked by TestCppAnalyzersAdvertiseOnlyWithTheBaseline,
	// the any-ecosystem probes by TestAnyEcosystemCatalogEntries.
	probes := withoutAny(slices.DeleteFunc(slices.Clone(all), func(p pack.ToolProbe) bool {
		return slices.Contains([]string{"clang-tidy", "cppcheck", "gcc", "errcheck", "pmd", "spotbugs", "dependency-cruiser", "import-linter"}, p.Tool)
	}))
	sc := probes[7]
	if sc.Executable != "/sc" || !slices.Equal(sc.Analyzers, []string{"go.staticcheck"}) || !slices.Equal(sc.Args, []string{"-version"}) || !slices.Equal(sc.Ecosystems, []string{"go"}) {
		t.Fatalf("probes %+v", probes)
	}
	if v, ok := sc.ParseVersion([]byte("staticcheck 2026.2.2 (0.8.2)\n")); !ok || v != "2026.2.2 (0.8.2)" {
		t.Fatalf("version %q %v", v, ok)
	}
	// The Rust pack: cargo and clippy are probed directly, in the rust ecosystem.
	if c := probes[1]; c.Executable != filepath.Join(tc, "cargo") || !slices.Equal(c.Analyzers, []string{"rust.cargocheck", "rust.rustdoc"}) || !slices.Equal(c.Args, []string{"--version"}) || !slices.Equal(c.Ecosystems, []string{"rust"}) || c.Interpreter != "" {
		t.Fatalf("cargo probe %+v", c)
	}
	if v, ok := probes[1].ParseVersion([]byte("cargo 1.99.1 (5f94df478 2026-08-27)\n")); !ok || v != "1.99.1 (5f94df478 2026-08-27)" {
		t.Fatalf("cargo version %q %v", v, ok)
	}
	if c := probes[2]; c.Executable != filepath.Join(tc, "cargo-clippy") || !slices.Equal(c.Analyzers, []string{"rust.clippy"}) {
		t.Fatalf("clippy probe %+v", c)
	}
	// The Python pack: pyright is run by the node toolchain.
	if p := probes[5]; p.Tool != "pyright" || p.Interpreter != "node" || !slices.Equal(p.Analyzers, []string{"python.pyright"}) || !slices.Equal(p.Ecosystems, []string{"python"}) {
		t.Fatalf("pyright probe %+v", p)
	}
	for _, p := range Probes(Config{}) {
		if p.Executable != "" || p.InterpreterExecutable != "" {
			t.Fatalf("unconfigured tool has an executable: %+v", p)
		}
	}
}

// With --staticcheck set (CODEYE_TEST_STATICCHECK), the real probe makes the
// adapter a member and nothing is reported missing.
func TestHandlersProbeRealStaticcheck(t *testing.T) {
	sc := os.Getenv("CODEYE_TEST_STATICCHECK")
	if sc == "" {
		t.Skip("set CODEYE_TEST_STATICCHECK to the staticcheck binary")
	}
	hs, missing := Handlers(context.Background(), Config{GoExecutable: goPath(t), ProbeDir: t.TempDir(), Tools: map[string]string{"staticcheck": sc}}, &executor.Executor{})
	// Only the Go rows are asserted; the other packs' tools are not configured here.
	if len(hs) != 1 || slices.ContainsFunc(missing, func(m Unavailable) bool { return m.Name == "go-vet" || m.Name == "staticcheck" }) {
		t.Fatalf("staticcheck configured: %d %+v", len(hs), missing)
	}
}

func TestModuleCapRecordsOmittedModules(t *testing.T) {
	for _, tc := range []struct {
		d              pack.Descriptor
		plan           pack.PlanFunc
		manifest, file string
	}{
		{govet.Descriptor(), govet.Plan, "go.mod", "main.go"},
		{python.RuffDescriptor(), python.RuffPlan, "pyproject.toml", "main.py"},
		{rustpack.CheckDescriptor(), rustpack.CheckPlan, "Cargo.toml", "src/main.rs"},
		{eslint.Descriptor(), eslint.Plan, "package.json", "index.js"},
	} {
		t.Run(tc.d.Name, func(t *testing.T) {
			job := analysis.Job{Scratch: t.TempDir(), Snapshot: source.Snapshot{Digest: strings.Repeat("a", 64)}}
			for i := 64; i >= 0; i-- {
				for _, file := range []string{tc.manifest, tc.file} {
					job.Snapshot.Manifest.Entries = append(job.Snapshot.Manifest.Entries, source.Entry{Kind: "file", Path: fmt.Sprintf("pkg%02d/%s", i, file), SHA256: job.Snapshot.Digest})
				}
			}
			a, err := pack.NotConfigured(tc.d, tc.plan, pack.ReasonToolNotConfigured)
			if err != nil {
				t.Fatal(err)
			}
			c, err := pack.NewComposite(a)
			if err != nil {
				t.Fatal(err)
			}
			tasks, err := c.PlanTasks(t.Context(), job)
			if err != nil {
				t.Fatal(err)
			}
			if len(tasks) != 65 {
				t.Fatalf("got %d tasks", len(tasks))
			}
			for i, task := range tasks[:64] {
				if task.Module != fmt.Sprintf("pkg%02d", i) {
					t.Fatal(task)
				}
			}
			result := c.Run(t.Context(), job, tasks[64].Spec, nil)
			if result.Status != "unsupported" || result.Reason != "analyzer_module_limit_exceeded" || len(result.Executions) != 0 || len(result.Artifacts) != 1 {
				t.Fatal(result)
			}
			data, err := os.ReadFile(result.Artifacts[0].Path)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := obsdoc.Decode(data, pack.Expect(job, tasks[64].Spec.Key))
			if err != nil || doc.Coverage.Units["not_analyzed"] != 1 || doc.Coverage.ProcessedPaths == nil || len(doc.Coverage.ProcessedPaths) != 0 {
				t.Fatal(doc.Coverage, err)
			}
			var ledger struct {
				Coverage struct {
					Omitted []string `json:"omitted_modules"`
				}
			}
			if err = json.Unmarshal(data, &ledger); err != nil || !slices.Equal(ledger.Coverage.Omitted, []string{"pkg64"}) {
				t.Fatal(ledger, err)
			}
		})
	}
}

func TestTypedToolsRespectSharedModuleOrder(t *testing.T) {
	job := analysis.Job{}
	for i := 0; i < 66; i++ {
		files := []string{"package.json", "lib.ts"}
		if i >= 63 {
			files = append(files, "tsconfig.json")
		}
		for _, f := range files {
			job.Snapshot.Manifest.Entries = append(job.Snapshot.Manifest.Entries, source.Entry{Path: fmt.Sprintf("p%02d/%s", i, f), SHA256: strings.Repeat("a", 64), Kind: "file"})
		}
	}
	roots, omitted, err := jsts.InstallRoots(job.Snapshot.Manifest, job.Scope)
	if err != nil || len(roots) != 64 || roots[63].Dir != "p63" || !slices.Equal(omitted, []string{"p64", "p65"}) {
		t.Fatalf("install roots %d, omitted %v, err %v", len(roots), omitted, err)
	}
	for _, plan := range []pack.PlanFunc{tsc.Plan, eslint.TypedPlan} {
		tasks, err := plan(t.Context(), job)
		if err != nil || len(tasks) != 2 || tasks[0].Module != "p63" || !slices.Equal(tasks[1].OmittedModules, []string{"p64", "p65"}) {
			t.Errorf("typed plan: %+v %v", tasks, err)
		}
	}
}

func TestCompanionModulePlanAndRun(t *testing.T) {
	for _, a := range []pack.Analyzer{(&govet.Handler{}).Analyzer(), &staticcheck.Analyzer{}, &errcheck.Analyzer{}} {
		t.Run(a.Descriptor().Name, func(t *testing.T) { packtest.CheckModuleLimit(t, a, "go.mod", "app.go") })
	}
}

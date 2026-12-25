// Package builtin assembles the analysis handlers a worker may advertise.
// The composite is a pack.Composite of every analyzer of this
// build in catalog order (docs/ANALYZERS.md). An analyzer whose tool is not
// configured, invalid or fails its startup probe is still a member: it plans
// its tasks and reports them unsupported. The capability is advertised only
// when at least one baseline (required) analyzer probed successfully, or
// when the node operator asks for it regardless
// (Config.AdvertiseWithoutBaseline).
package builtin

import (
	"context"
	"errors"
	"slices"
	"sort"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/architecture"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/cpp"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/errcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gitleaks"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gofmtcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/javapack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jscpd"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/lizard"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/staticcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Config comes from the agent hello (go_executable, go_mod_cache,
// analyzer_tools) and the worker's own scratch root.
type Config struct {
	// GoExecutable is the absolute go command (--go); "" disables go vet.
	GoExecutable string
	// GoModCache is an optional absolute offline module cache.
	GoModCache string
	// DependencyCacheRoot is the shared dependency cache the dependency
	// tasks prepare (hello dependencies.cache_root); analyzers read it only
	// for a module whose record says it was prepared.
	DependencyCacheRoot string
	// DependencyPython is the operator's Python interpreter of the
	// dependency fetch (hello dependencies.package_managers.python); mypy
	// asks it for the search paths of a prepared package tree.
	DependencyPython string
	// Tools are absolute paths by name: analyzer tools (--<tool>) and the
	// shared toolchains of the toolchain table (--node), whose names are
	// reserved and never analyzer tool names (docs/ANALYZERS.md#도구-경로).
	Tools map[string]string
	// ProbeDir is an absolute writable directory outside any source tree
	// (e.g. the worker scratch root) used for toolchain probes.
	ProbeDir string
	// ToolPath is the operator's --toolchain-path list (hello tool_path). It
	// is searched, once, for the system linker `cc` of the Rust pack
	// (docs/analyzers/rust.md#rust-환경) and for the C compiler of the Go
	// analyzers' cgo pass (A179). Only the cargo runs and the executions of
	// the cgo pass get its directories on PATH.
	ToolPath string
	// JavaClasspathCatalog pins operator-provided local Java dependencies.
	JavaClasspathCatalog string
	// AdvertiseWithoutBaseline makes the composite available
	// even when no baseline analyzer probed successfully (the service). The
	// analyzers that are not usable keep planning their tasks and report them
	// unsupported, so a run on a node without tools finishes with the gaps
	// recorded instead of waiting for a node that never appears.
	AdvertiseWithoutBaseline bool
	// rustProbes is local to one call of composeVersions.
	rustProbes *rustpack.StartupProbes
}

// Unavailable explains why a known analyzer, a configured toolchain (or the
// whole capability) is not usable on this node.
type Unavailable struct {
	Name   string
	Reason string // not_configured | invalid_config | probe_failed | toolchain_not_configured | toolchain_unavailable | unknown_tool
	Detail string // no secrets, no paths
}

// built is the outcome of configuring one catalog entry.
type built struct {
	analyzer pack.Analyzer // nil when unavailable
	missing  *Unavailable
	stub     string // pack reason when analyzer is nil
	version  string // startup probe version when analyzer is set
}

// buildFunc configures one analyzer. goh is the go toolchain (nil when --go
// is unset or invalid); toolchains are the validated handles of every
// toolchain the descriptor lists (builtin checked them before the call).
type buildFunc func(ctx context.Context, cfg Config, runner executor.Runner, goh *govet.Handler, toolchains map[string]pack.Toolchain) built

// entry is one analyzer of this build. Catalog order is plan order.
type entry struct {
	desc  pack.Descriptor
	plan  pack.PlanFunc
	build buildFunc
}

// catalog lists the analyzers of this build in plan order: per ecosystem the
// baseline analyzer first, then extra depth. Packs append their entries in
// their own section; nothing else in this package changes per pack.
func catalog() []entry {
	return []entry{
		// Go (baseline go vet, extra depth Staticcheck and gofmt).
		{desc: govet.Descriptor(), plan: govet.Plan, build: buildGoVet},
		{desc: staticcheck.Descriptor(), plan: staticcheck.Plan, build: buildStaticcheck},
		{desc: gofmtcheck.Descriptor(), plan: gofmtcheck.Plan, build: buildGoFmt},
		{desc: errcheck.Descriptor(), plan: errcheck.Plan, build: buildErrcheck},
		// C/C++ (baseline cppcheck, extra depth clang-tidy with the Clang
		// Static Analyzer).
		{desc: cpp.CppcheckDescriptor(), plan: cpp.PlanCppcheck, build: buildCppcheck},
		{desc: cpp.ClangTidyDescriptor(), plan: cpp.PlanClangTidy, build: buildClangTidy},
		{desc: cpp.GCCAnalyzerDescriptor(), plan: cpp.PlanGCCAnalyzer, build: buildGCCAnalyzer},
		// Python (baseline ruff; mypy, pyright and bandit extra depth).
		{desc: python.RuffDescriptor(), plan: python.RuffPlan, build: buildRuff},
		{desc: python.MypyDescriptor(), plan: python.MypyPlan, build: buildMypy},
		{desc: python.PyrightDescriptor(), plan: python.PyrightPlan, build: buildPyright},
		{desc: python.BanditDescriptor(), plan: python.BanditPlan, build: buildBandit},
		{desc: architecture.Descriptor(architecture.ImportLinter), plan: architecture.PlanImportLinter, build: buildImportLinter},
		// JavaScript/TypeScript (baseline ESLint, extra depth tsc and
		// type-aware ESLint; javascript.go, docs/ANALYZERS.md).
		eslintEntry(), tscEntry(), eslintTypedEntry(),
		{desc: architecture.Descriptor(architecture.DependencyCruiser), plan: architecture.PlanDependencyCruiser, build: buildDependencyCruiser},
		// Rust (baseline cargo check, extra depth clippy).
		{desc: rustpack.CheckDescriptor(), plan: rustpack.CheckPlan, build: buildCargoCheck},
		{desc: rustpack.ClippyDescriptor(), plan: rustpack.ClippyPlan, build: buildClippy},
		{desc: rustpack.DocDescriptor(), plan: rustpack.DocPlan, build: buildRustdoc},
		{desc: javapack.Descriptor(javapack.PMD), plan: javapack.PlanPMD, build: buildPMD},
		{desc: javapack.Descriptor(javapack.SpotBugs), plan: javapack.PlanSpotBugs, build: buildSpotBugs},
		// Any ecosystem (extra depth: complexity, duplication, secrets,
		// intra-file taint rules).
		{desc: lizard.Descriptor(), plan: lizard.Plan, build: buildLizard},
		{desc: jscpd.Descriptor(), plan: jscpd.Plan, build: buildJscpd},
		{desc: gitleaks.Descriptor(), plan: gitleaks.Plan, build: buildGitleaks},
		{desc: opengrep.Descriptor(), plan: opengrep.Plan, build: buildOpengrep},
	}
}

// AnalyzerInfo is the static identity of one analyzer of this build, for
// callers that list what a missing tool costs (codeye up).
type AnalyzerInfo struct {
	ID, Name string
	// Ecosystem is a language ecosystem (cpp, go, java, javascript, python,
	// rust) or "any".
	Ecosystem string
	// Tool is the tool name (the agent flag; "go" is the Go toolchain) and
	// Toolchains the shared toolchains it also needs (for example node).
	Tool       string
	Toolchains []string
	Required   bool
	// Purpose is the descriptor's purpose ("" for diagnostics, metrics,
	// secrets).
	Purpose string
}

// Analyzers lists the analyzers of this build in plan order.
func Analyzers() []AnalyzerInfo {
	var out []AnalyzerInfo
	for _, e := range catalog() {
		d := e.desc
		out = append(out, AnalyzerInfo{ID: d.ID, Name: d.Name, Ecosystem: d.Ecosystem, Tool: d.Tool, Toolchains: slices.Clone(d.Toolchains), Required: d.Required, Purpose: d.Purpose})
	}
	return out
}

// ToolFlags are the agent flag names (--<tool>) of this build's analyzer
// tools, sorted; "go" is the separate --go toolchain flag and the shared
// toolchains are ToolchainFlags.
func ToolFlags() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range catalog() {
		if t := e.desc.Tool; t != "go" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

func unavailable(name, reason, detail, stub string) built {
	return built{missing: &Unavailable{Name: name, Reason: reason, Detail: detail}, stub: stub}
}

// prober is an analyzer with a startup version probe: every configured
// analyzer except go vet, whose handler is wrapped as a pack member.
type prober interface {
	pack.Analyzer
	Probe(ctx context.Context, runner executor.Runner, dir string) (string, error)
}

// probeBuilt finishes building analyzer a, configured with err: a
// configuration error makes it invalid_config; without a runner or probe
// directory, or when its version probe fails, it is probe_failed.
func probeBuilt(ctx context.Context, cfg Config, runner executor.Runner, name string, a prober, err error) built {
	if err != nil {
		return unavailable(name, "invalid_config", err.Error(), pack.ReasonToolUnavailable)
	}
	if runner == nil || cfg.ProbeDir == "" {
		return unavailable(name, "probe_failed", "no runner or probe dir", pack.ReasonToolUnavailable)
	}
	var v string
	if rust, ok := a.(*rustpack.Analyzer); ok && cfg.rustProbes != nil {
		v, err = rust.ProbeStartup(ctx, runner, cfg.ProbeDir, cfg.rustProbes)
	} else {
		v, err = a.Probe(ctx, runner, cfg.ProbeDir)
	}
	if err != nil {
		return unavailable(name, "probe_failed", err.Error(), pack.ReasonToolUnavailable)
	}
	return built{analyzer: a, version: v}
}

func buildGoVet(ctx context.Context, cfg Config, runner executor.Runner, goh *govet.Handler, _ map[string]pack.Toolchain) built {
	if cfg.GoExecutable == "" {
		return unavailable(govet.HandlerName, "not_configured", "", pack.ReasonToolNotConfigured)
	}
	if goh == nil {
		detail := "go toolchain is invalid"
		if _, err := govet.New(govet.Config{GoExecutable: cfg.GoExecutable, GoModCache: cfg.GoModCache, DependencyCacheRoot: cfg.DependencyCacheRoot}); err != nil {
			detail = err.Error()
		}
		return unavailable(govet.HandlerName, "invalid_config", detail, pack.ReasonToolUnavailable)
	}
	if runner == nil || cfg.ProbeDir == "" {
		return unavailable(govet.HandlerName, "probe_failed", "no runner or probe dir", pack.ReasonToolUnavailable)
	}
	v, err := goh.Probe(ctx, runner, cfg.ProbeDir)
	if err != nil {
		return unavailable(govet.HandlerName, "probe_failed", err.Error(), pack.ReasonToolUnavailable)
	}
	return built{analyzer: goh.Analyzer(), version: v}
}

func buildStaticcheck(ctx context.Context, cfg Config, runner executor.Runner, goh *govet.Handler, _ map[string]pack.Toolchain) built {
	exe := cfg.Tools[staticcheck.Tool]
	switch {
	case exe == "":
		return unavailable(staticcheck.Name, "not_configured", "", pack.ReasonToolNotConfigured)
	case goh == nil:
		// staticcheck loads packages through the go command.
		return unavailable(staticcheck.Name, "toolchain_not_configured", "staticcheck needs --go", pack.ReasonToolchainNotConfigured)
	}
	a, err := staticcheck.New(staticcheck.Config{Executable: exe, Go: goh})
	return probeBuilt(ctx, cfg, runner, staticcheck.Name, a, err)
}

func buildErrcheck(ctx context.Context, cfg Config, runner executor.Runner, goTool *govet.Handler, _ map[string]pack.Toolchain) built {
	if cfg.Tools[errcheck.Name] == "" {
		return unavailable(errcheck.Name, "not_configured", "", pack.ReasonToolNotConfigured)
	}
	if goTool == nil {
		return unavailable(errcheck.Name, "toolchain_not_configured", "errcheck needs --go", pack.ReasonToolchainNotConfigured)
	}
	a, err := errcheck.New(cfg.Tools[errcheck.Name], goTool)
	return probeBuilt(ctx, cfg, runner, errcheck.Name, a, err)
}

func buildGoFmt(_ context.Context, cfg Config, _ executor.Runner, goh *govet.Handler, _ map[string]pack.Toolchain) built {
	if cfg.GoExecutable == "" {
		return unavailable(gofmtcheck.Name, "not_configured", "", pack.ReasonToolNotConfigured)
	}
	if goh == nil {
		return unavailable(gofmtcheck.Name, "invalid_config", "invalid Go toolchain", pack.ReasonToolUnavailable)
	}
	a, err := gofmtcheck.New(cfg.GoExecutable)
	if err != nil {
		return unavailable(gofmtcheck.Name, "invalid_config", err.Error(), pack.ReasonToolUnavailable)
	}
	return built{analyzer: a}
}

// Handlers probes the configured tools through runner and returns the
// handlers that may be offered (the analyzer composite, if a baseline
// analyzer is usable or Config.AdvertiseWithoutBaseline is set) and the
// analyzers that are not usable.
func Handlers(ctx context.Context, cfg Config, runner executor.Runner) ([]analysis.Handler, []Unavailable) {
	hs, missing, _ := HandlersWithVersions(ctx, cfg, runner)
	return hs, missing
}

// HandlersWithVersions is Handlers plus the version every usable analyzer
// (by analyzer name) and shared toolchain (by tool name) reported to its
// startup probe: the tool facts of the analysis input key (A97). An
// unusable tool is in the missing list instead.
func HandlersWithVersions(ctx context.Context, cfg Config, runner executor.Runner) ([]analysis.Handler, []Unavailable, map[string]string) {
	h, missing, versions, err := composeVersions(ctx, cfg, runner, catalog())
	var out []analysis.Handler
	if err == nil && h != nil {
		out = append(out, h)
	}
	// One capability has one handler. A composite that is advertised although
	// no baseline analyzer is usable would only record unsupported tasks, so a
	// test build's fixture handler takes the capability in that case.
	// Production builds have no fixture handler.
	if fixtures := fixtureHandlers(); len(fixtures) > 0 && (len(out) == 0 || noBaseline(missing)) {
		return fixtures, missing, versions
	}
	return out, missing, versions
}

// noBaseline reports whether every required analyzer is among the unusable ones.
func noBaseline(missing []Unavailable) bool {
	unusable := map[string]bool{}
	for _, m := range missing {
		unusable[m.Name] = true
	}
	required := 0
	for _, e := range catalog() {
		if !e.desc.Required {
			continue
		}
		required++
		if !unusable[e.desc.Name] {
			return false
		}
	}
	return required > 0
}

// ErrNoBaseline: no required analyzer is usable, so the node must not
// offer an analysis (a lease would only produce unsupported tasks).
var ErrNoBaseline = errors.New("no baseline analyzer is usable")

// Composite builds the analyzer composite. A go toolchain that is set
// but invalid disables every Go analyzer; a shared toolchain that is not
// configured or fails its probe disables the analyzers that need it.
func Composite(ctx context.Context, cfg Config, runner executor.Runner) (*pack.Composite, []Unavailable, error) {
	return compose(ctx, cfg, runner, catalog())
}

// goHandler is the go toolchain handle of cfg, nil when --go is unset or
// invalid.
func goHandler(cfg Config) *govet.Handler {
	if cfg.GoExecutable == "" {
		return nil
	}
	h, err := govet.New(govet.Config{GoExecutable: cfg.GoExecutable, GoModCache: cfg.GoModCache, DependencyCacheRoot: cfg.DependencyCacheRoot, ToolPath: cfg.ToolPath})
	if err != nil {
		return nil
	}
	return h
}

func compose(ctx context.Context, cfg Config, runner executor.Runner, entries []entry) (*pack.Composite, []Unavailable, error) {
	c, missing, _, err := composeVersions(ctx, cfg, runner, entries)
	return c, missing, err
}

func composeVersions(ctx context.Context, cfg Config, runner executor.Runner, entries []entry) (*pack.Composite, []Unavailable, map[string]string, error) {
	versions := map[string]string{}
	cfg.rustProbes = &rustpack.StartupProbes{}
	goh := goHandler(cfg)
	// Shared toolchains are validated once, before any analyzer is built.
	states, missing := validateToolchains(ctx, cfg, runner)
	known := map[string]bool{}
	for _, tc := range toolchainTable() {
		known[tc.name] = true
	}
	var members []pack.Analyzer
	baseline := false
	for _, e := range entries {
		known[e.desc.Tool] = true
		b, handles := gateToolchains(e.desc, cfg, states)
		if b == nil {
			r := e.build(ctx, cfg, runner, goh, handles)
			b = &r
		}
		if b.missing != nil {
			missing = append(missing, *b.missing)
		}
		if b.analyzer != nil {
			versions[e.desc.Name] = b.version
			members = append(members, b.analyzer)
			baseline = baseline || e.desc.Required
			continue
		}
		stub, err := pack.NotConfigured(e.desc, e.plan, b.stub)
		if err != nil {
			return nil, missing, versions, err
		}
		members = append(members, stub)
	}
	var unknown []string
	for tool, p := range cfg.Tools {
		if p != "" && !known[tool] {
			unknown = append(unknown, tool)
		}
	}
	sort.Strings(unknown)
	for _, tool := range unknown {
		missing = append(missing, Unavailable{Name: tool, Reason: "unknown_tool"})
	}
	if !baseline && !cfg.AdvertiseWithoutBaseline {
		return nil, missing, versions, ErrNoBaseline
	}
	for name, st := range states {
		if st.ok {
			versions[name] = st.handle.Version
		}
	}
	c, err := pack.NewComposite(members...)
	return c, missing, versions, err
}

// Probes are the env.discover version probes of this build's analyzer
// tools other than the go toolchain (which discovery observes as a
// runtime): one per tool, not_probed when the operator configured no path.
// A tool run by an interpreter toolchain carries that toolchain's path.
func Probes(cfg Config) []pack.ToolProbe {
	return javaProbes(cfg, guardRustProbes(cfg, probesOf(cfg, catalog())))
}

func probesOf(cfg Config, entries []entry) []pack.ToolProbe {
	byTool := map[string]*pack.ToolProbe{}
	var order []string
	for _, e := range entries {
		d := e.desc
		if d.Tool == "go" {
			continue
		}
		p := byTool[d.Tool]
		if p == nil {
			p = &pack.ToolProbe{Tool: d.Tool, Executable: cfg.Tools[d.Tool], Args: append([]string{}, d.VersionArgs...), ParseVersion: d.ParseVersion}
			if d.Interpreter != "" {
				p.Interpreter, p.InterpreterExecutable = d.Interpreter, cfg.Tools[d.Interpreter]
			}
			byTool[d.Tool] = p
			order = append(order, d.Tool)
		}
		p.Analyzers = append(p.Analyzers, d.ID)
		p.Ecosystems = append(p.Ecosystems, d.Ecosystem)
	}
	sort.Strings(order)
	out := make([]pack.ToolProbe, 0, len(order))
	for _, t := range order {
		p := byTool[t]
		sort.Strings(p.Analyzers)
		sort.Strings(p.Ecosystems)
		p.Ecosystems = slices.Compact(p.Ecosystems)
		out = append(out, *p)
	}
	return out
}

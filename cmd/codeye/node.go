package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/cpp"
	analyzerpack "github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	workerrun "github.com/jihoon22-lee/CODEYE/internal/worker/run"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// runNode handles `codeye agent` and `codeye worker`. main.go calls it
// before the control-plane commands; ok=false means "not a node command".
func runNode(ctx context.Context, args []string, out, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "agent":
		return runAgent(ctx, args[1:], stderr), true
	case "worker":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "codeye worker takes no options (started by codeye agent)")
			return 2, true
		}
		return runWorker(ctx, os.Stdin, os.Stdout, stderr), true
	}
	return 0, false
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// newAgent builds the agent runAgent starts (tests read the configuration).
var newAgent = agent.New

func runAgent(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	// Do not echo rejected arguments: they may contain credentials.
	fs.SetOutput(io.Discard)
	var roots, gitHosts, modelRoots, codeRoots, storageQuota, protectedDirs multiFlag
	modelExe := fs.String("opencode", "", "")
	modelName := fs.String("model", "", "")
	modelRelay := fs.String("model-relay-file", "", "")
	// The provider API key is read by workers from this file at each model
	// call; it is never an argument (docs/REVIEW.md#모델-설정).
	modelCredential := fs.String("model-credential-file", "", "")
	modelConfig := fs.String("model-config-file", "", "")
	modelInstance := fs.String("model-instance-config", "", "")
	modelTimeout := fs.Duration("model-timeout", opencode.DefaultTimeout, "")
	// The reasoning effort of every review call and the per-role settings
	// (a JSON object of agent.model.roles; docs/REVIEW.md#역할별-모델-설정).
	modelEffort := fs.String("model-effort", "", "")
	modelRoles := fs.String("model-roles", "", "")
	// The read-only exploration of the exploring roles and its budget (a
	// JSON object of agent.model.explore_budget; docs/REVIEW.md#모델-직접-읽기).
	modelExplore := fs.Bool("model-explore", false, "")
	// The service's copy of OpenCode is not used (docs/OPERATIONS.md#opencode-판-고정):
	// review steps carry opencode_copy_unused.
	modelCopyUnused := fs.Bool("opencode-copy-unused", false, "")
	// How the calls reach the provider's credential: the service account's
	// own OpenCode login (store: its data directory; home: its whole OpenCode
	// home), docs/REVIEW.md#opencode-로그인-방식. The data directory defaults to the
	// account's own.
	openCodeLogin := fs.String("opencode-login", "", "")
	openCodeDataDir := fs.String("opencode-data-dir", "", "")
	modelExploreBudget := fs.String("model-explore-budget", "", "")
	// The review's comparison options (docs/REVIEW.md#조사-분리와-보충-후보).
	modelSplit := fs.Bool("model-investigation-split", false, "")
	modelPerspectives := fs.Bool("model-investigation-perspectives", false, "")
	modelMap := fs.Bool("model-repository-map", false, "")
	modelSupplements := fs.Bool("model-review-supplements", false, "")
	// The review path (docs/REVIEW.md#검토-경로): auto (the default), excerpt or direct.
	modelReviewPath := fs.String("model-review-path", "", "")
	// The direct path's recheck of static analysis results
	// (docs/REVIEW.md#정적-분석-결과-다시-확인): on unless turned off.
	modelRecheckStaticOff := fs.Bool("model-recheck-static-off", false, "")
	reviewMaxCalls := fs.Int("review-max-calls", review.DefaultMaxCalls, "")
	reviewParallel := fs.Int("review-parallel", review.DefaultParallel, "")
	reviewRequestBytes := fs.Int("review-request-bytes", review.DefaultRequestBytes, "")
	reviewOutputTokens := fs.Int("review-output-tokens", review.DefaultOutputTokens, "")
	fs.Var(&modelRoots, "model-source-root", "")
	// The repository-code grant (docs/ANALYZERS.md#저장소-코드-실행-허가) is a node operator setting
	// per local source root, like the model-source grant; nothing in a run
	// or its snapshot can raise it.
	fs.Var(&codeRoots, "repo-code-source-root", "")
	// The service: each project's own analysis choices (send source to
	// the model, run build scripts) decide instead of the two per-root grants.
	projectPolicy := fs.Bool("project-analysis-policy", false, "")
	// A local project folder holding one of these directories is refused.
	fs.Var(&protectedDirs, "protected-dir", "")
	controller := fs.String("controller", "", "")
	stateDir := fs.String("state-dir", "", "")
	name := fs.String("name", "", "")
	tokenFile := fs.String("enroll-token-file", "", "")
	workers := fs.Int("workers", 1, "")
	autoscale := fs.Bool("autoscale", false, "")
	maxWorkers := fs.Int("max-workers", 2, "")
	// 0: the agent shares the CPUs among the workers (agent.DefaultAnalyzerSlots).
	analyzerSlots := fs.Int("analyzer-slots", 0, "")
	toolPath := fs.String("toolchain-path", "/usr/bin:/bin", "")
	javaClasspath := fs.String("java-classpath-catalog", "", "")
	git := fs.String("git", "", "")
	// A Git host token file (the service's GitHub token): workers read it
	// for a fetch of its host; the token is never an argument.
	gitCredential := fs.String("git-credential-file", "", "")
	gitUserCredentials := fs.String("git-user-credential-dir", "", "")
	controllerSources := fs.Bool("controller-sources", false, "")
	controllerRecord := fs.String("controller-record", "", "")
	goExe := fs.String("go", "", "")
	goModCache := fs.String("go-mod-cache", "", "")
	// Each project's Go build cache kept between analyses (A105).
	goBuildCache := fs.Bool("go-build-cache", true, "")
	goBuildCacheMax := fs.Int64("go-build-cache-max-bytes", 0, "")
	// Dependency fetching (docs/ARCHITECTURE.md#의존성-준비): the operator's
	// switch, the shared cache, the Go registry and the budgets.
	depFetch := fs.Bool("dependency-fetch", false, "")
	depCache := fs.String("dependency-cache-dir", "", "")
	goProxy := fs.String("go-proxy", "", "")
	goSumDB := fs.String("go-sumdb", "", "")
	goPrivate := fs.String("go-private", "", "")
	goNoProxy := fs.String("go-noproxy", "", "")
	goNoSumDB := fs.String("go-nosumdb", "", "")
	depTimeout := fs.Duration("dependency-timeout", 0, "")
	depTotal := fs.Duration("dependency-total-timeout", 0, "")
	depMax := fs.Int64("dependency-max-bytes", 0, "")
	npmRegistry := fs.String("npm-registry", "", "")
	// Package managers of the dependency fetch (--npm, --pnpm, --yarn,
	// --python, --uv; deps.ManagerFlags) and the Python package index.
	managerFlags := map[string]*string{}
	for _, name := range deps.ManagerFlags() {
		managerFlags[name] = fs.String(name, "", "")
	}
	pipIndex := fs.String("pip-index-url", "", "")
	// The Chromium of the isolated space (docs/OPERATIONS.md#앱-화면-시험의-브라우저).
	browserExe := fs.String("browser", "", "")
	mavenRepository := fs.String("maven-repository-url", "", "")
	var testSettings workerproto.TestSettings
	fs.StringVar(&testSettings.GoRun, "test-go-run", "", "")
	fs.BoolVar(&testSettings.GoRace, "test-go-race", false, "")
	fs.StringVar(&testSettings.MavenRepository, "test-maven-repository", "", "")
	fs.StringVar(&testSettings.GradleHome, "test-gradle-home", "", "")
	// Offline mode and the internal CA (docs/OPERATIONS.md#오프라인-모드).
	offline := fs.Bool("offline", false, "")
	caBundle := fs.String("ca-bundle", "", "")
	// One flag per analyzer tool of this build (--staticcheck PATH) and per
	// shared toolchain (--node PATH, docs/ANALYZERS.md#도구-경로). Both travel in the hello's
	// analyzer_tools map; toolchain names are reserved there.
	toolFlags := map[string]*string{}
	for _, tool := range append(builtin.ToolFlags(), builtin.ToolchainFlags()...) {
		toolFlags[tool] = fs.String(tool, "", "")
	}
	// mypy and pyright are alternative Python type checkers (docs/ANALYZERS.md#타입-검사기-선택):
	// configuring both runs both only when the operator says so.
	bothTypeCheckers := fs.Bool("python-both-type-checkers", false, "")
	// The service: take analysis work even without a usable baseline
	// analyzer; the tasks of unusable tools are recorded unsupported.
	advertiseAlways := fs.Bool("advertise-without-baseline", false, "")
	fs.Var(&roots, "source-root", "")
	fs.Var(&gitHosts, "git-host", "")
	// Storage quota (docs/OPERATIONS.md#저장-영역과-상한): AREA=BYTES for snapshot, workspace,
	// cache and logs; areas at their limit refuse new claims for this node.
	fs.Var(&storageQuota, "storage-quota", "")
	storageLogDir := fs.String("storage-log-dir", "", "")
	// Periodic retention of this node's data (docs/OPERATIONS.md#보존-정리).
	retentionMode := fs.String("retention-mode", agent.RetentionReport, "")
	retentionEvery := fs.Duration("retention-every", agent.DefaultRetentionEvery, "")
	retentionOlderThan := fs.Duration("retention-older-than", agent.DefaultRetentionOlderThan, "")
	flagsDefined(fs)
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *controller == "" || *stateDir == "" {
		fmt.Fprintln(stderr, "invalid agent options; use codeye --help")
		return agent.ExitUsage
	}
	if !review.ValidMaxCalls(*reviewMaxCalls) {
		fmt.Fprintln(stderr, "invalid --review-max-calls; expected 15..2013 (default 99)")
		return agent.ExitUsage
	}
	if *analyzerSlots < 0 || *analyzerSlots > agent.MaxAnalyzerSlots {
		fmt.Fprintf(stderr, "invalid --analyzer-slots; expected 1..%d (default: CPUs / workers, at most 4)\n", agent.MaxAnalyzerSlots)
		return agent.ExitUsage
	}
	if *goBuildCacheMax < 0 {
		fmt.Fprintln(stderr, "invalid --go-build-cache-max-bytes; expected 0 (default limit) or more")
		return agent.ExitUsage
	}
	if !review.ValidParallel(*reviewParallel) {
		fmt.Fprintf(stderr, "invalid --review-parallel; expected 1..%d (default %d)\n", review.MaxParallel, review.DefaultParallel)
		return agent.ExitUsage
	}
	if !review.ValidRequestBytes(*reviewRequestBytes) {
		fmt.Fprintf(stderr, "invalid --review-request-bytes; expected %d..%d (default %d)\n", review.MinRequestBytes, review.MaxRequestBytes, review.DefaultRequestBytes)
		return agent.ExitUsage
	}
	if !review.ValidOutputTokens(*reviewOutputTokens) {
		fmt.Fprintf(stderr, "invalid --review-output-tokens; expected %d..%d (default %d)\n", review.MinOutputTokens, review.MaxOutputTokens, review.DefaultOutputTokens)
		return agent.ExitUsage
	}
	if len(testSettings.GoRun) > 512 || strings.ContainsAny(testSettings.GoRun, "\x00\r\n") {
		fmt.Fprintln(stderr, "invalid --test-go-run; expected one line of at most 512 bytes")
		return agent.ExitUsage
	}
	for _, path := range []string{testSettings.MavenRepository, testSettings.GradleHome} {
		if path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path) {
			fmt.Fprintln(stderr, "invalid test cache directory; expected an absolute, clean path")
			return agent.ExitUsage
		}
	}
	// --autoscale starts with zero workers and follows controller
	// commands; it excludes an explicit --workers (legacy static mode, the
	// default). --max-workers only applies to --autoscale.
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if (*autoscale && explicit["workers"]) || (!*autoscale && explicit["max-workers"]) {
		fmt.Fprintln(stderr, "--autoscale [--max-workers N] and --workers N are mutually exclusive")
		return agent.ExitUsage
	}
	if *autoscale {
		*workers = 0
	}
	abs, err := filepath.Abs(*stateDir)
	if err != nil {
		fmt.Fprintln(stderr, "invalid --state-dir")
		return agent.ExitUsage
	}
	mapping := map[string]string{}
	for _, r := range roots {
		id, path, ok := strings.Cut(r, "=")
		if !ok || id == "" || path == "" {
			fmt.Fprintln(stderr, "invalid --source-root; expected ID=/absolute/path")
			return agent.ExitUsage
		}
		mapping[strings.ToLower(id)] = filepath.Clean(path)
	}
	approved := map[string]bool{}
	for _, id := range modelRoots {
		approved[id] = true
	}
	codeApproved := map[string]bool{}
	for _, id := range codeRoots {
		codeApproved[id] = true
	}
	limits := map[string]int64{}
	for _, q := range storageQuota {
		area, n, err := quota.ParseLimit(q)
		if err != nil || limits[area] != 0 {
			fmt.Fprintln(stderr, "invalid --storage-quota; expected AREA=BYTES once per area (snapshot, workspace, cache, logs)")
			return agent.ExitUsage
		}
		limits[area] = n
	}
	tools := map[string]string{}
	for tool, v := range toolFlags {
		if *v != "" {
			tools[tool] = *v
		}
	}
	if both := tools[python.MypyTool] != "" && tools[python.PyrightTool] != ""; both != *bothTypeCheckers {
		if both {
			fmt.Fprintln(stderr, "--mypy and --pyright are alternative type checkers; add --python-both-type-checkers to run both")
		} else {
			fmt.Fprintln(stderr, "--python-both-type-checkers needs both --mypy and --pyright")
		}
		return agent.ExitUsage
	}
	cfg := agent.Config{
		ControllerURL: *controller, StateDir: abs, Name: *name, EnrollTokenFile: *tokenFile,
		SourceRoots: mapping, Workers: *workers, Autoscale: *autoscale, MaxWorkers: *maxWorkers, AnalyzerSlots: *analyzerSlots,
		ToolPath: *toolPath, JavaClasspathCatalog: *javaClasspath, GitExecutable: *git, GitHosts: gitHosts, GitCredentialFile: *gitCredential, GitUserCredentialDir: *gitUserCredentials, GoExecutable: *goExe, GoModCache: *goModCache, AnalyzerTools: tools,
		ModelExecutable: *modelExe, ModelName: *modelName, ModelRelayFile: *modelRelay, ModelCredentialFile: *modelCredential, ModelTimeout: *modelTimeout, ModelSourceRoots: approved, ReviewMaxCalls: *reviewMaxCalls, ReviewParallel: *reviewParallel,
		ReviewRequestBytes: *reviewRequestBytes, ReviewOutputTokens: *reviewOutputTokens, ModelEffort: *modelEffort, ModelExplore: *modelExplore, ModelCopyUnused: *modelCopyUnused,
		ModelReviewOptions:        opencode.ReviewOptions{InvestigationSplit: *modelSplit, InvestigationPerspectives: *modelPerspectives, RepositoryMap: *modelMap, ReviewSupplements: *modelSupplements},
		RepositoryCodeSourceRoots: codeApproved,
		StorageQuota:              limits,
		StorageLogDir:             *storageLogDir,
		RetentionMode:             *retentionMode,
		RetentionEvery:            *retentionEvery,
		RetentionOlderThan:        *retentionOlderThan,
		GoBuildCache:              *goBuildCache,
		GoBuildCacheMaxBytes:      *goBuildCacheMax,
		Log:                       stderr,
	}
	cfg.ModelConfigFile = *modelConfig
	cfg.ModelReviewPath = opencode.NormalReviewPath(*modelReviewPath)
	cfg.ModelRecheckStaticOff = *modelRecheckStaticOff
	cfg.ModelOpenCodeLogin, cfg.ModelOpenCodeDataDir = *openCodeLogin, *openCodeDataDir
	switch *openCodeLogin {
	case executor.LoginStore:
		if cfg.ModelOpenCodeDataDir == "" {
			cfg.ModelOpenCodeDataDir = instanceModelEnv().OpenCodeDataHome()
		}
	case executor.LoginHome:
		cfg.ModelOpenCodeHome = instanceModelEnv().Home
	}
	if *modelRoles != "" {
		if err := domain.DecodeStrict([]byte(*modelRoles), &cfg.ModelRoles); err != nil {
			fmt.Fprintln(stderr, "invalid --model-roles: expected a JSON object of review roles to {effort, model, output_tokens, timeout_seconds, explore}")
			return agent.ExitUsage
		}
	}
	if *modelExploreBudget != "" {
		if err := domain.DecodeStrict([]byte(*modelExploreBudget), &cfg.ModelExploreBudget); err != nil {
			fmt.Fprintln(stderr, "invalid --model-explore-budget: expected a JSON object {tool_calls, bytes, read_lines, read_bytes, grace}")
			return agent.ExitUsage
		}
	}
	if testSettings != (workerproto.TestSettings{}) {
		cfg.Tests = &testSettings
	}
	if *modelInstance != "" {
		cfg.ModelSettings = localModelSettings(*modelInstance, filepath.Dir(abs), instanceModelEnv())
	}
	cfg.AdvertiseWithoutBaseline = *advertiseAlways
	cfg.DependencyFetch, cfg.DependencyCacheDir, cfg.GoProxy = *depFetch, *depCache, *goProxy
	cfg.GoSumDB, cfg.GoPrivate, cfg.GoNoProxy, cfg.GoNoSumDB = *goSumDB, *goPrivate, *goNoProxy, *goNoSumDB
	cfg.DependencyTimeout, cfg.DependencyTotalTimeout, cfg.DependencyMaxBytes = *depTimeout, *depTotal, *depMax
	cfg.NpmRegistry = *npmRegistry
	cfg.BrowserExecutable = *browserExe
	cfg.PackageManagers, cfg.PipIndexURL = map[string]string{}, *pipIndex
	cfg.MavenRepositoryURL = *mavenRepository
	cfg.Offline, cfg.CABundle = *offline, *caBundle
	for name, v := range managerFlags {
		if *v != "" {
			cfg.PackageManagers[name] = *v
		}
	}
	cfg.ProjectAnalysisPolicy = *projectPolicy
	cfg.ControllerSources = *controllerSources
	cfg.ControllerRecord = *controllerRecord
	for _, d := range protectedDirs {
		if !filepath.IsAbs(d) {
			fmt.Fprintln(stderr, "invalid --protected-dir; expected an absolute path")
			return 2
		}
		cfg.ProtectedDirs = append(cfg.ProtectedDirs, filepath.Clean(d))
	}
	// SIGUSR1 (codeye stop) drains: no new claims, running work
	// finishes, then a clean exit.
	drain, stopDrain := drainSignal()
	defer stopDrain()
	cfg.Drain = drain
	ag, err := newAgent(cfg)
	if err == nil {
		err = ag.Run(ctx)
	}
	if err != nil {
		var ee *agent.ExitError
		if errors.As(err, &ee) {
			fmt.Fprintln(stderr, "codeye agent:", ee.Msg)
			return ee.Code
		}
		fmt.Fprintln(stderr, "codeye agent: runtime failure")
		return agent.ExitRuntime
	}
	return agent.ExitOK
}

// pythonConsumers reports whether mypy or pyright is configured and usable
// (not among the unavailable analyzers).
func pythonConsumers(cfg builtin.Config, missing []builtin.Unavailable) bool {
	for _, name := range []string{python.MypyName, python.PyrightName} {
		tool := python.MypyTool
		if name == python.PyrightName {
			tool = python.PyrightTool
		}
		if cfg.Tools[tool] == "" {
			continue
		}
		if !slices.ContainsFunc(missing, func(u builtin.Unavailable) bool { return u.Name == name }) {
			return true
		}
	}
	return false
}

func runWorker(ctx context.Context, in io.Reader, out, stderr io.Writer) int {
	// The build hash is of the image this process runs (A97), taken before
	// anything can replace the file on disk.
	primeWorkerBuild()
	model := &instanceModelCaller{}
	tools := &workerRuntimePaths{caller: model}
	return workerrun.Main(ctx, workerrun.Config{In: in, Out: out, Stderr: stderr,
		PrepareAttempt:     model.prepareAttempt,
		SerialModel:        model.servesOneAtATime,
		RefreshHandlers:    tools.refresh,
		AttemptEnvironment: tools.attemptEnvironment,
		Handlers: func(ctx context.Context, h *workerproto.Hello, runner executor.Runner) ([]analysis.Handler, []string, error) {
			// A review option list the supervisor could not have written is an
			// error at start, never "every option off": a run must not pass as
			// an arm whose switches did not take effect.
			if err := checkHelloOptions(h); err != nil {
				return nil, nil, err
			}
			tools.hello, tools.current = h, helloPaths(h)
			model.settings, model.static, model.offline, model.caBundle = h.ModelSettings, workerModel(h), h.Offline, h.CABundle
			hs, codes, versions, err := workerHandlersFacts(ctx, h, runner, model)
			if err == nil {
				tools.setFacts(h, versions, codes)
			}
			return hs, codes, err
		}})
}

func workerModel(h *workerproto.Hello) opencode.Config {
	timeout := opencode.DefaultTimeout
	if h.ModelTimeoutSeconds > 0 {
		timeout = time.Duration(h.ModelTimeoutSeconds) * time.Second
	}
	return opencode.Config{Executable: h.ModelExecutable, Model: h.ModelName, RelayFile: h.ModelRelayFile, CredentialFile: h.ModelCredentialFile,
		ConfigFile: h.ModelConfigFile, Timeout: timeout, Offline: h.Offline, CABundle: h.CABundle,
		OutputTokens: h.ReviewOutputTokens, RequestBytes: h.ReviewRequestBytes, Effort: h.ModelEffort, Roles: helloRoles(h.ModelRoles),
		Explore: h.ModelExplore, ExploreBudget: helloExploreBudget(h.ModelExploreBudget), Options: helloReviewOptions(h.ModelReviewOptions), ReviewPath: opencode.NormalReviewPath(h.ModelReviewPath),
		RecheckStaticOff: h.ModelRecheckStaticOff, CopyUnused: h.ModelCopyUnused, Login: h.ModelOpenCodeLogin, DataDir: h.ModelOpenCodeDataDir, AccountHome: h.ModelOpenCodeHome}
}

// checkHelloOptions refuses a hello whose review option list does not
// parse (unsorted, repeated or unknown names).
func checkHelloOptions(h *workerproto.Hello) error {
	if _, err := opencode.ParseReviewOptions(h.ModelReviewOptions); err != nil {
		return fmt.Errorf("hello model_review_options: %w", err)
	}
	// An explicit "auto" (a supervisor that wrote the setting before auto
	// was the default) reads as the empty form (workerModel normalises it).
	if !opencode.ValidReviewPath(h.ModelReviewPath) {
		return fmt.Errorf("hello model_review_path: %q is not auto, excerpt or direct", h.ModelReviewPath)
	}
	return nil
}

// helloReviewOptions is the hello's review options; runWorker refuses a
// hello whose list does not parse before anything uses it.
func helloReviewOptions(names []string) opencode.ReviewOptions {
	o, _ := opencode.ParseReviewOptions(names)
	return o
}

// helloExploreBudget is the hello's exploration budget (zero: the defaults).
func helloExploreBudget(b *workerproto.ExploreBudget) explore.Budget {
	if b == nil {
		return explore.Budget{}
	}
	return explore.Budget{ToolCalls: b.ToolCalls, Bytes: b.Bytes, ReadLines: b.ReadLines, ReadBytes: b.ReadBytes, Grace: b.Grace}
}

// helloRoles are the hello's role settings for the call configuration (nil
// without any).
func helloRoles(in map[string]workerproto.ModelRole) map[string]opencode.RoleSetting {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]opencode.RoleSetting, len(in))
	for role, r := range in {
		out[role] = opencode.RoleSetting{Effort: r.Effort, Model: r.Model, OutputTokens: r.OutputTokens, TimeoutSeconds: r.TimeoutSeconds, Explore: r.Explore}
	}
	return out
}

// workerHandlers registers the handlers of this build. Without a usable
// baseline analyzer (go vet needs --go, ruff needs --ruff) the worker
// advertises no capability and is never leased, unless the operator asked for
// it with --advertise-without-baseline (then the tasks of unusable tools end
// unsupported). The deep-review profile is
// discovery (env.discover, docs.discover) → dependency tasks (deps.*, when
// the operator and the project allow fetching) → the analyzer composite (go vet,
// staticcheck, ruff, mypy, pyright, bandit in catalog order; unconfigured
// tools plan unsupported tasks) → review roles. Discovery observes the configured go and shared
// toolchains (--node) and every configured analyzer tool. The test-only fixture handler is left
// unwrapped.
func workerHandlers(ctx context.Context, h *workerproto.Hello, runner executor.Runner) ([]analysis.Handler, []string, error) {
	return workerHandlersWithCaller(ctx, h, runner, workerModel(h))
}

func workerHandlersWithCaller(ctx context.Context, h *workerproto.Hello, runner executor.Runner, caller review.Caller) ([]analysis.Handler, []string, error) {
	hs, codes, _, err := workerHandlersFacts(ctx, h, runner, caller)
	return hs, codes, err
}

// workerHandlersFacts is workerHandlersWithCaller plus the startup probe
// versions of the usable analyzers and toolchains (the tool facts of the
// analysis input key, A97).
func workerHandlersFacts(ctx context.Context, h *workerproto.Hello, runner executor.Runner, caller review.Caller) ([]analysis.Handler, []string, map[string]string, error) {
	if h.ReviewMaxCalls != 0 && !review.ValidMaxCalls(h.ReviewMaxCalls) {
		return nil, nil, nil, errors.New("review call ceiling out of range")
	}
	if h.ReviewParallel != 0 && !review.ValidParallel(h.ReviewParallel) {
		return nil, nil, nil, errors.New("review parallelism out of range")
	}
	if !review.ValidRequestBytes(h.ReviewRequestBytes) || !review.ValidOutputTokens(h.ReviewOutputTokens) {
		return nil, nil, nil, errors.New("review request budget out of range")
	}
	cfg := builtin.Config{GoExecutable: h.GoExecutable, GoModCache: h.GoModCache, Tools: h.AnalyzerTools, ProbeDir: h.ScratchRoot, ToolPath: h.ToolPath, JavaClasspathCatalog: h.JavaClasspathCatalog}
	var depCfg deps.Config
	if d := h.Dependencies; d != nil {
		if !filepath.IsAbs(d.CacheRoot) {
			return nil, nil, nil, errors.New("dependency cache root must be absolute")
		}
		cfg.DependencyCacheRoot = d.CacheRoot
		depCfg = deps.Config{CacheRoot: d.CacheRoot, AgentStateDir: d.AgentStateDir, GoExecutable: h.GoExecutable, GoModCache: h.GoModCache, GoProxy: d.GoProxy,
			GoSumDB: d.GoSumDB, GoPrivate: d.GoPrivate, GoNoProxy: d.GoNoProxy, GoNoSumDB: d.GoNoSumDB,
			ModuleTimeout: time.Duration(d.ModuleTimeoutS) * time.Second, TotalTimeout: time.Duration(d.TotalTimeoutS) * time.Second,
			MaxDownloadBytes: d.MaxDownloadBytes, CacheQuotaBytes: d.CacheQuotaBytes, Offline: h.Offline, CABundle: h.CABundle}
		// cargo and node are toolchains of the analyzers; the package
		// managers travel in dependencies.package_managers.
		pm := d.PackageManagers
		depCfg.CargoExecutable, depCfg.NodeExecutable, depCfg.NpmRegistry = h.AnalyzerTools["cargo"], h.AnalyzerTools["node"], d.NpmRegistry
		depCfg.NpmScript, depCfg.PnpmScript, depCfg.YarnScript = pm["npm"], pm["pnpm"], pm["yarn"]
		// Python: the interpreter and uv, and the index; mypy asks the same
		// interpreter for a prepared tree's search paths.
		depCfg.Python, depCfg.UV, depCfg.PipIndexURL = pm["python"], pm["uv"], d.PipIndexURL
		cfg.DependencyPython = depCfg.Python
		depCfg.MavenRepositoryURL = d.MavenRepositoryURL
	}
	cfg.AdvertiseWithoutBaseline = h.AdvertiseWithoutBaseline
	hs, missing, versions := builtin.HandlersWithVersions(ctx, cfg, runner)
	// Fetched dependencies are only worth fetching for an analyzer that
	// reads them: cargo check for crates, tsc or type-aware ESLint for
	// node_modules, mypy or pyright for Python packages.
	unusable := map[string]bool{}
	for _, m := range missing {
		unusable[m.Name] = true
	}
	depCfg.RustConsumer = !unusable["cargo-check"]
	depCfg.JSConsumer = !unusable["tsc"] || !unusable["eslint-typed"]
	depCfg.PythonConsumers = pythonConsumers(cfg, missing)
	depCfg.JavaConsumer = !unusable["spotbugs"]
	// more are the handlers of the profiles that run a project's tests.
	var more []analysis.Handler
	for i, handler := range hs {
		if handler.Info().Name == analyzerpack.CompositeName {
			observer := discovery.ProbeObserver{GoExecutable: h.GoExecutable, Analyzers: builtin.Probes(cfg), Toolchains: builtin.ToolchainProbes(cfg)}
			// before puts the platform's own tasks in front of static:
			// discovery, the dependency tasks of fetch, then C/C++ compile DB
			// generation, which the analyzers of static read
			// (docs/ANALYZERS.md#compile-db-생성). Review plans only through
			// its static handler and never sees them.
			before := func(static analysis.Handler, fetch deps.Config) (analysis.Handler, error) {
				generated, err := cpp.WrapGeneration(static, cpp.GenerationHandlerConfig{Generate: cpp.GenerateConfig{ToolPath: h.ToolPath},
					Consumer: !unusable[cpp.CppcheckName] || !unusable[cpp.ClangTidyName] || !unusable[cpp.GCCAnalyzerName]})
				if err != nil {
					return nil, err
				}
				fetched, err := deps.Wrap(generated, fetch, deps.Fetchers()...)
				if err != nil {
					return nil, err
				}
				return discovery.Wrap(fetched, discovery.Config{Observer: observer})
			}
			reviewed := review.Handler{Static: handler, Caller: caller, MaxCalls: h.ReviewMaxCalls,
				Budget: review.Budget{RequestBytes: h.ReviewRequestBytes, OutputTokens: h.ReviewOutputTokens}}
			wrapped, err := before(reviewed, depCfg)
			if err != nil {
				return nil, nil, nil, err
			}
			hs[i] = wrapped
			testCfg := depCfg
			// The test suites can consume dependencies on nodes without a
			// separately configured type checker.
			testCfg.JSConsumer = true
			testCfg.JSTests = true
			testCfg.PythonConsumers = true
			testCfg.RustConsumer = true
			testBase, err := before(reviewed, testCfg)
			if err != nil {
				return nil, nil, nil, err
			}
			stageBase, err := before(handler, testCfg)
			if err != nil {
				return nil, nil, nil, err
			}
			testNpm, testPython := h.TestPackageManagers["npm"], h.TestPackageManagers["python"]
			if testNpm == "" {
				testNpm = depCfg.NpmScript
			}
			if testPython == "" {
				testPython = depCfg.Python
			}
			testTools := testexec.Config{TempRoot: h.TestTempRoot, Go: h.GoExecutable, GoModCache: h.GoModCache, Node: h.AnalyzerTools["node"], Npm: testNpm,
				Python: testPython, Cargo: h.AnalyzerTools["cargo"], Java: h.AnalyzerTools["java"], ToolPath: h.ToolPath, DependencyCacheRoot: cfg.DependencyCacheRoot}
			if t := h.Tests; t != nil {
				testTools.GoTestRun, testTools.GoRace = t.GoRun, t.GoRace
				testTools.MavenRepository, testTools.GradleHome = t.MavenRepository, t.GradleHome
			}
			more = append(more, testexec.New(testBase, testTools))
			var analyzers []analyzerpack.Descriptor
			if d, ok := handler.(interface {
				Descriptors() []analyzerpack.Descriptor
			}); ok {
				analyzers = d.Descriptors()
			}
			staged, err := newStagesHandler(testexec.New(stageBase, testTools), analyzers, h, caller)
			if err != nil {
				return nil, nil, nil, err
			}
			more = append(more, staged)
		}
	}
	hs = append(hs, more...)
	var codes []string
	for _, m := range missing {
		codes = append(codes, m.Name+":"+m.Reason)
	}
	return hs, codes, versions, nil
}

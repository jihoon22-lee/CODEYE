// Package errcheck checks discarded errors in the selected Go packages.
package errcheck

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const Name = "errcheck"
const rule = "unchecked_error"

var versionPattern = regexp.MustCompile(`^errcheck (v[0-9]+\.[0-9]+\.[0-9]+)$`)

func parseVersion(body []byte) (string, bool) {
	parts := versionPattern.FindStringSubmatch(strings.TrimSpace(string(body)))
	if parts == nil {
		return "", false
	}
	return parts[1], true
}

func Descriptor() pack.Descriptor {
	return pack.Descriptor{ID: "go.errcheck", Slots: 2, Name: Name, Tool: Name, Ecosystem: "go", VersionArgs: []string{"-version"}, ParseVersion: parseVersion}
}

func Plan(ctx context.Context, job analysis.Job) ([]pack.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return govet.AnalyzerPlan(ctx, job, Descriptor(), "unchecked Go error returns")
}

type Analyzer struct {
	tool    *anypack.Tool
	goTool  *govet.Handler
	version string
}

func New(exe string, goTool *govet.Handler) (*Analyzer, error) {
	if goTool == nil {
		return nil, errors.New("errcheck needs the Go toolchain")
	}
	tool, err := anypack.NewTool(exe, nil)
	if err != nil {
		return nil, err
	}
	return &Analyzer{tool: tool, goTool: goTool}, nil
}
func (a *Analyzer) Descriptor() pack.Descriptor { return Descriptor() }
func (a *Analyzer) Plan(ctx context.Context, job analysis.Job) ([]pack.Task, error) {
	return Plan(ctx, job)
}
func (a *Analyzer) Probe(ctx context.Context, runner executor.Runner, dir string) (string, error) {
	v, err := a.tool.Probe(ctx, runner, dir, Descriptor().VersionArgs, parseVersion)
	a.version = v
	return v, err
}
func (a *Analyzer) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	run, failure := anypack.Start(ctx, job, task.Key, Plan)
	if failure != nil {
		return *failure
	}
	desc := Descriptor()
	if len(run.Task.OmittedModules) > 0 {
		return pack.NotRun(job, desc, run.Task, obsdoc.ReasonModuleLimit)
	}
	component := obsdoc.Component{ID: Name, Version: "1"}
	doc := obsdoc.New(desc.Analyzer(), component, component, task.Key, job.Snapshot.Digest)
	module := run.Task.Module
	doc.Module.Dir = module
	doc.Patterns = run.Task.Patterns
	doc.Tool.Name, doc.Tool.Version, doc.Tool.VersionTested = Name, anypack.Ptr(a.version), a.version == "v1.30.0"
	files := govet.IncludedFiles(job.Snapshot.Manifest)
	// A module that vendors its dependencies is loaded from vendor/, as go
	// vet and Staticcheck load it by the go command's default; -mod=readonly
	// would ask the (offline) module proxy instead.
	modFlag := "-mod=readonly"
	if _, vendored := files[govet.JoinRel(module, "vendor/modules.txt")]; vendored {
		modFlag = "-mod=vendor"
	}
	doc.RulePack = obsdoc.RulePack{ID: "codeye-go-errcheck", Version: "1", Selection: []string{modFlag}, RepositoryConfig: obsdoc.RepoConfigNone, SourceSuppressions: obsdoc.SuppressNone, ConfigFiles: []obsdoc.ConfigFile{}, UnreportedSuppressionRules: []string{}}
	doc.Coverage.FilesInScope = run.Task.FilesInScope
	doc.Limitations = []string{"active_go_build_context"}
	if modFlag == "-mod=vendor" {
		doc.Limitations = append(doc.Limitations, "vendor_directory_used")
	}
	// A module that asks for a newer Go than the node's runs with the
	// toolchain the node's module cache holds for it, when it holds one.
	goTool := a.goTool.ForSnapshotModule(ctx, runner, job.Snapshot.SnapshotDir, files, module, run.Dir)
	if probe := goTool.ToolchainUncertain(); probe != nil {
		return govet.UncertainToolchainTask(filepath.Join(run.Dir, "exec"), probe)
	}
	if l := goTool.ToolchainLimitation(); l != "" {
		doc.Limitations = append(doc.Limitations, l)
	}
	cache, _, shared := job.GoCacheDirs()
	if !shared {
		var err error
		if cache, err = run.Mkdir("gocache"); err != nil {
			return pack.Failed("scratch_unavailable")
		}
	}
	gopath, err := run.Mkdir("gopath")
	if err != nil {
		return pack.Failed("scratch_unavailable")
	}
	modcache, prepared, lim := goTool.ModuleCache(job, task.Key, Name, module)
	if modcache == "" {
		modcache = filepath.Join(gopath, "pkg", "mod")
	}
	if lim != "" {
		doc.Limitations = append(doc.Limitations, lim)
	}
	env := goTool.Env(cache, gopath, modcache)
	if err := govet.DisableTelemetry(env, run.Dir); err != nil {
		return pack.Failed("scratch_unavailable")
	}
	spec := run.Spec(a.tool, env, anypack.DefaultTimeout, 8<<20, 1<<20)
	spec.Dir = filepath.Join(run.Workspace, filepath.FromSlash(module))
	spec.Redact = append(spec.Redact, govet.RedactForms([]string{goTool.GoRoot(), goTool.Executable(), modcache})...)
	spec.Redact = append(spec.Redact, govet.BuildCacheRedact(job)...)
	var outcome anypack.Outcome
	var results []*executor.Result
	// go mod edit reads the manifest without loading packages. Inspect local
	// replacements before allowing the analyzer's go/packages loader to run.
	modSpec := spec
	modSpec.Executable = goTool.Executable()
	modSpec.Args = []string{"mod", "edit", "-json"}
	mod := run.Exec(ctx, runner, "go.modedit", modSpec)
	results = append(results, mod)
	var list, check *executor.Result
	var split *govet.Split
	var listed []byte // the go list of every package of the task in the second run's build context
	var cgo govet.CgoChoice
	checkExec := execCheck
	if pack.ExitedZero(mod) && pack.StreamsComplete(mod) {
		_, local, ok := govet.ParseModEdit(mod.Stdout.Data)
		if !ok || len(govet.EscapingReplaces(local, module)) > 0 {
			outcome.Fail(domain.TaskUnsupported, "go_module_unavailable", obsdoc.ExitNotRun)
		} else if !anypack.LinkFreeTreeExcept(run.Workspace, []string{"."}, anypack.InstalledTrees(job)) {
			// The dependency trees this attempt installed hold the package
			// manager's own links and are not Go packages; every other
			// link in the copy is refused so go list cannot be steered
			// out of the workspace.
			outcome.Fail(domain.TaskUnsupported, anypack.ReasonWorkspaceLink, obsdoc.ExitNotRun)
		} else {
			listSpec := spec
			listSpec.Executable = goTool.Executable()
			listSpec.Args = append([]string{"list", modFlag, "-json=" + govet.ListFields}, run.Task.Patterns...)
			list = run.Exec(ctx, runner, "go.list", listSpec)
			results = append(results, list)
			spec.Args = append([]string{modFlag}, run.Task.Patterns...)
			if pack.ExitedZero(list) && pack.StreamsComplete(list) {
				check = run.Exec(ctx, runner, execCheck, spec)
				results = append(results, check)
			}
			if loadStopped(check) && !run.Cancelled && !govet.ListLookupDisabledOnly(list) && len(checkedFiles(list.Stdout.Data, module, run.Roots, nil, true)) > 0 {
				// errcheck stops at the first package that does not
				// type-check. Ask which compile and check those once more
				// (A155): the go list and the check run again on them, with
				// the test files of packages whose tests alone fail
				// deleted through a go build overlay.
				probe := listSpec
				probe.Args = govet.CompiledArgs(run.Task.Patterns, modFlag)
				compiled := run.Exec(ctx, runner, govet.ExecCompiled, probe)
				results = append(results, compiled)
				s, parsed := govet.SplitOf(compiled, list)
				// Packages left out may compile with cgo (A179).
				listed = list.Stdout.Data
				cgo = goTool.ChooseCgo(job, s, parsed, func(name string, args ...string) *executor.Result {
					cgoSpec := listSpec
					cgoSpec.Env, cgoSpec.Args = goTool.CgoEnv(env), args
					return run.Exec(ctx, runner, name, cgoSpec)
				}, listSpec.Args, probe.Args)
				baseEnv := env
				if cgo.Used {
					s, baseEnv, listed = cgo.Split, goTool.CgoEnv(env), cgo.List.Stdout.Data
					results = append(results, cgo.List, cgo.Compiled)
				} else {
					for _, r := range []*executor.Result{cgo.List, cgo.Compiled} {
						if govet.Kept(r) {
							results = append(results, r)
						}
					}
				}
				flags, overlayErr := "", error(nil)
				if parsed && len(s.NoTests) > 0 {
					pkgs, _, _ := govet.ParseList(listed)
					dir, err := run.Mkdir("split")
					if overlayErr = err; err == nil {
						flags, overlayErr = govet.WriteOverlay(filepath.Join(dir, "overlay.json"), run.Roots, govet.TestFilesOf(pkgs, s.NoTests, module, run.Roots))
					}
				}
				if parsed && overlayErr == nil && !cgo.Stopped() && len(s.Patterns()) > 0 {
					splitEnv := maps.Clone(baseEnv)
					splitEnv["GOFLAGS"] = flags
					again := listSpec
					again.Env = splitEnv
					again.Args = append([]string{"list", modFlag, "-json=" + govet.ListFields}, s.Patterns()...)
					list, check, checkExec, split = run.Exec(ctx, runner, execListSplit, again), nil, execCheckSplit, &s
					results = append(results, list)
					if pack.ExitedZero(list) && pack.StreamsComplete(list) {
						spec.Env = splitEnv
						spec.Args = append([]string{modFlag}, s.Patterns()...)
						check = run.Exec(ctx, runner, execCheckSplit, spec)
						results = append(results, check)
					}
				}
			}
		}
	}
	outcome.Executions(run.Cancelled, results...)
	// errcheck could not check the packages: the go list before it failed
	// (errcheck did not run) or errcheck itself failed.
	if !outcome.Failed() && (check == nil || !pack.StreamsComplete(check) || pack.ExitCode(check) > 1 || len(check.Stderr.Data) > 0) {
		if list != nil && govet.ListLookupDisabledOnly(list) && goTool.ModulesNotCached(job, module, prepared, govet.Outputs(list, check)...) {
			// errcheck's loader does not name the cause; the go list it ran
			// before says every error is a module the node's offline cache
			// lacks, and names only versions recorded as missing (A112).
			outcome.Fail(domain.TaskUnsupported, govet.ReasonModulesNotCached, obsdoc.ExitConfigurationError)
		} else {
			outcome.Fail(domain.TaskFailed, "errcheck_packages_unavailable", obsdoc.ExitExecutionError)
		}
	}
	dirs := govet.ModuleDirs(files)
	var selected []source.Entry
	for _, p := range govet.GoFilesInScope(files, dirs, module, run.Task.Patterns) {
		selected = append(selected, files[p])
	}
	if check != nil {
		doc.Coverage.ProcessedPaths = checkedFiles(list.Stdout.Data, module, run.Roots, selected, false)
		if len(doc.Coverage.ProcessedPaths) == 0 {
			outcome.Fail(domain.TaskUnsupported, "go_packages_unavailable", obsdoc.ExitConfigurationError)
		}
	}
	if check != nil {
		doc.WorkspaceDrift = anypack.Drift(run.Workspace, selected)
		if len(doc.WorkspaceDrift) > 0 {
			outcome.Fail(domain.TaskFailed, anypack.ReasonWorkspaceDrift, obsdoc.ExitExecutionError)
		}
		if pack.ExitCode(check) <= 1 && pack.StreamsComplete(check) {
			parseDiagnostics(&doc, checkExec, check.Stdout.Data, module, run.Roots, selected, anypack.NewResolver(job.Snapshot.SnapshotDir, selected, doc.WorkspaceDrift))
			if doc.Parse.ShapeErrors > 0 || (pack.ExitCode(check) == 1) != (doc.Parse.Records > 0) {
				outcome.Fail(domain.TaskFailed, anypack.ReasonOutputUnparsed, obsdoc.ExitExecutionError)
			}
		}
	}
	if cgo.Limitation != "" {
		doc.Limitations = append(doc.Limitations, cgo.Limitation)
	}
	if split != nil {
		if pkgs, _, _ := govet.ParseList(listed); len(pkgs) > 0 {
			doc.Coverage.UnitsNotAnalyzed = govet.UnitGapsOf(*split, pkgs, module, run.Roots)
		}
		if len(split.Failed) > 0 {
			doc.Limitations = append(doc.Limitations, govet.LimPackagesNotAnalyzed)
		}
		if len(split.NoTests) > 0 {
			doc.Limitations = append(doc.Limitations, govet.LimPackageTestsNotAnalyzed)
		}
	}
	executions := run.Executions
	if !cgo.Used {
		// A cgo pass that was not used is not part of the result; the
		// task's execution record keeps it.
		executions = slices.DeleteFunc(slices.Clone(executions), func(e analysis.Execution) bool {
			return (e.Name == govet.ExecListCgo || e.Name == govet.ExecCompiledCgo) && !govet.Kept(&e.Result)
		})
	}
	doc.Executions = anypack.ExecutionsOf(executions)
	doc.Parse.OK = !outcome.Failed()
	outcome.Apply(&doc, doc.Parse.Records > 0)
	res := run.Finish(doc)
	if shared && len(results) > 0 {
		res.BuildCache = job.BuildCacheRecord()
	}
	return res
}

// Execution names: the check, and the go list and check of the second
// pass over the packages that compile.
const (
	execCheck      = "errcheck.check"
	execListSplit  = "go.list.split"
	execCheckSplit = "errcheck.split"
)

// loadStopped reports whether errcheck stopped because a package did not
// load or type-check (exit 2 with errcheck's loader message).
func loadStopped(check *executor.Result) bool {
	return check != nil && pack.StreamsComplete(check) && pack.ExitCode(check) > 1 &&
		bytes.Contains(check.Stderr.Data, []byte("errors while loading package"))
}

// checkedFiles are the selected files of the listed packages; nil when go
// list reported a package it could not load. With any, every listed file
// in the workspace counts (all).
// The loader uses the same toolchain, package patterns, working directory, cache and build flags.
func checkedFiles(body []byte, module string, roots []string, selected []source.Entry, all bool) []string {
	pkgs, unparsed, failure := govet.ParseList(body)
	if unparsed != 0 || failure != "" {
		return nil
	}
	allowed := map[string]bool{}
	for _, file := range selected {
		allowed[file.Path] = true
	}
	var result []string
	for _, pkg := range pkgs {
		if pkg.Error != nil || pkg.Incomplete || len(pkg.DepsErrors) > 0 {
			return nil
		}
		dir, ok := govet.StripWorkspace(pkg.Dir, module, roots, true)
		if !ok {
			continue
		}
		for _, srcs := range [][]string{pkg.GoFiles, pkg.CgoFiles, pkg.TestGoFiles, pkg.XTestGoFiles} {
			for _, base := range srcs {
				file := path.Join(dir, base)
				if all || allowed[file] {
					result = append(result, file)
				}
			}
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}

func parseDiagnostics(doc *obsdoc.Document, execution string, data []byte, module string, roots []string, files []source.Entry, resolver *anypack.Resolver) {
	scope := map[string]bool{}
	for _, f := range files {
		scope[f.Path] = true
	}
	sha := obsdoc.SHA256Hex(data)
	type position struct {
		path      string
		line, col int
	}
	occurrences := map[position]int{}
	for start, i := 0, 0; start < len(data); i++ {
		n := bytes.IndexByte(data[start:], '\n')
		end := len(data)
		if n >= 0 {
			end = start + n + 1
		}
		pos, _, ok := strings.Cut(string(data[start:end]), ":\t")
		p, line, col, valid := govet.SplitPosition(pos)
		rel, under := govet.StripWorkspace(p, module, roots, true)
		if !ok || !valid || !under || line <= 0 {
			doc.Parse.ShapeErrors++
		} else {
			doc.Parse.Records++
			if scope[rel] {
				name, loc, state := resolver.Resolve(rel, line, line, col, col)
				message := "returned error is discarded"
				key := position{rel, line, col}
				ordinal := occurrences[key]
				occurrences[key]++
				doc.Observations = append(doc.Observations, obsdoc.Observation{ID: obsdoc.ObservationID("go.errcheck", module, rel, rule, rel, strconv.Itoa(line)+":"+strconv.Itoa(col), message, ordinal), RuleID: rule, Category: "error_handling", RawMessage: message, Path: name, Location: loc, LocationState: state, Unit: rel, Related: []obsdoc.Related{}, RawRef: obsdoc.RawRef{Execution: execution, Stream: "stdout", StreamSHA256: sha, RecordIndex: i, ByteStart: int64(start), ByteEnd: int64(end)}})
			}
		}
		start = end
	}
}

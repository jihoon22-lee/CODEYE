package govet

import (
	"context"
	"path/filepath"

	"github.com/jihoon22-lee/CODEYE/internal/nativepath"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// ForModule returns the handler the Go tasks of one module use: h itself,
// or a copy whose go is a toolchain from the node's module cache when the
// module's go.mod asks for a newer Go than h's and the cache holds one that
// satisfies it (gotoolchain.Select). The copy has its own go, GOROOT and
// PATH for every execution; h is not changed. scratch is an existing
// directory outside the source where the check of the cached go runs.
func (h *Handler) ForModule(ctx context.Context, runner executor.Runner, gomod []byte, scratch string) *Handler {
	if h.modcache == "" {
		return h
	}
	tc := h.toolchainChoice(ctx, runner, gomod, scratch)
	if tc.Uncertain {
		cp := *h
		cp.toolchainProbe = &tc.Probe
		return &cp
	}
	if tc.Unverified {
		cp := *h
		cp.toolchainNote = gotoolchain.LimitationUnverified
		return &cp
	}
	if tc.Executable == "" {
		return h
	}
	resolved, err := nativepath.Resolve(tc.Executable)
	if err != nil {
		return h
	}
	cp := *h
	cp.cfg.GoExecutable = tc.Executable
	cp.resolvedGo, cp.goroot, cp.cachedGoVersion = resolved, tc.Root, tc.Version
	return &cp
}

func (h *Handler) toolchainChoice(ctx context.Context, runner executor.Runner, gomod []byte, scratch string) gotoolchain.Choice {
	if gotoolchain.Required(gomod) == "" {
		return gotoolchain.Choice{}
	}
	work := filepath.Join(scratch, "go-toolchain")
	env := h.env(filepath.Join(work, "gocache"), filepath.Join(work, "gopath"), h.modcache)
	if DisableTelemetry(env, filepath.Join(work, "config")) != nil {
		return gotoolchain.Choice{}
	}
	return gotoolchain.Select(ctx, runner, gotoolchain.Params{Go: h.cfg.GoExecutable, Modcache: h.modcache, GoMod: gomod, Env: env, Scratch: work})
}

// ToolchainUncertain is the check of a cached toolchain whose process
// cleanup was not confirmed, nil otherwise. A task whose handler has one
// starts nothing else and ends with UncertainToolchainTask: the machine may
// still hold a process, so the attempt needs recovery, and the task must
// not go on with another go or report a plain failure.
func (h *Handler) ToolchainUncertain() *executor.Result { return h.toolchainProbe }

// UncertainToolchainTask is the result of a task that stopped because its
// toolchain check left an unconfirmed cleanup; it keeps the probe as an
// execution (streams below dir, inside the attempt scratch).
func UncertainToolchainTask(dir string, probe *executor.Result) analysis.TaskResult {
	res := pack.Failed(pack.ReasonCleanupUncertain)
	if probe != nil {
		if e, err := analysis.WriteExecution(dir, "go-toolchain-probe", *probe); err == nil {
			res.Executions = []analysis.Execution{e}
		}
	}
	return res
}

// ToolchainLimitation is the note of a handler returned by ForModule that
// runs a cached toolchain, go_toolchain_unverified when the cache holds a
// toolchain the module needs that failed the checks, "" otherwise.
func (h *Handler) ToolchainLimitation() string {
	if h.cachedGoVersion != "" {
		return gotoolchain.Limitation
	}
	return h.toolchainNote
}

// ProtectedModCache is the operator module cache the executor must keep
// read-only. It is empty when the handler runs a toolchain out of that
// cache: the executor refuses an executable inside a protected root, and the
// toolchain is a file the cache already holds.
func (h *Handler) ProtectedModCache() string {
	if h.cachedGoVersion != "" {
		return ""
	}
	return h.modcache
}

// ForSnapshotModule is ForModule for a caller that has not read go.mod: it
// reads the module's go.mod from the snapshot and uses it only when it matches
// the manifest. A go.mod it cannot read or verify leaves h.
func (h *Handler) ForSnapshotModule(ctx context.Context, runner executor.Runner, snapshotDir string, files map[string]source.Entry, moduleDir, scratch string) *Handler {
	e, ok := files[joinRel(moduleDir, "go.mod")]
	if !ok {
		return h
	}
	b, err := readSnapshotFile(snapshotDir, e.Path)
	if err != nil || sha256Hex(b) != e.SHA256 {
		return h
	}
	return h.ForModule(ctx, runner, b, scratch)
}

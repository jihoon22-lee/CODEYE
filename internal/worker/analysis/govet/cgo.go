package govet

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The cgo pass of the Go analyzers (docs/DECISIONS.md A179). The analyzers
// run with CGO_ENABLED=0. When that run leaves packages out because they do
// not type-check (the A155 compile probe names them), a package that uses a
// name only cgo defines (a dependency's C binding) may compile with cgo.
// If the job carries the repository-code grant and the operator's tool path
// holds a C compiler, the task lists and probes the packages once more with
// cgo on. It keeps that build context for the second run only when it
// analyzes more than the probe without cgo (Better); otherwise the second
// run is A155's as before.
//
// With cgo on the go command runs the cgo tool on every cgo package of the
// build (the module's, its modules' and runtime/cgo), and the C compiler
// preprocesses, compiles and links (a test link, never run) the C and
// assembly sources of those packages with the #cgo flags its allow-list
// accepts, and pkg-config for #cgo pkg-config lines. Nothing it builds runs.

// Execution names of the cgo pass: the go list and the compile probe with
// cgo on.
const (
	ExecListCgo     = "go.list.cgo"
	ExecCompiledCgo = "go.list.compiled.cgo"
)

// Limitations of the cgo pass.
const (
	// LimCgoEnabled: the second run analyzed with cgo on (it replaces
	// cgo_disabled).
	LimCgoEnabled = "cgo_enabled"
	// LimCgoNotAllowed: packages were left out and the job has no
	// repository-code grant, so cgo was not tried.
	LimCgoNotAllowed = "cgo_not_allowed"
	// LimCgoCompilerUnavailable: packages were left out and the node's tool
	// path holds no C compiler (always on Windows), so cgo was not tried.
	LimCgoCompilerUnavailable = "cgo_compiler_unavailable"
	// LimCgoNotUsed: cgo was tried and did not analyze more packages (or
	// its probe could not be read); the second run kept cgo off.
	LimCgoNotUsed = "cgo_not_used"
	// LimCgoDisabled: the run's build context has cgo off.
	LimCgoDisabled = "cgo_disabled"
)

// cgoTools are the programs of the cgo build context, found once in the
// operator's tool path: the C compiler (cc) is required, the C++ compiler
// and pkg-config are passed when present.
type cgoTools struct {
	cc, cxx, pkgConfig string
	dirs               []string
}

func findCgoTools(toolPath string) cgoTools {
	var t cgoTools
	if runtime.GOOS == "windows" {
		// The go command's cgo needs a MinGW toolchain there; not supported.
		return t
	}
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(toolPath) {
		if !filepath.IsAbs(dir) {
			continue
		}
		dir = filepath.Clean(dir)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		t.dirs = append(t.dirs, dir)
		for name, dst := range map[string]*string{"cc": &t.cc, "c++": &t.cxx, "pkg-config": &t.pkgConfig} {
			if *dst == "" && executableFile(filepath.Join(dir, name)) {
				*dst = filepath.Join(dir, name)
			}
		}
	}
	return t
}

func executableFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// CCompiler is the C compiler the cgo pass uses ("" when none).
func (h *Handler) CCompiler() string { return h.cgo.cc }

// CgoBlocked is the limitation that keeps a job from trying cgo, "" when it
// may: the repository-code grant first, then the compiler.
func (h *Handler) CgoBlocked(job analysis.Job) string {
	switch {
	case !job.AllowRepositoryCode:
		return LimCgoNotAllowed
	case h.cgo.cc == "":
		return LimCgoCompilerUnavailable
	}
	return ""
}

// CgoEnv is env with cgo on: CGO_ENABLED=1, CC (and CXX, PKG_CONFIG when
// found) as absolute paths from the tool path, and PATH the go binary's
// directory followed by the tool path directories (the compiler driver
// finds its assembler and linker there). Nothing else changes: the
// environment is explicit, so CGO_CFLAGS and the other CGO_* flag and
// allow-list variables, PKG_CONFIG_PATH and CXX without a c++ stay unset
// and the go command's defaults and flag allow-list apply.
func (h *Handler) CgoEnv(env map[string]string) map[string]string {
	out := maps.Clone(env)
	out["CGO_ENABLED"] = "1"
	out["CC"] = h.cgo.cc
	if h.cgo.cxx != "" {
		out["CXX"] = h.cgo.cxx
	}
	if h.cgo.pkgConfig != "" {
		out["PKG_CONFIG"] = h.cgo.pkgConfig
	}
	out["PATH"] = strings.Join(append([]string{filepath.Dir(h.resolvedGo)}, h.cgo.dirs...), string(os.PathListSeparator))
	return out
}

// LeavesOut reports whether the split leaves any package or test files out.
func (s Split) LeavesOut() bool { return len(s.Failed) > 0 || len(s.NoTests) > 0 }

// Better reports whether split b analyzes more than a: more packages, or
// as many and more of them with their test files. A package only one build
// context lists (all its files import "C") counts where it is listed.
func Better(b, a Split) bool {
	if nb, na := len(b.Full)+len(b.NoTests), len(a.Full)+len(a.NoTests); nb != na {
		return nb > na
	}
	return len(b.Full) > len(a.Full)
}

// CgoChoice is the outcome of the cgo pass of one task.
type CgoChoice struct {
	// Used: the second run analyzes with cgo on, over Split.
	Used  bool
	Split Split
	// List and Compiled are the cgo pass's go list and compile probe (nil
	// when cgo was not tried).
	List, Compiled *executor.Result
	// Limitation is the cgo limitation of the task ("" when cgo was not
	// considered).
	Limitation string
}

// Kept reports whether an execution of a cgo pass that was not used still
// decides the task: its cleanup is uncertain or it was cancelled.
func Kept(r *executor.Result) bool {
	return r != nil && (r.Cleanup == executor.CleanupUncertain || r.Status == executor.StatusCancelled)
}

// Stopped reports whether an execution of the pass ended so that nothing
// may run after it (Kept): the task then ends on that execution.
func (c CgoChoice) Stopped() bool { return Kept(c.List) || Kept(c.Compiled) }

// ChooseCgo decides the cgo pass after the compile probe without cgo gave
// split (parsed). run executes one go command with cgo on and records it
// under the name given; it returns nil when nothing ran. listArgs and
// compiledArgs are the argv of the task's go list and compile probe. The
// caller's second run uses choice.Split when choice.Used.
func (h *Handler) ChooseCgo(job analysis.Job, split Split, parsed bool, run func(name string, args ...string) *executor.Result, listArgs, compiledArgs []string) CgoChoice {
	c := CgoChoice{Split: split}
	if !parsed || !split.LeavesOut() {
		return c
	}
	if why := h.CgoBlocked(job); why != "" {
		c.Limitation = why
		return c
	}
	c.Limitation = LimCgoNotUsed
	c.List = run(ExecListCgo, listArgs...)
	if !pack.ExitedZero(c.List) || !pack.StreamsComplete(c.List) {
		return c
	}
	c.Compiled = run(ExecCompiledCgo, compiledArgs...)
	if c.Compiled == nil {
		return c
	}
	cs, ok := SplitOf(c.Compiled, c.List)
	if ok && Better(cs, split) {
		c.Used, c.Split, c.Limitation = true, cs, LimCgoEnabled
	}
	return c
}

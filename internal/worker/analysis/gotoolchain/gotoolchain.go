// Package gotoolchain picks the Go command a module's Go tasks run with.
//
// The Go tasks run the node's own go with GOTOOLCHAIN=local, so nothing is
// downloaded. A module whose go.mod asks for a newer Go than the node's then
// ends toolchain_unavailable, although the operator's own go runs may have
// left the exact toolchain in the node's Go module cache
// (<GOMODCACHE>/golang.org/toolchain@v0.0.1-go<version>.<goos>-<goarch>).
// Select finds that toolchain and, after checking that its go reports the
// expected version, names its go binary. The task then runs that binary
// directly, still with GOTOOLCHAIN=local: a go command started this way
// finds its GOROOT beside itself and never looks for another toolchain, so
// no download, no module lookup and no checksum database is involved.
// Letting the node's go switch (GOTOOLCHAIN=auto) is not used: it resolves
// the toolchain as a module, which asks the proxy and the checksum database
// when the cache lacks a file and fails with GOSUMDB=off.
package gotoolchain

import (
	"context"
	"errors"
	"go/version"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nativepath"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Limitation is the note a task carries when it ran with a toolchain taken
// from the node's module cache instead of the node's own go.
const Limitation = "go_toolchain_from_module_cache"

// LimitationUnverified is the note a task carries when the module cache holds a toolchain
// the module needs but it failed the checks, so it was not used.
const LimitationUnverified = "go_toolchain_unverified"

const probeTimeout = 20 * time.Second

// Required is the Go version a go.mod asks for: the higher of its go and
// toolchain lines, as "go1.27.5". "" when it names none (a toolchain line of
// "default" or "local" names none).
func Required(gomod []byte) string {
	want, inBlock := "", false
	for _, line := range strings.Split(string(gomod), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		switch {
		case len(f) > 0 && f[len(f)-1] == "(":
			inBlock = true
			continue
		case len(f) == 1 && f[0] == ")":
			inBlock = false
			continue
		}
		// The go and toolchain directives are never inside a block.
		if inBlock || len(f) != 2 || (f[0] != "go" && f[0] != "toolchain") {
			continue
		}
		v := f[1]
		if !strings.HasPrefix(v, "go") {
			v = "go" + v
		}
		if version.IsValid(v) && (want == "" || version.Compare(v, want) > 0) {
			want = v
		}
	}
	return want
}

// RootVersion is the version a Go root (the directory holding bin/go) names
// in its VERSION file, "" when it names none.
func RootVersion(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return ""
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) == 0 || !version.IsValid(f[0]) {
		return ""
	}
	return f[0]
}

// Candidate is a toolchain found in a module cache.
type Candidate struct {
	Version    string
	Root       string
	Executable string
}

// Find lists the usable toolchains of the module cache modcache that satisfy
// required, the lowest version first; refused says that one that satisfies it
// is in the cache but failed a check. Every
// path component from the cache down to bin/go must be a real directory or
// file under the cache (no link), and bin/go must be executable. A name in
// the cache is never taken from anywhere else.
func Find(modcache, required string) (found []Candidate, refused bool) {
	if modcache == "" || required == "" || !filepath.IsAbs(modcache) {
		return nil, false
	}
	real, err := nativepath.Resolve(modcache)
	if err != nil {
		return nil, false
	}
	parent := filepath.Join(real, "golang.org")
	if !realDir(parent) {
		return nil, false
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil, false
	}
	const prefix = "toolchain@v0.0.1-"
	suffix := "." + runtime.GOOS + "-" + runtime.GOARCH
	exe := "go"
	if runtime.GOOS == "windows" {
		exe = "go.exe"
	}
	var out []Candidate
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		v := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		if !version.IsValid(v) || version.Compare(v, required) < 0 {
			continue
		}
		root := filepath.Join(parent, name)
		bin := filepath.Join(root, "bin", exe)
		if !realDir(root) || !realDir(filepath.Join(root, "bin")) || !realDir(filepath.Join(root, "src", "runtime")) || !realExecutable(bin) {
			continue
		}
		// A link anywhere on the way would put the binary outside the cache.
		if resolved, err := filepath.EvalSymlinks(bin); err != nil || !sameFile(resolved, bin) {
			continue
		}
		if !trusted(real, name, v, parent, root, bin) {
			refused = true
			continue
		}
		out = append(out, Candidate{Version: v, Root: root, Executable: bin})
	}
	slices.SortFunc(out, func(a, b Candidate) int { return version.Compare(a.Version, b.Version) })
	return out, refused
}

func realDir(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.IsDir()
}

func realExecutable(p string) bool {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || st.Mode().Perm()&0o111 != 0
}

func sameFile(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Params are the inputs of Select.
type Params struct {
	// Go is the node's go command; Modcache the node's own Go module cache
	// ("" = none). Neither comes from the analysed repository.
	Go       string
	Modcache string
	// GoMod is the module's go.mod as read from the snapshot.
	GoMod []byte
	// Env is the environment the module's go commands run with
	// (GOTOOLCHAIN=local, GOPROXY=off, ...). The probe runs with a copy
	// whose PATH names the toolchain's bin directory.
	Env map[string]string
	// Scratch is an existing directory outside the source the probe may
	// use for its working directory and temporary files.
	Scratch string
}

// Choice is the outcome of Select. Executable is "" when the node's go stays.
type Choice struct {
	Executable string
	// Root is the toolchain's Go root; Version its verified version.
	Root    string
	Version string
	// Uncertain: the probe's process cleanup could not be confirmed.
	Uncertain bool
	// Unverified: a toolchain that satisfies the module is in the cache but
	// failed a check (Limitation Unverified), so the node's go stays.
	Unverified bool
}

// Select runs at the start of every task that uses a toolchain, and Find
// hashes and checks the files again each time; nothing is remembered between
// tasks. That bounds the window between the check and the use. It does not
// close it: code the operator allowed to run from a repository runs as the
// service account and can change the files while another task runs.
//
// Select decides whether the module needs a toolchain other than the node's
// and, if one that satisfies it is in the node's module cache, verifies it
// with `go version`. With no requirement, a node that satisfies it, an
// unreadable node version, no such toolchain or a failed check the result is
// empty and the module runs with the node's go as before.
func Select(ctx context.Context, runner executor.Runner, p Params) Choice {
	required := Required(p.GoMod)
	if required == "" || p.Go == "" || p.Modcache == "" || runner == nil {
		return Choice{}
	}
	resolved, err := nativepath.Resolve(p.Go)
	if err != nil {
		return Choice{}
	}
	node := RootVersion(filepath.Dir(filepath.Dir(resolved)))
	if node == "" || version.Compare(node, required) >= 0 {
		return Choice{}
	}
	cands, refused := Find(p.Modcache, required)
	for _, c := range cands {
		ok, uncertain := verify(ctx, runner, c, p)
		if uncertain {
			return Choice{Uncertain: true}
		}
		if ok {
			return Choice{Executable: c.Executable, Root: c.Root, Version: c.Version}
		}
	}
	return Choice{Unverified: refused || len(cands) > 0}
}

// verify runs the candidate's `go version` and accepts it only when it
// reports the version its directory names.
func verify(ctx context.Context, runner executor.Runner, c Candidate, p Params) (ok, uncertain bool) {
	ws := filepath.Join(p.Scratch, "go-toolchain-probe")
	tmp := filepath.Join(ws, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return false, false
	}
	env := map[string]string{}
	for k, v := range p.Env {
		env[k] = v
	}
	env["PATH"] = filepath.Dir(c.Executable)
	// A GOROOT inherited from the node's go would override the toolchain's own.
	delete(env, "GOROOT")
	res := runner.Run(ctx, executor.Spec{Executable: c.Executable, Args: []string{"version"}, WorkspaceRoot: ws, Dir: ws,
		TempParent: tmp, Env: env, Timeout: probeTimeout, StdoutLimit: 64 << 10, StderrLimit: 64 << 10})
	if res.Cleanup == executor.CleanupUncertain {
		return false, true
	}
	if res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 {
		return false, false
	}
	got, err := parseVersion(string(res.Stdout.Data))
	return err == nil && got == c.Version, false
}

func parseVersion(out string) (string, error) {
	f := strings.Fields(out)
	if len(f) < 3 || f[0] != "go" || f[1] != "version" || !version.IsValid(f[2]) {
		return "", errors.New("go version output not recognized")
	}
	return f[2], nil
}

// trusted checks the toolchain against what the cache and the checksum
// database say: the directories down to bin/go belong to the service account
// and are closed to group and others, and the "h1:" hash recomputed from the
// extracted files is in the signed log of the checksum database, proved from
// the records the go command cached (verifyLogged). Same-account code can
// rewrite the cache's own ziphash, but not a signature of the database's key,
// so a toolchain that passes holds the bytes the Go project published. It does
// not protect against code running as the same account that changes the files
// after this check.
func trusted(cache, name, ver, parent, root, bin string) bool {
	for _, p := range []string{parent, root, filepath.Join(root, "bin"), bin} {
		if !nativepath.OwnedAndClosed(p) {
			return false
		}
	}
	got, err := DirHash(root, "golang.org/"+name)
	if err != nil {
		return false
	}
	return verifyLogged(cache, "golang.org/toolchain", strings.TrimPrefix(name, "toolchain@"), got) == nil
}

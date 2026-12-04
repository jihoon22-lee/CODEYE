package govet

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Offline module facts (docs/ANALYZERS.md#받기를-끈-노드의-없는-모듈, A112).
//
// The Go analyzers run with GOPROXY=off. When the job does not fetch
// dependencies they read the operator's module cache (or an empty one), and
// a module the project needs that the cache lacks is a property of the
// node, not a transient failure. The worker records, before it fixes the
// snapshot, which of the module versions each Go module's go.sum names the
// cache holds; the digest of these facts is part of the analysis inputs.
// After a run the analyzers compute the facts again: only when they are the
// same, and the cache lacks a module go.sum names, does a dependency
// failure that the go command explains as a disabled lookup end
// unsupported with ReasonModulesNotCached. Everything else stays failed.
//
// go.sum names every module version the go command may read offline: with
// -mod=readonly (the default; GOFLAGS is empty) and GOSUMDB=off a module
// version go.sum does not name is a "missing go.sum entry" failure whatever
// the cache holds, and that failure is never turned into this reason. So the
// outcome of such a run is decided by the source, the toolchain and the
// facts. A go.sum that names modules the build does not need only makes the
// facts change more often (one more analysis), never less.

// ReasonModulesNotCached ends a Go analyzer task that could not load
// packages because the offline module cache of a node that does not fetch
// dependencies lacks module versions the module's go.sum names.
const ReasonModulesNotCached = "go_modules_not_cached"

// OfflineModuleFacts are one Go module's facts.
type OfflineModuleFacts struct {
	// Module is the module directory, relative to the snapshot root.
	Module string `json:"module"`
	// Vendor: the module has vendor/modules.txt; the go command reads the
	// vendor directory instead of the cache.
	Vendor bool `json:"vendor,omitempty"`
	// GoSum is the SHA-256 of the module's go.sum, "" when it has none.
	GoSum string `json:"go_sum"`
	// Cache: the node has an operator module cache; without one the
	// analyzers use an empty cache and every module is missing.
	Cache   bool                 `json:"cache"`
	Entries []OfflineModuleEntry `json:"entries"`
}

// OfflineModuleEntry is one go.sum line's module version and what the cache
// holds of it.
type OfflineModuleEntry struct {
	Path string `json:"path"`
	// Version carries go.sum's "/go.mod" suffix for a line that pins only
	// the module's go.mod.
	Version string `json:"version"`
	// Have lists the cache files present, of: dir (the extracted module),
	// info, mod, partial, zip, ziphash.
	Have []string `json:"have"`
	// Missing: the go command cannot read what this line pins from the
	// cache. A go.mod line needs the .mod file. A module line needs a
	// completely extracted directory (the directory and .ziphash, no
	// .partial; cmd/go/internal/modfetch DownloadDir) or the .zip to
	// extract.
	Missing bool `json:"missing"`
}

// MissingModules is the number of entries the cache lacks.
func (f OfflineModuleFacts) MissingModules() int {
	n := 0
	for _, e := range f.Entries {
		if e.Missing {
			n++
		}
	}
	return n
}

// Digest is the SHA-256 of the canonical JSON of the facts.
func (f OfflineModuleFacts) Digest() (string, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	c, err := domain.CanonicalJSON(b)
	if err != nil {
		return "", err
	}
	return domain.Digest(c), nil
}

// FactsError says why the offline module facts of a module could not be
// read. The worker then reports no analysis inputs (the run analyses and is
// never a skip basis) and logs the code so an operator can see why.
type FactsError struct {
	Code   string
	Module string
}

func (e *FactsError) Error() string { return e.Code + " (module " + e.Module + ")" }

// Codes of FactsError.
const (
	FactsGoSumUnreadable     = "go_sum_unreadable"
	FactsGoSumDiffers        = "go_sum_differs_from_manifest"
	FactsGoSumTooManyEntries = "go_sum_too_many_entries"
	FactsGoSumLineTooLong    = "go_sum_line_too_long"
	FactsPlanFailed          = "go_module_plan_failed"
)

// maxGoSumEntries bounds the lines read from one go.sum.
const maxGoSumEntries = 100000

// ModuleFacts reads the go.sum of the module at moduleDir from the snapshot
// (checked against the manifest) and looks up each module version in cache
// ("" = no operator cache). It reads files only; it runs nothing.
func ModuleFacts(snapshotDir string, files map[string]source.Entry, moduleDir, cache string) (OfflineModuleFacts, error) {
	f := OfflineModuleFacts{Module: moduleDir, Cache: cache != "", Entries: []OfflineModuleEntry{}}
	if _, ok := files[joinRel(moduleDir, "vendor/modules.txt")]; ok {
		f.Vendor = true
		return f, nil
	}
	sum, ok := files[joinRel(moduleDir, "go.sum")]
	if !ok {
		return f, nil
	}
	b, err := readSnapshotFile(snapshotDir, sum.Path)
	if err != nil {
		return f, &FactsError{Code: FactsGoSumUnreadable, Module: moduleDir}
	}
	if sha256Hex(b) != sum.SHA256 {
		return f, &FactsError{Code: FactsGoSumDiffers, Module: moduleDir}
	}
	f.GoSum = sum.SHA256
	seen := map[[2]string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 3 {
			continue
		}
		k := [2]string{fields[0], fields[1]}
		if seen[k] {
			continue
		}
		seen[k] = true
		if len(seen) > maxGoSumEntries {
			return f, &FactsError{Code: FactsGoSumTooManyEntries, Module: moduleDir}
		}
		f.Entries = append(f.Entries, cacheEntry(cache, fields[0], fields[1]))
	}
	if err := sc.Err(); err != nil {
		code := FactsGoSumUnreadable
		if errors.Is(err, bufio.ErrTooLong) {
			code = FactsGoSumLineTooLong
		}
		return f, &FactsError{Code: code, Module: moduleDir}
	}
	slices.SortFunc(f.Entries, func(a, b OfflineModuleEntry) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	return f, nil
}

func cacheEntry(cache, modPath, version string) OfflineModuleEntry {
	e := OfflineModuleEntry{Path: modPath, Version: version, Have: []string{}}
	bare, goModOnly := strings.CutSuffix(version, "/go.mod")
	ep, ev := escapeModule(modPath), escapeModule(bare)
	file := func(p string) bool { return cache != "" && usable(p, false) }
	if ep == "" || ev == "" {
		e.Missing = true
		return e
	}
	download := filepath.Join(cache, "cache", "download", filepath.FromSlash(ep), "@v")
	have := map[string]bool{
		"dir":     !goModOnly && cache != "" && usable(filepath.Join(cache, filepath.FromSlash(ep)+"@"+ev), true),
		"info":    file(filepath.Join(download, ev+".info")),
		"mod":     file(filepath.Join(download, ev+".mod")),
		"partial": !goModOnly && cache != "" && exists(filepath.Join(download, ev+".partial")),
		"zip":     !goModOnly && file(filepath.Join(download, ev+".zip")),
		"ziphash": !goModOnly && file(filepath.Join(download, ev+".ziphash")),
	}
	for _, k := range []string{"dir", "info", "mod", "partial", "zip", "ziphash"} {
		if have[k] {
			e.Have = append(e.Have, k)
		}
	}
	if goModOnly {
		e.Missing = !have["mod"]
	} else {
		extracted := have["dir"] && have["ziphash"] && !have["partial"]
		e.Missing = !extracted && !have["zip"]
	}
	return e
}

// usable reports whether the go command can read p as a cache file (a
// regular file it can open and read) or, with dir, as an extracted module
// (a directory it can open and list). A path that exists but is of the
// other type, or cannot be opened or read, is not usable: the go command
// then looks the module up, which GOPROXY=off refuses.
func usable(p string, dir bool) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	if dir {
		if !st.IsDir() {
			return false
		}
		_, err = f.Readdirnames(1)
		return err == nil || errors.Is(err, io.EOF)
	}
	if !st.Mode().IsRegular() {
		return false
	}
	var b [1]byte
	_, err = f.Read(b[:])
	return err == nil || errors.Is(err, io.EOF)
}

// exists is the go command's test for a .partial marker: any file there.
func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// escapeModule is the module cache's case encoding of a module path or
// version (an upper-case letter becomes '!' and the lower-case letter). A
// value that cannot be a path element ("", "..", a '!' or a separator
// escaping the cache) gives "".
func escapeModule(s string) string {
	if s == "" || strings.ContainsAny(s, "!\\") || strings.Contains(s, "..") || strings.HasPrefix(s, "/") {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// AttemptModuleFacts are the facts of every Go module the analyzers plan
// for the snapshot and scope (the first pack.MaxModules modules), keyed by
// module directory. cache is the operator module cache ("" = none).
func AttemptModuleFacts(snap source.Snapshot, scope domain.Scope, cache string) ([]OfflineModuleFacts, error) {
	planned, err := planTasks(snap.Manifest, scope)
	if err != nil {
		return nil, &FactsError{Code: FactsPlanFailed, Module: "."}
	}
	kept, _ := pack.SplitModules(planned, func(p plannedTask) string { return p.ModuleDir })
	files := includedFiles(snap.Manifest)
	out := []OfflineModuleFacts{}
	for _, p := range kept {
		if p.Unsupported != "" {
			continue
		}
		f, err := ModuleFacts(snap.SnapshotDir, files, p.ModuleDir, cache)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// ModulesNotCached reports whether a dependency failure of the Go module at
// moduleDir may end unsupported with ReasonModulesNotCached: the job does
// not fetch dependencies (or the node cannot), the analyzer did not read a
// prepared dependency cache, the inputs recorded this module's facts, the
// cache still is in the recorded state, and the recorded absences explain
// the failure (ExplainedByMissing on the go command's output). Every other
// case keeps the failure.
func (h *Handler) ModulesNotCached(job analysis.Job, moduleDir string, prepared bool, output ...[]byte) bool {
	if prepared || job.AllowDependencyFetch && h.cfg.DependencyCacheRoot != "" {
		return false
	}
	recorded, ok := job.GoModuleFacts[moduleDir]
	if !ok || recorded == "" {
		return false
	}
	f, err := ModuleFacts(job.Snapshot.SnapshotDir, includedFiles(job.Snapshot.Manifest), moduleDir, h.modcache)
	if err != nil || !f.ExplainedByMissing(output...) {
		return false
	}
	now, err := f.Digest()
	return err == nil && now == recorded
}

// The go command names a module version it has to look up in two forms:
// "go: downloading <path> <version>" before the lookup, and
// "<path>@<version>: ..." in an error about it.
var (
	downloadingLine = regexp.MustCompile(`(?m)^go: downloading (\S+) (\S+)\r?$`)
	versionPrefix   = regexp.MustCompile(`([A-Za-z0-9._~+-]+(?:/[A-Za-z0-9._~+-]+)*)@(v[0-9][^\s:"]*):`)
)

// NamedModules are the module versions the go command named in output as
// ones it looked up, path and version (without "/go.mod").
func NamedModules(output ...[]byte) [][2]string {
	seen := map[[2]string]bool{}
	var out [][2]string
	add := func(p, v string) {
		k := [2]string{p, strings.TrimSuffix(v, "/go.mod")}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, b := range output {
		for _, m := range downloadingLine.FindAllSubmatch(b, -1) {
			add(string(m[1]), string(m[2]))
		}
		for _, m := range versionPrefix.FindAllSubmatch(b, -1) {
			add(string(m[1]), string(m[2]))
		}
	}
	return out
}

// ExplainedByMissing reports whether the go command's output names at least
// one module version it had to look up and every one it names is a version
// the facts record as missing (its module line or its go.mod line). A
// failure that names no version (as when a cache file exists but cannot be
// read) is not explained, nor is one that names a version the cache holds.
func (f OfflineModuleFacts) ExplainedByMissing(output ...[]byte) bool {
	missing := map[[2]string]bool{}
	for _, e := range f.Entries {
		if e.Missing {
			missing[[2]string{e.Path, strings.TrimSuffix(e.Version, "/go.mod")}] = true
		}
	}
	named := NamedModules(output...)
	if len(named) == 0 {
		return false
	}
	for _, k := range named {
		if !missing[k] {
			return false
		}
	}
	return true
}

// ListLookupDisabledOnly reports whether a complete `go list -json` result
// (with or without -e: errors are in the package records or on stderr) has
// dependency errors and every go command error in it is a disabled lookup:
// no toolchain, missing module or other dependency error. Analyzers whose
// own loader does not name the cause (errcheck) read the go list they ran
// before it.
func ListLookupDisabledOnly(r *executor.Result) bool {
	if r == nil || !pack.StreamsComplete(r) {
		return false
	}
	pkgs, unparsed, failure := ParseList(r.Stdout.Data)
	if unparsed != 0 || failure != "" {
		return false
	}
	texts := strings.Split(string(r.Stderr.Data), "\n")
	for _, p := range pkgs {
		if p.Error != nil {
			texts = append(texts, p.Error.Err)
		}
		for _, e := range p.DepsErrors {
			if e != nil {
				texts = append(texts, e.Err)
			}
		}
	}
	lookups := 0
	for _, t := range texts {
		switch GoErrorKind(t) {
		case "":
		case "dependency":
			if !IsLookupDisabled(t) {
				return false
			}
			lookups++
		default:
			return false
		}
	}
	return lookups > 0
}

// lookupMarkers are the go command's words for a module it needed and was
// not allowed to look up (GOPROXY=off): the module cache lacked it.
var lookupMarkers = []string{"module lookup disabled", "import lookup disabled"}

// IsLookupDisabled reports whether a dependency error is only a disabled
// lookup. Other dependency errors ("missing go.sum entry", "verifying
// module", inconsistent vendoring, go.mod updates) are about the source or
// a damaged cache and stay failures.
func IsLookupDisabled(s string) bool {
	for _, m := range lookupMarkers {
		if strings.Contains(s, m) {
			return !strings.Contains(s, "missing go.sum entry") && !strings.Contains(s, "verifying module")
		}
	}
	return false
}

// Outputs are the stdout and stderr bytes of the results that ran, for
// ModulesNotCached.
func Outputs(results ...*executor.Result) [][]byte {
	var out [][]byte
	for _, r := range results {
		if r != nil {
			out = append(out, r.Stdout.Data, r.Stderr.Data)
		}
	}
	return out
}

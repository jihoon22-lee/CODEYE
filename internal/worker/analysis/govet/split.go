package govet

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// The Go analyzers' second pass after package type errors
// (docs/DECISIONS.md A155). When the first run of go vet, Staticcheck or
// errcheck stops on packages that do not type-check, the task asks the go
// command which packages compile (ExecCompiled, go list -e -export -test),
// then runs the tool once more on the packages that compile: with their
// test files when those compile too, without them (an overlay that deletes
// the package's _test.go files) when only the tests do not. Packages that
// do not compile themselves, or import one that does not, are left out and
// recorded. The second run is the task's result.

// Execution names of the second pass, shared by the three analyzers.
const (
	ExecCompiled = "go.list.compiled"
)

// Unit gap scopes and reasons (obsdoc.UnitGap): a package left out whole or
// only its test files.
const (
	GapScopePackage   = obsdoc.UnitScopeWhole
	GapScopeTestFiles = obsdoc.UnitScopeTestFiles
	// GapFailedTypecheck: the package's own files do not type-check.
	GapFailedTypecheck = "failed_typecheck"
	// GapImportsFailedPackage: the package imports one that does not
	// type-check, so it cannot be type-checked either.
	GapImportsFailedPackage = "imports_failed_package"
	// GapTestsFailedTypecheck: the package compiles but its test files (or a
	// test-only import) do not; the package was analyzed without them.
	GapTestsFailedTypecheck = "tests_failed_typecheck"
)

// Limitations of a task whose second pass succeeded.
const (
	LimPackagesNotAnalyzed     = "packages_not_analyzed"
	LimPackageTestsNotAnalyzed = "package_tests_not_analyzed"
)

// MaxUnitGaps bounds the units a document names; the limitation stays when
// more were left out.
const MaxUnitGaps = obsdoc.MaxUnitGaps

// compiledFields is the exact -json field list of the compile probe.
const compiledFields = "ImportPath,ForTest,Incomplete,Error,DepsErrors"

// CompiledArgs is the argv (after the go executable) of the compile probe:
// every package of the patterns and its test variants, compiled into the
// build cache (-export) so the go command reports which do not type-check.
// extra are build flags placed before the patterns (errcheck's -mod).
func CompiledArgs(patterns []string, extra ...string) []string {
	args := append([]string{"list", "-e", "-export", "-test"}, extra...)
	args = append(args, "-json="+compiledFields)
	return append(args, patterns...)
}

type compiledPackage struct {
	ImportPath string
	ForTest    string
	Incomplete bool
	Error      *listError
	DepsErrors []*listError
}

// Split is the compile probe's verdict for the packages of one task.
type Split struct {
	// Full are the import paths whose package and test variants compile.
	Full []string
	// NoTests are the import paths whose package compiles while a test
	// variant does not.
	NoTests []string
	// Failed maps the import paths that do not compile (or import a
	// package that does not) to GapFailedTypecheck or
	// GapImportsFailedPackage.
	Failed map[string]string
	// Errors are the go command's error texts per failed import path
	// (unmasked, at most a few).
	Errors map[string][]string
}

// Patterns are the import paths the second run analyzes, sorted.
func (s Split) Patterns() []string {
	out := append(append([]string{}, s.Full...), s.NoTests...)
	sort.Strings(out)
	return out
}

// IsNoTests reports whether importPath is analyzed without its test files.
func (s Split) IsNoTests(importPath string) bool {
	for _, p := range s.NoTests {
		if p == importPath {
			return true
		}
	}
	return false
}

// ParseCompiled reads the compile probe's stdout. listed are the import
// paths the task's own go list reported (the packages of the patterns): only
// those are classified. ok is false when the stream does not decode or
// names a listed package nowhere.
func ParseCompiled(stdout []byte, listed []string) (Split, bool) {
	dec := json.NewDecoder(bytes.NewReader(stdout))
	base := map[string]*compiledPackage{}
	testsFail := map[string][]string{}
	for {
		var p compiledPackage
		if err := dec.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Split{}, false
		}
		var texts []string
		if p.Error != nil {
			texts = append(texts, p.Error.Err)
		}
		for _, e := range p.DepsErrors {
			if e != nil {
				texts = append(texts, e.Err)
			}
		}
		broken := p.Incomplete || len(texts) > 0
		switch {
		case p.ForTest != "":
			if broken {
				testsFail[p.ForTest] = append(testsFail[p.ForTest], texts...)
			}
		case strings.Contains(p.ImportPath, " ["):
			// A variant without ForTest is not one the task names.
		default:
			q := p
			base[p.ImportPath] = &q
		}
	}
	s := Split{Failed: map[string]string{}, Errors: map[string][]string{}}
	for _, ip := range listed {
		p, ok := base[ip]
		if !ok {
			return Split{}, false
		}
		switch {
		case p.Error != nil || p.Incomplete && len(p.DepsErrors) == 0:
			s.Failed[ip] = GapFailedTypecheck
			if p.Error != nil {
				s.Errors[ip] = []string{p.Error.Err}
			}
		case len(p.DepsErrors) > 0:
			s.Failed[ip] = GapImportsFailedPackage
			for i, e := range p.DepsErrors {
				if e != nil && i < 3 {
					s.Errors[ip] = append(s.Errors[ip], e.Err)
				}
			}
		case len(testsFail[ip]) > 0:
			s.NoTests = append(s.NoTests, ip)
			if len(testsFail[ip]) > 3 {
				testsFail[ip] = testsFail[ip][:3]
			}
			s.Errors[ip] = testsFail[ip]
		default:
			s.Full = append(s.Full, ip)
		}
	}
	sort.Strings(s.Full)
	sort.Strings(s.NoTests)
	return s, true
}

// TestFilesOf are the snapshot-relative test files (TestGoFiles and
// XTestGoFiles) of the listed packages in importPaths, sorted.
func TestFilesOf(list []ListPackage, importPaths []string, moduleDir string, roots []string) []string {
	want := map[string]bool{}
	for _, p := range importPaths {
		want[p] = true
	}
	var out []string
	for _, p := range list {
		if !want[p.ImportPath] {
			continue
		}
		dir, ok := StripWorkspace(p.Dir, moduleDir, roots, false)
		if !ok {
			continue
		}
		for _, group := range [][]string{p.TestGoFiles, p.XTestGoFiles} {
			for _, f := range group {
				out = append(out, JoinRel(dir, f))
			}
		}
	}
	sort.Strings(out)
	return out
}

// ErrOverlayPath: the overlay file's path holds white space, which GOFLAGS
// cannot carry.
var ErrOverlayPath = errors.New("overlay path holds white space")

// WriteOverlay writes a go build overlay (go help build, -overlay) that
// deletes the snapshot-relative files under every workspace root form, and
// returns the GOFLAGS value that names it. The file lives in the task's
// scratch directory; GOFLAGS keeps its node path out of the recorded argv.
func WriteOverlay(path string, roots []string, files []string) (string, error) {
	if strings.ContainsAny(path, " \t\n") {
		return "", ErrOverlayPath
	}
	replace := map[string]string{}
	for _, r := range roots {
		for _, f := range files {
			replace[filepath.Join(r, filepath.FromSlash(f))] = ""
		}
	}
	raw, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	return "-overlay=" + path, nil
}

// SplitTrigger reports whether a first run's outcome is the one the second
// pass answers: package type errors, nothing else.
func SplitTrigger(reason *string) bool {
	return reason != nil && *reason == ReasonPackageErrors
}

// UnitGapsOf are the documented gaps of a split: the failed packages, then
// the packages analyzed without their test files, by snapshot-relative
// directory (the import path when go list gave none), capped at
// MaxUnitGaps.
func UnitGapsOf(s Split, list []ListPackage, moduleDir string, roots []string) []UnitGap {
	dirOf := map[string]string{}
	for _, p := range list {
		if d, ok := StripWorkspace(p.Dir, moduleDir, roots, false); ok && p.Dir != "" {
			dirOf[p.ImportPath] = d
		}
	}
	name := func(ip string) string {
		if d, ok := dirOf[ip]; ok {
			return d
		}
		return ip
	}
	var out []UnitGap
	failed := make([]string, 0, len(s.Failed))
	for ip := range s.Failed {
		failed = append(failed, ip)
	}
	sort.Strings(failed)
	for _, ip := range failed {
		out = append(out, UnitGap{Unit: ip, Path: name(ip), Scope: GapScopePackage, Reason: s.Failed[ip]})
	}
	for _, ip := range s.NoTests {
		out = append(out, UnitGap{Unit: ip, Path: name(ip), Scope: GapScopeTestFiles, Reason: GapTestsFailedTypecheck})
	}
	if len(out) > MaxUnitGaps {
		out = out[:MaxUnitGaps]
	}
	return out
}

// UnitGap is obsdoc.UnitGap: a package a succeeded task left out.
type UnitGap = obsdoc.UnitGap

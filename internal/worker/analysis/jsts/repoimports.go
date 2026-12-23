package jsts

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// LimRepositoryImports is the limitation of a run that left imports of the
// repository's own files, which did not resolve, as a limit of the files
// concerned instead of a missing dependency (docs/analyzers/javascript.md#의존성-공백).
const LimRepositoryImports = "repository_imports_unresolved"

// ReasonModuleNotFound is the unit gap reason of such an import.
const ReasonModuleNotFound = "module_not_found"

var cannotFindModule = regexp.MustCompile(`Cannot find module '([^'\n]*)'`)

// RepositoryImport reports a TS2307 or TS2882 diagnostic of the snapshot file
// rel whose import is a relative path that stays inside the snapshot and does
// not go through node_modules, and returns the specifier. Such an import
// names a file of the repository: one it generates at build time, a build
// output, or one it forgot. That is not a package the platform could have
// installed, so the file is a limit of the files that import it and not a
// dependency gap of the whole program. A package specifier, a path that
// leaves the snapshot, a path through node_modules and an alias (tsconfig
// `paths`, `#imports`) keep to be gaps. An asset file in the snapshot is
// handled before (SideEffectAsset).
func RepositoryImport(code int, rel, message string) (string, bool) {
	var spec string
	switch code {
	case 2307:
		if m := cannotFindModule.FindStringSubmatch(message); m != nil {
			spec = m[1]
		}
	case SideEffectAssetCode:
		if m := sideEffectSpecifier.FindStringSubmatch(message); m != nil {
			spec = m[1]
		}
	}
	if spec == "." || spec == ".." {
		spec += "/"
	}
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return "", false
	}
	target := path.Join(path.Dir(rel), spec)
	if target == ".." || strings.HasPrefix(target, "../") {
		return "", false
	}
	for _, seg := range strings.Split(target, "/") {
		if seg == "node_modules" {
			return "", false
		}
	}
	return spec, true
}

// ImportGap is one unresolved import of the repository: the importing
// snapshot file and the specifier as written.
type ImportGap struct{ File, Spec string }

// MostlyAffected reports that more than half of the files a task checks are
// affected by unresolved repository imports. Then the program's types are
// mostly untyped and what is left of the results would claim more than they
// can, so the task fails as a dependency gap, as before.
func MostlyAffected(affected, checked int) bool { return checked > 0 && affected*2 > checked }

// UnitGaps are the unit gaps of the unresolved imports: one per importing
// file and specifier in path order, bounded by obsdoc.MaxUnitGaps.
func UnitGaps(gaps []ImportGap) []obsdoc.UnitGap {
	seen := map[ImportGap]bool{}
	var out []obsdoc.UnitGap
	for _, g := range gaps {
		if seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, obsdoc.UnitGap{Unit: g.Spec, Path: g.File, Scope: obsdoc.UnitScopeImport, Reason: ReasonModuleNotFound})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Path != out[b].Path {
			return out[a].Path < out[b].Path
		}
		return out[a].Unit < out[b].Unit
	})
	if len(out) > obsdoc.MaxUnitGaps {
		out = out[:obsdoc.MaxUnitGaps]
	}
	return out
}

var (
	importSpecifier = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(?\s*|\brequire\s*\(\s*)(?:'(\.{1,2}(?:/[^'\n]*)?)'|"(\.{1,2}(?:/[^"\n]*)?)")`)
	// moduleExtensions are tried after a specifier; the JavaScript
	// extensions of a specifier stand for the TypeScript file they compile
	// from (moduleResolution of TypeScript 5 and 6).
	moduleExtensions = []string{".ts", ".tsx", ".d.ts", ".mts", ".cts", ".d.mts", ".d.cts", ".js", ".jsx", ".mjs", ".cjs", ".json"}
	jsSwap           = map[string][]string{".js": {".ts", ".tsx", ".d.ts"}, ".jsx": {".tsx"}, ".mjs": {".mts", ".d.mts"}, ".cjs": {".cts", ".d.cts"}}
)

const (
	maxClosureFiles = 20000
	maxClosureBytes = 2 << 20
)

// AffectedFiles are the files whose types may follow from an import that did
// not resolve: the importing files of gaps and, because a value typed any
// travels through exports (measured with TypeScript 6.0.3: an implicit-any
// diagnostic in a file that does not import the missing module but a file
// that does), the files that import those through a relative path, and so
// on. files are the snapshot files of the module; read returns a file's text.
// An import written as an alias is not followed.
func AffectedFiles(gaps []ImportGap, files []string, snapshotDir string, manifest map[string]source.Entry) map[string]bool {
	affected := map[string]bool{}
	for _, g := range gaps {
		affected[g.File] = true
	}
	if len(affected) == 0 {
		return affected
	}
	if len(files) > maxClosureFiles {
		files = files[:maxClosureFiles]
	}
	importers := map[string][]string{}
	for _, f := range files {
		if e, ok := manifest[f]; ok && e.Size != nil && *e.Size > maxClosureBytes {
			continue
		}
		b, err := govet.ReadSnapshotFile(snapshotDir, f)
		if err != nil {
			continue
		}
		for _, m := range importSpecifier.FindAllSubmatch(b, -1) {
			spec := string(m[1]) + string(m[2])
			if t, ok := resolveRelative(f, spec, manifest); ok && t != f {
				importers[t] = append(importers[t], f)
			}
		}
	}
	queue := make([]string, 0, len(affected))
	for f := range affected {
		queue = append(queue, f)
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		for _, up := range importers[f] {
			if !affected[up] {
				affected[up] = true
				queue = append(queue, up)
			}
		}
	}
	return affected
}

// resolveRelative finds the snapshot file a relative specifier of file
// names: the path as written, a TypeScript file for a JavaScript extension,
// the path with an extension, or the directory's index.
func resolveRelative(from, spec string, files map[string]source.Entry) (string, bool) {
	if spec == "." || spec == ".." {
		spec += "/"
	}
	base := path.Join(path.Dir(from), spec)
	has := func(p string) bool { e, ok := files[p]; return ok && e.Kind == "file" }
	if has(base) && !strings.HasSuffix(spec, "/") {
		return base, true
	}
	if ext := path.Ext(base); ext != "" {
		for _, alt := range jsSwap[ext] {
			if p := strings.TrimSuffix(base, ext) + alt; has(p) {
				return p, true
			}
		}
	}
	for _, ext := range moduleExtensions {
		if p := base + ext; has(p) {
			return p, true
		}
	}
	for _, ext := range moduleExtensions {
		if p := path.Join(base, "index"+ext); has(p) {
			return p, true
		}
	}
	return "", false
}

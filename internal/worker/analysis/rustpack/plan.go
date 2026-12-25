package rustpack

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Placeholder reasons: Rust source is in scope but no Cargo package can be
// planned for it. The placeholder runs nothing (RepositoryCode=false), so the
// real reason is not hidden behind the repository-code grant.
const (
	ReasonManifestMissing = "cargo_manifest_missing"
	ReasonScopeNoPackage  = "scope_has_no_cargo_package"
)

// moduleTask is one Cargo workspace or independent package.
type moduleTask struct {
	Key, Title, Dir string
	// Patterns are the scope paths relative to Dir; "." covers the module.
	Patterns []string
	// Files are the in-scope .rs files of the module, snapshot-relative.
	Files []string
	Roots cargoRoots
}

func (m moduleTask) owns(p string) bool {
	return pack.UnderDir(p, m.Dir) && (len(m.Roots) == 0 || m.Roots.owner(path.Dir(p)) == m.Dir)
}

type planResult struct {
	Modules     []moduleTask
	Placeholder string // non-empty: a single visible placeholder, no modules
}

// skippedSegment reports a path segment that is data, vendored code or build
// output, never the project's own source or a module root.
func skippedSegment(seg string) bool {
	return strings.HasPrefix(seg, ".") || seg == "testdata" || seg == "vendor" || seg == "node_modules" || seg == "target"
}

func skippedPath(p string) bool {
	segs := strings.Split(p, "/")
	for _, s := range segs[:len(segs)-1] {
		if skippedSegment(s) {
			return true
		}
	}
	return false
}

// scopeCovers reports whether a module-relative file is covered by patterns.
func scopeCovers(rel string, patterns []string) bool {
	for _, p := range patterns {
		if p == "." || rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

// planModules assigns each Rust source to exactly one Cargo command.
func planModules(job analysis.Job, name, title string) (planResult, error) {
	m, scope := job.Snapshot.Manifest, job.Scope
	var scopePaths []string
	switch scope.Kind {
	case "", "full":
	case "paths":
		for _, p := range scope.Paths {
			if err := domain.ValidateEvidencePath(p); err != nil {
				return planResult{}, fmt.Errorf("scope path: %w", err)
			}
			scopePaths = append(scopePaths, strings.TrimSuffix(strings.TrimPrefix(p, "./"), "/"))
		}
	default:
		return planResult{}, fmt.Errorf("scope kind %q is not supported", scope.Kind)
	}
	files := govet.IncludedFiles(m)
	var manifestDirs []string
	var rs []string
	for p := range files {
		switch {
		case skippedPath(p):
		case path.Base(p) == "Cargo.toml":
			manifestDirs = append(manifestDirs, pack.DirOf(p))
		case strings.EqualFold(path.Ext(p), ".rs"):
			rs = append(rs, p)
		}
	}
	sort.Strings(manifestDirs)
	sort.Strings(rs)
	roots := moduleRoots(job.Snapshot.SnapshotDir, manifestDirs, files)
	owned := map[string][]string{}
	for _, file := range rs {
		if root := roots.owner(path.Dir(file)); root != "" {
			owned[root] = append(owned[root], file)
		}
	}
	var out []moduleTask
	index := 0
	for _, root := range manifestDirs {
		if !roots[root] {
			continue
		}
		patterns := []string{"."}
		if scopePaths != nil {
			set := map[string]bool{}
			for _, sp := range scopePaths {
				switch {
				case sp == "" || sp == "." || pack.UnderDir(root, sp):
					set["."] = true
				case pack.UnderDir(sp, root):
					set[pack.RelTo(sp, root)] = true
				}
			}
			patterns = patterns[:0]
			if set["."] {
				patterns = append(patterns, ".")
			} else {
				for p := range set {
					patterns = append(patterns, p)
				}
				sort.Strings(patterns)
			}
		}
		var inScope []string
		for _, f := range owned[root] {
			if scopeCovers(pack.RelTo(f, root), patterns) {
				inScope = append(inScope, f)
			}
		}
		if len(inScope) == 0 {
			continue
		}
		key := name
		if root != "." {
			index++
			key = fmt.Sprintf("%s.m%02d", name, index)
		}
		out = append(out, moduleTask{Key: key, Title: title + " in " + root, Dir: root, Patterns: patterns, Files: inScope, Roots: roots})
	}
	if len(out) == 0 && sourceInScope(m, scope) {
		reason := ReasonScopeNoPackage
		if len(roots) == 0 {
			reason = ReasonManifestMissing
		}
		return planResult{Placeholder: reason}, nil
	}
	return planResult{Modules: out}, nil
}

func sourceInScope(m source.Manifest, scope domain.Scope) bool {
	return pack.SourceFiles(m, scope)["rust"] > 0
}

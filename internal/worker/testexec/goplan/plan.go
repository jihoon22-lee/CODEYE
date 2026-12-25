// Package goplan derives disjoint Go test commands from a snapshot. The
// report builder repeats this plan before accepting source locations from
// a failed command. Neither side enumerates a mutable working directory.
package goplan

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const (
	// A package already has a nine-minute Go test timeout. Four independent
	// packages can exceed a whole conversation even when each fits on its own.
	minPackages      = 4
	maxParts         = 8
	maxExtra         = 32
	maxArgumentBytes = 32 << 10
)

// Tests leaves small modules and explicit -run selections alone. A split
// module gets a separate task, streams and result document per part. Even
// directories with no tests must be built once, as with the original command.
func Tests(modules []govet.ModuleTask, files map[string]source.Entry, dirs []string, split bool) []govet.ModuleTask {
	var out []govet.ModuleTask
	extra := maxExtra
	for _, m := range modules {
		inScope := govet.GoFilesInScope(files, dirs, m.ModuleDir, m.Patterns)
		if !slices.ContainsFunc(inScope, func(p string) bool { return strings.HasSuffix(p, "_test.go") }) {
			continue
		}
		if split && extra > 0 {
			if parts := partition(m, inScope, min(extra+1, maxParts)); len(parts) > 0 {
				out = append(out, parts...)
				extra -= len(parts) - 1
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

func partition(m govet.ModuleTask, files []string, limit int) []govet.ModuleTask {
	// An explicit list of selected files or subpackages can overlap. Never
	// broaden one to a recursive pattern. Keep the original selection intact.
	if len(m.Patterns) != 1 || !strings.HasSuffix(m.Patterns[0], "/...") {
		return nil
	}
	var packages []string
	hasTest := map[string]bool{}
	hasChild := map[string]bool{}
	n := 0
	for _, file := range files {
		dir := pack.RelTo(pack.DirOf(file), m.ModuleDir)
		if _, found := hasTest[dir]; !found {
			// The go command interprets ... and a list of .go arguments
			// specially. Keep its original patterns in ambiguous cases.
			if strings.Contains(dir, "...") || strings.HasSuffix(dir, ".go") {
				return nil
			}
			hasTest[dir] = false
			packages = append(packages, dir)
			for parent := dir; parent != "."; {
				parent = path.Dir(parent)
				if hasChild[parent] {
					break
				}
				hasChild[parent] = true
			}
		}
		if !hasTest[dir] && strings.HasSuffix(file, "_test.go") {
			hasTest[dir] = true
			n++
		}
	}
	if n < minPackages {
		return nil
	}
	slices.Sort(packages)
	parts := make([]govet.ModuleTask, min(n, limit))
	for i := range parts {
		parts[i] = govet.ModuleTask{Key: fmt.Sprintf("%s.p%02d", m.Key, i+1), ModuleDir: m.ModuleDir}
	}
	// Distribute the test packages evenly. Preserve recursive matching at
	// leaves so build constraints still apply, and name a parent directly
	// when the plan already includes its descendants.
	tests, other := 0, 0
	for _, dir := range packages {
		pattern := dir
		if dir != "." {
			pattern = "./" + dir
		}
		if !hasChild[dir] {
			pattern += "/..."
		}
		i := other % len(parts)
		if hasTest[dir] {
			i = tests % len(parts)
			tests++
		} else {
			other++
		}
		parts[i].Patterns = append(parts[i].Patterns, pattern)
	}
	for i := range parts {
		p := &parts[i]
		args := strings.Join(p.Patterns, " ")
		if len(args) > maxArgumentBytes {
			return nil
		}
		p.Title = fmt.Sprintf("Go 테스트 %d/%d · %s · %s", i+1, len(parts), args, m.ModuleDir)
	}
	return parts
}

// Arguments is the command after the executable. The report verifies a
// partition's complete argument list, including its optional race check.
func Arguments(patterns []string, run string, race bool) []string {
	args := []string{"test", "-json", "-vet=off", "-count=1", "-timeout=9m"}
	if run != "" {
		args = append(args, "-run", run)
	}
	if race {
		args = append(args, "-race")
	}
	return append(args, patterns...)
}

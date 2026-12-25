package testexec

import (
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// A wildcard may silently omit a package whose files all have build
// constraints. Naming that same directory directly, or giving a wildcard
// no matching packages, can make go test fail. Keep the original command
// unless each part has a portable test file and every explicitly named
// directory has a portable Go file. Work only from the sealed snapshot.
func stableGoSelections(job analysis.Job, original, proposed []govet.ModuleTask) []govet.ModuleTask {
	if !slices.ContainsFunc(proposed, func(m govet.ModuleTask) bool { return strings.Contains(m.Key, ".p") }) {
		return proposed
	}
	byDir := map[string][]source.Entry{}
	for _, e := range job.Snapshot.Manifest.Entries {
		name := path.Base(e.Path)
		if e.Kind == "file" && strings.HasSuffix(name, ".go") && name[0] != '.' && name[0] != '_' {
			dir := path.Dir(e.Path)
			byDir[dir] = append(byDir[dir], e)
		}
	}
	var count int
	var size int64
	portable := func(e source.Entry) bool {
		if e.Size == nil || *e.Size <= 0 || *e.Size > maxGoTestFileBytes || count >= maxGoTestSourceFiles || size+*e.Size > maxGoTestSourceBytes {
			return false
		}
		count++
		size += *e.Size
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, e.Path)
		if err != nil || domain.Digest(body) != e.SHA256 {
			return false
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Path, body, parser.ImportsOnly|parser.ParseComments)
		if err != nil || !unconditionalGoFile(e.Path, f) {
			return false
		}
		for _, imp := range f.Imports {
			if s, _ := strconv.Unquote(imp.Path.Value); s == "C" {
				return false
			}
		}
		return true
	}
	// Preserve the numbering of other modules and the extra-task bound.
	fallback := map[string]bool{}
	for _, m := range proposed {
		key, _, split := strings.Cut(m.Key, ".p")
		if !split || fallback[key] {
			continue
		}
		hasTest := false
		for _, pattern := range m.Patterns {
			dir, wild := strings.CutSuffix(pattern, "/...")
			if wild && hasTest {
				continue
			}
			hasFile := false
			for _, e := range byDir[path.Join(m.ModuleDir, dir)] {
				test := strings.HasSuffix(e.Path, "_test.go")
				if (wild || hasFile) && !test {
					continue
				}
				if !portable(e) {
					continue
				}
				hasFile = true
				hasTest = hasTest || test
				if hasTest {
					break
				}
			}
			if !wild && !hasFile {
				fallback[key] = true
				break
			}
		}
		if !hasTest {
			fallback[key] = true
		}
	}
	if len(fallback) == 0 {
		return proposed
	}
	var out []govet.ModuleTask
	for _, m := range proposed {
		parent, n, _ := strings.Cut(m.Key, ".p")
		if !fallback[parent] {
			out = append(out, m)
			continue
		}
		if n == "01" {
			for _, whole := range original {
				if whole.Key == parent {
					out = append(out, whole)
					break
				}
			}
		}
	}
	return out
}

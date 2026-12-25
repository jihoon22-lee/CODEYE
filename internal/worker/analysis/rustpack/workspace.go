package rustpack

import (
	"path"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// A directory inside a workspace is not an independent package just
// because it is absent from members. Cargo can add path dependencies,
// and will refuse an unlisted package that still belongs to a workspace.
// Only a separate root or a literal exclusion provides a boundary there.
type cargoManifest struct {
	Package *struct {
		Name      string  `toml:"name"`
		Workspace *string `toml:"workspace"`
	} `toml:"package"`
	Workspace *struct {
		Members []string `toml:"members"`
		Exclude []string `toml:"exclude"`
	} `toml:"workspace"`
}

func (m cargoManifest) independentOf(parent cargoManifest, rel string) bool {
	if m.Workspace != nil {
		return true
	}
	if m.Package == nil || m.Package.Name == "" || m.Package.Workspace != nil {
		return false
	}
	w := parent.Workspace
	if w == nil {
		return parent.Package != nil && parent.Package.Name != "" && parent.Package.Workspace == nil
	}
	if len(w.Exclude) == 0 {
		return false
	}
	// An explicit member takes precedence over exclude, unlike a member
	// selected by a glob. Cargo treats exclusions as directory prefixes.
	if slices.ContainsFunc(w.Members, func(s string) bool { return path.Clean(s) == rel }) {
		return false
	}
	for _, exclude := range w.Exclude {
		if exclude != "" && pack.UnderDir(rel, path.Clean(exclude)) {
			return true
		}
	}
	return false
}

type cargoRoots map[string]bool

// owner finds the closest independent root. Paths are snapshot-relative.
func (r cargoRoots) owner(dir string) string {
	for ; dir != "." && dir != "/"; dir = path.Dir(dir) {
		if r[dir] {
			return dir
		}
	}
	if r["."] {
		return "."
	}
	return ""
}

// Read only the sealed copies of manifests that can affect nesting. All
// consumers use the same roots even before permission to execute Cargo.
// Unknown or over-budget input keeps the original, enclosing selection.
func moduleRoots(snapshot string, dirs []string, files map[string]source.Entry) cargoRoots {
	roots := cargoRoots{}
	seen := map[string]cargoManifest{}
	remaining := int64(32 << 20)
	read := func(dir string) cargoManifest {
		if d, ok := seen[dir]; ok {
			return d
		}
		var d cargoManifest
		e := files[path.Join(dir, "Cargo.toml")]
		if e.Size != nil && *e.Size > 0 && *e.Size <= 1<<20 && *e.Size <= remaining && snapshot != "" {
			remaining -= *e.Size
			body, err := govet.ReadSnapshotFile(snapshot, e.Path)
			if err == nil && domain.Digest(body) == e.SHA256 {
				if toml.Unmarshal(body, &d) != nil {
					d = cargoManifest{}
				}
			}
		}
		seen[dir] = d
		return d
	}
	// The root sorts after names beginning with a hyphen. Other parents
	// precede their descendants in the sorted list.
	if slices.Contains(dirs, ".") {
		roots["."] = true
	}
	for _, dir := range dirs {
		if dir == "." {
			continue
		}
		outer := roots.owner(path.Dir(dir))
		if outer == "" || read(dir).independentOf(read(outer), pack.RelTo(dir, outer)) {
			roots[dir] = true
		}
	}
	return roots
}

package jsts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

func snapshotOf(t *testing.T, tree map[string]string) (string, map[string]source.Entry) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]source.Entry{}
	for p, body := range tree {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		files[p] = source.Entry{Path: p, Kind: "file", SHA256: obsdoc.SHA256Hex([]byte(body))}
	}
	return dir, files
}

// TC-1383: the pinned TypeScript version is read as data from the nearest
// package.json that names it, preferring an unambiguous lockfile, and
// compared by major.minor.
func TestRepositoryTypeScript(t *testing.T) {
	pnpm := "importers:\n  .:\n    devDependencies:\n      typescript:\n        specifier: ~5.9.3\n        version: 5.9.3\n"
	cases := []struct {
		name string
		tree map[string]string
		dir  string
		want string
	}{
		{"tilde", map[string]string{"app/package.json": `{"devDependencies":{"typescript":"~5.8.3"}}`}, "app", "5.8"},
		{"caret", map[string]string{"package.json": `{"dependencies":{"typescript":"^6.0.2"}}`}, ".", "6.0"},
		{"major", map[string]string{"package.json": `{"devDependencies":{"typescript":"^5"}}`}, ".", "5"},
		{"ancestor", map[string]string{"package.json": `{"devDependencies":{"typescript":"5.9.3"}}`, "web/package.json": `{"name":"web"}`}, "web", "5.9"},
		{"package-lock", map[string]string{"package.json": `{"devDependencies":{"typescript":"^5.4.0"}}`,
			"package-lock.json": `{"packages":{"node_modules/typescript":{"version":"5.9.2"}}}`}, ".", "5.9"},
		{"pnpm", map[string]string{"web/package.json": `{"devDependencies":{"typescript":"~5.9.3"}}`, "web/pnpm-lock.yaml": pnpm}, "web", "5.9"},
		{"tag", map[string]string{"package.json": `{"devDependencies":{"typescript":"latest"}}`}, ".", ""},
		{"workspace", map[string]string{"package.json": `{"devDependencies":{"typescript":"workspace:*"}}`}, ".", ""},
		{"none", map[string]string{"package.json": `{"devDependencies":{"vite":"^7"}}`}, ".", ""},
	}
	for _, c := range cases {
		dir, files := snapshotOf(t, c.tree)
		if got := RepositoryTypeScript(dir, files, c.dir); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		repo, checked string
		differs       bool
	}{{"5.8", "6.0.3", true}, {"5.9", "6.0.3", true}, {"6.0", "6.0.3", false}, {"6", "6.0.3", false}, {"5", "6.0.3", true}, {"", "6.0.3", false}, {"5.8", "", false}} {
		if got := CompilerDiffers(c.repo, c.checked); got != c.differs {
			t.Errorf("%q vs %q: %v", c.repo, c.checked, got)
		}
	}
}

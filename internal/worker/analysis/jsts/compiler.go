package jsts

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// LimCompilerVersionDiffers is the limitation of a type-checking task (tsc,
// type-aware ESLint) run with a TypeScript release whose major.minor is not
// the one the repository pins (docs/ANALYZERS.md#저장소와-다른-컴파일러-판,
// docs/DECISIONS.md A163). The envelope property PropRepositoryTypeScript
// holds the repository's version; the report folds the task's diagnostics.
const LimCompilerVersionDiffers = "compiler_version_differs"

// PropRepositoryTypeScript is the envelope property with the TypeScript
// version (major.minor, or major) the repository pins.
const PropRepositoryTypeScript = "repository_typescript"

var (
	versionPrefix = regexp.MustCompile(`^\s*(?:[~^=]|>=|v)*\s*([0-9]+)(?:\.([0-9]+|[xX*]))?`)
	pnpmVersion   = regexp.MustCompile(`(?m)^\s+typescript:\s*\n\s+specifier:[^\n]*\n\s+version:\s*'?([0-9]+)\.([0-9]+)\.`)
)

// RepositoryTypeScript is the TypeScript version the repository pins for the
// module dir, read as data: the nearest package.json at dir or above it whose
// dependencies or devDependencies name typescript, and, when that
// directory's lockfile resolves it unambiguously (package-lock.json's root
// node_modules/typescript, or every typescript importer of pnpm-lock.yaml
// agreeing), the resolved version instead of the range. It is major.minor
// ("5.8"), or the major alone for a range that names no minor ("^5"), and ""
// when nothing pins a version (a tag, a workspace or alias specifier, no
// typescript dependency). Nothing is run.
func RepositoryTypeScript(snapshotDir string, files map[string]source.Entry, dir string) string {
	for d := dir; ; d = path.Dir(d) {
		if spec, ok := packageTypeScript(snapshotDir, files, Join(d, "package.json")); ok {
			if v := lockedTypeScript(snapshotDir, files, d); v != "" {
				return v
			}
			return rangeVersion(spec)
		}
		if d == "." || d == "/" || d == "" {
			return ""
		}
	}
}

func readData(snapshotDir string, files map[string]source.Entry, p string) ([]byte, bool) {
	e, ok := files[p]
	if !ok {
		return nil, false
	}
	b, err := govet.ReadSnapshotFile(snapshotDir, p)
	if err != nil || obsdoc.SHA256Hex(b) != e.SHA256 {
		return nil, false
	}
	return b, true
}

func packageTypeScript(snapshotDir string, files map[string]source.Entry, p string) (string, bool) {
	b, ok := readData(snapshotDir, files, p)
	if !ok {
		return "", false
	}
	var pkg struct {
		Dependencies    map[string]any `json:"dependencies"`
		DevDependencies map[string]any `json:"devDependencies"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return "", false
	}
	for _, deps := range []map[string]any{pkg.Dependencies, pkg.DevDependencies} {
		if s, ok := deps["typescript"].(string); ok {
			return s, true
		}
	}
	return "", false
}

func lockedTypeScript(snapshotDir string, files map[string]source.Entry, dir string) string {
	if b, ok := readData(snapshotDir, files, Join(dir, "package-lock.json")); ok {
		var lock struct {
			Packages map[string]struct {
				Version string `json:"version"`
			} `json:"packages"`
		}
		if json.Unmarshal(b, &lock) == nil {
			return exactVersion(lock.Packages["node_modules/typescript"].Version)
		}
	}
	if b, ok := readData(snapshotDir, files, Join(dir, "pnpm-lock.yaml")); ok {
		found := ""
		for _, m := range pnpmVersion.FindAllStringSubmatch(string(b), -1) {
			v := m[1] + "." + m[2]
			if found != "" && found != v {
				return ""
			}
			found = v
		}
		return found
	}
	return ""
}

// exactVersion is the major.minor of a resolved version ("5.8.3").
func exactVersion(v string) string {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 || !digits(parts[0]) || !digits(parts[1]) {
		return ""
	}
	return parts[0] + "." + parts[1]
}

// rangeVersion is the major.minor (or major) of the lowest version a
// package.json range names; "" for anything else.
func rangeVersion(spec string) string {
	if strings.ContainsAny(spec, ":/|") || strings.Contains(spec, " - ") {
		return ""
	}
	m := versionPrefix.FindStringSubmatch(spec)
	if m == nil {
		return ""
	}
	if m[2] == "" || !digits(m[2]) {
		return m[1]
	}
	return m[1] + "." + m[2]
}

func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// CompilerDiffers reports a repository version (RepositoryTypeScript) that
// is not the checked compiler's: major.minor against major.minor, or the
// major alone when the repository names only a major.
func CompilerDiffers(repository, checked string) bool {
	if repository == "" || checked == "" {
		return false
	}
	c := exactVersion(checked)
	if c == "" {
		return false
	}
	if !strings.Contains(repository, ".") {
		return repository != strings.SplitN(c, ".", 2)[0]
	}
	return repository != c
}

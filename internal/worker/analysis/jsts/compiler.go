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

// LimCompilerVersionDiffers is the limitation of a tsc task run with a
// TypeScript release the repository's pin excludes (docs/ANALYZERS.md
// #저장소와-다른-컴파일러-판, docs/DECISIONS.md A163). The envelope property
// PropRepositoryTypeScript holds the repository's version; the report shows
// both versions and folds the task's diagnostics. Type-aware ESLint does not
// record it.
const LimCompilerVersionDiffers = "compiler_version_differs"

// PropRepositoryTypeScript is the envelope property with the TypeScript
// version (major.minor, or major) the repository pins.
const PropRepositoryTypeScript = "repository_typescript"

// maxSpec bounds the package.json specifier the parser looks at.
const maxSpec = 64

var (
	// versionPrefix is a whole single-version specifier: an optional ^, ~,
	// = or v, then major[.minor[.patch]] where minor and patch may be x or
	// *, then an optional prerelease. Ranges with an operator such as >=, a
	// union (||), * or a tag do not match.
	versionPrefix = regexp.MustCompile(`^(\^|~|=|v)?([0-9]{1,4})(?:\.([0-9]{1,4}|[xX*])(?:\.(?:[0-9]{1,4}|[xX*]))?)?(?:-[0-9A-Za-z.-]{1,32})?$`)
	pnpmVersion   = regexp.MustCompile(`(?m)^\s+typescript:\s*\n\s+specifier:[^\n]{0,64}\n\s+version:\s*'?([0-9]{1,4})\.([0-9]{1,4})\.[0-9]{1,4}\b`)
)

// RepositoryTypeScript is the TypeScript version the repository pins for the
// module dir, read as data: the nearest package.json at dir or above it whose
// dependencies or devDependencies name typescript, and, when that
// directory's lockfile resolves it unambiguously (package-lock.json's root
// node_modules/typescript, or every typescript importer of pnpm-lock.yaml
// agreeing), the resolved version instead of the range. It is major.minor
// ("5.8"), or the major alone for a range that names no minor ("^5"), and ""
// when nothing pins a version (a tag, a workspace or alias specifier, no
// typescript dependency, a range such as ">=5" or "^5 || ^6" that names no
// single major). Nothing is run.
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
	if len(v) > maxSpec {
		return ""
	}
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 || !digits(parts[0]) || !digits(parts[1]) {
		return ""
	}
	return parts[0] + "." + parts[1]
}

// rangeVersion is what a single-version package.json specifier allows: the
// major.minor for an exact version, = or v, a tilde, or a caret on major 0
// ("~5.8.3", "5.8.3", "^0.9.1"); the major alone for a caret or a version
// without a numeric minor ("^5.8.0", "5", "5.x"). Anything else, including
// >=, ||, *, "latest" and over-long input, is "": no single release line,
// so no difference can be claimed.
func rangeVersion(spec string) string {
	spec = strings.TrimSpace(spec)
	if len(spec) > maxSpec {
		return ""
	}
	m := versionPrefix.FindStringSubmatch(spec)
	if m == nil {
		return ""
	}
	op, major, minor := m[1], m[2], m[3]
	if !digits(minor) || (op == "^" && major != "0") {
		return major
	}
	return major + "." + minor
}

// digits reports a numeric version part of at most four digits.
func digits(s string) bool {
	return s != "" && len(s) <= 4 && strings.Trim(s, "0123456789") == ""
}

// CompilerDiffers reports a repository version (RepositoryTypeScript) that
// excludes the checked compiler: major.minor against major.minor, or the
// major alone when the repository names only a major. An empty or
// unparsable version on either side is no difference.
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

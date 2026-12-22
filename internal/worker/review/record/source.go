package record

import (
	"path"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/docpath"
)

// MarkdownDirectivePath permits only Markdown guidance with an API reference.
func MarkdownDirectivePath(p string) bool {
	return domain.ValidateEvidencePath(p) == nil &&
		slices.Contains([]string{".md", ".markdown"}, strings.ToLower(path.Ext(p))) &&
		slices.Contains([]string{docpath.Design, docpath.Readme}, docpath.Classify(p))
}

// ValidDirectivePath constrains docstring provenance to its own project scope.
func (e Excerpt) ValidDirectivePath() bool {
	if e.DirectivePath == "" {
		return true
	}
	if e.Kind != "document" || SourceKind(e.Path) != "code" || !ScopeUnder(e.Path, e.DocumentScope()) {
		return false
	}
	markdown := MarkdownDirectivePath(e.DirectivePath)
	switch path.Ext(e.Path) {
	case ".py":
		return markdown || SphinxDirectivePath(e.DirectivePath)
	case ".rs":
		return markdown
	}
	return false
}

// SphinxDirectivePath is an authored reStructuredText guidance page.
func SphinxDirectivePath(p string) bool {
	return domain.ValidateEvidencePath(p) == nil && strings.EqualFold(path.Ext(p), ".rst") &&
		slices.Contains([]string{docpath.Design, docpath.Readme}, docpath.Classify(p))
}

// IsRustAPIDocument reports source documentation selected through an authored guide.
func (e Excerpt) IsRustAPIDocument() bool {
	return e.Kind == "document" && path.Ext(e.Path) == ".rs" && e.DirectivePath != "" && e.ValidDirectivePath()
}

// DocumentPath identifies the authored documentation page.
func (e Excerpt) DocumentPath() string {
	if e.DirectivePath != "" {
		return e.DirectivePath
	}
	return e.Path
}

func (e Excerpt) DocumentScope() string { return docpath.Scope(e.DocumentPath()) }

// IsJavaAPIDocument reports a document excerpt taken from a production Java
// source path. The producer matches its range to a complete attached comment.
func (e Excerpt) IsJavaAPIDocument() bool {
	return e.Kind == "document" && docpath.JavaAPIPath(e.Path)
}

// Source classification of snapshot paths. It decides from a path alone
// whether an excerpt is code or a test. It reads no file and parses no
// language.

// sourceExtensions are the extensions that make a path source of a language
// ecosystem: the analyzer packs' definition of an ecosystem in scope
// (pack.SourceFiles, docs/ANALYZERS.md#범위에-없는-생태계와-팩-공백).
var sourceExtensions = map[string]string{
	".go": "go",
	".py": "python", ".pyi": "python",
	".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "javascript", ".tsx": "javascript", ".mts": "javascript", ".cts": "javascript",
	".java": "java",
	".rs":   "rust",
	".c":    "cpp", ".cc": "cpp", ".cpp": "cpp", ".cxx": "cpp", ".c++": "cpp",
	".h": "cpp", ".hh": "cpp", ".hpp": "cpp", ".hxx": "cpp", ".h++": "cpp",
}

// SourceEcosystem returns the language ecosystem of a source path ("go",
// "python", "javascript", "rust", "cpp"), or "" when the path is no source.
func SourceEcosystem(p string) string {
	return sourceExtensions[strings.ToLower(path.Ext(p))]
}

// IsTestPath reports whether a source path is a test file by the naming
// convention of its ecosystem:
//
//   - Go: *_test.go only (a directory name never makes a Go test);
//   - Python: test_*.py, *_test.py, conftest.py, or a test/tests directory;
//   - JS/TS: test.js, test.ts, *.test.*, *.test-d.ts and *.spec.*, or a __tests__/test/tests directory;
//   - Rust: tests.rs, or a tests directory (integration tests);
//   - C/C++: test_*, *_test, *_tests, *_unittest, *-test, or a test/tests
//     directory.
//
// Tests inside a source file (Rust #[cfg(test)], doctests) stay code.
func IsTestPath(p string) bool {
	lower := strings.ToLower(p)
	eco := SourceEcosystem(lower)
	if eco == "" {
		return false
	}
	segs := strings.Split(lower, "/")
	base := segs[len(segs)-1]
	dirs := segs[:len(segs)-1]
	stem := strings.TrimSuffix(base, path.Ext(base))
	inDir := func(names ...string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return slices.Contains(names, d) })
	}
	switch eco {
	case "go":
		return strings.HasSuffix(base, "_test.go")
	case "python":
		return strings.HasPrefix(base, "test_") || strings.HasSuffix(stem, "_test") || base == "conftest.py" || inDir("test", "tests")
	case "javascript":
		return jsTestFile(base) || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || inDir("__tests__", "test", "tests")
	case "java":
		return inDir("test") || strings.HasSuffix(base, "Test.java") || strings.HasSuffix(base, "Tests.java")
	case "rust":
		return base == "tests.rs" || inDir("tests")
	}
	return strings.HasPrefix(stem, "test_") || strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_tests") ||
		strings.HasSuffix(stem, "_unittest") || strings.HasSuffix(stem, "-test") || inDir("test", "tests")
}

func jsTestFile(base string) bool {
	return base == "test.js" || base == "test.ts" || strings.HasSuffix(base, ".test-d.ts")
}

// SourceKind returns the excerpt kind a path may carry as source: "test"
// for a test path, "code" for other source and "" for no source.
func SourceKind(p string) string {
	switch {
	case SourceEcosystem(p) == "":
		return ""
	case IsTestPath(p):
		return "test"
	}
	return "code"
}

// testFileName reports a test file by the naming convention of its language
// alone, no directory: the names IsTestPath counts (Go *_test.go; Python
// test_*, *_test and conftest.py; JS/TS test.js, *.test.*, *.spec.*,
// *.test-d.ts; Java *Test.java and *Tests.java; Rust tests.rs; C/C++
// test_*, *_test, *_tests, *_unittest and *-test).
func testFileName(p string) bool {
	lower := strings.ToLower(p)
	eco := SourceEcosystem(lower)
	if eco == "" {
		return false
	}
	base := lower[strings.LastIndex(lower, "/")+1:]
	stem := strings.TrimSuffix(base, path.Ext(base))
	switch eco {
	case "go":
		return strings.HasSuffix(base, "_test.go")
	case "python":
		return strings.HasPrefix(base, "test_") || strings.HasSuffix(stem, "_test") || base == "conftest.py"
	case "javascript":
		return jsTestFile(base) || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec")
	case "java":
		b := p[strings.LastIndex(p, "/")+1:]
		return strings.HasSuffix(b, "Test.java") || strings.HasSuffix(b, "Tests.java")
	case "rust":
		return base == "tests.rs"
	}
	return strings.HasPrefix(stem, "test_") || strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_tests") ||
		strings.HasSuffix(stem, "_unittest") || strings.HasSuffix(stem, "-test")
}

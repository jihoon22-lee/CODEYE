// Package explore describes the project files a model may read: the source a
// file tool reads from, which applies every gate before a line leaves the
// platform, and the codes of the files it refuses.
package explore

import (
	"fmt"
	"regexp"
	"strings"
)

// Refusal codes of a file no line is served of (never content): a path that
// is no file of the snapshot, a file the snapshot excludes or a symbolic
// link; a file the secrets screen withholds or whose path names a
// credential; a generated file; a file larger than a read serves or not
// UTF-8 text; and a file below a build output or installed dependency
// directory (build, dist, target, coverage, htmlcov, site-packages, venv,
// __pycache__, node_modules), which is not the project's source.
const (
	RefuseNotInSnapshot = "not_in_snapshot"
	RefuseExcluded      = "excluded_from_snapshot"
	RefuseSymlink       = "symlink"
	RefuseWithheld      = "secret_withheld"
	RefuseGenerated     = "generated_file"
	RefuseTooLarge      = "file_too_large"
	RefuseUnreadable    = "unreadable"
	RefuseNotProject    = "not_project_source"
)

// File is one path a read may be asked for, with its size.
type File struct {
	Path string
	Size int64
}

// FileFilter selects a file or subtree and, optionally, a pattern within it.
// The zero value includes the whole project.
type FileFilter struct {
	Prefix string
	Glob   *regexp.Regexp
}

func (f FileFilter) Matches(p string) bool {
	return (f.Prefix == "" || p == f.Prefix || strings.HasPrefix(p, f.Prefix+"/")) &&
		(f.Glob == nil || f.Glob.MatchString(p))
}

// Source is the screened snapshot of one analysis.
type Source interface {
	// Files lists the paths that pass the path-level gates, sorted.
	Files() []File
	// Lines returns the text lines of path after every gate, or the
	// refusal code. An error is a failure of the snapshot itself.
	Lines(path string) ([]string, string, error)
}

// Glob turns a file name pattern into the anchored regular expression a
// path matches: * within one path segment, ** across segments (**/ also
// matches no directory), ? one character other than /, {a,b} one of the
// alternatives (not nested); every other character stands for itself. A
// pattern without / matches the last path segment.
func Glob(glob string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	if !strings.Contains(glob, "/") {
		b.WriteString("(?:.*/)?")
	}
	brace := false
	for i := 0; i < len(glob); i++ {
		switch ch := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case ch == '*':
			b.WriteString("[^/]*")
		case ch == '?':
			b.WriteString("[^/]")
		case ch == '{' && !brace:
			brace = true
			b.WriteString("(?:")
		case ch == '{':
			return nil, fmt.Errorf("nested {")
		case ch == '}' && brace:
			brace = false
			b.WriteString(")")
		case ch == ',' && brace:
			b.WriteString("|")
		default:
			b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	if brace {
		return nil, fmt.Errorf("unclosed {")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

package toolsettings

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TC-1247: the record grades the report's display only. No screening,
// withholding or analyzer reads it: only the worker that writes it, the
// result manifest that carries it and the report builder import the
// package.
func TestOnlyTheReportReadsTheRecord(t *testing.T) {
	allowed := map[string]bool{"internal/report": true, "internal/worker/run": true, "internal/worker/analysis": true, "internal/toolsettings": true}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasSuffix(path, "/internal/toolsettings") {
				rel, _ := filepath.Rel(root, filepath.Dir(p))
				if !allowed[filepath.ToSlash(rel)] {
					t.Errorf("%s reads the repository's tool settings", p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

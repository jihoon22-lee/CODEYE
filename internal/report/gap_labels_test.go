package report

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// stringConsts maps the name of every string constant declared in the
// repository's internal packages to its value, so a gap code written as a
// constant of another package resolves like a literal.
func stringConsts(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if s, err := strconv.Unquote(lit.Value); err == nil {
								out[name.Name] = s
							}
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// emittedGapCodes reads the builder's source for every gap code it can add:
// the second argument of each add(section, code, subject, detail) call, the
// codes a switch in the gap builder names, and the per-kind codes of the
// review ledger. A code composed from a prefix and a value is expanded over
// the values the builder takes from a closed set.
func emittedGapCodes(t *testing.T) []string {
	t.Helper()
	consts := stringConsts(t)
	codes := map[string]bool{}
	resolve := func(e ast.Expr) {
		switch x := e.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				codes[s] = true
			}
		case *ast.Ident:
			if s, ok := consts[x.Name]; ok {
				codes[s] = true
			}
		case *ast.SelectorExpr:
			if s, ok := consts[x.Sel.Name]; ok {
				codes[s] = true
			}
		}
	}
	fset := token.NewFileSet()
	files := []string{"sections_overview.go", "dependencies.go", "build_context.go", "review_slices.go"}
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			inGaps := fn.Name.Name == "gaps"
			ast.Inspect(fn, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "add" && len(x.Args) == 4 {
						if be, ok := x.Args[1].(*ast.BinaryExpr); ok {
							if lit, ok := be.X.(*ast.BasicLit); ok {
								codes[strings.Trim(lit.Value, `"`)+"*"] = true
							}
						} else {
							resolve(x.Args[1])
						}
					}
				case *ast.SwitchStmt:
					// The limitation switch of the gap builder (switch code, detail := splitCode(l))
					// names the limitation codes it turns into gaps.
					if as, ok := x.Init.(*ast.AssignStmt); inGaps && ok && len(as.Rhs) == 1 {
						if call, ok := as.Rhs[0].(*ast.CallExpr); ok {
							if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "splitCode" {
								for _, c := range x.Body.List {
									for _, e := range c.(*ast.CaseClause).List {
										resolve(e)
									}
								}
							}
						}
					}
				case *ast.AssignStmt:
					if len(x.Lhs) == 1 && len(x.Rhs) == 1 {
						if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name == "code" {
							resolve(x.Rhs[0])
						}
					}
				case *ast.CompositeLit:
					// ledgerGaps lists its kinds as {code, count} pairs.
					for _, e := range x.Elts {
						if cl, ok := e.(*ast.CompositeLit); ok && len(cl.Elts) == 2 {
							resolve(cl.Elts[0])
						}
					}
				}
				return true
			})
		}
	}
	// Prefixed codes: expand over their closed value sets.
	for p := range codes {
		if !strings.HasSuffix(p, "*") {
			continue
		}
		delete(codes, p)
		switch strings.TrimSuffix(p, "*") {
		case "task_":
			for _, s := range []domain.TaskStatus{domain.TaskQueued, domain.TaskBlocked, domain.TaskRunning, domain.TaskFailed, domain.TaskTimedOut, domain.TaskCancelled, domain.TaskUnsupported, domain.TaskSkippedPolicy, domain.TaskBudgetExhausted} {
				codes["task_"+string(s)] = true
			}
		case "model_input_":
			codes["model_input_"+ScreenNotScreened] = true
			codes["model_input_"+ScreenFailed] = true
		case "discovery_":
			for _, s := range []string{"not_planned", "not_succeeded", DiscoveryMissing, DiscoveryRejected} {
				codes["discovery_"+s] = true
			}
		case "role_":
			for _, s := range []string{"not_planned", "not_succeeded", "accepted_incomplete", "result_missing", "result_rejected", "skipped"} {
				codes["role_"+s] = true
			}
		case "review_scope_":
			for _, s := range []string{"not_succeeded", "result_missing", "result_rejected", "skipped"} {
				codes["review_scope_"+s] = true
			}
		case "document_":
			for _, s := range []string{"budget_exceeded", "excluded", "unreadable"} {
				codes["document_"+s] = true
			}
		default:
			t.Errorf("gap code prefix %q has no value set in this test", p)
		}
	}
	var out []string
	for c := range codes {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// (TC-1410) Every gap code the builder can add reads as a Korean label on the screen
// (web/src/locales), in the exported report and in the pull request comment:
// a raw code is never shown where a word belongs.
func TestEveryGapCodeHasKoreanLabel(t *testing.T) {
	codes := emittedGapCodes(t)
	if len(codes) < 40 {
		t.Fatalf("only %d gap codes found; the source scan is broken: %v", len(codes), codes)
	}
	for _, c := range codes {
		if _, ok := Korean.Labels["gap."+c]; !ok {
			t.Errorf("gap code %q has no label (gap.%s in messages_ko.go)", c, c)
		}
	}
}

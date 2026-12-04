package report

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-612: OpenStored reads nothing of a body that does not hash to the digest
// stored with it, even one that is still a valid report.
func TestOpenStoredChecksTheDigestFirst(t *testing.T) {
	body := storedBody(t, filepath.Join("testdata", "builder31", "report.json.gz"))
	if _, err := OpenStored(body, domain.Digest(body)); err != nil {
		t.Fatal(err)
	}
	altered := append(append([]byte{}, body...), ' ')
	if _, err := Unmarshal(altered); err != nil {
		t.Fatalf("the altered body is no longer a report: %v", err)
	}
	_, err := OpenStored(altered, domain.Digest(body))
	if !errors.Is(err, ErrDigestMismatch) || OpenStoredReason(err) != StoredDigestMismatch {
		t.Fatalf("altered body: %v", err)
	}
	if _, err := OpenStored([]byte(`{"not":"a report"}`), domain.Digest([]byte(`{"not":"a report"}`))); err == nil || OpenStoredReason(err) != StoredInvalid {
		t.Fatalf("not a report: %v", err)
	}
}

// TC-612: no reader can forget the digest. Outside this package no code
// decodes a stored body with Unmarshal (OpenStored does it after the digest
// check), and every SQL text of cmd and internal that reads the body column
// of reports (FROM or JOIN reports) also reads body_sha256 to check it
// against. A query text is a string literal or a concatenation of literals
// and string constants of its package (such as reportColumns); a query built
// another way is not seen.
func TestStoredBodiesAreReadThroughTheDigest(t *testing.T) {
	table := regexp.MustCompile(`(?i)\b(from|join)\s+reports\b`)
	bodyColumn := regexp.MustCompile(`(?i)(^|[\s,.(])body\s*(,|$|\s+(from|join)\b)`)
	own := filepath.Join("..", "..", "internal", "report")
	checked := 0
	check := func(path, s string) {
		loc := table.FindStringIndex(s)
		if loc == nil || !strings.Contains(strings.ToLower(s[:loc[0]]), "select") {
			return
		}
		checked++
		if columns := s[:loc[0]]; bodyColumn.MatchString(columns) && !strings.Contains(columns, "body_sha256") {
			t.Errorf("%s reads reports.body without body_sha256: %s", path, s)
		}
	}
	for _, root := range []string{filepath.Join("..", "..", "cmd"), filepath.Join("..", "..", "internal")} {
		err := filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return err
			}
			pkgs, err := parser.ParseDir(token.NewFileSet(), dir, func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
			if err != nil {
				return err
			}
			for _, pkg := range pkgs {
				// The package's string constants, for concatenated queries.
				consts := map[string]string{}
				for _, file := range pkg.Files {
					for _, decl := range file.Decls {
						if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.CONST {
							for _, spec := range g.Specs {
								vs := spec.(*ast.ValueSpec)
								for i, id := range vs.Names {
									if i < len(vs.Values) {
										if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
											consts[id.Name], _ = strconv.Unquote(lit.Value)
										}
									}
								}
							}
						}
					}
				}
				var text func(e ast.Expr) string
				text = func(e ast.Expr) string {
					switch e := e.(type) {
					case *ast.BasicLit:
						if e.Kind == token.STRING {
							s, _ := strconv.Unquote(e.Value)
							return s
						}
					case *ast.Ident:
						return consts[e.Name]
					case *ast.BinaryExpr:
						if e.Op == token.ADD {
							return text(e.X) + text(e.Y)
						}
					case *ast.ParenExpr:
						return text(e.X)
					}
					return " ? "
				}
				for name, file := range pkg.Files {
					ast.Inspect(file, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.SelectorExpr:
							if id, ok := n.X.(*ast.Ident); ok && id.Name == "report" && n.Sel.Name == "Unmarshal" {
								if dir != own {
									t.Errorf("%s decodes a stored body with report.Unmarshal; use report.OpenStored", name)
								}
							}
						case *ast.BinaryExpr:
							if n.Op == token.ADD {
								check(name, text(n))
								return false
							}
						case *ast.BasicLit:
							check(name, text(n))
						}
						return true
					})
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// GetReport, the comparison's JOIN and the readers with literal queries.
	if checked < 8 {
		t.Fatalf("found only %d queries of the reports table", checked)
	}
}

// TC-613: the content policy audit of a stored revision reports, by code
// only, what today's content policy would refuse, and changes nothing about
// opening it. No pinned revision has anything to report under today's
// policy; with a predicate that refuses everything, each code shows on a
// revision that carries that kind of content, and the revision still opens.
func TestContentPolicyAuditsWithoutRefusing(t *testing.T) {
	revisions := append(storedRevisions(t), builtRevisions(t)...)
	for _, rev := range revisions {
		r, err := Unmarshal(rev.body)
		if err != nil {
			t.Fatal(err)
		}
		if got := ContentPolicy(r); len(got) != 0 {
			t.Errorf("%s: %v under today's policy", rev.name, got)
		}
	}
	for code, change := range map[string]func(*rules){
		PolicySecretInText:         func(x *rules) { x.sensitive = func([]byte) bool { return true } },
		PolicyCredentialInToolNote: func(x *rules) { x.safeDiagnosticText = func(string) bool { return false } },
		PolicyCredentialInExcerpt:  func(x *rules) { x.excerptScreen = func(string) bool { return false } },
		PolicyCredentialPath:       func(x *rules) { x.safePath = func(string) bool { return false } },
	} {
		var carried []string
		for _, rev := range revisions {
			r, err := Unmarshal(rev.body)
			if err != nil {
				t.Fatal(err)
			}
			x := currentRules()
			change(x)
			got := contentPolicy(r, x)
			if slices.Contains(got, code) {
				carried = append(carried, rev.name)
			}
			for _, c := range got {
				if !slices.Contains(PolicyCodes, c) {
					t.Fatalf("%s: unknown code %s", rev.name, c)
				}
			}
			if ValidateStored(r) != nil {
				t.Fatalf("%s no longer opens", rev.name)
			}
		}
		if len(carried) == 0 {
			t.Errorf("%s: no revision reports it", code)
		}
	}
}

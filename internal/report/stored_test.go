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
// check), and every SQL text that reads the body column of reports also
// reads body_sha256 to check it against.
func TestStoredBodiesAreReadThroughTheDigest(t *testing.T) {
	selectsBody := regexp.MustCompile(`(?is)\bselect\b.*\bfrom\s+reports\b`)
	bodyColumn := regexp.MustCompile(`(?i)(^|[\s,.(])body\s*(,|$|\s+from\b)`)
	checked := 0
	for _, root := range []string{filepath.Join("..", "..", "cmd"), filepath.Join("..", "..", "internal")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			own := filepath.Dir(path) == "."
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					if id, ok := n.X.(*ast.Ident); ok && id.Name == "report" && n.Sel.Name == "Unmarshal" && !own {
						t.Errorf("%s decodes a stored body with report.Unmarshal; use report.OpenStored", path)
					}
				case *ast.BasicLit:
					if n.Kind != token.STRING {
						return true
					}
					s, err := strconv.Unquote(n.Value)
					if err != nil || !selectsBody.MatchString(s) {
						return true
					}
					checked++
					columns := s[:strings.Index(strings.ToLower(s), "from reports")]
					if bodyColumn.MatchString(columns) && !strings.Contains(columns, "body_sha256") {
						t.Errorf("%s reads reports.body without body_sha256: %s", path, s)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 5 {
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

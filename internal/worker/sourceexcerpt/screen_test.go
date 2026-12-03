package sourceexcerpt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// sourceWithURL is a Go file the model input screen (record.Sensitive) lets
// through whole, with one connection URL at line 15.
func sourceWithURL(url string) string {
	var b strings.Builder
	b.WriteString("package db\n\nimport \"fmt\"\n\n")
	for i := range 10 {
		fmt.Fprintf(&b, "func step%d() int { return %d }\n", i, i)
	}
	b.WriteString("func dsn(user, pass, host string) string { return fmt.Sprintf(\"" + url + "\", user, pass, host) }\n")
	for i := range 10 {
		fmt.Fprintf(&b, "func after%d() int { return %d }\n", i, i)
	}
	return b.String()
}

type screenFiles struct {
	t    *testing.T
	dir  string
	root *os.Root
}

func newScreenFiles(t *testing.T) screenFiles {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return screenFiles{t, dir, root}
}

func (f screenFiles) write(name, content string) source.Entry {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0600); err != nil {
		f.t.Fatal(err)
	}
	n := int64(len(content))
	return source.Entry{Path: name, Kind: "file", Size: &n, SHA256: domain.Digest([]byte(content))}
}

// withheldWhole reports whether no line of the file gives any window and
// every window asked names the credential screen.
func (f screenFiles) withheldWhole(entry source.Entry, body string, placeholders bool) bool {
	lines := strings.Count(body, "\n")
	for line := 1; line <= lines; line++ {
		end := min(line+5, lines)
		if x, why := ReadWhy(f.root, entry, line, placeholders); why != OmitCredentialScreen || x.Text != "" {
			return false
		}
		if x, why := ReadRangeWhy(f.root, entry, line, end, placeholders); why != OmitCredentialScreen || x.Text != "" {
			return false
		}
		if _, ok := ReadDocumentRangeWith(f.root, entry, line, end, placeholders); ok {
			return false
		}
	}
	return true
}

// TC-590: a file the excerpt credential screen matches anywhere ships no
// text for any of its lines, and every window asked of it names the screen
// as the reason (so the report can say why instead of excerpt_not_stored).
// The model input screen is narrower, so the model may have read and cited
// such a file. A file that only fails to read names no screen.
func TestCredentialScreenWithholdsTheWholeFileAndSaysSo(t *testing.T) {
	f := newScreenFiles(t)
	body := sourceWithURL("postgres://app:" + "hunter2secret" + "@%s/app")
	if record.Sensitive([]byte(body)) {
		t.Fatal("fixture must pass the model input screen")
	}
	entry := f.write("db.go", body)
	for _, placeholders := range []bool{false, true} {
		if !f.withheldWhole(entry, body, placeholders) {
			t.Fatalf("a file with a literal URL password gave a window (placeholders=%v)", placeholders)
		}
	}
	changed := entry
	changed.SHA256 = strings.Repeat("0", 64)
	if _, why := ReadRangeWhy(f.root, changed, 1, 3, true); why != WindowUnreadable {
		t.Fatalf("a changed file: %q", why)
	}
	clean := f.write("clean.go", sourceWithURL("%s/%s/app"))
	if x, why := ReadRangeWhy(f.root, clean, 12, 20, false); why != "" || x.StartLine != 12 {
		t.Fatalf("a clean file: %q", why)
	}
}

// TC-595: the excerpt screen does not count a URL whose password is exactly
// a format verb or {} (A106). Everything else it matched still withholds
// the whole file, and the exception applies only for a controller that reads
// the omissions edition. Tool notes and paths keep the full screen.
func TestCredentialScreenExemptsOnlyPlaceholderURLPasswords(t *testing.T) {
	f := newScreenFiles(t)
	token := "xoxb-" + "123456789012"
	for i, url := range []string{
		"postgres://%s:%s@%s/app", "sqlserver://%v:%v@%s", "mysql://%s:%d@%s", "redis://%s:%q@%s",
		"postgres://%[1]s:%[2]s@%[3]s", "amqp://{}:{}@{}", "postgres://app:%s@%s",
	} {
		body := sourceWithURL(url)
		if excerptCredentials([]byte(body)) {
			t.Errorf("placeholder form %d still matches", i)
		}
		entry := f.write(fmt.Sprintf("exempt%d.go", i), body)
		if x, why := ReadRangeWhy(f.root, entry, 12, 20, true); why != "" || x.EndLine < 15 {
			t.Errorf("placeholder form %d: %q", i, why)
		}
		// An earlier controller refuses such a window, so without the
		// exception the file stays withheld.
		if !f.withheldWhole(entry, body, false) {
			t.Errorf("placeholder form %d gave a window for an earlier controller", i)
		}
		if SafeDiagnosticText(url) {
			t.Errorf("placeholder form %d passes the tool note screen", i)
		}
	}
	for name, text := range map[string]string{
		"literal password":                 sourceWithURL("postgres://app:" + "s3cretpass" + "@%s"),
		"word placeholder PASSWORD":        sourceWithURL("postgres://app:PASSWORD@%s"),
		"word placeholder xxx":             sourceWithURL("postgres://app:xxx@%s"),
		"word placeholder changeme":        sourceWithURL("postgres://app:changeme@%s"),
		"angle placeholder":                sourceWithURL("postgres://app:<password>@%s"),
		"masked":                           sourceWithURL("postgres://app:***@%s"),
		"URL-encoded literal":              sourceWithURL("postgres://app:p%40ss" + "word@%s"),
		"verb inside a literal":            sourceWithURL("postgres://app:pre%sfix@%s"),
		"verb then literal":                sourceWithURL("postgres://app:%sabc@%s"),
		"literal then verb":                sourceWithURL("postgres://app:abc%s@%s"),
		"escaped percent":                  sourceWithURL("postgres://app:%%s@%s"),
		"dollar placeholder":               sourceWithURL("postgres://$USER:$PASSWORD@%s"),
		"dollar brace placeholder":         sourceWithURL("postgres://${USER}:${PASSWORD}@%s"),
		"brace name placeholder":           sourceWithURL("postgres://{user}:{password}@{host}"),
		"template placeholder":             sourceWithURL("postgres://{{.User}}:{{.Password}}@%s"),
		"placeholder user, literal pass":   sourceWithURL("postgres://%s:" + "s3cretpass" + "@%s"),
		"token user, empty password":       sourceWithURL("https://" + token + ":@%s"),
		"token user, placeholder password": sourceWithURL("https://" + token + ":%s@%s"),
		"placeholder and literal URL":      sourceWithURL("postgres://%s:%s@%s") + "var other = \"postgres://app:" + "s3cretpass" + "@db\"\n",
		"fine-grained token":               "package x\nvar t = \"github_pat_" + strings.Repeat("a", 20) + "\"\n",
		"access key ID":                    "package x\nvar k = \"AKIA" + strings.Repeat("A", 16) + "\"\n",
		"gitlab token":                     "package x\nvar k = \"glpat-" + strings.Repeat("a", 20) + "\"\n",
		"npm token":                        "package x\nvar k = \"npm_" + strings.Repeat("a", 20) + "\"\n",
		"JWT":                              "package x\nvar k = \"eyJ" + "abc.def." + strings.Repeat("g", 10) + "\"\n",
		"assignment":                       "package x\nvar token = \"" + "abcdefghij" + "\"\n",
		"assignment with a brace value":    "package x\nvar password = \"{password}\"\n",
	} {
		entry := f.write("withheld.go", text)
		if !f.withheldWhole(entry, text, true) {
			t.Errorf("%s: a window was given", name)
		}
	}
	if !SafePath("db/postgres.go") || SafePath(".env") {
		t.Error("the path screen changed")
	}
}

// TC-591: the omissions edition. Only it carries omitted citations; each
// names a snapshot file, a known reason and a citation without a window.
func TestCheckReadsOmittedCitations(t *testing.T) {
	sha := strings.Repeat("a", 64)
	lookup := func(p string) (string, bool) { return sha, p != "gone.go" }
	item := Item{Path: "a.go", SHA256: sha, Anchor: 1, Excerpt: Excerpt{StartLine: 1, EndLine: 1, Text: "package a"}}
	omission := Omission{Path: "a.go", SHA256: sha, Anchor: 9, Reason: OmitCredentialScreen}
	encode := func(version string, items []Item, omitted []Omission) []byte {
		b, err := json.Marshal(Document{SchemaVersion: version, RunID: "run", AttemptID: "attempt", Snapshot: "snap", Items: items, Omitted: omitted})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	with := func(edit func(*Omission)) []Omission { o := omission; edit(&o); return []Omission{o} }
	for name, c := range map[string]struct {
		body []byte
		want string
	}{
		"accepted":               {encode(OmittedVersion, []Item{item}, []Omission{omission}), ""},
		"only omissions":         {encode(OmittedVersion, []Item{}, []Omission{omission}), ""},
		"windows only":           {encode(OmittedVersion, []Item{item}, nil), ""},
		"in the wide edition":    {encode(WideVersion, []Item{item}, []Omission{omission}), RefusedSyntax},
		"empty":                  {encode(OmittedVersion, []Item{}, nil), RefusedItemCount},
		"unknown reason":         {encode(OmittedVersion, []Item{item}, with(func(o *Omission) { o.Reason = "lost" })), RefusedItem},
		"citation with a window": {encode(OmittedVersion, []Item{item}, with(func(o *Omission) { o.Anchor = 1 })), RefusedItem},
		"other blob":             {encode(OmittedVersion, []Item{item}, with(func(o *Omission) { o.SHA256 = "b" })), RefusedItem},
		"not in the snapshot":    {encode(OmittedVersion, []Item{item}, with(func(o *Omission) { o.Path = "gone.go" })), RefusedItem},
		"credential path":        {encode(OmittedVersion, []Item{item}, with(func(o *Omission) { o.Path = ".env" })), RefusedItem},
		"twice":                  {encode(OmittedVersion, []Item{item}, []Omission{omission, omission}), RefusedItem},
	} {
		if _, got := Check(c.body, "run", "attempt", "snap", lookup); got != c.want {
			t.Errorf("%s: refused %q, want %q", name, got, c.want)
		}
	}
	if !strings.Contains(strings.Join(ReadableEditions, ","), OmittedVersion) || ItemCap(OmittedVersion) != MaxItems {
		t.Fatal("the omissions edition is not readable with the wide cap")
	}
}

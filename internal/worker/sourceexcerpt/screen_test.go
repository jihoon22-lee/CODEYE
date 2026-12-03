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

// connectionSource is a Go file the model input screen (record.Sensitive)
// lets through whole, with one line the stricter excerpt screen matches: a
// connection string built from format verbs (user:password@ shape).
func connectionSource() string {
	var b strings.Builder
	b.WriteString("package db\n\nimport \"fmt\"\n\n")
	for i := range 10 {
		fmt.Fprintf(&b, "func step%d() int { return %d }\n", i, i)
	}
	// Line 15.
	b.WriteString("func dsn(user, pass, host string) string { return fmt.Sprintf(\"postgres://%s:%s@%s/app\", user, pass, host) }\n")
	for i := range 10 {
		fmt.Fprintf(&b, "func after%d() int { return %d }\n", i, i)
	}
	return b.String()
}

// TC-590: a cited range of a file the model read whole keeps its text when
// another line of the file matches the excerpt credential screen. Before
// A106 every window of such a file was refused, so all its citations in the
// report were excerpt_not_stored.
func TestScreenedLineWithholdsOnlyItself(t *testing.T) {
	body := connectionSource()
	if record.Sensitive([]byte(body)) {
		t.Fatal("fixture must pass the model input screen")
	}
	if safeText([]byte(body)) {
		t.Fatal("fixture must match the excerpt credential screen")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db.go"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	n := int64(len(body))
	entry := source.Entry{Path: "db.go", Kind: "file", Size: &n, SHA256: domain.Digest([]byte(body))}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// A citation before the screened line: whole.
	if got, ok := ReadRange(root, entry, 5, 10); !ok || got.StartLine != 5 || got.EndLine != 10 {
		t.Fatalf("citation before the screened line = %+v, %v", got, ok)
	}
	// A citation across it: the prefix up to the line before.
	if got, ok := ReadRange(root, entry, 12, 20); !ok || got.EndLine != 14 || strings.Contains(got.Text, "postgres://") {
		t.Fatalf("citation across the screened line = %+v, %v", got, ok)
	}
	// A citation that starts on it: no window, and the reason says why.
	if _, why := ReadRangeWhy(root, entry, 15, 18); why != OmitCredentialScreen {
		t.Fatalf("citation starting on the screened line: %q", why)
	}
	// A diagnostic next to it: the window stops short of it.
	if got, ok := Read(root, entry, 16); !ok || got.StartLine != 16 || strings.Contains(got.Text, "postgres://") {
		t.Fatalf("diagnostic after the screened line = %+v, %v", got, ok)
	}
	if got, ok := Read(root, entry, 14); !ok || got.EndLine != 14 {
		t.Fatalf("diagnostic before the screened line = %+v, %v", got, ok)
	}
	if _, why := ReadWhy(root, entry, 15); why != OmitCredentialScreen {
		t.Fatalf("diagnostic on the screened line: %q", why)
	}
	// A full document window may not hold a screened line.
	if _, ok := ReadDocumentRange(root, entry, 12, 20); ok {
		t.Fatal("document window held a screened line")
	}
}

// A value whose credential name sits on the line before is screened on both
// lines: the match spans them.
func TestScreenSpansLinesOfOneMatch(t *testing.T) {
	body := "package x\n\nvar token =\n\t\"abcdefghij12\"\n\nfunc f() {}\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	n := int64(len(body))
	entry := source.Entry{Path: "x.go", Kind: "file", Size: &n, SHA256: domain.Digest([]byte(body))}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, why := ReadRangeWhy(root, entry, 4, 6); why != OmitCredentialScreen {
		t.Fatalf("the value line alone: %q", why)
	}
	if got, ok := ReadRange(root, entry, 1, 6); !ok || got.EndLine != 2 {
		t.Fatalf("citation across both lines = %+v, %v", got, ok)
	}
	if got, ok := Read(root, entry, 6); !ok || got.StartLine != 5 {
		t.Fatalf("diagnostic after both lines = %+v, %v", got, ok)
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

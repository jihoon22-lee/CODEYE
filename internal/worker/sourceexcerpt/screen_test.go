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

// TC-590: a file the excerpt credential screen matches anywhere ships no
// text for any of its lines, and every window asked of it names the screen
// as the reason (so the report can say why instead of excerpt_not_stored).
// The model input screen is narrower, so the model may have read and cited
// such a file. A file that only fails to read names no screen.
func TestCredentialScreenWithholdsTheWholeFileAndSaysSo(t *testing.T) {
	body := connectionSource()
	if record.Sensitive([]byte(body)) {
		t.Fatal("fixture must pass the model input screen")
	}
	if safeText([]byte(body)) {
		t.Fatal("fixture must match the excerpt credential screen")
	}
	dir := t.TempDir()
	write := func(name, content string) source.Entry {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		n := int64(len(content))
		return source.Entry{Path: name, Kind: "file", Size: &n, SHA256: domain.Digest([]byte(content))}
	}
	entry := write("db.go", body)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	lines := strings.Count(body, "\n")
	for line := 1; line <= lines; line++ {
		if x, why := ReadWhy(root, entry, line); why != OmitCredentialScreen || x.Text != "" {
			t.Fatalf("diagnostic window at line %d: %q, text %q", line, why, x.Text)
		}
		if x, why := ReadRangeWhy(root, entry, line, min(line+5, lines)); why != OmitCredentialScreen || x.Text != "" {
			t.Fatalf("citation from line %d: %q, text %q", line, why, x.Text)
		}
		if x, ok := ReadDocumentRange(root, entry, line, min(line+5, lines)); ok || x.Text != "" && ok {
			t.Fatalf("document window from line %d stored", line)
		}
	}
	// A changed file is unreadable, not screened.
	changed := entry
	changed.SHA256 = strings.Repeat("0", 64)
	if _, why := ReadRangeWhy(root, changed, 1, 3); why != WindowUnreadable {
		t.Fatalf("a changed file: %q", why)
	}
	// A file the screen does not match keeps its windows.
	clean := write("clean.go", strings.Replace(body, "postgres://%s:%s@%s/app", "%s/%s/app", 1))
	if x, why := ReadRangeWhy(root, clean, 12, 20); why != "" || x.StartLine != 12 {
		t.Fatalf("a clean file: %q", why)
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

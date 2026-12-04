package source

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every shape of change a pull request can hold keeps the context
// available: a file that becomes a link, a link that becomes a file and a
// file that becomes a submodule (type changes, listed once and patched as
// two sections), an empty added file, a mode-only change, a binary file, a
// rename with an edit and a deletion, beside an ordinary edit whose hunks
// stay exact. A type change used to make the whole context diff_failed.
func TestEveryChangeShapeKeepsTheContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and file modes")
	}
	root, data := fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, "edit.go", "package p\n\nfunc A() int {\n\tif a {\n\t\treturn 0\n\t}\n\treturn 1\n}\n")
	put(t, root, "tolink.txt", "one\ntwo\n")
	put(t, root, "target.txt", "target\n")
	if err := os.Symlink("target.txt", filepath.Join(root, "fromlink")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "tomodule", "plain\n")
	put(t, root, "run.sh", "echo run\n")
	put(t, root, "image.bin", "\x00\x01old\x00")
	put(t, root, "old/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 1\n")
	put(t, root, "gone.go", "package p\n\nfunc Gone() {}\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	base := git(t, root, "rev-parse", "HEAD")
	put(t, root, "edit.go", "package p\n\nfunc A() int {\n\treturn 1\n}\n")
	for _, p := range []string{"tolink.txt", "fromlink", "tomodule", "gone.go", "old/name.go"} {
		if err := os.Remove(filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("target.txt", filepath.Join(root, "tolink.txt")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "fromlink", "now a file\n")
	put(t, root, "empty.txt", "")
	put(t, root, "image.bin", "\x00\x02new\x00")
	put(t, root, "new/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 2\n")
	git(t, root, "add", "-A")
	git(t, root, "update-index", "--chmod=+x", "run.sh")
	git(t, root, "update-index", "--add", "--cacheinfo", "160000,"+base+",tomodule")
	git(t, root, "commit", "-m", "change")
	head := git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "checkout", "-f", "main")
	git(t, root, "reset", "-q", "--hard", base)
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	c := s.Change
	if !c.Available() || c.Validate() != nil || slices.Contains(c.Limitations, ChangeHunksNotComputed) {
		t.Fatalf("context %+v", c)
	}
	if f := changedFile(c, "edit.go"); !f.HunksKnown || len(f.Hunks) != 1 || !slices.Equal(f.Hunks[0].Removed, []string{"\tif a {", "\t\treturn 0", "\t}"}) {
		t.Fatalf("edit.go %+v", f)
	}
	for _, p := range []string{"tolink.txt", "fromlink", "tomodule"} {
		if f := changedFile(c, p); f.Status != ChangeModified || !f.Binary || f.HunksKnown || len(f.Hunks) != 0 {
			t.Fatalf("type change %s %+v", p, f)
		}
	}
	if f := changedFile(c, "empty.txt"); f.Status != ChangeAdded || !f.HunksKnown || len(f.Hunks) != 0 || f.Added != 0 {
		t.Fatalf("empty added %+v", f)
	}
	if f := changedFile(c, "run.sh"); !f.ModeOnly || !f.HunksKnown || len(f.Hunks) != 0 {
		t.Fatalf("mode only %+v", f)
	}
	if f := changedFile(c, "image.bin"); !f.Binary || f.HunksKnown {
		t.Fatalf("binary %+v", f)
	}
	if f := changedFile(c, "new/name.go"); f.Status != ChangeRenamed || f.PreviousPath != "old/name.go" || len(f.Hunks) != 1 || !slices.Equal(f.Hunks[0].Removed, []string{"const Other = 1"}) {
		t.Fatalf("rename with edit %+v", f)
	}
	if f := changedFile(c, "gone.go"); f.Status != ChangeDeleted || len(f.Hunks) != 1 || len(f.Hunks[0].Removed) != 3 {
		t.Fatalf("deleted %+v", f)
	}
}

// A section the parser cannot place degrades only its own file: the file
// keeps its counts, the context stays available and says so.
func TestAnUnplaceableSectionDegradesOneFile(t *testing.T) {
	ids := func(c string) string { return strings.Repeat(c, 40) }
	entries := []rawEntry{
		{file: ChangedFile{Path: "a.go", Status: ChangeModified, Added: 1, Removed: 1, Hunks: []Hunk{}}, oldID: ids("1"), newID: ids("2")},
		{file: ChangedFile{Path: "b.go", Status: ChangeModified, Added: 1, Removed: 1, Hunks: []Hunk{}}, oldID: ids("3"), newID: ids("4")},
	}
	patch := "diff --git a/a.go b/a.go\nindex " + ids("1") + ".." + ids("2") + " 100644\n--- a/a.go\n+++ b/a.go\n@@ -2 +2 @@\n-old\n+new\n" +
		"diff --git a/b.go b/b.go\nindex " + ids("3") + ".." + ids("4") + " 100644\n--- a/b.go\n+++ b/b.go\n@@ -5 +5 @@\n-x\n?? something unexpected\n"
	files := []ChangedFile{entries[0].file, entries[1].file}
	if !applySections(entries, files, parseSections([]byte(patch))) {
		t.Fatal("degradation not reported")
	}
	if !files[0].HunksKnown || len(files[0].Hunks) != 1 || !slices.Equal(files[0].Hunks[0].Removed, []string{"old"}) {
		t.Fatalf("a.go %+v", files[0])
	}
	if files[1].HunksKnown || len(files[1].Hunks) != 0 {
		t.Fatalf("b.go %+v", files[1])
	}
}

// A context of many one-line hunks is bounded when it is computed: no
// file keeps more than maxHunksPerFile hunks, and what is written is what
// a pinned retry reads.
func TestManyHunksAreBoundedAndReadBack(t *testing.T) {
	root, data := fixture(t)
	git(t, root, "init", "-b", "main")
	var b, h strings.Builder
	for i := range maxHunksPerFile + 200 {
		b.WriteString("keep\nold\n")
		h.WriteString("keep\n")
		_ = i
	}
	put(t, root, "many.txt", b.String())
	put(t, root, "few.txt", "a\nb\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	base := git(t, root, "rev-parse", "HEAD")
	put(t, root, "many.txt", h.String())
	put(t, root, "few.txt", "a\n")
	git(t, root, "commit", "-am", "change")
	head := git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "reset", "-q", "--hard", base)
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	c := s.Change
	if !c.Available() || !slices.Contains(c.Limitations, ChangeHunksNotComputed) {
		t.Fatalf("context %+v", c.Limitations)
	}
	if f := changedFile(c, "many.txt"); f.HunksKnown || len(f.Hunks) != 0 || f.Removed != maxHunksPerFile+200 {
		t.Fatalf("many.txt hunks %d known %v removed %d", len(f.Hunks), f.HunksKnown, f.Removed)
	}
	if f := changedFile(c, "few.txt"); !f.HunksKnown || len(f.Hunks) != 1 {
		t.Fatalf("few.txt %+v", f)
	}
	if again := LoadChangeContext(s.Root, base, head); again.Digest != c.Digest {
		t.Fatalf("reloaded %+v", again.Unavailable)
	}
}

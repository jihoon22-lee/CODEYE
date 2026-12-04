package source

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// changeRepo is a repository with a pull request whose branch left main
// at fork: the branch adds, modifies, deletes, renames, changes only the
// mode of, and adds a binary file; main then moves on, so the merge base
// is not the base tip. refs/pull/7/head is the branch head.
func changeRepo(t *testing.T) (root, data, base, head, fork string) {
	t.Helper()
	root, data = fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, "keep.go", "package p\n\nfunc A() int {\n\tif x == nil {\n\t\treturn 0\n\t}\n\treturn 1\n}\n")
	put(t, root, "gone.go", "package p\n\nfunc Gone() {}\n")
	put(t, root, "old/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 1\n")
	put(t, root, "run.sh", "echo run\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	fork = git(t, root, "rev-parse", "HEAD")
	git(t, root, "checkout", "-b", "feature")
	put(t, root, "keep.go", "package p\n\nfunc A() int {\n\treturn 1\n}\n")
	put(t, root, "added.go", "package p\n\nfunc New() {}\n")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "old", "name.go")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "new/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 2\n")
	put(t, root, "image.bin", "\x00\x01\x02binary\x00")
	git(t, root, "add", "-A")
	git(t, root, "update-index", "--chmod=+x", "run.sh")
	git(t, root, "commit", "-m", "change")
	head = git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "checkout", "-f", "main")
	git(t, root, "branch", "-D", "feature")
	put(t, root, "later.go", "package p\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "main moves on")
	base = git(t, root, "rev-parse", "HEAD")
	return root, data, base, head, fork
}

func changedFile(c *ChangeContext, path string) ChangedFile {
	for _, f := range c.Files {
		if f.Path == path {
			return f
		}
	}
	return ChangedFile{}
}

func TestPullRequestChangeContextFromTheMergeBase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes")
	}
	root, data, base, head, fork := changeRepo(t)
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	c := s.Change
	if !c.Available() || c.MergeBase != fork || c.BaseSHA != base || c.HeadSHA != head || c.Validate() != nil {
		t.Fatalf("context %+v", c)
	}
	// later.go is main's change after the fork: not the pull request's.
	if f := changedFile(c, "later.go"); f.Path != "" {
		t.Fatal("the base's own change is in the pull request's diff")
	}
	keep := changedFile(c, "keep.go")
	if keep.Status != ChangeModified || keep.Added != 0 || keep.Removed != 3 || !keep.HunksKnown || len(keep.Hunks) != 1 {
		t.Fatalf("keep.go %+v", keep)
	}
	if h := keep.Hunks[0]; h.OldStart != 4 || h.OldLines != 3 || h.NewLines != 0 || !h.RemovedKept || !slices.Equal(h.Removed, []string{"\tif x == nil {", "\t\treturn 0", "\t}"}) {
		t.Fatalf("keep.go hunk %+v", h)
	}
	if f := changedFile(c, "added.go"); f.Status != ChangeAdded || f.Added != 3 || len(f.Hunks) != 1 || f.Hunks[0].NewStart != 1 || f.Hunks[0].NewLines != 3 {
		t.Fatalf("added.go %+v", f)
	}
	if f := changedFile(c, "gone.go"); f.Status != ChangeDeleted || f.Removed != 3 || len(f.Hunks) != 1 || len(f.Hunks[0].Removed) != 3 {
		t.Fatalf("gone.go %+v", f)
	}
	if f := changedFile(c, "new/name.go"); f.Status != ChangeRenamed || f.PreviousPath != "old/name.go" || f.BasePath() != "old/name.go" || f.Added != 1 || f.Removed != 1 ||
		len(f.Hunks) != 1 || f.Hunks[0].OldStart != 4 || f.Hunks[0].NewStart != 4 || !slices.Equal(f.Hunks[0].Removed, []string{"const Other = 1"}) {
		t.Fatalf("renamed %+v", f)
	}
	if f := changedFile(c, "image.bin"); f.Status != ChangeAdded || !f.Binary || f.HunksKnown || len(f.Hunks) != 0 {
		t.Fatalf("binary %+v", f)
	}
	if f := changedFile(c, "run.sh"); f.Status != ChangeModified || !f.ModeOnly || f.Added != 0 || f.Removed != 0 || len(f.Hunks) != 0 {
		t.Fatalf("mode only %+v", f)
	}
	if c.FilesTotal != 6 || len(c.Files) != 6 || c.Added != 3+1 || c.Removed != 3+3+1 {
		t.Fatalf("totals %d files %d +%d -%d", c.FilesTotal, len(c.Files), c.Added, c.Removed)
	}
	// The context is beside the manifest, outside the source content digest,
	// and a pinned retry reads the same one.
	if again := LoadChangeContext(s.Root, base, head); again.Digest != c.Digest || !again.Available() {
		t.Fatalf("reloaded %+v", again)
	}
	if other := LoadChangeContext(s.Root, head, base); other.Available() || other.Unavailable != ChangeNotRecorded {
		t.Fatal("a context of other commits was accepted")
	}
	if missing := LoadChangeContext(t.TempDir(), base, head); missing.Unavailable != ChangeNotRecorded {
		t.Fatal("a snapshot without a context")
	}
	for _, e := range s.Manifest.Entries {
		if strings.Contains(e.Path, ChangeContextFile) {
			t.Fatal("the context is a snapshot entry")
		}
	}
	// A tampered context does not validate.
	raw, err := os.ReadFile(filepath.Join(s.Root, ChangeContextFile))
	if err != nil {
		t.Fatal(err)
	}
	var tampered ChangeContext
	if err := json.Unmarshal(raw, &tampered); err != nil {
		t.Fatal(err)
	}
	tampered.Files[0].Added++
	if tampered.Validate() == nil {
		t.Fatal("a changed count kept its digest")
	}
	// The same pull request acquired again computes the same diff.
	s2, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, "again"), DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s2)
	if s2.Change.Digest != c.Digest {
		t.Fatal("the change context is not deterministic")
	}
}

// History too shallow for the merge base, a base the host does not serve,
// unrelated histories: the snapshot is acquired as before and the context
// says why it is unavailable.
func TestPullRequestChangeContextUnavailableKeepsTheSnapshot(t *testing.T) {
	root, data, base, head, _ := changeRepo(t)
	// main moves 6 commits past the fork; one deepen step of 1 cannot reach it.
	for i := range 6 {
		put(t, root, "more.go", strings.Repeat("x", i+1))
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "more")
	}
	moved := git(t, root, "rev-parse", "HEAD")
	_ = base
	cases := []struct {
		name, base, want string
		depths           []int
	}{
		{"shallow", moved, ChangeMergeBaseNotFound, []int{1}},
		{"base gone", strings.Repeat("ab", 20), ChangeBaseUnavailable, nil},
	}
	for i, tc := range cases {
		s, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, tc.name), DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: tc.base, ChangeHistoryDepths: tc.depths})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		cleanupSnapshot(t, s)
		if s.Change == nil || s.Change.Available() || s.Change.Unavailable != tc.want || s.Change.Validate() != nil || find(s, "added.go").SHA256 == "" {
			t.Fatalf("%d %s: %+v", i, tc.name, s.Change)
		}
	}
	// The default steps reach the same merge base.
	s, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, "deep"), DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: moved})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if !s.Change.Available() || changedFile(s.Change, "more.go").Path != "" {
		t.Fatalf("deepened context %+v", s.Change)
	}
	// An orphan base shares no history with the head.
	git(t, root, "checkout", "--orphan", "lone")
	put(t, root, "lone.go", "package lone\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "lone")
	lone := git(t, root, "rev-parse", "HEAD")
	git(t, root, "checkout", "-f", "main")
	s, err = AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, "lone"), DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: lone, ChangeHistoryDepths: []int{4, 8}})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if s.Change.Unavailable != ChangeMergeBaseNotFound {
		t.Fatalf("unrelated histories %+v", s.Change)
	}
}

// A fork's pull request: the head commit lives in another repository and
// reaches the base repository only as refs/pull/N/head (as on GitHub).
func TestPullRequestChangeContextOfAFork(t *testing.T) {
	root, data := fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, "lib.go", "package lib\n\nfunc Check(v int) bool {\n\treturn v > 0\n}\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	base := git(t, root, "rev-parse", "HEAD")
	forkDir := filepath.Join(filepath.Dir(root), "fork")
	if err := os.Mkdir(forkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, forkDir, "clone", "-q", root, ".")
	put(t, forkDir, "lib.go", "package lib\n\nfunc Check(v int) bool {\n\treturn true\n}\n")
	git(t, forkDir, "commit", "-am", "fork change")
	head := git(t, forkDir, "rev-parse", "HEAD")
	git(t, root, "fetch", "-q", forkDir, "main:refs/pull/9/head")
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 9, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	f := changedFile(s.Change, "lib.go")
	if !s.Change.Available() || s.Change.MergeBase != base || f.Status != ChangeModified || len(f.Hunks) != 1 || !slices.Equal(f.Hunks[0].Removed, []string{"\treturn v > 0"}) {
		t.Fatalf("fork context %+v", s.Change)
	}
}

func TestChangeContextOptionsAreChecked(t *testing.T) {
	_, data := fixture(t)
	sha := strings.Repeat("a", 40)
	for _, o := range []GitOptions{{BaseSHA: sha}, {PullRequest: 7, ExpectSHA: sha, BaseSHA: "short"}} {
		o.Executable, o.AllowedHost, o.Timeout = "/usr/bin/git", "github.com", time.Second
		if _, err := AcquireGit(context.Background(), "https://github.com/o/r", "", data, DefaultLimits(), o); err != ErrInvalid {
			t.Errorf("%+v: %v", o, err)
		}
	}
}

func TestParseHunkHeaders(t *testing.T) {
	for s, want := range map[string]Hunk{
		"@@ -3 +3 @@ func":  {OldStart: 3, OldLines: 1, NewStart: 3, NewLines: 1},
		"@@ -10,0 +11,2 @@": {OldStart: 10, OldLines: 0, NewStart: 11, NewLines: 2},
		"@@ -1,4 +0,0 @@":   {OldStart: 1, OldLines: 4, NewStart: 0, NewLines: 0},
	} {
		if h, ok := parseHunkHeader(s); !ok || h.OldStart != want.OldStart || h.OldLines != want.OldLines || h.NewStart != want.NewStart || h.NewLines != want.NewLines {
			t.Errorf("%q: %+v %v", s, h, ok)
		}
	}
	for _, bad := range []string{"@@ -a +1 @@", "@@ -1 1 @@", "@@ -1,0 +1,0 @@", "@@ -1 +1"} {
		if _, ok := parseHunkHeader(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

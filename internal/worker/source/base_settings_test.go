package source

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// settingsRepo is a pull request whose head changes the repository
// settings file of its base (as a pull request hiding its own change
// would).
func settingsRepo(t *testing.T, baseSettings func(root string)) (root, data, base, head string) {
	t.Helper()
	root, data = fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, "a.go", "package a\n")
	baseSettings(root)
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "base")
	base = git(t, root, "rev-parse", "HEAD")
	git(t, root, "checkout", "-b", "feature")
	if err := os.RemoveAll(filepath.Join(root, SettingsFileName)); err != nil {
		t.Fatal(err)
	}
	put(t, root, SettingsFileName, "version: 1\nexclude:\n  - a.go\n")
	put(t, root, "a.go", "package a\n\nfunc Hidden() {}\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "hide my change")
	head = git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "checkout", "-f", "main")
	git(t, root, "branch", "-D", "feature")
	return root, data, base, head
}

func acquirePull(t *testing.T, root, data, base, head string) Snapshot {
	t.Helper()
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base, BaseSettings: true})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	return s
}

// TC-768: the acquisition reads the settings file of the pinned base,
// keeps it beside the manifest, and a pinned retry reads the same record.
func TestPullRequestReadsTheBaseSettings(t *testing.T) {
	baseFile := "version: 1\nexclude:\n  - vendor\n"
	root, data, base, head := settingsRepo(t, func(root string) { put(t, root, SettingsFileName, baseFile) })
	s := acquirePull(t, root, data, base, head)
	b := s.BaseSettings
	if b == nil || b.State != BaseSettingsFound || string(b.Content) != baseFile || b.BaseSHA != base || b.Validate() != nil {
		t.Fatalf("base settings %+v", b)
	}
	// The head's own file is the snapshot's, which the run does not apply.
	if e := find(s, SettingsFileName); e.SHA256 == "" || e.SHA256 == b.SHA256 {
		t.Fatalf("head entry %+v", e)
	}
	again := LoadBaseSettings(s.Root, base)
	if again.State != BaseSettingsFound || again.SHA256 != b.SHA256 || string(again.Content) != baseFile {
		t.Fatalf("reloaded %+v", again)
	}
	if other := LoadBaseSettings(s.Root, head); other.State != BaseSettingsUnavailable || other.Reason != BaseSettingsNotRecorded {
		t.Fatalf("record of another base %+v", other)
	}
	if missing := LoadBaseSettings(t.TempDir(), base); missing.State != BaseSettingsUnavailable || missing.Reason != BaseSettingsNotRecorded {
		t.Fatalf("no record %+v", missing)
	}
	// The record is outside the snapshot's files and content digest.
	for _, e := range s.Manifest.Entries {
		if strings.Contains(e.Path, BaseSettingsFile) {
			t.Fatal("record inside the snapshot")
		}
	}
	// A record changed on disk is not trusted.
	if err := os.WriteFile(filepath.Join(s.Root, BaseSettingsFile), []byte(`{"schema_version":"0.1","base_sha":"`+base+`","state":"found","size":3,"sha256":"00","content":"YWJj"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if bad := LoadBaseSettings(s.Root, base); bad.State != BaseSettingsUnavailable {
		t.Fatalf("tampered record %+v", bad)
	}
}

// TC-768: a base without the file, with a link, a directory or an
// oversized file of that name.
func TestPullRequestBaseSettingsShapes(t *testing.T) {
	cases := map[string]struct {
		setup func(t *testing.T, root string)
		state string
	}{
		"absent": {func(*testing.T, string) {}, BaseSettingsAbsent},
		"link": {func(t *testing.T, root string) {
			put(t, root, "target.yml", "version: 1\n")
			if err := os.Symlink("target.yml", filepath.Join(root, SettingsFileName)); err != nil {
				t.Skip("symlinks:", err)
			}
		}, BaseSettingsNotRegular},
		"directory": {func(t *testing.T, root string) { put(t, root, SettingsFileName+"/x", "y") }, BaseSettingsNotRegular},
		"too large": {func(t *testing.T, root string) {
			put(t, root, SettingsFileName, strings.Repeat("#", MaxBaseSettingsBytes+1))
		}, BaseSettingsTooLarge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root, data, base, head := settingsRepo(t, func(root string) { c.setup(t, root) })
			s := acquirePull(t, root, data, base, head)
			if s.BaseSettings == nil || s.BaseSettings.State != c.state || s.BaseSettings.Validate() != nil || s.BaseSettings.Content != nil {
				t.Fatalf("%+v", s.BaseSettings)
			}
		})
	}
}

// TC-768: a base the host does not serve leaves the record unavailable
// and the acquisition succeeds.
func TestPullRequestWithAnUnservedBase(t *testing.T) {
	root, data, _, head := settingsRepo(t, func(root string) { put(t, root, SettingsFileName, "version: 1\n") })
	missing := strings.Repeat("7", 40)
	s := acquirePull(t, root, data, missing, head)
	if s.BaseSettings == nil || s.BaseSettings.State != BaseSettingsUnavailable || s.BaseSettings.Reason != BaseSettingsBaseUnavailable {
		t.Fatalf("%+v", s.BaseSettings)
	}
}

// TC-768: for a controller that does not read the settings record the
// acquisition neither reads the base settings nor keeps a record of them.
func TestPullRequestWithoutBaseSettingsForOlderControllers(t *testing.T) {
	root, data, base, head := settingsRepo(t, func(root string) { put(t, root, SettingsFileName, "version: 1\n") })
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if _, statErr := os.Stat(filepath.Join(s.Root, BaseSettingsFile)); s.BaseSettings != nil || !os.IsNotExist(statErr) || s.Change == nil {
		t.Fatalf("base settings %+v, record file %v, change %v", s.BaseSettings, statErr, s.Change != nil)
	}
}

// TC-780: the base commit's settings file never narrows the merge-base
// secrets scan (A114, A116). It excludes the changed files whose removed
// lines hold the marker: the acquisition reads the settings first and
// still scans those files' merge-base text, which the scanner flags.
func TestBaseSettingsNeverNarrowTheBaseScan(t *testing.T) {
	marker := "MARK" + "ER-" + strings.Repeat("s", 6)
	root, data := fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, SettingsFileName, "version: 1\nexclude:\n  - keep.go\n  - \"**/*.go\"\n")
	put(t, root, "keep.go", "package p\n\nvar seed = \""+marker+"\"\n\nfunc A() int { return 1 }\n")
	put(t, root, "lib/other.go", "package lib\n\nconst Other = 1\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "base")
	base := git(t, root, "rev-parse", "HEAD")
	git(t, root, "checkout", "-b", "feature")
	put(t, root, "keep.go", "package p\n\nfunc A() int { return 1 }\n")
	put(t, root, "lib/other.go", "package lib\n\nconst Other = 2\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "change")
	head := git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "checkout", "-f", "main")
	sc := &recordingScanner{marker: marker}
	o := baseScanOptions(t, root, base, head, sc)
	o.BaseSettings = true
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), o)
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if b := s.BaseSettings; b == nil || b.State != BaseSettingsFound || !strings.Contains(string(b.Content), "keep.go") {
		t.Fatalf("base settings %+v", b)
	}
	if _, ok := sc.seen["keep.go"]; !ok {
		t.Fatalf("the scan did not read the excluded file: %v", sc.seen)
	}
	if f := entryOf(s.BaseScan, "keep.go"); f.State != BaseFlagged {
		t.Fatalf("keep.go %+v", f)
	}
	if f := entryOf(s.BaseScan, "lib/other.go"); f.State != BaseClean {
		t.Fatalf("lib/other.go %+v", f)
	}
}

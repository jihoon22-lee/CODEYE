package source

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// withheldTree plants files the snapshot withholds by name: a flagged .env,
// a clean credentials.json, a .pem too large for the scanner, a credential
// directory and a source file.
func withheldTree(t *testing.T, root, marker string) {
	t.Helper()
	put(t, root, "main.go", "package main\n")
	put(t, root, "app/.env", "PORT=8080\nPAYMENT_KEY="+marker+"\n")
	put(t, root, "config/credentials.json", "{\"user\": \"demo\"}\n")
	put(t, root, "certs/big.pem", strings.Repeat("x", 300)+"\n")
	put(t, root, ".ssh/id_ed25519", "not read\n")
}

func withheldEntry(w *WithheldScan, p string) BaseScanEntry {
	if w == nil {
		return BaseScanEntry{}
	}
	for _, f := range w.Files {
		if f.Path == p {
			return f
		}
	}
	return BaseScanEntry{}
}

// assertWithheldOutside checks that no withheld text is in the snapshot,
// the work copy or a scan tree left behind, and that the result holds
// rules and lines only.
func assertWithheldOutside(t *testing.T, s Snapshot, marker string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(s.Root, "withheld-scan")); !os.IsNotExist(err) {
		t.Fatalf("scan tree left behind: %v", err)
	}
	_ = filepath.WalkDir(s.Root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), marker) {
				t.Errorf("withheld text in %s", p)
			}
		}
		return nil
	})
	for _, dir := range []string{s.SnapshotDir, s.WorkspaceDir} {
		if _, err := os.Stat(filepath.Join(dir, "app", ".env")); !os.IsNotExist(err) {
			t.Fatalf(".env copied into %s", dir)
		}
	}
}

// TC-1361: a local acquisition scans the regular files it withholds for a
// secret-like name with the secrets analyzer while it reads them, never
// copies them, removes the scan tree and keeps per file the rule and lines
// of each report (flagged), clean, or not scanned with the reason; a pinned
// retry reads the result back. Without a scanner the files are listed not
// scanned.
func TestLocalAcquisitionScansWithheldFiles(t *testing.T) {
	marker := "PLANT" + "ED-" + strings.Repeat("z", 12)
	root, data := fixture(t)
	withheldTree(t, root, marker)
	sc := &recordingScanner{marker: marker, max: 200, run: BaseScanRun{Version: "8.30.1"}}
	s, err := AcquireLocalScanned(context.Background(), filepath.Dir(root), filepath.Base(root), data, DefaultLimits(), sc)
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if len(sc.seen) != 2 || sc.seen["app/.env"] == "" || sc.seen["config/credentials.json"] == "" {
		t.Fatalf("scanned %v", sc.seen)
	}
	w := s.WithheldScan
	if w == nil || w.ManifestDigest != s.Digest || w.Analyzer != "fake" || len(w.Files) != 4 {
		t.Fatalf("scan %+v", w)
	}
	if f := withheldEntry(w, "app/.env"); f.State != BaseFlagged || len(f.Findings) != 1 || f.Findings[0] != (BaseFinding{Rule: "fake-rule", StartLine: 2, EndLine: 2}) {
		t.Fatalf(".env %+v", f)
	}
	if f := withheldEntry(w, "config/credentials.json"); f.State != BaseClean {
		t.Fatalf("credentials %+v", f)
	}
	if f := withheldEntry(w, "certs/big.pem"); f.State != BaseNotScanned || f.Reason != BaseSizeBudget {
		t.Fatalf("pem %+v", f)
	}
	if f := withheldEntry(w, ".ssh"); f.State != BaseNotScanned || f.Reason != WithheldNotFile {
		t.Fatalf("credential directory %+v", f)
	}
	assertWithheldOutside(t, s, marker)
	loaded, err := Load(context.Background(), s.Root, s.Digest)
	if err != nil || loaded.WithheldScan == nil || len(loaded.WithheldScan.Files) != 4 || withheldEntry(loaded.WithheldScan, "app/.env").State != BaseFlagged {
		t.Fatalf("pinned retry %+v %v", loaded.WithheldScan, err)
	}

	// No scanner: listed, not scanned, nothing read.
	_, data2 := fixture(t)
	s2, err := AcquireLocalScanned(context.Background(), filepath.Dir(root), filepath.Base(root), data2, DefaultLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s2)
	if f := withheldEntry(s2.WithheldScan, "app/.env"); f.State != BaseNotScanned || f.Reason != BaseScannerMissing {
		t.Fatalf("no scanner %+v", f)
	}

	// A plain acquisition does not scan.
	_, data3 := fixture(t)
	s3, err := AcquireLocal(context.Background(), filepath.Dir(root), filepath.Base(root), data3, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s3)
	if s3.WithheldScan != nil {
		t.Fatalf("plain acquisition scanned %+v", s3.WithheldScan)
	}
}

// A failed or budget-stopped scan leaves the files not scanned with the
// reason and never fails the acquisition; a scan tree that cannot be
// removed does.
func TestWithheldScanFailuresDoNotHideFiles(t *testing.T) {
	marker := "PLANT" + "ED-" + strings.Repeat("y", 12)
	root, data := fixture(t)
	withheldTree(t, root, marker)
	sc := &recordingScanner{marker: marker, run: BaseScanRun{Failed: BaseScanFailed}}
	s, err := AcquireLocalScanned(context.Background(), filepath.Dir(root), filepath.Base(root), data, DefaultLimits(), sc)
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if f := withheldEntry(s.WithheldScan, "app/.env"); f.State != BaseNotScanned || f.Reason != BaseScanFailed {
		t.Fatalf("failed scan %+v", f)
	}
	assertWithheldOutside(t, s, marker)

	saved := removeScanTree
	removeScanTree = func(string) error { return os.ErrPermission }
	t.Cleanup(func() { removeScanTree = saved })
	_, data2 := fixture(t)
	if _, err := AcquireLocalScanned(context.Background(), filepath.Dir(root), filepath.Base(root), data2, DefaultLimits(), &recordingScanner{marker: marker}); err == nil {
		t.Fatal("a scan tree that cannot be removed did not fail the acquisition")
	}
	removeScanTree = saved
	entries, _ := os.ReadDir(data2)
	if len(entries) != 0 {
		t.Fatalf("acquisition root left behind: %v", entries)
	}
}

// TC-1362: a Git acquisition reads the objects of the files it withholds
// by name before the repository is removed and scans them the same way;
// files inside a credential directory are listed, not read.
func TestGitAcquisitionScansWithheldFiles(t *testing.T) {
	marker := "PLANT" + "ED-" + strings.Repeat("w", 12)
	root, data := fixture(t)
	git(t, root, "init", "-b", "main")
	withheldTree(t, root, marker)
	git(t, root, "add", "-A", "-f")
	git(t, root, "commit", "-m", "seed")
	sc := &recordingScanner{marker: marker, max: 200, run: BaseScanRun{Version: "8.30.1"}}
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, ScanWithheld: true, BaseScanner: sc})
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	w := s.WithheldScan
	if f := withheldEntry(w, "app/.env"); f.State != BaseFlagged || len(f.Findings) != 1 || f.Findings[0].StartLine != 2 {
		t.Fatalf(".env %+v (%+v)", f, w)
	}
	if f := withheldEntry(w, "config/credentials.json"); f.State != BaseClean {
		t.Fatalf("credentials %+v", f)
	}
	if f := withheldEntry(w, "certs/big.pem"); f.Reason != BaseSizeBudget {
		t.Fatalf("pem %+v", f)
	}
	if f := withheldEntry(w, ".ssh/id_ed25519"); f.State != BaseNotScanned || f.Reason != WithheldCredentialDirectory {
		t.Fatalf("credential directory file %+v", f)
	}
	if _, ok := sc.seen[".ssh/id_ed25519"]; ok {
		t.Fatal("a file inside a credential directory was read")
	}
	assertWithheldOutside(t, s, marker)
}

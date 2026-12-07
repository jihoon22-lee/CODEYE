package instance

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func failRecordWrites(t *testing.T) {
	t.Helper()
	saved := writeOpenCodeCopyRecordFile
	writeOpenCodeCopyRecordFile = func(string, []byte) error { return errors.New("disk full") }
	t.Cleanup(func() { writeOpenCodeCopyRecordFile = saved })
}

func binEntries(t *testing.T, l Layout) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(l.OpenCodeCopyDir(), "bin"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A refresh whose record cannot be written after the new copy was placed is
// told apart (ErrOpenCodeCopyNotRecorded) and leaves the copy in use, its
// record and its digest as they were: the new copy is removed again.
func TestRefreshWhoseRecordFailsKeepsTheCopy(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(l.OpenCodeCopyRecord())
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failRecordWrites(t)
	got, err := TakeOpenCodeCopy(t.Context(), l, source)
	if !errors.Is(err, ErrOpenCodeCopyNotRecorded) || got == nil || got.Status != OpenCodeCopyKept || got.SHA256 != rec.SHA256 {
		t.Fatalf("%+v %v", got, err)
	}
	after, _ := os.ReadFile(l.OpenCodeCopyRecord())
	if !bytes.Equal(before, after) {
		t.Fatalf("record changed:\n%s\n%s", before, after)
	}
	if sum, err := fileDigest(rec.Path); err != nil || sum != rec.SHA256 {
		t.Fatalf("the copy in use changed: %v", err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != rec.Path || use.Unused {
		t.Fatalf("%+v", use)
	}
	if names := binEntries(t, l); len(names) != 1 || names[0] != rec.SHA256[:16] {
		t.Fatalf("bin holds %v", names)
	}
}

// A first copy whose record cannot be written leaves no copy and no record:
// calls run the source with the limitation.
func TestFirstCopyWhoseRecordFailsRunsTheSourceWithTheLimitation(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	failRecordWrites(t)
	got, err := TakeOpenCodeCopy(t.Context(), l, source)
	if !errors.Is(err, ErrOpenCodeCopyNotRecorded) || got == nil || got.Status != OpenCodeCopyFailed {
		t.Fatalf("%+v %v", got, err)
	}
	if rec, err := ReadOpenCodeCopy(l); rec != nil || err != nil {
		t.Fatalf("a record exists: %+v %v", rec, err)
	}
	if names := binEntries(t, l); len(names) != 0 {
		t.Fatalf("bin holds %v", names)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != source || !use.Unused {
		t.Fatalf("the source runs without the limitation: %+v", use)
	}
}

// A take that stopped anywhere leaves the record naming a copy in place:
// a copy placed before its record was written, or a temporary file, is not
// used and is removed by the next take or tidy; a new record whose earlier
// copy was not removed yet uses the new copy.
func TestStoppedTakeLeavesAConsistentPair(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(l.OpenCodeCopyDir(), "bin")
	// Stopped after placing a new copy, before its record.
	orphan := filepath.Join(bin, strings.Repeat("a", 16))
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "opencode"), []byte("x"), 0o500); err != nil {
		t.Fatal(err)
	}
	// Stopped while writing the temporary file.
	if err := os.WriteFile(filepath.Join(bin, ".taking-1-opencode"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != rec.Path || use.Unused {
		t.Fatalf("%+v", use)
	}
	TidyOpenCodeCopies(l)
	if names := binEntries(t, l); len(names) != 1 || names[0] != rec.SHA256[:16] {
		t.Fatalf("bin holds %v", names)
	}
	// The next take sweeps first, too.
	if err := os.WriteFile(filepath.Join(bin, ".taking-2-opencode"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	again, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	if names := binEntries(t, l); len(names) != 1 || names[0] != again.SHA256[:16] {
		t.Fatalf("after the refresh bin holds %v", names)
	}
	if _, err := os.Stat(rec.Path); !os.IsNotExist(err) {
		t.Fatalf("the earlier copy is still there: %v", err)
	}
}

// A copy kept before launcher scripts were refused is not used: its calls
// run the source with the launcher reason.
func TestKeptLauncherScriptIsNotUsed(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != rec.Path {
		t.Fatalf("%+v", use)
	}
	CopyLauncherScripts = false
	use := UseOpenCodeCopy(l, source)
	if use.Executable != source || !use.Unused || !strings.Contains(use.Why, "launcher script") {
		t.Fatalf("%+v", use)
	}
}

// A refresh whose source has the digest of the copy in use but another file
// name leaves the copy in use in place when its record cannot be written.
func TestSameDigestUnderAnotherNameKeepsTheCopyInUse(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "opencode-renamed")
	raw, _ := os.ReadFile(source)
	if err := os.WriteFile(other, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	failRecordWrites(t)
	got, err := TakeOpenCodeCopy(t.Context(), l, other)
	if !errors.Is(err, ErrOpenCodeCopyNotRecorded) || got == nil || got.Path != rec.Path {
		t.Fatalf("%+v %v", got, err)
	}
	if sum, err := fileDigest(rec.Path); err != nil || sum != rec.SHA256 {
		t.Fatalf("the copy in use is gone or changed: %v", err)
	}
	if names, _ := os.ReadDir(filepath.Dir(rec.Path)); len(names) != 1 {
		t.Fatalf("the folder holds %v", names)
	}
}

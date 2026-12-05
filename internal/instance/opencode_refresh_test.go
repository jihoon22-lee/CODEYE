package instance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func noTakingFiles(t *testing.T, l Layout) {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(l.OpenCodeCopyDir(), "bin", ".taking-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

// A refresh that fails keeps the copy in use, its record and its digest
// as they were and reports the error; the temporary file is removed. This
// holds for a source that fails the version check and for a new copy that
// does not answer like its source.
func TestFailedRefreshKeepsTheCopy(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(l.OpenCodeCopyRecord())
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string) {
		t.Helper()
		after, err := os.ReadFile(l.OpenCodeCopyRecord())
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%s: record changed:\n%s\n%s", what, before, after)
		}
		if sum, err := fileDigest(rec.Path); err != nil || sum != rec.SHA256 {
			t.Fatalf("%s: copy changed: %s %v", what, sum, err)
		}
		if use := UseOpenCodeCopy(l, source); use.Executable != rec.Path || use.Unused {
			t.Fatalf("%s: %+v", what, use)
		}
		noTakingFiles(t, l)
	}
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'garbage'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeOpenCodeCopy(t.Context(), l, source); err == nil || !strings.Contains(err.Error(), "kept") {
		t.Fatalf("a failed refresh read as success: %v", err)
	}
	check("source fails the version check")

	// The new copy itself answers another release than its source.
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	inner := probeOpenCodeVersion
	probeOpenCodeVersion = func(ctx context.Context, path string) (string, error) {
		if strings.Contains(filepath.Base(path), ".taking-") {
			return "", errors.New("does not start")
		}
		return inner(ctx, path)
	}
	if _, err := TakeOpenCodeCopy(t.Context(), l, source); err == nil {
		t.Fatal("a copy that does not start was put in place")
	}
	check("new copy fails the version check")
}

// The first copy that fails still leaves a failed record and no temporary
// file.
func TestFirstFailedCopyIsRecorded(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	inner := probeOpenCodeVersion
	probeOpenCodeVersion = func(ctx context.Context, path string) (string, error) {
		if strings.Contains(filepath.Base(path), ".taking-") {
			return "", errors.New("does not start")
		}
		return inner(ctx, path)
	}
	if _, err := TakeOpenCodeCopy(t.Context(), l, source); err == nil {
		t.Fatal("no error")
	}
	rec, err := ReadOpenCodeCopy(l)
	if err != nil || rec == nil || rec.Status != OpenCodeCopyFailed || !strings.Contains(rec.Reason, "version probe") {
		t.Fatalf("%+v %v", rec, err)
	}
	if _, err := os.Stat(filepath.Join(l.OpenCodeCopyDir(), "bin", "opencode")); !os.IsNotExist(err) {
		t.Fatalf("a copy was put in place: %v", err)
	}
	noTakingFiles(t, l)
}

// A launcher script (a file that starts with #!) is not copied: the copy
// would pin the script, not the executable it starts. Calls run the source
// with the reason.
func TestLauncherScriptIsNotCopied(t *testing.T) {
	probeFromFile(t)
	CopyLauncherScripts = false
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	if _, err := TakeOpenCodeCopy(t.Context(), l, source); err == nil {
		t.Fatal("copied a launcher script")
	}
	rec, err := ReadOpenCodeCopy(l)
	if err != nil || rec == nil || rec.Status != OpenCodeCopyFailed || !strings.Contains(rec.Reason, "launcher script") {
		t.Fatalf("%+v %v", rec, err)
	}
	use := UseOpenCodeCopy(l, source)
	if use.Executable != source || !use.Unused || !strings.Contains(use.Why, "launcher script") {
		t.Fatalf("%+v", use)
	}
}

// The record names the file a link resolved to; a link that later names
// another file is a changed source even with the same content.
func TestCopySourceIsTheResolvedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	dir := t.TempDir()
	first := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	second := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	link := filepath.Join(dir, "opencode")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	rec, err := TakeOpenCodeCopy(t.Context(), l, link)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(first)
	if rec.SourcePath != link || rec.SourceResolved != want {
		t.Fatalf("%+v", rec)
	}
	if changed, _ := OpenCodeSourceChanged(rec); changed {
		t.Fatal("unchanged source reported as changed")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second, link); err != nil {
		t.Fatal(err)
	}
	if changed, _ := OpenCodeSourceChanged(rec); !changed {
		t.Fatal("a link that names another file was not seen")
	}
}

// The version probe does not wait for a child that keeps its output open.
func TestVersionProbeDoesNotWaitForLeftChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	path := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n(sleep 30) &\necho 'opencode v2.4.5'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	version, err := probeOpenCodeVersion(t.Context(), path)
	if err != nil || version != "2.4.5" {
		t.Fatalf("%q %v", version, err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("waited %s for a left child", took)
	}
}

// The digest is remembered only where the file identity includes the status
// change time; a rewrite with the same size and modification time is seen
// there and, elsewhere, by reading the file every time.
func TestDigestCacheKeyPerSystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(path, []byte("aaaa"), 0o700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	id, cacheable := fileIdentity(info)
	if want := slices.Contains([]string{"linux", "darwin", "freebsd", "netbsd"}, runtime.GOOS); cacheable != want || (cacheable && strings.Count(id, ":") != 2) {
		t.Fatalf("%s: %q %v", runtime.GOOS, id, cacheable)
	}
	first, err := fileDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	mod := info.ModTime()
	if err := os.WriteFile(path, []byte("bbbb"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	if second, err := fileDigest(path); err != nil || second == first {
		t.Fatalf("a rewrite with the modification time set back was not seen: %v", err)
	}
}

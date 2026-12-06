package instance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeOpenCode writes an executable stand-in whose --version answer is
// version, and makes the version probe read that answer from the file
// instead of running it (the probe's own run is covered by toolfind).
func fakeOpenCode(t *testing.T, dir, version string) string {
	t.Helper()
	path := filepath.Join(dir, "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+version+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func probeFromFile(t *testing.T) {
	t.Helper()
	CopyLauncherScripts = true
	t.Cleanup(func() { CopyLauncherScripts = false })
	saved := probeOpenCodeVersion
	probeOpenCodeVersion = func(_ context.Context, path string) (string, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		_, after, ok := strings.Cut(string(raw), "echo '")
		version, _, _ := strings.Cut(after, "'")
		if !ok || version == "garbage" {
			return "", errors.New("no release")
		}
		return strings.TrimPrefix(version, "opencode v"), nil
	}
	t.Cleanup(func() { probeOpenCodeVersion = saved })
}

// The copy is taken from an executable that passes the version probe, is
// identified by version and SHA-256, is read and execute only, and is what
// the service runs; a source that changes later does not change it.
func TestOpenCodeCopyIsTakenAndUsed(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "opencode v2.4.5")
	// No copy yet: the source runs, with the limitation.
	if use := UseOpenCodeCopy(l, source); use.Executable != source || !use.Unused || use.Why != "no copy has been taken yet" {
		t.Fatalf("no copy yet: %+v", use)
	}
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != OpenCodeCopyKept || rec.Version != "2.4.5" || rec.SourceVersion != "2.4.5" || len(rec.SHA256) != 64 ||
		rec.SHA256 != rec.SourceSHA256 || rec.Path != filepath.Join(l.OpenCodeCopyDir(), "bin", rec.SHA256[:16], "opencode") {
		t.Fatalf("%+v", rec)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{rec.Path: 0o500, filepath.Dir(rec.Path): 0o700} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Fatalf("%s: %v %v", path, info.Mode(), err)
			}
		}
	}
	use := UseOpenCodeCopy(l, source)
	if use.Executable != rec.Path || use.Unused {
		t.Fatalf("%+v", use)
	}
	// The source changes (an update): the copy stays in use and the change is told.
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != rec.Path || use.Unused {
		t.Fatalf("after the source changed: %+v", use)
	}
	if changed, _ := OpenCodeSourceChanged(rec); !changed {
		t.Fatal("source change not seen")
	}
	// An explicit refresh takes the new one.
	again, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil || again.Version != "2.5.0" || again.SHA256 == rec.SHA256 {
		t.Fatalf("%+v %v", again, err)
	}
	if changed, _ := OpenCodeSourceChanged(again); changed {
		t.Fatal("refreshed copy reported as changed")
	}
	// The records hold no file content.
	raw, _ := os.ReadFile(l.OpenCodeCopyRecord())
	if strings.Contains(string(raw), "echo") {
		t.Fatalf("record: %s", raw)
	}
}

// A copy that is missing or no longer matches its record is not used; the
// configured executable runs with the limitation. Another configured source
// does not run the copy either.
func TestOpenCodeCopyMismatchFallsBackToTheSource(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	source := fakeOpenCode(t, t.TempDir(), "1.19.6")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	other := fakeOpenCode(t, t.TempDir(), "1.19.6")
	if use := UseOpenCodeCopy(l, other); use.Executable != other || !use.Unused || !strings.Contains(use.Why, "not the configured") {
		t.Fatalf("another source: %+v", use)
	}
	if err := os.Chmod(rec.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec.Path, []byte("#!/bin/sh\necho tampered\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != source || !use.Unused || !strings.Contains(use.Why, "SHA-256") {
		t.Fatalf("corrupt copy: %+v", use)
	}
	if err := os.Remove(rec.Path); err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); use.Executable != source || !use.Unused || !strings.Contains(use.Why, "missing") {
		t.Fatalf("missing copy: %+v", use)
	}
}

// A copy that cannot be taken (the source fails its version probe, or the
// state directory is not writable) leaves a failed record: the source runs
// with the limitation.
func TestOpenCodeCopyFailureIsRecorded(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	bad := fakeOpenCode(t, t.TempDir(), "garbage")
	if _, err := TakeOpenCodeCopy(t.Context(), l, bad); err == nil {
		t.Fatal("copied an executable that is not OpenCode")
	}
	rec, err := ReadOpenCodeCopy(l)
	if err != nil || rec == nil || rec.Status != OpenCodeCopyFailed || rec.Reason == "" {
		t.Fatalf("%+v %v", rec, err)
	}
	if use := UseOpenCodeCopy(l, bad); use.Executable != bad || !use.Unused {
		t.Fatalf("%+v", use)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	readonly := Layout{Root: filepath.Join(t.TempDir(), "state")}
	if err := os.MkdirAll(readonly.OpenCodeCopyDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	source := fakeOpenCode(t, t.TempDir(), "1.19.6")
	if err := os.Chmod(readonly.OpenCodeCopyDir(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readonly.OpenCodeCopyDir(), 0o700) })
	if _, err := TakeOpenCodeCopy(t.Context(), readonly, source); err == nil {
		t.Fatal("copied into a directory that is not writable")
	}
	if use := UseOpenCodeCopy(readonly, source); use.Executable != source {
		t.Fatalf("%+v", use)
	}
}

// The resolved model runs the copy and records its source; the caller's
// configuration carries the limitation only when the copy is not used.
func TestResolvedModelRunsTheCopy(t *testing.T) {
	probeFromFile(t)
	state := t.TempDir()
	l := Layout{Root: state}
	source := fakeOpenCode(t, t.TempDir(), "1.19.6")
	cfg := &Config{StateDir: state}
	cfg.Agent.Model = &Model{OpenCode: source, Name: "opencode/big-pickle"}
	m, err := ResolveModel(cfg, l, ModelEnv{Home: t.TempDir()})
	if err != nil || m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("before the copy: %+v %v", m, err)
	}
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	m, err = ResolveModel(cfg, l, ModelEnv{Home: t.TempDir()})
	if err != nil || m.OpenCode != rec.Path || m.OpenCodeSource != source || m.Caller().Executable != rec.Path || m.Caller().CopyUnused {
		t.Fatalf("with the copy: %+v %v", m, err)
	}
	// A worker of the agent up started is given the copy and resolves the
	// model again for each attempt: without a configured path the executable
	// it finds is the copy itself, which is the copy in use (checked).
	found := &Config{StateDir: state}
	found.Agent.Model = &Model{Name: "opencode/big-pickle"}
	m, err = ResolveModel(found, l, ModelEnv{Home: t.TempDir(), Executable: rec.Path})
	if err != nil || m.OpenCode != rec.Path || m.Caller().CopyUnused {
		t.Fatalf("worker with the copy: %+v %v", m, err)
	}
	if err := os.Chmod(rec.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec.Path, []byte("#!/bin/sh\necho 'opencode v9.9.9'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	m, err = ResolveModel(found, l, ModelEnv{Home: t.TempDir(), Executable: rec.Path})
	if err != nil || m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("worker with a changed copy: %+v %v", m, err)
	}
	if err := os.Remove(l.OpenCodeCopyRecord()); err != nil {
		t.Fatal(err)
	}
	if err := writeOpenCodeCopyRecord(l, &OpenCodeCopy{Status: OpenCodeCopyFailed, SourcePath: source, Reason: "test"}); err != nil {
		t.Fatal(err)
	}
	m, err = ResolveModel(cfg, l, ModelEnv{Home: t.TempDir()})
	if err != nil || m.OpenCode != source || !m.Caller().CopyUnused {
		t.Fatalf("failed copy: %+v %v", m, err)
	}
}

// TC-930: without a key CODEYE can read, the start notice and doctor's key
// state name OpenCode 2.x's database (where `opencode auth login` of 2.x
// keeps keys) when it exists; it is never opened.
func TestNoReadableKeyNamesTheOpenCodeStore(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	cfg := &Config{StateDir: state}
	cfg.Agent.Model = &Model{OpenCode: filepath.Join(home, "opencode"), Name: "anthropic/claude-sonnet-5-5"}
	env := ModelEnv{Home: home}
	m, err := ResolveModel(cfg, Layout{Root: state}, env)
	if err != nil || strings.Contains(m.Notice, "opencode.db") || !strings.Contains(m.Notice, "no API key") {
		t.Fatalf("%+v %v", m, err)
	}
	if got := ModelCredential(cfg, Layout{Root: state}, env); got != (ModelCredentialState{State: "missing", Provider: "anthropic", Reason: "no_key"}) {
		t.Fatalf("%+v", got)
	}
	store := env.OpenCodeStoreFile()
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	// Unreadable on purpose: only its existence is looked at.
	if err := os.WriteFile(store, nil, 0o000); err != nil {
		t.Fatal(err)
	}
	m, err = ResolveModel(cfg, Layout{Root: state}, env)
	if err != nil || !strings.Contains(m.Notice, store) || !strings.Contains(m.Notice, "not read by CODEYE") {
		t.Fatalf("%+v %v", m, err)
	}
	if got := ModelCredential(cfg, Layout{Root: state}, env); got.State != "missing" || got.Reason != ReasonOpenCodeStoreNotRead {
		t.Fatalf("%+v", got)
	}
	// No model configured and no key: the likeliest 2.x case still names it.
	if got := ModelCredential(&Config{StateDir: state}, Layout{Root: state}, env); got != (ModelCredentialState{State: "missing", Reason: ReasonOpenCodeStoreNotRead}) {
		t.Fatalf("no model: %+v", got)
	}
	// A key CODEYE reads wins; the database is not mentioned.
	auth := env.OpenCodeAuthFile()
	if err := os.WriteFile(auth, []byte(`{"anthropic":{"type":"api","key":"`+strings.Repeat("k", 8)+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ModelCredential(cfg, Layout{Root: state}, env); got != (ModelCredentialState{State: "found", Provider: "anthropic", Source: ModelSourceOpenCode}) {
		t.Fatalf("%+v", got)
	}
	cfg.Agent.Model = nil
	if got := ModelCredential(&Config{StateDir: state}, Layout{Root: state}, ModelEnv{Home: t.TempDir()}); got.State != "not_configured" {
		t.Fatalf("%+v", got)
	}
}

// Removing what the copy directory holds makes directories and files
// writable first, but never follows a symbolic link to change the mode of
// what lies outside.
func TestTidyAndClearDirDoNotChmodThroughSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes")
	}
	l := Layout{Root: t.TempDir()}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("data"), 0o400); err != nil {
		t.Fatal(err)
	}
	bin := l.openCodeCopyBin()
	stale := filepath.Join(bin, "stale")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{filepath.Join(bin, "link"), filepath.Join(stale, "inner-link")} {
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(stale, 0o500); err != nil {
		t.Fatal(err)
	}
	TidyOpenCodeCopies(l)
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale directory kept: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(bin, "link")); !os.IsNotExist(err) {
		t.Fatalf("link kept: %v", err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o400 {
		t.Fatalf("tidy changed the mode of a file outside: %v %v", info, err)
	}
	dir := filepath.Join(bin, "cleared")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	clearDir(dir)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("directory kept: %v", err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o400 {
		t.Fatalf("clearDir changed the mode of a file outside: %v %v", info, err)
	}
}

// A kept copy that went missing does not lose the record when taking again
// fails: the record keeps naming the release the service was pinned to, and
// the reason of the unused copy says the source has changed since.
func TestUnusableKeptCopyKeepsItsRecord(t *testing.T) {
	probeFromFile(t)
	l := Layout{Root: t.TempDir()}
	dir := t.TempDir()
	source := fakeOpenCode(t, dir, "1.19.6")
	rec, err := TakeOpenCodeCopy(t.Context(), l, source)
	if err != nil {
		t.Fatal(err)
	}
	if !OpenCodeSourceIsRecorded(rec, source) {
		t.Fatal("the source the copy came from is not recognised")
	}
	if err := os.RemoveAll(filepath.Dir(rec.Path)); err != nil {
		t.Fatal(err)
	}
	if use := UseOpenCodeCopy(l, source); !use.Unused || strings.Contains(use.Why, "changed") {
		t.Fatalf("missing copy, same source: %+v", use)
	}
	fakeOpenCode(t, dir, "2.4.5")
	if OpenCodeSourceIsRecorded(rec, source) {
		t.Fatal("a changed source counts as the recorded one")
	}
	use := UseOpenCodeCopy(l, source)
	if !use.Unused || use.Executable != source || !strings.Contains(use.Why, "kept copy is missing") || !strings.Contains(use.Why, "source has changed since") {
		t.Fatalf("%+v", use)
	}
	// A take that fails (the source is not a release) leaves the record.
	fakeOpenCode(t, dir, "garbage")
	if _, err := TakeOpenCodeCopy(t.Context(), l, source); err == nil {
		t.Fatal("a source that is no release was copied")
	}
	if got, _ := ReadOpenCodeCopy(l); got == nil || got.Status != OpenCodeCopyKept || got.SHA256 != rec.SHA256 || got.SourceSHA256 != rec.SourceSHA256 {
		t.Fatalf("record lost: %+v", got)
	}
}

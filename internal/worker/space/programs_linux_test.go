package space

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Files outside PATH and files without execute permission are never offered.
// The presence check itself must not execute a file.
func TestExecutableNamesWithoutPathsOrInvocation(t *testing.T) {
	dir := t.TempDir()
	stamp := filepath.Join(dir, "started")
	for _, name := range []string{"java", "redis-server", "cargo"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n: > \""+stamp+"\"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(dir, "cargo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("cargo", filepath.Join(dir, "ffmpeg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "node"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	p := checkPrograms()
	data, _ := json.Marshal(p)
	if !p.Valid() || !slices.Equal(p.Found, []string{"cargo", "ffmpeg"}) || strings.Contains(string(data), dir) || len(p.Found)+len(p.Missing) != len(checkedPrograms) {
		t.Fatalf("%s", data)
	}
	if _, err := os.Lstat(stamp); !os.IsNotExist(err) {
		t.Fatal("presence check invoked a program")
	}
}

// A package installed in the attempt's shared home becomes visible to
// the next conversation. Executables are not themselves commands.
func TestProgramsMeasuredAgainInsideEachSpace(t *testing.T) {
	b := newBench(t, nil)
	s := b.open(Stage{ID: "build"})
	before := s.Offers().Programs
	if !before.Valid() || !slices.Contains(before.Found, "sh") || len(b.Commands()) != 0 {
		t.Fatalf("initial availability %+v", before)
	}
	if len(before.Missing) == 0 {
		t.Skip("the image already has every checked program")
	}
	name := before.Missing[0]
	s.Close()
	bin := filepath.Join(b.homeDir(), ".local", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\ntouch /work/was-started\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s = b.open(Stage{ID: "app"})
	defer s.Close()
	after := s.Offers().Programs
	if !after.Valid() || !slices.Contains(after.Found, name) || slices.Contains(after.Missing, name) || len(b.Commands()) != 0 {
		t.Fatalf("missing newly installed %s: %+v", name, after)
	}
	if got := sh(t, s, "test ! -e was-started && printf 'not started'"); !strings.Contains(got, "not started") {
		t.Fatal(got)
	}
	t.Logf("PROGRAMS %d %d %d", len(before.Found), len(before.Missing), len(after.Found))
}

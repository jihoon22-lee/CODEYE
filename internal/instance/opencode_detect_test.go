package instance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeExecutable(t *testing.T, dir, name, body string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// The candidates are a fixed list: the installer's location, then the PATH
// directories in order. A file that is not executable, a relative PATH entry,
// a directory without the program and a second name for the same file add
// nothing, and the list stops at a bound.
func TestOpenCodeCandidatesAreAFixedBoundedList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("execute permission bits and shell scripts do not apply on Windows")
	}
	home := t.TempDir()
	root := t.TempDir()
	installed := writeExecutable(t, filepath.Join(home, ".opencode", "bin"), "opencode", "#!/bin/sh\n", 0o755)
	first := writeExecutable(t, filepath.Join(root, "a"), "opencode", "#!/bin/sh\n", 0o755)
	writeExecutable(t, filepath.Join(root, "noexec"), "opencode", "#!/bin/sh\n", 0o644)
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "link"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(first, filepath.Join(root, "link", "opencode")); err != nil {
		t.Fatal(err)
	}
	second := writeExecutable(t, filepath.Join(root, "b"), "opencode", "#!/bin/sh\n", 0o755)
	path := strings.Join([]string{"", ".", "relative/bin", filepath.Join(root, "a"), filepath.Join(root, "noexec"),
		filepath.Join(root, "empty"), filepath.Join(root, "link"), filepath.Join(root, "b"), filepath.Join(root, "a")}, string(os.PathListSeparator))
	env := ModelEnv{Home: home, Getenv: func(k string) string {
		if k == "PATH" {
			return path
		}
		return ""
	}}
	got := env.OpenCodeCandidates()
	if want := []string{installed, first, second}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("candidates %v, want %v", got, want)
	}
	// No home and no PATH: nothing, not an error.
	if got := (ModelEnv{}).OpenCodeCandidates(); len(got) != 0 {
		t.Fatalf("candidates without home or PATH: %v", got)
	}
	// The bound.
	var dirs []string
	for i := range 12 {
		dir := filepath.Join(root, "many", string(rune('a'+i)))
		writeExecutable(t, dir, "opencode", "#!/bin/sh\necho "+string(rune('a'+i))+"\n", 0o755)
		dirs = append(dirs, dir)
	}
	env.Getenv = func(string) string { return strings.Join(dirs, string(os.PathListSeparator)) }
	if got := env.OpenCodeCandidates(); len(got) != maxOpenCodeCandidates {
		t.Fatalf("candidates are not bounded: %d", len(got))
	}
}

// A release CODEYE was exercised with is tested, another readable release is
// untested, and an executable that does not answer is unknown, not dropped.
// A hanging reading ends at the shared deadline without holding up the others.
func TestDetectOpenCodeClassifiesVersions(t *testing.T) {
	saved := probeOpenCodeVersion
	t.Cleanup(func() { probeOpenCodeVersion = saved })
	probeOpenCodeVersion = func(ctx context.Context, path string) (string, error) {
		switch filepath.Base(path) {
		case "tested":
			return "2.4.5", nil
		case "newer":
			return "9.0.1", nil
		case "hang":
			<-ctx.Done()
			return "", ctx.Err()
		}
		return "", errors.New("no release")
	}
	savedDeadline := openCodeDetectDeadline
	openCodeDetectDeadline = 300 * time.Millisecond
	t.Cleanup(func() { openCodeDetectDeadline = savedDeadline })
	started := time.Now()
	got := DetectOpenCode(t.Context(), []string{"/x/tested", "/x/newer", "/x/broken", "/x/hang"})
	if time.Since(started) > 5*time.Second {
		t.Fatalf("detection outlived its deadline: %v", time.Since(started))
	}
	want := []FoundOpenCode{{"/x/tested", "2.4.5", OpenCodeSupportTested}, {"/x/newer", "9.0.1", OpenCodeSupportUntested},
		{"/x/broken", "", OpenCodeSupportUnknown}, {"/x/hang", "", OpenCodeSupportUnknown}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// The real reading of a found executable runs `--version` alone, in a fresh
// home with the updater off, and never touches the service account's home:
// the stand-in records what it was given, and the account's home and its
// OpenCode directories are left exactly as they were.
func TestDetectOpenCodeReadsTheVersionInAFreshHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a POSIX shell script")
	}
	account := t.TempDir()
	for _, dir := range []string{".config/opencode", ".local/share/opencode"} {
		if err := os.MkdirAll(filepath.Join(account, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	record := filepath.Join(t.TempDir(), "record")
	script := "#!/bin/sh\n{ echo \"args=$*\"; echo \"home=$HOME\"; echo \"xdg_config=$XDG_CONFIG_HOME\"; echo \"xdg_data=$XDG_DATA_HOME\"; echo \"pwd=$(pwd)\"; echo \"update=$OPENCODE_DISABLE_AUTOUPDATE\"; } > '" + record + "'\necho 'opencode v2.4.5'\n"
	exe := writeExecutable(t, t.TempDir(), "opencode", script, 0o755)
	t.Setenv("HOME", account)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(account, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(account, ".local", "share"))
	got := DetectOpenCode(t.Context(), []string{exe})
	if got[0].Version != "2.4.5" || got[0].Support != OpenCodeSupportTested {
		t.Fatalf("reading: %+v", got[0])
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	seen := string(raw)
	for _, want := range []string{"args=--version\n", "update=1\n"} {
		if !strings.Contains(seen, want) {
			t.Fatalf("the probe did not run as expected (%q):\n%s", want, seen)
		}
	}
	if strings.Contains(seen, account) {
		t.Fatalf("the probe saw the account's home:\n%s", seen)
	}
	for _, dir := range []string{".config/opencode", ".local/share/opencode"} {
		if entries, _ := os.ReadDir(filepath.Join(account, dir)); len(entries) != 0 {
			t.Fatalf("%s was written: %v", dir, entries)
		}
	}
}

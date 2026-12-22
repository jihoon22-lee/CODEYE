package opencode

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// placeSystemConfig points the system configuration places at a test
// directory and a test preferences file.
func placeSystemConfig(t *testing.T) (dir, prefs string) {
	t.Helper()
	root := t.TempDir()
	dir, prefs = filepath.Join(root, "etc-opencode"), filepath.Join(root, "ai.opencode.managed.plist")
	saved := SystemConfigPlaces
	SystemConfigPlaces = func() ([]string, []string) { return []string{dir}, []string{prefs} }
	t.Cleanup(func() { SystemConfigPlaces = saved })
	return dir, prefs
}

// The places are the ones both releases name: /etc/opencode,
// /Library/Application Support/opencode and %ProgramData%\opencode.
func TestSystemConfigDir(t *testing.T) {
	for goos, want := range map[string]string{"linux": "/etc/opencode", "freebsd": "/etc/opencode", "darwin": "/Library/Application Support/opencode"} {
		if got := SystemConfigDir(goos, ""); got != want {
			t.Errorf("%s: %q", goos, got)
		}
	}
	if got := SystemConfigDir("windows", ""); got != filepath.Join(`C:\ProgramData`, "opencode") {
		t.Errorf("windows default: %q", got)
	}
	if got := SystemConfigDir("windows", `D:\Data`); got != filepath.Join(`D:\Data`, "opencode") {
		t.Errorf("windows ProgramData: %q", got)
	}
	// The call's environment has no ProgramData: 2.4.5 reads C:\ProgramData
	// then, so that one is checked too.
	if got := SystemConfigDirs("windows", `D:\Data`); !reflect.DeepEqual(got, []string{filepath.Join(`D:\Data`, "opencode"), filepath.Join(`C:\ProgramData`, "opencode")}) {
		t.Errorf("windows dirs: %q", got)
	}
	if got := SystemConfigDirs("windows", ""); len(got) != 1 {
		t.Errorf("windows default dirs: %q", got)
	}
	if got := SystemConfigDirs("linux", ""); !reflect.DeepEqual(got, []string{"/etc/opencode"}) {
		t.Errorf("linux dirs: %q", got)
	}
}

// Any of the checked directories holding something stops a 2.x call.
func TestSystemConfigAnyDirectory(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "programdata"), filepath.Join(root, "fallback")
	for _, d := range []string{first, second} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	saved := SystemConfigPlaces
	SystemConfigPlaces = func() ([]string, []string) { return []string{first, second}, nil }
	t.Cleanup(func() { SystemConfigPlaces = saved })
	if _, present := SystemConfig(2); present {
		t.Fatal("two empty directories")
	}
	if err := os.WriteFile(filepath.Join(second, "opencode.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, present := SystemConfig(2); !present || dir != second {
		t.Fatalf("%q %v", dir, present)
	}
}

// 2.x: a directory that holds anything is a configuration CODEYE cannot rule
// out; an absent or empty one is not. 1.x: the directory is redirected on
// every call. Managed preferences count for both.
func TestSystemConfigPresence(t *testing.T) {
	dir, prefs := placeSystemConfig(t)
	for _, major := range []int{1, 2, 3} {
		if _, present := SystemConfig(major); present {
			t.Fatalf("absent, major %d", major)
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, present := SystemConfig(2); present {
		t.Fatal("empty directory")
	}
	for _, rel := range []string{"opencode.json", "opencode.jsonc", "plugin/x.js", "agent/a.md", "README"} {
		_ = os.RemoveAll(dir)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if place, present := SystemConfig(2); !present || place != dir {
			t.Fatalf("%s: %q %v", rel, place, present)
		}
		if _, present := SystemConfig(1); present {
			t.Fatalf("%s: 1.x is redirected", rel)
		}
	}
	// A file where the directory should be is not something to rule out.
	_ = os.RemoveAll(dir)
	if err := os.WriteFile(dir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, present := SystemConfig(2); !present {
		t.Fatal("a file in the directory's place")
	}
	_ = os.Remove(dir)
	if err := os.WriteFile(prefs, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, major := range []int{1, 2} {
		if place, present := SystemConfig(major); !present || place != prefs {
			t.Fatalf("managed preferences, major %d: %q %v", major, place, present)
		}
	}
	if _, present := SystemConfigFor(""); present {
		t.Fatal("no release")
	}
}

// No model process starts when the system directory holds a configuration:
// only the version probe runs and the reply says why.
func TestSystemConfigStopsTheMessage(t *testing.T) {
	dir, _ := placeSystemConfig(t)
	if err := os.MkdirAll(filepath.Join(dir, "plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin", "p.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	starts := 0
	reply := ask(t.Context(), t, localConfig(t, time.Minute), t.TempDir(), released(testRelease, func(context.Context, executor.Spec) executor.Result {
		starts++
		return successful(events("5"))
	}))
	if reply.Reason != ReasonSystemConfigPresent || starts != 0 || reply.Version != "2.4.5" {
		t.Fatalf("%q after %d model runs", reply.Reason, starts)
	}
}

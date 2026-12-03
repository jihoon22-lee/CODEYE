package retention

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func makeDir(t *testing.T, dir string, files map[string]string, at time.Time) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chtimes(p, at, at)
		}
		return nil
	})
}

// TC-248 (node part): old snapshot copies and workspaces are listed with
// their size; a recent one, other names and links are not; a workspace the
// rule keeps is listed as kept (with its reason) and Remove refuses it;
// retired agent directories next to the agent directory are listed, kept
// when their rule says so; removal works on read-only copies.
func TestScanAndRemoveOldNodeData(t *testing.T) {
	state := filepath.Join(t.TempDir(), "agent")
	data := filepath.Join(state, "data")
	old, recent := time.Now().Add(-40*24*time.Hour), time.Now().Add(-time.Hour)
	makeDir(t, filepath.Join(data, "acquire-old"), map[string]string{"snapshot/a.go": "package a\n", "manifest.json": "{}"}, old)
	makeDir(t, filepath.Join(data, "acquire-new"), map[string]string{"snapshot/a.go": "package a\n"}, recent)
	makeDir(t, filepath.Join(data, "ws-11111111-1111-4111-8111-111111111111"), map[string]string{"a.go": "x"}, old)
	makeDir(t, filepath.Join(data, "ws-22222222-2222-4222-8222-222222222222"), map[string]string{"a.go": "x"}, old)
	makeDir(t, filepath.Join(data, "other"), map[string]string{"keep": "x"}, old)
	makeDir(t, filepath.Join(state, "journal-dir"), map[string]string{"journal.jsonl": ""}, old)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(data, "acquire-old"), filepath.Join(data, "acquire-link")); err != nil {
			t.Fatal(err)
		}
	}
	makeDir(t, state+".retired-123", map[string]string{"journal.jsonl": "{}"}, old)
	makeDir(t, state+".retired-456", map[string]string{"journal.jsonl": "{}"}, recent)
	makeDir(t, state+".retired-789", map[string]string{"journal.jsonl": "{}"}, old)
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	workspace := func(id string) string {
		if id == "22222222-2222-4222-8222-222222222222" {
			return KeptAwaitingOperator
		}
		return ""
	}
	entries, err := ScanAgent(state, cutoff, workspace, nil)
	if err != nil {
		t.Fatal(err)
	}
	retiredRule := func(dir string) string {
		if filepath.Base(dir) == "agent.retired-789" {
			return KeptUnknown
		}
		return ""
	}
	retired, err := ScanRetired(state, cutoff, retiredRule, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries = append(entries, retired...)
	Measure(entries, nil)
	entries, kept := Split(entries)
	Sort(entries)
	Sort(kept)
	if len(kept) != 2 || kept[0].Kept != KeptUnknown || filepath.Base(kept[0].Path) != "agent.retired-789" ||
		kept[1].Kept != KeptAwaitingOperator || filepath.Base(kept[1].Path) != "ws-22222222-2222-4222-8222-222222222222" {
		t.Fatalf("kept %+v", kept)
	}
	for _, e := range kept {
		if err := Remove(e); err == nil {
			t.Fatalf("a kept entry was removed: %s", e.Path)
		}
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Kind+":"+filepath.Base(e.Path))
		if e.Bytes == 0 || e.Incomplete {
			t.Errorf("%s measured %d incomplete=%v", e.Path, e.Bytes, e.Incomplete)
		}
	}
	want := []string{"retired_agent:agent.retired-123", "snapshot:acquire-old", "workspace:ws-11111111-1111-4111-8111-111111111111"}
	if len(got) != len(want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entries %v, want %v", got, want)
		}
	}
	// A read-only copy of the source is still removed.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(data, "acquire-old", "snapshot"), 0o500); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range entries {
		if err := Remove(e); err != nil {
			t.Fatalf("remove %s: %v", e.Path, err)
		}
		if _, err := os.Lstat(e.Path); !os.IsNotExist(err) {
			t.Fatalf("%s still there", e.Path)
		}
	}
	for _, kept := range []string{"acquire-new", "other", "ws-22222222-2222-4222-8222-222222222222"} {
		if _, err := os.Stat(filepath.Join(data, kept)); err != nil {
			t.Fatalf("%s removed: %v", kept, err)
		}
	}
	for _, d := range []string{".retired-456", ".retired-789"} {
		if _, err := os.Stat(state + d); err != nil {
			t.Fatalf("retired directory %s removed", d)
		}
	}
	// Nothing to scan is not an error.
	if e, err := ScanAgent(filepath.Join(t.TempDir(), "none"), cutoff, nil, nil); err != nil || len(e) != 0 {
		t.Fatal(e, err)
	}
}

// TC-507 (node part): a bounded scan stops after its entry budget or its
// time and says so (Cut). Listing a directory costs only its top-level
// children; one whose children the budget did not all reach is not listed
// (not known to be old). Measuring spends what is left and marks the
// entries it did not finish Incomplete. A generous budget finds and
// measures everything.
func TestBoundedScanStopsAndSaysSo(t *testing.T) {
	state := filepath.Join(t.TempDir(), "agent")
	data := filepath.Join(state, "data")
	old := time.Now().Add(-40 * 24 * time.Hour)
	files := map[string]string{}
	for i := 0; i < 20; i++ {
		files["snapshot/"+string(rune('a'+i))+".go"] = "x"
	}
	makeDir(t, filepath.Join(data, "acquire-1"), files, old)
	makeDir(t, filepath.Join(data, "acquire-2"), files, old)
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	scan := func(b *Budget) []Entry {
		t.Helper()
		e, err := ScanAgent(state, cutoff, nil, b)
		if err != nil {
			t.Fatal(err)
		}
		Measure(e, b)
		return e
	}

	all := &Budget{Files: 1000}
	if e := scan(all); len(e) != 2 || all.Cut || e[0].Incomplete || e[1].Incomplete || e[0].Bytes != 20 {
		t.Fatalf("generous budget: %+v cut=%v", e, all.Cut)
	}
	// Listing both takes four entries (each directory and its one child);
	// measuring then stops inside the first.
	measuring := &Budget{Files: 6}
	if e := scan(measuring); len(e) != 2 || !measuring.Cut || !e[0].Incomplete || !e[1].Incomplete {
		t.Fatalf("budget spent while measuring: %+v cut=%v", e, measuring.Cut)
	}
	// Three entries reach the second directory but not its child: it is
	// not listed.
	listing := &Budget{Files: 3}
	if e := scan(listing); len(e) != 1 || !listing.Cut || filepath.Base(e[0].Path) != "acquire-1" {
		t.Fatalf("budget spent while listing: %+v cut=%v", e, listing.Cut)
	}
	// A spent budget or a past deadline lists nothing.
	for _, b := range []*Budget{{Files: 0}, {Files: 1000, Until: time.Now().Add(-time.Second)}} {
		if e := scan(b); len(e) != 0 || !b.Cut {
			t.Fatalf("spent budget: %+v cut=%v", e, b.Cut)
		}
	}
}

// TC-507 (node part): an old directory whose children cannot be read is not
// judged by its own modification time: it is listed as kept (unreadable)
// and counted, never removed.
func TestUnreadableDirectoryIsKept(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits do not stop reading here (NOT executed)")
	}
	state := filepath.Join(t.TempDir(), "agent")
	dir := filepath.Join(state, "data", "acquire-locked")
	old := time.Now().Add(-40 * 24 * time.Hour)
	makeDir(t, dir, map[string]string{"snapshot/a.go": "x"}, old)
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	e, err := ScanAgent(state, time.Now().Add(-30*24*time.Hour), func(string) string { return "" }, nil)
	if err != nil || len(e) != 1 || e[0].Kept != KeptUnreadable {
		t.Fatalf("unreadable directory: %+v %v", e, err)
	}
	if err := Remove(e[0]); err == nil {
		t.Fatal("an unreadable directory was removed")
	}
}

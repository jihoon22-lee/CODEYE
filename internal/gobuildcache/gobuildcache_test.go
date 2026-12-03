package gobuildcache

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	projectA = "11111111-1111-4111-8111-111111111111"
	projectB = "22222222-2222-4222-8222-222222222222"
)

// prepare is Prepare that fails the test on an error and releases the
// cache when the test ends (on Windows an open lock handle would keep the
// test's directory from being removed).
func prepare(t *testing.T, root, projectID, key string) Prepared {
	t.Helper()
	p, err := Prepare(context.Background(), root, projectID, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Release)
	return p
}

func exe(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(name), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// TC-560: the first attempt of a project prepares an empty cache (cold); a
// later one that finds the directory without any index entry is cold too;
// one that finds an entry is warm with the contents' size; the project is
// marked used.
func TestPrepareColdThenWarm(t *testing.T) {
	root := filepath.Join(t.TempDir(), "go-build")
	key := ToolsKey(exe(t, t.TempDir(), "go"))
	p, err := Prepare(context.Background(), root, projectA, key)
	if err != nil || p.Warm || p.BytesBefore != 0 || p.Dir != filepath.Join(root, projectA, key) {
		t.Fatalf("first prepare %+v %v", p, err)
	}
	p.Release()
	for _, d := range []string{"go", "staticcheck"} {
		if st, err := os.Stat(filepath.Join(p.Dir, d)); err != nil || !st.IsDir() {
			t.Fatalf("%s not created: %v", d, err)
		}
	}
	if err := os.WriteFile(filepath.Join(p.Dir, "go", "README"), make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	if e, err := Prepare(context.Background(), root, projectA, key); err != nil || e.Warm {
		t.Fatalf("prepare without entries %+v %v", e, err)
	} else {
		e.Release()
	}
	if err := os.MkdirAll(filepath.Join(p.Dir, "go", "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Dir, "go", "ab", "ab01-a"), make([]byte, 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := Prepare(context.Background(), root, projectA, key)
	if err == nil {
		t.Cleanup(q.Release)
	}
	if err != nil || !q.Warm || q.BytesBefore < 1000 || q.Dir != p.Dir {
		t.Fatalf("second prepare %+v %v", q, err)
	}
	if _, err := os.Stat(filepath.Join(root, projectA, usedFile)); err != nil {
		t.Fatalf("project not marked used: %v", err)
	}
}

// TC-566: preparing the cache again removes the entries the previous
// attempt did not use (modification time more than the grace before that
// attempt began) and keeps the ones it used and the caches' own files;
// while another attempt of the project holds the cache it removes none.
func TestPrepareTrimsEntriesThePreviousAttemptDidNotUse(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	p.Release()
	// Another attempt of the project starts and holds the cache.
	held, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	prev := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(p.Dir, usedFile), prev, prev); err != nil {
		t.Fatal(err)
	}
	write := func(rel string, mod time.Time) string {
		f := filepath.Join(p.Dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, mod, mod); err != nil {
			t.Fatal(err)
		}
		return f
	}
	stale := prev.Add(-2 * time.Hour)
	unused := write("go/ab/ab01-a", stale)
	unusedSC := write("staticcheck/cd/cd01-d", stale)
	used := write("go/ab/ab02-d", prev.Add(-30*time.Minute))
	own := write("go/trim.txt", stale)
	// While it holds the cache nothing goes.
	q, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	q.Release()
	for _, f := range []string{unused, unusedSC, used, own} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s removed while the cache is held", f)
		}
	}
	held.Release()
	if err := os.Chtimes(filepath.Join(p.Dir, usedFile), prev, prev); err != nil {
		t.Fatal(err)
	}
	r, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	r.Release()
	for _, f := range []string{unused, unusedSC} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s kept", f)
		}
	}
	for _, f := range []string{used, own} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s removed", f)
		}
	}
}

// TC-561: only a valid project ID and tools key under an absolute root are
// accepted (no path from a job can leave the root).
func TestPrepareRefusesInvalidLocation(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	for _, c := range []struct{ root, project, key string }{
		{"relative", projectA, key},
		{root, "../" + projectA, key},
		{root, "not-a-uuid", key},
		{root, projectA, "../x"},
		{root, projectA, keyDirPrefix + "a/b"},
	} {
		if _, err := Prepare(context.Background(), c.root, c.project, c.key); err == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
}

// TC-562: a changed tool (size or modification time) names another cache
// directory; a project's directory of replaced tools unused for a week is
// removed when the project is prepared again.
func TestToolsKeyFollowsToolsAndStaleKeysGo(t *testing.T) {
	dir := t.TempDir()
	goExe := exe(t, dir, "go")
	sc := exe(t, dir, "staticcheck")
	k1 := ToolsKey(goExe, sc, "")
	if k1 != ToolsKey(goExe, sc, "") {
		t.Fatal("key not stable")
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(sc, old, old); err != nil {
		t.Fatal(err)
	}
	k2 := ToolsKey(goExe, sc, "")
	if k1 == k2 {
		t.Fatal("a changed staticcheck kept the key")
	}
	root := t.TempDir()
	// The first attempt still holds its cache: its lock lives outside the
	// directory, so the directory can go all the same (on Windows too).
	p1 := prepare(t, root, projectA, k1)
	stale := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(p1.Dir, usedFile), stale, stale); err != nil {
		t.Fatal(err)
	}
	prepare(t, root, projectA, k2)
	if _, err := os.Stat(p1.Dir); !os.IsNotExist(err) {
		t.Fatalf("stale tools directory kept: %v", err)
	}
	// A recently used directory of other tools stays.
	p3 := prepare(t, root, projectA, k1)
	prepare(t, root, projectA, k2)
	if _, err := os.Stat(p3.Dir); err != nil {
		t.Fatalf("recent tools directory removed: %v", err)
	}
}

// TC-563: projects are listed least recently used first; a retired cache
// leaves the root at once and Remove deletes only retired directories.
func TestProjectsOrderRetireRemove(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	for _, id := range []string{projectA, projectB} {
		prepare(t, root, id, key).Release()
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, projectB, usedFile), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "not-a-project"), 0o700); err != nil {
		t.Fatal(err)
	}
	ps, err := Projects(root)
	if err != nil || len(ps) != 2 || ps[0].ID != projectB || ps[1].ID != projectA {
		t.Fatalf("projects %+v %v", ps, err)
	}
	if err := Remove(ps[0].Path); err == nil {
		t.Fatal("a live project cache was removed without retiring it")
	}
	dir, err := Retire(root, ps[0])
	if err != nil {
		t.Fatal(err)
	}
	if ps, _ := Projects(root); len(ps) != 1 || ps[0].ID != projectA {
		t.Fatalf("after retire %+v", ps)
	}
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("retired cache not removed")
	}
	// An interrupted removal is finished at the next start.
	ps, _ = Projects(root)
	left, err := Retire(root, ps[0])
	if err != nil {
		t.Fatal(err)
	}
	RemoveLeftovers(root)
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal("leftover not removed")
	}
	if _, err := Retire(root, Project{ID: projectA, Path: filepath.Join(t.TempDir(), projectA)}); err == nil {
		t.Fatal("retired a directory outside the root")
	}
}

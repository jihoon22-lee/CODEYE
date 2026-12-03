package gobuildcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// holdOpen opens path the way another process's tool would and returns
// the function that closes it (also run when the test ends). On Windows
// the open handle keeps the file, and the directories around it, from
// being removed or renamed; elsewhere it does not.
func holdOpen(t *testing.T, path string) func() {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	closeIt := func() {
		if !closed {
			closed = true
			_ = f.Close()
		}
	}
	t.Cleanup(closeIt)
	return closeIt
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// age sets the tools key directory's last use to two hours ago, so the next
// Prepare trims entries older than that minus the grace.
func age(t *testing.T, dir string) time.Time {
	t.Helper()
	prev := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, usedFile), prev, prev); err != nil {
		t.Fatal(err)
	}
	return prev
}

// TC-587: an unused entry another process holds open is skipped by the
// trim, never failing the Prepare (on Windows it cannot be removed while
// open); once closed, the next trim removes it.
func TestTrimSkipsAnEntryHeldOpen(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p := prepare(t, root, projectA, key)
	p.Release()
	stale := time.Now().Add(-5 * time.Hour)
	entry := filepath.Join(p.Dir, "go", "ab", "ab01-d")
	writeFile(t, entry, 10)
	if err := os.Chtimes(entry, stale, stale); err != nil {
		t.Fatal(err)
	}
	age(t, p.Dir)
	release := holdOpen(t, entry)
	q := prepare(t, root, projectA, key)
	q.Release()
	if runtime.GOOS != "windows" && exists(entry) {
		t.Fatal("an open entry was kept where open files can be removed")
	}
	release()
	if exists(entry) {
		if err := os.Chtimes(entry, stale, stale); err != nil {
			t.Fatal(err)
		}
		age(t, p.Dir)
		prepare(t, root, projectA, key).Release()
	}
	if exists(entry) {
		t.Fatal("the entry was not removed once closed")
	}
}

// TC-588: a cache marked for emptying whose file another process holds open
// is emptied where that is possible; on Windows the Prepare answers
// ErrDiscardPending and keeps the mark. Once the file is closed the next
// Prepare starts with an empty (cold) cache.
func TestDiscardWithAFileHeldOpen(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p := prepare(t, root, projectA, key)
	p.Release()
	entry := filepath.Join(p.Dir, "go", "ab", "ab01-a")
	writeFile(t, entry, 10)
	if err := MarkDiscard(root, p.Dir); err != nil {
		t.Fatal(err)
	}
	release := holdOpen(t, entry)
	q, err := Prepare(context.Background(), root, projectA, key)
	switch {
	case err == nil:
		q.Release()
		if !q.Discarded || q.Warm {
			t.Fatalf("emptied %+v", q)
		}
	case errors.Is(err, ErrDiscardPending) && runtime.GOOS == "windows":
		if !discardRequested(p.Dir) {
			t.Fatal("mark lost")
		}
	default:
		t.Fatalf("prepare: %v", err)
	}
	release()
	r := prepare(t, root, projectA, key)
	r.Release()
	if r.Warm || exists(entry) || discardRequested(p.Dir) {
		t.Fatalf("after closing %+v entry %v", r, exists(entry))
	}
}

// TC-589: after an unclean stop a project cache whose file another process
// holds open cannot be moved away on Windows; it is then marked for
// emptying so its contents are never used as they are, and reported. The
// next Prepare once the file is closed starts cold.
func TestUncleanStopWithAFileHeldOpen(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p := prepare(t, root, projectA, key)
	p.Release()
	entry := filepath.Join(p.Dir, "go", "ab", "ab01-a")
	writeFile(t, entry, 10)
	release := holdOpen(t, entry)
	n, failed := DiscardAfterUncleanStop(root, "boot")
	if runtime.GOOS != "windows" && (n != 1 || len(failed) != 0) {
		t.Fatalf("removed %d failed %v", n, failed)
	}
	if n == 0 && (len(failed) != 1 || !discardRequested(p.Dir)) {
		t.Fatalf("a cache that stayed is neither reported nor marked: %v", failed)
	}
	release()
	RemoveLeftovers(root)
	q := prepare(t, root, projectA, key)
	q.Release()
	if q.Warm || exists(entry) {
		t.Fatalf("the cache found after the unclean stop was used: %+v", q)
	}
}

// TC-590: the lock files live outside the caches (so on Windows an open
// lock never keeps a cache from being renamed or removed, TC-562/563);
// retiring a project whose attempt has ended removes its lock files, and
// the agent's start prunes those of caches that are gone.
func TestLocksLiveOutsideTheCaches(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	held := prepare(t, root, projectA, key)
	if exists(filepath.Join(held.Dir, "lock")) || !exists(lockPath(root, projectA, key)) {
		t.Fatal("lock file inside the cache")
	}
	prepare(t, root, projectB, key).Release()
	ps, _ := Projects(root)
	for _, pr := range ps {
		if pr.ID != projectB {
			continue
		}
		dir, err := Retire(root, pr)
		if err != nil {
			t.Fatal(err)
		}
		if exists(lockPath(root, projectB, key)) {
			t.Fatal("lock file of a retired project kept")
		}
		if err := Remove(dir); err != nil {
			t.Fatal(err)
		}
	}
	held.Release()
	// The start of the agent prunes lock files of caches that are gone.
	if err := os.WriteFile(lockPath(root, projectB, key), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MarkCleanStop(root, "b"); err != nil {
		t.Fatal(err)
	}
	DiscardAfterUncleanStop(root, "b")
	if exists(lockPath(root, projectB, key)) || !exists(lockPath(root, projectA, key)) {
		t.Fatal("lock files not pruned to the existing caches")
	}
}

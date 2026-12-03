package gobuildcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TC-574: an attempt never runs on the project cache without its shared
// lock. While another Prepare holds the cache exclusively the wait ends
// with the attempt's context, or after the bounded wait, with
// ErrLockUnavailable (the worker then uses a cache of its own).
func TestPrepareWithoutTheSharedLockFails(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	p.Release()
	holder, err := openLock(filepath.Join(p.Dir, lockFile))
	if err != nil || !holder.tryExclusive() {
		t.Fatalf("exclusive lock %v", err)
	}
	defer holder.release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := Prepare(ctx, root, projectA, key); !errors.Is(err, ErrLockUnavailable) {
		t.Fatalf("cancelled wait: %v", err)
	}
	defer func(d time.Duration) { lockWait = d }(lockWait)
	lockWait = 300 * time.Millisecond
	if _, err := Prepare(context.Background(), root, projectA, key); !errors.Is(err, ErrLockUnavailable) {
		t.Fatalf("bounded wait: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("the wait was not bounded")
	}
	holder.release()
	q, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatalf("after the holder left: %v", err)
	}
	q.Release()
}

// TC-575: a failed Go task's cache is marked for discarding (only a tools
// directory under the root can be marked). While another attempt holds it,
// Prepare refuses it (ErrDiscardPending) and removes nothing; the next
// Prepare that holds it alone empties it and starts cold.
func TestDiscardEmptiesTheCacheWhenNoAttemptHoldsIt(t *testing.T) {
	root := t.TempDir()
	key := ToolsKey("")
	p, err := Prepare(context.Background(), root, projectA, key)
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(p.Dir, "go", "ab", "ab01-a")
	writeFile(t, entry, 100)
	writeFile(t, filepath.Join(p.Dir, "staticcheck", "cd", "cd01-d"), 100)
	outside := filepath.Join(t.TempDir(), projectA, key)
	for _, bad := range []string{outside, filepath.Join(root, projectA), filepath.Join(root, "x", key), root} {
		if err := MarkDiscard(root, bad); err == nil {
			t.Fatalf("%s marked", bad)
		}
	}
	if err := MarkDiscard(root, p.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(context.Background(), root, projectA, key); !errors.Is(err, ErrDiscardPending) {
		t.Fatalf("held cache: %v", err)
	}
	if _, err := os.Stat(entry); err != nil {
		t.Fatal("an entry was removed while another attempt held the cache")
	}
	p.Release()
	q, err := Prepare(context.Background(), root, projectA, key)
	if err != nil || !q.Discarded || q.Warm || q.BytesBefore != 0 {
		t.Fatalf("after release %+v %v", q, err)
	}
	q.Release()
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		t.Fatal("entry kept")
	}
	if discardRequested(q.Dir) {
		t.Fatal("mark kept")
	}
}

// TC-576: on start the caches are kept only after an orderly stop in the
// same boot; a missing mark or another boot removes every project cache
// (and nothing outside the root), and the mark is consumed.
func TestDiscardAfterUncleanStop(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		base := t.TempDir()
		root := filepath.Join(base, "go-build")
		for _, id := range []string{projectA, projectB} {
			p, err := Prepare(context.Background(), root, id, ToolsKey(""))
			if err != nil {
				t.Fatal(err)
			}
			p.Release()
		}
		sibling := filepath.Join(base, "deps", "keep")
		writeFile(t, sibling, 10)
		return root, sibling
	}
	count := func(root string) int {
		ps, _ := Projects(root)
		return len(ps)
	}
	root, sibling := setup(t)
	if n, failed := DiscardAfterUncleanStop(root, "boot-1"); n != 2 || len(failed) != 0 || count(root) != 0 {
		t.Fatalf("no mark: removed %d failed %v left %d", n, failed, count(root))
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Fatal("a file outside the root was removed")
	}
	root, _ = setup(t)
	if err := MarkCleanStop(root, "boot-1"); err != nil {
		t.Fatal(err)
	}
	if n, _ := DiscardAfterUncleanStop(root, "boot-1"); n != 0 || count(root) != 2 {
		t.Fatalf("orderly stop, same boot: removed %d", n)
	}
	// The mark is consumed: a crash of this run counts as unclean.
	if n, _ := DiscardAfterUncleanStop(root, "boot-1"); n != 2 {
		t.Fatalf("mark reused: removed %d", n)
	}
	root, _ = setup(t)
	if err := MarkCleanStop(root, "boot-1"); err != nil {
		t.Fatal(err)
	}
	if n, _ := DiscardAfterUncleanStop(root, "boot-2"); n != 2 {
		t.Fatalf("another boot: removed %d", n)
	}
	// Without a boot identity (Windows and others) the mark alone decides.
	root, _ = setup(t)
	if err := MarkCleanStop(root, ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := DiscardAfterUncleanStop(root, ""); n != 0 {
		t.Fatalf("no boot identity, orderly stop: removed %d", n)
	}
	// A missing root has nothing to remove.
	if n, failed := DiscardAfterUncleanStop(filepath.Join(t.TempDir(), "none"), "b"); n != 0 || len(failed) != 0 {
		t.Fatal("missing root")
	}
}

// TC-577: the project caches' total leaves retired directories out, so a
// leftover that could not be removed is not a reason to evict.
func TestTotalLeavesRetiredOut(t *testing.T) {
	root := t.TempDir()
	p, err := Prepare(context.Background(), root, projectA, ToolsKey(""))
	if err != nil {
		t.Fatal(err)
	}
	p.Release()
	writeFile(t, filepath.Join(p.Dir, "go", "ab", "ab01-a"), 1000)
	writeFile(t, filepath.Join(root, evictPrefix+projectB+"-1", "x", "go", "big"), 50000)
	if n := Total(root); n < 1000 || n >= 50000 {
		t.Fatalf("total %d", n)
	}
}

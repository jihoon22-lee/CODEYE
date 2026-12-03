package agent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

const (
	cacheProjectOld  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	cacheProjectMid  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	cacheProjectBusy = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

// cacheAgent is an agent (not started) whose build cache holds three
// project caches of size bytes each, used 3, 2 and 1 hours ago; the least
// recently used one's project is running on a worker when busyOldest. The
// state directory's free space reads as 1 TiB unless a test sets diskFree.
func cacheAgent(t *testing.T, size int, busyOldest bool, cfg Config) *Agent {
	t.Helper()
	setDiskFree(t, 1<<40)
	cfg.ControllerURL, cfg.StateDir, cfg.GoBuildCache, cfg.Log = "http://127.0.0.1:1", t.TempDir(), true, io.Discard
	ag, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	root := ag.cfg.GoBuildCacheDir()
	key := gobuildcache.ToolsKey("")
	for i, id := range []string{cacheProjectBusy, cacheProjectOld, cacheProjectMid} {
		p, err := gobuildcache.Prepare(context.Background(), root, id, key)
		if err != nil {
			t.Fatal(err)
		}
		p.Release()
		if err := os.WriteFile(filepath.Join(p.Dir, "go", "ab01-a"), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		used := time.Now().Add(-time.Duration(3-i) * time.Hour)
		if err := os.Chtimes(filepath.Join(root, id, "last-used"), used, used); err != nil {
			t.Fatal(err)
		}
	}
	if busyOldest {
		ag.workers["w1"] = &workerProc{id: "w1", att: &activeAttempt{job: nodeproto.Job{ProjectID: cacheProjectBusy}}}
	}
	return ag
}

func cachedProjects(t *testing.T, ag *Agent) []string {
	t.Helper()
	ps, err := gobuildcache.Projects(ag.cfg.GoBuildCacheDir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

// TC-567: over the build cache limit the agent removes the least recently
// used project caches until under it, never the cache of a project whose
// attempt a worker holds; under the limit it removes nothing.
func TestGoBuildCacheTrimLeastRecentlyUsedNotInUse(t *testing.T) {
	ag := cacheAgent(t, 1000, true, Config{GoBuildCacheMaxBytes: 2500})
	if n := ag.trimGoBuildCaches(context.Background()); n != 1 {
		t.Fatalf("removed %d", n)
	}
	got := cachedProjects(t, ag)
	if len(got) != 2 || got[0] != cacheProjectBusy || got[1] != cacheProjectMid {
		t.Fatalf("left %v", got)
	}
	ag = cacheAgent(t, 1000, false, Config{GoBuildCacheMaxBytes: 1 << 20})
	if n := ag.trimGoBuildCaches(context.Background()); n != 0 {
		t.Fatalf("removed %d under the limit", n)
	}
}

// setDiskFree makes the free disk space read as n for the test.
func setDiskFree(t *testing.T, n int64) {
	t.Helper()
	old := diskFree
	diskFree = func(string) int64 { return n }
	t.Cleanup(func() { diskFree = old })
}

// fillCacheArea puts n bytes of dependency cache in the agent's cache area.
func fillCacheArea(t *testing.T, ag *Agent, n int) {
	t.Helper()
	p := filepath.Join(ag.cfg.StateDir, "cache", "deps", "blob")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TC-567: with a cache area quota the build cache is its lowest-priority
// tenant: its cap is a quarter of the quota (below the configured limit),
// and with other content near the quota it gives way until the area is
// under nine tenths; with room in both it removes nothing.
func TestGoBuildCacheTrimForTheCacheQuota(t *testing.T) {
	// A quarter of 200000 is 50000: two of the three 30000-byte caches go.
	ag := cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30, StorageQuota: map[string]int64{quota.Cache: 200000}})
	if n := ag.trimGoBuildCaches(context.Background()); n != 2 {
		t.Fatalf("share of the quota: removed %d", n)
	}
	if got := cachedProjects(t, ag); len(got) != 1 || got[0] != cacheProjectMid {
		t.Fatalf("left %v", got)
	}
	// 300000 of dependencies and 90000 of build caches in 400000: the area
	// must go under 360000.
	ag = cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30, StorageQuota: map[string]int64{quota.Cache: 400000}})
	fillCacheArea(t, ag, 300000)
	if n := ag.trimGoBuildCaches(context.Background()); n != 2 {
		t.Fatalf("area near the quota: removed %d", n)
	}
	ag = cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30, StorageQuota: map[string]int64{quota.Cache: 400000}})
	if n := ag.trimGoBuildCaches(context.Background()); n != 0 {
		t.Fatalf("removed %d with room in the area", n)
	}
}

// TC-578: without a quota the caches may use a quarter of the space they
// could have (their own plus the free space); an attempt does not get the
// project cache when the free space is under the floor, or when the cache
// area is at nine tenths of its quota, and the refusal names why.
func TestGoBuildCacheFollowsFreeSpaceAndRefusesWithoutRoom(t *testing.T) {
	ag := cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30})
	setDiskFree(t, 100000)
	// (90000 + 100000) / 4 = 47500: two go.
	if n := ag.trimGoBuildCaches(context.Background()); n != 2 {
		t.Fatalf("free space share: removed %d", n)
	}
	if r := ag.goBuildCacheRefusal(); r != analysis.BuildCacheDiskLow {
		t.Fatalf("100000 bytes free: %q", r)
	}
	setDiskFree(t, 0) // unknown: no refusal
	if r := ag.goBuildCacheRefusal(); r != "" {
		t.Fatalf("unknown free space: %q", r)
	}
	setDiskFree(t, 10<<30)
	if r := ag.goBuildCacheRefusal(); r != "" {
		t.Fatalf("10 GiB free: %q", r)
	}
	full := cacheAgent(t, 1000, false, Config{StorageQuota: map[string]int64{quota.Cache: 100000}})
	fillCacheArea(t, full, 95000)
	if r := full.goBuildCacheRefusal(); r != analysis.BuildCacheAreaFull {
		t.Fatalf("area at the quota: %q", r)
	}
	roomy := cacheAgent(t, 1000, false, Config{StorageQuota: map[string]int64{quota.Cache: 1 << 30}})
	if r := roomy.goBuildCacheRefusal(); r != "" {
		t.Fatalf("roomy area: %q", r)
	}
	off := cacheAgent(t, 1000, false, Config{StorageQuota: map[string]int64{quota.Cache: 100000}})
	off.cfg.GoBuildCache = false
	fillCacheArea(t, off, 95000)
	if r := off.goBuildCacheRefusal(); r != "" {
		t.Fatalf("switched off: %q", r)
	}
}

// TC-579: a dependency fetch short of room gets the unused project caches,
// least recently used first, until it has what it asked for; the cache of
// a project whose attempt a worker holds stays.
func TestGoBuildCacheReclaimForDependencies(t *testing.T) {
	ag := cacheAgent(t, 1000, true, Config{})
	if freed := ag.reclaimGoBuildCaches(context.Background(), 1500); freed < 2000 {
		t.Fatalf("freed %d", freed)
	}
	if got := cachedProjects(t, ag); len(got) != 1 || got[0] != cacheProjectBusy {
		t.Fatalf("left %v", got)
	}
	if freed := ag.reclaimGoBuildCaches(context.Background(), 1<<20); freed != 0 {
		t.Fatalf("the cache in use gave %d", freed)
	}
	ag = cacheAgent(t, 1000, false, Config{})
	if freed := ag.reclaimGoBuildCaches(context.Background(), 500); freed < 1000 || len(cachedProjects(t, ag)) != 2 {
		t.Fatalf("one cache is enough: freed %d left %v", freed, cachedProjects(t, ag))
	}
}

// TC-591: eviction of a project whose cache file a stray process still
// holds open never stops the pass: where the open file keeps the cache
// from being moved or removed (Windows) the cache stays or is left as a
// retired directory, the others go, and once the file is closed the next
// pass removes the rest.
func TestGoBuildCacheEvictionRetriesWhatIsHeldOpen(t *testing.T) {
	ag := cacheAgent(t, 1000, false, Config{GoBuildCacheMaxBytes: 1})
	f, err := os.Open(filepath.Join(ag.cfg.GoBuildCacheDir(), cacheProjectOld, gobuildcache.ToolsKey(""), "go", "ab01-a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	ag.trimGoBuildCaches(context.Background())
	if got := cachedProjects(t, ag); len(got) > 1 || len(got) == 1 && got[0] != cacheProjectOld {
		t.Fatalf("left %v", got)
	}
	_ = f.Close()
	ag.trimGoBuildCaches(context.Background())
	if got := cachedProjects(t, ag); len(got) != 0 {
		t.Fatalf("left after the file was closed %v", got)
	}
	items, err := os.ReadDir(ag.cfg.GoBuildCacheDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Name() != "locks" {
			t.Fatalf("left in the cache root: %s", it.Name())
		}
	}
}

// TC-568: the retention sweep counts the project caches unused for the age
// and removes them only in apply mode, keeping the one in use.
func TestGoBuildCacheRetentionSweep(t *testing.T) {
	ag := cacheAgent(t, 100, true, Config{})
	rep := nodeproto.RetentionSweepReport{Detail: map[string]int64{}}
	ag.sweepGoBuildCaches(&rep, time.Now().Add(-90*time.Minute), false)
	if rep.Candidates != 2 || rep.Detail["go_build_cache"] != 2 || rep.Removed != 0 || len(cachedProjects(t, ag)) != 3 {
		t.Fatalf("report mode %+v", rep)
	}
	rep = nodeproto.RetentionSweepReport{Detail: map[string]int64{}}
	ag.sweepGoBuildCaches(&rep, time.Now().Add(-90*time.Minute), true)
	if rep.Removed != 1 || rep.Detail["go_build_cache_kept_in_use"] != 1 {
		t.Fatalf("apply mode %+v", rep)
	}
	if got := cachedProjects(t, ag); len(got) != 2 || got[0] != cacheProjectBusy {
		t.Fatalf("left %v", got)
	}
}

// TC-569: the hello names the cache root only when the cache is on, and the
// default limit applies when none is given.
func TestGoBuildCacheHelloAndDefaults(t *testing.T) {
	ag, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), GoBuildCache: true, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if ag.goBuildCacheRoot() != filepath.Join(ag.cfg.StateDir, "cache", "go-build") || ag.cfg.GoBuildCacheMaxBytes != DefaultGoBuildCacheMaxBytes {
		t.Fatalf("root %q limit %d", ag.goBuildCacheRoot(), ag.cfg.GoBuildCacheMaxBytes)
	}
	off, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if off.goBuildCacheRoot() != "" {
		t.Fatal("a switched-off cache is named in the hello")
	}
	if _, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), GoBuildCacheMaxBytes: -1}); err == nil {
		t.Fatal("negative limit accepted")
	}
}

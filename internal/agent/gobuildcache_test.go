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
)

const (
	cacheProjectOld  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	cacheProjectMid  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	cacheProjectBusy = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

// cacheAgent is an agent (not started) whose build cache holds three
// project caches of size bytes each, used 3, 2 and 1 hours ago; the least
// recently used one's project is running on a worker when busyOldest.
func cacheAgent(t *testing.T, size int, busyOldest bool, cfg Config) *Agent {
	t.Helper()
	cfg.ControllerURL, cfg.StateDir, cfg.GoBuildCache, cfg.Log = "http://127.0.0.1:1", t.TempDir(), true, io.Discard
	ag, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	root := ag.cfg.GoBuildCacheDir()
	key := gobuildcache.ToolsKey("")
	for i, id := range []string{cacheProjectBusy, cacheProjectOld, cacheProjectMid} {
		p, err := gobuildcache.Prepare(root, id, key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.Dir, "go", "entry"), make([]byte, size), 0o600); err != nil {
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

// TC-567: the node's cache area within a tenth of its quota also makes the
// agent remove project caches (dependency fetches budget by the room left
// in the area, and a node over its cache quota takes no claims); with more
// room it removes none.
func TestGoBuildCacheTrimForTheCacheQuota(t *testing.T) {
	ag := cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30, StorageQuota: map[string]int64{quota.Cache: 95000}})
	if n := ag.trimGoBuildCaches(context.Background()); n != 1 {
		t.Fatalf("removed %d", n)
	}
	if got := cachedProjects(t, ag); len(got) != 2 || got[0] != cacheProjectOld {
		t.Fatalf("left %v", got)
	}
	ag = cacheAgent(t, 30000, false, Config{GoBuildCacheMaxBytes: 1 << 30, StorageQuota: map[string]int64{quota.Cache: 120000}})
	if n := ag.trimGoBuildCaches(context.Background()); n != 0 {
		t.Fatalf("removed %d with room in the area", n)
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

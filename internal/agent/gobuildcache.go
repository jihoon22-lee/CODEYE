package agent

import (
	"context"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// The project Go build caches (A105, docs/analyzers/go.md#go-빌드-캐시): the
// worker prepares and uses them; the agent removes them. A cache is removed
// only while no attempt of its project runs on this agent: the check and
// the rename that takes the cache away happen under ag.mu, where a claim
// also records its attempt before the job reaches a worker, so an attempt
// either sees the cache before it is taken or starts an empty one.
//
// Removal, least recently used project first:
//   - all project caches together over --go-build-cache-max-bytes;
//   - the node's cache area at nine tenths of quota.cache_bytes, or the
//     caches over their share of it or of the free disk space (below);
//   - a dependency fetch short of room in the cache area;
//   - the retention sweep: a cache unused for the retention age is counted,
//     and removed in apply mode (retention.go).

// goBuildCacheEvery is how often the caches are measured against the limits.
var goBuildCacheEvery = 5 * time.Minute

// goBuildCacheRoot is the hello's go_build_cache_root: "" when switched off.
func (ag *Agent) goBuildCacheRoot() string {
	if !ag.cfg.GoBuildCache {
		return ""
	}
	return ag.cfg.GoBuildCacheDir()
}

// goBuildCacheLoop trims the caches a minute after start, then every
// goBuildCacheEvery, until ctx ends.
func (ag *Agent) goBuildCacheLoop(ctx context.Context) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		ag.trimGoBuildCaches(ctx)
		wait = goBuildCacheEvery
	}
}

// projectsInUse are the projects of the attempts workers hold. The caller
// holds ag.mu.
func (ag *Agent) projectsInUseLocked() map[string]bool {
	out := map[string]bool{}
	for _, w := range ag.workers {
		if w.att != nil && w.att.job.ProjectID != "" {
			out[w.att.job.ProjectID] = true
		}
	}
	return out
}

// retireGoBuildCache takes p's cache away unless an attempt of p runs.
func (ag *Agent) retireGoBuildCache(p gobuildcache.Project) (string, bool) {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	if ag.projectsInUseLocked()[p.ID] {
		return "", false
	}
	dir, err := gobuildcache.Retire(ag.cfg.GoBuildCacheDir(), p)
	if err != nil {
		return "", false
	}
	return dir, true
}

// The build cache is the lowest-priority tenant of the node's cache
// storage area (dependency fetches and the module cache come first):
//   - with a cache area quota its cap is the smaller of
//     --go-build-cache-max-bytes and a quarter of the quota, and the area
//     itself is kept under nine tenths of the quota;
//   - without one its cap is the smaller of --go-build-cache-max-bytes and
//     a quarter of the space the caches could use (theirs plus the free
//     space of the state directory's filesystem);
//   - an attempt does not get the project cache while the area is at nine
//     tenths of its quota, or, without a quota, while the free space is
//     under goBuildCacheFreeFloor (goBuildCacheRefusal);
//   - a dependency fetch short of room asks the agent to remove unused
//     project caches before it gives up (reclaimGoBuildCaches).
const (
	goBuildCacheQuotaShare   = 4
	goBuildCacheFreeShare    = 4
	goBuildCacheAreaHeadroom = 10
	goBuildCacheFreeFloor    = 2 << 30
)

// diskFree is the free space of dir's filesystem available to the agent;
// 0 when unknown.
var diskFree = func(dir string) int64 {
	_, disk := hostCapacity(dir)
	return disk
}

// goBuildCacheCap is the size the project caches together may have now,
// given their total size.
func (ag *Agent) goBuildCacheCap(total int64) int64 {
	limit := ag.cfg.GoBuildCacheMaxBytes
	if q := ag.cfg.StorageQuota[quota.Cache]; q > 0 {
		return min(limit, q/goBuildCacheQuotaShare)
	}
	if free := diskFree(ag.cfg.StateDir); free > 0 {
		return min(limit, (total+free)/goBuildCacheFreeShare)
	}
	return limit
}

// cacheAreaBytes measures the node's cache storage area (every reader of
// the quota measures the same layout).
func (ag *Agent) cacheAreaBytes() (int64, bool) {
	layout := quota.Layout{AgentStateDir: ag.cfg.StateDir, GoModCache: ag.cfg.GoModCache, DependencyCache: ag.cfg.DependencyCacheDir}
	u, err := quota.Measure(layout, quota.Cache)
	if err != nil {
		return 0, false
	}
	return u.Bytes, true
}

// goBuildCacheRefusal is why the next attempt may not use its project's
// build cache ("" when it may). The cache area is measured at most every
// storageMeasureEvery.
func (ag *Agent) goBuildCacheRefusal() string {
	if !ag.cfg.GoBuildCache {
		return ""
	}
	if q := ag.cfg.StorageQuota[quota.Cache]; q > 0 {
		ag.cacheAreaMu.Lock()
		defer ag.cacheAreaMu.Unlock()
		if ag.cacheAreaAt.IsZero() || time.Since(ag.cacheAreaAt) >= storageMeasureEvery {
			if n, ok := ag.cacheAreaBytes(); ok {
				ag.cacheAreaUsed, ag.cacheAreaAt = n, time.Now()
			}
		}
		if ag.cacheAreaUsed >= q-q/goBuildCacheAreaHeadroom {
			return analysis.BuildCacheAreaFull
		}
		return ""
	}
	if free := diskFree(ag.cfg.StateDir); free > 0 && free < goBuildCacheFreeFloor {
		return analysis.BuildCacheDiskLow
	}
	return ""
}

// removeGoBuildCacheLeftovers deletes retired directories an interrupted
// removal left, logging each it cannot remove once.
func (ag *Agent) removeGoBuildCacheLeftovers() {
	for _, name := range gobuildcache.RemoveLeftovers(ag.cfg.GoBuildCacheDir()) {
		ag.cacheAreaMu.Lock()
		seen := ag.leftoversLogged[name]
		if ag.leftoversLogged == nil {
			ag.leftoversLogged = map[string]bool{}
		}
		ag.leftoversLogged[name] = true
		ag.cacheAreaMu.Unlock()
		if !seen {
			ag.log("warn", "go_build_cache_leftover_not_removed", "dir", name)
		}
	}
}

// evictGoBuildCaches removes the least recently used project caches no
// attempt uses while more() holds, and answers how many and how many bytes.
func (ag *Agent) evictGoBuildCaches(ctx context.Context, more func(freed int64) bool) (int, int64) {
	projects, err := gobuildcache.Projects(ag.cfg.GoBuildCacheDir())
	if err != nil {
		return 0, 0
	}
	removed, freed := 0, int64(0)
	for _, p := range projects {
		if !more(freed) || ctx.Err() != nil {
			break
		}
		dir, ok := ag.retireGoBuildCache(p)
		if !ok {
			continue
		}
		size := gobuildcache.Size(dir)
		if err := gobuildcache.Remove(dir); err != nil {
			ag.log("warn", "go_build_cache_not_removed")
			continue
		}
		freed += size
		removed++
	}
	return removed, freed
}

// trimGoBuildCaches removes the least recently used project caches no
// attempt uses while a limit is exceeded, and answers how many it removed.
func (ag *Agent) trimGoBuildCaches(ctx context.Context) int {
	ag.removeGoBuildCacheLeftovers()
	total := gobuildcache.Total(ag.cfg.GoBuildCacheDir())
	limit := ag.goBuildCacheCap(total)
	areaLimit := ag.cfg.StorageQuota[quota.Cache]
	var area int64
	if areaLimit > 0 {
		area, _ = ag.cacheAreaBytes()
	}
	areaHigh := areaLimit - areaLimit/goBuildCacheAreaHeadroom
	removed, freed := ag.evictGoBuildCaches(ctx, func(freed int64) bool {
		return total-freed > limit || (areaLimit > 0 && area-freed >= areaHigh)
	})
	if removed > 0 {
		ag.log("info", "go_build_cache_trimmed", "projects", strconv.Itoa(removed), "bytes", strconv.FormatInt(freed, 10))
	}
	return removed
}

// reclaimGoBuildCaches removes unused project caches until at least bytes
// are freed (a dependency fetch short of room in the cache area), and
// answers the bytes freed.
func (ag *Agent) reclaimGoBuildCaches(ctx context.Context, bytes int64) int64 {
	removed, freed := ag.evictGoBuildCaches(ctx, func(freed int64) bool { return freed < bytes })
	if removed > 0 {
		ag.log("info", "go_build_cache_reclaimed", "projects", strconv.Itoa(removed), "bytes", strconv.FormatInt(freed, 10))
		ag.cacheAreaMu.Lock()
		ag.cacheAreaAt = time.Time{}
		ag.cacheAreaMu.Unlock()
	}
	return freed
}

// discardGoBuildCachesAfterUncleanStop runs before the agent takes work:
// after an unclean stop (no orderly-stop mark of this boot) every project
// cache is removed (gobuildcache.DiscardAfterUncleanStop).
func (ag *Agent) discardGoBuildCachesAfterUncleanStop() {
	removed, failed := gobuildcache.DiscardAfterUncleanStop(ag.cfg.GoBuildCacheDir(), gobuildcache.BootID())
	if removed > 0 {
		ag.log("info", "go_build_cache_discarded_after_unclean_stop", "projects", strconv.Itoa(removed))
	}
	if len(failed) > 0 {
		ag.log("warn", "go_build_cache_not_removed", "count", strconv.Itoa(len(failed)))
	}
}

// markGoBuildCacheCleanStop records the orderly stop for the next start.
func (ag *Agent) markGoBuildCacheCleanStop() {
	if err := gobuildcache.MarkCleanStop(ag.cfg.GoBuildCacheDir(), gobuildcache.BootID()); err != nil {
		ag.log("warn", "go_build_cache_stop_unrecorded")
	}
}

// sweepGoBuildCaches adds the project caches unused since cutoff to a
// retention sweep: counted, and removed in apply mode unless an attempt of
// the project runs.
func (ag *Agent) sweepGoBuildCaches(rep *nodeproto.RetentionSweepReport, cutoff time.Time, apply bool) {
	if !ag.cfg.GoBuildCache {
		return
	}
	root := ag.cfg.GoBuildCacheDir()
	projects, err := gobuildcache.Projects(root)
	if err != nil {
		rep.Detail["go_build_cache_kept_unreadable"]++
		return
	}
	for _, p := range projects {
		if !p.LastUsed.Before(cutoff) {
			continue
		}
		size := gobuildcache.Size(p.Path)
		rep.Candidates++
		rep.CandidateBytes += size
		rep.Detail["go_build_cache"]++
		if !apply {
			continue
		}
		dir, ok := ag.retireGoBuildCache(p)
		if !ok {
			rep.Detail["go_build_cache_kept_in_use"]++
			continue
		}
		if err := gobuildcache.Remove(dir); err != nil {
			rep.Failed++
			continue
		}
		rep.Removed++
		rep.RemovedBytes += size
	}
}

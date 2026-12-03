package agent

import (
	"context"
	"strconv"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
)

// The project Go build caches (A105, docs/ANALYZERS.md#go-빌드-캐시): the
// worker prepares and uses them; the agent removes them. A cache is removed
// only while no attempt of its project runs on this agent: the check and
// the rename that takes the cache away happen under ag.mu, where a claim
// also records its attempt before the job reaches a worker, so an attempt
// either sees the cache before it is taken or starts an empty one.
//
// Removal, least recently used project first:
//   - all project caches together over --go-build-cache-max-bytes;
//   - the node's cache area at or over quota.cache_bytes (a node over its
//     cache limit takes no claims, so the build cache must not keep it there);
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
	gobuildcache.RemoveLeftovers(ag.cfg.GoBuildCacheDir())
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

// goBuildCacheAreaHeadroom is the share (1/n) of the cache area quota the
// build cache trim keeps free.
const goBuildCacheAreaHeadroom = 10

// trimGoBuildCaches removes the least recently used project caches no
// attempt uses while a limit is exceeded, and answers how many it removed.
func (ag *Agent) trimGoBuildCaches(ctx context.Context) int {
	root := ag.cfg.GoBuildCacheDir()
	projects, err := gobuildcache.Projects(root)
	if err != nil || len(projects) == 0 {
		return 0
	}
	total := gobuildcache.Size(root)
	areaLimit := ag.cfg.StorageQuota[quota.Cache]
	var area int64
	if areaLimit > 0 {
		layout := quota.Layout{AgentStateDir: ag.cfg.StateDir, GoModCache: ag.cfg.GoModCache, DependencyCache: ag.cfg.DependencyCacheDir}
		if u, err := quota.Measure(layout, quota.Cache); err == nil {
			area = u.Bytes
		}
	}
	// The build cache keeps a tenth of the cache area free: dependency
	// fetches budget their downloads by the room left in the area, and a
	// node whose area reaches its quota takes no claims.
	areaHigh := areaLimit - areaLimit/goBuildCacheAreaHeadroom
	over := func() bool { return total > ag.cfg.GoBuildCacheMaxBytes || (areaLimit > 0 && area >= areaHigh) }
	removed, freed := 0, int64(0)
	for _, p := range projects {
		if !over() || ctx.Err() != nil {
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
		total, area, freed = total-size, area-size, freed+size
		removed++
	}
	if removed > 0 {
		ag.log("info", "go_build_cache_trimmed", "projects", strconv.Itoa(removed), "bytes", strconv.FormatInt(freed, 10))
	}
	return removed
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

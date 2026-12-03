package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// perTaskGoBuildCaches makes every Go analyzer task use empty caches in its
// own scratch, as before the shared cache. Only the real-tool comparison
// test sets it, to compare the shared cache with that behaviour.
var perTaskGoBuildCaches = false

// goBuildCache returns the source of the attempt's Go build and Staticcheck
// cache (A105, docs/ANALYZERS.md#go-빌드-캐시) and the function that ends
// its use once the attempt's tasks have finished (never nil). The cache is
// opened when the first Go analyzer task asks for it, so an attempt
// without a Go task neither marks the project cache used nor trims it.
//
// With the hello's go_build_cache_root and the job's project the cache is
// the node's cache of the project for the configured go, Staticcheck and
// errcheck; it stays after the attempt. Otherwise (the cache is switched
// off, an older controller sends no project) it is one cache in the
// attempt scratch, removed with it; so is it when the agent refused the
// project cache (no room) or the project cache cannot be prepared (no
// shared lock, a discard pending, an error), and the tasks then record why.
func (w *worker) goBuildCache(a *attempt) (*analysis.BuildCacheSource, func()) {
	if perTaskGoBuildCaches {
		return nil, func() {}
	}
	var mu sync.Mutex
	release := func() {}
	src := analysis.NewBuildCacheSource(func() *analysis.BuildCache {
		c, r := w.openGoBuildCache(a)
		mu.Lock()
		release = r
		mu.Unlock()
		return c
	})
	return src, func() {
		mu.Lock()
		defer mu.Unlock()
		release()
	}
}

func (w *worker) openGoBuildCache(a *attempt) (*analysis.BuildCache, func()) {
	reason := ""
	if root := w.hello.GoBuildCacheRoot; root != "" && domain.ValidID(a.job.ProjectID) {
		reason = a.job.GoBuildCacheRefused
		if reason == "" {
			tools := w.hello.AnalyzerTools
			key := gobuildcache.ToolsKey(w.hello.GoExecutable, tools["staticcheck"], tools["errcheck"])
			p, err := gobuildcache.Prepare(a.ctx, root, a.job.ProjectID, key)
			if err == nil {
				state := analysis.BuildCacheCold
				if p.Warm {
					state = analysis.BuildCacheWarm
				}
				if p.Discarded {
					w.log("info", "go_build_cache_discarded", "")
				}
				return &analysis.BuildCache{Dir: p.Dir, Scope: analysis.BuildCacheProject, State: state, BytesBefore: p.BytesBefore}, p.Release
			}
			switch {
			case errors.Is(err, gobuildcache.ErrLockUnavailable):
				reason = analysis.BuildCacheLockUnavailable
			case errors.Is(err, gobuildcache.ErrDiscardPending):
				reason = analysis.BuildCacheDiscardPending
			default:
				reason = analysis.BuildCacheUnavailable
			}
			w.log("warn", "go_build_cache_unavailable", reason)
		}
	}
	dir := filepath.Join(a.scratch, "go-build-cache")
	for _, d := range []string{"go", "staticcheck"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			// Each Go task then uses empty caches in its own scratch.
			return nil, func() {}
		}
	}
	return &analysis.BuildCache{Dir: dir, Scope: analysis.BuildCacheAttempt, State: analysis.BuildCacheCold, Reason: reason}, func() {}
}

// discardFailedBuildCache marks the project cache a failed Go analyzer task
// used for emptying before its next use (a damaged entry would fail every
// later run of the project the same way) and records that on the task.
func (w *worker) discardFailedBuildCache(res analysis.TaskResult) analysis.TaskResult {
	c := res.BuildCache
	if c == nil || c.Scope != analysis.BuildCacheProject || res.Status != domain.TaskFailed {
		return res
	}
	if err := gobuildcache.MarkDiscard(w.hello.GoBuildCacheRoot, c.Dir); err != nil {
		w.log("warn", "go_build_cache_discard_failed", "")
		return res
	}
	marked := *c
	marked.Discarded = true
	res.BuildCache = &marked
	w.log("info", "go_build_cache_discard_requested", "")
	return res
}

// reclaimCache asks the agent to remove unused project build caches until
// bytes of the cache area are free, and answers the bytes freed (0 when
// the agent cannot). nil when the agent's hello does not offer it (an
// older agent): the dependency fetch then narrows or ends
// cache_quota_exceeded as before.
func (w *worker) reclaimCache(a *attempt) func(context.Context, int64) int64 {
	if !w.hello.ReclaimCache {
		return nil
	}
	return func(ctx context.Context, bytes int64) int64 {
		if bytes <= 0 || ctx.Err() != nil {
			return 0
		}
		id, epoch := a.ref()
		var out workerproto.ReclaimResult
		if err := w.request(a, &workerproto.ReclaimCache{AttemptID: id, Epoch: epoch, Bytes: bytes}, 2*time.Minute, &out); err != nil {
			return 0
		}
		return out.Freed
	}
}

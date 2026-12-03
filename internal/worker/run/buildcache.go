package run

import (
	"os"
	"path/filepath"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// perTaskGoBuildCaches makes every Go analyzer task use empty caches in its
// own scratch, as before the shared cache. Only the real-tool comparison
// test sets it, to compare the shared cache with that behaviour.
var perTaskGoBuildCaches = false

// goBuildCache prepares the attempt's Go build and Staticcheck cache
// (A105, docs/ANALYZERS.md#go-빌드-캐시) once, before any task runs, so the
// Go analyzers of the attempt share it and every Go task records the same
// state whatever order the tasks run in.
//
// With the hello's go_build_cache_root and the job's project the cache is
// the node's cache of the project for the configured go, Staticcheck and
// errcheck; it stays after the attempt. Otherwise (the cache is switched
// off, an older controller sends no project, or the project cache cannot be
// prepared) it is one cache in the attempt scratch, removed with it. A
// project cache that cannot be prepared is logged, and the tasks record the
// attempt scope they used instead. release (never nil) ends the attempt's
// use of a project cache once its tasks have finished.
func (w *worker) goBuildCache(a *attempt) (cache *analysis.BuildCache, release func()) {
	release = func() {}
	if perTaskGoBuildCaches {
		return nil, release
	}
	if root := w.hello.GoBuildCacheRoot; root != "" && domain.ValidID(a.job.ProjectID) {
		tools := w.hello.AnalyzerTools
		key := gobuildcache.ToolsKey(w.hello.GoExecutable, tools["staticcheck"], tools["errcheck"])
		p, err := gobuildcache.Prepare(root, a.job.ProjectID, key)
		if err == nil {
			state := analysis.BuildCacheCold
			if p.Warm {
				state = analysis.BuildCacheWarm
			}
			return &analysis.BuildCache{Dir: p.Dir, Scope: analysis.BuildCacheProject, State: state, BytesBefore: p.BytesBefore}, p.Release
		}
		w.log("warn", "go_build_cache_unavailable", "")
	}
	dir := filepath.Join(a.scratch, "go-build-cache")
	for _, d := range []string{"go", "staticcheck"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			// Each Go task then uses empty caches in its own scratch.
			return nil, release
		}
	}
	return &analysis.BuildCache{Dir: dir, Scope: analysis.BuildCacheAttempt, State: analysis.BuildCacheCold}, release
}

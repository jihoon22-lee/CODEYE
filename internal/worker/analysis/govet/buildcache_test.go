package govet

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-570: the cache path is redacted with either path separator, since
// tools on Windows print paths with / as well as \.
func TestBuildCacheRedactBothSeparators(t *testing.T) {
	for dir, want := range map[string][]string{
		`C:\codeye\agent\cache\go-build\p\tools-x`:   {`C:\codeye\agent\cache\go-build\p\tools-x`, `C:/codeye/agent/cache/go-build/p/tools-x`},
		"/srv/codeye/agent/cache/go-build/p/tools-x": {"/srv/codeye/agent/cache/go-build/p/tools-x", `\srv\codeye\agent\cache\go-build\p\tools-x`},
	} {
		job := analysis.Job{GoBuildCache: &analysis.BuildCache{Dir: dir, Scope: analysis.BuildCacheProject, State: analysis.BuildCacheCold}}
		got := map[string]bool{}
		for _, f := range BuildCacheRedact(job) {
			got[f] = true
		}
		for _, w := range want {
			if !got[w] {
				t.Errorf("%s: %q not redacted (%v)", dir, w, got)
			}
		}
	}
	if len(BuildCacheRedact(analysis.Job{})) != 0 {
		t.Fatal("forms without a cache")
	}
}

// TC-570: go vet's stored executions and artifacts never carry the node's
// build cache path: an error naming it (here a cache that cannot be
// initialised) is stored redacted.
func TestBuildCachePathIsRedacted(t *testing.T) {
	h, err := New(Config{GoExecutable: packtest.GoExecutable(t)})
	if err != nil {
		t.Fatal(err)
	}
	f := packtest.NewFixture(t, "", map[string]string{"go.mod": "module example.org/c\n\ngo 1.22\n", "c.go": "package c\n"}, domain.Scope{Kind: "full"})
	dir := packtest.BrokenBuildCache(t, &f.Job)
	res := packtest.RunTask(t, h.Analyzer(), f.Job, HandlerName, &executor.Executor{})
	if res.Status == domain.TaskSucceeded {
		t.Fatal("go vet succeeded without a usable build cache")
	}
	packtest.AssertBuildCacheRedacted(t, res, dir)
	if res.BuildCache == nil || res.BuildCache.Scope != "project" {
		t.Fatalf("build cache record %+v", res.BuildCache)
	}
}

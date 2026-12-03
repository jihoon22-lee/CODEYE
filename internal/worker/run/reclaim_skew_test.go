//go:build linux

package run

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// preparedFetcher (test-only) is a Go dependency fetcher that downloads
// nothing and reports the module prepared.
type preparedFetcher struct{}

func (preparedFetcher) Ecosystem() string { return "go" }
func (preparedFetcher) Plan(analysis.Job) ([]deps.Module, error) {
	return []deps.Module{{Dir: ".", Title: "Go dependencies"}}, nil
}
func (preparedFetcher) Fetch(context.Context, *deps.Env, deps.Module) deps.Outcome {
	return deps.Outcome{Status: domain.TaskSucceeded, State: depdoc.StatePrepared}
}

// TC-586: an agent from before reclaim_cache does not offer it in the hello
// (and would stop a worker that sent it). The worker then never sends it: a
// dependency fetch over the cache quota because of a build cache ends
// cache_quota_exceeded as before, and the attempt completes.
func TestNoReclaimWithoutTheAgentsOffer(t *testing.T) {
	e := newEnv(t)
	build := filepath.Join(e.state, "cache", "go-build", "abababab-abab-4bab-8bab-abababababab", "tools-x", "go")
	if err := os.MkdirAll(build, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(build, "ab01-d"), make([]byte, 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := deps.Wrap(&testHandler{script: "echo ok"}, deps.Config{CacheRoot: filepath.Join(e.state, "cache", "deps"), AgentStateDir: e.state, CacheQuotaBytes: 1 << 20}, preparedFetcher{})
	if err != nil {
		t.Fatal(err)
	}
	fa, in, done, _ := startWorker(t, h)
	defer func() {
		in.Close()
		<-done
	}()
	fa.hello(e) // no reclaim_cache offer
	job := localJob(e)
	job.AllowDependencyFetch = true
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	c := waitComplete(t, fa)
	if c.ResultManifestClientArtifact == nil {
		t.Fatalf("complete %+v", c)
	}
	fa.mu.Lock()
	var m analysis.ResultManifest
	err = json.Unmarshal(fa.artifacts[*c.ResultManifestClientArtifact], &m)
	for _, msg := range fa.msgs {
		if _, ok := msg.(*workerproto.ReclaimCache); ok {
			t.Error("reclaim_cache sent to an agent that does not offer it")
		}
	}
	fa.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range m.Tasks {
		if task.Key == "deps.go" {
			if task.Status != domain.TaskBudgetExhausted || task.Reason == nil || *task.Reason != depdoc.ReasonCacheQuotaExceeded {
				t.Fatalf("deps.go %+v", task)
			}
			if _, err := os.Stat(build); err != nil {
				t.Fatal("the build cache was removed")
			}
			return
		}
	}
	t.Fatalf("no deps.go task: %+v", m.Tasks)
}

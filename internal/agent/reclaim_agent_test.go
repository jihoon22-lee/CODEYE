//go:build linux

package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// preparedFetcher (test-only) is a Go dependency fetcher that downloads
// nothing and reports the module prepared: the test is about the room the
// fetch is given, not about a package manager.
type preparedFetcher struct{}

func (preparedFetcher) Ecosystem() string { return "go" }
func (preparedFetcher) Plan(analysis.Job) ([]deps.Module, error) {
	return []deps.Module{{Dir: ".", Title: "Go dependencies"}}, nil
}
func (preparedFetcher) Fetch(context.Context, *deps.Env, deps.Module) deps.Outcome {
	return deps.Outcome{Status: domain.TaskSucceeded, State: depdoc.StatePrepared}
}

// depsWorkerHandlers (worker role "worker-deps") wraps the mode handler in
// the dependency handler with the hello's dependency settings and
// preparedFetcher.
func depsWorkerHandlers(_ context.Context, h *workerproto.Hello, _ executor.Runner) ([]analysis.Handler, []string, error) {
	d := h.Dependencies
	w, err := deps.Wrap(modeHandler{}, deps.Config{CacheRoot: d.CacheRoot, AgentStateDir: d.AgentStateDir, CacheQuotaBytes: d.CacheQuotaBytes, MaxDownloadBytes: d.MaxDownloadBytes}, preparedFetcher{})
	if err != nil {
		return nil, nil, err
	}
	return []analysis.Handler{w}, nil, nil
}

// depsTask is the deps.go task of a completed attempt.
func depsTask(t *testing.T, r agentRun) analysis.ManifestTask {
	t.Helper()
	for _, task := range r.manifest.Tasks {
		if task.Key == "deps.go" {
			return task
		}
	}
	t.Fatalf("no deps.go task: %+v", r.manifest.Tasks)
	return analysis.ManifestTask{}
}

// seedProjectCache leaves a project build cache of size bytes on the node,
// with the orderly-stop mark of this boot so the agent keeps it at start.
func seedProjectCache(t *testing.T, root, project string, size int) string {
	t.Helper()
	p, err := gobuildcache.Prepare(context.Background(), root, project, gobuildcache.ToolsKey(""))
	if err != nil {
		t.Fatal(err)
	}
	p.Release()
	if err := os.WriteFile(filepath.Join(p.Dir, "go", "ab01-d"), make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := gobuildcache.MarkCleanStop(root, gobuildcache.BootID()); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, project)
}

const (
	reclaimQuota     = 4 << 20
	reclaimCacheSize = 6 << 20
)

// TC-584: through the agent and the worker protocol (reclaim_cache): a
// dependency fetch whose cache area is over its quota because of another
// project's unused build cache asks the agent, the agent removes that
// cache, the worker measures again and the fetch succeeds.
func TestAgentReclaimsAnUnusedBuildCacheForADependencyFetch(t *testing.T) {
	h := newHarness(t, "succeed")
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-deps")
	logs := &lockedBuf{}
	cfg.Log, cfg.GoBuildCache, cfg.DependencyFetch = logs, true, true
	cfg.StorageQuota = map[string]int64{quota.Cache: reclaimQuota}
	other := seedProjectCache(t, cfg.GoBuildCacheDir(), "abababab-abab-4bab-8bab-abababababab", reclaimCacheSize)
	h.fc.addJob(h.job())
	startAgent(t, cfg)
	c := waitFor(t, h.fc.completeCh, 2*time.Minute, "complete")
	if c.ResultManifestID == nil {
		t.Fatalf("complete %+v\nlogs %s", c, logs.String())
	}
	task := depsTask(t, h.fc.completedRun(t, c))
	if task.Status != domain.TaskSucceeded {
		t.Fatalf("deps.go %s %v\nlogs %s", task.Status, task.Reason, logs.String())
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("the unused build cache was kept: %v", err)
	}
}

// TC-585: the only build cache in the way belongs to a project whose
// attempt runs on the node: the agent removes nothing and the fetch ends
// cache_quota_exceeded, as without the build cache feature.
func TestAgentKeepsABuildCacheInUseForADependencyFetch(t *testing.T) {
	h := newHarness(t, "succeed")
	// The running attempt: a project whose source sleeps.
	busySrc, busyRoot := t.TempDir(), domain.NewID()
	if err := os.WriteFile(filepath.Join(busySrc, "mode"), []byte("sleep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-deps")
	cfg.SourceRoots[busyRoot] = busySrc
	cfg.Workers = 2
	logs := &lockedBuf{}
	cfg.Log, cfg.GoBuildCache, cfg.DependencyFetch = logs, true, true
	cfg.StorageQuota = map[string]int64{quota.Cache: reclaimQuota}
	const busyProject = "cdcdcdcd-cdcd-4dcd-8dcd-cdcdcdcdcdcd"
	busyCache := seedProjectCache(t, cfg.GoBuildCacheDir(), busyProject, reclaimCacheSize)
	busy := h.job()
	busy.Source.SourceRootID, busy.ProjectID = busyRoot, busyProject
	h.fc.addJob(busy)
	// This test requires a second concurrent assignment. Exercise the
	// transition explicitly so the host's own pressure cannot decide it.
	ag, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var recovered atomic.Bool
	ag.readPressure = func() admissionPressure {
		if recovered.Load() {
			return normalLoad
		}
		return oneAttempt
	}
	runTestAgent(t, ag)
	// The fetching attempt is offered once the busy attempt is held.
	deadline := time.Now().Add(time.Minute)
	for !ag.projectInUse(busyProject) {
		if time.Now().After(deadline) {
			t.Fatalf("the busy attempt never started\nlogs %s", logs.String())
		}
		select {
		case c := <-h.fc.completeCh:
			reason, _ := json.Marshal(c.Reason)
			t.Fatalf("busy attempt already ended with %s, reason %s", c.Outcome, reason)
		case <-time.After(20 * time.Millisecond):
		}
	}
	h.fc.addJob(h.job())
	_, before := h.fc.heartbeatState()
	h.fc.heartbeatsAfter(before, 2, 30*time.Second)
	hb, after := h.fc.heartbeatState()
	h.fc.mu.Lock()
	assigned := len(h.fc.attempts)
	h.fc.mu.Unlock()
	if after < before+2 || hb.Capacity.CPUCores != 1 || assigned != 1 {
		t.Fatalf("expected one assignment under pressure, got %d with %v cores after %d heartbeats", assigned, hb.Capacity.CPUCores, after-before)
	}
	recovered.Store(true)
	ag.heartbeatSoon()
	c := waitFor(t, h.fc.completeCh, 2*time.Minute, "complete")
	if c.ResultManifestID == nil {
		t.Fatalf("complete %+v\nlogs %s", c, logs.String())
	}
	task := depsTask(t, h.fc.completedRun(t, c))
	if task.Status != domain.TaskBudgetExhausted || task.Reason == nil || *task.Reason != depdoc.ReasonCacheQuotaExceeded {
		reason, _ := json.Marshal(task.Reason)
		t.Fatalf("deps.go %s %s\nlogs %s", task.Status, reason, logs.String())
	}
	if _, err := os.Stat(busyCache); err != nil {
		t.Fatalf("the cache in use was removed: %v", err)
	}
}

// projectInUse reports whether a worker holds an attempt of project.
func (ag *Agent) projectInUse(project string) bool {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return ag.projectsInUseLocked()[project]
}

//go:build linux

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// goWorkerHandlers (worker role "worker-go") is the deep-review composition
// of the worker with the hello's go and no other analyzer tool: discovery,
// the analyzer composite (go vet, gofmt) and review without a model.
func goWorkerHandlers(ctx context.Context, h *workerproto.Hello, runner executor.Runner) ([]analysis.Handler, []string, error) {
	probe, err := os.MkdirTemp("", "probe-")
	if err != nil {
		return nil, nil, err
	}
	cfg := builtin.Config{GoExecutable: h.GoExecutable, Tools: map[string]string{}, ProbeDir: probe, AdvertiseWithoutBaseline: true}
	c, _, err := builtin.Composite(ctx, cfg, runner)
	if err != nil {
		return nil, nil, err
	}
	d, err := discovery.Wrap(review.Handler{Static: c}, discovery.Config{Observer: discovery.ProbeObserver{GoExecutable: h.GoExecutable, Analyzers: builtin.Probes(cfg)}})
	if err != nil {
		return nil, nil, err
	}
	return []analysis.Handler{d}, nil, nil
}

// agentRun is one completed attempt as the fake controller stored it.
type agentRun struct {
	manifest  analysis.ResultManifest
	envelopes map[string][]byte
}

func (f *fakeController) completedRun(t *testing.T, c nodeproto.CompleteRequest) agentRun {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.attempts {
		if a.complete == nil || deref(a.complete.ResultManifestID) != deref(c.ResultManifestID) {
			continue
		}
		var out agentRun
		if err := json.Unmarshal(a.byID[deref(c.ResultManifestID)].body, &out.manifest); err != nil {
			t.Fatal(err)
		}
		out.envelopes = map[string][]byte{}
		for _, task := range out.manifest.Tasks {
			for _, art := range task.Artifacts {
				if art.Role == analysis.RoleObservations {
					out.envelopes[task.Key] = a.byID[art.ArtifactID].body
				}
			}
		}
		return out
	}
	t.Fatal("no attempt holds the result manifest")
	return agentRun{}
}

// comparable is the envelope with what differs between two attempts of the
// same source whatever the cache: the snapshot's manifest digest (it binds
// when the snapshot was taken) and the raw stream sizes (they count the
// unmasked attempt paths).
func (r agentRun) comparable(t *testing.T, key string) []byte {
	t.Helper()
	b := bytes.ReplaceAll(r.envelopes[key], []byte(r.manifest.Snapshot.ManifestDigest), []byte("<snapshot digest>"))
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var walk func(parent string, v any)
	walk = func(parent string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if k == "total_bytes" && (parent == "stdout" || parent == "stderr") {
					x[k] = "<raw size>"
					continue
				}
				walk(k, e)
			}
		case []any:
			for _, e := range x {
				walk(parent, e)
			}
		}
	}
	walk("", v)
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TC-564: through the agent (claim, job, worker hello, upload), a second
// claim of the same project on the node runs go vet with the build cache
// the first attempt left: the first records a cold project cache, the
// second a warm one, and both store the same observations. A claim without
// a project (an older controller) shares a cache within its attempt only
// and records nothing. The package with findings imports the other, so go
// vet reports them in one order: two independent packages report in the
// order they finish, cold or warm (the stream digest and offsets in the
// envelope then differ between any two runs).
//
// TC-576: a project cache found at start without an orderly-stop mark (a
// crash) is removed before the first claim, and an orderly stop leaves the
// mark.
func TestAgentSecondClaimOfAProjectUsesItsBuildCache(t *testing.T) {
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goExe); err != nil {
		t.Skip("go toolchain not found at GOROOT/bin")
	}
	h := newHarness(t, "succeed")
	for rel, body := range map[string]string{
		"go.mod":         "module example.test/cache\n\ngo 1.22\n",
		"main.go":        "package main\n\nfunc main() {}\n",
		"lib/lib.go":     "package lib\n\nimport \"fmt\"\n\n// P prints.\nfunc P(s string) { fmt.Printf(\"%d\\n\", s) }\n",
		"cmd/app/app.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.test/cache/lib\"\n)\n\nfunc main() {\n\tlib.P(\"x\")\n\tfmt.Println(\"%d\", 1)\n}\n",
	} {
		p := filepath.Join(h.src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const project = "66666666-6666-4666-8666-666666666666"
	job := h.job()
	job.ProjectID = project
	h.fc.addJob(job)
	h.fc.addJob(job)
	h.fc.addJob(h.job())
	logs := &lockedBuf{}
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-go")
	cfg.Log, cfg.GoExecutable, cfg.GoBuildCache = logs, goExe, true
	setDiskFree(t, 1<<40) // the free space of the test's temporary directory does not matter
	// A cache an earlier, crashed agent left.
	stale := filepath.Join(cfg.GoBuildCacheDir(), project, "tools-000000000000000000000000", "go", "ab", "ab01-a")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	ag, cancel, done := startAgent(t, cfg)
	var runs []agentRun
	for i := range 3 {
		c := waitFor(t, h.fc.completeCh, 5*time.Minute, "complete")
		if c.Outcome != nodeproto.OutcomeSucceeded && c.Outcome != nodeproto.OutcomePartial || c.CleanupState != "confirmed" || c.ResultManifestID == nil {
			t.Fatalf("attempt %d: complete %+v\nlogs %s", i+1, c, logs.String())
		}
		runs = append(runs, h.fc.completedRun(t, c))
	}
	record := func(r agentRun) *analysis.BuildCache {
		for _, task := range r.manifest.Tasks {
			if task.Key == "go-vet" {
				return task.BuildCache
			}
		}
		t.Fatalf("no go vet task: %+v", r.manifest.Tasks)
		return nil
	}
	if got := record(runs[0]); got == nil || got.Scope != analysis.BuildCacheProject || got.State != analysis.BuildCacheCold || got.BytesBefore != 0 {
		t.Fatalf("first claim %+v", got)
	}
	if got := record(runs[1]); got == nil || got.Scope != analysis.BuildCacheProject || got.State != analysis.BuildCacheWarm || got.BytesBefore <= 0 {
		t.Fatalf("second claim %+v", got)
	}
	if got := record(runs[2]); got != nil {
		t.Fatalf("claim without a project records %+v", got)
	}
	if !strings.Contains(string(runs[0].envelopes["go-vet"]), "printf") {
		t.Fatalf("the go vet finding is missing: %s", runs[0].envelopes["go-vet"])
	}
	for i, r := range runs[1:] {
		if len(r.envelopes) != len(runs[0].envelopes) {
			t.Fatalf("%d envelopes, first %d", len(r.envelopes), len(runs[0].envelopes))
		}
		for k := range runs[0].envelopes {
			if a, b := runs[0].comparable(t, k), r.comparable(t, k); !bytes.Equal(a, b) {
				t.Errorf("envelope %s of claim %d differs\n%s\n%s", k, i+2, a, b)
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(ag.cfg.GoBuildCacheDir(), project)); err != nil || len(entries) < 2 {
		t.Fatalf("project cache on the node %v %v", entries, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("the cache found after an unclean stop was kept")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	done <- nil // for cleanup
	if _, err := os.Stat(filepath.Join(ag.cfg.GoBuildCacheDir(), "clean-stop")); err != nil {
		t.Fatalf("orderly stop not recorded: %v", err)
	}
}

// TC-577: a retired directory that cannot be removed (a directory without
// write permission) is reported once and does not count towards the
// limit, so it causes no eviction.
func TestGoBuildCacheLeftoverIsNoReasonToEvict(t *testing.T) {
	logs := &lockedBuf{}
	ag := cacheAgent(t, 1000, false, Config{GoBuildCacheMaxBytes: 5000, Log: logs})
	ag.cfg.Log = logs
	stuck := filepath.Join(ag.cfg.GoBuildCacheDir(), ".evict-"+cacheProjectOld+"-1", "sub")
	if err := os.MkdirAll(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stuck, "big"), make([]byte, 50000), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	for range 2 {
		if n := ag.trimGoBuildCaches(context.Background()); n != 0 {
			t.Fatalf("evicted %d because of a leftover", n)
		}
	}
	if c := strings.Count(logs.String(), "go_build_cache_leftover_not_removed"); c != 1 {
		t.Fatalf("leftover reported %d times\n%s", c, logs.String())
	}
}

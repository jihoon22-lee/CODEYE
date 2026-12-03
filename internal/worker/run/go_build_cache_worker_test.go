//go:build linux

package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// goBuildCacheModule is a small Go module with go vet findings in two
// packages, one importing the other.
func goBuildCacheModule(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	for rel, body := range map[string]string{
		"go.mod":         "module example.test/cache\n\ngo 1.22\n",
		"lib/lib.go":     "package lib\n\nimport \"fmt\"\n\n// P prints.\nfunc P(s string) { fmt.Printf(\"%d\\n\", s) }\n",
		"cmd/app/app.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.test/cache/lib\"\n)\n\nfunc main() {\n\tlib.P(\"x\")\n\tfmt.Println(\"%d\", 1)\n}\n",
	} {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

// buildCacheRecords are the build cache records of the run's tasks by key.
func buildCacheRecords(r slotsRun) map[string]*analysis.BuildCache {
	out := map[string]*analysis.BuildCache{}
	for _, task := range r.manifest.Tasks {
		if task.BuildCache != nil {
			out[task.Key] = task.BuildCache
		}
	}
	return out
}

// TC-564: a second analysis of the same project on one node starts with the
// cache the first left (warm, its size recorded) and stores the same
// observations and report as the first (cold) one; both record the cache
// in the result manifest.
func TestGoBuildCacheSecondRunIsWarmWithTheSameResult(t *testing.T) {
	src := goBuildCacheModule(t)
	cache := runCache{root: filepath.Join(t.TempDir(), "go-build"), project: "33333333-3333-4333-8333-333333333333"}
	first := runWith(t, src, map[string]string{}, "", 1, false, cache)
	second := runWith(t, src, map[string]string{}, "", 1, false, cache)
	c1, c2 := buildCacheRecords(first), buildCacheRecords(second)
	if len(c1) == 0 || c1["go-vet"] == nil {
		t.Fatalf("first run records no build cache: %v", c1)
	}
	if got := *c1["go-vet"]; got.Scope != analysis.BuildCacheProject || got.State != analysis.BuildCacheCold || got.BytesBefore != 0 {
		t.Fatalf("first run %+v", got)
	}
	if got := c2["go-vet"]; got == nil || got.Scope != analysis.BuildCacheProject || got.State != analysis.BuildCacheWarm || got.BytesBefore <= 0 {
		t.Fatalf("second run %+v", got)
	}
	if a, b := normalizedReport(t, first), normalizedReport(t, second); string(a) != string(b) {
		t.Fatalf("report differs with a warm cache\n%s", firstDifference(a, b))
	}
	sameEnvelopes(t, first, second)
	if n := len(first.envelopes["go-vet"]); n == 0 {
		t.Fatal("no go vet observations")
	}
	if !strings.Contains(string(first.envelopes["go-vet"]), "printf") {
		t.Fatal("the go vet finding is missing")
	}
	// The cache stays on the node under the project after the attempt.
	if entries, err := os.ReadDir(filepath.Join(cache.root, cache.project)); err != nil || len(entries) < 2 {
		t.Fatalf("project cache %v %v", entries, err)
	}
}

// TC-565: without a project from the controller the tasks share one cache
// in the attempt scratch and the manifest records nothing (an older
// controller refuses the field); with the project but the cache switched
// off they record the attempt scope. The results are the same.
func TestGoBuildCacheAttemptScope(t *testing.T) {
	src := goBuildCacheModule(t)
	none := runWith(t, src, map[string]string{}, "", 1, false, runCache{})
	if c := buildCacheRecords(none); len(c) != 0 {
		t.Fatalf("records without a project: %v", c)
	}
	off := runWith(t, src, map[string]string{}, "", 1, false, runCache{project: "44444444-4444-4444-8444-444444444444"})
	got := buildCacheRecords(off)["go-vet"]
	if got == nil || got.Scope != analysis.BuildCacheAttempt || got.State != analysis.BuildCacheCold || got.BytesBefore != 0 {
		t.Fatalf("switched off: %+v", got)
	}
	if a, b := normalizedReport(t, none), normalizedReport(t, off); string(a) != string(b) {
		t.Fatalf("report differs\n%s", firstDifference(a, b))
	}
	sameEnvelopes(t, none, off)
}

// TC-573: the comparison of cold and warm caches on real tools (not run in CI):
// the source directory CODEYE_TEST_GOCACHE_SOURCE with the tools of
// CODEYE_TEST_SLOTS_TOOLS and the module cache CODEYE_TEST_SLOTS_GOMODCACHE
// is analysed CODEYE_TEST_SLOTS_REPEAT times (default 1) with empty caches
// per task (the behaviour before the shared cache), with one cache for the
// attempt (no project), and twice with the project cache (cold, then
// warm); then, after the edits of CODEYE_TEST_GOCACHE_CHANGE (a JSON list
// of [file, old, new]), with empty caches per task and with the warm
// project cache. Every report and envelope must equal the per-task run of
// the same source; walls are logged. CODEYE_TEST_SLOTS sets the analyzer
// slots (default 1).
func TestGoBuildCacheOnRealTools(t *testing.T) {
	src := os.Getenv("CODEYE_TEST_GOCACHE_SOURCE")
	if src == "" {
		t.Skip("set CODEYE_TEST_GOCACHE_SOURCE to a source directory")
	}
	tools := map[string]string{}
	if s := os.Getenv("CODEYE_TEST_SLOTS_TOOLS"); s != "" {
		if err := json.Unmarshal([]byte(s), &tools); err != nil {
			t.Fatal(err)
		}
	}
	slots := 1
	if n, err := strconv.Atoi(os.Getenv("CODEYE_TEST_SLOTS")); err == nil && n > 0 {
		slots = n
	}
	repeat := 1
	if n, err := strconv.Atoi(os.Getenv("CODEYE_TEST_SLOTS_REPEAT")); err == nil && n > 0 {
		repeat = n
	}
	modcache := os.Getenv("CODEYE_TEST_SLOTS_GOMODCACHE")
	var changes [][3]string
	if s := os.Getenv("CODEYE_TEST_GOCACHE_CHANGE"); s != "" {
		if err := json.Unmarshal([]byte(s), &changes); err != nil {
			t.Fatal(err)
		}
	}
	changed := t.TempDir()
	if err := os.CopyFS(changed, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		p := filepath.Join(changed, filepath.FromSlash(c[0]))
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), c[1]) {
			t.Fatalf("change anchor %s not found", c[0])
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(b), c[1], c[2], 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, want, got slotsRun) {
		t.Helper()
		if a, b := normalizedReport(t, want), normalizedReport(t, got); string(a) != string(b) {
			t.Errorf("%s: report differs from today's\n%s", name, firstDifference(a, b))
		}
		sameEnvelopes(t, want, got)
		t.Logf("%s wall %.1fs cache %v", name, got.wall.Seconds(), describeCaches(got))
		logSpans(t, got)
	}
	for i := range repeat {
		cache := runCache{root: filepath.Join(t.TempDir(), "go-build"), project: "55555555-5555-4555-8555-555555555555"}
		today := perTask(func() slotsRun { return runWith(t, src, tools, modcache, slots, false, runCache{}) })
		t.Logf("repetition %d today wall %.1fs", i+1, today.wall.Seconds())
		logTasks(t, today)
		logSpans(t, today)
		check("attempt cache", today, runWith(t, src, tools, modcache, slots, false, runCache{}))
		check("project cold", today, runWith(t, src, tools, modcache, slots, false, cache))
		check("project warm", today, runWith(t, src, tools, modcache, slots, false, cache))
		if len(changes) > 0 {
			todayChanged := perTask(func() slotsRun { return runWith(t, changed, tools, modcache, slots, false, runCache{}) })
			t.Logf("repetition %d today (changed source) wall %.1fs", i+1, todayChanged.wall.Seconds())
			if a, b := normalizedReport(t, today), normalizedReport(t, todayChanged); string(a) == string(b) {
				t.Errorf("the change did not change the report")
			}
			check("project warm, changed source", todayChanged, runWith(t, changed, tools, modcache, slots, false, cache))
		}
	}
}

// perTask runs run with empty caches per Go analyzer task.
func perTask(run func() slotsRun) slotsRun {
	perTaskGoBuildCaches = true
	defer func() { perTaskGoBuildCaches = false }()
	return run()
}

// TC-580: an attempt without a Go task (no Go module) neither creates nor
// marks the project cache, and records nothing.
func TestGoBuildCacheUntouchedWithoutAGoTask(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "README.md"), []byte("# notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := runCache{root: filepath.Join(t.TempDir(), "go-build"), project: "77777777-7777-4777-8777-777777777777"}
	r := runWith(t, src, map[string]string{}, "", 1, false, cache)
	if c := buildCacheRecords(r); len(c) != 0 {
		t.Fatalf("records %v", c)
	}
	if _, err := os.Stat(filepath.Join(cache.root, cache.project)); !os.IsNotExist(err) {
		t.Fatalf("project cache touched: %v", err)
	}
}

// TC-581: an attempt the agent refused the project cache (no room) shares
// a cache of its own, records the reason, and leaves the project cache
// alone.
func TestGoBuildCacheRefusedIsRecorded(t *testing.T) {
	src := goBuildCacheModule(t)
	cache := runCache{root: filepath.Join(t.TempDir(), "go-build"), project: "88888888-8888-4888-8888-888888888888", refused: analysis.BuildCacheAreaFull}
	r := runWith(t, src, map[string]string{}, "", 1, false, cache)
	got := buildCacheRecords(r)["go-vet"]
	if got == nil || got.Scope != analysis.BuildCacheAttempt || got.Reason != analysis.BuildCacheAreaFull || got.State != analysis.BuildCacheCold {
		t.Fatalf("record %+v", got)
	}
	if _, err := os.Stat(filepath.Join(cache.root, cache.project)); !os.IsNotExist(err) {
		t.Fatalf("project cache touched: %v", err)
	}
}

// TC-582: after a host crash a cache entry can keep its size with zeroed
// contents, which the go command accepts. A Go task that fails with the
// project cache marks it for discarding (recorded on the task), and the
// next attempt starts with an emptied cache (cold) and the result of an
// undamaged run.
func TestGoBuildCacheDiscardedAfterAFailedTask(t *testing.T) {
	src := goBuildCacheModule(t)
	cache := runCache{root: filepath.Join(t.TempDir(), "go-build"), project: "99999999-9999-4999-8999-999999999999"}
	first := runWith(t, src, map[string]string{}, "", 1, false, cache)
	zeroed := 0
	_ = filepath.WalkDir(filepath.Join(cache.root, cache.project), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, "-d") {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() > 0 {
			if os.WriteFile(p, make([]byte, info.Size()), 0o600) == nil {
				zeroed++
			}
		}
		return nil
	})
	if zeroed == 0 {
		t.Fatal("no cache output to damage")
	}
	damaged := runWith(t, src, map[string]string{}, "", 1, false, cache)
	logTasks(t, damaged)
	got := buildCacheRecords(damaged)["go-vet"]
	if got == nil || got.State != analysis.BuildCacheWarm || !got.Discarded {
		t.Fatalf("damaged run record %+v", got)
	}
	next := runWith(t, src, map[string]string{}, "", 1, false, cache)
	if got := buildCacheRecords(next)["go-vet"]; got == nil || got.Scope != analysis.BuildCacheProject || got.State != analysis.BuildCacheCold || got.Discarded {
		t.Fatalf("next run record %+v", got)
	}
	if a, b := normalizedReport(t, first), normalizedReport(t, next); string(a) != string(b) {
		t.Fatalf("report after the discard differs\n%s", firstDifference(a, b))
	}
	sameEnvelopes(t, first, next)
}

func describeCaches(r slotsRun) string {
	var parts []string
	for k, c := range buildCacheRecords(r) {
		parts = append(parts, k+"="+c.Scope+"/"+c.State+"/"+strconv.FormatInt(c.BytesBefore, 10))
	}
	return strings.Join(parts, " ")
}

package packtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// BrokenBuildCache gives job a shared Go build cache (A105) whose go and
// staticcheck directories are regular files, so the go command fails with
// an error that names the cache path. It returns the cache directory.
func BrokenBuildCache(t testing.TB, job *analysis.Job) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "node-state", "cache", "go-build", "project")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"go", "staticcheck"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("not a directory\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	job.GoBuildCache = &analysis.BuildCache{Dir: dir, Scope: analysis.BuildCacheProject, State: analysis.BuildCacheWarm, BytesBefore: 32}
	job.RecordBuildCache = true
	return dir
}

// AssertBuildCacheRedacted checks that the task stored the cache path of
// BrokenBuildCache nowhere (execution streams, artifacts) and that some
// stored stream still shows the redacted error.
func AssertBuildCacheRedacted(t testing.TB, res analysis.TaskResult, dir string) {
	t.Helper()
	forms := []string{dir, filepath.Dir(filepath.Dir(dir))}
	if r, err := filepath.EvalSymlinks(dir); err == nil && r != dir {
		forms = append(forms, r)
	}
	redacted := false
	check := func(what string, b []byte) {
		for _, f := range forms {
			if strings.Contains(string(b), f) {
				t.Fatalf("%s holds the build cache path: %s", what, b)
			}
		}
		if strings.Contains(string(b), "build cache at "+analysis.RedactedMarker) {
			redacted = true
		}
	}
	for _, e := range res.Executions {
		check(e.Name+" stdout", e.Result.Stdout.Data)
		check(e.Name+" stderr", e.Result.Stderr.Data)
	}
	for _, a := range res.Artifacts {
		b, err := os.ReadFile(a.Path)
		if err != nil {
			t.Fatal(err)
		}
		check(a.Role, b)
	}
	if !redacted {
		t.Fatal("no stored stream shows the redacted cache error: the go command did not name the cache")
	}
}

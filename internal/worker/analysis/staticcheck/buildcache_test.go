package staticcheck

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-570: Staticcheck's stored executions and artifacts never carry the
// node's build cache path. The Staticcheck stand-in asks the go command
// for export data, as Staticcheck's loader does, so the cache error comes
// from the real go command.
func TestBuildCachePathIsRedacted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Staticcheck stand-in is a shell script")
	}
	goExe := packtest.GoExecutable(t)
	goh, err := govet.New(govet.Config{GoExecutable: goExe})
	if err != nil {
		t.Fatal(err)
	}
	stand := filepath.Join(t.TempDir(), "staticcheck")
	script := "#!/bin/sh\nif [ \"$1\" = -version ]; then echo 'staticcheck 2026.2.2 (0.8.2)'; exit 0; fi\nexec '" + goExe + "' list -export -deps ./...\n"
	if err := os.WriteFile(stand, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := New(Config{Executable: stand, Go: goh})
	if err != nil {
		t.Fatal(err)
	}
	f := packtest.NewFixture(t, "", map[string]string{"go.mod": "module example.org/c\n\ngo 1.22\n", "c.go": "package c\n"}, domain.Scope{Kind: "full"})
	dir := packtest.BrokenBuildCache(t, &f.Job)
	res := packtest.RunTask(t, a, f.Job, Name, &executor.Executor{})
	if res.Status == domain.TaskSucceeded {
		t.Fatal("staticcheck succeeded without a usable build cache")
	}
	packtest.AssertBuildCacheRedacted(t, res, dir)
}

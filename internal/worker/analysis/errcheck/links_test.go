package errcheck

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// cleanCheck runs go for real and answers errcheck as a tool that found
// nothing, recording whether it was started.
type cleanCheck struct {
	real    executor.Runner
	exe     string
	started *bool
}

func (c cleanCheck) Run(ctx context.Context, spec executor.Spec) executor.Result {
	if spec.Executable != c.exe {
		return c.real.Run(ctx, spec)
	}
	code := 0
	res := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Containment: executor.ContainmentNone,
		Command: executor.CommandRecord{Executable: spec.Executable, Argv: append([]string{spec.Executable}, spec.Args...), Dir: analysis.RedactedMarker, EnvKeys: []string{}}}
	if len(spec.Args) == 1 && spec.Args[0] == "-version" {
		res.Stdout.Data = []byte("errcheck v1.30.0\n")
	} else {
		*c.started = true
	}
	res.Stdout.TotalBytes = int64(len(res.Stdout.Data))
	return res
}

// writeInstalledTree records the dependency task's install of node_modules
// for the fixture's attempt.
func writeInstalledTree(t *testing.T, job analysis.Job) {
	t.Helper()
	key := depdoc.TaskKey("javascript", "")
	want := jsts.Expect(job)
	want.TaskKey = key
	r := depdoc.Record{SchemaVersion: depdoc.SchemaVersion, Kind: depdoc.Kind, Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID, TaskKey: key,
		Module: depdoc.Module{ID: "javascript:.", Ecosystem: "javascript", Path: "."}, Manager: depdoc.Manager{Name: "npm"}, State: depdoc.StatePrepared, TaskStatus: "succeeded",
		Cache: depdoc.Cache{Kind: depdoc.CacheAttempt}, InstalledDirs: []string{"node_modules"}, DroppedInputs: []depdoc.Dropped{}, FailedItems: []depdoc.Failed{}, Limitations: []string{}}
	b, err := depdoc.Marshal(r, want)
	if err != nil {
		t.Fatal(err)
	}
	p := depdoc.Path(job.Scratch, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func linkCase(t *testing.T, record bool, links ...string) (analysis.TaskResult, bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	g, err := govet.New(govet.Config{GoExecutable: packtest.GoExecutable(t)})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "errcheck")
	if err := os.WriteFile(exe, []byte("not executed\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := New(exe, g)
	if err != nil {
		t.Fatal(err)
	}
	started := false
	runner := cleanCheck{real: &executor.Executor{}, exe: exe, started: &started}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	f := packtest.NewFixture(t, "", map[string]string{"go.mod": "module example.org/check\n\ngo 1.22\n", "clean.go": "package item\n\nfunc clean() error { return nil }\n"}, domain.Scope{Kind: "full"})
	packtest.WriteTree(t, f.Job.Snapshot.WorkspaceDir, map[string]string{"node_modules/pkg/package.json": "{}\n", "node_modules/pkg/real.js": "\n"})
	for _, l := range links {
		p := filepath.Join(f.Job.Snapshot.WorkspaceDir, filepath.FromSlash(l))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(os.TempDir(), p); err != nil {
			t.Fatal(err)
		}
	}
	if record {
		writeInstalledTree(t, f.Job)
	}
	return packtest.RunTask(t, a, f.Job, Name, runner), started
}

// TC-1200: the links of the node_modules tree this attempt installed (the
// package manager's own) do not stop errcheck; it runs on the Go packages.
func TestInstalledDependencyLinksDoNotRefuseTheCheck(t *testing.T) {
	r, started := linkCase(t, true, "node_modules/.bin/tool", "node_modules/linked-package")
	if r.Reason == anypack.ReasonWorkspaceLink || !started || r.Status != domain.TaskSucceeded {
		t.Fatalf("status %s/%s started %v limits %v", r.Status, r.Reason, started, r.Limitations)
	}
}

// TC-1201: a link in the repository's own tree, and a link inside a
// node_modules directory the dependency task did not install, are still
// refused before go list or errcheck starts.
func TestLinksOutsideInstalledTreesStillRefuseTheCheck(t *testing.T) {
	for name, c := range map[string]struct {
		record bool
		links  []string
	}{
		"own tree":                  {true, []string{"node_modules/linked-package", "internal/outside"}},
		"own tree, no install":      {false, []string{"internal/outside"}},
		"node_modules not recorded": {false, []string{"node_modules/linked-package"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, started := linkCase(t, c.record, c.links...)
			if r.Status != domain.TaskUnsupported || r.Reason != anypack.ReasonWorkspaceLink || started {
				t.Fatalf("status %s/%s started %v", r.Status, r.Reason, started)
			}
			if slices.Contains(r.Limitations, "") {
				t.Fatal("empty limitation")
			}
		})
	}
}

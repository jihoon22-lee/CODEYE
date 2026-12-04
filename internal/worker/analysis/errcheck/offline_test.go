package errcheck

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// fakeCheck runs go for real and answers errcheck itself the way errcheck
// v1.30.0 fails when a package's module is missing (captured on go1.27.4).
type fakeCheck struct {
	real executor.Runner
	exe  string
}

func (f fakeCheck) Run(ctx context.Context, spec executor.Spec) executor.Result {
	if spec.Executable != f.exe {
		return f.real.Run(ctx, spec)
	}
	code := 2
	res := executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Containment: executor.ContainmentNone,
		Command: executor.CommandRecord{Executable: spec.Executable, Argv: append([]string{spec.Executable}, spec.Args...), Dir: analysis.RedactedMarker, EnvKeys: []string{}},
		Stderr:  executor.Stream{Data: []byte("error: failed to check packages: errors while loading package example.test/dep: [main.go:3:8: could not import github.com/google/go-cmp/cmp (invalid package name: \"\")]\n")}}
	if len(spec.Args) == 1 && spec.Args[0] == "-version" {
		code = 0
		res.Stdout.Data, res.Stderr.Data = []byte("errcheck v1.30.0\n"), nil
	}
	res.Stdout.TotalBytes, res.Stderr.TotalBytes = int64(len(res.Stdout.Data)), int64(len(res.Stderr.Data))
	return res
}

// TC-731 for errcheck without the tool: its own error does not name the
// cause, so the go list it ran before decides. Recorded offline module
// facts and a disabled lookup end unsupported/go_modules_not_cached; without
// recorded facts the task stays failed/errcheck_packages_unavailable.
func TestModulesNotCachedFromTheGoList(t *testing.T) {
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
	runner := fakeCheck{real: &executor.Executor{}, exe: exe}
	if _, err := a.Probe(context.Background(), runner, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":  "module example.test/dep\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.6.0\n",
		"go.sum":  "github.com/google/go-cmp v0.6.0 h1:ofyhxvXcZhMsU5ulbFiLKl/XBFqE1GSq7atu8tAmTRI=\ngithub.com/google/go-cmp v0.6.0/go.mod h1:17dUlkBOakJ0+DkrSSNjCkIjxS6bF9zb3elmeNGIjoY=\n",
		"main.go": "package main\n\nimport \"github.com/google/go-cmp/cmp\"\n\nfunc main() { _ = cmp.Equal(1, 2) }\n",
	}
	for _, c := range []struct {
		name   string
		record bool
		status domain.TaskStatus
		reason string
	}{
		{"recorded facts", true, domain.TaskUnsupported, govet.ReasonModulesNotCached},
		{"no recorded facts", false, domain.TaskFailed, "errcheck_packages_unavailable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
			if c.record {
				facts, err := govet.AttemptModuleFacts(f.Job.Snapshot, domain.Scope{}, "")
				if err != nil || len(facts) != 1 {
					t.Fatalf("facts %+v %v", facts, err)
				}
				d, err := facts[0].Digest()
				if err != nil {
					t.Fatal(err)
				}
				f.Job.GoModuleFacts = map[string]string{".": d}
			}
			r := packtest.RunTask(t, a, f.Job, Name, runner)
			if r.Status != c.status || r.Reason != c.reason {
				t.Fatalf("status %s/%s, limits %v", r.Status, r.Reason, r.Limitations)
			}
		})
	}
}

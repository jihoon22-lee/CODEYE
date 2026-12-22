package pack

import (
	"context"
	"path"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// perModule plans one task per go.mod directory, like the Go analyzers.
type perModule struct{ fake }

func (p *perModule) Plan(_ context.Context, job analysis.Job) ([]Task, error) {
	var out []Task
	for _, e := range job.Snapshot.Manifest.Entries {
		if e.Kind == "file" && path.Base(e.Path) == "go.mod" {
			out = append(out, Task{Spec: analysis.TaskSpec{Key: p.d.Name + ".m" + string(rune('0'+len(out))), Required: p.d.Required, Stage: domain.StageStaticAnalysis}, Module: DirOf(e.Path)})
		}
	}
	return out, nil
}

// wrapper wraps a handler like the discovery and review handlers.
type wrapper struct{ analysis.Handler }

func (w wrapper) Unwrap() analysis.Handler { return w.Handler }

func planKeys(t *testing.T, c *Composite, j analysis.Job) []string {
	t.Helper()
	tasks, err := c.PlanTasks(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, task := range tasks {
		keys = append(keys, task.Spec.Key)
	}
	return keys
}

// TC-1720: a module whose every source file the repository settings exclude
// gets no analyzer task and no gap task, the keys of the other modules stay
// as they were (Run derives them again), and the secrets analyzer is
// planned as without the settings.
func TestExcludedModulesAreNotPlanned(t *testing.T) {
	j := jobFiles(t, map[string]string{
		"go.mod": "module x\n\ngo 1.22\n", "a.go": "package x\n",
		"legacy/go.mod": "module l\n\ngo 1.22\n", "legacy/l.go": "package l\n", "legacy/README.md": "x\n",
		"tools/go.mod": "module t\n\ngo 1.22\n", "tools/t.go": "package t\n", "tools/gen/g.go": "package gen\n",
		"legacy/app.ts": "export {}\n", "scripts/s.py": "print(1)\n",
	})
	vet := &perModule{fake{d: desc("go.vet", "go-vet", true)}}
	secrets := &fake{d: Descriptor{ID: "any.secrets", Name: "secrets", Ecosystem: "any", Tool: "secrets", Purpose: obsdoc.PurposeSecrets, ParseVersion: version}, keys: []string{"secrets"}}
	c, err := NewComposite(vet, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if got := planKeys(t, c, j); !slices.Equal(got, []string{"go-vet.m0", "go-vet.m1", "go-vet.m2", "secrets", "pack-gap.javascript", "pack-gap.python"}) {
		t.Fatalf("without settings %v", got)
	}
	settings := reposettings.Settings{Exclude: []string{"legacy/**", "tools/gen/**"}}
	j.RepositorySettings = reposettings.Build(settings, j.Scope)
	if got := planKeys(t, c, j); !slices.Equal(got, []string{"go-vet.m0", "go-vet.m2", "secrets", "pack-gap.python"}) {
		t.Fatalf("with settings %v", got)
	}
	// TC-1777: the modules left out are told with their language, a language
	// no analyzer covers as the project's root, and none without settings.
	any := &perModule{fake{d: Descriptor{ID: "any.structure", Name: "structure", Ecosystem: "any", Tool: "structure", ParseVersion: version}}}
	both, err := NewComposite(vet, &perModule{fake{d: desc("go.second", "second", false)}}, any, secrets)
	if err != nil {
		t.Fatal(err)
	}
	got, err := analysis.ExcludedModulesOf(context.Background(), wrapper{both}, j)
	if want := []reposettings.ExcludedModule{{Ecosystem: "go", Path: "legacy"}, {Ecosystem: "javascript", Path: "."}}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("excluded modules %v %v, want %v", got, err, want)
	}
	if got, err := analysis.ExcludedModulesOf(context.Background(), c, j.WithoutRepositorySettings()); err != nil || len(got) != 0 {
		t.Fatalf("excluded modules without settings %v %v", got, err)
	}
	if res := c.Run(context.Background(), j, analysis.TaskSpec{Key: "go-vet.m2"}, nil); res.Status != domain.TaskSucceeded || !slices.Equal(vet.ran, []string{"go-vet.m2"}) {
		t.Fatalf("run after a skipped module %+v %v", res, vet.ran)
	}

	m := j.Snapshot.Manifest
	for _, tc := range []struct {
		eco  string
		dirs []string
		want []string
	}{
		{"go", []string{".", "legacy", "tools"}, []string{"legacy"}},
		// Without its own module the excluded directory is part of the root.
		{"go", []string{"."}, nil},
		{"javascript", []string{"."}, []string{"."}},
		{"any", []string{".", "legacy"}, []string{"legacy"}},
		// A directory without source files is not an excluded module.
		{"go", []string{"scripts", "none"}, nil},
	} {
		if got := ExcludedModules(m, j.Scope, j.RepositorySettings, tc.eco, tc.dirs); !slices.Equal(got, tc.want) {
			t.Errorf("%s %v: %v, want %v", tc.eco, tc.dirs, got, tc.want)
		}
	}
	if got := ExcludedModules(m, j.Scope, nil, "go", []string{"legacy"}); got != nil {
		t.Errorf("no settings: %v", got)
	}
}

// TC-1721: an analyzer with an alternative plans nothing when the
// repository does not set its tool up and the node can run the alternative.
func TestAlternativeAnalyzerAlone(t *testing.T) {
	first := desc("go.first", "first", false)
	first.Alternative = "second"
	a, b := &fake{d: first, keys: []string{"first"}}, &fake{d: desc("go.second", "second", false), keys: []string{"second"}}
	both, err := NewComposite(a, b)
	if err != nil {
		t.Fatal(err)
	}
	standIn, err := NotConfigured(b.d, b.Plan, ReasonToolNotConfigured)
	if err != nil {
		t.Fatal(err)
	}
	alone, err := NewComposite(a, standIn)
	if err != nil {
		t.Fatal(err)
	}
	j := job(t)
	if got := planKeys(t, both, j); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("tool set up: %v", got)
	}
	j.ToolsNotSetUp = []string{"first"}
	if got := planKeys(t, both, j); !slices.Equal(got, []string{"second"}) {
		t.Fatalf("tool not set up: %v", got)
	}
	// Without the alternative on the node the analyzer still checks.
	if got := planKeys(t, alone, j); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("alternative missing: %v", got)
	}
}

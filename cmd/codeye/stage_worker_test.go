package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1710: the worker offers the analysis by stages: the platform's own
// tasks in the order of the thirteen stages, each stage's task after its
// tools, and no task of the AI review.
func TestWorkerPlansTheStages(t *testing.T) {
	hs, _, err := workerHandlers(context.Background(), &workerproto.Hello{ScratchRoot: t.TempDir(), AdvertiseWithoutBaseline: true}, &executor.Executor{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(hs, func(h analysis.Handler) bool { return h.Info().Capability == stages.Capability })
	if i < 0 {
		t.Fatal("no handler for the analysis by stages")
	}
	fx := packtest.NewFixture(t, "", map[string]string{"go.mod": "module x\n\ngo 1.22\n", "x_test.go": "package x\n", "package.json": `{"name":"x","scripts":{"test":"node --test"}}`}, domain.Scope{})
	fx.Job.Profile = domain.ProfileStages
	plan, err := hs[i].Plan(context.Background(), fx.Job)
	if err != nil {
		t.Fatal(err)
	}
	var stage []domain.Stage
	tests := false
	for _, task := range plan {
		if strings.HasPrefix(task.Key, "review.") {
			t.Errorf("planned %s", task.Key)
		}
		if strings.HasPrefix(task.Key, "stage.") {
			if task.Key != "stage."+string(task.Stage) || !task.Required {
				t.Errorf("stage task %+v", task)
			}
			stage = append(stage, task.Stage)
			continue
		}
		tests = tests || task.Stage == domain.StageTest
		if slices.Contains(stage, task.Stage) {
			t.Errorf("%s comes after its stage %s", task.Key, task.Stage)
		}
	}
	if !slices.Equal(stage, domain.TaskStages) {
		t.Errorf("stages %v", stage)
	}
	if !tests {
		t.Error("the project's tests are not planned")
	}
}

// TC-1777: every handler of a worker says which modules the repository
// settings leave out of its plan, however many handlers wrap the analyzers.
func TestWorkerTellsTheExcludedModules(t *testing.T) {
	hs, _, err := workerHandlers(context.Background(), &workerproto.Hello{ScratchRoot: t.TempDir(), AdvertiseWithoutBaseline: true}, &executor.Executor{})
	if err != nil {
		t.Fatal(err)
	}
	fx := packtest.NewFixture(t, "", map[string]string{"go.mod": "module x\n\ngo 1.22\n", "x.go": "package x\n", "old/go.mod": "module old\n\ngo 1.22\n", "old/y.go": "package old\n", "old/z.rs": "fn main() {}\n"}, domain.Scope{})
	fx.Job.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"old/"}}, fx.Job.Scope)
	want, told := []reposettings.ExcludedModule{{Ecosystem: "go", Path: "old"}, {Ecosystem: "rust", Path: "."}}, 0
	for _, h := range hs {
		capability := h.Info().Capability
		if !slices.Contains([]string{stages.Capability, testexec.Capability, pack.Capability}, capability) {
			continue
		}
		told++
		if got, err := analysis.ExcludedModulesOf(t.Context(), h, fx.Job); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v, want %v", capability, got, err, want)
		}
	}
	if told != 3 {
		t.Errorf("%d handlers that plan the analyzers", told)
	}
}

// TC-1712: whether the attempt's model can use the platform's tools is known
// from its configuration and the release of its OpenCode, whatever review
// path is set.
func TestAttemptModelSaysWhetherItUsesTools(t *testing.T) {
	dir := t.TempDir()
	saved := readOpenCodeVersions
	t.Cleanup(func() { readOpenCodeVersions = saved })
	version := "2.6.3"
	readOpenCodeVersions = func(_ context.Context, paths []string) []instance.FoundOpenCode {
		return []instance.FoundOpenCode{{Path: paths[0], Version: version}}
	}
	key := filepath.Join(dir, "key.json")
	if err := os.WriteFile(key, []byte(`{"schema_version":"0.1","provider":"openai","api_key":"`+"fake-key-"+"0123456789"+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &workerproto.Hello{ModelExecutable: filepath.Join(dir, "opencode"), ModelName: "openai/gpt-x", ModelCredentialFile: key, ModelReviewPath: opencode.ReviewPathExcerpt}
	one := filepath.Join(dir, "one")
	if err := os.Mkdir(one, 0o700); err != nil {
		t.Fatal(err)
	}
	caller := &instanceModelCaller{static: workerModel(h)}
	caller.prepareAttempt(one)
	if reason, rule := caller.ToolSessions(one); reason != "" {
		t.Errorf("ready model: %s (%s)", reason, rule)
	}
	s, err := caller.OpenStageSession(&executor.Executor{}, one, strings.Repeat("0", 64), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if reason, _ := caller.ToolSessions(filepath.Join(dir, "unprepared")); reason != opencode.ReasonNotConfigured {
		t.Errorf("an attempt it did not prepare: %q", reason)
	}
	version = "1.15.0"
	older := &instanceModelCaller{static: workerModel(h)}
	older.prepareAttempt(one)
	if reason, _ := older.ToolSessions(one); reason != opencode.ReasonToolsUnsupported {
		t.Errorf("OpenCode 1.x: %q", reason)
	}
	none := &instanceModelCaller{}
	none.prepareAttempt(one)
	if reason, _ := none.ToolSessions(one); reason != opencode.ReasonNotConfigured {
		t.Errorf("no model: %q", reason)
	}
	broken := &instanceModelCaller{settings: localModelSettings(filepath.Join(dir, "missing.json"), dir, instance.ModelEnv{})}
	broken.prepareAttempt(one)
	if reason, _ := broken.ToolSessions(one); reason != opencode.ReasonConfigurationUnusable {
		t.Errorf("unreadable settings: %q", reason)
	}
}

// The node's settings reach a stage's space: the operator's own toolchains
// first, the package sources of the dependency tasks, and the service's
// places out of sight.
func TestNodeSettingsOfASpace(t *testing.T) {
	h := &workerproto.Hello{GoExecutable: "/opt/go/bin/go", AnalyzerTools: map[string]string{"node": "/opt/node/bin/node", "ruff": "/opt/ruff"}, ToolPath: "relative",
		TestPackageManagers: map[string]string{"npm": "/opt/test/npm"}, Offline: true, DataRoot: "/state/data", ModelCredentialFile: "/state/key.json",
		ModelSettings: &workerproto.ModelSettings{InstancePath: "/etc/codeye.json", StateDir: "/state"},
		Dependencies: &workerproto.Dependencies{CacheRoot: "/state/cache", GoProxy: "https://proxy.example.com", NpmRegistry: "https://npm.example.com",
			PackageManagers: map[string]string{"npm": "/opt/node/npm", "uv": "/opt/uv"}}}
	if got := spaceTools(h); !slices.Equal(got, []string{"/opt/go/bin/go", "/opt/node/bin/node", "/opt/test/npm", "/opt/uv"}) {
		t.Errorf("tools %v", got)
	}
	if r := spaceRegistries(h); !r.Offline || r.GoProxy != "https://proxy.example.com" || r.NpmRegistry != "https://npm.example.com" {
		t.Errorf("registries %+v", r)
	}
	hidden := hiddenPaths(h)
	for _, p := range []string{"/state/data", "/state/key.json", "/etc/codeye.json", "/state", "/state/cache"} {
		if !slices.Contains(hidden, p) {
			t.Errorf("%s is not hidden: %v", p, hidden)
		}
	}
	if slices.Contains(hidden, "") {
		t.Errorf("hidden %q", hidden)
	}

	release := t.TempDir()
	old := instanceExecutable
	t.Cleanup(func() { instanceExecutable = old })
	instanceExecutable = func() (string, error) { return filepath.Join(release, "codeye"), nil }
	if got := packPostgres(); got != "" {
		t.Errorf("a pack without PostgreSQL: %q", got)
	}
	bin := filepath.Join(release, "postgres", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "initdb"), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := packPostgres(); got != filepath.Join(release, "postgres") {
		t.Errorf("the pack's PostgreSQL: %q", got)
	}
}

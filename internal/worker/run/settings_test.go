//go:build linux

package run

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// settingsHandler records the job the analyzers get.
type settingsHandler struct {
	mu  sync.Mutex
	job analysis.Job
}

func (*settingsHandler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:deep-review"}
}
func (h *settingsHandler) Plan(_ context.Context, j analysis.Job) ([]analysis.TaskSpec, error) {
	h.mu.Lock()
	h.job = j
	h.mu.Unlock()
	return []analysis.TaskSpec{{Key: "t.one", Required: true}}, nil
}

// ExcludedModules tells the module the settings of the test leave out.
func (*settingsHandler) ExcludedModules(_ context.Context, j analysis.Job) ([]reposettings.ExcludedModule, error) {
	if !j.RepositorySettings.Excludes("services/api/gen/g.go") {
		return nil, errors.New("not the job that was planned")
	}
	return []reposettings.ExcludedModule{{Ecosystem: "go", Path: "services/api/gen"}}, nil
}

func (*settingsHandler) Run(context.Context, analysis.Job, analysis.TaskSpec, executor.Runner) analysis.TaskResult {
	return analysis.TaskResult{Status: domain.TaskSucceeded}
}

// TC-777: through the worker, a local project's .codeye.yml narrows the
// analyzers' scope to its include, its record (digest, entries, refused
// entries, excluded count) goes into the result manifest, and the project's
// switch leaves the job as it was with the record saying so. A controller
// that does not announce it reads the record (an older release) gets the
// job and the result manifest of a run before the settings file existed.
// TC-1777: the modules the plan leaves out for the settings are in the
// record of a controller that reads them, and in no other.
func TestRepositorySettingsThroughTheWorker(t *testing.T) {
	for _, tc := range []struct{ ignore, controller, modules bool }{{false, true, true}, {false, true, false}, {true, true, true}, {false, false, false}} {
		ignore := tc.ignore
		e := newEnv(t)
		for name, body := range map[string]string{
			"services/api/a.go":     "package api\n",
			"services/api/gen/g.go": "package gen\n",
			"tools/t.go":            "package tools\n",
			reposettings.FileName:   "version: \"1\"\ninclude:\n  - services/api\nexclude:\n  - \"**/gen/\"\ndisable_rules:\n  go.vet:\n    - printf\nmodel: other\n",
		} {
			p := filepath.Join(e.src, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h := &settingsHandler{}
		fa, in, done, _ := startWorker(t, h)
		fa.hello(e)
		job := localJob(e)
		job.IgnoreRepositorySettings, job.RepositorySettings, job.ExcludedModules = ignore, tc.controller, tc.modules
		if err := fa.conn.Send(job); err != nil {
			t.Fatal(err)
		}
		c := waitComplete(t, fa)
		if c.ResultManifestClientArtifact == nil {
			t.Fatalf("complete %+v", c)
		}
		fa.mu.Lock()
		var m analysis.ResultManifest
		raw := fa.artifacts[*c.ResultManifestClientArtifact]
		err := json.Unmarshal(raw, &m)
		fa.mu.Unlock()
		in.Close()
		<-done
		if !tc.controller {
			h.mu.Lock()
			j := h.job
			h.mu.Unlock()
			if err != nil || m.RepositorySettings != nil || strings.Contains(string(raw), "repository_settings") || j.RepositorySettings != nil || j.Scope.Kind != "full" {
				t.Fatalf("older controller: manifest %s, job scope %+v", raw, j.Scope)
			}
			continue
		}
		if err != nil || m.RepositorySettings == nil {
			t.Fatalf("manifest %+v %v", m, err)
		}
		rec := *m.RepositorySettings
		h.mu.Lock()
		j := h.job
		h.mu.Unlock()
		if told := tc.modules && !ignore; told != slices.Equal(rec.ExcludedModules, []reposettings.ExcludedModule{{Ecosystem: "go", Path: "services/api/gen"}}) ||
			strings.Contains(string(raw), "excluded_modules") != told {
			t.Fatalf("%+v: excluded modules %s", tc, raw)
		}
		if ignore {
			if rec.State != reposettings.StateIgnored || rec.SHA256 == "" || j.RepositorySettings != nil || j.Scope.Kind != "full" {
				t.Fatalf("ignored: record %+v, job scope %+v", rec, j.Scope)
			}
			continue
		}
		if rec.State != reposettings.StateApplied || rec.SHA256 == "" || rec.ExcludedFiles != 3 || len(rec.Rejected) != 1 || rec.Rejected[0].Reason != reposettings.ReasonUnknownKey || rec.Rejected[0].Value != "model" {
			t.Fatalf("record %+v", rec)
		}
		if j.RepositorySettings == nil || j.Scope.Kind != "paths" || !slices.Contains(j.Scope.Paths, "services/api") || slices.Contains(j.Scope.Paths, "tools") {
			t.Fatalf("analyzer scope %+v", j.Scope)
		}
		if !j.RepositorySettings.RuleDisabled("go.vet", "printf") || !j.RepositorySettings.Excludes("services/api/gen/g.go") || j.RepositorySettings.Excludes("services/api/a.go") {
			t.Fatal("the job's settings do not match the file")
		}
		if sec := j.WithoutRepositorySettings(); sec.Scope.Kind != "full" || sec.RepositorySettings != nil {
			t.Fatalf("the secrets job is narrowed: %+v", sec.Scope)
		}
	}
}

// TC-760: the example the guide teaches parses with this build's analyzer
// catalog without a refused entry.
func TestTheGuideExampleParsesWithTheCatalog(t *testing.T) {
	guide, err := os.ReadFile("../../../docs/GUIDE.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(guide), "### 저장소 설정 파일(.codeye.yml)")
	_, block, ok2 := strings.Cut(section, "```yaml\n")
	example, _, ok3 := strings.Cut(block, "```")
	if !ok || !ok2 || !ok3 {
		t.Fatal("the guide has no settings example")
	}
	s, reason := reposettings.Parse([]byte(example), analyzerCatalog())
	if reason != "" || len(s.Rejected) != 0 || len(s.Exclude) == 0 || len(s.Include) == 0 || len(s.DisableRules) == 0 {
		t.Fatalf("guide example: reason %q settings %+v", reason, s)
	}
}

// TC-1485: through the worker, a controller that announces the record
// (tool_settings) gets it in the result manifest, and one that also
// announces the options (tool_options) gets the options edition and a job
// that asks analyzers for the extra_option fact, with mypy's typed pass
// when the repository's mypy configuration leaves untyped definitions
// unchecked. An earlier controller gets the earlier record or none.
func TestToolOptionsThroughTheWorker(t *testing.T) {
	for _, tc := range []struct{ settings, options bool }{{true, true}, {true, false}, {false, false}} {
		e := newEnv(t)
		for name, body := range map[string]string{
			"app/a.py":             "x = 1\n",
			"pyproject.toml":       "[tool.mypy]\ndisable_error_code = [\"var-annotated\"]\n",
			"web/eslint.config.js": "export default [...tseslint.configs.recommendedTypeChecked]\n",
		} {
			p := filepath.Join(e.src, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h := &settingsHandler{}
		fa, in, done, _ := startWorker(t, h)
		fa.hello(e)
		job := localJob(e)
		job.ToolSettings, job.ToolOptions = tc.settings, tc.options
		if err := fa.conn.Send(job); err != nil {
			t.Fatal(err)
		}
		c := waitComplete(t, fa)
		if c.ResultManifestClientArtifact == nil {
			t.Fatalf("complete %+v", c)
		}
		fa.mu.Lock()
		var m analysis.ResultManifest
		raw := fa.artifacts[*c.ResultManifestClientArtifact]
		err := json.Unmarshal(raw, &m)
		fa.mu.Unlock()
		in.Close()
		<-done
		h.mu.Lock()
		j := h.job
		h.mu.Unlock()
		if err != nil || (m.ToolSettings != nil) != tc.settings || j.ToolOptions != tc.options || j.MypyTypedPass != tc.options {
			t.Fatalf("%+v: manifest %s, job %v %v", tc, raw, j.ToolOptions, j.MypyTypedPass)
		}
		if len(j.ToolsNotSetUp) != 0 {
			t.Fatalf("%+v: tools not set up %v", tc, j.ToolsNotSetUp)
		}
		if !tc.settings {
			continue
		}
		rec := *m.ToolSettings
		wantEdition := 0
		if tc.options {
			wantEdition = toolsettings.OptionsEdition
		}
		if rec.Edition != wantEdition || rec.Validate() != nil || strings.Contains(string(raw), `"options"`) != tc.options {
			t.Fatalf("%+v: record %s", tc, raw)
		}
	}
}

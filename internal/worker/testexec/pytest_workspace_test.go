package testexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func workspaceFixture() map[string]string {
	return map[string]string{
		"pyproject.toml": `[tool.uv.workspace]
members = ["apps/store", "jobs"]
[tool.pytest.ini_options]
addopts = "--strict-markers --import-mode=importlib -m 'not integration'"
testpaths = ["apps/store/tests", "jobs/tests", "checks", "tools/tests"]
`,
		"uv.lock": `version = 1
[[package]]
name="store"
source={editable="apps/store"}
[[package]]
name="jobs"
source={editable="jobs"}
`,
		"apps/store/pyproject.toml":        "[project]\nname='store'\n",
		"jobs/pyproject.toml":              "[project]\nname='jobs'\n",
		"apps/store/src/store/__init__.py": "price = 5\n",
		"jobs/src/jobs/__init__.py":        "count = 3\n",
		"checks/test_cli.py":               "def test_cli(): pass\n",
		"tools/tests/test_jobs.py":         "def test_empty(): pass\n",
		"apps/store/tests/test_cart.py": `import os, sys, store, jobs
from pathlib import Path
def test_value():
    assert Path(sys.prefix).parent == Path.cwd()
    assert Path(sys.prefix) == Path(os.environ['VIRTUAL_ENV'])
    assert store.price * jobs.count == 15
`,
		"jobs/tests/test_cart.py": `import store, jobs
def test_total():
    assert store.price * jobs.count == 16
`,
	}
}

func workspaceJob(t *testing.T, files map[string]string) (analysis.Job, []testPlan) {
	t.Helper()
	job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
	rev := domain.NewAnalysisRevision(strings.Repeat("a", 64))
	job.Revision = &rev
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowDependencyFetch, job.AllowRepositoryCode = true, true
	plans, err := pythonPlans(job, govet.IncludedFiles(job.Snapshot.Manifest))
	if err != nil {
		t.Fatal(err)
	}
	return job, plans
}

func TestWorkspacePytestNeedsCompleteUnambiguousCollection(t *testing.T) {
	for _, mode := range []string{"workspace", "duplicate-member", "different-lock", "extra-lock", "no-config", "alternate", "nested-lock", "other-uv", "overlap", "glob", "options", "missing-tests", "ignored-tests", "missing-source", "named-src", "bad-path", "changed-snapshot", "changed-copy", "unittest", "omitted"} {
		t.Run(mode, func(t *testing.T) {
			files := workspaceFixture()
			edit := func(old, v string) { files["pyproject.toml"] = strings.ReplaceAll(files["pyproject.toml"], old, v) }
			switch mode {
			case "duplicate-member":
				edit(`"apps/store", "jobs"`, `"apps/store", "apps/store"`)
			case "different-lock":
				files["uv.lock"] = strings.ReplaceAll(files["uv.lock"], `"jobs"`, `"another"`)
			case "extra-lock":
				files["uv.lock"] += "[[package]]\nsource={editable='third'}\n"
			case "no-config":
				delete(files, "pyproject.toml")
			case "alternate":
				files["jobs/pytest.ini"] = "[pytest]\n"
			case "nested-lock":
				files["jobs/uv.lock"] = files["uv.lock"]
			case "other-uv":
				files["jobs/pyproject.toml"] += "[tool.uv]\npackage=true\n"
			case "overlap":
				edit(`"tools/tests"`, `"tools/tests", "tools"`)
			case "glob":
				edit(`"apps/store"`, `"apps/*"`)
			case "options":
				edit("--strict-markers", "-q checks/test_cli.py")
			case "missing-tests":
				edit(`"checks", `, "")
			case "ignored-tests":
				files["jobs/test_root.py"] = "def test_other(): pass\n"
			case "missing-source":
				delete(files, "jobs/src/jobs/__init__.py")
			case "named-src":
				files["jobs/src/__init__.py"] = ""
			case "bad-path":
				edit(`"checks"`, `"../elsewhere"`)
			case "unittest":
				files["jobs/tests/test_cart.py"] = "import unittest\n"
			}
			job, plans := workspaceJob(t, files)
			entries := govet.IncludedFiles(job.Snapshot.Manifest)
			if mode == "changed-snapshot" {
				e := entries["uv.lock"]
				e.SHA256 = strings.Repeat("b", 64)
				entries[e.Path] = e
			}
			if mode == "changed-copy" {
				if err := os.WriteFile(filepath.Join(job.Snapshot.WorkspaceDir, "pyproject.toml"), []byte("[project]"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "omitted" {
				plans = append(plans, testPlan{omittedModules: []string{"third"}})
			}
			site := t.TempDir()
			if mode != "workspace" {
				if w := sharedPytest(job, entries, plans, ".", site); w != nil {
					t.Fatalf("ambiguous workspace: %+v", w)
				}
				return
			}
			want := map[string][]string{".": {"checks", "tools/tests"}, "jobs": {"jobs/tests"}, "apps/store": {"apps/store/tests"}}
			if len(plans) != len(want) {
				t.Fatal("unexpected test modules")
			}
			for _, p := range plans {
				w := sharedPytest(job, entries, plans, p.dir, site)
				if w == nil || !slices.Equal(w.targets, want[p.dir]) || !slices.Equal(w.imports, []string{filepath.Join(job.Snapshot.WorkspaceDir, "apps", "store", "src"), filepath.Join(job.Snapshot.WorkspaceDir, "jobs", "src"), site}) {
					t.Fatalf("unexpected %s collection: %+v", p.dir, w)
				}
			}
		})
	}
}

func TestWorkspacePytestNeedsTheCurrentRootLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a native test sandbox")
	}
	files := workspaceFixture()
	job, plans := workspaceJob(t, files)
	site := filepath.Join(depdoc.AttemptTree(job.Scratch, "deps.python"), python.SitePackagesRel("3.12"))
	packtest.WriteTree(t, site, map[string]string{"pytest/__main__.py": ""})
	h := &Handler{tools: Config{Python: "python3", DependencyCacheRoot: t.TempDir()}}
	r := depdoc.Record{SchemaVersion: depdoc.SchemaVersion, Kind: depdoc.Kind, Snapshot: job.Snapshot.Digest, RunID: job.RunID, AttemptID: job.AttemptID,
		TaskKey: "deps.python", Module: depdoc.Module{ID: "python:.", Ecosystem: "python", Path: "."}, Manager: depdoc.Manager{Name: "uv"},
		Pinned: true, Lockfile: &depdoc.Lockfile{Path: "uv.lock", SHA256: domain.Digest([]byte(files["uv.lock"]))},
		State: depdoc.StatePrepared, TaskStatus: string(domain.TaskSucceeded), Counts: depdoc.Counts{Prepared: 1}, Cache: depdoc.Cache{Kind: depdoc.CacheAttempt},
		DroppedInputs: []depdoc.Dropped{}, FailedItems: []depdoc.Failed{}, Limitations: []string{}}
	for _, mode := range []string{"missing", "current", "unlocked", "other-manager", "partial", "legacy", "limited", "declined", "other-attempt", "no-pytest"} {
		t.Run(mode, func(t *testing.T) {
			check, record := job, r
			switch mode {
			case "unlocked":
				record.Pinned = false
			case "other-manager":
				record.Manager.Name = "pip"
			case "partial":
				reason := "no_binary_distribution"
				record.State, record.TaskStatus, record.Reason = depdoc.StatePartial, string(domain.TaskFailed), &reason
			case "legacy":
				check.Revision = nil
			case "limited":
				check.Scope = domain.Scope{Kind: "paths", Paths: []string{"jobs"}}
			case "declined":
				check.AllowDependencyFetch = false
			case "other-attempt":
				check.AttemptID = domain.NewID()
			case "no-pytest":
				if err := os.Remove(filepath.Join(site, "pytest", "__main__.py")); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "missing" {
				want := dependencyExpect(job)
				want.TaskKey = record.TaskKey
				b, err := depdoc.Marshal(record, want)
				if err != nil {
					t.Fatal(err)
				}
				p := depdoc.Path(job.Scratch, record.TaskKey)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			w := h.pytestWorkspace(check, plans, "jobs")
			if (w != nil) != (mode == "current") {
				t.Fatalf("unexpected package selection: %+v", w)
			}
		})
	}
}

func TestWorkspacePytestSeparateRunsWithSharedSources(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses the Linux test sandbox")
	}
	py := availableTool(t, "python3")
	out, err := exec.CommandContext(t.Context(), py, "-I", "-c", "import pytest, pathlib; print(pathlib.Path(pytest.__file__).parent.parent)").Output()
	if err != nil {
		t.Skip("pytest unavailable")
	}
	job, plans := workspaceJob(t, workspaceFixture())
	h := New(nil, Config{Python: py})
	for _, p := range plans {
		p.workspacePytest = sharedPytest(job, govet.IncludedFiles(job.Snapshot.Manifest), plans, p.dir, strings.TrimSpace(string(out)))
		if p.workspacePytest == nil {
			t.Fatal("expected workspace")
		}
		r := h.run(t.Context(), job, p, &executor.Executor{})
		if r.Status == domain.TaskUnsupported && r.Reason == isolationUnavailable {
			t.Skip("isolation unavailable")
		}
		if paths, _ := filepath.Glob(filepath.Join(job.Snapshot.WorkspaceDir, ".codeye-venv-*")); len(paths) > 0 {
			t.Fatal("temporary interpreter left in workspace")
		}
		expected := resultdoc.Counts{Passed: len(p.workspacePytest.targets)}
		status := domain.TaskSucceeded
		if p.dir == "jobs" {
			expected = resultdoc.Counts{Failed: 1}
			status = domain.TaskFailed
		}
		if r.Status != status || len(r.Executions) != 4 || r.Executions[2].Name != "test.python-venv" {
			t.Fatalf("unexpected %s outcome: %s %s", p.dir, r.Status, r.Reason)
		}
		var got resultdoc.Document
		for _, a := range r.Artifacts {
			if a.MediaType != resultdoc.MediaType {
				continue
			}
			raw, e := os.ReadFile(a.Path)
			if e != nil {
				t.Fatal(e)
			}
			last := r.Executions[len(r.Executions)-1].Result
			got, e = resultdoc.Decode(raw, resultdoc.Expect{RunID: job.RunID, AttemptID: job.AttemptID, Snapshot: job.Snapshot.Digest, TaskKey: p.spec.Key, StdoutSHA256: domain.Digest(last.Stdout.Data), StderrSHA256: domain.Digest(last.Stderr.Data)})
			if e != nil {
				t.Fatal(e)
			}
		}
		if got.Counts != expected || len(got.Cases) != expected.Total() {
			t.Fatalf("%s: %+v", p.dir, got.Counts)
		}
		if p.dir != "." && got.Cases[0].Path != p.dir+"/tests/test_cart.py" {
			t.Errorf("wrong root relative location: %+v", got.Cases)
		}
	}
}

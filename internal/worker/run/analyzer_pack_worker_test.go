//go:build linux

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/progress"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

type packRun struct {
	manifest analysis.ResultManifest
	source   source.Manifest
	envs     []envdoc.Document
	docs     map[string]obsdoc.Document // generic envelopes by task key
	complete *workerproto.Complete
	// stages are the task_created stages by key; report is built from the
	// uploaded artifacts with the default registry.
	stages map[string]domain.Stage
	report report.Report
	// uploads are every artifact body and protocol message the fake agent
	// received, and scratch the worker scratch root (secret leak checks).
	uploads [][]byte
	scratch string
	// blobs are the bytes of every uploaded artifact (canary leak checks).
	blobs [][]byte
}

// runPack runs the production deep-review composition (discovery → the
// analyzer composite → review roles) through the real worker on a small
// Go module with a go vet and a staticcheck finding.
func runPack(t *testing.T, tools map[string]string) packRun {
	return runPackFiles(t, map[string]string{
		"main.go":    "package main\n",
		"go.mod":     "module example.test/e2e\n\ngo 1.22\n",
		"lib/lib.go": "package lib\n\nimport (\n\t\"fmt\"\n\t\"regexp\"\n)\n\nfunc Re() *regexp.Regexp { return regexp.MustCompile(\"[\") }\n\nfunc P() { fmt.Printf(\"%d\", \"x\") }\n",
	}, tools)
}

// runPackFiles is runPack on a snapshot of exactly files.
func runPackFiles(t *testing.T, files map[string]string, tools map[string]string) packRun {
	t.Helper()
	return runPackCatalog(t, files, tools, nil)
}

// goOnlyCatalog keeps the Go members (go vet, staticcheck) of the production
// composite: a synthetic catalog in which every other language ecosystem has
// no pack, whatever packs this build has.
func goOnlyCatalog(t *testing.T, c *pack.Composite) *pack.Composite {
	t.Helper()
	var members []pack.Analyzer
	for _, d := range c.Descriptors() {
		if d.Ecosystem != "go" {
			continue
		}
		m, ok := c.Owner(d.Name)
		if !ok {
			t.Fatalf("no member owns %s", d.Name)
		}
		members = append(members, m)
	}
	g, err := pack.NewComposite(members...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// goAndAnyCatalog is goOnlyCatalog plus the any-ecosystem members.
func goAndAnyCatalog(t *testing.T, c *pack.Composite) *pack.Composite {
	t.Helper()
	var members []pack.Analyzer
	for _, d := range c.Descriptors() {
		if d.Ecosystem != "go" && d.Ecosystem != "any" {
			continue
		}
		m, ok := c.Owner(d.Name)
		if !ok {
			t.Fatalf("no member owns %s", d.Name)
		}
		members = append(members, m)
	}
	g, err := pack.NewComposite(members...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// runPackCatalog is runPackFiles with the production composite replaced by
// catalog(composite) when catalog is not nil.
func runPackCatalog(t *testing.T, files map[string]string, tools map[string]string, catalog func(*testing.T, *pack.Composite) *pack.Composite) packRun {
	t.Helper()
	return runPackInputs(t, files, tools, catalog, nil)
}

// runPackInputs is runPackCatalog on a worker that reports its analysis
// inputs with the node facts env and is told to analyse (nil env: the
// worker reports none).
func runPackInputs(t *testing.T, files map[string]string, tools map[string]string, catalog func(*testing.T, *pack.Composite) *pack.Composite, env func(string) (json.RawMessage, error)) packRun {
	t.Helper()
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goExe); err != nil {
		t.Skip("go toolchain not found at GOROOT/bin")
	}
	e := newEnv(t)
	if err := os.Remove(filepath.Join(e.src, "main.go")); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(e.src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := builtin.Config{GoExecutable: goExe, Tools: tools, ProbeDir: t.TempDir()}
	c, _, err := builtin.Composite(context.Background(), cfg, &executor.Executor{})
	if err != nil {
		t.Fatal(err)
	}
	if catalog != nil {
		c = catalog(t, c)
	}
	h, err := discovery.Wrap(review.Handler{Static: c}, discovery.Config{Observer: discovery.ProbeObserver{GoExecutable: goExe, Analyzers: builtin.Probes(cfg)}})
	if err != nil {
		t.Fatal(err)
	}
	fa, in, done, _ := startWorkerWith(t, h, env)
	if env != nil {
		fa.inputs = nodeproto.InputsAnalyse
	}
	defer func() {
		in.Close()
		if code := <-done; code != 0 {
			t.Errorf("worker exit %d", code)
		}
	}()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-fa.started:
			case <-stop:
				return
			}
		}
	}()
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	var out packRun
	select {
	case out.complete = <-fa.complete:
	case <-time.After(120 * time.Second):
		t.Fatalf("no complete; messages %v", fa.kinds())
	}
	if out.complete.ResultManifestClientArtifact == nil || out.complete.CleanupState != "confirmed" {
		t.Fatalf("completion: %+v", out.complete)
	}
	fa.mu.Lock()
	defer fa.mu.Unlock()
	for _, b := range fa.artifacts {
		out.blobs = append(out.blobs, b)
	}
	if err := json.Unmarshal(fa.artifacts[*out.complete.ResultManifestClientArtifact], &out.manifest); err != nil {
		t.Fatal(err)
	}
	out.scratch = e.scratch
	for _, body := range fa.artifacts {
		out.uploads = append(out.uploads, body)
	}
	for _, m := range fa.msgs {
		if b, err := json.Marshal(m); err == nil {
			out.uploads = append(out.uploads, b)
		}
	}
	out.stages = map[string]domain.Stage{}
	for _, m := range fa.msgs {
		if v, ok := m.(*workerproto.Event); ok && v.Kind == nodeproto.EventTaskCreated {
			var p struct {
				Key   string       `json:"key"`
				Stage domain.Stage `json:"stage"`
			}
			if err := json.Unmarshal(v.Payload, &p); err != nil {
				t.Fatal(err)
			}
			out.stages[p.Key] = p.Stage
		}
	}
	if out.report, err = report.Build(reportInput(t, fa, out.manifest, *out.complete.ResultManifestClientArtifact), report.DefaultRegistry()); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(out.report); err != nil {
		t.Fatal(err)
	}
	for id, body := range fa.artifacts {
		if fa.roles[id] == "source_manifest" {
			if out.source, err = source.DecodeManifest(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	index := map[string]string{}
	for _, en := range out.source.Entries {
		if en.Kind == "file" && en.ExcludedReason == "" {
			index[en.Path] = en.SHA256
		}
	}
	lookup := func(p string) (string, bool) { s, ok := index[p]; return s, ok }
	out.docs = map[string]obsdoc.Document{}
	for _, task := range out.manifest.Tasks {
		for _, a := range task.Artifacts {
			body := fa.artifacts[clientID(fa, a.ArtifactID)]
			switch {
			case a.Role == analysis.RoleObservations && !slices.Contains([]string{"go-vet", "go-vet.m01"}, task.Key):
				d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: task.Key, Snapshot: out.manifest.Snapshot.ManifestDigest, Lookup: lookup})
				if err != nil {
					t.Fatalf("%s envelope: %v", task.Key, err)
				}
				out.docs[task.Key] = d
			case a.MediaType == envdoc.MediaType:
				var d envdoc.Document
				if json.Unmarshal(body, &d) == nil {
					out.envs = append(out.envs, d)
				}
			}
		}
	}
	return out
}

// clientID maps a manifest (server) artifact id back to the fake agent's
// client id.
func clientID(fa *fakeAgent, artifactID string) string {
	return fa.serverIDs[artifactID]
}

func taskRows(m analysis.ResultManifest) map[string]string {
	out := map[string]string{}
	for _, task := range m.Tasks {
		r := ""
		if task.Reason != nil {
			r = *task.Reason
		}
		out[task.Key] = string(task.Status) + "/" + r
	}
	return out
}

func analyzerTools(envs []envdoc.Document) []envdoc.AnalyzerTool {
	for _, d := range envs {
		if d.Environment != nil {
			return d.Environment.AnalyzerTools
		}
	}
	return nil
}

// TC-69 visibility in CI conditions (no staticcheck): the staticcheck task is
// planned, finishes unsupported/tool_not_configured with a not-run envelope,
// env.discover records it not_probed, and go vet is unchanged.
func TestAnalyzerPackWithoutStaticcheck(t *testing.T) {
	r := runPack(t, nil)
	rows := taskRows(r.manifest)
	if rows["go-vet"] != "succeeded/" || rows["staticcheck"] != "unsupported/tool_not_configured" || rows["env.discover"] != "succeeded/" {
		t.Fatalf("tasks %v", rows)
	}
	d, ok := r.docs["staticcheck"]
	if !ok || d.Outcome.ExitClass != obsdoc.ExitNotRun || len(d.Executions) != 0 || len(d.Coverage.ProcessedPaths) != 0 {
		t.Fatalf("staticcheck envelope %+v", d)
	}
	for _, task := range r.manifest.Tasks {
		if task.Key == "staticcheck" && (task.Required || len(task.Executions) != 0) {
			t.Fatalf("staticcheck manifest task %+v", task)
		}
	}
	at := withoutAnyEcosystemTools(t, analyzerTools(r.envs))
	if len(at) != 2 || at[0].Tool != "errcheck" || at[1].Tool != "staticcheck" || at[0].Status != envdoc.ObsNotProbed || at[1].Status != envdoc.ObsNotProbed {
		t.Fatalf("analyzer tools %+v", at)
	}
}

// The real e2e: with --staticcheck (CODEYE_TEST_STATICCHECK) both engines
// run on the same snapshot copy; staticcheck exits 1 with findings and the
// task succeeds (TC-07), its executions are recorded by the worker and the
// envelope binds them.
func TestAnalyzerPackWithRealStaticcheck(t *testing.T) {
	sc := os.Getenv("CODEYE_TEST_STATICCHECK")
	if sc == "" {
		t.Skip("set CODEYE_TEST_STATICCHECK to the staticcheck binary")
	}
	r := runPack(t, map[string]string{"staticcheck": sc})
	rows := taskRows(r.manifest)
	if rows["go-vet"] != "succeeded/" || rows["staticcheck"] != "succeeded/" {
		t.Fatalf("tasks %v", rows)
	}
	var names []string
	for _, task := range r.manifest.Tasks {
		if task.Key != "staticcheck" {
			continue
		}
		for _, e := range task.Executions {
			names = append(names, e.Name)
			if e.Name == "staticcheck.check" && (e.ExitCode == nil || *e.ExitCode != 1 || e.StdoutArtifactID == nil) {
				t.Fatalf("staticcheck.check %+v", e)
			}
		}
	}
	if !slices.Equal(names, []string{"go.version", "staticcheck.version", "go.modedit", "go.list", "staticcheck.check"}) {
		t.Fatalf("executions %v", names)
	}
	d := r.docs["staticcheck"]
	rules := map[string]bool{}
	for _, o := range d.Observations {
		rules[o.RuleID] = true
	}
	if !rules["SA1000"] || d.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings || !slices.Equal(d.Coverage.ProcessedPaths, []string{"lib/lib.go", "main.go"}) {
		t.Fatalf("staticcheck envelope rules %v outcome %+v coverage %+v", rules, d.Outcome, d.Coverage)
	}
	// The Go pack has two tool rows: errcheck, which this node does not
	// configure, is not_probed; staticcheck is observed with its version.
	at := withoutAnyEcosystemTools(t, analyzerTools(r.envs))
	if len(at) != 2 || at[0].Tool != "errcheck" || at[0].Status != envdoc.ObsNotProbed || at[0].Version != nil || at[0].Execution != nil ||
		at[1].Tool != "staticcheck" || at[1].Status != envdoc.ObsObserved || at[1].Version == nil || at[1].Execution == nil {
		t.Fatalf("analyzer tools %+v", at)
	}
	t.Logf("staticcheck %s: %d observations, rules %v", *at[1].Version, len(d.Observations), rules)
}

// TC-69 (docs/ANALYZERS.md#범위에-없는-생태계와-팩-공백): snapshots without Go through the worker on a
// node with --go only. go vet plans nothing (no required placeholder), so
// nothing fails for an ecosystem that is not there. A snapshot of an
// ecosystem without a pack has a visible gap instead: one not-required
// pack-gap.<ecosystem> task, the static_analysis stage skipped with
// analyzer_pack_missing, the report partial with
// static_analysis_gap:<ecosystem> and a not-run tool row, never
// required_task_not_succeeded, verdict inconclusive. The gap case runs a
// synthetic Go-only catalog (goOnlyCatalog) so it does not depend on which
// packs this build has (Python has a pack, see
// TestPythonSnapshotWithoutRuff). A snapshot with no supported language
// source plans no code analyzer task in the production catalog, only the
// secrets task over its documents: the report is partial with
// static_analysis_not_planned.
func TestNonGoSnapshotsShowTheGapNotARequiredFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		files   map[string]string
		static  []string
		state   progress.State
		reasons []string
		lim     string
		tools   []string
		catalog func(*testing.T, *pack.Composite) *pack.Composite
	}{
		{"python without a pack", map[string]string{"app.py": "print(1)\n", "pkg/util.py": "X = 1\n", "README.md": "# app\n"},
			[]string{"pack-gap.python"}, progress.Skipped, []string{"analyzer_pack_missing"}, "static_analysis_gap:python",
			[]string{"python.none=not_run"}, goOnlyCatalog},
		// The any-ecosystem analyzers (docs/ANALYZERS.md) plan for a snapshot
		// with language source and, without their tool flags, add
		// not-required tool_not_configured tasks and not-run tool rows
		// before the gap task.
		{"python without a pack, with the any-ecosystem analyzers", map[string]string{"app.py": "print(1)\n", "pkg/util.py": "X = 1\n", "README.md": "# app\n"},
			append(anyEcosystemTasks(), "pack-gap.python"), progress.Skipped, []string{"analyzer_pack_missing", "tool_not_configured"}, "static_analysis_gap:python",
			append(anyEcosystemNotRunRows(), "python.none=not_run"), goAndAnyCatalog},
		// TC-160: the secrets task is planned for documents alone (here not
		// configured, so unsupported and visible), and the report still says
		// no static analysis of the code was planned.
		{"no supported language", map[string]string{"README.md": "# docs\n", "docs/guide.md": "guide\n", "Makefile": "all:\n"},
			[]string{"gitleaks"}, progress.Skipped, []string{"tool_not_configured"}, "static_analysis_not_planned", []string{"any.gitleaks=not_run"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runPackCatalog(t, tc.files, nil, tc.catalog)
			var static []string
			var tasks []progress.Task
			for _, task := range r.manifest.Tasks {
				stage := r.stages[task.Key]
				if stage == domain.StageStaticAnalysis {
					static = append(static, task.Key)
					if task.Required {
						t.Fatalf("required static task %+v", task)
					}
				}
				reason := ""
				if task.Reason != nil {
					reason = *task.Reason
				}
				tasks = append(tasks, progress.Task{Stage: stage, Status: task.Status, Reason: reason})
			}
			if !slices.Equal(static, tc.static) {
				t.Fatalf("static tasks %v, all %v", static, taskRows(r.manifest))
			}
			view := progress.Compute(progress.Run{Status: domain.RunPartial, SnapshotFixed: true, Tasks: tasks})
			var stage progress.Stage
			for _, s := range view.Stages {
				if s.Key == string(domain.StageStaticAnalysis) {
					stage = s
				}
			}
			if stage.State != tc.state || !slices.Equal(stage.Reasons, tc.reasons) || stage.Planned == nil || *stage.Planned != len(tc.static) {
				t.Fatalf("static_analysis stage %+v", stage)
			}
			rep := r.report
			if rep.Status != report.StatusPartial || rep.QualityVerdict != report.VerdictInconclusive || !slices.Contains(rep.Limitations, tc.lim) {
				t.Fatalf("report %s/%s limitations %v", rep.Status, rep.QualityVerdict, rep.Limitations)
			}
			// The model review is not approved for this source, so its
			// required roles did not succeed; no other required task exists.
			for _, task := range rep.Tasks {
				if task.RequiredForVerdict && task.Status != "succeeded" && !strings.HasPrefix(task.Key, "review.") {
					t.Fatalf("required non-review task did not succeed: %+v", task)
				}
			}
			var analyzers []string
			for _, row := range rep.Coverage.Tools {
				analyzers = append(analyzers, row.Analyzer+"="+row.ExitClass)
				if row.ProcessedFiles == nil || *row.ProcessedFiles != 0 {
					t.Fatalf("gap row %+v", row)
				}
			}
			if want := tc.tools; !slices.Equal(analyzers, want) {
				t.Fatalf("tool rows %v", analyzers)
			}
		})
	}
}

func TestSizeAndModuleLimitsReachReportGaps(t *testing.T) {
	files := map[string]string{"large.bin": strings.Repeat("x", int(source.DefaultLimits().MaxFileBytes)+1)}
	for i := 0; i <= pack.MaxModules; i++ {
		dir := fmt.Sprintf("pkg%02d/", i)
		files[dir+"pyproject.toml"] = "[project]\n"
		files[dir+"app.py"] = "value = 1\n"
	}
	result := runPackCatalog(t, files, nil, func(t *testing.T, c *pack.Composite) *pack.Composite {
		ruff, ok := c.Owner("ruff")
		if !ok {
			t.Fatal("missing ruff analyzer")
		}
		only, err := pack.NewComposite(ruff)
		if err != nil {
			t.Fatal(err)
		}
		return only
	})
	r := result.report
	if result.complete.Outcome != nodeproto.OutcomePartial || r.Status != report.StatusPartial || r.QualityVerdict != report.VerdictInconclusive {
		t.Fatalf("completion %s report %s/%s", result.complete.Outcome, r.Status, r.QualityVerdict)
	}
	if !slices.Contains(r.Limitations, source.ExcludedFileSize+":1") {
		t.Fatal(r.Limitations)
	}
	for _, want := range []struct{ code, subject, detail string }{{source.ExcludedFileSize, "large.bin", ""}, {obsdoc.ReasonModuleLimit, "ruff · pkg64", ""}} {
		if !slices.ContainsFunc(r.Gaps, func(g report.Gap) bool {
			return g.Code == want.code && g.Subject != nil && *g.Subject == want.subject && ((g.Detail == nil && want.detail == "") || (g.Detail != nil && *g.Detail == want.detail))
		}) {
			t.Fatalf("missing gap %+v", want)
		}
	}
	if !slices.ContainsFunc(r.Coverage.Tools, func(t report.ToolCoverage) bool {
		return t.TaskKey == "ruff.omitted" && t.ProcessedFiles != nil && *t.ProcessedFiles == 0 && t.Packages["not_analyzed"] == 1
	}) {
		t.Fatal("module omitted from tool coverage")
	}
}

// Keep only the coverage records and one successful task so the test can
// exercise the worker upload and publication without running project tools.
type omissionTasks struct{ analysis.Handler }

func (h omissionTasks) Plan(ctx context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	tasks, err := h.Handler.Plan(ctx, job)
	for _, s := range tasks {
		if strings.HasSuffix(s.Key, ".m65") || strings.HasSuffix(s.Key, ".m66") || (strings.HasSuffix(s.Key, ".omitted") && s.Required) {
			return nil, fmt.Errorf("unexpected executable or required task %s", s.Key)
		}
	}
	return slices.DeleteFunc(tasks, func(s analysis.TaskSpec) bool { return s.Key != "t.one" && !strings.HasSuffix(s.Key, ".omitted") }), err
}
func TestDependencyAndTestModuleGapsReachReport(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 66; i++ {
		dir := filepath.Join(e.src, fmt.Sprintf("p%02d", i))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"go.mod": "module x", "app_test.go": "package x", "Cargo.toml": "[package]", "lib.rs": "", "pyproject.toml": "[project]", "test_app.py": "", "package.json": `{"scripts":{"test":"node --test"}}`, "index.ts": "", "package-lock.json": "{}"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	base, err := deps.Wrap(&testHandler{script: "true"}, deps.Config{CacheRoot: t.TempDir(), Offline: true}, deps.Fetchers()...)
	if err != nil {
		t.Fatal(err)
	}
	h := omissionTasks{testexec.New(base, testexec.Config{})}
	fa, in, done, _ := startWorker(t, h)
	defer func() {
		in.Close()
		if code := <-done; code != 0 {
			t.Errorf("worker exit %d", code)
		}
	}()
	fa.hello(e)
	job := localJob(e)
	job.Profile = "with-tests"
	job.AllowDependencyFetch = true
	if err := fa.conn.Send(job); err != nil {
		t.Fatal(err)
	}
	completed := waitComplete(t, fa)
	if completed.ResultManifestClientArtifact == nil {
		t.Fatal(completed)
	}
	fa.mu.Lock()
	defer fa.mu.Unlock()
	var m analysis.ResultManifest
	id := *completed.ResultManifestClientArtifact
	if err := json.Unmarshal(fa.artifacts[id], &m); err != nil {
		t.Fatal(err)
	}
	input := reportInput(t, fa, m, id)
	input.Run.Profile = "with-tests"
	for i := range input.Tasks {
		key := input.Tasks[i].Key
		if strings.HasPrefix(key, "test.") {
			input.Tasks[i].Stage = string(domain.StageTest)
		} else if strings.HasPrefix(key, "deps.") {
			input.Tasks[i].Stage = string(domain.StageEnvironment)
		}
	}
	r, err := report.Build(input, report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	for _, eco := range []string{"go", "javascript", "python", "rust"} {
		for _, kind := range []string{"deps", "test"} {
			section, code := report.SectionEnvironment, "dependency_module_limit_exceeded"
			if kind == "test" {
				section, code = report.SectionReport, "test_module_limit_exceeded"
			}
			for _, dir := range []string{"p64", "p65"} {
				if !slices.ContainsFunc(r.Gaps, func(g report.Gap) bool {
					return g.Section == section && g.Code == code && g.Subject != nil && *g.Subject == eco+" · "+dir && g.Detail == nil
				}) {
					t.Errorf("missing %s %s %s", kind, eco, dir)
				}
			}
		}
	}
	if r.Coverage.TestStatus != report.TestNotRun || r.Status != report.StatusPartial {
		t.Fatal(r.Coverage.TestStatus, r.Status)
	}
}

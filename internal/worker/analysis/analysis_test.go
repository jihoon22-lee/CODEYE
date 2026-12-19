package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

type stubHandler struct{ info HandlerInfo }

func (s stubHandler) Info() HandlerInfo                             { return s.info }
func (s stubHandler) Plan(context.Context, Job) ([]TaskSpec, error) { return nil, nil }
func (s stubHandler) Run(context.Context, Job, TaskSpec, executor.Runner) TaskResult {
	return TaskResult{Status: domain.TaskUnsupported, Reason: ReasonAnalysisUnsupported}
}

func TestRegistry(t *testing.T) {
	a := stubHandler{HandlerInfo{"go-vet", "1", "analysis:deep-review"}}
	b := stubHandler{HandlerInfo{"fixture", "1", "analysis:focused"}}
	r, err := NewRegistry(a, b)
	if err != nil {
		t.Fatal(err)
	}
	infos := r.Infos()
	if len(infos) != 2 || infos[0].Capability != "analysis:deep-review" || infos[1].Capability != "analysis:focused" {
		t.Fatalf("infos = %+v", infos)
	}
	if h, ok := r.Lookup("analysis:deep-review"); !ok || h.Info().Name != "go-vet" {
		t.Fatal("lookup failed")
	}
	if _, ok := r.Lookup("analysis:with-tests"); ok {
		t.Fatal("unknown capability found")
	}
	empty, err := NewRegistry()
	if err != nil || len(empty.Infos()) != 0 {
		t.Fatal("empty registry must advertise nothing")
	}
	bad := []struct {
		name string
		hs   []Handler
	}{
		{"nil", []Handler{nil}},
		{"dup capability", []Handler{a, stubHandler{HandlerInfo{"other", "1", "analysis:deep-review"}}}},
		{"dup name", []Handler{a, stubHandler{HandlerInfo{"go-vet", "1", "analysis:focused"}}}},
		{"bad capability", []Handler{stubHandler{HandlerInfo{"x", "1", "deep-review"}}}},
		{"bad name", []Handler{stubHandler{HandlerInfo{"X Y", "1", "analysis:x"}}}},
		{"no version", []Handler{stubHandler{HandlerInfo{"x", "", "analysis:x"}}}},
	}
	for _, c := range bad {
		if _, err := NewRegistry(c.hs...); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v", c.name, err)
		}
	}
}

func TestWriteExecution(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "exec")
	r := executor.Result{Stdout: executor.Stream{Data: []byte("out")}, Stderr: executor.Stream{Data: []byte("err")}}
	e, err := WriteExecution(dir, "go.vet", r)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{e.StdoutPath: "out", e.StderrPath: "err"} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want || filepath.Dir(path) != dir {
			t.Fatalf("%s = %q %v", path, b, err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
			t.Fatalf("stream file mode %v", info.Mode())
		}
	}
	if _, err := WriteExecution(dir, "go.vet", r); err == nil {
		t.Fatal("overwrite must fail")
	}
	for _, name := range []string{"../x", "A", ""} {
		if _, err := WriteExecution(dir, name, r); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q accepted", name)
		}
	}
	if _, err := WriteExecution("rel", "x", r); !errors.Is(err, ErrInvalid) {
		t.Fatal("relative dir accepted")
	}
}

func TestCommandForStripsNodePaths(t *testing.T) {
	c := CommandFor(executor.CommandRecord{Argv: []string{"/opt/go/bin/go", "vet", "-json", "/abs/x", `C:\w\y`, "./..."}, Dir: "[REDACTED]/sub/pkg", EnvKeys: []string{"GOPROXY", "PATH"}})
	if strings.Join(c.Argv, " ") != "go vet -json [REDACTED] [REDACTED] ./..." || c.Dir != "sub/pkg" {
		t.Fatalf("command = %+v", c)
	}
	for in, want := range map[string]string{"[REDACTED]": ".", "/home/u/ws": "[REDACTED]", "[REDACTED]/../x": "[REDACTED]", "": "[REDACTED]", `[REDACTED]\a`: "[REDACTED]"} {
		if got := RelativeDir(in); got != want && !(os.PathSeparator == '\\' && in == `[REDACTED]\a`) {
			t.Fatalf("RelativeDir(%q) = %q want %q", in, got, want)
		}
	}
}

func validManifest() ResultManifest {
	code := 0
	reason := "package_errors"
	return ResultManifest{
		SchemaVersion: ResultManifestSchemaVersion, RunID: "r", AttemptID: "a", LeaseEpoch: 1,
		Snapshot: ManifestSnapshot{ID: "s", ManifestDigest: strings.Repeat("a", 64)},
		Handlers: []ManifestHandler{{Name: "go-vet", Version: "1", Capability: "analysis:deep-review"}},
		Tasks: []ManifestTask{{TaskID: "t", Key: "go-vet", Required: true, Status: domain.TaskFailed, Reason: &reason,
			Executions: []ManifestExecution{{Name: "go.vet", Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed,
				Command: ManifestCommand{Argv: []string{"go", "vet"}, Dir: ".", EnvKeys: []string{"PATH"}}}},
			Artifacts:   []ManifestArtifact{{ArtifactID: "x", Role: RoleObservations, MediaType: MediaObservations, SHA256: strings.Repeat("c", 64), SizeBytes: 3}},
			Limitations: []string{}}},
		CleanupState: "confirmed", Limitations: []string{},
	}
}

func TestResultManifestValidate(t *testing.T) {
	m := validManifest()
	raw, err := m.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	if canon, err := domain.CanonicalJSON(raw); err != nil || string(canon) != string(raw) || !strings.Contains(string(raw), `"name":"go.vet"`) {
		t.Fatalf("manifest JSON = %s", raw)
	}
	// TC-571: the build cache record carries scope, state and size, never
	// the node directory.
	withCache := validManifest()
	withCache.Tasks[0].BuildCache = &BuildCache{Dir: "/srv/state/cache/go-build/p/k", Scope: BuildCacheProject, State: BuildCacheWarm, BytesBefore: 42}
	raw, err = withCache.MarshalCanonical()
	if err != nil || !strings.Contains(string(raw), `"build_cache":{"bytes_before":42,"scope":"project","state":"warm"}`) || strings.Contains(string(raw), "/srv/state") {
		t.Fatalf("build cache record %s %v", raw, err)
	}
	withCache.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheAttempt, State: BuildCacheCold, Reason: BuildCacheDiskLow}
	if raw, err = withCache.MarshalCanonical(); err != nil || !strings.Contains(string(raw), `"build_cache":{"bytes_before":0,"reason":"disk_space_low","scope":"attempt","state":"cold"}`) {
		t.Fatalf("refused cache record %s %v", raw, err)
	}
	withCache.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheProject, State: BuildCacheWarm, BytesBefore: 7, Discarded: true}
	if raw, err = withCache.MarshalCanonical(); err != nil || !strings.Contains(string(raw), `"discarded":true`) {
		t.Fatalf("discarded cache record %s %v", raw, err)
	}
	if strings.Contains(func() string { b, _ := validManifest().MarshalCanonical(); return string(b) }(), "build_cache") {
		t.Fatal("a task without a cache record carries the field")
	}
	mutations := map[string]func(*ResultManifest){
		"abs dir":          func(m *ResultManifest) { m.Tasks[0].Executions[0].Command.Dir = "/home/u/ws" },
		"abs argv0":        func(m *ResultManifest) { m.Tasks[0].Executions[0].Command.Argv[0] = "/usr/bin/go" },
		"env value":        func(m *ResultManifest) { m.Tasks[0].Executions[0].Command.EnvKeys = []string{"PATH=/x"} },
		"uncertain hidden": func(m *ResultManifest) { m.Tasks[0].Executions[0].Cleanup = executor.CleanupUncertain },
		"success uncertain": func(m *ResultManifest) {
			m.Tasks[0].Status = domain.TaskSucceeded
			m.Tasks[0].Executions[0].Cleanup = executor.CleanupUncertain
			m.CleanupState = "uncertain"
		},
		"success truncated": func(m *ResultManifest) {
			m.Tasks[0].Status = domain.TaskSucceeded
			m.Tasks[0].Executions[0].StdoutTruncated = true
		},
		"success not exited": func(m *ResultManifest) {
			m.Tasks[0].Status = domain.TaskSucceeded
			m.Tasks[0].Executions[0].Status = executor.StatusTimedOut
		},
		"running task":      func(m *ResultManifest) { m.Tasks[0].Status = domain.TaskRunning },
		"bad digest":        func(m *ResultManifest) { m.Snapshot.ManifestDigest = "x" },
		"dup key":           func(m *ResultManifest) { m.Tasks = append(m.Tasks, m.Tasks[0]) },
		"null limitations":  func(m *ResultManifest) { m.Limitations = nil },
		"bad artifact hash": func(m *ResultManifest) { m.Tasks[0].Artifacts[0].SHA256 = "x" },
		"unknown cache scope": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: "node", State: BuildCacheCold}
		},
		"warm attempt cache": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheAttempt, State: BuildCacheWarm}
		},
		"reason on a project cache": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheProject, State: BuildCacheCold, Reason: BuildCacheAreaFull}
		},
		"unknown cache reason": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheAttempt, State: BuildCacheCold, Reason: "full"}
		},
		"discarded attempt cache": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheAttempt, State: BuildCacheCold, Discarded: true}
		},
		"negative cache size": func(m *ResultManifest) {
			m.Tasks[0].BuildCache = &BuildCache{Scope: BuildCacheProject, State: BuildCacheWarm, BytesBefore: -1}
		},
		// TC-1175: cleanup notes are closed codes, once each, on an
		// uncertain execution only.
		"cleanup note on confirmed": func(m *ResultManifest) {
			m.Tasks[0].Executions[0].CleanupNotes = []string{executor.CleanupNoteEscapedDescendantAlive}
		},
		"unknown cleanup note": func(m *ResultManifest) {
			m.Tasks[0].Executions[0].Cleanup, m.CleanupState = executor.CleanupUncertain, "uncertain"
			m.Tasks[0].Executions[0].CleanupNotes = []string{"free text"}
		},
		"repeated cleanup note": func(m *ResultManifest) {
			m.Tasks[0].Executions[0].Cleanup, m.CleanupState = executor.CleanupUncertain, "uncertain"
			m.Tasks[0].Executions[0].CleanupNotes = []string{executor.CleanupNoteProcScanFailed, executor.CleanupNoteProcScanFailed}
		},
	}
	noted := validManifest()
	noted.Tasks[0].Executions[0].Cleanup, noted.CleanupState = executor.CleanupUncertain, "uncertain"
	noted.Tasks[0].Executions[0].CleanupNotes = []string{executor.CleanupNoteEscapedDescendantAlive, executor.CleanupNoteOutputPipeHeldOpen}
	if raw, err := noted.MarshalCanonical(); err != nil || !strings.Contains(string(raw), `"cleanup_notes":["escaped_descendant_alive","output_pipe_held_open"]`) {
		t.Fatalf("noted execution %s %v", raw, err)
	}
	if raw, _ := validManifest().MarshalCanonical(); strings.Contains(string(raw), "cleanup_notes") {
		t.Fatal("an execution without notes carries the field")
	}
	for name, mut := range mutations {
		m := validManifest()
		mut(&m)
		if err := m.Validate(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// Handlers must start processes only through executor.Runner and must not
// reach the network: no os/exec, net or net/http under analysis/... (tests included).
func TestNoProcessOrNetworkImports(t *testing.T) {
	forbidden := map[string]bool{"os/exec": true, "net": true, "net/http": true, "syscall": true}
	count := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		count++
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if forbidden[path] {
				t.Errorf("%s imports %s", p, path)
			}
		}
		return nil
	})
	if err != nil || count < 8 {
		t.Fatalf("walk: %v (files=%d)", err, count)
	}
}

func TestModuleOmissionManifest(t *testing.T) {
	body, err := os.ReadFile("../../../examples/result-manifest-module-limit.json")
	if err != nil {
		t.Fatal(err)
	}
	var m ResultManifest
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*ManifestTask){
		func(t *ManifestTask) { t.Status = domain.TaskSucceeded },
		func(t *ManifestTask) { t.OmittedModules = nil },
		func(t *ManifestTask) { t.OmittedModules = []string{"../../outside"} },
		func(t *ManifestTask) { t.OmittedModules = []string{"pkg", "pkg"} },
		func(t *ManifestTask) { t.Required = true },
		func(t *ManifestTask) { t.Key = "test.python.omitted" },
		func(t *ManifestTask) { t.Executions = []ManifestExecution{{}} },
	} {
		row := m.Tasks[0]
		mutate(&row)
		changed := m
		changed.Tasks = []ManifestTask{row}
		if err := changed.Validate(); err == nil {
			t.Fatalf("accepted invalid scope record %+v", row)
		}
	}
}

// TC-1608: a succeeded task may list a cancelled or timed-out execution only
// when it is marked stopped_at_limit, and the mark is valid only on such an
// execution with confirmed cleanup and complete stdout. A manifest without
// the field reads as before.
func TestResultManifestStoppedAtLimit(t *testing.T) {
	stopped := func(mod func(*ManifestExecution)) ResultManifest {
		m := validManifest()
		m.Tasks[0].Status, m.Tasks[0].Reason = domain.TaskSucceeded, nil
		e := ManifestExecution{Name: "review.session.d01", Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed,
			Command: ManifestCommand{Argv: []string{"opencode"}, Dir: ".", EnvKeys: []string{}}, StoppedAtLimit: true}
		if mod != nil {
			mod(&e)
		}
		m.Tasks[0].Executions = append(m.Tasks[0].Executions, e)
		return m
	}
	raw, err := stopped(nil).MarshalCanonical()
	if err != nil || !strings.Contains(string(raw), `"stopped_at_limit":true`) {
		t.Fatalf("marked execution %s %v", raw, err)
	}
	if raw, err := validManifest().MarshalCanonical(); err != nil || strings.Contains(string(raw), "stopped_at_limit") {
		t.Fatalf("unmarked manifest %s %v", raw, err)
	}
	if err := stopped(func(e *ManifestExecution) { e.Status, e.Reason = executor.StatusTimedOut, "wall_clock_timeout" }).Validate(); err != nil {
		t.Fatalf("timed out: %v", err)
	}
	for name, mod := range map[string]func(*ManifestExecution){
		"unmarked cut":        func(e *ManifestExecution) { e.StoppedAtLimit = false },
		"marked exited":       func(e *ManifestExecution) { code := 0; e.Status, e.ExitCode = executor.StatusExited, &code },
		"marked start failed": func(e *ManifestExecution) { e.Status = executor.StatusStartFailed },
		"not started":         func(e *ManifestExecution) { e.Cleanup = executor.CleanupNotStarted },
		"truncated":           func(e *ManifestExecution) { e.StdoutTruncated = true },
	} {
		if err := stopped(mod).Validate(); err == nil {
			t.Errorf("%s: manifest accepted", name)
		}
	}
	// A failed task may keep the mark (an upload failure after the guard).
	failed := stopped(nil)
	reason := "artifact_upload_failed"
	failed.Tasks[0].Status, failed.Tasks[0].Reason = domain.TaskFailed, &reason
	if err := failed.Validate(); err != nil {
		t.Fatalf("failed task: %v", err)
	}
}

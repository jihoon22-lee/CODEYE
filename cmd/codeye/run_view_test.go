package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-375: argument errors are usage errors (exit 2) before any database is
// opened, and a stopped service database is reported with what to do.
func TestRunViewCommandsArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths")
	}
	t.Setenv("CODEYE_DATABASE_URL", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	id := domain.NewID()
	for _, args := range [][]string{
		{"run", "status"},
		{"run", "status", "not-an-id"},
		{"run", "status", "--format", "json"},
		{"run", "status", id, "--format", "xml"},
		{"run", "report"},
		{"run", "report", id, "--format", "pdf"},
		{"run", "report", id, "--detail", "all"},
		{"run", "report", id, "--revision", "-1"},
		{"run", "list", "--limit", "0"},
		{"run", "list", "--limit", "1001"},
		{"run", "list", "--project", "x"},
		{"run", "list", "extra"},
	} {
		if code, out, stderr := cli(t, args...); code != 2 || out != "" || stderr == "" {
			t.Errorf("%v: code %d out %q err %q", args, code, out, stderr)
		}
	}
	base := t.TempDir()
	cfg := filepath.Join(base, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"schema_version":"0.1","state_dir":"`+filepath.Join(base, "state")+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"run", "list", "--config", cfg}, {"run", "status", id, "--config", cfg}, {"run", "report", id, "--config", cfg}} {
		if code, _, stderr := cli(t, args...); code != 1 || !strings.Contains(stderr, "the service's database is not running") {
			t.Errorf("%v: code %d %q", args, code, stderr)
		}
	}
}

// TC-375: a report goes to stdout, or to a new private file that is never
// replaced.
func TestEmitReport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file modes")
	}
	doc := httpapi.RenderedReport{Body: []byte("# report\n"), Digest: strings.Repeat("a", 64)}
	var out, stderr bytes.Buffer
	if code := emitReport(&out, &stderr, "", doc, 3); code != 0 || out.String() != "# report\n" {
		t.Fatalf("stdout: %d %q", code, out.String())
	}
	file := filepath.Join(t.TempDir(), "report.md")
	out.Reset()
	if code := emitReport(&out, &stderr, file, doc, 3); code != 0 || !strings.Contains(out.String(), "revision 3") {
		t.Fatalf("file: %d %q %q", code, out.String(), stderr.String())
	}
	st, err := os.Stat(file)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", st, err)
	}
	if raw, _ := os.ReadFile(file); string(raw) != "# report\n" {
		t.Fatalf("content %q", raw)
	}
	other := httpapi.RenderedReport{Body: []byte("other"), Digest: doc.Digest}
	if code := emitReport(&out, &stderr, file, other, 3); code != 1 || !strings.Contains(stderr.String(), "already exists") {
		t.Fatalf("replaced: %d %q", code, stderr.String())
	}
	if raw, _ := os.ReadFile(file); string(raw) != "# report\n" {
		t.Fatalf("an existing file was changed: %q", raw)
	}
	if code := emitReport(&out, &stderr, filepath.Join(t.TempDir(), "missing", "r.md"), doc, 3); code != 1 {
		t.Fatalf("unwritable path: %d", code)
	}
}

// TC-375: list and status read the runs of every project through the
// installation's database; a run without a report has none to export.
func TestRunListStatusReport(t *testing.T) {
	isolatedStore(t)
	ctx := context.Background()
	s, err := openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	user, err := s.CreateUserNamed(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.AddSourceRoot(ctx, "work", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.GrantSourceRoot(ctx, root.ID, user); err != nil {
		t.Fatal(err)
	}
	p, err := s.RegisterProject(ctx, user, postgres.ProjectRegistration{Source: domain.Source{Kind: domain.SourceLocal, SourceRootID: root.ID, RelativePath: "."}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.Enqueue(ctx, user, p.ID, "k1", json.RawMessage(`{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`))
	if err != nil {
		t.Fatal(err)
	}

	code, out, stderr := cli(t, "run", "list")
	if code != 0 || !strings.Contains(out, run.ID) || !strings.Contains(out, "queued") || !strings.Contains(out, p.ID) {
		t.Fatalf("list: %d %q %q", code, out, stderr)
	}
	code, out, _ = cli(t, "run", "list", "--project", p.ID, "--limit", "1", "--format", "json")
	var list struct{ Items []map[string]any }
	if err := json.Unmarshal([]byte(out), &list); code != 0 || err != nil || len(list.Items) != 1 || list.Items[0]["id"] != run.ID || list.Items[0]["report_revision"] != nil {
		t.Fatalf("list json: %d %q %v", code, out, err)
	}
	if code, _, stderr := cli(t, "run", "list", "--project", domain.NewID()); code != 1 || !strings.Contains(stderr, "project not found") {
		t.Fatalf("unknown project: %d %q", code, stderr)
	}

	code, out, _ = cli(t, "run", "status", run.ID)
	if code != 0 || !strings.Contains(out, "status   queued") || !strings.Contains(out, "report   none yet") {
		t.Fatalf("status: %d %q", code, out)
	}
	code, out, _ = cli(t, "run", "status", run.ID, "--format", "json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); code != 0 || err != nil || doc["id"] != run.ID || doc["status"] != "queued" {
		t.Fatalf("status json: %d %q %v", code, out, err)
	}
	if code, _, stderr := cli(t, "run", "status", domain.NewID()); code != 1 || !strings.Contains(stderr, "run not found") {
		t.Fatalf("unknown run: %d %q", code, stderr)
	}
	if code, out, stderr := cli(t, "run", "report", run.ID, "--format", "markdown"); code != 1 || out != "" || !strings.Contains(stderr, "no published report") {
		t.Fatalf("report of an unfinished run: %d %q %q", code, out, stderr)
	}
}

// TC-496: codeye run status explains a skipped run and names the run whose
// report stands (A97).
func TestRunStatusShowsSkippedRun(t *testing.T) {
	rev := 2
	basis := domain.NewID()
	v := postgres.RunView{Run: postgres.Run{ID: domain.NewID(), ProjectID: domain.NewID(), Status: domain.RunSkipped},
		Origin: &postgres.RunOrigin{ScheduleID: domain.NewID()},
		Skip:   &postgres.RunSkip{Reason: "inputs_unchanged", BasisRunID: basis, BasisReportRevision: &rev}}
	var out bytes.Buffer
	printRunStatus(&out, v, "demo")
	for _, want := range []string{"status   skipped", "skipped  inputs_unchanged; run " + basis + " report revision 2 stands", "report   none (skipped)"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}
	v.Skip.BasisReportRevision = nil
	out.Reset()
	printRunStatus(&out, v, "demo")
	if !strings.Contains(out.String(), "has no report any more") {
		t.Fatalf("basis gone:\n%s", out.String())
	}
	// A scheduled run that analysed says why it did not skip.
	why := "basis_report_not_repeatable:limitation:analysis_artifact_missing"
	analysed := postgres.RunView{Run: postgres.Run{ID: domain.NewID(), ProjectID: domain.NewID(), Status: domain.RunPartial},
		Origin: &postgres.RunOrigin{ScheduleID: domain.NewID()}, InputsReason: &why}
	out.Reset()
	printRunStatus(&out, analysed, "demo")
	if !strings.Contains(out.String(), "inputs   analysed, not skipped: "+why) {
		t.Fatalf("analysed reason:\n%s", out.String())
	}
}

package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-360..TC-363 over HTTP: the project fields, list filters, the run list,
// rename and archive with their refusals, and deletion with its files.

func artifactFiles(t *testing.T, dir string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(dir, "sha256"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			out[d.Name()] = true
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

func TestProjectLifecycleOverHTTP(t *testing.T) {
	e := newEnv(t)
	e.inst = &Instance{StateDir: filepath.Join(t.TempDir(), "state")}
	e.start(t.TempDir())
	a := e.driveAttempt("succeeded")
	e.publishRun(a)
	owner, p := a.f.user, a.f.projectID
	manager := e.newUser()
	if err := e.store.SetMember(context.Background(), owner.id, p, manager.id, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	stranger := e.newUser()

	got := e.do("GET", "/api/v1/projects/"+p, nil, owner.o()).want(t, 200, "")
	if got.body["can_delete"] != true || got.body["archived_at"] != nil {
		t.Fatalf("owner view %s", got.raw)
	}
	if v := e.do("GET", "/api/v1/projects/"+p, nil, manager.o()).want(t, 200, ""); v.body["can_delete"] != false || v.body["can_manage"] != true {
		t.Fatalf("manager view %s", v.raw)
	}

	// The run list: one finished run with its report and verdict.
	runs := e.do("GET", "/api/v1/projects/"+p+"/runs?limit=5", nil, manager.o()).want(t, 200, "")
	items := runs.body["items"].([]any)
	if len(items) != 1 || runs.body["next_cursor"] != nil {
		t.Fatalf("runs %s", runs.raw)
	}
	row := items[0].(map[string]any)
	if row["id"] != a.runID || row["has_report"] != true || row["report_revision"] != float64(1) || row["quality_verdict"] == nil ||
		row["started_at"] == nil || row["finished_at"] == nil || row["duration_seconds"] == nil || row["source_revision"] == nil ||
		row["trigger"].(map[string]any)["kind"] != "manual" || row["pull_request"] != nil {
		t.Fatalf("run row %s", runs.raw)
	}
	// The run screen's document carries the same times as the history row.
	view := e.do("GET", "/api/v1/runs/"+a.runID, nil, manager.o()).want(t, 200, "")
	for _, k := range []string{"created_at", "started_at", "finished_at", "duration_seconds"} {
		if view.body[k] == nil || view.body[k] != row[k] {
			t.Fatalf("run view %s = %v, history row %v", k, view.body[k], row[k])
		}
	}
	e.do("GET", "/api/v1/projects/"+p+"/runs", nil, stranger.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/projects/"+p+"/runs?cursor=nope", nil, owner.o()).want(t, 400, "INVALID_REQUEST")
	e.do("GET", "/api/v1/projects/"+p+"/runs?status=x", nil, owner.o()).want(t, 400, "INVALID_REQUEST")

	// Rename.
	e.do("PATCH", "/api/v1/projects/"+p, map[string]string{"name": "  "}, manager.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("PATCH", "/api/v1/projects/"+p, map[string]any{"name": "x", "archived": true}, manager.o()).want(t, 400, "INVALID_REQUEST")
	if r := e.do("PATCH", "/api/v1/projects/"+p, map[string]string{"name": "결제 서비스"}, manager.o()).want(t, 200, ""); r.body["name"] != "결제 서비스" {
		t.Fatalf("renamed %s", r.raw)
	}

	// Archive: hidden from the default list, shown by archived=true and the
	// name filter, no new run, no retry.
	e.do("PUT", "/api/v1/projects/"+p+"/archived", map[string]any{}, manager.o()).want(t, 400, "INVALID_REQUEST")
	if r := e.do("PUT", "/api/v1/projects/"+p+"/archived", map[string]bool{"archived": true}, manager.o()).want(t, 200, ""); r.body["archived_at"] == nil {
		t.Fatalf("archived %s", r.raw)
	}
	listed := func(query string) int {
		return len(e.do("GET", "/api/v1/projects"+query, nil, owner.o()).want(t, 200, "").body["items"].([]any))
	}
	if listed("") != 0 || listed("?archived=true") != 1 || listed("?archived=true&name=%EA%B2%B0%EC%A0%9C") != 1 || listed("?archived=true&name=zzz") != 0 {
		t.Fatal("archived project listed wrongly")
	}
	e.do("GET", "/api/v1/projects?archived=maybe", nil, owner.o()).want(t, 400, "INVALID_REQUEST")
	body := map[string]any{"profile": "deep-review", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}}
	e.do("POST", "/api/v1/projects/"+p+"/runs", body, opts{cookie: owner.cookie, csrf: owner.csrf, idem: domain.NewID()}).want(t, 409, "PROJECT_ARCHIVED")
	e.do("POST", "/api/v1/runs/"+a.runID+"/retry", nil, owner.o()).want(t, 409, "PROJECT_ARCHIVED")
	e.do("POST", "/api/v1/projects/"+p+"/schedules", scheduleBody(), opts{cookie: owner.cookie, csrf: owner.csrf, idem: domain.NewID()}).want(t, 409, "PROJECT_ARCHIVED")
	e.do("GET", "/api/v1/runs/"+a.runID+"/report?format=json", nil, manager.o()).want(t, 200, "")
	e.do("PUT", "/api/v1/projects/"+p+"/archived", map[string]bool{"archived": false}, manager.o()).want(t, 200, "")
	if listed("") != 1 {
		t.Fatal("unarchived project not listed")
	}

	// Delete: owner only, refused while a run can still change.
	queued := e.createRun(owner, p)
	e.do("DELETE", "/api/v1/projects/"+p, nil, manager.o()).want(t, 403, "FORBIDDEN")
	e.do("DELETE", "/api/v1/projects/"+p, nil, stranger.o()).want(t, 404, "NOT_FOUND")
	e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 409, "PROJECT_HAS_ACTIVE_RUNS")
	e.do("POST", "/api/v1/runs/"+queued+"/cancel", nil, owner.o()).want(t, 202, "")
	before := artifactFiles(t, e.artifacts)
	if len(before) == 0 {
		t.Fatal("fixture: no artifact file stored")
	}
	hooks := filepath.Join(e.inst.StateDir, "secrets", "github-webhooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooks, p+".json")
	if err := os.WriteFile(hook, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 200, "")
	if d.body["name"] != "결제 서비스" || d.body["runs"] != float64(2) || d.body["artifact_files_left"] != float64(0) || d.body["artifact_files_removed"].(float64) < 1 {
		t.Fatalf("deletion %s", d.raw)
	}
	// Only the empty content stays (it frees nothing and many runs share it, as in retention).
	after := artifactFiles(t, e.artifacts)
	delete(after, domain.Digest(nil))
	if len(after) != 0 {
		t.Fatalf("artifact files left: %v", after)
	}
	if _, err := os.Stat(hook); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("webhook configuration kept: %v", err)
	}
	e.do("GET", "/api/v1/projects/"+p, nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/runs/"+a.runID, nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/projects/"+p+"/audit", nil, owner.o()).want(t, 404, "NOT_FOUND")
	var actions []string
	if err := e.pool.QueryRow(context.Background(), "SELECT array_agg(action ORDER BY id) FROM audit_events WHERE project_id=$1", p).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	want := []string{"project.registered", "project.renamed", "project.archived", "project.unarchived", "project.deleted"}
	for _, x := range want {
		found := false
		for _, y := range actions {
			found = found || x == y
		}
		if !found {
			t.Fatalf("audit %v lacks %s", actions, x)
		}
	}
}

// TC-363: artifact files that cannot be removed after the rows are gone are
// counted in the answer and each one's SHA-256 is written to the service log,
// so an administrator can find and remove it; the cleanup does not depend on
// the request (it runs on its own context and deadline).
func TestDeletionLogsArtifactFilesLeftBehind(t *testing.T) {
	e := newEnv(t)
	a := e.driveAttempt("succeeded")
	e.publishRun(a)
	owner, p := a.f.user, a.f.projectID
	files := artifactFiles(t, e.artifacts)
	delete(files, domain.Digest(nil))
	if len(files) == 0 {
		t.Fatal("fixture: no artifact file stored")
	}
	// Directories the service may not write: no file under them can go.
	dirs := map[string]bool{}
	for sha := range files {
		dirs[filepath.Join(e.artifacts, "sha256", sha[:2])] = true
	}
	for dir := range dirs {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}
	d := e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 200, "")
	if d.body["artifact_files_left"] != float64(len(files)) || d.body["artifact_files_removed"] != float64(0) {
		t.Fatalf("deletion %s, want %d files left", d.raw, len(files))
	}
	logs := e.logs.String()
	for sha := range files {
		if !strings.Contains(logs, sha) {
			t.Fatalf("file %s left behind without a log line", sha)
		}
	}
}

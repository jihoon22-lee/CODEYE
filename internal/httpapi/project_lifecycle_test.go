package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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
		row["trigger"].(map[string]any)["kind"] != "manual" || row["pull_request"] != nil || row["profile"] != "deep-review" {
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

	// Delete: owner only; a queued run is cancelled by the request, the
	// project is hidden at once and the rows and files go in the background.
	queued := e.createRun(owner, p)
	e.do("DELETE", "/api/v1/projects/"+p, nil, manager.o()).want(t, 403, "FORBIDDEN")
	e.do("DELETE", "/api/v1/projects/"+p, nil, stranger.o()).want(t, 404, "NOT_FOUND")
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
	d := e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 202, "")
	if d.body["project_name"] != "결제 서비스" || d.body["runs_total"] != float64(2) || d.body["state"] != "running" || d.body["phase"] != "cancelling_runs" {
		t.Fatalf("deletion %s", d.raw)
	}
	// Deliveries stop at once: the webhook configuration goes with the request.
	if _, err := os.Stat(hook); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("webhook configuration kept: %v", err)
	}
	e.do("GET", "/api/v1/projects/"+p, nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/runs/"+queued, nil, owner.o()).want(t, 404, "NOT_FOUND")
	// The paths that would add rows to the project answer not found, never a
	// server error: members, a GitHub delivery (its configuration is gone).
	e.do("GET", "/api/v1/projects/"+p+"/members", nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("PUT", "/api/v1/projects/"+p+"/members/"+stranger.id, map[string]string{"role": "viewer"}, owner.o()).want(t, 404, "NOT_FOUND")
	delivery, err := http.NewRequest("POST", e.hs.URL+"/api/v1/github/webhooks/"+p, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	delivery.Header.Set("Content-Type", "application/json")
	if res, err := http.DefaultClient.Do(delivery); err != nil || res.StatusCode != http.StatusNotFound {
		t.Fatalf("delivery to a project being deleted: %v %v", res, err)
	} else {
		_ = res.Body.Close()
	}
	var status string
	if err := e.pool.QueryRow(context.Background(), "SELECT status FROM runs WHERE id=$1", queued).Scan(&status); err != nil || status != "cancelled" {
		t.Fatalf("queued run %s %v", status, err)
	}
	// Asking again answers the same deletion; the list shows it to the owner only.
	e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 202, "")
	if items := e.do("GET", "/api/v1/project-deletions", nil, owner.o()).want(t, 200, "").body["items"].([]any); len(items) != 1 {
		t.Fatalf("owner deletions %v", items)
	}
	if items := e.do("GET", "/api/v1/project-deletions", nil, manager.o()).want(t, 200, "").body["items"].([]any); len(items) != 0 {
		t.Fatalf("manager deletions %v", items)
	}
	e.do("GET", "/api/v1/project-deletions/"+p, nil, manager.o()).want(t, 404, "NOT_FOUND")
	e.do("POST", "/api/v1/project-deletions/"+p+"/retry", nil, owner.o()).want(t, 409, "CONFLICT")
	done := e.driveDeletion(t, owner, p)
	if done.body["state"] != "completed" || done.body["files_removed"].(float64) < 1 || done.body["files_failed"] != float64(0) || done.body["finished_at"] == nil {
		t.Fatalf("finished deletion %s", done.raw)
	}
	// Only the empty content stays (it frees nothing and many runs share it, as in retention).
	after := artifactFiles(t, e.artifacts)
	delete(after, domain.Digest(nil))
	if len(after) != 0 {
		t.Fatalf("artifact files left: %v", after)
	}
	e.do("GET", "/api/v1/projects/"+p, nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/runs/"+a.runID, nil, owner.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", "/api/v1/projects/"+p+"/audit", nil, owner.o()).want(t, 404, "NOT_FOUND")
	var actions []string
	if err := e.pool.QueryRow(context.Background(), "SELECT array_agg(action ORDER BY id) FROM audit_events WHERE project_id=$1", p).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	want := []string{"project.registered", "project.renamed", "project.archived", "project.unarchived", "project.deletion_requested", "project.deleted"}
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

// TC-363, TC-503: artifact files that cannot be removed fail the deletion
// visibly (failed, artifact_files_not_removed, the count) instead of looking
// finished; the project stays hidden and a retry finishes it once the files
// can go.
func TestDeletionFailsVisiblyWhileFilesStay(t *testing.T) {
	// A read-only directory keeps its files only where permissions bind the
	// owner (not on Windows, not for root).
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions do not stop removal here: NOT executed")
	}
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
	e.do("DELETE", "/api/v1/projects/"+p, nil, owner.o()).want(t, 202, "")
	d := e.driveDeletion(t, owner, p)
	if d.body["state"] != "failed" || d.body["failure_reason"] != "artifact_files_not_removed" || d.body["files_failed"] != float64(len(files)) {
		t.Fatalf("deletion %s, want failed with %d files", d.raw, len(files))
	}
	e.do("GET", "/api/v1/projects/"+p, nil, owner.o()).want(t, 404, "NOT_FOUND")
	for dir := range dirs {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if r := e.do("POST", "/api/v1/project-deletions/"+p+"/retry", nil, owner.o()).want(t, 200, ""); r.body["state"] != "running" || r.body["retries"] != float64(1) {
		t.Fatalf("retry %s", r.raw)
	}
	if d := e.driveDeletion(t, owner, p); d.body["state"] != "completed" {
		t.Fatalf("after retry %s", d.raw)
	}
	left := artifactFiles(t, e.artifacts)
	delete(left, domain.Digest(nil))
	if len(left) != 0 {
		t.Fatalf("artifact files left: %v", left)
	}
}

// driveDeletion runs the deletion loop's passes until the deletion of p
// stops changing (completed, failed or waiting) and answers it as u sees it.
func (e *env) driveDeletion(t *testing.T, u user, p string) resp {
	t.Helper()
	var last resp
	for i := 0; i < 50; i++ {
		e.srv.deletionPass(context.Background())
		last = e.do("GET", "/api/v1/project-deletions/"+p, nil, u.o()).want(t, 200, "")
		if last.body["state"] != "running" || last.body["waiting_reason"] != nil {
			return last
		}
	}
	return last
}

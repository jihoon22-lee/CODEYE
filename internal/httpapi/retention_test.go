package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Periodic retention over HTTP and PostgreSQL (docs/OPERATIONS.md#보존-정리,
// TC-505..TC-508). Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.

// backdate moves every artifact row 40 days back (bypassing the row guards,
// as the store's retention tests do).
func (e *env) backdate() {
	e.t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, q := range []string{"SET LOCAL session_replication_role=replica", "UPDATE artifacts SET created_at=created_at-interval '40 days'"} {
		if _, err := tx.Exec(ctx, q); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		e.t.Fatal(err)
	}
}

// TC-505, TC-508: the default controller sweep counts and removes nothing;
// an apply sweep removes old raw output files and keeps the report; the
// administrator's retention view shows both sweeps and a node's report;
// the node routes release snapshot copies and record sweeps.
func TestControllerRetentionSweep(t *testing.T) {
	e := newEnv(t)
	a := e.driveAttempt("succeeded")
	e.publishRun(a)
	before := artifactFiles(t, e.artifacts)
	e.backdate()
	admin := e.login(e.newAdminAccount("keeper"))
	ctx := context.Background()

	if e.srv.retention.Mode != postgres.RetentionReport {
		t.Fatalf("default mode %q", e.srv.retention.Mode)
	}
	e.srv.controllerSweep(ctx)
	v := e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	c, _ := v.body["controller"].(map[string]any)
	if v.body["mode"] != "report" || c == nil || c["mode"] != "report" || c["outcome"] != "succeeded" || c["candidates"].(float64) < 1 || c["removed"] != float64(0) {
		t.Fatalf("report sweep %s", v.raw)
	}
	if len(artifactFiles(t, e.artifacts)) != len(before) {
		t.Fatal("report mode removed files")
	}
	// The next sweep is due a period later; apply now.
	if _, err := e.pool.Exec(ctx, "UPDATE retention_sweeps SET started_at=started_at-interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	e.srv.retention.Mode = postgres.RetentionApply
	e.srv.controllerSweep(ctx)
	v = e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	c, _ = v.body["controller"].(map[string]any)
	if c == nil || c["mode"] != "apply" || c["outcome"] != "succeeded" || c["removed"].(float64) < 1 || v.body["files_queued"] != float64(0) {
		t.Fatalf("apply sweep %s", v.raw)
	}
	if len(artifactFiles(t, e.artifacts)) >= len(before) {
		t.Fatal("apply removed no file")
	}
	// The report still opens; the run says its raw evidence went.
	e.do("GET", "/api/v1/runs/"+a.runID+"/report?format=json", nil, a.f.user.o()).want(t, 200, "")
	if r := e.do("GET", "/api/v1/runs/"+a.runID, nil, a.f.user.o()).want(t, 200, ""); r.body["raw_evidence_removed_at"] == nil {
		t.Fatalf("run %s", r.raw)
	}

	// Node routes: an unknown digest is released; a sweep is recorded and shown.
	d := strings.Repeat("c", 64)
	rel := e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/snapshot-releases", nodeproto.SnapshotReleaseRequest{ManifestDigests: []string{d}}, a.sec).want(t, 200, "")
	if got, _ := rel.body["released"].([]any); len(got) != 1 || got[0] != d {
		t.Fatalf("release %s", rel.raw)
	}
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/snapshot-releases", nodeproto.SnapshotReleaseRequest{ManifestDigests: []string{"x"}}, a.sec).want(t, 422, "VALIDATION_FAILED")
	now := time.Now().UTC()
	rep := nodeproto.RetentionSweepReport{Mode: "apply", OlderThanSeconds: 30 * 86400, StartedAt: now.Add(-time.Second), FinishedAt: now, Outcome: "succeeded",
		Candidates: 2, CandidateBytes: 20, Removed: 2, RemovedBytes: 20, Detail: map[string]int64{"workspace": 2}}
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/retention-sweeps", rep, a.sec).want(t, 202, "")
	bad := rep
	bad.Mode = "sometimes"
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/retention-sweeps", bad, a.sec).want(t, 422, "VALIDATION_FAILED")
	huge := rep
	huge.OlderThanSeconds = 1 << 62
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/retention-sweeps", huge, a.sec).want(t, 422, "VALIDATION_FAILED")
	// A sweep whose scan was cut short is recorded as such.
	cut := rep
	cut.Mode, cut.Removed, cut.RemovedBytes, cut.More = "report", 0, 0, true
	cut.Detail = map[string]int64{"snapshot": 2, "scan_cut_short": 1}
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/retention-sweeps", cut, a.sec).want(t, 202, "")
	var n int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM retention_sweeps WHERE more AND (detail->>'scan_cut_short')::int=1").Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d cut-short sweeps recorded: %v", n, err)
	}
	e.node("POST", "/api/v1/nodes/"+a.node.NodeID+"/retention-sweeps", rep, a.sec).want(t, 202, "")
	v = e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	nodes, _ := v.body["nodes"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["removed_bytes"] != float64(20) || nodes[0].(map[string]any)["node_id"] != a.node.NodeID {
		t.Fatalf("node sweeps %s", v.raw)
	}
	e.do("GET", "/api/v1/admin/retention", nil, a.f.user.o()).want(t, 403, "FORBIDDEN")
}

// TC-505: report mode is strictly non-destructive: a queue of files an
// earlier apply sweep left stays queued and shown (files_queued), its file
// stays; apply removes it.
func TestReportSweepLeavesTheQueue(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("keeper"))
	ctx := context.Background()
	body := []byte("queued by an earlier apply sweep")
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	file := filepath.Join(e.artifacts, "sha256", sha[:2], sha)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "INSERT INTO retention_files(sha256,size_bytes) VALUES($1,$2)", sha, len(body)); err != nil {
		t.Fatal(err)
	}
	e.srv.retention.Mode = postgres.RetentionReport
	e.srv.controllerSweep(ctx)
	v := e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	c, _ := v.body["controller"].(map[string]any)
	if c == nil || c["mode"] != "report" || c["removed"] != float64(0) || v.body["files_queued"] != float64(1) {
		t.Fatalf("report sweep %s", v.raw)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("report mode removed a queued file: %v", err)
	}
	if _, err := e.pool.Exec(ctx, "UPDATE retention_sweeps SET started_at=started_at-interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	e.srv.retention.Mode = postgres.RetentionApply
	e.srv.controllerSweep(ctx)
	v = e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	if c, _ = v.body["controller"].(map[string]any); c == nil || c["removed"] != float64(1) || v.body["files_queued"] != float64(0) {
		t.Fatalf("apply sweep %s", v.raw)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("apply kept the queued file: %v", err)
	}
}

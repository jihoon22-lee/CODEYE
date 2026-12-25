//go:build codeye_measure && linux

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/reportsvc"
)

// The measurement runner gives this process a private mount namespace.
// Use the normal HTTP store, with only its disposable directory on tmpfs.
func TestMeasureDiskFull(t *testing.T) {
	if os.Getenv("CODEYE_TEST_TMPFS") != "1" {
		t.Skip("run scripts/measure_performance.py disk-full in a private namespace")
	}
	e := newEnv(t)
	dir := e.artifacts
	if err := syscall.Mount("tmpfs", dir, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, "size=2m,mode=0700"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Unmount(dir, 0); err != nil {
			t.Error(err)
		}
	})
	store, err := artifactstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := e.driveAttempt("succeeded")
	ctx := context.Background()
	out, err := e.srv.publisher.PublishRun(ctx, old.runID)
	if err != nil || out != reportsvc.OutcomePublished {
		t.Fatalf("publication %s %v", out, err)
	}
	report := func() []byte {
		return e.do("GET", "/api/v1/runs/"+old.runID+"/report", nil, old.f.user.o()).want(t, 200, "").raw
	}
	before := report()
	e.createRun(old.f.user, old.f.projectID)
	a := e.claimHTTP(old.f, old.node, domain.NewID(), 1)
	a.snapshot()
	body := bytes.Repeat([]byte("d"), 128<<10)
	sha := domain.Digest(body)
	client := domain.NewID()
	upload := func() resp {
		headers := map[string]string{
			nodeproto.HeaderWorkerID:      a.worker,
			nodeproto.HeaderLeaseEpoch:    strconv.Itoa(a.epoch),
			nodeproto.HeaderArtifactRole:  "stdout",
			nodeproto.HeaderContentSHA256: sha,
		}
		return e.node("PUT", a.path()+"/artifacts/"+client, body, nreq{
			secret: a.sec.secret, ctype: "text/plain", header: headers,
		})
	}
	rows := func() int {
		var n int
		if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM artifacts WHERE attempt_id=$1 AND client_artifact_id=$2", a.id, client).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		t.Fatal(err)
	}
	room := int64(stat.Bavail) * stat.Bsize
	if room < 256<<10 || room > 2<<20 {
		t.Fatalf("unexpected tmpfs capacity: %d", room)
	}
	fill := filepath.Join(dir, "fill")
	if err := os.WriteFile(fill, make([]byte, room-(64<<10)), 0600); err != nil {
		t.Fatal(err)
	}
	if k, err := store.Put(bytes.NewReader(body), sha, int64(len(body))); k != "" || !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("expected ENOSPC, got %q %v", k, err)
	}
	failed := upload().want(t, 503, "UNAVAILABLE")
	if failed.body["error"].(map[string]any)["retryable"] != true {
		t.Fatal("failed write cannot be retried")
	}
	temps, err := os.ReadDir(filepath.Join(dir, "tmp"))
	recorded := rows()
	if err != nil || len(temps) != 0 || recorded != 0 {
		t.Fatalf("partial file or row: %v %d %v", temps, recorded, err)
	}
	final := filepath.Join(dir, artifactstore.Key(sha))
	if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no file at final key: %v", err)
	}
	if !bytes.Equal(before, report()) {
		t.Fatal("existing report changed during ENOSPC")
	}
	if err := os.Remove(fill); err != nil {
		t.Fatal(err)
	}
	one := upload().want(t, 201, "")
	two := upload().want(t, 201, "")
	count := rows()
	id, _ := one.body["artifact_id"].(string)
	if count != 1 || !domain.ValidID(id) || id != two.body["artifact_id"] {
		t.Fatalf("expected one artifact after retry, got %d rows", count)
	}
	saved, err := os.ReadFile(final)
	if err != nil || !bytes.Equal(saved, body) || !bytes.Equal(before, report()) {
		t.Fatal("artifact or report changed after retry")
	}
	raw, _ := json.Marshal(map[string]any{
		"capacity": int64(stat.Blocks) * stat.Bsize, "bytes": len(body),
		"error": "ENOSPC", "status": failed.status, "rows": recorded, "temps": len(temps),
		"retry": one.status, "replay": two.status, "afterRows": count, "reportPreserved": true,
	})
	fmt.Println("MEASURE", string(raw))
}

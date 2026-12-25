//go:build codeye_measure && linux

package backup

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TestMeasureBackup uses two empty databases and real files. Charge the
// preflight verification to restore, but not fixture generation or startup.
func TestMeasureBackup(t *testing.T) {
	gib, err := strconv.Atoi(os.Getenv("CODEYE_TEST_BACKUP_GIB"))
	if err != nil || (gib != 1 && gib != 10) {
		t.Skip("use scripts/measure_performance.py backup --gib 1 or 10")
	}
	bin := pgBin(t)
	ctx := t.Context()
	dir := t.TempDir()
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		t.Fatal(err)
	}
	if fs.Bavail*uint64(fs.Bsize) < uint64(3*gib+1)<<30 {
		t.Fatalf("need at least %d GiB free for source, backup, restored files and database", 3*gib+1)
	}
	srcURL, dstURL := freshDatabase(t, "source"), freshDatabase(t, "target")
	if err := postgres.Migrate(ctx, srcURL); err != nil {
		t.Fatal(err)
	}
	src, dst := open(t, srcURL), open(t, dstURL)
	store, archive, target := filepath.Join(dir, "source"), filepath.Join(dir, "backup"), filepath.Join(dir, "target")
	w := seed(t, src, store)
	n := node{t: t, s: src, art: must(artifactstore.Open(store)), id: w.node, root: w.root, workers: w.workers}
	const chunk = 16 << 20
	count := gib * (1 << 30 / chunk)
	data := make([]byte, chunk)
	rnd := rand.New(rand.NewPCG(1, 4))
	for i := 0; i < len(data); i += 8 {
		binary.LittleEndian.PutUint64(data[i:], rnd.Uint64())
	}
	renew := time.Now()
	for i := range count {
		if !time.Now().Before(renew) {
			if must(src.RenewAttempt(ctx, w.node, w.inflightOwner)).CancelRequested {
				t.Fatal("unexpected cancellation")
			}
			renew = time.Now().Add(15 * time.Second)
		}
		// Give every artifact a different storage key.
		binary.LittleEndian.PutUint64(data, uint64(i))
		n.upload(w.inflightOwner, "other", data)
	}
	began := time.Now()
	m, err := Create(ctx, src, Options{DatabaseURL: srcURL, PostgresBinDir: bin, ArtifactDir: store, Output: archive, AdminUserID: w.owner})
	if err != nil {
		t.Fatal(err)
	}
	copied := time.Now()
	if m.Artifacts.Count != count+4 || m.Artifacts.Bytes < int64(gib)<<30 {
		t.Fatal("unexpected backup size")
	}
	v, err := Verify(archive)
	if err != nil {
		t.Fatal(err)
	}
	verified := time.Now()
	rep, err := Restore(ctx, dst, v, RestoreOptions{DatabaseURL: dstURL, PostgresBinDir: bin, ArtifactDir: target})
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now()
	if rep.Blobs != m.Artifacts.Count || rep.Rows["artifacts"] != int64(rep.Blobs) || rep.Fence.NodesRevoked != 1 ||
		rep.Fence.AttemptsFenced != 1 || rep.Fence.SessionsRevoked != 1 ||
		!bytes.Equal(must(dst.GetReport(ctx, w.owner, w.published, 1)).Body, w.reportBody) {
		t.Fatal("restored data or fencing changed")
	}
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	line, err := json.Marshal(map[string]any{
		"gib": gib, "artifacts": rep.Blobs, "bytes": m.Artifacts.Bytes,
		"backupMs": ms(copied.Sub(began)), "verifyMs": ms(verified.Sub(copied)), "restoreMs": ms(finished.Sub(copied)),
		"reportEqual": true, "fenced": rep.Fence.AttemptsFenced,
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("MEASURE", string(line))
}

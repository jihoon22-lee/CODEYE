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

	"github.com/jackc/pgx/v5"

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
	history := os.Getenv("CODEYE_TEST_BACKUP_EVENTS") == "1"
	bin := pgBin(t)
	ctx := t.Context()
	dir := t.TempDir()
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		t.Fatal(err)
	}
	space := 3*gib + 1
	if history {
		// Even the small sample can trigger a full WAL checkpoint and index build.
		space = max(6, space)
	}
	if fs.Bavail*uint64(fs.Bsize) < uint64(space)<<30 {
		t.Fatalf("need at least %d GiB free for source, backup, restored files and database", space)
	}
	srcURL, dstURL := freshDatabase(t, "source"), freshDatabase(t, "target")
	if err := postgres.Migrate(ctx, srcURL); err != nil {
		t.Fatal(err)
	}
	src := open(t, srcURL)
	store, archive, target := filepath.Join(dir, "source"), filepath.Join(dir, "backup"), filepath.Join(dir, "target")
	w := seed(t, src, store)
	renew := time.Now()
	keepAlive := func() {
		if time.Now().Before(renew) {
			return
		}
		if must(src.RenewAttempt(ctx, w.node, w.inflightOwner)).CancelRequested {
			t.Fatal("unexpected cancellation")
		}
		renew = time.Now().Add(15 * time.Second)
	}
	var size historyFixture
	var compression, lsn string
	count := 4
	if history {
		compression = restoreCompression(t, dstURL)
		size = seedBackupHistory(t, srcURL, w.published, gib, keepAlive)
	} else {
		count += seedBackupFiles(t, src, store, w, gib, keepAlive)
	}
	dst := open(t, dstURL)
	began := time.Now()
	m, err := Create(ctx, src, Options{DatabaseURL: srcURL, PostgresBinDir: bin, ArtifactDir: store, Output: archive, AdminUserID: w.owner})
	if err != nil {
		t.Fatal(err)
	}
	copied := time.Now()
	if m.Artifacts.Count != count || (!history && m.Artifacts.Bytes < int64(gib)<<30) {
		t.Fatal("unexpected backup size")
	}
	if history {
		if m.Rows["runs"] != size.runs || m.Rows["events"] != size.events || size.bytes < int64(gib)<<30 {
			t.Fatal("unexpected event history size")
		}
		lsn = scalar[string](t, srcURL, "SELECT pg_current_wal_insert_lsn()::text")
	}
	restoring := time.Now()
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
	var wal int64
	if history {
		// The WAL positions belong to the whole test cluster, including any
		// background work on the source database during the restore.
		wal = scalar[int64](t, dstURL, "SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(),$1)::bigint", lsn)
	}
	if rep.Blobs != m.Artifacts.Count || rep.Rows["artifacts"] != int64(rep.Blobs) || rep.Fence.NodesRevoked != 1 ||
		rep.Fence.AttemptsFenced != 1 || rep.Fence.SessionsRevoked != 1 ||
		!bytes.Equal(must(dst.GetReport(ctx, w.owner, w.published, 1)).Body, w.reportBody) {
		t.Fatal("restored data or fencing changed")
	}
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	sample := map[string]any{
		"gib": gib, "artifacts": rep.Blobs, "bytes": m.Artifacts.Bytes,
		"backupMs": ms(copied.Sub(began)), "verifyMs": ms(verified.Sub(restoring)), "restoreMs": ms(finished.Sub(restoring)),
		"reportEqual": true, "fenced": rep.Fence.AttemptsFenced,
	}
	if history {
		// Check actual payload data in the last batch as well as the manifest counts.
		last := "older" + strconv.Itoa(historyBatchesPerGiB*gib*250)
		if rep.Rows["events"] != size.events || rep.Rows["runs"] != size.runs || !scalar[bool](t, dstURL, `SELECT EXISTS (
			SELECT 1 FROM runs r JOIN events e ON r.id=e.run_id
			WHERE r.project_id=$1 AND r.idempotency_key=$2 AND e.sequence=104
			  AND e.type='task.status' AND e.payload->>'record_status'='done')`, w.project, last) {
			t.Fatal("restored event history changed")
		}
		sample["runs"], sample["events"], sample["eventBytes"] = rep.Rows["runs"], rep.Rows["events"], size.bytes
		sample["seedMs"], sample["slowestBatchMs"] = ms(size.elapsed), ms(size.slowestBatch)
		sample["dumpBytes"], sample["walCompression"], sample["clusterWalBytes"] = m.Database.Size, compression, wal
	}
	line, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("MEASURE", string(line))
}

func seedBackupFiles(t *testing.T, src *postgres.Store, store string, w world, gib int, keepAlive func()) int {
	n := node{t: t, s: src, art: must(artifactstore.Open(store)), id: w.node, root: w.root, workers: w.workers}
	const chunk = 16 << 20
	count := gib * (1 << 30 / chunk)
	data := make([]byte, chunk)
	rnd := rand.New(rand.NewPCG(1, 4))
	for i := 0; i < len(data); i += 8 {
		binary.LittleEndian.PutUint64(data[i:], rnd.Uint64())
	}
	for i := range count {
		keepAlive()
		// Give every artifact a different storage key.
		binary.LittleEndian.PutUint64(data, uint64(i))
		n.upload(w.inflightOwner, "other", data)
	}
	return count
}

const historyBatchesPerGiB = 90

type historyFixture struct {
	runs, events, bytes   int64
	elapsed, slowestBatch time.Duration
}

func seedBackupHistory(t *testing.T, dsn, source string, gib int, keepAlive func()) historyFixture {
	t.Helper()
	// Seed through a separate connection using the test cluster's defaults.
	// An insert can span a long checkpoint. The test deadline covers setup.
	// Close this connection before timing the real backup and restore.
	ctx := t.Context()
	conn := must(pgx.Connect(ctx, dsn))
	defer conn.Close(ctx)
	start := time.Now()
	var h historyFixture
	if err := conn.QueryRow(ctx, "SELECT (SELECT count(*) FROM runs), (SELECT count(*) FROM events)").Scan(&h.runs, &h.events); err != nil {
		t.Fatal(err)
	}
	// The inserted history costs about 1 GiB per 90 batches on PostgreSQL 18.
	// Record the actual size, including indexes, on the server under test.
	for batch := range historyBatchesPerGiB * gib {
		keepAlive()
		began := time.Now()
		if err := postgres.SeedEventHistoryBatch(ctx, conn, source, batch); err != nil {
			t.Fatal(err)
		}
		h.slowestBatch = max(h.slowestBatch, time.Since(began))
		h.runs += 250
		h.events += 250 * 154
	}
	if err := conn.QueryRow(ctx, "SELECT pg_total_relation_size('events')").Scan(&h.bytes); err != nil {
		t.Fatal(err)
	}
	h.elapsed = time.Since(start)
	return h
}

// Only the newly created restore database may differ from the cluster
// default. Reconnect to check the setting inherited by new sessions.
func restoreCompression(t *testing.T, dsn string) string {
	t.Helper()
	zstd := os.Getenv("CODEYE_TEST_RESTORE_ZSTD") == "1"
	if zstd {
		name := must(pgx.ParseConfig(dsn)).Database
		exec1(t, dsn, "ALTER DATABASE "+pgx.Identifier{name}.Sanitize()+" SET wal_compression = 'zstd'")
	}
	method := scalar[string](t, dsn, "SHOW wal_compression")
	if zstd && method != "zstd" {
		t.Fatal("zstd WAL compression was not applied")
	}
	return method
}

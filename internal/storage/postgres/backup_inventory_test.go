package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/migrations"
)

// TC-32: use the same physical connection before and after the snapshot.
// A long scan must not lengthen the next HTTP query on a pooled connection.
func TestBackupInventoryTimeoutIsLocal(t *testing.T) {
	s := testStore(t)
	ctx, _, _, _ := seed(t, s)
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	check := func(want string) {
		t.Helper()
		var statement, lock string
		err := conn.QueryRow(ctx, "SELECT current_setting('statement_timeout'), current_setting('lock_timeout')").Scan(&statement, &lock)
		if err != nil || statement != want || lock != "5s" {
			t.Fatalf("statement %q, lock %q, want %q and 5s, error %v", statement, lock, want, err)
		}
	}
	check("15s")
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	version, err := migrations.Inspect(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	_, counts, err := backupInventory(ctx, tx, version)
	if err != nil || len(counts) != len(countedTables) || counts["runs"] != 1 || counts["events"] != 1 {
		t.Fatalf("counts %v, error %v", counts, err)
	}
	check("5min")
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	check("15s")
}

// Lock a table late in the count order. Earlier totals must not escape
// after a cancellation, and the next read must still see the entire set.
func TestBackupInventoryHonorsCancellation(t *testing.T) {
	s := testStore(t)
	ctx, _, _, _ := seed(t, s)
	writer, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback(ctx)
	if _, err := writer.Exec(ctx, "LOCK TABLE events IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	reader, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback(ctx)
	version, err := migrations.Inspect(ctx, reader)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	blobs, counts, err := backupInventory(short, reader, version)
	if !errors.Is(err, context.DeadlineExceeded) || blobs != nil || counts != nil {
		t.Fatalf("cancelled scan returned %d blobs and %d counts, error %v", len(blobs), len(counts), err)
	}
	if err := writer.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadRestoredState(ctx)
	if err != nil || len(st.Rows) != len(countedTables) || st.Rows["events"] != 1 {
		t.Fatalf("incomplete inventory after cancellation: %v, %v", st.Rows, err)
	}
}

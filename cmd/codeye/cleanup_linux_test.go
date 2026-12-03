//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
	"golang.org/x/sys/unix"
)

// journalOf writes the records of finished attempts (id: cleanup state)
// into the agent journal of state.
func journalOf(t *testing.T, state string, attempts map[string]string) {
	t.Helper()
	j, err := agent.OpenJournal(filepath.Join(state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	for id, cleanup := range attempts {
		for _, r := range []agent.Record{{Kind: agent.RecAttemptAssigned, AttemptID: id, WorkerID: domain.NewID(), RunID: domain.NewID(), Epoch: 1},
			{Kind: agent.RecAttemptDone, AttemptID: id, Outcome: "failed", CleanupState: cleanup}} {
			if err := j.Append(r); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TC-248: while an agent holds its state lock, a running attempt may work
// inside an old snapshot copy, so cleanup keeps every snapshot copy (and
// says so) but still removes a workspace the journal shows confirmed. A
// workspace the journal does not know is kept and listed with its reason.
func TestCleanupKeepsSnapshotsWhileTheAgentRuns(t *testing.T) {
	state := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	done := domain.NewID()
	journalOf(t, state, map[string]string{done: "confirmed"})
	for _, name := range []string{"acquire-1", "ws-" + done, "ws-" + domain.NewID()} {
		dir := filepath.Join(state, "data", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := os.OpenFile(filepath.Join(state, "agent.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"cleanup", "--agent-state-dir", state, "--older-than", "1d", "--apply", "--format", "json"}, &out, &errb); code != 0 {
		t.Fatalf("apply %d %s", code, errb.String())
	}
	var rep cleanupReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.NodeData.Entries) != 1 || rep.NodeData.Entries[0].Kind != "workspace" || len(rep.Notes) == 0 ||
		len(rep.NodeData.Kept) != 1 || rep.NodeData.Kept[0].Kept != "unknown" {
		t.Fatalf("report %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(state, "data", "acquire-1")); err != nil {
		t.Fatal("a snapshot copy was removed while the agent runs")
	}
	if _, err := os.Stat(rep.NodeData.Kept[0].Path); err != nil {
		t.Fatal("the unknown workspace was removed")
	}
	if _, err := os.Stat(filepath.Join(state, "data", "ws-"+done)); !os.IsNotExist(err) {
		t.Fatal("the finished workspace was kept")
	}
}

// TC-568: cleanup lists the project Go build caches unused for the age and
// removes them only while the agent is stopped (only the running agent
// knows which projects' attempts use theirs); a recent one stays.
func TestCleanupGoBuildCaches(t *testing.T) {
	state := t.TempDir()
	journalOf(t, state, map[string]string{})
	root := filepath.Join(state, "cache", "go-build")
	key := gobuildcache.ToolsKey("")
	oldID, newID := domain.NewID(), domain.NewID()
	for _, id := range []string{oldID, newID} {
		if _, err := gobuildcache.Prepare(context.Background(), root, id, key); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(root, oldID, "last-used"), old, old); err != nil {
		t.Fatal(err)
	}
	cleanup := func() cleanupReport {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"cleanup", "--agent-state-dir", state, "--older-than", "1d", "--apply", "--format", "json"}, &out, &errb); code != 0 {
			t.Fatalf("apply %d %s", code, errb.String())
		}
		var rep cleanupReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	lock, err := os.OpenFile(filepath.Join(state, "agent.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if rep := cleanup(); len(rep.NodeData.Entries) != 0 || len(rep.Notes) == 0 {
		t.Fatalf("while the agent runs: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(root, oldID)); err != nil {
		t.Fatal("removed while the agent runs")
	}
	lock.Close()
	rep := cleanup()
	if len(rep.NodeData.Entries) != 1 || rep.NodeData.Entries[0].Kind != "go_build_cache" || rep.NodeData.Removed != 1 {
		t.Fatalf("stopped agent: %+v", rep.NodeData)
	}
	if _, err := os.Stat(filepath.Join(root, oldID)); !os.IsNotExist(err) {
		t.Fatal("old cache kept")
	}
	if _, err := os.Stat(filepath.Join(root, newID)); err != nil {
		t.Fatal("recent cache removed")
	}
}

// TC-248: cleanup --apply removes nothing it cannot show finished and
// confirmed. With an attempt awaiting the operator, its working copy and
// the snapshot copies (where a first attempt worked) stay; without a
// journal every working copy stays. All are listed as kept with their
// reason. (Retired directories are scanned only for a service
// configuration; their rule is tested with the agent's sweep.)
func TestCleanupKeepsWhatAwaitsTheOperator(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "agent")
	old := time.Now().Add(-48 * time.Hour)
	waiting := domain.NewID()
	mk := func(dir string) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mk(state)
	journalOf(t, state, map[string]string{waiting: "uncertain"})
	dirs := []string{filepath.Join(state, "data", "acquire-1"), filepath.Join(state, "data", "ws-"+waiting)}
	for _, d := range dirs {
		mk(d)
	}
	for _, d := range dirs {
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"cleanup", "--agent-state-dir", state, "--older-than", "1d", "--apply", "--format", "json"}, &out, &errb); code != 0 {
		t.Fatalf("apply %d %s", code, errb.String())
	}
	var rep cleanupReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.NodeData.Entries) != 0 || len(rep.NodeData.Kept) != 2 {
		t.Fatalf("report %s", out.String())
	}
	for _, e := range rep.NodeData.Kept {
		if e.Kept != "awaiting_operator" {
			t.Fatalf("report %s", out.String())
		}
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("%s was removed", d)
		}
	}
	// Without a journal every working copy is kept (unknown).
	if err := os.Remove(filepath.Join(state, "journal.jsonl")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run(context.Background(), []string{"cleanup", "--agent-state-dir", state, "--older-than", "1d", "--apply", "--format", "json"}, &out, &errb); code != 0 {
		t.Fatalf("apply %d %s", code, errb.String())
	}
	if _, err := os.Stat(dirs[1]); err != nil {
		t.Fatalf("without a journal the working copy was removed: %s", out.String())
	}
}

// TC-248: cleanup --apply removes the queued artifact files (retention_files)
// under the file lock; a file it cannot remove stays queued (not lost with
// its rows already marked) and a later cleanup --apply removes it.
func TestCleanupRetriesQueuedArtifactFiles(t *testing.T) {
	pool, _ := isolatedStore(t)
	ctx := context.Background()
	store, err := openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := t.TempDir()
	body := []byte("raw output whose rows were marked removed")
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	file := filepath.Join(dir, filepath.FromSlash(artifactstore.Key(sha)))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO retention_files(sha256,size_bytes) VALUES($1,$2)", sha, len(body)); err != nil {
		t.Fatal(err)
	}
	queued := func() int {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM retention_files").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The file's directory is read-only: removal fails, the file stays queued.
	if err := os.Chmod(filepath.Dir(file), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(file), 0o700) })
	var rep cleanupReport
	if code := cleanArtifacts(ctx, store, dir, 30*24*time.Hour, true, &rep, io.Discard); code != 1 || rep.Artifacts.FailedFiles != 1 || queued() != 1 {
		t.Fatalf("failing removal: code %d %+v queued %d", code, rep.Artifacts, queued())
	}
	if err := os.Chmod(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	rep = cleanupReport{}
	if code := cleanArtifacts(ctx, store, dir, 30*24*time.Hour, true, &rep, io.Discard); code != 0 || rep.Artifacts.DeletedFiles != 1 || queued() != 0 {
		t.Fatalf("later cleanup: code %d %+v queued %d", code, rep.Artifacts, queued())
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the queued file is still there: %v", err)
	}
}

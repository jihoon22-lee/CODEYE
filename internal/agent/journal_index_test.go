package agent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The live index still identifies a past claim. A read-only inspection
// must find the original process identities until disk compaction.
func TestJournalReleasesConfirmedProcesses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if j != nil {
			_ = j.Close()
		}
	}()
	const id = "released"
	appendRecord := func(r Record) {
		t.Helper()
		r.AttemptID = id
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	appendRecord(Record{Kind: RecAttemptAssigned, WorkerID: "worker", RunID: "run", Epoch: 3})
	appendRecord(Record{Kind: RecIntent, Intent: "task_exec_started", TaskKey: "test", Ordinal: 1})
	appendRecord(Record{Kind: RecProcessStarted, TaskKey: "test", Ordinal: 1, PID: 9, PGID: 9, StartTime: 18})
	appendRecord(Record{Kind: RecProcessEnded, TaskKey: "test", Ordinal: 1, PID: 9, StartTime: 18, Cleanup: "confirmed"})
	appendRecord(Record{Kind: RecCleanupPending, WorkerID: "worker", Epoch: 3, CleanupState: "confirmed"})
	done := Record{Kind: RecAttemptDone, AttemptID: id, Outcome: "rejected", CleanupState: "confirmed"}
	refused := errors.New("write failed")
	j.beforeAppend = func(Record) error { return refused }
	if err := j.Append(done); !errors.Is(err, refused) || j.Attempts[id].Done || len(j.Attempts[id].Procs) != 1 {
		t.Fatal("failed completion lost its process")
	}
	j.beforeAppend = nil
	appendRecord(done)
	check := func() {
		t.Helper()
		a := j.Attempts[id]
		if a == nil || a.ID != id || a.WorkerID != "worker" || a.RunID != "run" || a.Epoch != 3 || a.Outcome != "rejected" || a.KeepsWorkspace() || j.Pending[id] == nil {
			t.Fatalf("attempt or pending cleanup changed: %+v", a)
		}
		if a.Procs != nil {
			t.Errorf("retained the process map for a confirmed attempt (%d entries)", len(a.Procs))
		}
	}
	check()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := ReadJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := read.Attempts[id].Procs[1]; p == nil || !p.Started || !p.Ended || p.PID != 9 || p.StartTime != 18 || p.Cleanup != "confirmed" {
		t.Fatalf("diagnostic read lost the process: %+v", p)
	}
	j, err = OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.MkdirAll(filepath.Join(dir, "data", "ws-"+id), 0700); err != nil {
		t.Fatal(err)
	}
	if err := j.Compact(); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j, err = OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	check()
	// Later process evidence must not panic or disappear even after a
	// successful end. An uncertain record protects the workspace again.
	appendRecord(Record{Kind: RecProcessEnded, TaskKey: "late", Ordinal: 2, Cleanup: "uncertain"})
	if a := j.Attempts[id]; !a.KeepsWorkspace() || a.Procs[2] == nil {
		t.Fatal("late uncertainty was lost")
	}
}

func TestJournalKeepsProcessDetailsForRecovery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		extra   []Record
		cleanup string
	}{
		{"running", nil, ""},
		{"attempt uncertain", nil, "uncertain"},
		{"process still open", []Record{{Kind: RecIntent, Intent: "task_exec_started", Ordinal: 2}}, "confirmed"},
		{"process uncertain", []Record{{Kind: RecProcessEnded, Ordinal: 2, Cleanup: "uncertain"}}, "confirmed"},
		{"unknown process end", []Record{{Kind: RecProcessEnded, Ordinal: 2}}, "confirmed"},
		{"source open", []Record{{Kind: RecIntent, Intent: "source_acquire_started"}}, "confirmed"},
		{"source uncertain", []Record{{Kind: RecIntent, Intent: "source_acquire_done", Result: "recovery_required"}}, "confirmed"},
		{"torn", []Record{{Kind: RecIntent, Intent: "journal_torn"}}, "confirmed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "journal.jsonl")
			j, err := OpenJournal(path)
			if err != nil {
				t.Fatal(err)
			}
			defer j.Close()
			entries := []Record{
				{Kind: RecAttemptAssigned, WorkerID: "worker", RunID: "run", Epoch: 1},
				{Kind: RecProcessStarted, Ordinal: 1, PID: 9, StartTime: 18},
				{Kind: RecProcessEnded, Ordinal: 1, PID: 9, StartTime: 18, Cleanup: "confirmed"},
			}
			entries = append(entries, tc.extra...)
			if tc.cleanup != "" {
				entries = append(entries, Record{Kind: RecAttemptDone, CleanupState: tc.cleanup})
			}
			for _, r := range entries {
				r.AttemptID = "pending"
				if err := j.Append(r); err != nil {
					t.Fatal(err)
				}
			}
			if p := j.Attempts["pending"].Procs[1]; p == nil || p.PID != 9 || !p.Ended {
				t.Fatal("journal lost a process needed for recovery")
			}
		})
	}
}

// A leftover file can be writable but unreadable. The next accepted
// intent must survive reopening the path the agent will actually use.
func TestJournalCompactionRetainsSubsequentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if err = j.Append(Record{Kind: RecAttemptAssigned, AttemptID: "a", WorkerID: "w", Epoch: 2, RunID: "r"}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+".tmp", nil, 0200); err != nil {
		t.Fatal(err)
	}
	if err = j.Compact(); err != nil {
		t.Fatal(err)
	}
	if err = j.Append(Record{Kind: RecIntent, AttemptID: "a", Intent: "task_exec_started", TaskKey: "test", Ordinal: 1}); err != nil {
		t.Fatal(err)
	}
	if err = j.Close(); err != nil {
		t.Fatal(err)
	}
	if err = j.Compact(); !errors.Is(err, errJournalClosed) {
		t.Fatalf("compact after close: %v", err)
	}
	read, err := ReadJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if a := read.Attempts["a"]; a == nil || a.WorkerID != "w" || a.Procs[1] == nil || a.Procs[1].TaskKey != "test" {
		t.Fatal("new intent or original assignment lost on reopen")
	}
}

func TestJournalReplacementFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	// A failed rename leaves the old path authoritative.
	j.Torn = true
	j.With(func(j *Journal) { err = j.replaceFile(filepath.Join(dir, "missing")) })
	if err == nil || errors.Is(err, errJournalClosed) || !j.Torn {
		t.Fatalf("expected recoverable replacement error, got %v", err)
	}
	if err = j.Append(Record{Kind: RecAttemptAssigned, AttemptID: "a", WorkerID: "w", Epoch: 2}); err != nil {
		t.Fatal(err)
	}
	read, err := ReadJournal(path)
	if err != nil || read.Attempts["a"] == nil {
		t.Fatalf("old path no longer usable: %v", err)
	}
	// If the path itself becomes unavailable, never acknowledge another
	// record on a handle which no longer corresponds to that path.
	j.path = filepath.Join(dir, "blocked")
	if err = os.Mkdir(j.path, 0700); err != nil {
		t.Fatal(err)
	}
	if err = j.Compact(); !errors.Is(err, errJournalClosed) {
		t.Fatalf("reopen: %v", err)
	}
	if err = j.Append(Record{Kind: RecAttemptDone, AttemptID: "a", CleanupState: "confirmed"}); !errors.Is(err, errJournalClosed) || j.Attempts["a"].Done {
		t.Fatalf("accepted write after reopen failure: %v", err)
	}
}

//go:build linux

package agent

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-1177: the journal keeps a process end's cleanup notes, reads an older
// record without them as "not recorded", and keeps both (and an uncertain
// source acquisition) through compaction. journalCleanup turns them into the
// complete request's notes with the task key.
func TestJournalCarriesCleanupNotes(t *testing.T) {
	id, worker := domain.NewID(), domain.NewID()
	recs := []Record{
		assigned(id, worker),
		{Kind: RecIntent, AttemptID: id, Intent: "source_acquire_started"},
		{Kind: RecIntent, AttemptID: id, Intent: "source_acquire_done", Result: "recovery_required"},
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "review.verify.t002", Ordinal: 1},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "review.verify.t002", Ordinal: 1, PID: 4242, StartTime: 9},
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "review.verify.t002", Ordinal: 1, PID: 4242, StartTime: 9, Cleanup: "uncertain", CleanupNotes: []string{"escaped_descendant_alive"}},
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "go.vet", Ordinal: 2},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "go.vet", Ordinal: 2, PID: 4343, StartTime: 9},
		// A record written before notes existed.
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "go.vet", Ordinal: 2, PID: 4343, StartTime: 9, Cleanup: "uncertain"},
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "go.build", Ordinal: 3},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "go.build", Ordinal: 3, PID: 4444, StartTime: 9},
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "go.test", Ordinal: 4},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "go.test", Ordinal: 4, PID: 4545, StartTime: 9},
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "go.test", Ordinal: 4, PID: 4545, StartTime: 9, Cleanup: "confirmed"},
	}
	j, path := journalWith(t, recs...)
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"cleanup_notes":["escaped_descendant_alive"]`) || strings.Count(string(raw), "cleanup_notes") != 1 {
		t.Fatalf("journal lines %s %v", raw, err)
	}
	want := []nodeproto.CleanupNote{
		{Code: nodeproto.CleanupNoteSourceAcquireUncertain},
		{TaskKey: "go.build", Code: nodeproto.CleanupNoteProcessEndNotRecorded},
		{TaskKey: "go.vet", Code: nodeproto.CleanupNoteNotRecorded},
		{TaskKey: "review.verify.t002", Code: "escaped_descendant_alive"},
	}
	check := func(stage string) {
		t.Helper()
		ag := &Agent{journal: j}
		uncertain, notes := ag.journalCleanup(id)
		if !uncertain || !slices.Equal(notes, want) {
			t.Fatalf("%s: uncertain=%v notes=%+v", stage, uncertain, notes)
		}
	}
	check("replayed")
	if err := j.Compact(); err != nil {
		t.Fatal(err)
	}
	check("compacted")
	j.Close()
	if j, err = OpenJournal(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	check("reopened")

	clean := domain.NewID()
	_ = j.Append(assigned(clean, worker))
	_ = j.Append(Record{Kind: RecIntent, AttemptID: clean, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1})
	_ = j.Append(Record{Kind: RecProcessEnded, AttemptID: clean, TaskKey: "t", Ordinal: 1, Cleanup: "confirmed"})
	if uncertain, notes := (&Agent{journal: j}).journalCleanup(clean); uncertain || notes != nil {
		t.Fatalf("clean attempt: uncertain=%v notes=%+v", uncertain, notes)
	}
}

// TC-1177: a worker's unknown or repeated code is dropped before the
// journal, never refused.
func TestKnownCleanupNotes(t *testing.T) {
	got := knownCleanupNotes([]string{"proc_scan_failed", "free text", "proc_scan_failed", "output_pipe_held_open"})
	if !slices.Equal(got, []string{"proc_scan_failed", "output_pipe_held_open"}) {
		t.Fatalf("kept %v", got)
	}
	if knownCleanupNotes(nil) != nil || knownCleanupNotes([]string{"nope"}) != nil {
		t.Fatal("nothing known must be nil")
	}
}

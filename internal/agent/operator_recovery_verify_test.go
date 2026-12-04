//go:build linux

package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// journalWith opens a journal in a temporary directory holding recs.
func journalWith(t *testing.T, recs ...Record) (*Journal, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	for _, r := range recs {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	return j, path
}

func offerFor(j *Journal, id, node string) nodeproto.OperatorRecovery {
	a := j.Attempts[id]
	return nodeproto.OperatorRecovery{AttemptID: id, NodeID: node, WorkerID: a.WorkerID, LeaseEpoch: a.Epoch}
}

func assigned(id, worker string) Record {
	return Record{Kind: RecAttemptAssigned, AttemptID: id, WorkerID: worker, RunID: domain.NewID(), Epoch: 1}
}

func done(id string) Record {
	return Record{Kind: RecAttemptDone, AttemptID: id, Outcome: "failed", CleanupState: "uncertain"}
}

// workerOf journals worker as the process pid (alive, or recorded gone).
func workerOf(worker string, pid int) Record {
	ident, err := procid.Read(pid)
	if err != nil {
		return Record{Kind: RecWorkerStarted, WorkerID: worker, PID: pid, StartTime: 1, PGID: pid}
	}
	return Record{Kind: RecWorkerStarted, WorkerID: worker, PID: pid, StartTime: ident.StartTime, PGID: ident.PGID}
}

// TC-700: the node acknowledges only what it can verify. An attempt that
// ended uncertain with a task start that has no process identity, an open
// source acquisition, no record of its worker (or nothing at all to check), a
// torn journal, or a worker with no exit record that is still alive is not
// closed by a plain offer: the answer is unverifiable (or processes alive)
// with a precise code, the journal is untouched and the protection stays.
// Identified tasks do not make an attempt with an unidentified one verified.
func TestOperatorRecoveryAnswersOnlyWhatItCanVerify(t *testing.T) {
	node := domain.NewID()
	gonePID, goneStart, gonePGID := ranProcess(t)
	goneTask := func(id string, ord int) []Record {
		return []Record{
			{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: ord},
			{Kind: RecProcessStarted, AttemptID: id, TaskKey: "t", Ordinal: ord, PID: gonePID, StartTime: goneStart, PGID: gonePGID, Containment: "process_group"},
			{Kind: RecProcessEnded, AttemptID: id, TaskKey: "t", Ordinal: ord, Cleanup: "uncertain"},
		}
	}
	cases := []struct {
		name  string
		build func(id, worker string) []Record
		state string
		code  string
	}{
		{"task start without an identity", func(id, w string) []Record {
			return []Record{workerOf(w, gonePID), assigned(id, w), {Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1}, done(id)}
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoveryIdentityMissing},
		{"identified and unidentified tasks mixed", func(id, w string) []Record {
			r := append([]Record{workerOf(w, gonePID), assigned(id, w)}, goneTask(id, 1)...)
			r = append(r, Record{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "u", Ordinal: 2})
			return append(r, done(id))
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoveryIdentityMissing},
		{"source acquisition never finished", func(id, w string) []Record {
			r := []Record{workerOf(w, gonePID), assigned(id, w), {Kind: RecIntent, AttemptID: id, Intent: "source_acquire_started"}}
			return append(append(r, goneTask(id, 1)...), done(id))
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoverySourceOpen},
		{"nothing recorded to check", func(id, w string) []Record {
			return []Record{assigned(id, w), done(id)}
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoveryNothingToCheck},
		{"tasks verified but the worker was not recorded", func(id, w string) []Record {
			return append(append([]Record{assigned(id, w)}, goneTask(id, 1)...), done(id))
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoveryIdentityMissing},
		{"attempt still running", func(id, w string) []Record {
			return []Record{workerOf(w, gonePID), assigned(id, w)}
		}, nodeproto.RecoveryUnverifiable, nodeproto.RecoveryNotFinished},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, worker := domain.NewID(), domain.NewID()
			j, _ := journalWith(t, c.build(id, worker)...)
			res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil)
			if res.State != c.state || res.Code != c.code || res.Verification != "" || j.Attempts[id].OperatorConfirmed() {
				t.Fatalf("%+v", res)
			}
			// Windows has a weaker label for group checks, never a way around a
			// missing identity.
			hostOS = "windows"
			res = ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil)
			hostOS = runtime.GOOS
			if res.State != nodeproto.RecoveryUnverifiable || j.Attempts[id].OperatorConfirmed() {
				t.Fatalf("windows: %+v", res)
			}
		})
	}

	t.Run("worker without an exit record", func(t *testing.T) {
		id, worker := domain.NewID(), domain.NewID()
		w := leftover(t, "exec sleep 300")
		j, _ := journalWith(t, append(append([]Record{workerOf(worker, w.Process.Pid), assigned(id, worker)}, goneTask(id, 1)...), done(id))...)
		res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil)
		if res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 || j.Attempts[id].OperatorConfirmed() {
			t.Fatalf("worker alive: %+v", res)
		}
		if !alive(w.Process.Pid) {
			t.Fatal("the worker was signalled")
		}
		// An operator's assertion never overrides a recorded process that is alive.
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), true, nil); res.State != nodeproto.RecoveryProcessesAlive {
			t.Fatalf("asserted over a live worker: %+v", res)
		}
		_ = syscall.Kill(-w.Process.Pid, syscall.SIGKILL)
		_ = w.Wait()
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup {
			t.Fatalf("worker gone: %+v", res)
		}
	})

	t.Run("a worker's group member outlived the worker", func(t *testing.T) {
		id, worker := domain.NewID(), domain.NewID()
		w := leftover(t, "sleep 300 & exit 0")
		_ = w.Wait()
		// The leader is reaped; its identity as recorded while it ran.
		rec := Record{Kind: RecWorkerStarted, WorkerID: worker, PID: w.Process.Pid, StartTime: 1, PGID: w.Process.Pid}
		j, _ := journalWith(t, append(append([]Record{rec, assigned(id, worker)}, goneTask(id, 1)...), done(id))...)
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 {
			t.Fatalf("worker group: %+v", res)
		}
	})

	t.Run("a recorded worker exit is evidence", func(t *testing.T) {
		id, worker := domain.NewID(), domain.NewID()
		recs := []Record{workerOf(worker, gonePID), {Kind: RecWorkerExited, WorkerID: worker, PID: gonePID, StartTime: 0}, assigned(id, worker), done(id)}
		j, _ := journalWith(t, recs...)
		j.With(func(j *Journal) { j.Workers[worker].Exited = true })
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup {
			t.Fatalf("worker exited: %+v", res)
		}
	})

	t.Run("a torn journal, also after compaction", func(t *testing.T) {
		id, worker := domain.NewID(), domain.NewID()
		recs := append(append([]Record{workerOf(worker, gonePID), assigned(id, worker)}, goneTask(id, 1)...), done(id))
		j, path := journalWith(t, recs...)
		if err := j.Close(); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(`{"kind":"intent","attempt_id":"`)
		f.Close()
		if j, err = OpenJournal(path); err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryJournalTorn {
			t.Fatalf("torn: %+v", res)
		}
		// Compaction cuts the torn tail; the attempt remembers that records may
		// be missing.
		if err := j.Compact(); err != nil {
			t.Fatal(err)
		}
		_ = j.Close()
		if j, err = OpenJournal(path); err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		if j.Torn {
			t.Fatal("the compacted journal is still torn")
		}
		if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryJournalTorn {
			t.Fatalf("torn, after compaction: %+v", res)
		}
	})

	t.Run("the operator's assertion closes what the node cannot verify", func(t *testing.T) {
		id, worker := domain.NewID(), domain.NewID()
		j, _ := journalWith(t, workerOf(worker, gonePID), assigned(id, worker), Record{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1}, done(id))
		res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), true, nil)
		if res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedOperatorAsserted || !j.Attempts[id].OperatorConfirmed() {
			t.Fatalf("%+v", res)
		}
	})
}

// TC-703: the acknowledgement record. A write that failed is retried at the
// next heartbeat instead of being dropped; a closed attempt whose
// acknowledgement never came is dropped by compaction once its working copy
// is gone and its confirmation is older than the bound, not before.
func TestClosedAttemptLeavesTheJournalAfterTheBound(t *testing.T) {
	node := domain.NewID()
	id, worker := domain.NewID(), domain.NewID()
	j, path := journalWith(t, uncertainAttempt(t, id, worker, 1)...)
	if res := ConfirmOperatorRecovery(j, node, offerFor(j, id, node), false, nil); res.State != nodeproto.RecoveryAcknowledged {
		t.Fatalf("%+v", res)
	}
	compact := func() {
		t.Helper()
		if err := j.Compact(); err != nil {
			t.Fatal(err)
		}
		_ = j.Close()
		var err error
		if j, err = OpenJournal(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = j.Close() })
	}
	compact()
	if j.Attempts[id] == nil || j.Attempts[id].OperatorConfirmedAt.IsZero() {
		t.Fatalf("the confirmation or its time was lost: %+v", j.Attempts[id])
	}
	// Younger than the bound and never acknowledged: kept without a copy.
	compact()
	if j.Attempts[id] == nil {
		t.Fatal("dropped before the bound")
	}
	// Older than the bound: gone.
	j.ClosedKeep = time.Nanosecond
	time.Sleep(5 * time.Millisecond)
	compact()
	if j.Attempts[id] != nil {
		t.Fatalf("kept past the bound: %+v", j.Attempts[id])
	}
}

// TC-703: the agent retries an operator_acked record that could not be written.
func TestAgentRetriesAnAckRecordThatFailed(t *testing.T) {
	h := newHarness(t, "succeed")
	id, worker := domain.NewID(), domain.NewID()
	writeJournal(t, h.state, uncertainAttempt(t, id, worker, 1)...)
	ag := startRecoveryAgent(t, h, RetentionReport)
	// The first write of the acknowledgement fails.
	var fails atomic.Int32
	fails.Store(1)
	ag.journal.With(func(j *Journal) {
		j.beforeAppend = func(r Record) error {
			if r.Kind == RecOperatorAcked && fails.Load() > 0 {
				fails.Add(-1)
				return os.ErrClosed
			}
			return nil
		}
	})
	h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: id, WorkerID: worker, LeaseEpoch: 1})
	h.fc.waitRecoveryAnswer(t, id, nodeproto.RecoveryAcknowledged)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if a := journalOf(t, h.state).Attempts[id]; a != nil && a.OperatorAcked {
			if fails.Load() != 0 {
				t.Fatal("the write never failed, so nothing was retried")
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the acknowledgement was never journaled")
}

//go:build linux

package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// ranProcess starts a process in its own group that ends at once and answers
// its identity as an agent would have journaled it (read before it was
// reaped); the process is gone when it returns.
func ranProcess(t *testing.T) (pid int, start uint64, pgid int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	id, err := procid.Read(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	return cmd.Process.Pid, id.StartTime, id.PGID
}

// workerRecord journals worker as a process that ran and is gone.
func workerRecord(t *testing.T, worker string) Record {
	pid, start, pgid := ranProcess(t)
	return Record{Kind: RecWorkerStarted, WorkerID: worker, PID: pid, StartTime: start, PGID: pgid}
}

// taskRecords journal a started task process (ordinal 1) of attempt id whose
// end was uncertain: pid, start and pgid as recorded.
func taskRecords(id string, pid int, start uint64, pgid int) []Record {
	return []Record{
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "t", Ordinal: 1, PID: pid, StartTime: start, PGID: pgid, Containment: string(executor.ContainmentProcessGroup)},
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "t", Ordinal: 1, Cleanup: string(executor.CleanupUncertain)},
	}
}

// uncertainAttempt are the journal records of an attempt that finished
// without a confirmed cleanup, on worker with lease epoch: its worker and
// the identity of one task process, both gone (the evidence the node
// verifies), then extra records (they replace the task process when given).
func uncertainAttempt(t *testing.T, id, worker string, epoch int64, extra ...Record) []Record {
	t.Helper()
	recs := []Record{workerRecord(t, worker), {Kind: RecAttemptAssigned, AttemptID: id, WorkerID: worker, RunID: domain.NewID(), Epoch: epoch}}
	if len(extra) == 0 {
		pid, start, pgid := ranProcess(t)
		extra = taskRecords(id, pid, start, pgid)
	}
	recs = append(recs, extra...)
	return append(recs, Record{Kind: RecAttemptDone, AttemptID: id, Outcome: "failed", CleanupState: "uncertain"})
}

// processRecords journal a started task process (ordinal 1) of attempt id
// whose end was uncertain.
func processRecords(t *testing.T, id string, pid int) []Record {
	t.Helper()
	ident, err := procid.Read(pid)
	if err != nil {
		t.Fatal(err)
	}
	return []Record{
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "t", Ordinal: 1, PID: pid, StartTime: ident.StartTime, PGID: ident.PGID, Containment: string(executor.ContainmentProcessGroup)},
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "t", Ordinal: 1, Cleanup: string(executor.CleanupUncertain)},
	}
}

// leftover starts a process in its own process group, the way an attempt's
// task leaves one behind. The test kills it at the end.
func leftover(t *testing.T, script string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return cmd
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// startRecoveryAgent starts an agent whose retention loop does not run by
// itself (the test sweeps) and waits until it is enrolled.
func startRecoveryAgent(t *testing.T, h *harness, mode string) *Agent {
	t.Helper()
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-none")
	cfg.RetentionMode, cfg.RetentionFirst = mode, time.Hour
	ag, _, _ := startAgent(t, cfg)
	waitRecoveryHeartbeat(t, h.fc, 1)
	return ag
}

// Count received heartbeats, not elapsed intervals. The agent may be
// descheduled while the test is waiting for the next offer or answer.
func waitRecoveryHeartbeat(t *testing.T, fc *fakeController, minimum int) nodeproto.NodeHeartbeatRequest {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		last, n := fc.heartbeatState()
		if n >= minimum {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("received %d heartbeats, want at least %d", n, minimum)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func journalOf(t *testing.T, state string) *Journal {
	t.Helper()
	j, err := ReadJournal(filepath.Join(state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// detailKeysAreAccepted checks a sweep report's detail against the limits the
// controller enforces on it (at most 32 keys of at most 40 lowercase letters
// and underscores): a report it refused would never show.
func detailKeysAreAccepted(t *testing.T, rep nodeproto.RetentionSweepReport) {
	t.Helper()
	if len(rep.Detail) > 32 {
		t.Fatalf("detail has %d keys", len(rep.Detail))
	}
	for k := range rep.Detail {
		if !regexp.MustCompile(`^[a-z][a-z_]{0,39}$`).MatchString(k) {
			t.Fatalf("detail key %q is refused by the controller", k)
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// TC-690: the happy path through the real agent. An attempt that finished
// with an uncertain cleanup keeps its working copy and the undigested
// snapshot copy; once the operator's confirmation reached the node and the
// node found no process of the attempt alive, it writes operator_confirmed,
// answers acknowledged, and the next sweep reports the directories as
// released (report mode) and removes them (apply mode). Confirming does not
// remove anything by itself, and the node answers only once.
func TestOperatorRecoveryEndsProtection(t *testing.T) {
	h := newHarness(t, "succeed")
	data := filepath.Join(h.state, "data")
	id, worker := domain.NewID(), domain.NewID()
	oldDir(t, filepath.Join(data, "ws-"+id))
	oldDir(t, filepath.Join(data, "acquire-undigested"))
	writeJournal(t, h.state, uncertainAttempt(t, id, worker, 3)...)
	ag := startRecoveryAgent(t, h, RetentionApply)
	ctx := context.Background()

	rep := ag.sweepNodeData(ctx)
	detailKeysAreAccepted(t, rep)
	if rep.Removed != 0 || rep.Detail["workspace_kept_awaiting_operator"] != 1 || rep.Detail["snapshot_kept_awaiting_operator"] != 1 || rep.Detail["attempts_awaiting_operator"] != 1 {
		t.Fatalf("before the confirmation: %+v", rep)
	}

	h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: id, WorkerID: worker, LeaseEpoch: 3, ConfirmedAt: time.Now()})
	ans := h.fc.waitRecoveryAnswer(t, id, nodeproto.RecoveryAcknowledged)
	if ans.Verification != nodeproto.VerifiedIdentityAndGroup {
		t.Fatalf("answer %+v", ans)
	}
	a := journalOf(t, h.state).Attempts[id]
	if a == nil || !a.OperatorConfirmed() || a.KeepsWorkspace() || a.CleanupState != CleanupOperatorConfirmed {
		t.Fatalf("journal attempt %+v", a)
	}
	if !exists(filepath.Join(data, "ws-"+id)) || !exists(filepath.Join(data, "acquire-undigested")) {
		t.Fatal("the confirmation itself removed a directory")
	}
	// The controller stops offering once answered: the node does not answer
	// the same confirmation again and again.
	_, answered := h.fc.heartbeatState()
	last := waitRecoveryHeartbeat(t, h.fc, answered+3)
	if n := len(h.fc.recoveryHistory(id)); n != 1 {
		t.Fatalf("the node answered %d times", n)
	}
	if len(last.OperatorRecoveryResults) != 0 {
		t.Fatalf("answers are still sent: %+v", last.OperatorRecoveryResults)
	}

	// TC-702: the copies are 40 days old, but the confirmation is minutes old:
	// the age of what it released counts from the later of the two, so even an
	// apply sweep keeps them (grace) until a full period has passed.
	rep = ag.sweepNodeData(ctx)
	detailKeysAreAccepted(t, rep)
	if rep.Removed != 0 || rep.Detail["workspace_kept_grace"] != 1 || rep.Detail["snapshot_kept_grace"] != 1 || rep.Detail["workspace_operator_confirmed"] != 0 {
		t.Fatalf("within the period after the confirmation: %+v", rep)
	}
	if !exists(filepath.Join(data, "ws-"+id)) {
		t.Fatal("a copy was removed inside the period after the confirmation")
	}
	// A full period later (the period is made short instead of waiting).
	ag.cfg.RetentionOlderThan = 100 * time.Millisecond
	time.Sleep(250 * time.Millisecond)

	// Report mode counts them as removable with the reason and keeps them.
	ag.cfg.RetentionMode = RetentionReport
	rep = ag.sweepNodeData(ctx)
	detailKeysAreAccepted(t, rep)
	if rep.Removed != 0 || rep.Candidates != 2 || rep.Detail["workspace_operator_confirmed"] != 1 || rep.Detail["snapshot_operator_confirmed"] != 1 ||
		rep.Detail["workspace_kept_awaiting_operator"] != 0 || rep.Detail["attempts_operator_confirmed"] != 1 || rep.Detail["attempts_awaiting_operator"] != 0 {
		t.Fatalf("report after the confirmation: %+v", rep)
	}
	if !exists(filepath.Join(data, "ws-"+id)) {
		t.Fatal("a report sweep removed a directory")
	}
	ag.cfg.RetentionMode = RetentionApply
	rep = ag.sweepNodeData(ctx)
	if rep.Removed != 2 || exists(filepath.Join(data, "ws-"+id)) || exists(filepath.Join(data, "acquire-undigested")) {
		t.Fatalf("apply after the confirmation: %+v", rep)
	}
}

// TC-691: operator confirmation does not prove the processes are gone. A
// process the journal recorded for the attempt that is still alive keeps the
// attempt protected and is reported as recovery_processes_alive (with how
// many), and is never signalled. A group member that outlived the recorded
// leader counts too. Once the processes are gone the controller's next offer
// closes the attempt.
func TestOperatorRecoveryWaitsForRecordedProcesses(t *testing.T) {
	for name, script := range map[string]string{
		"leader alive":                 "exec sleep 300",
		"group member outlived leader": "sleep 300 & echo $! ; exit 0",
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, "succeed")
			data := filepath.Join(h.state, "data")
			id, worker := domain.NewID(), domain.NewID()
			cmd := leftover(t, script)
			if name == "group member outlived leader" {
				// The leader exits at once; its sleep stays in the group.
				_ = cmd.Wait()
				// Wait() reaped it, so its identity cannot be read now: record
				// what the agent recorded while it ran.
			}
			recs := processRecordsFor(t, id, cmd, name == "group member outlived leader")
			oldDir(t, filepath.Join(data, "ws-"+id))
			writeJournal(t, h.state, uncertainAttempt(t, id, worker, 1, recs...)...)
			ag := startRecoveryAgent(t, h, RetentionApply)

			h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: id, WorkerID: worker, LeaseEpoch: 1})
			ans := h.fc.waitRecoveryAnswer(t, id, nodeproto.RecoveryProcessesAlive)
			if ans.ProcessesAlive != 1 {
				t.Fatalf("answer %+v", ans)
			}
			if name == "leader alive" && !alive(cmd.Process.Pid) {
				t.Fatal("the node signalled a process of the attempt")
			}
			if a := journalOf(t, h.state).Attempts[id]; a.OperatorConfirmed() || !a.KeepsWorkspace() {
				t.Fatalf("closed with a process alive: %+v", a)
			}
			if rep := ag.sweepNodeData(context.Background()); rep.Removed != 0 || rep.Detail["workspace_kept_awaiting_operator"] != 1 {
				t.Fatalf("sweep with a process alive: %+v", rep)
			}

			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if name == "leader alive" {
				_ = cmd.Wait()
			}
			// The fake offers again on every heartbeat until the answer is final.
			ans = h.fc.waitRecoveryAnswer(t, id, nodeproto.RecoveryAcknowledged)
			if ans.Verification != nodeproto.VerifiedIdentityAndGroup {
				t.Fatalf("answer %+v", ans)
			}
			if a := journalOf(t, h.state).Attempts[id]; !a.OperatorConfirmed() {
				t.Fatalf("not closed after the processes ended: %+v", a)
			}
		})
	}
}

// processRecordsFor journals cmd's process as the agent would have: pid,
// start time and group read while it ran (a reaped leader is read from the
// recorded group id, which equals its pid, and the start time of a process
// that is gone cannot match anything).
func processRecordsFor(t *testing.T, id string, cmd *exec.Cmd, reaped bool) []Record {
	t.Helper()
	if !reaped {
		return processRecords(t, id, cmd.Process.Pid)
	}
	return []Record{
		{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1},
		{Kind: RecProcessStarted, AttemptID: id, TaskKey: "t", Ordinal: 1, PID: cmd.Process.Pid, StartTime: 1, PGID: cmd.Process.Pid, Containment: string(executor.ContainmentProcessGroup)},
		{Kind: RecProcessEnded, AttemptID: id, TaskKey: "t", Ordinal: 1, Cleanup: string(executor.CleanupUncertain)},
	}
}

// TC-692: the node accepts a confirmation only for an attempt it ran. A
// confirmation for another node, an unknown attempt, another worker, another
// lease epoch, or an attempt that has not finished is rejected with a code,
// writes nothing to the journal and leaves the attempt protected; a rejected
// answer is final, so the controller stops offering it.
func TestOperatorRecoveryRejectsWhatTheNodeDidNotRun(t *testing.T) {
	h := newHarness(t, "succeed")
	data := filepath.Join(h.state, "data")
	worker, other := domain.NewID(), domain.NewID()
	otherNode, workerCase, epochCase, unknown := domain.NewID(), domain.NewID(), domain.NewID(), domain.NewID()
	var recs []Record
	for _, id := range []string{otherNode, workerCase, epochCase} {
		oldDir(t, filepath.Join(data, "ws-"+id))
		recs = append(recs, uncertainAttempt(t, id, worker, 2)...)
	}
	writeJournal(t, h.state, recs...)
	startRecoveryAgent(t, h, RetentionApply)
	cases := []struct {
		name  string
		offer nodeproto.OperatorRecovery
		code  string
	}{
		{"other node", nodeproto.OperatorRecovery{AttemptID: otherNode, NodeID: domain.NewID(), WorkerID: worker, LeaseEpoch: 2}, nodeproto.RecoveryNodeMismatch},
		{"unknown attempt", nodeproto.OperatorRecovery{AttemptID: unknown, WorkerID: worker, LeaseEpoch: 2}, nodeproto.RecoveryUnknownAttempt},
		{"other worker", nodeproto.OperatorRecovery{AttemptID: workerCase, WorkerID: other, LeaseEpoch: 2}, nodeproto.RecoveryWorkerMismatch},
		{"stale lease epoch", nodeproto.OperatorRecovery{AttemptID: epochCase, WorkerID: worker, LeaseEpoch: 1}, nodeproto.RecoveryEpochMismatch},
	}
	for _, c := range cases {
		h.fc.offerRecovery(c.offer)
	}
	for _, c := range cases {
		ans := h.fc.waitRecoveryAnswer(t, c.offer.AttemptID, nodeproto.RecoveryRejected)
		if ans.Code != c.code {
			t.Fatalf("%s: answer %+v want %s", c.name, ans, c.code)
		}
	}
	after := journalOf(t, h.state)
	for _, id := range []string{otherNode, workerCase, epochCase} {
		if a := after.Attempts[id]; a.OperatorConfirmed() || !a.KeepsWorkspace() {
			t.Fatalf("a rejected confirmation changed the journal: %+v", a)
		}
	}
	if after.Attempts[unknown] != nil {
		t.Fatal("an unknown attempt was created")
	}
	// A rejected answer is final: the controller stops offering it.
	_, answered := h.fc.heartbeatState()
	waitRecoveryHeartbeat(t, h.fc, answered+2)
	for _, c := range cases {
		if n := len(h.fc.recoveryHistory(c.offer.AttemptID)); n != 1 {
			t.Fatalf("%s answered %d times", c.name, n)
		}
	}
}

// TC-692 (unfinished attempt): an attempt a worker still holds is not closed.
func TestOperatorRecoveryRefusesAnUnfinishedAttempt(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	id, worker, node := domain.NewID(), domain.NewID(), domain.NewID()
	if err := j.Append(Record{Kind: RecAttemptAssigned, AttemptID: id, WorkerID: worker, RunID: domain.NewID(), Epoch: 1}); err != nil {
		t.Fatal(err)
	}
	res := ConfirmOperatorRecovery(j, node, nodeproto.OperatorRecovery{AttemptID: id, NodeID: node, WorkerID: worker, LeaseEpoch: 1}, false, nil)
	// Not final: the lease may have expired while the node still runs it, and
	// the attempt can end uncertain later, so the controller offers it again.
	if res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryNotFinished || j.Attempts[id].OperatorConfirmed() {
		t.Fatalf("%+v", res)
	}
}

// TC-693: idempotent and crash safe. The same confirmation delivered again,
// after the agent restarted, or after the journal's tail was torn by a crash
// during a later write, converges on one operator_confirmed record. A
// confirmation that was received but not written (the crash came first) is
// simply answered again from the journal. An attempt the node itself
// confirmed is answered acknowledged without a record.
func TestOperatorRecoveryIsIdempotentAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	id, worker, node, done := domain.NewID(), domain.NewID(), domain.NewID(), domain.NewID()
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range append(uncertainAttempt(t, id, worker, 1), finished(done, "confirmed")...) {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	offer := nodeproto.OperatorRecovery{AttemptID: id, NodeID: node, WorkerID: worker, LeaseEpoch: 1}
	for i := 0; i < 2; i++ {
		if res := ConfirmOperatorRecovery(j, node, offer, false, nil); res.State != nodeproto.RecoveryAcknowledged {
			t.Fatalf("delivery %d: %+v", i, res)
		}
	}
	if res := ConfirmOperatorRecovery(j, node, nodeproto.OperatorRecovery{AttemptID: done, NodeID: node, WorkerID: j.Attempts[done].WorkerID, LeaseEpoch: 1}, false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedAlreadyConfirmed {
		t.Fatalf("an attempt the node confirmed itself: %+v", res)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		b, _ := os.ReadFile(path)
		n := 0
		for _, line := range splitLines(b) {
			var r Record
			if json.Unmarshal(line, &r) == nil && r.Kind == RecOperatorConfirmed {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("records: %d", count())
	}
	// A crash in the middle of a later write leaves a torn line.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"kind":"intent","attempt_id":"`)
	f.Close()
	j, err = OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if !j.Attempts[id].OperatorConfirmed() || j.Attempts[id].KeepsWorkspace() {
		t.Fatalf("the confirmation was lost with the torn tail: %+v", j.Attempts[id])
	}
	if res := ConfirmOperatorRecovery(j, node, offer, false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedAlreadyConfirmed || count() != 1 {
		t.Fatalf("after restart: %+v records %d", res, count())
	}
	// Compaction keeps the closed attempt while its working copy is there.
	if err := os.MkdirAll(filepath.Join(dir, "data", "ws-"+id), 0o700); err != nil {
		t.Fatal(err)
	}
	reopen := func() {
		t.Helper()
		if err := j.Compact(); err != nil {
			t.Fatal(err)
		}
		if err := j.Close(); err != nil {
			t.Fatal(err)
		}
		var err error
		if j, err = OpenJournal(path); err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	if a := j.Attempts[id]; a == nil || !a.OperatorConfirmed() || a.KeepsWorkspace() {
		t.Fatalf("a compacted journal lost the operator confirmation: %+v", a)
	}
	// The operator removed the leftovers by hand and the agent restarted
	// before a heartbeat carried the answer: the attempt is still known, so
	// the controller's next offer is answered acknowledged, not "unknown".
	if err := os.RemoveAll(filepath.Join(dir, "data", "ws-"+id)); err != nil {
		t.Fatal(err)
	}
	reopen()
	if res := ConfirmOperatorRecovery(j, node, offer, false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedAlreadyConfirmed {
		t.Fatalf("after the copy was removed and the journal compacted: %+v", res)
	}
	// Once a heartbeat carried the answer, the attempt can go.
	if err := j.Append(Record{Kind: RecOperatorAcked, AttemptID: id}); err != nil {
		t.Fatal(err)
	}
	reopen()
	if j.Attempts[id] != nil {
		t.Fatalf("an acknowledged attempt without a working copy was kept: %+v", j.Attempts[id])
	}
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			out = append(out, b[start:i])
			start = i + 1
		}
	}
	return out
}

func journalOfPath(t *testing.T, path string) *Journal {
	t.Helper()
	j, err := ReadJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// TC-694: the check still has the recorded processes after the journal was
// compacted while the attempt awaited the operator (compaction re-emits their
// identities), so a process that is alive is found then too.
func TestOperatorRecoveryChecksProcessesAfterCompaction(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	id, worker, node := domain.NewID(), domain.NewID(), domain.NewID()
	cmd := leftover(t, "exec sleep 300")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	for _, r := range uncertainAttempt(t, id, worker, 1, processRecords(t, id, cmd.Process.Pid)...) {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	// The worker was recorded as exited: only an attempt still awaiting the
	// operator makes compaction keep that record (the check needs it).
	w := j.Workers[worker]
	if err := j.Append(Record{Kind: RecWorkerExited, WorkerID: worker, PID: w.PID, StartTime: w.StartTime, Exit: "reconciled"}); err != nil {
		t.Fatal(err)
	}
	if err := j.Compact(); err != nil {
		t.Fatal(err)
	}
	// Reopen: the state is what the compacted file replays to.
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if j, err = OpenJournal(path); err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	offer := nodeproto.OperatorRecovery{AttemptID: id, NodeID: node, WorkerID: worker, LeaseEpoch: 1}
	res := ConfirmOperatorRecovery(j, node, offer, false, nil)
	if res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 {
		t.Fatalf("after compaction: %+v", res)
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()
	if res := ConfirmOperatorRecovery(j, node, offer, false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup {
		t.Fatalf("after the process ended: %+v", res)
	}
}

// TC-694: a recycled pid is not a process of the attempt. The recorded pid is
// alive with another start time (reused), and nothing is left in the group:
// the attempt closes. A platform that cannot read process identities leaves
// the attempt protected and says so (unverifiable).
func TestOperatorRecoveryRecycledPidAndUnsupportedPlatform(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	node := domain.NewID()
	reused, unsupported := domain.NewID(), domain.NewID()
	cmd := leftover(t, "exec sleep 300")
	self := cmd.Process.Pid
	mk := func(id string, pid int, start uint64, pgid int) []Record {
		return uncertainAttempt(t, id, domain.NewID(), 1, []Record{
			{Kind: RecIntent, AttemptID: id, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1},
			{Kind: RecProcessStarted, AttemptID: id, TaskKey: "t", Ordinal: 1, PID: pid, StartTime: start, PGID: pgid, Containment: string(executor.ContainmentProcessGroup)},
		}...)
	}
	for _, r := range append(mk(reused, self, 1, self), mk(unsupported, self, 1, self)...) {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	offer := func(id string) nodeproto.OperatorRecovery {
		return nodeproto.OperatorRecovery{AttemptID: id, NodeID: node, WorkerID: j.Attempts[id].WorkerID, LeaseEpoch: 1}
	}
	// The pid is alive with another start time and is the leader of the
	// recorded group (pgid == pid): the group is listed nowhere, because the
	// kernel does not recycle a pid whose group still has members. (The test
	// process has the sleeper's pid and a live group on purpose: skipping is
	// what makes it acknowledged.)
	if res := ConfirmOperatorRecovery(j, node, offer(reused), false, nil); res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup {
		t.Fatalf("recycled pid: %+v", res)
	}
	// A recycled pid that was not the group's leader says nothing about the
	// recorded group: the group is listed, and the sleeper in it is alive.
	other := domain.NewID()
	for _, r := range mk(other, os.Getpid(), 1, self) {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	if res := ConfirmOperatorRecovery(j, node, offer(other), false, nil); res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 {
		t.Fatalf("recycled non-leader pid: %+v", res)
	}
	// A recorded process without a process group (a Windows job object) is gone
	// but its descendants cannot be listed. On Linux that is not a full
	// verification: the node keeps protecting and says so. On Windows it is
	// the distinct label identity_windows_job, never the Linux one.
	nogroup := domain.NewID()
	for _, r := range mk(nogroup, 1<<22, 1, 0) {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	if res := ConfirmOperatorRecovery(j, node, offer(nogroup), false, nil); res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryGroupNotCheckable || j.Attempts[nogroup].OperatorConfirmed() {
		t.Fatalf("no group recorded on linux: %+v", res)
	}
	hostOS = "windows"
	res := ConfirmOperatorRecovery(j, node, offer(nogroup), false, nil)
	hostOS = runtime.GOOS
	if res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityWindowsJob {
		t.Fatalf("no group recorded on windows: %+v", res)
	}
	saved := checkProcess
	checkProcess = func(int, uint64) (procid.Status, error) { return procid.Gone, procid.ErrUnsupported }
	defer func() { checkProcess = saved }()
	res = ConfirmOperatorRecovery(j, node, offer(unsupported), false, nil)
	if res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryIdentityUnsupported || j.Attempts[unsupported].OperatorConfirmed() {
		t.Fatalf("unsupported platform: %+v", res)
	}
}

// TC-696: an undigested snapshot copy is released only when no attempt still
// awaits the operator: with two attempts awaiting, confirming one releases
// its working copy only; confirming the other releases the snapshot copy too.
func TestOperatorRecoveryReleasesSnapshotCopiesOnlyWhenNoAttemptAwaits(t *testing.T) {
	h := newHarness(t, "succeed")
	data := filepath.Join(h.state, "data")
	a, b, worker := domain.NewID(), domain.NewID(), domain.NewID()
	for _, d := range []string{"ws-" + a, "ws-" + b, "acquire-undigested"} {
		oldDir(t, filepath.Join(data, d))
	}
	writeJournal(t, h.state, append(uncertainAttempt(t, a, worker, 1), uncertainAttempt(t, b, worker, 1)...)...)
	ag := startRecoveryAgent(t, h, RetentionApply)
	h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: a, WorkerID: worker, LeaseEpoch: 1})
	h.fc.waitRecoveryAnswer(t, a, nodeproto.RecoveryAcknowledged)
	// A short period stands in for the full one that must pass after the
	// confirmation (TC-702).
	ag.cfg.RetentionOlderThan = 100 * time.Millisecond
	time.Sleep(250 * time.Millisecond)
	rep := ag.sweepNodeData(context.Background())
	if rep.Removed != 1 || exists(filepath.Join(data, "ws-"+a)) || !exists(filepath.Join(data, "ws-"+b)) || !exists(filepath.Join(data, "acquire-undigested")) ||
		rep.Detail["snapshot_kept_awaiting_operator"] != 1 || rep.Detail["workspace_kept_awaiting_operator"] != 1 {
		t.Fatalf("one confirmed, one awaiting: %+v", rep)
	}
	h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: b, WorkerID: worker, LeaseEpoch: 1})
	h.fc.waitRecoveryAnswer(t, b, nodeproto.RecoveryAcknowledged)
	time.Sleep(250 * time.Millisecond)
	rep = ag.sweepNodeData(context.Background())
	if rep.Removed != 2 || exists(filepath.Join(data, "ws-"+b)) || exists(filepath.Join(data, "acquire-undigested")) {
		t.Fatalf("both confirmed: %+v", rep)
	}
}

// TC-697: version skew. An agent that talks to a controller that never offers
// anything sends no operator_recovery_results (its heartbeat bytes are as
// before), and an agent given an offer by a controller that predates nothing
// else keeps working. A response without the field decodes to no offers.
func TestOperatorRecoveryFieldsAreOptional(t *testing.T) {
	h := newHarness(t, "succeed")
	h.fc.noRecoveryField = true
	startRecoveryAgent(t, h, RetentionReport)
	last := waitRecoveryHeartbeat(t, h.fc, 2)
	b, _ := json.Marshal(last)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw["operator_recovery_results"]; has {
		t.Fatalf("heartbeat carries the field without an offer: %s", b)
	}
	var resp nodeproto.NodeHeartbeatResponse
	if err := json.Unmarshal([]byte(`{"server_time":"2030-01-01T00:00:00Z","commands":[],"cleanup_results":[]}`), &resp); err != nil || len(resp.OperatorRecoveries) != 0 {
		t.Fatalf("response without the field: %+v %v", resp, err)
	}
	// An older agent decodes a response that carries the field and ignores it.
	var legacy struct {
		Commands       []nodeproto.Command       `json:"commands"`
		CleanupResults []nodeproto.CleanupResult `json:"cleanup_results"`
	}
	withField, _ := json.Marshal(nodeproto.NodeHeartbeatResponse{OperatorRecoveries: []nodeproto.OperatorRecovery{{AttemptID: domain.NewID()}}})
	if err := json.Unmarshal(withField, &legacy); err != nil {
		t.Fatal(err)
	}
}

// TC-695: a node that was offline when the operator recovered learns it when
// it comes back. The offer sits at the controller; the agent starts later,
// answers once and then no longer carries the answer.
func TestOperatorRecoveryReachesANodeThatComesBackLater(t *testing.T) {
	h := newHarness(t, "succeed")
	id, worker := domain.NewID(), domain.NewID()
	writeJournal(t, h.state, uncertainAttempt(t, id, worker, 1)...)
	// The offer exists before the agent does; the fake fills in the node ID of
	// the identity the agent will enroll with.
	h.fc.offerRecovery(nodeproto.OperatorRecovery{AttemptID: id, WorkerID: worker, LeaseEpoch: 1})
	startRecoveryAgent(t, h, RetentionReport)
	h.fc.waitRecoveryAnswer(t, id, nodeproto.RecoveryAcknowledged)
	if a := journalOf(t, h.state).Attempts[id]; !a.OperatorConfirmed() {
		t.Fatalf("%+v", a)
	}
}

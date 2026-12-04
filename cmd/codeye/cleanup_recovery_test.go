//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// ranProcess starts a process that ends at once in its own group and answers
// its identity as an agent would have journaled it; it is gone on return.
func ranProcess(t *testing.T) (pid int, start uint64, pgid int) {
	t.Helper()
	cmd := exec.Command("/bin/true")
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

// A task of the fixture attempt: a process that is gone, one that is alive
// (pid of a running process), or a task start that has no identity.
const (
	taskGone     = 0
	taskUnnamed  = -1
	taskAliveFor = 1 // any pid > 0 is that live process
)

// retiredAgent builds an agent state directory of node whose journal shows
// attempt (worker, epoch 1) finished with an uncertain cleanup, the way an
// agent that crashed leaves it: the worker's identity (gone), one task
// (task: taskGone, taskUnnamed, or the pid of a live process), the cleanup
// report the restart wrote and could never get acknowledged, and an old
// working copy.
func retiredAgent(t *testing.T, dir, node, attempt, worker string, task int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "data", "ws-"+attempt), 0o700); err != nil {
		t.Fatal(err)
	}
	ident, _ := json.Marshal(map[string]any{"node_id": node, "node_secret": "s"})
	if err := os.WriteFile(filepath.Join(dir, "node.json"), ident, 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := agent.OpenJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	wpid, wstart, wpgid := ranProcess(t)
	recs := []agent.Record{
		{Kind: agent.RecWorkerStarted, WorkerID: worker, PID: wpid, StartTime: wstart, PGID: wpgid},
		{Kind: agent.RecAttemptAssigned, AttemptID: attempt, WorkerID: worker, RunID: domain.NewID(), Epoch: 1},
		{Kind: agent.RecIntent, AttemptID: attempt, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1}}
	if task != taskUnnamed {
		pid, start, pgid := task, uint64(0), 0
		if task == taskGone {
			pid, start, pgid = ranProcess(t)
		} else {
			id, err := procid.Read(task)
			if err != nil {
				t.Fatal(err)
			}
			start, pgid = id.StartTime, id.PGID
		}
		recs = append(recs,
			agent.Record{Kind: agent.RecProcessStarted, AttemptID: attempt, TaskKey: "t", Ordinal: 1, PID: pid, StartTime: start, PGID: pgid, Containment: string(executor.ContainmentProcessGroup)},
			agent.Record{Kind: agent.RecProcessEnded, AttemptID: attempt, TaskKey: "t", Ordinal: 1, Cleanup: string(executor.CleanupUncertain)})
	}
	recs = append(recs,
		agent.Record{Kind: agent.RecCleanupPending, AttemptID: attempt, WorkerID: worker, Epoch: 1, CleanupState: "uncertain", Method: "process_group_empty", VerifiedAt: time.Now().UTC()},
		agent.Record{Kind: agent.RecAttemptDone, AttemptID: attempt, Outcome: "abandoned", CleanupState: "uncertain"})
	for _, r := range recs {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
}

// aged dates paths 48 hours back (the age rules look at modification times).
func aged(t *testing.T, paths ...string) {
	t.Helper()
	old := time.Now().Add(-48 * time.Hour)
	for _, p := range paths {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
}

// backdateConfirmation journals the operator's confirmation of attempt as
// made three days ago (a later record for the attempt sets its time).
func backdateConfirmation(t *testing.T, dir, attempt string) {
	t.Helper()
	j, err := agent.OpenJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if err := j.Append(agent.Record{Kind: agent.RecOperatorConfirmed, At: time.Now().Add(-72 * time.Hour), AttemptID: attempt}); err != nil {
		t.Fatal(err)
	}
}

// TC-699 (retired directory): an operator who confirmed the recovery on the
// controller closes the attempt in a directory no agent can answer from (a
// retired or stopped agent's), after the node's own checks. A directory of
// another node, another worker or lease epoch, a running agent, or a process
// of the attempt still alive is refused and the journal stays as it was.
// The cleanup report the restart wrote (which a revoked node can never get
// acknowledged) no longer keeps the retired directory. Nothing is removed.
func TestCloseRecoveredAttemptInAnAgentDirectory(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	retired := agentDir + ".retired-1"
	node, worker, attempt := domain.NewID(), domain.NewID(), domain.NewID()
	rec := postgres.OperatorRecovery{AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 1}

	if dir, why := findAttemptDirectory(agentDir, attempt); dir != "" || why == "" {
		t.Fatalf("found %q in nothing", dir)
	}
	sleeper := exec.Command("/bin/sleep", "300")
	sleeper.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-sleeper.Process.Pid, syscall.SIGKILL); _ = sleeper.Wait() })
	retiredAgent(t, retired, node, attempt, worker, sleeper.Process.Pid)
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if dir, _ := findAttemptDirectory(agentDir, attempt); dir != retired {
		t.Fatalf("found %q want %q", dir, retired)
	}
	journal := func() *agent.JAttempt {
		j, err := agent.ReadJournal(filepath.Join(retired, "journal.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		return j.Attempts[attempt]
	}
	told := ""
	record := func(verification string) error { told = verification; return nil }

	// With the report pending and the attempt awaiting the operator the
	// retired directory is kept.
	if why := agent.RetiredRule(retired); why != "awaiting_operator" {
		t.Fatalf("before: %q", why)
	}
	// A process of the attempt is alive: refused, not signalled.
	res, code := closeInDirectory(retired, rec, false, record)
	if code == 0 || res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 || journal().OperatorConfirmed() || told != "" {
		t.Fatalf("alive: %+v %d", res, code)
	}
	if err := syscall.Kill(sleeper.Process.Pid, 0); err != nil {
		t.Fatal("the process was signalled")
	}
	// Not even the operator's assertion closes it over a live process.
	if res, code := closeInDirectory(retired, rec, true, record); code == 0 || res.State != nodeproto.RecoveryProcessesAlive || journal().OperatorConfirmed() {
		t.Fatalf("asserted over a live process: %+v %d", res, code)
	}
	// Another node's confirmation, worker or epoch is refused.
	for name, bad := range map[string]postgres.OperatorRecovery{
		"node":   {AttemptID: attempt, NodeID: domain.NewID(), WorkerID: worker, LeaseEpoch: 1},
		"worker": {AttemptID: attempt, NodeID: node, WorkerID: domain.NewID(), LeaseEpoch: 1},
		"epoch":  {AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 2},
	} {
		if res, code := closeInDirectory(retired, bad, false, record); code == 0 || res.State != nodeproto.RecoveryRejected || journal().OperatorConfirmed() {
			t.Fatalf("%s: %+v %d", name, res, code)
		}
	}
	// The process is gone: closed, the controller told with the label, the
	// acknowledgement journaled, nothing removed.
	_ = syscall.Kill(-sleeper.Process.Pid, syscall.SIGKILL)
	_ = sleeper.Wait()
	res, code = closeInDirectory(retired, rec, false, record)
	a := journal()
	if code != 0 || res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup || !a.OperatorConfirmed() || told != nodeproto.VerifiedIdentityAndGroup || !a.OperatorAcked {
		t.Fatalf("gone: %+v %d told=%q %+v", res, code, told, a)
	}
	if _, err := os.Stat(filepath.Join(retired, "data", "ws-"+attempt)); err != nil {
		t.Fatal("closing removed the working copy")
	}
	// The pending report did not keep the directory: its rule lets it go.
	if why := agent.RetiredRule(retired); why != "" {
		t.Fatalf("retired directory still kept: %s", why)
	}
	// Again: converges.
	if res, code := closeInDirectory(retired, rec, false, record); code != 0 || res.Verification != nodeproto.VerifiedAlreadyConfirmed {
		t.Fatalf("again: %+v %d", res, code)
	}
	// Grace: the confirmation is minutes old, so a cleanup over a day lists the
	// directory as kept (grace). Backdated by three days it is listed with the
	// reason operator_confirmed, and nothing is removed.
	aged(t, filepath.Join(retired, "data", "ws-"+attempt), filepath.Join(retired, "data"), filepath.Join(retired, "journal.jsonl"), filepath.Join(retired, "node.json"), filepath.Join(retired, "agent.lock"), retired)
	listing := func() *nodeDataCleanup {
		var rep cleanupReport
		if code := cleanNode(agentDir, agentDir, 24*time.Hour, false, &rep, io.Discard); code != 0 {
			t.Fatalf("cleanNode %d", code)
		}
		return rep.NodeData
	}
	if n := listing(); len(n.Entries) != 0 || len(n.Kept) != 1 || n.Kept[0].Kept != "grace" {
		t.Fatalf("within the period: %+v", n)
	}
	backdateConfirmation(t, retired, attempt)
	aged(t, filepath.Join(retired, "journal.jsonl"), retired)
	n := listing()
	listed := false
	for _, e := range n.Entries {
		if e.Path == retired && e.Kind == "retired_agent" && e.Released == "operator_confirmed" {
			listed = true
		}
	}
	if !listed || len(n.Kept) != 0 {
		t.Fatalf("cleanup listing: %+v", n)
	}
	// An agent that holds its state lock is refused.
	held := filepath.Join(root, "held")
	retiredAgent(t, held, node, attempt, worker, taskGone)
	unlock, err := agent.LockStateDir(held)
	if err != nil {
		t.Fatal(err)
	}
	if res, code := closeInDirectory(held, rec, false, record); code == 0 || res.Code != "agent_running_or_lock_unreadable" {
		t.Fatalf("running agent: %+v %d", res, code)
	}
	unlock()
}

// TC-701: the explicit way out for what the node cannot verify. Without
// --operator-checked the command answers like the offer: unverifiable, with
// the code and what to check by hand, the journal untouched and the controller
// not told. With it the attempt closes with the label operator_asserted; the
// agent's state lock is held for the whole check and write (an agent cannot
// start in between), and the acknowledgement is journaled after the controller
// was told.
func TestCloseRecoveredAttemptNeedsTheOperatorsAssertion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "agent.retired-2")
	node, worker, attempt := domain.NewID(), domain.NewID(), domain.NewID()
	rec := postgres.OperatorRecovery{AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 1}
	retiredAgent(t, dir, node, attempt, worker, taskUnnamed)
	told := ""
	lockHeld := false
	record := func(verification string) error {
		told = verification
		// While the journal is being written the agent's lock is ours.
		_, err := agent.LockStateDir(dir)
		lockHeld = errors.Is(err, agent.ErrStateLocked)
		return nil
	}
	res, code := closeInDirectory(dir, rec, false, record)
	if code == 0 || res.State != nodeproto.RecoveryUnverifiable || res.Code != nodeproto.RecoveryIdentityMissing || told != "" {
		t.Fatalf("without the assertion: %+v %d", res, code)
	}
	hint := handHint(res.Code, filepath.Join(dir, "data", "ws-"+attempt))
	if !strings.Contains(hint, "ps") || !strings.Contains(hint, filepath.Join(dir, "data", "ws-"+attempt)) {
		t.Fatalf("hint %q", hint)
	}
	res, code = closeInDirectory(dir, rec, true, record)
	j, err := agent.ReadJournal(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	a := j.Attempts[attempt]
	if code != 0 || res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedOperatorAsserted || told != nodeproto.VerifiedOperatorAsserted ||
		!a.OperatorConfirmed() || !a.OperatorAcked || !lockHeld {
		t.Fatalf("with the assertion: %+v %d told=%q lockHeld=%v %+v", res, code, told, lockHeld, a)
	}
	// The flag belongs to --close-recovered-attempt only, and the command takes
	// no other action's flags.
	var out, errb bytes.Buffer
	for _, args := range [][]string{
		{"cleanup", "--operator-checked"},
		{"cleanup", "--close-recovered-attempt", attempt, "--apply"},
	} {
		if code := run(context.Background(), args, &out, &errb); code != 2 {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
}

// TC-699 (cleanup): after the operator's confirmation reached a directory (and
// a full period has passed since it), codeye cleanup lists its working copy
// and the snapshot copy that was kept only for it as removable with the reason
// operator_confirmed (a dry run removes nothing) and --apply removes them by
// age. A confirmation younger than the period keeps them (grace).
func TestCleanupListsWhatAnOperatorConfirmationReleased(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "agent")
	attempt, worker, node := domain.NewID(), domain.NewID(), domain.NewID()
	retiredAgent(t, state, node, attempt, worker, taskGone)
	snapshot := filepath.Join(state, "data", "acquire-1")
	if err := os.MkdirAll(snapshot, 0o700); err != nil {
		t.Fatal(err)
	}
	dirs := []string{snapshot, filepath.Join(state, "data", "ws-"+attempt)}
	aged(t, dirs...)
	cleanup := func(extra ...string) cleanupReport {
		var out, errb bytes.Buffer
		args := append([]string{"cleanup", "--agent-state-dir", state, "--older-than", "1d", "--format", "json"}, extra...)
		if code := run(context.Background(), args, &out, &errb); code != 0 {
			t.Fatalf("%d %s", code, errb.String())
		}
		var rep cleanupReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	if rep := cleanup(); len(rep.NodeData.Entries) != 0 || len(rep.NodeData.Kept) != 2 {
		t.Fatalf("before: %+v", rep.NodeData)
	}
	j, err := agent.OpenJournal(filepath.Join(state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	res := agent.ConfirmOperatorRecovery(j, node, nodeproto.OperatorRecovery{AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 1}, false, nil)
	_ = j.Close()
	if res.State != nodeproto.RecoveryAcknowledged {
		t.Fatalf("%+v", res)
	}
	// Minutes after the confirmation: kept for the rest of the period.
	rep := cleanup("--apply")
	if len(rep.NodeData.Entries) != 0 || len(rep.NodeData.Kept) != 2 {
		t.Fatalf("grace: %+v", rep.NodeData)
	}
	for _, e := range rep.NodeData.Kept {
		if e.Kept != "grace" {
			t.Fatalf("entry %+v", e)
		}
	}
	backdateConfirmation(t, state, attempt)
	rep = cleanup()
	if len(rep.NodeData.Entries) != 2 || len(rep.NodeData.Kept) != 0 {
		t.Fatalf("dry run: %+v", rep.NodeData)
	}
	for _, e := range rep.NodeData.Entries {
		if e.Released != "operator_confirmed" {
			t.Fatalf("entry %+v", e)
		}
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("the dry run removed %s", d)
		}
	}
	cleanup("--apply")
	for _, d := range dirs {
		if _, err := os.Stat(d); err == nil {
			t.Fatalf("%s was kept", d)
		}
	}
}

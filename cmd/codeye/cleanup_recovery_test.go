//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

// retiredAgent builds an agent state directory (name) of node, whose journal
// shows attempt (worker, epoch 1) finished with an uncertain cleanup after a
// task process (pid, when pid > 0) ended uncertain, with an old working copy.
func retiredAgent(t *testing.T, dir, node, attempt, worker string, pid int) {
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
	recs := []agent.Record{{Kind: agent.RecAttemptAssigned, AttemptID: attempt, WorkerID: worker, RunID: domain.NewID(), Epoch: 1}}
	if pid > 0 {
		id, err := procid.Read(pid)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs,
			agent.Record{Kind: agent.RecIntent, AttemptID: attempt, Intent: "task_exec_started", TaskKey: "t", Ordinal: 1},
			agent.Record{Kind: agent.RecProcessStarted, AttemptID: attempt, TaskKey: "t", Ordinal: 1, PID: pid, StartTime: id.StartTime, PGID: id.PGID, Containment: string(executor.ContainmentProcessGroup)},
			agent.Record{Kind: agent.RecProcessEnded, AttemptID: attempt, TaskKey: "t", Ordinal: 1, Cleanup: string(executor.CleanupUncertain)})
	}
	recs = append(recs, agent.Record{Kind: agent.RecAttemptDone, AttemptID: attempt, Outcome: "failed", CleanupState: "uncertain"})
	for _, r := range recs {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
}

// TC-699 (retired directory): an operator who confirmed the recovery on the
// controller closes the attempt in a directory no agent can answer from (a
// retired or stopped agent's), after the node's own checks. A directory of
// another node, another worker or lease epoch, a running agent, or a process
// of the attempt still alive is refused and the journal stays as it was.
// Nothing is removed.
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
	closed := func() bool {
		j, err := agent.ReadJournal(filepath.Join(retired, "journal.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		return j.Attempts[attempt].OperatorConfirmed()
	}

	// A process of the attempt is alive: refused, not signalled.
	res, code := closeInDirectory(retired, rec)
	if code == 0 || res.State != nodeproto.RecoveryProcessesAlive || res.ProcessesAlive != 1 || closed() {
		t.Fatalf("alive: %+v %d", res, code)
	}
	if err := syscall.Kill(sleeper.Process.Pid, 0); err != nil {
		t.Fatal("the process was signalled")
	}
	// Another node's confirmation, worker or epoch is refused.
	for name, bad := range map[string]postgres.OperatorRecovery{
		"node":   {AttemptID: attempt, NodeID: domain.NewID(), WorkerID: worker, LeaseEpoch: 1},
		"worker": {AttemptID: attempt, NodeID: node, WorkerID: domain.NewID(), LeaseEpoch: 1},
		"epoch":  {AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 2},
	} {
		if res, code := closeInDirectory(retired, bad); code == 0 || res.State != nodeproto.RecoveryRejected || closed() {
			t.Fatalf("%s: %+v %d", name, res, code)
		}
	}
	// The process is gone: closed, nothing removed.
	_ = syscall.Kill(-sleeper.Process.Pid, syscall.SIGKILL)
	_ = sleeper.Wait()
	res, code = closeInDirectory(retired, rec)
	if code != 0 || res.State != nodeproto.RecoveryAcknowledged || res.Verification != nodeproto.VerifiedIdentityAndGroup || !closed() {
		t.Fatalf("gone: %+v %d", res, code)
	}
	if _, err := os.Stat(filepath.Join(retired, "data", "ws-"+attempt)); err != nil {
		t.Fatal("closing removed the working copy")
	}
	// The retired directory is no longer kept: its rule lets it go by age and
	// codeye cleanup lists it with the reason.
	if why := agent.RetiredRule(retired); why != "" {
		t.Fatalf("retired directory still kept: %s", why)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, p := range []string{filepath.Join(retired, "data", "ws-"+attempt), filepath.Join(retired, "data"), filepath.Join(retired, "journal.jsonl"), filepath.Join(retired, "node.json"), retired} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	var rep cleanupReport
	if code := cleanNode(agentDir, agentDir, 24*time.Hour, false, &rep, io.Discard); code != 0 {
		t.Fatalf("cleanNode %d", code)
	}
	listed := false
	for _, e := range rep.NodeData.Entries {
		if e.Path == retired && e.Kind == "retired_agent" && e.Released == "operator_confirmed" {
			listed = true
		}
	}
	if !listed || len(rep.NodeData.Kept) != 0 {
		t.Fatalf("cleanup listing: %+v", rep.NodeData)
	}
	// Again: converges.
	if res, code := closeInDirectory(retired, rec); code != 0 || res.Verification != nodeproto.VerifiedAlreadyConfirmed {
		t.Fatalf("again: %+v %d", res, code)
	}
	// An agent that holds its state lock is refused.
	held := filepath.Join(root, "held")
	retiredAgent(t, held, node, attempt, worker, 0)
	f, err := os.OpenFile(filepath.Join(held, "agent.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if res, code := closeInDirectory(held, rec); code == 0 || res.Code != "agent_running_or_lock_unreadable" {
		t.Fatalf("running agent: %+v %d", res, code)
	}
}

// TC-699 (cleanup): after the operator's confirmation reached a directory,
// codeye cleanup lists its working copy and the snapshot copy that was kept
// only for it as removable with the reason operator_confirmed (a dry run
// removes nothing) and --apply removes them by age.
func TestCleanupListsWhatAnOperatorConfirmationReleased(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "agent")
	attempt, worker, node := domain.NewID(), domain.NewID(), domain.NewID()
	retiredAgent(t, state, node, attempt, worker, 0)
	snapshot := filepath.Join(state, "data", "acquire-1")
	if err := os.MkdirAll(snapshot, 0o700); err != nil {
		t.Fatal(err)
	}
	dirs := []string{snapshot, filepath.Join(state, "data", "ws-"+attempt)}
	old := time.Now().Add(-48 * time.Hour)
	for _, d := range dirs {
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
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
	if _, err := ConfirmForTest(j, node, worker, attempt); err != nil {
		t.Fatal(err)
	}
	_ = j.Close()
	rep := cleanup()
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

// ConfirmForTest writes the node's acknowledgement of an operator
// confirmation, as the agent does on a heartbeat.
func ConfirmForTest(j *agent.Journal, node, worker, attempt string) (nodeproto.OperatorRecoveryResult, error) {
	res := agent.ConfirmOperatorRecovery(j, node, nodeproto.OperatorRecovery{AttemptID: attempt, NodeID: node, WorkerID: worker, LeaseEpoch: 1}, nil)
	if res.State != nodeproto.RecoveryAcknowledged {
		return res, context.DeadlineExceeded
	}
	return res, nil
}

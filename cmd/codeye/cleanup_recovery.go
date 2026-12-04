package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// `codeye cleanup --close-recovered-attempt ATTEMPT_ID` (docs/OPERATIONS.md#운영자-복구-확인):
// the operator already confirmed the recovery of the attempt on the
// controller (`codeye run recover`), but the node that ran it cannot receive
// that message: its agent was replaced (the previous state directory is kept
// as agent.retired-*), revoked, or stays stopped. The command records the
// confirmation in the journal of the agent directory that holds the attempt,
// after the checks the node itself makes (node identity, worker and lease
// epoch the controller recorded, none of the attempt's recorded processes
// alive), and tells the controller. It removes nothing: the directories are
// removed by `codeye cleanup --apply` by age like any other.

type closedAttempt struct {
	AttemptID      string `json:"attempt_id"`
	Directory      string `json:"directory"`
	State          string `json:"state"`
	Code           string `json:"code,omitempty"`
	Verification   string `json:"verification,omitempty"`
	ProcessesAlive int    `json:"processes_alive,omitempty"`
}

func closeRecoveredAttempt(ctx context.Context, config, attemptID string, out, stderr io.Writer) int {
	args := []string{}
	if config != "" {
		args = append(args, "--config", config)
	}
	cfg, layout, ok := loadInstanceConfig("cleanup", args, stderr, nil)
	if !ok {
		return 2
	}
	if err := instance.Supported(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	unlock, err := layout.Lock()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer unlock()
	opCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	store, db, err := instanceStore(opCtx, cfg, layout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "database unavailable:", err)
		return 1
	}
	defer stopStartedDB(db)
	defer store.Close()
	rec, err := store.OperatorRecoveryOf(opCtx, attemptID)
	switch {
	case errors.Is(err, postgres.ErrNoOperatorRecovery):
		fmt.Fprintln(stderr, "no operator confirmed the recovery of this attempt; run `codeye run recover` for its run first")
		return 1
	case err != nil:
		fmt.Fprintln(stderr, "cannot read the recovery confirmation:", err)
		return 1
	}
	dir, status := findAttemptDirectory(layout.AgentDir(), attemptID)
	if dir == "" {
		fmt.Fprintln(stderr, status)
		return 1
	}
	res, code := closeInDirectory(dir, rec)
	res.AttemptID = attemptID
	if code == 0 {
		if err := store.RecordRecoveryClosedByCleanup(opCtx, attemptID); err != nil {
			fmt.Fprintln(stderr, "the journal was closed, but the controller could not be told:", err)
			code = 1
		}
	}
	_ = printJSON(out, res)
	return code
}

// findAttemptDirectory returns the agent directory (the agent's own or one of
// its retired directories) whose journal knows the attempt.
func findAttemptDirectory(agentDir, attemptID string) (string, string) {
	dirs := []string{agentDir}
	parent, base := filepath.Dir(agentDir), filepath.Base(agentDir)
	if items, err := os.ReadDir(parent); err == nil {
		for _, it := range items {
			if strings.HasPrefix(it.Name(), base+".retired-") && it.IsDir() && it.Type()&fs.ModeSymlink == 0 {
				dirs = append(dirs, filepath.Join(parent, it.Name()))
			}
		}
	}
	for _, d := range dirs {
		j, err := agent.ReadJournal(filepath.Join(d, "journal.jsonl"))
		if err != nil {
			continue
		}
		if j.Attempts[attemptID] != nil {
			return d, ""
		}
	}
	return "", "no agent directory of this installation records that attempt (its node's data is on another machine, or the journal dropped it)"
}

// closeInDirectory closes the attempt in the journal of dir with the node's
// own checks. The directory must not belong to a running agent.
func closeInDirectory(dir string, rec postgres.OperatorRecovery) (closedAttempt, int) {
	res := closedAttempt{Directory: dir}
	refuse := func(code string) (closedAttempt, int) {
		res.State, res.Code = nodeproto.RecoveryRejected, code
		return res, 1
	}
	if running, err := instance.AgentStateLocked(dir); running || err != nil {
		return refuse("agent_running_or_lock_unreadable")
	}
	id, err := agent.ReadNodeID(dir)
	if err != nil {
		return refuse("node_identity_unreadable")
	}
	path := filepath.Join(dir, "journal.jsonl")
	if read, err := agent.ReadJournal(path); err != nil || read.Torn {
		return refuse("journal_unreadable")
	}
	j, err := agent.OpenJournal(path)
	if err != nil {
		return refuse("journal_unreadable")
	}
	defer j.Close()
	r := agent.ConfirmOperatorRecovery(j, id, nodeproto.OperatorRecovery{AttemptID: rec.AttemptID, NodeID: rec.NodeID, WorkerID: rec.WorkerID, LeaseEpoch: rec.LeaseEpoch}, nil)
	res.State, res.Code, res.Verification, res.ProcessesAlive = r.State, r.Code, r.Verification, r.ProcessesAlive
	if r.State != nodeproto.RecoveryAcknowledged {
		return res, 1
	}
	return res, 0
}

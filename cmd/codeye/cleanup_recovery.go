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

func closeRecoveredAttempt(ctx context.Context, config, attemptID string, asserted bool, out, stderr io.Writer) int {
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
	res, code := closeInDirectory(dir, rec, asserted, func(verification string) error {
		return store.RecordRecoveryClosedByCleanup(opCtx, attemptID, verification)
	})
	res.AttemptID = attemptID
	if code != 0 {
		if res.Code == "controller_not_told" {
			fmt.Fprintln(stderr, "the journal was closed, but the controller could not be told; run the command again")
		} else if hint := handHint(res.Code, filepath.Join(dir, "data", "ws-"+attemptID)); hint != "" {
			fmt.Fprintln(stderr, "not closed:", res.Code+":", hint)
			if res.State == nodeproto.RecoveryUnverifiable {
				fmt.Fprintln(stderr, "once you checked that by hand, run the command again with --operator-checked")
			}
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

// handHint says, for a code the node answered, what the operator has to check
// by hand before asserting it (--operator-checked). The path is printed on
// the node's own terminal only; it is not sent to the controller.
func handHint(code, workspace string) string {
	switch code {
	case nodeproto.RecoveryIdentityMissing:
		return "no process identity was recorded for a task of this attempt; check `ps` for processes using " + workspace + " (and its snapshot copy)"
	case nodeproto.RecoverySourceOpen:
		return "the source acquisition of this attempt never finished; check `ps` for a source fetch or copy using " + workspace + " and the snapshot copy under data/acquire-*"
	case nodeproto.RecoveryJournalTorn:
		return "the journal was cut, so records of this attempt may be missing; check `ps` for processes using " + workspace
	case nodeproto.RecoveryNothingToCheck:
		return "nothing recorded could be checked; check `ps` for processes using " + workspace
	case nodeproto.RecoveryGroupNotCheckable:
		return "this platform cannot list a process group; check `ps` for descendants of the attempt's processes and processes using " + workspace
	case nodeproto.RecoveryIdentityUnsupported, nodeproto.RecoveryProcessTableFailed:
		return "the process table could not be read here; check `ps` for processes using " + workspace
	case nodeproto.RecoveryNotFinished:
		return "this agent directory still shows the attempt as running; stop the agent first"
	}
	return ""
}

// closeInDirectory closes the attempt in the journal of dir with the node's
// own checks (asserted: the operator states they checked by hand what the
// node cannot verify). It holds the agent's state lock for the whole check
// and write, so an agent cannot start in between (and one that runs refuses
// it). record tells the controller; the attempt's acknowledgement is journaled
// after it succeeded.
func closeInDirectory(dir string, rec postgres.OperatorRecovery, asserted bool, record func(verification string) error) (closedAttempt, int) {
	res := closedAttempt{Directory: dir}
	refuse := func(code string) (closedAttempt, int) {
		res.State, res.Code = nodeproto.RecoveryRejected, code
		return res, 1
	}
	unlock, err := agent.LockStateDir(dir)
	if err != nil {
		return refuse("agent_running_or_lock_unreadable")
	}
	defer unlock()
	id, err := agent.ReadNodeID(dir)
	if err != nil {
		return refuse("node_identity_unreadable")
	}
	path := filepath.Join(dir, "journal.jsonl")
	read, err := agent.ReadJournal(path)
	if err != nil {
		return refuse("journal_unreadable")
	}
	if read.Torn && !asserted {
		res.State, res.Code = nodeproto.RecoveryUnverifiable, nodeproto.RecoveryJournalTorn
		return res, 1
	}
	j, err := agent.OpenJournal(path)
	if err != nil {
		return refuse("journal_unreadable")
	}
	defer j.Close()
	r := agent.ConfirmOperatorRecovery(j, id, nodeproto.OperatorRecovery{AttemptID: rec.AttemptID, NodeID: rec.NodeID, WorkerID: rec.WorkerID, LeaseEpoch: rec.LeaseEpoch}, asserted, nil)
	res.State, res.Code, res.Verification, res.ProcessesAlive = r.State, r.Code, r.Verification, r.ProcessesAlive
	if r.State != nodeproto.RecoveryAcknowledged {
		return res, 1
	}
	if record != nil {
		if err := record(r.Verification); err != nil {
			res.Code = "controller_not_told"
			return res, 1
		}
		_ = j.Append(agent.Record{Kind: agent.RecOperatorAcked, AttemptID: rec.AttemptID})
	}
	return res, 0
}

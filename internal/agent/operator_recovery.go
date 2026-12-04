package agent

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// An operator who confirmed the recovery of an attempt on the controller
// (`codeye run recover`) says that whatever the attempt left on this node
// has been dealt with. The controller offers that confirmation in the
// heartbeat response until the node answers (docs/EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길,
// decision A110). The node closes the attempt in its journal only after it
// checked what it can check itself: the attempt must be one this node ran
// (node, worker and lease epoch as journaled) and none of the processes the
// journal recorded for it may be alive. It never signals a process and it
// never removes anything: closing ends the protection of the attempt's
// working copy, and removal stays with retention (by age).

// The process checks of a confirmation (variables so a test can stand in
// for the operating system).
var (
	checkProcess = procid.Check
	groupMembers = procid.GroupMembers
)

// Codes of an unverifiable answer.
const (
	recoveryIdentityUnsupported = "process_identity_unsupported"
	recoveryProcessTableFailed  = "process_table_unreadable"
)

// processLiveness is what checking an attempt's recorded processes found.
type processLiveness struct {
	// Checked identities (a process that was started and not confirmed ended).
	Checked int
	// Alive recorded processes and members of their process groups.
	Alive int
	// Group: process groups could be listed (not on Windows).
	Group bool
	// Err: the check could not be made (Code says why).
	Err  error
	Code string
}

// attemptLiveness checks the processes the journal recorded for a. A
// process whose identity (pid and start time) matches a live process is
// alive. A recorded process that is gone may have left members in its
// process group: those count too. A live process with another start time is
// a recycled pid; the kernel does not recycle a pid while a process group
// still has that number, so the original group is empty and that process is
// not counted.
func attemptLiveness(a *JAttempt) processLiveness {
	res := processLiveness{Group: true}
	ords := make([]int, 0, len(a.Procs))
	for ord := range a.Procs {
		ords = append(ords, ord)
	}
	sort.Ints(ords)
	groups := map[int]int{}
	for _, ord := range ords {
		p := a.Procs[ord]
		if !p.Started || (p.Ended && p.Cleanup == "confirmed") {
			continue
		}
		res.Checked++
		st, err := checkProcess(p.PID, p.StartTime)
		if err != nil {
			res.Err, res.Code = err, recoveryProcessTableFailed
			if errors.Is(err, procid.ErrUnsupported) {
				res.Code = recoveryIdentityUnsupported
			}
			return res
		}
		if st == procid.Same {
			res.Alive++
			continue
		}
		// Gone, or the pid belongs to another process now. The kernel does not
		// recycle a pid while a process group still has that number, so a
		// recycled group leader (pgid == pid) means the original group is
		// empty. Any other recorded group is listed.
		if st == procid.Reused && p.PGID == p.PID {
			continue
		}
		if p.PGID <= 1 {
			// No group was recorded (a Windows job object, for one): descendants
			// cannot be checked.
			res.Group = false
			continue
		}
		n, seen := groups[p.PGID]
		if !seen {
			members, err := groupMembers(p.PGID)
			if errors.Is(err, procid.ErrUnsupported) {
				res.Group = false
				continue
			}
			if err != nil {
				res.Err, res.Code = err, recoveryProcessTableFailed
				return res
			}
			n = len(members)
			groups[p.PGID] = n
		}
		res.Alive += n
	}
	return res
}

// recordedProcesses lists "pid/pgid" of the recorded processes, for the node
// log: a pgid reused by an unrelated group after a reboot keeps an attempt at
// recovery_processes_alive, and the operator needs the numbers to see it.
func recordedProcesses(a *JAttempt) []string {
	var out []string
	for _, p := range a.Procs {
		if p.Started {
			out = append(out, strconv.Itoa(p.PID)+"/"+strconv.Itoa(p.PGID))
		}
	}
	sort.Strings(out)
	return out
}

// verification names how the node checked, for the answer and the journal.
func (r processLiveness) verification() string {
	switch {
	case r.Checked == 0:
		return nodeproto.VerifiedNoIdentity
	case !r.Group:
		return nodeproto.VerifiedIdentityOnly
	}
	return nodeproto.VerifiedIdentityAndGroup
}

// ConfirmOperatorRecovery answers one confirmation against the journal j of
// the node nodeID (the agent's own, or that of a stopped or retired agent
// directory for codeye cleanup). It writes the journal record only when every
// guard holds; answering the same confirmation again after the record was
// written (or after a crash between receiving and writing) gives the same
// answer. logf receives a code and key/value pairs (may be nil).
func ConfirmOperatorRecovery(j *Journal, nodeID string, o nodeproto.OperatorRecovery, logf func(level, code string, kv ...string)) nodeproto.OperatorRecoveryResult {
	if logf == nil {
		logf = func(string, string, ...string) {}
	}
	res := nodeproto.OperatorRecoveryResult{AttemptID: o.AttemptID}
	reject := func(code string) nodeproto.OperatorRecoveryResult {
		res.State, res.Code = nodeproto.RecoveryRejected, code
		logf("warn", "operator_recovery_rejected", "attempt_id", o.AttemptID, "reply_code", code)
		return res
	}
	if !domain.ValidID(o.AttemptID) {
		return reject(nodeproto.RecoveryUnknownAttempt)
	}
	if nodeID == "" || nodeID != o.NodeID {
		return reject(nodeproto.RecoveryNodeMismatch)
	}
	var a JAttempt
	var known bool
	j.With(func(j *Journal) {
		if p := j.Attempts[o.AttemptID]; p != nil {
			known, a = true, *p
			a.Procs = make(map[int]*JProc, len(p.Procs))
			for k, v := range p.Procs {
				c := *v
				a.Procs[k] = &c
			}
		}
	})
	switch {
	case !known:
		return reject(nodeproto.RecoveryUnknownAttempt)
	case a.WorkerID != o.WorkerID:
		return reject(nodeproto.RecoveryWorkerMismatch)
	case a.Epoch != o.LeaseEpoch:
		return reject(nodeproto.RecoveryEpochMismatch)
	case !a.Done:
		// A lease that expired while the node still runs the attempt: it may
		// end uncertain later, so the controller offers this again.
		res.State, res.Code = nodeproto.RecoveryUnverifiable, nodeproto.RecoveryNotFinished
		logf("warn", "operator_recovery_attempt_not_finished", "attempt_id", o.AttemptID)
		return res
	case a.OperatorConfirmed() || (a.CleanupState == nodeproto.CleanupConfirmed && !a.Uncertain):
		res.State, res.Verification = nodeproto.RecoveryAcknowledged, nodeproto.VerifiedAlreadyConfirmed
		return res
	}
	live := attemptLiveness(&a)
	switch {
	case live.Err != nil:
		res.State, res.Code = nodeproto.RecoveryUnverifiable, live.Code
		logf("warn", "operator_recovery_unverifiable", "attempt_id", o.AttemptID, "reply_code", live.Code)
		return res
	case live.Alive > 0:
		res.State, res.ProcessesAlive = nodeproto.RecoveryProcessesAlive, live.Alive
		logf("warn", "operator_recovery_processes_alive", "attempt_id", o.AttemptID, "alive", strconv.Itoa(live.Alive), "recorded", strings.Join(recordedProcesses(&a), ","))
		return res
	}
	res.Verification = live.verification()
	if err := j.Append(Record{Kind: RecOperatorConfirmed, AttemptID: o.AttemptID, WorkerID: a.WorkerID, Epoch: a.Epoch, Method: res.Verification, Counter: int64(live.Checked)}); err != nil {
		res.State, res.Code, res.Verification = nodeproto.RecoveryUnverifiable, nodeproto.RecoveryJournalFailed, ""
		logf("error", "operator_recovery_journal_failed", "attempt_id", o.AttemptID)
		return res
	}
	res.State = nodeproto.RecoveryAcknowledged
	logf("info", "operator_recovery_acknowledged", "attempt_id", o.AttemptID, "verification", res.Verification)
	return res
}

// applyOperatorRecovery answers one confirmation the controller offered.
func (ag *Agent) applyOperatorRecovery(o nodeproto.OperatorRecovery) nodeproto.OperatorRecoveryResult {
	nodeID := ""
	if ag.ident != nil {
		nodeID = ag.ident.NodeID
	}
	return ConfirmOperatorRecovery(ag.journal, nodeID, o, ag.log)
}

// recoveryAnswers holds the answers to offered confirmations until a
// heartbeat that carried them succeeded. The controller keeps offering a
// confirmation until it has the answer, so an answer lost with a crash is
// made again from the journal.
type recoveryAnswers map[string]nodeproto.OperatorRecoveryResult

// pending lists the answers to send, ordered, at most the protocol bound.
func (r recoveryAnswers) pending() []nodeproto.OperatorRecoveryResult {
	if len(r) == 0 {
		return nil
	}
	out := make([]nodeproto.OperatorRecoveryResult, 0, len(r))
	for _, v := range r {
		out = append(out, v)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].AttemptID < out[b].AttemptID })
	if len(out) > nodeproto.MaxOperatorRecoveries {
		out = out[:nodeproto.MaxOperatorRecoveries]
	}
	return out
}

// sent forgets the answers a successful heartbeat carried (an answer
// replaced meanwhile by a newer one stays).
func (r recoveryAnswers) sent(sent []nodeproto.OperatorRecoveryResult) {
	for _, s := range sent {
		if cur, ok := r[s.AttemptID]; ok && cur == s {
			delete(r, s.AttemptID)
		}
	}
}

package agent

import (
	"errors"
	"runtime"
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
// decision A110). The node closes the attempt in its journal on its own only
// when it can verify what made the cleanup uncertain: the attempt must be one
// this node ran (node, worker and lease epoch as journaled), every process the
// journal recorded for it (its tasks and its worker) must be gone with its
// process group empty, and nothing may be unrecorded (an intent without an
// identity, an open source acquisition, a torn journal). Otherwise it keeps
// protecting the working copy and says why; the way out is the operator's
// explicit act on the node (codeye cleanup --close-recovered-attempt
// --operator-checked). It never signals a process and never removes
// anything: closing ends the protection of the attempt's working copy, and
// removal stays with retention (by age).

// The process checks of a confirmation (variables so a test can stand in
// for the operating system).
var (
	checkProcess = procid.Check
	groupMembers = procid.GroupMembers
	hostOS       = runtime.GOOS
)

// processLiveness is what checking an attempt's recorded processes found.
type processLiveness struct {
	// Evidence counts the recorded identities verified gone, the tasks whose
	// end was confirmed and a worker recorded as exited.
	Evidence int
	// Alive recorded processes and members of their process groups.
	Alive int
	// NoGroup: a recorded process had no process group that could be listed
	// (a Windows job object, or a platform that cannot list groups).
	NoGroup bool
	// Err: the check could not be made (Code says why).
	Err  error
	Code string
	// Unverified is the first reason (a nodeproto.Recovery* code) the node
	// cannot verify the attempt on its own, "" when it can.
	Unverified string
}

// attemptLiveness checks the processes the journal recorded for a and its
// worker w (nil: none recorded). A process whose identity (pid and start
// time) matches a live process is alive. A recorded process that is gone may
// have left members in its process group: those count too. A live process
// with another start time is a recycled pid; when it was a group leader
// (pgid == pid) the kernel does not recycle the number while the group has
// members, so the original group is empty and it is not counted.
func attemptLiveness(a *JAttempt, w *JWorker, torn bool) processLiveness {
	var res processLiveness
	groups := map[int]int{}
	// entity checks one recorded process (pid, start time, group).
	entity := func(pid int, start uint64, pgid int) bool {
		st, err := checkProcess(pid, start)
		if err != nil {
			res.Err, res.Code = err, nodeproto.RecoveryProcessTableFailed
			if errors.Is(err, procid.ErrUnsupported) {
				res.Code = nodeproto.RecoveryIdentityUnsupported
			}
			return false
		}
		if st == procid.Same {
			res.Alive++
			return true
		}
		if st == procid.Reused && pgid == pid {
			res.Evidence++
			return true
		}
		if pgid <= 1 {
			// No group was recorded (a Windows job object, for one).
			res.NoGroup = true
			res.Evidence++
			return true
		}
		n, seen := groups[pgid]
		if !seen {
			members, err := groupMembers(pgid)
			if errors.Is(err, procid.ErrUnsupported) {
				res.NoGroup = true
				res.Evidence++
				return true
			}
			if err != nil {
				res.Err, res.Code = err, nodeproto.RecoveryProcessTableFailed
				return false
			}
			n = len(members)
			groups[pgid] = n
		}
		res.Alive += n
		res.Evidence++
		return true
	}
	missing := false
	ords := make([]int, 0, len(a.Procs))
	for ord := range a.Procs {
		ords = append(ords, ord)
	}
	sort.Ints(ords)
	for _, ord := range ords {
		p := a.Procs[ord]
		switch {
		case !p.Started:
			// task_exec_started without an identity: an unidentified child may
			// exist (reconcile treats it the same way).
			missing = true
		case p.Ended && p.Cleanup == "confirmed":
			res.Evidence++
		default:
			if !entity(p.PID, p.StartTime, p.PGID) {
				return res
			}
		}
	}
	switch {
	case w == nil:
	case w.Exited:
		res.Evidence++
	case w.PID > 0:
		// The worker has no exit record: it may still write into the working
		// copy, and its task processes are in groups of their own.
		if !entity(w.PID, w.StartTime, w.PGID) {
			return res
		}
	}
	switch {
	case torn || a.TornSeen:
		res.Unverified = nodeproto.RecoveryJournalTorn
	case a.SourceOpen:
		res.Unverified = nodeproto.RecoverySourceOpen
	case missing || (w == nil && res.Evidence > 0):
		// A task start without an identity, or tasks verified but no record of
		// the worker that ran them: part of what ran is unknown.
		res.Unverified = nodeproto.RecoveryIdentityMissing
	case res.NoGroup && hostOS != "windows":
		res.Unverified = nodeproto.RecoveryGroupNotCheckable
	case res.Evidence == 0:
		res.Unverified = nodeproto.RecoveryNothingToCheck
	}
	return res
}

// recordedProcesses lists "pid/pgid" of the recorded processes, for the node
// log: a pgid reused by an unrelated group after a reboot keeps an attempt at
// recovery_processes_alive, and the operator needs the numbers to see it.
func recordedProcesses(a *JAttempt, w *JWorker) []string {
	var out []string
	for _, p := range a.Procs {
		if p.Started {
			out = append(out, "task "+strconv.Itoa(p.PID)+"/"+strconv.Itoa(p.PGID))
		}
	}
	if w != nil && !w.Exited {
		out = append(out, "worker "+strconv.Itoa(w.PID)+"/"+strconv.Itoa(w.PGID))
	}
	sort.Strings(out)
	return out
}

// verification names how the node verified, for the answer and the journal.
// It is only asked when Unverified is empty. Linux: every recorded identity
// is gone and every process group is empty. Windows: every recorded
// identity (worker and tasks) is gone; the job object a task ran in belongs
// to the agent that started it and cannot be listed afterwards, so its
// descendants were not looked at (a different label, never the Linux one).
func (r processLiveness) verification() string {
	if r.NoGroup {
		return nodeproto.VerifiedIdentityWindowsJob
	}
	return nodeproto.VerifiedIdentityAndGroup
}

// ConfirmOperatorRecovery answers one confirmation against the journal j of
// the node nodeID (the agent's own, or that of a stopped or retired agent
// directory for codeye cleanup). It writes the journal record only when every
// guard holds; answering the same confirmation again after the record was
// written (or after a crash between receiving and writing) gives the same
// answer. asserted is the operator's explicit statement, made on the node, that
// they checked by hand what the node cannot verify (codeye cleanup
// --operator-checked): it lets the attempt close with the label
// operator_asserted where the node would answer unverifiable, but never over a
// recorded process that is alive. logf receives a code and key/value pairs
// (may be nil).
func ConfirmOperatorRecovery(j *Journal, nodeID string, o nodeproto.OperatorRecovery, asserted bool, logf func(level, code string, kv ...string)) nodeproto.OperatorRecoveryResult {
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
	var w *JWorker
	var known, torn bool
	j.With(func(j *Journal) {
		torn = j.Torn
		if p := j.Attempts[o.AttemptID]; p != nil {
			known, a = true, *p
			a.Procs = make(map[int]*JProc, len(p.Procs))
			for k, v := range p.Procs {
				c := *v
				a.Procs[k] = &c
			}
			if jw := j.Workers[p.WorkerID]; jw != nil {
				c := *jw
				w = &c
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
	live := attemptLiveness(&a, w, torn)
	switch {
	case live.Err != nil && !asserted:
		res.State, res.Code = nodeproto.RecoveryUnverifiable, live.Code
		logf("warn", "operator_recovery_unverifiable", "attempt_id", o.AttemptID, "reply_code", live.Code)
		return res
	case live.Alive > 0:
		res.State, res.ProcessesAlive = nodeproto.RecoveryProcessesAlive, live.Alive
		logf("warn", "operator_recovery_processes_alive", "attempt_id", o.AttemptID, "alive", strconv.Itoa(live.Alive), "recorded", strings.Join(recordedProcesses(&a, w), ","))
		return res
	case live.Err != nil:
		// Asserted, and the process table could not be read: the operator's
		// check stands in for it.
	case live.Unverified != "" && !asserted:
		res.State, res.Code = nodeproto.RecoveryUnverifiable, live.Unverified
		logf("warn", "operator_recovery_unverifiable", "attempt_id", o.AttemptID, "reply_code", live.Unverified)
		return res
	}
	if asserted {
		res.Verification = nodeproto.VerifiedOperatorAsserted
	} else {
		res.Verification = live.verification()
	}
	if err := j.Append(Record{Kind: RecOperatorConfirmed, AttemptID: o.AttemptID, WorkerID: a.WorkerID, Epoch: a.Epoch, Method: res.Verification, Counter: int64(live.Evidence)}); err != nil {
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
	return ConfirmOperatorRecovery(ag.journal, nodeID, o, false, ag.log)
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

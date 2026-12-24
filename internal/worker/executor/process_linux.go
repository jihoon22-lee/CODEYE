//go:build linux

package executor

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const pollInterval = 20 * time.Millisecond

// reapCheckWindow bounds afterReap's wait for the emptied group to vanish
// and for escaped descendants to end. The check returns as soon as they are
// gone, so its length costs time only where cleanup would else be uncertain:
// a machine short of memory can take many seconds to let a process end. It is
// a variable only so a test of a descendant that stays can shorten it.
var reapCheckWindow = time.Minute

func platformCheck() *specError { return nil }

// linuxProc contains the main process in a new session (sid = pgid = pid).
// The main process is waited with WNOWAIT so it stays a zombie until
// cmd.Wait; that keeps the PID/PGID/SID number reserved while the executor
// signals the group, so a reused PID is never signalled.
type linuxProc struct {
	pid    int
	start  uint64
	done   chan struct{}
	escape map[int]uint64 // descendants seen outside session/group
}

func startContained(cmd *exec.Cmd) (platformProc, *startFailure) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, &startFailure{status: StatusStartFailed, code: "exec_failed", detail: startErrorDetail(err), cleanup: CleanupNotStarted}
	}
	p := &linuxProc{pid: cmd.Process.Pid, done: make(chan struct{}), escape: map[int]uint64{}}
	if st, err := readStat(p.pid); err == nil {
		p.start = st.start
	}
	go func() {
		defer close(p.done)
		for {
			var info unix.Siginfo
			err := unix.Waitid(unix.P_PID, p.pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
			if err != unix.EINTR {
				return
			}
		}
	}()
	return p, nil
}

func startErrorDetail(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.ENOEXEC):
		return "exec format error"
	case errors.Is(err, os.ErrNotExist):
		return "executable or interpreter not found"
	}
	return "process start failed"
}

func (p *linuxProc) identity() ProcessIdentity {
	return ProcessIdentity{PID: p.pid, StartTime: p.start}
}
func (p *linuxProc) exited() <-chan struct{}  { return p.done }
func (p *linuxProc) containment() Containment { return ContainmentProcessGroup }
func (p *linuxProc) release()                 {}

func (p *linuxProc) mainExited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// members returns live processes (other than the main one) whose process
// group or session is the run's, and records descendants that have already
// moved to another session/group (escape candidates).
func (p *linuxProc) members() ([]procStat, error) {
	all, err := scanProcs()
	if err != nil {
		return nil, err
	}
	var out []procStat
	children := map[int][]procStat{}
	for _, s := range all {
		children[s.ppid] = append(children[s.ppid], s)
		if s.pid != p.pid && s.live() && (s.pgrp == p.pid || s.sid == p.pid) {
			out = append(out, s)
		}
	}
	// Walk descendants of the main process and of every member.
	queue := []int{p.pid}
	for _, m := range out {
		queue = append(queue, m.pid)
	}
	seen := map[int]bool{}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		for _, c := range children[pid] {
			if c.live() && c.pgrp != p.pid && c.sid != p.pid {
				p.escape[c.pid] = c.start
			}
			queue = append(queue, c.pid)
		}
	}
	return out, nil
}

func (p *linuxProc) leftover() (bool, error) {
	m, err := p.members()
	return len(m) > 0, err
}

func (p *linuxProc) signal(sig syscall.Signal, members []procStat) {
	// The (possibly zombie) main process keeps the group number reserved.
	_ = syscall.Kill(-p.pid, sig)
	for _, m := range members {
		if m.pgrp == p.pid {
			continue
		}
		// Same session, different group: signal only if identity still matches.
		if st, err := readStat(m.pid); err == nil && st.start == m.start && st.sid == p.pid {
			_ = syscall.Kill(m.pid, sig)
		}
	}
}

// waitEmpty polls until the main process exited and no member remains. A
// failed /proc scan never counts as empty; the pinned group is still
// re-signalled so termination does not depend on /proc being readable.
func (p *linuxProc) waitEmpty(d time.Duration, resignal syscall.Signal) (empty, scanFailed bool) {
	deadline := time.Now().Add(d)
	for {
		m, err := p.members()
		if err != nil {
			scanFailed = true
		} else if len(m) == 0 && p.mainExited() {
			return true, scanFailed
		}
		if resignal != 0 {
			p.signal(resignal, m)
		}
		if time.Now().After(deadline) {
			return false, scanFailed
		}
		time.Sleep(pollInterval)
	}
}

// terminate signals the pinned process group first and unconditionally;
// /proc is only used to find same-session members, detect escapes and
// confirm emptiness. Any scan failure leaves cleanup unconfirmed. Escaped
// descendants are judged by afterReap, which runs whenever the main process
// was reaped (an unreaped main process is uncertain anyway).
func (p *linuxProc) terminate(grace, killWait time.Duration) stopReport {
	rep := stopReport{}
	m, err := p.members()
	scanFailed := err != nil
	empty := false
	if grace > 0 {
		rep.graceful = true
		p.signal(syscall.SIGTERM, m)
		var failed bool
		empty, failed = p.waitEmpty(grace, 0)
		scanFailed = scanFailed || failed
	}
	if !empty {
		m, err = p.members()
		scanFailed = scanFailed || err != nil
		p.signal(syscall.SIGKILL, m)
		// Re-signal while polling: a member may fork between scans.
		var failed bool
		empty, failed = p.waitEmpty(killWait, syscall.SIGKILL)
		scanFailed = scanFailed || failed
	}
	switch {
	case scanFailed:
		rep.note = CleanupNoteProcScanFailed
	case !empty:
		rep.note = CleanupNoteProcessesRemainAfterKill
	default:
		rep.confirmed = true
	}
	return rep
}

// escapedAlive is conservative: an unreadable escape candidate counts as alive.
func (p *linuxProc) escapedAlive() bool {
	for pid, start := range p.escape {
		st, err := readStat(pid)
		if err != nil {
			if processGone(err) {
				continue
			}
			return true
		}
		if st.start == start && st.live() {
			return true
		}
	}
	return false
}

// afterReap waits up to reapCheckWindow for the run to be gone: the pinned
// group empty and every escape candidate ended. An escapee is never
// signalled, but one that was only slow to exit after its parent died (it
// noticed a closed pipe, finished a write) is no longer seen alive after a
// short wait; one still alive at the end of the window leaves cleanup
// uncertain (A17, A138). With no escape candidate the check returns as soon
// as the group is gone, as before.
func (p *linuxProc) afterReap() (bool, string) {
	// After reaping, an empty group yields ESRCH. Only probe (signal 0):
	// the number is no longer reserved, so it is never signalled here.
	// Members killed moments ago may remain as zombies until init reaps
	// them; zombies are dead, so fall back to a live-member scan.
	deadline := time.Now().Add(reapCheckWindow)
	groupGone, escaped := false, false
	for {
		groupGone = groupGone || errors.Is(syscall.Kill(-p.pid, 0), syscall.ESRCH)
		escaped = p.escapedAlive()
		if (groupGone && !escaped) || time.Now().After(deadline) {
			break
		}
		time.Sleep(pollInterval)
	}
	note := ""
	if !groupGone {
		m, err := p.members()
		switch {
		case err != nil:
			note = CleanupNoteProcScanFailed
		case len(m) > 0:
			note = CleanupNoteProcessGroupStillPresent
		}
		// The scan may have found a new escape candidate under a member
		// that ended meanwhile; it was not given the wait.
		escaped = escaped || p.escapedAlive()
	}
	if escaped {
		note = joinNote(CleanupNoteEscapedDescendantAlive, note)
	}
	return note == "", note
}

func (p *linuxProc) observe(r *ResourceReport) {}

func fillExit(res *Result, ps *os.ProcessState) {
	if ps == nil {
		return
	}
	res.Resources.UserCPU = ps.UserTime()
	res.Resources.SystemCPU = ps.SystemTime()
	res.Resources.CPUScope = "main_process_and_reaped_children"
	if ru, ok := ps.SysUsage().(*syscall.Rusage); ok && ru != nil {
		res.Resources.PeakMemoryBytes = ru.Maxrss * 1024
		res.Resources.PeakMemoryScope = "main_process_rusage"
	}
	ws, ok := ps.Sys().(syscall.WaitStatus)
	if !ok {
		return
	}
	switch {
	case ws.Exited():
		code := ws.ExitStatus()
		res.ExitCode = &code
	case ws.Signaled():
		res.Signal = unix.SignalName(ws.Signal())
	}
}

type procStat struct {
	pid, ppid, pgrp, sid int
	state                byte
	start                uint64
}

func (s procStat) live() bool { return s.state != 'Z' && s.state != 'X' && s.state != 'x' }

func readStat(pid int) (procStat, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procStat{}, err
	}
	return parseStat(pid, string(b))
}

// parseStat parses /proc/<pid>/stat; comm may contain spaces and ')'.
func parseStat(pid int, s string) (procStat, error) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return procStat{}, errors.New("malformed stat")
	}
	f := strings.Fields(s[i+2:])
	// f[0]=state(3) f[1]=ppid(4) f[2]=pgrp(5) f[3]=session(6) ... f[19]=starttime(22)
	if len(f) < 20 || len(f[0]) == 0 {
		return procStat{}, errors.New("malformed stat")
	}
	st := procStat{pid: pid, state: f[0][0]}
	var err error
	if st.ppid, err = strconv.Atoi(f[1]); err != nil {
		return st, err
	}
	if st.pgrp, err = strconv.Atoi(f[2]); err != nil {
		return st, err
	}
	if st.sid, err = strconv.Atoi(f[3]); err != nil {
		return st, err
	}
	if st.start, err = strconv.ParseUint(f[19], 10, 64); err != nil {
		return st, err
	}
	return st, nil
}

// processGone reports errors meaning the process no longer exists.
func processGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

func scanProcs() ([]procStat, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]procStat, 0, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		st, err := readStat(pid)
		if err != nil {
			if processGone(err) {
				continue // exited while scanning
			}
			return nil, err // EMFILE, EACCES, ...: cannot see the tree
		}
		out = append(out, st)
	}
	return out, nil
}

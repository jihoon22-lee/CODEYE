//go:build windows

package executor

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const pollInterval = 20 * time.Millisecond

func platformCheck() *specError { return nil }

// jobAccounting mirrors JOBOBJECT_BASIC_ACCOUNTING_INFORMATION (48 bytes).
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// The calls that read and set a Job take the address of v as a plain number.
// Nothing keeps that number right when the stack v is on moves, and the call
// itself can make the stack grow: the system then writes where v was, and a
// Job with processes in it reads as empty. Pinning v puts it on the heap,
// where it stays until the call has returned.
func queryJob[T any](job windows.Handle, class int32, v *T) error {
	var pin runtime.Pinner
	pin.Pin(v)
	defer pin.Unpin()
	return windows.QueryInformationJobObject(job, class, uintptr(unsafe.Pointer(v)), uint32(unsafe.Sizeof(*v)), nil)
}

func setJob[T any](job windows.Handle, class uint32, v *T) error {
	var pin runtime.Pinner
	pin.Pin(v)
	defer pin.Unpin()
	_, err := windows.SetInformationJobObject(job, class, uintptr(unsafe.Pointer(v)), uint32(unsafe.Sizeof(*v)))
	return err
}

// winProc contains the main process in a dedicated Job Object. The process
// is created suspended, assigned to the job, and only then resumed, so no
// child can be created outside the job. The job has KILL_ON_JOB_CLOSE and no
// BREAKAWAY_OK, so descendants cannot leave it and die if the agent exits.
type winProc struct {
	pid   int
	start uint64
	proc  windows.Handle
	job   windows.Handle
	stop  windows.Handle
	done  chan struct{}
	quit  chan struct{}
	// settled describes the reading that made leftover report a member.
	settled string
}

func startContained(cmd *exec.Cmd) (platformProc, *startFailure) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		detail := "process start failed"
		if errors.Is(err, os.ErrPermission) {
			detail = "permission denied"
		}
		return nil, &startFailure{status: StatusStartFailed, code: "exec_failed", detail: detail, cleanup: CleanupNotStarted}
	}
	p := &winProc{pid: cmd.Process.Pid, done: make(chan struct{}), quit: make(chan struct{})}
	fail := func(code, detail string) (platformProc, *startFailure) {
		// The process never ran user code; terminate it (job first if any).
		if p.job != 0 {
			_ = windows.TerminateJobObject(p.job, 1)
		}
		_ = cmd.Process.Kill()
		cleanup, note := CleanupConfirmed, ""
		waited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(waited) }()
		select {
		case <-waited:
		case <-time.After(10 * time.Second):
			cleanup, note = CleanupUncertain, CleanupNoteSuspendedProcessNotReaped
		}
		p.closeHandles()
		return nil, &startFailure{status: StatusUnsupported, code: code, detail: detail, cleanup: cleanup, note: note}
	}
	// cmd.Process holds a handle, so the PID cannot be reused here.
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.pid))
	if err != nil {
		return fail("job_object_unavailable", "cannot open process handle for job assignment")
	}
	p.proc = h
	var ct, et, kt, ut windows.Filetime
	if windows.GetProcessTimes(h, &ct, &et, &kt, &ut) == nil {
		p.start = uint64(ct.HighDateTime)<<32 | uint64(ct.LowDateTime)
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fail("job_object_unavailable", "CreateJobObject failed")
	}
	p.job = job
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	if err := setJob(job, windows.JobObjectExtendedLimitInformation, &limits); err != nil {
		return fail("job_object_unavailable", "cannot set KILL_ON_JOB_CLOSE")
	}
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		return fail("job_object_assign_failed", "AssignProcessToJobObject failed")
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fail("job_object_unavailable", "CreateEvent failed")
	}
	p.stop = stop
	if code, detail := resumeOnlyThread(uint32(p.pid)); code != "" {
		return fail(code, detail)
	}
	go p.waitExit()
	return p, nil
}

// resumeOnlyThread resumes the single primary thread of a suspended process.
// More than one thread, or a suspend count other than 1, is refused because
// the process state would not be the one created by this executor.
func resumeOnlyThread(pid uint32) (string, string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return "resume_failed", "thread snapshot failed"
	}
	defer windows.CloseHandle(snap)
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var tids []uint32
	for err = windows.Thread32First(snap, &entry); err == nil; err = windows.Thread32Next(snap, &entry) {
		if entry.OwnerProcessID == pid {
			tids = append(tids, entry.ThreadID)
		}
	}
	if len(tids) != 1 {
		return "resume_failed", "suspended process does not have exactly one thread"
	}
	th, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, tids[0])
	if err != nil {
		return "resume_failed", "OpenThread failed"
	}
	defer windows.CloseHandle(th)
	prev, err := windows.ResumeThread(th)
	if err != nil || prev != 1 {
		return "resume_failed", "unexpected suspend count"
	}
	return "", ""
}

func (p *winProc) waitExit() {
	defer close(p.quit)
	ev, err := windows.WaitForMultipleObjects([]windows.Handle{p.proc, p.stop}, false, windows.INFINITE)
	if err == nil && ev == windows.WAIT_OBJECT_0 {
		close(p.done)
	}
}

func (p *winProc) identity() ProcessIdentity { return ProcessIdentity{PID: p.pid, StartTime: p.start} }
func (p *winProc) exited() <-chan struct{}   { return p.done }
func (p *winProc) containment() Containment  { return ContainmentJobObject }

func (p *winProc) mainExited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *winProc) accounting() (jobAccounting, error) {
	var info jobAccounting
	err := queryJob(p.job, windows.JobObjectBasicAccountingInformation, &info)
	return info, err
}

// jobProcessIDs mirrors JOBOBJECT_BASIC_PROCESS_ID_LIST (two DWORDs, then a
// ULONG_PTR array, which starts at offset 8 on 386, amd64 and arm64) with
// room for a few entries.
type jobProcessIDs struct {
	assigned uint32
	listed   uint32
	ids      [8]uintptr
}

// readJob reads the Job's membership. The PID list is read only when the
// accounting still counts an active process.
func (p *winProc) readJob() (jobReading, error) {
	info, err := p.accounting()
	if err != nil {
		return jobReading{}, err
	}
	var list jobProcessIDs
	r := jobReading{active: info.ActiveProcesses, capacity: len(list.ids)}
	if r.active == 0 {
		return r, nil
	}
	err = queryJob(p.job, windows.JobObjectBasicProcessIdList, &list)
	// ERROR_MORE_DATA still fills the buffer.
	r.moreData = errors.Is(err, windows.ERROR_MORE_DATA)
	if err != nil && !r.moreData {
		return r, err
	}
	r.assigned = list.assigned
	r.ids = append([]uintptr(nil), list.ids[:min(int(list.listed), len(list.ids))]...)
	return r, nil
}

// jobState classifies one reading (see classifyJob). Right after the main
// process handle is signalled the Job has been seen to still count that
// process, listed under its own PID or not listed at all, so one reading
// that is not empty does not prove a leftover; callers that decide on it
// settle first.
func (p *winProc) jobState() (jobVerdict, error) {
	r, err := p.readJob()
	if err != nil {
		return jobOthers, err
	}
	return classifyJob(r, p.pid), nil
}

// leftover reports a member other than the main process only if the Job is
// still not empty after up to jobSettle of re-reading; terminate then kills
// it. A descendant that outlives the main process stays listed under its own
// PID for the whole settle, so it is still reported.
func (p *winProc) leftover() (bool, error) {
	var last jobReading
	v, err := settleJob(func() (jobVerdict, error) {
		r, err := p.readJob()
		if err != nil {
			return jobOthers, err
		}
		last = r
		return classifyJob(r, p.pid), nil
	}, jobSettle, pollInterval)
	if err == nil && v != jobEmpty {
		p.settled = describeJobReading(last, p.pid, v)
	}
	return v != jobEmpty, err
}

// leftoverDetail is the description recorded by leftover.
func (p *winProc) leftoverDetail() string { return p.settled }

// terminate has no graceful phase: Windows has no portable SIGTERM for
// console tools, so the whole job is terminated at once. Cleanup is
// confirmed only on an empty reading after the main process has exited.
func (p *winProc) terminate(_, killWait time.Duration) stopReport {
	if err := windows.TerminateJobObject(p.job, 1); err != nil {
		return stopReport{note: CleanupNoteTerminateJobFailed}
	}
	deadline := time.Now().Add(killWait)
	for {
		v, err := p.jobState()
		if err != nil {
			return stopReport{note: CleanupNoteJobQueryFailed}
		}
		if v == jobEmpty && p.mainExited() {
			return stopReport{confirmed: true}
		}
		if time.Now().After(deadline) {
			return stopReport{note: CleanupNoteJobProcessesRemainAfterKill}
		}
		time.Sleep(pollInterval)
	}
}

// afterReap confirms an empty Job after the main process was reaped, with
// the same settle as leftover.
func (p *winProc) afterReap() (bool, string) {
	v, err := settleJob(p.jobState, jobSettle, pollInterval)
	if err != nil {
		return false, CleanupNoteJobQueryFailed
	}
	if v != jobEmpty {
		return false, CleanupNoteJobProcessesRemain
	}
	return true, ""
}

func (p *winProc) observe(r *ResourceReport) {
	if info, err := p.accounting(); err == nil {
		r.UserCPU = time.Duration(info.TotalUserTime) * 100
		r.SystemCPU = time.Duration(info.TotalKernelTime) * 100
		r.CPUScope = "job"
	}
	var ext windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if queryJob(p.job, windows.JobObjectExtendedLimitInformation, &ext) == nil {
		r.PeakMemoryBytes = int64(ext.PeakJobMemoryUsed)
		r.PeakMemoryScope = "job"
	}
}

// release closes the job handle; KILL_ON_JOB_CLOSE terminates anything that
// is somehow still inside (cleanup is then already reported uncertain).
func (p *winProc) release() {
	if p.stop != 0 {
		_ = windows.SetEvent(p.stop)
		<-p.quit
	}
	p.closeHandles()
}

func (p *winProc) closeHandles() {
	for _, h := range []*windows.Handle{&p.stop, &p.proc, &p.job} {
		if *h != 0 {
			_ = windows.CloseHandle(*h)
			*h = 0
		}
	}
}

func fillExit(res *Result, ps *os.ProcessState) {
	if ps == nil {
		return
	}
	code := ps.ExitCode()
	res.ExitCode = &code
	res.Resources.UserCPU = ps.UserTime()
	res.Resources.SystemCPU = ps.SystemTime()
	res.Resources.CPUScope = "main_process"
}

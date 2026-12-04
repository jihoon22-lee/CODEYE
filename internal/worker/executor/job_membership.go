package executor

import "time"

// jobSettle bounds how long a Windows Job is re-read after the main process
// has exited (and again after it is reaped) before members other than the
// main process are treated as leftovers. Around a process exit the Job can
// still count a member that its PID list no longer shows, and before the
// settle rule the list was trusted on the first read. No documented duration
// exists for that window; 250 ms is chosen to let an exit path that was
// preempted for a long Windows Server scheduling quantum finish, and the
// Windows tests log the measured time to empty. A real leftover is reported
// (and killed) at most this much later than it would be without the settle.
const jobSettle = 250 * time.Millisecond

// jobReading is one read of a Job's membership: ActiveProcesses from the
// basic accounting information and, when that is not zero, the
// JOBOBJECT_BASIC_PROCESS_ID_LIST fields.
type jobReading struct {
	active   uint32    // ActiveProcesses
	assigned uint32    // NumberOfAssignedProcesses
	ids      []uintptr // ProcessIdList[0:NumberOfProcessIdsInList]
	capacity int       // ProcessIdList entries the buffer had room for
	moreData bool      // the query returned ERROR_MORE_DATA
}

type jobVerdict int

const (
	// jobEmpty: no member other than the main process, whose PID cannot have
	// been reused because the executor holds its handle.
	jobEmpty jobVerdict = iota
	// jobUnresolved: the Job counts more members than it listed although the
	// buffer had room. The documented meaning of a short list is a buffer
	// that is too small, which is not the case here; it is read as a member
	// that is counted while it exits. It is not yet known to be gone.
	jobUnresolved
	// jobOthers: a member other than the main process is listed, or the
	// list did not fit (then at least one listed member is not the main one).
	jobOthers
)

func (v jobVerdict) String() string {
	switch v {
	case jobEmpty:
		return "empty"
	case jobUnresolved:
		return "unresolved"
	default:
		return "others"
	}
}

// classifyJob interprets one reading. Only jobEmpty means the Job holds
// nothing but the exited main process.
func classifyJob(r jobReading, mainPID int) jobVerdict {
	if r.active == 0 {
		return jobEmpty
	}
	if r.moreData || (len(r.ids) >= r.capacity && r.assigned > uint32(len(r.ids))) {
		return jobOthers
	}
	for _, id := range r.ids {
		if int(id) != mainPID {
			return jobOthers
		}
	}
	if r.assigned > uint32(len(r.ids)) {
		return jobUnresolved
	}
	return jobEmpty
}

// settleJob reads the Job until a reading is jobEmpty or bound has passed
// and returns the verdict of the last reading. A member that is still there
// when the bound ends is reported; one that disappears earlier was not left
// behind. A read error ends the wait at once.
func settleJob(read func() (jobVerdict, error), bound, interval time.Duration) (jobVerdict, error) {
	deadline := time.Now().Add(bound)
	for {
		v, err := read()
		if err != nil || v == jobEmpty {
			return v, err
		}
		if !time.Now().Before(deadline) {
			return v, nil
		}
		time.Sleep(min(interval, max(time.Until(deadline), 0)))
	}
}

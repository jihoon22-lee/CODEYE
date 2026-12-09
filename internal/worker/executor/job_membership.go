package executor

import (
	"fmt"
	"time"
)

// jobSettle bounds how long a Windows Job is re-read after the main process
// has exited (and again after it is reaped) before members other than the
// main process are treated as leftovers. Around a process exit the Job can
// still count a member that its PID list no longer shows, and a tool that has
// a console of its own leaves its console host (conhost.exe) in the Job for a
// while after it exits. That console host is not exempted by name, so it must
// be waited out. No documented duration exists for either. On GitHub's Windows
// runner the console host was gone within 23 ms in one run, within 114 ms in
// another, still there after 250 ms in an executor run that otherwise ended
// normally (a false leftover), and up to 1.5 s in a run that read the Job in a
// tight loop. 2 s covers the longest of these. A plain exit costs nothing
// extra, because the wait ends at the first empty reading. A real leftover is
// reported (and killed) at most this much later than it would be without the
// settle, and a descendant that ends on its own within the bound is not
// reported.
const jobSettle = 2 * time.Second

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
// behind. The reported reading is one that began at or after the bound: a
// reading taken early and returned late (the goroutine was descheduled inside
// or right after the query) says nothing about the Job at the end of the
// bound, so it is read again instead of being reported. A read error ends the
// wait at once.
func settleJob(read func() (jobVerdict, error), bound, interval time.Duration) (jobVerdict, error) {
	deadline := time.Now().Add(bound)
	for {
		began := time.Now()
		v, err := read()
		if err != nil || v == jobEmpty {
			return v, err
		}
		if !began.Before(deadline) {
			return v, nil
		}
		time.Sleep(min(interval, max(time.Until(deadline), 0)))
	}
}

// describeJobReading says what a reading that ended a settle showed, without
// naming any process: how many members were listed besides the main process,
// whether the list was complete, and the counts the Job gave. It goes into
// the result of a run reported as having left processes behind, so that a
// false report can be told from a real one afterwards.
func describeJobReading(r jobReading, mainPID int, v jobVerdict) string {
	others := 0
	for _, id := range r.ids {
		if int(id) != mainPID {
			others++
		}
	}
	return fmt.Sprintf("job members after %s: %s, active=%d assigned=%d listed=%d listed_besides_main=%d list_incomplete=%v",
		jobSettle, v, r.active, r.assigned, len(r.ids), others, r.moreData)
}

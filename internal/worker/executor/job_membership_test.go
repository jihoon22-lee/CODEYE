package executor

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestClassifyJob(t *testing.T) {
	const mainPID = 4242
	cases := []struct {
		name string
		r    jobReading
		want jobVerdict
	}{
		{"nothing active", jobReading{capacity: 8}, jobEmpty},
		{"stale count, list empty", jobReading{active: 1, capacity: 8}, jobEmpty},
		{"exited main still listed", jobReading{active: 1, assigned: 1, ids: []uintptr{mainPID}, capacity: 8}, jobEmpty},
		// The reading that made a plain exit look like a leftover: the exiting
		// main process is counted but no longer listed.
		{"counted but not listed", jobReading{active: 1, assigned: 1, capacity: 8}, jobUnresolved},
		{"main listed, one more counted", jobReading{active: 2, assigned: 2, ids: []uintptr{mainPID}, capacity: 8}, jobUnresolved},
		{"descendant listed", jobReading{active: 2, assigned: 2, ids: []uintptr{mainPID, 77}, capacity: 8}, jobOthers},
		{"only descendant listed", jobReading{active: 1, assigned: 1, ids: []uintptr{77}, capacity: 8}, jobOthers},
		{"descendant listed, main unlisted", jobReading{active: 2, assigned: 2, ids: []uintptr{77}, capacity: 8}, jobOthers},
		{"more data", jobReading{active: 9, assigned: 9, ids: []uintptr{mainPID}, capacity: 1, moreData: true}, jobOthers},
		{"full buffer, more counted", jobReading{active: 3, assigned: 3, ids: []uintptr{mainPID, 77}, capacity: 2}, jobOthers},
	}
	for _, c := range cases {
		if got := classifyJob(c.r, mainPID); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// scripted returns the verdicts in order and then repeats the last one.
func scripted(vs ...jobVerdict) (func() (jobVerdict, error), *int) {
	n := 0
	return func() (jobVerdict, error) {
		v := vs[min(n, len(vs)-1)]
		n++
		return v, nil
	}, &n
}

func TestSettleJobReturnsOnFirstEmptyReading(t *testing.T) {
	read, n := scripted(jobUnresolved, jobOthers, jobEmpty, jobOthers)
	v, err := settleJob(read, 10*time.Second, time.Millisecond)
	if err != nil || v != jobEmpty || *n != 3 {
		t.Fatalf("verdict=%s err=%v reads=%d", v, err, *n)
	}
}

func TestSettleJobReportsMemberStillPresentAtBound(t *testing.T) {
	for _, last := range []jobVerdict{jobOthers, jobUnresolved} {
		read, n := scripted(jobUnresolved, last)
		begin := time.Now()
		v, err := settleJob(read, 60*time.Millisecond, 10*time.Millisecond)
		elapsed := time.Since(begin)
		if err != nil || v != last {
			t.Fatalf("verdict=%s err=%v, want %s", v, err, last)
		}
		if elapsed < 60*time.Millisecond || elapsed > 2*time.Second || *n < 2 {
			t.Fatalf("elapsed=%s reads=%d", elapsed, *n)
		}
	}
}

// A reading that was taken before the bound but returned after it (the
// goroutine stalled) must not decide the outcome: the Job is read once more,
// and a member that is gone by then was not left behind.
func TestSettleJobDoesNotReportAStaleReading(t *testing.T) {
	const bound = 40 * time.Millisecond
	n := 0
	read := func() (jobVerdict, error) {
		n++
		if n == 1 {
			v := jobOthers
			time.Sleep(3 * bound) // the stall: the reading is old when it returns
			return v, nil
		}
		return jobEmpty, nil
	}
	v, err := settleJob(read, bound, time.Millisecond)
	if err != nil || v != jobEmpty || n != 2 {
		t.Fatalf("verdict=%s err=%v reads=%d", v, err, n)
	}
}

// A member that is still there on a reading that began after the bound is
// reported, however the earlier readings were spaced.
func TestSettleJobReportsMemberOnTheReadingAfterTheBound(t *testing.T) {
	const bound = 40 * time.Millisecond
	begin := time.Now()
	var last time.Time
	read := func() (jobVerdict, error) { last = time.Now(); return jobOthers, nil }
	v, err := settleJob(read, bound, 5*time.Millisecond)
	if err != nil || v != jobOthers || last.Sub(begin) < bound {
		t.Fatalf("verdict=%s err=%v last reading at %s", v, err, last.Sub(begin))
	}
}

func TestSettleJobStopsOnReadError(t *testing.T) {
	boom := errors.New("query failed")
	n := 0
	v, err := settleJob(func() (jobVerdict, error) { n++; return jobOthers, boom }, 10*time.Second, time.Millisecond)
	if !errors.Is(err, boom) || v != jobOthers || n != 1 {
		t.Fatalf("verdict=%s err=%v reads=%d", v, err, n)
	}
}

// The wait after a plain exit has to outlast the console host that a tool
// with a console of its own leaves in the Job: one executor run on a CI
// runner saw it still there after 250 ms, and a Job read in a tight loop saw
// it for 1.5 s.
func TestJobSettleOutlastsTheConsoleHostLinger(t *testing.T) {
	if jobSettle < 1500*time.Millisecond+250*time.Millisecond {
		t.Fatalf("jobSettle = %s", jobSettle)
	}
}

// A member that is gone before the bound is not reported, however late in the
// bound it goes; one that is still there when the bound ends is.
func TestSettleJobAtTheProductionBound(t *testing.T) {
	const bound = 120 * time.Millisecond
	begin := time.Now()
	v, err := settleJob(func() (jobVerdict, error) {
		if time.Since(begin) > bound*3/4 {
			return jobEmpty, nil
		}
		return jobOthers, nil
	}, bound, 5*time.Millisecond)
	if err != nil || v != jobEmpty {
		t.Fatalf("a member that left before the bound: verdict=%s err=%v", v, err)
	}
	v, _ = settleJob(func() (jobVerdict, error) { return jobOthers, nil }, bound, 5*time.Millisecond)
	if v != jobOthers {
		t.Fatalf("a member still there at the bound: verdict=%s", v)
	}
}

func TestDescribeJobReading(t *testing.T) {
	const mainPID = 4242
	got := describeJobReading(jobReading{active: 2, assigned: 2, ids: []uintptr{mainPID, 77}, capacity: 8}, mainPID, jobOthers)
	for _, want := range []string{"others", "active=2", "listed=2", "listed_besides_main=1", "list_incomplete=false"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "77") || strings.Contains(got, "4242") {
		t.Errorf("%q names a process", got)
	}
	got = describeJobReading(jobReading{active: 1, assigned: 1, capacity: 8}, mainPID, jobUnresolved)
	if !strings.Contains(got, "unresolved") || !strings.Contains(got, "listed_besides_main=0") {
		t.Errorf("%q", got)
	}
}

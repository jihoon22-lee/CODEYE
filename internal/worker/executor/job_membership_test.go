package executor

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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

// memberKind sorts a Job member other than the main process by what it can
// be after a plain exit, in the measurement of how the Job looks then.
type memberKind int

const (
	// memberHost: the console host (conhost.exe) that Windows creates for a
	// tool that has a console of its own. It is a member for a moment after
	// the tool exits.
	memberHost memberKind = iota
	// memberGone: the process had already terminated when it was looked at;
	// the Job still counted it.
	memberGone
	// memberTool: anything else, including a running process that cannot be
	// identified. A plain exit must leave none of these behind.
	memberTool
)

// classifyMember sorts a member by its image base name ("" when it could not
// be read) and whether its process had already terminated. The console host
// is recognised by name only here, in the measurement; the executor does not
// exempt any image from its leftover verdict.
func classifyMember(image string, terminated bool) memberKind {
	switch {
	case terminated:
		return memberGone
	case strings.EqualFold(image, "conhost.exe"):
		return memberHost
	default:
		return memberTool
	}
}

// membershipGiveUp ends the observation of one plain exit whose Job is still
// not empty. The executor waits jobSettle for the Job to empty and reports
// what remains after that, so the measurement keeps watching for twice that
// long: a member that is gone between jobSettle and this bound is a late
// teardown the executor would have reported, and one that is still there at
// this bound is a Job that does not empty.
const membershipGiveUp = 2 * jobSettle

// membershipSummary describes how a Job looked between the moment the main
// process handle was signalled and the first empty reading.
type membershipSummary struct {
	Runs          int            `json:"runs"`
	NotEmptyFirst int            `json:"not_empty_first"`
	Shapes        map[string]int `json:"shapes"`
	// OtherImages counts, per image base name, the members other than the
	// main process that were seen (once per run and process).
	OtherImages map[string]int `json:"other_images"`
	// ToolImages is the part of OtherImages that is neither the console host
	// nor a process that had already terminated.
	ToolImages map[string]int `json:"tool_images"`
	// MaxToNoTool is the longest time after the exit until a reading showed
	// no member of kind memberTool; MaxToEmpty until the Job was empty,
	// console host included. Both are timed only for runs whose first reading
	// was not already that way.
	MaxToNoTool time.Duration `json:"max_to_no_tool"`
	MaxToEmpty  time.Duration `json:"max_to_empty"`
	// HostPastSettle counts runs in which a console host was still listed
	// after jobSettle. The executor would report such a member as a leftover.
	HostPastSettle int      `json:"host_past_settle"`
	NeverEmpty     int      `json:"never_empty"`
	Errors         []string `json:"errors"`
}

// problems lists what a plain exit must not show: a read error, a Job that
// never became empty, or a member that is not the console host (or already
// terminated) still there after jobSettle. A console host that leaves later
// than jobSettle is not a problem of this measurement; it is counted in
// HostPastSettle for the log.
func (s membershipSummary) problems() []string {
	var out []string
	if len(s.Errors) > 0 {
		out = append(out, "read errors: "+strings.Join(s.Errors, "; "))
	}
	if s.NeverEmpty > 0 {
		out = append(out, "the Job was not empty "+membershipGiveUp.String()+" after the exit in "+strconv.Itoa(s.NeverEmpty)+" runs")
	}
	if s.MaxToNoTool > jobSettle {
		out = append(out, "a member other than the console host stayed for "+s.MaxToNoTool.String()+", longer than the settle bound "+jobSettle.String()+": "+strings.Join(sortedKeys(s.ToolImages), ", "))
	}
	return out
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (s membershipSummary) check(t *testing.T, label string) {
	t.Helper()
	b, _ := json.Marshal(s)
	t.Logf("%s: max time to no tool member %s, to empty %s, console host past the settle bound in %d of %d runs (settle bound %s): %s",
		label, s.MaxToNoTool, s.MaxToEmpty, s.HostPastSettle, s.Runs, jobSettle, b)
	for _, p := range s.problems() {
		t.Errorf("%s: %s", label, p)
	}
}

func TestClassifyMember(t *testing.T) {
	cases := []struct {
		image      string
		terminated bool
		want       memberKind
	}{
		{"conhost.exe", false, memberHost},
		{"CONHOST.EXE", false, memberHost},
		{"conhost.exe", true, memberGone},
		{"", true, memberGone},
		{"", false, memberTool},
		{"(no image name)", false, memberTool},
		{"codeye.test.exe", false, memberTool},
		{"conhost.exe.bak", false, memberTool},
	}
	for _, c := range cases {
		if got := classifyMember(c.image, c.terminated); got != c.want {
			t.Errorf("classifyMember(%q, %v) = %d, want %d", c.image, c.terminated, got, c.want)
		}
	}
}

// A console host that stays well past the settle bound is only counted; a
// member that is not the console host, a Job that never empties, and a read
// error are failures.
func TestMembershipProblems(t *testing.T) {
	host := membershipSummary{Runs: 15, MaxToEmpty: 1500 * time.Millisecond, MaxToNoTool: 40 * time.Millisecond, HostPastSettle: 11}
	if p := host.problems(); len(p) != 0 {
		t.Fatalf("a slow console host alone must not fail: %v", p)
	}
	tool := host
	tool.MaxToNoTool = jobSettle + time.Millisecond
	tool.ToolImages = map[string]int{"codeye.test.exe": 1}
	if p := tool.problems(); len(p) != 1 || !strings.Contains(p[0], "codeye.test.exe") {
		t.Fatalf("a lingering tool process must fail: %v", p)
	}
	never := host
	never.NeverEmpty = 1
	if len(never.problems()) != 1 {
		t.Fatalf("a Job that never empties must fail: %v", never.problems())
	}
	failed := host
	failed.Errors = []string{"read: boom"}
	if len(failed.problems()) != 1 {
		t.Fatalf("a read error must fail: %v", failed.problems())
	}
}

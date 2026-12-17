package review

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// pairsCaller answers from the request content only: the same request gets
// the same answer whatever runs beside it. Each answer comes after a delay
// drawn from the seed and the request digest, outside any lock, so the
// completion order changes with the seed and the degree of parallelism.
// fault, when it returns true, replaces the scripted answer.
type pairsCaller struct {
	noExploration
	script map[string]func(int, opencode.Request) opencode.Reply
	fault  func(q opencode.Request) (opencode.Reply, bool)
	// onCall runs before each answer with the number of calls so far.
	onCall func(n int)

	mu       sync.Mutex
	seed     uint64
	delay    time.Duration
	calls    int
	inFlight int
	peak     int
	digests  []string
}

func (c *pairsCaller) set(seed uint64, delay time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seed, c.delay, c.calls, c.inFlight, c.peak, c.digests = seed, delay, 0, 0, 0, nil
}

func (c *pairsCaller) Review(ctx context.Context, _ executor.Runner, q opencode.Request) opencode.Reply {
	digest := domain.Digest([]byte(opencode.Prompt(q)))
	c.mu.Lock()
	c.calls++
	n := c.calls
	c.inFlight++
	c.peak = max(c.peak, c.inFlight)
	c.digests = append(c.digests, digest)
	seed, delay, onCall := c.seed, c.delay, c.onCall
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inFlight--
		c.mu.Unlock()
	}()
	if onCall != nil {
		onCall(n)
	}
	reply := opencode.Reply{Model: "fake/scripted", Version: opencode.Version, RequestDigest: digest}
	if delay > 0 {
		h := fnv.New64a()
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], seed)
		h.Write(b[:])
		h.Write([]byte(digest))
		select {
		case <-time.After(time.Duration(h.Sum64() % uint64(delay))):
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		reply.Reason = "cancelled"
		return reply
	}
	var r opencode.Reply
	if c.fault != nil {
		if f, ok := c.fault(q); ok {
			r = f
		}
	}
	if r.Output == nil && r.Reason == "" {
		fn := c.script[q.Role]
		if fn == nil {
			r = opencode.Reply{Reason: "model_unavailable"}
		} else {
			r = fn(1, q)
		}
	}
	r.Model, r.Version, r.RequestDigest = reply.Model, reply.Version, digest
	if r.Reason == "model_not_configured" {
		// The client sends nothing without a model and digests nothing.
		r.Model, r.Version, r.RequestDigest = "", "", ""
	}
	if r.Usage == nil {
		r.Usage = &opencode.Usage{Input: int64(len(q.Input)), Output: 50}
	}
	return r
}

// pairsFixture is a run whose tasks before the concurrent region have run
// once; every variant runs the region on a copy of that scratch.
type pairsFixture struct {
	j       analysis.Job
	h       analysis.Handler
	caller  *pairsCaller
	plan    []analysis.TaskSpec
	before  map[string]analysis.TaskResult
	start   int
	end     int
	ceiling int
	// capOf is each task's call bound the runs must keep (nil:
	// record.TaskMaxCalls).
	capOf func(task string) int
}

// newPairsFixture is the admission tree (files of fns functions with
// diagnostics) with a README, so the plan has module slices, the contract
// follow-up and triage slots, at the smallest request budget.
func newPairsFixture(t *testing.T, files, fns, ceiling int) *pairsFixture {
	t.Helper()
	return newPairsFixtureWith(t, files, fns, ceiling, nil)
}

// newPairsFixtureWith is newPairsFixture with more files in the tree.
func newPairsFixtureWith(t *testing.T, files, fns, ceiling int, extra map[string]string) *pairsFixture {
	t.Helper()
	tree, names, diags := admissionTree(files, fns)
	tree["README.md"] = "# Triage\n\nThe functions return the larger of two values.\n"
	for name, text := range extra {
		tree[name] = text
	}
	j := treeJob(t, tree)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000a01", "0195f3a0-0000-7000-8000-000000000a02"
	script := triageReviewScript(t)
	script["interpret"] = func(_ int, q opencode.Request) opencode.Reply {
		return asJSON(map[string]any{"hypotheses": []map[string]any{}, "limits": []map[string]any{{"observation_ids": []string{decodeAs[interpretInput](t, q).Observations[0].ID}, "statement": "도구 메시지만으로는 영향을 판단할 수 없다."}}})
	}
	caller := &pairsCaller{script: script}
	h, err := discovery.Wrap(Handler{Static: admissionStatic(t, names, diags), Caller: caller, MaxCalls: ceiling,
		Budget: Budget{RequestBytes: MinRequestBytes}}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, len(plan))
	for i, p := range plan {
		keys[i] = p.Key
	}
	f := &pairsFixture{j: j, h: h, caller: caller, plan: plan, before: map[string]analysis.TaskResult{}, ceiling: ceiling}
	f.start, f.end = NewSchedule(keys).Region()
	if f.end != len(plan) || !slices.Contains(keys, record.TaskContract) || !slices.ContainsFunc(keys[f.start:], func(k string) bool { return strings.HasPrefix(k, "review.triage.") }) {
		t.Fatalf("region %d..%d of %v", f.start, f.end, keys)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	for _, task := range plan[:f.start] {
		f.before[task.Key] = h.Run(ctx, j, task, nil)
	}
	return f
}

func (f *pairsFixture) keys() []string {
	out := make([]string, len(f.plan))
	for i, p := range f.plan {
		out[i] = p.Key
	}
	return out
}

// pairsRun is what one execution of the region left: every task's result,
// the review record and scope bytes, the count file's lines (sorted: their
// order follows completion) and the report built from it all.
type pairsRun struct {
	results map[string]analysis.TaskResult
	files   map[string][]byte
	counts  []string
	report  []byte
	peak    int
	waits   int
}

// copyTree copies the files of src into a new directory.
func copyTree(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// run executes the region with the given degree of parallelism (0: one
// after another without a schedule, the earlier sequential path), seed and
// largest answer delay. setup may adjust the schedule; ctx may be cancelled
// by the caller's onCall.
func (f *pairsFixture) run(t *testing.T, ctx context.Context, parallel int, seed uint64, delay time.Duration, setup func(*Schedule)) pairsRun {
	t.Helper()
	j := f.j
	j.Scratch = copyTree(t, f.j.Scratch)
	f.caller.set(seed, delay)
	results := map[string]analysis.TaskResult{}
	var mu sync.Mutex
	exec := func(ctx context.Context, i int) {
		task := f.plan[i]
		res := f.h.Run(ctx, j, task, nil)
		mu.Lock()
		results[task.Key] = res
		mu.Unlock()
	}
	base := WithAttemptSourceIndex(ctx, j)
	waits := 0
	if parallel == 0 {
		for i := f.start; i < f.end; i++ {
			if base.Err() != nil {
				break
			}
			exec(base, i)
		}
	} else {
		s := NewSchedule(f.keys())
		if setup != nil {
			setup(s)
		}
		sctx := WithSchedule(base, s)
		s.Run(sctx, parallel, func(i int) bool {
			if sctx.Err() != nil {
				return false
			}
			exec(sctx, i)
			return true
		})
		s.ledger.mu.Lock()
		waits = s.ledger.waits
		s.ledger.mu.Unlock()
	}
	out := pairsRun{results: results, files: map[string][]byte{}, waits: waits}
	f.caller.mu.Lock()
	out.peak = f.caller.peak
	f.caller.mu.Unlock()
	entries, err := os.ReadDir(j.Scratch)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "review.") || name == "review.calls" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(j.Scratch, name))
		if err != nil {
			t.Fatal(err)
		}
		out.files[name] = b
	}
	out.counts = countedCalls(t, j)
	slices.Sort(out.counts)
	if ctx.Err() == nil {
		all := map[string]analysis.TaskResult{}
		for k, v := range f.before {
			all[k] = v
		}
		for k, v := range results {
			all[k] = v
		}
		r, err := report.Build(exampleInput(t, j, f.h, f.plan, all, &exampleIDs{n: 0xa00}), report.DefaultRegistry())
		if err != nil {
			t.Fatal(err)
		}
		if err := report.ValidateBuilt(r); err != nil {
			t.Fatal(err)
		}
		if out.report, err = report.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// same fails unless b is a with the same results, records, scope, counted
// calls and report bytes.
func samePairsRun(t *testing.T, label string, a, b pairsRun) {
	t.Helper()
	for k, ra := range a.results {
		rb, ok := b.results[k]
		if !ok || ra.Status != rb.Status || ra.Reason != rb.Reason || !slices.Equal(ra.Limitations, rb.Limitations) || len(ra.Artifacts) != len(rb.Artifacts) {
			t.Fatalf("%s: %s %+v, want %+v", label, k, rb, ra)
		}
	}
	if len(a.results) != len(b.results) {
		t.Fatalf("%s: %d results, want %d", label, len(b.results), len(a.results))
	}
	for name, ba := range a.files {
		if bb, ok := b.files[name]; !ok || string(ba) != string(bb) {
			t.Fatalf("%s: %s differs", label, name)
		}
	}
	if len(a.files) != len(b.files) {
		t.Fatalf("%s: files %d, want %d", label, len(b.files), len(a.files))
	}
	if !slices.Equal(a.counts, b.counts) {
		t.Fatalf("%s: counted calls differ:\n%v\n%v", label, b.counts, a.counts)
	}
	if string(a.report) != string(b.report) {
		t.Fatalf("%s: report differs", label)
	}
}

// statusOf counts the region results by status.
func statusOf(r pairsRun) map[domain.TaskStatus]int {
	out := map[domain.TaskStatus]int{}
	for _, res := range r.results {
		out[res.Status]++
	}
	return out
}

// The harness matrix: degrees of parallelism × seeds. Under -race each run
// is several times slower, so the race build checks the shared state with
// three degrees and one seed and the plain build runs the whole matrix.
var pairsParallel, pairsSeeds = func() ([]int, int) {
	if raceDetector {
		return []int{1, 4, 8}, 1
	}
	return []int{1, 2, 4, 8}, 3
}()

// checkPairs runs the region of f one after another without a schedule
// (the earlier execution) and then at every degree of parallelism with
// several seeds, and requires the same results, records, counted calls and
// report each time, within the ceiling.
func checkPairs(t *testing.T, f *pairsFixture, setup func(*Schedule)) (ref pairsRun, waited int) {
	t.Helper()
	ref = f.run(t, t.Context(), 0, 0, 0, nil)
	if len(ref.counts) > f.ceiling {
		t.Fatalf("reference made %d calls over the ceiling %d", len(ref.counts), f.ceiling)
	}
	if setup != nil {
		// The fault seam needs a schedule; compare to one at parallelism 1.
		ref = f.run(t, t.Context(), 1, 0, 0, setup)
	}
	if v := capViolations(ref.counts, f.capOf); len(v) != 0 {
		t.Fatalf("reference: tasks over their call bound %v", v)
	}
	peak := 0
	for _, p := range pairsParallel {
		for seed := range uint64(pairsSeeds) {
			got := f.run(t, t.Context(), p, seed+1, 2*time.Millisecond, setup)
			samePairsRun(t, fmt.Sprintf("parallel %d seed %d", p, seed+1), ref, got)
			if v := capViolations(got.counts, f.capOf); len(v) != 0 {
				t.Fatalf("parallel %d seed %d: tasks over their call bound %v", p, seed+1, v)
			}
			if p == 1 && got.peak != 1 {
				t.Fatalf("parallel 1 had %d requests in flight", got.peak)
			}
			peak = max(peak, got.peak)
			if p > 1 {
				waited += got.waits
			}
		}
	}
	t.Logf("region calls %d, statuses %v, most requests in flight %d, decisions that waited %d", len(ref.counts)-len(countedCallsBefore(t, f)), statusOf(ref), peak, waited)
	return ref, waited
}

// capViolations are the tasks of counts (one counted call per line) that
// made more calls than their bound: the schedule's assumption for an
// unfinished unit. capOf nil is record.TaskMaxCalls.
func capViolations(counts []string, capOf func(string) int) []string {
	if capOf == nil {
		capOf = record.TaskMaxCalls
	}
	per := map[string]int{}
	for _, k := range counts {
		per[k]++
	}
	var out []string
	for k, n := range per {
		if n > capOf(k) {
			out = append(out, fmt.Sprintf("%s:%d>%d", k, n, capOf(k)))
		}
	}
	slices.Sort(out)
	return out
}

// limitUnitTasks lowers the call bound of every task of the schedule's units
// to n, as if the roles made more calls than the bound the schedule
// assumes.
func limitUnitTasks(n int) func(*Schedule) {
	return func(s *Schedule) {
		l := s.ledger
		for k := range l.taskCap {
			l.taskCap[k] = n
		}
		for u, unit := range s.units {
			s.units[u].cap = n * len(unit.tasks)
			l.caps[u] = n * len(unit.tasks)
			l.leadCaps[u] = 0
			for k, member := range l.unitOf {
				if member == u && followupTask(k) {
					l.leadCaps[u] += n
				}
			}
		}
	}
}

// TC-312: the bound the schedule assumes for an unfinished pair is enforced,
// not assumed. With the bound lowered to one call per task, every role that
// would repair or retry asks for a call past it: that call is refused
// (review_call_cap_exceeded), no task is counted past its bound, and the
// result is still the same at every degree of parallelism.
func TestPairsTaskCallBoundIsEnforced(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 30, 40, 99)
	f.caller.fault = repairFault
	region := func(k string) bool {
		_, _, slice := record.SliceTask(k)
		_, _, triage := record.TriageTask(k)
		return slice || triage || k == record.TaskContract
	}
	f.capOf = func(k string) int {
		if region(k) {
			return 1
		}
		return record.TaskMaxCalls(k)
	}
	ref, _ := checkPairs(t, f, limitUnitTasks(1))
	refused := 0
	for k, r := range ref.results {
		if r.Reason == reasonCallCapExceeded {
			refused++
			if r.Status != domain.TaskFailed || !region(k) {
				t.Fatalf("%s %+v", k, r)
			}
		}
	}
	if refused == 0 {
		t.Fatal("no call past the lowered bound was asked for")
	}
	// The check the harness runs catches a task over its bound.
	over := []string{"review.investigate.s001", "review.investigate.s001", "review.investigate.s001", "review.investigate.s001", record.TaskContract, record.TaskContract}
	if v := capViolations(over, nil); !slices.Equal(v, []string{"review.investigate.s001:4>3"}) {
		t.Fatalf("violations %v", v)
	}
}

// TC-312: a task's call past its own bound (record.TaskMaxCalls) is refused
// with errCallCapExceeded and not counted, with and without a schedule.
func TestTaskCallBoundRefusesTheNextCall(t *testing.T) {
	keys := []string{"review.investigate.s001", "review.verify.s001", record.TaskContract}
	for _, scheduled := range []bool{false, true} {
		j := analysis.Job{Scratch: t.TempDir()}
		ctx := t.Context()
		if scheduled {
			ctx = WithSchedule(ctx, NewSchedule(keys))
		}
		for _, task := range []string{"review.investigate.s001", record.TaskContract} {
			s := &roleStage{ctx: ctx, j: j, task: task}
			for i := range record.TaskMaxCalls(task) {
				if ok, err := s.callsBelow(100, true); !ok || err != nil {
					t.Fatalf("scheduled %v %s call %d: %v %v", scheduled, task, i+1, ok, err)
				}
			}
			if ok, err := s.callsBelow(100, true); ok || !errors.Is(err, errCallCapExceeded) {
				t.Fatalf("scheduled %v %s past its bound: %v %v", scheduled, task, ok, err)
			}
			// A check that records no call is not a call.
			if ok, err := s.callsBelow(100, false); !ok || err != nil {
				t.Fatalf("scheduled %v %s check: %v %v", scheduled, task, ok, err)
			}
		}
		if v := capViolations(countedCalls(t, j), nil); len(v) != 0 {
			t.Fatalf("scheduled %v: counted past the bound %v", scheduled, v)
		}
	}
}

// countedCallsBefore are the calls the tasks before the region made.
func countedCallsBefore(t *testing.T, f *pairsFixture) []string {
	t.Helper()
	return countedCalls(t, f.j)
}

// TC-312: plenty of calls: every slice fits, the triage takes what the
// slices leave and runs beside them; the result does not depend on the
// degree of parallelism or the order answers arrive in.
func TestPairsPlentyOfCalls(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 8, 40, 99)
	ref, _ := checkPairs(t, f, nil)
	if n := statusOf(ref)[domain.TaskBudgetExhausted]; n != 0 {
		t.Fatalf("%d tasks budget_exhausted with plenty of calls", n)
	}
}

// TC-312: the ceiling is reached mid-way: some slices are admitted and the
// rest refused, the triage holds its share; the same slots are admitted at
// every degree of parallelism.
func TestPairsCeilingReachedMidway(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 30, 40, 20)
	ref, waited := checkPairs(t, f, nil)
	if waited == 0 {
		t.Fatal("no decision waited for an earlier pair at the ceiling")
	}
	if hold := ref.files["review.triage.hold"]; string(hold) != "2" {
		t.Fatalf("triage hold %q, want one pair", hold)
	}
	st := statusOf(ref)
	if st[domain.TaskBudgetExhausted] == 0 || st[domain.TaskSucceeded] == 0 {
		t.Fatalf("statuses %v, want admitted and refused slots", st)
	}
}

// repairFault makes the first answer of every other request (by digest) a
// reply that is not JSON and the answer asked again a rejected output, so
// pairs spend their repair calls and compete for the last calls.
func repairFault(q opencode.Request) (opencode.Reply, bool) {
	var in struct {
		Repair *struct {
			OutputErrors []string `json:"output_errors"`
		} `json:"repair"`
	}
	if json.Unmarshal(q.Input, &in) != nil || q.Role == "triage" {
		return opencode.Reply{}, false
	}
	h := fnv.New32a()
	h.Write(q.Input)
	switch {
	case in.Repair == nil && h.Sum32()%2 == 0:
		return opencode.Reply{Reason: "model_output_invalid"}, true
	case in.Repair != nil && slices.Equal(in.Repair.OutputErrors, []string{"output_not_json"}) && h.Sum32()%3 == 0:
		return asJSON(map[string]any{"unexpected": true}), true
	}
	return opencode.Reply{}, false
}

// TC-312: format repairs and retries compete for the last calls near the
// ceiling; the calls a pair is granted are those sequential execution
// grants.
func TestPairsRepairsCompeteNearTheCeiling(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 30, 40, 40)
	f.caller.fault = repairFault
	ref, waited := checkPairs(t, f, nil)
	if st := statusOf(ref); st[domain.TaskBudgetExhausted] == 0 || waited == 0 {
		t.Fatalf("statuses %v, %d decisions waited: want the ceiling reached", st, waited)
	}
}

// TC-312: one pair times out; the others do not stop and the result is the
// same at every degree of parallelism.
func TestPairsOnePairTimesOut(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 8, 40, 99)
	// The investigate of the first filled slot (the request that carries
	// the slot's last file) times out.
	doc := scopeOf(t, f.j)
	first := doc.Slices[0]
	path := first.Files[len(first.Files)-1].Path
	f.caller.fault = func(q opencode.Request) (opencode.Reply, bool) {
		if q.Role == "investigate" && strings.Contains(string(q.Input), `"path":"`+path+`"`) {
			return opencode.Reply{Reason: "model_timeout"}, true
		}
		return opencode.Reply{}, false
	}
	ref, _ := checkPairs(t, f, nil)
	st := statusOf(ref)
	if ref.results["review.investigate."+first.Key].Status != domain.TaskTimedOut || ref.results["review.verify."+first.Key].Status == domain.TaskSucceeded ||
		st[domain.TaskSucceeded] < 4 {
		t.Fatalf("statuses %v, want the slot timed out and the rest done", st)
	}
}

// TC-312: units whose verification makes no call and triage retries that
// halve the groups settle the same at every degree of parallelism. Every
// other slice's investigation finds no candidate, so its verification ends
// without a call and must still release the units after it; the first
// answer of each triage slot is not JSON, so the slot asks again for half of
// its groups within its own calls.
func TestPairsVerifyWithoutCallsAndTriageRetries(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 8, 40, 99)
	// The investigations of the first, third, ... filled slots (by the file
	// each one carries last) find nothing.
	var empty, emptied []string
	for i, sl := range scopeOf(t, f.j).Slices {
		if i%2 == 0 {
			empty = append(empty, `"path":"`+sl.Files[len(sl.Files)-1].Path+`"`)
			emptied = append(emptied, "review.verify."+sl.Key)
		}
	}
	f.caller.fault = func(q opencode.Request) (opencode.Reply, bool) {
		var in struct {
			Repair *json.RawMessage `json:"repair"`
		}
		if json.Unmarshal(q.Input, &in) != nil || in.Repair != nil {
			return opencode.Reply{}, false
		}
		switch {
		case q.Role == "investigate" && slices.ContainsFunc(empty, func(p string) bool { return strings.Contains(string(q.Input), p) }):
			return asJSON(map[string]any{"candidates": []map[string]any{}}), true
		case q.Role == "triage":
			return opencode.Reply{Reason: "model_output_invalid"}, true
		}
		return opencode.Reply{}, false
	}
	ref, _ := checkPairs(t, f, nil)
	per := map[string]int{}
	for _, k := range ref.counts {
		per[k]++
	}
	for _, key := range emptied {
		if ref.results[key].Status != domain.TaskSucceeded || per[key] != 0 {
			t.Fatalf("%s: %v with %d calls, want succeeded without a call", key, ref.results[key], per[key])
		}
	}
	retried := 0
	for key := range ref.results {
		if strings.HasPrefix(key, "review.triage.") && per[key] >= 2 {
			retried++
		}
	}
	if len(emptied) < 2 || retried == 0 {
		t.Fatalf("%d emptied slots, %d triage slots that asked again (calls %v): want both", len(emptied), retried, per)
	}
}

// TC-312: a slot whose every candidate cites test code alone sets them all
// aside: its verification makes no call, records candidate_not_shipped, and
// the units after it are decided as in sequential execution. The ceiling
// is low enough that later decisions wait for the units before them.
func TestPairsVerifySetsAsideEveryCandidate(t *testing.T) {
	t.Parallel()
	extra := map[string]string{}
	for i := range 8 {
		name := fmt.Sprintf("f%02d", i+1)
		extra[name+"_test.go"] = fmt.Sprintf("package triage\n\nimport \"testing\"\n\nfunc Test%s(t *testing.T) {\n\tx := 1\n\tif %s_0(&x, 0) != 1 {\n\t\tt.Fatal(\"larger\")\n\t}\n}\n", strings.ToUpper(name), name)
	}
	f := newPairsFixtureWith(t, 8, 40, 16, extra)
	f.caller.fault = func(q opencode.Request) (opencode.Reply, bool) {
		if q.Role != "investigate" {
			return opencode.Reply{}, false
		}
		in := decodeAs[investigateInput](t, q)
		if in.Repair != nil {
			return opencode.Reply{}, false
		}
		for _, e := range in.Scope.Excerpts {
			if record.PathClass(e.Path) != "" {
				return asJSON(map[string]any{"candidates": []map[string]any{{"title": "시험 코드의 단언 누락", "condition": "입력이 같은 경우", "mechanism": "단언이 한 경우만 본다.", "impact": "시험이 통과한다.",
					"improvement": "경우를 더한다.", "counterpoint": "다른 시험이 덮을 수 있다.", "evidence_ids": []string{e.ID}}}}), true
			}
		}
		return opencode.Reply{}, false
	}
	ref, waited := checkPairs(t, f, nil)
	per := map[string]int{}
	for _, k := range ref.counts {
		per[k]++
	}
	var aside []string
	for name, b := range ref.files {
		key := strings.TrimSuffix(name, ".json")
		if !strings.HasPrefix(key, "review.verify.s") {
			continue
		}
		var rec record.Record
		if err := json.Unmarshal(b, &rec); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(rec.Limitations, record.LimCandidateNotShipped) {
			if ref.results[key].Status != domain.TaskSucceeded || per[key] != 0 {
				t.Fatalf("%s: %v with %d calls, want succeeded without a call", key, ref.results[key], per[key])
			}
			aside = append(aside, key)
		}
	}
	if len(aside) == 0 || waited == 0 {
		t.Fatalf("%d slots set their candidates aside, %d decisions waited (calls %v): want both", len(aside), waited, per)
	}
	t.Logf("slots with every candidate set aside: %v", aside)
}

// scopeOf is the scope artifact review.scope wrote.
func scopeOf(t *testing.T, j analysis.Job) record.ScopeDoc {
	t.Helper()
	b, err := os.ReadFile(scopePath(j))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := record.DecodeScope(b, scopeExpect(j))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// TC-312: a count that cannot be written fails that call alone
// (review_call_count_failed); the other pairs go on.
func TestPairsCountWriteFailure(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 8, 40, 99)
	slot := scopeOf(t, f.j).Slices[1].Key
	task := "review.verify." + slot
	fault := func(s *Schedule) { s.ledger.countFault = func(k string) bool { return k == task } }
	ref, _ := checkPairs(t, f, fault)
	if r := ref.results[task]; r.Status != domain.TaskFailed || r.Reason != reasonCallCountFailed {
		t.Fatalf("%s %+v", task, r)
	}
	if slices.Contains(ref.counts, task) {
		t.Fatal("an uncounted call was counted")
	}
	if r := ref.results["review.investigate."+slot]; r.Status != domain.TaskSucceeded {
		t.Fatalf("investigate %+v", r)
	}
}

// TC-312: cancelling the attempt while requests are in flight ends every
// pair: Run returns, no task succeeds after the cancel, every waiting pair
// is released, the ceiling holds and no goroutine is left behind.
func TestPairsCancelledMidFlight(t *testing.T) {
	f := newPairsFixture(t, 30, 40, 60)
	for _, p := range pairsParallel {
		t.Run(fmt.Sprint(p), func(t *testing.T) {
			before := runtime.NumGoroutine()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.caller.onCall = func(n int) {
				if n == 6 {
					cancel()
				}
			}
			defer func() { f.caller.onCall = nil }()
			done := make(chan pairsRun, 1)
			go func() { done <- f.run(t, ctx, p, 7, 5*time.Millisecond, nil) }()
			var got pairsRun
			select {
			case got = <-done:
			case <-time.After(60 * time.Second):
				t.Fatal("the region did not end after the cancel")
			}
			if total := len(got.counts); total > f.ceiling {
				t.Fatalf("%d calls over the ceiling %d", total, f.ceiling)
			}
			if region := len(got.counts) - len(countedCallsBefore(t, f)); region > 6+p {
				t.Fatalf("%d region calls after cancelling at the sixth (parallelism %d)", region, p)
			}
			// The tasks in flight end cancelled; the rest were never
			// started (no result).
			st := statusOf(got)
			if st[domain.TaskCancelled] == 0 || st[domain.TaskFailed] != 0 || len(got.results) == f.end-f.start {
				var failed []string
				for k, r := range got.results {
					if r.Status == domain.TaskFailed {
						failed = append(failed, k+":"+r.Reason)
					}
				}
				t.Fatalf("statuses %v of %d tasks run, %d planned; failed %v", st, len(got.results), f.end-f.start, failed)
			}
			deadline := time.Now().Add(5 * time.Second)
			for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if n := runtime.NumGoroutine(); n > before+2 {
				t.Fatalf("goroutines %d after the region, %d before", n, before)
			}
		})
	}
}

// TC-312: a pair waits only while the earlier unfinished pairs could change
// its decision. With every earlier pair's worst case inside the ceiling it
// decides at once; at the ceiling it waits for them and decides as
// sequential execution does.
func TestLedgerDecidesInPlanOrder(t *testing.T) {
	keys := []string{"review.environment", "review.scope", "review.investigate.s001", "review.verify.s001", "review.investigate.s002", "review.verify.s002",
		record.TaskContract, "review.triage.t001", "review.verify.t001", "other.task"}
	s := NewSchedule(keys)
	if start, end := s.Region(); start != 2 || end != 9 || len(s.units) != 4 || !s.units[2].barrier || s.units[0].cap != 6 || s.units[2].cap != 2 {
		t.Fatalf("region %d..%d units %+v", start, end, s.units)
	}
	j := analysis.Job{Scratch: t.TempDir()}
	for range 3 {
		if err := appendCount(j, "review.environment"); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	l := s.ledger
	// s002 at limit 3+6+1: at most 6 calls of s001 still come.
	if ok, err := l.below(ctx, j, "review.investigate.s002", 10, true); !ok || err != nil {
		t.Fatalf("below: %v %v", ok, err)
	}
	// The count already reaches the limit whatever s001 does: refused at once.
	if ok, err := l.below(ctx, j, "review.investigate.s002", 4, false); ok || err != nil {
		t.Fatalf("below: %v %v", ok, err)
	}
	// Undecided until s001 ends: it waits, then counts s001's actual calls.
	got := make(chan bool, 1)
	go func() {
		ok, err := l.below(ctx, j, "review.investigate.s002", 7, false)
		if err != nil {
			t.Error(err)
		}
		got <- ok
	}()
	select {
	case <-got:
		t.Fatal("decided before s001 ended")
	case <-time.After(50 * time.Millisecond):
	}
	if err := appendCount(j, "review.investigate.s001"); err != nil {
		t.Fatal(err)
	}
	l.settle(0)
	if ok := <-got; !ok {
		t.Fatal("refused: 3 whole-run, 1 of s001 and 1 of s002 are below 7")
	}
	// A later pair's calls never count for an earlier one.
	for range 20 {
		if err := appendCount(j, "review.triage.t001"); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := l.below(ctx, j, "review.verify.s002", 7, false); !ok || err != nil {
		t.Fatalf("below: %v %v", ok, err)
	}
	// A cancelled wait ends with errCallsCancelled.
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	// The contract follow-up at limit 7: 4 counted before it, s002 may
	// still make 6.
	if _, err := l.below(cctx, j, record.TaskContract, 7, false); !errors.Is(err, errCallsCancelled) {
		t.Fatalf("cancelled wait: %v", err)
	}
	// A count file that cannot be read fails the decision.
	if err := os.Remove(callsPath(j)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(callsPath(j), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := l.below(ctx, j, "review.investigate.s002", 100, true); err == nil {
		t.Fatal("unreadable count accepted")
	}
}

// TC-1513: a run whose model cannot be used makes no call, so it spends none of the
// ceiling: every slice ends model_not_configured however many slots the
// plan holds, never review_budget_exhausted. The same plan with a model
// still reaches its ceiling (TestPairsCeilingReachedMidway).
func TestPairsWithoutAModelSpendNoCalls(t *testing.T) {
	t.Parallel()
	f := newPairsFixture(t, 30, 40, 20)
	f.caller.fault = func(opencode.Request) (opencode.Reply, bool) {
		return opencode.Reply{Reason: "model_not_configured"}, true
	}
	ref, _ := checkPairs(t, f, nil)
	if n := statusOf(ref)[domain.TaskBudgetExhausted]; n != 0 {
		t.Fatalf("%d tasks budget_exhausted although no call could be made: %v", n, statusOf(ref))
	}
	for key, res := range ref.results {
		slot := res.Status == domain.TaskSkippedPolicy && res.Reason == domain.ReasonNoReviewScope
		if strings.HasPrefix(key, "review.investigate.s") && !slot && (res.Status != domain.TaskUnsupported || res.Reason != "model_not_configured") {
			t.Fatalf("%s ended %s/%s", key, res.Status, res.Reason)
		}
	}
	if n := len(ref.counts) - len(countedCallsBefore(t, f)); n != 0 {
		t.Fatalf("%d calls counted in the region without a model", n)
	}
}

// TC-1514: only a call the client never sent, because the model cannot be
// used at all, is taken back from the count; a call that went out and failed
// stays counted, and one task's line is removed, never another's.
func TestOnlyANeverSentCallIsTakenBack(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		reply opencode.Reply
		want  bool
	}{
		{"not configured", opencode.Reply{Reason: "model_not_configured"}, true},
		{"no credential", opencode.Reply{Reason: opencode.ReasonCredentialUnavailable}, true},
		{"not configured but sent", opencode.Reply{Reason: "model_not_configured", RequestDigest: "sha256:x"}, false},
		{"timeout", opencode.Reply{Reason: "model_timeout"}, false},
		{"rate limited", opencode.Reply{Reason: "model_rate_limited"}, false},
		{"answered", opencode.Reply{}, false},
	} {
		if got := notSent(c.reply); got != c.want {
			t.Errorf("%s: notSent %v, want %v", c.name, got, c.want)
		}
	}
	dir := t.TempDir()
	j := analysis.Job{Scratch: dir}
	for _, task := range []string{"review.investigate.s001", "review.verify.s001", "review.investigate.s001"} {
		if err := appendCount(j, task); err != nil {
			t.Fatal(err)
		}
	}
	s := &roleStage{j: j, task: "review.investigate.s001", ctx: t.Context()}
	s.uncountCall()
	b, err := os.ReadFile(callsPath(j))
	if err != nil {
		t.Fatal(err)
	}
	if got := countsByTask(b); got["review.investigate.s001"] != 1 || got["review.verify.s001"] != 1 || len(got) != 2 {
		t.Fatalf("counts %v after taking one call back", got)
	}
}

package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// reproductionRun is one run of the report example's job: its plan, the
// task results, the review records' bytes and the requests sent.
type reproductionRun struct {
	plan     []string
	results  map[string]analysis.TaskResult
	records  map[string][]byte
	requests [][]byte
	report   []byte
	j        analysis.Job
}

func runReproductionExample(t *testing.T, opts *opencode.ReviewOptions, edit func(*analysis.Job)) reproductionRun {
	t.Helper()
	j := modulesJob(t, nil)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000501", "0195f3a0-0000-7000-8000-000000000502"
	pinExampleSnapshot(t, &j)
	if edit != nil {
		edit(&j)
	}
	sc := &scriptedCaller{script: exampleScript(t)}
	var caller Caller = sc
	if opts != nil {
		caller = optionsCaller{sc, *opts}
	}
	h, err := discovery.Wrap(Handler{Static: exampleStatic(t), Caller: caller}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	out := reproductionRun{results: map[string]analysis.TaskResult{}, records: map[string][]byte{}, j: j}
	for _, task := range plan {
		out.plan = append(out.plan, task.Key)
		out.results[task.Key] = h.Run(t.Context(), j, task, nil)
	}
	r, err := report.Build(exampleInput(t, j, h, plan, out.results, &exampleIDs{n: 0x1435}), report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if out.report, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(j.Scratch, "review.*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out.records[filepath.Base(f)] = b
	}
	for _, q := range sc.requests {
		// What the model receives: the role, instructions, input and the
		// snapshot digest; the scratch and protected roots are this run's
		// directories.
		b, err := json.Marshal([]any{q.Role, q.SnapshotDigest, q.Instructions, q.Input, q.KeepNull})
		if err != nil {
			t.Fatal(err)
		}
		out.requests = append(out.requests, b)
	}
	return out
}

// TC-1435: the setting off is the review as it was: a caller without
// options and one with every option off plan the same tasks, send the same
// requests, write the same records and build the same report; neither
// plans a reproduction task.
// On, the plan is the same with the four reproduction tasks after every
// other task, and every request and record of the other tasks is the same
// byte for byte: the tasks make no call and change no other record.
func TestReproductionSettingOffIsTheReviewAsItWas(t *testing.T) {
	grant := func(j *analysis.Job) { j.AllowRepositoryCode = true }
	plain := runReproductionExample(t, nil, grant)
	off := runReproductionExample(t, &opencode.ReviewOptions{}, grant)
	on := runReproductionExample(t, &opencode.ReviewOptions{ReproductionTests: true}, grant)
	if !slices.Equal(plain.plan, off.plan) || slices.ContainsFunc(off.plan, func(k string) bool { return strings.HasPrefix(k, "review.reproduce.") }) {
		t.Fatalf("plans differ while off:\n%v\n%v", plain.plan, off.plan)
	}
	if !bytes.Equal(plain.report, off.report) || bytes.Contains(plain.report, []byte("reproduc")) {
		t.Fatal("the report differs while off, or names the reproduction tests")
	}
	var want []string
	for i := range record.MaxReproductionTasks {
		want = append(want, record.ReproduceTaskKey(i))
	}
	if !slices.Equal(on.plan, append(slices.Clone(off.plan), want...)) {
		t.Fatalf("plan with the setting on:\n%v", on.plan)
	}
	for _, other := range []reproductionRun{off, on} {
		if len(other.requests) != len(plain.requests) || len(other.records) != len(plain.records) {
			t.Fatalf("%d requests and %d records, want %d and %d", len(other.requests), len(other.records), len(plain.requests), len(plain.records))
		}
		for i := range plain.requests {
			if !bytes.Equal(other.requests[i], plain.requests[i]) {
				t.Fatalf("request %d differs", i)
			}
		}
		for name, b := range plain.records {
			if !bytes.Equal(other.records[name], b) {
				t.Fatalf("record %s differs", name)
			}
		}
		for k, r := range plain.results {
			if o := other.results[k]; o.Status != r.Status || o.Reason != r.Reason {
				t.Fatalf("%s ended %s/%s, was %s/%s", k, o.Status, o.Reason, r.Status, r.Reason)
			}
		}
	}
	// The example's only supported candidate cites an observation window
	// of several lines, not a narrowed citation: nothing to reproduce.
	for _, k := range want {
		if r := on.results[k]; r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonNoReproductionCandidate {
			t.Fatalf("%s ended %s/%s", k, r.Status, r.Reason)
		}
	}
}

// reproductionSpec is one investigation candidate of runReproductionTree:
// the lines of path it cites, and the verification's verdict and severity.
type reproductionSpec struct {
	path              string
	start, end        int
	verdict, severity string
}

// reproductionTree reviews a module with a Go, a Python and a C file. The
// investigation raises one candidate per spec, citing its own line range;
// the verification answers each as the spec says and leaves every other
// candidate inconclusive.
func runReproductionTree(t *testing.T, specs []reproductionSpec, opts opencode.ReviewOptions, edit func(*analysis.Job)) (analysis.Job, Handler, map[string]analysis.TaskResult) {
	t.Helper()
	j := treeJob(t, map[string]string{"go.mod": "module example.org/billing\n\ngo 1.23\n", "a.go": longGoFile(40),
		"calc.py":  "def add(a, b):\n    total = a\n    total += b\n    return total\n",
		"native.c": "int add(int a, int b) {\n    int total = a;\n    total += b;\n    return total;\n}\n"})
	j.AllowRepositoryCode = true
	if edit != nil {
		edit(&j)
	}
	script := coverageScript(t)
	script["investigate"] = func(_ int, q opencode.Request) opencode.Reply {
		in := decodeAs[investigateInput](t, q)
		var out []map[string]any
		for i, sp := range specs {
			k := slices.IndexFunc(in.Scope.Excerpts, func(e record.Excerpt) bool {
				return e.Path == sp.path && e.Kind == "code" && e.Start <= sp.start && sp.end <= e.End
			})
			if k < 0 {
				t.Fatalf("no excerpt of %s:%d-%d in %v", sp.path, sp.start, sp.end, in.Scope.Excerpts)
			}
			out = append(out, map[string]any{"title": fmt.Sprintf("후보 %d", i), "condition": "입력이 크다", "mechanism": "값이 넘친다.", "impact": "결과가 틀린다.",
				"improvement": "범위를 검사한다.", "counterpoint": "입력이 작을 수 있다.", "evidence_ids": []string{fmt.Sprintf("%s:%d-%d", in.Scope.Excerpts[k].ID, sp.start, sp.end)}})
		}
		return asJSON(map[string]any{"candidates": out})
	}
	script["verify"] = func(_ int, q opencode.Request) opencode.Reply {
		in := decodeAs[verifyInput](t, q)
		var out []any
		for _, c := range in.Candidates {
			var i int
			if _, err := fmt.Sscanf(c.Title, "후보 %d", &i); err != nil || c.Origin != record.StageInvestigate {
				out = append(out, inconclusiveFor(c.Candidate, c.Evidence[0]))
				continue
			}
			sp := specs[i]
			out = append(out, verdict(c.ID, sp.verdict, func(m map[string]any) {
				m["severity"] = sp.severity
				if sp.verdict == "refuted" {
					m["invalid_conditions"], m["counterevidence_ids"] = []string{"입력은 검사된다."}, []string{c.Evidence[0]}
				} else {
					m["valid_conditions"], m["supporting_evidence_ids"] = []string{"입력이 크다."}, []string{c.Evidence[0]}
				}
			}))
		}
		return asJSON(map[string]any{"verifications": out})
	}
	pinExampleSnapshot(t, &j)
	h := Handler{Static: staticFinding(t, "a.go", 5), Caller: optionsCaller{&scriptedCaller{script: script}, opts}, MaxCalls: record.DefaultMaxCalls}
	wrapped, err := discovery.Wrap(h, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := wrapped.Plan(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = wrapped.Run(t.Context(), j, task, nil)
	}
	return j, h, results
}

// reproductionStage is a reproduction task's stage over a finished run.
func reproductionStage(ctx context.Context, h Handler, j analysis.Job) *roleStage {
	return &roleStage{h: h, ctx: ctx, j: j.ReviewView(), task: record.ReproduceTaskKey(0), role: record.StageReproduce}
}

// TC-1437: the candidates and the gates over a run. Supported verdicts
// only, high severity first; a candidate whose lines overlap a chosen
// one's is left out. A chosen candidate in a language without a
// reproduction runner ends reproduction_language_unsupported, a task past
// the chosen candidates no_reproduction_candidate; both are skipped_policy
// and keep the stage. The others stop at reproduction_not_connected in this
// build. No task makes a model call.
func TestReproductionCandidatesAndGates(t *testing.T) {
	for _, c := range []struct {
		name    string
		specs   []reproductionSpec
		want    []string
		reasons []string
	}{
		{"ranked", []reproductionSpec{
			{"a.go", 5, 6, "supported", "low"},
			{"a.go", 20, 22, "supported", "high"},
			{"a.go", 5, 6, "supported", "medium"},
			{"calc.py", 2, 3, "refuted", "high"},
		}, []string{"a.go:20-22/high", "a.go:5-6/medium"},
			[]string{domain.ReasonReproductionNotConnected, domain.ReasonReproductionNotConnected, domain.ReasonNoReproductionCandidate, domain.ReasonNoReproductionCandidate}},
		{"languages", []reproductionSpec{
			{"native.c", 2, 3, "supported", "medium"},
			{"calc.py", 2, 3, "supported", "low"},
		}, []string{"native.c:2-3/medium", "calc.py:2-3/low"},
			[]string{domain.ReasonReproductionLanguage, domain.ReasonReproductionNotConnected, domain.ReasonNoReproductionCandidate, domain.ReasonNoReproductionCandidate}},
	} {
		t.Run(c.name, func(t *testing.T) {
			j, h, results := runReproductionTree(t, c.specs, opencode.ReviewOptions{ReproductionTests: true}, nil)
			got, complete := reproductionStage(t.Context(), h, j).reproductionCandidates()
			var where []string
			for _, x := range got {
				where = append(where, fmt.Sprintf("%s:%d-%d/%s", x.Path, x.Start, x.End, x.Severity))
			}
			if !complete || !slices.Equal(where, c.want) {
				t.Fatalf("candidates %v (complete %v), want %v", where, complete, c.want)
			}
			for i, reason := range c.reasons {
				r := results[record.ReproduceTaskKey(i)]
				if r.Status != domain.TaskSkippedPolicy || r.Reason != reason || !domain.SkipKeepsStage(r.Reason) {
					t.Fatalf("r%02d ended %s/%s, want %s", i+1, r.Status, r.Reason, reason)
				}
			}
			for _, line := range countedCalls(t, j) {
				if strings.HasPrefix(line, "review.reproduce.") {
					t.Fatalf("a reproduction task made a call: %s", line)
				}
			}
		})
	}
}

// TC-1438: the gates before the candidate, in order, none a model call: no
// model review (the review's own reason), the setting off on an attempt
// whose run planned the tasks (reproduction_tests_off), a pull request
// from a fork and a missing repository-code grant (unsupported, the
// analyzers' reasons), a verify record that was not accepted
// (reproduction_verify_not_accepted, which does not keep the stage) and a
// cancelled attempt.
func TestReproductionGatesBeforeTheCandidate(t *testing.T) {
	specs := []reproductionSpec{{"a.go", 20, 22, "supported", "high"}}
	on := opencode.ReviewOptions{ReproductionTests: true}
	j, h, results := runReproductionTree(t, specs, on, nil)
	if r := results[record.ReproduceTaskKey(0)]; r.Reason != domain.ReasonReproductionNotConnected {
		t.Fatalf("r01 %+v", r)
	}
	key := analysis.TaskSpec{Key: record.ReproduceTaskKey(0)}
	noModel := j
	noModel.AllowModelReview, noModel.ModelReviewWithheld = false, true
	if r := h.Run(t.Context(), noModel, key, nil); r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonModelReviewNotOffered {
		t.Fatalf("without the model review: %+v", r)
	}
	off := h
	off.Caller = optionsCaller{h.Caller.(optionsCaller).scriptedCaller, opencode.ReviewOptions{}}
	if r := off.Run(t.Context(), j, key, nil); r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonReproductionTestsOff {
		t.Fatalf("setting off: %+v", r)
	}
	fork := j
	fork.PullRequest = &domain.PullRequestJob{HeadFork: true}
	if r := reproductionStage(t.Context(), h, fork).reproduceTask(0); r.Status != domain.TaskUnsupported || r.Reason != pack.ReasonRepositoryCodeFromFork {
		t.Fatalf("fork: %+v", r)
	}
	for _, edit := range []func(*analysis.Job){
		func(j *analysis.Job) { j.AllowRepositoryCode = false },
		func(j *analysis.Job) { j.AllowRepositoryCode, j.RepositoryCodeWithheld = false, true },
		func(j *analysis.Job) { j.AllowRepositoryCode, j.RepositoryCodeFromFork = false, true },
	} {
		denied := j
		edit(&denied)
		if r := h.Run(t.Context(), denied, key, nil); r.Status != domain.TaskUnsupported || r.Reason != pack.RepositoryCodeReason(denied) {
			t.Fatalf("without the grant: %+v (want %s)", r, pack.RepositoryCodeReason(denied))
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := reproductionStage(ctx, h, j).reproduceTask(0); r.Status != domain.TaskCancelled {
		t.Fatalf("cancelled: %+v", r)
	}
	if r := h.Run(ctx, j, key, nil); r.Status != domain.TaskCancelled {
		t.Fatalf("cancelled before the task: %+v", r)
	}
	if err := os.WriteFile(recordPath(j, record.StageVerify), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range record.MaxReproductionTasks {
		r := h.Run(t.Context(), j, analysis.TaskSpec{Key: record.ReproduceTaskKey(i)}, nil)
		if r.Status != domain.TaskSkippedPolicy || r.Reason != reasonReproductionVerifyNotAccepted || domain.SkipKeepsStage(r.Reason) {
			t.Fatalf("r%02d without an accepted verify record: %+v", i+1, r)
		}
	}
}

// TC-1439: the four tasks come last, after the module slices, the lead
// follow-ups and the triage slots, outside the schedule's concurrent
// region, so each runs alone; they are optional code-review tasks. Off,
// the plan is the plan without them. An attempt whose run planned them
// (a retry: the controller's reproduction_planned) plans them with the
// setting off and they end reproduction_tests_off.
func TestReproductionTasksComeLast(t *testing.T) {
	specs := []reproductionSpec{{"a.go", 20, 22, "supported", "high"}}
	plans := map[string][]analysis.TaskSpec{}
	for name, c := range map[string]struct {
		opts    opencode.ReviewOptions
		planned bool
	}{"on": {opencode.ReviewOptions{ReproductionTests: true}, false}, "off": {}, "retry": {opencode.ReviewOptions{}, true}} {
		j, h, results := runReproductionTree(t, specs, c.opts, func(j *analysis.Job) { j.ReproductionPlanned = c.planned })
		wrapped, err := discovery.Wrap(h, discovery.Config{Observer: exampleObserver{t: t}})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := wrapped.Plan(t.Context(), j)
		if err != nil {
			t.Fatal(err)
		}
		plans[name] = plan
		if name == "retry" {
			for i := range record.MaxReproductionTasks {
				if r := results[record.ReproduceTaskKey(i)]; r.Status != domain.TaskSkippedPolicy || r.Reason != domain.ReasonReproductionTestsOff {
					t.Fatalf("retry r%02d: %+v", i+1, r)
				}
			}
		}
	}
	on, off := plans["on"], plans["off"]
	n := len(off)
	if len(on) != n+record.MaxReproductionTasks || !slices.Equal(taskKeys(on[:n]), taskKeys(off)) || !slices.Equal(taskKeys(plans["retry"]), taskKeys(on)) {
		t.Fatalf("plans:\n%v\n%v", taskKeys(on), taskKeys(off))
	}
	var keys []string
	for _, p := range on {
		keys = append(keys, p.Key)
	}
	if !slices.ContainsFunc(keys, func(k string) bool { _, _, ok := record.TriageTask(k); return ok }) || len(sliceKeys(on)) == 0 {
		t.Fatalf("the fixture plans no slice or triage slot: %v", keys)
	}
	if _, end := NewSchedule(keys).Region(); end > n {
		t.Fatalf("the schedule's region ends at %d, after the first reproduction task %d", end, n)
	}
	for i, p := range on[n:] {
		if p.Key != record.ReproduceTaskKey(i) || p.Stage != domain.StageCodeReview || p.Required || p.Title != fmt.Sprintf("재현 테스트 r%02d", i+1) || p.Slots != 0 {
			t.Fatalf("task %d: %+v", i, p)
		}
	}
}

// TC-1440: the choice rules alone. The ranking is by severity (an unknown
// severity last) and keeps the plan order within one severity; a
// candidate that overlaps a chosen one is skipped and the next taken; at
// most four. The target is the first citation that is a narrowed range of
// shipped code: a cited range or a one-line window, at most 80 lines, not on
// a test, example or third-party path. The verify records are read whole
// run first, then the slices', then the triage slots', each sorted.
func TestReproductionChoiceRules(t *testing.T) {
	at := func(id, path string, start, end int, severity string) reproductionCandidate {
		return reproductionCandidate{ID: id, Path: path, Start: start, End: end, Severity: severity,
			lines: map[string][]record.LineSpan{path: {{Start: start, End: end}}}}
	}
	all := []reproductionCandidate{
		at("a", "a.go", 1, 2, "low"), at("b", "a.go", 10, 12, "odd"), at("c", "b.go", 1, 2, "high"),
		at("d", "a.go", 1, 2, "medium"), at("e", "c.go", 5, 5, "medium"), at("f", "d.go", 7, 9, "info"), at("g", "a.go", 1, 2, "high"),
	}
	var ids []string
	for _, c := range chooseReproduction(all) {
		ids = append(ids, c.ID)
	}
	// High: c, g; medium: d (overlaps g), e; low: a (overlaps g); info: f.
	if !slices.Equal(ids, []string{"c", "g", "e", "f"}) {
		t.Fatalf("chosen %v", ids)
	}
	if all[0].ID != "a" {
		t.Fatal("the choice reordered its input")
	}

	s := &roleStage{}
	catalog := map[string]record.Excerpt{
		"doc":    {ID: "doc", Path: "README.md", Kind: "document", Origin: record.OriginCited, Start: 1, End: 1},
		"window": {ID: "window", Path: "a.go", Kind: "code", Origin: "context", Start: 1, End: 30},
		"test":   {ID: "test", Path: "a_test.go", Kind: "code", Origin: record.OriginCited, Start: 3, End: 4},
		"long":   {ID: "long", Path: "a.go", Kind: "code", Origin: record.OriginCited, Start: 1, End: 81},
		"line":   {ID: "line", Path: "a.go", Kind: "code", Origin: "context", Start: 7, End: 7},
		"cited":  {ID: "cited", Path: "b.go", Kind: "code", Origin: record.OriginCited, Start: 2, End: 81},
		"sample": {ID: "sample", Path: "examples/main.go", Kind: "code", Origin: record.OriginCited, Start: 2, End: 3},
	}
	for _, c := range []struct {
		evidence []string
		want     string
	}{
		{[]string{"missing", "doc", "window", "test", "long", "line", "cited"}, "line"},
		{[]string{"window", "cited"}, "cited"},
		{[]string{"doc", "window", "test", "sample", "long"}, ""},
	} {
		e, ok := s.reproductionTarget(c.evidence, catalog)
		if ok != (c.want != "") || e.ID != c.want {
			t.Fatalf("%v: %+v %v, want %q", c.evidence, e, ok, c.want)
		}
	}

	j := analysis.Job{Scratch: t.TempDir()}
	for _, name := range []string{"verify.t002", "verify.s002", "verify.t001", "verify.s001", "verify.x", "verify.s001.tmp", "investigate.s001"} {
		if err := os.WriteFile(filepath.Join(j.Scratch, "review."+name+".json"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := verifyRecordNames(j); !slices.Equal(got, []string{"verify", "verify.s001", "verify.s002", "verify.t001", "verify.t002"}) {
		t.Fatalf("verify records %v", got)
	}
}

// TC-1441: the reproduction tasks' calls are outside the call ceiling,
// with and without a schedule: with the ceiling used up, where a review
// role's call is refused, each task may still make two calls and no third;
// the ceiling's count leaves them out, so an attempt makes at most the
// ceiling plus eight calls.
func TestReproductionCallsAreOutsideTheCeiling(t *testing.T) {
	if record.ReproduceMaxCalls != 2 || record.ReproductionCallsMax != 8 {
		t.Fatalf("bounds %d and %d", record.ReproduceMaxCalls, record.ReproductionCallsMax)
	}
	for i := range record.MaxReproductionTasks {
		k := record.ReproduceTaskKey(i)
		if !record.OutsideCeiling(k) || record.TaskMaxCalls(k) != record.ReproduceMaxCalls {
			t.Fatalf("%s: outside %v, bound %d", k, record.OutsideCeiling(k), record.TaskMaxCalls(k))
		}
	}
	for _, k := range []string{"review.reproduce.r05", "review.reproduce.r00", "review.reproduce", "review.verify", "review.investigate.s001"} {
		if _, ok := record.ReproduceTask(k); ok || record.OutsideCeiling(k) {
			t.Fatalf("%s is taken for a reproduction task", k)
		}
	}
	keys := []string{"review.investigate.s001", "review.verify.s001"}
	for _, scheduled := range []bool{false, true} {
		j := analysis.Job{Scratch: t.TempDir()}
		ctx := t.Context()
		if scheduled {
			ctx = WithSchedule(ctx, NewSchedule(append(slices.Clone(keys), record.ReproduceTaskKey(0))))
		}
		// The ceiling less the lead share, used up by the whole-run roles.
		used := record.DefaultMaxCalls - record.LeadShare(record.DefaultMaxCalls)
		for range used {
			if err := appendCount(j, "review.investigate"); err != nil {
				t.Fatal(err)
			}
		}
		verify := &roleStage{ctx: ctx, j: j, task: "review.verify", role: record.StageVerify}
		if res := verify.reserveCall(); res == nil || res.Status != domain.TaskBudgetExhausted {
			t.Fatalf("scheduled %v: the ceiling is not used up: %+v", scheduled, res)
		}
		for i := range record.MaxReproductionTasks {
			s := &roleStage{ctx: ctx, j: j, task: record.ReproduceTaskKey(i), role: record.StageReproduce}
			for n := range record.ReproduceMaxCalls {
				if res := s.reserveCall(); res != nil {
					t.Fatalf("scheduled %v r%02d call %d: %+v", scheduled, i+1, n+1, res)
				}
			}
			if res := s.reserveCall(); res == nil || res.Reason != reasonCallCapExceeded {
				t.Fatalf("scheduled %v r%02d past its bound: %+v", scheduled, i+1, res)
			}
		}
		if n, err := wholeRunCallsUsed(j); err != nil || n != used {
			t.Fatalf("scheduled %v: whole-run calls %d %v", scheduled, n, err)
		}
		b, err := os.ReadFile(callsPath(j))
		if err != nil {
			t.Fatal(err)
		}
		if n, all := ceilingCalls(b), len(countedCalls(t, j)); n != used || all != used+record.ReproductionCallsMax {
			t.Fatalf("scheduled %v: %d calls under the ceiling, %d in all", scheduled, n, all)
		}
	}
}

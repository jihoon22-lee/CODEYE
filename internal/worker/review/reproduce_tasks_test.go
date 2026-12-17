package review

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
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

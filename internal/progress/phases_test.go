package progress

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func TestPhaseActivityMatchesExample(t *testing.T) {
	var example struct {
		Progress struct {
			Phases []Phase `json:"phases"`
			Stages []struct {
				Key      domain.Stage
				Planned  int
				Finished int
				State    State
				Record   string `json:"record_status"`
			} `json:"stages"`
		} `json:"progress"`
	}
	data, err := os.ReadFile("../../examples/run-stages.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	r := Run{Status: domain.RunRunning, Staged: true}
	for _, st := range example.Progress.Stages {
		for j := 0; j < st.Planned; j++ {
			task := Task{Stage: st.Key, Status: domain.TaskQueued}
			if j < st.Finished {
				task.Status = domain.TaskSucceeded
				task.FinishedAt = &at
				task.RecordStatus = st.Record
			} else if st.State == Running {
				task.Status = domain.TaskRunning
			}
			r.Tasks = append(r.Tasks, task)
		}
	}
	got := Compute(r)
	if !reflect.DeepEqual(got.Phases, example.Progress.Phases) || len(got.Phases) != 6 || len(got.Stages) != 14 {
		b, _ := json.Marshal(got.Phases)
		t.Fatalf("example and projection differ: %s", b)
	}
	seen := map[domain.Stage]bool{}
	total := 0
	for _, phase := range got.Phases {
		for _, stage := range phase.Stages {
			if !stage.Valid() || seen[stage] {
				t.Fatal(stage)
			}
			seen[stage] = true
		}
		total += *phase.Planned
	}
	if len(seen) != len(domain.TaskStages) || total != len(r.Tasks) {
		t.Fatal("record or task lost")
	}
}

func TestPhaseCompletionAndPublication(t *testing.T) {
	at := time.Now()
	r := Run{Staged: true, Status: domain.RunFinalizing, Tasks: []Task{
		{Stage: domain.StageBuild, Status: domain.TaskSucceeded, RecordStatus: "done", FinishedAt: &at},
		{Stage: domain.StageStaticAnalysis, Status: domain.TaskSucceeded, RecordStatus: "not_done", FinishedAt: &at},
		{Stage: domain.StageSummary, Status: domain.TaskSucceeded, RecordStatus: "done", FinishedAt: &at},
	}}
	p := Compute(r).Phases
	if p[1].State != Succeeded || *p[1].RecordStatus != "partial" || p[5].State != Running || p[2].State != NoTasks || p[2].RecordStatus != nil {
		t.Fatal(p)
	}
	r.Status = domain.RunFailed
	if Compute(r).Phases[5].State != Failed {
		t.Fatal("missing publication")
	}
	r.Status = domain.RunCompleted
	r.ReportAt = &at
	if Compute(r).Phases[5].State != Succeeded {
		t.Fatal("publication")
	}
	r.Tasks[1].RecordStatus = ""
	if Compute(r).Phases[1].RecordStatus != nil {
		t.Fatal("missing record counted")
	}
}

func TestJudgmentWaitsForExecutionEvidence(t *testing.T) {
	at := time.Now()
	first := Task{Stage: domain.StageRecheck, Status: domain.TaskSucceeded, InitialJudgment: true, RecordStatus: "done", StartedAt: &at, FinishedAt: &at}
	for _, status := range []domain.TaskStatus{domain.TaskQueued, domain.TaskBlocked, domain.TaskRunning} {
		final := Task{Stage: domain.StageRecheck, Status: status}
		want := Waiting
		if status == domain.TaskRunning {
			want = Running
		}
		for _, tasks := range [][]Task{{first, final}, {final, first}} {
			r := Run{Staged: true, Review: true, Status: domain.RunRunning, Tasks: tasks}
			v := Compute(r)
			s := find(t, v, "recheck")
			if s.State != want || v.Phases[3].State != want || s.RecordStatus != "" || s.FinishedAt != nil ||
				s.StartedAt == nil || s.Finished != 1 || s.Succeeded != 1 || s.Planned == nil || *s.Planned != 2 {
				t.Fatalf("final task %s: %+v, %+v", status, s, v.Phases[3])
			}
			r.Review = false
			if find(t, Compute(r), "recheck").State != Running {
				t.Fatal("changed the earlier task aggregation")
			}
		}
	}
}

// TC-1972. A final decision wins even if the earlier task has a later
// UUID. An interrupted decision cannot turn a whole phase into "done".
func TestJudgmentProgressUsesTheFinalRecord(t *testing.T) {
	at := time.Now()
	initial := Task{Stage: domain.StageRecheck, Status: domain.TaskSucceeded, RecordStatus: "done", InitialJudgment: true, FinishedAt: &at}
	final := Task{Stage: domain.StageRecheck, Status: domain.TaskSucceeded, RecordStatus: "not_done", FinishedAt: &at}
	for _, pair := range [][]Task{{initial, final}, {final, initial}} {
		r := Run{Staged: true, Review: true, Status: domain.RunRunning, Tasks: pair}
		if got := find(t, Compute(r), "recheck"); got.RecordStatus != "not_done" {
			t.Fatal(got)
		}
	}
	final.Status, final.FinishedAt, final.RecordStatus = domain.TaskQueued, nil, ""
	r := Run{Staged: true, Review: true, Status: domain.RunRunning, RunningAt: &at, Tasks: []Task{initial, final}}
	if s := find(t, Compute(r), "recheck"); s.RecordStatus != "" {
		t.Fatal("follow-up pending", s)
	}
	for _, key := range []domain.Stage{domain.StageChecklist, domain.StageCodeReview, domain.StageConformance, domain.StageTest} {
		r.Tasks = append(r.Tasks, Task{Stage: key, Status: domain.TaskSucceeded, RecordStatus: "done", FinishedAt: &at})
	}
	r.Tasks[1].Status, r.Tasks[1].FinishedAt = domain.TaskCancelled, &at
	r.Status = domain.RunCancelled
	if p := Compute(r).Phases; p[4].RecordStatus != nil || p[5].RecordStatus != nil {
		t.Fatal("no publication", p)
	}
	r.ReportAt = &at // an older assessment without a recorded_stages event field
	v := Compute(r)
	if s := find(t, v, "recheck"); s.RecordStatus != "partial" || s.Finished != 2 || s.Succeeded != 1 {
		t.Fatal(s)
	}
	for i, want := range []string{"not_done", "not_done", "not_done", "partial", "partial", "not_done"} {
		if p := v.Phases[i]; p.RecordStatus == nil || *p.RecordStatus != want {
			t.Fatal(i, p)
		}
	}
	if s := find(t, v, "summary"); s.RecordStatus != "" {
		t.Fatal("a missing record is not a worker observation", s)
	}
	r.Tasks[0].RecordStatus = "not_applicable"
	if s := find(t, Compute(r), "recheck"); s.RecordStatus != "not_applicable" {
		t.Fatal(s)
	}
}

func TestPublishedReviewUsesAcceptedRecordsOnly(t *testing.T) {
	at := time.Now()
	r := Run{Staged: true, Review: true, Status: domain.RunPartial, ReportAt: &at,
		Tasks:            []Task{{Stage: domain.StageStructure, Status: domain.TaskSucceeded, FinishedAt: &at, RecordStatus: "done"}},
		PublishedRecords: map[string]string{}}
	for _, status := range []domain.RunStatus{domain.RunPartial, domain.RunRecoveryRequired} {
		r.Status = status
		v := Compute(r)
		s, p := find(t, v, "structure"), v.Phases[2]
		if s.State != Succeeded || s.RecordStatus != "" || p.RecordStatus == nil || *p.RecordStatus != "not_done" {
			t.Fatal(s, p)
		}
	}
	r.PublishedRecords["structure"] = "partial"
	if s := find(t, Compute(r), "structure"); s.RecordStatus != "partial" {
		t.Fatal(s)
	}
	r.Status, r.ReportAt = domain.RunRunning, nil
	if s := find(t, Compute(r), "structure"); s.RecordStatus != "done" {
		t.Fatal("a previous publication affected a new attempt", s)
	}
}

func TestPhaseProjectionDoesNotInferHistoricalWork(t *testing.T) {
	for _, r := range []Run{{Staged: false}, {Staged: true, Tasks: []Task{{Status: domain.TaskSucceeded}}}} {
		if Compute(r).Phases != nil {
			t.Fatal(r)
		}
	}
	for _, status := range []domain.RunStatus{domain.RunQueued, domain.RunSkipped} {
		for _, p := range Compute(Run{Status: status, Staged: true}).Phases {
			if p.Planned != nil || p.RecordStatus != nil || status == domain.RunSkipped && p.State != Skipped || status == domain.RunQueued && p.State != PlanPending {
				t.Fatal(p)
			}
		}
	}
	r := Run{Status: domain.RunCancelled, Staged: true, Tasks: []Task{{Stage: domain.StageLoad, Status: domain.TaskCancelled}}}
	if Compute(r).Phases[4].State != Cancelled {
		t.Fatal("cancelled")
	}
}

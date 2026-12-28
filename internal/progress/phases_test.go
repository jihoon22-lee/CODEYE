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

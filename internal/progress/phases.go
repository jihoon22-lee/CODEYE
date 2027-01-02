package progress

import "github.com/jihoon22-lee/CODEYE/internal/domain"

// Phase links a user-visible phase to the exact records and tasks it
// summarizes. Counts are task counts. A finished task may have produced a
// partial record, or a stage may legitimately have no applicable work.
type Phase struct {
	Key          domain.Phase   `json:"key"`
	Stages       []domain.Stage `json:"stages"`
	State        State          `json:"state"`
	Planned      *int           `json:"planned"`
	Finished     int            `json:"finished"`
	Succeeded    int            `json:"succeeded"`
	RecordStatus *string        `json:"record_status"`
}

func phases(r Run, byStage map[domain.Stage][]Task, fixed bool, stages []Stage) []Phase {
	records := make(map[string]string, len(stages))
	for _, stage := range stages {
		status := stage.RecordStatus
		if status == "" && r.Review && r.ReportAt != nil {
			// Like the assessment, count an absent record as work not
			// done. Keep its individual Stage.RecordStatus absent.
			status = "not_done"
		}
		records[stage.Key] = status
	}
	out := make([]Phase, 0, len(domain.AnalysisPhases))
	for _, group := range domain.AnalysisPhases {
		var tasks []Task
		var results []string
		for _, key := range group.Stages {
			tasks = append(tasks, byStage[key]...)
			results = append(results, records[string(key)])
		}
		state := taskStage(string(group.Key), tasks, fixed)
		switch {
		case r.Status == domain.RunSkipped:
			state.State = Skipped
		case group.Key == domain.PhaseReport && state.FinishedAt != nil:
			state = withReport(state, report(r))
		case state.State == Running:
			state.State = pendingActivity(tasks)
		}
		p := Phase{Key: group.Key, Stages: group.Stages, State: state.State, Planned: state.Planned, Finished: state.Finished, Succeeded: state.Succeeded}
		if result := domain.PhaseResult(results); result != "" {
			p.RecordStatus = &result
		}
		out = append(out, p)
	}
	return out
}

// A partially finished group need not have an active task. The initial
// decision can be complete while the final decision awaits QA evidence.
func pendingActivity(tasks []Task) State {
	for _, t := range tasks {
		if !t.Status.Terminal() && t.Status != domain.TaskBlocked && t.Status != domain.TaskQueued {
			return Running
		}
	}
	return Waiting
}

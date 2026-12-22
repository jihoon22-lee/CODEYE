package progress

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// stagedTasks are one stage.<id> task per stage, all with status.
func stagedTasks(status domain.TaskStatus) []Task {
	var out []Task
	for _, s := range domain.TaskStages {
		out = append(out, task(s, status, ""))
	}
	return out
}

// A staged run shows the source and the thirteen stages in their order, from
// the queue to the published report; the last stage takes over the report
// (TC-1692).
func TestStagedRunShowsThirteenStages(t *testing.T) {
	order := []string{"source"}
	for _, s := range domain.TaskStages {
		order = append(order, string(s))
	}
	names := func(v View) string {
		var out []string
		for _, s := range v.Stages {
			out = append(out, s.Key)
		}
		return strings.Join(out, ",")
	}
	running := stagedTasks(domain.TaskSucceeded)
	for i := 6; i < len(running); i++ {
		running[i] = task(running[i].Stage, domain.TaskQueued, "")
	}
	running[6] = task(domain.StageTest, domain.TaskRunning, "")
	for name, r := range map[string]Run{
		"queued":  {Status: domain.RunQueued, Staged: true},
		"skipped": {Status: domain.RunSkipped, Staged: true},
		"running": {Status: domain.RunRunning, SnapshotFixed: true, RunningAt: at(3), Staged: true, Tasks: running},
		"done":    {Status: domain.RunCompleted, SnapshotFixed: true, RunningAt: at(3), FinalizingAt: at(30), ReportAt: at(40), Staged: true, Tasks: stagedTasks(domain.TaskSucceeded)},
	} {
		if got := names(Compute(r)); got != strings.Join(order, ",") {
			t.Errorf("%s: stages %s", name, got)
		}
	}
	v := Compute(Run{Status: domain.RunRunning, SnapshotFixed: true, RunningAt: at(3), Staged: true, Tasks: running})
	if s := find(t, v, "test"); s.State != Running {
		t.Errorf("test stage %+v", s)
	}
	if s := find(t, v, "load"); s.State != Waiting {
		t.Errorf("load stage %+v", s)
	}
}

func TestStagedSummaryTakesOverTheReport(t *testing.T) {
	r := Run{Status: domain.RunFinalizing, SnapshotFixed: true, RunningAt: at(3), FinalizingAt: at(30), Staged: true, Tasks: stagedTasks(domain.TaskSucceeded)}
	if s := find(t, Compute(r), "summary"); s.State != Running || s.FinishedAt != nil {
		t.Errorf("while the report is made: %+v", s)
	}
	r.Status, r.ReportAt = domain.RunCompleted, at(40)
	if s := find(t, Compute(r), "summary"); s.State != Succeeded || !s.FinishedAt.Equal(*at(40)) {
		t.Errorf("with the report: %+v", s)
	}
	r.Status, r.ReportAt, r.ReportRejection = domain.RunFailed, nil, "report_invalid"
	if s := find(t, Compute(r), "summary"); s.State != Failed || strings.Join(s.Reasons, ",") != "report_invalid" {
		t.Errorf("without a report: %+v", s)
	}
	// Tasks cut by a cancel keep their own state.
	r = Run{Status: domain.RunCancelled, SnapshotFixed: true, RunningAt: at(3), Staged: true, Tasks: stagedTasks(domain.TaskCancelled)}
	if s := find(t, Compute(r), "summary"); s.State != Cancelled {
		t.Errorf("cancelled: %+v", s)
	}
}

// A run of another profile keeps the stages it always had.
func TestOtherProfilesKeepTheirStages(t *testing.T) {
	v := Compute(Run{Status: domain.RunQueued})
	if got := keys(v); got != "source=waiting,environment=plan_pending,documents=plan_pending,static_analysis=plan_pending,code_review=plan_pending,report=waiting" {
		t.Error(got)
	}
}

// TC-1774: a stage says which of its conversations it holds while it runs,
// and what its record says once it has ended; how its tasks ended stays its
// state. The summary has ended when the report is there.
func TestStagedRunTellsItsRecords(t *testing.T) {
	tasks := stagedTasks(domain.TaskSucceeded)
	for i := range tasks {
		tasks[i].RecordStatus, tasks[i].Conversation = "done", &Conversation{Number: 2, Total: 2}
	}
	app, review := &tasks[9], &tasks[7]
	app.RecordStatus = "not_done"
	r := Run{Status: domain.RunFinalizing, SnapshotFixed: true, RunningAt: at(3), FinalizingAt: at(30), Staged: true, Tasks: tasks}
	if s := find(t, Compute(r), "app"); s.State != Succeeded || s.RecordStatus != "not_done" || s.Conversation != nil {
		t.Errorf("app %+v", s)
	}
	if s := find(t, Compute(r), "summary"); s.RecordStatus != "" {
		t.Errorf("summary while the report is made: %+v", s)
	}
	r.Status, r.ReportAt = domain.RunCompleted, at(40)
	if s := find(t, Compute(r), "summary"); s.RecordStatus != "done" {
		t.Errorf("summary with the report: %+v", s)
	}
	r.Status, r.ReportAt = domain.RunRunning, nil
	*review = task(domain.StageCodeReview, domain.TaskRunning, "")
	review.Conversation = &Conversation{Number: 3, Total: 6}
	if s := find(t, Compute(r), "code_review"); s.Conversation == nil || *s.Conversation != (Conversation{Number: 3, Total: 6}) || s.RecordStatus != "" {
		t.Errorf("code review %+v", s)
	}
	// Tools of the stage still run after its own task: it has not ended.
	r.Tasks = append(r.Tasks, task(domain.StageApp, domain.TaskRunning, ""))
	if s := find(t, Compute(r), "app"); s.RecordStatus != "" {
		t.Errorf("app with a running tool %+v", s)
	}
}

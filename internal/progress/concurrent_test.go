package progress

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Several analyzer tasks of one stage running at once (analyzer slots,
// docs/EXECUTION.md#분석기-동시-실행): the stage is running, counts what
// ended, starts at its earliest task and settles once all ended.
func TestStageWithSeveralRunningTasks(t *testing.T) {
	a, b, c, d := task(domain.StageStaticAnalysis, domain.TaskRunning, ""), task(domain.StageStaticAnalysis, domain.TaskRunning, ""),
		task(domain.StageStaticAnalysis, domain.TaskFailed, "tool_failed"), task(domain.StageStaticAnalysis, domain.TaskQueued, "")
	a.StartedAt, b.StartedAt, c.StartedAt, c.FinishedAt = at(5), at(3), at(4), at(6)
	s := TaskStage(string(domain.StageStaticAnalysis), []Task{a, b, c, d}, true)
	if s.State != Running || s.Finished != 1 || s.Counts[string(domain.TaskFailed)] != 1 || s.StartedAt == nil || !s.StartedAt.Equal(*at(3)) || s.FinishedAt != nil {
		t.Fatalf("stage %+v", s)
	}
	a.Status, b.Status, d.Status = domain.TaskSucceeded, domain.TaskSucceeded, domain.TaskSucceeded
	a.FinishedAt, b.FinishedAt, d.FinishedAt = at(9), at(8), at(7)
	s = TaskStage(string(domain.StageStaticAnalysis), []Task{a, b, c, d}, true)
	if s.State != Partial || s.Finished != 4 || !s.FinishedAt.Equal(*at(9)) {
		t.Fatalf("settled stage %+v", s)
	}
}

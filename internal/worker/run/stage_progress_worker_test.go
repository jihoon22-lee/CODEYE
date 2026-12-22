//go:build linux

package run

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// twoTalks runs one stage of two conversations that ends as not done, and a
// task whose result the worker does not take.
type twoTalks struct{ listened *bool }

func (h twoTalks) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "test", Version: "1", Capability: "analysis:deep-review"}
}

func (h twoTalks) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return []analysis.TaskSpec{{Key: "stage.app", Required: true}, {Key: "stage.load", Required: true}}, nil
}

func (h twoTalks) Run(_ context.Context, job analysis.Job, s analysis.TaskSpec, _ executor.Runner) analysis.TaskResult {
	*h.listened = job.Conversation != nil
	if s.Key == "stage.load" {
		return analysis.TaskResult{Status: domain.TaskSucceeded, RecordStatus: "done", Artifacts: []analysis.ArtifactFile{{Path: "/outside/the/scratch", Role: "other", MediaType: "text/plain"}}}
	}
	if job.Conversation != nil {
		job.Conversation(1, 2)
		job.Conversation(2, 2)
	}
	return analysis.TaskResult{Status: domain.TaskSucceeded, RecordStatus: "not_done"}
}

// TC-1774: a node tells which conversation a stage holds and what its record
// says at the end, only to a controller that reads both. A result the worker
// refused brings no record's status.
func TestStageProgressIsToldToAControllerThatReadsIt(t *testing.T) {
	for _, reads := range []bool{true, false} {
		var listened bool
		_, _, fa := runJobSeen(t, twoTalks{listened: &listened}, nil, func(job *workerproto.Job) { job.StageProgress = reads })
		var got []string
		fa.mu.Lock()
		for _, m := range fa.msgs {
			e, ok := m.(*workerproto.Event)
			if !ok {
				continue
			}
			switch e.Kind {
			case nodeproto.EventTaskProgress:
				var p nodeproto.TaskProgressPayload
				if err := json.Unmarshal(e.Payload, &p); err != nil || !domain.ValidID(p.TaskID) {
					t.Errorf("%s: %v", e.Payload, err)
				}
				got = append(got, strconv.Itoa(p.Number)+"/"+strconv.Itoa(p.Total))
			case nodeproto.EventTaskStatus:
				var p nodeproto.TaskStatusPayload
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Error(err)
				}
				line := p.Status
				if p.RecordStatus != nil {
					line += "=" + *p.RecordStatus
				}
				got = append(got, line)
			}
		}
		fa.mu.Unlock()
		want := []string{"running", "succeeded", "running", "failed"}
		if reads {
			want = []string{"running", "1/2", "2/2", "succeeded=not_done", "running", "failed"}
		}
		if !slices.Equal(got, want) || listened != reads {
			t.Errorf("stage_progress %v: told %v, want %v", reads, got, want)
		}
	}
}

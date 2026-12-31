//go:build linux

package run

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

type recoveryHandler struct {
	testHandler
	t       *testing.T
	outcome string
}

func (*recoveryHandler) Revision() domain.AnalysisRevision {
	return domain.NewAnalysisRevision(domain.Digest([]byte("guide")))
}

func (h *recoveryHandler) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, _ executor.Runner) analysis.TaskResult {
	if task.Key != "read" {
		return analysis.TaskResult{Status: domain.TaskSucceeded}
	}
	sum := domain.Digest([]byte("sample"))
	work := nodeproto.AgentWork{Key: "read.path", Role: "trace", Resource: "read",
		ScopeSHA256: sum, InputSHA256: sum, ConnectionSHA256: sum}
	end, err := job.TakeWork(ctx, work)
	if err != nil {
		h.t.Error(err)
		return analysis.TaskResult{Status: domain.TaskFailed, Reason: nodeproto.ReasonHandlerError}
	}
	digest := sum
	if h.outcome == nodeproto.WorkRecovery {
		digest = ""
	}
	if err := end(h.outcome, digest); err != nil {
		h.t.Error(err)
	}
	if h.outcome == nodeproto.WorkRecovery {
		work.Key = "read.another"
		if _, err := job.TakeWork(ctx, work); err == nil {
			h.t.Error("another reader was admitted after a recovery receipt")
		}
	}
	return analysis.TaskResult{Status: domain.TaskFailed, Reason: nodeproto.ReasonHandlerError}
}

func TestRecoveryStopsNewWorkAndKeepsTheFailureManifest(t *testing.T) {
	for _, outcome := range []string{nodeproto.WorkRecovery, nodeproto.WorkFailed} {
		t.Run(outcome, func(t *testing.T) {
			e := newEnv(t)
			h := &recoveryHandler{t: t, outcome: outcome}
			h.tasks = []analysis.TaskSpec{{Key: "first", Required: true}, {Key: "read", Required: true}, {Key: "later", Required: true}}
			fa, input, done, _ := startWorker(t, h)
			defer func() {
				input.Close()
				<-done
			}()
			fa.hello(e)
			job := localJob(e)
			rev := h.Revision()
			job.Revision = &rev
			if err := fa.conn.Send(job); err != nil {
				t.Fatal(err)
			}
			c := waitComplete(t, fa)
			if c.ResultManifestClientArtifact == nil {
				t.Fatalf("missing manifest: %+v", c)
			}
			fa.mu.Lock()
			data := fa.artifacts[*c.ResultManifestClientArtifact]
			fa.mu.Unlock()
			var m analysis.ResultManifest
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			if err := m.Validate(); err != nil {
				t.Fatal(err)
			}
			if len(m.Tasks) != 3 || m.Tasks[0].Status != domain.TaskSucceeded || m.Tasks[1].Status != domain.TaskFailed || m.CleanupState != c.CleanupState {
				t.Fatalf("inconsistent manifest: %+v", m)
			}
			later := m.Tasks[2]
			if outcome == nodeproto.WorkRecovery {
				if c.Outcome != nodeproto.OutcomeFailed || c.CleanupState != nodeproto.CleanupUncertain || later.Status != domain.TaskSkippedPolicy || !slices.Contains(later.Limitations, "task_not_started") {
					t.Errorf("recovery: %+v, later task: %+v", c, later)
				}
			} else if c.Outcome != nodeproto.OutcomePartial || c.CleanupState != nodeproto.CleanupConfirmed || later.Status != domain.TaskSucceeded {
				t.Errorf("ordinary failure: %+v, later task: %+v", c, later)
			}
		})
	}
}

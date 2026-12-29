package run

import (
	"context"
	"errors"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// An agent never gets the node credential. Every poll uses the existing
// supervisor relay and the same work identity, including after a lost reply.
func (w *worker) takeWork(a *attempt, taskID string) analysis.TakeWork {
	return func(ctx context.Context, work nodeproto.AgentWork) (analysis.FinishWork, error) {
		work.ID = domain.NewID()
		if work.Predecessors == nil {
			work.Predecessors = []string{}
		}
		request := func(op, outcome, digest string) (*nodeproto.WorkReceipt, error) {
			p := nodeproto.AgentWorkPayload{AgentWork: work, TaskID: taskID, Operation: op, Outcome: outcome, ResultSHA256: digest}
			v, err := w.event(a, nodeproto.EventAgentWork, p, "")
			if err != nil {
				return nil, err
			}
			if v.Work == nil || v.Work.ID != work.ID || v.Work.Epoch != a.job.Attempt.Epoch {
				return nil, errAborted
			}
			return v.Work, nil
		}
		finish := func(outcome, digest string) error {
			receipt, err := request(nodeproto.FinishWork, outcome, digest)
			if err != nil {
				return err
			}
			if receipt.State != outcome {
				return errors.New("agent result was not accepted")
			}
			return nil
		}
		delay := 150 * time.Millisecond
		queued := false
		for {
			if ctx.Err() != nil {
				if queued {
					_ = finish(nodeproto.WorkCancelled, "")
				}
				return nil, ctx.Err()
			}
			receipt, err := request(nodeproto.AcquireWork, "", "")
			if err != nil {
				return nil, err
			}
			if receipt.State == nodeproto.WorkRunning {
				if ctx.Err() != nil {
					_ = finish(nodeproto.WorkCancelled, "")
					return nil, ctx.Err()
				}
				return finish, nil
			}
			if receipt.State != nodeproto.WorkQueued {
				return nil, errAborted
			}
			queued = true
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				_ = finish(nodeproto.WorkCancelled, "")
				return nil, ctx.Err()
			case <-a.ctx.Done():
				timer.Stop()
				return nil, errAborted
			case <-timer.C:
			}
			delay = min(2*delay, 2*time.Second)
		}
	}
}

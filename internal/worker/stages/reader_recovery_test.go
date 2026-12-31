package stages

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func TestUncertainReaderStopsWaitingPeer(t *testing.T) {
	for _, fault := range []string{"uncertain", "receipt_lost", "panic"} {
		t.Run(fault, func(t *testing.T) {
			waiting := make(chan struct{})
			recovery := make(chan struct{})
			var interrupted bool
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				if c.stage != "documents" {
					return analyse(c)
				}
				select {
				case <-waiting:
				case <-time.After(5 * time.Second):
					t.Error("other reader did not request a seat")
				}
				if fault == "panic" {
					panic("broken adapter")
				}
				return opencode.Reply{Reason: nodeRecovery, Cleanup: executor.CleanupUncertain}
			})
			jobs := r.peer()
			take := r.job.TakeWork
			r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
				switch w.Role {
				case "journey":
					close(waiting)
					select {
					case <-recovery:
					case <-time.After(6 * time.Second):
						t.Error("no recovery receipt")
						return nil, errors.New("recovery not reported")
					}
					select {
					case <-ctx.Done():
						interrupted = errors.Is(ctx.Err(), context.Canceled)
						return nil, ctx.Err()
					case <-time.After(2 * time.Second):
						return nil, context.DeadlineExceeded
					}
				case "clauses":
					end, err := take(ctx, w)
					if err != nil {
						return nil, err
					}
					return func(state, digest string) error {
						if state != nodeproto.WorkRecovery || digest != "" {
							t.Errorf("invalid recovery receipt: %q %q", state, digest)
						}
						err := end(state, digest)
						close(recovery)
						if fault == "receipt_lost" {
							return domain.ErrStaleAttempt
						}
						return err
					}, nil
				}
				return take(ctx, w)
			}
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			if !interrupted {
				t.Error("peer continued waiting for the seat reserved for recovery")
			}
			if got := r.result["documents"]; got.Status != domain.TaskFailed || got.Reason != nodeRecovery {
				t.Errorf("lost the recovery outcome: %s %s", got.Status, got.Reason)
			}
			r.run(stageTask("build"))
			if len(r.model.chats) != 2 || len(jobs.ended) != 2 || r.docs["build"].Condition != ReasonStopped {
				t.Errorf("work continued after recovery: chats=%d receipts=%d condition=%q", len(r.model.chats), len(jobs.ended), r.docs["build"].Condition)
			}
		})
	}
}

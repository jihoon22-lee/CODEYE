package stages

import (
	"context"
	"errors"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

func TestAgentWorkRequiresGrantAndResultAcknowledgement(t *testing.T) {
	for _, failure := range []string{"", "entry", "result"} {
		t.Run("reject_"+failure, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, analyse)
			rev := r.h.Revision()
			r.job.Revision = &rev
			starts, ends := 0, 0
			r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
				if ctx.Err() != nil || len(w.InputSHA256) != 64 || len(w.ScopeSHA256) != 64 || len(w.ConnectionSHA256) != 64 || w.Resource != "read" {
					t.Errorf("assignment %+v", w)
				}
				if failure == "entry" {
					return nil, errors.New("grant lost")
				}
				starts++
				return func(state, digest string) error {
					ends++
					if len(digest) != 64 || state != nodeproto.WorkSucceeded {
						t.Errorf("unexpected receipt %s %s", state, digest)
					}
					if failure == "result" {
						return domain.ErrStaleAttempt
					}
					return nil
				}, nil
			}
			r.run(stageTask("environment"))
			if starts != ends || starts != len(r.model.chats) {
				t.Fatal("session outside lease")
			}
			result := r.result["environment"]
			if failure == "" {
				if result.Status != domain.TaskSucceeded || result.RecordStatus != "done" || starts != 1 {
					t.Fatal(result)
				}
			} else if result.Status != domain.TaskFailed || result.RecordStatus != "not_done" || result.Reason != ReasonWorkQueue || len(r.h.attempt(r.job).before.Stages["environment"].Lists["components"]) != 0 {
				t.Fatal("unaccepted observations reached the next stage", result)
			}
		})
	}
}

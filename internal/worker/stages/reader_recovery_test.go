package stages

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func TestUnansweredIndependentReview(t *testing.T) {
	for _, stage := range []string{"code_review", "conformance"} {
		for _, mode := range []string{"recover", "silent", "read", "submission", "policy", "lost_receipt", "lost_retry", "no_time"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				role := "counterexample"
				if stage == "conformance" {
					role = "trace"
				}
				checkUnansweredReader(t, stage, role, mode)
			})
		}
	}
}

func checkUnansweredReader(t *testing.T, stage, role, mode string) {
	var first *chat
	limits := Limits{}
	if mode == "no_time" {
		limits.Conversation = shortestMessage
	}
	r := newRig(t, testBase(), limits, func(c *chat) opencode.Reply {
		if c.stage != stage {
			return analyse(c)
		}
		if strings.Contains(c.texts[0], "상대의 결론") || slices.Contains(c.tools(), "run") {
			t.Error("the reader received another opinion or command access")
		}
		counter := strings.Contains(c.texts[0], "반례와 예외 경로")
		if counter != (role == "counterexample") {
			submitReview(c, "상대의 결론")
			return c.finish("done", "", "")
		}
		if first == nil {
			first = c
		}
		if c == first || mode == "silent" {
			switch mode {
			case "policy":
				return opencode.Reply{Reason: "policy_blocked"}
			case "read":
				c.use("read_file", object{"path": "app/main.py"})
			case "submission":
				if len(c.texts) == 1 {
					submitReview(c, "독립 근거")
				}
			}
			return opencode.Reply{}
		}
		if !first.closed || !slices.Equal(c.share(), first.share()) {
			t.Error("the new conversation did not recover the original scope")
		}
		submitReview(c, "독립 근거")
		return c.finish("done", "", "")
	})
	jobs := r.peer()
	if mode == "lost_receipt" {
		jobs.decline = role
	}
	if mode == "lost_retry" {
		rejectReviewResult(r, role)
	}
	r.run(stageTask("environment"))
	r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
	r.given("documents", "done", "", "", map[string][]object{"promises": {{"id": "order", "kind": "feature", "text": "주문한다", "location": "README.md:1"}}})
	r.run(stageTask(stage))
	doc := r.docs[stage]
	var work []nodeproto.AgentWork
	for _, w := range jobs.work {
		if w.Role == role {
			work = append(work, w)
		}
	}
	if len(doc.Conversations) == 0 || len(doc.Conversations) > 3 {
		t.Fatalf("conversation count: %d", len(doc.Conversations))
	}
	wantWork := 1
	if mode == "recover" || mode == "silent" || mode == "lost_retry" {
		wantWork = 2
	}
	if len(work) != wantWork || len(jobs.work) != len(jobs.ended) {
		t.Fatalf("unexpected admissions: %d, receipts: %v", len(work), jobs.ended)
	}
	if wantWork == 2 {
		a, b := work[0], work[1]
		if a.InputSHA256 != b.InputSHA256 || a.ScopeSHA256 != b.ScopeSHA256 || a.Key == b.Key ||
			!slices.Contains(b.Predecessors, a.Key) || jobs.ended[a.Key] != nodeproto.WorkFailed {
			t.Fatal("retry changed the input or lost its predecessor")
		}
		var receipts []string
		for _, record := range doc.Conversations {
			if record.Role == role {
				if record.WorkKey == a.Key && record.Ended != ReasonUnfinished {
					t.Fatal("wrong initial failure reason")
				}
				receipts = append(receipts, record.WorkKey)
			}
		}
		expected := []string{a.Key}
		if mode != "lost_retry" {
			expected = append(expected, b.Key)
		}
		if !slices.Equal(receipts, expected) {
			t.Fatalf("accepted %v, want %v", receipts, expected)
		}
	}
	want := 1
	if mode == "recover" || mode == "submission" {
		want = 2
	}
	if len(doc.Reviews) != want || (r.parts[stage].Status == "done") != (want == 2) {
		t.Errorf("status=%s reviews=%+v", r.parts[stage].Status, doc.Reviews)
	}

}

func rejectReviewResult(r *rig, role string) {
	take := r.job.TakeWork
	r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
		done, err := take(ctx, w)
		if err != nil || w.Role != role {
			return done, err
		}
		return func(state, digest string) error {
			if err := done(state, digest); err != nil {
				return err
			}
			if state == nodeproto.WorkSucceeded {
				return domain.ErrStaleAttempt
			}
			return nil
		}, nil
	}
}

func submitReview(c *chat, note string) {
	c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
	for _, id := range c.share() {
		if c.stage == "code_review" {
			review(c, id, "errors", "clear", object{"note": note})
		} else {
			c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 2})
			c.record("checks", object{"promise_id": id, "result": "met", "note": note, "locations": []string{"app/main.py:1"}})
		}
	}
}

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

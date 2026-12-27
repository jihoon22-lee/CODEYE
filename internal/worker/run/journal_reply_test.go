package run

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The fake process returns only after its start notification timed out.
// Its cleanup observation is independent of the reply from the agent.
type stalledStart struct {
	t       *testing.T
	cleanup executor.Cleanup
}

func (s stalledStart) Run(ctx context.Context, spec executor.Spec) executor.Result {
	p := executor.ProcessIdentity{PID: 42, StartTime: 123}
	err := spec.OnStarted(ctx, p)
	if err != context.DeadlineExceeded {
		s.t.Errorf("start reply = %v, want deadline exceeded", err)
	}
	return executor.Result{Process: p, Cleanup: s.cleanup, Status: executor.StatusCancelled, Reason: "on_started_failed"}
}

// TC-63, TC-75: lose the agent between a durable start record and its
// reply. A late reply must neither start work nor settle the end record.
func TestJournalReplyAfterStartTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		source    bool
		process   executor.Cleanup
		reply     string
		uncertain bool
	}{
		{"before task", false, "", "ok", false},
		{"before source", true, "", "ok", false},
		{"after spawn", false, executor.CleanupConfirmed, "ok", false},
		{"child not accounted for", false, executor.CleanupUncertain, "ok", true},
		{"end refused", false, "", "error", true},
		{"end refused after spawn", false, executor.CleanupConfirmed, "error", true},
		{"end never confirmed before task", false, "", "timeout", true},
		{"end never confirmed", false, executor.CleanupConfirmed, "timeout", true},
		{"source end never confirmed", true, "", "timeout", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				workerIn, agentOut := io.Pipe()
				agentIn, workerOut := io.Pipe()
				defer agentOut.Close()
				defer workerOut.Close()
				w := worker{
					cfg: Config{ReplyTimeout: time.Minute}, conn: workerproto.NewConn(workerIn, workerOut),
					hello: &workerproto.Hello{}, runner: stalledStart{t, tc.process},
				}
				agent := workerproto.NewConn(agentIn, agentOut)
				w.conn.Start()
				agent.Start()
				a := newAttempt(&workerproto.Job{Attempt: workerproto.AttemptRef{ID: "a", Epoch: 7}})
				defer a.cancelCtx()
				done := make(chan string, 1)
				go func() {
					if tc.source {
						done <- w.acquire(a)
						return
					}
					r := journalRunner{w: &w, a: a, task: "test.child"}
					done <- r.Run(a.ctx, executor.Spec{}).Reason
				}()
				start := (<-agent.Incoming()).(*workerproto.Intent)
				reply := start.ID
				expected := "journal_unavailable"
				if tc.source {
					if start.Kind != workerproto.IntentSourceAcquireStarted {
						t.Fatal(start)
					}
					expected = nodeproto.ReasonSourceUnavailable
				} else if start.Kind != workerproto.IntentTaskExecStarted || start.Ordinal != 1 || start.TaskKey != "test.child" {
					t.Fatal(start)
				}
				if tc.process != "" {
					if err := agent.ReplyOK(reply, nil); err != nil {
						t.Fatal(err)
					}
					child := (<-agent.Incoming()).(*workerproto.ProcessStarted)
					reply = child.ID
					expected = "on_started_failed"
				}
				// The start acknowledgement exceeded its original deadline. The
				// process must already have been stopped, or never launched at all.
				time.Sleep(time.Minute + time.Second)
				synctest.Wait()
				var endID string
				select {
				case m := <-agent.Incoming():
					switch end := m.(type) {
					case *workerproto.ProcessEnded:
						want := tc.process
						if want == "" {
							want = executor.CleanupNotStarted
						}
						if tc.source || end.AttemptID != start.AttemptID || end.Epoch != start.Epoch ||
							end.Ordinal != start.Ordinal || end.TaskKey != start.TaskKey ||
							end.Cleanup != string(want) || (end.PID == 0) != (tc.process == "") {
							t.Fatalf("task end: %+v", end)
						}
						endID = end.ID
					case *workerproto.Intent:
						if !tc.source || end.Kind != workerproto.IntentSourceAcquireDone ||
							end.Result != nodeproto.ReasonSourceUnavailable || end.AttemptID != start.AttemptID || end.Epoch != start.Epoch {
							t.Fatalf("source end: %+v", end)
						}
						endID = end.ID
					default:
						t.Fatalf("unexpected %T", m)
					}
				default:
					t.Fatal("missing end record after lost start reply")
				}
				// The halted agent resumes just after lease expiry.
				time.Sleep(nodeproto.LeaseSeconds*time.Second - time.Minute + time.Second)
				if err := agent.ReplyOK(reply, nil); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("finished before the end record was acknowledged")
				default:
				}
				switch tc.reply {
				case "ok":
					if err := agent.ReplyOK(endID, nil); err != nil {
						t.Fatal(err)
					}
				case "error":
					if err := agent.ReplyError(endID, workerproto.ErrUnavailable); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case reason := <-done:
					if reason != expected {
						t.Fatalf("reason %s, want %s", reason, expected)
					}
				case <-time.After(nodeproto.LeaseSeconds * time.Second):
					t.Fatal("unbounded journal wait")
				}
				state, method := w.cleanupState(a)
				want := nodeproto.CleanupConfirmed
				if tc.uncertain {
					want = nodeproto.CleanupUncertain
				}
				if state != want {
					t.Fatalf("cleanup %s", state)
				}
				if tc.process == "" && !tc.uncertain && method != nodeproto.MethodNoProcessStarted {
					t.Fatalf("method %s", method)
				}
			})
		})
	}
}

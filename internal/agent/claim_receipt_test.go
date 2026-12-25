//go:build linux

package agent

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The controller commits the assignment. Lose just its response, including
// a full retry window. On replay the original lease may no longer be live.
func TestInterruptedClaimAnswers(t *testing.T) {
	for _, tc := range []struct {
		name                                          string
		drop                                          int
		stale, cancel, loseRenewal, empty, loseCancel bool
	}{
		{name: "temporary outage", drop: 5},
		{name: "response without a body", drop: 1, empty: true},
		{name: "stale lease", drop: 1, stale: true},
		{name: "cancelled before retry", drop: 1, cancel: true},
		{name: "lost renewal", drop: 1, loseRenewal: true},
		{name: "lost cancellation receipt", drop: 1, cancel: true, loseCancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, "succeed")
			f := h.fc
			f.leaseFor = 90 * time.Second
			f.addJob(h.job())
			// Only alter requests made by this harness to its own controller.
			var mu sync.Mutex
			var keys []string
			renewals := 0
			recordUntil := tc.drop + 1
			if tc.loseRenewal || tc.loseCancel {
				recordUntil++
			}
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				switch {
				case strings.HasSuffix(path, "/claims"):
					mu.Lock()
					keys = append(keys, r.Header.Get(nodeproto.HeaderIdempotencyKey))
					drop := len(keys) <= tc.drop
					mu.Unlock()
					if drop {
						reply := httptest.NewRecorder()
						f.srv.Config.Handler.ServeHTTP(reply, r)
						if reply.Code != http.StatusOK {
							t.Errorf("claim status %d", reply.Code)
						}
						if tc.empty {
							w.WriteHeader(http.StatusOK)
							return
						}
						fail(w, http.StatusServiceUnavailable, "UNAVAILABLE")
						return
					}
				case tc.loseCancel && strings.HasSuffix(path, "/complete"):
					reply := httptest.NewRecorder()
					f.srv.Config.Handler.ServeHTTP(reply, r)
					if reply.Code != http.StatusAccepted {
						t.Errorf("cancellation status %d", reply.Code)
					}
					fail(w, http.StatusServiceUnavailable, "UNAVAILABLE")
					return
				case strings.Contains(path, "/attempts/") && strings.HasSuffix(path, "/heartbeat"):
					mu.Lock()
					renewals++
					first := renewals == 1
					mu.Unlock()
					switch {
					case tc.loseRenewal && first:
						fail(w, http.StatusServiceUnavailable, "UNAVAILABLE")
						return
					case tc.stale:
						fail(w, http.StatusConflict, nodeproto.CodeStaleAttempt)
						return
					case tc.cancel && first:
						ok(w, http.StatusOK, nodeproto.AttemptHeartbeatResponse{ExpiresAt: time.Now().Add(time.Minute), CancelRequested: true})
						return
					}
				}
				f.srv.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(gateway.Close)
			logs := &lockedBuf{}
			cfg := testConfig(gateway.URL, h.state, h.token, h.rootID, h.src, "worker")
			cfg.Log = logs
			cfg.LeaseDuration = 90 * time.Second
			cfg.HeartbeatInterval = time.Second
			_, cancel, done := startAgent(t, cfg)
			if !tc.stale {
				c := waitFor(t, f.completeCh, time.Minute, "completion")
				want := nodeproto.OutcomeSucceeded
				if tc.cancel {
					want = nodeproto.OutcomeCancelled
				}
				if c.Outcome != want || c.CleanupState != nodeproto.CleanupConfirmed {
					t.Fatalf("completion %+v", c)
				}
			}
			if tc.stale || tc.loseCancel {
				report := waitFor(t, f.reportCh, time.Minute, "expired claim cleanup")
				if report.Method != nodeproto.MethodNoProcessStarted || report.CleanupState != nodeproto.CleanupConfirmed {
					t.Fatalf("cleanup %+v", report)
				}
			}
			cancel()
			err := <-done
			done <- nil
			if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(keys) < recordUntil || renewals == 0 {
				t.Fatalf("claims %d renewals %d", len(keys), renewals)
			}
			for _, key := range keys[:recordUntil] {
				if key == "" || key != keys[0] {
					t.Fatal("changed key before a definitive answer")
				}
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.attempts) != 1 || f.busyClaims != 0 || f.overlapClaims != 0 {
				t.Fatalf("leases %d busy %d concurrent %d", len(f.attempts), f.busyClaims, f.overlapClaims)
			}
			dispatches := strings.Count(logs.String(), "attempt_claimed")
			wantDispatches := 1
			if tc.cancel || tc.stale {
				wantDispatches = 0
			}
			if dispatches != wantDispatches {
				t.Fatalf("%d dispatches", dispatches)
			}
		})
	}
}

// Hold the receipt between the controller's decision and the worker's job.
// A drain must wait for the assignment. A worker already lost must have
// exactly one failure report and no watchdog renewing an unreachable job.
func TestClaimDuringWorkerStop(t *testing.T) {
	for _, action := range []string{"drain", "stop command", "exit", "shutdown", "cancel", "slow journal"} {
		t.Run(action, func(t *testing.T) {
			h := newHarness(t, "succeed")
			h.fc.addJob(h.job())
			logs := &lockedBuf{}
			cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker")
			cfg.Log = logs
			cfg.LeaseDuration = 90 * time.Second
			if action == "slow journal" {
				cfg.LeaseDuration = 4 * time.Second
				cfg.LeaseMargin = 3 * time.Second
			}
			type running struct {
				ag   *Agent
				stop context.CancelFunc
			}
			started := make(chan running, 1)
			var once sync.Once
			claimAnswered = func(id string) {
				once.Do(func() {
					s := <-started
					ag := s.ag
					ag.mu.Lock()
					w := ag.workers[id]
					ag.mu.Unlock()
					switch action {
					case "exit":
						ag.stopWorker(w)
					case "shutdown":
						s.stop()
					case "cancel":
						var attempt string
						h.fc.mu.Lock()
						for key := range h.fc.attempts {
							attempt = key
						}
						h.fc.mu.Unlock()
						if err := ag.applyCommand(nodeproto.Command{CommandID: domain.NewID(), Sequence: 1, Kind: nodeproto.CommandCancelAttempt, WorkerID: &id, AttemptID: &attempt}); err != nil {
							t.Error(err)
						}
						return
					case "slow journal":
						ag.journal.With(func(j *Journal) {
							j.beforeAppend = func(r Record) error {
								if r.Kind == RecAttemptAssigned {
									time.Sleep(1200 * time.Millisecond)
								}
								return nil
							}
						})
						return
					case "drain":
						ag.beginDrain()
						return
					case "stop command":
						if err := ag.applyCommand(nodeproto.Command{CommandID: domain.NewID(), Sequence: 1, Kind: nodeproto.CommandStopWorker, WorkerID: &id}); err != nil {
							t.Error(err)
						}
						return
					}
					deadline := time.Now().Add(15 * time.Second)
					for time.Now().Before(deadline) {
						ag.mu.Lock()
						gone, stopping := ag.workers[id] != w, ag.shutting
						ag.mu.Unlock()
						if action == "exit" && gone || action == "shutdown" && stopping {
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
					t.Error("worker stop did not start")
				})
			}
			t.Cleanup(func() { claimAnswered = nil })
			ag, cancel, done := startAgent(t, cfg)
			started <- running{ag, cancel}
			completion := waitFor(t, h.fc.completeCh, time.Minute, "claim settlement")
			switch action {
			case "cancel":
				if completion.Outcome != nodeproto.OutcomeCancelled || strings.Contains(logs.String(), "attempt_claimed") {
					t.Fatalf("cancel before dispatch: %+v", completion)
				}
			case "exit", "shutdown", "slow journal":
				if completion.Outcome != nodeproto.OutcomeFailed || strings.Contains(logs.String(), "attempt_claimed") {
					t.Fatalf("job dispatched during %s: %+v", action, completion)
				}
			default:
				if completion.Outcome != nodeproto.OutcomeSucceeded {
					t.Fatalf("interrupted during %s: %+v", action, completion)
				}
			}
			if completion.CleanupState != nodeproto.CleanupConfirmed {
				t.Fatalf("uncertain cleanup: %+v", completion)
			}
			cancel()
			err := <-done
			done <- nil
			if err != nil {
				t.Fatal(err)
			}
			h.fc.mu.Lock()
			defer h.fc.mu.Unlock()
			if len(h.fc.attempts) != 1 || len(h.fc.completeCh) != 0 {
				t.Fatal("claim settled more than once")
			}
		})
	}
}

func TestControlBelongsToOneAttempt(t *testing.T) {
	var output bytes.Buffer
	old, next := &activeAttempt{}, &activeAttempt{}
	w := &workerProc{id: domain.NewID(), att: old, conn: workerproto.NewConn(bytes.NewReader(nil), &output)}
	ag := &Agent{workers: map[string]*workerProc{w.id: w}}
	w.delivery.Lock()
	done := make(chan struct{})
	go func() {
		ag.signalAttempt(w, old, &workerproto.Cancel{Reason: workerproto.CancelRunRequested})
		close(done)
	}()
	ag.mu.Lock()
	w.att = next
	ag.mu.Unlock()
	w.delivery.Unlock()
	waitFor(t, done, 5*time.Second, "cancel recheck")
	if output.Len() != 0 {
		t.Fatal("late cancellation reached a different job")
	}
	ag.signalAttempt(w, next, &workerproto.Cancel{Reason: workerproto.CancelRunRequested})
	if !strings.Contains(output.String(), workerproto.CancelRunRequested) {
		t.Fatal("current job did not get cancellation")
	}
}

// The worker stops without a process once the supervisor closes the pipe.
// It never reads the shutdown request.
type unreadWorkerInput struct {
	io.WriteCloser
	exited chan struct{}
}

func (w unreadWorkerInput) Close() error {
	close(w.exited)
	return w.WriteCloser.Close()
}

func TestShutdownWhenWorkerStopsReading(t *testing.T) {
	in, writer := io.Pipe()
	defer in.Close()
	exited := make(chan struct{})
	w := &workerProc{stdin: unreadWorkerInput{writer, exited}, conn: workerproto.NewConn(bytes.NewReader(nil), writer), exited: exited}
	done := make(chan struct{})
	go func() {
		(&Agent{}).stopWorker(w)
		close(done)
	}()
	waitFor(t, done, workerExitGrace+5*time.Second, "worker input closure")
}

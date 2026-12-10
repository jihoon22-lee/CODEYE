//go:build linux

package agent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// heartbeatsAfter waits until the fake has received n heartbeats after
// count from, or d passes. A heartbeat arriving means the agent handled the
// answer of the previous one and went once round its loop, where claimIdle
// runs before the next heartbeat is sent.
func (f *fakeController) heartbeatsAfter(from, n int, d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, c := f.heartbeatState(); c >= from+n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// holdUntilIdleHeartbeats blocks once, for the first claim: until the agent
// has handled two heartbeat answers that still reported the worker idle,
// then up to a second longer for a second claim of the same worker.
func holdUntilIdleHeartbeats(f *fakeController) func(string) {
	var once sync.Once
	return func(string) {
		once.Do(func() {
			_, from := f.heartbeatState()
			f.heartbeatsAfter(from, 3, 20*time.Second)
			select {
			case <-f.claimArrived:
			case <-time.After(time.Second):
			}
		})
	}
}

// TC-1170: a heartbeat answered while a claim is in flight, or while its
// lease is not yet installed, still reports the worker idle. The agent must
// not claim again for that worker: a second claim either leased a second job
// to a busy worker (the worker ignored it and its complete never came) or
// replayed the first lease into a second dispatch. Each case holds the
// claim at one point of that window until idle heartbeats were handled; then
// every job must complete with exactly one claim per worker at a time.
func TestNoSecondClaimWhileAClaimIsInFlight(t *testing.T) {
	cases := []struct {
		name string
		hold func(t *testing.T, f *fakeController)
	}{
		{"answer held at the controller", func(t *testing.T, f *fakeController) {
			f.mu.Lock()
			f.claimArrived = make(chan string, 16)
			f.claimHold = holdUntilIdleHeartbeats(f)
			f.mu.Unlock()
		}},
		{"lease answered but not yet installed", func(t *testing.T, f *fakeController) {
			f.mu.Lock()
			f.claimArrived = make(chan string, 16)
			f.mu.Unlock()
			claimAnswered = holdUntilIdleHeartbeats(f)
			t.Cleanup(func() { claimAnswered = nil })
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, "succeed")
			const jobs = 3
			for range jobs {
				h.fc.addJob(h.job())
			}
			f := h.fc
			tc.hold(t, f)
			logs := &lockedBuf{}
			cfg := testConfig(f.srv.URL, h.state, h.token, h.rootID, h.src, "worker")
			cfg.Log = logs
			_, cancel, done := startAgent(t, cfg)
			for i := range jobs {
				c := waitFor(t, f.completeCh, 60*time.Second, "complete")
				if c.Outcome != nodeproto.OutcomeSucceeded || c.CleanupState != nodeproto.CleanupConfirmed {
					t.Fatalf("attempt %d: complete %+v\nlogs %s", i+1, c, logs.String())
				}
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			done <- nil // for cleanup
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.overlapClaims != 0 || f.replayedClaims != 0 || f.busyClaims != 0 {
				t.Fatalf("claims of one worker overlapped: %d in flight together, %d replayed, %d for a worker holding a lease\nlogs %s", f.overlapClaims, f.replayedClaims, f.busyClaims, logs.String())
			}
			if len(f.attempts) != jobs {
				t.Fatalf("%d leases for %d jobs\nlogs %s", len(f.attempts), jobs, logs.String())
			}
			for id, a := range f.attempts {
				if a.complete == nil {
					t.Fatalf("lease %s never completed\nlogs %s", id, logs.String())
				}
			}
		})
	}
}

// TC-1171: should a lease still reach a worker that already holds one, the
// agent neither installs it over the held attempt nor dispatches it: it ends
// the lease at once as failed (reason worker_busy) with cleanup confirmed,
// since nothing ran and the controller believes the worker owns it. A replay
// of the held lease itself is left alone.
func TestLeaseForAWorkerHoldingOneIsEndedNotRun(t *testing.T) {
	for _, replay := range []bool{false, true} {
		h := newHarness(t, "succeed")
		h.fc.addJob(h.job())
		var agp atomic.Pointer[Agent]
		var held *activeAttempt
		claimAnswered = func(id string) {
			ag := agp.Load()
			ag.mu.Lock()
			defer ag.mu.Unlock()
			w := ag.workers[id]
			lease := nodeproto.Lease{AttemptID: domain.NewID(), LeaseEpoch: 1}
			if replay {
				// The lease being installed is the one this claim answered.
				h.fc.mu.Lock()
				for _, a := range h.fc.attempts {
					lease = a.lease
				}
				h.fc.mu.Unlock()
			}
			held = &activeAttempt{lease: lease, artifactIDs: map[string]string{}, stopWatch: func() {}}
			w.att, w.state = held, nodeproto.WorkerBusy
		}
		t.Cleanup(func() { claimAnswered = nil })
		logs := &lockedBuf{}
		cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker")
		cfg.Log = logs
		ag, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		agp.Store(ag)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- ag.Run(ctx) }()
		if !replay {
			c := waitFor(t, h.fc.completeCh, 30*time.Second, "complete")
			if c.Outcome != nodeproto.OutcomeFailed || c.CleanupState != nodeproto.CleanupConfirmed || c.Reason == nil || *c.Reason != "worker_busy" {
				t.Fatalf("complete %+v\nlogs %s", c, logs.String())
			}
		} else {
			deadline := time.Now().Add(30 * time.Second)
			for !strings.Contains(logs.String(), "claim_replayed_held_lease") && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if !strings.Contains(logs.String(), "claim_replayed_held_lease") {
				t.Fatalf("the replay was not recognised\nlogs %s", logs.String())
			}
			select {
			case c := <-h.fc.completeCh:
				t.Fatalf("the held lease was completed by its replay: %+v", c)
			case <-time.After(500 * time.Millisecond):
			}
		}
		ag.mu.Lock()
		for _, w := range ag.workers {
			if w.att == held {
				w.att, w.state = nil, nodeproto.WorkerIdle
			} else {
				t.Errorf("replay %v: the held attempt was replaced", replay)
			}
		}
		ag.mu.Unlock()
		if n := strings.Count(logs.String(), `"code":"attempt_claimed"`); n != 0 {
			t.Fatalf("replay %v: the lease was installed %d times\nlogs %s", replay, n, logs.String())
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("shutdown: %v", err)
		}
		claimAnswered = nil
	}
}

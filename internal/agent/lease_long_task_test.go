//go:build linux

package agent

import (
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-1550: a worker busy far longer than the lease keeps its attempt: the
// agent's watch renews the lease while the task runs, whatever the task
// does (a direct review session runs for up to 40 minutes, the lease is
// renewed every few seconds), so no lease loss, no completion and a lease
// that stays ahead of the clock; the attempt then ends only by its own
// cancellation, with the task's processes cleaned up.
func TestLeaseRenewedThroughALongTask(t *testing.T) {
	h := newHarness(t, "sleep")
	h.fc.addJob(h.job())
	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker")
	cfg.LeaseDuration = 4 * time.Second
	h.fc.leaseFor = cfg.LeaseDuration
	startAgent(t, cfg)
	p := waitStartedProc(t, h.state)
	var attemptID string
	end := time.Now().Add(3 * cfg.LeaseDuration)
	var last time.Time
	renewed := 0
	for time.Now().Before(end) {
		select {
		case c := <-h.fc.completeCh:
			t.Fatalf("the attempt ended while its task ran: %+v", c)
		case <-time.After(cfg.HeartbeatInterval):
		}
		h.fc.mu.Lock()
		for id, a := range h.fc.attempts {
			attemptID = id
			if a.lease.ExpiresAt.After(last) {
				if !last.IsZero() {
					renewed++
				}
				last = a.lease.ExpiresAt
			}
			if !a.lease.ExpiresAt.After(time.Now()) {
				h.fc.mu.Unlock()
				t.Fatalf("the lease expired at %v while the task ran", a.lease.ExpiresAt)
			}
		}
		h.fc.mu.Unlock()
	}
	if renewed < 3 {
		t.Fatalf("the lease was renewed %d times in %v", renewed, 3*cfg.LeaseDuration)
	}
	if groupEmpty(p.PGID) {
		t.Fatal("the task's processes are gone while the attempt runs")
	}
	h.fc.queueCommand(nodeproto.CommandCancelAttempt, attemptID)
	c := waitFor(t, h.fc.completeCh, 30*time.Second, "complete")
	if c.Outcome != "cancelled" || c.CleanupState != "confirmed" || !groupEmpty(p.PGID) {
		t.Fatalf("complete %+v", c)
	}
}

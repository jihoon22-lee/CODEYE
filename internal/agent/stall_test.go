package agent

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-1935: a controller that does not answer for a minute and a half (its
// machine stalled) costs an analysis nothing: a request of the attempt is
// repeated until it is answered. It ends when the lease has run out, on a
// definite refusal, and soon after the lease was lost.
func TestRequestsOfAnAttemptOutlastAStall(t *testing.T) {
	down := &APIError{Status: 503, Code: "UNAVAILABLE", Retryable: true}
	refused := &APIError{Status: 409, Code: nodeproto.CodeStaleAttempt}
	for name, c := range map[string]struct {
		answersAfter time.Duration
		answer       error
		stale        bool
		want         error
		atLeast      time.Duration
		atMost       time.Duration
	}{
		"answered after a stall":      {answersAfter: 90 * time.Second, atLeast: 90 * time.Second, atMost: 100 * time.Second},
		"refused after a stall":       {answersAfter: 90 * time.Second, answer: refused, want: refused, atLeast: 90 * time.Second, atMost: 100 * time.Second},
		"never answered":              {answersAfter: time.Hour, want: down, atLeast: 180 * time.Second, atMost: 200 * time.Second},
		"the lease is already lost":   {answersAfter: time.Hour, stale: true, want: down, atMost: 20 * time.Second},
		"answered on the first tries": {atMost: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ag := &Agent{ctx: ctx}
				att := &activeAttempt{lease: nodeproto.Lease{LeaseSeconds: 180}, stale: c.stale}
				start := time.Now()
				err := ag.untilAnswered(att, func() error {
					if time.Since(start) < c.answersAfter {
						return down
					}
					return c.answer
				})
				if !errors.Is(err, c.want) {
					t.Fatalf("error %v, want %v", err, c.want)
				}
				if took := time.Since(start); took < c.atLeast || took > c.atMost {
					t.Fatalf("ended after %v, want %v to %v", took, c.atLeast, c.atMost)
				}
			})
		})
	}
}

// TC-1935: a node follows the length its lease names. The length stored when
// the node enrolled counts only for a controller that names none.
func TestLeaseLengthComesFromTheLease(t *testing.T) {
	enrolled := &Agent{ident: &Identity{LeaseSeconds: 30}}
	if got := enrolled.leaseDuration(nodeproto.Lease{LeaseSeconds: 180}); got != 180*time.Second {
		t.Fatalf("the lease names 180 s, the node uses %v", got)
	}
	if got := enrolled.leaseDuration(nodeproto.Lease{}); got != 30*time.Second {
		t.Fatalf("a lease without a length: %v", got)
	}
}

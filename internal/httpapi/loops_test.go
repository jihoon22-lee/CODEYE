package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// stepStore is a Store whose lease sweep is a controllable step; the other
// loop calls are never reached because only the sweep interval is set.
type stepStore struct {
	Store
	sweep func(ctx context.Context) (int, error)
}

func (s *stepStore) SweepExpiredAttempts(ctx context.Context) (int, error) { return s.sweep(ctx) }
func (s *stepStore) CancelReplacedRuns(context.Context) (int, error)       { return 0, nil }
func (s *stepStore) FailUnheldPinnedRuns(context.Context) (int, error)     { return 0, nil }

// guardedLog fails the test for any line written after the guarded function
// returned.
type guardedLog struct {
	t        *testing.T
	returned atomic.Bool
	lines    atomic.Int32
}

func (g *guardedLog) Write(p []byte) (int, error) {
	g.lines.Add(1)
	if g.returned.Load() {
		g.t.Errorf("log line written after Serve returned: %s", p)
	}
	return len(p), nil
}

func startStepServer(t *testing.T, st Store, log *guardedLog) (srv *Server, ln net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv, err = New(Config{
		Listen:        netip.MustParseAddrPort(ln.Addr().String()),
		SweepInterval: 5 * time.Millisecond,
		// Only the lease sweep runs.
		ReconcileInterval: -1,
		DeletionInterval:  -1,
		PublishInterval:   -1,
		Retention:         RetentionConfig{Mode: postgres.RetentionOff},
		Logger:            slog.New(slog.NewJSONHandler(log, nil)),
	}, st)
	if err != nil {
		t.Fatal(err)
	}
	return srv, ln
}

// Serve returns only after a loop step that is in flight when shutdown
// begins has finished: nothing of the controller runs, queries or logs once
// the caller closes the store.
func TestServeWaitsForLoopStepsBeforeReturning(t *testing.T) {
	log := &guardedLog{t: t}
	var entered, finished atomic.Bool
	var callsAfterReturn atomic.Int32
	st := &stepStore{sweep: func(ctx context.Context) (int, error) {
		if log.returned.Load() {
			callsAfterReturn.Add(1)
		}
		entered.Store(true)
		<-ctx.Done()
		// The step completes its own work after cancellation, then reports it.
		time.Sleep(200 * time.Millisecond)
		finished.Store(true)
		return 3, nil
	}}
	srv, ln := startStepServer(t, st, log)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()
	for deadline := time.Now().Add(5 * time.Second); !entered.Load(); {
		if time.Now().After(deadline) {
			t.Fatal("the loop never started its step")
		}
		time.Sleep(time.Millisecond)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	log.returned.Store(true)
	if !finished.Load() {
		t.Fatal("Serve returned while a loop step was still running")
	}
	time.Sleep(100 * time.Millisecond)
	if n := callsAfterReturn.Load(); n != 0 {
		t.Fatalf("%d store calls after Serve returned", n)
	}
}

// A loop that ignores cancellation is named in an UncleanShutdownError after
// the bound, never reported as a clean stop.
func TestServeReportsLoopThatDoesNotStop(t *testing.T) {
	old := loopStopWait
	loopStopWait = 200 * time.Millisecond
	t.Cleanup(func() { loopStopWait = old })
	log := &guardedLog{t: t}
	release := make(chan struct{})
	var entered atomic.Bool
	st := &stepStore{sweep: func(context.Context) (int, error) {
		entered.Store(true)
		<-release
		return 0, nil
	}}
	srv, ln := startStepServer(t, st, log)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()
	for deadline := time.Now().Add(5 * time.Second); !entered.Load(); {
		if time.Now().After(deadline) {
			t.Fatal("the loop never started its step")
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	stop()
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return within the bound")
	}
	var unclean *UncleanShutdownError
	if !errors.As(err, &unclean) || len(unclean.Loops) != 1 || unclean.Loops[0] != "lease_sweep" {
		t.Fatalf("Serve returned %v, want an UncleanShutdownError naming lease_sweep", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Serve took %s to report", d)
	}
	// The loop is released after the assertions; its log lines are not the
	// subject here.
	log.returned.Store(true)
	close(release)
	time.Sleep(50 * time.Millisecond)
}

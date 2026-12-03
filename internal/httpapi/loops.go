package httpapi

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// loopStopWait bounds how long Serve waits for the background loops after it
// cancels them. A loop step is bounded by storeTimeout and checks its
// context between calls, so a loop that honours cancellation returns well
// inside this. A variable so a test can shorten it.
var loopStopWait = storeTimeout + 5*time.Second

// UncleanShutdownError reports background loops that had not returned when
// the wait for them ended. Serve returns it (joined with any server error);
// those loops may still be running.
type UncleanShutdownError struct {
	Loops []string
}

func (e *UncleanShutdownError) Error() string {
	return "httpapi: background loops still running after " + loopStopWait.String() + ": " + strings.Join(e.Loops, ", ")
}

// loopSet runs the controller's background loops and waits for them.
type loopSet struct {
	mu      sync.Mutex
	running map[string]bool
	wg      sync.WaitGroup
}

func newLoopSet() *loopSet { return &loopSet{running: map[string]bool{}} }

// start runs fn in its own goroutine under name.
func (l *loopSet) start(name string, fn func()) {
	l.mu.Lock()
	l.running[name] = true
	l.mu.Unlock()
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		defer func() {
			l.mu.Lock()
			delete(l.running, name)
			l.mu.Unlock()
		}()
		fn()
	}()
}

// wait returns nil once every loop has returned, or the names of the loops
// still running after d.
func (l *loopSet) wait(d time.Duration) []string {
	done := make(chan struct{})
	go func() { l.wg.Wait(); close(done) }()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make([]string, 0, len(l.running))
	for name := range l.running {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

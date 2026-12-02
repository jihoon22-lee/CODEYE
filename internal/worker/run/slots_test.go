package run

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// TC-442: runShared starts tasks in plan order, never holds more weight
// than the slots (a heavier task runs alone), overlaps tasks that fit, and
// stops starting at the first refused admission. The overlap is a
// rendezvous, not a timing: tasks 0 (weight 2) and 1 (weight 1) fit in 3
// slots together and each waits until the other has started, so a
// sequential runShared fails here instead of passing.
func TestRunSharedBoundsTheWeight(t *testing.T) {
	weights := []int{2, 1, 1, 3, 1, 9, 1}
	started := make([]chan struct{}, len(weights))
	for k := range started {
		started[k] = make(chan struct{})
	}
	meet := func(k, other int) {
		select {
		case <-started[other]:
		case <-time.After(10 * time.Second):
			t.Errorf("task %d ran without task %d although both fit", k, other)
		}
	}
	var mu sync.Mutex
	used, inFlight, peakTasks := 0, 0, 0
	var admitted []int
	runShared(3, weights, func(k int) bool { admitted = append(admitted, k); return true }, func(k int) {
		need := min(weights[k], 3)
		mu.Lock()
		used += need
		inFlight++
		peakTasks = max(peakTasks, inFlight)
		over := used > 3
		mu.Unlock()
		if over {
			t.Errorf("weight %d above 3 slots when task %d started", used, k)
		}
		close(started[k])
		switch k {
		case 0:
			meet(0, 1)
		case 1:
			meet(1, 0)
		default:
			time.Sleep(2 * time.Millisecond)
		}
		mu.Lock()
		used -= need
		inFlight--
		mu.Unlock()
	})
	if !slices.Equal(admitted, []int{0, 1, 2, 3, 4, 5, 6}) || peakTasks < 2 {
		t.Fatalf("admitted %v, at most %d tasks at once", admitted, peakTasks)
	}

	// Three tasks of weight 1 in three slots all run at once.
	var wg sync.WaitGroup
	wg.Add(3)
	all := make(chan struct{})
	go func() { wg.Wait(); close(all) }()
	runShared(3, []int{1, 1, 1}, func(int) bool { return true }, func(k int) {
		wg.Done()
		select {
		case <-all:
		case <-time.After(10 * time.Second):
			t.Errorf("task %d: the three tasks never ran at once", k)
		}
	})

	var ran []int
	runShared(4, []int{1, 1, 1, 1}, func(k int) bool { return k < 2 }, func(k int) {
		mu.Lock()
		ran = append(ran, k)
		mu.Unlock()
	})
	slices.Sort(ran)
	if !slices.Equal(ran, []int{0, 1}) {
		t.Fatalf("after a refused admission: ran %v", ran)
	}
}

// A shared span is the run of consecutive tasks that declare slots.
func TestSharedSpanStopsAtATaskThatRunsAlone(t *testing.T) {
	var tasks []*taskRun
	for _, s := range []int{1, 2, 0, 1} {
		tasks = append(tasks, &taskRun{spec: analysis.TaskSpec{Slots: s}})
	}
	if sharedSpan(tasks, 0) != 2 || sharedSpan(tasks, 2) != 2 || sharedSpan(tasks, 3) != 4 {
		t.Fatalf("spans %d %d %d", sharedSpan(tasks, 0), sharedSpan(tasks, 2), sharedSpan(tasks, 3))
	}
}

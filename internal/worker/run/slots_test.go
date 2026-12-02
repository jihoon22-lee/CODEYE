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
// stops starting at the first refused admission.
func TestRunSharedBoundsTheWeight(t *testing.T) {
	weights := []int{2, 1, 1, 3, 1, 9, 1}
	var mu sync.Mutex
	used, peak := 0, 0
	var admitted []int
	runShared(3, weights, func(k int) bool { admitted = append(admitted, k); return true }, func(k int) {
		need := min(weights[k], 3)
		mu.Lock()
		used += need
		peak = max(peak, used)
		over := used > 3
		mu.Unlock()
		if over {
			t.Errorf("weight %d above 3 slots when task %d started", used, k)
		}
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		used -= need
		mu.Unlock()
	})
	if !slices.Equal(admitted, []int{0, 1, 2, 3, 4, 5, 6}) || peak != 3 {
		t.Fatalf("admitted %v peak %d", admitted, peak)
	}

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

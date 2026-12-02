package run

import (
	"slices"
	"sync"
)

// Concurrent analyzer tasks of one attempt (docs/EXECUTION.md#분석기-동시-실행).
//
// A task whose TaskSpec.Slots is set only reads the workspace copy and the
// snapshot and writes below its own scratch directory, so its result does
// not depend on which other such task runs beside it. A maximal sequence of
// consecutive such tasks in the plan is a shared span. Every other task
// (discovery, dependency fetch, compile DB generation, tests, review roles,
// analyzers that write or execute repository code) runs alone at its plan
// position, so it starts after everything before it ended and before
// anything after it starts, as in sequential execution.
//
// Inside a span tasks start in plan order: a task waits until the slots the
// running tasks occupy plus its own fit in the attempt's analyzer slots
// (hello analyzer_slots). With one slot every task runs alone and the
// attempt is exactly sequential.

// MaxAnalyzerSlots bounds the hello's analyzer_slots.
const MaxAnalyzerSlots = 64

// sharedSpan returns the end (exclusive) of the shared span starting at
// plan index i: the first index from i whose task is not shared. A span of
// fewer than two tasks gains nothing and is run like any other task.
func sharedSpan(tasks []*taskRun, i int) int {
	j := i
	for j < len(tasks) && tasks[j].spec.Slots > 0 {
		j++
	}
	return j
}

// runShared runs the tasks of one span in plan order (index k of weights)
// with at most slots weight units running at once. A weight above slots
// counts as slots: the task runs alone. admit reports, under the gate,
// whether task k may still start; the first false stops the span (the
// attempt is stopping) and leaves the remaining tasks queued. run executes
// task k and reports whether it changed the workspace: from then on every
// task of the span runs alone, so a task that turned out not to be
// read-only touches no sibling. runShared returns once every started task
// has ended.
func runShared(slots int, weights []int, admit func(k int) bool, run func(k int) (changed bool)) {
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	used, alone := 0, false
	var wg sync.WaitGroup
	for k, w := range weights {
		mu.Lock()
		need := 0
		for {
			need = min(max(w, 1), slots)
			if alone {
				need = slots
			}
			if used+need <= slots {
				break
			}
			cond.Wait()
		}
		if !admit(k) {
			mu.Unlock()
			break
		}
		used += need
		mu.Unlock()
		wg.Go(func() {
			changed := run(k)
			mu.Lock()
			used -= need
			alone = alone || changed
			cond.Broadcast()
			mu.Unlock()
		})
	}
	wg.Wait()
}

// changedWorkspace reports a task result whose workspace restore found or
// failed to undo a change (worker.restoreWorkspace).
func changedWorkspace(limitations []string) bool {
	return slices.ContainsFunc(limitations, func(l string) bool {
		return l == LimWorkspaceRestored || l == LimWorkspaceLeftovers || l == LimWorkspaceRestoreError
	})
}

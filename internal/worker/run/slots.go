package run

import (
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// Concurrent analyzer tasks of one attempt (docs/EXECUTION.md#분석기-동시-실행).
//
// A task whose TaskSpec.Slots is set only reads the workspace copy and the
// snapshot and writes below its own scratch directory, so its result does
// not depend on which other such task runs beside it. A maximal sequence of
// consecutive such tasks in the plan is a shared span. Every other task
// (discovery, dependency fetch, compile DB generation, tests, review roles,
// analyzers that write, execute repository code or whose findings depend on
// the time they get) runs alone at its plan position, so it starts after
// everything before it ended and before anything after it starts, as in
// sequential execution.
//
// Inside a span tasks start in plan order: a task waits until the slots the
// running tasks occupy plus its own fit in the attempt's analyzer slots
// (hello analyzer_slots). With one slot no span is formed and the attempt is
// exactly sequential.
//
// The workspace restore that follows every task alone runs once when the
// span has ended: a restore while siblings run would remove or rewrite what
// a running tool reads. A read-only task leaves nothing to restore; if the
// span left a change anyway, every task of the span that ran carries the
// restore's limitation, because no one of them can be named.

// MaxAnalyzerSlots bounds the hello's analyzer_slots.
const MaxAnalyzerSlots = 64

// sharedSpan returns the end (exclusive) of the shared span starting at
// plan index i: the first index from i whose task is not shared.
func sharedSpan(tasks []*taskRun, i int) int {
	j := i
	for j < len(tasks) && tasks[j].spec.Slots > 0 {
		j++
	}
	return j
}

// runShared runs the tasks of one span in plan order (index k of weights)
// with at most slots weight units running at once; a weight above slots
// counts as slots, so the task runs alone. admit reports, once the task
// fits, whether task k may still start; the first false stops the span (the
// attempt is stopping) and leaves the remaining tasks queued. runShared
// returns once every started task has ended.
func runShared(slots int, weights []int, admit func(k int) bool, run func(k int)) {
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	used := 0
	var wg sync.WaitGroup
	for k, w := range weights {
		need := min(max(w, 1), slots)
		mu.Lock()
		for used+need > slots {
			cond.Wait()
		}
		if !admit(k) {
			mu.Unlock()
			break
		}
		used += need
		mu.Unlock()
		wg.Go(func() {
			run(k)
			mu.Lock()
			used -= need
			cond.Broadcast()
			mu.Unlock()
		})
	}
	wg.Wait()
}

// restoreAfterSpan restores the workspace once the span's tasks have all
// ended and adds what it found to every task of the span that ran (their
// manifest entries are written when the attempt ends).
func (w *worker) restoreAfterSpan(a *attempt, span []*taskRun) {
	lims := w.restoreWorkspace(a)
	if len(lims) == 0 {
		return
	}
	w.log("warn", "shared_span_changed_workspace", "a read-only analyzer task changed the workspace copy")
	for _, t := range span {
		if !t.started {
			continue
		}
		t.result.Limitations = append(t.result.Limitations, lims...)
		for _, l := range lims {
			if nodeproto.ValidReason(l) {
				t.manifest.Limitations = append(t.manifest.Limitations, l)
			}
		}
	}
}

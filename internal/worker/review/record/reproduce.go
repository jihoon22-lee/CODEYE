package record

import (
	"fmt"
	"strings"
)

// The reproduction test tasks (docs/REVIEW.md#재현-테스트): with the
// setting on, the plan ends with MaxReproductionTasks tasks; task rNN takes
// the NN-th candidate in the review's fixed order. Each may make ReproduceMaxCalls
// model calls, counted outside the call ceiling (OutsideCeiling), so an
// attempt makes at most the ceiling plus MaxReproductionTasks *
// ReproduceMaxCalls calls and the setting never takes a call from another
// task.
const (
	StageReproduce       = "reproduce"
	MaxReproductionTasks = 4
	// ReproduceMaxCalls bounds one task: its request and one format repair
	// or retry of a reply that was not JSON.
	ReproduceMaxCalls = 2
)

// ReproduceTaskKey is the key of reproduction task i (0-based):
// review.reproduce.r01 to r04.
func ReproduceTaskKey(i int) string { return fmt.Sprintf("review.reproduce.r%02d", i+1) }

// ReproduceTask reports a reproduction task key and its 0-based number.
func ReproduceTask(key string) (int, bool) {
	if !strings.HasPrefix(key, "review."+StageReproduce+".") {
		return 0, false
	}
	for i := range MaxReproductionTasks {
		if ReproduceTaskKey(i) == key {
			return i, true
		}
	}
	return 0, false
}

// ReproductionTestsUnavailable is why this build refuses the setting
// turned on: the tasks would select their candidates and stop there. The
// setting and the plan are in place so that the build that writes and runs
// the tests changes no other part of the plan.
const ReproductionTestsUnavailable = "is not available in this build: the reproduction tests are not written or run yet"

// ReproductionCallsMax is the most calls the reproduction tasks of one
// attempt make together, on top of the call ceiling.
const ReproductionCallsMax = MaxReproductionTasks * ReproduceMaxCalls

// OutsideCeiling reports a call ledger key the call ceiling does not count:
// a purpose exchange (IsPurposeTask) or a reproduction task. Each has its
// own bound (TaskMaxCalls).
func OutsideCeiling(key string) bool {
	_, reproduce := ReproduceTask(key)
	return IsPurposeTask(key) || reproduce
}

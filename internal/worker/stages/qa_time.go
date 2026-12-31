package stages

import (
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// The same deadline governs queue admission, tool execution and retries.
// Never shorten the attempt itself: the next stage can use time left over
// by a check that finished early.
func (a *attempt) qaDeadline(stage string) time.Time {
	available := func(id string) bool {
		st := a.guide.Stage(id)
		if a.excluded(st) != nil || a.change.nothing(id, a.before) != "" {
			return false
		}
		_, blocked := a.notStarted(st)
		return !blocked
	}
	// Keep two shares for decisions on new evidence, one for the editor,
	// and one for each applicable check still to come.
	share := a.limits.closing()
	reserve := 3 * share
	if stage != "load" && available("load") {
		reserve += share
	}
	if stage == "test" && len(a.before.List("checklist.items")) > 0 && available("app") {
		reserve += share
	}
	return a.deadline.Add(-reserve)
}

// The assessment lists requests in judgment priority order. Move complete
// batches so a screen and its related checks stay together. Keep all other
// batches in their original order, even if two requests name the same item.
func (h *assessment) requestedFirst(stage string, shares []guide.Share) []guide.Share {
	if len(shares) < 2 || len(h.requests) == 0 {
		return shares
	}
	batch := map[string]int{}
	for i, share := range shares {
		for _, item := range share["checklist.items"] {
			batch[item.Str("id")] = i
		}
	}
	seen := make([]bool, len(shares))
	ordered := make([]guide.Share, 0, len(shares))
	for _, q := range h.requests {
		if i, ok := batch[q.Item]; q.Stage == stage && q.Item != "" && ok && !seen[i] {
			ordered = append(ordered, shares[i])
			seen[i] = true
		}
	}
	for i, share := range shares {
		if !seen[i] {
			ordered = append(ordered, share)
		}
	}
	return ordered
}

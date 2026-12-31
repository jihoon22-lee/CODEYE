package stages

import (
	"slices"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func (a *attempt) applicable(id string) bool {
	st := a.guide.Stage(id)
	if a.excluded(st) != nil || a.change.nothing(id, a.before) != "" {
		return false
	}
	// Readers can inspect the existing state, but must not open a workspace.
	if st.Commands == guide.CommandsRequired && (!a.job.AllowRepositoryCode || a.site != nil && a.site.code != "") {
		return false
	}
	_, blocked := a.notStarted(st)
	return !blocked
}

// Walk backwards from the editor. A check can use all the time its
// predecessors left. Only checks with work to do need a turn of their own.
func (a *attempt) qaDeadline(stage string) time.Time {
	share := a.limits.closing()
	reserve := share // editor
	for _, next := range []string{"load", "app", "test"} {
		if next == stage {
			break
		}
		if next != "load" && len(a.before.List("checklist.items")) == 0 {
			continue
		}
		if a.applicable(next) {
			reserve += share
		}
	}
	// With no applicable checks, the initial judgment is already final.
	if executionStage(stage) || reserve > share {
		reserve += 2 * share // judgment on new evidence
	}
	return a.deadline.Add(-reserve)
}

func (a *attempt) judgmentDeadline() time.Time {
	if a.job.Revision != nil && a.currentTask == stagedoc.JudgmentTask {
		return a.qaDeadline("recheck")
	}
	return a.deadline.Add(-a.limits.closing())
}

// Admission, execution and retries use the same deadline. Reserving time
// for later work must never stop the attempt or shorten its own deadline.
func (a *attempt) conversationWindow(st *guide.Stage) (time.Time, string) {
	if a.job.Revision != nil {
		switch {
		case st.ID == "code_review" || st.ID == "conformance":
			reserve := 2 * a.limits.closing() // first judgment
			if st.ID == "code_review" && len(a.before.List("documents.promises")) > 0 && a.applicable("conformance") {
				reserve += a.limits.closing()
			}
			return a.qaDeadline("recheck").Add(-reserve), ReasonReviewWindow
		case a.currentTask == stagedoc.JudgmentTask:
			return a.judgmentDeadline(), ReasonReviewWindow
		case a.initial != nil && executionStage(st.ID):
			return a.qaDeadline(st.ID), ReasonQAWindow
		}
	}
	if st.Per == guide.PerProblem {
		return a.judgmentDeadline(), ""
	}
	return a.deadline, ""
}

// The assessment lists requests in judgment priority order. Move complete
// batches so a screen and its related checks stay together. Keep all other
// batches in their original order, even if two requests name the same item.
func (h *assessment) requestedFirst(stage string, shares []guide.Share) ([]guide.Share, map[string]int) {
	if len(shares) < 2 || len(h.requests) == 0 {
		return shares, nil
	}
	batch := map[string]int{}
	for i, share := range shares {
		for _, item := range share["checklist.items"] {
			batch[item.Str("id")] = i
		}
	}
	// Count linked conditions before scheduling those that have no item.
	// The latter get a batch number, never a fabricated checklist link.
	load := make([]int, len(shares))
	for _, q := range h.requests {
		if i, ok := batch[q.Item]; q.Stage == stage && q.Item != "" && ok {
			load[i]++
		}
	}
	placed := make(map[int]int, len(shares))
	var unlinked map[string]int
	ordered := make([]guide.Share, 0, len(shares))
	for _, q := range h.requests {
		if q.Stage != stage {
			continue
		}
		i, ok := batch[q.Item]
		if q.Item == "" && stage == "test" {
			i = slices.Index(load, slices.Min(load))
			load[i]++
		} else if !ok {
			continue
		}
		if _, ok := placed[i]; !ok {
			placed[i] = len(ordered)
			ordered = append(ordered, shares[i])
		}
		if q.Item == "" {
			if unlinked == nil {
				unlinked = map[string]int{}
			}
			unlinked[q.Problem.Str("id")] = placed[i]
		}
	}
	for i, share := range shares {
		if _, ok := placed[i]; !ok {
			ordered = append(ordered, share)
		}
	}
	return ordered, unlinked
}

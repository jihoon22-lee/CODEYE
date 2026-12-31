package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// TC-1983. Each condition needs a separate plan and control, while the
// checklist itself must still have just one answer per item.
func TestAdditionalChecksBalanceIndependentTrials(t *testing.T) {
	h := &assessment{}
	for n, item := range []string{"item-d", "item-c", "item-a", "item-a", "item-b", "item-b", "", "", ""} {
		h.requests = append(h.requests, trialRequest{Stage: "test", Item: item, Problem: guide.Entry{"id": fmt.Sprintf("trial-%d", n), "condition": fmt.Sprintf("입력 조건 %d", n)}})
	}
	h.requests = append(h.requests, trialRequest{Stage: "app", Problem: guide.Entry{"id": "separate-app"}})
	want := [][]string{{"item-d"}, {"item-b", "item-c"}, {"item-a"}}
	original := inputHash(h.requests)
	seen := map[string]int{}
	count := 0
	r := newRig(t, testBase(), Limits{Batch: 3}, func(c *chat) opencode.Reply {
		if count >= len(want) || !slices.Equal(c.share(), want[count]) {
			t.Fatalf("unexpected share %d: %v", count, c.share())
		}
		var received []string
		for _, q := range h.requests {
			if !strings.Contains(c.texts[0], jsonLine(q)) {
				continue
			}
			received = append(received, q.Problem.Str("id"))
			seen[q.Problem.Str("id")]++
			if q.Stage != "test" || q.Item != "" && !slices.Contains(c.share(), q.Item) {
				t.Fatal("wrong stage or item", q)
			}
		}
		slices.Sort(received)
		if len(received) != 3 || strings.Contains(c.texts[0], "이 대화는 다음만 맡는다: ") ||
			!strings.Contains(c.texts[0], "실행 대조(problem_id) · "+strings.Join(received, ", ")+"\n") {
			t.Errorf("trial assignments must be distinct from checklist IDs: %v", received)
		}
		count++
		for _, id := range c.share() {
			c.record("checks", object{"checklist_id": id, "result": "no_test", "note": "대조하지 못했다"})
		}
		if _, refused := c.try("finish", object{"status": "done"}); !refused {
			t.Error("accepted an untested batch as complete")
		}
		return c.finish("partial", "정상 대조를 마치지 못했다", "")
	})
	jobs := r.peer()
	r.given("checklist", "done", "", "", map[string][]object{"items": items(5)})
	a := r.h.attempt(r.job)
	a.initial = h
	r.run(stageTask("test"))
	if count != 3 || len(jobs.work) != 3 || len(seen) != 9 || inputHash(h.requests) != original {
		t.Fatalf("assignments %v grants %d", seen, len(jobs.work))
	}
	for _, q := range h.requests[:9] {
		if seen[q.Problem.Str("id")] != 1 {
			t.Fatal("missing or duplicated", q)
		}
	}
	part := r.parts["test"]
	if len(part.Lists["checks"]) != 5 || part.Status == guide.StatusDone {
		t.Fatalf("unverified trials treated as complete: %v %v", part.Status, part.Reason)
	}
}

func TestTrialBatchesKeepLargeItemsAndRespectChecklistBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name         string
		weights      []int
		extra, limit int
		expected     []int
	}{
		{"large item", []int{8, 1, 1, 1}, 0, 3, []int{8, 3}},
		{"unlinked only", []int{0, 0, 0, 0}, 5, 3, []int{3, 2}},
		{"one available item", []int{1}, 6, 3, []int{7}},
		{"one per batch", []int{1, 1}, 0, 0, []int{1, 1}},
		{"independent discovery", []int{0, 0, 0, 0}, 0, 3, []int{0}},
		{"one request per item", []int{1, 1, 1, 1}, 0, 3, []int{3, 1}},
		{"many per item", []int{2, 2, 2}, 0, 3, []int{2, 2, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h assessment
			add := func(item string) {
				h.requests = append(h.requests, trialRequest{Stage: "test", Item: item, Problem: guide.Entry{"id": fmt.Sprint(len(h.requests))}})
			}
			var checks []guide.Entry
			for i, n := range tc.weights {
				id := fmt.Sprint(i)
				checks = append(checks, guide.Entry{"id": id, "location": fmt.Sprintf("app/file%d.go:1", i)})
				for range n {
					add(id)
				}
			}
			for range tc.extra {
				add("")
			}
			previous := &guide.Result{Stages: map[string]*guide.StageResult{"checklist": {Lists: map[string][]guide.Entry{"items": checks}}}}
			batches, rest := h.additional(previous, tc.limit)
			batches, unlinked := h.requestedFirst("test", batches)
			var counts []int
			var covered []string
			for i, share := range batches {
				if len(share["checklist.items"]) > max(1, tc.limit) {
					t.Fatal("checklist limit exceeded")
				}
				covered = append(covered, shareIDs(share)...)
				_, q := h.work(&guide.Stage{ID: "test"}, share, facts{}, i, unlinked)
				counts = append(counts, len(q))
			}
			for _, e := range rest {
				covered = append(covered, e.Str("id"))
			}
			if !slices.Equal(counts, tc.expected) || !slices.Equal(covered, shareIDs(guide.Share{"checklist.items": checks})) {
				t.Fatalf("sizes %v, IDs %v", counts, covered)
			}
		})
	}
}

func TestUnlinkedTrialKeepsPriorityWhenItsBatchMoves(t *testing.T) {
	shares := []guide.Share{
		{"checklist.items": {{"id": "account"}}},
		{"checklist.items": {{"id": "receipt"}}},
	}
	h := assessment{requests: []trialRequest{
		{Stage: "test", Problem: guide.Entry{"id": "urgent"}},
		{Stage: "test", Item: "account", Problem: guide.Entry{"id": "save"}},
		{Stage: "test", Item: "account", Problem: guide.Entry{"id": "reload"}},
		{Stage: "test", Item: "receipt", Problem: guide.Entry{"id": "print"}},
		{Stage: "test", Problem: guide.Entry{"id": "later"}},
	}}
	order, unlinked := h.requestedFirst("test", shares)
	if len(unlinked) != 2 || unlinked["urgent"] != 0 || unlinked["later"] != 1 ||
		shareIDs(order[0])[0] != "receipt" || shareIDs(order[1])[0] != "account" {
		t.Fatalf("incorrect request mapping after reorder: %v %v", order, unlinked)
	}
}

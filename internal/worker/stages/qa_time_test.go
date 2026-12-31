package stages

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// TC-1812: allow time for decisions and editing without shortening the attempt.
func TestQALeavesTimeForApplicableWork(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		app, load               bool
		testReserve, appReserve int
	}{
		{"both", true, true, 75, 60},
		{"no-load", true, false, 60, 45},
		{"no-app", false, true, 60, 60},
		{"neither", false, false, 45, 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, nil)
			r.peer()
			r.given("environment", "done", "", "", map[string][]object{"applicability": {{"stage": "app", "applies": tc.app}, {"stage": "load", "applies": tc.load}}})
			r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
			a := r.h.attempt(r.job)
			for _, total := range []time.Duration{DefaultAttempt, DefaultAttempt / 2} {
				a.limits.Attempt = total
				for stage, minutes := range map[string]int{"test": tc.testReserve, "app": tc.appReserve, "load": 45} {
					want := time.Duration(minutes) * time.Minute / (DefaultAttempt / total)
					if got := a.deadline.Sub(a.qaDeadline(stage)); got != want {
						t.Errorf("%s reserved %s, want %s", stage, got, want)
					}
				}
			}
		})
	}
}

func TestQACutoffPreservesTheEditorAndLegacyWorkflow(t *testing.T) {
	for _, mode := range []string{"review", "legacy", "exhausted"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				if c.stage == "app" {
					for _, id := range c.share() {
						show(c, id)
					}
					return c.finish("done", "", "")
				}
				return c.finish("not_done", "자료 부족", "다시 확인")
			})
			var calls *assignments
			if mode != "legacy" {
				calls = r.peer()
			}
			r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
			a := r.h.attempt(r.job)
			if calls != nil {
				a.initial = &assessment{}
			}
			a.deadline = time.Now().Add(33 * time.Minute)
			if mode == "exhausted" {
				a.deadline = time.Now()
			}
			end := a.deadline
			r.run(stageTask("app"))
			if mode == "legacy" {
				if r.parts["app"].Status != "done" || len(r.model.chats) != 1 {
					t.Fatal("legacy check was cut short")
				}
				return
			}
			want := ReasonQAWindow
			if mode == "exhausted" {
				want = ReasonTimeUsed
			}
			if r.parts["app"].Status != guide.StatusNotDone || r.docs["app"].Condition != want || r.result["app"].Status != domain.TaskBudgetExhausted || len(calls.work) != 0 {
				t.Fatalf("unexpected check: %s, %s, %d grants", r.parts["app"].Status, r.docs["app"].Condition, len(calls.work))
			}
			if !a.deadline.Equal(end) {
				t.Fatal("changed the shared attempt deadline")
			}
			if mode == "review" {
				if a.stopped() != "" {
					t.Fatal("QA stopped later work")
				}
				r.run(stageTask("summary"))
				if !slices.ContainsFunc(calls.work, func(w nodeproto.AgentWork) bool { return w.Role == "editor" }) {
					t.Fatal("editor did not receive a turn")
				}
			}
		})
	}
}

// The timer belongs to the waiting request. Previous accepted screenshots,
// checks and command references must survive it.
func TestWaitingForQAAdmissionKeepsEarlierChecks(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		for _, id := range c.share() {
			show(c, id)
		}
		return c.finish("done", "", "")
	})
	accepted := r.peer()
	original := r.job.TakeWork
	var waits int
	end := time.Now().Add(90 * time.Minute)
	r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
		until, ok := ctx.Deadline()
		if !ok || !until.Equal(end.Add(-time.Hour)) {
			t.Errorf("unexpected deadline %v", until)
		}
		waits++
		if waits == 2 {
			return nil, context.DeadlineExceeded
		}
		return original(ctx, w)
	}
	r.given("checklist", "done", "", "", map[string][]object{"items": items(24)})
	a := r.h.attempt(r.job)
	a.initial = &assessment{}
	a.deadline = end
	r.run(stageTask("app"))
	doc, part := r.docs["app"], r.parts["app"]
	if waits != 2 || len(accepted.work) != 1 || len(doc.Conversations) != 1 || len(doc.Commands) != 10 || a.stopped() != "" {
		t.Fatalf("%d requests, %d accepted, %d conversations, %d commands, %s", waits, len(accepted.work), len(doc.Conversations), len(doc.Commands), a.stopped())
	}
	if part.Status != guide.StatusPartial || len(part.Lists["checks"]) != 10 || !strings.Contains(part.Reason, "배정") {
		t.Fatalf("lost partial record: %s %s", part.Status, part.Reason)
	}
	for _, check := range part.Lists["checks"] {
		if check["result"] != "pass" || len(guide.Entry(check).Strs("evidence")) != 1 {
			t.Fatal("lost accepted evidence", check)
		}
	}
}

func TestQARequestsMoveWholeBatchesOnce(t *testing.T) {
	groups := []guide.Share{
		{"checklist.items": {{"id": "a"}, {"id": "b"}}},
		{"checklist.items": {{"id": "c"}}},
		{"checklist.items": {{"id": "d"}, {"id": "e"}}},
		{"checklist.items": {{"id": "f"}}},
	}
	old := inputHash(groups)
	h := assessment{requests: []trialRequest{
		{Stage: "app", Item: "outside"}, {Stage: "test", Item: "c"}, {Stage: "app", Item: "e"},
		{Stage: "app", Item: "d"}, {Stage: "app", Item: "f"}, {Stage: "app"},
	}}
	for stage, want := range map[string][]int{"app": {2, 3, 0, 1}, "test": {1, 0, 2, 3}, "load": {0, 1, 2, 3}} {
		got, _ := h.requestedFirst(stage, groups)
		if len(got) != len(want) || inputHash(groups) != old {
			t.Fatal("lost or changed a batch")
		}
		for i, prev := range want {
			if inputHash(got[i]) != inputHash(groups[prev]) {
				t.Errorf("%s: batch %d changed", stage, i)
			}
		}
	}
}

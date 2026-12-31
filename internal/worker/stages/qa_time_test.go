package stages

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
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

// TC-1812: the coordinator gives each applicable check a turn and lets
// judgment use that time when there is nothing to run.
func TestReviewReserveTracksApplicableChecks(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		checklist, promise, blocked, load bool
		code, conformance, initial        int
	}{
		{"all", true, true, false, true, 135, 120, 90},
		{"no documents", true, false, false, true, 120, 120, 90},
		{"no service", true, true, true, true, 105, 90, 60},
		{"only load", false, true, false, true, 105, 90, 60},
		{"nothing executable", false, true, false, false, 60, 45, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, nil)
			r.peer()
			r.given("environment", "done", "", "", map[string][]object{
				"components":    {{"id": "api", "kind": "api_server"}},
				"applicability": {{"stage": "load", "applies": tc.load}},
			})
			if tc.checklist {
				r.given("checklist", "done", "", "", map[string][]object{"items": items(2)})
			}
			if tc.promise {
				r.given("documents", "done", "", "", map[string][]object{"promises": {{"id": "p", "kind": "feature", "text": "주문 등록"}}})
			}
			if tc.blocked {
				r.given("build", "not_done", "기동 실패", "빌드 확인", nil)
			}
			a := r.h.attempt(r.job)
			for _, total := range []time.Duration{DefaultAttempt, DefaultAttempt / 2} {
				a.limits.Attempt = total
				for _, slot := range []struct {
					task    analysis.TaskSpec
					stage   string
					minutes int
					reason  string
				}{
					{stageTask("code_review"), "code_review", tc.code, ReasonReviewWindow},
					{stageTask("conformance"), "conformance", tc.conformance, ReasonReviewWindow},
					{preliminary(), "recheck", tc.initial, ReasonReviewWindow},
					{stageTask("recheck"), "recheck", 15, ""},
				} {
					a.currentTask = slot.task.Key
					until, reason := a.conversationWindow(a.guide.Stage(slot.stage))
					want := time.Duration(slot.minutes) * time.Minute / (DefaultAttempt / total)
					if got := a.deadline.Sub(until); got != want || reason != slot.reason {
						t.Errorf("%s reserved %s (%s), want %s (%s)", a.currentTask, got, reason, want, slot.reason)
					}
				}
			}
		})
	}
}

func TestReviewTimeReturnsWhenExecutionIsUnavailable(t *testing.T) {
	for _, unavailable := range []string{"permission", "workspace"} {
		t.Run(unavailable, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, nil)
			r.peer()
			r.job.AllowRepositoryCode = unavailable != "permission"
			r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
			r.given("documents", "done", "", "", map[string][]object{"promises": {{"id": "p", "kind": "feature", "text": "주문 등록"}}})
			a := r.h.attempt(r.job)
			if unavailable == "workspace" {
				a.site = &site{code: ReasonWorkspace}
			}
			prior := a.site
			until, _ := a.conversationWindow(a.guide.Stage("code_review"))
			if a.deadline.Sub(until) != time.Hour {
				t.Fatal("keep time only for document review, initial judgment and editing")
			}
			a.currentTask = preliminary().Key
			if a.deadline.Sub(a.judgmentDeadline()) != 15*time.Minute || a.site != prior {
				t.Fatal("unavailable checks took time or created a working copy")
			}
		})
	}
}

func TestLateReviewLeavesTheChecksAndEditorAvailable(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		return c.finish("not_done", "추가 자료 필요", "자료 확인")
	})
	assigned := r.peer()
	r.given("checklist", "done", "", "", map[string][]object{"items": items(1)})
	r.given("documents", "done", "", "", map[string][]object{"promises": {{"id": "term", "kind": "feature", "location": "README.md:1", "text": "주문 등록 후 수량 표시"}}})
	r.given("structure", "done", "", "", map[string][]object{"problems": {problem("pending", "error", "high", object{"locations": []string{"app/main.py:4"}})}})
	a := r.h.attempt(r.job)
	end := time.Now().Add(83 * time.Minute)
	a.deadline = end
	r.run(stageTask("code_review"))
	r.run(stageTask("conformance"))
	r.run(preliminary())
	for _, id := range []string{"code_review", "conformance", "judgment"} {
		if r.docs[id].Condition != ReasonReviewWindow || r.parts[id].Status != guide.StatusNotDone || len(r.docs[id].Conversations) > 0 {
			t.Fatalf("%s did not show its missing review: %+v", id, r.parts[id])
		}
	}
	if len(assigned.work) > 0 {
		t.Fatalf("late assignments: %+v", assigned.work)
	}
	r.run(stageTask("test"))
	r.run(stageTask("recheck"))
	r.run(stageTask("summary"))
	if a.stopped() != "" || !a.deadline.Equal(end) {
		t.Fatal("review deadline stopped the attempt")
	}
	v := r.parts["recheck"].Lists["verdicts"]
	if len(v) != 1 || v[0]["problem_id"] != "pending" || v[0]["verdict"] != guide.VerdictUnconfirmed {
		t.Fatalf("pending evidence not preserved: %+v", v)
	}
	for _, role := range []string{"functional", "editor"} {
		if !slices.ContainsFunc(assigned.work, func(w nodeproto.AgentWork) bool { return w.Role == role }) {
			t.Errorf("missing %s after the review cutoff", role)
		}
	}
}

// A wait that expires after an accepted review leaves its evidence in
// place. The partner can still finish the entire assignment.
func TestWaitingForReviewKeepsAcknowledgedEvidence(t *testing.T) {
	r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 4})
		review(c, c.share()[0], "errors", "clear", nil)
		return c.finish("done", "", "")
	})
	orderProject(r)
	assigned := r.peer()
	take := r.job.TakeWork
	end := time.Now().Add(3 * time.Hour)
	var traced atomic.Int32
	r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
		if until, ok := ctx.Deadline(); !ok || !until.Equal(end.Add(-2*time.Hour)) {
			t.Errorf("review wait ends at %v", until)
		}
		if w.Role == "trace" && traced.Add(1) > 1 {
			return nil, context.DeadlineExceeded
		}
		return take(ctx, w)
	}
	r.given("checklist", "done", "", "", map[string][]object{"items": items(6)})
	a := r.h.attempt(r.job)
	a.deadline = end
	r.run(stageTask("code_review"))
	doc, part := r.docs["code_review"], r.parts["code_review"]
	if len(doc.Reviews) != 7 || len(assigned.ended) != 7 || len(doc.Conversations) != 7 || len(part.Lists["checks"]) != 6 {
		t.Fatalf("reviews %d, receipts %d, conversations %d, checks %d", len(doc.Reviews), len(assigned.ended), len(doc.Conversations), len(part.Lists["checks"]))
	}
	if part.Status != guide.StatusPartial || a.stopped() != "" || !a.deadline.Equal(end) {
		t.Errorf("stage %s, attempt %q", part.Status, a.stopped())
	}
}

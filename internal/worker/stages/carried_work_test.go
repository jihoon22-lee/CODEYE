package stages

import (
	"encoding/hex"
	"maps"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
)

// TC-1951, TC-1920: keep the snapshot fixed and vary what the previous
// analysis left. Both the claim and where a fix may be shown are inputs.
func TestAgentWorkWithCarriedProblems(t *testing.T) {
	snapshot := packtest.NewFixture(t, "", linked(nil), domain.Scope{}).Job.Snapshot
	run := func(title string, scope guide.FixScope, file string) string {
		t.Helper()
		p := leftover("order-not-saved", "error", "high", standsAt("app/orders.py:4"), standsAt("app/orders.py:4"))
		p.Entry["title"] = title
		saved := savedList(nil)
		saved.Earlier = &checklist.Earlier{RunID: "run_last", FinishedAt: "2026-12-22T03:00:00Z", Problems: []checklist.Problem{p}}
		r := savedRig(t, saved, analyse)
		r.job.Snapshot = snapshot
		var changes map[string]bool
		switch scope {
		case guide.FixAnywhere:
			r.job.Checklist.Compared = false
		case guide.FixInChanges:
			r.job.Checklist.Changes = []checklist.FileChange{
				{Path: file, Kind: checklist.FileChanged},
				{Path: "old.py", Kind: checklist.FileRemoved},
			}
			changes = map[string]bool{file: true}
		}
		calls := r.peer()
		r.run(stageTask("environment"))
		if len(calls.work) != 1 || r.result["environment"].Status != domain.TaskSucceeded {
			t.Fatalf("no accepted assignment: %d %s", len(calls.work), r.result["environment"].Reason)
		}
		prior := r.h.attempt(r.job).before.Earlier
		if len(prior.Problems) != 1 || prior.Problems[0].Entry.Str("title") != title || prior.Problems[0].Verdict.Str("verdict") != guide.VerdictReproduced {
			t.Fatal("lost the earlier claim or verdict")
		}
		if prior.Problems[0].Fix != scope || !maps.Equal(prior.ChangedFiles, changes) {
			t.Fatalf("wrong scope: %v, %v", prior.Problems[0].Fix, prior.ChangedFiles)
		}
		v := calls.work[0].InputSHA256
		if _, err := hex.DecodeString(v); err != nil || len(v) != 64 || v != strings.ToLower(v) {
			t.Fatalf("invalid input digest for scope %v: %q", scope, v)
		}
		return v
	}
	const title = "저장되지 않은 주문"
	same := run(title, guide.FixNowhere, "")
	if same != run(title, guide.FixNowhere, "") {
		t.Error("equal inputs have different digests")
	}
	seen := map[string]bool{same: true}
	for _, v := range []string{run("다른 주문", guide.FixNowhere, ""), run(title, guide.FixAnywhere, ""), run(title, guide.FixInChanges, "app/orders.py"), run(title, guide.FixInChanges, "app/store.py")} {
		if seen[v] {
			t.Error("carried inputs ignored")
		}
		seen[v] = true
	}
}

// A bad input must not reach the controller as an empty digest.
func TestAgentWorkRejectsUnencodableInputBeforeAdmission(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	calls := r.peer()
	a := r.h.attempt(r.job)
	a.before.Earlier.Problems = []guide.Carried{{Entry: guide.Entry{"not-data": func() {}}}}
	r.run(stageTask("environment"))
	result := r.result["environment"]
	if len(calls.work) != 0 || len(r.model.chats) != 0 || result.Status != domain.TaskFailed || result.Reason != ReasonWorkQueue {
		t.Fatalf("invalid work was admitted: %d work, %d chats, status %s, reason %s", len(calls.work), len(r.model.chats), result.Status, result.Reason)
	}
}

package postgres

import (
	"errors"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-695 (store): ConfirmRecovery writes the confirmation row in the
// transaction that releases the attempt, with the node, worker and lease
// epoch that ran it; a heartbeat of that node is offered it with those
// fencing values; closing it from codeye cleanup records the answer.
func TestConfirmRecoveryRecordsWhatTheNodeMustLearn(t *testing.T) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	b := e.enroll("b", e.root.ID)
	r, o := e.expiredOnNode(a, "r1")
	if _, err := e.s.OperatorRecoveryOf(e.ctx, o.AttemptID); !errors.Is(err, ErrNoOperatorRecovery) {
		t.Fatalf("a row before the confirmation: %v", err)
	}
	if _, err := e.s.ConfirmRecovery(e.ctx, UserPrincipal(e.user), r.ID); err != nil {
		t.Fatal(err)
	}
	rec, err := e.s.OperatorRecoveryOf(e.ctx, o.AttemptID)
	if err != nil || rec.NodeID != a.id || rec.WorkerID != o.WorkerID || rec.LeaseEpoch != o.Epoch || rec.NodeState != nodeproto.RecoveryPending || rec.RunID != r.ID {
		t.Fatalf("%+v %v", rec, err)
	}
	hb2 := func(n testNode) nodeproto.NodeHeartbeatRequest { return hb(n.workers, "idle", capable(e.root.ID)) }
	hb := func(n testNode) nodeproto.NodeHeartbeatResponse {
		out, err := e.s.NodeHeartbeat(e.ctx, n.id, hb2(n))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := hb(a).OperatorRecoveries; len(got) != 1 || got[0].NodeID != a.id || got[0].WorkerID != o.WorkerID || got[0].LeaseEpoch != o.Epoch {
		t.Fatalf("offer %+v", got)
	}
	if got := hb(b).OperatorRecoveries; len(got) != 0 {
		t.Fatalf("offered to another node: %+v", got)
	}
	if err := e.s.RecordRecoveryClosedByCleanup(e.ctx, o.AttemptID, nodeproto.VerifiedOperatorAsserted); err != nil {
		t.Fatal(err)
	}
	rec, _ = e.s.OperatorRecoveryOf(e.ctx, o.AttemptID)
	if rec.NodeState != nodeproto.RecoveryAcknowledged || rec.Verification == nil || *rec.Verification != nodeproto.VerifiedOperatorAsserted {
		t.Fatalf("%+v", rec)
	}
	if got := hb(a).OperatorRecoveries; len(got) != 0 {
		t.Fatalf("offered after cleanup closed it: %+v", got)
	}
	if err := e.s.RecordRecoveryClosedByCleanup(e.ctx, domain.NewID(), nodeproto.VerifiedOperatorAsserted); !errors.Is(err, ErrNoOperatorRecovery) {
		t.Fatalf("an attempt nobody confirmed: %v", err)
	}
	// An answer the controller cannot use is refused whole.
	if validRecoveryResult(nodeproto.OperatorRecoveryResult{AttemptID: o.AttemptID, State: nodeproto.RecoveryProcessesAlive}) {
		t.Fatal("processes alive without a count was accepted")
	}
}

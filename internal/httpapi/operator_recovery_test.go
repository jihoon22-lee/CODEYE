package httpapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// recoveredRun runs a run to recovery_required on node n (worker, epoch 1)
// and has its owner confirm the recovery. It answers the run, the attempt
// and the heartbeat path of the node.
func (e *env) recoveredRun(f nodeFixture, n nodeproto.EnrollResponse, worker string) (run, attempt string) {
	e.t.Helper()
	ctx := context.Background()
	run = e.createRun(f.user, f.projectID)
	a := e.claimHTTP(f, n, worker, 1)
	if a.runID != run {
		e.t.Fatalf("claimed %s want %s", a.runID, run)
	}
	if _, err := e.pool.Exec(ctx, "UPDATE attempts SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1", a.id); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.store.ExpireAttempt(ctx, a.id); err != nil {
		e.t.Fatal(err)
	}
	e.do("POST", "/api/v1/runs/"+run+"/recover", map[string]bool{"cleanup_confirmed": true}, f.user.o()).want(e.t, 202, "")
	return run, a.id
}

func (e *env) nodeHeartbeat(n nodeproto.EnrollResponse, worker string, results ...nodeproto.OperatorRecoveryResult) nodeproto.NodeHeartbeatResponse {
	e.t.Helper()
	in := heartbeatBody([]string{worker}, []string{nodeproto.AnalysisCapability("deep-review")})
	in.OperatorRecoveryResults = results
	r := e.node("POST", "/api/v1/nodes/"+n.NodeID+"/heartbeat", in, nreq{secret: n.NodeSecret}).want(e.t, 200, "")
	var out nodeproto.NodeHeartbeatResponse
	if err := json.Unmarshal(r.raw, &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func recoveryOf(t *testing.T, r resp) map[string]any {
	t.Helper()
	list, _ := r.body["operator_recoveries"].([]any)
	if len(list) != 1 {
		t.Fatalf("operator_recoveries: %s", r.raw)
	}
	return list[0].(map[string]any)
}

// TC-695 (controller part): the confirmation reaches the node that ran the
// attempt, only that node, and is offered until the node answers; the answer
// is recorded for that node only; an acknowledged confirmation is not offered
// again; "processes alive" is offered again after a pause. A node that was
// away is offered it when it returns. The run view shows the node-side state
// to every reader of the run.
func TestOperatorRecoveryOfferAndAnswer(t *testing.T) {
	e := newEnv(t)
	f := e.nodeFixture()
	n := e.enrollNode(f.root.ID)
	other := e.enrollNode(f.root.ID)
	worker := domain.NewID()
	run, attempt := e.recoveredRun(f, n, worker)

	// The node was away: the offer is there at every heartbeat until answered
	// (twice, so a lost response changes nothing).
	for i := 0; i < 2; i++ {
		got := e.nodeHeartbeat(n, worker).OperatorRecoveries
		if len(got) != 1 || got[0].AttemptID != attempt || got[0].NodeID != n.NodeID || got[0].WorkerID != worker || got[0].LeaseEpoch != 1 {
			t.Fatalf("offer %d: %+v", i, got)
		}
	}
	// Another node is never offered it, and its answer for the attempt is
	// ignored.
	if got := e.nodeHeartbeat(other, domain.NewID()).OperatorRecoveries; len(got) != 0 {
		t.Fatalf("offered to another node: %+v", got)
	}
	e.nodeHeartbeat(other, domain.NewID(), nodeproto.OperatorRecoveryResult{AttemptID: attempt, State: nodeproto.RecoveryAcknowledged, Verification: nodeproto.VerifiedIdentityAndGroup})
	if got := recoveryOf(t, e.do("GET", "/api/v1/runs/"+run, nil, f.user.o()).want(t, 200, "")); got["node_state"] != "pending" {
		t.Fatalf("another node answered: %v", got)
	}
	// Answers the controller cannot accept are refused whole.
	bad := heartbeatBody([]string{worker}, []string{nodeproto.AnalysisCapability("deep-review")})
	bad.OperatorRecoveryResults = []nodeproto.OperatorRecoveryResult{{AttemptID: attempt, State: "done"}}
	e.node("POST", "/api/v1/nodes/"+n.NodeID+"/heartbeat", bad, nreq{secret: n.NodeSecret}).want(t, 422, "VALIDATION_FAILED")

	// Processes still alive: recorded, not offered again at once, offered again
	// after the pause.
	e.nodeHeartbeat(n, worker, nodeproto.OperatorRecoveryResult{AttemptID: attempt, State: nodeproto.RecoveryProcessesAlive, ProcessesAlive: 2})
	got := recoveryOf(t, e.do("GET", "/api/v1/runs/"+run, nil, f.user.o()).want(t, 200, ""))
	if got["node_state"] != "recovery_processes_alive" || got["processes_alive"] != float64(2) {
		t.Fatalf("view %v", got)
	}
	if offers := e.nodeHeartbeat(n, worker).OperatorRecoveries; len(offers) != 0 {
		t.Fatalf("offered again at once: %+v", offers)
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE attempt_operator_recoveries SET answered_at=clock_timestamp()-interval '2 minutes' WHERE attempt_id=$1", attempt); err != nil {
		t.Fatal(err)
	}
	if offers := e.nodeHeartbeat(n, worker).OperatorRecoveries; len(offers) != 1 {
		t.Fatalf("not offered again after the pause: %+v", offers)
	}

	// Acknowledged: recorded once and never offered again; a late duplicate or
	// a contrary answer changes nothing.
	ack := nodeproto.OperatorRecoveryResult{AttemptID: attempt, State: nodeproto.RecoveryAcknowledged, Verification: nodeproto.VerifiedIdentityAndGroup}
	if offers := e.nodeHeartbeat(n, worker, ack).OperatorRecoveries; len(offers) != 0 {
		t.Fatalf("offered after the answer: %+v", offers)
	}
	e.nodeHeartbeat(n, worker, ack)
	e.nodeHeartbeat(n, worker, nodeproto.OperatorRecoveryResult{AttemptID: attempt, State: nodeproto.RecoveryProcessesAlive, ProcessesAlive: 1})
	got = recoveryOf(t, e.do("GET", "/api/v1/runs/"+run, nil, f.user.o()).want(t, 200, ""))
	if got["node_state"] != "acknowledged" || got["verification"] != nodeproto.VerifiedIdentityAndGroup || got["attempt_id"] != attempt || got["answered_at"] == nil {
		t.Fatalf("view %v", got)
	}
	// The attempt's own cleanup state stays what the operator's confirmation
	// made it; the node's answer does not change it.
	var state, cleanup string
	if err := e.pool.QueryRow(context.Background(), "SELECT status,cleanup_state FROM attempts WHERE id=$1", attempt).Scan(&state, &cleanup); err != nil || state != "released" || cleanup != "confirmed" {
		t.Fatalf("attempt %s %s %v", state, cleanup, err)
	}

	// An older agent reads the response with the field present and ignores it.
	var legacy struct {
		Commands       []nodeproto.Command       `json:"commands"`
		CleanupResults []nodeproto.CleanupResult `json:"cleanup_results"`
	}
	b, _ := json.Marshal(nodeproto.NodeHeartbeatResponse{OperatorRecoveries: []nodeproto.OperatorRecovery{{AttemptID: attempt}}})
	if err := json.Unmarshal(b, &legacy); err != nil {
		t.Fatal(err)
	}
}

// TC-698: who sees what. The node, worker and lease epoch of the
// confirmation name infrastructure: a project member gets the structured
// node-side state, the code and the times only; an administrator also gets
// node_id, node_name and lease_epoch (as the operator CLI and the admin
// retention overview do). The run view shows a member no node identity
// anywhere else, so the field adds no second rule.
func TestOperatorRecoveryViewHidesTheNodeFromMembers(t *testing.T) {
	e := newEnv(t)
	f := e.nodeFixture()
	n := e.enrollNode(f.root.ID)
	worker := domain.NewID()
	run, attempt := e.recoveredRun(f, n, worker)
	adminID := e.account("ops-admin", "", true)
	if _, err := e.store.AddMemberByUsername(context.Background(), f.user.id, f.projectID, "ops-admin", domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	admin := e.login(adminID)
	e.nodeHeartbeat(n, worker, nodeproto.OperatorRecoveryResult{AttemptID: attempt, State: nodeproto.RecoveryUnverifiable, Code: "process_identity_unsupported"})

	for name, u := range map[string]user{"owner": f.user, "admin": admin} {
		got := recoveryOf(t, e.do("GET", "/api/v1/runs/"+run, nil, u.o()).want(t, 200, ""))
		if got["attempt_id"] != attempt || got["node_state"] != "unverifiable" || got["node_code"] != "process_identity_unsupported" || got["confirmed_at"] == nil {
			t.Fatalf("%s sees %v", name, got)
		}
		_, hasID := got["node_id"]
		_, hasName := got["node_name"]
		_, hasEpoch := got["lease_epoch"]
		if name == "owner" && (hasID || hasName || hasEpoch) {
			t.Fatalf("a project member sees the node: %v", got)
		}
		if name == "admin" && (got["node_id"] != n.NodeID || got["lease_epoch"] != float64(1) || got["node_name"] != "pc-a") {
			t.Fatalf("an administrator does not see the node: %v", got)
		}
	}
	// The retention overview is for administrators only.
	e.do("GET", "/api/v1/admin/retention", nil, f.user.o()).want(t, 403, "FORBIDDEN")
	ov := e.do("GET", "/api/v1/admin/retention", nil, admin.o()).want(t, 200, "")
	if ov.body["operator_recoveries_open"] != float64(1) {
		t.Fatalf("overview %s", ov.raw)
	}
	listed := ov.body["operator_recoveries"].([]any)[0].(map[string]any)
	if listed["node_id"] != n.NodeID || listed["node_state"] != "unverifiable" {
		t.Fatalf("overview %v", listed)
	}
}

// TC-695 (controller): the sweep report an agent sends after a confirmation
// (attempt counts and the released directories by reason) is accepted by the
// real controller; its detail keys are limited to 40 characters.
func TestNodeSweepReportWithOperatorRecoveryDetailIsAccepted(t *testing.T) {
	e := newEnv(t)
	n := e.enrollNode()
	now := time.Now().UTC()
	rep := nodeproto.RetentionSweepReport{Mode: "report", OlderThanSeconds: 86400, StartedAt: now, FinishedAt: now, Outcome: "succeeded",
		Detail: map[string]int64{"attempts_awaiting_operator": 1, "attempts_operator_confirmed": 2, "workspace_operator_confirmed": 1,
			"snapshot_operator_confirmed": 1, "retired_agent_operator_confirmed": 1, "workspace_kept_awaiting_operator": 1}}
	e.node("POST", "/api/v1/nodes/"+n.NodeID+"/retention-sweeps", rep, nreq{secret: n.NodeSecret}).want(t, 202, "")
}

// TC-699 (deletion): a project whose attempts have an operator confirmation
// can be deleted; the confirmation rows go with the project.
func TestOperatorRecoveryRowsGoWithTheProject(t *testing.T) {
	e := newEnv(t)
	f := e.nodeFixture()
	n := e.enrollNode(f.root.ID)
	_, attempt := e.recoveredRun(f, n, domain.NewID())
	e.do("DELETE", "/api/v1/projects/"+f.projectID, nil, f.user.o()).want(t, 202, "")
	if got := e.driveDeletion(t, f.user, f.projectID); got.body["state"] != "completed" {
		t.Fatalf("deletion %s", got.raw)
	}
	var left int
	if err := e.pool.QueryRow(context.Background(), "SELECT count(*) FROM attempt_operator_recoveries WHERE attempt_id=$1", attempt).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows left %d %v", left, err)
	}
}

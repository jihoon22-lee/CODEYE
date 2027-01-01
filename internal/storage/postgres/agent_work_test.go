package postgres

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

type activeReview struct {
	*nodeEnv
	n    testNode
	o    Ownership
	task string
	run  string
}

func (e *nodeEnv) reviewLimits(seats, connections int) {
	e.t.Helper()
	on := true
	if _, err := e.s.ConfigureScheduler(e.ctx, nil, nil, &seats, &connections, &on); err != nil {
		e.t.Fatal(err)
	}
}

func (e *nodeEnv) reviewNode() testNode {
	n := e.enroll("review", e.root.ID)
	g, err := guide.Default()
	if err != nil {
		e.t.Fatal(err)
	}
	in := hb(n.workers, "idle", append(capable(e.root.ID), nodeproto.AgentCapability(domain.NewAnalysisRevision(g.ReviewSHA256))))
	in.Capacity.CPUCores = 32
	in.Capacity.MemoryAvailableBytes = 64 << 30
	e.beat(n, in)
	return n
}

func (e *nodeEnv) beginReview(n testNode, slot int) activeReview {
	e.t.Helper()
	c := e.claimOK(n, n.workers[slot], domain.NewID())
	o := owner(n, c)
	if c.Job.Revision == nil || c.Job.Revision.WorkflowVersion != domain.PeerWorkflow {
		e.t.Fatal("revision not pinned")
	}
	manifest := domain.Digest([]byte(o.AttemptID))
	mid := e.artifact(n, o, "source_manifest", manifest)
	e.mustEvent(n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: mid})
	st := "documents"
	task := e.mustEvent(n, o, nodeproto.EventTaskCreated, nodeproto.TaskCreatedPayload{Key: "stage.documents", Required: true, Stage: &st})
	e.mustEvent(n, o, nodeproto.EventRunAdvance, nodeproto.RunAdvancePayload{Status: "running"})
	e.mustEvent(n, o, nodeproto.EventTaskStatus, nodeproto.TaskStatusPayload{TaskID: *task.TaskID, ExpectedVersion: 1, Status: "running"})
	return activeReview{e, n, o, *task.TaskID, c.Lease.RunID}
}

func (r activeReview) work(key string) nodeproto.AgentWorkPayload {
	return nodeproto.AgentWorkPayload{Operation: nodeproto.AcquireWork, TaskID: r.task, AgentWork: nodeproto.AgentWork{
		ID: domain.NewID(), Key: key, Role: "documents", ScopeSHA256: domain.Digest([]byte("scope")), InputSHA256: domain.Digest([]byte(key)), Resource: "read", ConnectionSHA256: domain.Digest([]byte("model")), Predecessors: []string{},
	}}
}

func (r activeReview) send(p nodeproto.AgentWorkPayload) (*nodeproto.WorkReceipt, error) {
	a, err := r.event(r.n, r.o, nodeproto.EventAgentWork, p)
	return a.Work, err
}

func (r activeReview) want(p nodeproto.AgentWorkPayload, state, why string) {
	r.t.Helper()
	a, err := r.send(p)
	if err != nil || a == nil || a.ID != p.ID || a.Epoch != r.o.Epoch || a.State != state || a.Reason != why {
		r.t.Fatalf("%s %s = %+v %v, want %s %s", p.Key, p.Operation, a, err, state, why)
	}
}

func finishWork(p nodeproto.AgentWorkPayload) nodeproto.AgentWorkPayload {
	p.Operation = nodeproto.FinishWork
	p.Outcome = nodeproto.WorkSucceeded
	p.ResultSHA256 = domain.Digest([]byte(p.ID))
	return p
}

func TestAgentQueueSharesSeatAcrossRuns(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 0)
	e.enqueue("one", fullRun)
	e.enqueue("two", fullRun)
	old := e.enroll("earlier", e.root.ID)
	e.idle(old)
	e.noClaim(old, old.workers[0], "no-guide")
	n := e.reviewNode()
	a := e.beginReview(n, 0)
	b := e.beginReview(n, 1) // same project, default project limit of one
	x, y, z := a.work("first"), a.work("again"), b.work("other")
	a.want(x, "running", "")
	a.want(x, "running", "")
	a.want(y, "queued", "agent_capacity")
	b.want(z, "queued", "agent_capacity")
	q, err := e.s.AgentQueueStatus(e.ctx)
	if err != nil || q.Active != 1 || q.Queued != 2 || len(q.Nodes) != 1 || q.Nodes[0].Roles["documents"] != 1 || q.Nodes[0].Waiting["agent_capacity"] != 2 {
		t.Fatalf("queue %+v %v", q, err)
	}
	v, err := e.s.GetRunView(e.ctx, e.user, b.run)
	if err != nil || v.AnalysisRevision == nil || v.Agents == nil || v.Agents.Active != 0 || v.Agents.Queued != 1 || v.Agents.Waiting["agent_capacity"] != 1 {
		t.Fatalf("run %+v %v", v.Agents, err)
	}
	a.want(finishWork(x), "succeeded", "")
	a.want(finishWork(x), "succeeded", "")
	a.want(y, "queued", "fair_share")
	b.want(z, "running", "")
	b.want(finishWork(z), "succeeded", "")
	a.want(y, "running", "")
	a.want(finishWork(y), "succeeded", "")
	if e.count("SELECT count(*) FROM agent_work WHERE state='succeeded'") != 3 || e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
		t.Fatal("duplicate result or seat leak")
	}
	changed := finishWork(x)
	changed.ResultSHA256 = domain.Digest([]byte("different"))
	_, err = a.send(changed)
	expect(t, err, domain.ErrConflict)
	_, err = a.send(a.work("first"))
	expect(t, err, domain.ErrConflict)
	if _, err = e.s.pool.Exec(e.ctx, "UPDATE runs SET analysis_revision=NULL WHERE id=$1", a.run); err == nil {
		t.Fatal("mutable revision")
	}
}

func TestAgentQueueResourceDependencies(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(4, 1)
	n := e.reviewNode()
	e.enqueue("one", fullRun)
	a := e.beginReview(n, 0)
	x, y, z := a.work("first"), a.work("second"), a.work("third")
	x.Resource = "build"
	a.want(x, "running", "")
	a.want(y, "queued", "model_capacity")
	z.ConnectionSHA256 = domain.Digest([]byte("alternate"))
	z.Predecessors = []string{x.Key}
	a.want(z, "queued", "dependency")
	q := a.work("tool")
	q.Role = "tool"
	q.Resource = "load"
	q.ConnectionSHA256 = ""
	a.want(q, "queued", "load_busy")
	independent := a.work("reader")
	independent.ConnectionSHA256 = z.ConnectionSHA256
	a.want(independent, "running", "")
	e.reviewLimits(1, 1)
	a.want(finishWork(x), "succeeded", "")
	a.want(y, "queued", "agent_capacity")
	a.want(finishWork(independent), "succeeded", "")
	a.want(y, "running", "")
	a.want(finishWork(y), "succeeded", "")
	a.want(z, "running", "")
	a.want(finishWork(z), "succeeded", "")
	a.want(q, "running", "")
	a.want(finishWork(q), "succeeded", "")
}

func TestAgentQueueReassignsUnansweredReview(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 1)
	n := e.reviewNode()
	e.enqueue("one", fullRun)
	a := e.beginReview(n, 0)
	first, retry := a.work("first"), a.work("retry")
	retry.InputSHA256 = first.InputSHA256
	retry.Predecessors = []string{first.Key}
	a.want(first, "running", "")
	a.want(retry, "queued", "dependency")

	failed := finishWork(first)
	failed.Outcome = nodeproto.WorkFailed
	a.want(failed, "failed", "")
	a.want(retry, "running", "")
	a.want(failed, "failed", "")
	a.want(finishWork(retry), "succeeded", "")
	a.want(finishWork(retry), "succeeded", "")
	if e.count("SELECT count(*) FROM agent_work WHERE state='failed'") != 1 ||
		e.count("SELECT count(*) FROM agent_work WHERE state='succeeded'") != 1 ||
		e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
		t.Fatal("expected one failure, one completed retry and no remaining reservation")
	}
}

func TestAgentQueueContendedCapacity(t *testing.T) {
	for _, limit := range []int{1, 4, 8, 16} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			e := newNodeEnv(t)
			e.reviewLimits(limit, 0)
			n := e.reviewNode()
			e.enqueue("one", fullRun)
			e.enqueue("two", fullRun)
			runs := []activeReview{e.beginReview(n, 0), e.beginReview(n, 1)}
			// Independent controllers contend on the same database.
			other := *e
			other.s = &Store{pool: e.s.pool}
			runs[1].nodeEnv = &other
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := range 24 {
				r := runs[i%len(runs)]
				p := r.work(fmt.Sprintf("read.%d", i))
				wg.Go(func() {
					<-start
					if _, err := r.send(p); err != nil {
						t.Error(err)
					}
				})
			}
			close(start)
			wg.Wait()
			if got := e.count("SELECT count(*) FROM agent_work WHERE state='running'"); got != limit {
				t.Fatalf("running %d, want %d", got, limit)
			}
			for _, r := range runs {
				if _, err := e.s.Cancel(e.ctx, e.user, r.run); err != nil {
					t.Fatal(err)
				}
				if _, err := r.send(r.work("late")); err == nil {
					t.Fatal("grant after cancel")
				}
				if _, err := e.s.CompleteAttempt(e.ctx, n.id, r.o, Completion{Outcome: nodeproto.OutcomeCancelled, Cleanup: "confirmed"}); err != nil {
					t.Fatal(err)
				}
			}
			if e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
				t.Fatal("reservation leak")
			}
		})
	}
}

func TestAgentQueueBackpressureLeavesRoomForHeartbeatAndCompletion(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 0)
	n := e.reviewNode()
	e.enqueue("one", fullRun)
	a := e.beginReview(n, 0)
	p := a.work("first")
	a.want(p, "running", "")
	e.s.pollSlot <- struct{}{}
	defer func() { <-e.s.pollSlot }()
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	_, err := e.s.agentWork(ctx, n.id, a.o, a.work("late"))
	expect(t, err, context.Canceled)
	if _, err := e.s.RenewAttempt(e.ctx, n.id, a.o); err != nil {
		t.Fatal(err)
	}
	a.want(finishWork(p), "succeeded", "")
	if e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
		t.Fatal("queued poll took a seat")
	}
}

func TestAgentWorkCleanupRequiresConfirmation(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 0)
	n := e.reviewNode()
	e.enqueue("active", fullRun)
	e.enqueue("waiting", fullRun)
	a, b := e.beginReview(n, 0), e.beginReview(n, 1)
	x, y := a.work("read"), b.work("read")
	a.want(x, "running", "")
	b.want(y, "queued", "agent_capacity")
	sqlExec(t, e.s, "UPDATE attempts SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1", a.o.AttemptID)
	_, err := a.send(finishWork(x))
	expect(t, err, domain.ErrStaleAttempt)
	if moved, err := e.s.SweepExpiredAttempts(e.ctx); err != nil || moved != 1 {
		t.Fatal(moved, err)
	}
	if e.count("SELECT count(*) FROM agent_work WHERE state='recovery_required' AND finished_at IS NULL") != 1 {
		t.Fatal("uncertain seat was released")
	}
	b.want(y, "queued", "agent_capacity")
	if _, err = e.s.ConfirmRecovery(e.ctx, UserPrincipal(e.user), a.run); err != nil {
		t.Fatal(err)
	}
	b.want(y, "running", "")
	b.want(finishWork(y), "succeeded", "")
	_, err = a.send(finishWork(x))
	expect(t, err, domain.ErrStaleAttempt)
	if e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
		t.Fatal("confirmed seat retained")
	}
}

func TestAgentRecoveryRetainsOnlyTheUncertainSeat(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(1, 1)
	n := e.reviewNode()
	e.enqueue("active", fullRun)
	e.enqueue("other", fullRun)
	a, b := e.beginReview(n, 0), e.beginReview(n, 1)
	x, y := a.work("reading"), b.work("other")
	a.want(x, nodeproto.WorkRunning, "")
	var peers []nodeproto.AgentWorkPayload
	for i := range 7 {
		p := a.work(fmt.Sprintf("waiting.%d", i))
		a.want(p, nodeproto.WorkQueued, "agent_capacity")
		peers = append(peers, p)
	}
	x.Operation, x.Outcome = nodeproto.FinishWork, nodeproto.WorkRecovery
	a.want(x, nodeproto.WorkRecovery, "")
	a.want(x, nodeproto.WorkRecovery, "")
	for _, p := range peers {
		p.Operation, p.Outcome = nodeproto.FinishWork, nodeproto.WorkCancelled
		a.want(p, nodeproto.WorkCancelled, "")
	}
	reason := nodeproto.WorkRecovery
	run, err := e.s.CompleteAttempt(e.ctx, n.id, a.o, Completion{
		Outcome: nodeproto.OutcomeFailed, Cleanup: nodeproto.CleanupUncertain, Reason: &reason,
	})
	if err != nil || run.Status != domain.RunRecoveryRequired {
		t.Fatalf("recovery: %s %v", run.Status, err)
	}
	if e.count("SELECT count(*) FROM agent_work WHERE state='cancelled' AND finished_at IS NOT NULL") != len(peers) ||
		e.count("SELECT count(*) FROM agent_work WHERE state='recovery_required' AND finished_at IS NULL") != 1 {
		t.Fatal("unexpected reservations before cleanup confirmation")
	}
	b.want(y, nodeproto.WorkQueued, "agent_capacity")
	if _, err := e.s.ConfirmRecovery(e.ctx, UserPrincipal(e.user), a.run); err != nil {
		t.Fatal(err)
	}
	b.want(y, nodeproto.WorkRunning, "")
	b.want(finishWork(y), nodeproto.WorkSucceeded, "")
	if e.count("SELECT count(*) FROM agent_work WHERE finished_at IS NULL") != 0 {
		t.Fatal("reservations remained after cleanup confirmation")
	}
}

func TestAgentWorkBlockedRegistrationAndConcurrentAcknowledgement(t *testing.T) {
	e := newNodeEnv(t)
	e.reviewLimits(0, 0)
	n := e.reviewNode()
	e.enqueue("paused", fullRun)
	a := e.beginReview(n, 0)
	x := a.work("first")
	a.want(x, "queued", "paused")
	invalid := a.work("next")
	invalid.Predecessors = []string{"first", "first"}
	_, err := a.send(invalid)
	expect(t, err, domain.ErrInvalid)
	invalid.Predecessors = []string{"missing"}
	_, err = a.send(invalid)
	expect(t, err, domain.ErrConflict)
	if e.count("SELECT count(*) FROM agent_work") != 1 {
		t.Fatal("invalid dependency queued")
	}
	e.reviewLimits(1, 0)
	a.want(x, "running", "")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, err := a.send(finishWork(x))
			if err != nil || got.State != "succeeded" {
				t.Errorf("result replay %v %v", got, err)
			}
		})
	}
	wg.Wait()
	if e.count("SELECT count(*) FROM events WHERE type='agent.work' AND payload->>'status'='succeeded'") != 1 {
		t.Fatal("duplicate adoption")
	}
}

func TestAgentQueueWorkflowPinnedAndReversible(t *testing.T) {
	e := newNodeEnv(t)
	before := e.enqueue("old", fullRun)
	e.reviewLimits(2, 0)
	next := e.enqueue("new", fullRun)
	off := false
	if _, err := e.s.ConfigureScheduler(e.ctx, nil, nil, nil, nil, &off); err != nil {
		t.Fatal(err)
	}
	replay := e.enqueue("new", fullRun)
	if replay.ID != next.ID {
		t.Fatal("retry changed analysis")
	}
	after := e.enqueue("after", fullRun)
	if e.count("SELECT count(*) FROM runs WHERE analysis_revision IS NOT NULL AND id=$1", next.ID) != 1 || e.count("SELECT count(*) FROM runs WHERE analysis_revision IS NULL AND id IN ($1,$2)", before.ID, after.ID) != 2 {
		t.Fatal("workflow changed across toggle")
	}
	n := e.enroll("old", e.root.ID)
	e.idle(n)
	if got := e.waiting(next.ID); got != nodeproto.WaitingNoCapableNode {
		t.Fatalf("older worker advertised as compatible: %q", got)
	}
	c := e.claimOK(n, n.workers[0], "old")
	if c.Job.Revision != nil || c.Lease.RunID != before.ID {
		t.Fatal("legacy job changed")
	}
}

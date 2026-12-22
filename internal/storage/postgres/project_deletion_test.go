package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// Background project deletion over real PostgreSQL (docs/API.md#프로젝트-관리,
// decision A98, TC-361 and TC-500..TC-504). Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.

// fileLog is a FileRemover that records what it removed and fails the
// contents in fail.
type fileLog struct {
	mu      sync.Mutex
	removed map[string]int
	fail    map[string]bool
}

func newFileLog() *fileLog { return &fileLog{removed: map[string]int{}, fail: map[string]bool{}} }

func (f *fileLog) remove(sha string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail[sha] {
		return errors.New("permission denied")
	}
	f.removed[sha]++
	return nil
}

// purge advances deletions until none is left to do (or a unit waits
// without progress), and answers the deletion of p.
func (e *nodeEnv) purge(p string, files *fileLog) ProjectDeletion {
	e.t.Helper()
	for i := 0; i < 10000; i++ {
		u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove)
		if err != nil {
			e.t.Fatalf("advance: %v", err)
		}
		if !u.Worked || u.Waiting != "" {
			break
		}
	}
	d, err := e.s.ProjectDeletionOf(e.ctx, e.user, p, true)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

// TC-361, TC-500: only the owner deletes; the request hides the project at
// once, cancels its queued runs and asks working ones to cancel, and the
// deletion waits for confirmed cleanup; then every row of the project goes in
// bounded units, only the contents no other project references are removed,
// the audit log is kept and gains project.deleted; another project is
// untouched.
func TestProjectDeletionRemovesEverything(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	f := reportFinding("f1", "a.go", 5)
	run := e.runWithReport(p, "r1", deepReview, "3", func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"a.go"}, f) })
	verify := func(body []byte, _ string) error {
		var r report.Report
		if json.Unmarshal(body, &r) != nil || len(r.Findings) == 0 {
			return domain.ErrInvalid
		}
		return nil
	}
	if _, _, err := e.s.SetFindingReview(e.ctx, e.user, p, ReviewRequest{Fingerprint: f.Fingerprint, Disposition: "false_positive", Reason: "사유", RunID: run, ReportRevision: 1,
		FindingID: "f1", Key: "k", Digest: domain.Digest([]byte("k")), Verify: verify}); err != nil {
		t.Fatal(err)
	}
	viewer, manager, stranger := e.member(domain.RoleViewer), e.member(domain.RoleManager), e.newUser()
	// A schedule whose occurrence made a run.
	sc := e.schedule("0 9 * * *", "UTC", "skip", "")
	due := ts("2030-01-02T09:00:00Z")
	e.setNext(sc.ID, due)
	e.materializeAt(due.Add(time.Second))
	scheduled := e.scheduledRun(sc.ID, due)
	// A run a node is working on, which holds a reservation and gets a
	// cancel command.
	e.idle(e.node)
	o, working := e.startRun(e.node, e.node.workers[0])
	// A run nothing has claimed.
	waiting := e.enqueue("waiting", deepReview).ID
	_ = scheduled
	shared := domain.Digest([]byte("shared stdout"))
	own := domain.Digest([]byte("own stdout"))
	e.artifact(e.node, o, "stdout", shared)
	e.artifact(e.node, o, "stdout", own)
	// Another project holds the shared content.
	other := e.secondProject("other")
	e.enqueueIn(other.ID, "o1")
	e.idle(e.node)
	o2, _ := e.startRun(e.node, e.node.workers[1])
	e.artifact(e.node, o2, "stdout", shared)
	// A checklist an analysis made and a person changed.
	sqlExec(t, e.s, `INSERT INTO project_checklists(project_id,revision,content,author_run_id,author_user_id,analysis_revision,user_revision,checked_run_id,checked_snapshot_id)
		SELECT $1,n,'{}',CASE n WHEN 1 THEN r.id END,CASE n WHEN 2 THEN r.actor_id END,1,n-1+(n-1),r.id,r.snapshot_id FROM runs r,generate_series(1,2) n WHERE r.id=$2`, p, run)
	// Pull-request comment and webhook delivery rows of the project.
	sqlExec(t, e.s, `INSERT INTO pull_request_comments(run_id,project_id,repository,number,head_sha,state) VALUES($1,$2,'github.com/acme/widget',7,$3,'pending')`, run, p, strings.Repeat("2", 40))
	sqlExec(t, e.s, `INSERT INTO pull_request_inline_comments(id,project_id,run_id,repository,number,fingerprint,ordinal,commit_sha,path,location_start,location_end,start_line,line,state,batch_id,review_id)
		VALUES($1,$2,$3,'github.com/acme/widget',7,$4,1,$5,'a.go',1,1,1,1,'posted',$6,5)`, domain.NewID(), p, run, "fp2:"+strings.Repeat("0", 64), strings.Repeat("2", 40), domain.NewID())
	sqlExec(t, e.s, `INSERT INTO github_webhook_deliveries(project_id,delivery_id,digest,event,actor_id,repository_id,repository,source_host,pull_number,head_sha,comment_id,commenter,commenter_id,request_id,status,run_id)
		VALUES($1,$2,$3,'pull_request',$4,1,'acme/widget','github.com',7,$5,0,'',0,'req_000000000000000000000000','enqueued',$6)`, p, domain.NewID(), strings.Repeat("a", 64), e.user, strings.Repeat("2", 40), run)

	for who, want := range map[string]error{viewer: domain.ErrForbidden, manager: domain.ErrForbidden, stranger: domain.ErrNotFound} {
		if _, _, err := e.s.RequestProjectDeletion(e.ctx, who, p); !errors.Is(err, want) {
			t.Fatalf("delete by %s: %v, want %v", who, err, want)
		}
	}
	auditBefore := e.count("SELECT count(*) FROM audit_events WHERE project_id=$1", p)
	runsBefore := e.count("SELECT count(*) FROM runs WHERE project_id=$1", p)
	d, created, err := e.s.RequestProjectDeletion(e.ctx, e.user, p)
	if err != nil || !created || d.State != DeletionRunning || d.Phase != DeletionPhaseCancelling || d.ProjectName != e.project.Name || d.RunsTotal != int64(runsBefore) {
		t.Fatalf("request %+v %v %v", d, created, err)
	}
	// Hidden at once: reads, lists, new runs and retries answer not found.
	if _, err := e.s.GetProjectSummary(e.ctx, e.user, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("read while deleting: %v", err)
	}
	if names := e.listNames(e.user, ProjectFilter{}); len(names) != 1 || names[0] != "other" {
		t.Fatalf("list while deleting %v", names)
	}
	if _, err := e.s.Enqueue(e.ctx, e.user, p, "late", json.RawMessage(deepReview)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("enqueue while deleting: %v", err)
	}
	// The queued run is cancelled; the working run is asked to.
	if s := e.runStatus(waiting); s != domain.RunCancelled {
		t.Fatalf("queued run %s", s)
	}
	if s := e.runStatus(working); s != domain.RunCancelRequested {
		t.Fatalf("working run %s", s)
	}
	// The same request again answers the same deletion; others get 404.
	if again, created, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil || created || again.ProjectID != p {
		t.Fatalf("again %+v %v %v", again, created, err)
	}
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, manager, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("again by a manager: %v", err)
	}
	// It waits while the node still works.
	files := newFileLog()
	if u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove); err != nil || u.Waiting != DeletionWaitRuns || u.Phase != DeletionPhaseCancelling {
		t.Fatalf("advance while running %+v %v", u, err)
	}
	e.idle(e.node) // the heartbeat delivers the cancel command
	if _, err := e.s.CompleteAttempt(e.ctx, e.node.id, o, Completion{Outcome: "cancelled", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	if e.count("SELECT count(*) FROM node_commands c JOIN attempts a ON a.id=c.attempt_id JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1", p) == 0 {
		t.Fatal("fixture: no node command to delete")
	}
	// The visible state while running (owner and an administrator; nobody else).
	if list, err := e.s.ProjectDeletions(e.ctx, e.user, false); err != nil || len(list) != 1 || list[0].State != DeletionRunning {
		t.Fatalf("owner list %+v %v", list, err)
	}
	if list, err := e.s.ProjectDeletions(e.ctx, viewer, false); err != nil || len(list) != 0 {
		t.Fatalf("viewer list %+v %v", list, err)
	}
	if _, err := e.s.ProjectDeletionOf(e.ctx, viewer, p, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("viewer read %v", err)
	}

	d = e.purge(p, files)
	if d.State != DeletionCompleted || d.Phase != DeletionPhaseDone || d.FinishedAt == nil || d.RowsDeleted == 0 {
		t.Fatalf("deletion %+v", d)
	}
	if files.removed[own] != 1 || files.removed[shared] != 0 || d.FilesRemoved < 1 || d.FilesKept < 1 || d.FilesFailed != 0 {
		t.Fatalf("files %v, deletion %+v", files.removed, d)
	}
	for table, q := range map[string]string{
		"projects":                  "SELECT count(*) FROM projects WHERE id=$1",
		"project_revisions":         "SELECT count(*) FROM project_revisions WHERE project_id=$1",
		"project_members":           "SELECT count(*) FROM project_members WHERE project_id=$1",
		"project_dispatch":          "SELECT count(*) FROM project_dispatch WHERE project_id=$1",
		"runs":                      "SELECT count(*) FROM runs WHERE project_id=$1",
		"artifacts":                 "SELECT count(*) FROM artifacts WHERE project_id=$1",
		"evidence":                  "SELECT count(*) FROM evidence WHERE project_id=$1",
		"reports":                   "SELECT count(*) FROM reports WHERE project_id=$1",
		"finding_reviews":           "SELECT count(*) FROM finding_reviews WHERE project_id=$1",
		"project_checklists":        "SELECT count(*) FROM project_checklists WHERE project_id=$1",
		"schedules":                 "SELECT count(*) FROM schedules WHERE project_id=$1",
		"snapshots":                 "SELECT count(*) FROM snapshots WHERE project_id=$1",
		"pull_request_comments":     "SELECT count(*) FROM pull_request_comments WHERE project_id=$1",
		"pull_request_inline":       "SELECT count(*) FROM pull_request_inline_comments WHERE project_id=$1",
		"github_webhook_deliveries": "SELECT count(*) FROM github_webhook_deliveries WHERE project_id=$1",
		"project_deletion_files":    "SELECT count(*) FROM project_deletion_files WHERE project_id=$1",
	} {
		if n := e.count(q, p); n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
	// Rows keyed by run, attempt or schedule: nothing refers to a missing parent.
	for table, q := range map[string]string{
		"attempts":              "SELECT count(*) FROM attempts a WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=a.run_id)",
		"events":                "SELECT count(*) FROM events x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"tasks":                 "SELECT count(*) FROM tasks x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"report_rejections":     "SELECT count(*) FROM report_rejections x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"schedule_occurrences":  "SELECT count(*) FROM schedule_occurrences x WHERE NOT EXISTS(SELECT 1 FROM schedules s WHERE s.id=x.schedule_id)",
		"node_commands":         "SELECT count(*) FROM node_commands x WHERE x.attempt_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"capacity_reservations": "SELECT count(*) FROM capacity_reservations x WHERE NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"attempt_client_events": "SELECT count(*) FROM attempt_client_events x WHERE NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"snapshot_locations":    "SELECT count(*) FROM snapshot_locations x WHERE NOT EXISTS(SELECT 1 FROM snapshots s WHERE s.id=x.snapshot_id)",
	} {
		if n := e.count(q); n != 0 {
			t.Errorf("%s: %d orphan rows", table, n)
		}
	}
	// The audit log keeps every row and records the request and the end.
	if n := e.count("SELECT count(*) FROM audit_events WHERE project_id=$1", p); n != auditBefore+2 {
		t.Fatalf("audit rows %d, want %d", n, auditBefore+2)
	}
	var kind, actor, name string
	var runs int
	if err := e.s.pool.QueryRow(e.ctx, "SELECT actor_kind,actor_user_id::text,detail->>'name',(detail->>'runs')::int FROM audit_events WHERE action='project.deleted' AND target_id=$1", p).
		Scan(&kind, &actor, &name, &runs); err != nil || kind != ActorSystem || actor != e.user || name != e.project.Name || runs != runsBefore {
		t.Fatalf("deletion audit %s %s %s %d %v", kind, actor, name, runs, err)
	}
	if n := e.auditCount(AuditProjectDeletionRequested, p); n != 1 {
		t.Fatalf("request audit rows %d", n)
	}
	// Asking again: the finished deletion for the owner, 404 for others.
	if again, created, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil || created || again.State != DeletionCompleted {
		t.Fatalf("after completion %+v %v %v", again, created, err)
	}
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, stranger, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("after completion by a stranger: %v", err)
	}
	// A completed deletion does not change.
	if _, err := e.s.RetryProjectDeletion(e.ctx, e.user, p, false); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("retry a completed deletion: %v", err)
	}
	// The other project and its shared content stay.
	if n := e.count("SELECT count(*) FROM artifacts WHERE sha256=$1", shared); n != 1 {
		t.Fatalf("shared artifact rows %d", n)
	}
	if _, err := e.s.GetProjectSummary(e.ctx, e.user, other.ID); err != nil {
		t.Fatal(err)
	}
	// Outside a purge the immutable tables still refuse a delete.
	if _, err := e.s.pool.Exec(e.ctx, "DELETE FROM events"); err == nil {
		t.Fatal("events deleted outside a purge")
	}
	if _, err := e.s.pool.Exec(e.ctx, "DELETE FROM audit_events"); err == nil {
		t.Fatal("audit rows deleted")
	}
	// A purge names one project: rows owned by another project through their
	// run, attempt or schedule stay protected even inside a purge.
	for table, q := range map[string]string{
		"events":                "DELETE FROM events WHERE run_id IN (SELECT id FROM runs WHERE project_id=$1)",
		"attempt_client_events": "DELETE FROM attempt_client_events WHERE attempt_id IN (SELECT a.id FROM attempts a JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1)",
		"node_commands":         "DELETE FROM node_commands WHERE attempt_id IN (SELECT a.id FROM attempts a JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1)",
	} {
		var deleted int64
		var refused error
		_, _ = transaction(e.ctx, e.s, func(tx pgx.Tx) (bool, error) {
			if _, err := tx.Exec(e.ctx, "SELECT set_config('codeye.purge_project',$1,true)", p); err != nil {
				return false, err
			}
			tag, err := tx.Exec(e.ctx, q, other.ID)
			deleted, refused = tag.RowsAffected(), err
			return false, errors.New("roll back") // never keep what this probe deleted
		})
		if refused == nil && deleted > 0 {
			t.Fatalf("%d %s rows of another project deleted under a purge of %s", deleted, table, p)
		}
		if table == "events" && refused == nil {
			t.Fatalf("fixture: the other project has no %s", table)
		}
	}
	// Audit rows name an existing project, except the deletion record.
	for action, wantErr := range map[string]bool{AuditProjectRenamed: true, AuditProjectDeleted: false} {
		_, err := transaction(e.ctx, e.s, func(tx pgx.Tx) (bool, error) {
			return true, writeAudit(e.ctx, tx, userAudit(e.ctx, e.user, action).target("project", p).in(p))
		})
		if (err != nil) != wantErr {
			t.Fatalf("audit %s for a deleted project: %v", action, err)
		}
	}
	// A deletion row is kept and its identity cannot change.
	if _, err := e.s.pool.Exec(e.ctx, "DELETE FROM project_deletions WHERE project_id=$1", p); err == nil {
		t.Fatal("deletion row deleted")
	}
}

func (e *nodeEnv) runStatus(id string) domain.RunStatus {
	e.t.Helper()
	var s domain.RunStatus
	if err := e.s.pool.QueryRow(e.ctx, "SELECT status FROM runs WHERE id=$1", id).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// TC-501: a project with more rows than one batch goes in many short units;
// the recorded phase and step survive a controller restart (a new Store on
// the same database) and two controllers advancing at once never run the
// same unit.
func TestProjectDeletionInBatchesResumes(t *testing.T) {
	e := newStageEnv(t)
	p := e.project.ID
	for i := 0; i < 5; i++ {
		e.endRun(e.enqueue("batch-"+string(rune('a'+i)), deepReview).ID)
	}
	events := e.count("SELECT count(*) FROM events e JOIN runs r ON r.id=e.run_id WHERE r.project_id=$1", p)
	defer func(n int) { deleteBatchSize = n }(deleteBatchSize)
	deleteBatchSize = 2
	if events <= deleteBatchSize*2 {
		t.Fatalf("fixture: %d events do not cross the batch size", events)
	}
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil {
		t.Fatal(err)
	}
	files := newFileLog()
	// A few units, then "restart": the next units come from another store.
	for i := 0; i < 6; i++ {
		if _, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove); err != nil {
			t.Fatal(err)
		}
	}
	mid, err := e.s.ProjectDeletionOf(e.ctx, e.user, p, false)
	if err != nil || mid.State != DeletionRunning || mid.Phase != DeletionPhaseRows {
		t.Fatalf("after six units %+v %v", mid, err)
	}
	second := restartStore(t, e.s)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, s := range []*Store{e.s, second} {
		wg.Add(1)
		go func(s *Store) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				u, err := s.AdvanceProjectDeletion(e.ctx, files.remove)
				if err != nil {
					errs <- err
					return
				}
				if !u.Worked {
					// The other store may hold the row for a moment.
					time.Sleep(5 * time.Millisecond)
					if d, _ := s.ProjectDeletionOf(e.ctx, e.user, p, false); d.State == DeletionCompleted {
						return
					}
				}
			}
		}(s)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	d, err := e.s.ProjectDeletionOf(e.ctx, e.user, p, false)
	if err != nil || d.State != DeletionCompleted || d.Retries != 0 {
		t.Fatalf("batched deletion %+v %v", d, err)
	}
	for _, q := range []string{"SELECT count(*) FROM runs WHERE project_id=$1", "SELECT count(*) FROM projects WHERE id=$1",
		"SELECT count(*) FROM events WHERE run_id NOT IN (SELECT id FROM runs) AND $1::text <> ''"} {
		if n := e.count(q, p); n != 0 {
			t.Fatalf("%s: %d left", q, n)
		}
	}
	if n := e.count("SELECT count(*) FROM audit_events WHERE action='project.deleted' AND project_id=$1", p); n != 1 {
		t.Fatalf("project.deleted rows %d (exactly one)", n)
	}
}

// TC-361: a deletion and a run request racing on the same project: the
// project row lock orders them. Either the run is accepted first (the
// deletion then cancels it) or the deletion wins (the request finds no
// project); in both cases the deletion completes and nothing is left.
func TestDeleteRacingEnqueue(t *testing.T) {
	for i := 0; i < 6; i++ {
		e := newStageEnv(t)
		p := e.project.ID
		start := make(chan struct{})
		var delErr, enqErr error
		done := make(chan struct{}, 2)
		go func() {
			<-start
			_, _, delErr = e.s.RequestProjectDeletion(e.ctx, e.user, p)
			done <- struct{}{}
		}()
		go func() {
			<-start
			_, enqErr = e.s.Enqueue(e.ctx, e.user, p, "race", json.RawMessage(deepReview))
			done <- struct{}{}
		}()
		close(start)
		<-done
		<-done
		if delErr != nil {
			t.Fatalf("delete %v", delErr)
		}
		if enqErr != nil && !errors.Is(enqErr, domain.ErrNotFound) {
			t.Fatalf("enqueue %v", enqErr)
		}
		if d := e.purge(p, newFileLog()); d.State != DeletionCompleted {
			t.Fatalf("deletion %+v", d)
		}
		if n := e.count("SELECT count(*) FROM runs WHERE project_id=$1", p) + e.count("SELECT count(*) FROM projects WHERE id=$1", p); n != 0 {
			t.Fatalf("%d rows left", n)
		}
	}
}

// TC-502: a run awaiting recovery refuses the request; one that needs
// recovery after the request holds the deletion (visible, with the run),
// and the operator's confirmation releases it without queueing the run
// again.
func TestProjectDeletionWaitsForRecovery(t *testing.T) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	r, _ := e.expiredOnNode(a, "r1")
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, e.project.ID); !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("request with a run awaiting recovery: %v", err)
	}
	e.idle(a)
	if _, err := e.s.ConfirmRecovery(e.ctx, UserPrincipal(e.user), r.ID); err != nil {
		t.Fatal(err)
	}
	// The confirmation queued the work again; that run is working now.
	e.idle(a)
	o := owner(a, e.claimOK(a, a.workers[0], "after-recovery"))
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, e.project.ID); err != nil {
		t.Fatal(err)
	}
	// The node goes silent: its lease lapses and the run needs recovery.
	sqlExec(t, e.s, "UPDATE attempts SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1", o.AttemptID)
	if _, err := e.s.SweepExpiredAttempts(e.ctx); err != nil {
		t.Fatal(err)
	}
	files := newFileLog()
	u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove)
	if err != nil || u.Waiting != DeletionWaitRecovery {
		t.Fatalf("advance %+v %v", u, err)
	}
	d, err := e.s.ProjectDeletionOf(e.ctx, e.user, e.project.ID, false)
	if err != nil || len(d.BlockingRuns) != 1 || deref(d.WaitingReason) != DeletionWaitRecovery {
		t.Fatalf("waiting deletion %+v %v", d, err)
	}
	rec, err := e.s.ConfirmRecovery(e.ctx, OperatorPrincipal(), d.BlockingRuns[0])
	if err != nil || rec.Requeued != nil || !errors.Is(rec.RequeueError, domain.ErrNotFound) {
		t.Fatalf("operator confirmation %+v %v", rec, err)
	}
	if d := e.purge(e.project.ID, files); d.State != DeletionCompleted {
		t.Fatalf("deletion %+v", d)
	}
}

// TC-503: a content file that cannot be removed fails the deletion with its
// reason and keeps the project row (hidden); a retry removes it and ends the
// deletion. While a backup holds the artifact file lock no file is removed.
func TestProjectDeletionFileFailureAndRetry(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	e.enqueue("r", deepReview)
	e.idle(e.node)
	o, working := e.startRun(e.node, e.node.workers[0])
	own := domain.Digest([]byte("own stdout"))
	e.artifact(e.node, o, "stdout", own)
	e.endRun(working)
	e.idle(e.node)
	if _, err := e.s.CompleteAttempt(e.ctx, e.node.id, o, Completion{Outcome: "cancelled", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil {
		t.Fatal(err)
	}
	files := newFileLog()
	files.fail[own] = true
	// A backup holds the lock: the file phase waits and removes nothing.
	var waited DeletionUnit
	err := e.s.WithBackupPoint(e.ctx, func(BackupPoint) error {
		for i := 0; i < 200; i++ {
			u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove)
			if err != nil {
				return err
			}
			if u.Waiting == DeletionWaitBackup {
				waited = u
				return nil
			}
		}
		return errors.New("never reached the file phase")
	})
	if err != nil || waited.Phase != DeletionPhaseFiles {
		t.Fatalf("under a backup %+v %v", waited, err)
	}
	d := e.purge(p, files)
	if d.State != DeletionFailed || deref(d.FailureReason) != DeletionFailFiles || d.FilesFailed != 1 {
		t.Fatalf("failed deletion %+v", d)
	}
	if n := e.count("SELECT count(*) FROM projects WHERE id=$1", p); n != 1 {
		t.Fatalf("project rows %d while files remain", n)
	}
	if _, err := e.s.GetProjectSummary(e.ctx, e.user, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("read of a failed deletion's project: %v", err)
	}
	stranger := e.newUser()
	if _, err := e.s.RetryProjectDeletion(e.ctx, stranger, p, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("retry by a stranger: %v", err)
	}
	delete(files.fail, own)
	if d, err := e.s.RetryProjectDeletion(e.ctx, e.user, p, false); err != nil || d.State != DeletionRunning || d.Retries != 1 {
		t.Fatalf("retry %+v %v", d, err)
	}
	if n := e.auditCount(AuditProjectDeletionRetried, p); n != 1 {
		t.Fatalf("retry audit rows %d", n)
	}
	d = e.purge(p, files)
	if d.State != DeletionCompleted || files.removed[own] != 1 {
		t.Fatalf("after retry %+v %v", d, files.removed)
	}
}

// TC-503: the artifact accounting drops a deleted project's contents once,
// as its rows go (quota is derived from rows, never kept as a counter).
func TestProjectDeletionReleasesArtifactQuota(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	usage := func() int64 {
		var n int64
		if err := e.s.pool.QueryRow(e.ctx, ArtifactUsageSQL).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := usage()
	e.enqueue("r", deepReview)
	e.idle(e.node)
	o, working := e.startRun(e.node, e.node.workers[0])
	e.artifact(e.node, o, "stdout", domain.Digest([]byte("quota stdout")))
	e.endRun(working)
	e.idle(e.node)
	if _, err := e.s.CompleteAttempt(e.ctx, e.node.id, o, Completion{Outcome: "cancelled", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	during := usage()
	if during <= before {
		t.Fatalf("fixture: usage %d -> %d", before, during)
	}
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil {
		t.Fatal(err)
	}
	if got := usage(); got != during {
		t.Fatalf("usage changed at the request: %d -> %d", during, got)
	}
	e.purge(p, newFileLog())
	if got := usage(); got != before {
		t.Fatalf("usage after the deletion %d, want %d", got, before)
	}
}

// rowsNamingProject counts the rows of every table with a project_id column
// (read from the catalog, so a table added later is checked too) that name
// p, leaving out the records that outlive a project on purpose (audit rows
// and the deletion's own rows). Rows below a project (events of its runs,
// attempts...) cannot outlive their parents: foreign keys hold them.
func (e *nodeEnv) rowsNamingProject(p string) map[string]int {
	e.t.Helper()
	rows, err := e.s.pool.Query(e.ctx, `SELECT table_name FROM information_schema.columns WHERE table_schema=current_schema() AND column_name='project_id'
		AND table_name NOT IN ('audit_events','project_deletions','project_deletion_files') ORDER BY table_name`)
	if err != nil {
		e.t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 10 {
		e.t.Fatalf("catalog %v %v", tables, err)
	}
	out := map[string]int{}
	for _, table := range tables {
		if n := e.count("SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE project_id=$1", p); n != 0 {
			out[table] = n
		}
	}
	if n := e.count("SELECT count(*) FROM projects WHERE id=$1", p); n != 0 {
		out["projects"] = n
	}
	return out
}

// TC-504: writers meeting a deletion. After the mark a webhook delivery, a
// run request, a human review, a member change and the schedule
// materializer add nothing; a row that slipped in behind the row phase (a
// writer that passed its check before the mark) sends the deletion back to
// the first row step with the table named, and the deletion still ends
// finished with no row naming the project.
func TestProjectDeletionWritersAddNothing(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	run := e.runWithReport(p, "r1", deepReview, "3", func(run string) []byte {
		return reportBody(t, run, "3", "succeeded", []string{"a.go"}, reportFinding("f1", "a.go", 5))
	})
	sc := e.schedule("0 9 * * *", "UTC", "skip", "")
	due := ts("2030-01-02T09:00:00Z")
	e.setNext(sc.ID, due)
	delivery := func() WebhookDelivery {
		return WebhookDelivery{ProjectID: p, DeliveryID: domain.NewID(), Digest: strings.Repeat("a", 64), Event: "pull_request", ActorID: e.user,
			RepositoryID: 1, Repository: "acme/widget", Host: "github.com", PullNumber: 7, HeadSHA: strings.Repeat("2", 40), RequestID: "req_000000000000000000000000"}
	}
	if err := e.s.StoreWebhookDelivery(e.ctx, delivery()); err != nil {
		t.Fatalf("delivery before the mark: %v", err)
	}
	defer func(n int) { deleteBatchSize = n }(deleteBatchSize)
	deleteBatchSize = 2
	if _, _, err := e.s.RequestProjectDeletion(e.ctx, e.user, p); err != nil {
		t.Fatal(err)
	}
	files := newFileLog()
	writers := func(phase string) {
		t.Helper()
		if err := e.s.StoreWebhookDelivery(e.ctx, delivery()); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: delivery %v", phase, err)
		}
		if _, err := e.s.ClaimWebhookDelivery(e.ctx); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: a delivery of the project was claimed: %v", phase, err)
		}
		if _, err := e.s.Enqueue(e.ctx, e.user, p, "late-"+phase, json.RawMessage(deepReview)); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: enqueue %v", phase, err)
		}
		if _, _, err := e.s.RetryRun(e.ctx, e.user, run); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: retry %v", phase, err)
		}
		if _, err := e.s.PutMember(e.ctx, e.user, p, e.newUser(), domain.RoleViewer); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: member %v", phase, err)
		}
		e.materializeAt(due.Add(time.Hour))
		if n := e.count("SELECT count(*) FROM schedule_occurrences WHERE schedule_id=$1", sc.ID); n != 0 {
			t.Fatalf("%s: %d occurrences", phase, n)
		}
		if ids, err := e.s.PendingReports(e.ctx, 10); err != nil || len(ids) != 0 {
			t.Fatalf("%s: pending reports %v %v", phase, ids, err)
		}
	}
	writers("marked")
	// Between batches of the row phase.
	for i := 0; i < 50; i++ {
		u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove)
		if err != nil {
			t.Fatal(err)
		}
		if u.Phase == DeletionPhaseRows {
			break
		}
	}
	if u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove); err != nil || u.Phase != DeletionPhaseRows {
		t.Fatalf("not in the row phase %+v %v", u, err)
	}
	writers("rows")
	// Run to the finishing phase, then let a row in behind it (as a writer
	// that passed its check just before the mark would).
	for i := 0; i < 500; i++ {
		d, err := e.s.ProjectDeletionOf(e.ctx, e.user, p, false)
		if err != nil {
			t.Fatal(err)
		}
		if d.Phase == DeletionPhaseFinishing {
			break
		}
		if _, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove); err != nil {
			t.Fatal(err)
		}
	}
	writers("finishing")
	sqlExec(t, e.s, `INSERT INTO github_webhook_deliveries(project_id,delivery_id,digest,event,actor_id,repository_id,repository,source_host,pull_number,head_sha,comment_id,commenter,commenter_id,request_id,status)
		VALUES($1,$2,$3,'pull_request',$4,1,'acme/widget','github.com',7,$5,0,'',0,'req_000000000000000000000000','pending')`, p, domain.NewID(), strings.Repeat("a", 64), e.user, strings.Repeat("2", 40))
	u, err := e.s.AdvanceProjectDeletion(e.ctx, files.remove)
	if err != nil || u.Phase != DeletionPhaseRows || u.Finished {
		t.Fatalf("finishing over a new row %+v %v", u, err)
	}
	d, err := e.s.ProjectDeletionOf(e.ctx, e.user, p, false)
	if err != nil || d.ConflictTable == nil || *d.ConflictTable != "github_webhook_deliveries" || d.Step != 0 {
		t.Fatalf("restart %+v %v", d, err)
	}
	if d := e.purge(p, files); d.State != DeletionCompleted {
		t.Fatalf("deletion %+v", d)
	}
	if left := e.rowsNamingProject(p); len(left) != 0 {
		t.Fatalf("rows naming the deleted project: %v", left)
	}
}

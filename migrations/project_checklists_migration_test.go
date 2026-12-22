package migrations

import (
	"errors"
	"testing"
)

// TestProjectChecklistsMigration applies 0001-0027 with a project, a run and
// a snapshot, then 0028: a revision has one author, a run or a person, keeps
// what it holds and takes only a new last analysis; a run takes the revision
// it starts from once; the audit vocabulary takes the new action and is
// still closed; reapplying changes nothing and a 0027 binary refuses the
// result. TC-1729
func TestProjectChecklistsMigration(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 27), "m"); err != nil {
		t.Fatalf("apply 0001-0027: %v", err)
	}
	user, project, run, second, snapshot := newID(), newID(), newID(), newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'dana')", user)
	mustExec(t, ctx, c, "WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id) INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p", project, user, digest('a'))
	for i, r := range []string{run, second} {
		mustExec(t, ctx, c, "INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,lease_epoch) VALUES($1,$2,$3,$4,$5,1,'running',1)", r, project, user, string(rune('a'+i)), digest('b'))
	}
	mustExec(t, ctx, c, "INSERT INTO snapshots(id,project_id,digest,consistency) VALUES($1,$2,$3,'stable_copy_best_effort')", snapshot, project, digest('c'))
	audit := "INSERT INTO audit_events(actor_kind,actor_user_id,action) VALUES('user',$1,$2)"
	execState(t, ctx, c, "23514", audit, user, "project.checklist_saved")
	if err := applyFS(ctx, c, embeddedPrefix(t, 28), "m"); err != nil {
		t.Fatalf("apply 0028 on populated schema: %v", err)
	}

	insert := `INSERT INTO project_checklists(project_id,revision,content,author_run_id,author_user_id,analysis_revision,user_revision) VALUES($1,$2,$3,$4,$5,$6,$7)`
	mustExec(t, ctx, c, insert, project, 1, `{"items":[]}`, run, nil, 1, 0)
	mustExec(t, ctx, c, insert, project, 2, `{}`, nil, user, 1, 2)
	execState(t, ctx, c, "23505", insert, project, 2, `{}`, second, nil, 2, 2)  // the number is taken
	execState(t, ctx, c, "23505", insert, project, 3, `{}`, run, nil, 3, 2)     // the run has made one
	execState(t, ctx, c, "23514", insert, project, 3, `{}`, nil, nil, 1, 2)     // nobody made it
	execState(t, ctx, c, "23514", insert, project, 3, `{}`, second, user, 3, 3) // two did
	execState(t, ctx, c, "23514", insert, project, 3, `[]`, second, nil, 3, 2)
	execState(t, ctx, c, "23514", insert, project, 3, `{}`, second, nil, 1, 2) // a run's revision is the last of an analysis
	execState(t, ctx, c, "23514", insert, project, 0, `{}`, second, nil, 0, 0)
	execState(t, ctx, c, "23503", insert, project, 3, `{}`, newID(), nil, 3, 2)
	execState(t, ctx, c, "23514", "UPDATE project_checklists SET checked_run_id=$2 WHERE project_id=$1", project, second)
	execState(t, ctx, c, "23514", "UPDATE project_checklists SET checked_complete=true WHERE project_id=$1", project)
	mustExec(t, ctx, c, "UPDATE project_checklists SET checked_run_id=$2,checked_snapshot_id=$3,checked_complete=true WHERE project_id=$1 AND revision=2", project, second, snapshot)
	execState(t, ctx, c, "CY001", `UPDATE project_checklists SET content='{"items":[]}' WHERE project_id=$1 AND revision=2`, project)
	execState(t, ctx, c, "CY001", "UPDATE project_checklists SET created_at=clock_timestamp() WHERE project_id=$1 AND revision=2", project)
	execState(t, ctx, c, "CY001", "TRUNCATE project_checklists")
	mustExec(t, ctx, c, "DELETE FROM project_checklists WHERE project_id=$1 AND revision=1", project)

	pin := "UPDATE runs SET checklist_revision=$2,checklist_user_revision=$3 WHERE id=$1"
	execState(t, ctx, c, "23514", pin, run, 2, nil)
	execState(t, ctx, c, "23514", pin, run, 2, 3)
	mustExec(t, ctx, c, pin, run, 2, 1)
	execState(t, ctx, c, "CY001", pin, run, 3, 1)
	execState(t, ctx, c, "CY001", pin, run, nil, nil)
	mustExec(t, ctx, c, "UPDATE runs SET status='finalizing' WHERE id=$1", run)
	mustExec(t, ctx, c, pin, second, 0, 0)

	mustExec(t, ctx, c, audit, user, "project.checklist_saved")
	mustExec(t, ctx, c, audit, user, "attempt.stale_rejected")
	execState(t, ctx, c, "23514", audit, user, "project.checklist_read")
	if err := applyFS(ctx, c, embeddedPrefix(t, 28), "m"); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if h := historyRows(t, ctx, c); len(h) != 28 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 27), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0027 binary on 0028 schema: %v", err)
	}
}

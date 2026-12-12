package migrations

import (
	"errors"
	"testing"
)

// TestAttemptCompletionOutcomeMigration applies 0001-0025 with an attempt,
// then 0026: attempts gain a nullable completion_outcome that holds only a
// completion outcome, the existing row reads NULL (not recorded, so its
// confirmation keeps queueing the work again), reapplying changes nothing and
// a 0025 binary refuses the result. TC-1189
func TestAttemptCompletionOutcomeMigration(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 25), "m"); err != nil {
		t.Fatalf("apply 0001-0025: %v", err)
	}
	user, project, run, attempt := newID(), newID(), newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'erin')", user)
	mustExec(t, ctx, c, "WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id) INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p", project, user, digest('a'))
	mustExec(t, ctx, c, "INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,lease_epoch) VALUES($1,$2,$3,'k',$4,1,'running',1)", run, project, user, digest('b'))
	mustExec(t, ctx, c, "INSERT INTO attempts(id,run_id,node_id,worker_id,number,epoch,expires_at,status) VALUES($1,$2,$3,$4,1,1,now(),'leased')", attempt, run, newID(), newID())
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); err != nil {
		t.Fatalf("apply 0026 on populated schema: %v", err)
	}
	var isNull bool
	if err := c.QueryRow(ctx, "SELECT completion_outcome IS NULL FROM attempts WHERE id=$1", attempt).Scan(&isNull); err != nil || !isNull {
		t.Fatalf("existing attempt outcome null=%v err=%v", isNull, err)
	}
	set := "UPDATE attempts SET completion_outcome=$2 WHERE id=$1"
	for _, v := range []string{"succeeded", "partial", "failed", "cancelled", "skipped"} {
		mustExec(t, ctx, c, set, attempt, v)
	}
	mustExec(t, ctx, c, set, attempt, nil)
	execState(t, ctx, c, "23514", set, attempt, "recovery_required")
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if h := historyRows(t, ctx, c); len(h) != 26 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 25), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0025 binary on 0026 schema: %v", err)
	}
}

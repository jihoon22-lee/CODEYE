package migrations

import (
	"errors"
	"testing"
)

// TestAttemptCleanupNotesMigration applies 0001-0024 with an attempt, then
// 0025: attempts gain a nullable cleanup_notes that holds only a non-empty
// array of at most 32 notes, the existing row reads NULL (reason not
// recorded), reapplying changes nothing and a 0024 binary refuses the result.
// TC-1180
func TestAttemptCleanupNotesMigration(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 24), "m"); err != nil {
		t.Fatalf("apply 0001-0024: %v", err)
	}
	user, project, run, attempt := newID(), newID(), newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'erin')", user)
	mustExec(t, ctx, c, "WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id) INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p", project, user, digest('a'))
	mustExec(t, ctx, c, "INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,lease_epoch) VALUES($1,$2,$3,'k',$4,1,'running',1)", run, project, user, digest('b'))
	mustExec(t, ctx, c, "INSERT INTO attempts(id,run_id,node_id,worker_id,number,epoch,expires_at,status) VALUES($1,$2,$3,$4,1,1,now(),'leased')", attempt, run, newID(), newID())
	if err := applyFS(ctx, c, embeddedPrefix(t, 25), "m"); err != nil {
		t.Fatalf("apply 0025 on populated schema: %v", err)
	}
	var isNull bool
	if err := c.QueryRow(ctx, "SELECT cleanup_notes IS NULL FROM attempts WHERE id=$1", attempt).Scan(&isNull); err != nil || !isNull {
		t.Fatalf("existing attempt notes null=%v err=%v", isNull, err)
	}
	set := "UPDATE attempts SET cleanup_notes=$2::jsonb WHERE id=$1"
	mustExec(t, ctx, c, set, attempt, `[{"task_key":"review.verify.t002","code":"escaped_descendant_alive"}]`)
	mustExec(t, ctx, c, set, attempt, nil)
	execState(t, ctx, c, "23514", set, attempt, `[]`)
	execState(t, ctx, c, "23514", set, attempt, `{"code":"journal_torn"}`)
	many := "["
	for i := range 33 {
		if i > 0 {
			many += ","
		}
		many += `{"code":"journal_torn"}`
	}
	execState(t, ctx, c, "23514", set, attempt, many+"]")
	if err := applyFS(ctx, c, embeddedPrefix(t, 25), "m"); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if h := historyRows(t, ctx, c); len(h) != 25 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 24), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0024 binary on 0025 schema: %v", err)
	}
}

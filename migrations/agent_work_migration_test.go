package migrations

import (
	"slices"
	"testing"
)

func TestAgentWorkMigrationPreservesQueuedRuns(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 30), "m"); err != nil {
		t.Fatal(err)
	}
	user, project, run := newID(), newID(), newID()
	mustExec(t, ctx, c, "UPDATE scheduler_limits SET global_max_running=5,revision=revision+1")
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'dana')", user)
	mustExec(t, ctx, c, `WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id)
 INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p`, project, user, digest('a'))
	mustExec(t, ctx, c, `INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,request)
 VALUES($1,$2,$3,'r',$4,1,'queued','{"profile":"stages"}')`, run, project, user, digest('b'))
	const before = "SELECT request::text||request_digest||status FROM runs"
	rows := textRows(t, ctx, c, before)
	if err := applyFS(ctx, c, embeddedPrefix(t, 31), "m"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rows, textRows(t, ctx, c, before)) {
		t.Fatal("queued input was rewritten")
	}
	var ok bool
	if err := c.QueryRow(ctx, `SELECT max_active_agents=5 AND NOT review_workflow AND
  (SELECT analysis_revision IS NULL FROM runs WHERE id=$1) FROM scheduler_limits WHERE singleton`, run).Scan(&ok); err != nil || !ok {
		t.Fatal("unexpected initial settings", err)
	}
}

package migrations

import (
	"errors"
	"testing"
)

// TestAnalysisStagesMigration applies 0001-0026 with a task that has a stage
// and one without, then 0027: tasks.stage takes the seven further stages of a
// staged analysis, still refuses an unknown one, keeps the stored rows, and a
// 0026 binary refuses the result. TC-1691
func TestAnalysisStagesMigration(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); err != nil {
		t.Fatalf("apply 0001-0026: %v", err)
	}
	user, project, run := newID(), newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'dana')", user)
	mustExec(t, ctx, c, "WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id) INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p", project, user, digest('a'))
	mustExec(t, ctx, c, "INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,lease_epoch) VALUES($1,$2,$3,'k',$4,1,'running',1)", run, project, user, digest('b'))
	insert := "INSERT INTO tasks(id,run_id,key,status,required_for_verdict,stage) VALUES($1,$2,$3,'queued',false,$4)"
	mustExec(t, ctx, c, insert, newID(), run, "ruff", "static_analysis")
	mustExec(t, ctx, c, insert, newID(), run, "old", nil)
	execState(t, ctx, c, "23514", insert, newID(), run, "stage.structure", "structure")
	if err := applyFS(ctx, c, embeddedPrefix(t, 27), "m"); err != nil {
		t.Fatalf("apply 0027 on populated schema: %v", err)
	}
	for _, stage := range []string{"environment", "documents", "build", "static_analysis", "structure", "checklist", "test", "code_review", "conformance", "app", "load", "recheck", "summary"} {
		mustExec(t, ctx, c, insert, newID(), run, "stage."+stage, stage)
	}
	execState(t, ctx, c, "23514", insert, newID(), run, "other", "report")
	var kept string
	if err := c.QueryRow(ctx, "SELECT string_agg(key||'='||COALESCE(stage,'-'),',' ORDER BY key) FROM tasks WHERE run_id=$1 AND key IN ('ruff','old')", run).Scan(&kept); err != nil || kept != "old=-,ruff=static_analysis" {
		t.Fatalf("stored rows %q (%v)", kept, err)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 27), "m"); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if h := historyRows(t, ctx, c); len(h) != 27 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0026 binary on 0027 schema: %v", err)
	}
}

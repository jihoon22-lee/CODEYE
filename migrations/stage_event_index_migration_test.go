package migrations

import (
	"errors"
	"slices"
	"testing"
)

// An upgrade should neither rewrite the event log nor infer a creation
// sequence for a task that predates this field.
func TestStageEventIndexMigration(t *testing.T) {
	schema, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	previous := embeddedPrefix(t, 29)
	if err := applyFS(ctx, c, previous, "m"); err != nil {
		t.Fatal(err)
	}
	user, project, run := newID(), newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'dana')", user)
	mustExec(t, ctx, c, `WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id)
        INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p`, project, user, digest('a'))
	mustExec(t, ctx, c, `INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,request,event_sequence)
        VALUES($1,$2,$3,'r',$4,1,'running','{"profile":"stages"}',6)`, run, project, user, digest('b'))
	mustExec(t, ctx, c, `INSERT INTO events(run_id,sequence,entity_version,type,payload) VALUES
        ($1,1,1,'run.queued','{}'),
        ($1,2,2,'task.created','{}'),
        ($1,3,3,'task.status','{"status":"running"}'),
        ($1,4,3,'task.progress','{"number":2,"total":3}'),
        ($1,5,4,'task.status','{"status":"succeeded","record_status":"partial"}'),
        ($1,6,5,'run.status','{"status":"finalizing"}')`, run)
	mustExec(t, ctx, c, `INSERT INTO tasks(id,run_id,status,required_for_verdict,key,created_sequence) VALUES
        ($1,$3,'succeeded',true,'review',2),($2,$3,'succeeded',true,'legacy',NULL)`, newID(), newID(), run)

	const events = "SELECT to_jsonb(e)::text FROM events e ORDER BY sequence"
	const tasks = "SELECT to_jsonb(t)::text FROM tasks t ORDER BY id"
	beforeEvents, beforeTasks := textRows(t, ctx, c, events), textRows(t, ctx, c, tasks)
	if relationExists(t, ctx, c, schema, "events_stage_idx") {
		t.Fatal("index predates migration")
	}
	// A writer still using events must leave migration 29 intact. Take the
	// migration lock on this session first, so the short timeout below can
	// only be triggered by our fixture, not another package migrating.
	updated := embeddedPrefix(t, 30)
	writer := open()
	mustExec(t, ctx, writer, "BEGIN; LOCK TABLE events IN ROW EXCLUSIVE MODE")
	mustExec(t, ctx, c, "SELECT pg_advisory_lock($1)", lockKey)
	mustExec(t, ctx, c, "SET lock_timeout='50ms'")
	err := applyFS(ctx, c, updated, "m")
	mustExec(t, ctx, c, "RESET lock_timeout")
	mustExec(t, ctx, c, "SELECT pg_advisory_unlock($1)", lockKey)
	mustExec(t, ctx, writer, "ROLLBACK")
	expectState(t, err, "55P03")
	if len(historyRows(t, ctx, c)) != 29 || relationExists(t, ctx, c, schema, "events_stage_idx") {
		t.Fatal("interrupted migration changed the schema")
	}
	for range 2 {
		if err := applyFS(ctx, c, updated, "m"); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(textRows(t, ctx, c, events), beforeEvents) || !slices.Equal(textRows(t, ctx, c, tasks), beforeTasks) {
			t.Fatal("changed tasks or events")
		}
		var predicate string
		if err := c.QueryRow(ctx, `SELECT pg_get_expr(indpred,indrelid) FROM pg_index
            WHERE indexrelid='events_stage_idx'::regclass AND indrelid='events'::regclass AND indisvalid AND indisready
            AND indnkeyatts=2 AND pg_get_indexdef(indexrelid,1,true)='run_id' AND pg_get_indexdef(indexrelid,2,true)='sequence'`).Scan(&predicate); err != nil {
			t.Fatal(err)
		}
		// Use the migration's own predicate so an overly broad index also fails.
		got := textRows(t, ctx, c, "SELECT sequence::text FROM events WHERE "+predicate+" ORDER BY sequence")
		if !slices.Equal(got, []string{"2", "4", "5"}) {
			t.Fatalf("indexed event sequences %v", got)
		}
	}
	if err := applyFS(ctx, c, previous, "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("older binary on newer schema: %v", err)
	}
}

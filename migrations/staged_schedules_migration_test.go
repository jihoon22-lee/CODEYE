package migrations

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestStagedSchedulesMigration applies 0001-0026 (the schema of v0.2.10) with
// a schedule of every former analysis, its occurrences and its runs, then the
// rest: a live schedule asks for the staged analysis of the same scope and
// changes in nothing else; a deleted schedule, the occurrences and the runs
// stay as they were, row by row; reapplying changes nothing and an older
// binary refuses the result. TC-1786
func TestStagedSchedulesMigration(t *testing.T) {
	_, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); err != nil {
		t.Fatalf("apply 0001-0026: %v", err)
	}
	user, project := newID(), newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'dana')", user)
	mustExec(t, ctx, c, "WITH p AS (INSERT INTO projects(id,owner_id,name,current_revision) VALUES($1,$2,'p',1) RETURNING id) INSERT INTO project_revisions(project_id,revision,config,config_digest) SELECT id,1,'{}',$3 FROM p", project, user, digest('a'))
	schedules := []struct {
		id, before, after string
		deleted           bool
	}{
		{newID(), `{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full","review_coverage":"extended"}}`,
			`{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full","review_coverage":"extended"}}`, false},
		{newID(), `{"profile":"with-tests","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src","docs/a.md"]}}`,
			`{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src","docs/a.md"]}}`, false},
		{newID(), `{"profile":"focused","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src"]}}`,
			`{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src"]}}`, false},
		{newID(), `{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`,
			`{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`, true},
	}
	for i, s := range schedules {
		mustExec(t, ctx, c, `INSERT INTO schedules(id,project_id,created_by,actor_id,idempotency_key,request_digest,cron,timezone,run_request,overlap,misfire,enabled,next_at,skip_unchanged,version,updated_at)
			VALUES($1,$2,$3,$3,$4,$5,'0 9 * * *','Asia/Seoul',$6::text::jsonb,'coalesce_latest','latest_once',true,'2027-01-05T00:00:00Z',$7,4,'2026-12-01T00:00:00Z')`,
			s.id, project, user, string(rune('a'+i)), digest('c'), s.before, i == 1)
		mustExec(t, ctx, c, `INSERT INTO schedule_occurrences(schedule_id,scheduled_for,state,reason,missed_from,decided_at) VALUES
			($1,'2027-01-01T00:00:00Z','enqueued',NULL,NULL,'2027-01-01T00:00:01Z'),
			($1,'2027-01-02T00:00:00Z','skipped','overlap_active',NULL,'2027-01-02T00:00:01Z'),
			($1,'2027-01-04T00:00:00Z','pending',NULL,'2027-01-03T00:00:00Z',NULL)`, s.id)
		mustExec(t, ctx, c, `INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,request,schedule_id,scheduled_for)
			VALUES($1,$2,$3,$4,$5,1,'queued',$6::text::jsonb,$7,'2027-01-01T00:00:00Z')`, newID(), project, user, "r"+string(rune('a'+i)), digest('b'), s.before, s.id)
		if s.deleted {
			mustExec(t, ctx, c, "UPDATE schedules SET enabled=false,next_at=NULL,deleted_at='2026-12-02T00:00:00Z' WHERE id=$1", s.id)
		}
	}
	const (
		kept        = "SELECT (to_jsonb(s)-'run_request')::text FROM schedules s ORDER BY id"
		occurrences = "SELECT to_jsonb(o)::text FROM schedule_occurrences o ORDER BY schedule_id,scheduled_for"
		runs        = "SELECT (to_jsonb(r)-'checklist_revision'-'checklist_user_revision')::text FROM runs r ORDER BY id"
	)
	before := map[string][]string{}
	for _, q := range []string{kept, occurrences, runs} {
		if before[q] = textRows(t, ctx, c, q); len(before[q]) < len(schedules) {
			t.Fatalf("%s: %d rows", q, len(before[q]))
		}
	}
	for range 2 {
		if err := applyFS(ctx, c, embeddedPrefix(t, 29), "m"); err != nil {
			t.Fatalf("apply 0027-0029 on populated schema: %v", err)
		}
		for _, s := range schedules {
			var same bool
			var now string
			if err := c.QueryRow(ctx, "SELECT run_request=$2::text::jsonb,run_request::text FROM schedules WHERE id=$1", s.id, s.after).Scan(&same, &now); err != nil || !same {
				t.Errorf("request %s %v, want %s", now, err, s.after)
			}
		}
		for q, want := range before {
			if got := textRows(t, ctx, c, q); !slices.Equal(got, want) {
				t.Errorf("%s changed:\n%q\nwas\n%q", q, got, want)
			}
		}
	}
	if h := historyRows(t, ctx, c); len(h) != 29 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 26), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0026 binary on 0029 schema: %v", err)
	}
}

func textRows(t *testing.T, ctx context.Context, c *pgx.Conn, query string) []string {
	t.Helper()
	rows, err := c.Query(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

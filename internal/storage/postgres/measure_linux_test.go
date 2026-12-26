//go:build codeye_measure && linux

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

type countTrace struct {
	queries, pages, rows int
	sqlTime              time.Duration
}

func (c *countTrace) TraceQueryStart(ctx context.Context, conn *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	c.queries++
	if strings.HasPrefix(d.SQL, candidateSQL) {
		c.pages++
		return context.WithValue(ctx, c, time.Now())
	}
	return ctx
}

func (c *countTrace) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, d pgx.TraceQueryEndData) {
	if start, ok := ctx.Value(c).(time.Time); ok {
		c.rows += int(d.CommandTag.RowsAffected())
		c.sqlTime += time.Since(start)
	}
}

func TestMeasureTrace(t *testing.T) {
	e := newNodeEnv(t)
	n := e.enroll("no-source")
	other := e.enroll("git-only")
	c := &countTrace{}
	cfg := e.s.pool.Config()
	cfg.ConnConfig.Tracer = c
	p, err := pgxpool.NewWithConfig(e.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	e.s = &Store{pool: p}
	ct := 0
	show := func(name string, start time.Time) {
		b, _ := json.Marshal(map[string]any{"name": name, "queries": c.queries, "size": ct, "pages": c.pages, "rows": c.rows, "sqlMs": float64(c.sqlTime) / 1e6, "ms": float64(time.Since(start)) / 1e6})
		fmt.Println("MEASURE", string(b))
	}
	var r Run
	for _, size := range []int{0, 200, 1000, 2000} {
		for ct < size {
			e.enqueue(domain.NewID(), fullRun)
			ct++
		}
		// A node without a source can answer immediately. A node with a
		// different source must ask the database but receive no candidates.
		for _, tc := range []struct {
			node testNode
			name string
			caps []string
		}{
			{n, "miss", capable(e.root.ID)},
			{other, "mismatch", append(capable(), nodeproto.GitSourceCapability("github.com"))},
		} {
			for i := -1; i < 11; i++ {
				e.beat(tc.node, hb(tc.node.workers, "idle", tc.caps))
				*c = countTrace{}
				now := time.Now()
				e.noClaim(tc.node, tc.node.workers[0], domain.NewID())
				if i >= 0 {
					show(tc.name, now)
				}
				if c.rows != 0 || c.pages > 1 || tc.name == "mismatch" && c.pages != 1 {
					t.Fatalf("%s: %d unnecessary candidates, %d pages", tc.name, c.rows, c.pages)
				}
			}
		}
	}
	*c = countTrace{}
	now := time.Now()
	r = e.enqueue(domain.NewID(), fullRun)
	ct++
	show("enqueue", now)
	*c = countTrace{}
	now = time.Now()
	if _, err = e.s.ListProjectRuns(e.ctx, e.user, e.project.ID, "", 50); err != nil {
		t.Fatal(err)
	}
	show("history", now)
	*c = countTrace{}
	now = time.Now()
	if _, err = e.s.GetRunView(e.ctx, e.user, r.ID); err != nil {
		t.Fatal(err)
	}
	show("queued", now)
	good := e.enroll("yes", e.root.ID)
	e.idle(good)
	*c = countTrace{}
	now = time.Now()
	lease := e.claimOK(good, good.workers[0], domain.NewID())
	show("hit", now)
	*c = countTrace{}
	now = time.Now()
	renewed, err := e.s.RenewAttempt(e.ctx, good.id, owner(good, lease))
	if err != nil || renewed.CancelRequested || renewed.ExpiresAt.IsZero() || c.queries > 5 {
		t.Fatalf("renewal: %v, %+v, %d commands", err, renewed, c.queries)
	}
	show("renew", now)
	*c = countTrace{}
	now = time.Now()
	if _, err = e.s.GetRunView(e.ctx, e.user, lease.Lease.RunID); err != nil {
		t.Fatal(err)
	}
	show("active", now)
	if c.queries > 7 {
		t.Fatalf("active run as owner used %d commands", c.queries)
	}
	*c = countTrace{}
	now = time.Now()
	page, err := e.s.RunEvents(e.ctx, e.user, lease.Lease.RunID, 0, 100)
	if err != nil || len(page.Events) == 0 || c.queries > 4 {
		t.Fatalf("events: %v, %d events, %d commands", err, len(page.Events), c.queries)
	}
	show("events", now)
	*c = countTrace{}
	now = time.Now()
	idle, err := e.s.RunEvents(e.ctx, e.user, lease.Lease.RunID, page.Head, 100)
	if err != nil || len(idle.Events) != 0 || idle.Head != page.Head || c.queries > 3 {
		t.Fatalf("idle: %v, %d events, %d commands", err, len(idle.Events), c.queries)
	}
	show("events-idle", now)
	member := e.newUser()
	if err := e.s.SetMember(e.ctx, e.user, e.project.ID, member, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	*c = countTrace{}
	now = time.Now()
	if _, err := e.s.GetRunView(e.ctx, member, lease.Lease.RunID); err != nil {
		t.Fatal(err)
	}
	show("member", now)
	if c.queries > 7 {
		t.Fatalf("active run as member used %d commands", c.queries)
	}
}

// TestMeasureStageView measures one live run against a synthetic history.
// Create the current run's tasks through worker events. Unrelated artifacts
// and older runs are volume fixtures only; do not time their insertion.
func TestMeasureStageView(t *testing.T) {
	e := newStageEnv(t)
	n := e.enroll("node", e.root.ID)
	e.idle(n)
	e.enqueue("measured", fullRun)
	o, id := e.startRun(n, n.workers[0])
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.s.pool.Exec(e.ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	renew := func() {
		if _, err := e.s.RenewAttempt(e.ctx, n.id, o); err != nil {
			t.Fatal(err)
		}
	}
	// 5,000 other runs x 154 events. Batch the fixtures so the normal
	// statement timeout stays in effect during setup as well as reads.
	for batch := range 20 {
		exec(`WITH older AS (
			INSERT INTO runs(id,project_id,actor_id,idempotency_key,request_digest,project_revision,status,request,event_sequence)
			SELECT gen_random_uuid(),project_id,actor_id,'older'||i,request_digest,project_revision,'completed',request,154
			FROM runs CROSS JOIN generate_series(1+$2::int*250,250+$2::int*250) i WHERE id=$1 RETURNING id)
			INSERT INTO events(run_id,sequence,entity_version,type,payload)
			SELECT id,k,1,CASE WHEN k=1 THEN 'run.queued' WHEN k=2 THEN 'attempt.leased'
				 WHEN k=3 THEN 'run.status' WHEN k<=80 THEN 'artifact.finalized'
				 WHEN k<=103 THEN 'task.created' ELSE 'task.status' END,
				 jsonb_build_object('detail',repeat('x',145)) ||
				 CASE WHEN k BETWEEN 104 AND 116 THEN '{"record_status":"done"}'::jsonb ELSE '{}'::jsonb END
			FROM older CROSS JOIN generate_series(1,154) k`, id, batch)
		renew()
	}
	count := 0
	for _, size := range []int{23, 115, 506} {
		// Match the ratio of artifact events to tasks in the Rust fixture.
		extra := (size - count) / 23 * 77
		for ; count < size; count++ {
			key := fmt.Sprintf("check.%d", count)
			task := e.plan(n, o, count == 0, taskDecl{key, "static_analysis"})[key]
			e.move(n, o, task, "running", "")
			record := ""
			if count < 13 {
				record = "done"
			}
			e.mustEvent(n, o, nodeproto.EventTaskStatus, nodeproto.TaskStatusPayload{
				TaskID: task.id, ExpectedVersion: task.version, Status: "succeeded", RecordStatus: stagePtr(record),
			})
			if count%50 == 0 {
				renew()
			}
		}
		exec(`WITH changed AS (
			UPDATE runs SET event_sequence=event_sequence+$2 WHERE id=$1 RETURNING id,event_sequence,version)
			INSERT INTO events(run_id,sequence,entity_version,type,payload)
			SELECT id,event_sequence-$2+i,version,'artifact.finalized',jsonb_build_object('detail',repeat('a',220))
			FROM changed CROSS JOIN generate_series(1::bigint,$2) i`, id, extra)
		for _, table := range []string{"events", "tasks", "runs", "attempts"} {
			exec("ANALYZE " + table)
		}
		for i := -1; i < 100; i++ {
			start := time.Now()
			view, err := e.s.GetRunView(e.ctx, e.user, id)
			elapsed := time.Since(start)
			if err != nil || view.TotalTasks != int64(size) || view.CompletedTasks != int64(size) {
				t.Fatalf("view %d: %d/%d, %v", size, view.CompletedTasks, view.TotalTasks, err)
			}
			if i < 0 {
				continue
			}
			var raw []byte
			if err := e.s.pool.QueryRow(e.ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+runViewSQL, id).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var plans []struct {
				MS   float64 `json:"Execution Time"`
				Plan struct {
					Hits  int `json:"Shared Hit Blocks"`
					Reads int `json:"Shared Read Blocks"`
				}
			}
			if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
				t.Fatalf("plan: %v", err)
			}
			b, err := json.Marshal(map[string]any{
				"name": "stage-view", "tasks": size, "events": view.EventSequence,
				"ms": float64(elapsed) / 1e6, "sqlMs": plans[0].MS,
				"hits": plans[0].Plan.Hits, "reads": plans[0].Plan.Reads,
				"indexScans": strings.Count(string(raw), "events_stage_idx"),
			})
			if err != nil {
				t.Fatal(err)
			}
			fmt.Println("MEASURE", string(b))
		}
	}
}

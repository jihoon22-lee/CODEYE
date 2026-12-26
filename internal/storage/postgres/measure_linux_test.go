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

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
		for i := -1; i < 11; i++ {
			e.idle(n)
			*c = countTrace{}
			now := time.Now()
			e.noClaim(n, n.workers[0], domain.NewID())
			if i >= 0 {
				show("miss", now)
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

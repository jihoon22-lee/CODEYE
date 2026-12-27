//go:build codeye_measure && linux

package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type historyWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// SeedEventHistoryBatch adds 250 synthetic runs with 154 events apiece.
// Both the stage view and backup measurements use this mix. The events
// represent storage volume only, not work performed by the test worker.
func SeedEventHistoryBatch(ctx context.Context, db historyWriter, id string, batch int) error {
	tag, err := db.Exec(ctx, `WITH older AS (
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
	if err != nil {
		return fmt.Errorf("insert history batch %d: %w", batch, err)
	}
	if tag.RowsAffected() != 250*154 {
		return fmt.Errorf("history batch inserted %d events, want %d", tag.RowsAffected(), 250*154)
	}
	return nil
}

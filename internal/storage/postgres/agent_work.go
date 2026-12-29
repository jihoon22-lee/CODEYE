package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// A poll consults the live lease. In particular it must never replay a
// previous grant after cancellation or after a different epoch took over.
// The work row, rather than one event per poll, is the idempotency record.
func (s *Store) agentWork(ctx context.Context, node string, o Ownership, p nodeproto.AgentWorkPayload) (nodeproto.EventResponse, error) {
	if !validAgentWork(p) {
		return nodeproto.EventResponse{}, domain.ErrInvalid
	}
	// Admission has to serialize on one database row across controllers.
	// Wait for our turn before checking out a connection. Leave the rest of
	// the pool available to heartbeats, completion and cancellation.
	if p.Operation == nodeproto.AcquireWork {
		s.pollOnce.Do(func() { s.pollSlot = make(chan struct{}, 1) })
		select {
		case s.pollSlot <- struct{}{}:
			defer func() { <-s.pollSlot }()
		case <-ctx.Done():
			return nodeproto.EventResponse{}, ctx.Err()
		}
	}
	return transaction(ctx, s, func(tx pgx.Tx) (nodeproto.EventResponse, error) {
		var out nodeproto.EventResponse
		var maxAgents, maxRequests int
		if p.Operation == nodeproto.AcquireWork {
			// Same lock order as attempt admission. No controller lock or worker
			// seat is held between polls. Completion does not need this lock.
			if err := tx.QueryRow(ctx, `SELECT max_active_agents,max_model_requests FROM scheduler_limits WHERE singleton FOR UPDATE`).Scan(&maxAgents, &maxRequests); err != nil {
				return out, err
			}
		}
		r, a, err := lockNodeAttempt(ctx, tx, node, o)
		if err != nil {
			return out, err
		}
		if err = activeLease(ctx, tx, r, a, o); err != nil {
			return out, err
		}
		var taskStatus string
		var enabled bool
		err = tx.QueryRow(ctx, `SELECT t.status,r.analysis_revision IS NOT NULL FROM tasks t JOIN runs r ON r.id=t.run_id WHERE t.run_id=$1 AND t.id=$2`, r.ID, p.TaskID).Scan(&taskStatus, &enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrInvalid
		}
		if err != nil {
			return out, err
		}
		if !enabled {
			return out, domain.ErrConflict
		}
		canStart := r.Status == domain.RunRunning && taskStatus == string(domain.TaskRunning)
		if p.Operation == nodeproto.AcquireWork && !canStart {
			return out, domain.ErrConflict
		}

		created := false
		if p.Operation == nodeproto.AcquireWork {
			// References must name already registered work of this same generation.
			// This also prevents cycles and references to an unrelated project.
			tag, err := tx.Exec(ctx, `INSERT INTO agent_work
    (id,run_id,attempt_id,epoch,task_id,work_key,role,scope_sha256,input_sha256,predecessors,resource,connection_sha256,state)
    SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text[],$11,NULLIF($12,''),'queued'
    WHERE NOT EXISTS(SELECT 1 FROM unnest($10::text[]) dep WHERE NOT EXISTS
      (SELECT FROM agent_work prev WHERE prev.attempt_id=$3 AND prev.work_key=dep))
    ON CONFLICT DO NOTHING`, p.ID, r.ID, a.ID, a.Epoch, p.TaskID, p.Key, p.Role, p.ScopeSHA256, p.InputSHA256, p.Predecessors, p.Resource, p.ConnectionSHA256)
			if err != nil {
				return out, err
			}
			created = tag.RowsAffected() > 0
		}
		var state, reason, digest string
		err = tx.QueryRow(ctx, `SELECT state,coalesce(reason,''),coalesce(result_sha256,'') FROM agent_work
   WHERE id=$1 AND run_id=$2 AND attempt_id=$3 AND epoch=$4 AND task_id=$5 AND work_key=$6 AND role=$7
   AND scope_sha256=$8 AND input_sha256=$9 AND predecessors=$10::text[] AND resource=$11 AND coalesce(connection_sha256,'')=$12 FOR UPDATE`,
			p.ID, r.ID, a.ID, a.Epoch, p.TaskID, p.Key, p.Role, p.ScopeSHA256, p.InputSHA256, p.Predecessors, p.Resource, p.ConnectionSHA256).Scan(&state, &reason, &digest)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrConflict
		}
		if err != nil {
			return out, err
		}
		receipt := &nodeproto.WorkReceipt{ID: p.ID, Epoch: a.Epoch, State: state, Reason: reason}
		changed := created
		switch {
		case p.Operation == nodeproto.FinishWork:
			if state != p.Outcome || digest != p.ResultSHA256 {
				if (state != nodeproto.WorkRunning && !(state == nodeproto.WorkQueued && p.Outcome == nodeproto.WorkCancelled)) || (!canStart && (p.Outcome == nodeproto.WorkSucceeded || p.Outcome == nodeproto.WorkFailed)) {
					return out, domain.ErrConflict
				}
				_, err = tx.Exec(ctx, `UPDATE agent_work SET state=$2,result_sha256=NULLIF($3,''),reason=NULL,
     finished_at=CASE WHEN $2<>'recovery_required' THEN clock_timestamp() END WHERE id=$1`, p.ID, p.Outcome, p.ResultSHA256)
				if err != nil {
					return out, err
				}
				receipt.State, receipt.Reason, changed = p.Outcome, "", true
			}
		case state == nodeproto.WorkQueued:
			if !created {
				if _, err = tx.Exec(ctx, "UPDATE agent_work SET polled_at=clock_timestamp() WHERE id=$1", p.ID); err != nil {
					return out, err
				}
			}
			var why string
			if err = tx.QueryRow(ctx, chooseAgentSQL, p.ID, maxAgents, maxRequests, nodeproto.NodeStaleSeconds, ReserveMemoryBytes, ReserveDiskBytes).Scan(&why); err != nil {
				return out, err
			}
			if why == "" {
				allowed, err := runnable(ctx, tx, candidate{actorID: r.ActorID, projectID: r.ProjectID})
				if err != nil {
					return out, err
				}
				if !allowed {
					return out, domain.ErrForbidden
				}
				if err = activeLease(ctx, tx, r, a, o); err != nil {
					return out, err
				}
				if _, err = tx.Exec(ctx, "UPDATE agent_work SET state='running',reason=NULL,started_at=clock_timestamp() WHERE id=$1", p.ID); err != nil {
					return out, err
				}
				receipt.State, receipt.Reason, changed = nodeproto.WorkRunning, "", true
			} else if why != reason {
				if _, err = tx.Exec(ctx, "UPDATE agent_work SET reason=$2 WHERE id=$1", p.ID, why); err != nil {
					return out, err
				}
				receipt.Reason, changed = why, true
			}
		}
		if changed {
			payload := map[string]any{"task_id": p.TaskID, "status": receipt.State}
			if receipt.Reason != "" {
				payload["reason"] = receipt.Reason
			}
			if err = appendEvent(ctx, tx, &r, "agent.work", payload, false); err != nil {
				return out, err
			}
		}
		out.Sequence, out.RunVersion, out.Work = r.EventSequence, r.Version, receipt
		return out, nil
	})
}

func validAgentWork(p nodeproto.AgentWorkPayload) bool {
	if !validIDs(p.ID, p.TaskID) || !nodeproto.ValidTaskKey(p.Key) || !nodeproto.ValidTaskKey(p.Role) || !hashPattern.MatchString(p.ScopeSHA256) || !hashPattern.MatchString(p.InputSHA256) {
		return false
	}
	if p.Predecessors == nil || len(p.Predecessors) > 2048 || !slices.IsSorted(p.Predecessors) {
		return false
	}
	for i, key := range p.Predecessors {
		if !nodeproto.ValidTaskKey(key) || key == p.Key || i > 0 && p.Predecessors[i-1] == key {
			return false
		}
	}
	if p.Role == "tool" {
		if p.ConnectionSHA256 != "" || p.Resource == "read" {
			return false
		}
	} else if !hashPattern.MatchString(p.ConnectionSHA256) {
		return false
	}
	switch p.Resource {
	case "read", "build", "test", "browser", "load":
	default:
		return false
	}
	switch p.Operation {
	case nodeproto.AcquireWork:
		return p.Outcome == "" && p.ResultSHA256 == ""
	case nodeproto.FinishWork:
		switch p.Outcome {
		case nodeproto.WorkSucceeded, nodeproto.WorkFailed:
			return hashPattern.MatchString(p.ResultSHA256)
		case nodeproto.WorkRecovery, nodeproto.WorkCancelled:
			return p.ResultSHA256 == ""
		}
	}
	return false
}

// All prerequisites are evaluated before choosing the next owner. In
// particular a blocked connection or a busy browser cannot reserve an
// agent while it waits. Holders in recovery still consume their resources.
// Recent grants break ties first by actor, then project, then run. An idle
// or disconnected poller never stands at the head indefinitely.
const chooseAgentSQL = `WITH held AS MATERIALIZED (
 SELECT w.connection_sha256,w.resource,a.node_id,w.started_at,r.actor_id,r.project_id,w.run_id
 FROM agent_work w JOIN attempts a ON a.id=w.attempt_id JOIN runs r ON r.id=w.run_id
 WHERE w.state IN ('running','recovery_required')
), seats AS (
 SELECT count(connection_sha256) AS used FROM held
), pending AS MATERIALIZED (
 SELECT w.id,w.queued_at,w.role,r.actor_id,r.project_id,w.run_id,
  CASE
   WHEN r.status<>'running' OR a.status<>'leased' OR a.expires_at<=clock_timestamp() OR n.revoked_at IS NOT NULL THEN 'lease'
   WHEN NOT EXISTS (SELECT FROM tasks t WHERE t.run_id=w.run_id AND t.id=w.task_id AND t.status='running') THEN 'task'
   WHEN EXISTS (SELECT FROM agent_work dep WHERE dep.attempt_id=w.attempt_id AND dep.work_key=ANY(w.predecessors)
                AND dep.state NOT IN ('succeeded','failed','cancelled')) THEN 'dependency'
   WHEN w.connection_sha256 IS NOT NULL AND $2::integer=0 THEN 'paused'
   WHEN w.connection_sha256 IS NOT NULL AND seats.used >= $2 THEN 'agent_capacity'
   WHEN $3::integer>0 AND (SELECT count(*) FROM held h WHERE h.connection_sha256=w.connection_sha256)>=$3 THEN 'model_capacity'
   WHEN n.last_heartbeat_at IS NULL OR n.last_heartbeat_at<clock_timestamp()-$4*interval '1 second' THEN 'node_stale'
   WHEN coalesce(n.cpu_cores,0)<(SELECT count(*)+1 FROM held h WHERE h.node_id=n.id)
     OR coalesce(n.memory_available_bytes,0)<$5::bigint*(SELECT count(*)+1 FROM held h WHERE h.node_id=n.id AND h.started_at>n.last_heartbeat_at)
     OR coalesce(n.disk_available_bytes,0)<$6::bigint THEN 'node_capacity'
   WHEN w.resource<>'read' AND EXISTS(SELECT FROM held h WHERE h.node_id=n.id AND h.resource<>'read'
      AND (h.resource=w.resource OR h.resource='load' OR w.resource='load')) THEN w.resource||'_busy'
   ELSE '' END AS reason
 FROM agent_work w JOIN attempts a ON a.id=w.attempt_id JOIN runs r ON r.id=w.run_id
 JOIN nodes n ON n.id=a.node_id CROSS JOIN seats
 WHERE w.state='queued' AND (w.id=$1 OR w.polled_at>statement_timestamp()-interval '5 seconds')
), recent AS MATERIALIZED (
 SELECT w.started_at,r.actor_id,r.project_id,w.run_id FROM agent_work w JOIN runs r ON r.id=w.run_id
 WHERE w.started_at IS NOT NULL AND w.started_at>=statement_timestamp()-interval '1 hour'
 ORDER BY w.started_at DESC LIMIT 4096
), dispatch AS (
 SELECT actor_id,project_id,run_id,true AS active,NULL::timestamptz AS started_at FROM held
 UNION ALL SELECT actor_id,project_id,run_id,false,started_at FROM recent
), first_ready AS (
 SELECT p.id FROM pending p
 LEFT JOIN (SELECT actor_id,count(*) FILTER(WHERE active) busy,max(started_at) last_at FROM dispatch GROUP BY actor_id) au USING(actor_id)
 LEFT JOIN (SELECT project_id,count(*) FILTER(WHERE active) busy,max(started_at) last_at FROM dispatch GROUP BY project_id) pr USING(project_id)
 LEFT JOIN (SELECT run_id,count(*) FILTER(WHERE active) busy,max(started_at) last_at FROM dispatch GROUP BY run_id) ru USING(run_id)
 WHERE p.reason=''
 ORDER BY
   CASE WHEN p.queued_at<statement_timestamp()-interval '15 minutes' THEN p.queued_at END ASC NULLS LAST,
   coalesce(au.busy,0),au.last_at NULLS FIRST,
   coalesce(pr.busy,0),pr.last_at NULLS FIRST,
   coalesce(ru.busy,0),ru.last_at NULLS FIRST,
   CASE WHEN p.role IN ('verdict','editor','build') THEN 0 ELSE 1 END,p.queued_at,p.id LIMIT 1
)
SELECT CASE WHEN p.reason<>'' THEN p.reason WHEN p.id=(SELECT id FROM first_ready) THEN '' ELSE 'fair_share' END
FROM pending p WHERE p.id=$1`

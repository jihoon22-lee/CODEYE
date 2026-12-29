-- Existing reservations still own the source and the worker. Agent seats
-- are acquired by individual pieces of work inside that lease.
ALTER TABLE scheduler_limits
    ADD COLUMN max_active_agents integer CHECK (max_active_agents BETWEEN 0 AND 10000),
    ADD COLUMN max_model_requests integer NOT NULL DEFAULT 0 CHECK (max_model_requests BETWEEN 0 AND 10000),
    ADD COLUMN review_workflow boolean NOT NULL DEFAULT false;
UPDATE scheduler_limits SET max_active_agents = global_max_running;
ALTER TABLE scheduler_limits ALTER COLUMN max_active_agents SET NOT NULL;

-- NULL keeps the exact protocol of runs already in the queue. A new
-- analysis pins the guide and both formats in the enqueue transaction.
ALTER TABLE runs ADD COLUMN analysis_revision jsonb CHECK (
    analysis_revision IS NULL OR (
        jsonb_typeof(analysis_revision)='object' AND
        analysis_revision ?& ARRAY['workflow_version','report_version','guide_sha256'] AND
        analysis_revision->>'guide_sha256' ~ '^[a-f0-9]{64}$'
    )
);

CREATE FUNCTION codeye_keep_analysis_revision() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.analysis_revision IS DISTINCT FROM OLD.analysis_revision THEN
        RAISE EXCEPTION 'analysis revision is immutable' USING ERRCODE = 'CY001';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER keep_analysis_revision BEFORE UPDATE OF analysis_revision ON runs
    FOR EACH ROW EXECUTE FUNCTION codeye_keep_analysis_revision();

-- Worker, epoch, node and expiry belong to the referenced attempt. The
-- lease and its children therefore move together on every heartbeat.
-- A result is identified by task + work key + digest within that attempt.
CREATE TABLE agent_work (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL,
    task_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    epoch bigint NOT NULL CHECK (epoch>0),
    work_key text NOT NULL,
    role text NOT NULL,
    scope_sha256 text NOT NULL CHECK (scope_sha256 ~ '^[a-f0-9]{64}$'),
    input_sha256 text NOT NULL CHECK (input_sha256 ~ '^[a-f0-9]{64}$'),
    predecessors text[] NOT NULL,
    connection_sha256 text CHECK (connection_sha256 ~ '^[a-f0-9]{64}$'),
    resource text NOT NULL CHECK (resource IN ('read','build','test','browser','load')),
    state text NOT NULL CHECK (state IN ('queued','running','succeeded','failed','cancelled','recovery_required')),
    reason text,
    queued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    polled_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    finished_at timestamptz,
    result_sha256 text CHECK (result_sha256 ~ '^[a-f0-9]{64}$'),
    UNIQUE (attempt_id,work_key),
    FOREIGN KEY (run_id,attempt_id) REFERENCES attempts(run_id,id) ON DELETE RESTRICT,
    FOREIGN KEY (run_id,task_id) REFERENCES tasks(run_id,id) ON DELETE RESTRICT,
    CHECK ((state IN ('succeeded','failed','cancelled')) = (finished_at IS NOT NULL)),
    CHECK (state<>'succeeded' OR result_sha256 IS NOT NULL),
    CHECK (state NOT IN ('running','recovery_required') OR started_at IS NOT NULL)
);
CREATE INDEX agent_work_active ON agent_work(state,attempt_id)
    WHERE state IN ('queued','running','recovery_required');
CREATE INDEX agent_work_run ON agent_work(run_id,epoch);
CREATE INDEX agent_work_dispatch ON agent_work(started_at DESC) WHERE started_at IS NOT NULL;

-- Never recycle an uncertain seat just because a lease expired. Only
-- confirmed cleanup retires such work, including operator recovery.
CREATE FUNCTION codeye_close_agent_work() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'released' OR NEW.status = 'recovery_required' THEN
        EXECUTE format($statement$
        UPDATE %I.agent_work SET
            state = CASE WHEN $1 = 'released' OR state='queued' THEN 'cancelled' ELSE 'recovery_required' END,
            reason = CASE WHEN $1 = 'released' THEN 'released' ELSE 'recovery_required' END,
            finished_at = CASE WHEN $1 = 'released' OR state='queued' THEN clock_timestamp() END
        WHERE attempt_id=$2 AND state IN ('queued','running','recovery_required')
        $statement$, TG_TABLE_SCHEMA) USING NEW.status, NEW.id;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER close_agent_work AFTER UPDATE OF status ON attempts
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION codeye_close_agent_work();

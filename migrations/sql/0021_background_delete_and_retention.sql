-- CODEYE: 프로젝트의 백그라운드 삭제와 주기적인 보존 정리(A98).
--
-- 0001~0020과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 이 migration 뒤에도 보존 정리의 기본 동작은 "지울 것을 세어 기록"이고 아무것도 지우지 않는다.

-- ---------------------------------------------------------------------------
-- projects.deleted_at: 삭제를 요청한 시각
-- ---------------------------------------------------------------------------
-- 0001부터 있던 열이고 접근 검사(requireProject), claim, 예약 생성, 운영자 읽기, 목록이 이미 이 값으로 프로젝트를 감춘다.
-- 삭제 요청이 이 값을 적으면 프로젝트는 그 순간 보이지 않고 새 run을 받지 않는다. 행은 백그라운드 삭제의 마지막 단계에서
-- 지워진다. 한 번 적은 값은 지우거나 바꾸지 못한다(삭제를 되돌리는 길은 없다).

CREATE OR REPLACE FUNCTION codeye_projects_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id THEN
        RAISE EXCEPTION 'projects.id is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF NEW.current_revision < OLD.current_revision THEN
        RAISE EXCEPTION 'projects.current_revision must not decrease (% -> %)',
            OLD.current_revision, NEW.current_revision USING ERRCODE = 'CY003';
    END IF;
    IF OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS DISTINCT FROM OLD.deleted_at THEN
        RAISE EXCEPTION 'projects.deleted_at cannot be cleared or changed' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- project_deletions: 삭제 작업 하나(프로젝트마다 한 행)
-- ---------------------------------------------------------------------------
-- 프로젝트 행보다 오래 남으므로 projects를 가리키는 외래키가 없다. controller는 이 행을 FOR UPDATE SKIP LOCKED로
-- 잡은 짧은 트랜잭션에서 정해진 수의 행만 지우고 진행을 적는다. 그래서 controller가 둘이어도 한 단위는 한 곳에서만
-- 돌고, 재시작하면 적힌 단계에서 이어 간다.
--   phase: cancelling_runs(끝나지 않은 run을 취소하고 정리 확인을 기다림) → collecting_files(지울 수 있는 산출물 내용의
--          목록) → deleting_rows(표마다 정해진 수씩) → removing_files(내용 파일) → finishing(프로젝트 행과 감사) → done
--   state: running, failed(failure_reason과 함께, 다시 시도로 running), completed(finished_at과 함께, 바뀌지 않음)
--   waiting_reason: running인 동안 멈춘 이유(run_recovery_required, runs_finishing, backup_in_progress, artifact_files_busy)
--   conflict_table: 단계가 지난 뒤 새 행이 생겨 행 단계를 처음부터 다시 하게 한 표(외래키 제약에서 읽은 이름, 행 내용은 없다)
--   unit_errors: 연속으로 실패한 단위 수. 정해진 수에 닿으면 failed(storage_error)로 보인다.

CREATE TABLE project_deletions (
    project_id     uuid        PRIMARY KEY,
    project_name   text        NOT NULL,
    owner_id       uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    requested_by   uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    requested_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    state          text        NOT NULL DEFAULT 'running' CHECK (state IN ('running', 'failed', 'completed')),
    phase          text        NOT NULL DEFAULT 'cancelling_runs' CHECK (phase IN (
                       'cancelling_runs', 'collecting_files', 'deleting_rows', 'removing_files', 'finishing', 'done')),
    step           integer     NOT NULL DEFAULT 0 CHECK (step >= 0),
    file_cursor    text        NOT NULL DEFAULT '',
    runs_total     bigint      NOT NULL CHECK (runs_total >= 0),
    rows_deleted   bigint      NOT NULL DEFAULT 0 CHECK (rows_deleted >= 0),
    files_total    bigint      NOT NULL DEFAULT 0 CHECK (files_total >= 0),
    files_removed  bigint      NOT NULL DEFAULT 0 CHECK (files_removed >= 0),
    files_kept     bigint      NOT NULL DEFAULT 0 CHECK (files_kept >= 0),
    files_failed   bigint      NOT NULL DEFAULT 0 CHECK (files_failed >= 0),
    restarts       integer     NOT NULL DEFAULT 0 CHECK (restarts >= 0),
    retries        integer     NOT NULL DEFAULT 0 CHECK (retries >= 0),
    unit_errors    integer     NOT NULL DEFAULT 0 CHECK (unit_errors >= 0),
    waiting_reason text        NULL CHECK (waiting_reason IS NULL OR waiting_reason ~ '^[a-z][a-z_]{0,63}$'),
    failure_reason text        NULL CHECK (failure_reason IS NULL OR failure_reason ~ '^[a-z][a-z_]{0,63}$'),
    conflict_table text        NULL CHECK (conflict_table IS NULL OR conflict_table ~ '^[a-z][a-z_]{0,62}$'),
    updated_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at    timestamptz NULL,
    CONSTRAINT project_deletions_failed_reason CHECK ((state = 'failed') = (failure_reason IS NOT NULL)),
    CONSTRAINT project_deletions_completed_done CHECK ((state = 'completed') = (finished_at IS NOT NULL AND phase = 'done'))
);

CREATE INDEX project_deletions_running_idx ON project_deletions (updated_at) WHERE state = 'running';
CREATE INDEX project_deletions_owner_idx ON project_deletions (owner_id, requested_at DESC);

CREATE FUNCTION codeye_project_deletions_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'project deletions are kept' USING ERRCODE = 'CY001';
    END IF;
    IF NEW.project_id <> OLD.project_id OR NEW.project_name <> OLD.project_name OR NEW.owner_id <> OLD.owner_id
       OR NEW.requested_by <> OLD.requested_by OR NEW.requested_at <> OLD.requested_at OR NEW.runs_total <> OLD.runs_total THEN
        RAISE EXCEPTION 'project deletion identity is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF OLD.state = 'completed' THEN
        RAISE EXCEPTION 'a completed project deletion does not change' USING ERRCODE = 'CY004';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER project_deletions_guard
    BEFORE UPDATE OR DELETE ON project_deletions
    FOR EACH ROW EXECUTE FUNCTION codeye_project_deletions_guard();

-- 삭제가 지울 수 있는 산출물 내용(sha256). 행을 지우기 전에 모으고, 행이 모두 지워진 뒤 파일마다 다른 행의 참조를
-- 다시 확인하고 지운다. 지운 내용과 남긴 내용(다른 프로젝트가 같은 내용을 가짐, 빈 내용)은 이 표에서 빠지고 수만 남는다.
-- 지우지 못한 파일은 failed_at과 함께 남아 삭제가 끝나지 않고 다시 시도할 수 있다.
CREATE TABLE project_deletion_files (
    project_id uuid        NOT NULL REFERENCES project_deletions (project_id) ON DELETE RESTRICT,
    sha256     text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size_bytes bigint      NOT NULL CHECK (size_bytes >= 0),
    failed_at  timestamptz NULL,
    PRIMARY KEY (project_id, sha256)
);

-- ---------------------------------------------------------------------------
-- 보존 정리의 기록과 지울 파일
-- ---------------------------------------------------------------------------
-- retention_sweeps: controller(산출물 내용)와 노드(스냅샷 사본·작업 사본)의 주기 정리 한 번. mode report는 지울 것을
-- 세기만 하고 apply는 지운다. 끝나지 않은 행은 다음 정리가 interrupted로 닫는다. 수는 구조화 값이고 상태의 원천이다.
CREATE TABLE retention_sweeps (
    id                 uuid        PRIMARY KEY,
    scope              text        NOT NULL CHECK (scope IN ('controller', 'node')),
    node_id            uuid        NULL REFERENCES nodes (id) ON DELETE RESTRICT,
    mode               text        NOT NULL CHECK (mode IN ('report', 'apply')),
    older_than_seconds bigint      NOT NULL CHECK (older_than_seconds >= 3600),
    started_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at        timestamptz NULL,
    outcome            text        NULL CHECK (outcome IS NULL OR outcome IN ('succeeded', 'partial', 'failed', 'interrupted')),
    reason             text        NULL CHECK (reason IS NULL OR reason ~ '^[a-z][a-z_]{0,63}$'),
    candidates         bigint      NOT NULL DEFAULT 0 CHECK (candidates >= 0),
    candidate_bytes    bigint      NOT NULL DEFAULT 0 CHECK (candidate_bytes >= 0),
    removed            bigint      NOT NULL DEFAULT 0 CHECK (removed >= 0),
    removed_bytes      bigint      NOT NULL DEFAULT 0 CHECK (removed_bytes >= 0),
    failed             bigint      NOT NULL DEFAULT 0 CHECK (failed >= 0),
    more               boolean     NOT NULL DEFAULT false,
    detail             jsonb       NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(detail) = 'object'),
    CONSTRAINT retention_sweeps_node CHECK ((scope = 'node') = (node_id IS NOT NULL)),
    CONSTRAINT retention_sweeps_finished CHECK ((finished_at IS NULL) = (outcome IS NULL))
);

CREATE INDEX retention_sweeps_recent_idx ON retention_sweeps (scope, started_at DESC);
CREATE INDEX retention_sweeps_node_idx ON retention_sweeps (node_id, started_at DESC) WHERE node_id IS NOT NULL;

-- retention_files: 주기 정리가 내용 삭제를 표시한 뒤(artifacts.content_removed_at) 지울 파일. 표시와 같은
-- 트랜잭션에서 넣으므로 controller가 그 사이에 멈춰도 다음 정리가 이어서 지운다.
CREATE TABLE retention_files (
    sha256     text        PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size_bytes bigint      NOT NULL CHECK (size_bytes >= 0),
    queued_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    failed_at  timestamptz NULL
);

-- ---------------------------------------------------------------------------
-- 감사 action(0019 목록에 더한다)
-- ---------------------------------------------------------------------------
-- project.deletion_requested: 삭제 요청(detail name, runs). 프로젝트는 이때부터 보이지 않는다.
-- project.deletion_retried: 실패한 삭제를 다시 시도(detail reason).
-- project.deleted는 이제 백그라운드 작업이 모든 행과 파일을 지운 뒤 요청한 사용자의 이름으로 남긴다.

ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;

ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'auth.login_succeeded', 'auth.login_failed', 'auth.login_throttled', 'auth.logout',
    'auth.password_changed', 'auth.password_change_failed', 'auth.password_set',
    'auth.password_reset', 'auth.login_link_issued', 'auth.login_email_set',
    'user.created', 'user.disabled', 'user.enabled', 'user.admin_granted', 'user.admin_revoked',
    'source_root.added', 'source_root.granted', 'source_root.grant_revoked', 'source_root.everyone_set', 'provider.added',
    'project.registered', 'project.revised', 'project.member_set', 'project.member_removed',
    'project.renamed', 'project.archived', 'project.unarchived', 'project.deleted',
    'project.deletion_requested', 'project.deletion_retried',
    'run.requested', 'run.cancel_requested', 'run.recovery_confirmed', 'report.exported', 'finding_review.recorded',
    'finding_issue.created',
    'schedule.created', 'schedule.updated', 'schedule.deleted',
    'node.enrollment_token_created', 'node.enrollment_token_revoked', 'node.enrolled', 'node.revoked',
    'pool.policy_set', 'scheduler.limits_set', 'scheduler.artifact_quota_set',
    'storage.retention_applied',
    'service.settings_set', 'account.github_token_set', 'account.github_token_removed',
    'github.credential_checked',
    'attempt.stale_rejected'));

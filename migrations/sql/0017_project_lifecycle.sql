-- CODEYE: 프로젝트 이름 바꾸기·보관·삭제와 실행 기록 목록.
--
-- 0001~0016과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 삭제 예외의 트리거는 지우려는 행이 어느 프로젝트의 것인지 부모 행(run, attempt,
-- 예약)에서 읽고, 감사 행의 INSERT 트리거는 projects를 읽는다.

-- ---------------------------------------------------------------------------
-- projects.archived_at: 보관한 시각(NULL = 보관 안 함)
-- ---------------------------------------------------------------------------
-- 보관은 되돌릴 수 있다. 보관한 프로젝트는 기본 목록에서 빠지고 새 run(직접 요청, 다시 실행, 예약, pull request,
-- webhook)을 받지 않는다. run·보고서·판정은 그대로 읽힌다. 누가 언제 보관했는지는 감사 행이 기록한다.

ALTER TABLE projects
    ADD COLUMN archived_at timestamptz NULL;

-- 프로젝트의 실행 기록 목록(최신순, keyset)과 이름 필터가 쓰는 색인.
CREATE INDEX runs_project_created_idx ON runs (project_id, created_at DESC, id DESC);

-- ---------------------------------------------------------------------------
-- 프로젝트 삭제(purge)
-- ---------------------------------------------------------------------------
-- 삭제는 저장 계층의 한 트랜잭션이 자식부터 순서대로 지운다(외래키는 계속 RESTRICT). 불변 행을 지키는 트리거는
-- 그 트랜잭션이 SET LOCAL codeye.purge_project = '<project id>'를 둔 동안만 DELETE를 통과시킨다. UPDATE와
-- TRUNCATE는 여전히 거절한다. 지우려는 행의 프로젝트가 설정과 같아야 한다. project_id 열이 있는 행은 그 값으로,
-- 없는 행은 부모로 정한다: events·report_rejections는 run, attempt_client_events·node_commands·
-- capacity_reservations는 attempt의 run, schedule_occurrences는 예약. 자식이 부모보다 먼저 지워지므로 부모는 아직
-- 있다. attempt가 없는 노드 명령(워커 시작·정지)은 어느 프로젝트의 것도 아니어서 지워지지 않는다.
-- 설정은 트랜잭션 지역이므로 같은 연결의 다음 트랜잭션에서는 ''로 읽힌다(NULL이 아님). 그래서 text로 비교한다.

-- codeye_attempt_project: attempt가 속한 프로젝트(text). 모르면 NULL이고 NULL은 어느 설정과도 같지 않다.
CREATE FUNCTION codeye_attempt_project(attempt uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT r.project_id::text FROM attempts a JOIN runs r ON r.id = a.run_id WHERE a.id = attempt
$$;

-- PL/pgSQL은 트리거 함수를 붙은 표마다 따로 컴파일하므로, 각 분기는 그 표에 있는 열만 읽는다.
CREATE FUNCTION codeye_reject_mutation_unless_purge() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    purge text := COALESCE(current_setting('codeye.purge_project', true), '');
    owner text;
BEGIN
    IF TG_OP = 'DELETE' AND purge <> '' THEN
        IF TG_TABLE_NAME IN ('events', 'report_rejections') THEN
            SELECT project_id::text INTO owner FROM runs WHERE id = OLD.run_id;
        ELSIF TG_TABLE_NAME = 'attempt_client_events' THEN
            owner := codeye_attempt_project(OLD.attempt_id);
        ELSIF TG_TABLE_NAME = 'schedule_occurrences' THEN
            SELECT project_id::text INTO owner FROM schedules WHERE id = OLD.schedule_id;
        ELSE
            owner := OLD.project_id::text;
        END IF;
        IF owner = purge THEN
            RETURN OLD;
        END IF;
    END IF;
    RAISE EXCEPTION '% on % is not allowed: rows are immutable', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'CY001';
END;
$$;

DROP TRIGGER project_revisions_immutable ON project_revisions;
CREATE TRIGGER project_revisions_immutable
    BEFORE UPDATE OR DELETE ON project_revisions
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER events_immutable ON events;
CREATE TRIGGER events_immutable
    BEFORE UPDATE OR DELETE ON events
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER reports_immutable ON reports;
CREATE TRIGGER reports_immutable
    BEFORE UPDATE OR DELETE ON reports
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER report_rejections_immutable ON report_rejections;
CREATE TRIGGER report_rejections_immutable
    BEFORE UPDATE OR DELETE ON report_rejections
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER finding_reviews_immutable ON finding_reviews;
CREATE TRIGGER finding_reviews_immutable
    BEFORE UPDATE OR DELETE ON finding_reviews
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER attempt_client_events_immutable ON attempt_client_events;
CREATE TRIGGER attempt_client_events_immutable
    BEFORE UPDATE OR DELETE ON attempt_client_events
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER schedules_no_delete ON schedules;
CREATE TRIGGER schedules_no_delete
    BEFORE DELETE ON schedules
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

DROP TRIGGER schedule_occurrences_no_delete ON schedule_occurrences;
CREATE TRIGGER schedule_occurrences_no_delete
    BEFORE DELETE ON schedule_occurrences
    FOR EACH ROW EXECUTE FUNCTION codeye_reject_mutation_unless_purge();

-- 개별 guard 함수: 삭제 분기만 purge 설정을 따르고 UPDATE 규칙은 그대로 둔다.

CREATE OR REPLACE FUNCTION codeye_project_dispatch_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF COALESCE(current_setting('codeye.purge_project', true), '') = OLD.project_id::text THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION '% on % is not allowed', TG_OP, TG_TABLE_NAME USING ERRCODE = 'CY001';
    END IF;
    IF NEW.project_id <> OLD.project_id THEN
        RAISE EXCEPTION 'project_dispatch.project_id is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF NEW.dispatch_count < OLD.dispatch_count THEN
        RAISE EXCEPTION 'project_dispatch.dispatch_count must not decrease' USING ERRCODE = 'CY003';
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION codeye_node_commands_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF COALESCE(current_setting('codeye.purge_project', true), '') = codeye_attempt_project(OLD.attempt_id) THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION '% on % is not allowed', TG_OP, TG_TABLE_NAME USING ERRCODE = 'CY001';
    END IF;
    IF NEW.id <> OLD.id OR NEW.node_id <> OLD.node_id OR NEW.sequence <> OLD.sequence OR NEW.kind <> OLD.kind
       OR NEW.worker_id IS DISTINCT FROM OLD.worker_id OR NEW.attempt_id IS DISTINCT FROM OLD.attempt_id
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'node command is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF OLD.acked_at IS NOT NULL AND NEW.acked_at IS DISTINCT FROM OLD.acked_at THEN
        RAISE EXCEPTION 'node command is already acknowledged' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION codeye_reservations_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        -- Only a released reservation goes with its project: an active one
        -- still counts against the node's capacity.
        IF COALESCE(current_setting('codeye.purge_project', true), '') = codeye_attempt_project(OLD.attempt_id)
           AND OLD.released_at IS NOT NULL THEN
            RETURN OLD;
        END IF;
        RAISE EXCEPTION '% on % is not allowed', TG_OP, TG_TABLE_NAME USING ERRCODE = 'CY001';
    END IF;
    IF NEW.attempt_id <> OLD.attempt_id OR NEW.node_id <> OLD.node_id OR NEW.worker_id <> OLD.worker_id
       OR NEW.cpu_millis <> OLD.cpu_millis OR NEW.memory_bytes <> OLD.memory_bytes OR NEW.disk_bytes <> OLD.disk_bytes
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'reservation is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF OLD.released_at IS NOT NULL AND NEW.released_at IS DISTINCT FROM OLD.released_at THEN
        RAISE EXCEPTION 'reservation is already released' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- 감사 기록은 프로젝트보다 오래 남는다
-- ---------------------------------------------------------------------------
-- audit_events.project_id의 외래키를 없앤다. 감사 행은 append-only(0010 트리거)라 project_id를 NULL로 바꾸는
-- 경로를 열지 않는다. 지운 프로젝트의 행은 그 ID를 그대로 가진 채 남고, 서버 전체 감사 기록에서 읽힌다
-- (프로젝트 감사 기록 화면은 프로젝트가 없으므로 404다). 값은 여전히 uuid다.

ALTER TABLE audit_events DROP CONSTRAINT audit_events_project_id_fkey;

-- 외래키 대신: 새 감사 행의 project_id는 있는 프로젝트를 가리켜야 한다. 예외는 삭제 기록(project.deleted)뿐이다.
-- 복원(pg_restore)은 트리거를 데이터 다음에 만들므로 지운 프로젝트의 옛 행도 그대로 복원된다.
CREATE FUNCTION codeye_audit_project_exists() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.project_id IS NOT NULL AND NEW.action <> 'project.deleted'
       AND NOT EXISTS (SELECT 1 FROM projects WHERE id = NEW.project_id) THEN
        RAISE EXCEPTION 'audit row names a project that does not exist' USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER audit_events_project_exists
    BEFORE INSERT ON audit_events
    FOR EACH ROW EXECUTE FUNCTION codeye_audit_project_exists();

-- ---------------------------------------------------------------------------
-- 감사 action(0014 목록에 더한다)
-- ---------------------------------------------------------------------------
-- project.renamed: 이름 바꾸기(detail name, previous_name).
-- project.archived / project.unarchived: 보관과 보관 해제.
-- project.deleted: 영구 삭제(detail name, runs). 프로젝트 행이 없어진 뒤에도 남는 기록이다.

ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;

ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'auth.login_succeeded', 'auth.login_failed', 'auth.login_throttled', 'auth.logout',
    'auth.password_changed', 'auth.password_change_failed', 'auth.password_set',
    'auth.password_reset', 'auth.login_link_issued',
    'user.created', 'user.disabled', 'user.admin_granted', 'user.admin_revoked',
    'source_root.added', 'source_root.granted', 'source_root.grant_revoked', 'source_root.everyone_set', 'provider.added',
    'project.registered', 'project.revised', 'project.member_set', 'project.member_removed',
    'project.renamed', 'project.archived', 'project.unarchived', 'project.deleted',
    'run.requested', 'run.cancel_requested', 'run.recovery_confirmed', 'report.exported', 'finding_review.recorded',
    'schedule.created', 'schedule.updated', 'schedule.deleted',
    'node.enrollment_token_created', 'node.enrollment_token_revoked', 'node.enrolled', 'node.revoked',
    'pool.policy_set', 'scheduler.limits_set', 'scheduler.artifact_quota_set',
    'storage.retention_applied',
    'service.settings_set', 'account.github_token_set', 'account.github_token_removed',
    'attempt.stale_rejected'));

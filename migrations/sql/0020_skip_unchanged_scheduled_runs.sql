-- CODEYE: 입력이 바뀌지 않은 예약 실행의 생략(A97).
--
-- 0001~0019와 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 이전 run과 attempt에는 입력 기록이 없으므로 이 migration 뒤 첫 예약 실행은 항상 분석한다.

-- ---------------------------------------------------------------------------
-- run 상태 skipped
-- ---------------------------------------------------------------------------
-- skipped는 예약 run이 소스를 확보한 뒤 분석 입력이 기준 run과 같아 분석하지 않고 끝난 종료 상태다.
-- 스냅샷을 고정하지 않고 task와 보고서가 없다. completed처럼 바뀌지 않는다(재시도는 새 run을 만든다).

ALTER TABLE runs DROP CONSTRAINT runs_status_check;
ALTER TABLE runs ADD CONSTRAINT runs_status_check CHECK (status IN (
    'queued', 'preparing', 'running', 'finalizing',
    'completed', 'partial', 'failed', 'skipped',
    'cancel_requested', 'cancelling', 'cancelled',
    'recovery_required'));

CREATE OR REPLACE FUNCTION codeye_runs_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    unreleased boolean;
BEGIN
    IF NEW.id <> OLD.id
       OR NEW.project_id <> OLD.project_id
       OR NEW.actor_id <> OLD.actor_id
       OR NEW.idempotency_key <> OLD.idempotency_key
       OR NEW.request_digest <> OLD.request_digest
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'runs identity/request columns are immutable' USING ERRCODE = 'CY001';
    END IF;
    IF NEW.project_revision <> OLD.project_revision THEN
        RAISE EXCEPTION 'runs.project_revision is fixed at creation' USING ERRCODE = 'CY002';
    END IF;
    IF OLD.snapshot_id IS NOT NULL AND NEW.snapshot_id IS DISTINCT FROM OLD.snapshot_id THEN
        RAISE EXCEPTION 'runs.snapshot_id is already fixed and cannot be replaced or cleared'
            USING ERRCODE = 'CY002';
    END IF;
    IF NEW.version < OLD.version
       OR NEW.event_sequence < OLD.event_sequence
       OR NEW.lease_epoch < OLD.lease_epoch THEN
        RAISE EXCEPTION 'runs version/event_sequence/lease_epoch must not decrease'
            USING ERRCODE = 'CY003';
    END IF;
    IF NEW.status <> OLD.status THEN
        IF OLD.status IN ('completed', 'partial', 'skipped') THEN
            RAISE EXCEPTION 'run status % is terminal (attempted %)', OLD.status, NEW.status
                USING ERRCODE = 'CY004';
        END IF;
        IF NEW.status = 'skipped' AND (OLD.status <> 'preparing' OR NEW.snapshot_id IS NOT NULL) THEN
            RAISE EXCEPTION 'only a preparing run without a fixed snapshot may be skipped (from %)', OLD.status
                USING ERRCODE = 'CY004';
        END IF;
        -- failed/cancelled는 재시도(queued)로만 벗어날 수 있다. 입력 snapshot이 고정되어 있고
        -- 모든 attempt가 정리 확인 후 released여야 한다. attempts는 트리거 테이블과 같은 스키마에서
        -- 찾는다(search_path에 의존하지 않음).
        IF OLD.status IN ('failed', 'cancelled') THEN
            IF NEW.status <> 'queued' THEN
                RAISE EXCEPTION 'run status % may only be retried to queued (attempted %)', OLD.status, NEW.status
                    USING ERRCODE = 'CY004';
            END IF;
            IF NEW.snapshot_id IS NULL THEN
                RAISE EXCEPTION 'run retry requires a fixed snapshot' USING ERRCODE = 'CY004';
            END IF;
            EXECUTE format(
                'SELECT EXISTS (SELECT 1 FROM %I.attempts WHERE run_id = $1 '
                'AND (status <> ''released'' OR cleanup_state <> ''confirmed''))',
                TG_TABLE_SCHEMA)
                INTO unreleased USING NEW.id;
            IF unreleased THEN
                RAISE EXCEPTION 'run retry requires every attempt released with confirmed cleanup'
                    USING ERRCODE = 'CY004';
            END IF;
        END IF;
        IF OLD.status = 'recovery_required' AND NEW.status = 'queued' THEN
            RAISE EXCEPTION 'recovery_required run must not return to queued' USING ERRCODE = 'CY004';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- attempts: 분석 입력 기록과 생략 결정
-- ---------------------------------------------------------------------------
-- 워커가 소스를 확보한 뒤 스냅샷을 고정하기 전에 보낸 두 digest(소스 내용, 분석 환경)와 controller가 더한
-- 사실(run 요청, 프로젝트 설정 revision, 보고서 생성기 버전)로 만든 입력 키다. attempt마다 한 번 기록하고 바꾸지 않는다.
-- inputs_decision은 controller가 같은 트랜잭션에서 정한 결과다: analyse(분석한다) 또는 skip(기준 run과 같아 생략).
-- inputs_reason은 analyse일 때 생략하지 않은 이유의 코드다(예: inputs_changed:source, basis_report_not_repeatable:limitation:<code>).
-- 내용이 아니라 코드만 담는다. inputs_basis_run_id는 skip일 때 보고서가 그대로 유효한 기준 run이다. 보존 정리나 프로젝트 삭제와 엮이지 않도록
-- 외래키를 두지 않는다(같은 프로젝트의 run이며, 화면은 없어진 기준 run을 견딘다).

ALTER TABLE attempts
    ADD COLUMN inputs_source_digest      text NULL CHECK (inputs_source_digest ~ '^[0-9a-f]{64}$'),
    ADD COLUMN inputs_environment_digest text NULL CHECK (inputs_environment_digest ~ '^[0-9a-f]{64}$'),
    ADD COLUMN inputs_digest             text NULL CHECK (inputs_digest ~ '^[0-9a-f]{64}$'),
    ADD COLUMN inputs_decision           text NULL CHECK (inputs_decision IN ('analyse', 'skip')),
    ADD COLUMN inputs_basis_run_id       uuid NULL,
    ADD COLUMN inputs_reason             text NULL CHECK (inputs_reason ~ '^[a-z0-9_.:+-]{1,200}$'),
    ADD COLUMN inputs_recorded_at        timestamptz NULL,
    ADD CONSTRAINT attempts_inputs_complete CHECK (
        (inputs_digest IS NULL) = (inputs_source_digest IS NULL)
        AND (inputs_digest IS NULL) = (inputs_environment_digest IS NULL)
        AND (inputs_digest IS NULL) = (inputs_decision IS NULL)
        AND (inputs_digest IS NULL) = (inputs_recorded_at IS NULL)
        AND ((inputs_decision = 'skip') = (inputs_basis_run_id IS NOT NULL))
        AND ((inputs_reason IS NOT NULL) = coalesce(inputs_decision = 'analyse', false)));

CREATE FUNCTION codeye_attempts_inputs_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.inputs_digest IS NOT NULL
       AND (NEW.inputs_digest IS DISTINCT FROM OLD.inputs_digest
            OR NEW.inputs_source_digest IS DISTINCT FROM OLD.inputs_source_digest
            OR NEW.inputs_environment_digest IS DISTINCT FROM OLD.inputs_environment_digest
            OR NEW.inputs_decision IS DISTINCT FROM OLD.inputs_decision
            OR NEW.inputs_basis_run_id IS DISTINCT FROM OLD.inputs_basis_run_id
            OR NEW.inputs_reason IS DISTINCT FROM OLD.inputs_reason
            OR NEW.inputs_recorded_at IS DISTINCT FROM OLD.inputs_recorded_at) THEN
        RAISE EXCEPTION 'attempt inputs are already recorded' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER attempts_inputs_guard
    BEFORE UPDATE ON attempts
    FOR EACH ROW EXECUTE FUNCTION codeye_attempts_inputs_guard();

-- 기준 run의 키는 그 보고서의 attempt를 기본 키로 읽으므로 따로 색인을 두지 않는다.

-- ---------------------------------------------------------------------------
-- 예약과 서비스의 생략 설정
-- ---------------------------------------------------------------------------
-- schedules.skip_unchanged: NULL이면 서비스 기본값을 따른다. false는 이 예약의 생략을 끈다.
-- service_settings.schedule_skip_unchanged: 서비스 기본값(기본 켬).
-- service_settings.schedule_skip_max_age_hours: 기준 run의 보고서가 이 시간보다 오래되면 생략하지 않는다(기본 168시간).

ALTER TABLE schedules ADD COLUMN skip_unchanged boolean NULL;

ALTER TABLE service_settings
    ADD COLUMN schedule_skip_unchanged boolean NOT NULL DEFAULT true,
    ADD COLUMN schedule_skip_max_age_hours integer NOT NULL DEFAULT 168
        CHECK (schedule_skip_max_age_hours BETWEEN 1 AND 8760);

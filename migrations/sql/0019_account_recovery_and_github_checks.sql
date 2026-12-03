-- CODEYE: 링크 전용 계정의 이메일 로그인, 비활성 사용자 되살리기, 플랫폼 GitHub 인증정보 확인 기록.
--
-- 0001~0018과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다.

-- ---------------------------------------------------------------------------
-- 비활성 사용자를 다시 사용하게 한다
-- ---------------------------------------------------------------------------
-- 0002의 guard는 비활성화를 되돌릴 수 없게 막았다. 이제 disabled_at을 NULL로 되돌리는 것(다시 사용)은 허용하고,
-- 비활성 시각을 다른 시각으로 바꾸는 것은 계속 막는다. 세션의 폐기(revoked_at)와 로그인 링크의 사용(used_at)은
-- 여전히 되돌릴 수 없으므로 다시 사용하게 해도 비활성화 때 끝난 세션과 링크는 살아나지 않는다.

CREATE OR REPLACE FUNCTION codeye_users_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'users identity is immutable' USING ERRCODE = 'CY001';
    END IF;
    IF OLD.disabled_at IS NOT NULL AND NEW.disabled_at IS NOT NULL AND NEW.disabled_at <> OLD.disabled_at THEN
        RAISE EXCEPTION 'disabled user cannot be re-dated' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- github_credential_checks: 호스트마다 플랫폼 GitHub 인증정보를 마지막으로 확인한 결과
-- ---------------------------------------------------------------------------
-- 서비스 시작(codeye up·start)과 관리자 화면의 "다시 확인"이 같은 GET /user 확인을 하고 결과를 이 행에 적는다.
-- 토큰은 어디에도 적지 않는다(토큰은 상태 디렉터리의 0600 파일에만 있다). result는 구조화된 코드다:
-- valid(GitHub가 계정을 알려 줌), token_refused(401), 그 밖의 github_* 종류, no_credential(저장된 토큰 없음).
-- attempted_at은 마지막 확인 시도 시각으로, 관리자의 다시 확인을 호스트마다 일정 간격으로 제한하는 데 쓴다.
-- checked_by가 NULL이면 서비스 시작이 확인했다.

CREATE TABLE github_credential_checks (
    host          text        PRIMARY KEY CHECK (char_length(host) BETWEEN 1 AND 253 AND host = lower(host)),
    attempted_at  timestamptz NOT NULL,
    checked_at    timestamptz NULL,
    result        text        NULL CHECK (result IS NULL OR result ~ '^[a-z_]{1,64}$'),
    login         text        NULL CHECK (login IS NULL OR char_length(login) BETWEEN 1 AND 100),
    checked_by    uuid        NULL REFERENCES users (id) ON DELETE RESTRICT,
    CHECK ((checked_at IS NULL) = (result IS NULL)),
    CHECK (checked_by IS NULL OR checked_at IS NOT NULL)
);

CREATE INDEX github_credential_checks_checked_by_idx ON github_credential_checks (checked_by);

-- ---------------------------------------------------------------------------
-- 감사 action(0018 목록에 더한다)
-- ---------------------------------------------------------------------------
-- auth.login_email_set: 링크로만 로그인하던 사용자가 자기 이메일과 비밀번호를 정했다(detail sessions_revoked).
-- user.enabled: 관리자나 운영자 CLI가 비활성 사용자를 다시 사용하게 했다.
-- github.credential_checked: 관리자가 플랫폼 GitHub 인증정보를 다시 확인했다(detail host, status, login).
--
-- 제약을 NOT VALID로 더하고 VALIDATE CONSTRAINT로 따로 검사하지 않는다. 대기 중인
-- 마이그레이션은 모두 한 트랜잭션에서 실행되고, DROP CONSTRAINT가 잡은 ACCESS
-- EXCLUSIVE 잠금은 커밋까지 남으므로 나누어도 잠금 시간이 줄지 않는다.

ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;

ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'auth.login_succeeded', 'auth.login_failed', 'auth.login_throttled', 'auth.logout',
    'auth.password_changed', 'auth.password_change_failed', 'auth.password_set',
    'auth.password_reset', 'auth.login_link_issued', 'auth.login_email_set',
    'user.created', 'user.disabled', 'user.enabled', 'user.admin_granted', 'user.admin_revoked',
    'source_root.added', 'source_root.granted', 'source_root.grant_revoked', 'source_root.everyone_set', 'provider.added',
    'project.registered', 'project.revised', 'project.member_set', 'project.member_removed',
    'project.renamed', 'project.archived', 'project.unarchived', 'project.deleted',
    'run.requested', 'run.cancel_requested', 'run.recovery_confirmed', 'report.exported', 'finding_review.recorded',
    'finding_issue.created',
    'schedule.created', 'schedule.updated', 'schedule.deleted',
    'node.enrollment_token_created', 'node.enrollment_token_revoked', 'node.enrolled', 'node.revoked',
    'pool.policy_set', 'scheduler.limits_set', 'scheduler.artifact_quota_set',
    'storage.retention_applied',
    'service.settings_set', 'account.github_token_set', 'account.github_token_removed',
    'github.credential_checked',
    'attempt.stale_rejected'));

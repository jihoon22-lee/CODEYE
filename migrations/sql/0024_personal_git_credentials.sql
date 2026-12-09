-- CODEYE: 웹 사용자가 계정에 선택으로 등록하는 Git 호스트별 개인 토큰(A128).
--
-- 0001~0023과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 이 migration 뒤에도 행이 없는 사용자의 소스는 지금처럼 플랫폼 토큰(없으면 익명)으로 읽는다.

-- ---------------------------------------------------------------------------
-- user_git_credentials: 사용자와 Git 호스트마다 개인 토큰 하나의 메타데이터
-- ---------------------------------------------------------------------------
-- 토큰 값은 어디에도 적지 않는다. 값은 상태 디렉터리의 <state>/secrets/github-users/<user_id>.json(0600, 폴더 0700)에만
-- 있다. 행이 있으면 그 사용자가 소유한 프로젝트 가운데 이 호스트의 저장소는 이 토큰으로만 읽는다(플랫폼 토큰으로
-- 넘어가지 않는다). 행을 지우는 것(소유자의 지우기, 관리자의 지우기)이 플랫폼 토큰으로 돌아가는 길이다.
--   login: 저장할 때 GET /user가 알려 준 계정
--   token_kind: 값의 모양으로 알 수 있는 종류(classic, fine_grained), 알 수 없으면 NULL
--   state: valid(마지막 확인이나 저장이 계정을 받음) · rejected(GitHub나 git이 토큰을 거부함)
--   last_check_result: 마지막 확인의 구조화된 코드(valid, token_refused, git_rejected, github_* 종류)
-- 파일 항목이 없어진 경우(다른 머신에 복원 등)는 행에 적지 않고 읽을 때 파일을 보고 알린다.

CREATE TABLE user_git_credentials (
    user_id           uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    host              text        NOT NULL CHECK (char_length(host) BETWEEN 1 AND 253 AND host = lower(host)),
    login             text        NOT NULL CHECK (char_length(login) BETWEEN 1 AND 100),
    token_kind        text        NULL CHECK (token_kind IS NULL OR token_kind IN ('classic', 'fine_grained')),
    state             text        NOT NULL CHECK (state IN ('valid', 'rejected')),
    last_check_result text        NOT NULL CHECK (last_check_result ~ '^[a-z][a-z0-9_]{0,63}$'),
    created_at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    checked_at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (user_id, host)
);

-- 관리자의 호스트별 수 읽기.
CREATE INDEX user_git_credentials_host_idx ON user_git_credentials (host);

-- ---------------------------------------------------------------------------
-- user_git_credential_attempts: 사용자와 호스트마다 마지막으로 GET /user를 물은 시각
-- ---------------------------------------------------------------------------
-- 저장과 다시 확인은 모두 호스트의 API에 묻는다. 사용자·호스트마다 일정 간격(플랫폼 토큰과 같은 1분)에 한 번만
-- 묻도록 시각을 적는다. 저장이 실패해 user_git_credentials 행이 생기지 않아도 이 행은 남아 다음 저장을 막는다.
-- 토큰과 계정은 적지 않는다.

CREATE TABLE user_git_credential_attempts (
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    host         text        NOT NULL CHECK (char_length(host) BETWEEN 1 AND 253 AND host = lower(host)),
    attempted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (user_id, host)
);

-- ---------------------------------------------------------------------------
-- attempts.source_credential: 그 attempt의 소스 가져오기에 쓴 인증정보의 종류와 호스트
-- ---------------------------------------------------------------------------
-- claim이 정해 attempt를 만들 때 함께 적는다. personal(소유자의 개인 토큰) · platform(플랫폼 토큰) · none(익명) ·
-- unknown(서비스 에이전트가 아닌 노드가 가져왔다. 그 노드는 자기 머신의 인증정보 파일을 읽으므로 컨트롤러는 무엇을 썼는지 모른다).
-- platform과 none은 서비스 에이전트가 가져온 attempt에만 적는다.
-- 새로 가져오는 Git attempt에만 있고, 고정된 snapshot을 다시 쓰는 attempt와 폴더 소스는 NULL이다. 토큰과 계정은 적지 않는다.
-- 한 번 적은 값은 바뀌지 않는다.

ALTER TABLE attempts
    ADD COLUMN source_credential      text NULL CHECK (source_credential IS NULL OR source_credential IN ('personal', 'platform', 'none', 'unknown')),
    ADD COLUMN source_credential_host text NULL CHECK (source_credential_host IS NULL OR
                                                       (char_length(source_credential_host) BETWEEN 1 AND 253 AND source_credential_host = lower(source_credential_host))),
    ADD CONSTRAINT attempts_source_credential_host CHECK ((source_credential IS NULL) = (source_credential_host IS NULL));

CREATE FUNCTION codeye_attempts_source_credential_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.source_credential IS DISTINCT FROM OLD.source_credential
       OR NEW.source_credential_host IS DISTINCT FROM OLD.source_credential_host THEN
        RAISE EXCEPTION 'attempt source credential is fixed at claim' USING ERRCODE = 'CY002';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER attempts_source_credential_guard
    BEFORE UPDATE ON attempts
    FOR EACH ROW EXECUTE FUNCTION codeye_attempts_source_credential_guard();

-- ---------------------------------------------------------------------------
-- nodes.service_agent: 서비스 머신에서 codeye up·start가 띄운 에이전트의 노드
-- ---------------------------------------------------------------------------
-- 개인 토큰 파일은 서비스 머신에만 있다. 그 파일을 읽는 작업을 맡기고 그 작업이 보낸 git_personal_token_rejected를
-- 받아들이는 근거는 노드가 heartbeat로 알리는 능력이 아니라 이 열이다. 노드 프로토콜은 이 열을 쓰지 않는다.
-- 운영자 CLI(codeye up·start)가 상태 디렉터리의 에이전트 node.json에 적힌 노드를 표시하고 다른 노드의 표시를 지운다.
-- 철회되지 않은 표시 노드는 하나뿐이다. 기존 노드는 false로 시작하고 다음 codeye up·start가 표시한다.

ALTER TABLE nodes ADD COLUMN service_agent boolean NOT NULL DEFAULT false;

CREATE UNIQUE INDEX nodes_one_service_agent ON nodes ((true)) WHERE service_agent AND revoked_at IS NULL;

-- ---------------------------------------------------------------------------
-- 감사 action(0021 목록에 더한다)
-- ---------------------------------------------------------------------------
-- account.git_credential_saved: 사용자가 개인 토큰을 저장했다(detail host).
-- account.git_credential_checked: 사용자가 개인 토큰을 다시 확인했다(detail host, status).
-- account.git_credential_removed: 사용자가 자기 개인 토큰을, 또는 관리자가 다른 사용자의 개인 토큰을 지웠다(detail host, user_id).
-- 어느 행에도 토큰 값과 GitHub 계정(login)은 없다. 관리자가 감사 기록을 읽으므로 계정은 사용자 자신의 화면에만 보인다.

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
    'account.git_credential_saved', 'account.git_credential_checked', 'account.git_credential_removed',
    'attempt.stale_rejected'));

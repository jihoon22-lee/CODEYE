-- CODEYE: 발견에서 만든 GitHub 이슈의 연결.
--
-- 0001~0017과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다.

-- ---------------------------------------------------------------------------
-- finding_issues: 프로젝트의 발견 식별(fp2)마다 이슈 하나
-- ---------------------------------------------------------------------------
-- 보고서 본문은 불변이므로 이슈 연결은 판정처럼 프로젝트·fingerprint에 붙는 덧씌움이다. 같은 발견이 이후 실행에
-- 다시 나와도 같은 행을 읽어 "이슈 #N"을 보이고 두 번째 이슈를 만들지 않는다.
--
-- 만들기는 두 단계다. 먼저 이 행을 state='creating'으로 잡고(claimed_until까지 다른 요청은 기다린다), 트랜잭션
-- 밖에서 GitHub에 이슈를 만든 뒤 state='created'와 번호·주소를 적는다. 이슈 본문 끝의 숨은 표지에는 이 행의
-- id만 들어간다(fingerprint나 그 hash는 공개 저장소에서 추측 확인 수단이 되므로 넣지 않는다). 결과를 알 수 없는
-- 실패(시간 초과, 연결 끊김) 뒤의 재시도는 같은 id로 플랫폼 계정이 만든 이슈에서 표지를 먼저 찾는다. 이어받은 행은
-- 앞선 시도가 보낸 실행·리비전·발견·저장소·코드 포함 여부를 그대로 두고, 표지를 찾지 못했을 때만 새 요청의 값으로
-- 바꾼 뒤 만든다. 그래서 행과 감사 행은 실제로 보낸 것을 말한다. GitHub가 분명히 거절하고 이 행의 어떤 시도도
-- 이슈를 만들었을 수 없을 때만(이어받지 않은 행) 잡은 행을 지운다.
--
-- 이슈 연결은 감사 기록이 아니라 현재 상태다. 만든 사실은 감사 행 finding_issue.created가 남긴다.

CREATE TABLE finding_issues (
    id               uuid        PRIMARY KEY,
    project_id       uuid        NOT NULL REFERENCES projects (id) ON DELETE RESTRICT,
    fingerprint      text        NOT NULL CHECK (fingerprint ~ '^fp2:[0-9a-f]{64}$'),
    state            text        NOT NULL CHECK (state IN ('creating', 'created')),
    -- 이슈를 만든(만들) 저장소: 승인된 호스트와 owner/name.
    host             text        NOT NULL CHECK (char_length(host) BETWEEN 1 AND 253),
    repository       text        NOT NULL CHECK (char_length(repository) BETWEEN 3 AND 201 AND strpos(repository, '/') > 1),
    issue_number     bigint      NULL CHECK (issue_number IS NULL OR issue_number >= 1),
    issue_url        text        NULL CHECK (issue_url IS NULL OR (char_length(issue_url) BETWEEN 1 AND 2048 AND issue_url ~ '^https://')),
    actor_id         uuid        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    run_id           uuid        NOT NULL,
    report_revision  integer     NOT NULL CHECK (report_revision >= 1),
    finding_id       text        NOT NULL CHECK (char_length(finding_id) BETWEEN 1 AND 200),
    include_code     boolean     NOT NULL,
    idempotency_key  text        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 255),
    -- 만드는 중인 요청이 이 시각까지 행을 잡는다. 결과를 모르는 실패 뒤에도 잠시(GitHub가 만들기를 끝낼 시간)
    -- 잡아 둔다. 지나면 다음 요청이 이 행을 이어받아 표지를 먼저 찾는다.
    claimed_until    timestamptz NULL,
    claimed_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    created_at       timestamptz NULL,
    UNIQUE (project_id, fingerprint),
    FOREIGN KEY (project_id, run_id) REFERENCES runs (project_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (run_id, report_revision) REFERENCES reports (run_id, revision) ON DELETE RESTRICT,
    CHECK ((state = 'created') = (issue_number IS NOT NULL AND issue_url IS NOT NULL AND created_at IS NOT NULL)),
    CHECK (state = 'created' OR claimed_until IS NOT NULL)
);

CREATE INDEX finding_issues_actor_idx ON finding_issues (actor_id);
CREATE INDEX finding_issues_run_idx ON finding_issues (run_id, report_revision);

-- ---------------------------------------------------------------------------
-- 감사 action(0017 목록에 더한다)
-- ---------------------------------------------------------------------------
-- finding_issue.created: 발견에서 GitHub 이슈를 만들었거나 이전 시도가 만든 이슈를 찾아 연결했다
-- (detail fingerprint, finding_id, run_id, revision, host, repository, issue_number, include_code).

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
    'finding_issue.created',
    'schedule.created', 'schedule.updated', 'schedule.deleted',
    'node.enrollment_token_created', 'node.enrollment_token_revoked', 'node.enrolled', 'node.revoked',
    'pool.policy_set', 'scheduler.limits_set', 'scheduler.artifact_quota_set',
    'storage.retention_applied',
    'service.settings_set', 'account.github_token_set', 'account.github_token_removed',
    'attempt.stale_rejected'));

-- 감사 대상 종류(0014 목록에 finding_issue를 더한다): finding_issue.created의 대상은 finding_issues 행이다.
ALTER TABLE audit_events DROP CONSTRAINT audit_events_target_type_check;

ALTER TABLE audit_events ADD CONSTRAINT audit_events_target_type_check CHECK (target_type IS NULL OR target_type IN (
    'user', 'session', 'project', 'run', 'report', 'finding_review', 'finding_issue', 'schedule', 'source_root',
    'provider', 'node', 'enrollment_token', 'pool', 'scheduler', 'attempt', 'service'));

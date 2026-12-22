-- CODEYE: 프로젝트가 분석 사이에 간직하는 점검 목록과 실행 방법(결정 A221).
--
-- 다른 migration과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
--
-- project_checklists는 판을 더하기만 한다. 한 판은 항목, 뺀 항목과 이유, 구성요소마다의 실행 방법을 통째로 담고
-- 만든 것은 분석(author_run_id)이나 사람(author_user_id) 가운데 하나다. 내용과 만든 것은 바뀌지 않는다.
-- checked_* 세 열만 바뀐다. 이 목록을 마지막으로 훑은 분석과 그 소스, 점검 목록 단계가 끝까지 됐는지를 적으며,
-- 다음 분석이 그 뒤로 바뀐 파일을 이것으로 찾는다.
-- analysis_revision과 user_revision은 이 판까지 분석과 사람이 각각 마지막으로 만든 판 번호다(없으면 0).
-- 오래된 판은 서비스가 지우므로 DELETE는 막지 않는다.

CREATE TABLE project_checklists (
    project_id          uuid        NOT NULL REFERENCES projects (id) ON DELETE RESTRICT,
    revision            bigint      NOT NULL CHECK (revision >= 1),
    content             jsonb       NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    author_run_id       uuid        NULL,
    author_user_id      uuid        NULL REFERENCES users (id) ON DELETE RESTRICT,
    analysis_revision   bigint      NOT NULL,
    user_revision       bigint      NOT NULL,
    checked_run_id      uuid        NULL,
    checked_snapshot_id uuid        NULL,
    checked_complete    boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (project_id, revision),
    CONSTRAINT project_checklists_one_author CHECK (num_nonnulls(author_run_id, author_user_id) = 1),
    CONSTRAINT project_checklists_last_authors CHECK (
        analysis_revision BETWEEN 0 AND revision AND user_revision BETWEEN 0 AND revision
        AND (author_run_id IS NULL OR analysis_revision = revision)
        AND (author_user_id IS NULL OR user_revision = revision)),
    CONSTRAINT project_checklists_checked CHECK (
        (checked_run_id IS NULL) = (checked_snapshot_id IS NULL) AND (checked_run_id IS NOT NULL OR NOT checked_complete)),
    FOREIGN KEY (project_id, author_run_id) REFERENCES runs (project_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (project_id, checked_run_id) REFERENCES runs (project_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (project_id, checked_snapshot_id) REFERENCES snapshots (project_id, id) ON DELETE RESTRICT
);

-- 한 분석은 판을 하나만 만든다.
CREATE UNIQUE INDEX project_checklists_author_run_idx ON project_checklists (project_id, author_run_id) WHERE author_run_id IS NOT NULL;

CREATE FUNCTION codeye_project_checklists_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.project_id <> OLD.project_id
       OR NEW.revision <> OLD.revision
       OR NEW.content <> OLD.content
       OR NEW.author_run_id IS DISTINCT FROM OLD.author_run_id
       OR NEW.author_user_id IS DISTINCT FROM OLD.author_user_id
       OR NEW.analysis_revision <> OLD.analysis_revision
       OR NEW.user_revision <> OLD.user_revision
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'project_checklists revisions are immutable' USING ERRCODE = 'CY001';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER project_checklists_guard
    BEFORE UPDATE ON project_checklists
    FOR EACH ROW EXECUTE FUNCTION codeye_project_checklists_guard();

CREATE TRIGGER project_checklists_no_truncate
    BEFORE TRUNCATE ON project_checklists
    FOR EACH STATEMENT EXECUTE FUNCTION codeye_reject_mutation();

-- 실행이 시작할 때 고정한 판(0은 그때 저장한 목록이 없었음, NULL은 아직 고정하지 않았거나 목록을 쓰지 않는 실행)과
-- 그 판까지 사람이 마지막으로 만든 판. 오래된 판이 지워져도 번호는 남으므로 외래키가 아니다.
ALTER TABLE runs
    ADD COLUMN checklist_revision bigint NULL,
    ADD COLUMN checklist_user_revision bigint NULL,
    ADD CONSTRAINT runs_checklist_pin CHECK (
        (checklist_revision IS NULL) = (checklist_user_revision IS NULL)
        AND (checklist_revision IS NULL OR checklist_user_revision BETWEEN 0 AND checklist_revision));

CREATE FUNCTION codeye_runs_checklist_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.checklist_revision IS NOT NULL AND (NEW.checklist_revision IS DISTINCT FROM OLD.checklist_revision
       OR NEW.checklist_user_revision IS DISTINCT FROM OLD.checklist_user_revision) THEN
        RAISE EXCEPTION 'runs checklist revision is fixed once set' USING ERRCODE = 'CY001';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER runs_checklist_guard
    BEFORE UPDATE ON runs
    FOR EACH ROW EXECUTE FUNCTION codeye_runs_checklist_guard();

-- 감사 action에 프로젝트의 점검 목록을 고친 기록을 더한다.
ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;

ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'auth.login_succeeded', 'auth.login_failed', 'auth.login_throttled', 'auth.logout',
    'auth.password_changed', 'auth.password_change_failed', 'auth.password_set',
    'auth.password_reset', 'auth.login_link_issued', 'auth.login_email_set',
    'user.created', 'user.disabled', 'user.enabled', 'user.admin_granted', 'user.admin_revoked',
    'source_root.added', 'source_root.granted', 'source_root.grant_revoked', 'source_root.everyone_set', 'provider.added',
    'project.registered', 'project.revised', 'project.member_set', 'project.member_removed',
    'project.renamed', 'project.archived', 'project.unarchived', 'project.deleted',
    'project.deletion_requested', 'project.deletion_retried', 'project.checklist_saved',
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

-- CODEYE: pull request 변경 줄에 남긴 발견 댓글(줄 댓글)의 연결과 결과 댓글 행의 줄 댓글 결과(A104).
--
-- 0001~0021과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다.

-- ---------------------------------------------------------------------------
-- pull_request_inline_comments: 프로젝트·pull request·발견 식별(fp2)·위치마다 줄 댓글 하나
-- ---------------------------------------------------------------------------
-- 결과 댓글을 게시하는 controller가 줄 댓글을 review 하나로 보내기 전에 이 행을 state='sending'으로 잡고, GitHub가
-- review를 만들었다고 답하면 'posted'와 review·댓글 ID를 적는다. 같은 발견을 같은 위치(발견 자신의 경로·줄 범위)에
-- 다시 쓰지 않는다(unique). 위치가 바뀌면(다른 경로나 줄 범위) 새 행이 된다. 댓글이 실제로 붙은 줄(hunk 안으로 줄인
-- 범위)은 따로 적는다. hunk가 넓어져 댓글 줄이 달라져도 발견이 움직이지 않았으면 다시 쓰지 않기 위해서다. review 본문의 숨은 표지에는 batch_id만, 댓글마다의
-- 표지에는 이 행의 id만 들어간다(fingerprint는 공개 저장소에서 추측 확인 수단이 되므로 넣지 않는다). 결과를 알 수
-- 없는 실패(시간 초과, 연결 끊김) 뒤의 시도는 플랫폼 계정이 쓴 review에서 batch 표지를 먼저 찾아 이어받는다. 찾지
-- 못했거나 GitHub가 분명히 거절한 'sending' 행은 지운다. GitHub의 댓글과 그 답글은 CODEYE가 지우지 않는다.

CREATE TABLE pull_request_inline_comments (
    id          uuid        PRIMARY KEY,
    project_id  uuid        NOT NULL REFERENCES projects (id) ON DELETE RESTRICT,
    -- 행을 만든(줄 댓글을 보낸) run.
    run_id      uuid        NOT NULL,
    -- host/OWNER/REPO (소문자)와 번호: pull_request_comments와 같은 형식.
    repository  text        NOT NULL CHECK (char_length(repository) BETWEEN 3 AND 512),
    number      integer     NOT NULL CHECK (number > 0),
    fingerprint text        NOT NULL CHECK (fingerprint ~ '^fp2:[0-9a-f]{64}$'),
    -- review의 commit_id로 보낸 head와 댓글의 head 쪽 위치.
    commit_sha  text        NOT NULL CHECK (commit_sha ~ '^([0-9a-f]{40}|[0-9a-f]{64})$'),
    path        text        NOT NULL CHECK (char_length(path) BETWEEN 1 AND 4096),
    -- 발견 자신의 위치(보고서의 첫 줄 범위 위치)와 댓글을 붙인 head 쪽 줄 범위.
    location_start integer  NOT NULL CHECK (location_start >= 1),
    location_end   integer  NOT NULL CHECK (location_end >= location_start),
    start_line  integer     NOT NULL CHECK (start_line >= location_start),
    line        integer     NOT NULL CHECK (line >= start_line AND line <= location_end),
    state       text        NOT NULL CHECK (state IN ('sending', 'posted')),
    batch_id    uuid        NOT NULL,
    review_id   bigint      NULL CHECK (review_id IS NULL OR review_id > 0),
    comment_id  bigint      NULL CHECK (comment_id IS NULL OR comment_id > 0),
    comment_url text        NULL CHECK (comment_url IS NULL OR (char_length(comment_url) <= 2048 AND comment_url ~ '^https://')),
    created_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (project_id, repository, number, fingerprint, path, location_start, location_end),
    FOREIGN KEY (project_id, run_id) REFERENCES runs (project_id, id) ON DELETE RESTRICT,
    CHECK (state = 'sending' OR review_id IS NOT NULL)
);

CREATE INDEX pull_request_inline_comments_target_idx ON pull_request_inline_comments (project_id, repository, number);
CREATE INDEX pull_request_inline_comments_run_idx ON pull_request_inline_comments (run_id);

-- ---------------------------------------------------------------------------
-- pull_request_comments: 줄 댓글의 결과
-- ---------------------------------------------------------------------------
-- 결과 댓글의 게시 시도가 줄 댓글을 어떻게 끝냈는지. NULL은 줄 댓글을 시도하기 전(또는 이 migration 전의 행)이다.
-- 상태는 off(프로젝트 설정 0), nothing(변경 줄에 남길 조치 항목 없음), posted, partial(일부만 남김), skipped(위치를
-- 정할 수 없어 남기지 않음, 예: head가 바뀜), failed(GitHub가 거절), pending(다음 시도에서 다시)이다. 수는 이번 run이
-- 남긴 발견, 이전 시도·run이 같은 위치에 이미 남긴 발견, 결과 댓글에만 남은 조치 항목(변경 줄 밖, 상한 초과, 남기지
-- 못함)이다. 이 값은 구조화된 결과이며 댓글 본문에서 읽지 않는다.

ALTER TABLE pull_request_comments
    ADD COLUMN inline_state text NULL CHECK (inline_state IS NULL OR inline_state IN ('off', 'nothing', 'posted', 'partial', 'skipped', 'failed', 'pending')),
    ADD COLUMN inline_limit integer NULL CHECK (inline_limit IS NULL OR inline_limit BETWEEN 0 AND 50),
    ADD COLUMN inline_posted integer NOT NULL DEFAULT 0 CHECK (inline_posted >= 0),
    ADD COLUMN inline_already integer NOT NULL DEFAULT 0 CHECK (inline_already >= 0),
    ADD COLUMN inline_outside integer NOT NULL DEFAULT 0 CHECK (inline_outside >= 0),
    ADD COLUMN inline_over_limit integer NOT NULL DEFAULT 0 CHECK (inline_over_limit >= 0),
    ADD COLUMN inline_not_posted integer NOT NULL DEFAULT 0 CHECK (inline_not_posted >= 0),
    ADD COLUMN inline_reason text NULL CHECK (inline_reason IS NULL OR inline_reason ~ '^[a-z][a-z0-9_]{0,63}$'),
    ADD COLUMN inline_review_url text NULL CHECK (inline_review_url IS NULL OR (char_length(inline_review_url) <= 2048 AND inline_review_url ~ '^https://'));

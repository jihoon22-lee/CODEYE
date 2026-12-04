-- CODEYE: 운영자의 복구 확인을 노드가 알게 하는 기록(A110).
--
-- 0001~0022와 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다.

-- ---------------------------------------------------------------------------
-- attempt_operator_recoveries: 운영자가 확인한 attempt와 그 노드의 답
-- ---------------------------------------------------------------------------
-- `codeye run recover`(또는 웹의 복구 확인)가 recovery_required attempt를 released·confirmed로 옮길 때 같은 트랜잭션에서
-- 행 하나를 만든다. 행은 그 attempt를 돌린 노드·worker·lease epoch(fencing 값)를 적고, 노드는 heartbeat 응답으로 이 확인을
-- 받아 자기 journal에 닫는 기록을 남긴 뒤 heartbeat로 답한다. 답이 올 때까지(pending), 그리고 노드가 기록된 프로세스가 아직 살아
-- 있다고 답했거나 확인할 수 없다고 답한 동안은 controller가 같은 확인을 다시 내놓는다.
-- node_state: pending(답 없음) · acknowledged(노드가 journal에 닫음) · recovery_processes_alive(기록된 프로세스가 살아 있어 닫지
-- 않음) · unverifiable(프로세스를 확인할 수 없어 닫지 않음) · rejected(노드가 자기가 돌린 attempt가 아니라고 거절, node_code가 사유).
-- 이 표의 값은 노드가 보고한 구조화된 상태이며 attempts.cleanup_state를 바꾸지 않는다. 운영자의 확인이 run과 예약을 이미 풀었기 때문이다.

CREATE TABLE attempt_operator_recoveries (
    attempt_id      uuid        PRIMARY KEY REFERENCES attempts (id) ON DELETE RESTRICT,
    run_id          uuid        NOT NULL REFERENCES runs (id) ON DELETE RESTRICT,
    node_id         uuid        NOT NULL,
    worker_id       uuid        NOT NULL,
    lease_epoch     bigint      NOT NULL CHECK (lease_epoch >= 1),
    confirmed_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    node_state      text        NOT NULL DEFAULT 'pending'
                                CHECK (node_state IN ('pending', 'acknowledged', 'recovery_processes_alive', 'unverifiable', 'rejected')),
    node_code       text        NULL CHECK (node_code IS NULL OR node_code ~ '^[a-z][a-z0-9_]{0,63}$'),
    verification    text        NULL CHECK (verification IS NULL OR verification ~ '^[a-z][a-z0-9_]{0,63}$'),
    processes_alive integer     NOT NULL DEFAULT 0 CHECK (processes_alive >= 0),
    answered_at     timestamptz NULL,
    CHECK (node_state <> 'rejected' OR node_code IS NOT NULL),
    CHECK ((node_state = 'pending') = (answered_at IS NULL))
);

-- 노드가 아직 답하지 않았거나 다시 확인해야 하는 확인(heartbeat가 고르는 집합)과 run별 읽기.
CREATE INDEX attempt_operator_recoveries_open_idx ON attempt_operator_recoveries (node_id, confirmed_at)
    WHERE node_state IN ('pending', 'recovery_processes_alive', 'unverifiable');
CREATE INDEX attempt_operator_recoveries_run_idx ON attempt_operator_recoveries (run_id);

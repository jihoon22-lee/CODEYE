-- CODEYE: 노드가 정리를 확인하지 못한 까닭(A139).
--
-- 0001~0024와 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 이전 행의 NULL은 "까닭이 기록되지 않음"이다.

-- ---------------------------------------------------------------------------
-- attempts.cleanup_notes: 완료 보고가 정리 uncertain과 함께 보낸 까닭
-- ---------------------------------------------------------------------------
-- 항목은 {"task_key": "...", "code": "..."}이고 task_key는 한 작업의 프로세스가 까닭일 때만 있다. code는 닫힌 목록
-- (nodeproto.CleanupNoteCodes)이며 controller가 목록 밖의 값과 중복을 버리고 task_key·code 순으로 최대 32개만 적는다.
-- 정리를 확인한 완료(cleanup_state confirmed)와 lease 만료는 이 값을 적지 않는다. 화면은 attempt가
-- recovery_required이고 완료 보고(completion_digest)가 있으면 "끝났지만 정리를 확인하지 못함", 없으면
-- "노드가 응답하지 않음"으로 읽는다.

ALTER TABLE attempts
    ADD COLUMN cleanup_notes jsonb NULL
        CHECK (cleanup_notes IS NULL OR (jsonb_typeof(cleanup_notes) = 'array' AND jsonb_array_length(cleanup_notes) BETWEEN 1 AND 32));
